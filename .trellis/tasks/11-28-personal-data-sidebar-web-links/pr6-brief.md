# PR6 实现指令：文档沉淀、规范入口与收口项

> 任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR6（最后一个 PR）
> 自包含执行说明。完整背景见 `prd.md`（第 3–8 节、第 13–20 节裁决、**第 19.2 节 PR6 待办清单**）；冲突时以 PRD 为准并上报主会话。

## 0. 边界（只做 PR6）

**做**：

1. 新建 `docs/spec/web-links.md`（深度契约主题文档），同步 `docs/spec/README.md` 索引一行 + 更新日期
2. `README.md` 按需更新：面板改名「提示词」→「个人数据」双签页、新增「网页地址缓存」功能描述、`Ctrl+Alt+W` 速开、目录改键与 JSON 导入导出
3. 新建任务目录 `delivery.md` 交付说明：显式标注**决策 12 全量开放与父任务隐私约定的差异**供父任务复核；登记 T4 解锁后的独立 PR（`2026-12-14 09:07`）；汇总验收与门禁取证
4. **第 19.2 节第 5/6/7 项顺手收口**（详见 §3.4）
5. 起草 `AGENTS.md`「关键规则」拟改片段并上报字符数，**本轮禁止写入 `AGENTS.md`**（项目约定须用户确认后再写）
6. 走一遍两级分流判断：`docs/常见问题.md` / `docs/开发规范.md` 是否需要写入；若结论为「无需」，明确说明理由

**不做**：

- `service/web_link.go` / `app_web_link.go` / `model/web_link.go` / `main.go` / `app_services.go`（PR1 已闭环）
- `frontend/wailsjs/` 三处、`frontend/src/utils/webLink.js` / `webLinkFile.js` / `WebLinkCachePanel.vue` / `WebLinkQuickOpenDialog.vue` 及各自单测/E2E 的**逻辑**（仅允许 §3.4 列出的注释与 mock 形状收口）
- `model/settings.go` / `settings.js` / `SettingsPanel.vue` / `sidebarPanels.js` / `ActivityBar.vue`、`Home.vue` 快捷键分支逻辑（仅允许 `:613` 注释收口）
- 概览 `OverviewView.vue` / `OverviewSnapshot` / T4 埋点 / 主看板 5 模块；概览 header-actions 常用网址入口（T4 解锁后另立任务）
- `CommandPalette.vue`、任何安全校验的删除或放宽
- **`AGENTS.md` 写入**（只起草，不落盘）

**禁止**：`wails generate module`；`git commit` / `git push`；删断言；吞异常；为过测试改判定；新增 `window.open` / `location.href`；裸 `atob`；`waitForTimeout`。

## 1. 必须先读（按需 grep 定位，不要整篇读大规范）

- `prd.md`：第 3 节需求、第 4 节验收 18 项、第 5 节完成标准、第 7 节 ADR（**决策 12 Context/Consequences**）、第 9 节 PR 划分、第 13/14/15/16/17/18/19/20 节全部裁决、第 19.2 节待办清单
- `docs/spec/README.md`（索引表格式、「新增文档约定」三行规则、末尾更新日期）
- `docs/spec/url-opening.md`、`docs/spec/data-atomic-write.md`、`docs/spec/logging-and-errors.md`（错误码四处同步）、`docs/spec/cross-layer-contracts.md`（wailsjs 三处）
- `README.md`：`:21` 目录、`:55` 一级面板清单、`:221-226`「提示词」小节、`:256-259` 快捷键小节
- `AGENTS.md`「关键规则与规范沉淀」两级分流规则 + 「关键规则」表（**两档字符上限：普通行 ≤250、钩子密集行 ≥7 钩子 ≤350，含文档列链接开销**）
- `docs/agent-resources/conventions/` 通用规范、用户级编码原则 `C:\Users\liuyang\.claude\self\CLAUDE-编码原则.md`
- 父任务 `.trellis/tasks/11-24-personal-dashboard/prd.md:44`（隐私约定原文，只引用不改写）

## 2. 已核实事实（不要臆造）

| 事实 | 取证 |
|---|---|
| 网址 App 方法 10 个，均不在 `main.go:262` `RPCHiddenMethods` | 决策 12 全量开放；PR1/PR4/PR5 三次核实 |
| 父任务隐私约定 | `11-24-personal-dashboard/prd.md:44`「隐私数据面须加入 `main.go` `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」 |
| 6 个 `E_WEB_LINK_*` 错误码四处同步 | `model/app_error.go` + `frontend/src/utils/error.js`（ErrorCode/WARNING_CODES）+ `docs/spec/logging-and-errors.md` + service |
| 数据面 | `data/web_links.json`（`util.SaveJSON` 原子写 + `util.BackupCorruptFile` 损坏留底），扁平 JSON 非 SQLite |
| 双通道导入导出 | Go 只做 `ExportWebLinksJSON` / `ImportWebLinksJSON` 文本进出；前端 `webLinkFile.js` 按 `isBrowserChannel()` 分流，浏览器不调原生对话框、不绕过 `app_preview.go` `wailsRuntimeUnavailable` 守卫 |
| 目录前缀 | 后端 `webLinkPathPrefixMatch`（`EqualFold` + 段边界）；前端 `webLinkPathBoundaryMatch` 同语义；禁裸 `startsWith` |
| 速开链路 | `WebLinkQuickOpenDialog.vue:153-164` 先消费 `openWebLink()` 返回值，`false` 时提示且不调 `RecordWebLinkOpen` |
| 全量门禁（PR5 复核） | 单测 3148/3148；覆盖率 87.54/81.33/85.72/90.17；E2E 21/21；`go vet` + 单独 `go test ./...`；四守护脚本全绿 |

## 3. 交付清单

### 3.1 `docs/spec/web-links.md`（新建，深度契约）

简体中文、正式、表格化，标题下加一段适用范围摘要。至少覆盖：

1. **数据模型与落盘**：`WebLink` 全字段、`WebLinkDraft` / `WebLinkImportResult` / `WebLinkFolderMoveResult`；`data/web_links.json` 原子写、损坏留底、三条写路径落盘失败回滚内存态
2. **六个单点**：`normalizeWebLinkURL`（RFC 3986 归一 + http(s) allowlist）、`mergeWebLinks`（按归一 URL 去重、保留既有/目标侧、跳过计明细）、`rewriteWebLinkPath`（段边界 + EqualFold、禁移入自身子树、允许移到根、合并语义）、`webLinkPathBoundaryMatch`（前端同口径）、`buildWebLinkFolderCountMap`（固定 `FOLDER_LEAF` 按条累加）、`openWebLink`（唯一外链出口）
3. **跨层契约**：10 个 App 方法签名、`wailsjs` 三处手同步禁令（禁 `wails generate module`）、6 个 `E_WEB_LINK_*` 错误码四处同步、`AppServices` 两处装配、`RPCHiddenMethods` 零改动
4. **决策 12 全量开放与缓解**：引用父任务 `prd.md:44` 原文、说明用户在充分知悉风险后明确选择全量开放；缓解 = URL 落盘前 http(s) allowlist + 外链唯一出口 + 不降低既有检查；**本任务不擅自改写父任务约束，供父任务合并时复核**
5. **双通道导入导出**：Go 文本进出 + 前端 `webLinkFile.js` 分流（桌面 `SaveFileDialog`/`SaveFile`、`OpenFileDialog`/`ReadFileBytes`/`decodeBase64Utf8`；浏览器 Blob `<a download>` / `<input type=file>` + `FileReader`）；`decodeBase64Utf8` 禁裸 `atob`；取消语义
6. **目录与 UI 口径**：虚拟目录树由 Path 集合派生、空目录不可见、不提供预建/删除/拖拽排序；展开面 `syncExpandedKeysFromStore`；`statusFilter` 默认「全部」（第 16 节裁决 2，防改默认档造成 E2E 回归）
7. **速开弹窗链路**：`Ctrl+Alt+W` → `uiStore.webLinkQuickOpenVisible` → `ListWebLinks()` 一次拉全量 → `filterWebLinks` 单点（含归档）→ `loadSeq` 单调递增 → 先消费 `openWebLink()` 返回值再记录；与列表侧「先记录再打开」的差异及原因
8. **已接受边界 / 残余风险**（第 17 节 + 第 19.2 节）：徽标键不归并大小写（脏数据下徽标数可 ≠ 筛出条数）；`toLowerCase()` 与 Go `strings.EqualFold` 在 `İ` / `ß` 等 Unicode 特殊折叠字符的理论差异；浏览器文件选择取消依赖 `cancel` + 空 `files` 双路、极旧环境可能挂起、`input.click()` 异常留游离节点；`RecordWebLinkOpen` 失败仍关闭弹窗；`statusFilter` 默认「全部」
9. **T4 后续 PR**：概览 header-actions 常用网址入口，待 `2026-12-14 09:07` T4 判定解锁后另立任务；本期零改动概览

### 3.2 `docs/spec/README.md`（改）

- 索引表新增一行 `web-links.md`（格式照现有行：链接 + 一句话钩子摘要，不超表现有行长度惯例）
- 末尾「最后更新」改为 `2026-11-29`

### 3.3 `README.md`（按需改）

- `:21` 目录「提示词」→「个人数据」；`:55` 一级面板清单「提示词」→「个人数据」
- `:221` 小节标题改为「个人数据（提示词 / 网页地址缓存）」；**保留原提示词功能条目不删**，新增网页地址缓存条目：多层级虚拟目录、增删改查、标签/搜索、已读归档、常用网址区、目录改键、JSON 全量备份双通道导入导出
- 快捷键小节补 `Ctrl+Alt+W`（「打开网址速开」，默认、可录制修改、输入框/终端/弹窗聚焦时不抢占）
- 不改动其它章节；不新增空泛套话

### 3.4 第 19.2 节收口项（精准修改，禁扩大到逻辑）

| # | 文件 | 动作 |
|---|---|---|
| 5 | `frontend/src/test/wails-mock-defaults.js` | 更新 `:606-608` 过时注释（「PR2 尚未挂载该签页」→ PR3/PR4 已挂载）；`SaveFile` 默认值由 `true` 改为 `null`（对齐 Go 成功返回形状；消费方不读返回值）。**改后必须重跑 `npm test` 与 E2E 相关 spec** |
| 6 | `frontend/e2e/web-link-cache.spec.js:193-216` | 校正改键 fixture「跳过 1 条重复」与总数 `2 → 2` 不自洽的表述，使 mock 数据与后端「源侧重复不落库」语义一致；**断言意图（总数由重拉列表得出、前端不自行推导）与 `4 → 3` 真实减少场景（单测已覆盖）保持不变，禁删断言** |
| 7 | `frontend/src/views/Home.vue:613` | 更新过时注释（PR5 已落地组件与 import），**只改注释，快捷键分支逻辑零改动** |

### 3.5 任务目录 `delivery.md`（新建，交付说明）

简体中文，含：目录、摘要、总结（用户全局模板要求）；表格化。至少：

- 交付范围（PR1–PR6）与验收 18 项对照结论
- **决策 12 差异显式标注**：父任务隐私约定原文 vs 本任务用户明确选择全量开放；缓解措施；标注「供父任务合并时复核，本任务不擅自改写父任务约束」
- **T4 后续 PR 登记**：概览 header-actions 常用网址入口，`2026-12-14 09:07` 判定解锁后另立任务
- 门禁取证汇总（PR5 复核六组命令真实结果）
- 残余风险与已接受边界清单（指向 `docs/spec/web-links.md`）

### 3.6 `AGENTS.md` 拟改片段（**只起草，不写入**）

按「两级分流」判据起草 1–2 行关键规则，覆盖钩子级必知项：全量开放禁入 `RPCHiddenMethods`、Go 文本进出 + 前端 `isBrowserChannel()` 分流、浏览器禁调原生对话框、禁裸 `atob`、目录前缀段边界 + EqualFold 禁裸 `startsWith`、外链唯一出口 `openWebLink`、速开弹窗先消费返回值再记录、`data/web_links.json` 原子写。

- 每行末列指向 `[web-links.md](docs/spec/web-links.md)`
- **逐行标注整行字符数**：普通行 ≤250；钩子 ≥7 个的密集行 ≤350（含文档列链接开销）
- 超上限须当场把超出细节下沉 `docs/spec/web-links.md` 再回写钩子，禁先落行后治理
- 在返回报告中单独列出拟改片段全文 + 字符数 + 建议插入位置（「关键规则」表末尾附近），**供用户确认**

### 3.7 两级分流判断

- `docs/常见问题.md`：本次坑点均属「已接受边界 / 残余风险」，非「已验证报错解法」，判断是否需要写入并说明理由
- `docs/开发规范.md`：本次规范已由 `docs/spec/web-links.md` + AGENTS.md 钩子覆盖，判断是否需要写入并说明理由
- 即使结论为「本次无需写入」，也要在报告中说明判断过程（workflow Phase 3.3 要求）

## 4. 验证（§3.4 改了 mock 与 E2E fixture，必须复验）

- `cd frontend && npm test -- --run`（全量，确认 `SaveFile` 形状变更无回归）
- `cd frontend && npm run test:coverage`（四档 ≥70%）
- `cd frontend && npm run build`，完成后按 `AGENTS.md §2` 恢复 `frontend/dist/index.html` + `frontend/dist/assets/app.js` 占位
- E2E 五 spec：`sidebar-shortcuts.spec.js`、`prompt-library.spec.js`、`prompt-library-editor.spec.js`、`web-link-cache.spec.js`、`web-link-quick-open.spec.js`
- `go vet ./...`（PR6 无 Go 改动，可单独跑；若跑 `go test ./...` 须与 npm 串行）
- Markdown 自检：新增/修改 `.md` 无占位符（`xxxx` / `lorem` / `<TODO>` / `{{...}}` / 空括号）、中文表述、无英文段落
- 如实报告失败输出，不得删校验、跳过测试、吞异常

## 5. 返回报告（简体中文）

1. 新增/改动文件清单（含行数量级）
2. `docs/spec/web-links.md` 九项内容落点 + README 索引/面板/快捷键更新位置
3. 第 19.2 节第 5/6/7 项收口 diff 摘要（确认未改逻辑、未删断言）
4. `docs/常见问题.md` / `docs/开发规范.md` 两级分流判断结论与理由
5. **`AGENTS.md` 拟改片段全文 + 逐行字符数 + 建议插入位置**（只起草，不写入）
6. 验证命令真实结果（通过/失败 + 关键输出）
7. 任何与 PRD 不一致或需主会话裁决的新歧义（**不要默默选择解释**）
