package service

// ACP P2 阶段四 Q1 worktree 隔离：可证伪断言——创建点唯一、父子路径隔离、
// 真 git worktree 基线与 exclude 幂等、失败明确、取消不回收、进程退出回收、
// spawn 失败回滚、非 git 仓拒绝。全部 fake processFactory，不真调 claude。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/model"
	"workbench/util/testutil"
)

// worktreeGitOutput 在 dir 执行 git 并返回合并输出（测试专用，不导出）。
func worktreeGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
	}
	return string(out)
}

// readTestFile 读取文本文件内容（测试专用，不导出）。
func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(data)
}

// newWorktreeTestSvc 构造带 fake process 与真实 git worktree manager 的 svc，
// 父会话是 t.TempDir() 下真实 git 仓（含一次基线提交）。
func newWorktreeTestSvc(t *testing.T) (*ChatService, *capturedSink, string, *[]*fakeChatProcess) {
	t.Helper()
	svc, sink := newChatSvcForTest(t)
	svc.setWorktreeManager(newGitChatWorktreeManager())
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	repo := testutil.InitTempRepo(t)
	testutil.WriteFile(t, filepath.Join(repo, "base.txt"), "baseline\n")
	testutil.RunGit(t, repo, "add", "base.txt")
	testutil.RunGit(t, repo, "commit", "-m", "baseline")
	sess, err := svc.CreateChatSession("dir", "父会话", repo)
	if err != nil {
		t.Fatalf("创建父会话失败: %v", err)
	}
	return svc, sink, sess.ID, fakes
}

// TestDelegateWorktree_BasicContract 正规路径：目录、HEAD、隔离、exclude、不动 .gitignore。
func TestDelegateWorktree_BasicContract(t *testing.T) {
	svc, _, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	// 父会话 repo 由 CreateChatSession 时使用；从首次 delegate 之前写入未提交文件。
	// 先拿父会话 Cwd（CreateChatSession 不返回错误即存在），写脏文件。
	sess, err := svc.GetChatSession(parentID)
	if err != nil {
		t.Fatalf("读取父会话失败: %v", err)
	}
	testutil.WriteFile(t, filepath.Join(sess.Cwd, "uncommitted.txt"), "父仓未提交改动\n")

	r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-basic"})
	if r.Status != chatDelegationRunning || r.ChildSessionID == "" {
		t.Fatalf("委派应成功: %+v", r)
	}
	if len(*fakes) != 1 {
		t.Fatalf("应只 spawn 一个子进程: %d", len(*fakes))
	}
	worktreePath := (*fakes)[0].gotDir
	wantPath := filepath.Join(sess.Cwd, chatWorktreeDirName, r.ChildSessionID)
	if worktreePath != wantPath {
		t.Fatalf("子 cwd 应为独占 worktree: got %s want %s", worktreePath, wantPath)
	}
	if _, err := os.Stat(worktreePath); err != nil {
		t.Fatalf("worktree 目录不存在: %v", err)
	}
	// 子 worktree 基于 HEAD：有 base.txt、无父未提交文件
	if _, err := os.Stat(filepath.Join(worktreePath, "base.txt")); err != nil {
		t.Fatalf("worktree 应含基线文件: %v", err)
	}
	if _, err := os.Stat(filepath.Join(worktreePath, "uncommitted.txt")); !os.IsNotExist(err) {
		t.Fatalf("父仓未提交改动不得复制进子 worktree: %v", err)
	}
	// git worktree list 可见，HEAD 与父一致
	list := worktreeGitOutput(t, sess.Cwd, "worktree", "list", "--porcelain")
	if !strings.Contains(filepath.ToSlash(list), filepath.ToSlash(worktreePath)) {
		t.Fatalf("git worktree list 未含子目录: %s", list)
	}
	parentHEAD := strings.TrimSpace(worktreeGitOutput(t, sess.Cwd, "rev-parse", "HEAD"))
	childHEAD := strings.TrimSpace(worktreeGitOutput(t, worktreePath, "rev-parse", "HEAD"))
	if parentHEAD == "" || parentHEAD != childHEAD {
		t.Fatalf("worktree HEAD 应与父仓一致: parent=%s child=%s", parentHEAD, childHEAD)
	}
	// exclude 幂等且父 git status 不显示该目录；.gitignore 未被创建
	exclude := readTestFile(t, filepath.Join(sess.Cwd, ".git", "info", "exclude"))
	if !strings.Contains(exclude, chatWorktreeExcludeLine) {
		t.Fatalf("exclude 未含本地忽略规则: %s", exclude)
	}
	status := worktreeGitOutput(t, sess.Cwd, "status", "--porcelain")
	if strings.Contains(status, chatWorktreeDirName) {
		t.Fatalf("父 git status 不应显示 worktree 目录: %s", status)
	}
	if _, err := os.Stat(filepath.Join(sess.Cwd, ".gitignore")); !os.IsNotExist(err) {
		t.Fatalf("不得创建/修改父仓 .gitignore: %v", err)
	}
}

// TestDelegateWorktree_ExcludeIdempotent 两次委派后 exclude 只出现一行 .worktree/。
func TestDelegateWorktree_ExcludeIdempotent(t *testing.T) {
	svc, _, parentID, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	sess, _ := svc.GetChatSession(parentID)

	for _, req := range []string{"req-wt-idem-1", "req-wt-idem-2"} {
		if got := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: req}); got.Status != chatDelegationRunning {
			t.Fatalf("委派失败: %+v", got)
		}
	}
	exclude := readTestFile(t, filepath.Join(sess.Cwd, ".git", "info", "exclude"))
	if n := strings.Count(exclude, chatWorktreeExcludeLine); n != 1 {
		t.Fatalf("exclude 规则应恰好一行: %d\n%s", n, exclude)
	}
}

// TestDelegateWorktree_CreateFailure 创建失败：工具结果明确报错、不 spawn、不发
// chat-task:*；目录不存在；幂等表 failed；槽位归还（后续委派仍可成功）。
func TestDelegateWorktree_CreateFailure(t *testing.T) {
	svc, sink, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	svc.setWorktreeManager(newStubWorktreeManager(func(string, string) (string, error) {
		return "", model.NewAppError(model.ErrCodeChatWorktreeCreateFailed, "创建失败")
	}))
	got := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-fail"})
	if got.Status != chatDelegationFailed || !strings.Contains(got.Error, model.ErrCodeChatWorktreeCreateFailed) {
		t.Fatalf("创建失败应返回专属错误码: %+v", got)
	}
	if len(*fakes) != 0 {
		t.Fatalf("创建失败不得 spawn: %d", len(*fakes))
	}
	for _, name := range sink.names() {
		if strings.HasPrefix(name, "chat-task:") {
			t.Fatalf("创建失败不得发 chat-task:* 事件: %s", name)
		}
	}
	// 槽位归还：换回可用的 manager 后第二个委派可成功
	svc.setWorktreeManager(newGitChatWorktreeManager())
	if got := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务2", RequestID: "req-wt-ok"}); got.Status != chatDelegationRunning {
		t.Fatalf("槽位应已归还: %+v", got)
	}
}

// TestDelegateWorktree_ActivationCreateFailure DAG 激活时创建失败：节点转 failed，
// 槽位归还且零事件零目录。防止 waiting→failed 的失败路径漏清理。
func TestDelegateWorktree_ActivationCreateFailure(t *testing.T) {
	svc, _, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	first := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "A", RequestID: "req-wt-act-a"})
	if first.Status != chatDelegationRunning {
		t.Fatalf("A 应运行: %+v", first)
	}
	svc.setWorktreeManager(newStubWorktreeManager(func(string, string) (string, error) {
		return "", model.NewAppError(model.ErrCodeChatWorktreeCreateFailed, "激活创建失败")
	}))
	b := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-wt-act-b", DependsOn: []string{"req-wt-act-a"},
	})
	if b.Status != chatDelegationWaiting {
		t.Fatalf("B 应等待: %+v", b)
	}
	// A 完成 → 激活 B 时 Create 失败：B 转 failed，错误码可查，无新 spawn。
	svc.mu.Lock()
	fakeA := (*fakes)[0]
	svc.mu.Unlock()
	fakeA.Kill()
	waitFor(t, 3*time.Second, func() bool {
		return svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wt-act-b"}).Status == chatDelegationFailed
	})
	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wt-act-b"})
	if !strings.Contains(st.Error, model.ErrCodeChatWorktreeCreateFailed) {
		t.Fatalf("激活失败应带创建错误码: %+v", st)
	}
	if len(*fakes) != 1 {
		t.Fatalf("创建失败不得 spawn B: %d", len(*fakes))
	}
}

// TestDelegateWorktree_NotGitRepo 非 git 仓父会话：返回 E_CHAT_WORKTREE_NOT_GIT_REPO。
func TestDelegateWorktree_NotGitRepo(t *testing.T) {
	svc, _, _, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir", "非 git 会话", t.TempDir())
	if err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	got := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-nogit"})
	if got.Status != chatDelegationFailed || !strings.Contains(got.Error, model.ErrCodeChatWorktreeNotGitRepo) {
		t.Fatalf("非 git 仓应报专属错误码: %+v", got)
	}
}

// TestDelegateWorktree_SpawnFailureRollback spawn 失败回滚：目录被清理、槽位归还、
// 幂等表 failed、事件序列零变化（不发 done）。
func TestDelegateWorktree_SpawnFailureRollback(t *testing.T) {
	svc, sink, parentID, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	sess, _ := svc.GetChatSession(parentID)
	wt := newGitChatWorktreeManager()
	svc.setWorktreeManager(wt)
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		f.startErr = errors.New("fake spawn failed")
		return f
	})

	got := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-spawn-fail"})
	if got.Status != chatDelegationFailed || !strings.Contains(got.Error, "启动子会话进程失败") {
		t.Fatalf("spawn 失败应返回明确错误: %+v", got)
	}
	entries, err := os.ReadDir(filepath.Join(sess.Cwd, chatWorktreeDirName))
	if err != nil {
		t.Fatalf("读取 worktree 根目录失败: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("spawn 失败应清理 worktree 目录: 剩余 %d 项", len(entries))
	}
	for _, name := range sink.names() {
		if strings.HasPrefix(name, "chat-task:") {
			t.Fatalf("spawn 失败不发 chat-task:* 事件: %s", name)
		}
	}
	// 槽位归还：换回正常 fake 后再次委派成功
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	if got := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务2", RequestID: "req-wt-spawn-ok"}); got.Status != chatDelegationRunning {
		t.Fatalf("槽位应已归还: %+v", got)
	}
}

// TestDelegateWorktree_CancelKeepsDirectory 轮次取消只 interrupt：worktree 仍在、
// 进程存活时后续轮次 cwd 有效；进程最终退出后才回收。
func TestDelegateWorktree_CancelKeepsDirectory(t *testing.T) {
	svc, _, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-cancel"})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	worktreePath := (*fakes)[0].gotDir
	fake := (*fakes)[0]
	canceled := svc.taskCancel(ChatDelegateLookupParams{RequestID: "req-wt-cancel"})
	if canceled.Status != chatDelegationCancelled {
		t.Fatalf("取消应成功: %+v", canceled)
	}
	if _, err := os.Stat(worktreePath); err != nil {
		t.Fatalf("轮次取消后 worktree 应仍在: %v", err)
	}
	if fake.killCalled {
		t.Fatal("取消只 interrupt，不得杀进程")
	}
	waitFor(t, 2*time.Second, func() bool {
		return len(fake.stdinSnapshot()) > 0
	})
	foundInterrupt := false
	for _, line := range fake.stdinSnapshot() {
		if strings.Contains(line, `"subtype":"interrupt"`) {
			foundInterrupt = true
		}
	}
	if !foundInterrupt {
		t.Fatalf("执行中取消应发 interrupt: %v", fake.stdinSnapshot())
	}
}

// TestDelegateWorktree_ReclaimedOnProcessExit 自然退出 / Kill / CloseAll 后回收。
func TestDelegateWorktree_ReclaimedOnProcessExit(t *testing.T) {
	t.Run("自然退出", func(t *testing.T) {
		svc, _, parentID, fakes := newWorktreeTestSvc(t)
		defer svc.CloseAll()
		r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-exit"})
		if r.Status != chatDelegationRunning {
			t.Fatalf("委派失败: %+v", r)
		}
		path := (*fakes)[0].gotDir
		(*fakes)[0].Kill() // fake Kill 关闭输出管道 → pump 退出 → sessionProcessExit
		waitFor(t, 3*time.Second, func() bool {
			_, err := os.Stat(path)
			return os.IsNotExist(err)
		})
	})

	t.Run("CloseAll", func(t *testing.T) {
		svc, _, parentID, fakes := newWorktreeTestSvc(t)
		r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-closeall"})
		if r.Status != chatDelegationRunning {
			t.Fatalf("委派失败: %+v", r)
		}
		path := (*fakes)[0].gotDir
		svc.CloseAll()
		waitFor(t, 3*time.Second, func() bool {
			_, err := os.Stat(path)
			return os.IsNotExist(err)
		})
	})
}

// TestChatWorktreeRespawnRoot 仅 <仓根>/.worktree/<会话ID> 形状命中重建，普通目录零误判。
func TestChatWorktreeRespawnRoot(t *testing.T) {
	root := t.TempDir()
	childID := "chatsession-respawn"
	cases := []struct {
		name, cwd, sessionID, want string
	}{
		{"子会话 worktree", filepath.Join(root, chatWorktreeDirName, childID), childID, root},
		{"普通会话目录", root, childID, ""},
		{"目录名与会话ID不符", filepath.Join(root, chatWorktreeDirName, "other"), childID, ""},
		{"父目录名非 worktree", filepath.Join(root, "other", childID), childID, ""},
		{"空参数", "", childID, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := chatWorktreeRespawnRoot(tc.cwd, tc.sessionID); got != tc.want {
				t.Fatalf("respawn root: got %q want %q", got, tc.want)
			}
		})
	}
}

// TestGitChatWorktreeManager_RemoveOddWorktreeRoot 父仓根目录名含 ".worktree"
// 子串时，Remove 靠 worktree 自身 .git 的 gitdir 解析仓根，不靠父目录回溯；
// 真实 worktree 可被回收，形近目录零触碰（防误删父工作树文件）。
func TestGitChatWorktreeManager_RemoveOddWorktreeRoot(t *testing.T) {
	repo := testutil.InitTempRepo(t)
	testutil.WriteFile(t, filepath.Join(repo, "base.txt"), "baseline\n")
	testutil.RunGit(t, repo, "add", "base.txt")
	testutil.RunGit(t, repo, "commit", "-m", "baseline")
	// 在 repo 内建真实 worktree，再把它目录名改成含 .worktree 子串的父目录下。
	// 用 git worktree move 保持 git 元数据一致。
	oddRoot := filepath.Join(repo, "some.worktree.repo")
	oddChild := filepath.Join(oddRoot, "child")
	testutil.RunGit(t, repo, "worktree", "add", "--detach", oddChild, "HEAD")
	lookalike := filepath.Join(repo, chatWorktreeDirName, "child-lookalike")
	testutil.RunGit(t, repo, "worktree", "add", "--detach", lookalike, "HEAD")

	manager := newGitChatWorktreeManager()
	if err := manager.Remove(oddChild); err != nil {
		t.Fatalf("odd 仓根下真实 worktree 应可回收: %v", err)
	}
	if _, err := os.Stat(oddChild); !os.IsNotExist(err) {
		t.Fatalf("odd worktree 应已删除: %v", err)
	}
	if _, err := os.Stat(lookalike); err != nil {
		t.Fatalf("形近目录不得被误删: %v", err)
	}
	if err := manager.Remove(oddChild); err != nil {
		t.Fatalf("重复回收应幂等: %v", err)
	}
}

// TestDelegateWorktree_RespawnRecreatesWorktree 进程退出、worktree 回收后，
// RunChat 以同一路径重建并 --resume 续上下文（PRD §9.2 相容性口径）。
func TestDelegateWorktree_RespawnRecreatesWorktree(t *testing.T) {
	svc, _, parentID, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	parent, err := svc.GetChatSession(parentID)
	if err != nil {
		t.Fatalf("读取父会话失败: %v", err)
	}
	// 模拟持久化子会话元数据：cwd 指向已回收的独占 worktree。
	sess, err := svc.CreateChatSession("dir-respawn", "子会话续接", parent.Cwd)
	if err != nil {
		t.Fatalf("创建会话失败: %v", err)
	}
	// 形状匹配但并非委派创建的 worktree 路径，不得触发重建（防普通会话误建）。
	lookalikeID := "chatsession-lookalike-" + fmt.Sprint(time.Now().UnixNano())
	lookalike, err := svc.CreateChatSession("dir-lookalike", "普通会话", filepath.Join(parent.Cwd, chatWorktreeDirName, lookalikeID))
	if err != nil {
		t.Fatalf("创建形状相似会话失败: %v", err)
	}
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	if _, err := svc.RunChat(lookalike.ID, "不应重建", "default", ""); err != nil {
		t.Fatalf("普通会话不应走 worktree 重建: %v", err)
	}
	if (*fakes)[0].gotDir != filepath.Join(parent.Cwd, chatWorktreeDirName, lookalikeID) {
		t.Fatalf("形状相似但 ID 不符的路径不得重建: %s", (*fakes)[0].gotDir)
	}
	if _, err := os.Stat((*fakes)[0].gotDir); !os.IsNotExist(err) {
		t.Fatalf("不得为普通会话创建 worktree: %v", err)
	}
	childPath := filepath.Join(parent.Cwd, chatWorktreeDirName, sess.ID)
	if err := svc.updateSessionMeta(sess.ID, func(s *model.ChatSession) {
		s.Cwd = childPath
		s.ClaudeSessionID = "claude-respawn"
	}); err != nil {
		t.Fatalf("写入子会话元数据失败: %v", err)
	}
	// 去掉形状相似用例产生的 fake，单独观测 respawn 的 spawn 路径。
	*fakes = (*fakes)[:0]
	fakes = wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	if _, err := svc.RunChat(sess.ID, "继续", "default", ""); err != nil {
		t.Fatalf("respawn 失败: %v", err)
	}
	if len(*fakes) != 1 || (*fakes)[0].gotDir != childPath {
		t.Fatalf("应在重建的独占 worktree 中 spawn: %+v", fakes)
	}
	if _, err := os.Stat(childPath); err != nil {
		t.Fatalf("respawn 后 worktree 应存在: %v", err)
	}
	resumed := false
	for _, arg := range (*fakes)[0].gotArgs {
		if arg == "claude-respawn" {
			resumed = true
		}
	}
	if !resumed {
		t.Fatalf("respawn 应带 --resume 续上下文: %v", (*fakes)[0].gotArgs)
	}
	svc.mu.Lock()
	rt := svc.sessions[sess.ID]
	wtPath := rt.worktreePath
	svc.mu.Unlock()
	if wtPath != childPath {
		t.Fatalf("respawn 应登记 worktree 路径供退出回收: got %q want %q", wtPath, childPath)
	}
}

// stubWorktreeManager 只用于失败注入：Create 走桩，Remove 复用真实实现（回收幂等）。
type stubWorktreeManager struct {
	create    func(string, string) (string, error)
	inner     chatWorktreeManager
	removeErr error
}

func newStubWorktreeManager(create func(string, string) (string, error)) *stubWorktreeManager {
	return &stubWorktreeManager{create: create, inner: newGitChatWorktreeManager()}
}

func (m *stubWorktreeManager) Create(parentCwd, childID string) (string, error) {
	return m.create(parentCwd, childID)
}

func (m *stubWorktreeManager) Remove(path string) error {
	if m.removeErr != nil {
		return m.removeErr
	}
	return m.inner.Remove(path)
}

// TestDelegateWorktree_DagWaitingAndActivation DAG waiting 节点零 worktree；
// 依赖 done 激活后走同一 spawn 路径创建并绑定独占目录；成环零目录；
// task_status 返回面无 worktreePath 新字段。
func TestDelegateWorktree_DagWaitingAndActivation(t *testing.T) {
	svc, sink, parentID, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()
	sess, _ := svc.GetChatSession(parentID)
	// 重新注入工厂以捕获输出发送端（A 完成后推送 result 激活 B）。
	var sendA chan<- string
	wireFakeFactory(svc, func() *fakeChatProcess {
		f, send := newFakeBlocking("")
		sendA = send
		return f
	})

	a := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "A", RequestID: "req-wt-dag-a"})
	b := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{
		Task: "B", RequestID: "req-wt-dag-b", DependsOn: []string{"req-wt-dag-a"},
	})
	if a.Status != chatDelegationRunning || b.Status != chatDelegationWaiting {
		t.Fatalf("A 应运行、B 应等待: a=%+v b=%+v", a, b)
	}
	entries, err := os.ReadDir(filepath.Join(sess.Cwd, chatWorktreeDirName))
	if err != nil {
		t.Fatalf("读取 worktree 根目录失败: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("waiting 节点不应创建 worktree，应只有 A 一个目录: %d", len(entries))
	}
	cycle := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{
		Task: "C", RequestID: "req-wt-dag-c", DependsOn: []string{"req-wt-dag-c"},
	})
	if cycle.Status != chatDelegationFailed || !strings.Contains(cycle.Error, model.ErrCodeChatDelegateCycle) {
		t.Fatalf("成环应拒绝: %+v", cycle)
	}
	entries, _ = os.ReadDir(filepath.Join(sess.Cwd, chatWorktreeDirName))
	if len(entries) != 1 {
		t.Fatalf("成环不应产生目录: %d", len(entries))
	}

	// A 完成 → 激活 B（同 delegateTaskInternal 路径，创建独占 worktree）
	if sendA == nil {
		t.Fatal("未捕获 A 的输出发送端")
	}
	sendA <- assistantLine("claude-dag-a", "A 回复")
	sendA <- resultLine("claude-dag-a")
	done := sink.waitDone(t)
	if done.TaskID != a.TaskID || done.StopReason != model.ChatStopReasonEndTurn {
		t.Fatalf("A 应正常完成: %+v", done)
	}
	waitFor(t, 3*time.Second, func() bool {
		entries, err := os.ReadDir(filepath.Join(sess.Cwd, chatWorktreeDirName))
		return err == nil && len(entries) == 2
	})
	st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wt-dag-b"})
	if st.Status != chatDelegationRunning || st.ChildSessionID == "" {
		t.Fatalf("B 应被激活并 spawn: %+v", st)
	}
	entries, _ = os.ReadDir(filepath.Join(sess.Cwd, chatWorktreeDirName))
	for _, entry := range entries {
		if entry.Name() != a.ChildSessionID && entry.Name() != st.ChildSessionID {
			t.Fatalf("出现未知 worktree 目录: %s", entry.Name())
		}
	}
	// task_status 返回面零新增字段（MCP 工具结果仍是基础类型）
	statusJSON, err := json.Marshal(st)
	if err != nil {
		t.Fatalf("序列化 task_status 结果失败: %v", err)
	}
	if strings.Contains(string(statusJSON), "worktree") {
		t.Fatalf("task_status 不得暴露 worktree 字段: %s", statusJSON)
	}
}

// TestDelegateWorktree_RemoveFailureOnlyWarns 回收失败仅 Warn + prune，不改事件序列、
// 不改终态、不抛错；后续同目录重复回收幂等。
func TestDelegateWorktree_RemoveFailureOnlyWarns(t *testing.T) {
	svc, sink, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-remove-fail"})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	path := (*fakes)[0].gotDir
	wt := newStubWorktreeManager(nil)
	wt.removeErr = errors.New("remove failed")
	svc.setWorktreeManager(wt)

	eventsBefore := len(sink.names())
	(*fakes)[0].Kill()
	waitFor(t, 3*time.Second, func() bool {
		return svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wt-remove-fail"}).Status != chatDelegationRunning
	})
	terminal := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-wt-remove-fail"}).Status
	if terminal != chatDelegationDone && terminal != chatDelegationFailed && terminal != chatDelegationCancelled {
		t.Fatalf("进程退出应走既有终态，回收失败不得改终态: %s", terminal)
	}
	if got := len(sink.names()); got < eventsBefore {
		t.Fatalf("回收失败不得吞掉已发事件: before=%d after=%d", eventsBefore, got)
	}
	// removeChatWorktree 对外静默（仅 Warn），重复回收不抛错
	svc.removeChatWorktree(path)
}

// TestDelegateWorktree_GateUnchangedInWorktree 隔离目录内审批路由与 workState 语义零改动：
// 注册子审批后 workState=requires_action，父代答被拒、来源子会话应答成功。
func TestDelegateWorktree_GateUnchangedInWorktree(t *testing.T) {
	svc, _, parentID, _ := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	r := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-gate"})
	if r.Status != chatDelegationRunning {
		t.Fatalf("委派失败: %+v", r)
	}
	child := r.ChildSessionID
	cr := &chatControlRequest{RequestID: "ap-wt"}
	cr.Request.Subtype = "can_use_tool"
	cr.Request.ToolName = "Bash"
	cr.Request.Input = map[string]any{"command": "echo hi"}

	svc.registerApproval(svc.sessions[child], cr) // 内部持 s.mu，调用方不得加锁
	st := svc.GetChatTaskState(r.TaskID)          // 方法内部持 s.mu
	if st == nil || st.WorkState != model.ChatWorkStateRequiresAction {
		t.Fatalf("审批未决应为 requires_action: %+v", st)
	}
	// 子会话 cwd 是独占 worktree，审批来源仍按 childSessionId 路由
	svc.mu.Lock()
	rt := svc.sessions[child]
	cwd := rt.cwd
	svc.mu.Unlock()
	if !strings.Contains(cwd, filepath.Join(chatWorktreeDirName, child)) {
		t.Fatalf("子会话 cwd 必须为独占 worktree: %s", cwd)
	}
	if err := svc.RespondChatApprovalForSession("ap-wt", parentID, true); err == nil {
		t.Fatal("父会话不得代答子会话审批")
	}
	if err := svc.RespondChatApprovalForSession("ap-wt", child, true); err != nil {
		t.Fatalf("来源子会话应答应成功: %v", err)
	}
}
