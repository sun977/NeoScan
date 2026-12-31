# NeoAgent 重构与开发总纲 v1.2

## 1. 重构愿景

打造一个**独立、快速、自包含**的安全扫描 Agent。
它既是分布式集群中的忠实 Worker，也是单机环境下强大的扫描利器。
它遵循 "Native First" 原则，追求极致的性能与部署体验。

---

## 2. 架构蓝图

### 2.1 目录结构重组
```text
neoAgent/
├── cmd/agent/
│   ├── main.go          # Cobra Root Command (入口)
│   ├── server.go        # Server Mode (Cluster Worker)
│   └── scan.go          # CLI Mode (Standalone Scanner)
├── internal/
│   ├── core/            # 核心业务层 (无 HTTP 依赖)
│   │   ├── scanner/     # 扫描引擎 (IpAlive, PortService, Vuln...)
│   │   ├── runner/      # 并发调度器
│   │   └── reporter/    # 结果上报接口
│   ├── service/         # [应用] Server模式业务逻辑 (Worker Logic)
│   │   ├── communication/ # Master 通信
│   │   ├── adapter/       # 协议适配与 DTO
│   │   └── task/          # Worker 主循环
│   └── pkg/             # 通用工具包
```

### 2.2 核心设计原则
1.  **解耦**: Core Service 不感知 HTTP/CLI 上下文。
2.  **并发**: 基于 Channel 信号量的分层并发控制。
3.  **能力**: 
    - **Host Discovery**: 原生 ICMP/ARP/TCP Connect。
    - **Port/Service**: 仿写 Nmap (Gonmap) 逻辑，实现端口发现+服务识别+OS识别。
    - **Fingerprint**: 混合模式 (Built-in Nmap Probes + Dynamic Master Rules)。
4.  **安全**: 基于 Token + CA Hash 的注册机制。

---

## 3. 开发阶段规划 (The Roadmap)

### 阶段一：核心解耦 (Core Decoupling) —— **Foundation**
**目标**: 将业务逻辑从 HTTP Server 中剥离，建立独立的 Core Service。
**状态**: 🟢 **已完成**

- [x] **1.1 目录结构调整**: 创建 `internal/core`，迁移相关代码。
- [x] **1.2 任务模型统一**: 定义通用的 `Task` 和 `TaskResult` 结构体，消除 Web 依赖。
- [x] **1.3 核心接口定义**: 定义 `Scanner`, `Runner`, `Reporter` 接口。
- [x] **1.4 依赖清理**: 确保 `internal/core` 不引用 `gin` 或 `net/http` (作为 Server)。

### 阶段二：CLI 改造 (CLI Transformation) —— **Interaction**
**目标**: 引入 Cobra，实现命令行入口和参数解析。
**状态**: 🟢 **已完成**

- [x] **2.1 引入 Cobra**: 重写 `cmd/agent/main.go`。
- [x] **2.2 实现 Server 命令**: 将原 `main` 逻辑封装进 `server` 子命令（保持默认行为）。
- [x] **2.3 实现 Scan 命令**: 开发 `scan` 子命令，实现 Flags 到 `Task` 的映射。
- [x] **2.4 结果输出**: 实现 `ConsoleReporter`，支持表格和 JSON 输出。
- [x] **2.5 参数优化**: 实现简写参数 (`-r`, `-p`) 和隐式 TCP 扫描逻辑。

### 阶段三：原生能力建设 (Native Capabilities) —— **Power**
**目标**: 逐步替换/实现原生扫描能力，摆脱外部依赖。
**状态**: 🟢 **已完成** (所有原生扫描模块已交付)

- [x] **3.1 并发框架**: 实现 `internal/core/runner` (Semaphore + WaitGroup)。
- [x] **3.2 主机发现**: 实现原生的 ICMP/ARP/TCP Connect (`IpAliveScanner`)。
- [x] **3.3 端口服务扫描**: 移植 Gonmap 逻辑，实现 `PortServiceScanner`。
    - [x] 探针管理 (Probe Management)
    - [x] 扫描引擎 (Scan Engine)
    - [x] 指纹匹配 (Match Engine)
- [x] **3.4 指纹规则管理**: 实现混合规则加载机制 (Embed + Dynamic)。
- [x] **3.5 OS 识别**: 实现基于 TCP/IP 栈 (Nmap) 和 服务 Banner 的 OS 识别。
- [x] **3.6 核心网络库**: 重构 `internal/core/lib/network`，支持 Proxy/Timeout 统一管理。
- [x] **3.7 基础爆破 (Brute Force)**:
    - [x] **Infrastructure**: Cracker 接口定义, 字典管理 (内置+动态), 并发调度器 (Global+Serial)。
    - [x] **Protocols**: 
        - [x] SSH, RDP (Native), SMB, Telnet, FTP, SNMP
        - [x] MySQL, Postgres, MSSQL, Oracle (SID+Auth), Mongo, Redis, ClickHouse, ES
    - [x] **Integration**: 注册到 RunnerManager。
    - [x] **CLI**: 实现 `scan brute` 子命令，支持多端口解析与全量模式 (已国际化)。
    - [x] **Refactor**: 引入 Global Scanner Factory，统一 Brute Scanner 实例化逻辑 (Phase 1)。
- [x] **3.8 高级并发优化**:
    - [x] 引入自适应速率控制 (Adaptive Rate Limiting - AIMD)。
    - [x] 实现 `RttEstimator` 动态调整超时 (RFC 6298)。
    - [x] 全面集成 QoS: `PortServiceScanner`, `IpAliveScanner`, `OSScanner` 均已接入动态超时与流控。

### 阶段四：编排与集成 (Orchestration & Integration) —— **Automation**
**目标**: 实现单机全流程扫描与集群接入。
**状态**: 🟢 **已完成**

- [x] **4.1 全流程编排 (Scan Orchestration)**:
    - [x] 实现 `PipelineRunner` 串联各个 Scanner (v1.0 线性流程)。
    - [x] 实现 `scan run` 命令，支持 `--auto` 和 Pipeline Mode。
    - [x] **重构：并行分发 (Phase 2 Upgrade)**:
        - [x] 实现 `ServiceDispatcher`: 基于端口服务结果进行任务分发 (Web/Vuln/Brute)。
        - [x] 实现 `PipelineRunner` 并行化: 
            - Phase 1 (Sequential): Alive -> Port -> Service
            - Phase 2 (Parallel): Web + Vuln (High Priority) -> Brute (Low Priority)
        - [x] 实现优先级控制: 确保 Vuln 任务完成后再触发 Brute 任务 (针对同一 Target)。
- [x] **4.2 集群接入增强 (Cluster Adapter)**:
    - [x] **Step 1**: 创建 `internal/model/adapter`，固化数据契约 (Payload DTO)。
    - [x] **Step 2**: 完善 `internal/service/adapter`，实现双向协议转换。
    - [x] **Step 3**: 完善 `internal/service/client`，实现主动 HTTP 通信。
    - [x] **Step 4**: 重构 `internal/service/task`，实现 Worker 主循环。
    - [x] **Step 5**: 更新 `cmd/agent/server.go` (实际为 `app.go`) 入口。
    - [x] **Step 6**: 统一 Server 模式扫描器初始化逻辑 (`setup/core.go` -> `RunnerManager` Factory)。
- [x] **4.3 高级能力集成**:
    - [x] 实现 Web 指纹识别。
    - [x] Web Scanner 完善与集成。
    - [x] **稳定性加固**: Linux 平台下的权限修复与 Segfault 防护。

### 阶段五：深度探测与漏洞扫描 (Deep Recon & Vulnerability Scanning) —— **Exploitation**
**目标**: 补齐 Web 深度信息收集、真正的漏洞扫描引擎以及主动暴露面试探能力。
**状态**: 🟢 **Phase 5 主要交付已完成**（5.1/5.1.1/5.2/5.3/5.4 已完成；5.3 为 Nuclei 外部二进制 Phase 1；POC 脚本型 PocScanner 暂缓（已留口子，以后再继续））

- [x] **5.1 Web 扫描深度增强 (Web Crawler & Passive Analyzer)** — 🟢 **已完成，Sprint 0-6 全部收尾**，详细拆分见 [`docs/爬虫/Web爬虫与被动分析器实施文档-v1.0.md`](./爬虫/Web爬虫与被动分析器实施文档-v1.0.md)：
    - [x] **Sprint 0**：依赖引入 (`goquery`) + `crawler` 包骨架 + `WebResult` 新增字段 (`Depth/Forms/Params/Leaks`)。
    - [x] **Sprint 1**：`crawler` 核心 BFS 爬取引擎（并发 worker、去重、深度/页数上限，`-race` 检测通过，无死锁）。
    - [x] **Sprint 2**：攻击面提取 `extract.go`（链接/表单/URL 参数，基于 `goquery`）。
    - [x] **Sprint 3**：被动泄露检测 `leak.go`（AK/SK、JWT、内网 IP 正则规则 + 脱敏）。
    - [x] **Sprint 4**：`web_scanner.go` 收口重构（`fallbackScan` → `fallbackFetch` + `buildWebResult` 统一收口，零功能回归）。
    - [x] **Sprint 5**：三处接入点改造 (`scan_web.go`/`scan_run.go`/`dispatcher.go`/`task_to_core.go`) + 自动决策 (`decideCrawlDepth`/`resolveCrawlDepth`) + 按需浏览器升级 (`escalateIfNeeded`/`renderWithBrowser`) + 端到端联调。
    - [x] **Sprint 6**：多端口并发探测 + 协议自适应双发选优（真实站点测试驱动发现并修复的原生缺陷：`--ports` 范围字符串未真正多端口探测、协议猜错后无纠错机会、go-rod 路径误将协议不匹配的 400 当成扫描成功）。
- [x] **5.1.1 Web 扫描 CDN 边缘节点识别**（Phase 5.1 之后的独立小任务，不与 5.2 混排）：对 CDN 边缘节点做全套 Web 扫描（截图/BFS 深度爬取）纯属浪费资源且产出误报结果，方案见 [`docs/爬虫/Web扫描CDN识别方案.md`](./爬虫/Web扫描CDN识别方案.md)，实施步骤见 [`docs/爬虫/Web扫描CDN识别实施文档.md`](./爬虫/Web扫描CDN识别实施文档.md)。**状态**: 🟢 **已完成（7/7 步）**。
- [x] 步骤 1：新增 `rules/edge/cdn.json` 规则文件（5 厂商 27 条 CIDR，JSON 语法与 CIDR 合法性均已验证）。
- [x] 步骤 2：`internal/pkg/edge/model.go`（`ProviderRanges` 数据结构，`go vet` 通过）。
- [x] 步骤 3：`internal/pkg/edge/detector.go`（`Detector` 检测器，`Load`/`Check`，`go build`+`go vet` 通过）。
- [x] 步骤 4：`internal/pkg/edge/detector_test.go`（7 个用例全部 PASS，覆盖命中/不命中/非法 IP/文件缺失/JSON 非法/重复 Load/未 Load 前调用 7 个场景）。
- [x] 步骤 5：`WebResult` 新增字段。**设计中途调整**：原方案 `IsCDN`/`CDNProvider` 标量字段改为统一的 `EdgeComponents []EdgeComponent` 列表 + `IsEdgeNode()` 便利方法，原因：CDN 与后续 WAF 识别本质同类，标量字段会导致每加一种类型加一对字段且无法表达同时命中多种类型。`go build`/`go vet` 通过，序列化验证符合预期。
- [x] 步骤 6：`web_scanner.go` 接入判断点——`WebScanner` 新增 `edgeDetector` 字段、`ensureInit` 加载 CDN 规则、新增 `checkCDN` 方法、`runOnePort` 命中 CDN 时跳过截图与深度爬取、`buildWebResult` 写入 `EdgeComponents`。`go build`/`go vet`/`go test`（`web` 包 + `crawler` 子包全部现有用例）均无告警无失败。
- [x] 步骤 7：端到端验收——新增 `web_scanner_cdn_e2e_test.go` 4 个集成测试（命中 CDN 跳过截图与深度爬取/不命中行为与上线前一致/规则文件缺失优雅退化/域名解析失败不阻塞），全部 `PASS`；`web` 包全部现有用例同步回归通过，总耗时 11.686s 无明显性能回退。
- [x] **5.2 API 扫描（`ApiScanner` 完整实现）与原子扫描器隔离原则确立**（Phase 5.1 之后的独立任务，2026-08-07 起步骤1-14全部完成，端到端验收通过）：**状态**: 🟢 **已完成（14/14 步）**
    - [x] `model.TaskTypeApiScan`（`"api_scan"`）新增，与 `TaskTypeWebScan` 平级，Factory/RunnerManager/CLI (`scan api`)/`options`/`task_to_core.go` 六件套接入完成。
    - [x] **架构试探与回退**：曾尝试把 `WebScanner` 的 `crawler` 模块下沉为 `internal/core/lib/crawler` 通用模块；验证后判定此路不通，已完整回退，`crawler` 迁回 `internal/core/scanner/web/crawler` 作为 `WebScanner` 私有实现，正式确立"原子扫描器隔离原则"。
    - [x] **功能实现（14 步全部完成）**：`extract.go`（三层置信度正则提取）+ `filter.go`（清洗/黑名单/去重）+ `fetch.go`（`normalizeTarget` + go-rod 单页抓取，含 Windows 系统 Chrome CDP target 兼容性修复）+ `bfs.go`（独立 BFS 队列 `apiCrawler`）+ `api_scanner.go`（`Run()` 完整编排逻辑）。
    - [x] **端到端验收**（步骤 14）：`api_scanner_e2e_test.go` 覆盖 A/B/C/D/E 五个用例（单页高置信度提取/BFS 深度爬取/JS 超限截断/跨域隔离/不可达目标），全量 25 个测试 PASS，`go vet` 无告警，详见 [`docs/API扫描-js提取/API扫描实施文档.md`](./API扫描-js提取/API扫描实施文档.md)。
- [x] **5.3 漏洞扫描原子能力落地 (Vuln Scanner)**（2026-12-31 完成 Phase 1：Nuclei 外部二进制封装）:
    - [x] 封装 Nuclei 执行引擎 (`internal/core/scanner/vuln`：`Engine` 接口 + `BinaryEngine`；需运行机安装 nuclei >= v3 + 模板，`--nuclei-path`/`nuclei_path`；失败 fail-fast；Engine 接口预留内嵌/库嵌入)。
    - [x] 根据 WebScanner 识别出的技术栈动态过滤 Nuclei 模板（`scan run` 使用 `WebResult.TechStack` 归一化为 `-tags`，`--vuln-tags` 覆盖、`--auto-tags` 开关；无 WebResults 回退 Web 类服务 URL）。
    - [x] 真实落地 "Vuln First" 调度策略，打通全流程（dispatcher 高优先级顺序 Web → Vuln → Brute；`scan vuln` CLI 实现；`RunnerManager` 注册并只上报 `vulnScan`）。
    - [x] POC 能力独立建模：新增 `TaskTypePocScan`；`task_to_core.go` 的 `poc_scan/pocScan` → `TaskTypePocScan`；`task_support.go` 拆分为 `vulnScan`/`pocScan` 按实际 Runner 上报。`PocScanner`（脚本型 POC）**暂缓/搁置**（用户 2026-12-31 确认，以后再继续）；已留 `TaskTypePocScan`/映射/能力上报口子，本期未实现。
    - 详见 `docs/原子模块设计/漏洞扫描设计/VulnScanner模块设计文档.md` 与 `internal/core/scanner/vuln/README.md`。
- [x] **5.4 目录与子域名扫描 (Dir & Subdomain Scanner)**（DirScanner 完成，SubdomainScanner 2026-12-31 完成）:
    - [x] 实现 DirScanner，基于高并发 HTTP 请求进行敏感路径/备份文件爆破。**Phase 1~8 全部完成**：真递归扫描（命中目录前缀 × 主字典重放）、通配符检测（两阶段采样 + 指纹自校准）、Worker 池并发（探测请求纳入限流）、参数分级 CLI（`--help` P0 常用 / `--help-all` 全部 40 个）、Master 下发链路（`dirScan` → `TaskTypeDirScan`，与 CLI 共用执行核心）、完整模块 README。详见 [`docs/原子模块设计/目录扫描设计/DirScanner开发实施文档.md`](./原子模块设计/目录扫描设计/DirScanner开发实施文档.md) 与 `internal/core/scanner/dir/README.md`。
    - [x] 实现 SubdomainScanner，基于并发 DNS 解析进行子域名枚举。**Phase 1 已完成（2026-12-31）**：内置 1527 条字典（去重/规范化/线程安全）、泛解析检测（默认过滤 + `--keep-wildcard`）、DNS 错误分类与重试（5s / 1 次）、IPv4/IPv6 拆分结果（方案 B）、`--dns-server` 多 server 失败切换、连续超时熔断、CLI `scan subdomain` + RunnerManager 注册（自动上报 `subDomainScan`）。详见 [`docs/原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md`](./原子模块设计/子域名扫描设计/subDomainScanner模块设计文档.md) 与 `internal/core/scanner/subdomain/README.md`。
    - [x] 完善对应 CLI 命令的底层调用联调（`scan dir` / `scan subdomain` 均走 RunnerManager.Execute + Reporter 输出）。
- [ ] **5.5 代理服务探测扫描 (proxy_scan)**（占位骨架，2026-12-31）：独立 `TaskTypeProxyScan`（与 `proxy` 区分），已建 `internal/core/scanner/proxy_scan` 占位 Scanner、factory、options、CLI `scan proxy_scan`、task_to_core/task_support 映射；**已注册 RunnerManager 并上报 `proxyScan` 能力**（2027-01-01 更正：不接入 `scan run` 不等于不注册/不上报；`Run` 仍返回明确未实现错误）；**M2/M4 暂缓（2027-01-01 约定）：等 Master 端接口规范统一、echo 服务、结果/ETL/资产表联调，当前保留占位，Master 在 M2 完成前暂不派发 `proxyScan` 任务**。按用户确认，它是**独立的“疑似代理地址确认/验证”功能**：输入为上游已筛出的候选地址列表（只做确认环节），不接入 `scan run`/pipeline，不做端口发现/资产发现；确认/验证/匿名性逻辑待方案评审（设计见 `docs/原子模块设计/代理扫描设计/ProxyScan模块设计文档.md` v1.4）；**Master 接口规范尚未定稿，后续统一重新制定**，相关接口仅作示意。

---

## 4. 质量控制 (Quality Control)

- **Unit Test**: 核心扫描逻辑覆盖率 > 80%。
- **Benchmark**: 端口扫描速度不低于 `fscan` 水平。
- **Lint**: 通过 `golangci-lint` 检查。
- **No Global State**: 严禁在 Core 中使用全局变量（Logger 除外）。
