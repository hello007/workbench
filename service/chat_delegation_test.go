package service

// ACP P1 阶段 2 单测：真实子会话运行、公告先行、父取消精确级联、槽位触顶、
// 幂等表回填。全部使用 fake processFactory，不真调 claude。

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/model"
)

// ===== 阶段 1 既有契约（阶段 2 语义更新：委派成功即 running 并起子会话）=====

// TestBuildChatArgsWithMCP：空配置零影响，非空配置在参数末尾追加一对。
func TestBuildChatArgsWithMCP(t *testing.T) {
	base := buildChatArgs("", "default", "")
	got := buildChatArgsWithMCP("", "default", "", "")
	if strings.Join(got, " ") != strings.Join(base, " ") {
		t.Fatalf("空 mcpConfig 应零影响: got %v base %v", got, base)
	}

	cfg := `{"mcpServers":{"workbench-delegate":{"type":"stdio","command":"workbench.exe","args":["--mcp-bridge"]}}}`
	got = buildChatArgsWithMCP("sid", "acceptEdits", "sonnet", cfg)
	want := append([]string{}, buildChatArgs("sid", "acceptEdits", "sonnet")...)
	want = append(want, "--mcp-config", cfg)
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("mcpConfig 追加错误:\n got %v\nwant %v", got, want)
	}
	if len(got) < 2 || got[len(got)-2] != "--mcp-config" {
		t.Fatalf("--mcp-config 应在末尾成对出现: %v", got)
	}
}

// TestDelegateTaskIdempotency：同 requestId 同参返回同一工作；参数冲突报错；
// 空 requestId 每次生成新键；角色/mode/timeout 校验。
func TestDelegateTaskIdempotency(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})

	ctx := context.Background()
	parent := "chatsession-parent"
	p := ChatDelegateTaskParams{Task: "分析代码", Role: "review", Mode: "async", RequestID: "req-1"}
	first := svc.delegateTask(ctx, parent, p)
	if first.Status != chatDelegationRunning || first.RequestID != "req-1" || first.ChildSessionID == "" || first.TaskID == "" {
		t.Fatalf("首次委派应起子会话并回填 running: %+v", first)
	}
	second := svc.delegateTask(ctx, parent, p)
	if second.RequestID != first.RequestID || second.Status != first.Status ||
		second.ChildSessionID != first.ChildSessionID || second.TaskID != first.TaskID {
		t.Fatalf("同 requestId 同参应返回同一工作: first=%+v second=%+v", first, second)
	}

	conflict := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "别的任务", RequestID: "req-1"})
	// 断言机器码本身：NewAppError(code, "").Message 恒为空串，contains 空串
	// 属空跑假绿；Error 文本必须带 [E_...] 才可辨识分流。
	if !strings.Contains(conflict.Error, model.ErrCodeChatDelegateConflict) {
		t.Fatalf("参数冲突应返回冲突错误码: %+v", conflict)
	}

	auto1 := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "自动键1"})
	auto2 := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "自动键2"})
	if auto1.RequestID == "" || auto2.RequestID == "" || auto1.RequestID == auto2.RequestID {
		t.Fatalf("空 requestId 应各自生成新键: %s / %s", auto1.RequestID, auto2.RequestID)
	}

	invalid := []ChatDelegateTaskParams{
		{Task: ""},
		{Task: "x", Role: "unknown"},
		{Task: "x", Mode: "unknown"},
		{Task: "x", Mode: "wait", TimeoutMs: 45001},
	}
	for _, p := range invalid {
		if got := svc.delegateTask(ctx, parent, p); got.Status != chatDelegationFailed {
			t.Fatalf("非法入参应失败: %+v → %+v", p, got)
		}
	}
}

// TestDelegateLookupAndCancel：requestId 优先、childSessionId 兜底；取消幂等；
// 查无报错。取消走真实子轮次 CancelChatTask（执行中 interrupt）。
func TestDelegateLookupAndCancel(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	ctx := context.Background()
	parent := "chatsession-parent"

	r := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "任务", RequestID: "req-lookup"})
	if r.RequestID != "req-lookup" || r.ChildSessionID == "" {
		t.Fatalf("委派失败: %+v", r)
	}
	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-lookup"})
	if st.Status != chatDelegationRunning {
		t.Fatalf("查状态应为 running: %+v", st)
	}

	byChild := svc.taskStatus(ChatDelegateLookupParams{ChildSessionID: r.ChildSessionID})
	if byChild.RequestID != "req-lookup" {
		t.Fatalf("childSessionId 应能查到: %+v", byChild)
	}

	c1 := svc.taskCancel(ChatDelegateLookupParams{RequestID: "req-lookup"})
	c2 := svc.taskCancel(ChatDelegateLookupParams{ChildSessionID: r.ChildSessionID})
	if c1.Status != chatDelegationCancelled || c2.Status != chatDelegationCancelled {
		t.Fatalf("取消应幂等: %+v / %+v", c1, c2)
	}

	missing := svc.taskStatus(ChatDelegateLookupParams{RequestID: "not-exist"})
	if !strings.Contains(missing.Error, model.ErrCodeChatDelegateNotFound) {
		t.Fatalf("查无应返回 not found 错误码: %+v", missing)
	}
}

// TestMcpIPCTokenGuard：无 token/错 token 返回 401，正确 token 转发到工具分派。
func TestMcpIPCTokenGuard(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	ipc, err := svc.startChatMcpIPC()
	if err != nil {
		t.Fatalf("启动 IPC 失败: %v", err)
	}
	defer ipc.close()

	body := `{"tool":"delegate_task","chatSessionId":"p","params":{"task":"t","requestId":"ipc-req"}}`
	post := func(token string) int {
		req := httptest.NewRequest(http.MethodPost, "/delegate", bytes.NewBufferString(body))
		if token != "" {
			req.Header.Set("X-Workbench-MCP-Token", token)
		}
		rec := httptest.NewRecorder()
		ipc.handleDelegate(rec, req)
		return rec.Code
	}
	if code := post(""); code != http.StatusUnauthorized {
		t.Fatalf("无 token 应 401，实际 %d", code)
	}
	if code := post("wrong"); code != http.StatusUnauthorized {
		t.Fatalf("错 token 应 401，实际 %d", code)
	}
	if code := post(ipc.token); code != http.StatusOK {
		t.Fatalf("正确 token 应 200，实际 %d", code)
	}
}

// TestMcpBridgeProtocol：initialize / tools/list / tools/call 经 bridge 回到 IPC。
func TestMcpBridgeProtocol(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	ipc, err := svc.startChatMcpIPC()
	if err != nil {
		t.Fatalf("启动 IPC 失败: %v", err)
	}
	defer ipc.close()

	bridge := &chatMcpBridge{addr: ipc.addr, token: ipc.token, client: &http.Client{Timeout: 5 * time.Second}}

	initResp := bridge.handle(mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "initialize"})
	if initResp.Error != nil {
		t.Fatalf("initialize 失败: %+v", initResp.Error)
	}

	listResp := bridge.handle(mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(`2`), Method: "tools/list"})
	listBytes, _ := json.Marshal(listResp)
	for _, tool := range []string{chatToolDelegateTask, chatToolTaskStatus, chatToolTaskCancel} {
		if !strings.Contains(string(listBytes), tool) {
			t.Fatalf("tools/list 缺 %s: %s", tool, listBytes)
		}
	}

	callResp := bridge.handle(mcpRequest{
		JSONRPC: "2.0", ID: json.RawMessage(`3`), Method: "tools/call",
		Params: json.RawMessage(`{"name":"delegate_task","arguments":{"task":"T","requestId":"bridge-req"}}`),
	})
	callBytes, _ := json.Marshal(callResp)
	if !strings.Contains(string(callBytes), "bridge-req") {
		t.Fatalf("tools/call 应回到 IPC 并带回 requestId: %s", callBytes)
	}

	unknown := bridge.handle(mcpRequest{JSONRPC: "2.0", ID: json.RawMessage(`4`), Method: "server/discover"})
	if unknown.Error == nil || unknown.Error.Code != -32601 {
		t.Fatalf("未知方法应 Method not found: %+v", unknown)
	}
}

// ===== 阶段 2 新增 =====

func delegateArgsContain(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}

// TestDelegateTask_SpawnsIndependentChildRuntime 子会话独立运行时：子 id 作
// s.sessions 键、父 id 存 eventChatSessionID、claudeSessionID 空（无 --resume）、
// 工作目录取父会话快照、prompt 只含角色指令 + 任务正文（不复制父历史）。
func TestDelegateTask_SpawnsIndependentChildRuntime(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "父会话", "C:/proj/parent")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})

	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "审查这段代码", Role: "review", RequestID: "req-runtime",
	})
	if r.Status != chatDelegationRunning || r.ChildSessionID == "" || r.TaskID == "" {
		t.Fatalf("委派应起子会话: %+v", r)
	}
	if r.ChildSessionID == sess.ID {
		t.Fatal("子会话 id 不得等于父会话 id")
	}

	svc.mu.Lock()
	rt, ok := svc.sessions[r.ChildSessionID]
	turn := svc.turns[r.TaskID]
	parentRT := svc.sessions[sess.ID]
	svc.mu.Unlock()
	if !ok || rt == nil || parentRT != nil {
		t.Fatalf("子会话须独立注册（s.sessions 键为子 id），父会话不应被 spawn: rt=%v parentRT=%v", rt, parentRT)
	}
	if rt.eventChatSessionID != sess.ID {
		t.Errorf("eventChatSessionId: got %q want %q", rt.eventChatSessionID, sess.ID)
	}
	if rt.claudeSessionID != "" {
		t.Errorf("子会话不得预载父 claude session（--resume）: %q", rt.claudeSessionID)
	}
	// Q1 worktree 隔离：子 cwd 为独占 worktree，父会话 cwd 保持不变。
	// fake manager 在 sess.Cwd（"C:/proj/parent"）下按精确 childID 建目录。
	if want := filepath.Join(sess.Cwd, chatWorktreeDirName, r.ChildSessionID); rt.cwd != want {
		t.Errorf("cwd: got %q want %q", rt.cwd, want)
	}
	if turn == nil || turn.chatSessionID != r.ChildSessionID || turn.prompt == "" {
		t.Fatalf("子轮次未注册或归属错误: %+v", turn)
	}

	fake := (*fakes)[0]
	fake.mu.Lock()
	args := append([]string(nil), fake.gotArgs...)
	fake.mu.Unlock()
	if delegateArgsContain(args, "--resume") {
		t.Errorf("子会话不得带 --resume: %v", args)
	}
	waitFor(t, 2*time.Second, func() bool { return len(fake.stdinSnapshot()) > 0 })
	lines := fake.stdinSnapshot()
	if len(lines) == 0 || !strings.Contains(lines[0], "审查这段代码") {
		t.Fatalf(" stdin 应含任务正文: %v", lines)
	}
	if !strings.Contains(lines[0], "代码评审") {
		t.Errorf("review 角色指令缺失: %s", lines[0])
	}
	if strings.Contains(lines[0], "父历史") {
		t.Errorf("子会话 prompt 复制了父历史: %s", lines[0])
	}
}

// TestDelegateTask_AnnounceBeforeChildEvents 公告先行与父/子二维载荷：
// 公告必须是该子会话第一个事件，queued/started/output/done 的
// chatSessionId=父、sessionId=子。
func TestDelegateTask_AnnounceBeforeChildEvents(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "父会话", "C:/proj/parent")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fake, sender := newFakeBlocking("")
	defer fake.Kill()
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })

	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "子任务", RequestID: "req-announce",
	})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}

	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	if len(events) < 3 {
		t.Fatalf("事件数不足: %v", sink.names())
	}
	if events[0].name != "chat-task:subagent" {
		t.Fatalf("公告必须最先投递: %v", sink.names())
	}
	if events[1].name != "chat-task:queued" || events[2].name != "chat-task:started" {
		t.Fatalf("公告后应为 queued → started: %v", sink.names())
	}
	announce, ok := events[0].data[0].(map[string]any)
	if !ok || announce["childSessionId"] != r.ChildSessionID || announce["parentSessionId"] != sess.ID {
		t.Fatalf("公告载荷错误: %v", events[0].data[0])
	}
	for _, e := range events[1:3] {
		m, ok := e.data[0].(map[string]any)
		if !ok {
			t.Fatalf("%s 载荷非 map", e.name)
		}
		if m["chatSessionId"] != sess.ID || m["sessionId"] != r.ChildSessionID {
			t.Errorf("%s 维度错误: chatSessionId=%v sessionId=%v", e.name, m["chatSessionId"], m["sessionId"])
		}
	}
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("公告仅一次: got %d", n)
	}

	// 子会话 output 与 done 同样带父/子二维。
	sender <- assistantLine("claude-child", "子回复")
	sender <- resultLine("claude-child")
	done := sink.waitDone(t)
	if done.TaskID != r.TaskID || done.ChatSessionID != sess.ID || done.SessionID != r.ChildSessionID {
		t.Errorf("done 维度错误: %+v", done)
	}
	sink.mu.Lock()
	events = append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	seenOutput := false
	for _, e := range events {
		if e.name != "chat-task:output" {
			continue
		}
		m, ok := e.data[0].(map[string]any)
		if ok && m["chatSessionId"] == sess.ID && m["sessionId"] == r.ChildSessionID {
			seenOutput = true
		}
	}
	if !seenOutput {
		t.Error("子会话 output 未带父/子二维")
	}
}

// TestDelegateTask_RequestIDInEventsAndState P1 阶段 3：委派稳定 requestId
// 贯穿公告/queued/started/output/done 与状态查询；done 在轮次摘除后仍带值，
// 状态查询按父会话口径回传父 ChatSessionID 与子 SessionID。
func TestDelegateTask_RequestIDInEventsAndState(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "父会话", "C:/proj/parent")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fake, sender := newFakeBlocking("")
	defer fake.Kill()
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })

	const requestID = "req-events-1"
	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "子任务", RequestID: requestID,
	})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}

	// 与 emitChatTaskEvent 同口径的状态基准：父 id / 子 id / requestId / eventSeq
	st := svc.GetChatTaskState(r.TaskID)
	if st == nil {
		t.Fatal("子轮次在途查询为空")
	}
	if st.ChatSessionID != sess.ID || st.SessionID != r.ChildSessionID ||
		st.RequestID != requestID || st.EventSeq <= 0 {
		t.Fatalf("子轮次状态维度错误: %+v", st)
	}

	// 按父会话过滤命中子轮次；按子 id 过滤不命中（父口径）
	byParent := svc.ListChatActiveTasks(sess.ID)
	found := false
	for _, item := range byParent {
		if item.TaskID == r.TaskID {
			found = true
			if item.ChatSessionID != sess.ID || item.SessionID != r.ChildSessionID ||
				item.RequestID != requestID || item.EventSeq <= 0 {
				t.Errorf("ListChatActiveTasks 子轮次字段错误: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("按父会话过滤未命中子轮次: %+v", byParent)
	}
	if got := svc.ListChatActiveTasks(r.ChildSessionID); len(got) != 0 {
		t.Errorf("按子会话 id 过滤不应命中（父口径）: %+v", got)
	}
	if got := svc.ListChatActiveTasks(""); len(got) == 0 {
		t.Error("空 id 应返回全部会话在途轮次")
	}

	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	if len(events) < 3 || events[0].name != "chat-task:subagent" {
		t.Fatalf("公告须先行: %v", sink.names())
	}
	seen := map[string]bool{}
	for _, e := range events {
		m, ok := e.data[0].(map[string]any)
		if !ok {
			continue
		}
		switch e.name {
		case "chat-task:subagent", "chat-task:queued", "chat-task:started":
			if m["requestId"] != requestID {
				t.Errorf("%s requestId: got %v want %q", e.name, m["requestId"], requestID)
			}
			seen[e.name] = true
		}
	}
	for _, name := range []string{"chat-task:subagent", "chat-task:queued", "chat-task:started"} {
		if !seen[name] {
			t.Errorf("未捕获 %s", name)
		}
	}

	sender <- assistantLine("claude-child", "子回复")
	sender <- resultLine("claude-child")
	// done 发出时轮次已从 s.turns 摘除，requestId 由幂等表按 taskID 反查回填
	done := sink.waitDone(t)
	if done.RequestID != requestID || done.TaskID != r.TaskID ||
		done.ChatSessionID != sess.ID || done.SessionID != r.ChildSessionID {
		t.Errorf("done 身份/维度错误: %+v", done)
	}
	sink.mu.Lock()
	events = append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	seenOutput := false
	for _, e := range events {
		if e.name != "chat-task:output" {
			continue
		}
		m, ok := e.data[0].(map[string]any)
		if !ok {
			t.Fatalf("output 载荷非 map: %T", e.data[0])
		}
		if m["requestId"] != requestID {
			t.Errorf("output requestId: got %v want %q", m["requestId"], requestID)
		}
		seenOutput = true
	}
	if !seenOutput {
		t.Error("未捕获 output 事件")
	}
}

// TestDelegateTask_ProcessLimit 槽位触顶：复用 E_CHAT_PROCESS_LIMIT，不静默
// 排队；幂等表写 failed 且错误码可辨识。
func TestDelegateTask_ProcessLimit(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	for i := 0; i < chatMaxConcurrent; i++ {
		svc.procSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < chatMaxConcurrent; i++ {
			<-svc.procSem
		}
	}()

	r := svc.delegateTask(context.Background(), "parent", ChatDelegateTaskParams{
		Task: "触顶任务", RequestID: "req-limit",
	})
	if r.Status != chatDelegationFailed {
		t.Fatalf("槽位触顶应失败: %+v", r)
	}
	if !strings.Contains(r.Error, model.ErrCodeChatProcessLimit) {
		t.Fatalf("应返回 E_CHAT_PROCESS_LIMIT 错误码: %s", r.Error)
	}
	svc.mu.Lock()
	rec := svc.delegations["req-limit"]
	status := ""
	if rec != nil {
		status = rec.status
	}
	svc.mu.Unlock()
	if status != chatDelegationFailed {
		t.Errorf("幂等表应写 failed: %q", status)
	}
}

// TestDelegateTask_ResultBackfill 子轮次真实终态回填幂等表：done 后
// status=done / resultRef / reply；taskStatus 与真实子会话联动。
func TestDelegateTask_ResultBackfill(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "父会话", "C:/proj/parent")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fake, sender := newFakeBlocking("")
	defer fake.Kill()
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })

	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "回填任务", RequestID: "req-done",
	})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-done"})
	if st.Status != chatDelegationRunning || st.WorkState != model.ChatWorkStateRunning {
		t.Fatalf("taskStatus 未与子轮次联动: %+v", st)
	}

	sender <- assistantLine("claude-child", "子回复全文")
	sender <- resultLine("claude-child")
	done := sink.waitDone(t)
	if done.TaskID != r.TaskID {
		t.Fatalf("done 轮次不对: %+v", done)
	}
	st = svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-done"})
	if st.Status != chatDelegationDone || st.ResultRef != r.TaskID || st.Reply != "子回复全文" {
		t.Fatalf("终态未回填: %+v", st)
	}

	// 同 requestId 重试返回同一 durable work（不新建子任务）。
	retry := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "回填任务", RequestID: "req-done",
	})
	if retry.ChildSessionID != r.ChildSessionID || retry.TaskID != r.TaskID || retry.Status != chatDelegationDone {
		t.Errorf("幂等重试应返回同一工作: first=%+v retry=%+v", r, retry)
	}
}

// TestCancelChatTask_CascadesOnlyAwaitingDirectChildren 父轮取消仅级联
// 「排队中或 requires_action」的直接子：执行中无审批的子、孙辈、他人子继续。
func TestCancelChatTask_CascadesOnlyAwaitingDirectChildren(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	const parent = "parent"
	const c1, c2, c3, g1, other = "child-queued", "child-running", "child-approval", "grandchild", "other-child"

	parentTurn := &chatTurnRuntime{id: "task-parent", chatSessionID: parent}
	c1Turn := &chatTurnRuntime{id: "task-c1", chatSessionID: c1}
	c2Turn := &chatTurnRuntime{id: "task-c2", chatSessionID: c2}
	c3Turn := &chatTurnRuntime{id: "task-c3", chatSessionID: c3}
	g1Turn := &chatTurnRuntime{id: "task-g1", chatSessionID: g1}
	otherTurn := &chatTurnRuntime{id: "task-other", chatSessionID: other}

	svc.mu.Lock()
	for _, turn := range []*chatTurnRuntime{parentTurn, c1Turn, c2Turn, c3Turn, g1Turn, otherTurn} {
		svc.turns[turn.id] = turn
	}
	svc.sessions[parent] = &chatSessionRuntime{chatSessionID: parent, executing: parentTurn}
	svc.sessions[c1] = &chatSessionRuntime{chatSessionID: c1, eventChatSessionID: parent, queue: []*chatTurnRuntime{c1Turn}}
	svc.sessions[c2] = &chatSessionRuntime{chatSessionID: c2, eventChatSessionID: parent, executing: c2Turn}
	svc.sessions[c3] = &chatSessionRuntime{chatSessionID: c3, eventChatSessionID: parent, executing: c3Turn}
	svc.sessions[g1] = &chatSessionRuntime{chatSessionID: g1, eventChatSessionID: c1, queue: []*chatTurnRuntime{g1Turn}}
	svc.sessions[other] = &chatSessionRuntime{chatSessionID: other, eventChatSessionID: "other-parent", queue: []*chatTurnRuntime{otherTurn}}
	// 子会话审批的真实形状：sourceSessionID 由 registerApproval 置为子会话 id。
	svc.approvals["ap-c3"] = &chatApproval{requestID: "ap-c3", chatSessionID: c3, sourceSessionID: c3, turnID: c3Turn.id}
	svc.subagents[c1], svc.subagents[c2], svc.subagents[c3] = parent, parent, parent
	svc.subagents[g1], svc.subagents[other] = c1, "other-parent"
	svc.delegations["req-c1"] = &chatDelegationRecord{requestID: "req-c1", taskID: c1Turn.id, status: chatDelegationRunning}
	svc.delegations["req-c3"] = &chatDelegationRecord{requestID: "req-c3", taskID: c3Turn.id, status: chatDelegationRunning}
	svc.mu.Unlock()

	if !svc.CancelChatTask(parentTurn.id) {
		t.Fatal("父轮取消应成功")
	}

	svc.mu.Lock()
	c1Canceled, c2Canceled, c3Canceled := c1Turn.canceled, c2Turn.canceled, c3Turn.canceled
	g1Canceled, otherCanceled := g1Turn.canceled, otherTurn.canceled
	_, c1Remaining := svc.turns[c1Turn.id]
	_, g1Remaining := svc.turns[g1Turn.id]
	c1Status := svc.delegations["req-c1"].status
	c3Status := svc.delegations["req-c3"].status
	svc.mu.Unlock()

	if !c1Canceled || c1Remaining {
		t.Error("排队中的直接子应被取消并摘除")
	}
	if !c3Canceled {
		t.Error("requires_action 的直接子应被取消")
	}
	if c2Canceled {
		t.Error("执行中无审批的直接子不应被取消")
	}
	if g1Canceled || !g1Remaining {
		t.Error("孙辈（不等待的后代）应继续运行")
	}
	if otherCanceled {
		t.Error("他人子会话不应受牵连")
	}
	if c1Status != chatDelegationCancelled || c3Status != chatDelegationCancelled {
		t.Errorf("级联取消应回填幂等表: c1=%q c3=%q", c1Status, c3Status)
	}
	// 父轮与 requires_action 子走 interrupt（done 等 result 收尾），
	// 只有排队中的直接子立即发 done。
	if n := sink.countEvents("chat-task:done"); n != 1 {
		t.Errorf("应仅排队子立即发 done: got %d", n)
	}
	if done, ok := sink.last(t, "chat-task:done").(model.ChatTaskRunResult); !ok || done.TaskID != c1Turn.id {
		t.Errorf("done 应属于排队中的直接子: %+v", sink.last(t, "chat-task:done"))
	}
	// requires_action 直接子被级联时，未决审批须立即 deny 并发出取消事件，
	// 不等 CLI result 才撤前端弹窗（归档 PRD 9.3「审批取消」契约）。
	if n := sink.countEvents("chat-approval:cancelled"); n != 1 {
		t.Errorf("被级联的 requires_action 子会话应恰好发 1 条审批取消事件: got %d", n)
	}
	cancelled, ok := sink.last(t, "chat-approval:cancelled").(map[string]any)
	if !ok {
		t.Fatalf("cancelled 载荷应为 map，got %T", sink.last(t, "chat-approval:cancelled"))
	}
	if cancelled["requestId"] != "ap-c3" || cancelled["sourceSessionId"] != c3 || cancelled["chatSessionId"] != c3 {
		t.Errorf("级联取消的 cancelled 事件应带审批身份与来源子会话: %v", cancelled)
	}
}

// TestCancelWaitingDirectSubagents_CyclePollution 投影被污染成环时级联须在
// visited 处终止（复用防环思路），不持 s.mu 死循环，也不误取消无关轮次。
func TestCancelWaitingDirectSubagents_CyclePollution(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	svc.mu.Lock()
	svc.subagents["loop-a"] = "loop-b"
	svc.subagents["loop-b"] = "loop-a"
	unrelated := &chatTurnRuntime{id: "unrelated", chatSessionID: "unrelated-session"}
	svc.turns[unrelated.id] = unrelated
	svc.sessions["unrelated-session"] = &chatSessionRuntime{
		chatSessionID: "unrelated-session", queue: []*chatTurnRuntime{unrelated},
	}
	svc.mu.Unlock()

	done := make(chan struct{})
	go func() {
		svc.cancelWaitingDirectSubagents("loop-a")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("投影成环时级联未终止（持锁死循环）")
	}
	svc.mu.Lock()
	canceled := unrelated.canceled
	svc.mu.Unlock()
	if canceled {
		t.Error("投影成链环时不得误取消无关联通轮次")
	}
}

// TestTaskCancelDoesNotRecurse 工具面取消只中断目标子轮次，不递归后代，
// 也不向上触碰父轮（与父轮 CancelChatTask 的向下级联区分）。
func TestTaskCancelDoesNotRecurse(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	const child, grandchild = "child", "grandchild"
	cTurn := &chatTurnRuntime{id: "task-c", chatSessionID: child}
	gTurn := &chatTurnRuntime{id: "task-g", chatSessionID: grandchild}
	svc.mu.Lock()
	svc.turns[cTurn.id], svc.turns[gTurn.id] = cTurn, gTurn
	svc.sessions[child] = &chatSessionRuntime{
		chatSessionID: child, eventChatSessionID: "parent", executing: cTurn,
	}
	svc.sessions[grandchild] = &chatSessionRuntime{
		chatSessionID: grandchild, eventChatSessionID: child, queue: []*chatTurnRuntime{gTurn},
	}
	svc.subagents[child], svc.subagents[grandchild] = "parent", child
	svc.delegations["req-c"] = &chatDelegationRecord{
		requestID: "req-c", taskID: cTurn.id, status: chatDelegationRunning,
	}
	svc.delegations["req-g"] = &chatDelegationRecord{
		requestID: "req-g", taskID: gTurn.id, status: chatDelegationRunning,
	}
	svc.mu.Unlock()

	r := svc.taskCancel(ChatDelegateLookupParams{RequestID: "req-c"})
	if r.Status != chatDelegationCancelled {
		t.Fatalf("目标子任务取消失败: %+v", r)
	}
	svc.mu.Lock()
	childCanceled, grandchildCanceled := cTurn.canceled, gTurn.canceled
	grandchildStatus := svc.delegations["req-g"].status
	svc.mu.Unlock()
	if !childCanceled {
		t.Error("目标子轮次应被取消")
	}
	if grandchildCanceled || grandchildStatus != chatDelegationRunning {
		t.Errorf("孙辈不得被递归取消: canceled=%v status=%q", grandchildCanceled, grandchildStatus)
	}
}

// TestMcpIPCParentContextWins 端点 env 注入的父会话 id 优先于请求体携带的
// chatSessionId，防 bridge 与端点错配时把子会话投影到错误父会话。
func TestMcpIPCParentContextWins(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	ipc, err := svc.startChatMcpIPCForParent("parent-real")
	if err != nil {
		t.Fatalf("启动 IPC 失败: %v", err)
	}
	defer ipc.close()

	body := `{"tool":"delegate_task","chatSessionId":"parent-wrong","params":{"task":"T","requestId":"req-parent"}}`
	req := httptest.NewRequest(http.MethodPost, "/delegate", bytes.NewBufferString(body))
	req.Header.Set("X-Workbench-MCP-Token", ipc.token)
	rec := httptest.NewRecorder()
	ipc.handleDelegate(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("IPC 状态 %d: %s", rec.Code, rec.Body.String())
	}
	svc.mu.Lock()
	got := svc.delegations["req-parent"]
	parent := ""
	child := ""
	if got != nil {
		parent, child = got.chatSessionID, got.childSessionID
	}
	svc.mu.Unlock()
	if parent != "parent-real" {
		t.Fatalf("父会话投影错误: got %q want parent-real", parent)
	}
	if child == "" {
		t.Fatal("委派未创建子会话")
	}
}

// TestDelegationDisabledByDefault_AndIPCLifecycle 默认关闭委派（零 IPC 副作用、
// goleak 门禁），EnableDelegation 后首个 spawn 懒建端点，CloseAll 关闭监听。
func TestDelegationDisabledByDefault_AndIPCLifecycle(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	defer svc.CloseAll()
	if svc.delegationEnabled {
		t.Fatal("NewChatService 必须默认关闭委派，避免存量测试起 IPC 监听触发 goleak")
	}
	sess, err := svc.CreateChatSession("dir-1", "默认无委派", "C:/proj")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	if _, err := svc.RunChat(sess.ID, "普通对话", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	(*fakes)[0].mu.Lock()
	args := append([]string(nil), (*fakes)[0].gotArgs...)
	(*fakes)[0].mu.Unlock()
	if delegateArgsContain(args, "--mcp-config") {
		t.Fatalf("默认关闭时不得注入 --mcp-config: %v", args)
	}
	svc.mu.Lock()
	n := len(svc.mcpIPCs)
	svc.mu.Unlock()
	if n != 0 {
		t.Fatalf("默认关闭时不应有 IPC 端点: %d", n)
	}

	// 打开开关后新会话进程 spawn 懒建端点；CloseAll 关闭全部监听。
	svc.EnableDelegation()
	if !svc.delegationEnabled {
		t.Fatal("EnableDelegation 应打开委派开关")
	}
	sess2, err := svc.CreateChatSession("dir-1", "委派会话", "C:/proj")
	if err != nil {
		t.Fatalf("CreateChatSession 2: %v", err)
	}
	if _, err := svc.RunChat(sess2.ID, "带委派", "default", ""); err != nil {
		t.Fatalf("RunChat 2: %v", err)
	}
	svc.mu.Lock()
	ipcs := make([]*chatMcpIPCServer, 0, len(svc.mcpIPCs))
	for _, ipc := range svc.mcpIPCs {
		ipcs = append(ipcs, ipc)
	}
	svc.mu.Unlock()
	if len(ipcs) != 1 {
		t.Fatalf("懒启动应恰有 1 个端点: %d", len(ipcs))
	}
	addr := ipcs[0].addr
	svc.CloseAll()
	conn, dialErr := net.DialTimeout("tcp", addr, 300*time.Millisecond)
	if dialErr == nil {
		_ = conn.Close()
		t.Fatal("CloseAll 后 IPC 监听仍存活")
	}
}
