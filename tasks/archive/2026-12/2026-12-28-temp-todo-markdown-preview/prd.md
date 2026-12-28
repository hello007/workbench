# PRD：临时待办支持 Markdown 预览

> 任务：2026-12-28-temp-todo-markdown-preview ｜ 状态：planning ｜ 确认命令：`/aof-approve prd`（确认后进入 designing）
> 预计改动文件数：7

## 1. 背景与目标

临时待办正文当前为纯文本展示（`white-space: pre-wrap`）。用户从外部复制 Markdown 内容（如 GFM 表格）存档后，列表中显示为难以阅读的竖线与短横线原文。

目标：

1. 自动识别正文是否为 Markdown，命中时以排版后的 HTML 渲染展示（含表格、标题、列表、代码高亮）。
2. 非 Markdown 条目保持原纯文本展示，既有交互（复制、转提示词、编辑、搜索、标签筛选、折叠展开）零回归。
3. 不新增前端依赖，不改变数据模型与后端接口。

## 2. 确认事实

- 待办正文渲染点两处：`frontend/src/components/TempTodoPanel.vue:197-219`（待办区）与 `frontend/src/components/TempTodoPanel.vue:288-310`（已完成区），均为 `.todo-text` 内 `{{ todo.text }}` 纯文本，`line-clamp: 3` 折叠 +「展开/收起」按钮（`frontend/src/components/TempTodoPanel.vue:1481-1505`）。
- 截断判定单点：`frontend/src/utils/todoTextOverflow.js:10` `isTextOverflowing`，依赖 `clientHeight`/`scrollHeight`，面板隐藏（`v-show`）时 `clientHeight<=0` 视为未截断。
- 展开态与截断态：`frontend/src/components/TempTodoPanel.vue:990-1035`（`expandedIDs`/`overflowIDs`/`refreshOverflow`/ResizeObserver）。
- 复制正文与转提示词均取原文 `todo.text`（`frontend/src/components/TempTodoPanel.vue:232-241` 等）；编辑态为 textarea 原文草稿。
- 既有 Markdown 渲染先例：`frontend/src/utils/chatMarkdown.js:40-52`（markdown-it，`html:false`、`linkify:true`、`breaks:true`、highlight.js 高亮、未识别语言回退 `plaintext`，围栏渲染器已定制 chat-question 与「在终端执行」）；`frontend/src/components/FilePreviewRenderer.vue:418` 仅按扩展名识别 Markdown，另含 frontmatter/mermaid/TOC，样式为 scoped（不可直接复用）。
- 现有依赖（无需新增）：`markdown-it ~15.0.3`、`highlight.js ~11.12.0`、`mermaid ~12.2.0`（`frontend/package.json:57-60`）。
- 外链打开唯一出口：`frontend/src/utils/webLink.js:27` `openWebLink`（`docs/spec/url-opening.md`）。
- 真实数据：`D:\Program Files\WorkBench\data\temp_todos.json` 共 21 条；其中 1 条含 GFM 表格（13 行、6 列，`| # | 仓库 | 本地路径 | ...`），多条含编号列表、多行正文、行内反引号，另有纯文本含中文引号/括号等，需避免误判。
- 前端 Markdown 识别先例：无（全仓无 `isMarkdown` 文本启发式，仅按扩展名判定）。

## 3. 用户故事

作为临时待办使用者，我希望从外部粘贴的 Markdown 格式待办（表格、标题、列表等）以排版后的形式阅读，以便在待办列表中直接看清结构化内容，且无需改动原始文本与复制/转提示词等既有操作。

## 4. 功能需求清单

| 编号 | 需求 | 优先级 | 验收摘要 |
| --- | --- | --- | --- |
| FR-01 | 自动识别 Markdown（强特征+阈值） | 必须 | 纯函数 `isMarkdownText(text)`：命中 GFM 表格分隔行、围栏代码块、ATX 标题（`#` 后带空格）、引用（`>` 后带空格）、任务列表（`- [ ]`）任一即判定；否则弱特征（无序/有序列表、行内代码、加粗、链接）计分 ≥2 才判定；普通编号清单、`#标签`、纯文本不触发 |
| FR-02 | Markdown 渲染 | 必须 | 新建 `frontend/src/utils/todoMarkdown.js` 独立 markdown-it 实例（`html:false`、`linkify:true`、`breaks:true`、hljs 高亮、未识别语言回退 `plaintext`），输出 HTML；不含 chatMarkdown 的 chat-question /「在终端执行」定制 |
| FR-03 | 待办区与已完成区渲染 | 必须 | 命中 FR-01 的条目通过 `v-html` 渲染到 `.todo-markdown`（`.todo-text` 内），未命中保持纯文本节点 |
| FR-04 | 链接外开 | 必须 | 渲染容器内点击链接阻止默认导航，经 `openWebLink` 在系统浏览器打开（仅 http(s)）；相对链接/锚点不导航 |
| FR-05 | 折叠/展开保留 | 必须 | Markdown 条目沿用 3 行折叠 +「展开/收起」；展开后 `max-height:50vh` 内部滚动；表格容器横向滚动；标题字号在卡片内降级适配 |
| FR-06 | 既有操作原文不变 | 必须 | 复制正文、转提示词、删除确认摘要、编辑草稿、搜索过滤、标签提取仍使用 `todo.text` 原文 |
| FR-07 | 安全 | 必须 | 渲染禁用原始 HTML（`html:false`），正文中的 `<script>` 等被转义为文本 |
| FR-08 | 文档同步 | 必须 | `docs/spec/temp-todo.md` 增补约定；确认 `README.md` 是否需更新；`AGENTS.md` 关键规则若需新增按上限规则处理 |

## 5. 验收标准

| 编号 | 通过条件 | 可执行证据 |
| --- | --- | --- |
| AC-01 | 强特征五类逐一判定为 Markdown；无限循环/空输入安全 | `cd frontend && npx vitest run src/utils/__tests__/todoMarkdown.spec.js` 中 `isMarkdownText` 用例通过 |
| AC-02 | 反例不误判：普通编号列表、单独 `#标签`、纯文本、URL 单独成行、普通标点、`D:\Program Files` 路径 | 同上反例用例通过 |
| AC-03 | 表格渲染含 `<table>`/`<thead>`/`<tbody>`；围栏代码块输出 `hljs` 高亮且未识别语言不报错；`<script>` 被转义 | 同上 `renderTodoMarkdown` 用例通过 |
| AC-04 | Markdown 条目在待办区/已完成区渲染 `.todo-markdown`，纯文本条目仍为文本；未命中时不调用渲染 | `cd frontend && npx vitest run src/components/__tests__/TempTodoPanel.spec.js` 新增用例通过 |
| AC-05 | Markdown 条目截断时显示「展开/收起」按钮且切换生效；展开态不重测截断 | 同上组件用例通过 |
| AC-06 | 复制正文/转提示词/编辑仍传入原文（含竖线表格文本逐字一致） | 同上组件用例通过 |
| AC-07 | 点击渲染链接走 `openWebLink`，`preventDefault` 被调用；`javascript:` 链接不触发打开 | 同上组件用例通过（mock `openWebLink`） |
| AC-08 | 全量测试与构建回归通过 | `cd frontend && npm test` 与 `npm run build` 均 exit 0 |
| AC-09 | 文档同步 | `docs/spec/temp-todo.md` 存在「Markdown 预览」节；`git diff --stat` 中 README.md 处理结果明确 |

## 6. 非目标范围

- 不渲染 mermaid 图、不做 YAML frontmatter 属性面板、不做 TOC。
- 不提供卡片内「渲染/源码」切换。
- 不改变编辑态（仍为 textarea 原文）；不在编辑态提供实时预览。
- 不改变数据模型、`temp_todos.json` 格式、Go 后端与 app 方法签名。
- 不改变导入/导出 Markdown 的解析与生成契约。
- 不引入新前端依赖。

## 7. 风险与依赖

| 风险 | 说明 | 缓解 |
| --- | --- | --- |
| XSS | `v-html` 注入渲染结果 | `html:false`；markdown-it 默认 `validateLink` 拒绝 `javascript:` 等危险协议；链接点击委托仅放行 http(s) 走 `openWebLink` |
| 截断判定失效 | `-webkit-line-clamp` 在块级 Markdown 元素上的表现与纯文本不同，且 jsdom 无布局 | 组件单测按现有 `isTextOverflowing` 模拟元素高度；真机手测表格/长列表折叠表现 |
| 样式污染 | FilePreviewRenderer 的 `.markdown-body` 样式为 scoped 不可复用 | 在 `TempTodoPanel.vue` 内新建 `.todo-markdown` 专属样式（`scoped` + `:deep`），复用 CSS 变量，浅色/暗色自适应 |
| 误判/漏判 | 启发式阈值边界 | 识别规则单点、单测覆盖正反例；真实数据 21 条逐一验证 |
| 性能 | 已完成最多 500 条 | 按条目文本做 computed 缓存（同一文本不重复渲染）；渲染仅对命中条目执行 |

## 8. 子任务与执行顺序（仅父任务填写，选填）

非父任务，不适用。
