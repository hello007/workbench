# 交付说明：网页地址缓存目录多层级手动创建与弹窗光标自动聚焦

> 任务目录：`.trellis/tasks/12-01-web-links-folder-create-autofocus/`；需求裁决见 `prd.md`（含 D8/D9 审核后新裁决），技术取证见 `research/ui-control-and-contracts.md`。本文登记实现范围、验收结果与已接受边界，供 `docs/spec/web-links.md` §10 引用。

## 目录

1. [摘要](#1-摘要)
2. [裁决与实现范围](#2-裁决与实现范围)
3. [改动清单](#3-改动清单)
4. [验收矩阵](#4-验收矩阵)
5. [门禁命令与实际结果](#5-门禁命令与实际结果)
6. [已接受边界与残余风险](#6-已接受边界与残余风险)
7. [代码审核修复（D8/D9）](#7-代码审核修复d8d9)
8. [总结](#8-总结)

## 1. 摘要

本次交付实现三项用户诉求：左侧目录支持手动创建 `/` 多级路径并持久化、新增网址时「目录路径」可选已有目录或手输新路径、所有应用内弹窗打开后光标自动进入第一个可编辑组件。**实现、独立质量复核与用户「全部修」裁决的代码审核修复均已完成，全量门禁全绿**；按项目硬性约束未执行 `git commit` / `git add` / `git push`，提交由用户决定。

## 2. 裁决与实现范围

| 编号 | 裁决 | 落点 |
|---|---|---|
| D1 | 目录清单后端持久化 | `data/web_links.json` 顶层可选 `folders` 字段，新增 3 个 App 方法 |
| D2 | 导入导出 JSON 保持系统文件对话框流程 | `frontend/src/utils/webLinkFile.js` 双通道 IO 零改动 |
| D3 | 目录支持新建、删除与改键同步 | 删除守卫双校验；`RewriteFolder` 同步改写清单防幽灵目录 |
| D4 | 显式清单来源单一 | 只由「新建目录」产生；备份自带 `folders` 属还原，不从 `links[].Path` 推导 |
| D5 | 5 个弹窗统一 `@opened` + `nextTick` 聚焦 | 结果弹窗聚焦「关闭」按钮；禁 `@open` |
| D6 | `schemaVersion` 保持 1 | 旧 0/1 文件、旧导出文本、新导出文本被旧版导入三条兼容链均有单测 |
| D7 | 目录路径控件用 `el-autocomplete` | 输入即写 `v-model`，规避 `allow-create` 静默丢值 |
| D8 | 审核发现的两项目录语义「全部修」 | 纯显式空目录可改键（`Moved=0` 仍原子落盘）；删除目录级联移除全部显式子目录项（守卫仍拦网址、不删网址） |
| D9 | 审核发现的 8 项实现缺陷「全部修」 | 独立失败域、删除防重、去掉重复 `load()`、路径相等单点、一次归一、聚焦单点收敛、无因果断言移除；逐项见第 7 节 |

**接口契约**：`ListWebLinkFolders() ([]string, error)`、`CreateWebLinkFolder(path string) ([]string, error)`、`DeleteWebLinkFolder(path string) ([]string, error)`，参数均为普通 `string`；复用既有 `webLinkSvc`，`app_services.go` 与 `main.go RPCHiddenMethods` 零改动。审核修复未新增 App 方法、未新增 `model/` struct、未新增错误码，`wailsjs/` 三处手补内容零改动。

**新增错误码**（warning 级，四处同步）：`E_WEB_LINK_FOLDER_EXISTS`（重复目录）、`E_WEB_LINK_FOLDER_NOT_EMPTY`（删除含网址目录）；删除非清单目录复用 `E_WEB_LINK_NOT_FOUND`。D8 只放宽 `E_WEB_LINK_FOLDER_MOVE_INVALID` 的触发条件为「网址与清单皆零命中」，四处同步点位（错误码表 / 前端注释）已同步文案。

## 3. 改动清单

| 层 | 文件 | 改动 |
|---|---|---|
| Go 数据面 | `service/web_link.go` | `webLinkFile.folders`、`s.folders` 内存态、`commitLocked(next, nextFolders)` 双态一次原子写、7 处调用点同步、创建/列举/删除三方法、改键清单同步、导出导入携带与加载期清洗、四个单点；审核修复：`rewriteWebLinkPath` 返回 `webLinkFolderRewrite`（含归一前后缀）且放宽零命中守卫、`DeleteFolder` 级联删除 |
| Go 契约 | `app_web_link.go`、`model/app_error.go`、`model/web_link.go` | 3 个 App 方法、2 个错误码、目录双来源注释 |
| Go 测试 | `service/web_link_test.go` | 6 组目录清单用例 + 审核修复 2 组（纯空目录改键、级联删除含数量与守卫）+ `rewriteWebLinkPath` 签名同步与零命中用例改写 |
| 前端工具 | `utils/webLink.js`、`utils/focusInput.js`、`utils/error.js` | 目录树并集与路径收集单点、`webLinkPathEqualFold` 导出、`focusDialogFirst` 一次解析 + `resolveRootElement` 公共单点、两码进入 `ErrorCode` / `WARNING_CODES`、错误码注释同步 |
| 前端组件 | `WebLinkCachePanel.vue` | 新建/删除目录按钮与弹窗、删除双守卫与二次确认、级联确认文案与成功提示、`deletingFolder` 防重、`el-autocomplete` 路径控件、5 弹窗聚焦、创建后选中并展开新路径；审核修复：`load()` 三 RPC 独立失败域、创建/删除成功后不重复 `load()`、清单内判定复用单点 |
| 绑定（不入库） | `frontend/wailsjs/go/main/App.js`、`App.d.ts` | 3 个方法手补 `Array<string>`；`models.ts` 无新 struct 零改动；未跑 `wails generate module` |
| 前端测试 | `webLink.spec.js`、`focusInput.spec.js`、`WebLinkCachePanel.spec.js`、`frontend/e2e/web-link-cache.spec.js` | 工具单点与聚焦一次解析、组件独立失败域/双击防重/无因果断言移除、E2E 空目录改键与级联删除 |
| 文档 | `docs/spec/web-links.md`、`docs/spec/logging-and-errors.md`、`AGENTS.md`、`README.md`、本文 | 契约按 D1–D9 修订、错误码表与索引摘要同步、新增 1 条钩子级关键规则（347 字符，≤350 上限） |

## 4. 验收矩阵

| 验收项 | 结果 | 断言位置 |
|---|---|---|
| 创建 `工作/项目/文档` 后三级层级可见，刷新/重启仍在 | 通过 | Go 重载用例、组件单测、E2E 中文三级目录 |
| 显式目录清单随导出备份带出，导入备份后仍可见；旧 0/1 兼容 | 通过 | `service/web_link_test.go` 备份携带与 0/1 兼容组 |
| 删除空目录成功；含网址目录被拒绝并给可读提示；改键无幽灵目录 | 通过 | Go 删除守卫组、组件删除双守卫、E2E 删除用例 |
| 新增网址目录路径可选已有、可手输 `工作/项目/文档`；手输不写显式清单 | 通过 | 组件单测 payload 断言、E2E `el-autocomplete` 候选点选 |
| 5 个应用内弹窗 `@opened` 后焦点落在约定组件；结果弹窗聚焦关闭按钮 | 通过 | `focusInput.spec.js`、`WebLinkCachePanel.spec.js`（`attachTo: document.body`）、E2E 聚焦用例 |
| 纯显式空目录可改键（清单改写、`Moved=0`、重载一致） | 通过 | `TestWebLinkFoldersRewriteEmptyFolderOnly`、`TestWebLinkRewriteFolderBoundaryAndMerge`、E2E 空目录改键 |
| 删除目录级联移除显式子目录（确认文案 N 个、成功提示与实际删除数一致、守卫仍拦网址） | 通过 | `TestWebLinkFoldersDeleteCascadeGuardedByLinks`、`WebLinkCachePanel.spec.js`、E2E 级联删除 |
| 目录清单接口单独失败时网址 / 常用网址仍渲染且清单保留旧值；双击删除只发一次 RPC | 通过 | `WebLinkCachePanel.spec.js` 独立失败域 / 防重用例 |
| 覆盖率门禁、静态守护、构建与 E2E 全绿 | 通过 | 见第 5 节 |

## 5. 门禁命令与实际结果

> 全部由 `trellis-implement` 与 `trellis-check` 子代理真实执行；审核修复后在全部代码与测试改动完成后复跑全量门禁，结果如实登记。

| 门禁 | 命令 | 结果（审核修复后复跑） |
|---|---|---|
| Go 静态检查 | `go vet ./...` | 通过（无输出） |
| Go 全量测试 | `go test ./...` | 通过（`workbench` 34.079s、`service` 213.010s，其余包 cached） |
| 后端覆盖率 | `bash scripts/coverage-check.sh` | PASS：model 92.8% / server 90.3% / **service 82.2%**（≥76%）/ util 61.0% |
| 前端单测 | `npm test -- --run` | 通过：137 文件 / **3182 用例**（63.27s，无未处理异常） |
| 前端覆盖率 | `npm run test:coverage -- --run` | Statements **87.59%** / Branches 81.35% / Functions 85.78% / Lines 90.22%，均 ≥70% 硬门禁 |
| 前端构建 | `npm run build` | 通过（2.88s；仅既有 chunk >500 kB 警告，无 MISSING_EXPORT） |
| 静态守护 | 4 个脚本 `--selftest` + 正式检查两步 | selftest 11/15/11/22 用例全过；正式检查 4 项全过 |
| E2E 全量 | `npm run e2e -- --reporter=line` | **181 passed**（1.6m），含新增 2 条网址域用例 |

**审核修复后复跑**：以上八项均由 `trellis-implement` 在全部代码与测试改动完成后真实执行，全部通过；`frontend/wailsjs/` 已存在，未跑 `wails generate module`。首轮 `npm test -- --run` 曾出现 136 个未处理异常（`Home.spec.js` 文件级 mock 缺目录方法导出，同步抛错外溢出 `Promise.allSettled`），已按「三 RPC 独立失败域」把调用包进微任务并补齐文件级 mock 后复跑全绿，未删校验、未跳过检查、未放宽门禁。

未执行 `npm run e2e:desktop`（需桌面构建环境，非本次门禁清单）。`frontend/wailsjs/` 已存在，未跑 `wails generate module`。工作树无 `coverage.out` 等残留产物。

**独立复核追加（2026-12-02）**：`trellis-check` 逐项读代码核实 §7 十项修复全部真实落地，并串行重跑全量门禁，`go vet` / `go test ./...` / 后端覆盖率 / `npm test -- --run`（3182 用例、零未处理异常）/ 前端覆盖率 87.59% / `npm run build` / 四个静态守护 / `npm run e2e`（181 passed）全部通过；另修正 3 处文档注释口径滞后（`model/app_error.go` 错误码注释、`docs/spec/web-links.md` 导语 D1–D9、`docs/spec/README.md` 残余风险计数）。

> **环境约束（复核实测）**：本机五个重门禁并发执行会触发 Windows 分页文件不足、`spawn errno -4094`、web serve 404、embed 资产竞态与 `page.goto` 30s 超时，首轮并发曾出现 `coverage-check.sh` FAIL、前端覆盖率 4 failed、`go test` 超时、E2E 164/17；**门禁必须串行执行**，串行后全部通过，首轮失败均为资源争抢而非产品缺陷。首轮 E2E 失败日志经截断未逐条取证，以串行 181 全绿反证。

## 6. 已接受边界与残余风险

`docs/spec/web-links.md` §8 原登记 11 项，2026-12-01 代码审核后第 9/11 项按用户「全部修」裁决撤销并移入 §10 验证矩阵，剩余 9 项为裁决接受的残余风险：

| # | 边界 | 处置 |
|---|---|---|
| 1–7 | 目录计数大小写、Unicode 折叠差异、浏览器文件选择取消、通用错误面、记录失败后关弹窗、默认筛选档、E2E 改键桩口径 | 沿用既有裁决，见 `docs/spec/web-links.md` §8 |
| 8 | `schemaVersion` 保持 1 无法区分「v1 无 folders」与「v1 有 folders」 | 换取三条兼容链，D6 显式接受 |
| 9 | ~~删除含显式子目录的父目录时，父目录作为中间层级仍可见~~ | **已修复（D8 第 2 项）**：`DeleteFolder` 级联移除目标项与全部显式子目录项，守卫仍拦网址、不删网址；确认文案明示子目录数量，成功提示与实际删除数一致；断言见 `docs/spec/web-links.md` §10 |
| 10 | 显式清单项与网址 `Path` 仅大小写不同时出现两个语义同目录节点 | 归并大小写会连带改动计数单点与既有裁决，登记备查 |
| 11 | ~~纯显式空目录无法改键（旧前缀零命中拒绝）~~ | **已修复（D8 第 1 项）**：`rewriteWebLinkPath` 放宽为「有网址或清单命中即可改键」，纯空目录只同步清单、`Moved=0` 仍原子落盘；断言见 `docs/spec/web-links.md` §10 |

## 7. 代码审核修复（D8/D9）

独立代码审核共 10 项发现，用户明确「全部修」。逐项落点如下，均不删校验、不跳过检查、不放宽门禁：

| # | 发现 | 修复落点 |
|---|---|---|
| 1 | 纯显式空目录无法改键：旧前缀零命中守卫把清单同步改写一并挡掉 | `service/web_link.go` `rewriteWebLinkPath` 放宽为「旧前缀下有网址**或**清单中有命中旧前缀的条目」即可改键；两者皆空才返回 `E_WEB_LINK_FOLDER_MOVE_INVALID`；`Moved=0`、`Skipped=[]` 仍无条件 `commitLocked` |
| 2 | 删除含显式子目录的父目录后，父层级由剩余子目录重新派生，删除看似无效 | `DeleteFolder` 按 `webLinkPathPrefixMatch` 段边界级联移除目标项与全部显式子目录项；守卫仍先拦「目录或子目录下有网址」，不删网址 |
| 3 | 删除确认文案未明示级联删除的子目录数量，成功提示缺失 | `WebLinkCachePanel.vue` 确认文案明示「将一并删除 N 个显式子目录」（N=命中清单项数，0 时沿用原文案）；成功后 `ElMessage.success` 提示与 `before − after` 实际删除数一致 |
| 4 | 契约文档仍把两项目录语义登记为已接受边界 | `docs/spec/web-links.md` §8 第 9/11 项改写为「已修复」并移入 §10 验证矩阵；§2 单点表、§3.2 错误码表、§6 口径行、§11 总结同步；`docs/spec/logging-and-errors.md` §4.3 与 `frontend/src/utils/error.js` 注释同步；本文 §6 同步 |
| 5 | `load()` 三个 RPC 共用单个 `Promise.all` + 统一 catch，目录接口失败会牵连网址 / 常用网址 | 改用 `Promise.allSettled`，逐个判 `status==='fulfilled'` 与 `Array.isArray` 守卫；目录清单失败只 `handleError` 上报且保留旧值（禁置空） |
| 6 | `deleteSelectedFolder` 缺防重标志 | 新增 `deletingFolder` ref（与 `creatingFolder` 对称），入口拦截，置位覆盖 `ElMessageBox.confirm` 与 RPC，`finally` 复位 |
| 7 | 创建 / 删除目录成功后重复 `await load()` | 两方法已返回完整清单，`folders.value` 直接采用返回值；创建后 `revealFolderPath`、删除后复位选中并 `syncExpandedKeysFromStore()`；`reloadAndRebuildFolders`（改键 / JSON 导入）保持不动 |
| 8 | 删除守卫手写 `toLowerCase()` 全等比较，与 Go `strings.EqualFold` 口径分叉 | `utils/webLink.js` 导出 `webLinkPathEqualFold` 单点（内部 `webLinkPathBoundaryMatch` 同源复用），组件守卫与级联计数复用；`docs/spec/web-links.md` §2.2 补该导出 |
| 9 | `RewriteFolder` 与 `rewriteWebLinkPath` 各自归一 old/new 前缀，共两次 | `rewriteWebLinkPath` 返回 `webLinkFolderRewrite`（含归一后的 old/new 前缀），`rewriteWebLinkFolderPaths` 与网址改写共用同一对前缀；同步全部调用点与单测 |
| 10 | `focusDialogFirst` 对同一目标解析两次；两个 resolve 函数各写一份三段式解析链 | `focusInput.js` 抽 `resolveRootElement(target, selector)` 公共单点，`focusDialogFirst` 组合 selector 一次解析后复用已解析元素聚焦，`focusInputAtEnd` 复用 `focusResolvedElement` |

**测试同步**：`service/web_link_test.go` 补纯空目录改键（清单改写、`Moved=0`、重载一致）与级联删除（删除数量、守卫仍拦网址、不删网址）两组，既有「旧前缀零命中拒绝」用例改写为「网址与清单皆零命中才拒绝」；`WebLinkCachePanel.spec.js` 移除与被测行为无因果的 `listFolders` 调用次数断言，补独立失败域与双击删除防重用例；`webLink.spec.js` / `focusInput.spec.js` 补路径相等单点、按钮解析单点与「只解析一次」守护；`frontend/e2e/web-link-cache.spec.js` 补空目录改键与级联删除 E2E（语义锚、禁 `waitForTimeout`、确认弹窗用 `:visible` + `.first()`）。

## 8. 总结

本次交付按 D1–D7 逐项落地，并按用户「全部修」裁决完成 D8/D9 共 10 项代码审核修复；跨层契约（13 个 App 方法、8 个错误码四处同步、`wailsjs` 手补三处）与文档口径已同步；`commitLocked` 保证 `links` 与 `folders` 一次原子写、失败一起回滚，`schemaVersion` 保持 1 维持旧数据兼容。全量门禁复跑结果见第 5 节。**代码未提交、未暂存、未推送**，提交时机由用户决定。
