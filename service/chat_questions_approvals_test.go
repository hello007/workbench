package service

// 阶段 4「问题与审批」后端单测：子会话问题路由应答（禁写父消息/重复保护）
// 与审批来源显示、父代答拒绝、子会话上下文 settleApprovals 闭环。

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"workbench/model"
)

// newSubagentRuntimeForTest 构造一个已挂载 fake 进程的子会话运行时（不经过 spawn，
// 避免测试依赖真实 claude 进程）；Kill 在 Cleanup 收口 stdin 捕获 goroutine。
func newSubagentRuntimeForTest(t *testing.T, svc *ChatService, parent, child string) *fakeChatProcess {
	t.Helper()
	fake, _ := newFakeBlocking("")
	if _, err := fake.StdoutPipe(); err != nil {
		t.Fatalf("fake.StdoutPipe: %v", err)
	}
	if err := fake.Start(); err != nil {
		t.Fatalf("fake.Start: %v", err)
	}
	stdin, err := fake.StdinPipe()
	if err != nil {
		t.Fatalf("fake.StdinPipe: %v", err)
	}
	rt := &chatSessionRuntime{
		chatSessionID:      child,
		eventChatSessionID: parent,
		claudeSessionID:    "claude-child", // 提问后已是 resume 轮，不注入首轮声明
		proc:               fake,
		stdin:              stdin,
		lastActive:         time.Now(),
	}
	svc.mu.Lock()
	svc.sessions[child] = rt
	svc.subagents[child] = parent
	svc.mu.Unlock()
	t.Cleanup(func() {
		fake.Kill()
		svc.mu.Lock()
		if cur := svc.sessions[child]; cur == rt {
			delete(svc.sessions, child)
		}
		delete(svc.subagents, child)
		svc.mu.Unlock()
	})
	return fake
}

// TestChatService_SubagentApprovalSourceAndGuard 子会话工具审批：
// chat-approval:request 带 sourceSessionId；父会话代答被拒；子会话来源会话应答
// 成功写回 stdin；轮结束 settleApprovals 发带来源的 cancelled 事件。
func TestChatService_SubagentApprovalSourceAndGuard(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	parent, _ := svc.CreateChatSession("dir-1", "父会话", "D:/proj")
	const child = "chatsession-delegate-child"
	fake := newSubagentRuntimeForTest(t, svc, parent.ID, child)

	cr := &chatControlRequest{RequestID: "ap-child-1"}
	cr.Request.Subtype = "can_use_tool"
	cr.Request.ToolName = "Bash"
	cr.Request.Input = map[string]any{"command": "echo hi"}
	cr.Request.Description = "子会话命令"
	svc.registerApproval(svc.sessions[child], cr)

	var request model.ChatApprovalRequest
	waitFor(t, 5*time.Second, func() bool {
		sink.mu.Lock()
		defer sink.mu.Unlock()
		for _, ev := range sink.events {
			if ev.name == "chat-approval:request" {
				request = ev.data[0].(model.ChatApprovalRequest)
				return true
			}
		}
		return false
	})
	if request.SourceSessionID != child || request.ChatSessionID != child {
		t.Errorf("子审批应带来源子会话: %+v", request)
	}

	// 父会话代答子审批必须被拒，且审批仍在册（未被误删）
	if err := svc.RespondChatApprovalForSession("ap-child-1", parent.ID, true); err == nil {
		t.Error("父会话代答子会话审批应被拒绝")
	}
	if !chatApprovalPending(svc, "ap-child-1") {
		t.Fatal("被拒的代答不得消耗审批记录")
	}
	// 按来源会话应答成功：stdin 收到 allow（updatedInput 原样回传）
	if err := svc.RespondChatApprovalForSession("ap-child-1", child, true); err != nil {
		t.Fatalf("子会话应答: %v", err)
	}
	waitFor(t, 5*time.Second, func() bool { return len(fake.stdinSnapshot()) >= 1 })
	if !strings.Contains(fake.stdinSnapshot()[0], `"behavior":"allow"`) {
		t.Errorf("审批应答应写入 allow: %v", fake.stdinSnapshot())
	}

	// 子会话上下文闭环：未决审批 deny + cancelled 事件带来源子会话 id
	cr2 := &chatControlRequest{RequestID: "ap-child-2"}
	cr2.Request.Subtype = "can_use_tool"
	cr2.Request.ToolName = "Write"
	svc.registerApproval(svc.sessions[child], cr2)
	svc.settleApprovals(child, "", "子会话已结束")
	waitFor(t, 5*time.Second, func() bool {
		return sink.countEvents("chat-approval:cancelled") >= 1
	})
	var cancelled map[string]any
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.name == "chat-approval:cancelled" {
			cancelled = ev.data[0].(map[string]any)
			break
		}
	}
	sink.mu.Unlock()
	if cancelled["sourceSessionId"] != child {
		t.Errorf("cancelled 应带来源子会话: %v", cancelled)
	}
	if err := svc.RespondChatApprovalForSession("ap-child-2", child, false); err == nil {
		t.Error("已闭环审批应答应报错")
	}
}

// TestChatService_RespondChatSubagentQuestion 子会话问题按 child+request+task 路由：
// 答案写入子会话 stdin（新建子轮次），不写父会话消息；重复应答与失效工作被拒。
func TestChatService_RespondChatSubagentQuestion(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	parent, _ := svc.CreateChatSession("dir-1", "父会话", "D:/proj")
	const child = "chatsession-delegate-question"
	fake := newSubagentRuntimeForTest(t, svc, parent.ID, child)

	const requestID, questionTask = "req-question", "task-question"
	questionReply := "```chat-question\n{\"questions\":[{\"question\":\"选环境\",\"options\":[{\"label\":\"测试\"}]}]}\n```"
	svc.mu.Lock()
	svc.delegations[requestID] = &chatDelegationRecord{
		requestID: requestID, chatSessionID: parent.ID, childSessionID: child,
		taskID: questionTask, status: chatDelegationDone, reply: questionReply,
	}
	svc.mu.Unlock()

	answer := "用户通过选项卡片回答：\n1. 选环境：测试"
	if err := svc.RespondChatSubagentQuestion(child, requestID, questionTask, answer); err != nil {
		t.Fatalf("子会话应答: %v", err)
	}
	waitFor(t, 5*time.Second, func() bool { return len(fake.stdinSnapshot()) >= 1 })
	var found bool
	for _, line := range fake.stdinSnapshot() {
		var stdinMsg struct {
			Type    string `json:"type"`
			Message struct {
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal([]byte(line), &stdinMsg) != nil || stdinMsg.Type != "user" || stdinMsg.Message.Role != "user" {
			continue
		}
		for _, part := range stdinMsg.Message.Content {
			if part.Text == answer {
				found = true
			}
		}
	}
	if !found {
		t.Errorf("应答应作为子会话 user 消息写入其 stdin: %v", fake.stdinSnapshot())
	}
	// 事件走统一出口且带 requestId + 子 sessionId 二维身份
	var queued map[string]any
	sink.mu.Lock()
	for _, ev := range sink.events {
		if ev.name == "chat-task:queued" {
			queued = ev.data[0].(map[string]any)
		}
	}
	sink.mu.Unlock()
	if queued == nil || queued["sessionId"] != child || queued["chatSessionId"] != parent.ID || queued["requestId"] != requestID {
		t.Errorf("应答轮事件父子/身份维度异常: %v", queued)
	}
	// 父会话消息文件不得新增 user 消息（应答只进子会话）。读取面聚合（DEF-5）后
	// GetChatSession 会按投影并入子消息（带 sessionId 来源标记），落盘隔离改由
	// 读取面「自有消息零污染」+ 消息文件直读双断言。
	p, err := svc.GetChatSession(parent.ID)
	if err != nil {
		t.Fatalf("读取父会话失败: %v", err)
	}
	for _, m := range p.Messages {
		if m.SessionID == "" {
			t.Errorf("父会话自有消息不应被子会话应答污染: %+v", m)
		}
	}
	rawParent, rerr := os.ReadFile(svc.messagesFilePath(parent.ID))
	if rerr != nil && !os.IsNotExist(rerr) {
		t.Fatalf("读父消息文件失败: %v", rerr)
	}
	if len(rawParent) > 0 && strings.Contains(string(rawParent), answer) {
		t.Errorf("父会话消息文件不得被子会话应答写入: %s", rawParent)
	}

	// 重复应答被拒（已答标记隔离）
	if err := svc.RespondChatSubagentQuestion(child, requestID, questionTask, answer); err == nil {
		t.Error("同一问题重复应答应被拒绝")
	}
	// 非来源会话 / 无等待问题的委派工作 / 参数不完整均报错
	if err := svc.RespondChatSubagentQuestion(parent.ID, requestID, questionTask, answer); err == nil {
		t.Error("父会话 id 不得伪装子会话应答")
	}
	svc.mu.Lock()
	svc.delegations["req-done"] = &chatDelegationRecord{
		requestID: "req-done", chatSessionID: parent.ID, childSessionID: child,
		taskID: "task-done", status: chatDelegationDone, reply: "普通完成，没有问题",
	}
	svc.mu.Unlock()
	if err := svc.RespondChatSubagentQuestion(child, "req-done", "task-done", answer); err == nil {
		t.Error("未等待提问的已完成任务不得应答")
	}
	if err := svc.RespondChatSubagentQuestion(child, "req-missing", "task-x", answer); err == nil {
		t.Error("查无委派工作应报错")
	}
	if err := svc.RespondChatSubagentQuestion(child, requestID, questionTask, "  "); err == nil {
		t.Error("空答案应报错")
	}
}

// TestChatService_Approval_AutoSettleOnProcessExit Q4 超时/取消收口第二入口：
// 进程退出由 sessionProcessExit 调 settleApprovals 自动 deny + 发 cancelled，
// 载荷带审批身份与来源会话键；退出后审批已失效，不能再被应答消耗。
func TestChatService_Approval_AutoSettleOnProcessExit(t *testing.T) {
	svc, sink := newChatSvcForTest(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir-1", "进程退出审批", "C:/proj")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}

	fake, sender := newFakeBlocking("")
	wireFakeFactory(svc, func() *fakeChatProcess { return fake })

	taskID, err := svc.RunChat(sess.ID, "长任务", "default", "")
	if err != nil {
		t.Fatalf("RunChat: %v", err)
	}
	waitFor(t, 5*time.Second, func() bool {
		st := svc.GetChatTaskState(taskID)
		return st != nil && st.Running
	})
	sender <- controlRequestLine("req-exit", "Bash", `{"command":"echo hi"}`, "进程退出前授权")
	waitFor(t, 5*time.Second, func() bool { return chatApprovalPending(svc, "req-exit") })

	// 关闭输出流模拟进程退出，pump 收尾走 sessionProcessExit。
	close(sender)
	waitFor(t, 5*time.Second, func() bool { return sink.countEvents("chat-approval:cancelled") >= 1 })

	cancelled, ok := sink.last(t, "chat-approval:cancelled").(map[string]any)
	if !ok {
		t.Fatalf("cancelled 载荷应为 map，got %T", sink.last(t, "chat-approval:cancelled"))
	}
	if cancelled["requestId"] != "req-exit" || cancelled["chatSessionId"] != sess.ID {
		t.Errorf("进程退出 cancelled 身份维度异常: %v", cancelled)
	}
	if _, ok := cancelled["sourceSessionId"]; !ok {
		t.Errorf("cancelled 必须携带 sourceSessionId 键（父审批为空串）: %v", cancelled)
	}
	if err := svc.RespondChatApproval("req-exit", false); err == nil {
		t.Error("进程退出后审批应已失效")
	}
}
