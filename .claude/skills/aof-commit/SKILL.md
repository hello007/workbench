---
name: aof-commit
description: aof 任务提交：代码提交（排除 tasks/）与任务状态提交（--state，只含 tasks/）两笔分离。仅当用户在当前会话明确要求提交代码、提交任务状态，或收口后要求提交归档结果时使用；不得主动发起提交。
---

# /aof-commit — 提交范围分离

aof 把提交分成两笔，互不混写：

| 模式 | 命令 | 暂存范围 | 提交信息 |
| --- | --- | --- | --- |
| 代码提交（默认） | `/aof-commit` | 除 `tasks/` 外的全部改动 | `<type>(<scope>): <subject>` |
| 状态提交（手工兜底） | `/aof-commit --state [<任务id>]` | 仅 `tasks/` | `chore(task): 归档 <任务id>` |

分开的原因：`/aof-finish` 要求代码已提交，而它自身会写 `journal.md` 并移动任务目录。混在一笔提交里，`tasks/` 会在每次收口后反复变脏；分开后代码提交满足前置条件，状态提交承接归档结果。

**收口路径已自动化**：`/aof-finish` 在补写 journal 后默认调用 `task.py commit-state` 完成状态提交，只暂存本任务目录。本技能的 `--state` 模式保留为手工兜底，也用于 `--no-commit` 收口后的补提交。

## 执行流程

### 1. 确定范围

- 默认模式：除 `tasks/` 外的全部改动。
- `--state` 模式：仅 `tasks/`。
- 用户显式指定了文件或模块时，以其为准，但仍受「`--state` 不含代码、默认模式不含 `tasks/`」约束。

### 2. 生成提交信息

遵循约定式提交：`<type>(<scope>): <subject>`

- **type**：feat / fix / refactor / docs / style / test / chore / perf / revert
- **scope**：模块名，非空，无空格无括号
- **subject**：不超过 50 字符，祈使句，不以句号结尾
- `--state` 模式固定 `chore(task): 归档 <任务id>`；任务 id 缺省时取暂存变更所属任务
- 语义不明的 message 先问用户，不自行编造

### 3. 质量门禁

默认模式在暂存前执行合规检查：

```bash
python skills/scripts/compliance-check.py
```

- 仓库存在该脚本 → 退出码非 0 即中止提交，原样转述失败项；
- 仓库无 `skills/scripts/`（下游安装形态，合规脚本不随装）→ 跳过并说明「本仓库无合规检查脚本，跳过门禁」。

`--state` 模式不执行门禁：该模式只提交 `tasks/`，不涉及产品代码。

### 4. 暂存与复核

```bash
# 默认模式：精确排除任务状态目录
git add -A -- . ':(exclude)tasks'

# 状态提交：只含任务状态目录
git add -A -- tasks
```

暂存后必须复核：

```bash
git diff --cached --name-only
```

- 清单为空 → 中止，不做空提交，并说明原因；
- 清单超出该模式允许范围 → 先 `git restore --staged <路径>` 移出越界文件，再继续。

### 5. 提交

执行 `git commit -m "<message>"`。不跳过 git hook（不用 `--no-verify`）。

### 6. 报告

向用户转述：暂存清单、提交哈希与 message、本次提交所属模式；`--state` 模式额外说明对应的任务目录。

默认模式下，若当前任务状态为 `done`，报告末尾追加一行收口指向（任务非 `done` 时不输出）：

> 先 /aof-distill 沉淀知识（无可沉淀时 distill --skipped 0 --reason），再 /aof-commit 提交，导出证据包（python .aof/scripts/aof-evidence-export.py --task <任务id>，提示不阻断归档），最后 /aof-finish 收口。本次提交即该步，下一步 `/aof-finish`。

该行措辞与 `task.py` 的 `FINISH_FLOW_HINT` 逐字一致；若 `task.json` 已有 `meta.distill`，只提示 `/aof-finish`。

## 硬约束

- **禁止兜底暂存**：不得使用 `git add .` 或 `git add -A` 无边界的写法，范围一律用 pathspec 精确限定。
- **不扩大范围**：只提交当前模式允许的路径，用户未指定的改动不带入。
- **不主动触发**：仅在用户于当前会话明确要求提交时执行。进入「执行流程」第 1 步「确定范围」前先核对用户请求，无显式提交要求即停止并说明本技能不会主动发起提交；「任务已完成」「收口提示」「下一步建议」均不构成提交授权。
- **不推送**：`git push` 始终由用户手动执行。
- **暂存为空即中止**：不生成空提交。

## 不做的事

- 不修改 `task.json` 或其他任务状态文件的内容（提交不等于改状态，状态一律走 `task.py`）
- 不执行 `git push`、`rebase`、`tag`、`reset --hard`
- 不批量自动格式化修复
- 不替代 `/aof-finish`：归档动作只由 `finish` 执行

## 提交入口

本技能是仓库唯一的规范化提交入口。原 `absf-commit` 已删除，其质量门禁并入第 3 步；任何提交动作都走本技能，不再存在第二套提交流程。
