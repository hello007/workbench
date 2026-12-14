# T5 新增轻量活动日志 service（头脑风暴中）

> **⛔ 本任务已终止（T4 = No-Go，判定日 2026-12-14）**：T4 Go/No-Go 门槛判定为 No-Go（G1 达标但 G2 零有效案例；证据见 [`../11-24-dashboard-t4-go-no-go-gate/decision.md`](../11-24-dashboard-t4-go-no-go-gate/decision.md)），按父任务 PRD §2 顺序表与 T4 PRD D8 做纯文档级终止。**本任务不得执行 `task.py start`，不再投入开发**；`task.json` 状态保持原样。如需重启，须先由用户显式推翻 T4 判定并修订协议。

## 摘要

本任务拟补齐「应用自身使用行为」数据基础，为 T6 周/月回顾导出与 T7 待办节奏提供可查询、可核对的活动数据。当前处于头脑风暴阶段：复用已有 T5 任务目录，状态仍为 `planning`，本次不激活实现、不修改业务代码。已核实 T4 门槛、现有概览埋点实现、下游任务口径与项目硬约束，发现初稿「照抄 `audit_log.go`」与 T4「必须复用 `OverviewOpenLog` 扩展」存在方向冲突，需逐项收敛。

## 目录

- [1. 任务定位](#1-任务定位)
- [2. 目标](#2-目标)
- [3. 已核实上下文](#3-已核实上下文)
- [4. 临时假设](#4-临时假设)
- [5. 初始需求（待收敛）](#5-初始需求待收敛)
- [6. 待决问题](#6-待决问题)
- [7. 验收标准（演进中）](#7-验收标准演进中)
- [8. 完成定义](#8-完成定义)
- [9. 明确不做](#9-明确不做)
- [10. 技术备注](#10-技术备注)
- [11. 决策记录](#11-决策记录)
- [12. 当前结论](#12-当前结论)

## 1. 任务定位

| 项 | 内容 |
|---|---|
| 父任务 | `11-24-personal-dashboard` |
| 执行顺序 | 第 6 项（序号 5），位于阶段 3 |
| 优先级 | P1 采集层地基 |
| 前置 | T4 判定为 Go；本项是 T6、T7 的地基 |
| 当前状态 | `planning`，会话已绑定本任务，但未执行 `task.py start` |
| 本轮范围 | 仅头脑风暴与 `prd.md` 收敛，不进入实现 |

## 2. 目标

补上唯一缺失的数据基础：应用自身使用行为。现状只有前端 `useRecentAccess` 的 localStorage（最多 50 条、无后端聚合、无 panel 维度），面板停留、文件预览、终端会话、命令频次均无采集。

## 3. 已核实上下文

### 3.1 任务门槛

- 父任务 `prd.md` §7（2026-11-26 更新）明确 T4 判定日 **2026-12-14 09:07** 与「T5–T11 保持 `planning`，须待 T4 结论显式解锁或显式终止」；同节 2026-11-27 更新补充「T4 仍保持 `in_progress` 至判定日，不提前归档」。
- T4 观察期为 W1 `2026-11-30 ~ 12-06`、W2 `2026-12-07 ~ 12-13`，观察期内冻结概览面板功能与埋点逻辑。
- T4 `prd.md` D8 规定：判 Go 的对称动作只是父 PRD 标注解锁 + 回写「当前状态」，子任务保持 `planning` 不动。
- 因此，在 2026-11-27 直接进入 T5 实现或执行 `task.py start` 会与父任务门槛冲突；本轮先做需求预研是可行边界，需由用户确认。

### 3.2 现有实现与契约

- T4 已落地 `service/overview_open_log.go`：`OverviewOpenLog` 是独立 O_APPEND 单行 JSONL 日志器，构造纯 `new`，不预建文件、不启动 goroutine；`Record(source)` 经 `validOverviewOpenSource` 白名单校验后写 `{ts, date, source}`；`ReadAll()` 只读解析，坏行/空行跳过，文件不存在返回空切片。
- `App.RecordOverviewOpen(source string) error` 位于 `app_overview.go`，委托 `overviewOpenLogSvc.Record(source)`，恒返回 `nil error`；写失败仅 service 内 `Logger().Warn` 降级。
- 日志路径为 `data/overview_opens.log`；部署版实机路径已确认为 `D:/Program Files/WorkBench/data/overview_opens.log`，由 `dataDir="data"` 相对进程工作目录解析。
- `docs/spec/overview-open-tracking.md` §3.2 明确：append-only JSONL 属 `docs/spec/data-atomic-write.md` 的「非 JSON 写入」豁免，**不走 `util.SaveJSON`**；整体覆盖型 JSON 仍须走原子写。
- 同一份 spec §3.2 与 `OverviewOpenLog` 源码注释均明确：**判 Go 后 T5 必须直接复用 `OverviewOpenLog` 扩展，不得另起一套计数定义**。
- T4 C1 明确不复用 `AuditLogger` / `AuditRecord` 闭集，避免污染 `QueryAuditLog` 读侧；`RecordOverviewOpen` 按 C4 不加入 `main.go` 的 `RPCHiddenMethods`，以保证桌面与浏览器双通道落同一文件。
- `service/audit_log.go` 具备 `write` 单点收口、`rotateLocked` 多档轮转、`QueryAuditLog` 过滤分页、`readSnapshot` 多档合并；`OverviewOpenLog` 目前无轮转、无分页、无过滤。
- T5 初稿写的是「照抄 `service/audit_log.go` 的 append-only JSONL + `QueryAuditLog` + 轮转 + `readSnapshot` 多档合并范式」，与 T4 C1 及 spec §3.2 的「复用同一日志器」方向存在冲突，需先裁决。

### 3.3 下游消费面

- T6 目标为周/月回顾自动导出，复用 `ExportAiTaskHistoryCSV` / `ExportAiTaskHistoryMarkdown`、T1 聚合结果与 T5 活动数据；摘要需含「功能使用」，且每项数据带来源与口径标注，导出 Markdown / CSV，中文不乱码。
- T7 目标为待办节奏指标，PRD 写明「用零采集成本暴露积压」，复用 `TempTodo` / `Prompt` 已有 `CreatedAt` / `CompletedAt`；指标为新建数、完成数、积压数、完成率、平均停留时长，并标注已完成项保留 30 天/500 条口径。
- 父任务把 T5 登记为 T6、T7 共同地基，但 T7 现有描述强调「零采集成本」且直接读 `temp_todos.json`，因此 T5 对 T7 的实际供给需在后续问题中澄清。

### 3.4 工程硬约束

- `AGENTS.md` 关键规则：新增 service 须在 `app_services.go` 加 `AppServices` 字段 + `NewAppServices` 构造行（2 处），构造纯 `new`，生命周期副作用留 startup/shutdown。
- 修改 App 方法签名或 `model/` 导出 struct 时，须手动同步 `frontend/wailsjs/` 绑定（App.js / App.d.ts / models.ts 三处）；`model/` 下具名 string 类型作绑定参数/返回值时须手补 `export type X = string`。
- 后端日志用 `log/slog`，service 调 `Logger()`，App 层调 `slog.X`；前端分流错误用 `model.AppError` 经 ErrorFormatter → `handleError` 按 code 分流；新增错误码须三处同步。
- 覆盖率门禁：后端 service ≥76%、前端 ≥70%；soak/泄漏三档轮次与 goleak、heap/goroutine 断言须满足 `docs/spec/perf-baseline.md` 与 `docs/spec/test-stability.md`。
- T5 初稿要求「`data/` 写入走 `util.SaveJSON` 原子写 + `util.BackupCorruptFile` 损坏留底」，但 T4 spec 已把 append-only JSONL 划为原子写豁免；两者边界需明确。
- T5 初稿要求「隐私数据面加入 `main.go` `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」；T4 C4 已授权写入方法不隐藏，二者需按「写入 / 查询」分别裁定。
- 不主动 commit / push；提交前 `git fetch origin` + `git rebase origin/master`；共享 master 禁 `--force`。

## 4. 临时假设

1. 本轮「开工」指启动 T5 头脑风暴与 PRD 预研，不代表越过 T4 门槛进入实现；待 Q1 确认。
2. T5 以扩展 `OverviewOpenLog` 为单点真相源，仅把 `audit_log.go` 当作轮转/查询实现范式参考，不另起计数定义；待后续问题确认。
3. 新增活动日志行须兼容既有 `overview_opens.log` 三字段旧行，保证 T4 判定证据与 T5 数据可比；待后续问题确认。
4. 写入类绑定方法继续双通道可达，查询/明细类出口按隐私要求隐藏；待后续问题确认。

## 5. 初始需求（待收敛）

- 采集面板切换、文件预览、终端会话、命令面板、待办完成事件。
- 事件可落盘、可查询、重启不丢。
- 不采集文件内容或命令正文等敏感载荷。
- 满足覆盖率、soak、goleak、跨层绑定同步与浏览器通道隐私边界。

## 6. 待决问题

**Q1（本轮唯一待答）**：在 T4 判定日为 2026-12-14、父 PRD 明确 T5–T11 须待显式解锁的前提下，本轮 T5 开工边界按哪种方式执行？

后续待收敛（暂不提问）：日志器复用与旧行兼容策略、事件 schema 与最小事件集、写入方式（`util.SaveJSON` 豁免口径）、查询出口与浏览器通道隐藏边界、T6/T7 消费口径、轮转/保留窗口、失败降级与测试矩阵。

## 7. 验收标准（演进中）

- [ ] 事件可落盘、可查询、重启不丢。
- [ ] 覆盖率与 soak 门禁通过。
- [ ] 浏览器通道下该数据不可见。
- [ ] T4 判定证据与 T5 数据口径可比，不出现两套计数定义。
- [ ] T6 可消费「功能使用」摘要，T7 消费边界明确且不重复采集。

## 8. 完成定义

- 代码门禁：`go vet ./...`、`go test ./...`、`npm test`、`npm run build` 通过；覆盖率 service ≥76%、前端 ≥70% 不下降。
- 跨层契约：`app_services.go` 两处装配、`frontend/wailsjs/` 三处同步、`RPCHiddenMethods` / `isBrowserChannel()` 按结论收口。
- 文档：功能完成后确认是否需要更新 `README.md`；新增深度契约按 `AGENTS.md` 两级分流写入 `docs/spec/` 与「关键规则」清单。
- 不主动 commit / push；提交由用户决定。

## 9. 明确不做

- 不做全局埋点 SDK。
- 不上报云端。
- 不采集文件内容、命令正文等敏感载荷。
- 不在本轮头脑风暴阶段执行 `task.py start`、不改业务代码、不越过 T4 门槛。

## 10. 技术备注

- 会话指针已绑定 `.trellis/tasks/11-24-dashboard-t5-activity-log-service`，`task.py current --source` 返回 `session` 来源；`task.json.status` 仍为 `planning`。
- 已读：父任务 `prd.md`、T4 `prd.md`、T6/T7 `prd.md`、`docs/spec/overview-open-tracking.md`、用户全局 `CLAUDE-编码原则.md`、`.trellis/workflow.md`。
- CodeGraph 已核实：`service/overview_open_log.go`、`service/overview_open_log_test.go`、`app_overview.go`、`service/audit_log.go` 的写入/轮转/查询结构，以及 `AppServices` / `NewAppServices` 装配范式。
- `docs/spec/README.md` 与 `docs/spec/data-atomic-write.md`、`docs/spec/app-services-assembly.md`、`docs/spec/perf-baseline.md`、`docs/spec/browser-channel.md` 为后续实现阶段应纳入 `implement.jsonl` / `check.jsonl` 的候选规范。
- 本 PRD 只记录已核实事实与待决问题；尚未开展外部方案调研，暂无 `research/*.md` 产物。

## 11. 决策记录

暂无。待 Q1 及后续逐问结论产生后补写 ADR-lite（背景 / 决策 / 后果）。

## 12. 总结

T5 已具备可复用的 T4 埋点日志器与明确工程约束，但初稿技术方向与 T4 契约冲突，且 T4 门槛尚未判定。当前只能进行需求预研，不能直接进入实现。首项必须确认的是「开工边界」：仅预研、显式提前解锁，还是暂停至 T4 结论。
