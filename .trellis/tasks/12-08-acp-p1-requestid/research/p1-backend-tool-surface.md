# 研究：ACP P1 后端工具面取证（delegate_task / requestId / 子会话运行实例 / 成本口径 / 跨层同步）

- **查询**：为 ACP P1「对话内委派与幂等 requestId」设计提供仓库事实取证，回答 6 个指定问题，每条带 `file:line` 证据；给出推荐方案 / 备选方案 / 取舍（各 ≤10 行）。
- **范围**：internal（仓库代码 + 已归档研究与 PRD），外部仅引用仓内已核验的 claude CLI 实证资料。
- **日期**：2026-12-08
- **边界**：仅研究与记录，未改任何业务代码、未运行 `task.py start`、未执行 git commit/push。

## 摘要

- **工具面**：现有 `buildChatArgs` 只组装长驻 stream-json 参数（`service/chat_service.go:945-962`），无自定义工具暴露；仓内已有 `--mcp-config` 内联 stdio server 的成熟先例（`service/ai_function.go:1683`）可作为委派工具面的复用路径，但 `--tools`/`--allowedTools` 在本仓无任何取证，不得假设可用。
- **审批协议**：`control_request/can_use_tool` 与 `control_response` 已全链路闭环（`service/chat_service.go:986-1008`、`1407-1412`、`1283-1311`）；当前 `parseChatStreamLine` 只识别 `can_use_tool` 与 `interrupt` 回执，其它 subtype 被当 `chatStreamOther` 丢弃（`:1407-1414`），这是子会话 question 回填的最小改造点。
- **requestId**：`RunChat` 由 App 层薄委托到 service（`app_chat.go:64-69`），taskID 由 `newChatTaskID()` 生成（`chat_service.go:49-56`）；无调用方稳定 ID。P0 `eventSeq` 按 taskID 计数并在 done 后删除基准（`:386-412`），进程重启后从 0 开始，无法区分服务重启与旧帧补发，需调用方稳定键配合。
- **运行模型**：每会话一个常驻 claude 进程（`chat_service.go:162-180`、`197-211`），槽位上限 4（`:43`），父子投影纯内存（`:225`）。父取消只作用于 `s.turns[taskID]`（`:1158-1207`），没有按 sessionId 级联的入口。
- **成本口径**：chat 域不解析流内 `usage`/`total_cost_usd`（`:1364-1365`），ContextTokens 从 transcript 末条 usage 读取（`:1566-1631`）；M4 成本来自 `AiTaskHistoryService.Stats`（`docs/spec/dashboard-metrics.md:27`，`service/ai_task_history.go:257`）。子成本不得累加到父。
- **跨层同步**：P1 若改 App 方法签名或导出 struct，触发 wailsjs 三处；新增错误码触发三处；仅在**新增带事件 service** 时触发 `applySink`，在既有 ChatService 内扩展则不触发（P0 先例，`web_serve.go:361-378`）；不改 `server/ws.go` 的 Emit/seq（`docs/spec/ai-chat-service.md:171`）。

## 一、六问逐条取证

### 问题 1：claude 进程参数如何组装？现有能力是否允许向模型暴露自定义工具并让工具调用经 stdio control_request 回到 Go？

**参数组装链路（事实）**

| 环节 | 证据 | 说明 |
|---|---|---|
| 纯函数 `buildChatArgs(resumeSessionID, permissionMode, modelName)` | `service/chat_service.go:923-962` | 固定参数：`-p --input-format stream-json --output-format stream-json --verbose`，可选 `--resume`、`--permission-mode`（恒传，空串归一 default）、`--model`，恒带 `--disallowedTools AskUserQuestion --permission-prompt-tool stdio`。**无 `--tools` / `--allowedTools` / `--mcp-config` 参数**。 |
| 进程工厂 `chatProcessFactory(ctx, name, args, dir)` | `service/chat_service.go:91-93` | 测试注入 fake 的扩展点；生产 `newExecChatProcess` 用 `exec.CommandContext`（`:104-113`）。 |
| 调用点 `spawnSessionProcess` | `service/chat_service.go:1426-1428` | `processFactory(ctx, launchName, append(launchPrefixArgs, buildChatArgs(...)...), cwd)`；`launchPrefixArgs` 来自 `chatCommandResolver`（绕开 cmd.exe shim，`:1103-1106`）。 |
| `RunChat` 入口 | `service/chat_service.go:1035-1147` | 先做权限模式归一、会话获取、参数变更空闲重启（`:1054-1061`）、槽位获取（`:1065-1071`）、建轮入队（`:1083-1090`）、spawn（`:1106`）、`advanceSession` 写 stdin（`:1142`）。 |
| AI 功能域的对照参数 | `service/ai_function.go:1638`、`1683` | `draftClaudeArgs` 注释列出 `[--add-dir] [--mcp-config] [--settings]`，实际序列化 `args = append(args, "--mcp-config", string(raw))`。这是**与 chat 域分域独立**的另一套组装。 |

**向模型暴露自定义工具的可行 / 不可行路径**

| 路径 | 判定 | 证据与理由 |
|---|---|---|
| `--mcp-config` 内联 stdio server（由 Go 起一个本地 MCP server 进程，工具调用回到该 server） | **可行，仓内有成熟先例** | `.trellis/tasks/archive/2026-09/09-08-ai-batch2-config-form-mcp-stdio/research/mcp-stdio-config-format.md:94-105` 确认 `--mcp-config` 接受 `{"mcpServers":{...}}` 内联 JSON，stdio 条目必填 `command` + 可选 `args`/`env`（`:109-115`）；`service/ai_function.go:1683` 已在生产使用。此路径**与 `--permission-prompt-tool stdio` 不冲突**（后者是权限审批控制协议，前者是工具挂载）。 |
| `--permission-prompt-tool stdio` 的控制请求通道 | **仅能承载权限审批 / 中断，不是通用工具调用通道** | `service/chat_service.go:1407-1412` 只解析 `subtype=can_use_tool`；`:1012-1019` 本方只发 `subtype=interrupt`。仓内实证资料明确二者互斥：`.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:126`（`--permission-prompt-tool mcp__...` 与 `stdio` 一次只能一个）。**不能把自定义工具调用伪装成 can_use_tool 回 Go**。 |
| `--tools` / `--allowedTools` | **不可行（本仓零取证）** | 全仓 Grep `docs/`、`service/`、`app*.go` 无 `--tools`/`--allowedTools` 的记载或实测；`buildChatArgs` 也未使用（`chat_service.go:945-962`）。无证据支撑其存在性、参数形态与 stream-json 长驻组合行为，禁止假设可用。 |
| 在 chat 域直接复用 AI 功能域的 `buildClaudeArgs` | **不可行（违反 P1 边界）** | `service/ai_function.go:1641` 的 `buildClaudeArgs` 属 `AiFunctionService` 参数面，PRD 明确「不修改 AiFunctionService」（`.trellis/tasks/12-08-acp-p1-requestid/prd.md:35`）；且 AI 功能域无 `--permission-mode`，与 chat 审批链路正交（`.trellis/tasks/archive/2026-11/11-27-ai/research/ai-function-interaction.md:177`）。 |

**结论**：保持 `claude stream-json` 通道不变的前提下，唯一有仓内证据的自定义工具暴露方式是 `--mcp-config` 注入本地 stdio MCP server（新进程/新服务边界）；该方式会引入「第二进程」，与 P1 假设「子会话运行复用 ChatService 进程模型、不引入第二套队列」（`prd.md:81`）需重新评估。`--permission-prompt-tool stdio` 的控制通道**只可承载审批与中断**，不可用作工具调用回传。

### 问题 2：现有 chat-approval:* / control_request / control_response 协议能否承载子会话 question 回填与审批？最小改造点在哪？

**现有闭环（事实）**

- 下发：`parseChatStreamLine` 识别 `control_request` 且 `subtype=can_use_tool` → `chatStreamApproval`（`service/chat_service.go:1407-1412`）→ `registerApproval` 注册 `s.approvals[requestID]` 并发 `chat-approval:request`（`:1684-1709`）。
- 应答：`RespondChatApproval(requestID, allow)` 查表、出锁、写 `chatControlResponseLine`（allow 带 `updatedInput`、deny 带 message）到 stdin（`service/chat_service.go:1283-1311`、`:986-1008`）。
- 失效：轮结束/进程退出 `settleApprovals` 自动 deny 并发 `chat-approval:cancelled`（`:1790-1791`、`docs/spec/ai-chat-service.md:40`）。
- 前端：`EventsOn('chat-approval:request'/'chat-approval:cancelled')` 闭包精准注销（`frontend/src/components/AiChatPanel.vue:1567-1568`），应答走 `RespondChatApproval(req.requestId, allowed)`（`:1544`）。
- 工作态：有未决审批时 `chatWorkStateForTurn` 返回 `requires_action`（`service/chat_service.go:265-282`）。

**能否承载子会话 question / 审批**

| 诉求 | 判定 | 证据 |
|---|---|---|
| 子会话的工具审批**在子会话上下文处理** | 协议可承载，但现有代码会错配 | `chatApproval` 只记 `chatSessionID`（=父会话 id）与 `turnID`（`service/chat_service.go:185-192`、`1691-1699`），`RespondChatApproval` 按 `chatSessionID` 找 `s.sessions[...]` 写 stdin（`:1290-1296`）。若子会话是独立进程，此路由会写到父 stdin；须先扩展 `chatApproval` 的会话归属字段。 |
| 子会话 question **回填父会话作通知** | 现有 `chat-approval:request` 不能直接复用 | `model.ChatApprovalRequest` 只有 `RequestID/ChatSessionID/TaskID/ToolName/Input/Description`（`model/chat_session.go:133-140`），无「来源子会话」与「仅通知、不可代答」语义；P0 调研明确「问题可回填父，审批必须在子会话上下文处理」（`docs/spec/ai-chat-service.md:158` 对应调研报告 `:158`、`:279`）。 |
| 非 `can_use_tool` 的 subtype（如子会话专属 question） | **被丢弃** | `parseChatStreamLine` 对 `control_request` 非 `can_use_tool` 直接返回 `chatStreamOther`（`service/chat_service.go:1407-1411`），pump 的 switch 无该分支（`:1526-1547`）。 |

**最小改造点**（按依赖顺序）
1. `parseChatStreamLine` 增 subtype 分派（`service/chat_service.go:1407-1412`），把子会话 question 事件从 `chatStreamOther` 提升为可识别 kind；`chatControlRequest` 结构（`:1346-1355`）按需要扩字段。
2. `chatApproval` 与 `model.ChatApprovalRequest` 增来源会话维度（`service/chat_service.go:185-192`、`model/chat_session.go:133-140`），`RespondChatApproval` 按来源会话定位 stdin（`:1290-1296`）——这是「审批在子会话上下文」的必要条件。
3. 新增父会话通知事件（如 `chat-task:question`），复用 `emitChatTaskEvent` 统一出口带 `sessionId`/`eventSeq`（`service/chat_service.go:386-412`），与 P0 `workState=requires_action` 语义对齐（`:265-282`）。
4. 前端 `onApprovalRequest`（`frontend/src/components/AiChatPanel.vue:1498-1544`）区分「可代答审批」与「仅提醒」，后者不得调 `RespondChatApproval`。

### 问题 3：调用方稳定 requestId 应落在哪个入口？幂等表的最小字段/键形态、生命周期？eventSeq 回退的区分问题如何处理？

**落点事实**

| 入口 | 签名 | 证据 |
|---|---|---|
| App 层 | `App.RunChat(chatSessionID, prompt, permissionMode, modelName string) (string, error)` 薄委托 | `app_chat.go:64-69` |
| Service 层 | `ChatService.RunChat(chatSessionID, prompt, permissionMode, modelName string) (string, error)`，taskID 内部生成并返回 | `service/chat_service.go:1035-1147` |
| 任务 id 生成 | `newChatTaskID()` = `chattask-<unixnano>-<atomic seq>` | `service/chat_service.go:49-56` |
| 委派工具入参 | **不存在**（P1 新增） | 仓内无 `delegate_task` 实现（调研报告 `acp-mult-agent-orchestration-research.md:221` 标为 P1 差距） |

**判别依据**

- 若 requestId 落在 **App.RunChat**：需改 App 方法签名 → 触发 wailsjs 三处同步（`docs/spec/cross-layer-contracts.md`，`AGENTS.md:161`），且影响所有前端现有调用（`frontend/src/store/aiChat.js:276` 的 `RunChat(sessionId, prompt, settings.permissionMode, settings.modelName)`）。
- 若落在 **ChatService.RunChat**：App 层不变，但前端无法直接传入（除非新增独立 App 委派方法）。
- 若落在 **委派工具入参**（t3code 的 `clientRequestId` 模式，调研报告 `:144`、`:154`）：委派是 P1 新能力，新增 App 方法本就不可避免，签名里直接带 requestId 不额外冲击现有入口。

**eventSeq 回退问题（事实）**

- P0 `eventSeq` 是 per-taskID 内存计数（`s.eventSeqs map[string]int`，`service/chat_service.go:226`），`emitChatTaskEvent` 递增（`:394-398`），done 后删除基准（`:407-411`）。
- 前端判别：`seq <= last` 忽略、`seq > last` 应用、`seq < last` 视为新纪元（`frontend/src/store/aiChat.js:406-419`）。
- 服务重启后内存表清空、taskID 重新生成（nanosecond 新值），前端若保留旧 `lastEventSeq` 且新 taskID 恰好对应旧基准，会把真实增量误判为补发；P0 规范已承认「无法区分服务端重启与旧帧补发」（`prd.md:46`、R2 `:70`）。
- 稳定 requestId 提供**跨进程存续的业务身份**：前端按 requestId 记录消费基准，重启后由后端返回同一 requestId 的当前 eventSeq/工作态，可区分「同一请求的新帧」与「旧进程补发帧」。

**幂等表最小形态（据 t3code 先例与仓内约束推导，非既有代码）**

| 字段 | 用途 |
|---|---|
| `requestId`（调用方稳定，主键） | 重试对号；t3code 同一 clientRequestId 派生稳定 command/thread/message ID（`acp-mult-agent-orchestration-research.md:154`） |
| `chatSessionId` / `childSessionId` | 父会话与实际执行会话归属，配合 P0 投影（`service/chat_service.go:225`） |
| `status` / `resultRef` | durable work 状态与结果引用（queued/running/done） |
| `eventSeq` 基准 / `lastResultFingerprint` | 区分补发与真实增量 |

生命周期：建议与 P0 纯运行时投影一致（不落盘，`prd.md:80`），进程内随会话/轮次收尾清除；若要求跨服务重启幂等则须新增轻量落盘（P0 PRD 已把此列为 P1 待决风险，`.trellis/tasks/archive/2026-12/12-07-acp-aichat-p0-design/prd.md:213`）。

### 问题 4：子会话运行实例如何复用 ChatService 进程模型？父取消仅级联「正在等待的子会话」的最小判据是什么？

**进程模型事实**

- 每会话一个常驻进程：`chatSessionRuntime` 持有 `proc/stdin/ctx/cancel/queue/executing/claudeSessionID`（`service/chat_service.go:162-180`）；`ChatService.sessions` 按 chatSessionID 键控（`:222`）；槽位上限 `chatMaxConcurrent=4`（`:39-43`）。
- 父子投影 `subagents map[child]parent` 纯运行时、一子一父、禁成环、删会话传递清理（`service/chat_service.go:225`、`:307-332`、`:414-435`），但**只表达关系，不持有子会话进程**（`docs/spec/ai-chat-service.md:143` 明确 P0 无真实来源）。
- spawn 为 `--resume` 续上下文（`service/chat_service.go:947-949`、`:1078`），上下文不复制父历史（调研报告 `:152`：t3code 子线程只收任务 prompt + role）。

**子会话复用方式对照**

| 方案 | 与现有代码的兼容性 | 证据 |
|---|---|---|
| 子任务作为父会话的一轮新「委派轮」在**同一常驻进程**内执行 | 无需新进程/新队列，最贴合「复用 ChatService 进程模型」；但子会话无独立 claude session id/上下文，P0 公告的 childSessionId 无法对应独立会话 | `chatSessionRuntime.executing` 单轮串行（`service/chat_service.go:166-177`）、`advanceSession` 队首推进（`:1459-1513`） |
| 每个子会话一个 `chatSessionRuntime`（独立常驻进程、复用 `processFactory`/`spawnSessionProcess`） | 与 P0 父子投影天然吻合（childSessionId 可作 sessions 键），复用槽位与空闲回收；但受 `chatMaxConcurrent=4` 限制，深度嵌套易触顶 | `spawnSessionProcess`（`:1426-1453`）、`sessions` 注册表（`:222`）、槽位获取（`:1065-1071`） |
| 共享线程池 / 第二 COM 式队列 | **无仓内先例**，且违反 P1 假设「不引入第二套队列」（`prd.md:81`） | 无对应符号 |

**父取消级联的最小判据（事实 + 推导）**

- 现有 `CancelChatTask(taskID)` 只按 taskID 在 `s.turns` 定位，排队中摘除、执行中发 `interrupt`（`service/chat_service.go:1158-1207`），**没有按 sessionId 遍历子会话的入口**。
- P0 契约明确「父取消仅级联正在等待的子会话，不等待的后代可继续」（`docs/spec/ai-chat-service.md:144`、调研报告 `:91`）。
- 最小判据可基于现有投影：`s.subagents[child]==parent` 找直接子；`chatSessionRuntime.queue` 非空 / `executing==nil` 判定「正在等待」（`service/chat_service.go:175-177`、`1461`）。注意 `requires_action`（待审批）有未决 `s.approvals`（`:265-277`），应视为「正在等待」一并级联（与 ACP `session/cancel` 必须以 `cancelled` outcome 响应待决权限请求一致，调研报告 `:100`）。
- 递归须经 `clearSubagentProjectionLocked` 的不动点式遍历防环（`service/chat_service.go:414-435`），避免成环投影导致死循环。

### 问题 5：真实成本口径从哪里取？如何验证父成本不重复计数、上下文 token 不跨会话累加？

**取数事实**

| 口径 | 来源 | 证据 |
|---|---|---|
| `total_cost_usd` | **AI 功能域** `streamEvent.TotalCostUSD json:"total_cost_usd"`（`service/ai_function.go:1928`），由 `parseStreamLine` 在 result 事件解析（`:1993-1999`），落入 `AiTaskMetrics.CostUSD`（`model/ai_function.go:112`），M4 统计从 `AiTaskHistoryService.Stats` 聚合（`service/ai_task_history.go:257`、`docs/spec/dashboard-metrics.md:27`）。字段名经抓样确认（`docs/archive/plans/2026-09-08-ai-task-observability-design.md:82`：`total_cost_usd` 非 `cost_usd`）。 |
| chat 域成本 | **当前不采集**。`parseChatStreamLine` 注释明确「不采集流内 usage」（`service/chat_service.go:1364-1365`）；`ChatTaskRunResult` 无成本字段（`model/chat_session.go:105-127`）。 |
| chat 域 ContextTokens | `transcriptContextTokens` 从 `~/.claude/projects/*/<claudeSessionID>.jsonl` 读末条含 usage 消息的 `input+cache_read+cache_creation`（`service/chat_service.go:1557-1631`），`usageContextTokens`（`:1564`）故意排除 output_tokens；流内 result usage 是会话累计值，实测 3.1M/1M 缺陷根因（`:1569-1571`）。 |
| 不变量 | 祖先/父成本视为已含后代，禁止累加；上下文 used/size 不跨会话累加（`docs/spec/ai-chat-service.md:172`、调研报告 `:92`）。 |

**验证方法（据 P0 测试契约）**

- P0 已要求可证伪断言：先注入带 `total_cost_usd`（如 0.75）的 result 行并断言注入成功，再注入带 usage 的子会话样例事件，断言 done/公告载荷无成本字段与数值、父 ContextTokens 不累加子 usage（`docs/spec/ai-chat-service.md:172`、`:207`）。
- 子会话独立进程有独立 `claudeSessionID`，`transcriptContextTokens` 按该 id 单独 glob 定位并只读末条 usage（`service/chat_service.go:1586`），**天然不跨会话累加**；若把子 usage 加到父 session 的 ContextTokens 即破坏不变量。
- P1 接真实委派后若要展示子成本，需在 `ChatTaskRunResult` 增字段并只从子进程的 result 事件取 `total_cost_usd`，展示层按「父成本已含子成本」处理，禁止在 M4 `Stats.TotalCostUSD` 上二次累加（后者当前只统计 AiFunction 任务）。

### 问题 6：跨层同步清单——P1 哪些触发、哪些仅复核？

| 同步项 | P1 判定 | 理由与证据 |
|---|---|---|
| `model/` 导出 struct | **大概率触发** | P1 若增 `delegate_task` 入参/结果 struct、`ChatApprovalRequest` 来源会话字段、幂等状态字段，均属 model 导出结构；P0 已因 `ChatTaskState`/`ChatCliInfo` 字段变更触发过（`docs/spec/ai-chat-service.md:189`）。新字段须基础类型（禁具名 string，`:173`）。 |
| App 方法签名 | **大概率触发** | 新增 `DelegateTask`/`TaskStatus`/`TaskCancel` 等 App 方法不可避免（委派是 P1 新入口）；现有 `RunChat` 签名可保持不变（`app_chat.go:64`），避免冲击 `frontend/src/store/aiChat.js:276`。 |
| `frontend/wailsjs/` 三处 | **触发** | 随 App 方法签名与 model struct 变更同步 `App.js`/`App.d.ts`/`models.ts`；核验点：`frontend/wailsjs/go/main/App.js:149/385/521/757/1045/1073`、`App.d.ts:79/197/265/383/527/541`、`models.ts:2341-2370/2491`（当前 `ChatCliCapabilities`/`ChatCliInfo`/`ChatTaskState` 已同步）。具名 string 须手动补别名（`AGENTS.md:162`）。 |
| 错误码三处 | **条件触发** | P0 未新增错误码（`docs/spec/ai-chat-service.md:192`）；P1 若新增子会话相关错误码（如委派冲突/子任务不存在），须同步 `model/app_error.go` 常量表（当前 chat 域四码 `:71-74`）+ `frontend/src/utils/error.js` `ErrorCode`/`WARNING_CODES` + 文档。若复用现有 `ErrCodeChatProcessLimit` 等则不触发。 |
| `web_serve.go applySink` | **仅复核，除非新增带事件 service** | P0 先例：在既有 `ChatService` 内扩展不触发（`docs/spec/ai-chat-service.md:193`）；`applySink` 当前覆盖八个服务，`chatSvc.SetEventSink(sink)` 已在列（`web_serve.go:361-378`）。**若 P1 为委派新建独立带事件 service，则必须补行**，否则浏览器通道静默丢事件。 |
| `WSHub seq` | **不触发（仅复核）** | P0 明确不改 `server/ws.go` Emit/seq 锁序（`docs/spec/ai-chat-service.md:194`）；P1 的事件经 `emitChatTaskEvent` 走既有 ChatService sink 投递（`service/chat_service.go:386-412`），`WSHub.Emit` 的「占号-入环-广播」同 `seqMu` 临界区保持原样（`server/ws.go:219-251`）。除非改动 Emit/广播/环形缓冲，否则不动。 |
| E2E 语义锚 | **触发（测试层）** | P0 无真实委派来源故未补 E2E（`docs/spec/ai-chat-service.md:211`）；P1 接入真实委派后须补，用 `fixtures.js` + `data-panel-id`/`data-action` 语义锚，禁硬编码下标（同文件 `:211`、`AGENTS.md:164`）。 |
| 能力字段 `ChatCliInfo.capabilities.subagents` | **触发表决** | P0 保守 false（`model/chat_session.go:191-194`、`docs/spec/ai-chat-service.md:170`）；P1 接真实委派后置 true。字段变更随 `models.ts` 同步。 |

## 推荐 / 备选 / 取舍

**推荐方案**：委派工具面走 `--mcp-config` 注入本地 stdio MCP server（复用 `ai_function.go:1683` 先例），新增独立 `DelegateService` 作为统一服务边界；requestId 落在该服务的委派入参，幂等表内存态、键=requestId，随会话/轮次收尾清除；子会话复用 `chatSessionRuntime` + `spawnSessionProcess` 起独立常驻进程，父取消按 `subagents` 投影找「queue 非空或执行中带未决审批」的直接子级联；成本从子进程 result 的 `total_cost_usd` 取，父展示不累加；跨层同步按上表逐项触发。
- 理由：唯一有仓内工具面先例、与 P0 父子投影/sessionId 维度天然吻合、保持 stream-json 与 AiFunctionService 零改动。
- 代价：新增进程/服务边界，受 `chatMaxConcurrent=4` 约束；需新增 App 方法与 wailsjs 三处同步。

**备选方案**：把 `delegate_task` 做成 prompt 层约定（模型输出委派意图块，Go 解析后起子任务），不挂载 MCP 工具。
- 理由：无需新增工具挂载参数，`parseChatStreamLine` 扩展即可（`service/chat_service.go:1407-1412`）；与 `chat-question` 围栏先例同构（`docs/spec/ai-chat-service.md:50`）。
- 代价：非标准 tool_use，模型遵循度无保障；无法经 `control_request` 拿结构化入参，可靠性低于 MCP 路径。

**取舍**：优先推荐方案（能力真实、契约清晰），但需先验证 `--mcp-config` 与长驻 stream-json + `--permission-prompt-tool stdio` 三者组合可用——仓内已实测的组合只有 `-p` 单次 + `--mcp-config`（`ai_function.go:1683`）与流式输入 + `--resume`（`claude-cli-streaming-input.md:16`），**三者组合本仓无实测**（同 `ai-function-interaction.md:177` 对 `--json-schema` 组合的结论形态）。若实测不成立，回退备选方案。

## 证据索引

| 主题 | 关键位置 |
|---|---|
| 参数组装 | `service/chat_service.go:923-962`（buildChatArgs）、`:1426-1428`（spawn 调用）、`:91-113`（processFactory） |
| 进程模型 | `service/chat_service.go:39-43`（槽位）、`:162-180`（runtime）、`:197-211`（执行模型注释）、`:1035-1147`（RunChat）、`:1459-1513`（advanceSession） |
| P0 父子投影与事件出口 | `service/chat_service.go:225-227`（状态字段）、`:265-347`（workState/公告）、`:378-412`（emitChatTaskEvent）、`:414-435`（传递清理） |
| 审批协议 | `service/chat_service.go:986-1020`（control 行构造）、`:1283-1311`（RespondChatApproval）、`:1346-1417`（流解析）、`:1684-1709`（registerApproval）、`:1790-1791`（settleApprovals） |
| 取消 | `service/chat_service.go:1158-1207`（CancelChatTask） |
| 成本/上下文 | `service/chat_service.go:1557-1631`（transcript）、`service/ai_function.go:1928/1993-1999`（total_cost_usd）、`service/ai_task_history.go:257`（M4 聚合）、`docs/spec/dashboard-metrics.md:27` |
| 模型契约 | `model/chat_session.go:19-37`（状态常量）、`:66-76`（ChatSession）、`:81-127`（ChatTaskState/RunResult）、`:133-140`（审批请求）、`:178-197`（CLI 能力） |
| App 绑定 | `app_chat.go:64-105`（RunChat/Cancel/List/Respond/GetState） |
| 跨层同步 | `web_serve.go:361-378`（applySink）、`server/ws.go:219-251`（Emit/seq）、`frontend/wailsjs/go/main/App.js:149-1073`、`App.d.ts:79-541`、`models.ts:2341-2506` |
| 前端事件 | `frontend/src/store/aiChat.js:385-473`（事件 handler/eventSeq 判别）、`frontend/src/components/AiChatPanel.vue:1478-1568`（绑定与审批弹窗） |
| 规范与决策 | `docs/spec/ai-chat-service.md:136-248`（P0 契约全节）、`AGENTS.md:160-164`（关键规则）、`docs/spec/cross-layer-contracts.md` |
| 历史取证 | `.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:1-17/58-71/126`、`.trellis/tasks/archive/2026-09/09-08-ai-batch2-config-form-mcp-stdio/research/mcp-stdio-config-format.md:94-169`、调研报告 `acp-mult-agent-orchestration-research.md:106-159` |

## Caveats / 未确认

- `--tools` / `--allowedTools` 在本仓零取证，不对其存在性与行为做任何断言；`--mcp-config` + 长驻 stream-json + `--permission-prompt-tool stdio` 三者组合本仓无实测，推荐方案落地前须先验证。
- P1 的幂等表字段/生命周期、子会话进程模型（独立进程 vs 父进程内轮次）为**基于事实的推导**，不是现有代码；须由头脑风暴确认后写入 PRD。
- 任务原始提示文本存在编码乱码，以上范围按可辨识部分（目录、文件名、6 个问题、硬边界）执行；若实际问题文本有偏差，以本文件记录的六问为准复核。
