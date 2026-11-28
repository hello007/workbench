# 临时代办标签过滤与 AI 功能面板交互优化

## 目录

1. [Goal](#goal)
2. [Requirements](#requirements)
3. [Acceptance Criteria](#acceptance-criteria)
4. [Definition of Done](#definition-of-done)
5. [Technical Approach](#technical-approach)
6. [Decision (ADR-lite)](#decision-adr-lite)
7. [Out of Scope](#out-of-scope)
8. [Technical Notes](#technical-notes)
9. [Research References](#research-references)

## 目标

对两个侧边栏面板做定向优化：①「临时待办」提供按标签直接点击过滤的能力；②「AI 功能」修复配置保存与列表展示缺陷，并解决需要用户确认的 skill（典型如 `/release` 发版）在执行时无法交互而阻塞的问题。

## 摘要

本次优化为三项已上线功能的定点修复 + 一项交互能力补齐。经代码勘察与用户确认，b1 的根因在前端编辑态回写时机而非后端持久化；b3 的运行环境为打包后的 exe，其 `data/ai_functions.json` 与仓库内两份配置均不同且含 `/release` 功能项，故改造以通用代码能力为主、不触碰安装目录。三项 b 类问题与 a 类标签栏均在同一批交付，按「前端单测 + Go 单测 + E2E mock 对齐 + 真机验证」验收。

## 需求

### a. 临时待办左侧标签栏

* 新增左侧固定宽约 180px 标签栏（对齐 `AiFunctionPanel` 侧栏），汇总**全部待办（含已完成）**的标签去重并各显示条数；标签按出现次数降序、同次数按名称排序。
* 「全部」项清除标签筛选；多选 **AND**（条目须含全部选中标签才命中）；再次点击已选标签取消该单项。
* 新增「清除」按钮一键清空**所有选中标签**，**不清空关键词**；仅在有选中标签时可用。
* 标签与关键词模糊搜索再 **AND** 组合（`keyword` 保持现有正文/标签匹配逻辑）；过滤同时作用于**待办区与已完成区**，两个分区计数随筛选变化。
* 提供「无标签」入口；选中时与其他标签互斥（AND 下并存恒为空结果），点击即清空其他标签只筛无标签条目。
* 标签多时栏内滚动；窄窗口（<900px）折叠为横向 chips，避免挤压正文。
* 标签项与「清除」按钮带 `data-action` 语义锚，供单测/E2E 定位。

### b1. 配置管理「保存全部」

* 对已有 AI 功能项的**任何字段**修改（含 `description`、`addDirs`、`tags`、四块高级字段），点「保存全部」后必须落盘，重新打开配置管理可见新值。
* 编辑态即时回写列表（`select()` / `addNew()` / `removeSelected()` / 弹窗关闭重开前均不得丢弃草稿）；切换功能项、点回当前项自身、删除后保存均不得丢改动。
* 保存前对**全部项**做统一校验（ID/名称/命令或提示词模板/ID 唯一/字段级 `followUps`·`mcp` / 原始 JSON 解析错误），失败时定位到具体项与字段、给出明确提示且**不关闭弹窗**；不得出现「提示成功但值未变」。
* 保存成功后回读校验（`GetAiFunctions`）再关闭，确保提示与实际落盘一致。
* 「保存全部」语义与按钮文案一致：提交的是整个 `functions` 列表，而非仅当前选中项。

### b2. AI 功能卡片长描述

* 功能卡片描述最多显示 **2 行**，超出以省略号截断（`-webkit-line-clamp: 2`），卡片高度受控；完整描述经 `title` 悬浮或 `el-tooltip` 可见。
* 配置弹窗左侧列表项（name/id）超长同样单行省略，避免撑宽。
* 描述文本保留原样（含换行），不做富文本渲染；截断仅作用于展示层。

### b3. 通用补答续段 + 引导兜底

* 任务 `done` 后在任务 Tab 显示「继续回答」输入框（仅当 `sessionId` 非空、非 running/queued、非 canceled 时可用）；提交期间 loading 防重复。
* 新增 `App.RunAiAnswer(taskID, answer string) (string, error)`：复用 `GetAiTaskState` 取 `FunctionID` / `SessionID`，调 `RunStage(functionID, answer, sessionID)` 以 `--resume` 续同一会话；不要求 `followUpID` 命中 `FollowUps`，不新增 `AiFunction` 配置字段。
* 前端按后续段口径**新开任务 Tab**展示补答段输出；`ai-task:*` 事件按 taskId 分流，`EventsOn` 闭包注销保持不变。
* 补答段 `completion='none'`（不继承原任务完成动作），沿用现有逐段归档与 `GetFunctionUsageCounts` 口径；等待回答期间不占并发槽位、不计超时。
* 既有 `FollowUps` 按钮与补答入口并存（会议表格视图隐藏 followup-bar 的现状不变）；两个入口均按 `SessionID` 可用性守卫。
* 功能卡片提供「转到 AI 对话运行」通用入口，复用 `uiStore.todoPromptRequest` 一次性信箱预填命令并切到 `ai-chat`；不按 id 白名单识别、不新增配置字段、不新增面板。
* **失败边界最小防护**：`SessionID` 为空 / 任务不存在 / runtime 已删除（关闭 Tab 后）/ `--resume` 会话失效 / 补答段超时·取消·排队，均给出明确错误或提示，并引导「转到 AI 对话」；不静默失败。
* **安全边界**：`RunAiAnswer` 与 `RunAiFollowUp` 一致不加入 `RPCHiddenMethods`；保留用户显式确认，**不做自动批准、不自动追加 `--yes`**；`/release` 的 push 不可逆，补答不等于批准。

## 验收标准

* [x] 临时待办左侧标签栏列出全部标签（含已完成）及条数；多选 AND 只显示含全部选中标签的条目；再次点击取消单项；「清除」按钮清空全部选中标签但保留关键词；标签与关键词组合为 AND；待办区/已完成区同步过滤；「无标签」互斥生效；窄窗口折叠为横向 chips。补前端单测覆盖单选/多选 AND/清除/组合/已完成区/无标签。
* [x] 修改已有 AI 功能项描述（含「改完点回当前项再保存」「改 A 后切到 B 再保存」两条路径）后重新打开配置管理可见新值；`SaveAiFunctions` 收到的 payload 含新值；切换项/删除项后保存不丢未选中项改动；补回归单测。
* [x] 保存被字段级校验/原始 JSON 解析失败/ID 重复拦截时，给出明确提示且不关闭弹窗；保存成功后回读校验再关闭；不出现「提示成功但值未变」。**审核收敛**：回读校验扩为全字段比对、原始 JSON 非法结构在入口归一化。
* [x] 长描述（以 157 字的 `workbench-release` 为样本）卡片高度受控、2 行省略、`title` 可见全文；配置弹窗列表项超长单行省略；补前端单测或样式断言。**验收证据**：CSS 与 `title` 属性已实现，单测断言 `title` 全文；两行截断与单行省略属纯视觉样式，未写计算样式断言，以样式代码本身为证据。
* [x] `RunAiAnswer` 校验 `SessionID` 为空 / 任务不存在 / 运行中时返回明确错误、不启动进程；有 `SessionID` 时 `buildClaudeArgs` 收到 `--resume <sid>`；补 Go 单测覆盖。**审核收敛**：另补取消态校验（service `IsTaskCanceled` 单独取终态）；新增 service 参数组装用例断言 `--resume <sid>` 落地；成功路径会真实启动 claude 子进程，不在单测覆盖，传参链由 `app_ai.go` 静态契约保证。
* [x] 前端提交补答后新开任务 Tab，补答段 `completion='none'`，`FollowUps` 与补答入口并存；补答失败（runtime 已删 / resume 失效）给出明确提示并引导「转到 AI 对话」；补前端单测（入口显隐、重复提交、失败提示）。**审核收敛**：失败态守卫补 `!t.error`、错误链路改走 `handleError`、纯 prompt 功能项引导写入 `PromptTemplate`。
* [x] 「转到 AI 对话运行」写入 `todoPromptRequest` 并切到 `ai-chat`，消费即清；不新增面板、不改 `SIDEBAR_PANELS`；E2E `wails-mock-defaults.js` 补 `RunAiAnswer` 默认值并对齐 `model.AiTaskRunResult` 真实形状（`GetAiTaskState` 载荷才是 `AiTaskState`）。
* [ ] 重新打包后真机验证 `/release`：主段输出确认请求 → 提交版本号 → 观察是否按 `SKILL.md` 继续；结果如实记录（含失败与局限）。**待发起人执行**：本轮未运行打包版应用，任务目录内无真机验证记录。
* [x] `go vet ./...`、`go test ./...`、`npm run build`、`npm test` 通过；覆盖率分层门禁（service ≥76% / 前端 ≥70%）达标；若新增 `docs/spec/` 深度契约与 `AGENTS.md` 关键规则行，按两级分流规则写入。**验证证据见 `info.md`**。

## 完成定义

* 单测/E2E 覆盖新增行为，测试名与断言使用自解释描述，禁用「场景A/场景B」类无上下文术语。
* 新增 `App.RunAiAnswer` 同步 `frontend/wailsjs/go/main/App.js` + `App.d.ts` 两处；`models.ts` 零改动（无新 struct 字段）；`frontend/src/test/wails-mock-defaults.js` 对齐。
* 行为变更同步 `README.md`（确认是否需要更新）、`docs/spec/ai-structured-output.md` 或新专题文档补「补答续段」节、`AGENTS.md` 关键规则一行（≤250 字符，明细下沉 `docs/spec/`）。
* 不主动提交、不主动推送；完成后报告，提交由用户决定。

## 技术方案

### 决策总览

| 编号 | 决策 | 依据 |
|---|---|---|
| D1 | a 采用左侧栏 + 多选 AND + 清除按钮 | 用户确认；与 `AiFunctionPanel.vue:333` 现有 tag chips 语义一致 |
| D2 | b1 根因在前端编辑态回写，修复前端并统一校验/回读 | `AiFunctionConfigDialog.vue:559` `select()` 无条件覆盖；后端 `SaveAiFunctions` 为纯 `util.SaveJSON`，`migrateFunctions`/`validateFunctions`/`mergeMissingSeedSkills` 均不改写 `description` |
| D3 | b2 用 CSS 两行截断 + `title` 全文，不改数据 | 纯展示层问题，复用临时待办正文截断先例 |
| D4 | b3 用 `--resume` 补答续段，不移植 ChatService 持续会话 | `research/ai-function-interaction.md` §4；尊重 `docs/spec/ai-chat-service.md:12` 两服务职责边界 |
| D5 | b3 不新增 model 字段、不全局加 `--disallowedTools`、不做结构化选择题 | 用户确认 MVP 边界；避免影响现有 6 项与 `models.ts` 三处同步 |
| D6 | 不改 `D:\Program Files\WorkBench\data\` 安装目录 | 外部目录、程序可能正在运行、整体覆盖风险；验收由用户重新打包后确认 |

### a. 临时待办标签栏

`TempTodoPanel.vue` 单文件改造：根布局由单列改为「左标签栏 + 右内容区」flex；新增 `allTags`（含已完成，去重计数）、`selectedTags`、`noTagOnly` 三个响应式态；`toggleTag` 处理 AND 多选与「无标签」互斥；`clearTags` 只清标签不清关键词；`filteredTodos` 在现有关键词过滤之后追加标签 AND 判定。标签项与「清除」按钮带 `data-action`。窄窗口媒体查询把左栏改为顶部横向 chips。

### b1. 配置管理保存

`AiFunctionConfigDialog.vue`：抽出 `commitEditing()` 单点（把 `editing` + `addDirsText` + `tagsText` 归一化回写 `functions[sourceIdx]`），在 `select()` / `addNew()` / `removeSelected()` / `save()` / 弹窗关闭前统一调用；抽出 `validateAll()` 遍历 `functions` 逐项校验（含原始 JSON 错误基线），失败定位到「第 N 项 / 字段名」并保留弹窗；`doSave()` 成功后 `GetAiFunctions()` 回读比对关键字段再 `emit('saved')` + 关闭。补单测覆盖两条回归路径与校验拦截。

### b2. 长描述

`AiFunctionPanel.vue` `.ai-card-desc` 加 `-webkit-line-clamp: 2` + `display:-webkit-box` + `overflow:hidden`，模板加 `:title="f.description"`；`AiFunctionConfigDialog.vue` `.config-item-name` / `.config-item-id` 加单行省略。

### b3. 补答续段

后端：`app_ai.go` 新增 `RunAiAnswer(taskID, answer)`，校验 state 存在、`SessionID` 非空、非运行/排队/取消、`answer` 去空白非空；取消态经 `service.IsTaskCanceled(taskID)` 单独取（`AiTaskState` 无该字段且 `model/` 禁改）→ `RunStage(state.FunctionID, answer, state.SessionID)`。`service/ai_function.go` 另含两处审核收敛改动：`IsTaskCanceled` 查询、`buildClaudeArgs` 对 `--resume` 续段不追加 `--json-schema`。前端：`AiFunctionPanel.vue` 在任务 Tab footer 增加补答输入框，提交调 `RunAiAnswer`、按 `doRunFollowUp` 口径新开 Tab（`completion:'none'`）、失败经 `handleError` 统一提示并含「转到 AI 对话运行」引导；功能卡片增加「转到 AI 对话运行」写 `uiStore.todoPromptRequest`（纯 prompt 功能项写 `PromptTemplate`）。跨层：`App.js`/`App.d.ts` 两处、`wails-mock-defaults.js` 一处。

## 决策记录

**Context**：三项现象均由用户在实际使用中提出，且分属不同根因。b1 曾被怀疑为后端持久化或配置迁移问题，经逐行核实排除；b3 曾被怀疑为本仓配置缺少 `/release` 项，经用户提供打包版配置路径后确认该项存在且为无参数直跑。研究阶段评估了四种交互方案，其中「移植 ChatService 持续会话」会推翻已固化的两服务职责边界与分域解析器约定。

**Decision**：本轮采用「通用补答续段 + 引导兜底 + 失败边界最小防护」；a 采用左侧栏 AND 多选；b1 统一在前端修复编辑态回写与校验；b2 纯展示层截断。三项同一批次交付，b3 拆为独立实现单元但不拆任务目录。

**Consequences**：
* 优点：零 `model/` 结构变更、零新增事件前缀、零新 service、`web_serve.go applySink` 无需改动；`RunAiAnswer` 与既有 `RunAiFollowUp` 共用 `RunStage`，回归面可控。
* 风险：`--resume` 依赖 CLI 侧会话文件（跨机器/清理 `~/.claude` 后失效）；`--resume` + `--json-schema` 组合已由 `buildClaudeArgs` 在续段显式规避（参数组合可静态确认，CLI 实际输出表现仍待真机验证）；补答回合逐段归档会使历史记录与频次各 +1；`AskUserQuestion` 在 headless 下可能被 CLI 自动应答，本轮不全局禁用，按已知局限记录。
* 后续演进：若产品要求「运行中插话 + 工具审批弹窗 + 结构化选择题卡片」，应另立重构任务，不在本任务内局部移植 ChatService。

## 范围外

* 不改变临时待办的数据格式、保留策略（30 天 / 500 条）与 Markdown 导入解析规则。
* 不把 ChatService 持续会话移植进 `AiFunctionService`；不实现 `chat-question` 结构化选择题卡片、工具审批弹窗、运行中插话。
* 不改动 AI 对话面板既有 `chat-question` 协议语义；不新增面板、不改 `SIDEBAR_PANELS`。
* 不新增 `/release` 配置项、不做运行前参数化表单、不自动追加 `--yes`、不改 `.claude/skills/release/SKILL.md` 与 `scripts/release.sh`。
* 不处理本机三份 `ai_functions.json` 的合并/迁移；**不手改安装目录 `D:\Program Files\WorkBench\data\` 下的文件**。
* 不涉及素材管理、终端、浏览器通道安全等无关模块。

## 技术备注

### 勘察取证（2026-11-27）

| 主题 | 文件:行号 / 事实 |
|---|---|
| a 现状 | `TempTodoPanel.vue:491` `filteredTodos` 仅关键词；`:162`、`:252` 标签仅展示；`:503` `parseTags`；`model/temp_todo.go:8` `Tags []string` |
| b1 根因 | `AiFunctionConfigDialog.vue:559` `select()` 无条件深拷贝覆盖 `editing`；`:686` `save()` 只回写当前项；`:677` `collectErrors()`；`:744` `doSave()` 不回读 |
| b1 后端排除 | `app_ai.go:20` → `service/ai_function.go:211` 纯 `util.SaveJSON`；`:1002` `migrateFunctions` 只补三个字段；`:1097` `validateFunctions`；`:1064` `mergeMissingSeedSkills`；`model/ai_function.go:10` `Description`；`server/rpc.go:188` 反射绑定 |
| b2 现状 | `AiFunctionPanel.vue:71`、`:1024` `.ai-card-desc` 无截断；打包版 `workbench-release.description` 157 字、`absf-changelog` 94 字 |
| b3 现状 | `service/ai_function.go:1278-1283` stdin 写完即关；`:2115-2213` `pumpOutput` 见 `result` 即归档发 `done`；`AiFunctionPanel.vue:188-196` 输出区纯 `<pre>` |
| b3 先例 | `app_ai.go:155-194` `RunAiFollowUp`；`service/ai_function.go:1140` `RunStage`；`:1631` `buildClaudeArgs` 的 `--resume`；`:2271`/`:2317` 两个已上线后续段；`AiChatPanel.vue:1096-1111` `todoPromptRequest` 信箱 |
| `/release` 确认点 | `.claude/skills/release/SKILL.md:50-56` 请求确认版本；`scripts/release.sh:224-243` push 前 `read -p`；`--yes` 仅表示 skill 层已完成确认 |
| 配置现状 | 仓库 `data/ai_functions.json` v2/6 项；`build/bin/data/ai_functions.json` v1/4 项；**实际运行** `D:\Program Files\WorkBench\data\ai_functions.json` v2/8 项（含 `workbench-release`、`absf-changelog`） |
| 跨层同步 | `App.js:1013` `RunAiFollowUp`；`main.go:262` `RPCHiddenMethods` 不含 `RunAiFunction`/`RunAiFollowUp`；`frontend/src/test/wails-mock-defaults.js:889` 有 `RunAiFunction` 事件流、`:933` `GetAiTaskState` |

### 规范与测试

* 规范入口：`docs/agent-resources/conventions/coding-vue-style.md`、`coding-api-contracts.md`、`coding-error-handling.md`、`testing-strategy.md`。
* 深度契约：`docs/spec/cross-layer-contracts.md`（App 方法两处 / `models.ts` 三处）、`docs/spec/ai-chat-service.md`（职责边界）、`docs/spec/ai-structured-output.md`（`--resume`/seed 白名单）、`docs/spec/e2e-testing.md`（语义锚、mock 单一数据源、`EventsOn` 闭包）、`docs/spec/temp-todo.md`、`docs/spec/test-coverage-gate.md`、`docs/spec/frontend-visual-conventions.md`。
* 关键文件：`frontend/src/components/TempTodoPanel.vue`、`AiFunctionPanel.vue`、`AiFunctionConfigDialog.vue`、`AiFunctionRunner.vue`、`service/ai_function.go`、`app_ai.go`、`model/ai_function.go`。
* 相关单测：`frontend/src/components/__tests__/TempTodoPanel.spec.js`、`AiFunctionConfigDialog.spec.js`、`AiFunctionPanel.spec.js`、`service/ai_function_test.go`、`service/ai_function_delegates_test.go`。
* AGENTS.md 相关钩子：E2E 语义锚（`data-action`）、Wails 事件 `EventsOn` 闭包注销、`util.SaveJSON` 原子写、`RPCHiddenMethods` 清单、覆盖率分层门禁；本次不新增面板，无需「面板四处同改」。

## 研究引用

* [`research/ai-function-interaction.md`](research/ai-function-interaction.md) — 已完成：四种交互方案逐行取证与影响面评估；推荐「`--resume` 补答续段」主干 +「运行前参数化确认」先行 +「引导到 AI 对话」兜底，不建议持续会话移植。本任务按用户决策收敛为「补答续段 + 引导兜底 + 失败边界」。**该研究文档 §10「本轮决策反转」列出三处与最终实现相反的建议，不得作为实现依据**。

## 总结

三项优化的根因与边界均已锁定：a 为纯前端布局与筛选语义扩展；b1 为前端编辑态回写缺陷（后端已排除）；b2 为纯展示层截断；b3 为一次性 stdin 执行模型的结构性缺口，采用通用补答续段在应用层补齐，不触碰 `model/` 结构与既有服务职责边界。所有验收以仓库内代码为准，打包版配置仅用于复现取证，验收由用户重新打包后确认生效。
