# AI 对话服务契约（ChatService）

> 任务来源：09-22-ai-aichatbox（AI 对话工作台）；2026-10-22 经 10-22-agent-interactive-session 升级为持续会话进程模型（网页版 Claude Code 体验：运行中插话/权限审批/多轮排队）。2026-12-08 经 12-07-acp-aichat-p0-design 引入 ACP 风格子会话投影（P0 契约化：不换传输、不落盘）。本文描述 ChatService 的跨层契约与关键约束，新增对话相关能力前必读。

## 1. 职责边界

| 服务 | 交互范式 | 入口 |
|---|---|---|
| AiFunctionService（AI 功能） | 一次性技能触发（绑定 AiFunction 配置） | AiFunctionPanel |
| ChatService（AI 对话） | 持续会话进程式多轮对话（自由 prompt + 运行中插话 + 工具审批） | AiChatPanel |

两者并行独立，事件前缀隔离：`ai-task:*` 与 `chat-task:*`/`chat-approval:*`，互不干扰。

## 2. 存储布局（data/ai_chat/）

```
data/ai_chat/
├── sessions.json      # 会话索引（含 schemaVersion；损坏备份降级为空，不阻塞启动）
├── directories.json   # 常用目录项（id/path/displayName/sortOrder）
├── templates.json     # 对话模板（scope: global | directory）
├── settings.json      # 执行配置（permissionMode / model）
└── messages/<sessionId>.json   # 每会话消息文件（索引不落 Messages，omitempty）
```

- 全部 JSON 读写遵循既有模式：损坏 → 备份原文件 + slog.Warn + 降级空值，**不阻塞启动**。
- 索引与消息分离：列表页只读索引，消息按需加载。
- 子会话条目落 sessions.json（`ChatSession.ParentID` 指向父会话，omitempty）：委派 spawn 成功后落索引（Title 含子任务摘要、Cwd 为 worktree 路径）、失败回滚摘条目；启动加载沿 ParentID 重建 `subagents` 投影（visited 防环，幂等）；`ListChatSessions` 过滤 parentId 非空项不进前端列表；父会话删除沿索引闭包级联摘子条目 + 删子消息文件（2026-12-13 DEF-6，顺带根治孙代委派 cwd 经索引可解析）。
- 子会话消息落子会话文件（单一真相源，落盘面零改动）；父会话 `GetChatSession` 读取面按 `subagents` 投影闭包聚合子会话定型消息并填 `sessionId` 来源标记（`ChatMessage.SessionID`，omitempty 保持旧消息 JSON 形态兼容），按 Timestamp 完成序平铺（2026-12-13 DEF-5）。

## 3. 执行链路（持续会话进程模型）

**每会话一个常驻 claude 进程**（不再是每轮一进程）：

```
claude -p --input-format stream-json --output-format stream-json --verbose
       [--resume <sid>] [--permission-mode <m>] [--model <x>]
       --disallowedTools AskUserQuestion --permission-prompt-tool stdio
```

- stdin 写入驱动轮次（stream-json input 协议，**必须配 `-p`**）：`{"type":"user","message":{"role":"user","content":[{"type":"text","text":...}]}}`；stdout 逐行 stream-json 解析（chat 域独立解析器 `parseChatStreamLine`，与 ai_function.go 的 `parseStreamLine` 分域，AI 功能零改动）。
- **运行中插话 = Go 侧 FIFO 排队注入**：RunChat 把轮次追加进会话队列（不拒绝），前序轮 result 后依序写入 stdin（CLI 侧逐轮串行，--resume 上下文与消息文件写入不交错）；排队轮可取消（直接摘除），执行轮取消走 interrupt 协议。
- **权限审批走控制协议**：`--permission-prompt-tool stdio` 开启（**漏配 = 审批静默自动拒绝**，无报错，参数组装单点 `buildChatArgs` 守护、单测恒断言该开关在）。`--permission-mode` **恒传（含 default，空串归一）**——省略参数会让 CLI 继承用户全局 `~/.claude/settings.json` 的 `permissions.defaultMode`（如 auto 走 classifier 判安全，不下发 can_use_tool 审批请求，审批协议被静默绕过；2026-10-23 真机缺陷，RunChat 入口同口径归一防快照比较误判变更），CLI flag 优先级高于 settings defaultMode，显式 default 保证「标准审批」语义不被全局配置覆盖。`control_request/can_use_tool` 经 stdout 下发 → 注册审批 + 推 `chat-approval:request` 事件 → 前端弹窗 → `RespondChatApproval(requestID, allow)` 写 stdin `control_response`（allow 恒回传原 input 作 `updatedInput`——旧版 CLI 缺失判校验错误；deny 带拒绝原因）→ 模型继续。轮结束/进程退出时未决审批自动 deny + 推 `chat-approval:cancelled`（前端撤弹窗）。
- **中断走协议不杀进程**：`control_request/interrupt`，被中断轮以 `result subtype=error_during_execution` 收尾（done 标记 canceled，部分回复保留入档），进程存活可继续对话；进程 Kill 仅用于空闲回收/参数重启/关停链。
- **进程生命周期**：spawn 时非阻塞占进程槽位（上限 `chatMaxConcurrent=4`，满报 `E_CHAT_PROCESS_LIMIT` 不排队）；watchdog 扫描——执行轮超 `chatTurnTimeout`（10 分钟）发 interrupt、再超一倍强杀；空闲（无执行轮且队列空）超 `chatIdleTimeout`（10 分钟）强杀回收；权限模式/模型变更且空闲时优雅重启（stdin 关闭→等待退出→超时强杀），忙时沿用旧参数。重启/回收后再次发消息自动 respawn 并 `--resume` 续上下文（session id 持久化在会话元数据）。
- **终态判定**：result 的 `subtype` 与 `is_error` 必须组合判断（存在 `subtype=success` 且 `is_error=true` 的失败形态）；`system/init` 每轮重复出现（勿按一次性事件建模），session_id 从 init/result 事件刷新（rt 层 + 轮次层双写）。
- 消息入档时序：user 消息在 stdin 写入成功后落盘（排队取消/启动失败不留痕）；assistant 回复（含取消轮的部分回复）在 **done 事件之前**落盘——前端收到 done 重读会话即得完整消息。失败轮无回复不留空消息。
- 版本门槛：CLI ≥ 2.1.205（capabilities/interrupt 回执），建议 ≥ 2.1.268。协议细节与实测佐证见任务研究 `tasks/archive/2026-12/2026-10-22-agent-interactive-session/research/claude-cli-streaming-input.md`。
- provider 抽象：MVP 单 claude 实现；多 CLI 扩展点在 processFactory 与参数组装处分派，勿在业务层散落 `if cli == "xxx"`。

### 3.1 选择题交互契约（chat-question）

headless 流式模式下 claude 的 AskUserQuestion 工具不渲染 UI 且被 CLI **自动应答**（模型基于「用户未作答」的错误前提继续输出），故 `--disallowedTools AskUserQuestion` 恒定禁用，改用输出约定承载选择题；工具授权走原生审批弹窗（§3），模型提问走本围栏卡片，**两者并存分工**：

| 环节 | 契约 |
| --- | --- |
| 声明注入 | 仅 claude 会话第一条消息（运行时 `claudeSessionID` 为空，fresh spawn 未收到 init）在 prompt 前拼 `chatQuestionPreamble`；后续轮（含 resume 重启、插话排队轮）不重复注入。**声明只进 claude stdin，落盘 user 消息保持用户原文** |
| 块格式 | 回复中 ` ```chat-question ` 围栏内 JSON：`{"questions":[{"question","options":[{"label","description"?}],"multiSelect"?}]}`，支持一次多问题 |
| 渲染 | `chatMarkdown.js` fence 渲染分流：合法 JSON 渲染交互卡片；非法/缺失结构降级普通代码块（未闭合流式围栏同样容错） |
| 交互 | AiChatPanel 在气泡容器事件委托（v-html 内无法绑 Vue 事件）：单选 radio 语义、多选 toggle，每题至少一项启用提交；提交拼「用户通过选项卡片回答」文本走 `runChat` 常规链路（运行中提交合法——排队注入，答案轮次前序轮 result 后执行） |
| 已答态 | aiChat store 内存 map（key `sessionId:taskId`），切会话往返保留置灰，**不落盘**（重启恢复未答可再点）；消息模型零变更 |
| 守卫 | 已答卡片置灰禁点；运行中提交不再拦截（原 chatInFlight 提交守卫随排队注入退役） |

改动注意：`chatQuestionPreamble` 文案变更会影响模型守约行为，改后须实测首轮提问；卡片 class 属性被 `renderMsgMarkdown` 字符串替换精准追加已答类，勿改 `class="chat-question"` 的输出形态。

## 4. 前端状态与事件纪律（aiChat store）

- 单一 pinia store `aiChat`（目录/会话/消息/任务/模板/配置六域）。
- **任务域为轮次注册表 `chatTasks`（taskId → 轮态）**：持续会话模型下同会话可有多条在途轮次（插话排队），事件按 taskId 对号；`currentSessionChatTasks` 派生当前会话在途列表（多条流式气泡逐条渲染，插入序 = 提交先后）。`chatInFlight` 语义收窄为「当前会话有在途轮次」，仅驱动停止按钮/状态条展示，**不再禁发消息**（发送 = 排队注入）；**unknown 占位不算在途**（防停止按钮未显示却出现「排队等待中…」）。
- 乐观态判定：会话无在途轮次 → 置 running（空闲路径 started 事件先于 RunChat resolve 到达被忽略）；已有在途轮次 → 置 queued（started 事件推进时正常对号）。判定口径与 `chatInFlight` 一致：排除 `workState === 'unknown'`。
- `chat-task:output` 增量追加对应轮次回复；done 后摘除该轮 + 按 `GetChatSession` 重载定型（乐观态被持久化数据覆盖，前后端一致）。
- 面板切走再切回：`restoreChatTaskState` 经 `ListChatActiveTasks('')` 全量重建注册表；本地有而后端查无的轮次**首次标 unknown 保留占位**（断线恢复不得把历史 running/requires_action 当当前态），**再次查无才摘除**并重载会话（done 丢失收敛）；子会话投影 `subagentSessions` 恢复时清空、不重建历史公告。未决审批恢复（2026-12-13 DEF-9）：后端 `ListChatActiveTasks` 返回前把查询范围内（空 id=全部）未决审批逐条重发 `chat-approval:request`（恢复专用查询副作用，经既有事件出口，载荷形态与首次注册一致）→ 前端 `onApprovalRequest` 按 requestId 去重（已在队列/展示中跳过），页面刷新/重连后 `requires_action` 轮次弹窗经既有 W6 会话隔离调度重弹。详见 §11。
- **切换目录/会话不再确认取消**（持续会话模型：后台会话继续运行）；删除会话前 store 自动取消该会话全部在途轮次（防删除后进程写孤儿消息文件）。
- **审批弹窗**：`chat-approval:request` → FIFO 队列串行弹窗（ElMessageBox 单实例）→ 允许/拒绝 → `RespondChatApproval`；`chat-approval:cancelled` 撤队列待弹项（展示中的弹窗保留，应答时后端报「已失效」静默降级）。跨会话滞留审批**不做**角标/红点提示（2026-12-14 R2 决策，任务 12-14-acp-gofmt-r2）：桌面单用户场景窄、切换会话即补弹、后端 `settleApprovals` 有界兜底，角标需 store 新增 per-session 审批登记态收益不成比例；多会话并行成为主用法时另立任务重评。
- EventsOn 返回闭包在 onBeforeUnmount 逐一注销，**禁 EventsOff**（多面板共存）；`chat-task:subagent` 同样闭包注销。
- 面板 v-show 常驻不卸载 → 事件可能丢失 → `watch(activePanel)` 切回时 `restoreChatTaskState` 兜底恢复。

## 5. 装配同步点（新增 service 通用教训）

新增带事件的服务（不只 ChatService）时，**必须同步 `web_serve.go` 的 `applySink`**：补 `SetEventSink` 行，否则浏览器通道（/api 或 --serve 模式）收不到该服务全部事件——桌面端正常、浏览器端静默失效，极易漏测。当前 applySink 覆盖八服务：terminal / update / aiFunc / git / chat / pptxSplit / assets / pptxMerge。

P0 子会话投影在既有 `ChatService` 内扩展，`applySink` **不触发**；但事件载荷经统一出口 `emitChatTaskEvent` 投递，浏览器通道自动继承原有 sink 链路，`server/ws.go` 的 Emit/seq 锁序零改动。

## 6. 错误码

| 码 | 语义 |
|---|---|
| E_CHAT_SESSION_NOT_FOUND | 会话不存在 |
| E_CHAT_EMPTY_PROMPT | 空 prompt |
| E_CHAT_PROCESS_LIMIT | 同时活跃的对话会话进程已达上限（4），新会话无法启动（warning） |
| E_CHAT_IN_PROGRESS | （已退役）原同会话串行拒绝；持续会话排队注入模型下 RunChat 不再产生，常量与前端映射保留兼容 |

三处同步：model/app_error.go 常量表 + frontend/src/utils/error.js + docs/API参考.md。

P0 子会话投影**不新增错误码**（无委派入口、无子会话 RPC），三处同步不触发；成环/冲突公告仅 `slog.Warn` 降级忽略，不外抛。

## 7. 权限与模型

- permissionMode：default / acceptEdits / plan / bypassPermissions / auto / manual / dontAsk（对齐 claude CLI `--permission-mode` 枚举，2026-11-03；default 即 CLI 的 Manual 语义且仍被 CLI 接受，作归一默认值），默认 default；前端 bypassPermissions 选中即 ElMessage.warning。**spawn 快照语义**：变更且进程空闲时优雅重启生效；进程忙（有执行/排队轮）时本批轮次沿用旧参数，下一批 spawn 生效。前端为输入盒底栏的分段式按钮组（六档平铺：手动/接受编辑/规划/自动/不询问/跳过确认，当前档高亮、非默认档警示色），不放会话工具条。auto=CLI 智能判断放行/审批；dontAsk=需确认操作自动拒绝（无人值守只读）。
- model：空串 = claude 默认模型（不加 --model 参数）；前端 el-select allow-create 支持自定义模型 ID；快照语义同 permissionMode。
- launcher（启动命令，2026-11-03）：空 = 默认 PATH 解析 claude；非空 = 命令名或绝对 exe 路径。**解析单点 `service.ResolveChatCommand(launcher)`**（claude_launcher.go）：绝对路径存在性校验 + shim 解析（.cmd/.bat 读目标，js 入口拼 node），命令名走 LookPath；解析失败中文报错含配置值。快照语义同 permissionMode（变更空闲即优雅重启，--resume 续上下文不丢）。发现扫描 `DiscoverChatClis()`：已知名白名单（claude/claude-code-router/ccr/qwen/iflow/crush/opencode）LookPath 命中 + 按解析目标（prefix+target 拼接键，js 入口不可丢 js 参数）去重。**协议口径**：启动器只决定可执行文件，参数恒按 claude headless 协议组装，非兼容 CLI 启动失败由用户自行切回。**能力声明**：每项 `ChatCliInfo` 附 `capabilities`（`subagents`/`cancel`/`resume` 三个 bool），按 CLI 名静态标注（表达本仓已接入语义而非 CLI 原生能力：claude 的 `cancel`/`resume` 为 true，`subagents` 在 P0 预埋期保守 false、P1 阶段 7 起已接真实委派并置 true；其余未知能力保守 false）；前端按能力降级展示，字段缺省等价全 false。详见 §11。
- 审批链路与 permissionMode 正交：bypassPermissions 下 CLI 不下发 can_use_tool（审批弹窗自然不出现）；default/acceptEdits/plan 下未命中放行规则的敏感工具均走审批弹窗。
- thinking（思考过程，2026-11-03）：**仅流式、零持久化**——`parseChatStreamLine` 第 6 返回 thinking 增量（content part type=thinking，文本在 thinking 字段；与 ai_function.go 的 `parseStreamLine` 分域勿合并），经 `chat-task:output` payload `thinking: true` 推送；前端在途任务独立累积、气泡灰色折叠块展示，done 摘除任务即丢弃；**禁写 ChatMessage/消息文件**（schema 零改动）。

## 8. App 绑定（对话执行域）

| 方法 | 签名 | 说明 |
|---|---|---|
| RunChat | `(chatSessionID, prompt, permissionMode, modelName) => (taskID, error)` | 提交一轮对话（运行中再发 = 排队注入）；返回轮次 id |
| CancelChatTask | `(taskID) => bool` | 取消轮次（执行中 interrupt / 排队中摘除） |
| ListChatActiveTasks | `(chatSessionID) => ChatTaskState[]` | 列出会话在途轮次（空 id = 全部会话），面板恢复用 |
| GetChatTaskState | `(taskID) => ChatTaskState?` | 查询单轮次状态（兼容保留） |
| RespondChatApproval | `(requestID, allow) => error` | 应答工具授权审批（allow 回传原 input 作 updatedInput） |
| DiscoverChatClis | `() => ChatCliInfo[]` | 扫描 PATH 已知 CLI（含 P0 静态能力声明） |

P0 子会话投影**不新增 App 方法**；上述方法签名与 wailsjs `App.js`/`App.d.ts` 零变更，仅 `models.ts` 随 model struct 字段变更同步。

## 9. 事件契约

| 事件 | 载荷 | 时机 |
|---|---|---|
| chat-task:queued | `{taskId, chatSessionId, sessionId, workState, eventSeq, requestId}` | 轮次接受入队（workState=waiting） |
| chat-task:started | `{taskId, chatSessionId, sessionId, workState, eventSeq, requestId}` | 轮次开始执行（**写 stdin 之前**投递，保证恒先于 output；stdin 写失败时紧接 done 失败收尾，不落盘 user 消息）；workState=running |
| chat-task:output | `{taskId, chatSessionId, sessionId, workState, text, thinking?, eventSeq, requestId}` | assistant 文本/思考增量（workState=running） |
| chat-task:done | `ChatTaskRunResult`（含 `sessionId`/`workState=idle`/`stopReason`/`eventSeq`/`requestId`） | 轮次终态（先落盘后发）；`sessionId`/`workState`/`stopReason` 的独立前端消费在 P1 接真实委派时迁移，P0 仅按 taskId 定型 |
| chat-task:subagent | `{taskId:"", chatSessionId, sessionId, childSessionId, parentSessionId, workState, requestId}` | 子会话公告，**统一出口 `emitChatTaskEvent` 保证先于该子 ID 的其他事件**；`taskId` 恒空串（公告表达会话父子关系而非某轮次），前端按 `childSessionId` 对号、**不按 taskId 分派**；P0 仅运行时投影 |
| chat-approval:request | `ChatApprovalRequest` | can_use_tool 下发 |
| chat-approval:cancelled | `{requestId, chatSessionId, reason}` | 审批自动失效（轮结束/进程退出） |

> P1 阶段 3 起，上表五类 `chat-task:*` 载荷均由 `emitChatTaskEvent` 单点注入基础 `string` 字段 `requestId`（委派调用方稳定键）：普通父会话轮次恒空串保持旧形态；委派子轮次的公告与 queued/started/output/done 带同一值。前端按 `requestId` + `eventSeq` 二维判别补发帧（见 §11.3）。`ChatTaskRunResult.requestId` 在轮次已从 `s.turns` 摘除后由事件出口按 taskId 反查幂等表回填。

**统一出口 `emitChatTaskEvent(name, payload, chatSessionID, sessionID)`**：所有 `chat-task:*` 事件必经此出口；当 `sessionID != chatSessionId` 时在同一次调用内先判定/登记映射、投递公告、再投递原事件。锁序恒为 `eventEmitMu → s.mu → emitCurrent`：`eventEmitMu` 是最外层批次锁，判定、登记、序号分配与两次投递都在其中，调用方须在 `s.mu` 之外调用（现有 9 处均先出锁）。若把判定/分配留在 `s.mu` 段而投递另取锁，幂等分支会在公告前抢先投递子事件，且序号与投递顺序脱钩被前端误判为新纪元。出口同时分配 per-task 单调递增业务序号 `eventSeq` 写入载荷（map 形态原地写、done struct 形态写字段），并取定委派身份 `requestId`（在途轮次优先，done 轮次摘除后按 taskId 反查幂等表），前端据两者判别 WS resume 补发帧，不依赖 WSHub seq。禁止绕过出口直调 `emitCurrent` 发 `chat-task:*`（会漏公告、序号与身份，破坏 ACP 公告先行与补发判别契约）。

## 10. 多会话并行（PR2）

- **并行能力为架构原生**：sessions 注册表按 chatSessionID 键控，两会话各一常驻进程独立推进；事件按 taskId 对号 + chatSessionId 维度标注，前端注册表 `chatTasks` 跨会话共享、视图按 `currentSessionChatTasks` 过滤（后台会话流式气泡不入当前视图）。隔离单测：TestChatService_MultiSessionParallel（交错输出/落盘/claude session id 回写三面互不串流）。
- **资源上限与回收**：进程槽位上限 chatMaxConcurrent=4（新会话首条消息超限报 E_CHAT_PROCESS_LIMIT）；空闲超时/参数重启/关停链三条回收路径见 §3。
- **删除会话 = 进程回收**：DeleteChatSession 先摘索引再 killSession（在途轮次失败收尾、未决审批清理、槽位归还由 pump 收尾统一处理）；进程不存在时无操作。父会话删除级联 kill 其全部直接与间接子会话进程（锁内沿 `subagents` 投影闭包收集运行时、锁外逐个 kill），子 worktree 经既有 pump 收尾链（`sessionProcessExit` → `removeChatWorktree`）同步回收（2026-12-13 DEF-4）。前端删除前另取消该会话全部在途轮次（双保险，防孤儿消息文件复活）。删除时同步调 `clearSubagentProjectionLocked` 传递清理其父子投影（命中节点及其后代迭代摘除直到不动点），防幽灵关系。持久化级联（2026-12-13 DEF-6）：同批沿会话索引 `ParentID` 闭包级联摘子条目 + 删子消息文件，子文件不再成无消费方磁盘残留（重启后聚合与列表过滤均以索引为准）。
- **断线恢复复核结论**：浏览器 ws-gap（缓冲溢出/服务端重启）→ connBanner 提示 + 各面板既有冷启动链路补齐（既有约定）；chat 的对应兜底 = 面板切回时 `restoreChatTaskState`（ListChatActiveTasks 全量重建跨会话轮次注册表），不新增 transport 级钩子。多会话并行放大帧量仅提高 ws-gap 概率，恢复链不变。

## 11. ACP 风格子会话投影（P0 契约，2026-12-08）

### 1. Scope / Trigger

- 触发：ACP v1 `subagents` 语义映射（调研任务 12-07-acp-aichat-research），需在不换传输、不落盘的前提下表达父子会话、工作态、停止原因、断线恢复与成本口径。
- 强制 code-spec 深度：新增 `chat-task:subagent` 事件、`ChatTaskState`/`ChatTaskRunResult`/`ChatCliInfo` 字段变更、跨层事件载荷契约。
- **P0 边界**：不接 ACP JSON-RPC、不改 `claude stream-json`、不改 `AiFunctionService`、不落 `sessions.json`、不新增 App 方法/错误码/带事件 service、不改 `server/ws.go` Emit/seq 锁序、不实现 P1 委派工具面与稳定 requestId。
- **P0 落地定性（历史）**：P0 阶段为**契约预埋**，结构/字段/出口/单测齐备，但 9 处 `emitChatTaskEvent` 调用点的 sessionID 恒等于 chatSessionID，`announceSubagent` 生产路径不触发，`chat-task:subagent` 在普通对话中不发出、`ChatService.subagents` 恒空；当时能力字段按「本仓已接入」口径保守标 false。P1 阶段 1–6 已接真实委派工具面并进入生产路径，**不得为让事件发出而伪造子会话来源**。

### 2. Signatures

| 符号 | 签名 / 形态 | 位置 |
|---|---|---|
| chatWorkStateForTurn | `(rt *chatSessionRuntime, turn *chatTurnRuntime, approvals map[string]*chatApproval) string` | `service/chat_service.go`（包内，调用方持 s.mu） |
| chatStopReasonForWorkState | `(workState, stopReason string) string`（非 idle 恒空串） | `service/chat_service.go`（包内） |
| announceSubagent | `(s *ChatService) announceSubagent(parent, child, requestID string)` | `service/chat_service.go`（父子映射唯一写入口；`eventEmitMu → s.mu` 锁序内判定+登记+投递公告；第三参为 P1 阶段 3 委派稳定键） |
| planSubagentAnnouncementLocked | `(s *ChatService) planSubagentAnnouncementLocked(parent, child, requestID string) map[string]any` | `service/chat_service.go`（持 s.mu 判定+登记，返回公告载荷或 nil；visited 集成环检测） |
| subagentAnnouncement | `subagentAnnouncement(parent, child, requestID string) map[string]any` | `service/chat_service.go`（公告载荷纯函数，taskId 恒空，requestId 透传） |
| emitChatTaskEvent | `(s *ChatService) emitChatTaskEvent(name string, payload any, chatSessionID, sessionID string)` | `service/chat_service.go`（chat-task:* 统一出口：公告+序号+原事件一次发射批次） |
| chatEventTaskID / chatEventRequestIDLocked / withChatEventMeta | 从载荷取 taskId / 持 s.mu 取 requestId（幂等表按 taskId 反查兜底）/ 把 `eventSeq` 与 `requestId` 写入 map 或 done struct | `service/chat_service.go`（业务序号与身份单点注入，仅由 `emitChatTaskEvent` 调用） |
| chatCliCapabilitiesFor | `(name string) model.ChatCliCapabilities` | `service/chat_cli_discovery.go`（静态能力单点） |
| ChatCliCapabilities | `{Subagents, Cancel, Resume bool}` | `model/chat_session.go` |
| ChatCliInfo.capabilities | `ChatCliCapabilities json:"capabilities,omitempty"` | `model/chat_session.go` |
| ChatTaskState.workState/stopReason | `string json:"workState,omitempty"` / `string json:"stopReason,omitempty"` | `model/chat_session.go` |
| ChatTaskState.sessionId/eventSeq/requestId | `string json:"sessionId,omitempty"` / `int json:"eventSeq,omitempty"` / `string json:"requestId,omitempty"` | `model/chat_session.go`；`models.ts` 同步；requestId 为 P1 阶段 3 新增基础 string 字段 |
| ChatTaskRunResult.sessionId/workState/stopReason | 三个 `string` 字段（均 `omitempty`） | `model/chat_session.go` |
| ChatTaskRunResult.eventSeq/requestId | `int json:"eventSeq,omitempty"` / `string json:"requestId,omitempty"` | `model/chat_session.go`（事件载荷，不入 models.ts 生成面；requestId 为 P1 阶段 3 新增） |

### 3. Contracts

- **父子投影**：`ChatService.subagents map[childSessionID]parentSessionID`，一子一父、禁成环（`planSubagentAnnouncementLocked` 持 s.mu 沿 parent 链用 visited 集检测，防污染成环时持锁死循环）、重复公告幂等；投影 map 为运行时态，父子关系经会话索引 `ParentID` 持久化（启动加载沿 ParentID 自动重建，父会话历史子消息跨重启可见，2026-12-13 DEF-6；调度态——幂等表/DAG 注册表/审批表/投影 map 本身——仍仅内存）；删除会话时 `clearSubagentProjectionLocked` 传递清理（命中节点及其后代迭代摘除至不动点）。公告判定→登记→分配序号→投递公告→投递原事件在同一 `eventEmitMu` 发射批次完成（`eventEmitMu → s.mu → emitCurrent` 锁序，判定与投递不可切成两段），并发调用不得在公告与原事件间插队，序号分配与投递顺序一致。
- **事件 sessionId 维度**：`chatSessionId` 恒为父会话，`sessionId` 为事件实际归属会话；`sessionId == chatSessionId` 为父事件，否则为子事件。父子更新可交错，但各 sessionId 内有序（由事件投递时序与调用方串行约束保证，**出口不提供全局 FIFO 保证**；`eventEmitMu` 只保证单次调用的公告-原事件连续性）。
- **状态恢复父子口径（P1 阶段 3 增量）**：`GetChatTaskState` 与 `ListChatActiveTasks(chatSessionID)` 统一以事件投影父会话过滤——`ChatSessionID` 取 `chatRuntimeEventSessionIDs(rt)` 的父 id（子轮次为父 id，普通轮次为自身），`SessionID` 取轮次真实归属会话 id（子轮次为子 id），并回传 `RequestID`/`EventSeq`。按父会话 id 过滤可恢复子轮次，按子 id 过滤不命中；空 id 返回全部会话（含子轮次）。前端恢复时采纳后端父子 `sessionId` 与二维基准，供 `subagentSessions` 在途白名单与来源展示使用。恢复链副作用（DEF-9，2026-12-13）：`ListChatActiveTasks` 返回前重发查询范围内未决审批 `chat-approval:request`（恢复专用查询副作用，非纯只读），重发前逐条重持 `s.mu` 复核审批仍在册——快照取定与重发之间被 settleApprovals/应答摘除的审批不重发（防 `chat-approval:cancelled` 已广播后再复活弹窗；复核-发射间隙的极小残余窗口由前端「已失效审批应答静默降级」兜底）；前端按 requestId 去重防重复弹窗（见 §4 restore 条）。
- **工作态**：`running`/`waiting`（排队）/`requires_action`（有未决审批）/`idle`（终态）/`unknown`（断线查无）。`ChatTaskState.workState` 为真相源，`running`/`queued` bool 仅兼容旧消费面。
- **停止原因**：仅 `workState=idle` 有效，取 `cancelled`（用户取消/排队取消）/ `error`（失败/超时/进程退出/启动失败/stdin 异常）/ `end_turn`（正常结束）；其余工作态恒空串（由 `chatStopReasonForWorkState` 约束）。
- **能力协商**：静态声明，非握手结果；表达「本仓已接入」而非 CLI 原生能力。`claude` 的 `cancel`/`resume` 有真机链路标 true；`subagents` 在 P0 预埋期保守 false（当时 `parseChatStreamLine` 未解析子代理公告、生产路径无真实子会话来源，标 true 会让前端显示「支持子会话」却点开无事件），P1 阶段 7 起已接真实委派工具面、`chat-task:subagent` 有生产来源，置 true；`claude-code-router`/`ccr` 等代理与未知 CLI 仍全 false。前端按能力降级，字段缺失等价全 false；注意 `json:"capabilities,omitempty"` 对 struct 零值不生效，发现扫描返回的每一项都带 `capabilities` 对象、未知 CLI 三项均为 false——「字段缺省」仅指旧载荷缺键或消费端读到缺省值，不代表新发现项会省掉该键。P2 首批按能力字段契约收口：`chatCliCapabilitiesFor` 保持能力来源唯一单点，语义为「本仓已接入」而非 CLI 原生能力；真正的 ACP `initialize` 握手延后/条件触发（当前无协议客户端、发现扫描保持纯只读），前端降级路径不变。
- **补发帧判别（身份 + 序号二维键，P1 阶段 3 增量）**：`emitChatTaskEvent` 为每 taskId 分配单调递增 `eventSeq`，并注入 `requestId`（普通父轮次空串），`ChatTaskState` 回传两者，`GetChatTaskState`/`ListChatActiveTasks` 消费。前端按 `requestId` 分桶记 `lastEventSeq` 并保留 `task.lastEventSeq` 回退路径：首次出现该 requestId 或轮次身份变化 → 新轮次接受并置基准；同一 requestId 下 `seq <= last` 忽略（历史补发）、`seq > last` 应用并推进、`seq < last` 视为跨进程重放新纪元并重置基准；无 requestId 的旧形态事件回退到 `task.lastEventSeq` 同口径判别；缺 eventSeq 的帧回退「unknown 不推进非终态」兼容守卫，done 终态帧始终放行。`restoreChatTaskState` 按后端在途任务重建分桶基准并清理旧基准；委派子轮次首次带 requestId 的事件到达时按新轮次登记（父会话取 `chatSessionId`、真实归属取 `sessionId`）。**不依赖 WSHub seq，不改 `server/ws.go`**。
- **成本不变量（P1 阶段 5 落地）**：祖先/父成本视为已含后代，父会话与 M4 `Stats.TotalCostUSD` 禁止二次累加子成本；子 result 行 `total_cost_usd`（`ChatTaskRunResult.CostUSD float64`，事件载荷、不入 `models.ts`）仅随委派结果返回、只在子任务卡片展示；上下文 used/size 不跨会话累加，父轮 `ContextTokens` 只取父 transcript 末条 usage，子 token 从子会话独立 transcript 读取。测试须注入 `total_cost_usd=0.75` 的子 result 行 + 带 usage 的子 transcript，断言父 token/父成本/M4 不变且子卡片显示 0.75；仅断言「载荷无成本字段」或脱钩实例的 M4 恒等比较属空跑假绿，禁止——M4 断言须与被测 `ChatService` 共用同一 `historySvc` 可观测实例（与生产 `aiFuncSvc.historySvc` 同 data 根）。
- **result 行归属与成本绑定（P1 阶段 5 增量）**：`parseChatStreamLine` 单点解析 result 的 `total_cost_usd` 与错误帧；pump 在 `s.mu` 临界区内捕获本轮 `resultTurn` 并置 `resultReceived`，成本经 `finishExecutingTurn` 显式入参随捕获轮次 done 发出，禁经 `rt.executing` 间接传递（推进后错挂下一轮）。`resultEligible` 仅要求成功 result 前本轮有 init/文本/审批输出证据；`resultErr != ""` 的错误帧无条件认领，防无前置输出的错误 result 被静默丢弃导致轮次卡到 watchdog。**协议残余风险**：stream-json result 行无轮次标识、同会话各轮 `session_id` 相同，本轮已有输出后到达的上一轮迟到重复 result 与本轮真 result 不可区分；`resultEligible` 只覆盖「本轮尚无输出」可判定窗口，禁引入输出计数类推断伪装修复（会吞真 result），根治需 CLI 提供轮次标识。
- **委派快捷入口（P1 阶段 6 落地）**：输入底栏 `data-action="delegate-task"` 按钮与 `/delegate` 斜杠补全共用单一意图前缀插入路径——只写 `/delegate ` 并聚焦输入框，**不调用 `RunChat`、不投递事件**；正文由用户补齐后走常规发送链路。前缀判定须带 token 边界（`text === '/delegate' || text.startsWith('/delegate ')`）：精确命令名补尾随空格，半截 token（`/dele`）整段替换而非拼接，同前缀异名（`/delegation`）保留为正文并前置委派前缀。真实委派由模型读到意图后调用 MCP `delegate_task` 工具面触发，CLI 是否识别该前缀未真机验证；如后续改为一键发送，须同步本条与 E2E 断言。
- **子会话分桶锚点口径（P1 阶段 6 落地）**：`displayMessages` 的分桶只对 `currentSessionChatTasks` 中的在途流式消息生效（`tasks.length === 0` 时直接返回 base），组首与来源标签输出 `data-session-id` / `data-parent-session-id`；子轮次 done 回填进 `chatMessages` 的定型消息只带来源标签、按完成顺序平铺，不带 `groupStart`/`groupCount`。文档与断言不得把定型消息描述为持续分桶；如需扩展到历史链路须另立阶段，不在阶段 6 范围内。历史加载链路（DEF-5，2026-12-13）：会话详情重载经 `GetChatSession` 读取面聚合获得的定型子消息带 `sessionId` 来源标记、按 Timestamp 完成序平铺，与事件面 done 回填的定型消息同构，来源标签判定同款（`msg.sessionId !== selectedChatSessionId`）。定型子卡只读门栏（DEF-8，2026-12-13）：带 `sessionId` 的定型消息中 `chat-question` 卡片整体只读降级（`chat-question-read-only` 类：选项/提交 `pointer-events:none` + 「子会话已结束，不可再回答」文案，`onChatQuestionClick` 兜底拦截零应答调用）；已答 map 命中显 `chat-question-answered` 置灰选区（answered 分支优先于只读）；在途流式子卡（`msg.streaming`）与父会话卡片（无 sessionId）不受限——流式窗口内点选合法（排队注入），定型后即只读。
- **Wails 类型约束**：所有新字段为基础 `string`/`bool` 或导出 struct，**禁用具名 string 类型**（规避 wails generate 不生成 models.ts 别名的 MISSING_EXPORT 坑）；`models.ts` 随 struct 变更同步，`App.js`/`App.d.ts` 方法签名零变更。

### 4. Validation & Error Matrix

| 条件 | 行为 |
|---|---|
| 公告 parent/child 为空或相等 | `announceSubagent` 直接返回，无事件 |
| 同一 child 重复公告且 parent 一致 | 幂等忽略，不重复发公告 |
| 同一 child 公告不同 parent | `slog.Warn("subagent parent conflict ignored")` 后忽略，保留原映射 |
| 公告会形成环（parent 链上遇到 child） | `slog.Warn("subagent cycle rejected")` 后忽略，不写映射、不发公告 |
| 子会话事件首次到达但未公告 | `emitChatTaskEvent` 在同一发射批次先投递公告再投递原事件，并发不得插队 |
| 本地轮次 `workState=unknown` 收到 queued/started/output | 按 `eventSeq` 判别：`<= lastEventSeq` 的历史补发帧忽略，`> last` 的真实增量应用并推进状态（**不得一律忽略**，否则重连后真实增量永久丢失）；无 eventSeq 的旧形态帧回退为 unknown 不推进；done 终态帧放行 |
| 事件 `eventSeq < lastEventSeq`（序号回退） | 视为新进程/新轮次新纪元，重置基准并接受本帧，不得把所有新帧判为补发 |
| 公告 parent 链被污染成环 | `planSubagentAnnouncementLocked` 的 visited 集命中即 Warn 拒绝，不持 s.mu 死循环 |
| 删除链首会话 P→C1→C2 | `clearSubagentProjectionLocked` 传递清理至不动点，C1/C2 投影一并摘除；索引子条目与子消息文件同批级联摘除（DEF-6） |
| 面板切回时 WS resume 公告先填映射 | `restoreChatTaskState` 仅丢弃不再在途的子会话投影（按后端在途 sessionId 白名单保留），当前在途子会话归属不丢 |
| `stopReason` 出现在非 idle 工作态 | `chatStopReasonForWorkState` 强制空串 |
| 能力字段缺省 / 未知 CLI | 前端按全 false 降级，不报错 |
| 子会话索引条目落盘失败（`appendSessionIndexEntryLocked` 报错） | 仅 `slog.Warn` 不回滚 spawn（子进程已在跑）：运行期投影与事件不受影响，子会话退化回落索引前行为——重启后该子会话无父历史聚合、孙代委派 cwd 解析失败报 `E_CHAT_WORKTREE_NOT_GIT_REPO`（R1 修复对该子会话静默失效）、删除父会话无级联条目可摘（子消息文件成磁盘残留）；不自动重试，下一次对该父会话的新委派自会写入新条目 |
| ParentID 污染条目（成环/自环/父缺失） | 启动重建与列表过滤静默跳过（visited 防环，见 `TestRestoreSubagentProjection_PollutedParentIdChains`），合法条目不受影响；孤儿条目不可见且无 UI 清除出口（immortal）——手改/损坏 sessions.json 产生的残留每次启动重复 Warn，人工编辑 sessions.json 才能摘除 |

### 5. Good/Base/Bad Cases

- Good：子会话事件到达 → 先发 `chat-task:subagent`（child/parent/workState=running）→ 再发 `chat-task:output`（sessionId=child）；前端按 sessionId 分桶连续渲染来源标签（父会话气泡按提交序在前，同来源子会话更新成组、组首渲染来源标题），公告不重建历史。
- Good：断线恢复本地轮次首次查无 → 标 unknown 保留占位 + 重试按钮；再次查无 → 摘除并重载会话；WS resume 补发的 `eventSeq <= lastEventSeq` 帧被忽略、状态不回退，重连后带更高序号的真实增量正常推进。
- Base：父会话普通轮次 → sessionId == chatSessionId，无公告事件，事件载荷增 sessionId/workState/eventSeq 但现有消费方按 taskId 对号不受影响。
- Base：P0 预埋期生产路径无真实子会话来源 → 公告事件不发出、`subagents` 恒空、能力 `subagents=false`；这是当时的预期形态。P1 阶段 1–6 接真实委派工具面后公告进入生产路径，阶段 7 起 `claude` 能力 `subagents=true`，代理与未知 CLI 仍 false。
- Bad：绕过 `emitChatTaskEvent` 直调 `emitCurrent` 发子会话事件 → 公告与业务序号均缺失，违反 ACP 契约。
- Bad：把 unknown 占位算作在途 → 新消息被误标 queued 且停止按钮不显示、状态条显示「排队等待中…」。
- Bad：unknown 任务一律忽略 started/output（无业务序号判别）→ 重连后真实增量永久丢失。
- Bad：非 idle 态携带 `stopReason` → 前端展示误导性终态原因。

### 6. Tests Required

| 类型 | 文件 | 断言点 |
|---|---|---|
| 后端单测 | `service/chat_p0_test.go`、`service/chat_delegation_cost_test.go` | 已知 CLI 能力标注（P0 期 `claude.subagents=false`，P1 阶段 7 起 `claude.subagents=true/cancel=true/resume=true`，未知 CLI 与代理全 false，断言须正向校验不得用 `?? false` 放宽）；workState 五态映射与 stopReason 仅 idle 有效；公告先行（含并发不插队）与成环/冲突拒绝、污染成环不死循环、删除传递清理；业务序号单调与状态基准；done 的 `end_turn`/`cancelled` 推导；成本不变量注入 `total_cost_usd=0.75` 子 result + 带 usage 子 transcript，断言父 token/父成本/M4 不变、子 done 成本 0.75，M4 用同一 `historySvc` 实例可证伪；result 成本随捕获轮次 done（不跨轮错挂）、无前置输出错误帧立即收尾、重复 result 在可判定窗口不认领 |
| 后端单测（DEF-6/9 + R1） | `service/chat_session_restore_test.go`、`service/chat_worktree_test.go` | 子会话条目落索引与失败回滚摘条目（`TestDelegateChildSession_IndexLifecycle`/`_SpawnFailureRollsBackIndexEntry`）、污染 ParentID 链重建防环（`TestRestoreSubagentProjection_PollutedParentIdChains`）、列表过滤；删除级联摘条目+删子消息文件；孙代委派 cwd 经索引解析（`TestDelegateWorktree_GrandchildCwd`，R1 根治）；`TestListChatActiveTasks_ReemitsPendingApprovals`（重发未决审批载荷与顺序） |
| 前端单测 | `frontend/src/store/__tests__/aiChat.spec.js` | unknown 首次保留、二次摘除；unknown 不参与 sessionBusy；`eventSeq` 判别补发（`<=` 忽略 / `>` 应用 / 回退重置）；子会话公告填充 subagentSessions 且恢复时按在途白名单保留、历史丢弃；后端 `sessionId`/`eventSeq` 字段采纳；DEF-7 追加选中守卫（非选中会话子轮 done 不挂进当前消息流） |
| 组件单测 | `frontend/src/components/__tests__/AiChatPanel.spec.js` | 子会话来源标签与按 sessionId 分桶渲染；unknown 占位提示与重试入口；状态条 workState 真相源文案（含 `requires_action`）；阶段 6 入口点击只插前缀不发送与重复点击不叠加、斜杠补全、`/delegate` 前缀边界（精确名/半截 token/同前缀异名）、**保留正文用例须先 `setValue('正文')` 再点按钮**，断言输入框为 `/delegate 正文` 后才发送并校验 `RunChat` 参数——先点空输入框再 `setValue('/delegate 正文')` 会绕过保留分支构成假绿；DEF-8 定型子卡只读零应答调用（流式在途不降级）/父卡片不受限；DEF-9 审批 requestId 去重（展示中重发不叠弹、队列滞留重发不叠条） |
| 事件恢复 | 后端 + 前端组合 | 断线前 running/requires_action 重连后不当当前态（按序号判别而非一律忽略）；历史公告不重建在途归属；补发帧序号单调、状态机不回退；restore 重发审批经 requestId 去重不产生重复弹窗（DEF-9） |
| E2E（P1 阶段 6 落地） | `frontend/e2e/ai-chat.spec.js` | 入口 `data-action="delegate-task"`、斜杠补全、在途子分组 `data-session-id`/`data-parent-session-id`、问题卡片 `data-source-session-id` 与审批来源文本、子卡片成本 `data-cost-usd`；从 `fixtures.js` 引入 `{ test, expect }`、mock 单一数据源 `wails-mock-defaults.js`，禁 `waitForTimeout`/`findAll(...)[n]`/`td.nth(n)`，定位不依赖列表下标；子分组断言依赖 mock 的 done 延迟窗口，极慢机器上有低概率窗口收紧；DEF-8 后定型子卡只读——子问题卡点选交互移入流式窗口（mock done 延迟内完成，定型重绘经已答 map 兜底断言 `chat-question-answered`），另设定型只读用例（程序化 click 兜底拦截：零应答调用 + 只读类与降级文案在册） |

### 7. Wrong vs Correct

#### Wrong

```go
// 直调 emitCurrent 发子会话事件，公告缺失
s.emitCurrent("chat-task:output", map[string]any{
    "taskId": taskID, "chatSessionId": parentID, "sessionId": childID,
})
```

```javascript
// unknown 被当作在途，新消息误标 queued
const sessionBusy = Object.values(chatTasks.value).some(t => t.chatSessionId === sessionId)
```

#### Correct

```go
// 统一出口：子会话事件首次到达自动先公告，再投递原事件
s.emitChatTaskEvent("chat-task:output", map[string]any{
    "taskId": taskID, "chatSessionId": parentID, "sessionId": childID,
    "workState": model.ChatWorkStateRunning, "text": text,
}, parentID, childID)
```

```javascript
// unknown 不算在途，与 chatInFlight 同口径
const sessionBusy = Object.values(chatTasks.value).some(
  t => t.chatSessionId === sessionId && t.workState !== 'unknown'
)
```

### Extensibility

阶段 1–7 已接真实委派工具面：复用 `announceSubagent`/`emitChatTaskEvent` 单点、`workState`/`stopReason` 口径、稳定 requestId 与 `requestId`+`eventSeq` 二维判别；父取消仅级联「排队中或 `requires_action`」的直接子；输入底栏快捷入口与斜杠补全按意图前缀插入实现（见上文契约）。阶段 7 跨层同步已收口：两个委派错误码三处对齐、`claude` 能力 `subagents=true`、`wailsjs` 三处逐项核对无缺项、`applySink`/`RPCHiddenMethods`/`WSHub seq` 仅复核零改动（见本任务 `tasks/archive/2026-12/2026-12-10-12-10-acp-p1-cross-layer-sync/`）；阶段 8 分层全量测试已执行：后端四层门禁（model/server ≥80%、service ≥76%、util ≥40%）与前端四指标 ≥70% 全部通过，§6 六类断言均有可证伪证据；E2E 补「同 requestId 三态序号判别 + 面板切回在途白名单恢复」组合用例（见 `frontend/e2e/ai-chat.spec.js`「委派事件恢复」describe），后端不新增跨进程空跑用例（幂等表与 `eventSeqs` 均为内存态，跨进程语义由前端二维判别承担）。P2 首批多 provider 接入收口为能力字段契约：能力来源仍是静态标注单点、语义为本仓已接入，字段缺省等价全 false；真正的 ACP `initialize` 握手延后/条件触发，前端降级路径不变。

**P2 Q3 task DAG（2026-12-12 落地）**：节点 ID 复用委派稳定键 `requestId`，依赖声明经 service 域 MCP 入参 `dependsOn []string`（未知依赖可先声明后注册）；内存注册表 `dagNodes` 与 `delegations` 同键同锁（均为 `s.mu`），不落盘、不新增事件前缀。登记时沿 `dependsOn` 做 DFS 增量无环校验，成环立即返回 `E_CHAT_DELEGATE_CYCLE`，不写注册表、不 spawn、不发事件、不占进程槽位。依赖全部 `done` 才把 `waiting` 节点切回可启动并复用 `delegateTask` 同一 spawn 与 `emitChatTaskEvent` 出口；依赖 `failed`/`cancelled` 时等待方保持 `waiting`（独立分支继续），不自动失败、不自动取消、不级联兄弟，解阻塞须用新 `requestId` 重派并显式声明新依赖。`waiting` 节点未 spawn、无事件、不在 `ListChatActiveTasks(parentID)` 在途列表、不阻塞父轮终态；`task_status` 经 `dependsOn`/`waitingDeps`/`depsSatisfied` 暴露等待面。`workState`/`stopReason` 单轮判定与 `requestId`+`eventSeq` 二维判别零改动，不新增 App 方法、`model/` 导出字段、Wails 生成面、面板或 UI gating；`applySink`/`server/ws.go`/`AiFunctionService` 仅复核零改动，新错误码三处同步（见 [logging-and-errors.md](logging-and-errors.md) §4.3）。

**P2 Q4 decision gates（2026-12-12 落地）**：gate 是语义层而非新机制——**零新增** gate 工具/门控节点类型、工作态、字段、事件前缀、错误码、App 方法、Wails 生成面与 UI 组件，也不新增 gate 专属定时器。触发复用两条既有生产链路：工具授权审批（注册未决审批 → `chatWorkStateForTurn` 返回 `requires_action`）与模型输出的 `chat-question` 卡片（对话式决策，不改工作态、回答走下一轮用户输入）。DAG 时序仍由 Q3 `dependsOn` 表达：上游卡在审批时其 `ChatTaskState.workState=requires_action`，下游保持 `waiting`（未 spawn、无事件、不在 `ListChatActiveTasks` 在途列表）；放行后上游 done，下游按 Q3 规则启动。决策放行/拒绝经 `RespondChatApprovalForSession(requestId, sourceSessionId, allow)`，后端校验 `ap.chatSessionID == sourceSessionId`，**父会话不可代答子会话审批**；前端按 `sourceSessionId` 路由并展示来源，`chat-question` 已答隔离键 `${childSessionId}:${taskId}:${requestId}`。超时与取消不建新定时器：轮结束 `finishExecutingTurn`、进程退出 `sessionProcessExit`、父取消级联 `awaitingCancelTurnIDsLocked`（仅 `waiting`/`requires_action` 直接子）三条路径统一经 `settleApprovals` 自动 deny + `chat-approval:cancelled`（含 `sourceSessionId`），再由 `chat-task:done` 收敛 `idle` 终态；上层需要关卡超时时语义等价于取消该轮。所有轮次事件仍由 `emitChatTaskEvent` 单点投递，`requestId`+`eventSeq` 二维判别、成本不变量与协议残余风险口径零改动；`applySink`/`server/ws.go`/`AiFunctionService` 仅复核零改动。可证伪断言见 `service/chat_p0_test.go`、`service/chat_questions_approvals_test.go`、`service/chat_service_test.go`、`service/chat_delegation_test.go`、`service/chat_delegation_dag_test.go` 与 `frontend/src/components/__tests__/AiChatPanel.spec.js`。

**P2 Q1 worktree 隔离（2026-12-13 落地）**：委派子会话在 spawn 前经 `chatWorktreeManager.Create` 单点创建基于父仓 HEAD 的 detached worktree，目录恒为 `<父仓根>/.worktree/<childID>`；`util.GitCommand` 执行 `git rev-parse --show-toplevel` → 幂等追加 `.worktree/` 到父仓 `.git/info/exclude`（不改父工作树 `.gitignore`、不改被跟踪文件）→ `git worktree add --detach <path> HEAD`。创建失败返回 `E_CHAT_WORKTREE_CREATE_FAILED` / `E_CHAT_WORKTREE_NOT_GIT_REPO`，**不 spawn、不发 `chat-task:*`、绝不降级父子共享树**，主工作树保留。父子隔离边界：子 `rt.cwd` 与 `cmd.Dir` 恒为独占 worktree，父 `cwd` 不变，父未提交改动不复制。生命周期绑定子会话进程：spawn 失败回滚、`sessionProcessExit`（含 `killSession` / `CloseAll` Kill 后的 pump 收尾）经 `removeChatWorktree` 调 `git worktree remove --force` 幂等回收；失败仅 `Warn` + `git worktree prune` 兜底并返回 `E_CHAT_WORKTREE_REMOVE_FAILED`，不改事件、`workState`/`stopReason` 与幂等表终态。`task_cancel` / `cancelChatTask` / `watchSession` **禁回收**（取消只 interrupt 轮次，worktree 随进程空闲/超时退出释放），否则常驻进程后续轮次会指向已删除 `cwd`。DAG `waiting` 节点零 worktree，激活复用 `delegateTaskInternal` 同一创建入口（无第二套分支）；Q4 审批/问题卡片在子 worktree 内发生，路由与状态零改动。子会话进程退出后 `sess.Cwd` 仍为 `.worktree/<sessionID>`，`RunChat` respawn 经 `chatWorktreeRespawnRoot` 形状判定在**锁外**重建同一独占目录，二次检查已有 rt 则回收本轮目录，保留 `eventChatSessionID: s.subagents[chatSessionID]` 父子投影防 `sessionId` 漂移。零新增 model 导出字段、App 方法、Wails 生成面、设置段、事件前缀与工作态；错误码三处同步见 [logging-and-errors.md](logging-and-errors.md) §4.3。可证伪断言见 `service/chat_worktree_test.go`、`service/chat_service_test.go`、`service/chat_delegation_test.go`、`service/chat_delegation_dag_test.go` 与 `frontend/src/utils/__tests__/error.spec.js`。残余风险①（已修复，2026-12-13，验收任务 DEF-1）：父会话自身为 worktree（`.git` 为文件）时 `gitInfoExcludePath` 经 `<gitdir>/commondir` 指针定位 common dir 的 `info/exclude`（commondir 内容可为绝对或相对路径，相对以该 gitdir 为基准解析），`.worktree/` 忽略规则全场景生效——父 worktree 的 `git status` 不再显示该目录；submodule 场景 gitdir 即自身 common（无 commondir 文件），回落 gitdir 直定位，行为不变，普通仓（`.git` 为目录）路径不变。若 git 未来改为读取私有 gitdir exclude，`TestDelegateWorktree_ParentIsLinkedWorktree` 断言③失败提示回改（common dir 定位届时仍兼容，仅冗余）。残余风险②：`delegateTaskInternal` 的 git 创建仍在 `s.mu` 内（低频 MCP 路径，`util.GitCommand` 30s 超时兜底、失败返 `E_CHAT_WORKTREE_*`），`RunChat` respawn 已移到锁外，两处口径刻意分叉，保持登记。
