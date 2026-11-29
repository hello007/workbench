# PR2 实现指令：面板改名、id 迁移与快捷键契约

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR2
> 本文件为 PR2 自包含执行说明。完整背景见同目录 `prd.md`（尤其**第 13 节 PR1 实现裁决**）；冲突时以 PRD 为准并上报主会话。

## 0. 边界（只做 PR2）

**只做：一级面板改名 + `personal-data` id 迁移 + 既有 `shortcutOpenOverview` 契约漂移修复 + 新增 `shortcutOpenWebLinks` 字段与往返断言 + 单测/E2E/mock 默认值同步 + 静态守护脚本两步检查。**

不做 PR3–PR6：

- 不新建 `PersonalDataPanel.vue` / `WebLinkCachePanel.vue` / `WebLinkQuickOpenDialog.vue`（PR3/PR5）
- 不改 `PromptLibraryPanel.vue` 组件本身（其 `.prompt-panel` / `data-action` 语义锚必须原样保留）
- 不做导入导出前端分流（PR4）
- 不写 `docs/spec/web-links.md` / README / AGENTS.md（PR6）
- 不改 `service/web_link.go` / `app_web_link.go` 等 PR1 文件（除非 PR2 验证暴露其契约问题，须先上报）

不碰概览：`OverviewView.vue` / `OverviewSnapshot` / `service/overview.go` / T4 埋点逻辑 / 主看板 5 模块。不改 `CommandPalette.vue`。不改 `main.go` 的 `RPCHiddenMethods`（决策 12 全量开放，现有清单零改动）。

**禁止**：`wails generate module`（本环境 `frontend/wailsjs/` 已有 PR1 手同步三处，generate 会覆盖历史手补的具名 string 别名）；`git commit` / `git push`；删除或放宽既有校验。

## 1. 必须先读

- `prd.md` 第 3.1 节、第 3.6 节、第 7 节（决策 6/7/12）、第 13 节（裁决 1 尤其关键）
- `research/repo-current-state.md`：精确点位、`shortcutOpenOverview` 漂移证据、硬编码断言清单
- `docs/spec/prompt-library.md`：面板四处同改 + 第 10 项起无 `Alt+数字` + json key 逐字一致 + 测试点位
- 参考实现：`frontend/src/store/sidebarPanels.js`、`frontend/src/store/settings.js`、`frontend/src/composables/useSessionState.js`、`frontend/src/views/Home.vue`、`frontend/src/components/ActivityBar.vue`、`frontend/src/components/SettingsPanel.vue`、`model/settings.go`、`service/settings_test.go`
- 用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`

## 2. 交付清单

### 2.1 面板改名与 id（四处同改）

| 文件 | 改动 |
|---|---|
| `frontend/src/store/sidebarPanels.js:22` | `id: 'prompts'` → `id: 'personal-data'`，`label: '提示词'` → `'个人数据'`；同步 `:20-21` 注释。`SIDEBAR_DEFAULT_ORDER` 由 map 派生，无需改 |
| `frontend/src/components/ActivityBar.vue:458` | `panelIconMap` 键名 `prompts` → `personal-data`，图标由 `Collection` 换为能表达「个人数据」的图标（如 `User` / `FolderOpened`，按现有 import 风格选已有的，不新增依赖） |
| `frontend/src/views/Home.vue:101` | `v-show="uiStore.activePanel === 'prompts'"` → `'personal-data'`；**组件仍是 `PromptLibraryPanel`**，本轮不换容器 |
| `frontend/src/components/SettingsPanel.vue:1511` | `shortcutLabels.openPromptLibrary` 展示文案 →「打开个人数据面板」；`:1522` `customizableShortcuts` 行同步展示名；`:354` 顺序列表由 `p.label` 自动生效 |

**保留**：`shortcutOpenPromptLibrary` 的 **json key 与前端 store 键名不变**（仅展示文案改），避免老设置被 Go 静默丢弃。`Home.vue:589-597` 快捷键分支目标改为 `'personal-data'`。

### 2.2 老 id 迁移（三处兼容面，必须实现且有测试）

1. `frontend/src/store/settings.js:47-60` `normalizeSidebarOrder`：增加老 id `prompts → personal-data` 的**原位别名映射**（先替换再走既有剔重/补缺逻辑），保证用户自定义顺序不变、不把新 id 追加到末尾。
2. `frontend/src/composables/useSessionState.js:71-117` 恢复时把老 `activePanel='prompts'` 映射为 `personal-data`，避免静默回退 `directory`。`VALID_PANELS` 仍从 `SIDEBAR_PANELS` 派生，不硬编码白名单。
3. `frontend/e2e/` 全局 grep 字面量 `prompts`：`openPanel(page,'prompts')` → `'personal-data'`；`prompt-library.spec.js` / `prompt-library-editor.spec.js` / `sidebar-shortcuts.spec.js` 中凡依赖面板 id 的断言同步改。**E2E 面板顺序/数量断言仍从 `SIDEBAR_PANELS` 派生，禁硬编码**（`docs/spec/e2e-testing.md §12.4`）。

### 2.3 修复既有 `shortcutOpenOverview` 契约漂移

证据：`settings.js:608` 写 `settings.shortcutOpenOverview`，但 `model/settings.go` 无 `ShortcutOpenOverview` 字段、`frontend/wailsjs/go/models.ts` 的 `AppSettings` 无该属性 → Go 反序列化静默忽略，「打开概览面板」快捷键重启即丢失。

- `model/settings.go`：新增 `ShortcutOpenOverview string \`json:"shortcutOpenOverview"\``（与前端 json key 逐字一致），放在 `:462-468` 快捷键字段区，保留原有注释警告
- `frontend/wailsjs/go/models.ts`：`AppSettings` 类补属性 + 构造赋值（**本环境手改仅用于即时验证，该文件 gitignore 不入库；干净检出按 `AGENTS.md §2` 生成即可**，见裁决 1）
- `service/settings_test.go`：仿 `:101-124` 补 `ShortcutOpenOverview` 的 Save→Get→磁盘 JSON 键名往返断言

### 2.4 新增 `shortcutOpenWebLinks`（默认 `Ctrl+Alt+W`）

**十处同改**（按调研结论，逐处核对实际代码，不要照搬行号）：

- `frontend/src/store/settings.js`：`DEFAULTS` 增 `shortcutOpenWebLinks: 'Ctrl+Alt+W'`；快捷键 ref；`loadShortcuts()`；`saveShortcuts()`；`checkConflict()` 纳入比较；命名导出清单
- `frontend/src/components/SettingsPanel.vue`：`shortcutLabels` / `customizableShortcuts` / `isDefault` / `resetShortcut` / `resetAllShortcuts` / `handleRecordingKeydown` 写回分支
- `model/settings.go`：新增 `ShortcutOpenWebLinks string \`json:"shortcutOpenWebLinks"\``
- `frontend/wailsjs/go/models.ts`：`AppSettings` 补属性 + 构造赋值（同上，仅本地即时验证）
- `frontend/src/views/Home.vue`：`handleGlobalKeydown` 增 1 分支，`matchShortcut` 命中时打开网址速开弹窗的**信箱/标志位**（PR5 才实现弹窗本体，本轮只留「置位」入口，不要引入组件 import）
- `service/settings_test.go`：`ShortcutOpenWebLinks` 往返断言

**默认值语义裁决（无歧义，照此执行）**：默认 `Ctrl+Alt+W`；用户在设置页**清空或重置均恢复默认值**，本轮不提供「禁用快捷键」语义（用户未要求，且与现有 `openPromptLibrary` 默认空表示未启用的语义不同）。`loadShortcuts()` 对新字段用 `settings.shortcutOpenWebLinks || DEFAULTS.shortcutOpenWebLinks` 兜底；`isDefault` / `resetShortcut` / `resetAllShortcuts` 均以 `Ctrl+Alt+W` 为默认。

**冲突与焦点守卫**：`checkConflict` 须覆盖全部 8 条自定义键 + `isReservedSidebarShortcut`；`Home.vue` 新分支必须带 `isEditableTarget` / `isTerminalFocused` / `isAnyOverlayOpen` 三个守卫（现有 `:566/:573` 两条分支无守卫，新增分支不得复制该缺陷），或放在这两条之前并显式加守卫。`Ctrl+Alt+W` 不得与已占键（`Alt+1..9` / `F5` / `Ctrl+C/X/V` / `Ctrl+P` / `Ctrl+\`` / `F2` / `Delete` / `Ctrl+Alt+N`）冲突。

### 2.5 硬编码断言与 mock 默认值

- `frontend/src/components/__tests__/ActivityBar.spec.js:293` `hints[9] === '提示词'` → `'个人数据'`
- `frontend/src/components/__tests__/SettingsPanel.spec.js:810` 11 项 `DEFAULT_IDS` 中 `prompts` → `personal-data`；`:838` `'10. 提示词'` → `'10. 个人数据'`；`:783-784` 「打开提示词面板」→「打开个人数据面板」
- `frontend/src/views/__tests__/Home.spec.js:1609` 附近快捷键断言与用例名同步
- `frontend/e2e/` 相关 spec 的面板 id / 文案字面量同步（先 grep 定位）
- `frontend/src/test/wails-mock-defaults.js:598-605`：补 PR1 新增的 10 个 WebLink App 方法默认值（`ListWebLinks: []`、`AddWebLinksFromText` / `ImportWebLinksJSON` 返回零值结果对象、`ExportWebLinksJSON: ''`、`ListFavoriteWebLinks: []`、`AddWebLink` / `UpdateWebLink` / `RecordWebLinkOpen` 返回零值 link、`DeleteWebLink` / `MoveWebLinkFolder` 返回零值），照 `ListPrompts: []` 的既有风格；**mock 单一数据源**，禁在 spec 内联覆写
- 若 `frontend/e2e/wails-init.js` 需为新方法补转发，先确认通用转发是否已覆盖（调研结论：已覆盖），仅在确实缺失时补

### 2.6 静态守护脚本（两步，按 CI）

- `scripts/check-sidebar-panel-icons.mjs`：`--selftest` + 正式检查（双向比对 `SIDEBAR_PANELS` 与 `panelIconMap`，残留 `prompts` 键须被拦截并已修正）
- `scripts/check-e2e-sidebar-panels.mjs`：`--selftest` + 正式检查（拦 E2E 硬编码面板 id）
- 先读脚本用法 / `.github/workflows/ci.yml:69,78`，按既有调用方式执行，不要猜参数

## 3. 构建前置与验证

- `frontend/dist/assets/app.js` 占位必须存在（PR1 已补，若被 `npm run build` 覆盖则按 `AGENTS.md §2` 恢复）；Go 命令前检查
- **禁止 `wails generate module`**
- 验证命令（仓根 / `frontend/` 按项目约定）：
  - `go vet ./...`
  - `go test ./...`（含 `service/settings_test.go` 新增往返断言）
  - `cd frontend && npm test`（vitest 全量）
  - `cd frontend && npm run build`
  - 两个静态守护脚本的 `--selftest` + 正式检查
  - E2E：先确认 `frontend/.e2e-dist` / Playwright 是否可用；至少跑与侧边栏/提示词相关的 spec（如 `sidebar-shortcuts.spec.js`、`prompt-library.spec.js`）。若环境不具备（未 install 浏览器等），**如实说明未跑及原因**，不得跳过或伪造结果
- 如实报告失败输出，不得删校验、跳过测试、吞异常

## 4. 返回报告（简体中文）

1. 改动/新增文件清单（含行数量级）
2. 四处同改 + 十处同改的逐处落点（file:line）
3. 三处老 id 迁移的实现方式与对应单测/E2E 断言名
4. `shortcutOpenOverview` / `shortcutOpenWebLinks` 的 Go 字段、json key、`models.ts` 属性、往返断言名
5. 验证命令真实结果（通过/失败 + 关键输出），E2E 未跑须说明原因
6. 任何与 PRD 不一致或需主会话裁决的歧义（**不要默默选择解释**）
