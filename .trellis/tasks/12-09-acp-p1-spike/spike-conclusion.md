# ACP P1 工具面参数组合 Spike 验证结论

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | 验证范围与方法 |
| 3 | 环境与取证产物 |
| 4 | 三个必答问题的逐条结论 |
| 5 | 对 P1 PRD Q1 的影响判定 |
| 6 | 回退方案（prompt 围栏）与需重新设计的 PRD 章节 |
| 7 | 可复现脚本与命令 |
| 8 | 排障记录引用与本次漏查教训 |
| 9 | 未做的事 |
| 10 | 总结 |

## 1. 摘要

本 Spike 在隔离临时目录用最小 Go 驱动复刻 `buildChatArgs` 参数组合并追加 `--mcp-config`，启动真实 claude 长驻 `stream-json` 进程，挂载最小 Python stdio MCP server，三轮真实模型调用取证。**三个问题全部 PASS**：参数组合可启动并持续接收 stdin；`--permission-prompt-tool stdio` 的审批 `control_request` 与 MCP 工具调用在同一进程互不干扰；MCP 工具可被模型发起且 `tool_result` 回到 Go 驱动。P1 的 Q1 工具面前置门槛已通过，可进入实现阶段（须用户另行确认，本任务不自动进入）。

首轮曾因 `Not logged in` 阻塞，根因不是 token 无效，而是**从 Claude Code 会话内部 spawn claude 子进程时宿主注入的 `CLAUDECODE`/`CLAUDE_CODE_*` 环境变量污染**；项目排障库与历史研究已有记录，本次首轮漏查导致误判，按记录修正子进程环境后重跑即通过。详见第 8 节。

## 2. 验证范围与方法

- **范围**：只验证参数组合能否共存；不实现 `delegate_task` / `task_status` / `task_cancel` 业务逻辑，不修改任何业务代码。
- **方法**：Go 驱动以 `os/exec` 启动 claude，argv 严格复刻 `service/chat_service.go:945-962` 的 `buildChatArgs` 形态并追加 `--mcp-config <内联 JSON>`；MCP server 以 Python 标准库实现 `initialize` / `tools/list` / `tools/call`；三轮用户消息分别用于「调用 MCP 工具」「简单回复验证 stdin」「Bash 写操作触发权限审批」。
- **子进程环境**：按排障记录剔除 `CLAUDECODE` / `CLAUDE_CODE_` 前缀的宿主变量，并显式注入 `~/.claude/settings.json` 的 `env` 段（凭据只进子进程环境，不打印不落盘）。
- **证据口径**：Q1 看 `system/init` 的 `mcp_servers` 与三轮独立 `result`；Q2 看 `control_request/can_use_tool` 与 `control_response` 闭环；Q3 看 MCP server 日志的 `tools/call`、stdout 的 `tool_use` / `tool_result` 以及 Go 驱动读到的 `result`。

## 3. 环境与取证产物

| 项目 | 值 |
|---|---|
| 本机 CLI | `2.1.334 (Claude Code)` |
| Go / Python | `go1.26.10 windows/amd64` / `Python 3.13.15` |
| 临时目录 | `C:\Users\liuyang\AppData\Local\Temp\acp-p1-spike` |
| 脚本 | `mcp_server.py`（最小 stdio MCP server）、`spike.go`（Go 驱动） |
| 证据文件 | `mcp.log`、`stdout.jsonl`、`summary.json`、`run_stdout.log`、`run_stderr.log` |
| 会话 ID | `f81dee48-cf25-4d28-a8d5-3b2ea564d7f5`（三轮共用） |
| 进程退出 | `exit_error: <nil>`（exit 0） |

## 4. 三个必答问题的逐条结论

| 编号 | 问题 | 判定 | 关键证据 | 判定说明 |
|---|---|---|---|---|
| Q1 | `buildChatArgs` 增加 `--mcp-config` 后，长驻 `stream-json` 进程能否正常启动并持续接收 stdin？ | **PASS** | `system/init` 的 `mcp_servers` 含 `{"name":"spike","status":"connected","source":"dynamic"}`；三轮用户消息产生 3 条独立 `result`，均 `subtype=success`、`is_error=false`，`session_id` 恒为 `f81dee48-cf25-4d28-a8d5-3b2ea564d7f5`；进程退出码 0 | 参数共存无启动错误，MCP server 成功挂载并完成工具发现，stdin 三轮持续接收成立。观察：本机加载多个全局 MCP server 与插件，启动到 `system/init` 超过 150 秒（Go 驱动阶段 1 等待窗口因此超时，但 init 事件随后被捕获且三轮 result 正常）；P1 若设置启动超时须按此实测留余量 |
| Q2 | `--permission-prompt-tool stdio` 与 `--mcp-config` 能否同时生效？（审批 `control_request` 与 MCP `tool_use` 是否互不干扰） | **PASS** | 同一进程收到 2 次 `control_request/can_use_tool`：① `tool_name=mcp__spike__spike_ping`（`request_id=12ce50f7-aeb8-43cd-b546-140c821fba8c`）；② `tool_name=Bash`（`request_id=6fd8689f-1094-471e-a674-1bf3a6f501d7`）；Go 驱动均返回 `control_response` allow + `updatedInput`，两轮均产出正常 `result` | 审批控制通道与 MCP 工具调用在同一长驻进程共存且互不干扰；MCP 工具自身也走 `can_use_tool` 审批，符合 P1「审批在会话上下文闭环」假设 |
| Q3 | MCP server 的工具调用能否被模型正确发起并回到 Go 侧？ | **PASS** | `mcp.log` 记录 `tools/call name=spike_ping arguments={"message":"hello-spike"}`；stdout 有 `tool_use name=mcp__spike__spike_ping`（`call_e333106c46224589a37af9bf`）与 `tool_result` 文本 `pong: hello-spike`；Go 驱动 `summary.json` 的 `mcp_tools_call_logged=true`、`pong_in_tool_result=true` | 模型正确发起标准 MCP `tool_use`，工具结果经 CLI 回到 Go 驱动 stdout，「回到 Go 侧」严格口径取证成立 |

**附观察**：模型先用 `ToolSearch` 查询 `mcp__spike__spike_ping` 再发起调用（CLI 默认按需加载 MCP 工具），不影响判定；`server/discover` 在本最小 server 未实现并返回 Method not found，未阻断后续 `initialize`/`tools/list`/`tools/call` 全流程。

## 5. 对 P1 PRD Q1 的影响判定

- 归档 PRD `.trellis/tasks/archive/2026-12/12-08-acp-p1-requestid/prd.md` 第 8 节把本 Spike 列为实现阶段前置门槛，第 9.1 节约定三者兼容即按 A 方案落地，不通过才回退。
- 本次三问全部 PASS，**Q1 工具面前置门槛通过**：`--mcp-config` 本地 stdio MCP server + 长驻 `stream-json` + `--permission-prompt-tool stdio` 三者兼容。
- 本结论仅解除前置门槛，不代表 P1 实现已完成；实现阶段启动、jsonl 整理与用户确认仍按 Trellis 流程另行进行。

## 6. 回退方案（prompt 围栏）与需重新设计的 PRD 章节

当前**不触发**回退（三问均 PASS），以下保留为后续变更或重跑失败时的备用路径。

**回退触发条件**：实现阶段出现工具面不可用的新证据（例如升级 CLI 后 Q2/Q3 失败），或用户决定不引入本地 MCP server 进程边界。

**回退方案要点**：不挂载 `--mcp-config`、不起本地 MCP server；在首条消息注入类似 `chatQuestionPreamble` 的委派围栏声明，模型输出约定格式的委派意图块，Go 侧在 `parseChatStreamLine` 的流解析点识别该围栏并触发委派。`requestId` 改为围栏 JSON 字段，幂等表触发点前移到文本解析回调。代价是工具调用非标准 `tool_use`，模型遵循度无保障，需增加「未遵循围栏」的降级路径。

**需重新设计的 PRD 章节**：

| 章节 | 当前设计 | 回退后需改动 |
|---|---|---|
| 第 9.1 节「工具面」 | `--mcp-config` 内联 stdio MCP server，标准 `tool_use` | 改为 prompt 围栏声明 + 文本解析；删除 MCP server 进程边界与 `--mcp-config` 挂载；`delegate_task` 入参校验改在围栏解析处 |
| 第 9.2 节「requestId 与幂等」 | `requestId` 落在新委派接口/工具入参 | 改为围栏 JSON 字段；幂等表触发点前移到解析回调；重试语义不变 |
| 第 9.10 节「测试策略」 | MCP 工具调用取证、事件恢复 | 改为围栏解析单测 + 模型不遵循围栏的降级路径测试；Q3 的「回到 Go 侧」判据改为 Go 驱动读到围栏块并触发委派 |
| 第 10 节「Decision（ADR-lite）」 | Q1 选 A 且 Spike 为前置门槛 | Q1 决策改为回退方案；Consequences 删除「新增本地 MCP server 进程」，新增「模型遵循度风险」与降级说明 |
| 第 12 节「Out of Scope」 | 「不使用 `--tools`/`--allowedTools`」等排除项 | 补充「不引入 MCP 工具面与本地 MCP server 进程」；保留其余排除项 |
| 第 9.9 节「跨层同步清单」 | model/App/wailsjs 触发，错误码三处同步 | 围栏路径不新增 MCP 相关错误码；其余同步判定不变，须逐项复核 |

> 上述为回退时需重新设计的章节清单，不是已定稿的新设计；真正切换须先由用户确认。

## 7. 可复现脚本与命令

| 文件 | 作用 |
|---|---|
| `C:\Users\liuyang\AppData\Local\Temp\acp-p1-spike\mcp_server.py` | 最小 stdio MCP server，暴露 `spike_ping`，所有请求写 `mcp.log` |
| `C:\Users\liuyang\AppData\Local\Temp\acp-p1-spike\spike.go` | Go 驱动：复刻 `buildChatArgs` + `--mcp-config`，三轮对话，自动应答审批；`cleanEnvironment()` 按排障记录剔除宿主变量并注入 settings env |

复现前置：

1. 本机安装 Go 1.26+、Python 3.13+ 与 claude CLI 2.1.334；
2. `~/.claude/settings.json` 的 `env` 段含可用凭据（`ANTHROPIC_AUTH_TOKEN` 或 `ANTHROPIC_API_KEY`）与网关地址；脚本自动注入，**不要手工把凭据写进仓库或脚本**；
3. 在 Git Bash 中执行：

```bash
cd "$TEMP/acp-p1-spike"
rm -f mcp.log stdout.jsonl summary.json run_stdout.log run_stderr.log
go run spike.go 2>run_stderr.log | tee run_stdout.log
```

判定输出见 `summary.json`：

| 字段 | 期望值 |
|---|---|
| `q1.init_mcp_servers` | 含 `{"name":"spike","status":"connected","source":"dynamic"}` |
| `q1.result_count` / `q1.all_results_success` | `3` / `true` |
| `q2.approval_count` / `q2.mcp_tool_use_and_approval_same_process` | `2` / `true` |
| `q3.mcp_tools_call_logged` / `q3.pong_in_tool_result` | `true` / `true` |
| `process.exit_error` | `<nil>` |

证据保留在临时目录；清理用 `rm -rf "$TEMP/acp-p1-spike"`（清理前请按需留存证据文件）。

## 8. 排障记录引用与本次漏查教训

本次首轮 Spike 曾三轮均返回 `Not logged in — Please run /login`，我一度误判为「本机 CLI 无有效认证凭据」并准备以环境阻塞结案。实际项目已有两处记录可直接定位：

| 记录 | 关键内容 |
|---|---|
| `docs/agent-resources/troubleshooting/claude-integration-test-env.md:20-24` | 用户级 settings.json `env` 段不会被 `exec.Command` 子进程自动继承；父进程有 `ANTHROPIC_BASE_URL` 无凭据仍会触发 Not logged in |
| `.trellis/tasks/archive/2026-10/10-22-agent-interactive-session/research/claude-cli-streaming-input.md:225` | **从 Claude Code 会话内部 spawn claude 子进程时，宿主注入的 `CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST`、`CLAUDECODE` 等变量使子 CLI 走「宿主管控认证」而报 Not logged in；需剔除 `CLAUDECODE*`/`CLAUDE_CODE_*` 前缀变量并显式注入认证 env** |

本次症状正是第二种：Spike 从当前 Claude Code 会话内的 Bash 工具启动 Go 驱动，继承了 `CLAUDECODE`、`CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST` 等宿主变量。我在首轮环境探查时打印过这些变量名，却没有按项目约定 `docs/agent-resources/index-troubleshooting.md` 先查排障库，导致误判。按记录修正子进程环境后，首次重跑即三问全 PASS。

**教训**：在本仓从 agent 会话内 spawn claude CLI 子进程前，必须先查 `docs/agent-resources/index-troubleshooting.md`；发现 `CLAUDECODE`/`CLAUDE_CODE_*` 宿主变量即按上述两处记录构造干净环境，不得把 `Not logged in` 直接判为凭据缺失。

## 9. 未做的事

- 未修改 `AiFunctionService`、`service/chat_service.go` 的 `buildChatArgs` 或任何业务代码。
- 未替换 `claude stream-json` 通道，未实现任何委派业务逻辑。
- 未执行 `git commit` / `git push`。
- 未运行 `task.py start`，任务仍处于 planning 状态，未进入实现阶段。
- 未把「首轮环境阻塞」误判写入最终结论（已按排障记录修正并重跑取证）。

## 10. 总结

本 Spike 证明 `--mcp-config` 本地 stdio MCP server 与长驻 `stream-json`、`--permission-prompt-tool stdio` **三者完全兼容**：MCP server 成功挂载并完成工具发现，三轮 stdin 消息持续接收，审批控制通道与 MCP 工具调用互不干扰，MCP 工具结果经 CLI 回到 Go 驱动。Q1 工具面前置门槛通过，可进入实现阶段（须用户确认）。首轮的 `Not logged in` 是会话内 spawn 子进程被宿主环境变量污染的已知问题，项目已有排障记录，本次因漏查而误判，已按记录修正并重跑。全程未触碰业务代码与 git 提交流程。
