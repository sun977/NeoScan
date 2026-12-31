package vuln

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"neoagent/internal/core/model"
	"neoagent/internal/core/scanner/vuln/engine"
	"neoagent/internal/core/scanner/vuln/result"
)

type fakeVulnEngine struct {
	checkErr   error
	scanErr    error
	outcome    *engine.ScanOutcome
	lastReq    engine.ScanRequest
	lastPath   string
	scanCalled bool
}

func (f *fakeVulnEngine) Name() string { return "fake" }

func (f *fakeVulnEngine) Check(ctx context.Context) error { return f.checkErr }

func (f *fakeVulnEngine) Scan(ctx context.Context, req engine.ScanRequest) (*engine.ScanOutcome, error) {
	f.scanCalled = true
	f.lastReq = req
	return f.outcome, f.scanErr
}

func newTestScanner(f *fakeVulnEngine) *VulnScanner {
	s := NewVulnScanner()
	s.newEngine = func(nucleiPath string) engine.Engine {
		f.lastPath = nucleiPath
		return f
	}
	return s
}

func TestVulnScanner_Name(t *testing.T) {
	if got := NewVulnScanner().Name(); got != model.TaskTypeVulnScan {
		t.Fatalf("Name() = %q, want vuln_scan", got)
	}
}

func TestVulnScanner_Run_Basic(t *testing.T) {
	f := &fakeVulnEngine{
		outcome: &engine.ScanOutcome{
			OutputLines:  3,
			SkippedLines: 1,
			Findings: []*result.VulnFinding{
				{ID: "a", Host: "http://example.com", MatchedAt: "http://example.com/a", Severity: "low", Name: "A"},
				{ID: "b", Host: "http://example.com", MatchedAt: "http://example.com/b", Severity: "critical", Name: "B"},
				{ID: "a", Host: "http://example.com", MatchedAt: "http://example.com/a", Severity: "low", Name: "A"},
			},
		},
	}
	s := newTestScanner(f)
	task := model.NewTask(model.TaskTypeVulnScan, "http://example.com")
	task.ID = "t1"
	task.Params = map[string]interface{}{"progress": false}

	results, err := s.Run(context.Background(), task)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results len = %d, want 1", len(results))
	}
	if results[0].TaskID != "t1" || results[0].Status != model.TaskStatusSuccess {
		t.Fatalf("TaskResult = %+v", results[0])
	}
	res, ok := results[0].Result.(*result.VulnScanResult)
	if !ok {
		t.Fatalf("Result type = %T, want *result.VulnScanResult", results[0].Result)
	}
	if len(res.Findings) != 2 {
		t.Fatalf("findings = %d, want 2 (deduped)", len(res.Findings))
	}
	if res.Findings[0].ID != "b" || res.Findings[1].ID != "a" {
		t.Fatalf("findings not sorted by severity: %s, %s", res.Findings[0].ID, res.Findings[1].ID)
	}
	if res.Stats.Targets != 1 || res.Stats.Findings != 2 || res.Stats.OutputLines != 3 || res.Stats.SkippedLines != 1 {
		t.Fatalf("stats = %+v", res.Stats)
	}
	if res.Stats.DurationMs < 0 {
		t.Fatalf("DurationMs = %d", res.Stats.DurationMs)
	}
	if f.lastPath != "nuclei" {
		t.Fatalf("nuclei path = %q, want default nuclei", f.lastPath)
	}
	req := f.lastReq
	if !reflect.DeepEqual(req.Targets, []string{"http://example.com"}) {
		t.Fatalf("Targets = %v", req.Targets)
	}
	if !reflect.DeepEqual(req.Severity, []string{"medium", "high", "critical"}) {
		t.Fatalf("Severity = %v", req.Severity)
	}
	if req.RateLimit != 150 || req.Concurrency != 25 || req.Timeout != 10*time.Second || req.Retries != 1 {
		t.Fatalf("defaults in request = %+v", req)
	}
	if len(req.Templates) != 0 || len(req.Tags) != 0 {
		t.Fatalf("Templates/Tags should be empty by default: %v/%v", req.Templates, req.Tags)
	}
}

func TestVulnScanner_ParamsAndAliases(t *testing.T) {
	f := &fakeVulnEngine{outcome: &engine.ScanOutcome{}}
	s := newTestScanner(f)
	task := model.NewTask(model.TaskTypeVulnScan, "https://example.com")
	task.Params = map[string]interface{}{
		"templates":           "cves, /tmp/tpl1, custom_pocs",
		"severity":            "high,critical",
		"tags":                "php,wordpress",
		"exclude_tags":        "dos",
		"nuclei_path":         "/opt/nuclei",
		"rate_limit":          50,
		"concurrency":         5,
		"request_timeout":     3,
		"retries":             0,
		"extra_args":          "a,b",
		"custom_template_dir": "/opt/custom",
		"progress":            "false",
	}

	if _, err := s.Run(context.Background(), task); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if f.lastPath != "/opt/nuclei" {
		t.Fatalf("nuclei path = %q", f.lastPath)
	}
	req := f.lastReq
	if !reflect.DeepEqual(req.Templates, []string{"/tmp/tpl1", "/opt/custom"}) {
		t.Fatalf("Templates = %v (cves alias should be removed, custom_pocs resolved)", req.Templates)
	}
	if !reflect.DeepEqual(req.Tags, []string{"php", "wordpress", "cve"}) {
		t.Fatalf("Tags = %v (cves alias should add tag cve)", req.Tags)
	}
	if !reflect.DeepEqual(req.Severity, []string{"high", "critical"}) {
		t.Fatalf("Severity = %v", req.Severity)
	}
	if !reflect.DeepEqual(req.ExcludeTags, []string{"dos"}) {
		t.Fatalf("ExcludeTags = %v", req.ExcludeTags)
	}
	if req.RateLimit != 50 || req.Concurrency != 5 || req.Timeout != 3*time.Second || req.Retries != 0 {
		t.Fatalf("request = %+v", req)
	}
	if !reflect.DeepEqual(req.ExtraArgs, []string{"a", "b"}) {
		t.Fatalf("ExtraArgs = %v", req.ExtraArgs)
	}
}

func TestVulnScanner_CheckError(t *testing.T) {
	f := &fakeVulnEngine{checkErr: errors.New("nuclei binary not found (\"nuclei\")")}
	s := newTestScanner(f)
	task := model.NewTask(model.TaskTypeVulnScan, "http://example.com")
	_, err := s.Run(context.Background(), task)
	if err == nil || !strings.Contains(err.Error(), "nuclei binary not found") {
		t.Fatalf("err = %v, want check error", err)
	}
	if f.scanCalled {
		t.Fatal("Scan should not be called when Check fails")
	}
}

func TestVulnScanner_ScanError(t *testing.T) {
	f := &fakeVulnEngine{scanErr: errors.New("boom")}
	s := newTestScanner(f)
	task := model.NewTask(model.TaskTypeVulnScan, "http://example.com")
	if _, err := s.Run(context.Background(), task); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestVulnScanner_NilTask(t *testing.T) {
	if _, err := NewVulnScanner().Run(context.Background(), nil); err == nil {
		t.Fatal("nil task should return error")
	}
}

func TestVulnScanner_EmptyTarget(t *testing.T) {
	s := newTestScanner(&fakeVulnEngine{})
	task := model.NewTask(model.TaskTypeVulnScan, "")
	if _, err := s.Run(context.Background(), task); err == nil {
		t.Fatal("empty target should return error")
	}
}

func TestParseVulnOptions_DefaultsAndInvalid(t *testing.T) {
	opts := parseVulnOptions(nil)
	if opts.NucleiPath != "nuclei" || opts.RateLimit != 150 || opts.Concurrency != 25 || opts.RequestTimeout != 10*time.Second || opts.Retries != 1 {
		t.Fatalf("defaults = %+v", opts)
	}
	if !reflect.DeepEqual(opts.Severity, []string{"medium", "high", "critical"}) {
		t.Fatalf("default Severity = %v", opts.Severity)
	}

	opts = parseVulnOptions(map[string]interface{}{
		"rate_limit":      -1,
		"concurrency":     0,
		"request_timeout": "bad",
		"retries":         -1,
		"severity":        "",
	})
	if opts.RateLimit != 150 || opts.Concurrency != 25 || opts.RequestTimeout != 10*time.Second || opts.Retries != 1 {
		t.Fatalf("invalid values should keep defaults: %+v", opts)
	}
	if !reflect.DeepEqual(opts.Severity, []string{"medium", "high", "critical"}) {
		t.Fatalf("invalid severity should keep defaults: %v", opts.Severity)
	}
}
