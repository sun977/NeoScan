package result

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSubdomainResult_AddDedup(t *testing.T) {
	r := NewSubdomainResult("example.com", 10)

	r.Add(&SubdomainEntry{Subdomain: "www.example.com", IPv4: []string{"1.1.1.1"}})
	r.Add(&SubdomainEntry{Subdomain: "www.example.com", IPv4: []string{"2.2.2.2"}})
	if len(r.Entries) != 1 || r.Found != 1 {
		t.Fatalf("duplicate subdomain should be ignored: entries=%d found=%d", len(r.Entries), r.Found)
	}
	if r.Entries[0].IPv4[0] != "1.1.1.1" {
		t.Fatalf("first added entry should be kept, got %v", r.Entries[0].IPv4)
	}

	r.Add(&SubdomainEntry{Subdomain: "api.example.com", IPv6: []string{"2001:db8::1"}})
	if len(r.Entries) != 2 || r.Found != 2 {
		t.Fatalf("entries=%d found=%d, want 2/2", len(r.Entries), r.Found)
	}

	// nil / empty entry 应被忽略
	r.Add(nil)
	r.Add(&SubdomainEntry{})
	if len(r.Entries) != 2 {
		t.Fatalf("nil/empty entries should be ignored, got %d", len(r.Entries))
	}

	r.Finish()
	if r.EndTime.IsZero() {
		t.Fatal("Finish should set EndTime")
	}
}

func TestSubdomainResult_MarkWildcard(t *testing.T) {
	r := NewSubdomainResult("example.com", 0)
	r.MarkWildcard(true)
	r.MarkWildcard(false)
	if r.Stats.WildcardReqs != 2 {
		t.Fatalf("WildcardReqs = %d, want 2", r.Stats.WildcardReqs)
	}
	if r.Stats.FilteredReqs != 1 {
		t.Fatalf("FilteredReqs = %d, want 1", r.Stats.FilteredReqs)
	}
}

func TestSubdomainResult_Sort(t *testing.T) {
	r := NewSubdomainResult("example.com", 0)
	r.Add(&SubdomainEntry{Subdomain: "www.example.com"})
	r.Add(&SubdomainEntry{Subdomain: "api.example.com"})
	r.Add(&SubdomainEntry{Subdomain: "mail.example.com"})
	r.Sort()

	got := []string{r.Entries[0].Subdomain, r.Entries[1].Subdomain, r.Entries[2].Subdomain}
	want := []string{"api.example.com", "mail.example.com", "www.example.com"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sorted entries = %v, want %v", got, want)
	}
}

func TestSubdomainResult_TabularData(t *testing.T) {
	r := NewSubdomainResult("example.com", 0)
	r.Add(&SubdomainEntry{
		Subdomain: "api.example.com",
		IPv4:      []string{"1.1.1.1"},
		IPv6:      []string{"2001:db8::1"},
		CNAME:     "target.example.com",
		Wildcard:  true,
	})
	r.Add(&SubdomainEntry{Subdomain: "empty.example.com"})

	wantHeaders := []string{"Subdomain", "IP", "CNAME", "Wildcard"}
	if got := r.Headers(); !reflect.DeepEqual(got, wantHeaders) {
		t.Fatalf("Headers() = %v, want %v", got, wantHeaders)
	}

	rows := r.Rows()
	if len(rows) != 2 {
		t.Fatalf("Rows() len = %d, want 2", len(rows))
	}
	wantRow := []string{"api.example.com", "1.1.1.1, 2001:db8::1", "target.example.com", "yes"}
	if !reflect.DeepEqual(rows[0], wantRow) {
		t.Fatalf("Rows()[0] = %v, want %v", rows[0], wantRow)
	}
	wantEmpty := []string{"empty.example.com", "-", "-", "-"}
	if !reflect.DeepEqual(rows[1], wantEmpty) {
		t.Fatalf("Rows()[1] = %v, want %v", rows[1], wantEmpty)
	}
}

func TestSubdomainEntry_JSONFields(t *testing.T) {
	e := &SubdomainEntry{
		Subdomain: "api.example.com",
		IPv4:      []string{"1.1.1.1"},
		IPv6:      []string{"2001:db8::1"},
		CNAME:     "target.example.com",
		RTT:       123,
		Wildcard:  true,
	}
	data, err := json.Marshal(e)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	raw := string(data)
	for _, want := range []string{`"ipv4":["1.1.1.1"]`, `"ipv6":["2001:db8::1"]`, `"cname":"target.example.com"`, `"wildcard":true`} {
		if !strings.Contains(raw, want) {
			t.Fatalf("JSON %s missing %s", raw, want)
		}
	}
	var m map[string]interface{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if _, exists := m["ip"]; exists {
		t.Fatalf("JSON should not contain legacy ip field: %s", raw)
	}
	if _, exists := m["ips"]; exists {
		t.Fatalf("JSON should not contain legacy ips field: %s", raw)
	}

	// 空 IPv4/IPv6 因 omitempty 不出现
	empty, _ := json.Marshal(&SubdomainEntry{Subdomain: "a.example.com"})
	if strings.Contains(string(empty), `"ipv4"`) || strings.Contains(string(empty), `"ipv6"`) {
		t.Fatalf("empty address lists should be omitted: %s", empty)
	}
}
