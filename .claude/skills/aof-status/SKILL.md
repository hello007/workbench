---
name: aof-status
description: aof 任务工作流状态查询与维护命令族：/aof-status 查询、set 变更状态、unblock 解除阻塞、list 任务列表、note 追加进度记录。当用户要查看任务状态/列表、回退、阻塞、记进度时使用。
---

# /aof-status — 状态查询与维护命令族

## 查询当前任务

```bash
python .aof/scripts/task.py status [--task <任务id>]
```

输出：标题、状态、三文档确认情况、最近一条历史、允许的下一步动作。

当前任务是父任务时（输出含子任务汇总行），读取其 `prd.md` 第 8 节「子任务与执行顺序」：按顺序列出子任务，并指出第一个状态非 `done` 的子任务作为下一步建议。该章节缺失、为空或为选填未填写时不报错，仅提示「父 prd 未记录执行顺序」；读取结果只用于展示，不参与任何门禁判定。

无活跃任务时不算错误：输出任务摘要与下一步命令（有任务列最近 3 个并提示 `/aof-resume`，无任务提示 `/aof-create`），退出码 0；`--task` 指向不存在的任务属真实错误，退出码 1。

## 任务列表

```bash
python .aof/scripts/task.py list [--status planning|designing|implementing|checking|done|blocked]
```

`*` 标记活跃任务；按更新时间倒序。

## 变更状态（不推荐）

```bash
python .aof/scripts/task.py set <状态> --note "<原因>"
```

- 优先使用 `/aof-approve`、`/aof-check`（带文档校验）；`set` 仅用于合法回退（相邻前一状态）。
- 状态机约束：仅相邻正向 / 相邻回退；跳步默认拒绝，特批经 `--force` 逃生阀（强制备注留痕）。
- 回退示例：`python .aof/scripts/task.py set designing --note "设计需返工"`（从 implementing 回退）。

## 阻塞与解除

```bash
python .aof/scripts/task.py set blocked --note "<阻塞原因>"     # 任意状态可阻塞，必须填原因
python .aof/scripts/task.py unblock [--note "<备注>"]           # 解除后回到阻塞前状态
```

## 跳步逃生阀（慎用）

```bash
python .aof/scripts/task.py set <状态> --force --note "<特批原因>"
```

跳过相邻校验的紧急通道；原因强制留痕（history 记 `--force 跳步`），仅用于特批场景。

## 任务归档

```bash
python .aof/scripts/task.py archive [--task <任务id>]
```

仅 done 任务可归档，移入 `tasks/archive/<YYYY-MM>/`；若为活跃任务同时清除指针。

> 本命令只搬目录，不做改动检查、不写会话日志。需要完整的收口流程（检查 + 日志 + 归档）请用 `/aof-finish`。

## 追加进度记录

```bash
python .aof/scripts/task.py note "<进度内容>" [--actor <记录人>]
```

`progress_notes` 只记过程（实现进展、发现、决策上下文），状态变更由命令自动写入 `history`，两者不混写。恢复任务（/aof-resume）会显示最近 3 条。

## 规则

- 被拒绝的流转把错误原因原样转告用户；不得手工编辑 task.json 绕过。
- 每次变更 `--actor` 填真实操作者。
