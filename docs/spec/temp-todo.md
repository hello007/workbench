# 临时待办契约（侧边栏「临时待办」）

> 剪贴板快速记录、选中文本存档、转提示词、Markdown 导出与导入的跨层契约。
> 最后更新：2026-12-28 · 来源任务：11-09-temp-todo-workspace（一期）、11-10-temp-todo-phase2（二期导出）、11-10-markdown（三期导入）、11-11-temp-todo-editor-dialog（全屏编辑）、11-11-temp-todo-ui-polish（视觉重构）、11-12-todo-prompt-editor-ux（编辑焦点与快捷键）、11-28-temp-todo-tag-filter-pending-only（标签栏默认只统计未完成）、12-28-temp-todo-markdown-preview（Markdown 预览）

---

## 1. 数据模型与存储

| 项 | 契约 |
|---|---|
| 模型 | `model.TempTodo{ID, Text, Tags, CreatedAt(ms), CompletedAt *int64}`；`CompletedAt` 用指针，nil = 待办区 |
| 导入草稿 | `model.TempTodoDraft{Text, Tags, CreatedAt}`；`CreatedAt <= 0` 表示取导入时刻，ID 由 service 生成 |
| 文件 | `data/temp_todos.json`，顶层 `{"todos": [...]}`，全局共享不随工作目录切换 |
| 落盘 | 每次写操作整体重写，必须走 `util.SaveJSON`（原子写），禁 `os.WriteFile` 直写 |
| 保留策略 | 已完成条目保留 30 天且最多 500 条，`List()` 读取时清理并落盘；待办区永不清理 |
| 读取降级 | 文件损坏经 `util.BackupCorruptFile` 留底后降级空列表；无 ID 或空正文的脏条目剔除 |

## 2. 导出格式契约（二期）

`ExportMarkdown(dir)` 追加写入 `dir/<YYYY-MM-DD>.md`，返回绝对路径；目录须为绝对路径且存在，空列表返回空路径。

```
# 2026-11-10

- 15:00 未完成条目  #标签
- 13:44 多行正文
  第二行  #重构（已完成 14:05）
```

| 规则 | 说明 |
|---|---|
| 条目行 | `- HH:MM 正文`，标签以两空格分隔并逐项 `#` 前缀 |
| 多行正文 | 第二行起缩进**恰好两空格**（`indentTempTodoText`） |
| 已完成标记 | 行尾追加 `（已完成 HH:MM）`（全角括号） |
| 追加语义 | 空文件先写一级日期标题；既有文件末尾无换行先补换行 |
| 顺序 | 复用 `List()`：待办在前（创建时间降序）、已完成在后（完成时间降序） |

## 3. 导入解析契约（三期）

解析是前端纯函数 `parseTempTodoMarkdown(raw, { now, fileName, existingTexts })`（`frontend/src/utils/tempTodoImport.js`），后端只负责批量写入，不重复解析。

### 3.1 行识别矩阵

| 行形态 | 处理 |
|---|---|
| `- [ ] 正文` / `- [ ] HH:MM 正文` | 待办 |
| `- HH:MM 正文  #标签` | 待办（`HH:MM` 须合法且后跟空白） |
| `- [x] …` / `- [X] …` | 跳过 |
| 行尾 `（已完成 HH:MM）` 或 `(已完成 HH:MM)` | 跳过（导出格式的已完成条目） |
| `- 普通列表项`、标题、段落、空行 | 跳过，不报错 |
| 两空格（或一个 tab）缩进的非空行 | 拼回上一条待办的正文；无宿主则跳过 |

补充规则：

- 顶层列表项允许行首 0–3 空格缩进；4+ 空格按续行处理。
- 续行只剥掉**恰好两个空格**（或一个 tab），更深缩进属于正文自身相对缩进。
- 复选框只剥离标记本身，不吞其后空白——`- [ ]   #标签` 仍须能识别出行尾标签。
- 标签从行尾反复剥离 `\s+#(\S+)`；正文中间的 `#123` 保留。
- 剥离后正文为空的条目跳过。

### 3.2 创建时间

| 场景 | 取值 |
|---|---|
| 行内有 `HH:MM`，文件名匹配 `YYYY-MM-DD.md` | 文件名日期 + 行内时刻（本地时区） |
| 行内有 `HH:MM`，文件名不匹配或非法日期 | 导入当天 + 行内时刻 |
| 组合结果晚于当前时刻 | 钳到当前时刻（前端钳一次，`AddMany` 再兜底一次） |
| 无行内时间 | 前端传 `CreatedAt=0`，后端填导入时刻 |

### 3.3 重复判定

- 判定键：正文**删除所有空白字符**（含全角空格）后全等。
- 比较范围：现有全部条目（待办 + 已完成）与文件内前序条目；文件内自身重复保留第一条。
- 重复项默认不写入；预览提供「重复项也导入」开关，默认关闭。

### 3.4 预览与写入

- 预览 `el-dialog`：汇总「将导入 N 条 / 跳过重复 M 条」，N 随开关实时变化。
- 列表最多渲染 200 条（`IMPORT_PREVIEW_LIMIT`），超出提示但不影响全量写入。
- 无可导入条目时确认按钮禁用；解析结果为空提示「未找到可导入的待办行」。
- 确认后调用 `AddTempTodos(items)` 一次落盘；成功后清空搜索关键字并刷新列表。

### 3.5 已知取舍（非缺陷）

| 边界 | 行为 | 原因 |
|---|---|---|
| Markdown 代码围栏内的 `- ` 行 | 会被识别为待办 | 纯行级解析，未实现 fence 状态机 |
| 正文含空行的多行条目 | 导出→导入不可逆（空行结束条目） | 导出把空行写成两空格续行，导入端以空行断句 |
| 续行以列表语法开头 | 按新的顶层条目处理 | 行首缩进 ≤3 即顶层，与 Markdown 语义一致 |

## 4. 批量写入与错误码

| 项 | 契约 |
|---|---|
| 入口 | `App.AddTempTodos(items []model.TempTodoDraft) (int, error)` → `TempTodoService.AddMany` |
| 归一化 | 逐条复用 `normalizeTempTodoText` / `normalizeTempTodoTags`；空正文跳过且不报错 |
| 落盘 | 全部条目 append 后**一次** `saveLocked`；失败整体回滚内存态并返回 `E_TEMP_TODO_IMPORT_FAILED` |
| 浏览器通道 | `AddTempTodos` 为纯数据面方法，与 `AddTempTodo` 同口径，**不进 `RPCHiddenMethods`**；导入入口在前端用 `isBrowserChannel()` 前置拦截，文件对话框与 `ReadFileBytes` 不可达 |

错误码现状（`model/app_error.go` 临时待办域）：4 个 warning（clipboard empty / no text / text required / not found）+ 3 个 error（clipboard failed / export failed / import failed）。

## 5. 测试锚点

| 层 | 断言点 |
|---|---|
| 解析纯函数 | 两类待办行、跳过矩阵、续行拼接与缩进保留、标签提取、文件名日期与钳制、去空白去重（含文件内第三条）、CRLF、空输入 |
| service | `AddMany` 归一化/跳过空条目/`CreatedAt<=0` 取当前/未来钳制/一次落盘；落盘失败返回 `E_TEMP_TODO_IMPORT_FAILED` 且内存回滚 |
| 组件 | 导入入口 `data-action="import"`、浏览器降级提示、预览汇总与开关联动、确认调用参数、空文件提示、全部重复禁用确认 |
| 组件（全屏编辑） | `data-action="expand-editor"` 打开弹窗、正文与标签沿用草稿、打开后焦点落在正文末尾、保存入参、`Ctrl+Enter` / `Ctrl+S` 保存、空正文与保存失败不关闭弹窗、`X` /「返回编辑」关闭后草稿保留、`ESC` 取消整条编辑、保存成功退出编辑态、保存在途关闭弹窗后仍复位 |
| 组件（条目展示） | 截断才显示「展开」、按钮切换展开/收起文案、未截断无按钮且点击正文不改变展开态；截断判定纯函数覆盖未布局/相等/1px 容差 |
| 组件（常驻操作） | 四个 `data-action` 图标在未 hover 时仍渲染（防回归到 hover-only） |
| 组件（标签栏统计口径） | `toggle-include-completed` 默认关闭：不含已完成专属标签、三处计数按未完成；开启恢复全量；开启→关闭往返；`watch(allTags)` 单点覆盖「切回默认」与「待办完成 / 删除致标签消失」两条失效路径（计数仍 > 0 时保留「无标签」选中态）；开关只改统计、筛选仍同时作用两区；导入/下钻复位保留开关；开关仅 `@click` 单入口 |
| E2E | `frontend/e2e/temp-todo-import.spec.js`：真实面板链路预览汇总 3/2、开关切到 5、确认后 `AddTempTodos` 入参 3/5 条且字段对齐 `TempTodoDraft`；fixture 文件名取历史日期规避未来时刻钳制。`frontend/e2e/temp-todo-editor.spec.js`：真实 EP 弹窗打开后焦点在正文且光标在末尾（读 `selectionStart`）、`Ctrl+S` 落库并退出编辑态、`ESC` 取消整条编辑、`X` 保留草稿四分流 |

## 6. 前端实现单点

| 单点 | 位置 | 约束 |
|---|---|---|
| `parseTempTodoMarkdown` | `frontend/src/utils/tempTodoImport.js` | 纯函数、无 Vue 依赖；新增行格式先改此单点并补单测 |
| `indentTempTodoText` | `service/temp_todo.go` | 导出续行缩进；改动须同步导入端的 `CONTINUATION_RE` |
| `normalizeTempTodoText` / `normalizeTempTodoTags` | `service/temp_todo.go` | 单条与批量共用，禁在导入链路另起归一化 |
| `appendTempTodoMarkdown` | `service/temp_todo.go` | 导出追加写入的唯一出口 |
| `isTextOverflowing` | `frontend/src/utils/todoTextOverflow.js` | 截断判定唯一入口；jsdom 无布局，单测直接传模拟元素，禁在组件内另写判定 |
| `tagSourceTodos` | `frontend/src/components/TempTodoPanel.vue` | 标签栏统计口径唯一数据源；`allTags` / `noTagCount` / 「全部」计数三处共用，禁另写 `todos.value` 遍历 |
| `focusInputAtEnd` / `isSaveShortcut` | `frontend/src/utils/focusInput.js` | 编辑入口聚焦到末尾与 `Ctrl/Cmd+S` 判定的唯一入口；新增编辑入口复用，禁各组件手写 `focus` + `setSelectionRange` |

## 7. 全屏编辑形态

| 项 | 契约 |
|---|---|
| 入口 | 新建卡片与行内编辑 footer 各一个「全屏编辑」按钮（`data-action="expand-editor"`），行为一致 |
| 实现 | `el-dialog fullscreen`；弹窗外壳样式写非 scoped 块并以 `.el-dialog.todo-editor-dialog` 圈定，禁裸改全局 `.el-dialog`；容器 `padding: 0`（EP 2.14.5 自带 16px，不归零则 header/footer 背景内缩、贴不到边） |
| 草稿 | 弹窗与行内编辑共用 `draftText` / `draftTags`，不复制、不回写；弹窗只是「放大视图」 |
| 行内编辑高度 | 按内容自适应 3–15 行（EP `autosize`，`minRows:3 / maxRows:15`）；超 15 行框内滚动，更长内容走全屏编辑；新建卡片仍为固定 3 行 + 可拖拽 |
| 焦点 | 新建卡片、行内编辑、全屏弹窗打开后焦点进入正文 textarea 且光标置于文本末尾（`focusInputAtEnd`，`frontend/src/utils/focusInput.js`），长文本同时滚到底部 |
| 关闭语义 | `X` /「返回编辑」只关闭弹窗、草稿保留（回到行内编辑）；`ESC` 取消整条编辑——键盘入口绑定在 `el-dialog`（EP 将 `$attrs` 合并到 `.el-dialog` 根，覆盖 header/body/footer），先置 `editorDialogCanceled`，EP 默认关闭后由 `@closed` 复位；仅保存成功（`editorDialogSaveDone`）同样经 `@closed` 复位 |
| 保存 | 行内 `saveDraft` 与弹窗 `saveFromDialog` 共用 `persistDraft`；空正文与保存失败均不关闭弹窗；**复位/关闭必须在 `await load()` 之前同步完成**——`persistDraft` 已清 `saving`，等列表刷新再复位会打开二次提交窗口；保存在途按 ESC 时由 `@closed` 自行复位，按 X /「返回编辑」时未置标记，由 `saveFromDialog` 完成后就地复位 |
| 会话代次 | `draftSession` 在开始/取消编辑时递增，`dialogSession` 仅在弹窗 `@closed` 递增；保存回调：草稿会话变化 → 不复位新草稿；弹窗关闭后又重开且仍可见 → 不关闭新弹窗；仅关闭未重开 → 就地复位。`saving` 期间键盘保存直接忽略；剪贴板快速记录用独立 `quickSaving`，**禁与 `saving` 共用**（快速记录完成会提前清掉草稿保存在途标记） |
| 快捷键 | 新建、行内、全屏三处均支持 `Ctrl+S` / `Cmd+S` 保存（`isSaveShortcut`，拦截浏览器默认保存网页）；`Ctrl+Enter` 保留兼容；新建卡片与行内编辑 `ESC` 丢弃草稿退出编辑 |
| 布局 | body 纵向 flex 约束链（`.el-dialog__body` → `.editor-dialog-body` → textarea 撑满）；标签输入与 footer 固定不随正文滚动 |

## 8. 条目展示契约（11-11 视觉重构）

| 项 | 契约 |
|---|---|
| 折叠 | 正文默认 `-webkit-line-clamp: 3`；截断提示靠浏览器省略号 +「展开」按钮，**不使用底部渐隐遮罩**（20px 渐隐会压住第三行）；`has-overflow` 仅用于底部 8px 留白 |
| 截断判定 | 单点 `isTextOverflowing`：`clientHeight <= 0` 视为未截断（面板隐藏或未布局），`scrollHeight > clientHeight + 1` 才算截断 |
| 展开 | `display:block` + `max-height:50vh` + `overflow-y:auto`；按钮文案「展开 / 收起」，`data-action="toggle-expand"` |
| 点击 | 正文点击**不再**切换展开（避免与选中文字复制冲突）；展开唯一入口是显式按钮 |
| 测量时机 | 可见时 `onMounted`、列表/关键词/展开态变化、`activePanel` 切回 `todo`、容器宽度变化（ResizeObserver；隐藏态 0 宽跳过） |
| 布局 | header 与 body 用 `padding-inline: max(var(--spacing-md), calc((100% - 1000px) / 2))` 限宽居中，背景仍铺满全宽，不改 DOM 结构 |
| 操作按钮 | 四图标常驻 meta 行右端，默认 `--text-tertiary`，悬停卡片或图标提亮，删除悬停转危险色；`data-action` 保持 copy/to-prompt/edit/delete |
| header | 单行；副标题为 `kbd` 键帽，< 900px 隐藏；导入/导出图标化 + tooltip；搜索框 `flex: 0 1 240px`、最小 160px |
| 卡片 | 轻卡片：`--border-light` 描边，hover 升 `--border-color` + `--shadow-sm`（不整圈主色）；已完成卡换 `--bg-tertiary` 与次级文字色 |

## 9. 标签栏统计口径（11-28 口径反转）

| 项 | 契约 |
|---|---|
| 唯一数据源 | `tagSourceTodos`（`frontend/src/components/TempTodoPanel.vue`）：默认 `todos.value.filter(t => !t.completedAt)`，`includeCompleted` 开启时取全量 `todos.value`；`allTags` / `noTagCount` / 模板「全部」计数三处均从它取数，禁另起遍历 |
| 开关形态 | 标签栏头部 `data-action="toggle-include-completed"` 按钮，组件局部 `ref` 默认关闭，仅 `@click` 单入口；不入会话快照、不落盘、不改后端与数据模型 |
| 筛选零回归 | 开关**只改变统计范围，不改变筛选行为**：`filteredTodos` 仍基于全量 `todos.value`，标签 AND 组合与关键词 AND 同时作用于待办区与已完成区（方案 A 明确排除联动） |
| 语义落差 | 默认口径下仅挂在已完成条目的标签（如「归档」）不出现在标签栏，但已完成区仍受标签筛选影响；属预期设计，README 已写明 |
| 标签集合变化清理 | 单点 `watch(allTags)`：标签集合变化（切回默认口径，或统计口径内待办被标记完成 / 删除导致标签从栏消失）时按当前集合剔除失效 `selectedTags`；`noTagOnly` 仅在 `noTagCount === 0` 时清除（计数仍 > 0 时保留选中态）。`allTags` 只依赖 `tagSourceTodos`，回调改写选中态不会反向触发本 watch |
| 复位链 | `clearTags()` 只清标签筛选，**不复位** `includeCompleted`；导入成功与概览下钻的复位链同样保留用户当前统计范围 |
| 排序 | 按出现条数降序、同条数按名称码点升序，口径变化不改变排序规则 |
| 空态 | 统计口径为 0 时沿用现有空态文案，不新增提示 |

## 10. Markdown 预览（12-28）

| 项 | 契约 |
|---|---|
| 识别单点 | `frontend/src/utils/todoMarkdown.js` `isMarkdownText(text)`：命中围栏代码块、GFM 表格分隔行（本行与上一行均含 `|`）、ATX 标题（`#` 后带空格）、引用（`>` 后带空格）、任务列表（`- [ ]`）任一强特征即判定；否则弱特征（无序列表 / 有序列表 / 行内代码 / 加粗 / Markdown 链接）每类整篇至多 1 分，累计 ≥2 判定。普通编号清单、`#标签`、裸 URL、文件路径不触发 |
| 渲染单点 | `renderTodoMarkdown(text)`：独立 markdown-it 实例（`html:false`、`linkify:true`、`breaks:true`）+ highlight.js（语言注册与 `chatMarkdown.js` 同套，未识别语言回退 `plaintext`）；**禁复用 `chatMarkdown.js`**（其围栏定制会向待办注入 chat-question /「在终端执行」）。未命中识别或渲染异常返回空串 |
| 组件接入 | `TempTodoPanel.vue` 待办区与已完成区：`todoMarkdownHtml(text)` 命中时渲染 `.todo-markdown`（`v-html`），否则原纯文本节点；`Map<text, html>` 缓存（空串同样缓存，超 1000 条清空） |
| 折叠 | Markdown 条目 `.todo-text.is-markdown` 用 `max-height:4.8em` + `overflow:hidden` 折叠（块级子元素下 `-webkit-line-clamp` 不可靠），展开态 `.is-expanded` 沿用 50vh 限高并 `overflow:auto`；截断判定沿用 `isTextOverflowing` 与 `refreshOverflow` |
| 样式 | `.todo-markdown` 子元素样式在 `TempTodoPanel.vue` scoped `:deep()` 内，颜色全部走 CSS 变量；表格 `width: max-content` 横向滚动；`pre.hljs` 用 `--bg-primary` 底与边框，token 颜色沿用 `FilePreviewRenderer.vue` 非 scoped 全局 `.hljs-*` |
| 外链 | 正文 `.todo-text` 点击委托 `onTodoTextClick`：命中 `a` 即 `preventDefault` + `stopPropagation`，取 `href` 经 `openWebLink` 唯一出口（http(s) 守卫）；相对链接与锚点不导航 |
| 原文不变 | 复制正文、转提示词、删除确认摘要、编辑草稿、搜索与标签均使用 `todo.text` 原文 |
| 测试锚点 | `todoMarkdown.spec.js`：强特征五类、弱特征阈值、反例、CRLF、表格/代码高亮/HTML 转义/`javascript:` 链接/未识别语言；`TempTodoPanel.spec.js`「Markdown 预览」组：两区渲染、纯文本不受影响、折叠切换、复制与转提示词原文、外链委托与相对链接 |
| 非目标 | 不渲染 mermaid / frontmatter / TOC，不提供渲染/源码切换，不做编辑态预览，不新增依赖 |
