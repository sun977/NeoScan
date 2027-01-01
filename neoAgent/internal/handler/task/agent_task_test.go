package task

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	serviceTask "neoagent/internal/service/task"
)

type stubTaskService struct {
	serviceTask.AgentTaskService // 嵌入接口，未覆盖的方法不会被这些测试调用

	tasks     []*serviceTask.Task
	task      *serviceTask.Task
	status    *serviceTask.TaskStatus
	getErr    error
	statusErr error
	stopErr   error
	stopID    string
}

func (s *stubTaskService) GetTaskList(ctx context.Context) ([]*serviceTask.Task, error) {
	return s.tasks, nil
}

func (s *stubTaskService) GetTask(ctx context.Context, taskID string) (*serviceTask.Task, error) {
	if s.getErr != nil {
		return nil, s.getErr
	}
	return s.task, nil
}

func (s *stubTaskService) GetTaskStatus(ctx context.Context, taskID string) (*serviceTask.TaskStatus, error) {
	if s.statusErr != nil {
		return nil, s.statusErr
	}
	return s.status, nil
}

func (s *stubTaskService) StopTask(ctx context.Context, taskID string) error {
	s.stopID = taskID
	return s.stopErr
}

func runHandlerRequest(t *testing.T, method, path, body string, h gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	c.Request = req
	h(c)
	return w
}

func TestTaskHandler_GetTaskListFilterAndPagination(t *testing.T) {
	svc := &stubTaskService{tasks: []*serviceTask.Task{
		{ID: "t1", Status: "running"},
		{ID: "t2", Status: "completed"},
		{ID: "t3", Status: "completed"},
	}}
	w := runHandlerRequest(t, http.MethodGet, "/api/v1/task/list?status=completed&page=1&size=1", "", NewAgentTaskHandler(svc).GetTaskList)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, `"t2"`) || strings.Contains(body, `"t1"`) || strings.Contains(body, `"t3"`) {
		t.Fatalf("unexpected filtered/paginated body: %s", body)
	}
	if !strings.Contains(body, `"total":2`) {
		t.Fatalf("total should be 2 after status filter: %s", body)
	}
}

func TestTaskHandler_GetTaskAndStatusNotFound(t *testing.T) {
	svc := &stubTaskService{
		getErr:    fmt.Errorf("%w: missing", serviceTask.ErrTaskNotFound),
		statusErr: fmt.Errorf("%w: missing", serviceTask.ErrTaskNotFound),
	}
	h := NewAgentTaskHandler(svc)

	r := gin.New()
	r.GET("/api/v1/task/:id", h.GetTask)
	r.GET("/api/v1/task/:id/status", h.GetTaskStatus)
	for _, path := range []string{"/api/v1/task/missing", "/api/v1/task/missing/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404; body=%s", path, w.Code, w.Body.String())
		}
	}
}

func TestTaskHandler_GetTaskSuccessUsesIDParam(t *testing.T) {
	now := time.Now()
	svc := &stubTaskService{task: &serviceTask.Task{ID: "abc", Status: "running", StartedAt: &now}}
	h := NewAgentTaskHandler(svc)
	r := gin.New()
	r.GET("/api/v1/task/:id", h.GetTask)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/task/abc", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"abc"`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestTaskHandler_StopAndCancel(t *testing.T) {
	svc := &stubTaskService{}
	h := NewAgentTaskHandler(svc)
	r := gin.New()
	r.POST("/api/v1/task/stop", h.StopTask)
	r.POST("/api/v1/task/cancel", h.CancelTask)

	// 现有路由是 POST /task/stop，task_id 通过 JSON body 传入
	req := httptest.NewRequest(http.MethodPost, "/api/v1/task/stop", strings.NewReader(`{"task_id":"t1"}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || svc.stopID != "t1" {
		t.Fatalf("stop status=%d stopID=%q body=%s", w.Code, svc.stopID, w.Body.String())
	}

	// query 方式也兼容
	req = httptest.NewRequest(http.MethodPost, "/api/v1/task/cancel?task_id=t2", nil)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || svc.stopID != "t2" {
		t.Fatalf("cancel status=%d stopID=%q body=%s", w.Code, svc.stopID, w.Body.String())
	}
}

func TestTaskHandler_StopErrors(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		wantCode int
	}{
		{name: "not found", err: fmt.Errorf("%w: t1", serviceTask.ErrTaskNotFound), wantCode: http.StatusNotFound},
		{name: "not running", err: fmt.Errorf("%w: t1", serviceTask.ErrTaskNotRunning), wantCode: http.StatusConflict},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &stubTaskService{stopErr: tc.err}
			h := NewAgentTaskHandler(svc)
			r := gin.New()
			r.POST("/api/v1/task/stop", h.StopTask)
			req := httptest.NewRequest(http.MethodPost, "/api/v1/task/stop", strings.NewReader(`{"task_id":"t1"}`))
			req.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			if w.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.wantCode, w.Body.String())
			}
		})
	}
}

func TestTaskHandler_StopMissingTaskID(t *testing.T) {
	h := NewAgentTaskHandler(&stubTaskService{})
	r := gin.New()
	r.POST("/api/v1/task/stop", h.StopTask)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/task/stop", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%s", w.Code, w.Body.String())
	}
}

func TestTaskHandler_UnsupportedEndpointsReturn501(t *testing.T) {
	h := NewAgentTaskHandler(&stubTaskService{})
	cases := []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodPost, "/task/create", "{}"},
		{http.MethodPost, "/task/start", "{}"},
		{http.MethodPost, "/task/pause", "{}"},
		{http.MethodPost, "/task/resume", "{}"},
		{http.MethodGet, "/task/list2", ""},
		{http.MethodGet, "/task/x/progress", ""},
		{http.MethodGet, "/task/x/result", ""},
		{http.MethodGet, "/task/x/logs", ""},
		{http.MethodPut, "/task/x/config", "{}"},
		{http.MethodPut, "/task/x/priority", "{}"},
		{http.MethodGet, "/task/queue", ""},
		{http.MethodPost, "/task/queue/clear", "{}"},
		{http.MethodGet, "/task/stats", ""},
		{http.MethodGet, "/task/metrics", ""},
	}
	// 方法值表：每个接口都应以 501 + 待实现返回
	handlers := map[string]gin.HandlerFunc{
		"CREATE": h.CreateTask, "START": h.StartTask, "PAUSE": h.PauseTask, "RESUME": h.ResumeTask,
		"PROGRESS": h.GetTaskProgress, "RESULT": h.GetTaskResult, "LOGS": h.GetTaskLogs,
		"CONFIG": h.UpdateTaskConfig, "PRIORITY": h.UpdateTaskPriority, "QUEUE": h.GetTaskQueue,
		"QUEUE_CLEAR": h.ClearTaskQueue, "STATS": h.GetTaskStats, "METRICS": h.GetTaskMetrics,
		"LIST_TASKS": h.ListTasks, "GET_LOG": h.GetTaskLog, "CLEANUP": h.CleanupTask, "DELETE": h.DeleteTask,
	}
	keyByCase := []string{
		"CREATE", "START", "PAUSE", "RESUME", "LIST_TASKS", "PROGRESS", "RESULT", "LOGS",
		"CONFIG", "PRIORITY", "QUEUE", "QUEUE_CLEAR", "STATS", "METRICS",
	}
	for i, tc := range cases {
		handler := handlers[keyByCase[i]]
		w := runHandlerRequest(t, tc.method, tc.path, tc.body, handler)
		if w.Code != http.StatusNotImplemented {
			t.Fatalf("%s %s status = %d, want 501; body=%s", tc.method, tc.path, w.Code, w.Body.String())
		}
		if !strings.Contains(w.Body.String(), "待实现") {
			t.Fatalf("%s %s body missing 待实现: %s", tc.method, tc.path, w.Body.String())
		}
	}
	// 额外覆盖未在路由表中列出的不支持接口
	for _, handler := range []gin.HandlerFunc{h.GetTaskLog, h.CleanupTask, h.DeleteTask} {
		w := runHandlerRequest(t, http.MethodPost, "/task/x", "", handler)
		if w.Code != http.StatusNotImplemented || !strings.Contains(w.Body.String(), "待实现") {
			t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
		}
	}
}

// 确认 sentinel 错误仍可被 errors.Is 识别（服务层与 handler 的契约）。
func TestTaskHandler_SentinelErrors(t *testing.T) {
	if !errors.Is(fmt.Errorf("%w: x", serviceTask.ErrTaskNotFound), serviceTask.ErrTaskNotFound) {
		t.Fatal("sentinel wrapping broken")
	}
}
