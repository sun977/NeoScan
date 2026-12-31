# ProxyScan（proxy_scan）疑似代理地址确认/验证设计文档

> 版本：**v1.4**（2027-01-01，设计稿·待评审）
> 定位修订（v1.1，用户确认）：`proxy_scan` 是**独立的「疑似代理地址确认/验证」功能**，输入是上游已处理好的疑似代理候选地址列表，只做确认环节；**不接入 `scan run`/整体扫描流程，不做端口发现或资产发现，不自动触发**。
> 注册/上报更正（v1.3，用户纠正 2027-01-01）：**不接入 `scan run` 只指执行编排，不等于不注册/不上报**；`ProxyScanScanner` 已注册到 `RunnerManager`，`SupportedTaskTypes()` 自动包含 `proxy_scan`，`TaskSupportFor` 自动向 Master 上报 `proxyScan`。当前 `Run` 仍为占位（明确返回未实现错误），确认/验证逻辑实现后替换即可。
> **进度约定（v1.4，2027-01-01 用户确认）：M2 的开发和验收需要 Master 端配合（Master 接口规范统一、echo 服务、结果/ETL/资产表联调）。当前 M2 暂缓，保留占位，不启动实现；M4 同步暂缓。** 现状：能力已注册并上报 `proxyScan`；`Run` 返回明确未实现错误；**Master 在 M2 完成前暂不派发 `proxyScan` 任务**；不接入 `scan run`/pipeline。恢复条件见 §9。
> **Master 接口声明（v1.2，用户确认）**：Master 侧的 API 规范尚未定稿，后续将**统一重新制定**。本文涉及 Master 的所有接口内容——端点路径、HTTP 方法、请求/响应字段名、配置项名称、任务下发/字段映射、echo URL 推导方式等——均为**讨论示意，不是最终契约**，后续可能整体调整；实施/联调前以统一规划后的 Master 接口规范为准。Agent 侧应将 echo 地址做成可配置、响应解析做成可扩展适配器，避免把 Master 接口写死。§4.1 只保留能力要求，具体草案移至**附录 A（仅示意）**。
> 参考实现：`sun977/ProxyVerifyAPI`（同作者旧版：Flask 回显 API + MySQL 疑似代理表 + 验证 + 邮件日报）
> 当前代码状态：仅完成**独立能力骨架**（`TaskTypeProxyScan` / `task_to_core` / `task_support` 映射、`internal/core/scanner/proxy_scan` 占位 Scanner、`factory.NewProxyScanScanner`、`options/scan_proxy_scan.go`、`cmd/agent/scan/proxy_scan.go`），已注册 RunnerManager 并上报 `proxyScan`。**M2 暂缓（等 Master 端配合），保留占位**；确认/验证逻辑尚未实现。当前骨架仍为 `--target + --ports` 形态，M2 恢复后按本设计改为候选输入。
> 对应开发进度清单：`neoAgent/docs/开发进度.md` §0.6（骨架）、§0.7（注册/上报）、§0.8（M2 暂缓约定与恢复条件）。

## 1. 背景与目标

### 1.1 与现有 `proxy` 的边界（互不混用）

| 能力 | 含义 | 代码/任务类型 |
|---|---|---|
| `neoAgent proxy` | Agent **自身启动** SOCKS5/HTTP 代理或端口转发服务（作为跳板/代理入口） | `TaskTypeProxy = "proxy"`（`cmd/agent/proxy`、`options/proxy.go`） |
| `proxy_scan` | **对上游已筛出的疑似代理地址列表做确认/验证**（独立功能，不接入 `scan run`） | `TaskTypeProxyScan = "proxy_scan"`（本设计） |

Master 扫描类型 `proxyScan`（代理服务探测扫描）对应后者；二者仅名称相近，能力完全独立。

> 注：上述为当前 Master 代码现状，仅作背景参考；Master 侧接口规范（任务字段、参数、ETL 等）后续统一重新制定，具体以届时规范为准。

### 1.2 目标

1. **输入是已预处理、已筛出的“疑似代理地址”候选列表**（`ip:port`，可带协议提示/来源）；`proxy_scan` 只做确认/验证，不做资产发现、不做端口发现、不遍历网段，独立于 `scan run`/其它整体扫描流程；
2. 对每个候选识别 HTTP/HTTPS（CONNECT）/SOCKS4/SOCKS4a/SOCKS5 等代理并确认可用性；
3. **不是**“端口开放就算代理”，必须通过**同一回显（echo）服务的出口 IP 对比**确认代理真实改变了出口地址；
4. 支持在线/离线两种 echo 来源：
   - 联网：使用公网 HTTPS echo（TLS 证书校验保证响应可信，或自建公网 echo）；
   - 不联网/内网：使用 **Master 上自建的 Go echo 服务**（本设计新增，替代旧版写死的 Flask 内网服务）；
5. 识别 `auth_required`（HTTP 407 / SOCKS5 认证协商等），不爆破凭据；
6. 结果字段当前参考 Master ETL `ProxyDetectionAttributes`（`ip/port/type/open/auth_required/banner/latency`），并可扩展 `verified/egress_ip/...`；Master 侧契约/ETL 后续可能统一调整，最终以定稿契约为准；
7. 复用 NeoScan 既有约定：原子扫描器隔离、`factory` + `RunnerManager` 注册、`reporter.TabularData`、CLI + `--oj/--oc`、Master `task_to_core` 映射；
8. 解决旧 `ProxyVerifyAPI` 的主要问题（见 §3）。

## 2. 核心原理（保持不变）

### 2.1 一句话原理

> **让候选代理去访问一个“会返回访问者 IP”的 echo 服务；如果它看到的 IP 与 Agent 直连该 echo 看到的出口 IP 不同，并且响应来自可信/可校验的 echo，则候选是可用代理；否则不是。**

```
Agent ──直连 echo──▶ echo 服务，得到 baseline egress IP（直连出口 IP）
Agent ──经候选代理──▶ 同一个 echo 服务，得到 proxy egress IP（经代理出口 IP）
     proxy egress IP ≠ baseline egress IP（且响应校验通过） → 是代理
     否则（相同 / 不可达 / 响应无效 / 不是代理协议）     → 不是代理
```

### 2.2 关键判定点

1. **比较对象是“直连 echo 服务看到的出口 IP”，不是网卡上的本机 IP**（NAT/多出口场景；否则内网对比公网代理会全部误判为不同）。
2. **直连和经代理必须访问同一个 echo URL**（同一 echo 实例、同一路径、同一响应契约），否则比较无意义。
3. **“IP 不同”不能只看端口开放或 HTTP 200**：必须能通过候选代理完成 echo 请求，并且响应可验证（见 §4）。
4. **IP 集合比较**：直连/经代理各允许 1~2 次采样；以规范化后的 IP 集合比较（至少一个经代理 IP 不在直连基线集合中 → 代理；若两者完全一致 → 不是代理）。
5. **已知天然边界**（文档明确说明，不视为 bug）：
   - 候选代理与 Agent 处于同一 NAT/同一出口（含本机透明代理）时，出口 IP 相同 → 漏报；
   - 候选是“透明代理”但服务器仍可见客户端真实 IP 时，echo 返回的仍是客户端 IP → 可能漏报；
   - IPv4/IPv6 出口不同（直连走 v6、代理走 v4）时 IP 不同是正常现象，按“出口地址改变”判定为代理；
   - 目标代理异常/超时/回显不可达 → 不判定为代理（记错误/超时统计）。
6. **功能定位**：候选地址由上游/调用方预先筛选（如资产表中的疑似代理、端口/服务扫描命中的 socks/proxy 记录、人工清单），`proxy_scan` 不负责产出候选，也不被 `scan run`/pipeline 自动调用。

## 3. 相对旧版 ProxyVerifyAPI 的增强项

| 维度 | 旧版 ProxyVerifyAPI | NeoScan 版（本设计） |
|---|---|---|
| echo 地址 | 写死 `10.95.58.94:8000` + 公网 `whois.pconline.com.cn` | 可配置 `echo_url(s)`；默认从 Master 配置推导 Master echo；可用公网 HTTPS echo |
| echo 可信性 | 只看 HTTP 200 / 关键字 `ERR_ACCESS_DENIED` | 响应内容校验：**HTTPS 证书校验**或 **HTTP echo 的 nonce 回显（+可选 HMAC）**；校验 IP 字段 |
| 判定逻辑 | 连接成功即判 proxy=True，未比较返回 IP 与直连 IP | **直连/经代理出口 IP 集合比较** + 协议握手 + echo 响应校验 |
| 协议 | http(http/https 共用)、socks4、socks5 | 同左并明确 `https=CONNECT` 语义；SOCKS4a/5 域名支持；认证探测 |
| 并发 | 每个候选串行，无并发/限流 | Worker 池（`threads`），单次超时/整体超时/取消，无重试风暴 |
| 配置/写死 | IP、端口、超时、邮件收件人全写死 | CLI / task.Params / Agent 配置文件；超时、端口、类型、echo 全部可配 |
| 结果 | 直接写 MySQL `proxy_ip`，字段偏内部 | 结构化 `ProxyScanResult`，字段对齐 Master ETL，可 `--oj/--oc` 输出 |
| 安全 | SQL 字符串拼接、明文凭据、`before_request` 逻辑 bug、IPv6 截断 | 不引入凭据/明文；IPv6 安全；参数校验；echo 端限流；见 §7 |
| 测试 | 无 | 本地 mock echo/HTTP/SOCKS 代理完整单测与 E2E（不依赖公网） |

## 4. Echo 服务设计（Master 自建 + 公网适配）

### 4.1 Master 自建 echo：能力要求（接口待统一规划）

> **Master 接口规范尚未定稿，后续统一重新制定。** 本小节只描述 echo 服务必须具备的**能力**，不锁定端点路径、HTTP 方法、参数名、响应字段名、配置键或下发方式；此前讨论的接口草案已移至**附录 A**（仅示意、非契约），最终以统一规范为准。

- **无需 Agent 鉴权**：经候选代理访问时无法携带 Agent Token，因此 echo 入口必须允许匿名访问；只返回请求来源 IP 等非敏感信息；
- **回显真实来源 IP**：取 TCP 对端真实 IP（支持 IPv4/IPv6，如 `net.SplitHostPort`）；部署在反代/LB 后时需正确透传/信任真实客户端 IP，否则返回反代 IP 会使比较失真；
- **可校验性**：支持调用方传入随机 nonce 并在响应中回显（或后续统一规范中的等价防伪机制）；Agent 校验 nonce/响应格式，防止普通服务被误判为代理；
- **禁用缓存**：响应不可被 CDN/代理缓存，避免返回旧 IP；
- **完整性**：HTTPS 场景由证书校验保证；HTTP 内网场景至少校验 nonce，可选 HMAC 等增强（是否采用、具体字段名待统一规范）；
- **限流与无状态**：按来源 IP 限流；不读写业务数据库，不记录敏感信息；日志不记录目标列表；
- **部署可达性**：离线/内网需同时被 Agent 直连和候选代理访问（同一网段/路由可达）；若候选是互联网代理、访问不到内网 Master，则需公网 HTTPS echo 作为 fallback，或提供公网可达的 Master echo。

**部署要点**
- 离线/内网：Master 的 echo 必须同时能被 **Agent 直连** 和 **候选代理** 访问；如果候选是互联网开放代理，它访问不到内网 Master → 需配置公网 HTTPS echo 作为 fallback（或暴露 Master echo 到公网）。
- Master 在 Nginx/LB 后时：必须保证 echo 拿到真实客户端 IP（使用 PROXY protocol 或只信任自有反代设置的 `X-Forwarded-For`/`X-Real-IP`）；否则返回反代 IP，比较全部失真。建议 echo 直接暴露独立端口/内网地址，避免经过会改写源 IP 的反代。
- 建议 echo 支持 HTTP 与 HTTPS；HTTPS 证书用受信 CA/公司 CA，Agent 侧校验证书。

### 4.2 公网 echo 适配（在线场景）

Agent 内置 echo 适配器，支持：
1. `neoscan`：Master echo 的标准 JSON 适配器（示意见附录 A；字段以 Master 统一接口规范定稿为准）；
2. `httpbin`：`GET https://httpbin.org/ip` → `{"origin": "x.x.x.x[, y.y.y.y]"}`（可能是多 IP 逗号分隔，全部解析）；
3. `ipify`：`GET https://api.ipify.org?format=json` → `{"ip": "x.x.x.x"}`；
4. `text`：响应为纯 IP 文本（如 `https://ifconfig.me/ip`），可选。

**安全约束**：公网 echo 建议只用 **HTTPS**（证书校验保证响应不可被候选代理伪造）；不使用明文 HTTP 公网 echo 作为默认；旧版 `whois.pconline.com.cn` 不作为默认选择（第三方可用性/返回格式不稳定，且非 HTTPS 时可信度不足）。

### 4.3 Agent 的 echo URL 解析顺序（建议）

1. task.Params `echo_url`（任务级显式覆盖，可逗号分隔多个；Master 具体下发字段待统一规划）；
2. Agent 配置文件 `proxy_scan.echo_url(s)`；
3. Master 下发/配置提供的 echo URL（**具体字段名、下发方式、是否由 Master base URL 推导及其路径，均待 Master 接口统一规划，当前不写死**）；
4. 在线兜底：内置公网 HTTPS echo 列表（httpbin/ipify，可配置关闭）。

- 若配置多个 URL：Agent 对每个 URL **懒加载**获取直连基线（按 URL 缓存）；验证候选时按顺序尝试能用代理访问的 echo URL，并用**该 URL 自己的基线**比较；结果记录实际使用的 `echo_url`/`echo_source`（或只记录 source）。
- 若全部 echo 不可用：扫描应明确报错（无法取得直连出口 IP 基线，不能判定代理），而不是把候选都判为“非代理”静默成功。

## 5. Agent 侧详细设计

### 5.1 候选输入（已预处理的「疑似代理地址」）

- 本模块是**确认/验证环节**，不是发现环节：输入是上游/调用方已处理好的「疑似代理地址」候选列表，元素为 `ip:port`（IPv6 用 `[v6]:port`），可附带可选的协议提示（`http/https/socks4/socks4a/socks5`）与来源标记；
- 上游来源示例：资产表已筛出的疑似代理、端口/服务扫描结果中 `service/product` 命中 `socks%`/`%proxy%` 等条件的记录、人工提供的候选清单。**候选筛选逻辑不属于本模块**；`proxy_scan` 不扫描端口、不遍历网段、不做资产发现；
- 输入方式：
  - CLI：`-t ip:port`（单条）或 `--candidates <逗号分隔列表|文件>`（文件每行一个 `ip:port`，可选协议提示）；
  - 任务参数：`Task.Target` 作为单候选（或逗号分隔多候选）；`targets`/`candidates` 作为候选数组，元素支持 `ip:port` 字符串或 `{ip, port, type?, source?}` 对象；合并后去重；
- 候选去重（按 `ip+port`，保留首个协议提示）；端口校验 1~65535；并发 Worker 池（`threads`，默认 50）；
- **不提供 `proxy_ports` 默认端口列表，不自动探测常见端口**；`proxy_types` 只决定对给定候选尝试哪些协议握手。

### 5.2 直连基线

- 扫描开始时，对每个 echo URL 直连请求一次（HTTPS 校验证书），解析 `ip`（或 `origin` 列表）→ 规范化 IP 集合，作为 baseline；
- 可选重复采样 2 次（可能多出口）；baseline 缓存于本次 Run（不在每个候选前重复请求）；
- 若直连 echo 失败：该 URL 不可用；所有 URL 均不可用时，返回明确错误（`cannot determine direct egress IP: ...`），**不产生代理命中**。

### 5.3 协议探测（握手/能力识别）

对每个候选 `(ip, port)` 建立 TCP 连接（受超时约束），按 `proxy_types` 探测：

- **HTTP/HTTPS 代理**
  - `http`：向代理发送绝对 URI 的 HTTP 请求（如 `GET <echo_url> HTTP/1.1` + `Host`）访问一个 HTTP echo，能拿到通过代理的 echo 响应即为 HTTP 代理；
  - `https`（**语义明确：HTTP 代理的 CONNECT 能力，用于访问 HTTPS 目标**；不是“代理端口本身 TLS”）：通过 `CONNECT <echo_host>:<echo_port>` 建立隧道，再在隧道内对 HTTPS echo 做 TLS + HTTP 请求。TLS-to-proxy（代理端口本身 TLS）本期不支持，后续可作为独立类型扩展；
  - `407 Proxy Authentication Required` → `auth_required=true`（视为代理存在但不可验证）；
  - 其他响应按协议错误处理，不命中。
- **SOCKS4 / SOCKS4a**
  - 握手 `VN=4, CD=1(connect), DSTIP/DSTPORT, USERID`；回复 `CD=0x5A`(granted) → 成功；`0x5B` 等 → 拒绝；SOCKS4a 支持以域名作为目标（`DSTIP=0.0.0.1`）；
- **SOCKS5**
  - 方法协商：`0x05, nmethods, methods`（`0x00` 无认证 / `0x02` 用户名密码）；回复 `0x00` → 无认证；`0x02` → `auth_required=true`（不爆破凭据）；`0xFF` → 无可用方法；
  - `CONNECT` 到 echo host:port（IPv4/IPv6/域名 ATYP 按需）；成功 → 在隧道内访问 echo 验证；
- 记录 `banner`（握手响应头/首行/欢迎语，截断 ≤512B）与 `latency`（握手/验证耗时 ms）；
- **不要**把“端口开放”或“HTTP 服务返回 200”直接当代理；必须走到 §5.4 的 echo 验证（或确认认证要求）。

### 5.4 经代理验证与判定

1. 通过已建立的代理/隧道请求 echo（携带每次请求的新随机 nonce；HTTP echo 依赖 nonce，HTTPS echo 依赖 TLS 证书校验）；
2. 解析响应（按适配器）：得到 `egress_ip`（或 egress IP 列表）、回显的 `nonce`；
3. 校验：
   - 响应必须是有效 echo（对应适配器格式；neoscan 需要 `service=neoscan-ip-echo`、nonce 与请求一致；HTTPS 适配器校验证书）；
   - `egress_ip` 已规范化，且**至少一个 egress IP 不在直连 baseline 集合中** → `verified=true, open=true`；
   - 若 egress IP 与 baseline 完全相同 → 不是代理（不输出，或按 `open=false` 不收录）；
   - `auth_required=true` 的代理无法完成 echo → 输出 `open=true, verified=false, auth_required=true`（按 ETL `open` 字段语义，可被资产侧标记“存在需认证代理”）；
4. 超时/连接失败/echo 不可达/响应异常 → 不命中（计入统计的 failed/timeout），不误报；
5. 对同一 `(ip, port)` 不同 `proxy_types` 分别探测/记录，按 `ip|port|type` 去重。
6. 每个候选都应有明确判定：命中的进入 `Proxies`；未命中/需认证/超时/输入无效的进入候选判定列表，便于上游据此把“非代理”从疑似清单中剔除。

### 5.5 结果模型（当前参考 Master ETL，最终以统一契约为准）

```go
// internal/core/scanner/proxy_scan/result/
type ProxyFinding struct {
    IP           string `json:"ip"`                     // 对齐 ProxyDetectionAttributes.ip
    Port         int    `json:"port"`                   // 对齐 .port
    Type         string `json:"type"`                   // http / https / socks4 / socks4a / socks5（对齐 .type）
    Open         bool   `json:"open"`                   // 是否存在对应代理（含需认证）（对齐 .open）
    AuthRequired bool   `json:"auth_required"`          // 是否需认证（对齐 .auth_required）
    Banner       string `json:"banner,omitempty"`       // 对齐 .banner
    Latency      int    `json:"latency"`                // 毫秒（对齐 .latency）

    // NeoScan 扩展（Master 1b 可按需入库；旧 ETL mapper 可忽略）
    Verified     bool   `json:"verified,omitempty"`     // 经 echo 验证且出口 IP 与直连不同
    EgressIP     string `json:"egress_ip,omitempty"`    // 经代理看到的出口 IP（多 IP 可用逗号连接或取首个）
    EchoSource   string `json:"echo_source,omitempty"`  // neoscan / httpbin / ipify / text
    EchoURL      string `json:"echo_url,omitempty"`     // 实际使用的 echo URL（可选）
}

type ScanStats struct {
    Targets      int `json:"targets"`
    Candidates   int `json:"candidates"`
    Proxies      int `json:"proxies"`
    Verified     int `json:"verified"`
    AuthRequired int `json:"auth_required"`
    NotProxy     int `json:"not_proxy"`
    Failed       int `json:"failed"`
    Timeout      int `json:"timeout"`
    DurationMs   int64 `json:"duration_ms"`
}

// CandidateVerdict 记录每个输入候选的确认结论（包括未通过的原因）。
type CandidateVerdict struct {
    IP     string `json:"ip"`
    Port   int    `json:"port"`
    Type   string `json:"type,omitempty"`   // 协议提示或探测识别结果
    Status string `json:"status"`           // confirmed / auth_required / not_proxy / echo_failed / timeout / invalid
    Reason string `json:"reason,omitempty"`
}

type ProxyScanResult struct {
    Target    string          `json:"target,omitempty"`
    Candidates []*CandidateVerdict `json:"candidates"`      // 每个输入候选的确认结论
    Proxies   []*ProxyFinding `json:"proxies"`              // 字段名对齐 ProxyDetectionAttributes.Proxies
    DirectIPs []string        `json:"direct_ips,omitempty"` // 直连 echo 得到的出口 IP 基线（证据）
    StartTime time.Time       `json:"start_time"`
    EndTime   time.Time       `json:"end_time,omitempty"`
    EchoURLs  []string        `json:"echo_urls,omitempty"`
    Stats     ScanStats       `json:"stats"`
}
```

- 实现 `reporter.TabularData`：Headers 建议 `IP | Port | Type | Open | AuthRequired | Verified | EgressIP | Latency`；
- 排序：`verified` 优先，其次按 `type/port`；去重键 `ip|port|type`；
- 与 Master ETL 映射（现状参考）：结果 JSON 的 `proxies` 元素字段当前参考 `ProxyDetectionAttributes.Proxies`；`verified/egress_ip/echo_*` 为扩展字段；Master ETL/契约后续统一重新制定，最终字段/映射以定稿为准（当前 `mapProxyDetection` 仍为 TODO）。

### 5.6 参数与 CLI（在现有骨架上定稿）

`options/scan_proxy_scan.go` / `cmd/agent/scan/proxy_scan.go`：

| Flag | task.Params key | 默认值 | 说明 |
|---|---|---|---|
| `-t, --target` | `Task.Target` | 至少一个候选 | 候选代理地址 `ip:port`（可逗号分隔多个） |
| `--candidates` | `candidates` | - | 候选列表文件（每行一个 `ip:port`，可选协议提示/`#` 注释）或逗号分隔字符串 |
| `--proxy-types` | `proxy_types` | `http,https,socks4,socks5` | 探测类型（`https` 为 CONNECT 能力；见 §5.3） |
| `--threads` | `threads` | `50` | 并发 Worker 数 |
| `--request-timeout` | `request_timeout` | `10`（秒） | 单次连接/握手/echo 请求超时 |
| `--echo-url` | `echo_url` | 见 §4.3 解析顺序 | 外部 IP 回显服务地址（逗号分隔多个） |
| `-q, --quiet` | `progress = !quiet` | CLI 开 / server 关 | 过程输出 |
| 全局 `--oc/--oj` | output params | - | CSV/JSON 输出 |

> 骨架现状：当前 `--target` + `--ports`（默认 `8080,3128,1080,8888`）仍是早期“发现”思路，与 v1.1 定位不符；**M2 暂缓（等 Master 端配合）**，恢复后将改为候选输入（`--candidates`/`targets`），**移除 `proxy_ports` 的默认端口发现语义**；`--test-url` 统一为 `echo_url`。`test_url` 名称容易误解为“待测网站”，不推荐继续使用。

**与 Master `proxyScan` 参数的关系（现状参考，接口待统一规划）**：当前 Master seed 中存在 `timeout:180`、`proxy_types` 等默认参数（仅现状，Master 接口/参数规范后续统一重新制定，可能调整）。Agent 侧建议语义：任务总超时用 `Task.Timeout`，本扫描器单次连接/echo 超时用 `request_timeout`（默认 10s），避免把 180 当作单次超时；候选由上游在任务输入中下发（**Master 任务字段/格式待统一规划**，Agent 侧先支持内部候选列表）。

### 5.7 并发、超时与错误

- Worker 池按候选 `(ip, port)` 分发；每个候选内部按 `proxy_types` 顺序/有限并发尝试；
- 所有网络操作带 `context` 超时（连接/握手/echo 请求）；任务级 `Task.Timeout` 兜底；
- 失败分类计数：connection failed / timeout / auth_required / echo invalid / not proxy；不无限重试；
- 单候选失败不影响其他候选；`echo` 不可用/无 baseline 是任务级错误（见 §5.2）；
- progress 参数控制 stderr 过程输出（CLI 默认开、`-q` 关、server 缺省关），与其它扫描器一致。

## 6. 与 Master 的契约（Master 侧接口待统一规划）

> Master 侧 API/任务/回调/配置等规范尚未定稿，后续将统一重新制定。以下只说明 Agent 侧**现状与对接要求**；任务字段、参数、结果上报格式、echo 接口、URL 下发等均以统一规划后的规范为准，当前不写死。

- **任务**：当前 Master `proxyScan` → `task_to_core.go` → `TaskTypeProxyScan`（映射已存在，`proxy_scan` 别名同步支持）；Master 任务模型/字段后续可能统一调整，Agent 按届时契约定稿适配；
- **能力上报**：`TaskSupportFor` 中 `TaskTypeProxyScan → proxyScan`；`ProxyScanScanner` **已注册到 `RunnerManager`**（`NewRunnerManager` → `factory.NewProxyScanScanner()`），`SupportedTaskTypes()` 包含 `proxy_scan`，Agent 注册请求的 `TaskSupport` 由 RunnerManager 派生，自动上报 `proxyScan`（独立功能，不接入 `scan run`/pipeline；当前 `Run` 仍为占位、明确返回未实现错误）；
- **结果**：Agent 返回 `[]*model.TaskResult{Result: *ProxyScanResult}`；当前 Master ETL `proxy_detection` / `mapProxyDetection` 仍为 TODO（1b）；结果字段当前参考 ETL `ProxyDetectionAttributes`，**最终以 Master 统一契约/ETL 定稿为准**；
- **独立功能，不接入 `scan run`/整体扫描流程**：`proxy_scan` 不会被 `scan run`/pipeline 自动调用、不读取端口扫描结果、不自动触发；Master 如需使用，应作为独立功能/任务调用，输入由上游/调用方给出的候选列表；
- **候选的来源与传递**：上游负责把已处理好的“疑似代理地址”候选放入任务输入；Agent 侧内部支持候选列表（`Task.Target`/`targets`/`candidates` 为占位设计）；**Master 任务中如何承载候选（字段名、格式、是否一次多候选）待 Master 接口统一规划**；当前适配器只取第一个 `InputTarget`，属 M2 待改项（M2 暂缓）；
- **Master echo**：按 §4.1 的能力要求，后续在 Master 接口统一规划中确定实现形态（建议 Go、匿名可达、真实来源 IP、nonce、no-store、限流等）；**端点/方法/字段/配置键/URL 下发/base URL 推导均未定，附录 A 仅示意、非契约**。Agent 侧用可配置 echo URL + 适配器解耦，待接口定稿后再对接；
- **后续同步**：Master 接口规范统一制定后，需同步更新本设计、`Master-Agent扫描类型映射说明`、`Master与Agent数据传递契约` 等相关文档。

## 7. 安全、合规与边界

1. 只验证授权范围内、由调用方/上游提供的候选地址（Master PolicyEnforcer/项目 scope 约束；独立 CLI 由使用者负责授权）；不主动做端口发现、网段扩展或资产发现；
2. **不**对需认证代理进行凭据爆破（仅标记 `auth_required`）；
3. echo 端点不携带/不返回敏感数据：只返回来源 IP + 回显的 nonce；不记录用户对话/目标列表；
4. echo 端点无鉴权（代理流量无法带 Agent Token）但必须限流、no-store；如需更高保障启用 HTTPS + 证书校验（公网）或 nonce + 可选 HMAC（HTTP 内网）；
5. 不使用明文凭据/硬编码地址：所有配置走 Agent/Master 配置或参数（对比旧仓库的明文 `config.json`/SQL 拼接问题）；
6. 结果中 `egress_ip`/`banner` 为安全敏感信息，仅在有权限的 Master/资产库存储与展示。

## 8. 测试计划（不依赖公网）

1. **echo 适配器**：`neoscan` JSON（含 nonce 正确/错误/缺失、IPv6）、`httpbin` origin 多 IP、`ipify`、`text`；响应无效/超时/非 200 → 明确错误；
2. **echo 服务端（Master，接口待统一规划后实现）**：按能力要求测试（不绑定具体路径/字段）：返回真实 TCP 对端 IP（IPv4/IPv6）、nonce 回显、no-store、匿名可访问、限流、反代真实 IP 配置；具体路径/字段随统一接口规范定稿后补充测试；
3. **协议探测**：本地 mock HTTP 代理（绝对 URI + CONNECT + 407）、SOCKS4/4a/5 mock（无认证 / 需要认证）、普通 HTTP 服务负例（不能被判代理）、关闭端口/超时；直接测试握手解析与状态码分类；
4. **判定逻辑**：直连 baseline 与经代理 egress 相同 → 非代理；不同 → verified；IPv6/IPv4；多出口/IP 集合；多次采样；echo 不可用 → 任务错误；nonce 不匹配 → 不命中；
5. **并发/取消**：-race 并发测试、ctx 取消、worker 退出、progress；
6. **结果**：去重、排序、`TabularData`、JSON 字段对齐 `ProxyDetectionAttributes`；
7. **E2E（离线）**：本地 mock Master echo（`httptest`）+ 本地 mock HTTP/SOCKS 代理，`scan proxy_scan -t 127.0.0.1:<mock> --echo-url <mock>` 成功确认；同时验证候选列表中普通 HTTP 服务/关闭端口被判为 `not_proxy`/失败而不是命中；真实公网 echo/代理仅手工可选，不进默认测试；
8. **验收**：`go test ./internal/core/scanner/proxy_scan/... ./internal/core/options/... ./internal/service/adapter/... ./internal/core/runner/...` 与 `-race`；`go vet`；`go build ./...`。

## 9. 实施步骤（骨架之后的里程碑）

- [x] M0 骨架（2026-12-31）：`TaskTypeProxyScan`、映射、占位 Scanner、factory、options、CLI、单测、文档与设计初稿（见 `开发进度.md` §0.6）
- [ ] M1 设计定稿（随 Master 接口统一规划推进，不与 M2 并行启动实现）：本设计 v1.4 评审确认（独立确认定位、候选输入契约、echo 能力要求、`https` 语义、公共 echo 适配器策略等）；**Master 接口不在本阶段定稿，待后续统一规划**
- [ ] M2 Agent 实现（**暂缓——等 Master 端配合；2027-01-01 约定**）：需要 Master 接口规范统一、echo 服务、结果/ETL/资产表联调条件具备后再启动。恢复后实现：`result`（模型/TabularData）→ `engine`（echo 适配器 + IP 规范化比较 + 协议握手 HTTP/SOCKS）→ `proxy_scan_scanner.go`（候选输入解析/调度/并发/结果）→ options/CLI 定稿（改为候选输入、移除 `proxy_ports`）→ 单测 + 本地 mock E2E
- [x] M3 注册与能力（2027-01-01）：`RunnerManager` 注册 `ProxyScanScanner`（`factory.NewProxyScanScanner()`）→ `SupportedTaskTypes()` 包含 `proxy_scan`，`TaskSupportFor` 自动上报 `proxyScan`；CLI `scan proxy_scan` 改走 `RunnerManager.Execute`；当前 `Run` 仍为占位（明确未实现错误），确认/验证逻辑实现后替换即可（证据：`internal/core/runner/manager.go`、`cmd/agent/scan/proxy_scan.go`、`go test` 通过）
- [ ] M4 Master echo（**暂缓，待 Master 接口统一规划；与 M2 联调时一起实现/验收**）：按统一后的接口规范实现 echo 服务端（能力要求见 §4.1；附录 A 仅示意、不写死）；Agent 侧通过可配置 echo URL（及后续统一的下发方式）对接；离线端到端验证
- [ ] M5 后续增强（可选，不属于主流程）：Master ETL `proxy_detection` mapper 与代理资产表（1b）；匿名性测试等增强项。**不做 `scan run`/pipeline 集成。**

**M2 恢复条件（全部满足后再启动开发/验收）**：
- [ ] 1. Master 接口规范统一完成：`proxyScan` 候选任务字段/格式/数量、echo URL 配置/下发方式定稿；
- [ ] 2. Master echo 服务（或约定的测试 echo）可用，离线内网/公网 echo 策略明确；
- [ ] 3. Agent 结果上报格式与 Master ETL `proxy_detection`、代理资产表方案确定；
- [ ] 4. Agent 侧待评审项（`https` 语义、认证代理、匿名性是否一期做等）与 Master 一起确认；
- [ ] 5. 联调验收环境确定（以离线 Master echo 为主，公网 echo 只做可选）。

## 10. 待评审确认的细节（如无异议按推荐项实现）

> 以下为 Agent 侧设计/能力细节；**Master 侧接口路径、字段、配置项、任务格式等不在本文定稿，待后续统一规划**。当前 M2 暂缓（等 Master 端配合），以下评审可与 Master 接口统一规划同步推进。

1. echo 服务端是否按 §4.1 的能力要求（真实来源 IP、nonce 校验、no-store、限流、HTTPS 可选等）纳入后续 Master 统一接口规划；当前不锁定路径/字段，Agent 侧以可配置 `echo_url` + 适配器解耦——是否同意？
2. 公网 echo 仅用 HTTPS 适配器（httpbin/ipify 优先），内网 Master echo 至少用 nonce 校验（可选 HMAC 等增强，具体待统一规划）——是否同意？
3. `https` 语义：HTTP 代理的 CONNECT 能力（访问 HTTPS 目标），TLS-to-proxy 暂不做——是否同意？
4. 认证代理：`open=true, verified=false, auth_required=true`，不爆破凭据——是否同意？
5. `proxy_types` 默认是否保持 `http,https,socks4,socks5`，并扩展支持 `socks4a`（可选）？
6. Agent 侧候选输入按 §5.1 设计（候选 `ip:port` 列表，支持内部 `Task.Target`/`targets`/`candidates` 与可选协议提示；M2 需让 `task_to_core` 保留多候选）；**Master 任务中字段/格式待后续统一规划**——是否同意？
7. 匿名性判定（transparent/anonymous/elite）留作 Phase 2 增强（不影响 `open/verified` 主判定）——是否同意？

## 11. 参考

- 旧版实现（同作者参考）：`sun977/ProxyVerifyAPI`（`module/proxy_verify.py` 内网/外网验证、`api_manager.py` `GET /api/v1/proxy` 回显、`module/proxy_update.py` 候选筛选与入库）。
- Master ETL 契约（当前现状参考）：`neoMaster/internal/service/asset/etl/contracts.go`（`ProxyDetectionAttributes`：`ip/port/type/open/auth_required/banner/latency`）；Master 接口/契约后续统一重新制定。
- Master `scan_types` seed：`proxyScan`（默认 `timeout:180`、`proxy_types`）。
- Agent 设计参考：`docs/neoAgent功能设计说明v1.0.md` §3.1.7 代理扫描功能（proxy_scan）。
- Agent 现有约定：`internal/core/scanner/vuln`（外部工具封装/结果模型/TabularData 风格）、`cmd/agent/scan/proxy_scan.go` 骨架、`internal/service/adapter/task_to_core.go`/`task_support.go`。

## 附录 A. Echo 接口草案（仅讨论示意，非最终接口；待 Master 接口规范统一规划）

> **重要**：以下内容是 2026-12-31 讨论时的具体草案，**不是契约、不在当前阶段写死**。Master 接口规范后续统一重新制定后，本附录的端点、方法、字段、配置项、启用方式、兼容策略等可能全部调整或废弃；Agent 侧应以可配置 `echo_url` + 可扩展适配器实现，实施/联调以统一后的 Master 接口规范为准。

### A.1 端点和请求/响应示意
- 端点示意：`GET <echo_base>/api/v1/public/ip-echo?nonce=<nonce>`（**路径待定**）；
- 不要求鉴权：经第三方代理访问时无法携带 Agent Bearer Token；该端点只返回请求者 IP，无敏感数据；
- 请求示意：`GET`，可选 `nonce` query（Agent 生成随机字符串，建议 16~32 位十六进制/base62，最长 128 字符）；`Cache-Control: no-cache`；
- 响应示意：`200 OK`，`Content-Type: application/json`，`Cache-Control: no-store`、`Pragma: no-cache`：

```json
{
  "service": "neoscan-ip-echo",
  "version": 1,
  "ip": "203.0.113.10",
  "nonce": "f3a9c2...",
  "timestamp": 1767180000
}
```

- `ip` 为服务端看到的**TCP 对端真实 IP**（`net.SplitHostPort(r.RemoteAddr)`，IPv4/IPv6 均正确；**不要用字符串 split(':')**）；
- `nonce` 原样回显（为空则回空字符串）；`timestamp` Unix 秒；
- **可信性示意**：
  - 走 **HTTPS** 时：TLS 证书校验是主要完整性保障，Agent 必须校验证书与主机名；nonce 仍回显用于一致性校验；
  - 走 **HTTP**（内网 Master 场景）：必须校验响应中的 `nonce` 一致；高保障部署可启用可选 HMAC（示意：`X-Echo-Signature: HMAC-SHA256(secret, ip + "|" + nonce + "|" + timestamp)`，HTTP body 保持一致，`secret` 在 Agent 与 Master 配置中共享；具体头名/算法/是否采用待统一规范）；
- Master 端配置项示意（**键名/默认值待定**）：`echo.enabled`、`echo.path`、`echo.public_base_url`、`echo.trusted_proxies`、`echo.hmac_secret`、`echo.rate_limit`；
- **启用方式示意**：Master 应用启动时注册 echo 路由（公开路由组、不经过用户 JWT/Agent 鉴权中间件），不读写数据库；独立限流（按源 IP）；日志不记录敏感信息；
- **兼容旧契约示意（可选，待定）**：可保留旧版 `GET /api/v1/proxy` 返回 `{"ip": "<ip>"}` 作为兼容别名；旧接口需同时修正 IPv6 解析（用 `net.SplitHostPort`）。是否保留/如何保留待 Master 统一接口规划。

