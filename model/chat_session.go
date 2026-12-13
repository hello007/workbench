package model

// ChatRole 消息角色常量（普通 string 常量而非具名 string 类型：
// 具名 string 类型出现在 Wails 方法签名时 wails 不为 models.ts 生成
// export type 别名，须手动补——用基础类型规避该同步负担，
// 见 docs/spec/cross-layer-contracts.md）。
const (
	ChatRoleUser      = "user"      // 用户发送的消息
	ChatRoleAssistant = "assistant" // AI 回复的消息
)

// 对话模板归属域常量（普通 string 常量，规避具名 string 类型的
// models.ts 别名同步负担，理由同上）。
const (
	ChatTemplateScopeGlobal    = "global"    // 全局模板：跨目录共享
	ChatTemplateScopeDirectory = "directory" // 目录模板：归属 AI 对话侧栏某目录项
)

// ACP 风格子会话工作态取值（普通 string 常量而非具名 string 类型：
// 具名 string 类型出现在 Wails 方法签名时 wails 不为 models.ts 生成
// export type 别名，须手动补——用基础类型规避该同步负担）。
// 映射：排队=waiting，执行中=running，等待工具审批/用户响应=requires_action，
// 终态=idle，断线查无=unknown（未知态由前端保留占位，不重建历史运行态）。
const (
	ChatWorkStateRunning        = "running"
	ChatWorkStateWaiting        = "waiting"
	ChatWorkStateRequiresAction = "requires_action"
	ChatWorkStateIdle           = "idle"
	ChatWorkStateUnknown        = "unknown"
)

// 停止原因：仅 workState=idle 时有效，其余工作态恒空串。
const (
	ChatStopReasonCancelled = "cancelled"
	ChatStopReasonError     = "error"
	ChatStopReasonEndTurn   = "end_turn"
)

// claude 权限模式取值（对话执行配置分段组可选集）。
// 2026-11-03 对齐本机 claude CLI 枚举（--permission-mode choices：
// acceptEdits/auto/bypassPermissions/manual/dontAsk/plan，default 仍被接受）。
const (
	ChatPermissionModeDefault          = "default"           // 手动确认（CLI 内部名 Manual；buildChatArgs 显式传 --permission-mode default，防继承用户全局 settings defaultMode 绕过审批协议；空串归一为该值）
	ChatPermissionModeAcceptEdits      = "acceptEdits"       // 自动接受文件编辑
	ChatPermissionModePlan             = "plan"              // 仅规划不执行变更
	ChatPermissionModeBypassPermission = "bypassPermissions" // 跳过全部权限确认（高危）
	ChatPermissionModeAuto             = "auto"              // 自动模式：CLI 智能判断放行/审批（低风险直放，敏感操作仍走审批）
	ChatPermissionModeManual           = "manual"            // 手动模式：与 default 同为逐次确认（CLI 新枚举名）
	ChatPermissionModeDontAsk          = "dontAsk"           // 不询问：需确认的操作自动拒绝（无人值守只读场景）
)

// ChatMessage 对话会话中的单条消息。
// 随所属 ChatSession 持久化于 data/ai_chat/messages/<sessionId>.json，
// 每轮对话追加 user 消息与 assistant 回复各一条。
type ChatMessage struct {
	Role      string `json:"role"`             // user / assistant（ChatRole* 常量）
	Content   string `json:"content"`          // 消息文本（markdown）
	Timestamp int64  `json:"timestamp"`        // unix 毫秒
	TaskID    string `json:"taskId,omitempty"` // 产生本条消息的对话任务 id（chat-task:done 对号用，历史消息无任务关联时为空）
	// SessionID 为消息来源会话标记（DEF-5 读取面聚合）：落盘消息恒为空串
	// （子会话消息只落子会话文件，单一真相源），仅 GetChatSession 聚合子会话
	// 定型消息时在返回面填子会话 id，供前端来源标签消费；omitempty 保持旧消息
	// 文件 JSON 形态兼容（旧数据读回无该键）。基础 string 字段，随 models.ts 同步。
	SessionID string `json:"sessionId,omitempty"`
}

// ChatSession AI 对话会话：AI 对话工作台中某工作目录下的一个持续式多轮会话。
// 元数据持久化于 data/ai_chat/sessions.json 索引（Messages 不落索引，omitempty）；
// 消息逐会话存 data/ai_chat/messages/<sessionId>.json，GetChatSession 加载时填充。
// ClaudeSessionID 为 claude CLI 侧会话 id，下一轮 RunChat 经 --resume 续上下文。
type ChatSession struct {
	ID              string `json:"id"`                        // 唯一标识（主键，chatsession-<unixnano>）
	DirectoryID     string `json:"directoryId"`               // 所属工作目录 id（AI 对话侧栏目录项）
	Title           string `json:"title"`                     // 会话标题（用户可改，默认「新会话」）
	Cwd             string `json:"cwd"`                       // claude 子进程工作目录（侧栏目录项对应路径）
	ClaudeSessionID string `json:"claudeSessionId,omitempty"` // claude CLI 会话 id，空表示尚未产生（首轮对话）
	// ParentID 为父会话 id（DEF-6 子会话落索引）：仅委派产生的子会话条目非空，
	// 普通会话恒空串。落盘的是「父子关系」这一会话元数据（随 sessions.json 持久化），
	// 调度态（幂等表/DAG/轮次）仍纯内存不落盘；ChatService 启动时沿本字段重建
	// subagents 内存投影，孙代委派 cwd 与父会话消息聚合据此恢复。omitempty 保持
	// 旧 sessions.json 无该键的形态兼容。基础 string 字段，随 models.ts 同步
	// （parentId?: string）。子会话条目不入前端列表（ListChatSessions 过滤单点），
	// 删除父会话沿本字段闭包级联摘条目+删子消息文件。
	ParentID      string        `json:"parentId,omitempty"`      // 父会话 id（委派子会话条目非空；普通会话恒空）
	ContextTokens int           `json:"contextTokens,omitempty"` // 最近一轮的上下文 token 总量（input+cache_read+cache_creation，对话状态栏进度条数据源；0=未知）
	CreatedAt     int64         `json:"createdAt"`               // 创建时间 unix 毫秒
	UpdatedAt     int64         `json:"updatedAt"`               // 最近活跃时间 unix 毫秒（新消息/改标题时刷新，列表按此降序）
	Messages      []ChatMessage `json:"messages,omitempty"`      // 会话消息（索引文件不落此字段，GetChatSession 单独加载填充）
}

// ChatTaskState 对话任务当前状态（GetChatTaskState 拉取，前端恢复展示用）。
// Reply 为本轮 assistant 回复的累积文本（流式增量经 chat-task:output 事件推送，
// 本结构用于切页恢复/轮询兜底）。
type ChatTaskState struct {
	TaskID          string `json:"taskId"`
	ChatSessionID   string `json:"chatSessionId"` // 所属 WorkBench 会话 id
	Running         bool   `json:"running"`
	Queued          bool   `json:"queued"`          // 排队中（Go 侧 FIFO 排队注入，等待前序轮 result 后写入 stdin）
	ClaudeSessionID string `json:"claudeSessionId"` // claude 会话 id（result 事件提取，供下一轮 --resume）
	Reply           string `json:"reply"`           // 本轮 assistant 回复累积文本
	Error           string `json:"error"`
	StartedAt       int64  `json:"startedAt"` // unix 毫秒
	// WorkState 为工作态真相源（ChatWorkState* 常量）；running/queued bool 仅保留
	// 兼容旧消费面，不单独作为状态判定依据。omitempty 使旧数据/旧调用方形状不变，
	// 前端读空时按 running/queued 兼容映射。
	WorkState  string `json:"workState,omitempty"`
	StopReason string `json:"stopReason,omitempty"` // 仅 idle 有效：cancelled / error / end_turn
	// SessionID 为轮次实际归属会话 id：P0 生产路径恒等于 ChatSessionID（父会话），
	// P1 接真实委派后由子会话轮次填子 id。基础 string 字段，随 models.ts 同步。
	SessionID string `json:"sessionId,omitempty"`
	// EventSeq 为 ChatService 事件出口分配的 per-task 单调递增业务序号基准（查状态时
	// 已消费到的最大序号）。前端据此判别浏览器 WS resume 补发的历史帧，不依赖 WSHub seq。
	EventSeq int `json:"eventSeq,omitempty"`
	// RequestID 为委派调用方稳定键（P1）：前端按 requestId + eventSeq 二维判别补发帧，
	// 普通会话轮次恒空串。基础 string 字段，随 models.ts 同步。
	RequestID string `json:"requestId,omitempty"`
}

// ChatTaskRunResult 单轮对话执行结果，经 chat-task:done 事件推送。
// Reply 为 assistant 回复全文（markdown）；失败/取消时可能为空或含部分回复。
type ChatTaskRunResult struct {
	TaskID          string `json:"taskId"`
	ChatSessionID   string `json:"chatSessionId"`   // 所属 WorkBench 会话 id（父会话）
	ClaudeSessionID string `json:"claudeSessionId"` // claude 会话 id，供下一轮 --resume
	Reply           string `json:"reply"`           // assistant 回复全文（markdown）
	ContextTokens   int    `json:"contextTokens"`   // 本轮上下文 token 总量（对话状态栏进度条实时更新源；0=未知）
	ExitCode        int    `json:"exitCode"`
	Error           string `json:"error"`
	Canceled        bool   `json:"canceled"`
	// SessionID 为事件实际归属会话：父会话轮次恒等于 ChatSessionID，子会话轮次
	// 为子 session id（P0 仅运行时投影，不落盘）。SessionID 为空兼容旧事件形态。
	SessionID string `json:"sessionId,omitempty"`
	// WorkState 为终态工作态：done 事件恒为 idle（ChatWorkStateIdle）。
	WorkState string `json:"workState,omitempty"`
	// StopReason 为终态停止原因，仅 WorkState=idle 有效：
	// cancelled（用户取消）/ error（失败或超时）/ end_turn（正常结束）。
	// 前端 P0 仅消费 taskId/workState 做定型与会话重载；sessionId/workState/stopReason
	// 的三处消费在 P1 接真实委派（子会话来源标签、终态原因展示）时迁移。
	StopReason string `json:"stopReason,omitempty"`
	// EventSeq 为事件出口分配的 per-task 单调递增业务序号，done 帧据此与前端
	// 已消费基准比对（终态帧始终放行，序号仅作诊断与后续幂等扩展）。
	EventSeq int `json:"eventSeq,omitempty"`
	// RequestID 为委派调用方稳定键（P1）：done 帧经事件出口按 taskId 反查幂等表回填，
	// 轮次已摘除后仍可取到；普通会话轮次恒空串。基础 string 字段。
	RequestID string `json:"requestId,omitempty"`
	// CostUSD 为本轮 result 行的 total_cost_usd（P1 阶段 5），仅子会话轮次回填，
	// 供前端子任务卡片展示；父会话轮次恒 0。展示字段，禁累加到父会话或 M4 聚合。
	// 基础 float64 类型（禁具名 string）；本结构仅作事件载荷，不进 App 方法签名，
	// wails 不生成 models.ts 类。
	CostUSD float64 `json:"costUsd,omitempty"`
}

// ChatApprovalRequest 工具授权请求（claude control_request/can_use_tool），
// 经 chat-approval:request 事件推送前端弹窗审批，应答经 RespondChatApproval
// 回写（按 RequestID 匹配 control_response）。所属轮结束/进程退出时未决请求
// 自动拒绝并经 chat-approval:cancelled 事件通知前端撤弹窗。
type ChatApprovalRequest struct {
	RequestID     string         `json:"requestId"`     // 审批请求 id（claude 侧 UUID，应答匹配键）
	ChatSessionID string         `json:"chatSessionId"` // 实际发起审批的 WorkBench 会话 id（子会话审批为子 id）
	TaskID        string         `json:"taskId"`        // 所属对话轮次 id（产生该请求的在途轮）
	ToolName      string         `json:"toolName"`      // 请求授权的工具名（如 Bash/Write）
	Input         map[string]any `json:"input"`         // 工具入参（弹窗展示；allow 时原样回传作 updatedInput）
	Description   string         `json:"description"`   // 工具调用描述（弹窗展示辅助）
	// SourceSessionID 为审批来源子会话 id（P1 阶段 4）：子会话工具审批填子 id，
	// 普通父会话审批恒空串保持旧形态；前端据此显示来源并禁止父会话代答。
	// 基础 string 字段；本结构仅作事件载荷，wails 不生成 models.ts 类，无需绑定同步。
	SourceSessionID string `json:"sourceSessionId,omitempty"`
}

// ChatDirectory AI 对话侧栏常用目录项。
// 与工作目录（model.Directory）/收藏夹（favorites）语义隔离：本列表专属
// AI 对话入口（自定义显示名 + 排序 + 独立增删），供 DirectoryTree/FileTreePanel
// 右键「添加到 AI 对话」沉淀。持久化于 data/ai_chat/directories.json，
// ChatSession.DirectoryID 引用本结构 ID。
type ChatDirectory struct {
	ID          string `json:"id"`          // 唯一标识（chatdir-<unixnano>）
	Path        string `json:"path"`        // 目录绝对路径（filepath.Abs 规范化，claude 子进程 cwd）
	DisplayName string `json:"displayName"` // 侧栏显示名（添加时为空则取目录名，可改）
	SortOrder   int    `json:"sortOrder"`   // 侧栏排序（拖拽重排后按列表序重写）
	CreatedAt   int64  `json:"createdAt"`   // 创建时间 unix 毫秒
}

// ChatTemplate 对话输入框纯文本模板片段（点击整段填入输入框可再修改，
// 无占位符注入）。持久化于 data/ai_chat/templates.json。
// Scope 取 ChatTemplateScope* 常量：global 跨目录共享，directory 归属
// ChatDirectory.ID（该目录项被移除后其目录模板不再返回，数据留档不清理）。
type ChatTemplate struct {
	ID          string `json:"id"`                    // 唯一标识（chattpl-<unixnano>）
	Scope       string `json:"scope"`                 // global / directory（ChatTemplateScope* 常量）
	DirectoryID string `json:"directoryId,omitempty"` // scope=directory 时的归属目录项 id，global 恒空
	Name        string `json:"name"`                  // 模板名（下拉展示）
	Content     string `json:"content"`               // 模板正文（纯文本，点击整段填入输入框）
	CreatedAt   int64  `json:"createdAt"`             // 创建时间 unix 毫秒
	UpdatedAt   int64  `json:"updatedAt"`             // 最近修改时间 unix 毫秒
}

// ChatSettings AI 对话执行配置（权限模式 + 模型 + 启动命令），对话页选择后
// 持久化记忆，重启恢复。持久化于 data/ai_chat/settings.json。
// ModelName 为空表示使用 claude CLI 默认模型。
type ChatSettings struct {
	PermissionMode string `json:"permissionMode"`     // default/acceptEdits/plan/bypassPermissions/auto/manual/dontAsk（ChatPermissionMode* 常量）
	ModelName      string `json:"modelName"`          // claude 模型名（如 sonnet/opus/具体版本号），空 = claude 默认
	Launcher       string `json:"launcher,omitempty"` // 启动命令配置：空 = 默认（PATH 解析 claude）；命令名或绝对 exe 路径
}

// ChatCliInfo PATH 扫描发现的 AI CLI 候选项（DiscoverChatClis 返回项，
// 启动命令下拉数据源）。
type ChatCliInfo struct {
	Name string `json:"name"` // 命令名（已知集合内命名）
	Path string `json:"path"` // LookPath 解析出的完整路径
	// Capabilities 为静态能力声明，唯一来源是 service.chatCliCapabilitiesFor（按命令名标注）。
	// json:"capabilities,omitempty" 的 omitempty 对 struct 零值不生效：发现项恒带该对象，
	// 未知能力为三项 false；旧数据/旧载荷缺该键或字段时，消费端按全 false 降级不报错。
	// 语义是「本仓已接入」，不是 CLI 原生能力清单；真正的 ACP initialize 握手
	// 延后/条件触发，当前不做协议客户端，发现扫描保持纯只读。
	Capabilities ChatCliCapabilities `json:"capabilities,omitempty"`
}

// ChatCliCapabilities AI CLI 的静态能力清单（ACP 风格能力协商的本地投影）。
// 三个字段全为基础 bool，表达「本仓已接入的语义」而非 CLI 原生能力；未知 CLI 返回零值，
// 字段缺省（整个 capabilities 缺失或单个键缺失）在消费端等价全 false。P2 仅收口字段契约，
// 真正的 ACP initialize 握手延后/条件触发，前端降级路径不变。
type ChatCliCapabilities struct {
	// Subagents 表达「本仓已接入的子会话语义」，不是 CLI 原生 Task 能力：
	// P0 为契约预埋（生产路径无真实来源），P1 经 --mcp-config 本地 MCP bridge
	// 接入真实委派工具面后 claude 已置 true；代理与未知 CLI 仍保守 false。
	Subagents bool `json:"subagents"` // 是否可承载子会话公告事件
	Cancel    bool `json:"cancel"`    // 是否支持运行中中断（claude control_request/interrupt）
	Resume    bool `json:"resume"`    // 是否支持 --resume 续上下文
}
