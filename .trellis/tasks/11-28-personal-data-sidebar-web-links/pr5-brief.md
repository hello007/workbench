# PR5 实现指令：网址速开弹窗与快捷键消费

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR5
> 自包含执行说明。完整背景见 `prd.md`（第 3.2/3.6/3.7 节、第 14 节裁决 1、第 16 节裁决 1/2、第 17 节）；冲突时以 PRD 为准并上报主会话。

## 0. 边界（只做 PR5）

**做**：

1. 新建 `frontend/src/components/WebLinkQuickOpenDialog.vue`（`el-dialog` + 单输入框 + 结果列表），消费 `uiStore.webLinkQuickOpenVisible`
2. `Home.vue` 挂载该弹窗（快捷键分支 `:614-618` 已由 PR2 置位，**零改动**）
3. **第 16 节裁决 1**：速开弹窗必须消费 `openWebLink()` 返回值；守卫返回 `false` 时给出可理解提示且**不调用** `RecordWebLinkOpen`
4. 双通道全量开放回归：网址 App 方法不在 `main.go:262` `RPCHiddenMethods`（已核实），速开弹窗不调用任何仅桌面方法；桌面与浏览器访问模式打开行为一致
5. 配套单测 / E2E / mock，含非 http(s) 守卫断言

**不做**：

- `CommandPalette.vue`（**零改动**）、不依赖 T10
- `service/web_link.go` / `app_web_link.go` / `model/web_link.go` / `main.go`（PR1 已闭环，**除非暴露契约缺陷须先上报**）
- `model/settings.go` / `frontend/src/store/settings.js` / `SettingsPanel.vue` / `sidebarPanels.js` / `ActivityBar.vue`（PR2 已闭环）
- `WebLinkCachePanel.vue` / `frontend/src/utils/webLink.js` / `webLinkFile.js` 及各自单测（PR3/PR4 已闭环，除非暴露契约缺陷）
- `docs/spec/web-links.md` / README / `AGENTS.md`（PR6）
- 概览 `OverviewView.vue` / `OverviewSnapshot` / T4 埋点 / 主看板 5 模块 / 概览 header-actions 常用网址入口（T4 解锁后另立任务）
- 不改 `frontend/wailsjs/` 三处

**禁止**：`window.open` / `location.href`（serve 桥豁免除外）；复制 `CommandPalette.vue:314` 的 `window.open('vscode://...')` 已知例外；裸 `atob`；`wails generate module`；`git commit` / `git push`；删除或放宽既有校验；吞异常；`waitForTimeout`；`findAll(...)[n]`；硬编码 `td.nth(n)`。

## 1. 必须先读（按需 grep 定位，不要整篇读大规范）

- `prd.md` 第 3.2 / 3.6 / 3.7 节、第 4 节验收 8/15/16、第 14 节裁决 1、第 16 节裁决 1/2、第 17 节
- `frontend/src/components/CommandPalette.vue:1-30`（键盘绑定形态）、`:241`（`visible` computed 消费 store）、`:453-465`（`watch(visible)` + `nextTick` 聚焦）、`:331-399`（`onInput` / `moveDown` / `moveUp` / `selectCurrent`）
- `frontend/src/views/Home.vue:119-128`（弹窗挂载区）、`:564-619`（`handleGlobalKeydown` 分支与三个焦点守卫）
- `frontend/src/utils/webLink.js`（`openWebLink` / `filterWebLinks` 单点，本轮只消费不改）
- `frontend/src/components/WebLinkCachePanel.vue:430-445`（列表侧「先记录再打开再重拉」顺序；**速开链路与此不同，见 §3.4**）
- `app_web_link.go` / `model/web_link.go`（方法签名与字段形状）
- `frontend/src/test/wails-mock-defaults.js:608-620`（网址方法默认值）、`frontend/e2e/wails-init.js:204-225`（`BrowserOpenURL` stub + `__wailsCalls`）、`frontend/e2e/fixtures.js`（`getWailsCalls`）
- `frontend/src/views/__tests__/Home.spec.js:1643-1670`（PR2 已落地的 `Ctrl+Alt+W` 置位断言）
- `docs/spec/url-opening.md`、用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`

## 2. 已核实契约（不要臆造）

| 契约 | 形态 |
|---|---|
| `ListWebLinks()` | → `[]model.WebLink`（全量，含归档） |
| `ListFavoriteWebLinks()` | → `[]model.WebLink`（常用网址，后端单点） |
| `RecordWebLinkOpen(id string)` | → `model.WebLink`；仅更新 `LastOpenedAt` / `OpenCount`，不删不改归档 |
| `openWebLink(url)` | → `boolean`；`/^https?:\/\//i` 守卫 + `BrowserOpenURL`；`false` = 被拒 |
| `filterWebLinks(links, {keyword, status, folderPath})` | 同步过滤；关键词覆盖标题 / 网址 / 标签 / 路径 / 备注 |
| `uiStore.webLinkQuickOpenVisible` | `ref(false)`；`Home.vue:614-618` 经 `matchShortcut` 置 `true`（已带 `isEditableTarget` / `isAnyOverlayOpen` / `isTerminalFocused` 三守卫） |
| 浏览器通道 | 10 个网址 App 方法均不在 `main.go:262` `RPCHiddenMethods`（决策 12 全量开放，已核实） |
| `BrowserOpenURL` E2E | `wails-init.js:223` 写入 `window.__wailsCalls`，经 `getWailsCalls(page, 'BrowserOpenURL')` 断言 |

## 3. 主会话前置裁决（PR5 口径，不要自行另选解释）

1. **过滤口径**：复用 `filterWebLinks` 单点，`status='all'`、`folderPath=''`（与列表默认档一致，第 16 节裁决 2），**不额外排除归档**、不引入第二套筛选口径。关键词覆盖五字段由单点保证。
2. **数据源与代次**：弹窗打开时一次 `ListWebLinks()` 拉全量，输入即走同步 `computed` 过滤（**无防抖、无 `searchTimer`**）；异步加载必须有 `loadSeq` 代次守卫，快速开/关/重开时旧 `resolve` 不得覆盖新状态。无关键词时展示全量，结果区滚动，不截断、不造「常用」第二口径。
3. **可见性与焦点**：以 `computed` 的 get/set 消费 `uiStore.webLinkQuickOpenVisible`（照 `CommandPalette.vue:241`），`watch(visible)` + `nextTick` 聚焦输入框（照 `:453-465`）；关闭时复位 `keyword` / `selectedIndex` / `loadSeq`。不新增 window 级监听（E2E window 监听计数规则）。
4. **打开链路（与列表侧不同，按第 16 节裁决 1）**：先调 `openWebLink(link.url)` 取返回值 → `false` 时用 `ElMessage.warning` 给出可理解提示、**不调** `RecordWebLinkOpen`、不关闭弹窗；`true` 时才 `await RecordWebLinkOpen(link.id)` 再关闭弹窗。理由：列表侧「先记录再打开」在守卫失败时会脏记一次，速开必须避免；`openWebLink` 是唯一外链出口，不得在调用前另写一份协议正则（禁重复守卫）。
5. **非 http(s) 来源**：仅可能来自手改脏数据（后端落盘前已有 allowlist）；提示走通用错误面，**不新增错误码**（沿用第 17 节裁决 5 口径）。
6. **双通道覆盖口径**（沿用第 16 节裁决 7）：E2E 只测桌面默认通道；浏览器通道等价性由组件单测 `vi.mock` 注入 `isBrowserChannel` 两种取值断言打开链路一致，**不得为 E2E 伪造全局态**。速开弹窗本身不调用 `SaveFileDialog` / `OpenFileDialog` / `ReadFileBytes` 等仅桌面方法。
7. **快捷键分支零改动**：`Home.vue` 只加组件 `import` 与模板挂载；`handleGlobalKeydown`、设置页录制、`checkConflict`、Save→Get→磁盘往返断言一律不动（验收 16 由 PR2 已闭环）。
8. **零命中约束**：新增组件中 `window.open` / `location.href` 字面量零命中；`CommandPalette.vue` diff 为空。

## 4. 交付清单

### 4.1 `frontend/src/components/WebLinkQuickOpenDialog.vue`（新建）

- `el-dialog` + header 内单 `el-input`（`ref` + 聚焦），结果列表 `v-for`，空态与加载态
- 结果项语义锚：`data-action="quick-open-item"`、`:data-web-link-id="link.id"`、激活态 class、`@click` / `@mouseenter`
- 展示 `title || url`、目录 `path`、标签；`@keydown.down/up/enter/esc.prevent` 照 `CommandPalette.vue:19-22` 形态
- `selectCurrent` / `onClose` / `loadSeq` / `visible` computed / 打开链路按 §3
- 根元素与样式对齐项目设计令牌（参考 `frontend-visual-conventions.md`，不新造色值）

### 4.2 `frontend/src/views/Home.vue`（改，最小增量）

- 新增组件 `import` 与 `:119-128` 挂载区一处标签；不引入 `@select-*` 之类新事件面（弹窗自闭环）

### 4.3 单测 / E2E / mock

- 新建 `frontend/src/components/__tests__/WebLinkQuickOpenDialog.spec.js`：开合与聚焦、输入即过滤（五字段分别命中）、上下键 + 回车、Esc 关闭、`openWebLink` 返回 `false` 时提示且 `RecordWebLinkOpen` 零调用、双击旧请求竞态（`loadSeq`）、浏览器通道 `vi.mock` 两种取值下打开链路一致
- `frontend/src/utils/__tests__/webLink.spec.js`：确认已有「非 http(s) → 返回 false 且 `BrowserOpenURL` 零调用」断言；缺失则补一条（**不重写既有用例**）
- E2E：在 `frontend/e2e/web-link-cache.spec.js` 增用例或新建 `web-link-quick-open.spec.js`——`Ctrl+Alt+W` → 弹窗可见 → 输入关键词 → 回车 → `getWailsCalls(page, 'BrowserOpenURL')` 断言出口转发参数；`RecordWebLinkOpen` 调用经 `getWailsCalls` 或 mock 断言；`CloseOnPressEscape` 关闭
- `wails-mock-defaults.js` / `wails-init.js`：确认现有默认值与通用转发已覆盖（PR2/PR4 已补），**仅在确有缺口时按单一数据源补**，不得新增第二套 mock
- 语义锚用 `data-action` / `data-web-link-id`；禁 `findAll(...)[n]`、禁硬编码 `td.nth(n)`、禁 `waitForTimeout`

### 4.4 构建前置与验证

- Go 命令前确认 `frontend/dist/assets/app.js` 占位存在；`npm run build` 后按 `AGENTS.md §2` 恢复 `index.html` + `app.js` 占位
- **禁止 `wails generate module`**；PR5 不改 Go 契约，`frontend/wailsjs/` 三处零改动
- 验证（**`go test ./...` 与 `npm test` 不得并行**，PRD §14.1）：
  - `cd frontend && npm test -- --run`
  - `cd frontend && npm run test:coverage`（前端 ≥70% 硬门禁，报告四档数字）
  - `cd frontend && npm run build`
  - E2E：`sidebar-shortcuts.spec.js`、`prompt-library.spec.js`、`prompt-library-editor.spec.js`、`web-link-cache.spec.js` + 新增速开 spec
  - `go vet ./...`；单独一次 `go test ./...`（PR5 无 Go 改动，失败须定位具体用例）
  - 静态守护脚本 `--selftest` + 正式检查（至少 `check-e2e-listener-hooks.mjs`、`check-e2e-sidebar-panels.mjs`、`check-sidebar-panel-icons.mjs` 相关项）
- 如实报告失败输出，不得删校验、跳过测试、吞异常

## 5. 返回报告（简体中文）

1. 新增/改动文件清单（含行数量级）
2. §3 八项裁决逐条落地位置（file:line），尤其裁决 4 的链路顺序与裁决 6 的双通道分流
3. `CommandPalette.vue` 零改动、`window.open` / `location.href` 零命中的取证方式
4. 验证命令真实结果（通过/失败 + 关键输出），E2E 未跑须说明原因
5. 任何与 PRD 不一致或需主会话裁决的新歧义（**不要默默选择解释**）
