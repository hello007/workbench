# ACP P2 阶段四 Q1 worktree 隔离设计（PRD）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | 硬边界（用户指定，不可突破） |
| 5 | Assumptions |
| 6 | 收敛结论总表（Q1–Q7） |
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

本轮对 ACP P2 阶段四 Q1「worktree 隔离」做生命周期、路径隔离、失败/取消语义与事件不变性设计，只做设计不写生产代码。结论：**每个委派子会话在 spawn 前独立创建一个基于父仓 HEAD 的 detached worktree，目录固定为 `<父仓根>/.worktree/<childSessionId>`，经父仓 `.git/info/exclude` 本地忽略，不触碰父工作树文件**；worktree 生命周期绑定子会话进程，随自然退出、Kill、`CloseAll` 与 spawn 失败回滚幂等回收，失败仅告警不改事件语义。与 Q3 `dependsOn` 的衔接为「DAG waiting 节点未 spawn 不创建 worktree，激活时复用同一 spawn 路径」；与 Q4 审批关卡的衔接为「审批/问题卡片均在子会话自己的 worktree 中发生、路由与状态零改动」。无启用开关、无共享树降级、无第五个工作态、无新事件前缀；事件仍走 `emitChatTaskEvent`，`requestId` + `eventSeq` 二维判别不变。任务独立创建为 `.trellis/tasks/12-13-acp-p2-q1-worktree/`，不触碰已归档的 `12-11-acp-p2-scope`、`12-11-acp-p2-q3-task-dag`、`12-12-acp-p2-q4-decision-gates`。

## 2. Goal

把「每个子会话独立 worktree」表达为可证伪的契约：创建时机与路径基线、父子隔离边界、回收触发点与失败语义、与 Q3 DAG 和 Q4 gate 的交互、`sessionId`/`requestId`/`eventSeq` 不变性，为后续实现阶段提供零歧义验收口径。设计严格限制在 service/chat 域与既有 MCP 委派工具面，不扩大 Wails/WS 契约面。

## 3. What I already know

- 用户硬边界：本轮只设计不写生产代码；逐项提问收敛（Q1–Q7 全部按推荐答案 A 收敛）；收敛后写 PRD 与整理 `implement.jsonl`/`check.jsonl`，最后询问是否 `task.py start`；不 commit、不 push、不归档。
- 归档 scope PRD 第 6/7/9 节 Q1 行已定：每个子会话独立 worktree；结束/取消后 worktree 可回收；父子工作树路径互不污染；`sessionId`/`requestId` 事件语义不变；创建或回收失败明确报错并保留主工作树，不静默降级到共享树。
- `docs/spec/ai-chat-service.md` §11：`emitChatTaskEvent` 为 `chat-task:*` 唯一出口（公告先行、`eventSeq` 注入、`eventEmitMu → s.mu → emitCurrent` 锁序）；父子投影一子一父、成环拒绝、删除传递清理；`workState` 五态、`stopReason` 仅 idle 有效；`requestId` + `eventSeq` 二维判别 `<=` 忽略、`>` 应用、回退新纪元；成本不变量禁止父/M4 累加子成本；result 行无轮次标识属残余风险。
- Q3 已落地契约：`ChatDelegateTaskParams.DependsOn []string` 在 service 域 MCP 入参表达；`dagNodes` 与 `delegations` 同键同锁（均为 `s.mu`）；成环拒绝 `E_CHAT_DELEGATE_CYCLE` 三处同步；依赖全 `done` 才由 `activateReadyDagNodes` 复用 `delegateTaskInternal` 的 spawn 路径；`waiting` 节点未 spawn、无事件、不在在途列表；失败传播「独立分支继续」，解阻塞须新 `requestId` 重派。
- Q4 已落地契约：gate 复用 `requires_action`、`chat-question`、`chat-approval:*`；审批路由 `RespondChatApprovalForSession(requestId, sourceSessionId, allow)` 校验来源会话，父不可代答；超时/取消走 `settleApprovals` 自动 deny + `chat-approval:cancelled`；零新增字段、事件、状态、定时器。
- 代码事实（`service/chat_delegation.go`）：`:455-460` 子会话 `cwd` 来自父会话 `sess.Cwd`，`:579` 传入 `spawnSessionProcess`，`:581-602` spawn 失败摘注册表/轮次/槽位并写 failed，`:620-626` 公告先行后发 queued 事件，`:711-748` DAG 激活复用同一 spawn 路径。
- 代码事实（`service/chat_service.go`）：`:1677-1728` `spawnSessionProcess` 把 `cwd` 交给 `processFactory` 作为命令工作目录；`:1269-1347` `cancelChatTask` 执行中取消只发 interrupt，排队取消摘队列，均不改进程生命周期；`:2317-2360` watchdog 空闲超时/中断无收尾才 `killSession`；`:2235-2266` `sessionProcessExit` 摘注册表、收尾审批、还槽位；`:2271-2285` `killSession` 终止进程；`:1557-1579` `CloseAll` 置 closing 后 Kill 全部进程。
- 基础设施事实：`util/git.go:96-109` `GitCommand.Execute` / `ExecuteWithContext` 为 30s 超时 git 执行面，取消以 `%w` 包装；本仓既有 `git worktree` 测试先例（`service/git_scan_test.go:11-34`），但 chat 域尚无 worktree 创建/回收代码。

## 4. 硬边界（用户指定，不可突破）

| 硬边界 | Q1 设计约束 |
|---|---|
| 本轮只设计不写生产代码 | 仅写 PRD 与 jsonl，不写 Go / Vue / 配置 / 测试生产代码 |
| 事件出口不变 | `chat-task:*` 一律经 `emitChatTaskEvent`；`requestId` + `eventSeq` 判别不变；不新增事件前缀 |
| 不改 `server/ws.go` | 补发帧用业务键二维判别，不碰 Emit/seq 锁序 |
| `AiFunctionService` 零改动 | worktree 生命周期在 service/chat 域与 MCP 委派入参表达 |
| `applySink` 仅复核 | 不新增带事件的 service，复核 `chatSvc.SetEventSink(sink)` 仍在列 |
| 降级路径不变 | worktree 创建/非 git 仓失败明确报错，**不静默降级到父子共享树**；无新开关引入双路径 |
| 不碰归档任务 | 不修改 `12-11-acp-p2-scope`、`12-11-acp-p2-q3-task-dag`、`12-12-acp-p2-q4-decision-gates` 及其产物 |

## 5. Assumptions

- worktree 是子会话进程的工作目录，不改变事件身份、父子投影、DAG 注册、审批路由与成本口径。
- 隔离边界以「子会话进程 `cmd.Dir` 指向独立 worktree」为准，父工作树路径永不作为子会话工作目录。
- 子会话 worktree 基于父仓 HEAD 的干净基线，不复制父工作树未提交改动；子对自己的 worktree 有完整写权限。
- worktree 生命周期绑定子会话进程而非幂等记录；幂等记录终态后保留供 `task_status` 查询。
- 进程空闲回收与轮次取消是两件事：取消只中断轮次，worktree 随进程最终退出才回收。

## 6. 收敛结论总表（Q1–Q7）

| 编号 | 主题 | 收敛结论（全部按用户确认的推荐 A） |
|---|---|---|
| Q1 | 创建时机与生命周期绑定 | 在幂等登记通过、进程槽位获取之后、`spawnSessionProcess` 之前创建；生命周期绑定子会话进程，不绑定 `requestId` 记录；DAG `waiting` 节点未 spawn 不创建 worktree，激活时复用同一 spawn 路径创建。 |
| Q2 | 根目录与忽略机制 | 默认根目录 `<父仓根>/.worktree/`；幂等写父仓 `.git/info/exclude` 追加 `.worktree/` 本地忽略规则，不新增/不修改 `.gitignore`，不改父工作树被跟踪文件。 |
| Q3 | 基线与路径隔离边界 | `git worktree add --detach <父仓根>/.worktree/<childSessionId> HEAD` 干净基线；不复制父未提交改动；子 `cmd.Dir` 仅指向该 worktree，父子路径互不污染。 |
| Q4 | 回收时机与失败语义 | `sessionProcessExit` / `killSession` / `CloseAll` Kill 后及 spawn 失败回滚路径调用 `git worktree remove --force <path>` 幂等回收；失败 `Warn` 记录并尝试 `git worktree prune`，不改事件/终态，不自动合并或删除父仓文件。 |
| Q5 | 错误码与报错通道 | 新增 `E_CHAT_WORKTREE_CREATE_FAILED`、`E_CHAT_WORKTREE_REMOVE_FAILED`、`E_CHAT_WORKTREE_NOT_GIT_REPO` 三码，warning 三处同步；创建失败在 `delegate_task` 工具结果返回明确错误、不 spawn、不发 `chat-task:*`；回收失败仅日志、不发事件。 |
| Q6 | 配置开关 | 不提供开关；隔离是 spawn 唯一行为；非 git 仓按 Q5 明确报错，不存在共享树降级分支。 |
| Q7 | 回收触发点与取消语义 | 仅在子会话进程终止收尾回收；`task_cancel` 仍只 interrupt 当前轮（排队则摘队列），worktree 在随后进程空闲/超时回收时释放；不改 `cancelChatTask` / `watchSession`。 |

## 7. Requirements

- 本轮仅产出 PRD 与 jsonl，不写生产代码、不运行 `task.py start`（除非用户最终确认）。
- **【Q1】** spawn 前创建独立 worktree，生命周期绑定子会话进程；DAG `waiting` 节点不创建，激活时走同一创建路径。
- **【Q2】** 根目录 `<父仓根>/.worktree/`，经 `.git/info/exclude` 本地忽略，父工作树零改动。
- **【Q3】** `git worktree add --detach <path> HEAD` 干净基线；父子路径互不污染。
- **【Q4】** 进程终止收尾与 spawn 失败回滚幂等回收；回收失败告警与 prune 兜底，不改事件语义。
- **【Q5】** 三专属错误码 warning 三处同步；创建失败明确报错且不发事件；回收失败仅日志。
- **【Q6】** 无开关、无共享树降级。
- **【Q7】** 取消只 interrupt 轮次，worktree 随进程回收；审批/问题卡片在隔离目录内、路由零改动。
- 与 Q3 `dependsOn` 交互：DAG 登记/成环校验/失败传播/解阻塞语义零改动，仅 spawn 路径多一步 worktree 创建。
- 与 Q4 gate 交互：`workState`/`stopReason`、`chat-approval:*`、`chat-question` 卡片、父不可代答约束零改动。
- 事件不变性：`emitChatTaskEvent` 单点、`sessionId` 父子维度、`requestId` + `eventSeq` 二维判别零改动。
- 跨层同步判定逐项给出结论；`applySink` / `server/ws.go` / `AiFunctionService` 仅复核。

## 8. Acceptance Criteria

* [x] Q1–Q7 逐项收敛（用户逐项确认，全部选推荐 A）。
* [x] PRD 明确生命周期、路径隔离、失败/取消语义、Q3/Q4 交互、事件不变性与可验收契约。
* [x] 跨层同步判定逐项列为触发/不触发/仅复核。
* [x] 测试矩阵覆盖后端、前端单测、E2E 三层可证伪断言。
* [x] `implement.jsonl` / `check.jsonl` 整理完成（仅 spec / research 文件，种子 `_example` 行删除）。
* [ ] 用户确认后才运行 `task.py start`；本轮不 commit / push / 归档。
* [ ] 未写生产代码（设计阶段保持）。

## 9. Technical Approach（契约与可验收设计）

### 9.1 创建与绑定（Q1/Q2/Q3）

- 创建点：`delegateTaskInternal` 获取 `procSem` 之后、`newChatDelegateSessionID()` 生成 childID 后、调用 `spawnSessionProcess` 之前。创建成功才把 `cwd` 从父 `sess.Cwd` 替换为 `<父仓根>/.worktree/<childID>` 并写入 `rt.cwd`；创建失败按 Q5 返回工具错误并走既有 spawn 失败回滚（摘 `sessions`/`turns`/`eventSeqs`、还槽位、写 `failed`）。
- 父仓根解析：以父会话 `cwd` 为起点定位 git 仓根（`git rev-parse --show-toplevel`，`util.GitCommand.Execute`），非 git 仓返回 `E_CHAT_WORKTREE_NOT_GIT_REPO`；不允许用应用安装目录或空 cwd 兜底。
- 忽略规则：幂等读 `<git 仓根>/.git/info/exclude`（`.git` 为文件时按 worktree 的 gitdir 重定向解析，与 `service/git.go:628` 既有解析口径一致），若尚无 `.worktree/` 行则追加；写失败按 Q5 创建失败通道处理。该操作只改 `.git/info/exclude`，不改父工作树被跟踪文件。
- 创建命令：`git worktree add --detach <父仓根>/.worktree/<childID> HEAD`，经 `util.GitCommand.Execute`（30s 超时）执行；目录已存在或 HEAD 无效均按创建失败显式报错，不复用、不覆盖、不降级。
- 隔离边界：子 `rt.cwd` 与 `spawnSessionProcess(rt, cwd, ...)` 的 `cmd.Dir` 恒为 worktree 路径；父会话 `rt.cwd` 与父进程 `cmd.Dir` 恒为父仓根；父子不共享工作目录，不复制父未提交改动。

### 9.2 生命周期与回收（Q4/Q7）

| 触发点 | worktree 动作 | 事件/终态影响 |
|---|---|---|
| `spawnSessionProcess` 失败（含解析失败） | 创建成功的 worktree 立即 `remove --force` 回滚 | 无 `chat-task:done`（同步返回工具错误），与 P1 启动失败契约一致 |
| `task_cancel` / 父取消级联 | 不改 worktree，只 interrupt 当前轮或摘排队轮 | 既有 `chat-task:done(cancelled)` 与 `chat-approval:cancelled` 零改动 |
| `sessionProcessExit`（自然退出/pump defer） | `remove --force` 幂等回收 | 排队轮失败收尾、审批 settle、槽位归还零改动 |
| `killSession`（空闲超时/中断无收尾/会话删除/参数变更重启） | Kill 后由 pump 的 `sessionProcessExit` 回收；`killSession` 本身不重复删 | 既有终态零改动 |
| `CloseAll` | Kill 全部进程后由各 pump 的 `sessionProcessExit` 回收 | 既有终态零改动 |
| 回收失败（`remove --force` 非 0） | `Warn` 记录路径与 stderr，尝试 `git worktree prune`；不删父仓文件、不自动合并 | 不发事件、不改 `workState`/`stopReason`、不改幂等表状态 |

- 回收幂等：同一 childID 目录被重复回收时 `remove --force` 对不存在路径返回非 0，按「已回收」静默处理并 `Warn`，不升级为错误、不重试无限循环。
- 与 `--resume` 的相容性：子会话进程常驻可通过 `claudeSessionID` 被复用；只要进程未退出，worktree 不回收；进程退出后 `claudeSessionID` 随会话元数据存在但对应 worktree 已删除，后续 respawn 需重建 worktree 后再 `--resume`（实现阶段在 `RunChat` 的 respawn 路径按同一创建契约处理，不在本轮扩大范围）。

### 9.3 与 Q3 DAG 的交互

- `delegate_task` 登记与 `dependsOn` 无环校验零改动；`waiting` 节点未 spawn，不创建 worktree、不占目录、不占槽位、无事件。
- 依赖满足后 `activateReadyDagNodes` 复用 `delegateTaskInternal(..., fromActivation=true)` 的同一 spawn 路径，worktree 创建逻辑只在此处单点存在，不出现第二套创建分支。
- 依赖 `failed`/`cancelled` 时等待方保持 `waiting`（独立分支继续），不创建 worktree；解阻塞仍以新 `requestId` 重派并显式声明新依赖。
- `task_status`/`task_cancel` 的返回结构与 DAG 观察面零改动；不新增 `worktreePath` 字段到 `ChatDelegateResult`（避免扩大 MCP 工具返回面与测试面），目录信息仅在日志与失败错误文本中出现。

### 9.4 与 Q4 decision gates 的交互

- 审批注册、未决审批表、`requires_action` 推导、`settleApprovals` 收口、父不可代答校验全部零改动；审批只是发生在子会话自己的 worktree 中的工具调用。
- `chat-question` 卡片、`data-source-session-id`、已答隔离键 `${childSessionId}:${taskId}:${requestId}` 零改动；回答走对应子会话，不因工作目录切换而改路由。
- 关卡超时仍等价于取消该轮（Q4 口径），worktree 不因审批或超时立即删除，随进程最终退出回收。

### 9.5 事件与降级不变性

- 所有 `chat-task:*`（`subagent` 公告、`queued`/`started`/`output`/`done`）仍由 `emitChatTaskEvent` 单点投递；公告先行、`eventSeq` 单调注入、`requestId` 身份与父子 `sessionId` 维度不变；创建/回收失败不产生新事件前缀。
- 前端不感知 worktree：无新字段、无新 App 方法、无新 UI gating；`requestId` + `eventSeq` 三态判别与子会话分桶渲染零改动。
- 降级路径仅有一条：worktree 不可用则明确报错并保持主工作树原样，**不存在共享树回退**。

## 10. Decision (ADR-lite)

- **Context**：P1/P2 已建立真实委派、稳定 `requestId`、DAG `dependsOn` 与审批 gates；Q1 要给子会话增加文件级隔离，同时不触碰事件出口、Wails/WS 契约与既有降级策略。
- **Decision**：把 worktree 作为子会话进程的私有工作目录，在 spawn 前单点创建、随进程终止幂等回收；路径、基线、忽略、错误码、与 DAG/gate 的衔接全部按第 9 节契约表达，零新增事件前缀、工作态、App 方法与配置开关。
- **Consequences**：父子文件写入互不可见，满足最严格隔离验收；取消不立即释放目录，需等进程空闲/超时回收（与现有常驻进程模型一致，避免删掉活跃 `cwd`）；非 git 仓的父会话无法委派，换来「不静默降级」的确定性；新增三错误码与 git 子进程调用带来少量测试面，但不扩大跨层契约面。

## 11. 测试矩阵（实现阶段执行，本轮只定口径）

| 类型 | 文件（沿用现有） | 断言点 |
|---|---|---|
| 后端：创建与绑定 | `service/chat_delegation_test.go` | 子会话 `cwd` 为 `<父仓根>/.worktree/<childID>`，父 `cwd` 不变；`git worktree list` 可见且 HEAD 与父仓一致；父未提交改动不出现在子 worktree；`.git/info/exclude` 幂等含 `.worktree/` 且父 `git status` 不显示该目录；`.gitignore` 未被创建/修改 |
| 后端：DAG 衔接 | `service/chat_delegation_dag_test.go` | `waiting` 节点零 worktree；依赖 done 激活后创建路径唯一且成功；成环/依赖失败零目录产生；`task_status` 返回字段零新增 |
| 后端：回收与失败 | `service/chat_service_test.go`、`service/chat_delegation_test.go` | spawn 失败回滚目录被清理且槽位归还；`sessionProcessExit` / `killSession` / `CloseAll` 后目录不存在；`remove` 失败记录 Warn 并执行 prune、事件序列与终态零变化；非 git 仓返回 `E_CHAT_WORKTREE_NOT_GIT_REPO` |
| 后端：事件出口 | 上述测试 + `emitChatTaskEvent` spy | 公告先行、`eventSeq` 单调、`requestId` 与父子 `sessionId` 正确；创建/回收失败无新增事件；无绕过统一出口的直发 |
| 后端：取消与 gate | `service/chat_p0_test.go`、`service/chat_questions_approvals_test.go` | `task_cancel` 后 worktree 仍在、进程存活时后续轮次 `cwd` 有效；审批注册/父代答拒绝/`settleApprovals` 在隔离目录下语义不变 |
| 前端单测 | `frontend/src/store/__tests__/aiChat.spec.js`、`frontend/src/components/__tests__/AiChatPanel.spec.js` | 无新字段/事件/UI；`requestId` + `eventSeq` 三态判别与子会话分桶零回归；错误码按 warning 分流 |
| E2E | `frontend/e2e/ai-chat.spec.js` | 复用现有语义锚；从 `fixtures.js` 引入 `{ test, expect }`、mock 单一数据源 `wails-mock-defaults.js`、禁 `waitForTimeout`/`findAll(...)[n]`/`td.nth(n)`；错误码断言从 `ErrorCode` 派生；不新增 spec 目录故不改 vitest `test.exclude` |
| 回归 | 门禁与残余风险 | 后端四层门禁（model/server ≥80%、service ≥76%、util ≥40%）与前端四指标 ≥70%；不得引入 result 伪修、成本累加或新工作态 |

## 12. 跨层同步判定

| 同步项 | 判定 | 依据 |
|---|---|---|
| `model/` 导出 struct | 不触发 | 目录为运行时路径，不进 `ChatDelegateResult` / `ChatTaskState`；错误码属 `model/app_error.go` 常量表，非 struct 字段 |
| App 方法签名 | 不触发 | 复用 `RunChat` 与 MCP `delegate_task`，无新 RPC |
| `frontend/wailsjs/` 三处 | 不触发 | 无 struct / 签名变更 |
| 错误码三处 | **触发** | 新增 `E_CHAT_WORKTREE_CREATE_FAILED`、`E_CHAT_WORKTREE_REMOVE_FAILED`、`E_CHAT_WORKTREE_NOT_GIT_REPO`：`model/app_error.go` + `frontend/src/utils/error.js` 的 `ErrorCode`/`WARNING_CODES` + `docs/spec/logging-and-errors.md` |
| `web_serve.go applySink` | 仅复核 | 不新增带事件 service，`chatSvc.SetEventSink(sink)` 仍在列 |
| `server/ws.go` / WSHub seq | 不触发 | 补发判别用 `requestId` + `eventSeq` 业务键 |
| `RPCHiddenMethods` | 不触发 | 不新增 App 方法 |
| 新面板 / UI gating | 不触发 | 复用 AiChatPanel 现有分桶、审批弹窗与问题卡片 |
| `AiFunctionService` | 不触发 | 无 AI 功能域改动 |
| 配置 / `AppSettings` | 不触发 | 无新增设置段，不触碰 `EnsureAllDefaults` / `PrivateCopy` 两单点 |

## 13. Definition of Done

* PRD 完成，Q1–Q7 全部收敛并列出可证伪验收口径。
* `implement.jsonl` / `check.jsonl` 仅含 spec / research 文件。
* 已询问用户并获确认，才运行 `task.py start` 进入 in_progress。
* 全程未 commit、未 push、未归档、未写生产代码（设计阶段）。

## 14. Out of Scope

- 本轮不修改任何业务代码（Go / Vue / 配置 / 测试皆不写）。
- 不替换 `claude stream-json`、不接 ACP JSON-RPC、不改 `AiFunctionService`。
- 不改 `server/ws.go`、`applySink`（仅复核）、Wails 生成面、App 方法签名、设置段。
- 不实现 worktree 隔离开关、不实现共享树降级、不新增事件前缀、工作态、`ChatDelegateResult` 字段或 UI 组件。
- 不复制父未提交改动、不自动合并子 worktree 改动回父工作树、不恢复失败残留目录。
- 不修复 result 行无轮次标识的协议残余风险。
- 不触碰三个已归档任务、不 commit / push / 归档。
- 不运行 `task.py start`（除非用户明确确认）。

## 15. Research References

- `.trellis/tasks/archive/2026-12/12-11-acp-p2-scope/prd.md` §6/7/9 — Q1 上游已收敛口径与六条硬边界。
- `.trellis/tasks/archive/2026-12/12-11-acp-p2-q3-task-dag/prd.md` — Q3 契约收敛与跨层同步判定借鉴。
- `.trellis/tasks/archive/2026-12/12-12-acp-p2-q4-decision-gates/prd.md` — Q4 契约收敛、章节结构与跨层同步判定写法借鉴。
- `docs/spec/ai-chat-service.md` §11 — 事件出口、状态机、二维判别、路由、DAG/gate 落地与残余风险真相源。
- `docs/spec/logging-and-errors.md` — 错误码三处同步、warning 分流与 slog 日志纪律。
- `docs/spec/git-blame.md`、`docs/spec/branch-compare.md` — git 调用 UTF-8 / 路径参数 / 分隔符约定（设计阶段仅参考，实现阶段按实际调用面取舍）。

## 16. Technical Notes

- 新任务目录：`.trellis/tasks/12-13-acp-p2-q1-worktree/`，状态 planning。
- 输入材料：归档 scope PRD §6/7/9 Q1 行、归档 Q3 PRD、`docs/spec/ai-chat-service.md` §11、归档 Q4 PRD。
- 关键代码点：`service/chat_delegation.go:455-460`（父 cwd 读取）、`:579`（spawn 调用）、`:581-602`（失败回滚）、`:620-626`（公告先行）、`:711-748`（DAG 激活复用）；`service/chat_service.go:1269-1347`（取消语义）、`:1557-1579`（CloseAll）、`:1677-1728`（spawn cmd.Dir）、`:2235-2266`（进程退出收尾）、`:2271-2285`（killSession）、`:2317-2360`（watchdog）；`util/git.go:96-109`（GitCommand 执行面）。
- 关键规范：`docs/spec/ai-chat-service.md`、`docs/spec/logging-and-errors.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/e2e-testing.md`、`docs/spec/test-coverage-gate.md`。
- 平台注意：Windows 路径分隔符与 `.git` 文件重定向（worktree/submodule）解析，沿用 `service/git.go:628` 既有口径，不另造解析器。

## 17. 总结

Q1 的本质是「给已有真实委派路径增加一个私有、可回收的工作目录，而不改变任何身份与事件语义」。七项决策全部收敛为复用与单点：创建复用 `delegateTaskInternal` 的 spawn 前点位（含 DAG 激活同一入口），目录复用父仓 HEAD 的 detached worktree，忽略复用 `.git/info/exclude`，回收复用进程终止收尾链，错误复用 MCP 工具结果与三处同步的 warning 错误码，取消复用既有 interrupt 语义，事件复用 `emitChatTaskEvent` 与 `requestId` + `eventSeq` 二维判别。结果是零新增字段、事件、状态、开关、App 方法、Wails 生成面与 UI；实现阶段只需按第 11 节测试矩阵把「独立创建、父子隔离、失败明确、回收幂等、事件零变」的可证伪断言补齐，即可验收 worktree 隔离落地。
