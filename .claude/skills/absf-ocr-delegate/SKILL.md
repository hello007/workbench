---
name: absf-ocr-delegate
description: >
  open-code-review (OCR) 的委托模式。OCR 不调用 LLM endpoint，而是指导
  宿主 agent 自行执行 code review，OCR 仅提供确定性工程能力：文件选择与
  规则解析。当宿主 agent 应使用自身 LLM 能力驱动 review 时使用。
  调用名：项目级技能，名称裸写（如 absf-ocr-delegate），不加插件前缀。
license: Apache-2.0
compatibility: >
  需要安装 `ocr` CLI (通过 `npm install -g @alibaba-group/open-code-review`
  或 GitHub release binary)。不需要配置 LLM endpoint —— 委托模式在 OCR
  侧是 LLM-free 的。
metadata:
  author: alibaba
  homepage: https://github.com/alibaba/open-code-review
  version: "1.0.0"
---

# Open Code Review — 委托模式

一个 AI code review 技能，OCR 提供确定性工程能力（文件过滤、规则解析），宿主 agent 使用自身智能和工具执行实际 review。

## 前置条件

```bash
which ocr || where ocr || echo "NOT INSTALLED"
```

如果 `ocr` 未安装：

```bash
npm install -g @alibaba-group/open-code-review
```

委托模式不需要 LLM 配置。

## 工作流

### 步骤 1：Preview — 确定待审查内容

```bash
ocr delegate preview --format json [--from <ref> --to <ref>] [--commit <hash>] [--exclude <patterns>]
```

输出内容：
- **mode**（workspace / range / commit）
- **from / to / commit / merge_base** — 用于构造 git 命令的 ref 元数据
- **待审查文件列表** — 路径、状态、增删行数
- **排除的文件** — 附排除原因

**常见调用方式：**

| 场景 | 命令 |
|----------|---------|
| Workspace 变更 | `ocr delegate preview` |
| Branch 比较 | `ocr delegate preview --from main --to feature` |
| 单个 commit | `ocr delegate preview -c abc123` |

### 步骤 2：获取文件规则

```bash
ocr delegate rule --format json <path1> <path2> ...
```

传入步骤 1 的待审查文件路径。输出按规则内容分组 — 共享相同规则的文件出现在同一组下，避免重复。

> 项目自定义规则存放在 `.opencodereview/rule.json`，由项目级技能 `absf-convention-sync`（名称裸写，不加插件前缀）从约定文档编译生成。

### 步骤 3：获取 Diff

根据步骤 1 的 mode/ref 信息直接使用 git：

**Range 模式**（preview 输出中提供了 merge_base）：
```bash
git diff <merge_base>..<to> -- <path>
```

**Commit 模式**：
```bash
git show <commit> -- <path>
```

**Workspace 模式**：
```bash
# Tracked 文件
git diff HEAD -- <path>
# 新增的 untracked 文件 — 直接读取（整个文件都是新代码）
cat <path>
```

### 步骤 4：审查每个文件

创建包含所有 `reviewable_files` 条目的 checklist。对每个待审查文件：

使用 `(path, status)` 作为 checklist 标识。Workspace 模式可能对同一路径报告两次（staged 删除后跟 untracked 重建）。

1. 获取其 diff（步骤 3）
2. 查阅其 Rule Group（来自步骤 2）获取 review checklist
3. 结合项目约定文档（`docs/agent-resources/conventions/`）执行彻底评审
4. 标记文件为 `reviewed`，或 `skipped` 并说明具体原因

对于大规模变更，按共享规则和 diff 大小分批 review。不要在发现第一个高严重性问题后停止。

### 步骤 5：格式化输出

每条 comment 必须遵循以下结构：

| 字段 | 类型 | 必需 | 描述 |
|-------|------|----------|-------------|
| path | string | 是 | 相对文件路径 |
| content | string | 是 | 描述问题的 review comment |
| start_line | integer | 否 | 新文件中的起始行 |
| end_line | integer | 否 | 新文件中的结束行 |
| category | enum | 否 | bug, security, performance, maintainability, test, style, documentation, other |
| severity | enum | 否 | critical, high, medium, low |

### 步骤 6：分类并报告

报告前，验证所有 preview 的文件都已被处理。在摘要中包含 `total_files`、`reviewed_files`、`skipped_files` 和 `coverage_rate`。被跳过的文件必须包含原因。

按严重性分组结果：

- **Critical/High**：Bug、安全问题、数据丢失风险 — 总是报告
- **Medium**：性能问题、错误处理缺口、可维护性问题 — 结合上下文报告
- **Low**：风格细节、次要建议 — 仅在明确有价值时报告

默默丢弃可能的误报。

### 步骤 7：修复（可选）

如果用户请求"review and fix"：
- 直接应用 High/Critical 修复
- 描述需要人工介入的 Medium 修复
- 跳过 Low 优先级项，除非修复很简单

## 子命令参考

| 命令 | 用途 |
|---------|---------|
| `ocr delegate preview` | 哪些文件需要 review + mode/ref 元数据 |
| `ocr delegate rule <path...>` | 按内容分组的 review 规则 |

## 共享 Flag

| Flag | 描述 |
|------|-------------|
| `--from <ref>` | Range 模式的源 ref |
| `--to <ref>` | Range 模式的目标 ref |
| `-c, --commit <hash>` | 单 commit 模式 |
| `--repo <path>` | 仓库根目录（默认：cwd） |
| `--rule <path>` | 自定义 rule.json 路径 |
| `--exclude <patterns>` | 逗号分隔的排除 pattern |
| `-b, --background <text>` | 业务上下文 |
| `-B, --background-file <path>` | 从 Markdown 读取业务上下文 |
| `-f, --format <text\|json>` | 输出格式；agent 集成使用 `json` |

## 注意事项

- **OCR 侧不需要 LLM** — 委托模式从不调用 LLM。所有智能来自宿主 agent。
- **规则是分组的** — 共享相同规则的文件在输出中分组在一起。每次调用可以传递任意数量的路径；对于大规模变更，可以在 review 时按批次获取规则。
- **工作目录很重要** — `ocr delegate` 在当前目录的 Git 仓库上操作。使用 `--repo /path` 覆盖。
- **Workspace 模式中的 untracked 文件** — `preview` 包含 untracked 文件。对于这些文件，直接读取文件而不是使用 `git diff`。
- **背景上下文** — 当有需求上下文时，向 `preview` 传递 `--background`；它会出现在输出中供你在 review 期间参考。
- **覆盖率是强制的** — 每个 `reviewable_files` 条目必须以 reviewed 或显式 skipped 结束；不要默默忽略文件。
