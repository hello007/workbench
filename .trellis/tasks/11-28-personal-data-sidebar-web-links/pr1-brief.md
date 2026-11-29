# PR1 实现指令：后端网址数据面与跨层契约

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR1
> 本文件为 PR1 的自包含执行说明。完整背景见同目录 `prd.md`；本文件与 PRD 冲突时以 **PRD 为准**并立即上报主会话。

## 0. 边界（只做 PR1）

**只做后端数据面与跨层契约**。不做 PR2–PR6：面板改名/id 迁移、前端组件、快捷键、导入导出前端分流、文档沉淀。不碰概览相关任何代码。不执行 git commit / git push。

## 1. 必须先读

- 本目录 `prd.md`：第 3.2（记录与打开行为）、3.3（多层级目录）、3.4（批量录入/导入导出）、第 6 节（技术方案）、第 7 节（ADR，尤其决策 12）
- 本目录 `research/repo-current-state.md`：`service/prompt.go` 模板、`app_services.go` 两处装配、wailsjs 三处同步、`shortcutOpenOverview` 漂移证据
- 本目录 `research/tree-organization-patterns.md`：路径前缀边界口径与可复用单点
- `service/prompt.go`、`model/prompt.go`、`app_prompt.go`、`model/temp_todo.go`、`service/temp_todo.go`、`app_services.go`（照风格写，不要臆造字段形状）
- 用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`：简洁优先、精准修改、目标驱动、不假设

## 2. 重要裁决（不要走错）

1. **wailsjs 手同步**：`docs/agent-resources/conventions/coding-api-contracts.md:12` 写「禁止手改 `frontend/wailsjs/`」，与项目 `AGENTS.md` 关键规则冲突。按 `AGENTS.md`「体系分工」优先级（关键规则 + `docs/spec/` > 通用规范），本任务**必须手动同步 `App.js` / `App.d.ts` / `models.ts` 三处**；`docs/spec/overview-open-tracking.md:31` 明确**禁止运行 `wails generate module`**（会覆盖手补的 models.ts 别名）。当前 `frontend/wailsjs/` 已存在，直接改。
2. **浏览器通道全量开放**（决策 12）：网址 App 方法**不得加入** `main.go` 的 `RPCHiddenMethods`；也不要改动该清单现有项。缓解措施必须实现：**URL 落盘前**执行 http(s) allowlist，拒绝 `javascript:` / `file:` / `vscode:` 等协议入库；前端出口守卫由 PR5 实现。
3. **Go 侧导入导出只做文本进/出**，不弹文件对话框、不感知通道；前端文件 IO 分流是 PR4 范围。
4. 不删除、不绕过任何既有安全检查（含 `app_preview.go` 的 `wailsRuntimeUnavailable` 守卫，本次不触碰）。

## 3. 交付清单

### 3.1 `model/web_link.go`（新建）

导出 struct `WebLink`，字段至少：`ID / Title / URL / Path / Tags []string / Note / Source / CreatedAt / UpdatedAt / LastOpenedAt / OpenCount / Read / Archived / Pinned`。

- JSON tag 风格照 `model/prompt.go` / `model/temp_todo.go`（**先读再定，不要臆造**）
- 时间戳用 Unix 毫秒 `int64`（照 Prompt）；`OpenCount` 用 `int`；布尔用 `bool`；`Tags` 用 `[]string`；`Source` 用 `string` 枚举 `manual` / `clipboard` / `import`（为后续自动采集留扩展点）
- 按需新增最小辅助结构：`WebLinkDraft`（新增/编辑入参）、`WebLinkImportResult`（新增数 + 跳过重复明细 + 失败明细）、`WebLinkFolderMoveResult`（改键结果）。**不为一次性场景造多余抽象**

### 3.2 `service/web_link.go`（新建）

照 `service/prompt.go` 全套范式：

- 顶层对象 JSON `data/web_links.json`，结构 `{"schemaVersion":1,"links":[...]}`
- 惰性加载 + `sync.Mutex`；`List()` 返回副本
- 三条写路径落盘失败**回滚内存态**
- `loadLocked()` 损坏走 `util.BackupCorruptFile` + `slog.Warn` 降级空列表
- `saveLocked()` 走 `util.SaveJSON`；**禁新增 `os.WriteFile` 直写与自建 temp+rename**
- 构造纯 new（可注入 `now` 便于测试，照 PromptService）

**Go 侧三个单点函数**（命名可自定，必须单点、可测、被所有相关入口共用）：

| 单点 | 职责 | 消费入口 |
|---|---|---|
| `normalizeWebLinkURL` | RFC 3986 §6.2.2/§6.2.3 归一化（大小写、百分号编码、点段、默认端口、空路径）+ http(s) allowlist | 新增 / 编辑 / 批量导入 / 文件导入 / 目录改键去重 |
| `mergeWebLinks(existing, incoming)` | 按归一化 URL 去重，重复项**跳过并计入明细**（保留既有记录，不覆盖） | 文件导入 / 目录合并 / 剪贴板批量导入 |
| `rewriteWebLinkPath(links, oldPrefix, newPrefix)` | 按「恰等或 `prefix/`」边界批量改写后代 `Path` | 目录重命名 / 移动 |

`rewriteWebLinkPath` 细则：禁裸 `startsWith`（防 `a` 误命中 `ab/x`）；禁止移入自身子树；允许 `newPrefix=''`（移到根）；目标已存在时**允许合并**，归一化 URL 重复时保留目标侧、跳过源侧并给明细；一次性构造全量新列表后原子写、失败回滚、无半态。路径归一：`\`→`/`、Trim `/`、拒绝 NUL / `%` / `_` 等破坏前缀匹配的字符。参考 `service/assets_db.go:883-910`（`stripDirPathPrefix`/`migratedRelPath`）与 `:826-880`（`replaceFilePaths`）的语义，但**本项目是扁平 JSON，不得照搬 SQLite 事务**。

**服务方法需覆盖的能力**（方法名可微调，但必须与 wailsjs 三处逐字一致）：

- 列表、新增、编辑、删除
- 记录打开：仅更新 `LastOpenedAt` 与 `OpenCount++`，**不自动删除、不自动归档**
- 标记已读 / 归档 / 固定（可并入 Update，但后端时间戳不得由前端伪造）
- 剪贴板批量新增（每行一条，可携带标题/标签/路径）
- 目录重命名 / 移动
- 常用网址聚合：固定置顶 + 不足 **8** 条按 `OpenCount` 降序 → `LastOpenedAt` 降序 → `CreatedAt` 降序 → `ID` 升序补足；已归档链接不参与自动补足，固定项即使归档仍显示；**单点函数**，供本期面板与后续概览入口共用
- 导出 JSON 文本 / 导入 JSON 文本

**导入导出契约**：

- `ExportWebLinksJSON() (string, error)` / `ImportWebLinksJSON(text string) (WebLinkImportResult, error)`
- 格式 `{schemaVersion, exportedAt, links:[全量字段]}`
- 导入**整批校验**（http(s)、路径归一、标签归一、字段类型、`schemaVersion` 兼容）→ 按归一化 URL 去重 → 重复跳过并计明细 → 其余追加 → **一次性原子落盘、失败无半态**
- 导出文件再次导入等价空操作；不做整批覆盖 / 整批替换

### 3.3 `app_web_link.go`（新建）

按 `app_prompt.go` 风格一一委托 `WebLinkService`。日志用 `log/slog`（禁 `println`）。错误优先复用既有 `model.AppError` 错误码；**若确需新增，必须三处同步**：`model/app_error.go` + `frontend/src/utils/error.js` 的 `ErrorCode` / `WARNING_CODES` + 前端消费点（照 `docs/spec/logging-and-errors.md`）。不要凭空造大量错误码。

### 3.4 `app_services.go` 两处装配

加 `AppServices` 字段 + `NewAppServices` 构造行（`filepath.Join(dataDir, "web_links.json")`），构造纯 new，生命周期副作用留 startup/shutdown。照 `docs/spec/app-services-assembly.md`。

### 3.5 `frontend/wailsjs/` 三处手同步

- `frontend/wailsjs/go/main/App.js`：新增 `export function Xxx(...) { return window['go']['main']['App']['Xxx'](...) }`
- `frontend/wailsjs/go/main/App.d.ts`：新增签名
- `frontend/wailsjs/go/models.ts`：新增 `export class WebLink` 及辅助类（含构造赋值）
- **禁止运行 `wails generate module`**；注意 `docs/spec/cross-layer-contracts.md` 的具名 string 类型别名规则（本次若未用 `type X string` 则无需补）

### 3.6 `service/web_link_test.go`（新建）

覆盖：

- 增删改查与持久化重载、损坏文件留底降级、落盘失败回滚内存态
- URL 归一化去重（含 `http://EXAMPLE.com`、`http://example.com:80/`、点段等 RFC 3986 等价形态）、非 http(s) 拒绝
- 标签归一（照 `service/temp_todo.go:465-467`）
- 打开仅更新两个字段，不删不归档
- 常用网址口径：固定置顶 + 补足 8 条 + 归档排除 + 稳定键链
- 目录改键边界：`a` 不误命中 `ab/x`、禁止移入自身子树、允许移到根、目标合并去重明细
- 导入整批校验 + 跳过重复 + 导出再导入等价空操作
- **测试数据含中文**，避免编码盲区

跨包共用测试辅助入 `util/testutil`（`docs/spec/perf-baseline.md §17`），禁在 `_test.go` 重复定义临时仓库辅助；辅助参数用 `testing.TB`。

## 4. 构建前置与验证

- 当前 `frontend/wailsjs/` 与 `frontend/dist/index.html` 已存在，**`frontend/dist/assets/app.js` 缺失**；任何 `go build` / `go vet` / `go test` 之前按 `AGENTS.md §2` 补占位：
  ```bash
  mkdir -p frontend/dist/assets && echo '/* placeholder */' > frontend/dist/assets/app.js
  ```
  **不要跑 `wails generate module`**。
- 目标命令（仓根）：`go vet ./...`、`go test ./...`、`go test ./service/ -run TestWebLink -v`（若实际测试名不同，用真实名称）
- 若测试失败，**如实报告失败输出**，不得删校验、跳过测试、吞异常

## 5. 禁止清单

- 不改动 `OverviewView.vue` / `OverviewSnapshot` / `service/overview.go` / T4 埋点逻辑 / 主看板 5 模块
- 不改动 `CommandPalette.vue`
- 不改动 `model/settings.go` / `SettingsPanel.vue` / `Home.vue` / `sidebarPanels.js` / `ActivityBar.vue`（PR2 范围）
- 不新增任何前端业务组件或前端业务代码（PR3–PR5 范围）
- 不写 `docs/spec/web-links.md`、不改 README / AGENTS.md（PR6 范围）
- 不执行 `wails generate module`、不执行 git commit / git push
- 不引入新外部依赖、不使用 SQLite、不做网页抓取或任何出站请求
- 不加入 `RPCHiddenMethods`

## 6. 返回报告（简体中文）

1. 改动/新增文件清单（含行数量级）
2. App 方法签名清单（含入参/返回）
3. Go 侧三个单点函数的具体函数名与所在文件
4. 三条验证命令的**真实结果**（通过/失败 + 关键输出）
5. 任何与 PRD 不一致之处、或你认为需要主会话裁决的歧义（**不要默默选择解释**）
