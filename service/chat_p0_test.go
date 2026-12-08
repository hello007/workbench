package service

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"workbench/model"
)

// ===== ACP 风格子会话投影与能力协商（P0）单测 =====

// TestChatCliCapabilitiesFor_KnownAndUnknown 已知 CLI 按名静态标注能力，
// 未知 CLI 与未知能力恒 false（前端按能力降级，不因字段缺失报错）。
func TestChatCliCapabilitiesFor_KnownAndUnknown(t *testing.T) {
	caps := chatCliCapabilitiesFor("claude")
	if !caps.Subagents || !caps.Cancel || !caps.Resume {
		t.Errorf("claude 能力应全 true，got %+v", caps)
	}
	// 代理与其他 CLI 虽在已知白名单，但本仓未验证子会话公告/interrupt 回执，
	// 保守标 false 防止前端启用无来源的能力入口。
	for _, name := range []string{"claude-code-router", "ccr", "qwen", "iflow", "crush", "opencode", "", "unknown-cli"} {
		c := chatCliCapabilitiesFor(name)
		if c.Subagents || c.Cancel || c.Resume {
			t.Errorf("%q 能力应全 false，got %+v", name, c)
		}
	}
}

// TestChatWorkStateForTurn_Mapping 五态映射：查无 unknown、排队 waiting、
// 执行 running、有未决审批 requires_action（优先级最高）。
func TestChatWorkStateForTurn_Mapping(t *testing.T) {
	turn := &chatTurnRuntime{id: "task-1", chatSessionID: "sess-1"}
	rt := &chatSessionRuntime{chatSessionID: "sess-1", queue: []*chatTurnRuntime{turn}}

	if got := chatWorkStateForTurn(rt, turn, nil); got != model.ChatWorkStateWaiting {
		t.Errorf("排队轮 workState: got %q want %q", got, model.ChatWorkStateWaiting)
	}
	approvals := map[string]*chatApproval{
		"req-1": {requestID: "req-1", chatSessionID: "sess-1", turnID: turn.id},
	}
	if got := chatWorkStateForTurn(rt, turn, approvals); got != model.ChatWorkStateRequiresAction {
		t.Errorf("待审批轮 workState: got %q want %q", got, model.ChatWorkStateRequiresAction)
	}
	rt.queue = nil
	rt.executing = turn
	if got := chatWorkStateForTurn(rt, turn, nil); got != model.ChatWorkStateRunning {
		t.Errorf("执行轮 workState: got %q want %q", got, model.ChatWorkStateRunning)
	}
	if got := chatWorkStateForTurn(rt, nil, nil); got != model.ChatWorkStateUnknown {
		t.Errorf("查无轮 workState: got %q want %q", got, model.ChatWorkStateUnknown)
	}
}

// TestChatStopReasonForWorkState_OnlyIdle stopReason 仅 idle 有效，其余工作态恒空串。
func TestChatStopReasonForWorkState_OnlyIdle(t *testing.T) {
	for _, reason := range []string{model.ChatStopReasonCancelled, model.ChatStopReasonError, model.ChatStopReasonEndTurn} {
		if got := chatStopReasonForWorkState(model.ChatWorkStateIdle, reason); got != reason {
			t.Errorf("idle stopReason: got %q want %q", got, reason)
		}
		for _, state := range []string{
			model.ChatWorkStateRunning, model.ChatWorkStateWaiting,
			model.ChatWorkStateRequiresAction, model.ChatWorkStateUnknown,
		} {
			if got := chatStopReasonForWorkState(state, reason); got != "" {
				t.Errorf("%s 不应携带 stopReason，got %q", state, got)
			}
		}
	}
}

// TestChatService_SubagentAnnounce_OrderAndCycle 公告幂等、一子一父、禁成环与自环。
func TestChatService_SubagentAnnounce_OrderAndCycle(t *testing.T) {
	svc, sink := newChatSvcForTest(t)

	svc.announceSubagent("parent-1", "child-1")
	ev, ok := sink.last(t, "chat-task:subagent").(map[string]any)
	if !ok {
		t.Fatalf("公告载荷应为 map，got %T", sink.last(t, "chat-task:subagent"))
	}
	for key, want := range map[string]any{
		"childSessionId": "child-1", "parentSessionId": "parent-1",
		"sessionId": "child-1", "chatSessionId": "parent-1",
		"workState": model.ChatWorkStateRunning,
	} {
		if ev[key] != want {
			t.Errorf("公告载荷 %s: got %v want %v", key, ev[key], want)
		}
	}
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Fatalf("首次公告次数: got %d want 1", n)
	}
	// 同父重公告幂等
	svc.announceSubagent("parent-1", "child-1")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("重公告不应重复发事件: got %d", n)
	}
	// 一子一父：换父拒绝
	svc.announceSubagent("other-parent", "child-1")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("改父不应发公告: got %d", n)
	}
	// 自环拒绝
	svc.announceSubagent("self", "self")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("自环不应发公告: got %d", n)
	}
	// 成环：A→B→C 后再加 C→A 会闭合环，拒绝
	svc.announceSubagent("A", "B")
	svc.announceSubagent("B", "C")
	before := sink.countEvents("chat-task:subagent")
	svc.announceSubagent("C", "A")
	if after := sink.countEvents("chat-task:subagent"); after != before {
		t.Errorf("成环不应发公告: before %d after %d", before, after)
	}
}

// TestChatService_EmitChatTaskEvent_AnnounceBeforeChildEvent 子会话事件首次出现
// 前必先公告；后续同子事件不重复公告（ACP 首个公告先行契约）。
func TestChatService_EmitChatTaskEvent_AnnounceBeforeChildEvent(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	svc.emitChatTaskEvent("chat-task:queued", map[string]any{"taskId": "t1"},
		"parent-1", "child-1")

	names := sink.names()
	if len(names) != 2 || names[0] != "chat-task:subagent" || names[1] != "chat-task:queued" {
		t.Fatalf("事件序列应先公告后子事件: %v", names)
	}
	svc.emitChatTaskEvent("chat-task:output", map[string]any{"taskId": "t1"},
		"parent-1", "child-1")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("后续子事件不应重复公告，got %d", n)
	}
}

// TestChatService_RunChat_EventPayloadSessionIdAndWorkState 真实 RunChat 的
// queued/started/output/done 四类载荷均带 sessionId 与 workState（done 为 struct）。
func TestChatService_RunChat_EventPayloadSessionIdAndWorkState(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "事件维度", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	lines := []string{
		fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, "claude-s-1"),
		assistantLine("claude-s-1", "你好"),
		resultLine("claude-s-1"),
	}
	wireFakeFactory(svc, func() *fakeChatProcess { return newFakeLines(lines) })
	if _, err := svc.RunChat(sess.ID, "你好", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	result := sink.waitDone(t)
	if result.SessionID != sess.ID || result.WorkState != model.ChatWorkStateIdle {
		t.Errorf("done 载荷维度: got sessionId=%q workState=%q", result.SessionID, result.WorkState)
	}

	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	seen := map[string]bool{}
	for _, e := range events {
		switch e.name {
		case "chat-task:queued", "chat-task:started", "chat-task:output":
			m, ok := e.data[0].(map[string]any)
			if !ok {
				t.Fatalf("%s 载荷应为 map，got %T", e.name, e.data[0])
			}
			if m["sessionId"] != sess.ID {
				t.Errorf("%s sessionId: got %v want %q", e.name, m["sessionId"], sess.ID)
			}
			if m["workState"] == "" {
				t.Errorf("%s 缺 workState: %v", e.name, m)
			}
			seen[e.name] = true
		}
	}
	for _, name := range []string{"chat-task:queued", "chat-task:started", "chat-task:output"} {
		if !seen[name] {
			t.Errorf("未捕获 %s 事件", name)
		}
	}
}

// TestChatService_GetChatTaskState_WorkStateRequiresAction 在途查状态返回
// workState（有未决审批 → requires_action，执行中 → running），查无仍返回 nil
// （兼容旧调用方，unknown 在前端按查无分支表达）。
func TestChatService_GetChatTaskState_WorkStateRequiresAction(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	turn := &chatTurnRuntime{id: "task-1", chatSessionID: "sess-1"}
	rt := &chatSessionRuntime{chatSessionID: "sess-1", queue: []*chatTurnRuntime{turn}}
	svc.mu.Lock()
	svc.turns[turn.id] = turn
	svc.sessions[rt.chatSessionID] = rt
	svc.approvals["req-1"] = &chatApproval{requestID: "req-1", chatSessionID: "sess-1", turnID: turn.id}
	svc.mu.Unlock()

	if st := svc.GetChatTaskState("task-1"); st == nil || st.WorkState != model.ChatWorkStateRequiresAction {
		t.Errorf("待审批 workState: got %+v", st)
	}
	svc.mu.Lock()
	delete(svc.approvals, "req-1")
	rt.queue = nil
	rt.executing = turn
	svc.mu.Unlock()
	if st := svc.GetChatTaskState("task-1"); st == nil || st.WorkState != model.ChatWorkStateRunning {
		t.Errorf("执行中 workState: got %+v", st)
	}
	if st := svc.GetChatTaskState("missing"); st != nil {
		t.Errorf("查无轮次应返回 nil 兼容旧调用方，got %+v", st)
	}
}

// TestChatService_DeleteSessionClearsSubagentProjection 删除会话时清理其父子投影，
// 防已删会话残留幽灵父子关系（投影纯内存，不落盘）。
func TestChatService_DeleteSessionClearsSubagentProjection(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "投影", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	svc.announceSubagent(sess.ID, "child-1")
	if err := svc.DeleteChatSession(sess.ID); err != nil {
		t.Fatalf("DeleteChatSession: %v", err)
	}
	svc.mu.Lock()
	_, exists := svc.subagents["child-1"]
	svc.mu.Unlock()
	if exists {
		t.Error("会话删除后子会话投影未清理")
	}
}

// TestChatService_DoneStopReason_EndTurnAndCanceled done 事件终态携带 stopReason：
// 正常 result 收尾为 end_turn，排队取消为 cancelled（两者 workState 恒 idle）。
// 该断言把「idle + stopReason」从纯函数约束落到真实事件载荷，避免契约字段空跑。
func TestChatService_DoneStopReason_EndTurnAndCanceled(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "停止原因", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	lines := []string{
		fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, "claude-s-1"),
		assistantLine("claude-s-1", "正常回复"),
		resultLine("claude-s-1"),
	}
	wireFakeFactory(svc, func() *fakeChatProcess { return newFakeLines(lines) })
	if _, err := svc.RunChat(sess.ID, "你好", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	done := sink.waitDone(t)
	if done.WorkState != model.ChatWorkStateIdle || done.StopReason != model.ChatStopReasonEndTurn {
		t.Errorf("正常终态: got workState=%q stopReason=%q want idle/end_turn", done.WorkState, done.StopReason)
	}
	waitFor(t, 2*time.Second, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return len(svc.turns) == 0
	})

	// 排队取消：直接注册在途轮次（不启子进程），CancelChatTask 排队分支发 done。
	queued := &chatTurnRuntime{id: "queued-task", chatSessionID: "sess-1"}
	rt := &chatSessionRuntime{chatSessionID: "sess-1", queue: []*chatTurnRuntime{queued}}
	svc.mu.Lock()
	svc.turns[queued.id] = queued
	svc.sessions[rt.chatSessionID] = rt
	svc.mu.Unlock()
	if !svc.CancelChatTask(queued.id) {
		t.Fatal("排队轮取消应成功")
	}
	cancelDone := sink.waitDone(t)
	if cancelDone.TaskID != queued.id || cancelDone.StopReason != model.ChatStopReasonCancelled {
		t.Errorf("取消终态: got taskId=%q stopReason=%q want %q/cancelled",
			cancelDone.TaskID, cancelDone.StopReason, queued.id)
	}
}

// TestChatService_SubagentCostInvariant 成本不重复计数不变量：注入父子样例事件
// （子 result 声称 0.5 USD、父 result 声称 0.01 USD），断言父事件载荷不含成本
// 字段——祖先成本已含后代，禁止累加；P0 无真实成本可重复计，本测试锁定
// 「子会话投影不引入成本字段」这一接口不变量，避免空跑假绿。
func TestChatService_SubagentCostInvariant(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "成本口径", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	lines := []string{
		assistantLine("claude-s-1", "父会话回复"),
		resultLine("claude-s-1"), // total_cost_usd=0.01；样例子会话成本 0.5 不参与聚合
	}
	wireFakeFactory(svc, func() *fakeChatProcess { return newFakeLines(lines) })
	if _, err := svc.RunChat(sess.ID, "你好", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	result := sink.waitDone(t)
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal done: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal done: %v", err)
	}
	for _, key := range []string{"costUsd", "cost", "totalCostUsd"} {
		if _, exists := payload[key]; exists {
			t.Errorf("done 载荷不应携带成本字段 %q（子会话成本禁止累加到父会话）: %v", key, payload)
		}
	}
	// 公告载荷同样不引入成本通道：子会话投影只表达归属，不打开成本累加入口。
	svc.announceSubagent(sess.ID, "child-cost-1")
	announce, ok := sink.last(t, "chat-task:subagent").(map[string]any)
	if !ok {
		t.Fatalf("公告载荷应为 map，got %T", sink.last(t, "chat-task:subagent"))
	}
	for _, key := range []string{"costUsd", "cost", "totalCostUsd"} {
		if _, exists := announce[key]; exists {
			t.Errorf("公告载荷不应携带成本字段 %q: %v", key, announce)
		}
	}
	// 等待在途收尾完成，避免 -race 下 pump 仍在写 reply 与测试退出竞态
	waitFor(t, 2*time.Second, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return len(svc.turns) == 0
	})
}
