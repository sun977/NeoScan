package adapter

import (
	"sort"

	"neoagent/internal/core/model"
	"neoagent/internal/pkg/protocol"
)

// masterScanTypesByTaskType 描述 Core 任务类型到 Master scan_types 名称的对应关系。
//
// RunnerManager 以 Core 的 TaskType 为键注册 Runner，而 Agent 注册到 Master 时上报的
// TaskSupport 必须使用 Master 的枚举名（见 docs/Master-Agent数据传递契约.md）。
// 这里维护 Core -> Master 方向的映射，一个 Core 类型可以对应多个 Master 类型，
// 例如端口扫描既能承担 fastPortScan 也能承担 fullPortScan。
//
// 注意：当前 Master 的 scan_types 中没有 osScan，因此 os_scan 不在此映射中，
// 避免上报 Master 不认识的名称导致注册被拒绝。
var masterScanTypesByTaskType = map[model.TaskType][]protocol.MasterScanType{
	model.TaskTypeIpAliveScan: {protocol.MasterTypeIpAliveScan},
	model.TaskTypePortScan:    {protocol.MasterTypeFastPortScan, protocol.MasterTypeFullPortScan},
	model.TaskTypeServiceScan: {protocol.MasterTypeServiceScan},
	model.TaskTypeWebScan:     {protocol.MasterTypeWebScan},
	model.TaskTypeApiScan:     {protocol.MasterTypeApiScan},
	model.TaskTypeDirScan:     {protocol.MasterTypeDirScan},
	model.TaskTypeBrute:       {protocol.MasterTypePassScan},
	// Nuclei 漏洞扫描与 POC 脚本扫描是两种独立能力；只注册了 VulnScanner 时不得上报 pocScan。
	model.TaskTypeVulnScan:  {protocol.MasterTypeVulnScan},
	model.TaskTypePocScan:   {protocol.MasterTypePocScan},
	model.TaskTypeSubdomain: {protocol.MasterTypeSubDomainScan},
	model.TaskTypeProxyScan: {protocol.MasterTypeProxyScan},
}

// TaskSupportFor 根据 RunnerManager 中已注册的 Core 任务类型生成上报给 Master 的
// TaskSupport 列表。结果去重并按字典序排序，保证注册请求稳定可预期（便于日志比对与测试）。
func TaskSupportFor(taskTypes []model.TaskType) []string {
	seen := make(map[string]struct{}, len(taskTypes))
	support := make([]string, 0, len(taskTypes))
	for _, taskType := range taskTypes {
		for _, masterScanType := range masterScanTypesByTaskType[taskType] {
			name := string(masterScanType)
			if _, exists := seen[name]; exists {
				continue
			}
			seen[name] = struct{}{}
			support = append(support, name)
		}
	}
	sort.Strings(support)
	return support
}
