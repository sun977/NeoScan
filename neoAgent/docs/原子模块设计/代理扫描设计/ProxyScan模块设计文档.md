# ProxyScan（proxy_scan，目标代理服务探测扫描）模块设计文档

> 状态：**草稿，待评审/讨论**（2026-12-31）
> 对应开发进度清单：`neoAgent/docs/开发进度.md` §0.6
> 当前代码状态：仅完成**独立能力骨架**（TaskType / 映射 / 占位 Scanner / options / CLI），发现/验证逻辑待本方案讨论确认后实现。

## 1. 背景与边界

### 1.1 两个「proxy」不是同一件事

| 能力 | 含义 | 代码位置 |
|---|---|---|
| `neoAgent proxy` / `TaskTypeProxy` (`proxy`) | **Agent 自身启动** SOCKS5/HTTP 代理或端口转发服务（作为跳板/代理入口） | `cmd/agent/proxy/root.go`、`options/proxy.go`、`internal/core/model/task.go` |
| **`proxy_scan`** / `TaskTypeProxyScan` | **对目标主机做代理服务探测/验证扫描**（发现目标是否运行开放/违规代理） | `internal/core/scanner/proxy_scan/`（占位）、`options/scan_proxy_scan.go`、`cmd/agent/scan/proxy_scan.go` |

二者共用 “proxy” 名称纯属历史，能力完全独立：前者是「提供代理」，后者是「发现代理」。

### 1.2 Master 契约

- Master `scan_types`：`proxyScan`（代理服务探测扫描），seed 描述：“识别出有代理服务后进行代理扫描”，默认参数 `{"timeout": 180, "proxy_types": ["http", "https", "socks4", "socks5"]}`。
- Agent 设计文档 `docs/neoAgent功能设计说明v1.0.md` §3.1.7 `proxy_scan`：代理发现（常见代理端口）、代理验证（可用性/匿名性）、代理类型识别（HTTP/HTTPS/SOCKS4/SOCKS5）、匿名性测试。
- Master ETL：`mapProxyDetection` 已存在但当前显式跳过（`pending specialized table design`，无代理资产表），属 Master 侧 1b 范围。
- Master ETL 字段预期 `ProxyDetectionAttributes`（`neoMaster/internal/service/asset/etl/contracts.go`）：
  `proxies: [{ip, port, type, open, auth_required, banner, latency}]`。

### 1.3 当前骨架（已完成，2026-12-31）

- `model.TaskTypeProxyScan = "proxy_scan"`；
- `task_to_core.go`：`proxyScan`/`proxy_scan` → `TaskTypeProxyScan`；
- `task_support.go`：`TaskTypeProxyScan → proxyScan`（按实际注册 Runner 上报）；
- `internal/core/scanner/proxy_scan`：`ProxyScanScanner` 实现 Runner 接口，**Run 返回明确的占位错误**；
- `factory.NewProxyScanScanner`；
- `options/scan_proxy_scan.go`（target/ports/threads/timeout/proxy_types/test_url/quiet）+ `cmd/agent/scan/proxy_scan.go`（`scan proxy_scan`）；
- **未注册 RunnerManager → 不会向 Master 上报 `proxyScan`**（避免派来无法执行的任务）；CLI 执行返回 `proxy_scan is not implemented yet`（不假装成功）。

## 2. 目标（Phase 1 建议范围）

对一个目标（IP/主机/URL host）的候选端口做代理服务发现与可用性验证，输出结构化代理列表：

1. 候选端口探测并识别代理类型：HTTP(S) 代理、SOCKS4、SOCKS5；
2. 通过可配置的测试 URL 验证代理**真实可用**（而非仅端口开放/普通 HTTP 服务误报）；
3. 识别是否需要认证（`auth_required`）、抓取简单 banner、记录延迟；
4. 可选匿名性判定（透明/匿名/高匿，取决于 §5 讨论结果）；
5. 结果字段对齐 Master ETL `ProxyDetectionAttributes`，并可扩展 `anonymous`/`egress_ip`/`verified` 等字段；
6. 实现后可注册 RunnerManager（`proxyScan` 自动上报）、接入 Master `proxyScan` 任务与 `scan run`（可选）。

## 3. 建议的实现方式（待讨论）

### 3.1 目标与候选端口

- 输入 `target`：建议 Phase 1 支持单 IP / 主机名 / URL（取 host）；CIDR 可后续支持（或由 `scan run` 展开）。
- 候选端口：默认 `proxy_ports = 8080,3128,1080,8888`（对齐设计文档），可配置。
- 后续可与端口扫描联动：若 pipeline 中已有开放端口，则将开放端口作为候选（避免重复扫全量常见端口）；CLI 独立运行时使用 `proxy_ports`。
- 并发：Worker 池，`threads` 默认 50；每个「目标 × 端口」独立超时（`timeout` 默认 10s）；上下文取消即退出。

### 3.2 探测：协议识别（按 `proxy_types` 依次/并行尝试）

对每个候选端口建立 TCP 连接（受超时约束），按类型探测：

- **HTTP 代理**：
  - 发送 `CONNECT <test_host>:<test_port> HTTP/1.1` + `Host: <test_host>:<test_port>`（`test_url` 的主机/端口）；
  - 返回 `2xx` → 具备 CONNECT 能力（通常是 HTTP 代理）；`407` → 代理存在但 `auth_required=true`；
  - 需注意：某些普通 Web 服务可能响应绝对 URI 的 `GET`，因此**不单靠 HTTP 200 判断**；建议用 CONNECT 能力 + §3.3 的真实转发验证双重确认。
- **SOCKS4 / SOCKS4a**：
  - 握手 `VN=4, CD=1(connect), DSTIP/DSTPORT, USERID`；回复 `CD=0x5A`（granted）→ 成功；`0x5B`（rejected）等 → 拒绝；可选 SOCKS4a（域名目标，`DSTIP=0.0.0.1`）。
- **SOCKS5**：
  - 方法协商：`0x05, nmethods, methods`（建议同时提供 `0x00` 无认证与 `0x02` 用户名密码）；
  - 回复 `0x00` → 无需认证；`0x02` → 需认证（`auth_required=true`，不主动爆破）；`0xFF` → 无可用方法；
  - `CONNECT` 请求到 `test_host:test_port`（域名/ATYP=0x03 或 IPv4/ATYP=0x01），回复 `0x00` 成功。
- **HTTPS 代理（需讨论语义）**：
  - 方案 A：视为 HTTP 代理访问 HTTPS 目标（即 CONNECT 443 成功）——与 HTTP 代理探测重叠，仅结果 `type` 可标 `http/https`；
  - 方案 B：指代理端口本身使用 TLS（`https://proxy:port`），需对代理端口先做 TLS 握手再发 CONNECT；
  - 建议先明确含义再实现，Phase 1 可只覆盖方案 A（HTTP CONNECT 即覆盖 HTTPS 目标）。
- **banner**：记录握手响应头/首行/欢迎语（截断，如 512B），用于结果展示与排障。
- **latency**：从 TCP 连接到成功握手（或验证完成）的毫秒耗时。

### 3.3 验证与匿名性（建议）

**可用性验证**（避免误报）：
- 直连 `test_url`（默认 `http://httpbin.org/ip`）获取本机出口 IP（或期望响应）；
- 分别通过已识别代理（HTTP 代理用绝对 URI 请求 / SOCKS 通过隧道）访问 `test_url`；
- 检查响应（如 `/ip` 返回的 `origin` / 自定义 JSON/文本契约）：能得到有效响应且非直连错误，才标记 `open=true`、`verified=true`；否则仅标记 `open=false`/不收录。

**匿名性判定**（Phase 1 可选，需确认）：
- 直连 vs 经代理访问测试端点对比：`origin` 是否等于本机 IP；请求头是否存在 `Via`、`X-Forwarded-For`、`Client-IP`、`X-Real-IP` 等；
- 建议分类：`transparent`（暴露客户端真实 IP）/ `anonymous`（隐藏但暴露代理头）/ `elite`（不暴露代理痕迹）；
- 需要测试端点回显请求头/客户端 IP，建议 test_url 支持可配置（或用两个端点：`/ip`、`/headers`），或由用户提供自建端点；这会影响字段与测试方式（见 §5）。

**安全与噪声控制**：
- 只访问 `test_url`，不把目标目标站点当测试目标；
- 不对认证代理做凭据爆破（仅标记 `auth_required`）；
- 候选端口来自显式参数/端口扫描结果；遵守扫描范围/授权策略（Master 侧 PolicyEnforcer 约束目标）；
- 默认不解析/不执行任意用户输入，仅按参数发起探测。

### 3.4 结果模型（建议）

```go
// 建议放在 internal/core/scanner/proxy_scan/result/
type ProxyFinding struct {
    IP           string `json:"ip"`
    Port         int    `json:"port"`
    Type         string `json:"type"`          // http / https / socks4 / socks5
    Open         bool   `json:"open"`          // 是否开放代理
    AuthRequired bool   `json:"auth_required"` // 是否需要认证
    Banner       string `json:"banner,omitempty"`
    Latency      int    `json:"latency"`       // ms
    // 扩展字段（待确认是否需要，需与 Master ETL 契约对齐）
    Verified     bool   `json:"verified,omitempty"`
    Anonymity    string `json:"anonymity,omitempty"` // transparent/anonymous/elite
    EgressIP     string `json:"egress_ip,omitempty"`
}

type ProxyScanResult struct {
    Target    string         `json:"target"`
    Proxies   []*ProxyFinding `json:"proxies"` // 字段名对齐 Master ProxyDetectionAttributes.Proxies
    StartTime time.Time      `json:"start_time"`
    EndTime   time.Time      `json:"end_time,omitempty"`
    Stats     ScanStats      `json:"stats"`
}
```

- 实现 `reporter.TabularData`：Headers 建议 `IP, Port, Type, Open, AuthRequired, Latency, Anonymity`（根据确认结果调整）；
- 去重键：`ip|port|type`；排序：`open` 优先，再按 type/port；
- 结果 JSON 顶层字段 `proxies` 对齐 `ProxyDetectionAttributes{Proxies []{ip,port,type,open,auth_required,banner,latency}}`；匿名性/EgressIP 等扩展字段是否进 Master ETL 需后续 1b 修改契约和表结构。

### 3.5 测试计划（不依赖公网）

- 本地 `httptest`/自写 mock 代理：HTTP 代理（支持 CONNECT/绝对 URI，返回 407 的认证代理）、SOCKS4/SOCKS5 mock server、普通 HTTP 服务（不应误报）、关闭端口/超时；
- 测试端点 mock：回显客户端 IP / 请求头，用于验证可用性与匿名性分类；
- 超时/取消、并发、去重/排序、TabularData、结果 JSON 字段；
- E2E（本地）：`scan proxy_scan -t 127.0.0.1 --ports <mock>` 能发现 mock 代理；
- 真实网络测试仅手工/可选，不放入默认单测。

## 4. 集成计划（逻辑实现之后）

1. 实现 `result`/`engine`/`scanner` 后，在 `factory` 保留 `NewProxyScanScanner`，在 `RunnerManager` 注册 → `TaskSupportFor` 自动上报 `proxyScan`；
2. CLI `scan proxy_scan` 从当前占位错误切换为 `RunnerManager.Execute` + 正常输出/`--oj`/`--oc`；
3. 可选接入 `scan run`：在端口/服务扫描后对开放的 HTTP/代理候选端口执行（是否默认开启需讨论）；
4. Master 侧 1b：`proxy_detection` mapper 与代理资产表（当前 `mapProxyDetection` 为 TODO）。

## 5. 待讨论的问题（请确认）

1. **HTTPS 代理语义**：`https` 指「HTTP 代理访问 HTTPS 目标（CONNECT）」还是「代理端口本身 TLS」？两种检测不同。
2. **匿名性判定范围**：一期是否需要？如果需要，`test_url` 契约如何定（用 httpbin `/ip`+`/headers`，还是自建测试端点/用户可配）？匿名性字段是否需要进入 Master ETL（当前 `ProxyDetectionAttributes` 没有 `anonymity`/`egress_ip`）？
3. **认证代理**：只探测/标记 `auth_required`，还是要尝试默认凭据？（建议不爆破，仅识别）
4. **检测策略**：同意「HTTP CONNECT 握手识别 + 经代理访问 test_url 验证」作为判定核心吗？（只用端口开放/HTML 200 判断误报会很高）
5. **候选端口来源**：仅 `proxy_ports` 固定常见端口，还是也支持「来自端口扫描结果」/pipeline 联动？
6. **SOCKS4a/域名目标、IPv6、重试次数**是否需要 Phase 1 支持？
7. 是否需要 `scan run` 自动接入（默认执行 proxy_scan）？还是只通过独立任务/Master 下发？

## 6. 结论

- 目前已完成**独立的 proxy_scan 能力骨架**（与 `proxy` 代理服务命令完全区分），运行返回明确的未实现错误、不上报能力；
- 后续按本方案讨论确认后实现发现/验证/匿名性逻辑，再注册 RunnerManager 并对接 Master `proxyScan` / ETL。
