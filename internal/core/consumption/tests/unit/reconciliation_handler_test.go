package unit_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Rahmannugar/consumel-server/internal/common/httpresponse"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/handlers"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/services"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type reconciliationRecorder struct {
	env, event    uuid.UUID
	source        models.BalanceMutationSource
	reason        string
	reads, writes int
	replayed      bool
	err           error
}

func (s *reconciliationRecorder) Get(_ context.Context, env, event uuid.UUID) (models.Reconciliation, error) {
	s.reads++
	s.env, s.event = env, event
	return models.Reconciliation{Status: "eligible"}, s.err
}

func (s *reconciliationRecorder) Reconcile(_ context.Context, env, event uuid.UUID, source models.BalanceMutationSource, input models.ReconciliationRequest) (models.Reconciliation, bool, error) {
	s.writes++
	s.env, s.event, s.source, s.reason = env, event, source, input.Reason
	return models.Reconciliation{Status: "reconciled"}, s.replayed, s.err
}

func TestReconciliationRoutes(t *testing.T) {
	a := batchAccess{key: uuid.New(), user: uuid.New(), project: uuid.New(), sandbox: uuid.New(), live: uuid.New()}
	event := uuid.New()
	s := &reconciliationRecorder{}
	router := gin.New()
	handlers.RegisterReconciliationRoutes(router, a, a, a, services.NewReconciliationService(s), slog.Default())
	path := "/events/" + event.String() + "/reconciliation"
	public := "/v1" + path
	dashboard := "/v1/projects/" + a.project.String() + "/environments/live" + path
	const body = `{"reason":"  Export failed  "}`
	request := func(method, path, body string, key, session bool) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if key {
			r.Header.Set("Authorization", "Bearer test")
		}
		if session {
			r.AddCookie(&http.Cookie{Name: "session", Value: "test"})
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	for _, tc := range []struct {
		method, path, body string
		key, session       bool
		code               int
	}{
		{"GET", public, "", false, true, 401},
		{"PUT", public, body, false, true, 401},
		{"GET", dashboard, "", true, false, 401},
		{"PUT", dashboard, body, true, false, 401},
		{"PUT", strings.Replace(dashboard, a.project.String(), uuid.NewString(), 1), body, true, true, 404},
		{"GET", strings.Replace(public, event.String(), "invalid", 1), "", true, false, 400},
		{"PUT", strings.Replace(public, event.String(), uuid.Nil.String(), 1), body, true, false, 400},
		{"PUT", public, body + "{}", true, false, 400},
		{"PUT", public, `{"reason":"   "}`, true, false, 400},
		{"PUT", public, `{"reason":"` + strings.Repeat("界", 241) + `"}`, true, false, 400},
		{"PUT", public, `{"reason":"Export failed","quantity":10}`, true, false, 400},
		{"PUT", public, strings.Repeat(" ", 8<<10) + body, true, false, 400},
	} {
		if w := request(tc.method, tc.path, tc.body, tc.key, tc.session); w.Code != tc.code || s.reads+s.writes != 0 {
			t.Fatalf("%s %s returned %d, want %d with zero calls, got %+v", tc.method, tc.path, w.Code, tc.code, s)
		}
	}
	for _, tc := range []struct {
		path   string
		env    uuid.UUID
		source models.BalanceMutationSource
	}{
		{public, a.sandbox, models.BalanceMutationSource{Type: models.BalanceSourceAPIKey, ActorID: a.key}},
		{dashboard, a.live, models.BalanceMutationSource{Type: models.BalanceSourceDashboardUser, ActorID: a.user}},
	} {
		*s = reconciliationRecorder{}
		w := request("GET", tc.path, "", true, true)
		if w.Code != 200 || s.reads != 1 || s.writes != 0 || s.env != tc.env || s.event != event || !strings.Contains(w.Body.String(), `"status":"eligible"`) {
			t.Fatalf("unexpected GET %s response %d %s and calls %+v", tc.path, w.Code, w.Body, s)
		}
		for i, header := range []string{"", "true"} {
			s.replayed = i == 1
			w = request("PUT", tc.path, body, true, true)
			if w.Code != 200 || w.Header().Get("Idempotency-Replayed") != header ||
				s.writes != i+1 || s.env != tc.env || s.event != event || s.source != tc.source ||
				s.reason != "Export failed" || !strings.Contains(w.Body.String(), `"status":"reconciled"`) {
				t.Fatalf("unexpected PUT %s response %d %s and calls %+v", tc.path, w.Code, w.Body, s)
			}
		}
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{models.ErrReconciliationInvalid, 400, "invalid_reconciliation"},
		{models.ErrReconciliationNotFound, 404, "event_not_found"},
		{models.ErrReconciliationDenied, 409, "reconciliation_denied"},
		{models.ErrReconciliationConflict, 409, "reconciliation_conflict"},
		{models.ErrReconciliationReview, 409, "reconciliation_review_required"},
		{errors.New("private database detail"), 500, "reconciliation_failed"},
	} {
		s.err = tc.err
		w := request("PUT", public, body, true, false)
		var failure httpresponse.Error
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != tc.status || failure.Error.Code != tc.code ||
			w.Header().Get("Idempotency-Replayed") != "" || strings.Contains(w.Body.String(), "private database detail") {
			t.Fatalf("unexpected error response for %s: %d %s", tc.err, w.Code, w.Body)
		}
	}
}
