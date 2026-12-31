package result

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestVulnScanResult_AddDedup(t *testing.T) {
	r := NewVulnScanResult("http://example.com")
	f1 := &VulnFinding{ID: "tpl-1", Host: "http://example.com", MatchedAt: "http://example.com/a"}
	if !r.Add(f1) {
		t.Fatal("first add should succeed")
	}
	if r.Add(&VulnFinding{ID: "tpl-1", Host: "http://example.com", MatchedAt: "http://example.com/a"}) {
		t.Fatal("duplicate (id+host+matched-at) should be ignored")
	}
	if !r.Add(&VulnFinding{ID: "tpl-1", Host: "http://example.com", MatchedAt: "http://example.com/b"}) {
		t.Fatal("same template different matched-at should be kept")
	}
	if r.Add(nil) {
		t.Fatal("nil finding should be ignored")
	}
	if len(r.Findings) != 2 || r.Stats.Findings != 2 {
		t.Fatalf("findings=%d stats.findings=%d, want 2", len(r.Findings), r.Stats.Findings)
	}
}

func TestVulnScanResult_SortBySeverity(t *testing.T) {
	r := NewVulnScanResult("http://example.com")
	severities := []string{"low", "critical", "medium", "high", "info", "unknown"}
	for i, sev := range severities {
		r.Add(&VulnFinding{ID: "tpl", Host: "h", MatchedAt: "m" + string(rune('a'+i)), Severity: sev})
	}
	r.Sort()
	want := []string{"critical", "high", "medium", "low", "info", "unknown"}
	for i, f := range r.Findings {
		if f.Severity != want[i] {
			t.Fatalf("order[%d] = %q, want %q", i, f.Severity, want[i])
		}
	}
}

func TestVulnScanResult_SortTieBreak(t *testing.T) {
	r := NewVulnScanResult("h")
	r.Add(&VulnFinding{ID: "b", Host: "h", MatchedAt: "u", Severity: "high"})
	r.Add(&VulnFinding{ID: "a", Host: "h", MatchedAt: "u", Severity: "high"})
	r.Sort()
	if r.Findings[0].ID != "a" || r.Findings[1].ID != "b" {
		t.Fatalf("tie-break by template-id failed: %s, %s", r.Findings[0].ID, r.Findings[1].ID)
	}
}

func TestVulnScanResult_TabularData(t *testing.T) {
	r := NewVulnScanResult("h")
	r.Add(&VulnFinding{ID: "tpl-1", Severity: "high", Name: "Example", Host: "http://example.com", MatchedAt: "http://example.com/a"})
	r.Add(&VulnFinding{ID: "tpl-2", Severity: "low"})

	wantHeaders := []string{"TemplateID", "Severity", "Name", "Host", "MatchedAt"}
	if got := r.Headers(); !reflect.DeepEqual(got, wantHeaders) {
		t.Fatalf("Headers() = %v, want %v", got, wantHeaders)
	}
	rows := r.Rows()
	if len(rows) != 2 {
		t.Fatalf("Rows() len = %d, want 2", len(rows))
	}
	wantFirst := []string{"tpl-1", "high", "Example", "http://example.com", "http://example.com/a"}
	if !reflect.DeepEqual(rows[0], wantFirst) {
		t.Fatalf("Rows()[0] = %v, want %v", rows[0], wantFirst)
	}
	wantSecond := []string{"tpl-2", "low", "-", "-", "-"}
	if !reflect.DeepEqual(rows[1], wantSecond) {
		t.Fatalf("Rows()[1] = %v, want %v", rows[1], wantSecond)
	}
}

func TestVulnFinding_JSONFields(t *testing.T) {
	f := &VulnFinding{
		ID:          "CVE-2024-0001",
		Name:        "Example Vuln",
		Type:        "http",
		Severity:    "high",
		Description: "desc",
		Solution:    "upgrade",
		Reference:   "https://example.com/ref",
		CVE:         "CVE-2024-0001",
		IP:          "1.2.3.4",
		Port:        443,
		URL:         "https://example.com/x",
		TargetType:  "web",
		MatchedAt:   "https://example.com/x",
		Evidence:    "evidence",
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw := string(data)
	for _, want := range []string{`"id":"CVE-2024-0001"`, `"name":"Example Vuln"`, `"type":"http"`, `"severity":"high"`, `"description":"desc"`, `"solution":"upgrade"`, `"reference":"https://example.com/ref"`, `"cve":"CVE-2024-0001"`, `"ip":"1.2.3.4"`, `"port":443`, `"url":"https://example.com/x"`, `"target_type":"web"`, `"evidence":"evidence"`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("JSON %s missing %s", raw, want)
		}
	}

	// 空 findings 序列化为 [] 而不是 null
	r := NewVulnScanResult("h")
	rd, _ := json.Marshal(r)
	if !strings.Contains(string(rd), `"findings":[]`) {
		t.Fatalf("empty findings should marshal as [], got %s", rd)
	}
}
