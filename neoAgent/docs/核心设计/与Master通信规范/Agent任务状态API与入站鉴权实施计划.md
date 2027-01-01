# Agent 任务状态 API 收口与入站鉴权实施计划

> 版本：**v1.1**（2027-01-02，实施计划·已确认并已实施）
> 已确认：① 未实现能力保留路由并返回 `501` + “待实现”标注；② 轻量有界内存任务态缓存纳入本轮；③ Agent 入站鉴权使用独立 Authenticator 抽象，Phase 1 为 API Key，通过请求头 `X-API-Key` 传递（不复用注册 token，不启用 JWT 占位）；④ 当前无 CA，不做 mTLS；TLS 可后置，但无 TLS 期间仅限受信管理网络，不可信网络/正式上线前必须启用 HTTPS；⑤ 旧 `auth.go` 备份为 `auth.go.bak`（不参与编译、已写不使用原因）；原设计中的 API Key、IP 白名单（单 IP/CIDR/IPv6）、SkipPaths、未来 JWT/both 在**新中间件中保留并重新实现**（JWT/both 后续再启用）；⑥ 未配置入站鉴权时 Task API 返回 `503` 并提示“未配置入站鉴权”，启动日志告警（不匿名放行、不隐藏路由）；⑦ Monitor API `/monitor/*` 本轮不处理（后续单独评估）；⑧ 路径/响应暂时保持现状：`/api/v1/task/...` + `base.APIResponse`，待 Master 统一接口规范再调整；⑨ 未来监控/运维优先经 Master 聚合/只读网关，如需直连 Agent 使用独立只读 API Key/scope；Master 入站 Key 具备读+控制权限（控制仅限已支持的 stop/cancel），不把 Master 控制 Key 给监控工具；⑩ `result`/`logs`/`progress` 本轮统一返回 `501`，不新增 Agent 本地结果/日志存储（Master 以 Agent 上报或自己的存储为准）；⑪ 新增 `server.advertise_host`：注册 `IPAddress` 使用它，区分监听地址 `server.host`；端口仍用 `server.port`，后续需 NAT 映射再考虑 `server.advertise_port`。
> 确认状态：§7 第 1~10 条已于 2027-01-02 全部确认；计划已定稿并完成首轮实施（见 §9）；配置结构与 CLI 的后续整理见 §9.4。
> 范围：**仅 Agent 侧**；计划已定稿并完成首轮实施（见 §9）；不改 Master。
> 关联：[`Agent注册流程说明.md`](./Agent注册流程说明.md)、[`Master-Agent任务拉取与调度优化建议.md`](./Master-Agent任务拉取与调度优化建议.md)、`neoAgent/docs/开发进度.md` §0.11
> 说明：Master 接口规范尚未统一定稿；本计划只承诺 Agent 侧行为，新的路径/字段/Master Client 待后续统一规划。本文已确认的口径按本文执行；内部包名/实现细节及未确认的 Master 侧字段在实现评审时确定。
>
> **后续变更（2027-01-02）：** 入站鉴权配置已迁至 `middleware.inbound_auth`（顶层 `inbound_auth` 与旧 `middleware.auth` 均已移除）；`server` 子命令已真正支持 `--config`、`--master`、`--token-secret`。本文中涉及顶层 `inbound_auth`、`NEOAGENT_CONFIG_PATH` 仅为绕过启动以及“`--config` 不透传”的历史描述仅代表首轮状态；最新口径见 §9.4 与 `docs/开发进度.md` §0.15。

---

## 1. 背景与目标

### 1.1 定位

Agent 的 Task HTTP API 以后由 **Master 调用**，用于让 Master 知道 Agent 上的任务执行状态；后续也可能有其他监控/运维系统使用。

它与当前的任务下发链路是两条通道：

- **任务下发**：Agent 主动拉取 Master（pull）；Agent 执行后主动向 Master 上报状态/结果；
- **状态查询/控制**：Master（未来监控/运维）主动调用 Agent 的 Task API。

因此 Task API 不是任务派发通道，也不是 Agent 的 `/monitor/*` 监控接口（后者本轮不做）。

### 1.2 本轮目标

1. 让 Agent Task API **诚实反映实际能力**：有真实数据支持的接口正常返回；未实现/不支持的能力返回明确错误（优先 `501`），不再返回 `200 success + 待实现/假数据`；
2. 为 Agent 入站 Task API 增加**独立入站 API Key 鉴权**：
   - 不复用 Agent→Master 的注册 token；
   - 不使用当前占位 JWT 校验；
   - 真正挂载鉴权中间件，配置缺失时不得默认匿名放行；
3. 明确并（建议）补齐 Master 主动调用 Agent 的网络前提：
   - Agent 注册时上报 Master 可达的地址（当前用 `server.host`，默认 `0.0.0.0`，不可用）；
   - Task API 传输保护（HTTPS；mTLS 留后续）；
4. 以可单测、可本地验证的方式交付，不依赖 Master/Master+MySQL+Redis 环境。

### 1.3 明确不在本轮范围

- 不改 Master 代码，不新增 Master→Agent Client，不定义最终 Master API 契约；
- 不做 mTLS、真正的 JWT 验签、多 Key 角色体系（短期 API Key；长期 mTLS/短期 JWT 待后续）；
- 不实现 Task API 的 create/start/pause/resume 等底层不支持的能力；
- 不存储/暴露完整任务结果、任务日志（Master 侧已有结果存储；Agent 本地结果/日志存储是实现前就缺失的）；
- 不实现 `/monitor/*` 真实监控（只要求 Task API 不再假成功；Monitor 的占位清理可后续单独做）；
- 不改动任务拉取/调度协议（那是《Master-Agent 任务拉取与调度优化建议》的范围，且主要涉及 Master）；
- 不做 `proxy_scan` M2、外部工具扩展、`raw_cmd`、PocScanner 等已暂缓/未规划能力。

---

## 2. 现状核对（As-Is）

### 2.1 Task 路由与处理器

Task 路由位于 [`internal/app/agent/router/task_routes.go`](../../../internal/app/agent/router/task_routes.go)。

| 路由 | Handler | `AgentTaskService` 现状 | 当前响应问题 |
|---|---|---|---|
| `GET /api/v1/task/list` | `GetTaskList` | 已实现，但**只遍历内存 `runningTasks`**，仅返回 `id`/`status=running`/估算的 `created_at`；`status` 查询参数未真正过滤 | 只读接口但数据很薄；`status` 过滤无效 |
| `GET /api/v1/task/:id` | `GetTask` | 仅查 `runningTasks`；不存在返回错误 | 只能看到运行中任务 |
| `GET /api/v1/task/:id/status` | `GetTaskStatus` | 运行中返回 `running`，否则返回 `unknown` 且 **error 为 nil** | 未知任务也返回 200 success |
| `GET /api/v1/task/:id/result` | `GetTaskResult` | 服务直接返回 `local result storage not implemented` | handler 返回 404，语义应是未实现/不可提供 |
| `GET /api/v1/task/:id/logs` | `GetTaskLogs` | handler 仍是占位，返回 `200 success + 待实现` | 假成功 |
| `GET /api/v1/task/:id/progress` | `GetTaskProgress` | handler 仍是占位，返回 `200 success + 待实现` | 假成功 |
| `POST /api/v1/task/stop`、`/cancel` | `StopTask` / `CancelTask` | `StopTask` 可取消运行中任务（cancel func）；`CancelTask` 实际也调用 `StopTask`；不存在的任务返回错误 | handler 错误码统一/语义待修 |
| `POST /task/create`、`/start`、`/pause`、`/resume` | 对应 Handler | 服务返回 not implemented / not supported | handler 返回 `200 success + 待实现` |
| `PUT /task/:id/config`、`/priority`；`POST /task/queue/clear`；`GET /task/queue`、`/stats`、`/metrics`、`/list` 等 | 对应 Handler | 多数为占位；`ListTasks` 等仍返回假成功 | 假成功 |
| `DELETE /task/:id`、cleanup 等 Handler | 未注册对应路由或占位 | 服务 `DeleteTask` 实为 StopTask；Cleanup 占位 | 不应暴露不支持能力 |

> 说明：`AgentTaskService` 接口只暴露部分方法；`GetTaskProgress`、`GetTaskQueue`、统计/指标等并无真实服务能力。许多占位 handler 使用 `Status: "success"` + `Message: "...待实现"`。

### 2.2 响应格式

成功/失败响应使用 [`base.APIResponse`](../../../internal/model/base/response.go)：

```json
{
  "code": 200,
  "status": "success",
  "message": "...",
  "data": {},
  "error": ""
}
```

现有 handler 已有使用，但错误/未实现边界不一致；本计划建议沿用作为 Agent Task API 响应格式。

### 2.3 鉴权现状

- [`Agent注册流程说明.md`](./Agent注册流程说明.md) 描述的是 **Agent→Master** 的凭证：
  - Master 在 `agents` 表为每个 Agent 存唯一 `token`；
  - Agent 调 Master 时 `Authorization: Bearer <agent token>`；
  - Master 的 `GinAgentAuthMiddleware` 查库验证并注入 `agent_id`。
- Agent 侧入站认证中间件 [`internal/app/agent/middleware/auth.go`](../../../internal/app/agent/middleware/auth.go.bak) 是另一套配置（`api_key` / `jwt` / `both`），但：
  - 在 router 中创建了实例，却**没有挂载到任何路由组**；
  - 配置默认 `middleware.auth.auth_method: "none"`；
  - 中间件 switch 中没有 `"none"` 分支（真启用会得到 unsupported auth method）；
  - `validateJWT` 是占位，仅检查 token 长度 ≥ 10，没有验签/过期/claims 校验；
  - API Key 使用普通字符串比较，需改为安全比较；
  - 跳过路径 `skip_paths` 默认只包含健康检查，但必须确认不会跳过 Task 路由。
- Agent 注册拿到的 `token` 目前保存在 `masterService` 内存中，仅供 Agent→Master HTTP Client 使用；不用于入站校验。
- Agent HTTP server 目前用 `http.ListenAndServe()` 启动（[`internal/app/agent/app.go`](../../../internal/app/agent/app.go) 附近）；配置中虽有 `server.tls.*`，但未见实际启用 TLS 的调用。
- 注册请求的 `IPAddress` 使用 `a.config.Server.Host`（[`internal/app/agent/app.go`](../../../internal/app/agent/app.go) 中 `AgentRegisterRequest`），默认监听地址为 `0.0.0.0`，Master 不能拿它作为可访问目标。
- 默认 `server.host: 0.0.0.0`、`server.tls.enabled: false`、`middleware.auth.auth_method: "none"`（[`configs/config.yaml`](../../../configs/config.yaml)）。

---

## 3. 目标设计（建议）

### 3.1 Task API 能力分级

**Phase 1 保留的只读接口（有真实数据后）：**

- `GET /api/v1/task/list`：当前/最近任务列表；支持分页及 `status` 过滤（如果引入内存任务态缓存）；
- `GET /api/v1/task/:id`：任务基本信息；
- `GET /api/v1/task/:id/status`：任务状态、时间等（不存在的任务返回 `404`，不返回 `unknown + 200`）。

**Phase 1 保留的控制接口（建议限制为 Master 专用凭证；后续可再细分 scope）：**

- `POST /api/v1/task/stop`；
- `POST /api/v1/task/cancel`（可保留为 stop 的语义别名，但响应/错误一致）。
  - 实现说明（2027-01-02）：为保持现有路径，`stop`/`cancel` 的 `task_id` 从 JSON body `{"task_id":"..."}` 或 query `?task_id=...` 读取（GET 单任务接口仍使用 `/task/:id`）。

**明确不支持/不提供真实数据的接口 → 保留路由，统一返回 `501 Not Implemented`，并在响应 message/error 中明确标注“待实现/暂未实现”：**

- `result`、`logs`：Agent 本地没有结果/日志存储；Master 从 Agent 的主动上报/自己的库读取结果；不要在 Agent 侧伪造；
- `progress`：当前无真实进度来源；后续有进度上报再实现；
- `create/start/pause/resume/delete`、`config`、`priority`、`queue`、`queue/clear`、`stats`、`metrics`、`cleanup` 等；
- `GET /task/list`（`ListTasks` 占位）与 `GET /task/list`（`GetTaskList`）等重复/占位 handler 需要清理，不保留假成功路径。

> 已确认（2027-01-02）：未实现能力**保留路由并返回 501 + “待实现”标注**，不直接删除路由，也不返回 200 success。

### 3.2 响应与状态码约定（建议）

沿用 `base.APIResponse` + 正确 HTTP 状态码：

| 场景 | HTTP 状态 | 说明 |
|---|---|---|
| 成功 | `200` | `code: 200, status: "success"` |
| 参数错误 | `400` | 任务 ID 缺失/非法 |
| 未认证 | `401` | 缺少/错误 API Key |
| 无权限（后续 scope） | `403` | Key 无该操作权限 |
| 任务不存在/不在本 Agent 记录中 | `404` | 不再返回 `unknown` + 200 |
| 状态冲突（如任务已结束仍要求 stop） | `409`（可选） | 具体按服务可区分程度实现 |
| 能力未实现 | `501` | 明确 `Not Implemented`，message/error 标注“待实现/暂未实现”，不返回成功 |
| 内部错误 | `500` | error 不泄露敏感信息/内部路径 |

**不要**让 `status: "success"` 与 `"待实现"` 同时出现。

### 3.3 任务状态数据（建议纳入 Phase 1，待确认）

当前 `AgentTaskService` 只保存 `runningTasks map[taskID]cancelFunc`，故 Task API 只能回答“是否在运行”。为了让 Master 监控有价值，建议增加一个**轻量有界内存任务态缓存**：

- 记录：`task_id`、任务类型/名称（如 Master 任务可提供的类型）、状态（running/completed/failed/cancelled）、开始/结束时间、错误摘要（可选）；
- 更新点：
  - `processTask` 开始执行 → running；
  - 上报 completed/failed 时同步记录；
  - master 明确取消/停止时记录（或依赖执行流程最终结果）；
- 保留策略：内存有界（例如最多 N 条，N 可配置/常量，建议 200~1000）和可选 TTL（如 1h）；超出后淘汰最旧记录；
- **不存完整结果/日志**（体积大且敏感）；结果/日志接口仍为 501；Master 的历史状态/结果继续以其接收的上报为准；
- 访问需加锁，`GetTaskList`/`GetTask`/`GetTaskStatus` 读取该缓存；
- 已知限制：Agent 重启后缓存丢失；这是运行时快照，不是持久化历史。

若确认不纳入本轮，则 Task API 仅能返回正在运行的任务（`list`/`get`/`status`），已完成任务在 Agent 侧不可查，需要在文档/接口说明中明确。

### 3.4 入站鉴权（Phase 1：独立 API Key + Authenticator 抽象）

**已确认（2027-01-02）**：

- 使用 Agent 侧**独立入站 API Key**，不复用 Agent→Master 注册 token / `token_secret`；
- **不把鉴权逻辑绑定到现有 `middleware.auth` 占位实现**；设计独立的入站鉴权抽象：
  - `Authenticator` 接口；
  - Phase 1 实现 `APIKeyAuthenticator`；
  - 未来可增加 `MTLSIdentityAuthenticator`（有 CA 后）、`JWTAuthenticator`（有统一 IdP 后）；Task API handler 不随鉴权方式重写；
- **API Key 通过 HTTP 请求头 `X-API-Key` 传递**（值为原始 Key，无 `Bearer ` 前缀）；Phase 1 不提供 `Authorization`/JWT 入口；
- 当前没有 CA、无证书管理条件：**不做 mTLS**；没有统一身份平台：**不启用 JWT（尤其不能使用当前占位 JWT 校验）**。

**旧设计功能保留清单（已确认，2027-01-02）**：

- API Key 认证：保留；Header 默认 `X-API-Key`，可配置 header 名称但只支持一种入口；
- IP 白名单：保留；支持单 IP/CIDR/IPv6（可复用 `internal/pkg/utils/ip.go` 的 `IsIPInWhitelist`），需注意可信代理/真实来源 IP；空白名单的语义按最终配置约定明确；
- SkipPaths：保留但实现为安全匹配（避免宽泛前缀），Task 路由不得被跳过；更推荐“公开路由不挂鉴权、Task 路由组全部挂鉴权”；
- JWT / api_key+jwt("both")：保留设计扩展点（未来 `JWTAuthenticator`/组合 Authenticator），本轮不实现、不启用占位 JWT；
- 认证日志/审计：保留，但不记录 Key/token 明文或前缀；
- 动态 `UpdateConfig`/`GetConfig` 热更新：本轮不做（避免旧代码无锁替换配置的问题），后续需要时用不可变配置加锁替换。

**旧文件处理（2027-01-02 已执行）**：原 `internal/app/agent/middleware/auth.go` 已备份为 `internal/app/agent/middleware/auth.go.bak`（不参与编译），文件头写明不使用的详细原因；`router_manager.go`、`setup/server.go` 中旧 `AuthConfig`/`AuthMiddleware` 的引用已清理。只做了旧实现备份停用；新的入站鉴权随后在 §9 实现并接入，配置位置后续统一为 `middleware.inbound_auth`（见 §9.4）。

**请求示例（示意）**：

```http
GET /api/v1/task/list HTTP/1.1
Host: agent.example.com:8321
X-API-Key: <独立入站密钥>
```

**API Key 传递与安全约定**：

- 只放在请求头，不放 URL/query、请求体、日志或错误信息；
- 未携带/错误 Key：返回 `401`；
- **已确认（2027-01-02）**：未配置入站鉴权时 Task API 统一返回 `503 Service Unavailable`，响应中明确提示“未配置入站鉴权”，并在启动时记录告警；**不匿名放行，也不通过不注册路由来隐藏接口**；
- Key 使用 `subtle.ConstantTimeCompare` 风格的安全比较；不要记录明文 Key；
- 建议配置结构示意（字段名以实施评审为准）：

```yaml
# 最终配置位置（2027-01-02 配置整理后）：middleware.inbound_auth
middleware:
  inbound_auth:
    mode: api_key
    header: X-API-Key
    keys:
      - id: master
        key: "<独立随机入站密钥>"      # 与注册 token / token_secret 不同
        scopes: [task:read, task:control] # scope 供未来只读监控等扩展
```

  Phase 1 至少需要 Master 的入站 Key；后续只读监控/运维 Key 可按 `scopes` 扩展；不要与 Agent 注册所得 token 混用；
- 鉴权中间件挂在 Task 路由组（后续 Monitor 可按同模式接入）；健康检查保持公开；`skip_paths` 不能匹配 Task 路径；
- 未来接入 mTLS/JWT 时通过 Authenticator 替换/组合实现，不改 Task API handler；JWT 必须实现真正的验签、过期、issuer/audience、scope 校验后才可启用。

> 不建议复用注册 token 的原因：它是 Agent→Master 的凭证；若同时用于 Master→Agent，会让同一凭证具备双向权限，无法区分受众/角色，泄露后影响面扩大，也不方便未来只读监控工具接入。机制上可借鉴“Bearer/API Key + 中间件 + 可轮换”，但凭证必须按方向分离，且不应把旧 `middleware.auth` 的占位实现当作安全基础。

### 3.5 网络可达性与 TLS（Master 要主动调用 Agent 的前提）

#### 3.5.1 可达地址

- 当前注册 `IPAddress` 用 `server.host`（默认 `0.0.0.0`），不能作为 Master 回调地址；
- **已确认（2027-01-02）**：新增 `server.advertise_host`（值为 Master 可访问的 IP 或域名，不含端口/协议；语义区别于监听地址 `server.host`）；
- 注册请求的 `IPAddress` 改用 `server.advertise_host`；端口继续使用 `server.port`（如后续需要 NAT/公网映射端口，再增加 `server.advertise_port`）；
- 启动校验/告警：未配置 `server.advertise_host` 时，若 `server.host` 是具体可用的非 wildcard 地址可回退使用；若监听地址为 `0.0.0.0`/`::` 则自动检测本机非回环地址并记录告警（检测失败则报错/不注册），**禁止把 `0.0.0.0` 上报给 Master**；生产环境拒绝回环/未指定地址；
- 若 Agent 在内网且 Master 无法直连（NAT/防火墙），Task API 直接调用不可行，需要网络打通或后续采用 Agent 主动上报/长连接；本计划不解决网络基础设施。

#### 3.5.2 TLS

- **已确认（2027-01-02）**：当前无 CA/证书管理条件，mTLS 后续再做；**TLS 可以在部署后期再启用，不必与 Task API 首版同时启用**；
- 但在未启用 TLS 期间：
  - Task API 仅允许在受信管理网络/VPN 内使用，并限制为 Master 等必要来源 IP；
  - **不得暴露到不可信网络或公网**；API Key 不能经不可信明文网络传输；
  - 不得把“暂不启用 TLS”当作长期生产状态；
- **没有 CA 不等于不能做 HTTPS**：Agent 可使用公开 CA/公司已有服务器证书，或由受信反向代理终止 TLS；现有 `server.tls.enabled` 配置目前未接入 `ListenAndServe()`，可作为后续补齐项；
- 正式上线/对不可信网络开放前必须启用 HTTPS；mTLS 以后有 CA 再做；
- TLS 启用/反代终止时，API Key 仍只通过 `X-API-Key` 请求头传递。

### 3.6 与其他接口的关系

- **`/monitor/*`**：本轮不在范围；后续如保留，复用同一套 Agent 入站鉴权和"未实现即 501"原则；不因 Task API 清理而顺手实现假监控数据。
- **Task API 与任务下发**：Task API 是 Master 主动查询/控制的入站通道；任务下发/状态上报仍由 Agent 拉取/上报。Master 的历史任务状态应以其收到的上报/DB 为主，Agent Task API 为实时/在途快照。
- **Master 统一接口**：Master 的 Agent Task API Client、路径/字段命名、TLS/mTLS 配置、API Key 下发方式等待 Master 接口规范统一后另行对接；本计划不锁定 Master 侧新字段。

---

## 4. 实施步骤（待确认后执行）

### Step 1：文档与清单确认

- 确认本文 §7 待确认项；
- 将确认结果回填本文（升级版本）与 `开发进度.md` §0.11；
- **确认前不改代码**。

### Step 2：入站鉴权基础

涉及 Agent：

- 新建/设计独立入站鉴权抽象（包名/位置待实现评审）：`Authenticator` 接口 → Phase 1 `APIKeyAuthenticator`（读取 `X-API-Key`，常量时间比较，不记录明文 Key）；不要绑定旧 [`middleware/auth.go`](../../../internal/app/agent/middleware/auth.go.bak) 的占位逻辑；JWT/mTLS 不在本轮实现；
- `internal/app/agent/router/router_manager.go`、`task_routes.go`：将入站鉴权挂到 Task 路由组（需要调整 setup 函数签名/中间件注入），健康检查保持公开，确保 `skip_paths` 不会跳过 Task 路径；旧 `AuthConfig`/`AuthMiddleware` 引用已在 2027-01-02 清理（旧文件备份为 `auth.go.bak`，不参与编译）；
- `internal/config`、`configs/config.yaml`：新增独立入站鉴权配置（字段名待定；不复用注册 token）；无配置时的行为按 §7 待确认项执行（建议 503 + 启动告警）；
- 测试：`X-API-Key` 缺 Key/错 Key/正确 Key/未配置/错误方式；JWT/Authorization 入口不生效；Key 不泄露到日志。

**验收**：没有正确 Key 不能读取 Task API；正确 Key 可访问授权接口；错误/未配置时不泄露任务数据。

### Step 3：Task API 处理与任务状态

涉及 Agent：

- `internal/service/task/agent_task.go`：
  - （若确认）新增有界内存任务态缓存及并发安全访问；
  - 修正 `GetTaskList`/`GetTask`/`GetTaskStatus` 返回真实可用字段；
  - 明确不存在的任务返回错误，而非 `unknown + nil`；
  - 保留 `StopTask` 对运行中任务的行为，错误分类（不存在/已结束/非运行态）可供 handler 映射；
- `internal/handler/task/agent_task.go`、`task_routes.go`：
  - 保留/实现只读接口 + stop/cancel；
  - 未实现能力统一 `501`，移除假成功；
  - 统一 `base.APIResponse` 与 HTTP 状态码；
  - 清理/去重不使用的占位 handler/路由（如 `ListTasks`）；
  - 不实现 create/start/pause/resume 等底层不支持能力；
- 测试：
  - Handler 测试：200/400/401/403/404/409/501（按最终约定）；
  - Service 任务态转换：running → completed/failed；stop/cancel；不存在/重复完成；
  - 并发安全：`-race`。

**验收**：Agent Task API 不再出现任何 `200 success + 待实现/假数据`；Master 可查询正在运行/缓存中的任务状态（按缓存决策）。

### Step 4：网络可达与 TLS（按确认的方案）

涉及 Agent：

- `internal/config`、`configs/config.yaml`、`internal/app/agent/app.go`：
  - 增加/使用 `server.advertise_host`，注册 `IPAddress` 使用它（不再直接使用 `server.host`）；端口继续使用 `server.port`（NAT 映射端口后续按需增加 `server.advertise_port`）；
  - 补齐 TLS 启动或明确反代终止 TLS 的部署约束；若启用 TLS，启动时校验 cert/key；
- 文档：部署/安全说明中的地址、证书、API Key、防火墙要求；
- 测试：配置解析/注册字段组装单测；HTTPS 启动手工冒烟（证书可用时）。

**验收**：Master 能从注册信息得到 Agent 可达地址；按部署方案通过 HTTPS 访问 Task API（API Key 不明文传输）；不要求 Master 直连内网 NAT Agent（若无法直达，明确记录为部署前提）。

### Step 5：整体验证与文档

- 相关 Go 测试、`-race`、`go vet`、`go build ./...`；
- 重建 `bin/neoAgent`；本地 curl（HTTP/HTTPS 按方案）验证 API Key 鉴权和各状态码；
- 更新 `开发进度.md` 勾选与证据；必要时更新部署/API 文档；
- **不**修改 Master 代码；Master Client 对接列入后续计划。

---

## 5. 测试计划（详细）

1. **鉴权**
   - 无 `X-API-Key` Header → 401（未配置鉴权时 → 按 §7 约定，建议 503）；
   - 错误 Key → 401；
   - 正确 Key → 200；
   - 使用 `Authorization: Bearer ...` 不会在 Phase 1 获得 Task API 访问权限（JWT 不启用）；
   - Task 路径不会因 `skip_paths` 被跳过；健康检查仍可公开访问；
   - API Key 不出现在日志/响应中；APIKeyAuthenticator 使用安全比较。
2. **Task API**
   - 列表分页/状态过滤（如缓存包含终态）；
   - 查询存在/不存在任务 → 200/404；
   - running/completed/failed 状态与时间字段正确；不返回 `unknown + 200`；
   - stop/cancel：运行中可停止；不存在/已结束有明确错误；
   - 不支持的操作（result/logs/progress/create/start/pause/resume/config/priority/queue/stats/metrics/cleanup 等）→ 501（或未注册路由 404，按最终约定）；
   - 全量检查 handler 中不再有“待实现 + success”。
3. **任务态缓存（若确认）**
   - 进入/完成/失败/取消更新；
   - 容量上限/TTL 淘汰；并发访问 `-race`；
   - 不存大结果/日志，内存可控。
4. **网络/TLS**
   - 注册使用 advertise address 而非 `0.0.0.0`；
   - 配置缺失/非法告警；
   - TLS 启用时 `https://` 可访问，禁用时按约定不暴露/仅受信网络。
5. **回归**
   - Agent 现有任务拉取/上报流程不受影响；
   - 现有扫描器/CLI 测试仍通过；
   - `go vet`、`go build ./...` 无新增问题。

---

## 6. 风险与边界

1. **Master 接口未定**：Master 侧调用路径/字段/TLS/mTLS 可能变化；本计划仅固化 Agent 侧现有路径和最小行为，后续 Master 对接需再评审。
2. **启用鉴权会影响调用方**：Task API 从匿名变为需要 Key；需同步配置 Master（后续）或本地运维；默认禁用/503 可能导致现有未使用接口调用失败，需在变更说明中明确。
3. **TLS 改造影响全局**：启用 Agent HTTPS 会影响所有 Agent 入站接口及 Master/其他调用方配置；需评估通过反代终止 TLS 的部署方案，避免误伤。
4. **可达地址修改影响注册**：`IPAddress` 从监听地址改为对外地址可能改变 Master 现有存储/展示；需确认 Master 使用方式并回归。
5. **内存缓存上限**：若不设上限/TTL 会造成内存增长；不缓存结果/日志避免内存/敏感数据问题；重启丢失为已知限制。
6. **不可复用注册 token / 占位 JWT**：若有人误用现有 `auth_method=jwt` 配置，必须拒绝而非信任占位校验；文档/代码都需明确。

---

## 7. 待确认事项（请拍板）

1. **Task API 能力范围**（**已确认，2027-01-02**）：本轮只保留只读（list/get/status）+ stop/cancel；其余能力**保留路由并返回 `501`，响应 message/error 明确标注“待实现/暂未实现”**，不返回 200 success，不直接删除路由。
2. **轻量内存任务态缓存**（**已确认，2027-01-02：纳入本轮**）：记录最近 running/completed/failed/cancelled、时间、错误摘要，有容量上限/TTL，不存结果/日志；否则 Task API 只能看运行中任务。
3. **入站鉴权方式**（**已确认，2027-01-02**）：使用独立 `Authenticator` 抽象，Phase 1 实现 `APIKeyAuthenticator`；API Key 通过 HTTP 请求头 `X-API-Key` 传递（原始值，无 Bearer 前缀），不复用注册 token，不绑定旧 `middleware.auth` 占位实现；当前不启用 JWT；未来再接入 mTLS/JWT 时 handler 不重写。
4. **未配置入站鉴权时**（**已确认，2027-01-02**）：Task API 统一返回 `503 Service Unavailable`，响应明确提示“未配置入站鉴权”，启动时记录告警；不匿名放行；不采用“不注册路由/隐藏接口”方式。
5. **TLS 方案**（**已确认口径，2027-01-02**）：当前无 CA，不做 mTLS；TLS 可在部署后置，不必与 Task API 首版同时启用；但无 TLS 期间仅允许受信管理网络/必要来源 IP，不可信网络或正式上线前必须启用 HTTPS（Agent 原生 HTTPS 或受信反代终止 TLS 均可）；没有 CA 不影响使用服务器证书做普通 HTTPS。
6. **可达地址配置**（**已确认，2027-01-02**）：新增 `server.advertise_host`，注册 `IPAddress` 使用它而非 `server.host`（默认 `0.0.0.0`）；监听地址与对外可达地址分离；端口继续使用 `server.port`；未配置/监听为 `0.0.0.0` 时的回退与告警规则见 §3.5.1。
7. **result/logs/progress**（**已确认，2027-01-02**）：本轮一律返回 `501`，由 Master 以 Agent 上报/自有存储为准；不新增 Agent 本地结果/日志存储。
8. **Monitor API**（**已确认，2027-01-02：本轮不处理**）：`/monitor/*` 本轮不处理；后续单独评估真实实现或统一 `501` 的方案，不在本轮范围内。
9. **路径/响应**（**已确认，2027-01-02**）：暂时保持现有 `/api/v1/task/...` 路径和 `base.APIResponse` 格式，待 Master 统一接口规范时再讨论重命名/扩展。
10. **未来监控/运维接入方式**（**已确认，2027-01-02**）：优先通过 Master 的聚合接口/只读网关，不直接给每台 Agent 分发凭证；如后续确实需要直连 Agent，使用**独立只读 API Key/scope**（后续实现），不把 Master 控制类凭证给监控工具。Master 入站 Key 具备读 + 控制权限（控制仅限 Agent 已支持的 stop/cancel 等，未实现操作仍 501）。

---

## 8. 参考

- [`Agent注册流程说明.md`](./Agent注册流程说明.md)（Agent→Master 注册 token 与 `GinAgentAuthMiddleware` 说明）
- [`Master-Agent任务拉取与调度优化建议.md`](./Master-Agent任务拉取与调度优化建议.md)（任务拉取/调度问题与建议；与本计划不同通道）
- Agent 代码：
  - [`internal/app/agent/router/task_routes.go`](../../../internal/app/agent/router/task_routes.go)
  - [`internal/handler/task/agent_task.go`](../../../internal/handler/task/agent_task.go)
  - [`internal/service/task/agent_task.go`](../../../internal/service/task/agent_task.go)
  - [`internal/app/agent/middleware/auth.go`](../../../internal/app/agent/middleware/auth.go.bak)
  - [`internal/app/agent/router/router_manager.go`](../../../internal/app/agent/router/router_manager.go)
  - [`internal/app/agent/app.go`](../../../internal/app/agent/app.go)
  - [`internal/model/base/response.go`](../../../internal/model/base/response.go)
  - [`configs/config.yaml`](../../../configs/config.yaml)
- 开发进度：`neoAgent/docs/开发进度.md` §0.11

---

## 9. 实施记录（2027-01-02）

**状态：首轮实现完成，已通过相关测试/静态检查。**

### 9.1 已完成

- 配置：`ServerConfig.AdvertiseHost`（`server.advertise_host`）、入站鉴权配置结构（mode/header/keys/scopes/whitelist_ips/skip_paths；2027-01-02 配置整理后位于 `middleware.inbound_auth`）及 `configs/config.yaml` 示例；
- 鉴权：新增 `internal/app/agent/auth`（`Authenticator`、`APIKeyAuthenticator`、`task:read`/`task:control` scope）；Key 以 SHA-256 摘要内存保存、常量时间比较；仅读取 `X-API-Key`（Header 可配置，默认 `X-API-Key`，不提供 Authorization/JWT 入口）；
- 中间件：新增 `internal/app/agent/middleware/inbound_auth.go`；未配置/非法配置 → 503 + “未配置入站鉴权” + 启动告警；缺/错 Key → 401；scope 不足 → 403；IP 白名单支持单 IP/CIDR/IPv6 且使用 TCP 对端地址（不信任 X-Forwarded-For）；SkipPaths 精确/目录段匹配且 Task 路由不可被跳过；
- 路由：`router_manager.go`、`setup/server.go` 接入入站鉴权（配置来源为 `middleware.inbound_auth`）；`task_routes.go` 全部挂入站鉴权并区分 read/control scope；旧 `middleware.auth` 已停用（文件备份为 `auth.go.bak`）；
- Task API：`list`/`get`/`status` 真实实现（list 支持 status 过滤与分页），`stop`/`cancel` 真实实现（task_id 支持路径参数 `id`/`task_id`、query、JSON body）；其余能力保留路由并返回 501 + “待实现（暂未实现）”；错误码 400/404/409/500；响应统一 `base.APIResponse`；
- 任务态缓存：`AgentTaskService` 增加有界内存缓存（默认最多 256 条、终态 TTL 1h，不保存结果/日志），记录 running/completed/failed/cancelled、开始/结束时间、错误摘要；`processTask` 与 `StopTask` 同步状态；`cancelled` 不被后续失败回调覆盖；不存在任务返回 `ErrTaskNotFound`，非运行态 stop 返回 `ErrTaskNotRunning`；
- 可达地址：新增 `resolveAdvertiseHost`，注册 `IPAddress` 使用 `server.advertise_host`；监听 wildcard 且未配置时自动检测本机非回环地址并告警，检测失败拒绝注册；生产环境拒绝回环地址；
- 测试：新增 auth/middleware/handler/service/router/setup/advertise 单测与 httptest 集成测试；
- 文档：README 配置说明补充 `server.advertise_host` 与 `middleware.inbound_auth`；开发进度 §0.11/§0.13、概要与 Changelog 更新。

### 9.2 本轮明确未做

- TLS 未启用（按已确认约定可后置；未启用 TLS 期间仅允许受信管理网络，正式上线/不可信网络前必须 HTTPS）；
- Monitor API 本轮不处理；
- JWT/mTLS 不启用（只保留未来 Authenticator 扩展点）；
- 任务结果/日志/进度本地存储不实现（返回 501，以 Master 为准）；
- 不修改 Master 代码。

### 9.3 验证记录

- `gofmt`（本次改动文件；旧 `config.go`/`loader.go` 保留原有格式，未做全文件重排）
- `go test -count=1 ./internal/app/agent/... ./internal/handler/task/... ./internal/service/task/... ./internal/config/...`：通过
- `go test -race -count=1 ./internal/app/agent/... ./internal/handler/task/... ./internal/service/task/...`：通过
- `go vet ./internal/app/agent/... ./internal/handler/task/... ./internal/service/task/... ./internal/config/...`：通过
- `go build ./...`：通过；重建 `bin/neoAgent` 成功
- HTTP 集成测试覆盖：未配置配置 503 + “未配置入站鉴权”、缺/错 Key 401、monitor 只读 Key 访问 control 403、master Key 访问 control 200、Task 未实现接口 501 + “待实现”。
- 验收脚本 `scripts/acceptance/test_task_api_auth.sh`（本机/受信环境）：自动准备临时配置与空闲端口，实测 PASS=14 FAIL=0（503/401/403/404/501/200），退出码 0。首轮使用 `NEOAGENT_CONFIG_PATH` 指定临时配置目录；2027-01-02 配置/CLI 整理后已改为 `--config` 指定临时 `config.yaml`（见 §9.4）；不启用 TLS。

### 9.4 配置结构与 CLI 整理（2027-01-02 后续变更）

- 鉴权配置：由顶层 `inbound_auth` 迁至 `middleware.inbound_auth`；删除顶层字段与旧 `middleware.auth`（`auth_method`/`api_key`/`jwt_secret` 等），路由侧经 `setup/server.go` 映射到 `auth.Config`。
- 配置加载：统一为 `config.ConfigLoader` 单一路径；`--config <文件路径>` 精确读取、缺失报错不静默回退；默认 `./configs/config.yaml`；`NEOAGENT_CONFIG_PATH` 兼容；删除隐式 `config.<env>.yaml` fallback 与旧 `loadConfigFileAuto`/`loadFromEnv`/旧校验等死代码；`Config.SourceFile` 记录实际加载路径，启动日志打印但不打印密钥。
- CLI：`--master <完整 URL>` 解析并覆盖 `master.protocol/address/port`（http/https、显式端口、支持 IPv6、拒绝 path/query/fragment/userinfo）；`--token-secret` 映射 `master.token_secret`；移除 `--token`；删除 Root 全局 Viper/重复 `initConfig`；`agent.NewAppWithConfig` 承接已加载并可被 CLI 覆盖的配置。
- 配置样例：重写 `configs/config.yaml`（只保留当前生效字段并对齐结构；`database`/`executor`/`monitor`/`security`/`plugins`/`scan` 继续保留为未来模块；duration 改为 Go 字符串；默认端口统一 8321/8123；`token_secret` 留空）；清理 `.env.example`；删除空 `configs/配置文件.txt`。
- 装配：`server.host` 参与监听绑定；`setup/server.go` 完整映射 `middleware.logging/cors/rate_limit`；`setup/client.go` 使用 `net.JoinHostPort` 构造 Master URL。
- 脚本/文档：验收与一键启动脚本改用 `--config` 并只生成 `middleware.inbound_auth.keys`；README、`docs/api/README.md`、OpenAPI info、开发进度 §0.15 同步。
- 验证：`go test -count=1 ./internal/config ./internal/app/agent/setup ./cmd/agent` 通过；`go test -race -count=1 ./internal/config ./internal/app/agent/... ./internal/handler/task ./internal/service/task ./cmd/agent` 通过；`go vet`（同受影响包）通过；`go build ./...` 通过；重建 `bin/neoAgent`；验收脚本 `PASS=14 FAIL=0`；一键启动脚本 `/health` 200、带 Key list 200、无 Key 401。全量 `go test ./...` 仍有 3 个与本次无关的既有失败（`docs/references/sbscan/grdp/protocol/{pdu,rfb}` 的 vet 报错、SNMP 时序测试），相关路径本次未改动。
- 本轮边界：未启用 TLS/mTLS/JWT；未实现未来模块逻辑；未提交（用户未要求提交）。
