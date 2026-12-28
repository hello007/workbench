# 设计：临时待办支持 Markdown 预览

> 任务：2026-12-28-temp-todo-markdown-preview ｜ 状态：designing ｜ 确认命令：`/aof-approve design`（确认后解锁实现计划编制）

本设计覆盖 PRD（任务 `2026-12-28-temp-todo-markdown-preview`）的 FR-01～FR-08：识别（D1 强特征+阈值）、自动渲染无切换（D2）、基础 Markdown（D3）、保留折叠展开（D4）、独立渲染工具（D5）、原文操作不变、安全与文档同步。

## 1. 范围边界

覆盖：

- 新增纯函数模块 `frontend/src/utils/todoMarkdown.js`：`isMarkdownText`、`renderTodoMarkdown`。
- 修改 `frontend/src/components/TempTodoPanel.vue`：待办区与已完成区正文渲染分支、外链点击委托、Markdown 专属样式。
- 新增/修改前端单测（`todoMarkdown.spec.js`、`TempTodoPanel.spec.js`）。
- 同步 `docs/spec/temp-todo.md`，核对 `README.md` 与 `AGENTS.md` 是否需要更新。

排除（对应 PRD §6）：

- 不渲染 mermaid、frontmatter、TOC；不提供渲染/源码切换；不做编辑态实时预览。
- 不改数据模型、`temp_todos.json` 结构、Go 后端、app 方法签名、导入导出契约。
- 不新增依赖、不修改 `chatMarkdown.js` 与 `FilePreviewRenderer.vue`。

## 2. 接口与数据契约

### 2.1 `frontend/src/utils/todoMarkdown.js`

| 导出 | 签名 | 契约 |
| --- | --- | --- |
| `isMarkdownText` | `(text: unknown) => boolean` | 纯函数；非字符串、空串、仅空白返回 `false`；按 D1 口径判定 |
| `renderTodoMarkdown` | `(text: unknown) => string` | `isMarkdownText` 为 `false` 返回 `''`；命中返回 HTML；渲染异常捕获后返回 `''`（组件退回纯文本） |

识别口径（D1）：

| 类别 | 规则 | 权重 |
| --- | --- | --- |
| 强特征 | 围栏代码块行 `/^ {0,3}(`{3,}|~{3,})/` | 命中即判定 |
| 强特征 | GFM 表格分隔行（含 `|` 的 `:?-{3,}:?` 分隔行）且上一行含 `|` | 命中即判定 |
| 强特征 | ATX 标题 `/^ {0,3}#{1,6}\s+\S/` | 命中即判定 |
| 强特征 | 引用 `/^ {0,3}>\s/` | 命中即判定 |
| 强特征 | 任务列表 `/^\s*[-*+]\s+\[[ xX]\]\s+\S/` | 命中即判定 |
| 弱特征 | 无序列表 `/^\s*[-*+]\s+\S/`（类别计 1 分） | +1 |
| 弱特征 | 有序列表 `/^\s*\d{1,9}[.)]\s+\S/`（类别计 1 分） | +1 |
| 弱特征 | 行内代码 `` `[^`\n]+` ``（类别计 1 分） | +1 |
| 弱特征 | 加粗 `\*\*[^*\n]+\*\*` 或 `__[^_\n]+__`（类别计 1 分） | +1 |
| 弱特征 | Markdown 链接 `\[[^\]\n]+\]\([^)\n]+\)`（类别计 1 分；裸 URL 不计） | +1 |

- 每类弱特征整篇最多计 1 分；总分 ≥2 判定为 Markdown。
- 逐行扫描按 `\r?\n` 切分；表格分隔行须回看上一行。
- 判定为 Markdown 的样本：`D:\Program Files\WorkBench\data\temp_todos.json` 中 6 列 GFM 表格条目。
- 不误判样本：纯编号清单（只有有序列表 1 分）、单独 `#标签`、`D:\Program Files` 路径、裸 URL、普通中文文本。

渲染契约（D3/FR-02/FR-07）：

- 独立 `MarkdownIt` 实例，选项 `{ html: false, linkify: true, breaks: true }`。
- `highlight` 回调与 `chatMarkdown.js` 同口径：已注册语言走 `hljs.highlight(code, { language, ignoreIllegals: true })`，未识别语言回退 `plaintext`，异常回退 `md.utils.escapeHtml`。
- 注册语言集合与 `chatMarkdown.js` 一致（javascript/typescript/xml/css/json/sql/go/yaml/markdown/bash/shell/python/plaintext；hljs 单例注册幂等）。
- 不含 `chatMarkdown.js` 的 `chat-question` 与「在终端执行」围栏定制。

### 2.2 `TempTodoPanel.vue` 新增方法

| 方法 | 行为 |
| --- | --- |
| `todoMarkdownHtml(text)` | 组件内 `Map<text, html>` 缓存；未命中调用 `renderTodoMarkdown(text)` 并缓存（含空串）；缓存条目超 1000 清空重建；返回 `''` 表示非 Markdown |
| `onTodoTextClick(event)` | 事件委托：`event.target.closest('a')`；命中则 `preventDefault()` + `stopPropagation()`，取 `href` 经 `openWebLink(href)`（仅 http(s) 实际打开，其余不导航）；未命中直接返回，不改变展开态 |

模板变更点（待办区与已完成区两处同构）：

```html
<div
  class="todo-text"
  :class="{ 'is-expanded': expandedIDs.has(todo.id), 'is-markdown': !!todoMarkdownHtml(todo.text) }"
  :ref="setTextEl(todo.id)"
  @click="onTodoTextClick"
>
  <div v-if="todoMarkdownHtml(todo.text)" class="todo-markdown" v-html="todoMarkdownHtml(todo.text)"></div>
  <template v-else>{{ todo.text }}</template>
</div>
```

- 展开按钮、`overflowIDs`、`refreshOverflow`、`isTextOverflowing` 均不改，继续以 `.todo-text` 为测量元素。
- 复制、转提示词、删除确认摘要、编辑草稿、搜索、标签筛选继续使用 `todo.text` 原文。

### 2.3 样式契约（`TempTodoPanel.vue` scoped 内）

| 选择器 | 规则 |
| --- | --- |
| `.todo-text.is-markdown` | `display:block`（取消 line-clamp）、`white-space:normal`、`max-height:4.8em`（3 行 × 1.6）、`overflow:hidden` |
| `.todo-text.is-markdown.is-expanded` | 覆盖 `max-height:50vh`、`overflow:auto`（横向滚动表格） |
| `.todo-text.is-markdown .todo-markdown` | `:deep` 子元素样式：段落与列表紧凑边距、标题 13–16px/600、表格 `border-collapse: collapse` + `width: max-content`、`th/td` 1px `var(--border-color)`、`pre.hljs` 用 `var(--bg-primary)` 底与边框、`code` 轻底色、引用左边条、链接主色 |
| 空行/换行 | `.todo-markdown pre` 保持 `white-space: pre`；正文由 `breaks:true` 输出 `<br>` |

- 颜色全部使用既有 CSS 变量（`--text-primary`/`--bg-primary`/`--border-color`/`--primary-color`），暗色随主题切换。
- `.hljs-*` token 颜色沿用 `FilePreviewRenderer.vue` 非 scoped 全局样式（主包静态引入）；若未加载仅无色，不影响可读。

## 3. 关键技术取舍

| 决策点 | 候选 | 选择 | 理由 |
| --- | --- | --- | --- |
| Markdown 渲染实现位置 | 复用 `chatMarkdown.js` / 复用 `FilePreviewRenderer` / 新建 `todoMarkdown.js` | 新建 `todoMarkdown.js`（D5） | `chatMarkdown` 定制了 chat-question 与「在终端执行」围栏，复用会向待办注入交互；`FilePreviewRenderer` 绑定文件预览 props。新建独立实例隔离定制、改动面最小 |
| 识别口径 | 扩展名 / 强特征+阈值 / 宽松 | 强特征+阈值（D1，用户确认） | 待办无文件名；宽松会把纯编号清单渲染；阈值兼顾通用 Markdown 片段 |
| 折叠方式 | 沿用 `-webkit-line-clamp:3` / `max-height` + `overflow:hidden` | `max-height:4.8em` + `overflow:hidden` | `-webkit-line-clamp` 依赖 `display:-webkit-box`，对块级子元素（表格/列表/代码块）截断不可靠；`max-height` 对块级内容确定生效，`isTextOverflowing`（`scrollHeight > clientHeight + 1`）继续可用 |
| 链接点击 | 渲染阶段去掉链接 / 事件委托走 `openWebLink` | 事件委托 + `openWebLink` | 满足 FR-04 与 `docs/spec/url-opening.md` 唯一出口约束；避免 Wails WebView2 内嵌导航 |
| 渲染缓存 | 无缓存 / 组件内 `Map<text, html>` | 组件内 Map 缓存（上限 1000） | 列表每次重渲染（搜索键入、展开态切换）避免重复 markdown-it 解析；已完成最多 500 条，文本 key 规模可控 |
| 渲染失败处理 | 抛异常 / 显示原文 | `renderTodoMarkdown` 返回 `''`，组件回落纯文本 | 降级不丢内容 |

## 4. 外部依赖

| 依赖 | 版本 | 用途 | 备注 |
| --- | --- | --- | --- |
| `markdown-it` | `~15.0.3`（既有） | Markdown 解析 | 不新增 |
| `highlight.js` | `~11.12.0`（既有） | 代码块高亮 | 不新增；与 `chatMarkdown.js` 共享单例 |
| `frontend/src/utils/webLink.js` `openWebLink` | 既有 | 外链打开 | http(s) 守卫，唯一出口 |
| `frontend/src/utils/todoTextOverflow.js` `isTextOverflowing` | 既有 | 截断判定 | 不改 |

无新增 npm 依赖、无 Go 依赖、无网络调用。

## 5. 兼容与迁移

- 无数据格式变更、无配置项、无后端接口变更，无需迁移。
- 未命中识别的条目渲染路径与现状完全一致（同一 `.todo-text` 文本节点）。
- 命中识别的条目：复制、转提示词、编辑草稿、搜索、标签仍用原文，行为不变。
- 浏览器模式与桌面模式共用同一前端逻辑，无通道差异。

## 6. 回滚方案

- 纯前端改动：回退 `todoMarkdown.js`、`TempTodoPanel.vue`、对应测试与文档提交即恢复纯文本展示。
- 无持久化副作用，不需要数据回滚或开关。

## 7. 测试策略

| 层 | 文件 | 重点用例 |
| --- | --- | --- |
| 纯函数单测 | `frontend/src/utils/__tests__/todoMarkdown.spec.js` | 强特征五类、弱特征阈值命中与不命中、反例（纯编号清单、`#标签`、裸 URL、路径、空输入）、CRLF；表格/代码块/转义/`javascript:` 链接/未识别语言 |
| 组件单测 | `frontend/src/components/__tests__/TempTodoPanel.spec.js` | 待办区与已完成区 Markdown 渲染 `.todo-markdown`/`<table>`、纯文本条目不受影响、折叠展开、复制/转提示词原文、外链委托调用 `openWebLink` 与阻止默认 |
| 全量回归 | `frontend` | `npm test`、`npm run build` |

jsdom 无布局：截断沿用现有 `overflow` 注入方式；样式类断言用 class 存在性。

### 7.1 确定性验证清单

| 检查项 | 命令 | 预期 | 是否强制 |
| --- | --- | --- | --- |
| 识别与渲染单测 | `cd frontend && npx vitest run src/utils/__tests__/todoMarkdown.spec.js` | exit=0，全部 PASS | 是 |
| 组件单测 | `cd frontend && npx vitest run src/components/__tests__/TempTodoPanel.spec.js` | exit=0，全部 PASS | 是 |
| 前端全量单测 | `cd frontend && npm test` | exit=0 | 是 |
| 前端构建 | `cd frontend && npm run build` | exit=0 | 是 |
| 渲染模块单点存在 | `grep -c "export function isMarkdownText\|export function renderTodoMarkdown" frontend/src/utils/todoMarkdown.js` | 输出 2 | 是 |
| 组件接入渲染与外链 | `grep -c "todo-markdown\|onTodoTextClick\|openWebLink" frontend/src/components/TempTodoPanel.vue` | 输出 ≥3 | 是 |
| 不改 chatMarkdown | `grep -c "chat-question\|cmd-run" frontend/src/utils/todoMarkdown.js` | 输出 0（文件存在时无匹配 exit=1） | 否 |
| 契约文档同步 | `grep -c "Markdown" docs/spec/temp-todo.md` | 输出 ≥1 | 是 |

> 注：在实现完成后、送检前逐条实跑核对；`grep -c` 无匹配时 exit=1 属预期（该行标为非强制，仅提示）。
