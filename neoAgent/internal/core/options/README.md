# 任务参数解析与校验 (options)

- **版本**: v1.1
- **日期**: 2026-12-31

## 作用

`options` 包是 CLI 与核心任务模型 (`internal/core/model.Task`) 之间的**唯一合法转换层**。

每一种扫描能力都对应一个 `XxxOptions` 结构体，统一实现 `types.go` 中定义的 `TaskOption` 接口：

```go
type TaskOption interface {
	Validate() error      // 校验参数合法性（含默认值兜底、必填项检查）
	ToTask() *model.Task  // 转换为核心任务模型，供 RunnerManager 执行
}
```

存在这一层的意义：
*   **类型安全**：CLI Flag 直接绑定到结构体字段，避免 Runner 侧用 `map[string]interface{}` 做类型断言时的隐式失败。
*   **默认值集中管理**：所有默认值（如端口、并发数、超时时间）都在 `NewXxxOptions()`/`Validate()` 中定义一次，不会散落在 CLI 命令代码里。
*   **CLI 与 Master 行为对齐**：`ToTask()` 产出的都是同一个 `model.Task`，无论指令来自命令行还是 Master 下发，最终都走 `RunnerManager.Execute()` 这一条路径。

## 目录结构

| 文件 | 对应指令 | TaskType | 说明 |
| :--- | :--- | :--- | :--- |
| `interface.go` | - | - | 定义 `TaskOption` 接口，所有 `XxxOptions` 的公共契约 |
| `output.go` | 通用 | - | `OutputOptions`，定义 `-oc`/`-oj` 等结果输出参数，供各 Options 组合复用 |
| `scan_alive.go` | `scan alive` | `ip_alive_scan` | IP 存活扫描（ICMP/ARP/TCP） |
| `scan_port_service.go` | `scan port` | `port_scan` | 端口扫描 + 可选深度服务识别 |
| `scan_os.go` | `scan os` | `os_scan` | 操作系统识别 |
| `scan_web.go` | `scan web` | `web_scan` | Web 综合扫描（指纹/爬取/截图） |
| `scan_api.go` | `scan api` | `api_scan` | API 扫描（JS 接口提取；独立 Runner） |
| `scan_brute.go` | `scan brute` | `brute_force` | 弱口令爆破，含按 `service` 推断默认端口的逻辑 |
| `scan_dir.go` | `scan dir` | `dir_scan` | 目录扫描参数定义（DirScanner 已实现） |
| `scan_vuln.go` | `scan vuln` | `vuln_scan` | 漏洞扫描参数定义（VulnScanner 已实现：Nuclei 外部二进制封装，需安装 nuclei >= v3；脚本型 POC 的 PocScanner 暂缓（已留口子，以后再继续）） |
| `scan_subdomain.go` | `scan subdomain` | `subdomain` | 子域名扫描参数定义（SubdomainScanner 已实现） |
| `scan_proxy_scan.go` | `scan proxy_scan` | `proxy_scan` | 目标代理服务探测扫描骨架（Master `proxyScan`；占位未实现，**已注册 RunnerManager 并上报 `proxyScan`**；**M2 暂缓，等 Master 端配合**；与 `proxy` 命令区分） |
| `proxy.go` | `neoAgent proxy` | `proxy` | 代理/端口转发参数定义（⚠️ 底层 Runner 仍未接入；命令只打印 Task JSON） |
| `scan_run.go` | `scan run` | - | `ScanRunOptions`，**不实现 `TaskOption` 接口**，是自动化全流程扫描（Pipeline）专用的参数容器，一次运行内部会编排出多个子任务，因此没有单一的 `ToTask()` |

> **当前实现状态（2026-12-31）**：`scan_dir`（DirScanner）、`scan_vuln`（VulnScanner：Nuclei 外部二进制封装，运行机需安装 nuclei >= v3 + 模板）、`scan_subdomain`（SubdomainScanner）、`scan_api`（ApiScanner）均已实现并注册到 RunnerManager；`proxy` 与脚本型 POC（`TaskTypePocScan`/PocScanner 暂缓、已留口子）尚未实现（`poc_scan` 任务目前无 Runner，能力上报也不会包含 `pocScan`）。`scan_run` 全量模式包含 Web → Vuln → Brute，可用 `--no-vuln` 关闭 Vuln。完整参数与实现状态见 [`docs/核心设计/指令集规范/Agent指令集规范.md`](../../../docs/核心设计/指令集规范/Agent指令集规范.md) 第 3 章。另：`scan_proxy_scan.go`（目标代理探测扫描 `proxy_scan`）已建骨架与参数，确认/验证逻辑未实现（占位 Scanner 返回明确未实现错误），但**已注册 RunnerManager 并上报 `proxyScan` 能力**（2027-01-01 更正）；**M2 暂缓（等 Master 端接口/echo/ETL 配合），当前保留占位**，Master 在 M2 完成前暂不派发 `proxyScan` 任务；不接入 `scan run`/pipeline；`proxy.go` 是 Agent 自身代理服务参数，与 `proxy_scan` 不同。

## 如何使用（新增一个扫描指令的标准流程）

以新增 `scan_xxx.go` 为例：

1.  **定义结构体**：字段与 CLI Flag 一一对应，只保留该指令需要的参数。
2.  **实现 `NewXxxOptions()`**：给出合理默认值（超时、并发数、模式等）。
3.  **实现 `Validate() error`**：校验必填项，需要"缺省值推断"的逻辑（如 `scan_brute.go` 按 `service` 推断默认端口）也放在这里，而不是放在 CLI 命令或 `ToTask()` 里。
4.  **实现 `ToTask() *model.Task`**：调用 `model.NewTask(TaskType, target)`，把字段写入 `task.Params`；如需支持结果输出，调用 `o.Output.ApplyToParams(task.Params)`。
5.  **CLI 侧接入**（`cmd/agent/scan/xxx.go`）：
    ```go
    opts := options.NewXxxOptions()
    // ... 绑定 Flags 到 opts 字段 ...
    if err := opts.Validate(); err != nil {
        return err
    }
    task := opts.ToTask()
    manager := runner.NewRunnerManager()
    results, err := manager.Execute(ctx, task)
    ```

更完整的接入流程（含 Scanner 实现、Factory 注册、Runner 注册）参见 [`docs/00.原子扫描器开发指南[定稿].md`](../../../docs/00.原子扫描器开发指南[定稿].md)。

## 相关文档
*   [`docs/核心设计/指令集规范/Agent指令集规范.md`](../../../docs/核心设计/指令集规范/Agent指令集规范.md)：每个 TaskType 的完整参数表格与实现状态。
*   [`docs/00.原子扫描器开发指南[定稿].md`](../../../docs/00.原子扫描器开发指南[定稿].md)：新增原子扫描能力的完整 5 步流程。
