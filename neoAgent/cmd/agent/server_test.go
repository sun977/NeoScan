package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"neoagent/internal/config"
)

func TestApplyMasterURL(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		wantErr  bool
		protocol string
		address  string
		port     int
	}{
		{name: "http ipv4", raw: "http://127.0.0.1:8123", protocol: "http", address: "127.0.0.1", port: 8123},
		{name: "https hostname", raw: "https://master.example.com:8443", protocol: "https", address: "master.example.com", port: 8443},
		{name: "uppercase scheme", raw: "HTTP://master.example.com:8123", protocol: "http", address: "master.example.com", port: 8123},
		{name: "ipv6", raw: "http://[::1]:8123", protocol: "http", address: "::1", port: 8123},
		{name: "trailing slash allowed", raw: "http://127.0.0.1:8123/", protocol: "http", address: "127.0.0.1", port: 8123},
		{name: "trim spaces", raw: "  https://127.0.0.1:9443  ", protocol: "https", address: "127.0.0.1", port: 9443},
		{name: "missing scheme", raw: "127.0.0.1:8123", wantErr: true},
		{name: "unsupported scheme", raw: "ftp://127.0.0.1:8123", wantErr: true},
		{name: "missing host", raw: "http://:8123", wantErr: true},
		{name: "missing port", raw: "http://127.0.0.1", wantErr: true},
		{name: "ipv6 missing port", raw: "http://[::1]", wantErr: true},
		{name: "port zero", raw: "http://127.0.0.1:0", wantErr: true},
		{name: "port too large", raw: "http://127.0.0.1:70000", wantErr: true},
		{name: "path not allowed", raw: "http://127.0.0.1:8123/api", wantErr: true},
		{name: "query not allowed", raw: "http://127.0.0.1:8123?x=1", wantErr: true},
		{name: "fragment not allowed", raw: "http://127.0.0.1:8123#frag", wantErr: true},
		{name: "userinfo not allowed", raw: "http://user:pass@127.0.0.1:8123", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &config.Config{Master: &config.MasterConfig{Protocol: "http", Address: "orig", Port: 1234}}
			err := applyMasterURL(cfg, tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("applyMasterURL(%q) succeeded, want error", tc.raw)
				}
				if cfg.Master.Protocol != "http" || cfg.Master.Address != "orig" || cfg.Master.Port != 1234 {
					t.Fatalf("config changed on error: %+v", cfg.Master)
				}
				return
			}
			if err != nil {
				t.Fatalf("applyMasterURL(%q): %v", tc.raw, err)
			}
			if cfg.Master.Protocol != tc.protocol || cfg.Master.Address != tc.address || cfg.Master.Port != tc.port {
				t.Fatalf("master = %+v, want %s/%s:%d", cfg.Master, tc.protocol, tc.address, tc.port)
			}
		})
	}
}

func TestApplyServerOverrides_TokenSecretOnly(t *testing.T) {
	cfg := &config.Config{
		Middleware: &config.MiddlewareConfig{
			InboundAuth: &config.InboundAuthConfig{
				Mode: "api_key",
				Keys: []config.InboundAPIKeyConfig{{ID: "master", Key: "inbound-key", Scopes: []string{"task:read"}}},
			},
		},
	}
	if err := applyServerOverrides(cfg, "", "registration-secret"); err != nil {
		t.Fatalf("applyServerOverrides: %v", err)
	}
	if cfg.Master == nil || cfg.Master.TokenSecret != "registration-secret" {
		t.Fatalf("master = %+v, want token secret set", cfg.Master)
	}
	if got := cfg.Middleware.InboundAuth.Keys[0].Key; got != "inbound-key" {
		t.Fatalf("inbound key was modified: %q", got)
	}
}

func TestLoadServerConfig_ConfigFileOverridesEnvPath(t *testing.T) {
	oldCfgFile := cfgFile
	t.Cleanup(func() { cfgFile = oldCfgFile })

	samplePath, err := filepath.Abs("../../configs/config.yaml")
	if err != nil {
		t.Fatalf("resolve sample: %v", err)
	}
	sampleData, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	envDir := t.TempDir()
	envConfig := strings.Replace(string(sampleData), "port: 8321", "port: 9555", 1)
	if envConfig == string(sampleData) {
		t.Fatal("sample server port anchor not found")
	}
	if err := os.WriteFile(filepath.Join(envDir, "config.yaml"), []byte(envConfig), 0o600); err != nil {
		t.Fatalf("write env config: %v", err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("NEOAGENT_CONFIG_PATH", envDir)

	cfgFile = samplePath
	cfg, err := loadServerConfig()
	if err != nil {
		t.Fatalf("load explicit config: %v", err)
	}
	if cfg.Server.Port != 8321 {
		t.Fatalf("server.port = %d, want explicit --config value 8321", cfg.Server.Port)
	}
	if filepath.Clean(cfg.SourceFile) != filepath.Clean(samplePath) {
		t.Fatalf("SourceFile = %q, want %q", cfg.SourceFile, samplePath)
	}

	cfgFile = ""
	cfg, err = loadServerConfig()
	if err != nil {
		t.Fatalf("load env config: %v", err)
	}
	if cfg.Server.Port != 9555 {
		t.Fatalf("server.port = %d, want NEOAGENT_CONFIG_PATH value 9555", cfg.Server.Port)
	}

	cfgFile = filepath.Join(t.TempDir(), "missing.yaml")
	if _, err := loadServerConfig(); err == nil {
		t.Fatal("missing --config file must fail instead of falling back to env path")
	}
}

func TestLoadServerConfig_EnvThenCLIOverride(t *testing.T) {
	oldCfgFile := cfgFile
	t.Cleanup(func() { cfgFile = oldCfgFile })

	samplePath, err := filepath.Abs("../../configs/config.yaml")
	if err != nil {
		t.Fatalf("resolve sample: %v", err)
	}
	t.Chdir(t.TempDir())
	t.Setenv("NEOAGENT_MASTER_ADDRESS", "env-master")
	t.Setenv("NEOAGENT_MASTER_PORT", "9001")
	t.Setenv("NEOAGENT_MASTER_TOKEN_SECRET", "env-secret")

	cfgFile = samplePath
	cfg, err := loadServerConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if cfg.Master.Address != "env-master" || cfg.Master.Port != 9001 || cfg.Master.TokenSecret != "env-secret" {
		t.Fatalf("env overrides not applied: %+v", cfg.Master)
	}
	if err := applyServerOverrides(cfg, "https://[::1]:7443", "cli-secret"); err != nil {
		t.Fatalf("apply CLI overrides: %v", err)
	}
	if cfg.Master.Protocol != "https" || cfg.Master.Address != "::1" || cfg.Master.Port != 7443 {
		t.Fatalf("CLI --master not applied: %+v", cfg.Master)
	}
	if cfg.Master.TokenSecret != "cli-secret" {
		t.Fatalf("CLI --token-secret not applied: %+v", cfg.Master)
	}
}
