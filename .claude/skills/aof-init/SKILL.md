---
name: aof-init
description: 下游仓库安装 aof 后的首次初始化引导。用户说「初始化 aof」「aof 怎么用」「带我上手 aof」或装完不知从何开始时使用。确认安装状态、设置开发者标识、给出命令地图并带用户描述第一个需求（默认由 /aof-brainstorm 建任务并澄清）；不替代任何状态流转命令。
---

# /aof-init — 首次初始化引导

> 面向刚执行 `install.py` 装完 aof 的仓库：装完第一步走这里。完整使用指南与迁移手册位于 aof 源码仓 `skills/docs/`，不随安装分发（ADR-0017）；本技能即随装分发的上手入口，详情指路见引导步骤 5。

## 引导步骤

1. **确认安装与版本**：执行 `python .aof/scripts/task.py status`，向用户报告 aof 是否正常响应、当前有无活跃任务与状态。
2. **确认开发者标识**：若 status 输出未显示开发者标识（owner 记 None、历史记 unknown），引导用户设置其一——直接编辑 `.aof/.developer` 写入 `name=<用户名>`（本机文件，git 忽略，多用户各自维护），或从 aof 源码仓重跑 `python <源码仓路径>/skills/scripts/install.py <本仓根目录> -u <用户名>`（幂等，不动已有产品文件）。
3. **工程规范初始化检测与联动**（检测只读；未初始化且 absf-helper 插件已安装且当前可用时直接调用 `/absf-harness-init`，仅初始化阶段，更新阶段不驱动）：按顺序判定本仓 harness 状态，先命中先返回——
   - **已初始化**：`docs/agent-resources/README.md` 含 YAML frontmatter，或存在 `.absf/absf-harness-manifest.json`。一句话说明检测结果，跳过本步（harness 更新走 `/absf-harness-init` 自身更新模式，aof 不驱动）。
   - **已有 legacy harness**：`docs/agent-resources/` 下 adrs / reference / temp-memory / troubleshooting / workflows 至少 2 个特征子目录，或存在 `.claude/skills/absf-convention-sync/`（兼容旧名 `.claude/skills/convention-sync/`）。一句话说明检测结果，跳过本步（更新同上走 `/absf-harness-init`）。
   - **无 harness 结构则归未初始化**：以上结构证据均无。仓库根已存在 `AGENTS.md` 或 `CLAUDE.md` 时，说明「已有入口文档但无 harness 结构证据，按未初始化处理」；入口文档本身不构成 harness 结构证据。随后按下列分支处置：
     - **未初始化，且 absf-helper 插件已安装且当前可用**（Claude Code：用户目录 `.claude/plugins/installed_plugins.json` 含 `absf-helper@ab-coding-plugins` 的安装记录，且当前会话可用技能含 `absf-helper:absf-harness-init`；DSH：已配置 absf-helper 插件）：先一句话说明「检测到工程规范未初始化，将自动执行 `/absf-harness-init`」，随后**直接执行** `/absf-harness-init`（absf-helper 插件的 absf-harness-init 技能，调用方式随 harness，名称以当前会话可用技能为准），不等待二次确认；该技能对既有入口文档询问「按全新初始化还是 legacy 升级处理」、对 hooks 合并征询确认，均由它自行交互，aof 不替用户判定。**完成后自检与衔接**：
       - 自检（按步骤 1 status 输出的引擎分支）：Claude Code 检查 `.claude/settings.json` 的 hooks 条目命令仍含 `.aof/scripts/task.py hook`；DSH 检查 `AGENTS.md` 仍含 `<!-- aof:managed:begin` 受管区块。缺失时提示用户重跑安装器（`npx @absf-group/aof install --upgrade`，或从 aof 源码仓 `python <源码仓路径>/skills/scripts/install.py <本仓根目录> --upgrade`），不代执行。
       - 衔接：直接继续步骤 4～6（命令地图、首个任务、深读指路），不重述步骤 1～2。
       - 降级：`/absf-harness-init` 执行失败、用户中止或技能不可用时，提示用户稍后可手动执行，并继续步骤 4～6，不阻塞本引导。
       安装顺序建议维持「先 harness-init 后 aof」；本分支为存量 aof 先装场景，以自检兜底 hooks 与受管区块被覆盖的风险（详见 aof 源码仓 PRD 风险节）。
     - **未初始化，插件已下载但未安装或未启用**（Claude Code：用户目录 `.claude/plugins/cache` 下存在 `*/absf-helper/*/skills/absf-harness-init/SKILL.md`，但 `installed_plugins.json` 无安装记录，或当前会话可用技能不含 `absf-helper:absf-harness-init`）：一句话说明检测结果，随后自动执行接入，不把安装命令交给用户——
       - 无安装记录：执行 `claude plugin install absf-helper@ab-coding-plugins -s project --json`，失败时同一命令重试一次；完成后核对 `installed_plugins.json` 存在 `absf-helper@ab-coding-plugins` 记录。
       - 有安装记录但当前会话不可用：执行 `claude plugin enable absf-helper@ab-coding-plugins -s project --json`，失败时同一命令重试一次；若因记录在其他 scope 被拒绝，去掉 `-s` 以 CLI 默认 auto-detect 再试一次。
       - 自动完成后告知「插件已安装/启用，重启 Claude Code 会话后生效，届时重新执行 `/aof-init`」；当前会话不直接执行 `/absf-harness-init`。
       - 失败：原样报告错误，声明插件未接入，继续步骤 4～6，不要求用户手动执行安装命令。
     - **未初始化、未装插件且 `.aof/config.yml` 的 `harness_init.source` 非空**：按该源地址给出插件获取指引（git 地址 → 引导 clone 到本地后按插件机制安装或指向客户镜像市场；本地路径 → 直接引用该路径），只指路不代执行、不联网。
     - **未初始化且 `harness_init.source` 为空**：一句话提示可选配置——编辑 `.aof/config.yml` 的 `harness_init.source` 填入 ab-coding-plugins 源仓库地址（git 地址或本地路径）后重跑本技能可接入；留空不影响 aof 其余引导。
4. **命令地图**：向用户介绍命令面（按使用顺序）——
   - `/aof-brainstorm`：需求与缺陷的默认入口，直接描述需求即可；无任务时自动建任务并澄清
   - `/aof-create`：显式新建任务、拆分父子任务（`--parent`）或迁移存量任务时使用
   - `/aof-approve`：三文档（prd / design / implement）编制后逐级确认推进状态机
   - `/aof-status`：查询状态、回退状态、追加 note
   - `/aof-resume`：跨会话恢复任务上下文
   - `/aof-check`：实现完成后送检，派发独立子 agent 验收
   - `/aof-finish`：任务收口归档
   - `/aof-commit`：规范化提交流程
   - `/aof-distill`：收口时知识沉淀
   - `/aof-tdd`：已有测试框架仓库的测试驱动工程方法（无测试框架不适用）
5. **开始第一个任务**：请用户直接描述需求或缺陷（默认由 `/aof-brainstorm` 建任务并澄清，需求明确也先勘察）；仅在需要显式新建、拆分子任务或迁移存量任务时走 `/aof-create`。全程可用关键字「确认 / 修正」推进。
6. **深读指路**：完整工作流详解在 aof 源码仓 `skills/docs/workflow-guide.md`，Trellis 存量仓迁移在 `skills/docs/migration-guide.md`（均不随安装分发）；本仓日常以各 `/aof-*` 技能提示与 `python .aof/scripts/task.py status` 为权威入口。

## 边界

- 本技能只做引导与初始化联动：步骤 3「未初始化且 absf-helper 插件已安装且当前可用」分支直接调用 `/absf-harness-init`（ADR-0041，仅初始化阶段）；插件已下载但未安装或未启用时自动执行项目级安装或启用（`claude plugin install ... -s project --json` / `claude plugin enable ...`），失败原样报告并继续引导，不把安装命令交回用户；其余任务操作（创建、确认、送检）转交对应技能执行，不在本技能内代行。
- 不修改 `tasks/` 与任何产品代码；发现安装异常（status 报错、脚本缺失）时如实报告并指向源码仓 `skills/docs/` 排障入口。
