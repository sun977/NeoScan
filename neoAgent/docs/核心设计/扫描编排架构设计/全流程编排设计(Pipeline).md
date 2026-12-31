# 全流程扫描与编排设计 (Scan Orchestration)

> **版本**: v1.3
> **更新日期**: 2026-12-31
> **状态**: 部分过期（VulnScanner 已实现；其余见标注）

---

## 修改记录

| 日期 | 版本 | 变更说明 |
|------|------|---------|
| 2026-08-14 | v1.2 | 标注过期内容，补充 DirScanner / API Scanner 接入信息 |
| 2026-12-31 | v1.3 | 同步 VulnScanner Phase 1 实现：`--no-vuln`/Vuln 默认启用、Web → Vuln → Brute、nuclei 依赖说明 |
| — | v1.1 | 原始版本，Phase 4.1 融合设计 |

---

## 1. 设计背景
目前的 `neoAgent` 拥有一系列强大的原子扫描能力 (`alive`, `port`, `web` 等)，非常适合作为分布式系统中的执行单元接受 Master 调度。然而，作为单机工具使用时，用户往往需要一个“一站式”的入口来执行复杂的扫描任务链，而不是手动串联多个子命令。

## 2. 核心理念：分层设计
为了兼顾“Master 调度的原子性”和“单机使用的便捷性”，我们将 CLI 设计分为两层：

1.  **原子层 (Atomic Layer)**: `alive`, `port`, `os`, `web`, `brute`, `api`, `dir`, `subdomain`, `vuln` 等子命令。
    - **特点**: 职责单一，输入输出明确，无副作用。
    - **场景**: Master 调度、脚本集成、精细化诊断。
    - **注意**: 早期文档中写的 "alive, port, web 等" 已不完整，当前共有 **7 个原子扫描器**。
2.  **编排层 (Orchestration Layer)**: `run` 子命令。
    - **特点**: 聚合多个原子能力，内部维护流水线 (Pipeline)，支持智能决策。
    - **场景**: 日常单机扫描、红队作业、全自动化评估。

## 3. `scan run` 命令设计

### 3.1 基础语法
```bash
neoAgent scan run -t <target> [flags]
```

### 3.2 模式与参数

#### 模式 A: 自动化流水线 (Pipeline Mode)
用户通过开关参数自由组合扫描阶段。

| 参数 | 对应原子能力 | 描述 | 状态 |
| :--- | :--- | :--- | :---: |
| `-p <ports>` | `port` | 端口扫描 (默认 Top 1000) | ✅ |
| `-s` | `port -s` | 开启服务识别（PortServiceScanner 内置） | ✅ |
| `-o` | `os` | 开启操作系统识别 (基于 TTL + Nmap 指纹) | ✅ |
| `--no-vuln`（关闭） | `vuln` | 全量模式默认启用漏洞扫描（Nuclei 外部二进制，需安装 nuclei >= v3 + 模板；Web→Vuln→Brute）；可 `--no-vuln` 关闭；另有 --vuln-templates/--vuln-severity/--nuclei-path/--vuln-tags/--auto-tags | ✅ 已实现（2026-12-31） |
| `--brute` | `brute` | 开启弱口令爆破 (SSH/Redis/MySQL 等)，默认关闭 | ✅ |
| `--web` | `web` | 开启 Web 爬虫与指纹识别 | ✅ |
| `--dir` | `dir` | 开启目录/路径扫描 | 📝 **待接入** |
| `--api` | `api` | 开启 API 接口提取 | 📝 **待接入** |

**示例**:
```bash
# 全流程：端口 -> 服务 -> OS ->（Web → Vuln）-> 爆破
# 当前实际有效命令（nuclei 缺失时 Vuln 阶段告警跳过；可用 --no-vuln 关闭）
neoAgent scan run -t 192.168.1.1 -p 1-65535 -s -o --brute
```

#### 模式 B: 智能自动模式 (Auto Mode)
为懒人准备的“一键扫描”。

```bash
neoAgent scan run -t 192.168.1.1 --auto
```

**`--auto` 的默认策略**:
1.  **Alive**: ICMP + TCP Ping 探测存活。
2.  **Port**: 扫描 Top 1000 端口。
3.  **Service**: 对开放端口进行服务识别。
4.  **Web**: 如果发现 HTTP/HTTPS，自动进行基础 Web 指纹识别 + 爬虫。
5.  **Vuln（已实现，Phase 5.2）**: 使用 Nuclei 外部二进制封装（需安装 nuclei >= v3 + 模板）；Web 完成后执行，tags 默认由 TechStack 推导；可用 `--no-vuln` 关闭。
6.  **Brute**: 关闭 (避免锁定账户)。

### 3.3 内部流水线逻辑 (The Pipeline)

`PipelineRunner` 采用 **"串行探测 + 并行分发" (Serial Probe + Parallel Dispatch)** 的模式：

#### Phase 1: 基础探测 (Sequential)
所有后续扫描的基础，必须串行执行。

1.  **Stage 1: Host Discovery (主机发现)**
    - **Input**: CIDR/IPs
    - **Action**: 调用 `IpAliveScanner`
    - **Output**: Alive IPs List
    - **Decision**: 如果无存活，立即终止。

2.  **Stage 2: Port & Service (端口与服务识别)**
    - **Input**: Alive IPs
    - **Action**: 调用 `PortServiceScanner` (Rate Limited)
    - **Output**: `[]ServiceResult` (IP, Port, Protocol, Product, Version)

#### Phase 2: 攻击面评估 (Parallel Dispatch)
基于 Stage 2 的结果，通过 **Service Dispatcher** 并行分发任务。

```mermaid
flowchart TD
    subgraph "Phase 1: 基础探测 (Sequential)"
        A["输入目标"] --> B["主机存活探测 (Alive)"]
        B -->|Alive IPs| C["端口与服务识别 (PortService)"]
        C -->|Service Results| D{"服务分发器 Dispatcher"}
    end

    subgraph "Phase 2: 攻击面评估 (Parallel Dispatch)"
        D -->|HTTP/HTTPS| E["Web 分析队列"]
        D -->|Service Match Tags| F["漏洞扫描队列"]
        D -->|Supported Proto| G["爆破扫描队列"]

        subgraph "WorkerPool [Worker Pool]"
            E -->|Worker| H["WebScanner"]
            F -->|Worker - High Priority| I["NucleiScanner"]
            G -->|Worker - Low Priority| J["BruteScanner"]
        end
    end

    H -.->|Web Fingerprints| I
    I -.->|Dependency: Vuln First| J
    
    H --> K["结果汇总"]
    I --> K
    J --> K

```

3.  **Branch A: Web Analysis (Web 分析)**
    - **Trigger**: `Service` 包含 `http`, `https`, `ssl/http`。
    - **Action**:
        - 基础指纹识别 (Wappalyzer)。
        - 爬虫（如果开启 `--crawl`）。
        - ~~CDN 边缘节点检测（已实现但 `--auto` 中未自动触发 CDN 跳过）~~
    - **Output**: Web Fingerprints (CMS, Framework, Tech)、截图、API 端点。
    - **状态**: ✅ 已实现

4.  **Branch C: Vulnerability Scanning (漏洞扫描) - High Priority**
    - **Trigger**: 全量模式默认执行（可用 `--no-vuln` 关闭；需 nuclei 可用，缺失时告警跳过）。
    - **Logic**:
        - **Web 漏洞**: 等待 **Branch A** 完成，取 `WebResults.URL`（无则回退 Web 类服务 URL），并用 `WebResult.TechStack` 推导 Nuclei `-tags`（`--vuln-tags` 覆盖、`--auto-tags` 开关）。
        - **模板**: 支持 `--vuln-templates` / 默认 nuclei 模板目录；自定义 YAML POC 通过模板指定。
    - **Priority**: **高于 Brute Force**（实际顺序 Web → Vuln → Brute）。
        - 理由 1 (价值): 如果直接发现 RCE 漏洞，无需再进行耗时的密码爆破。
        - 理由 2 (隐蔽): 漏洞探测通常流量较小，优先执行可避免因爆破触发防火墙而导致漏扫。
    - **状态**: ✅ **已实现（Phase 5.2，2026-12-31）**：Nuclei 外部二进制封装（需安装 nuclei >= v3 + 模板）

5.  **Branch B: Brute Force (暴力破解) - Low Priority**
    - **Trigger**: `Service` 在爆破支持列表中 (ssh, mysql, redis...) **且** 显式开启 `--brute`。
    - **Policy**: **默认关闭**。`--auto` 模式下不开启，必须用户手动指定。
    - **Dependency**: 建议在同端口的 **Branch C (Vuln)** 完成后执行，或作为最后手段 (Last Resort)。
    - **Action**: 调用 `BruteScanner` 进行弱口令检测。
    - **状态**: ✅ 已实现

> **注意**: 以下 Branch 为 **2026-08-14 新增**，尚未接入 Pipeline。

6.  **Branch D: Directory Scanning (目录/路径扫描) - Phase 2a**
    - **Trigger**: `Service` 包含 `http`, `https`, `ssl/http`。
    - **Action**: 调用 `DirScanner` 进行字典爆破。
    - **特点**: 与 Web Scanner **并行执行**，不依赖 Web 扫描结果。
    - **覆盖互补**: Web Scanner（被动爬取）vs Dir Scanner（主动爆破），能发现 Web Scanner 爬不到的隐藏路径。
    - **状态**: ✅ **已实现（DirScanner），但尚未接入 Pipeline**（仅 CLI `scan dir`）

7.  **Branch E: API Endpoint Extraction (API 接口提取) - Phase 2b**
    - **Trigger**: Web Scanner 完成，产出 JS 文件列表。
    - **Action**: 调用 `ApiScanner` 从 JS 文件中提取 API 端点。
    - **特点**: **必须依赖 Web Scanner 产出**，串行执行。
    - **覆盖率**: 比 CLI 独立运行（单页提取）高一个数量级。
    - **状态**: ✅ **已实现（ApiScanner），但尚未接入 Pipeline**（仅 CLI `scan api`）

## 4. 优势分析
- **解耦**: 原子 Scanner 不需要知道自己在流水线中的位置，保持纯粹。
- **灵活**: 用户既可以像 Nmap 一样使用 (`scan run`)，也可以像 Masscan 一样使用 (`scan port`)。
- **可扩展**: 新增原子能力（如子域名挖掘）后，只需在 `PipelineRunner` 中增加一个 Stage 即可集成到 `run` 命令中。

## 5. 实施计划 (Roadmap)

> **状态**: Phase 1-4 已完成，以下为基础阶段回顾。Phase 5+ 见 Pipeline README 第 5 节。

| 阶段 | 项目 | 状态 | 完成日期 |
|------|------|:---:|:---:|
| 1 | 确保 `IpAliveScanner` 和 `PortServiceScanner` 返回结构化数据 | ✅ | — |
| 2 | 实现 `internal/core/pipeline` 包 | ✅ | — |
| 3 | 实现 `cmd/agent/scan/run.go` | ✅ | — |
| 4 | 定义 `--auto` 默认配置集 | ✅ | — |
| — | 引入 RunnerManager / Global Factory 统一扫描器注册 | ✅ | 2025-10 |
| — | 实现 ServiceDispatcher (Phase 2 并行分发) | ✅ | 2025-10 |
| — | Web Scanner 完整实现（含爬虫、被动分析、CDN 检测） | ✅ | 2026-08 |
| — | Brute Scanner 完整实现 | ✅ | 2026-08 |
| — | API Scanner 完整实现 | ✅ | 2026-08 |
| — | **Dir Scanner 接入 Pipeline** | ❌ **待实施** | 规划中 |
| — | **API Scanner 接入 Pipeline** | ❌ **待实施** | 规划中 |
| — | **Vuln Scanner 实现并接入 Pipeline** | ❌ **待实施** | 规划中 |

---

## 6. Pipeline 演进文档

当前 Pipeline 的详细架构文档（含 Phase 2 扫描器接入计划）已迁移至：

> [`internal/core/pipeline/README.md`](../../../internal/core/pipeline/README.md) - **v1.1** (2026-08-14)

该文档包含完整的改造计划、需修改的文件清单和核心设计原则。
