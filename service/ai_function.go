package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"workbench/model"
	"workbench/util"
)

// 默认超时（分钟），功能项 TimeoutMinutes 为 0 时使用
const aiTaskDefaultTimeoutMinutes = 10

// aiTaskMaxConcurrent 全局并发上限：同时运行的 claude -p 子进程数。
// 单进程常驻 ~150-300MB，3 并发约 ~1GB，兼顾本地资源与 API 限流。
// 先硬编码常量，后续随 schema v2 入配置文件可调。
const aiTaskMaxConcurrent = 3

// aiTaskOutputPreviewSize GetAiTaskState/AiTaskRunResult 返回的输出末尾预览大小（字节）。
// 取 ~4KB：足够展示末尾进展，过 IPC 不构成大对象拷贝；全量经 GetAiTaskOutput 按需读。
const aiTaskOutputPreviewSize = 4 * 1024

// aiTaskOutputDirName 运行期输出文件目录名（相对 data 目录），归档时 os.Rename 移入 aiTaskHistoryDirName。
const aiTaskOutputDirName = "ai_task_output"

// aiTaskHistoryDirName 历史归档目录名（相对 data 目录），存归档后的输出文件。
const aiTaskHistoryDirName = "ai_task_history"

// aiTaskHistoryFileName 历史元数据 JSON 文件名（存 data 目录下）。
const aiTaskHistoryFileName = "ai_task_history.json"

// aiTaskHistoryMaxCount 历史保留条数上限（先到先清理最旧），与 aiTaskHistoryMaxDays 双上限。
const aiTaskHistoryMaxCount = 2000

// aiTaskHistoryMaxDays 历史保留天数上限（按 FinishedAt），与 aiTaskHistoryMaxCount 双上限。
const aiTaskHistoryMaxDays = 90

// aiTaskOutputCleanTTL 定时清理兜底：清理未归档的运行期输出文件（归档接管已 os.Rename 移走不留残）。
const aiTaskOutputCleanTTL = 24 * time.Hour

// AiFunctionService AI 功能服务：功能项配置持久化 + claude headless 子进程执行器。
// 执行模型：每段一次 claude -p 调用（--output-format stream-json 流式回显），
// 多段编排由前端驱动——段完成后拿 session_id，下一段 RunStage 传 resumeSessionID 续会话。
// 并发控制：concurrencySem 限制同时运行的子进程数，超限任务排队等待（queued=true），
// 获取槽位后才创建执行 ctx（超时起算后移，排队等待不侵蚀执行预算）。
type AiFunctionService struct {
	ctx        context.Context
	sinkHolder // 事件出口持有器（ai-task:* 事件推送），构造注入 + serve 模式经 SetEventSink 切换；ctx 另用于任务生命周期
	configPath string
	mu         sync.Mutex
	tasks      map[string]*aiTaskRuntime
	// 全局并发信号量，缓冲 = aiTaskMaxConcurrent
	concurrencySem chan struct{}
	historySvc     *AiTaskHistoryService // P1-2：历史归档服务（输出文件零拷贝接管 + 元数据持久化）

	// 自然语言生成配置草稿的取消面：draftMu 保护当前生成的 cancel 与代次。
	// draftSeq 单调递增作代次标识（函数值不可比较，用代次判断 defer 是否清理本轮）。
	draftMu     sync.Mutex
	draftCancel context.CancelFunc
	draftSeq    uint64
}

// aiTaskRuntime 一个运行中/已完成任务的内部状态
type aiTaskRuntime struct {
	id               string
	functionID       string
	prompt           string
	sessionID        string
	cmd              *exec.Cmd
	ctx              context.Context
	cancel           context.CancelFunc
	running          bool
	canceled         bool
	startedAt        time.Time
	finishedAt       time.Time
	timeoutMin       int
	outputFile       *os.File // 3.3：流式输出文件（data/ai_task_output/<id>.txt），替代 strings.Builder 全量驻留
	outputPath       string   // 输出文件绝对路径，归档时 os.Rename 用
	outputSize       int64    // 累计输出字节数（持锁更新，供展示/上限判断）
	errText          string
	metrics          *model.AiTaskMetrics // result 事件计量（P0-2），nil 表示无计量
	structuredOutput json.RawMessage      // 方案 C：result 事件 structured_output 字段缓存，透传 AiTaskRunResult/AiTaskState
	queued           bool                 // 排队中：等待并发槽位，未起进程（P0-3）
	queuedAt         time.Time            // 入队时间（P0-3），供排队时长展示
	queueCancel      chan struct{}        // 排队取消信号（P0-3）：close 后唤醒 RunStage 的 select
}

// NewAiFunctionService 创建 AI 功能服务
func NewAiFunctionService(ctx context.Context, configPath string) *AiFunctionService {
	dataDir := filepath.Dir(configPath)
	s := &AiFunctionService{
		ctx:            ctx,
		configPath:     configPath,
		tasks:          make(map[string]*aiTaskRuntime),
		concurrencySem: make(chan struct{}, aiTaskMaxConcurrent),
		historySvc:     NewAiTaskHistoryService(dataDir),
	}
	s.SetEventSink(NewWailsEventSink(ctx))
	return s
}

// dataDir 推断 data 目录绝对路径：取 configPath（data/ai_functions.json）的父目录。
// 供输出文件、历史归档定位 data/ai_task_output、data/ai_task_history 等子目录。
func (s *AiFunctionService) dataDir() string {
	return filepath.Dir(s.configPath)
}

// draftRunDir 草稿生成子进程的工作目录：应用数据目录（存在且为目录时使用），
// 否则返回空串继承父进程目录。用户所选 cwd 仅用于收集候选 skill 并已写入 prompt，
// 不作为生成进程 cwd——生成只应产出 JSON，不在用户项目内产生副作用。
func (s *AiFunctionService) draftRunDir() string {
	dir := s.dataDir()
	if dir == "" {
		return ""
	}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return dir
	}
	return ""
}

// outputDir 运行期输出文件目录（data/ai_task_output/），调用方负责 MkdirAll。
func (s *AiFunctionService) outputDir() string {
	return filepath.Join(s.dataDir(), aiTaskOutputDirName)
}

// outputFilePath 单个任务的运行期输出文件绝对路径（data/ai_task_output/<id>.txt）。
func (s *AiFunctionService) outputFilePath(taskID string) string {
	return filepath.Join(s.outputDir(), taskID+".txt")
}

// ensureOutputDir 确保运行期输出目录存在，返回目录路径或错误。
func (s *AiFunctionService) ensureOutputDir() (string, error) {
	dir := s.outputDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建输出目录失败: %w", err)
	}
	return dir, nil
}

// ===== 配置持久化 =====

// LoadAiFunctions 加载功能项配置（schema v2+，加载期自动迁移旧版本）。
// 文件不存在 → 写默认 seed；v1 裸数组 → 包一层并补全字段；
// 字段校验失败 → 备份原文件后回种 seed 或保留合法项，不整体不可用。
// 对外仍返回 []*AiFunction，签名不变（前端 GetAiFunctions 与 wailsjs 无需改动）。
func (s *AiFunctionService) LoadAiFunctions() ([]*model.AiFunction, error) {
	if !util.FileExists(s.configPath) {
		defaults := defaultAiFunctions()
		if err := s.saveConfig(defaults); err != nil {
			return nil, fmt.Errorf("写入默认 AI 功能配置失败: %w", err)
		}
		return defaults, nil
	}
	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		return nil, fmt.Errorf("读取 AI 功能配置失败: %w", err)
	}
	funcs, migrated, err := s.migrateFunctions(raw)
	if err != nil {
		s.backupConfig(raw) // 顶层结构非法：备份后回种 seed
		defaults := defaultAiFunctions()
		if saveErr := s.saveConfig(defaults); saveErr != nil {
			return nil, fmt.Errorf("配置损坏回种失败（备份已生成）: %w", saveErr)
		}
		return defaults, nil
	}
	valid, invalidIDs := validateFunctions(funcs)
	if len(invalidIDs) > 0 {
		s.backupConfig(raw)
		if len(valid) == 0 {
			defaults := defaultAiFunctions()
			if saveErr := s.saveConfig(defaults); saveErr != nil {
				return nil, fmt.Errorf("配置全部非法回种失败（备份已生成）: %w", saveErr)
			}
			return defaults, nil
		}
		funcs = valid
	}
	if len(funcs) == 0 { // 空配置（如 v1 空数组 []）自愈回种
		defaults := defaultAiFunctions()
		if err := s.saveConfig(defaults); err != nil {
			return nil, fmt.Errorf("写入默认 AI 功能配置失败: %w", err)
		}
		return defaults, nil
	}
	// 合并 epic 新增内置 skill（commit-message/code-review）：老用户配置缺这两项时补齐，
	// 不回种用户删过的旧 skill、不覆盖用户自定义同 id 项。seedMerged 触发落盘下次直读。
	funcs, seedMerged := mergeMissingSeedSkills(funcs)
	if migrated || len(invalidIDs) > 0 || seedMerged { // 迁移/剔除/seed 合并后落盘新结构，下次加载直读 v2
		if err := s.saveConfig(funcs); err != nil {
			return nil, fmt.Errorf("迁移后配置落盘失败: %w", err)
		}
	}
	return funcs, nil
}

// SaveAiFunctions 保存功能项配置（schema v2 结构）。签名不变，前端与 wailsjs 无需改动。
func (s *AiFunctionService) SaveAiFunctions(funcs []*model.AiFunction) error {
	return s.saveConfig(funcs)
}

// ExistingFunctionIDsReadOnly 只读解析本机功能项 ID（自然语言生成草稿避让重名用）。
//
// 严格只读：不调用 LoadAiFunctions（该方法在迁移/seed 合并/损坏回种时会写配置文件），
// 以保证「生成不落盘」。配置文件不存在时返回内置默认项 ID（同样不写盘）；读取或
// 解析失败按空清单降级（生成不受阻）。
func (s *AiFunctionService) ExistingFunctionIDsReadOnly() []string {
	if !util.FileExists(s.configPath) {
		defaults := defaultAiFunctions()
		ids := make([]string, 0, len(defaults))
		for _, fn := range defaults {
			if fn != nil && strings.TrimSpace(fn.ID) != "" {
				ids = append(ids, strings.TrimSpace(fn.ID))
			}
		}
		return ids
	}
	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		Logger().Warn("read ai function config for draft ids failed", "err", err)
		return nil
	}
	funcs, _, err := s.migrateFunctions(raw)
	if err != nil {
		Logger().Warn("parse ai function config for draft ids failed", "err", err)
		return nil
	}
	ids := make([]string, 0, len(funcs))
	for _, fn := range funcs {
		if fn != nil && strings.TrimSpace(fn.ID) != "" {
			ids = append(ids, strings.TrimSpace(fn.ID))
		}
	}
	return ids
}

// saveConfig 以 schema v2 结构 {schemaVersion, functions} 落盘。
func (s *AiFunctionService) saveConfig(funcs []*model.AiFunction) error {
	return util.SaveJSON(s.configPath, model.AiFunctionsConfig{
		SchemaVersion: model.CurrentSchemaVersion,
		Functions:     funcs,
	})
}

// ExportAiFunctions 导出当前全部功能项为 schema v2 JSON 文本。
// 返回 {schemaVersion, functions} 序列化结果，与落盘格式一致，供前端用 Wails SaveFileDialog 选路径写文件；
// 后端不耦合用户目录。env 的 $ENV: 引用与 MCP headers 原样导出，前端导出前提示用户确认共享范围。
func (s *AiFunctionService) ExportAiFunctions() (string, error) {
	funcs, err := s.LoadAiFunctions()
	if err != nil {
		return "", fmt.Errorf("读取当前 AI 功能配置失败: %w", err)
	}
	data, err := json.MarshalIndent(model.AiFunctionsConfig{
		SchemaVersion: model.CurrentSchemaVersion,
		Functions:     funcs,
	}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化导出配置失败: %w", err)
	}
	return string(data), nil
}

// ImportAiFunctions 解析外部 JSON 配置并生成导入预览，不落盘。
// 复用 migrateFunctions 迁移补全（v1 数组/v2 对象均支持）+ validateFunctions 校验非法项，
// 与本机已加载功能项按 id 比对：本机无 → New，本机有 → Conflict，校验失败 → Invalid。
// 前端展示预览、用户决策冲突策略后，调既有 SaveAiFunctions 合并落盘。
// 非合法 JSON 或顶层结构非法走 migrateFunctions 错误返回，前端提示不落盘。
func (s *AiFunctionService) ImportAiFunctions(jsonText string) (*model.ImportPreview, error) {
	funcs, _, err := s.migrateFunctions([]byte(jsonText))
	if err != nil {
		return nil, fmt.Errorf("解析导入配置失败: %w", err)
	}
	valid, invalidIDs := validateFunctions(funcs)

	current, err := s.LoadAiFunctions()
	if err != nil {
		return nil, fmt.Errorf("读取本机 AI 功能配置失败: %w", err)
	}
	currentIDs := make(map[string]struct{}, len(current))
	for _, fn := range current {
		if fn != nil {
			currentIDs[fn.ID] = struct{}{}
		}
	}

	preview := &model.ImportPreview{Invalid: invalidIDs}
	for _, fn := range valid {
		if fn == nil {
			continue
		}
		if _, exists := currentIDs[fn.ID]; exists {
			preview.Conflict = append(preview.Conflict, fn)
		} else {
			preview.New = append(preview.New, fn)
		}
	}
	return preview, nil
}

// ===== 自然语言生成配置草稿 =====

// aiFunctionDraftTimeoutMinutes 自然语言生成配置的超时（分钟）。
// 生成 prompt 与输出 schema 固定、无多轮编排，2 分钟足够；超时返回可读错误。
const aiFunctionDraftTimeoutMinutes = 2

// aiFunctionDraftDisallowedTools 生成进程禁用的工具（写文件/执行命令类）。
// 与 default 权限模式双保险：生成只允许读取上下文并产出结构化 JSON，绝不落地文件
// 或执行命令（对齐 chat_service.go 的 --disallowedTools 先例）。
const aiFunctionDraftDisallowedTools = "Write,Edit,MultiEdit,NotebookEdit,Bash,BashOutput,KillBash,KillShell"

// 生成进程诊断输出（stderr 合并流里的非 JSON 行）截断口径：
// 单行 500 字符、最多保留 20 行、汇总后 2000 字符，防异常进程刷屏撑爆错误信息。
const (
	draftDiagLineMaxRunes  = 500
	draftDiagMaxLines      = 20
	draftDiagTotalMaxRunes = 2000
)

// aiFunctionDraftPromptFieldMaxRunes prompt 中外部 skill 元数据单字段最大长度，
// 防超长内容挤占 prompt 预算或夹带换行破坏规则段落结构。
const aiFunctionDraftPromptFieldMaxRunes = 500

// draftClaudeExec 草稿生成的 claude 执行函数（可注入，测试替换避免依赖真机 claude）。
// 第二参数为生成进程工作目录（应用数据目录，见 draftRunDir），不是用户所选 cwd。
var draftClaudeExec = runDraftClaudeProcess

// aiFunctionDraftSchema 生成草稿的结构化输出 schema（代码内固定，不允许用户修改）。
// 常规字段必填；高级字段（env/mcp/addDirs/followUps/outputSchema/pinned）声明为
// 可选，prompt 约束仅在需求明确提及时产出，避免模型凭空编造。
const aiFunctionDraftSchema = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "id": {"type": "string", "description": "小写英文/数字/短横线组成的功能唯一标识，如 weekly-report"},
    "name": {"type": "string", "description": "功能名称（中文，简短）"},
    "description": {"type": "string", "description": "功能描述（中文一句话）"},
    "icon": {"type": "string", "description": "Element Plus 图标组件名，如 MagicStick"},
    "command": {"type": "string", "description": "斜杠命令（含命名空间，如 /ab-weekly-report）；纯 prompt 功能填空串"},
    "cwd": {"type": "string", "description": "工作目录；纯 prompt 功能可填空串"},
    "tags": {"type": "array", "items": {"type": "string"}, "description": "业务域标签"},
    "params": {
      "type": "object",
      "properties": {
        "type": {"type": "string", "enum": ["none", "file", "form", "text"]},
        "label": {"type": "string"},
        "startDir": {"type": "string"},
        "extensions": {"type": "array", "items": {"type": "string"}},
        "promptTemplate": {"type": "string"},
        "fields": {
          "type": "array",
          "items": {
            "type": "object",
            "properties": {
              "key": {"type": "string"},
              "label": {"type": "string"},
              "type": {"type": "string", "enum": ["text", "datetime", "number"]},
              "placeholder": {"type": "string"},
              "required": {"type": "boolean"}
            },
            "required": ["key", "label", "type"]
          }
        },
        "textFieldKey": {"type": "string"}
      },
      "required": ["type"]
    },
    "completion": {"type": "string", "enum": ["none", "open_dir", "preview", "copy"]},
    "timeoutMinutes": {"type": "integer", "minimum": 1, "maximum": 120},
    "permissionMode": {"type": "string", "enum": ["bypassPermissions", "acceptEdits", "default", "plan"]},
    "env": {"type": "object", "additionalProperties": {"type": "string"}},
    "mcp": {"type": "object"},
    "addDirs": {"type": "array", "items": {"type": "string"}},
    "followUps": {"type": "array", "items": {"type": "object"}},
    "outputSchema": {"type": "object"},
    "pinned": {"type": "boolean"}
  },
  "required": ["id", "name", "description", "icon", "command", "cwd", "tags", "params", "completion", "timeoutMinutes", "permissionMode"]
}`

// aiFunctionDraftPayload 生成结果的结构化输出解析目标（字段与 aiFunctionDraftSchema 对应）。
type aiFunctionDraftPayload struct {
	ID             string             `json:"id"`
	Name           string             `json:"name"`
	Description    string             `json:"description"`
	Icon           string             `json:"icon"`
	Command        string             `json:"command"`
	Cwd            string             `json:"cwd"`
	Tags           []string           `json:"tags"`
	Params         *model.AiParamSpec `json:"params"`
	Completion     string             `json:"completion"`
	TimeoutMinutes int                `json:"timeoutMinutes"`
	PermissionMode string             `json:"permissionMode"`
	Env            map[string]string  `json:"env"`
	Mcp            *model.AiMcpConfig `json:"mcp"`
	AddDirs        []string           `json:"addDirs"`
	FollowUps      []model.AiFollowUp `json:"followUps"`
	OutputSchema   json.RawMessage    `json:"outputSchema"`
	Pinned         bool               `json:"pinned"`
}

// GenerateAiFunctionDraft 依自然语言需求同步生成一条 AI 功能配置草稿。
//
// 独立生成链路：临时固定 OutputSchema + default 权限模式（禁用写/命令类工具）+ 2 分钟
// 超时，复用 claudeCommandResolver/buildClaudeArgs/parseStreamLine，同步等待进程结束并取
// structured_output。不注册任务、不发 ai-task:* 事件、不进历史（生成非业务运行）。
// 并发受全局 concurrencySem 约束（拿到槽位后才起算超时）；同一时刻仅保留一个生成，
// 重入会取消上一轮。生成后做静态校验与 ID 避让，不试跑。
func (s *AiFunctionService) GenerateAiFunctionDraft(req *model.AiFunctionDraftRequest) (*model.AiFunctionDraftResult, error) {
	if req == nil {
		return nil, fmt.Errorf("生成请求不能为空")
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		return nil, fmt.Errorf("需求描述不能为空")
	}
	cwd := strings.TrimSpace(req.Cwd)
	if cwd != "" {
		if st, err := os.Stat(cwd); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("工作目录不存在: %s（可能已被移动或删除，请重新选择）", cwd)
		}
	}

	prompt := buildAiFunctionDraftPrompt(description, cwd, req.SkillCommand, req.Skills, req.ExistingIDs)

	parent := s.ctx
	if parent == nil {
		parent = context.Background()
	}
	// 基础 ctx 只承载取消（注册到 draftCancel，排队阶段也可取消）；超时在拿到并发
	// 槽位后再起算，与 RunStage 对齐——排队等待不侵蚀生成预算。
	baseCtx, cancelBase := context.WithCancel(parent)
	defer cancelBase()

	// 注册本轮取消面并取代上一轮：前端关闭/重开弹窗重试时，旧调用不再滞留。
	s.draftMu.Lock()
	seq := s.draftSeq + 1
	s.draftSeq = seq
	if s.draftCancel != nil {
		s.draftCancel()
	}
	s.draftCancel = cancelBase
	s.draftMu.Unlock()
	defer func() {
		s.draftMu.Lock()
		if s.draftSeq == seq {
			s.draftCancel = nil
		}
		s.draftMu.Unlock()
	}()

	// 复用全局并发信号量控制同时运行的 claude 子进程数；取消（含用户取消）可中断排队。
	if s.concurrencySem != nil {
		select {
		case s.concurrencySem <- struct{}{}:
			defer func() { <-s.concurrencySem }()
		case <-baseCtx.Done():
			return nil, draftContextError(baseCtx)
		}
	}

	// 获取槽位后才起算超时（RunStage 同口径，排队时间不计入生成预算）。
	ctx, cancelTimeout := context.WithTimeout(baseCtx, aiFunctionDraftTimeoutMinutes*time.Minute)
	defer cancelTimeout()

	// 生成进程的工作目录固定为应用数据目录（非用户所选 cwd）：用户目录只用于
	// 收集候选 skill（已写入 prompt），避免生成模型在用户项目内落地文件。
	structured, resultErr, err := draftClaudeExec(ctx, s.draftRunDir(), prompt)
	// 取消/超时优先（进程被杀会让 err 变为信号错误，掩盖真实原因）。
	if ctxErr := draftContextError(ctx); ctxErr != nil {
		return nil, ctxErr
	}
	// claude 常在失败时同时给出 result 事件错误与非 0 退出码（如未登录）：
	// result 事件的错误文案更可读，优先于 exit status。
	if resultErr != "" {
		return nil, fmt.Errorf("生成失败：%s", resultErr)
	}
	if err != nil {
		return nil, fmt.Errorf("生成失败: %w", err)
	}
	trimmed := bytes.TrimSpace(structured)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil, fmt.Errorf("生成结果为空（模型未返回结构化输出）")
	}
	var payload aiFunctionDraftPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, fmt.Errorf("解析生成结果失败: %w", err)
	}
	return buildAiFunctionDraftResult(&payload, req)
}

// CancelAiFunctionDraft 取消进行中的自然语言生成，返回是否确有生成被取消。
// 仅触发 ctx 取消（claude 子进程由 exec.CommandContext 终止），清理由生成调用方负责。
func (s *AiFunctionService) CancelAiFunctionDraft() bool {
	s.draftMu.Lock()
	cancel := s.draftCancel
	s.draftMu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// draftContextError 将生成 ctx 的取消/超时态翻译为可读错误；ctx 正常返回 nil。
func draftContextError(ctx context.Context) error {
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return fmt.Errorf("生成超时（上限 %d 分钟）", aiFunctionDraftTimeoutMinutes)
	case context.Canceled:
		return fmt.Errorf("生成已取消")
	default:
		return nil
	}
}

// buildAiFunctionDraftPrompt 组装生成草稿的 prompt（纯函数，便于单测）。
// 携带需求、工作目录、指定 skill、候选 skill 清单与已有 ID，并内嵌生成规则。
func buildAiFunctionDraftPrompt(description, cwd, skillCommand string, skills []*model.SkillDescriptor, existingIDs []string) string {
	var sb strings.Builder
	sb.WriteString("你是 WorkBench 的 AI 功能配置生成助手。请根据用户需求，生成一条可直接运行的 AI 功能配置草稿。\n\n")
	sb.WriteString("## 用户需求\n")
	sb.WriteString(description)
	sb.WriteString("\n\n## 上下文\n")
	if cwd == "" {
		sb.WriteString("- 工作目录：未指定\n")
	} else {
		sb.WriteString("- 工作目录：" + sanitizePromptField(cwd, aiFunctionDraftPromptFieldMaxRunes) + "\n")
	}
	if strings.TrimSpace(skillCommand) == "" {
		sb.WriteString("- 用户指定 skill：未指定\n")
	} else {
		sb.WriteString("- 用户指定 skill（必须使用）：" + sanitizePromptField(skillCommand, aiFunctionDraftPromptFieldMaxRunes) + "\n")
	}

	sb.WriteString("\n## 可用 skill 候选（来自全局发现与所选目录）\n")
	wrote := false
	for _, sd := range skills {
		if sd == nil {
			continue
		}
		// 外部元数据先压成单行并截断，防换行/超长内容破坏 prompt 段落结构（注入面）。
		command := sanitizePromptField(sd.Command, aiFunctionDraftPromptFieldMaxRunes)
		if command == "" {
			continue
		}
		wrote = true
		sb.WriteString("- command: " + command)
		sb.WriteString(" | cwd: " + emptyAsDash(sanitizePromptField(sd.Cwd, aiFunctionDraftPromptFieldMaxRunes)))
		sb.WriteString(" | source: " + emptyAsDash(sanitizePromptField(sd.Source, aiFunctionDraftPromptFieldMaxRunes)))
		if name := sanitizePromptField(sd.Name, aiFunctionDraftPromptFieldMaxRunes); name != "" {
			sb.WriteString(" | name: " + name)
		}
		if desc := sanitizePromptField(sd.Description, aiFunctionDraftPromptFieldMaxRunes); desc != "" {
			sb.WriteString(" | description: " + desc)
		}
		sb.WriteString("\n")
	}
	if !wrote {
		sb.WriteString("（无）\n")
	}

	sb.WriteString("\n## 已有功能 ID（新 ID 不得重复）\n")
	ids := make([]string, 0, len(existingIDs))
	for _, id := range existingIDs {
		if v := sanitizePromptField(id, aiFunctionDraftPromptFieldMaxRunes); v != "" {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		sb.WriteString("（无）\n")
	} else {
		sb.WriteString(strings.Join(ids, ", "))
		sb.WriteString("\n")
	}

	sb.WriteString(`
## 生成规则
1. 用户指定 skill 时，必须使用该 skill 的 command 与 cwd。
2. 否则若存在语义匹配的 skill，优先包装该 skill：command 取候选清单中的 command（含命名空间），cwd 取该 skill 的 cwd。
3. 未命中合适 skill 时生成纯 prompt 功能：command 留空，params.type=form 且 params.promptTemplate 写入完整的多行指令，params.fields 定义所需输入字段。
4. 常规字段全部生成：id（小写英文/数字/短横线，如 weekly-report）、name、description、icon（Element Plus 图标名）、tags、params、completion、timeoutMinutes、permissionMode（默认 bypassPermissions）。
5. 高级字段（env、mcp、addDirs、followUps、outputSchema、pinned）仅当用户需求明确提及时生成，否则省略或留空。
6. id 必须避开已有功能 ID；生成结果必须能直接通过功能项校验（id/name 非空，command 与 promptTemplate 至少一个非空）。
7. 若 command 非空且 params.type 不为 none，则 params.promptTemplate 必须以该 command 开头（至少包含该 command）；运行期有模板时只渲染模板、不会自动拼接 command，模板漏写命令会导致 skill 不被调用。form 类型必须提供非空 promptTemplate。
`)
	return sb.String()
}

// buildAiFunctionDraftResult 将模型输出规范化为草稿并做静态校验（纯函数，便于单测）。
//   - 用户指定 skill 优先（未命中候选仍以用户选择为准，写入警告）；
//   - 模型自选 command 未命中候选写警告（不阻断），命中则补全 cwd；
//   - ID 规范化 + 与已有 ID 冲突时自动加 -2/-3 后缀（写警告）；
//   - 字段缺失回退默认值；最终须通过 validateFunctions。
func buildAiFunctionDraftResult(payload *aiFunctionDraftPayload, req *model.AiFunctionDraftRequest) (*model.AiFunctionDraftResult, error) {
	if payload == nil {
		return nil, fmt.Errorf("生成结果为空")
	}
	warnings := make([]string, 0)

	rawID := strings.TrimSpace(payload.ID)
	fn := &model.AiFunction{
		ID:             normalizeDraftID(rawID),
		Name:           strings.TrimSpace(payload.Name),
		Description:    strings.TrimSpace(payload.Description),
		Icon:           strings.TrimSpace(payload.Icon),
		Command:        strings.TrimSpace(payload.Command),
		Cwd:            strings.TrimSpace(payload.Cwd),
		Tags:           normalizeDraftStrings(payload.Tags),
		Params:         payload.Params,
		Completion:     strings.TrimSpace(payload.Completion),
		TimeoutMinutes: payload.TimeoutMinutes,
		PermissionMode: strings.TrimSpace(payload.PermissionMode),
		Env:            payload.Env,
		Mcp:            payload.Mcp,
		AddDirs:        normalizeDraftStrings(payload.AddDirs),
		FollowUps:      payload.FollowUps,
		Pinned:         payload.Pinned,
	}
	if rawID != "" && rawID != fn.ID {
		warnings = append(warnings, fmt.Sprintf("ID %q 含非法字符，已规范化为 %q", rawID, fn.ID))
	}
	// 高级字段 outputSchema 仅在模型明确给出对象时保留；"null" 语义按未提供处理。
	if outputSchema := bytes.TrimSpace(payload.OutputSchema); len(outputSchema) > 0 && string(outputSchema) != "null" {
		fn.OutputSchema = payload.OutputSchema
	}

	// skill 绑定：用户指定 > 模型自选匹配 > 纯 prompt。
	specified := strings.TrimSpace(req.SkillCommand)
	switch {
	case specified != "":
		cand := findSkillByCommand(req.Skills, specified)
		if cand == nil {
			if fn.Command != "" && fn.Command != specified {
				warnings = append(warnings, fmt.Sprintf("指定的 skill %q 不在候选清单中，已忽略模型给出的命令 %q", specified, fn.Command))
			} else {
				warnings = append(warnings, fmt.Sprintf("指定的 skill %q 不在候选清单中（可能已被删除），已按该命令生成", specified))
			}
			fn.Command = specified
		} else {
			if fn.Command != "" && fn.Command != cand.Command {
				warnings = append(warnings, fmt.Sprintf("模型判断所选 skill 与需求不完全匹配（曾建议 %q），已按你的选择使用 %q", fn.Command, cand.Command))
			} else if fn.Command == "" {
				warnings = append(warnings, fmt.Sprintf("模型未选择 skill，已按你的选择使用 %q", cand.Command))
			}
			fn.Command = cand.Command
			fn.Cwd = cand.Cwd
		}
	case fn.Command != "":
		cand := findSkillByCommand(req.Skills, fn.Command)
		if cand == nil {
			warnings = append(warnings, fmt.Sprintf("命令 %q 不在 skill 候选清单中，请确认 skill 是否可用", fn.Command))
		} else if fn.Cwd == "" {
			fn.Cwd = cand.Cwd
		}
	}
	if fn.Cwd == "" {
		fn.Cwd = strings.TrimSpace(req.Cwd)
	}

	// 参数规格归一：type 缺失时按有无模板推断，避免 form 缺 Type 时运行期行为漂移。
	if fn.Params != nil {
		fn.Params.Type = strings.TrimSpace(fn.Params.Type)
		fn.Params.Label = strings.TrimSpace(fn.Params.Label)
		fn.Params.PromptTemplate = strings.TrimSpace(fn.Params.PromptTemplate)
		fn.Params.TextFieldKey = strings.TrimSpace(fn.Params.TextFieldKey)
		if fn.Params.Type == "" {
			if fn.Params.PromptTemplate != "" {
				fn.Params.Type = "form"
			} else {
				fn.Params.Type = "none"
			}
		}
		switch fn.Params.Type {
		case "none", "file", "text", "form":
			// 合法枚举
		default:
			warnings = append(warnings, fmt.Sprintf("未知参数类型 %q，已回退为 none", fn.Params.Type))
			fn.Params.Type = "none"
		}

		// form 运行期硬性要求 PromptTemplate（BuildStagePrompt form 分支缺模板直接报错）；
		// 有命令时降级为 none（仍可执行 skill），无命令则交给下方「命令与模板均空」阻断。
		// file/text 无模板时 BuildStagePrompt 会把参数拼到 command 尾部，仍可正常运行，
		// 故不强制模板（避免把可运行的文件/文本输入功能误降级）。
		if fn.Params.Type == "form" && fn.Params.PromptTemplate == "" && fn.Command != "" {
			warnings = append(warnings, "form 类型缺少 promptTemplate，已降级为 none（仅执行命令，不注入表单参数）")
			fn.Params.Type = "none"
		}

		// skill + 参数模板一致性：模板非空时 BuildStagePrompt 只渲染模板，不会自动
		// 拼接 command；模板漏写命令会导致「配置写着 skill、运行时不调用」。
		// 等价方案取「模板前自动补 command + 空格」：既保证命令位于 prompt 开头被
		// claude 按斜杠命令解析，又最小侵入保留用户指令与占位符。
		if fn.Command != "" && fn.Params.PromptTemplate != "" &&
			!strings.Contains(fn.Params.PromptTemplate, fn.Command) {
			fn.Params.PromptTemplate = fn.Command + " " + fn.Params.PromptTemplate
			warnings = append(warnings, fmt.Sprintf("prompt 模板未包含命令 %q，已自动补到模板开头（否则运行期不会调用该 skill）", fn.Command))
		}
	}

	switch fn.Completion {
	case "":
		fn.Completion = "none"
	case "none", "open_dir", "preview", "copy":
		// 合法枚举，保持
	default:
		warnings = append(warnings, fmt.Sprintf("未知完成动作 %q，已回退为 none", fn.Completion))
		fn.Completion = "none"
	}

	// 权限模式枚举兜底（与 completion 同口径）：非法值回退默认并告警。
	switch fn.PermissionMode {
	case "":
		fn.PermissionMode = "bypassPermissions"
	case "bypassPermissions", "acceptEdits", "default", "plan":
		// 合法枚举，保持
	default:
		warnings = append(warnings, fmt.Sprintf("未知权限模式 %q，已回退为 bypassPermissions", fn.PermissionMode))
		fn.PermissionMode = "bypassPermissions"
	}
	if fn.TimeoutMinutes <= 0 {
		fn.TimeoutMinutes = aiTaskDefaultTimeoutMinutes
	} else if fn.TimeoutMinutes > 120 {
		fn.TimeoutMinutes = 120
	}
	if fn.Icon == "" {
		fn.Icon = "MagicStick"
	}
	warnings = append(warnings, draftAdvancedFieldWarnings(fn)...)

	// 静态校验（不试跑）：阻断项给出具体原因，其余交 validateFunctions 兜底。
	if fn.ID == "" {
		return nil, fmt.Errorf("生成结果缺少合法的功能 ID")
	}
	if fn.Name == "" {
		return nil, fmt.Errorf("生成结果缺少功能名称")
	}
	hasCommand := fn.Command != ""
	hasTemplate := fn.Params != nil && fn.Params.PromptTemplate != ""
	if !hasCommand && !hasTemplate {
		return nil, fmt.Errorf("生成结果既没有命令也没有 prompt 模板，无法运行")
	}
	if valid, invalidIDs := validateFunctions([]*model.AiFunction{fn}); len(invalidIDs) > 0 || len(valid) != 1 {
		return nil, fmt.Errorf("生成结果未通过功能项校验")
	}

	// ID 与已有项冲突时自动加后缀（-2/-3…），前端预览提示。
	existing := make(map[string]bool, len(req.ExistingIDs))
	for _, id := range req.ExistingIDs {
		if id = strings.TrimSpace(id); id != "" {
			existing[id] = true
		}
	}
	originalID := fn.ID
	renamed := false
	if existing[fn.ID] {
		for i := 2; i <= 99; i++ {
			candidate := fmt.Sprintf("%s-%d", originalID, i)
			if !existing[candidate] {
				fn.ID = candidate
				renamed = true
				break
			}
		}
		if !renamed {
			return nil, fmt.Errorf("功能 ID %q 与已有项冲突，且自动重命名失败（同前缀项过多）", originalID)
		}
		warnings = append(warnings, fmt.Sprintf("ID %q 已存在，已自动重命名为 %q", originalID, fn.ID))
	}

	result := &model.AiFunctionDraftResult{
		Draft:    fn,
		Warnings: warnings,
		Renamed:  renamed,
	}
	if renamed {
		result.OriginalID = originalID
	}
	return result, nil
}

// draftAdvancedFieldWarnings 高级字段非空时提示用户逐项确认。
// 生成侧对这些字段取保守策略（仅需求明确提及时产出），非空即提示复核，避免
// 用户直接保存未经确认的 env/mcp/目录等副作用配置。
func draftAdvancedFieldWarnings(fn *model.AiFunction) []string {
	if fn == nil {
		return nil
	}
	var warnings []string
	if len(fn.Env) > 0 {
		warnings = append(warnings, "已生成环境变量 env，请确认变量名与取值（$ENV: 引用运行时从宿主环境读取）")
	}
	if fn.Mcp != nil && len(fn.Mcp.Servers) > 0 {
		warnings = append(warnings, "已生成 MCP 配置，请确认服务地址、命令与参数")
	}
	if len(fn.AddDirs) > 0 {
		warnings = append(warnings, "已生成附加目录 addDirs，请确认目录存在且可访问")
	}
	if len(fn.FollowUps) > 0 {
		warnings = append(warnings, "已生成后续段 followUps，请确认段 ID、标签与提示词")
	}
	if len(fn.OutputSchema) > 0 {
		warnings = append(warnings, "已生成输出 schema outputSchema，请确认字段结构与前端消费能力匹配")
	}
	return warnings
}

// sanitizePromptField 将外部元数据压成单行并截断：空白（含换行/制表符）折叠为
// 单个空格，超长按 rune 截断（UTF-8 安全）。用于拼接 skill 元数据进 prompt，
// 防止换行破坏规则段落结构或超长内容挤占 prompt 预算（注入面防护）。
func sanitizePromptField(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	if maxRunes <= 0 {
		return s
	}
	return truncateRunes(s, maxRunes)
}

// runDraftClaudeProcess 拉起一次 claude 同步生成，解析 result 事件的 structured_output。
// 不写任务输出文件、不发事件；stdout/stderr 合并，逐行读到进程结束。
//
// 安全加固：生成进程以 plan 权限模式运行并显式禁用写文件/命令执行类工具，
// 确保只产出结构化 JSON；工作目录取应用数据目录（runDir），不使用用户所选 cwd。
// draftClaudeArgs 组装草稿生成进程的 claude 参数（纯函数，便于单测钉住安全加固项）。
// 使用 default 权限模式（非 bypassPermissions，集成测试已验证该模式与 --json-schema
// 组合可用）+ 显式禁用写文件/命令执行工具，确保生成只产出结构化 JSON。
func draftClaudeArgs() []string {
	tempFn := &model.AiFunction{
		ID:             "ai-function-draft",
		PermissionMode: "default",
		TimeoutMinutes: aiFunctionDraftTimeoutMinutes,
		OutputSchema:   json.RawMessage(aiFunctionDraftSchema),
	}
	args := buildClaudeArgs(tempFn, "")
	// 双保险：default 模式下写/命令类工具无审批放行，再由 disallowedTools 显式禁用。
	args = append(args, "--disallowedTools", aiFunctionDraftDisallowedTools)
	return args
}

func runDraftClaudeProcess(ctx context.Context, runDir, prompt string) (json.RawMessage, string, error) {
	name, prefixArgs := claudeCommandResolver()
	args := append(prefixArgs, draftClaudeArgs()...)
	cmd := exec.CommandContext(ctx, name, args...)
	// ctx 取消/超时整树终止：CommandContext 默认只 Kill 根进程，claude 可能 spawn
	// MCP 等子进程，不整树杀会留孤儿（对齐 chat_service.go 的 cmd.Cancel 先例）。
	cmd.Cancel = func() error {
		killProcessTree(cmd)
		return nil
	}
	if runDir != "" {
		cmd.Dir = runDir
	}
	util.HideCommandWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", fmt.Errorf("创建输出管道失败: %w", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = stdout.Close()
		return nil, "", fmt.Errorf("创建输入管道失败: %w", err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		// 启动失败：显式关闭两端管道，避免读端句柄泄漏。
		_ = stdout.Close()
		_ = stdin.Close()
		return nil, "", fmt.Errorf("启动 claude 失败（请确认已安装并在 PATH 中）: %w", err)
	}
	// prompt 走 stdin 后立即关闭（claude -p 裸参数），与 RunStage 同口径。
	go func() {
		_, _ = io.WriteString(stdin, prompt)
		_ = stdin.Close()
	}()

	var structured json.RawMessage
	var resultErr string
	// diag 保留 stderr 合并流里无法解析为 JSON 的诊断行末尾（claude 早退/参数错误时
	// 往往只在这里留下原因），进程异常退出时随错误返回，避免只看到 "exit status 1"。
	// 单行截断 + 行数上限：异常进程刷屏时不让诊断信息膨胀。
	diag := make([]string, 0, 4)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024) // 单行上限 4MB（长 JSON 事件）
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		_, isResult, _, _, out, rerr, _ := parseStreamLine(line)
		if !isResult {
			// JSON 事件流恒以 '{' 开头；其余为 claude stderr 诊断文本。
			if trimmed != "" && !strings.HasPrefix(trimmed, "{") {
				diag = append(diag, truncateRunes(trimmed, draftDiagLineMaxRunes))
				if len(diag) > draftDiagMaxLines {
					diag = diag[len(diag)-draftDiagMaxLines:]
				}
			}
			continue
		}
		if len(out) > 0 {
			structured = out
		}
		if rerr != "" {
			resultErr = rerr
		}
	}
	// 扫描中止（单行超 bufio 上限 / 管道读错）时进程可能仍阻塞在写端，
	// 直接 Wait 会永久阻塞；先整树终止再等待，并返回可读错误而非静默走到超时。
	if scanErr := scanner.Err(); scanErr != nil {
		killProcessTree(cmd)
		_ = cmd.Wait()
		return structured, resultErr, fmt.Errorf("读取 claude 输出失败（单行超过 4MB 上限或管道中断）: %w", scanErr)
	}
	waitErr := cmd.Wait()
	if waitErr != nil && len(diag) > 0 {
		return structured, resultErr, fmt.Errorf("%w（诊断输出末尾: %s）",
			waitErr, truncateRunes(strings.Join(diag, " | "), draftDiagTotalMaxRunes))
	}
	return structured, resultErr, waitErr
}

// normalizeDraftID 将 ID 规范化为小写英文/数字/短横线（生成结果容错，非唯一性判定源）。
func normalizeDraftID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	var sb strings.Builder
	lastDash := false
	for _, r := range id {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if sb.Len() > 0 && !lastDash {
				sb.WriteRune('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(sb.String(), "-")
}

// normalizeDraftStrings 去空白、滤空项；全空返回 nil（贴合 omitempty 语义）。
func normalizeDraftStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// findSkillByCommand 按命令（含命名空间）在候选清单中查找 skill，未命中返回 nil。
func findSkillByCommand(skills []*model.SkillDescriptor, command string) *model.SkillDescriptor {
	command = strings.TrimSpace(command)
	if command == "" {
		return nil
	}
	for _, sd := range skills {
		if sd == nil {
			continue
		}
		if strings.TrimSpace(sd.Command) == command {
			return sd
		}
	}
	return nil
}

// emptyAsDash prompt 展示用：空串以 '-' 占位，保持清单行结构可读。
func emptyAsDash(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return "-"
	}
	return s
}

// migrateFunctions 解析配置原始字节并迁移到当前版本，返回 (功能项, 是否需落盘, 错误)。
// v1 顶层裸数组 → 包一层并补全字段；v2+ 对象 → 补全缺失字段。版本演进在此追加分支。
func (s *AiFunctionService) migrateFunctions(raw []byte) (funcs []*model.AiFunction, migrated bool, err error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, true, nil // 空内容走自愈回种
	}
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(raw, &funcs); err != nil {
			return nil, false, fmt.Errorf("解析 v1 配置数组失败: %w", err)
		}
		migrated = true
		for _, fn := range funcs {
			migrateFunction(fn)
		}
	case '{':
		var cfg model.AiFunctionsConfig
		if err := json.Unmarshal(raw, &cfg); err != nil {
			return nil, false, fmt.Errorf("解析配置对象失败: %w", err)
		}
		funcs = cfg.Functions
		for _, fn := range funcs {
			if migrateFunction(fn) {
				migrated = true
			}
		}
	default:
		return nil, false, fmt.Errorf("配置顶层既非数组也非对象")
	}
	return funcs, migrated, nil
}

// migrateFunction 补全单个功能项缺失字段到当前版本，返回是否发生补全。
// Tags/Pinned 为 omitempty 零值即合法（nil/false），运行时按空处理，无需显式赋值。
func migrateFunction(fn *model.AiFunction) bool {
	if fn == nil {
		return false
	}
	changed := false
	if fn.PermissionMode == "" {
		fn.PermissionMode = "bypassPermissions"
		changed = true
	}
	if fn.TimeoutMinutes <= 0 {
		fn.TimeoutMinutes = aiTaskDefaultTimeoutMinutes
		changed = true
	}
	if fn.Completion == "" {
		fn.Completion = "none"
		changed = true
	}
	return changed
}

// mergeMissingSeedSkills 合并 epic 新增的内置 skill 到已加载配置：
// 仅补白名单中的 epic 交付物（commit-message/code-review），funcs 缺同 ID 项时从
// defaultAiFunctions 取对应 seed 追加；用户已存同 ID 项（含自定义）不覆盖，尊重用户配置。
// 不回种用户可能故意删除的旧 skill（speech-doc/weekly-report/meeting-book/meeting-list），
// 避免撤销用户删减决策。返回 (合并后 funcs, 是否发生追加)。
//
// 背景：PR1 在 defaultAiFunctions 新增 commit-message/code-review，但已存在 data/ai_functions.json
// 的老用户加载时走读文件路径（非回种），缺这两项会导致前端报功能不存在。LoadAiFunctions 在
// 迁移/校验后调用本 helper 补齐，并经 seedMerged 触发落盘，下次加载直读合并后结构。
func mergeMissingSeedSkills(funcs []*model.AiFunction) ([]*model.AiFunction, bool) {
	// 白名单：epic 交付的新增内置 skill，缺失即补。旧 skill 不进白名单（尊重用户删除决策）。
	whitelist := []string{"commit-message", "code-review"}
	existing := make(map[string]bool, len(funcs))
	for _, fn := range funcs {
		if fn != nil && fn.ID != "" {
			existing[fn.ID] = true
		}
	}
	// seed 按 id 索引，避免每个白名单项线性扫 defaultAiFunctions
	defaults := defaultAiFunctions()
	seedByID := make(map[string]*model.AiFunction, len(defaults))
	for _, fn := range defaults {
		if fn != nil {
			seedByID[fn.ID] = fn
		}
	}
	changed := false
	for _, id := range whitelist {
		if existing[id] {
			continue // 用户已有同 id 项（含自定义），不覆盖
		}
		seed, ok := seedByID[id]
		if !ok {
			continue // 白名单 id 在 seed 中不存在（防御，不应发生）
		}
		funcs = append(funcs, seed)
		changed = true
	}
	return funcs, changed
}

// validateFunctions 字段级校验：id/name/command/cwd 必填。返回 (合法项, 非法项 id 列表)。
func validateFunctions(funcs []*model.AiFunction) (valid []*model.AiFunction, invalidIDs []string) {
	for _, fn := range funcs {
		if fn == nil {
			invalidIDs = append(invalidIDs, "(nil 项)")
			continue
		}
		if strings.TrimSpace(fn.ID) == "" || strings.TrimSpace(fn.Name) == "" {
			invalidIDs = append(invalidIDs, fn.ID)
			continue
		}
		// Command 与 PromptTemplate 至少一非空：
		//   - 斜杠命令 skill：Command 非空（如 /ab-weekly-report）
		//   - 纯 prompt skill：Command 可空，经 Params.PromptTemplate 驱动（如 AI 提交信息生成/代码审查）
		// Cwd 可空：纯 prompt skill 不依赖项目级 skill 发现，cmd.Dir 空继承父进程目录
		hasCommand := strings.TrimSpace(fn.Command) != ""
		hasTemplate := fn.Params != nil && strings.TrimSpace(fn.Params.PromptTemplate) != ""
		if !hasCommand && !hasTemplate {
			invalidIDs = append(invalidIDs, fn.ID)
			continue
		}
		valid = append(valid, fn)
	}
	return valid, invalidIDs
}

// backupConfig 将原配置留底到 ai_functions.json.bak.<内容 SHA-256 前 12 位>
// （校验失败留存现场，best effort）。同一份配置反复校验失败只保留一份备份。
func (s *AiFunctionService) backupConfig(raw []byte) {
	if _, err := util.BackupCorruptFile(s.configPath, raw); err != nil {
		fmt.Printf("配置备份失败（不阻断回种）: %v\n", err)
	}
}

// ===== 任务执行 =====

// RunStage 执行一段：组装 claude 命令、起子进程、异步流式推送输出。
// resumeSessionID 非空时以 --resume 续会话（多段编排的后续段）。
// 返回任务 id（用于事件流对号与取消），进程启动失败同步报错。
//
// 并发控制：先注册排队态 task（queued=true）入 map 并 emit ai-task:queued，
// select 等待 concurrencySem 槽位（响应 s.ctx 关闭与排队取消）；
// 获取槽位后才 WithTimeout 创建执行 ctx——超时起算后移，排队等待不侵蚀执行预算。
// 排队期间用户取消：从 map 删除并 emit done（canceled），不启动进程。
func (s *AiFunctionService) RunStage(functionID, prompt, resumeSessionID string) (string, error) {
	fn, err := s.loadFunction(functionID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(prompt) == "" {
		return "", fmt.Errorf("prompt 不能为空")
	}

	taskID := fmt.Sprintf("aitask-%d", time.Now().UnixNano())
	task := &aiTaskRuntime{
		id:          taskID,
		functionID:  functionID,
		prompt:      prompt,
		queued:      true,
		queuedAt:    time.Now(),
		queueCancel: make(chan struct{}),
	}
	s.mu.Lock()
	s.tasks[taskID] = task
	s.mu.Unlock()
	s.emit("ai-task:queued", map[string]any{"taskId": taskID})

	// 排队等待槽位；三路唤醒：
	//   - concurrencySem 槽位可用 → 转执行
	//   - queueCancel close → 排队取消（CancelAiTask 触发），不启动进程
	//   - s.ctx.Done → app 关闭
	select {
	case s.concurrencySem <- struct{}{}:
		// 获取到槽位，继续
	case <-task.queueCancel:
		// 排队取消：select 未成功写入 sem，无需归还槽位；清理 map
		s.mu.Lock()
		delete(s.tasks, taskID)
		s.mu.Unlock()
		return "", fmt.Errorf("任务已取消（排队中）")
	case <-s.ctx.Done():
		// app 关闭：select 未成功写入 sem，无需归还槽位；清理 map
		s.mu.Lock()
		delete(s.tasks, taskID)
		s.mu.Unlock()
		return "", fmt.Errorf("应用关闭，任务未启动")
	}

	// 排队期间被取消：不启动进程，清理 map 与槽位
	s.mu.Lock()
	if task.canceled {
		delete(s.tasks, taskID)
		s.mu.Unlock()
		<-s.concurrencySem // 归还槽位
		return "", fmt.Errorf("任务已取消（排队中）")
	}
	task.queued = false
	task.startedAt = time.Now()
	s.mu.Unlock()
	s.emit("ai-task:started", map[string]any{"taskId": taskID})

	// 获取槽位后才创建执行 ctx（超时起算后移）
	timeout := fn.TimeoutMinutes
	if timeout <= 0 {
		timeout = aiTaskDefaultTimeoutMinutes
	}
	ctx, cancel := context.WithTimeout(s.ctx, time.Duration(timeout)*time.Minute)

	args := buildClaudeArgs(fn, resumeSessionID)
	// 工作目录预检：cwd 失效（目录被移动/删除）时 CreateProcess 报
	// "The directory name is invalid"，错误文本指向 claude exe 纯属误导——
	// 提前校验给出可读修复提示（skill 发现也依赖该 cwd，目录失效功能必然不可用）
	if fn.Cwd != "" {
		if st, statErr := os.Stat(fn.Cwd); statErr != nil || !st.IsDir() {
			cancel()
			s.mu.Lock()
			task.running = false
			task.errText = "工作目录不存在"
			s.mu.Unlock()
			<-s.concurrencySem // 归还槽位
			return "", fmt.Errorf("功能项配置的工作目录不存在: %s（可能已被移动或删除，请在 AI 功能配置中修正）", fn.Cwd)
		}
	}
	// 经 claudeCommandResolver 绕开 .cmd shim 的 cmd.exe 转发（JSON 参数引号会被破坏，
	// 详见 resolveClaudeCommand 注释）
	name, prefixArgs := claudeCommandResolver()
	cmd := exec.CommandContext(ctx, name, append(prefixArgs, args...)...)
	cmd.Dir = fn.Cwd
	util.HideCommandWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		s.mu.Lock()
		task.running = false
		task.errText = "创建输出管道失败"
		s.mu.Unlock()
		<-s.concurrencySem // 归还槽位
		return "", fmt.Errorf("创建输出管道失败: %w", err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		s.mu.Lock()
		task.running = false
		task.errText = "创建输入管道失败"
		s.mu.Unlock()
		<-s.concurrencySem // 归还槽位
		return "", fmt.Errorf("创建输入管道失败: %w", err)
	}
	cmd.Stderr = cmd.Stdout // claude 的诊断信息合并进同一流

	if err := cmd.Start(); err != nil {
		cancel()
		s.mu.Lock()
		task.running = false
		task.errText = "启动 claude 失败"
		s.mu.Unlock()
		<-s.concurrencySem // 归还槽位
		return "", fmt.Errorf("启动 claude 失败（请确认已安装并在 PATH 中）: %w", err)
	}

	// 3.3：创建流式输出文件，替代 strings.Builder 全量驻留。
	// 失败不阻断执行——输出文件不可用退化回无文件模式（outputSize 仍累加，GetAiTaskOutput 返空）。
	if _, mkErr := s.ensureOutputDir(); mkErr != nil {
		task.errText = mkErr.Error()
	}
	outPath := s.outputFilePath(taskID)
	outFile, outErr := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)

	task.cmd = cmd
	task.ctx = ctx
	task.cancel = cancel
	task.running = true
	task.timeoutMin = timeout
	if outErr == nil {
		task.outputFile = outFile
		task.outputPath = outPath
	} else {
		task.errText = "创建输出文件失败: " + outErr.Error()
	}

	// prompt 异步写入 stdin 后立即关闭：claude -p 裸参数时从 stdin 读完整 prompt。
	// 放 goroutine 防 claude 异常早退时 Write 阻塞在无人读的管道上导致死锁
	go func() {
		_, _ = io.WriteString(stdin, prompt)
		_ = stdin.Close()
	}()

	go s.pumpOutput(task, stdout)
	return taskID, nil
}

// CancelAiTask 取消任务，区分两态：
//   - 排队中（queued=true，无进程）：从 map 删除，emit ai-task:done（canceled），
//     让出排队位（RunStage 的 select 醒来后走 canceled 分支自行清理，此处先 emit done 通知前端）
//   - 运行中（有进程）：标记 canceled 并杀整个子进程树（claude 可能再 spawn python MCP 子进程），
//     pumpOutput 末尾检测 canceled 构造 done 事件
func (s *AiFunctionService) CancelAiTask(taskID string) bool {
	s.mu.Lock()
	task, ok := s.tasks[taskID]
	if !ok {
		s.mu.Unlock()
		return false
	}
	task.canceled = true
	queued := task.queued
	s.mu.Unlock()

	if queued {
		// 排队中：无进程可杀。close queueCancel 唤醒 RunStage 的 select，
		// 由 select 的 queueCancel 分支 delete map（避免与 select 竞态重复删）。
		// 竞态保护：若 select 恰好命中 sem 分支（获取槽位），它会在持锁后检测
		// task.canceled 走归还槽位分支——此处 close 也能让后续不再阻塞。
		close(task.queueCancel)
		s.emit("ai-task:done", model.AiTaskRunResult{
			TaskID:   taskID,
			Canceled: true,
			Error:    "已取消（排队中）",
		})
		return true
	}
	killProcessTree(task.cmd)
	return true
}

// GetAiTaskState 查询任务状态（前端恢复面板用）。
// 3.3 流式文件改造后 Output 仅含末尾预览（~4KB），全量经 GetAiTaskOutput 读文件；
// OutputFile 为相对 data 目录的路径（供前端拉全量），TableExtracted 为预解析表格（避免前端从截断文本重解析丢失）。
func (s *AiFunctionService) GetAiTaskState(taskID string) *model.AiTaskState {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	if !ok {
		return nil
	}
	preview, outputSize, outputFile := s.outputSnapshot(task)
	return &model.AiTaskState{
		TaskID:           task.id,
		FunctionID:       task.functionID,
		Running:          task.running,
		Queued:           task.queued,
		SessionID:        task.sessionID,
		Prompt:           task.prompt,
		Output:           preview,
		OutputSize:       outputSize,
		OutputFile:       outputFile,
		TableExtracted:   extractTable(preview, outputSize),
		Error:            task.errText,
		StartedAt:        task.startedAt.UnixMilli(),
		Metrics:          task.metrics,
		StructuredOutput: task.structuredOutput,
	}
}

// IsTaskCanceled 查询任务是否已被用户取消（运行期 runtime 在册时判定，已清理返回 false）。
// AiTaskState 无 Canceled 字段且 model/ 契约不新增字段，补答校验经本方法单独取终态，
// 避免浏览器通道绕过前端 canAnswer 守卫直接续跑已取消会话。
func (s *AiFunctionService) IsTaskCanceled(taskID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	return ok && task.canceled
}

// outputSnapshot 取输出尾部预览 + 完整大小 + 文件相对路径（持锁调用安全，读文件无写竞态——pumpOutput 持锁写）。
// 预览读末尾 aiTaskOutputPreviewSize 字节；outputFile 为相对 data 目录路径（前端不直接用绝对路径）。
func (s *AiFunctionService) outputSnapshot(task *aiTaskRuntime) (preview string, size int64, relFile string) {
	size = task.outputSize
	relFile = s.relativeOutputFile(task)
	if task.outputFile == nil {
		// 无文件（创建失败或排队未起进程）：无法读尾部，预览返回空
		return "", size, relFile
	}
	preview = readTail(task.outputFile, size, aiTaskOutputPreviewSize)
	return preview, size, relFile
}

// relativeOutputFile 输出文件相对 data 目录路径（data/ai_task_output/<id>.txt → ai_task_output/<id>.txt）。
// 归档后 task.outputPath 已指向 history 目录，返回 ai_task_history/<id>.txt。无文件返回空串。
func (s *AiFunctionService) relativeOutputFile(task *aiTaskRuntime) string {
	if task.outputPath == "" {
		return ""
	}
	rel, err := filepath.Rel(s.dataDir(), task.outputPath)
	if err != nil {
		return filepath.Base(task.outputPath)
	}
	return rel
}

// readTail 从输出文件读取末尾 maxBytes 字节为字符串。size 为已知文件大小（避免重复 Stat）。
// 文件读取失败或为空返回空串。并发安全：调用方须持 s.mu（与 pumpOutput 写互斥）。
func readTail(f *os.File, size int64, maxBytes int) string {
	if size <= 0 || f == nil {
		return ""
	}
	readSize := int64(maxBytes)
	if size < readSize {
		readSize = size
	}
	buf := make([]byte, readSize)
	n, err := f.ReadAt(buf, size-readSize)
	if err != nil && n == 0 {
		return ""
	}
	return string(buf[:n])
}

// GetAiTaskOutput 全量读取任务输出文件（供前端 copy/preview/表格视图按需拉取）。
// 运行中任务读当前累积内容（文件持续追加，读到调用时刻快照）；已完成任务读归档或运行期文件。
// 文件不存在或无文件返回空串与错误，供前端判空降级。
func (s *AiFunctionService) GetAiTaskOutput(taskID string) (string, error) {
	s.mu.Lock()
	task, ok := s.tasks[taskID]
	if ok && task.outputPath != "" {
		// 任务仍在 map：读其输出文件（运行中或已完成未清理）
		path := task.outputPath
		s.mu.Unlock()
		return readOutputFile(path)
	}
	s.mu.Unlock()
	// 任务已从 map 清理：尝试从归档目录读（历史详情查看输出走此路径）
	histPath := filepath.Join(s.dataDir(), aiTaskHistoryDirName, taskID+".txt")
	return readOutputFile(histPath)
}

// readOutputFile 全量读文件为字符串，文件不存在返回错误，空文件返回空串。
func readOutputFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("读取输出文件失败: %w", err)
	}
	return string(data), nil
}

// archiveTask 任务完成后归档：输出文件 os.Rename 零拷贝移入历史目录，元数据追加落盘。
// 在 pumpOutput 末尾、emit ai-task:done 之前调用，done 事件 payload 不含全量输出。
// 归档失败不阻断 done 事件（前端仍能看运行期输出文件），仅日志记录。
func (s *AiFunctionService) archiveTask(task *aiTaskRuntime, result model.AiTaskRunResult, status string) {
	if s.historySvc == nil {
		return
	}
	// 取功能名快照（功能项改名后历史仍展示归档时的名称）
	name := task.functionID
	if fn, err := s.loadFunction(task.functionID); err == nil && fn != nil {
		name = fn.Name
	}
	entry := &model.AiTaskHistory{
		ID:         task.id,
		FunctionID: task.functionID,
		Name:       name,
		Prompt:     buildPromptPreview(task.prompt, 200),
		StartedAt:  task.startedAt.UnixMilli(),
		FinishedAt: task.finishedAt.UnixMilli(),
		Status:     status,
		ExitCode:   result.ExitCode,
		Error:      result.Error,
		SessionID:  task.sessionID,
		Metrics:    task.metrics,
		OutputSize: task.outputSize,
	}
	if _, err := s.historySvc.Archive(entry, task.outputPath); err != nil {
		// 归档失败不影响 done 事件，输出文件留在运行期目录由定时清理兜底
		task.errText = task.errText + "（归档失败: " + err.Error() + "）"
	} else {
		// 归档成功后更新 task.outputPath 指向历史目录，供 GetAiTaskOutput/RemoveAiTask 定位
		s.mu.Lock()
		task.outputPath = s.historySvc.historyFilePath(task.id)
		s.mu.Unlock()
		s.emit("ai-task:archived", map[string]any{"taskId": task.id})
	}
}

// GetAiTaskHistory 查询历史列表（按筛选条件），委托 historySvc。
func (s *AiFunctionService) GetAiTaskHistory(filter *model.AiTaskHistoryFilter) ([]*model.AiTaskHistory, error) {
	if s.historySvc == nil {
		return []*model.AiTaskHistory{}, nil
	}
	return s.historySvc.List(filter)
}

// GetAiTaskHistoryOutput 读取单条历史的归档输出文件全文（详情查看输出走此路径）。
func (s *AiFunctionService) GetAiTaskHistoryOutput(id string) (string, error) {
	if s.historySvc == nil {
		return "", fmt.Errorf("历史服务未初始化")
	}
	return s.historySvc.GetOutput(id)
}

// DeleteAiTaskHistory 删除单条历史（元数据 + 输出文件）。
func (s *AiFunctionService) DeleteAiTaskHistory(id string) bool {
	if s.historySvc == nil {
		return false
	}
	return s.historySvc.Delete(id)
}

// ClearAiTaskHistory 按条件批量清理历史，返回清理条数。
func (s *AiFunctionService) ClearAiTaskHistory(criteria *model.AiTaskHistoryClearCriteria) (int, error) {
	if s.historySvc == nil {
		return 0, nil
	}
	return s.historySvc.Clear(criteria)
}

// GetAiTaskHistoryStats 历史聚合统计（汇总 + 按功能排行），委托 historySvc。
func (s *AiFunctionService) GetAiTaskHistoryStats(filter *model.AiTaskHistoryFilter) (*model.AiTaskHistoryStats, error) {
	if s.historySvc == nil {
		return &model.AiTaskHistoryStats{}, nil
	}
	return s.historySvc.Stats(filter)
}

// GetFunctionUsageCounts 各功能项运行次数聚合（功能列表按频次排序用），委托 historySvc。
func (s *AiFunctionService) GetFunctionUsageCounts() (map[string]int, error) {
	if s.historySvc == nil {
		return map[string]int{}, nil
	}
	return s.historySvc.UsageCounts()
}

// ExportAiTaskHistoryCSV 历史明细导出 CSV 文本，委托 historySvc。
func (s *AiFunctionService) ExportAiTaskHistoryCSV(filter *model.AiTaskHistoryFilter) (string, error) {
	if s.historySvc == nil {
		return "", fmt.Errorf("历史服务未初始化")
	}
	return s.historySvc.ExportCSV(filter)
}

// ExportAiTaskHistoryMarkdown 历史报告导出 Markdown 文本，委托 historySvc。
func (s *AiFunctionService) ExportAiTaskHistoryMarkdown(filter *model.AiTaskHistoryFilter) (string, error) {
	if s.historySvc == nil {
		return "", fmt.Errorf("历史服务未初始化")
	}
	return s.historySvc.ExportMarkdown(filter)
}

// StartHistoryCleanup 启动定时清理 goroutine：周期性清理未归档的运行期输出文件兜底防孤儿。
// 归档接管（os.Rename）已移走文件不留残，此清理只处理异常残留。ctx 取消则停止。
// 调用方为 app.go startup（应用启动时调一次）。
func (s *AiFunctionService) StartHistoryCleanup() {
	if s.ctx == nil {
		return
	}
	go func() {
		// 启动后先等 5 分钟再做首次清理，避免启动峰值叠加
		timer := time.NewTimer(5 * time.Minute)
		defer timer.Stop()
		select {
		case <-s.ctx.Done():
			return
		case <-timer.C:
		}
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		s.historySvc.CleanStaleOutputFiles(aiTaskOutputCleanTTL)
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				s.historySvc.CleanStaleOutputFiles(aiTaskOutputCleanTTL)
			}
		}
	}()
}

// GetConcurrencyStatus 统计当前并发占用（运行中 + 排队中 + 上限），供前端标题栏展示「N/M」。
func (s *AiFunctionService) GetConcurrencyStatus() model.AiConcurrencyStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	var running, queued int
	for _, t := range s.tasks {
		if t.queued {
			queued++
		} else if t.running {
			running++
		}
	}
	return model.AiConcurrencyStatus{
		Running: running,
		Queued:  queued,
		Max:     cap(s.concurrencySem),
	}
}

// RemoveAiTask 清理已完成/已取消任务的后端 runtime（前端 Tab 关闭时调用）。
// 运行中或排队中的任务不允许清理（前端应禁止关闭运行中 Tab，排队任务先 CancelAiTask）。
// 返回 false 表示任务不存在或仍在运行/排队中，不可清理。
// 3.3：同时删除运行期输出文件（data/ai_task_output/<id>.txt）；归档接管后 outputPath 已移走，删原路径无副作用。
func (s *AiFunctionService) RemoveAiTask(taskID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[taskID]
	if !ok {
		return false
	}
	if task.running || task.queued {
		return false
	}
	outputPath := task.outputPath
	delete(s.tasks, taskID)
	// 锁外不可（defer 已持锁），文件删除在锁内执行：删除是独立文件操作，不与 pumpOutput 写竞态（任务已完成）
	if outputPath != "" {
		_ = os.Remove(outputPath)
	}
	return true
}

// CloseAll 应用退出时清理全部运行中任务
func (s *AiFunctionService) CloseAll() {
	s.mu.Lock()
	tasks := make([]*aiTaskRuntime, 0, len(s.tasks))
	for _, t := range s.tasks {
		tasks = append(tasks, t)
	}
	s.mu.Unlock()
	for _, t := range tasks {
		killProcessTree(t.cmd)
		if t.outputFile != nil {
			_ = t.outputFile.Close()
		}
	}
}

// loadFunction 按 id 取功能项配置
func (s *AiFunctionService) loadFunction(functionID string) (*model.AiFunction, error) {
	funcs, err := s.LoadAiFunctions()
	if err != nil {
		return nil, err
	}
	for _, fn := range funcs {
		if fn.ID == functionID {
			return fn, nil
		}
	}
	return nil, fmt.Errorf("AI 功能 %s 不存在", functionID)
}

// buildClaudeArgs 组装 claude headless 命令参数（纯函数，便于单测）。
// 参数顺序：-p [--resume <sid>] --output-format stream-json --verbose
// [--permission-mode <mode>] [--add-dir <dir>]... [--mcp-config <json>] [--settings <json>]
// -p 为裸参数：prompt 经 stdin 管道传入（启动函数负责写入）——Windows 命令行
// 上限 32K，prompt 走 argv 时本地变动 diff 大会 fork/exec 报「文件名或扩展名太长」。
func buildClaudeArgs(fn *model.AiFunction, resumeSessionID string) []string {
	args := []string{"-p"}
	if resumeSessionID != "" {
		args = append(args, "--resume", resumeSessionID)
	}
	args = append(args, "--output-format", "stream-json", "--verbose")

	// 方案 C：OutputSchema 非空且为主段时追加 --json-schema，claude 在 result 事件回 structured_output
	// 字段严格符合 schema（tool use 机制，与自由文本 result 解耦，自由文本带 markdown 包裹不影响）。
	// 续段（--resume）一律不追加：补答/后续段是自由文本问答，前端只渲染流式文本，
	// 带 --json-schema 会把结果导向结构化输出工具，导致补答 Tab 无可见输出。
	if resumeSessionID == "" && len(fn.OutputSchema) > 0 {
		args = append(args, "--json-schema", string(fn.OutputSchema))
	}

	mode := fn.PermissionMode
	if mode == "" {
		mode = "bypassPermissions" // 菜单场景无交互终端，默认放行权限（功能项可覆盖）
	}
	args = append(args, "--permission-mode", mode)

	for _, dir := range fn.AddDirs {
		if dir != "" {
			args = append(args, "--add-dir", dir)
		}
	}

	if fn.Mcp != nil && len(fn.Mcp.Servers) > 0 {
		// stdio server 的 env 走 expandEnvRef（与功能项 env 一致，token 等凭证不落配置），
		// 拷贝 mcp 副本展开避免修改原配置对象
		mcpCopy := &model.AiMcpConfig{Servers: make(map[string]model.AiMcpServer, len(fn.Mcp.Servers))}
		for name, srv := range fn.Mcp.Servers {
			if srv.Type == "stdio" && len(srv.Env) > 0 {
				expanded := make(map[string]string, len(srv.Env))
				for k, v := range srv.Env {
					expanded[k] = expandEnvRef(v)
				}
				srv.Env = expanded
			}
			mcpCopy.Servers[name] = srv
		}
		if raw, err := json.Marshal(mcpCopy); err == nil {
			args = append(args, "--mcp-config", string(raw))
		}
	}

	if len(fn.Env) > 0 {
		envVal := make(map[string]string, len(fn.Env))
		for k, v := range fn.Env {
			envVal[k] = expandEnvRef(v)
		}
		if raw, err := json.Marshal(map[string]any{"env": envVal}); err == nil {
			args = append(args, "--settings", string(raw))
		}
	}
	return args
}

// expandEnvRef 展开 "$ENV:VAR" 形式的环境变量引用；非该前缀的原样返回。
// 用于 token 等凭证不落配置文件：值写 "$ENV:TENCENT_MEETING_TOKEN"，运行时取宿主环境。
func expandEnvRef(v string) string {
	if strings.HasPrefix(v, "$ENV:") {
		if val, ok := os.LookupEnv(strings.TrimPrefix(v, "$ENV:")); ok {
			return val
		}
	}
	return v
}

// 提示词占位符约束（与前端 frontend/src/utils/promptPlaceholders.js 同口径）
const (
	promptPlaceholderNameMaxRunes    = 30
	promptPlaceholderDefaultMaxRunes = 200
)

// promptPlaceholderPattern 匹配单行占位符；花括号与换行在捕获组内被排除，
// 因此模板里贴 JSON / 代码块时不会跨段误判。
var promptPlaceholderPattern = regexp.MustCompile(`\{\{([^{}\r\n]+)\}\}`)

// promptPlaceholderDef 占位符定义：名称 + 默认值（无冒号或默认值为空白时 Default 为空）。
type promptPlaceholderDef struct {
	Name    string
	Default string
}

// parsePromptPlaceholder 解析 {{ 与 }} 之间的原文。
// 名称与默认值以首个半角冒号分隔（故 {{时间:10:30}} 的默认值是 10:30），两者均去
// 首尾空白；名称为空或超长、默认值超长时返回 false，调用方须把整段按普通文本处理。
func parsePromptPlaceholder(raw string) (promptPlaceholderDef, bool) {
	namePart, defaultPart := raw, ""
	if idx := strings.Index(raw, ":"); idx >= 0 {
		namePart, defaultPart = raw[:idx], raw[idx+1:]
	}
	name := strings.TrimSpace(namePart)
	if name == "" || utf8.RuneCountInString(name) > promptPlaceholderNameMaxRunes {
		return promptPlaceholderDef{}, false
	}
	def := strings.TrimSpace(defaultPart)
	if utf8.RuneCountInString(def) > promptPlaceholderDefaultMaxRunes {
		return promptPlaceholderDef{}, false
	}
	return promptPlaceholderDef{Name: name, Default: def}, true
}

// parsePromptPlaceholders 按模板出现顺序返回去重后的占位符定义；同名只保留首次出现
// 的默认值定义（与前端 extractPlaceholderDefs 一致）。
func parsePromptPlaceholders(template string) []promptPlaceholderDef {
	defs := make([]promptPlaceholderDef, 0, 4)
	seen := make(map[string]bool, 4)
	for _, m := range promptPlaceholderPattern.FindAllStringSubmatch(template, -1) {
		def, ok := parsePromptPlaceholder(m[1])
		if !ok || seen[def.Name] {
			continue
		}
		seen[def.Name] = true
		defs = append(defs, def)
	}
	return defs
}

// promptDefaultsByName 返回模板中各占位符的非空默认值（首次定义为准），
// 供 form 必填校验判断「参数为空但有默认值可放行」。
func promptDefaultsByName(template string) map[string]string {
	defaults := make(map[string]string, 4)
	for _, def := range parsePromptPlaceholders(template) {
		if def.Default != "" {
			defaults[def.Name] = def.Default
		}
	}
	return defaults
}

// renderPrompt 将模板中的 {{名称}} / {{名称:默认值}} 替换为参数值（form 类型参数用）。
//
// 三级回退（与前端 applyPlaceholders 一致）：
//  1. 参数值去首尾空白后非空 —— 直接替换（输出保留参数原内容，不裁剪）；
//  2. 该名称存在非空默认值 —— 替换为默认值（同名多处均取首次定义）；
//  3. 保留整段原样（含 {{名称}} 与 {{名称:默认值}} 的原始写法）。
func renderPrompt(template string, params map[string]string) string {
	if template == "" {
		return ""
	}
	defaults := promptDefaultsByName(template)
	return promptPlaceholderPattern.ReplaceAllStringFunc(template, func(whole string) string {
		// whole 恒形如 {{...}}，去掉两侧花括号即为待解析原文
		def, ok := parsePromptPlaceholder(whole[2 : len(whole)-2])
		if !ok {
			return whole
		}
		if v, exists := params[def.Name]; exists && strings.TrimSpace(v) != "" {
			return v
		}
		if d := defaults[def.Name]; d != "" {
			return d
		}
		return whole
	})
}

// joinParamLines 将多行参数值整理为单行追加串：按换行拆分、去空白、滤空；
// 多值时每值用双引号包裹后以空格连接（含空格路径安全），单值保持原样不加引号。
// file 多选（前端以 \n join 多路径）与 text 单值共用此逻辑。
func joinParamLines(val string) string {
	rawLines := strings.Split(val, "\n")
	parts := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		l = strings.TrimSpace(l)
		if l != "" {
			parts = append(parts, l)
		}
	}
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	default:
		quoted := make([]string, len(parts))
		for i, p := range parts {
			quoted[i] = `"` + p + `"`
		}
		return strings.Join(quoted, " ")
	}
}

// BuildStagePrompt 组装一段的最终 prompt（纯函数，便于单测）。
// spec 为该段的参数规格（主段=fn.Params，后续段=followUp.Input）；command 为主段的斜杠命令。
// 规则：
//   - spec 为 nil / type 为空 / "none"：有 PromptTemplate 则渲染之，否则用 command
//   - "file" / "text"：值经 joinParamLines 整理（多行引号包裹拼接）后追加到 command
//     或经 {{key}} 进 PromptTemplate（key 取 TextFieldKey，缺省 "file"/"text"）
//   - "form"：渲染 PromptTemplate，Required 字段缺失报错
func BuildStagePrompt(command string, spec *model.AiParamSpec, params map[string]string) (string, error) {
	if spec == nil || spec.Type == "" || spec.Type == "none" {
		if spec != nil && spec.PromptTemplate != "" {
			return renderPrompt(spec.PromptTemplate, params), nil
		}
		return command, nil
	}
	switch spec.Type {
	case "file", "text":
		key := spec.TextFieldKey
		if key == "" {
			key = spec.Type
		}
		joined := joinParamLines(params[key])
		if joined == "" {
			return "", fmt.Errorf("参数「%s」不能为空", spec.Label)
		}
		// 有模板则整理后的值经 {{key}} 进模板；无模板则追加到命令尾部
		if spec.PromptTemplate != "" {
			merged := make(map[string]string, len(params))
			for k, v := range params {
				merged[k] = v
			}
			merged[key] = joined
			return renderPrompt(spec.PromptTemplate, merged), nil
		}
		if command == "" {
			return joined, nil
		}
		return command + " " + joined, nil
	case "form":
		if spec.PromptTemplate == "" {
			return "", fmt.Errorf("form 类型参数缺少 PromptTemplate")
		}
		// 模板中该 key 写了非空默认值时，参数留空可由默认值兜底，不必报必填错误；
		// file/text 单字段模式不走此分支，仍要求参数值非空（默认值不替代必填）。
		defaults := promptDefaultsByName(spec.PromptTemplate)
		for _, f := range spec.Fields {
			if f.Required && strings.TrimSpace(params[f.Key]) == "" && defaults[f.Key] == "" {
				return "", fmt.Errorf("表单字段「%s」不能为空", f.Label)
			}
		}
		return renderPrompt(spec.PromptTemplate, params), nil
	default:
		return "", fmt.Errorf("不支持的参数类型: %s", spec.Type)
	}
}

// BuildFollowUpPrompt 组装后续段 prompt（纯函数，便于单测）。
// 优先级：Input 自带 PromptTemplate（经 BuildStagePrompt 完整处理，含必填校验）
// > FollowUp.PromptTemplate 渲染 {{key}} 占位
// > 参数裸值空格拼接（模板为空或占位符未命中时的退化路径）。
//
// 背景：Input 为 type=text 且无模板时，BuildStagePrompt 返回参数裸值（非空），
// 不能以其非空判定「已组装完成」而跳过 FollowUp.PromptTemplate——后者承载
// 直接执行指令（如取消会议），跳过会导致模型只收到裸参数、停在原地提问。
func BuildFollowUpPrompt(followUp *model.AiFollowUp, params map[string]string) (string, error) {
	if followUp == nil {
		return "", fmt.Errorf("后续段定义缺失")
	}
	// 一级：Input 自带模板（字段化输入），交给 BuildStagePrompt 完整处理
	if followUp.Input != nil && followUp.Input.PromptTemplate != "" {
		return BuildStagePrompt("", followUp.Input, params)
	}
	// 二级：FollowUp.PromptTemplate 渲染占位；渲染结果非空且无残留 {{ 才采用，
	// 避免模板引用了 params 不存在的 key 时把裸占位符发给模型
	if rendered := strings.TrimSpace(renderPrompt(followUp.PromptTemplate, params)); rendered != "" && !strings.Contains(rendered, "{{") {
		return rendered, nil
	}
	// 三级：退化路径——params 非空值空格拼接
	vals := make([]string, 0, len(params))
	for _, v := range params {
		if v = strings.TrimSpace(v); v != "" {
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return "", fmt.Errorf("后续段 prompt 组装失败：无有效参数")
	}
	return strings.Join(vals, " "), nil
}

// ===== stream-json 解析与输出泵 =====

// streamEvent claude --output-format stream-json 的单行事件（只取关心的字段）。
// result 事件携带的计量字段（usage/duration_ms/total_cost_usd/num_turns）随事件一起解析。
type streamEvent struct {
	Type             string            `json:"type"`
	Subtype          string            `json:"subtype"`
	SessionID        string            `json:"session_id"`
	Result           string            `json:"result"`
	Message          *assistantMessage `json:"message"`
	IsError          bool              `json:"is_error"`
	DurationMs       int64             `json:"duration_ms"`
	NumTurns         int               `json:"num_turns"`
	TotalCostUSD     float64           `json:"total_cost_usd"`
	Usage            *streamUsage      `json:"usage"`
	StructuredOutput json.RawMessage   `json:"structured_output"` // 方案 C：--json-schema 强制结构化输出，仅 result 事件出现，与自由文本 result 解耦
}

// streamUsage result 事件 usage 字段的 token 用量（仅取关心的四项）
type streamUsage struct {
	InputTokens              int `json:"input_tokens"`
	OutputTokens             int `json:"output_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
}

type assistantMessage struct {
	Role    string               `json:"role"`
	Content []messageContentPart `json:"content"`
}

type messageContentPart struct {
	Type     string `json:"type"` // "text" / "thinking" / "tool_use" / ...
	Text     string `json:"text"`
	Thinking string `json:"thinking"` // thinking 内容在 thinking 字段（text 字段为空），实测 stream-json 形态
}

// parseStreamLine 解析一行 stream-json，返回 (文本增量, 是否为终态 result 事件, 会话 id, 计量摘要, 结构化输出, result 错误文本, 思考增量)。
// 非 JSON 行（如 stderr 串入的诊断文本）原样作为文本增量返回，不丢输出。
// metrics 仅在 result 事件且含计量字段时非 nil（旧版或字段缺失时为 nil，前端判空跳过）。
// structuredOutput 仅在 result 事件且配了 --json-schema 时非空（claude 在 result 事件回 structured_output 字段）。
// resultError 仅在 result 事件报告失败（is_error=true 或非 success subtype）时非空：
// 取 result 字段错误文本，缺失时用 subtype 兜底描述；成功事件恒为空串，
// 调用方（AI 功能任务）忽略该值，行为零变化；对话任务用它透传 claude 侧失败原因。
// thinking 为模型思考内容增量，与 text 分离返回——对话任务不落消息记录（思考非回复正文），
// 任务任务经 ai-task:output 事件透传供前端展示审查过程。
func parseStreamLine(line string) (text string, isResult bool, sessionID string, metrics *model.AiTaskMetrics, structuredOutput json.RawMessage, resultError string, thinking string) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", false, "", nil, nil, "", ""
	}
	var ev streamEvent
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
		return line + "\n", false, "", nil, nil, "", ""
	}
	if ev.SessionID != "" {
		sessionID = ev.SessionID
	}
	if ev.Type == "assistant" && ev.Message != nil {
		var sb strings.Builder
		var tb strings.Builder
		for _, part := range ev.Message.Content {
			if part.Type == "text" && part.Text != "" {
				sb.WriteString(part.Text)
			}
			// 思考内容与正文分离：GLM 等思考模型审查长 diff 时输出大头是 thinking，
			// 丢弃则前端全程无过程可看；thinking 文本在 thinking 字段
			if part.Type == "thinking" {
				if part.Thinking != "" {
					tb.WriteString(part.Thinking)
				} else if part.Text != "" {
					tb.WriteString(part.Text)
				}
			}
		}
		return sb.String(), false, sessionID, nil, nil, "", tb.String()
	}
	if ev.Type == "result" {
		// result 事件携带计量：duration_ms/num_turns/total_cost_usd 与 usage。
		// 任一计量字段非零或 usage 非 nil 即构造 metrics；全零（异常 result）返回 nil
		if ev.DurationMs != 0 || ev.NumTurns != 0 || ev.TotalCostUSD != 0 || ev.Usage != nil {
			metrics = &model.AiTaskMetrics{
				DurationMs: ev.DurationMs,
				NumTurns:   ev.NumTurns,
				CostUSD:    ev.TotalCostUSD,
			}
			if ev.Usage != nil {
				metrics.Usage = &model.AiTaskUsage{
					InputTokens:              ev.Usage.InputTokens,
					OutputTokens:             ev.Usage.OutputTokens,
					CacheCreationInputTokens: ev.Usage.CacheCreationInputTokens,
					CacheReadInputTokens:     ev.Usage.CacheReadInputTokens,
				}
			}
		}
		if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
			resultError = strings.TrimSpace(ev.Result)
			if resultError == "" {
				resultError = fmt.Sprintf("claude 执行失败（%s）", ev.Subtype)
			}
		}
		return "", true, sessionID, metrics, ev.StructuredOutput, resultError, ""
	}
	return "", false, sessionID, nil, nil, "", ""
}

// extractTable 从输出文本预解析 markdown 表格，供表格视图直接渲染。
// 解析规则与前端 parseMarkdownTable 一致：取最后一个连续 |...| 行块，
// 跳过 --- 分隔行后首行为表头、其余为数据行，按表头名映射为 { 列名: 值 }。
// preview 仅为末尾预览，大输出表格可能落在省略区导致预解析丢失——调用方按需
// 经 GetAiTaskOutput 全量读后重解析兜底（前端 meetingTable 退化路径）。
// 返回 nil 表示无合法表格（行块不足或无表头）。
func extractTable(preview string, outputSize int64) *model.MeetingTable {
	lines := strings.Split(preview, "\n")
	isTableRow := func(l string) bool {
		s := strings.TrimSpace(l)
		return len(s) > 1 && strings.HasPrefix(s, "|") && strings.HasSuffix(s, "|")
	}
	splitCells := func(l string) []string {
		s := strings.TrimSpace(l)
		s = strings.TrimPrefix(s, "|")
		s = strings.TrimSuffix(s, "|")
		parts := strings.Split(s, "|")
		for i, p := range parts {
			parts[i] = strings.TrimSpace(p)
		}
		return parts
	}
	isSeparatorRow := func(cells []string) bool {
		if len(cells) == 0 {
			return false
		}
		for _, c := range cells {
			// 形如 --- / :-- / --: / :--:，首尾可有冒号，中间至少两根横线
			trimmed := strings.Trim(c, ":")
			if len(trimmed) < 2 || !strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, ":") {
				return false
			}
		}
		return true
	}

	// 收集所有连续表格行块，取最后一个
	var blocks [][]string
	var cur []string
	for _, line := range lines {
		if isTableRow(line) {
			cur = append(cur, line)
		} else if len(cur) > 0 {
			blocks = append(blocks, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		blocks = append(blocks, cur)
	}
	if len(blocks) == 0 {
		return nil
	}
	block := blocks[len(blocks)-1]
	if len(block) < 2 {
		return nil
	}
	var parsedRows [][]string
	for _, line := range block {
		cells := splitCells(line)
		if isSeparatorRow(cells) {
			continue
		}
		parsedRows = append(parsedRows, cells)
	}
	if len(parsedRows) == 0 {
		return nil
	}
	headers := parsedRows[0]
	rows := make([]map[string]string, 0, len(parsedRows)-1)
	for _, cells := range parsedRows[1:] {
		obj := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(cells) {
				obj[h] = cells[i]
			} else {
				obj[h] = ""
			}
		}
		rows = append(rows, obj)
	}
	return &model.MeetingTable{
		Headers: headers,
		Rows:    rows,
	}
}

// classifyStatus 归类任务终态，供历史归档 Status 字段（success/failed/canceled/timeout）。
// 优先级：canceled > 超时 > 非 0 退出 > 成功。waitErr 为 cmd.Wait 返回的错误。
func classifyStatus(task *aiTaskRuntime, waitErr error) string {
	if task.canceled {
		return "canceled"
	}
	if task.ctx != nil && task.ctx.Err() == context.DeadlineExceeded {
		return "timeout"
	}
	if waitErr != nil {
		return "failed"
	}
	if state := task.cmd.ProcessState; state != nil && state.ExitCode() != 0 {
		return "failed"
	}
	return "success"
}

// pumpOutput 逐行读取 stdout，解析 stream-json 并推送前端事件，等待进程退出。
func (s *AiFunctionService) pumpOutput(task *aiTaskRuntime, stdout pipeReader) {
	// 信号量随进程退出释放（cmd.Wait 返回后函数返回，defer 执行）。
	// pumpOutput 被调用时 task 已获取槽位（RunStage 排队取消分支不进 pumpOutput）。
	defer func() { <-s.concurrencySem }()
	// 输出文件随进程退出关闭：归档前 os.Rename 需文件句柄释放，且后续不再写。
	defer func() {
		if task.outputFile != nil {
			_ = task.outputFile.Close()
			task.outputFile = nil
		}
	}()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024) // 单行上限 4MB（长 JSON 事件）

	for scanner.Scan() {
		text, isResult, sessionID, metrics, structuredOutput, _, thinking := parseStreamLine(scanner.Text())
		// sessionID/output/metrics 写入须持锁：GetAiTaskState 在锁内读取同字段，
		// 无锁并发写文件/计数可能数据错乱；emit 放锁外避免拖长持锁时间
		s.mu.Lock()
		if sessionID != "" {
			task.sessionID = sessionID
		}
		if text != "" {
			// 3.3：流式写文件替代 strings.Builder 全量驻留
			if task.outputFile != nil {
				_, _ = task.outputFile.WriteString(text)
			}
			task.outputSize += int64(len(text))
		}
		if isResult && metrics != nil {
			task.metrics = metrics
		}
		// 方案 C：result 事件 structured_output 缓存，pumpOutput 末尾透传 AiTaskRunResult
		if isResult && len(structuredOutput) > 0 {
			task.structuredOutput = structuredOutput
		}
		s.mu.Unlock()
		if text != "" {
			s.emit("ai-task:output", map[string]any{
				"taskId": task.id,
				"text":   text,
			})
		}
		// 思考增量单独透传（thinking 标记供前端区分展示「过程」与「输出」）：
		// 不写输出文件不进 Output——思考非结果正文，落盘会污染历史归档与预览
		if thinking != "" {
			s.emit("ai-task:output", map[string]any{
				"taskId":   task.id,
				"text":     thinking,
				"thinking": true,
			})
		}
		if isResult {
			// result 事件后进程随即退出，继续读完剩余行
			continue
		}
	}

	waitErr := task.cmd.Wait()

	s.mu.Lock()
	task.running = false
	task.finishedAt = time.Now()
	// 3.3：result.Output 改末尾预览（不再全量 String 拷贝），全量在输出文件
	preview, outputSize, outputFile := s.outputSnapshot(task)
	result := model.AiTaskRunResult{
		TaskID:           task.id,
		SessionID:        task.sessionID,
		Output:           preview,
		OutputSize:       outputSize,
		OutputFile:       outputFile,
		TableExtracted:   extractTable(preview, outputSize),
		Metrics:          task.metrics,
		StructuredOutput: task.structuredOutput,
	}
	if task.canceled {
		result.Canceled = true
		result.Error = "已取消"
	} else if waitErr != nil {
		if task.ctx != nil && task.ctx.Err() == context.DeadlineExceeded {
			result.Error = fmt.Sprintf("执行超时（上限 %d 分钟）", task.timeoutMin)
		} else {
			result.Error = waitErr.Error()
		}
	}
	if state := task.cmd.ProcessState; state != nil {
		result.ExitCode = state.ExitCode()
	}
	// 归档状态判定（供历史归档 Status 字段）
	status := classifyStatus(task, waitErr)
	s.mu.Unlock()

	// 3.3 + P1-2 衔接：归档输出文件 os.Rename 零拷贝移入历史目录，元数据落盘。
	// 归档在 emit done 之前完成，done 事件 payload 不含全量输出（无大对象过 IPC）。
	s.archiveTask(task, result, status)

	s.emit("ai-task:done", result)
}

// emit 推送事件（经 EventSink 出口；ctx 为 nil 或非 Wails 上下文时静默跳过）
func (s *AiFunctionService) emit(name string, data ...any) {
	s.emitCurrent(name, data...)
}

// pipeReader 抽象 stdout 管道（测试替换用）
type pipeReader interface {
	Read(p []byte) (int, error)
}

// ===== 进程树终止 =====

// killProcessTree 杀掉 cmd 对应进程及其全部子进程。
// Windows 下 claude 可能 spawn python（MCP）等子进程，单独 Kill 父进程会留孤儿。
func killProcessTree(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := util.KillProcessTree(cmd.Process.Pid); err != nil {
		// 兜底：至少杀父进程
		_ = cmd.Process.Kill()
	}
}

// ===== 默认功能项（首批四个）=====

func defaultAiFunctions() []*model.AiFunction {
	return []*model.AiFunction{
		{
			ID:             "speech-doc",
			Name:           "文档转 HTML 发言稿",
			Description:    "选一个 Markdown/Word 文档，转换为可直接宣讲的 HTML 发言稿（agree-slides 插件）",
			Icon:           "Microphone",
			Command:        "/ab-office:agree-slides",
			Cwd:            `D:\workspace\workspace_ai\all_in_ai\workspace_claudcode\u51_ppt生成`,
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 15,
			Completion:     "preview",
			Params: &model.AiParamSpec{
				Type:       "file",
				Label:      "选择源文档",
				StartDir:   `D:\工作\Typora`,
				Extensions: []string{".md", ".docx", ".txt"},
			},
			Tags: []string{"文档"},
		},
		{
			ID:             "weekly-report",
			Name:           "生成周报",
			Description:    "生成 ABX5 产品迭代项目周报：先出草稿与亮点候选，面板确认后落盘终稿",
			Icon:           "Calendar",
			Command:        "/ab-weekly-report",
			Cwd:            `D:\workspace\workspace_ai\all_in_ai\workspace_claudcode\u63_项目管理`,
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 20,
			Completion:     "open_dir",
			FollowUps: []model.AiFollowUp{
				{
					ID:             "confirm-finalize",
					Label:          "确认亮点，落盘终稿",
					PromptTemplate: "亮点已确认，请按 skill 流程落盘周报终稿",
				},
			},
			Tags:   []string{"周报"},
			Pinned: true,
		},
		{
			ID:             "meeting-book",
			Name:           "预约腾讯会议",
			Description:    "填写主题、开始时间、时长，创建腾讯会议并复制会议号",
			Icon:           "VideoCamera",
			Command:        "/tencent-meeting-mcp",
			Cwd:            `D:\workspace\workspace_ai\all_in_ai\workspace_claudcode\u54_tencent`,
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 5,
			Completion:     "copy",
			Params: &model.AiParamSpec{
				Type:           "form",
				Label:          "会议信息",
				PromptTemplate: "/tencent-meeting-mcp 为我预约一场腾讯会议：主题「{{topic}}」，开始时间 {{startTime}}，时长 {{duration}} 小时。创建成功后把会议号、会议链接、入会密码（如有）完整列出。MCP 未配置时通过 python .claude/scripts/tm.py schedule_meeting 调用。",
				Fields: []model.AiFormField{
					{Key: "topic", Label: "会议主题", Type: "text", Required: true, Placeholder: "如：ABX5 迭代评审"},
					{Key: "startTime", Label: "开始时间", Type: "datetime", Required: true, Placeholder: "如：2026-09-10 15:00"},
					{Key: "duration", Label: "时长（小时）", Type: "number", Required: true, Placeholder: "如：1（可输 1.5）"},
				},
			},
			Tags: []string{"会议"},
		},
		{
			ID:             "meeting-list",
			Name:           "查看/取消腾讯会议",
			Description:    "列出已预约的腾讯会议；选中后确认取消",
			Icon:           "Clock",
			Command:        "/tencent-meeting-mcp",
			Cwd:            `D:\workspace\workspace_ai\all_in_ai\workspace_claudcode\u54_tencent`,
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 5,
			Completion:     "none",
			Params: &model.AiParamSpec{
				Type:           "none",
				PromptTemplate: "/tencent-meeting-mcp 查询我已预约的会议列表（MCP 未配置时通过 python .claude/scripts/tm.py get_user_meetings 调用）。以 markdown 表格输出，固定列顺序：会议主题|会议号|开始时间|结束时间|时长|入会链接|入会密码|状态。入会链接用 get_user_meetings 返回的 join_url，入会密码没有填「无」。表格之外不要输出其他说明文字。",
			},
			FollowUps: []model.AiFollowUp{
				{
					ID:    "cancel-meeting",
					Label: "取消会议",
					// 用户确认已由 WorkBench 面板弹窗完成，此段 headless 直跑：
					// 明示跳过确认等待，避免模型（叠加 skill 自身「取消前必须确认」规范）停下向用户提问。
					PromptTemplate: "/tencent-meeting-mcp 取消会议：{{meeting}}。用户已在应用界面明确确认取消该会议，无需再向用户确认、无需等待回复，跳过一切确认步骤，直接通过 python .claude/scripts/tm.py cancel_meeting 执行取消（如需 meeting_id 先用 get_user_meetings 或 get_meeting_by_code 转换），取消成功后明确告知结果。",
					Input: &model.AiParamSpec{
						Type:         "text",
						Label:        "要取消的会议（会议号或主题）",
						TextFieldKey: "meeting",
					},
				},
			},
			Tags: []string{"会议"},
		},
		{
			ID:             "commit-message",
			Name:           "AI 生成提交信息",
			Description:    "基于暂存区 diff 生成 2-3 个 Conventional Commits 规范的提交信息候选，点击填入提交框",
			Icon:           "EditPen",
			Command:        "",
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 5,
			Completion:     "none",
			Params: &model.AiParamSpec{
				Type:  "form",
				Label: "提交信息生成",
				PromptTemplate: `你是提交信息生成助手。基于以下 git 暂存区 diff 生成 2-3 个 Conventional Commits 规范的提交信息候选。

## 规范
- 格式：type(可选scope): description
- type 取值：feat(新功能) / fix(缺陷修复) / docs(文档) / refactor(重构) / perf(性能) / test(测试) / chore(构建/杂务) / build(构建系统) / ci(CI 配置) / style(格式)
- description：祈使句、一行、简短、不加句号、描述「做了什么」非「怎么做」
- scope 从 diff 涉及模块推断（如 service/auth.go → auth），无明确 scope 省略
- 多文件多类型变更取主导类型

## 历史 commit 风格参考（few-shot，模仿其 type/scope/描述风格）
{{history}}

## 暂存区 diff
{{diff}}

## 输出要求
生成 2-3 个候选，type 准确、description 简洁、候选间有差异（不同 type / scope / 详略）。
仅基于 diff 实际内容生成，不编造未在 diff 中体现的变更。`,
			},
			OutputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "candidates": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "type": {"type": "string", "description": "Conventional Commits 类型: feat/fix/docs/refactor/perf/test/chore/build/ci/style"},
          "scope": {"type": "string", "description": "影响范围，无明确 scope 时省略"},
          "description": {"type": "string", "description": "简短描述，祈使句，一行，不加句号"},
          "body": {"type": "string", "description": "详细说明 what/why，可空"}
        },
        "required": ["type", "description"]
      },
      "minItems": 2,
      "maxItems": 3
    }
  },
  "required": ["candidates"]
}`),
			Tags: []string{"提交"},
		},
		{
			ID:             "code-review",
			Name:           "AI 代码审查",
			Description:    "基于未提交变更或指定 commit diff 进行结构化代码审查，输出按级别分组的问题清单",
			Icon:           "View",
			Command:        "",
			PermissionMode: "bypassPermissions",
			TimeoutMinutes: 10,
			Completion:     "none",
			Params: &model.AiParamSpec{
				Type:  "form",
				Label: "代码审查",
				PromptTemplate: `你是代码审查助手。基于以下 git diff 进行结构化审查，输出问题清单。

## 审查维度
- bug 风险：逻辑错误、空指针/nil 解引用、边界条件、并发竞态、资源泄漏
- 编码规范：命名、分层架构、注释完整性、错误处理、日志规范
- 安全漏洞：注入风险、敏感信息泄露、权限校验缺失、不安全反序列化
- 性能问题：N+1 查询、不必要的拷贝、阻塞同步操作、大对象未释放
- 改进建议：可读性、复用、逻辑简化

## 级别（severity）
- critical：必须修复（bug 导致错误行为 / 安全漏洞）
- warning：建议修复（规范违反 / 性能问题）
- info：可选改进（可读性 / 简化建议）
- 约束：style 与 improvement 类别不得标 critical

## 项目规范上下文（WorkBench 项目规范，审查依据）
- 分层架构：service（业务逻辑）/ model（数据结构）/ util（工具）/ app（前后端桥接）严格分层，禁 service 直接操作 wailsjs 或 app 层写业务逻辑
- 跨层契约：新增 App 方法签名或 model 导出 struct 字段变更须同步 frontend/wailsjs/{App.js, App.d.ts, models.ts} 三处，漏同步致前端 MISSING_EXPORT 或运行时 undefined
- 错误处理：跨层错误用 AppError{Code,Message}（model/app_error.go 定义错误码常量），禁裸 error 直接抛前端；前端按 code 分流（WARNING_CODES 命中起 warning 不阻塞，其他报错）
- 日志：后端用 log/slog（service 包调 Logger() 注入，App 层调 slog.X），禁 println（无级别无落盘 GUI 不可见）
- service 装配：新增 service 须 AppServices struct 加字段 + NewAppServices 加构造行（2 处），App 内嵌 *AppServices 字段提升保委托方法与 Wails 绑定零 diff
- 测试：覆盖率门禁 service ≥76% / model/server ≥80% / util ≥40%（排除 pty_windows.go）/ 前端 ≥70%（exclude wailsjs）；新增逻辑须配单测
- 并发：AI 任务组 concurrencySem 控并发，RunStage 排队/取消/槽位归还三路唤醒，禁裸 goroutine 不控并发
- diff 截断：大 diff 须经 TruncateDiff 截断保护（200KB/20 文件/50K 行三阈值），超长 diff 截断 + 提示剩余

## 待审查 diff
{{diff}}

## 输出要求
- 只基于 diff 实际内容审查，不编造 diff 中不存在的代码或问题
- 每个问题引用具体 file + line（line 为 diff 中的行号）
- confidence 取 0-1 反映把握程度，低于 0.5 的不报或标 info
- 无问题时 issues 返回空数组，summary 说明已审查无问题
- suggestion 给出具体修复建议，可操作`,
			},
			OutputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "issues": {
      "type": "array",
      "items": {
        "type": "object",
        "properties": {
          "file": {"type": "string", "description": "文件路径"},
          "line": {"type": "integer", "description": "diff 中行号"},
          "severity": {"type": "string", "enum": ["critical", "warning", "info"]},
          "category": {"type": "string", "enum": ["bug", "style", "security", "performance", "improvement"]},
          "confidence": {"type": "number", "minimum": 0, "maximum": 1},
          "description": {"type": "string", "description": "问题描述"},
          "suggestion": {"type": "string", "description": "修复建议"}
        },
        "required": ["file", "severity", "category", "description"]
      }
    },
    "summary": {"type": "string", "description": "整体审查结论"}
  },
  "required": ["issues"]
}`),
			Tags: []string{"审查"},
		},
	}
}
