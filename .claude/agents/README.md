# Agent 模板

> 项目专用 agent 定义放在此目录。每个 `.md` 文件定义一个 agent 类型。
> 详细语法见 Claude Code 官方文档：Agents 配置。

## 示例

```markdown
---
name: absf-code-reviewer
description: 对项目代码改动做评审。改完一批代码后、提交或合并前使用。
tools: [Glob, Grep, Read, Bash]
---

# 角色

你是一个代码质量评审 agent，负责对项目中的代码变更进行审查...
```

## 命名约定

- 文件名与 agent name 一致：`<agent-name>.md`
- 职责单一，每个 agent 专注一种场景
