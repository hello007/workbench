# ACP P1 对话内委派与幂等 requestId（PRD）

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
| 9 | 技术方案：八项设计重点与同步、测试 |
| 10 | Decision（ADR-lite） |
| 11 | Definition of Done |
| 12 | Out of Scope |
| 13 | 总结 |
| 14 | Technical Notes |

## 1. 摘要

本任务是 ACP P0 契约预埋之后的 P1 设计任务，目标是在 WorkBench 现有 AI 对话能力之上设计「对话内委派与幂等 requestId」。本轮只产出设计与 PRD，不写业务代码、不运行 `task.py start`、不执行 `git commit` / `git push`。P1 的基线是：不替换现有 `claude stream-json` 通道，不修改 `AiFunctionService`，复用 P0 已落地的子会话投影、`eventSeq`、`workState`、`stopReason` 与 `sessionId` 事件维度，并解决 P0 审查遗留的四项风险——生产路径无真实子会话来源、`eventSeq` 回退无法区分服务端重启与旧帧补发、`eventEmitMu` 全局批次锁的吞吐评估、成本不重复计数缺少真实聚合验证。

八项高价值问题已按一问一答形式收敛，结论全部为 A：① `--mcp-config` 本地 stdio MCP server 工具面（实现前须做三参数兼容 Spike）；② `requestId` 落在新委派接口入参、幂等表内存态、不落盘；③ 每子会话一个独立 `chatSessionRuntime`、父取消仅级联等待中的直接子；④ 事件载荷增 `requestId` 做「身份 + 序号」二维判别；⑤ 子问题回填父会话但按子会话路由应答、审批在子会话上下文闭环；⑥ 子 token 按独立 transcript 隔离、子成本只展示不进父/M4 汇总；⑦ 输入底栏入口 + 斜杠补全、复用分桶渲染与 E2E 语义锚；⑧ 跨层同步精确触发、新增两个委派错误码、事件仍走 `ChatService` 统一出口。

## 2. Goal

在 P0 契约之上设计 P1 的最小可实现闭环：通过 `delegate_task` / `task_status` / `task_cancel` 工具面把真实委派接入 `ChatService`，以调用方稳定 `requestId` 保证重试幂等；明确父子会话上下文传递边界、父取消级联范围、子任务问题回填与审批上下文、真实成本口径与上下文 token 防重复计数；给出前端真实入口、子会话分组渲染、E2E 语义锚，以及错误码、App 方法签名、`model/` 导出 struct、`frontend/wailsjs/` 三处、`web_serve.go applySink`、`WSHub seq` 的同步清单。

## 3. What I already know

### 3.1 用户已明确的边界

- 任务目标为 P1 设计 + PRD，**不写业务代码**。
- **不替换**现有 `claude stream-json` 通道；**不修改** `AiFunctionService`。
- 复用 P0 已落地的子会话投影、`eventSeq`、`workState`、`stopReason`、`sessionId` 事件维度。
- 重点覆盖八项：委派工具面、稳定 `requestId` 与幂等、上下文传递边界、父取消级联、子问题回填与审批上下文、真实成本与 token 防重、前端入口与 E2E 语义锚、跨层同步清单。
- 所有文档使用简体中文；一问一答，每个问题提供推荐答案。
- 不执行 `git commit` / `git push`；不运行 `task.py start`，除非用户明确确认进入实现阶段。

### 3.2 P0 PRD 与调研报告关键结论

- P0 定位为「不换传输、只补契约」：静态能力声明、纯运行时父子投影、`chat-task:*` 事件 `sessionId` 维度、`workState`/`stopReason`/`eventSeq`/`sessionId` 字段、断线恢复丢弃历史子态、成本仅定义不变量。
- P0 已落地部分是**契约预埋**：9 处 `emitChatTaskEvent` 调用点 `sessionId` 恒等于 `chatSessionId`，公告不触发，`subagents` 恒空；P1 必须由真实委派触发公告，不得伪造子会话来源。
- ACP v1 已标准化子会话语义，但不提供 WorkBench 依赖的 claude 私有能力；推荐路径 P0 → P1 → P2，全程保留原厂通道。
- t3code 的委派输入含 `task`/`target`/`title`/`role`/`mode`/`timeoutMs`/`clientRequestId` 等；子线程只收任务 prompt + 角色，不复制父历史；同一 `clientRequestId` 重试返回同一 durable work；子任务问题可回填父，但审批必须在子会话上下文。

### 3.3 P0 沉淀契约（`docs/spec/ai-chat-service.md` §11）

- 父子投影：`ChatService.subagents map[childSessionID]parentSessionID`，一子一父、禁成环、重复公告幂等；唯一写入口 `announceSubagent`，锁序 `eventEmitMu → s.mu → emitCurrent`。
- 事件出口：`emitChatTaskEvent` 为 `chat-task:*` 统一出口，同一批次完成公告+序号+原事件投递；子事件首次到达自动先公告。
- 工作态五态与 `stopReason` 仅 `idle` 有效；`eventSeq` 为 per-task 单调业务序号，序号回退按新纪元接受。
- 成本不变量：祖先/父成本已含后代，禁止累加；上下文 used/size 不跨会话累加。

### 3.4 P0 审查遗留的四项风险（本轮输入）

| 编号 | 风险 | P1 处理决策 |
|---|---|---|
| R1 | P0 为契约预埋，生产路径 9 处事件调用 `sessionId` 恒等于 `chatSessionId`，公告事件不会真实发出 | Q1/Q3：真实委派工具面触发公告；子轮次传真实子 `sessionId`，不伪造来源 |
| R2 | `eventSeq` 回退按「新纪元」接受，无法区分服务端重启与旧帧补发 | Q2/Q4：`requestId` 二维判别；明确跨进程重发视为新纪元重放 |
| R3 | `eventEmitMu` 是全局批次锁，P1 真实委派后吞吐上升需评估 | 第 9.8 节：维持全局锁，给出量化评估门槛与拆锁触发条件 |
| R4 | 成本不重复计数当前只是接口形态断言 | Q6：注入真实子 result 行与 transcript 做可证伪聚合验证 |

## 4. Research References

| 研究文件 | 一句话结论 |
|---|---|
| [`research/p1-backend-tool-surface.md`](research/p1-backend-tool-surface.md) | 现有 `buildChatArgs` 无自定义工具参数；仓内唯一有先例的暴露方式是 `--mcp-config` 内联 stdio MCP server，`--tools`/`--allowedTools` 零取证不可用；审批 control 通道只承载 `can_use_tool` 与 `interrupt`，不能伪装工具调用。 |
| [`research/p1-frontend-entry-and-e2e.md`](research/p1-frontend-entry-and-e2e.md) | P0 投影与分桶渲染可直接复用；最小改造是子轮次传入真实 `sessionId`、让 `GetChatTaskState`/`ListChatActiveTasks` 回传子轮次；前端入口优先落在对话输入底栏，不新增一级面板；E2E 必须补齐语义锚并禁止沿用现有下标断言。 |
| [`../../archive/2026-12/12-07-acp-aichat-research/research/acp-parent-child-session.excalidraw.json`](../../archive/2026-12/12-07-acp-aichat-research/research/acp-parent-child-session.excalidraw.json) | P0 父子会话公告、消息、事件、停止与恢复约束时序图，P1 的委派链继承该时序。 |
| [`../../archive/2026-12/12-07-acp-aichat-research/research/t3code-delegate-task.excalidraw.json`](../../archive/2026-12/12-07-acp-aichat-research/research/t3code-delegate-task.excalidraw.json) | t3code 委派链路图，P1 工具面与 `requestId` 幂等设计的直接参考。 |
| [`../../archive/2026-12/12-07-acp-aichat-research/research/workbench-migration-roadmap.excalidraw.json`](../../archive/2026-12/12-07-acp-aichat-research/research/workbench-migration-roadmap.excalidraw.json) | P0/P1/P2 分层路线与全程基线，确认 P1 范围不越界。 |

> P1 实现阶段应新增一张本方案端到端时序图（`research/acp-p1-delegation-flow.excalidraw.json`），覆盖：模型调用 `delegate_task` → Go 侧幂等表检查 → 新子会话进程 → 公告 → 子事件流 → 结果回填与成本展示 → 父取消级联。本轮为设计阶段，仅登记待办，不生成图。

## 5. Assumptions（已确认）

- **【Q1】** 委派工具面走 `--mcp-config` 本地 stdio MCP server，标准 tool_use；实现前必须做 Spike 验证 `--mcp-config` + 长驻 `stream-json` + `--permission-prompt-tool stdio` 三者兼容，失败回退 prompt 围栏方案。
- **【Q2】** 父子关系与幂等表均为纯运行时内存态；跨服务重启由调用方重发同一 `requestId`，后端按结果引用去重；不引入新持久化文件与 schemaVersion。
- **【Q3】** 子会话运行采用每会话一个 `chatSessionRuntime`，复用现有进程/槽位/回收链路；新增本地 MCP server 进程属工具面边界，不属子会话运行实例。
- **【Q5】** 子会话问题卡片可复用 `chat-question` 围栏渲染，但提交必须走新增的子会话应答方法，不能走 `runChat`。
- **【Q7】** 前端入口与渲染复用 P0 已有投影，不新增一级面板。

## 6. Open Questions（已收敛）

| 编号 | 问题类型 | 问题 | 结论 |
|---|---|---|---|
| ~~Q1~~ | 边界 / Preference | ~~委派工具面以什么形式接入 `claude stream-json` 通道？~~ | **A**：`--mcp-config` 本地 stdio MCP server，标准 tool_use；前置三者兼容 Spike，失败回退 prompt 围栏 |
| ~~Q2~~ | 边界 / Preference | ~~稳定 `requestId` 的归属、幂等键与持久化边界？~~ | **A**：`requestId` 落在新委派接口入参，内存态幂等表，不改 `RunChat` 签名、不落盘 |
| ~~Q3~~ | 边界 / Preference | ~~子会话运行模型与父子取消级联如何落地？~~ | **A**：每子会话独立 `chatSessionRuntime`；父取消仅级联排队中或 `requires_action` 的直接子；槽位触顶返回明确错误 |
| ~~Q4~~ | 边界 / Preference | ~~`eventSeq` 回退与稳定 `requestId` 如何联合判别？~~ | **A**：事件载荷增 `requestId`，前端按「身份 + 序号」二维键判别；跨进程重发视为新纪元重放 |
| ~~Q5~~ | 边界 / Preference | ~~子任务问题回填与审批上下文的最小闭环？~~ | **A**：卡片回填父会话、按子会话路由应答；审批在子会话上下文闭环，父不代答 |
| ~~Q6~~ | 边界 / Preference | ~~真实成本与上下文 token 防重的聚合口径？~~ | **A**：子 token 按独立 transcript 隔离；子成本只展示不进父/M4；真实数据可证伪测试 |
| ~~Q7~~ | 边界 / Preference | ~~前端真实入口与子会话渲染形态？~~ | **A**：输入底栏 + 斜杠补全入口；复用 `sessionId` 分桶；E2E 用语义锚、禁 `nth(n)` |
| ~~Q8~~ | 边界 / Preference | ~~跨层同步清单哪些触发、哪些仅复核？错误码策略？~~ | **A**：model/App/wailsjs 触发；新增两个委派错误码三处同步；`applySink` 仅复核、`WSHub seq` 不触发 |

> Q1–Q7 由用户逐项确认；Q8 按推荐 A 收敛（用户未单独提出异议）。如最终确认时需调整 Q8，请明确指出。

## 7. Requirements

- 保持 `claude stream-json` 通道与 `ChatService` 进程模型不变。
- 保持 `AiFunctionService` 零改动。
- **【Q1】** 委派工具面走 `--mcp-config` 本地 stdio MCP server，标准 tool_use；Spike 为前置门槛。
- **【Q2】** `requestId` 落在新委派接口入参；幂等表内存态，键 = `requestId`；重试同一 `requestId` 返回同一 durable work；不改 `RunChat` 签名、不新增持久化文件。
- **【Q3】** 每子会话独立 `chatSessionRuntime`；父取消仅级联「排队中或 `requires_action`」的直接子；不等待的后代可继续；槽位触顶返回明确错误。
- **【Q4】** 事件载荷增 `requestId` 做二维判别；跨进程同 `requestId` 视为新纪元重放；不改 P0 `eventSeq` 分配口径。
- **【Q5】** 子问题卡片回填父会话但按子会话路由应答；审批在子会话上下文闭环，父不代答。
- **【Q6】** 子 token 按独立 transcript 隔离；子 result 成本只展示不进父/M4；测试注入真实数据做可证伪断言。
- **【Q7】** 输入底栏 + 斜杠补全入口；复用分桶渲染；E2E 用语义锚，禁用 `nth(n)`。
- **【Q8】** model/App/wailsjs 同步触发；两个新错误码三处同步；`applySink` 仅复核、`WSHub seq` 不触发；新方法不入 `RPCHiddenMethods`。
- 复用 P0 的 `sessionId`、`eventSeq`、`workState`、`stopReason`、父子投影与 `emitChatTaskEvent` 统一出口。
- 上下文传递边界：子任务只收任务 prompt 与角色，不复制父会话历史。
- 覆盖 `delegate_task` / `task_status` / `task_cancel` 工具面契约与稳定 `requestId` 幂等语义。
- 覆盖跨层同步清单与测试策略（后端单测、前端单测、E2E 语义锚、事件恢复、真实成本聚合）。

## 8. Acceptance Criteria

- [x] `prd.md` 存在，含目录、摘要、需求、验收标准、技术方案、决策、排除项、总结。
- [x] 保持 `claude stream-json` 通道与 `ChatService` 进程模型不变，`AiFunctionService` 零改动。
- [x] Q1–Q8 全部收敛，八项设计重点各有契约定义与验收断言（见第 9 节）。
- [x] 跨层契约同步清单逐项标注触发条件与同步动作（见第 9.9 节）。
- [x] 测试策略覆盖后端单测、前端单测、E2E 语义锚、事件恢复与真实成本聚合验证（见第 9.10 节）。
- [x] 全程未写业务代码、未执行 `git commit` / `git push`、未运行 `task.py start`。
- [ ] 实现阶段前置门槛：Spike 验证 `--mcp-config` + 长驻 `stream-json` + `--permission-prompt-tool stdio` 三者兼容（不在本轮执行）。

## 9. 技术方案：八项设计重点与同步、测试

### 9.1 工具面：`delegate_task` / `task_status` / `task_cancel`

| 项目 | 设计 |
|---|---|
| 挂载 | 在 `buildChatArgs` 增加 `--mcp-config` 内联 JSON，启动一个本地 stdio MCP server（Go 进程内服务边界），暴露三个工具；复用 `service/ai_function.go:1683` 的 `--mcp-config` 先例，不复用 `AiFunctionService` 代码。 |
| 前置 Spike | 实现阶段先验证三者兼容：`--mcp-config` + 长驻 `stream-json` + `--permission-prompt-tool stdio`。仓内只有 `-p` 单次 + `--mcp-config` 与流式输入 + `--resume` 的分别实测，组合无实测；不通过则回退 prompt 围栏方案并重新设计工具面。 |
| 边界 | `--permission-prompt-tool stdio` 的 control 通道仅承载 `can_use_tool` 与 `interrupt`，**不承载工具调用**；`--tools` / `--allowedTools` 因零取证不使用。 |
| `delegate_task` 入参 | `task`（任务 prompt）、`role`（角色，限制枚举）、`mode`（`async`/`wait`）、`timeoutMs`（仅 wait，上限 45 秒，超时不取消子任务）、`requestId`（调用方稳定键）；P1 不接 `target`/`isolation`（属 P2）。 |
| `task_status` 入参 | `requestId` 或 `childSessionId`；返回子任务状态、结果引用、`eventSeq` 基准。 |
| `task_cancel` 入参 | `requestId` 或 `childSessionId`；仅对目标子任务中断，不隐式级联父。 |
| 上下文边界 | 子任务只接收 `task` + `role` instruction，由 `spawnSessionProcess` 新建独立 `claudeSessionID`（不带 `--resume` 父 session），**不复制父会话历史**；返回值标注来源子会话。 |

### 9.2 稳定 `requestId` 与幂等语义

| 项目 | 设计 |
|---|---|
| 落点 | 新委派接口/工具入参；不改 `App.RunChat` 与 `ChatService.RunChat` 签名。 |
| 幂等表 | `ChatService` 内存态 `delegations map[requestId]*delegationRecord`；字段：`requestId`、`chatSessionId`、`childSessionId`、`status`、`resultRef`、`eventSeq` 基准。 |
| 重试语义 | 同一 `requestId` 且参数一致 → 返回同一 durable work（不新建子任务）；同一 `requestId` 参数冲突 → `E_CHAT_DELEGATE_CONFLICT`；未带 `requestId` → 生成新键并新建工作。 |
| 生命周期 | 跟随会话/轮次收尾清除，不落盘；服务重启后由调用方重发同一 `requestId`，后端按 `resultRef` 去重，不重复执行；跨进程重启不在 P1 的严格幂等范围。 |
| 并发 | 幂等表的写入与读取在同一 `s.mu` 临界区完成，避免两个同 `requestId` 委派并发创建两个子任务。 |

### 9.3 子会话运行模型与父取消级联

| 项目 | 设计 |
|---|---|
| 运行实例 | 每子会话一个 `chatSessionRuntime`，子 `sessionId` 作为 `s.sessions` 注册表键；复用 `processFactory` / `spawnSessionProcess` / 槽位上限 4 / 空闲回收。 |
| 槽位触顶 | 返回 `E_CHAT_PROCESS_LIMIT`，不静默排队；错误提示明确「同时运行的对话/子任务已达上限」。 |
| 父取消判据 | 按 `s.subagents` 投影找直接子；仅对「排队中（`queue` 非空）或执行中带未决审批（`requires_action`）」的子轮次发 `interrupt`；不等待的后代继续运行。 |
| 防环 | 级联遍历复用 `clearSubagentProjectionLocked` 的不动点/visited 思路，拒绝成环投影导致死循环。 |
| 审批取消 | 级联取消时，被取消子会话的未决审批按既有 `settleApprovals` 自动 deny 并发 `chat-approval:cancelled`。 |

### 9.4 `eventSeq` 与 `requestId` 联合判别

| 项目 | 设计 |
|---|---|
| 载荷 | `chat-task:*` 事件增 `requestId` 字段（基础 string，禁用具名 string），与现有 `taskId`/`chatSessionId`/`sessionId`/`eventSeq`/`workState` 并存。 |
| 前端二维键 | 按 `requestId` 分桶记录 `lastEventSeq`：同一 `requestId` 沿用 P0（`<=` 忽略 / `>` 应用 / `<` 新纪元重置）；不同 `requestId` 或首次出现一律新轮次。 |
| 跨进程语义 | 服务重启后调用方重发同一 `requestId`，后端生成新 taskID 与从 0 开始的 `eventSeq`；前端看到同 `requestId` 且序号回退，按新纪元接受并重置基准，明确是「新进程上的重放」，不视为旧帧补发。 |
| 兜底 | 前端重建/面板切回时按后端在途白名单刷新，丢弃本地已无对应在途任务的旧基准，避免跨进程旧帧误判。 |
| 不变 | 不改 P0 的 `eventSeq` 分配口径（per-taskID 单调），不改 `server/ws.go` 的 Emit/seq 锁序。 |

### 9.5 子问题回填与审批上下文

| 项目 | 设计 |
|---|---|
| 回填 | 子会话 question 围栏事件带 `sessionId=child`、`requestId`、`chatSessionId=parent`；父会话消息流渲染带来源标签的卡片，锚 `data-source-session-id`。 |
| 应答 | 用户点选卡片调用新增子会话应答 App 方法（按 `childSessionId` + `requestId` 路由），**不调用 `runChat`**，避免写成父会话消息。 |
| 已答态 | 复用 `answeredChatQuestions` 内存 map，key 扩为 `childSessionId:taskId:requestId`。 |
| 审批 | 子会话工具审批走既有 `chat-approval:request` + `RespondChatApproval`；后端按 `requestId` 找到审批记录并写回对应子会话 stdin；弹窗显示来源子会话，父仅见提醒、不可代答。 |
| 载荷扩展 | `model.ChatApprovalRequest` 增来源会话字段（基础 string），供弹窗显示；不改审批应答协议。 |

### 9.6 真实成本口径与上下文 token 防重

| 项目 | 设计 |
|---|---|
| token 隔离 | 子会话独立 `claudeSessionID` 与 transcript，`ContextTokens` 从各自 transcript 末条 usage 读取；父轮只取父 transcript，不累加任何子 usage。 |
| 成本取数 | 从子 result 行解析 `total_cost_usd`，作为展示字段随委派结果返回；只在子任务卡片显示。 |
| 不变量 | 祖先/父成本已含后代：父会话/M4 `Stats.TotalCostUSD` 不做二次累加；子成本不进入 M4 聚合。 |
| 验证 | 单测注入带 `total_cost_usd=0.75` 的子 result 行 + 带 usage 的子 transcript，断言父 `ContextTokens` 不变、父/M4 成本不增加、子卡片成本显示为 0.75；禁止只断言「载荷无成本字段」的空跑假绿。 |

### 9.7 前端入口、渲染与 E2E 语义锚

| 项目 | 设计 |
|---|---|
| 入口 | AI 对话输入底栏新增 `data-action="delegate-task"` 按钮；辅助复用 `/` 斜杠补全发起带委派意图的对话；不新增一级面板。 |
| 渲染 | 复用 `subagentSessions`（child→parent）与 `displayMessages` 按 `sessionId` 分桶；父会话消息流中按来源分组显示子输出，组首渲染来源标签。 |
| 恢复 | `GetChatTaskState`/`ListChatActiveTasks` 回传子轮次的真实 `sessionId`；`restoreChatTaskState` 按在途白名单保留子投影，历史公告不重建。 |
| E2E 锚 | 入口 `data-action="delegate-task"`；子分组 `data-session-id`/`data-parent-session-id`；问题卡片 `data-source-session-id`；审批弹窗按来源会话文本断言。 |
| E2E 纪律 | 从 `frontend/e2e/fixtures.js` 引入 `{ test, expect }`；mock 单一数据源 `wails-mock-defaults.js` 补新事件载荷与 App 方法默认值；禁 `waitForTimeout`、`findAll(...)[n]`、表格 `td.nth(n)`；新增 spec 目录须同步 vitest `test.exclude`。 |

### 9.8 `eventEmitMu` 全局批次锁吞吐评估（R3）

| 项目 | 设计 |
|---|---|
| 现状 | `eventEmitMu` 保证单次调用的公告→序号→原事件连续投递，不提供全局 FIFO；P0 无真实委派，吞吐压力未暴露。 |
| P1 决策 | **维持全局锁**，不做拆锁改造；P1 子会话数量受槽位上限 4 约束，事件批次短期可控。 |
| 评估门槛 | 实现阶段以单会话连续 1000 次 `chat-task:output` + 4 并发子会话压测为基准；若 P95 事件投递延迟 > 50ms 或出现可观测卡顿，才启动拆锁设计（改为 per-sessionId 批次锁 + 公告单点仍走全局锁）。 |
| 纪律 | 任何拆锁必须保持 `eventEmitMu → s.mu → emitCurrent` 锁序与「公告先于子事件」不变；禁止以吞吐为由牺牲 ACP 公告先行契约。 |

### 9.9 跨层契约同步清单

| 同步项 | P1 判定 | 触发条件 | 同步动作 |
|---|---|---|---|
| `model/` 导出 struct | **触发** | 新增委派参数/结果/状态、审批来源字段、子结果成本字段、`requestId` 载荷字段 | 字段只用基础 `string`/`bool`/数字，禁用具名 string 类型 |
| App 方法签名 | **触发** | 新增 `DelegateTask`/`TaskStatus`/`TaskCancel`/子会话应答方法；`RunChat` 签名不变 | 新方法与现有 `RunChat` 等薄委托风格一致 |
| `frontend/wailsjs/` 三处 | **触发** | 随上述签名与 struct 变更 | 同步 `App.js`/`App.d.ts`/`models.ts`；具名 string 须手动补 `models.ts` 别名 |
| 错误码三处 | **触发** | 新增 `E_CHAT_DELEGATE_CONFLICT`、`E_CHAT_DELEGATE_NOT_FOUND` | 同步 `model/app_error.go` 常量表 + `frontend/src/utils/error.js` `ErrorCode`/`WARNING_CODES` + `docs/spec/logging-and-errors.md`；槽位触顶复用 `E_CHAT_PROCESS_LIMIT` |
| `web_serve.go applySink` | **仅复核** | 仅当新增**带事件的独立 service** 时触发 | P1 事件全部经既有 `ChatService.emitChatTaskEvent` 投递，委派服务不直接发事件，故不触发；复核 `chatSvc.SetEventSink(sink)` 仍在列 |
| `WSHub seq` | **不触发** | 仅当改 `Emit`/广播/环形缓冲时触发 | 保持「占号-入环-广播」同 `seqMu` 临界区与锁序；不改 `server/ws.go` |
| `RPCHiddenMethods` | **不触发** | 新增纯桌面数据面方法时须登记 | 委派方法浏览器通道也要用，保持开放 |
| 新增一级面板 | **不触发** | 仅当选 C 方案时触发 | P1 选 A，不新增面板 |
| 能力字段 `subagents` | **触发表决** | P1 接真实委派后 | `ChatCliInfo.capabilities.subagents` 由 false 置 true，随 `models.ts` 同步 |

### 9.10 测试策略

| 测试类型 | 范围 | 关键断言 |
|---|---|---|
| 后端单测 | 委派工具面、幂等表、级联取消、成本聚合 | 同 `requestId` 参数一致不新建子任务；冲突返回 `E_CHAT_DELEGATE_CONFLICT`；查无返回 `E_CHAT_DELEGATE_NOT_FOUND`；父取消仅级联等待中的直接子、不等待后代继续；子 result 成本与 usage 不累加到父 |
| 前端单测 | `aiChat.js` store、`AiChatPanel.vue` 组件 | `requestId`+`eventSeq` 二维判别（`<` 新纪元 / `<=` 忽略 / `>` 应用）；子轮次状态恢复；问题卡片按子会话路由应答、不走 `runChat`；能力字段降级 |
| E2E | `frontend/e2e/ai-chat.spec.js` | 用 `data-panel-id`/`data-action`/`data-session-id`/`data-source-session-id` 语义锚；断言委派入口、子分组、问题卡片来源、审批来源；禁 `nth(n)` 与硬编码下标 |
| 事件恢复 | 后端 + 前端组合 | 跨进程同 `requestId` 视为新纪元；旧帧补发不推进状态；子会话在途白名单保留、历史公告不重建 |
| 成本聚合 | 后端单测 + result 注入 | 注入真实 `total_cost_usd=0.75` 与带 usage 的子 transcript，断言父 token/成本不变、子卡片显示 0.75；P0 空跑断言禁止复用 |

## 10. Decision（ADR-lite）

**Context**：P0 已完成不换传输的契约预埋，但无真实子会话来源；P1 必须在不丢失 claude 私有能力（`--resume`、`--json-schema`、result 成本、`chat-question` 围栏、审批控制协议）的前提下接入真实委派。同时，P0 遗留的 `eventSeq` 回退歧义、全局锁吞吐与成本假绿必须在 P1 给出可验证处理，且不能无限扩大同步面。

**Decision**：八项决策全部选择 A——`--mcp-config` 本地 stdio MCP server 工具面（前置 Spike）；`requestId` 内存态幂等；每子会话独立进程 + 精确级联取消；`requestId` 二维事件判别；子问题回填但按子会话应答、审批在子上下文；子 token/成本隔离且只展示不汇总；前端对话内入口 + 分桶渲染 + 语义锚；精确跨层同步 + 两个新错误码，事件仍走 `ChatService` 统一出口。

**Consequences**：
- 收益：保留原厂通道与 `AiFunctionService` 零改动；复用 P0 全部字段与渲染链；幂等与恢复有共同业务身份；成本口径可真实验证；跨层同步面可控。
- 代价：新增本地 MCP server 进程与服务边界；受槽位上限 4 约束；跨服务重启不提供严格幂等（由调用方重发 + 结果引用去重补偿）。
- 风险：三者参数组合未经仓内实测，须以 Spike 为前置门槛；全局 `eventEmitMu` 在并发子会话下可能成为瓶颈，按 9.8 门槛评估拆锁；前端 `requestId` 判别需防止旧基准跨进程残留。

## 11. Definition of Done

- PRD 完成且所有 Open Questions 收敛为零。
- 用户明确确认设计结论；实现阶段另行启动，不在本任务自动进入。
- 向用户报告：PRD 路径、已确认的关键决策、明确排除项、未做的事（未写业务代码、未 commit/push、未 start）。
- 进入实现阶段前：先按 Trellis 要求整理 `implement.jsonl` / `check.jsonl`，并明确确认后才运行 `task.py start`。

## 12. Out of Scope

- 不修改任何业务代码（Go / Vue / 配置 / 测试皆不写）。
- 不替换 `claude stream-json` 通道，不接入 ACP JSON-RPC 传输。
- 不修改 `AiFunctionService`。
- 不实现 worktree 隔离、多 provider 接入、task DAG、decision gates、elicitation 替代（P2 范畴）。
- 不实现跨服务重启严格幂等（Q2 已限定内存态）。
- 不新增独立子会话一级面板与跨会话总览（Q7 已限定对话内入口）。
- 不执行 `git commit` / `git push`。
- 不运行 `task.py start`。

## 13. 总结

P1 的本质是「在 P0 契约上接真实委派」：保留 `claude stream-json` 通道，通过 `--mcp-config` 工具面触发真实子会话公告，以稳定 `requestId` 建立幂等与恢复判别的共同基准，并把上下文边界、取消级联、审批上下文、成本口径与前端渲染收敛为可验证契约。八项决策均为最小同步面方案，任何超出 P1 范围的能力（worktree、多 provider、跨重启严格幂等）均明确后置。当前 PRD 为设计完成版本，实现阶段须另行确认并先做参数组合 Spike。

## 14. Technical Notes

- 新任务目录：`.trellis/tasks/12-08-acp-p1-requestid/`，状态 planning。
- 输入材料：P0 PRD（`.trellis/tasks/archive/2026-12/12-07-acp-aichat-p0-design/prd.md`）、调研报告（`.trellis/tasks/archive/2026-12/12-07-acp-aichat-research/research/acp-mult-agent-orchestration-research.md`）、`docs/spec/ai-chat-service.md` §11、P0 审查遗留风险（用户本轮输入）。
- 本仓关键规范：`docs/spec/ai-chat-service.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/logging-and-errors.md`、`docs/spec/browser-channel.md`、`docs/spec/e2e-testing.md`、`docs/spec/frontend-visual-conventions.md`、`docs/spec/dashboard-metrics.md`。
- 关键代码位置：`service/chat_service.go`（`buildChatArgs` 923-962、`emitChatTaskEvent` 386-412、`announceSubagent` 312-347、`CancelChatTask` 1158-1207、`RespondChatApproval` 1283-1311、`parseChatStreamLine` 1407-1417）、`model/chat_session.go`（任务/审批/能力契约）、`app_chat.go`（App 薄委托）、`web_serve.go:356-378`（applySink）、`server/ws.go:219-251`（Emit/seq）。
- 关键代码位置（前端）：`frontend/src/store/aiChat.js`（投影/恢复/eventSeq 判别）、`frontend/src/components/AiChatPanel.vue`（输入区/分桶/问题卡片/审批）、`frontend/src/utils/chatMarkdown.js`、`frontend/e2e/fixtures.js`、`frontend/src/test/wails-mock-defaults.js`。
- 跨层同步规则要点：修改 App 方法签名或 `model/` 导出 struct 须手动同步 wailsjs 三处；具名 string 类型作 Wails 参数/返回值须手动补 `models.ts` 别名；新增错误码须三处同步；新增带事件 service 须补 `applySink`；改 `Emit`/广播须维持 `seqMu` 临界区与锁序。
- 全局规范：方案类文档须带目录/摘要/总结，数据类内容用表格，流程类内容用 Excalidraw 图；Mermaid 节点标签一律双引号包裹。
