# Master-Agent 任务拉取与调度优化建议

> 版本：**v0.1**（2027-01-01，设计建议·待评审）
> 状态：**分析/建议文档，暂不实现**；供后续 Master/Agent 任务链路开发参考，不改变当前接口与行为。
> 关联文档：`Master与Agent数据传递契约.md`、`Master-Agent扫描类型映射说明.md`、`neoAgent/docs/开发进度.md` §0.10
> 说明：Master 侧接口规范尚未统一定稿，本文出现的字段名、状态名、接口形态均为建议/草案，不是最终契约；实施前以统一规划为准。

---

## 1. 结论摘要

**当前任务下发是 Agent 主动拉取（pull）Master，不是 Master 推送（push）Agent。**

这个方向本身适合 NeoScan 的 Agent 部署场景：Agent 多在内网/NAT 后，Master 通常有固定可达地址；让 Agent 主动发 HTTP 请求，可以避免 Master 反向连接 Agent、无需 Agent 开放入站端口，也便于 Agent 自己控制并发和资源。

**但当前实现还不是最优。** 主要问题不在“pull 这个方向”，而在拉取/领取/执行/回报的协议语义：

1. `FetchTasks` 会返回该 Agent 的历史终态任务（`completed`/`failed`）；
2. 负载统计用“该 Agent 所有任务数”作为当前负载，历史任务会占满并发配额；
3. Agent 对每次拉取到的任务没有 taskID 去重，同一任务可能被重复执行；
4. 没有租约（lease）/超时回收机制，Agent 拉取任务后崩溃可能让任务永久卡在 `running`；
5. 任务领取状态与 Agent 上报状态的状态机不一致；
6. 轮询间隔写死为 5s，没有服务端下发/退避/抖动；
7. 结果只写入 `agent_tasks.output_result`，Master ETL（1b）尚未接通（独立问题，但影响闭环验收）。

**建议：保留 Agent 主动 pull，不改为 Master→Agent 直接 push；先修任务拉取语义与状态机，再补租约/幂等/负载/轮询优化，最后按需考虑 long-poll 或 Agent 主动发起的 gRPC/SSE stream。**

---

## 2. 当前实现现状（As-Is）

### 2.1 完整流程

```text
Agent                                      Master
  │  POST /api/v1/agent/register           │  注册：主机信息、TaskSupport（能力）
  │ ─────────────────────────────────────▶ │
  │  POST /api/v1/agent/heartbeat          │  心跳：默认 30s，携带指标/任务统计
  │ ─────────────────────────────────────▶ │
  │                                        │
  │  GET /api/v1/orchestrator/agent/{id}/tasks
  │ ─────────────────────────────────────▶ │  FetchTasks：
  │ ◀───────────────────────────────────── │   1) 查出该 Agent 的任务
  │                                        │   2) dispatcher 尝试分配 pending 任务
  │                                        │   3) 返回任务列表
  │                                        │
  │  本地执行任务                            │
  │  POST .../tasks/{taskID}/status         │  上报 running / completed / failed + result
  │ ─────────────────────────────────────▶ │  UpdateTaskStatus → 更新 agent_tasks
```

### 2.2 涉及代码

| 侧 | 文件/位置 | 作用 |
|---|---|---|
| Agent | [`internal/pkg/client/http_client.go`](../../../internal/pkg/client/http_client.go) | HTTP Client；`FetchTasks` GET `/api/v1/orchestrator/agent/{agentID}/tasks`；`ReportTaskStatus` POST 状态接口 |
| Agent | [`internal/service/client/master.go`](../../../internal/service/client/master.go) | 注册、心跳、任务轮询器（`StartTaskPoller`）、`ReportTask` |
| Agent | [`internal/service/task/agent_task.go`](../../../internal/service/task/agent_task.go) | `StartWorker` 消费任务；`processTask` 执行并上报 `running`/`completed`/`failed` |
| Agent | [`internal/app/agent/app.go`](../../../internal/app/agent/app.go) | 注册成功后启动心跳与任务 worker；轮询间隔当前写死 5s（含 TODO） |
| Master | [`internal/app/master/router/orchestrator_routers.go`](../../../../neoMaster/internal/app/master/router/orchestrator_routers.go) | Agent 任务接口路由（Agent 鉴权）；GET fetch、POST status |
| Master | [`internal/handler/orchestrator/agent_task.go`](../../../../neoMaster/internal/handler/orchestrator/agent_task.go) | HTTP handler：`FetchTasks` / `UpdateTaskStatus` |
| Master | [`internal/service/orchestrator/core/task_dispatcher/agent_task.go`](../../../../neoMaster/internal/service/orchestrator/core/task_dispatcher/agent_task.go) | `FetchTasks` 服务、状态更新、`AssignTask`（模拟/TODO，当前无调用方） |
| Master | [`internal/service/orchestrator/core/task_dispatcher/dispatcher.go`](../../../../neoMaster/internal/service/orchestrator/core/task_dispatcher/dispatcher.go) | 取 pending、能力匹配、策略检查、CAS `ClaimTask`、分配 |
| Master | [`internal/repo/mysql/orchestrator/agent_task.go`](../../../../neoMaster/internal/repo/mysql/orchestrator/agent_task.go) | 任务查询、`GetTasksByAgentID`、`ClaimTask`、`RetryTask`、`UpdateTaskResult` |

### 2.3 当前关键行为

- Agent 注册成功后：
  - `StartHeartbeat` 周期发送心跳（默认 30s，可配置）；
  - `StartWorker` 启动任务轮询，当前间隔 `5s`（`internal/app/agent/app.go` 中有 TODO：应从 Master 获取或配置）。
- Agent 每次 `GET .../tasks`：
  - Master `FetchTasks` 先调用 `GetTasksByAgentID` 查询该 Agent 的任务；
  - 再调用 `dispatcher.Dispatch(ctx, agent, len(tasks))` 尝试领取新任务；
  - 最后返回“已有任务 + 新领取任务”。
- `dispatcher.Dispatch`：
  - 用 `currentLoad >= maxConcurrency` 判断是否满载（默认 `maxConcurrency = 5`）；
  - 从 `pending` 任务中取任务，按 Agent 能力/Tags/策略过滤；
  - `ClaimTask` 使用 `UPDATE ... WHERE task_id=? AND status='pending'` 的 CAS，将任务置为 `running` 并写入 `agent_id`。
- Agent 收到任务列表后，对每个任务 `go processTask`：
  1. 上报 `running`；
  2. 翻译成 Core Task，经 `RunnerManager.Execute` 执行；
  3. 成功上报 `completed` + 结果 JSON；失败上报 `failed` + 错误信息。
- Master `UpdateTaskStatus`：
  - 状态机当前承认 `assigned → running/failed`、`running → completed/failed`、`* → cancelled` 等；
  - `completed` 写入 `agent_tasks.output_result`；
  - `failed` 且 `retry_count < max_retries` 时通过 `RetryTask` 重置为 `pending`（清空 `agent_id`/时间）。

---

## 3. 当前实现的问题

> 以下为代码现状分析，优先级建议见 §5；修复前需补充测试确认边界行为。

### 3.1 P0：Fetch 返回历史终态任务

`GetTasksByAgentID` 当前只按 `agent_id` 查询，**没有按状态过滤**：

```go
Where("agent_id = ?", agentID).Find(&tasks)
```

因此：

- 已经 `completed`/`failed` 的历史任务会继续出现在 `FetchTasks` 响应中；
- 只要 Agent 持续运行，该 Agent 历史任务会不断累积返回；
- Agent 没有按任务 ID 去重，可能反复执行同一任务（见 §3.3）；
- 任务列表无限增长，响应体和解析成本上升。

### 3.2 P0：负载统计包含历史任务，导致配额被占满

`FetchTasks` 直接使用：

```go
tasks,_ := taskRepo.GetTasksByAgentID(...)
newTasks, _ := dispatcher.Dispatch(ctx, agent, len(tasks))
```

`len(tasks)` 包含 `completed`/`failed` 历史任务，而 `dispatcher.Dispatch` 又把它当 `currentLoad` 与 `maxConcurrency` 比较。结果是：

- 历史任务数量达到 `maxConcurrency`（默认 5）后，Agent 会被误判为满载；
- 即使 Agent 当前没有活跃任务，也无法再领取新任务；
- 问题随历史任务积累逐渐暴露，属于会阻断调度的实际 bug。

### 3.3 P0：Agent 端缺少 taskID 去重

`StartWorker` 对每次拉取的任务逐个 `go processTask`；`processTask` 只用 `runningTasks` map 保存 cancel 函数，没有：

- “该 taskID 正在执行/已完成/已上报”的判断；
- 已完成任务 ID 的记录；
- 对重复投递的幂等处理。

因此同一批历史/活跃任务每次轮询都可能被重新执行。对扫描类任务而言，可能造成重复扫描、重复请求目标、重复结果上报，增加资源和目标侧压力。

### 3.4 P0：状态机与 ClaimTask 不一致

- `ClaimTask` 在 Master 领取任务时直接把状态置为 **`running`**；
- Agent 随后上报的第一个状态是 **`running`**；
- Master `UpdateTaskStatus` 对 `currentStatus == "running"` 只允许 `completed` / `failed`，因此按当前代码会返回 `invalid transition from running to running`；
- Agent 对上报错误通常只记录日志后继续执行，于是“running 状态上报失败、最终 completed 可成功”的状态数据不完整。

需要统一一个清晰状态机：任务什么时候从 `pending` 变成 `assigned/leased`，什么时候变成 `running`，由 Agent 的哪个回报触发。

### 3.5 P0/P1：没有租约与超时回收

当前没有 `lease_id`、`lease_until`、心跳续租或超时回收：

- Agent 领取任务后崩溃/失联 → 任务一直停在 `running` 或已分配状态，无法自动重派；
- Master 无法区分“Agent 正在执行”和“Agent 已死”；
- 重试逻辑只在 Agent 明确上报 `failed` 时触发，无法覆盖“Agent 没上报”的情况；
- 若简单重派而不做 fencing（防止旧 Agent 迟到的结果覆盖新执行），可能出现结果错乱。

### 3.6 P1：轮询间隔写死，无自适应

- Agent 任务轮询是写死的 5s；
- Master 无法给 Agent 下发下次轮询间隔，也无法根据队列/负载调整；
- 没有抖动（jitter）与空闲退避；
- 空闲 Agent 持续轮询，规模化后增加 Master 请求与数据库查询压力；
- 心跳 30s 与任务轮询 5s 分离；心跳里的“当前负载”也没有用于精确的并发控制（Master 的并发判断由 FetchTasks 自行计算，见 §3.2）。

### 3.7 P1/P2：结果闭环未完成（独立于调度，但影响验收）

- Agent `completed` 结果目前存到 `agent_tasks.output_result`；
- Master `ResultIngestor.SubmitResult` 仍无生产调用方，`StageResult` 无生产构造链路；
- 相关 ETL mapper/资产表仍待 1b 接线；
- 因此即使任务被正确拉取、执行、上报，结果也未进入资产表。

### 3.8 其他观察

- Master `AssignTask` 仍是“模拟下发任务”的 TODO 方法且当前没有调用方；实际任务分配完全发生在 `FetchTasks` 内部调用 `dispatcher.Dispatch`。后续应清理/合并，避免误解为还有 Master→Agent 推送路径。
- Master 的 `/api/v1/agent/:id/tasks` 等“Master→Agent 任务”路由已被注释或占位，当前真实任务接口是 `/api/v1/orchestrator/agent/...`；Agent 的任务接口使用 Agent 鉴权中间件。

---

## 4. 建议的目标设计

### 4.1 方向选择：继续 Agent 主动 pull

**保留 Agent 主动发 HTTP 请求拉取任务的模型**，不要默认改成 Master 主动连 Agent 推送：

- Agent 在内网/NAT 后：只出站即可，不需要暴露入站端口；
- 需要实时控制时也优先用 **Agent 主动发起的长连接**（long-poll / SSE / WebSocket / gRPC stream），而不是 Master 直连 Agent；
- Master 专注调度、能力匹配、策略、状态和结果存储；Agent 专注执行与回报。

### 4.2 推荐任务状态机

建议把“领取/租约”与“执行”分开，明确状态（命名待评审）：

```text
pending
   │  Master 按能力/策略选中，创建租约
   ▼
assigned / leased（lease_id, lease_until, assigned_at）
   │  Agent 确认开始执行并携带 lease_id 上报
   ▼
running（started_at；租约可续）
   ├─ completed
   ├─ failed（失败重试需有退避/次数上限）
   └─ cancelled
```

- `assigned/leased` 与 `running` 的区别是：“Master 已把任务交给 Agent” vs “Agent 已确认开始执行”；
- 租约到期或 Agent 失联：
  - Master 将任务重新放回 `pending`（或其他可重试状态）；
  - 若达到最大重试次数则 `failed`；
  - 旧 Agent 迟到的上报必须被拒绝或幂等处理（用 `lease_id`/fencing token 区分旧租约）。

> 如果暂不想改动现有状态表，也应至少保证：Claim 后状态 = `assigned`（或 Agent 首次 ack 前保持 `pending`），Agent 上报 `running` 合法；并补租约字段，不能停留在当前 `ClaimTask` 直接 `running` 与只认 `assigned→running` 的矛盾。

### 4.3 拉取（Fetch）语义

建议 `FetchTasks` 返回的内容：

- 本次新领取/建立租约的 pending 任务（受 Agent 并发额度限制）；
- 租约过期、需要重新投递的任务（带新 `lease_id`）；
- **不包含**该 Agent 的 `completed`/`failed`/`cancelled` 历史任务；
- 已经处于 `running` 且尚未过期的任务，正常情况下不应在每次轮询中再次返回执行；如果为了一致性需要返回，应由 Agent 根据 taskID/lease_id 去重或仅用作状态对账，不作为新执行指令。

同时要求：

- Fetch 响应体有明确上限（batch limit），避免一次返回无限多任务；
- 历史任务查询走专门的历史/状态接口，不混入任务拉取接口；
- 返回的任务必须携带足够的执行上下文（task_id、类型、参数、目标、超时等，以统一 Master 契约为准）。

### 4.4 并发与负载计算

- Master 统计 Agent 当前负载时只统计 **活跃任务**（`assigned/leased` + `running`），不包含终态历史；
- `maxConcurrency` 仍由 Master 控制（或由 Master 配置）；
- 可选：Agent 在 fetch 请求/心跳中上报 `available_slots` 或容量信息，Master 取“配置上限”和“Agent 可用槽位”的较小值；
- Agent 本地也按自身并发能力限制执行数，不一次把所有任务无限并发启动。

### 4.5 租约、确认与幂等

- Master 领取任务时生成 `lease_id` 和 `lease_until`；
- Agent 开始执行时上报 `running`（带 `lease_id`）；
- 租约续期：可通过状态上报、心跳或专门续租接口（具体走哪条由统一契约决定）；
- 超时扫描：Master 后台定期将过期租约释放回 `pending`（重试需计数与退避）；
- 状态/结果上报按 `task_id + lease_id` 幂等：
  - 重复的 `completed`/`failed` 不应产生二次副作用；
  - 旧租约的迟到上报不能覆盖新租约执行结果；
- 失败重试要区分“明确失败”和“失联超时”，采用退避（例如指数退避），避免立即重排导致循环。

### 4.6 轮询策略

**短期（推荐先做）**：

- 轮询间隔可配置（不再硬编码 5s），并加随机抖动；
- 空闲时退避（例如 5s → 10s → 30s），有任务/队列活跃时恢复；
- 可让 Master 在 Fetch 响应中返回 `next_poll_after`（建议字段，最终名称待契约），由 Agent 遵循；
- 对扫描任务而言 5s 级延迟通常可接受，不必为了低延迟马上引入长连接。

**中长期（按规模和实时性需要）**：

- long-poll：Agent 发起请求，Master 在无任务时挂起一小段时间/等待队列通知，有任务或超时返回；
- 或 Agent 主动发起的 gRPC bidirectional stream / SSE/WebSocket；
- 任何方案都保持“Agent 建立连接、Master 不反向连接 Agent”的部署优势；
- 引入前需评估连接数、代理/网关超时、重连抖动、断线期间任务补偿。

### 4.7 安全与可观测性

- Agent 只能拉取/回报自己的任务：`agentID` 来自认证身份，必须与路径/Token 绑定，不能伪造其他 Agent；
- 任务参数、目标策略在 Master 分配时仍要经过能力匹配和授权 scope 校验；
- 状态上报和结果上报必须验证任务归属与租约有效性；
- 建议补充指标：
  - 每 Agent 轮询次数/空轮询率/延迟；
  - pending→assigned→running 的等待时长；
  - 租约过期数、重试次数、重复投递/重复执行次数；
  - 每 Agent 活跃任务数与 `maxConcurrency` 使用率；
- 日志记录 taskID/agentID/leaseID 与状态转移，便于排查重复执行和卡死。

---

## 5. 分阶段实施建议（后续开发参考，暂不启动）

### Phase 1：P0 语义修复（优先）

1. Fetch 只返回该 Agent 的非终态任务（至少排除 `completed`/`failed`；`cancelled` 也按终态处理）；
2. `currentLoad` 只统计活跃任务（`assigned`/`running`）或引入正确的活跃任务计数查询；
3. Agent 按 taskID 去重：正在执行/已完成任务不重复执行；
4. 统一状态机：明确 Claim 后是 `assigned` 还是 `running`，让 Agent 的 `running` 上报合法；
5. 补测试：
   - repo：终态任务不进入 Fetch；
   - service：历史任务不计入负载；达到 maxConcurrency 时不再派发；CAS 并发领取只有一个成功；
   - Agent：同一任务重复投递只执行一次；状态/结果上报正确；
   - 手工/集成：连续多轮拉取不重复执行、不返回旧任务。

### Phase 2：P1 租约与幂等

1. 数据模型加租约字段（lease_id、lease_until 等）及数据库迁移；
2. 实现租约续期、超时回收、重试退避；
3. 状态/结果上报幂等，旧租约 fencing；
4. 补 Agent 崩溃/失联后任务回收测试、重复结果上报测试。

### Phase 3：P1 轮询与容量优化

1. 轮询间隔可配置 + jitter + 空闲退避；
2. Master 可返回下次轮询建议（字段名待契约）或容量约束；
3. Agent 可用槽位/容量上报；
4. 观测指标与告警。

### Phase 4：P2 实时化（按需）

- 评估 long-poll 或 Agent-initiated gRPC/SSE stream；先做压测与网关兼容性验证，不为低延迟提前过度设计。

### 与 1b ETL 的关系

- 任务协议修复不依赖 Master ETL 完成，可独立推进；
- 但“扫描结果进入资产表”的端到端验收仍需 1b（`StageResult` 构造、`ResultIngestor.SubmitResult` 调用、ETL mapper/资产表），二者是不同环节，建议在任务拉取修复后继续推进。

---

## 6. 涉及代码与测试清单（后续实现时核对）

- Master：
  - `internal/repo/mysql/orchestrator/agent_task.go`：`GetTasksByAgentID`、`ClaimTask`、`RetryTask`、`UpdateTaskResult`
  - `internal/service/orchestrator/core/task_dispatcher/agent_task.go`：`FetchTasks`、`UpdateTaskStatus`、`AssignTask`（清理模拟实现）
  - `internal/service/orchestrator/core/task_dispatcher/dispatcher.go`：负载检查、pending 查询、CAS 分配
  - `internal/handler/orchestrator/agent_task.go`、`internal/app/master/router/orchestrator_routers.go`
  - 任务模型/迁移：状态、租约字段
- Agent：
  - `internal/service/task/agent_task.go`：`StartWorker`、`processTask`、taskID 去重、状态上报
  - `internal/service/client/master.go`：任务轮询间隔、上报重试
  - `internal/app/agent/app.go`：轮询间隔配置接入
  - HTTP Client/模型：与 Master 契约对应的字段
- 测试建议：
  - Master：repo/service/handler 单测；多 Agent 并发 CAS；负载计算；状态机合法/非法转换；租约过期回收；重试退避；
  - Agent：重复任务投递去重；取消/超时；上报失败重试（不重复执行已有结果）；`-race`；
  - 集成：注册→心跳→Fetch→执行→上报完整流程；Agent 重启/断网恢复；Master 重启后状态一致。

---

## 7. 待评审问题

1. 是否确认**继续 Agent 主动 pull**、不改为 Master 主动 push？（本文建议：确认）
2. 状态命名与迁移：是否引入 `assigned/leased` 与 `running` 分离？`ClaimTask` 后应处于什么状态？
3. 租约时长、续租方式（心跳续租还是状态上报续租）、过期回收/重试退避策略？
4. 已处于 `running` 的任务是否需要在 Fetch 响应中返回做对账？Agent 重启后如何恢复未完成任务？
5. 是否需要 Agent 上报 `available_slots`/容量？Master 的 `maxConcurrency` 是否按 Agent 能力动态配置？
6. 轮询间隔是否由 Master 下发？短期是否保持轮询，长期是否上 long-poll/gRPC stream？
7. 失败重试如何区分瞬时失败与永久失败？最大重试次数和退避策略？
8. Master 接口字段/路径（`next_poll_after`、`lease_id` 等）需在 Master 接口统一规划中最终确定；当前不得写死。
9. 结果闭环（1b ETL）与本任务协议修复的排期关系。

---

## 8. 参考

- 当前 Agent 注册/心跳/任务流程：`neoAgent/internal/service/client/master.go`、`neoAgent/internal/service/task/agent_task.go`、`neoAgent/internal/pkg/client/http_client.go`
- 当前 Master 任务接口与分发：`neoMaster/internal/app/master/router/orchestrator_routers.go`、`neoMaster/internal/handler/orchestrator/agent_task.go`、`neoMaster/internal/service/orchestrator/core/task_dispatcher/agent_task.go`、`neoMaster/internal/repo/mysql/orchestrator/agent_task.go`
- [`Master与Agent数据传递契约.md`](./Master与Agent数据传递契约.md)
- [`Master-Agent扫描类型映射说明.md`](./Master-Agent扫描类型映射说明.md)
- [`开发进度.md`](../../开发进度.md) §0.10
