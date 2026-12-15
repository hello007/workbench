# ACP P1 工具面参数组合 Spike 验证

## Goal

在 ACP P1 设计（八项决策均为 A，Q1 选定 `--mcp-config` 本地 stdio MCP server 作为委派工具面）进入实现前，验证三个从未在仓内实测的参数/协议能力能否共存，产出 Spike 结论文档与隔离在临时目录的最小可复现验证脚本。**本轮只验证参数组合能否共存，不实现完整委派功能，不修改任何业务代码。**

## What I already know

- 用户明确本轮仅做工具面前置 Spike，按 Trellis 流程新建任务并加载 `trellis-brainstorm`，先读 PRD 与 research，再一问一答确认 Spike 范围；硬边界：不修改 `AiFunctionService`、不替换 `claude stream-json` 通道、不主动 `git commit`/`git push`、不主动进入实现阶段。
- 三个必须回答的问题（用户提供）：
  1. `buildChatArgs` 增加 `--mcp-config` 后，claude 长驻 `stream-json` 进程能否正常启动并持续接收 stdin？
  2. `--permission-prompt-tool stdio` 与 `--mcp-config` 能否同时生效？（审批 `control_request` 与 MCP `tool_use` 是否互不干扰）
  3. MCP server 的工具调用能否被模型正确发起并回到 Go 侧？
- 归档 PRD：`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md`，第 9.1 节明确本 Spike 为前置门槛，不通过则回退 prompt 围栏并重新设计工具面。
- 取证材料：`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/research/p1-backend-tool-surface.md`，结论是仓内唯一有先例的工具面为 `--mcp-config` 内联 stdio server，审批 control 通道只承载 `can_use_tool`/`interrupt`，`--tools`/`--allowedTools` 零取证不可用。
- 本机 `claude --version` = `2.1.334 (Claude Code)`；`claude --help` 显示 `--mcp-config <configs...>` 支持从 JSON 文件或字符串加载 MCP server，`--input-format stream-json` 仅与 `--print` 配合。
- 仓内参数真相源：`service/chat_service.go:945-962` 的 `buildChatArgs` 固定 `-p --input-format stream-json --output-format stream-json --verbose`、`--permission-mode` 恒传、`--disallowedTools AskUserQuestion --permission-prompt-tool stdio`，无 `--mcp-config`；`service/ai_function.go:1641-1697` 的 `buildClaudeArgs` 在 `-p` 单次模式序列化 `--mcp-config <内联 JSON>`。
- 历史实测：`.trellis/tasks/archive/2026-09/09-08-ai-batch2-config-form-mcp-stdio/research/mcp-stdio-config-format.md:94-135` 确认内联 JSON 顶层 `{"mcpServers":{...}}`、stdio 条目 `command`/`args`/`env`，`--strict-mcp-config` 可独占；`.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:12-17/58-117` 确认长驻流式输入多轮排队、审批 `control_request/can_use_tool` 与 `control_response` 闭环，且 stdio 与 MCP 形态审批互斥。
- 本机环境：Windows 11 + Git Bash；用户全局指令要求 Python 用 `python`；项目指令要求 E2E 可写目录用点前缀目录、Go 不扫描，本 Spike 脚本全部放系统临时目录。

## Assumptions（已确认）

- 三问全部使用本机真实 Claude CLI 认证与真实模型调用取证，不 mock CLI 进程；否则无法回答三个兼容性问题。
- 最小 MCP server 用 Python 标准库实现，脚本与 MCP 配置、日志、抓取的 stdout 全部落在系统临时目录（如 `$TEMP/acp-p1-spike-*`），不写入仓库任何目录。
- Spike 用最小 Go 驱动（`os/exec` 复刻 `buildChatArgs` 参数组合，但不修改 `buildChatArgs` 源码）启动 claude 子进程；仓库保持零业务代码改动。
- **【Q1 已确认】** 「回到 Go 侧」按严格口径取证：断言 MCP server 收到 `tools/call`、Go 驱动从子进程 stdout 读到 `tool_result` 与 `result` 事件。不要求把工具调用转成 `ChatService` 事件。

## Open Questions（已收敛）

| 编号 | 问题 | 结论 |
|---|---|---|
| ~~Q1~~ | 「回到 Go 侧」的可接受证据强度 | **A**：最小 Go 驱动复刻 `buildChatArgs` 参数 + 最小 stdio MCP server，真实调用本机 claude；断言 MCP server 收到 `tools/call`、Go 驱动从 stdout 读到 `tool_result` 与 `result` |

> 用户于 2026-12-09 确认选择 A。其余范围项按用户明示默认收敛：脚本放系统临时目录；结论文档写任务目录；全程不改业务代码。

## Requirements

- 按 Trellis 流程新建任务并加载 `trellis-brainstorm`；先读归档 PRD 与 research，再逐问确认 Spike 范围（本轮已执行）。
- **【Q1】** 「回到 Go 侧」按严格口径：最小 Go 驱动 + 最小 stdio MCP server + 真实 claude 调用，断言 MCP server 收到 `tools/call`、Go 驱动读到 `tool_result` 与 `result`。
- 必须回答三个指定问题，每个给出实测证据（命令、关键 stdout/stderr 片段、判定）与 PASS/FAIL 结论。
- 产出 Spike 结论文档（含目录/摘要/三问逐条结论/回退方案/PRD 影响章节/总结），写入任务目录。
- 产出可复现的最小验证脚本（隔离在临时目录，不进业务代码），文档记录脚本路径、运行前置、运行命令与清理方式。
- 若任一问题结论为不可行，明确指出回退方案（prompt 围栏）及需重新设计的 PRD 章节（至少 Q1 相关第 9.1 节、第 10 节 Decision、第 12 节 Out of Scope，逐项说明改动点）。
- 硬边界：不修改 `AiFunctionService`、不替换 `claude stream-json` 通道、不主动 `git commit`/`git push`、不主动运行 `task.py start` 进入实现阶段。

## Acceptance Criteria

- [x] 三个问题均有可复现实测证据与 PASS 判定：Q1 参数组合启动并持续接收 stdin、Q2 审批与 MCP 工具调用互不干扰、Q3 工具调用回到 Go 侧，详见 `spike-conclusion.md` 第 4 节。
- [x] Spike 结论文档存在（`spike-conclusion.md`），含三个问题的回答、回退方案与需重设计的 PRD 章节清单。
- [x] 最小验证脚本位于系统临时目录，仓库工作区除 Trellis 任务文件外零改动（`git status --short` 仅显示本任务目录）。
- [x] 结论明确 Q1 工具面前置门槛**通过**，可进入实现阶段（须用户另行确认）；保留 prompt 围栏回退路径作为备用。
- [x] 全程未修改 `AiFunctionService`、未替换 `claude stream-json` 通道、未 `git commit`/`git push`、未进入实现阶段。
- [x] 首轮 `Not logged in` 阻塞按项目排障记录定位为「会话内 spawn 子进程被宿主 `CLAUDECODE`/`CLAUDE_CODE_*` 变量污染」，修正子进程环境后重跑通过；漏查教训已写入结论文档第 8 节。

## Definition of Done (team quality bar)

- 结论文档使用中文、结构清晰、证据可追溯（命令 + 输出片段 + 判定）。
- 临时目录脚本可复现：他人按文档命令可在自己的临时目录重跑并得到同结论。
- 仓库工作区除 Trellis 任务文件外保持干净（`git status` 复核）。
- 回退方案与 PRD 受影响章节逐项列明，可供用户决定是否重新设计。

## Out of Scope

- 不实现 `delegate_task` / `task_status` / `task_cancel` 工具的业务逻辑（仅验证工具面参数能否共存）。
- 不修改 `service/chat_service.go` 的 `buildChatArgs` 或任何业务代码。
- 不实现幂等表、父子会话、事件载荷 `requestId`、前端入口等 P1 功能。
- 不使用 `--tools` / `--allowedTools`（仓内零取证）。
- 不改动 `AiFunctionService`、不替换 `claude stream-json` 通道。
- 不主动 `git commit` / `git push`、不运行 `task.py start` 进入实现阶段。

## Decision (ADR-lite)

**Context**：用户要求验证 ACP P1 Q1 工具面三参数组合，且明确「回到 Go 侧」为第三问的判定口径；脚本须隔离在临时目录、不进业务代码。

**Decision**：选择 A——最小 Go 驱动（`os/exec` 复刻 `buildChatArgs` 参数）+ 最小 Python stdio MCP server，真实调用本机 claude 取证；结论文档写任务目录，脚本留系统临时目录。

**Consequences**：证据口径严格、无业务代码改动；代价是需要写一次性 Go/Python 脚本并承担真实模型调用耗时。

## Technical Notes

- 任务目录：`.trellis/tasks/12-09-acp-p1-spike/`。
- 输入 PRD：`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md`。
- 输入 research：`.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/research/p1-backend-tool-surface.md`。
- 仓内工具面先例：`service/ai_function.go:1683`；审批闭环先例：`service/chat_service.go:986-1020/1283-1311/1407-1412`；参数组装：`service/chat_service.go:945-962`。
- 历史实测：`.trellis/tasks/archive/2026-09/09-08-ai-batch2-config-form-mcp-stdio/research/mcp-stdio-config-format.md`、`.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md`。
- 本机 CLI：2.1.334；Windows 11 + Git Bash；Python 使用 `python`。
