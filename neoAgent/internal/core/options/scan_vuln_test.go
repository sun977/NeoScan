package options

import (
	"testing"
	"time"
)

func TestVulnScanOptions_Defaults(t *testing.T) {
	o := NewVulnScanOptions()
	if o.Severity != "medium,high,critical" {
		t.Fatalf("Severity = %q", o.Severity)
	}
	if o.NucleiPath != "nuclei" || o.RateLimit != 150 || o.Concurrency != 25 || o.Timeout != 10 || o.Retries != 1 {
		t.Fatalf("defaults = %+v", o)
	}
}

func TestVulnScanOptions_Validate(t *testing.T) {
	o := NewVulnScanOptions()
	if err := o.Validate(); err == nil {
		t.Fatal("empty target should fail validation")
	}
	o.Target = "http://example.com"
	if err := o.Validate(); err != nil {
		t.Fatalf("valid options failed: %v", err)
	}
	for _, mutate := range []func(){
		func() { o.RateLimit = 0 },
		func() { o.Concurrency = 0 },
		func() { o.Timeout = 0 },
		func() { o.Retries = -1 },
	} {
		saved := *o
		mutate()
		if err := o.Validate(); err == nil {
			t.Fatalf("invalid options should fail: %+v", o)
		}
		*o = saved
	}
}

func TestVulnScanOptions_ToTask(t *testing.T) {
	o := NewVulnScanOptions()
	o.Target = "https://example.com"
	o.Templates = "cves,custom_pocs"
	o.Severity = "high,critical"
	o.Tags = "wordpress,php"
	o.NucleiPath = "/opt/nuclei"
	o.RateLimit = 50
	o.Concurrency = 5
	o.Timeout = 3
	o.Retries = 2
	o.Quiet = true
	o.Output = OutputOptions{OutputCsv: "out.csv", OutputJson: "out.json"}

	task := o.ToTask()
	if task.Type != "vuln_scan" {
		t.Fatalf("Type = %q, want vuln_scan", task.Type)
	}
	if task.Target != "https://example.com" || task.Timeout != time.Hour {
		t.Fatalf("Target/Timeout = %q/%v", task.Target, task.Timeout)
	}
	p := task.Params
	wantStrings := map[string]string{
		"templates":   "cves,custom_pocs",
		"severity":    "high,critical",
		"tags":        "wordpress,php",
		"nuclei_path": "/opt/nuclei",
		"output_csv":  "out.csv",
		"output_json": "out.json",
	}
	for k, want := range wantStrings {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %q", k, p[k], want)
		}
	}
	wantInts := map[string]int{"rate_limit": 50, "concurrency": 5, "request_timeout": 3, "retries": 2}
	for k, want := range wantInts {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %v", k, p[k], want)
		}
	}
	if p["progress"] != false {
		t.Errorf("Params[progress] = %v, want false (Quiet)", p["progress"])
	}
}
