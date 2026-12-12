package service

// ACP P2 Q3 task DAG 契约单测：依赖声明、无环校验、状态汇聚、失败独立分支继续。
// 全部复用 P1 的 fake 进程 / captured sink 基建，不新增测试专用生产抽象。

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/model"
)

// dagFakeRecord 记录 factory 产出的 fake 与其输出发送端（激活路径在 pump goroutine 内建进程）。
type dagFakeRecord struct {
	proc *fakeChatProcess
	send chan<- string
}

// newDagSvc 构造带父会话与线程安全 fake 记账的测试场。
func newDagSvc(t *testing.T) (*ChatService, *capturedSink, string, func() int, func(int) dagFakeRecord) {
	t.Helper()
	svc, sink := newChatSvcForTest(t)
	sess, err := svc.CreateChatSession("dir-dag", "父会话", "C:/proj/parent")
	if err != nil {
		t.Fatalf("CreateChatSession: %v", err)
	}
	var mu sync.Mutex
	var created []dagFakeRecord
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, send := newFakeBlocking("")
		mu.Lock()
		created = append(created, dagFakeRecord{proc: f, send: send})
		mu.Unlock()
		return f
	})
	count := func() int {
		mu.Lock()
		defer mu.Unlock()
		return len(created)
	}
	at := func(i int) dagFakeRecord {
		mu.Lock()
		defer mu.Unlock()
		if i < 0 || i >= len(created) {
			t.Fatalf("fake #%d 不存在（共 %d）", i, len(created))
		}
		return created[i]
	}
	return svc, sink, sess.ID, count, at
}

// 1. dependsOn 为空时与 P1 单委派逐字段一致：立即 running、一次公告、queued→started。
func TestDagDelegate_EmptyDependsOnMatchesP1(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	r := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "普通子任务", RequestID: "req-plain",
	})
	if r.Status != chatDelegationRunning || r.ChildSessionID == "" || r.TaskID == "" {
		t.Fatalf("无依赖应走 P1 立即 spawn: %+v", r)
	}
	if len(r.DependsOn) != 0 {
		t.Fatalf("无依赖时 DependsOn 应为空: %+v", r)
	}
	if count() != 1 {
		t.Fatalf("无依赖应恰好 spawn 一次，实际 %d", count())
	}
	node := svc.dagNodes["req-plain"]
	if node == nil || node.status != chatDelegationRunning || node.childSessionID != r.ChildSessionID {
		t.Fatalf("DAG 节点应登记为 running 且回填子会话: %+v", node)
	}
	names := sink.names()
	if len(names) < 3 || names[0] != "chat-task:subagent" ||
		names[1] != "chat-task:queued" || names[2] != "chat-task:started" {
		t.Fatalf("事件序列应为公告→queued→started: %v", names)
	}
}

// 2. 未知依赖先登记 waiting：零 spawn、零事件、不在在途列表，task_status 可观察等待面。
func TestDagDelegate_UnknownDependencyWaits(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	r := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "等待任务", RequestID: "req-wait", DependsOn: []string{"req-never"},
	})
	if r.Status != chatDelegationWaiting || r.TaskID != "" || r.ChildSessionID != "" {
		t.Fatalf("未知依赖应停留 waiting: %+v", r)
	}
	if count() != 0 {
		t.Fatalf("waiting 节点不得 spawn，实际 %d", count())
	}
	if n := len(sink.names()); n != 0 {
		t.Fatalf("waiting 节点不得发任何事件: %v", sink.names())
	}
	if active := svc.ListChatActiveTasks(parent); len(active) != 0 {
		t.Fatalf("waiting 未 spawn，不应出现在在途列表: %+v", active)
	}
	if used := len(svc.procSem); used != 0 {
		t.Fatalf("waiting 节点不得占用进程槽位，实际占用 %d", used)
	}
	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wait"})
	if st.Status != chatDelegationWaiting || st.DepsSatisfied ||
		!stringSliceEqual(st.WaitingDeps, []string{"req-never"}) ||
		!stringSliceEqual(st.DependsOn, []string{"req-never"}) {
		t.Fatalf("task_status 应暴露 waiting 与未满足依赖: %+v", st)
	}
}

// 3. 依赖进入 done 后等待方自动衔接：复用同一 spawn 路径、公告先行、序号单调。
func TestDagDelegate_DependencyDoneActivatesWaiter(t *testing.T) {
	svc, sink, parent, count, at := newDagSvc(t)
	defer svc.CloseAll()
	ctx := context.Background()

	a := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "A", RequestID: "req-a"})
	b := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-a"},
	})
	if a.Status != chatDelegationRunning || b.Status != chatDelegationWaiting {
		t.Fatalf("A 应运行、B 应等待: a=%+v b=%+v", a, b)
	}
	if count() != 1 {
		t.Fatalf("B 等待期只应有 A 一个进程，实际 %d", count())
	}

	sendA := at(0).send
	sendA <- assistantLine("claude-a", "A 回复")
	sendA <- resultLine("claude-a")
	doneA := sink.waitDone(t)
	if doneA.TaskID != a.TaskID || doneA.StopReason != model.ChatStopReasonEndTurn {
		t.Fatalf("A 应正常结束: %+v", doneA)
	}
	if count() != 2 {
		t.Fatalf("A done 后 B 应被激活 spawn（共 %d 个进程）", count())
	}

	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b"})
	if st.Status != chatDelegationRunning || st.TaskID == "" {
		t.Fatalf("B 激活后应为 running: %+v", st)
	}
	node := svc.dagNodes["req-b"]
	if node == nil || node.status != chatDelegationRunning || node.childSessionID == "" || node.taskID == "" {
		t.Fatalf("B 节点应回填子会话与轮次: %+v", node)
	}
	if used := len(svc.procSem); used != 2 {
		t.Fatalf("A 与激活后的 B 应各占一个槽位，实际 %d", used)
	}

	// 事件出口断言：每个 requestId 的公告先于该子会话 queued；同 task 的 eventSeq 单调递增。
	sink.mu.Lock()
	events := append([]capturedEvent(nil), sink.events...)
	sink.mu.Unlock()
	announced := map[string]bool{}
	lastSeq := map[string]int{}
	for _, e := range events {
		m, ok := e.data[0].(map[string]any)
		if !ok {
			continue
		}
		rid, _ := m["requestId"].(string)
		if e.name == "chat-task:subagent" {
			announced[rid] = true
			continue
		}
		if strings.HasPrefix(e.name, "chat-task:") && rid != "" {
			if !announced[rid] {
				t.Fatalf("%s(requestId=%s) 前缺公告: %v", e.name, rid, sink.names())
			}
			taskID, _ := m["taskId"].(string)
			if taskID != "" && rid == "req-b" {
				seq, _ := m["eventSeq"].(int)
				if seq <= lastSeq[taskID] {
					t.Fatalf("B 的 eventSeq 应单调递增: %d <= %d", seq, lastSeq[taskID])
				}
				lastSeq[taskID] = seq
			}
		}
	}
	if !announced["req-a"] || !announced["req-b"] {
		t.Fatalf("两个子会话都应各有一条公告: %v", sink.names())
	}
}

// 4. 自环 / 二元环 / 三元环 / 经未知节点构成的环：登记即拒，零注册、零 spawn、零事件。
func TestDagDelegate_CycleRejected(t *testing.T) {
	cases := []struct {
		name  string
		setup []ChatDelegateTaskParams
		bad   ChatDelegateTaskParams
	}{
		{
			name: "self",
			bad:  ChatDelegateTaskParams{Task: "x", RequestID: "r1", DependsOn: []string{"r1"}},
		},
		{
			name:  "two-node",
			setup: []ChatDelegateTaskParams{{Task: "A", RequestID: "a", DependsOn: []string{"b"}}},
			bad:   ChatDelegateTaskParams{Task: "B", RequestID: "b", DependsOn: []string{"a"}},
		},
		{
			name: "three-node",
			setup: []ChatDelegateTaskParams{
				{Task: "A", RequestID: "a", DependsOn: []string{"b"}},
				{Task: "B", RequestID: "b", DependsOn: []string{"c"}},
			},
			bad: ChatDelegateTaskParams{Task: "C", RequestID: "c", DependsOn: []string{"a"}},
		},
		{
			name:  "via-unknown-node",
			setup: []ChatDelegateTaskParams{{Task: "A", RequestID: "a", DependsOn: []string{"u"}}},
			bad:   ChatDelegateTaskParams{Task: "U", RequestID: "u", DependsOn: []string{"a"}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, sink, parent, count, _ := newDagSvc(t)
			defer svc.CloseAll()
			for _, p := range tc.setup {
				svc.delegateTask(context.Background(), parent, p)
			}
			beforeSpawn, beforeEvents := count(), len(sink.names())
			got := svc.delegateTask(context.Background(), parent, tc.bad)
			if got.Status != chatDelegationFailed || !strings.Contains(got.Error, model.ErrCodeChatDelegateCycle) {
				t.Fatalf("成环应返回专属错误码: %+v", got)
			}
			if count() != beforeSpawn {
				t.Fatalf("成环不得 spawn: %d → %d", beforeSpawn, count())
			}
			if len(sink.names()) != beforeEvents {
				t.Fatalf("成环不得发事件: %v", sink.names())
			}
			if _, ok := svc.dagNodes[tc.bad.RequestID]; ok {
				t.Fatalf("成环不得写注册表: %s", tc.bad.RequestID)
			}
		})
	}
}

// 5. 失败传播「独立分支继续」：依赖 failed 不让等待方自动失败/取消/启动；兄弟分支照常 done。
func TestDagDelegate_FailureKeepsWaiterAndIndependentBranchContinues(t *testing.T) {
	svc, sink, parent, count, at := newDagSvc(t)
	defer svc.CloseAll()
	ctx := context.Background()

	a := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "A", RequestID: "req-a"})
	b := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-a"},
	})
	c := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "C", RequestID: "req-c"})
	if b.Status != chatDelegationWaiting || c.Status != chatDelegationRunning {
		t.Fatalf("B 应等待、C 应立即运行: b=%+v c=%+v", b, c)
	}
	if count() != 2 {
		t.Fatalf("A/C 运行、B 等待，应恰好 2 个进程，实际 %d", count())
	}

	sendA, sendC := at(0).send, at(1).send
	sendA <- resultLineError("claude-a", "error_during_execution")
	doneA := sink.waitDone(t)
	if doneA.TaskID != a.TaskID || doneA.StopReason != model.ChatStopReasonError {
		t.Fatalf("A 失败应带 stopReason=error: %+v", doneA)
	}
	if st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b"}); st.Status != chatDelegationWaiting {
		t.Fatalf("依赖 failed 后 B 应保持 waiting: %+v", st)
	}
	if count() != 2 {
		t.Fatalf("B 不得被自动启动，进程数应保持 2，实际 %d", count())
	}
	for _, active := range svc.ListChatActiveTasks(parent) {
		if active.TaskID == a.TaskID {
			t.Fatalf("A 已终态，不应仍在在途列表: %+v", active)
		}
	}

	sendC <- assistantLine("claude-c", "C 回复")
	sendC <- resultLine("claude-c")
	doneC := sink.waitDone(t)
	if doneC.TaskID != c.TaskID || doneC.StopReason != model.ChatStopReasonEndTurn {
		t.Fatalf("独立分支 C 应正常完成: %+v", doneC)
	}
	if st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b"}); st.Status != chatDelegationWaiting {
		t.Fatalf("C 完成不得改变 B 的等待态: %+v", st)
	}
}

// 6. 解阻塞：原 waiting 节点 task_cancel 后，调用方用新 requestId 重派并显式声明新依赖。
func TestDagDelegate_ReplacementWithNewRequestId(t *testing.T) {
	svc, sink, parent, count, at := newDagSvc(t)
	defer svc.CloseAll()
	ctx := context.Background()

	a := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "A", RequestID: "req-a"})
	b := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-a"},
	})
	if a.Status != chatDelegationRunning || b.Status != chatDelegationWaiting {
		t.Fatalf("A 应运行、B 应等待: a=%+v b=%+v", a, b)
	}
	at(0).send <- resultLineError("claude-a", "error_during_execution")
	sink.waitDone(t)
	if count() != 1 {
		t.Fatalf("B 等待期只应有 A 一个进程，实际 %d", count())
	}

	if got := svc.taskCancel(ChatDelegateLookupParams{RequestID: "req-b"}); got.Status != chatDelegationCancelled {
		t.Fatalf("原 waiting 节点应可取消: %+v", got)
	}
	if node := svc.dagNodes["req-b"]; node == nil || node.status != chatDelegationCancelled {
		t.Fatalf("取消应同步 DAG 节点终态: %+v", node)
	}

	// 新 requestId 的重派替代节点：无依赖立即运行、完成后触发下游新节点。
	a2 := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "A2", RequestID: "req-a2"})
	if a2.Status != chatDelegationRunning || a2.RequestID != "req-a2" {
		t.Fatalf("新 requestId 重派应独立运行: %+v", a2)
	}
	at(1).send <- assistantLine("claude-a2", "A2 回复")
	at(1).send <- resultLine("claude-a2")
	sink.waitDone(t)

	b2 := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B2", RequestID: "req-b2", DependsOn: []string{"req-a2"},
	})
	if b2.Status != chatDelegationRunning || b2.RequestID != "req-b2" {
		t.Fatalf("新依赖已 done 的替代节点应立即启动: %+v", b2)
	}
	// 同 requestId 幂等不改：第二次调用返回同一工作。
	again := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B2", RequestID: "req-b2", DependsOn: []string{"req-a2"},
	})
	if again.ChildSessionID != b2.ChildSessionID || again.TaskID != b2.TaskID {
		t.Fatalf("替代节点仍守 P1 幂等: %+v / %+v", b2, again)
	}
}

// 7. 依赖被取消同样不满足启动条件：等待方保持 waiting、零 spawn。
func TestDagDelegate_CancelledDependencyKeepsWaiter(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	a := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{Task: "A", RequestID: "req-a"})
	b := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-a"},
	})
	if a.Status != chatDelegationRunning || b.Status != chatDelegationWaiting {
		t.Fatalf("A 应运行、B 应等待: a=%+v b=%+v", a, b)
	}
	beforeEvents := len(sink.names())
	if got := svc.taskCancel(ChatDelegateLookupParams{RequestID: "req-a"}); got.Status != chatDelegationCancelled {
		t.Fatalf("A 应可取消: %+v", got)
	}
	if st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b"}); st.Status != chatDelegationWaiting ||
		!stringSliceEqual(st.WaitingDeps, []string{"req-a"}) {
		t.Fatalf("依赖 cancelled 后 B 应保持 waiting 且列出未满足依赖: %+v", st)
	}
	if count() != 1 || len(sink.names()) < beforeEvents {
		t.Fatalf("取消不得激活 B: spawn=%d events=%v", count(), sink.names())
	}
}

// 8. 激活占位窗口（waiting→queued 尚未 spawn）内同 requestId 仍守 P1 幂等：
// 同参返回占位中间态、异参报冲突，两条路径都不得二次 spawn 或发事件。
func TestDagDelegate_ActivationPlaceholderKeepsIdempotency(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	b := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-never"},
	})
	if b.Status != chatDelegationWaiting {
		t.Fatalf("未知依赖应先等待: %+v", b)
	}
	// 模拟 activateReadyDagNodes 锁内占位：rec 切 queued、node 预置 running。
	svc.mu.Lock()
	rec := svc.delegations["req-b"]
	rec.status = chatDelegationQueued
	svc.dagNodes["req-b"].status = chatDelegationRunning
	svc.mu.Unlock()

	same := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b", DependsOn: []string{"req-never"},
	})
	if same.Status != chatDelegationQueued || same.TaskID != "" {
		t.Fatalf("同参重试应返回占位中间态且不 spawn: %+v", same)
	}
	if count() != 0 || len(sink.names()) != 0 {
		t.Fatalf("占位窗口不得 spawn/发事件: spawn=%d events=%v", count(), sink.names())
	}

	conflict := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "B", Role: "review", RequestID: "req-b", DependsOn: []string{"req-never"},
	})
	if conflict.Status != chatDelegationFailed || !strings.Contains(conflict.Error, model.ErrCodeChatDelegateConflict) {
		t.Fatalf("占位窗口内异参应报冲突: %+v", conflict)
	}
	if count() != 0 || len(sink.names()) != 0 {
		t.Fatalf("冲突不得 spawn/发事件: spawn=%d events=%v", count(), sink.names())
	}
}

// 9. 并发重复 delegate_task 同 requestId（新键）只 spawn 一次，全部调用拿到同一工作引用。
func TestDagDelegate_ConcurrentSameRequestIdSpawnsOnce(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	const n = 8
	results := make([]ChatDelegateResult, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i] = svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
				Task: "并发委派", RequestID: "req-concurrent",
			})
		}(i)
	}
	close(start)
	wg.Wait()

	if count() != 1 {
		t.Fatalf("并发同 requestId 应只 spawn 一次，实际 %d", count())
	}
	for i, r := range results {
		if r.TaskID != results[0].TaskID || r.ChildSessionID != results[0].ChildSessionID {
			t.Fatalf("第 %d 个调用拿到不同工作: %+v / %+v", i, r, results[0])
		}
	}
	if names := sink.names(); len(names) != 3 {
		t.Fatalf("并发同键应只有一组公告/queued/started: %v", names)
	}
}

// 10. 关停态阻断 DAG 激活：CloseAll 后依赖进入 done 也不得 spawn/发事件/占槽位。
func TestDagDelegate_CloseAllBlocksActivation(t *testing.T) {
	svc, sink, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	b := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "关闭后等待", RequestID: "req-closed-wait", DependsOn: []string{"req-closed-dep"},
	})
	if b.Status != chatDelegationWaiting {
		t.Fatalf("依赖未就绪应先等待: %+v", b)
	}
	if count() != 0 || len(sink.names()) != 0 {
		t.Fatalf("waiting 期不得 spawn/发事件: spawn=%d events=%v", count(), sink.names())
	}

	svc.CloseAll()

	// 直接置依赖终态模拟「关停后依赖 done 触发激活」，不启真实进程，
	// 避免 Kill 产生的收尾事件干扰「零新事件」断言。
	svc.mu.Lock()
	svc.dagNodes["req-closed-dep"] = &chatDagNode{
		requestID: "req-closed-dep", status: chatDelegationDone,
	}
	svc.mu.Unlock()
	svc.activateReadyDagNodes()

	if count() != 0 || len(sink.names()) != 0 {
		t.Fatalf("关停后激活不得 spawn/发事件: spawn=%d events=%v", count(), sink.names())
	}
	if used := len(svc.procSem); used != 0 {
		t.Fatalf("关停后激活不得占用进程槽位，实际 %d", used)
	}
	if node := svc.dagNodes[b.RequestID]; node == nil || node.status != chatDelegationWaiting {
		t.Fatalf("关停后等待节点应保持 waiting: %+v", node)
	}

	// 外部委派入口同锁兜底：关停后一律拒绝，零 spawn、零事件。
	got := svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "关停后委派", RequestID: "req-after-close",
	})
	if got.Status != chatDelegationFailed || !strings.Contains(got.Error, "服务正在关闭") {
		t.Fatalf("关停后委派应失败: %+v", got)
	}
	if count() != 0 || len(sink.names()) != 0 {
		t.Fatalf("关停后委派不得 spawn/发事件: spawn=%d events=%v", count(), sink.names())
	}
}

// 11. 关停与激活并发：竞速窗口内不得产生无人回收的子会话进程（-race/goleak 守护）。
func TestDagDelegate_CloseAllConcurrentActivationNoLeak(t *testing.T) {
	svc, _, parent, count, _ := newDagSvc(t)
	defer svc.CloseAll()

	svc.delegateTask(context.Background(), parent, ChatDelegateTaskParams{
		Task: "并发激活", RequestID: "req-concurrent-close", DependsOn: []string{"req-concurrent-dep"},
	})
	svc.mu.Lock()
	svc.dagNodes["req-concurrent-dep"] = &chatDagNode{
		requestID: "req-concurrent-dep", status: chatDelegationDone,
	}
	svc.mu.Unlock()

	const n = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			svc.activateReadyDagNodes()
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		svc.CloseAll()
	}()
	close(start)
	wg.Wait()

	if !svc.closing {
		t.Fatal("CloseAll 后 closing 未置位")
	}
	if c := count(); c > 1 {
		t.Fatalf("激活占位应保证竞速下最多 spawn 一次，实际 %d", c)
	}
	// 竞速下要么未 spawn，要么子进程已在 CloseAll 快照内被 Kill；不得留活进程。
	svc.mu.Lock()
	rts := make([]*chatSessionRuntime, 0, len(svc.sessions))
	for _, rt := range svc.sessions {
		rts = append(rts, rt)
	}
	svc.mu.Unlock()
	for _, rt := range rts {
		f, ok := rt.proc.(*fakeChatProcess)
		if !ok {
			continue
		}
		f.mu.Lock()
		killed := f.killCalled
		f.mu.Unlock()
		if !killed {
			t.Fatalf("关停后残留未 Kill 的子会话进程: %s", rt.chatSessionID)
		}
	}
}

// Q4 gate 与 Q3 DAG 衔接：上游卡在工具授权（requires_action）时下游保持 waiting
// （未 spawn、无事件、不在在途列表），上游放行 done 后按 dependsOn 规则启动。
func TestDagDelegate_UpstreamRequiresActionKeepsDownstreamWaiting(t *testing.T) {
	svc, sink, parent, count, at := newDagSvc(t)
	defer svc.CloseAll()
	ctx := context.Background()

	a := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{Task: "A", RequestID: "req-a-gate"})
	b := svc.delegateTask(ctx, parent, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-b-gate", DependsOn: []string{"req-a-gate"},
	})
	if a.Status != chatDelegationRunning || b.Status != chatDelegationWaiting {
		t.Fatalf("A 应运行、B 应等待: a=%+v b=%+v", a, b)
	}
	if count() != 1 {
		t.Fatalf("B 等待期只应有 A 一个进程，实际 %d", count())
	}

	sendA := at(0).send
	sendA <- controlRequestLine("ap-gate", "Bash", "{\"command\":\"echo hi\"}", "上游工具授权")
	waitFor(t, 5*time.Second, func() bool { return chatApprovalPending(svc, "ap-gate") })
	stA := svc.GetChatTaskState(a.TaskID)
	if stA == nil || stA.WorkState != model.ChatWorkStateRequiresAction || stA.StopReason != "" {
		t.Fatalf("上游审批期应为 requires_action 且无 stopReason: %+v", stA)
	}
	if st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b-gate"}); st.Status != chatDelegationWaiting {
		t.Fatalf("上游审批期下游应保持 waiting: %+v", st)
	}
	if active := svc.ListChatActiveTasks(parent); len(active) != 1 || active[0].TaskID != a.TaskID {
		t.Fatalf("下游未 spawn，不应出现在在途列表: %+v", active)
	}

	// 放行审批（按真实来源子会话应答）→ 上游 done → 下游自动衔接。
	if err := svc.RespondChatApprovalForSession("ap-gate", a.ChildSessionID, true); err != nil {
		t.Fatalf("上游审批放行: %v", err)
	}
	sendA <- assistantLine("claude-a", "A 放行后完成")
	sendA <- resultLine("claude-a")
	doneA := sink.waitDone(t)
	if doneA.TaskID != a.TaskID || doneA.StopReason != model.ChatStopReasonEndTurn {
		t.Fatalf("上游应正常结束: %+v", doneA)
	}
	// 事件经 emitChatTaskEvent 统一出口：done 载荷必带出口注入的业务序号与身份，
	// 绕过出口直发会漏这两个字段。
	if doneA.EventSeq <= 0 || doneA.RequestID != "req-a-gate" {
		t.Fatalf("上游 done 缺统一出口注入的 eventSeq/requestId: %+v", doneA)
	}
	if count() != 2 {
		t.Fatalf("上游 done 后下游应被激活 spawn（共 %d 个进程）", count())
	}
	if st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-b-gate"}); st.Status != chatDelegationRunning {
		t.Fatalf("上游 done 后下游应 running: %+v", st)
	}
}
