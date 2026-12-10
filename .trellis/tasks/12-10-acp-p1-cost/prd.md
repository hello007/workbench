# ACP P1 阶段 5：成本 实现 PRD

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

ACP P1 阶段 4「问题与审批」已提交（`10b12670`）、归档（`98f95f82`）并记录 journal（`01520970`），基线干净、无激活任务。本任务只实现阶段 5「成本」：子会话 result 行解析 `total_cost_usd`，仅作为展示字段随委派结果返回并只在子任务卡片显示；子 token 从子会话独立 transcript 末条 usage 读取，父轮只取父 transcript；父会话与 M4 `Stats.TotalCostUSD` 不做二次累加、子成本不进入 M4 聚合。单测须注入 `total_cost_usd=0.75` 的子 result 行与带 usage 的子 transcript，完成父 token/成本不变与子卡片显示 0.75 的可证伪断言。完成后停下报告，不进入阶段 6–8 或 P2。

## 2. Goal

在不改变 `claude stream-json` 通道、`AiFunctionService` 零改动、事件统一走 `emitChatTaskEvent`、不加 `applySink` 行、不改 `server/ws.go` 的硬边界内，落实「子成本只展示、不汇总」与「上下文 token 按会话隔离」两条不变量，并通过可证伪的后端与前端单测锁死该口径；若新增 `model/` 导出 struct 字段，按跨层契约同步 `frontend/wailsjs/` 三处，字段只用基础类型。

## 3. 输入契约与基线

| 材料 | 路径 | 用途 |
|---|---|---|
| 阶段 5 范围 | `.trellis/tasks/archive/2026-12/12-09-acp-p1-requestid/prd.md` 第 5 节阶段 5 | 本轮实现边界 |
| 详细设计 | `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` §9.6 | 成本取数、token 隔离、不变量与验证口径 |
| 服务规范 | `docs/spec/ai-chat-service.md` §9/§11 | 成本不变量、result 行与 transcript 消费面、父子事件契约 |
| 跨层契约 | `docs/spec/cross-layer-contracts.md` | 新增 `model/` 字段须同步 wailsjs 三处；具名 string 禁用 |
| M4 口径 | `docs/spec/dashboard-metrics.md` | `Stats.TotalCostUSD` 统计来源与不二次累加口径 |
| 测试规范 | `docs/spec/test-coverage-gate.md` | 后端分层门禁与前端 ≥70% 门禁不降级 |

已具备基线：MCP bridge、三个委派工具面、`requestId` 幂等表、独立子会话运行与公告先行、`requestId`+`eventSeq` 二维判别、父子 `sessionId` 状态恢复、子问题按子会话应答与 `settleApprovals` 子会话闭环。存量测试 `NewChatService` 默认 `delegationEnabled=false` 必须保持。

## 4. Requirements

### 4.1 子 result 成本解析与展示

1. 子会话 `stream-json` result 行中解析 `total_cost_usd`，作为展示字段随委派结果返回，数值语义为美元，字段只用 Go 基础浮点类型。
2. 该成本只在子任务卡片显示；父会话消息流、父会话状态载荷、公告事件与 M4 统计均不得携带或呈现子成本数值。
3. 若新增 `model/` 导出 struct 字段承载该值，字段类型限基础类型（禁具名 string），并按 `docs/spec/cross-layer-contracts.md` 同步 `frontend/wailsjs/go/models.ts`、`App.js`、`App.d.ts` 三处。

### 4.2 子 token 独立读取与父上下文隔离

1. 子会话 token 从独立 `claudeSessionID` 对应 transcript 末条 usage 读取，取数逻辑复用现有 transcript 消费面，不引入第二套 usage 解析。
2. 父轮上下文只取父 transcript 末条 usage，父 `ContextTokens` 不累加任何子 usage；父状态载荷不因子轮结束而增大。
3. 子 transcript 缺失或无 usage 时按既有容错语义处理，不回退读取父 transcript、不以零值覆盖父已算出的 token。

### 4.3 父/M4 成本不二次累加

1. 父会话成本视为已含后代成本，禁止在父会话或委派结果回填路径上把子成本加到父成本。
2. M4 `Stats.TotalCostUSD` 继续以既有 `AiTaskHistoryService.Stats` 为数据源，不改统计口径本身；子成本不写入该聚合，也不进入播报。
3. 前端子卡片读取委派结果中的子成本字段并展示；前端不得把该字段并入父会话成本、概览指标或任何汇总计算。

### 4.4 可证伪单测

1. 后端单测注入带 `total_cost_usd=0.75` 的子 result 行与带 usage 的子 transcript，断言：父 `ContextTokens` 与未注入时一致（不累加子 usage）、父会话成本与 M4 `Stats.TotalCostUSD` 不增加、子结果对象上的成本字段为 0.75。
2. 前端单测断言：子任务卡片展示 0.75 的成本文本，父消息与父成本展示不含该数值；若新增字段，`wailsjs` 三处同步有断言或构建证据。
3. 禁止只断言「载荷无成本字段」「值为零」等空跑假绿；断言必须建立在注入的真实子 result 与 transcript 数据之上，且失败时能真实暴露累加回归。
4. 验证命令：`go build ./...`、`go test ./...`、`go vet ./...`、`cd frontend && npm test`、`npm run build`；覆盖率门禁不降级。

## 5. 验收标准

- [ ] 子 result 行 `total_cost_usd` 解析为展示字段，仅子卡片可见；父/M4 零累加。
- [ ] 子 token 从独立 transcript 末条 usage 读取，父 `ContextTokens` 不累加任何子 usage。
- [ ] 注入 `total_cost_usd=0.75` 与带 usage 子 transcript 的后端与前端单测通过，且为可证伪断言（非「载荷无字段」空跑）。
- [ ] 如新增 `model/` 导出 struct 字段，均为基础类型且 `frontend/wailsjs/` 三处同步；存量 `delegationEnabled=false` 默认不变。
- [ ] 未进入阶段 6–8 或 P2，未主动 commit / push / 归档；完成后停下报告改动文件清单、关键实现点、验证命令与结果、阶段 6 准备情况。

## 6. 硬边界

- 不改 `AiFunctionService`、不替换 `stream-json`、事件只走 `emitChatTaskEvent`、不改 `server/ws.go`、不加 `applySink` 行。
- 不实现阶段 6–8 或 P2；不新增 E2E；不改 M4 统计口径本身，只验证不累加。
- 新字段只用基础类型（禁具名 string）；不主动 commit / push / 归档（除非用户另行明确）。

## 7. 定义完成

- 后端与前端单测齐备并通过，构建/静态检查/测试命令全绿，覆盖率门禁不降级。
- 跨层契约同步核对无遗漏（如无新增 struct 字段则记录「无需同步」的核对结论）。
- 停下报告改动文件清单、关键实现点、验证命令与结果、阶段 6 准备情况；不进入后续阶段。

## 8. 总结

阶段 5 的交付核心是两条不变量的可证伪落地：成本只展示不汇总、token 按会话隔离。实现面限定在子 result 解析、子卡片展示与单测取证，M4 统计口径与父会话成本链路保持原样；任何累加行为都视为回归，由注入真实数据的单测拦截。
