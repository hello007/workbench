# 网页地址缓存：目录多层级手动创建与弹窗光标自动聚焦

## Goal

在侧边栏「个人数据」→「网页地址缓存」中，允许用户手动创建多级目录（`/` 分段），并在新增网址时从已有目录中选择或直接录入新目录路径；同时统一所有弹窗打开后的自动聚焦行为，光标落到第一个可编辑组件，减少一次鼠标点击。

## What I already know

* 现状目录是**路径字符串归属**：目录节点不落库，由 `model.WebLink.Path` 集合经 `buildWebLinkFolderTree` 派生；`docs/spec/web-links.md` §6 明确「空目录不可见，不提供预建、删除与拖拽排序入口」。本次「手动创建」要求与该既有裁决冲突，须显式裁决并同步修订契约文档。
* 弹窗清单（`frontend/src/components/WebLinkCachePanel.vue`）：
  | 弹窗 | 触发 | 第一个可编辑 / 聚焦组件 | 当前聚焦 |
  |---|---|---|---|
  | 新增 / 编辑网址 | 「新增」按钮 / 列表「编辑」 | `data-field="title"` 的 `el-input` | 无 |
  | 从剪贴板批量导入 | 「批量导入」按钮 | `data-field="import-text"` 的 `el-input` textarea | 无 |
  | 目录重命名 / 移动 | 左侧目录区「改键」按钮 | `data-field="move-old"` 的 `el-input` | 无 |
  | JSON 导入结果 | 「导入 JSON」成功后 | 「关闭」按钮（D5） | 无 |
  | 新建目录（本次新增） | 左侧目录区「新建」按钮（待定） | 目录路径输入框 | 待实现 |
  | 删除目录确认（本次新增） | 左侧目录区「删除」按钮（待定） | `ElMessageBox.confirm`，由 EP 接管 | 待实现 |
* 「导出 JSON」「导入 JSON」按钮当前**不弹 `el-dialog`**：直接经 `frontend/src/utils/webLinkFile.js` 按 `isBrowserChannel()` 分流打开文件对话框；导入成功后才弹「JSON 导入结果」弹窗。
* 聚焦先例：`frontend/src/components/FolderTree.vue:537-546` 用 `@opened`（**禁 `@open`**，EP 2.14.5 focus-trap 会夺回焦点）+ `nextTick(() => inputRef.value?.focus?.())`；`frontend/src/utils/focusInput.js` 的 `focusInputAtEnd` 是「聚焦并置光标到末尾」单点。`WebLinkQuickOpenDialog.vue` 已自行实现输入框聚焦，不在本次范围。
* 数据面：`data/web_links.json` 顶层 `{schemaVersion:1, links:[...]}`，导出文本额外带 `exportedAt`；写入统一走 `util.SaveJSON` 原子写，损坏留底走 `util.BackupCorruptFile`；`schemaVersion` 兼容 0 与 1，其余整批拒绝。
* 路径归一单点：Go `normalizeWebLinkPath`（反斜杠转正斜杠、去首尾 `/`、拒绝空段 / `.` / `..` / NUL / `%` / `_` / `|` / 空白与控制字符），前端 `normalizeWebLinkPathInput` 同口径；前缀边界判定 `webLinkPathBoundaryMatch` / `webLinkPathPrefixMatch`（恰等或 `prefix/` + 忽略大小写）。
* 跨层契约：十个 App 方法（`app_web_link.go`）；新增方法须同步 `frontend/wailsjs/` 三处手补（`App.js` / `App.d.ts` / `models.ts`，禁跑 `wails generate module`）、`app_services.go` 两处装配（复用既有 `webLinkSvc` 则零改动）、错误码四处同步；按决策 12，网址域方法全量开放、不进 `RPCHiddenMethods`。
* 调研取证：`research/ui-control-and-contracts.md`（295 行）核实了 EP 2.14.5 `el-select allow-create` 静默丢值、`el-dialog` `@opened` 时点、`folders` 字段兼容策略、`wailsjs` 三处手补形态与 Go 单测受影响断言面。

## Decisions (ADR-lite)

### D1：目录清单后端持久化（用户裁决 2026-12-01，选项 1）

**Context**：既有目录完全由网址 `Path` 派生，空目录不可见；手动创建的空目录若要刷新/重启后仍在，必须有独立持久化载体。前端 localStorage 方案在桌面/浏览器双通道下数据不互通且备份不含目录；会话内占位方案刷新即丢失。

**Decision**：`data/web_links.json` 增加显式目录清单字段，新增 Go 侧目录创建 / 列举 / 删除的 App 方法；空目录刷新、重启后仍可见，导出导入 JSON 一并携带，桌面与浏览器通道共用同一数据面。

**Consequences**：需同步 `model/`、`service/`、`app_web_link.go`、`frontend/wailsjs/` 三处手补、`AGENTS.md` 关键规则与 `docs/spec/web-links.md` §6 口径修订；`schemaVersion` 演进须保持对 0/1 旧文件的向后兼容。

### D2：导入/导出 JSON 保持系统文件对话框流程（用户裁决 2026-12-01，选项 1）

**Context**：用户原话含「导入导出 json 弹窗」，但现状两个按钮直接调系统文件对话框，导入成功后才弹无输入框的结果弹窗。系统文件对话框由 OS 接管，自带焦点，应用侧无法也不宜注入光标。

**Decision**：`frontend/src/utils/webLinkFile.js` 双通道 IO 与 `docs/spec/web-links.md` §5 契约零改动；自动聚焦只作用于应用内 `el-dialog`（新增/编辑、批量导入、目录改键、新建目录、以及按 D5 裁决的结果弹窗）。

**Consequences**：E2E 既有「桌面导出调用链 `SaveFile(path, text, 'utf-8')`」与导入取消语义断言保持有效，不需重构。

### D3：显式目录支持创建、删除与改键同步（用户裁决 2026-12-01，选项 1）

**Context**：目录持久化后，若「改键」只改写网址 `Path` 而不改显式目录清单，重命名后旧路径会作为空目录重新出现（幽灵目录）；误建的空目录也需要可清理。

**Decision**：左侧目录区增加「新建目录」与「删除目录」入口；删除仅允许「显式创建且当前无网址落入该目录或其任意子目录」的空目录，避免误删有内容的分组；「改键」在 `MoveWebLinkFolder` 内同步改写显式目录清单中匹配旧前缀的条目（含子树），保持两种目录来源一致。

**Consequences**：删除守卫需前端即时判定 + 后端二次校验（禁降级检查）；`MoveWebLinkFolder` 的原子落盘语义扩展为「网址 + 目录清单一次写入」；非空目录删除的拒绝原因须可读并给用户明确提示。

### D4：显式目录来源单一，手录路径不自动注册（用户裁决 2026-12-01，选项 1）

**Context**：新增/编辑网址、批量导入、JSON 导入都可能产生新的 `Path`；若全部自动注册，导入一份旧备份会连带固化所有历史路径，且「删除空目录」判定面扩大。

**Decision**：显式目录清单**只由「新建目录」按钮产生**；其余写入只更新网址 `Path`，目录由树派生逻辑自然出现，网址删除或迁走后自然消失；批量导入与文件导入不写显式清单。

**Consequences**：目录来源可解释、可控；`AddWebLink` / `UpdateWebLink` / `AddFromText` / `ImportJSON` 无需联动目录清单，改动面收窄；用户若希望目录长期保留须显式执行「新建目录」。

**补充澄清（调研后）**：D4 的「导入不写显式清单」指**不从 `links[].Path` 推导生成新目录**；导出备份文件自带的 `folders` 字段属于「还原备份」，导入时与 `links` 同一次 `commitLocked` 原子合并，两者不矛盾。

### D5：结果类弹窗聚焦「关闭」按钮（用户裁决 2026-12-01，选项 1）

**Context**：「JSON 导入结果」弹窗只有明细与「关闭」按钮，无可编辑输入控件；若保持 EP 默认焦点，键盘用户须先 Tab 才能关闭。

**Decision**：所有应用内 `el-dialog` 统一在 `@opened` + `nextTick` 后聚焦：有可编辑组件时聚焦第一个可编辑组件；无编辑组件的「JSON 导入结果」聚焦「关闭」按钮。

**Consequences**：键盘可达性完整；聚焦实现须按 `@opened` 而非 `@open`（EP focus-trap 会夺回焦点），组件单测与 E2E 需覆盖该时点。

### D6：`schemaVersion` 保持 1，新增可选 `folders` 字段（调研推导，2026-12-01）

**Context**：新增目录清单字段是否升版本号存在两种策略；`research/ui-control-and-contracts.md` §3.2 取证了两条兼容链。

**Decision**：`service/web_link.go` 的 `webLinkFile` 增加可选 `folders` 字段，`loadLocked` / `ImportJSON` 的 0/1 兼容判定零改动；`saveLocked` 与 `ExportJSON` 均写入该字段。

**Consequences**：旧 0/1 数据文件正常加载、旧导出文本正常导入、新版导出文本被旧版应用导入时未知字段被静默忽略仍可用；代价是版本号无法区分「v1 无 folders」与「v1 有 folders」，本期接受。

### D7：目录路径控件采用 `el-autocomplete`（用户裁决 2026-12-01，选项 1）

**Context**：`el-select filterable + allow-create` 虽在仓内有先例，但 EP 2.14.5 源码（`useSelect.mjs:270-276`）确认键入本身不写 `v-model`，手输新路径不回车直接保存会静默丢值；`el-autocomplete` 输入即 `v-model`，空串天然表示根目录。

**Decision**：新增/编辑弹窗「目录路径」改用 `el-autocomplete`，`fetch-suggestions` 返回目录树全部路径（含显式空目录与派生目录），提交前仍经 `normalizeWebLinkPathInput` 归一；根目录以空串表示，placeholder 承载「留空表示根目录」文案。

**Consequences**：无静默丢值风险；仓内零 `el-autocomplete` 消费点，需自建单测桩；聚焦仍按 D5 走 `@opened` + `nextTick`，该控件内部输入框须能被 `focusInputAtEnd` 解析或改走控件实例 `focus()`。

### D8：代码审核后补齐两项目录语义（用户裁决「全部修」，2026-12-01）

**Context**：独立代码审核发现 `docs/spec/web-links.md` §8 第 9/11 项虽为既有边界，但用户可感知：① 新建空目录未放网址时无法改键（「旧前缀零命中拒绝」把清单同步改写一并挡掉）；② 删除含显式子目录的父目录后，父层级由剩余子目录经 `buildTree` 重新派生，删除看似无效。用户明确要求全部修复，撤销原 Out of Scope。

**Decision**：
1. `rewriteWebLinkPath` 的「旧前缀零命中」守卫放宽为「旧前缀下有网址**或**显式清单中有命中旧前缀的条目」即可改键；两者皆无才返回 `E_WEB_LINK_FOLDER_MOVE_INVALID`。纯空目录改键只同步清单，`Moved=0`。
2. `DeleteFolder` 改为**级联删除该目录下全部显式子目录清单项**；守卫仍拦截「该目录或任意子目录下有网址」（不删网址）。`ElMessageBox.confirm` 文案明示将一并删除的子目录数量。

**Consequences**：`docs/spec/web-links.md` §8 第 9/11 项须改写为「已修复」并移入验证矩阵；Go 单测与 E2E 补两组用例（空目录改键、级联删除及数量提示）；原「删除非空目录的级联语义不在本期范围」从 Out of Scope 移除。

### D9：审核发现的 8 项实现缺陷全部修复（用户裁决「全部修」，2026-12-01）

`load()` 三 RPC 拆独立失败域；`deleteSelectedFolder` 加防重标志；创建/删除成功后不再重复 `load()`（方法已返回完整清单）；删除守卫复用路径比较单点；`RewriteFolder` 前缀归一只做一次；`focusDialogFirst` 元素解析收敛为单点且只解析一次；组件单测去掉与被测行为无因果的调用次数断言。详见 `delivery.md` 审核修复章节。

## Requirements

1. **显式目录持久化**：`webLinkFile` 增加 `folders` 字段（建议 `[]string`），`saveLocked` / `ExportJSON` / `ImportJSON` / `loadLocked` 四处联动；`schemaVersion` 保持 1（D6）。
2. **目录服务与跨层**：`service/web_link.go` 新增「创建 / 列举 / 删除显式目录」三方法，`app_web_link.go` 新增三个 App 方法，`frontend/wailsjs/` 三处手同步；复用既有 `webLinkSvc`，`app_services.go` 与 `main.go RPCHiddenMethods` 零改动。
3. **路径合法性**：创建目录与改键均复用 `normalizeWebLinkPath`；重复目录（大小写不敏感段边界判定）拒绝并给可读提示；新增错误码按「四处同步」补齐。
4. **删除守卫**：仅允许删除「在显式清单中、且无网址落入该目录或任意子目录」的空目录；前端即时提示 + 后端二次拒绝，非空拒绝属 warning 级。
5. **改键同步**：`RewriteFolder` 同时改写网址 `Path` 与显式清单中旧前缀条目（含子树），一次 `commitLocked` 原子落盘，失败两者一起回滚。
6. **目录树合并**：`buildWebLinkFolderTree` 或组件层合并「显式目录清单 ∪ 网址 `Path` 派生」，空目录可见；计数徽标口径不变（`buildWebLinkFolderCountMap` 仍只数网址）。
7. **新建目录 UI**：左侧目录区新增「新建目录」按钮与弹窗，路径支持 `/` 多层级，中间层级自动出现；创建成功后选中并展开新路径。
8. **删除目录 UI**：左侧目录区新增「删除目录」按钮，`ElMessageBox.confirm` 二次确认（EP 2.14 实例驻留 DOM，E2E 需按 `docs/spec/confirm-dialog.md` 用 `:visible` / `.first()` 形态）。
9. **目录路径控件**：新增/编辑弹窗改用 `el-autocomplete`（D7），候选来自合并后目录树全部路径；`/` 多级与中文路径可用；手输新路径不写入显式清单（D4）。
10. **弹窗自动聚焦**：5 个应用内 `el-dialog`（新增/编辑、批量导入、目录改键、新建目录、JSON 导入结果）按 D5 统一 `@opened` + `nextTick`；结果弹窗聚焦「关闭」按钮；`ElMessageBox.confirm` 由 EP 自身接管，不注入。
11. **导入导出**：`webLinkFile.js` 双通道 IO 零改动（D2）；导出文本携带 `folders`，导入备份时还原 `folders`（D4 澄清）；旧 0/1 文件与旧导出文本兼容。
12. **文档同步**：`docs/spec/web-links.md` §1 / §3 / §5 / §6 / §10 按新口径修订；`AGENTS.md` 关键规则新增一行（受两档字符上限约束）；`README.md` 按约定确认是否需更新。

## Acceptance Criteria

* [ ] 创建 `工作/项目/文档` 后，左侧目录树出现完整三级层级，刷新面板、重启应用后仍可见。
* [ ] 显式目录清单随导出 JSON 备份带出；导入该备份后目录仍可见；旧 `schemaVersion` 0/1 文件与旧导出文本可正常加载 / 导入。
* [ ] 删除空目录成功后刷新不再出现；目录或其子目录下存在网址时删除被拒绝并给出可读提示；改键后不产生幽灵旧目录。
* [ ] 新增网址时「目录路径」可从候选选择已有路径，也可手输 `工作/项目/文档` 并成功保存；手输新路径不产生显式空目录。
* [ ] 5 个应用内弹窗打开后焦点落在约定组件（`document.activeElement` 可断言），且不被 EP focus-trap 夺回；结果弹窗聚焦「关闭」按钮。
* [ ] Go 单测（`service ≥76%` 基线）、前端工具单测、组件单测、E2E 全绿；前端覆盖率 ≥70% 硬门禁不降级；静态守护脚本 `--selftest` 与正式检查两步通过。
* [ ] `npm run build` 通过（`el-autocomplete` 与 `wailsjs` 手补三处无 MISSING_EXPORT）；`go vet ./...` 通过。

## Definition of Done (team quality bar)

* 单测 / 组件单测 / E2E 同步新增或更新，覆盖率门禁不降级；不删校验、不跳过检查、不吞异常。
* `docs/spec/web-links.md` 与 `AGENTS.md` 关键规则按实际裁决同步修订；`docs/spec/logging-and-errors.md` §4.3 错误码表同步；`README.md` 确认。
* 向后兼容：旧 `schemaVersion` 0/1 数据文件可正常加载；旧导出文件仍可导入；新版导出文件被旧版应用导入仍可用。
* 不主动提交、不主动推送；完成后停止并报告。

## Out of Scope (explicit)

* `WebLinkQuickOpenDialog.vue` 速开弹窗（已有聚焦实现）。
* 工具箱面板、个人看板、提示词签页等其他面板的弹窗聚焦。
* 目录拖拽排序、目录权限、网址批量移动到目录。
* `webLinkFile.js` 双通道文件 IO 重构、导入/导出 JSON 改应用内弹窗。
* `el-select allow-create` 与 `el-cascader` 方案。

## Technical Approach

* **数据面**：`folders []string` 进入 `webLinkFile` 与 `WebLinkService` 内存态；所有写路径经 `commitLocked` 一次原子落盘；`loadLocked` 加载期清洗非法 / 重复目录项；`ImportJSON` 与 `links` 同批校验、合并去重。
* **目录树**：前端 `utils/webLink.js` 新增合并纯函数（或扩展 `buildWebLinkFolderTree` 入参），显式清单与 `Path` 集合求并集后复用 `buildTree`；`folderNodes` / `treeData` / 候选路径列表同源。
* **控件与聚焦**：`el-autocomplete` 的 `fetch-suggestions` 由合并后路径列表驱动；`utils/focusInput.js` 新增「`@opened` + `nextTick` 聚焦」单点，输入控件走 `focusInputAtEnd`，按钮走原生 `focus()`；组件内只保留一行 `@opened` 回调。
* **错误码**：新增 1~2 个 `E_WEB_LINK_*`（目录重复 / 删除守卫拒绝，均为 warning 级），`model/app_error.go` + `frontend/src/utils/error.js`（`ErrorCode` 与 `WARNING_CODES`）+ `docs/spec/logging-and-errors.md` §4.3 + service 抛出点四处同步。
* **跨层**：三个 App 方法参数沿用普通 `string`（不引入具名 string 类型，规避 `models.ts` 别名陷阱）；`App.js` / `App.d.ts` / `models.ts` 三处手补后跑 `npm run build` 验证；禁跑 `wails generate module`。

## 接口契约（实现逐字遵守）

| 层 | 签名 | 说明 |
|---|---|---|
| service | `Folders() ([]string, error)` | 返回显式目录清单副本 |
| service | `CreateFolder(path string) ([]string, error)` | 归一、查重、追加、一次原子落盘，返回更新后完整清单 |
| service | `DeleteFolder(path string) ([]string, error)` | 归一、守卫、删除、一次原子落盘，返回更新后完整清单 |
| App | `ListWebLinkFolders() ([]string, error)` | 一一委托 `a.webLinkSvc.Folders()` |
| App | `CreateWebLinkFolder(path string) ([]string, error)` | 一一委托 `a.webLinkSvc.CreateFolder(path)` |
| App | `DeleteWebLinkFolder(path string) ([]string, error)` | 一一委托 `a.webLinkSvc.DeleteFolder(path)` |

参数一律普通 `string`，**禁引入具名 string 类型**（规避 `models.ts` 别名陷阱）；复用既有 `webLinkSvc`，`app_services.go` 与 `main.go RPCHiddenMethods` 零改动。三个方法按决策 12 全量开放，不进隐藏清单。

新增 2 个 warning 级错误码（删除非清单内目录复用既有 `ErrCodeWebLinkNotFound`）：

| 常量 | 错误码 | 触发条件 |
|---|---|---|
| `ErrCodeWebLinkFolderExists` | `E_WEB_LINK_FOLDER_EXISTS` | 创建时路径已存在（`strings.EqualFold` 全等判定） |
| `ErrCodeWebLinkFolderNotEmpty` | `E_WEB_LINK_FOLDER_NOT_EMPTY` | 删除时该目录或其任意子目录下存在网址（`webLinkPathPrefixMatch` 段边界判定） |

四处同步：`model/app_error.go`、`frontend/src/utils/error.js`（`ErrorCode` + `WARNING_CODES`）、`docs/spec/logging-and-errors.md` §4.3、service 抛出点；另同步 `docs/spec/web-links.md` §3.2 六码表与 `AGENTS.md` 关键规则数量口径。

## Implementation Plan (small PRs)

* **PR1（Go 数据面 + 契约）**：`webLinkFile.folders`、`loadLocked` 清洗、`saveLocked` / `ExportJSON` / `ImportJSON` 联动、三方法（创建 / 列举 / 删除）、`RewriteFolder` 同步、错误码；补 `service/web_link_test.go` 用例（旧版本兼容、备份携带、删除守卫、改键同步、落盘失败回滚）。
* **PR2（跨层绑定 + 前端工具）**：`app_web_link.go` 三方法、`wailsjs` 三处手补、`error.js` 两处、`utils/webLink.js` 合并纯函数与工具单测、`utils/focusInput.js` 聚焦单点与单测。
* **PR3（面板 UI + 聚焦）**：新建 / 删除目录按钮与弹窗、`el-autocomplete` 改造、5 个弹窗 `@opened` 聚焦、组件单测桩与断言、E2E 补充。
* **PR4（文档与门禁）**：`docs/spec/web-links.md`、`AGENTS.md` 关键规则、`docs/spec/logging-and-errors.md`、`README.md` 确认；跑全量门禁（`go vet` / `go test` / `npm test` / `npm run build` / 静态守护 / E2E），确认是否需要 Trellis spec 沉淀与收尾。

## Research References

* [`research/ui-control-and-contracts.md`](research/ui-control-and-contracts.md) —— EP 2.14.5 控件行为与 `@opened` 聚焦时点取证、`folders` 兼容策略、跨层同步清单与 Go 单测断言面（295 行）。

## Technical Notes

* 主要文件：`frontend/src/components/WebLinkCachePanel.vue`（1148 行）、`frontend/src/utils/webLink.js`、`frontend/src/utils/focusInput.js`、`service/web_link.go`（1003 行）、`app_web_link.go`、`model/web_link.go`、`model/app_error.go`、`frontend/wailsjs/go/main/App.js` / `App.d.ts` / `models.ts`。
* 测试文件：`service/web_link_test.go`、`frontend/src/utils/__tests__/webLink.spec.js`、`frontend/src/utils/__tests__/focusInput.spec.js`、`frontend/src/components/__tests__/WebLinkCachePanel.spec.js`（632 行）、`frontend/e2e/web-link-cache.spec.js`、`frontend/e2e/wails-mock-defaults.js`。
* 规范入口：`docs/spec/web-links.md`、`docs/spec/cross-layer-contracts.md`、`docs/spec/data-atomic-write.md`、`docs/spec/e2e-testing.md`、`docs/spec/confirm-dialog.md`、`docs/spec/logging-and-errors.md`、`docs/spec/frontend-visual-conventions.md`。
* 已知口径并存：`AGENTS.md:55`（生成产物禁手改）与 `:131` / `docs/spec/web-links.md:117`（须手补三处且禁跑生成）——本任务按后者执行。
