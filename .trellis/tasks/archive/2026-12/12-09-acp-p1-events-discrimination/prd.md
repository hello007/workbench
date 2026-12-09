# ACP P1 阶段 3：事件与判别 实现 PRD

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | 输入契约与基线 |
| 4 | Requirements |
| 5 | 验收标准 |
| 6 | 硬边界 |

## 1. 摘要

ACP P1 阶段 1（后端基础设施）与阶段 2（子会话运行）已提交（`4b2cf8d3`）、归档（`ead5216f`）并记录 journal（`47211884`），基线干净且验证通过。本任务只实现阶段 3「事件与判别」：`chat-task:*` 事件载荷增基础 `string` 字段 `requestId`，前端按 `requestId` + `eventSeq` 二维判别，`GetChatTaskState` / `ListChatActiveTasks` 回传父 `ChatSessionID` 与子 `SessionID` 以支持状态恢复。完成后停下报告，不进入阶段 4–8 或 P2。

## 2. Goal

在不改变既有 `emitChatTaskEvent` 单点出口与锁序、不修改 `AiFunctionService`、不替换 `claude stream-json` 通道的前提下，使委派子会话的事件身份（`requestId`）与业务序号（`eventSeq`）形成可恢复、可判别补发帧的二维契约，并通过前后端单测覆盖二维判别、新纪元、状态恢复与父子 `sessionId` 口径。

## 3. 输入契约与基线

| 材料 | 路径 | 用途 |
|---|---|---|
| 阶段 3 范围 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` 第 5 节阶段 3 | 本轮实现边界 |
| 设计契约 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.3 / §9.4 | 事件判别语义、状态恢复兜底 |
| 服务规范 | `docs/spec/ai-chat-service.md` §11 | P0 子会话投影、`eventSeq`、公告先行、状态恢复口径 |
| 跨层契约 | `docs/spec/cross-layer-contracts.md` | `model/` 导出 struct 变更同步 `frontend/wailsjs/` |
| 前端测试规范 | `docs/spec/e2e-testing.md` | 语义锚、mock 单一数据源、禁硬编码下标 |

已具备基线：MCP bridge、`delegate_task` / `task_status` / `task_cancel`、内存幂等表、独立子会话运行、公告先行、父子二维事件、精确级联取消、`E_CHAT_PROCESS_LIMIT`。存量测试的 `NewChatService` 默认 `delegationEnabled=false` 必须保持。

## 4. Requirements

### 4.1 后端事件载荷（唯一出口）

1. `model.ChatTaskRunResult` 与 `model.ChatTaskState` 增基础 `string` 字段 `RequestID`（JSON `requestId`，`omitempty`，禁具名 string）；`frontend/wailsjs/go/models.ts` 的 `ChatTaskState` 同步该字段。
2. `chatTurnRuntime` 增 `requestID` 字段；`delegateTask` 创建子轮次时写入调用方稳定 `requestId`（空请求键由幂等表生成的值为准）。普通父会话轮次该值为空串，沿用旧形态。
3. `chat-task:*`（含 `chat-task:subagent` 公告、`queued` / `started` / `output` / `done`）的 `requestId` 由 `emitChatTaskEvent` 单点注入，锁序 `eventEmitMu → s.mu → emitCurrent` 与公告先于子事件保持不变。
   - map 载荷由统一注入函数写入 `requestId`（普通轮次为空串）；
   - `done` 载荷为 `ChatTaskRunResult` 值/指针，须在轮次已从 `s.turns` 摘除后仍能取到 `requestId`：经幂等表按 `taskId` 反查（不新增持久化状态）；
   - 公告载荷经 `announceSubagent` / `planSubagentAnnouncementLocked` / `subagentAnnouncement` 透传 `requestId`；显式公告（委派创建时）与自动公告（事件出口判定）均须带值。
4. 不改 `eventSeq` per-task 单调分配口径，`done` 后回收序号基准的逻辑不变；不直调 `emitCurrent` 发 `chat-task:*`。

### 4.2 前端二维判别

1. `frontend/src/store/aiChat.js` 用 `requestId` 分桶记录 `lastEventSeq`（如 `requestEventSeqs` ref），同时保留无 `requestId` 旧事件的 `task.lastEventSeq` 回退路径。
2. 判别规则（仅对有 `requestId` 的帧）：
   - 首次出现该 `requestId` 或该轮次 `requestId` 变化 → 新轮次，接受本帧并置基准；
   - 同一 `requestId`：`seq <= last` 忽略（含 `==`，防补发）；`seq > last` 应用并推进；`seq < last` 视为跨进程重放的新纪元，重置基准后接受本帧；
   - `done` 终态帧仍按既有约定放行清理，不被二维守卫吞掉。
3. `restoreChatTaskState` 从后端 `ChatTaskState.requestId` / `eventSeq` 播种分桶基准；重建后本地已不在途轮次的旧基准须丢弃，避免跨进程旧帧误判。子会话投影按在途白名单保留、历史公告不重建的行为保持不变。

### 4.3 状态恢复父子口径

1. `GetChatTaskState` 回传 `ChatSessionID` = 事件投影父会话 id（`rt.eventChatSessionID` 非空取之，否则取自身）、`SessionID` = 真实轮次归属会话 id（子会话为子 id）；`RequestID` 取轮次记录。
2. `ListChatActiveTasks(chatSessionID)` 按同一父口径过滤（空 id = 全部），使面板按父会话切回时能恢复子轮次。
3. 前端恢复时 `task.sessionId` 采纳后端子 id，`task.chatSessionId` 保持父 id，供 `subagentSessions` 在途白名单与来源展示使用。

### 4.4 测试

1. 后端单测（`service/chat_delegation_test.go` / `service/chat_p0_test.go` 等）：
   - 委派子轮次 `queued` / `started` / `output` / `done` 与公告载荷均带同一 `requestId`；
   - `done` 在轮次摘除后仍带 `requestId`；普通父轮次空 `requestId` 不破坏旧形态断言；
   - `GetChatTaskState` / `ListChatActiveTasks` 对子轮次回传父 `ChatSessionID`、子 `SessionID`、`RequestID`、`EventSeq`；按父会话过滤命中子轮次。
2. 前端单测（`frontend/src/store/__tests__/aiChat.spec.js`）：
   - 同 `requestId` 的 `<=` 忽略 / `>` 应用 / `<` 新纪元重置；
   - 不同 `requestId` 或首次出现按新轮次；无 `requestId` 旧帧回退；
   - `restoreChatTaskState` 播种/清理二维基准，子会话投影按在途白名单保留、历史公告不重建；
   - 恢复后父子 `sessionId` 口径断言。
3. 验证命令：`go build ./...`、`go test ./...`、`go vet ./...`、`cd frontend && npm test`、`npm run build`；覆盖率门禁不降级。

## 5. 验收标准

- [ ] 阶段 3 实现完成，未进入阶段 4–8 或 P2，未主动 commit / push / 归档。
- [ ] 事件载荷 `requestId` 为基础 `string`，全部经 `emitChatTaskEvent` 单点，公告先于子事件，锁序不变。
- [ ] 前端二维判别与新纪元语义符合归档 PRD §9.4；状态恢复采纳后端二维基准。
- [ ] `GetChatTaskState` / `ListChatActiveTasks` 父子 `sessionId` 口径正确，前端恢复保留在途子投影。
- [ ] 后端与前端单测新增/更新并通过；`wailsjs` 契约字段同步；存量测试默认关闭 delegation 不变。
- [ ] 完成后停下报告改动文件清单、关键实现点、验证命令与结果、阶段 4 准备情况。

## 6. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、不改 `server/ws.go`、不加 `applySink` 行。
- 事件只走 `emitChatTaskEvent`；不新增带事件 service 装配；新方法不入 `RPCHiddenMethods`。
- 新字段只用基础类型（禁具名 string）；不实现阶段 4–8 或 P2。
- 不主动 commit / push / 归档；本轮不创建 E2E、不动阶段 4 的问题应答与成本口径。
