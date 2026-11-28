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
| G10–G16 文档 | README / spec / AGENTS.md / PRD / research / jsonl 同步 | 静态核对；`AGENTS.md:230` 实测 288 字符，按「钩子密集行 ≤350」合规 |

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
