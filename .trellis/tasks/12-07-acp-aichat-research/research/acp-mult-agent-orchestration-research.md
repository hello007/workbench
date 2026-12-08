# ACP 多 Agent 编排对 WorkBench AI 对话功能增强调研报告

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | 调研范围与信息源 |
| 3 | ACP v1 子会话与交互语义 |
| 4 | t3code 跨 Agent 委派机制 |
| 5 | Orca 多 Agent 编排机制 |
| 6 | WorkBench AI 对话现状与能力映射 |
| 7 | 可借鉴点分层建议 |
| 8 | 明确不迁移项 |
| 9 | 风险登记 |
| 10 | 总结 |

## 1. 摘要

本次调研确认：调研语境中的 ACP 指 **Zed 的 Agent Client Protocol**（`agentclientprotocol.com`），不是 IBM/BeeAI 已归档的 Agent Communication Protocol。ACP v1 已标准化 `subagents`（子会话）语义，覆盖子会话公告、父子消息、工作态、取消级联、成本口径与断线恢复；这意味着上一轮「ACP v1 无多 Agent 编排等价字段」的判断需要修正。准确边界是：ACP v1 提供的是**宿主与 Agent 之间的客户端侧交互契约**，不提供 WorkBench 当前依赖的 claude 私有能力，例如 `--resume`、`--json-schema` 结构化输出、`result` 中的成本/用量字段、`chat-question` 围栏以及 `--permission-prompt-tool stdio` 控制协议。

t3code 与 Orca 的源码进一步确认，多 Agent 编排的工程关键不在协议帧，而在四件事：**任务委派边界、上下文传递、状态回填、幂等与取消**。t3code 通过内部 MCP 暴露 `delegate_task` / `task_status` / `task_cancel` / `t3_thread_*` 工具面，由 `ThreadManagementService` 统一承担线程查找、发送模式、wait 轮询与中断选择；子线程只接收任务 prompt 与可选角色，不复制父会话历史。Orca 以 worktree 为隔离边界，通过 CLI/守护进程把协调者与 worker 连接起来，覆盖 task DAG、ask/reply、decision gates 与 `worker_done`/escalation。

对 WorkBench 的结论是：**不替换现有 claude stream-json 通道，不直接引入社区 Go ACP SDK，不整体移植 t3code/Orca 服务端代码**。推荐按三层推进：P0 引入 ACP 风格的子会话投影与能力协商，解决父子关系、事件维度、恢复语义与成本口径；P1 增加对话内委派工具面与幂等 requestId；P2 再评估多 provider 接入与 worktree 隔离。全程保留 claude 原厂通道为默认，避免丢失现有已验证能力。

## 2. 调研范围与信息源

### 2.1 已确认的调研口径

| 编号 | 问题 | 确认口径 |
|---|---|---|
| 1 | ACP 定义 | Zed 的 Agent Client Protocol |
| 2 | SDK 范围 | t3code/Orca 内部编排包为主；第三方 ACP SDK 仅盘点，不直接引入 |
| 3 | AI 对话边界 | 以 `ChatService` 为主，`AiFunctionService` 为可选下游执行面 |
| 4 | 增强目标 | 对话内委派/编排与多 provider 接入都要，分阶段；本轮不做 PoC |
| 5 | 资料获取方式 | 按公开一手文档与已下载源码核验，不依赖未完成压缩包 |

### 2.2 一手信息源清单

| 来源 | 本地路径 / 地址 | 用途 | 状态 |
|---|---|---|---|
| ACP 官方规范仓库 | `D:/workspace/workspace_ai/github/loop/agent-client-protocol/` | 协议方法、能力、子会话、权限、eliciation、取消语义 | 完整克隆，commit `6ef7ceb`（2026-12-07） |
| ACP 概览 | `docs/protocol/v1/overview.mdx` | 通信模型、消息类型、Agent/Client 方法面 | 已读 |
| ACP 初始化 | `docs/protocol/v1/initialization.mdx` | 能力协商、必需/可选能力规则 | 已读关键段 |
| ACP 子会话 | `docs/protocol/v1/subagents.mdx` | 子会话公告、消息、状态、取消、恢复、成本 | 已读全篇 |
| ACP 工具调用 | `docs/protocol/v1/tool-calls.mdx` | 权限请求、选项语义、安全约束 | 已读关键段 |
| ACP Elicitation | `docs/protocol/v1/elicitation.mdx` | 结构化表单/URL 交互、敏感信息禁令 | 已读全篇 |
| ACP Prompt Turn | `docs/protocol/v1/prompt-turn.mdx` | 会话级消息、usage_update、stop reason | 已读关键段 |
| ACP 社区 SDK | `docs/libraries/community.mdx` | Go SDK 选型现状 | 已读全篇 |
| t3code 编排文档 | `_refs/t3code-v0.1.11/docs/orchestration-v2/orchestrator-mcp-server.md` | 委派工具面、生命周期、幂等、权限策略 | 已下载 |
| t3code 契约 | `_refs/t3code-v0.1.11/packages/contracts/src/orchestratorMcp.ts` | `delegate_task` 输入/输出 schema | 已下载 |
| t3code 服务源码 | `_refs/t3code-v0.1.11/apps/server/src/mcp/OrchestratorMcpService.ts` | MCP 服务方法面 | 已下载 |
| t3code 线程服务源码 | `_refs/t3code-v0.1.11/apps/server/src/orchestration-v2/ThreadManagementService.ts` | 线程查找、发送模式、wait、中断 | 已下载 |
| Orca skill | `_refs/orca-main/skills/orchestration/SKILL.md` | 协调者/worker 分工边界 | 已下载 |
| Orca README | `_refs/orca-main/README.md` | worktree、CLI、Chat/Terminal 互切 | 已下载 |
| Orca LICENSE | `_refs/orca-main/LICENSE` | 许可证核验 | 已下载，MIT |
| t3code LICENSE | `_refs/t3code-v0.1.11/LICENSE` | 许可证核验 | 已下载，MIT |
| WorkBench AI 对话契约 | `docs/spec/ai-chat-service.md` | 本仓能力基线 | 已读 |
| WorkBench 对话模型 | `model/chat_session.go` | 数据结构基线 | 已读 |
| WorkBench 对话服务 | `service/chat_service.go` | 进程模型、审批、轮次链基线 | 已读 |

### 2.3 不做依据的资料

以下资料不作为结论依据：

- 二手文章中的 star 数、模型名称、许可证说法；
- 未完整下载并已删除的 `_archives/t3code.tar.gz`、`_archives/orca.tar.gz`；
- ACP v2 draft/HTTP/WebSocket 远程传输相关设计。

## 3. ACP v1 子会话与交互语义

### 3.1 协议骨架

ACP 使用 JSON-RPC 2.0，消息分为 request-response 的 Method 与单向 Notification。典型生命周期为：`initialize` → 可选 `authenticate` → `session/new` 或 `session/load` → `session/prompt` → 多次 `session/update` → 可选权限请求/取消 → prompt 响应带 `stopReason`。

Agent 基线方法包括 `initialize`、`authenticate`、`session/new`、`session/prompt`；可选方法包括 `session/load`、`logout`、`session/set_mode`。Client 基线方法是 `session/request_permission`；可选方法包括 `fs/read_text_file`、`fs/write_text_file`、`terminal/*`、`elicitation/create`。`session/update` 是 Agent 向 Client 发送的核心通知，承载文本块、思考块、工具调用、计划、可用命令、模式变更、用户提示、上下文压缩、用量更新和子会话信息。

### 3.2 子会话是关键修正点

ACP v1 的 `subagents` 章节定义了完整子会话语义：

| 语义 | 规范事实 | 对 WorkBench 的映射启示 |
|---|---|---|
| 能力声明 | Client 在 `initialize` 中声明 `clientCapabilities.subagents`；省略/null=不支持，`{}`=支持。Agent 没有对应 capability，靠首个 `subagent_update` 告知 | 本仓可在本地能力清单中增加 `subagents` 开关，无需接入完整 ACP 传输 |
| 公告 | `subagent_update` 外层 `sessionId` 为父，内层 `update.sessionId` 为子；首个公告必须先于任何带子 ID 的请求或通知 | `ChatTaskState` / `ChatSession` 需要显式父子关系，事件必须带 sessionId 维度 |
| 嵌套 | 子可再建子，任意深度；一子一父；禁止成环；子 ID 标识会话而非单次任务 | 本仓若支持委派，父子关系应建模为会话树，不是一次性 task 关系 |
| 事件流 | 子会话消息/思考/计划/工具调用使用普通 `session/update`，仅 `sessionId` 不同；父子更新可交错但各会话内有序 | 现有 `chat-task:output` 仅带 `taskId`/`chatSessionId`，不足以表达子会话流 |
| 受限方法 | Client 只能对子会话发 `session/cancel`（需子声明 `cancel`）；不能对子发 `session/prompt`、`session/load`、`session/resume`、`session/close` 等 | 委派子任务不应开放「直接给子会话发消息」入口，须经父代理 |
| 父子消息 | `session_message` / `session_message_chunk` 带 `senderSessionId`/`recipientSessionId`/messageId；不得伪造成 `user_message_chunk` | 本仓 `ChatMessage.Role` 只有 user/assistant，需新增「来自其他会话」语义 |
| 工作态 | `running` / `requires_action` / `idle` / `unknown`；`idle` 可带 `stopReason`，包括 `cancelled`/`error`；`idle` 不结束关联 | 本仓 `ChatTaskState` 当前只有 `running`/`queued`，需扩状态与 stopReason |
| 取消 | 父 prompt 结束不代表子结束；取消父会话会级联取消其正在等待的后代；不等待的后代可继续 | `CancelChatTask` 需要区分「取消本轮」与「级联取消所等待的子任务」 |
| 成本 | 祖先 `cost` 已包含后代，Client 禁止累加；上下文 `used`/`size` 不跨会话累加 | 本仓 M4 AI 成本统计若引入子任务，必须防重复计数 |
| 恢复 | `session/load` 或 `session/resume` 时 Client 必须丢弃子状态与能力；祖先优先重新公告；响应前的 subagent_update 视为历史 | `restoreChatTaskState` 需要恢复父子关系，但不能把历史能力态当作当前态 |
| 断线 | 连接结束后不得把子会话最后 `running`/`requires_action` 当作当前态 | 前端恢复 UI 需增加「未知/断开」展示，不能沿用 in-flight 样式 |

### 3.3 Elicitation 与权限语义

ACP `elicitation/create` 支持 form 与 url 两种模式。form 模式使用受限 JSON Schema，适合收集非敏感结构化信息；url 模式用于 OAuth 等外部交互。规范明确：**form 模式不得索取密码、API Key、Token、私钥、恢复码、支付凭据**；敏感交互必须使用 url 模式，且 Client 不得预取 URL，必须展示完整 URL 并获得用户同意。

权限请求 `session/request_permission` 提供四种选项 kind：`allow_once`、`allow_always`、`reject_once`、`reject_always`。规范特别说明：**记住的决策由 Agent 拥有**，Client 仅通过 `kind` 和 `name` 提供 UI 提示，不能把策略本身交给前端。取消 prompt turn 时，Client 必须以 `cancelled` outcome 响应待决权限请求。

### 3.4 Go SDK 现状

ACP 官方一等 SDK 覆盖 TypeScript、Rust、Python、Kotlin、Java。Go 语言在官方 `docs/libraries/community.mdx` 中归为社区实现，列出 `coder/acp-go-sdk`、`spachava753/acp-sdk`、`acp-go` 等多个包。结论：**Go SDK 可用于快速试验，但不宜作为 WorkBench 的长期契约真相源**。本仓已有 `processFactory` 与参数组装扩展点，更适合自建薄适配层。

## 4. t3code 跨 Agent 委派机制

### 4.1 分层链路

t3code 的编排不是 provider-native sub-agent API，而是 app-owned 的 V2 编排：

```text
provider model
  -> MCP tools/call delegate_task
  -> authenticated OrchestratorMcpService
  -> shared ThreadManagementService
  -> V2 delegated_task.request command
  -> child thread + child run
  -> parent app_owned subagent projection
  -> parent/child execution nodes
  -> consumed subagent_spawn context transfer
  -> normal provider effect and runtime ingestion
  -> child run reaches a terminal state
  -> parent subagent/node/turn item finalized
  -> consumed subagent_result context transfer
  -> wait result or later task_status result
```

`ThreadManagementService` 是 WebSocket 命令与 MCP 的共享服务边界，负责线程查找、列表、发送模式选择、durable send 后置条件、wait 轮询与中断选择；`OrchestratorV2` 保留为底层命令/事件处理器。传输适配层只做认证、输入解析和响应整形。这一分工对本仓的启示是：**新增委派能力时应先定义统一的服务边界，避免把 WebSocket、桌面绑定、浏览器通道各自接一遍业务逻辑**。

### 4.2 委派输入与状态

`delegate_task` 的输入字段包括：

| 字段 | 含义 |
|---|---|
| `task` | 发给子线程的任务 prompt |
| `target` | 目标 provider / model / runtime / environment，可继承父线程 |
| `title` | 显示名称 |
| `role` | `implementation` / `research` / `review` / `design` / `test` / `general` |
| `isolation` | `shared` 或 `worktree` |
| `mode` | `async` 或 `wait` |
| `timeoutMs` | `wait` 模式超时，最多 45 秒；超时不取消子任务 |
| `clientRequestId` | 调用方稳定请求 ID，用于幂等 |
| `runtimeMode` | 运行模式，只能等于或窄于父 |
| `interactionMode` | 交互模式，只能等于或窄于父 |

子任务状态集合为：`queued`、`starting`、`running`、`waiting`、`completed`、`failed`、`cancelled`、`interrupted`。`waitTimedOut` 与 `hasPendingQuestion` 是结果标志，不改变子任务终态。

### 4.3 上下文与幂等边界

t3code 明确规定：子线程只收到任务 prompt 和可选 role instruction，**父会话历史不会复制到子线程**。需要续问同一子线程时，使用 `t3_thread_send` 在 `childThreadId` 上开新任务；原任务完成后，续问不会重开已完成任务或改写已发布结果。

幂等依赖 `clientRequestId`：同一请求 ID 派生稳定的 command/thread/message ID，重试同一调用返回同一份 durable work；不带请求 ID 则生成新键并创建新工作。权限策略要求子 runtime/interaction mode 不得高于父，目标 provider 必须 enabled、installed、available、authenticated 且有 V2 adapter。

### 4.4 子任务问题的回填

t3code 观察到一个重要 UX 风险：用户很少盯子线程，子线程发起 `user_input` 请求可能无人应答。因此当子线程打开 pending user_input 请求时，父线程会收到通知，父可 steer 当前轮或排队通知用户；但该通知**不路由审批**，因为审批工具不能替父应答，必须在子线程读取完整请求后处理。这一点对本仓极有价值：AI 对话里的子任务问题应回填到父会话，但审批必须保持在产生工具调用的子会话上下文。

## 5. Orca 多 Agent 编排机制

### 5.1 定位与能力

Orca README 与 skill 描述显示，其定位是把大任务交给一个协调者 Agent，由协调者拆分工作、在独立 workspace/worktree 启动 worker Agent，再把结果带回。交互上支持 Chat UI 与原生终端无损互切；执行上支持本机或远端 SSH/云 VM；扩展上提供 CLI、守护进程、定时自动化、浏览器与 Computer Use。

### 5.2 skill 边界

Orca 的 `orchestration` skill 覆盖：

- 监督式 worker 协调；
- 线程消息、阻塞式 ask/reply；
- task dispatch；
- `worker_done` / escalation 等待；
- task DAG；
- decision gates；
- coordinator loop。

`orca-cli` skill 负责：

- worktree 管理；
- worker 启停；
- 终端读写/等待；
- 「无需结果回传」的 handoff；
- 浏览器和自动化 CLI 操作。

关键约束是：**不要把 Orca worker 替换成普通 subagent tool**。这说明 Orca 把 worker 视为有独立工作区、独立终端与独立生命周期的执行实体，而非同一上下文里的函数调用。

### 5.3 许可证核验

Orca `LICENSE` 为 MIT License，Copyright (c) 2026 Lovecast Inc.；t3code `LICENSE` 为 MIT License，Copyright (c) 2026 T3 Tools Inc.。二手资料中关于 Orca 为 AGPL-3.0 的说法不采信。许可证允许借鉴设计思路，但本仓不复制源码。

## 6. WorkBench AI 对话现状与能力映射

### 6.1 当前基线

本仓 `ChatService` 已是持续会话进程模型：

- 每会话一个常驻 claude 进程；
- stdin/stdout 使用 claude `stream-json`；
- 运行中插话通过 Go 侧 FIFO 排队注入；
- 权限审批通过 `--permission-prompt-tool stdio` 与 `control_request`/`control_response`；
- 中断通过 `control_request/interrupt`，不杀进程；
- 进程槽位上限 4，空闲/超时回收；
- 事件前缀 `chat-task:*` 与 `chat-approval:*`；
- 会话索引在 `sessions.json`，消息在 `messages/<sessionId>.json`；
- `restoreChatTaskState` 用于面板切回时恢复轮次注册表。

### 6.2 能力映射矩阵

| ACP / t3code 能力 | WorkBench 当前状态 | 差距 | 建议层级 |
|---|---|---|---|
| `initialize` 能力协商 | 无统一能力清单；`DiscoverChatClis()` 是白名单发现 | 缺能力字段、降级规则 | P0 |
| `session/new` / `session/load` | 会话 CRUD + `--resume` + 冷恢复 | 语义已覆盖大部分，但缺父子关系恢复 | P0 |
| `session/prompt` 与串行 turn | `RunChat` + FIFO 排队 | 已有，需补稳定 requestId | P1 |
| `session/update` 结构化 update | `chat-task:output` 仅 text/thinking | 缺 tool_call/plan/state/usage 判别字段 | P0 |
| `session/request_permission` | `chat-approval:request` + `RespondChatApproval` | 现有 allow/deny 可用，缺三态与授权 scope | P0 |
| `session/cancel` | `CancelChatTask`，执行中 interrupt、排队中摘除 | 缺子任务级联与 not_interruptible 分类 | P0/P1 |
| `subagents` 子会话 | 无父子会话模型 | 缺公告、状态、父子消息、成本口径、恢复 | P0/P1 |
| `elicitation/create` | `chat-question` 围栏卡片 | 缺 decline/cancel、敏感信息禁令、schema 约束 | P2 |
| `usage_update` | `ContextTokens` 与 result metrics | 缺子会话成本口径约束 | P0 |
| `delegate_task` | 无 | 缺委派工具面、角色、状态、结果回填 | P1 |
| `clientRequestId` 幂等 | taskID 一次性 | 缺调用方稳定 ID 与断线对号 | P1 |
| worktree 隔离 | 仅 dashboard 读状态，Go 侧无创建/清理能力 | 全新能力，成本高 | P2 |
| 多 provider 接入 | launcher 决定可执行文件，参数恒按 claude 协议组装 | 缺能力探测与适配器边界 | P2 |
| 浏览器事件同步 | `applySink` + WSHub seq 已覆盖八服务 | 新增服务/事件必须同步 | 全程约束 |

## 7. 可借鉴点分层建议

### 7.1 P0：低风险契约化

| 建议 | 来源 | 本仓落点 | 同步点 |
|---|---|---|---|
| 能力协商清单 | ACP `initialize`、t3code Registry 策略 | `DiscoverChatClis()` / `ResolveChatCommand` 增能力字段；未知能力忽略不崩 | `model/` 变更需 wailsjs 三处同步 |
| 子会话投影 | ACP `subagents` | `ChatSession` 增父子关系；`ChatTaskState` 扩 `waiting`/`requires_action`/`stopReason` | 跨层契约、事件文档 |
| 结构化事件面 | ACP `session/update` | `chat-task:output` 保留 text/thinking，同时增可判别 update 字段 | `web_serve.go applySink`、WSHub seq |
| 权限三态与 scope | ACP `session/request_permission` | `RespondChatApproval` 保持二值兼容，内部记录 allow_always scope | 错误码三处同步 |
| 成本不重复计数 | ACP `usage_update` | 祖先成本包含后代，统计层禁止累加 | `dashboard-metrics.md` 口径核对 |
| 恢复语义 | ACP `subagents` 加载/恢复 | `restoreChatTaskState` 恢复父子关系，但不保留历史能力态 | E2E 语义锚 |

### 7.2 P1：高价值委派能力

| 建议 | 来源 | 本仓落点 | 说明 |
|---|---|---|---|
| `delegate_task` 工具面 | t3code | 新增独立委派服务，父子任务不共享历史 | 只传 task prompt + role |
| `task_status` / `task_cancel` | t3code | 父会话查询/取消子任务 | wait 超时不取消子任务 |
| 结果回填 | t3code `subagent_result`、ACP `session_message` | 子任务结果进入父会话，标注来源会话 | 不得伪装成 user 消息 |
| 稳定 requestId | t3code | `RunChat` / 委派接口增调用方稳定 ID | 重试返回同一 durable work |
| 发送模式与精细错误 | t3code `ThreadManagementService` | queued/running 扩 steered/restarted；Cancel 区分子不可中断 | 新增错误码三处同步 |
| 子任务问题通知父会话 | t3code | 子会话 pending question 回填父会话 | 审批仍在子会话上下文应答 |

### 7.3 P2：高成本或后置能力

| 建议 | 来源 | 本仓落点 | 后置理由 |
|---|---|---|---|
| Elicitation 替代围栏 | ACP `elicitation/create` | `chat-question` 卡片补 schema/decline/cancel | 前端交互改造较大 |
| worktree 隔离 | t3code / Orca | 新增 worktree 生命周期、清理、磁盘治理 | 本仓无现成能力，风险高 |
| 多 provider ACP adapter | t3code ACP Registry | 复用 `processFactory` 扩展点，claude 通道默认不变 | 需协议帧与会话适配，复杂度高 |
| task DAG / decision gates | Orca | 仅在 P1 父子任务验证后评估 | 通用 DAG 引擎成本高 |

## 8. 明确不迁移项

| 项 | 不迁移理由 |
|---|---|
| 整体替换为 ACP 传输 | 会丢失 claude 私有 `--resume`、`--json-schema`、result 成本/用量、`chat-question` 围栏与审批控制协议 |
| 直接引入社区 Go ACP SDK | 多个社区实现并存，无官方一等 Go SDK；不宜作为长期契约源 |
| ACP v2 draft / 远程 HTTP/WebSocket | 规范仍为 draft；本仓浏览器通道已有认证、RPC、审计约束 |
| ACP Registry 自动安装外部 agent | 自动落盘外部可执行程序，与凭据/审计安全模型冲突 |
| Computer Use / GUI 自动化 | t3code 明确采用协议 + CLI 子进程替代；本仓无 GUI 自动化需求 |
| 复制 t3code/Orca 源码 | 两者为 TypeScript/Electron/Bun 技术栈，且本仓仅借鉴机制，不做代码移植 |

## 9. 风险登记

| 风险 | 触发条件 | 影响 | 缓释措施 |
|---|---|---|---|
| 跨层契约漏同步 | 改 `model/` struct 或 App 方法签名 | 桌面端正常、浏览器/构建失败 | 按 `cross-layer-contracts.md` 同步 wailsjs 三处 |
| 事件不达浏览器端 | 新增事件服务未补 `applySink` | 浏览器通道静默丢事件 | 新增带事件服务必须补 `web_serve.go applySink` |
| 成本重复计数 | 把子会话成本累加到父会话 | M4/M5 指标漂移 | 采用 ACP 口径：祖先成本已含后代 |
| 恢复态误判 | 把历史 `subagent_update` 当当前态 | 前端展示幽灵运行中任务 | 按 ACP 恢复规则：丢弃能力态，祖先优先重新公告 |
| 子任务审批错配 | 父会话代替子会话应答审批 | 权限上下文错位 | 问题可回填父，审批必须在子会话上下文处理 |
| 权限提权 | 子 runtime/interaction 模式宽于父 | 绕过用户审批策略 | 子模式只能等于或窄于父 |
| 幂等缺陷 | 无稳定 requestId，重试创建新任务 | 重复执行、成本增加 | 引入调用方稳定 ID |
| worktree 磁盘膨胀 | 高频创建隔离目录 | 磁盘耗尽、清理复杂 | P2 阶段单独设计生命周期与清理 |
| 过度设计 | P0 直接做 DAG/多 provider | 交付周期拉长、回归面扩大 | 严格按 P0 → P1 → P2 分层推进 |

## 10. 总结

本次调研的最大修正是：**ACP v1 已经提供完整的子会话语义**，因此 t3code 的委派机制与 ACP `subagents` 可以共同作为 WorkBench 的父子任务设计蓝本。WorkBench 当前 `ChatService` 已覆盖 ACP 客户端侧约七成语义，真正缺口集中在四点：**父子关系建模、级联取消、断线恢复、成本口径**。

推荐路径明确：先 P0 做不换传输的契约化增强，再 P1 做对话内委派与幂等，最后 P2 评估 worktree 隔离与多 provider 接入。全程保留 claude 原厂通道为默认，不引入社区 Go SDK 作为契约真相源，不执行外部 agent 自动安装，不做整体替换。

配套流程图见：

- `research/acp-parent-child-session.excalidraw.json`
- `research/t3code-delegate-task.excalidraw.json`
- `research/workbench-migration-roadmap.excalidraw.json`
