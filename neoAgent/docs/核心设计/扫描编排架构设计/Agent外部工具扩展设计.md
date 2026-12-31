# Agent 外部工具扩展设计文档（External Tool Extension）

> 版本：**v0.1**（2027-01-01，设计稿·暂存待评审）
> 状态：**思路已记录，暂不开发**；后续排期确认后再进入实现。本文不承诺 `raw_cmd` 按现有含义实现。
> 关联文档：
> - [`Agent指令集规范.md` §5.1 工具透传 (raw_exec)](../指令集规范/Agent指令集规范.md)
> - [`设计演进记录.md`](./设计演进记录.md)（外部工具 Wrapper / Provider 策略）
> - [`全局能力工厂与统一治理架构设计.md`](./全局能力工厂与统一治理架构设计.md)（Factory / Capability Registry）
> - [`第三方扫描工具调用.md`](../../第三方扫描工具调用.md)
> - 开发进度：`neoAgent/docs/开发进度.md` §0.9

---

## 1. 背景与目标

### 1.1 需求来源

`raw_cmd` 这个预留口子的真实初衷不是“提供一个任意命令执行接口”，而是：

> **用户自己下载新的扫描工具（例如 skill 扫描工具），由 Agent 以命令方式运行，从而扩展 Agent 新的原子扫描能力，而不需要等待 Agent 发版内置该扫描器。**

因此要区分两件事：

- **工具参数透传**：给已有的内置工具（Nuclei/Nmap 等）提供参数能力（见指令集规范 §5.1 `raw_exec`）；
- **外部工具扩展**：用户新增一个外部扫描工具，Agent 能发现、管理、调用它，并把输出纳入统一结果模型。

本次方向是后者。方向合理，但不建议把它实现成通用 shell 命令执行。

### 1.2 目标

1. 允许本地管理员注册外部扫描工具（manifest + 可执行文件），Agent 无需重新编译即可调用；
2. 用统一、受控的执行器负责参数校验、子进程运行、超时/取消、输出解析和结果上报；
3. 以 **skill 扫描工具** 作为候选试点（“skill 扫描”具体工具与输出格式待补充）；
4. 预留接入 `RunnerManager` / 能力注册表 / Master 调度的扩展点；
5. 提供明确的安全和治理边界，防止扩展机制退化成任意 RCE 入口。

### 1.3 非目标（本期明确不做）

- 不做任意 shell / `sh -c` 命令执行；`raw_cmd` 保持未实现、不上报；
- 不做自动从互联网下载工具或自动更新；
- 不在 Phase 1 做 Master 推送任意可执行文件；
- 不改变现有内置扫描器（含 Nuclei 封装）的行为；
- 不在本文定义最终 Master API / ETL 字段（Master 接口规范待统一规划）；
- 不在本次任务写代码；不实现 skill 扫描工具本身。

### 1.4 与现有设计的关系

现有 [`设计演进记录.md`](./设计演进记录.md) 已确定：

- 生态依赖能力采用 **外部工具调用（Wrapper）**；
- 引入 **Provider 模式**，允许原生实现和外部工具封装共存；
- 遵循 “Battery Included, but Plug-in Compatible” 的单文件部署理念。

本设计是这组原则的延伸：**内置能力优先原生实现，外部工具作为可插拔扩展**。Nuclei 封装（VulnScanner）是内置的外部工具适配器；本文讨论的是更通用的、用户可注册的外部工具扩展机制。

---

## 2. 概念边界与命名

| 概念 | 含义 | 当前状态 | 建议 |
|---|---|---|---|
| 内置扫描器 | 编译进 Agent 的原子扫描器 | 已实现多类 | 保持现状 |
| 内置外部工具封装 | 如 VulnScanner 封装 Nuclei，结果模型固定 | 已实现 | 保持现状 |
| `raw_cmd` / `raw_exec` | TaskType 常量 / 工具参数透传设计；目前只有常量和设计条文 | **未实现、未注册、不上报** | 不把它直接改成通用扩展接口；保留/暂缓，或后续拆分为管理员高级能力 |
| **外部工具扩展**（本文） | 管理员注册外部扫描工具，Agent 按 manifest 受控调用并解析结果 | 本设计稿，未实现 | **建议独立建模**，不要沿用“raw_cmd”这个容易误解的名字 |

### 命名建议（待确认）

- 通用能力类型候选：`TaskTypeExternalTool = "external_tool"`（或 `custom_scan`），参数携带 `tool_id`；
- 如果 skill 扫描确定长期单独建模，也可另建专门的 `TaskTypeSkillScan = "skill_scan"` / 专用 Scanner，再抽象公共外部工具执行层；
- **不建议**把用户扩展能力继续称为 `raw_cmd`：`raw_cmd` 的字面含义是任意命令执行，难以表达“受控的外部工具扫描扩展”，也容易造成安全预期混乱；
- 最终名称和 Master scan_type 需在设计评审时确定；Master 侧接口未定前，不在 Agent 侧先造一个 Master 不认识的动态能力名。

---

## 3. 设计原则

1. **声明式优先**：工具通过 manifest 描述，不把每个外部工具都硬编码进 Agent。
2. **通用执行器**：参数校验、子进程调用、超时/取消、输出解析统一实现，工具差异由 manifest 和 parser 承担。
3. **结构化输入/输出**：目标、参数、结果都有明确契约；工具输出必须经过 parser 验证。
4. **默认安全**：默认关闭、显式启用、本地管理员批准、最小权限；无 shell；不自动下载。
5. **能力可发现**：扩展注册后可枚举；是否上报给 Master、如何上报，取决于 Master 统一契约。
6. **失败要显式**：启动失败、非零退出、超时、输出非法等都明确报错，绝不返回假成功/假结果。
7. **可审计**：记录工具身份、版本/哈希、参数摘要、耗时、退出码、输出摘要。
8. **本地先行**：先做 Agent 本地扩展 MVP；需要 Master 调度时再按统一接口规划接入能力上报与任务下发。

---

## 4. 总体架构

### 4.1 分层

建议在 `internal/core/` 下新增独立扩展域（包名暂定，最终以实现评审为准）：

```text
internal/core/extension/        # 暂定：外部工具扩展域；具体包结构待实现时定
├── manifest/                  # Manifest 结构、加载、校验
├── registry/                  # 已注册工具目录、查找、状态、安装信息（只读清单）
├── runner/                    # ExternalToolScanner（实现 runner.Runner）；调度/并发/取消
├── invoke/                    # 构造 argv、runner 工作目录、临时输入、子进程执行
└── parser/                    # 输出适配器接口及具体 tool parser
```

职责：

| 组件 | 职责 |
|---|---|
| **Extension Manifest** | 描述工具身份、版本、可执行文件、参数 schema、输入方式、输出解析器、资源限制、信任信息 |
| **Extension Registry** | 管理已注册工具（按 `id`/版本查找），校验 manifest，提供列表/校验/重载等本地管理能力 |
| **ExternalToolScanner** | 实现 `Runner` 接口；根据 `Task` 的 `tool_id`/参数选择工具，调度并汇总结果 |
| **Invoker** | 构造 argv 数组、准备临时输入文件、以 `exec.CommandContext` 运行；禁止 shell 字符串拼接 |
| **Parser** | 把工具输出转成统一结果（`TaskResult.Result` 的 `attributes`/`evidence`），校验输出格式 |
| **Capability Registry** | 维护“当前 Agent 有哪些能力”；与 RunnerManager/Factory 联动（如后续接入 Master） |
| **本地管理接口/CLI** | 列出/校验已注册工具、查看版本与状态；Phase 1 可由本地文件管理，不急于做远程安装 |

### 4.2 执行流程

```text
CLI / 任务输入（tool_id + 目标 + 参数）
        │
        ▼
RunnerManager（后续接入）或本地 ExternalToolScanner
        │
        ▼
Extension Registry 查找 manifest → 校验参数（schema）
        │
        ▼
Invoker：准备目标/参数文件 → 构造 argv → 启动子进程（无 shell）
        │
        ▼
进程退出：收集 stdout/stderr、退出码、耗时、输出大小
        │
        ▼
Parser（按 manifest 指定的 parser/version）→ 结构化结果
        │
        ▼
TaskResult / 本地报告（attributes + evidence + 工具元信息）
```

### 4.3 与现有 Runner / CLI / 旧 executor 的关系

- 若之后接入统一入口，外部工具扩展应实现现有 `Runner` 接口，并可由 `RunnerManager` 注册；
- 参数结构沿用 `options.*Options` → `ToTask()` 模式，CLI 子命令风格与现有 `scan <module>` 一致；
- 现有 `internal/executor/*`（nmap/masscan/nuclei/system 等）是**未接入 app 的旧执行器骨架**，不是 `raw_cmd` 实现；后续实现外部工具层时，需先评估是否复用其 command/parser 抽象，避免出现第三套执行层；
- 当前 `internal/core/scanner/vuln`（Nuclei 封装）是“特定工具专用适配器”的参考实现，但外部工具扩展应抽取通用执行/解析框架，避免每个新工具都复制整个扫描器。

---

## 5. Manifest 与契约草案

> 以下为讨论用草案，字段名、目录和格式后续评审确定；不代表最终实现约定。

### 5.1 Manifest 示例（skill-scan，示意）

```yaml
id: skill-scan
name: Skill Scanner
version: 1.0.0
description: 用户提供的 skill 扫描工具（示例名称/命令待确认）

executable: /opt/neoscan/tools/skill-scan/skill-scan

# argv 模板；占位符只能来自允许列表，不经 shell
args:
  - "--targets"
  - "{targets_file}"
  - "--output"
  - "{output_file}"
  - "--profile"
  - "{profile}"

input:
  mode: targets_file        # targets_file | stdin | argv（具体支持范围待定）
  format: text              # 每行一个目标
  target_types:
    - ip
    - host
    - url

params:
  - name: profile
    type: enum
    values: [fast, full]
    default: fast

output:
  format: json              # 输出格式
  parser: skill-scan/v1     # Agent 内置 parser 标识 + 版本

limits:
  timeout: 10m
  max_output_bytes: 10485760
  concurrency: 1

trust:
  sha256: "<工具可执行文件的 SHA-256，待补充>"
```

**说明**：

- `executable` 必须是绝对路径且在受控目录中；禁止 shell 元字符/相对路径/通配符；
- 参数通过 argv 数组传入，`args` 中的占位符只允许 manifest 声明过的字段；
- 目标列表经 Agent 创建的临时文件传入（或 stdin，后续定）；临时目录权限受限并在任务结束后清理；
- `params` 是 Master/CLI 可传入的参数 schema，需做类型、枚举、长度/格式校验；
- 工具输出必须由 parser 校验后转换为结构化结果；parser 的标识/版本与 manifest 绑定；
- 安全与信任字段（SHA-256、签名）在 Phase 1 可先做本机校验，后续再增强。

### 5.2 输入/输出契约（建议）

**输入**：目标列表 + 工具参数。目标只来自任务输入/授权范围，不允许外部工具自行扩展目标。

**输出**（示意 JSON，具体以 skill 扫描输出契约定稿为准）：

```json
{
  "version": 1,
  "findings": [
    {
      "target": "example.com",
      "type": "skill",
      "title": "示例发现",
      "severity": "low",
      "evidence": {}
    }
  ]
}
```

Parser 最终输出给上层的统一结果建议包含：

- 标识：`tool_id`、`tool_version`、`parser_version`；
- 任务信息：目标、开始/结束时间、退出码、耗时；
- 结果：`attributes`（结构化发现）+ `evidence`（原始输出摘要/文件哈希，可选）；
- 错误/状态：明确区分执行失败、超时、解析失败、无结果；
- 原始 stdout/stderr 不直接塞入核心结果，按大小限制保存为 evidence 或日志。

> 注意：`skill` 扫描是否对应新的结果类型、是否需要 Master 新资产表/ETL，尚待确认；未确认前不臆造 Master ETL 字段。

### 5.3 CLI / Task 参数提案

```text
# 仅示意，最终参数名待评审
neoAgent scan external --tool skill-scan --target example.com --param profile=fast
```

候选任务参数（Agent 内部提案）：

- `tool_id`：扩展工具标识（如 `skill-scan`）；
- `tool_params` / 工具专属参数：按 manifest 的 `params` schema 校验；
- 目标/候选输入：沿用 Agent 的任务目标承载方式（具体 Master 字段待 Master 接口规范统一后确定）。

本地管理能力（可选，Phase 1 可先不做复杂命令）：

- 列出已注册工具/版本/状态；
- 校验 manifest 与可执行文件（存在、权限、哈希）；
- 重新加载扩展列表（如需）。

---

## 6. 安全、治理与合规

外部工具由用户下载/安装，必须视为**不受 Agent 完全信任的组件**。安全设计至少覆盖：

### 6.1 信任与安装

1. **默认关闭**：外部工具扩展默认未启用，需本地管理员显式配置；
2. **本地注册制**：只允许执行 manifest/allowlist 中登记的工具，禁止任意路径；
3. **管理员批准**：工具安装/升级需管理员确认；Phase 1 不做自动下载/自动更新；
4. **完整性校验**：可执行文件路径、属主/权限、SHA-256；后续增强签名/签名清单；
5. **文件位置**：可执行文件位于受控目录，禁止相对路径、世界可写目录、符号链接逃逸（实现时注意解析真实路径）；
6. **版本固定**：manifest 记录版本和哈希，升级需重新审批。

### 6.2 执行约束

- **禁止 shell**：使用 `exec.CommandContext` + argv 数组；不把用户输入拼进命令字符串；
- **参数校验**：按 manifest schema 校验，限制长度/字符集/枚举；占位符白名单替换；
- **环境隔离**：清理/限制环境变量，不传递 Agent Token、密钥等敏感信息；
- **最小权限**：优先以低权限用户运行，不要求 root；容器/WASM/独立账号等沙箱作为后续增强；
- **资源限制**：超时、并发上限、输出大小上限、进程树/子进程清理（必要时设置进程组）；
- **工作目录**：受限工作目录/临时目录，任务结束清理；
- **取消传播**：任务取消/超时要终止子进程，并识别超时与普通失败。

### 6.3 授权与审计

- 调用外部工具前仍需经过 Agent 既有的授权/目标范围校验，不能因为“用户装了工具”就绕过项目 scope；
- 工具风险等级可配置（只读扫描/主动扫描/高影响），高风险工具默认禁用或需要额外确认；
- 审计日志记录：工具 id/版本/哈希、目标摘要、参数（敏感值脱敏）、退出码、耗时、输出大小/哈希、parser 版本；
- 日志不能记录明文密钥或完整敏感输出；
- 结果存储与展示复用 Master 的权限模型（后续接入时）。

### 6.4 失败处理

- 启动失败、文件缺失、校验失败、非零退出、超时、输出非法、输出超限：**明确返回错误/失败状态**；
- 不得返回 `200 success` 或空成功结果冒充成功；
- 是否重试由工具/任务策略决定，默认不放大失败；避免重复执行有副作用的外部工具；
- 部分结果（parsed 成功但进程退出非零）需要明确标记为部分/失败，不静默忽略。

### 6.5 `raw_cmd` 的定位

- 现有 `TaskTypeRawCmd` 保持未实现、未注册、不上报；
- 不建议将通用扩展建立在 `raw_cmd` 的“任意命令”语义上；
- 如未来确需管理员级原始命令执行，应单独设计、单独授权、默认关闭，并与外部工具扩展分开命名/建模。

---

## 7. Master 对接边界（待后续统一规划）

当前 `TaskSupportFor` 基于已注册 Runner 的固定 Core `TaskType` 列表生成 Master `scan_type`；Master 的 `scan_types` 也仍是既有枚举。因此动态外部工具**不能直接自行生成一个 Master 不认识的 `scanType` 就上报**。

后续在 Master 接口规范统一规划时，建议评估两种方案：

| 方案 | 做法 | 优点 | 待确认点 |
|---|---|---|---|
| A. 通用能力类型 | 新增 `external_tool`（或类似）scan type，参数带 `tool_id`，结果通用结构 | Master 不需要为每个工具新增枚举 | Master 如何校验参数、如何 ETL 不同工具结果 |
| B. 每个扩展声明已约定的 scan type | manifest 声明 `skill_scan` 等，Master 显式支持该 scan type 与结果 schema | 调度/结果/ETL 语义清晰 | 每个新工具需 Master 侧配合定义 |

本设计建议：

1. **Phase 1 先做 Agent 本地扩展 MVP**（CLI/本地执行 + mock 工具测试），不急着让 Master 调度；
2. Master 接口统一规划时，把“扩展工具能力注册/上报、任务字段、参数、结果、ETL/资产表”一起纳入；
3. 契约确定后，扩展能力和内置能力一样正常注册、上报 `TaskSupport`/能力列表，**不要隐藏**；但在此之前不自行编造 Master 不认识的 `scanType`；
4. Master 对 `skill` 扫描结果是否需要专门资产表/ETL 尚未确定，不能先写死。

> 这与 `proxy_scan` 的教训一致：**注册/上报必须有明确契约；不接入扫描流程不等于不注册/不上报。** 外部工具扩展只是目前尚无 Master 契约，因此本地 MVP 和 Master 注册分阶段推进。

---

## 8. 分期实施建议（暂不启动）

- **Phase 0（本文）**：设计稿/评审；明确 skill 扫描工具的命令、输入输出、许可与安全边界；
- **Phase 1**：本地扩展 MVP：
  - manifest 结构与校验；
  - Registry + Invoker（无 shell）+ Parser 接口；
  - 一个 mock 外部工具（测试用）跑通成功/失败/超时/非法输出/取消；
  - 本地 CLI 或最小执行入口（参数名待定）。
- **Phase 2**：skill 扫描试点：
  - 若用户确认工具及其输入/输出，写正式 manifest 和 parser；
  - 真实工具端到端验收（本机安装，不走公网自动下载）；
  - 结果模型评审（是否需要新结果类型/Master ETL 字段）。
- **Phase 3**：接入 RunnerManager / Factory / 能力注册表；
  - 在 Master 接口统一规划后，补扩展能力上报与任务下发；
  - 确认是否需要动态 `scan_type` 或通用 `external_tool`。
- **Phase 4（可选）**：安全与治理增强：
  - 签名校验、容器/WASM 沙箱、长驻 sidecar/JSON-RPC、工具包安装/升级管理。

每个阶段都遵循开发进度文档的逐项验收流程；本阶段**只完成 Phase 0 的设计稿**。

---

## 9. 测试计划（未来实现时）

不依赖真实 skill 工具，使用本地 mock 可执行程序（测试辅助脚本/二进制）与 `t.TempDir()`：

1. **Manifest**：合法/非法字段、缺 executable、相对路径、非法参数 schema、哈希不匹配；
2. **参数校验与 argv 构造**：枚举/类型/长度校验；参数注入（如 `; rm -rf`、引号、换行、路径穿越）不会进入 shell；
3. **执行**：退出码 0/非 0、启动失败、超时、ctx 取消、输出超限、stderr 诊断；
4. **Parser**：合法 JSON/JSONL、非法输出、缺字段、未知字段、部分输出、版本不匹配；
5. **结果与错误**：明确失败状态，无假成功；工具元信息/耗时/证据字段正确；
6. **安全**：不执行未注册工具、不使用 shell、不泄露敏感环境变量、临时文件清理、并发/竞态（`-race`）；
7. **CLI/本地集成**：使用 mock 工具跑通帮助、执行和输出；
8. **回归**：现有内置扫描器、`RunnerManager`、`TaskSupportFor` 不应被破坏。

---

## 10. 待评审 / 待补充问题

1. **范围**：外部工具只用于 Agent 本地 CLI/管理员执行，还是也要 Master 下发调度？（决定后续是否要 Master 契约）
2. **命名**：通用 `external_tool` 还是独立 `skill_scan`？是否废弃/保留 `raw_cmd`？保留的话仅作为管理员高级能力吗？
3. **skill 扫描工具信息**：具体工具名称、CLI 用法、输入/输出格式、是否需要特殊权限、二进制来源/许可；目前仓库中未见对应实现或文档，需要后续提供。
4. **Manifest**：YAML/JSON？放哪个配置目录？是否需要本地管理命令？是否需要热加载？
5. **结果契约**：skill 扫描结果映射到现有结果类型，还是新结果类型？Master ETL/资产表如何承接（Master 接口待统一规划）？
6. **信任模型**：只允许管理员安装的受信工具，还是允许普通用户下载第三方工具？是否强制签名/容器沙箱？
7. **执行形态**：先做一次性二进制调用，还是需要长驻 sidecar/RPC？建议 Phase 1 先一次性调用。
8. **旧 executor**：`internal/executor/*` 是复用其 command/parser 抽象，还是后续清理？实现前需评估，避免重复建设。

---

## 11. 参考

- [`Agent指令集规范.md` §5.1 工具透传 (raw_exec)](../指令集规范/Agent指令集规范.md)
- [`设计演进记录.md`](./设计演进记录.md)：外部工具调用（Wrapper）/ Provider 模式 / “Battery Included, but Plug-in Compatible”
- [`全局能力工厂与统一治理架构设计.md`](./全局能力工厂与统一治理架构设计.md)：Factory / Capability Registry
- [`第三方扫描工具调用.md`](../../第三方扫描工具调用.md)
- 代码现状：`neoAgent/internal/core/model/task.go`（`TaskTypeRawCmd` 仅常量）；`neoAgent/internal/executor/`（旧执行器骨架，未接入 app）
- 开发进度：`neoAgent/docs/开发进度.md` §0.9
