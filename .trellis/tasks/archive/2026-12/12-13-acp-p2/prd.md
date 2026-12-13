# ACP P2 阶段整体验收（PRD）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | 硬边界 |
| 5 | 收敛结论总表（V1–V4） |
| 6 | Requirements |
| 7 | Acceptance Criteria |
| 8 | 验收执行方案 |
| 9 | 决策记录（ADR-lite） |
| 10 | Out of Scope |
| 11 | Technical Notes |

## 1. 摘要

P2 四项能力已全部落地并各自归档：Q2 多 provider 能力字段契约收口（P1 阶段 7 / scope 任务实现阶段）、Q3 task DAG（2026-12-12）、Q4 decision gates（2026-12-12）、Q1 worktree 隔离（2026-12-13）。本任务对 P2 阶段做整体验收：自动回归（静态 + 后端全量单测 + 集成 + 四层覆盖率门禁 + 前端单测 + 四指标 + E2E）、一条五步真机人工串联验证、两项登记残余风险处置（①补单测钉行为定口径、②保持登记复核断言）。验收发现缺陷只登记不修（修复另立任务或用户明确授权）。任务独立创建为 `.trellis/tasks/12-13-acp-p2/`，不碰已归档四任务；不 commit、不 push、不归档。

## 2. Goal

以四份归档任务的验收口径与测试矩阵为基准，执行一次 P2 阶段级整体验收：验证四项契约在合并态互不破坏、门禁全量通过、串联场景真实链路可走通、残余风险有明确处置结论；产出可证伪的验收记录（`acceptance.md`），作为 P2 阶段收口证据。

## 3. What I already know

- 四份归档任务与验收口径：
  - `12-11-acp-p2-scope`（PRD §6/7/9）：Q1 延后、Q2 能力字段契约收口、Q3 DAG 契约、Q4 gate 语义；六条硬边界（不换 stream-json 通道、`AiFunctionService` 零改动、事件走 `emitChatTaskEvent`、`applySink` 仅复核、不改 `server/ws.go`、降级路径不变）。
  - `12-11-acp-p2-q3-task-dag`：`requestId` 节点 ID + `dependsOn []string`；登记时 DFS 无环校验、成环 `E_CHAT_DELEGATE_CYCLE`；失败传播「独立分支继续」；`waiting` 节点未 spawn、无事件、不在在途列表、不阻塞父终态；解阻塞须新 `requestId` 重派。测试矩阵五类后端单测（`chat_delegation_test.go`/`chat_delegation_dag_test.go`）+ 前端判别回归 + E2E 纪律。
  - `12-12-acp-p2-q4-decision-gates`：gate 零新增（复用 `requires_action`/`chat-question`/`chat-approval:*`）；`RespondChatApprovalForSession` 来源校验父不可代答；超时/取消走 `settleApprovals` 自动 deny + `chat-approval:cancelled`；跨层同步全部不触发。测试矩阵七类（状态映射/审批路由/超时取消/事件出口/DAG 衔接/前端单测/E2E）。
  - `12-13-acp-p2-q1-worktree`：`chatWorktreeManager.Create` 单点、`<父仓根>/.worktree/<childID>` detached、`.git/info/exclude` 忽略；进程退出/`killSession`/`CloseAll`/spawn 失败回滚幂等回收；`task_cancel` 禁回收；三错误码三处同步（`E_CHAT_WORKTREE_CREATE_FAILED`/`E_CHAT_WORKTREE_REMOVE_FAILED`/`E_CHAT_WORKTREE_NOT_GIT_REPO`）。测试矩阵七类（创建绑定/DAG 衔接/回收失败/事件出口/取消 gate/前端/E2E）。
- `docs/spec/ai-chat-service.md` §11 已收录 P2 四项落地段落，含两项登记残余风险：
  1. 父会话自身为 worktree（`.git` 为文件）时 `gitInfoExcludePath` 写入该 worktree 私有 gitdir 的 `info/exclude`——git 对 linked worktree 实际读取 common dir 的 `info/exclude`，写入私有 dir 的规则是否被读取存疑，需实验钉住。
  2. `delegateTaskInternal` 的 git 创建仍在 `s.mu` 内（低频 MCP 路径，`util.GitCommand` 30s 超时），`RunChat` respawn 已移锁外，两处口径刻意分叉。
- 门禁基线（`docs/spec/test-coverage-gate.md`）：后端 `bash scripts/coverage-check.sh`（model ≥80% / server ≥80% / service ≥76% / util ≥40% 排除 `pty_windows.go`、主包不设门禁）；前端 `npm run test:coverage`（lines/branches/functions/statements 四指标 ≥70%，exclude `wailsjs/**`，低于阈值 exit 非 0）。
- 测试稳定性约束（`docs/spec/test-stability.md`）：禁固定端口、禁 mtime 时序、禁 sleep 等待；本机常驻 workbench.exe 监听端口需避开。
- 新增单测（V3-①）须遵守：`t.TempDir()`、`util/testutil` 既有辅助（RunGit/WriteFile/InitTempRepo）不重复造轮子、辅助参数 `testing.TB`。
- 本任务为新独立任务 `.trellis/tasks/12-13-acp-p2/`，不碰已归档四任务；不 commit、不 push、不归档。

## 4. 硬边界

| 硬边界 | 验收约束 |
|---|---|
| 不碰已归档任务 | 不修改 `12-11-acp-p2-scope`、`12-11-acp-p2-q3-task-dag`、`12-12-acp-p2-q4-decision-gates`、`12-13-acp-p2-q1-worktree` 及其产物 |
| 不改生产代码 | 只执行测试/静态检查/补验收用单测（V3-① 已授权）/记录；生产代码缺陷只登记，修复另立任务或用户明确授权 |
| 契约零改动为断言基线 | `emitChatTaskEvent` 单点、`requestId`+`eventSeq` 二维判别、`workState` 五态、`stopReason` 仅 idle、成本不变量（父/M4 禁累加子成本）、协议残余风险禁伪修 |
| git 操作 | 不 commit、不 push、不归档；本任务自身产物不触发提交 |

## 5. 收敛结论总表（V1–V4）

| 编号 | 主题 | 收敛结论 |
|---|---|---|
| V1 | 验收范围 | **自动回归 + 一条真机串联人工验证**：静态 `go vet` + 后端全量 `go test`（含 integration tag）+ 前端 `npm test` + 既有 E2E `ai-chat.spec.js` 全量自动回归；另按 V2 清单做一条真机人工串联验证并记录结果。四项落地各自任务已过单测门禁，阶段验收价值在回归与串联；审批/委派真机行为 mock 不了，人工一条成本可控 |
| V2 | 串联场景口径 | **五步真机人工清单 + 每步可观察证据，不新增跨域串联单测**（Q3/Q4/Q1 分域矩阵已覆盖全部交界断言，重复建串联用例只扩测试面无新证据）；取消后的回收用「删除会话」触发，避免真机等待 10 分钟空闲超时 |
| V3 | 两项残余风险处置 | **①补单测钉行为定口径**：构造父会话 cwd 为 linked worktree 的临时仓，断言 exclude 写入路径 + 子目录是否从父会话 `git status` 隐藏——规则实际生效则风险口径改「预期行为」并同步 spec，不生效则升级缺陷登记、修复另立任务；**②保持登记复核断言**：仅复核现有超时/错误路径断言已覆盖（30s 超时由 `util.GitCommand` 保证、失败返 `E_CHAT_WORKTREE_*` 不无限挂），不重开 Q1 刻意分叉决策 |
| V4 | 门禁口径 | **全量重跑含覆盖率与 E2E**：后端 `go vet ./...` + `go test ./...` + `go test -tags=integration ./...` + `bash scripts/coverage-check.sh` 四层门禁；前端 `npm test` + `npm run test:coverage` 四指标 + `npm run e2e`。四项分三次提交落地，合并态覆盖率与 E2E 从未被整体验证；不含 soak 深跑（与契约验收相关性低，P2 未触碰泄漏敏感路径） |

## 6. Requirements

- V1–V4 已逐项收敛（一次一问、附推荐答案，全部按推荐确认）。
- 按 V1/V4 执行自动回归（A1–A7，见第 8 节），逐项记录 exit code 与关键输出。
- 按 V2 执行五步真机人工串联清单（B①–⑤），逐步记录观察点证据。
- 按 V3 执行残余风险处置：C1 补单测钉行为 + 按实验结论回写 spec 口径；C2 复核既有断言。
- 验收记录落盘 `.trellis/tasks/12-13-acp-p2/acceptance.md`：全部通过判 P2 阶段验收通过；任一失败登记缺陷（不本任务内修，除 V3-① 授权的单测）。
- `implement.jsonl` / `check.jsonl` 仅含 spec / research 文件。
- 用户确认后才运行 `task.py start`；不 commit、不 push、不归档。

## 7. Acceptance Criteria

- [x] V1–V4 逐项收敛并写入 PRD。
- [x] A1–A7 自动回归全部执行且记录（含四层覆盖率与前端四指标实测值）。
- [x] B①–⑤ 真机串联清单执行且逐步记录观察点证据（B④ 真机入口被 DEF-2 连锁堵死、由单测背书；B⑤ 暴露 DEF-4，均如实登记）。
- [x] C1 单测落地并按实验结论回写 `docs/spec/ai-chat-service.md` §11 残余风险口径（实验定性：忽略失效 → 缺陷登记 DEF-1）。
- [x] C2 复核完成：git 失败路径超时与 `E_CHAT_WORKTREE_*` 断言在册，风险②保持登记。
- [x] `acceptance.md` 落盘，逐项通过/失败结论可证伪（含 DEF-1 至 DEF-4 缺陷登记）。
- [x] `implement.jsonl` / `check.jsonl` 整理完成（种子行删除）。
- [x] 用户确认后 `task.py start`；全程未 commit / push / 归档、未改生产代码。

## 8. 验收执行方案

### 8.1 自动回归（A1–A7，全部可证伪）

| 编号 | 命令 | 通过判据 |
|---|---|---|
| A1 | `go vet ./...`（仓根） | exit 0，零告警 |
| A2 | `go test ./...`（仓根） | exit 0，全绿；关注 `service/chat_*_test.go` 六文件 |
| A3 | `go test -tags=integration ./...`（仓根） | exit 0，全绿 |
| A4 | `bash scripts/coverage-check.sh`（仓根） | exit 0：model ≥80% / server ≥80% / service ≥76% / util ≥40%（排除 `pty_windows.go`）；记录各包实测值 |
| A5 | `npm test`（frontend/） | exit 0，全绿 |
| A6 | `npm run test:coverage`（frontend/） | exit 0：lines/branches/functions/statements 四指标 ≥70%；记录四指标实测值 |
| A7 | `npm run e2e`（frontend/） | exit 0，`ai-chat.spec.js` 全量通过；含「委派事件恢复」describe |

执行前置核对：本仓工作区已开发过，`frontend/wailsjs/` 与 `frontend/dist/` 应在位；若缺失按 AGENTS.md §2 前置链生成。执行期间不启动 `wails dev`（A 组跑完再进 B 组真机，避免端口/资源互扰）。

### 8.2 真机人工串联清单（B①–⑤，每步带观察点）

环境：真实 git 仓（临时演示仓或本仓副本，勿用本仓工作区直接跑委派写文件）、真实 claude CLI、`wails dev` 启动桌面端。

| 步骤 | 操作 | 观察点（可证伪） |
|---|---|---|
| B① | 父会话（cwd=git 仓）发委派意图：委派 A（写文件类小任务）与 B（dependsOn A 的后续任务） | B 登记 `waiting`：`task_status` 查 B 返回 `waitingDeps=[A]`/`depsSatisfied=false`；`<仓根>/.worktree/` 无 B 目录；无 B 的 `chat-task:queued/started` 事件；`ListChatActiveTasks(parentID)` 不含 B |
| B② | A done → B 激活 | `.worktree/<childB>/` 出现；`git worktree list` 含该路径且 HEAD 与父仓一致；`.git/info/exclude` 含 `.worktree/` 且父 `git status` 不显示 `.worktree/`；父工作树无新增文件、`.gitignore` 未变；`chat-task:subagent` 公告先于 B 的 queued/started |
| B③ | B 内触发审批（B 任务含敏感操作） | 审批弹窗带来源会话文案；B 的 `ChatTaskState.workState=requires_action`；allow → 回落 `running` 继续；父会话代答被拒（真机快速验证一次即可，单测已覆盖） |
| B④ | `task_cancel` B | B 当前轮 done `stopReason=cancelled`；进程存活；`.worktree/<childB>/` 仍在（禁回收）；后续轮 `cwd` 有效（可再发消息） |
| B⑤ | 删除会话（触发 killSession → pump `sessionProcessExit` 回收） | `.worktree/<childB>/` 消失；`git worktree list` 不再含该路径；`git worktree prune` 无残留 |

### 8.3 残余风险处置（C1/C2）

- **C1（风险①）**：在 `service/chat_worktree_test.go`（或同类）补一条单测：`util/testutil.InitTempRepo` 构造临时主仓 → `git worktree add` 建 linked worktree 作为父会话 cwd（`.git` 为文件）→ 走委派创建路径 → 断言 `gitInfoExcludePath` 实际写入路径（私有 gitdir 或 common dir，按代码现状钉住）+ 父会话（worktree）`git status` 是否显示 `.worktree/`。实验结论回写 `docs/spec/ai-chat-service.md` §11：规则被 git 读取生效 → 残余风险口径改「预期行为（per-worktree 语义）」；不被读取/不隐藏 → 升级缺陷登记（修复另立任务，不在本任务内修）。真机 B② 可选复核一次。
- **C2（风险②）**：复核既有断言已覆盖——`chat_worktree_test.go` 中 git 失败路径返 `E_CHAT_WORKTREE_CREATE_FAILED`、`util.GitCommand` 30s 超时兜底、无无限挂；保持登记不动，验收记录中登记复核证据（测试名 + 断言点）。

### 8.4 验收记录载体

`.trellis/tasks/12-13-acp-p2/acceptance.md`：A1–A7 命令 + exit code + 关键输出摘要（覆盖率实测值）；B①–⑤ 观察点逐项勾选与证据描述；C1/C2 实验结论与登记口径。判定规则：A/B/C 全部通过 → P2 阶段验收通过；任一失败 → 验收不通过 + 缺陷登记（修复另立任务）。

### 8.5 缺陷处置

验收发现失败只登记不修：`acceptance.md` 登记现象、复现步骤、涉及契约点；修复走新任务（或用户明确授权后在本任务内修）。唯一例外：C1 的补充单测已获 V3 收敛授权，属验收证据建设，非生产代码改动。

## 9. 决策记录（ADR-lite）

- **Context**：P2 四项能力分三次提交各自归档，合并态从未整体验证；两项残余风险中风险①的真实 git 行为存疑（linked worktree 读取 common dir 还是私有 dir 的 info/exclude），风险②为已决策的刻意分叉。
- **Decision**：验收 = 自动回归全量重跑（含覆盖率与 E2E）+ 一条五步真机人工串联（不新增跨域串联单测）+ 风险①补单测实验定口径、风险②保持登记复核断言；缺陷只登记不修。
- **Consequences**：合并态门禁与串联链路获得一次性完整证据；风险①口径从「模糊登记」收敛为「实验钉住的明确结论」；新增一条单测是本任务唯一代码面改动（授权范围内）；真机清单人工成本一条链路，E2E 自动化不做（审批真机行为 mock 不了且违反 E2E mock 单一数据源纪律）。

## 10. Out of Scope

- 不修改任何生产代码（Go 业务代码 / Vue / 配置）；生产代码缺陷只登记，修复另立任务或用户明确授权。
- 不新增跨域串联集成单测（分域矩阵已覆盖交界断言）。
- 不实现新功能、不扩大 P2 契约面。
- 不做 soak 深跑（`-soak-rounds`）。
- 不修复 result 行无轮次标识的协议残余风险（CLI 侧限制，继续登记）。
- 不触碰已归档四任务；不 commit / push / 归档。

## 11. Technical Notes

- 任务目录：`.trellis/tasks/12-13-acp-p2/`，状态 planning。
- 输入材料：四份归档 PRD（scope §6/7/9、q3、q4、q1 验收口径与测试矩阵）、`docs/spec/ai-chat-service.md` §11、`docs/spec/test-coverage-gate.md`、`docs/spec/test-stability.md`。
- 关键测试文件：`service/chat_p0_test.go`、`service/chat_questions_approvals_test.go`、`service/chat_service_test.go`、`service/chat_delegation_test.go`、`service/chat_delegation_dag_test.go`、`service/chat_worktree_test.go`、`frontend/src/store/__tests__/aiChat.spec.js`、`frontend/src/components/__tests__/AiChatPanel.spec.js`、`frontend/src/utils/__tests__/error.spec.js`、`frontend/e2e/ai-chat.spec.js`。
- 门禁命令：`bash scripts/coverage-check.sh`（后端四层）、`npm run test:coverage`（前端四指标）、`npm run e2e`（Playwright）。
- 测试辅助：`util/testutil`（RunGit/WriteFile/InitTempRepo/soak），C1 补单测复用不重造。
- 本机环境：Windows 11、Git Bash；常驻 workbench.exe 需避开端口；真机 B 组须 `wails dev`。
