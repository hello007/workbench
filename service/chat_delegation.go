package service

// ACP P1 委派工具面：本地 stdio MCP server + 内存幂等表 + 真实子会话运行。
//
// 边界（对齐归档 PRD 第 9.1/9.2/9.3 节）：
//   - 复用 claude stream-json 通道，只在 buildChatArgs 追加 --mcp-config 注入本地
//     stdio MCP server；不修改 AiFunctionService，不引入第二套队列。
//   - 三个工具 delegate_task / task_status / task_cancel 是 P1 入参契约；工具调用
//     经本地回环 IPC 回到主进程，由 ChatService 执行委派（子会话进程 + 事件出口）。
//   - requestId 为调用方稳定键，幂等表纯内存态，不落盘；同键参数一致返回同一
//     durable work，参数冲突返回 E_CHAT_DELEGATE_CONFLICT，查无返回
//     E_CHAT_DELEGATE_NOT_FOUND。
//   - MCP server 作为主 exe 的隐藏子命令 --mcp-bridge 运行（见 main.go），每个
//     claude 进程挂独立实例；IPC 端点按父会话 id 键控，地址/token/父会话 id 只经
//     --mcp-config env 注入子进程，不落盘不打印。
//   - 阶段 2：delegate_task 起独立 chatSessionRuntime（子 id 作 s.sessions 键，
//     父 id 存 eventChatSessionID），复用 spawnSessionProcess / processFactory /
//     槽位上限 4 / 空闲回收；子轮次事件经 emitChatTaskEvent 传父/子二维，公告走
//     announceSubagent 单点且先于任何子事件；父取消仅级联等待中的直接子。
//   - P2 task DAG：requestId 兼作节点 ID，dependsOn 声明依赖（未知依赖可先登记）；
//     登记时 DFS 无环校验，成环零注册/零 spawn/零事件；依赖全 done 才激活等待节点，
//     依赖 failed/cancelled 只让等待方保持 waiting（独立分支继续），不改 workState 枚举。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"workbench/model"
)

// ===== 工具名与角色枚举（普通 string 常量，禁具名 string 类型）=====

const (
	chatToolDelegateTask = "delegate_task"
	chatToolTaskStatus   = "task_status"
	chatToolTaskCancel   = "task_cancel"

	chatDelegateRoleGeneral  = "general"
	chatDelegateRoleReview   = "review"
	chatDelegateRoleResearch = "research"

	chatDelegateModeAsync = "async"
	chatDelegateModeWait  = "wait"

	// wait 模式最长等待：超时不取消子任务，仅返回「仍在运行」状态。
	chatDelegateWaitTimeoutMax = 45 * time.Second

	// MCP server 名（注入 --mcp-config 的 mcpServers map 键）
	chatMcpServerName = "workbench-delegate"

	// IPC 鉴权 token 的环境变量名（注入 MCP server 子进程环境）
	chatMcpIPCTokenEnv = "WORKBENCH_MCP_IPC_TOKEN"
	// IPC 监听地址的环境变量名
	chatMcpIPCAddrEnv = "WORKBENCH_MCP_IPC_ADDR"
	// 父会话 id 的环境变量名：bridge 由该父会话的 claude 进程拉起，tools/call
	// 回传时带上它，主进程据此把子会话投影到正确父会话（阶段 2 注入）。
	chatMcpIPCParentSessionEnv = "WORKBENCH_MCP_CHAT_SESSION_ID"
)

// ===== 委派入参契约 =====

// ChatDelegateTaskParams delegate_task 入参。字段只用基础类型（禁具名 string）。
// Task 为任务 prompt；Role 限制枚举（general/review/research）；Mode 取 async/wait；
// TimeoutMs 仅 wait 有效且上限 45_000；RequestId 为调用方稳定幂等键（空则由
// 后端生成新键，不参与幂等命中）。DependsOn 为依赖节点的 requestId 列表（P2 DAG），
// 空等价无依赖回落 P1 单委派；未知依赖允许先登记为 waiting 边目标。
type ChatDelegateTaskParams struct {
	Task      string   `json:"task"`
	Role      string   `json:"role,omitempty"`
	Mode      string   `json:"mode,omitempty"`
	TimeoutMs int      `json:"timeoutMs,omitempty"`
	RequestID string   `json:"requestId,omitempty"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

// ChatDelegateLookupParams task_status / task_cancel 共用入参，二选一。
type ChatDelegateLookupParams struct {
	RequestID      string `json:"requestId,omitempty"`
	ChildSessionID string `json:"childSessionId,omitempty"`
}

// ChatDelegateResult 委派工具返回值（MCP tool_result 文本由本结构序列化）。
// 只含基础类型；ResultRef 为幂等重试返回同一工作结果的引用。
type ChatDelegateResult struct {
	RequestID      string `json:"requestId"`
	TaskID         string `json:"taskId,omitempty"`
	ChildSessionID string `json:"childSessionId,omitempty"`
	Status         string `json:"status"`
	WorkState      string `json:"workState,omitempty"`
	ResultRef      string `json:"resultRef,omitempty"`
	Reply          string `json:"reply,omitempty"`
	// CostUSD 为子轮次 result 行的 total_cost_usd（P1 阶段 5），仅展示字段，
	// 供子任务卡片显示；父会话成本与 M4 聚合均不包含该值。
	CostUSD float64 `json:"costUsd,omitempty"`
	// P2 DAG 观察面（task_status 填写）：DependsOn 为声明的依赖节点 requestId；
	// WaitingDeps 为尚未 done 的依赖（未知依赖亦计入）；DepsSatisfied 为两者长度为零。
	// 全部为基础类型/基础切片，不参与 Wails 生成面（本结构仅 MCP tool_result 文本）。
	DependsOn     []string `json:"dependsOn,omitempty"`
	WaitingDeps   []string `json:"waitingDeps,omitempty"`
	DepsSatisfied bool     `json:"depsSatisfied,omitempty"`
	Error         string   `json:"error,omitempty"`
}

// ===== 内存幂等表 =====

// chatDelegationStatus 委派工作生命周期（queued → running → done/failed/cancelled）。
const (
	chatDelegationQueued    = "queued"
	chatDelegationRunning   = "running"
	chatDelegationDone      = "done"
	chatDelegationFailed    = "failed"
	chatDelegationCancelled = "cancelled"
	// P2 DAG 等待态：依赖未全部 done，节点已登记但未 spawn、未占槽位、无事件。
	chatDelegationWaiting = "waiting"
)

// chatDelegationRecord 一条委派工作记录。纯内存态，随会话/轮次收尾清除。
// 字段不落盘：跨进程重启由调用方重发同一 requestId，后端按 ResultRef 去重，
// 严格跨进程幂等不在 P1 范围（PRD Q2）。
type chatDelegationRecord struct {
	requestID      string
	chatSessionID  string // 父会话
	childSessionID string // 子会话（spawn 后回填）
	taskID         string // 子轮次 task id（spawn 后回填）
	role           string
	mode           string
	timeoutMs      int      // wait 模式等待上限（DAG 激活时原样复用）
	task           string   // 原始任务正文（DAG waiting 节点激活时复用 spawn 路径）
	dependsOn      []string // P2 DAG 依赖节点 requestId（归一后，空=无依赖）
	status         string
	resultRef      string // done 后的结果引用（幂等重试用）
	reply          string
	costUSD        float64 // 子 result 行的展示成本（只入委派结果，不落盘、不聚合）
	errMsg         string
	createdAt      time.Time
}

// ===== P2 task DAG 依赖注册表（纯内存态，与 delegations 同键同锁 s.mu）=====

// chatDagNode DAG 节点：requestId 即节点 ID，status 为调度态
// （waiting/running/done/failed/cancelled），不是 workState 第五态、不注入任何
// chat-task:* 事件载荷。终态保留供下游依赖判定（与 P1 幂等表生命周期对齐）。
type chatDagNode struct {
	requestID       string
	dependsOn       []string
	status          string
	parentSessionID string
	childSessionID  string // spawn 成功后回填
	taskID          string // spawn 成功后回填
}

// normalizeDagDependsOn 过滤空白依赖项、保留声明顺序（顺序稳定才能与幂等表比对）。
func normalizeDagDependsOn(dependsOn []string) []string {
	var out []string
	for _, dep := range dependsOn {
		if dep = strings.TrimSpace(dep); dep != "" {
			out = append(out, dep)
		}
	}
	return out
}

// stringSliceEqual 基础字符串切片逐位比较（nil 与空切片等价）。
func stringSliceEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dagHasCycleLocked 增量无环校验（调用方持 s.mu）：从新节点的每个依赖出发沿
// dependsOn DFS，路径回到新 requestId 即成环。表中暂缺的依赖视为合法未知叶
// （允许先声明后注册）；visited 防重复遍历、污染成环不死循环。已有节点此前
// 已校验无环，新节点只可能因边指向自身成环，故本增量判定完整。
func (s *ChatService) dagHasCycleLocked(requestID string, dependsOn []string) bool {
	visited := map[string]bool{}
	var walk func(string) bool
	walk = func(id string) bool {
		if id == requestID {
			return true
		}
		if visited[id] {
			return false
		}
		visited[id] = true
		node := s.dagNodes[id]
		if node == nil {
			return false // 未知叶节点：合法，等待其注册
		}
		for _, dep := range node.dependsOn {
			if walk(dep) {
				return true
			}
		}
		return false
	}
	for _, dep := range dependsOn {
		if walk(dep) {
			return true
		}
	}
	return false
}

// dagWaitingDepsLocked 返回尚未 done 的依赖 ID（未知依赖亦视为未满足，调用方持 s.mu）。
func (s *ChatService) dagWaitingDepsLocked(dependsOn []string) []string {
	var out []string
	for _, dep := range dependsOn {
		node := s.dagNodes[dep]
		if node == nil || node.status != chatDelegationDone {
			out = append(out, dep)
		}
	}
	return out
}

// dagDepsSatisfiedLocked 直接依赖全部 done 才满足（未知依赖恒不满足，调用方持 s.mu）。
func (s *ChatService) dagDepsSatisfiedLocked(dependsOn []string) bool {
	return len(s.dagWaitingDepsLocked(dependsOn)) == 0
}

// ===== IPC（本地回环，主进程 ← MCP bridge 子进程）=====

// chatMcpIPCServer 主进程侧的本地回环 HTTP 端点。MCP bridge 子进程把 tools/call
// 调用 POST 到本端点，主进程执行委派并把结果回给 bridge，由 bridge 转成
// MCP tool_result 送回 claude。token 经环境变量注入 bridge，端点只接受本机
// 且 token 匹配请求，防同机其他进程伪造工具调用。
// parentChatSessionID 由该端点所属父会话注入 bridge 环境：tools/call 回传时
// 带上它，主进程据此建立父子投影（每会话一个端点，跨会话不串）。
type chatMcpIPCServer struct {
	addr                string
	token               string
	parentChatSessionID string
	srv                 *http.Server
	listener            net.Listener
	svc                 *ChatService
	mu                  sync.Mutex // 保护启动/关闭并发
}

// randomToken 生成 32 字节 hex 随机 token（仅内存与子进程环境，不落盘）。
func randomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成随机 token 失败: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// startChatMcpIPC 在主进程启动本地回环 IPC 端点（127.0.0.1:0 随机端口）。
// 父会话 id 留空（阶段 1 测试入口），生产走 startChatMcpIPCForParent。
func (s *ChatService) startChatMcpIPC() (*chatMcpIPCServer, error) {
	return s.startChatMcpIPCForParent("")
}

// startChatMcpIPCForParent 启动带父会话上下文的 IPC 端点（生产路径）。
// 每个父会话一个端点，避免多会话共用时把子会话投影到错误父会话。
func (s *ChatService) startChatMcpIPCForParent(parentChatSessionID string) (*chatMcpIPCServer, error) {
	token, err := randomToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动 MCP IPC 监听失败: %w", err)
	}
	ipc := &chatMcpIPCServer{
		addr:                ln.Addr().String(),
		token:               token,
		parentChatSessionID: parentChatSessionID,
		listener:            ln,
		svc:                 s,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/delegate", ipc.handleDelegate)
	ipc.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := ipc.srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			Logger().Warn("mcp ipc server stopped", "err", err)
		}
	}()
	return ipc, nil
}

// injectMCPConfig 构造 --mcp-config 内联 JSON。command 用当前可执行文件，
// args 为隐藏子命令 --mcp-bridge；IPC 地址、token 与父会话 id 经 env 注入子进程。
// 失败返回 nil（不阻断对话；降级为无委派工具面的普通 chat）。
func (ipc *chatMcpIPCServer) injectMCPConfig() string {
	exe, err := os.Executable()
	if err != nil {
		Logger().Warn("resolve executable for mcp bridge failed", "err", err)
		return ""
	}
	cfg := model.AiMcpConfig{Servers: map[string]model.AiMcpServer{
		chatMcpServerName: {
			Type:    "stdio",
			Command: exe,
			Args:    []string{"--mcp-bridge"},
			Env: map[string]string{
				chatMcpIPCAddrEnv:          ipc.addr,
				chatMcpIPCTokenEnv:         ipc.token,
				chatMcpIPCParentSessionEnv: ipc.parentChatSessionID,
			},
		},
	}}
	raw, err := json.Marshal(cfg)
	if err != nil {
		Logger().Warn("marshal mcp config failed", "err", err)
		return ""
	}
	return string(raw)
}

// close 关闭 IPC 监听（幂等）。
func (ipc *chatMcpIPCServer) close() {
	if ipc == nil || ipc.srv == nil {
		return
	}
	ipc.mu.Lock()
	defer ipc.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = ipc.srv.Shutdown(ctx)
}

// handleDelegate 处理 MCP bridge 转发来的工具调用。只接受 token 匹配的本机请求。
func (ipc *chatMcpIPCServer) handleDelegate(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Workbench-MCP-Token") != ipc.token {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req struct {
		Tool          string          `json:"tool"`
		ChatSessionID string          `json:"chatSessionId"`
		Params        json.RawMessage `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	// 父会话 id 以 bridge 环境注入值为准（阶段 2）：请求体里的 chatSessionId
	// 仅作兜底，防 bridge 与端点错配时把子会话投影到错误父会话。
	parentID := ipc.parentChatSessionID
	if parentID == "" {
		parentID = req.ChatSessionID
	}
	result := ipc.svc.dispatchChatTool(r.Context(), req.Tool, parentID, req.Params)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

// dispatchChatTool 工具分派单点：三个工具名 → ChatService 对应处理。
// 未知工具返回错误结果（不 panic、不落盘）。
func (s *ChatService) dispatchChatTool(ctx context.Context, tool, chatSessionID string, raw json.RawMessage) ChatDelegateResult {
	switch tool {
	case chatToolDelegateTask:
		var p ChatDelegateTaskParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return ChatDelegateResult{Status: chatDelegationFailed, Error: "delegate_task 入参解析失败: " + err.Error()}
		}
		return s.delegateTask(ctx, chatSessionID, p)
	case chatToolTaskStatus:
		var p ChatDelegateLookupParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return ChatDelegateResult{Status: chatDelegationFailed, Error: "task_status 入参解析失败: " + err.Error()}
		}
		return s.taskStatus(p)
	case chatToolTaskCancel:
		var p ChatDelegateLookupParams
		if err := json.Unmarshal(raw, &p); err != nil {
			return ChatDelegateResult{Status: chatDelegationFailed, Error: "task_cancel 入参解析失败: " + err.Error()}
		}
		return s.taskCancel(p)
	default:
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "未知工具: " + tool}
	}
}

// ===== 工具面处理（阶段 2：真实子会话 + 幂等回填）=====

// newChatDelegateSessionID 生成子会话 id（chatsession-delegate-<unixnano>-<seq>）。
// 与父会话 id 同前缀便于前端按 sessionId 分桶；复用 chatTaskIDSeq 保证同 tick 唯一。
func newChatDelegateSessionID() string {
	return fmt.Sprintf("chatsession-delegate-%d-%d", time.Now().UnixNano(), chatTaskIDSeq.Add(1))
}

// chatDelegateChildSummaryRunes 子会话索引标题中任务摘要的最大 rune 数
// （中英文同按 rune 计，超长截断加省略号，防长任务把标题撑爆列表列宽）。
const chatDelegateChildSummaryRunes = 40

// chatDelegateChildSessionTitle 构造子会话索引条目标题：「父标题 · 任务摘要」。
// 摘要取任务正文修剪空白后的前 chatDelegateChildSummaryRunes 个 rune，超长以
// 省略号结尾；空白任务正文摘要用「子任务」兜底；父标题为空（父会话查无的
// 兼容路径）时仅返回摘要。可读性优先，无唯一性约束（id 才是主键）。
func chatDelegateChildSessionTitle(parentTitle, task string) string {
	summary := strings.TrimSpace(task)
	if summary == "" {
		summary = "子任务"
	}
	if runes := []rune(summary); len(runes) > chatDelegateChildSummaryRunes {
		summary = string(runes[:chatDelegateChildSummaryRunes]) + "…"
	}
	if strings.TrimSpace(parentTitle) == "" {
		return summary
	}
	return parentTitle + " · " + summary
}

// chatDelegateRolePrompt 角色指令（子任务只收任务 prompt + 角色，不复制父历史）。
// general 无前缀（原样任务正文），其余角色加一句自解释的角色约束。
func chatDelegateRolePrompt(role string) string {
	switch role {
	case chatDelegateRoleReview:
		return "你是代码评审助手。请针对以下任务给出评审结论与依据：\n\n"
	case chatDelegateRoleResearch:
		return "你是研究助手。请针对以下任务给出调研结论与来源：\n\n"
	default:
		return ""
	}
}

// delegateTask 幂等入口：同 requestId + 参数一致返回同一工作；参数冲突报错；
// 新键创建独立子会话（spawnSessionProcess + 槽位 + 空闲回收）并回填幂等表。
// 子会话 id 作 s.sessions 键，父 id 存 eventChatSessionID；claudeSessionID 留空
// （不带 --resume 父 session），不复制父会话历史。
// 槽位触顶返回 E_CHAT_PROCESS_LIMIT 且记录 failed，不静默排队。
func (s *ChatService) delegateTask(ctx context.Context, chatSessionID string, p ChatDelegateTaskParams) ChatDelegateResult {
	return s.delegateTaskInternal(ctx, chatSessionID, p, false)
}

// delegateTaskInternal 的 fromActivation 仅供 DAG 激活路径重入：占位 queued 态
// 对外部重试返回中间结果、不重复 spawn；激活调用才复用该占位记录完成启动。
func (s *ChatService) delegateTaskInternal(ctx context.Context, chatSessionID string, p ChatDelegateTaskParams, fromActivation bool) ChatDelegateResult {
	if err := ctx.Err(); err != nil {
		return ChatDelegateResult{Status: chatDelegationFailed, Error: err.Error()}
	}
	if strings.TrimSpace(p.Task) == "" {
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "task 不能为空"}
	}
	role := p.Role
	if role == "" {
		role = chatDelegateRoleGeneral
	}
	if role != chatDelegateRoleGeneral && role != chatDelegateRoleReview && role != chatDelegateRoleResearch {
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "role 仅支持 general/review/research"}
	}
	mode := p.Mode
	if mode == "" {
		mode = chatDelegateModeAsync
	}
	if mode != chatDelegateModeAsync && mode != chatDelegateModeWait {
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "mode 仅支持 async/wait"}
	}
	if mode == chatDelegateModeWait && (p.TimeoutMs < 0 || p.TimeoutMs > int(chatDelegateWaitTimeoutMax.Milliseconds())) {
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "wait 模式 timeoutMs 不得超过 45000"}
	}

	requestID := p.RequestID
	if strings.TrimSpace(requestID) == "" {
		requestID = newChatTaskID()
	}
	dependsOn := normalizeDagDependsOn(p.DependsOn)

	// 父会话元数据与执行配置在 s.mu 外读（二者内部各自持锁）；父会话查无时
	// cwd 留空（bridge 注入的父 id 正常路径恒存在，兼容未建会话的直接调用）。
	// DEF-6：同时快照父会话 DirectoryID/Title，供 spawn 成功后子会话索引条目
	// 落盘（子会话继承父目录归属，标题带父标题前缀）。
	cwd := ""
	parentDirectoryID, parentTitle := "", ""
	if sess, err := s.GetChatSession(chatSessionID); err == nil && sess != nil {
		cwd = sess.Cwd
		parentDirectoryID = sess.DirectoryID
		parentTitle = sess.Title
	}
	settings := s.GetChatSettings()

	s.mu.Lock()
	if s.closing {
		// CloseAll 已置关停态：不注册、不占槽位、不 spawn、不发事件。
		// DAG 激活占位（waiting→queued 尚未 spawn）回退 waiting，避免留下
		// 无进程支撑的 queued/running 态；在途已 spawn 的工作由 CloseAll 照常回收。
		if fromActivation {
			if cur := s.delegations[requestID]; cur != nil && cur.status == chatDelegationQueued &&
				cur.childSessionID == "" && len(cur.dependsOn) > 0 {
				cur.status = chatDelegationWaiting
				if node := s.dagNodes[requestID]; node != nil {
					node.status = chatDelegationWaiting
				}
			}
		}
		s.mu.Unlock()
		return ChatDelegateResult{Status: chatDelegationFailed, Error: "服务正在关闭，无法新建子会话"}
	}
	var rec *chatDelegationRecord
	if cur, ok := s.delegations[requestID]; ok {
		rec = cur
		// DAG 激活占位：终态回调已把依赖满足的 waiting 节点切回 queued，
		// 只有激活调用（fromActivation）复用它完成 spawn；外部同键重试返回
		// 当前中间态，避免占位窗口内两条路径各自 spawn 一次。
		activating := rec.status == chatDelegationQueued && rec.childSessionID == "" && len(rec.dependsOn) > 0
		if !activating || !fromActivation {
			// 参数一致性比对（依赖声明同属节点定义，变更视为冲突）。
			// 激活占位窗口内的外部重试同样守 P1 幂等：同参返回占位中间态，
			// 异参报冲突，不因窗口绕过冲突判定。
			if rec.chatSessionID != chatSessionID || rec.role != role || rec.mode != mode ||
				!stringSliceEqual(rec.dependsOn, dependsOn) {
				s.mu.Unlock()
				// Error 文本带机器码（AppError.Error() 形如 [E_...] 文案），MCP
				// tool_result 仅携带字符串字段，不能依赖单独 code 字段分流。
				return ChatDelegateResult{Status: chatDelegationFailed, Error: model.NewAppError(
					model.ErrCodeChatDelegateConflict, "同一 requestId 的委派参数冲突").Error()}
			}
			result := delegationResult(rec)
			s.mu.Unlock()
			return result
		}
	} else {
		// 登记时增量无环校验：成环零注册、零 spawn、零事件、零槽位占用。
		if s.dagHasCycleLocked(requestID, dependsOn) {
			s.mu.Unlock()
			Logger().Warn("delegate task dependency cycle rejected", "requestId", requestID, "dependsOn", dependsOn)
			return ChatDelegateResult{Status: chatDelegationFailed, Error: model.NewAppError(
				model.ErrCodeChatDelegateCycle, "依赖关系成环").Error()}
		}
		rec = &chatDelegationRecord{
			requestID:     requestID,
			chatSessionID: chatSessionID,
			role:          role,
			mode:          mode,
			task:          p.Task,
			timeoutMs:     p.TimeoutMs,
			dependsOn:     dependsOn,
			status:        chatDelegationQueued,
			createdAt:     time.Now(),
		}
		s.delegations[requestID] = rec
		s.dagNodes[requestID] = &chatDagNode{
			requestID:       requestID,
			dependsOn:       dependsOn,
			status:          chatDelegationQueued,
			parentSessionID: chatSessionID,
		}
		// 未知/未完成依赖：停留 waiting，不占槽位、不 spawn、不发事件。
		if len(dependsOn) > 0 && !s.dagDepsSatisfiedLocked(dependsOn) {
			rec.status = chatDelegationWaiting
			s.dagNodes[requestID].status = chatDelegationWaiting
			result := delegationResult(rec)
			s.mu.Unlock()
			return result
		}
	}

	// 进程槽位非阻塞获取，与 RunChat 同口径；触顶写 failed 并带明确错误码。
	select {
	case s.procSem <- struct{}{}:
	default:
		rec.status = chatDelegationFailed
		rec.errMsg = model.NewAppError(model.ErrCodeChatProcessLimit,
			fmt.Sprintf("同时活跃的对话/子任务已达上限（%d），请等待其他任务空闲后再委派", chatMaxConcurrent)).Error()
		if node := s.dagNodes[requestID]; node != nil {
			node.status = chatDelegationFailed
		}
		result := delegationResult(rec)
		s.mu.Unlock()
		return result
	}

	childID := newChatDelegateSessionID()
	// P2 Q1：spawn 前唯一创建点。真实实现经 git worktree add --detach <父仓根>/.worktree/<childID> HEAD，
	// 失败明确报错、不 spawn、不发事件、不降级共享树；DAG 激活复用 delegateTaskInternal
	// 这条路径，不存在第二套创建分支。调用方持 s.mu，与 git 调用串行。
	worktreePath, wtErr := s.worktreeManager.Create(cwd, childID)
	if wtErr != nil {
		<-s.procSem // 尚未构造 rt，直接归还槽位（不经过 semRelease）
		// 记录原 status 仅供判断，rec/dag 统一转 failed（幂等表与 DAG 节点同状态）。
		rec.status = chatDelegationFailed
		rec.errMsg = wtErr.Error()
		if node := s.dagNodes[requestID]; node != nil {
			node.status = chatDelegationFailed
		}
		result := delegationResult(rec)
		s.mu.Unlock()
		return result
	}
	rt := &chatSessionRuntime{
		chatSessionID:      childID,
		eventChatSessionID: chatSessionID, // 事件投影父会话（子轮次事件走 emitChatTaskEvent 二维）
		cwd:                worktreePath,  // 子会话工作目录恒为独占 worktree
		worktreePath:       worktreePath,
		permissionMode:     settings.PermissionMode,
		modelName:          settings.ModelName,
		launcher:           settings.Launcher,
		claudeSessionID:    "", // 新子会话：不带 --resume 父 session
		lastActive:         time.Now(),
	}
	s.sessions[childID] = rt
	taskID := newChatTaskID()
	turn := &chatTurnRuntime{
		id:            taskID,
		chatSessionID: childID,
		requestID:     requestID,
		prompt:        chatDelegateRolePrompt(role) + p.Task,
	}
	rt.queue = append(rt.queue, turn)
	s.turns[taskID] = turn

	launchName, launchPrefix, resolveErr := chatCommandResolver(rt.launcher)
	var spawnErr error
	if resolveErr == nil {
		spawnErr = s.spawnSessionProcess(rt, worktreePath, launchName, launchPrefix)
	}
	if resolveErr != nil || spawnErr != nil {
		// 启动失败：摘注册表/轮次、归还槽位、幂等记录写 failed。
		// 当前轮不发 done（同步返回工具错误），与 RunChat 启动失败契约一致。
		if cur := s.sessions[childID]; cur == rt {
			delete(s.sessions, childID)
		}
		delete(s.turns, taskID)
		delete(s.eventSeqs, taskID)
		rt.queue = nil
		rt.semRelease.Do(func() { <-s.procSem })
		// P2 Q1：创建成功但 spawn 失败，出锁回收独占目录（幂等，失败仅 Warn）。
		rt.worktreePath = ""
		// DEF-6 防御性对称摘除：当前索引插入点在 spawn 成功之后，本路径正常
		// 无条目可摘；保留幂等摘除兜底（防未来插入点前移或并发窗口残留孤儿
		// 子条目），摘除失败仅 Warn 不改失败返回。
		if _, rmErr := s.removeSessionIndexEntriesLocked(map[string]bool{childID: true}); rmErr != nil {
			Logger().Warn("rollback child session index entry failed", "child", childID, "err", rmErr)
		}
		failErr := resolveErr
		if failErr == nil {
			failErr = fmt.Errorf("启动子会话进程失败: %w", spawnErr)
		}
		rec.status = chatDelegationFailed
		rec.errMsg = failErr.Error()
		if node := s.dagNodes[requestID]; node != nil {
			node.status = chatDelegationFailed
		}
		result := delegationResult(rec)
		s.mu.Unlock()
		s.removeChatWorktree(worktreePath)
		return result
	}

	// spawn 成功回填幂等表与 DAG 节点：子 id / 子轮次 id / running。
	rec.childSessionID = childID
	rec.taskID = taskID
	rec.status = chatDelegationRunning
	if node := s.dagNodes[requestID]; node != nil {
		node.childSessionID = childID
		node.taskID = taskID
		node.status = chatDelegationRunning
	}
	// DEF-6 子会话落索引：子会话元数据（含 ParentID 父子关系）随 sessions.json
	// 持久化，启动重建投影/孙代 cwd 解析/删除级联清理三链路据此恢复。落盘的是
	// 会话元数据，不是调度态——幂等表/DAG/轮次仍纯内存不落盘。持锁形态与
	// CreateChatSession 一致（loadIndex/saveIndex 均在 s.mu 内）。落盘失败不回滚
	// spawn（子进程已在跑）：仅 Warn——子会话退化回落索引前行为（重启后无聚合/
	// 无孙代 cwd 解析），运行期投影（announceSubagent）不受影响。
	now := time.Now()
	childSess := &model.ChatSession{
		ID:          childID,
		DirectoryID: parentDirectoryID,
		Title:       chatDelegateChildSessionTitle(parentTitle, p.Task),
		Cwd:         worktreePath,
		ParentID:    chatSessionID,
		CreatedAt:   now.UnixMilli(),
		UpdatedAt:   now.UnixMilli(),
	}
	if err := s.appendSessionIndexEntryLocked(childSess); err != nil {
		Logger().Warn("persist child session index entry failed",
			"child", childID, "parent", chatSessionID, "err", err)
	}
	result := delegationResult(rec)
	s.mu.Unlock()

	// 公告先行：唯一写入口 announceSubagent 在 emitChatTaskEvent 之外先登记
	// 父子映射并投递公告；后续子轮次事件的自动公告判定幂等跳过，保证公告
	// 严格先于该子会话的任何事件（锁序 eventEmitMu → s.mu → emitCurrent）。
	s.announceSubagent(chatSessionID, childID, requestID)
	s.emitChatTaskEvent("chat-task:queued", map[string]any{
		"taskId":        taskID,
		"chatSessionId": chatSessionID,
		"sessionId":     childID,
		"workState":     model.ChatWorkStateWaiting,
	}, chatSessionID, childID)

	if err := s.advanceSession(rt); err != nil {
		// stdin 写失败：子轮次已由 finishAbnormalTurn 发 done 失败收尾，
		// 这里只回填幂等表（不重复发事件）。
		s.mu.Lock()
		if cur := s.delegations[requestID]; cur != nil {
			cur.status = chatDelegationFailed
			cur.errMsg = err.Error()
			if node := s.dagNodes[requestID]; node != nil {
				node.status = chatDelegationFailed
			}
		}
		result = delegationResult(s.delegations[requestID])
		s.mu.Unlock()
	}
	return result
}

// taskStatus 按 requestId 或 childSessionId 查幂等表，并从真实子轮次状态取
// workState 联动（子轮次已终态时仍以幂等表的 done/failed/cancelled 为准）。
func (s *ChatService) taskStatus(p ChatDelegateLookupParams) ChatDelegateResult {
	s.mu.Lock()
	rec := s.lookupDelegationLocked(p)
	if rec == nil {
		s.mu.Unlock()
		return ChatDelegateResult{Status: chatDelegationFailed, Error: model.NewAppError(
			model.ErrCodeChatDelegateNotFound, "委派任务不存在").Error()}
	}
	taskID := rec.taskID
	result := delegationResult(rec)
	if rec.status == chatDelegationWaiting {
		// 等待方观察面：声明的依赖、尚未 done 的依赖（未知依赖亦计入）与满足标记。
		result.WaitingDeps = s.dagWaitingDepsLocked(rec.dependsOn)
		result.DepsSatisfied = len(result.WaitingDeps) == 0
	}
	s.mu.Unlock()
	if taskID != "" {
		if st := s.GetChatTaskState(taskID); st != nil && st.WorkState != "" {
			result.WorkState = st.WorkState
		}
	}
	return result
}

// taskCancel 按 requestId 或 childSessionId 取消委派：调用真实 CancelChatTask
// （排队摘除 / 执行中 interrupt + 未决审批 deny）并回填 cancelled；终态记录幂等。
func (s *ChatService) taskCancel(p ChatDelegateLookupParams) ChatDelegateResult {
	s.mu.Lock()
	rec := s.lookupDelegationLocked(p)
	if rec == nil {
		s.mu.Unlock()
		return ChatDelegateResult{Status: chatDelegationFailed, Error: model.NewAppError(
			model.ErrCodeChatDelegateNotFound, "委派任务不存在").Error()}
	}
	if rec.status == chatDelegationDone || rec.status == chatDelegationFailed || rec.status == chatDelegationCancelled {
		result := delegationResult(rec)
		s.mu.Unlock()
		return result
	}
	taskID, requestID := rec.taskID, rec.requestID
	s.mu.Unlock()

	if taskID != "" {
		// task_cancel 只中断目标子轮次：按工具面契约「仅对目标子任务中断」，
		// 不向上触碰父轮、也不向下递归其后代（后代继续运行）。
		s.cancelChatTask(taskID, false)
	}
	s.mu.Lock()
	if cur := s.delegations[requestID]; cur != nil {
		cur.status = chatDelegationCancelled
		// DAG 节点同步终态：下游依赖 cancelled 不满足启动条件，等待方保持 waiting。
		if node := s.dagNodes[requestID]; node != nil {
			node.status = chatDelegationCancelled
		}
		rec = cur
	}
	result := delegationResult(rec)
	s.mu.Unlock()
	// 终态广播等待方重新评估（依赖 failed/cancelled 不自动启动、不级联取消兄弟）。
	s.activateReadyDagNodes()
	return result
}

// activateReadyDagNodes 子轮次终态后重新评估所有 waiting DAG 节点：只有直接
// 依赖全部 done 才切回 queued 占位并复用 delegateTask 的同一 spawn 路径；依赖
// failed/cancelled 时保持 waiting（独立分支继续）。锁内占位防并发重复激活。
// 终态回填已出 s.mu，本函数在 s.mu 外读 cwd/settings（二者内部各自持锁）。
func (s *ChatService) activateReadyDagNodes() {
	s.mu.Lock()
	if s.closing {
		// 关停后不再把 waiting 节点切回可启动；spawn 入口另有同锁检查兜住
		// 「占位后 CloseAll 置位」的竞速窗口。
		s.mu.Unlock()
		return
	}
	var ready []*chatDelegationRecord
	for _, node := range s.dagNodes {
		if node.status != chatDelegationWaiting || !s.dagDepsSatisfiedLocked(node.dependsOn) {
			continue
		}
		rec := s.delegations[node.requestID]
		if rec == nil || rec.status != chatDelegationWaiting {
			continue
		}
		rec.status = chatDelegationQueued // 占位：同 requestId 并发重入不再二次 spawn
		node.status = chatDelegationRunning
		ready = append(ready, rec)
	}
	s.mu.Unlock()

	for _, rec := range ready {
		// 同 requestId 重入 delegateTask 命中「激活占位」分支，复用 rec 的
		// task/role/mode/timeoutMs/dependsOn 走既有 spawn + 公告 + 序号出口。
		_ = s.delegateTaskInternal(context.Background(), rec.chatSessionID, ChatDelegateTaskParams{
			Task:      rec.task,
			Role:      rec.role,
			Mode:      rec.mode,
			TimeoutMs: rec.timeoutMs,
			RequestID: rec.requestID,
			DependsOn: rec.dependsOn,
		}, true)
	}
}

// lookupDelegationLocked 按 requestId 优先、childSessionId 兜底查表（调用方持 s.mu）。
func (s *ChatService) lookupDelegationLocked(p ChatDelegateLookupParams) *chatDelegationRecord {
	if p.RequestID != "" {
		return s.delegations[p.RequestID]
	}
	if p.ChildSessionID != "" {
		for _, rec := range s.delegations {
			if rec.childSessionID == p.ChildSessionID {
				return rec
			}
		}
	}
	return nil
}

// delegationResult record → 工具返回值（纯函数）。
func delegationResult(rec *chatDelegationRecord) ChatDelegateResult {
	return ChatDelegateResult{
		RequestID:      rec.requestID,
		TaskID:         rec.taskID,
		ChildSessionID: rec.childSessionID,
		Status:         rec.status,
		DependsOn:      rec.dependsOn,
		ResultRef:      rec.resultRef,
		Reply:          rec.reply,
		CostUSD:        rec.costUSD,
		Error:          rec.errMsg,
	}
}

// recordDelegationCostUSD 把子轮次 result 行的展示成本写入对应幂等记录。
// 仅内存态，不落盘、不改状态、不进入任何会话/M4 聚合；成本为 0（无 result
// 行或非成功轮）时不写，避免覆盖已记录值。
func (s *ChatService) recordDelegationCostUSD(turnID string, costUSD float64) {
	if costUSD <= 0 || turnID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, rec := range s.delegations {
		if rec.taskID == turnID {
			rec.costUSD = costUSD
			return
		}
	}
}

// ===== 子会话轮次终态与父取消级联 =====

// finishDelegationForTurn 子轮次终态回填幂等表（调用方已出 s.mu）。
// 仅子会话（eventChatSessionID 非空）命中；按 taskID 反查记录，不信任调用方
// 传入的 requestId（轮次与父事件并发，反查更稳）。取消优先于错误写 cancelled。
func (s *ChatService) finishDelegationForTurn(rt *chatSessionRuntime, turnID, reply string, canceled bool, resultErr string) {
	if rt == nil || rt.eventChatSessionID == "" {
		return
	}
	s.mu.Lock()
	terminal := false
	for _, rec := range s.delegations {
		if rec.taskID != turnID {
			continue
		}
		switch {
		case canceled:
			rec.status = chatDelegationCancelled
			rec.errMsg = resultErr
		case resultErr != "":
			rec.status = chatDelegationFailed
			rec.errMsg = resultErr
		default:
			rec.status = chatDelegationDone
			rec.resultRef = turnID
			rec.reply = reply
			rec.errMsg = ""
		}
		// DAG 节点状态与幂等表同批次跃迁，下游依赖判定只读注册表单点。
		if node := s.dagNodes[rec.requestID]; node != nil {
			node.status = rec.status
		}
		// 子轮次终态后不再接受该问题的重复应答，清理内存标记防长期驻留。
		delete(s.answeredQuestions, rt.chatSessionID+":"+turnID+":"+rec.requestID)
		terminal = true
		break
	}
	s.mu.Unlock()
	// 出锁后广播等待方重新评估（激活路径需读 cwd/settings，二者内部持 s.mu）。
	if terminal {
		s.activateReadyDagNodes()
	}
}

// awaitingCancelTurnIDsLocked 找 parent 的直接子中「排队中或 requires_action」
// 的轮次 id（调用方持 s.mu）。定位直接子仅取 s.subagents 里 parent 精确匹配
// 的 child，不递归孙辈——不等待的后代必须继续运行。
// 防环复用 clearSubagentProjectionLocked 的 visited 思路：映射若被污染成环，
// 沿 parent 链遍历须在 visited 命中处终止，防持 s.mu 死循环；命中环的 child
// 只 Warn 跳过，不影响其余直接子。
func (s *ChatService) awaitingCancelTurnIDsLocked(parent string) []string {
	var out []string
	visited := map[string]bool{parent: true}
	for child, p := range s.subagents {
		if p != parent || child == parent || visited[child] {
			continue
		}
		visited[child] = true
		// 污染成环检测（不过滤正常链：正常 parent 链上不会有 child 自身）。
		chain := map[string]bool{}
		cycle := false
		for cur := p; cur != ""; cur = s.subagents[cur] {
			if cur == child || chain[cur] {
				cycle = true
				break
			}
			chain[cur] = true
		}
		if cycle {
			Logger().Warn("subagent cycle rejected in cancel cascade", "parent", parent, "child", child)
			continue
		}
		rt := s.sessions[child]
		if rt == nil {
			continue
		}
		waiting := len(rt.queue) > 0
		needsAction := false
		for _, ap := range s.approvals {
			if ap.chatSessionID == child {
				needsAction = true
				break
			}
		}
		if waiting {
			for _, t := range rt.queue {
				out = append(out, t.id)
			}
		} else if needsAction && rt.executing != nil {
			// 执行中且带未决审批（requires_action）：interrupt 让审批自动 deny。
			out = append(out, rt.executing.id)
		}
	}
	return out
}

// cancelWaitingDirectSubagents 父轮取消后级联等待中的直接子（出锁调用，内部
// 逐个走 CancelChatTask 复用排队摘除 / interrupt + settleApprovals 链路）。
func (s *ChatService) cancelWaitingDirectSubagents(parent string) {
	s.mu.Lock()
	ids := s.awaitingCancelTurnIDsLocked(parent)
	s.mu.Unlock()
	for _, id := range ids {
		// cascade=false：被级联的子轮次不再递归到孙辈（不等待的后代继续）。
		s.cancelChatTask(id, false)
	}
}
