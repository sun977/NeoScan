# SubdomainScanner 子域名扫描模块

基于字典的 DNS 子域名枚举：对每个候选 `prefix.<domain>` 发起 A/AAAA + CNAME 查询，
输出成功解析的子域名及 IPv4/IPv6/CNAME。纯 DNS 查询（不发 HTTP 请求）。

- 设计文档：[`docs/原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md`](../../../../docs/原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md)
- 原子隔离：只依赖本包下 `dict/engine/result` 子包，不与其他扫描器共享内部实现。

## 目录结构

```
internal/core/scanner/subdomain/
├── subdomain_scanner.go       # 主扫描器（Runner 实现）：参数解析、泛解析检测、Worker 池、汇总
├── dict/
│   ├── dictionary.go          # 线程安全前缀队列（去重/规范化/500k 上限）
│   ├── wordlists.go           # go:embed 内置字典 + -w 外部字典 + rules/subdomain/custom
│   └── wordlists/default.txt  # 内置前缀词表（1527 条）
├── engine/
│   └── resolver.go            # DNSQuerier 接口 + Resolver（超时/重试/错误分类/IPv4+IPv6 拆分/CNAME）
└── result/
    └── result.go              # SubdomainEntry / ScanStats / SubdomainResult（实现 reporter.TabularData）
```

## 行为要点

- **IP 字段**：`IPv4 []string`、`IPv6 []string` 分别去重、排序（方案 B，不保留 `IP`/`IPs`）。
- **泛解析检测**：启动前用 3 个随机不存在前缀探测泛解析特征（IP 集合 / CNAME 目标）；
  命中泛解析的候选**默认过滤**并计入 `WildcardReqs`/`FilteredReqs`；`--keep-wildcard` 保留并标记 `wildcard: true`。
  探测失败时自动降级为不启用过滤。
- **DNS 错误分类**：NXDOMAIN 不重试、计入 `NotFoundReqs`；超时与其他失败计入 `TimeoutReqs`/`FailedReqs`，
  默认重试 1 次（`--retries`），单候选每次尝试超时 5s（`--timeout`）。
- **CNAME**：`LookupCNAME` 无记录时返回查询域名本身，规范化后不同才写入。
- **连续超时熔断**：默认连续 20 次超时取消扫描、保留已产出结果；task 参数 `circuit_breaker` 可调，0 禁用。
- **并发**：`--threads` Worker 数（默认 10）+ `AdaptiveLimiter`（初始 10/最小 2/最大 2000）。
- **错误处理**：`-w/--wordlists` 指定的文件不存在/不可读时直接返回错误（含路径，exit=1）；`--no-builtin` 且无有效字典（0 条）时返回“dictionary is empty”错误提示，不再输出误导性的“未发现扫描结果”；字典初始化在泛解析探测之前，失败快速返回。
- **输出**：结果按子域名排序；`SubdomainResult` 实现 `reporter.TabularData`，
  CLI 表格显示 `Subdomain | IP | CNAME | Wildcard`（IP 列 IPv4 在前、IPv6 在后合并）；
  支持全局 `--oj`（JSON）与 `--oc`（CSV）。
- **进度**：task 参数 `progress=true` 时向 stderr 输出开始/命中/汇总进度（CLI 默认开，`-q` 关；server 缺省关）。

## CLI

```bash
neoagent scan subdomain -d example.com
neoagent scan subdomain -d example.com -w words.txt --no-builtin -q
neoagent scan subdomain -d example.com --dns-server 1.1.1.1,8.8.8.8 --timeout 5 --retries 1
neoagent scan subdomain -d example.com --keep-wildcard --oj result.json --oc result.csv
```

| Flag | 默认 | 说明 |
|------|------|------|
| `-d, --domain` | （必填） | 目标主域名（支持 URL 输入，自动规范化） |
| `-w, --wordlists` | 无 | 追加自定义字典文件（逗号分隔多个） |
| `--no-builtin` | false | 跳过内置字典，仅使用外部字典 |
| `--threads` | 10 | 并发 Worker 数 |
| `--timeout` | 5（秒） | 单次 DNS 查询超时 |
| `--retries` | 1 | 临时性 DNS 错误重试次数（NXDOMAIN 不重试） |
| `--keep-wildcard` | false | 保留泛解析命中并标记（默认过滤） |
| `--dns-server` | （空=系统 DNS） | 自定义 DNS 服务器（逗号分隔，按顺序失败切换） |
| `-q, --quiet` | false | 关闭过程输出（对应 `progress`） |

## Master 下发 task.Params 契约

| key | 类型 | 说明 |
|-----|------|------|
| `wordlists` | string（逗号分隔）或 list | 追加字典文件 |
| `skip_builtin` | bool | 跳过内置字典 |
| `threads` | int | Worker 数 |
| `timeout` | int（秒）或 duration 字符串 | 单次 DNS 查询超时 |
| `retries` | int | 临时错误重试次数 |
| `keep_wildcard` | bool | 保留泛解析命中 |
| `dns_server` / `dns_servers` | string（逗号分隔）或 list | 自定义 DNS 服务器 |
| `progress` | bool | 过程输出（server 缺省 false） |
| `circuit_breaker` | int | 连续超时熔断阈值（默认 20，0 禁用） |

Master 能力映射、`TaskSupport` 自动上报见 `internal/service/adapter/`（`TaskTypeSubdomain → subDomainScan`）。
Master ETL 的 `subdomain_discovery` 入库尚未接通（Master 侧 1b 范围），当前结果仅存于 `agent_tasks.output_result`。

## 测试

```bash
go test ./internal/core/scanner/subdomain/... -race -v
go test ./internal/core/options/... ./internal/core/runner/... ./internal/service/adapter/... -race
```
