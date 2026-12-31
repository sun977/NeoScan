package subdomain

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"neoagent/internal/core/model"
	"neoagent/internal/core/scanner/subdomain/engine"
	"neoagent/internal/core/scanner/subdomain/result"
)

// fakeDNS 是 scanner 测试注入的 DNSQuerier。
type fakeDNS struct {
	mu      sync.Mutex
	ipFn    func(ctx context.Context, host string) ([]net.IP, error)
	cnameFn func(ctx context.Context, host string) (string, error)
}

func (f *fakeDNS) LookupIP(ctx context.Context, network, host string) ([]net.IP, error) {
	if f.ipFn != nil {
		return f.ipFn(ctx, host)
	}
	return nil, &net.DNSError{IsNotFound: true, Err: "no such host", Name: host}
}

func (f *fakeDNS) LookupCNAME(ctx context.Context, host string) (string, error) {
	if f.cnameFn != nil {
		return f.cnameFn(ctx, host)
	}
	return host, nil
}

func newTestScanner(f *fakeDNS) *SubdomainScanner {
	s := NewSubdomainScanner()
	s.newResolver = func(cfg engine.ResolverConfig) *engine.Resolver {
		cfg.Querier = f
		return engine.NewResolver(cfg)
	}
	return s
}

func writeWords(t *testing.T, lines ...string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "words.txt")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatalf("write wordlist: %v", err)
	}
	return p
}

func baseParams(wlPath string) map[string]interface{} {
	return map[string]interface{}{
		"skip_builtin":    true,
		"wordlists":       wlPath,
		"threads":         2,
		"timeout":         1,
		"retries":         0,
		"progress":        false,
		"circuit_breaker": 0,
	}
}

func runScanner(t *testing.T, s *SubdomainScanner, target string, params map[string]interface{}) *result.SubdomainResult {
	t.Helper()
	task := model.NewTask(model.TaskTypeSubdomain, target)
	task.ID = "task-1"
	task.Params = params

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	results, err := s.Run(ctx, task)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results len = %d, want 1", len(results))
	}
	if results[0].TaskID != "task-1" {
		t.Fatalf("TaskID = %q", results[0].TaskID)
	}
	if results[0].Status != model.TaskStatusSuccess {
		t.Fatalf("Status = %q, want success", results[0].Status)
	}
	sr, ok := results[0].Result.(*result.SubdomainResult)
	if !ok {
		t.Fatalf("Result type = %T, want *result.SubdomainResult", results[0].Result)
	}
	return sr
}

func TestSubdomainScanner_Name(t *testing.T) {
	if got := NewSubdomainScanner().Name(); got != model.TaskTypeSubdomain {
		t.Fatalf("Name() = %q, want subdomain", got)
	}
}

func TestSubdomainScanner_Run_Basic(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			switch host {
			case "www.example.com":
				return []net.IP{net.ParseIP("1.1.1.1")}, nil
			case "api.example.com":
				return []net.IP{net.ParseIP("2001:db8::1")}, nil
			}
			return nil, &net.DNSError{IsNotFound: true, Err: "no such host", Name: host}
		},
		cnameFn: func(ctx context.Context, host string) (string, error) {
			if host == "www.example.com" {
				return "target.example.com.", nil
			}
			return host, nil
		},
	}
	wl := writeWords(t, "www", "api", "missing")
	s := newTestScanner(f)

	res := runScanner(t, s, "https://Example.com/path?x=1", baseParams(wl))

	if res.Domain != "example.com" {
		t.Fatalf("Domain = %q, want example.com (normalized)", res.Domain)
	}
	if len(res.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(res.Entries))
	}
	// 结果按 Subdomain 排序
	if res.Entries[0].Subdomain != "api.example.com" || res.Entries[1].Subdomain != "www.example.com" {
		t.Fatalf("entries not sorted: %s, %s", res.Entries[0].Subdomain, res.Entries[1].Subdomain)
	}
	api := res.Entries[0]
	if len(api.IPv4) != 0 || !reflect.DeepEqual(api.IPv6, []string{"2001:db8::1"}) {
		t.Fatalf("api entry = %+v", api)
	}
	if api.CNAME != "" {
		t.Fatalf("api CNAME = %q, want empty", api.CNAME)
	}
	www := res.Entries[1]
	if !reflect.DeepEqual(www.IPv4, []string{"1.1.1.1"}) || len(www.IPv6) != 0 {
		t.Fatalf("www entry = %+v", www)
	}
	if www.CNAME != "target.example.com" {
		t.Fatalf("www CNAME = %q", www.CNAME)
	}
	if res.Stats.TotalRequests != 3 || res.Stats.SuccessfulReqs != 2 || res.Stats.NotFoundReqs != 1 {
		t.Fatalf("stats = %+v, want total=3 success=2 notfound=1", res.Stats)
	}
	if res.Found != 2 || res.Stats.Found != 2 {
		t.Fatalf("Found = %d / Stats.Found = %d, want 2", res.Found, res.Stats.Found)
	}
	if res.Stats.WildcardReqs != 0 || res.Stats.FilteredReqs != 0 {
		t.Fatalf("wildcard stats = %+v, want zero (no wildcard DNS)", res.Stats)
	}
}

func TestSubdomainScanner_WildcardFilteredByDefault(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			if host == "real.example.com" {
				return []net.IP{net.ParseIP("10.0.0.2")}, nil
			}
			return []net.IP{net.ParseIP("10.0.0.1")}, nil // 泛解析：任意前缀都返回该 IP
		},
	}
	wl := writeWords(t, "real", "foo", "bar")
	s := newTestScanner(f)

	res := runScanner(t, s, "example.com", baseParams(wl))

	if len(res.Entries) != 1 || res.Entries[0].Subdomain != "real.example.com" {
		t.Fatalf("entries = %+v, want only real.example.com after wildcard filter", res.Entries)
	}
	if res.Entries[0].Wildcard {
		t.Fatal("kept entry should not be marked wildcard")
	}
	if res.Stats.WildcardReqs != 2 || res.Stats.FilteredReqs != 2 {
		t.Fatalf("stats = %+v, want WildcardReqs=2 FilteredReqs=2", res.Stats)
	}
	if res.Found != 1 || res.Stats.Found != 1 || res.Stats.SuccessfulReqs != 3 {
		t.Fatalf("Found=%d/%d SuccessfulReqs=%d, want 1/1/3", res.Found, res.Stats.Found, res.Stats.SuccessfulReqs)
	}
}

func TestSubdomainScanner_KeepWildcard(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			if host == "real.example.com" {
				return []net.IP{net.ParseIP("10.0.0.2")}, nil
			}
			return []net.IP{net.ParseIP("10.0.0.1")}, nil
		},
	}
	wl := writeWords(t, "real", "foo", "bar")
	s := newTestScanner(f)
	params := baseParams(wl)
	params["keep_wildcard"] = true

	res := runScanner(t, s, "example.com", params)

	if len(res.Entries) != 3 {
		t.Fatalf("entries = %d, want 3 with --keep-wildcard", len(res.Entries))
	}
	wildcards := 0
	for _, e := range res.Entries {
		if e.Subdomain == "real.example.com" {
			if e.Wildcard {
				t.Fatal("real entry should not be marked wildcard")
			}
			continue
		}
		if !e.Wildcard {
			t.Fatalf("entry %s should be marked Wildcard", e.Subdomain)
		}
		wildcards++
	}
	if wildcards != 2 {
		t.Fatalf("wildcard entries = %d, want 2", wildcards)
	}
	if res.Stats.WildcardReqs != 2 || res.Stats.FilteredReqs != 0 {
		t.Fatalf("stats = %+v, want WildcardReqs=2 FilteredReqs=0", res.Stats)
	}
}

func TestSubdomainScanner_WildcardProbeDegrades(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			switch host {
			case "real.example.com":
				return []net.IP{net.ParseIP("10.0.0.2")}, nil
			case "foo.example.com":
				return []net.IP{net.ParseIP("10.0.0.3")}, nil
			}
			// 随机探测前缀全部超时 → 无法判断泛解析 → 降级为不启用过滤
			return nil, &net.DNSError{IsTimeout: true, Err: "i/o timeout", Name: host}
		},
	}
	wl := writeWords(t, "real", "foo")
	s := newTestScanner(f)

	res := runScanner(t, s, "example.com", baseParams(wl))

	if len(res.Entries) != 2 {
		t.Fatalf("entries = %d, want 2 when wildcard probe degrades", len(res.Entries))
	}
	if res.Stats.WildcardReqs != 0 || res.Stats.FilteredReqs != 0 {
		t.Fatalf("stats = %+v, want wildcard stats zero after degraded probe", res.Stats)
	}
}

func TestSubdomainScanner_CircuitBreaker(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return nil, &net.DNSError{IsTimeout: true, Err: "i/o timeout", Name: host}
		},
	}
	wl := writeWords(t, "a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	s := newTestScanner(f)
	params := baseParams(wl)
	params["threads"] = 1
	params["circuit_breaker"] = 2

	res := runScanner(t, s, "example.com", params)

	if len(res.Entries) != 0 {
		t.Fatalf("entries = %d, want 0 (all timeouts)", len(res.Entries))
	}
	if res.Stats.TimeoutReqs != 2 || res.Stats.FailedReqs != 2 {
		t.Fatalf("stats = %+v, want TimeoutReqs=2 FailedReqs=2 (breaker after 2 consecutive timeouts)", res.Stats)
	}
	if res.Stats.TotalRequests != 10 {
		t.Fatalf("TotalRequests = %d, want 10", res.Stats.TotalRequests)
	}
}

func TestSubdomainScanner_ContextCancelled(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	f := &fakeDNS{
		ipFn: func(ctx context.Context, host string) ([]net.IP, error) {
			return []net.IP{net.ParseIP("1.1.1.1")}, nil
		},
	}
	wl := writeWords(t, "a", "b")
	s := newTestScanner(f)
	task := model.NewTask(model.TaskTypeSubdomain, "example.com")
	task.ID = "task-cancel"
	task.Params = baseParams(wl)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	results, err := s.Run(ctx, task)
	if err != nil {
		t.Fatalf("Run on cancelled ctx: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results len = %d, want 1", len(results))
	}
	sr := results[0].Result.(*result.SubdomainResult)
	if len(sr.Entries) != 0 {
		t.Fatalf("entries = %d, want 0 after cancellation", len(sr.Entries))
	}
}

func TestNormalizeDomain(t *testing.T) {
	valid := []struct{ in, want string }{
		{"example.com", "example.com"},
		{"  Example.COM.  ", "example.com"},
		{"https://Example.com:8443/path?x=1", "example.com"},
		{"example.com:8080", "example.com"},
		{"http://example.com", "example.com"},
		{"sub.example.com", "sub.example.com"},
		{"a-b.example.com", "a-b.example.com"},
	}
	for _, tt := range valid {
		got, err := normalizeDomain(tt.in)
		if err != nil {
			t.Errorf("normalizeDomain(%q) unexpected error: %v", tt.in, err)
			continue
		}
		if got != tt.want {
			t.Errorf("normalizeDomain(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}

	invalid := []string{"", "   ", "localhost", "127.0.0.1", "10.0.0.0/24", "*.example.com", "bad_domain.com", "a..b.com", "-bad.example.com", "http://"}
	for _, in := range invalid {
		if got, err := normalizeDomain(in); err == nil {
			t.Errorf("normalizeDomain(%q) = %q, want error", in, got)
		}
	}
}

func TestParseSubdomainOptions_Defaults(t *testing.T) {
	opts := parseSubdomainOptions(nil)
	if opts.Threads != 10 || opts.Timeout != 5*time.Second || opts.Retries != 1 || opts.CircuitBreaker != 20 {
		t.Fatalf("defaults = %+v", opts)
	}
	if opts.KeepWildcard || opts.SkipBuiltin || opts.Progress {
		t.Fatalf("default bool options should be false: %+v", opts)
	}
}

func TestParseSubdomainOptions_Custom(t *testing.T) {
	params := map[string]interface{}{
		"threads":         float64(4),
		"timeout":         "10s",
		"retries":         0,
		"keep_wildcard":   "true",
		"skip_builtin":    true,
		"progress":        "1",
		"circuit_breaker": 0,
		"wordlists":       "a.txt, b.txt",
		"dns_server":      "1.1.1.1,8.8.8.8",
		"dns_servers":     []interface{}{"9.9.9.9"},
	}
	opts := parseSubdomainOptions(params)

	if opts.Threads != 4 {
		t.Errorf("Threads = %d, want 4", opts.Threads)
	}
	if opts.Timeout != 10*time.Second {
		t.Errorf("Timeout = %v, want 10s", opts.Timeout)
	}
	if opts.Retries != 0 {
		t.Errorf("Retries = %d, want 0", opts.Retries)
	}
	if !opts.KeepWildcard || !opts.SkipBuiltin || !opts.Progress {
		t.Errorf("bool options = %+v", opts)
	}
	if opts.CircuitBreaker != 0 {
		t.Errorf("CircuitBreaker = %d, want 0", opts.CircuitBreaker)
	}
	if !reflect.DeepEqual(opts.Wordlists, []string{"a.txt", "b.txt"}) {
		t.Errorf("Wordlists = %v", opts.Wordlists)
	}
	wantServers := []string{"1.1.1.1", "8.8.8.8", "9.9.9.9"}
	if !reflect.DeepEqual(opts.DNSServers, wantServers) {
		t.Errorf("DNSServers = %v, want %v", opts.DNSServers, wantServers)
	}
}

func TestParseSubdomainOptions_InvalidKeepsDefaults(t *testing.T) {
	params := map[string]interface{}{
		"threads":         -1,
		"timeout":         "bad",
		"retries":         -5,
		"circuit_breaker": -1,
	}
	opts := parseSubdomainOptions(params)
	if opts.Threads != 10 {
		t.Errorf("Threads = %d, want default 10", opts.Threads)
	}
	if opts.Timeout != 5*time.Second {
		t.Errorf("Timeout = %v, want default 5s", opts.Timeout)
	}
	if opts.Retries != 1 {
		t.Errorf("Retries = %d, want default 1", opts.Retries)
	}
	if opts.CircuitBreaker != 20 {
		t.Errorf("CircuitBreaker = %d, want default 20", opts.CircuitBreaker)
	}
}

func TestWildcardFeature_Matches(t *testing.T) {
	w := wildcardFeature{
		v4:       map[string]struct{}{"10.0.0.1": {}},
		v6:       map[string]struct{}{"2001:db8::1": {}},
		cname:    "wild.example.com",
		detected: true,
	}
	if !w.Matches(&result.SubdomainEntry{IPv4: []string{"10.0.0.1"}}) {
		t.Error("should match wildcard IPv4")
	}
	if !w.Matches(&result.SubdomainEntry{IPv6: []string{"2001:db8::1"}}) {
		t.Error("should match wildcard IPv6")
	}
	if !w.Matches(&result.SubdomainEntry{CNAME: "WILD.example.com."}) {
		t.Error("should match wildcard CNAME (normalized)")
	}
	if w.Matches(&result.SubdomainEntry{IPv4: []string{"10.0.0.2"}}) {
		t.Error("different IPv4 should not match")
	}
	notDetected := wildcardFeature{v4: map[string]struct{}{"10.0.0.1": {}}}
	if notDetected.Matches(&result.SubdomainEntry{IPv4: []string{"10.0.0.1"}}) {
		t.Error("not detected wildcard should never match")
	}
}

func TestRandomLabel(t *testing.T) {
	a, b := randomLabel(8), randomLabel(8)
	if len(a) != 8 || len(b) != 8 {
		t.Fatalf("labels length = %d/%d, want 8", len(a), len(b))
	}
	if a == b {
		t.Fatalf("random labels collided: %s", a)
	}
	for _, s := range []string{a, b} {
		if s[0] < 'a' || s[0] > 'z' {
			t.Fatalf("label %q must start with a letter", s)
		}
		for _, c := range s {
			if !(c >= 'a' && c <= 'z') && !(c >= '0' && c <= '9') {
				t.Fatalf("label %q contains invalid char %q", s, c)
			}
		}
	}
}

func TestSubdomainScanner_Run_NilTask(t *testing.T) {
	s := NewSubdomainScanner()
	if _, err := s.Run(context.Background(), nil); err == nil {
		t.Fatal("nil task should return error")
	}
}

func TestSubdomainScanner_Run_InvalidTarget(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	s := newTestScanner(&fakeDNS{})
	task := model.NewTask(model.TaskTypeSubdomain, "127.0.0.1")
	if _, err := s.Run(context.Background(), task); err == nil {
		t.Fatal("IP as target should return error")
	}
}

func TestSubdomainScanner_MissingWordlistReturnsError(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	missing := filepath.Join(t.TempDir(), "missing.txt")
	s := newTestScanner(&fakeDNS{})
	task := model.NewTask(model.TaskTypeSubdomain, "example.com")
	task.ID = "task-missing"
	task.Params = map[string]interface{}{
		"skip_builtin": true,
		"wordlists":    missing,
		"threads":      1,
		"timeout":      1,
		"retries":      0,
		"progress":     false,
	}
	if _, err := s.Run(context.Background(), task); err == nil {
		t.Fatal("missing user wordlist should return error instead of empty results")
	} else if !strings.Contains(err.Error(), missing) {
		t.Fatalf("error %q should mention the missing path %q", err.Error(), missing)
	}
}

func TestSubdomainScanner_EmptyDictionaryReturnsError(t *testing.T) {
	t.Setenv("NEOSCAN_RULES_DIR", t.TempDir())
	s := newTestScanner(&fakeDNS{})
	task := model.NewTask(model.TaskTypeSubdomain, "example.com")
	task.ID = "task-empty"
	task.Params = map[string]interface{}{
		"skip_builtin": true,
		"threads":      1,
		"timeout":      1,
		"retries":      0,
		"progress":     false,
	}
	if _, err := s.Run(context.Background(), task); err == nil {
		t.Fatal("empty dictionary should return error instead of empty results")
	} else if !strings.Contains(err.Error(), "dictionary is empty") {
		t.Fatalf("error %q should mention empty dictionary", err.Error())
	}
}
