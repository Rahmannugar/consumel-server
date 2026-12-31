package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/config"
	consumptionjobs "github.com/Rahmannugar/consumel-server/internal/core/consumption/jobs"
	consumptionrepositories "github.com/Rahmannugar/consumel-server/internal/core/consumption/repositories"
	"github.com/Rahmannugar/consumel-server/internal/infra/cache"
	"github.com/Rahmannugar/consumel-server/internal/infra/clients"
	"github.com/Rahmannugar/consumel-server/internal/infra/database"
	"github.com/Rahmannugar/consumel-server/internal/infra/emaildelivery"
	"github.com/Rahmannugar/consumel-server/internal/infra/events"
	"github.com/Rahmannugar/consumel-server/internal/infra/retention"
	"github.com/Rahmannugar/consumel-server/internal/infra/telemetry"
	"github.com/google/uuid"
)

const (
	databaseTimeout = 10 * time.Second
	redisTimeout    = 5 * time.Second
	resendTimeout   = 10 * time.Second
	shutdownTimeout = 15 * time.Second
	// Email calls are slow external I/O; ten slots keep one V1 worker busy
	// while the Resend client independently enforces provider request pacing.
	emailConcurrency = 10
	// Each relay claim covers one wave of Redis publications. Short Redis
	// calls allow more concurrent slots than provider-backed email sends.
	outboxConcurrency = 20
	// Worker jobs share the database pool and release connections during external I/O.
	databasePoolDefault int32 = 30
)

type workerResult struct {
	name string
	err  error
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)
	if err := run(); err != nil {
		if len(os.Args) > 1 {
			slog.New(slog.NewJSONHandler(os.Stderr, nil)).Error("Worker command failed", "error", err)
		} else {
			logger.Error("worker stopped", "error", err)
		}
		os.Exit(1)
	}
}

func run() (runError error) {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	telemetryRuntime, err := telemetry.New(context.Background(), "consumel-worker", string(cfg.Environment))
	if err != nil {
		return fmt.Errorf("initialize telemetry: %w", err)
	}
	logger := telemetryRuntime.Logger()
	slog.SetDefault(logger)
	// Telemetry starts before infrastructure and stops after it so shutdown
	// failures retain their trace and log correlation.
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := telemetryRuntime.Shutdown(ctx); err != nil {
			// Exporter failure cannot change a committed repair into a failed
			// command. Keep the diagnostic separate from the JSON report.
			if len(os.Args) > 1 {
				slog.New(slog.NewJSONHandler(os.Stderr, nil)).Warn("Worker command telemetry export failed", "error", err)
				return
			}
			runError = errors.Join(runError, fmt.Errorf("shutdown telemetry: %w", err))
		}
	}()

	databaseContext, cancelDatabase := context.WithTimeout(context.Background(), databaseTimeout)
	databasePool, err := database.Open(databaseContext, cfg.Database.ConnectionString(), cfg.Database.WorkerPoolOr(databasePoolDefault))
	cancelDatabase()
	if err != nil {
		return fmt.Errorf("connect database: %w", err)
	}
	defer databasePool.Close()

	// Operator commands query PostgreSQL without starting consumers or
	// requiring a healthy Redis connection during incident investigation.
	if len(os.Args) > 1 {
		return runJobCommand(os.Args[1:], databasePool, logger)
	}
	redisClient, err := cache.Open(cfg.Redis.URL)
	if err != nil {
		return fmt.Errorf("connect Redis: %w", err)
	}
	defer func() {
		if err := redisClient.Close(); err != nil {
			runError = errors.Join(runError, fmt.Errorf("close Redis client: %w", err))
		}
	}()
	redisContext, cancelRedis := context.WithTimeout(context.Background(), redisTimeout)
	err = redisClient.Ping(redisContext).Err()
	cancelRedis()
	if err != nil {
		return fmt.Errorf("ping Redis: %w", err)
	}

	emailQueue, err := emaildelivery.NewQueue(databasePool, cfg.Auth.OTPHMACSecret)
	if err != nil {
		return fmt.Errorf("configure email delivery queue: %w", err)
	}
	emailSender, err := clients.NewResendEmailClient(
		telemetry.NewHTTPClient(resendTimeout), cfg.Resend.APIKey, cfg.Resend.NoReplyFrom,
	)
	if err != nil {
		return fmt.Errorf("configure Resend email client: %w", err)
	}

	hostname, err := os.Hostname()
	if err != nil {
		hostname = "worker"
	}
	consumerName := hostname + "-" + uuid.NewString()
	relay, err := events.NewRelay(databasePool, redisClient, outboxConcurrency, logger)
	if err != nil {
		return fmt.Errorf("configure outbox relay: %w", err)
	}
	emailConsumer, err := emaildelivery.NewConsumer(
		databasePool, redisClient, emailQueue, emailSender, consumerName, emailConcurrency, logger,
	)
	if err != nil {
		return fmt.Errorf("configure email delivery consumer: %w", err)
	}

	allowanceObserver, err := telemetryRuntime.NewJobObserver("allowance.renew")
	if err != nil {
		return fmt.Errorf("configure allowance telemetry: %w", err)
	}
	allowanceWorker := consumptionjobs.NewAllowanceWorker(consumptionrepositories.NewAllowanceRepository(databasePool), allowanceObserver, logger)
	retentionObserver, err := telemetryRuntime.NewJobObserver("worker.retention")
	if err != nil {
		return fmt.Errorf("configure retention telemetry: %w", err)
	}
	cleanup := retention.New(databasePool, retentionObserver, logger)
	signalContext, stopSignals := signal.NotifyContext(
		context.Background(), syscall.SIGINT, syscall.SIGTERM,
	)
	defer stopSignals()
	workerContext, stopWorkers := context.WithCancel(signalContext)
	defer stopWorkers()
	results := make(chan workerResult, 4)
	go func() { results <- workerResult{name: "worker-retention", err: cleanup.Run(workerContext)} }()
	go func() { results <- workerResult{name: "outbox-relay", err: relay.Run(workerContext)} }()
	go func() { results <- workerResult{name: "email-deliveries", err: emailConsumer.Run(workerContext)} }()

	go func() { results <- workerResult{name: "recurring-allowances", err: allowanceWorker.Run(workerContext)} }()
	logger.Info("worker consumption started", "consumer", consumerName)
	completed := 0
	select {
	case <-signalContext.Done():
		logger.Info("worker shutdown started")
	case result := <-results:
		completed++
		if result.err != nil {
			runError = fmt.Errorf("%s stopped: %w", result.name, result.err)
		} else {
			runError = fmt.Errorf("%s stopped unexpectedly", result.name)
		}
	}
	stopWorkers()

	shutdownTimer := time.NewTimer(shutdownTimeout)
	defer shutdownTimer.Stop()
	for completed < cap(results) {
		select {
		case result := <-results:
			completed++
			if result.err != nil && !errors.Is(result.err, context.Canceled) {
				runError = errors.Join(runError, fmt.Errorf("%s stopped: %w", result.name, result.err))
			}
		case <-shutdownTimer.C:
			return errors.Join(runError, fmt.Errorf("worker shutdown timed out"))
		}
	}
	logger.Info("worker shutdown completed")
	return runError
}
