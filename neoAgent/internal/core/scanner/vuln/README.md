# VulnScanner 漏洞扫描模块（Nuclei）

基于 Nuclei 模板的漏洞扫描器，调用**外部 nuclei 可执行文件**执行模板并解析 JSONL 输出，返回结构化漏洞发现（`VulnFinding`）。纯 Go 侧只负责参数映射、进程执行/超时、输出解析、去重排序与结果上报。

- 设计文档：[`docs/原子模块设计/漏洞扫描设计/VulnScanner模块设计文档.md`](../../../../docs/原子模块设计/漏洞扫描设计/VulnScanner模块设计文档.md)
- 原子隔离：只依赖本包下 `engine/result` 子包，不与其他扫描器共享内部实现。

## ⚠️ 部署前置要求（必须阅读）

**使用漏洞扫描能力前，Agent 运行机需另行安装 Nuclei（建议 v3 及以上）并准备模板目录。**

- Nuclei 二进制**不在 neoAgent 二进制内**（Phase 1 采用外部二进制封装；短期外置，后续可评估内嵌/库嵌入）。
- 默认从 `PATH` 查找 `nuclei`；也可用 `--nuclei-path <path>`（CLI）或 task 参数 `nuclei_path`（Master 下发）指定。
- 模板默认使用 nuclei 自身配置的模板目录；可用 `--templates` / task 参数 `templates` 指定模板文件/目录（多个用逗号分隔）。模板更新独立于 neoAgent 升级。
- 未安装/不在 PATH 时：`scan vuln` 返回明确错误（`nuclei binary not found ... install nuclei (>= v3) ...`）；`scan run` 的 Vuln 阶段告警跳过，不中断 Web/Port/Brute 等其他阶段。
- 单元测试使用 fake nuclei 脚本覆盖执行/解析/非零退出/超时等边界；**真实 Nuclei v3.11.1 冒烟已验证通过**：自定义 YAML 模板 + 默认模板均命中（默认模板 `--severity info --tags tech` 命中 `tech-detect`）。首次使用前执行 `nuclei -update-templates` 安装/更新模板。

## 目录结构

```
internal/core/scanner/vuln/
├── vuln_scanner.go       # VulnScanner（Runner）：参数解析、模板别名、Engine 调用、结果汇总
├── engine/engine.go      # Engine 接口 + BinaryEngine（命令构建/执行/JSONL 解析/超时）+ 错误分类
└── result/result.go      # VulnFinding / ScanStats / VulnScanResult（实现 reporter.TabularData）
```

## 行为要点

- **外部依赖 fail-fast**：`Engine.Check` 用 `exec.LookPath` 检查 nuclei；缺失返回明确错误。
- **模板逻辑别名**：`cves` → 追加 `-tags cve`（不传 `-t`）；`custom_pocs` → `custom_template_dir`（默认 `nuclei-templates/custom`）作为 `-t`；其余 token 原样作为 `-t`（文件/目录/URL）。Nuclei 自定义 YAML POC 直接通过 `--templates` 传入即可。
- **执行参数**：`-jsonl -silent -no-color -disable-update-check -u <target> [-t ...] [-severity ...] [-tags ...] [-etags ...] [-rl N] [-c N] [-timeout 秒] [-retries N]` + `extra_args`。
- **超时/取消**：`exec.CommandContext` + `WaitDelay=1s` + 并发消费 stdout；子进程/后代占住管道时也能及时返回上下文错误。
- **JSONL 解析**：`ParseOutput` 逐行解析；空行忽略；非 JSON/解析失败计入 `Stats.SkippedLines`；`string`/`[]string` 兼容（reference/tags/extracted-results）。
- **结果字段**（与 Master ETL `VulnFindingAttributes.Findings` 对齐）：`id`（template-id）、`name`、`type`、`severity`（小写）、`description`、`solution`（remediation）、`reference`（join 字符串）、`cve`/`cve_ids`、`ip`、`port`（matched-at/URL 解析）、`url`、`host`、`matched_at`、`target_type`（http→web；network/ssl→service；dns/file→host）、`extracted_results`、`tags`、`timestamp`、`curl_command`、`evidence`（extracted/request/response 截断摘要，各 2KB、总 4KB）。
- **去重与排序**：去重键 `id|host|matched-at`；排序：严重程度高→低（critical>high>medium>low>info>unknown），再按 template-id/host/matched-at。
- **输出**：`VulnScanResult` 实现 `reporter.TabularData`（`TemplateID | Severity | Name | Host | MatchedAt`）；支持全局 `--oj`（JSON）/`--oc`（CSV）。
- **不负责**：非 YAML 的脚本型 POC（独立 `PocScanner` / `TaskTypePocScan`）——用户 2026-12-31 确认**暂缓/搁置，以后再继续**；已预留 `TaskTypePocScan`、`task_to_core` 映射与 `TaskSupportFor` 的 `pocScan` 映射（只有注册 PocScanner 才会自动上报 `pocScan`）。

## CLI

```bash
# 需先安装 nuclei（>= v3）；默认从 PATH 查找
neoagent scan vuln -t https://example.com
neoagent scan vuln -t https://example.com --templates ./my-nuclei-templates --severity high,critical -q
neoagent scan vuln -t https://example.com --tags wordpress,php --rate-limit 100 --concurrency 10 --timeout 5
neoagent scan vuln -t https://example.com --nuclei-path /usr/local/bin/nuclei --oj out.json --oc out.csv

# 全流程（Web → Vuln → Brute；全量模式 Vuln 默认启用）
neoagent scan run -t example.com                 # 需 nuclei；缺失时 Vuln 阶段告警跳过
neoagent scan run -t example.com --no-vuln       # 关闭漏洞扫描
neoagent scan run -t example.com --vuln-templates ./tpl --vuln-severity high,critical
neoagent scan run -t example.com --nuclei-path /usr/local/bin/nuclei --vuln-tags wordpress --no-auto-tags
```

| Flag | 默认 | 说明 |
|------|------|------|
| `-t, --target` | （必填） | 目标 URL/主机 |
| `--templates` | nuclei 默认模板 | 模板路径/目录（逗号分隔；支持 `cves` / `custom_pocs` 别名） |
| `--severity` | `medium,high,critical` | 漏洞等级过滤 |
| `--tags` | 空 | 模板标签过滤 |
| `--nuclei-path` | `nuclei` | nuclei 可执行文件路径 |
| `--rate-limit` | 150 | 每秒请求数（`-rl`） |
| `--concurrency` | 25 | 模板并发数（`-c`） |
| `--timeout` | 10（秒） | 单请求超时（`-timeout`） |
| `--retries` | 1 | 请求重试次数（`-retries`） |
| `-q, --quiet` | false | 关闭过程输出（task 参数 `progress`） |
| 全局 `--oj/--oc` | - | JSON/CSV 输出 |

`scan run` 额外 flag：`--no-vuln`、`--vuln-templates`、`--vuln-severity`、`--nuclei-path`、`--vuln-tags`、`--auto-tags`（默认 true，由 `WebResult.TechStack` 归一化为 tags；显式 `--vuln-tags` 覆盖）。

## Master 下发 task.Params 契约

| key | 类型 | 说明 |
|-----|------|------|
| `templates` | string（逗号分隔）或 list | 模板路径/目录；支持逻辑别名 `cves`、`custom_pocs` |
| `severity` | string（逗号分隔）或 list | 等级过滤（默认 medium,high,critical） |
| `tags` / `exclude_tags` | string 或 list | 标签过滤（默认无） |
| `nuclei_path` | string | nuclei 可执行文件路径（默认 `nuclei`） |
| `rate_limit` | int | 每秒请求数（默认 150） |
| `concurrency` | int | 模板并发（默认 25） |
| `request_timeout` | int（秒）或 duration 字符串 | 单请求超时（默认 10s） |
| `retries` | int | 请求重试（默认 1） |
| `extra_args` | string 或 list | 追加到 nuclei 命令行的额外参数 |
| `custom_template_dir` | string | `custom_pocs` 别名指向的模板目录 |
| `progress` | bool | 过程输出（server 缺省 false） |

Master 能力映射（1a + 本次拆分）：`TaskTypeVulnScan → vulnScan`；`TaskTypePocScan → pocScan`（仅 PocScanner 注册后才会出现在 TaskSupport）。`poc_scan/pocScan` 任务映射到 `TaskTypePocScan`（不再复用 `vuln_scan`）。

## 测试

```bash
go test ./internal/core/scanner/vuln/... -race -v
go test ./internal/core/options/... ./internal/core/runner/... ./internal/service/adapter/... ./internal/core/pipeline/... -race
```

- `engine`：参数构建、JSONL 解析（噪声/坏行/字符串与数组兼容字段）、缺 nuclei 报错、fake nuclei 成功/非零退出/超时（Unix shell 脚本；Windows 跳过）。
- `result`：去重、严重度排序、TabularData、JSON 字段。
- `scanner`：默认参数/别名/注入 fake Engine/错误传播。
- `pipeline`：`vulnTargetsFromContext`（WebResults URL 优先、服务 URL 回退）、`techStackTags`、`vulnFindingToModel`。
