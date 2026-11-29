# 仓库现状调研汇总（个人数据侧边栏 / 网页地址缓存）

> 调研日期：2026-11-28；方式：CodeGraph context/explore/trace + 定点 Grep/Read；**只读**，未修改业务代码。
> 对应任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`。

## 1. 侧边栏与提示词面板

| 关注点 | 位置 | 结论 |
|---|---|---|
| 面板真相源 | `frontend/src/store/sidebarPanels.js:10-26` | 11 项；第 10 项 `id:'prompts', label:'提示词'`（`:22`），第 11 项 `overview`（`:24-25`） |
| 派生消费 | `sidebarPanels.js:29`、`settings.js:47-60`、`useSessionState.js:21,28` | 默认顺序、`normalizeSidebarOrder`、`VALID_PANELS` 均从 `SIDEBAR_PANELS` 派生 |
| 四处同改 | `sidebarPanels.js:22`、`ActivityBar.vue:458`、`Home.vue:101`、`SettingsPanel.vue:1511/1522` | 改 label / 图标 / 容器 / 快捷键展示名；`Home.vue:589-597` 快捷键分支目标可保持 `'prompts'` |
| 图标守护 | `scripts/check-sidebar-panel-icons.mjs:446` | `panelIconMap` 与 `SIDEBAR_PANELS` 双向比对，漏加/残留直接失败 |
| E2E 守护 | `scripts/check-e2e-sidebar-panels.mjs:101` | 拦 E2E 未从 `sidebarPanels` 派生顺序/数量 |
| 硬编码断言 | `ActivityBar.spec.js:293`、`SettingsPanel.spec.js:810,838`、`Home.spec.js:1609`、`e2e/prompt-library.spec.js:87` | 改 label 必挂，须同步 |
| 签页模式（推荐） | `SettingsPanel.vue:754-762` + `:18-27` | `tabs` / `activeTab` + `v-show`，保状态、零 EP 依赖；`ContentPanel.vue:61-113` 的 `el-tabs lazy` 为备选 |
| 会话快照 | `ui.js:32-33`、`useSessionState.js:41-58,71-117`、`model/session.go` / `app_session.go` / `models.ts` | 签页状态跨会话须四处同步 |
| 提示词组件 | `PromptLibraryPanel.vue:1-9,163-166,213-237,301-360,401` | `.prompt-panel` / `data-action` 语义锚为 E2E 依赖，**不宜重命名**；`onMounted(load)` 常驻挂载即拉 `ListPrompts` |
| 提示词数据面 | `model/prompt.go:8-16`、`service/prompt.go:30-32,60,81,121,155,185-236`、`app_prompt.go:6-23`、`app_services.go:117-120,301-302` | 顶层对象 JSON、惰性加载、Mutex、损坏留底、写路径回滚、`util.SaveJSON`、两处装配 |
| 双通道调用 | `wailsjs/go/main/App.js:761-762` → `window.go.main.App` → `app_prompt.go`；浏览器侧 `transport/rpc.js:46` → `server/rpc.go:188-194` 反射 | 同一 App 方法；`RPCHiddenMethods`（`main.go:262`）当前不含 Prompt 四方法 |
| 错误链 | `model/app_error.go:145-150` → `main.go:275-284` → `utils/error.js:60-63,207` | `E_PROMPT_NOT_FOUND` 触发前端 `load()` 收敛 |

### 关键决策建议

* **仅改 `label`，保留 `id: 'prompts'`**。改 id 会触发三重兼容回退：`normalizeSidebarOrder` 把老 `prompts` 当未知项剔除并追加末尾（用户自定义顺序被改）；`VALID_PANELS` 使老 `data/session.json` 的 `activePanel='prompts'` 静默回退 `directory`；E2E `openPanel(page,'prompts')` 与单测断言失效。
* 新建 `PersonalDataPanel.vue` 容器 + `WebLinkCachePanel.vue` 签页；`PromptLibraryPanel.vue` 保留为子组件。
* 双签页常驻 `v-show` 挂载会新增启动期 RPC，须同步 `frontend/src/test/wails-mock-defaults.js:598-605` 默认值。

### 既有缺陷（须顺带修）

`settings.js:608` 写 `settings.shortcutOpenOverview`，但 `model/settings.go` 无 `ShortcutOpenOverview` 字段、`models.ts` 的 `AppSettings` 亦无该属性 → Go 反序列化静默忽略未知键，**「打开概览面板」自定义快捷键重启即丢失**。`service/settings_test.go:101-124` 仅覆盖 `ShortcutOpenPromptLibrary` 往返。新增网址速开键须补：Go 字段 + `models.ts` 属性/构造赋值 + 往返断言。

## 2. 看板 / 概览

| 关注点 | 位置 | 结论 |
|---|---|---|
| 概览视图 | `OverviewView.vue:1-53,97-113,132-154` | 3 域 5 卡；`v-if="snapshot"` 门控；`requestSeq` 丢弃并发旧响应；埋点 watch 承担「消费即清」 |
| 快照契约 | `model/overview.go:9-22`、`service/overview.go:26-41,67-111` | 5 分钟 TTL；三域 = Repos/AI/Todos；**无网址字段** |
| 模块上限 | `docs/spec/dashboard-metrics.md:30,61-63` | 主看板模块数上限 5；新增第 6 个须回写文档并说明淘汰哪个 |
| T4 冻结 | `.trellis/tasks/11-24-dashboard-t4-go-no-go-gate/prd.md:62,71,98,125` | `2026-11-30 ~ 12-13` 不改动概览面板功能与埋点逻辑 |
| 备选落点 | `DashboardView.vue:6-12`、`OverviewView.vue:5-11` header-actions | 避开 5 卡上限与埋点 watch 的优先落点 |
| 卡片壳 | `OverviewCardShell.vue:1-56` | 数值型、`min-height:132px`，**不适合网址列表** |

## 3. 快捷键与命令面板

| 关注点 | 位置 | 结论 |
|---|---|---|
| 唯一监听 | `Home.vue:850,854,564-649` | `document` 级 keydown，仅 Home 挂载期有效；**非 OS 级全局热键** |
| 焦点守卫 | `Home.vue:545-562` | `isEditableTarget` / `isTerminalFocused` / `isAnyOverlayOpen`；`:566/:573` 两条分支无守卫 |
| 定义与匹配 | `settings.js:10-24,68-72,80-82,88-149` | 7 个可自定义键；`Alt+1..9` 固定保留；`matchShortcut` **不比较 metaKey** |
| 加载/保存/冲突 | `settings.js:563-586,600-610,626-644` | `GetSettings` 合并写；`checkConflict` 先拒保留键 |
| 录制 | `SettingsPanel.vue:1505-1524,1526-1570,1596-1644` | 8 处同改（新增第 8 条键） |
| Go 契约 | `model/settings.go:462-468` | json key 须与前端逐字一致，否则 `SaveSettings` 静默丢弃 |
| 命令面板 | `CommandPalette.vue:1-29,33-118,361-399`、`useCommandPalette.js:32-39` | 文件/目录/内容/收藏已实现；`>` command 模式**空壳**，无命令注册表 |
| T10 状态 | `.trellis/tasks/11-24-dashboard-t10-command-palette-glance/prd.md` | 仅 PRD、planning、被 T4 门槛阻塞，**不可作为依赖** |

### 键位约束

* 已占：`Alt+1..9`、`F5`、`Ctrl+C/X/V`、`Ctrl+P`、`` Ctrl+` ``、`F2`、`Delete`、`Ctrl+Alt+N`。
* `Ctrl+O` 在 serve 模式会被 Chrome/Edge 吞掉（`Ctrl+Shift+N` 已有同类教训，`settings.js:15-17`）。
* 建议：新增键**默认空**（不占键），由用户在设置页录制；不与 T10 合并。

## 4. 外链出口与持久化

| 关注点 | 位置 | 结论 |
|---|---|---|
| 唯一出口 | `frontend/wailsjs/runtime/runtime.js:180-182` | `BrowserOpenURL` 是 Wails v2 内建 API，**Go 侧零实现** |
| 现成模板 | `useTerminal.js:179-184` `openUrlInBrowser` | 内置 `/^https?:\/\//i` 守卫 → `BrowserOpenURL`，最贴近网址速开 |
| serve 桥 | `transport/events.js:390-400` | 直接 `window.open` 且**无协议校验**；属出口实现豁免，但前端出口必须自行校验 |
| 已知例外 | `CommandPalette.vue:314`、`docs/spec/url-opening.md:17` | `vscode://` 深链未收口，复制命令面板代码时勿误带入 |
| 规范 | `AGENTS.md:219`、`docs/spec/url-opening.md:10-17` | 禁 `window.open` / `location.href`；新增消费点须过回归 grep |
| 原子写 | `util/json.go:19-67`、`util/backup.go:23-26` | `SaveJSON` + `BackupCorruptFile`；`AGENTS.md:164` |
| 同类 service | `service/prompt.go`、`service/temp_todo.go`、`service/asset_saved_search.go`、`service/asset_cart_service.go` | 顶层对象 JSON + Mutex + 损坏降级 + 回滚 + 原子写 |
| 多标签同构 | `model/temp_todo.go:8-16` | `Tags []string` |
| 设置段两单点 | `model/settings.go:504-516,528-` | `EnsureAllDefaults()` / `PrivateCopy()` |
| wailsjs 手同步 | `App.js` / `App.d.ts` / `models.ts` | `docs/spec/overview-open-tracking.md:31` **禁跑 `wails generate module`** |

## 5. 风险清单（按优先级）

1. T4 观察期冻结概览面板功能与埋点（11-30 ~ 12-13），常用网址不能计入第 6 个指标模块，不扩展 `OverviewSnapshot`。
2. 隐私数据面：`server/rpc.go:188-194` 反射默认开放任意导出方法；`RPCHiddenMethods`（`main.go:262`）须对「写入/查询/打开」分别裁定。
3. URL 协议校验 100% 在前端；`javascript:` / `file:` 落盘会在 serve 桥直通 `window.open`。
4. 快捷键新增是 8 处同改 + Go 字段 + 往返断言；漏 `model/settings.go` 字段会静默丢失（已有 `shortcutOpenOverview` 事故）。
5. 改面板 id 触发会话快照 / 侧边栏顺序 / E2E 三重兼容回退；仅改 label 可规避。
6. 改名 label 必挂 4 处硬编码单测/E2E 断言；`check-sidebar-panel-icons.mjs` / `check-e2e-sidebar-panels.mjs` 两步门禁须跑。
7. 双签页常驻挂载新增启动期 RPC，须同步 `wails-mock-defaults.js` 默认值。
8. 新增 service 须 `app_services.go` 两处装配；若带事件还须 `web_serve.go` `applySink` 补 `SetEventSink`。
9. 文档同步面：`README.md:227`、`docs/spec/prompt-library.md:3,82-95`、`docs/spec/README.md:67`、`AGENTS.md:226`。

## 6. 给设计阶段的落地面（供 PRD 决策）

* **数据面**：新建 `model/web_link.go` + `service/web_link.go`（照 `service/prompt.go`），`data/web_links.json` 顶层 `{"links":[...]}`；字段建议 `ID/Title/URL/Tags []string/Source/CreatedAt/UpdatedAt/LastOpenedAt/OpenCount/Archived`（最终以 PRD 口径为准）；`app_web_link.go` 绑定 + `app_services.go` 两处装配 + wailsjs 三处手同步。
* **出口**：抽单点 `openWebLink(url)`，内置 http(s) 守卫 → `BrowserOpenURL`；双通道各一条单测，stub 范式见 `GitInfo.spec.js:20-22`。
* **看板**：常用网址走独立 IPC，定位为 header-actions 下拉或非指标型链接区，避开 `v-if="snapshot"` 与埋点 watch。
* **快捷键**：新增第 8 条自定义键，默认空；`Home.vue` 分支加全焦点守卫。
* **速开**：新建轻量 `el-dialog`，键盘导航照 `CommandPalette.vue:331-399`（`searchVersion` 守卫照 `useCommandPalette.js:24,141,165`）；不复用 `>` command 空壳、不依赖 T10。
