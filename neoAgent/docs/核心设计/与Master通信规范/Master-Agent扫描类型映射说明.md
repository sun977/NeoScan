# Master-Agent 扫描类型映射说明

本文档详细说明了 Master 定义的**业务扫描场景 (Intent)** 如何映射到 Agent 的**原子执行能力 (Capability)**。

> 更新（2026-12-31）：已与 `internal/service/adapter/task_to_core.go` 及 `task_support.go` 对齐；POC 脚本扫描独立为 `TaskTypePocScan`（`poc_scan`），VulnScanner（Nuclei）为 `TaskTypeVulnScan`。
## 核心设计哲学
- **Master (Brain)**: 负责编排，定义"做什么"（例如：进行一次快速体检）。
- **Agent (Muscle)**: 负责执行，定义"怎么做"（例如：测量血压，参数为左臂）。

Agent 遵循 KISS 原则，只提供最基础的原子能力，通过参数组合来满足复杂的业务需求。

## 类型映射表

| Master 业务场景 (AgentScanType) | Agent 原子能力 (TaskType) | 参数配置 (Params) | 说明 |
| :--- | :--- | :--- | :--- |
| **`ipAliveScan`**<br>(IP探活) | `ip_alive_scan` | `ping: true` | 仅进行 ICMP/ARP 探测，不扫端口 |
| **`fastPortScan`**<br>(快速端口扫描) | `port_scan` | `ping: false`<br>`port: "top100"`<br>`service_detect: false` | 扫描 Top100 端口，不进行深度识别 |
| **`fullPortScan`**<br>(全量端口扫描) | `port_scan` | `port: "1-65535"`<br>`service_detect: false` | 全端口扫描 (不默认开启深度服务识别) |
| **`serviceScan`**<br>(服务识别) | `service_scan` | `port_range` 取 meta.port，缺省 `1-65535` | 针对特定端口进行深度指纹识别 (ServiceRunner 适配 PortServiceScanner) |
| **`vulnScan`**<br>(漏洞扫描) | `vuln_scan` | `templates: "cves"`<br>`severity: "critical,high,medium"` | VulnScanner（Nuclei 外部二进制，需安装 nuclei >= v3 + 模板）；`cves` 在 VulnScanner 内映射为 tag `cve` |
| **`pocScan`**<br>(POC扫描) | `poc_scan` | （后续 PocScanner 定义） | 独立 `TaskTypePocScan`（脚本型精准 POC，**暂缓/已留口子**，当前未注册 Runner/不上报能力）；不再复用 vuln_scan + custom_pocs |
| **`passScan`**<br>(弱口令扫描) | `brute_force` | — | 弱口令爆破（BruteScanner；不再映射 vuln_scan/weak_passwords） |
| **`webScan`**<br>(Web扫描) | `web_scan` | `method: "GET"`（`crawl` 由 meta 透传或自动判断，不再写死 true） | 包含爬虫、指纹识别的综合 Web 扫描 |
| **`apiScan`**<br>(API扫描) | `api_scan` | `crawl`<br>`crawl_depth` | 独立的 API 接口扫描（JS 接口提取等），不再借道 web_scan，见 docs/爬虫/web扫描模块重构文档.md |
| **`dirScan`**<br>(目录扫描) | `dir_scan` | `dict: "common.txt"` | 目录爆破 |
| **`subDomainScan`**<br>(子域名扫描) | `subdomain` | `mode: "brute"` | 子域名枚举 |
| **`proxyScan`**<br>(代理探测) | `proxy_scan` | `proxy_ports`/`threads`/`timeout`/`proxy_types`/`test_url`（占位参数） | 目标代理服务探测扫描（独立 `TaskTypeProxyScan`，与启动代理服务的 `proxy` 区分）；**当前仅骨架占位（未注册 Runner/不上报能力）**，发现/验证逻辑待方案评审后实现 |
| **`fileScan`**<br>(文件扫描) | —（当前不支持） | — | `task_to_core.go` 明确返回 `unsupported task type: fileScan` |
| **`otherScan`**<br>(其他扫描) | —（当前不支持） | — | `task_to_core.go` 明确返回 `unsupported task type: otherScan` |

## 特殊说明：代理服务 (Proxy)
- **Agent 端 `TaskTypeProxy`**: 指的是 Agent **自身启动一个代理服务**（如 Socks5 Server），供 Master 或其他节点作为跳板使用。
- **Master 端 `AgentScanTypeProxyScan`**: 指的是 **扫描目标主机是否开放了代理服务**。当前 Agent `task_to_core.go` 映射到独立 `TaskTypeProxyScan`（`proxy_scan`）；但 `ProxyScanScanner` 仅为占位骨架（`Run` 返回未实现错误）、**未注册 RunnerManager → 不上报 `proxyScan`**，待发现/验证逻辑实现后注册才会启用。

## 能力上报（TaskSupport）

`adapter.TaskSupportFor` 按 `RunnerManager` 实际注册的 Runner 生成上报列表（Core TaskType → Master scan_types）：
- 当前已注册：`apiScan, dirScan, fastPortScan, fullPortScan, ipAliveScan, passScan, serviceScan, subDomainScan, vulnScan, webScan`；
- `os_scan` 因 Master 无 `osScan` scan_type 不上报；
- `pocScan` 暂缓（已留口子）：仅在后续 `PocScanner` 注册后才会上报；只注册 VulnScanner 时不会上报。
- `proxyScan` 映射已存在（`TaskTypeProxyScan → proxyScan`），但 `ProxyScanScanner` 仅为占位骨架、未注册 RunnerManager，因此当前不会上报；待逻辑实现并注册后才会上报。

## 任务转换逻辑 (Task Compiler)
Master 在下发任务前，需要经过一个 `Compiler` 层：

```go
func Compile(intent AgentScanType, target string) model.Task {
    switch intent {
    case AgentScanTypeIpAliveScan:
        return model.Task{
            Type: model.TaskTypeIpAliveScan,
            Params: map[string]interface{}{"ping": true},
        }
    case AgentScanTypeFullPortScan:
        return model.Task{
            Type: model.TaskTypePortScan,
            Params: map[string]interface{}{"port": "1-65535", "service_detect": false},
        }
    // ... 其他映射
    }
}
```
