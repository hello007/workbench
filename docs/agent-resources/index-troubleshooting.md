# 排障库索引

> 已验证的报错解法，一文件一条。构建/测试报错时，先在本索引定位条目，再打开对应文件。
> **现状说明**：初始为空库，日常开发中遇到的典型构建报错、环境坑点与已验证解法应及时沉淀至此，避免重复排查。
> 所有条目位于 `docs/agent-resources/troubleshooting/` 目录。
> 新建条目：复制 `_模板.md`，命名为 `TS-NNN-<简短描述>.md`，并在下表登记。

## 构建与环境
 
| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|
| `docs/agent-resources/troubleshooting/TS-002-claude-integration-test-env.md` | claude 集成测试 Not logged in / settings.json env 未注入 / 会话内 spawn 宿主 CLAUDE_CODE_* 污染 / 401 not authorized / ANTHROPIC_AUTH_TOKEN | 已审核 | 2027-05-24 |

## 测试与 CI

| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|
| `docs/agent-resources/troubleshooting/TS-004-windows-ci-83-shortname-path-assert.md` | Windows CI 路径断言失败 / 8.3 短名 RUNNER~1 / t.TempDir 短名 git 长名 / 本地绿仅 CI Windows 挂 / EvalSymlinks 归一 | 已审核 | 2027-06-15 |
| `docs/agent-resources/troubleshooting/TS-005-linux-enotdir-not-isnotexist.md` | 降级测试仅 Linux CI 失败 / 父路径是文件 open 报 not a directory / os.IsNotExist 不认 ENOTDIR / ERROR_PATH_NOT_FOUND 平台差 / errors.Is syscall.ENOTDIR 归一 | 已审核 | 2027-06-15 |

## 代码质量门禁

| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|

*暂无条目*

## Git 与提交

| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|
| `docs/agent-resources/troubleshooting/TS-003-aof-migrate-slug-dedup-starts-at-2.md` | aof migrate 撞名序号 -2 起步 / 重复迁移假副本 / archive 归档目标已存在 / tasks/ 孤儿目录 | 已审核 | 2027-06-14 |

## 依赖与打包

| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|

*暂无条目*

## 运行时故障

| 文档 | 关键字 | 审核状态 | 到期日 |
|------|--------|----------|--------|
| `docs/agent-resources/troubleshooting/TS-001-webview2-blank-freeze.md` | 白屏假死 / 长运行前端猝死 / taskkill 恢复 | 已审核 | 2027-05-13 |

## 审核规则

- 每条排障条目有独立的审核周期（默认 6 个月），到期后需重新验证解法是否仍然有效
- 永久解法实施后（如修复了根因、升级了版本），直接删除对应条目
- agent 在加载索引时如发现过期条目，应提醒处理
