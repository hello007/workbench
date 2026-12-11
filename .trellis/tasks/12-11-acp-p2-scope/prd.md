# ACP P2 需求收敛设计（PRD）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | 硬边界（用户指定，不可突破） |
| 5 | Assumptions |
| 6 | Open Questions（四项，已逐项收敛） |
| 7 | Requirements |
| 8 | Acceptance Criteria |
| 9 | 技术方案与跨层同步判定 |
| 10 | 测试策略 |
| 11 | Out of Scope |
| 12 | 总结 |
| 13 | Technical Notes |

## 1. 摘要

本轮对 ACP P2 的四项候选能力——worktree 隔离、多 provider 接入、task DAG、decision gates——逐项收敛首批范围、优先级与验收口径，只做设计不写生产代码。P1 八阶段已提交归档（阶段 8 提交 `c8038b19`），P2 从独立任务 `.trellis/tasks/12-11-acp-p2-scope/` 开始，不触碰已归档的阶段 1–8。

**收敛结论（实现阶段已修正）**：worktree 隔离延后；P2 首批按「多 provider 能力字段契约收口 → task DAG 契约设计 → decision gates 关卡语义设计」排序推进。三项均限定在契约与语义层，不替换 `claude stream-json`、不改 `AiFunctionService`、不改事件出口与前端降级路径。task DAG 的失败传播策略已确认为「独立分支继续」。

**Q2 范围修正**：实现前只读调研证实，当前代码只有方向相反的本地 MCP server `initialize`，没有 ACP agent 协议客户端；`DiscoverChatClis` 是纯只读 PATH/shim 解析，新增真正的 ACP 握手需要新协议客户端与进程管理，超出六条硬边界。用户已确认按推荐方案，把 Q2 收敛为「能力字段契约收口」，真正 ACP `initialize` 握手延后（见 `research/acp-initialize-feasibility.md`）。

## 2. Goal

在 P1 已落地的委派工具面、`requestId` 幂等、父子投影、`eventSeq` 二维判别与成本隔离契约之上，确定 P2 首批做什么、按什么顺序做、每项的可验收标准；把 P1 沉淀的 Extensibility 承诺（多 provider 时能力声明升级为 ACP `initialize` 握手、前端降级路径不变）与已知协议残余风险（result 行无轮次标识）纳入设计边界。

## 3. What I already know

- 用户明确：P2 只做设计、不写生产代码；逐项提问收敛，一次一问，每项都问优先级与验收口径并给推荐答案；收敛后写 PRD 与整理 `implement.jsonl` / `check.jsonl`；最后才询问是否 `task.py start`。本轮不 commit、不 push、不归档、不实现 P2 代码。
- P1 归档 PRD（`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md`）八项决策已全部收敛并落地；Out of Scope 把 worktree 隔离、多 provider 接入、task DAG、decision gates 明确列为 P2 范畴。
- `docs/spec/ai-chat-service.md` §11 Extensibility：P2 多 provider 接入时，能力声明从静态标注升级为 ACP `initialize` 握手，前端降级路径不变。
- `docs/spec/ai-chat-service.md` §11 协议残余风险：stream-json result 行无轮次标识、同会话各轮 `session_id` 相同，本轮已有输出后到达的上一轮迟到重复 result 与本轮真 result 不可区分；根治需 CLI 提供轮次标识。P2 设计不得用输出计数类推断伪装修复。
- P1 已落地的可复用基线：`emitChatTaskEvent` 统一出口与 `eventEmitMu → s.mu → emitCurrent` 锁序、`announceSubagent` 父子投影、`workState` 五态与 `stopReason` 仅 idle 有效、`requestId` + `eventSeq` 二维判别、子成本只展示不进父/M4、前端 `data-session-id` 等语义锚与 E2E 纪律。

## 4. 硬边界（用户指定，不可突破）

| 硬边界 | P2 三项首批设计中的具体约束 |
|---|---|
| 不替换 `claude stream-json` 通道 | 握手仅用于能力发现；执行与流式解析仍走现有 `buildChatArgs` / `parseChatStreamLine`，不接 ACP JSON-RPC 传输 |
| `AiFunctionService` 零改动 | 能力发现与编排语义只在 ChatService 域设计；AI 功能域不在同步面内 |
| 事件仍走 `emitChatTaskEvent` | 握手结果、DAG 状态汇聚、gate 触发均不新增事件前缀；公告先行与序号注入由统一出口保证 |
| `applySink` 仅复核 | P2 不新增带事件的独立 service；复核既有 `chatSvc.SetEventSink(sink)` 仍在列即可 |
| 不改 `server/ws.go` | 补发判别依赖 `requestId` + `eventSeq` 业务键，不依赖 WSHub seq，不碰 Emit/广播锁序 |
| 降级路径保持不变 | 握手失败/超时/未知 CLI 回落 P1 静态标注或保守全 false；前端能力缺省等价全 false；DAG/gate 不可用时保持 P1 单委派行为 |

## 5. Assumptions

- P2 首批范围按 Q2 → Q3 → Q4 排序；四项能力的优先级已逐项确认。
- 协议残余风险属于 CLI 侧限制，P2 只做风险登记与边界约束，不声称可修复。
- **【Q3 已确认】** task DAG 的子任务失败传播取「独立分支继续」，依据 P1 父取消仅级联等待中的直接子、不等待后代可继续的语义。

## 6. Open Questions（四项，已逐项收敛）

| 编号 | 主题 | 优先级 | 验收口径 | 状态 |
|---|---|---|---|---|
| Q1 | worktree 隔离 | **延后**（P2 首批不做） | 将来实施时：每个子会话独立 worktree；结束/取消后 worktree 可回收；父子工作树路径互不污染；`sessionId`/`requestId` 事件语义不变；创建或回收失败明确报错并保留主工作树，不静默降级到共享树 | 已收敛（用户确认「延后」） |
| Q2 | 多 provider 接入 | **P2 首批最高**（实现阶段修正：能力字段契约收口，真正 ACP 握手延后） | 修正后口径：① `chatCliCapabilitiesFor` 保持能力来源唯一单点；② 明确 `{subagents,cancel,resume}` 全 bool、`omitempty`、未知 CLI / 字段缺省恒 false，语义为「本仓已接入」而非 CLI 原生；③ 补齐后端静态标注与前端缺字段降级的可证伪测试；④ 更新 `docs/spec/ai-chat-service.md`，把 ACP 握手标为延后/条件触发；⑤ 不新增 App 方法、字段、事件，不改 `models.ts` 结构，`server/ws.go` 与 `AiFunctionService` 零改动。原「握手成功覆盖静态值」口径因现有依赖无法实现而作废，见 `research/acp-initialize-feasibility.md` | 已收敛（用户确认「按推荐」修正） |
| Q3 | task DAG | **P2 首批第二**（仅契约设计，不实现调度器） | 已收敛：① 依赖关系可声明且无环校验，成环被拒并明确报错；② 子任务完成/失败状态可汇聚到父任务，事件仍走 `emitChatTaskEvent`，`requestId`/`eventSeq` 二维判别不变；③ 失败传播策略——**「独立分支继续」**（对齐 P1 父取消仅级联等待中直接子、不等待后代可继续的语义）；④ 不改 `server/ws.go`、不改 `AiFunctionService`、前端降级路径不变 | 已收敛（用户确认「可以」及「独立分支继续」传播策略） |
| Q4 | decision gates | **P2 首批第三**（关卡语义设计，不新增交互组件） | 已收敛：① 关卡状态复用 `workState=requires_action`，`stopReason` 仍仅 idle 有效，不新增第五态；② 关卡触发事件仍走 `emitChatTaskEvent`，按 `requestId`/`eventSeq` 判别，不新增事件前缀；③ 用户决策复用现有问题卡片与审批应答链路（子会话路由），父会话不可代答；④ 超时/取消按既有 `settleApprovals` 自动 deny 并发 `chat-approval:cancelled`；⑤ 前端降级路径不变，不改 `server/ws.go`、`AiFunctionService`，`applySink` 仅复核 | 已收敛（用户确认「可以」） |

## 7. Requirements

- 仅设计，不写生产代码、不运行 `task.py start`（除非用户最终确认）。
- 逐项收敛 P2 四项能力的优先级与验收口径，每项一问、附推荐答案。
- **【Q1】** worktree 隔离延后至 P2 首批之外；验收口径按第 6 节登记，本轮不设计实现细节。
- **【Q2】** 多 provider 接入列 P2 首批最高，实现阶段修正为能力字段契约收口；真正 ACP `initialize` 握手因缺协议客户端且超出硬边界而延后，详见 `research/acp-initialize-feasibility.md`。
- **【Q3】** task DAG 列 P2 首批第二，仅契约设计不建调度器；失败传播「独立分支继续」（推导自 P1 级联语义，用户已确认）。
- **【Q4】** decision gates 列 P2 首批第三，仅关卡语义设计，复用 `requires_action` 与现有交互链路。
- 最终 PRD 明确首批范围、延后项、硬边界、跨层同步判定、测试策略。

## 8. Acceptance Criteria

- [x] Q1–Q4 逐项收敛：每项给出优先级与验收口径。
- [x] PRD 列明六条硬边界与 P2 首批范围、延后项。
- [x] `implement.jsonl` / `check.jsonl` 整理完成（仅 spec / research 文件）。
- [x] 用户确认 Q3 失败传播策略为「独立分支继续」。
- [x] 用户确认运行 `task.py start` 进入实现阶段。
- [ ] 未写生产代码、未 commit / push、未归档（本轮设计阶段保持；进入实现阶段后按新任务推进）。

## 9. 技术方案与跨层同步判定

### 9.1 首批范围与顺序

| 顺序 | 能力 | 设计深度 | 边界 |
|---|---|---|---|
| 1 | 多 provider 能力字段契约收口 | 字段语义与降级可证伪测试 | 保持 `chatCliCapabilitiesFor` 单一来源；明确 bool/`omitempty`/未知恒 false 与「本仓已接入」语义；更新规范把真正握手标为延后；不新增字段/方法/事件 |
| 2 | task DAG | 依赖声明、无环校验、状态汇聚、失败传播语义 | 不实现调度器；复用 P1 委派与父子投影；失败传播「独立分支继续」 |
| 3 | decision gates | gate 触发/决策/超时取消语义 | 复用 `requires_action`、`chat-question`、`chat-approval`，不新增交互组件 |

### 9.2 协议残余风险的边界登记

- **不修复声明**：P2 不在 result 行注入轮次标识，不改 CLI 协议；已知「本轮已有输出后上一轮迟到重复 result 与本轮真 result 不可区分」继续登记为残余风险。
- **禁止伪修**：不得用输出计数、文本指纹等推断方式吞掉真 result；`resultEligible` 与错误帧无条件认领口径保持 P1 现状（见 `docs/spec/ai-chat-service.md` §11 阶段 5 增量）。

### 9.3 跨层同步判定（本轮仅判定，不执行）

| 同步项 | P2 判定 | 依据 |
|---|---|---|
| `model/` 导出 struct | 条件触发 | 仅当握手结果或 DAG/gate 契约要求新增/扩展字段时触发；新字段限基础 `string`/`bool`/数字，禁具名 string |
| App 方法签名 | 条件触发 | 仅当新增能力发现或 DAG 查询 RPC 时触发；`RunChat` 签名不变 |
| `frontend/wailsjs/` 三处 | 随 struct / 签名触发 | `App.js`/`App.d.ts`/`models.ts` 同步；具名 string 须手动补 `models.ts` 别名 |
| 错误码三处 | 条件触发 | 仅当新增 handshake/DAG/gate 专属错误码时触发；仍需三处同步 |
| `web_serve.go applySink` | 仅复核 | P2 不新增带事件的独立 service，事件经既有 ChatService sink；复核 `chatSvc.SetEventSink(sink)` 在列 |
| `server/ws.go` | 不触发 | 补发判别用 `requestId` + `eventSeq` 业务键，不碰 Emit/广播锁序 |
| `RPCHiddenMethods` | 条件触发 | 若新增纯桌面数据面方法须登记；能力发现面向两端，保持开放 |
| 新增一级面板 | 不触发 | 复用 AiChatPanel 现有分桶与卡片 |

## 10. 测试策略

| 类型 | 范围 | 关键断言 |
|---|---|---|
| 后端单测 | 握手能力发现、DAG 契约、gate 语义 | 握手成功覆盖静态标注；失败/超时/未知 CLI 回落保守值；DAG 成环拒绝、状态汇聚、失败传播「独立分支继续」；gate 触发用 `requires_action`、超时/取消走 `settleApprovals` 自动 deny；事件均经 `emitChatTaskEvent` |
| 前端单测 | aiChat store / AiChatPanel | 能力字段缺省等价全 false 的降级展示；`requestId` + `eventSeq` 判别不变；gate 卡片按子会话路由、父不代答 |
| E2E | ai-chat.spec.js | 从 `fixtures.js` 引入 `{ test, expect }`，mock 单一数据源 `wails-mock-defaults.js`；语义锚不依赖 `nth(n)`；禁 `waitForTimeout`；不新增 spec 目录故无需改 vitest `test.exclude` |
| 残余风险验证 | 回归断言 | 不得出现「输出计数推断 result 归属」类伪修；重复 result 在可判定窗口不认领的 P1 断言保持 |

## 11. Out of Scope

- 本轮不修改任何业务代码（Go / Vue / 配置 / 测试皆不写）。
- 不替换 `claude stream-json` 通道、不接入 ACP JSON-RPC 传输。
- 不修改 `AiFunctionService`。
- 不触碰已归档的 P1 阶段 1–8 任务。
- 不实现 worktree 隔离（Q1 延后）、不实现新 provider 执行通道、不实现 ACP `initialize` 握手客户端（Q2 实现阶段修正为延后）、不实现 DAG 调度器、不新增 gate 交互组件。
- 不修复 result 行无轮次标识的协议残余风险。
- 不执行 `git commit` / `git push`、不归档。
- 不运行 `task.py start`（除非用户明确确认；本次已获用户确认）。

## 12. 总结

P2 的本质是「在 P1 真实委派闭环之上升级能力发现与编排语义，而不动执行与事件主干」。四项候选中 worktree 隔离延后，首批三项分别解决「能力从哪来」（ACP `initialize` 握手，失败回落静态标注）、「任务怎么组织」（DAG 契约，无环校验与状态汇聚）、「何时让人决策」（gate 复用 `requires_action` 与既有审批链）。全程保持六条硬边界：不换传输、`AiFunctionService` 零改动、事件仍走 `emitChatTaskEvent`、`applySink` 仅复核、不改 `server/ws.go`、降级路径不变。Q3 失败传播策略已确认为「独立分支继续」，无遗留待确认项。

## 13. Technical Notes

- 新任务目录：`.trellis/tasks/12-11-acp-p2-scope/`，状态 in_progress（用户确认后已执行 `task.py start`）。
- 输入材料：P1 归档 PRD、P1 阶段 8 提交 `c8038b19`、`docs/spec/ai-chat-service.md` §11 与 Extensibility、`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` 的八项决策与 Out of Scope。
- 研究文件：[`research/acp-initialize-feasibility.md`](research/acp-initialize-feasibility.md) — 现有依赖无法实现真正 ACP 握手，Q2 收敛为能力字段契约收口。
- 关键规范：`docs/spec/ai-chat-service.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/logging-and-errors.md`、`docs/spec/browser-channel.md`、`docs/spec/e2e-testing.md`、`docs/spec/dashboard-metrics.md`。
- 实现阶段若启动，需先按 `trellis-before-dev` / `implement.jsonl` 注入 `docs/spec/ai-chat-service.md` 等规范，再由 `task.py start` 进入 in_progress；本次已获用户确认执行 start。
