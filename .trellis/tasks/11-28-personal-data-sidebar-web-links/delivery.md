# 个人数据侧边栏与网页地址缓存：交付说明

> 任务目录：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`｜阶段：Phase 2 / PR1–PR6｜最后更新：2026-11-29

## 目录

1. [摘要](#1-摘要)
2. [交付范围与验收对照](#2-交付范围与验收对照)
3. [决策 12 差异登记（供父任务复核）](#3-决策-12-差异登记供父任务复核)
4. [T4 后续 PR 登记](#4-t4-后续-pr-登记)
5. [门禁取证汇总](#5-门禁取证汇总)
6. [残余风险与已接受边界](#6-残余风险与已接受边界)
7. [交付口径登记](#7-交付口径登记)
8. [总结](#8-总结)

---

## 1. 摘要

**结论前置**：本任务将「提示词」一级侧边栏改造为「个人数据」（`personal-data`）双签页，新增「网页地址缓存」签页，完成本地 JSON 数据面、多层级虚拟目录、批量导入、目录改键、双通道 JSON 导入导出、常用网址区与 `Ctrl+Alt+W` 速开弹窗；PR1–PR5 代码已闭环，PR6 完成文档沉淀与三处表述收口。**浏览器通道全量开放（决策 12）与父任务 `11-24-personal-dashboard/prd.md:44` 隐私约定存在显式差异，本任务不擅自改写父任务约束，供父任务合并时复核**。概览 header-actions 常用网址入口登记为 T4 判定解锁后的独立 PR，本期概览零改动。

## 2. 交付范围与验收对照

### 2.1 六个 PR 交付范围

| PR | 交付内容 | 状态 |
|---|---|---|
| PR1 | `model/web_link.go`、`service/web_link.go`（六个单点函数与原子写）、`app_web_link.go`（10 个 App 方法）、`app_services.go` 两处装配、`frontend/wailsjs/` 三处手同步、Go 单测、6 个错误码四处同步 | 已闭环 |
| PR2 | 面板改名与 `prompts → personal-data` 原位迁移、`shortcutOpenOverview` 契约漂移修复、`shortcutOpenWebLinks` 字段与往返断言、静态守护脚本、mock 默认值 | 已闭环 |
| PR3 | `PersonalDataPanel.vue` 双签页容器、`WebLinkCachePanel.vue` 列表表单虚拟目录树标签检索已读归档固定常用网址区、剪贴板批量导入、`utils/webLink.js` 单点 | 已闭环 |
| PR4 | 目录重命名与移动改键、Go 文本进出双方法、`utils/webLinkFile.js` 双通道文件 IO 分流、目录判定大小写不敏感统一、徽标计数改为按条累加 | 已闭环 |
| PR5 | `Ctrl+Alt+W` 快捷键分支、`WebLinkQuickOpenDialog.vue` 速开弹窗、外链唯一出口回归、双通道全量开放回归 | 已闭环 |
| PR6 | `docs/spec/web-links.md` 深度契约、`docs/spec/README.md` 索引、`README.md` 面板与快捷键更新、本交付说明、`AGENTS.md` 钩子级两行（经用户确认后由主会话写入）、§19.2 第 5/6/7 项表述收口 | 本轮完成 |

### 2.2 验收 18 项对照结论

| # | 验收项 | 结论 | 依据 |
|---|---|---|---|
| 1 | 一级入口「个人数据」四处同改通过静态守护，提示词语义锚不回归 | 通过 | PR2；`check-sidebar-panel-icons` 双向比对 |
| 2 | 老配置无缝升级：`sidebarOrder` 原位映射、老 `session.json` 恢复、老快捷键值不丢失、无残留图标键 | 通过 | PR2 |
| 3 | `shortcutOpenOverview` 与 `shortcutOpenWebLinks` 通过 Save→Get→磁盘 JSON 往返断言 | 通过 | PR2 |
| 4 | 双签页可切换、签页状态符合会话快照规范、新增 RPC 已补 mock 默认值 | 通过 | PR2/PR3；第 15 节裁决 1 定为 `uiStore` 内存态，不入会话快照 |
| 5 | 网址增删改查与标题 / 网址 / 标签 / 路径 / 备注搜索过滤 | 通过 | PR1/PR3 |
| 6 | 打开后保留记录，仅更新 `LastOpenedAt` / `OpenCount`；手动已读归档与三档筛选生效 | 通过 | PR1/PR3 |
| 7 | 剪贴板批量导入多条，重复 URL、非 http(s)、非法路径给出明细且失败不影响已成功条目 | 通过 | PR3；第 13 节裁决 3 定义行格式 |
| 8 | 打开经唯一外链出口，非 http(s) 在出口内被拒，双通道行为一致 | 通过 | PR3/PR5；`docs/spec/url-opening.md` |
| 9 | 面板内常用网址固定置顶加补足 8 条，归档不参与自动补足，口径为单点函数且可测试 | 通过 | PR1/PR3；第 13 节裁决 7 补齐固定项内部排序 |
| 10 | 本期零改动概览，概览入口登记为 T4 解锁后独立 PR | 通过 | PR6 本说明第 4 节 |
| 11 | 多层级虚拟目录浏览与过滤，`'a'` 不误命中 `'ab/x'`，目录与标签互不干扰 | 通过 | PR3/PR4 |
| 12 | 目录名写入前归一，空目录不可见且不提供预建入口，展开面与 `store.nodesMap` 一致 | 通过 | PR3/PR4 |
| 13 | 目录改键按边界改写后代、禁移入自身子树、允许移到根、目标已存在合并且重复保留目标侧、一次性原子写无半态 | 通过 | PR4 |
| 14 | 导入导出覆盖全量字段，整批校验后原子落盘无半态，导出文件再次导入等价空操作，双通道各有入口 | 通过 | PR4 |
| 15 | `Ctrl+Alt+W` 唤起独立速开弹窗，输入即过滤、上下选择、回车打开、`ESC` 关闭，`CommandPalette.vue` 零改动，新增组件 `window.open` / `location.href` 零命中 | 通过 | PR5 |
| 16 | 自定义快捷键可录制修改且重启不丢失，输入框 / 终端 / 弹窗聚焦不抢占，与保留键冲突被拒绝 | 通过 | PR2；PR5 快捷键分支零改动 |
| 17 | 新增修改的 Go 契约与 `frontend/wailsjs/` 三处同步，相关单测 / E2E 通过 | 通过 | PR1；本说明第 7 节登记生成产物口径 |
| 18 | README / 相关规范按需更新，新增深度契约写入 `docs/spec/`，钩子级规则追加到 `AGENTS.md` 关键规则清单 | 通过 | README、`docs/spec/web-links.md` 与索引已更新；`AGENTS.md` 两行钩子级规则经用户确认后于 2026-11-29 写入（289 / 327 字符，均属钩子密集行 ≤350 上限），文档版本同步 `v2.51` → `v2.52` |

## 3. 决策 12 差异登记（供父任务复核）

> **本节为本任务与父任务工程约束的显式差异登记，供父任务合并时复核；本任务不擅自改写父任务约束。**

| 项 | 内容 |
|---|---|
| 父任务隐私约定原文 | `.trellis/tasks/11-24-personal-dashboard/prd.md:44`：「隐私数据面须加入 `main.go` `RPCHiddenMethods` 并在 `isBrowserChannel()` 隐藏入口」 |
| 本任务用户明确选择 | 决策 12「全量开放」：10 个网址 App 方法全部**不加入** `main.go:262` 的 `RPCHiddenMethods`，前端 `isBrowserChannel()` 不隐藏「个人数据」面板、速开弹窗与网址数据面；桌面与 serve 模式查询、写入、打开行为一致 |
| 风险 | 网址列表含浏览痕迹，在浏览器访问通道可见；`server/rpc.go` 通过反射调用任意导出方法，默认对浏览器通道开放 |
| 用户知悉情况 | 用户在充分知悉上述风险、父任务约定与调研「建议默认隐藏」后，明确选择全量开放（选项 3），见 `prd.md` §7.1 |
| 缓解措施 | ① URL 落盘前 `normalizeWebLinkURL` 内置 http(s) allowlist；② 所有打开消费点统一 `openWebLink` 唯一出口并二次校验；③ 不删除、不绕过 `app_preview.go` 的 `wailsRuntimeUnavailable` 守卫；④ 浏览器通道既有认证、审计、令牌与 IP 封禁机制保持生效；⑤ 不删除、不放宽任何既有校验 |
| 复核要求 | 父任务合并时须复核该差异是否接受；若需收紧通道，由父任务另作裁决，本任务不预设结论 |

完整契约与缓解清单见 `docs/spec/web-links.md` §4。

## 4. T4 后续 PR 登记

| 项 | 内容 |
|---|---|
| 待办事项 | 概览 header-actions 常用网址入口 |
| 解锁条件 | `2026-12-14 09:07` T4 门槛取证判定解锁后**另立任务**，不在本任务范围内合入 |
| 本期边界 | `OverviewView.vue`、`GetOverviewSnapshot` / `OverviewSnapshot`、T4 埋点 watch 与主看板 5 模块零改动；常用网址区仅落在「个人数据」面板内 |
| 复用口径 | `favoriteWebLinks` 单点已为面板与后续概览入口共用，后续 PR 不得另造排序口径 |
| 依据 | `prd.md` §3.5、§8、§9；第 15 节裁决 8 |

## 5. 门禁取证汇总

### 5.1 PR5 收尾复核取证（`trellis-check` 串行复验，见 `prd.md` §21.1）

| 命令 | 结果 |
|---|---|
| `npm test -- --run` | 137 文件 / 3148 用例全通过 |
| `npm run test:coverage` | Statements 87.54% / Branches 81.33% / Functions 85.72% / Lines 90.17%，四档均 ≥70% |
| `npm run build` | 通过，已按 `AGENTS.md` §2 恢复 `frontend/dist` 占位 |
| E2E 五 spec | 21/21 通过（sidebar-shortcuts 5、prompt-library 2、prompt-library-editor 3、web-link-cache 6、速开 4） |
| `go vet ./...` 与单独一次 `go test ./...` | 全绿；PR2 曾出现的未取证 exit 1 未复现 |
| 四守护脚本 `--selftest` 加正式检查 | 全通过（listener-hooks / sidebar-panels / panel-icons / dep-consistency） |

边界取证：`frontend/wailsjs/` 三处绑定齐备；6 个 `E_WEB_LINK_*` 错误码四处同步；`main.go` `RPCHiddenMethods` 零改动；`CommandPalette.vue` diff 为空；三个新文件 `window.open` / `location.href` / `atob(` 零命中。

### 5.2 PR6 本轮复验取证（严格串行，Go 与 npm 未并行）

| 命令 | 真实结果 |
|---|---|
| `npm test -- --run` | `EXIT_CODE=0`；137 文件 / 3148 用例全通过，耗时 56.20s |
| `npm run test:coverage` | `EXIT_CODE=0`；Statements 87.54% / Branches 81.33% / Functions 85.72% / Lines 90.17%，四档均 ≥70% |
| `npm run build` | `EXIT_CODE=0`，`✓ built in 3.63s`；已按 `AGENTS.md` §2 恢复 `frontend/dist/index.html`（16 字节）与 `frontend/dist/assets/app.js`（18 字节）占位 |
| E2E 五 spec | `EXIT_CODE=0`；21/21 通过（sidebar-shortcuts 6、prompt-library 2、prompt-library-editor 3、web-link-cache 6、速开 4），耗时 22.9s |
| `go vet ./...` 与单独一次 `go test ./...` | 均 `EXIT_CODE=0`；`go vet` 无输出，`go test` 主包 40.525s 通过、其余包 cached/无测试文件；PR6 无 Go 改动，两命令与 npm 链严格串行 |
| Markdown 自检 | 新增/修改 `.md` 无模板占位符残留、无空中文括号、无纯英文段落；表格内裸竖线已按本仓先例转义 |

> PR6 改动面为文档、两处注释与一处 mock 默认值形状；`SaveFile` 由 `true` 改为 `null` 后经全量单测、覆盖率、构建与 E2E 五 spec 复验，无回归。E2E 构建产物落 `.e2e-dist`，未触碰生产 `dist` 占位。

## 6. 残余风险与已接受边界

| # | 边界或风险 | 裁决依据 |
|---|---|---|
| 1 | 目录计数徽标按 `Path` 原始大小写派生，筛选判定大小写不敏感；手改脏数据下徽标数可不等于筛出条数 | 第 17 节裁决 1 |
| 2 | 前端 `toLowerCase()` 与 Go `strings.EqualFold` 在 `İ` / `ß` 等 Unicode 特殊折叠字符上存在理论差异 | 第 16 节裁决 3、第 19.2 节第 1 项 |
| 3 | 浏览器文件选择取消依赖 `cancel` 事件与空 `files` 双路，极旧环境可能挂起；`input.click()` 抛异常时留游离节点 | 第 17 节裁决 4、第 19.2 节第 3 项 |
| 4 | 读取文件失败或过大抛普通 `Error`，经 `handleError` 走 error 级，不新增错误码 | 第 17 节裁决 5 |
| 5 | `RecordWebLinkOpen` 失败后仍关闭速开弹窗 | 第 20 节裁决 3 |
| 6 | `statusFilter` 默认「全部」，改动默认档会造成 E2E 回归 | 第 16 节裁决 2、第 19.2 节第 4 项 |
| 7 | E2E 改键桩「跳过 1 条重复」与「总数 2 → 2」并存，桩不模拟后端落盘；后端真实减少语义由组件单测「4 → 3」覆盖 | 第 19.2 节第 6 项、PR6 表述校正 |

以上七项均为已接受边界或残余风险，**非待修缺陷**；完整口径、影响与处置见 `docs/spec/web-links.md` §8。

## 7. 交付口径登记

| 事项 | 口径 |
|---|---|
| `frontend/wailsjs/` 不入库 | 该目录为 `wails generate module` 生成产物、被 `.gitignore` 忽略。本任务未使用 `type X string` 具名别名，干净检出按 `AGENTS.md` §2 前置链生成即可得等价绑定；`docs/spec/overview-open-tracking.md:31` 的「禁 generate」仅针对「手补 `models.ts` 别名会被覆盖」场景。PR1 本地手同步三处用于即时构建验证，不入库（第 13 节裁决 1 要求 PR6 显式登记） |
| `AGENTS.md` 钩子级规则 | 本轮按两级分流起草 2 行拟改片段并逐行标注整行字符数（289 / 327 字符，钩子密集行 ≤350 合规），经用户明确确认后由主会话写入 `AGENTS.md:231-232`，并同步末尾「最后更新」与文档版本 `v2.52` |
| 两级分流判断 | `docs/常见问题.md` 与 `docs/开发规范.md` 本轮均判定**无需写入**，理由见下表；详细契约落 `docs/spec/web-links.md`，索引同步 `docs/spec/README.md` |

### 7.1 两级分流判断过程与理由

| 目标文档 | 体例 | 本轮可沉淀内容 | 结论与理由 |
|---|---|---|---|
| `docs/常见问题.md` | 症状 / 原因 / 解决方案 / 相关文件 的问答体，收录**已验证报错解法** | 第 17 节、第 19.2 节、第 20 节七项均为**已接受边界与残余风险**，非可复现报错；PR6 三处收口均为注释或 mock 表述校正；决策 12 属产品裁决 | **无需写入**：无症状、无复现步骤、无排障解法，写入会把已接受边界误登记为待修缺陷。若日后 `toLowerCase()` 折叠差异或浏览器文件选择取消在真机复现为具体报错，再按问答体补入 |
| `docs/开发规范.md` | 跨技术栈通用规范，正确 / 错误代码示例加原因（Go 风格、Git 检测、日志、错误处理、外链、提交、测试、性能、安全） | 新增内容全部是**项目专属深度契约**：网址域六个单点、10 个 App 方法签名、6 个错误码四处同步、决策 12 差异、双通道文件 IO 分流 | **无需写入**：按 `AGENTS.md`「关键规则与规范沉淀」两级分流，详细契约已落 `docs/spec/web-links.md`，钩子级规则经用户确认后已写入 `AGENTS.md` 关键规则清单；再写入通用规范会造成三处重复、口径分裂，且该文档不承载项目专属函数签名与错误码清单 |

## 8. 总结

本任务六个 PR 完成面板改名与老配置迁移、网址数据面与双签页、目录改键与双通道导入导出、快捷键速开弹窗及文档沉淀，验收 18 项全部闭环，其中第 18 项的 `AGENTS.md` 钩子行经用户明确确认后由主会话写入。需要父任务重点关注的是决策 12：浏览器通道全量开放与 `.trellis/tasks/11-24-personal-dashboard/prd.md:44` 的隐私约定存在显式差异，缓解措施不降低既有检查，**本任务不擅自改写父任务约束，供父任务合并时复核**；概览 header-actions 常用网址入口待 `2026-12-14 09:07` T4 判定解锁后另立任务。门禁取证与 PR6 本轮复验结果见第 5 节及返回报告。
