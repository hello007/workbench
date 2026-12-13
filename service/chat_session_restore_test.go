package service

// DEF-6 子会话落索引（ChatSession.ParentID）与 DEF-9 restore 重发未决审批的
// 可证伪断言：子会话条目落盘含 parentId、重启重建 subagents 投影与父会话消息
// 聚合、列表过滤、删除级联清条目+子消息文件、spawn 失败回滚零残留、ParentID
// 链污染不死循环、ListChatActiveTasks 恢复重发审批（范围过滤 + 载荷齐全）。
// 全部 fake processFactory，不真调 claude。

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/model"
	"workbench/util/testutil"
)

// newChatSvcWithDataDir 构造指向指定数据根的 ChatService（fake 进程工厂 + fake
// worktree manager + 事件捕获），重启场景用同一 dataDir 建第二个实例断言投影重建。
func newChatSvcWithDataDir(t *testing.T, dataDir string) (*ChatService, *capturedSink) {
	t.Helper()
	orig := chatCommandResolver
	chatCommandResolver = func(launcher string) (string, []string, error) { return "claude", nil, nil }
	t.Cleanup(func() { chatCommandResolver = orig })
	svc := NewChatService(context.Background(), dataDir)
	svc.setWorktreeManager(newFakeChatWorktreeManager(t))
	sink := newCapturedSink()
	svc.SetEventSink(sink)
	return svc, sink
}

// readChatSessionIndexForTest 读取 sessions.json 全部条目（测试专用，不导出）。
func readChatSessionIndexForTest(t *testing.T, dataDir string) []*model.ChatSession {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dataDir, "sessions.json"))
	if err != nil {
		t.Fatalf("读取 sessions.json 失败: %v", err)
	}
	var idx chatSessionIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		t.Fatalf("解析 sessions.json 失败: %v", err)
	}
	return idx.Sessions
}

// chatIndexSessionByID 按 id 查索引条目（查无返回 nil）。
func chatIndexSessionByID(sessions []*model.ChatSession, id string) *model.ChatSession {
	for _, sess := range sessions {
		if sess != nil && sess.ID == id {
			return sess
		}
	}
	return nil
}

// TestChatDelegateChildSessionTitle 子会话索引标题构造：父标题前缀、超长摘要
// 截断（rune 计）、空白兜底、父标题缺省回落。
func TestChatDelegateChildSessionTitle(t *testing.T) {
	long := strings.Repeat("长", 41)
	if got := chatDelegateChildSessionTitle("父标题", long); got != "父标题 · "+strings.Repeat("长", 40)+"…" {
		t.Fatalf("超长摘要应按 rune 截断加省略号: %q", got)
	}
	if got := chatDelegateChildSessionTitle("", "摘要任务"); got != "摘要任务" {
		t.Fatalf("父标题缺省应仅返回摘要: %q", got)
	}
	if got := chatDelegateChildSessionTitle("父标题", "   "); got != "父标题 · 子任务" {
		t.Fatalf("空白任务摘要应用「子任务」兜底: %q", got)
	}
	if got := chatDelegateChildSessionTitle("父标题", "子任务正文"); got != "父标题 · 子任务正文" {
		t.Fatalf("常规标题形态错误: %q", got)
	}
}

// TestDelegateChildSession_IndexLifecycle DEF-6 持久化生命周期全链：
// spawn 落盘含 parentId/Cwd/DirectoryID/Title → 子轮次定型消息落子文件并可经
// 父会话聚合（运行期）→ 列表过滤子会话 → 重启（新 ChatService 同 data 根）重建
// subagents 投影且聚合含子消息 → 删除父会话级联摘子条目+删子消息文件+清投影。
func TestDelegateChildSession_IndexLifecycle(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "ai_chat")
	svc, sink := newChatSvcWithDataDir(t, dataDir)

	parentCwd := t.TempDir()
	parent, err := svc.CreateChatSession("dir-1", "父会话", parentCwd)
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	var senders []chan<- string
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, send := newFakeBlocking("")
		senders = append(senders, send)
		return f
	})

	child := svc.delegateTask(context.Background(), parent.ID, ChatDelegateTaskParams{
		Task: "子任务正文", RequestID: "req-idx-child",
	})
	if child.Status != chatDelegationRunning || child.ChildSessionID == "" {
		t.Fatalf("委派应成功: %+v", child)
	}
	childID := child.ChildSessionID

	// 断言①：子会话条目落盘且字段齐全（parentId 是 DEF-6 的核心断言）。
	entries := readChatSessionIndexForTest(t, dataDir)
	entry := chatIndexSessionByID(entries, childID)
	if entry == nil {
		t.Fatalf("子会话条目应已落索引: %v", entries)
	}
	if entry.ParentID != parent.ID {
		t.Errorf("子条目 parentId 应为父会话 id: got %q want %q", entry.ParentID, parent.ID)
	}
	if entry.DirectoryID != "dir-1" {
		t.Errorf("子条目应继承父目录归属: %q", entry.DirectoryID)
	}
	if entry.Title != "父会话 · 子任务正文" {
		t.Errorf("子条目标题应含父标题与任务摘要: %q", entry.Title)
	}
	svc.mu.Lock()
	childCwd := svc.sessions[childID].cwd
	svc.mu.Unlock()
	if entry.Cwd != childCwd {
		t.Errorf("子条目 Cwd 应为独占 worktree（运行期 cwd 同值）: %q vs %q", entry.Cwd, childCwd)
	}

	// 子轮次收尾：定型消息落子文件，claude session id 回写子条目。
	senders[0] <- assistantLine("claude-child-1", "子定型回复")
	senders[0] <- resultLine("claude-child-1")
	done := sink.waitDone(t)
	if done.TaskID != child.TaskID || done.SessionID != childID {
		t.Fatalf("done 应归属子会话: %+v", done)
	}
	if _, err := os.Stat(svc.messagesFilePath(childID)); err != nil {
		t.Fatalf("子消息文件应已落盘: %v", err)
	}
	entry = chatIndexSessionByID(readChatSessionIndexForTest(t, dataDir), childID)
	if entry == nil || entry.ClaudeSessionID != "claude-child-1" {
		t.Fatalf("子条目应随轮次收尾回写 claude session id: %+v", entry)
	}

	// 断言②：列表过滤——按目录与全量两条路径都不含子会话。
	for _, dirFilter := range []string{"dir-1", ""} {
		list, err := svc.ListChatSessions(dirFilter)
		if err != nil {
			t.Fatalf("ListChatSessions(%q): %v", dirFilter, err)
		}
		for _, item := range list {
			if item.ID == childID {
				t.Errorf("子会话不得入列表（filter=%q）", dirFilter)
			}
		}
		if n := len(list); n != 1 || list[0].ID != parent.ID {
			t.Errorf("列表应只含父会话（filter=%q）: %d 项", dirFilter, n)
		}
	}

	svc.CloseAll()

	// 断言③：重启重建——新 ChatService 同 data 根加载后投影含 child→parent，
	// GetChatSession(父) 聚合子定型消息（带 SessionID 来源标记）。
	svc2, _ := newChatSvcWithDataDir(t, dataDir)
	defer svc2.CloseAll()
	svc2.mu.Lock()
	rebuiltParent, hasProjection := svc2.subagents[childID]
	svc2.mu.Unlock()
	if !hasProjection || rebuiltParent != parent.ID {
		t.Fatalf("重启后 subagents 投影应含 child→parent: got %q exists=%v", rebuiltParent, hasProjection)
	}
	restored, err := svc2.GetChatSession(parent.ID)
	if err != nil {
		t.Fatalf("重启后读取父会话失败: %v", err)
	}
	foundChildMsg := false
	for _, m := range restored.Messages {
		if m.Content == "子定型回复" && m.SessionID == childID {
			foundChildMsg = true
		}
	}
	if !foundChildMsg {
		t.Fatalf("重启后父会话聚合应含子定型消息（sessionId=%s）: %+v", childID, restored.Messages)
	}
	list, err := svc2.ListChatSessions("dir-1")
	if err != nil {
		t.Fatalf("重启后 ListChatSessions: %v", err)
	}
	if len(list) != 1 || list[0].ID != parent.ID {
		t.Fatalf("重启后列表仍应过滤子会话: %+v", list)
	}

	// 断言④：删除父会话——持久化级联摘子条目 + 删子消息文件 + 清内存投影。
	if err := svc2.DeleteChatSession(parent.ID); err != nil {
		t.Fatalf("DeleteChatSession: %v", err)
	}
	entries = readChatSessionIndexForTest(t, dataDir)
	if chatIndexSessionByID(entries, parent.ID) != nil || chatIndexSessionByID(entries, childID) != nil {
		t.Fatalf("删除父会话后父子条目都应摘除: %v", entries)
	}
	if _, err := os.Stat(svc2.messagesFilePath(childID)); !os.IsNotExist(err) {
		t.Fatalf("子消息文件应随级联删除: %v", err)
	}
	if _, err := os.Stat(svc2.messagesFilePath(parent.ID)); !os.IsNotExist(err) {
		t.Fatalf("父消息文件应已删除: %v", err)
	}
	svc2.mu.Lock()
	_, projectionLeft := svc2.subagents[childID]
	svc2.mu.Unlock()
	if projectionLeft {
		t.Fatal("删除父会话后内存投影应同步清理（防重启重建幽灵投影）")
	}
	if _, err := svc2.GetChatSession(parent.ID); err == nil {
		t.Fatal("父会话应已不可读")
	}
}

// TestDelegateChildSession_SpawnFailureRollsBackIndexEntry spawn 失败回滚：
// 索引零子条目残留（防御性摘除兜底）、事件面零变化（不发 chat-task:*/chat-approval:*）。
func TestDelegateChildSession_SpawnFailureRollsBackIndexEntry(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "父会话", t.TempDir())
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		f.startErr = errors.New("fake spawn failed")
		return f
	})
	got := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "回滚任务", RequestID: "req-idx-rollback",
	})
	if got.Status != chatDelegationFailed || !strings.Contains(got.Error, "启动子会话进程失败") {
		t.Fatalf("spawn 应失败: %+v", got)
	}
	entries := readChatSessionIndexForTest(t, svc.dataDir)
	if n := len(entries); n != 1 || entries[0].ID != sess.ID {
		t.Fatalf("spawn 失败不得残留子会话索引条目: %d 项 %+v", n, entries)
	}
	for _, item := range entries {
		if item.ParentID != "" {
			t.Fatalf("任何条目不得残留 parentId: %s → %s", item.ID, item.ParentID)
		}
	}
	for _, name := range sink.names() {
		if strings.HasPrefix(name, "chat-task:") || strings.HasPrefix(name, "chat-approval:") {
			t.Fatalf("spawn 失败不得发事件: %s", name)
		}
	}
}

// TestRestoreSubagentProjection_PollutedParentIdChains ParentID 链污染（历史数据
// 可能被手改损坏）：环 A↔B、自环、父缺失、合法链并存——重建只注册合法条目，
// 构造完成即证不死循环；列表过滤对全部子条目（含污染链）生效。
func TestRestoreSubagentProjection_PollutedParentIdChains(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "ai_chat")
	idxJSON := `{"schemaVersion":1,"sessions":[
		{"id":"chatsession-cycle-a","directoryId":"d","title":"A","cwd":"C:/x","parentId":"chatsession-cycle-b","createdAt":1,"updatedAt":1},
		{"id":"chatsession-cycle-b","directoryId":"d","title":"B","cwd":"C:/x","parentId":"chatsession-cycle-a","createdAt":1,"updatedAt":1},
		{"id":"chatsession-self","directoryId":"d","title":"S","cwd":"C:/x","parentId":"chatsession-self","createdAt":1,"updatedAt":1},
		{"id":"chatsession-orphan","directoryId":"d","title":"O","cwd":"C:/x","parentId":"chatsession-missing","createdAt":1,"updatedAt":1},
		{"id":"chatsession-parent","directoryId":"d","title":"P","cwd":"C:/x","createdAt":1,"updatedAt":1},
		{"id":"chatsession-child","directoryId":"d","title":"C","cwd":"C:/x","parentId":"chatsession-parent","createdAt":1,"updatedAt":1}
	]}`
	testutil.WriteFile(t, filepath.Join(dataDir, "sessions.json"), idxJSON)

	svc, _ := newChatSvcWithDataDir(t, dataDir)
	defer svc.CloseAll()

	svc.mu.Lock()
	projection := make(map[string]string, len(svc.subagents))
	for child, parent := range svc.subagents {
		projection[child] = parent
	}
	svc.mu.Unlock()
	if len(projection) != 1 || projection["chatsession-child"] != "chatsession-parent" {
		t.Fatalf("仅合法 child→parent 条目应重建（污染链全跳过）: %v", projection)
	}
	list, err := svc.ListChatSessions("")
	if err != nil {
		t.Fatalf("ListChatSessions: %v", err)
	}
	if len(list) != 1 || list[0].ID != "chatsession-parent" {
		t.Fatalf("列表应只含父条目（污染子条目一并过滤）: %+v", list)
	}
	if _, err := svc.GetChatSession("chatsession-parent"); err != nil {
		t.Fatalf("污染链不得影响正常会话读取: %v", err)
	}
}

// sinkApprovalRequests 抽取已捕获的 chat-approval:request 载荷（保持捕获顺序）。
func sinkApprovalRequests(t *testing.T, sink *capturedSink) []model.ChatApprovalRequest {
	t.Helper()
	sink.mu.Lock()
	defer sink.mu.Unlock()
	var out []model.ChatApprovalRequest
	for _, e := range sink.events {
		if e.name != "chat-approval:request" || len(e.data) == 0 {
			continue
		}
		r, ok := e.data[0].(model.ChatApprovalRequest)
		if !ok {
			t.Fatalf("chat-approval:request 载荷应为 ChatApprovalRequest，got %T", e.data[0])
		}
		out = append(out, r)
	}
	return out
}

// resetCapturedSink 清空已捕获事件（分段断言重发范围用）。
func resetCapturedSink(sink *capturedSink) {
	sink.mu.Lock()
	sink.events = nil
	sink.mu.Unlock()
}

// TestListChatActiveTasks_ReemitsPendingApprovals DEF-9 恢复副作用：注册在册
// 未决审批后 ListChatActiveTasks 重发 chat-approval:request——范围过滤（父会话
// 含其子会话审批、范围外不重发、空 id=全部）、载荷与 registerApproval 首次注册
// 同形态、审批摘除后不再重发。
func TestListChatActiveTasks_ReemitsPendingApprovals(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	const parent, child, other = "parent", "child", "other-session"
	pTurn := &chatTurnRuntime{id: "task-p", chatSessionID: parent}
	cTurn := &chatTurnRuntime{id: "task-c", chatSessionID: child}
	oTurn := &chatTurnRuntime{id: "task-o", chatSessionID: other}
	svc.mu.Lock()
	svc.turns[pTurn.id], svc.turns[cTurn.id], svc.turns[oTurn.id] = pTurn, cTurn, oTurn
	svc.sessions[parent] = &chatSessionRuntime{chatSessionID: parent, executing: pTurn}
	svc.sessions[child] = &chatSessionRuntime{chatSessionID: child, eventChatSessionID: parent, executing: cTurn}
	svc.sessions[other] = &chatSessionRuntime{chatSessionID: other, executing: oTurn}
	svc.subagents[child] = parent
	// 审批真实形状（registerApproval 置法）：子审批 chatSessionID=sourceSessionID=子 id，
	// 父审批 sourceSessionID 恒空。
	svc.approvals["ap-b-parent"] = &chatApproval{
		requestID: "ap-b-parent", chatSessionID: parent, turnID: "task-p",
		toolName: "Bash", input: map[string]any{"command": "echo hi"}, description: "父审批",
	}
	svc.approvals["ap-a-child"] = &chatApproval{
		requestID: "ap-a-child", chatSessionID: child, sourceSessionID: child, turnID: "task-c",
		toolName: "Write", input: map[string]any{"file_path": "a.go"}, description: "子审批",
	}
	svc.approvals["ap-z-other"] = &chatApproval{
		requestID: "ap-z-other", chatSessionID: other, sourceSessionID: other, turnID: "task-o",
		toolName: "Bash", description: "他人审批",
	}
	svc.mu.Unlock()

	// 指定父会话：只重发该会话及其子会话审批（范围外的他人审批不重发）。
	if tasks := svc.ListChatActiveTasks(parent); len(tasks) != 2 {
		t.Fatalf("父会话范围应含 2 条在途轮次（父+子）: %+v", tasks)
	}
	reqs := sinkApprovalRequests(t, sink)
	if len(reqs) != 2 {
		t.Fatalf("应重发 2 条审批（父+子）: %d %v", len(reqs), reqs)
	}
	// 重发顺序按 requestID 字典序（恢复重发无时间基准，取确定序）。
	if reqs[0].RequestID != "ap-a-child" || reqs[1].RequestID != "ap-b-parent" {
		t.Fatalf("重发应按 requestID 字典序: %v", reqs)
	}
	c := reqs[0]
	if c.ChatSessionID != child || c.SourceSessionID != child || c.TaskID != "task-c" ||
		c.ToolName != "Write" || c.Description != "子审批" || c.Input["file_path"] != "a.go" {
		t.Fatalf("子审批重发载荷错误: %+v", c)
	}
	p := reqs[1]
	if p.ChatSessionID != parent || p.SourceSessionID != "" || p.TaskID != "task-p" ||
		p.ToolName != "Bash" || p.Description != "父审批" || p.Input["command"] != "echo hi" {
		t.Fatalf("父审批重发载荷错误: %+v", p)
	}

	// 指定他人会话：只重发该会话自己的审批。
	resetCapturedSink(sink)
	if tasks := svc.ListChatActiveTasks(other); len(tasks) != 1 {
		t.Fatalf("他人会话范围应含 1 条在途轮次: %+v", tasks)
	}
	reqs = sinkApprovalRequests(t, sink)
	if len(reqs) != 1 || reqs[0].RequestID != "ap-z-other" {
		t.Fatalf("指定他人会话应只重发其自身审批: %v", reqs)
	}

	// 空 id=全部（三条审批全部重发）。
	resetCapturedSink(sink)
	if tasks := svc.ListChatActiveTasks(""); len(tasks) != 3 {
		t.Fatalf("空 id 应返回全部在途轮次: %+v", tasks)
	}
	if reqs = sinkApprovalRequests(t, sink); len(reqs) != 3 {
		t.Fatalf("空 id 应重发全部审批: %d %v", len(reqs), reqs)
	}

	// 审批表即未决集：应答摘除（进程退出 settleApprovals 同形）后不再重发。
	svc.mu.Lock()
	delete(svc.approvals, "ap-z-other")
	svc.mu.Unlock()
	resetCapturedSink(sink)
	_ = svc.ListChatActiveTasks("")
	if reqs = sinkApprovalRequests(t, sink); len(reqs) != 2 {
		t.Fatalf("已摘除审批不得重发: %d %v", len(reqs), reqs)
	}
}

// reemitRaceSink 首条 chat-approval:request 转发前执行一次钩子：模拟快照取定后
// settleApprovals 在重发间隙摘除其他审批（TOCTOU 竞态注入点，emit 时服务侧不持
// 任何锁，钩子内取 s.mu 安全）。单发即卸，不影响后续事件。
type reemitRaceSink struct {
	inner *capturedSink
	hook  func()
}

func (h *reemitRaceSink) Emit(name string, data ...any) {
	if name == "chat-approval:request" && h.hook != nil {
		fn := h.hook
		h.hook = nil
		fn()
	}
	h.inner.Emit(name, data...)
}

// TestListChatActiveTasks_ReemitSkipsApprovalSettledAfterSnapshot 快照-重发间隙
// 竞态（TOCTOU）：审批在快照之后、重发之前被摘除（settleApprovals 同形）时，
// 逐条复核使该审批不再重发——否则 cancelled 已先行广播、重发随后到达，前端
// 去重不命中（cancelled 已撤队列项），已终结审批弹窗复活。注入点为首条重发
// 事件转发前，确定性地落在复核窗口内，不依赖真实并发时序。
func TestListChatActiveTasks_ReemitSkipsApprovalSettledAfterSnapshot(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	const session = "race-session"
	rTurn := &chatTurnRuntime{id: "task-r", chatSessionID: session}
	svc.mu.Lock()
	svc.turns[rTurn.id] = rTurn
	svc.sessions[session] = &chatSessionRuntime{chatSessionID: session, executing: rTurn}
	svc.approvals["race-ap-1"] = &chatApproval{
		requestID: "race-ap-1", chatSessionID: session, turnID: "task-r",
		toolName: "Bash", description: "先重发",
	}
	svc.approvals["race-ap-2"] = &chatApproval{
		requestID: "race-ap-2", chatSessionID: session, turnID: "task-r",
		toolName: "Bash", description: "快照后摘除",
	}
	svc.mu.Unlock()

	race := &reemitRaceSink{inner: sink}
	svc.SetEventSink(race)
	race.hook = func() {
		svc.mu.Lock()
		delete(svc.approvals, "race-ap-2")
		svc.mu.Unlock()
	}

	_ = svc.ListChatActiveTasks("")
	reqs := sinkApprovalRequests(t, sink)
	if len(reqs) != 1 || reqs[0].RequestID != "race-ap-1" {
		t.Fatalf("快照后摘除的审批不得重发（仅 race-ap-1）: %d %v", len(reqs), reqs)
	}
}
