package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBinaryEngine_BuildArgs(t *testing.T) {
	e := NewBinaryEngine("/usr/local/bin/nuclei")
	req := ScanRequest{
		Targets:     []string{"http://example.com"},
		Templates:   []string{"t1", "t2"},
		Severity:    []string{"high", "critical"},
		Tags:        []string{"wordpress", "php"},
		ExcludeTags: []string{"dos"},
		RateLimit:   100,
		Concurrency: 10,
		Timeout:     5 * time.Second,
		Retries:     2,
		ExtraArgs:   []string{"-headless"},
	}
	want := []string{
		"-jsonl", "-silent", "-no-color", "-disable-update-check",
		"-u", "http://example.com",
		"-t", "t1", "-t", "t2",
		"-severity", "high,critical",
		"-tags", "wordpress,php",
		"-etags", "dos",
		"-rl", "100",
		"-c", "10",
		"-timeout", "5",
		"-retries", "2",
		"-headless",
	}
	if got := e.BuildArgs(req); !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildArgs() = %v, want %v", got, want)
	}
}

func TestBinaryEngine_BuildArgs_Minimal(t *testing.T) {
	e := NewBinaryEngine("")
	got := e.BuildArgs(ScanRequest{Targets: []string{"1.2.3.4"}})
	want := []string{"-jsonl", "-silent", "-no-color", "-disable-update-check", "-u", "1.2.3.4"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("BuildArgs(minimal) = %v, want %v", got, want)
	}
}

func TestParseOutput(t *testing.T) {
	input := strings.Join([]string{
		`{"template-id":"tech-detect","template-path":"/tpl/detect.yaml","info":{"name":"Tech Detect","severity":"Info","description":"desc","remediation":"fix","reference":["https://a","https://b"],"tags":["tech"],"classification":{"cve-id":["CVE-2024-0001","CVE-2024-0002"]}},"type":"http","host":"http://example.com","matched-at":"https://example.com:8443/path","extracted-results":["v1"],"request":"GET / HTTP/1.1","response":"HTTP/1.1 200 OK","ip":"1.2.3.4","timestamp":"2026-01-01T00:00:00Z","curl-command":"curl x"}`,
		`not-json-noise`,
		`{bad json}`,
		`{"template-id":"t2","info":{"name":"N2","severity":"HIGH","reference":"https://single"},"type":"network","host":"1.2.3.4:22","matched-at":"1.2.3.4:22","ip":"1.2.3.4"}`,
		``,
	}, "\n")

	out, err := ParseOutput(strings.NewReader(input))
	if err != nil {
		t.Fatalf("ParseOutput: %v", err)
	}
	if out.OutputLines != 2 || out.SkippedLines != 2 {
		t.Fatalf("lines parsed=%d skipped=%d, want 2/2", out.OutputLines, out.SkippedLines)
	}
	if len(out.Findings) != 2 {
		t.Fatalf("findings = %d, want 2", len(out.Findings))
	}

	f := out.Findings[0]
	if f.ID != "tech-detect" || f.TemplatePath != "/tpl/detect.yaml" || f.Name != "Tech Detect" {
		t.Fatalf("basic fields = %+v", f)
	}
	if f.Severity != "info" {
		t.Fatalf("Severity = %q, want info (lowercased)", f.Severity)
	}
	if f.Description != "desc" || f.Solution != "fix" {
		t.Fatalf("description/solution = %q/%q", f.Description, f.Solution)
	}
	if f.Reference != "https://a, https://b" {
		t.Fatalf("Reference = %q", f.Reference)
	}
	if f.CVE != "CVE-2024-0001" || len(f.CVEIDs) != 2 {
		t.Fatalf("CVE/CVEIDs = %q/%v", f.CVE, f.CVEIDs)
	}
	if f.IP != "1.2.3.4" || f.Port != 8443 {
		t.Fatalf("IP/Port = %q/%d", f.IP, f.Port)
	}
	if f.URL != "https://example.com:8443/path" || f.MatchedAt != "https://example.com:8443/path" {
		t.Fatalf("URL/MatchedAt = %q/%q", f.URL, f.MatchedAt)
	}
	if f.TargetType != "web" {
		t.Fatalf("TargetType = %q, want web", f.TargetType)
	}
	for _, want := range []string{"extracted: v1", "request: GET / HTTP/1.1", "response: HTTP/1.1 200 OK"} {
		if !strings.Contains(f.Evidence, want) {
			t.Fatalf("Evidence %q missing %q", f.Evidence, want)
		}
	}
	if len(f.ExtractedResults) != 1 || f.ExtractedResults[0] != "v1" {
		t.Fatalf("ExtractedResults = %v", f.ExtractedResults)
	}
	if len(f.Tags) != 1 || f.Tags[0] != "tech" {
		t.Fatalf("Tags = %v", f.Tags)
	}

	f2 := out.Findings[1]
	if f2.Severity != "high" || f2.TargetType != "service" {
		t.Fatalf("f2 severity/type = %q/%q", f2.Severity, f2.TargetType)
	}
	if f2.Port != 22 {
		t.Fatalf("f2 Port = %d, want 22 (from host:port matched-at)", f2.Port)
	}
	if f2.Reference != "https://single" {
		t.Fatalf("f2 Reference = %q (string form should be supported)", f2.Reference)
	}
}

func TestBinaryEngine_CheckMissingBinary(t *testing.T) {
	e := NewBinaryEngine(filepath.Join(t.TempDir(), "no-such-nuclei"))
	err := e.Check(context.Background())
	if err == nil {
		t.Fatal("Check should fail for a missing nuclei binary")
	}
	if !strings.Contains(err.Error(), "nuclei") {
		t.Fatalf("error %q should mention nuclei", err.Error())
	}
}

func writeFakeNuclei(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake nuclei shell script test is unix-only")
	}
	p := filepath.Join(t.TempDir(), "fake-nuclei")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("write fake nuclei: %v", err)
	}
	return p
}

func TestBinaryEngine_ScanFakeSuccess(t *testing.T) {
	script := writeFakeNuclei(t, `cat <<'EOF'
{"template-id":"fake-tpl","info":{"name":"Fake","severity":"high"},"type":"http","host":"http://example.com","matched-at":"http://example.com/","ip":"1.2.3.4"}
EOF
exit 0`)
	eng := NewBinaryEngine(script)
	out, err := eng.Scan(context.Background(), ScanRequest{Targets: []string{"http://example.com"}, Severity: []string{"high"}})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if len(out.Findings) != 1 || out.Findings[0].ID != "fake-tpl" {
		t.Fatalf("findings = %+v", out.Findings)
	}
	if out.OutputLines != 1 || out.SkippedLines != 0 {
		t.Fatalf("lines = %d/%d", out.OutputLines, out.SkippedLines)
	}
}

func TestBinaryEngine_ScanNonZeroExitWithFindings(t *testing.T) {
	script := writeFakeNuclei(t, `cat <<'EOF'
{"template-id":"still-found","info":{"name":"Fake","severity":"medium"},"type":"http","host":"http://example.com","matched-at":"http://example.com/"}
EOF
exit 1`)
	eng := NewBinaryEngine(script)
	out, err := eng.Scan(context.Background(), ScanRequest{Targets: []string{"http://example.com"}})
	if err != nil {
		t.Fatalf("non-zero exit with valid findings should not fail: %v", err)
	}
	if len(out.Findings) != 1 || out.Findings[0].ID != "still-found" {
		t.Fatalf("findings = %+v", out.Findings)
	}
}

func TestBinaryEngine_ScanFailureWithoutOutput(t *testing.T) {
	script := writeFakeNuclei(t, `echo "template error: missing templates" >&2
exit 2`)
	eng := NewBinaryEngine(script)
	out, err := eng.Scan(context.Background(), ScanRequest{Targets: []string{"http://example.com"}})
	if err == nil {
		t.Fatal("expected error when nuclei exits non-zero without findings")
	}
	if !strings.Contains(err.Error(), "template error") {
		t.Fatalf("error %q should include stderr excerpt", err.Error())
	}
	if out == nil || len(out.Findings) != 0 {
		t.Fatalf("out = %+v", out)
	}
}

func TestBinaryEngine_ScanContextTimeout(t *testing.T) {
	script := writeFakeNuclei(t, `sleep 5`)
	eng := NewBinaryEngine(script)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := eng.Scan(ctx, ScanRequest{Targets: []string{"http://example.com"}})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("Scan took %v, expected timeout quickly", elapsed)
	}
}
