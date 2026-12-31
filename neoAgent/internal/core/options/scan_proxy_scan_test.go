package options

import (
	"testing"
	"time"
)

func TestProxyScanOptions_Defaults(t *testing.T) {
	o := NewProxyScanOptions()
	if o.Ports != "8080,3128,1080,8888" || o.Threads != 50 || o.Timeout != 10 {
		t.Fatalf("defaults = %+v", o)
	}
	if o.ProxyTypes != "http,https,socks4,socks5" || o.TestURL != "http://httpbin.org/ip" {
		t.Fatalf("defaults types/url = %+v", o)
	}
}

func TestProxyScanOptions_Validate(t *testing.T) {
	o := NewProxyScanOptions()
	if err := o.Validate(); err == nil {
		t.Fatal("empty target should fail validation")
	}
	o.Target = "10.0.0.1"
	if err := o.Validate(); err != nil {
		t.Fatalf("valid options failed: %v", err)
	}
	for _, mutate := range []func(){
		func() { o.Ports = "" },
		func() { o.ProxyTypes = "" },
		func() { o.Threads = 0 },
		func() { o.Timeout = 0 },
	} {
		saved := *o
		mutate()
		if err := o.Validate(); err == nil {
			t.Fatalf("invalid options should fail: %+v", o)
		}
		*o = saved
	}
}

func TestProxyScanOptions_ToTask(t *testing.T) {
	o := NewProxyScanOptions()
	o.Target = "10.0.0.1"
	o.Ports = "1080,3128"
	o.Threads = 20
	o.Timeout = 3
	o.ProxyTypes = "socks5"
	o.TestURL = "http://127.0.0.1:8080/ip"
	o.Quiet = true
	o.Output = OutputOptions{OutputCsv: "out.csv", OutputJson: "out.json"}

	task := o.ToTask()
	if task.Type != "proxy_scan" {
		t.Fatalf("Type = %q, want proxy_scan", task.Type)
	}
	if task.Target != "10.0.0.1" || task.Timeout != 30*time.Minute {
		t.Fatalf("Target/Timeout = %q/%v", task.Target, task.Timeout)
	}
	p := task.Params
	wantStrings := map[string]string{
		"proxy_ports": "1080,3128",
		"proxy_types": "socks5",
		"test_url":    "http://127.0.0.1:8080/ip",
		"output_csv":  "out.csv",
		"output_json": "out.json",
	}
	for k, want := range wantStrings {
		if p[k] != want {
			t.Errorf("Params[%q] = %v, want %q", k, p[k], want)
		}
	}
	if p["threads"] != 20 || p["timeout"] != 3 {
		t.Errorf("Params threads/timeout = %v/%v", p["threads"], p["timeout"])
	}
	if p["progress"] != false {
		t.Errorf("Params[progress] = %v, want false", p["progress"])
	}
}

func TestProxyScanOptions_DistinctFromProxyOptions(t *testing.T) {
	if NewProxyScanOptions().ToTask().Type == NewProxyOptions().ToTask().Type {
		t.Fatal("proxy_scan must not share TaskType with proxy (Agent 自身代理服务)")
	}
}
