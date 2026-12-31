# NeoAgent 指令集规范 (Instruction Set Architecture)

- **版本**: v1.11
- **日期**: 2027-01-01
- **作者**: sun977
- **状态**: 正式生效

### 更新记录

| 版本 | 日期 | 变更内容 |
| :--- | :--- | :--- |
| v1.0 | - | 初版发布：定义控制/任务/系统三类指令集与 CLI-Cluster 映射原则 |
| v1.1 | 2026-08-04 | 按真实代码修正 3.3 节 Web 扫描指令：移除代码中不存在的 `spider`/`headless` 字段，补充真实字段 `ports`/`path`/`method`/`crawl`/`crawl_depth`/`screenshot`，并标注 TaskType 取值与 Master `api_scan` 的映射关系 |
| v1.2 | 2026-08-04 | 全面核对代码，根据实际开发状态重写 3.1-3.9节：删除代码中不存在的 `asset_scan`；修正 3.1/3.2 为真实存在的 `port_scan`（合并了原文档中重复的端口扫描与服务识别），并标注 Master 通道 `ip_alive_scan` 参数透传缺陷；新增 `ip_alive_scan`、`os_scan`、`brute_force` 三节（已实现但旧版文档从未收录）；3.6-3.9（`dir_scan`/`vuln_scan`/`subdomain`/`proxy`）恢复参数表格但按代码中 `options.*Options`/CLI Flag 逐字核实修正字段名与默认值，并在标题与正文中明确标注为**未实现**，避免误导用户认为可用 |
| v1.3 | 2026-08-04 | 修复 3.5 节记录的技术债：新增 `internal/core/options/scan_brute.go`（`BruteScanOptions`），将 `cmd/agent/scan/brute.go` 中散落的端口默认值推断逻辑收敛进 `Validate()`，`brute` 命令改为标准的 `NewXxxOptions → Validate → ToTask` 三段式，与其余已实现扫描指令的组织方式统一；`BruteScanner.Run()` 接口保持不变 |
| v1.4 | 2026-08-07 | `api_scan` 从 `web_scan` 的 `mode:"api"` 参数独立成自己的 TaskType（`model.TaskTypeApiScan`）与 `ApiScanner`，新增独立的 3.4 节（骨架版本，JS 接口提取逻辑待 `Web-JS接口提取实施文档.md` 补充），原 3.4-3.9 节顺延为 3.5-3.10；同步移除 3.3 节中“Master 下发的 `api_scan` 也会被翻译成同一个 TaskType”的过时描述 |
| v1.5 | 2026-12-31 | 核对实现状态：3.4 API 扫描已完整实现；3.7 目录扫描、3.9 子域名扫描标记为已实现并更新参数；3.8 漏洞扫描（Nuclei 外部二进制，需安装 nuclei >= v3）已实现并更新参数/状态；3.10 代理仍未实现；POC 能力独立建模（`TaskTypePocScan` / `pocScan`，PocScanner 后续） |
| v1.6 | 2026-12-31 | 新增 3.11 节 `proxy_scan`（目标代理服务探测扫描）占位骨架说明；与 3.10 `proxy`（Agent 自身启动代理/端口转发服务）区分 |
| v1.7 | 2026-12-31 | 按用户确认修正 3.11 定位：`proxy_scan` 是**独立的「疑似代理地址确认/验证」功能**，输入为上游已筛出的候选地址列表，不接入 `scan run`/pipeline，不做端口发现；标注当前骨架 `--target/--ports` 参数将在 M2 改为候选输入（`--candidates`/`targets`，移除 `proxy_ports` 默认端口发现语义） |
| v1.8 | 2026-12-31 | 按用户确认注明：**Master 侧 API/接口规范尚未定稿，后续统一重新制定**；3.11 中涉及 Master 的接口/字段/下发方式均为示意，不写死；设计文档升 v1.2 |
| v1.9 | 2027-01-01 | 更正 3.11 `proxy_scan` 注册状态：按用户纠正，已注册 RunnerManager 并上报 `proxyScan`（不接入 `scan run` 不等于不注册/不上报）；CLI 改走 `RunnerManager.Execute`，逻辑仍占位（Run 返回未实现错误）；设计文档升 v1.3 |
| v1.10 | 2027-01-01 | 按用户约定标注 3.11：**`proxy_scan` M2/M4 暂缓，等 Master 端配合（接口规范统一、echo 服务、结果/ETL/资产表联调）**；当前保留占位，能力已注册并上报 `proxyScan`，Master 在 M2 完成前暂不派发该类型任务；不接入 `scan run`/pipeline；设计文档升 v1.4 |
| v1.11 | 2027-01-01 | §5.1 增加说明：`raw_exec`/`raw_cmd` 是未实现的原始命令/工具参数透传预留；用户扩展扫描工具的方向另见 `../扫描编排架构设计/Agent外部工具扩展设计.md`（v0.1 设计稿/暂存，未实现）；外部工具扩展建议受控建模，不等同任意命令执行 |

---

## 1. 概述

NeoAgent 作为一个多模态执行单元，需要统一处理来自不同源头的指令：
1.  **Cluster Source**: 来自 Master 节点的 JSON 格式指令 (通过 HTTP 下发)。
2.  **CLI Source**: 来自用户命令行的 Flags 参数。

本规范旨在建立一套**统一的指令集**，确保无论指令来自何处，最终都能映射到相同的内部逻辑 (`internal/core/model.Task`)。

---

## 2. 指令分类

| 类别 | 来源 | 说明 | 示例 |
| :--- | :--- | :--- | :--- |
| **控制指令 (Control)** | Cluster | 影响 Agent 自身状态，不产生扫描结果。 | 心跳、配置更新、重启 |
| **任务指令 (Task)** | Cluster/CLI | 触发扫描业务，产生标准化的 TaskResult。 | 端口扫描、Web 指纹 |
| **系统指令 (System)** | Cluster/CLI | 获取底层系统信息或执行 Raw 命令。 | 资源监控、Shell 执行 |

---

## 3. 任务指令集 (Task Instructions)

这是核心业务指令，Cluster 和 CLI 必须严格对齐。

### 3.1 IP 存活扫描 (ip_alive_scan)
**描述**: 仅进行主机存活探测（ICMP/ARP/TCP Connect），不扫描端口服务，可根据 ICMP TTL 粗略估算操作系统。

**TaskType**: `ip_alive_scan`（`model.TaskTypeIpAliveScan`）。CLI 命令：`neoAgent scan alive`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 IP/CIDR |
| `enable_arp` | `--arp, -A` | bool | No | `false` | 使用 ARP 探测（仅同广播域有效） |
| `enable_icmp` | `--icmp, -I` | bool | No | `false` | 使用 ICMP 探测（可根据 TTL 估算 OS） |
| `enable_tcp` | `--tcp, -T` | bool | No | `false` | 使用 TCP Full Connect 探测 |
| `tcp_ports` | `--tcp-ports, -p` | []int | No | `[22,23,80,139,512,443,445,3389]` | TCP 探测端口列表 |
| `concurrency` | `--concurrency, -c` | int | No | `1000` | 并发数 |
| `resolve_hostname` | `--resolve-hostname, -r` | bool | No | `false` | 是否启用 DNS PTR 反向解析 |

**说明**: 三个协议开关（`enable_arp`/`enable_icmp`/`enable_tcp`）默认全部为 `false` 代表自动模式（Agent 根据是否同网段智能选择探测协议）；一旦手动指定任意一个开关即进入手动模式。只有 ICMP 会携带 TTL，因此只有 ICMP 探测才可能返回 OS 估算结果。

**⚠️ 已知缺陷（Master 通道）**: `internal/service/adapter/task_to_core.go` 中 Master 的 `ip_alive_scan` 翻译逻辑只写入了 `ping`/`port` 两个字段，而 `AliveScanner.parseOptions` 实际只读取 `enable_arp`/`enable_icmp`/`enable_tcp`/`tcp_ports`/`concurrency`/`resolve_hostname`。这意味着 **Master 下发的存活扫描任务当前无法透传探测协议参数**，只会走三个开关全 `false` 的默认（自动）模式；CLI 直接调用不受影响。修复需同步改造 `task_to_core.go`，不在本次文档修订范围内，此处仅如实记录。

### 3.2 端口/服务扫描 (port_scan)
**描述**: 端口扫描，`service_detect=true` 时会附加深度服务指纹识别（等价于旧文档中"资产扫描"与"服务识别"的合并版本，两者底层是同一个 `PortServiceScanner`，仅通过参数区分）。

**TaskType**: `port_scan`（`model.TaskTypePortScan`）。CLI 命令：`neoAgent scan port`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 IP/CIDR |
| `port_range`（写入 `Task.PortRange`） | `--port, -p` | string | **Yes** | - | 端口范围（如 `80,443,1-1000`），无默认值，必须显式指定 |
| `rate` | `--rate, -r` | int | No | `1000` | 扫描速率/并发数 |
| `service_detect` | `--service-detect, -s` | bool | No | `true` | 是否启用深度服务版本识别 |

**说明**: 旧版文档中的 `asset_scan`（含 `ping`/`tech_detect` 字段）在代码中从未存在，已删除；`rate` 的真实语义是并发数而非发包速率（PPS），已按代码注释修正。

**Master 通道的细分类型**: `internal/service/adapter/task_to_core.go` 中 Master 还会下发 `fast_port_scan`（top100 端口，不做服务识别）、`full_port_scan`（1-65535 全端口，不做服务识别）、`service_scan`（独立 TaskType，值为 `service_scan`，强制 `service_detect=true`）三种细分指令，均由同一个 `PortServiceScanner` 处理（`service_scan` 通过 `ServiceRunner` 适配器注册），只是参数预设不同；CLI 没有与之一一对应的独立子命令，只能通过 `--port`/`--service-detect` 组合手动达到相同效果。

### 3.3 Web 扫描 (web_scan)
**描述**: 针对 HTTP/HTTPS 服务的综合扫描（指纹识别、深度爬行、截图）。

**TaskType**: `web_scan`（`model.TaskTypeWebScan`）。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 URL/IP |
| `port_range`（写入 `Task.PortRange`） | `--ports, -p` | string | No | `"80,443"` | 端口范围，支持 `"80,443"`/`"1-100"`/`"top100"` 等写法，多端口并发探测 |
| `path` | `--path` | string | No | `"/"` | 扫描路径 |
| `method` | `--method, -m` | string | No | `"GET"` | HTTP 方法 |
| `crawl` | `--crawl` | string | No | `"auto"` | `auto`(默认，交给 WebScanner 自动判断) / `true` / `false`，是否开启深度爬取（BFS） |
| `crawl_depth` | `--crawl-depth` | int | No | `2` | 爬取深度，仅 `crawl=true` 时生效 |
| `screenshot` | `--screenshot` | bool | No | `false` | 是否对页面截图（依赖无头浏览器） |
| `protocol`（仅 Master 下发时使用） | - | string | No | - | 协议提示 `http`/`https`，CLI 目前不传递，由 WebScanner 自行推断 |

**说明**: 这里列出的是 `internal/core/options/scan_web.go` 中 `WebScanOptions.ToTask()` 真实写入 `Task.Params` 的字段，与 `cmd/agent/scan/web.go` 的 CLI Flag 一一对应。旧版本文档中的 `spider`/`headless` 字段为早期设计草稿，实际代码中从未实现，已在 v1.1 修正。

### 3.4 API 扫描 (api_scan) —— **已实现**

> 参数表按最小版本记录；完整参数以 `internal/core/options/scan_api.go` 与 `internal/core/scanner/api/README.md` 为准。

**描述**: 从抓取到的页面（含可选深度爬取子页面）中提取接口调用地址（JS 接口提取等）。

**TaskType**: `api_scan`（`model.TaskTypeApiScan`），与 `web_scan` 是完全独立的 TaskType，不再共享同一段处理逻辑，不再借道 `web_scan` 的 `mode:"api"` 参数。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 URL/IP |
| `port_range`（写入 `Task.PortRange`） | `--ports, -p` | string | No | `"80,443"` | 目标端口范围 |
| `crawl` | `--crawl` | string | No | `"auto"` | `auto`(默认，自动判断) / `true` / `false`，是否深度爬取子页面 |
| `crawl_depth` | `--crawl-depth` | int | No | `2` | 深度爬取层数，仅 `crawl=true` 时生效 |

**现状**: `ApiScanner` 已按 `docs/API扫描-js提取/API扫描实施文档.md` 完整实现（独立 BFS 抓取、go-rod 渲染、三层置信度 JS 接口提取、过滤去重；14 步交付并通过端到端验收），不再是骨架版本。

### 3.5 操作系统识别 (os_scan)
**描述**: 通过 TCP/IP 协议栈指纹识别目标操作系统类型。

**TaskType**: `os_scan`（`model.TaskTypeOsScan`）。CLI 命令：`neoAgent scan os`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 IP |
| `mode` | `--mode, -m` | string | No | `"auto"` | `fast`（仅 TTL 估算）/ `deep`（Nmap OS 指纹库 + 服务 Banner）/ `auto`（混合模式） |

### 3.6 弱口令爆破 (brute_force)
**描述**: 针对指定服务进行弱口令爆破，内置 Top100 弱口令字典，支持自定义用户名/密码列表。当前已注册的协议：SSH、MySQL、Redis、PostgreSQL、FTP、MongoDB、ClickHouse、SMB、MSSQL、Oracle、Oracle SID、Telnet、Elasticsearch、SNMP、RDP。

**TaskType**: `brute_force`（`model.TaskTypeBrute`）。CLI 命令：`neoAgent scan brute`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `--target, -t` | string | **Yes** | - | 目标 IP |
| `port_range`（写入 `Task.PortRange`） | `--port, -p` | string | No | 按 `service` 自动填充常见端口（如 ssh→22，mysql→3306） | 目标端口；服务无默认端口映射时必须显式指定 |
| `service` | `--service, -s` | string | **Yes** | - | 服务名称（ssh/mysql/redis/postgres/ftp/mongo/clickhouse/smb/mssql/oracle/oracle-sid/telnet/elasticsearch/snmp） |
| `users` | `--users, -u` | []string | No | 内置字典 | 自定义用户名，逗号分隔或文件路径 |
| `passwords` | `--pass` | []string | No | 内置 Top100 字典 | 自定义密码，逗号分隔或文件路径 |
| `stop_on_success` | `--all, -a`（取反） | bool | No | `true` | 是否找到一个有效凭据后即停止；`--all` 会将其置为 `false`（尝试所有凭据） |

**说明**: CLI 已改造为 `internal/core/options/scan_brute.go` 中的 `BruteScanOptions`（`NewBruteScanOptions` → `Validate` → `ToTask` 三段式），与其余已实现扫描指令的组织方式统一。按 `service` 推断默认端口的逻辑已收敛进 `Validate()`，不再散落在 CLI 命令里。`BruteScanner.Run()` 本身不受影响，仍从 `task.Params` 读取参数，接口无变化。

### 3.7 目录扫描 (dir_scan) —— **已实现**

**描述**: Web 目录/敏感文件爆破（DirScanner，Phase 1~8 交付：真递归、通配符检测、Worker 池并发、连续超时熔断、实时进度）。

**TaskType**: `dir_scan`（`model.TaskTypeDirScan`）。CLI 命令：`neoAgent scan dir`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `-t/--target` 或位置参数 | string | **Yes** | - | 目标 URL |
| `wordlists` | `-w/--wordlists` | string | No | - | 自定义字典文件（追加内置字典；`--no-builtin` 可仅用外部字典） |
| `extensions` | `-e/--extensions` | string | No | `php,asp,html,js,json,bak,git,env` | 文件扩展名列表 |
| `threads` | `--threads` | int | No | `25` | 并发 Worker 数 |
| `timeout` | `--timeout` | int（秒） | No | `10` | 单请求超时 |
| `recursive` | `-r/--recursive` | bool | No | `false` | 递归扫描（默认关闭，显式开启） |
| `max_retries` | `--max-retries` | int | No | `2` | 请求重试次数 |
| `progress` | `-q/--quiet`（取反） | bool | No | CLI 默认开 | 实时进度/命中输出（server 缺省关） |
| `circuit_breaker` | `--circuit-breaker` | int | No | `20` | 连续超时熔断阈值（0 禁用） |

**现状**: 已实现并注册到 RunnerManager；完整参数（40 个，含 `--help-all`）与 Master task.Params 契约见 `internal/core/scanner/dir/README.md` 与 `docs/原子模块设计/目录扫描设计/DirScanner开发实施文档.md`。

### 3.8 漏洞扫描 (vuln_scan) —— **已实现（Phase 5.2）**

**描述**: 调用 Nuclei 模板进行漏洞扫描（VulnScanner）。**Agent 运行机需另行安装 nuclei >= v3 与模板目录**（`nuclei -update-templates`）；Nuclei 自定义 YAML POC 通过 `--templates` 使用；非 YAML 脚本型 POC 由独立 `PocScanner`（`poc_scan`/`pocScan`）承担（**暂缓/已留口子**，当前未实现且不会上报能力）。

**TaskType**: `vuln_scan`（`model.TaskTypeVulnScan`）。CLI 命令：`neoAgent scan vuln`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `-t/--target` | string | **Yes** | - | 扫描目标 URL/主机 |
| `templates` | `--templates` | string | No | nuclei 默认模板 | 模板路径/目录（逗号分隔；支持 `cves`→tags `cve`、`custom_pocs`→`custom_template_dir` 别名） |
| `severity` | `--severity` | string | No | `"medium,high,critical"` | 漏洞等级过滤 |
| `tags` / `exclude_tags` | `--tags` / task param `exclude_tags` | string | No | - | 模板标签过滤/排除 |
| `nuclei_path` | `--nuclei-path` | string | No | `"nuclei"` | nuclei 可执行文件路径 |
| `rate_limit` | `--rate-limit` | int | No | `150` | 每秒请求数（`-rl`） |
| `concurrency` | `--concurrency` | int | No | `25` | 模板并发数（`-c`） |
| `request_timeout` | `--timeout` | int（秒） | No | `10` | 单请求超时（`-timeout`） |
| `retries` | `--retries` | int | No | `1` | 请求重试次数（`-retries`） |
| `extra_args` | task param | string/list | No | - | 追加到 nuclei 命令行的额外参数 |
| `custom_template_dir` | task param | string | No | `nuclei-templates/custom` | `custom_pocs` 别名指向的模板目录 |
| `progress` | `-q/--quiet`（取反） | bool | No | CLI 默认开 | 过程输出（server 缺省关） |

**现状**: `internal/core/scanner/vuln`（result/engine/scanner）已实现并注册到 RunnerManager（只上报 `vulnScan`）；`scan run` 全量模式默认 Web → Vuln → Brute（可由 `WebResult.TechStack` 推导 tags；`--no-vuln` 关闭）。结果字段对齐 Master ETL `VulnFindingAttributes`。详见 `internal/core/scanner/vuln/README.md`。Master 侧 `poc_scan`/`pocScan` 已改映射到 `TaskTypePocScan`（不再复用 `vuln_scan`），`passScan` 映射到 `brute_force`。

### 3.9 子域名扫描 (subdomain) —— **已实现（Phase 1）**

**描述**: 基于字典的 DNS 子域名枚举（A/AAAA/CNAME），内置泛解析检测（默认过滤，`--keep-wildcard` 保留并标记）。

**TaskType**: `subdomain`（`model.TaskTypeSubdomain`）。CLI 命令：`neoAgent scan subdomain`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `-d/--domain` | string | **Yes** | - | 根域名（支持 URL 输入，自动规范化） |
| `wordlists` | `-w/--wordlists` | string | No | - | 追加自定义字典文件（`--no-builtin` 可仅用外部字典） |
| `skip_builtin` | `--no-builtin` | bool | No | `false` | 跳过内置 1527 条字典 |
| `threads` | `--threads` | int | No | `10` | 并发 Worker 数 |
| `timeout` | `--timeout` | int（秒） | No | `5` | 单次 DNS 查询超时 |
| `retries` | `--retries` | int | No | `1` | 临时错误重试次数（NXDOMAIN 不重试） |
| `keep_wildcard` | `--keep-wildcard` | bool | No | `false` | 保留泛解析命中并标记 `Wildcard` |
| `dns_server` | `--dns-server` | string | No | 系统 DNS | 自定义 DNS 服务器（逗号分隔，多 server 失败切换） |
| `circuit_breaker` | task param | int | No | `20` | 连续超时熔断阈值（0 禁用） |
| `progress` | `-q/--quiet`（取反） | bool | No | CLI 默认开 | 过程输出（server 缺省关） |

**现状**: `internal/core/scanner/subdomain` 已实现并注册到 RunnerManager（自动上报 `subDomainScan`）；详见 `internal/core/scanner/subdomain/README.md`。

### 3.10 穿透代理 (proxy) —— **未实现**
**描述**: 开启 SOCKS5/HTTP 代理服务或端口转发（设计目标，尚未落地）。

**TaskType**: `proxy`（`model.TaskTypeProxy`）。CLI 命令：`neoAgent proxy`（注意：不在 `scan` 子命令组下，是独立顶级命令）。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `mode` | `--mode` | string | No | `"socks5"` | 模式：`socks5`/`http`/`port_forward` |
| `-`（写入 `Task.Target`，取值同 `listen`） | `--listen, -l` | string | No | `":1080"` | 监听地址 |
| `auth` | `--auth` | string | No | - | 认证信息 `user:pass`，`port_forward` 模式外可选 |
| `forward` | `--forward, -f` | string | No | - | 转发目标，仅 `port_forward` 模式下必填（`Validate()` 会强制校验） |

**现状**: 参数已按 `options.ProxyOptions` 完整定义并通过 `Validate()` 校验，但 `cmd/agent/proxy/root.go` 的 `RunE` 只会把 `ToTask()` 的结果打印成 JSON（源码标注 `TODO: 调用真正的 Runner`），`RunnerManager` 中也没有注册 `TaskTypeProxy` 对应的 Runner。上表参数目前**不会启动任何真实代理服务**。

> 注意：本节是 **Agent 自身启动代理服务/端口转发**；**对目标主机做代理服务发现/验证扫描**的能力见 3.11 `proxy_scan`（独立 TaskType）。

### 3.11 代理服务探测扫描 (proxy_scan) —— **占位（未实现；独立确认功能）**

**描述**: **独立的「疑似代理地址确认/验证」功能**，对应 Master 扫描类型 `proxyScan`（代理服务探测扫描）。**输入是上游/调用方已处理好的“疑似代理地址”候选列表（`ip:port`，可选协议提示/来源）**，只做确认/验证（HTTP/HTTPS(CONNECT)/SOCKS4/SOCKS5 协议握手 + 经代理访问 echo 服务与直连出口 IP 对比）；不做端口发现/资产发现，**不接入 `scan run`/pipeline，不自动触发**。**与 3.10 的 `proxy`（Agent 自身启动代理/端口转发服务）是不同能力**。

> 下表为**当前占位骨架**的 CLI 参数（仍为早期 `target + proxy_ports` 形态）；设计文档 v1.4 已改为候选列表输入；**M2 暂缓（等 Master 端配合），恢复后将调整为** `-t/--target`（候选 `ip:port`）+ `--candidates`（文件/列表），并移除 `proxy_ports` 的默认端口发现语义；`test_url` 统一为 `echo_url`。

**TaskType**: `proxy_scan`（`model.TaskTypeProxyScan`）。CLI 命令：`neoAgent scan proxy_scan`。

| 参数 (Task.Params) | CLI Flag | 类型 | 必选 | 默认值 | 说明 |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `target`（写入 `Task.Target`） | `-t/--target` | string | **Yes** | - | **当前骨架**：目标 IP/CIDR/URL；**设计 v1.4**：候选 `ip:port`（M2 暂缓，恢复后调整） |
| `proxy_ports` | `--ports` | string | No | `8080,3128,1080,8888` | **当前骨架**的候选端口；**设计 v1.4 已移除默认端口发现语义**（M2 暂缓，恢复后改为 `--candidates`/`targets` 候选输入） |
| `threads` | `--threads` | int | No | `50` | 并发线程数 |
| `timeout` | `--timeout` | int（秒） | No | `10` | 连接/验证超时 |
| `proxy_types` | `--proxy-types` | string | No | `http,https,socks4,socks5` | 探测的代理类型 |
| `test_url` | `--test-url` | string | No | `http://httpbin.org/ip` | 代理可用性/匿名性验证 URL |
| `progress` | `-q/--quiet`（取反） | bool | No | CLI 默认开 | 过程输出（server 缺省关） |

**现状**: 仅完成独立能力骨架（`TaskTypeProxyScan`、`task_to_core` 映射、`task_support` 映射、`internal/core/scanner/proxy_scan` 占位 Scanner、`factory.NewProxyScanScanner`、options/CLI）。`ProxyScanScanner.Run` 返回明确 `proxy_scan is not implemented yet` 错误（不假装成功）；**已注册 RunnerManager（`NewRunnerManager` 注册 `factory.NewProxyScanScanner()`）→ `SupportedTaskTypes()` 包含 `proxy_scan`，自动向 Master 上报 `proxyScan` 能力**（2027-01-01 用户纠正：不接入 `scan run` 不等于不注册/不上报）；CLI 走 `RunnerManager.Execute`。**M2 暂缓（2027-01-01 约定）：确认/验证逻辑与结果模型需等 Master 端配合（接口规范统一、echo 服务、结果/ETL/资产表联调），当前保留占位、不启动实现；Master 在 M2 完成前暂不派发 `proxyScan` 任务**；不接入 `scan run`/pipeline。设计见 `docs/原子模块设计/代理扫描设计/ProxyScan模块设计文档.md` v1.4（待评审）。**Master 接口规范尚未定稿、后续统一重新制定**，本文涉及 Master 的端点/字段/配置/任务格式均为示意，不写死。

---

## 4. 控制指令集 (Control Instructions)

此类指令通常只存在于 Cluster 模式，用于 Master 管理 Agent。

### 4.1 配置更新 (config_update)
**Payload**:
```json
{
  "concurrent_limit": 500,
  "log_level": "debug"
}
```

### 4.2 自身升级 (self_upgrade)
**Payload**:
```json
{
  "version": "v1.2.0",
  "download_url": "https://master/dl/agent_v1.2.0",
  "checksum": "sha256:..."
}
```

---

## 5. Raw 指令集 (Advanced)

允许用户透传参数给底层工具 (如 Nmap/Nuclei)。

### 5.1 工具透传 (raw_exec)
**CLI 用法**: `neoAgent scan raw --tool <name> -- <args>`

| 参数 (JSON) | CLI Flag | 类型 | 说明 |
| :--- | :--- | :--- | :--- |
| `tool` | `--tool` | string | 工具名称 (nmap, nuclei) |
| `args` | `--` 后的参数 | []string | 透传参数列表 |

**Cluster Payload**:
```json
{
  "type": "raw_exec",
  "payload": {
    "tool": "nmap",
    "args": ["-sS", "-Pn", "-p80", "1.1.1.1"]
  }
}
```
*注意*: Cluster 模式下应严格限制 Raw 指令的权限，防止 RCE 风险。

> 说明（2027-01-01）：本节 `raw_exec` 只是未实现的“工具参数透传”原始设计，`TaskTypeRawCmd` 目前仅有常量、未实现、未注册、不上报。若目标是**用户下载外部扫描工具来扩展新的原子扫描能力（如 skill 扫描）**，不要直接等同于任意命令执行；相关设计见 [`Agent外部工具扩展设计.md`](../扫描编排架构设计/Agent外部工具扩展设计.md)（v0.1 设计稿/暂存，后续再开发）。

---

## 6. 实现映射 (Implementation Mapping)

为了实现统一处理，我们需要在 `internal/server/handler` (Cluster) 和 `cmd/agent` (CLI) 之间共享一套 **Command Parser**。

1.  **CLI**: `Flags` -> `Core Task`
2.  **Cluster**: `JSON` -> `Core Task`

**核心原则**: 所有的扫描逻辑，最终都必须转换为 `internal/core/model.Task` 结构体，丢给 Runner 执行。
