# ACP P1 对话内委派与幂等 requestId 实现

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | 设计契约（输入材料） |
| 4 | 前置条件（Spike 已通过） |
| 5 | Requirements（实现顺序 8 阶段） |
| 6 | Acceptance Criteria |
| 7 | 硬边界与实现纪律 |
| 8 | Definition of Done |
| 9 | Out of Scope |
| 10 | Technical Notes |

## 1. 摘要

本任务在 ACP P0 契约预埋之上实现「对话内委派与幂等 requestId」的最小闭环：通过 `--mcp-config` 本地 stdio MCP server 暴露 `delegate_task` / `task_status` / `task_cancel` 三个工具面，以调用方稳定 `requestId` 保证重试幂等，复用 P0 已落地的父子投影、`eventSeq`、`workState`、`stopReason` 与 `sessionId` 事件维度。设计契约来自归档 PRD 与两份 research；前置门槛「三者参数组合 Spike」已通过。本轮按 8 个依赖阶段实现，每个 PR 完成后停下报告，不主动 commit；完成后确认是否需要更新 README.md，由用户决定提交与归档时机。

## 2. Goal

把归档 PRD 的八项已确认决策（全部 A）从设计落到代码：保持 `claude stream-json` 通道与 `AiFunctionService` 零改动，新增真实委派工具面与内存幂等表，实现独立子会话运行、精确取消级联、事件二维判别、子问题与审批上下文、子成本隔离展示、前端入口与 E2E 语义锚，以及跨层契约同步与分层测试门禁。

## 3. 设计契约（输入材料）

| 材料 | 路径 | 作用 |
|---|---|---|
| 归档 PRD | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` | 八项决策、第 9 节技术方案（工具面/幂等/运行模型/事件判别/问题审批/成本/前端/锁评估/跨层同步/测试）、ADR 与验收标准，为实现契约真相源 |
| 后端 research | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/research/p1-backend-tool-surface.md` | `--mcp-config` 先例、control 通道边界、`requestId` 幂等表推导、子会话进程模型、成本取数、跨层同步判定与未确认项 |
| 前端 research | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/research/p1-frontend-entry-and-e2e.md` | 前端入口、分桶渲染、问题卡片应答路径、E2E 语义锚与 mock 单一数据源取证，含现有下标断言冲突点 |
| Spike 结论 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-spike/spike-conclusion.md` | 前置门槛证据：`--mcp-config` + 长驻 `stream-json` + `--permission-prompt-tool stdio` 三问全 PASS |

## 4. 前置条件（Spike 已通过）

Spike 归档结论（`.trellis/tasks/archive/2026-12/12-09-acp-p1-spike/spike-conclusion.md`）三问全部 PASS：

- Q1：`buildChatArgs` 追加 `--mcp-config` 后，claude 长驻 `stream-json` 进程正常启动、MCP server `connected`、三轮 stdin 持续接收、进程 exit 0。
- Q2：`--permission-prompt-tool stdio` 与 `--mcp-config` 同时生效，同一进程收到 2 次 `can_use_tool`（含 MCP 工具自身），审批闭环无干扰。
- Q3：MCP server 日志有 `tools/call`、stdout 有 `tool_use`/`tool_result`，Go 驱动读到 `pong: hello-spike`。
- 实测注意：本机加载多个全局 MCP server 与插件，启动到 `system/init` 超过 150 秒；实现阶段设置启动超时须留余量。
- 从 agent 会话内 spawn claude 子进程须剔除宿主 `CLAUDECODE`/`CLAUDE_CODE_*` 变量并注入 settings env（见 `docs/agent-resources/troubleshooting/claude-integration-test-env.md`）。

## 5. Requirements（实现顺序 8 阶段）

按依赖顺序实施；**每个 PR 完成后停下来报告，不主动 commit，不主动进入下一阶段的实现**。

| 阶段 | 内容 | 关键契约（源自 PRD 第 9 节） |
|---|---|---|
| 1 | 后端基础设施 | `buildChatArgs` 增 `--mcp-config`；本地 MCP server 骨架（独立服务边界，不复用 `AiFunctionService` 代码）；三个工具面 `delegate_task`/`task_status`/`task_cancel`；`ChatService` 内存幂等表 `delegations map[requestId]*delegationRecord`，键 = `requestId`，同参重试返回同一 durable work、参数冲突返回 `E_CHAT_DELEGATE_CONFLICT` |
| 2 | 子会话运行 | 每子会话一个独立 `chatSessionRuntime` + `spawnSessionProcess`；父子公告走 `announceSubagent` 单点；父取消仅级联「排队中或 `requires_action`」的直接子；槽位触顶返回 `E_CHAT_PROCESS_LIMIT`；防环复用 `clearSubagentProjectionLocked` 思路 |
| 3 | 事件与判别 | `chat-task:*` 载荷增基础 `string` 字段 `requestId`，仍走 `emitChatTaskEvent` 统一出口；前端按 `requestId` + `eventSeq` 二维键判别（`<=` 忽略 / `>` 应用 / 回退新纪元）；`GetChatTaskState`/`ListChatActiveTasks` 回传子轮次真实 `sessionId` 以支持状态恢复 |
| 4 | 问题与审批 | 子问题卡片回填父会话、锚 `data-source-session-id`，但应答走新增子会话应答方法（按 `childSessionId` + `requestId` 路由），**禁走 `runChat`**；`settleApprovals` 在子会话上下文闭环；`model.ChatApprovalRequest` 增来源会话基础 `string` 字段供弹窗显示，父仅见提醒不可代答 |
| 5 | 成本 | 子 result 行解析 `total_cost_usd` 仅用于子卡片展示；子 token 从独立 transcript 读取，父 `ContextTokens` 与父/M4 成本不累加；单测注入真实数据做可证伪断言（父不变、子卡片显示 0.75） |
| 6 | 前端 | AI 对话输入底栏 `data-action="delegate-task"` 入口 + 斜杠补全；复用 `subagentSessions` 与 `displayMessages` 按 `sessionId` 分桶；E2E 从 `fixtures.js` 引入 `{ test, expect }`，mock 单一数据源 `wails-mock-defaults.js`，禁 `waitForTimeout`/`findAll(...)[n]`/`td.nth(n)`，新增 spec 目录同步 vitest `test.exclude` |
| 7 | 跨层同步 | `model/` 导出 struct 与 App 新方法的 `frontend/wailsjs/` 三处同步；`E_CHAT_DELEGATE_CONFLICT`/`E_CHAT_DELEGATE_NOT_FOUND` 三处同步（`model/app_error.go`、`frontend/src/utils/error.js`、`docs/spec/logging-and-errors.md`）；`ChatCliInfo.capabilities.subagents` 置 true 并同步 `models.ts`；`applySink` 仅复核、`WSHub seq` 不改、新方法不入 `RPCHiddenMethods` |
| 8 | 测试 | 后端单测（工具面/幂等/级联/成本）、前端单测（二维判别/恢复/子会话路由）、E2E（语义锚）、事件恢复（跨进程重放 vs 旧帧补发）、成本聚合可证伪验证；后端分层覆盖率门禁与前端 ≥70% 硬门禁保持 |

## 6. Acceptance Criteria

- [ ] 阶段 1–8 按依赖顺序实现；每阶段完成即停下报告，未主动 commit。
- [ ] `claude stream-json` 通道与 `AiFunctionService` 保持零改动；委派事件全部经 `emitChatTaskEvent` 统一出口。
- [ ] `applySink` 仅复核、`WSHub seq` 不改、不实现 P2 范围（worktree / 多 provider / task DAG）。
- [ ] `requestId` 内存态幂等：同参重试不新建子任务，参数冲突返回 `E_CHAT_DELEGATE_CONFLICT`，查无返回 `E_CHAT_DELEGATE_NOT_FOUND`。
- [ ] 父取消仅级联「排队中或 `requires_action`」的直接子；不等待的后代继续；槽位触顶返回 `E_CHAT_PROCESS_LIMIT`。
- [ ] 事件载荷 `requestId` 为基础 `string`；前端二维判别与跨进程新纪元语义符合 PRD 9.4 节。
- [ ] 子问题按子会话路由应答，审批在子会话上下文闭环；父不可代答。
- [ ] 子成本只展示不进父/M4；子 token 独立 transcript 隔离且有可证伪测试。
- [ ] 跨层同步逐项落地：wailsjs 三处、错误码三处、`subagents` 置 true；`applySink` 复核记录留痕。
- [ ] 测试覆盖后端/前端/E2E/恢复/成本，覆盖率门禁达标。
- [ ] 完成后确认是否需要更新 README.md，由用户决定提交与归档时机。

## 7. 硬边界与实现纪律

- **不替换** `claude stream-json` 通道，不接入 ACP JSON-RPC 传输。
- **不修改** `AiFunctionService`；本地 MCP server 是独立服务边界，不复用其代码。
- 事件**必须**走 `emitChatTaskEvent` 统一出口，锁序 `eventEmitMu → s.mu → emitCurrent` 不变；公告先于子事件。
- `applySink` **仅复核不新增行**（事件全部经既有 `ChatService` sink）；`server/ws.go` 的 `Emit` / 广播 / 环形缓冲 `seqMu` 锁序不改。
- 不实现 P2 范围：worktree 隔离、多 provider 接入、task DAG、decision gates。
- 模型层新字段只用基础 `string` / `bool` / 数字，**禁具名 string**（避免 wailsjs `models.ts` 别名坑）。
- 不使用 `--tools` / `--allowedTools`（仓内零取证）。
- 不主动 `git commit` / `git push`；不主动归档；由用户决定提交与归档时机。

## 8. Definition of Done (team quality bar)

- 每个阶段完成后停下报告：改动范围、关键实现点、验证命令与结果、下一阶段准备情况。
- 后端新增代码遵循 `docs/spec/ai-chat-service.md` §11 契约；前端新增语义锚与既有 E2E 纪律一致。
- 测试实际执行且通过（`go test ./...`、`npm test`、E2E 按需）；覆盖率门禁不降级。
- 完成后确认是否需要更新 README.md，由用户决定。
- 全程未主动 commit / push / 归档；未进入 P2 范围。

## 9. Out of Scope

- 不修改 `AiFunctionService`、不替换 `claude stream-json` 通道。
- 不新增独立子会话一级面板与跨会话总览（入口限定对话输入底栏 + 斜杠补全）。
- 不实现跨服务重启严格幂等（PRD Q2 已限定内存态）。
- 不实现 worktree 隔离、多 provider、task DAG、decision gates（P2 范围）。
- 不改 `server/ws.go` Emit/seq、不新增 `applySink` 行（仅复核）。
- 不主动 commit / push / 归档。

## 10. Technical Notes

- 新任务目录：`.trellis/tasks/12-09-acp-p1-requestid/`，状态 planning；`implement.jsonl` / `check.jsonl` 按 Phase 1.3 整理，待用户确认后 `task.py start`。
- 关键代码位置（后端）：`service/chat_service.go:923-962`（`buildChatArgs`）、`:386-412`（`emitChatTaskEvent`）、`:312-347`（`announceSubagent`）、`:1158-1207`（`CancelChatTask`）、`:1283-1311`（`RespondChatApproval`）、`:1407-1417`（`parseChatStreamLine`）、`:1557-1631`（`transcriptContextTokens`）；`service/ai_function.go:1683`（`--mcp-config` 先例，仅参考不修改）；`model/chat_session.go`（契约）；`app_chat.go`（App 薄委托）。
- 关键代码位置（前端）：`frontend/src/store/aiChat.js`（投影/恢复/二维判别）、`frontend/src/components/AiChatPanel.vue`（输入区/分桶/问题卡片/审批）、`frontend/e2e/fixtures.js`、`frontend/src/test/wails-mock-defaults.js`。
- 仓内关键规范：`docs/spec/ai-chat-service.md` §11、`cross-layer-contracts.md`、`logging-and-errors.md`、`browser-channel.md`、`e2e-testing.md`、`frontend-visual-conventions.md`、`dashboard-metrics.md`、`test-coverage-gate.md`、`test-stability.md`。
- Spike 实测：本机加载多个全局 MCP server 与插件，启动到 `system/init` 超过 150 秒；从 agent 会话内 spawn claude 子进程须剔除宿主 `CLAUDECODE`/`CLAUDE_CODE_*` 变量（见 `docs/agent-resources/troubleshooting/claude-integration-test-env.md`）。
