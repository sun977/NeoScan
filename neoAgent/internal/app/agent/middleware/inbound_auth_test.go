package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"neoagent/internal/app/agent/auth"
)

const (
	testMasterKey  = "test-master-key-0123456789"
	testMonitorKey = "test-monitor-key-0123456789"
)

func testInboundConfig() *auth.Config {
	return &auth.Config{
		Mode:   "api_key",
		Header: "X-API-Key",
		Keys: []auth.KeyEntry{
			{ID: "master", Key: testMasterKey, Scopes: []string{auth.ScopeTaskRead, auth.ScopeTaskControl}},
			{ID: "monitor", Key: testMonitorKey, Scopes: []string{auth.ScopeTaskRead}},
		},
	}
}

func newInboundTestRouter(cfg *auth.Config) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	mw := NewInboundAuth(cfg, "/api/v1/task")

	task := r.Group("/api/v1/task")
	task.Use(mw.Handler())
	task.GET("/list", mw.RequireScope(auth.ScopeTaskRead), func(c *gin.Context) {
		p, _ := PrincipalFromContext(c)
		id := ""
		if p != nil {
			id = p.ID
		}
		c.JSON(http.StatusOK, gin.H{"principal": id})
	})
	task.POST("/stop", mw.RequireScope(auth.ScopeTaskControl), func(c *gin.Context) {
		p, _ := PrincipalFromContext(c)
		id := ""
		if p != nil {
			id = p.ID
		}
		c.JSON(http.StatusOK, gin.H{"principal": id})
	})

	r.GET("/health", mw.Handler(), func(c *gin.Context) { c.Status(http.StatusOK) })
	r.GET("/healthcheck", mw.Handler(), func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func performInboundRequest(r *gin.Engine, method, path, key, remoteAddr string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if remoteAddr != "" {
		req.RemoteAddr = remoteAddr
	} else {
		req.RemoteAddr = "192.0.2.1:1234"
	}
	if key != "" {
		req.Header.Set("X-API-Key", key)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestInboundAuth_UnconfiguredReturns503(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := newInboundTestRouter(nil)
	w := performInboundRequest(r, http.MethodGet, "/api/v1/task/list", "", "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "未配置入站鉴权") {
		t.Fatalf("body should mention 未配置入站鉴权: %s", w.Body.String())
	}
}

func TestInboundAuth_UnsupportedConfigReturns503(t *testing.T) {
	cfg := testInboundConfig()
	cfg.Mode = "jwt"
	mw := NewInboundAuth(cfg, "/api/v1/task")
	if mw.Err() == nil {
		t.Fatal("unsupported mode should produce config error")
	}
	r := newInboundTestRouter(cfg)
	w := performInboundRequest(r, http.MethodGet, "/api/v1/task/list", testMasterKey, "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503; body=%s", w.Code, w.Body.String())
	}
}

func TestInboundAuth_APIKeyAndScopes(t *testing.T) {
	r := newInboundTestRouter(testInboundConfig())

	tests := []struct {
		name       string
		method     string
		path       string
		key        string
		headers    map[string]string
		wantStatus int
	}{
		{name: "missing key", method: http.MethodGet, path: "/api/v1/task/list", wantStatus: http.StatusUnauthorized},
		{name: "wrong key", method: http.MethodGet, path: "/api/v1/task/list", key: "wrong-key", wantStatus: http.StatusUnauthorized},
		{name: "bearer not accepted", method: http.MethodGet, path: "/api/v1/task/list", headers: map[string]string{"Authorization": "Bearer " + testMasterKey}, wantStatus: http.StatusUnauthorized},
		{name: "master read", method: http.MethodGet, path: "/api/v1/task/list", key: testMasterKey, wantStatus: http.StatusOK},
		{name: "monitor read", method: http.MethodGet, path: "/api/v1/task/list", key: testMonitorKey, wantStatus: http.StatusOK},
		{name: "monitor cannot control", method: http.MethodPost, path: "/api/v1/task/stop", key: testMonitorKey, wantStatus: http.StatusForbidden},
		{name: "master control", method: http.MethodPost, path: "/api/v1/task/stop", key: testMasterKey, wantStatus: http.StatusOK},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performInboundRequest(r, tt.method, tt.path, tt.key, "", tt.headers)
			if w.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tt.wantStatus, w.Body.String())
			}
		})
	}
}

func TestInboundAuth_IPWhitelistUsesRemoteAddr(t *testing.T) {
	cfg := testInboundConfig()
	cfg.WhitelistIPs = []string{"192.0.2.0/24"}
	r := newInboundTestRouter(cfg)

	if w := performInboundRequest(r, http.MethodGet, "/api/v1/task/list", testMasterKey, "192.0.2.10:1234", nil); w.Code != http.StatusOK {
		t.Fatalf("allowed IP status = %d; body=%s", w.Code, w.Body.String())
	}
	// 非白名单来源，即使伪造 X-Forwarded-For 也不应放行
	w := performInboundRequest(r, http.MethodGet, "/api/v1/task/list", testMasterKey, "203.0.113.10:1234", map[string]string{"X-Forwarded-For": "192.0.2.10"})
	if w.Code != http.StatusForbidden {
		t.Fatalf("denied IP status = %d, want 403; body=%s", w.Code, w.Body.String())
	}
}

func TestInboundAuth_SkipPathsCannotBypassTask(t *testing.T) {
	cfg := testInboundConfig()
	cfg.SkipPaths = []string{"/api/v1/task/list", "/health"}
	r := newInboundTestRouter(cfg)

	// Task 路径不可被 SkipPaths 跳过：无 Key 仍应 401
	if w := performInboundRequest(r, http.MethodGet, "/api/v1/task/list", "", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("Task path was skipped unexpectedly: status=%d body=%s", w.Code, w.Body.String())
	}
	// 非受保护路径可被精确跳过
	if w := performInboundRequest(r, http.MethodGet, "/health", "", "", nil); w.Code != http.StatusOK {
		t.Fatalf("health skip status=%d body=%s", w.Code, w.Body.String())
	}
	// /health 不应宽泛匹配 /healthcheck
	if w := performInboundRequest(r, http.MethodGet, "/healthcheck", "", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("prefix skip too broad: status=%d body=%s", w.Code, w.Body.String())
	}
}
