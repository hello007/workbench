package service

// ACP P1 阶段 5「成本」可证伪单测：
//   - 子 result 行的 total_cost_usd=0.75 只进子会话 done 载荷与委派结果；
//   - 父轮 done 无成本、父会话 ContextTokens 不因子 transcript usage 变化；
//   - M4 经 ChatService 可观测的同一历史服务实例核对（与生产 aiFuncSvc.historySvc
//     指向同一 data 根），子成本不得写入该实例或其元数据文件；公告不携带成本/用量；
//   - 真实 pump 路径上成本与捕获轮次绑定，上一轮重复 result 不得错挂下一轮。
//
// 断言建立在注入的真实 result 行与真实 transcript usage 之上：若未来把子成本
// 或子 usage 累加到父会话/M4，或让成本脱离捕获轮次，本测试必失败。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"workbench/model"
)

// writeTranscriptUsage 在隔离 HOME 下写一份 claude transcript JSONL，末条带 usage。
func writeTranscriptUsage(t *testing.T, home, sessionID string, inputTokens, cacheReadTokens int) {
	t.Helper()
	projDir := filepath.Join(home, ".claude", "projects", "D--proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir projects: %v", err)
	}
	line := fmt.Sprintf(
		`{"type":"assistant","message":{"role":"assistant","usage":{"input_tokens":%d,"output_tokens":5,"cache_read_input_tokens":%d,"cache_creation_input_tokens":0}}}`+"\n",
		inputTokens, cacheReadTokens,
	)
	if err := os.WriteFile(filepath.Join(projDir, sessionID+".jsonl"), []byte(line), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}
}

// TestDelegateTask_CostDisplayOnlyAndContextIsolation 子成本只展示不汇总、token 按会话隔离。
func TestDelegateTask_CostDisplayOnlyAndContextIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home) // Windows os.UserHomeDir()
	t.Setenv("HOME", home)        // Linux/Mac（CI）

	const parentClaudeID = "parent-claude-cost"
	const childClaudeID = "child-claude-cost"
	const parentInput, parentCacheRead = 120, 30
	const childInput, childCacheRead = 900, 600
	const childUsageTokens = childInput + childCacheRead
	writeTranscriptUsage(t, home, parentClaudeID, parentInput, parentCacheRead)
	writeTranscriptUsage(t, home, childClaudeID, childInput, childCacheRead)

	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "成本父会话", "C:/proj/cost")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}

	// M4 基线：svc.historySvc 与生产装配的 aiFuncSvc.historySvc 指向同一 data 根
	// （NewChatService 的 dataDir 为 <data>/ai_chat，父目录即 <data>），是委派路径
	// 唯一可观测的 M4 写入口。经真实 Archive 归档一条成本 1.00 的任务；若委派路径
	// 把子成本写进 M4（内存或落盘），下方 Stats 与元数据文件双重断言必然变红。
	if _, err := svc.historySvc.Archive(&model.AiTaskHistory{
		ID: "history-existing", FunctionID: "fn-existing", Name: "已有 AI 功能任务",
		StartedAt: time.Now().UnixMilli() - 1000, FinishedAt: time.Now().UnixMilli(), Status: "success",
		Metrics: &model.AiTaskMetrics{CostUSD: 1.00},
	}, ""); err != nil {
		t.Fatalf("seed history via Archive: %v", err)
	}
	statsBefore, err := svc.historySvc.Stats(&model.AiTaskHistoryFilter{})
	if err != nil || statsBefore.TotalCostUSD != 1.00 || statsBefore.TotalCount != 1 {
		t.Fatalf("M4 基线: stats=%+v err=%v", statsBefore, err)
	}

	// 先跑一轮父会话（自己的 transcript）：父轮禁用展示成本，父 token 来自父 transcript。
	parentFake := newFakeLinesThenIdle(
		fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, parentClaudeID),
		assistantLine(parentClaudeID, "父回复"),
		resultLineWithCost(parentClaudeID, 0.10, parentInput, parentCacheRead),
	)
	childFake, childSender := newFakeBlocking("")
	spawnCalls := 0
	wireFakeFactory(svc, func() *fakeChatProcess {
		spawnCalls++
		if spawnCalls == 1 {
			return parentFake
		}
		return childFake
	})
	if _, err := svc.RunChat(sess.ID, "父问题", "default", ""); err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	parentDone := sink.waitDone(t)
	if parentDone.CostUSD != 0 {
		t.Errorf("父轮 done 不应携带展示成本: %+v", parentDone)
	}
	parentSession, err := svc.GetChatSession(sess.ID)
	if err != nil {
		t.Fatalf("GetChatSession: %v", err)
	}
	parentTokens := parentSession.ContextTokens
	if parentTokens != parentInput+parentCacheRead {
		t.Fatalf("父 transcript token: got %d want %d", parentTokens, parentInput+parentCacheRead)
	}

	// 委派子任务：注入带 total_cost_usd=0.75 的子 result 行 + 带高额 usage 的子 transcript。
	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "成本子任务", RequestID: "req-cost",
	})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	childSender <- fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, childClaudeID)
	childSender <- assistantLine(childClaudeID, "子回复")
	childSender <- resultLineWithCost(childClaudeID, 0.75, childInput, childCacheRead)

	childDone := sink.waitDone(t)
	if childDone.TaskID != r.TaskID || childDone.ChatSessionID != sess.ID || childDone.SessionID != r.ChildSessionID {
		t.Fatalf("子轮次事件父子维度不对: %+v（委派结果 %+v）", childDone, r)
	}
	if childDone.CostUSD != 0.75 {
		t.Errorf("子 done 展示成本: got %v want 0.75", childDone.CostUSD)
	}
	if childDone.ContextTokens != childUsageTokens {
		t.Errorf("子 token 应取子 transcript: got %d want %d", childDone.ContextTokens, childUsageTokens)
	}

	// 公告只表达父子关系，不得携带成本/用量。
	announce, ok := sink.last(t, "chat-task:subagent").(map[string]any)
	if !ok {
		t.Fatalf("公告载荷应为 map，got %T", sink.last(t, "chat-task:subagent"))
	}
	for _, key := range []string{"costUsd", "cost", "totalCostUsd", "usage", "contextTokens"} {
		if _, exists := announce[key]; exists {
			t.Errorf("公告不应携带成本/用量字段 %q: %v", key, announce)
		}
	}
	for key, value := range announce {
		if num, ok := value.(float64); ok && num == 0.75 {
			t.Errorf("公告字段 %s 泄漏子成本 0.75: %v", key, announce)
		}
	}

	// 委派结果（task_status / 同 requestId 幂等重试）带展示成本。
	status := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-cost"})
	if status.CostUSD != 0.75 {
		t.Errorf("task_status 展示成本: got %v want 0.75", status.CostUSD)
	}
	retry := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{
		Task: "成本子任务", RequestID: "req-cost",
	})
	if retry.CostUSD != 0.75 || retry.TaskID != r.TaskID {
		t.Errorf("幂等重试应返回同一工作与成本: first=%+v retry=%+v", r, retry)
	}

	// 父会话元数据（含 ContextTokens）不因子轮结束而变化。
	parentAfter, err := svc.GetChatSession(sess.ID)
	if err != nil {
		t.Fatalf("GetChatSession after child: %v", err)
	}
	if parentAfter.ContextTokens != parentTokens {
		t.Errorf("父 ContextTokens 被累加子 usage: got %d want %d", parentAfter.ContextTokens, parentTokens)
	}
	// M4 经 svc 可观测的同一历史服务实例与历史元数据文件双重核对：若委派路径
	// 把子成本写入历史服务（无论经由内存还是落盘），此处必然变红。
	statsAfter, err := svc.historySvc.Stats(&model.AiTaskHistoryFilter{})
	if err != nil {
		t.Fatalf("Stats after child: %v", err)
	}
	if statsAfter.TotalCostUSD != statsBefore.TotalCostUSD || statsAfter.TotalCostUSD != 1.00 {
		t.Errorf("M4 总成本被子成本污染: before=%v after=%v", statsBefore.TotalCostUSD, statsAfter.TotalCostUSD)
	}
	if statsAfter.TotalCount != statsBefore.TotalCount {
		t.Errorf("委派子任务不应写入 M4 历史: before=%d after=%d", statsBefore.TotalCount, statsAfter.TotalCount)
	}
	entries, err := svc.historySvc.loadAll()
	if err != nil {
		t.Fatalf("读取 M4 历史元数据: %v", err)
	}
	if len(entries) != 1 || entries[0].ID != "history-existing" {
		t.Errorf("M4 历史文件出现委派写入: entries=%+v", entries)
	}
}

// setupCostPumpDelegate 走真实 delegateTask 建立子会话运行时，返回 fake 发送端与首轮委派结果。
// 第二轮由测试直接追加至真实 queue（子会话未落 sessions.json，不能经 RunChat 入队），
// 后续推进、收尾、事件投递全部走真实 pump/advanceSession/finishExecutingTurn 路径。
func setupCostPumpDelegate(t *testing.T, svc *ChatService, parentID, requestID string) (chan<- string, ChatDelegateResult, *chatSessionRuntime, *chatTurnRuntime) {
	t.Helper()
	fake, sender := newFakeBlocking("")
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })
	r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{
		Task: "成本绑定子任务", RequestID: requestID,
	})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	svc.mu.Lock()
	rt := svc.sessions[r.ChildSessionID]
	if rt == nil {
		svc.mu.Unlock()
		t.Fatalf("子会话运行时缺失: %s", r.ChildSessionID)
	}
	second := &chatTurnRuntime{
		id: "task-cost-pump-second", chatSessionID: r.ChildSessionID, requestID: requestID + "-2",
	}
	rt.queue = append(rt.queue, second)
	svc.turns[second.id] = second
	svc.mu.Unlock()
	return sender, r, rt, second
}

// TestPump_ResultCostBindsToCapturedTurn 真实 pump 路径上，子 result 成本随捕获轮次 done 发出。
// 首轮收尾后 advanceSession 会把第二轮提升为执行轮；若 finish 重新读 rt.executing
// 或成本随流顺序错位，第二轮会拿到首轮的 0.75，本测试必失败。
func TestPump_ResultCostBindsToCapturedTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	const childClaudeID = "cost-pump-child"
	writeTranscriptUsage(t, home, childClaudeID, 100, 20)

	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "pump 成本绑定", "C:/proj/cost")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	sender, first, rt, second := setupCostPumpDelegate(t, svc, sess.ID, "req-cost-pump")

	sender <- fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, childClaudeID)
	sender <- assistantLine(childClaudeID, "子回复一")
	sender <- resultLineWithCost(childClaudeID, 0.75, 100, 20)
	done1 := sink.waitDone(t)
	if done1.TaskID != first.TaskID || done1.CostUSD != 0.75 {
		t.Fatalf("首轮成本绑定错误: task=%s cost=%v want %s/0.75", done1.TaskID, done1.CostUSD, first.TaskID)
	}

	waitFor(t, 5*time.Second, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return rt.executing == second
	})
	sender <- fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, childClaudeID)
	sender <- assistantLine(childClaudeID, "子回复二")
	sender <- resultLineWithCost(childClaudeID, 0.10, 100, 20)
	done2 := sink.waitDone(t)
	if done2.TaskID != second.id || done2.CostUSD != 0.10 {
		t.Errorf("次轮不应继承首轮成本: task=%s cost=%v want %s/0.10", done2.TaskID, done2.CostUSD, second.id)
	}
}

// TestPump_DuplicateResultNotAttributedToNextTurn 覆盖「可判定窗口」：第二轮已进入
// 执行态但尚未产出 init/文本/审批时，首轮迟到的重复 result 必须被忽略——否则仅靠
// rt.executing 会把重复帧认领给第二轮，done 错挂首轮 0.75 成本。本测试走真实 pump
// 复现该窗口（重复帧在第二轮 init/文本之前发送）。
//
// 不覆盖「不可判定窗口」：第二轮已产出 init/文本后的迟到重复 result，与其真实
// result 在 claude stream-json 协议层完全一致（result 行无轮次标识、同会话所有轮次
// session_id 相同），任何基于输出证据/计数的推断都可能吞噬真实 result；该窗口属
// 协议固有残余风险，不在本测试与实现的判别范围内。
func TestPump_DuplicateResultNotAttributedToNextTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	const childClaudeID = "cost-dup-child"
	writeTranscriptUsage(t, home, childClaudeID, 100, 20)

	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "重复 result 归属", "C:/proj/cost")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	sender, first, rt, second := setupCostPumpDelegate(t, svc, sess.ID, "req-cost-dup")

	duplicate := resultLineWithCost(childClaudeID, 0.75, 100, 20)
	sender <- fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, childClaudeID)
	sender <- assistantLine(childClaudeID, "子回复一")
	sender <- duplicate
	done1 := sink.waitDone(t)
	if done1.TaskID != first.TaskID || done1.CostUSD != 0.75 {
		t.Fatalf("首轮成本绑定错误: task=%s cost=%v", done1.TaskID, done1.CostUSD)
	}

	waitFor(t, 5*time.Second, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		return rt.executing == second
	})
	// 第二轮已推进但尚未产生任何输出：首轮重复 result 不得认领为本轮结果
	sender <- duplicate
	sender <- fmt.Sprintf(`{"type":"system","subtype":"init","session_id":%q}`, childClaudeID)
	sender <- assistantLine(childClaudeID, "子回复二")
	sender <- resultLineWithCost(childClaudeID, 0.10, 100, 20)

	done2 := sink.waitDone(t)
	if done2.TaskID != second.id || done2.CostUSD != 0.10 {
		t.Errorf("重复 result 错挂次轮: task=%s cost=%v want %s/0.10", done2.TaskID, done2.CostUSD, second.id)
	}
	waitFor(t, 5*time.Second, func() bool { return sink.countEvents("chat-task:done") == 2 })
	if n := sink.countEvents("chat-task:done"); n != 2 {
		t.Errorf("重复 result 不应额外发 done: got %d want 2", n)
	}
}

// TestPump_ErrorResultWithoutPriorOutputFinishesTurn 错误 result 无前置输出时也必须
// 立即收尾当前轮：prompt 写入后 CLI 可能不产出 init/文本/审批就直接返回
// error_during_execution；若仍要求 resultEligible 输出证据，该帧被静默丢弃，轮次
// 卡在 executing 直到 watchdog 强杀。本测试走真实 pump 锁死该边界。
func TestPump_ErrorResultWithoutPriorOutputFinishesTurn(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "无前置输出错误 result", "C:/proj/cost")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}

	// fake 行只有一条 error result：无 init、无 assistant 文本、无审批请求。
	wireFakeFactory(svc, func() *fakeChatProcess {
		return newFakeLinesThenIdle(resultLineError("claude-error-only", "error_during_execution"))
	})
	taskID, err := svc.RunChat(sess.ID, "直接失败", "default", "")
	if err != nil {
		t.Fatalf("RunChat: %v", err)
	}

	// 错误 result 到达即收尾：done 立即发出，不等 watchdog/进程退出兜底。
	done := sink.waitDone(t)
	if done.TaskID != taskID {
		t.Errorf("done 应归属当前轮: got %s want %s", done.TaskID, taskID)
	}
	if done.Error == "" || done.StopReason != model.ChatStopReasonError {
		t.Errorf("错误 result 应转失败终态: %+v", done)
	}
	waitFor(t, 5*time.Second, func() bool {
		svc.mu.Lock()
		defer svc.mu.Unlock()
		rt := svc.sessions[sess.ID]
		return rt != nil && rt.executing == nil && svc.turns[taskID] == nil
	})
	if n := sink.countEvents("chat-task:done"); n != 1 {
		t.Errorf("错误 result 收尾应恰一次 done: got %d", n)
	}
}

// TestFinishExecutingTurn_ResultCostBindsToCapturedTurn 锁定「result 成本随捕获轮次
// 的 done 发出」的显式入参契约：即使收尾调用时 rt.executing 已被推进到下一轮，
// 本轮 done 与成本仍归属传入的轮次（真实 pump 路径另见 TestPump_* 两例）。
func TestFinishExecutingTurn_ResultCostBindsToCapturedTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "result 成本绑定", "C:/proj/cost")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}

	const parentID = "cost-bind-parent"
	const firstTaskID = "task-cost-bind-1"
	const secondTaskID = "task-cost-bind-2"
	rt := &chatSessionRuntime{
		chatSessionID:      sess.ID,
		eventChatSessionID: parentID, // 子会话轮次形态：done 才携带展示成本
	}
	first := &chatTurnRuntime{id: firstTaskID, chatSessionID: sess.ID, resultReceived: true}
	second := &chatTurnRuntime{id: secondTaskID, chatSessionID: sess.ID}
	svc.mu.Lock()
	svc.sessions[sess.ID] = rt
	svc.turns[firstTaskID] = first
	svc.turns[secondTaskID] = second
	rt.executing = second // 模拟 pump 捕获 first 后、finish 前执行轮被推进
	svc.mu.Unlock()

	// pump 在临界区内捕获 first 与其 result 成本，显式交给 finish 收尾。
	svc.finishExecutingTurn(rt, first, "claude-cost-bind", "", 0.75, nil, nil)
	done := sink.waitDone(t)
	if done.TaskID != firstTaskID || done.CostUSD != 0.75 {
		t.Errorf("成本应随捕获轮次 done 发出: got task=%s cost=%v want %s/0.75",
			done.TaskID, done.CostUSD, firstTaskID)
	}
	if done.ChatSessionID != parentID || done.SessionID != sess.ID {
		t.Errorf("父子事件维度不对: %+v", done)
	}
	svc.mu.Lock()
	nextUnfinished := rt.executing == second && !second.finished && svc.turns[secondTaskID] == second
	svc.mu.Unlock()
	if !nextUnfinished {
		t.Error("下一轮不得被本轮 result 收尾")
	}
}
