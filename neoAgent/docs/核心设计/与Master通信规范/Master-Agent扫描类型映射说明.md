# Master-Agent 扫描类型映射说明

> **Master 接口声明**：Master 侧 API/接口规范尚未定稿，后续将统一重新制定；本文涉及的 Master 任务字段、参数、下发/上报格式、ETL 映射等以届时统一规范为准，当前仅记录现状/提案。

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
| **`proxyScan`**<br>(代理探测) | `proxy_scan` | 候选输入（上游已筛出的 `ip:port` 列表）：`Task.Target`/`targets`/`candidates`；`threads`/`timeout`/`proxy_types`/`echo_url`（设计 v1.4，Master 字段待统一规划） | 独立 `TaskTypeProxyScan`（与启动代理服务的 `proxy` 区分）；**独立的「疑似代理地址确认/验证」功能**：输入为上游已处理的候选列表，只做确认，不做端口/资产发现，**不接入 `scan run`/pipeline**；当前仅骨架占位，**已注册 Runner 并向 Master 上报 `proxyScan` 能力**（Run 返回明确未实现错误）；**M2/M4 暂缓（2027-01-01 约定，等 Master 端接口/echo/ETL 配合）**；当前 CLI 仍是 `--target/--ports` 形态，M2 恢复后改为候选输入；**Master 侧接口待统一规划**；**Master 在 M2 完成前暂不派发 `proxyScan` 任务** |
| **`fileScan`**<br>(文件扫描) | —（当前不支持） | — | `task_to_core.go` 明确返回 `unsupported task type: fileScan` |
| **`otherScan`**<br>(其他扫描) | —（当前不支持） | — | `task_to_core.go` 明确返回 `unsupported task type: otherScan` |

## 特殊说明：代理服务 (Proxy)
- **Agent 端 `TaskTypeProxy`**: 指的是 Agent **自身启动一个代理服务**（如 Socks5 Server），供 Master 或其他节点作为跳板使用。
- **Master 端 `AgentScanTypeProxyScan`**: 指的是 **对上游已筛出的“疑似代理地址”做确认/验证**（独立功能，不是 `scan run` 的组成部分，也不负责端口/资产发现）。当前 Agent `task_to_core.go` 映射到独立 `TaskTypeProxyScan`（`proxy_scan`）；`ProxyScanScanner` 已注册到 `RunnerManager`、**自动上报 `proxyScan` 能力**（2027-01-01 按用户纠正）；当前仅为占位骨架（`Run` 返回明确未实现错误）；**M2 暂缓（2027-01-01 约定，等 Master 端配合：接口规范统一、echo 服务、结果/ETL/资产表联调），当前保留占位**；Master 在 M2 完成前暂不派发 `proxyScan` 任务。

## 能力上报（TaskSupport）

`adapter.TaskSupportFor` 按 `RunnerManager` 实际注册的 Runner 生成上报列表（Core TaskType → Master scan_types）：
- 当前已注册：`apiScan, dirScan, fastPortScan, fullPortScan, ipAliveScan, passScan, serviceScan, subDomainScan, vulnScan, webScan`；
- `os_scan` 因 Master 无 `osScan` scan_type 不上报；
- `pocScan` 暂缓（已留口子）：仅在后续 `PocScanner` 注册后才会上报；只注册 VulnScanner 时不会上报。
- `proxyScan` 映射已存在（`TaskTypeProxyScan → proxyScan`）；`ProxyScanScanner` 已注册到 `RunnerManager` 并自动上报 `proxyScan`（当前 Run 仍为占位、返回未实现错误，确认/验证逻辑实现后替换即可）。输入候选由上游/调用方提供（Agent 内部按设计 v1.4 的候选列表实现；**M2 暂缓等 Master 端配合**；Master 任务字段/格式待统一规划）。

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
