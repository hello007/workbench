---
name: aof-check
description: aof 任务工作流检查阶段：implementing 状态收到「确认」时先核对完成定义，送检后零停顿派发独立上下文子 agent，按 prd.md 验收标准逐条核验并写入状态机；失败后「修正」闭环。也可 `/aof-check passed|failed` 人工兜底。当用户说确认、送检、验收、检查通过或不通过时使用。
---

# /aof-check — 检查阶段（送检验收）

## 1. 定位与模式

本技能承担 `implementing` 之后的全部动作：完成定义核对、送检、派发独立验收、复核、失败闭环。

| 触发 | 行为 |
| --- | --- |
| 用户在 `implementing` 状态回复「确认」 | 第 3 节前置检查 → 第 4 节送检 → 第 5–6 节派发子 agent |
| `/aof-check`（无参数） | 同上，显式直达路径 |
| `/aof-check passed\|failed [--notes ...]` | 人工兜底，不派发子 agent，行为等价旧 `/aof-verify` 显式模式 |
| 验收失败后回复「修正」 | 第 10 节修正与复验闭环 |
| `/aof-check --task <任务id>` | 对指定任务执行，默认操作活跃任务 |

**关键字别名**：用户说「送检」「验收」「继续」时，按等同「确认」处理并进入本技能；但这些词不写入任何提示文案，对外只展示「确认」「修正」。

**隔离定位**：核验在独立上下文（子 agent）中执行，子 agent 结论直接写入状态机，主 agent 只复核与呈现、不改判；显式 `passed|failed` 保留为人工兜底路径。

**人工兜底约束**：`/aof-check passed` 由 `task.py` 校验确定性检查覆盖——`check_results` 须覆盖全部必需项且退出码符合 `expect`，未覆盖时被拒并提示先执行检查；`semantic-only` 任务跳过该校验。人工验收（`--executor manual`）还必须带逐条复核记录，否则 `verify passed` 直接拒绝、状态停留 `checking`——记录结构、起草与落盘时点见第 6.1 节。

**送检、`task.py status`、hook 注入三处关于验收启动的提示必须一致**，统一文案由 `task.py` 的 `CHECK_HINT` 常量提供，本技能不另行改写措辞。

## 2. 状态路由

执行任何动作前先读取当前状态：

```bash
python .aof/scripts/task.py status
```

| 当前状态 | 本技能的行为 |
| --- | --- |
| `planning` | 不属于本技能——「确认」由 `/aof-approve prd` 处理 |
| `designing`（design 未确认） | 不属于本技能——「确认」由 `/aof-approve design` 处理 |
| `designing`（design 已确认、implement 未确认） | 不属于本技能——「确认」由 `/aof-approve implement` 处理 |
| `implementing` | 执行第 3–9 节：前置检查、送检、派发、复核、结果 |
| `checking`（`verification.submitted_session` 与当前会话标识不同） | 跨会话补派：原会话已中止或未派发。按第 4.1 节补做确定性检查（已回传结果的检查项不重跑），再按第 5–9 节派发子 agent；派发前执行 `python .aof/scripts/task.py note "跨会话补派验收，补派源自会话 <submitted_session>"` 留痕 |
| `checking`（同会话已派发子 agent，等待结果） | 不重复派发；等待或按第 11 节降级处理 |
| `checking`（已失败并回退） | 转第 10 节，等待用户回复「修正」 |
| `done` | 拒绝执行，提示任务已完成，收尾顺序为 `/aof-distill` → `/aof-commit` → `/aof-finish`（措辞以 `task.py` 的 `FINISH_FLOW_HINT` 为准） |
| `blocked` | 拒绝执行，提示先 `/aof-status unblock` |

状态不符时停止并说明原因，不得绕过状态机。

## 3. 送检前置检查

1. 状态须为 `implementing`。
2. **规范留痕核对**：`python .aof/scripts/task.py status` 输出须含「规范留痕」行（`meta.specsLocate`）；缺失时**不送检**，提示先按 implement.md「必读检查单」补读规范并执行 `python .aof/scripts/task.py spec-read` 留痕（存量任务无检查单章节时，按 aof-approve 技能「/aof-approve implement」节的三步指引补写），补做后重新核对。
3. **确定性检查门禁**：执行 `python .aof/scripts/task.py checks list --json`，按以下顺序判定：
   - `checks_mode` 为 `semantic-only` 且 `checks_degrade_reason` 为空 → **不送检**，提示补填降级原因；
   - `checks_mode` 非 `semantic-only` 且 `checks` 为空 → **不送检**，提示在 design.md 第 7.1 节补写验证清单并同步（`checks add`），或执行 `checks mode semantic-only --reason "<原因>"` 显式降级；
   - 其余情况进入下一条。该判定对所有任务一致生效，不按创建时间豁免。
4. 读取 `tasks/<任务id>/implement.md` 的「完成定义」，**逐条核对**当前实现是否满足。
5. **任一未达标**：列出缺项与对应完成定义条目，**不执行送检**，状态保持 `implementing`，等待用户补齐或改口；不得「先送检试试」。
6. **生成运行指标（FR-32）**：执行 `python .aof/scripts/task.py transcript-metrics`——**必须在 `submit` 之前**：`verify passed` 转 `done` 时即清除会话绑定，送检通过后的任何时点生成都会降级为 `unavailable`，成本基线出现缺口。输出「已关闭，跳过」（`metrics.enabled=false`）或降级写入（`source=unavailable`）均不阻断送检，按输出转述即可；任务 `done` 后脚本拒绝重跑（metrics.json 为最后一次送检的快照，修正—复验循环中每次送检自动重生成）。
7. 全部达标：用 `python .aof/scripts/task.py note "<实现摘要>"` 补一条进度记录，进入第 4 节。

操作者默认读本机标识 `.aof/.developer`（安装时 `-u` 指定，不入版本库），无需用户输入。

不同实现项缺口的判定标准：完成定义条文原文为准，不以「大概做了」推定通过。

## 4. 送检

```bash
python .aof/scripts/task.py submit
```

送检成功后状态为 `checking`。**不停顿、不提示用户再回第二个词**，直接进入第 4.1 节。

`submit` 因上游文档漂移被拒绝时，按错误给出的回退命令执行相邻回退，修订文档后逐级 `approve` 重新确认，再重新送检；不得手改 `task.json` 或跳过门禁。

## 4.1 执行确定性检查（门禁前置）

`checks_mode` 为 `semantic-only` 时跳过本节，直接进入第 5 节（降级原因已在前置检查留痕）。其余情况逐条执行：

1. 按 `checks list --json` 的 `checks` 逐条运行 `command`；命令不存在或超时等执行异常，退出码记 `-1`。
2. 每条执行完立即回传结果：`python .aof/scripts/task.py check-result --id <id> --exit-code <退出码> [--note "<关键输出摘要>"]`。
3. 任一**必需**项非零退出：按第 4.2 节判据归类后执行 `python .aof/scripts/task.py verify failed --notes "<失败命令> → exit=<退出码>" --failure-kind <分类>`，展示失败项与输出摘要，提示回复**「修正」**，**不派发子 agent**；归类为 `env-blocked` 时追加 `--to blocked`，否则脚本拒绝执行。
4. 全部必需项通过：进入第 5 节。可选（`required=false`）项失败不影响判定，但须在报告中列出。

## 4.2 验收失败分类判据（硬约束）

**流程时点**：每次执行 `verify failed` 之前必须选定一个分类。缺 `--failure-kind`、传入非法值、或分类为 `env-blocked` 却未带 `--to blocked` 时，`task.py` 直接拒绝执行，状态停留 `checking`。

一个返工事件只记**一个主因**，次要原因写进 `--notes`。判据：

| 分类 | 判据 |
| --- | --- |
| `doc-mismatch` | 实现与 prd / design / implement 之一不一致：需求漏做、行为偏离约定、文档与代码互相矛盾 |
| `test-fail` | 确定性检查或测试命令非零退出，且失败原因在代码本身（断言不符、编译错误、用例失败） |
| `scope-creep` | 改动超出 PRD 范围，或夹带未声明的重构、依赖、文件变更 |
| `incomplete` | 范围正确但交付不完整：缺实现、缺测试、缺文档同步、完成定义未逐条满足 |
| `env-blocked` | 失败源于环境：工具链缺失、依赖装不上、权限或网络受限、外部服务不可用；必须配 `--to blocked` |

分类只记录主因，不与失败来源做机器绑定校验。归类是否准确由 `aof-metrics.py` 的「返工失败分类」段（分布 + 分类覆盖率）体现，覆盖率低于 100% 即存在未归类返工。

## 5. 准备验收材料

按固定清单收集，缺项如实标注：

| 项 | 取值 |
| --- | --- |
| 任务 id 与状态 | `python .aof/scripts/task.py status` 输出 |
| 验收标准 | `tasks/<任务id>/prd.md` 绝对路径（第 5 节），并提取全文供提示词粘贴 |
| 实现计划 | `tasks/<任务id>/implement.md` 绝对路径（完成定义与验证命令） |
| 改动清单 | `git diff --name-only HEAD`；HEAD 不存在（仓库无首次提交）或为空时改用 `git status --short` |
| 改动统计 | `git diff --stat HEAD`；HEAD 不存在时无 diff 统计可取，标注「无（无首次提交）」 |
| 项目规范 | `task.json` 的 `meta.specs`，映射到 `tasks/specs/<文件名>` 绝对路径 |
| 确定性检查结果 | `python .aof/scripts/task.py checks list` 输出（每项退出码；`semantic-only` 时写「仅语义验收，原因：<原因>」） |

**基准校验**：改动清单与统计均为空时**不派发**，向用户说明「无改动可验收」并要求指定基准（如某个 commit）。非 git 仓库时要求用户提供改动范围，缺失则不派发。

**禁止注入**：主会话对话历史、实现过程中的临时讨论、主 agent 对结果的预判。

## 6. 派发子 agent

**派发方式**（按可用性二选一，两条路径的输入契约与输出契约完全相同）：

1. **agent 定义路径**：仓库存在 `.claude/agents/aof-verifier.md` 且当前 harness 支持 agent 定义时，派发给 `aof-verifier` 子 agent，本模板内容作为任务输入填充。
2. **内联模板路径**：无 agent 定义（非 Claude Code harness 或未安装该定义）时，使用当前 harness 提供的子 agent 派发能力按下述模板派发；派发完成后追加留痕：

   ```bash
   python .aof/scripts/task.py note "验收执行方式：内联模板"
   ```

模板须逐项填充，不得省略：

```
你是 aof 任务的独立验收人，只读核验，禁止修改任何文件。

任务：<任务 id>
状态：checking
验收标准路径：<prd.md 绝对路径>
验收标准原文（prd.md 第 5 节全文，逐条粘贴，不得只给路径）：
<此处粘贴全部验收标准条目>
实现计划：<implement.md 绝对路径>（完成定义与验证命令）
改动清单：
<git diff --name-only HEAD 输出；HEAD 不存在（仓库无首次提交）时用 git status --short 输出>
改动统计：
<git diff --stat HEAD 输出；HEAD 不存在时写「无（无首次提交）」>
项目规范：<meta.specs 各文件绝对路径，无则写「无」>
确定性检查结果：
<checks list 输出；semantic-only 时写「仅语义验收，原因：<原因>」>

请依次完成：
1. Spec 轴：逐条核验上方列出的验收标准原文，每条给出「通过/未通过 + 证据」（命令输出或 file:line）。确定性检查已由主 agent 执行并落盘，不重跑；先核对结果覆盖与退出码是否与声明一致。
2. Standards 轴：核对 docs/agent-resources/conventions/ 与本仓约定；额外检查 Scope Discipline：
   - 改动了验收标准未提及的文件？
   - 为尚不存在的需求新增抽象、配置或扩展点？
   - 在调用方加兜底而未修根因？
3. 结论写入：
   全通过：python .aof/scripts/task.py verify passed --executor subagent --by aof-verifier --notes "<逐条结论摘要>"
   任一不通过：python .aof/scripts/task.py verify failed --executor subagent --by aof-verifier --notes "<未通过项与证据>" --failure-kind "<五类之一，判据见技能第 4.2 节>"
   `--by aof-verifier` 必带：验收人记为角色名而非本机开发者标识，跨引擎（Claude Code / DSH）口径一致、可举证。
4. 输出两段简报（Spec 轴 / Standards 轴），不合并、不重排名。
```

## 6.1 人工验收的复核记录（`--executor manual`）

无子 agent 派发能力、派发失败或用户显式选择人工验收时，`verify passed` 必须带复核记录。三步顺序固定，跳步即被脚本拒绝：

1. **起草**：主 agent 按 prd.md 验收标准逐条起草结论与证据，证据取自第 5 节的改动清单、改动统计与确定性检查结果，逐条给出 `criterion`（验收标准摘要）、`result`、`evidence`（命令输出或 `file:line`）。不得只写「已检查」。
2. **用户确认**：把草稿逐条展示给用户，用户明确确认后才可落盘；用户未确认时不得自行写入。
3. **落盘**：把确认后的内容写入仓库外的临时 JSON 文件（不落 `tasks/`，不归档、不提交）：

   ```json
   {"reviewed_by": "<本机操作者标识>",
    "items": [{"criterion": "验收标准摘要", "result": "passed", "evidence": "命令输出或 file:line"}]}
   ```

   然后执行：

   ```bash
   python .aof/scripts/task.py verify passed --executor manual --review-file <临时 JSON 路径>
   ```

`task.py` 校验：复核人与条目非空、每条 `criterion` 与 `evidence` 非空、`result` 仅允许 `passed`/`failed`；任一条 `failed` 即拒绝（应改用 `verify failed`）。写入时补 `confirmed_at`，不采用文件内自填时间。复核记录随 `task.json` 归档，并被证据包搬运。

## 7. 输出契约

子 agent 报告须满足：

- 两段标题固定为 `## Spec` 与 `## Standards`。
- Spec 轴每条格式：`<验收标准摘要>：通过|未通过 — <证据>`。
- Standards 轴每条格式：`<规范条目或检查项>：符合|不符合 — <file:line 或说明>`。
- 末行：`结论：passed` 或 `结论：failed（N 项未通过）`。

报告不满足上述格式时，主 agent 向子 agent 追加一次格式要求，不自行补写结论。

## 8. 主 agent 复核

- 读取 `task.json` 的 `verification` 与子 agent 报告，抽查 1–2 条结论的证据是否成立。
- **主 agent 不得改判为 passed**，也不得改写子 agent 写入的状态。
- 结论与证据不符时，向同一子 agent 二次质询（要求补证据或复跑验证命令）。
- 二次质询后仍与主 agent 判断冲突时，并列展示子 agent 结论与主 agent 复核意见，交用户裁决。
- 复核记录用 `python .aof/scripts/task.py note "<复核结论>"` 追加，不修改 `verification`。

## 9. 结果分支

**通过**：展示子 agent 两段简报摘要与 `done` 状态，提示三步收尾路径（措辞与 `task.py` 的 `FINISH_FLOW_HINT` 逐字一致）：

> 先 /aof-distill 沉淀知识（无可沉淀时 distill --skipped 0 --reason），再 /aof-commit 提交，导出证据包（python .aof/scripts/aof-evidence-export.py --task <任务id>，提示不阻断归档），最后 /aof-finish 收口

1. `/aof-distill`——知识沉淀，写入知识库并记录 `meta.distill`；本轮确无可沉淀内容时用 `distill --skipped 0 --reason "<原因>"` 留痕；
2. `/aof-commit`——提交代码与沉淀文档，排除 `tasks/`；
3. `/aof-finish`——归档任务目录，补写 journal 后自动 `commit-state`。

三步均不自动执行，顺序不可颠倒（沉淀文档须与代码同一笔提交）。

**失败**：展示未通过项与证据，提示回复**「修正」**进入第 10 节；用户也可自行修改后回复「确认」重新送检。

## 10. 修正与复验闭环

1. 用户回复「修正」后，主 agent 只修改失败项对应内容，不扩大范围；改完展示 `git diff --stat` 与关键变更摘要。
2. 修改完成后**自动**重新执行第 3–4 节送检、第 5–6 节派发新子 agent 复验，不需要用户再回第二个词。
3. **轮次上限**：同一任务「修正—复验」最多 2 轮。轮次按下式统计（`<任务id>` 替换为当前任务）：

```bash
python -c "
import json,sys
d=json.load(open('tasks/<任务id>/task.json',encoding='utf-8'))
print(sum(1 for h in d['history'] if h['to']=='implementing' and h['note'].startswith('验收失败')))
"
```

   计数结果为 2 时仍可再执行一轮「修正—复验」；计数达到 3（即第 3 次验收失败）时停止自动循环，提示人工介入，不再派发子 agent。

## 11. 降级与异常

| 情形 | 处理 |
| --- | --- |
| 当前环境无子 agent 派发能力 | 送检已执行则状态停留 `checking`，明确提示「当前环境无子 agent 派发能力，请开启新会话执行 `/aof-check passed\|failed`」；人工通过须按第 6.1 节准备复核记录并带 `--review-file`；**不伪造结果、不自动回退** |
| 子 agent 派发失败（运行时错误） | 同上，按无派发能力处理并向用户说明失败原因 |
| 改动清单与统计均为空 | 不派发，要求用户指定验收基准（见第 5 节） |
| 确定性检查命令不存在或执行异常 | 按第 4.1 节记 `exit_code=-1` 并回传；必需项失败即 `verify failed`，不得跳过或自行改判通过 |
| `semantic-only` 任务 | 跳过第 4.1 节，直接进入第 5 节；降级原因已在前置检查留痕 |
| `git diff` 报 `fatal: ambiguous argument 'HEAD'`（仓库无首次提交） | 改动清单改用 `git status --short`，改动统计标注「无（无首次提交）」，继续派发（见第 5 节） |
| 非 git 仓库且用户未提供改动范围 | 不派发，说明缺失项 |
| 子 agent 报告格式不符 | 追加一次格式要求；仍不符则如实转述原始报告，不代为补齐 |
| 状态不是 `implementing` / `checking` | 按第 2 节路由，越界即停止 |

**规则**：子 agent 只报不修；每条验收标准必须给出明确结论与证据；失败必须留完整原因与证据；通过后不自动提交、不自动归档。
