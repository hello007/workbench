package service

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"workbench/model"
	"workbench/util"
)

// ===== 常量 =====

// chatIdleTimeout 会话进程空闲回收时限默认值：无执行轮且队列为空超过此时长，
// watchdog 强杀进程；下次发消息重新 spawn 并 --resume 续上下文。
// 构造时快照进 service 实例字段（测试注入短时限改实例字段，不改本 var——
// watchdog goroutine 与测试 defer 恢复全局变量存在竞态窗口）。
var chatIdleTimeout = 10 * time.Minute

// chatTurnTimeout 单轮执行超时默认值：执行轮超过此时长无 result，watchdog 发送
// interrupt 中断，被中断轮以 error_during_execution result 收尾；再超一倍
// 时长仍无收尾则强杀进程兜底。快照语义同上。
var chatTurnTimeout = 10 * time.Minute

// chatIdleScanInterval watchdog 扫描间隔默认值。快照语义同上。
var chatIdleScanInterval = 15 * time.Second

// chatMaxConcurrent 同时活跃的会话进程上限：每个常驻 claude 进程占一个槽位，
// spawn 时非阻塞获取，达到上限后新会话首条消息直接报错（ErrCodeChatProcessLimit）
// 引导用户等待——常驻进程排队等待意味着槽位被长期占用，不做排队。
// 与 AI 功能任务的 aiTaskMaxConcurrent 独立计数，互不挤占槽位。
const chatMaxConcurrent = 4

// chatIndexSchemaVersion sessions.json 当前 schema 版本。
// 字段演进时 +1，并在加载处追加迁移分支。
const chatIndexSchemaVersion = 1

// chatTaskIDSeq 任务 id 原子递增序号：UnixNano 在同一 tick 内可能重复（并发
// RunChat 或循环内连续创建），同 tick 覆盖 s.tasks 同键任务；追加单调序号保证唯一。
var chatTaskIDSeq atomic.Int64

// newChatTaskID 生成对话任务 id（chattask-<unixnano>-<seq>，前端视为不透明字符串）。
func newChatTaskID() string {
	return fmt.Sprintf("chattask-%d-%d", time.Now().UnixNano(), chatTaskIDSeq.Add(1))
}

// saveChatJSON 原子写 ChatService 域 JSON 文件：把现有旧文件复制为 <目标>.bak
// （保留上一好版本，替换后新文件若损坏仍有回退），原子核心（同目录 temp → fsync →
// rename 原子替换）委托 util.SaveJSON——temp+rename 管道已全仓统一，此处不再自建。
// .bak 为写侧保险，无加载方按精确路径消费（loadIndex 损坏时回空索引并另留
// 按内容摘要命名的损坏留底 <目标>.bak.<摘要>，见 util.BackupCorruptFile）。
func saveChatJSON(filePath string, v interface{}) error {
	// 覆写前备份上一好版本（当前文件不存在时跳过）
	if old, rerr := os.ReadFile(filePath); rerr == nil {
		_ = os.WriteFile(filePath+".bak", old, 0o644)
	}
	return util.SaveJSON(filePath, v)
}

// ===== 子进程抽象（测试注入 fake，不真调 claude CLI）=====

// chatProcess 对话子进程抽象：生产包装 exec.Cmd，测试注入 fake 流式输出。
// 持续会话进程模型下抽象面覆盖 stdout 读（泵解析）、stdin 写（user 消息与
// control_response 应答注入）、启动/等待/终止/退出码。
type chatProcess interface {
	// StdoutPipe 返回子进程标准输出流（stderr 已并入该流）。
	StdoutPipe() (io.ReadCloser, error)
	// StdinPipe 返回子进程标准输入流（stream-json input 模式的消息写入端）。
	StdinPipe() (io.WriteCloser, error)
	// Start 启动子进程（非阻塞，等待经 Wait）。
	Start() error
	// Wait 阻塞等待进程退出并回收资源。
	Wait() error
	// Kill 终止进程及其全部子进程树（claude 可能再 spawn MCP 等子进程）。
	Kill()
	// ExitCode 进程退出码；未退出或未启动返回 -1。
	ExitCode() int
}

// chatProcessFactory 按 (ctx, name, args, dir) 构造进程实例。
// 生产实现 newExecChatProcess；测试注入捕获参数并回放预设输出行的 fake。
type chatProcessFactory func(ctx context.Context, name string, args []string, dir string) chatProcess

// execChatProcess chatProcess 的生产实现，包装 exec.Cmd。
type execChatProcess struct {
	cmd *exec.Cmd
}

// newExecChatProcess 生产进程工厂：构造 exec.Cmd 并隐藏 Windows 控制台窗口。
// cmd.Cancel 定制 ctx 超时/取消时的终止方式：CommandContext 默认只 Kill 根进程，
// claude spawn 的 MCP 等子进程会成孤儿；走 killProcessTree 整树终止（与手动
// 取消路径一致）。Cancel 在进程仍存活时被调用，整树杀真正生效。
func newExecChatProcess(ctx context.Context, name string, args []string, dir string) chatProcess {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Cancel = func() error {
		killProcessTree(cmd)
		return nil
	}
	util.HideCommandWindow(cmd)
	return &execChatProcess{cmd: cmd}
}

// StdoutPipe 返回输出管道，并把 stderr 并入同一流（claude 的诊断信息随行输出，
// 与 RunStage 行为一致：非 JSON 行经 parseStreamLine 原样作为文本增量透传）。
func (p *execChatProcess) StdoutPipe() (io.ReadCloser, error) {
	rc, err := p.cmd.StdoutPipe()
	if err == nil {
		p.cmd.Stderr = p.cmd.Stdout
	}
	return rc, err
}

// StdinPipe 返回子进程标准输入流（stream-json input 模式消息写入端）。
func (p *execChatProcess) StdinPipe() (io.WriteCloser, error) {
	return p.cmd.StdinPipe()
}

func (p *execChatProcess) Start() error { return p.cmd.Start() }

func (p *execChatProcess) Wait() error { return p.cmd.Wait() }

// Kill 终止进程树（Windows 下 claude 可能 spawn MCP 等子进程，须整树杀）。
func (p *execChatProcess) Kill() { killProcessTree(p.cmd) }

// ExitCode 进程退出码；未退出（ProcessState 为 nil）返回 -1。
func (p *execChatProcess) ExitCode() int {
	if p.cmd.ProcessState == nil {
		return -1
	}
	return p.cmd.ProcessState.ExitCode()
}

// ===== 运行时状态 =====

// chatTurnRuntime 单轮对话（一条 user 消息 → 一个 result 事件）的在途状态。
// 排队（chatSessionRuntime.queue）与执行（chatSessionRuntime.executing）两态
// 共用本结构，终态（done 事件发出）后从 ChatService.turns 摘除。
type chatTurnRuntime struct {
	id              string
	chatSessionID   string          // 所属 WorkBench 会话 id
	requestID       string          // P1 委派稳定键（普通父会话轮次恒空串）；GetChatTaskState 回传前端
	prompt          string          // 用户原文（落盘用；claude stdin 写入见 advanceSession 的声明注入）
	startedAt       time.Time       // stdin 写入时刻（轮超时起算）
	reply           strings.Builder // 本轮 assistant 回复累积（持锁写）
	canceled        bool            // 用户取消：执行中标记后发 interrupt，排队直接摘除
	timedOut        bool            // watchdog 判定轮超时（done.Error 展示超时文案）
	finished        bool            // 终态收尾单次认领：result 收尾（pump）与 stdin 写失败收尾（advanceSession）为并发双 finalizer，先持锁认领者发 done，防同轮双 done
	claudeSessionID string          // claude 会话 id（result 事件提取，done 载荷回传）
	resultReceived  bool            // 本轮 result 已认领：防止同一轮重复 result 被重复收尾
}

// chatSessionRuntime 一个会话的常驻 claude 进程运行时：进程存活期间承载该会话
// 全部轮次（运行中插话 = 追加排队，前序轮 result 后依序写入 stdin）。
// spawn 参数（权限模式/模型）为启动快照：变更且空闲时优雅重启，忙时沿用旧值。
type chatSessionRuntime struct {
	chatSessionID      string
	eventChatSessionID string // 事件投影父会话 id：普通会话空（等价自身），子会话为父会话 id
	cwd                string // 会话工作目录快照（transcript 定位等启动后消费；子会话为独占 worktree 路径）
	worktreePath       string // P2 Q1：子会话独占 worktree 路径（普通会话恒空）；进程退出收尾时摘除并回收
	permissionMode     string // spawn 参数快照
	modelName          string // spawn 参数快照
	launcher           string // spawn 参数快照（启动命令配置；空 = 默认 claude）
	proc               chatProcess
	stdin              io.WriteCloser
	ctx                context.Context
	cancel             context.CancelFunc
	queue              []*chatTurnRuntime // Go 侧排队轮次（FIFO，前序轮 result 后才写 stdin，可取消）
	executing          *chatTurnRuntime   // 当前执行轮（nil = 空闲）
	claudeSessionID    string             // claude 会话 id：spawn 时预载会话元数据（respawn --resume 依据），init/result 事件刷新；兼作 chat-question 声明注入判定（空 = claude 会话首条消息）
	resultEligible     bool               // 本轮自 stdin 写入以来已观测到本轮输出（init/assistant/审批）：result 认领前置证据，防上一轮重复 result 错挂下一轮
	lastActive         time.Time          // 最近轮次活动时刻（空闲回收起算）
	semRelease         sync.Once          // 进程槽位归还单次保护（pump 收尾与 spawn 失败清理双路径）
}

// chatApproval 待应答的工具授权请求（claude control_request/can_use_tool）。
// 生命周期：pump 解析到请求注册 → 前端弹窗应答（RespondChatApproval 写 stdin
// control_response）→ 或所属轮结束/进程退出时自动拒绝（settleApprovals）。
type chatApproval struct {
	requestID       string
	chatSessionID   string
	sourceSessionID string // 子会话审批的来源子会话 id（父会话审批为空）
	turnID          string
	toolName        string
	input           map[string]any
	description     string
}

// ChatService AI 对话服务：多会话持续式对话的会话 CRUD、消息持久化与
// 自由 prompt 对话执行器（RunChat）。
//
// 执行模型（持续会话进程，网页版 Claude Code 体验）：
//   - 每会话一个常驻 claude 进程（claude -p --input-format stream-json
//     --output-format stream-json --verbose --permission-prompt-tool stdio），
//     stdin 写入驱动轮次，运行中插话 = 追加 Go 侧排队（CLI 侧逐轮串行处理）；
//   - stream-json 流式解析：assistant 文本增量推送 chat-task:output，每轮一个
//     result 事件收尾（先落盘后 done），system/init 提取 claude session id；
//   - 工具授权审批走 control_request/can_use_tool 控制协议：请求推送
//     chat-approval:request 事件，前端弹窗应答经 RespondChatApproval 写回
//     control_response（按 request_id 匹配）；轮结束/进程退出自动拒绝未决审批；
//   - 生命周期：空闲（无执行轮且队列空）超时由 watchdog 强杀回收，下次发消息
//     spawn 并 --resume 续上下文；进程槽位上限 chatMaxConcurrent；
//   - 会话已有 ClaudeSessionID 时 spawn 自动 --resume 续上下文（进程崩溃恢复）；
//   - 每轮完成后把 user 消息与 assistant 回复追加进会话消息文件，并把 claude
//     session id 更新回会话元数据；
//   - 事件前缀 chat-task:*（轮次）与 chat-approval:*（审批），与 AI 功能面板事件流隔离。
//
// 持久化布局（独立 data/ai_chat/ 目录，不与其他 service 文件交叉）：
//   - data/ai_chat/sessions.json           会话索引（元数据，不含消息）
//   - data/ai_chat/messages/<sessionId>.json 每会话消息数组
//   - data/ai_chat/directories.json        侧栏常用目录项（AI 对话入口列表）
type ChatService struct {
	ctx               context.Context
	sinkHolder               // 事件出口持有器（chat-task:*/chat-approval:* 事件推送），构造注入 + serve 模式经 SetEventSink 切换
	dataDir           string // 存储根目录 data/ai_chat/
	mu                sync.Mutex
	sessions          map[string]*chatSessionRuntime   // 常驻进程注册表（chatSessionID → 运行时）
	turns             map[string]*chatTurnRuntime      // 在途轮次注册表（taskID → 轮；终态/失败即摘除）
	approvals         map[string]*chatApproval         // 待应答审批（requestID → 审批）
	subagents         map[string]string                // 子会话运行时投影（childSessionID → parentSessionID），一子一父、禁成环、不落盘
	delegations       map[string]*chatDelegationRecord // P1 委派幂等表（requestId → 工作记录），纯内存态、不落盘
	answeredQuestions map[string]bool                  // 子会话问题已答标记（child:task:request → true），纯内存态、防重复应答
	dagNodes          map[string]*chatDagNode          // P2 task DAG 依赖注册表（requestId → 节点），与 delegations 同键同锁、终态保留供依赖判定
	eventSeqs         map[string]int                   // per-task 事件业务序号基准（taskID → 已分配最大序号），供状态查询与补发判别
	eventEmitMu       sync.Mutex                       // chat-task:* 发射批次串行锁：公告与原事件连续投递，并发调用不得插队
	procSem           chan struct{}                    // 进程槽位（缓冲 = chatMaxConcurrent），spawn 时非阻塞获取、进程退出归还
	processFactory    chatProcessFactory               // 子进程工厂（测试注入 fake）
	worktreeManager   chatWorktreeManager              // P2 Q1 子会话 worktree 生命周期（测试注入 fake，生产为真实 git 实现）
	mcpIPCs           map[string]*chatMcpIPCServer     // P1 本地 MCP bridge 回环端点（父会话 id → 端点，懒启动，跨会话不串）
	// delegationEnabled P1 委派工具面开关：仅生产装配打开；测试默认关闭，
	// 不启动 IPC 监听（防 goleak 门禁拦截无 close 的存量测试）。
	// closing 关停标志：CloseAll 持 s.mu 置位，delegateTaskInternal 在同一把锁内
	// 检查，保证置位后任何路径（含 DAG 激活重入）都穿过不了 spawn 检查点。
	closing           bool // 关停态，与 s.mu 同锁保护；只增不复位（CloseAll 幂等）
	delegationEnabled bool
	// historySvc 与生产 aiFuncSvc.historySvc 指向同一 data 根的 M4 历史服务，
	// 作为委派路径的可观测依赖：子成本只展示不汇总，委派路径禁止经此入口归档；
	// 测试据同一实例断言零写入（若将来有人在此写子成本，断言必然变红）。
	historySvc *AiTaskHistoryService

	// 生命周期参数（构造时从全局默认取值快照；测试注入短时限改实例字段，
	// 不改全局 var——watchdog goroutine 与测试 defer 恢复全局变量存在竞态窗口）
	idleTimeout  time.Duration // 进程空闲回收时限
	turnTimeout  time.Duration // 单轮执行超时
	scanInterval time.Duration // watchdog 扫描间隔
}

// NewChatService 创建 AI 对话服务。dataDir 为存储根目录（data/ai_chat/）。
func NewChatService(ctx context.Context, dataDir string) *ChatService {
	s := &ChatService{
		ctx:               ctx,
		dataDir:           dataDir,
		sessions:          make(map[string]*chatSessionRuntime),
		turns:             make(map[string]*chatTurnRuntime),
		approvals:         make(map[string]*chatApproval),
		subagents:         make(map[string]string),
		delegations:       make(map[string]*chatDelegationRecord),
		dagNodes:          make(map[string]*chatDagNode),
		answeredQuestions: make(map[string]bool),
		eventSeqs:         make(map[string]int),
		procSem:           make(chan struct{}, chatMaxConcurrent),
		processFactory:    newExecChatProcess,
		worktreeManager:   newGitChatWorktreeManager(),
		mcpIPCs:           make(map[string]*chatMcpIPCServer),
		historySvc:        NewAiTaskHistoryService(filepath.Dir(dataDir)),
		idleTimeout:       chatIdleTimeout,
		turnTimeout:       chatTurnTimeout,
		scanInterval:      chatIdleScanInterval,
	}
	s.SetEventSink(NewWailsEventSink(ctx))
	s.restoreSubagentProjectionFromIndex()
	return s
}

// restoreSubagentProjectionFromIndex 启动重建（DEF-6 子会话落索引）：沿 sessions.json
// 的 ParentID 重建 subagents 内存投影（child→parent）。落盘的只是「父子关系」这一
// 会话元数据（随索引持久化属既有语义），调度态（幂等表/DAG/轮次投影）仍纯内存
// 不落盘——本函数不重建任何运行时表。
// 语义：
//   - 幂等且不覆盖内存已有映射（运行时公告 planSubagentAnnouncementLocked 优先）；
//   - ParentID 链可能被历史数据污染：parent 不在索引、parent==child、链成环的
//     条目只 Warn 跳过（不注册、不崩溃、visited 防环不死循环）；
//   - 仅构造路径调用（单线程，无并发窗口）。
func (s *ChatService) restoreSubagentProjectionFromIndex() {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadIndex()
	if err != nil {
		// loadIndex 对损坏文件已内部备份留底并降级空索引 + Warn；此处 err 仅为
		// 读失败等异常，投影维持空表（与索引降级口径一致，不阻塞服务启动）。
		Logger().Warn("restore subagent projection failed", "err", err)
		return
	}
	byID := make(map[string]*model.ChatSession, len(idx.Sessions))
	for _, sess := range idx.Sessions {
		if sess != nil && sess.ID != "" {
			byID[sess.ID] = sess
		}
	}
	for _, sess := range idx.Sessions {
		if sess == nil || sess.ID == "" || sess.ParentID == "" {
			continue
		}
		if _, exists := s.subagents[sess.ID]; exists {
			continue // 幂等：内存已有映射（运行时公告）优先，不覆盖
		}
		parent := sess.ParentID
		if parent == sess.ID {
			Logger().Warn("chat session parentId self-cycle skipped", "session", sess.ID)
			continue
		}
		if byID[parent] == nil {
			Logger().Warn("chat session parentId missing parent skipped", "session", sess.ID, "parent", parent)
			continue
		}
		// 沿 ParentID 链向上 visited 防环：链上成环（含经本条目回环）时本条目
		// 与其后代一并跳过，防污染投影破坏下游公告/级联语义。
		visited := map[string]bool{sess.ID: true}
		polluted := false
		for cur := parent; cur != ""; {
			if visited[cur] {
				polluted = true
				break
			}
			visited[cur] = true
			next := byID[cur]
			if next == nil {
				break // 链上父节点缺失：链到此终止，不成环
			}
			cur = next.ParentID
		}
		if polluted {
			Logger().Warn("chat session parentId chain cycle skipped", "session", sess.ID, "parent", parent)
			continue
		}
		s.subagents[sess.ID] = parent
	}
}

// setProcessFactory 注入进程工厂（测试用，生产走构造默认值）。
func (s *ChatService) setProcessFactory(f chatProcessFactory) {
	s.processFactory = f
}

// setWorktreeManager 注入 worktree 生命周期实现（测试用，生产走构造默认值）。
// fake 只造精确 childID 目录，不代表共享树降级；真实实现创建/回收均经 git。
func (s *ChatService) setWorktreeManager(m chatWorktreeManager) {
	if m != nil {
		s.worktreeManager = m
	}
}

// EnableDelegation 打开 P1 委派工具面（仅生产装配调用）。打开后首个会话进程
// spawn 时懒启动本地 MCP bridge IPC 端点；测试构造默认关闭，零 IPC 副作用。
func (s *ChatService) EnableDelegation() {
	s.mu.Lock()
	s.delegationEnabled = true
	s.mu.Unlock()
}

// ===== ACP 风格子会话投影（纯运行时态，不落盘）=====

// chatWorkStateForTurn 把在途轮次映射为 ACP 风格工作态：有未决审批时优先
// requires_action（等待用户响应），执行中 running，排队 waiting。轮次不存在
// （查无/断线）返回 unknown——调用方据此保留占位而非重建历史运行态。
// 审批表与轮次表同由 s.mu 保护，调用方须持锁。
func chatWorkStateForTurn(rt *chatSessionRuntime, turn *chatTurnRuntime, approvals map[string]*chatApproval) string {
	if turn == nil {
		return model.ChatWorkStateUnknown
	}
	for _, ap := range approvals {
		if ap.turnID == turn.id {
			return model.ChatWorkStateRequiresAction
		}
	}
	if rt != nil && rt.executing == turn {
		return model.ChatWorkStateRunning
	}
	return model.ChatWorkStateWaiting
}

// chatStopReasonForWorkState 仅 idle 态输出停止原因，其余工作态恒空串。
// 防止 unknown/requires_action 等态携带误导性的终态原因。
func chatStopReasonForWorkState(workState, stopReason string) string {
	if workState != model.ChatWorkStateIdle {
		return ""
	}
	return stopReason
}

// chatRuntimeEventSessionIDs 返回事件投递的 (chatSessionId, sessionId) 维度。
// 普通会话两值相同；子会话 chatSessionId 为父会话、sessionId 为子会话自身，
// 由 emitChatTaskEvent 统一出口在首个子事件时完成父子公告与序号分配。
// 调用方持 s.mu 读取快照、出锁后投递，避免在事件出口内层重入 s.mu。
func chatRuntimeEventSessionIDs(rt *chatSessionRuntime) (string, string) {
	if rt == nil {
		return "", ""
	}
	parent := rt.eventChatSessionID
	if parent == "" {
		parent = rt.chatSessionID
	}
	return parent, rt.chatSessionID
}

// subagentAnnouncement 构造公告载荷（纯函数，不含事件投递）。
// taskId 恒为空串：公告表达的是会话父子关系，不对应某一次对话轮次，
// 前端按 childSessionId 对号，不按 taskId 分派。requestId 为该父子关系
// 对应的委派稳定键（显式公告由 delegateTask 传入，自动公告由事件出口取）。
func subagentAnnouncement(parent, child, requestID string) map[string]any {
	return map[string]any{
		"taskId":          "",
		"chatSessionId":   parent,
		"sessionId":       child,
		"childSessionId":  child,
		"parentSessionId": parent,
		"workState":       model.ChatWorkStateRunning,
		"requestId":       requestID,
	}
}

// planSubagentAnnouncementLocked 在 s.mu 内完成「判定是否需公告 → 登记父子映射」，
// 返回公告载荷（nil = 无需公告）。调用方持 s.mu 且外层已持 eventEmitMu：出 s.mu 后
// 仍在批次锁内连续投递公告与原事件，判定与投递不被并发切开；emit 时 s.mu 已释放。
// 成环检测用 visited 集——映射若被污染成环，裸父链遍历会持 s.mu 死循环；
// 冲突/成环均只 Warn 拒绝，不写映射、不发公告。
func (s *ChatService) planSubagentAnnouncementLocked(parent, child, requestID string) map[string]any {
	if parent == "" || child == "" || parent == child {
		return nil
	}
	if existing, ok := s.subagents[child]; ok {
		if existing == parent {
			return nil // 幂等重公告不重复发事件
		}
		Logger().Warn("subagent parent conflict ignored", "child", child, "existing", existing, "parent", parent)
		return nil
	}
	visited := map[string]bool{}
	for p := parent; p != ""; p = s.subagents[p] {
		if p == child || visited[p] {
			Logger().Warn("subagent cycle rejected", "child", child, "parent", parent)
			return nil
		}
		visited[p] = true
	}
	s.subagents[child] = parent
	return subagentAnnouncement(parent, child, requestID)
}

// announceSubagent 公告子会话，是父子映射的唯一写入口（事件出口与测试直接调用）。
// 锁序恒为 eventEmitMu → s.mu → emitCurrent：判定、登记与投递在同一发射批次内，
// 防止并发调用在「登记完成」与「公告投递」之间抢先投递子事件（公告先行契约）。
func (s *ChatService) announceSubagent(parent, child, requestID string) {
	s.eventEmitMu.Lock()
	defer s.eventEmitMu.Unlock()
	s.mu.Lock()
	announce := s.planSubagentAnnouncementLocked(parent, child, requestID)
	s.mu.Unlock()
	if announce != nil {
		s.emitCurrent("chat-task:subagent", announce)
	}
}

// chatEventTaskID 从 chat-task:* 载荷取 taskId（map 与 done struct 两种形态）。
func chatEventTaskID(payload any) string {
	switch p := payload.(type) {
	case map[string]any:
		if id, ok := p["taskId"].(string); ok {
			return id
		}
	case model.ChatTaskRunResult:
		return p.TaskID
	case *model.ChatTaskRunResult:
		return p.TaskID
	}
	return ""
}

// chatEventRequestIDLocked 取事件的委派身份 requestId（调用方持 s.mu）：
// 优先载荷显式值，其次在途轮次记录；done 发出时轮次已从 s.turns 摘除，
// 故最终回落到幂等表按 taskID 反查（纯内存态，不新增持久化状态）。
// 普通父会话轮次三处均取不到，返回空串保持旧事件形态。
func (s *ChatService) chatEventRequestIDLocked(payload any, taskID string) string {
	switch p := payload.(type) {
	case map[string]any:
		if v, ok := p["requestId"].(string); ok && v != "" {
			return v
		}
	case model.ChatTaskRunResult:
		if p.RequestID != "" {
			return p.RequestID
		}
	case *model.ChatTaskRunResult:
		if p != nil && p.RequestID != "" {
			return p.RequestID
		}
	}
	if taskID == "" {
		return ""
	}
	if turn := s.turns[taskID]; turn != nil && turn.requestID != "" {
		return turn.requestID
	}
	for _, rec := range s.delegations {
		if rec.taskID == taskID {
			return rec.requestID
		}
	}
	return ""
}

// withChatEventMeta 把业务序号与委派身份写入载荷：map 形态原地写入，
// done struct（值/指针）形态写字段并返回拷贝或原指针。两种形态均由
// emitChatTaskEvent 单点调用，禁止调用方自行拼装 chat-task:* 载荷。
func withChatEventMeta(payload any, seq int, requestID string) any {
	switch p := payload.(type) {
	case map[string]any:
		p["eventSeq"] = seq
		p["requestId"] = requestID
	case model.ChatTaskRunResult:
		p.EventSeq = seq
		p.RequestID = requestID
		return p
	case *model.ChatTaskRunResult:
		p.EventSeq = seq
		p.RequestID = requestID
	}
	return payload
}

// emitChatTaskEvent 是 chat-task:* 事件统一出口：同一次调用内完成
// 「判定公告 → 登记映射 → 分配业务序号 → 投递公告 → 投递原事件」。
// 锁序恒为 eventEmitMu → s.mu → emitCurrent：eventEmitMu 为最外层批次锁，判定、
// 登记、序号分配与两次投递不可被并发调用切开——若「登记/分配」留在 s.mu 段、
// 「投递」另取 eventEmitMu，幂等分支会抢先投递原事件且序号与投递顺序脱钩，
// 前端会把乱序帧误判为新纪元。调用方须在 s.mu 之外调用（现有 9 处均先出锁），
// 避免与内层 s.mu 重入。业务序号 per-task 单调递增（不依赖 WSHub seq，
// P0 不改 server/ws.go）；done 发出后回收序号基准（轮次已终态，不再判别补发）。
func (s *ChatService) emitChatTaskEvent(name string, payload any, chatSessionID, sessionID string) {
	taskID := chatEventTaskID(payload)
	s.eventEmitMu.Lock()
	s.mu.Lock()
	// requestId 与 eventSeq 在同一 s.mu 临界区取定：公告与业务事件带同一身份，
	// 轮次摘除后的 done 也能从幂等表反查（见 chatEventRequestIDLocked）。
	requestID := s.chatEventRequestIDLocked(payload, taskID)
	var announce map[string]any
	if sessionID != "" && sessionID != chatSessionID {
		announce = s.planSubagentAnnouncementLocked(chatSessionID, sessionID, requestID)
	}
	seq := 0
	if taskID != "" {
		s.eventSeqs[taskID]++
		seq = s.eventSeqs[taskID]
	}
	s.mu.Unlock()

	if announce != nil {
		s.emitCurrent("chat-task:subagent", announce)
	}
	s.emitCurrent(name, withChatEventMeta(payload, seq, requestID))
	s.eventEmitMu.Unlock()

	if name == "chat-task:done" && taskID != "" {
		s.mu.Lock()
		delete(s.eventSeqs, taskID)
		s.mu.Unlock()
	}
}

// clearSubagentProjectionLocked 删除会话时清理其父子投影（调用方持 s.mu）。
// 传递闭包清理：删除命中节点后，迭代删除 parent 指向已删节点的条目直到不动点，
// 防 P→C1→C2 链删除 P 后 C2 仍指向已删 C1 的幽灵关系。
func (s *ChatService) clearSubagentProjectionLocked(sessionID string) {
	removed := map[string]bool{sessionID: true}
	for {
		changed := false
		for child, parent := range s.subagents {
			if !removed[child] && !removed[parent] {
				continue
			}
			if !removed[child] {
				removed[child] = true
				changed = true
			}
			delete(s.subagents, child)
		}
		if !changed {
			break
		}
	}
}

// collectSubagentDescendantRuntimesLocked 沿 subagents 投影收集以 sessionID 为
// 祖先的全部子会话 id 闭包（含 B→C 孙代传递闭包），返回其中仍在注册表的运行时
// （调用方持 s.mu，须在 clearSubagentProjectionLocked 清理投影之前调用，否则
// 闭包已被清理收集不到）。闭包遍历单点 subagentDescendantIDsLocked。
func (s *ChatService) collectSubagentDescendantRuntimesLocked(sessionID string) []*chatSessionRuntime {
	var rts []*chatSessionRuntime
	for _, childID := range s.subagentDescendantIDsLocked(sessionID) {
		if rt := s.sessions[childID]; rt != nil {
			rts = append(rts, rt)
		}
	}
	return rts
}

// subagentDescendantIDsLocked 沿 subagents 投影收集以 sessionID 为祖先的子会话
// id 闭包（含孙代传递闭包；调用方持 s.mu）。不动点遍历与 clearSubagentProjectionLocked
// 同源语义；不要求子会话有存活运行时——进程已退出的历史子会话消息文件仍可聚合。
// 返回按 childID 字典序升序（同毫秒消息并列时稳定排序的确定序）。
func (s *ChatService) subagentDescendantIDsLocked(sessionID string) []string {
	descendants := map[string]bool{sessionID: true}
	for {
		changed := false
		for child, parent := range s.subagents {
			if descendants[child] || !descendants[parent] {
				continue
			}
			descendants[child] = true
			changed = true
		}
		if !changed {
			break
		}
	}
	ids := make([]string, 0, len(descendants))
	for id := range descendants {
		if id != sessionID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// aggregateChildMessages 把子会话定型消息聚合进父会话读取面（锁外调用；子消息
// 读取经独立短临界区，保持 readMessages 持锁契约）：逐个读子消息文件（文件缺失
// 返回空数组、损坏降级空数组，天然静默跳过），浅拷贝并填 SessionID=childID 来源
// 标记后追加；整体按 Timestamp 稳定升序排序——Timestamp 为消息落盘时刻（即轮次
// 完成时刻），与「定型子消息按完成顺序平铺」契约一致；同毫秒并列时稳定排序保持
// 追加序（父文件内原序在前、子会话间按 childID 字典序）。无子会话时原列表零改动
// （与旧形态逐字段一致）。落盘面零改动：子消息仍只落子会话文件。
func (s *ChatService) aggregateChildMessages(msgs []model.ChatMessage, childIDs []string) []model.ChatMessage {
	if len(childIDs) == 0 {
		return msgs
	}
	appended := false
	for _, childID := range childIDs {
		s.mu.Lock()
		childMsgs, err := s.readMessages(childID)
		s.mu.Unlock()
		if err != nil {
			continue
		}
		for _, m := range childMsgs {
			m.SessionID = childID
			msgs = append(msgs, m)
			appended = true
		}
	}
	if appended {
		sort.SliceStable(msgs, func(i, j int) bool { return msgs[i].Timestamp < msgs[j].Timestamp })
	}
	return msgs
}

// ===== 存储路径 =====

// indexPath 会话索引文件路径（data/ai_chat/sessions.json）。
func (s *ChatService) indexPath() string {
	return filepath.Join(s.dataDir, "sessions.json")
}

// messagesDir 消息目录（data/ai_chat/messages/）。
func (s *ChatService) messagesDir() string {
	return filepath.Join(s.dataDir, "messages")
}

// messagesFilePath 单会话消息文件路径（data/ai_chat/messages/<sessionId>.json）。
func (s *ChatService) messagesFilePath(sessionID string) string {
	return filepath.Join(s.messagesDir(), sessionID+".json")
}

// ===== 会话 CRUD =====

// chatSessionIndex sessions.json 顶层结构（含 schema 版本，迁移预留）。
type chatSessionIndex struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Sessions      []*model.ChatSession `json:"sessions"`
}

// loadIndex 读会话索引。文件不存在返回空索引；损坏时备份原文件后回空索引
// （消息文件仍保留，不因索引损坏丢失对话内容），并 slog.Warn 记录根因。
func (s *ChatService) loadIndex() (*chatSessionIndex, error) {
	idx := &chatSessionIndex{SchemaVersion: chatIndexSchemaVersion}
	if !util.FileExists(s.indexPath()) {
		return idx, nil
	}
	raw, err := os.ReadFile(s.indexPath())
	if err == nil {
		// 解析错误覆写 err：日志须记录真实根因（ReadFile 成功时 err 为 nil，
		// 不覆写则 Warn 落 err=null 丢失定位信息）
		if uerr := json.Unmarshal(raw, idx); uerr != nil {
			err = uerr
		}
	}
	if err == nil {
		return idx, nil
	}
	// 损坏：备份留底后回空索引（读错误与解析错误统一走此分支）
	if raw != nil {
		// 按内容摘要留底：同一份损坏内容反复读取只保留一份备份
		_, _ = util.BackupCorruptFile(s.indexPath(), raw)
	}
	Logger().Warn("chat session index corrupt, fallback to empty index",
		"path", s.indexPath(), "err", err)
	return &chatSessionIndex{SchemaVersion: chatIndexSchemaVersion}, nil
}

// saveIndex 落盘会话索引（原子写，防崩溃截断）。
func (s *ChatService) saveIndex(idx *chatSessionIndex) error {
	idx.SchemaVersion = chatIndexSchemaVersion
	if err := saveChatJSON(s.indexPath(), idx); err != nil {
		return fmt.Errorf("保存会话索引失败: %w", err)
	}
	return nil
}

// CreateChatSession 创建会话并落盘索引。title 为空时默认「新会话」。
func (s *ChatService) CreateChatSession(directoryID, title, cwd string) (*model.ChatSession, error) {
	if strings.TrimSpace(title) == "" {
		title = "新会话"
	}
	now := time.Now()
	sess := &model.ChatSession{
		ID:          fmt.Sprintf("chatsession-%d", now.UnixNano()),
		DirectoryID: directoryID,
		Title:       title,
		Cwd:         cwd,
		CreatedAt:   now.UnixMilli(),
		UpdatedAt:   now.UnixMilli(),
		Messages:    []model.ChatMessage{},
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadIndex()
	if err != nil {
		return nil, err
	}
	idx.Sessions = append(idx.Sessions, sess)
	if err := s.saveIndex(idx); err != nil {
		return nil, err
	}
	return sess, nil
}

// appendSessionIndexEntryLocked 把一条会话元数据追加进索引并落盘（DEF-6 委派子会话
// 落索引的写入单点；调用方持 s.mu，与 CreateChatSession 同一持锁形态——loadIndex/
// saveIndex 自身不取锁，持锁契约由调用方保证）。
func (s *ChatService) appendSessionIndexEntryLocked(sess *model.ChatSession) error {
	idx, err := s.loadIndex()
	if err != nil {
		return err
	}
	idx.Sessions = append(idx.Sessions, sess)
	return s.saveIndex(idx)
}

// removeSessionIndexEntriesLocked 从索引摘除指定会话条目并落盘（调用方持 s.mu）。
// 幂等：无命中不落盘。返回是否发生摘除与落盘错误（摘除发生但落盘失败时调用方
// 须自行定级——内存态不受影响，重启后残留条目按既有降级路径处理）。
func (s *ChatService) removeSessionIndexEntriesLocked(ids map[string]bool) (bool, error) {
	idx, err := s.loadIndex()
	if err != nil {
		return false, err
	}
	kept := idx.Sessions[:0]
	removed := false
	for _, sess := range idx.Sessions {
		if sess != nil && ids[sess.ID] {
			removed = true
			continue
		}
		kept = append(kept, sess)
	}
	if !removed {
		return false, nil
	}
	idx.Sessions = kept
	if err := s.saveIndex(idx); err != nil {
		return true, err
	}
	return true, nil
}

// chatIndexDescendantIDsLocked 沿索引 ParentID 闭包收集以 sessionID 为祖先的后代
// 会话 id（不含自身；调用方持 s.mu）。与内存投影 subagentDescendantIDsLocked 同源
// 语义的不动点遍历：ParentID 链被历史数据污染成环时条目只标记一次，迭代收敛
// 不死循环。返回按 id 字典序升序（与投影闭包同口径的确定序）。
func chatIndexDescendantIDsLocked(idx *chatSessionIndex, sessionID string) []string {
	descendants := map[string]bool{sessionID: true}
	for {
		changed := false
		for _, sess := range idx.Sessions {
			if sess == nil || sess.ID == "" || descendants[sess.ID] ||
				sess.ParentID == "" || !descendants[sess.ParentID] {
				continue
			}
			descendants[sess.ID] = true
			changed = true
		}
		if !changed {
			break
		}
	}
	ids := make([]string, 0, len(descendants))
	for id := range descendants {
		if id != sessionID {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// ListChatSessions 列出指定目录的会话（按最近活跃降序）。
// directoryID 为空返回全部目录的会话。返回项不含消息（轻量列表，
// 消息经 GetChatSession 按需加载）。
func (s *ChatService) ListChatSessions(directoryID string) ([]*model.ChatSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadIndex()
	if err != nil {
		return nil, err
	}
	var list []*model.ChatSession
	for _, sess := range idx.Sessions {
		if sess == nil {
			continue
		}
		// DEF-6：子会话（parentId 非空）不入前端列表——会话列表/统计口径的
		// 过滤单点，子会话只经 GetChatSession 父会话聚合面呈现。
		if sess.ParentID != "" {
			continue
		}
		if directoryID != "" && sess.DirectoryID != directoryID {
			continue
		}
		list = append(list, sess)
	}
	// 最近活跃在前；稳定排序保持同时间戳时的插入序
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].UpdatedAt > list[i].UpdatedAt {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	return list, nil
}

// GetChatSession 读取会话完整内容（元数据 + 消息）。
// 会话不存在返回 ErrCodeChatSessionNotFound；消息文件缺失按空消息处理。
// 父会话读取面聚合（DEF-5）：沿 subagents 投影闭包收集子会话 id，逐个读子消息
// 文件（不存在静默跳过）填 SessionID=子id 来源标记后并入返回列表（落盘面零改动，
// 子消息仍只落子会话文件）；仅父会话详情加载时发生，无新增缓存。
func (s *ChatService) GetChatSession(sessionID string) (*model.ChatSession, error) {
	s.mu.Lock()
	idx, err := s.loadIndex()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	var sess *model.ChatSession
	for _, item := range idx.Sessions {
		if item != nil && item.ID == sessionID {
			sess = item
			break
		}
	}
	if sess == nil {
		s.mu.Unlock()
		return nil, model.NewAppError(model.ErrCodeChatSessionNotFound, "会话不存在或已被删除")
	}
	msgs, err := s.readMessages(sessionID)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	// 子会话投影快照锁内取定（含孙代闭包）；子消息文件 IO 出投影快照临界区，
	// 经 aggregateChildMessages 独立短临界区读取（保持 readMessages 持锁契约）。
	childIDs := s.subagentDescendantIDsLocked(sessionID)
	s.mu.Unlock()

	out := *sess
	out.Messages = s.aggregateChildMessages(msgs, childIDs)
	return &out, nil
}

// DeleteChatSession 删除会话（索引项 + 消息文件）。会话不存在返回 ErrCodeChatSessionNotFound。
func (s *ChatService) DeleteChatSession(sessionID string) error {
	s.mu.Lock()
	idx, err := s.loadIndex()
	if err != nil {
		s.mu.Unlock()
		return err
	}
	found := false
	// DEF-6 持久化级联：沿索引 ParentID 闭包收集全部后代条目 id（与内存投影
	// subagentDescendantIDsLocked 同源语义），与被删会话条目一并摘除——若只删父
	// 条目，重启后 restoreSubagentProjectionFromIndex 会沿残留子条目重建指向已删
	// 父会话的幽灵投影（删条目后重启不再重建投影，双向一致）。
	indexDescendants := chatIndexDescendantIDsLocked(idx, sessionID)
	removed := map[string]bool{sessionID: true}
	for _, id := range indexDescendants {
		removed[id] = true
	}
	kept := idx.Sessions[:0]
	for _, sess := range idx.Sessions {
		if sess != nil && removed[sess.ID] {
			if sess.ID == sessionID {
				found = true
			}
			continue
		}
		kept = append(kept, sess)
	}
	if !found {
		s.mu.Unlock()
		return model.NewAppError(model.ErrCodeChatSessionNotFound, "会话不存在或已被删除")
	}
	idx.Sessions = kept
	if err := s.saveIndex(idx); err != nil {
		s.mu.Unlock()
		return err
	}
	// 多会话并行模型：终止该会话常驻进程（在途轮次失败收尾、未决审批清理、
	// 进程槽位归还由 pump 收尾统一处理）；进程不存在（从未对话/已空闲回收）时无操作。
	// 先摘索引再杀进程：进程收尾的落盘路径会话已不可见，按 SessionNotFound 预期降级。
	rt := s.sessions[sessionID]
	// 父会话删除级联（2026-12-13 DEF-4）：在清理投影之前沿 subagents 投影收集以
	// 被删会话为祖先的全部子会话运行时（含孙代传递闭包），出锁后逐个 kill——
	// 防在途子会话进程成孤儿（worktree 滞留、占进程槽位）；Kill 后 pump
	// sessionProcessExit 既有收尾链自动回收子会话 worktree，不新写回收分支。
	childRts := s.collectSubagentDescendantRuntimesLocked(sessionID)
	// 会话删除时清理其父子投影（父或子任一命中），防已删会话残留幽灵关系。
	s.clearSubagentProjectionLocked(sessionID)
	s.mu.Unlock()
	if rt != nil {
		s.killSession(rt, "会话删除")
	}
	for _, childRt := range childRts {
		s.killSession(childRt, "父会话删除级联")
	}
	// 消息文件删除失败仅记录（索引已删，残留文件无消费方，下次同 id 概率趋零）。
	// DEF-6：子会话消息文件随持久化级联一并删除（缺失跳过、失败仅 Warn，与父文件
	// 同一降级口径）。
	for _, id := range append([]string{sessionID}, indexDescendants...) {
		if err := os.Remove(s.messagesFilePath(id)); err != nil && !os.IsNotExist(err) {
			Logger().Warn("delete chat messages file failed", "session", id, "err", err)
		}
	}
	return nil
}

// UpdateChatSessionTitle 修改会话标题并刷新活跃时间。
func (s *ChatService) UpdateChatSessionTitle(sessionID, title string) error {
	return s.updateSessionMeta(sessionID, func(sess *model.ChatSession) {
		sess.Title = title
	})
}

// updateSessionMeta 更新单个会话元数据（持锁调用形态，fn 内改字段后统一落盘）。
// UpdatedAt 统一刷新为当前时间（任何元数据变更都视为会话活跃）。
func (s *ChatService) updateSessionMeta(sessionID string, fn func(sess *model.ChatSession)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadIndex()
	if err != nil {
		return err
	}
	for _, sess := range idx.Sessions {
		if sess != nil && sess.ID == sessionID {
			fn(sess)
			sess.UpdatedAt = time.Now().UnixMilli()
			return s.saveIndex(idx)
		}
	}
	return model.NewAppError(model.ErrCodeChatSessionNotFound, "会话不存在或已被删除")
}

// ===== 目录项 CRUD（AI 对话侧栏常用目录）=====

// chatDirectorySchemaVersion directories.json 当前 schema 版本（迁移预留）。
const chatDirectorySchemaVersion = 1

// chatDirectoryIndex directories.json 顶层结构。
type chatDirectoryIndex struct {
	SchemaVersion int                    `json:"schemaVersion"`
	Directories   []*model.ChatDirectory `json:"directories"`
}

// directoriesPath 目录项索引文件路径（data/ai_chat/directories.json）。
func (s *ChatService) directoriesPath() string {
	return filepath.Join(s.dataDir, "directories.json")
}

// loadDirectoriesIndex 读目录项索引。文件不存在返回空索引；损坏时备份原文件后
// 回空索引（与会话索引同款降级，不阻塞使用），并 slog.Warn 记录根因。
func (s *ChatService) loadDirectoriesIndex() (*chatDirectoryIndex, error) {
	idx := &chatDirectoryIndex{SchemaVersion: chatDirectorySchemaVersion}
	if !util.FileExists(s.directoriesPath()) {
		return idx, nil
	}
	raw, err := os.ReadFile(s.directoriesPath())
	if err == nil {
		// 解析错误覆写 err：保证 Warn 记录真实根因（同 loadIndex）
		if uerr := json.Unmarshal(raw, idx); uerr != nil {
			err = uerr
		}
	}
	if err == nil {
		return idx, nil
	}
	if raw != nil {
		// 按内容摘要留底：同一份损坏内容反复读取只保留一份备份
		_, _ = util.BackupCorruptFile(s.directoriesPath(), raw)
	}
	Logger().Warn("chat directory index corrupt, fallback to empty index",
		"path", s.directoriesPath(), "err", err)
	return &chatDirectoryIndex{SchemaVersion: chatDirectorySchemaVersion}, nil
}

// saveDirectoriesIndex 落盘目录项索引（原子写，防崩溃截断）。
func (s *ChatService) saveDirectoriesIndex(idx *chatDirectoryIndex) error {
	idx.SchemaVersion = chatDirectorySchemaVersion
	if err := saveChatJSON(s.directoriesPath(), idx); err != nil {
		return fmt.Errorf("保存目录列表失败: %w", err)
	}
	return nil
}

// chatDirectoryKey 目录去重键：小写 + 正斜杠归一。Windows 路径大小写不敏感，
// 前端 containsPath 已按小写比较，后端去重键同样归一，避免同路径不同大小写
// 产生重复目录项。
func chatDirectoryKey(path string) string {
	return strings.ToLower(filepath.ToSlash(path))
}

// AddChatDirectory 添加常用目录项。displayName 为空时取路径末段目录名。
// 路径须为已存在的目录（claude 子进程以此为 cwd）；重复添加（去重键相同，
// 大小写不敏感）返回既有项（幂等，前端提前查重给提示，此处兜底不产生重复项）。
func (s *ChatService) AddChatDirectory(path, displayName string) (*model.ChatDirectory, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("目录路径不能为空")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("目录不存在: %s", path)
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = filepath.Base(absPath)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadDirectoriesIndex()
	if err != nil {
		return nil, err
	}
	dedupeKey := chatDirectoryKey(absPath)
	for _, dir := range idx.Directories {
		if dir != nil && chatDirectoryKey(dir.Path) == dedupeKey {
			return dir, nil
		}
	}
	now := time.Now()
	item := &model.ChatDirectory{
		ID:          fmt.Sprintf("chatdir-%d", now.UnixNano()),
		Path:        absPath,
		DisplayName: displayName,
		SortOrder:   len(idx.Directories),
		CreatedAt:   now.UnixMilli(),
	}
	idx.Directories = append(idx.Directories, item)
	if err := s.saveDirectoriesIndex(idx); err != nil {
		return nil, err
	}
	return item, nil
}

// ListChatDirectories 列出常用目录项（按 SortOrder 升序，稳定排序保持同序插入位）。
func (s *ChatService) ListChatDirectories() ([]*model.ChatDirectory, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadDirectoriesIndex()
	if err != nil {
		return nil, err
	}
	list := make([]*model.ChatDirectory, 0, len(idx.Directories))
	for _, dir := range idx.Directories {
		if dir != nil {
			list = append(list, dir)
		}
	}
	for i := 0; i < len(list); i++ {
		for j := i + 1; j < len(list); j++ {
			if list[j].SortOrder < list[i].SortOrder {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	return list, nil
}

// UpdateChatDirectory 修改目录项显示名。项不存在返回错误。
func (s *ChatService) UpdateChatDirectory(id, displayName string) error {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		return fmt.Errorf("显示名称不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadDirectoriesIndex()
	if err != nil {
		return err
	}
	for _, dir := range idx.Directories {
		if dir != nil && dir.ID == id {
			dir.DisplayName = displayName
			return s.saveDirectoriesIndex(idx)
		}
	}
	return fmt.Errorf("目录项不存在")
}

// RemoveChatDirectory 移除目录项。项不存在返回错误（幂等性由前端确认交互保证）。
func (s *ChatService) RemoveChatDirectory(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadDirectoriesIndex()
	if err != nil {
		return err
	}
	found := false
	kept := idx.Directories[:0]
	for _, dir := range idx.Directories {
		if dir != nil && dir.ID == id {
			found = true
			continue
		}
		kept = append(kept, dir)
	}
	if !found {
		return fmt.Errorf("目录项不存在")
	}
	idx.Directories = kept
	return s.saveDirectoriesIndex(idx)
}

// ReorderChatDirectories 按 ids 顺序重写目录项 SortOrder（侧栏拖拽重排持久化）。
// ids 未覆盖的项（防御局部更新）按原相对顺序排尾部；最终 SortOrder 归一为
// 0..n-1，避免新旧序号交错产生并列排序歧义。
func (s *ChatService) ReorderChatDirectories(ids []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, err := s.loadDirectoriesIndex()
	if err != nil {
		return err
	}
	pos := make(map[string]int, len(ids))
	for i, id := range ids {
		pos[id] = i
	}
	byID := make(map[string]*model.ChatDirectory, len(idx.Directories))
	var rest []*model.ChatDirectory
	for _, dir := range idx.Directories {
		if dir == nil {
			continue
		}
		if _, ok := pos[dir.ID]; ok {
			byID[dir.ID] = dir
		} else {
			rest = append(rest, dir)
		}
	}
	// 按 ids 顺序取项（重复 id 经 delete 防御只取一次）；
	// rest 保持文件序（即既有 SortOrder 升序）稳定排尾部
	ordered := make([]*model.ChatDirectory, 0, len(idx.Directories))
	for _, id := range ids {
		if dir, ok := byID[id]; ok {
			ordered = append(ordered, dir)
			delete(byID, id)
		}
	}
	ordered = append(ordered, rest...)
	for i, dir := range ordered {
		dir.SortOrder = i
	}
	return s.saveDirectoriesIndex(idx)
}

// ===== 消息持久化 =====

// readMessages 读单会话消息数组（文件不存在或为空返回空数组非 nil）。
// 调用方须持 s.mu（与 appendMessages 写互斥）。
func (s *ChatService) readMessages(sessionID string) ([]model.ChatMessage, error) {
	path := s.messagesFilePath(sessionID)
	if !util.FileExists(path) {
		return []model.ChatMessage{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取会话消息失败: %w", err)
	}
	var msgs []model.ChatMessage
	if err := json.Unmarshal(raw, &msgs); err != nil {
		// 消息损坏：备份留底后按空数组降级（对话历史不可恢复但功能可用）
		Logger().Warn("chat messages file corrupt, fallback to empty",
			"path", path, "err", err)
		// 按内容摘要留底：同一份损坏内容反复读取只保留一份备份
		_, _ = util.BackupCorruptFile(path, raw)
		return []model.ChatMessage{}, nil
	}
	if msgs == nil {
		msgs = []model.ChatMessage{}
	}
	return msgs, nil
}

// appendMessages 追加消息到会话消息文件（读-合并-整体写回）。
func (s *ChatService) appendMessages(sessionID string, msgs ...model.ChatMessage) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, err := s.readMessages(sessionID)
	if err != nil {
		return err
	}
	existing = append(existing, msgs...)
	if err := saveChatJSON(s.messagesFilePath(sessionID), existing); err != nil {
		return fmt.Errorf("写入会话消息失败: %w", err)
	}
	return nil
}

// ===== 对话执行 =====

// chatQuestionPreamble 首轮注入 claude prompt 的交互环境声明：headless -p 模式
// 下 AskUserQuestion 工具不渲染界面且被自动应答（模型拿不到真实选择），已通过
// --disallowedTools 禁用；此处约定模型以 chat-question 代码块承载选择题，
// WorkBench 前端将其渲染为可点选卡片，用户选择结果作为下一条用户消息回传。
// 仅首轮注入（--resume 续轮上下文已含本声明，重复注入徒增 token）。
const chatQuestionPreamble = `【交互环境说明】你运行在非交互对话环境中，AskUserQuestion 工具已被禁用。当你需要用户在有限选项中做单选或多选决策时，不要用文字罗列选项让用户打字回复，而是输出一个 chat-question 代码块并立即结束本轮回复（代码块之后不要再输出任何内容），用户会在交互卡片上点选，选择结果将作为下一条消息发给你。代码块格式（JSON，questions 数组支持一次提出多个问题）：
` + "```chat-question" + `
{"questions":[{"question":"问题文本","options":[{"label":"选项一"},{"label":"选项二"}],"multiSelect":false}]}
` + "```" + `
不需要用户选择时正常对话，不要输出该代码块。`

// buildChatArgs 组装 claude 持续会话进程命令参数（纯函数，便于单测）。
// 形态：-p --input-format stream-json --output-format stream-json --verbose
// [--resume <sid>] [--permission-mode <mode>] [--model <model>]
// --disallowedTools AskUserQuestion --permission-prompt-tool stdio。
//   - -p + --input-format stream-json：流式输入模式必须配 -p（CLI 硬约束），
//     进程长驻；prompt 不走命令行，经 stdin 逐条写入（advanceSession）。
//   - --resume：重启/恢复场景续 claude 上下文（claudeSessionID 来自会话元数据
//     或 init/result 事件；首轮新会话不传）。
//   - --permission-mode：恒传（空串归一为 default）。「默认」也必须显式传——
//     省略参数会让 CLI 继承用户全局 ~/.claude/settings.json 的
//     permissions.defaultMode（如 auto 走 classifier 判安全，不下发 can_use_tool
//     审批请求，审批协议被静默绕过；2026-10-23 真机缺陷）；CLI flag 优先级高于
//     settings defaultMode，显式 default 保证「标准审批」语义不被全局配置覆盖。
//     spawn 快照，变更且空闲时重启进程。
//   - --model：仅非空时追加（空 = claude 默认模型）。
//   - --disallowedTools AskUserQuestion：headless 流式下该工具仍被 CLI 自动应答
//     （模型基于「用户未作答」的错误前提继续输出），禁用后配合首条消息声明
//     （chatQuestionPreamble）引导模型改用 chat-question 代码块承载选择题。
//   - --permission-prompt-tool stdio：开启权限审批控制协议（control_request/
//     can_use_tool 经 stdout 下发、control_response 经 stdin 应答）。**漏配 =
//     审批静默自动拒绝**（无任何报错，CLI 直接走 permission_denied，模型自行放弃），
//     参数组装必须单点维护、禁止在任何调用点旁路重建参数。
func buildChatArgs(resumeSessionID, permissionMode, modelName string) []string {
	return buildChatArgsBase(resumeSessionID, permissionMode, modelName)
}

// buildChatArgsWithMCP 在基础参数上追加 --mcp-config <内联 JSON>。
// mcpConfig 为空时不追加（普通对话/既有测试零影响）；非空时按 AI 功能域先例
// （service/ai_function.go:1683）原样作为内联 JSON 参数追加。Spike 已验证该参数
// 与长驻 stream-json + --permission-prompt-tool stdio 三者兼容。
// 注意：--mcp-config 需在参数列表末尾追加，避免与 --resume/--model 等成对参数混淆。
func buildChatArgsWithMCP(resumeSessionID, permissionMode, modelName, mcpConfig string) []string {
	args := buildChatArgsBase(resumeSessionID, permissionMode, modelName)
	if strings.TrimSpace(mcpConfig) != "" {
		args = append(args, "--mcp-config", mcpConfig)
	}
	return args
}

// buildChatArgsBase 参数组装唯一真相源（buildChatArgs 与 buildChatArgsWithMCP
// 共用），避免复制粘贴导致审批协议开关漂移。
func buildChatArgsBase(resumeSessionID, permissionMode, modelName string) []string {
	args := []string{"-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}
	if resumeSessionID != "" {
		args = append(args, "--resume", resumeSessionID)
	}
	// 权限模式恒传：空串（老数据/未选）归一为 default，「默认」也显式传参，
	// 防止 CLI 继承用户全局 settings 的 defaultMode（auto 等）绕过审批协议。
	mode := permissionMode
	if mode == "" {
		mode = model.ChatPermissionModeDefault
	}
	args = append(args, "--permission-mode", mode)
	if modelName != "" {
		args = append(args, "--model", modelName)
	}
	args = append(args, "--disallowedTools", "AskUserQuestion", "--permission-prompt-tool", "stdio")
	return args
}

// writeChatStdinLine 向 claude stdin 写入一行协议消息（stream-json input /
// control 协议均为按行分隔的 JSON）。
func writeChatStdinLine(w io.Writer, line string) error {
	_, err := io.WriteString(w, line+"\n")
	return err
}

// chatUserStdinLine 构造写入 claude stdin 的 user 消息行（stream-json input
// 协议实测载荷形态：content 为 text 块数组，parent_tool_use_id 恒 null）。
func chatUserStdinLine(text string) string {
	payload := map[string]any{
		"type": "user",
		"message": map[string]any{
			"role":    "user",
			"content": []map[string]any{{"type": "text", "text": text}},
		},
		"parent_tool_use_id": nil,
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// chatControlResponseLine 构造 control_response 应答行（权限审批 allow/deny
// 双形态，按 request_id 匹配）。allow 恒回传 updatedInput（原 input 原样透传）——
// 旧版 CLI 对 allow 缺 updatedInput 判校验错误拒绝。
func chatControlResponseLine(requestID string, allow bool, denyMessage string, updatedInput map[string]any) string {
	inner := map[string]any{}
	if allow {
		inner["behavior"] = "allow"
		inner["updatedInput"] = updatedInput
	} else {
		inner["behavior"] = "deny"
		inner["message"] = denyMessage
	}
	payload := map[string]any{
		"type": "control_response",
		"response": map[string]any{
			"subtype":    "success",
			"request_id": requestID,
			"response":   inner,
		},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// chatInterruptLine 构造 interrupt 控制请求行（中断当前执行轮，CLI 回执后
// 被中断轮以 error_during_execution result 收尾）。
func chatInterruptLine(requestID string) string {
	payload := map[string]any{
		"type":       "control_request",
		"request_id": requestID,
		"request":    map[string]any{"subtype": "interrupt"},
	}
	b, _ := json.Marshal(payload)
	return string(b)
}

// RunChat 向会话提交一轮对话：把 prompt 写入该会话常驻 claude 进程的 stdin
// （进程未起则先 spawn），流式解析回复并推送 chat-task:* 事件。
// 返回任务 id（供事件对号与取消）；进程无法启动同步报错。
//
// 运行中插话（排队注入）：同会话已有执行/排队轮次时不再拒绝（原
// ErrCodeChatInProgress 语义退役），轮次进入该会话的 Go 侧 FIFO 队列，前序轮
// result 后依序写入 stdin——CLI 侧轮次天然逐轮串行，--resume 上下文与消息文件
// 写入不交错；前序轮 result 前取消可直接摘除（CancelChatTask）。
//
// 事件序列（每轮）：chat-task:queued → chat-task:started → chat-task:output（增量）
// → chat-task:done（ChatTaskRunResult，含全文回复与 claude session id）。
// started 由 advanceSession 在写 stdin 之前投递，output 只能由 stdin 写入后的子进程
// 响应触发，故 started 恒先于 output（高负载下亦成立）。
func (s *ChatService) RunChat(chatSessionID, prompt, permissionMode, modelName string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", model.NewAppError(model.ErrCodeChatEmptyPrompt, "对话内容不能为空")
	}
	// 空串权限模式（老数据/未选）归一为 default：spawn 快照比较（下方变更检测）
	// 与 buildChatArgs 显式传参共用同一口径，空串与 default 等价不触发空闲重启。
	if permissionMode == "" {
		permissionMode = model.ChatPermissionModeDefault
	}
	sess, err := s.GetChatSession(chatSessionID)
	if err != nil {
		return "", err
	}
	// 启动命令配置取持久化设置（切换即保存，此处读最新值；GetChatSettings
	// 内部持锁，须在下方 s.mu.Lock 前调用）
	launcher := strings.TrimSpace(s.GetChatSettings().Launcher)

	// P2 Q1：子会话进程退出后独占 worktree 已回收，sess.Cwd 仍是该路径；
	// respawn 须按同一创建契约重建，不能拿已删除目录直接 spawn。
	spawnCwd := sess.Cwd
	var wtPath string

	s.mu.Lock()
	rt := s.sessions[chatSessionID]
	if rt != nil && (rt.permissionMode != permissionMode || rt.modelName != modelName || rt.launcher != launcher) && rt.executing == nil && len(rt.queue) == 0 {
		// 权限模式/模型/启动命令变更且进程空闲：优雅重启（spawn 参数为启动快照，
		// 运行中无法变更）；忙时（执行轮/排队轮存在）沿用旧参数继续，不中断在途对话。
		s.mu.Unlock()
		s.restartSessionIdle(rt)
		s.mu.Lock()
		rt = s.sessions[chatSessionID]
	}
	if rt == nil {
		// 进程槽位非阻塞获取：达到上限直接报错引导用户（常驻进程排队等待
		// 意味着槽位被长期占用，不做排队）
		select {
		case s.procSem <- struct{}{}:
		default:
			s.mu.Unlock()
			return "", model.NewAppError(model.ErrCodeChatProcessLimit,
				fmt.Sprintf("同时活跃的对话进程已达上限（%d），请等待其他会话空闲后再发送", chatMaxConcurrent))
		}
		// 仅首次创建的调用方负责建目录；并发双检避免重复 git worktree add。
		respawnRoot := ""
		if rt == nil {
			respawnRoot = chatWorktreeRespawnRoot(sess.Cwd, chatSessionID)
		}
		if respawnRoot != "" {
			s.mu.Unlock()
			created, wtErr := s.worktreeManager.Create(respawnRoot, chatSessionID)
			s.mu.Lock()
			if wtErr != nil {
				<-s.procSem
				s.mu.Unlock()
				return "", wtErr
			}
			spawnCwd, wtPath = created, created
			if cur := s.sessions[chatSessionID]; cur != nil {
				// 并发下另一路径已建好 rt：本轮登记的目录无人接管，回收并沿用既有 rt。
				s.mu.Unlock()
				s.removeChatWorktree(created)
				s.mu.Lock()
				rt = s.sessions[chatSessionID]
			}
		}
		if rt == nil {
			rt = &chatSessionRuntime{
				chatSessionID:      chatSessionID,
				eventChatSessionID: s.subagents[chatSessionID], // 子会话 respawn 保留父子事件投影
				cwd:                spawnCwd,
				worktreePath:       wtPath,
				permissionMode:     permissionMode,
				modelName:          modelName,
				launcher:           launcher,
				claudeSessionID:    sess.ClaudeSessionID, // 预载会话元数据：respawn 自动 --resume；空 = claude 会话首条消息
				lastActive:         time.Now(),
			}
			s.sessions[chatSessionID] = rt
		}
	}
	turn := &chatTurnRuntime{
		id:            newChatTaskID(),
		chatSessionID: chatSessionID,
		prompt:        prompt,
	}
	rt.queue = append(rt.queue, turn)
	s.turns[turn.id] = turn
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()
	s.emitChatTaskEvent("chat-task:queued", map[string]any{
		"taskId":        turn.id,
		"chatSessionId": eventChatSessionID,
		"sessionId":     eventSessionID,
		"workState":     model.ChatWorkStateWaiting,
	}, eventChatSessionID, eventSessionID)

	s.mu.Lock()
	if rt.proc == nil {
		// 启动命令解析（launcher 空 = 默认 claude 现行为）：解析为纯文件系统
		// 操作持锁安全；解析失败与 spawn 失败同路清理（下方），错误原样透出
		//（ResolveChatCommand 已含配置值中文说明，不再叠「启动 claude 失败」包装）
		launchName, launchPrefix, resolveErr := chatCommandResolver(rt.launcher)
		var spawnErr error
		if resolveErr == nil {
			spawnErr = s.spawnSessionProcess(rt, spawnCwd, launchName, launchPrefix)
		}
		if resolveErr != nil || spawnErr != nil {
			// 启动失败：摘注册表、归还槽位；调用方本轮同步报错（不发 done，
			// 与既有启动失败契约一致），同进程其他排队轮次发 done 收尾
			if cur := s.sessions[chatSessionID]; cur == rt {
				delete(s.sessions, chatSessionID)
			}
			queued := rt.queue
			rt.queue = nil
			eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
			for _, t := range queued {
				delete(s.turns, t.id)
			}
			// 当前轮不发 done（同步报错给调用方），回收其业务序号基准防长期驻留
			delete(s.eventSeqs, turn.id)
			rt.semRelease.Do(func() { <-s.procSem })
			s.mu.Unlock()
			failErr := resolveErr
			if failErr == nil {
				failErr = fmt.Errorf("启动 claude 失败（请确认已安装并在 PATH 中）: %w", spawnErr)
			}
			for _, t := range queued {
				if t.id == turn.id {
					continue
				}
				s.emitChatTaskEvent("chat-task:done", model.ChatTaskRunResult{
					TaskID: t.id, ChatSessionID: eventChatSessionID, SessionID: eventSessionID,
					WorkState: model.ChatWorkStateIdle, Error: failErr.Error(),
					StopReason: model.ChatStopReasonError,
				}, eventChatSessionID, eventSessionID)
			}
			return "", failErr
		}
	}
	s.mu.Unlock()

	if err := s.advanceSession(rt); err != nil {
		// stdin 写入失败（进程已死）：该轮已发 done 失败收尾，同步报错给调用方
		return "", err
	}
	return turn.id, nil
}

// CancelChatTask 取消对话轮次，区分两态：
//   - 排队中（Go 侧队列，尚未写 stdin）：从队列摘除并立即 emit done（canceled），
//     该轮 user 消息不落盘（排队取消不留痕）
//   - 执行中：标记 canceled 并向 claude stdin 发送 interrupt 控制请求，被中断轮
//     以 error_during_execution result 收尾（finishExecutingTurn 按 canceled
//     优先级构造 done，部分回复保留入档）；interrupt 写入失败（进程已死）时
//     轮次由 pump 收尾兜底
//
// 幂等：重复取消直接返回 true，不重复发 interrupt、不重复 emit done。
func (s *ChatService) CancelChatTask(taskID string) bool {
	return s.cancelChatTask(taskID, true)
}

// cancelChatTask 取消轮次内部实现。cascade=false 用于父取消级联的直接子：
// 被级联的子轮次不再递归取消其自己的直接子（「不等待的后代继续」契约）。
func (s *ChatService) cancelChatTask(taskID string, cascade bool) bool {
	s.mu.Lock()
	turn, ok := s.turns[taskID]
	if !ok {
		s.mu.Unlock()
		return false
	}
	if turn.canceled {
		// 已取消过（interrupt 已发或排队已摘除），幂等返回
		s.mu.Unlock()
		return true
	}
	turn.canceled = true
	rt := s.sessions[turn.chatSessionID]
	executing := rt != nil && rt.executing == turn
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	if rt == nil {
		eventChatSessionID, eventSessionID = turn.chatSessionID, turn.chatSessionID
	}
	parentForCascade := turn.chatSessionID
	if !executing {
		// 排队中：从队列摘除并出锁后发 done
		if rt != nil {
			kept := rt.queue[:0]
			for _, t := range rt.queue {
				if t.id != taskID {
					kept = append(kept, t)
				}
			}
			rt.queue = kept
		}
		delete(s.turns, taskID)
		s.mu.Unlock()
		s.emitChatTaskEvent("chat-task:done", model.ChatTaskRunResult{
			TaskID:        taskID,
			ChatSessionID: eventChatSessionID,
			SessionID:     eventSessionID,
			WorkState:     model.ChatWorkStateIdle,
			Canceled:      true,
			Error:         "已取消（排队中）",
			StopReason:    model.ChatStopReasonCancelled,
		}, eventChatSessionID, eventSessionID)
		s.finishDelegationForTurn(rt, taskID, "", true, "已取消（排队中）")
		if cascade {
			// 父轮取消：仅级联排队中或 requires_action 的直接子（孙辈不等待）。
			s.cancelWaitingDirectSubagents(parentForCascade)
		}
		return true
	}
	// 执行中：发 interrupt 中断当前轮（CLI 回执后 result 收尾）
	stdin := rt.stdin
	s.mu.Unlock()
	if stdin != nil {
		if err := writeChatStdinLine(stdin, chatInterruptLine("chat-cancel-"+taskID)); err != nil {
			// 进程已死：轮次由 pump 收尾（finishExecutingTurn 读 canceled 标记）
			Logger().Warn("send chat interrupt failed", "task", taskID, "err", err)
		}
	}
	// 被级联的直接子（cascade=false）：未决审批立即经既有 settleApprovals
	// deny 并发出 chat-approval:cancelled，不等待 CLI result 才撤前端弹窗
	//（归档 PRD 9.3「审批取消」契约）。父轮自身取消仍由 finishExecutingTurn
	// 在 result 收尾时 deny，保持既有公共取消行为不变。
	if !cascade {
		s.settleApprovals(rt.chatSessionID, taskID, "子任务已取消，未决审批已失效")
	}
	// 执行中的父轮取消：未决审批由 finishExecutingTurn 的 settleApprovals
	// 自动 deny；此处只级联等待中的直接子，并立即回填幂等表（不等待 result）。
	if cascade {
		s.cancelWaitingDirectSubagents(parentForCascade)
	}
	s.finishDelegationForTurn(rt, taskID, "", true, "已取消")
	return true
}

// GetChatTaskState 查询对话轮次状态（前端恢复/轮询兜底用）。
// 轮次不存在返回 nil（兼容旧调用方）；断线恢复的 unknown 表达由前端在
// ListChatActiveTasks 查无分支落地（不新增 App 方法，方法签名与 wailsjs 三处零变更）。
// WorkState 为真相源：有未决审批时 requires_action，执行中 running，排队 waiting。
func (s *ChatService) GetChatTaskState(taskID string) *model.ChatTaskState {
	s.mu.Lock()
	defer s.mu.Unlock()
	turn, ok := s.turns[taskID]
	if !ok {
		return nil
	}
	rt := s.sessions[turn.chatSessionID]
	// 父口径：ChatSessionID 为事件投影父会话（子轮次为父 id），
	// SessionID 为轮次真实归属会话（子轮次为子 id）。面板按父会话切回时
	// 才能恢复子轮次，同时保留来源展示所需的真实 sessionId。
	eventChatSessionID, _ := chatRuntimeEventSessionIDs(rt)
	if eventChatSessionID == "" {
		eventChatSessionID = turn.chatSessionID
	}
	executing := rt != nil && rt.executing == turn
	workState := chatWorkStateForTurn(rt, turn, s.approvals)
	return &model.ChatTaskState{
		TaskID:          turn.id,
		ChatSessionID:   eventChatSessionID,
		Running:         executing,
		Queued:          !executing,
		ClaudeSessionID: turn.claudeSessionID,
		Reply:           turn.reply.String(),
		StartedAt:       turn.startedAt.UnixMilli(),
		WorkState:       workState,
		SessionID:       turn.chatSessionID,
		// EventSeq 为事件出口已分配的 per-task 最大序号，前端恢复后按此基准
		// 忽略浏览器 WS resume 补发的历史帧（不依赖 WSHub seq）。
		EventSeq: s.eventSeqs[taskID],
		// RequestID 为委派稳定键，前端据此与 eventSeq 组成二维补发判别键。
		RequestID: turn.requestID,
		// StopReason 仅在 idle 有效，在途表不会返回 idle，故恒空（零值）。
	}
}

// ListChatActiveTasks 列出会话全部在途轮次（排队+执行中，按开始时间升序），
// 前端面板切回时恢复任务态用（持续会话下同一会话可有多条在途轮次，
// 单任务查询 GetChatTaskState 不再够用）。chatSessionID 为空返回全部会话。
// DEF-9 恢复副作用：返回前把该范围的在册未决审批逐条重发 chat-approval:request
// 事件（经既有事件出口，载荷形态与 registerApproval 首次注册完全一致），使前端
// approvalQueue 重建、弹窗走既有 W6 调度。范围口径：空 id=全部；非空=该会话
// 及其子会话审批（审批发起会话 chatSessionID / 来源会话 sourceSessionID 双维度
// 判定 + subagents 投影后代闭包，与前端子审批按父视图展示的投影口径一致）。
// 语义约束：
//   - 本方法是恢复专用入口（前端 restoreChatTaskState 调用），重复调用会重复
//     重发——前端按 requestId 去重兜底（DEF-9 前端段）；
//   - 只重发 s.approvals 在册条目：审批表即未决集，轮次已收尾/进程已退出的
//     审批已被 settleApprovals 摘除，不存在「重发陈旧审批」；快照后逐条重持
//     s.mu 复核仍在册才发射（复核-发射间隙的残余窗口由前端已失效降级兜底）；
//   - 重发顺序按 requestID 字典序（首次注册为事件到达自然序，恢复重发无时间
//     基准，取确定序保证前端队列可复现）。
func (s *ChatService) ListChatActiveTasks(chatSessionID string) []model.ChatTaskState {
	s.mu.Lock()
	list := make([]*chatTurnRuntime, 0, len(s.turns))
	for _, turn := range s.turns {
		if chatSessionID != "" {
			// 与 GetChatTaskState 同父口径：子轮次按父会话过滤，按父会话
			// 切回面板才能恢复；空 id 返回全部会话（含子轮次）。
			parent, _ := chatRuntimeEventSessionIDs(s.sessions[turn.chatSessionID])
			if parent == "" {
				parent = turn.chatSessionID
			}
			if parent != chatSessionID {
				continue
			}
		}
		list = append(list, turn)
	}
	// DEF-9：审批恢复快照锁内取定（与轮次过滤同一锁窗口）；后代闭包一次算定，
	// 避免逐审批重复遍历投影。
	var pending []*chatApproval
	if chatSessionID == "" {
		for _, ap := range s.approvals {
			pending = append(pending, ap)
		}
	} else {
		scope := map[string]bool{chatSessionID: true}
		for _, desc := range s.subagentDescendantIDsLocked(chatSessionID) {
			scope[desc] = true
		}
		for _, ap := range s.approvals {
			if scope[ap.chatSessionID] || ap.sourceSessionID == chatSessionID {
				pending = append(pending, ap)
			}
		}
	}
	sort.Slice(pending, func(i, j int) bool { return pending[i].requestID < pending[j].requestID })
	s.mu.Unlock()
	out := make([]model.ChatTaskState, 0, len(list))
	for _, turn := range list {
		if st := s.GetChatTaskState(turn.id); st != nil {
			out = append(out, *st)
		}
	}
	// 开始时间升序（执行轮在前，排队未开始的零值时间排后——与队列推进顺序一致）
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if chatTaskSortKey(out[j]) < chatTaskSortKey(out[i]) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	// 出锁后逐条重发（与 registerApproval 同一事件出口与载荷形态）。每条重发前
	// 重持 s.mu 复核审批仍在册（TOCTOU 复核）：快照取定与重发之间隔着
	// GetChatTaskState 的锁窗口，settleApprovals/respondChatApproval 可在间隙摘除
	// 审批并先发 chat-approval:cancelled——复核通过才发射，避免已终结审批经重发
	// 复活（前端去重不命中：cancelled 已撤队列项）。复核与 emit 之间仍余极小窗口
	//（摘除方在自身出锁后才广播 cancelled，两者发射序无全局仲裁），该残余窗口由
	// 前端「已失效审批应答静默降级」兜底，不在输出侧消除。
	for _, ap := range pending {
		s.mu.Lock()
		_, alive := s.approvals[ap.requestID]
		s.mu.Unlock()
		if !alive {
			continue
		}
		s.emitCurrent("chat-approval:request", model.ChatApprovalRequest{
			RequestID:       ap.requestID,
			ChatSessionID:   ap.chatSessionID,
			TaskID:          ap.turnID,
			ToolName:        ap.toolName,
			Input:           ap.input,
			Description:     ap.description,
			SourceSessionID: ap.sourceSessionID,
		})
	}
	return out
}

// chatTaskSortKey 轮次排序键：未开始（StartedAt=0）视为最大值排尾部。
func chatTaskSortKey(st model.ChatTaskState) int64 {
	if st.StartedAt <= 0 {
		return math.MaxInt64
	}
	return st.StartedAt
}

// RespondChatApproval 应答工具授权审批：allow=true 放行（回传原 input 作
// updatedInput——旧版 CLI 对 allow 缺 updatedInput 判校验错误）；false 拒绝
// （模型收到拒绝原因后可调整方案）。请求不存在或已失效（所属轮结束/进程退出
// 时已自动拒绝）报错。
func (s *ChatService) RespondChatApproval(requestID string, allow bool) error {
	return s.respondChatApproval(requestID, "", allow)
}

// RespondChatApprovalForSession 带会话上下文的工具授权应答：sourceSessionID 须与
// 审批记录的实际发起会话一致（普通父审批等于父 id，子审批等于子 id），不一致
// 一律拒绝——父会话不得代答子会话的工具授权。前端审批弹窗统一走本方法。
func (s *ChatService) RespondChatApprovalForSession(requestID, sourceSessionID string, allow bool) error {
	if strings.TrimSpace(sourceSessionID) == "" {
		return fmt.Errorf("审批应答缺少来源会话")
	}
	return s.respondChatApproval(requestID, sourceSessionID, allow)
}

// respondChatApproval 应答内部单点：expectedSessionID 非空时校验审批归属会话
// （防父代答），空串为兼容旧两参入口。其余逻辑与既有审批协议一致。
func (s *ChatService) respondChatApproval(requestID, expectedSessionID string, allow bool) error {
	s.mu.Lock()
	ap, ok := s.approvals[requestID]
	if !ok {
		s.mu.Unlock()
		return fmt.Errorf("审批请求不存在或已失效")
	}
	if expectedSessionID != "" && ap.chatSessionID != expectedSessionID {
		s.mu.Unlock()
		return fmt.Errorf("审批请求不属于该会话，不能代答")
	}
	rt := s.sessions[ap.chatSessionID]
	if rt == nil || rt.stdin == nil {
		delete(s.approvals, requestID)
		s.mu.Unlock()
		return fmt.Errorf("对话进程已退出，审批请求已失效")
	}
	stdin := rt.stdin
	input := ap.input
	delete(s.approvals, requestID)
	s.mu.Unlock()

	var line string
	if allow {
		line = chatControlResponseLine(requestID, true, "", input)
	} else {
		line = chatControlResponseLine(requestID, false, "用户在审批弹窗中拒绝了该工具调用", nil)
	}
	if err := writeChatStdinLine(stdin, line); err != nil {
		return fmt.Errorf("写入审批应答失败: %w", err)
	}
	return nil
}

// RespondChatSubagentQuestion 按 childSessionId + requestId + taskId 路由子会话问题
// 卡片应答：answers 为前端按题序拼好的文本（含问题索引与选项值），经子会话 stdin
// 作为下一轮 user 消息写入，不调用 RunChat、不写成父会话消息。
// 校验：子会话须仍在委派表在途、轮次匹配、未重复应答；终态/查均无错不静默吞。
func (s *ChatService) RespondChatSubagentQuestion(childSessionID, requestID, taskID, answers string) error {
	if strings.TrimSpace(childSessionID) == "" || strings.TrimSpace(requestID) == "" ||
		strings.TrimSpace(taskID) == "" || strings.TrimSpace(answers) == "" {
		return model.NewAppError(model.ErrCodeChatDelegateNotFound, "子会话问题应答参数不完整")
	}
	answerKey := childSessionID + ":" + taskID + ":" + requestID
	s.mu.Lock()
	rt := s.sessions[childSessionID]
	if rt == nil || rt.eventChatSessionID == "" {
		s.mu.Unlock()
		return model.NewAppError(model.ErrCodeChatDelegateNotFound, "子会话不存在或已结束，无法应答")
	}
	rec := s.delegations[requestID]
	if rec == nil || rec.childSessionID != childSessionID || rec.taskID != taskID ||
		rec.status == chatDelegationFailed || rec.status == chatDelegationCancelled {
		s.mu.Unlock()
		return model.NewAppError(model.ErrCodeChatDelegateNotFound, "该子会话问题已失效，无法应答")
	}
	// 提问轮结束时委派记录已是 done（子轮次 result 收尾统一回填），但回复含
	// chat-question 围栏表示仍在等用户选择，此类 done 允许应答；普通 done 拒绝。
	if rec.status == chatDelegationDone && !strings.Contains(rec.reply, "```chat-question") {
		s.mu.Unlock()
		return model.NewAppError(model.ErrCodeChatDelegateNotFound, "该子会话任务已结束，无法应答")
	}
	if s.answeredQuestions[answerKey] {
		s.mu.Unlock()
		return fmt.Errorf("该问题已应答，请勿重复提交")
	}
	// 与 RunChat 同口径排队注入：子会话已有在途轮时追加队尾，前序 result 后写入 stdin。
	if rt.proc == nil {
		s.mu.Unlock()
		return model.NewAppError(model.ErrCodeChatDelegateNotFound, "子会话进程已退出，无法应答")
	}
	turn := &chatTurnRuntime{
		id:            newChatTaskID(),
		chatSessionID: childSessionID,
		requestID:     requestID,
		prompt:        answers,
	}
	rt.queue = append(rt.queue, turn)
	s.turns[turn.id] = turn
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.answeredQuestions[answerKey] = true
	s.mu.Unlock()

	s.emitChatTaskEvent("chat-task:queued", map[string]any{
		"taskId":        turn.id,
		"chatSessionId": eventChatSessionID,
		"sessionId":     eventSessionID,
		"workState":     model.ChatWorkStateWaiting,
		"requestId":     requestID,
	}, eventChatSessionID, eventSessionID)
	if err := s.advanceSession(rt); err != nil {
		s.mu.Lock()
		delete(s.answeredQuestions, answerKey)
		s.mu.Unlock()
		return fmt.Errorf("写入子会话应答失败: %w", err)
	}
	return nil
}

// CloseAll 应用退出时终止全部会话进程并释放执行 ctx（在途轮次与审批由
// 各 pump 收尾清理）。持 s.mu 置 closing 后再快照进程表：与 delegateTaskInternal
// 的 spawn 检查点同锁，置位后新委派/DAG 激活均不再创建子进程，已在册进程照常 Kill。
func (s *ChatService) CloseAll() {
	s.mu.Lock()
	s.closing = true
	rts := make([]*chatSessionRuntime, 0, len(s.sessions))
	for _, rt := range s.sessions {
		rts = append(rts, rt)
	}
	ipcs := s.mcpIPCs
	s.mcpIPCs = make(map[string]*chatMcpIPCServer)
	s.mu.Unlock()
	for _, rt := range rts {
		if rt.cancel != nil {
			rt.cancel()
		}
		if rt.proc != nil {
			rt.proc.Kill()
		}
	}
	// P1：关闭全部本地 MCP bridge 回环端点（幂等，多次 CloseAll 安全）
	for _, ipc := range ipcs {
		ipc.close()
	}
}

// ===== 进程泵与生命周期 =====

// chatStreamKind chat 域 stream-json 行解析分类。
type chatStreamKind int

const (
	chatStreamOther       chatStreamKind = iota // 其余事件（user 回传/tool_result/hook 等，忽略）
	chatStreamText                              // assistant 文本增量
	chatStreamInit                              // system/init（流式模式下每轮可能重复出现，勿按一次性事件建模）
	chatStreamResult                            // result 终态（每轮一个）
	chatStreamApproval                          // control_request/can_use_tool 工具授权请求
	chatStreamControlResp                       // control_response（本方 interrupt 等控制请求的回执，忽略）
)

// chatControlRequest claude control_request 事件（权限审批下发）所需字段子集。
type chatControlRequest struct {
	RequestID string `json:"request_id"`
	Request   struct {
		Subtype     string         `json:"subtype"`
		ToolName    string         `json:"tool_name"`
		Input       map[string]any `json:"input"`
		Description string         `json:"description"`
	} `json:"request"`
}

// parseChatStreamLine 解析一行 chat 域 stream-json（持续会话进程输出）。
// 与 ai_function.go 的 parseStreamLine 分域独立（AI 功能零改动）：chat 需消费
// control_request/init 等对话专属事件类型，且 result 的 subtype 与 is_error
// 须组合判断（存在 subtype=success 且 is_error=true 的失败形态）。
// 非 JSON 行（stderr 串入的诊断文本）原样作为文本增量返回，不丢输出。
// thinking 为模型思考内容增量（assistant content part type=thinking，文本在
// thinking 字段——与 parseStreamLine 同形态），仅流式透传展示，不进回复正文。
// 注意：不采集流内 usage——result 事件 usage 是会话累计值、assistant 事件 usage
// 在 GLM 通道为全 0 占位，均非上下文大小；上下文口径见 transcriptContextTokens。
// result 行的 total_cost_usd 作为展示字段返回（costUSD）：仅子会话轮次消费，
// 不参与父上下文/父成本/M4 聚合。
func parseChatStreamLine(line string) (kind chatStreamKind, text, sessionID string, approval *chatControlRequest, resultError string, thinking string, costUSD float64) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return
	}
	var ev streamEvent
	if err := json.Unmarshal([]byte(trimmed), &ev); err != nil {
		return chatStreamText, line + "\n", "", nil, "", "", 0
	}
	if ev.SessionID != "" {
		sessionID = ev.SessionID
	}
	switch {
	case ev.Type == "assistant" && ev.Message != nil:
		var sb strings.Builder
		var tb strings.Builder
		for _, part := range ev.Message.Content {
			if part.Type == "text" && part.Text != "" {
				sb.WriteString(part.Text)
			}
			// 思考内容与正文分离：文本在 thinking 字段（text 字段为空，实测
			// stream-json 形态；个别形态回退取 text）
			if part.Type == "thinking" {
				if part.Thinking != "" {
					tb.WriteString(part.Thinking)
				} else if part.Text != "" {
					tb.WriteString(part.Text)
				}
			}
		}
		return chatStreamText, sb.String(), sessionID, nil, "", tb.String(), 0
	case ev.Type == "result":
		if ev.IsError || (ev.Subtype != "" && ev.Subtype != "success") {
			resultError = strings.TrimSpace(ev.Result)
			if resultError == "" {
				resultError = fmt.Sprintf("claude 执行失败（%s）", ev.Subtype)
			}
		}
		return chatStreamResult, "", sessionID, nil, resultError, "", ev.TotalCostUSD
	case ev.Type == "system" && ev.Subtype == "init":
		return chatStreamInit, "", sessionID, nil, "", "", 0
	case ev.Type == "control_request":
		var cr chatControlRequest
		if uerr := json.Unmarshal([]byte(trimmed), &cr); uerr != nil || cr.Request.Subtype != "can_use_tool" {
			return chatStreamOther, "", sessionID, nil, "", "", 0
		}
		return chatStreamApproval, "", sessionID, &cr, "", "", 0
	case ev.Type == "control_response":
		return chatStreamControlResp, "", sessionID, nil, "", "", 0
	}
	return
}

// spawnSessionProcess 为会话启动常驻 claude 进程（调用方须持 s.mu）。
// 进程 ctx 为 s.ctx 派生（无单轮超时——生命周期由空闲回收/轮次超时/关停链管理，
// ctx 取消（CloseAll）经 cmd.Cancel 整树杀）；spawn 参数取运行时快照。
// 启动命令（launchName/launchPrefixArgs）由调用方经 chatCommandResolver 按
// launcher 配置解析后传入（绕开 .cmd shim 的 cmd.exe 转发——JSON 参数引号会被
// 破坏，详见 resolveClaudeCommand 注释）。
// 启动成功后拉起 stdout 泵与会话 watchdog。
func (s *ChatService) spawnSessionProcess(rt *chatSessionRuntime, cwd, launchName string, launchPrefixArgs []string) error {
	ctx, cancel := context.WithCancel(s.ctx)
	// P1：本地 MCP bridge 的 IPC 端点懒启动（首个会话进程 spawn 时才建监听），
	// 注入 --mcp-config 让模型可调用 delegate_task / task_status / task_cancel。
	// 仅生产装配（delegationEnabled）启用；测试默认关闭，零 IPC 副作用。
	// 启动失败仅 Warn 降级为无工具面的普通对话，不阻断现有 chat 链路。
	mcpConfig := ""
	if s.delegationEnabled {
		// 按当前会话 id 键控：普通会话以自身为父，子会话以子 id 为父
		//（孙辈应投影到子会话），每个 claude 进程挂独立 token/端点的 bridge。
		parentID := rt.chatSessionID
		ipc := s.mcpIPCs[parentID]
		if ipc == nil {
			var ipcErr error
			ipc, ipcErr = s.startChatMcpIPCForParent(parentID)
			if ipcErr != nil {
				Logger().Warn("start chat mcp ipc failed, delegation tool unavailable", "err", ipcErr)
			} else {
				s.mcpIPCs[parentID] = ipc
			}
		}
		if ipc != nil {
			mcpConfig = ipc.injectMCPConfig()
		}
	}
	chatArgs := buildChatArgsWithMCP(rt.claudeSessionID, rt.permissionMode, rt.modelName, mcpConfig)
	proc := s.processFactory(ctx, launchName, append(launchPrefixArgs, chatArgs...), cwd)
	stdout, err := proc.StdoutPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("创建输出管道失败: %w", err)
	}
	stdin, err := proc.StdinPipe()
	if err != nil {
		cancel()
		return fmt.Errorf("创建输入管道失败: %w", err)
	}
	if err := proc.Start(); err != nil {
		cancel()
		// 关闭 stdin 写端：进程未起，管道不再有消费方（防测试 fake 的
		// stdin 捕获 goroutine 泄漏，goleak 门禁会拦截）
		_ = stdin.Close()
		return err
	}
	rt.proc = proc
	rt.stdin = stdin
	rt.ctx = ctx
	rt.cancel = cancel
	go s.pumpSession(rt, stdout)
	go s.watchSession(rt)
	return nil
}

// advanceSession 推进会话轮次：空闲且队列非空时弹出队首轮写入 stdin 开始执行。
// stdin 写入失败视为进程已死：该轮失败收尾（done 事件），错误同步返回给调用方，
// 进程由 pump 收尾摘除。忙/空队列/进程未起时不动，返回 nil。
// 并发安全：executing 判定与赋值同临界区，两个并发 advance 只有一个推进。
func (s *ChatService) advanceSession(rt *chatSessionRuntime) error {
	s.mu.Lock()
	if rt.executing != nil || rt.proc == nil || len(rt.queue) == 0 {
		s.mu.Unlock()
		return nil
	}
	turn := rt.queue[0]
	rt.queue = rt.queue[1:]
	rt.executing = turn
	turn.startedAt = time.Now()
	// result 归属校验：一轮一条 result，且本轮先有 init/文本/审批输出。
	// 推进下一轮时清零证据，上一轮重复 result 到达时不得认领为本轮结果。
	rt.resultEligible = false
	rt.lastActive = time.Now()
	stdin := rt.stdin
	// chat-question 环境声明注入判定：仅 claude 会话第一条消息（rt 未收到任何
	// init/result 事件）在 prompt 前拼声明；声明只进 claude prompt，落盘 user
	// 消息保持用户原文（历史重载不混入环境噪音）。resume 重启的运行时已预载
	// claudeSessionID，天然跳过。
	claudeText := turn.prompt
	if rt.claudeSessionID == "" {
		claudeText = chatQuestionPreamble + "\n\n" + turn.prompt
	}
	chatSessionID, taskID, prompt := turn.chatSessionID, turn.id, turn.prompt
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()

	// started 必须先于 stdin 写入投递：output 事件由 pumpSession 独立 goroutine
	// 解析子进程 stdout 后发出，而子进程只有在收到 stdin 后才可能产生输出。若
	// started 放在写 stdin / 落盘用户消息之后（磁盘 IO 窗口），高负载下 pump 会
	// 先发出 output，事件序列出现 queued -> output -> started 的倒序。语义上
	// started 表示「本轮开始执行」（与排队态 queued 的分界），不承诺 stdin 已落盘。
	s.emitChatTaskEvent("chat-task:started", map[string]any{
		"taskId":        taskID,
		"chatSessionId": eventChatSessionID,
		"sessionId":     eventSessionID,
		"workState":     model.ChatWorkStateRunning,
	}, eventChatSessionID, eventSessionID)

	if err := writeChatStdinLine(stdin, chatUserStdinLine(claudeText)); err != nil {
		// stdin 写入失败视为进程已死：该轮失败收尾（done 事件），错误同步返回给调用方，
		// 进程由 pump 收尾摘除（执行槽位复位与在途表摘除在 finishAbnormalTurn 认领后统一完成）
		werr := fmt.Errorf("写入对话进程输入失败: %w", err)
		s.finishAbnormalTurn(rt, turn, werr)
		return werr
	}
	// user 消息入档：执行开始（stdin 写入成功）才落盘（排队取消/启动失败不留痕）
	userMsg := model.ChatMessage{
		Role:      model.ChatRoleUser,
		Content:   prompt,
		Timestamp: time.Now().UnixMilli(),
		TaskID:    taskID,
	}
	if err := s.appendMessages(chatSessionID, userMsg); err != nil {
		// 消息落盘失败不阻断对话执行（回复仍可流式送达前端），仅记录
		Logger().Error("append chat user message failed", "session", chatSessionID, "err", err)
	}
	return nil
}

// pumpSession 常驻进程 stdout 泵：逐行解析 stream-json 多路分发——init 刷新
// claude session id、文本增量归属当前执行轮、审批请求注册推送、result 收尾
// 当前轮并推进队首。进程退出（stdin 关闭/被杀/崩溃）后收尾在途轮次与审批。
func (s *ChatService) pumpSession(rt *chatSessionRuntime, stdout io.ReadCloser) {
	// 输出流随读尽关闭；槽位归还/注册表摘除/在途清理统一在 sessionProcessExit
	defer func() { _ = stdout.Close() }()
	defer s.sessionProcessExit(rt)

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024) // 单行上限 4MB（长 JSON 事件）

	for scanner.Scan() {
		kind, text, sessionID, approval, resultErr, thinking, costUSD := parseChatStreamLine(scanner.Text())
		switch kind {
		case chatStreamInit, chatStreamResult:
			// claude session id 刷新（init 每轮重复出现；result 也携带）——
			// respawn --resume 依据与 chat-question 声明注入判定共用
			s.mu.Lock()
			if sessionID != "" {
				rt.claudeSessionID = sessionID
			}
			if kind == chatStreamInit {
				// system/init 每轮重复出现：本轮输出证据成立，result 才可被认领
				rt.resultEligible = true
			}
			// result 认领边界：claude stream-json result 行不含轮次标识，同一会话
			// 所有轮次的 session_id 相同——第二轮已产出 init/文本后，其真实 result
			// 与首轮迟到的重复 result 在协议层完全不可区分。故只在「本轮尚无输出证据」
			// 的可判定窗口内用 resultEligible 防重复帧错挂；窗口打开后迟到重复帧的
			// 错挂属 stream-json 无轮次标识的固有残余风险，不引入输出证据/计数类
			// 推断（该类推断会吞噬真实 result）。
			// 错误 result 例外：CLI 可能在 prompt 写入后不产出任何可见事件就直接
			// 返回 error_during_execution；若仍要求输出证据，该帧被静默丢弃、轮次
			// 卡在 executing 直到 watchdog 强杀。错误帧无条件认领当前执行轮以正确
			// 收尾（成本/回复语义仍随捕获轮次，不因后续推进而错挂）。
			var resultTurn *chatTurnRuntime
			if kind == chatStreamResult && (resultErr != "" || rt.resultEligible) &&
				rt.executing != nil && !rt.executing.resultReceived {
				resultTurn = rt.executing
				resultTurn.resultReceived = true
				rt.resultEligible = false
			}
			s.mu.Unlock()
			if resultTurn != nil {
				s.finishExecutingTurn(rt, resultTurn, sessionID, resultErr, costUSD, nil, nil)
				// result 收尾后立即推进队首（运行中插话的下一条开始执行）
				_ = s.advanceSession(rt)
			}
		case chatStreamText:
			// assistant 文本增量同属本轮输出证据（fake/旧版 CLI 无 init 时仍可认领）
			s.mu.Lock()
			rt.resultEligible = true
			s.mu.Unlock()
			s.handleTurnText(rt, text)
			s.handleTurnThinking(rt, thinking)
		case chatStreamApproval:
			// 工具审批请求亦是本轮输出证据（纯工具轮次可无文本）
			s.mu.Lock()
			rt.resultEligible = true
			s.mu.Unlock()
			s.registerApproval(rt, approval)
		}
	}
	// Scan 退出后必须查 Err()：非 EOF（读管道错误/单行超 4MB 上限）意味着
	// 回复被截断，静默终止会让用户拿到不完整回复且 done 无任何错误提示
	scanErr := scanner.Err()
	waitErr := rt.proc.Wait()
	// 进程退出：执行中轮次（若有）按退出错误收尾
	s.finishExecutingTurn(rt, nil, "", "", 0, waitErr, scanErr)
}

// usageContextTokens 换算上下文 token 总量：input + cache_read + cache_creation
// （对齐 statusline 脚本的上下文占用口径；output_tokens 不占上下文窗口）。
func usageContextTokens(u *streamUsage) int {
	if u == nil {
		return 0
	}
	return u.InputTokens + u.CacheReadInputTokens + u.CacheCreationInputTokens
}

// transcriptContextTokens 从 claude 会话 transcript JSONL 读「末条含 usage 的
// 消息」换算上下文 token 总量（input + cache_read + cache_creation）。
//
// 为什么不用流内 usage：result 事件的 usage 是**会话累计值**（历史各次请求的
// input 逐次求和，随轮次复利膨胀，实测远超窗口大小，3.1M/1M 缺陷根因）；
// assistant 事件 usage 在 GLM 通道恒为全 0 占位。transcript 末条 usage 才是
// 「最后一次 API 请求的上下文快照」——与 statusline 脚本读 transcript 的口径
// 完全一致。
//
// transcript 位于 ~/.claude/projects/<编码 cwd>/<claudeSessionID>.jsonl，会话
// id 全局唯一，直接按 id 跨项目目录 glob 定位（规避 cwd 编码规则细节）。读取
// 失败/无 usage 记录返回 0（调用方 0 不落盘，前端保持旧值展示）。
func (s *ChatService) transcriptContextTokens(claudeSessionID string) int {
	if claudeSessionID == "" {
		return 0
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return 0
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", claudeSessionID+".jsonl"))
	if len(matches) == 0 {
		return 0
	}
	path := matches[0]
	if len(matches) > 1 {
		// 同 id 多命中（理论不该发生）取 mtime 最新兜底
		latest := path
		var latestTime time.Time
		if fi, statErr := os.Stat(path); statErr == nil {
			latestTime = fi.ModTime()
		}
		for _, m := range matches[1:] {
			if fi, statErr := os.Stat(m); statErr == nil && fi.ModTime().After(latestTime) {
				latest = m
				latestTime = fi.ModTime()
			}
		}
		path = latest
	}
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	// 逐行流式扫描取「末条含 usage 的消息」（与 statusline 脚本 readFileSync
	// 全量解析同语义；流式避免大会话整文件驻留内存）
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var lastUsage *streamUsage
	var entry struct {
		Message *struct {
			Usage *streamUsage `json:"usage"`
		} `json:"message"`
	}
	for scanner.Scan() {
		entry.Message = nil
		if json.Unmarshal(scanner.Bytes(), &entry) != nil || entry.Message == nil {
			continue
		}
		if entry.Message.Usage != nil && entry.Message.Usage.InputTokens > 0 {
			lastUsage = entry.Message.Usage
		}
	}
	return usageContextTokens(lastUsage)
}

// handleTurnText 追加 assistant 文本增量到当前执行轮并推送 output 事件。
// 无执行轮归属的文本（stderr 诊断/进程横幅在轮间串入）丢弃不推送。
func (s *ChatService) handleTurnText(rt *chatSessionRuntime, text string) {
	if text == "" {
		return
	}
	s.mu.Lock()
	turn := rt.executing
	if turn == nil {
		s.mu.Unlock()
		return
	}
	turn.reply.WriteString(text)
	taskID := turn.id
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()
	s.emitChatTaskEvent("chat-task:output", map[string]any{
		"taskId":        taskID,
		"chatSessionId": eventChatSessionID,
		"sessionId":     eventSessionID,
		"workState":     model.ChatWorkStateRunning,
		"text":          text,
	}, eventChatSessionID, eventSessionID)
}

// handleTurnThinking 推送模型思考增量到当前执行轮（chat-task:output 带
// thinking:true 标记，前端按标记分流展示「思考中」块）。仅流式展示：不进
// turn.reply、不落消息文件，done 后随在途任务对象一并丢弃（零持久化）。
// 无执行轮归属的思考增量（轮间串入）丢弃不推送。
func (s *ChatService) handleTurnThinking(rt *chatSessionRuntime, text string) {
	if text == "" {
		return
	}
	s.mu.Lock()
	turn := rt.executing
	if turn == nil {
		s.mu.Unlock()
		return
	}
	taskID := turn.id
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()
	s.emitChatTaskEvent("chat-task:output", map[string]any{
		"taskId":        taskID,
		"chatSessionId": eventChatSessionID,
		"sessionId":     eventSessionID,
		"workState":     model.ChatWorkStateRunning,
		"text":          text,
		"thinking":      true,
	}, eventChatSessionID, eventSessionID)
}

// registerApproval 注册工具授权审批并推送前端弹窗事件（chat-approval:request）。
func (s *ChatService) registerApproval(rt *chatSessionRuntime, cr *chatControlRequest) {
	s.mu.Lock()
	turn := rt.executing
	turnID := ""
	if turn != nil {
		turnID = turn.id
	}
	ap := &chatApproval{
		requestID:     cr.RequestID,
		chatSessionID: rt.chatSessionID,
		turnID:        turnID,
		toolName:      cr.Request.ToolName,
		input:         cr.Request.Input,
		description:   cr.Request.Description,
	}
	// 子会话审批带来源会话 id（基础 string，父会话恒空），供前端弹窗显示来源
	// 并在应答时校验会话归属（父不可代答）。
	if rt.eventChatSessionID != "" {
		ap.sourceSessionID = rt.chatSessionID
	}
	s.approvals[ap.requestID] = ap
	s.mu.Unlock()
	s.emitCurrent("chat-approval:request", model.ChatApprovalRequest{
		RequestID:       ap.requestID,
		ChatSessionID:   ap.chatSessionID,
		TaskID:          ap.turnID,
		ToolName:        ap.toolName,
		Input:           ap.input,
		Description:     ap.description,
		SourceSessionID: ap.sourceSessionID,
	})
}

// finishExecutingTurn 收尾指定轮次：构造 done 结果（错误优先级 canceled >
// timedOut > claudeErr > 进程/流错误）、落盘 assistant 回复与 claude session id、
// 发 done 事件并从在途表摘除。turn 由 pump 在收到 result 的临界区内捕获后显式
// 传入（进程退出路径传 nil = 收尾当前执行轮）；即使捕获后 rt.executing 已被
// 推进到下一轮，本轮 done 与成本仍归属传入的轮次，杜绝跨轮错挂。
// 轮次已由其他 finalizer 认领（turn.finished）时幂等返回——result 收尾与 stdin
// 写失败收尾（finishAbnormalTurn）为并发双 finalizer，先持锁认领者收尾。
// 落盘时序契约：先落盘后 emit done——前端收到 done 时 GetChatSession 已可读完整消息。
// costUSD 由 pump 从本轮 result 行解析后显式传入（父轮/进程退出路径传 0），
// 不挂在 chatTurnRuntime 上供后续 result 行读取。
func (s *ChatService) finishExecutingTurn(rt *chatSessionRuntime, turn *chatTurnRuntime, sessionID, claudeErr string, costUSD float64, waitErr, scanErr error) {
	s.mu.Lock()
	if turn == nil {
		turn = rt.executing // 进程退出路径：无 result 行，收尾当前执行轮
	}
	if turn == nil || turn.finished {
		// 已收尾（nil = 本路径幂等重入；finished = stdin 写失败路径先行认领）
		s.mu.Unlock()
		return
	}
	turn.finished = true
	if rt.executing == turn {
		rt.executing = nil
	}
	rt.lastActive = time.Now()
	if sessionID != "" {
		turn.claudeSessionID = sessionID
	}
	canceled, timedOut := turn.canceled, turn.timedOut
	reply, turnID := turn.reply.String(), turn.id
	claudeSessionID, chatSessionID := turn.claudeSessionID, rt.chatSessionID
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()

	// 上下文用量：锁外读 transcript 末条 usage（慢 IO，不持 s.mu；
	// result 时 transcript 已含本轮全部消息）
	contextTokens := s.transcriptContextTokens(claudeSessionID)

	result := model.ChatTaskRunResult{
		TaskID:          turnID,
		ChatSessionID:   eventChatSessionID,
		SessionID:       eventSessionID,
		WorkState:       model.ChatWorkStateIdle,
		ClaudeSessionID: claudeSessionID,
		Reply:           reply,
		ContextTokens:   contextTokens,
	}
	// 成本只展示在子任务卡片：仅子会话轮次（事件归属会话与父会话不同）回填，
	// 父轮保持 0；公告事件与 M4 聚合均无该字段/数值。
	if eventSessionID != eventChatSessionID {
		result.CostUSD = costUSD
	}
	switch {
	case canceled:
		result.Canceled = true
		result.Error = "已取消"
	case timedOut:
		result.Error = fmt.Sprintf("执行超时（上限 %s），已发送中断", s.turnTimeout)
	case claudeErr != "":
		// claude 侧报告失败：错误文本优先于裸退出码（"exit status 1" 不可读）
		if waitErr != nil {
			result.Error = waitErr.Error() + ": " + claudeErr
		} else {
			result.Error = claudeErr
		}
	case waitErr != nil || scanErr != nil:
		// 进程退出错误与输出流读取错误并存时合并展示
		if waitErr != nil {
			result.Error = waitErr.Error()
		}
		if scanErr != nil {
			if result.Error != "" {
				result.Error += "; "
			}
			result.Error += "输出流读取中断: " + scanErr.Error()
		}
	}
	// 终态停止原因：与错误优先级同源判定（取消 > 有错误 > 正常结束），
	// 再经 chatStopReasonForWorkState 约束「仅 idle 有效」，防未来载荷改造
	// 把终态原因带进非 idle 工作态。
	if result.Canceled {
		result.StopReason = model.ChatStopReasonCancelled
	} else if result.Error != "" {
		result.StopReason = model.ChatStopReasonError
	} else {
		result.StopReason = model.ChatStopReasonEndTurn
	}
	result.StopReason = chatStopReasonForWorkState(result.WorkState, result.StopReason)
	s.persistTurnResult(chatSessionID, claudeSessionID, turnID, reply, contextTokens)

	s.mu.Lock()
	delete(s.turns, turnID)
	s.mu.Unlock()
	// 该轮未决审批自动拒绝（轮已结束，CLI 侧解除阻塞，前端撤弹窗）
	s.settleApprovals(chatSessionID, turnID, "该轮对话已结束，审批请求已失效")

	// 子会话终态回填幂等表（done/failed/cancelled），与真实轮次联动。
	// 成本仅记入委派结果供子卡片展示，不写会话元数据、不进 M4 聚合。
	if eventSessionID != eventChatSessionID {
		s.recordDelegationCostUSD(turnID, costUSD)
	}
	s.finishDelegationForTurn(rt, turnID, reply, canceled, result.Error)

	s.emitChatTaskEvent("chat-task:done", result, eventChatSessionID, eventSessionID)
}

// finishAbnormalTurn stdin 写入失败（进程已死）时执行轮尚未真正开始的失败收尾：
// 不落盘任何消息（user 消息尚未写入），仅发 done 失败事件并从在途表摘除（含
// 执行槽位复位）。与 finishExecutingTurn（pump 进程退出路径）构成同一轮的并发
// 双 finalizer：以 turn.finished 单次认领保证同一轮恰好一次 done——先持锁认领者
// 收尾发事件，后到者幂等返回（persistTurnResult 的锁外慢 IO 窗口内对方到场的
// 交错形态也被认领标志拦住）。
func (s *ChatService) finishAbnormalTurn(rt *chatSessionRuntime, turn *chatTurnRuntime, err error) {
	s.mu.Lock()
	if turn.finished {
		s.mu.Unlock()
		return
	}
	turn.finished = true
	if rt.executing == turn {
		rt.executing = nil
	}
	delete(s.turns, turn.id)
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	s.mu.Unlock()
	s.finishDelegationForTurn(rt, turn.id, "", false, err.Error())
	s.emitChatTaskEvent("chat-task:done", model.ChatTaskRunResult{
		TaskID:        turn.id,
		ChatSessionID: eventChatSessionID,
		SessionID:     eventSessionID,
		WorkState:     model.ChatWorkStateIdle,
		Error:         err.Error(),
		StopReason:    model.ChatStopReasonError,
	}, eventChatSessionID, eventSessionID)
}

// persistTurnResult 落盘本轮结果（锁外：appendMessages/updateSessionMeta 内部
// 各自加锁）。assistant 回复非空才入档（失败轮无回复不留空消息；取消轮保留
// 部分回复）；claude session id 与本轮上下文 token 用量更新回会话元数据
// （前者为下一轮 spawn --resume 续上下文依据，后者为对话状态栏进度条数据源），
// 会话在途被删除时更新报 SessionNotFound 属预期降级（Warn 记录）。
func (s *ChatService) persistTurnResult(chatSessionID, claudeSessionID, taskID, reply string, contextTokens int) {
	if reply != "" {
		assistantMsg := model.ChatMessage{
			Role:      model.ChatRoleAssistant,
			Content:   reply,
			Timestamp: time.Now().UnixMilli(),
			TaskID:    taskID,
		}
		if err := s.appendMessages(chatSessionID, assistantMsg); err != nil {
			Logger().Error("append chat assistant message failed",
				"session", chatSessionID, "task", taskID, "err", err)
		}
	}
	if claudeSessionID != "" || contextTokens > 0 {
		if err := s.updateSessionMeta(chatSessionID, func(sess *model.ChatSession) {
			if claudeSessionID != "" {
				sess.ClaudeSessionID = claudeSessionID
			}
			if contextTokens > 0 {
				sess.ContextTokens = contextTokens
			}
		}); err != nil {
			var ae *model.AppError
			if errors.As(err, &ae) && ae.Code == model.ErrCodeChatSessionNotFound {
				Logger().Warn("chat session removed during task, skip claude id update",
					"session", chatSessionID)
			} else {
				Logger().Error("update chat session claude id failed",
					"session", chatSessionID, "err", err)
			}
		}
	}
}

// settleApprovals 将某会话（turnID 非空时仅限该轮）的未决审批以 deny 应答回写
// stdin（CLI 解除阻塞继续收尾）并广播 chat-approval:cancelled 事件让前端撤弹窗。
// 进程退出路径 stdin 已不可写——写失败静默（审批随进程消亡，事件仍须发出）。
func (s *ChatService) settleApprovals(chatSessionID, turnID, reason string) {
	s.mu.Lock()
	var settled []*chatApproval
	for id, ap := range s.approvals {
		if ap.chatSessionID == chatSessionID && (turnID == "" || ap.turnID == turnID) {
			settled = append(settled, ap)
			delete(s.approvals, id)
		}
	}
	var stdin io.WriteCloser
	if rt := s.sessions[chatSessionID]; rt != nil {
		stdin = rt.stdin
	}
	s.mu.Unlock()
	for _, ap := range settled {
		if stdin != nil {
			_ = writeChatStdinLine(stdin, chatControlResponseLine(ap.requestID, false, reason, nil))
		}
		s.emitCurrent("chat-approval:cancelled", map[string]any{
			"requestId":       ap.requestID,
			"chatSessionId":   ap.chatSessionID,
			"sourceSessionId": ap.sourceSessionID,
			"reason":          reason,
		})
	}
}

// sessionProcessExit 进程退出收尾（pumpSession defer）：失败收尾残留排队轮次
// （进程退出时未执行，user 消息未落盘）、清理未决审批、摘除注册表、归还进程
// 槽位、释放执行 ctx。幂等（killSession 先行摘除注册表时剩余步骤仍须执行）。
func (s *ChatService) sessionProcessExit(rt *chatSessionRuntime) {
	s.mu.Lock()
	if cur := s.sessions[rt.chatSessionID]; cur == rt {
		delete(s.sessions, rt.chatSessionID)
	}
	queued := rt.queue
	rt.queue = nil
	for _, t := range queued {
		delete(s.turns, t.id)
	}
	cancel := rt.cancel
	eventChatSessionID, eventSessionID := chatRuntimeEventSessionIDs(rt)
	// P2 Q1：进程终止收尾唯一回收点（自然退出 / Kill / CloseAll 均收敛到 pump defer）。
	// 锁内摘除路径保证并发重复收尾只有一方执行 git remove。
	worktreePath := rt.worktreePath
	rt.worktreePath = ""
	s.mu.Unlock()
	s.removeChatWorktree(worktreePath)

	const exitErr = "对话进程已退出，排队任务未执行"
	for _, t := range queued {
		s.finishDelegationForTurn(rt, t.id, "", false, exitErr)
		s.emitChatTaskEvent("chat-task:done", model.ChatTaskRunResult{
			TaskID:        t.id,
			ChatSessionID: eventChatSessionID,
			SessionID:     eventSessionID,
			WorkState:     model.ChatWorkStateIdle,
			Error:         exitErr,
			StopReason:    model.ChatStopReasonError,
		}, eventChatSessionID, eventSessionID)
	}
	s.settleApprovals(rt.chatSessionID, "", "对话进程已退出，审批请求已失效")
	if cancel != nil {
		cancel()
	}
	rt.semRelease.Do(func() { <-s.procSem })
}

// killSession 终止会话进程并从注册表摘除（空闲回收/退出等待超时兜底共用）。
// 进程 Kill 后 pump 自行收尾（在途轮次失败收尾 + 槽位归还 + 审批清理）；
// 本函数只负责摘注册表与发终止信号，幂等。
func (s *ChatService) killSession(rt *chatSessionRuntime, reason string) {
	s.mu.Lock()
	if cur := s.sessions[rt.chatSessionID]; cur == rt {
		delete(s.sessions, rt.chatSessionID)
	}
	proc, cancel := rt.proc, rt.cancel
	s.mu.Unlock()
	Logger().Info("chat session process killed", "session", rt.chatSessionID, "reason", reason)
	if cancel != nil {
		cancel()
	}
	if proc != nil {
		proc.Kill()
	}
}

// restartSessionIdle 空闲会话进程优雅重启（权限模式/模型变更）：关闭 stdin 触发
// 进程处理完即退（空闲无在途轮次，立即退出），等待 pump 摘除并归还槽位后再
// 返回，保证后续 spawn 的槽位获取不因旧进程未清而假性失败；等待超时转强杀。
func (s *ChatService) restartSessionIdle(rt *chatSessionRuntime) {
	s.mu.Lock()
	stdin, proc := rt.stdin, rt.proc
	s.mu.Unlock()
	if stdin == nil || proc == nil {
		s.killSession(rt, "参数变更重启（进程未就绪）")
		return
	}
	_ = stdin.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		s.mu.Lock()
		gone := s.sessions[rt.chatSessionID] != rt
		s.mu.Unlock()
		if gone {
			return
		}
		if time.Now().After(deadline) {
			s.killSession(rt, "参数变更重启（优雅退出超时）")
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// watchSession 会话 watchdog：扫描执行轮超时（发 interrupt 中断，再超一倍时长
// 仍无 result 强杀进程兜底）与进程空闲超时（Kill 回收）。随进程 ctx 退出。
func (s *ChatService) watchSession(rt *chatSessionRuntime) {
	ticker := time.NewTicker(s.scanInterval)
	defer ticker.Stop()
	for {
		select {
		case <-rt.ctx.Done():
			return
		case <-ticker.C:
			s.watchSessionOnce(rt)
		}
	}
}

// watchSessionOnce 单次 watchdog 扫描（空闲回收与轮次超时判定均持锁快照，
// stdin 写出锁执行——与 advanceSession/CancelChatTask 同款锁纪律）。
func (s *ChatService) watchSessionOnce(rt *chatSessionRuntime) {
	s.mu.Lock()
	turn := rt.executing
	if turn != nil {
		elapsed := time.Since(turn.startedAt)
		switch {
		case elapsed > 2*s.turnTimeout && turn.timedOut:
			// 已发过 interrupt 仍无 result：CLI 失去响应，强杀进程兜底
			//（在途轮次与审批由 pump 收尾失败清理）
			s.mu.Unlock()
			s.killSession(rt, "轮次中断后仍无收尾")
		case elapsed > s.turnTimeout && !turn.timedOut:
			turn.timedOut = true
			stdin := rt.stdin
			s.mu.Unlock()
			if err := writeChatStdinLine(stdin, chatInterruptLine("chat-timeout-"+turn.id)); err != nil {
				Logger().Warn("send chat turn timeout interrupt failed", "task", turn.id, "err", err)
			}
		default:
			s.mu.Unlock()
		}
		return
	}
	idle := len(rt.queue) == 0 && time.Since(rt.lastActive) > s.idleTimeout
	s.mu.Unlock()
	if idle {
		s.killSession(rt, "空闲超时回收")
	}
}
