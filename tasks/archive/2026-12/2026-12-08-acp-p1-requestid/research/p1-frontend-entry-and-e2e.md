# 研究：ACP P1 前端真实入口与 E2E 取证

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | 结论先行表 |
| 3 | 六项问题逐条取证 |
| 4 | 推荐方案 |
| 5 | 备选方案 |
| 6 | 取舍 |
| 7 | 证据索引 |
| 8 | 总结 |
| 9 |  Caveats / 未决项 |

## 1. 摘要

本文回答 ACP P1「对话内委派与幂等 requestId」的前端入口、子会话渲染、子任务问题与审批 UI 路径、E2E 语义锚、跨层同步触发面，以及现有代码中可直接复用或与 P1 冲突的点。取证范围为当前仓库 Go 后端、Vue 前端、E2E 基建与规范文档，所有结论均给出 `file:line` 依据。核心判断是：P0 已完成「契约预埋」，P1 的最小改造面在后端事件出口的真实 `sessionId` 传参与前端 `aiChat` store 的投影字段扩展；前端不应新增一级面板，入口优先落在 AI 对话面板输入区，并复用既有 `chat-question` / `chat-approval` 组件，但两者的提交路径与会话归属必须显式区分。

## 2. 结论先行表

| 问题 | 一句话结论 |
|---|---|
| Q1 P0 投影与最小改造点 | P0 投影在 `ChatService.subagents` 与前端 `aiChat.subagentSessions`；P1 最小改动是把 9 处 `emitChatTaskEvent` 的第二、四参数由「父、父」改为「父、真实归属会话」，并让 `ListChatActiveTasks` 能恢复子轮次 |
| Q2 前端真实入口 | 推荐 AI 对话面板输入框底栏新增委派入口 + 复用既有斜杠补全；备选工具箱内嵌 `XxxPanel.vue`；新增一级面板成本最高 |
| Q3 问题回填与审批 | 问题卡片可复用渲染，但提交必须改走「子会话应答」而非 `runChat`；审批弹窗与 `RespondChatApproval` 可直接复用，仅在弹窗中显示子会话来源 |
| Q4 E2E 语义锚 | 入口用 `data-panel-id="ai-chat"` / `data-action`；子会话分组、问题卡片、审批弹窗须新增语义锚，禁用 `nth(n)`、`td.nth(n)` 与活动栏下标；mock 新增字段在 `wails-mock-defaults.js`，`fixtures.js` 现有 `emitWailsEvent` 已够用 |
| Q5 跨层同步触发 | wailsjs 三处与错误码三处仅在新 App 方法 / 新 struct 字段 / 新错误码时触发；`applySink` 仅在新增带事件 service 时触发；WSHub seq 不改；新增桌面专属 RPC 须登记 `RPCHiddenMethods` |
| Q6 复用与冲突 | `subagentSessions`、`eventSeq` 守卫、`unknown` 占位、公告单点、审批按 requestId 路由均可复用；冲突集中在子轮次不可恢复、`eventSeq` 回退语义、问题提交走父会话、父取消不级联 |

## 3. 六项问题逐条取证

### 3.1 Q1：P0 子会话来源标记与按 `sessionId` 分组渲染现状，P1 最低改造点

**现状证据**

| 层 | 位置 | 事实 |
|---|---|---|
| 后端事件出口 | `service/chat_service.go:386-412` | `emitChatTaskEvent(name, payload, chatSessionID, sessionID)` 为 `chat-task:*` 统一出口；`sessionID != chatSessionID` 时先公告再投递原事件；`eventSeq` 按 `taskID` 单调分配 |
| 后端公告 | `service/chat_service.go:293-304` | `subagentAnnouncement(parent, child)` 载荷 `taskId=""`、`chatSessionId=parent`、`sessionId=child`、`childSessionId`、`parentSessionId`、`workState=running` |
| 后端投影 | `service/chat_service.go:312-347` | `subagents map[child]parent` 一子一父、禁成环、重复公告幂等；`announceSubagent` 是唯一写入口；锁序 `eventEmitMu → s.mu → emitCurrent` |
| 后端状态查询 | `service/chat_service.go:1213-1238` | `GetChatTaskState` 的 `SessionID` 恒为 `turn.chatSessionID`（父），`EventSeq` 取 `s.eventSeqs[taskID]` |
| 后端在途查询 | `service/chat_service.go:1244-1252` | `ListChatActiveTasks(chatSessionID)` 按 `turn.chatSessionID` 过滤；空串才返回全部会话 |
| 生产路径 | `service/chat_service.go:1091-1096`、`1186-1194`、`1648`、`1673`、`1793`、`1814`、`1909` | 9 处事件调用均为 `chatSessionID, chatSessionID`，即 `sessionId` 恒等于 `chatSessionId`；`announceSubagent` 生产路径不触发 |
| 数据契约 | `model/chat_session.go:90-100`、`114-126` | `ChatTaskState` 有 `workState`/`stopReason`/`sessionId`/`eventSeq`；`ChatTaskRunResult` 同字段；`SessionID` 注释明确「P1 子会话轮次改为子 id」 |
| 前端投影 | `frontend/src/store/aiChat.js:248-251` | `subagentSessions = ref({})`，仅由公告填充，child → parent，纯内存态 |
| 前端公告消费 | `frontend/src/store/aiChat.js:387-393` | `onChatSubagent` 取 `childSessionId || sessionId` 与 `parentSessionId || chatSessionId` 写入映射 |
| 前端恢复过滤 | `frontend/src/store/aiChat.js:367-377` | 按在途 `task.sessionId` 白名单保留子投影，历史公告丢弃 |
| 前端任务字段 | `frontend/src/store/aiChat.js:282-296` | `chatTasks[taskId]` 含 `chatSessionId`、`sessionId`、`workState`、`lastEventSeq:0` |
| 前端分组渲染 | `frontend/src/components/AiChatPanel.vue:763-793` | `displayMessages` 按 `t.sessionId` 分桶：父气泡按提交序在前，子会话更新成组、组首渲染标题 |
| 前端标签 | `frontend/src/components/AiChatPanel.vue:187-201` | `.chat-subagent-group-label` / `.chat-subagent-tag` 显示 `msg.sessionId`；`unknown` 占位带重试按钮 |

**P1 最低改造点**

1. 后端：`emitChatTaskEvent` 函数体（`service/chat_service.go:386-412`）已具备公告、序号、分桶所需全部能力，**无需改出口实现**；只需在真实委派产生的子轮次调用点传入 `sessionID=childSessionId`，让 `sessionId != chatSessionId` 成立。
2. 后端：`GetChatTaskState`（`service/chat_service.go:1232-1236`）与 `ListChatActiveTasks`（`service/chat_service.go:1244-1252`）必须让子轮次可被查询并回传子 `sessionId`，否则前端切回面板时子任务投影无法恢复。
3. 前端：`subagentSessions` 当前只存 child → parent（`frontend/src/store/aiChat.js:248-251`），P1 如需按任务展示 requestId/workState，应扩展该投影或在 `chatTasks` 增字段；现有 `displayMessages` 分桶（`frontend/src/components/AiChatPanel.vue:763-793`）可原样复用。
4. 前端：`restoreChatTaskState`（`frontend/src/store/aiChat.js:332-383`）已做「在途白名单保留子投影」，但白名单来自 `task.sessionId`；若后端仍回传父 id，子投影会被误清。

### 3.2 Q2：前端真实入口的推荐位置与备选

**可落点证据**

| 候选 | 位置证据 | 约束 |
|---|---|---|
| 对话输入框底栏 | `frontend/src/components/AiChatPanel.vue:286-359`：模板下拉、权限分段、停止/发送按钮同排 | 已有「操作条」语义，新增按钮无需改面板结构 |
| 斜杠命令 | `frontend/src/components/AiChatPanel.vue:245-269`、`1156-1275`；`frontend/src/store/aiChat.js:516-574` | 行首 `/` 触发，数据源 `GetDiscoveredSkills`/`RefreshDiscoveredSkills`，按会话 cwd 过滤；P1 不改 `AiFunctionService` |
| 工具箱内嵌面板 | `AGENTS.md:177`、`docs/spec/frontend-visual-conventions.md:78-84`、`frontend/src/components/ToolboxPanel.vue:14-35` | **新工具禁走 `el-dialog`**，一律 `XxxPanel.vue` 经 `<component :is>` 切换；工具箱为全局面板，不天然携带当前会话上下文 |
| 新增一级面板 | `AGENTS.md:227`、`docs/spec/prompt-library.md:88-97` | 四处同改：`SIDEBAR_PANELS`、`panelIconMap`、`Home` v-show、`SettingsPanel` 快捷键；`frontend/src/store/sidebarPanels.js:10-27` 已有 11 项，第 10 项起无 `Alt+数字` 固定映射（`Home.vue:624-636`、`ActivityBar.vue:466-469`） |

**推荐**：主入口放在 AI 对话面板输入框底栏（与模板/权限/发送同排），辅助入口复用既有 `/` 斜杠补全；委派运行时由 `delegate_task` 工具面在 `ChatService` 内触发（`claude stream-json` 通道不变），前端按钮主要用于发起带委派意图的对话与展示任务状态。

**备选**：工具箱内新增只读「委派任务管理」面板，遵循 `XxxPanel.vue` 规范，用于跨会话查看/取消子任务；不作为发起入口，因其不绑定当前会话 cwd 与在途轮次。

### 3.3 Q3：子任务问题回填与审批上下文的最小 UI 路径

| 环节 | 现有机制 | 证据 | P1 处理 |
|---|---|---|---|
| 问题载体 | 模型输出 ` ```chat-question ` 围栏 JSON，非独立 Wails 事件 | `service/chat_service.go:914-918`；`docs/spec/ai-chat-service.md:48-61` | 子会话问题沿用围栏，父会话消息流中渲染并标注来源 childSessionId |
| 卡片渲染 | `chatMarkdown.js` fence 分流为 `.chat-question` 卡片，选项带 `data-q`/`data-idx` | `frontend/src/utils/chatMarkdown.js:65-141` | 可直接复用，须补语义锚（见 3.4） |
| 卡片提交 | 事件委托点选 → 拼「用户通过选项卡片回答」文本 → `aiChatStore.runChat(...)` | `frontend/src/components/AiChatPanel.vue:941-1028` | **不能直接复用提交路径**：`runChat` 固定取 `selectedChatSessionId` 并追加父会话 user 消息（`frontend/src/store/aiChat.js:271-300`）；须新增按 childSessionId/requestId 的应答方法 |
| 已答态 | `answeredChatQuestions` 内存 map，key `sessionId:taskId`，不落盘 | `frontend/src/store/aiChat.js:579-591`；`frontend/src/components/AiChatPanel.vue:945-953` | 可复用，key 用子 sessionId 即可区分父子问题 |
| 审批请求 | `chat-approval:request` 事件 → FIFO 队列 → `ElMessageBox.confirm` → `RespondChatApproval(requestId, allow)` | `frontend/src/components/AiChatPanel.vue:1498-1557` | 可复用；后端 `registerApproval` 已按 `rt.chatSessionID` 登记（`service/chat_service.go:1684-1708`），弹窗补显子会话来源即可 |
| 审批路由 | `RespondChatApproval` 按 requestId 查 `s.approvals[requestID]`，再取 `ap.chatSessionID` 对应 stdin 写回 | `service/chat_service.go:1283-1307` | 子会话审批在子上下文闭环，无需父代答；与调研结论一致（`acp-mult-agent-orchestration-research.md:158`、`:279`） |
| 审批载荷 | `ChatApprovalRequest` 已有 `chatSessionId`/`taskId` | `model/chat_session.go:133-140` | 可用现有字段显示来源；若需 requestId 幂等字段另加基础类型 |

**最小 UI 路径**：子会话公告先到（父子映射建立）→ 父会话消息流渲染带来源标签的 `chat-question` 卡片 → 用户点选后按 childSessionId 路由应答到子会话 → 子会话工具调用触发 `chat-approval:request` → 复用审批弹窗在子会话上下文应答。禁止把审批降级为父会话的选项卡片：`docs/spec/ai-chat-service.md:50` 明确 AskUserQuestion 被禁用、审批走原生控制协议。

### 3.4 Q4：E2E 语义锚、禁用下标断言、fixtures 与 mock 增补

**现有语义锚与禁令**

| 类别 | 锚 / 禁令 | 证据 |
|---|---|---|
| 面板入口 | `data-panel-id="ai-chat"`，经 `openPanel(page, 'ai-chat')` | `frontend/e2e/fixtures.js:89-120`；`frontend/e2e/ai-chat.spec.js:84-91` |
| 直连动作 | `data-action="settings"` / `"terminal"` / `"devices"` | `frontend/src/components/ActivityBar.vue:22,27,54,225`；`docs/spec/e2e-testing.md:51-56` |
| 活动栏禁用下标 | 禁 `.activity-bar-item` nth 索引与 `findAll(...)[n]` | `docs/spec/e2e-testing.md:47-64`、`:66-74` |
| 表格禁用下标 | 禁 `td.nth(n)`，须经表头文本解析 `columnIndexOf` | `docs/spec/e2e-testing.md:76-85` |
| 面板顺序 | 从 `SIDEBAR_PANELS` 派生，禁硬编码 id 数组 | `frontend/e2e/sidebar-shortcuts.spec.js:23,43-45`；`docs/spec/e2e-testing.md:196-203` |
| EP 输入框 data-* | 属性落在内层 `<textarea>`，定位写法为 `[data-field="..."]` | `docs/spec/e2e-testing.md:87-94` |
| 现有风险点 | `ai-chat.spec.js:437-460` 对问题项用 `items.nth(0)` / `items.nth(1)`；`chatMarkdown.js:117,124` 仅输出 `data-q`/`data-idx` 位置属性 | 新增 P1 问题卡片断言必须改为按 `data-question` 文本或新增语义 id 定位，不得沿用下标 |

**P1 建议新增锚**：输入底栏委派按钮 `data-action="delegate-task"`；子会话分组/标签 `data-session-id` 与 `data-parent-session-id`；问题卡片来源 `data-source-session-id`；审批弹窗来源行按 `chatSessionId` 文本断言。现有 `.chat-subagent-group-label` / `.chat-subagent-tag`（`AiChatPanel.vue:187-195`）与 `.chat-question`（`chatMarkdown.js:132`）均为 class 断言，不足以区分多个子会话。

**fixtures.js / wails-mock-defaults.js 增补**

| 文件 | 现状 | P1 是否需改 |
|---|---|---|
| `frontend/e2e/fixtures.js:19-29,37-44,76-87,89-120` | 已提供 `wailsOverrides`、`getWailsCalls`、`emitWailsEvent`、面板/动作语义定位 | 事件注入与调用断言已够用；仅当出现可复用多步编排时再加 helper |
| `frontend/src/test/wails-mock-defaults.js:12,1050-1051` | 基础表 + E2E 合并表单一数据源 | 若新增委派 App 方法，须在基础表登记返回值；`docs/spec/e2e-testing.md:24-28` 禁止用例内重复硬编码 |
| `frontend/src/test/wails-mock-defaults.js:274-284,1004-1028` | `RunChat` 的 `__preEvents__`/`__events__` 载荷缺 `sessionId`/`workState`/`eventSeq` | 需补字段以驱动真实分桶与补发判别；新增 `chat-task:subagent` 样例事件 |
| `frontend/src/test/wails-mock-defaults.js:281-283,1044` | `ListChatActiveTasks` / `GetChatTaskState` 默认空 | 恢复用例需注入带 `workState`/`eventSeq`/`sessionId` 的在途轮次 |

### 3.5 Q5：从前端视角列跨层同步触发清单

| 同步项 | 现状证据 | P1 触发条件 | 判定 |
|---|---|---|---|
| wailsjs 三处 | `frontend/wailsjs/go/main/App.js:385,757,1045,1073`；`App.d.ts:197,383,527,541`；`models.ts:2342-2357,2491-2522` | 新增 App 方法（如 `DelegateTask`/`TaskStatus`/`TaskCancel`/子会话应答）或新增 `model/` 导出 struct 字段 | **条件触发**；仅扩展既有 ChatService 事件与字段则不触发 |
| 错误码三处 | `model/app_error.go:71-74`；`frontend/src/utils/error.js:20-23,108-159`；`docs/spec/logging-and-errors.md:130` | P1 幂等冲突、子任务不存在等若定义 `AppError` 码则触发 | **高概率触发**，需同步 `ErrorCode` + `WARNING_CODES` + 规范表 |
| `applySink` | `web_serve.go:356-378`，现有 chat 行 `m.app.chatSvc.SetEventSink(sink)` | 仅新增**带事件的 service** 时触发 | 在既有 `ChatService` 内扩展则不触发；若新建委派 service 则必须补行 |
| WSHub seq | `server/ws.go:219-251`，`Emit` 占号-入环-广播同 `seqMu` | 仅改 `Emit`/广播/环形缓冲时触发 | **不触发**；P1 继续用业务 `eventSeq`(`frontend/src/store/aiChat.js:395-419`) |
| `RPCHiddenMethods` | `main.go:262` 现清单无 chat 方法 | 新增纯桌面数据面方法时须登记；浏览器需用的委派方法保持开放 | **条件触发** |
| 新增面板四处 | `AGENTS.md:227`；`sidebarPanels.js:10-27`；`ActivityBar.vue:444-469`；`Home.vue:70-104`；`SettingsPanel.vue` | 新增一级面板时强制四处同改；第 10 项起无 `Alt+数字` | 推荐方案不触发 |
| 工具箱内新工具 | `AGENTS.md:177`；`ToolboxPanel.vue:14-35` | 走工具箱备选时须 `XxxPanel.vue` + `<component :is>` | 备选方案触发 |
| 事件出口纪律 | `docs/spec/browser-channel.md:129,260-265` | 所有 service 事件经 `emitCurrent`/EventSink，禁直调 `runtime.EventsEmit` | 全程约束，不因 P1 改变 |
| WS 上行边界 | `docs/spec/browser-channel.md:103` | 交互上行（含审批应答）走 `/api/rpc`，WS 仅 resume 一帧上行 | 全程约束，不为委派扩 WS 协议 |

### 3.6 Q6：现有代码中与 P1 冲突或可直接复用的点

| 类型 | 点位 | 证据 | 说明 |
|---|---|---|---|
| 可复用 | `subagentSessions` child→parent 投影与公告填充 | `frontend/src/store/aiChat.js:248-251,387-393` | 直接承接真实公告；仅字段粒度不足 |
| 可复用 | `eventSeq` 补发判别单点 | `frontend/src/store/aiChat.js:406-419`；`service/chat_service.go:364-412` | `<=` 忽略、`>` 应用、回退新纪元；P1 应在此单点叠加 requestId 判据 |
| 可复用 | `unknown` 占位 + 二次查无摘除 | `frontend/src/store/aiChat.js:356-365,258-259` | 断线展示可延续；注意 `chatInFlight` 排除 unknown |
| 可复用 | 公告唯一写入口与成环/冲突拒绝 | `service/chat_service.go:312-347` | P1 真实委派直接调用，不要另起映射写入口 |
| 可复用 | `chat-approval` 按 requestId 定位子会话 stdin | `service/chat_service.go:1283-1307`；`model/chat_session.go:133-140` | 审批无需新增 App 方法 |
| 可复用 | 斜杠补全与 skill 懒加载 | `frontend/src/store/aiChat.js:516-574`；`AiChatPanel.vue:1156-1275` | 新增 `/delegate` 不动 `AiFunctionService` |
| 冲突 | 子轮次不可恢复 | `service/chat_service.go:1232-1236,1244-1252` | `SessionID` 恒父 + 按 `chatSessionID` 过滤，切回面板子任务丢失 |
| 冲突 | `eventSeq` 回退语义 | `frontend/src/store/aiChat.js:411-414`；P0 PRD `:46`、`:65-72` | 新纪元无法区分服务端重启与旧帧补发，需 requestId 联合判别 |
| 冲突 | 问题提交固定走父会话 | `AiChatPanel.vue:1006-1028`；`aiChat.js:271-300` | 子会话问题若沿用 `runChat` 会变成父会话新消息 |
| 冲突 | 父取消不级联 | `service/chat_service.go:1158-1206` | `CancelChatTask` 仅按 taskId 中断/摘除，无子会话维度 |
| 冲突 | 成本口径仅形态断言 | `model/chat_session.go:110`；`docs/spec/ai-chat-service.md:203-207` | `ContextTokens` 按会话存储，真实委派后需防子 usage 累加到父 |
| 冲突 | 全局批次锁吞吐 | `service/chat_service.go:378-405`；P0 PRD `:71` | `eventEmitMu` 为全局锁，真实委派并发上升需评估粒度 |
| 约束 | 面板与快捷键 | `sidebarPanels.js:10-27` 已 11 项；`Home.vue:624-636` | 新面板无 `Alt+数字`，须自定义快捷键补位 |

## 4. 推荐方案

- 入口：AI 对话输入底栏加委派按钮，辅以既有 `/` 斜杠补全；不新增一级面板。
- 触发：真实委派工具面在 `ChatService` 内调用 `delegate_task`，由现有 `emitChatTaskEvent` 传子 `sessionId` 触发公告。
- 渲染：复用 `subagentSessions` + `displayMessages` 分桶，补 `data-session-id` 语义锚与来源标签。
- 问题：复用 `chat-question` 卡片渲染，新增按 childSessionId/requestId 的应答入口，禁止走 `runChat`。
- 审批：复用 `chat-approval:request` 队列与 `RespondChatApproval`，弹窗补显子会话来源，父不代答。
- 恢复：`GetChatTaskState`/`ListChatActiveTasks` 回传子 `sessionId`，`eventSeq` 与 requestId 联合判别新纪元。
- E2E：在 `wails-mock-defaults.js` 补事件载荷与 App 方法默认值；断言全用语义锚与文本定位。
- 同步：仅在新方法/新字段/新错误码时同步 wailsjs 三处与错误码三处；`applySink`、WSHub seq 不动。

## 5. 备选方案

- 入口备选：工具箱内嵌「委派任务管理」`XxxPanel.vue`，只读查看/取消，遵守 `<component :is>` 规范。
- 入口备选：新增一级面板，四处同改并取得自定义快捷键；仅当委派任务需要独立工作区时采用。
- 幂等备选：requestId 纯内存去重，重启即失效，换取零 schema 变更。
- 问题备选：子会话问题不回填父消息流，改为子任务详情面板内查看，减少父会话噪声。
- 事件备选：新增独立 `chat-task:delegate:*` 事件前缀，与现有 `chat-task:*` 隔离。

## 6. 取舍

| 维度 | 推荐 | 备选 | 取舍依据 |
|---|---|---|---|
| 入口成本 | 输入底栏 + 斜杠补全 | 新一级面板 | 避免四处同改与 `Alt+数字` 缺失（`AGENTS.md:227`、`sidebarPanels.js:20-26`） |
| 上下文 | 绑定当前会话 cwd/在途轮次 | 工具箱全局面板 | 委派需继承会话上下文，工具箱无天然会话绑定 |
| 幂等 | requestId 联合 eventSeq 判别 | 纯内存去重 | R2 风险要求区分重启与旧帧补发（P0 PRD `:46,71`） |
| 事件面 | 复用 `chat-task:*` + sessionId | 新事件前缀 | 复用 P0 出口与前端监听器，零新增事件注册 |
| 持久化 | 父子关系运行时投影 | 落盘 durable work | P0 PRD `:79`、`P1 PRD:80` 均未确认落盘必要 |

## 7. 证据索引

| 文件 | 关键行 | 用途 |
|---|---|---|
| `.trellis/tasks/archive/2026-12/12-07-acp-aichat-p0-design/prd.md` | 30、46、59-69、173、185-194 | P0 预埋定性、跨层清单、eventSeq 风险 |
| `.trellis/tasks/archive/2026-12/12-07-acp-aichat-research/research/acp-mult-agent-orchestration-research.md` | 84-94、131-158、208-249 | ACP 子会话语义、t3code 委派与问题回填边界 |
| `.trellis/tasks/12-08-acp-p1-requestid/prd.md` | 24、44-46、57-72、85-98 | P1 边界、P0 沉淀、四项遗留风险、待收敛问题 |
| `docs/spec/ai-chat-service.md` | 40、48-61、119-125、136-248 | 审批/选择题契约、事件表、P0 子会话投影规范 |
| `service/chat_service.go` | 293-347、364-412、1035-1146、1158-1307、1684-1708 | 公告、事件出口、轮次链路、取消、审批路由 |
| `model/chat_session.go` | 66-76、81-126、133-140 | 会话/任务/结果/审批契约字段 |
| `frontend/src/store/aiChat.js` | 248-296、332-419、516-574、579-591 | 投影、恢复、eventSeq 守卫、skill、已答态 |
| `frontend/src/components/AiChatPanel.vue` | 73-162、187-201、286-359、763-793、941-1028、1140-1329、1478-1569 | 输入区、子会话渲染、问题卡片、斜杠补全、事件监听 |
| `frontend/src/utils/chatMarkdown.js` | 65-141 | 问题卡片 HTML 与 data 属性 |
| `frontend/e2e/fixtures.js` | 19-29、37-44、76-120 | mock 注入、调用断言、事件派发、语义定位 |
| `frontend/e2e/ai-chat.spec.js` | 84-91、106-207、221-297、430-480 | AI 对话 E2E 现状与问题卡片下标断言 |
| `frontend/src/test/wails-mock-defaults.js` | 12、274-284、297-309、1000-1044、1050-1051 | 单测/E2E mock 单一数据源与事件描述符 |
| `docs/spec/e2e-testing.md` | 24-28、47-94、196-203 | mock 单一数据源、语义锚、禁用下标规则 |
| `docs/spec/cross-layer-contracts.md` | 11-29、45-69、202-239 | wailsjs 三处同步与具名 string 别名坑 |
| `docs/spec/browser-channel.md` | 103、129、260-265 | WS 上行边界、EventSink 纪律 |
| `docs/spec/logging-and-errors.md` | 130、189 | 错误码三处同步与 wails 升级回归 |
| `main.go` | 262 | `RPCHiddenMethods` 现清单 |
| `web_serve.go` | 356-378 | `applySink` 八服务清单 |
| `server/ws.go` | 219-251 | `Emit` 锁序与环形缓冲 |
| `AGENTS.md` | 131、136、177、227 | 关键规则：跨层、错误码、工具箱面板、新面板四处 |
| `frontend/src/store/sidebarPanels.js` | 10-30 | 面板 id/label/顺序真相源 |
| `frontend/src/components/ActivityBar.vue` | 14-54、225、444-469 | `data-panel-id`/`data-action` 与图标映射 |
| `frontend/src/views/Home.vue` | 70-104、624-636 | v-show 常驻挂载与 `Alt+数字` 边界 |

## 8. 总结

P1 的前端改造不是从零搭界面，而是把 P0 预埋的 `sessionId` 维度接到真实委派来源上：后端保留 `emitChatTaskEvent` 单点，前端保留 `subagentSessions`/`eventSeq`/`unknown` 三处既有消费逻辑，入口收敛在 AI 对话输入区，问题与审批复用现有卡片与弹窗。需要重点防的是两类假闭环：子轮次在恢复查询中仍按父会话口径返回，以及子会话问题提交被 `runChat` 静默写成父会话消息。

## 9. Caveats / 未决项

- P1 PRD `:80-83` 的假设仍待确认：requestId 是否需要 durable work 持久化；本文仅列纯运行时方案，不预判结论。
- `frontend/wailsjs/` 为生成产物且已 gitignore；新增 App 方法或 struct 字段后以 `wails generate module` 为准，手动同步仅作为无 wails CLI 的兜底（`docs/spec/cross-layer-contracts.md:11`、`:59`）。
- 现有 E2E `ai-chat.spec.js:439-460` 使用 `items.nth(0/1)` 定位问题项，与 `docs/spec/e2e-testing.md:47-85` 的语义锚/禁下标规则存在张力；P1 新增用例不得沿用，存量用例是否整改属实现阶段决策。
- `eventSeq` 回退新纪元与服务端重启不可区分是 P0 已知风险（`P1 PRD:46,71`）；本文只给出联合 requestId 的方向，具体判别语义需由头脑风暴收敛。
