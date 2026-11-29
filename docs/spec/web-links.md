# 网页地址缓存契约（个人数据侧边栏）

> 适用范围：侧边栏「个人数据」一级面板下的「网页地址缓存」签页、`Ctrl+Alt+W` 速开弹窗，以及其 Go 后端数据面、跨层绑定、双通道文件导入导出与浏览器通道开放边界。本文登记 2026-11-28 至 2026-11-29 任务 `11-28-personal-data-sidebar-web-links` 的深度契约与裁决口径；钩子级必知规则另见 `AGENTS.md`「关键规则」清单。提示词签页本体契约见 [prompt-library.md](prompt-library.md)，外链出口通用 ADR 见 [url-opening.md](url-opening.md)，`data/` 原子写通用契约见 [data-atomic-write.md](data-atomic-write.md)。

## 目录

1. [数据模型与落盘](#1-数据模型与落盘)
2. [六个单点函数](#2-六个单点函数)
3. [跨层契约](#3-跨层契约)
4. [决策 12 全量开放与缓解](#4-决策-12-全量开放与缓解)
5. [双通道导入导出](#5-双通道导入导出)
6. [目录与界面口径](#6-目录与界面口径)
7. [速开弹窗链路](#7-速开弹窗链路)
8. [已接受边界与残余风险](#8-已接受边界与残余风险)
9. [T4 后续 PR](#9-t4-后续-pr)
10. [验证矩阵与正误对照](#10-验证矩阵与正误对照)
11. [总结](#11-总结)

## 1. 数据模型与落盘

### 1.1 `model.WebLink` 全字段

数据文件为 `data/web_links.json`，顶层对象结构 `{schemaVersion:1, links:[...]}`；导出文本额外带 `exportedAt`（落盘文件不带）。目录节点不落库，由 `Path` 集合在前端派生。

| 字段 | 类型 | 语义与写入约束 |
|---|---|---|
| `ID` | `string` | 16 位小写 hex 随机 ID；熵源失败退化为 `w<纳秒>` |
| `Title` | `string` | 去首尾空白，上限 200 rune；为空时后端回落为归一后的 URL |
| `URL` | `string` | 经 `normalizeWebLinkURL` 归一后的 http(s) URL，上限 4096 rune |
| `Path` | `string` | 虚拟目录键，正斜杠分段、首尾无斜杠，空串表示根目录 |
| `Tags` | `[]string` | 中英文逗号分隔输入，去 `#` 前缀、去首尾空白、丢空项、按原顺序去重 |
| `Note` | `string` | 备注，保留换行，上限 2000 rune |
| `Source` | `string` | 录入来源，本期取值 `manual` / `clipboard` / `import`；保留未知取值供后续采集扩展 |
| `CreatedAt` | `int64` | 创建时间（Unix 毫秒），编辑不改变 |
| `UpdatedAt` | `int64` | 最近编辑时间（Unix 毫秒），创建时等于 `CreatedAt`；打开动作刻意不刷新 |
| `LastOpenedAt` | `int64` | 最近打开时间（Unix 毫秒），0 表示从未打开 |
| `OpenCount` | `int` | 累计打开次数，每次打开加一 |
| `Read` | `bool` | 用户手动标记已读 |
| `Archived` | `bool` | 用户手动归档；归档项不参与常用网址自动补足 |
| `Pinned` | `bool` | 固定置顶；即使归档仍显示在常用网址 |

### 1.2 入参与结果结构

| 结构 | 字段 | 约束 |
|---|---|---|
| `WebLinkDraft` | `Title` / `URL` / `Path` / `Tags` / `Note` / `Source` / `Read` / `Archived` / `Pinned` | 不含 `ID` 与任何时间戳、打开计数，一律由 service 填充，禁止前端伪造；三个标志编辑时全量替换，不单独造 setter |
| `WebLinkImportResult` | `Added` / `Skipped` / `Failed` | `Skipped` 是按归一 URL 与既有记录重复而跳过的可理解明细；`Failed` 仅用于剪贴板逐行解析失败（文件导入整批校验，不产生逐条明细） |
| `WebLinkFolderMoveResult` | `Moved` / `Skipped` | `Moved` 为实际迁入新前缀的条目数；`Skipped` 为目标侧已存在同 URL 记录时「保留目标侧、跳过源侧」的明细 |

### 1.3 落盘与失败语义

| 环节 | 实现 | 约束 |
|---|---|---|
| 整体写入 | `service/web_link.go` `saveLocked` 统一走 `util.SaveJSON`（同目录临时文件、fsync、原子替换） | 禁新增 `os.WriteFile` 直写或自建临时文件加改名 |
| 损坏留底 | `loadLocked` 解析失败或 `schemaVersion` 非 0/1 时走 `util.BackupCorruptFile`，再降级空列表并记 `Logger().Warn` | 留底按内容摘要命名，同内容恒一份；降级不阻塞面板打开 |
| 加载期清洗 | 逐条重新校验 ID / URL / Path，剔除脏条目并记 Warn；标签与来源归一，`UpdatedAt<=0` 回落 `CreatedAt` | 既有记录加载后按归一 URL 参与去重，异常 URL 保守回落原串 |
| 写路径 | 新增、编辑、删除、打开记录、剪贴板批量、文件导入、目录改键全部先构造全量新列表，经 `commitLocked` 一次性落盘 | 落盘失败回滚 `s.links` 至调用前值，界面与磁盘无半态 |
| 改键落盘 | `RewriteFolder` 无条件落盘 | 源侧条目全部因重复被跳过时 `moved=0`，但 `next` 已删除这些重复项，仍须原子写，否则界面返回「已跳过」而总数不变 |

## 2. 六个单点函数

单点函数是口径唯一真相源，新增消费方必须复用，禁另造一套比较、去重或路径判定逻辑。

| 单点 | 位置 | 职责 | 主要消费方 |
|---|---|---|---|
| `normalizeWebLinkURL` | `service/web_link.go` | RFC 3986 §6.2.2 / §6.2.3 归一（scheme、host 小写，百分号编码大写化与未保留字符解码，默认端口 80/443 去除，点段移除，空路径补斜杠）+ http(s) allowlist | 新增、编辑、剪贴板批量、文件导入、目录改键去重、加载期脏条目剔除 |
| `mergeWebLinks` | `service/web_link.go` | 既有记录全部保留不覆盖；新入条目与既有或本批前序归一 URL 重复时跳过并计入明细 | 文件导入、剪贴板批量、目录合并 |
| `rewriteWebLinkPath` | `service/web_link.go` | 按「恰等或前缀加斜杠」边界改写旧前缀下全部后代 `Path`；禁操作虚拟根、禁移入自身子树、旧前缀零命中拒绝；新前缀为空表示移到根；改写后与目标侧经 `mergeWebLinks` 合并 | `MoveWebLinkFolder` |
| `webLinkPathBoundaryMatch` | `frontend/src/utils/webLink.js` | 与后端 `webLinkPathPrefixMatch` 同口径的目录前缀判定：先段边界后 `EqualFold` 语义，虚拟根恒匹配 | `filterWebLinks`、改键前端防环预检、目录树筛选 |
| `buildWebLinkFolderCountMap` | `frontend/src/utils/webLink.js` | 目录递归计数，每条网址转为「所在目录 + 固定 `FOLDER_LEAF`」伪文件后按条累加 | 目录树徽标 |
| `openWebLink` | `frontend/src/utils/webLink.js` | 外链唯一出口：`/^https?:\/\//i` 守卫通过才调 `runtime.BrowserOpenURL`，返回布尔值供调用方分流 | 列表打开、常用网址区、速开弹窗 |

### 2.1 关键口径细则

| 口径 | 结论 |
|---|---|
| URL 去重键 | 「归一 URL 全等即重复」，复用 `webLinkURLKeys`；单条新增与编辑改 URL 撞车走 `webLinkURLConflict` 拒绝（`E_WEB_LINK_DUPLICATE`），编辑不改 URL 放行 |
| 目录边界 | 恰等或 `prefix/`，禁裸 `startsWith`；`'a'` 不得误命中 `'ab/x'`；后端 `webLinkPathPrefixMatch` 用 `strings.EqualFold`，前端 `equalFoldPath` 用 `toLowerCase()` |
| 目录名归一 | `normalizeWebLinkPath` 反斜杠转正斜杠、去首尾斜杠，拒绝空段、`.` / `..`、NUL、`%`、`_`、`\|`、空白与控制字符；前端 `normalizeWebLinkPathInput` 同口径，仅作即时反馈，后端为最终防线 |
| 计数伪叶子 | 固定 `FOLDER_LEAF` 常量，禁以 `link.id` 作伪文件名（脏数据 ID 含斜杠会被拆成目录段误计子目录） |
| 常用网址 | `favoriteWebLinks` 单点：固定项（含已归档）全部置顶、彼此按 `OpenCount → LastOpenedAt → CreatedAt → ID` 排序；不足 8 条时从未归档非固定项按同一键链补足；固定项超过 8 条不截断 |

## 3. 跨层契约

### 3.1 十个 App 方法（`app_web_link.go`）

| 方法 | 签名 | 说明 |
|---|---|---|
| `ListWebLinks` | `() ([]model.WebLink, error)` | 按创建时间降序（同毫秒按 ID 降序）返回副本 |
| `AddWebLink` | `(draft model.WebLinkDraft) (model.WebLink, error)` | 单条新增，归一 URL 与既有记录重复时拒绝 |
| `UpdateWebLink` | `(id string, draft model.WebLinkDraft) (model.WebLink, error)` | 编辑含已读、归档、固定标志的全量替换 |
| `DeleteWebLink` | `(id string) error` | 删除单条 |
| `RecordWebLinkOpen` | `(id string) (model.WebLink, error)` | 仅更新 `LastOpenedAt` 与 `OpenCount`，不删除、不归档 |
| `AddWebLinksFromText` | `(text string) (model.WebLinkImportResult, error)` | 剪贴板批量，每行「网址、标题、标签、目录」以竖线分隔，最多 4 段 |
| `MoveWebLinkFolder` | `(oldPrefix, newPrefix string) (model.WebLinkFolderMoveResult, error)` | 重命名与移动共用同一前缀改键入口 |
| `ListFavoriteWebLinks` | `() ([]model.WebLink, error)` | 常用网址口径单点 |
| `ExportWebLinksJSON` | `() (string, error)` | 纯文本出，不弹对话框、不感知通道 |
| `ImportWebLinksJSON` | `(text string) (model.WebLinkImportResult, error)` | 纯文本进，整批校验后跳过重复合并 |

### 3.2 六个错误码与四处同步

| 常量 | 错误码 | 分流 | 触发条件 |
|---|---|---|---|
| `ErrCodeWebLinkURLInvalid` | `E_WEB_LINK_URL_INVALID` | warning | 网址为空、格式非法、含控制字符或非 http(s) 协议 |
| `ErrCodeWebLinkPathInvalid` | `E_WEB_LINK_PATH_INVALID` | warning | 目录路径含空段、相对段、NUL、`%`、`_`、`\|` 或控制字符 |
| `ErrCodeWebLinkNotFound` | `E_WEB_LINK_NOT_FOUND` | warning | 目标条目不存在或已被删除，列表已过期 |
| `ErrCodeWebLinkDuplicate` | `E_WEB_LINK_DUPLICATE` | warning | 归一 URL 与既有其他记录重复 |
| `ErrCodeWebLinkFolderMoveInvalid` | `E_WEB_LINK_FOLDER_MOVE_INVALID` | warning | 操作虚拟根、移入自身子树、旧前缀零命中 |
| `ErrCodeWebLinkImportInvalid` | `E_WEB_LINK_IMPORT_INVALID` | error | 导入 JSON 整批校验失败或落盘失败 |

新增或变更错误码须四处同步：`model/app_error.go`、`frontend/src/utils/error.js` 的 `ErrorCode` 与 `WARNING_CODES`、`docs/spec/logging-and-errors.md` §4.3 错误码表，以及 service 侧实际抛出点。

### 3.3 跨层同步点位

| 点位 | 约束 |
|---|---|
| `frontend/wailsjs/` 三处 | `App.js` / `App.d.ts` / `models.ts` 手同步；**禁跑 `wails generate module`**（本仓 `wailsjs/` 不入库，干净检出按 `AGENTS.md` §2 前置链生成；生成会覆盖手补内容） |
| `app_services.go` 两处装配 | `AppServices` 字段与 `NewAppServices` 构造行各一处；构造纯 new，生命周期副作用留 startup/shutdown |
| `main.go` `RPCHiddenMethods` | 十个网址方法全部**不加入**隐藏清单，零改动（决策 12） |
| 面板四处同改 | `SIDEBAR_PANELS`、`panelIconMap`、`Home.vue` v-show、`SettingsPanel.vue` 快捷键；老 id `prompts` 由 `normalizeSidebarOrder` 与 `useSessionState` 原位迁移为 `personal-data` |
| 设置段 | `shortcutOpenWebLinks` 与 `shortcutOpenOverview` 的 json key 须与 Go `model/settings.go` 逐字一致，经 `EnsureAllDefaults()` 与 `PrivateCopy()` 两单点收编，Save 到 Get 到磁盘 JSON 往返断言覆盖 |
| 双签页状态 | `uiStore.personalDataTab` 内存态，不入会话快照，重启默认「网页地址缓存」签页 |

## 4. 决策 12 全量开放与缓解

### 4.1 与父任务隐私约定的差异

| 项 | 内容 |
|---|---|
| 父任务约定原文 | `.trellis/tasks/11-24-personal-dashboard/prd.md:44`：「隐私数据面须加入 `main.go` `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」 |
| 本任务选择 | 用户在充分知悉「网址列表含浏览痕迹、`server/rpc.go` 反射默认开放、调研建议默认隐藏」后，明确选择全量开放：十个网址 App 方法不进 `RPCHiddenMethods`，前端 `isBrowserChannel()` 不隐藏面板、速开弹窗与数据面 |
| 差异性质 | 浏览器访问通道可见个人浏览痕迹；与父任务工程约束存在显式差异 |
| 处置 | **本任务不擅自改写父任务约束**，差异在任务目录 `delivery.md` 显式登记，供父任务合并时复核；如需收紧通道，须由父任务另行裁决 |

### 4.2 缓解措施（不降低既有检查）

| 环节 | 措施 |
|---|---|
| 落盘前 | `normalizeWebLinkURL` 内置 http(s) allowlist，`javascript:` / `file:` / `vscode:` 等协议不入库 |
| 出口前 | 所有打开消费点统一走 `openWebLink` 二次校验，再调 `runtime.BrowserOpenURL`；`frontend/src/transport/events.js` 的 serve 桥属出口实现豁免，不删除、不绕过 |
| 原生对话框 | `app_preview.go` 的 `wailsRuntimeUnavailable` 守卫保持原样；serve 模式由前端标准文件能力提供等价导入导出，不触碰守卫 |
| 通道既有机制 | 浏览器通道认证、审计、令牌与 IP 封禁机制保持生效；速开组件内 `window.open` / `location.href` 零命中 |

## 5. 双通道导入导出

Go 侧只做文本进出（`ExportWebLinksJSON` / `ImportWebLinksJSON`），不弹对话框、不感知通道；文件 IO 由 `frontend/src/utils/webLinkFile.js` 按 `isBrowserChannel()` 分流。

| 环节 | 桌面模式 | 浏览器访问模式 |
|---|---|---|
| 导出 | `ExportWebLinksJSON()` 取文本 → `SaveFileDialog('web_links.json', filters)` → 空路径视为取消 → `SaveFile(path, text, 'utf-8')` | Blob 建 `URL.createObjectURL` → 临时 `a[download]` 触发 → 回收节点与 URL；不调任何原生对话框 |
| 导入 | `OpenFileDialog` → `ReadFileBytes` 返回 `*model.FileBytes`（先判 `error` 与 `tooLarge`）→ `decodeBase64Utf8(bytes.base64)` | 临时 `input[type=file]` → `FileReader.readAsText(file, 'utf-8')`；取消经 `cancel` 事件与空 `files` 双路识别 |
| 还原编码 | 必须走 `utils/base64.js` 的 `decodeBase64Utf8`，**禁裸 `atob`**（中文 UTF-8 双重编码乱码） | 由 `FileReader` 直接按 UTF-8 读取，不涉及 base64 |
| 取消语义 | 对话框空串或空数组返回 `null`，调用方静默不弹错误 | `cancel` 或空 `files` 返回 `null`，静默不弹错误 |
| 失败语义 | 整批校验失败（`E_WEB_LINK_IMPORT_INVALID`）与文件读取失败均上抛，经 `handleError` 分流 | 同左；`input.click()` 抛异常时临时节点可能残留，见第 8 节 |

导出文件再次导入时全部命中归一 URL 重复，等价于空操作；`schemaVersion` 兼容 0（老备份无版本字段）与 1，其余整批拒绝，`exportedAt` 仅写入导出文本。E2E 只测桌面默认通道，浏览器等价性由组件单测以 `vi.mock` 注入 `isBrowserChannel` 两取值覆盖，禁为 E2E 伪造全局通道态。

## 6. 目录与界面口径

| 项 | 口径 |
|---|---|
| 目录形态 | 路径字符串归属，目录节点由网址 `Path` 集合经 `buildTree` 派生；固定虚拟根「全部网址」`path=''`；空目录不可见，不提供预建、删除与拖拽排序入口 |
| 改键入口 | 工具栏按钮，不新增 el-tree 右键事件面；重命名与移动共用 `MoveWebLinkFolder`，不拆两个 RPC |
| 展开面 | `syncExpandedKeysFromStore` 单点（可达展开面过滤，收起须 `nextTick` 并连带剔除展开中子孙）；批量展开收起经 `store.nodesMap`，禁直改 `expandedKeys` |
| 改键成功后 | 选中目录复位到虚拟根，展开面重建为全展开，与首次加载一致 |
| 筛选默认档 | `statusFilter` 默认「全部」；「未读」「归档」为另两档。第 16 节裁决 2 明确接受该默认，改动默认档会造成 E2E 回归 |
| 列表与速开筛选 | 共用 `filterWebLinks` 单点，关键词覆盖标题、网址、标签、路径、备注，状态与目录前缀三者取交集 |
| 打开后处理 | 记录保留，不自动删除、不自动归档；打开仅更新 `LastOpenedAt` 与 `OpenCount` |

## 7. 速开弹窗链路

`WebLinkQuickOpenDialog.vue` 是独立轻量弹窗，`CommandPalette.vue` 零改动；组件不 import `isBrowserChannel`，零通道分叉。

| 步骤 | 落点 | 语义 |
|---|---|---|
| 1 | `Home.vue` `handleGlobalKeydown` | `Ctrl+Alt+W`（可录制修改）命中后经三重焦点守卫，置 `uiStore.webLinkQuickOpenVisible=true` |
| 2 | 弹窗 `computed` get/set | 消费标志位，`watch(visible)` 打开触发加载、`nextTick` 聚焦输入框 |
| 3 | `ListWebLinks()` | 打开时一次拉全量；`loadSeq` 单调递增，旧响应 `seq!==loadSeq` 直接丢弃；关闭时递增使在途请求失效，禁归零（会与快速重开的新请求撞号） |
| 4 | `filterWebLinks` | `status='all'`、`folderPath=''`、不额外排除归档；无关键词展示全量、结果区滚动不截断 |
| 5 | `selectItem` | **先**消费 `openWebLink(link.url)` 返回值；`false` 时 `ElMessage.warning` 提示且不调 `RecordWebLinkOpen`、不关闭弹窗；`true` 时才 `await RecordWebLinkOpen(link.id)` 再关闭 |
| 6 | 记录失败 | `RecordWebLinkOpen` 抛错经 `handleError` 上报后仍关闭弹窗（外链已由系统浏览器打开） |

### 7.1 与列表侧「先记录再打开」的差异

| 消费点 | 顺序 | 原因 |
|---|---|---|
| 面板列表 | 先 `RecordWebLinkOpen`，再打开，再重拉 | 第 16 节裁决 1 明确保持现状；后端落盘前已有 http(s) allowlist，非 http(s) 仅可能来自手改脏数据 |
| 速开弹窗 | 先 `openWebLink` 取返回值，放行后才记录 | 守卫返回 `false` 时避免脏记一次访问；第 18 节裁决 4 指定，禁在出口前另写协议正则 |

## 8. 已接受边界与残余风险

| # | 边界或风险 | 来源 | 影响与处置 |
|---|---|---|---|
| 1 | 目录计数徽标按 `Path` 原始大小写派生，筛选判定大小写不敏感 | 第 17 节裁决 1 | 手改脏数据同时存在 `工作/DEV` 与 `工作/dev` 时，徽标数可不等于筛出条数；不归并徽标键，正常录入路径已归一 |
| 2 | 前端 `toLowerCase()` 与 Go `strings.EqualFold` 在 `İ` / `ß` 等 Unicode 特殊折叠字符上存在理论差异 | 第 16 节裁决 3、第 19.2 节第 1 项 | 仅手改脏数据可达，本期不改代码，登记备查 |
| 3 | 浏览器文件选择取消依赖 `cancel` 事件与空 `files` 双路，极旧环境可能静默挂起；`input.click()` 抛异常时留游离节点 | 第 17 节裁决 4、第 19.2 节第 3 项 | 现代 Chromium / WebView2 支持；加 window 级 focus 兜底会触碰 E2E 监听计数规则，本期接受 |
| 4 | 读取文件失败或过大抛普通 `Error`，经 `handleError` 走 error 级 | 第 17 节裁决 5 | 属通用错误面，不为一次性场景新增错误码 |
| 5 | `RecordWebLinkOpen` 失败后仍关闭弹窗 | 第 20 节裁决 3 | 外链已放行，弹窗无继续停留必要；若后续要求停留须另作裁决 |
| 6 | `statusFilter` 默认「全部」 | 第 16 节裁决 2 | 防后续改默认档造成 E2E 回归；改动须同步 E2E 与单测 |
| 7 | E2E 改键桩的「跳过 1 条重复」与「总数 2 → 2」并存 | 第 19.2 节第 6 项 | 桩只验证结果面板渲染与总数取重拉列表长度，不模拟后端落盘；后端「源侧重复不落库 → 4 → 3」由组件单测覆盖 |

## 9. T4 后续 PR

| 项 | 内容 |
|---|---|
| 待办 | 概览 header-actions 常用网址入口 |
| 解锁条件 | `2026-12-14 09:07` T4 门槛取证判定解锁后另立任务 |
| 本期边界 | 概览 `OverviewView.vue`、`GetOverviewSnapshot` / `OverviewSnapshot`、T4 埋点 watch 与主看板 5 模块零改动；常用网址区仅落在「个人数据」面板内 |
| 复用口径 | 常用网址 `favoriteWebLinks` 单点已为面板与后续概览入口共用，后续 PR 不得另造排序口径 |

## 10. 验证矩阵与正误对照

> 本节登记可执行断言点，供后续修改网址域时回归；门禁命令与实际结果见任务目录 `delivery.md` §5。用例字符串均取自现有单测，禁在文档中臆造输入形态。

### 10.1 Good / Base / Bad 三态

| 场景 | Good | Base | Bad | 期望结果 |
|---|---|---|---|---|
| URL 归一（`service/web_link_test.go:314-322`） | `"HTTPS://Example.COM:443"` → `"https://example.com/"` | `"http://example.com:80/"` → `"http://example.com/"` | `"javascript:alert(1)"` | 前两者归一后等价，撞车时返回 `E_WEB_LINK_DUPLICATE`；后者由 http(s) allowlist 拒绝，返回 `E_WEB_LINK_URL_INVALID` |
| 目录前缀（`frontend/src/utils/__tests__/webLink.spec.js:119-127`） | `工作/DEV` 与 `工作/dev` 视为同目录 | `工作/DEV/docs` 命中前缀 `工作/dev` | `ab/x` 不得命中前缀 `a` | 先段边界后忽略大小写，与后端 `strings.EqualFold` 同语义 |
| 目录改键（`service/web_link_test.go:664-680`、`WebLinkCachePanel.spec.js:452-466`） | 改写旧前缀下全部后代 | 目标侧同 URL 重复时 `moved=0` 仍原子落盘 | 新前缀为旧前缀子目录、操作虚拟根、旧前缀零命中 | 前两者落盘无半态；后者返回 `E_WEB_LINK_FOLDER_MOVE_INVALID` |
| 速开打开链路（`WebLinkQuickOpenDialog.spec.js:197-257`） | http(s) 网址经 `BrowserOpenURL` 转发后才记录并关闭 | `RecordWebLinkOpen` 失败经 `handleError` 后仍关闭 | 非 http(s) 手改脏数据 | 守卫返回 `false` 时零转发、零记录、弹窗保持打开 |

### 10.2 测试断言点

| 层 | 断言点 | 位置 |
|---|---|---|
| Go 单测 | 归一幂等、归一 URL 去重、编辑自身等价 URL 放行、改键合并跳过、加载期脏条目剔除与损坏留底、导入整批校验 | `service/web_link_test.go` |
| 前端工具单测 | 段边界与大小写不敏感、固定 `FOLDER_LEAF` 计数、双通道文件 IO 十四条（含取消语义、`bytes.error` 与 `decodeBase64Utf8`） | `webLink.spec.js` / `webLinkFile.spec.js` |
| 组件单测 | 改键 `4 → 3` 真实减少、速开守卫失败零记录、`loadSeq` 旧响应丢弃、`vi.mock` 两取值下链路一致 | `WebLinkCachePanel.spec.js` / `WebLinkQuickOpenDialog.spec.js` |
| E2E | 桌面导出调用链 `SaveFile(path, text, 'utf-8')`、改键明细与树重建、`Ctrl+Alt+W` 后 `getWailsCalls(page, 'BrowserOpenURL')` 参数与顺序、Esc 零副作用 | `web-link-cache.spec.js` / `web-link-quick-open.spec.js` |
| 静态守护 | 四个脚本 `--selftest` 与正式检查两步（window 监听覆写、面板 id 硬编码、图标映射、依赖分档） | `scripts/` |

### 10.3 正误对照：目录前缀判定

#### 错误

```js
// 裸 startsWith：大小写敏感，且前缀 'a' 会误命中 'ab/x'
if (String(link.path).startsWith(folderPath)) { /* 命中 */ }
```

#### 正确

```js
// 复用单点：先判「恰等或 prefix/」段边界，再忽略大小写
if (webLinkPathBoundaryMatch(link.path, folderPath)) { /* 命中 */ }
```

**原因**：后端 `webLinkPathPrefixMatch` 用 `strings.EqualFold` 加段边界；前端口径不一致会出现「筛得到、改不到」，且相邻前缀误命中。该单点同时被列表筛选与改键前端防环预检消费，禁另造比较逻辑。

## 11. 总结

本文把网址域的九个契约面收敛为可核查的单点：`normalizeWebLinkURL` 管协议与归一，`mergeWebLinks` 管去重，`rewriteWebLinkPath` 与 `webLinkPathBoundaryMatch` 管路径边界，`buildWebLinkFolderCountMap` 管计数，`openWebLink` 管外链出口。跨层改动须同时核对十个 App 方法、六个错误码四处同步、`wailsjs` 三处手同步与 `AppServices` 两处装配；决策 12 的全量开放与父任务隐私约定存在显式差异，缓解措施不降低既有检查，差异留待父任务合并时复核。第 8 节七项边界均为裁决接受的残余风险，非待修缺陷；概览入口按 T4 判定解锁后另立 PR。
