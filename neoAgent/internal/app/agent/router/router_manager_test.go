package router

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"neoagent/internal/app/agent/auth"
	serviceTask "neoagent/internal/service/task"
)

const (
	routerTestMasterKey  = "router-test-master-key-0123456789"
	routerTestMonitorKey = "router-test-monitor-key-0123456789"
)

type routerStubTaskService struct {
	serviceTask.AgentTaskService
	tasks  []*serviceTask.Task
	stopID string
}

func (s *routerStubTaskService) GetTaskList(ctx context.Context) ([]*serviceTask.Task, error) {
	return s.tasks, nil
}

func (s *routerStubTaskService) StopTask(ctx context.Context, taskID string) error {
	s.stopID = taskID
	return nil
}

func newTaskAuthTestRouter(inbound *auth.Config, stub *routerStubTaskService) *Router {
	cfg := &RouterConfig{
		Debug:            false,
		APIVersion:       "v1",
		Prefix:           "/api",
		EnableMiddleware: true,
		MiddlewareConfig: &MiddlewareConfig{InboundAuth: inbound},
	}
	return NewRouter(cfg, stub)
}

func TestTaskRoutes_UnconfiguredAuthReturns503(t *testing.T) {
	r := newTaskAuthTestRouter(nil, &routerStubTaskService{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/task/list", nil)
	w := httptest.NewRecorder()
	r.GetEngine().ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "未配置入站鉴权") {
		t.Fatalf("body missing unconfigured message: %s", w.Body.String())
	}
}

func TestTaskRoutes_RequireAPIKeyAndScope(t *testing.T) {
	cfg := &auth.Config{
		Mode:   "api_key",
		Header: "X-API-Key",
		Keys: []auth.KeyEntry{
			{ID: "master", Key: routerTestMasterKey, Scopes: []string{auth.ScopeTaskRead, auth.ScopeTaskControl}},
			{ID: "monitor", Key: routerTestMonitorKey, Scopes: []string{auth.ScopeTaskRead}},
		},
	}
	stub := &routerStubTaskService{tasks: []*serviceTask.Task{{ID: "t1", Status: "running"}}}
	r := newTaskAuthTestRouter(cfg, stub)

	do := func(method, path, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if key != "" {
			req.Header.Set("X-API-Key", key)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		r.GetEngine().ServeHTTP(w, req)
		return w
	}

	if w := do(http.MethodGet, "/api/v1/task/list", "", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no key status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do(http.MethodGet, "/api/v1/task/list", routerTestMonitorKey, ""); w.Code != http.StatusOK {
		t.Fatalf("monitor read status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/api/v1/task/stop", routerTestMonitorKey, `{"task_id":"t1"}`); w.Code != http.StatusForbidden {
		t.Fatalf("monitor control status=%d body=%s", w.Code, w.Body.String())
	}
	if w := do(http.MethodPost, "/api/v1/task/stop", routerTestMasterKey, `{"task_id":"t1"}`); w.Code != http.StatusOK || stub.stopID != "t1" {
		t.Fatalf("master control status=%d stopID=%q body=%s", w.Code, stub.stopID, w.Body.String())
	}
}
