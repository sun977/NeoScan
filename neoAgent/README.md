# NeoAgent

NeoAgent 是 NeoScan 分布式扫描系统的 Agent 节点，负责执行具体的扫描任务、插件管理和系统监控。Agent 节点通过 http 与 Master 节点通信，接收任务分发并上报执行结果。

Agent 运行模式有两种：
- **集群模式**: Master 节点负责任务分配、结果上报、任务管理，Agent 节点只负责执行任务。
  - 支持加入集群，接受Master管理，负责执行分配的扫描任务
- 单机模式：Agent 充当扫描器，执行任务并返回结果（人工命令行操作 Agent）。
  - 命令行操作，支持多种扫描模式（资产扫描、Web扫描、POC漏洞扫描、目录扫描、域名扫描、弱口令扫描、代理扫描）
  - 支持自定义扫描参数，如端口范围、深度等
  - 支持多线程批量扫描，多个目标同时扫描

## 核心特性

- **多模块扫描**: 支持资产扫描、Web扫描、POC漏洞扫描、目录扫描、域名扫描、弱口令扫描、代理扫描
- **病毒查杀**: 基于 YARA 引擎的恶意软件检测和隔离处理
- **插件系统**: 支持 Shell、文件管理、系统监控等插件的热插拔和安全执行
- **智能调度**: 自动负载均衡，任务优先级管理，资源限制控制
- **实时通信**: 基于 gRPC 的高性能通信，WebSocket 实时状态推送
- **安全机制**: JWT 认证，TLS 加密，插件沙箱执行，命令白名单

## 技术栈

- **核心框架**: Go 1.22+, Gin (HTTP服务)
- **数据存储**: SQLite (本地数据)
- **扫描工具**: Nmap, Masscan, Nuclei, HTTPx,YARA
- **配置管理**: YAML + 环境变量
- **容器化**: Docker + Docker Compose

## 目录结构

```
neoAgent/
├── cmd/                    # 应用入口
│   └── agent/
│       └── main.go        # Agent主程序
├── internal/              # 内部代码
│   ├── app/              # 应用初始化
│   ├── config/           # 配置管理
│   ├── handler/          # HTTP处理器
│   ├── service/          # 业务服务
│   ├── executor/         # 扫描执行器
│   ├── plugin/           # 插件系统
│   ├── model/            # 数据模型
│   ├── repo/             # 数据访问层
│   └── pkg/              # 公共包
├── configs/              # 配置文件
│   ├── config.yaml       # 默认配置
│   └── nuclei/           # Nuclei模板
├── docker/               # Docker配置
│   ├── Dockerfile        # 生产环境镜像
│   ├── Dockerfile.dev    # 开发环境镜像
│   ├── docker-compose.yaml      # 生产环境编排
│   └── docker-compose.dev.yaml  # 开发环境编排
├── tools/                # 扫描工具
│   ├── nmap/            # Nmap工具
│   ├── masscan/         # Masscan工具
│   ├── nuclei/          # Nuclei工具
│   └── yara/            # YARA规则
├── data/                 # 数据目录
├── logs/                 # 日志目录
├── work/                 # 工作目录
├── temp/                 # 临时目录
├── .env.example         # 环境变量示例
├── .air.toml            # 热重载配置
├── Makefile             # 构建脚本
└── README.md            # 说明文档
```

## 快速开始

### 环境要求

- Go 1.25+
- Docker & Docker Compose (可选)
- Redis 6.0+ (开发环境可选)

### 本地开发

1. **克隆项目**
```bash
git clone <repository-url>
cd NeoScan/neoAgent
```

2. **安装依赖**
```bash
make deps
```

3. **准备配置**
```bash
# 编辑默认配置；本地调试 Task API 时填写 middleware.inbound_auth.keys
# 真实密钥不要提交到仓库
vim configs/config.yaml
```

4. **构建并启动**
```bash
CGO_ENABLED=0 go build -o bin/neoAgent ./cmd/agent

# 使用默认配置 ./configs/config.yaml
./bin/neoAgent server

# 或显式指定配置文件
./bin/neoAgent server --config /path/to/config.yaml
```

只调试 Task API 时也可以直接使用一键脚本（临时配置、固定本地调试 Key、不依赖 Master）：

```bash
./scripts/dev/start_agent_for_postman.sh
```

### Docker 部署

#### 开发环境
```bash
# 启动开发环境
make docker-dev

# 查看日志
docker-compose -f docker/docker-compose.dev.yaml logs -f
```

#### 生产环境
```bash
# 构建并启动
make docker-run

# 查看状态
docker-compose -f docker/docker-compose.yaml ps
```

## 配置说明

### 配置文件与优先级

配置文件选择优先级（高 → 低）：

1. `--config <文件路径>`：精确读取指定文件，文件不存在或读取失败直接报错，不回退；
2. `NEOAGENT_CONFIG_PATH=<目录>`：兼容现有脚本，固定读取目录内 `config.yaml`；
3. 默认：`./configs/config.yaml`。

默认不再隐式尝试 `config.<环境>.yaml`；环境专用配置文件请通过 `--config` 显式指定。

配置值覆盖优先级（高 → 低）：

1. CLI：`--master`、`--token-secret`
2. 环境变量：`NEOAGENT_*`
3. 选中的配置文件
4. 内置默认值

启动成功后日志会打印实际加载的配置路径（`Loaded config: ...`），不会打印 token 或 API Key。

### server 子命令与 CLI 参数

```bash
# 默认读取 ./configs/config.yaml
./bin/neoAgent server

# 显式指定配置文件（--config 是文件路径）
./bin/neoAgent server --config /tmp/neoagent-debug/config.yaml

# 用完整 URL 覆盖 Master 的 protocol/address/port
./bin/neoAgent server --master http://10.0.0.1:8123

# 覆盖 Agent→Master 注册密钥（对应 master.token_secret）
./bin/neoAgent server \
  --master https://master.example.com:8443 \
  --token-secret "$MASTER_TOKEN_SECRET"
```

| 参数 | 作用 |
|---|---|
| `--config <file>` | 选择配置文件（文件路径）；不存在即报错 |
| `--master <url>` | 一次覆盖 `master.protocol/address/port`；仅支持 `http://` / `https://`，必须显式端口，拒绝 path/query/fragment/userinfo；支持 IPv6，如 `http://[::1]:8123` |
| `--token-secret <secret>` | 映射到 `master.token_secret` 的 Agent→Master 全局注册密钥 |

注意：

- 旧 `--token` 已移除，不保留别名；它原先写入的 `auth.token` 字段也不存在。
- `--token-secret` 是 **Agent→Master 注册密钥**，不是 Task API 入站 `X-API-Key`，也不是注册成功后 Master 返回的 Agent token。
- CLI 参数会出现在 shell history 和进程命令行；生产优先使用配置文件或环境变量。
- `--master` 的 `https://` 只覆盖协议，不自动生成证书；TLS 证书仍读 `master.tls`（当前 HTTPS/TLS 未实际启用）。

默认配置样例见 [`configs/config.yaml`](configs/config.yaml)。

### 核心配置项（当前生效）

```yaml
app:
  environment: "development"
  debug: false

server:
  host: "0.0.0.0"              # HTTP 监听地址
  advertise_host: ""           # 注册上报给 Master 的可达地址（不含端口）
  port: 8321
  read_timeout: "30s"          # 统一使用 Go duration 字符串，不要写裸数字
  write_timeout: "30s"
  idle_timeout: "60s"
  max_header_bytes: 1048576

master:
  address: "localhost"
  port: 8123
  protocol: "http"
  connect_timeout: "10s"
  request_timeout: "30s"
  token_secret: ""             # 仅注册密钥；勿提交真实值

agent:
  id: "neoagent-001"
  name: "neoagent"
  type: "scanner"
  max_concurrent_tasks: 10
  task_timeout: "30m"
  auto_register: true

middleware:
  # inbound_auth / logging / cors / rate_limit，见下文
```

要点：

- 默认端口统一为 Agent `8321`、Master `8123`；
- `server.host` 参与实际 HTTP 绑定（`host:port`）；`server.advertise_host` 只用于上报 Master 的回调地址，两者不要混用；
- 监听 wildcard（`0.0.0.0` / `::`）且未配置 `advertise_host` 时会自动检测本机地址并告警，检测失败或生产环境使用回环地址会拒绝注册；
- `server.tls`、`master.tls` 结构保留，但 TLS 当前尚未启用，只应在受信管理网络使用；
- `database`、`executor`、`monitor`、`security`、`plugins`、`scan` 为**未来规划模块**，配置结构与样例已保留对齐，但当前 Agent 尚未接入其运行逻辑。

### Agent 入站 Task API 鉴权（`middleware.inbound_auth`）

Task API 是 Agent 提供给 Master/运维的入站接口（查询任务状态、stop/cancel 等），使用独立的入站 API Key，不复用 Agent→Master 的注册 token。

```yaml
middleware:
  inbound_auth:
    mode: "api_key"              # 当前仅支持 api_key
    header: "X-API-Key"          # 原始 Key，无 Bearer 前缀
    keys:
      - id: "master"
        key: "<独立随机密钥，勿提交真实值>"
        scopes: ["task:read", "task:control"]   # 控制仅支持 stop/cancel
      # 只读监控/运维可增加：scopes: ["task:read"]
    whitelist_ips: []            # 可选：单 IP / CIDR / IPv6；为空不按来源 IP 限制
    skip_paths: []               # 仅用于非受保护路径；Task 路由不会被跳过
```

- 旧 `middleware.auth` 整段废弃，顶层 `inbound_auth` 已移除；鉴权只配置在 `middleware.inbound_auth`；
- 未配置 `keys`（或配置非法）时：Task API 统一返回 `503` 并提示“未配置入站鉴权”，启动日志告警；不会匿名放行；
- 鉴权失败返回 `401`；缺少所需 scope 返回 `403`；
- 只通过配置的 Header（默认 `X-API-Key`）传递 Key，不使用 `Authorization`/JWT；Key 不写日志；
- 当前未启用 TLS/mTLS，正式上线前必须启用 HTTPS（Agent 原生 HTTPS 或受信反代终止 TLS）；
- `result` / `logs` / `progress` 等未实现能力返回 `501` 并标注“待实现”；详见 [`docs/api/README.md`](docs/api/README.md) 和 [`Agent任务状态API与入站鉴权实施计划.md`](docs/核心设计/与Master通信规范/Agent任务状态API与入站鉴权实施计划.md)。

### 环境变量配置

`server` 子命令显式绑定的常用环境变量：

```bash
# 选择配置目录（优先级低于 --config，高于默认 ./configs/config.yaml）
NEOAGENT_CONFIG_PATH=/tmp/neoagent-debug

# 应用 / 服务 / 日志
NEOAGENT_APP_NAME=neoagent
NEOAGENT_APP_VERSION=1.0.0
NEOAGENT_APP_ENVIRONMENT=production
NEOAGENT_APP_DEBUG=false
NEOAGENT_APP_TIMEZONE=Asia/Shanghai
NEOAGENT_SERVER_HOST=127.0.0.1
NEOAGENT_SERVER_ADVERTISE_HOST=agent.example.com
NEOAGENT_SERVER_PORT=8321
NEOAGENT_LOG_LEVEL=info
NEOAGENT_LOG_FILE_PATH=./logs/agent.log

# Master 连接（令牌对应 master.token_secret）
NEOAGENT_MASTER_ADDRESS=master.example.com
NEOAGENT_MASTER_PORT=8123
NEOAGENT_MASTER_PROTOCOL=http
NEOAGENT_MASTER_TOKEN_SECRET=

# Agent
NEOAGENT_AGENT_ID=neoagent-001
NEOAGENT_AGENT_NAME=neoagent
NEOAGENT_AGENT_WORK_DIR=./work

# 未来模块 database（当前未接入）
NEOAGENT_DB_TYPE=sqlite
NEOAGENT_DB_HOST=localhost
NEOAGENT_DB_PORT=3306
NEOAGENT_DB_USERNAME=
NEOAGENT_DB_PASSWORD=
NEOAGENT_DB_DATABASE=./data/agent.db
```

说明：

- 以上为当前显式绑定项（见 [`internal/config/loader.go`](internal/config/loader.go)）；其余字段请写入配置文件，避免“设置了环境变量但没人读”；
- 环境变量属于进程环境，仓库不要求也不自动读取 `.env` 文件；
- 不要把真实 `NEOAGENT_MASTER_TOKEN_SECRET`、API Key 提交到仓库或终端历史。

## 扫描模块

### 资产扫描
- **IP存活探测**: ICMP/TCP/UDP探测
- **端口扫描**: TCP/UDP端口扫描，服务识别
- **OS识别**: 操作系统指纹识别
- **服务识别**: 服务版本检测

### Web扫描
- **网页爬虫**: 深度爬取，链接发现
- **指纹识别**: Web应用指纹库匹配
- **CMS检测**: 内容管理系统识别
- **技术栈识别**: 框架、中间件识别

### 漏洞扫描（VulnScanner / Nuclei）
> **部署前置要求**：使用漏洞扫描能力前，Agent 运行机需另行安装 **Nuclei（建议 v3 及以上）** 并准备模板目录。可通过 `--nuclei-path` / task 参数 `nuclei_path` 指定二进制路径（默认从 `PATH` 查找 `nuclei`）；未安装时 `scan vuln` 明确报错，`scan run` 的 Vuln 阶段告警跳过（可用 `--no-vuln` 完全关闭）。
- **模板扫描**：调用外部 nuclei 执行漏洞模板；Nuclei 自定义 YAML POC 通过 `--templates` 指定文件/目录（可多个，逗号分隔）
- **命令示例**：`scan vuln -t <target> [--templates ...] [--severity ...] [--tags ...] [--nuclei-path ...]`
- **全流程集成**：`scan run` 全量模式默认开启（Web → Vuln → Brute），可由 Web 识别的 `TechStack` 自动推导 Nuclei tags；`--no-vuln` 关闭
- **版本独立**：nuclei 二进制与模板独立于 neoAgent 升级，需在部署时单独安装/更新；首次使用执行 `nuclei -update-templates` 安装模板到 `~/nuclei-templates`（或通过 `--templates` 指定自定义目录）
- 详见 `internal/core/scanner/vuln/README.md`

### POC扫描（脚本型，暂缓）
- **现状**：独立 `PocScanner`（Master 能力名 `pocScan`，核心 `TaskTypePocScan`）**暂缓/搁置**（以后再继续）；已留 `TaskTypePocScan`/映射/能力上报口子；本期只注册 Nuclei VulnScanner，不会向 Master 上报 `pocScan`
- **规划**：执行本地可信 POC 脚本（如 Python/Shell），带白名单、超时与资源限制，结果字段对齐 Master ETL `poc_scan`

### 目录扫描
- **目录爆破**: 常见目录和文件发现
- **敏感文件**: 配置文件、备份文件检测
- **状态码分析**: HTTP响应状态分析

### 域名扫描
- **子域名发现**: 多种方式子域名枚举
- **DNS解析**: A/AAAA/CNAME/MX记录查询
- **域名劫持**: 域名安全检测

### 弱口令扫描
- **暴力破解**: SSH/FTP/MySQL/Redis等服务
- **字典攻击**: 内置和自定义字典
- **智能爆破**: 基于目标特征的密码生成

### 代理服务探测扫描（proxy_scan，独立功能·占位未实现）
> 这是**独立的「疑似代理地址确认/验证」功能**，对应 Master 的 `proxyScan`；与顶层 `neoAgent proxy` 命令（Agent 自身启动 SOCKS5/HTTP 代理/端口转发服务，TaskTypeProxy，当前也仅占位）**不是同一能力**。
- **定位**：输入是上游已处理好的“疑似代理地址”候选列表（`ip:port`，可选协议提示），只做确认/验证；**不接入 `scan run`/整体扫描流程，不做端口发现或资产发现，不自动触发**。
- **现状**：已建独立能力骨架（`TaskTypeProxyScan` / `scan proxy_scan` CLI / options / task_to_core 与 task_support 映射 / 占位 Scanner）；**已注册 RunnerManager 并自动向 Master 上报 `proxyScan` 能力**（2027-01-01 更正：不接入 `scan run` 不等于不注册/不上报）。确认/验证逻辑**尚未实现**，执行返回明确未实现错误（不会假装成功）。**M2 暂缓（2027-01-01 约定）：等 Master 端配合（接口规范统一、echo 服务、结果/ETL/资产表联调）；当前保留占位，Master 在 M2 完成前暂不派发 `proxyScan` 任务**；不接入 `scan run`/pipeline。当前骨架仍是早期的 `--target + --ports` 形态，M2 恢复后再改为候选输入（见设计 v1.4）；**Master 侧 echo/任务接口待统一规划**。
- **规划**：对候选做 HTTP/HTTPS（CONNECT）/SOCKS4/SOCKS5 协议握手，经代理访问 echo 服务并与直连出口 IP 对比完成确认；匿名性测试留作 Phase 2；设计见 `docs/原子模块设计/代理扫描设计/ProxyScan模块设计文档.md` v1.4（待评审）；**Master 接口规范尚未定稿、后续统一重新制定**，设计文档中涉及 Master 的接口路径/字段/配置均为示意

## 插件系统

### Shell插件
- **命令执行**: 安全的远程命令执行
- **白名单控制**: 命令白名单机制
- **结果收集**: 命令执行结果收集

### 文件插件
- **文件管理**: 文件上传、下载、删除
- **权限控制**: 文件访问权限管理
- **路径限制**: 文件操作路径限制

### 监控插件
- **系统监控**: CPU、内存、磁盘监控
- **进程监控**: 进程状态和资源使用
- **网络监控**: 网络连接和流量监控

## 病毒查杀

### YARA引擎
- **规则管理**: YARA规则加载和更新
- **文件扫描**: 文件恶意软件检测
- **内存扫描**: 进程内存恶意代码检测

### 隔离处理
- **文件隔离**: 恶意文件安全隔离
- **进程终止**: 恶意进程安全终止
- **日志记录**: 详细的检测和处理日志

## 开发指南

### 构建命令

```bash
# 查看所有可用命令
make help

# 开发流程
make fmt vet test build    # 格式化、检查、测试、构建
make quick                 # 快速开发流程

# 构建
make build                 # 构建当前平台
make build-all            # 构建所有平台
make build-linux          # 构建Linux版本
make build-windows        # 构建Windows版本

# 测试
make test                 # 运行测试
make test-coverage        # 测试覆盖率报告
make lint                 # 代码质量检查

# Docker
make docker-build         # 构建Docker镜像
make docker-run           # 运行生产环境
make docker-dev           # 运行开发环境
make docker-stop          # 停止Docker服务

# 部署
make release              # 创建发布包
make install              # 安装到系统
make ci                   # 完整CI流程
```

### Task API 入站鉴权验收脚本

```bash
# 使用当前 bin/neoAgent（若源码比二进制新会自动构建）
./scripts/acceptance/test_task_api_auth.sh

# 强制重新构建后验收
./scripts/acceptance/test_task_api_auth.sh --rebuild

# 使用指定二进制
NEOAGENT_BIN=/path/to/neoAgent ./scripts/acceptance/test_task_api_auth.sh
```

脚本会自动：

- 创建临时配置（不写入真实密钥）与空闲端口，禁用 `agent.auto_register`，不依赖 Master/MySQL/Redis；
- 启动 Agent 并等待 `/health` 就绪；
- 用 curl 验证未配置鉴权 `503`、无/错 Key `401`、只读 Key 调控制 `403`、任务不存在 `404`、未实现能力 `501`、只读接口 `200`；
- 逐步打印测试目的、预期状态码、实际请求（方法/URL/请求头/请求体）与实际响应（状态码/响应体）；脚本中的测试 API Key 以脱敏形式展示；
- 退出时停止 Agent 进程、清理临时文件。

说明：脚本通过 `--config` 将 server 指向临时 `config.yaml`，不修改仓库默认配置；脚本不启用 TLS，仅用于受信环境/本机验收。

### 一键启动本地调试 Agent（Postman 用）

```bash
cd /Users/sun/mytools/code/go/NeoScan/neoAgent
./scripts/dev/start_agent_for_postman.sh
# 换端口：
PORT=8322 ./scripts/dev/start_agent_for_postman.sh
```

该脚本会：

- 使用临时配置（不改、也不提交 `configs/config.yaml`）启动 Agent，关闭 `agent.auto_register`；
- 默认监听 `8321`，固定入站 API Key：`1234567890`（Header `X-API-Key`，scope `task:read` + `task:control`，仅用于本地调试）；
- 等待 `/health` 就绪后打印 Base URL、API Key 和示例 curl；
- 保持前台运行，按 `Ctrl+C` 停止并清理临时配置；
- 若 `bin/neoAgent` 不存在或源码比二进制新会自动构建，也可用 `--rebuild` 强制重建。

### Postman 调试（OpenAPI）

完整调试/验收说明见 [`docs/api/README.md`](docs/api/README.md)。

- OpenAPI 文件：[`docs/api/AgentTaskAPI.openapi.yaml`](docs/api/AgentTaskAPI.openapi.yaml)（OpenAPI 3.0.3，覆盖 19 个 Task/Health 路径）
- Postman：`Import` → 选择该 YAML → 导入后可看到 `Task Read`、`Task Control`、`Task Unimplemented`、`Health` 分组；
- 设置鉴权：在 collection/request 的 Authorization 中选择 API Key，Key 填 `X-API-Key`，Value 填 Agent 配置里 `middleware.inbound_auth.keys` 的密钥；只读 Key 使用 `task:read`，Master 控制 Key 使用 `task:read` + `task:control`；
- 默认 Server URL 为 `http://127.0.0.1:8321`，按实际 Agent 地址/端口修改；
- 未实现接口按文档返回 `501`，`result`/`logs`/`progress` 同样为 `501`；未配置入站鉴权返回 `503`；
- 本阶段未启用 TLS，请在受信环境/本机使用。

### 代码规范

1. **包结构**: 严格遵循 `Controller/Handler → Service → Repository → Database` 层级调用关系
2. **命名规范**: 使用驼峰命名，包名小写，接口名以 `I` 开头
3. **错误处理**: 统一使用 `internal/pkg/logger` 包进行日志记录
4. **类型转换**: 统一使用 `internal/pkg/convert` 包进行类型转换
5. **配置管理**: 敏感信息放入 `.env` 文件，不提交到版本控制

### 日志规范

关键字段说明：
- `path`: Handler层写请求URI路径，Service层写操作名称
- `operation`: 写操作名称，如 `scan`, `plugin_execute`
- `option`: 写具体操作步骤，如 `scanService.ExecuteNmap`
- `func_name`: 写具体函数路径，如 `handler.scan.nmap.Execute`

### 测试规范

- 测试文件放在 `test/日期/` 目录下
- 文件命名格式: `日期_模块名_test.go`
- 覆盖率要求: 单元测试覆盖率 > 80%

## 监控和运维

### 健康检查
```bash
# HTTP健康检查
curl http://localhost:8081/health

# 详细状态
curl http://localhost:8081/status
```

### 日志查看
```bash
# 实时日志
make logs

# Docker日志
docker-compose logs -f neoagent
```

### 性能监控
- **Prometheus指标**: `/metrics` 端点
- **pprof性能分析**: `/debug/pprof/` 端点 (开发模式)
- **系统资源**: CPU、内存、磁盘使用情况

## 安全机制

### 认证和授权
- **JWT认证**: 与Master节点的安全通信
- **TLS加密**: gRPC通信加密
- **API密钥**: 插件和工具的访问控制

### 插件安全
- **沙箱执行**: 插件在受限环境中运行
- **权限控制**: 细粒度的权限管理
- **资源限制**: CPU、内存、网络资源限制
- **命令白名单**: Shell插件命令白名单机制

### 数据安全
- **敏感数据加密**: AES加密存储
- **安全传输**: HTTPS/TLS通信
- **访问日志**: 详细的访问和操作审计

## 故障排除

### 常见问题

1. **连接Master失败**
   - 检查网络连通性
   - 验证Master地址和端口
   - 检查TLS配置

2. **扫描工具不可用**
   - 检查工具安装路径
   - 验证工具可执行权限
   - 查看工具版本兼容性

3. **插件执行失败**
   - 检查插件权限配置
   - 查看沙箱环境设置
   - 验证命令白名单

4. **性能问题**
   - 调整并发数配置
   - 检查资源限制设置
   - 监控系统资源使用

### 日志分析
```bash
# 错误日志
grep "ERROR" logs/agent.log

# 扫描任务日志
grep "scan" logs/agent.log | grep "operation"

# 插件执行日志
grep "plugin" logs/agent.log
```

## 版本信息

- **当前版本**: v1.0.0
- **Go版本**: 1.22+
- **构建时间**: 动态生成
- **Git提交**: 动态获取

查看版本信息：
```bash
make version
./bin/neoAgent --version
```

## 贡献指南

1. **Fork项目** 并创建功能分支
2. **遵循代码规范** 和项目约定
3. **编写测试用例** 确保代码质量
4. **提交Pull Request** 并描述变更内容

## 许可证

本项目采用 MIT 许可证，详见 LICENSE 文件。

## 联系方式

- **作者**: Sun977
- **邮箱**: jiuwei977@foxmail.com
- **项目地址**: [NeoScan Repository]

## 更新日志

### v1.0.0 (2025-01-14)
- 初始版本发布
- 完整的扫描模块实现
- 插件系统和病毒查杀功能
- Docker容器化支持
- 完善的配置管理和日志系统