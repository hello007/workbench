# 任务验证记录（11-27-ai）

> 本文件记录 `.trellis/tasks/11-27-ai/` 的门禁与验证证据；`check.jsonl` / `implement.jsonl` 按 Trellis 约定仅作上下文清单，不承担验证日志职责。

## 1. 四门禁（2026-11-28 最终复验）

| 门禁 | 命令 | 结果 | 证据 |
|---|---|---|---|
| Go 静态检查 | `go vet ./...` | 通过（无输出） | `GO_VET_OK` |
| Go 全量测试 | `go test ./...` | 全包 ok | `workbench 37.072s`、`service 244.469s`；model / server / util / util.testutil 命中缓存 |
| 前端单测 | `npm test -- --run` | 132 文件 / 3053 用例全通过 | Vitest v4.1.12，79.34s |
| 前端构建 | `npm run build` | 成功 | Vite v8.3.4，3.84s；仅有非阻塞 chunk 体积告警 |

修复前基线为 132 文件 / 3044 用例，本轮新增 9 条可鉴别用例。

## 2. 覆盖率分层门禁

| 层 | 阈值 | 实测 | 结论 |
|---|---|---|---|
| Go model | ≥80% | 92.8% | 通过 |
| Go server | ≥80% | 90.3% | 通过 |
| Go service | ≥76% | 81.8% | 通过 |
| Go util（排除 `pty_windows.go`） | ≥40% | 61.0% | 通过 |
| 前端 statements | ≥70% | 87.4% | 通过 |
| 前端 branches | ≥70% | 81.22% | 通过 |
| 前端 functions | ≥70% | 85.6% | 通过 |
| 前端 lines | ≥70% | 90.02% | 通过 |

后端由 `scripts/coverage-check.sh` 输出 `fail=0`；前端由 `npm run test:coverage -- --run` 硬失败门禁 exit 0。

## 3. 审核发现修复与验证

| 项 | 修复 | 验证 |
|---|---|---|
| P1 取消态续跑 | `service.IsTaskCanceled` + `validateAiAnswer` 取消分支 | `app_ai_answer_test.go` 八分支含「已取消但有 SessionID」；`go test ./...` |
| P2 续段结构化输出 | `buildClaudeArgs` 仅主段追加 `--json-schema` | `service/ai_function_structured_test.go` 组合用例断言保留 `--resume`、不带 `--json-schema` |
| P3 单测缺口 | 补 service 参数组装与前端回归用例 | 前端用例数 3044 → 3053；三份组件 spec 141 用例全绿 |
| G1 / G4 / G6 | 错误链路统一 `handleError`、纯 prompt 引导写 `PromptTemplate`、`canAnswer` 补 `!t.error` | 新增用例断言引导文案与失败态显隐 |
| G3 / G9 | 回读校验扩为全字段比对、原始 JSON 非法结构入口归一化、`validateAll` null 防护 | 新增用例覆盖非 description 字段不一致、`[null]` 不渲染崩溃、关闭重开可见落盘值 |
| G5 / S8 | 导入成功与概览下钻复位关键词与标签筛选、ID trim 判重、mousedown 不触发 | 新增三条待办面板用例 |
| S7 | 三份 spec 统一 `afterEach(vi.restoreAllMocks)` + `enableAutoUnmount` | 全量 `npm test` 无未处理错误 |
| G16 文档 | README / spec / AGENTS.md / PRD / research / jsonl 同步 | 静态核对；`AGENTS.md:230` 实测 288 字符，按「钩子密集行 ≤350」合规 |

## 3.1 独立复核追加修复（归档后）

`trellis-check` 独立复核在归档完成后回报 2 个本轮修复引入的缺陷，已追加修复并复验：

| 编号 | 级别 | 问题 | 修复 | 验证 |
|---|---|---|---|---|
| A | 阻断 | `model/ai_function.go:22` 的 `Tags` 带 `omitempty`：提交侧 `tags: []` 回读变 `undefined`，原比对逻辑恒判不一致，真机每次保存误报且不关闭弹窗；测试 mock 为提交即回读的镜像，无法鉴别 | `doSave` 引入 `isEmptyValue` 统一空语义（空数组/空对象/null/undefined/空串/0/false 等价），两侧皆空视为一致；单测 mock 改 `normalizeLikeBackend` 模拟真实 Go struct 往返（省略空 `tags`/`pinned`、补 `permissionMode`/`timeoutMinutes`/`completion` 默认值），新增鉴别用例断言「提交空 tags、回读缺键仍判成功并关闭弹窗」 | `npm test` 全量复验 |
| B | 严重 | `RunAiAnswer` 被误登记在 `WAILS_MOCK_E2E_EXTRA_RETURN_VALUES`（基础表止于 `:606`），且同表 `:935` 重复键覆盖；`setup.js` 只读基础表，vitest 全局兜底缺该方法 | 基础表补登记 `RunAiAnswer: 'task-vitest-answer-1'`；删除补充表内重复项；`docs/spec/ai-structured-output.md` §1.8 修正形状措辞（返回值对齐 `string`、done payload 对齐 `AiTaskRunResult`） | `npm test` 全量复验 |

同时修正由本轮改动产生的文档矛盾：spec 顶部链路 / 新增步骤 / 约束节补「仅主段追加 `--json-schema`」、§1.1 表格补第三列、§1.2「五类预期拒绝 + 引导来自前端 prefix + `!t.error` 守卫」、归档后 `prd.md` 目录锚点中文化。

## 4. 本轮未覆盖与待发起人确认

| 项 | 状态 | 说明 |
|---|---|---|
| 真机 `/release` 验证 | **未执行** | 需发起人重新打包应用后按 PRD 验收第 8 条操作，并如实记录结果（含失败与局限） |
| `--resume + --json-schema` 的 CLI 实际输出 | 未实测 | 参数组合已由 `buildClaudeArgs` 显式规避；规避前的实际输出表现未在本轮启动 claude 验证 |
| E2E 状态化回读校验 | 未收敛 | `wails-mock-defaults.js` 的 `GetAiFunctions` 为静态数组、`SaveAiFunctions` 未登记，E2E 侧回读校验恒真；需独立 E2E 任务引入状态化描述符并补「保存全部」用例 |
| 需求基线还原偏差 | 待确认 | 研究文档 §8 载明下发任务文本为 GBK 误解码乱码、按语义还原，需发起人确认 Goal / 需求与原始需求一致 |
| 非桌面模式入口语义 | 待确认 | 实现为 `isBrowserChannel()` 前置拦截 + 提示，按钮仍可见可点；与「入口隐藏」字面口径需产品裁决 |
| 关闭重开草稿语义 | 待确认 | 需求第 38 行「关闭重开前均不得丢弃草稿」与实现（关闭只写内存、重开从磁盘重载）存在语义差异 |
| `answer-bar` 在会议表格视图 | 未视觉验证 | 与 `followup-bar` 口径不一致，`.task-table` 固定高度叠加 `flex-shrink:0` 有潜在溢出 |
| `RunAiAnswer` 成功路径单测 | 不覆盖 | 会真实启动 claude 子进程；传参链由 `app_ai.go` 静态契约保证，参数组装层由 service 用例断言 |
| Wails 事件与 RPC 返回到达顺序 | 未实测 | 属 `doRunMain` / `doRunFollowUp` 既有同构链路的继承风险，非本轮新引入 |

## 5. 提交边界

本轮全部改动留在工作区，**未执行 `git commit` / `git push`**；按仓根 `AGENTS.md` 硬性约束，提交由用户决定。

另需注意 `.trellis/tasks/11-24-dashboard-t5-activity-log-service/prd.md` 属另一任务未收敛的 planning 预研草稿，与本任务实现代码同批未提交，提交时建议拆分边界。
