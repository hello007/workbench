# 个人数据侧边栏改造：提示词与网页地址缓存双签页

> 任务目录：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜状态：planning / brainstorm 收口｜最后更新：2026-11-28

## 目录

1. [摘要](#1-摘要)
2. [目标](#2-目标)
3. [需求](#3-需求)
4. [验收标准](#4-验收标准)
5. [完成标准](#5-完成标准)
6. [技术方案](#6-技术方案)
7. [决策记录（ADR-lite）](#7-决策记录adr-lite)
8. [明确不做](#8-明确不做)
9. [实现计划（PR 划分）](#9-实现计划pr-划分)
10. [技术备注与已核验事实](#10-技术备注与已核验事实)
11. [调研产物](#11-调研产物)
12. [总结](#12-总结)

---

## 1. 摘要

**结论前置**：将「提示词」一级侧边栏改造为「个人数据」（`id: personal-data`），内部保留「提示词」签页并新增「网页地址缓存」签页；以本地 JSON 持久化收纳散落在浏览器中的网址，支持多层级虚拟目录、多标签、检索、批量导入、目录改键、导入导出、已读/归档、常用网址与 `Ctrl+Alt+W` 速开弹窗。本期**不改动概览面板**，概览入口待 T4 观察期解锁后另立 PR。

**12 项产品决策已全部由用户确认**（详见第 7 节）。其中三项需重点提示：面板 id 变更必须实现老配置迁移；常用网址分期交付；浏览器通道**全量开放**网址数据面（与父任务的隐私约定存在差异，已在 ADR 记录并给出不降低既有检查的缓解方案）。

---

## 2. 目标

将现有「提示词」侧边栏升级为语义更清晰的个人数据入口：一级面板改为「个人数据」，「提示词」降级为内部签页，同时新增「网页地址缓存」签页，用于临时保存浏览器打开但尚未查看的网址，支持检索、标签、多层级目录、系统浏览器打开、常用网址展示与全局快捷键速开，解决「几十个网页散落在浏览器中、关闭后想不起、查找不便」的痛点。

---

## 3. 需求

### 3.1 一级面板与迁移

* 将一级侧边栏调整为 **「个人数据」**（`label: '个人数据'`、`id: 'personal-data'`、图标同步更换），四处同改通过静态守护。
* **面板 id 迁移（必须）**：
  * `settings.js:47-60` `normalizeSidebarOrder` 增加老 id `prompts → personal-data` 的**原位别名映射**（保留用户自定义顺序，不得剔除后追加末尾）；
  * `useSessionState.js:71-117` 恢复时把老 `activePanel='prompts'` 映射为 `personal-data`，避免静默回退 `directory`；
  * `shortcutOpenPromptLibrary` 的 **json key 保持不变**（仅展示文案改为「打开个人数据面板」），避免老快捷键设置被 Go 静默丢弃；新增 `shortcutOpenWebLinks` 独立字段；
  * `ActivityBar.vue:458` `panelIconMap` 键名同步改为 `personal-data`，残留 `prompts` 键由 `check-sidebar-panel-icons.mjs:446` 拦截；
  * `Home.vue:101` v-show、`Home.vue:589-597` 快捷键分支目标、`SettingsPanel.vue:1511/1522/354`、E2E `openPanel(page,'prompts')` 及 4 处硬编码单测断言同步改为新 id/新名称。
* 修复既有 `shortcutOpenOverview` 前后端契约漂移，并作为新增快捷键字段的回归基线。
* 在新入口内提供两个内部签页：「提示词」与「网页地址缓存」；`PromptLibraryPanel.vue` 保留为子组件，其 `.prompt-panel`、`data-action` 全套语义锚不改动。

### 3.2 网址记录与打开行为

* 支持单条新增、编辑、删除、多标签记录、搜索/过滤，以及通过本地系统浏览器打开对应网址。
* **打开后保留记录，不自动删除、不自动归档**：打开动作仅更新 `LastOpenedAt` 与 `OpenCount`；由用户手动标记「已读 / 归档」，列表支持「未读 / 全部 / 归档」筛选。
* 数据模型至少包含：`ID / Title / URL / Path / Tags []string / Note / Source / CreatedAt / UpdatedAt / LastOpenedAt / OpenCount / Read / Archived / Pinned`；标签归一去重照 `service/temp_todo.go:465-467`，URL 去重前须按 RFC 3986 §6.2.2/§6.2.3 做归一化。
* 数据落盘走 `util.SaveJSON` 原子写，损坏留底走 `util.BackupCorruptFile`，落盘失败回滚内存态；`source` 字段为后续自动采集预留扩展点，本任务不实现自动采集。
* 外链打开抽单点出口函数，内置 `/^https?:\/\//i` 前置校验后调 `BrowserOpenURL`；**URL 落盘前同样执行 http(s) allowlist 校验**，避免非 http(s) 协议进入列表。

### 3.3 多层级虚拟目录

* 每条链接一个 `Path`（相对根、`/` 分段、正斜杠、`''` = 根）；目录节点不落库，由路径集合在前端派生虚拟目录树，固定虚拟根「全部网址」。目录与标签正交，互不干扰。
* 目录树与计数复用 `frontend/src/utils/branchFileTree.js:27-54` 的 `buildTree` / `frontend/src/utils/assetFolder.js:29-44` 的 `buildFolderCountMap`；选中与筛选复用 `folderPrefixMatch`（`assetFolder.js:16-19`）的「恰等或 `prefix/`」边界口径，禁裸 `startsWith`。
* 展开面复用 `FolderTree.vue:274-312` 的 `syncExpandedKeysFromStore`（可达展开面过滤）+ `onNodeCollapse` 须 `nextTick`，规避 EP 2.14.5 `default-expanded-keys` 回放缺陷。
* **目录重命名/移动**：按「恰等或 `prefix/`」边界批量改写全部后代链接 `Path`；禁止移入自身子树（前端 `FolderTree.vue:499-525` 拦截 + 后端二次校验）；允许移到根 `''`；目标已存在时**允许合并**，归一化 URL 重复时**保留目标侧原记录、跳过源侧并给出明细**（与导入共用去重单点）；改键后重建目录树与展开面；一次性构造全量新列表后原子整文件写，落盘失败回滚内存态，不得逐条写。
* 路径前缀改键口径照 `service/assets_db.go:883-910` 的 `stripDirPathPrefix` / `migratedRelPath`（`EqualFold` + 目录边界、新前缀为空时剥 `/`）与 `service/assets_db.go:826-880` 的 `replaceFilePaths`（`RowsAffected==0` 防虚报）。

### 3.4 批量录入、导入导出

* 支持剪贴板批量导入网址（每行一条，可携带标题 / 标签 / 路径）；路径写入前统一归一（`\`→`/`、Trim `/`、拒绝 NUL / `%` / `_` 等破坏前缀匹配的字符）；重复 URL 与非 http(s) 输入给出可理解明细，失败不影响已成功条目。
* **项目自有 JSON 全量备份**：`{schemaVersion, exportedAt, links:[全量字段]}`。导入**整批校验**（http(s)、路径归一、标签归一、字段类型、`schemaVersion` 兼容），按归一化 URL 与现有记录比对，**重复项跳过并计入明细**，其余追加；一次性 `util.SaveJSON` 原子落盘，失败回滚无半态；导出文件再次导入等价空操作。不做整批覆盖或整批替换。
* **Go 侧提供文本进/文本出两个方法**（`ExportWebLinksJSON` / `ImportWebLinksJSON`），文件选择由前端按通道分流：
  * 桌面模式：`SaveFileDialog` + `SaveFile` / `OpenFileDialog` + `ReadFileBytes`；
  * 浏览器访问模式：`<a download>` Blob 下载 / `<input type="file">` + FileReader；
  * **不删除、不绕过** `app_preview.go:53` 的 `wailsRuntimeUnavailable` 守卫，浏览器通道改用前端标准文件能力实现等价功能。
  * 前端还原 `ReadFileBytes` 返回的 base64 文本须用 `utils/base64.js` 的 `decodeBase64Utf8`，禁裸 `atob`。

### 3.5 常用网址（分期）

* 口径：勾选 `Pinned` 的链接固定置顶；固定项不足 **8 条**时按 `OpenCount` 降序 → `LastOpenedAt` 降序 → `CreatedAt` 降序 → `ID` 升序补足；已归档链接不参与自动补足（固定项即使归档仍显示）；口径实现为**单点函数**，本期面板内常用网址区与后续概览入口共用。
* **本期落点**：仅在「个人数据」面板内提供常用网址区，点击经唯一外链出口打开。
* **概览 header-actions 入口作为独立 PR，待 `2026-12-14 09:07` T4 判定解锁后合入**；本期不修改 `OverviewView.vue`、`GetOverviewSnapshot`、`OverviewSnapshot` 与 `OverviewView.vue:136-154` 埋点 watch，不触碰主看板 5 模块上限。

### 3.6 快捷键与速开弹窗

* 默认 **`Ctrl+Alt+W`**，可录制修改；应用内 `document` keydown + 设置页录制 + `checkConflict` 机制；输入框 / 终端 / 弹窗聚焦时放行，不抢占保留键；新增设置字段须同步 `model/settings.go`、`models.ts` 与 Save→Get→磁盘 JSON 往返断言。
* 搜索范围覆盖标签 / 标题 / 网址 / 路径 / 备注；键盘上下选择、回车经外链出口打开、Esc 关闭。
* **新建独立轻量弹窗** `WebLinkQuickOpenDialog.vue`（`el-dialog` + 单输入框 + 结果列表），只消费网址数据；键盘导航与结果代次守卫照 `CommandPalette.vue:331-399`；**不修改 `CommandPalette.vue`、不依赖 T10**；复制其代码时须避开 `CommandPalette.vue:314` 的 `window.open('vscode://...')` 已知例外。

### 3.7 双通道与契约

* **浏览器通道全量开放**网址数据面：网址 App 方法**不加入** `RPCHiddenMethods`，`isBrowserChannel()` 不隐藏入口；桌面与浏览器访问模式的查询、写入、打开行为一致。
* 不降低既有检查：`transport/events.js:396` 的 serve 桥保持原样（属出口实现豁免），所有打开消费点统一走带 http(s) 守卫的单点出口；`frontend/wailsjs/` 三处手同步，禁跑 `wails generate module`。

---

## 4. 验收标准

| # | 验收项 |
|---|---|
| 1 | 一级入口「个人数据」/ `personal-data` 四处同改通过静态守护；提示词原有功能与 E2E 语义锚不回归 |
| 2 | 老配置无缝升级：含 `prompts` 的 `sidebarOrder` 原位映射且顺序不变；老 `session.json` 的 `activePanel='prompts'` 恢复为 `personal-data` 而非 `directory`；老 `shortcutOpenPromptLibrary` 值不丢失；无残留 `prompts` 图标键 |
| 3 | `shortcutOpenOverview` 与 `shortcutOpenWebLinks` 均通过 Save→Get→磁盘 JSON 键名往返断言，重启后不丢失 |
| 4 | 两个内部签页可切换，签页状态符合会话快照规范；启动期新增 RPC 已补 `wails-mock-defaults.js` 默认值 |
| 5 | 网址记录可完成增删改查、按标题 / 网址 / 标签 / 路径 / 备注搜索过滤 |
| 6 | 打开后记录仍保留，仅 `LastOpenedAt` / `OpenCount` 更新；手动已读/归档与「未读 / 全部 / 归档」筛选生效 |
| 7 | 剪贴板批量导入可一次导入多条；重复 URL、非 http(s) 输入与非法路径按约定处理并给出明细，失败不影响已成功条目 |
| 8 | 打开动作经唯一外链出口，非 http(s) 输入在出口内被拒；桌面模式与浏览器访问模式行为一致 |
| 9 | 本期「个人数据」面板内显示常用网址：固定置顶 + 补足 8 条按 `OpenCount → LastOpenedAt → CreatedAt → ID`，归档不参与自动补足；口径为单点函数且可测试 |
| 10 | 本期零改动概览面板；概览入口登记为 T4 解锁后的独立 PR，并在交付说明中标注待办 |
| 11 | 网址可按多层级虚拟目录组织、浏览与过滤；`'a'` 不误命中 `'ab/x'`；目录与标签互不干扰 |
| 12 | 目录名写入前归一；空目录不可见且不提供预建入口；展开/收起后 `expandedKeys` 与 `store.nodesMap` 一致 |
| 13 | 目录重命名/移动按边界口径改写全部后代 `Path`；禁止移入自身子树、允许移到根；目标已存在时合并，重复 URL 保留目标侧、跳过源侧并给出明细；一次性原子写、失败无半态 |
| 14 | 导入导出覆盖全量字段；整批校验后一次性原子落盘、失败无半态；导出文件再次导入等价空操作；桌面与浏览器通道各有可用入口 |
| 15 | `Ctrl+Alt+W` 唤起独立速开弹窗；输入即过滤、上下键选择、回车打开、Esc 关闭；`CommandPalette.vue` 零改动；新增组件中 `window.open` / `location.href` 零命中 |
| 16 | 自定义快捷键可录制修改且重启后不丢失；输入框 / 终端 / 弹窗聚焦时不抢占，与保留键冲突被 `checkConflict` 拒绝 |
| 17 | 新增/修改的 Go 契约与 `frontend/wailsjs/` 三处同步；相关单测 / E2E 通过 |
| 18 | README / 相关规范按需更新；新增深度契约写入 `docs/spec/`，钩子级规则追加到 `AGENTS.md` 关键规则清单 |

---

## 5. 完成标准

* 需求、边界、技术决策在 PRD 中闭环，Open Questions 清零。
* 单元测试与必要的组件 / E2E 测试覆盖核心路径；前端覆盖率 ≥70%，后端分层覆盖率门禁通过。
* `go vet ./...`、`go test ./...`、`npm run build`、`npm test`、E2E 相关门禁通过。
* 跨层契约、设置段、面板四处同改、外链出口、`data/` 原子写等项目关键规则无违规；**不删除、不绕过任何既有安全检查**。
* 文档更新：README 按需确认；新增深度契约写入 `docs/spec/`；在交付说明中标注「浏览器通道全量开放」与父任务隐私约定的差异，供父任务复核。
* 不主动提交、不主动推送；完成后停止并报告。

---

## 6. 技术方案

### 6.1 分层与数据面

```text
Vue 组件（PersonalDataPanel / WebLinkCachePanel / WebLinkQuickOpenDialog）
   ↓ wailsjs 绑定（桌面）/ WS+HTTP RPC（serve）
Go App 方法（app_web_link.go）→ WebLinkService（service/web_link.go）
   ↓ util.LoadJSON / util.SaveJSON
data/web_links.json（顶层对象 {"schemaVersion":1,"links":[...]}）
```

* `WebLinkService` 照 `service/prompt.go` 全套：顶层对象 JSON、惰性加载、`sync.Mutex`、`List` 返回副本、`Add/Update/Delete` 三条写路径落盘失败回滚、`loadLocked` 损坏走 `util.BackupCorruptFile` 降级空列表、`saveLocked` 走 `util.SaveJSON`。
* `app_services.go` 两处装配（字段 + `NewAppServices` 构造行）；构造纯 new，生命周期副作用留 startup/shutdown。
* `model/web_link.go` 新增导出 struct；`frontend/wailsjs/go/main/App.js`、`App.d.ts`、`models.ts` 三处手同步。

### 6.2 单点函数（避免口径漂移）

| 单点 | 职责 | 消费方 |
|---|---|---|
| `normalizeWebLinkURL` | RFC 3986 归一化 + http(s) allowlist | 新增 / 编辑 / 批量导入 / 文件导入 / 目录改键去重 |
| `openWebLink(url)` | http(s) 守卫 → `BrowserOpenURL` | 列表打开 / 常用网址 / 速开弹窗 |
| `favoriteWebLinks(links, limit=8)` | 固定置顶 + 排序补足 | 面板常用网址区 / 后续概览入口 |
| `folderPrefixMatch(path, prefix)` | 恰等或 `prefix/` 边界 | 目录树筛选 / 改键 / 计数 |
| `mergeWebLinks(existing, incoming)` | 归一化 URL 去重 + 跳过明细 | 文件导入 / 目录合并 / 批量导入 |
| `rewriteWebLinkPath(links, oldPrefix, newPrefix)` | 前缀改键 + 防环 + 冲突合并 | 目录重命名 / 移动 |

### 6.3 双通道导入导出

Go 侧只提供 `ExportWebLinksJSON() (string, error)` 与 `ImportWebLinksJSON(text string) (WebLinkImportResult, error)`，**不感知通道、不弹对话框**；前端按 `isBrowserChannel()` 分流文件 IO：桌面走 `SaveFileDialog`/`OpenFileDialog` + `SaveFile`/`ReadFileBytes`，浏览器走 `<a download>` / `<input type="file">`。这样 `wailsRuntimeUnavailable` 守卫保持原样，双通道功能等价。

### 6.4 安全边界（全量开放下的缓解）

* **落盘前**：所有 URL 经 http(s) allowlist，拒绝 `javascript:` / `file:` / `vscode:` 等协议入库。
* **出口前**：所有打开消费点统一调 `openWebLink`，二次校验后再 `BrowserOpenURL`；serve 桥 `events.js:396` 属出口实现豁免，不改动但不再依赖其自身校验。
* **不做通道隐藏**：网址方法明确不加入 `RPCHiddenMethods`，避免与用户裁定冲突；已有的浏览器通道认证 / 审计机制保持生效。
* **不降级检查**：不删除 `wailsRuntimeUnavailable`、不跳过校验、不吞异常。

---

## 7. 决策记录（ADR-lite）

| # | 决策 | 用户选择 | 关键后果 |
|---|---|---|---|
| 1 | 网址录入方式 | 手工 + 剪贴板批量导入 | 不读浏览器会话 / 历史；保留 `source` 扩展点 |
| 2 | 打开后处理 | 保留 + 手动已读/归档 | 打开仅更新访问时间与次数；不自动消失 |
| 3 | 常用网址口径 | 固定置顶 + 自动补足 8 条 | 排序键链 `OpenCount → LastOpenedAt → CreatedAt → ID` |
| 4 | 多层级目录形态 | 路径字符串归属 | 目录树动态派生；无独立文件夹实体；不预建空目录 |
| 5 | MVP 范围 | 选项 2：追加目录改键 + 导入导出 | 不做扩展采集 PoC |
| 6 | 快捷键作用域与默认键 | 应用内 DOM 级，`Ctrl+Alt+W` | 非 OS 级全局热键；可自定义 |
| 7 | 面板名称与 id | 「个人数据」+ `personal-data` | **必须实现老 id 迁移**（三处兼容面） |
| 8 | 常用网址落点 | 分期：本期面板内，概览入口后补 | 避让 T4 观察期与 5 模块上限 |
| 9 | 速开面板形态 | 独立轻量弹窗 | `CommandPalette.vue` 零改动，不依赖 T10 |
| 10 | 导入导出格式 | JSON 全量 + 跳过重复合并 | 不做覆盖/替换，不做第三方格式适配 |
| 11 | 目录改键冲突 | 允许合并 + 跳过重复 | 允许移到根，禁止移入自身子树 |
| 12 | 浏览器通道 | **全量开放** | 见下方 Context / Consequences |

### 7.1 决策 12 的 Context

`server/rpc.go:188-194` 通过反射调用任意导出方法，默认对浏览器通道开放；`main.go:262` 的 `RPCHiddenMethods` 用于屏蔽纯桌面方法。网址列表含浏览痕迹，调研建议默认隐藏；父任务 `.trellis/tasks/11-24-personal-dashboard/prd.md:44` 亦有「隐私数据面须加入 `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」的工程约束。**用户在充分知悉上述风险与差异后，明确选择「全量开放」**（选项 3）。

### 7.2 Decision

网址 App 方法不加入 `RPCHiddenMethods`；前端 `isBrowserChannel()` 不隐藏「个人数据」面板、速开弹窗与网址数据面；桌面与 serve 模式查询、写入、打开行为一致。

### 7.3 Consequences

* **风险**：个人浏览痕迹在浏览器访问通道可见；与父任务 `prd.md:44` 的隐私约定存在差异，须在交付说明中显式标注，供父任务合并时复核（本任务不擅自改写父任务约束）。
* **缓解（不降低既有检查）**：URL 落盘前 http(s) allowlist + 所有打开消费点统一出口守卫；已有浏览器通道认证 / 审计机制保持生效；不删除 `wailsRuntimeUnavailable` 守卫。
* **能力边界**：文件对话框是 Go 侧原生能力，serve 模式由既有守卫拒绝；导入导出改由前端标准文件能力提供等价入口，不触碰守卫。

---

## 8. 明确不做

| 类别 | 不做项 |
|---|---|
| 自动采集 | 浏览器扩展联动、浏览器会话/历史读取、调试端口/进程标题自动采集、扩展采集 PoC；仅保留 `source` 扩展点 |
| 打开行为 | 打开即删除或自动归档；网页可达性探测与失效链接自动标记 |
| 元数据 | 网页标题自动抓取、缩略图、目录元数据（备注/图标/标签） |
| 目录 | 预建空目录、目录删除、目录拖拽排序 |
| 快捷键 | 操作系统级全局热键 |
| 格式 | CSV / 浏览器书签 HTML / 第三方稍后读服务格式适配；整批覆盖或整批替换导入 |
| 看板 | 本期概览入口、`OverviewView.vue` / `OverviewSnapshot` / 埋点逻辑改动；不依赖或合并 T10 |
| 其他 | 云端/多设备同步、团队协作、新增第 12 个一级面板、新外部服务、浏览器自动化依赖、数据库存储 |

---

## 9. 实现计划（PR 划分）

| PR | 内容 | 依赖 |
|---|---|---|
| PR1 | 后端数据面与契约：`model/web_link.go`、`service/web_link.go`（含六个单点函数）、`app_web_link.go`、`app_services.go` 两处装配、`wailsjs` 三处手同步、Go 单测 | — |
| PR2 | 面板改名与 id 迁移：四处同改 + `normalizeSidebarOrder` 别名 + 会话快照映射 + `shortcutOpenOverview` 漂移修复 + `shortcutOpenWebLinks` 字段与往返断言 + 单测/E2E/mock 默认值 + 静态守护脚本 | PR1 |
| PR3 | 「个人数据」容器与「网页地址缓存」签页：列表/表单/虚拟目录树/标签/搜索/已读归档/固定/常用网址区/剪贴板批量导入 | PR1、PR2 |
| PR4 | 目录重命名/移动 + JSON 导入导出（Go 文本进出方法 + 双通道文件 IO 分流） | PR3 |
| PR5 | `Ctrl+Alt+W` 快捷键 + `WebLinkQuickOpenDialog.vue` + 外链单点出口 + 双通道全量开放回归 + 非 http(s) 守卫单测 | PR3 |
| PR6 | 文档与规范：README 确认、`docs/spec/web-links.md`、`AGENTS.md` 关键规则行、交付说明登记 T4 后续 PR 与决策 12 差异 | PR1–PR5 |
| 后续 PR（非本任务） | 概览 header-actions 常用网址入口，待 `2026-12-14 09:07` T4 判定解锁后另立任务 | T4 解锁 |

---

## 10. 技术备注与已核验事实

### 10.1 仓内约束（已核验，全部来自只读调研）

* `SIDEBAR_PANELS` 真相源 `frontend/src/store/sidebarPanels.js:10-26`；`SIDEBAR_DEFAULT_ORDER`（`:29`）、`normalizeSidebarOrder`（`settings.js:47-60`）、`VALID_PANELS`（`useSessionState.js:21,28`）均从中派生。
* 四处同改点位：`sidebarPanels.js:22`、`ActivityBar.vue:458`、`Home.vue:101`、`SettingsPanel.vue:1511/1522`；`check-sidebar-panel-icons.mjs:446` 双向比对、`check-e2e-sidebar-panels.mjs:101` 拦 E2E 硬编码。
* 硬编码断言：`ActivityBar.spec.js:293`、`SettingsPanel.spec.js:810/838`、`Home.spec.js:1609`、`e2e/prompt-library.spec.js:87`；双签页常驻挂载须补 `frontend/src/test/wails-mock-defaults.js:598-605` 默认值。
* 内部签页模式照 `SettingsPanel.vue:754-762 + :18-27`（`tabs` / `activeTab` + `v-show`）；会话快照参照 `ui.js:32-33` + `useSessionState.js:41-58,71-117` + `model/session.go` / `app_session.go` / `models.ts`。
* 数据面模板 `service/prompt.go`（顶层对象 JSON、惰性加载、Mutex、损坏留底、三条写路径回滚、`util.SaveJSON`）；`app_prompt.go` 四方法绑定；`app_services.go:117-120/301-302` 两处装配。
* 快捷键机制：`Home.vue:850` 唯一 `document` 监听 + `settings.js:10-24,68-149,563-644` + `SettingsPanel.vue:1505-1570,1596-1644` + `model/settings.go:462-468`。已占键：`Alt+1..9`、`F5`、`Ctrl+C/X/V`、`Ctrl+P`、`` Ctrl+` ``、`F2`、`Delete`、`Ctrl+Alt+N`；`Ctrl+O` 在 serve 模式被浏览器吞掉。
* 外链：`runtime.BrowserOpenURL` 是 Wails v2 内建 API，Go 侧零实现；`useTerminal.js:179-184` 的 `openUrlInBrowser` 为现成出口模板；`docs/spec/url-opening.md` 禁 `window.open` / `location.href`，serve 桥属出口实现豁免。
* 概览：`OverviewView.vue` 3 域 5 卡，`model/overview.go:9-22` 无网址字段；`docs/spec/dashboard-metrics.md:30` 模块上限 5；T4 观察期 `2026-11-30 ~ 12-13` 冻结概览功能与埋点。
* 设置段：`model/settings.go:504-516` `EnsureAllDefaults()` 与 `:528-` `PrivateCopy()` 两单点；json key 须与前端逐字一致，否则 `SaveSettings` 静默丢弃。
* `docs/spec/overview-open-tracking.md:31` 禁止执行 `wails generate module`。
* 导入导出先例：`app_preview.go:35-58` 文件对话框 + `wailsRuntimeUnavailable` 守卫；`service/ai_function.go:259` 的 `{schemaVersion, ...}` 序列化；`app_ai.go:25` / `app_repo_config.go:10` 的前端落盘；`service/repo_config.go:15` 的导入解析。
* 路径先例：`service/assets_schema.go:208-235` 的 `folder_meta(folder_path PK)`（目录无实体行、路径为唯一稳定标识、刻意不用嵌套 JSON）；`service/assets_db.go:765-794,883-910,826-880,3270-3289` 的前缀筛选、剥离与批量改键。

### 10.2 规范与流程

* 项目约定入口 `AGENTS.md`；用户级编码原则 `~/.claude/self/CLAUDE-编码原则.md`；通用规范 `docs/agent-resources/conventions/`（写代码前按需读取）。
* 相关规范：`docs/spec/prompt-library.md`、`cross-layer-contracts.md`、`url-opening.md`、`data-atomic-write.md`、`dashboard-metrics.md`、`overview-open-tracking.md`、`e2e-testing.md`、`test-stability.md`。
* CodeGraph 已启用；结构性调用链与影响面优先用 `codegraph_*`。
* 任务分流：planning / brainstorm 收口；**用户批准最终确认后**，按 Trellis Phase 1.3 整理 `implement.jsonl` / `check.jsonl`，再执行 `task.py start <task-dir>` 进入实现阶段。

---

## 11. 调研产物

| 文件 | 结论 |
|---|---|
| [`research/web-link-quick-open-patterns.md`](research/web-link-quick-open-patterns.md) | 四类可比工具（Chrome 书签、Raycast Quicklinks / Alfred Hotkey、VS Code Quick Open、Raindrop.io）字段同构；字段最小集 9 项；去重以 RFC 3986 归一化为前置；快捷键三层作用域；外部资料核验日期 2026-11-28 |
| [`research/repo-current-state.md`](research/repo-current-state.md) | 侧边栏/提示词/看板/快捷键/外链出口/持久化现状汇总，精确改动点位与 9 条风险 |
| [`research/tree-organization-patterns.md`](research/tree-organization-patterns.md) | 「路径字符串 + 前端虚拟目录树」与本仓 `folder_meta` / `files.path` 语义同构；可复用组件清单与 10 条风险 |

**业界结论要点**：四类工具核心差异在排序权重与快捷键作用域；排序通行做法为创建时间倒序默认、检索态切相关度、固定置顶、frecency 参与；标签归一可照 `service/temp_todo.go:465-467`；标题抓取属可失败降级的显式出站请求，本期不做。

**已纠正项**：下发调研任务时误写「Raynald」，已核实为 **Raycast** 并在研究文件第 11 节标注，未据此作产品断言。

---

## 12. 总结

本任务在需求层面已完成 12 项产品决策的收敛，并把调研识别的四类风险转化为可执行的工程约束：**面板 id 迁移**（三处兼容面）、**T4 冻结窗口**（常用网址分期）、**外链协议校验**（落盘前 + 出口前双侧 allowlist）、**路径前缀边界**（禁裸 `startsWith`）。

需要您在最终确认时特别留意两点：其一，**浏览器通道全量开放**是您明确选择的产品边界，与父任务隐私约定存在差异，实现将保持所有既有安全检查不降级，并在交付说明中标注供父任务复核；其二，**Go 原生文件对话框在 serve 模式由既有守卫拒绝**，导入导出将改为 Go 文本进出方法 + 前端按通道分流文件 IO，以保证双通道功能等价且不破坏守卫。

确认无误后，我将整理 Trellis 上下文清单并进入实现阶段。

---

## 13. PR1 实现裁决（2026-11-28）

> PR1 子代理按用户级「不假设」原则上报 10 项实现解释选择，主会话逐项裁决如下。**裁决即实现口径**，后续 PR 必须照此执行；如与上文正文冲突，以本节为准。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | `frontend/wailsjs/` 被 `.gitignore` 忽略、不入库 | **接受项目既有机制**：本任务未使用 `type X string` 具名别名，干净检出按 `AGENTS.md §2` 前置链跑 `wails generate module` 即可生成等价绑定；`docs/spec/overview-open-tracking.md:31` 的「禁 generate」仅针对「手补 `models.ts` 别名会被覆盖」场景。PR1 本地手同步三处用于即时构建验证，不入库。PR6 交付说明须显式登记此口径 | 项目长期工作流；本任务无别名风险 |
| 2 | 目录重命名/移动合并为一个 `MoveWebLinkFolder(oldPrefix, newPrefix)` | **接受**。PR3 前端按「改路径」单一表单实现：重命名=改末段、移动=改父路径，不拆两个 RPC | 两者同为前缀改键，符合「简洁优先」；PRD 3.3 与验收 13 均为并列描述 |
| 3 | 剪贴板批量行格式 | **接受** `网址 \| 标题 \| 标签1,标签2 \| 目录路径`（竖线最多 4 段、逗号分标签、可带 `#` 前缀、空行跳过、非法行计入失败明细）；**PR3 必须在导入弹窗显示格式示例并支持「仅 URL」最简形态** | 原 PRD 未定义分隔符；补齐可发现性，不改变产品决策 |
| 4 | 单条新增/编辑未强制 URL 去重 | **裁决为拒绝重复**：归一化 URL 与现有**其他**记录冲突时，新增拒绝、编辑改 URL 撞车亦拒绝；编辑不改 URL 时放行。新增 `E_WEB_LINK_DUPLICATE` 错误码并同步四处（`model/app_error.go` + `frontend/src/utils/error.js` 的 `ErrorCode`/`WARNING_CODES` + `docs/spec/logging-and-errors.md` §4.3 表），补中文单测。**由 PR1 子代理补改后复验** | 与决策 10「跳过重复」口径一致；一条链接只属于一个 `Path`，同 URL 两条记录无意义且违背「收纳散落网址」痛点 |
| 5 | 目录合并「跳过源侧」= 源侧重复条目不落库 | **接受**。PRD 3.3 明确「保留目标侧原记录、跳过源侧重复项并给出明细」，与导入「保留既有、跳过新增」同源；明细须明确告知「N 条因重复被跳过」及改键后记录总数变化 | 与用户已确认的选项 1 一致 |
| 6 | 新增 5 个网址域错误码 | **接受**（裁决 4 后合计 6 个）。既有码无网址域语义，复用会误导前端 `handleError` 分流 | 最小必要集 |
| 7 | 固定项内部排序 | **接受**：与自动补足同一键链 `OpenCount → LastOpenedAt → CreatedAt → ID`，固定项超过 8 条不截断。**补充写入第 3.5 节口径** | PRD 仅规定「固定置顶」，需补齐稳定次序 |
| 8 | App 层无日志点 | **接受**。`app_prompt.go` 纯委托风格；service 层用 `Logger().Warn`（`slog.Logger`），全仓无 `println` | 与既有代码一致 |
| 9 | PR1 改动 `docs/spec/logging-and-errors.md` §4.3 表 | **接受并保留**，PR6 不回退。该表明确要求新增错误码同步，属「三处同步」之外的第四处强制面 | brief 禁止清单未含该文件 |
| 10 | 导入 `schemaVersion` 兼容 `0`（老备份无版本字段）与 `1`，其余整批拒绝；`exportedAt` 仅写入导出文本 | **接受** | 向后兼容且拒绝未知版本，符合整批校验 |

### 13.1 补充口径（并入第 3.5 节）

常用网址固定项之间按 `OpenCount` 降序 → `LastOpenedAt` 降序 → `CreatedAt` 降序 → `ID` 升序排列；固定项数量不受 8 条上限约束，自动补足仅在固定项不足 8 条时发生。

---

## 14. PR2 实现裁决（2026-11-29）

> PR2 子代理按「不假设」原则上报 6 项实现解释选择，主会话逐项裁决如下。**裁决即实现口径**，后续 PR 照此执行。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | 速开入口用 `uiStore.webLinkQuickOpenVisible` 标志位（与 `commandPaletteVisible` 同构），未用一次性 seq 信箱 | **接受**。`Home.vue` 分支幂等置 `true`；PR5 弹窗用 `v-model` 消费并自带 autofocus。「弹窗已开时重复按键强制重新聚焦」不纳入本期，PR5 若确需再改为信箱形态并同步调整 `ui.js` | 简洁优先；用户未要求重复按键重聚焦 |
| 2 | `DEFAULTS` 新键名用 `shortcutOpenWebLinks`，与既有 `openPromptLibrary` / `openOverview` 命名风格不一致 | **接受，不改**。与 Go `model/settings.go` 的 json key 逐字一致最不易漂移；既有两项是历史命名，不值得为此重构 | 精准修改，避免无收益的改名扩散 |
| 3 | 设置页展示文案取「打开网址速开」 | **接受**。`SettingsPanel.vue` 自定义快捷键列表中语义可理解；PR5 弹窗标题将显示「网址速开」，两处自解释 | 不额外制造往返；如需更完整措辞由 PR6 文档阶段统一 |
| 4 | mock 默认值：`MoveWebLinkFolder` 给 `{moved:0, skipped:[]}`、`AddWebLinksFromText` / `ImportWebLinksJSON` 给零值结果对象，而非 brief 字面 `null` | **接受**。对齐 `WebLinkFolderMoveResult` / `WebLinkImportResult` 真实形状，防 PR3/PR4 消费 `.moved` / `.skipped` 崩溃；`DeleteWebLink` 返回 `null` 合理 | 与后端契约一致，优于字面 `null` |
| 5 | 首次并行 `go test ./...` 返回 exit 1、输出被截断，后续 3 次单独重跑（含 `-count=1` 非缓存全量）全绿 | **不视为已解决**：由 `trellis-check` 单独复跑一次 `go test ./...` 取证并如实记录；若再现失败必须定位到具体用例，不得按「偶发资源竞争」结案。后续 PR 禁止把 `go test` 与 `npm test` 并行运行 | 严谨准确，不接受未取证的解释 |
| 6 | `frontend/src/store/ui.js` 新增 `webLinkQuickOpenVisible`（14 行），不在 brief 交付清单 | **接受并保留**。标志位是 PR5 速开弹窗的必需承载面，放在 ui store 与 `commandPaletteVisible` 同构，符合既有模式 | PR2 已声明「本轮只留置位入口」，该文件属必要新增 |

### 14.1 流程约束（后续 PR 通用）

- `go test ./...` 与 `npm test` **不得并行**（PR2 已观察到一次未取证的 exit 1）；全量 Go 测试单独跑。
- 每个 PR 结束后由 `trellis-check` 复核，复核发现的 P1 必须先修再进下一 PR（PR1 已按此执行）。

---

## 15. PR3 前置裁决（2026-11-29）

> 为避免子代理在跨层契约与既有架构冲突上反复往返，主会话在派发 PR3 前一次性裁决 7 项；详细落地要求见 `pr3-brief.md`。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | 双签页状态是否入会话快照 | **不做跨会话持久化**，用 `uiStore.personalDataTab` 内存态，重启默认「网页地址缓存」签页。验收 4 解释为「签页可切换、状态为内存态、不破坏既有会话快照、不引入非法 `activePanel`」 | 用户痛点在网址；避免 `model/session.go` / `app_session.go` / `models.ts` 四处跨层改动，符合简洁优先 |
| 2 | 前端调用 Go App 方法走 transport 封装还是直接 import | **照 `PromptLibraryPanel.vue:166` 先例直接 import `wailsjs/go/main/App`**。项目 `transport/index.js` 实际只做浏览器通道代理安装（`createRpcProxy` 覆盖 `window.go.main.App`），非业务封装层 | 通用规范 `coding-api-contracts.md:11` 与本仓全部面板现状不符；按「匹配现有风格」与 AGENTS.md 体系分工优先级取现状 |
| 3 | 常用网址区落点 | 放在 `WebLinkCachePanel.vue` 顶部区块，容器不感知网址数据 | 数据与列表同源，避免容器耦合 |
| 4 | 虚拟目录树选型 | `el-tree` + `buildTree`（`branchFileTree.js:27-54`）派生 + 固定虚拟根「全部网址」`path=''`；展开面复用 `syncExpandedKeysFromStore` 模式，`onNodeCollapse` 须 `nextTick`，批量展开/收起经 `store.nodesMap` | 对齐 `docs/spec/el-tree-expand-state.md` 与 EP 2.14.5 既有踩坑 |
| 5 | 目录重命名/移动入口 | PR3 不提供，虚拟目录树本轮只做浏览/选中/筛选；PR4 补 | 按 PR 划分 |
| 6 | 剪贴板批量导入格式 | 按第 13 节裁决 3；导入弹窗必须显示格式示例并支持「仅 URL」最简形态 | 补齐可发现性，不改变产品决策 |
| 7 | 外链出口 | 新建 `frontend/src/utils/webLink.js` 单点 `openWebLink(url)`：http(s) 守卫 → `BrowserOpenURL`；列表打开 / 常用网址区 / PR5 速开弹窗统一消费 | 决策 12 全量开放的缓解措施，`docs/spec/url-opening.md` 出口单点 |

---

## 16. PR3 复核建议裁决 + PR4 前置裁决（2026-11-29）

> PR3 `trellis-check` 提出 4 条 P3 建议；主会话逐条裁决，并补齐 PR4 开工所需的前置口径。

| # | 事项 | 裁决 | 落地 PR |
|---|---|---|---|
| 1 | `WebLinkCachePanel.vue:380` 未消费 `openWebLink` 返回值（守卫失败时仍会 `RecordWebLinkOpen` + 重拉） | **列表侧保持现状不变**：brief 3.2 已明确「先记录再打开再重拉」顺序，且后端落盘前有 http(s) allowlist，非 http(s) 仅可能来自手改脏数据。**PR5 速开弹窗须消费返回值**：守卫返回 `false` 时给出可理解提示且不调用 `RecordWebLinkOpen` | PR5 |
| 2 | `statusFilter` 默认 `'all'`，brief/PRD 未指定默认档，E2E 归档后仍断言行可见依赖该默认值 | **接受默认「全部」**，写入第 3.2 节口径；PR6 文档明确，防后续改默认档造成 E2E 回归 | PR6 |
| 3 | **前端 `filterWebLinks`/`folderPrefixMatch` 大小写敏感，后端 `webLinkPathPrefixMatch` 用 `EqualFold`** | **PR4 必须统一为大小写不敏感**：前端目录判定改走 `EqualFold` 同语义（或统一抽单点 `webLinkPathEqualFold`），补中文单测覆盖「同路径不同大小写」；否则 PR4 目录改键会出现「筛得到、改不到」 | **PR4（阻塞项）** |
| 4 | `buildWebLinkFolderCountMap` 用 `link?.id` 作伪文件名，手改脏数据可能误计子目录 | **PR4 顺手收口**：计数改为按条累加，与文件名无关（可用固定 `FOLDER_LEAF` 常量），补断言；非阻断但同属路径单点，一并治理 | PR4 |
| 5 | PR4 文件 IO 通道分流 | **Go 侧只提供文本进/出**（PR1 已实现 `ExportWebLinksJSON` / `ImportWebLinksJSON`），前端按 `isBrowserChannel()` 分流：桌面走 `SaveFileDialog` + `SaveFile` / `OpenFileDialog` + `ReadFileBytes` + `decodeBase64Utf8`；浏览器走 `<a download>` Blob / `<input type="file">` + `FileReader`。**不删除、不绕过** `app_preview.go:41/55` 的 `wailsRuntimeUnavailable` 守卫 | PR4 |
| 6 | PR4 目录改键入口形态 | 虚拟目录树右键 / 工具栏按钮 → 轻量弹窗输入「原路径 + 新路径」→ 调 `MoveWebLinkFolder(oldPrefix, newPrefix)` → 展示 `Moved` / `Skipped` 明细 → 重拉列表并重建目录树与展开面。**重命名 = 改末段、移动 = 改父路径，不拆两个 RPC**（第 13 节裁决 2） | PR4 |
| 7 | PR4 E2E 双通道覆盖口径 | E2E 环境经 `wails-init.js` mock `window.go`，非真实 serve 通道：E2E 只测桌面路径（默认分流）；浏览器路径 `<a download>` / `<input type=file>` 由组件单测 `vi.mock('../../src/transport', ...)` 覆盖。不得为 E2E 伪造 `isBrowserChannel()` 全局态 | PR4 |
| 8 | `ReadFileBytes` 返回 `*model.FileBytes`（`base64` / `error` 字段，非 error 返回值） | 前端须先判 `bytes?.error`，再用 `decodeBase64Utf8(bytes.base64)`；**禁裸 `atob`**（`AGENTS.md` 关键规则，中文 UTF-8 双重编码乱码） | PR4 |

---

## 17. PR4 观察点裁决（2026-11-29）

> PR4 实现者按「不假设」上报 6 项观察点。主会话逐条裁决；均不构成 P1 缺陷，无需返工。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | 目录计数徽标仍按 Path 原始大小写派生；手改脏数据同时存在 `工作/DEV` 与 `工作/dev` 时，树有两个节点各计 1，但大小写不敏感筛选会列出 2 条 | **接受现状，不归并徽标键**。裁决 3 只统一「目录前缀判定」，未要求计数键归并；该差异仅可能来自手改脏数据，正常录入路径已归一。PR6 文档登记该边界即可 | 避免扩大口径、引入目录键合并与计数重算；后端 `EqualFold` 改键口径不受影响 |
| 2 | 目录改键入口取「工具栏按钮」，未做 `el-tree` 右键 | **接受**。brief 原文为「右键 / 工具栏按钮」，取「或」；不新增 el-tree 右键事件面，避免扩大 E2E / 桩的监听面 | 工具栏入口已满足「提供入口」验收，且减少一层交互复杂度 |
| 3 | 改键/导入成功后重置选中目录到虚拟根、展开面重建为全展开，不保留用户收起态 | **接受**。改键后目录键集合已变、旧展开键失效；全展开与首次加载一致，符合 `el-tree-expand-state.md` 的可达展开面口径 | 比「尽力保留失效键」更可预期 |
| 4 | 浏览器通道文件选择取消依赖 `cancel` 事件 + `change` 空 `files` 双路，未加 window 级 focus 兜底 | **接受**。现代 Chromium / WebView2 支持；加 window 监听会触碰 E2E window 监听计数规则 | 极旧环境可能 Promise 静默挂起，属可接受残余风险，PR6 文档登记 |
| 5 | 读取文件失败 / 过大抛普通 `Error`，经 `handleError` 走 error 级 | **接受**。brief 仅指定 `E_WEB_LINK_IMPORT_INVALID` 的分流；文件 IO 错误属通用错误面，与既有组件风格一致 | 不为一次性场景新增错误码 |
| 6 | 单测 `vi.mock('../../transport')` 与 brief 笔误路径 `'../../src/transport'` 不同，但解析到同一模块 | **接受，属 brief 笔误**，14 条分流单测全绿已验证有效；不回改测试 | 精准修改，避免无收益改动 |

---

## 18. PR5 前置裁决（2026-11-29）

> PR4 复核取证进行中，主会话先行裁决 PR5 开工口径；详细落地要求见 `pr5-brief.md`。裁决即实现口径，后续 PR 照此执行。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | 速开弹窗过滤口径 | 复用 `filterWebLinks` 单点，`status='all'`、`folderPath=''`，**不额外排除归档**、不引入第二套筛选口径 | 与列表默认档一致（第 16 节裁决 2）；关键词五字段覆盖由单点保证 |
| 2 | 数据源与结果代次 | 弹窗打开时一次 `ListWebLinks()` 拉全量，输入即同步 `computed` 过滤（无防抖 / 无 `searchTimer`）；异步加载须有 `loadSeq` 守卫防旧 `resolve` 覆盖；无关键词展示全量、结果区滚动、不截断 | 全量本地数据无需异步搜索；代次守卫只防加载竞态 |
| 3 | 可见性与焦点 | `computed` get/set 消费 `uiStore.webLinkQuickOpenVisible`（照 `CommandPalette.vue:241`），`watch(visible)` + `nextTick` 聚焦；关闭复位 `keyword` / `selectedIndex` / `loadSeq`；不新增 window 级监听 | 第 14 节裁决 1 的 `v-model` + 自带 autofocus 口径；规避 E2E window 监听计数规则 |
| 4 | 打开链路顺序 | **先** `openWebLink(link.url)` 取返回值 → `false` 时提示且**不调** `RecordWebLinkOpen`、不关闭弹窗 → `true` 时才 `await RecordWebLinkOpen(link.id)` 再关闭 | 第 16 节裁决 1；列表侧「先记录再打开」在守卫失败时会脏记一次，速开必须避免；禁在出口前另写协议正则 |
| 5 | 非 http(s) 提示 | 走通用错误面（`ElMessage.warning`），**不新增错误码** | 仅可能来自手改脏数据（后端落盘前已有 allowlist）；沿用第 17 节裁决 5 |
| 6 | 双通道覆盖 | E2E 只测桌面默认通道；浏览器等价性由组件单测 `vi.mock` 注入 `isBrowserChannel` 两取值断言；速开不调用任何仅桌面方法；不得为 E2E 伪造全局态 | 沿用第 16 节裁决 7；决策 12 全量开放已核实 10 个网址方法不在 `RPCHiddenMethods` |
| 7 | 快捷键分支 | `Home.vue` 只加组件 `import` 与挂载标签，`handleGlobalKeydown` / 设置页录制 / `checkConflict` / 往返断言零改动 | 验收 16 由 PR2 已闭环；精准修改避免无收益扩散 |
| 8 | 零命中约束 | 新增组件 `window.open` / `location.href` 字面量零命中；`CommandPalette.vue` diff 为空；不复制 `CommandPalette.vue:314` 的 `vscode://` 已知例外 | 验收 15；外链唯一出口见 `docs/spec/url-opening.md` |

---

## 19. PR4 收尾复核结论与 PR6 待登记项（2026-11-29）

> `trellis-check` 复核 PR4 变更集（第 16 节 8 项裁决、第 17 节 6 项观察点、`pr4-brief.md` 交付/禁止清单）：**P1 零项、零代码改动**，无新增歧义。按 §14.1 取证完成，可进入 PR5。

### 19.1 验证取证（严格串行，Go 与 npm 未并行）

| 命令 | 结果 |
|---|---|
| `npm test -- --run` | 136 文件 / 3137 用例全通过 |
| `npm run test:coverage` | Statements 87.53% / Branches 81.34% / Functions 85.74% / Lines 90.16%，四档均 ≥70% |
| `npm run build` | 通过，已按 `AGENTS.md §2` 恢复 `dist` 占位 |
| E2E 四 spec | 17/17 通过（含 PR4 4 条：改键明细与树重建、防环、导出调用链、取消静默） |
| `go vet ./...` / 单独一次 `go test ./...` | 全绿；PR2 曾出现的未取证 exit 1 本次未复现 |
| 四个守护脚本 `--selftest` + 正式检查 | 全通过（listener-hooks / sidebar-panels / panel-icons / dep-consistency） |

跨层核对：`frontend/wailsjs/` 三处零改动且绑定齐备；6 个 `E_WEB_LINK_*` 错误码四处同步；`main.go` `RPCHiddenMethods` 零改动，符合决策 12 全量开放。

### 19.2 PR6 文档阶段必须登记 / 顺手收口（P3，均有既有裁决覆盖）

| # | 事项 | 处置 | 依据 |
|---|---|---|---|
| 1 | `webLink.js:41` 用 `toLowerCase()` 实现 EqualFold；对 `İ` / `ß` 等 Unicode 特殊折叠字符与 Go `strings.EqualFold` 存在理论差异 | PR6 `docs/spec/web-links.md` 登记边界，不改代码 | 第 16 节裁决 3 明确允许；仅手改脏数据可达 |
| 2 | 徽标按 Path 原始大小写计数，筛选大小写不敏感；脏数据下徽标数可 ≠ 筛出条数 | PR6 文档登记「不归并徽标键」 | 第 17 节裁决 1 已指定 |
| 3 | 浏览器文件选择取消依赖 `cancel` + 空 `files` 双路，极旧环境可能静默挂起；`input.click()` 抛异常时留游离节点 | PR6 文档登记残余风险 | 第 17 节裁决 4 已指定 |
| 4 | `statusFilter` 默认「全部」须写明，防后续改默认档造成 E2E 回归 | PR6 文档登记 | 第 16 节裁决 2 已指定 |
| 5 | `wails-mock-defaults.js:606-608` 注释「PR2 尚未挂载该签页」已过时；同文件 `SaveFile: true` 与 Go 成功返回 `null` 形状略有偏差（消费方不读返回值） | PR6 顺手改注释与默认值形状，**不扩大到代码逻辑** | 精准修改；不改既有断言 |
| 6 | `frontend/e2e/web-link-cache.spec.js:193-216` 改键 fixture 设「跳过 1 条重复」但总数 `2 → 2` 不变，表述不自洽 | PR6 顺手校正 mock 数据表述；断言意图（总数由重拉得出）与真实减少场景（单测 `4 → 3`）保持不变，禁删断言 | 非代码缺陷，属 mock 数据表述 |
| 7 | `frontend/src/views/Home.vue:613` 注释仍写「PR2 只留置位入口…组件由 PR5 实现，此处不引入组件 import」，PR5 已落地 | PR6 顺手更新注释，不触碰快捷键分支逻辑 | 第 18 节裁决 7；与 §19.2 第 5 项同类 |

---

## 20. PR5 实现口径裁决（2026-11-29）

> PR5 实现者按「不假设」上报 6 项解释选择，主会话逐条裁决；均不构成 P1 缺陷，无需返工。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | `loadSeq` 关闭时**递增**而非字面「复位为 0」（`WebLinkQuickOpenDialog.vue:115`） | **接受，实现正确**。第 18 节裁决 3 的「复位 `loadSeq`」语义是「使在途请求失效」；归零会导致快速重开时新请求 `seq=1` 与在途旧请求 `seq=1` 撞号，反而破坏裁决 2 竞态守卫。单调递增才能使旧 `resolve` 恒失效 | 单测 `:259-296` 已按「开→关→重开→旧 resolve 后到」覆盖 |
| 2 | 组件**有意不 import** `isBrowserChannel`；单测用 `vi.mock('../../transport')` 环境级注入 `false`/`true` 两取值断言链路一致 | **接受**。PRD §3.7 明确「`isBrowserChannel()` 不隐藏入口」，组件零通道分叉比显式读取更符合决策 12 全量开放；第 18 节裁决 6 要求的是「`vi.mock` 注入两取值断言」，已满足 | 不新增组件级通道判定，避免把「不隐藏入口」实现成「按通道分叉」 |
| 3 | `RecordWebLinkOpen` 失败走 `handleError('记录打开失败：', e)` 后仍关闭弹窗 | **接受**。外链此时已由系统浏览器打开，弹窗无继续停留的必要；`handleError` 已保证不吞异常。第 18 节裁决 4 只规定 `true` 时的顺序，未规定记录失败行为 | 不以「记录失败」反向阻塞已放行的外链动作 |
| 4 | 提示文案自拟「该网址不是 http(s) 链接，已阻止打开，请检查网址记录」 | **接受**。第 18 节裁决 5 只要求可理解提示 + 通用错误面 + 不新增错误码 | 措辞属实现细节 |
| 5 | mock 零缺口，未改 `wails-mock-defaults.js` / `wails-init.js` / `fixtures.js` | **接受**。既有默认值与 `BrowserOpenURL` stub 已覆盖，E2E 21/21 实测闭环 | 单一数据源，禁新增第二套 mock |
| 6 | `Home.vue` 本轮仅 +2 行（挂载 + import），快捷键分支零改动 | **接受**。`git diff` 相对 HEAD 的其余行属 PR2 既有改动，非本轮引入 | 第 18 节裁决 7 |

### 20.1 PR5 验证取证（实现者串行执行，待 `trellis-check` 复核复验）

| 命令 | 结果 |
|---|---|
| `npm test -- --run` | 137 文件 / 3148 用例全通过 |
| `npm run test:coverage` | 87.54 / 81.33 / 85.72 / 90.17，四档均 ≥70% |
| `npm run build` | 通过，已恢复 `dist` 占位 |
| E2E 五 spec | 21/21 通过（含新增速开 4 例） |
| `go vet ./...` / 单独一次 `go test ./...` | 全绿 |
| 四个守护脚本 `--selftest` + 正式检查 | 全通过 |

零命中取证：`git diff -- frontend/src/components/CommandPalette.vue` 空输出；三个新文件 `window.open` / `location.href` / `atob(` 零命中，组件内 `isBrowserChannel` / `SaveFileDialog` / `OpenFileDialog` / `ReadFileBytes` 零命中。

---

## 21. PR5 收尾复核结论（2026-11-29）

> `trellis-check` 复核 PR5 变更集（4 个文件）与第 18 节八项裁决、第 20 节六项口径：**P1 零项、零代码改动、零修复**，无新增歧义，可进入 PR6。

### 21.1 复验取证（严格串行）

| 命令 | 结果 |
|---|---|
| `npm test -- --run` | 137 文件 / 3148 用例全通过 |
| `npm run test:coverage` | 87.54 / 81.33 / 85.72 / 90.17，四档均 ≥70% |
| `npm run build` | 通过，已恢复 `dist` 占位 |
| E2E 五 spec | 21/21（sidebar-shortcuts 5、prompt-library 2、prompt-library-editor 3、web-link-cache 6、速开 4） |
| `go vet ./...` / 单独一次 `go test ./...` | 全绿；PR2 曾出现的未取证 exit 1 未复现 |
| 四守护脚本 `--selftest` + 正式检查 | 全通过 |

边界取证：`frontend/wailsjs/` 三处、`webLink.js` / `webLinkFile.js` / `WebLinkCachePanel.vue`、概览相关、`README.md` / `AGENTS.md`、Go 三文件相对 HEAD 零改动；`fixtures.js` / `wails-init.js` / `wails-mock-defaults.js` / `docs/spec/logging-and-errors.md` 的 diff 经逐行核对均属 PR2/PR4/PR1 既有改动，PR5 本轮零改动。

### 21.2 P3 观察点（只上报，不扩大改动）

| # | 事项 | 处置 |
|---|---|---|
| 1 | `WebLinkQuickOpenDialog.vue:196-248` CSS fallback 用 EP 默认灰阶；但 `style.css` 的 `:root` / `html.dark` 已定义全部五个变量，运行时恒走令牌、fallback 不生效，形态与 `CommandPalette.vue` 同款 | 不构成新造色值，PR6 可不登记 |
| 2 | `Home.vue:613` 过时注释、`wails-mock-defaults.js` 过时注释与 `SaveFile` 形状、`web-link-cache.spec.js` fixture 表述 | 均属 §19.2 第 5/6/7 项，PR6 顺手收口 |
| 3 | `RecordWebLinkOpen` 失败后仍关闭弹窗 | 第 20 节裁决 3 已接受；若后续要求停留弹窗须另作裁决 |

---

## 22. PR6 实现口径裁决（2026-11-29）

> PR6 实现者按「不假设」上报 5 项解释选择，主会话逐条裁决；均不构成 P1 缺陷，无需返工。

| # | 事项 | 裁决 | 理由 |
|---|---|---|---|
| 1 | 验收 18「钩子级规则追加到 `AGENTS.md`」在 `delivery.md` §2.2 记为「部分落地」 | **接受，如实标注正确**。`AGENTS.md` 写入按项目约定与 workflow Phase 3.3 须先列拟改片段、用户确认后再写；确认写入后由主会话把该项改为闭环 | 不得虚报完成 |
| 2 | 第 19.2 节第 6 项只校正 E2E fixture **注释表述**，桩数值与断言零改动 | **接受**。brief §3.4 同时要求「禁删断言、断言意图不变」，而断言含 `toContainText('2 → 2')`，改桩数值必然要改断言文本，两者冲突；PRD §19.2 已定性「非代码缺陷，属 mock 数据表述」，故取注释表述校正 | 精准修改，真实减少场景由组件单测 `4 → 3` 覆盖 |
| 3 | 「六个单点」按 brief §3.1 主表落地，PRD §6.2 初始方案的 `favoriteWebLinks` / `folderPrefixMatch` 在 §2.1 / §3 补充覆盖 | **接受**。PR3/PR4 裁决后前端落地为 `webLinkPathBoundaryMatch` / `webLinkPathPrefixMatch`，主表与补充节兼顾，无遗漏 | 以最终实现为准，不回改 PRD 初始方案 |
| 4 | README 标题变更后目录锚点同步为 `#个人数据提示词--网页地址缓存`，「话术库」描述同步为「个人数据面板的提示词签页」，其余四条逐字保留 | **接受**。锚点不同步会致目录链接失效；保留原功能条目满足 brief「不删」要求 | 中文锚点按 GitHub 规则推导并经脚本验证 |
| 5 | `delivery.md` §5.1 引 PRD §21.1 既有取证（非本轮重跑）、§5.2 为本轮 PR6 真实复验，两节分别标注 | **接受**。数据来源分节标注，符合「严谨准确、不瞎猜」 | 不把历史取证冒充本轮结果 |

### 22.1 `AGENTS.md` 拟改片段（主会话已复核字符数，待用户确认后写入）

主会话用 Python `len()` 实测：第 1 行 **289** 字符、第 2 行 **327** 字符，均为钩子密集行（钩子数分别 8 / 9 ≥7），适用 ≤350 上限，合规。插入位置：`AGENTS.md:230`（`RunAiAnswer` 行）之后、`:231` `## 5. 项目长期记忆` 之前，保持「关键规则」表连续。

写入时须同步 `AGENTS.md` 末尾「最后更新」为 `2026-11-29`、文档版本 `v2.51` → `v2.52`（本仓惯例）；该同步项亦需用户确认。

**执行结果（2026-11-29）**：用户明确回复「写入 AGENTS.md」，主会话已按上述两行逐字追加至 `AGENTS.md:231-232`（紧接「关键规则」表末尾、`## 5.` 之前），实测 `len()` = 289 / 327、均为三竖线两列结构；末尾日期与版本已同步；`delivery.md` 验收第 18 项由「部分落地」改为「通过」。已通知 PR6 复核子代理更新取证前提（原「`AGENTS.md` git diff 必须为空」不再适用）。§22 裁决 1 的「部分落地」与 §22.1 标题「待用户确认后写入」均为**写入前状态**，现以本节执行结果为准：验收第 18 项已闭环。


