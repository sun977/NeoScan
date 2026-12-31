# SubdomainScanner 模块设计文档

> 修订（v1.2，2026-12-31）：**设计定稿**。已拍板：泛解析命中默认过滤 + 独立统计、`--keep-wildcard` 可保留并标记；字典参数对齐 DirScanner（`-w/--wordlists` 追加 + `--no-builtin`）；单次 DNS 查询超时默认 5s、临时错误默认重试 1 次；**一期支持自定义 DNS server（`--dns-server`，默认系统 DNS，支持多 server 失败切换）**；**结果模型采用方案 B：拆分 `IPv4`/`IPv6` 字段**；Resolver 接口化、错误分类、并发安全与输出契约同步更新。**当前状态：Phase 1 已实现（2026-12-31），实现与文档同步，见 §12。**

## 1. 概述

### 1.1 定位
SubdomainScanner 是基于字典的 DNS 子域名枚举模块。给定一个主域名（如 `example.com`），使用词表穷举可能的子域名前缀，对每个候选 `prefix.example.com` 发起 DNS A/AAAA/CNAME 查询，返回所有成功解析的子域名及其 IP 和 CNAME 记录。

### 1.2 核心特点
- **纯 DNS 查询**：不发起 HTTP 请求，速度快、噪音低。
- **字典驱动**：内置词表 + 用户自定义词表。
- **原子扫描器隔离**：不依赖也不被其他扫描器的内部包引用。
- **泛解析检测（默认过滤）**：扫描前用随机不存在前缀探测 `*.domain` 的解析特征；命中泛解析特征的候选默认过滤并计入 `WildcardReqs`，通过 `--keep-wildcard` 可保留并标记 `Wildcard: true`。取舍见 §2.4。

### 1.3 与 DirScanner 的关系
两者架构高度相似，可以看作"同源异流"：

| 维度 | DirScanner | SubdomainScanner |
|------|-----------|-----------------|
| 输入 | URL + 路径字典 | 域名 + 子域名前缀字典 |
| 探测 | HTTP GET | DNS A/AAAA/CNAME |
| 命中条件 | 状态码过滤 + 通配符检测 | DNS 成功解析（有 A/AAAA/CNAME）+ 泛解析检测 |
| 输出 | 路径、状态码、大小、标题 | IP、IP 列表、CNAME |
| QoS | AdaptiveLimiter | AdaptiveLimiter |

**结论**：实现流程与 DirScanner 完全一致（初始化 → Worker 池 → Channel 汇总），不需要为 SubdomainScanner 发明新的架构模式。

---

## 2. 技术选型

### 2.1 DNS 查询方式
**方案**：Go 标准库 `net.Resolver`，扫描器内部通过小接口 `DNSQuerier` 依赖它，便于单元测试注入 mock：

```go
type DNSQuerier interface {
    LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
    LookupCNAME(ctx context.Context, host string) (string, error)
}
```

`*net.Resolver` 天然实现该接口，默认实现使用 `net.DefaultResolver`。

理由：
- 子域名扫描是纯 DNS 查询场景，不需要自定义 DNS 协议、不需要 Zone Transfer。
- `net.Resolver` 内部已经处理了递归查询、CNAME 链、A/AAAA 解析。
- 零额外依赖（不用引入 `miekg/dns`）。
- 性能足够：单次 DNS 查询 RTT 通常在几 ms 到几十 ms，并发控制由 `AdaptiveLimiter` 完成。

**超时与重试（已拍板）**：
- 单次 DNS 查询超时默认 **5s**，通过 `--timeout`（秒）可调；每个候选使用独立的 `context.WithTimeout`（A/AAAA 与 CNAME 查询共享该候选的时间预算），任务级超时仍由 `task.Timeout`（默认 1h）兜底。
- 仅对临时性错误（超时、`SERVFAIL`、临时 DNS 错误）重试，默认重试 **1 次**（最多 2 次尝试），`--retries` 可调；`NXDOMAIN` 不重试。
- 错误必须分类统计：`NXDOMAIN/NotFound` 不计入失败，`Timeout`、`Other` 分别计数；连续超时可参考 DirScanner 的熔断机制提前终止并保留部分结果。
- **自定义 DNS server（已拍板：一期支持）**：`--dns-server` 指定一个或多个 DNS 服务器（逗号分隔，默认空 = 使用系统 DNS）；实现通过 `net.Resolver{PreferGo: true, Dial: ...}` 直接向指定服务器查询（`Dial` 必须尊重 `network` 参数以支持 UDP→TCP 回退），多 server 按顺序失败切换。也支持通过 Master task 参数 `dns_server` 传入。

### 2.2 字典管理
**方案（已拍板：对齐 DirScanner 的命令习惯与风格）**：

- 内置字典：`internal/core/scanner/subdomain/dict/wordlists/default.txt`，通过 `go:embed` 编译进 `dict` 包（零配置启动）。
- 用户字典：`-w/--wordlists` 指定，**追加**到内置字典（与 DirScanner 一致；支持逗号分隔多个路径）。
- 跳过内置字典：`--no-builtin`，仅使用 `-w` 指定的外部字典。
- 运行时自定义规则目录：`rules/subdomain/custom/*.txt`（CWD 多路径 fallback + `NEOSCAN_RULES_DIR` 环境变量，与 DirScanner 的 `rules/dir/custom` 机制一致）。
- 字典条目处理：去空白、转小写、忽略空行与 `#` 注释行、去重；条目上限 500,000（与 DirScanner 一致）。
- 错误处理（2026-12-31 修复）：`-w/--wordlists` 显式指定的文件无法读取时，`dict.New` 返回明确错误（含路径），不再仅告警继续；字典最终 0 条时扫描器返回明确错误（提示使用 `-w/--wordlists` 或启用内置字典），不再误报“未发现扫描结果”；字典初始化在泛解析探测之前，失败快速返回。

### 2.3 并发模型
**方案**：Worker 池 + Dictionary 队列（与 DirScanner 完全一致）。

```
Dictionary.Next() → Worker 池 → hits channel → Result 汇总
```

### 2.4 泛解析检测（已拍板：默认过滤 + 可保留）

**问题**：目标域名配置了 `*.example.com` 时，字典中每个前缀都会解析成同一个（组）IP，结果全是误报。

**方案**：
- 扫描开始前随机生成 3 个不存在的前缀（如 `x7k2q.example.com`）做探测，记录泛解析特征（解析出的 IP 集合 / CNAME 目标）。
- 候选解析结果与泛解析特征一致时判定为泛解析命中（`Wildcard: true`）。
- **默认过滤**泛解析命中，只保留真实子域名；单独计入 `WildcardReqs`，结果不展示但统计里可见。
- `--keep-wildcard` 开启时保留并标记，便于用户观察目标是否配置了泛解析。

**取舍**：
- 默认过滤：结果准确，避免泛解析下"整本字典全命中"的假阳性——代价是少数"真实但正好解析到同一泛解析 IP 集合"的子域名会被误过滤。
- 保留并标记：可观察泛解析覆盖范围，但噪声大、需要用户自行判断——因此作为显式可选参数，而非默认行为。
- 泛解析探测必须在 worker 启动前完成（成本约 3 次 DNS 查询），结果只读共享；若探测失败（网络不可用/DNS 异常）应降级为"不启用泛解析过滤"并记录原因。
- 泛解析检测逻辑需带 `-race` 测试（DirScanner 曾在高并发通配符检测中出现 data race 与误判）。

---

## 3. 目录结构

```
internal/core/scanner/subdomain/
├── subdomain_scanner.go   # 主扫描器，实现 runner.Runner 接口
├── dict/
│   ├── wordlists/
│   │   └── default.txt    # 内置子域名前缀字典（go:embed）
│   ├── dictionary.go      # 字典管理器（主队列 + 自定义加载）
│   └── wordlists.go       # 内置字典加载（LoadBuiltinWordlist）
├── engine/
│   ├── resolver.go        # DNS 查询引擎（封装 net.Resolver.LookupIP）
│   └── filter.go          # 结果过滤（可选：去重、IP 清洗）
└── result/
    └── result.go          # 输出数据结构（SubdomainResult / SubdomainEntry）
```

---

## 4. 数据结构设计

### 4.1 SubdomainEntry（单条命中记录）

```go
// result/result.go
type SubdomainEntry struct {
    Subdomain string   `json:"subdomain"`          // 完整子域名（如 api.example.com）
    IPv4      []string `json:"ipv4,omitempty"`     // IPv4 地址列表（去重、排序）
    IPv6      []string `json:"ipv6,omitempty"`     // IPv6 地址列表（去重、排序）
    CNAME     string   `json:"cname,omitempty"`    // CNAME 记录（如有）
    RTT       int64    `json:"rtt,omitempty"`      // 查询往返时间（纳秒）
    Wildcard  bool     `json:"wildcard,omitempty"` // 是否命中泛解析特征（默认被过滤，仅 --keep-wildcard 时出现）
}
```

**设计说明（已拍板：方案 B，拆分 IPv4/IPv6）**：
- `IPv4` / `IPv6` 分别存放 A 记录与 AAAA 记录解析结果，各自去重、排序（字典序），`omitempty` 保证无值时不序列化。
- 不再保留 `IP`/`IPs` 字段（模块尚未实现，无历史 JSON 兼容负担）：避免“首选 IP”的隐含语义和 v4/v6 混杂；CLI/表格展示时在 `Rows()` 中把 IPv4 排在 IPv6 前面合并显示（仅展示层，不写回 JSON）。
- `CNAME` 可选，有值时记录 CNAME 链终点的域名。**注意**：Go 的 `LookupCNAME` 在没有 CNAME 记录时返回查询域名本身（可能带尾点），必须规范化（去尾点、忽略大小写）后与查询域名比较，不同才写入，否则字段永不为空。
- `RTT` 用 `int64` 纳秒存储，JSON 序列化时转为整数（纳秒级精度），记录单个候选 DNS 查询总耗时。

### 4.2 ScanStats（扫描统计）

```go
type ScanStats struct {
    TotalRequests  int `json:"total_requests"`   // 候选子域名数
    SuccessfulReqs int `json:"successful_reqs"`  // 成功解析的候选数（过滤前）
    NotFoundReqs   int `json:"not_found_reqs"`   // NXDOMAIN 数（正常不存在，不计入失败）
    TimeoutReqs    int `json:"timeout_reqs"`     // 超时数
    FailedReqs     int `json:"failed_reqs"`      // 非 NXDOMAIN 的查询失败数（超时/SERVFAIL/其他）
    WildcardReqs   int `json:"wildcard_reqs"`    // 命中泛解析特征的候选数
    FilteredReqs   int `json:"filtered_reqs"`    // 被泛解析过滤的数量（默认策略下等于 WildcardReqs）
    Found          int `json:"found"`            // 最终命中的子域名数（过滤后，等于 Entries 长度）
}
```

### 4.3 SubdomainResult（完整结果）

```go
type SubdomainResult struct {
    Domain    string             `json:"domain"`
    StartTime time.Time          `json:"start_time"`
    EndTime   time.Time          `json:"end_time,omitempty"`
    DictSize  int                `json:"dict_size"`
    Found     int                `json:"found"`
    Entries   []*SubdomainEntry  `json:"entries"`
    Stats     ScanStats          `json:"stats"`
}
```

**与 DirResult 对齐**：`Domain` 对应 `Target`，`Entries` 对应 `Hits`，语义一致。

### 4.4 结果字段：IPv4/IPv6 拆分（已拍板方案 B）

- **决策**：采用 **方案 B**——`SubdomainEntry` 使用 `IPv4 []string`、`IPv6 []string`，不保留 `IP`/`IPs`。
- **理由**：模块尚未实现，无 JSON 兼容负担；语义清晰、无“首选 IP”隐含规则；IPv6-only 场景天然支持；便于后续 Master ETL 按 IP 家族映射资产。
- **影响**：CLI 表格在 `Rows()` 中把 IPv4 在前、IPv6 在后合并为一列显示；JSON 消费方需读取 `ipv4`/`ipv6` 两个字段；测试需覆盖仅 A、仅 AAAA、双栈、去重/排序四类场景。

---

## 5. 核心组件设计

### 5.1 SubdomainScanner（主扫描器）

```go
// subdomain_scanner.go
type SubdomainScanner struct {
    limiter *qos.AdaptiveLimiter
}

func NewSubdomainScanner() *SubdomainScanner {
    return &SubdomainScanner{
        limiter: qos.NewAdaptiveLimiter(100, 10, 2000),
    }
}

func (s *SubdomainScanner) Name() model.TaskType {
    return model.TaskTypeSubdomain
}

func (s *SubdomainScanner) Run(ctx context.Context, task *model.Task) (results []*model.TaskResult, err error) {
    startTime := time.Now()
    // 必须在 defer 闭包内调用 recover 并给命名返回值赋值；裸写 defer recover() 无效。
    defer func() {
        if r := recover(); r != nil {
            err = fmt.Errorf("SubdomainScanner panic recovered: %v", r)
        }
    }()

    // 1. 解析参数 + 规范化域名（去 scheme/端口/路径、转小写、去尾点并校验）
    opts := parseSubdomainOptions(task.Params)
    domain, err := normalizeDomain(task.Target)
    if err != nil {
        return nil, err
    }

    // 2. 初始化 DNS 解析器（接口化，便于测试 mock）
    resolver := engine.NewResolver(engine.ResolverConfig{
        Timeout: opts.Timeout,
        Retries: opts.Retries,
    })

    // 3. 泛解析检测（随机不存在前缀探测），结果只读共享
    wildcard := detectWildcard(ctx, resolver, domain)

    // 4. 初始化字典（内部加锁、去重、规范化）
    dictionary, err := dict.New(opts.DictOptions())
    if err != nil {
        return nil, err
    }

    // 5. 启动 Worker 池
    hits := make(chan *result.SubdomainEntry, 256)
    var wg sync.WaitGroup
    for i := 0; i < opts.Threads; i++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            s.worker(ctx, resolver, dictionary, domain, hits)
        }()
    }
    go func() { wg.Wait(); close(hits) }()

    // 6. 汇总结果（单 goroutine 串行消费，无需额外锁）
    scanResult := result.NewSubdomainResult(domain, dictionary.Total())
    for entry := range hits {
        if wildcard.Matches(entry) && !opts.KeepWildcard {
            scanResult.MarkWildcardFiltered() // 计入 WildcardReqs / FilteredReqs
            continue
        }
        scanResult.Add(entry) // 内部按 Subdomain 去重并计数
    }
    scanResult.Finish()
    sort.Slice(scanResult.Entries, func(i, j int) bool {
        return scanResult.Entries[i].Subdomain < scanResult.Entries[j].Subdomain
    })

    return []*model.TaskResult{{
        TaskID:      task.ID,
        Status:      model.TaskStatusSuccess,
        Result:      scanResult,
        ExecutedAt:  startTime,
        CompletedAt: time.Now(),
    }}, nil
}
```

**Worker 函数**（关键点：限流 `Release` 用 defer 防止泄漏、每个候选独立超时、错误重试在 `Resolver.Query` 内完成、ctx 取消时退出）：

```go
func (s *SubdomainScanner) worker(ctx context.Context, resolver *engine.Resolver, dictionary *dict.Dictionary, domain string, hits chan<- *result.SubdomainEntry) {
    for {
        select {
        case <-ctx.Done():
            return
        default:
        }

        prefix, ok := dictionary.Next() // 内部加锁，多 worker 并发安全
        if !ok {
            return
        }

        if err := s.limiter.Acquire(ctx); err != nil {
            return
        }

        // 每个候选独立超时；Resolver.Query 内部完成错误分类与临时错误重试。
        entry, err := func() (*result.SubdomainEntry, error) {
            defer s.limiter.Release() // 防 panic / 提前返回导致限流令牌泄漏
            return resolver.Query(ctx, prefix+"."+domain)
        }()

        if err != nil {
            // NXDOMAIN 正常跳过；超时/其他错误由原子统计累加器记录（参考 DirScanner 的 statsAccumulator）
            continue
        }

        select {
        case hits <- entry:
        case <-ctx.Done():
            return
        }
    }
}
```

**汇总与统计**：
- 超时/失败/NotFound/Wildcard 计数由 worker 侧用 `sync/atomic` 累加（参考 DirScanner 的 `statsAccumulator`），所有 worker 退出后统一写入 `ScanStats`；`Found` 以最终 `Entries` 长度为准。
- 结果按 `Subdomain` 排序后再返回，保证输出与测试的确定性；`Add()` 内部按子域名去重。

### 5.2 DNS Resolver（引擎层）

```go
// engine/resolver.go
type DNSQuerier interface {
    LookupIP(ctx context.Context, network, host string) ([]net.IP, error)
    LookupCNAME(ctx context.Context, host string) (string, error)
}

type Resolver struct {
    timeout  time.Duration
    retries  int
    resolver DNSQuerier // 默认 net.DefaultResolver；测试可注入 mock
}

func (r *Resolver) Query(ctx context.Context, domain string) (*SubdomainEntry, error) {
    start := time.Now()

    // 1. 每个候选独立超时预算（A/AAAA 与 CNAME 共享该预算）
    qctx, cancel := context.WithTimeout(ctx, r.timeout)
    defer cancel()

    // 2. A + AAAA 查询（只对临时错误重试，NXDOMAIN 直接返回）
    ips, err := r.lookupIPWithRetry(qctx, domain)
    if err != nil {
        return nil, err
    }

    // 3. CNAME 查询（非必需；无 CNAME 时 LookupCNAME 返回查询域名本身）
    cname, _ := r.resolver.LookupCNAME(qctx, domain)
    if normalizeName(cname) == normalizeName(domain) {
        cname = ""
    }

    v4, v6 := splitIPs(ips) // 分别去重、排序：IPv4 列表与 IPv6 列表

    return &SubdomainEntry{
        Subdomain: domain,
        IPv4:      v4,
        IPv6:      v6,
        CNAME:     strings.TrimSuffix(cname, "."),
        RTT:       int64(time.Since(start)),
    }, nil
}
```

**设计说明**：
- 使用 `net.Resolver` 而不是包级 `net.LookupIP`；扫描器只依赖 `DNSQuerier` 接口，单元测试注入 mock（原设计写“方便注入 mock”但字段是具体的 `*net.Resolver`，无法注入，已修正）。
- A/AAAA 查询使用 `LookupIP(ctx, "ip", domain)`（自动处理 A + AAAA）。
- CNAME 查询使用 `LookupCNAME`（err 被忽略，因为 CNAME 不是必有的）；**无 CNAME 时返回查询域名本身，需规范化后比较，不同才写入 `CNAME`**。
- **IP 字段（已拍板方案 B）**：`LookupIP` 返回 A/AAAA 的顺序不保证，`splitIPs` 按 `net.IP.To4() != nil` 拆分为 IPv4/IPv6 两个列表，各自去重并排序（见 §4.4）。
- **错误分类**：`*net.DNSError` 的 `IsNotFound`（NXDOMAIN）→ 未找到（不重试）；`IsTimeout` / `context.DeadlineExceeded` → 超时（可重试）；其他临时错误 → 可重试。重试次数 `--retries`（默认 1 次，最多 2 次尝试）。
- **只有 CNAME 无 A/AAAA 的域名**：当前 `LookupIP` 失败即视为未命中，默认不保留"悬空 CNAME"（如需保留需单独设计）。
- 超时通过每个候选的 `context.WithTimeout` 控制（默认 5s），任务级超时由 `task.Timeout` 兜底。

### 5.3 Dictionary（字典管理）

与 DirScanner 的 `dict/dictionary.go` 高度一致（线程安全、去重、内置 + 外部 + 运行时自定义）：

```go
// dict/dictionary.go
type Dictionary struct {
    mu    sync.Mutex // Next() 会被多 worker 并发调用，必须加锁（DirScanner 同样做法）
    main  []string   // 去重、规范化后的前缀
    cur   int
    total int
    seen  map[string]struct{}
}

func (d *Dictionary) Next() (string, bool) {
    d.mu.Lock()
    defer d.mu.Unlock()
    if d.cur >= len(d.main) {
        return "", false
    }
    entry := d.main[d.cur]
    d.cur++
    return entry, true
}
```

**说明**：
- 前缀规范化：trim、转小写、忽略空行与 `#` 注释、去重；加载顺序：内置 → `-w/--wordlists` → 运行时 `rules/subdomain/custom/*.txt`；`--no-builtin` 跳过内置。
- Dictionary 只保存前缀队列，不持有域名（域名由 scanner/worker 持有，职责更清晰）。
- 递归扩展队列（DirScanner 的 `extra`）一期不实现（Phase 2）。

---

## 6. CLI 命令设计

CLI 命令已在 `cmd/agent/scan/subdomain.go` 和 `options/scan_subdomain.go` 中搭建骨架，只需补全 `RunE` 中的实现。**输出必须复用现有 Reporter 约定（参考 `cmd/agent/scan/dir.go`）**：`SubdomainResult` 需实现 `reporter.TabularData`（`Headers()/Rows()`），CLI 完成后调用 `reporter.NewConsoleReporter().PrintResults`，并通过 `saveJsonResult` / `reporter.SaveCsvResult` 输出全局 `--oj/--oc` 指定的文件（先设置 `opts.Output = globalOutputOptions`）。原设计里的 `outputResult(...)` 函数并不存在，不要照写。

```go
RunE: func(cmd *cobra.Command, args []string) error {
    if err := opts.Validate(); err != nil {
        return err
    }
    opts.Output = globalOutputOptions

    // 1. 创建 Runner 管理器（SubdomainScanner 已注册），统一走 Execute
    manager := runner.NewRunnerManager()
    task := opts.ToTask()

    // 2. 执行扫描（整体超时由 task.Timeout 控制）
    ctx, cancel := context.WithTimeout(cmd.Context(), task.Timeout)
    defer cancel()
    results, err := manager.Execute(ctx, task)
    if err != nil {
        return err
    }

    // 3. 输出：控制台表格 + 可选 JSON/CSV
    reporter.NewConsoleReporter().PrintResults(results)
    if globalOutputOptions.OutputJson != "" {
        saveJsonResult(globalOutputOptions.OutputJson, results)
    }
    if globalOutputOptions.OutputCsv != "" {
        if err := reporter.SaveCsvResult(globalOutputOptions.OutputCsv, results); err != nil {
            fmt.Printf("[-] Failed to save csv: %v\n", err)
        }
    }
    return nil
}
```

### 6.1 参数设计

基于现有的 `SubdomainScanOptions`，**字典/输出/静态参数与 DirScanner 保持相同习惯**：

| 参数 | Flag | 默认值 | 说明 |
|------|------|--------|------|
| 目标域名 | `-d, --domain` | （必填） | 目标主域名（支持 URL 输入，自动规范化） |
| 字典路径 | `-w, --wordlists` | 无 | 追加自定义字典文件（与 DirScanner 对齐；支持逗号分隔多个） |
| 跳过内置字典 | `--no-builtin` | false | 仅使用 `-w` 指定的外部字典 |
| 并发线程 | `--threads` | 10 | 并发 Worker 数 |
| 单次 DNS 超时 | `--timeout` | 5（秒） | 单次 DNS 查询超时（int 秒，与 DirScanner 的 `--timeout` 风格一致） |
| 重试次数 | `--retries` | 1 | 临时性 DNS 错误的重试次数（NXDOMAIN 不重试） |
| 保留泛解析 | `--keep-wildcard` | false | 默认过滤泛解析命中；开启则保留并标记 `Wildcard` |
| 自定义 DNS 服务器 | `--dns-server` | （空=系统 DNS） | 指定一个或多个 DNS 服务器（逗号分隔），按顺序失败切换；也支持 task 参数 `dns_server` |
| 静默模式 | `-q, --quiet` | false | 关闭实时进度/过程输出（对应 `progress` task 参数；CLI 默认开、server 缺省关） |
| 输出 | `--oc / --oj`（全局） | - | 沿用根命令的 CSV/JSON 输出参数 |

**并发与限流**：`--threads` 是 worker 数；实现采用 `AdaptiveLimiter` 初始 10/下限 2/上限 2000，与默认 threads=10 对齐（避免 threads=10 时 limiter 形同虚设）。`--threads` 调大时 limiter 通过 AIMD（成功后逐步放量、超时后 0.7 倍缩减）调节实际并发；详见模块 README。

**可后续扩展的参数**（不必在一期实现）：
- `--resolve`：是否解析 PTR 反向域名
- `--recursive`：递归扫描（对解析出的子域名继续扫描，`www.api.example.com`）

---

## 7. 与 RunnerManager 集成

在 `internal/core/runner/manager.go` 中注册：

```go
// 在 NewRunnerManager() 中
m.Register(factory.NewSubdomainScanner())
```

**不需要 Adapter 包装**，因为 `SubdomainScanner` 直接实现 `Runner` 接口（与 `DirScanner`/`WebScanner`/`ApiScanner` 一致）。

---

## 8. 与 Pipeline/Dispatcher 集成

当前 `ServiceDispatcher` 中已有以下调度逻辑：

```
Phase 1 (Sequential): Alive → Port → Service → OS
Phase 2 (Parallel):   Web → Vuln → Brute
```

子域名扫描的定位：

**选项 A**：在 `scan run` 全流程中不自动触发子域名扫描（仅 CLI 手动调用 `scan subdomain`）。
- 优点：简单，不增加 Pipeline 复杂度。
- 缺点：自动化程度低。

**选项 B**：在 Phase 1 开头加入子域名扫描（Alive 之后、Port 扫描之前）。
- 优点：先枚举子域名，再对每个子域名做后续扫描，覆盖更完整。
- 缺点：需要改造 PipelineContext 数据结构（新增 `[]*SubdomainEntry`），改动面较大。

**建议**：**先实现选项 A**，确保模块本身完整可用。后续当需要自动化集成时再升级到选项 B。子域名扫描的独立价值已经足够（很多场景下它就是唯一需要的扫描）。

---

## 9. 内置字典设计

### 9.1 文件位置
`internal/core/scanner/subdomain/dict/wordlists/default.txt`

### 9.2 字典内容
全量子域名前缀词表（1000+ 条），参考业界通用词表（Sublist3r、Subfinder、oneforall 等），覆盖常见服务、云/基础设施、开发/协作、测试环境、移动端、IoT、数据库等场景。

示例（部分）：
```
# 常见服务
www
mail
ftp
api
dev
stg
test
prod
admin
login

# 云/基础设施
cdn
static
assets
images
media
vpc
vpn
ns1
ns2

# 开发/协作
git
github
gitlab
jenkins
ci
cd
docs
wiki
jira
confluence

# 测试/预发布
qa
staging
sandbox
beta
alpha
preprod
pre
stg1
stg2

# 邮件/安全
smtp
pop
imap
exchange
owa
autodiscover
security
safe

# 监控/运维
monitor
nagios
zabbix
grafana
prometheus
kibana
elk

# ... 更多场景化前缀
```

**设计原则**：
- 数量：1000+ 条，覆盖面广，类似业界主流工具的词表规模。
- 分类组织：按场景分组（带 `#` 注释），方便用户理解和维护。
- 与 DirScanner 的内置字典文件风格一致（纯文本、支持 `#` 注释、空行跳过）。

---

## 10. 质量控制

### 10.1 单元测试

| 测试对象 | 测试内容 | 用例数 |
|----------|---------|--------|
| `dict/dictionary_test.go` | 内置字典加载、`-w` 追加、`--no-builtin`、去重/规范化/注释过滤、`Next()` 遍历、并发 `-race` | 8+ |
| `engine/resolver_test.go` | mock `DNSQuerier`：NXDOMAIN 不重试、超时/临时错误重试、无 CNAME 时字段为空、CNAME 规范化比较、A/AAAA 拆分 IPv4/IPv6、去重/排序、候选级超时；`--dns-server` 配置解析/多 server 失败切换 | 9+ |
| `result/result_test.go` | `NewSubdomainResult`、`Add()` 去重、`MarkWildcardFiltered`、序列化、`TabularData` 接口 | 5+ |
| `subdomain_scanner_test.go` | 泛解析命中默认过滤 / `--keep-wildcard` 保留并标记、探测失败降级、取消/超时、排序、mock resolver 端到端 | 6+ |
| `options/scan_subdomain_test.go` | 默认值/校验/`ToTask()` params 全字段 | 3 |

> Phase 1 以 mock `DNSQuerier` 的自动化单测为主，未新增依赖真实 DNS 的自动化 e2e（避免网络依赖导致不稳定）。真实 DNS 的 CLI 冒烟已手工执行（`scan subdomain -d example.com --no-builtin -w <小字典> -q --oj <file>`：解析出 `www.example.com` 的 IPv4/IPv6、`mail` 等未命中计入 NotFound）；`--dns-server` 的多 server `Dial` 失败切换由 engine 单测覆盖。

### 10.2 验收标准
- `go build ./...` 通过
- `go vet ./internal/core/scanner/subdomain/...` 无告警
- `go test ./internal/core/scanner/subdomain/... -race -v` 全部通过
- `go test ./internal/service/adapter/... ./internal/core/runner/...`（1a 契约测试）回归通过
- CLI `go run ./cmd/agent scan subdomain -d example.com` 可执行且输出正确（表格 + `--oj/--oc`）
- 泛解析目标上默认结果不出现"整本字典全命中"；`--keep-wildcard` 下可见 `Wildcard: true` 条目

### 10.3 性能目标
- 1000 条字典 + 10 线程：扫描一个域名 < 30 秒（局域网/本地 DNS）
- 1000 条字典 + 10 线程：扫描一个域名 < 120 秒（公网 DNS，有网络延迟）
- 单候选超时默认 5s、临时错误重试 1 次；连续超时应有熔断/提前终止机制（避免 DNS 不可用时全量 5s×N 条）
- 默认 10 线程时不应出现明显线程饥饿（`AdaptiveLimiter` 的 AIMD 算法自动调整）；性能测试在固定 mock 或本地 DNS 上测量以保证确定性

---

## 11. 与现有代码的关联

| 文件 | 改动 | 说明 |
|------|------|------|
| `options/scan_subdomain.go` | 扩展 | 补 `Timeout`（默认 5s）、`Retries`（默认 1）、`KeepWildcard`、`NoBuiltin`、`Wordlists`、`DNSServers`、`Quiet`；`ToTask()` 写入对应 `Params`（`wordlists`/`skip_builtin`/`timeout`/`retries`/`keep_wildcard`/`dns_server`/`progress` 等，风格与 DirScanner 一致） |
| `cmd/agent/scan/subdomain.go` | 重写 | 实现 `RunE`（走 RunnerManager.Execute），复用 `globalOutputOptions` + Reporter 输出 |
| `runner/manager.go` | 新增一行 | `m.Register(factory.NewSubdomainScanner())`；注册后 `SupportedTaskTypes()` 自动包含 `subdomain`，`TaskSupportFor` 自动上报 `subDomainScan` |
| `factory/` | 新增 | `NewSubdomainScanner()` 工厂函数 |
| `internal/service/adapter/task_to_core.go` | 无需改动 | `subDomainScan`/`subdomainScan`/`subdomain_scan` → `subdomain` 已由 1a 完成 |
| `internal/service/adapter/task_support.go` | 无需改动 | `TaskTypeSubdomain → subDomainScan` 已由 1a 预留 |
| 新增 `internal/core/scanner/subdomain/` | 新包 | 核心实现（含 dict/engine/result 子包与测试） |

**零破坏性**：所有改动都是新增文件或微调现有 stub，不影响任何其他扫描器。

## 11.1 与 Master 的数据契约（2026-12-31 更新，1a 完成后）

- **能力上报**：1a 已实现 `adapter.TaskSupportFor`（`internal/service/adapter/task_support.go`），`TaskTypeSubdomain → subDomainScan`。`SubdomainScanner` 注册进 RunnerManager 后，注册请求会自动带上 `subDomainScan`，无需改注册代码。
- **任务下发**：`task_to_core.go` 已支持 `subDomainScan`（Master 枚举名，D 大写）及大小写/下划线别名 → `model.TaskTypeSubdomain`，并写入 `params["mode"] = "brute"`。原 §12 Phase 3 的"完善 task_to_core.go 映射"已过时，已移除。
- **结果上报**：Agent 上报格式为 `[]*model.TaskResult`，其中 `Result` 为 `*SubdomainResult`（JSON 序列化）；Master 当前将其存入 `agent_tasks.output_result`。
- **Master 入库（不在本模块范围）**：Master ETL 的 `MapToAssetBundles` 已有 `subdomain_discovery` 分支，但 `mapSubdomainDiscovery` 目前显式跳过（"pending specialized table design"），且无子域名资产表；属于 Master 侧 ETL 接线（1b）工作。将来接入时约定 `result_type = "subdomain_discovery"`，JSON 字段与 §4 保持一致（`subdomain`、`ipv4`、`ipv6`、`cname`、`wildcard`）。

---

## 12. 后续演进路线

### Phase 1（本期，已完成 2026-12-31）
- [x] 基础字典枚举（A/AAAA/CNAME），含字典去重/规范化与线程安全
- [x] 泛解析检测：默认过滤 + 独立统计 + `--keep-wildcard` 保留并标记
- [x] DNS 错误分类（NXDOMAIN/超时/其他）、单候选超时（默认 5s）与临时错误重试（默认 1 次）
- [x] 结果模型：`IPv4`/`IPv6` 拆分（方案 B）+ 实现 `reporter.TabularData` + 确定性排序/去重
- [x] 自定义 DNS 服务器：`--dns-server`（默认系统 DNS，支持多 server 失败切换）
- [x] CLI 命令实现（对齐 DirScanner 字典/输出参数习惯）
- [x] RunnerManager / Factory 注册（TaskSupport 自动上报 `subDomainScan`）
- [x] 单元测试 + `-race` 通过（含真实 DNS CLI 冒烟手工验证；无网络自动化 e2e 未新增）

### Phase 2（可选）
- [ ] 递归扫描：对解析出的子域名继续枚举（`sub.www.example.com`）
- [ ] PTR 反向解析：补充主机名信息
- [ ] 保留"只有 CNAME 无 A/AAAA"的悬空 CNAME 条目（需单独设计）

### Phase 3（可选）
- [ ] CT（Certificate Transparency）日志源：接入 Crtsh 等公开 API
- [ ] 增量扫描：记录上次结果，仅展示新增子域名
- [ ] ~~Master 集群下发：完善 `task_to_core.go` 映射~~（2026-12-31 已完成：1a 已补齐映射与能力上报，见 §11.1）
