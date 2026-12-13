# 网页地址缓存契约（个人数据侧边栏）

> 适用范围：侧边栏「个人数据」一级面板下的「网页地址缓存」签页、`Ctrl+Alt+W` 速开弹窗，以及其 Go 后端数据面、跨层绑定、双通道文件导入导出与浏览器通道开放边界。本文登记 2026-11-28 至 2026-11-29 任务 `11-28-personal-data-sidebar-web-links` 的深度契约与裁决口径，并按 2026-12-01 任务 `12-01-web-links-folder-create-autofocus` 的 D1–D9 裁决修订显式目录清单、目录控件与弹窗聚焦口径（D8/D9 为代码审核后的「全部修」裁决）；钩子级必知规则另见 `AGENTS.md`「关键规则」清单。提示词签页本体契约见 [prompt-library.md](prompt-library.md)，外链出口通用 ADR 见 [url-opening.md](url-opening.md)，`data/` 原子写通用契约见 [data-atomic-write.md](data-atomic-write.md)。

## 目录

1. [数据模型与落盘](#1-数据模型与落盘)
2. [单点函数](#2-单点函数)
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

数据文件为 `data/web_links.json`，顶层对象结构 `{schemaVersion:1, links:[...], folders:[...]}`（`folders` 带 `omitempty`，空清单时不写出该键，落盘文件与导出文本同形态）；`schemaVersion` 按 D6 保持 1，`folders` 为可选的显式目录清单（`[]string`），旧 0/1 文件与该字段缺失时按空清单加载；导出文本额外带 `exportedAt`（落盘文件不带）。目录节点有两个来源：网址 `Path` 集合，以及 `folders` 显式清单（手动新建的空目录持久化，刷新 / 重启后仍可见）；二者在前端求并集后统一交给 `buildTree` 派生。`model/` 侧不为目录清单新增 struct，三方法均返回普通 `[]string`。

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

显式目录清单 `folders` 是顶层字段而非 `model/` 结构：`Folders()` 返回清单副本，`CreateFolder` / `DeleteFolder` 返回更新后的完整清单（均为普通 `[]string`）；路径归一复用 `normalizeWebLinkPath`，空串（虚拟根）不得入清单。

### 1.3 落盘与失败语义

| 环节 | 实现 | 约束 |
|---|---|---|
| 整体写入 | `service/web_link.go` `saveLocked` 统一走 `util.SaveJSON`（同目录临时文件、fsync、原子替换），`links` 与 `folders` 进同一次 `webLinkFile` 序列化 | 禁新增 `os.WriteFile` 直写或自建临时文件加改名；**禁拆成两次写**（D3） |
| 损坏留底 | `loadLocked` 解析失败或 `schemaVersion` 非 0/1 时走 `util.BackupCorruptFile`，再降级空列表与空目录清单并记 `Logger().Warn` | 留底按内容摘要命名，同内容恒一份；降级不阻塞面板打开 |
| 加载期清洗 | 逐条重新校验 ID / URL / Path，剔除脏条目并记 Warn；标签与来源归一，`UpdatedAt<=0` 回落 `CreatedAt`；`folders` 逐项归一、剔除非法 / 空 / 重复项并记 Warn | 既有记录加载后按归一 URL 参与去重，异常 URL 保守回落原串；目录重复按 `webLinkFolderExists` 的 `EqualFold` 全等判定 |
| 写路径 | 新增、编辑、删除、打开记录、剪贴板批量、文件导入、目录改键、目录创建 / 删除全部先构造全量新 `links` 与 `folders`，经 `commitLocked` 一次性落盘 | 落盘失败同时回滚 `s.links` 与 `s.folders` 至调用前值，界面与磁盘无半态 |
| 改键落盘 | `RewriteFolder` 无条件落盘；网址 `Path` 与 `folders` 中命中旧前缀的条目（含子树）同步改写，共用一次 `commitLocked`；归一后的 old/new 前缀由 `rewriteWebLinkPath` 一次返回，清单改写与网址改写共用，禁二次归一 | 源侧条目全部因重复被跳过、或纯空目录只改清单（`Moved=0`、`Skipped=[]`）时仍须原子写；`next` 已删除这些重复项 / 清单已改写，不落盘会让内存与磁盘分叉；不同步清单会留下幽灵旧空目录（D3/D8） |
| 备份携带 | `ExportJSON` 写入 `folders`；`ImportJSON` 与 `links` 同批校验、合并去重后同一次原子落盘 | 目录清单只从备份 `folders` 字段还原，**禁从 `links[].Path` 推导**（D4）；新增 / 编辑网址、剪贴板批量不写清单 |

## 2. 单点函数

单点函数是口径唯一真相源，新增消费方必须复用，禁另造一套比较、去重或路径判定逻辑。

| 单点 | 位置 | 职责 | 主要消费方 |
|---|---|---|---|
| `normalizeWebLinkURL` | `service/web_link.go` | RFC 3986 §6.2.2 / §6.2.3 归一（scheme、host 小写，百分号编码大写化与未保留字符解码，默认端口 80/443 去除，点段移除，空路径补斜杠）+ http(s) allowlist | 新增、编辑、剪贴板批量、文件导入、目录改键去重、加载期脏条目剔除 |
| `mergeWebLinks` | `service/web_link.go` | 既有记录全部保留不覆盖；新入条目与既有或本批前序归一 URL 重复时跳过并计入明细 | 文件导入、剪贴板批量、目录合并 |
| `rewriteWebLinkPath` | `service/web_link.go` | 按「恰等或前缀加斜杠」边界改写旧前缀下全部后代 `Path` + 显式清单命中判定；禁操作虚拟根、禁移入自身子树、**网址与清单皆零命中才拒绝**；新前缀为空表示移到根；改写后与目标侧经 `mergeWebLinks` 合并；一次归一并返回归一后的 old/new 前缀供清单改写复用 | `MoveWebLinkFolder`（D8 第 1 项） |
| `webLinkPathBoundaryMatch` | `frontend/src/utils/webLink.js` | 与后端 `webLinkPathPrefixMatch` 同口径的目录前缀判定：先段边界后 `EqualFold` 语义，虚拟根恒匹配 | `filterWebLinks`、改键前端防环预检、目录树筛选、删除目录前端即时守卫与级联计数 |
| `buildWebLinkFolderCountMap` | `frontend/src/utils/webLink.js` | 目录递归计数，每条网址转为「所在目录 + 固定 `FOLDER_LEAF`」伪文件后按条累加 | 目录树徽标（显式空目录不产生计数） |
| `openWebLink` | `frontend/src/utils/webLink.js` | 外链唯一出口：`/^https?:\/\//i` 守卫通过才调 `runtime.BrowserOpenURL`，返回布尔值供调用方分流 | 列表打开、常用网址区、速开弹窗 |

### 2.1 关键口径细则

| 口径 | 结论 |
|---|---|
| URL 去重键 | 「归一 URL 全等即重复」，复用 `webLinkURLKeys`；单条新增与编辑改 URL 撞车走 `webLinkURLConflict` 拒绝（`E_WEB_LINK_DUPLICATE`），编辑不改 URL 放行 |
| 目录边界 | 恰等或 `prefix/`，禁裸 `startsWith`；`'a'` 不得误命中 `'ab/x'`；后端 `webLinkPathPrefixMatch` 用 `strings.EqualFold`，前端 `webLinkPathBoundaryMatch` 内部复用导出的 `webLinkPathEqualFold`（`toLowerCase()` 全等，禁组件内另写） |
| 目录名归一 | `normalizeWebLinkPath` 反斜杠转正斜杠、去首尾斜杠，拒绝空段、`.` / `..`、NUL、`%`、`_`、`\|`、空白与控制字符；前端 `normalizeWebLinkPathInput` 同口径，仅作即时反馈，后端为最终防线 |
| 计数伪叶子 | 固定 `FOLDER_LEAF` 常量，禁以 `link.id` 作伪文件名（脏数据 ID 含斜杠会被拆成目录段误计子目录） |
| 常用网址 | `favoriteWebLinks` 单点：固定项（含已归档）全部置顶、彼此按 `OpenCount → LastOpenedAt → CreatedAt → ID` 排序；不足 8 条时从未归档非固定项按同一键链补足；固定项超过 8 条不截断 |

### 2.2 显式目录清单相关单点（2026-12-01 新增）

上表六个单点仍是口径唯一真相源；显式目录清单与弹窗聚焦新增以下单点，新增消费方必须复用，禁另造比较、去重、路径收集或聚焦逻辑。

| 单点 | 位置 | 职责 | 主要消费方 |
|---|---|---|---|
| `webLinkFolderExists` | `service/web_link.go` | `strings.EqualFold` 全等判定清单重复（非前缀匹配） | 创建查重、加载期清洗、导入合并、改键后去重 |
| `mergeWebLinkFolders` | `service/web_link.go` | 既有项全部保留、新入项按上述单点去重追加，空串（虚拟根）不入清单 | 创建目录、文件导入 |
| `rewriteWebLinkFolderPaths` | `service/web_link.go` | 按「恰等或 `prefix/`」边界同步改写清单中命中旧前缀的条目（含子树）；新前缀为空表示移到根，改写后去重 | `RewriteFolder` |
| `webLinkPathEqualFold` | `frontend/src/utils/webLink.js` | 与后端 `strings.EqualFold` 同口径的路径大小写不敏感全等比较，导出供组件复用，禁组件内另写 `toLowerCase()` 全等比较 | 删除目录守卫判定「清单内」、级联计数排除目标自身（D9 审核修复第 8 项） |
| `buildWebLinkFolderTree(links, folders)` | `frontend/src/utils/webLink.js` | 显式清单与网址 `Path` 求并集后复用 `buildTree`，中间层级自然派生、空目录可见；`folders` 缺省与旧调用形态等价 | 目录树、首次全展开面 |
| `collectWebLinkFolderPaths` | `frontend/src/utils/webLink.js` | 深度优先收集合并树全部路径（不含虚拟根 `''`），候选与展开面同源 | `el-autocomplete` 候选、`expandedKeys` 初始化 |
| `focusDialogFirst` | `frontend/src/utils/focusInput.js` | `@opened` + `nextTick` 聚焦单点：组合 selector **一次解析**目标，可编辑控件走 `focusInputAtEnd`，结果类弹窗按钮走原生 `focus()`；`resolveInputElement` / `resolveButtonElement` 共用 `resolveRootElement(target, selector)` 单点 | 5 个应用内 `el-dialog`（D9 审核修复第 10 项） |

## 3. 跨层契约

### 3.1 十三个 App 方法（`app_web_link.go`）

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
| `ExportWebLinksJSON` | `() (string, error)` | 纯文本出，不弹对话框、不感知通道；导出文本携带 `folders` |
| `ImportWebLinksJSON` | `(text string) (model.WebLinkImportResult, error)` | 纯文本进，整批校验后跳过重复合并；备份 `folders` 与网址同次原子还原 |
| `ListWebLinkFolders` | `() ([]string, error)` | 一一委托 `Folders()`，返回显式目录清单副本（虚拟根不在清单内） |
| `CreateWebLinkFolder` | `(path string) ([]string, error)` | 一一委托 `CreateFolder(path)`，归一、查重、追加、一次原子落盘，返回更新后完整清单 |
| `DeleteWebLinkFolder` | `(path string) ([]string, error)` | 一一委托 `DeleteFolder(path)`，归一、守卫、删除、一次原子落盘，返回更新后完整清单 |

三个目录方法参数一律普通 `string`，**禁引入具名 string 类型**（规避 `models.ts` 别名陷阱，见 [cross-layer-contracts.md](cross-layer-contracts.md)）；复用既有 `webLinkSvc`，`app_services.go` 两处装配与 `main.go` `RPCHiddenMethods` 零改动；按决策 12 全量开放，不进隐藏清单。

### 3.2 八个错误码与四处同步

| 常量 | 错误码 | 分流 | 触发条件 |
|---|---|---|---|
| `ErrCodeWebLinkURLInvalid` | `E_WEB_LINK_URL_INVALID` | warning | 网址为空、格式非法、含控制字符或非 http(s) 协议 |
| `ErrCodeWebLinkPathInvalid` | `E_WEB_LINK_PATH_INVALID` | warning | 目录路径含空段、相对段、NUL、`%`、`_`、`\|` 或控制字符 |
| `ErrCodeWebLinkNotFound` | `E_WEB_LINK_NOT_FOUND` | warning | 目标条目不存在或已被删除，列表已过期 |
| `ErrCodeWebLinkDuplicate` | `E_WEB_LINK_DUPLICATE` | warning | 归一 URL 与既有其他记录重复 |
| `ErrCodeWebLinkFolderMoveInvalid` | `E_WEB_LINK_FOLDER_MOVE_INVALID` | warning | 操作虚拟根、移入自身子树、网址与显式清单皆零命中（D8 第 1 项放宽为两者皆空才拒绝） |
| `ErrCodeWebLinkFolderExists` | `E_WEB_LINK_FOLDER_EXISTS` | warning | 新建显式目录与清单项重复（`webLinkFolderExists` 的 `EqualFold` 全等判定，2026-12-01 新增） |
| `ErrCodeWebLinkFolderNotEmpty` | `E_WEB_LINK_FOLDER_NOT_EMPTY` | warning | 删除显式目录时该目录或其任意子目录下仍有网址（`webLinkPathPrefixMatch` 段边界判定，2026-12-01 新增） |
| `ErrCodeWebLinkImportInvalid` | `E_WEB_LINK_IMPORT_INVALID` | error | 导入 JSON 整批校验失败（`folders` 项非法或为空亦整批拒绝）或落盘失败 |

八个码中前七个为预期拒绝 / 用户操作错误（warning），导入整批校验失败为 error。新增或变更错误码须四处同步：`model/app_error.go`、`frontend/src/utils/error.js` 的 `ErrorCode` 与 `WARNING_CODES`、`docs/spec/logging-and-errors.md` §4.3 错误码表，以及 service 侧实际抛出点；删除「非清单内目录」复用既有 `ErrCodeWebLinkNotFound`，不另造码。

### 3.3 跨层同步点位

| 点位 | 约束 |
|---|---|
| `frontend/wailsjs/` 三处 | `App.js` / `App.d.ts` / `models.ts` 手同步；**禁跑 `wails generate module`**（本仓 `wailsjs/` 不入库，干净检出按 `AGENTS.md` §2 前置链生成；生成会覆盖手补内容）。2026-12-01 三个目录方法只返回 `[]string`，无新增 `model/` struct，故本次 `models.ts` 零改动，`App.js` / `App.d.ts` 两处手补 `Array<string>` |
| `app_services.go` 两处装配 | `AppServices` 字段与 `NewAppServices` 构造行各一处；构造纯 new，生命周期副作用留 startup/shutdown；三个目录方法复用 `webLinkSvc`，本次零改动 |
| `main.go` `RPCHiddenMethods` | 十三个网址方法全部**不加入**隐藏清单，零改动（决策 12） |
| 目录清单结构 | `folders` 是 `webLinkFile` 顶层可选 `[]string`，不是 `model/` 导出 struct；`webLinkFile` 同时承载落盘文件与导入导出文本，`schemaVersion` 保持 1 |
| 面板四处同改 | `SIDEBAR_PANELS`、`panelIconMap`、`Home.vue` v-show、`SettingsPanel.vue` 快捷键；老 id `prompts` 由 `normalizeSidebarOrder` 与 `useSessionState` 原位迁移为 `personal-data` |
| 设置段 | `shortcutOpenWebLinks` 与 `shortcutOpenOverview` 的 json key 须与 Go `model/settings.go` 逐字一致，经 `EnsureAllDefaults()` 与 `PrivateCopy()` 两单点收编，Save 到 Get 到磁盘 JSON 往返断言覆盖 |
| 双签页状态 | `uiStore.personalDataTab` 内存态，不入会话快照，重启默认「网页地址缓存」签页 |

## 4. 决策 12 全量开放与缓解

### 4.1 与父任务隐私约定的差异

| 项 | 内容 |
|---|---|
| 父任务约定原文 | `.trellis/tasks/11-24-personal-dashboard/prd.md:44`：「隐私数据面须加入 `main.go` `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」 |
| 本任务选择 | 用户在充分知悉「网址列表含浏览痕迹、`server/rpc.go` 反射默认开放、调研建议默认隐藏」后，明确选择全量开放：十个网址 App 方法不进 `RPCHiddenMethods`，前端 `isBrowserChannel()` 不隐藏面板、速开弹窗与数据面；2026-12-01 新增的三个目录方法沿用该裁决，合计十三个方法仍全部开放 |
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

导出文本在目录清单非空时携带顶层 `folders` 显式目录清单（空清单受 `omitempty` 省略，与旧导出文本形态一致），导入备份时与 `links` 同一次 `commitLocked` 原子合并（D4 澄清：还原备份字段，不从 `links[].Path` 推导生成新目录）；导出文件再次导入在**网址维度**全部命中归一 URL 重复、等价于空操作，目录清单按 `webLinkFolderExists` 去重后不重复。`schemaVersion` 按 D6 保持 1（兼容 0 老备份无版本字段与 1，其余整批拒绝，`exportedAt` 仅写入导出文本）；旧 0/1 数据文件与旧导出文本缺 `folders` 时按空清单加载 / 导入，新版导出文本被旧版应用导入时未知字段由 `json.Unmarshal` 静默忽略仍可用，代价是版本号无法区分「v1 无 folders」与「v1 有 folders」（见第 8 节）。E2E 只测桌面默认通道，浏览器等价性由组件单测以 `vi.mock` 注入 `isBrowserChannel` 两取值覆盖，禁为 E2E 伪造全局通道态。`webLinkFile.js` 双通道 IO 与本节文件对话框链路零改动（D2）。

## 6. 目录与界面口径

| 项 | 口径 |
|---|---|
| 目录形态 | 路径字符串归属 + 显式清单双来源：`buildWebLinkFolderTree(links, folders)` 把网址 `Path` 集合与 `ListWebLinkFolders` 清单求并集后复用 `buildTree` 派生；固定虚拟根「全部网址」`path=''`；显式空目录可见，多级路径的中间层级自然派生（D1） |
| 目录来源 | 显式清单**只由「新建目录」按钮产生**；新增 / 编辑网址与剪贴板批量手录路径只写网址 `Path`，网址删除或迁走后派生目录自然消失；文件导入只还原备份自带的 `folders`，**禁从 `links[].Path` 推导**（D4） |
| 新建目录 | 左侧目录区「新建目录」按钮 + 弹窗，路径支持 `/` 多级（含中文），复用 `normalizeWebLinkPath`；重复按 `webLinkFolderExists` 的 `EqualFold` 全等判定拒绝（`E_WEB_LINK_FOLDER_EXISTS`）；成功后经 `store.nodesMap` 逐段展开祖先链 + `syncExpandedKeysFromStore` 单点回写，选中并展开新路径 |
| 删除目录 | 左侧目录区「删除目录」按钮 + `ElMessageBox.confirm` 二次确认；仅允许删除「在显式清单中、且无网址落入该目录或任意子目录」的空目录；前端 `webLinkPathBoundaryMatch` 即时判定 + 后端 `webLinkPathPrefixMatch` 二次拒绝（`E_WEB_LINK_FOLDER_NOT_EMPTY`，warning 级），非清单目录复用 `E_WEB_LINK_NOT_FOUND`；清单内判定复用 `webLinkPathEqualFold` 单点。**级联删除**：删除目标清单项时一并移除清单中位于该目录或其任意子目录下的全部显式项（段边界判定，不删网址），否则剩余子目录会重新派生父层级使删除看似无效；确认文案明示「将一并删除 N 个显式子目录」（N=命中清单项数，0 时沿用原删除文案），成功后 `ElMessage.success` 提示与 `before − after` 的实际删除数一致（D8 第 2 项 / D9 审核修复第 3 项） |
| 改键入口 | 工具栏按钮，不新增 el-tree 右键事件面；重命名与移动共用 `MoveWebLinkFolder`，不拆两个 RPC；`RewriteFolder` 同步改写显式清单中旧前缀条目（含子树），不产生幽灵旧目录（D3）；**网址与清单皆零命中才拒绝**，纯空目录改键只同步清单、`Moved=0`、`Skipped=[]`，仍无条件一次原子落盘（D8 第 1 项） |
| 目录路径控件 | 新增 / 编辑弹窗用 `el-autocomplete`（D7）：`fetch-suggestions` 由 `collectWebLinkFolderPaths(folderNodes)` 同源驱动，输入即写 `v-model`；**禁 `el-select filterable + allow-create`**（EP 2.14.5 键入不写 `v-model`，手输后不回车直接保存静默丢值）；空串表示根目录由 placeholder 承载；提交前仍经 `normalizeWebLinkPathInput` 归一，手输新路径不写入显式清单 |
| 弹窗自动聚焦 | 5 个应用内 `el-dialog`（新增 / 编辑、批量导入、目录改键、新建目录、JSON 导入结果）统一 `@opened` + `nextTick` 走 `focusDialogFirst`；有可编辑控件聚焦第一个，无编辑控件的结果弹窗聚焦「关闭」按钮；**禁 `@open`**（EP focus-trap 夺回焦点）；`ElMessageBox.confirm` 由 EP 自身接管，不注入（D5）。E2E 打开弹窗后须**先断言首个控件 `toBeFocused()`** 等 `@opened` 聚焦落定，再填充下游控件，否则初始聚焦与输入竞速，`el-autocomplete` 会随 blur 关闭候选下拉 |
| 展开面 | `syncExpandedKeysFromStore` 单点（可达展开面过滤，收起须 `nextTick` 并连带剔除展开中子孙）；批量展开收起经 `store.nodesMap`，禁直改 `expandedKeys` |
| 改键成功后 | 选中目录复位到虚拟根，展开面重建为全展开，与首次加载一致；`reloadAndRebuildFolders` 随 `load` 重拉目录清单，禁另造刷新编排 |
| 数据加载失败域 | `load()` 用 `Promise.allSettled` 拆三个 RPC 为独立失败域并逐个判 `status==='fulfilled'` + `Array.isArray` 守卫；网址 / 常用网址各自成功即赋值，目录清单单独失败只 `handleError` 上报且**保留旧值**（禁置空），互不牵连（D9 审核修复第 5 项） |
| 创建 / 删除刷新 | `CreateWebLinkFolder` / `DeleteWebLinkFolder` 已返回更新后的完整清单，成功后 `folders.value` 直接采用返回值，**禁再 `load()` 重拉三个 RPC**；创建后 `revealFolderPath`，删除后复位选中目录并 `syncExpandedKeysFromStore()`；`reloadAndRebuildFolders`（改键 / JSON 导入）保持重拉（D9 审核修复第 7 项） |
| 删除防重 | `deleteSelectedFolder` 用 `deletingFolder` ref 防重（与 `creatingFolder` 对称），入口拦截，置位范围覆盖 `ElMessageBox.confirm` 与 RPC，`finally` 复位（D9 审核修复第 6 项） |
| 筛选默认档 | `statusFilter` 默认「全部」；「未读」「归档」为另两档。第 16 节裁决 2 明确接受该默认，改动默认档会造成 E2E 回归 |
| 列表与速开筛选 | 共用 `filterWebLinks` 单点，关键词覆盖标题、网址、标签、路径、备注，状态与目录前缀三者取交集 |
| 打开后处理 | 记录保留，不自动删除、不自动归档；打开仅更新 `LastOpenedAt` 与 `OpenCount` |
| 目录宽度拖拽（2026-12-13） | 目录树与右侧列表间 4px 拖拽条（`data-action="sidebar-resize"`），`mousedown` 启动（`Home.vue` `.resize-bar` 先例的横向变体）、`mousemove` 按 `clientX` 增量更新、`mouseup` 摘除监听并持久化；宽度经 `localStorage` 键 `webLink.sidebarWidth` 跨重启保留（脏值 / 越界回落默认 208）；钳制 160–420px（下限对齐 900px 断点），CSS `min-width/max-width` 兜底（内联 style 压过媒体查询 width，**断点降宽须改 `max-width`**）；双击恢复默认；window 监听仅拖拽期间挂载、松手即摘 + `onBeforeUnmount` 兜底（对齐 E2E 监听「随使用态挂载」口径）。**jsdom 不实现 `MouseEvent.clientX`**（构造参数恒 0），单测经 `Object.defineProperty` 注入并在断言前 `nextTick` |
| 卡片视图（2026-12-13） | 状态筛选条右侧 `view-list` / `view-card` 双按钮切换，`viewMode` 默认 `'list'`（既有形态与 E2E 锚不变）；卡片网格 `repeat(auto-fill, minmax(240px, 1fr))`，单卡只展示必要信息（标题 / URL / 标签 / 状态 flag / 打开次数，备注仅给「备注」标记提示），操作按钮行与列表视图同 `data-action` 锚、整行 `@click.stop` 拦截冒泡防误开详情；卡片主体 `@click` 单入口开详情（禁 mousedown+click 双绑，frontend-visual-conventions）；两视图共用 `filteredLinks` 单一数据源，筛选 / 搜索 / 目录联动行为一致 |
| 网址详情抽屉（2026-12-13） | 卡片点击主体打开 `el-drawer`（右侧滑出，`size="min(480px, 92vw)"`，`append-to-body`）；**点击遮罩自动关闭**为用户裁决行为（EP 默认 `close-on-click-modal=true`，模板显式声明防回归）；展示列表不直接可见的字段：目录路径、备注全文、创建 / 更新 / 最近打开三时间（毫秒经 `formatWebLinkTimestamp` 单点，`utils/formatTime.js` 面向 Unix 秒不同源不复用）、来源；`lastOpenedAt=0` 显示「从未打开」；「打开」先关抽屉再走 `openWebLink` 唯一出口（`RecordWebLinkOpen` 后抽屉快照陈旧，不保留打开态）；「编辑」关抽屉后走既有编辑弹窗；`@opened` 聚焦走 `focusDialogFirst`（无编辑控件命中「打开」按钮原生 focus）。后端零改动（`ListWebLinks` 已含全部字段） |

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
| 8 | `schemaVersion` 保持 1 且 `folders` 为可选字段，版本号无法区分「v1 无 folders」与「v1 有 folders」 | 2026-12-01 D6 | 换取三条兼容链（旧 0/1 文件加载、旧导出文本导入、新导出文本被旧版应用导入）；本期显式接受，若后续需按版本分流须另立迁移裁决 |
| 9 | **已修复（D8 第 2 项）**：删除含显式子目录的父目录时曾因只删单个清单项、剩余子目录重新派生父层级而看似无效 | 2026-12-01 审核发现并裁决全修 | `DeleteFolder` 按 `webLinkPathPrefixMatch` 段边界级联移除目标项与全部显式子目录项，守卫仍先拦「目录或子目录下有网址」且不删网址；确认文案明示子目录数量、成功提示与实际删除数一致；断言移入 §10.1 / §10.2 与 E2E |
| 10 | 显式清单项与网址 `Path` 仅大小写不同时，目录树出现两个语义同目录节点 | 第 8 节第 1 项裁决延伸 | `normalizeWebLinkPath` 不改写大小写，`CreateFolder` 只按清单查重；`buildTree` 按原始段名分组、徽标亦按原始大小写派生，归并节点大小写会连带改动计数单点与既有裁决；同一大小写录入不受影响，本期登记备查 |
| 11 | **已修复（D8 第 1 项）**：纯显式空目录曾无法改键（旧前缀零命中守卫把清单同步改写一并挡掉） | 2026-12-01 审核发现并裁决全修 | `rewriteWebLinkPath` 放宽为「旧前缀下有网址**或**清单中有命中旧前缀的条目」即可改键，两者皆空才返回 `E_WEB_LINK_FOLDER_MOVE_INVALID`；纯空目录只同步清单、`Moved=0`、`Skipped=[]`，仍无条件一次原子落盘；断言移入 §10.1 / §10.2 与 E2E |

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
| 目录改键（`service/web_link_test.go`、`WebLinkCachePanel.spec.js`） | 改写旧前缀下全部后代，归一后的 old/new 前缀一次返回供清单改写复用 | 目标侧同 URL 重复时 `moved=0` 仍原子落盘；纯空目录只改清单同样落盘 | 新前缀为旧前缀子目录、操作虚拟根、网址与清单皆零命中 | 前两者落盘无半态；后者返回 `E_WEB_LINK_FOLDER_MOVE_INVALID` |
| 显式目录（2026-12-01 新增 Go 目录用例、`WebLinkCachePanel.spec.js` 目录用例） | 创建 `工作/项目/文档` 后树出现完整三级层级，重载（`NewWebLinkService(path)`）仍可见 | 导出文本携带 `folders`，导入同一备份还原且去重 | 重复目录 / 虚拟根 / 目录或子目录下仍有网址时删除 | 前两者由 `commitLocked` 一次原子落盘，计数徽标仍只数网址；后者分别返回 `E_WEB_LINK_FOLDER_EXISTS`、`E_WEB_LINK_PATH_INVALID`、`E_WEB_LINK_FOLDER_NOT_EMPTY` |
| 纯空目录改键（D8 第 1 项，原 §8 第 11 项已修复） | 清单 `工作/项目/文档` 无网址时 `RewriteFolder("工作/项目", "新项目")` 成功，清单变为 `新项目/文档` 且重载一致 | `Moved=0`、`Skipped=[]`，仍无条件一次 `commitLocked` | 网址与清单皆零命中（如 `"不存在"`） | 前两者无幽灵旧目录、无内存磁盘分叉；后者返回 `E_WEB_LINK_FOLDER_MOVE_INVALID`（`TestWebLinkFoldersRewriteEmptyFolderOnly`、E2E 空目录改键） |
| 级联删除显式子目录（D8 第 2 项，原 §8 第 9 项已修复） | 清单 `工作` / `工作/项目` / `工作/项目/文档` / `归档` 删 `工作` 后仅剩 `归档`，删除数 3，重载与磁盘一致 | 确认文案「将一并删除 2 个显式子目录」，成功提示「已删除 3 个显式目录」 | 子目录下仍有网址 / 相邻前缀 `devil/docs` | 前两者父与全部子层级消失、无关目录保留；后者守卫返回 `E_WEB_LINK_FOLDER_NOT_EMPTY` 且不删网址、段边界不误命中（`TestWebLinkFoldersDeleteCascadeGuardedByLinks`、E2E 级联删除） |
| 弹窗聚焦（`focusInput.spec.js`、`WebLinkCachePanel.spec.js` 五个 `@opened` 用例） | 5 个应用内 `el-dialog` 在 `@opened` 后焦点落在约定控件 | 结果类弹窗无可编辑控件，聚焦「关闭」按钮 | 绑 `@open` 时 EP focus-trap 夺回焦点 | 前两者 `document.activeElement` 可断言（组件单测须 `attachTo: document.body`）；后者真机不获焦，禁用 |
| 速开打开链路（`WebLinkQuickOpenDialog.spec.js:197-257`） | http(s) 网址经 `BrowserOpenURL` 转发后才记录并关闭 | `RecordWebLinkOpen` 失败经 `handleError` 后仍关闭 | 非 http(s) 手改脏数据 | 守卫返回 `false` 时零转发、零记录、弹窗保持打开 |

### 10.2 测试断言点

| 层 | 断言点 | 位置 |
|---|---|---|
| Go 单测 | 归一幂等、归一 URL 去重、编辑自身等价 URL 放行、改键合并跳过、加载期脏条目剔除与损坏留底、导入整批校验；目录清单创建 / 删除守卫 / 改键同步 / 落盘失败双回滚 / 导出携带与 0/1 兼容 / 加载期清单清洗；**纯空目录改键**（清单改写 + `Moved=0` + 重载一致）、**级联删除**（删除数量、守卫仍拦网址、不删网址）、`rewriteWebLinkPath` 返回归一前后缀供清单改写复用 | `service/web_link_test.go` |
| 前端工具单测 | 段边界与大小写不敏感、`webLinkPathEqualFold` 全等单点、固定 `FOLDER_LEAF` 计数、双通道文件 IO 十四条（含取消语义、`bytes.error` 与 `decodeBase64Utf8`）；`buildWebLinkFolderTree(links, folders)` 并集与空目录可见、`collectWebLinkFolderPaths` 同源候选、`focusDialogFirst` 输入 / 按钮两分支与「同一目标只解析一次」 | `webLink.spec.js` / `webLinkFile.spec.js` / `focusInput.spec.js` |
| 组件单测 | 改键 `4 → 3` 真实减少、速开守卫失败零记录、`loadSeq` 旧响应丢弃、`vi.mock` 两取值下链路一致；新建三级目录、删除双守卫与确认链、手输路径不写显式清单、改键后重拉清单、5 弹窗 `@opened` 聚焦（`attachTo`）；**`load()` 目录接口单独失败**时网址 / 常用网址仍渲染且清单保留旧值、**双击删除防重**只发一次 RPC | `WebLinkCachePanel.spec.js` / `WebLinkQuickOpenDialog.spec.js` |
| E2E | 桌面导出调用链 `SaveFile(path, text, 'utf-8')`、改键明细与树重建、`Ctrl+Alt+W` 后 `getWailsCalls(page, 'BrowserOpenURL')` 参数与顺序、Esc 零副作用；新建三级中文目录、删除守卫与 `:visible` + `.first()` 确认、`el-autocomplete` 候选点选、5 弹窗聚焦；**空目录改键**（`Moved=0` 仍提交、清单前缀改写）、**级联删除**（确认文案 N 个子目录、成功提示与实际删除数一致、无关目录保留） | `web-link-cache.spec.js` / `web-link-quick-open.spec.js` |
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

### 10.4 正误对照：目录路径控件与清单原子写

#### 错误

```vue
<!-- allow-create 键入不写 v-model：手输新路径不回车直接点保存会静默丢值 -->
<el-select v-model="draft.path" filterable allow-create>
```
```go
// links 与 folders 分两次落盘：第一次成功、第二次失败即产生半态
_ = s.commitLocked(nextLinks, s.folders)
_ = s.commitLocked(s.links, nextFolders)
```

#### 正确

```vue
<!-- el-autocomplete 输入即写 v-model，手输 / 点选都进入草稿 -->
<el-autocomplete v-model="draft.path" :fetch-suggestions="fetchFolderSuggestions" />
```
```go
// 两态一次原子写，失败由 commitLocked 一起回滚
if err := s.commitLocked(nextLinks, nextFolders); err != nil { return err }
```

**原因**：EP 2.14.5 `el-select` 的 `onInput` 只更新内部 `states.inputValue`，回车或点创建项才 `emit(UPDATE_MODEL_EVENT)`（`useSelect.mjs:270-276`）；`el-autocomplete` 输入即 `update:modelValue`。`util.SaveJSON` 是整体覆盖式原子写，拆成两次调用会让 `links` 与 `folders` 分别来自不同快照，第二次失败时磁盘只留前半态，且 `commitLocked` 的回滚只覆盖最后一次调用前的内存值。改键同步清单同理必须与网址 `Path` 同一次 `commitLocked`。

## 11. 总结

本文把网址域的契约面收敛为可核查的单点：`normalizeWebLinkURL` 管协议与归一，`mergeWebLinks` 管去重，`rewriteWebLinkPath` 与 `webLinkPathBoundaryMatch` 管路径边界，`buildWebLinkFolderCountMap` 管计数，`openWebLink` 管外链出口；2026-12-01 起新增 `webLinkFolderExists` / `mergeWebLinkFolders` / `rewriteWebLinkFolderPaths` 管显式目录清单，`buildWebLinkFolderTree(links, folders)` 与 `collectWebLinkFolderPaths` 管目录树合并与候选同源，`focusDialogFirst` 管 5 个应用内弹窗的 `@opened` 聚焦。跨层改动须同时核对十三个 App 方法、八个错误码四处同步、`wailsjs` 三处手同步（无新增 `model/` struct 时 `models.ts` 零改动）与 `AppServices` 两处装配；显式目录 `folders` 与 `links` 同次 `commitLocked` 原子写，`schemaVersion` 保持 1 以维持旧 0/1 文件、旧导出文本与新导出文本的兼容链（D6 代价见第 8 节第 8 项）。2026-12-01 代码审核后按用户「全部修」裁决落地 D8/D9：纯空目录可改键（网址与清单皆零命中才拒绝，`Moved=0` 仍原子落盘）、删除级联移除全部显式子目录（守卫仍拦网址、不删网址，确认文案与成功提示数量可核查）、`RewriteFolder` 归一收敛为一次、`load()` 三 RPC 独立失败域且目录清单失败保留旧值、创建 / 删除成功后不重复 `load()`、删除防重、清单内判定复用 `webLinkPathEqualFold` 单点、`focusDialogFirst` 一次解析；原第 8 节第 9/11 项已修复并移入第 10 节验证矩阵，其余九项仍为裁决接受的残余风险，非待修缺陷。决策 12 的全量开放与父任务隐私约定存在显式差异，缓解措施不降低既有检查，差异留待父任务合并时复核；概览入口按 T4 判定解锁后另立 PR。
