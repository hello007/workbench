# PR4 实现指令：目录改键与 JSON 导入导出前端分流

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR4
> 自包含执行说明。完整背景见 `prd.md`（第 13/14/15 节、**第 16 节 PR4 前置裁决**）；冲突时以 PRD 为准并上报主会话。

## 0. 边界（只做 PR4）

**做**：

1. 目录重命名/移动入口（虚拟目录树右键或工具栏按钮 → 弹窗 → `MoveWebLinkFolder` → 明细 → 重拉并重建目录树/展开面）
2. JSON 导入导出前端分流（桌面原生对话框 / 浏览器标准文件能力）
3. **第 16 节裁决 3（阻塞项）**：前端目录前缀判定统一为大小写不敏感，与后端 `webLinkPathPrefixMatch` 的 `EqualFold` 同语义
4. **第 16 节裁决 4**：`buildWebLinkFolderCountMap` 计数改为按条累加，与文件名无关
5. 配套单测 / E2E / mock

**不做**：

- `WebLinkQuickOpenDialog.vue` 速开弹窗本体与 `Ctrl+Alt+W` 消费（PR5；PR2 已留 `uiStore.webLinkQuickOpenVisible` 置位入口）
- `docs/spec/web-links.md` / README / AGENTS.md（PR6）
- 概览 `OverviewView.vue` / `OverviewSnapshot` / T4 埋点 / 主看板 5 模块
- `CommandPalette.vue`、`model/settings.go`、`SettingsPanel.vue`、`sidebarPanels.js`、`ActivityBar.vue`（PR2 已闭环）
- `service/web_link.go` / `app_web_link.go` / `model/web_link.go`（PR1 已闭环，**除非 PR4 暴露其契约缺陷，须先上报**）
- `main.go` 的 `RPCHiddenMethods`
- **不做目录删除、目录拖拽排序、预建空目录**（PRD 明确不做）

**禁止**：`wails generate module`；`git commit` / `git push`；删除或放宽既有校验；任何 `window.open` / `location.href`（serve 桥豁免除外）；裸 `atob`。

## 1. 必须先读（控制上下文，按需 grep 定位即可，不要整篇读大规范）

- `prd.md` 第 3.3/3.4 节、**第 16 节 8 项裁决**
- `frontend/src/components/WebLinkCachePanel.vue`（PR3 已落盘，本轮在其上增量改）
- `frontend/src/utils/webLink.js`（路径单点，本轮改裁决 3 / 4）
- `frontend/src/components/AiFunctionConfigDialog.vue:425-470`（**桌面文件 IO 完整先例**：`SaveFileDialog` → `SaveFile`；`OpenFileDialog` → `ReadFileBytes` → `decodeBase64Utf8`）
- `frontend/src/utils/base64.js:11` `decodeBase64Utf8`
- `app_preview.go:21-62`（`ReadFileBytes` 返回 `*model.FileBytes`，字段 `base64` / `error`；`SaveFile(path, content, encoding)`；`wailsRuntimeUnavailable` 守卫）
- `frontend/src/transport/index.js:29` `isBrowserChannel()`
- `frontend/src/test/wails-mock-defaults.js`、`frontend/e2e/wails-init.js`（mock 单一数据源）
- 用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`

## 2. 已核实的契约（不要臆造）

| 契约 | 形态 |
|---|---|
| `MoveWebLinkFolder(oldPrefix, newPrefix string)` | → `model.WebLinkFolderMoveResult{Moved int, Skipped []string}` |
| `ExportWebLinksJSON()` | → `string`（`{schemaVersion, exportedAt, links:[全量字段]}`） |
| `ImportWebLinksJSON(text string)` | → `model.WebLinkImportResult{Added int, Skipped []string, Failed []string}` |
| `SaveFileDialog(defaultFilename string, filters []runtime.FileFilter)` | → `string`（取消返回空串）；serve 模式经守卫前置拒绝 |
| `OpenFileDialog(title string, filters []runtime.FileFilter)` | → `string`（取消返回空串）；可能返回数组或单字符串，照先例统一取首个 |
| `ReadFileBytes(filePath string)` | → `*model.FileBytes{Path,Name,Size,Kind,Base64,TooLarge,Error}`，**非 error 返回值**；须先判 `bytes?.error` |
| `SaveFile(filePath, content, encoding string)` | → `error`；`encoding` 传 `'utf-8'`（照 `AiFunctionConfigDialog.vue` 先例） |
| `runtime.FileFilter` JS 形状 | `{ DisplayName: 'JSON 文件', Pattern: '*.json' }`（照先例） |

## 3. 交付清单

### 3.1 `frontend/src/utils/webLink.js`（改）

- **裁决 3（阻塞）**：目录前缀判定统一大小写不敏感。把 `filterWebLinks` 及相关调用改为与后端 `EqualFold` 同语义（可用 `String.prototype.localeCompare` / 统一小写比较，但**必须与后端 `webLinkPathPrefixMatch` 的「恰等或 `prefix/`」边界并存**：先按段边界判定，再忽略大小写；禁裸 `startsWith`）。抽成单点函数（如 `webLinkPathBoundaryMatch`）供目录树筛选、计数、改键前预检共用。补中文单测：`工作/DEV` 与 `工作/dev` 视为同目录、`a` 不误命中 `ab/x`。
- **裁决 4**：`buildWebLinkFolderCountMap` 按条累加、不依赖 `link?.id` 作伪文件名（固定 `FOLDER_LEAF` 常量），补断言「脏 ID 含 `/` 不误计子目录」。

### 3.2 `frontend/src/components/WebLinkCachePanel.vue`（改）

- **目录改键入口**：虚拟目录树右键 / 工具栏按钮 → 轻量 `el-dialog`（或复用现有弹窗风格），两个输入：原路径（选中目录自动带入、可编辑）、新路径；提交调 `MoveWebLinkFolder(oldPrefix, newPrefix)`；成功后展示 `Moved` / `Skipped` 明细（含「N 条因重复被跳过」与改键后记录总数变化——总数由重拉列表得出，按第 13 节裁决 5）；重拉列表、重建目录树与展开面（`syncExpandedKeysFromStore`）。
- **前端防环**：新路径以 `原路径 + '/'` 开头或相等时本地拦截并提示（后端 `rewriteWebLinkPath` 亦有二次校验）；允许新路径为空串（移到根）；路径归一复用 `normalizeWebLinkPathInput`。
- **拒绝目录删除 / 拖拽排序 / 预建空目录**，不新增这些入口。
- **裁决 1（PR5 承接）**：列表侧 `openWebLink` 返回值仍不消费，保持 PR3 现顺序，本轮不动。
- **裁决 2**：`statusFilter` 默认 `'all'` 保持不变。

### 3.3 导入导出前端分流（新增 `frontend/src/utils/webLinkFile.js` 或等价单点）

抽一个含 `exportWebLinks()` / `importWebLinks()` 的单点模块，按 `isBrowserChannel()` 分流：

| 动作 | 桌面模式 | 浏览器访问模式 |
|---|---|---|
| 导出 | `const text = await ExportWebLinksJSON()` → `SaveFileDialog('web_links.json', [{DisplayName:'JSON 文件',Pattern:'*.json'}])` → 取消（空串）直接 return → `SaveFile(path, text, 'utf-8')` | `const blob = new Blob([text], {type:'application/json;charset=utf-8'})` → `URL.createObjectURL(blob)` → 临时 `<a download="web_links.json">` 触发 → `URL.revokeObjectURL` + 移除节点 |
| 导入 | `OpenFileDialog('选择网址备份文件', [{DisplayName:'JSON 文件',Pattern:'*.json'}])` → 取消直接 return → `ReadFileBytes(path)` → 判 `bytes?.error` / `TooLarge` → `decodeBase64Utf8(bytes.base64)` → `ImportWebLinksJSON(text)` | `<input type="file" accept=".json,application/json">` → `FileReader.readAsText(file, 'utf-8')` → `ImportWebLinksJSON(text)` |

- 导入结果展示 `Added` / `Skipped` / `Failed` 明细；整批校验失败由后端 `E_WEB_LINK_IMPORT_INVALID` 经 `handleError` 分流；导入成功后重拉列表 + 重建目录树 + 刷新常用网址区。
- **不删除、不绕过** `app_preview.go:41/55` 的 `wailsRuntimeUnavailable` 守卫：浏览器通道根本不调用这两个对话框方法。
- **禁裸 `atob`**；`decodeBase64Utf8` 必须用 `frontend/src/utils/base64.js` 导出函数。
- 取消语义：对话框返回空串 / 文件选择取消 → 静默 return，不弹错误。

### 3.4 单测 / E2E / mock

- `frontend/src/utils/__tests__/webLink.spec.js`（已存在）：补裁决 3 / 4 的中文单测。
- 新增 `frontend/src/utils/__tests__/webLinkFile.spec.js`（或组件级单测）：`vi.mock` 分流覆盖两条路径——桌面断言 `SaveFileDialog`/`SaveFile`/`OpenFileDialog`/`ReadFileBytes`/`decodeBase64Utf8` 调用链与取消语义、浏览器断言 Blob `<a download>` 与 `FileReader` 分支；`isBrowserChannel` 用 `vi.mock('../../src/transport', ...)` 注入，**不得伪造全局态**（第 16 节裁决 7）。
- `WebLinkCachePanel.spec.js`（已存在）：补目录改键成功 / 防环拦截 / 移到根 / 合并跳过明细 / 重拉重建树；导入导出按钮触发对应单点。
- `frontend/e2e/web-link-cache.spec.js`（已存在）：补目录改键 E2E 与导出 E2E（桌面路径，mock `SaveFileDialog`/`SaveFile`）；**E2E 只测桌面路径**，浏览器路径由单测覆盖。
- `frontend/src/test/wails-mock-defaults.js`：补 `ReadFileBytes` / `SaveFile` / `SaveFileDialog` / `OpenFileDialog` 默认值（若尚未有），照 mock 单一数据源；`frontend/e2e/wails-init.js` 确认通用转发覆盖，缺则补。
- 语义锚用 `data-action` / `data-web-link-id` / `data-favorite-id`，禁 `findAll(...)[n]` 与硬编码 `td.nth(n)`；禁 `waitForTimeout`。

## 4. 构建前置与验证

- Go 命令前确认 `frontend/dist/assets/app.js` 占位存在；`npm run build` 后按 `AGENTS.md §2` 恢复 `index.html` + `app.js` 占位
- **禁止 `wails generate module`**；PR4 不改 Go 契约，`frontend/wailsjs/` 三处零改动
- 验证（**`go test ./...` 与 `npm test` 不得并行**，见 PRD §14.1）：
  - `cd frontend && npm test -- --run`
  - `cd frontend && npm run test:coverage`（前端 ≥70% 硬门禁）
  - `cd frontend && npm run build`
  - E2E 四 spec：`sidebar-shortcuts.spec.js`、`prompt-library.spec.js`、`prompt-library-editor.spec.js`、`web-link-cache.spec.js`
  - `go vet ./...`（PR4 无 Go 改动；若跑全量 `go test ./...` 须单独、不与 npm 并行）
  - 两个静态守护脚本 `--selftest` + 正式检查
- 如实报告失败输出，不得删校验、跳过测试、吞异常

## 5. 返回报告（简体中文）

1. 新增/改动文件清单（含行数量级）
2. 第 16 节 8 项裁决的逐条落地（file:line），尤其裁决 3 的大小写口径与裁决 5 的双通道分流
3. `MoveWebLinkFolder` 前端防环与明细展示实现位置
4. 验证命令真实结果（通过/失败 + 关键输出），E2E 未跑须说明原因
5. 任何与 PRD 不一致或需主会话裁决的新歧义（**不要默默选择解释**）
