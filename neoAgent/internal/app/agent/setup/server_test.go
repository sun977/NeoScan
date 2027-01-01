package setup

import (
	"testing"
	"time"

	"neoagent/internal/config"
)

func TestCreateMiddlewareConfig_MapsInboundAuth(t *testing.T) {
	cfg := &config.Config{
		Middleware: &config.MiddlewareConfig{
			InboundAuth: &config.InboundAuthConfig{
				Mode:   "api_key",
				Header: "X-API-Key",
				Keys: []config.InboundAPIKeyConfig{
					{ID: "master", Key: "secret-key", Scopes: []string{"task:read", "task:control"}},
				},
				WhitelistIPs: []string{"192.0.2.0/24"},
				SkipPaths:    []string{"/health"},
			},
		},
	}

	mw := createMiddlewareConfig(cfg)
	if mw.InboundAuth == nil {
		t.Fatal("InboundAuth was not mapped")
	}
	if mw.InboundAuth.Mode != "api_key" || mw.InboundAuth.Header != "X-API-Key" {
		t.Fatalf("mode/header = %q/%q", mw.InboundAuth.Mode, mw.InboundAuth.Header)
	}
	if len(mw.InboundAuth.Keys) != 1 || mw.InboundAuth.Keys[0].ID != "master" || mw.InboundAuth.Keys[0].Key != "secret-key" {
		t.Fatalf("keys = %+v", mw.InboundAuth.Keys)
	}
	if len(mw.InboundAuth.Keys[0].Scopes) != 2 {
		t.Fatalf("scopes = %+v", mw.InboundAuth.Keys[0].Scopes)
	}
	if len(mw.InboundAuth.WhitelistIPs) != 1 || len(mw.InboundAuth.SkipPaths) != 1 {
		t.Fatalf("whitelist/skip = %+v/%+v", mw.InboundAuth.WhitelistIPs, mw.InboundAuth.SkipPaths)
	}
}

func TestCreateMiddlewareConfig_NoInboundAuthStaysNil(t *testing.T) {
	mw := createMiddlewareConfig(&config.Config{})
	if mw.InboundAuth != nil {
		t.Fatalf("InboundAuth = %+v, want nil", mw.InboundAuth)
	}
}

func TestCreateMiddlewareConfig_MapsLoggingCORSAndRateLimit(t *testing.T) {
	cfg := &config.Config{
		Middleware: &config.MiddlewareConfig{
			Logging: &config.LoggingConfig{
				EnableRequestLog:     true,
				EnableResponseLog:    true,
				LogRequestBody:       true,
				LogResponseBody:      true,
				SlowRequestThreshold: 3 * time.Second,
				MaxRequestBodySize:   4096,
				MaxResponseBodySize:  8192,
				SkipPaths:            []string{"/health"},
			},
			CORS: &config.CORSConfig{
				Enabled:          true,
				AllowAllOrigins:  false,
				AllowOrigins:     []string{"https://example.com"},
				AllowMethods:     []string{"GET"},
				AllowHeaders:     []string{"X-API-Key"},
				ExposeHeaders:    []string{"X-Request-ID"},
				AllowCredentials: true,
				MaxAge:           2 * time.Hour,
			},
			RateLimit: &config.RateLimitConfig{
				Enabled:           true,
				RequestsPerSecond: 10,
				BurstSize:         20,
				WindowSize:        time.Minute,
				Strategy:          "sliding_window",
				SkipPaths:         []string{"/health"},
				SkipIPs:           []string{"127.0.0.1"},
				Message:           "too many requests",
				StatusCode:        429,
			},
		},
	}

	mw := createMiddlewareConfig(cfg)
	if mw.Logging == nil || mw.Logging.SlowRequestThreshold != 3*time.Second ||
		mw.Logging.MaxRequestBodySize != 4096 || mw.Logging.MaxResponseBodySize != 8192 {
		t.Fatalf("logging = %+v", mw.Logging)
	}
	if mw.CORS == nil || mw.CORS.MaxAge != 2*time.Hour || len(mw.CORS.AllowOrigins) != 1 {
		t.Fatalf("cors = %+v", mw.CORS)
	}
	if mw.RateLimit == nil || mw.RateLimit.RequestsPerSecond != 10 ||
		mw.RateLimit.BurstSize != 20 || mw.RateLimit.WindowSize != time.Minute ||
		mw.RateLimit.Strategy != "sliding_window" || mw.RateLimit.StatusCode != 429 {
		t.Fatalf("rate limit = %+v", mw.RateLimit)
	}
}
