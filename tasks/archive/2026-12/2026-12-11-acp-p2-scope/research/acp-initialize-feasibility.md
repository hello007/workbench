# ACP `initialize` 握手可行性调研（P2 Q2）

## 摘要

结论：在现有代码、依赖与六条硬边界下，无法直接实现「通过 ACP `initialize` 握手取得能力」。仓内只有方向相反的本地 MCP server `initialize`（Claude CLI 调 WorkBench），没有 ACP agent 协议客户端。P2 Q2 按推荐方案调整为「能力字段契约收口」，真正握手标为延后/条件触发。

## 1. 证据

| 主题 | 结论 | 关键位置 |
|---|---|---|
| 静态能力单点 | `DiscoverChatClis` 按白名单 `exec.LookPath` + shim 解析，能力由 `chatCliCapabilitiesFor` 静态 switch 得出；纯只读，不启进程 | `service/chat_cli_discovery.go:10-11,26-39,41-73` |
| 能力结构 | `ChatCliInfo.capabilities` / `ChatCliCapabilities{subagents,cancel,resume}` 全 bool；注释明确「ACP 风格本地投影」「P0 不接 ACP JSON-RPC」「subagents 表达本仓已接入语义」 | `model/chat_session.go:193-212` |
| 唯一 `initialize` 实现 | stdio MCP JSON-RPC server，方向为 Claude CLI 作为 client 调 WorkBench；返回 `tools`/`serverInfo`，无法映射 `subagents/cancel/resume` | `service/chat_mcp_bridge.go:1,5-13,28,108-115`；`main.go:42-51`；`service/chat_delegation.go:13,54,193-206` |
| 执行通道 | `buildChatArgs` 固定 `claude -p --input-format stream-json --output-format stream-json ...`；stdin 为 stream-json/control 消息，无 JSON-RPC 握手帧 | `service/chat_service.go:1008-1066,1075-1124,1610,1799` |
| 依赖 | `go.mod` 无 ACP/MCP/JSON-RPC SDK；`Mcp-Session-Id` 仅出现在 vendored Playwright | `go.mod:7-19`；`frontend/node_modules/playwright-core/...` |
| 前端消费 | store 保存候选快照但生产代码未按能力做 UI gating；委派按钮无条件展示；降级口径由测试固化 | `frontend/src/store/aiChat.js:746-759`；`frontend/src/components/AiChatPanel.vue:128-136,328-338,562-575`；`frontend/src/store/__tests__/aiChat.spec.js:826-842`；`frontend/wailsjs/go/models.ts:2341-2370` |
| 调研材料 | 既有调研已把 `initialize` 能力协商列为缺口 | `.trellis/tasks/archive/2026-12/12-07-acp-aichat-research/research/acp-mult-agent-orchestration-research.md:212,233` |

## 2. 可行性判定

- 若保持 `DiscoverChatClis` 只读语义与六条硬边界：不可实现真正 ACP 握手。需新增发现侧协议客户端（JSON-RPC 帧、`protocolVersion` 协商、capabilities 映射、stdio/HTTP 传输、超时、进程清理），属新增传输/协议客户端，且现有 MCP bridge 的 `initialize` 无法复用。
- 强行实现的风险：发现接口引入子进程挂起/超时/孤儿进程；面板挂载延迟；能力语义漂移（仓库 `subagents` 表示「本仓已接入」而非 CLI 原生能力）；前端不做 gating 时契约与行为不一致。

## 3. 推荐替代方案（用户已确认「按推荐」）

保留 `chatCliCapabilitiesFor` 作为能力来源唯一单点，做字段契约收口而非握手：

1. 明确 `{subagents,cancel,resume}` 全 bool、`omitempty`、未知 CLI / 字段缺省恒 false。
2. 明确能力语义是「本仓已接入」而非 CLI 原生能力。
3. 补齐后端静态标注与前端缺字段降级的可证伪测试。
4. 更新 `docs/spec/ai-chat-service.md:173,254`，把 ACP 握手标为延后/条件触发，避免规范承诺与实现不一致。
5. 不新增 App 方法、不新增字段、不新增事件、不改 `models.ts` 结构、`server/ws.go` 与 `AiFunctionService` 零改动。

## 4. 影响 PRD 的口径调整

- Q2 原验收口径「握手成功覆盖静态值」无法在现有依赖下给出可证伪证据，调整为「静态标注单一来源、缺省 false、字段语义显式、前后端测试可证伪」。
- 真正 ACP `initialize` 握手升级列入延后项，条件触发：后续允许引入发现侧协议客户端并重新审议「不引入新传输」边界后再启动。
