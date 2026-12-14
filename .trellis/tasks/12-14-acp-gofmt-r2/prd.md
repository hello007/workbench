# ACP 残留小卫生：gofmt 存量格式化与 R2 滞留审批提示决策

## Goal

收尾 ACP P2 归档后的三件残留小卫生：① gofmt 格式化存量未格式化 Go 文件（纯格式零语义）；② 对验收记录 R2 疑点（其他会话滞留审批无 UI 提示）收敛「角标/红点 vs 不做」决策并记录；③ 确认演示仓 worktree 残留状态。

## What I already know

### ① gofmt 清单（`gofmt -l .` 实测 2026-12-14，共 **9 个**文件，非预估 7 个）

| # | 文件 |
|---|---|
| 1 | `server/selfsigned_test.go` |
| 2 | `server/ws.go` |
| 3 | `service/assets_search.go` |
| 4 | `service/chat_service_test.go` |
| 5 | `service/git_file_history_test.go` |
| 6 | `service/ip_ban_cidr.go` |
| 7 | `service/ip_ban_cidr_test.go` |
| 8 | `service/ip_ban_service_test.go` |
| 9 | `service/web_token.go` |

- 处理方式：`gofmt -w` 纯格式，零语义改动；完成后 `gofmt -l` 复核归零 + service 定向测试验证无破坏。
- 本仓无 lint/format 命令门禁（现状守护决策），存量格式化不违反任何约定。

### ② R2 出处与现状事实（评估材料，来自代码与归档验收记录）

- 出处：`.trellis/tasks/archive/2026-12/12-13-acp-p2/acceptance.md:102`「其他会话滞留审批无 UI 提示：W6 会话隔离调度下，滞留请求用户无感知需切会话处理（后端 settleApprovals 链保证有界，不会永久滞留）」。
- 现状机制（`frontend/src/components/AiChatPanel.vue`）：
  - 审批 FIFO 队列（:1581-1583）：只弹当前选中会话的审批，其他会话请求滞留队列（不弹、不丢），切换会话时补弹。
  - 状态条「等待工具授权…」（:815）仅对当前可见会话生效。
  - 会话下拉列表（:86-93）仅显示 title + updatedAt，无任何状态/角标。
  - store（`frontend/src/store/aiChat.js`）无 per-session 待审批计数字段。

### ③ 演示仓 worktree 实况（与任务描述不符，已处理）

- 演示仓：`D:\workspace\workspace_ai\tmp`。
- 执行时实况：`git worktree list` 登记 **3 个** detached worktree（时间戳均为 2026-12-14 诊断轮），**「已随会话删除回收」前提不成立**。
- 处理（2026-12-14，用户确认本任务内回收）：
  - 前 2 个（`...-1797212497054167000-2`、`...-1797217528175840500-2`）：`git worktree remove --force` 直接回收。
  - 第 3 个（`...-1797247897542306000-3`）：注册已清但目录删除被句柄占用——定位到孤儿子会话进程 PID 60896 `claude.exe`（`WORKBENCH_MCP_CHAT_SESSION_ID` 精确匹配，即 12-13-acp-p2 acceptance.md DEF-4「删除会话不级联杀子进程」缺口本体的今天实例）；taskkill 前进程已自行退出（watchdog 收割），随后目录删除成功。
  - 终态复核：`git worktree list` 仅剩主仓、`.worktree/` 空、PID 60896 不存在。

## Requirements

* R1: gofmt -w 格式化上述 9 个文件，`gofmt -l` 复核归零，diff 仅空白/缩进/换行（零语义）。
* R2: 决策=**不做**（已确认 2026-12-14）：ADR-lite 记录于本 PRD，并同步 `docs/spec/ai-chat-service.md` §11 一行锚点（不做决策 + 重评触发条件由归档验收记录承载）。
* R3: 演示仓 worktree **本任务内回收**（已确认 2026-12-14）：`git worktree remove` ×3（注册与目录一并清除），复核 `git worktree list` 归一。
* R4: 完成后统一提交（不推送）。

## Acceptance Criteria

* [x] `gofmt -l .`（排除 frontend）输出为空。
* [x] 格式化 diff 纯空白类改动（`git diff -w` 为空，30/30 行对称），`go vet ./...` 通过。
* [x] 定向测试通过：`go test ./service/ -run 'Chat|IpBan|WebToken|AssetsSearch|GitFileHistory'` ok 4.8s；`go test ./server/ -run 'TestEnsureSelfSignedCert|TestIsIA5StringSafe|TestWSHub'` ok 1.1s。
* [x] R2 决策以 ADR-lite 落 PRD（D1），锚点行落 `docs/spec/ai-chat-service.md` §4 审批弹窗条目（line 73）。
* [x] 演示仓 `git worktree list` 仅剩主仓，`.worktree/` 目录清空。

## Definition of Done

* 定向测试绿；`go vet` 绿。
* PRD 决策记录完整。
* 提交由本任务统一完成（用户已显式触发）。

## Out of Scope (explicit)

* 不实现角标/红点（R2 决策为「不做」，实现面不存在）。
* 不碰已归档任务目录（`.trellis/tasks/archive/`）。
* 不碰 `frontend/wailsjs/`、`frontend/dist/` 生成产物。
* 不新增 lint/format 门禁命令（现状守护决策不变）。

## Decision (ADR-lite)

### D1: R2 滞留审批提示 —— 不做

**Context**：W6 会话隔离调度下，非当前会话的工具授权审批滞留队列时无 UI 提示（12-13-acp-p2 验收 R2 疑点）。现状机制：审批 FIFO 队列不弹不丢、切换会话即补弹（AiChatPanel :1581-1583）、后端 settleApprovals 链保证有界不会永久滞留。做角标需 store 新增 per-session 待审批登记态（chat-approval:* 事件已有 chatSessionId 数据源）+ 会话下拉项 UI 改动，约一个独立任务量。

**Decision**：不做（2026-12-14 用户确认）。理由：桌面单用户场景，多会话并行且长时间停留他会话的场景窄；滞留有界兜底 + 切换即见弹窗已覆盖可用性底线；角标引入跨会话审批登记态的状态面与生命周期清理成本，收益不成比例。

**Consequences**：用户停留他会话期间对滞留审批无感知，需自行切换发现；后端有界兜底保证最终收敛，无数据丢失风险。若未来多会话并行成为主用法（重评触发条件），角标方案另立任务评估。

### D2: 演示仓 worktree 残留 —— 本任务内回收

**Context**：任务描述假设「两个诊断轮残留已随会话删除回收」，实测 `D:\workspace\workspace_ai\tmp` 有 3 个 detached worktree 在册（2026-12-14 诊断轮），前提不成立。

**Decision**：本任务内 `git worktree remove` ×3，复核归一。

**Consequences**：演示仓（临时仓）恢复单主仓状态；今后诊断轮结束应随会话清理链确认 `.worktree/` 归零。

## Technical Notes

- gofmt 覆盖 `server/`、`service/` 两包；`ip_ban_*` 为浏览器通道安全域（三期），`web_token.go` 为 token 域，`ws.go` 为 WS 通道——均为既有存量，非本任务引入。
- 状态注入提醒：格式化前确认工作区干净（当前 clean），避免与他人在途改动冲突。
