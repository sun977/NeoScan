package runner

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"neoagent/internal/core/factory"
	"neoagent/internal/core/model"
)

// RunnerManager 管理所有的 Runner
type RunnerManager struct {
	runners map[model.TaskType]Runner
	mu      sync.RWMutex
}

func NewRunnerManager() *RunnerManager {
	m := &RunnerManager{
		runners: make(map[model.TaskType]Runner),
	}

	// 初始化并注册 BruteScanner
	// 使用 Factory 获取全功能 BruteScanner
	bruteScanner := factory.NewFullBruteScanner()
	m.Register(bruteScanner)

	// 注册 AliveScanner
	aliveScanner := factory.NewAliveScanner()
	m.Register(aliveScanner)

	// 注册 PortScanner
	portScanner := factory.NewPortScanner()
	m.Register(portScanner)

	// 注册 ServiceScanner (使用 Adapter)
	// ServiceScanner 复用 PortScanner 的底层逻辑，但通过 Adapter 调整行为
	serviceRunner := NewServiceRunner(factory.NewPortScanner())
	m.Register(serviceRunner)

	// 注册 OsScanner (使用 Adapter)
	osScanner := factory.NewOsScanner()
	osRunner := NewOsRunner(osScanner)
	m.Register(osRunner)

	// 注册 WebScanner
	// 补齐 Master 集群下发 web_scan 任务的执行能力：
	// task_to_core.go 中 "web_scan" 会被翻译为 TaskTypeWebScan，
	// 若不在此注册，RunnerManager.Get 会报 "no runner found"，Master 侧任务必然失败。
	WebScanner := factory.NewWebScanner()
	m.Register(WebScanner)

	// 注册 ApiScanner
	// api_scan 独立成 TaskTypeApiScan（不再借道 web_scan 的 mode:"api" 参数），
	// 见 docs/爬虫/web扫描模块重构文档.md。
	ApiScanner := factory.NewApiScanner()
	m.Register(ApiScanner)

	// 注册 DirScanner
	// 补齐 Master 集群下发 dir_scan 任务的执行能力，见
	// docs/原子模块设计/目录扫描设计/DirScanner开发实施文档.md Task 4.1。
	DirScanner := factory.NewDirScanner()
	m.Register(DirScanner)

	// 注册 SubdomainScanner
	// 补齐 Master 集群下发 subDomainScan 任务的执行能力（task_to_core.go 已映射）。
	// 注册后 SupportedTaskTypes() 自动包含 subdomain，TaskSupportFor 自动上报 subDomainScan。
	SubdomainScanner := factory.NewSubdomainScanner()
	m.Register(SubdomainScanner)

	// 注册 VulnScanner（Nuclei 外部二进制封装）
	// 运行机需安装 nuclei（>= v3）与模板目录；注册后 TaskSupportFor 自动上报 vulnScan。
	// 注意：POC 脚本扫描（pocScan）为独立能力，由后续 PocScanner 注册后单独上报。
	VulnScanner := factory.NewVulnScanner()
	m.Register(VulnScanner)

	// 注册 ProxyScanScanner（目标代理服务探测扫描，独立功能，不接入 scan run/pipeline）。
	// 注册后 SupportedTaskTypes() 自动包含 proxy_scan，TaskSupportFor 自动上报 proxyScan，
	// Master 才能知道 Agent 具备该能力。当前 Run 仍为占位实现（返回明确未实现错误），
	// 待确认/验证逻辑实现后替换，不影响本注册与能力上报。
	ProxyScanScanner := factory.NewProxyScanScanner()
	m.Register(ProxyScanScanner)

	return m
}

// Register 注册一个 Runner
func (m *RunnerManager) Register(runner Runner) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.runners[runner.Name()] = runner
}

// Get 获取指定类型的 Runner
func (m *RunnerManager) Get(taskType model.TaskType) (Runner, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if runner, ok := m.runners[taskType]; ok {
		return runner, nil
	}
	return nil, fmt.Errorf("no runner found for task type: %s", taskType)
}

// SupportedTaskTypes 返回当前已注册 Runner 的全部任务类型（按字典序排序）。
// Agent 注册到 Master 时上报的 TaskSupport 应由此派生，保证"上报能力"与
// "实际可执行能力"来自同一份事实来源，避免在注册处硬编码一份容易过期的列表。
func (m *RunnerManager) SupportedTaskTypes() []model.TaskType {
	m.mu.RLock()
	defer m.mu.RUnlock()

	taskTypes := make([]model.TaskType, 0, len(m.runners))
	for taskType := range m.runners {
		taskTypes = append(taskTypes, taskType)
	}
	sort.Slice(taskTypes, func(i, j int) bool { return taskTypes[i] < taskTypes[j] })
	return taskTypes
}

// Execute 执行任务
func (m *RunnerManager) Execute(ctx context.Context, task *model.Task) ([]*model.TaskResult, error) {
	runner, err := m.Get(task.Type)
	if err != nil {
		return nil, err
	}

	return runner.Run(ctx, task)
}
