package service

// ACP P2 阶段四 Q1：委派子会话的独立 worktree 工作目录。
//
// 边界（对齐任务 12-13-acp-p2-q1-worktree PRD 第 9 节）：
//   - 每个子会话在 spawn 前创建一个基于父仓 HEAD 的 detached worktree，目录固定为
//     <父仓根>/.worktree/<childSessionId>，经父仓 git info/exclude 本地忽略
//     （普通仓为 .git/info/exclude，linked worktree 父仓经 commondir 定位
//     common dir 的 info/exclude）；
//   - 生命周期绑定子会话进程：spawn 失败回滚、进程退出（含 Kill/CloseAll 后的
//     pump 收尾）幂等回收；轮次取消只 interrupt 轮次，不回收目录；
//   - 创建失败明确报错（三个专属错误码），不静默降级为父子共享工作树；
//   - 不新增事件前缀、工作态、App 方法、model 导出字段与配置开关；目录路径只进
//     日志与工具结果错误文本。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"workbench/model"
	"workbench/util"
)

const (
	chatWorktreeDirName     = ".worktree"
	chatWorktreeExcludeLine = ".worktree/"
)

// chatWorktreeManager worktree 生命周期抽象。生产实现 gitChatWorktreeManager，
// 测试注入 fake（对齐 processFactory 的注入纪律，fake 仅造精确 childID 目录，
// 不引入共享树降级分支）。Create 返回的目录恒为该子会话独占。
type chatWorktreeManager interface {
	// Create 以父会话 cwd 所属 git 仓的 HEAD 创建 detached worktree，返回绝对路径。
	Create(parentCwd, childID string) (string, error)
	// Remove 幂等回收；已不存在按成功处理，真失败返回带错误码的 AppError。
	Remove(path string) error
}

// gitChatWorktreeManager 生产实现：全部 git 调用走 util.GitCommand（30s 超时），
// 不自造 git 命令封装；删除只经 git worktree remove --force，绝不 os.RemoveAll。
type gitChatWorktreeManager struct {
	git *util.GitCommand
}

func newGitChatWorktreeManager() chatWorktreeManager {
	return &gitChatWorktreeManager{git: util.NewGitCommand()}
}

// Create 创建子会话 worktree。三步顺序不可换：解析仓根 → 幂等追加 exclude →
// git worktree add。任一步失败都返回 AppError，调用方不 spawn、不发事件。
func (m *gitChatWorktreeManager) Create(parentCwd, childID string) (string, error) {
	if strings.TrimSpace(parentCwd) == "" {
		return "", model.NewAppError(model.ErrCodeChatWorktreeNotGitRepo,
			"父会话工作目录为空，无法创建子会话 worktree")
	}
	if childID == "" || filepath.Base(childID) != childID || strings.ContainsAny(childID, `/\\`) {
		return "", model.NewAppError(model.ErrCodeChatWorktreeCreateFailed,
			"子会话 ID 含路径分隔符，拒绝创建 worktree")
	}

	rootOut, err := m.git.Execute(parentCwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", model.WrapAppError(model.ErrCodeChatWorktreeNotGitRepo,
			"父会话工作目录不是 Git 仓库，无法创建子会话 worktree", err)
	}
	root := filepath.Clean(strings.TrimSpace(rootOut))
	if root == "" || !filepath.IsAbs(root) {
		return "", model.NewAppError(model.ErrCodeChatWorktreeNotGitRepo,
			"无法解析父会话 Git 仓库根目录，拒绝创建子会话 worktree")
	}

	excludePath, err := gitInfoExcludePath(root)
	if err != nil {
		return "", model.WrapAppError(model.ErrCodeChatWorktreeCreateFailed,
			"定位父仓 exclude 文件失败", err)
	}
	if err := appendChatWorktreeExclude(excludePath); err != nil {
		return "", model.WrapAppError(model.ErrCodeChatWorktreeCreateFailed,
			"写入父仓 exclude 忽略规则失败", err)
	}

	path := filepath.Join(root, chatWorktreeDirName, childID)
	if _, err := m.git.Execute(root, "worktree", "add", "--detach", path, "HEAD"); err != nil {
		return "", model.WrapAppError(model.ErrCodeChatWorktreeCreateFailed,
			fmt.Sprintf("创建子会话 worktree 失败（目录 %s）", path), err)
	}
	Logger().Info("chat delegate worktree created", "path", path, "parentRoot", root, "child", childID)
	return path, nil
}

// chatWorktreeRespawnRoot 识别子会话 respawn：会话 cwd 形如
// <父仓根>/.worktree/<sessionID> 时返回父仓根，其余返回空串。仅凭路径形状判定，
// 进程重启后内存投影丢失也能重建同一独占 worktree（不复制父未提交改动）。
func chatWorktreeRespawnRoot(cwd, sessionID string) string {
	if cwd == "" || sessionID == "" {
		return ""
	}
	clean := filepath.Clean(cwd)
	if filepath.Base(clean) != sessionID {
		return ""
	}
	parent := filepath.Dir(clean)
	if filepath.Base(parent) != chatWorktreeDirName {
		return ""
	}
	return filepath.Dir(parent)
}

// gitInfoExcludePath 定位 exclude 文件：普通仓取 <root>/.git/info/exclude；
// worktree/submodule 的 .git 是文件时按 "gitdir: <path>" 重定向解析（相对路径
// 以仓根为基准，与 service.resolveGitConfigPath 既有口径一致）；linked worktree
// 的私有 gitdir 带 commondir 指针（git 只读 common dir 的 info/exclude，不读
// 私有 gitdir），经 chatGitCommonDir 定位 common dir；submodule 的 gitdir 即
// 自身 common（无 commondir 文件），回落 gitdir 直定位。
func gitInfoExcludePath(root string) (string, error) {
	dotGit := filepath.Join(root, ".git")
	fi, err := os.Stat(dotGit)
	if err != nil {
		return "", err
	}
	if fi.IsDir() {
		return filepath.Join(dotGit, "info", "exclude"), nil
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", fmt.Errorf(".git 文件内容不是 gitdir 重定向: %s", dotGit)
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if gitdir == "" {
		return "", fmt.Errorf(".git 文件 gitdir 重定向为空: %s", dotGit)
	}
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(root, gitdir)
	}
	gitdir = filepath.Clean(gitdir)
	if commonDir := chatGitCommonDir(gitdir); commonDir != "" {
		return filepath.Join(commonDir, "info", "exclude"), nil
	}
	return filepath.Join(gitdir, "info", "exclude"), nil
}

// chatGitCommonDir 读取 linked worktree 私有 gitdir 的 commondir 指针文件，返回
// common dir 绝对路径（内容可为绝对或相对路径，相对路径以该 gitdir 为基准解析）。
// 文件不存在（submodule 的 gitdir 即自身 common）或不可读/内容为空时返回空串，
// 调用方回落 gitdir 直定位。
func chatGitCommonDir(gitdir string) string {
	data, err := os.ReadFile(filepath.Join(gitdir, "commondir"))
	if err != nil {
		return ""
	}
	common := strings.TrimSpace(string(data))
	if common == "" {
		return ""
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitdir, common)
	}
	return filepath.Clean(common)
}

// appendChatWorktreeExclude 幂等追加一行本地忽略规则：只改 .git/info/exclude，
// 不新增/不修改父工作树 .gitignore（不改任何被跟踪文件）。调用方保证串行
// （delegate 路径持 s.mu），此处仍逐行精确匹配避免重复行累积。
func appendChatWorktreeExclude(excludePath string) error {
	existing, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, line := range strings.Split(string(existing), "\n") {
		if strings.TrimSpace(line) == chatWorktreeExcludeLine {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(excludePath), 0o755); err != nil {
		return err
	}
	data := append([]byte(nil), existing...)
	if len(data) > 0 && data[len(data)-1] != '\n' {
		data = append(data, '\n')
	}
	data = append(data, []byte(chatWorktreeExcludeLine+"\n")...)
	return os.WriteFile(excludePath, data, 0o644)
}

// removeChatWorktree 统一回收出口：任何失败仅 Warn（错误文本已含专属错误码），
// 不发事件、不改 workState/stopReason、不改幂等表终态。重复回收由 manager 幂等。
func (s *ChatService) removeChatWorktree(path string) {
	if path == "" || s.worktreeManager == nil {
		return
	}
	if err := s.worktreeManager.Remove(path); err != nil {
		Logger().Warn("chat delegate worktree cleanup failed", "path", path, "err", err)
	}
}

// Remove 幂等回收 worktree。path 形如 <仓根>/.worktree/<childID>，仓根由两级
// 父目录还原；只在精确路径上执行 git worktree remove --force。失败时尝试
// git worktree prune 兜底并告警，错误仅走日志，不改事件与终态。
func (m *gitChatWorktreeManager) Remove(path string) error {
	if path == "" {
		return nil
	}
	// 仓根由 Create 阶段解析得出，不靠 path 的父目录回溯（worktree 根目录名含
	// ".worktree" 子串的路径会令 filepath.Dir(filepath.Dir(path)) 指向错误仓根）。
	root, err := gitWorktreeRepoRoot(path)
	if err != nil {
		if os.IsNotExist(err) {
			// 已回收目录无 .git 文件，幂等成功，不触发 prune / 级联删除。
			Logger().Warn("chat delegate worktree already removed", "path", path)
			return nil
		}
		return model.WrapAppError(model.ErrCodeChatWorktreeRemoveFailed,
			fmt.Sprintf("定位要回收的 worktree 所属仓库失败（目录 %s）", path), err)
	}
	if _, err := m.git.Execute(root, "worktree", "remove", "--force", path); err != nil {
		if _, statErr := os.Stat(path); os.IsNotExist(statErr) {
			Logger().Warn("chat delegate worktree already removed", "path", path)
			return nil
		}
		if _, pruneErr := m.git.Execute(root, "worktree", "prune"); pruneErr != nil {
			Logger().Warn("chat delegate worktree prune failed", "path", path, "err", pruneErr)
		}
		return model.WrapAppError(model.ErrCodeChatWorktreeRemoveFailed,
			fmt.Sprintf("回收子会话 worktree 失败（目录 %s），已尝试 prune 兜底", path), err)
	}
	Logger().Info("chat delegate worktree removed", "path", path)
	return nil
}

// gitWorktreeRepoRoot 从 worktree 目录读取自身 .git 文件的 gitdir 重定向，
// 再向上一级取得共用仓根。仅用于回收时定位仓库；不解析则以 Create 记录的仓根为准。
func gitWorktreeRepoRoot(worktreePath string) (string, error) {
	gitFile := filepath.Join(worktreePath, ".git")
	data, err := os.ReadFile(gitFile)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir:") {
		return "", fmt.Errorf(".git 文件内容不是 gitdir 重定向: %s", gitFile)
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(worktreePath, gitdir)
	}
	// detached worktree 的 gitdir 形如 <root>/.git/worktrees/<name>，其上三级为共用仓根。
	root := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Clean(gitdir))))
	if root == "" {
		return "", fmt.Errorf("无法从 gitdir 定位仓根: %s", gitdir)
	}
	return root, nil
}
