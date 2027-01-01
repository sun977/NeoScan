package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("create dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func minimalConfigYAML(t *testing.T, dir string, port int, token string) string {
	t.Helper()
	return fmt.Sprintf(`app:
  environment: "development"
server:
  host: "127.0.0.1"
  port: %d
  read_timeout: "7s"
  write_timeout: "8s"
  idle_timeout: "9s"
database:
  type: "sqlite"
master:
  address: "localhost"
  port: 8123
  protocol: "http"
  token_secret: %q
agent:
  id: "test-agent"
  work_dir: %q
  temp_dir: %q
  log_dir: %q
  data_dir: %q
`, port, token,
		filepath.Join(dir, "work"),
		filepath.Join(dir, "temp"),
		filepath.Join(dir, "logs"),
		filepath.Join(dir, "data"),
	)
}

func TestLoadConfigFromFile_SampleConfig(t *testing.T) {
	samplePath, err := filepath.Abs("../../configs/config.yaml")
	if err != nil {
		t.Fatalf("resolve sample path: %v", err)
	}
	t.Chdir(t.TempDir())
	cfg, err := LoadConfigFromFile(samplePath)
	if err != nil {
		t.Fatalf("load sample config: %v", err)
	}
	if filepath.Clean(cfg.SourceFile) != filepath.Clean(samplePath) {
		t.Fatalf("SourceFile = %q, want %q", cfg.SourceFile, samplePath)
	}

	if cfg.Server == nil || cfg.Server.Host != "0.0.0.0" || cfg.Server.Port != 8321 ||
		cfg.Server.ReadTimeout != 30*time.Second || cfg.Server.IdleTimeout != 60*time.Second {
		t.Fatalf("server = %+v", cfg.Server)
	}
	if cfg.Master == nil || cfg.Master.Address != "localhost" || cfg.Master.Port != 8123 ||
		cfg.Master.Protocol != "http" || cfg.Master.TokenSecret != "" ||
		cfg.Master.TLS.SkipVerify {
		t.Fatalf("master = %+v", cfg.Master)
	}
	if cfg.Agent == nil || cfg.Agent.TaskTimeout != 30*time.Minute ||
		cfg.Agent.Resources.CPU != "80%" || cfg.Agent.Resources.Memory != "2Gi" {
		t.Fatalf("agent = %+v", cfg.Agent)
	}
	if cfg.Middleware == nil || cfg.Middleware.InboundAuth == nil {
		t.Fatalf("middleware.inbound_auth was not loaded: %+v", cfg.Middleware)
	}
	inbound := cfg.Middleware.InboundAuth
	if inbound.Mode != "api_key" || inbound.Header != "X-API-Key" || len(inbound.Keys) != 0 {
		t.Fatalf("inbound_auth = %+v", inbound)
	}
	if cfg.Middleware.Logging == nil || cfg.Middleware.Logging.MaxRequestBodySize != 1024 ||
		cfg.Middleware.Logging.SlowRequestThreshold != time.Second ||
		len(cfg.Middleware.Logging.SkipPaths) != 2 {
		t.Fatalf("logging = %+v", cfg.Middleware.Logging)
	}
	if cfg.Middleware.CORS == nil || cfg.Middleware.CORS.MaxAge != 12*time.Hour {
		t.Fatalf("cors = %+v", cfg.Middleware.CORS)
	}
	if cfg.Middleware.RateLimit == nil || cfg.Middleware.RateLimit.WindowSize != time.Minute ||
		cfg.Middleware.RateLimit.StatusCode != 429 || cfg.Middleware.RateLimit.Strategy != "token_bucket" {
		t.Fatalf("rate_limit = %+v", cfg.Middleware.RateLimit)
	}
	if cfg.Database == nil || cfg.Database.Charset != "utf8mb4" ||
		cfg.Database.SlowThreshold != 200*time.Millisecond || cfg.Database.DSN != "data/agent.db" {
		t.Fatalf("database = %+v", cfg.Database)
	}
	if cfg.Executor == nil || cfg.Executor.Default != "system" || len(cfg.Executor.Types) != 4 ||
		cfg.Executor.ResourceLimits == nil {
		t.Fatalf("executor = %+v", cfg.Executor)
	}
	if cfg.Monitor == nil || cfg.Monitor.Interval != 30*time.Second ||
		cfg.Monitor.RetentionPeriod != 24*time.Hour || len(cfg.Monitor.AlertRules) != 0 {
		t.Fatalf("monitor = %+v", cfg.Monitor)
	}
	if cfg.Security == nil || cfg.Security.JWTExpiration != 24*time.Hour {
		t.Fatalf("security = %+v", cfg.Security)
	}
	if cfg.Plugins == nil || cfg.Plugins.Enabled || cfg.Plugins.MaxConcurrent != 5 {
		t.Fatalf("plugins = %+v", cfg.Plugins)
	}
	if cfg.Scan == nil || cfg.Scan.Enabled || cfg.Scan.PortScan == nil ||
		cfg.Scan.PortScan.Interval != 4*time.Hour {
		t.Fatalf("scan = %+v", cfg.Scan)
	}
}

func TestSampleConfigYAML_StructureMatchesActiveModel(t *testing.T) {
	samplePath, err := filepath.Abs("../../configs/config.yaml")
	if err != nil {
		t.Fatalf("resolve sample path: %v", err)
	}
	data, err := os.ReadFile(samplePath)
	if err != nil {
		t.Fatalf("read sample: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse sample YAML: %v", err)
	}

	if _, ok := doc["inbound_auth"]; ok {
		t.Fatal("sample still has legacy top-level inbound_auth")
	}
	middleware, ok := doc["middleware"].(map[string]any)
	if !ok {
		t.Fatalf("middleware section missing: %T", doc["middleware"])
	}
	if _, ok := middleware["auth"]; ok {
		t.Fatal("sample still has legacy middleware.auth")
	}
	if _, ok := middleware["inbound_auth"]; !ok {
		t.Fatal("sample middleware.inbound_auth missing")
	}
	server, ok := doc["server"].(map[string]any)
	if !ok {
		t.Fatal("server section missing")
	}
	if _, ok := server["debug"]; ok {
		t.Fatal("sample still has removed server.debug")
	}
	if _, ok := server["enable_middleware"]; ok {
		t.Fatal("sample still has removed server.enable_middleware")
	}
	agent, ok := doc["agent"].(map[string]any)
	if !ok {
		t.Fatalf("agent section missing: %T", doc["agent"])
	}
	resources, ok := agent["resources"].(map[string]any)
	if !ok {
		t.Fatalf("agent.resources missing: %T", agent["resources"])
	}
	for _, legacy := range []string{"cpu_limit", "memory_limit", "disk_limit"} {
		if _, ok := resources[legacy]; ok {
			t.Fatalf("sample still has agent.resources.%s", legacy)
		}
	}
	monitor, ok := doc["monitor"].(map[string]any)
	if !ok {
		t.Fatalf("monitor section missing: %T", doc["monitor"])
	}
	if _, ok := monitor["alerts"]; ok {
		t.Fatal("sample still has legacy monitor.alerts")
	}
	if _, ok := monitor["alert_rules"]; !ok {
		t.Fatal("sample monitor.alert_rules missing")
	}
	for _, future := range []string{"database", "executor", "monitor", "security", "plugins", "scan"} {
		if _, ok := doc[future]; !ok {
			t.Fatalf("future section %q was dropped from sample", future)
		}
	}
}

func TestLoadConfigFromFile_MissingDoesNotFallback(t *testing.T) {
	envDir := t.TempDir()
	writeTestFile(t, filepath.Join(envDir, "config.yaml"), minimalConfigYAML(t, envDir, 9101, "env-secret"))
	t.Setenv("NEOAGENT_CONFIG_PATH", envDir)
	t.Chdir(t.TempDir())

	missing := filepath.Join(t.TempDir(), "missing.yaml")
	if _, err := LoadConfigFromFile(missing); err == nil {
		t.Fatal("expected explicit missing file to fail instead of falling back")
	}
}

func TestLoadConfig_EnvDirAndEnvValuePrecedence(t *testing.T) {
	envDir := t.TempDir()
	writeTestFile(t, filepath.Join(envDir, "config.yaml"), minimalConfigYAML(t, envDir, 9101, "file-secret"))
	cwd := t.TempDir()
	writeTestFile(t, filepath.Join(cwd, "configs", "config.yaml"), minimalConfigYAML(t, cwd, 9102, "cwd-secret"))
	t.Chdir(cwd)
	t.Setenv("NEOAGENT_CONFIG_PATH", envDir)
	t.Setenv("NEOAGENT_SERVER_PORT", "9999")
	t.Setenv("NEOAGENT_MASTER_TOKEN_SECRET", "env-secret")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if filepath.Clean(cfg.SourceFile) != filepath.Clean(filepath.Join(envDir, "config.yaml")) {
		t.Fatalf("SourceFile = %q, want env dir config.yaml", cfg.SourceFile)
	}
	if cfg.Server.Port != 9999 {
		t.Fatalf("server.port = %d, want env override 9999", cfg.Server.Port)
	}
	if cfg.Master.TokenSecret != "env-secret" {
		t.Fatalf("master.token_secret = %q, want env override", cfg.Master.TokenSecret)
	}
	if cfg.Server.ReadTimeout != 7*time.Second || cfg.Server.WriteTimeout != 8*time.Second {
		t.Fatalf("duration fields = %v/%v", cfg.Server.ReadTimeout, cfg.Server.WriteTimeout)
	}
}

func TestLoadConfig_DefaultPathIgnoresEnvSpecificFile(t *testing.T) {
	cwd := t.TempDir()
	writeTestFile(t, filepath.Join(cwd, "configs", "config.yaml"), minimalConfigYAML(t, cwd, 9201, "default-secret"))
	writeTestFile(t, filepath.Join(cwd, "configs", "config.production.yaml"), minimalConfigYAML(t, cwd, 9300, "production-secret"))
	t.Chdir(cwd)
	t.Setenv("NEOAGENT_CONFIG_PATH", "")
	t.Setenv("NEOAGENT_ENV", "production")

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("load default config: %v", err)
	}
	if cfg.Server.Port != 9201 {
		t.Fatalf("server.port = %d, want default config.yaml value 9201", cfg.Server.Port)
	}
	if cfg.Master.TokenSecret != "default-secret" {
		t.Fatalf("token_secret = %q, want config.yaml value", cfg.Master.TokenSecret)
	}
	if filepath.Base(cfg.SourceFile) != "config.yaml" {
		t.Fatalf("SourceFile = %q, want config.yaml", cfg.SourceFile)
	}
}

func TestLoadConfig_NoImplicitEnvSpecificFallback(t *testing.T) {
	cwd := t.TempDir()
	writeTestFile(t, filepath.Join(cwd, "configs", "config.production.yaml"), minimalConfigYAML(t, cwd, 9300, "production-secret"))
	t.Chdir(cwd)
	t.Setenv("NEOAGENT_CONFIG_PATH", "")
	t.Setenv("NEOAGENT_ENV", "production")

	if _, err := LoadConfig(); err == nil {
		t.Fatal("expected missing default config.yaml to fail; config.production.yaml must not be used implicitly")
	}
}
