# AI 结构化输出契约（--json-schema 方案）

> 跨层契约：AI 功能项结构化输出链路。新增需结构化输出的 AI skill（候选数组/问题清单/表单数据等）必知。

## 背景

WorkBench AI 功能（`AiFunctionService.RunStage`）起 claude 子进程走 `--output-format stream-json --verbose`，输出经 `ai-task:output` 流式推送 + `ai-task:done` 全量落盘。PR1 引入结构化输出需求（AI 提交信息生成要候选数组、AI 代码审查要问题清单 JSON），claude CLI 的 `--json-schema` flag 提供 tool use 强制结构化能力。

## 实测结论（2026-09-15，claude 2.1.158）

- `stream-json --verbose --json-schema '<schema>'` 组合通过：result 事件含 `structured_output` 字段，严格符合 schema
- `structured_output` 与自由文本 `result` **解耦**：自由文本带 markdown 包裹（如 `**7**`）不影响结构化输出正确性 —— 方案 A（prompt 约束 JSON + 后端容错解析）会被 markdown 包裹破坏，方案 C（`--json-schema`）不会
- stop_reason=`end_turn` 非 tool_use，structured_output 不依赖特定 stop_reason
- `--print` + `stream-json` 硬性要求 `--verbose`（`buildClaudeArgs` 已加）

## 跨层字段链路

```
AiFunction.OutputSchema (json.RawMessage, 配置层)
  ↓ buildClaudeArgs：主段（resumeSessionID 为空）且 OutputSchema 非 nil 时追加 --json-schema <schema>
claude 子进程
  ↓ result 事件 structured_output 字段
streamEvent.StructuredOutput (json.RawMessage, service/ai_function.go)
  ↓ parseStreamLine 第 5 返回值
aiTaskRuntime.structuredOutput (service 缓存)
  ↓ pumpOutput 末尾构造 + GetAiTaskState 透传
AiTaskRunResult.StructuredOutput (done 事件 payload)
AiTaskState.StructuredOutput (GetAiTaskState 返回)
  ↓ Wails 事件/方法 IPC
frontend/wailsjs/go/models.ts: AiTaskState.structuredOutput (any)
wails-mock-defaults.js: done payload structuredOutput (测试单一数据源)
```

## 新增结构化 AI skill 步骤

1. **model**：`AiFunction.OutputSchema` 字段已存在（json.RawMessage，`omitempty`），配 JSON schema 字面量
2. **service**：`buildClaudeArgs` 在主段（`resumeSessionID == ""`）自动追加 `--json-schema`（OutputSchema 非 nil），`parseStreamLine` 自动提取 `structured_output` —— **零新增 service 代码**；`--resume` 续段一律不追加该 flag（见 §1.5）
3. **wailsjs**：`AiFunction.outputSchema` / `AiTaskState.structuredOutput` 字段已同步（models.ts）；若新增 struct 字段须同步 `frontend/wailsjs/{App.js,App.d.ts,models.ts}` 三处（见 [cross-layer-contracts.md](cross-layer-contracts.md)）
4. **前端消费**：`AiFunctionPanel.vue` 的 `onDone` 读 `result.structuredOutput` 渲染结构化面板（按功能定制：候选列表 / 问题清单 / 表格）；**PR1 只搭链路不消费，消费在 PR2/PR3**
5. **测试**：`wails-mock-defaults.js` 的 done payload 加 `structuredOutput` 字段（单一数据源，vitest/E2E 共用）
6. **seed skill 合并白名单**：新增 skill 须在 `mergeMissingSeedSkills`（service/ai_function.go）的白名单数组加入其 ID，否则 PR1 前已建 `data/ai_functions.json` 的老用户配置不含该 skill，`RunAiFunction` 报「AI 功能 <id> 不存在」。详见下方「seed skill 合并白名单」节。

## seed skill 合并白名单

### 背景

`defaultAiFunctions()` 内置 skill 配置（speech-doc / weekly-report / meeting-book / meeting-list / commit-message / code-review）。`LoadAiFunctions` 对已存在配置走 `migrateFunctions`（补字段）+ `validateFunctions`（校验），但**不按 ID 合并新 seed skill**。PR1 前已建 `data/ai_functions.json`（仅含 4 项原 skill）的用户升级后，`commit-message` / `code-review` 缺失，`RunAiFunction` 报「AI 功能 commit-message 不存在」。

### 契约

- 新增 seed skill **必须**加入 `mergeMissingSeedSkills` 的白名单数组，否则老用户配置不合并
- 白名单仅含 epic 交付物：`["commit-message", "code-review"]`
- **旧 seed skill（speech-doc / weekly-report / meeting-book / meeting-list）不进白名单** —— 用户可能故意删除，不加回尊重用户删除决策
- 用户已存在同 ID 项（含自定义 Name/Params）**不覆盖**，尊重用户自定义
- seed 按 ID 索引 `map[string]*model.AiFunction` O(1) 查表，非线性扫 `defaultAiFunctions`
- 合并后 `changed=true`，`LoadAiFunctions` 落盘条件 `migrated || len(invalidIDs) > 0 || seedMerged` 触发落盘，下次加载直读

### 签名

```go
// mergeMissingSeedSkills 按 ID 合并白名单内缺失的 seed skill。
// 白名单 = epic 交付物（commit-message/code-review）。
// 用户已存同 ID 项不覆盖；旧 seed skill 不进白名单尊重删除决策。
// 返回合并后的 funcs 与是否发生合并。
func mergeMissingSeedSkills(funcs []*model.AiFunction) ([]*model.AiFunction, bool)
```

### 验证矩阵

| 条件 | 行为 | changed |
|---|---|---|
| 老配置（4 项原 skill，缺 epic skill） | 追加 commit-message/code-review | true |
| 全量配置（6 项） | 不变 | false |
| 用户删了 meeting-book（5 项含 epic skill） | meeting-book 不加回 | false |
| 用户自定义 commit-message（ID 同字段改） | 不覆盖 | false |
| 部分缺项（有 commit-message 缺 code-review） | 仅补 code-review | true |

### Wrong vs Correct

#### Wrong
```go
// 全量同步 defaultAiFunctions —— 用户故意删过的 skill 被加回
func mergeMissingSeedSkills(funcs []*model.AiFunction) ([]*model.AiFunction, bool) {
    defaults := defaultAiFunctions()
    // 遍历 defaults 全追加缺失项，无视用户删除决策
}
```

#### Correct
```go
// 白名单仅 epic 交付物，尊重用户删除/自定义
var seedMergeWhitelist = []string{"commit-message", "code-review"}

func mergeMissingSeedSkills(funcs []*model.AiFunction) ([]*model.AiFunction, bool) {
    existing := make(map[string]bool, len(funcs))
    for _, fn := range funcs {
        if fn != nil && fn.ID != "" {
            existing[fn.ID] = true
        }
    }
    seedByID := make(map[string]*model.AiFunction)
    for _, fn := range defaultAiFunctions() {
        seedByID[fn.ID] = fn
    }
    changed := false
    for _, id := range seedMergeWhitelist {
        if !existing[id] {
            if seed, ok := seedByID[id]; ok {
                funcs = append(funcs, seed)
                changed = true
            }
        }
    }
    return funcs, changed
}
```

### 测试

- `service/ai_function_seed_merge_test.go`：6 单测覆盖验证矩阵全 5 行 + 端到端集成（老 4 项配置经 `LoadAiFunctions` → 6 项 + 落盘 + 二次加载稳定）
- 断言点：合并后 funcs 含白名单 skill、用户自定义项原字段未变、meeting-book 未加回、`changed` 返回值正确

## 纯 prompt 模式（Command 空 + PromptTemplate 驱动）

- AI 功能项支持纯 prompt 模式：`Command` 空 + `Params.PromptTemplate` 驱动，`Cwd` 空继承父进程目录。
- `validateFunctions` 校验放宽为 Command 与 PromptTemplate **至少一非空**。
- 斜杠命令 skill（Command 非空）与纯 prompt skill（如 AI 提交信息生成/代码审查）两类并存。
- 纯 prompt skill 经 `BuildStagePrompt` form 模板 `{{key}}` 占位注入 diff/历史等参数。

## 模板占位符默认值（`{{名称:默认值}}`）

`renderPrompt` 解析式替换（正则 `\{\{([^{}\r\n]+)\}\}` + `ReplaceAllStringFunc`），与前端提示词面板同一套语法与未填语义（详见 [prompt-library.md](prompt-library.md) §2）：

- 名称与默认值以**首个半角冒号**分隔，两者去首尾空白；名称 ≤30 码点、默认值 ≤200 码点，超限整段按普通文本处理；
- 三级回退：参数值（`TrimSpace` 后非空，输出保留原内容）→ 该名称首个非空默认值 → 保留整段原样；
- `parsePromptPlaceholders` / `promptDefaultsByName` 为解析单点（同名首次为准）；
- **form Required 校验放行**：参数为空但模板中该 key 有非空默认值时视为已满足（`promptDefaultsByName` 命中）；
- **file / text 单字段模式不扩展默认值语义**：参数值仍必填，模板默认值不替代必填校验（回归测试 `TestBuildStagePrompt_FileRequiredIgnoresDefault`）；
- `BuildFollowUpPrompt` 二级「无残留 `{{`」判定沿用——默认值替换后产物无 `{{` 可正常采用。

## 独立生成链路（自然语言生成配置草稿，2026-11-24）

配置管理弹窗「✨ 自然语言创建」复用结构化输出能力，但走**独立同步链路**，与 RunStage 的任务链路互不影响：

- 入口：`App.GenerateAiFunctionDraft(req)` / `App.CancelAiFunctionDraft()` / `App.GetDiscoveredSkillsIn(dir)`，三者均为纯桌面能力，已加入 `main.go` 的 `RPCHiddenMethods`（会拉起本地 claude 子进程并扫描本地目录）。
- service：`AiFunctionService.GenerateAiFunctionDraft` 构造临时 `AiFunction`（固定 `OutputSchema = aiFunctionDraftSchema`、超时 2 分钟），复用 `claudeCommandResolver` / `buildClaudeArgs` / `parseStreamLine`，同步读到进程结束并取 result 事件的 `structured_output`。
- **安全加固（生成只产出 JSON）**：
  - 权限模式 `default`（非 `bypassPermissions`，集成测试已验证与 `--json-schema` 组合可用）+ 显式 `--disallowedTools Write,Edit,MultiEdit,NotebookEdit,Bash,BashOutput,KillBash,KillShell` 双保险，禁止写文件/执行命令（参数组装单点 `draftClaudeArgs`）。
  - 生成进程 cwd = 应用数据目录（`draftRunDir`，目录不存在则空继承父进程），**不使用用户所选 cwd**——用户目录只用于收集候选 skill 并写入 prompt。
  - prompt 拼接前对 skill `Name/Description/Command` 等外部元数据做单行折叠（换行折叠为空格）与 500 字符截断（`sanitizePromptField`），防注入破坏规则段落。
  - `exec.CommandContext` 定制 `cmd.Cancel = killProcessTree(cmd)`，取消/超时整树终止不留 MCP 子进程孤儿。
  - 输出读取：`scanner.Err()` 显式判定（单行超 4MB / 管道中断 → 先整树杀再 Wait，返回可读错误而非静默走到超时）；`cmd.Start()` 失败关闭两端管道；stderr 诊断行单行 500 字符 + 最多 20 行 + 汇总 2000 字符截断。
- **超时起算**：先取 `concurrencySem` 槽位、后 `context.WithTimeout`（与 RunStage 对齐），排队等待不侵蚀 2 分钟生成预算；排队阶段经基础 ctx 仍可取消。
- **隔离纪律**：不注册任务、不发 `ai-task:*` 事件、不写任务输出文件、不进历史；并发受全局 `concurrencySem` 约束。
- 取消面：`draftMu` 保护 `draftCancel` + `draftSeq` 代次；重入会取消上一轮，defer 按代次清理（第一轮不得清掉第二轮 cancel），取消/超时翻译为「生成已取消」/「生成超时」。
- 结果规范化（纯函数 `buildAiFunctionDraftResult`）：
  - 用户指定 skill 优先（未命中候选仍采用并告警）、模型自选 command 未命中候选仅告警、ID 冲突加 `-2`/`-3` 后缀、字段缺省回退默认值，最终过 `validateFunctions`。
  - **参数模板校验**：`form` 类型必须有非空 `promptTemplate`；有 command 无模板时降级 `type:"none"` 并告警，无 command 无模板则阻断报错。`file`/`text` 无模板仍可运行（BuildStagePrompt 会把参数拼到 command 尾部），不强制。
  - **skill + 模板一致性**：command 非空且模板非空时，模板未包含该 command 则自动前置 `<command> ` 并告警（运行期有模板只渲染模板、不会自动拼 command，否则「配置写着 skill、运行时不调用」）。
  - 未知 `permissionMode` / `completion` / 参数类型回退默认并告警；高级字段（env/mcp/addDirs/followUps/outputSchema）非空时逐项写入警告提示确认。
- **只读避让**：`App.collectAiFunctionIDs` 走 `AiFunctionService.ExistingFunctionIDsReadOnly`（直接读文件 + 内存迁移，不走 `LoadAiFunctions`），避免 seed 合并/损坏回种写盘，保持「生成不落盘」。
- 前端只渲染草稿（字段 + 警告），「填入配置」作为新增项回填现有表单，不落盘；关闭/取消中止在途生成。

## 通用补答续段（`RunAiAnswer`，2026-11-27）

**结论**：任务 `done` 后用户可直接在任务 Tab「继续回答」提交任意文本，后端 `App.RunAiAnswer(taskID, answer)` 复用 `GetAiTaskState` 取到的 `SessionID`，经 `RunStage(functionID, answer, sessionID)` 以 `--resume` 新开一段；**不要求预定义 `FollowUps`、不新增 `model/` 字段、不新增错误码与事件前缀**。补答只恢复会话上下文，**不等于批准**，不自动放行确认类操作、不追加 `--yes`。

**2026-11-27 审核收敛（两项）**：① 取消态不在 `AiTaskState` 内（`model/` 禁改），由 `service.IsTaskCanceled(taskID)` 单独取终态并传入校验纯函数，浏览器通道绕过前端守卫同样受约束；② `buildClaudeArgs` 对 `--resume` 续段不追加 `--json-schema`，避免配 `OutputSchema` 的功能项补答结果被导向结构化输出工具、导致补答 Tab 无可见输出。

`RunAiAnswer` 与 `RunAiFunction` / `RunAiFollowUp` 一致，不列入 `main.go` 的 `RPCHiddenMethods`（该清单只收隐藏红线与纯桌面能力；补答属同步后续段链路，屏蔽会改变浏览器通道既有行为），与 `AGENTS.md` 关键规则行「禁入 `RPCHiddenMethods`」对应。

### 1.1 与 `RunAiFollowUp` 的差异

| 维度 | `RunAiFollowUp` | `RunAiAnswer` |
|---|---|---|
| 触发内容 | 功能项 `FollowUps` 中按 `followUpID` 命中的预定义后续段 | 用户任意文本，不查配置、不渲染模板 |
| prompt 来源 | `BuildFollowUpPrompt` 渲染 `PromptTemplate` 与 `Input` 参数 | `strings.TrimSpace(answer)` 原文直接作为 prompt |
| 会话 | 两者均取 `state.SessionID` 走 `--resume`，同属 `RunStage` 逐段执行链 | 同左 |
| 前端入口 | 已配置后续段按钮 | 任务 Tab footer「继续回答」输入框 |

两入口并存，会议表格视图隐藏 followup-bar 的现状不变；`EventsOn` 闭包注销、`ai-task:*` 按 taskId 分流沿用既有约定。

### 1.2 校验与失败边界

校验收口在包级纯函数 `validateAiAnswer(state, canceled, answer)`，拒绝即在 `RunStage` 之前返回，不启动 claude 子进程。`canceled` 由 `service.IsTaskCanceled(taskID)` 提供，弥补 `AiTaskState` 无取消字段的契约缺口：

| 条件 | 错误文案要点 | 前端处置 |
|---|---|---|
| `state == nil`（任务不存在或 Tab 关闭后 runtime 已删） | 无法继续回答，引导「转到 AI 对话运行」 | 启动阶段统一提示（文案含兜底引导） |
| `state.SessionID == ""`（主段无输出即失败） | 原任务无会话 id，无法继续回答 | 同上 |
| `state.Running` 或 `state.Queued` | 请等待结果 | 保持等待，不重复提交 |
| `canceled == true`（已取消任务 runtime 仍在册） | 任务已取消，无法继续回答 | 同上；前端 `canAnswer` 亦有 `!t.canceled` 守卫 |
| `answer` 去空白后为空 | 回答内容不能为空 | 提交禁用 / 提示 |
| `--resume` 会话失效、补答段超时/取消/排队 | `RunStage` 原有错误链 | 运行期由 Tab 内 `error-text` 显示明确错误，引导入口为功能卡片常驻按钮 |

**处置口径**：五类预期拒绝均为 `fmt.Errorf` 裸错误（无 `code`），经 `ErrorFormatter → handleError` 统一走 error 分支；「转到 AI 对话运行」引导来自前端 `handleError` 的 prefix 与 `validateAiAnswer` 的部分错误文案，不做按 code 的差异化分流，也不新增错误码。补答段运行期失败不再另弹提示，避免与启动阶段文案重复。前端 `canAnswer` 另有 `!t.error` 守卫，主段失败时隐藏补答入口，与 `followup-bar` 口径一致。

### 1.3 范围与触发

- **触发**：新增 App 绑定方法 `RunAiAnswer`（API 签名变更），按本仓两级分流固化可执行契约。
- **范围**：`app_ai.go` → `service.AiFunctionService.RunStage` → `ai-task:*` 事件 → `AiFunctionPanel.vue`；同步 `App.js` / `App.d.ts` 两处与 `wails-mock-defaults.js`。审核收敛后另含 `service.IsTaskCanceled` 与 `buildClaudeArgs` 的续段分支。
- **不改**：`model/` 导出 struct、`main.go` 的 `RPCHiddenMethods`、`model/app_error.go` 错误码表、`.claude/skills/release/SKILL.md`。

**纯桌面能力例外判据**：`RunAiAnswer` 会拉起本地 claude 子进程，但未列入 `RPCHiddenMethods`，理由是它与 `RunAiFunction` / `RunAiFollowUp` 同属同步续段链路，屏蔽会改变浏览器通道既有行为；`AGENTS.md` 既有「新增纯桌面数据面方法同步 `RPCHiddenMethods`」钩子针对隐藏红线与数据面方法，本链路属明确例外。

### 1.4 签名

| 层 | 签名 |
|---|---|
| Go App | `func (a *App) RunAiAnswer(taskID, answer string) (string, error)` |
| 校验纯函数 | `func validateAiAnswer(state *model.AiTaskState, canceled bool, answer string) error` |
| service（审核新增） | `func (s *AiFunctionService) IsTaskCanceled(taskID string) bool` |
| service（既有） | `func (s *AiFunctionService) RunStage(functionID, prompt, resumeSessionID string) (string, error)` |
| wailsjs | `RunAiAnswer(arg1: string, arg2: string): Promise<string>`（`App.js` / `App.d.ts`） |
| 前端调用 | `RunAiAnswer(t.taskId, answer)`；`answer` 已在前端 `trim`，后端 `RunAiAnswer` 再 `TrimSpace` 二次归一 |

### 1.5 契约

| 项 | 契约 |
|---|---|
| 请求 | `taskID` 为已完成主段任务 id；`answer` 为用户任意文本，去空白后**原样**作为 prompt（不渲染 `PromptTemplate`、不拼接 `Command`、不追加 `--yes`） |
| 响应 | 新任务 id（string）；输出经 `ai-task:queued/started/output/done` 按新 `taskId` 分流 |
| 会话 | `state.SessionID` → `buildClaudeArgs` 追加 `--resume <sid>`；新段 `SessionID` 由 `result` 事件刷新并写入归档 |
| 续段结构化输出 | `buildClaudeArgs` 仅在 `resumeSessionID == ""`（主段）追加 `--json-schema`；补答/后续段为自由文本问答、前端只渲染流式文本，续段带该 flag 会导致输出不可见 |
| 取消态 | `AiTaskState` 无 `Canceled` 字段；`service.IsTaskCanceled` 持锁读运行期 `task.canceled`，已清理任务返回 false（此时 `state == nil` 分支已拒绝） |
| 前端新 Tab | `completion:'none'`、`prompt:answer`、`sessionId:''` 初值、`followUps` 取功能项配置，字段对齐 `doRunFollowUp` |
| 配置与 env | 无新增配置 key、无新增 env key、`AiFunctionsConfig` schema v2 不变 |

### 1.6 校验与错误矩阵

完整条件与文案见 1.2 表；本节固定**断言锚点**，防止校验被绕过后仍启动进程：

| 条件 | 必须成立的行为 | 断言点 |
|---|---|---|
| `state == nil` | `RunStage` 短路，返回含「转到 AI 对话运行」的错误 | 配置文件未被创建、`GetConcurrencyStatus()` 为 0/0 |
| `state.SessionID == ""` | 同上短路 | 错误文案含「无会话 id」 |
| `Running` / `Queued` | 短路，提示等待 | 无新任务 id |
| `canceled == true` | 短路，提示「任务已取消」 | `validateAiAnswer` 用例传入 `canceled=true` 且 `SessionID` 非空 |
| `answer` 去空白为空 | 短路，提示「回答内容不能为空」 | 前端提交按钮 disabled |
| `--resume` 会话失效 | `RunStage` 原有错误链上抛 | 启动阶段统一提示；运行期由 `error-text` 显示明确错误 |

### 1.7 正反用例

| 档 | 输入 | 期望 |
|---|---|---|
| Good | 主段 `done` + `sessionId` 非空 + 答案「确认版本 1.17.0」 | 返回新 taskId，新 Tab 显示 `--resume` 续段输出，原 Tab 保留 |
| Base | 主段失败且无 `sessionId` | 明确拒绝并引导「转到 AI 对话运行」，不启动进程 |
| Bad | 运行中重复提交 / 关闭 Tab 后补答 / 把补答当批准自动追加 `--yes` | 前两者被守卫拒绝，第三者**禁止实现**（push 不可逆） |

### 1.8 测试要求

| 层 | 文件 | 断言点 |
|---|---|---|
| Go | `app_ai_answer_test.go` | `validateAiAnswer` 八分支（含已取消且有 `SessionID`）；`RunAiAnswer` 未知任务短路后配置文件不存在、并发计数为 0 |
| service | `service/ai_function_structured_test.go` | `OutputSchema` 非空 + `resumeSessionID` 非空时保留 `--resume <sid>` 且**不**追加 `--json-schema` |
| 前端 | `AiFunctionPanel.spec.js` | 入口显隐（含失败态）、空答案禁用、在途仅调用一次、新 Tab `completion==='none'`、失败提示含引导文案、引导按钮写 `todoPromptRequest` 且 `@click.stop`、纯 prompt 功能项引导写入 `PromptTemplate` |
| 前端 | `AiFunctionConfigDialog.spec.js` | 回读校验覆盖非 `description` 字段、原始 JSON 非法结构归一化、关闭重开可见落盘值 |
| E2E mock | `wails-mock-defaults.js` | 基础表登记 `RunAiAnswer` 供 vitest 全局兜底（返回值对齐 Go `string`）；补充表登记事件描述符，其 `ai-task:done` payload 对齐 `model.AiTaskRunResult`、`sessionId` 非空 |
| 门禁 | 仓根 / `frontend/` | `go vet ./...`、`go test ./...`、`npm run build`、`npm test` 全绿 |

**覆盖边界**：`RunAiAnswer → RunStage → buildClaudeArgs` 的 `SessionID` 传参链由 `app_ai.go` 静态契约保证；成功路径会真实启动 claude 子进程，不在单测内覆盖，参数组装层由 service 用例断言。

### 1.9 正反写法

**错误写法**

```go
// 把用户补答当作批准，自动放行不可逆操作
return a.aiFuncSvc.RunStage(state.FunctionID, answer+" --yes", state.SessionID)
```

**正确写法**

```go
if err := validateAiAnswer(state, a.aiFuncSvc.IsTaskCanceled(taskID), answer); err != nil {
    return "", err
}
return a.aiFuncSvc.RunStage(state.FunctionID, strings.TrimSpace(answer), state.SessionID)
```

补答只恢复会话上下文，**不等于批准**；`/release` 的 push 仍须用户显式确认。

## 约束

- `OutputSchema` 可选（nil 不加 `--json-schema` flag），兼容现有非结构化 skill 零回归；**仅主段追加**，续段（`--resume`）为自由文本问答不追加（见 §1.5）
- `structured_output` 仅在 result 事件出现（流式过程无法增量渲染 JSON）—— 流式 `assistant` 文本增量照推前端展示进度，完成后渲染结构化面板
- `structured_output` 解析在后端（`parseStreamLine` 提取为 `json.RawMessage` 透传），前端只渲染不解析
- `structured_output` 为空（未配 OutputSchema 或 result 无该字段）时 `json.RawMessage` 为 nil，前端判空降级展示原始文本

## 关键文件

| 文件 | 符号 | 说明 |
|---|---|---|
| model/ai_function.go | `AiFunction.OutputSchema` | struct 字段 |
| model/ai_function.go | `AiTaskRunResult.StructuredOutput` / `AiTaskState.StructuredOutput` | struct 字段 |
| service/ai_function.go | `buildClaudeArgs`（追加 `--json-schema`） | 主任务参数组装 |
| service/ai_function.go | `streamEvent.StructuredOutput` / `parseStreamLine` 第 5 返回值 | 结构化输出解析 |
| service/ai_function.go | `mergeMissingSeedSkills`（seed skill 合并白名单） | 老配置补齐 |
| service/ai_function.go | `aiFunctionDraftSchema` / `GenerateAiFunctionDraft` / `CancelAiFunctionDraft` / `buildAiFunctionDraftResult` / `runDraftClaudeProcess` / `draftClaudeArgs` / `ExistingFunctionIDsReadOnly` / `sanitizePromptField` | 草稿生成与安全加固单点 |
| model/ai_function_draft.go | `AiFunctionDraftRequest` / `AiFunctionDraftResult` | struct |
| service/ai_function.go | `aiTaskRuntime.structuredOutput` / `pumpOutput` 缓存 / `GetAiTaskState` 透传 | 任务态透传 |
| frontend/wailsjs/go/models.ts | `AiFunction.outputSchema` / `AiTaskState.structuredOutput` | 字段同步 |
| frontend/src/test/wails-mock-defaults.js | done payload `structuredOutput` | 测试单一数据源 |

## 相关

- [cross-layer-contracts.md](cross-layer-contracts.md) — wailsjs 三处同步规则
- [logging-and-errors.md](logging-and-errors.md) — AI 功能错误链路
- research/claude-cli-structured-json.md — 三方案对比 + 实测证据
