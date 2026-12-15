# ACP P1 阶段 6：前端入口与分桶渲染 实现 PRD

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

ACP P1 阶段 5「成本」已提交（`3c1f09cc`）、归档（`fe71c86d`）并记录 journal（`d9c2304e`），工作区干净、无激活任务。本任务只实现阶段 6「前端」：在 AI 对话输入底栏新增 `data-action="delegate-task"` 委派入口并支持斜杠补全；复用 `subagentSessions` 与 `displayMessages` 按 `sessionId` 分桶展示子会话消息，沿用既有来源标签、`requestId`+`eventSeq` 二维判别与子成本展示；补齐前端单测与 E2E，覆盖入口触发、斜杠补全、分桶渲染、子卡片成本与问题/审批来源。完成后停下报告，不进入阶段 7–8 或 P2。

## 2. Goal

在不改变 `claude stream-json` 通道、`AiFunctionService` 零改动、事件统一走 `emitChatTaskEvent`、不加 `applySink` 行、不改 `server/ws.go` 的硬边界内，把已落地的委派后端能力接入 AI 对话前端：对话内入口不新增一级面板，子会话消息按来源会话分桶且二维判别不倒退，子成本只在子卡片展示不汇总。所有新增测试遵守语义锚与 mock 单一数据源纪律，前端覆盖率 ≥70% 门禁不降级。

## 3. 输入契约与基线

| 材料 | 路径 | 用途 |
|---|---|---|
| 阶段 6 范围 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` 第 5 节阶段 6 | 本轮实现边界 |
| 前端详细设计 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.7 | 入口、分桶、恢复、E2E 锚与纪律 |
| 前端研究取证 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/research/p1-frontend-entry-and-e2e.md` | 入口、分桶渲染、来源卡片、E2E 语义锚与既有下标断言冲突点 |
| 服务规范 | `docs/spec/ai-chat-service.md` §11 | 子会话投影、`requestId`+`eventSeq` 判别、成本展示与问题审批契约 |
| E2E 规范 | `docs/spec/e2e-testing.md` | fixtures 单一入口、mock 单一数据源、语义锚、禁 `waitForTimeout`/下标断言、vitest `test.exclude` 同步 |
| 跨层契约 | `docs/spec/cross-layer-contracts.md` | model struct / App 签名变更时同步 wailsjs 三处；具名 string 禁用 |
| 覆盖率门禁 | `docs/spec/test-coverage-gate.md` | 前端 ≥70% 硬失败，不降级 |
| 视觉规范 | `docs/spec/frontend-visual-conventions.md` | 输入底栏与面板 flex 约束链、深色容器图标、语义锚 |
| 看板口径 | `docs/spec/dashboard-metrics.md` | 子成本不进入 M4 聚合 |

已具备基线：MCP bridge 与三个委派工具面、`requestId` 内存幂等表、独立子会话运行与公告先行、`requestId`+`eventSeq` 二维判别、父子 `sessionId` 状态恢复、子问题按子会话应答与 `settleApprovals` 子会话闭环、子 result 成本解析与 token 隔离。存量测试 `NewChatService` 默认 `delegationEnabled=false` 必须保持。

## 4. Requirements

### 4.1 输入底栏委派入口与斜杠补全

1. AI 对话输入底栏新增委派按钮，语义锚固定为 `data-action="delegate-task"`；点击后以委派意图发起对话，不新增一级面板、不改 `SIDEBAR_PANELS`。
2. 斜杠补全支持委派意图：输入 `/` 时能检索到委派命令并完成补值；入口与斜杠补全两条路径不得重复触发同一对话或重复投递事件。
3. 入口按钮在既有输入区 flex 约束链内布局，禁用 `mousedown`+`click` 双绑同一 handler；图标遵循 `docs/spec/frontend-visual-conventions.md` 的深色容器内联 SVG 规则。
4. 入口在桌面与浏览器通道均可用；不新增纯桌面专属数据面方法，新方法按跨层契约判断是否入 `RPCHiddenMethods`（委派方法保持开放）。

### 4.2 子会话分桶渲染与二维判别

1. 复用 `subagentSessions`（child→parent）与 `displayMessages`，按 `sessionId` 分桶；父会话消息流中按来源会话分组显示子输出，组首渲染来源标签，锚点含 `data-session-id`/`data-parent-session-id`。
2. 沿用 `requestId`+`eventSeq` 二维判别：`<=` 忽略、`>` 应用、跨进程同 `requestId` 回退新纪元；禁止把旧帧补发当成新事件推进状态。
3. `restoreChatTaskState` 按在途白名单保留子投影，历史公告不重建；`GetChatTaskState`/`ListChatActiveTasks` 回传的子轮次真实 `sessionId` 用于恢复。
4. 问题卡片锚 `data-source-session-id`，来源为子会话；父仅见提醒不可代答，应答仍走既有的按 `childSessionId` + `requestId` 路由的子会话方法；审批弹窗按来源会话文本断言。
5. 子成本只在子卡片展示（阶段 5 注入 `0.75` 的可证伪数据口径保持不变），不得并入父会话成本、概览指标或任何汇总计算。

### 4.3 E2E 纪律

1. E2E 从 `frontend/e2e/fixtures.js` 引入 `{ test, expect }`，禁止直接 `import @playwright/test`。
2. mock 单一数据源为 `frontend/src/test/wails-mock-defaults.js`，新增事件载荷与 App 方法默认值只在该文件补齐；其他 spec 不内联复制 mock 默认值。
3. 禁用 `waitForTimeout`、`findAll(...)[n]`、表格 `td.nth(n)` 等依赖列表下标或固定等待的断言/同步方式；定位一律用 `data-panel-id`/`data-action`/`data-session-id`/`data-source-session-id` 等语义锚。
4. 新增 spec 目录时同步 vitest 配置 `test.exclude`（沿用 `docs/spec/e2e-testing.md` 的校验脚本约定）。

### 4.4 测试与验证

1. 前端单测覆盖：入口点击触发、斜杠补全、`requestId`+`eventSeq` 二维判别（忽略/应用/新纪元）、子轮次状态恢复、按 `sessionId` 分桶渲染、子卡片成本展示、问题卡片按子会话路由应答（不得走 `runChat`）、审批来源展示。
2. E2E 覆盖：委派入口可点击并触发对话、斜杠补全、子分组锚点、问题卡片来源锚点、审批来源文本；断言不依赖列表下标。
3. 禁止降级检查：不删除既有校验、不跳过测试、不吞异常、不降低覆盖率门禁（前端 ≥70% 硬失败）。
4. 验证命令：`cd frontend && npm test`、`npm run build`、`npm run test:coverage`（门禁不降级）；E2E 按需执行 `npm run e2e`（首次 `npm run e2e:install`）；必要时在仓根执行 `go test ./...` 确认后端未被破坏（干净检出先按 AGENTS.md 的执行前提生成产物）。

## 5. 验收标准

- [ ] AI 对话输入底栏有 `data-action="delegate-task"` 入口，点击可发起委派对话；斜杠补全可用且不重复触发。
- [ ] 子会话消息按 `sessionId` 分桶展示，来源标签与 `data-session-id`/`data-parent-session-id` 锚点齐全；二维判别与恢复语义保持。
- [ ] 问题卡片 `data-source-session-id`、审批来源文本与子会话路由保持；子成本只在子卡片展示，不汇总。
- [ ] E2E 从 `fixtures.js` 引入、mock 单一数据源、无 `waitForTimeout`/下标断言；新增 spec 目录已同步 vitest `test.exclude`。
- [ ] 前端单测与 E2E 覆盖 4.4 列出的点位，`npm test`/`npm run build`/覆盖率门禁通过，门禁未降级。
- [ ] 如新增 `model/` 导出 struct 字段或 App 方法签名，按跨层契约同步 wailsjs 三处且只用基础类型；无新增时记录核对结论。
- [ ] 未进入阶段 7–8 或 P2，未主动 commit / push / 归档；完成后停下报告改动文件清单、关键实现点、验证命令与结果、阶段 7 准备情况。

## 6. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、事件只走 `emitChatTaskEvent`、不改 `server/ws.go`、不加 `applySink` 行。
- 不实现阶段 7–8（跨层同步与全量测试）或 P2（worktree / 多 provider / task DAG / decision gates）。
- 不新增一级面板；新字段只用基础类型（禁具名 string）；存量测试 `NewChatService` 默认 `delegationEnabled=false` 必须保持。
- 不主动 commit / push / 归档（除非用户另行明确）。

## 7. 定义完成

- 前端单测与 E2E 齐备且实际执行通过；`npm run build` 通过；覆盖率门禁未降级。
- 语义锚与 mock 单一数据源核对无遗漏；跨层契约按变更情况同步或记录「无需同步」结论。
- 停下报告改动文件清单、关键实现点、验证命令与结果、阶段 7 准备情况；不进入后续阶段。

## 8. 总结

阶段 6 的交付核心是把已落地的委派能力接入对话式前端：入口限定输入底栏与斜杠补全，子会话消息按来源分桶且二维判别不倒退，子成本只展示不汇总。测试以语义锚与单一 mock 数据源为纪律，确保入口、分桶、来源路由与成本展示均可证伪；跨层同步按实际变更触发，无变更时留核对结论。
