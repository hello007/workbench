# P0 子会话投影与能力协商设计（PRD）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | Research References |
| 5 | Assumptions（已确认） |
| 6 | Open Questions（已收敛） |
| 7 | Requirements |
| 8 | Acceptance Criteria |
| 9 | 技术方案：六项设计重点 |
| 10 | 技术方案：跨层契约同步清单 |
| 11 | 技术方案：测试策略 |
| 12 | Decision（ADR-lite） |
| 13 | Definition of Done |
| 14 | Out of Scope |
| 15 | 总结 |
| 16 | Technical Notes |

## 1. 摘要

本任务是 ACP 多 Agent 编排调研（A 任务）之后的 B 任务，目标是在 WorkBench 现有 AI 对话能力之上，设计 P0 方案「ACP 风格的子会话投影与能力协商」。本轮只产出需求与设计的 PRD，不写业务代码、不启动实现阶段。P0 的基线是保留现有 `claude stream-json` 通道与 `ChatService` 进程模型，不修改 `AiFunctionService`；设计重点为能力协商字段、父子会话关系、`chat-task:*` 事件的 sessionId 维度、`ChatTaskState` 状态扩展、断线恢复语义与成本不重复计数，并逐项核对跨层契约同步清单与测试策略。

四个高价值问题已按一问一答形式收敛，结论全部为 A：父子会话用纯运行时投影（Q1）、能力协商扩展 `ChatCliInfo`（Q2）、`ChatTaskState` 增 `workState` 五态 + `stopReason`（Q3）、成本口径仅定义不变量与注入样例测试（Q4）。

**落地定性（复核补记）**：P0 已落地的部分是**契约预埋**——结构/字段/统一出口/单测齐备，但生产路径中 9 处 `emitChatTaskEvent` 调用的 sessionID 恒等于 chatSessionID，`announceSubagent` 不会被触发，`chat-task:subagent` 在普通对话中不发出、`ChatService.subagents` 恒空；能力字段 `subagents` 按「本仓已接入」口径保守标 false。这是与「P0 无真实委派来源」一致的预期形态，**不得伪造子会话来源让事件发出**。P1 接真实委派工具面后才由工具面触发公告，届时父子会话能力进入生产路径。

## 2. Goal

在不替换现有推理通道、不引入 ACP 传输、不改变 `AiFunctionService` 的前提下，设计一套低风险、可增量落地的 P0 契约：让 WorkBench 的 AI 对话具备表达子会话公告、父子关系、子会话事件流、工作态与停止原因的能力，并为后续 P1 的委派工具面（`delegate_task`）与幂等 requestId 留出扩展点。

## 3. What I already know

### 3.1 用户已明确的边界

- 任务目标为 P0 设计 + PRD，**不写业务代码**。
- **不替换**现有 `claude stream-json` 通道；**不修改** `AiFunctionService`。
- 设计必须覆盖六项：能力协商字段、父子会话关系、`chat-task:*` 事件的 sessionId 维度、`ChatTaskState` 扩展 `waiting`/`requires_action`/`stopReason`、断线恢复语义、成本不重复计数。
- 必须明确跨层契约同步清单：`model/` 导出 struct、App 方法签名、`frontend/wailsjs/` 三处、错误码三处、`web_serve.go applySink`、`WSHub seq`。
- 必须明确测试策略：后端单测、前端单测、E2E 语义锚、事件恢复测试。
- 所有文档使用简体中文；一问一答，每个问题提供推荐答案。
- 不执行 `git commit` / `git push`；不运行 `task.py start`，除非用户明确确认进入实现阶段。

### 3.2 调研报告结论（A 任务）

- 调研语境中的 ACP 为 Zed 的 Agent Client Protocol；ACP v1 已标准化 `subagents` 语义，**不是**无子会话语义。
- ACP v1 提供的是宿主与 Agent 之间的客户端侧交互契约，不提供 WorkBench 依赖的 claude 私有能力：`--resume`、`--json-schema`、`result` 中的成本/用量字段、`chat-question` 围栏与 `--permission-prompt-tool stdio` 控制协议。
- 推荐路径：P0 低风险契约化 → P1 委派与幂等 → P2 worktree 隔离与多 provider；全程保留 claude 原厂通道。
- ACP 子会话关键语义：首个公告必须先于任何带子 ID 的请求或通知；一子一父、禁成环；父子更新可交错但各会话内有序；Client 对子会话只能发 `session/cancel`；工作态为 `running`/`requires_action`/`idle`/`unknown`，`idle` 可带 `stopReason`；祖先 `cost` 已包含后代，Client 禁止累加；恢复时丢弃历史子态与能力，祖先优先重新公告；断线后不得把最后 `running`/`requires_action` 当作当前态。

### 3.3 本仓代码事实（已核验）

| 事实 | 位置 |
|---|---|
| `ChatSession` 当前无父子字段；`ChatTaskState` 仅有 `taskId`/`chatSessionId`/`running`/`queued`/`claudeSessionId`/`reply`/`error`/`startedAt` | `model/chat_session.go:46`、`model/chat_session.go:61` |
| `ChatCliInfo` 仅 `{name, path}`，`DiscoverChatClis()` 为白名单 PATH 扫描，无能力字段 | `model/chat_session.go:136`、`service/chat_cli_discovery.go:30` |
| `App.DiscoverChatClis()` / `App.GetClaudeDefaultModel()` 为薄委托，无新 App 方法先例可循 | `app_chat.go:210`、`app_chat.go:218` |
| 事件序列 `chat-task:queued → started → output → done`，全部经 `emitCurrent` 投递；`done` 携带 `model.ChatTaskRunResult` | `service/chat_service.go:850`、`service/chat_service.go:1440`、`service/chat_service.go:1568` |
| `GetChatTaskState` 从 `s.turns` 在途表构建状态：执行中 `running=true`，排队 `queued=true`；轮次终态后返回 `nil` | `service/chat_service.go:1018` |
| 前端 `restoreChatTaskState()` 调 `ListChatActiveTasks('')` 覆盖本地注册表，本地有而后端查无的轮次按 done 丢失摘除并重载会话 | `frontend/src/store/aiChat.js:318` |
| `applySink` 当前覆盖八个持事件服务；新增带事件服务须补行，否则浏览器通道静默丢事件 | `web_serve.go:356`、`web_serve.go:361` |
| `WSHub.Emit` 在 `seqMu` 临界区完成「占号-入环-广播」，改 `Emit`/广播须维持锁序 | `server/ws.go:219`、`server/ws.go:222` |
| 错误码三处同步：Go 常量表 + 前端 `error.js` `ErrorCode`/`WARNING_CODES` + 文档；AI 对话域现有四码 | `model/app_error.go:70`、`frontend/src/utils/error.js:20` |
| wailsjs 生成产物三处：`frontend/wailsjs/go/main/App.js`、`App.d.ts`、`frontend/wailsjs/go/models.ts` | 目录核验 |
| M4 AI 成本口径来自 `AiTaskHistoryService.Stats`，与本次 ChatService 子会话投影不同源，需在设计中明确「不重复计数」的可验证边界 | `docs/spec/dashboard-metrics.md:27` |

## 4. Research References

- [`../12-07-acp-aichat-research/research/acp-mult-agent-orchestration-research.md`](../12-07-acp-aichat-research/research/acp-mult-agent-orchestration-research.md) — ACP v1 子会话语义、t3code 委派机制、Orca 编排机制与本仓 P0/P1/P2 映射。
- [`../12-07-acp-aichat-research/research/acp-parent-child-session.excalidraw.json`](../12-07-acp-aichat-research/research/acp-parent-child-session.excalidraw.json) — ACP 父子会话公告、消息、事件、停止与恢复约束时序图。
- [`../12-07-acp-aichat-research/research/workbench-migration-roadmap.excalidraw.json`](../12-07-acp-aichat-research/research/workbench-migration-roadmap.excalidraw.json) — WorkBench P0/P1/P2 分层路线与全程基线。

## 5. Assumptions（已确认）

- **【Q1 已确认】** P0 不新增持久化文件；父子关系与子会话状态仅作为运行时投影存在于 `ChatService` 内存与 `chat-task:*` 事件载荷，`sessions.json` schema 不变。
- P0 不实现真实委派工具面；子会话来源在设计中按「未来由 CLI/上层事件公告」建模，测试可用事件注入。
- **【Q2 已确认】** 能力协商字段扩展在既有 `ChatCliInfo` 上，复用 `DiscoverChatClis()` App 方法，不新增 RPC。
- **【Q3 已确认】** `ChatTaskState` 增 `workState` 五态 + `stopReason` 字段；断线查无/重启后轮次一律 `unknown`，不重建历史 running；浏览器 resume 补发的历史帧按 seq 判「补发」而非「当前态」。
- **【Q4 已确认】** 成本口径在 P0 只定义不变量与测试断言，不新增成本字段、不改 M4 统计源码；测试用注入样例事件验证"父成本不因包含子成本而翻倍"。

## 6. Open Questions（已收敛）

| 编号 | 问题类型 | 问题 | 结论 |
|---|---|---|---|
| ~~Q1~~ | 边界 / Preference | ~~P0 父子会话投影是纯运行时投影，还是持久化会话树？~~ | **A 纯运行时投影** |
| ~~Q2~~ | Preference | ~~能力协商字段落在既有 `ChatCliInfo`，还是新增独立能力结构？~~ | **A 扩展 `ChatCliInfo`，复用 `DiscoverChatClis()`** |
| ~~Q3~~ | 边界 / Preference | ~~断线恢复的 `unknown` 态如何表达与展示？~~ | **A `workState` 五态 + `stopReason`，补发帧不推进状态** |
| ~~Q4~~ | 边界 / Preference | ~~成本不重复计数在 P0 是「仅定义不变量」还是「引入实际成本字段」？~~ | **A 仅定义不变量 + 注入样例测试** |

四个问题均已收敛：Q1=A、Q2=A、Q3=A、Q4=A。

## 7. Requirements

- 方案必须保持 `claude stream-json` 通道与 `ChatService` 进程模型不变。
- 方案必须保持 `AiFunctionService` 零改动。
- **【Q1】子会话投影为纯运行时态**：父子关系、子会话工作态、停止原因只在 `ChatService` 内存与 `chat-task:*` 事件载荷中表达；`sessions.json`、schemaVersion、`ChatSession` struct 字段均不变；不新增 App 子会话查询方法，wailsjs 三处不因子会话投影触发同步。
- **【Q1】断线恢复遵从 ACP 丢弃规则**：重连/切回时仅恢复当前在途子会话态，历史子会话公告与能力态不重建，由祖先会话后续公告驱动。
- **【Q3】工作态状态机**：`ChatTaskState` 增普通 string 字段 `workState`（常量 `running`/`waiting`/`requires_action`/`idle`/`unknown`，非具名 string）与 `stopReason`（仅 `idle` 有效，取值 `cancelled`/`error`/`end_turn`，其他态为空）；保留 `running`/`queued` bool 兼容旧消费面但不作为唯一真相。
- **【Q3】断线恢复与补发判别**：服务端查无的轮次返 `unknown` 而非直接清态；前端收到 `unknown` 显示"状态未知，可重试查询"；浏览器 WS `resume` 补发的历史 `chat-task:*` 帧（带 seq）只用于重建事件流，不推进状态机；**本 P0 不改 `server/ws.go` 的 `Emit`/seq 锁序**，仅在事件载荷中要求 `sessionId` + `workState` 供前端判别。
- **【Q3】跨层同步触发**：`model.ChatTaskState` 字段变更触发 `frontend/wailsjs/go/models.ts` 同步；`App.js`/`App.d.ts` 的方法签名文本不变。
- **【Q2】能力协商为静态声明**：`ChatCliInfo` 增 `capabilities` 子结构（bool 字段，如 `subagents`/`cancel`/`resume`），按已知 CLI 名静态标注；未知能力恒 `false`，前端按能力降级展示，绝不因字段缺失报错。
- **【Q2】跨层同步约束**：能力字段只用 bool/基础类型，**禁用 `type X string` 具名 string**（规避 `wails generate` 不生成 `models.ts` 别名的坑）；`App.js`/`App.d.ts` 方法签名文本不变，但按跨层清单复核 `models.ts` 中 `ChatCliInfo` 结构必须同步。
- **【Q4】成本口径不变量**：① 祖先/父会话成本视为已含后代，消费面禁止把子会话成本再加到父；② 上下文 used/size 不跨会话累加；③ P0 不新增成本字段、不改 `dashboard-metrics.md` 的 M4 数据源；④ 测试以注入样例事件验证"父成本不因包含子成本而翻倍"，并显式记录"P0 无真实成本可重复计"，避免空跑假绿。
- 方案必须给出跨层契约同步清单，区分「本 P0 触发」与「本 P0 不触发但实现时需复核」。
- 方案必须给出测试策略：后端单测、前端单测、E2E 语义锚、事件恢复测试。
- 本轮文档全部简体中文，且保持 B 任务 status=planning，不运行 `task.py start`。

## 8. Acceptance Criteria

- [x] `prd.md` 存在，包含目录、摘要、需求、验收标准、技术方案、决策、排除项、总结。
- [x] 六项设计重点各有明确契约定义与验收断言（见第 9 节）。
- [x] 跨层契约同步清单逐项标注触发条件与同步动作（见第 10 节）。
- [x] 测试策略覆盖后端单测、前端单测、E2E 语义锚、事件恢复测试四类（见第 11 节）。
- [x] **【Q1】** 子会话关系不进入 `sessions.json`，`ChatSession` 无新增父子字段，无新增 App 子会话查询方法。
- [x] **【Q1】** 事件恢复测试断言：重连后历史子会话公告不重建，仅当前在途子态恢复。
- [x] **【Q2】** 能力字段为 bool/基础类型，`models.ts` 的 `ChatCliInfo` 已同步；未知能力默认 `false` 的前端降级路径有单测。
- [x] **【Q3】** 状态机测试断言：`workState` 五态映射正确，`stopReason` 仅 `idle` 有效；补发帧不推进状态；`models.ts` 已同步新字段。
- [x] **【Q4】** 成本口径测试断言：注入父子样例事件，聚合后父成本不翻倍；P0 无成本字段变更、M4 数据源未改。
- [x] 全程未写业务代码、未执行 `git commit` / `git push`、未运行 `task.py start`。

## 9. 技术方案：六项设计重点

### 9.1 能力协商字段

| 项目 | 设计 |
|---|---|
| 落点 | `model.ChatCliInfo` 增 `capabilities` 子结构（如 `ChatCliCapabilities`），复用 `DiscoverChatClis()` 返回，无新增 App 方法 |
| 字段形态 | bool 字段：`subagents`、`cancel`、`resume` 等；全部基础类型，**禁用具名 string 类型** |
| 标注规则 | 按已知 CLI 名静态标注；未知 CLI 或未知能力恒 `false`；未知能力忽略不崩 |
| 前端消费 | 能力为 `false` 时降级隐藏/禁用相应 UI，不因字段缺失报错；字段缺省等价于全 `false` |
| 验证点 | 后端单测覆盖"已知 CLI 能力正确标注""未知 CLI 全 false"；前端单测覆盖"能力为 false 的降级渲染" |

### 9.2 父子会话关系

| 项目 | 设计 |
|---|---|
| 模型 | 纯运行时投影，不落盘：`ChatService` 内存维护 `parentSessionId ↔ childSessionId` 单向映射，一子一父、禁成环 |
| 公告 | 首个 `subagent_update` 类事件必须先于任何带子 `sessionId` 的事件；子 ID 标识会话而非单次任务 |
| 持久层 | `ChatSession` struct 与 `sessions.json` schemaVersion 不变；不新增 App 查询方法 |
| 取消语义 | 父取消仅级联取消「正在等待的子会话」，不等待的后代可继续；P0 只定义语义，P1 接真实委派时落地 |
| 验证点 | 后端单测覆盖"公告先于子事件""成环拒绝"；事件恢复测试覆盖"重连后不重建历史父子关系" |

### 9.3 `chat-task:*` 事件的 sessionId 维度

| 项目 | 设计 |
|---|---|
| 载荷约束 | 现有 `queued`/`started`/`output`/`done` 全部增 `sessionId` 维度：`chatSessionId` = 父会话 ID，`sessionId` = 事件实际归属会话（父或子） |
| 判别规则 | `sessionId == chatSessionId` 表示父会话事件；不等表示子会话事件；父子更新可交错但各 `sessionId` 内保持有序 |
| 新增事件 | P0 引入子会话公告事件（如 `chat-task:subagent`），载荷含 `childSessionId`、`parentSessionId`、`workState`；首个公告必须先于该子 ID 的其他事件 |
| 兼容 | 旧消费方按 `taskId` 对号仍可工作；前端新状态机按 `sessionId` 分桶渲染子会话流 |
| 验证点 | 后端单测断言事件序列与 sessionId 归属；E2E 语义锚断言父子事件流分组与父子交错有序 |

### 9.4 `ChatTaskState` 扩展

| 项目 | 设计 |
|---|---|
| 新增字段 | `workState` string（`ChatWorkStateRunning`/`Waiting`/`RequiresAction`/`Idle`/`Unknown` 普通 string 常量）与 `stopReason` string（仅 `idle` 有效：`cancelled`/`error`/`end_turn`） |
| 兼容字段 | `running`/`queued` bool 保留，但仅作兼容映射；`workState` 为真相源 |
| 映射 | `queued → waiting`；执行中 `→ running`；等待工具审批/用户响应 `→ requires_action`；终态 `→ idle` + `stopReason`；查无/断线 `→ unknown` |
| 跨层 | `model.ChatTaskState` 字段变更触发 `models.ts` 同步；App 方法签名文本不变 |
| 验证点 | 后端单测覆盖五态映射与 `stopReason` 约束；前端单测覆盖 `unknown` 展示与 `stopReason` 消费 |

### 9.5 断线恢复语义

| 项目 | 设计 |
|---|---|
| 服务端 | `GetChatTaskState`/`ListChatActiveTasks` 查无的轮次统一表达为 `unknown`（新增查询入口而非改旧方法返回 nil 语义，具体由实现阶段定） |
| 前端 | `restoreChatTaskState()` 收到 `unknown` 保留"状态未知，可重试查询"占位，不直接清态；历史子会话公告与能力态不重建 |
| 浏览器通道 | `WSHub.resume` 补发的历史 `chat-task:*` 帧只重建事件流，不推进状态机；P0 不改 `Emit`/seq 锁序，改为在 ChatService 事件载荷层分配 per-task 单调业务序号 `eventSeq`（`ChatTaskState.eventSeq` 回传基准）。前端按序号判别：`<= 基准` 忽略历史补发、`> 基准` 的真实增量应用并推进、`回退` 视为新纪元；事件另带 `sessionId` + `workState` |
| 验证点 | 事件恢复测试：断线前 `running`/`requires_action` 重连后不得当当前态；补发帧序号单调、状态机不回退；**重连后的真实增量不得因 unknown 占位被一律忽略** |

### 9.6 成本不重复计数

| 项目 | 设计 |
|---|---|
| 不变量 | 祖先/父成本视为已含后代，消费面禁止把子成本再加到父；上下文 used/size 不跨会话累加 |
| P0 边界 | 不新增成本字段、不改 `dashboard-metrics.md` M4 数据源；`ChatTaskRunResult` 保持现状 |
| 测试 | **可证伪断言**：构造含 `total_cost_usd`（如 0.75）的 result 行并先断言注入成功，注入带高额 usage 的子会话样例事件；随后断言 done/公告载荷无成本字段与成本数值、父轮 ContextTokens 不累加子 usage。仅断言「载荷本来就没有这些字段」属空跑假绿，禁止；显式标注 P0 无真实成本可重复计 |
| 验证点 | 后端单测断言聚合口径；P1 接真实委派时复用同一不变量 |

## 10. 技术方案：跨层契约同步清单

| 同步项 | 本 P0 是否触发 | 触发条件 | 同步动作 |
|---|---|---|---|
| `model/` 导出 struct | **触发** | `ChatCliInfo` 增 `capabilities`、`ChatTaskState` 增 `workState`/`stopReason`/`sessionId`/`eventSeq`、`ChatTaskRunResult` 增 `eventSeq` | 字段只用基础类型；新增具名 struct 若有 App 暴露则复核 models.ts 别名 |
| App 方法签名 | 不触发 | 复用 `DiscoverChatClis()`、`ListChatActiveTasks()` 等既有方法 | 方法签名文本不变；实现阶段复核不得新增无谓 RPC |
| `frontend/wailsjs/` 三处 | **触发** | 上述两个 struct 字段变更 | 同步 `App.js`、`App.d.ts`、`models.ts` 中的 `ChatCliInfo` 与 `ChatTaskState`；禁用具名 string 规避别名坑 |
| 错误码三处 | 不触发（待复核） | 若实现阶段新增子会话相关错误码 | 同步 `model/app_error.go` 常量表 + `frontend/src/utils/error.js` `ErrorCode`/`WARNING_CODES` + `docs/spec/logging-and-errors.md` |
| `web_serve.go applySink` | 不触发（待复核） | 若实现阶段新增**带事件的 service**（而非在既有 `ChatService` 内扩展） | 新增 service 须在 `applySink` 补 `SetEventSink` 行，否则浏览器通道静默丢事件；本 P0 在既有 `ChatService` 内扩展，故不触发 |
| `WSHub seq` | 不触发 | 仅当改动 `Emit`/广播/环形缓冲时 | 保持「占号-入环-广播」同 `seqMu` 临界区与锁序；P0 只消费 seq 做补发判别，不改 `server/ws.go` |

## 11. 技术方案：测试策略

| 测试类型 | 范围 | 关键断言 |
|---|---|---|
| 后端单测 | `ChatCliInfo` 能力标注、`ChatTaskState` 五态映射、`subagent` 公告顺序与成环拒绝、成本聚合口径 | 未知 CLI 全 false；`stopReason` 仅 idle 有效；公告先于子事件；父成本不翻倍 |
| 前端单测 | `aiChat.js` 状态恢复、`unknown` 展示、能力降级渲染、补发帧不推进状态 | `unknown` 不清态；能力 false 隐藏 UI；按 seq 识别补发帧；`models.ts` 字段对齐 |
| E2E 语义锚 | 父子事件流分组、父子交错有序、子会话状态标签 | 语义锚用 `data-panel-id`/`data-action`，禁 `findAll(...)[n]` 硬编码下标；父成本卡不因子会话翻倍 |
| 事件恢复测试 | 断线/重连与 WSHub resume 补发 | 断线前 `running`/`requires_action` 重连后不当当前态；历史公告不重建；补发帧序号单调、状态机不回退 |

## 12. Decision（ADR-lite）

**Context**：ACP v1 已标准化 `subagents` 语义，但 WorkBench 现有 `claude stream-json` 通道承载了大量已验证的私有能力，且 P0 无真实委派来源。若直接替换传输或持久化会话树，会同时放大跨层同步面、与 ACP 恢复语义冲突。

**Decision**：四项均选 A——纯运行时投影、复用 `ChatCliInfo`、`workState` 五态 + `stopReason`、成本仅定义不变量。P0 定位为低风险契约化，不实现委派工具面。

**Consequences**：
- 收益：跨层同步面收敛到两个 struct 字段与 `models.ts`；无新增 RPC、无 schemaVersion 变更、无新增 service；契合 ACP「恢复丢弃历史子态」规则。
- 代价：历史子会话不可跨重启追溯，需在 P1 接真实委派时再评估是否引入轻量落盘。
- 风险：`running`/`queued` bool 与 `workState` 并存期间可能出现消费面分歧，须通过单测锁定"workState 为真相源"。

## 13. Definition of Done

- PRD 完成且所有 Open Questions 收敛为零。
- 用户明确确认设计结论；实现阶段另行启动，不在本任务自动进入。
- 向用户报告：PRD 路径、已确认的关键决策、明确排除项、未做的事（未写业务代码、未 commit/push、未 start）。

## 14. Out of Scope

- 不修改任何业务代码（Go / Vue / 配置 / 测试皆不写）。
- 不替换 `claude stream-json` 通道，不接入 ACP JSON-RPC 传输。
- 不修改 `AiFunctionService`。
- 不实现 P1 委派工具面、稳定 requestId、worktree 隔离、多 provider 适配。
- 不执行 `git commit` / `git push`。
- 不运行 `task.py start`。

## 15. 总结

P0 方案的本质是「不换传输、只补契约」：在不触碰 `claude stream-json` 与 `AiFunctionService` 的前提下，通过 `ChatCliInfo.capabilities` 表达静态能力协商，通过运行时父子投影与 `chat-task:*` 事件的 `sessionId` 维度表达子会话关系，通过 `ChatTaskState.workState`/`stopReason` 表达 ACP 工作态与停止原因，并明确断线恢复丢弃历史子态、成本不重复计数两条不变量。四项决策均为最小同步面方案，为 P1 的真实委派与幂等 requestId 预留了清晰的扩展边界。

## 16. Technical Notes

- B 任务目录：`.trellis/tasks/12-07-acp-aichat-p0-design/`，当前 `task.json` 状态 planning。
- 本仓关键规范：`docs/spec/ai-chat-service.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/logging-and-errors.md`、`docs/spec/browser-channel.md`、`docs/spec/dashboard-metrics.md`。
- 跨层同步规则要点：修改 App 方法签名或 `model/` 导出 struct 须手动同步 wailsjs 三处；`type X string` 具名 string 类型作 Wails 参数/返回值须手动补 `models.ts` 别名；新增错误码须三处同步；新增带事件 service 须补 `applySink`。
- 全局规范：方案类文档须带目录/摘要/总结，数据类内容用表格，流程类内容用 Excalidraw 图；Mermaid 节点标签一律双引号包裹。
