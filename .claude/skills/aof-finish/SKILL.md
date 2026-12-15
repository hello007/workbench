---
name: aof-finish
description: aof 任务收口：检查未提交改动、记录会话日志、归档 done 任务并自动提交归档结果。当任务验收通过要收尾、归档、清理已完成任务、或用户说「收口」「归档」「收尾」时使用。
---

# /aof-finish — 任务收口

把「确认代码已入库 → 写会话日志 → 归档 → 提交归档结果」做成一次动作。与 `/aof-status archive` 的区别：后者只搬目录，前者带前置检查、会话留痕与自动状态提交。

收尾顺序：`/aof-check` → `/aof-distill` → `/aof-commit` → `/aof-finish`。提示措辞以 `task.py` 的 `FINISH_FLOW_HINT` 为准：先 /aof-distill 沉淀知识（无可沉淀时 distill --skipped 0 --reason），再 /aof-commit 提交，导出证据包（python .aof/scripts/aof-evidence-export.py --task <任务id>，提示不阻断归档），最后 /aof-finish 收口。知识沉淀先于代码提交，文档与代码同一笔入库，归档后工作区不残留改动。

## 前置检查

1. 状态须为 done（`python .aof/scripts/task.py status`）；未完成的先走 `/aof-check`。
2. 本任务须已记录知识沉淀（`task.json` 的 `meta.distill`）。缺失时询问用户：
   - 用户选择先沉淀 → 提示执行 `/aof-distill`，本轮不归档；
   - 用户表示本轮确无可沉淀内容 → 提示执行 `python .aof/scripts/task.py distill --task <任务id> --skipped 0 --reason "<原因>"` 留痕，再重新收口；
   - 用户明确跳过 → 调用脚本时追加 `--skip-distill`。
3. 代码改动应已完成提交。脚本会比对 `git status` 与 implement.md「涉及文件列表」：
   - 命中清单的未提交改动 → **阻断归档**，列出文件后退出；
   - 不在清单内的改动 → 仅提示，不阻断。
4. git 不可用（未安装或非 git 仓库）时不阻断，journal 省略提交记录，后续自动提交降级跳过。
5. **补采运行指标（收口补采）**：执行 `python .aof/scripts/task.py transcript-metrics-refresh`——必须在 `task.py finish` 归档之前（归档会移动任务目录，之后再补采写的是旧路径）。送检前生成的 metrics.json 不含验收子 agent（验收在送检之后派发），补采凭 `task.json` 的 `verification.submitted_session` 定位主会话目录，枚举其 `subagents/` 补进最终快照。输出「已关闭，跳过」、降级写入（`source=unavailable`）均不阻断收口，按输出转述即可；补采后 `metrics.json` 即为该任务的最终快照。**批量收口（`--all`）时须逐任务执行**：对每个待归档任务分别跑 `transcript-metrics-refresh --task <任务id>`，命令默认只覆盖当前绑定任务。
6. **导出证据包（提示，不阻断）**：执行 `python .aof/scripts/aof-evidence-export.py --task <任务id> --json-out <路径> --md-out <路径>` 生成单任务静态审计证据包（仅 `done` 可导出，归档后仍可按 `archive/*/` 定位）。宜在归档前完成并自行存档；**跳过不影响归档**，脚本不校验、不阻断，也不改变退出码。

## 执行

```bash
python .aof/scripts/task.py finish                    # 当前绑定任务
python .aof/scripts/task.py finish --task <任务id>    # 指定任务
python .aof/scripts/task.py finish --all              # 全部 done 且未归档任务
python .aof/scripts/task.py finish --no-commit        # 归档但不自动提交状态
python .aof/scripts/task.py finish --skip-distill     # 确认跳过知识沉淀检查
```

操作者默认读 `.aof/.developer`。`--all` 采用「先全量校验、再逐条执行」，任一任务不满足条件则整体不动；`--skip-distill` 对本次全部目标任务生效。

## 归档后（必须，按顺序）

1. 脚本输出归档路径与 `journal.md` 位置后，**立即补写该文件中的两节**：
   - `### 本次做了什么`——用 2~5 条说明本次交付的内容与关键判断；
   - `### 遗留项`——已知欠账；没有则写「无」。
   其余字段（时间戳、操作人、任务、状态、关联提交、归档位置）由脚本写入，不要改。
2. 未指定 `--no-commit` 时，补写完成后执行自动状态提交：

```bash
python .aof/scripts/task.py commit-state <任务id> [<任务id> ...]
```

   该命令只暂存每个任务搬迁前后的路径（`tasks/<任务id>` 与 `tasks/archive/<YYYY-MM>/<任务id>`），提交信息为 `chore(task): 归档 <任务id>`；`--all` 时合并为一笔，信息列出全部任务 id。脚本内部用 `git commit -- <paths>` 限定范围，不会带上其他任务或用户已暂存的内容。
3. 向用户转述：归档路径、补写结果、提交哈希与 message。提交失败时归档保留，按脚本提示手工重试 `commit-state`。

指定 `--no-commit` 时跳过第 2 步，由用户手工执行 `/aof-commit --state <任务id>`。

## 批量确认

默认只处理当前任务，但会一并列出「其余 done 且未归档」的任务。用户确认后再执行 `--all`；脚本不做交互式询问。

## 失败处理

- 提示「任务尚未沉淀知识」：脚本已给出带任务 id 的两条可复制命令——先执行 `/aof-distill`，或本轮确无可沉淀内容时用 `distill --task <id> --skipped 0 --reason "<原因>"` 留痕；确认跳过检查时追加 `--skip-distill` 后重试。存量 `done` 未归档任务同样适用，补执行上述命令即可，不写迁移脚本。
- 提示「工作区存在本任务未提交改动」：回到提交流程完成 commit，再重新执行。
- 提示「归档目标已存在」：同名任务已归档过，用 `list --archived` 确认后手工处理，不要删归档目录。
- 提示「自动状态提交失败（归档已保留）」：归档与 journal 已完成，按输出中的 `commit-state` 命令手工重试；不要手工移动归档目录。
- 提示「路径被 .gitignore 排除」：属降级跳过，归档成功但未提交；需先调整忽略规则或改走 `/aof-commit --state`。

## 归档后查询

```bash
python .aof/scripts/task.py list --archived
python .aof/scripts/task.py list --archived --month 2026-11
```

只读查询，不提供复原。
