# 研究：网页地址临时缓存与快速打开交互惯例

- **查询**：桌面应用中「网页地址临时缓存 + 多标签 + 快速搜索 + 全局快捷键唤起 + 回车用系统浏览器打开」这一交互的业界惯例与实现要点，覆盖可比工具/模式、数据字段最小集、搜索与排序与去重与安全边界、全局快捷键与 WebView 焦点冲突，以及映射到本项目（Wails + Vue 3）既有约束。
- **范围**：混合（内部：仓内代码与 `docs/spec/` 规范检索；外部：官方文档与标准联网核验）。
- **日期**：2026-11-28。
- **关联任务**：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`，`prd.md` 第 85-87 行将本文件登记为调研产物。
- **角色边界**：本文只描述「已存在什么、在哪里、如何工作、外部资料如何记载」，不含实现方案评估、改进建议或代码改动。

## 摘要

**关键结论前置**：

1. **四类可比模式的核心差异在「排序权重」与「快捷键作用域」，而非字段集合**。浏览器书签（Chrome `BookmarkTreeNode`）、快速启动器（Raycast Quicklinks / Alfred Hotkey Trigger）、命令式速开（VS Code Quick Open）、稍后读服务（Raindrop.io）在字段上高度同构：`URL + 标题 + 标签 + 时间戳 + 固定/常用标记`；差异集中在「最近使用/相关度/固定」如何参与排序，以及快捷键是「窗口内 DOM 事件」还是「系统级全局热键」。
2. **数据字段最小集可收敛为 9 项**：`id`、`url`、`title`、`tags[]`、`note`、`createdAt`、`lastUsedAt`（或 `lastUpdatedAt`）、`pinned`、`source`；`domain`、`visitCount`、`order`、`broken` 属扩展项（依据见第 3 节）。Raindrop.io 另有 `pleaseParse` / `Parse URL` 的**可选**元数据抓取通道，且无效 URL 有降级解析形态。
3. **去重以 URL 归一化为前置条件**：RFC 3986 §6.2.2 / §6.2.3 给出大小写、百分号编码、点段、默认端口、空路径的归一化口径；Raindrop.io 提供 `POST /import/url/exists` 与 `duplicates.count` 两类重复识别面。Chrome 类型定义中 `BookmarkTreeNode` 未见 URL 唯一约束（浏览器内部策略本次未核验）。
4. **安全边界有两侧**：入口侧用 URL 解析器 + http(s) allowlist（OWASP SSRF Cheat Sheet：复杂格式用库而非正则、禁用重定向跟随）；出口侧在本项目已收口为 `runtime.BrowserOpenURL` 且出口内做 `/^https?:\/\//i` 校验，禁 `window.open` / `location.href`。标题抓取属于出站网络请求，涉及 SSRF、隐私与超时降级，PRD 已明确首版不做。
5. **「全局快捷键」在本项目语境下是应用级 DOM 快捷键**：Electron 文档明确区分「窗口内 DOM 快捷键 / 应用聚焦时的本地菜单 accelerator / 系统级 globalShortcut」三层；Win32 `RegisterHotKey` 与 Electron `globalShortcut` 均要求注册失败处理、保留键与注销。仓内既有证据表明 Wails v2 应用本身不注册系统级热键，冲突面在 WebView 内 DOM 事件与浏览器默认组合键。

## 目录

1. [调研方法与证据分级](#1-调研方法与证据分级)
2. [可比工具与模式](#2-可比工具与模式4-类)
3. [数据字段最小集](#3-数据字段最小集跨工具归纳)
4. [搜索、排序、去重、安全边界的通行做法](#4-搜索排序去重安全边界的通行做法)
5. [全局快捷键与 WebView 焦点冲突](#5-全局快捷键与-webview-焦点冲突)
6. [映射到本项目约束](#6-映射到本项目约束wails--vue-3)
7. [内部文件清单](#7-内部文件清单files-found)
8. [外部参考资料](#8-外部参考资料external-references)
9. [相关规范](#9-相关规范related-specs)
10. [总结](#10-总结)
11. [未确认与未核验事项](#11-未确认与未核验事项caveats--not-found)

---

## 1. 调研方法与证据分级

| 等级 | 定义 | 本次范围 |
|---|---|---|
| A | 联网抓取并核对正文的一手官方文档、标准文本、类型定义 | Electron / Microsoft Learn / Raycast Manual / Alfred Help / Raindrop.io API / RFC 3986 / OWASP Cheat Sheet / VS Code 官方 HTML 文档 / `@types/chrome` 类型定义 |
| B | 仓内源码、任务 PRD、`docs/spec/` 规范，带 `文件:行` 定位 | 第 6、7、9 节全部条目 |
| C | 本次不可达、仅记录 URL 供后续人工核验，不作为结论依据 | `wails.io`、`developer.chrome.com`、MDN、`raw.githubusercontent.com`、`cdn.jsdelivr.net` 等 |

> 外部站点为动态内容，全部核验日期为 **2026-11-28**；HTTP 状态与抓取结果逐条记录于第 8 节。

## 2. 可比工具与模式（4 类）

| 模式 | 代表资料 | 数据形态 | 检索与排序 | 打开动作 | 快捷键作用域 |
|---|---|---|---|---|---|
| 浏览器书签 / 管理器 | Chrome `chrome.bookmarks` API（`@types/chrome` 类型定义） | 树形节点：`id/title/url/dateAdded/dateLastUsed/parentId/index/children` | `search(query)` 按 URL 与标题匹配；对象查询 `query/url/title` 三条件 AND | 浏览器自身导航 | 浏览器内 |
| 快速启动器 | Raycast Quicklinks / Alfred Hotkey Trigger | 独立条目：Link + Name + Icon + Tags（多标签）+ Pin + Hotkey | 名称模糊搜索、标签过滤、固定置顶、frecency 排序、别名严格前缀匹配 | 系统默认应用 / Open With | **系统级**全局热键（可录制、冲突检测） |
| 命令式速开 | VS Code Quick Open（`Ctrl+P`） | 文件与命令索引 | 按文件名快速检索、最近打开循环、命令建议 | 在编辑器内打开 | **应用级**快捷键 |
| 稍后读 / 书签服务 | Raindrop.io REST API | 书签（raindrop）：`link/title/tags/excerpt/note/created/lastUpdate/important/broken/order` | 文本检索 + 过滤器 + 多档排序（创建时间、相关度、标题、域名、手动顺序） | 客户端/浏览器打开 | 服务自身 UI，非本文核验重点 |

### 2.1 浏览器书签 / 管理器（Chrome `chrome.bookmarks`）

依据 `https://unpkg.com/@types/chrome/index.d.ts`（`export namespace bookmarks`，A 级）：

- `BookmarkTreeNode` 字段：`id`（配置内唯一）、`title`、`url?`（点击书签时导航的 URL，文件夹省略）、`dateAdded?`（毫秒时间戳）、`dateLastUsed?`（书签最后打开时间，注释标注自 Chrome 114 起）、`dateGroupModified?`、`index?`、`parentId?`、`children?`、`unmodifiable?`、`folderType?`、`syncing`。
- `search(query: string | SearchQuery)`：字符串形态为「按词与引号短语匹配书签 URL 与标题」；对象形态的 `query` / `url` / `title` 三个属性**同时满足**才命中。
- 字段取舍特征：**无标签字段、无固定/常用字段、无备注字段**；组织手段是树形文件夹（`parentId` / `children` / `index`），「最近使用」只以 `dateLastUsed` 时间戳存在，排序策略未在类型定义中体现。

> Chrome 官方文档站 `developer.chrome.com` 本次不可达（超时），Firefox / MDN 的 `bookmarks.BookmarkTreeNode` 页面亦不可达；本小节字段结论取自社区维护的 `@types/chrome` 类型定义，非 Chrome 官方页面原文，见第 11 节。

### 2.2 快速启动器（Raycast Quicklinks / Alfred）

依据 `https://manual.raycast.com/quicklinks.md`、`command-aliases-and-hotkeys.md`、`keyboard-shortcuts.md`、`hyper-key.md`、`search-bar.md` 与 `https://www.alfredapp.com/help/workflows/triggers/hotkey/`、`features/default-results/`（均为 A 级）：

- **录入字段**：Quicklink 创建表单要求 `Link`（Web URL / 文件路径 / 文件夹 / deeplink / 带占位符的搜索 URL）与 `Name`、`Icon`（输入网站 URL 时自动取 favicon），可选 `Open With`（仅 Mac）、`Tags`（可多个）；保存动作为 `⌘↵` / `Ctrl↵`。`Autofill` 可从当前浏览器标签或剪贴板填充（仅 Mac、需 Automation 权限）。
- **检索面**：`Search Quicklinks` 支持按名称搜索与按标签过滤（`⌘P` / `Ctrl P` 打开过滤菜单）；Quicklinks 同时出现在 Root Search 与命令、应用混排；别名（alias）采用**严格前缀匹配**（精确匹配优先级最高、前缀匹配次之），与常规模糊搜索分开；Root Search 明确使用 fuzzy search。
- **排序与常用**：`Pin/Unpin` 把常用 Quicklink 固定在列表顶部；`Search Bar` 文档列出 `Add/Remove from Favorites` 与 `Reset Ranking`（清除 **frecency** 数据、恢复默认位置），说明排序含使用频率与最近度因素。
- **打开与回车**：Root Search `↵` 执行主操作；`⌘K` / `Ctrl K` 打开 Action Panel，含 Open / Open With / Edit / Duplicate / Copy Name/Link / Hide in Root Search / Delete 等动作。
- **快捷键**：Hotkey 是「系统级全局快捷键，Raycast 不在前台也能触发」；录制器提供实时显示、约 1.5 秒自动保存、**实时冲突检测（红色高亮并指出占用该组合的命令）**、清除按钮；默认全局键 `⌘ Space` / `Alt Space` 可自定义；`Hyper Key`（Windows 为 `win Ctrl Alt`）用额外修饰层降低与系统/应用快捷键冲突。
- **Alfred 侧**：Hotkey Trigger 通过直接按键录制组合键，`Action` 决定「继续后续对象」还是「显示 Alfred 并停止」，`Argument` 可选；`Related Apps` 可限定热键**仅在指定应用聚焦/失焦时生效**；`Focused App Variable` 传递当前应用标识。Default Results 可把 Safari / Chrome 浏览器书签纳入默认结果或用关键字前缀检索，并提供 `Search Scope`、`Fallback Searches`、`Applications Matching`。

### 2.3 VS Code Quick Open（`Ctrl+P`）

依据 `https://code.visualstudio.com/docs/getstarted/tips-and-tricks` 与 `userinterface`（HTML 页面，A 级）：

- `Quick Open` 默认快捷键 `⌘P`（Windows / Linux `Ctrl+P`），用途为「快速检索并打开文件」。
- **重复按 Quick Open 快捷键可在最近打开的文件之间循环**（官方原文：`Repeatedly press the Quick Open keyboard shortcut to cycle quickly between recently opened files`），说明最近使用是结果组织因素之一；官方页面未给出完整排序算法，见第 11 节。
- 输入 `?` 查看命令建议；输入 `edt` / `term` 等命令缩写加空格调出下拉；`↵` 打开选中项，`Right Arrow` 在后台打开且保持 Quick Open 开启；`Ctrl+Enter` 从 Quick Open 列表侧向打开。
- 该模式特征是**单一输入框 + 列表 + 上下键选择 + 回车执行**，且检索目标是可枚举的本地对象，不需要出站网络请求。

### 2.4 稍后读 / 书签服务（Raindrop.io）

依据 `https://developer.raindrop.io/v1/raindrops.md`、`v1/raindrops/single.md`、`v1/raindrops/multiple.md`、`v1/filters.md`、`v1/import.md`、`v1/tags.md`（均为 A 级）：

| 面 | 文档记载 |
|---|---|
| 主字段 | `_id`、`title`、`link`（URL）、`excerpt`（描述）、`note`（备注）、`tags`（字符串数组）、`created`、`lastUpdate`、`domain`、`type`、`cover`、`media`、`collection.$id`、`user.$id` |
| 常用 / 状态 | `important`（标记为 favorite）、`broken`（原链接不可达）、`cache`（永久副本）、`order`（手动排序，升序）；`Filters` 返回 `important.count`、`broken.count`、`notag.count`、`duplicates.count`、`tags[]`、`types[]` |
| 创建时可选字段 | `pleaseParse`（传空对象即后台自动解析 cover / description / html）、`created`、`lastUpdate`、`order`、`important`、`tags`、`media`、`cover`、`collection` |
| 检索与排序 | `search` 文本参数；`sort` 支持 `-created`（默认，创建时间倒序）、`created`、`score`（仅指定 search 时按相关度）、`-sort`（手动顺序）、`title` / `-title`、`domain` / `-domain`；另有 `page` 分页参数 |
| 去重 | `POST /import/url/exists` 接收 `urls` 数组，返回**已存在书签的 id 数组**；`Filters` 提供 `duplicates.count` |
| 元数据抓取 | `GET /import/url/parse` 返回 `title` / `excerpt` / `media` / `meta`（含 `canonical`、`site`、`tags`）；文档示例给出 `invalid_url`、`url_status_404` 时返回 `parser: "local"` 的降级结果 |
| 标签治理 | `GET /v1/tags` 返回 `{_id: 标签名, count}`；提供 `Rename tag` / `Merge tags` 接口 |

该模式明确把「元数据抓取」做成**可显式开启的参数**，并保留失败降级，而不是录入时的隐式行为。

---

## 3. 数据字段最小集（跨工具归纳）

**最小集**（四类模式交集 + 本项目 PRD 已提出的「固定/常用、来源」需求）：

| 字段 | 类型 | 是否必需 | 跨工具依据 | 本项目现状/对应位置 |
|---|---|---|---|---|
| `id` | 字符串 / 整数 | 必需 | Chrome `id`、Raindrop `_id`；Raycast Quicklink 有可编辑/复制/删除的对象身份 | `model/temp_todo.go:9`（16 位 hex 随机 ID）、`service/temp_todo.go:487-489`（熵源失败退化时间戳） |
| `url`（或 `link`） | 字符串 | 必需 | Chrome `url?`、Raindrop `link`、Raycast `Link` | 外链出口校验见 `docs/spec/url-opening.md:12,34-37` |
| `title` | 字符串 | 必需 | Chrome `title`、Raindrop `title`、Raycast `Name`、VS Code 结果标题 | `docs/spec/prompt-library.md:104`（提示词面板有空标题校验先例） |
| `tags[]` | 字符串数组 | 必需（本交互明确多标签） | Raindrop `tags`、Raycast `Tags`；Chrome 用文件夹代替 | `model/temp_todo.go:11`、`service/temp_todo.go:465-467`（去空白、丢空项、保序去重） |
| `note` | 字符串 | 建议最小集内 | Raindrop `note` / `excerpt`（两者分列：备注与描述）；Raycast 无备注字段 | 本项目暂无网址记录结构（`prd.md:24-25` 为本地 JSON 假设） |
| `createdAt` | 毫秒时间戳 / 日期串 | 必需 | Chrome `dateAdded`、Raindrop `created`、`TempTodo.CreatedAt` | `model/temp_todo.go:13`、`service/temp_todo.go:111` |
| `lastUsedAt` / `lastUpdatedAt` | 时间戳 | 必需（常用口径依据） | Chrome `dateLastUsed`（Chrome 114+）、Raindrop `lastUpdate`；VS Code 最近打开循环 | 现有看板指标 M1–M3 为快照、无时间窗（`docs/spec/dashboard-metrics.md:46`） |
| `pinned` / `important` | 布尔 | 必需（固定/常用） | Raindrop `important`、Raycast `Pin/Unpin` 与 Favorites | `docs/spec/dashboard-metrics.md:24` M1 口径使用「已 pin 仓库」概念 |
| `source` | 枚举字符串 | 建议最小集内 | Raycast `Autofill`（当前浏览器标签 / 剪贴板）、Raindrop `Import`、`PRD` 提及录入方式待定 | `prd.md:31-32,70` 把浏览器扩展/会话读取列为 Open Question 与 Out of Scope |

**扩展项**（非最小集，按模式差异存在）：`domain`（Raindrop 派生主机名）、`visitCount` / frecency 计数（Raycast `Reset Ranking` 只暴露结果，未暴露字段）、`order`（手动排序）、`broken`（失效标记）、`favicon` / `icon`、`collection` / 文件夹层级、`cache`（网页副本）、`hideInSearch`。

> 上述「最小集」是四类工具字段的归纳，不是对本项目数据结构的定义；本项目 PRD `prd.md:24-25` 已记录假设：元数据以手工录入/编辑为主、首版不自动抓取网页标题、不读取浏览器会话或历史、采用本地 JSON 持久化。

---

## 4. 搜索、排序、去重、安全边界的通行做法

### 4.1 搜索

| 做法 | 一手依据 |
|---|---|
| 检索字段覆盖标题、URL、标签 | Chrome `bookmarks.search` 字符串形态匹配 URL 与标题；Raycast `Search Quicklinks` 按名称搜索 + 按标签过滤；Raindrop `search` 文本 + `tags[]` 过滤器 |
| 多条件按 AND 收敛 | Chrome `SearchQuery` 对象形态：`query` / `url` / `title`「matching all specified properties」 |
| 模糊匹配与严格匹配分层 | Raycast Root Search 为 fuzzy search；alias 为严格前缀匹配，精确匹配优先级最高 |
| 标签作为独立过滤维度，而非仅拼进关键词 | Raycast `⌘P` / `Ctrl P` 过滤菜单；Raindrop `Filters.tags[]` 带 `count` |
| 键盘闭环：输入框 + 上下键选择 + 回车执行 + Esc 关闭 | Raycast `↑↓` / `↵` / `Esc`；VS Code Quick Open；仓内 `frontend/src/components/CommandPalette.vue:19-22`（`@keydown.down/up/enter/esc`）、`225-249`（`selectedIndex`）、`329-340`（输入防抖 + 结果截取） |
| 无 scheme 的域名可被识别为 URL | Raycast Search Bar「URL Detection」段落；Chrome / Raindrop 文档本次未见同等说明 |

### 4.2 排序

| 排序因子 | 一手依据 |
|---|---|
| 创建时间倒序为默认 | Raindrop `sort=-created` 明确标注 `default` |
| 检索态切换为相关度 | Raindrop `sort=score`，标注「only applicable when search is specified」 |
| 固定 / 收藏置顶 | Raycast `Pin/Unpin`（Keep your most used Quicklinks at the top）、Raindrop `important`、VS Code/Raycast Favorites |
| 最近使用 / frecency | Raycast `Reset Ranking` 明确清「frecency data」；Chrome `dateLastUsed`；VS Code 重复按 `Ctrl+P` 循环最近打开文件 |
| 手动顺序与标题、域名次序 | Raindrop `order` / `sort=-sort` / `title` / `-title` / `domain` / `-domain` |
| 稳定次级键防跨页漂移 | 仓内既有规范（`AGENTS.md` 关键规则行「检索排序（v8）」指向 `docs/spec/assets-management.md §10.1`）：三路径共用 `sortEntriesByOptions`，次级键链 `score→sortPath→sortNum→refID` |

### 4.3 去重

1. **先归一化再比较**。RFC 3986 §6.2.2「Syntax-Based Normalization」列举 case normalization、percent-encoding normalization、removal of dot-segments；§6.2.3「Scheme-Based Normalization」给出 http 的四个等价 URI（`http://example.com`、`http://example.com/`、`http://example.com:/`、`http://example.com:80/`），并说明空路径归一为 `/`、默认端口与空 `:port` 应移除。
2. **显式查询重复**。Raindrop `POST /import/url/exists` 返回已存在书签 id 数组；`Filters.duplicates.count` 提供重复链接计数面。
3. **重复数据的处理形态**：Raindrop 文档层面可见「先查存在性 + 过滤器统计重复」；Chrome `BookmarkTreeNode` 类型定义中未见 URL 唯一约束（文件夹层级 `index` 只约束顺序），但浏览器内部是否允许同 URL 多书签本次未核验。
4. **标签归一与去重**：仓内 `service/temp_todo.go:465-467` 的 `normalizeTempTodoTags`（去首尾空白、丢弃空项、按原顺序去重）是同类多标签录入的既有范式。

> 仓内 `docs/spec/assets-management.md` 等规范另有「每条目一事务」「批量绑定不级联」等口径，属素材域特有，本文不作为网址缓存的通行做法引用。

### 4.4 安全边界

| 边界 | 一手依据 / 仓内依据 |
|---|---|
| 协议 allowlist | OWASP SSRF Prevention Cheat Sheet「Application layer」：输入校验优先采用 **allowlist**；本项目 `docs/spec/url-opening.md:12` 的 `/^https?:\/\//i` 出口前置校验、`frontend/src/composables/useTerminal.js:179-184` 的 `openUrlInBrowser` 实现 |
| 用解析器而非正则处理复杂格式 | OWASP：复杂格式正则「difficult to maintain and highly error-prone」，应使用库；本项目既有实现为正则前缀校验（`url-opening.md:35`），属既有决策，本文不作评价 |
| 禁用重定向跟随 | OWASP：SSRF 场景下需关闭 web client 的重定向跟随，防止绕过输入校验（该条针对发起出站请求的场景，例如标题/元数据抓取） |
| 非 http(s) 协议拒绝 | `docs/spec/url-opening.md:52-53`：`file:` / `javascript:` / `vscode:` 不触发 `BrowserOpenURL`；`url-opening.md:17` 记载 `vscode://` 深链为已知待收口例外 |
| 标题抓取 = 出站请求，需失败降级 | Raindrop `pleaseParse` 与 `/import/url/parse` 均为显式可选参数，示例含 `invalid_url` / `url_status_404` 的本地解析降级；Raycast 的 favicon 自动填充属录入期自动取值 |
| 本项目不做自动采集 | `prd.md:24,70-71`：首版不自动抓取网页标题、不读取浏览器会话/历史、不引入外部服务 |

---

## 5. 全局快捷键与 WebView 焦点冲突

### 5.1 三层作用域（Electron 文档的区分）

| 层 | 定义 | 一手依据 |
|---|---|---|
| 窗口内 DOM 快捷键 | 在 renderer 进程用 `addEventListener` 监听 `keydown` / `keyup` | `https://www.electronjs.org/docs/latest/tutorial/keyboard-shortcuts`「Shortcuts within a window / In the renderer process」 |
| 应用聚焦时的本地快捷键 | `MenuItem.accelerator`，「Local keyboard shortcuts are triggered only when the application is focused」 | 同上「Local shortcuts」；`CommandOrControl` 跨平台修饰键归一、accelerator 大小写不敏感 |
| 系统级全局热键 | `globalShortcut.register`，「work even if the app does not have the keyboard focus」，须在 `app.whenReady()` 之后注册，`will-quit` 时 `unregisterAll()` | `https://www.electronjs.org/docs/latest/api/global-shortcut`；`register` 返回布尔值、提供 `isRegistered` |

Electron `webContents` 的 `before-input-event` 文档说明：该事件**在页面 `keydown` / `keyup` 派发之前**触发，调用 `event.preventDefault` 可同时阻止页面事件与菜单快捷键——这是「原生层与 WebView 内事件谁先拿到按键」的一手描述。Raycast 与 Alfred 的 Hotkey 属于第三层（系统级），VS Code Quick Open 与本项目现有快捷键属于第一层（应用内）。

### 5.2 冲突与可自定义快捷键的常见处理

| 处理 | 一手依据 |
|---|---|
| 录制式自定义 + 实时冲突检测 | Raycast Hotkey Recorder：实时按键显示、约 1.5 秒自动保存、**冲突时红色高亮并显示占用该组合的命令**、清除按钮 |
| 保留键与保留层 | Win32 `RegisterHotKey` 文档：`MOD_WIN` 组合由操作系统保留、`F12` 始终为调试器保留；仓内 `frontend/src/store/settings.js:80-82` `isReservedSidebarShortcut` 保留 `Alt+1..9` |
| 注册失败显式处理 | Electron `globalShortcut.register` 返回 `false` 表示失败；Win32 `RegisterHotKey`「typically ... fails if the keystrokes ... have already been registered for another hot key」，失败用 `GetLastError`；`MOD_NOREPEAT` 抑制按键自动重复产生多条通知；`WM_HOTKEY` 投递到窗口或线程消息队列，需消息循环处理 |
| 生命周期注销 | Electron `will-quit` → `unregister` / `unregisterAll`；Win32 同 `(hWnd, id)` 重复注册会保留旧热键，须显式 `UnregisterHotKey` |
| 跨平台修饰键 | Electron `CommandOrControl`（macOS ⌘ / Windows·Linux Ctrl）；`keyboard-shortcuts.md` 记载 macOS 非 QWERTY 布局下 `globalShortcut` 存在已知问题 |
| 额外修饰层规避冲突 | Raycast `Hyper Key`（Windows = `win Ctrl Alt`），用于「never clashes with your existing ones」 |
| 按聚焦应用限定生效范围 | Alfred Hotkey Trigger 的 `Related Apps` 与 `Focused App Variable` |
| 应用内焦点守卫 | 仓内 `frontend/src/views/Home.vue:541-562`：`isEditableTarget`（INPUT / TEXTAREA / SELECT / contentEditable）、`isAnyOverlayOpen`（`.el-dialog/.el-message-box/.el-drawer`）、`isTerminalFocused`；`564-674` 全局 `handleGlobalKeydown` 在输入框/对话框/终端聚焦时放行；`850-854` 监听挂在 `document` 并在卸载时注销 |

### 5.3 桌面 WebView 的具体冲突面

- **浏览器默认组合键被宿主吞掉**：`frontend/src/store/settings.js:15-17` 记录仓内实际决策——临时待办快捷键不用 `Ctrl+Shift+N`，因为「浏览器访问模式下会被 Chrome/Edge 吞掉（打开隐身窗口）」，改用 `Ctrl+Alt+N`（「在 WebView2 与浏览器下均无默认动作」）。PRD `prd.md:9` 以「类似 Ctrl+O」举例，`Ctrl+O` 在浏览器环境通常是「打开文件」默认动作，属同一类冲突面。
- **终端 / 输入框占用**：`Home.vue:610-613` 注释说明 `Alt+N` 在终端程序（tmux 等）用于切 tab，劫持会破坏终端内快捷键；`docs/spec/assets-management.md:534`（`AGENTS.md` 规则行引用）另记载 `Ctrl+V` 在素材面板与工作目录树之间的串台问题。
- **Wails v2 现状**：仓内 `.trellis/tasks/archive/2026-06/06-25-clipboard-fix/prd.md:43-45` 明确「Wails 应用本身不注册全局热键（无 `RegisterHotKey` 调用），所以问题不是系统级全局热键拦截，而是应用窗口内的 DOM 事件拦截」；本机 Go module 缓存 `github.com/wailsapp/wails/v2@v2.16.0/pkg/runtime/browser.go:7-11` 可见 `BrowserOpenURL(ctx, url)` 仅转调 `getFrontend(ctx).BrowserOpenURL(url)`，未见全局热键 API（本次未对 Wails 全量 API 做枚举，见第 11 节）。
- **PRD 口径**：`prd.md:21` 假设「全局快捷键」为应用获得焦点时的**应用级**快捷键，真正 OS 级全局热键需额外原生能力、不作为默认 MVP；`prd.md:70` 将 OS 级全局热键列入 Out of Scope；`prd.md:34,45` 把「作用域、默认组合键与冲突处理」列为待确认问题。

### 5.4 仓内可自定义快捷键的既有链路

| 环节 | 位置 |
|---|---|
| 默认值与保留键 | `frontend/src/store/settings.js:10-24`（`DEFAULTS`，含 `openPromptLibrary: ''`、`openOverview: ''` 默认空 = 不占键）、`30-34`（无修饰键时仅功能键白名单）、`80-82` |
| 解析 / 匹配 / 录制归一 | `settings.js:88-149`（`parseShortcut` / `matchShortcut` / `isValidShortcut` / `shortcutFromEvent`） |
| 加载 / 保存 / 冲突检查 | `settings.js:563-608`（`loadShortcuts` / `saveShortcuts`）、`624-645`（`checkConflict` 汇总 7 条可配置项 + `sidebarShortcut` 保留项） |
| 设置 UI | `frontend/src/components/SettingsPanel.vue:296-335`（快捷键页：录制态、重置、固定项展示）、`1495-1520`（`fixedShortcuts` / `shortcutLabels` / `customizableShortcuts`） |
| 后端字段与键名 | `model/settings.go:453-468`（`ShortcutCommandPalette`…`ShortcutOpenPromptLibrary` 等，json key 与前端逐字一致，见 `docs/spec/prompt-library.md:92` 及 `service/settings_test.go` 的往返断言） |
| 触发点 | `Home.vue:564-608`（命令面板 / 终端 / 剪贴板待办 / 提示词 / 概览分支）、`850-854`（document 监听注册与注销） |

---

## 6. 映射到本项目约束（Wails + Vue 3）

> 本节为**既有约束的落点描述**，逐条给出 `文件:行`，不含新增实现建议。

| 项目约束 | 依据（`文件:行`） | 与本交互的关系 |
|---|---|---|
| 外链打开唯一出口 `runtime.BrowserOpenURL`，出口内 http(s) 前置校验 | `docs/spec/url-opening.md:12,14-17,34-37,40-53`；`frontend/src/composables/useTerminal.js:179-184`；`docs/开发规范.md:257-273`；本机 Wails v2 `pkg/runtime/browser.go:7-11` | 速开面板回车打开、看板常用网址点击打开，均属「在系统默认浏览器打开 URL」消费点，按既有 ADR 归入同一出口；`file:` / `javascript:` / `vscode:` 等被出口守卫拦截；`url-opening.md:17` 记载 `vscode://` 深链为已知例外 |
| 禁 `window.open` / `location.href` | `docs/spec/url-opening.md:8,12,51`；`AGENTS.md:219` 关键规则行 | Wails v2 WebView2 下 `window.open` 产生内嵌导航/新 webview，不经系统 shell；回归口径为新增消费点 grep 零命中 |
| serve 模式等价实现 | `frontend/src/transport/events.js:396-398`（`BrowserOpenURL: (url) => window.open(url, '_blank', 'noopener')`）；`url-opening.md:15` | 属出口实现本身、ADR 明确豁免；浏览器通道下「系统默认浏览器」即浏览器自身 |
| `data/` 目录 JSON 必须 `util.SaveJSON` 原子写 | `util/json.go:19-33,34-67`（同目录 `CreateTemp` → `Sync` → `Rename`）；`docs/spec/data-atomic-write.md:5-11,19-28,50-57` | 网址缓存若采用本地 JSON 持久化，落盘入口属该契约覆盖范围；仓内先例：`service/temp_todo.go:374`、`service/prompt.go:235`、`service/favorites.go:61`、`service/settings.go:74,109`。`data-atomic-write.md:50-52` 另记载「整体覆盖模型 last-writer-wins」边界：手改 data 文件前须关闭 `workbench.exe` |
| 设置段增删双单点 `EnsureAllDefaults` / `PrivateCopy` | `model/settings.go:504-549`；`docs/spec/cross-layer-contracts.md:288-320`（三消费点 / 三写入口 / checklist）；`AGENTS.md:201` 关键规则行 | 若新增设置**指针段或带默认值的标量组**，按 checklist 在两单点各加一行；现有快捷键字段本身是标量字符串（`model/settings.go:453-468`），新增同类字段需保持 json key 与前端逐字一致（`prompt-library.md:92`） |
| 面板注册四处同改 | `docs/spec/prompt-library.md:82-97`（`settings.js` / `ActivityBar.vue` / `Home.vue` / `SettingsPanel.vue` + `model/settings.go` + `frontend/wailsjs/` 三处）；`frontend/src/store/sidebarPanels.js:10-29`（`SIDEBAR_PANELS` 真相源，第 10 项起无 `Alt+数字` 固定映射） | PRD `prd.md:12-13,41-43` 的一级面板改名与双签页属该注册面；`docs/spec/e2e-testing.md:196-207` 规定面板顺序/数量断言从 `SIDEBAR_PANELS` 派生，静态守护 `check-e2e-sidebar-panels.mjs` 拦截硬编码名单 |
| 应用级快捷键、焦点守卫与冲突检查 | `Home.vue:541-674,850-854`；`settings.js:10-24,68-82,563-645`；`SettingsPanel.vue:296-335` | 速开快捷键落在既有 `handleGlobalKeydown` + `checkConflict` 链路；`docs/spec/e2e-testing.md:110`（键盘快捷键入口挂载竞态）、`179`（Home 全局快捷键注册在 `document`，不进 window 监听计数）为既有测试口径 |
| 前后端契约与生成产物 | `AGENTS.md` 影响面说明与关键规则行；`docs/spec/cross-layer-contracts.md`（App 方法签名 / `model/` 导出 struct 变更须同步 `frontend/wailsjs/` 三处；具名 string 类型须手补 `models.ts` 别名） | 新增 App 方法或 `model/` 结构时的既有同步面；`frontend/wailsjs/` 与 `frontend/dist/` 为生成产物不入库、禁止手改 |
| 新 service 装配 | `AGENTS.md` 关键规则行「新增 service 须在 `app_services.go` 加 `AppServices` 字段 + `NewAppServices` 构造行（2 处）」；`docs/spec/app-services-assembly.md` | 若网址数据落在 service 层，属该装配面覆盖范围（本条按规则清单转述，未逐行核验 spec 正文） |
| 浏览器通道安全边界 | `docs/spec/browser-channel.md:195`（`ListIPBans` 经 `RPCHiddenMethods` 屏蔽的实例）；`AGENTS.md` 关键规则行「新增纯桌面数据面方法同步 `RPCHiddenMethods` 现清单」 | 桌面/浏览器双模式下同一打开语义由 `events.js:396-398` 桥接；`prd.md:46` 要求不改变既有双通道安全边界 |
| 看板常用网址 | `docs/spec/dashboard-metrics.md:24-46`（M1–M5 指标口径，M1–M3 为快照、不加时间窗） | 本次检索 `dashboard-metrics.md` 未见「常用网址」指标条目；PRD `prd.md:44,54` 将「看板显示常用网址、口径可测试」列为需求与验收项，口径本身仍是 `prd.md:33` 的 Open Question |
| 测试与 stub 范式 | `docs/spec/url-opening.md:53`（`vi.mock('wailsjs/runtime/runtime', () => ({ BrowserOpenURL: vi.fn() }))`）；`frontend/src/components/__tests__/GitInfo.spec.js:20-22,159-187`；`docs/spec/e2e-testing.md:28`（mock 单一数据源 `wails-mock-defaults.js`） | URL 打开行为的既有单测形态：断言调用参数与协议拦截 |

---

## 7. 内部文件清单（Files Found）

| 文件路径 | 说明 |
|---|---|
| `.trellis/tasks/11-28-personal-data-sidebar-web-links/prd.md` | 本任务 PRD：需求（`5,9,41-46`）、假设（`21-26`）、待确认（`28-37`）、Out of Scope（`68-73`）、调研登记（`85-93`） |
| `docs/spec/url-opening.md` | 外链打开出口单点 ADR（全文 54 行） |
| `docs/spec/data-atomic-write.md` | data JSON 原子写契约与整体覆盖边界 |
| `docs/spec/cross-layer-contracts.md` | 设置段双单点 checklist（`288-320`）、Wails 前端 runtime 导出面（`129`）、base64 与会话快照等跨层契约 |
| `docs/spec/prompt-library.md` | 面板注册点、快捷键与 json key 一致性、测试点位（`82-109`） |
| `docs/spec/e2e-testing.md` | 快捷键入口竞态（`110`）、window 监听计数（`179`）、面板顺序同源（`196-207`）、mock 单一数据源（`28`） |
| `docs/spec/dashboard-metrics.md` | 个人看板 M1–M5 指标口径（`24-46`），本次未见网址指标 |
| `docs/spec/browser-channel.md` | `RPCHiddenMethods` 屏蔽实例（`195`） |
| `docs/开发规范.md` | 外链打开规范与机理（`257-273`） |
| `util/json.go` | `LoadJSON` / `SaveJSON` 原子写实现（`10-67`） |
| `model/settings.go` | 快捷键字段（`453-468`）、`EnsureAllDefaults`（`509-516`）、`PrivateCopy`（`528-549`） |
| `service/settings.go` | 设置 Load/Save 的 Ensure 串联与 `SaveJSON` 调用（`62-66,99-109`） |
| `model/temp_todo.go` / `service/temp_todo.go` | 本地 JSON 记录结构（`8-26`）、标签归一（`465-467`）、`AddMany` 整批落盘（`131-180`）、`SaveJSON`（`374`） |
| `frontend/src/store/settings.js` | 快捷键默认值、保留键、解析/匹配/录制、加载/保存/冲突检查 |
| `frontend/src/store/sidebarPanels.js` | `SIDEBAR_PANELS` 零依赖真相源（`10-29`） |
| `frontend/src/views/Home.vue` | 焦点判定与全局 keydown（`541-674`）、监听注册/注销（`850-854`） |
| `frontend/src/components/SettingsPanel.vue` | 快捷键设置页与录制 UI（`296-335`,`1495-1520`） |
| `frontend/src/components/CommandPalette.vue` | 输入 + 上下键 + 回车 + Esc 的快速搜索范式（`14-22`,`225-249`,`329-340`） |
| `frontend/src/transport/events.js` | serve 通道 `BrowserOpenURL` 桥（`396-398`） |
| `frontend/src/composables/useTerminal.js` | 出口函数 `openUrlInBrowser`（`179-184`） |
| `frontend/src/components/__tests__/GitInfo.spec.js` | `BrowserOpenURL` stub 与协议拦截断言（`20-22`,`159-187`） |
| `.trellis/tasks/archive/2026-06/06-25-clipboard-fix/prd.md` | Wails v2 无系统级全局热键、冲突在 DOM 事件层的既有结论（`43-45`） |
| `.trellis/tasks/archive/2026-11/11-05-url/prd.md` | 外链出口收口任务背景（`12-24,40,51,63`） |
| `AGENTS.md` | 关键规则清单（外链出口 `219`、设置双单点 `201`、面板与快捷键、跨层契约等） |
| `C:\Users\liuyang\go\pkg\mod\github.com\wailsapp\wails\v2@v2.16.0\pkg\runtime\browser.go` | 本机 Go module 缓存中的 Wails v2 `BrowserOpenURL` 实现（`7-11`） |

## 8. 外部参考资料（External References）

**A 级：联网核验并抓取正文**

| 资料 | URL | 关联议题 / 核验要点 |
|---|---|---|
| Electron `globalShortcut` | https://www.electronjs.org/docs/latest/api/global-shortcut | 系统级热键：应用失焦仍生效、`whenReady` 后注册、`register` 布尔返回、`isRegistered`、`will-quit` 注销、Wayland portal |
| Electron Keyboard Shortcuts 教程 | https://www.electronjs.org/docs/latest/tutorial/keyboard-shortcuts | Accelerator 规范、`CommandOrControl`、本地快捷键仅应用聚焦、renderer 内 DOM `keydown`/`keyup` |
| Electron `webContents` | https://www.electronjs.org/docs/latest/api/web-contents | `before-input-event` 在页面 `keydown`/`keyup` 前派发，`preventDefault` 可阻止页面事件与菜单快捷键 |
| Microsoft Learn `RegisterHotKey` | https://learn.microsoft.com/en-us/windows/win32/api/winuser/nf-winuser-registerhotkey | 系统级热键、`WM_HOTKEY`、重复注册失败、`MOD_WIN`/`F12` 保留、`MOD_NOREPEAT`、id 范围 |
| Raycast Quicklinks | https://manual.raycast.com/quicklinks.md | 录入字段、多标签、按名搜索与标签过滤、Pin/Unpin、Open With、favicon、Autofill、动态占位符 |
| Raycast Command Aliases & Hotkeys | https://manual.raycast.com/command-aliases-and-hotkeys.md | 全局 Hotkey 定义、录制器实时冲突检测、别名严格前缀匹配优先级 |
| Raycast Keyboard Shortcuts | https://manual.raycast.com/keyboard-shortcuts.md | 默认全局键、`↵` 主操作、列表上下键、Favorites、Esc |
| Raycast Hyper Key | https://manual.raycast.com/hyper-key.md | 额外修饰层规避快捷键冲突（Windows = `win Ctrl Alt`） |
| Raycast Search Bar | https://manual.raycast.com/search-bar.md | fuzzy search、Favorites/Pin、`Reset Ranking`（frecency）、URL Detection |
| Alfred Hotkey Trigger | https://www.alfredapp.com/help/workflows/triggers/hotkey/ | 录制组合键、Action/Argument、Related Apps 限定作用范围 |
| Alfred Default Results | https://www.alfredapp.com/help/features/default-results/ | 浏览器书签纳入默认结果、Search Scope、Fallback Searches |
| Raindrop.io Raindrops / Single / Multiple | https://developer.raindrop.io/v1/raindrops.md / https://developer.raindrop.io/v1/raindrops/single.md / https://developer.raindrop.io/v1/raindrops/multiple.md | 主字段、`pleaseParse`、创建字段、`search` 与 `sort` 全部取值 |
| Raindrop.io Filters / Import / Tags | https://developer.raindrop.io/v1/filters.md / https://developer.raindrop.io/v1/import.md / https://developer.raindrop.io/v1/tags.md | `duplicates.count` / `broken.count`、`/import/url/exists`、`/import/url/parse` 及失败降级、标签计数与合并 |
| RFC 3986 | https://www.rfc-editor.org/rfc/rfc3986.txt | §6.2.2 语法归一化、§6.2.3 方案归一化（http 默认端口、空路径） |
| OWASP SSRF Prevention Cheat Sheet | https://cheatsheetseries.owasp.org/cheatsheets/Server_Side_Request_Forgery_Prevention_Cheat_Sheet.html | allowlist、复杂格式用库解析、禁用重定向跟随 |
| VS Code Tips and Tricks / User Interface | https://code.visualstudio.com/docs/getstarted/tips-and-tricks / https://code.visualstudio.com/docs/getstarted/userinterface | Quick Open（`Ctrl+P`）、最近打开循环、`?` 命令建议、`Ctrl+Enter` 侧向打开 |
| `@types/chrome`（unpkg） | https://unpkg.com/@types/chrome/index.d.ts | `BookmarkTreeNode` 字段、`bookmarks.search` 与 `SearchQuery` 签名 |
| WHATWG URL Standard | https://url.spec.whatwg.org/ | 仅核验 HTTP 200 可达，**本次未抓取正文、未用于结论** |

**C 级：本次不可达或未取得正文**

| URL | 状态 | 说明 |
|---|---|---|
| https://wails.io/docs/reference/runtime/browser/ | 403（Cloudflare challenge） | Wails 官方 runtime 文档未取得；改以本机 Go module 缓存源码与仓内 ADR 为内部依据 |
| https://developer.chrome.com/docs/extensions/reference/api/bookmarks | 超时（000） | Chrome 书签 API 官方页未取得；字段结论取自 `@types/chrome` 类型定义 |
| https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/API/bookmarks/BookmarkTreeNode | 超时（000） | Firefox Places / WebExtensions 书签字段未核验 |
| https://raw.githubusercontent.com/… 、https://cdn.jsdelivr.net/… | 超时（000） | VS Code 文档 Markdown 源与 `@types/chrome` CDN 镜像未取得 |
| https://api.github.com/repos/microsoft/vscode-docs/contents/docs/getstarted/userinterface.md | 404 | 路径不存在 |
| https://code.visualstudio.com/docs/getstarted/userinterface.md 、…/tips-and-tricks.md | Not Found / 空 | VS Code 站点 Markdown 版本不可用，结论取自 HTML 页面 |
| https://www.alfredapp.com/help/features/hotkey/ 、https://manual.raycast.com/hotkey 、…/hotkeys | 404 / 空壳 | 正确页面分别为 `workflows/triggers/hotkey/` 与 `command-aliases-and-hotkeys.md` |
| https://www.electronjs.org/docs/latest/api/accelerator | 404 | Accelerator 规范改由 Keyboard Shortcuts 教程取得 |
| https://learn.microsoft.com/en-us/windows/win32/winmsg/about-hot-key-controls | 404 | 未取得；热键结论取自 `RegisterHotKey` 页 |
| https://chromium.googlesource.com/chromium/src/+/main/chrome/common/extensions/api/bookmarks.json?format=TEXT | 超时（000） | Chromium 书签 API schema 未取得 |

## 9. 相关规范（Related Specs）

| 规范 | 与本调研的关系 |
|---|---|
| `docs/spec/url-opening.md` | 外链打开出口单点 ADR（http(s) 校验、禁 `window.open`、serve 桥豁免、回归必查） |
| `docs/spec/data-atomic-write.md` | `data/` JSON 原子写契约、损坏留底豁免、整体覆盖边界 |
| `docs/spec/cross-layer-contracts.md` | 设置段双单点、Wails 绑定同步、具名 string 类型别名、会话快照等 |
| `docs/spec/prompt-library.md` | 面板注册四处同改、自定义快捷键链路、json key 逐字一致、测试点位 |
| `docs/spec/e2e-testing.md` | 面板顺序同源、快捷键入口竞态、window 监听计数、mock 单一数据源 |
| `docs/spec/dashboard-metrics.md` | 个人看板 M1–M5 指标口径（本次未见常用网址条目） |
| `docs/spec/browser-channel.md` | 浏览器通道 `RPCHiddenMethods` 与事件出口约束 |
| `docs/spec/assets-management.md §10.1` | 跨页稳定排序的次级键链（按 `AGENTS.md` 规则行转述，未逐行核验正文） |
| `docs/spec/app-services-assembly.md` | 新增 service 的装配单点（按 `AGENTS.md` 规则行转述，未逐行核验正文） |
| `docs/开发规范.md` | 外部链接打开规范与机理说明 |
| `AGENTS.md` 关键规则清单 | 项目钩子级约束总表（外链、原子写、设置段、面板、跨层契约等） |

## 10. 总结

四类可比工具在「URL + 标题 + 标签 + 时间戳 + 固定/常用」上同构，差异集中在排序权重（创建时间 / 相关度 / 固定置顶 / 最近使用）与快捷键作用域（窗口内 DOM、应用聚焦本地菜单、系统级全局热键）。去重以 RFC 3986 的 URL 归一化为前置、以显式重复查询为通行做法；安全边界包含协议 allowlist、解析器校验、禁重定向跟随，以及把标题抓取作为可失败降级的显式出站请求。本项目已把外链打开、data 原子写、设置段双单点、面板四处同改、应用级快捷键与冲突检查收口为既有契约，PRD 亦已把 OS 级全局热键、浏览器会话读取与自动标题抓取列入 Out of Scope 或待确认项。所有外部结论均标注了核验来源与日期，未核验项集中列于下一节。

## 11. 未确认与未核验事项（Caveats / Not Found）

1. **下发任务文本中的「Raynald」为笔误，已核实并纠正为「Raycast」**。原任务描述为「Raycast / Alfred / Raycast 类快速启动器」的重复表述，实际所指即第 2.2 节已联网核验的 [Raycast Quicklinks](https://manual.raycast.com/quicklinks.md) 与 [Alfred Hotkey Trigger](https://www.alfredapp.com/help/workflows/triggers/hotkey/)；本文未对「Raynald」作任何产品断言，该项无需再向用户确认。
2. **Chrome 书签官方页未核验**：`developer.chrome.com` 与 MDN 均超时，字段结论来自社区维护的 `@types/chrome` 类型定义（unpkg，2026-11-28 抓取）；Chrome 浏览器内部是否对同 URL 书签去重、以及 Firefox Places 的 frecency 实现，本次**未找到**可核验一手资料。
3. **VS Code 排序算法未核验**：官方页面仅记载「重复按 `Ctrl+P` 在最近打开文件间循环」与 `?` 命令建议，未给出 Quick Open 的完整排序/模糊匹配算法；本文未声称其具体实现方式。VS Code 站点 `.md` 版本不可用。
4. **Wails v2 全局热键能力未做全量枚举**：`wails.io` 返回 403；本文依据仓内既有结论（06-25-clipboard-fix PRD）与本机 Go module 缓存中的 `pkg/runtime/browser.go`，仅说明「本次所见 runtime 包内无全局热键 API、仓内应用未注册」，不等价于对 Wails 全部 API 的否定性结论。
5. **Raindrop 客户端 UI 的去重交互未核验**：仅核验其 REST API 文档（`/import/url/exists`、`duplicates.count`），未核验客户端在重复 URL 上的具体提示与合并行为。
6. **Alfred Hotkey Trigger「Advanced」段落截取不完整**（原文在 "When importing a new workflow, Alfred strips ..." 处截断），本文未据此下结论。
7. **仓内 data/ JSON 服务未逐一枚举**：仅列 `temp_todo` / `prompt` / `favorites` / `settings` 等代表性先例；`app_services.go`、`assets-management.md §10.1` 等按 `AGENTS.md` 规则清单转述，未逐行核验对应 spec 正文。
8. **本次未检索到仓内「常用网址」看板指标的既有口径**：`docs/spec/dashboard-metrics.md` 现有 M1–M5 不含网址条目；PRD `prd.md:33` 仍将其列为 Open Question。
9. 本文为信息检索与映射产物，**未修改 `research/` 之外的任何文件**，未提出实现方案、改进建议或代码改动。
