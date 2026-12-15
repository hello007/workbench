# ACP P2 阶段二 Q3 task DAG 契约设计（PRD）

## 摘要

本任务收敛并实现 ACP P2 阶段二 Q3「task DAG」契约：依赖关系声明、无环校验、状态汇聚到父任务、失败传播「独立分支继续」。设计先于编码完成（用户先确认「只做设计」，后确认「完了开始编码」）；实现不触碰已归档的 `12-11-acp-p2-scope`。事件仍走 `emitChatTaskEvent`，`requestId` + `eventSeq` 二维判别不变；不改 `server/ws.go`、不改 `AiFunctionService`，`applySink` 仅复核，降级路径不变。

## Goal

在 P1 已落地的委派工具面、父子投影、`requestId` 幂等与 `eventSeq` 判别、成本隔离契约之上，把 DAG 的依赖声明/校验/汇聚/失败传播固化为可证伪的契约，供后续实现阶段直接执行，且不得扩大事件出口与执行通道边界。

## What I already know

- 新任务：`.trellis/tasks/12-11-acp-p2-q3-task-dag/`，状态 in_progress（用户确认后已执行 `task.py start`），与归档任务 `12-11-acp-p2-scope` 完全独立。
- 归档 PRD 第 6/7/9 节已把 Q3 定为 P2 首批第二、仅契约设计不建调度器，失败传播已由用户确认为「独立分支继续」（对齐 P1 父取消仅级联等待中的直接子、不等待后代可继续的语义）。
- 已读 `research/acp-initialize-feasibility.md`：能力发现仍走静态标注单点，真正 ACP `initialize` 握手延后；本轮不引入新协议客户端。
- 已读 `docs/spec/ai-chat-service.md` §11：`emitChatTaskEvent` 是 `chat-task:*` 唯一出口（公告先行 + 序号注入同批次，锁序 `eventEmitMu → s.mu → emitCurrent`）；父子投影 `subagents` 一子一父，`planSubagentAnnouncementLocked` 已有 visited 环检测；`workState` 五态与 `stopReason` 仅 idle 有效；`requestId` + `eventSeq` 二维判别不依赖 WSHub seq；成本不变量禁止父/M4 累加子成本；result 行无轮次标识属协议残余风险，禁用输出计数伪修。
- 用户硬边界（设计阶段提出，实现阶段全程遵守）：事件出口不变（`emitChatTaskEvent`）、不改 `server/ws.go`、`AiFunctionService` 零改动、`applySink` 仅复核、降级路径不变（DAG 不可用时保持 P1 单委派行为）；设计阶段零生产代码，经用户确认后进入编码阶段；全程不 commit / push / 归档。

## Assumptions (temporary)

- DAG 契约优先复用 P1 已有委派与父子投影，不引入新传输、新事件前缀、新调度器。
- 契约细节中凡能从代码/规范推导的，不再向用户提问；只收敛偏好型决策。

## Open Questions

* 已收敛（用户授权后续全部按推荐）：节点身份与依赖声明载体 → `requestId` 作节点 ID + `dependsOn []string`（选项 A）。
* 已收敛：无环校验时机与拒绝语义 → 登记时 DFS 校验，成环立即拒绝并返回专属错误码（选项 A）。
* 已收敛：状态汇聚口径 → 事件投影到父任务，不新增字段/前缀；复用委派工具 `task_status` 查询（选项 A）。
* 已收敛：失败传播 → 独立分支继续（选项 A，对齐已归档 Q3 结论）。
* 已收敛：验收口径 → 五类后端单测 + 前后端补发判别/降级回归；设计阶段零生产代码，编码阶段按此口径验收（选项 A）。

## Requirements (evolving)

* **【已确认】** DAG 节点身份复用 `requestId`，不引入第二套 ID；`ChatDelegateTaskParams` 增加 `dependsOn []string`（依赖节点的 requestId 列表）；DAG 注册表纯内存、不落盘、不新增事件前缀；不触碰 `model/` 导出 struct / App 方法 / `wailsjs`，MCP 工具 schema 扩展限 service 域。
* **【已确认】** 无环校验：每次以 `delegate_task` 登记节点时做 DFS，沿 `dependsOn`（含算法内暂存的未知节点）检测环；成环立即拒绝——不写注册表、不 spawn、不返回 taskId、不发事件，返回明确错误 `E_CHAT_DELEGATE_CYCLE`（新增专属错误码，三处同步：`model/app_error.go`、`frontend/src/utils/error.js` 的 `ErrorCode` 与 `WARNING_CODES`、后端引用；日志/slog 记录拒绝原因）。未知依赖节点允许先登记为 `waiting` 边目标，待其注册后以同一 requestId 自动衔接，聚合完成前不启动本节点。
* **【已确认】** 状态汇聚：DAG 子任务全部事件仍由 `emitChatTaskEvent` 发往父任务（公告先行、eventSeq 注入、锁序不变）；沿用 P1 事件投影父子过滤——`GetChatTaskState` / `ListChatActiveTasks(parentID)` 对父会话返回每条已 spawn 子轮次各自的 `ChatTaskState`（`ChatSessionID`=父、`SessionID`=子、`RequestID`/`EventSeq` 齐全），前端据此分桶渲染汇聚态；DAG `waiting` 节点未 spawn、不产生 `ChatTaskState`，其等待态与依赖满足情况由既有委派工具 `task_status`（按 requestId / childSessionId）查询。不新增事件前缀、不新增 `ChatTaskState` / `ChatTaskRunResult` 字段、不新增 App 方法/路由/DAG 查询面板；`requestId` + `eventSeq` 二维判别不变。
* **【已确认】** 失败传播「独立分支继续」：某节点进入终态（`done` / `failed` / `cancelled`）时广播所有等待方**重新评估**：只有直接依赖全部 `done` 才满足启动条件；依赖 `failed` / `cancelled` 不满足，等待方保持 `waiting`，**不自动失败、不自动取消、不自动启动**；无入边依赖的其他分支继续调度，不级联取消兄弟节点与后代，不改 P1 父取消「仅级联等待中的直接子」语义。父轮自身 `workState` / `stopReason` 由 P1 `chatWorkStateForTurn` / `chatStopReasonForWorkState` 按单轮在途/终态原因推导，DAG 不做子状态累加；DAG 汇聚判据是 `ListChatActiveTasks(parentID)` 不再含该 DAG 的已 spawn 子轮次（终态即摘除），永久 `waiting` 节点未 spawn、无事件、无成本，不出现在在途列表、不阻塞父轮终态；不新增第五个工作态。解阻塞语义：调用方用**新 requestId** 重新委派替代节点，并显式声明新依赖；原 `waiting` 节点由调用方 `task_cancel` 取消；同 requestId 仍守 P1 幂等语义（同参返回 `ResultRef`、冲突报 `E_CHAT_DELEGATE_CONFLICT`），不复用已终态 requestId 重启。本轮不实现条件门控（decision gates 属 Q4）。
* **【已确认】** 降级路径不变：DAG 注册表为空、依赖字段缺省或依赖解析失败（非成环）时，行为回落 P1 单委派；未知依赖永不到达则节点保持 `waiting`，不以失败替代、不自动取消兄弟；前端不新增 UI gating，能力字段缺省等价全 false。
* **【已确认】** 契约边界：不改 `server/ws.go`、`AiFunctionService`、`applySink`（仅复核 `chatSvc.SetEventSink(sink)` 仍在列），不触碰 `model/` 导出 struct / App 方法签名 / `wailsjs` 生成面（DAG 声明随 MCP 工具入参在 service 域表达）。

## Acceptance Criteria (evolving)

* [x] 节点身份与依赖声明载体已收敛（A：`requestId` + `dependsOn []string`）。
* [x] 无环校验时机与拒绝语义已收敛（登记时 DFS、专属错误码三处同步）。
* [x] 状态汇聚口径已收敛（事件出口不变、复用 workState/stopReason/task_status、二维判别不变）。
* [x] 失败传播的可验收用例已收敛（独立分支继续，父终态判定）。
* [x] 跨层同步判定为零改动或明确条件触发（零生成面改动；仅新增错误码三处同步）。
* [x] 验收测试口径已收敛（五类后端单测 + 前端/回归不变）。
* [x] 不写生产代码（仅 PRD/jsonl）。
* [x] 未 commit / push / 归档（实现与核查完成后保持）。
* [x] 用户确认后已运行 `task.py start`（状态 planning → in_progress）。

## Technical Approach（决策与可验收契约）

### 1. 声明与存储

- 节点 ID = `delegate_task` 调用的稳定 `requestId`（P1 幂等键/事件身份键），不引入第二套标识。
- `ChatDelegateTaskParams`（`service/chat_delegation.go`）新增 `DependsOn []string json:"dependsOn,omitempty"`（普通 string 切片，非具名 string）；字段为空等价于无依赖、回落 P1 单委派。
- `ChatService` 内存新增 DAG 注册表（`requestId → {dependsOn, status, parentSessionID, childSessionID, taskID}`），与既有 `delegations` 幂等表、`subagents` 父子投影并列，纯运行时态不落盘；终态后按 P1 记录的生命周期清理语义保留/摘除（实现阶段细化，不得改变 `requestId` 幂等表已有语义）。
- MCP `tools/list` 的 `delegate_task` input schema 增加 `dependsOn`（array of string）与说明；属 service 域 schema 文本，不涉及 App/Wails 生成面。

### 2. 无环校验

- 新节点登记前统一校验：从本节点 `requestId` 出发，沿 `dependsOn` 做 DFS，节点间关系由注册表当前快照表达；表中暂缺的依赖 ID 视为合法未知叶节点（允许先声明后注册）。
- 自环与任意长度有向环均拒绝：不写注册表、不 spawn 子进程、不返回 taskId、不发 `chat-task:*` 事件；返回 `model.NewAppError(model.ErrCodeChatDelegateCycle, "依赖关系成环")`；日志用 `Logger().Warn` 记录 child/parent 与 requestId。
- 错误码 `E_CHAT_DELEGATE_CYCLE` 三处同步：`model/app_error.go` 常量、`frontend/src/utils/error.js` 的 `ErrorCode` + `WARNING_CODES`（warning 不弹阻塞错误框）、后端 `service/chat_delegation.go` 唯一引用；前端 `handleError` 按 code 分流保持现状。

### 3. 调度与失败传播「独立分支继续」

- 节点状态：`waiting`（存在未完成的在册依赖）→ `running`（spawn 成功）→ `done` / `failed` / `cancelled`（终态），终态与 P1 `chatDelegationStatus` 对齐；`waiting` 是 DAG 注册表的调度态，不注入 `workState` 第五态。
- 任一依赖进入终态（`done` / `failed` / `cancelled`）后广播所有等待方重新评估：只有直接依赖**全部 `done`** 才把等待方切到可 spawn；依赖 `failed` / `cancelled` 不满足启动条件，等待方保持 `waiting`，不自动失败、不自动取消；本轮不实现条件门控（Q4 decision gates 范畴）。
- 失败节点终态只影响自身与其下游可达节点；无入边依赖的其他分支继续调度，兄弟节点与后代都不被级联失败/取消；父取消继续守 P1「仅级联等待中的直接子」语义，不扩散到整个 DAG。
- 父任务终态口径：父轮自身 `workState` / `stopReason` 继续由 P1 `chatWorkStateForTurn` / `chatStopReasonForWorkState` 按**父轮自身在途与终态原因**推导，DAG 不改这两个函数、不做子状态累加（代码事实：`chatWorkStateForTurn` 只按单轮的 approvals/executing 判定）。DAG 层面的「全部收敛」判据是 `ListChatActiveTasks(parentID)` 中不再含该 DAG 的已 spawn 子轮次（终态即摘除）；永久 `waiting` 节点未 spawn、无事件、无成本，不出现在该列表、不阻塞父轮终态。子轮次的 `end_turn` / `error` / `cancelled` 仍按 P1 各自推导，不新增枚举。
- 解阻塞：调用方以**新 requestId** 重新委派替代节点并声明新依赖；原 `waiting` 节点由调用方 `task_cancel` 取消；同 requestId 仍守 P1 幂等语义（同参返回 `ResultRef`、参数冲突报 `E_CHAT_DELEGATE_CONFLICT`），不复用已终态 requestId 重启。
- 成本不变量：DAG 不改变 P1 子成本只展示、不进父/M4 的口径；聚合路径禁把子 `total_cost_usd` 累加进父轮或 `Stats.TotalCostUSD`。

### 4. 事件与状态查询

- 所有 `chat-task:*` 事件（`subagent` 公告、`queued`/`started`/`output`/`done`）仍由 `emitChatTaskEvent` 单点发出；公告先行、`eventSeq` 单调注入、`requestId` 身份与父/子 `sessionId` 维度不变；`waiting` 与成环拒绝无事件（前者不改变在途轮次状态，后者无工作产生）。
- 状态汇聚不新增字段与事件前缀：前端从 `ListChatActiveTasks(parentID)` 的逐子轮 `workState`/`stopReason` 与委派工具 `task_status` 结果观察全局进展；`requestId` + `eventSeq` 的 `<=` 忽略、`>` 应用、回退新纪元判别全部保持。
- `server/ws.go` 零改动：DAG 状态不依赖 WSHub seq，补发帧仍走业务键判别。

### 5. 可验收测试矩阵（实现阶段执行；本轮只定口径）

| 类型 | 断言 |
|---|---|
| 后端：`service/chat_delegation_test.go`（或同类） | `dependsOn` 为空时与 P1 单委派行为逐字段一致；声明未知依赖可登记并处于 `waiting`；依赖 done 后等待方被启动；自环、二元环、三元环、通过未知节点构成的环均被拒且零 spawn / 零事件 / 返回 `E_CHAT_DELEGATE_CYCLE` |
| 后端：失败传播 | A→B 且 C 独立，A failed 后 B 保持 `waiting`（不自动成功/失败/启动）、C 正常 done、A 的子轮次 done 带 `stopReason=error` 且 `ListChatActiveTasks(parentID)` 不再含已终态子轮次；新 requestId 重派替代 A 并更新依赖后 B 可启动；父取消仍只级联等待中的直接子，不扩散后代 |
| 后端：事件出口 | 对 DAG 各路径事件用 `emitChatTaskEvent` spy 断言公告先行、序号单调、父/子 sessionId 与 requestId 正确；成环拒绝零事件 |
| 后端：成本 | 注入子 `total_cost_usd=0.75`，父成本/M4 不变、子结果展示 0.75；M4 断言共用同一 `historySvc` 实例 |
| 前端：`aiChat.spec.js` | `requestId` + `eventSeq` 三态判别保持；缺 `dependsOn`/无 DAG 事件时按 P1 行为渲染；无新增 UI gating |
| E2E：`ai-chat.spec.js` | 不改导航与语义锚；如补 DAG mock 场景，从 `fixtures.js` 引入 `{ test, expect }`、mock 单一数据源 `wails-mock-defaults.js`、禁 `waitForTimeout`/`nth(n)`；不新增 spec 目录故不改 vitest `test.exclude` |

### 6. 跨层同步判定

| 同步项 | 判定 | 依据 |
|---|---|---|
| `model/` 导出 struct / App 方法签名 / `models.ts` / `App.js` / `App.d.ts` | 不触发 | DAG 入参在 service 域 MCP 工具契约表达；`ChatDelegateTaskParams` 非 `model/` 导出 struct，不参与 Wails 绑定 |
| `frontend/wailsjs/` 三处 | 不触发 | 无 struct / 签名变更 |
| 错误码 | **触发三处同步** | `E_CHAT_DELEGATE_CYCLE` 仅此一处新增 |
| `web_serve.go applySink` | 仅复核 | 无新增带事件 service，既有 `chatSvc.SetEventSink(sink)` 仍在列 |
| `server/ws.go` / WSHub seq | 不触发 | 补发判别用业务键，不碰 Emit/广播锁序 |
| `RPCHiddenMethods` | 不触发 | 不新增 App 方法 |
| 新面板 / UI gating | 不触发 | 复用 AiChatPanel 现有分桶与卡片 |
| `AiFunctionService` | 不触发 | 仅 MCP 桥工具入参 schema 在 service 域扩展 |

## Definition of Done (team quality bar)

* PRD 完成并逐项列出验收口径。
* `implement.jsonl` / `check.jsonl` 仅含 spec / research 文件。
* 已询问用户并获确认，执行 `task.py start` 进入 in_progress。

## Out of Scope (explicit)

* worktree 隔离、ACP `initialize` 握手、`decision gates` 实现、协议残余风险修复、E2E 新增资产（本次未变更 E2E，按最小必要验证范围执行）。
* 设计阶段 Out of Scope 曾列「生产代码」，用户后续确认「完了开始编码」后已解除；`server/ws.go`、`AiFunctionService`、`applySink`、`wailsjs`、App 签名、stream-json 通道、前端 UI gating 仍为永久硬边界。

## 决策记录（ADR-lite）

- **Context**：P1 已落地真实委派但仅支持独立子任务；Q3 需在不动事件主干与执行通道的前提下表达任务间依赖，并明确失败与状态语义。
- **Decision**：`requestId` 为节点 ID、service 域内存 DAG 注册表、登记时 DFS 无环校验、失败独立分支继续、事件与状态查询零新接口；新增 `E_CHAT_DELEGATE_CYCLE` 错误码三处同步。
- **Consequences**：模型可通过 `dependsOn` 声明乱序/并行依赖，成环在入口即被挡住；未知依赖永久不到达或依赖失败时节点停 `waiting`（需调用方用新 requestId 重派并取消原节点），等待期不计入在途、不阻塞父终态；不扩大 Wails/WS 契约面，端到端行为可通过现有事件与委派工具结果证伪。

## Research References

* 归档 Q3 结论：`../archive/2026-12/12-11-acp-p2-scope/prd.md` §6/7/9 — 首批第二、仅契约设计、失败传播「独立分支继续」。
* [`../archive/2026-12/12-11-acp-p2-scope/research/acp-initialize-feasibility.md`](../archive/2026-12/12-11-acp-p2-scope/research/acp-initialize-feasibility.md) — 能力发现仍静态标注，真 ACP 握手延后，DAG 不引入新协议客户端。
* `docs/spec/ai-chat-service.md` §11 — 事件单点、父子投影、二维判别、workState/stopReason、成本不变量与协议残余风险。

## Technical Notes

* 输入材料：归档 PRD 第 6/7/9 节、归档 `research/acp-initialize-feasibility.md`、`docs/spec/ai-chat-service.md` §11。
* 关键代码事实：`ChatDelegateTaskParams` 已含 `task/role/mode/timeoutMs/requestId`（`service/chat_delegation.go:72`）；父/子投影 `s.subagents map[child]parent`（`service/chat_service.go:230`）；成环检测已有 `planSubagentAnnouncementLocked` visited 范式（`:356`）可复用；`emitChatTaskEvent` 单点注入 `eventSeq`/`requestId`（§11）。
* 错误码同步点：`model/app_error.go:76-77`、`frontend/src/utils/error.js:24-25,110-122`、service 引用与单测断言。
* 规范入口：`docs/spec/ai-chat-service.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/logging-and-errors.md`、`docs/spec/browser-channel.md`、`docs/spec/e2e-testing.md`。
