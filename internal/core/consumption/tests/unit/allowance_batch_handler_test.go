package unit_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	auth "github.com/Rahmannugar/consumel-server/internal/authentication/models"
	authservices "github.com/Rahmannugar/consumel-server/internal/authentication/services"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/handlers"
	"github.com/Rahmannugar/consumel-server/internal/core/consumption/models"
	projects "github.com/Rahmannugar/consumel-server/internal/projects/models"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type batchAccess struct {
	key, user, project, sandbox, live uuid.UUID
}

func (a batchAccess) Authenticate(_ context.Context, header string) (auth.APIKeyContext, error) {
	if header != "Bearer test" {
		return auth.APIKeyContext{}, authservices.ErrInvalidAPIKey
	}
	return auth.APIKeyContext{APIKeyID: a.key, ProjectEnvironmentID: a.sandbox}, nil
}

func (a batchAccess) Resolve(r *http.Request) (auth.AuthenticatedTenant, error) {
	var tenant auth.AuthenticatedTenant
	if _, err := r.Cookie("session"); err != nil {
		return tenant, authservices.ErrUnauthenticated
	}
	tenant.User.ID = a.user
	return tenant, nil
}

func (a batchAccess) AccessibleEnvironment(_ context.Context, user, project uuid.UUID, name projects.ProjectEnvironmentName) (projects.ProjectEnvironment, error) {
	if user != a.user || project != a.project || name != projects.ProjectEnvironmentLive {
		return projects.ProjectEnvironment{}, projects.ErrProjectEnvironmentUnavailable
	}
	now := time.Now()
	return projects.ProjectEnvironment{ID: a.live, Name: name, ActivatedAt: &now}, nil
}

type batchRecorder struct {
	handlers.AllowancePlanService
	calls  int
	env    uuid.UUID
	key    string
	source models.BalanceMutationSource
	input  models.AllowanceBatchRequest
	err    error
}

func (s *batchRecorder) AssignBatch(_ context.Context, env uuid.UUID, key string, source models.BalanceMutationSource, input models.AllowanceBatchRequest) (models.AllowanceBatchResult, error) {
	s.calls++
	s.env, s.key, s.source, s.input = env, key, source, input
	return models.AllowanceBatchResult{Results: []models.AllowanceBatchItem{
		{CustomerID: "northwind", Status: "assigned"},
		{CustomerID: "lakeside", Status: "protected"},
	}}, s.err
}

func TestAllowanceBatchRoutesScopeActorAndPreservePartialOutcomes(t *testing.T) {
	a := batchAccess{key: uuid.New(), user: uuid.New(), project: uuid.New(), sandbox: uuid.New(), live: uuid.New()}
	s := &batchRecorder{}
	router := gin.New()
	handlers.RegisterAllowancePlanRoutes(router, a, a, a, s, slog.Default())
	const public = "/v1/allowance-plans/basic/assignments"
	dashboard := "/v1/projects/" + a.project.String() + "/environments/live/allowance-plans/basic/assignments"
	const body = `{"customerIds":["northwind","lakeside"],"version":2,"startsAt":"2026-12-01T09:00:00Z"}`
	post := func(path, body string, key, session bool) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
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
		path, body   string
		key, session bool
		code         int
	}{
		{public, body, false, true, 401},
		{dashboard, body, true, false, 401},
		{strings.Replace(dashboard, a.project.String(), uuid.NewString(), 1), body, true, true, 404},
		{public, body + "{}", true, false, 400},
		{public, `{"environment":"live"}`, true, false, 400},
		{public, strings.Repeat(" ", 161<<10) + body, true, false, 400},
	} {
		if w := post(tc.path, tc.body, tc.key, tc.session); w.Code != tc.code || s.calls != 0 {
			t.Fatalf("rejected request to %s returned %d, want %d and zero calls, got %d", tc.path, w.Code, tc.code, s.calls)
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
		w := post(tc.path, body, true, true)
		if w.Code != 200 || s.env != tc.env || s.source != tc.source || s.key != "basic" || s.input.Version != 2 || len(s.input.CustomerIDs) != 2 || s.input.StartsAt.IsZero() {
			t.Fatalf("unexpected scope or body for %s: status %d, call %+v", tc.path, w.Code, s)
		}
		var result models.AllowanceBatchResult
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil || len(result.Results) != 2 || result.Results[1].Status != "protected" || result.Results[1].CustomerID != "lakeside" {
			t.Fatalf("lost per-customer results: %s", w.Body)
		}
	}
	// Fifty long IDs can exceed the 8 KiB single-balance request limit.
	ids := make([]string, 50)
	for i := range ids {
		ids[i] = fmt.Sprintf("%03d%s", i, strings.Repeat("a", 252))
	}
	full := strings.Replace(body, `"northwind","lakeside"`, `"`+strings.Join(ids, `","`)+`"`, 1)
	if w := post(public, full, true, false); w.Code != 200 || len(s.input.CustomerIDs) != 50 {
		t.Fatalf("valid batch rejected: %s", w.Body)
	}
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{models.ErrAllowancePlanInvalid, 400, "invalid_allowance_batch"},
		{models.ErrAllowancePlanNotFound, 404, "allowance_plan_not_found"},
		{models.ErrAllowancePlanConflict, 409, "allowance_plan_version_conflict"},
	} {
		s.err = tc.err
		w := post(public, body, true, false)
		if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.code) || strings.Contains(w.Body.String(), "results") {
			t.Fatalf("%v: got %d %s", tc.err, w.Code, w.Body)
		}
	}
}
