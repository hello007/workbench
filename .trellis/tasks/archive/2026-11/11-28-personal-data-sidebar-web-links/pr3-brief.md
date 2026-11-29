# PR3 实现指令：个人数据容器与网页地址缓存签页

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR3
> 自包含执行说明。完整背景见 `prd.md`（尤其第 13 节 PR1 裁决、第 14 节 PR2 裁决、第 15 节 PR3 裁决）；冲突时以 PRD 为准并上报主会话。

## 0. 边界（只做 PR3）

**做**：`PersonalDataPanel.vue` 容器（提示词 / 网页地址缓存双签页）、`WebLinkCachePanel.vue`（虚拟目录树、列表、表单、搜索筛选、已读/归档/固定、常用网址区、剪贴板批量导入）、外链单点出口 `openWebLink`、`Home.vue:101` 换容器、相关单测/E2E/mock 调整。

**不做**：

- 目录重命名/移动 + JSON 导入导出前端分流（PR4）
- `Ctrl+Alt+W` 速开弹窗本体 `WebLinkQuickOpenDialog.vue`（PR5；PR2 已留 `uiStore.webLinkQuickOpenVisible` 置位入口）
- `docs/spec/web-links.md` / README / AGENTS.md（PR6）
- 概览 `OverviewView.vue` / `OverviewSnapshot` / T4 埋点 / 主看板 5 模块
- `CommandPalette.vue`、`model/settings.go`、`SettingsPanel.vue`、`sidebarPanels.js`、`ActivityBar.vue`（PR2 已闭环）
- `service/web_link.go` / `app_web_link.go` / `model/web_link.go`（PR1 已闭环）
- `main.go` 的 `RPCHiddenMethods`

**禁止**：`wails generate module`；`git commit` / `git push`；删除或放宽既有校验；任何 `window.open` / `location.href`（serve 桥除外）。

## 1. 必须先读

- `prd.md` 第 3.1/3.2/3.3/3.4/3.5 节、第 6 节、第 13/14/**15** 节裁决
- `research/tree-organization-patterns.md`（路径归属与可复用单点）、`research/repo-current-state.md`
- `docs/spec/frontend-visual-conventions.md`、`docs/spec/el-tree-expand-state.md`、`docs/spec/url-opening.md`、`docs/spec/e2e-testing.md`
- 参考实现：`frontend/src/components/PromptLibraryPanel.vue`（直接 import `wailsjs/go/main/App` 的先例）、`frontend/src/components/SettingsPanel.vue`（tabs + v-show 签页）、`frontend/src/components/TempTodoPanel.vue`（标签/搜索）、`frontend/src/components/FolderTree.vue`（虚拟目录树）、`frontend/src/utils/branchFileTree.js`、`frontend/src/utils/assetFolder.js`、`frontend/src/composables/useTerminal.js:179-184`（`openUrlInBrowser` 出口模板）
- `frontend/src/test/wails-mock-defaults.js`（PR2 已补 10 个 WebLink 方法默认值）、`frontend/e2e/wails-init.js`
- 用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`

## 2. 主会话裁决（PR3 前置，照此执行，不要再上报）

| # | 事项 | 裁决 |
|---|---|---|
| 1 | 签页状态是否入会话快照（`model/session.go` / `app_session.go` / `models.ts` 三处同步） | **不做跨会话持久化**。用 `uiStore.personalDataTab`（内存态），重启回默认「网页地址缓存」签页（用户痛点在网址）。验收 4 据此解释为「签页可切换、状态为内存态、不破坏既有会话快照、不引入非法 `activePanel`」。理由：避免 4 处跨层 Go 契约改动，符合简洁优先 |
| 2 | 前端如何调用 Go App 方法（通用规范 `coding-api-contracts.md:11` 要求经 transport 封装，但全仓面板直接 import `wailsjs/go/main/App`） | **照 `PromptLibraryPanel.vue:166` 先例直接 import `wailsjs/go/main/App`**。项目实际架构中 `transport/index.js` 只做浏览器通道代理安装（`createRpcProxy` 覆盖 `window.go.main.App`），并非业务封装层；匹配现有风格优先 |
| 3 | 常用网址区落点 | 放在 `WebLinkCachePanel.vue` 顶部区块（数据与列表同源），容器 `PersonalDataPanel.vue` 不感知网址数据 |
| 4 | 虚拟目录树组件选型 | 用 `el-tree` + 从 `Path` 集合经 `buildTree`（`frontend/src/utils/branchFileTree.js:27-54`）派生；固定虚拟根「全部网址」`path=''`。展开面必须复用 `syncExpandedKeysFromStore` 模式（`FolderTree.vue:274-312`）+ `onNodeCollapse` 须 `nextTick`；批量展开/收起经 `store.nodesMap` 而非直改 `expandedKeys` |
| 5 | 目录重命名/移动入口 | PR3 **不提供**。虚拟目录树本轮只做浏览/选中/筛选；PR4 补目录改键与导入导出入口 |
| 6 | 剪贴板批量导入格式 | 按 PRD 第 13 节裁决 3：`网址 \| 标题 \| 标签1,标签2 \| 目录路径`（竖线最多 4 段、逗号分标签、可带 `#` 前缀、空行跳过）。导入弹窗**必须显示格式示例**并支持「仅 URL」最简形态；调用 `AddWebLinksFromText`，展示新增 / 跳过重复 / 失败明细 |
| 7 | 外链出口 | 新建 `frontend/src/utils/webLink.js` 导出单点 `openWebLink(url)`：内置 `/^https?:\/\//i` 守卫 → `BrowserOpenURL(url)`；列表打开、常用网址区点击、后续 PR5 速开弹窗统一消费。`vi.mock('wailsjs/runtime/runtime')` 单测断言非 http(s) 被拒 |

## 3. 交付清单

### 3.1 `frontend/src/components/PersonalDataPanel.vue`（新建）

- 根元素完整 flex 约束链（见 `frontend-visual-conventions.md`「Home 面板根元素」）
- `tabs` / `activeTab`（`uiStore.personalDataTab`，默认 `'web-links'`）+ 两个 `v-show` 签页，照 `SettingsPanel.vue:754-762 + :18-27`
- 「提示词」签页内嵌 `<PromptLibraryPanel />`，**组件本身零改动**，`.prompt-panel` / `data-action` 语义锚保留
- 「网页地址缓存」签页内嵌 `<WebLinkCachePanel />`
- nav 指示条 `left:0` 禁负值；字重梯度 h1-h3 600 / h4-h6 500；配色按语义选色 + 蓝灰三档

### 3.2 `frontend/src/components/WebLinkCachePanel.vue`（新建）

- **常用网址区**（顶部）：调 `ListFavoriteWebLinks()`，固定置顶 + 8 条补足由后端单点 `favoriteWebLinks` 提供；点击经 `openWebLink` 打开；空态有明确文案
- **虚拟目录树**（左侧）：由 `ListWebLinks()` 返回的 `Path` 集合派生；选中目录按 `folderPrefixMatch`（恰等或 `prefix/`，`'a'` 不误命中 `'ab/x'`）过滤；目录计数用 `buildFolderCountMap`；根「全部网址」`path=''`
- **列表**（右侧）：标题 / URL / 标签 / 路径 / 备注展示；搜索框覆盖标题 / URL / 标签 / 路径 / 备注；状态筛选「未读 / 全部 / 归档」；每行操作：打开、编辑、删除、标记已读、归档、固定
- **打开动作**：调 `RecordWebLinkOpen(id)` 更新 `LastOpenedAt` / `OpenCount`（不删不归档），再 `openWebLink(url)`；重拉列表刷新计数与常用网址区
- **表单**：新增 / 编辑（Title、URL、Path、Tags、Note、Read、Archived、Pinned）；URL 非法与重复由后端 `E_WEB_LINK_*` 错误码经 `handleError` 分流；`Path` 写入前归一（正斜杠、Trim `/`、拒绝 NUL / `%` / `_`）
- **剪贴板批量导入弹窗**：格式示例 + 多行文本框，调 `AddWebLinksFromText`，展示 `Added` / `Skipped` / `Failed` 明细；失败不影响已成功条目；导入后重拉列表并重建目录树
- 单条新增/编辑撞车由后端拒绝（PR1 裁决 4），前端只做错误展示，不自行判重

### 3.3 `frontend/src/utils/webLink.js` + 单测（新建）

- `openWebLink(url)`：http(s) allowlist → `BrowserOpenURL`；非 http(s) 直接返回 `false`（不抛异常、不弹 toast），调用方据返回值处理
- `frontend/src/utils/__tests__/webLink.spec.js`：`vi.mock('wailsjs/runtime/runtime', () => ({ BrowserOpenURL: vi.fn() }))`；断言 http/https 调用参数、`javascript:` / `file:` / `vscode:` / 空串 / 非字符串均不调用

### 3.4 ` frontend/src/views/Home.vue:101`

`<PromptLibraryPanel v-show="uiStore.activePanel === 'personal-data'" />` → `<PersonalDataPanel v-show=... />`，import 同步替换。**不改动 `handleGlobalKeydown` 的速开置位分支**（PR2 已做）。

### 3.5 `frontend/src/store/ui.js`

新增 `personalDataTab = ref('web-links')` 并导出（与 `webLinkQuickOpenVisible` 同处）；**不入会话快照**（裁决 1）。

### 3.6 单测 / E2E / mock

- 新增 `PersonalDataPanel.spec.js`（签页切换、两个子组件均被挂载、默认签页）、`WebLinkCachePanel.spec.js`（列表渲染、搜索过滤、目录前缀边界、打开调用 `RecordWebLinkOpen` + `openWebLink`、批量导入明细、常用网址区）
- `frontend/src/test/wails-mock-defaults.js`：PR2 已补 10 个方法默认值，确认形状与 `model/web_link.go` 的 `WebLinkImportResult{Added,Skipped,Failed}` / `WebLinkFolderMoveResult{Moved,Skipped}` 一致；若 PR3 组件启动期调用需补默认值，仍改这一处（mock 单一数据源，禁 spec 内联覆写）
- E2E：现有 `prompt-library.spec.js` / `prompt-library-editor.spec.js` 打开 `personal-data` 面板后**需先切到「提示词」签页**；`.prompt-panel` / `data-action` 语义锚保留。新增 `frontend/e2e/web-link-cache.spec.js`：新增一条网址 → 搜索 → 目录筛选 → 打开（`BrowserOpenURL` stub）→ 标记归档 → 常用网址区显示。E2E 面板顺序/数量断言仍从 `SIDEBAR_PANELS` 派生；禁 `waitForTimeout`；mock 单一数据源
- 组件单测与 E2E 同用语义锚（`data-action` / `data-panel-id`），禁 `findAll(...)[n]` 与硬编码 `td.nth(n)` 列下标

## 4. 构建前置与验证

- Go 命令前确认 `frontend/dist/assets/app.js` 占位存在（`npm run build` 会覆盖，须按 `AGENTS.md §2` 恢复 `index.html` + `app.js` 占位）
- **禁止 `wails generate module`**；PR3 不改 Go 契约，`frontend/wailsjs/` 三处零改动
- 验证（**`go test ./...` 与 `npm test` 不得并行**，见 PRD §14.1）：
  - `cd frontend && npm test -- --run`
  - `cd frontend && npm run test:coverage`（前端 ≥70% 硬门禁）
  - `cd frontend && npm run build`
  - E2E 相关 spec：`sidebar-shortcuts.spec.js`、`prompt-library.spec.js`、`prompt-library-editor.spec.js`、`web-link-cache.spec.js`
  - `go vet ./...`（PR3 无 Go 改动，全量 `go test ./...` 可省略；若跑了须单独、不与 npm 并行）
  - `node scripts/check-sidebar-panel-icons.mjs --selftest` + 正式；`node scripts/check-e2e-sidebar-panels.mjs --selftest` + 正式
- 如实报告失败输出，不得删校验、跳过测试、吞异常

## 5. 返回报告（简体中文）

1. 新增/改动文件清单（含行数量级）
2. 七个前置裁决的落地位置（file:line）
3. 虚拟目录树的派生/筛选/展开面单点函数名与边界断言名
4. `openWebLink` 的守卫与单测用例名
5. 验证命令真实结果（通过/失败 + 关键输出），E2E 未跑须说明原因
6. 任何与 PRD 不一致或需主会话裁决的歧义（**不要默默选择解释**）
