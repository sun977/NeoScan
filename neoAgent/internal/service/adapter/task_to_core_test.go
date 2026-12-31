package adapter

import (
	"encoding/json"
	"strings"
	"testing"

	"neoagent/internal/core/model"
	clientModel "neoagent/internal/model/client"
)

// TestToCoreTask_EveryMasterScanType 覆盖 Master scan_types 表中的全部类型，
// 保证每个枚举名都能映射到正确的 Core TaskType（或明确返回不支持）。
// 这是 Master-Agent 契约的第一道防线：新增 Master 类型时必须同步补这里。
func TestToCoreTask_EveryMasterScanType(t *testing.T) {
	tests := []struct {
		name     string
		taskType string
		wantType model.TaskType
		wantErr  bool
	}{
		{name: "ipAliveScan", taskType: "ipAliveScan", wantType: model.TaskTypeIpAliveScan},
		{name: "fastPortScan", taskType: "fastPortScan", wantType: model.TaskTypePortScan},
		{name: "fullPortScan", taskType: "fullPortScan", wantType: model.TaskTypePortScan},
		{name: "serviceScan", taskType: "serviceScan", wantType: model.TaskTypeServiceScan},
		{name: "vulnScan", taskType: "vulnScan", wantType: model.TaskTypeVulnScan},
		{name: "pocScan", taskType: "pocScan", wantType: model.TaskTypePocScan},
		{name: "webScan", taskType: "webScan", wantType: model.TaskTypeWebScan},
		{name: "passScan", taskType: "passScan", wantType: model.TaskTypeBrute},
		{name: "dirScan", taskType: "dirScan", wantType: model.TaskTypeDirScan},
		{name: "subDomainScan", taskType: "subDomainScan", wantType: model.TaskTypeSubdomain},
		{name: "apiScan", taskType: "apiScan", wantType: model.TaskTypeApiScan},
		{name: "proxyScan", taskType: "proxyScan", wantType: model.TaskTypeProxyScan},
		{name: "fileScan (unsupported)", taskType: "fileScan", wantErr: true},
		{name: "otherScan (unsupported)", taskType: "otherScan", wantErr: true},
	}

	translator := NewTaskTranslator()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "task-1", TaskType: tt.taskType})
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ToCoreTask(%q) expected error, got task type %q", tt.taskType, got.Type)
				}
				if !strings.Contains(err.Error(), tt.taskType) {
					t.Fatalf("ToCoreTask(%q) error %q should mention the task type", tt.taskType, err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("ToCoreTask(%q) unexpected error: %v", tt.taskType, err)
			}
			if got.Type != tt.wantType {
				t.Fatalf("ToCoreTask(%q).Type = %q, want %q", tt.taskType, got.Type, tt.wantType)
			}
		})
	}
}

// TestToCoreTask_InternalAliases 保证历史上在下发链路里出现过的其他写法仍能工作。
func TestToCoreTask_InternalAliases(t *testing.T) {
	tests := []struct {
		taskType string
		wantType model.TaskType
	}{
		{taskType: "ip_alive_scan", wantType: model.TaskTypeIpAliveScan},
		{taskType: "fast_port_scan", wantType: model.TaskTypePortScan},
		{taskType: "full_port_scan", wantType: model.TaskTypePortScan},
		{taskType: "service_scan", wantType: model.TaskTypeServiceScan},
		{taskType: "vuln_scan", wantType: model.TaskTypeVulnScan},
		{taskType: "poc_scan", wantType: model.TaskTypePocScan},
		{taskType: "weak_pass_scan", wantType: model.TaskTypeBrute},
		{taskType: "weakPassScan", wantType: model.TaskTypeBrute},
		{taskType: "brute_force", wantType: model.TaskTypeBrute},
		{taskType: "web_scan", wantType: model.TaskTypeWebScan},
		{taskType: "api_scan", wantType: model.TaskTypeApiScan},
		{taskType: "dir_scan", wantType: model.TaskTypeDirScan},
		{taskType: "subdomain_scan", wantType: model.TaskTypeSubdomain},
		{taskType: "subdomainScan", wantType: model.TaskTypeSubdomain},
		{taskType: "proxy_scan", wantType: model.TaskTypeProxyScan},
	}

	translator := NewTaskTranslator()
	for _, tt := range tests {
		t.Run(tt.taskType, func(t *testing.T) {
			got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "task-1", TaskType: tt.taskType})
			if err != nil {
				t.Fatalf("ToCoreTask(%q) unexpected error: %v", tt.taskType, err)
			}
			if got.Type != tt.wantType {
				t.Fatalf("ToCoreTask(%q).Type = %q, want %q", tt.taskType, got.Type, tt.wantType)
			}
		})
	}
}

// TestToCoreTask_Params 覆盖翻译时对各扫描器的默认参数约定。
func TestToCoreTask_Params(t *testing.T) {
	translator := NewTaskTranslator()

	t.Run("fastPortScan uses top100 and disables service detect", func(t *testing.T) {
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "fastPortScan"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Params["port"] != "top100" {
			t.Fatalf("port param = %v, want top100", got.Params["port"])
		}
		if got.Params["service_detect"] != false {
			t.Fatalf("service_detect param = %v, want false", got.Params["service_detect"])
		}
	})

	t.Run("fullPortScan uses 1-65535", func(t *testing.T) {
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "fullPortScan"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.PortRange != "1-65535" {
			t.Fatalf("PortRange = %q, want 1-65535", got.PortRange)
		}
	})

	t.Run("serviceScan takes port from target meta", func(t *testing.T) {
		input := mustInputTarget(t, []clientModel.Target{{
			Type:  "ip",
			Value: "10.0.0.1",
			Meta:  map[string]string{"port": "80,443"},
		}})
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "serviceScan", InputTarget: input})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Target != "10.0.0.1" {
			t.Fatalf("Target = %q, want 10.0.0.1", got.Target)
		}
		if got.PortRange != "80,443" {
			t.Fatalf("PortRange = %q, want 80,443", got.PortRange)
		}
	})

	t.Run("serviceScan falls back to full range", func(t *testing.T) {
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "serviceScan"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.PortRange != "1-65535" {
			t.Fatalf("PortRange = %q, want 1-65535", got.PortRange)
		}
	})

	t.Run("passScan is brute force, not vuln template scan", func(t *testing.T) {
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "passScan"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Type != model.TaskTypeBrute {
			t.Fatalf("Type = %q, want %q", got.Type, model.TaskTypeBrute)
		}
		if _, exists := got.Params["templates"]; exists {
			t.Fatalf("brute task must not carry vuln templates param: %v", got.Params)
		}
	})

	t.Run("subDomainScan sets brute mode", func(t *testing.T) {
		got, err := translator.ToCoreTask(&clientModel.Task{TaskID: "t", TaskType: "subDomainScan"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Params["mode"] != "brute" {
			t.Fatalf("mode param = %v, want brute", got.Params["mode"])
		}
	})

	t.Run("webScan defaults method GET and passes through meta and tool params", func(t *testing.T) {
		input := mustInputTarget(t, []clientModel.Target{{
			Type:  "url",
			Value: "http://example.com",
			Meta:  map[string]string{"crawl": "true"},
		}})
		got, err := translator.ToCoreTask(&clientModel.Task{
			TaskID:      "t",
			TaskType:    "webScan",
			InputTarget: input,
			ToolParams:  `{"crawl_depth":2}`,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Params["method"] != "GET" {
			t.Fatalf("method param = %v, want GET", got.Params["method"])
		}
		if got.Params["crawl"] != "true" {
			t.Fatalf("crawl meta was not merged: %v", got.Params)
		}
		if got.Params["tool_params"] != `{"crawl_depth":2}` {
			t.Fatalf("tool_params = %v", got.Params["tool_params"])
		}
	})
}

func mustInputTarget(t *testing.T, targets []clientModel.Target) string {
	t.Helper()
	data, err := json.Marshal(targets)
	if err != nil {
		t.Fatalf("marshal InputTarget: %v", err)
	}
	return string(data)
}
