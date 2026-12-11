# ACP P1 阶段 7：跨层同步 实现 PRD

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | 输入契约与基线 |
| 4 | Requirements |
| 5 | 验收标准 |
| 6 | 硬边界 |
| 7 | 定义完成 |
| 8 | 总结 |

## 1. 摘要

ACP P1 阶段 6「前端」已提交（`4bd7b726`）、归档（`31a50a42`）并记录 journal（`2f2b866e`），工作区干净、无激活任务。本任务只做阶段 7「跨层同步」：把已经落地的委派错误码、能力声明与跨层契约在 Go 真相源、前端消费面、规范文档三处对齐，并逐项核对 `frontend/wailsjs/` 三处、`applySink`、`RPCHiddenMethods`、`WSHub seq`。完成后停下报告，不进入阶段 8 或 P2。

## 2. Goal

在不改变 `claude stream-json` 通道、`AiFunctionService` 零改动、事件统一走 `emitChatTaskEvent`、不加 `applySink` 行、不改 `server/ws.go` 的硬边界内，完成错误码三处同步（后端常量表在阶段 1 已落地，前端 `ErrorCode`/`WARNING_CODES` 与规范表待补齐）、`ChatCliInfo.capabilities.subagents` 由 false 置 true 及其前端/测试/规范断言同步、wailsjs 三处逐项核对。不得借本阶段扩大功能范围或降级任何检查。

## 3. 输入契约与基线

| 材料 | 路径 | 用途 |
|---|---|---|
| 阶段 7 范围与硬边界 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` 第 5 节阶段 7、第 7 节 | 本轮实现边界 |
| 跨层同步清单 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.9 | 触发条件与同步动作 |
| 跨层契约 | `docs/spec/cross-layer-contracts.md` | model struct / App 签名变更同步 wailsjs 三处；具名 string 禁用 |
| 错误码规范 | `docs/spec/logging-and-errors.md` §4.3 | 错误码表 + `frontend/src/utils/error.js` `ErrorCode`/`WARNING_CODES` + `codeMap`（如有）三处同步 |
| ACP 服务契约 | `docs/spec/ai-chat-service.md` §11 | 能力声明、事件出口、子会话投影；阶段 7 待办描述需更新 |
| 浏览器通道 | `docs/spec/browser-channel.md` | `applySink` 仅复核、`WSHub seq` 不改、新方法保持开放不入 `RPCHiddenMethods` |
| 覆盖率门禁 | `docs/spec/test-coverage-gate.md` | 前端 ≥70% 硬失败、后端分层门禁不降级 |
| 前端接口契约 | `docs/agent-resources/conventions/coding-api-contracts.md` | Wails 绑定与数据模型同步纪律 |

已具备基线：`model/app_error.go` 已有 `ErrCodeChatDelegateConflict`/`ErrCodeChatDelegateNotFound` 常量及 `ErrCodeChatProcessLimit`（槽位触顶复用，不新增码）；`model/` 中 `ChatTaskState.RequestID`、`ChatTaskRunResult.RequestID/CostUSD`、`ChatApprovalRequest.SourceSessionID` 等字段均为基础类型；`frontend/wailsjs/go/main/App.js`、`App.d.ts` 已含 `RespondChatApprovalForSession`/`RespondChatSubagentQuestion`/`GetChatTaskState` 等新方法；`models.ts` 已含 `requestId` 等字段。新字段只用基础 `string`/`bool`/数字，禁具名 string。存量测试 `NewChatService` 默认 `delegationEnabled=false` 必须保持。

## 4. Requirements

### 4.1 错误码三处同步

1. 核对 `model/app_error.go` 常量表已有 `E_CHAT_DELEGATE_CONFLICT` / `E_CHAT_DELEGATE_NOT_FOUND`（均为 warning），槽位触顶复用 `E_CHAT_PROCESS_LIMIT`，不新增重复码；常量表如注释不准确则只修注释，不新增码。
2. `frontend/src/utils/error.js`：`ErrorCode` 增 `ChatDelegateConflict: 'E_CHAT_DELEGATE_CONFLICT'`、`ChatDelegateNotFound: 'E_CHAT_DELEGATE_NOT_FOUND'`；`WARNING_CODES` 同步加入两项；如存在 `codeMap` 且需要可读文案，按同域风格补齐。
3. `docs/spec/logging-and-errors.md` §4.3 错误码常量表增两行，标注域=AI 对话委派、提示级别=warning，写明触发分支（同 `requestId` 参数冲突 / 按 `requestId` 或 `childSessionId` 查无工作）以及与 `E_CHAT_PROCESS_LIMIT` 的分工（槽位触顶复用旧码）。

### 4.2 能力字段 `subagents` 置 true

1. `service/chat_cli_discovery.go` 中已知 `claude` 的能力声明由 `Subagents: false` 改为 `true`；未知 CLI 与其它代理仍全 false。
2. 同步更新所有断言该能力 false 的存量单测（后端 `service/chat_p0_test.go`、前端 `frontend/src/store/__tests__/aiChat.spec.js` 等全仓检索到的点位），改为 true；严禁删除断言或放宽为 `?? false` 之类的假绿写法。
3. 同步规范叙述：`docs/spec/ai-chat-service.md` §11 能力协商段、该节 Base/阶段叙述与 `AGENTS.md` 关键规则行中关于「`subagents` 保守 false」的描述，改为 P1 已接真实委派置 true；前端按能力降级路径保持不变。

### 4.3 wailsjs 三处逐项核对

1. 逐项列出阶段 1–5 新增的 `model/` 导出 struct 字段与 App 新方法的签名，核对 `frontend/wailsjs/go/models.ts`、`frontend/wailsjs/go/main/App.js`、`App.d.ts` 三处是否已同步。
2. 特别核对：`ChatTaskState` 的 `sessionId`/`eventSeq`/`requestId`、`ChatCliCapabilities.subagents`、`ChatTaskRunResult`/`ChatApprovalRequest` 是否属「仅事件载荷不进 App 签名、wails 不生成 models.ts 类」的豁免情形，并逐条给出结论。
3. 如确实缺项则在三处补齐；若无新增缺项，在报告中明确记录「无需同步」核对结论。新字段只用基础类型（禁具名 string）。

### 4.4 仅复核项

1. `web_serve.go` `applySink`：确认 `chatSvc.SetEventSink(sink)` 仍在列，**不新增任何行**。
2. `server/ws.go`：不改 `WSHub seq`、`Emit`/广播/环形缓冲 `seqMu` 锁序。
3. `RPCHiddenMethods`：委派相关新方法保持开放，**不入**该清单。
4. `AiFunctionService`、`stream-json` 通道、`emitChatTaskEvent` 唯一出口、P2 范围（worktree / 多 provider / task DAG / decision gates）一律不触碰。

### 4.5 验证

1. 后端：`go test ./service/ -run 'TestClaudeCapabilities|TestChatCli|TestCapabilities' -count=1`（按实际测试名调整），必要时 `go test ./...`；前端：`cd frontend && npm test`、`npm run build`、`npm run test:coverage`（门禁 ≥70% 不降级）。
2. 若命令因环境（缺 `wailsjs/`、dist 占位、依赖未安装）失败，按 AGENTS.md 执行前提补齐生成产物再重试；不得删除校验、跳过测试、吞异常或降级门禁。
3. 完成后停下，不 commit、不 push、不归档，不进入阶段 8 或 P2。

## 5. 验收标准

- [ ] 错误码三处对齐：`model/app_error.go` / `frontend/src/utils/error.js` `ErrorCode`+`WARNING_CODES` / `docs/spec/logging-and-errors.md`；无重复槽位码。
- [ ] `claude` 能力 `subagents=true`，未知 CLI 与其它代理仍 false；相关前后端单测通过且未降级断言。
- [ ] `docs/spec/ai-chat-service.md`、`AGENTS.md` 关于 P0/P1 能力状态的描述一致，前端能力降级不变。
- [ ] wailsjs 三处逐项核对结论明确（同步或缺项补齐 / 无需同步），新字段均基础类型。
- [ ] `applySink` 仅复核无新增行，`server/ws.go` 未改，`RPCHiddenMethods` 未新增委派方法。
- [ ] `npm test`/`npm run build`/`npm run test:coverage` 与相关 Go 测试实际执行且通过，门禁未降级。
- [ ] 未进入阶段 8 或 P2；未主动 commit / push / 归档；报告改动文件清单、三处同步逐项结论、验证命令与结果、阶段 8 准备情况。

## 6. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、事件只走 `emitChatTaskEvent`、不改 `server/ws.go`、不加 `applySink` 行。
- 不实现阶段 8（全量分层测试）或 P2；新字段只用基础类型（禁具名 string）；存量测试 `NewChatService` 默认 `delegationEnabled=false` 必须保持。
- 不降级覆盖率门禁（前端 ≥70%、后端分层门禁）；不删除校验、不跳过测试、不吞异常。
- 不主动 commit / push / 归档（除非用户另行明确）。

## 7. 定义完成

- 上述检查项逐条核对且验证实际执行通过；未完成项须在报告中如实说明。
- 停下报告改动文件清单、三处同步逐项核对结论、验证命令与结果、阶段 8 准备情况；确认是否需要更新 README.md，由用户决定。

## 8. 总结

阶段 7 是把已落地的 P1 委派能力从「功能代码已实现」推进到「跨层契约完全一致」的收口阶段：错误码、能力声明、wailsjs 绑定与规范描述四处对齐，仅复核项保持零改动。所有改动以可证伪的单测与构建结果为验收依据，完成后停在阶段边界等待用户决策。
