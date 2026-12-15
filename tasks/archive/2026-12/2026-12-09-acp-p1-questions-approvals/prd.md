# ACP P1 阶段 4：问题与审批 实现 PRD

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

## 1. 摘要

ACP P1 阶段 3「事件与判别」已提交（`13f0f534`）、归档（`5520535c`）并记录 journal（`f0749e5d`），基线干净且后端/前端验证通过。本任务只实现阶段 4「问题与审批」：子会话 `chat-question` 围栏事件回填父会话消息流并带来源标签与 `data-source-session-id` 锚；应答走新增子会话应答 App 方法（按 `childSessionId` + `requestId` 路由），禁走 `runChat`；`settleApprovals` 在子会话上下文闭环；`model.ChatApprovalRequest` 增基础 `string` 来源会话字段供弹窗显示，父会话仅见提醒、不可代答。完成后停下报告，不进入阶段 5–8 或 P2。

## 2. Goal

在不改变 `claude stream-json` 通道、`AiFunctionService` 零改动、事件只走 `emitChatTaskEvent`、不加 `applySink` 行、不改 `server/ws.go` 的前提下，把子会话提问与工具审批完整接入父会话可视面与子会话应答路由，保障已答态 key 隔离、审批来源可辨与父不可代答，并通过前后端单测覆盖 child 路由、来源显示、审批闭环与权限边界。

## 3. 输入契约与基线

| 材料 | 路径 | 用途 |
|---|---|---|
| 阶段 4 范围 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` 第 5 节阶段 4 | 本轮实现边界 |
| 详细设计 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.5 | 子问题回填、应答路由、已答态 key、审批载荷扩展 |
| 服务规范 | `docs/spec/ai-chat-service.md` §3/§3.1/§11 | `chat-question` 围栏、`RespondChatApproval`、`settleApprovals`、父子事件口径 |
| 跨层契约 | `docs/spec/cross-layer-contracts.md` | App 方法签名与 `model/` 导出 struct 变更须同步 `frontend/wailsjs/` 三处 |
| E2E/单测规范 | `docs/spec/e2e-testing.md` | 语义锚、mock 单一数据源、禁硬编码下标、焦点断言 |
| 测试规范 | `docs/spec/test-coverage-gate.md` | 分层门禁不降级 |

已具备基线：MCP bridge、`delegate_task`/`task_status`/`task_cancel`、requestId 幂等表、独立子会话运行、公告先行、父子二维事件、精确级联取消、`E_CHAT_PROCESS_LIMIT`、事件 requestId 单点注入、前端 requestId+eventSeq 二维判别、父子 sessionId 状态恢复。存量测试的 `NewChatService` 默认 `delegationEnabled=false` 必须保持。

## 4. Requirements

### 4.1 子问题回填父会话

1. 子会话 `chat-question` 围栏输出由现有输出事件承载；事件身份保持 `sessionId=child`、`requestId` 为委派稳定键、`chatSessionId=parent`，不新增事件前缀、不新增直发出口。
2. 父会话消息流渲染来自子会话的提问卡片：带可辨识来源标签，卡片根锚 `data-source-session-id` 值为子会话 id；来源标签文案明确是子会话，不与父会话自身提问混淆。
3. 前端渲染按 `sessionId` 分桶与既有子会话来源标签成组；`data-source-session-id` 使用基础 string 子会话 id，可由单测与 E2E 语义锚定位，禁依赖列表下标。

### 4.2 按子会话应答（禁走 runChat）

1. 新增 App 方法（命名形如 `RespondChatSubagentQuestion`），参数至少包含 `childSessionId`、`requestId`、以及题目应答载荷（问题索引与选项值），按 `childSessionId` + `requestId` 路由到对应子会话的提问等待点。
2. 应答写入子会话 stdin 或等价续跑通道，**不调用 `runChat`**，不写成父会话消息；错误时返回明确错误（未找到子会话/已失效/重复应答），不静默吞掉。
3. `answeredChatQuestions` 内存 map 的 key 扩展为 `childSessionId:taskId:requestId`；普通父会话提问在 child 段为空时保持兼容口径；已答卡片不再可重复提交。
4. App 方法签名与所需 `model/` 导出 struct（若新增）须同步 `frontend/wailsjs/go/models.ts`、`App.js`、`App.d.ts` 三处；新字段只用基础类型（禁具名 string）。

### 4.3 审批来源与闭环

1. `model.ChatApprovalRequest` 增基础 `string` 字段（如 `SourceSessionID`，JSON `sourceSessionId`，`omitempty`），记录发起审批的子会话 id；普通父会话审批该字段为空，保持旧形态。
2. 子会话工具审批仍走既有 `chat-approval:request` 与 `RespondChatApproval(requestID, allow)` 协议：后端按 `requestId` 找到审批记录并写回对应子会话 stdin；不改审批应答协议、不新增错误码。
3. 前端审批弹窗显示来源子会话（有来源值时），父会话侧仅显示提醒且不可代答：父会话对子审批触发应答时必须被后端拒绝，前端不提供代答入口。
4. `settleApprovals` 在子会话上下文闭环：子轮结束、进程退出、级联取消时，未决审批按既有语义自动 deny 并发 `chat-approval:cancelled`，载荷带来源会话信息供前端撤队列与提示。

### 4.4 测试

1. 后端单测：子问题事件回填的父子 sessionId/requestId 口径；按 childSessionId+requestId 应答命中子会话且不落父消息；已答 key 隔离与重复应答保护；审批来源字段显示与写回子会话 stdin；父会话代答被拒；settleApprovals 子会话闭环与 cancelled 事件。
2. 前端单测：来源标签卡片渲染与 `data-source-session-id` 锚；应答调用新增 App 方法且参数含 childSessionId/requestId、禁调 runChat；已答态 key 与重复提交保护；审批弹窗来源显示、父不可代答入口。
3. 验证命令：`go build ./...`、`go test ./...`、`go vet ./...`、`cd frontend && npm test`、`npm run build`；覆盖率门禁不降级。

## 5. 验收标准

- [ ] 阶段 4 实现完成，未进入阶段 5–8 或 P2，未主动 commit / push / 归档。
- [ ] 子问题回填父会话带来源标签与 `data-source-session-id` 锚，事件只走 `emitChatTaskEvent`。
- [ ] 应答走新增子会话应答 App 方法按 `childSessionId` + `requestId` 路由，禁走 `runChat`；已答 key 扩为 `childSessionId:taskId:requestId`。
- [ ] 审批来源字段为基础 string，父仅提醒不可代答；`settleApprovals` 在子会话上下文闭环。
- [ ] 新增 App 方法/struct 字段同步 wailsjs 三处；存量测试 `delegationEnabled=false` 默认不变。
- [ ] 后端与前端单测新增/更新并通过；完成后停下报告改动文件清单、关键实现点、验证命令与结果、阶段 5 准备情况。

## 6. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、事件只走 `emitChatTaskEvent`、不改 `server/ws.go`、不加 `applySink` 行。
- 不实现阶段 5–8 或 P2；不主动 commit / push / 归档（除非用户另行明确）。
- 新字段只用基础类型（禁具名 string）；不新增 E2E（本阶段仅单测）。

## 7. 定义完成

- 后端与前端单测齐备并通过；构建/静态检查/测试命令全绿。
- 跨层契约同步（wailsjs 三处）核对无遗漏。
- 停下报告改动文件清单、关键实现点、验证命令与结果、阶段 5 准备情况；不进入后续阶段。
