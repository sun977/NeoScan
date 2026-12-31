package options

import (
	"testing"
	"time"
)

func TestSubdomainScanOptions_Defaults(t *testing.T) {
	o := NewSubdomainScanOptions()
	if o.Threads != 10 || o.Timeout != 5 || o.Retries != 1 {
		t.Fatalf("defaults = threads %d timeout %d retries %d, want 10/5/1", o.Threads, o.Timeout, o.Retries)
	}
	if o.NoBuiltin || o.KeepWildcard || o.Quiet {
		t.Fatalf("unexpected default bool flags true: %+v", o)
	}
}

func TestSubdomainScanOptions_Validate(t *testing.T) {
	o := NewSubdomainScanOptions()
	if err := o.Validate(); err == nil {
		t.Fatal("empty domain should fail validation")
	}

	o.Domain = "example.com"
	if err := o.Validate(); err != nil {
		t.Fatalf("valid options failed validation: %v", err)
	}

	o.Threads = 0
	if err := o.Validate(); err == nil {
		t.Fatal("zero threads should fail validation")
	}
	o.Threads = 10

	o.Timeout = 0
	if err := o.Validate(); err == nil {
		t.Fatal("zero timeout should fail validation")
	}
	o.Timeout = 5

	o.Retries = -1
	if err := o.Validate(); err == nil {
		t.Fatal("negative retries should fail validation")
	}
}

func TestSubdomainScanOptions_ToTask(t *testing.T) {
	o := NewSubdomainScanOptions()
	o.Domain = "example.com"
	o.Wordlists = "a.txt,b.txt"
	o.NoBuiltin = true
	o.Threads = 20
	o.Timeout = 3
	o.Retries = 2
	o.KeepWildcard = true
	o.DNSServers = "1.1.1.1,8.8.8.8"
	o.Quiet = true
	o.Output = OutputOptions{OutputCsv: "out.csv", OutputJson: "out.json"}

	task := o.ToTask()
	if task.Type != "subdomain" {
		t.Fatalf("Type = %q, want subdomain", task.Type)
	}
	if task.Target != "example.com" {
		t.Fatalf("Target = %q", task.Target)
	}
	if task.Timeout != time.Hour {
		t.Fatalf("Timeout = %v, want 1h", task.Timeout)
	}

	p := task.Params
	wantStrings := map[string]string{"wordlists": "a.txt,b.txt", "dns_server": "1.1.1.1,8.8.8.8", "output_csv": "out.csv", "output_json": "out.json"}
	for k, want := range wantStrings {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %q", k, p[k], want)
		}
	}
	wantInts := map[string]int{"threads": 20, "timeout": 3, "retries": 2}
	for k, want := range wantInts {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %v", k, p[k], want)
		}
	}
	wantBools := map[string]bool{"skip_builtin": true, "keep_wildcard": true, "progress": false}
	for k, want := range wantBools {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %v", k, p[k], want)
		}
	}
}
