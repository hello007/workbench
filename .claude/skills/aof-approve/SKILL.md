---
name: aof-approve
description: aof 任务工作流三文档确认：/aof-approve prd|design|implement，分别触发 planning→designing、停留 designing、designing→implementing；确认下游文档前脚本校验上游文档无未复核漂移，漂移时须先回退到对应阶段修订并重新确认。当用户要求确认 PRD/设计/实现计划，或实现期需要修订上游文档时使用。
---

# /aof-approve — 三文档确认

**每回合开头先执行** `python .aof/scripts/task.py status`，确认活跃任务、状态与下一步后再开始确认流程（DSH 等无 hook 平台不会自动注入任务摘要）。

## 推进模式

用户全程可不使用斜杠命令：每份文档编制完成并展示摘要后，提示用户回复**「确认」**——回复即视为本人确认，由你代执行对应确认命令并直接进入下一动作；用户沉默即停。回退/阻塞等低频操作仍用显式命令。

**合并确认**：PRD 确认通过后，**一次编制 design.md 与 implement.md 两份文档**，两份摘要合并展示（各以 `文件：…` 首行单列），只提示一次「确认」。用户回复后依次执行 `python .aof/scripts/task.py approve design` 与 `python .aof/scripts/task.py approve implement`：任一步失败即原样转述错误并停止，不跳过、不重试、不手改 `task.json`；两条命令全部成功后方可按 implement.md 开工。

## 状态机速查

```
planning --approve prd--> designing --approve implement--> implementing
designing --approve design-->（停留 designing，解锁 implement.md 编制）
implementing --确认（核对完成定义）--> checking（/aof-check）--自动验收--> done
上游文档漂移 --set <上游状态>--> 回退修订 --approve ...--> 逐级重新确认后继续
```

## /aof-approve prd

1. 读 `tasks/<id>/prd.md`，逐项检查必填章节：背景与目标、确认事实、用户故事、功能需求清单、验收标准、非目标范围、风险与依赖；§8「子任务与执行顺序」为**选填章节**，不参与缺项判定，存量任务无此章节亦合规。并确认头脑风暴台账区（未决问题/已决策）已收敛删除。**每条验收标准须给出可执行命令或判定证据来源**（如 `python …`、`grep …`、明确的代码走查锚点）；仅有结论性陈述、无可执行证据的验收标准视为缺项。缺项先列出补全提示，等补齐再继续。**文档中的 `file:line` 锚点须实际读文件核实**（声称内容与实际行内容一致；数据文件按约定写字段路径而非行号）；确认命令执行时脚本另对全部锚点做可达性检查并回显实际行内容（stderr 告警，仅提示不阻断）。
2. **必须获得用户在会话中的明确确认**（回复「确认」；提示级角色约束：请 Tech Lead 确认，actor 默认读本机标识 `.aof/.developer`）。
3. 执行：`python .aof/scripts/task.py approve prd`
4. 通过后**一次性编制 design.md 与 implement.md**（模板分别为 `.aof/templates/design.md`、`.aof/templates/implement.md`）：先完成 design 再写 implement（implement 依赖 design 结论）；两份摘要合并展示，各以 `文件：tasks/<id>/design.md`、`文件：tasks/<id>/implement.md` 首行单列，只等一次「确认」。若 prd 声明 `预计改动文件数` ≤5，按「文档内容豁免」节的精简形态编制。

## /aof-approve design

1. 前置：状态已是 designing。检查 design.md 必填章节：范围边界、接口与数据契约、关键技术取舍、外部依赖、兼容与迁移、回滚方案、测试策略（prd 声明 `预计改动文件数` ≤5 时仅查「文档内容豁免」节的必填项）；第 7 章下须含 **7.1 确定性验证清单**表格（列序：检查项 / 命令 / 预期 / 是否强制），无测试框架时须写明「仅语义验收」及原因；并核对其显式引用了 PRD 的核心结论。**文档中的 `file:line` 锚点须实际读文件核实**；确认命令执行时脚本另对全部锚点做可达性检查并回显实际行内容（stderr 告警，仅提示不阻断）。缺项先列出补全提示，等补齐再继续。
2. 合并确认流中本命令与 `approve implement` 连序执行：用户对合并摘要回复「确认」后，先执行 `python .aof/scripts/task.py approve design`，成功后再执行 `/aof-approve implement` 节第 3 步的命令；本命令失败即停止，不继续执行 implement 确认。用户单独要求确认设计（未进入合并流）时，确认后停留 designing，不自动编制 implement.md。
3. 确认后状态不变（designing）。合并流中不单独展示 implement 摘要——两份摘要已在 `/aof-approve prd` 第 4 步一次给出。

## /aof-approve implement

1. 前置：design.md 已确认（脚本硬校验）。检查 implement.md 必填内容：分步执行清单（每步可验证）、涉及文件列表、验证命令、回滚检查点、完成定义（prd 声明 `预计改动文件数` ≤5 时仅查「文档内容豁免」节的必填项）。
2. **同步确定性检查清单（确认前完成）**：解析 design.md「7.1 确定性验证清单」表格写入 `task.json`——先 `python .aof/scripts/task.py checks clear`，再逐行 `checks add --id <检查项> --command "<命令>" --expect "<预期>" [--optional]`（「是否强制」为「是」不加 `--optional`）；表格写明「仅语义验收」时改执行 `checks mode semantic-only --reason "<原因>"`。解析规则：取 7.1 标题后首个表格，表头按「检查项 / 命令 / 预期 / 是否强制」顺序匹配，单元格反引号去除、`\|` 还原为 `|`。解析失败（缺 7.1 子块、列数不符、命令为空）**阻断确认**并给出补全提示。确认时点另有脚本硬校验：`verification.checks` 为空且未显式降级时 `task.py approve implement` 直接拒绝——本步漏解析会在确认命令处暴露，不会静默进入 implementing。脚本同时复核 §7.1 声明与已注册检查项的 id 集合一致性：不一致时输出 stderr 告警（未注册 / 未声明双向提示，仅提示不阻断）——收到告警即按 §7.1 清单补齐注册，或修订 design.md 后重新执行 `approve design` 再确认 implement。
3. 获得用户「确认」后执行：`python .aof/scripts/task.py approve implement`
4. 通过后**先完成必读检查单三步，再开始编码**（不再二次确认）：
   - **生成**：按 implement.md「必读检查单」章节约定生成三段式清单——①`tasks/specs/` 全量（目录缺失标注「未检测到规范目录」）②`docs/agent-resources/conventions/` 中 frontmatter `targets` 命中「涉及文件列表」的条目（写命中依据）③自主补录（按 `docs/agent-resources/index-convention.md` 场景判断，写补录理由）；两源全缺时整节降级「无规范可定位」；
   - **读取**：逐条阅读检查单所列规范，每条在行尾追加「（已读 <日期>）」；存量任务无检查单章节时，先按上述约定补写进 implement.md 再读；
   - **留痕**：执行 `python .aof/scripts/task.py spec-read`（裸仓加 `--result "no-specs"`）。
5. 检查单三步完成后按 implement.md 开始编码；需暂缓时告知用户可用 `blocked` 或事后 `resume`。**编码完成并自测达标后立即执行 `/aof-check`**：送检后在本会话直接派发子 agent 验收（`--executor subagent` 不受同会话校验限制），不要求用户换会话。

## 文档内容豁免（≤5 文件任务）

**触发**：prd.md 头部声明行 `> 预计改动文件数：<正整数>` 的值 ≤5。未声明或声明值 >5 时按完整流程执行。

**豁免内容**（文件仍须两份存在，`require_doc` 校验不变）：

| 文档 | 豁免后必填 |
| --- | --- |
| design.md | 范围边界、关键技术取舍、§7.1 确定性验证清单 |
| implement.md | 涉及文件列表、验证命令 |

**记账**：确认 implement 时以 implement.md「涉及文件列表」实测条目数为准；与声明值不一致时按实测记入任务 journal，不影响当次豁免。声明值 >5 的任务即使实测 ≤5，也不补授豁免。

**边界**：豁免只减文档内容，不减免状态机确认、确定性检查与子 agent 验收中的任何环节。

**轻任务一次确认编排**：用户对含三份文档必填要点的合并摘要回复「确认」后，依次执行 `approve prd` → 按上文精简形态编制 design.md 与 implement.md（摘要已覆盖要点时注明无实质变化）→ `approve design` → 同步 §7.1 检查项注册 → `approve implement`。任一步失败即原样转述并停止，不跳过、不重试、不手改 `task.json`；状态机、文档指纹与 checks 门禁不变。

## 阶段边界（implementing）

**规则**：文档只在其对应阶段确认——`prd.md` 在 `planning`，`design.md` 与 `implement.md` 在 `designing`。`implementing` 及之后没有确认入口。

**上游文档需要修订时**：

1. 按 `status` 的「须先回退至 <状态>」标注或阻断错误给出的命令相邻回退：`implementing` 改 `prd` 需先 `set designing` 再 `set planning`，改 `design` 只需 `set designing`；`designing` 改 `prd` 执行 `set planning`。
2. 回退会重置目标状态及下游文档的确认标记（回 `planning` 重置三份，回 `designing` 重置 `design` 与 `implement`）。
3. 修订后按 `approve prd` → `approve design` → `approve implement` 逐级重新确认，再送检。

**门禁**：确认下游文档时若其上游文档存在未复核漂移，脚本退出 1 并给出上述回退命令；`submit` 对 `prd`/`design` 漂移同样拒绝，`implement.md` 漂移不阻断。不得手改 `task.json` 绕过。

## 通用规则

- **摘要路径**：凡新建或更新文件，摘要首行单列 `文件：<相对仓根路径>`（反引号包裹）；prd.md、design.md、implement.md 为强制项，其余产出同口径执行。
- 所有命令默认操作活跃任务，可用 `--task <任务id>` 指定。
- 状态流转由 task.py 硬校验，被拒绝时把错误原因原样转告用户，不得绕过（不手改 task.json）。
- 检查阶段（送检验收）由 `/aof-check` 承载：`implementing` 阶段的「确认」不归本技能，转交 `/aof-check` 处理。
- **文档指纹**：确认时 `task.py` 记录该文档内容的 `sha256`；确认后被修订的文档在 `status` 中标注「内容已变更（确认后修订）」并提示回退状态。下游阶段按「阶段边界」节处理；`prd`/`design` 的未复核漂移在确认下游文档与送检时均硬拒绝，不得跳过。
