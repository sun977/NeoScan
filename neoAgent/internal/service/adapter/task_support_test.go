package adapter

import (
	"reflect"
	"testing"

	"neoagent/internal/core/model"
)

// TestTaskSupportFor_EachCoreType 验证 Core -> Master 的 TaskSupport 映射。
func TestTaskSupportFor_EachCoreType(t *testing.T) {
	tests := []struct {
		name     string
		taskType model.TaskType
		want     []string
	}{
		{name: "ip alive", taskType: model.TaskTypeIpAliveScan, want: []string{"ipAliveScan"}},
		{name: "port scan", taskType: model.TaskTypePortScan, want: []string{"fastPortScan", "fullPortScan"}},
		{name: "service scan", taskType: model.TaskTypeServiceScan, want: []string{"serviceScan"}},
		{name: "web scan", taskType: model.TaskTypeWebScan, want: []string{"webScan"}},
		{name: "api scan", taskType: model.TaskTypeApiScan, want: []string{"apiScan"}},
		{name: "dir scan", taskType: model.TaskTypeDirScan, want: []string{"dirScan"}},
		{name: "brute force", taskType: model.TaskTypeBrute, want: []string{"passScan"}},
		{name: "vuln scan", taskType: model.TaskTypeVulnScan, want: []string{"vulnScan"}},
		{name: "poc scan", taskType: model.TaskTypePocScan, want: []string{"pocScan"}},
		{name: "proxy scan", taskType: model.TaskTypeProxyScan, want: []string{"proxyScan"}},
		{name: "subdomain", taskType: model.TaskTypeSubdomain, want: []string{"subDomainScan"}},
		// 以下 Core 类型当前没有合适的 Master scan_type，不应上报。
		{name: "os scan not advertised", taskType: model.TaskTypeOsScan, want: []string{}},
		{name: "proxy not advertised", taskType: model.TaskTypeProxy, want: []string{}},
		{name: "raw cmd not advertised", taskType: model.TaskTypeRawCmd, want: []string{}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TaskSupportFor([]model.TaskType{tt.taskType})
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("TaskSupportFor(%q) = %v, want %v", tt.taskType, got, tt.want)
			}
		})
	}
}

// TestTaskSupportFor_RegisteredRunners 验证由 RunnerManager 当前注册的 Runner 集合
// 派生出的上报列表包含所有已落地扫描器的 Master 名称。
func TestTaskSupportFor_RegisteredRunners(t *testing.T) {
	// 与 runner.NewRunnerManager 当前注册的 Runner 一一对应
	registered := []model.TaskType{
		model.TaskTypeBrute,
		model.TaskTypeIpAliveScan,
		model.TaskTypePortScan,
		model.TaskTypeServiceScan,
		model.TaskTypeOsScan,
		model.TaskTypeWebScan,
		model.TaskTypeApiScan,
		model.TaskTypeDirScan,
		model.TaskTypeSubdomain,
		model.TaskTypeVulnScan,
	}
	want := []string{
		"apiScan",
		"dirScan",
		"fastPortScan",
		"fullPortScan",
		"ipAliveScan",
		"passScan",
		"serviceScan",
		"subDomainScan",
		"vulnScan",
		"webScan",
	}
	if got := TaskSupportFor(registered); !reflect.DeepEqual(got, want) {
		t.Fatalf("TaskSupportFor(registered runners) = %v, want %v", got, want)
	}
}

func TestTaskSupportFor_DedupAndEmpty(t *testing.T) {
	got := TaskSupportFor([]model.TaskType{model.TaskTypePortScan, model.TaskTypePortScan})
	want := []string{"fastPortScan", "fullPortScan"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("duplicate task types should be deduplicated: got %v, want %v", got, want)
	}
	if got := TaskSupportFor(nil); len(got) != 0 {
		t.Fatalf("TaskSupportFor(nil) = %v, want empty", got)
	}
}
