# Skills 目录

> 项目专用 skill 放在此目录。每个 skill 一个子目录，包含 `SKILL.md` 和相关脚本/资源。
> 详细语法见 Claude Code 官方文档：Skills 配置。

## 目录结构

```
.claude/skills/
└── my-skill/
    ├── SKILL.md          # skill 定义（必需）
    ├── scripts/          # 脚本（可选）
    │   └── helper.py
    └── assets/           # 资源文件（可选）
```

## SKILL.md 示例

```markdown
---
name: my-skill
description: 简要描述这个 skill 做什么
---

# 使用说明

当用户提到 xxx 时，调用此 skill...
```

## 命名约定

- 目录名即 skill 名，用 kebab-case
- `SKILL.md` 文件名固定，区分大小写
