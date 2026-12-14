# 研究：WorkBench「AI 功能」面板交互确认能力

- **Query**：在 Wails 桌面应用 WorkBench 中，「AI 功能」面板（`service/ai_function.go` 的 `AiFunctionService`）以 `claude -p --output-format stream-json --verbose --permission-mode <mode>` 一次性 stdin 方式执行 skill，导致需要用户交互确认的 skill（典型如 `/release` 发版流程需要确认版本号、处理工作区未提交改动）会阻塞或无法确认。请调研并给出可行的改造路径。
- **Scope**：internal（本仓源码、配置、`docs/spec/` 契约、任务内实测记录）。本次未做外部网络检索；CLI 行为一律以本仓代码事实与本仓留存的实测文档为准，不臆测。
- **Date**：2026-11-27
- **任务目录**：`.trellis/tasks/11-27-ai`
- **说明**：下发的任务文本为 GBK 误解码乱码，本文按可辨识语义还原；若还原有偏差，以发起人原始需求为准。

---

## 摘要

**结论前置**：

1. **根因在输入通道，不在模型**：AI 功能每段起一个 `claude -p` 进程，prompt 经 stdin 写入后**立即关闭写端**（`service/ai_function.go:1278-1283`）；本仓实测记录表明 stdin 关闭后 CLI 处理完在途轮次即退出、每轮一条 `result`（`.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:17`）。因此模型提出「请确认版本号」时本轮已结束，后端 `pumpOutput` 归档并发 `ai-task:done`（`service/ai_function.go:2115-2213`），而前端输出区是纯文本 `<pre>`（`frontend/src/components/AiFunctionPanel.vue:188-196`），**没有任何回答入口**。
2. **现有能力已具备两条可复用先例**：`--resume` 多段编排（`app_ai.go:155-194` + `service/ai_function.go:1633-1635`）与 ChatService 持续会话 + `chat-question` 协议（`docs/spec/ai-chat-service.md:28-61`）。
3. **推荐路线**：以「方案 2（`--resume` 补答续段）」为主干，「方案 3（运行前参数化确认）」零代码先行落地，「方案 4（检测与引导）」作过渡与失败退路；**不建议本轮落地「方案 1（移植 ChatService 持续会话）」**，因其推翻 `docs/spec/ai-chat-service.md:12` 的两服务职责边界与 `:38` 的分域解析器约定，且六项影响面均需新建平行机制。
4. `/release` 的确认点是 skill 文本层的「展示并请求确认」（`.claude/skills/release/SKILL.md:50-56`）与脚本层的 push 前 `read -p`（`scripts/release.sh:224-243`）；`--yes` 是**确认已完成**后跳过脚本确认的参数（`.claude/skills/release/SKILL.md:58-68`），不是「自动批准」开关。

## 目录

1. 现状梳理
2. 问题定位
3. 可行方案（4 种）
4. 推荐方案与理由
5. 跨层同步清单（通用）
6. 关键文件索引
7. 外部参考与取证口径
8. Caveats / Not Found
9. 总结

---

## 1. 现状梳理

### 1.1 「AI 功能」面板执行链路（一次性 stdin）

| 文件:行号 | 事实 |
|---|---|
| `service/ai_function.go:53-57` | 执行模型注释明确：「每段一次 `claude -p` 调用」，**多段编排由前端驱动**，段完成后拿 `session_id`，下一段 `RunStage` 传 `resumeSessionID` 续会话。 |
| `service/ai_function.go:23-29` | 默认超时 10 分钟；全局进程并发上限 `aiTaskMaxConcurrent = 3`（信号量按「进程」占槽）。 |
| `service/ai_function.go:1140-1182` | `RunStage(functionID, prompt, resumeSessionID string)`：先注册排队态并 `emit ai-task:queued`，`select` 等 `concurrencySem` 槽位（三路唤醒：槽位 / `queueCancel` / `s.ctx.Done`）。 |
| `service/ai_function.go:1198-1204` | 获取槽位后才 `context.WithTimeout`（排队不侵蚀预算）；`args := buildClaudeArgs(fn, resumeSessionID)`。 |
| `service/ai_function.go:1222-1246` | `cmd.Dir = fn.Cwd`；`StdoutPipe` / `StdinPipe`；`cmd.Stderr = cmd.Stdout`。 |
| `service/ai_function.go:1278-1283` | **关键**：`io.WriteString(stdin, prompt)` 后 `_ = stdin.Close()`，注释明确「`claude -p` 裸参数时从 stdin 读完整 prompt」；放 goroutine 防早退死锁。无后续写入通道。 |
| `service/ai_function.go:1626-1686` | `buildClaudeArgs`：`-p` → 可选 `--resume <sid>` → `--output-format stream-json --verbose` → 可选 `--json-schema` → `--permission-mode <mode>` → 可选 `--add-dir` / `--mcp-config` / `--settings`。**不含** `--input-format`、`--permission-prompt-tool`、`--disallowedTools`、`--model`。 |
| `service/ai_function.go:1645-1649` | 权限模式空值归一为 `bypassPermissions`，注释理由「菜单场景无交互终端，默认放行权限」。 |
| `service/ai_function.go:382`、`:727-732` | 草稿 schema 与 `validateFunctions` 均限定 `permissionMode` 四档：`bypassPermissions` / `acceptEdits` / `default` / `plan`，未知值回退 `bypassPermissions`。 |
| `service/ai_function.go:1289-1320` | `CancelAiTask`：运行中直接 `killProcessTree(task.cmd)`（整树杀，`killProcessTree` 见 `:2229-2237`）；排队中 `close(queueCancel)` 并发 `done(canceled)`。**无 interrupt 控制协议**。 |
| `service/ai_function.go:1941-2008` | `parseStreamLine` 只解析文本增量、`isResult`、`session_id`、计量、`structured_output`、result 错误文本、thinking 增量；**不解析 `control_request` / `AskUserQuestion`**。 |
| `service/ai_function.go:2115-2213` | `pumpOutput`：逐行解析 → 写输出文件 → `ai-task:output`（含 `thinking:true`）→ `cmd.Wait()` → 组装 `AiTaskRunResult` → `archiveTask` → `ai-task:done`。取消/超时只在 `done` 的 `Error` 字段体现（`:2191-2199`）。 |
| `service/ai_function.go:1422-1458` | `archiveTask`：输出文件 `os.Rename` 零拷贝移入历史目录，元数据含 `SessionID`（`:1444`）；归档**在 done 之前**完成。 |
| `service/ai_function.go:1573-1594` | `RemoveAiTask`：已完成/已取消任务的 runtime 从 `s.tasks` 删除（运行中/排队中拒绝）。前端关闭 Tab 会调它，删后该任务的 `SessionID` 不再可续。 |
| `service/ai_function.go:1815-1868` | `BuildStagePrompt`：`none` / `file` / `text` / `form` 四型；`form` 渲染 `PromptTemplate` 并校验 `Required` 字段；`{{名称:默认值}}` 由 `renderPrompt`（`:1762-1813`）三级回退处理。 |
| `service/ai_function.go:1870-1902` | `BuildFollowUpPrompt`：Input 模板优先 → `FollowUp.PromptTemplate` 渲染（要求无残留 `{{`）→ 参数裸值拼接。 |
| `service/ai_function.go:2271-2277` | **既有先例 1**：`weekly-report` 的 `confirm-finalize` 后续段——主段出草稿与亮点候选，面板确认后 `--resume` 续段落盘终稿。 |
| `service/ai_function.go:2317-2330` | **既有先例 2**：`meeting-list` 的 `cancel-meeting` 后续段——`PromptTemplate` 明写「用户已在应用界面明确确认取消该会议，无需再向用户确认、无需等待回复，跳过一切确认步骤」，是「把确认前置并显式抑制模型提问」的现成写法。 |
| `service/ai_function.go:1064`、`docs/spec/ai-structured-output.md:43-56` | 新增内置 seed skill 必须加入 `mergeMissingSeedSkills` 白名单，否则老用户配置报「AI 功能不存在」。 |
| `app_ai.go:130-153` | `RunAiFunction(functionID, params)`：`BuildStagePrompt` 后 `RunStage(..., "")`。 |
| `app_ai.go:155-194` | `RunAiFollowUp(taskID, followUpID, params)`：要求 `GetAiTaskState(taskID) != nil`、`state.SessionID != ""`、**`followUpID` 必须存在于功能项 `FollowUps` 配置中**，最后 `RunStage(state.FunctionID, prompt, state.SessionID)`。 |
| `model/ai_function.go:7-25` | `AiFunction` 字段：`Command` / `Cwd`（skill 发现依赖，`:13`）/ `PermissionMode` / `TimeoutMinutes` / `Params` / `FollowUps` / `OutputSchema`。 |
| `model/ai_function.go:67-100` | `AiParamSpec`（`Type` 四型、`Fields`、`PromptTemplate`）与 `AiFollowUp`（`ID` / `Label` / `PromptTemplate` / `Input`）。 |
| `model/ai_function.go:127-161` | `AiTaskRunResult` / `AiTaskState` 均含 `SessionID`，供后续段 `--resume`；`StructuredOutput` 为 `json.RawMessage`。 |
| `frontend/src/components/AiFunctionPanel.vue:145-158` | 后续段按钮：`!t.running && t.followUps?.length && !t.error && !meetingTable(t)` 时显示，点击 `doRunFollowUp(t, fu, {})`。 |
| `frontend/src/components/AiFunctionPanel.vue:188-196` | 输出区为 `<pre>{{ t.output || '（等待输出…）' }}</pre>`，**纯文本，不渲染 markdown / 交互卡片**。 |
| `frontend/src/components/AiFunctionPanel.vue:383-424` | `doRunMain` 调 `RunAiFunction` 建任务 Tab；`:546-575` `doRunFollowUp` 调 `RunAiFollowUp` 并**新开 Tab**；`:614-631` `onDone` 写 `sessionId` 后执行 `handleCompletion`；`:711-735` 关闭 Tab 调 `RemoveAiTask`；`:774-798` 四个 `EventsOn` 闭包精准注销（禁 `EventsOff`）。 |
| `frontend/src/components/AiFunctionRunner.vue:62-93` | `form` 字段渲染仅 `number` / `datetime` / 普通 `el-input` 三型；无 select / radio 枚举型。 |
| `data/ai_functions.json:1-311` | 当前 6 个功能项（文档转 HTML、周报、预约会议、会议列表、提交信息、代码审查），**全部 `permissionMode: bypassPermissions`，无 `/release` 功能项**。 |

### 1.2 ChatService 持续会话与交互协议（可复用面）

| 文件:行号 | 事实 |
|---|---|
| `docs/spec/ai-chat-service.md:7-12` | 职责边界表：`AiFunctionService` = 一次性技能触发；`ChatService` = 持续会话进程式多轮对话。**两者并行独立，事件前缀隔离 `ai-task:*` 与 `chat-task:*` / `chat-approval:*`，互不干扰**。 |
| `docs/spec/ai-chat-service.md:28-46` | 每会话一个常驻进程；`-p --input-format stream-json --output-format stream-json --verbose [--resume] [--permission-mode] [--model] --disallowedTools AskUserQuestion --permission-prompt-tool stdio`。`chat` 域独立解析器 `parseChatStreamLine`，**与 `ai_function.go` 的 `parseStreamLine` 分域，AI 功能零改动**（`:38`）。版本门槛 CLI ≥ 2.1.205，建议 ≥ 2.1.268（`:45`）。 |
| `docs/spec/ai-chat-service.md:48-61` | `chat-question` 契约：headless 流式下 `AskUserQuestion` 不渲染 UI 且**被 CLI 自动应答**（模型基于「用户未作答」的错误前提继续输出），故恒定禁用；改用输出约定 ` ```chat-question ` 围栏 JSON 承载选择题，前端渲染卡片，答案作为下一条消息回传。声明 `chatQuestionPreamble` 仅注入 claude 会话首条消息，落盘 user 消息保持原文。 |
| `docs/spec/ai-chat-service.md:63-73` | 前端纪律：`aiChat` store、轮次注册表、审批弹窗 FIFO 队列、`EventsOn` 返回闭包注销、面板切回 `restoreChatTaskState`。 |
| `docs/spec/ai-chat-service.md:75-77` | 新增带事件的服务须同步 `web_serve.go` `applySink` 补 `SetEventSink`，浏览器通道否则静默收不到事件。 |
| `docs/spec/ai-chat-service.md:90-96` | 权限模式 7 档（default / acceptEdits / plan / bypassPermissions / auto / manual / dontAsk），默认 `default`；`--permission-mode` **恒传**（省略会继承用户全局 settings `defaultMode` 绕过审批协议）；`--model` 仅非空时追加；`launcher` 解析单点。 |
| `docs/spec/ai-chat-service.md:98-117` | App 绑定（`RunChat` / `CancelChatTask` / `ListChatActiveTasks` / `RespondChatApproval`）与事件契约（`chat-task:queued/started/output/done`、`chat-approval:request/cancelled`）。 |
| `service/chat_service.go:731-740` | `chatQuestionPreamble` 原文：要求模型需要单选/多选决策时输出 `chat-question` 代码块**并立即结束本轮回复**，代码块之后不再输出内容。 |
| `service/chat_service.go:742-781` | `buildChatArgs`：`--input-format stream-json` 必须配 `-p`（`:746`）；`--permission-mode` 恒传、空串归一 `default`（`:769-775`）；`--disallowedTools AskUserQuestion --permission-prompt-tool stdio`（`:779`）。注释明确**漏配 `--permission-prompt-tool stdio` = 审批静默自动拒绝、无任何报错**（`:760-763`）。 |
| `service/chat_service.go:783-817` | `writeChatStdinLine` / `chatUserStdinLine`（`{"type":"user","message":{...},"parent_tool_use_id":null}`）/ `chatControlResponseLine`（allow 恒回传 `updatedInput`）。 |
| `service/chat_service.go:841-957` | `RunChat`：运行中插话 = Go 侧 FIFO 排队注入；进程槽位 `procSem` 非阻塞获取，满报 `E_CHAT_PROCESS_LIMIT`；spawn 参数取运行时快照，权限/模型/launcher 变更且空闲时优雅重启。 |
| `service/chat_service.go:959-1014` | `CancelChatTask`：排队中摘除；执行中发 `control_request/interrupt`（**不杀进程**）。 |
| `service/chat_service.go:1076-1108` | `RespondChatApproval(requestID, allow)` 写 `control_response` 回 stdin。 |
| `service/chat_service.go:1216-1250` | `spawnSessionProcess`：`context.WithCancel(s.ctx)`（无单轮超时），拉起 `pumpSession` + `watchSession` 双 goroutine。 |
| `service/chat_service.go:1252-1305` | `advanceSession`：首轮注入 preamble；`started` 事件**先于 stdin 写入**投递；stdin 写入成功后才落盘 user 消息。 |
| `service/chat_service.go:1307-1347` | `pumpSession`：分派 `system/init` / `result` / 文本增量 / `chatStreamApproval`；`result` 收尾后立即推进队首。 |
| `service/chat_service.go:1471-1497` | `registerApproval`：解析 `control_request/can_use_tool` → 注册表 → `emitCurrent("chat-approval:request", ...)`。 |
| `service/chat_service.go:1595-1633` | `persistTurnResult`：**assistant 回复在 done 事件之前落盘**；claude session id 回写会话元数据供 `--resume`。 |
| `service/chat_service.go:1635-1662` | `settleApprovals`：轮结束/进程退出时未决审批自动 deny 并广播 `chat-approval:cancelled`。 |
| `service/chat_service.go:1756-1786` | `watchSessionOnce`：轮超时 10 分钟发 interrupt、再超一倍强杀；空闲 10 分钟强杀回收。`chatMaxConcurrent = 4`（`:39-43`），超时常量见 `:25-34`。 |
| `app_chat.go:12-18`、`:64-68`、`:89-95` | `CreateChatSession(directoryID, title, cwd)` / `RunChat` / `RespondChatApproval` 的 App 绑定；会话含 `Cwd`（`model/chat_session.go:50`）与 `ClaudeSessionID`（`:51`）。 |

### 1.3 前端 `chat-question` 卡片与「跳转 AI 对话」既有信箱

| 文件:行号 | 事实 |
|---|---|
| `frontend/src/utils/chatMarkdown.js:65-139` | `parseChatQuestion` 校验 JSON（`questions` 数组、选项结构），`renderChatQuestionCard` 输出 `<div class="chat-question">`、选项按钮、`<button class="chat-question-submit" disabled>`；属性与文本均经 `escapeHtml`（`:100-107`）。 |
| `frontend/src/utils/chatMarkdown.js:141-146`、`:190-202` | fence 渲染分流：`lang === 'chat-question'` 且 JSON 合法 → 卡片；非法/缺失结构降级普通代码块（未闭合流式围栏同样容错）。 |
| `frontend/src/components/AiChatPanel.vue:898-919` | `renderMsgMarkdown`：已答卡片经字符串替换追加 `chat-question-answered` 置灰类（依赖 `class="chat-question"` 固定输出形态）。 |
| `frontend/src/components/AiChatPanel.vue:921-985` | 事件委托（v-html 内无法绑 Vue 事件）：单选 radio / 多选 toggle、每题至少一项启用提交；提交拼「用户通过选项卡片回答：」文本走 `aiChatStore.runChat()` 常规链路（运行中提交合法 = 排队注入），成功后 `markChatQuestionAnswered` 置灰。 |
| `frontend/src/store/aiChat.js:266-300` | `runChat(prompt)` 调 `RunChat(sessionId, prompt, permissionMode, modelName)`；`:509-514` 已答态为内存 map（key `sessionId:taskId`，不落盘）。 |
| `frontend/src/components/AiChatPanel.vue:1096-1111` | **既有信箱先例**：`uiStore.todoPromptRequest = { text, seq }` 一次性信箱，消费即置 `null`，随后 `uiStore.activePanel = 'ai-chat'`、把文本追加进输入框并聚焦。 |
| `frontend/src/store/ui.js:69-82`、`:178`、`:193` | `todoPromptRequest` / `activePanel` 定义与导出；一次性信箱用单调递增 `seq` 防 watch 去重。 |
| `frontend/src/store/sidebarPanels.js:10-26` | 面板 id 真相源：`'ai'`（AI 功能）、`'ai-chat'`（AI 对话）等；新增面板须四处同改（`AGENTS.md:226`）。 |
| `frontend/src/components/AiChatPanel.vue:1518-1521`、`:1557` | `EventsOn` 闭包注销与 `watch(activePanel)` 切回时 `restoreChatTaskState` 兜底。 |

### 1.4 `/release` 的确认点与 `--yes` 参数

| 文件:行号 | 事实 |
|---|---|
| `.claude/skills/release/SKILL.md:15` | 「**push 不可逆**，执行前必须向用户确认版本号。」 |
| `.claude/skills/release/SKILL.md:23-48` | 推荐 bump 级别需先取最近 tag 并扫描 `git log $LAST_TAG..HEAD --oneline`，**运行时才知道推荐值**。 |
| `.claude/skills/release/SKILL.md:50-56` | 第 4 步「计算新版本并请求确认」：展示当前版本 → 新版本、推荐 bump、目标 tag，请求「确认推荐」或「手动指定版本号」。这是**模型向用户提问**的确认点。 |
| `.claude/skills/release/SKILL.md:58-68` | 第 5 步「确认后执行（加 `--yes` 由 skill 已完成确认）」：`./scripts/release.sh --bump <级别> --yes` 或 `--version <指定版本> --yes`。**`--yes` 的语义是「确认已在 skill 层完成」，不是自动批准**。 |
| `.claude/skills/release/SKILL.md:82-86` | 版本号必须由用户确认；工作区不干净先引导提交，**除非用户明确要求不要使用 `--allow-dirty`**；push 失败给出回滚指引。 |
| `scripts/release.sh:21-26`、`:38-39` | `--yes`（`ASSUME_YES`，跳过 push 前确认）、`--allow-dirty`（跳过工作区干净检查）、`--dry-run`。 |
| `scripts/release.sh:149-183` | 校验链：版本格式 → 分支必须 master → **工作区必须干净（无 `--allow-dirty` 则直接 `exit 1`）** → tag 不存在。 |
| `scripts/release.sh:200-243` | 先改 `wails.json` → `git commit` → `git tag`，然后 push 前确认：`ASSUME_YES=1` 直接跳过；tty 下 `read -p`；**非交互且无 `--yes` 时报错退出，并提示已完成 commit/tag 与回滚命令**。 |
| `scripts/release.sh:245-278` | 遍历 remote 推送 commit 与 tags，失败给回滚指引。 |

### 1.5 跨层契约与装配约束（评估影响面用）

| 文件:行号 | 约束 |
|---|---|
| `AGENTS.md:134` | 测试覆盖率分层门禁：service ≥76%、model/server ≥80%、util ≥40%、前端 ≥70% 硬失败。 |
| `AGENTS.md:135` | 新增 service 须 `app_services.go` 加 `AppServices` 字段 + `NewAppServices` 构造行（2 处）。当前 `app_services.go:41`(`aiFuncSvc`)、`:53`(`chatSvc`)、`:193`、`:213` 为装配点。 |
| `AGENTS.md:136`、`docs/spec/logging-and-errors.md:122`、`:177-183` | 新增错误码三处同步：`model/app_error.go` + `frontend/src/utils/error.js` 的 `ErrorCode` / `WARNING_CODES`（`:7-23`、`:98-122`）+ `docs/API参考.md`。 |
| `AGENTS.md:146-147` | `--json-schema` 链路与「AI 功能项支持纯 prompt 模式（`Command` 空 + `Params.PromptTemplate`）」。 |
| `AGENTS.md:154` | service 发前端事件必须走 EventSink，禁直调 `runtime.EventsEmit`（非 Wails ctx 会杀进程）。 |
| `AGENTS.md:159`、`:199` | 新增带事件 service 须同步 `web_serve.go` `applySink`；新增纯桌面数据面方法须同步 `RPCHiddenMethods`（`main.go:260-262`，现清单含 `GenerateAiFunctionDraft` / `CancelAiFunctionDraft` / `GetDiscoveredSkillsIn`）。 |
| `AGENTS.md:251`、`:257` | 不主动 `git commit` / `git push`；绑定方法、`model/` struct、配置 key、错误码变更默认保持向后兼容。 |
| `docs/spec/cross-layer-contracts.md:7-31`、`:45-68` | App 方法签名变更须同步 `frontend/wailsjs/go/main/App.js` + `App.d.ts`；`model/` struct 字段变更须同步 `models.ts`（字段声明 + 构造函数赋值）。 |
| `docs/spec/cross-layer-contracts.md:202-239` | `model/` 具名 string 类型作绑定参数/返回值须手动补 `export type X = string`，否则 `npm run build` 报 MISSING_EXPORT（vitest 不报易漏）。 |
| `web_serve.go:356-378` | `applySink` 现覆盖八服务，含 `aiFuncSvc`（`:373`）与 `chatSvc`（`:375`）；复用现有服务则此文件零改动。 |
| `frontend/wailsjs/go/main/App.js:1013-1014`、`App.d.ts:511`、`models.ts:700-717` | `RunAiFollowUp` / `AiTaskState` 的生成绑定现状（三处同步口径）。 |
| `docs/spec/ai-structured-output.md:9-14` | 实测（claude 2.1.158）：`stream-json --verbose --json-schema` 组合通过，`structured_output` 在 `result` 事件；`--print` + `stream-json` 硬性要求 `--verbose`。 |
| `docs/spec/ai-structured-output.md:141-162` | 草稿生成独立同步链路（权限 `default` + `--disallowedTools` 双保险 + cwd 隔离 + 不注册任务/不发 `ai-task:*`/不进历史），是「AI 功能域内新增一条旁路」的既有范式。 |
| `.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:13-17` | 本机实测（claude 2.1.296）五条结论：流式多轮输入必须配 `-p`；审批必须 `--permission-prompt-tool=stdio`；插话排队与 interrupt；`--resume` 可与流式输入组合；stdin 关闭后处理完在途轮次退出、每轮一个 `result`。 |
| 同上 `:60-71`、`:117`、`:153-161` | 裸 CLI 不下发审批、直接 `system/permission_denied`；`AskUserQuestion` 澄清问题走同一 `can_use_tool` 通道；`--resume` 续上下文实测（暗号复述），会话文件位于 `~/.claude/projects/<编码 cwd>/<session_id>.jsonl`。 |

---

## 2. 问题定位

按本仓代码事实，交互确认失效可拆为五层，且**更准确的表述是「无法确认 / 静默误判 / 流程中断」，而非进程永久挂起**：

1. **输入通道单向**：`RunStage` 写 prompt 后立即 `stdin.Close()`（`service/ai_function.go:1278-1283`）。本仓实测记录显示 stdin 关闭后 CLI 处理完在途轮次即退出、每轮一条 `result`（`claude-cli-streaming-input.md:17`）。模型没有「等待用户下一条消息」的通道；若 skill 文本要求「向用户展示并请求确认」（`.claude/skills/release/SKILL.md:50-56`），模型只能把问题写进本轮输出并结束。
2. **后端按终态处理**：`pumpOutput` 见到 `result` 后 `continue` 读完剩余行、`cmd.Wait()`、归档输出文件、发 `ai-task:done`（`service/ai_function.go:2115-2213`）。`AiTaskRunResult` 无「等待用户输入」状态位（`model/ai_function.go:127-142`）。等待期间不占进程、不占槽位，也不会触发超时；但若模型反复重试，`TimeoutMinutes`（默认 10 分钟，`:23-24`、`:1198-1202`）会判 timeout。
3. **前端无回答控件**：输出区是 `<pre>` 纯文本（`AiFunctionPanel.vue:188-196`），`onDone` 只写状态并执行 `handleCompletion`（`:614-631`）。现有唯一「done 后继续」入口是配置里预定义的 `FollowUps` 按钮（`:145-158`），而 `RunAiFollowUp` 要求 `followUpID` 命中配置且 `state.SessionID` 非空（`app_ai.go:158-193`），**不接受任意用户补答文本**。
4. **提问工具在 headless 下不可靠**：`AskUserQuestion` 在 headless 流式模式不渲染 UI 且被 CLI 自动应答，模型基于「用户未作答」的错误前提继续输出（`docs/spec/ai-chat-service.md:50`、`service/chat_service.go:731-735`）。`buildClaudeArgs` 当前**未禁用该工具**（`service/ai_function.go:1631-1686`），也未注入 `chatQuestionPreamble` 类声明。对于 `/release` 这类不可逆操作，「自动应答」等于未经确认继续推进，风险高于「停下提问」。
5. **权限面无强制确认**：`buildClaudeArgs` 默认 `--permission-mode bypassPermissions`（`:1645-1649`），6 个现有功能项也都是 `bypassPermissions`（`data/ai_functions.json:14/45/72/121/163/228`）。即便模型停在「确认」，也没有审批弹窗机制；`--permission-prompt-tool stdio` 未配时审批会静默自动拒绝（`service/chat_service.go:760-763`）。

补充事实：`data/ai_functions.json` 当前**没有 `/release` 功能项**，因此本研究是「新增此类交互型 skill 时的前瞻设计」；现有 6 项均不依赖运行时用户确认，其中 `weekly-report` / `meeting-list` 已用「主段出候选 → 面板确认 → `--resume` 续段」绕开了该问题（`service/ai_function.go:2271-2277`、`:2317-2330`）。

---

## 3. 可行方案

### 方案 1（持续会话移植）：复用/移植 ChatService 持续会话 + `chat-question` 协议

**思路**：让 AI 功能项也具备「运行中插话 / 权限审批 / 选择题卡片」。两种形态：
- 1a **前端改道**：AI 功能面板点「交互式运行」时，经 `CreateChatSession`（`app_chat.go:12-18`）建会话（cwd 取 `fn.Cwd`），把 `BuildStagePrompt` 产物作为首轮 `RunChat`（`app_chat.go:64-68`）；交互完全由 ChatService 承担，后端零新增 service。
- 1b **后端移植**：把 `buildChatArgs` / stdin 协议 / 审批 / preamble 搬进 `AiFunctionService`，`RunStage` 改常驻进程。

| 维度 | 内容 |
|---|---|
| **改哪些文件（1b 全量）** | `service/ai_function.go`（`buildClaudeArgs`:1626-1686 改为两套参数或加 `--input-format stream-json` / `--permission-prompt-tool stdio` / `--disallowedTools`；`RunStage`:1140-1287 改会话注册 + stdin 常驻；`pumpOutput`:2115-2213 改分域解析并新增审批注册/应答/watchdog；`aiTaskRuntime`:75-98 增 stdin/queue/approval 字段）；`service/chat_service.go`（复用纯函数 `:764-781` / `:785-817` / `:736-740`，但须保持 `docs/spec/ai-chat-service.md:38` 的分域解析器约束）；`app_ai.go`（新增 `RunAiInteractive` / `RespondAiApproval` / `CancelAiTurn`）；`app_services.go`（新增独立 service 才需 2 处，`AGENTS.md:135`）；`web_serve.go:361-378`（新增 service 才需补 `SetEventSink`）；`main.go:260-262`（新增纯桌面方法同步 `RPCHiddenMethods`）；`model/ai_function.go`（新增 `interactive` 开关 / `AiTaskRunResult` 新字段）；`model/app_error.go` + `frontend/src/utils/error.js`（新错误码三处同步）；前端 `AiFunctionPanel.vue`（输出区由 `<pre>` 改 `v-html` 渲染、新增审批弹窗队列与事件监听）、`frontend/src/utils/chatMarkdown.js`（复用 fence）、新建/扩展 store、`frontend/src/test/wails-mock-defaults.js`（E2E mock 单一数据源）、`docs/spec/ai-chat-service.md` + `ai-structured-output.md`、`docs/API参考.md`；测试补齐 service ≥76% / 前端 ≥70%。 |
| **是否需要改 `model/` 与 wailsjs** | **需要**。新增 `AiFunction` 字段或 `AiTaskRunResult` 字段 → 同步 `models.ts`（`docs/spec/cross-layer-contracts.md:45-68`）；新增 App 方法 → 同步 `App.js` + `App.d.ts`（`:7-31`）；1a 形态若只用现有方法则**零 model / wailsjs 改动**。 |
| **影响面：事件出口** | 必须新建与 `ai-task:*`、`chat-task:*` 隔离的第三套前缀（`docs/spec/ai-chat-service.md:12`）；所有 `emit` 走 EventSink（`AGENTS.md:154`）；新增 service 须补 `applySink`（`AGENTS.md:159`）。复用现有 `aiFuncSvc` 则 `web_serve.go:373` 已覆盖。 |
| **影响面：并发** | AI 功能 `concurrencySem = 3` 按进程占槽（`:26-29`、`:1167-1168`）；ChatService `procSem = 4` 按会话占槽（`chat_service.go:39-43`、`:243`）。常驻进程长期占槽，必须引入空闲回收（`chat_service.go:1781-1785`），否则 3 个交互任务即耗尽 AI 功能全部并发。 |
| **影响面：取消** | AI 功能现为 `killProcessTree`（`:1294-1319`、`:2229-2237`），ChatService 为 `control_request/interrupt` 不杀进程（`chat_service.go:959-1014`）。两套语义需择一；沿用整树杀会丢常驻会话上下文。 |
| **影响面：超时** | AI 功能 `context.WithTimeout` 单段（`:1198-1202`、`:2195-2199`）；ChatService 为 watchdog 轮超时 10 分钟 + 空闲 10 分钟 + 再超一倍强杀（`chat_service.go:25-34`、`:1756-1786`）。 |
| **影响面：历史归档** | AI 功能每段归档输出文件与元数据（`:1422-1458`、`:2210`，`AiTaskHistory.SessionID` 入档）；ChatService 消息落 `data/ai_chat/messages/<sessionId>.json`（`docs/spec/ai-chat-service.md:14-23`、`:44`）。交互轮次若不进 AI 功能归档，`GetFunctionUsageCounts` / 历史统计口径漂移。 |
| **影响面：模型约束** | AI 功能**无 `--model`**，但有 `--json-schema` / `--add-dir` / `--mcp-config` / `--settings`（`:1641-1683`）；ChatService 有 `--model` 但无这些（`:776-779`）。权限档位 AI 功能 4 档（`:382`、`:727-732`）vs ChatService 7 档（`docs/spec/ai-chat-service.md:92`）。`--input-format stream-json` + `--permission-prompt-tool stdio` + `--json-schema` 三者组合**本仓无实测**（已实测的分别是 `-p` 单次 + `--json-schema`，与流式输入 + `--resume`）。CLI 版本门槛 ≥2.1.205（`docs/spec/ai-chat-service.md:45`）。 |
| **风险与局限** | 推翻 `docs/spec/ai-chat-service.md:12`（两服务并行独立、前缀隔离）与 `:38`（分域解析器、AI 功能零改动）的既有设计决策；`--permission-mode` 恒传与 `--permission-prompt-tool stdio` 漏配即静默拒绝（`AGENTS.md:159`、`chat_service.go:760-763`）；参数组合需真机验证；工程量最大、回归面覆盖全部 6 个现有功能项。 |
| **是否向后兼容** | **条件兼容**：按功能项新增 `interactive` 开关（默认 false 走旧一次性路径）则兼容；直接替换 `RunStage` 则**不兼容**（现有 seed 全为 `bypassPermissions` + 一次性 stdin + 结构化输出）。与 `AGENTS.md:257` 的向后兼容硬约束冲突风险最高。 |

### 方案 2（`--resume` 补答续段）：任务 done 后回答、新起一段继续

**思路**：主段 `done` 后进程已退出、输出已归档，但 `aiTaskRuntime` 仍在 `s.tasks` 中且 `SessionID` 可用（`service/ai_function.go:1322-1349`、`:1422-1458`）。前端在任务 Tab 上渲染问答卡片/输入框，用户提交答案 → 新起一段 `RunStage(functionID, 答案Prompt, state.SessionID)` → `--resume` 续同一会话继续 skill。这是 `weekly-report` / `meeting-list` 后续段机制的**通用化**（不再要求预置 `FollowUps` 配置）。

| 维度 | 内容 |
|---|---|
| **改哪些文件** | `app_ai.go:155-194`（新增 `RunAiAnswer(taskID, answer string)`：复用 `GetAiTaskState` 取 `FunctionID` / `SessionID`，或放宽 `RunAiFollowUp` 允许内置保留 followUp ID / 任意补答）；`service/ai_function.go:1631-1686`（按功能项开关追加 `--disallowedTools AskUserQuestion`，仓内已有 `--disallowedTools` 先例见 `:842-853` 的草稿生成链路）；可选新增 `aiQuestionPreamble`（仿 `chat_service.go:731-740`，声明「需确认时输出 `chat-question` 围栏并结束本轮」）并在 `BuildStagePrompt`（`:1815-1868`）拼入；可选在 `parseStreamLine`（`:1941-2008`）或前端做「待确认」判定；`frontend/src/components/AiFunctionPanel.vue`（`onDone`:614-631 检测提问、输出区 `:188-196` 增加问答条或改渲染、新增提交调 `RunAiAnswer`）；可复用 `frontend/src/utils/chatMarkdown.js:65-139` 的卡片与 `AiChatPanel.vue:921-985` 的点击委托；`docs/spec/ai-structured-output.md` 增补交互续段节；`AGENTS.md` 关键规则新增一行（按 `:4` 两级分流，行内 ≤250 字符，明细下沉 `docs/spec/`）；单测（`service/ai_function_test.go` 已有 `BuildFollowUpPrompt` 用例 `:730-806`）+ 前端单测 / E2E mock。 |
| **是否需要改 `model/` 与 wailsjs** | **最小面**：新增 App 方法只需同步 `frontend/wailsjs/go/main/App.js` + `App.d.ts` 两处（`docs/spec/cross-layer-contracts.md:7-31`）；若用 `string` 参数且不加 struct 字段，`models.ts` **零改动**。若要在 `done` payload 带结构化问题（新增 `AiTaskRunResult` 字段）才需 `models.ts` 三处 + `wails-mock-defaults.js`。 |
| **风险与局限** | ① **Tab 生命周期**：用户关闭 Tab → `closeTask` → `RemoveAiTask`（`AiFunctionPanel.vue:711-735`、`service/ai_function.go:1577-1594`）删除 runtime，`SessionID` 不可再续；历史元数据仍存 `SessionID`（`:1444`），但需另开恢复入口。② **`--resume` 依赖 CLI 侧会话文件**（`claude-cli-streaming-input.md:159`），跨机器 / 清理 `~/.claude` 后续段失效。③ **`--resume` + `--json-schema` 组合本仓未实测**，需标注待验证（`docs/spec/ai-structured-output.md:11` 实测的是单次 `-p` + `--json-schema`）。④ 每段仍是新进程、占一个 `concurrencySem` 槽位；等待发生在前端，不占进程也不计超时。⑤ `AskUserQuestion` 若不禁用仍可能被 CLI 自动应答（`docs/spec/ai-chat-service.md:50`）。⑥ 权限面仍为 `bypassPermissions`，「确认」是应用层约定而非强制审批；若要强制力须改 `default` + `--permission-prompt-tool stdio`，即回到方案 1 的参数组合。⑦ 输出区现为纯 `<pre>`，改 `v-html` 须沿用 `escapeHtml`（`chatMarkdown.js:100-107`）与未闭合围栏容错（`:141-146`）。 |
| **是否向后兼容** | **兼容**。新增方法 + 可选配置开关均为增量；仅当给 `buildClaudeArgs` 全局加 `--disallowedTools` 才会影响全部功能项（建议按功能项开关并回归实测）。符合 `AGENTS.md:257`。 |

### 方案 3（运行前参数化确认）：版本号 / 工作区处理作为 params 前置注入 prompt

**思路**：把「已知参数的确认」放到运行前表单，`BuildStagePrompt` 的 `form` 模板与 `{{key}}` / `{{名称:默认值}}`（`service/ai_function.go:1762-1813`、`:1815-1868`，`docs/spec/ai-structured-output.md:130-139`）已完整支持。`/release` 功能项配置 `Params.Type=form`，字段含目标版本号 / bump 级别 / 工作区处理策略，`PromptTemplate` 明示「用户已在面板确认，无需再向用户确认、无需等待回复，直接执行 `./scripts/release.sh --version {{version}} --yes`」——直接复用 `meeting-list` 的 `cancel-meeting` 文案范式（`service/ai_function.go:2320-2329`）。

| 维度 | 内容 |
|---|---|
| **改哪些文件** | **后端零改动**；仅配置数据 `data/ai_functions.json` 新增功能项（`cwd` 指向本仓根以保证 `.claude/skills/release` 被发现，`model/ai_function.go:13`）。若新增内置 seed skill，必须加入 `mergeMissingSeedSkills` 白名单（`service/ai_function.go:1064`、`docs/spec/ai-structured-output.md:43-56`）。前端零改动（`AiFunctionRunner.vue:62-93` 已渲染 form）；若需「bump 级别」下拉枚举，须扩展 `AiFormField.Type`（`model/ai_function.go:83-90`）→ `validateFunctions`（`:1097`）→ `AiFunctionRunner.vue:62-93` → `models.ts`。 |
| **是否需要改 `model/` 与 wailsjs** | **默认不需要**（配置数据 + 现有 text 字段即可）。仅扩展字段类型/新增 `AiFormField` 字段时才需 `models.ts`；当前枚举用 `text` + `Required` + `Placeholder` 可表达。 |
| **风险与局限** | ① **盲签**：推荐版本号需 skill 扫描 `git log $LAST_TAG..HEAD` 后才知道（`.claude/skills/release/SKILL.md:23-48`），前置表单失去运行时信息；`:15`「执行前必须向用户确认版本号」形式上满足但语义弱化。② `--yes` 跳过脚本 push 前 `read -p`（`scripts/release.sh:224-226`），把不可逆 push 的最后一确认也前置了。③ 工作区不干净时脚本默认 `exit 1`（`:169-176`），模型可能自行追加 `--allow-dirty`，违反 `SKILL.md:85`「除非用户明确要求，不要使用 `--allow-dirty`」。④ 无法覆盖运行中才出现的决策（分支非 master `:162-167`、tag 已存在 `:178-182`、push 失败回滚 `SKILL.md:86`）。⑤ prompt 明示「跳过确认」不具强制力，模型仍可能停下提问（仓内先例本身即为缓解手段而非保证）。 |
| **是否向后兼容** | **完全兼容**（仅配置数据变化，配置 key 不变，`AGENTS.md:257`）。 |

### 方案 4（检测与引导）：识别需交互的功能并引导到 AI 对话面板

**思路**：识别交互型功能项，运行时不尝试在 AI 功能面板完成确认，而是切到已具备完整交互能力的 AI 对话面板。识别口径：功能项配置标记（新增 `AiFunction.Interactive bool`）或前端按 `id` / `tags` 白名单（零后端）；引导复用**现成的一次性信箱**：`uiStore.todoPromptRequest = { text, seq }` + `uiStore.activePanel = 'ai-chat'`（`frontend/src/components/AiChatPanel.vue:1096-1111`、`frontend/src/store/ui.js:69-82`），把 `/release` 命令与 cwd 提示预填进 AI 对话输入框。

| 维度 | 内容 |
|---|---|
| **改哪些文件** | `frontend/src/components/AiFunctionPanel.vue`（功能卡片 / 任务 Tab 增加「转到 AI 对话运行」按钮，写 `uiStore.todoPromptRequest`；可选在 `AiFunctionRunner.vue` 按标记禁用直接运行）；可选 `frontend/src/store/ui.js`（新增专用信箱字段，或复用 `todoPromptRequest`）；可选 `frontend/src/components/AiChatPanel.vue`（消费新信箱并预填命令 + 提示选择正确 cwd）；若用配置标记则 `model/ai_function.go` + `frontend/wailsjs/go/models.ts`；`docs/spec/ai-chat-service.md` 补一条引导说明。后端可**零改动**。 |
| **是否需要改 `model/` 与 wailsjs** | 按前端白名单识别 → **零改动**；按配置标记识别 → `model/ai_function.go` 加字段 + `models.ts` 一处（+ `wails-mock-defaults.js` 的 mock 对齐）。 |
| **风险与局限** | ① AI 功能面板本身**仍不能运行**交互型 skill，只是绕开问题。② 用户需在 AI 对话侧自行新建/选择会话并设对 `cwd`（`model/chat_session.go:50`），skill 发现依赖 cwd（`model/ai_function.go:13`）；预填 prompt ≠ 预填会话/目录。③ 两套权限语义不同：AI 功能默认 `bypassPermissions`（`service/ai_function.go:1647`），ChatService 默认 `default` + 审批弹窗（`docs/spec/ai-chat-service.md:92-95`），同一 skill 在两个面板行为不一致。④ 白名单/标记需随新 skill 手工维护（与 `mergeMissingSeedSkills` 白名单同类维护成本）。 |
| **是否向后兼容** | **完全兼容**（纯前端增量 / 可选配置字段）。 |

### 方案对比总览

| 方案 | 工程量 | 后端改动 | `model/` + wailsjs | 能否覆盖运行时动态确认 | 向后兼容 |
|---|---|---|---|---|---|
| 方案 1 持续会话移植（1b） | 高 | 大（`AiFunctionService` 重构） | 需要（三处） | 能 | 条件兼容（需开关分流） |
| 方案 1 持续会话改道（1a） | 低 | 零（复用 ChatService） | 零 | 能（在 AI 对话侧） | 兼容 |
| 方案 2 `--resume` 补答续段 | 中 | 小（新增 App 方法 + 可选 flag/preamble） | 最小（App.js/App.d.ts） | 能（回合式） | 兼容 |
| 方案 3 运行前参数化确认 | 极低 | 零 | 零 | 不能 | 完全兼容 |
| 方案 4 检测与引导 | 极低 | 零（可选） | 零（或 models.ts 一处） | 不能（转交 AI 对话） | 完全兼容 |

---

## 4. 推荐方案与理由

**推荐：以「方案 2（`--resume` 补答续段）」为主干，「方案 3（运行前参数化确认）」先行零代码落地，「方案 4（检测与引导）」作过渡与失败退路；本轮不做「方案 1（持续会话移植 1b）」。** 「方案 1 的前端改道（1a）」与方案 4 形态接近，可作为方案 4 的实现手段一并考虑。

### 4.1 分期路径

| 阶段 | 动作 | 交付物 |
|---|---|---|
| **P0（零代码，立即可做）** | 按方案 3 在 `data/ai_functions.json` 新增 `/release` 功能项：`form` 参数收集目标版本 / bump 级别 / 工作区处理，`PromptTemplate` 复用 `meeting-list` 的「跳过一切确认」文案范式并带 `--yes`；按方案 4 在功能卡片加「转到 AI 对话运行」引导（复用 `uiStore.todoPromptRequest`）。 | 配置文件 + 前端引导按钮（`AiFunctionPanel.vue`）。**不动 `model/` / wailsjs / service**。 |
| **P1（小增量，主干能力）** | 按方案 2 新增 `RunAiAnswer(taskID, answer)`：复用 `GetAiTaskState` 的 `SessionID` + `RunStage` 的 `--resume`；按功能项开关追加 `--disallowedTools AskUserQuestion` 与轻量 `aiQuestionPreamble`；`AiFunctionPanel.vue` 在 `done` 后渲染 `chat-question` 卡片 / 自由文本输入框，提交即续段（新 Tab）。 | `app_ai.go`、`service/ai_function.go`、`AiFunctionPanel.vue`、wailsjs 两处、`wails-mock-defaults.js`、`docs/spec/ai-structured-output.md` 新节、`AGENTS.md` 关键规则一行、单测与 E2E。 |
| **明确不做** | 方案 1（1b）后端移植：`AiFunctionService` 改常驻进程。若未来产品要求 AI 功能面板具备「运行中插话 + 工具审批弹窗」，应另立重构任务，而不是局部移植。 | — |

### 4.2 理由

1. **尊重既有职责边界**：`docs/spec/ai-chat-service.md:12` 明确「两者并行独立，事件前缀隔离」、`:38` 明确「chat 域独立解析器与 `ai_function.go` 分域，AI 功能零改动」。方案 1（1b）会把两套解析器、两套事件、两套生命周期缝进一个服务，属于推翻已固化的设计决策。
2. **复用已上线先例，回归面最小**：`--resume` 多段编排（`service/ai_function.go:53-55`、`:1133`、`:1633-1635`；`app_ai.go:155-194`）与 `weekly-report` / `meeting-list` 两个后续段（`service/ai_function.go:2271-2277`、`:2317-2330`）已验证「主段停下 → 面板确认 → 续段执行」可行。方案 2 只是把「预定义 FollowUp」泛化为「任意补答」，符合 `AGENTS.md:257` 向后兼容与 `AGENTS.md:134` 可控的覆盖率增量。
3. **C 承接已知参数、B 承接未知参数**：`/release` 的版本号、bump 级别、是否 `--allow-dirty` 是运行前可枚举的，方案 3 零后端成本即可覆盖；工作区脏、tag 已存在等运行时决策由方案 2 的补答回合承接。两者互补而非二选一。
4. **D 是现成机制且是必要退路**：`uiStore.todoPromptRequest` + `activePanel='ai-chat'` 已在 `AiChatPanel.vue:1096-1111` 上线；当 `--resume` 失效（会话文件被清理）或用户已关闭 Tab（runtime 被 `RemoveAiTask` 删除）时，引导到 AI 对话是确定可用的人工兜底。
5. **方案 1 的六项影响面均需新建平行机制**（事件出口、并发、取消、超时、历史归档、模型约束，详见本文 §3 方案 1 表），且 `--input-format stream-json` + `--permission-prompt-tool stdio` + `--json-schema` 组合本仓无实测；在 `AGENTS.md:257` 的兼容约束与 `AGENTS.md:134` 的覆盖率门禁下，风险与收益不匹配。

### 4.3 落地时必须一并处理的既有约定

- 新增 App 方法 → `wails generate module` 后同步 `App.js` / `App.d.ts`（`docs/spec/cross-layer-contracts.md:7-31`）；且该方法会拉起本地 claude 子进程，参照 `GenerateAiFunctionDraft` 先例加入 `main.go:260-262` 的 `RPCHiddenMethods`（`AGENTS.md:199`、`docs/spec/ai-structured-output.md:145`）。
- 若新增 `model/` struct 字段 → `models.ts` 字段声明 + 构造函数赋值（`docs/spec/cross-layer-contracts.md:45-68`）；具名 string 类型作参数/返回值须补 `export type`（`:202-239`）。
- 新增错误码 → 三处同步（`AGENTS.md:136`、`docs/spec/logging-and-errors.md:122`、`:177-183`）。
- 新增事件前缀 → 走 EventSink 且保持与 `ai-task:*` / `chat-task:*` 隔离（`AGENTS.md:154`、`docs/spec/ai-chat-service.md:12`）；复用现有 `aiFuncSvc` 则 `web_serve.go:373` 已覆盖，无需改 `applySink`。
- 新增内置 seed skill → `mergeMissingSeedSkills` 白名单（`docs/spec/ai-structured-output.md:43-56`）。
- E2E / 单测：mock 单一数据源 `wails-mock-defaults.js` 对齐后端 model 真实形状；事件监听用 `EventsOn` 返回闭包注销（`AiFunctionPanel.vue:774-798`）。
- **发版本身**：`AGENTS.md:251` 不主动 commit / push；`/release` 的 push 不可逆（`SKILL.md:15`），任何「跳过确认」的实现都须保留用户显式确认动作。

---

## 5. 跨层同步清单（任一方案通用）

| 变更类型 | 必改文件 | 依据 |
|---|---|---|
| 新增 / 修改 App 方法签名 | `frontend/wailsjs/go/main/App.js`、`App.d.ts`；前端调用点 | `docs/spec/cross-layer-contracts.md:7-31` |
| 新增 / 修改 `model/` struct 字段 | `frontend/wailsjs/go/models.ts`（声明 + 构造函数）、`frontend/src/test/wails-mock-defaults.js` | `docs/spec/cross-layer-contracts.md:45-68`、`AGENTS.md` E2E fixture 规则 |
| 具名 string 类型作绑定参数/返回值 | `models.ts` 手工补 `export type X = string` | `docs/spec/cross-layer-contracts.md:202-239` |
| 新增错误码 | `model/app_error.go`、`frontend/src/utils/error.js`（`ErrorCode` + `WARNING_CODES`）、`docs/API参考.md` | `AGENTS.md:136`、`docs/spec/logging-and-errors.md:122`、`:177-183` |
| 新增纯桌面数据面方法 | `main.go:260-262` `RPCHiddenMethods` | `AGENTS.md:199` |
| 新增带事件 service | `app_services.go`（2 处）、`web_serve.go:361-378` `applySink` | `AGENTS.md:135`、`:159`、`docs/spec/ai-chat-service.md:75-77` |
| 新增内置 seed skill | `service/ai_function.go:1064` 白名单 | `docs/spec/ai-structured-output.md:43-56` |
| 新增事件监听（前端） | `EventsOn` 返回闭包 + `onBeforeUnmount` 注销，禁 `EventsOff` | `AGENTS.md:159`、`AiFunctionPanel.vue:774-798` |
| 新增关键规则 | `AGENTS.md` 关键规则一行（≤250 字符）+ `docs/spec/` 明细 | `AGENTS.md` §4 两级分流规则 |
| 测试 | service ≥76% / 前端 ≥70%；E2E 语义锚（`data-panel-id` / `data-action`） | `AGENTS.md:134`、关键规则 |

---

## 6. 关键文件索引

| 文件路径 | 说明 |
|---|---|
| `service/ai_function.go` | AI 功能主实现：`RunStage` / `buildClaudeArgs` / `pumpOutput` / `BuildStagePrompt` / `BuildFollowUpPrompt` / `parseStreamLine` / seed 配置 |
| `service/chat_service.go` | 持续会话实现：`buildChatArgs` / `chatQuestionPreamble` / `RunChat` / `advanceSession` / `pumpSession` / `registerApproval` / `watchSessionOnce` |
| `app_ai.go` | App 绑定：`RunAiFunction` / `RunAiFollowUp` / `CancelAiTask` / `GetAiTaskState` |
| `app_chat.go` | App 绑定：`CreateChatSession` / `RunChat` / `RespondChatApproval` |
| `model/ai_function.go` | `AiFunction` / `AiParamSpec` / `AiFollowUp` / `AiTaskRunResult` / `AiTaskState` |
| `model/chat_session.go` | `ChatSession`（含 `Cwd` / `ClaudeSessionID`）、权限档位常量 |
| `frontend/src/components/AiFunctionPanel.vue` | AI 功能面板：任务 Tab、输出 `<pre>`、后续段按钮、事件监听、Tab 关闭 |
| `frontend/src/components/AiFunctionRunner.vue` | 运行前参数表单（file / text / form） |
| `frontend/src/components/AiChatPanel.vue` | AI 对话面板：`chat-question` 卡片委托、`todoPromptRequest` 信箱、审批/任务事件 |
| `frontend/src/utils/chatMarkdown.js` | `chat-question` 围栏解析与卡片 HTML |
| `frontend/src/store/aiChat.js` / `ui.js` / `sidebarPanels.js` | 对话轮次注册表 / 一次性信箱与 `activePanel` / 面板 id 真相源 |
| `frontend/wailsjs/go/main/App.js`、`App.d.ts`、`go/models.ts` | Wails 生成绑定三处（gitignore，手改同步口径） |
| `docs/spec/ai-chat-service.md` | ChatService 跨层契约（含 `chat-question` §3.1、事件 §9） |
| `docs/spec/ai-structured-output.md` | 结构化输出、`renderPrompt` 默认值、seed 白名单、草稿生成独立链路 |
| `docs/spec/cross-layer-contracts.md`、`logging-and-errors.md` | 绑定三处同步 / 错误码三处同步 |
| `web_serve.go`、`main.go`、`app_services.go` | `applySink` / `RPCHiddenMethods` / service 装配 |
| `.claude/skills/release/SKILL.md`、`scripts/release.sh` | `/release` 确认点、`--yes` / `--allow-dirty`、校验链与 push 确认 |
| `data/ai_functions.json` | 当前 6 项 AI 功能配置（无 `/release`） |
| `.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md` | 本仓 claude CLI 流式输入 / 审批 / `--resume` 实测记录 |

---

## 7. 外部参考与取证口径

**本次未执行外部网络检索**。下述链接为仓内实测文档 `.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:50-54` 转引的官方文档地址，本文仅登记出处，**未重新访问、不作为新增 CLI 行为依据**：

- [Claude Code headless / CLI 编程使用](https://code.claude.com/docs/en/headless) — 转引自上述仓内 research，用于说明 `--print` 与流式输出约束。
- [Claude Code CLI 参考](https://code.claude.com/docs/en/cli-reference) — 转引自同上，用于说明 `--input-format` / `--permission-prompt-tool` 等 flag。
- [Agent SDK 流式输入模式](https://code.claude.com/docs/en/agent-sdk/streaming-vs-single-mode) — 转引自同上，用于说明 stdin user 消息载荷形态。

**取证口径**：本文所有 CLI 行为结论均取自 ① 本仓源码中的参数组装与注释、② `docs/spec/` 已固化契约、③ 本仓留存的实测记录（claude 2.1.158 结构化输出实测见 `docs/spec/ai-structured-output.md:9-14`；claude 2.1.296 流式输入实测见 `claude-cli-streaming-input.md:1-17`）。对未实测的参数组合（如 `--resume` + `--json-schema`、`--input-format stream-json` + `--permission-prompt-tool stdio` + `--json-schema`）一律标注「待验证」，不作推断。

---

## 8. 局限与未找到项

1. **任务文本乱码**：下发文本为 GBK 误解码结果，本文按语义还原；「阻塞」按仓内实测更准确表述为「无法确认 / 静默误判 / 流程中断」（stdin 关闭后 CLI 会收尾退出，非永久挂起）。
2. **`/release` 尚未配置为 AI 功能项**：`data/ai_functions.json:1-311` 只有 6 项，无 release 条目；本研究为新增该类 skill 的前瞻设计。
3. **未找到** `service/ai_function.go` 主任务链路对 `--input-format stream-json` / `--permission-prompt-tool stdio` / `--disallowedTools AskUserQuestion` / `--model` 的使用：`buildClaudeArgs`（`:1626-1686`）不含这些 flag；`--disallowedTools` 仅出现在草稿生成旁路 `draftClaudeArgs`（`:842-853`）与 ChatService（`:779`）。
4. **未找到** `--resume` 与 `--json-schema` 组合的本仓实测或单测；亦未找到 `--input-format stream-json` + `--json-schema` 组合的实测。
5. **`RunAiFollowUp` 不能直接用于任意补答**：它要求 `followUpID` 命中 `FollowUps` 配置且 `state.SessionID` 非空（`app_ai.go:158-193`）；方案 2 必须新增通用入口或显式放宽。
6. **AI 功能输出区不渲染 markdown**：`AiFunctionPanel.vue:188-196` 为 `<pre>` 纯文本，方案 2 若要复用 `chat-question` 卡片须改渲染并保留 `escapeHtml` 与未闭合围栏容错（`chatMarkdown.js:100-107`、`:141-146`）。
7. **权限面差异未消除**：AI 功能 4 档且默认 `bypassPermissions`（`service/ai_function.go:382`、`:1647`），ChatService 7 档且默认 `default`（`docs/spec/ai-chat-service.md:92`）；方案 2/3 的「确认」是应用层约定，不等价于 `--permission-prompt-tool stdio` 的强制审批。
8. **未验证** `bypassPermissions` 下 `/release` 模型面对「请确认版本号」时的实际输出行为（不臆测模型行为）；P1 落地前须按 `docs/spec/ai-chat-service.md:61` 的要求实测首轮提问守约情况。
9. 本文件仅为研究记录，**未修改 `research/` 以外的任何文件**，未执行任何 git 操作。

---

## 9. 总结

「AI 功能」面板的交互缺口是**一次性 stdin + 纯文本输出 + 无补答入口**三者叠加的结构性结果，而非单一 bug。仓内已存在两套可直接复用的能力：`--resume` 多段编排（含两个已上线后续段先例）与 ChatService 持续会话交互协议。

**推荐以「`--resume` 补答续段」为主干，配合「运行前参数化确认」零代码先行与「检测并引导到 AI 对话」兜底**；该组合改动集中在 `app_ai.go`、`service/ai_function.go`、`AiFunctionPanel.vue` 与 wailsjs 两处绑定，保持 `ai-task:*` / `chat-task:*` 事件隔离与 `model/` 结构零变更，符合 `AGENTS.md:257` 向后兼容与 `docs/spec/ai-chat-service.md:12` 职责边界。**不建议把 ChatService 持续会话移植进 `AiFunctionService`**：其六项影响面均需新建平行机制，且关键 flag 组合在本仓尚无实测支撑。

---

## 10. 本轮决策反转（2026-11-27 审核收敛）

本文是研究阶段记录，以下建议与最终实现决策**相反**，后续 agent 不得以本文作为实现依据：

| 本文位置 | 研究建议 | 最终决策与依据 |
|---|---|---|
| §4.1 P0 | 在 `data/ai_functions.json` 新增 `/release` 功能项 | **不新增**；打包版配置已存在该项，见 `prd.md`「范围外」 |
| §4.3 P1 | 追加 `--disallowedTools AskUserQuestion`、`aiQuestionPreamble`、渲染 `chat-question` 卡片 | **不实现**；见 `prd.md`「范围外」明确排除结构化选择题卡片与审批弹窗 |
| §5 / §7 | `RunAiAnswer` 参照 `GenerateAiFunctionDraft` 加入 `main.go` 的 `RPCHiddenMethods` | **不加入**；与 `RunAiFunction` / `RunAiFollowUp` 同属同步续段链路，`AGENTS.md` 关键规则明确禁入，例外判据见 `docs/spec/ai-structured-output.md` §1.3 |

另：`--resume` + `--json-schema` 组合已从「待验证」变为**明确规避**——`buildClaudeArgs` 对续段不再追加 `--json-schema`，契约见 `docs/spec/ai-structured-output.md` §1.5。
