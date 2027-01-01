package auth

import (
	"errors"
	"net/http/httptest"
	"testing"
)

func TestAPIKeyAuthenticator_Authenticate(t *testing.T) {
	cfg := &Config{
		Mode:   "api_key",
		Header: "X-API-Key",
		Keys: []KeyEntry{
			{ID: "master", Key: "master-secret-key", Scopes: []string{ScopeTaskRead, ScopeTaskControl}},
			{ID: "monitor", Key: "monitor-secret-key", Scopes: []string{ScopeTaskRead}},
		},
	}
	a, err := NewAPIKeyAuthenticator(cfg)
	if err != nil {
		t.Fatalf("NewAPIKeyAuthenticator() error = %v", err)
	}

	req := httptest.NewRequest("GET", "/api/v1/task/list", nil)
	req.Header.Set("X-API-Key", "master-secret-key")
	p, err := a.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if p.ID != "master" || !p.HasScope(ScopeTaskRead) || !p.HasScope(ScopeTaskControl) {
		t.Fatalf("principal = %+v", p)
	}

	// 错误 Key → 未认证
	req = httptest.NewRequest("GET", "/api/v1/task/list", nil)
	req.Header.Set("X-API-Key", "wrong")
	if _, err := a.Authenticate(req); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("wrong key error = %v, want ErrUnauthenticated", err)
	}

	// Authorization: Bearer 不是本阶段 API Key 入口
	req = httptest.NewRequest("GET", "/api/v1/task/list", nil)
	req.Header.Set("Authorization", "Bearer master-secret-key")
	if _, err := a.Authenticate(req); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("Authorization header must not be accepted; err = %v", err)
	}
}

func TestAPIKeyAuthenticator_CustomHeaderAndDefaults(t *testing.T) {
	a, err := NewAPIKeyAuthenticator(&Config{
		Header: "X-Custom-Key",
		Keys:   []KeyEntry{{Key: "secret"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.Header() != "X-Custom-Key" {
		t.Fatalf("header = %q", a.Header())
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Custom-Key", "secret")
	p, err := a.Authenticate(req)
	if err != nil || p.ID != "api-key-1" {
		t.Fatalf("p=%+v err=%v", p, err)
	}

	// 默认 header 为 X-API-Key，空 mode 兼容为 api_key
	a, err = NewAPIKeyAuthenticator(&Config{Keys: []KeyEntry{{ID: "master", Key: "secret"}}})
	if err != nil {
		t.Fatal(err)
	}
	if a.Header() != "X-API-Key" {
		t.Fatalf("default header = %q", a.Header())
	}
}

func TestNewAPIKeyAuthenticator_ConfigValidation(t *testing.T) {
	if _, err := NewAPIKeyAuthenticator(nil); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nil config error = %v", err)
	}
	if _, err := NewAPIKeyAuthenticator(&Config{}); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("empty keys error = %v", err)
	}
	if _, err := NewAPIKeyAuthenticator(&Config{Mode: "jwt", Keys: []KeyEntry{{Key: "secret"}}}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("unsupported mode error = %v", err)
	}
	if _, err := NewAPIKeyAuthenticator(&Config{Mode: "api_key", Keys: []KeyEntry{{ID: "empty"}}}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("empty key error = %v", err)
	}
}
