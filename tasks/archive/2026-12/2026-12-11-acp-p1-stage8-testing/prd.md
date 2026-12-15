# ACP P1 阶段 8：测试与可证伪验证

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | 前置盘点结论 |
| 4 | Requirements |
| 5 | Acceptance Criteria |
| 6 | Definition of Done |
| 7 | 硬边界 |
| 8 | Technical Notes |
| 9 | 总结 |

## 1. 摘要

本任务为 ACP P1 八阶段实现的收尾阶段，仅做测试补全与可证伪验证。阶段 1–7 已落地委派工具面、幂等表、级联取消、事件二维判别、问题审批路由、成本隔离、前端入口与跨层同步；阶段 8 按归档 PRD 第 5 节与测试策略，复核既有测试覆盖、补齐明确缺口（E2E 事件恢复组合），执行全量测试与覆盖率门禁，产出可证伪断言清单。本阶段不新增生产代码逻辑、不 commit、不归档、不进入 P2。

## 2. Goal

以实际执行证据证明 ACP P1 阶段 1–7 的实现满足归档 PRD 第 9.10 节六类测试断言，并在唯一明确缺口处补 E2E 用例；保持后端分层门禁（model/server ≥80%、service ≥76%、util ≥40%）与前端 ≥70% 硬门禁不降级。

## 3. 前置盘点结论

只读盘点（2026-12-11）基于现有测试文件与规范文档，结论如下：

| 断言类 | 状态 | 主要证据 |
|---|---|---|
| 后端幂等 / 冲突 / 查无 / 级联取消 | 已覆盖 | `service/chat_delegation_test.go`：`TestDelegateTaskIdempotency`、`TestDelegateLookupAndCancel`、`TestCancelChatTask_CascadesOnlyAwaitingDirectChildren`、`TestDelegateTask_ProcessLimit` |
| 前端 requestId+eventSeq 二维判别 / 子轮次恢复 / 问题路由 / 能力降级 | 已覆盖 | `frontend/src/store/__tests__/aiChat.spec.js`、`frontend/src/components/__tests__/AiChatPanel.spec.js`、`frontend/src/utils/__tests__/error.spec.js` |
| E2E 语义锚 | 已覆盖 | `frontend/e2e/ai-chat.spec.js`：委派入口、子分组、问题来源、审批来源、子成本；无 `waitForTimeout` / `.nth(` |
| 事件恢复（后端 + 前端组合） | 部分覆盖 | 前端 store 已覆盖三态判别与恢复白名单；E2E 层未见显式「旧帧补发不推进 / 序号回退新纪元」用例 |
| 成本可证伪 | 已覆盖 | `service/chat_delegation_cost_test.go`：0.75 子 result + 子 transcript usage + 同一 `svc.historySvc` 实例核对 M4 |
| 覆盖率门禁 | 配置齐备、执行证据未见 | `scripts/coverage-check.sh`、`frontend/vitest.config.js`；需实际运行 |

盘点结论：阶段 8 的唯一明确缺口是 **E2E 层事件恢复组合用例**；其余五类以复核与全量回归执行为主，不重复造同类用例。

## 4. Requirements

### 4.1 复核既有断言（不重复造同类用例）

| 编号 | 复核范围 | 关键可证伪断言 |
|---|---|---|
| R1 | 后端委派工具面与幂等 | 同 `requestId` 且参数一致不新建子任务；参数冲突返回 `E_CHAT_DELEGATE_CONFLICT`；查无返回 `E_CHAT_DELEGATE_NOT_FOUND`；槽位触顶返回 `E_CHAT_PROCESS_LIMIT` |
| R2 | 后端级联取消 | 父取消仅级联「排队中或 `requires_action`」的直接子；执行中无审批子、孙辈、他人子继续；`task_cancel` 不递归 |
| R3 | 成本聚合可证伪 | 注入真实 `total_cost_usd=0.75` 子 result + 带 usage 子 transcript；父 token / 父成本 / M4 不变；子 done 与 `task_status` 显示 0.75；M4 断言与被测 `ChatService` 共用同一 `historySvc` 实例；禁止 P0 空跑断言或脱钩实例恒真比较 |
| R4 | 前端二维判别与恢复 | `requestId`+`eventSeq` 三态（`<` 新纪元 / `<=` 忽略 / `>` 应用）；子轮次状态恢复；在途白名单保留、历史公告不重建 |
| R5 | 前端路由与能力降级 | 问题卡片按子会话路由应答、不得走 `runChat`；`claude` 能力 `subagents=true`；代理/未知 CLI 与字段缺失全 false 降级 |
| R6 | E2E 语义锚与错误码 | 从 `fixtures.js` 引入 `{ test, expect }`；mock 单一数据源 `wails-mock-defaults.js`；只用 `data-panel-id` / `data-action` / `data-session-id` / `data-source-session-id`；禁 `waitForTimeout` / `findAll(...)[n]` / `td.nth(n)` / 硬编码下标；两个委派错误码三处对齐且前端 warning 分流 |

### 4.2 补缺口

| 编号 | 缺口 | 动作 |
|---|---|---|
| G1 | E2E 事件恢复组合 | 在 `frontend/e2e/ai-chat.spec.js` 新增用例：旧帧补发（`eventSeq <=` 基准）不推进状态；同 `requestId` 序号回退（`<` 基准）按新纪元接受；子会话在途白名单与历史公告不重建。遵循阶段 6 E2E 纪律（fixtures 单一来源、语义锚、无 waitForTimeout、无硬编码下标）。若不新增 spec 目录，`vitest.config.js` 的 `test.exclude` 无需改动；若新增则同步配置并说明 |
| G2 | 后端跨进程重放语义 | 复核后端是否需要显式测试。后端幂等表与 `eventSeqs` 均为内存态，进程重启天然从零开始，跨进程语义由前端二维判别承担；如现有 `service/chat_delegation_test.go` 已覆盖同 `requestId` 新 `taskID` 的事件序列，则仅记录复核结论，不重复造用例 |

### 4.3 验证执行

| 编号 | 命令 | 目标 |
|---|---|---|
| V1 | `go test ./...` | 后端全量单测通过 |
| V2 | `npm test` | 前端单测通过 |
| V3 | `npm run build` | 前端构建通过 |
| V4 | `npm run test:coverage` | 前端覆盖率 ≥70% 硬门禁 |
| V5 | `bash scripts/coverage-check.sh`（或项目等价命令） | 后端分层门禁通过 |
| V6 | E2E（按需） | 若补 G1 则执行 `npm run e2e` 或定向 spec |

## 5. Acceptance Criteria

- [ ] R1–R6 六类断言逐条复核并记录证据（文件路径 + 测试名），不重复造同类用例。
- [ ] G1 E2E 事件恢复用例补齐并通过；若判定不可行或无缺口，给出基于代码的明确理由。
- [ ] G2 后端跨进程语义复核有结论，不新增空跑用例。
- [ ] 成本可证伪断言满足：父 token / 父成本 / M4 不变，子卡片显示 0.75，M4 与被测 `ChatService` 共用同一 `historySvc` 实例。
- [ ] V1–V6 实际执行并记录命令与结果；任一失败如实报告，不删校验、不跳测试、不降级门禁。
- [ ] 覆盖率门禁保持：后端 model/server ≥80% + service ≥76% + util ≥40%，前端 ≥70%。
- [ ] 未修改生产代码（如确需修复，先向用户说明再动）。
- [ ] 未 commit / push / 归档；未进入 P2。
- [ ] 报告是否需更新 README.md。

## 6. Definition of Done

- 改动文件清单（仅测试文件与必要的测试配置）。
- 各测试覆盖点与可证伪断言清单（复核 + 新增）。
- 验证命令与实际结果（含覆盖率数值）。
- 覆盖率门禁核对结论。
- README.md 更新判定。
- P2 准备情况说明。
- 工作区保留未提交状态，由用户决定提交与归档。

## 7. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、事件只走 `emitChatTaskEvent`、不改 `server/ws.go`、不加 `applySink` 行。
- 不实现 P2（worktree / 多 provider / task DAG / decision gates）。
- 不新增生产代码逻辑；如确需修复，先说明再动。
- 不删校验、不跳过测试、不吞异常、不降级门禁。
- 存量测试 `NewChatService` 默认 `delegationEnabled=false` 保持；`claude` 能力 `subagents=true` 与代理/未知 CLI 全 false 断言保持。
- 不主动 commit / push / 归档。

## 8. Technical Notes

| 类型 | 路径 | 作用 |
|---|---|---|
| 阶段 8 契约 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` §5/§7/§8 | 阶段边界与 DoD |
| 测试策略 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.10 | 六类测试断言 |
| 深度契约 | `docs/spec/ai-chat-service.md` §11 及 §6 Tests Required 表 |含「阶段 6 保留正文用例须先 setValue 再点按钮」假绿陷阱 |
| 覆盖率 | `docs/spec/test-coverage-gate.md`、`scripts/coverage-check.sh`、`frontend/vitest.config.js` | 分层门禁配置 |
| E2E | `docs/spec/e2e-testing.md`、`frontend/e2e/fixtures.js`、`frontend/src/test/wails-mock-defaults.js` | 语义锚与 mock 单一数据源 |
| 错误码 | `docs/spec/logging-and-errors.md` | 两个委派错误码三处对齐 |
| 关键测试文件 | `service/chat_delegation_test.go`、`service/chat_delegation_cost_test.go`、`service/chat_p0_test.go`、`service/chat_questions_approvals_test.go` | 后端断言主场 |
| 前端测试文件 | `frontend/src/store/__tests__/aiChat.spec.js`、`frontend/src/components/__tests__/AiChatPanel.spec.js`、`frontend/src/utils/__tests__/error.spec.js` | 前端断言主场 |
| E2E 文件 | `frontend/e2e/ai-chat.spec.js` | 语义锚与事件流 fixture |

测试执行前置链：`wails generate module` 生成 `frontend/wailsjs/`；`frontend/dist/index.html` 与 `frontend/dist/assets/app.js` 占位满足 `//go:embed all:frontend/dist`。当前工作区已有真实 `dist` 产物与 `wailsjs/go/main/App.js`，但干净检出仍需按 `AGENTS.md` §2 成组执行前置链。

## 9. 总结

阶段 8 以复核为主、补缺为辅：阶段 1–7 已留下完整的后端、前端与 E2E 测试基线，本阶段通过实际执行全量测试与覆盖率门禁证明实现达标，并针对 E2E 事件恢复组合的唯一缺口补可证伪用例。全程不改生产代码、不降级门禁、不提交归档，完成后由用户决定后续动作。
