# ACP P2 阶段三 Q4 decision gates 关卡语义设计（PRD）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | 硬边界（用户指定，不可突破） |
| 5 | Assumptions |
| 6 | 收敛结论总表（Q1–Q5） |
| 7 | Requirements |
| 8 | Acceptance Criteria |
| 9 | Technical Approach（契约与可验收设计） |
| 10 | Decision (ADR-lite) |
| 11 | 测试矩阵（实现阶段执行，本轮只定口径） |
| 12 | 跨层同步判定 |
| 13 | Definition of Done |
| 14 | Out of Scope |
| 15 | Research References |
| 16 | Technical Notes |
| 17 | 总结 |

## 1. 摘要

本轮对 ACP P2 阶段三 Q4「decision gates」做关卡触发/决策/超时取消语义设计，只做设计不写生产代码。结论：**不新增 gate 工具、门控节点、工作态、字段、事件前缀或 UI 组件**，关卡完全复用既有工具授权审批（`chat-approval:*` + `requires_action`）与对话式问题卡片（`chat-question`）两条生产链路；DAG 时序仍由 Q3 的 `dependsOn` 表达；超时与取消走出既有 `settleApprovals` → `chat-approval:cancelled` → 轮终态链；子会话决策由 `RespondChatApprovalForSession` 的来源会话校验约束，父会话不可代答。任务独立创建为 `.trellis/tasks/12-12-acp-p2-q4-decision-gates/`，不触碰已归档的 `12-11-acp-p2-scope` 与 `12-11-acp-p2-q3-task-dag`。

## 2. Goal

把「子任务链中需要人类决策」表达为可证伪的语义契约：关卡触发条件、等待期状态、决策放行/拒绝、超时与取消收口，全部映射到现有 `workState` / `stopReason`、`chat-question`、`chat-approval:*`、`emitChatTaskEvent` 与 `requestId` + `eventSeq` 二维判别；不新增第五个工作态、不改事件出口、不建前置门控 UI，为后续实现阶段提供零歧义的验收口径。

## 3. What I already know

- 用户硬边界：本轮只设计不写生产代码；逐项提问收敛（用户已授权「全部按推荐」，Q2–Q5 不再逐项提问）；收敛后写 PRD 与整理 `implement.jsonl` / `check.jsonl`，最后询问是否 `task.py start`；不 commit、不 push、不归档。
- 归档 PRD 第 6/7/9 节 Q4 行已定：P2 首批第三、仅关卡语义设计；复用 `requires_action`、`chat-question`、`chat-approval`；超时/取消走 `settleApprovals` 自动 deny 并发 `chat-approval:cancelled`；前端降级路径不变；不改 `server/ws.go`、`AiFunctionService`，`applySink` 仅复核。
- 归档 Q3 PRD：`requestId` 是委派与 DAG 节点唯一 ID；`dependsOn []string` 在 service 域 MCP 工具入参表达；`dagNodes` 内存注册表与 `delegations` 同键同锁；成环拒绝 `E_CHAT_DELEGATE_CYCLE` 三处同步；依赖全部 done 才启动，依赖 failed/cancelled 时等待方保持 `waiting`（独立分支继续），解阻塞须用新 `requestId` 重派。
- `docs/spec/ai-chat-service.md` §11：`emitChatTaskEvent` 是 `chat-task:*` 唯一出口（公告先行、`eventSeq` 注入、`eventEmitMu → s.mu → emitCurrent` 锁序）；`workState` 五态 running/waiting/requires_action/idle/unknown，`stopReason` 仅 idle 有效；父子投影 `subagents` 一子一父、成环拒绝；`requestId` + `eventSeq` 二维判别 `<=` 忽略、`>` 应用、回退新纪元；成本不变量禁止父/M4 累加子成本；result 行无轮次标识属残余风险，禁用输出计数伪修。
- 代码事实（`service/chat_service.go`）：`chatWorkStateForTurn:301` 仅在轮次存在未决审批时返回 `requires_action`，否则 running（执行中）/waiting（排队）；`settleApprovals:2205` 把未决审批以 deny 回写 stdin 并发 `chat-approval:cancelled`（含 `sourceSessionId`）；`RespondChatApprovalForSession:1446` 校验 `ap.chatSessionID == sourceSessionID`，父会话不可代答子会话；`registerApproval:1993` 把子会话审批的 `sourceSessionID` 设为真实子会话 id；父取消级联 `requires_action` 直接子时先 `settleApprovals` 再 interrupt（`:1333-1340`）。
- 代码事实（前端）：`chat-question` 卡片由 Markdown 围栏渲染（`frontend/src/utils/chatMarkdown.js:68`），已答置灰按 `${childSessionId}:${taskId}:${requestId}` 隔离（`frontend/src/store/aiChat.js:680`）；审批弹窗统一走 `RespondChatApprovalForSession(req.requestId, sourceId, allow)`（`frontend/src/components/AiChatPanel.vue:1622`）。

## 4. 硬边界（用户指定，不可突破）

| 硬边界 | Q4 设计约束 |
|---|---|
| 本轮只设计不写生产代码 | 仅写 PRD 与 jsonl，不写 Go / Vue / 配置 / 测试生产代码 |
| 事件出口不变 | `chat-task:*` 一律经 `emitChatTaskEvent`；`requestId` + `eventSeq` 判别不变；不新增事件前缀 |
| 不改 `server/ws.go` | 补发帧用业务键二维判别，不碰 Emit/seq 锁序 |
| `AiFunctionService` 零改动 | 关卡语义在 service/chat 域与前端既有消费面表达 |
| `applySink` 仅复核 | 不新增带事件的 service，复核 `chatSvc.SetEventSink(sink)` 仍在列即可 |
| 降级路径不变 | 关卡不适用/字段缺省时回落 P1/P2 既有行为；前端能力字段缺省等价全 false |
| 不碰归档任务 | 不修改 `12-11-acp-p2-scope`、`12-11-acp-p2-q3-task-dag` 及其产物 |

## 5. Assumptions

- gate 是语义层设计，不是新的门控组件：任何「等待人类决策」的运行时表现都映射到既有审批/提问卡片，不引入新 UI。
- 关卡状态可由现有 `workState=requires_action` + 未决审批表达；不新增 `ChatTaskState` 字段、不新增工作态枚举。
- 与 DAG 的衔接复用 `requestId` 身份，不引入第二套 gate ID。
- `chat-question` 卡片是对话式决策载体，其回答作为新用户消息投递到对应会话，不进入未决审批表、不直接改写 `workState`；审批型关卡才改变 `workState`。

## 6. 收敛结论总表（Q1–Q5）

| 编号 | 主题 | 收敛结论 |
|---|---|---|
| Q1 | 触发入口与 DAG 衔接 | 不新增 gate 工具/门控节点类型。关卡由两种既有来源表达：① 工具授权审批请求（注册未决审批 → `requires_action`，运行时关卡）；② 模型在子轮次输出 `chat-question` 卡片（对话式决策）。DAG 仍用 `dependsOn` 表达时序，上游是否卡在审批由 `workState` 表达，不新增门控语义。 |
| Q2 | 状态机复用边界 | 审批注册 → `chatWorkStateForTurn` 返回 `requires_action`，`stopReason` 恒空；allow/deny 应答删除未决审批 → 工作态回落 running（模型收到结果后继续）；问题卡片不改变工作态（回答走下一轮用户输入）；轮终态 `idle` 时 `stopReason` 取 cancelled/error/end_turn。不新增第六态、不改 `chatStopReasonForWorkState`、不向 DAG 注入子状态累加。 |
| Q3 | 超时与取消收口 | 不新增 gate 专属定时器。收口沿用三条既有触发点：轮结束 `finishExecutingTurn`、进程退出 `sessionProcessExit`、父取消对 `requires_action` 直接子的级联（`awaitingCancelTurnIDsLocked`）。三者均走 `settleApprovals` 自动 deny + `chat-approval:cancelled`（带 `sourceSessionId`），再由 `chat-task:done` 收敛轮次终态；弹窗撤销先于终态帧，后续 `RespondChatApprovalForSession` 报「已失效」。上层若需关卡超时，建模为取消该轮，不新增 gate 超时字段/事件。 |
| Q4 | 子会话路由约束 | 审批应答统一走 `RespondChatApprovalForSession(requestId, sourceSessionId, allow)`，后端校验 `ap.chatSessionID == sourceSessionId`，父会话代答子审批一律拒绝；前端弹窗用事件载荷 `sourceSessionId` 作应答上下文并显示来源。`chat-question` 卡片渲染带 `data-source-session-id`，已答隔离键 `${childSessionId}:${taskId}:${requestId}`，回答投递到对应子会话，不由父会话代答。 |
| Q5 | 可验收契约与同步判定 | 零 schema 变动、零新错误码、零 Wails 生成面变动、零 App 方法、零新事件前缀、零新工作态。测试矩阵覆盖：审批触发 `requires_action`、allow/deny 放行、父代答拒绝、超时/取消自动 deny 与 cancelled 事件、轮终态 stopReason、事件出口二维判别、前端路由与已答隔离、E2E 语义锚；跨层同步项全部判定不触发，`applySink` / `server/ws.go` / `AiFunctionService` 仅复核零改动。 |

## 7. Requirements

- 本轮仅产出 PRD 与 jsonl，不写生产代码、不运行 `task.py start`（除非用户最终确认）。
- **【Q1】** 不新增 gate 工具、门控节点类型或专用事件；关卡触发复用工具授权审批与 `chat-question` 卡片两种既有生产来源；DAG 时序继续由 `dependsOn` 表达，关卡等待由 `workState=requires_action` 表达。
- **【Q2】** 状态机复用边界：审批注册 → `requires_action`（`stopReason` 恒空），allow/deny 后回落 running；问题卡片不改工作态；终态 `idle` 时 `stopReason` 仅取 cancelled/error/end_turn；`chatWorkStateForTurn` / `chatStopReasonForWorkState` 零改动，DAG 不做子状态累加。
- **【Q3】** 超时与取消：不新增 gate 定时器；轮结束、进程退出、父取消级联三条路径统一经 `settleApprovals` 自动 deny + `chat-approval:cancelled`，再由 `chat-task:done` 收敛；上层需关卡超时时建模为取消该轮，不新增字段/事件。
- **【Q4】** 子会话路由：审批统一 `RespondChatApprovalForSession`，后端校验来源会话一致，父不可代答子；前端按 `sourceSessionId` 路由并展示来源；问题卡片已答隔离键 `${childSessionId}:${taskId}:${requestId}`，回答投递到对应子会话。
- **【Q5】** 跨层同步判定全为不触发（model struct、App 签名、`wailsjs` 三处、错误码、`RPCHiddenMethods`、新面板、新事件前缀）；测试矩阵按第 11 节口径执行；`applySink` / `server/ws.go` / `AiFunctionService` 仅复核。

## 8. Acceptance Criteria

* [x] Q1–Q5 逐项收敛（用户授权「全部按推荐」，Q1 逐项确认、Q2–Q5 按推荐批量确认）。
* [x] PRD 明确关卡触发/决策/超时取消语义、状态机复用边界、子会话路由约束与可验收契约。
* [x] 跨层同步判定逐项列为不触发或仅复核。
* [x] 测试矩阵覆盖后端、前端单测、E2E 三层的可证伪断言。
* [x] `implement.jsonl` / `check.jsonl` 整理完成（仅 spec / research 文件，种子 `_example` 行已删除）。
* [ ] 用户确认后才运行 `task.py start`；本轮不 commit / push / 归档。
* [ ] 未写生产代码（设计阶段保持）。

## 9. Technical Approach（契约与可验收设计）

### 9.1 关卡触发与身份

- **审批型关卡**：`registerApproval`（`service/chat_service.go:1993`）解析到 `can_use_tool` 控制请求时注册 `chatApproval`（含 `requestID`、`chatSessionID`、`sourceSessionID`、`turnID`），发 `chat-approval:request` 事件；`chatWorkStateForTurn` 因未决审批返回 `requires_action`。这是唯一的运行时关卡触发点，身份键为审批 `requestId`，轮次归属 `taskId`，父/子归属由 `chatSessionID` 与 `sourceSessionID` 表达，复用现有键不新增 gate ID。
- **对话式关卡**：模型在子轮次输出 ` ```chat-question ` 围栏 JSON，前端渲染交互卡片；用户选择后作为新用户消息投递到卡片来源会话。卡片不注册未决审批、不改变 `workState`；其「关卡」语义由对话轮次推进表达，而非状态机新增态。
- **DAG 衔接**：关卡不作为 DAG 节点类型。上游委托节点卡在审批时，其 `ChatTaskState.workState=requires_action`，依赖它的下游节点因 Q3 `dependsOn` 规则保持 `waiting`（未 spawn、无事件）；审批放行后上游 done，下游据 Q3 规则自动启动。整条链的身份仍是 `requestId`，事件仍由 `emitChatTaskEvent` 单点投递。

### 9.2 决策放行/拒绝与状态机边界

| 时点 | workState | stopReason | 触发/事件 |
|---|---|---|---|
| 审批注册 | `requires_action` | 空串 | `chat-approval:request`（含 `sourceSessionId`） |
| allow 应答放行 | 回落 `running` | 空串 | `RespondChatApprovalForSession(..., true)` 写回 stdin `control_response` |
| deny 应答拒绝 | 回落 `running` | 空串 | 同上 `allow=false`，模型收到拒绝原因后继续 |
| 轮正常收尾 | `idle` | `end_turn` | `chat-task:done`（先落盘后发） |
| 用户取消/父取消级联 | `idle` | `cancelled` | `settleApprovals` + `chat-approval:cancelled` → `chat-task:done` |
| 失败/超时/进程退出 | `idle` | `error` | `settleApprovals` + 失败收尾 → `chat-task:done` |
| 断线查无 | `unknown` | 空串 | 前端首次保留占位，二次查无摘除 |

- `chatWorkStateForTurn` 与 `chatStopReasonForWorkState` 零改动；`requires_action` 优先于 running 的既有推导规则保持不变。
- DAG 不做子状态累加：父轮 `workState` 仅由父轮自身在途/审批推导（P1 口径），不因子关卡改变。
- `chat-question` 卡片的回答由前端走常规发送链路投递到对应会话，不写 `s.approvals`，不触发 `requires_action`。

### 9.3 超时与取消收口

- **不新增 gate 定时器**。现有收口路径已经完整：
  1. 轮结束：`finishExecutingTurn`（`service/chat_service.go:2121`）调用 `settleApprovals(chatSessionID, turnID, reason)`；
  2. 进程退出：`sessionProcessExit`（`:2261`）调用 `settleApprovals(chatSessionID, "", reason)`；
  3. 父取消级联：`awaitingCancelTurnIDsLocked`（`service/chat_delegation.go:842`）找出 `waiting` 或 `requires_action` 的直接子，先 `settleApprovals` 再 interrupt（`:1333-1340`）。
- `settleApprovals`（`:2205`）在 `s.mu` 内摘除未决审批、取 stdin，出锁后逐条写 deny `control_response` 并发 `chat-approval:cancelled`（含 `requestId`、`chatSessionId`、`sourceSessionId`、`reason`）；写 stdin 失败静默（随进程消亡），事件照发。前端收到 cancelled 撤队列中待弹项，展示中的弹窗保留，用户应答时报「已失效」静默降级。
- 上层若需要「关卡超时」能力，语义上等价于取消该轮（走现有 `CancelChatTask` 链路），不新增 gate 超时字段、专属错误码或事件。

### 9.4 子会话路由约束

- 审批：`RespondChatApprovalForSession` 校验 `ap.chatSessionID == sourceSessionID`，不一致返回「审批请求不属于该会话，不能代答」；前端弹窗以事件载荷 `sourceSessionId` 作应答上下文（子会话审批显示「来自子会话 …」），父会话不可代答。
- 问题卡片：`chatMarkdown.js` 渲染时带 `data-source-session-id`，卡片来源标签仅传 `sourceSessionId` 时出现；已答置灰键 `${childSessionId}:${taskId}:${requestId}` 防重复作答；回答投递到卡片所属子会话，不通过父会话中转。
- 两种关卡均不新增 App 方法、不改 Wails 生成面；前端仅复用既有 `RespondChatApprovalForSession` 与消息发送链路。

### 9.5 事件与降级

- 所有轮次事件仍由 `emitChatTaskEvent` 单点投递；审批事件仍走 `emitCurrent` 的 `chat-approval:*` 前缀（P1 既有分流，本次不改）。`requestId` + `eventSeq` 二维判别保持：`<=` 忽略、`>` 应用、回退新纪元。
- 降级路径：无未决审批时 `workState` 按 running/waiting 推导（等价 P1）；无 `chat-question` 卡片时前端按普通 Markdown 渲染；DAG 无 gate 节点类型，Q3 行为不变；能力字段缺省等价全 false。

## 10. Decision (ADR-lite)

- **Context**：P1/P2 已有真实委派、审批、问题卡片与 DAG `dependsOn`，Q4 需要在不动执行与事件主干的前提下表达「何时让人决策」。若新增 gate 工具/状态/事件，会突破六条硬边界并扩大 Wails/WS 契约面。
- **Decision**：gate 全部语义化映射到既有链路——触发靠审批注册与 `chat-question` 卡片，状态靠 `requires_action`，决策靠 `RespondChatApprovalForSession` 的来源校验，超时/取消靠 `settleApprovals`，DAG 时序靠 `dependsOn`；零新增字段、事件、状态、错误码、UI。
- **Consequences**：实现阶段几乎零生产代码改动，风险集中在语义边界误读（例如把 `chat-question` 误做成 `requires_action`、给父会话代答开口子、新增 gate 定时器）。收益是 Q4 不扩大契约面、不增加测试面、与 P1/P2 降级路径完全兼容；代价是 gate 没有独立的可查询实体，可观测性只能从 `ChatTaskState.workState`、`chat-approval:*` 事件与卡片来源标签组合推断，这已足以证伪。

## 11. 测试矩阵（实现阶段执行，本轮只定口径）

| 类型 | 文件（沿用现有） | 断言点 |
|---|---|---|
| 后端：状态映射 | `service/chat_p0_test.go` | 未决审批 → `chatWorkStateForTurn` 返回 `requires_action` 且 `stopReason=""`；无审批执行中 → running；排队 → waiting；查无 → unknown；`chatStopReasonForWorkState` 非 idle 恒空串 |
| 后端：审批路由 | `service/chat_questions_approvals_test.go` | `registerApproval` 带子会话来源；父会话 `RespondChatApprovalForSession` 代答子审批被拒；子会话来源 allow/deny 成功写回 stdin；已失效请求应答报错 |
| 后端：超时/取消 | `service/chat_service_test.go`、`service/chat_delegation_test.go` | 轮结束/进程退出/父取消级联三条路径均经 `settleApprovals` 自动 deny 并发 `chat-approval:cancelled`（含 `sourceSessionId`）；被级联的 `requires_action` 直接子恰好 1 条 cancelled 事件；后续应答报失效；终态 done 的 `stopReason` 为 cancelled/error/end_turn 之一 |
| 后端：事件出口 | 上述测试 + `emitChatTaskEvent` spy | 关卡相关轮次事件公告先行、`eventSeq` 单调、`requestId` 与父/子 `sessionId` 正确；无新事件前缀、无绕过统一出口的直发 |
| 后端：DAG 衔接 | `service/chat_delegation_test.go` | 上游审批中（`requires_action`）时下游 `waiting` 未 spawn、无事件；上游 done 后下游按 Q3 规则启动；父取消只级联直接子，不扩散 |
| 前端单测 | `frontend/src/components/__tests__/AiChatPanel.spec.js`、`frontend/src/store/__tests__/aiChat.spec.js` | 审批弹窗按 `sourceSessionId` 调 `RespondChatApprovalForSession`，父不代答；cancelled 撤队列待弹项、展示中弹窗保留、失效应答静默；`chat-question` 卡片已答隔离按 child:task:request；`requestId` + `eventSeq` 三态判别保持 |
| E2E | `frontend/e2e/ai-chat.spec.js` | 复用现有语义锚（`data-source-session-id`、审批来源文本、子卡片），不改导航；如补 gate mock 场景，从 `fixtures.js` 引入 `{ test, expect }`、mock 单一数据源 `wails-mock-defaults.js`、禁 `waitForTimeout` / `findAll(...)[n]` / `td.nth(n)`；不新增 spec 目录故不改 vitest `test.exclude` |
| 回归 | 门禁与残余风险 | 后端四层门禁（model/server ≥80%、service ≥76%、util ≥40%）、前端四指标 ≥70%；不得引入输出计数类 result 归属伪修；`resultEligible` 口径保持 P1 |

## 12. 跨层同步判定

| 同步项 | 判定 | 依据 |
|---|---|---|
| `model/` 导出 struct | 不触发 | 无新增/扩展字段；关卡身份复用审批 `requestId` 与轮次 `taskId` |
| App 方法签名 | 不触发 | 复用 `RespondChatApprovalForSession` 与 `RunChat`，无新 RPC |
| `frontend/wailsjs/` 三处 | 不触发 | 无 struct / 签名变更 |
| 错误码三处 | 不触发 | 无 gate 专属错误码；父代答拒绝沿用既有普通错误文本（非错误码） |
| `web_serve.go applySink` | 仅复核 | 无新增带事件 service；`chatSvc.SetEventSink(sink)` 仍在列 |
| `server/ws.go` / WSHub seq | 不触发 | 补发判别用 `requestId` + `eventSeq` 业务键 |
| `RPCHiddenMethods` | 不触发 | 不新增 App 方法 |
| 新面板 / UI gating | 不触发 | 复用 AiChatPanel 现有审批弹窗与问题卡片 |
| `AiFunctionService` | 不触发 | 无 AI 功能域改动 |

## 13. Definition of Done

* PRD 完成，Q1–Q5 全部收敛并列出可证伪验收口径。
* `implement.jsonl` / `check.jsonl` 仅含 spec / research 文件。
* 已询问用户并获确认，才运行 `task.py start` 进入 in_progress。
* 全程未 commit、未 push、未归档、未写生产代码（设计阶段）。

## 14. Out of Scope

- 本轮不修改任何业务代码（Go / Vue / 配置 / 测试皆不写）。
- 不替换 `claude stream-json`、不接 ACP JSON-RPC、不改 `AiFunctionService`。
- 不改 `server/ws.go`、`applySink`（仅复核）、Wails 生成面、App 方法签名。
- 不实现 worktree 隔离、不实现 ACP `initialize` 握手、不实现新 gate 前置门控 UI、不新增 gate 事件前缀或工作态、不新增 gate 专属定时器/错误码。
- 不修复 result 行无轮次标识的协议残余风险。
- 不触碰已归档任务、不 commit / push / 归档。
- 不运行 `task.py start`（除非用户明确确认）。

## 15. Research References

- `.trellis/tasks/archive/2026-12/12-11-acp-p2-scope/prd.md` 第 6/7/9 节 — Q4 上游已收敛口径与六条硬边界。
- `.trellis/tasks/archive/2026-12/12-11-acp-p2-q3-task-dag/prd.md` — Q3 契约收敛与跨层同步判定写法借鉴。
- `docs/spec/ai-chat-service.md` §11 — 事件出口、状态机、二维判别、路由与残余风险真相源。
- `.trellis/tasks/archive/2026-12/12-11-acp-p2-scope/research/acp-initialize-feasibility.md` — 能力发现仍静态标注，gate 设计不引入协议客户端。

## 16. Technical Notes

- 新任务目录：`.trellis/tasks/12-12-acp-p2-q4-decision-gates/`，状态 planning。
- 输入材料：归档 scope PRD 第 6/7/9 节、归档 Q3 PRD、`docs/spec/ai-chat-service.md` §11。
- 关键代码点：`service/chat_service.go:301`（`chatWorkStateForTurn`）、`:1446`（`RespondChatApprovalForSession`）、`:1993`（`registerApproval`）、`:2121` / `:2261`（`settleApprovals` 两入口）、`:2205`（`settleApprovals` 实现）、`:1333-1340`（父取消级联子审批收口）；`service/chat_delegation.go:842`（`awaitingCancelTurnIDsLocked`）。
- 前端消费点：`frontend/src/components/AiChatPanel.vue:957-1054`（问题卡片）、`:1565-1646`（审批弹窗）、`frontend/src/store/aiChat.js:680`（已答隔离）、`frontend/src/utils/chatMarkdown.js:68`（卡片渲染）。
- 关键规范：`docs/spec/ai-chat-service.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/logging-and-errors.md`、`docs/spec/browser-channel.md`、`docs/spec/e2e-testing.md`、`docs/spec/test-coverage-gate.md`。

## 17. 总结

Q4 的本质是「给已有的等待人类决策行为一个明确的语义名称与边界」，而不是引入一套新的门控机制。五项决策全部收敛为复用：触发复用审批注册与 `chat-question` 卡片，状态复用 `requires_action` 与 `stopReason` 仅 idle 有效，超时取消复用 `settleApprovals` 与 `chat-approval:cancelled`，DAG 时序复用 `dependsOn`，子会话路由复用 `RespondChatApprovalForSession` 的来源校验。结果是零新增字段、事件、状态、错误码、UI 组件与跨层同步面；实现阶段只需按第 11 节测试矩阵把已有链路的可证伪断言补齐，即可验收「关卡语义」落地。
