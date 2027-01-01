package setup

import (
	"testing"

	"neoagent/internal/config"
)

func TestCreateMiddlewareConfig_MapsInboundAuth(t *testing.T) {
	cfg := &config.Config{
		InboundAuth: &config.InboundAuthConfig{
			Mode:   "api_key",
			Header: "X-API-Key",
			Keys: []config.InboundAPIKeyConfig{
				{ID: "master", Key: "secret-key", Scopes: []string{"task:read", "task:control"}},
			},
			WhitelistIPs: []string{"192.0.2.0/24"},
			SkipPaths:    []string{"/health"},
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
