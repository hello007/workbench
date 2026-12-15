# Windows CI 路径断言因 8.3 短名失败（本地永不可复现）

| 项 | 值 |
|----|----|
| 分类 | 测试与 CI |
| 创建时间 | 2026-12-15 |

## 现象

`TestDelegateWorktree_ParentIsLinkedWorktree` 在 GitHub Actions `test-windows` job 确定性失败，报「子 cwd 应为 …：got `C:\Users\runneradmin\AppData\...` want `C:\Users\RUNNER~1\AppData\...`」。本地 Windows 全绿，无法复现；其他平台的同名测试也绿。

## 原因

Windows CI runner 的用户 profile 目录被分配 **8.3 短名**（`runneradmin` 12 字符 > 8，短名 `RUNNER~1`），`TMP` 环境变量指向短名形态 → `t.TempDir()`（`os.MkdirTemp` 继承 TMP）返回 `C:\Users\RUNNER~1\...`；而 git 输出（`git rev-parse --show-toplevel`、worktree 的 `.git` 指针文件内容）恒为**规范长名** `C:\Users\runneradmin\...`。测试里 `want = filepath.Join(t.TempDir(), ...)`（短名）与 `got`（经 git 解析，长名）裸字符串比对必不等。

本机开发用户名 ≤ 8 字符（如 `liuyang`）时无 8.3 短名，该类失败**本地任何形态都不可复现**——「本地绿 + 仅 CI Windows 挂」是该缺陷的指纹。

## 解法

路径等值断言前双源归一：`filepath.EvalSymlinks`（Windows 上展开 8.3 段并统一为实际存储形态大小写；两侧路径均为已存在目录）+ `strings.EqualFold` 双保险（NTFS 路径不分大小写；Linux 上归一后字面相等，EqualFold 无害）。归一失败（理论不达）回退原值。

先例：`service/chat_worktree_test.go` 的 `normalizeTestPath` + `assertSamePath`（三处路径等值断言统一走该归一）。

## 验证

- 本地：`go test ./service/ -run TestDelegateWorktree -count=1` 全绿（12 用例）。
- CI：`test-windows` job「后端单元测试」步骤转绿。
- 排查指纹：失败输出 `got` 与 `want` 仅用户名段不同且 `want` 段形如 `RUNNER~1`/`xxx~1` 即命中本条。
