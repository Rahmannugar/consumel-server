package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"time"

	"github.com/Rahmannugar/consumel-server/internal/infra/emaildelivery"
	"github.com/Rahmannugar/consumel-server/internal/infra/jobops"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

var errCommandUsage = errors.New("usage: worker jobs list <email|outbox|allowance> | jobs show <kind> <uuid> | jobs recover email <uuid>")

func runJobCommand(args []string, pool *pgxpool.Pool, logger *slog.Logger) error {
	if len(args) < 3 || args[0] != "jobs" {
		return errCommandUsage
	}
	action, kind := args[1], args[2]
	var id *uuid.UUID
	switch {
	case action == "list" && len(args) == 3:
	case len(args) == 4 && (action == "show" || (action == "recover" && kind == "email")):
		value, err := uuid.Parse(args[3])
		if err != nil || value == uuid.Nil {
			return errCommandUsage
		}
		id = &value
	default:
		return errCommandUsage
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if action == "recover" {
		started := time.Now()
		err := emaildelivery.RecoverDispatch(ctx, pool, *id)
		outcome := "queued"
		if err != nil {
			outcome = "unconfirmed"
		}
		if errors.Is(err, emaildelivery.ErrRecoveryUnavailable) {
			outcome = "refused"
		}
		logger.InfoContext(ctx, "Email dispatch recovery requested", "event", "email.recovery.requested", "operation", "email.delivery.recover", "delivery_id", id.String(), "outcome", outcome, "duration_ms", time.Since(started).Milliseconds())
		return err
	}
	report, err := jobops.Inspect(ctx, pool, kind, id)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(report)
}
