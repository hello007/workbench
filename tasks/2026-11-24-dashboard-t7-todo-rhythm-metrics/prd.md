# T7 增加待办节奏指标

> **⛔ 本任务已终止（T4 = No-Go，判定日 2026-12-14）**：T4 Go/No-Go 门槛判定为 No-Go（G1 达标但 G2 零有效案例；证据见 [`../11-24-dashboard-t4-go-no-go-gate/decision.md`](../11-24-dashboard-t4-go-no-go-gate/decision.md)），按父任务 PRD §2 顺序表与 T4 PRD D8 做纯文档级终止。**本任务不得执行 `task.py start`，不再投入开发**；`task.json` 状态保持原样。如需重启，须先由用户显式推翻 T4 判定并修订协议。

- 父任务：`11-24-personal-dashboard`，执行顺序第 8 项（序号 7）
- 阶段 / 优先级：阶段 3 P1 / P1
- 前置：T5；与 T6 可并行
- 状态：planning（仅登记，未 start）

## 目标

用零采集成本暴露积压，回答「事情是不是越堆越多」。

## 复用点

`TempTodo` / `Prompt` 已有 `CreatedAt` / `CompletedAt` 时间戳。指标：新建数、完成数、积压数、完成率、平均停留时长。可视化：迷你趋势 + 列表。已完成项保留 30 天/500 条，须标注该口径。

## 验收标准（可测试）

积压与完成率可见；数值与 `temp_todos.json` 一致；保留窗口口径有显式提示。

## 不做的事

不做复杂预测，不做目标/OKR 体系，不接外部日历。
