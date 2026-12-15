package model

import "fmt"

// AppError 统一应用错误类型，携带机器可读错误码与用户可读消息。
//
// 设计：经 Wails ErrorFormatter（main.go 注册）将 Code/Message 序列化为
// {code, message} 对象传前端，前端按 code 分流提示（warning/error），
// 无需中文字符串匹配。Error() 仍返回可读字符串供日志与兜底场景。
//
// 与现有 sentinel（ErrOperationInProgress 等）兼容：AppError 可通过
// NewWrappedAppError 包装 sentinel 作为 Err 字段，errors.Is(err, sentinel)
// 经 Unwrap 链穿透仍成立，保留后端内部 errors.Is 判定能力。
//
// 详见 docs/spec/logging-and-errors.md。
type AppError struct {
	// Code 机器可读错误码，如 "E_GIT_IN_PROGRESS"。前端按此分流。
	Code string
	// Message 用户可读中文消息，前端展示。
	Message string
	// Err 根因 error，支持 errors.Is/As 穿透包装链。可为 nil（无根因）。
	Err error
}

// Error 实现 error 接口。返回 Code + Message 供日志与兜底字符串场景。
func (e *AppError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("[%s] %s: %v", e.Code, e.Message, e.Err)
	}
	return fmt.Sprintf("[%s] %s", e.Code, e.Message)
}

// Unwrap 暴露根因，支持 errors.Is/As 穿透 AppError 包装链。
func (e *AppError) Unwrap() error {
	return e.Err
}

// NewAppError 构造无根因的 AppError（如纯业务拒绝类：操作进行中）。
func NewAppError(code, message string) *AppError {
	return &AppError{Code: code, Message: message}
}

// WrapAppError 构造带根因的 AppError，保留 errors.Is/As 穿透能力。
func WrapAppError(code, message string, err error) *AppError {
	return &AppError{Code: code, Message: message, Err: err}
}

// 错误码常量表。命名规范 E_<域>_<动作/状态>，前端按 code 映射提示级别。
// 新增错误码须同步本表 + docs/spec/logging-and-errors.md + 前端 error.js codeMap。
const (
	// Git 域
	ErrCodeGitInProgress      = "E_GIT_IN_PROGRESS"       // 变更类操作进行中，本次拒绝（warning）
	ErrCodeGitNoStagedChanges = "E_GIT_NO_STAGED_CHANGES" // 无暂存文件，AI 提交信息生成按钮禁用（warning）
	ErrCodeGitCancelled       = "E_GIT_CANCELLED"         // 操作被用户取消（warning，中性提示非 error）
	ErrCodeGitLocked          = "E_GIT_LOCKED"            // index.lock 被占用或残留，写操作被拒（warning，引导人工确认后删除，禁自动删）
	ErrCodeGitTimeout         = "E_GIT_TIMEOUT"           // Git 操作超时被终止（warning，用户可重试；超时不得误判为冲突正常返回）
	ErrCodeBlameFileTooLarge  = "E_BLAME_FILE_TOO_LARGE"  // 行归属追溯：文件行数超上限（warning，预期降级非真失败；入口可隐藏/提示不适用）

	// 内容搜索域
	ErrCodeSearchTimeout = "E_SEARCH_TIMEOUT" // 内容搜索超时被终止，结果不完整或为空（warning，用户可缩小范围后重试；超时不得误判为无匹配）

	// 外部 diff 工具域
	ErrCodeDiffToolNotConfigured = "E_DIFF_TOOL_NOT_CONFIGURED" // 未配置或配置无效（缺路径/参数模板占位符），引导用户去设置（warning）
	ErrCodeDiffToolLaunchFailed  = "E_DIFF_TOOL_LAUNCH_FAILED"  // 可执行文件不存在或启动失败（error）

	// 仓库列表配置导入导出域
	ErrCodeRepoConfigInvalidJSON        = "E_REPO_CONFIG_INVALID_JSON"        // 导入文件不是合法 JSON 或顶层结构缺失（error）
	ErrCodeRepoConfigUnsupportedVersion = "E_REPO_CONFIG_UNSUPPORTED_VERSION" // manifestVersion 缺失或高于当前支持，须用兼容版本应用重新导出（error）

	// AI 对话域（AI 对话工作台多轮会话）
	ErrCodeChatSessionNotFound = "E_CHAT_SESSION_NOT_FOUND" // 会话不存在或已删除（error）
	ErrCodeChatInProgress      = "E_CHAT_IN_PROGRESS"       // 该会话已有对话进行中，本轮拒绝（warning；持续会话模型下 RunChat 已不再产生，常量保留给潜在调用方）
	ErrCodeChatEmptyPrompt     = "E_CHAT_EMPTY_PROMPT"      // 对话内容为空（warning）
	ErrCodeChatProcessLimit    = "E_CHAT_PROCESS_LIMIT"     // 同时活跃的对话会话进程已达上限，新会话无法启动（warning）
	// P1 委派域（阶段 7 须同步 frontend/src/utils/error.js ErrorCode/WARNING_CODES）
	ErrCodeChatDelegateConflict = "E_CHAT_DELEGATE_CONFLICT"  // 同一 requestId 的委派参数与既有工作冲突（warning）
	ErrCodeChatDelegateNotFound = "E_CHAT_DELEGATE_NOT_FOUND" // 按 requestId / childSessionId 查无委派工作（warning）
	// P2 DAG 依赖域（须同步 frontend/src/utils/error.js ErrorCode/WARNING_CODES）
	ErrCodeChatDelegateCycle = "E_CHAT_DELEGATE_CYCLE" // dependsOn 声明形成有向环，登记即拒绝、零 spawn 零事件（warning）
	// P2 worktree 隔离域（须同步 frontend/src/utils/error.js ErrorCode/WARNING_CODES）
	ErrCodeChatWorktreeCreateFailed = "E_CHAT_WORKTREE_CREATE_FAILED" // 子会话 worktree 创建失败：不 spawn、不发事件、不降级共享树（warning）
	ErrCodeChatWorktreeRemoveFailed = "E_CHAT_WORKTREE_REMOVE_FAILED" // 子会话 worktree 回收失败：仅 Warn + prune 兜底，不改终态与事件（warning）
	ErrCodeChatWorktreeNotGitRepo   = "E_CHAT_WORKTREE_NOT_GIT_REPO"  // 父会话工作目录不是 Git 仓库，拒绝委派（warning）

	// 进程管理域（工具箱·进程管理）
	ErrCodeProcessEnumFailed   = "E_PROCESS_ENUM_FAILED"   // 进程枚举命令执行失败（error）
	ErrCodeProcessEnumTimeout  = "E_PROCESS_ENUM_TIMEOUT"  // 进程枚举超时被终止，可重试（warning；须先判 ctx.Err() 再判命令退出码，不得误判为「无进程」）
	ErrCodeProcessNotFound     = "E_PROCESS_NOT_FOUND"     // 目标进程已不存在，列表已过期（warning）
	ErrCodeProcessAccessDenied = "E_PROCESS_ACCESS_DENIED" // 权限不足或受保护进程（PPL），引导以管理员身份运行（warning）
	ErrCodeProcessSelfProtect  = "E_PROCESS_SELF_PROTECT"  // 拒绝终止本应用自身或父进程链（warning）
	ErrCodeProcessKillFailed   = "E_PROCESS_KILL_FAILED"   // 终止进程失败（error）

	// 环境变量查看域（工具箱·环境变量）
	ErrCodeEnvEnumFailed = "E_ENV_ENUM_FAILED" // 环境变量枚举失败（error，引导重试；单来源失败不进此错误——走分组 Error 字段下发，仅全部来源失败时返回）

	// hosts 文件查看域（工具箱·hosts 文件）
	// 读取失败不整体外抛：错误消息随 model.HostsView.Error 组级字段下发（对齐
	// EnvVarGroup.Error 单来源失败形态），错误码不经 ErrorFormatter 到前端，
	// 故不同步 frontend/src/utils/error.js（该表仅收「前端按 code 分流」的错误码）。
	ErrCodeHostsReadFailed = "E_HOSTS_READ_FAILED" // hosts 文件读取失败（不存在 / 无权限等，用户可读消息按根因分类）

	// 素材管理域（侧边栏「素材管理」：本地 DAM 素材库 + PPT 单页索引）
	ErrCodeAssetsCancelled          = "E_ASSETS_CANCELLED"            // 素材扫描被用户取消（warning，中性提示非 error；对齐 E_GIT_CANCELLED 模式）
	ErrCodeAssetsLibNotFound        = "E_ASSETS_LIB_NOT_FOUND"        // 素材库不存在或已删除，列表已过期（error，前端刷新库列表）
	ErrCodeAssetsScanInProgress     = "E_ASSETS_SCAN_IN_PROGRESS"     // 该素材库已有扫描进行中，本次拒绝（warning，用户可稍后重试）
	ErrCodeAssetsThumbsUnavailable  = "E_ASSETS_THUMBS_UNAVAILABLE"   // 本机无 PowerPoint COM，缩略图/打开跳转不可用（error，前端提示条常驻 + 跳转入口隐藏）
	ErrCodeAssetsThumbsBusy         = "E_ASSETS_THUMBS_BUSY"          // 缩略图跳转请求排队/执行超时（warning，COM 队列瞬态忙，可重试；禁复用 UNAVAILABLE——语义为环境无 PowerPoint，前端会误触降级 UI）
	ErrCodeAssetsThumbsJumpFailed   = "E_ASSETS_THUMBS_JUMP_FAILED"   // 跳转执行失败：文件不存在/损坏/COM 调用失败（error，消息含可读原因）
	ErrCodeAssetsExportTargetExists = "E_ASSETS_EXPORT_TARGET_EXISTS" // 导出目标已存在（CSV 文件已存在 / md 目录非空），确认覆盖后以 overwrite=true 重调（warning，确认型拒绝非真失败）
	// 文件丢失与重链（SRS §2.6.5，素材管理第九批 PR2）三码：均为预期拒绝/引导类
	//（warning），前端 error.js WARNING_CODES 同步分流。
	ErrCodeAssetsRelinkMismatch   = "E_ASSETS_RELINK_MISMATCH"         // 重链目标文件哈希与记录不一致（warning，确认型拒绝——前端确认后以 force=true 重调，强制重链按新文件重解析、标注保留）
	ErrCodeAssetsRelinkOutsideLib = "E_ASSETS_RELINK_OUT_OF_LIB"       // 重链目标位于素材根目录之外（warning，引导在库内重新选择；前缀替换的新路径越界整体拒绝复用本码）
	ErrCodeAssetsPrefixNoMatch    = "E_ASSETS_PREFIX_REPLACE_NO_MATCH" // 前缀替换旧前缀零命中（warning，引导核对前缀拼写；目录边界语义见 service/assets_relink.go）
	// 删库前自动备份失败（SRS §2.7.5，素材管理第十批 PR2；warning，确认型拒绝）：
	// 删除被拒绝但库未受损，前端弹「备份失败，删除后无恢复点」强提示，用户二次
	// 确认后以 allowNoBackup=true 重调（对齐 E_ASSETS_RELINK_MISMATCH 的 force 重调
	// 交互模式）。备份生成失败的具体原因经消息透出。
	ErrCodeAssetsDeleteBackupFailed = "E_ASSETS_DELETE_BACKUP_FAILED"

	// 就地替换拆分删源失败（B 方案 PR1，warning）：源文件被 PowerPoint/WPS 占用、
	// 只读或权限不足导致无法移入系统回收站。此时产物、索引行与标注副本均已保留，
	// 源文件与源记录也未删除——用户关闭占用程序后可重试拆分（重拆覆盖产物）。
	ErrCodeAssetsSplitSourceDeleteFailed = "E_ASSETS_SPLIT_SOURCE_DELETE_FAILED"

	// 拆分产物目录归属冲突（P0 数据正确性，warning）：本次 source/cache 落点已被
	// split_records 中另一源文件的记录占用（典型：A 拆分后改名重链为 B，记录
	// output_dir 冻结在 A 目录，随后新建 A.pptx 再拆分将直接清空并覆盖 B 的产物）。
	// 拒绝拆分且不删除任何文件，用户把源文件改名/移动后即可重试。
	ErrCodeAssetsSplitOutputConflict = "E_ASSETS_SPLIT_OUTPUT_CONFLICT"

	// 文件夹管理域（PRD「素材管理：文件夹树与拖拽整理」PR2；warning，确认型拒绝）：
	// 非空目录 force=false 删除被拒（删除未发生，目录未受损），前端弹二次确认
	//（文案含目录内条目数）后以 force=true 重调（对齐 E_ASSETS_RELINK_MISMATCH
	// 的 force 重调交互模式）。
	ErrCodeAssetsFolderNotEmpty = "E_ASSETS_FOLDER_NOT_EMPTY"

	// 素材购物栏域（素材管理「购物栏」：跨库页级收集 + 按序合并导出）
	ErrCodeCartExportInProgress = "E_CART_EXPORT_IN_PROGRESS" // 已有合并导出任务进行中，本次拒绝（warning，等待完成或先取消）

	// 临时待办域（侧边栏「临时待办」：剪贴板快速记录 + 完成归档 + Markdown 导入，
	// data/temp_todos.json）。七个码（4 warning + 3 error），前端 error.js
	// WARNING_CODES 同步分流四个预期拒绝/引导类；剪贴板为空与不含文本要分开提示，
	// 否则用户无法判断是没复制还是复制了文件；读取失败（工具缺失/打开失败）、导出
	// 写入失败与导入落盘失败为 error，保留根因供排障。
	ErrCodeTempTodoClipboardEmpty  = "E_TEMP_TODO_CLIPBOARD_EMPTY"   // 剪贴板无内容（warning，提示先复制文本）
	ErrCodeTempTodoClipboardNoText = "E_TEMP_TODO_CLIPBOARD_NO_TEXT" // 剪贴板有内容但无文本格式，如复制的文件（warning）
	ErrCodeTempTodoTextRequired    = "E_TEMP_TODO_TEXT_REQUIRED"     // 正文为空或全空白（warning，前端表单已挡，后端防御保留）
	ErrCodeTempTodoNotFound        = "E_TEMP_TODO_NOT_FOUND"         // 目标条目不存在或已被删除（warning，列表已过期，前端刷新）
	ErrCodeTempTodoClipboardFailed = "E_TEMP_TODO_CLIPBOARD_FAILED"  // 剪贴板读取失败：打开失败或剪贴板工具缺失（error）
	ErrCodeTempTodoExportFailed    = "E_TEMP_TODO_EXPORT_FAILED"     // 导出目录无效或 Markdown 写入失败（error）
	ErrCodeTempTodoImportFailed    = "E_TEMP_TODO_IMPORT_FAILED"     // Markdown 导入批量落盘失败（error，整批回滚）

	// 提示词域（侧边栏「提示词」：常用话术存取 + 前端占位符替换，data/prompts.json）。
	// 三个码均为预期拒绝/用户操作错误（warning），前端 error.js WARNING_CODES 同步分流；
	// 空标题/空正文前端表单已挡，后端防御保留（列表无标题无法识别、空正文无复制价值）。
	ErrCodePromptTitleRequired   = "E_PROMPT_TITLE_REQUIRED"   // 标题为空或全空白（warning）
	ErrCodePromptContentRequired = "E_PROMPT_CONTENT_REQUIRED" // 正文为空或全空白（warning）
	ErrCodePromptNotFound        = "E_PROMPT_NOT_FOUND"        // 目标条目不存在或已被删除（warning，列表已过期，前端刷新）

	// 网页地址缓存域（侧边栏「个人数据」→「网页地址缓存」签页，data/web_links.json）。
	// 八个码中前七个为预期拒绝/用户操作错误（warning），前端 error.js WARNING_CODES 同步分流；
	// 导入整批校验失败为 error（整批不落盘，无半态）。浏览器通道按 ADR 决策 12 全量开放，
	// 落盘前 http(s) allowlist 拒绝的协议入口统一由 URL_INVALID 承载。
	ErrCodeWebLinkURLInvalid        = "E_WEB_LINK_URL_INVALID"         // 网址为空/格式非法/含控制字符/非 http(s) 协议（warning，落盘前 allowlist 拒绝）
	ErrCodeWebLinkPathInvalid       = "E_WEB_LINK_PATH_INVALID"        // 目录路径非法：空段/相对段/NUL/%/_/|/控制字符（warning，防前缀匹配被破坏）
	ErrCodeWebLinkNotFound          = "E_WEB_LINK_NOT_FOUND"           // 目标条目不存在或已被删除（warning，列表已过期，前端刷新）
	ErrCodeWebLinkDuplicate         = "E_WEB_LINK_DUPLICATE"           // 归一化 URL 与既有其他记录重复（warning；单条新增拒绝、编辑改 URL 撞车拒绝，编辑不改 URL 放行）
	ErrCodeWebLinkFolderMoveInvalid = "E_WEB_LINK_FOLDER_MOVE_INVALID" // 目录改键非法：操作虚拟根/移入自身子树/网址与显式清单皆零命中（warning）
	ErrCodeWebLinkFolderExists      = "E_WEB_LINK_FOLDER_EXISTS"       // 新建显式目录与既有清单项重复（warning，EqualFold 全等判定）
	ErrCodeWebLinkFolderNotEmpty    = "E_WEB_LINK_FOLDER_NOT_EMPTY"    // 删除显式目录时该目录或任意子目录下仍有网址（warning）
	ErrCodeWebLinkImportInvalid     = "E_WEB_LINK_IMPORT_INVALID"      // 导入 JSON 整批校验失败或落盘失败（error，非法 JSON/字段类型错/schemaVersion 不兼容/单条 URL 或路径非法）

	// PPTX 预览转换域（文件树 pptx/ppsx 内嵌预览：COM 转 PDF + pdfjs viewer）
	ErrCodePptxPreviewUnavailable = "E_PPTX_PREVIEW_UNAVAILABLE" // 环境不可用：非 Windows 或未检测到 PowerPoint/WPS COM（error，前端降级提示 + 用默认程序打开）
	ErrCodePptxPreviewFailed      = "E_PPTX_PREVIEW_FAILED"      // 转换失败：文件损坏/COM 调用失败/超时（重试 1 次后仍失败）（error，前端降级提示 + 用默认程序打开）

	// 音频提取域（工具箱「音频提取」：ffmpeg 外部进程提取视频音轨）。
	// 三码为预期拒绝/引导类（warning），前端 error.js WARNING_CODES 同步分流；
	// 执行失败为 error（消息含 ffmpeg stderr 尾部摘要）。取消独立成码对齐
	// E_ASSETS_CANCELLED 模式（独立业务域建中性取消码，不复用 E_GIT_CANCELLED）。
	ErrCodeAudioExtractFfmpegNotFound = "E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND" // 配置路径与 PATH 均未找到 ffmpeg（warning，面板展示安装指引）
	ErrCodeAudioExtractCancelled      = "E_AUDIO_EXTRACT_CANCELLED"        // 音频提取被用户取消（warning，中性提示非 error；对齐 E_ASSETS_CANCELLED 模式）
	ErrCodeAudioExtractInvalidParams  = "E_AUDIO_EXTRACT_INVALID_PARAMS"   // 模式/格式/码率参数非法（warning，白名单校验拒绝）
	ErrCodeAudioExtractFailed         = "E_AUDIO_EXTRACT_FAILED"           // ffmpeg 执行失败：文件不存在/损坏/格式不兼容/输出不可写（error，消息含 stderr 尾部摘要）

	// 浏览器访问通道 token 管理域（多 token 管理，2026-10 三期 PR1）：
	// 均为预期拒绝/用户操作错误（warning），前端 error.js WARNING_CODES 同步分流。
	ErrCodeTokenNotFound      = "E_TOKEN_NOT_FOUND"      // 目标 token 记录不存在或已被删除（列表过期，引导刷新）
	ErrCodeTokenNameRequired  = "E_TOKEN_NAME_REQUIRED"  // token 名称（设备/用途标识）为空
	ErrCodeTokenExpiryInvalid = "E_TOKEN_EXPIRY_INVALID" // 有效期早于当前时间（自定义过期档位校验拒绝）

	// 浏览器访问通道 TLS 域（内置 TLS，2026-10 三期 PR2）：
	ErrCodeTLSCertInvalid = "E_TLS_CERT_INVALID" // TLS 证书加载/生成失败：路径无效、文件损坏、过期或证书私钥不配对（error，用户修正配置或删除自签文件后重试）

	// 浏览器访问通道连接管控域（踢出连接，2026-10-23 连接管控任务）：
	// 均为预期拒绝/引导类（warning），前端 error.js WARNING_CODES 同步分流。
	ErrCodeWebServeNotRunning = "E_WEBSERVE_NOT_RUNNING" // 浏览器访问服务未运行，踢出连接不可达（warning；停机/未启用态）
	ErrCodeConnNotFound       = "E_CONNECTION_NOT_FOUND" // 目标连接不存在或已断开（列表过期，引导刷新后重试；warning）
	// ErrCodeTokenRevoked 封禁已撤销令牌被拒（连接管控四期，warning）：撤销即
	// 凭据失效，封禁无对象，引导刷新列表。
	ErrCodeTokenRevoked = "E_TOKEN_REVOKED"

	// 浏览器访问通道 IP 封禁域（连接管控七期手动封禁，warning 均为预期拒绝，
	// 前端 error.js WARNING_CODES 同步分流）：
	// ErrCodeIPBanWhitelisted 封禁白名单/回环 IP 被拒：白名单（含回环豁免收编）
	// 为可信来源语义面，封禁之与豁免矛盾，引导从设置页白名单移除后再封。
	ErrCodeIPBanWhitelisted = "E_IP_BAN_WHITELISTED"
	// ErrCodeIPBanIPRequired 手动封禁的来源 IP 为空（必填校验拒绝，对齐
	// E_TOKEN_NAME_REQUIRED 先例——前端表单已挡，后端防御保留）。
	ErrCodeIPBanIPRequired = "E_IP_BAN_IP_REQUIRED"
	// ErrCodeIPBanCidrInvalid 网段封禁的 CIDR 串非法（解析拒绝，连接管控八期，
	// warning：对齐 E_IP_BAN_IP_REQUIRED 先例——前端表单已挡，后端防御保留）。
	ErrCodeIPBanCidrInvalid = "E_IP_BAN_CIDR_INVALID"
	// ErrCodeIPBanCidrWhitelisted 封禁网段被白名单完全覆盖被拒（连接管控八期，
	// warning）：网段内全部来源均在可信网段豁免中，封禁无任何拒连效果，引导
	// 从设置页白名单移除后再封（对齐 E_IP_BAN_WHITELISTED 语义）。
	ErrCodeIPBanCidrWhitelisted = "E_IP_BAN_CIDR_WHITELISTED"

	// RPC 协议层错误码（serve 浏览器模式 /api/rpc 传输协议错误，非业务域错误，
	// 不走 AppError 包装）。取值唯一来源为本表；server/rpc.go 以别名引用本表
	// 常量，前端 src/transport/rpc.js 按 code 透传、error.js ErrorCode 表按值
	// 同步（2026-09-22 浏览器 transport shim 落地时迁移，兑现 rpc.go 原注释
	// 「待前端 shim 落地时同步常量表」的迁移计划）。
	ErrCodeRPCBadRequest        = "E_RPC_BAD_REQUEST"        // 请求体非法（非 JSON、缺 method）或方法不允许（error）
	ErrCodeRPCMethodNotFound    = "E_RPC_METHOD_NOT_FOUND"   // 请求的方法不存在或未导出（error）
	ErrCodeRPCMethodUnsupported = "E_RPC_METHOD_UNSUPPORTED" // 方法签名形态不受支持，如变参方法（error）
	ErrCodeRPCArgCountMismatch  = "E_RPC_ARG_COUNT_MISMATCH" // 参数个数与方法签名不符（error）
	ErrCodeRPCArgTypeMismatch   = "E_RPC_ARG_TYPE_MISMATCH"  // 参数值无法转换为签名要求的类型（error）
	ErrCodeRPCInternal          = "E_RPC_INTERNAL"           // 非 AppError 的通用内部错误（error）
)
