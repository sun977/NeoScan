# VulnScanner 模块设计文档（Phase 5.2）

> 状态：**Phase 1 已实现（v0.3，2026-12-31）**。决策：Phase 1 采用 **外部 nuclei 二进制封装**（短期外置；后续可评估内嵌二进制/库嵌入，Engine 接口预留）；**POC 能力独立建模**——`VulnScanner`（Nuclei，`vulnScan`）与后续 `PocScanner`（POC 脚本，`pocScan`）分开，按实际 Runner 上报能力；Nuclei 自定义 YAML POC 属于 `VulnScanner` 的 `--templates` 能力。
> 对应开发进度清单：`docs/开发进度.md` §0.5。
> 参考既有实现风格：`internal/core/scanner/dir/`、`internal/core/scanner/subdomain/`（原子扫描器隔离、`reporter.TabularData`、参数解析）。

## 1. 背景与目标

补齐 Agent 侧真正的漏洞扫描能力：在 `internal/core/scanner/vuln/` 内封装 Nuclei（YAML 模板引擎），使 Agent 具备与端口/Web/子域名等平级的 `vuln_scan` 执行能力。

目标：
- CLI：`scan vuln` 真正可执行（去掉 `vuln scan not implemented yet`）。
- 集群：`RunnerManager` 注册后自动上报 `vulnScan`/`pocScan`（1a 预留的 `TaskSupportFor` 映射生效）。
- 全流程：`scan run` 的 `ServiceDispatcher` 替换掉 Vuln 占位 TODO，落地“Vuln First, Brute Last”，并利用 WebScanner 的 `TechStack` 做模板标签过滤。
- 结果：输出结构化 findings，字段与 Master ETL 的 `VulnFindingAttributes` 对齐，为后续 1b 入库做准备。

## 2. 实现前现状核对（2026-12-31 评审时快照；当前状态见 §14）

> 本节记录 Phase 1 实现前的代码现状，用于说明问题背景；实现后状态以 §14 为准。

| 项 | 现状 |
|---|---|
| `internal/core/scanner/vuln/` | **不存在** |
| `cmd/agent/scan/vuln.go` | 命令已注册，但 `RunE` 直接返回 `vuln scan not implemented yet` |
| `internal/core/options/scan_vuln.go` | 仅 `Target/Templates/Severity/Output`，`Severity` 默认 `medium,high,critical`，无校验/其他参数 |
| `internal/core/pipeline/dispatcher.go` | `dispatchHighPriority` 中 Vuln 是占位（仅日志 + `// TODO: 调用真实的 Vuln Scanner`）；与 Web 在同一个 WaitGroup 并行启动，拿不到 Web 结果 |
| `internal/core/pipeline/auto_runner.go` | `report()` 只输出 Web 与 Brute 结果，未输出 Vuln；`NewServiceDispatcher` 只注入 brute/web |
| `internal/core/model/result_vuln.go` | 仅有简单 `VulnResult{ID,Name,Severity,Description,Reference}` + `BruteResult`；`PipelineContext.VulnResults []*model.VulnResult` 已存在 |
| `internal/core/model/result_web.go` | `WebResult.TechStack []string` 可用 |
| `internal/executor/nuclei/nuclei_executor.go` | 外部 nuclei 二进制执行器骨架：有 `buildNucleiCommand`/`parseNucleiOutput` 雏形，但 `Execute` 仍标 TODO、基于 `base.Task` 的 Executor 体系，且 `executor/manager` **未接入 app**，处于闲置状态 |
| Go 依赖 | `go.mod` 中 `github.com/projectdiscovery/nuclei/v2 v2.7.1 // indirect`，来自参考仓库 `docs/references/sbscan`（SweetBabyScan）的引用，不是生产代码使用；无 nuclei v3 依赖 |
| 本机环境 | 未安装 `nuclei` 二进制（`command -v nuclei` 失败） |
| 1a 契约 | `task_to_core.go`：`vuln_scan/vulnScan → TaskTypeVulnScan`（params: templates=`cves`, severity=`critical,high,medium`）；`poc_scan/pocScan → TaskTypeVulnScan`（templates=`custom_pocs`）；`task_support.go` 已映射 `TaskTypeVulnScan → vulnScan, pocScan` |

## 3. 方案选型：Nuclei 集成方式

### 方案 A：外部 nuclei 二进制封装（**推荐 Phase 1**）

- Agent 用 `os/exec` 调用 `nuclei`（可配置路径：`--nuclei-path` / task 参数 `nuclei_path`，默认 `nuclei`），使用 JSONL 输出，解析成结果。
- 要求运行机安装 nuclei（建议 v3+）与模板目录；缺失时返回明确错误（参照 SubdomainScanner `-w` 文件缺失的 fail-fast 经验）。
- 无新 Go 依赖，编译/二进制体积不变；与既有 `internal/executor/nuclei` 骨架思路一致（但不在其上报废代码，独立实现于 `scanner/vuln` 满足原子隔离）。
- 离线/内网场景：可把 nuclei 二进制与 templates 目录随部署下发，通过参数指定路径。

### 方案 B：nuclei v3 Go 库嵌入

- `import github.com/projectdiscovery/nuclei/v3/pkg/...`，单二进制体验最好。
- 代价：依赖树极大（编译时间/二进制体积显著膨胀）、模板加载/执行 API 复杂、与现有 Go 版本/依赖可能冲突；需要先做 PoC 验证可行性。

### 对比

| 维度 | A 外部二进制 | B 库嵌入 |
|---|---|---|
| 实现成本/风险 | 低-中，风险小 | 高，依赖冲突/体积/API 复杂度 |
| 部署体验 | 需安装 nuclei + templates | 单二进制 |
| 依赖体积 | 无新增 | 显著增加 go.mod / 二进制 |
| 模板生态 | 直接复用 nuclei 官方模板 | 同左，但需确认加载方式 |
| 离线/内网 | 可随部署下发二进制+模板 | 内嵌模板可行但体积更大 |
| Phase 1 建议 | ✅ 推荐先落地 | 留作 Phase 2 需要单二进制时再评估 |

**决策（2026-12-31 已确认）**：Phase 1 采用方案 A（外部二进制封装），抽象 `Engine` 接口（见 §6）；后续可评估内嵌二进制（按平台构建嵌入 + 运行时释放）或库嵌入，不影响 Scanner/CLI/Dispatcher 接口。

**部署前置要求（必须写入部署文档）**：使用漏洞扫描能力（`scan vuln` / `scan run` 的 Vuln 阶段 / 集群 `vulnScan` 任务）时，**Agent 运行机需另行安装 Nuclei（建议 v3+）并准备模板目录**；可通过 `--nuclei-path` / task 参数 `nuclei_path` 指定二进制路径，默认从 `PATH` 查找 `nuclei`；缺失时返回明确错误（`scan run` 中告警跳过，不中断其他阶段）。

**Nuclei 自定义 YAML POC 的定位**：Nuclei 本身支持自定义 YAML 模板/POC，这部分归 `VulnScanner` 的 `--templates`（文件/目录，可多个）能力，不需要也不应该塞进 `PocScanner`；`PocScanner`（`pocScan`）留给**非 YAML 的脚本型精准 POC**（如 Python/Shell 等，本地可信目录/白名单、超时与资源限制、结果对齐 Master ETL `poc_scan`），本期不实现，仅预留任务类型与能力上报。

## 4. 范围（Phase 1）

**做：**
- 单个目标（URL/host）的 Nuclei 模板扫描：`-t/--templates`、`--severity`、`--tags`、`--nuclei-path`、`--rate-limit`、`--concurrency`、`--timeout`、`--retries`、`-q/--quiet`、全局 `--oj/--oc`。
- JSONL 解析 → `VulnFinding`（字段与 Master ETL `VulnFindingAttributes` 对齐）→ `VulnScanResult`（实现 `reporter.TabularData`）。
- 结果去重（template-id + host + matched-at）与排序（severity 高→低，再按 template-id/host）。
- `factory.NewVulnScanner` + `RunnerManager` 注册（TaskSupport 自动上报 `vulnScan`/`pocScan`）。
- `scan run` 高优先级阶段顺序调整为 **Web → Vuln**（Vuln 使用 WebResults 的 URL + TechStack 推导 tags），然后才是 Brute；`report()` 增加 Vuln 输出；`--no-vuln` 开关（默认全量模式下开启，nuclei 不可用时告警跳过而不是中断整个 run）。
- 单测 + fake nuclei E2E（真实 nuclei 缺失时跳过）。

**不做（留后续）：**
- nuclei 库嵌入（Phase 2 评估）。
- 自动下载/更新 nuclei 二进制与模板。
- 多目标批量并发（Engine 接口预留 `Targets []string`；CLI 单目标）。
- Master ETL 入库（属 Master 侧 1b；本模块只保证结果 JSON 与 `VulnFindingAttributes` 字段对齐）。
- 认证/Cookie/Headless/Interactsh 等高级 Nuclei 参数（可通过 `extra_args` 透传，默认关闭）。

## 5. 结果模型（`internal/core/scanner/vuln/result/result.go`）

```go
// VulnFinding 单条漏洞发现结果（字段与 Master ETL VulnFindingAttributes 对齐）
type VulnFinding struct {
    ID               string   `json:"id"`                         // Nuclei template-id（ETL 的 id）
    TemplatePath     string   `json:"template_path,omitempty"`
    Name             string   `json:"name"`
    Type             string   `json:"type,omitempty"`             // http/network/dns/file/...
    Severity         string   `json:"severity"`                   // critical/high/medium/low/info/unknown（统一小写）
    Description      string   `json:"description,omitempty"`
    Solution         string   `json:"solution,omitempty"`         // nuclei info.remediation
    Reference        string   `json:"reference,omitempty"`        // 多个参考链接用 ", " 连接（ETL 为 string）
    CVE              string   `json:"cve,omitempty"`              // 首个 CVE（若 classification.cve-id 非空）
    CVEIDs           []string `json:"cve_ids,omitempty"`
    IP               string   `json:"ip,omitempty"`
    Port             int      `json:"port,omitempty"`             // 从 URL/host 解析（尽量）
    URL              string   `json:"url,omitempty"`              // matched-at（ETL 的 url）
    Host             string   `json:"host,omitempty"`
    TargetType       string   `json:"target_type,omitempty"`      // web / service / host
    MatchedAt        string   `json:"matched_at,omitempty"`
    ExtractedResults []string `json:"extracted_results,omitempty"`
    Tags             []string `json:"tags,omitempty"`
    Timestamp        string   `json:"timestamp,omitempty"`
    CurlCommand      string   `json:"curl_command,omitempty"`
    Evidence         string   `json:"evidence,omitempty"`         // 紧凑证据摘要（截断后的 request/response/extracted）
    Confidence       float64  `json:"confidence,omitempty"`       // 预留（Phase 1 不臆造，可留空）
}

type ScanStats struct {
    Targets      int   `json:"targets"`
    Findings     int   `json:"findings"`
    OutputLines  int   `json:"output_lines"`   // 解析到的 JSONL 行数
    SkippedLines int   `json:"skipped_lines"`  // 非 JSON/解析失败/空行外的噪声行数
    DurationMs   int64 `json:"duration_ms"`
}

type VulnScanResult struct {
    Target    string         `json:"target"`
    StartTime time.Time      `json:"start_time"`
    EndTime   time.Time      `json:"end_time,omitempty"`
    Findings  []*VulnFinding `json:"findings"`
    Stats     ScanStats      `json:"stats"`
}
```

- 实现 `reporter.TabularData`：`Headers = [TemplateID, Severity, Name, Host, MatchedAt]`，`Rows` 对应输出；CLI 走 `ConsoleReporter` + `--oj/--oc`。
- `Nuclei JSONL → VulnFinding` 映射：
  - `template-id → ID`；`template-path`；`info.name → Name`；`info.severity → Severity`（小写，未知归 `unknown`）；`info.description`；`info.remediation → Solution`；`info.reference []string → Reference`（join）；`info.tags → Tags`；`info.classification.cve-id → CVEIDs/CVE`；`type → Type`；`host`；`matched-at → MatchedAt/URL`；`extracted-results`；`ip`；`port`（nuclei 输出有 `port` 则用之，否则从 matched-at 解析）；`timestamp`；`curl-command`；`request`/`response` 截断后拼入 `Evidence`（如各 2KB 上限，避免结果过大）；`target_type` 按 URL scheme/协议判定（http/https→web，其余 service/host）。
- 与 `model.VulnResult` 的关系：`PipelineContext.VulnResults` 保持 `[]*model.VulnResult`，由 findings 转摘要（ID=首个 CVE 或 template-id，Name，Severity，Description，Reference=join）供 `auto_runner.report()` 打印；详细结果以 `TaskResult.Result = *VulnScanResult` 返回（CLI/集群共用）。

## 6. 引擎接口与执行流程

```go
// internal/core/scanner/vuln/engine/engine.go
type ScanRequest struct {
    Targets     []string
    Templates   []string // 模板路径/目录或逻辑别名
    Severity    []string
    Tags        []string
    ExcludeTags []string
    RateLimit   int
    Concurrency int
    Timeout     time.Duration // 单请求超时（nuclei -timeout，秒）
    Retries     int
    ExtraArgs   []string
}

type Engine interface {
    Name() string
    Check(ctx context.Context) error // 检查 nuclei 可执行文件/模板可用性（fail fast）
    Scan(ctx context.Context, req ScanRequest) ([]*result.VulnFinding, error)
}
```

- `BinaryEngine`：保存 `nucleiPath`、默认参数；`Scan` 构建参数并 `exec.CommandContext` 执行，读取 stdout 逐行解析 JSONL，stderr 汇总为诊断；处理非零退出码但 stdout 有有效 JSONL 的情况（与 Nuclei 行为一致：有 findings 也可能进程退出码非 0）；`ctx` 取消/超时返回 `ctx.Err()`。
- 命令参数（已对照 Nuclei v3.11.1 `--help` 校验；默认模板与自定义模板均实测通过）：
  `-jsonl -silent -no-color -u <target> [-t <templates...>] [-severity <list>] [-tags <list>] [-etags <list>] [-rl <rate>] [-c <concurrency>] [-timeout <seconds>] [-retries <n>]` + `ExtraArgs`。
  多模板：`-t a -t b` 或逗号分隔；按实际 nuclei 版本验证。
- **逻辑别名处理**：`task_to_core.go` 当前给 Master 任务写 `templates=cves` / `templates=custom_pocs`：
  - `cves` → 建议映射为 `-tags cve`（或按实际 nuclei 模板目录配置，实现时验证并同步修正 `task_to_core.go` 的参数值）；
  - `custom_pocs` → 指向自定义模板目录（可通过 `--templates` 或参数 `custom_template_dir` 指定；默认 `nuclei-templates/custom` 或环境可配）。
  - 若用户传入普通路径/URL，则原样作为 `-t` 参数。
- `Run(ctx, task)`：解析 params → 校验 target（URL/host 原样，不强制根域名）→ `Engine.Check`（缺失明确报错）→ 解析 templates/severity/tags 等 → `Engine.Scan` → 去重/排序 → `VulnScanResult`，按 `model.TaskResult{Status: success, Result: scanResult}` 返回。
- 错误语义：`nuclei` 不存在/不可执行 → 明确错误；模板不存在 → nuclei 自身报错返回；无 findings → 正常成功，空 findings；上下文取消 → 返回 ctx 错误（部分结果可保留可选）。
- 进度：task 参数 `progress` 控制 stderr 摘要输出（CLI 默认开，`-q` 关，server 缺省 false）。

## 7. 参数与 CLI 设计

### 7.1 `scan vuln`（`cmd/agent/scan/vuln.go` + `options/scan_vuln.go`）

| Flag | 默认 | task.Params key | 说明 |
|---|---|---|---|
| `-t, --target` | 必填 | Task.Target | 目标 URL/主机（已在） |
| `--templates` | 内置/默认模板 | `templates` | 模板路径/目录，逗号分隔；支持逻辑别名 `cves` / `custom_pocs` |
| `--severity` | `medium,high,critical`（已在） | `severity` | 严重级别过滤 |
| `--tags` | 空 | `tags` | 标签过滤（如 wordpress,php） |
| `--nuclei-path` | `nuclei` | `nuclei_path` | nuclei 可执行文件路径 |
| `--rate-limit` | 150 | `rate_limit` | 每秒请求数（`-rl`） |
| `--concurrency` | 25 | `concurrency` | 模板并发（`-c`） |
| `--timeout` | 10（秒） | `request_timeout`（避免与任务超时混淆） | 单请求超时（`-timeout`） |
| `--retries` | 1 | `retries` | 请求重试次数 |
| `-q, --quiet` | false | `progress = !quiet` | 关闭过程输出 |
| 全局 `--oj/--oc` | - | output params | 沿用现有输出 |

`ToTask()`：`task.Timeout = 1h`（兜底），写入上述 params；`Validate()` 检查 target 非空、severity/tags/数值合法性（超时/并发/速率 >0，重试 >=0）。

### 7.2 `scan run`（`options/scan_run.go` + `cmd/agent/scan/run.go`）

新增：`--no-vuln`（默认 false=全量模式启用，需 nuclei 可用）、`--vuln-templates`、`--vuln-severity`（默认 `medium,high,critical`）、`--nuclei-path`、`--auto-tags`（默认 true，用 WebResults.TechStack 推导 tags；显式 tags 时覆盖）。
对应 `ScanRunOptions` 新增字段：`NoVuln bool`、`VulnTemplates string`、`VulnSeverity string`、`NucleiPath string`、`VulnTags string`、`AutoTags bool`（默认 true）。

## 8. 与 `scan run` / dispatcher 集成

现状：`dispatchHighPriority` 在同一 WaitGroup 中并行启动 Web 与 Vuln 占位，Vuln 无真实输入。

改造后顺序（高优先级内串行）：
1. `shouldScanWeb(pCtx)` 时先执行 `runWebScan`（阻塞等待，已有实现）；
2. 若 `strategy == StrategyFull && !opts.NoVuln && d.vulnScanner != nil`：执行 `runVulnScan`：
   - 目标：从 `pCtx.WebResults` 取 `URL`（去重）；若为空则从 Web 类服务的 `ip:port` 构造 `http://`/`https://`（端口 443/8443 用 https）；
   - tags：若 `opts.VulnTags` 非空用显式值；否则 `AutoTags=true` 时从所有 `WebResults.TechStack` 归一化（小写、空格转 `-`、去重）作为 `--tags`；为空则不加 tags；
   - 对每个目标创建 `model.TaskTypeVulnScan` task，调用 `vulnScanner.Run(ctx, task)`；结果 findings 转 `model.VulnResult` 追加到 `pCtx.VulnResults`；
   - 错误：单个目标失败记录 warning 继续；nuclei 缺失由 `Engine.Check` 报错 → dispatcher 告警并跳过 Vuln（不中断整体 run）。
3. 之后 `dispatchLowPriority`（Brute）——保持 “Vuln First, Brute Last”。

构造与依赖：
- `NewServiceDispatcher(strategy, bruteScanner, webScanner, vulnScanner, opts)` 签名增加 vulnScanner（目前仅 `auto_runner.go` 一处调用，无单测引用）；`auto_runner` 使用 `factory.NewVulnScanner()`；
- `AutoRunner.report()` 增加 Vuln 输出段（有 findings 时用 ConsoleReporter 打印 `model.VulnResult` 表格，或直接打印 scanner result）。

## 9. 与 Master 的契约（定稿）

- **任务映射（需同步修改）**：
  - `vuln_scan/vulnScan` → `TaskTypeVulnScan`（Nuclei，VulnScanner）；
  - `poc_scan/pocScan` → **新增** `TaskTypePocScan`（POC 脚本，后续 `PocScanner`），不再复用 `vuln_scan + templates=custom_pocs`。`task_to_core.go` 中旧的 `poc_scan → TaskTypeVulnScan + custom_pocs` 需要修改。
  - `vuln_scan` 的 Master 默认参数 `templates=cves` 在 VulnScanner 中作为逻辑别名处理：映射为 `-tags cve`（实现时验证）；`custom_pocs` 别名不再由 Master 的 poc_scan 产生（如仍收到则映射到 `custom_template_dir` 参数指定的目录）。
- **能力上报（需调整）**：`task_support.go` 必须拆分 `TaskTypeVulnScan → {vulnScan}`、`TaskTypePocScan → {pocScan}`；`TaskSupportFor` 只按 `RunnerManager` 实际注册的 Runner 上报——**只注册 Nuclei 时不得上报 `pocScan`**（否则 Master 会派来无法执行的 POC 任务）。`RunnerManager` 注册 `VulnScanner` 后自动上报 `vulnScan`；`PocScanner` 以后注册时自动带出 `pocScan`。
- 结果上报：Agent 将 `[]*model.TaskResult`（Result 为 `*VulnScanResult`）序列化上报，Master 当前写入 `agent_tasks.output_result`；Master ETL 的 `vuln_finding` mapper（`VulnFindingAttributes.Findings`）字段与 §5 对齐，1b 接线后可入库。
- 遗留（Master 侧，非本模块）：`vuln_scan` 任务此前因无 Runner 会返回 `no runner found`，注册后消除。

## 10. 测试计划

1. `engine`：命令参数构建（模板/severity/tags/rate/concurrency/timeout/retries/target）；JSONL 解析（有效行、空行、非 JSON 噪声、字段缺失、多条 finding）；非零退出码但有有效输出；可执行文件不存在 → 明确错误；context 超时/取消。
2. `result`：去重（template-id+host+matched-at）、排序（severity 高→低）、`TabularData`、JSON 字段（对齐 ETL `VulnFindingAttributes`：id/cve/name/type/severity/description/solution/reference/ip/port/url/target_type/evidence）。
3. `scanner`：参数解析/默认值/非法参数；`Run` 结果组装；nuclei 缺失报错；progress 开关。
4. `options/scan_vuln_test.go`：默认值、Validate、ToTask params。
5. `factory`/`runner`/`adapter`：注册后 `SupportedTaskTypes` 含 `vuln_scan`，`TaskSupportFor` 输出含 `vulnScan`、`pocScan`（同步更新现有测试断言）。
6. `dispatcher`：Web→Vuln 顺序、targets 来自 WebResults/回退、tags 推导、`--no-vuln`、vuln 失败不中断；可用 fake nuclei 脚本或小接口注入。
7. E2E：`fake nuclei` 可执行脚本（Unix `t.TempDir()` 写 `#!/bin/sh` 输出样例行，Windows 跳过）验证 `scan vuln` 全链路；真实 nuclei 若本机可用则跑真实冒烟，否则 skip 并在结果中注明。
8. 验收命令：`go test ./internal/core/scanner/vuln/... ./internal/core/options/... ./internal/core/runner/... ./internal/core/pipeline/... ./internal/service/adapter/...` 与 `-race`；`go vet`；`go build ./...`。

## 11. 实施步骤（与 `开发进度.md` §0.5 对齐）

- [x] 1. 现状梳理 + 设计文档初稿（本文件）。
- [x] 2. 设计评审定稿（确认 §3 方案、§7 参数、§5 字段；补充 POC 独立建模决策）。
- [x] 3. `internal/core/scanner/vuln`（result / engine / scanner）。
- [x] 4. `options/scan_vuln.go`。
- [x] 5. `cmd/agent/scan/vuln.go`。
- [x] 6. `factory` + `RunnerManager` 注册；`TaskTypePocScan`/`task_to_core`/`task_support` 契约拆分。
- [x] 7. `pipeline/dispatcher.go` + `auto_runner.go` + `scan run` 参数（Web → Vuln → Brute）。
- [x] 8. 单测 + fake nuclei E2E。
- [x] 9. 验证 + 重建 `bin/neoAgent` + 真实 Nuclei v3.11.1 冒烟（自定义 YAML + 默认模板）。
- [x] 10. 文档同步（设计文档状态、模块 README、开发进度 Changelog/总纲 5.3）。
- [ ] 11. **（暂缓/搁置）** 后续独立任务：`PocScanner` 脚本引擎（`pocScan`）——本期仅预留 TaskType/映射/能力上报，未实现；用户 2026-12-31 确认以后再继续。

## 12. 已确认决策（2026-12-31）

1. **Nuclei 集成方式**：Phase 1 采用外部二进制封装（运行机需安装 nuclei ≥ v3 + 模板），预留 `Engine` 接口；短期外置，后续可评估内嵌二进制/库嵌入。
2. **POC 能力建模**：`VulnScanner`（Nuclei，`vulnScan`）与 `PocScanner`（POC 脚本，`pocScan`）分开，按实际注册 Runner 上报能力；本期只实现 VulnScanner；**PocScanner 暂缓/搁置（用户 2026-12-31 确认，以后有想法再继续）**，已留口子：`TaskTypePocScan`、`poc_scan → TaskTypePocScan` 映射、`TaskSupportFor` 的 `pocScan` 映射。
3. **Nuclei 自定义 YAML POC**：属于 `VulnScanner` 的 `--templates`（文件/目录，可多个），不单独建引擎。
4. **CLI 参数**：按 §7 草案实现（`--timeout` 默认 10s、`--rate-limit` 150、`--concurrency` 25、`--no-vuln` 默认在全量模式启用）。
5. **结果字段**：按 §5 `VulnFinding` 字段与 JSON 命名（对齐 Master ETL `VulnFindingAttributes`）。
6. **TechStack → tags**：默认 `AutoTags=true`，由 `WebResult.TechStack` 归一化后作为 `--tags`；显式 `--vuln-tags` 覆盖。
7. **`scan run` 顺序**：高优先级内 Web 完成后才跑 Vuln（拿到 URL/TechStack），仍保持 Vuln 先于 Brute。
8. **部署文档**：必须写明 Agent 部署时需另行安装 Nuclei 才能使用漏洞扫描能力。

## 13. 参考

- Master ETL 字段：`neoMaster/internal/service/asset/etl/contracts.go`（`VulnFindingAttributes`）
- Agent 调度：`internal/core/pipeline/dispatcher.go`、`auto_runner.go`、`pipeline.go`
- 现有 Nuclei 骨架：`internal/executor/nuclei/nuclei_executor.go`
- 设计风格参考：`docs/原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md`
- 第三方工具策略：`docs/第三方扫描工具调用.md`（Nuclei：Library Embed / Bin Wrapper；本项目 Phase 1 决策为外部二进制封装，短期外置、长期评估内嵌/库）

## 14. 实现记录（2026-12-31，Phase 1 已完成）

- **核心包** `internal/core/scanner/vuln/`
  - `result/result.go`：`VulnFinding`（字段对齐 Master ETL `VulnFindingAttributes`）、`ScanStats`、`VulnScanResult`（实现 `reporter.TabularData`；去重键 `id|host|matched-at`；严重度降序排序）。
  - `engine/engine.go`：`Engine` 接口 + `BinaryEngine`（参数构建：`-jsonl -silent -no-color -disable-update-check -u/-t/-severity/-tags/-etags/-rl/-c/-timeout/-retries` + extra_args；`exec.CommandContext`+`WaitDelay=1s`+并发消费 stdout；JSONL 逐行解析；string/[]string 兼容字段；非零退出有输出优先返回结果、无输出返回 stderr 摘要、ctx 取消返回 `ctx.Err()`；`Check` 检查 nuclei 二进制）。
  - `vuln_scanner.go`：`VulnScanner`（TaskTypeVulnScan）参数解析（nuclei_path/templates/severity/tags/exclude_tags/rate_limit/concurrency/request_timeout/retries/extra_args/custom_template_dir/progress）、模板别名（`cves`→tag `cve`；`custom_pocs`→`custom_template_dir`，默认 `nuclei-templates/custom`）、panic recover、结果汇总。
- **任务契约拆分**：新增 `model.TaskTypePocScan`；`task_to_core.go` 的 `poc_scan/pocScan` → `TaskTypePocScan`（不再复用 vuln_scan + custom_pocs）；`task_support.go` 拆为 `TaskTypeVulnScan → {vulnScan}`、`TaskTypePocScan → {pocScan}`；只注册 VulnScanner 时仅上报 `vulnScan`。
- **接入**：`factory.NewVulnScanner` + `RunnerManager` 注册；`options/scan_vuln.go` 扩参 + `cmd/agent/scan/vuln.go` 实现（RunnerManager.Execute + ConsoleReporter + `--oj/--oc`）。
- **scan run**：`dispatcher.go` 高优先级顺序改为 Web → Vuln（`vulnTargetsFromContext`：WebResults URL 优先、Web 类服务 URL 回退；`techStackTags` 从 `WebResult.TechStack` 推导 tags，`--vuln-tags` 覆盖）；`auto_runner.go` 注入 VulnScanner 并输出 Vuln 结果；`ScanRunOptions` / `run.go` 新增 `--no-vuln`、`--vuln-templates`、`--vuln-severity`、`--nuclei-path`、`--vuln-tags`、`--auto-tags`。
- **验证**：`go test ./internal/core/scanner/vuln/... ./internal/core/options/... ./internal/core/runner/... ./internal/service/adapter/... ./internal/core/pipeline/...` 与 `-race` 全绿；`go vet` 无告警；`go build ./...` 通过（仅上游 go-m1cpu 的 C 警告）；重建 `bin/neoAgent`；CLI 冒烟：无 nuclei 时 `scan vuln` 明确报错（exit=1），fake nuclei 输出解析为表格/JSON（`scan vuln --nuclei-path <fake>`），`scan run --help` 包含新增参数。
- **真实 Nuclei 冒烟（v3.11.1，2026-12-31）**：A. 本地 HTTP 服务 + 自定义 YAML 模板 `neoscan-smoke-test` 通过 `scan vuln --templates <tpl> --severity high --nuclei-path $(command -v nuclei) -q --oj` 执行成功：表格输出 `TemplateID/Severity/Name/Host/MatchedAt`，JSON findings 含 severity=high、host=127.0.0.1、port、matched-at、evidence 等；exit=0。B. **默认模板**（不传 `--templates`，`--severity info --tags tech`）对本地 HTTP 服务命中 `tech-detect`（Wappalyzer Technology Detection），exit=0，说明自动加载 `~/nuclei-templates` 成功。首次使用需 `nuclei -update-templates`。（沙箱内首次运行需可写 HOME 让 nuclei 写配置/缓存；用户终端正常环境无需。）
- **未做/后续**：`PocScanner` 脚本引擎（`pocScan`，独立后续任务）——本期仅新增 `TaskTypePocScan`/映射/能力拆分，不实现脚本执行；Master ETL 入库（1b）。
