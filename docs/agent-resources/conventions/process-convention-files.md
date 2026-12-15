---
title: 约定文件（conventions/）编写与变更同步规范
scope: [docs, conventions]
targets: [convention]
---

# 约定文件（conventions/）编写与变更同步规范

> 适用场景：在 `docs/agent-resources/conventions/` 下新增、修改或删除约定文件。
> 约定是所有 coding agent 共享的「该怎么做」，同时是规则派生物（`.claude/rules/`、`.opencodereview/rule.json`）的唯一来源——改了源文件就必须同步，否则 agent 读到的规则会与约定漂移。

| 项 | 值 |
|----|----|
| 类型 | 约定 |
| 创建时间 | 2026-11-05 |

## 文件格式

每个约定文件是一篇 Markdown，结构必须为：

1. **frontmatter（必填）**，三字段齐全：

   ```yaml
   ---
   title: 约定标题
   scope: [适用范围标签]
   targets: [目标对象标签]
   ---
   ```

   | 字段 | 说明 |
   |------|------|
   | `title` | 约定的完整标题，与正文一级标题一致 |
   | `scope` | 适用范围标签（如 `docs`、`vue`、`build`） |
   | `targets` | 规则作用的目标对象标签（如 `vue`、`store`、`transport`、`go`、`convention`）；同步时据此经三层递进（targets 映射 → 语义推断 → 项目结构收窄）推导规则生效的文件 glob，**填错会导致规则挂到错误的文件上** |

   frontmatter 缺失或字段不全时，`absf-convention-sync` 会检测到并提示修补，且修补源文件前须向用户确认，不静默修改。

2. **正文**：一级标题与 `title` 一致；开头用引用块说明适用场景；规则以祈使句书写，能判定「这样写违规」。参考同目录其他约定文件的写法。

3. 文件名用 **kebab-case + 域前缀**（`coding-*` / `docs-*` / `process-*` / `project-*` / `testing-*`），见名知义。

## 变更后必须同步

约定文件的**新增、修改、删除**都必须执行同步，调用**项目级技能** `absf-convention-sync`（名称裸写，不加插件前缀；它不是插件技能）：

```
/absf-convention-sync
```

同步会统一派生：

- `.claude/rules/<同名>.md`——带 `paths` frontmatter 的规则指针；删除约定文件时对应指针也会被清理
- `.opencodereview/rule.json`——按文件 glob 分组的 OCR 评审规则

**强制保障**：Stop hook（`docs/agent-resources/tools/scripts/harness/hooks/check-convention-sync.js`）在每次回合结束前比较约定源文件与两个派生物的修改时间，发现源文件更新而派生物未刷新时会阻止结束，直到同步完成。因此修改约定后应主动执行同步，不要依赖拦截兜底。
