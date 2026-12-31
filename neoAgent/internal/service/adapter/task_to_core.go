// TaskTranslator 负责将 Master 下发的任务 转换为 Core 可以处理的任务模型
// 从精简角度考虑，agent 仅支持资产扫描、端口扫描、服务扫描、漏洞扫描、POC 扫描、密码扫描、Web 扫描这 7 种任务类型
package adapter

import (
	"encoding/json"
	"fmt"
	"neoagent/internal/core/model"
	clientModel "neoagent/internal/model/client"
)

// TaskTranslator 负责将 Master 协议转换为 Core 模型
type TaskTranslator struct{}

func NewTaskTranslator() *TaskTranslator {
	return &TaskTranslator{}
}

// ToCoreTask 将 Client Task 转换为 Core Task
func (t *TaskTranslator) ToCoreTask(ct *clientModel.Task) (*model.Task, error) {
	// 1. 解析 InputTarget
	var targets []clientModel.Target
	// 如果 InputTarget 为空或者解析失败，视为无目标任务或从 Params 获取
	if ct.InputTarget != "" {
		_ = json.Unmarshal([]byte(ct.InputTarget), &targets)
	}

	targetValue := ""
	meta := make(map[string]interface{})
	if len(targets) > 0 {
		targetValue = targets[0].Value
		for k, v := range targets[0].Meta {
			meta[k] = v
		}
	}

	// 2. 创建基础 Core Task
	// 默认使用 Master 传递的类型，如果 switch 中有特殊处理则覆盖
	coreTask := model.NewTask(model.TaskType(ct.TaskType), targetValue)
	coreTask.ID = ct.TaskID

	// 3. 合并 Meta 到 Params
	for k, v := range meta {
		coreTask.Params[k] = v
	}

	// 4. 根据任务类型精细化配置
	// 假设 Master 传递的 TaskType 字符串与这里的 case 匹配
	switch ct.TaskType {
	case "ip_alive_scan", "ipAliveScan":
		coreTask.Type = model.TaskTypeIpAliveScan
		coreTask.Params["ping"] = true
		coreTask.Params["port"] = ""

	case "fast_port_scan", "fastPortScan":
		coreTask.Type = model.TaskTypePortScan
		coreTask.Params["port"] = "top100"
		coreTask.Params["service_detect"] = false

	case "full_port_scan", "fullPortScan":
		coreTask.Type = model.TaskTypePortScan
		coreTask.PortRange = "1-65535"
		coreTask.Params["service_detect"] = false

	case "service_scan", "serviceScan":
		coreTask.Type = model.TaskTypeServiceScan
		if p, ok := meta["port"]; ok {
			coreTask.PortRange = p.(string)
		} else {
			coreTask.PortRange = "1-65535"
		}

	case "vuln_scan", "vulnScan":
		coreTask.Type = model.TaskTypeVulnScan
		coreTask.Params["templates"] = "cves"
		coreTask.Params["severity"] = "critical,high,medium"

	case "poc_scan", "pocScan":
		// POC 脚本扫描独立于 Nuclei 漏洞扫描：由后续 PocScanner（TaskTypePocScan）承担。
		// 不再复用 vuln_scan + templates=custom_pocs（自定义 YAML POC 走 vuln_scan 的 templates）。
		coreTask.Type = model.TaskTypePocScan

	// Master 的弱口令扫描枚举名是 passScan；weakPassScan/weak_pass_scan 为历史
	// 兼容别名。它们都应落到爆破扫描器 (TaskTypeBrute)，而不是漏洞扫描
	// (TaskTypeVulnScan)：模板扫描无法完成协议级弱口令验证。
	case "passScan", "weak_pass_scan", "weakPassScan", "brute_force":
		coreTask.Type = model.TaskTypeBrute

	case "web_scan", "webScan":
		coreTask.Type = model.TaskTypeWebScan
		coreTask.Params["method"] = "GET"
		// 不再写死 coreTask.Params["crawl"] = true。
		// 若 Master 下发的任务里携带了爬虫相关的显式参数，会在上面第 3 步
		// "合并 Meta 到 Params" 时随 meta 一起透传进来；若当前 Master 协议
		// 尚未定义对应字段，这里不写 crawl，效果是这条路径自然落入
		// WebScanner.resolveCrawlDepth 的 default 分支（自动判断），
		// 与 CLI 任务的决策路径保持统一。

	case "api_scan", "apiScan":
		coreTask.Type = model.TaskTypeApiScan // 不再借道 web_scan（web扫描模块重构文档.md 第三节）
		// mode:"api" 参数随之废弃：ApiScanner 是独立 TaskType，被调度到即代表
		// 用户已显式表达意图，不需要 mode 参数区分。Params 只需要传
		// crawl/crawl_depth 等真正影响执行方式的参数（与上面 "web_scan" 分支
		// 的处理方式对称，不重复写一遍相同的三态解析逻辑——如果两个 case 未来
		// 的参数解析代码开始出现大量重复，再考虑抽取公共函数，当前只有两行
		// 不构成重复到需要抽取的程度）。

	case "dir_scan", "dirScan":
		coreTask.Type = model.TaskTypeDirScan

	// Master 枚举名为 subDomainScan（D 大写）；同时兼容历史 snake_case/camelCase 写法。
	case "subdomain_scan", "subdomainScan", "subDomainScan":
		coreTask.Type = model.TaskTypeSubdomain
		coreTask.Params["mode"] = "brute"

	// 目标代理服务探测扫描（proxyScan）：对目标发现/验证开放代理。
	// 注意与 TaskTypeProxy（Agent 自身启动代理/端口转发服务）区分。
	case "proxyScan", "proxy_scan":
		coreTask.Type = model.TaskTypeProxyScan

	// 以下 Master 扫描类型当前没有对应的 Core Runner，明确返回错误而不是
	// 让原样类型一路透传到执行阶段再报 "no runner found"，便于定位契约缺口。
	case "fileScan", "file_scan", "otherScan", "other_scan":
		return nil, fmt.Errorf("unsupported task type: %s", ct.TaskType)
	}

	// 5. 处理 ToolParams (如果需要覆盖)
	if ct.ToolParams != "" {
		coreTask.Params["tool_params"] = ct.ToolParams
	}

	return coreTask, nil
}
