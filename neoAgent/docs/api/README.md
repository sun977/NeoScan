# Agent Task API 调试与验收说明

> 更新：2027-01-02
> OpenAPI：[`AgentTaskAPI.openapi.yaml`](./AgentTaskAPI.openapi.yaml)
> 实现计划与决策：[`../核心设计/与Master通信规范/Agent任务状态API与入站鉴权实施计划.md`](../核心设计/与Master通信规范/Agent任务状态API与入站鉴权实施计划.md)

本文说明如何启动 Agent、用 Postman 调试入站 Task API，以及如何执行自动化验收与排查常见问题。

---

## 1. 相关文件与脚本

| 文件 | 用途 |
|---|---|
| [`AgentTaskAPI.openapi.yaml`](./AgentTaskAPI.openapi.yaml) | OpenAPI 3.0.3，Postman 可直接导入 |
| [`scripts/dev/start_agent_for_postman.sh`](../../scripts/dev/start_agent_for_postman.sh) | 一键启动本地调试用 Agent（临时配置、固定调试 Key、无 Master 依赖） |
| [`scripts/acceptance/test_task_api_auth.sh`](../../scripts/acceptance/test_task_api_auth.sh) | 自动验收脚本：启动 Agent、逐一发包、校验状态码/响应体、清理 |
| [`configs/config.yaml`](../../configs/config.yaml) | 默认配置示例；`middleware.inbound_auth.keys` 默认为空 |
| `bin/neoAgent` | 编译产物（不在版本控制中，可按需重建） |

构建二进制：

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
CGO_ENABLED=0 go build -o bin/neoAgent ./cmd/agent
```

---

## 2. 启动 Agent

Task API 是 Agent 进程的入站 HTTP 接口，**必须先启动 Agent**，Postman/curl 才能访问。

### 2.1 一键启动（本地 Postman 调试，推荐）

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
./scripts/dev/start_agent_for_postman.sh
```

默认行为：

- Base URL：`http://127.0.0.1:8321`
- 入站 API Key：`1234567890`（请求头 `X-API-Key`）
- scope：`task:read` + `task:control`
- 临时配置写在临时目录，不改仓库 `configs/config.yaml`；
- `agent.auto_register=false`，不连 Master，不依赖 MySQL/Redis；
- 等待 `/health` 就绪后打印地址、Key 和示例 curl；
- 前台保持运行，`Ctrl+C` 停止并清理临时目录；
- 若 `bin/neoAgent` 不存在或 Go 源码比二进制新，会自动构建；也可用 `--rebuild` 强制构建。

可选：

```bash
# 换端口（同时记得修改 Postman 的 Server URL）
PORT=8322 ./scripts/dev/start_agent_for_postman.sh

# 强制重建
./scripts/dev/start_agent_for_postman.sh --rebuild

# 使用指定二进制
NEOAGENT_BIN=/path/to/neoAgent ./scripts/dev/start_agent_for_postman.sh
```

> `1234567890` 是**弱测试 Key**，只用于本机调试，不能用于生产，也不要提交到任何共享配置。
> 当前 Agent HTTP 服务按 `server.host` + `server.port` 绑定，且本轮未启用 TLS；请仅在本机/受信网络使用，不要把端口暴露到不可信网络。

### 2.2 手工启动（自定义配置）

`server` 子命令现在真正使用 `--config`：值是**配置文件路径**，文件不存在会直接报错，不会静默回退。

**纯命令使用默认配置：**

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
# 先编辑 ./configs/config.yaml，填入 middleware.inbound_auth.keys（见下方示例）
./bin/neoAgent server
```

这会从当前目录的 `configs/config.yaml` 读取配置；如果当前目录不是 neoAgent 根目录，需要先 `cd` 到该目录，或者显式指定文件。

**显式指定配置文件：**

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
./bin/neoAgent server --config /tmp/neoagent-debug/config.yaml
```

**使用兼容的 `NEOAGENT_CONFIG_PATH` 目录：**

```bash
mkdir -p /tmp/neoagent-debug
cp configs/config.yaml /tmp/neoagent-debug/config.yaml
# 编辑 /tmp/neoagent-debug/config.yaml（见下方示例）
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
NEOAGENT_CONFIG_PATH=/tmp/neoagent-debug ./bin/neoAgent server
```

配置文件选择优先级：`--config <文件>` > `NEOAGENT_CONFIG_PATH=<目录>` > 默认 `./configs/config.yaml`。使用 `NEOAGENT_CONFIG_PATH` 时推荐指向目录，目录内文件名固定为 `config.yaml`。

**CLI 覆盖（优先级高于环境变量和配置文件）：**

```bash
./bin/neoAgent server --config /tmp/neoagent-debug/config.yaml \
  --master http://10.0.0.1:8123 \
  --token-secret "<Agent→Master 注册密钥>"
```

- `--master` 只接受完整 URL：`http://host:port` 或 `https://host:port`；必须显式端口，支持 IPv6（`http://[::1]:8123`），不接受 path/query/fragment/userinfo；
- `--token-secret` 映射 `master.token_secret`，**不是** Task API 的 `X-API-Key`；
- 旧 `--token` 已移除。

配置至少需要（其余未写字段使用内置默认值）：

```yaml
server:
  host: "127.0.0.1"
  advertise_host: "127.0.0.1"   # 注册上报给 Master 的可达地址；本地调试不影响 Task API
  port: 8321

agent:
  id: "neoagent-001"
  auto_register: false         # 只调试 Task API 时建议关闭，避免后台重试连接 Master

database:                      # 未来模块；当前校验仍要求 type 非空（内置默认 mysql）
  type: "sqlite"

master:                        # 当前校验仍要求 address 非空（内置默认 localhost）
  address: "localhost"
  port: 8123
  protocol: "http"

middleware:
  inbound_auth:
    mode: "api_key"              # 当前仅支持 api_key
    header: "X-API-Key"
    keys:
      - id: "master"
        key: "<独立入站密钥，勿提交真实值>"
        scopes: ["task:read", "task:control"]
      - id: "monitor"
        key: "<只读入站密钥，勿提交真实值>"
        scopes: ["task:read"]
    whitelist_ips: []            # 可选；支持单 IP / CIDR / IPv6；为空表示不按来源 IP 限制
    skip_paths: []               # 可选；Task 路径不会被跳过
```

启动成功后：

```bash
curl http://127.0.0.1:8321/health
```

应返回 `status: healthy`。

> `--config` 是文件路径，不是目录；例如 `./bin/neoAgent server --config /tmp/xxx/config.yaml`。
> Agent 注册上报给 Master 的 `IPAddress` 使用 `server.advertise_host`，不要把它和监听地址 `server.host` 混用；未配置且监听 wildcard 时会自动检测本机地址并告警，检测失败会拒绝注册。

---

## 3. Postman 调试

1. Postman → **Import** → 选择 [`AgentTaskAPI.openapi.yaml`](./AgentTaskAPI.openapi.yaml)；
2. 导入后可看到分组：
   - `Task Read`：`list` / `get` / `status`
   - `Task Control`：`stop` / `cancel`
   - `Task Unimplemented`：未实现接口（501）
   - `Health`：无需鉴权
3. 配置鉴权：
   - 类型：**API Key**
   - Key：`X-API-Key`
   - Value：与 Agent `middleware.inbound_auth.keys` 中对应的 Key 一致
   - Add to：**Header**
4. 默认 Server URL：`http://127.0.0.1:8321`，按实际端口修改；
5. 使用一键脚本时，把 Value 填成 `1234567890` 即可。

鉴权与 scope：

- `task:read`：允许 `GET` 只读接口；
- `task:control`：允许 `POST stop` / `cancel`；Master 控制 Key 通常同时拥有 `task:read` + `task:control`；
- 只读监控 Key 只配 `task:read`，调用控制接口会得到 `403`；
- 只接受 `X-API-Key`；`Authorization: Bearer` 不是本阶段的入站入口。

快速验证：

```bash
# 无 Key → 401
curl -i http://127.0.0.1:8321/api/v1/task/list

# 正确 Key（一键脚本默认 Key）→ 200
curl -i -H 'X-API-Key: 1234567890' http://127.0.0.1:8321/api/v1/task/list
```

---

## 4. 自动化验收脚本

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
./scripts/acceptance/test_task_api_auth.sh
```

可选：

```bash
./scripts/acceptance/test_task_api_auth.sh --rebuild
NEOAGENT_BIN=/path/to/neoAgent ./scripts/acceptance/test_task_api_auth.sh
```

脚本会：

- 自动创建临时配置、空闲端口、临时运行目录；
- 禁用 `agent.auto_register`，不依赖 Master/MySQL/Redis；
- 启动 Agent 并等待 `/health`；
- 逐步打印 **测试目的、预期、实际请求（方法/URL/请求头/请求体）与实际响应（状态码/响应体）**；
- 校验 `503 / 401 / 403 / 404 / 501 / 200`；
- 退出时停止 Agent 并清理临时文件。

最近一次本地结果：`PASS=14 FAIL=0`，退出码 `0`。

脚本不启用 TLS，不测试真实 Master 下发任务；`stop`/`cancel` 成功停止运行中任务的路径由 Go 服务层单测覆盖。

---

## 5. 当前接口实现状态

**已实现：**

- `GET /api/v1/task/list`
- `GET /api/v1/task/{id}`
- `GET /api/v1/task/{id}/status`
- `POST /api/v1/task/stop`
- `POST /api/v1/task/cancel`

**未实现（保留路由，统一返回 `501` + `待实现（暂未实现）`）：**

- `POST /api/v1/task/create`、`/start`、`/pause`、`/resume`
- `GET /api/v1/task/{id}/progress`、`/result`、`/logs`
- `PUT /api/v1/task/{id}/config`、`/priority`
- `GET /api/v1/task/queue`、`/stats`、`/metrics`
- `POST /api/v1/task/queue/clear`

**这些 501 接口不都计划实现：**

- `create/start/pause/resume`、`config/priority`、`queue`、`stats/metrics` 当前不符合 Agent 定位或没有底层能力，建议长期保持不支持/后续评估移除；
- `result/logs` 需要 Agent 本地存储设计，暂不做（Master 以 Agent 上报的数据为主）；
- `progress` 需要各扫描器先提供真实进度，暂不做。

---

## 6. 状态码说明

| HTTP | 含义 |
|---|---|
| 200 | 请求成功（如任务列表查询、已发送停止/取消信号） |
| 400 | 参数错误（如 stop/cancel 未提供 `task_id`） |
| 401 | 未携带或错误 `X-API-Key`（含仅使用 Authorization: Bearer 的情况） |
| 403 | API Key 缺少所需 scope，或来源 IP 不在白名单 |
| 404 | 任务不存在、已过期或不在当前 Agent 内存任务态缓存中 |
| 409 | 任务存在但不在运行中，不能 stop/cancel |
| 500 | Agent 内部错误 |
| 501 | 接口本轮未实现（响应 message 标注“待实现（暂未实现）”） |
| 503 | 未配置入站鉴权（message：未配置入站鉴权） |

统一响应格式：`{"code":..., "status":"success|failed", "message":"...", "data":..., "error":"..."}`。

---

## 7. 常见问题

**始终返回 503 “未配置入站鉴权”**

- 配置中 `middleware.inbound_auth.keys` 为空/未配置；
- 使用 `NEOAGENT_CONFIG_PATH` 时，目录中没有名为 `config.yaml` 的文件；
- `--config` 指向的文件不是实际要用的配置；
- 请查看 Agent 启动日志中的“Agent 入站鉴权未配置或配置非法”告警。

**启动后 401**

- 没有带 `X-API-Key`，或 Key 与配置不匹配；
- 用了 `Authorization: Bearer`（本阶段不接受该入口）；
- 检查是否连到了旧进程/旧配置。

**403**

- 只读 Key 调用了 `stop/cancel` 等控制接口（缺 `task:control`）；
- 配置了 `whitelist_ips` 但客户端来源 IP 不在白名单（服务端只看 TCP 对端地址，不信任 X-Forwarded-For）。

**查不到刚完成的任务 / 404**

- Agent 任务态只存在于当前进程的有限内存中（默认最多 256 条、终态 TTL 1h）；重启后丢失；
- 历史状态/结果以 Master 自己落库的数据为准。

**501**

- 功能本轮未实现，属预期行为；`message` 会明确标注“待实现（暂未实现）”。

**端口被占用**

```bash
PORT=8322 ./scripts/dev/start_agent_for_postman.sh
```

同时修改 Postman/curl 的端口。

**`--config` 报错**

- `--config` 是文件路径而不是目录；显式指定的文件不存在或无法读取时直接启动失败；
- 确认 shell 中未设置会覆盖目标值的 `NEOAGENT_*` 环境变量（CLI 覆盖优先于环境变量，但环境变量优先于配置文件）；
- `--master` 必须是带显式端口的完整 URL，例如 `http://127.0.0.1:8123`。

**连不上 Master / 一直重试注册**

- 只调试 Task API 时配置 `agent.auto_register: false`（一键脚本已设置）；
- 需要注册 Master 时再配置 Master 地址与认证，并确认 `server.advertise_host` 可达。

---

## 8. 安全与上线注意

1. 一键脚本的 Key `1234567890` 只用于本地调试，**生产必须换成长随机 Key** 并定期轮换；
2. 当前未启用 TLS/mTLS，Task API 仅应在受信管理网络使用；不要在公网明文暴露；
3. 正式上线/对不可信网络开放前，必须启用 HTTPS（Agent 原生 HTTPS 或受信反代终止 TLS）；mTLS/JWT 留后续；
4. 入站 Key 与 Agent→Master 的注册密钥 `master.token_secret` 完全独立，不要混用；
5. 本地调试时把 `server.host` 设为 `127.0.0.1`；部署到管理网络时仍须用防火墙/网络限制访问范围，且上线前补齐 TLS；
6. 只给监控/运维只读 Key（`task:read`），不要给它们控制 Key；
7. 不要把真实密钥写入 `configs/config.yaml`、脚本或提交历史。
