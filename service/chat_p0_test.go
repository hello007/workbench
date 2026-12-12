package service

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"workbench/model"
)

// ===== ACP 风格子会话投影与能力协商（P0）单测 =====

// TestChatCliCapabilitiesFor_KnownAndUnknown 已知 CLI 按名静态标注能力，
// 未知 CLI 与未知能力恒 false（前端按能力降级，不因字段缺失报错）。
// Subagents 表达「本仓已接入」而非 CLI 原生能力：P1 经 --mcp-config 本地
// MCP bridge 接入真实委派工具面，子会话公告与事件流已有生产来源，claude 置 true。
func TestChatCliCapabilitiesFor_KnownAndUnknown(t *testing.T) {
	caps := chatCliCapabilitiesFor("claude")
	if !caps.Subagents || !caps.Cancel || !caps.Resume {
		t.Errorf("claude 能力应为 subagents=true/cancel=true/resume=true，got %+v", caps)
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

// TestChatCliCapabilities_JSONContract 能力字段契约的可证伪校验：omitempty 对 struct
// 零值不生效，未知 CLI 发现项恒带三项 false 的 capabilities 对象；旧数据缺字段反序列化后
// 三项恒 false；已知 CLI 由静态单点显式标 true（无 ACP 握手结果覆盖静态值）。
func TestChatCliCapabilities_JSONContract(t *testing.T) {
	raw, err := json.Marshal(model.ChatCliInfo{Name: "unknown-cli", Path: "unknown-cli"})
	if err != nil {
		t.Fatalf("序列化未知 CLI 发现项失败: %v", err)
	}
	var unknown map[string]any
	if err := json.Unmarshal(raw, &unknown); err != nil {
		t.Fatalf("反序列化未知 CLI 发现项失败: %v", err)
	}
	unknownCaps, ok := unknown["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("发现项应带 capabilities 对象，got %s", raw)
	}
	for _, key := range []string{"subagents", "cancel", "resume"} {
		if unknownCaps[key] != false {
			t.Errorf("未知 CLI.%s 应为 false，got %v", key, unknownCaps[key])
		}
	}

	var legacy model.ChatCliInfo
	if err := json.Unmarshal([]byte(`{"name":"legacy-cli","path":"legacy"}`), &legacy); err != nil {
		t.Fatalf("旧形态发现项反序列化失败: %v", err)
	}
	if legacy.Capabilities.Subagents || legacy.Capabilities.Cancel || legacy.Capabilities.Resume {
		t.Errorf("字段缺省应等价全 false，got %+v", legacy.Capabilities)
	}

	raw, err = json.Marshal(model.ChatCliInfo{
		Name: "claude", Path: "claude", Capabilities: chatCliCapabilitiesFor("claude"),
	})
	if err != nil {
		t.Fatalf("序列化 claude 发现项失败: %v", err)
	}
	var claude map[string]any
	if err := json.Unmarshal(raw, &claude); err != nil {
		t.Fatalf("反序列化 claude 发现项失败: %v", err)
	}
	capsValue, ok := claude["capabilities"].(map[string]any)
	if !ok {
		t.Fatalf("claude 发现项应带 capabilities 对象，got %s", raw)
	}
	for _, key := range []string{"subagents", "cancel", "resume"} {
		if capsValue[key] != true {
			t.Errorf("claude.%s 应由静态单点显式标 true，got %v", key, capsValue[key])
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

	svc.announceSubagent("parent-1", "child-1", "")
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
	svc.announceSubagent("parent-1", "child-1", "")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("重公告不应重复发事件: got %d", n)
	}
	// 一子一父：换父拒绝
	svc.announceSubagent("other-parent", "child-1", "")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("改父不应发公告: got %d", n)
	}
	// 自环拒绝
	svc.announceSubagent("self", "self", "")
	if n := sink.countEvents("chat-task:subagent"); n != 1 {
		t.Errorf("自环不应发公告: got %d", n)
	}
	// 成环：A→B→C 后再加 C→A 会闭合环，拒绝
	svc.announceSubagent("A", "B", "")
	svc.announceSubagent("B", "C", "")
	before := sink.countEvents("chat-task:subagent")
	svc.announceSubagent("C", "A", "")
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

// TestChatService_RunChat_RequestIDEmpty 普通父会话轮次不带委派 requestId，
// 事件载荷 requestId 恒空串（旧形态兼容），不因 P1 字段注入破坏存量断言。
func TestChatService_RunChat_RequestIDEmpty(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "普通会话", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	lines := []string{
		assistantLine("claude-normal", "普通回复"),
		resultLine("claude-normal"),
	}
	wireFakeFactory(svc, func() *fakeChatProcess { return newFakeLines(lines) })
	if _, err := svc.RunChat(sess.ID, "你好", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	if done := sink.waitDone(t); done.RequestID != "" {
		t.Errorf("普通轮次 done requestId 应为空: %q", done.RequestID)
	}
	if st := svc.GetChatTaskState("no-such-task"); st != nil {
		t.Errorf("查无轮次应返回 nil: %+v", st)
	}

	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	for _, e := range events {
		m, ok := e.data[0].(map[string]any)
		if !ok {
			continue
		}
		switch e.name {
		case "chat-task:queued", "chat-task:started", "chat-task:output":
			if v, exists := m["requestId"]; !exists || v != "" {
				t.Errorf("%s requestId 应为空串: %v (存在=%t)", e.name, v, exists)
			}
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

	// Q4 gate 语义：requires_action 是审批型关卡的唯一等待态，非终态不得带 stopReason。
	if st := svc.GetChatTaskState("task-1"); st == nil || st.WorkState != model.ChatWorkStateRequiresAction {
		t.Errorf("待审批 workState: got %+v", st)
	} else if st.StopReason != "" {
		t.Errorf("requires_action 不得携带 stopReason，got %q", st.StopReason)
	}
	svc.mu.Lock()
	delete(svc.approvals, "req-1")
	rt.queue = nil
	rt.executing = turn
	svc.mu.Unlock()
	if st := svc.GetChatTaskState("task-1"); st == nil || st.WorkState != model.ChatWorkStateRunning {
		t.Errorf("执行中 workState: got %+v", st)
	} else if st.StopReason != "" {
		t.Errorf("running 不得携带 stopReason，got %q", st.StopReason)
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
	svc.announceSubagent(sess.ID, "child-1", "")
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

// resultLineWithCost 构造带可识别 total_cost_usd 与 usage 的 result 行。
// 成本不变量测试先断言该行确实携带成本，避免「输入无成本 → 输出无成本」的空跑假绿。
func resultLineWithCost(sessionID string, costUSD float64, inputTokens, cacheReadTokens int) string {
	return fmt.Sprintf(`{"type":"result","subtype":"success","is_error":false,"duration_ms":120,"num_turns":1,"total_cost_usd":%g,"session_id":%q,"usage":{"input_tokens":%d,"output_tokens":5,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d}}`, costUSD, sessionID, inputTokens, cacheReadTokens)
}

// TestChatService_SubagentCostInvariant 成本不重复计数不变量（可证伪版）：
// 注入父 result（明确带 total_cost_usd=0.75）与一条带高额 usage 的子会话样例事件，
// 断言 done 载荷不新增成本字段/数值、父轮 ContextTokens 不被子会话 usage 累加。
// 若未来新增成本累加入口或把子 usage 并入父上下文，本测试必失败。
func TestChatService_SubagentCostInvariant(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "成本口径", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	const parentCost = 0.75
	const parentInputTokens = 300
	const parentCacheReadTokens = 40
	const childUsageTokens = 777777
	resultJSON := resultLineWithCost("claude-s-1", parentCost, parentInputTokens, parentCacheReadTokens)
	// 前提自证：样例 result 行确实含成本，否则下方「载荷无成本」断言是空跑。
	var injected map[string]any
	if err := json.Unmarshal([]byte(resultJSON), &injected); err != nil {
		t.Fatalf("解析样例 result 行: %v", err)
	}
	if got, ok := injected["total_cost_usd"].(float64); !ok || got != parentCost {
		t.Fatalf("样例 result 行应携带 total_cost_usd=%v，got %v", parentCost, injected["total_cost_usd"])
	}

	fake, sender := newFakeBlocking("")
	defer fake.Kill()
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })
	taskID, err := svc.RunChat(sess.ID, "你好", "default", "")
	if err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool {
		st := svc.GetChatTaskState(taskID)
		return st != nil && st.WorkState == model.ChatWorkStateRunning
	})

	// 注入子会话样例事件（P0 无真实委派来源，测试注入合法）：usage 远高于父，
	// 若实现把子成本/上下文并入父会话，下面的断言会捕获。
	svc.emitChatTaskEvent("chat-task:output", map[string]any{
		"taskId":        "child-sample-task",
		"chatSessionId": sess.ID,
		"sessionId":     "child-cost-1",
		"workState":     model.ChatWorkStateRunning,
		"text":          "子会话样例增量",
		"usage": map[string]any{
			"input_tokens":                childUsageTokens,
			"cache_creation_input_tokens": 0,
			"cache_read_input_tokens":     0,
		},
	}, sess.ID, "child-cost-1")
	sender <- assistantLine("claude-s-1", "父会话回复")
	sender <- resultJSON

	result := sink.waitDone(t)
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("marshal done: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal done: %v", err)
	}
	// (a) done 载荷无成本字段，且无任何字段携带注入的成本数值（防换字段名绕过）。
	for _, key := range []string{"costUsd", "cost", "totalCostUsd"} {
		if _, exists := payload[key]; exists {
			t.Errorf("done 载荷不应携带成本字段 %q（子会话成本禁止累加到父会话）: %v", key, payload)
		}
	}
	for key, value := range payload {
		if num, ok := value.(float64); ok && num == parentCost {
			t.Errorf("done 载荷字段 %s 泄漏成本数值 %v: %v", key, num, payload)
		}
	}
	// (b) 公告载荷同样不打开成本通道：父子投影只表达归属，不聚合成本/用量。
	announce, ok := sink.last(t, "chat-task:subagent").(map[string]any)
	if !ok {
		t.Fatalf("公告载荷应为 map，got %T", sink.last(t, "chat-task:subagent"))
	}
	for _, key := range []string{"costUsd", "cost", "totalCostUsd", "usage", "contextTokens"} {
		if _, exists := announce[key]; exists {
			t.Errorf("公告载荷不应携带成本/用量字段 %q: %v", key, announce)
		}
	}
	// (c) 父轮 ContextTokens 不因子会话 usage 膨胀（父 transcript 口径不含子会话）。
	if result.ContextTokens >= childUsageTokens {
		t.Errorf("父轮 ContextTokens 被子会话 usage 累加: got %d, child usage %d", result.ContextTokens, childUsageTokens)
	}
	parentOnly := usageContextTokens(&streamUsage{
		InputTokens: parentInputTokens, CacheReadInputTokens: parentCacheReadTokens,
	})
	if result.ContextTokens == parentOnly+childUsageTokens {
		t.Errorf("父轮 ContextTokens 恰为父+子 usage 之和，成本/上下文累加未被禁止: %d", result.ContextTokens)
	}
}

// TestChatService_SubagentAnnounce_CyclePollutionRejected 映射被污染成环时，
// 公告须在 visited 集处终止并 Warn 拒绝，不得持 s.mu 无限遍历死锁。
func TestChatService_SubagentAnnounce_CyclePollutionRejected(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	svc.mu.Lock()
	svc.subagents["loop-a"] = "loop-b"
	svc.subagents["loop-b"] = "loop-a"
	svc.mu.Unlock()

	done := make(chan struct{})
	go func() {
		svc.announceSubagent("loop-a", "new-child", "")
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("父链成环时公告未终止（持锁死循环）")
	}
	if n := sink.countEvents("chat-task:subagent"); n != 0 {
		t.Errorf("成环不应发公告，got %d", n)
	}
	svc.mu.Lock()
	_, exists := svc.subagents["new-child"]
	svc.mu.Unlock()
	if exists {
		t.Error("成环不应写映射")
	}
}

// TestChatService_ClearSubagentProjection_Transitive 删除会话时传递清理父子投影：
// P→C1→C2→C3 链删除 P 后不得残留指向已删节点的幽灵关系。
func TestChatService_ClearSubagentProjection_Transitive(t *testing.T) {
	svc, _ := newChatSvcForTest(t)
	svc.announceSubagent("P", "C1", "")
	svc.announceSubagent("C1", "C2", "")
	svc.announceSubagent("C2", "C3", "")
	svc.mu.Lock()
	svc.clearSubagentProjectionLocked("P")
	remaining := len(svc.subagents)
	svc.mu.Unlock()
	if remaining != 0 {
		t.Errorf("传递清理后仍残留 %d 条投影", remaining)
	}
}

// TestChatService_EmitChatTaskEvent_ConcurrentAnnounceBeforeChildEvent
// 并发子会话事件下，公告必须严格先于该子 ID 的原事件（发射批次不插队）。
// 关键是同一 child 并发多轮：若「登记」在 s.mu 段而「投递」另取 eventEmitMu，
// 幂等分支（登记已完成、公告尚未投递）会抢先投递原事件，本用例即可捕获。
func TestChatService_EmitChatTaskEvent_ConcurrentAnnounceBeforeChildEvent(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	const rounds = 8
	const perRound = 16
	for round := 0; round < rounds; round++ {
		child := fmt.Sprintf("child-%d", round)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < perRound; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				svc.emitChatTaskEvent("chat-task:output", map[string]any{
					"taskId": child, "chatSessionId": "parent-1", "sessionId": child,
					"workState": model.ChatWorkStateRunning, "text": "子会话增量",
				}, "parent-1", child)
			}()
		}
		close(start)
		wg.Wait()

		sink.mu.Lock()
		events := append([]capturedEvent(nil), sink.events...)
		sink.mu.Unlock()
		announced, seenOutput := false, false
		for _, e := range events {
			m, _ := e.data[0].(map[string]any)
			switch e.name {
			case "chat-task:subagent":
				if m["childSessionId"] == child {
					announced = true
				}
			case "chat-task:output":
				if m["sessionId"] == child {
					seenOutput = true
					if !announced {
						t.Fatalf("第 %d 轮：子会话 %s 的原事件先于公告送达", round, child)
					}
				}
			}
		}
		if !announced || !seenOutput {
			t.Fatalf("第 %d 轮：公告/原事件缺失 announced=%v output=%v", round, announced, seenOutput)
		}
	}
}

// TestChatService_ChatTaskEventSeq_DeliveryOrderMatchesAllocation
// 业务序号分配与投递须同序：并发 emit 同一 taskId 时捕获到的 eventSeq 恰为 1..N。
// 防止「s.mu 内分配、eventEmitMu 内投递」两段式造成序号乱序，被前端误判为新纪元。
func TestChatService_ChatTaskEventSeq_DeliveryOrderMatchesAllocation(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	const n = 24
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			svc.emitChatTaskEvent("chat-task:output", map[string]any{
				"taskId": "seq-task", "chatSessionId": "parent", "sessionId": "parent",
				"workState": model.ChatWorkStateRunning, "text": "增量",
			}, "parent", "parent")
		}()
	}
	close(start)
	wg.Wait()

	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	seen := make([]int, 0, n)
	for _, e := range events {
		if e.name != "chat-task:output" {
			continue
		}
		m, ok := e.data[0].(map[string]any)
		if !ok {
			t.Fatalf("载荷非 map: %T", e.data[0])
		}
		seq, ok := m["eventSeq"].(int)
		if !ok {
			t.Fatalf("载荷缺 eventSeq: %v", m)
		}
		seen = append(seen, seq)
	}
	if len(seen) != n {
		t.Fatalf("捕获序号数: got %d want %d", len(seen), n)
	}
	for i, seq := range seen {
		if seq != i+1 {
			t.Fatalf("投递序号须严格递增 1..%d，第 %d 个为 %d（序列 %v）", n, i, seq, seen)
		}
	}
}

// TestChatService_ChatTaskEventSeq_MonotonicAndStateBaseline 事件出口分配的
// per-task 业务序号单调：queued=1/started=2/output=3/done=4；GetChatTaskState
// 回传当前基准与真实 sessionId，done 后回收（后续同 taskId 从 1 重新计数）。
func TestChatService_ChatTaskEventSeq_MonotonicAndStateBaseline(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-1", "业务序号", "C:/proj/a")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	fake, sender := newFakeBlocking("")
	defer fake.Kill()
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })
	taskID, err := svc.RunChat(sess.ID, "你好", "default", "")
	if err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	waitFor(t, 2*time.Second, func() bool {
		st := svc.GetChatTaskState(taskID)
		return st != nil && st.WorkState == model.ChatWorkStateRunning
	})
	st := svc.GetChatTaskState(taskID)
	if st.SessionID != sess.ID || st.EventSeq != 2 {
		t.Fatalf("状态查询基准: sessionId=%q eventSeq=%d want %q/2", st.SessionID, st.EventSeq, sess.ID)
	}

	sender <- assistantLine("claude-s-1", "增量")
	waitFor(t, 2*time.Second, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		for _, e := range sink.events {
			if e.name != "chat-task:output" {
				continue
			}
			m, ok := e.data[0].(map[string]any)
			if ok && m["taskId"] == taskID {
				if seq, ok := m["eventSeq"].(int); ok && seq == 3 {
					return true
				}
			}
		}
		return false
	})
	if st := svc.GetChatTaskState(taskID); st.EventSeq != 3 {
		t.Errorf("output 后状态基准: got %d want 3", st.EventSeq)
	}

	sender <- resultLine("claude-s-1")
	done := sink.waitDone(t)
	if done.EventSeq != 4 {
		t.Errorf("done 业务序号: got %d want 4", done.EventSeq)
	}
	svc.emitChatTaskEvent("chat-task:output", map[string]any{
		"taskId": "fresh-task", "chatSessionId": sess.ID, "sessionId": sess.ID,
		"workState": model.ChatWorkStateRunning, "text": "新轮增量",
	}, sess.ID, sess.ID)
	fresh, ok := sink.last(t, "chat-task:output").(map[string]any)
	if !ok {
		t.Fatalf("新轮载荷应为 map，got %T", sink.last(t, "chat-task:output"))
	}
	if seq, ok := fresh["eventSeq"].(int); !ok || seq != 1 {
		t.Errorf("新 taskId 序号应从 1 重新开始，got %v", fresh["eventSeq"])
	}
}
