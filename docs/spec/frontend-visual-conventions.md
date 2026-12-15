# 前端页面风格开发规范（Frontend Visual Conventions）

> 适用范围：WorkBench 前端新增页面/组件的视觉风格统一。本文是「指南层」，管页面如何用设计令牌搭出一致风格；变量定义/取值/双主题同步规则见 [design-tokens.md](design-tokens.md)（「契约层」），本文引用变量名不重述取值。

## 适用范围

新增 Vue 页面/组件、重构现有组件视觉、调整布局/弹窗尺寸时须参照本规范，保持与 ActivityBar/DashboardView/SettingsPanel/CommandPalette 已确立的视觉模式一致。

## 触发条件

满足任一即须按本规范校验：

- 新增页面或面板组件
- 新增/重构带导航的弹窗（含 nav+content 二分结构）
- 新增卡片、表格、异常提示等展示型组件
- 调整弹窗尺寸或响应式断点
- 新增 hover/active 交互态视觉
- 新增/替换图标（尤其深色容器内的图标）

## 规范

### 1. 配色用法

#### 语义色应用场景

项目用靛蓝主色 + 四档语义辅助色，**按语义选色而非按喜好选色**：

|变量|语义|典型场景|
|---|---|---|
|`--primary-color`|主操作/选中态|主按钮、nav active 填充、链接、表格行 hover 高亮（用 `--primary-bg`）|
|`--success-color`|正向/通过|工作区「干净」标签、操作成功提示|
|`--warning-color`|注意/待处理|工作区「有改动」、未拉取计数、异常提示卡片左边框、GPU 重启提示|
|`--danger-color`|危险/失效|未推送计数、分离头指针、取消关注按钮、删除收藏按钮|
|`--info-color`|中性提示|无上游标签、已关注标签、工作目录已移除标记|

**禁混用语义**：成功态不用 primary，警告态不用 danger；`el-tag` 的 `type` 属性须与上述语义对齐（`success`/`warning`/`danger`/`info`/默认即 primary）。

#### 蓝灰中性色阶层级

背景/文字/边框各分档，**按层级递进**：

|层级|背景|文字|边框|
|---|---|---|---|
|主层（页面底）|`--bg-primary`|`--text-primary`|`--border-color`|
|次层（卡片/弹窗）|`--bg-secondary`|`--text-secondary`|`--border-light`|
|弱层（内嵌区/hover）|`--bg-tertiary`|`--text-tertiary` → `--text-placeholder`|—|

- 卡片/弹窗用 `--bg-secondary` 浮于 `--bg-primary` 之上；卡片内嵌列表区（如 DashboardView `.add-list`）用 `--bg-tertiary` 形成第三层
- 侧边栏 `--sidebar-bg` 为深蓝灰独立档（与主背景同色相，禁纯中性灰或暖灰），其文字走 `--sidebar-text`/`--sidebar-text-hover` 而非通用文字变量
- 次要文字逐档降级：`--text-tertiary` → `--text-placeholder`；完全失效行用 `opacity: 0.5` 整体灰显（参照 `.row-missing`）

#### 暗色阴影着色

阴影**禁纯黑**，须带蓝灰色相（亮色 Slate-900 着色、暗色 Slate-950 着色更深一档）。四档 `--shadow-sm/md/lg/xl` 保持单一光源方向（左上投右下），透明度递增。取值与同步规则见 [design-tokens.md](design-tokens.md) 第 4 节，本文不重述。

### 2. 布局模式

#### VSCode 式三列主框架

主界面三列横向排布，各列 `flex-shrink: 0` 固定宽或 `flex: 1` 占满：

|列|组件|宽度|角色|
|---|---|---|---|
|ActivityBar|`ActivityBar.vue`|48px|图标导航 + 底部终端入口|
|FileTreePanel|文件树/导航面板|固定宽或可折叠|当前面板内容|
|ContentPanel|主内容区|`flex: 1`|占满剩余空间|

- ActivityBar 项为 36px 方块居中于 48px bar（两侧 6px 间隙）
- 列间用 `1px solid var(--border-color)` 分隔

#### 面板内 nav+content 二分

带导航的面板/弹窗（如 SettingsPanel）内部二分：

- **nav 区**：固定宽（SettingsPanel 为 200px）+ `flex-shrink: 0` + `border-right` 分隔
- **content 区**：`flex: 1` + `overflow-y: auto`（内容溢出仅 content 滚动，nav 固定不动）

#### 工具箱全窗口面板化（独占一级面板，2026-10-19）

工具箱为第二个独占整个窗口区域的一级面板（首个为 AI 功能），激活时文件树三栏隐藏（`.main-panes` v-show 仅 `directory`）：

- **根元素 flex 约束链必须完整**：`flex:1` + `min-height:0` + `min-width:0` + `display:flex` + `flex-direction:column` + `overflow:hidden`（缺失则面板塌为内容高度并挤压终端 inline height）
- **布局**：顶部渐变 `panel-header`（图标 + 标题 + 右侧动作）+ 左 nav（208px 固定宽，功能清单，active 态左 3px 指示条 `left:0` 禁负 left）+ 右 content（白底 `--radius-md` 圆角画布，`flex:1` + `overflow-y:auto`）
- **新工具禁走 el-dialog 弹窗**：工具内容一律实现为内嵌 Panel 组件（`XxxPanel.vue`），由 ToolboxPanel 经 `<component :is>` 按 activeToolId 渲染，**v-if 卸载切换**（切走即卸载、回来重建）
- **Dialog → Panel 去壳模式**：el-dialog 壳换面板容器 div；props `modelValue`/`v-model` 移除；原 `@open`/watch(visible) 初始化逻辑迁 `onMounted`（挂载即拉数据，自然替代 destroy-on-close + @open 语义）；事件监听器生命周期 = 组件挂载/卸载（`onBeforeUnmount` 闭包注销）
- 弹窗尺寸策略（§5）不适用于工具内容面板（已非弹窗），但面板内部若再开二级弹窗仍按 §5 分档

#### Dashboard 表格 + 卡片化异常提示

数据看板用 `el-table` 主展示 + 卡片化辅助提示：

- 表格行 hover 用 `--primary-bg` 轻量高亮（禁主色实色填充，避免压字降低对比度）
- 异常提示**禁裸用默认 `el-alert` 平铺**，须以 `.error-list` 卡片层包裹 `el-alert`：`border-left: 3px solid var(--warning-color)` + `--radius-md` + `--shadow-sm`（el-alert 仍在内，由外层卡片重着色提供质感，参照 `DashboardView` `.error-list`）
- 失效行整体 `opacity: 0.5` + 仓库名 `text-decoration: line-through`（line-through 仅作用于 `.repo-name.repo-missing`，非整行）

#### Home 一级面板根元素 flex 约束链

`Home.vue` 的 `.main-area`（flex column）中与三栏区互斥的一级面板（AiFunctionPanel/AiChatPanel/StatsView/DashboardView），根元素**必须带完整约束链**：

```css
/* 参照 .ai-function-panel；缺失任一环的后果见注释 */
.panel-root {
  flex: 1;            /* 缺失 → 面板按 flex:0 1 auto 塌为内容高度（半屏残留） */
  min-height: 0;      /* 缺失 → min-height:auto 阻止 flex 收缩，溢出挤压兄弟 */
  min-width: 0;
  display: flex;      /* 缺失 → 内部 .chat-layout 等 flex:1 子级失效 */
  flex-direction: column;
  overflow: hidden;   /* 使收缩时 min-height:auto 解析为 0，可安全让位 */
}
```

- `overflow: hidden` 是终端不变形的关键：面板无高度约束时，展开终端（inline 固定 px）触发 flex 收缩分摊，TerminalPanel 的 inline height 被连带压缩，xterm fit 基于压缩后容器渲染异常
- 新增一级面板时对照本链自查；StatsView/DashboardView 用 `height: 100%` 也可（flex 收缩可安全让位），但新面板统一用 flex:1 链（与 `.ai-function-panel` 对齐）

### 3. 组件视觉模式

#### nav active 左侧指示条

带导航项的 active 态用「左侧 3px 指示条 + 主色填充」双反馈，**禁用 scale**（避免与 hover 重复反馈）：

```css
.nav-item {
  position: relative;                 /* 供 ::before 定位 */
}
.nav-item.is-active {
  background: var(--primary-bg);      /* 或 --sidebar-active-bg（侧边栏场景） */
  color: var(--primary-color);        /* 或 --sidebar-active-text */
}
.nav-item.is-active::before {
  content: '';
  position: absolute;
  left: 0;                            /* 关键：贴 item 左缘，禁用负 left */
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 20px;
  border-radius: 0 var(--radius-sm) var(--radius-sm) 0;
  background: var(--primary-light);
}
```

**`left: 0` 是硬约束**：父容器（如 `.home`）常设 `overflow: hidden`，负 `left` 会导致指示条溢出被裁剪。参照 ActivityBar `.activity-bar-item.is-active::before`（现状圆角硬编码 `2px`，待归一 `--radius-sm`）与 SettingsPanel `.settings-nav-item.is-active::before`。

#### 卡片 hover 阴影层级

卡片默认 `--shadow-sm`，hover 升 `--shadow-md` + `border-color` 切 `--primary-light`，过渡用 `--transition-fast`（规范值；现状 style.css `.card` 为 `--transition-normal`，待归一）：

```css
.card {
  box-shadow: var(--shadow-sm);
  border: 1px solid var(--border-color);
  transition: border-color var(--transition-fast), box-shadow var(--transition-fast);
}
.card:hover {
  box-shadow: var(--shadow-md);
  border-color: var(--primary-light);
}
```

参照全局 `.card`（过渡现状 `--transition-normal`，待归一 fast）、SettingsPanel `.settings-item`、`.shortcut-item`。

#### section-title 字重梯度

标题字重对齐全局 `h1-h6` 梯度（`style.css` 已定义，自定义标题类须显式声明不依赖浏览器默认）：

|层级|font-weight|letter-spacing|场景|
|---|---|---|---|
|h1-h3 / 面板主标题|600|`-0.01em`（负字距收紧）|DashboardView `.dashboard-title`、SettingsPanel `.settings-section-title`|
|h4-h6 / 小节标题|500|默认|CommandPalette `.section-title`（12px）|
|小标签 / uppercase|500|`0.04em`（正向字距撑开）|`.label-caps` 类（11px）|

- 负字距仅用于大标题（收紧视觉），小标签用正向字距（撑开 uppercase 字母间距）

#### kbd 键帽字体族

快捷键键帽用等宽字体族，**前缀 Geist** 保证与正文同字体渲染：

```css
kbd {
  font-family: 'Geist', 'Consolas', 'Monaco', monospace;
}
```

参照 SettingsPanel `.shortcut-keys kbd`、`style.css` `.context-menu-shortcut`。

#### 图标着色与接入

深色容器（ActivityBar 活动栏 `--sidebar-bg` = `#0f172a`，暗色主题 `#020617`）内的图标**必须用内联 SVG + `fill="currentColor"`**，禁用固定色 PNG / `<img>`：

|问题|成因|
|---|---|
|三态不变色|固定色图不吃 `currentColor`，无法跟随容器文字色（常态 `--sidebar-text` / hover `--sidebar-text-hover` / active `--sidebar-active-text`）|
|深色底不可见|深色或纯黑图贴在 `#0f172a` 上对比度趋零（实测纯黑单色 PNG 在深色底零像素可见）|
|外链 SVG 同样失效|`<img src="x.svg">` 为独立文档，`currentColor` 不跨文档继承，只有内联才继承|

元素级图标抽单文件 SFC 放 `frontend/src/components/icons/`，经组件数组 `<component :is>` 接入，天然兼容 `el-icon`（`.el-icon svg { width:1em; height:1em }` 控尺寸，`:size` 设 `font-size`，无需自写尺寸样式）。参照 `icons/ToolboxIcon.vue` → `ActivityBar.vue` 的 `panels` 数组。

从 iconfont 等导出的 SVG 入库前须清洗：删除占位矩形 path（整画布方块 + `opacity=".01"`）、`t` / `p-id` / `class` / `xmlns:xlink` / DOCTYPE 等导出残留、`width` / `height` 属性（尺寸交 `el-icon`），并将硬编码 `fill` 色值改为 `currentColor`。

#### 行内 style 禁用

**所有样式迁语义 class**，禁用 `style="..."` 行内写法（守 redesign-skill Code Quality）。常见迁移模式：

|行内写法|语义类替代|
|---|---|
|`style="margin-top:24px"`|`.section-title--spaced { margin-top: var(--spacing-lg); }`|
|`style="width:280px"`|`.input-w-xl { width: 280px; }`（归并档 sm/md/lg/xl）|
|`style="color:#f59e0b"`|用 `--warning-color` 变量或 `color-mix(in srgb, var(--warning-color) 12%, transparent)` 派生|

宽度归并位（参照 SettingsPanel）：`sm=120 / md=140 / lg=240 / xl=280`，视觉等义的任意像素值归并到最近档位。

### 4. 字号/间距/圆角用法

#### 四档变量应用规则

|类型|变量档位|应用规则|
|---|---|---|
|间距|`--spacing-xs/sm/md/lg/xl`|就近归并：布局间距（容器级/组件间 margin/padding/gap）任意像素值归到最近档位，禁用 `5px`/`10px`/`12px` 等非档位值；键帽/徽章类微元素自身内边距有特例，见「间距就近归并」适用边界|
|圆角|`--radius-sm/md/lg/xl`|内紧外松：容器外圈 `--radius-lg`（较软）→ 内卡片 `--radius-md`（较紧）→ 内元素 `--radius-sm`|

#### 内紧外松层级

圆角按嵌套层级递减，形成「外软内紧」节奏：

- 弹窗外圈 `--radius-lg`（参照 `.el-dialog.settings-dialog`、`.el-dialog.tpl-manage-dialog`，class 经 attrs 透传与 `.el-dialog` 同元素，须用联合选择器）
- 卡片/设置项 `--radius-md`（参照 `.settings-item`、`.error-list`）
- 键帽/小标签 `--radius-sm`（参照 `kbd`）

#### 间距就近归并

**适用边界**：四档归并约束的是**布局间距**——容器级与组件间的 margin/padding/gap。键帽（`kbd`）、徽章、tag 等最小视觉元素的**自身内边距**允许字面像素特例（如 SettingsPanel `kbd` 的 `padding: 2px 6px`）：这类元素尺寸跟随内容、且档位 4/8 跳档过宽——设置弹窗紧凑化实测 8px 水平 padding 配 12px 字号键帽明显空旷，收紧至 6px 无对应档位。

布局间距实际像素值归并到最近档位，**禁用非档位值**：

|场景|档位|示例|
|---|---|---|
|紧凑内边距（tag 等）|`--spacing-xs`（4）|tag 内边距|
|组件内间距、gap|`--spacing-sm`（8）|`.result-section` margin、`header-actions` gap|
|卡片 padding、列表项|`--spacing-md`（16）|`.settings-item` padding、`.dashboard-view` padding|
|弹窗 body padding、段落间距|`--spacing-lg`（24）|`.el-dialog__body` padding、`.section-title--spaced`|
|大段落外间距|`--spacing-xl`（32）|大区块分隔，少见|

### 5. 弹窗尺寸策略

#### min() 响应式

弹窗宽高用 `min(像素上限, 视口比例)` 双约束：大屏卡上限保聚焦、小窗缩不溢出：

```vue
width="min(960px, 86vw)"      <!-- 宽：像素上限 + 视口比例 -->
height: min(620px, 78vh);     <!-- 高：同上 -->
top="15vh"                    <!-- 距顶：vh 响应式（CommandPalette 显式设置；SettingsPanel 沿用 EP 默认 15vh） -->
```

#### 尺寸分档

按内容量分档，**禁用固定像素宽高**（小窗溢出、大屏浪费）：

|弹窗类型|宽|高|参照|
|---|---|---|---|
|设置弹窗（多 tab + nav）|`min(960px, 86vw)`|`min(620px, 78vh)`|SettingsPanel、AiChatPanel 管理对话模板弹窗（960 档第二实例）|
|长文编辑器（提示词新建/编辑）|`min(1040px, 94vw)`|按内容自适应（正文 18 行）|PromptLibraryPanel 新建/编辑弹窗（2026-11-12 新先例；视口比例取 94vw 而非大弹窗 85vw，为长文换行留行宽）|
|命令面板（搜索 + 列表）|`min(720px, 70vw)`|内容区 `min(480px, 60vh)`|CommandPalette|
|内容多的大弹窗|`min(Npx, 85vw)` N≥900|按内容自适应|RepoFilterDialog/AiTaskHistoryPanel（目标值 900/920；现状固定 px，待迁移 min() 模式）|
|中小弹窗（添加/选择）|`min(Npx, 80vw)` N=600-700|自适应|DashboardView 添加仓库（目标值 640；现状固定 px，待迁移 min() 模式）|
|小弹窗（确认/表单）|420-600px 固定或 `min`|自适应|DirectoryTree 添加 500 / GitBranches 420|

- `top` 用 vh 响应式（如 `15vh`），禁固定 px（小屏顶距过大、大屏过小）
- 内容区 `max-height` 用 `min(像素, vh)` 约束，超出 `overflow-y: auto`
- `el-dialog` 外圈圆角 `--radius-lg`，body padding `--spacing-lg`，遮罩用蓝灰着色（亮 `rgba(15,23,42,…)` / 暗 `rgba(2,6,23,…)`，禁纯黑）

### 6. 库运行时行为陷阱

#### Element Plus textarea 内联 min-height 压过类规则

EP 2.13+（实测 2.14.5）对**非 autosize** 的 `el-input type="textarea"` 在挂载时执行 `resizeTextarea()`，向 `.el-textarea__inner` 写入**内联 `min-height: 31px`**（单行高）。内联样式（无 important）胜过普通类规则，自定义拖拽下限类规则静默失效（实测可拖到 31px ≈ 1.5 行）。

```css
/* 错误：被 EP 运行时内联 min-height:31px 覆盖，下限失守 */
.chat-input :deep(.el-textarea__inner) { resize: vertical; min-height: 52px; }

/* 正确：类 !important 覆盖无 important 的运行时内联值 */
.chat-input :deep(.el-textarea__inner) {
  resize: vertical;
  min-height: 52px !important;   /* EP 挂载时写内联 min-height:31px，!important 压过 */
  max-height: 40vh;              /* 上限不受影响（EP 只写 minHeight） */
}
```

- 另一陷阱：`:autosize` 由 JS 接管高度，与原生 `resize` 拖拽互斥——要「默认 N 行 + 可拖拽调高」须去 autosize 改 `:rows="N"`
- 先例：AiChatPanel `.chat-input`（52px）与 `.tpl-content-input`（120px）
- `!important` 方案依赖 EP 非 autosize 模式只写无 important 的 `minHeight` 这一实现细节，EP 升级后须回归验证

#### Vue scoped 样式中 `:global(html.dark) .x` 会丢弃后续选择器

主题覆盖写在 SFC scoped 样式时，`html.dark .ph-filled` 这种**裸前缀**写法是正确的（scoped 只给末段挂 `[data-v-*]`，编译为 `html.dark .ph-filled[data-v-x]`）；而 `:global(...)` 拼接会把后续选择器丢掉——Vue 3.5（实测 3.5.44 `@vue/compiler-sfc` 的 `compileStyle({ scoped: true })`）中 `:global()` 内层选择器被整段替换为自身、其后部分被丢弃，且两种写法的产物不同：

- 单选择器 `:global(html.dark) .ph-filled` → `html.dark { color: ... }`（`.ph-filled` 丢失）；
- 逗号分隔多选择器 `:global(html.dark) .a, :global(html.dark) .b` → `html.dark,html.dark { ... }`（两个 `.x` 均丢失）。

两种形态的规则都落到 `html` 元素自身，`color` 沿继承污染全页文字色。

```css
/* 错误：单选择器编译为 html.dark { color: ... }，.ph-filled 丢失 */
:global(html.dark) .ph-filled { color: var(--primary-light); }

/* 错误：逗号多选择器编译为 html.dark,html.dark { ... }，两个 .x 均丢失 */
:global(html.dark) .a,
:global(html.dark) .b { color: var(--primary-light); }

/* 正确：编译为 html.dark .ph-filled[data-v-x] */
html.dark .ph-filled { color: var(--primary-light); }
```

- 先例：PromptLibraryPanel 预览高亮暗色提亮（2026-11-12），构建产物 CSS 可核对落地选择器
- 该先例的取色口径：暗色下 `--primary-color`（#3b82f6）叠在 `--primary-bg`（rgba(59,130,246,.15)）上对比度约 2.4:1，低于本仓「非正文 token ≥ 3:1」基线，故提亮为既有 `--primary-light`（#60a5fa）约 3.5:1。此处**不追求正文 WCAG AA 4.5:1**——高亮是替换片段的标记而非正文，与 CodeMirror 深色 token 的 ≥3:1 单测口径一致（见下方「CodeMirror 语法高亮」节）
- 需要更复杂的选择器组合时，改用全局样式文件（`src/style.css`）或在非 scoped 样式块中写，不要依赖 `:global()` 拼接

#### highlight.js 按需注册必须包含 plaintext 回退名

按需注册模式（`import x from 'highlight.js/lib/languages/x'` + `hljs.registerLanguage`）下，渲染链路的 highlight 回调对未识别语言**固定回退 `language: 'plaintext'`**。该名若未显式注册，渲染无语言标记代码块时 console 稳定报 `Could not find the language 'plaintext'`（hljs 降级为异常转义分支，不崩但报错）。

- 新建按需注册块时同步 `hljs.registerLanguage('plaintext', plaintext)`；先例：`chatMarkdown.js` 与 `FilePreviewRenderer.vue`（两处同款回退逻辑）

#### CodeMirror 语法高亮样式必须按主题切换

CodeMirror 6 的内置 `defaultHighlightStyle`（`@codemirror/language`）是**浅色背景专用**色板（深蓝 `#00c`、暗紫 `#708`、暗橙 `#940`、暗绿 `#404740`）。文件预览的代码分支容器底色取 `--bg-secondary`，暗色下为 `#1e293b`，这些 token 与背景亮度接近，属性名/变量名等关键字段实际不可辨认（用户只能靠选中文字辨认）。

- 深色样式统一放 `frontend/src/utils/codemirrorHighlight.js`，色值与该文件预览 markdown 代码块的 `.hljs-*` 暗色主题严格对齐（注释 `#6a9955`、关键字 `#569cd6`、字符串/类型 `#ce9178`、数字/函数 `#dcdcaa`、变量/属性 `#9cdcfe`、删除 `#f44747`）
- 深色样式未覆盖的 tag 不产生样式类，统一继承 `.cm-editor` 的 `#d4d4d4` 正文色，不会回落到浅色色板；浅色仍用内置 `defaultHighlightStyle`（`fallback: true` 行为不变）
- 高亮扩展放独立 `Compartment`，主题切换经 `cmHighlightCompartment.reconfigure()` 重配，**不重建 EditorView**（重建会丢滚动位置与折叠状态）
- 新增 token 配色须通过单测断言：色值与本文件所述深色底 `#1e293b` 的 WCAG 对比度 ≥ 3:1（先例 `src/utils/__tests__/codemirrorHighlight.spec.js`）
- `tags` 从 `@lezer/highlight` 导入（`@codemirror/language` 不转导出），该包已登记为顶层依赖并纳入 `scripts/check-dep-consistency.mjs` 的 tilde 档

#### 自绘右键菜单二级飞出子菜单

自绘 `.context-menu`（全局样式在 `style.css`，非 Element Plus）扩展二级子菜单时：`.context-menu-item` 默认 `overflow: hidden`（为 `::before` 指示条服务），子菜单作为 li 子元素会被裁剪——父项加 `has-submenu` 类覆写 `overflow: visible`；子菜单纯 CSS hover 展开（`has-submenu:hover > .context-submenu { display: block }`，子菜单是 li 子元素故悬停不脱离 `:hover` 范围，无需 JS 态），定位 `left: 100%` 贴父项右侧，视觉令牌（`--menu-bg`/`--menu-border`/`--menu-shadow`/`--radius-md`）与主菜单严格一致。已知边界：主菜单位置校正逻辑只测主菜单自身尺寸，菜单贴近屏幕右缘时子菜单可能溢出视口。先例：FileTreePanel「复制路径」二级菜单（绝对/相对/@引用/文件名）。

#### 同一元素禁将 mousedown 与 click 双绑同一 handler

一次鼠标单击天然产生 `mousedown` → `mouseup` → `click` 序列，若同一元素同时绑定 `@mousedown="h(...)"` 与 `@click="h(...)"`，单次点击会执行 handler 两次。对「选中即切换」的列表项，父级切换链（保存树状态、清空预览、`await nextTick` 后恢复）会重复执行，产生重复 IO 与异步竞态，且右键按下也会先触发一次选中。

```vue
<!-- 错误：单击执行两次，右键按下亦触发选中 -->
<div class="dir-item" @mousedown="handleSelect(dir.id)" @click="handleSelect(dir.id)">

<!-- 正确：只用 click 作为唯一选中入口 -->
<div class="dir-item" @click="handleSelect(dir.id)">
```

- 历史成因：2026-05 提交 `cddcedd` 为「修复点击事件」追加 `@mousedown` 时保留了原有 `@click`，双触发潜伏至 2026-11 才定位
- 拖拽容器（VueDraggable/SortableJS）内同样适用：原生 HTML5 drag 结束时浏览器抑制 click，SortableJS 的捕获监听仅在 fallback/touch 拖拽路径抑制，均无需用 `mousedown` 补偿；同构先例 `AiChatPanel.vue` 常用目录列表即纯 `@click`
- 该决策的交互后果：右键与拖拽**不改变当前选中项**，Home 的 F2/Del 快捷键仍作用于上一次 click 选中的目录/文件（`lastInteractedTree` 在右键时已切到对应树，但选中 ID 不变）；若需「右键即选中」，应在 `onContextMenu` 显式调用同一 `handleSelect`，禁恢复 mousedown 双绑
- 单测须断言事件次数（`emitted('select')` 长度为 1）且单独 `trigger('mousedown')` 不产生事件，仅断言「事件存在」无法捕获双触发

## 正反示例

### 正确：nav active 指示条 left:0

```css
.nav-item.is-active::before {
  left: 0;                         /* 贴 item 左缘，overflow:hidden 不裁剪 */
  width: 3px;
  background: var(--primary-light);
}
```

### 错误：指示条用负 left

```css
.nav-item.is-active::before {
  left: -6px;                      /* 溢出 item 左缘，父容器 overflow:hidden 裁剪 → 指示条不可见 */
}
```

### 正确：弹窗 min() 响应式

```vue
width="min(960px, 86vw)"           <!-- 大屏 960px 保聚焦，小屏 86vw 不溢出 -->
```

### 错误：弹窗固定像素

```vue
width="960px"                      <!-- 1024×768 小屏溢出，2560 屏偏小不响应 -->
```

### 正确：卡片 hover 阴影层级

```css
.card { box-shadow: var(--shadow-sm); }
.card:hover { box-shadow: var(--shadow-md); border-color: var(--primary-light); }
```

### 错误：卡片 hover 用主色实色填充

```css
.card:hover { background: var(--primary-color); }   /* 压字、文字对比度失衡 */
```

### 正确：深色容器图标用内联 SVG + currentColor

```vue
<!-- components/icons/ToolboxIcon.vue -->
<svg viewBox="0 0 1024 1024" fill="currentColor" aria-hidden="true">
  <path d="M409.6 68.266667a136.53..." />
</svg>
```

```js
// ActivityBar.vue：三态由容器 color 驱动，零额外 CSS
{ id: 'toolbox', icon: ToolboxIcon, label: '工具箱' }
```

### 错误：深色容器图标用固定色 PNG

```vue
<img src="../../assets/icons/工具箱.png" />   <!-- 纯黑单色图贴 #0f172a 零像素可见，且不吃 currentColor 三态不变 -->
```

### 正确：异常提示卡片化

```css
.error-list {
  border-left: 3px solid var(--warning-color);      /* 左边框语义色 */
  border-radius: var(--radius-md);
  box-shadow: var(--shadow-sm);
}
```

### 错误：用默认 el-alert 平铺

```html
<el-alert type="warning" />   <!-- 无左边框强调、无圆角阴影，与卡片体系割裂 -->
```

### 正确：宽度用语义类

```html
<el-input class="input-w-xl" />   <!-- 归并档，可复用 -->
```

### 错误：行内 style 写宽度

```html
<el-input style="width:280px" />   <!-- 非语义、难复用、守 redesign-skill 禁令 -->
```

### 正确：语义色派生用 color-mix + 变量

```css
.hint {
  background: color-mix(in srgb, var(--warning-color) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--warning-color) 35%, transparent);
}
```

### 错误：硬编码 rgba 色值

```css
.hint {
  background: rgba(230, 162, 60, 0.12);   /* 不随主题切换、脱离变量体系 */
}
```

## 关联文档

- [design-tokens.md](design-tokens.md) — 设计令牌契约层：变量定义/取值/双主题分层/Element Plus 同步/阴影着色/终端背景锁定（本文引用不重述）
- [cross-layer-contracts.md](cross-layer-contracts.md) — 视觉改动属纯前端 CSS/组件，不触发 wailsjs 绑定层变动
- [e2e-testing.md](e2e-testing.md) — `wailsjs/` 不入库，视觉改动不引入 wailsjs 耦合
- [测试策略.md](../测试策略.md) — 前端 ≥70% 覆盖率门禁（视觉改动通常无测试影响）

## 沉淀来源

2026-09-17 WorkBench 前端视觉现代化重做（任务 `tasks/archive/2026-12/2026-09-16-workbench` 系列三任务）：ActivityBar/DashboardView/SettingsPanel/CommandPalette 视觉模式已确立并稳定，新增页面无统一参照易风格漂移，故将「怎么用变量搭风格」沉淀为指南层规范，与 design-tokens.md 契约层形成双子。

2026-09-23 AI 对话面板布局修复与输入区优化（任务 `tasks/archive/2026-12/2026-09-23-ai`）：新增「Home 一级面板根元素 flex 约束链」（根元素零样式导致半屏塌陷 + 终端被压缩双重症状）与「库运行时行为陷阱」（EP 非 autosize textarea 内联 min-height 下限失守、hljs 按需注册漏 plaintext 回退名）两节。

2026-11-04 深色模式代码预览配色修复（任务 `tasks/archive/2026-12/2026-11-04-dark-code-preview-syntax-color`）：新增「CodeMirror 语法高亮样式必须按主题切换」——内置 `defaultHighlightStyle` 为浅色色板，暗底 `#1e293b` 上属性名/变量名不可辨认；同时补齐 Compartment 重配与对比度单测约定。
