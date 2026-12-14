---
name: aof-resume
description: aof 任务工作流跨会话恢复。当用户要求继续任务、恢复上下文、接着上次的活干时使用。输出任务状态、三文档路径、最近进度与当前约束，并设为活跃任务。
---

# /aof-resume — 跨会话恢复

## 执行步骤

**每回合开头先执行** `python .aof/scripts/task.py status`，确认活跃任务、状态与下一步后再开始下列步骤（DSH 等无 hook 平台不会自动注入任务摘要）。

1. 用户未指定任务时先看活跃任务：`python .aof/scripts/task.py list`（`*` 为活跃），让用户选择或直接恢复活跃任务。
2. 执行：

```bash
python .aof/scripts/task.py resume [--task <任务id>]
```

3. 复述给用户：任务目标（读 prd.md 首节即可，不加载全文）、当前状态、三文档确认情况、最近进度、当前状态约束。
4. 按输出的「下一步」建议行动：
   - planning → 继续打磨/确认 prd.md
   - designing → 编制/确认 design.md 或 implement.md
   - implementing → 按 implement.md 继续编码
   - checking → 验收由子 agent 独立执行；未派发时提示开启新会话执行 `/aof-check passed|failed`
   - blocked → 提示解除阻塞

## 上下文清单（implementing 状态推荐）

恢复实现类任务后执行：

```bash
python .aof/scripts/task.py context
```

从 implement.md「涉及文件列表」解析建议注入的文件清单（缺失文件会标注）；按清单读取必要文件，不扫描全仓库。清单调整直接编辑 implement.md 对应章节。

## 规则

- 恢复只读摘要，不把三文档全文灌入上下文；需要时再按路径读对应文档。
- resume 会更新活跃任务指针（`tasks/.active`）。
