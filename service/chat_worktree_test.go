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
	"strconv"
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

// normalizeTestPath 消除 8.3 短名与大小写形态差异的路径归一（测试专用，
// 不导出）。Windows CI 的 TMP 环境变量带 8.3 短名（如 C:\Users\RUNNER~1\...），
// t.TempDir() 继承该形态，而 git 输出（rev-parse、gitdir 指针内容）恒为规范
// 长名，裸字符串等值比对必不等；本机用户名 ≤8 字符无短名，仅 runner 机器可
// 复现。两侧路径均为已存在目录，filepath.EvalSymlinks 在 Windows 展开 8.3 段
// 并按实际存储形态统一大小写；归一失败（理论不达）回退原值，配合
// strings.EqualFold 双保险（NTFS 路径不分大小写，Linux 归一后字面相等）。
func normalizeTestPath(t *testing.T, path string) string {
	t.Helper()
	if normalized, err := filepath.EvalSymlinks(path); err == nil {
		return normalized
	}
	return path
}

// assertSamePath 断言两路径指向同一目录（8.3 短名/大小写无关）。
func assertSamePath(t *testing.T, got, want string) {
	t.Helper()
	if !strings.EqualFold(normalizeTestPath(t, got), normalizeTestPath(t, want)) {
		t.Fatalf("路径应一致: got %s want %s", got, want)
	}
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
	if !strings.EqualFold(normalizeTestPath(t, worktreePath), normalizeTestPath(t, wantPath)) {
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
	if wantLookalike := filepath.Join(parent.Cwd, chatWorktreeDirName, lookalikeID); !strings.EqualFold(normalizeTestPath(t, (*fakes)[0].gotDir), normalizeTestPath(t, wantLookalike)) {
		t.Fatalf("形状相似但 ID 不符的路径不得重建: got %q want %q", (*fakes)[0].gotDir, wantLookalike)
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
	if len(*fakes) != 1 || !strings.EqualFold(normalizeTestPath(t, (*fakes)[0].gotDir), normalizeTestPath(t, childPath)) {
		t.Fatalf("应在重建的独占 worktree 中 spawn: got %q want %q", (*fakes)[0].gotDir, childPath)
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
	if !strings.EqualFold(normalizeTestPath(t, wtPath), normalizeTestPath(t, childPath)) {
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

// TestDelegateWorktree_ParentIsLinkedWorktree 父会话 cwd 为 linked worktree（.git 为
// 文件）时的 exclude 写入路径与忽略生效性验证（PRD §8.3 C1，验收任务 DEF-1 修复）。
// git（实测 2.41.0.windows.3）对 linked worktree 只读 common dir 的 info/exclude，
// 不读私有 gitdir——gitInfoExcludePath 经 <gitdir>/commondir 指针定位 common dir
// （<主仓>.git/info/exclude）写入规则，忽略全场景生效。
func TestDelegateWorktree_ParentIsLinkedWorktree(t *testing.T) {
	// 主仓：确保 HEAD 存在（worktree add --detach 需要）
	repo := testutil.InitTempRepo(t)
	testutil.WriteFile(t, filepath.Join(repo, "base.txt"), "baseline\n")
	testutil.RunGit(t, repo, "add", "base.txt")
	testutil.RunGit(t, repo, "commit", "-m", "baseline")
	// linked worktree 作为父会话 cwd：.git 为文件，指向主仓私有 gitdir
	wt1 := filepath.Join(t.TempDir(), "wt1")
	testutil.RunGit(t, repo, "worktree", "add", "--detach", wt1, "HEAD")

	svc, _ := newChatSvcForTest(t)
	svc.setWorktreeManager(newGitChatWorktreeManager())
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	defer svc.CloseAll()
	sess, err := svc.CreateChatSession("dir", "父会话（linked worktree）", wt1)
	if err != nil {
		t.Fatalf("创建父会话失败: %v", err)
	}

	r := svc.delegateTask(context.Background(), sess.ID, ChatDelegateTaskParams{Task: "任务", RequestID: "req-wt-parent-linked"})
	if r.Status != chatDelegationRunning || r.ChildSessionID == "" {
		t.Fatalf("委派应成功: %+v", r)
	}

	// 断言①：root 解析以父会话 cwd=wt1（git rev-parse --show-toplevel）为基准，
	// 子 worktree 目录为 <wt1根>/.worktree/<childID>
	worktreePath := (*fakes)[0].gotDir
	wantPath := filepath.Join(wt1, chatWorktreeDirName, r.ChildSessionID)
	if !strings.EqualFold(normalizeTestPath(t, worktreePath), normalizeTestPath(t, wantPath)) {
		t.Fatalf("子 cwd 应为 <父worktree根>/.worktree/<childID>: got %s want %s", worktreePath, wantPath)
	}
	if _, err := os.Stat(worktreePath); err != nil {
		t.Fatalf("子 worktree 目录不存在: %v", err)
	}

	// 断言②：exclude 写入位置 = common dir（linked worktree 经 <gitdir>/commondir
	// 指针定位）：gitInfoExcludePath 精确等于 <主仓>.git/info/exclude，且含
	// .worktree/ 行；私有 gitdir exclude（<主仓>.git/worktrees/wt1/info/exclude）
	// 不再是落点。
	excludePath, err := gitInfoExcludePath(wt1)
	if err != nil {
		t.Fatalf("定位 wt1 exclude 失败: %v", err)
	}
	wantExclude := filepath.Join(repo, ".git", "info", "exclude")
	if !strings.EqualFold(normalizeTestPath(t, excludePath), normalizeTestPath(t, wantExclude)) {
		t.Fatalf("exclude 应经 commondir 定位到主仓 common dir: got %s want %s", excludePath, wantExclude)
	}
	exclude := readTestFile(t, excludePath)
	if !strings.Contains(exclude, chatWorktreeExcludeLine) {
		t.Fatalf("common dir exclude 未含本地忽略规则: %s", exclude)
	}
	privateExclude := filepath.Join(repo, ".git", "worktrees", "wt1", "info", "exclude")
	if data, perr := os.ReadFile(privateExclude); perr == nil && strings.Contains(string(data), chatWorktreeExcludeLine) {
		t.Fatalf("忽略规则不得写入私有 gitdir exclude: %s", data)
	}

	// 断言③（修复验证核心）：common dir 的 info/exclude 对 linked worktree 生效，
	// 父 worktree 的 git status 不显示 .worktree/（修复前实测含 `?? .worktree/`，
	// 忽略失效）。若 git 未来改为读取私有 gitdir exclude，本断言失败提示回改
	// （届时 common dir 定位仍兼容，仅冗余）。
	status := worktreeGitOutput(t, wt1, "status", "--porcelain")
	if strings.Contains(status, chatWorktreeDirName) {
		t.Fatalf("父 worktree git status 不应显示 .worktree/（common dir exclude 应生效）: %s", status)
	}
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

// TestDelegateWorktree_GrandchildCwd R1（DEF-6 修复验证）：子会话已落索引
// （Cwd=独占 worktree 随 sessions.json 持久化）时，子会话内委派孙代 cwd 经
// GetChatSession(子) 正确解析、孙代独占 worktree 创建成功——修复前子会话不落
// 索引导致孙代 cwd 空、worktreeManager.Create 报 E_CHAT_WORKTREE_NOT_GIT_REPO。
// 父仓刻意用短名临时目录（os.MkdirTemp + Cleanup 删树，非 t.TempDir()）：本用例
// 真实构造「嵌套 worktree 内再嵌套」三层 git 链，Windows git 对超长路径报
// fatal: '$GIT_DIR' too big（TestXxx TempDir 前缀随用例名变长，临界越限偶发），
// 短前缀把路径拉离该 git 自身限制——被验证对象是 cwd 解析与索引落盘，不是
// git 的路径上限。
func TestDelegateWorktree_GrandchildCwd(t *testing.T) {
	repo, err := os.MkdirTemp("", "wtgc-")
	if err != nil {
		t.Fatalf("创建短路径临时仓失败: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(repo) })
	testutil.RunGit(t, repo, "init")
	testutil.RunGit(t, repo, "config", "user.email", "test@test.com")
	testutil.RunGit(t, repo, "config", "user.name", "test")
	testutil.WriteFile(t, filepath.Join(repo, "base.txt"), "baseline\n")
	testutil.RunGit(t, repo, "add", "base.txt")
	testutil.RunGit(t, repo, "commit", "-m", "baseline")

	svc, _ := newChatSvcForTest(t)
	svc.setWorktreeManager(newGitChatWorktreeManager())
	fakes := wireFakeFactory(svc, func() *fakeChatProcess {
		f, _ := newFakeBlocking("")
		return f
	})
	defer svc.CloseAll()
	parent, err := svc.CreateChatSession("dir", "父会话", repo)
	if err != nil {
		t.Fatalf("创建父会话失败: %v", err)
	}

	child := svc.delegateTask(context.Background(), parent.ID, ChatDelegateTaskParams{
		Task: "子任务", RequestID: "req-r1-child",
	})
	if child.Status != chatDelegationRunning || child.ChildSessionID == "" {
		t.Fatalf("子委派应成功: %+v", child)
	}
	// 子会话已落索引：GetChatSession(子) 可读，ParentID/Cwd 形态正确。
	childSess, err := svc.GetChatSession(child.ChildSessionID)
	if err != nil {
		t.Fatalf("子会话应已落索引可读: %v", err)
	}
	if childSess.ParentID != parent.ID {
		t.Fatalf("子会话 parentId 应为父会话 id: got %q want %q", childSess.ParentID, parent.ID)
	}
	childWt := (*fakes)[0].gotDir
	if !strings.EqualFold(normalizeTestPath(t, childSess.Cwd), normalizeTestPath(t, childWt)) {
		t.Fatalf("子会话索引 Cwd 应为独占 worktree: got %q want %q", childSess.Cwd, childWt)
	}

	// 真实链路同构：子会话进程内 MCP 再委派（chatSessionID=子 id）走同一
	// delegateTask 路径；孙代独占 worktree 建在子 worktree 内（真实 git 嵌套）。
	gc := svc.delegateTask(context.Background(), child.ChildSessionID, ChatDelegateTaskParams{
		Task: "孙代任务", RequestID: "req-r1-grandchild",
	})
	if gc.Status != chatDelegationRunning || gc.ChildSessionID == "" {
		t.Fatalf("孙代委派应成功（修复前 cwd 空报 E_CHAT_WORKTREE_NOT_GIT_REPO）: %+v", gc)
	}
	gcWt := (*fakes)[1].gotDir
	wantGcWt := filepath.Join(childWt, chatWorktreeDirName, gc.ChildSessionID)
	if !strings.EqualFold(normalizeTestPath(t, gcWt), normalizeTestPath(t, wantGcWt)) {
		t.Fatalf("孙代 cwd 应为子 worktree 内独占目录: got %q want %q", gcWt, wantGcWt)
	}
	if _, err := os.Stat(gcWt); err != nil {
		t.Fatalf("孙代 worktree 应已创建: %v", err)
	}
	// 孙代条目同样落索引：ParentID=子 id，三层链（父→子→孙）全部可读。
	gcSess, err := svc.GetChatSession(gc.ChildSessionID)
	if err != nil {
		t.Fatalf("孙代应已落索引可读: %v", err)
	}
	if gcSess.ParentID != child.ChildSessionID {
		t.Fatalf("孙代 parentId 应为子会话 id: got %q want %q", gcSess.ParentID, child.ChildSessionID)
	}
}

// TestDeleteChatSession_CascadeKillsChildSessions 父会话删除级联回收（DEF-4）：
// 删除父会话后，直接子会话与孙代子会话进程全部被 Kill（防在途子会话成孤儿），
// 子/孙 worktree 经既有 pump 收尾链（sessionProcessExit → removeChatWorktree）
// 同步回收，subagents 投影与注册表零残留，父进程照旧被 Kill。
func TestDeleteChatSession_CascadeKillsChildSessions(t *testing.T) {
	svc, _, parentID, fakes := newWorktreeTestSvc(t)
	defer svc.CloseAll()

	// 父进程：先跑一轮使父会话持常驻进程（fake 阻塞流长驻不退出）
	if _, err := svc.RunChat(parentID, "父轮", "default", ""); err != nil {
		t.Fatalf("父会话 RunChat: %v", err)
	}
	// 在途直接子会话 B：已 spawn、独占 worktree 已建
	b := svc.delegateTask(context.Background(), parentID, ChatDelegateTaskParams{Task: "子任务", RequestID: "req-del-child"})
	if b.Status != chatDelegationRunning || b.ChildSessionID == "" {
		t.Fatalf("子会话委派应成功: %+v", b)
	}
	parentFake, childFake := (*fakes)[0], (*fakes)[1]
	svc.mu.Lock()
	childRt := svc.sessions[b.ChildSessionID]
	if childRt == nil || childRt.worktreePath == "" {
		svc.mu.Unlock()
		t.Fatal("子会话运行时应已注册且绑定 worktree")
	}
	childWt := childRt.worktreePath
	svc.mu.Unlock()
	if _, err := os.Stat(childWt); err != nil {
		t.Fatalf("子 worktree 应已创建: %v", err)
	}

	// 孙代 C：真实链路经子会话内 MCP 再委派；子会话不落会话索引（cwd 仅存运行时），
	// 测试直接构造 C 的运行时 + C→B 投影 + 真实嵌套 worktree（在 B worktree 内
	// git worktree add），聚焦验证删除级联沿投影闭包传递（B→C）。
	// id 用生产真实同构形态且时间戳比子 id 大 1 纳秒：真实链路孙代在子会话运行后
	// spawn，时间戳必然更大，字典序为「子先孙后」。subagentDescendantIDsLocked 按
	// 字典序（非深度逆拓扑）排序，故删除级联的真实 kill 顺序为子先孙后——子
	// worktree 先回收时嵌套孙代目录仍在场，回收成功依赖当前 git worktree remove
	// --force 连带删除嵌套目录；若未来 git 收紧导致回收失败，走既有 Warn+prune
	// 兜底（Remove 失败仅 Warn，不改事件与终态），属已登记边界。历史教训：曾用
	// chatsession-del-grandchild（字典序排在子 id 之前），使 kill 顺序恰好
	// 「孙先子后」，掩盖了该排序事实。
	prefixed, ok := strings.CutPrefix(b.ChildSessionID, "chatsession-delegate-")
	if !ok {
		t.Fatalf("子会话 id 形态异常: %s", b.ChildSessionID)
	}
	dash := strings.IndexByte(prefixed, '-')
	if dash <= 0 {
		t.Fatalf("子会话 id 缺时间戳段: %s", b.ChildSessionID)
	}
	childNano, parseErr := strconv.ParseInt(prefixed[:dash], 10, 64)
	if parseErr != nil {
		t.Fatalf("子会话 id 时间戳解析失败: %s: %v", b.ChildSessionID, parseErr)
	}
	childSeq, parseErr := strconv.ParseInt(prefixed[dash+1:], 10, 64)
	if parseErr != nil {
		t.Fatalf("子会话 id 序号解析失败: %s: %v", b.ChildSessionID, parseErr)
	}
	gcID := fmt.Sprintf("chatsession-delegate-%d-%d", childNano+1, childSeq+1)
	gcWt := filepath.Join(childWt, chatWorktreeDirName, gcID)
	testutil.RunGit(t, childWt, "worktree", "add", "--detach", gcWt, "HEAD")
	launchName, launchPrefix, resolveErr := chatCommandResolver("")
	if resolveErr != nil {
		t.Fatalf("解析启动命令失败: %v", resolveErr)
	}
	svc.mu.Lock()
	gcRt := &chatSessionRuntime{
		chatSessionID:      gcID,
		eventChatSessionID: b.ChildSessionID,
		cwd:                gcWt,
		worktreePath:       gcWt,
		lastActive:         time.Now(),
	}
	svc.sessions[gcID] = gcRt
	svc.subagents[gcID] = b.ChildSessionID
	svc.procSem <- struct{}{} // 槽位与 sessionProcessExit 的 semRelease 归还配对
	spawnErr := svc.spawnSessionProcess(gcRt, gcWt, launchName, launchPrefix)
	svc.mu.Unlock()
	if spawnErr != nil {
		t.Fatalf("孙代 fake 进程 spawn 失败: %v", spawnErr)
	}
	gcFake := (*fakes)[2]
	if !strings.EqualFold(normalizeTestPath(t, gcFake.gotDir), normalizeTestPath(t, gcWt)) {
		t.Fatalf("孙代进程应在嵌套 worktree 中启动: got %q want %q", gcFake.gotDir, gcWt)
	}

	if err := svc.DeleteChatSession(parentID); err != nil {
		t.Fatalf("DeleteChatSession: %v", err)
	}

	// 父/子/孙三进程全部被 Kill（fake 工厂可观测）
	waitFor(t, 3*time.Second, func() bool {
		parentFake.mu.Lock()
		defer parentFake.mu.Unlock()
		return parentFake.killCalled
	})
	waitFor(t, 3*time.Second, func() bool {
		childFake.mu.Lock()
		defer childFake.mu.Unlock()
		return childFake.killCalled
	})
	waitFor(t, 3*time.Second, func() bool {
		gcFake.mu.Lock()
		defer gcFake.mu.Unlock()
		return gcFake.killCalled
	})

	// 子/孙 worktree 经 pump 收尾链回收（Kill 后 sessionProcessExit → removeChatWorktree）。
	// 回收顺序为「子先孙后」（孙代 id 时间戳更大 → subagentDescendantIDsLocked 字典序
	// 在后，见上方构造注释）：子 worktree 先删时嵌套孙代目录被连带删除，孙代回收
	// 走「目录已不存在」幂等分支。本断言只判目录消失（顺序不敏感），不锁回收先后。
	waitFor(t, 3*time.Second, func() bool {
		_, err := os.Stat(childWt)
		return os.IsNotExist(err)
	})
	waitFor(t, 3*time.Second, func() bool {
		_, err := os.Stat(gcWt)
		return os.IsNotExist(err)
	})
	// 子轮次失败收尾：删除级联后子委派记录不滞留 running
	waitFor(t, 3*time.Second, func() bool {
		st := svc.taskStatus(ChatDelegateLookupParams{RequestID: "req-del-child"})
		return st.Status == chatDelegationFailed || st.Status == chatDelegationDone || st.Status == chatDelegationCancelled
	})

	// 注册表零残留、父会话索引已摘除；投影残留仅允许「幽灵条目」（父或子均已
	// 不在注册表——子轮次收尾 done 事件经 emitChatTaskEvent 出口幂等重公告属
	// 既有行为，条目惰性无害），存活会话不得残留指向已删会话的投影关系。
	svc.mu.Lock()
	liveGhostRels := 0
	for child, parent := range svc.subagents {
		if _, live := svc.sessions[child]; live {
			liveGhostRels++
		}
		if _, live := svc.sessions[parent]; live {
			liveGhostRels++
		}
	}
	_, parentAlive := svc.sessions[parentID]
	_, childAlive := svc.sessions[b.ChildSessionID]
	_, gcAlive := svc.sessions[gcID]
	svc.mu.Unlock()
	if parentAlive || childAlive || gcAlive {
		t.Fatalf("删除父会话后注册表应零残留: parent=%v child=%v grandchild=%v", parentAlive, childAlive, gcAlive)
	}
	if liveGhostRels != 0 {
		t.Fatalf("存活会话不得残留指向已删会话的投影关系: %d 条", liveGhostRels)
	}
	if _, err := svc.GetChatSession(parentID); err == nil {
		t.Fatal("父会话索引应已摘除")
	}
}
