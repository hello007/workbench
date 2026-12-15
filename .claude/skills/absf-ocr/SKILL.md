---
name: absf-ocr
description: >
  使用 alibaba/open-code-review 的 `ocr` CLI 对 Git 变更执行 AI code review。
  当用户要求 review 代码、review pull request、review staged/unstaged 变更、
  review commit、或比较 branch 查找代码质量问题时使用。生成行级 review
  comment，并可在请求时自动应用修复。配合项目自定义的 `.opencodereview/rule.json`
  规则，可检测各类问题，包括 bug、安全漏洞、性能问题和代码质量问题。
  调用名：项目级技能，名称裸写（如 absf-ocr），不加插件前缀。
license: Apache-2.0
compatibility: >
  需要安装 `ocr` CLI (通过 `npm install -g @alibaba-group/open-code-review`
  或 GitHub release binary)。首次运行前需要配置 LLM（Anthropic 或
  OpenAI-compatible）。
metadata:
  author: alibaba
  homepage: https://github.com/alibaba/open-code-review
  version: "1.0.0"
---

# Open Code Review

一个调用 [open-code-review](https://github.com/alibaba/open-code-review) (`ocr`) 的技能 — 读取 Git diff 并生成结构化的行级 review comment。

## 前置条件检查

开始 review 前，验证环境：

```bash
# 1. 检查 CLI 是否已安装
which ocr || where ocr || echo "NOT INSTALLED"

# 2. 验证 LLM 连通性
ocr llm test
```

如果 `ocr` 未安装，先安装：

```bash
npm install -g @alibaba-group/open-code-review
```

如果 `ocr llm test` 失败，用户必须配置 LLM。用以下选项之一指导他们：

**选项 A — 环境变量（最高优先级，推荐用于 CI）：**

```bash
export OCR_LLM_URL=https://api.anthropic.com/v1/messages
export OCR_LLM_TOKEN=<api-key>
export OCR_LLM_MODEL=claude-opus-4-6
export OCR_USE_ANTHROPIC=true
```

**选项 B — 持久化配置：**

```bash
ocr config set llm.url https://api.anthropic.com/v1/messages
ocr config set llm.auth_token <api-key>
ocr config set llm.model claude-opus-4-6
ocr config set llm.use_anthropic true
```

停在这里并请求用户提供凭据 — 永远不要编造或硬编码 API key。

## 工作流

### 步骤 1：收集业务上下文

分析 review 目标（commit、branch 或变更）以提取简洁的业务上下文。通过 `--background` 传递此上下文以提升 review 质量。

### 步骤 2：运行 Code Review

使用适当的 flag 运行 OCR 命令。**在可用时总是通过 `--background` 传递业务上下文**：

```bash
ocr review --audience agent --background "业务上下文" [user-args]
```

**参数处理：**

- **背景上下文**（推荐）：使用 `--background "context"` 或 `-b "context"` 提供业务上下文以提升 review 质量
- **默认**（无用户参数）：review staged、unstaged 和 untracked 变更（workspace 模式）
- **特定 commit**：使用 `--commit` 或 `-c` review 单个 commit 相对其 parent 的变更
- **Branch 比较**：使用 `--from <ref>` 和 `--to <ref>` review 两个 ref 之间的 diff
- **超时**：默认每个文件超时 10 分钟；用 `--timeout <minutes>` 调整
- **并发**：默认并发 8 个文件 worker；如果遇到 rate limit 用 `--concurrency <n>` 降低
- **Preview 模式**：使用 `--preview` 或 `-p` 预览哪些文件将被 review，不运行 LLM

**常见调用模式：**

| 用户说 | 运行命令 |
|-----------|---------------|
| "review my changes" / "review the working copy" | `ocr review --audience agent -b "context"` |
| "review this PR" / "review feature branch" | `ocr review --audience agent -b "context" --from main --to <branch>` |
| "review commit abc123" | `ocr review --audience agent -b "context" --commit abc123` |
| "what would be reviewed?"（dry-run） | `ocr review --preview` |

**输出模式：**

- 总是使用 `--audience agent` 抑制进度 UI 并仅输出最终摘要
- **防止输出截断**：对于大规模 review 或受限工具环境，将输出重定向到临时文件（`ocr review --audience agent ... > /tmp/ocr_out.txt 2>&1`）并通过文件读取工具完整检查，不要通过 `tail` 或 `head` 管道传输。

### 步骤 3：分类并报告

对于 review 输出的每条 comment，按优先级分类并向用户报告所有问题：

- **High**：明显的 bug、安全问题、清晰的错误，或有精确修复建议的有据建议
- **Medium**：合理但取决于上下文的关注点、风格/性能建议，或需要人工实现的修复
- **Low**：可能的误报、缺乏足够上下文、细节问题或无意义建议

按优先级分组报告所有 comment。

### 步骤 4：修复

应用修复前，检查用户是否请求了自动修复：

- 如果用户明确请求"review and fix"或类似，继续自动修复
- 如果用户只请求"review"而没有修复意图，在应用任何变更前请求许可

修复问题和建议时：

- 聚焦 High 和 Medium 优先级项
- 当安全且定义明确时直接对代码应用修复
- 对于需要人工介入的复杂修复，清晰描述需要做什么
- 在 commit 前总是与用户验证修复

## 输出格式

每条 comment 包含：

- `path`：文件路径
- `content`：Review comment 文本
- `start_line` / `end_line`：行范围（都为 0 表示定位失败）
- `suggestion_code`：可选的修复建议
- `existing_code`：可选的原始代码片段
- `thinking`：可选的 LLM 推理过程

按优先级过滤 comment 后，使用此模板呈现结果：

```markdown
## Code Review 结果

**已审查文件**：N
**发现问题**：X 个高优先级 / Y 个中优先级

### High Priority

- **`path/to/file.java:42`** — 简要描述
  > 建议：如何修复

### Medium Priority

- **`path/to/file.ts:88`** — 简要描述
  > 建议：如何修复（如适用）
```

如果 review 过滤后未发现问题，简单说明："Review 完成 — N 个文件中未发现问题。"

**优先级分类：**

- **High**：明显的 bug、安全问题、清晰的错误，或有精确修复建议的有据建议
- **Medium**：合理但取决于上下文的关注点、风格/性能建议，或需要人工实现的修复
- **Low**：默默丢弃（可能的误报、缺乏上下文、细节问题或无意义建议）

**处理定位失败的 comment：**

当 `start_line` 和 `end_line` 都为 `0` 时，comment 未能定位到文件中的确切位置。这种情况下：

1. 阅读 comment 内容理解问题
2. 检查 comment 中提到的目标文件
3. 基于 comment 的上下文识别相关代码部分
4. 对正确位置应用修复或建议

## 自定义 Review 规则

如果项目有自定义规则，OCR 按以下优先级顺序解析：

1. `--rule <path>` flag（最高）
2. `<repo>/.opencodereview/rule.json`
3. `~/.opencodereview/rule.json`
4. 内置系统默认（最低）

默认情况下，第一个匹配的用户规则会替换内置系统规则。当匹配的系统规则和用户规则都应包含时，在规则条目上设置 `merge_system_rule: true`。

> 本项目的自定义规则由项目级技能 `absf-convention-sync`（名称裸写，不加插件前缀）从 `docs/agent-resources/conventions/` 编译生成，存放于 `.opencodereview/rule.json`。修改评审规则时应修改约定文档后重新同步，不要直接改 rule.json。

规则文件格式：

```json
{
  "rules": [
    {
      "path": "**/*.java",
      "rule": "所有新方法必须验证必需参数是否为 null",
      "merge_system_rule": true
    }
  ]
}
```

在 review 前预览哪条规则应用于文件：

```bash
ocr rules check src/main/java/com/example/Foo.java
```

## 注意事项

- **LLM 必须先配置** — 如果没有可达的 LLM，`ocr review` 会明确失败。首次 review 前总是运行 `ocr llm test`。
- **工作目录很重要** — `ocr review` 在当前目录的 Git 仓库上操作。使用 `--repo /path/to/repo` 从其他位置运行。
- **Workspace 模式会 review untracked 文件** — 运行裸 `ocr review` 包含 staged、unstaged 和 untracked 变更。如果需要更窄的范围，有选择地 stage。
- **大 diff 可能触及 token 限制** — 非常大 diff 的文件可能被截断。默认 `MAX_TOKENS` 是每个请求 58888。
- **Plan 阶段在 50 行触发** — 超过 50 行变更的 diff 在主 review 前运行额外的风险分析阶段。
- **不要传递 `--audience human`** — 它流式输出进度 UI 污染输出。总是使用 `--audience agent`。
- **Comment 语言遵循配置** — 设置 `language` 配置为 `English` 或 `Chinese`（默认：Chinese）以控制 review comment 语言。
- **避免输出截断** — 大规模 review 运行产生冗长输出。永远不要将命令输出管道传输到 `tail` 或 `head`，因为它会丢弃早期部分的 review comment。将输出重定向到文件并完整读取。

## 验证

Review 完成后，通过以下方式验证成功：

1. 命令以代码 0 退出
2. 生成了 comment（或出现"No comments generated"消息）
3. Warning（如有）显示在 stderr

如果发生错误，检查 stderr warning 以了解哪些文件失败及原因。

## 参考

- 完整文档：https://github.com/alibaba/open-code-review
- NPM package：https://www.npmjs.com/package/@alibaba-group/open-code-review
- Issue tracker：https://github.com/alibaba/open-code-review/issues
