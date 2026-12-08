# ACP 多 Agent 编排对 WorkBench AI 对话功能增强调研

## Goal

基于已下载的一手资料，系统梳理 ACP v1 子会话语义、t3code 的跨 Agent 委派机制、Orca 的多 Agent 编排机制，并映射到 WorkBench 现有 `ChatService` / `AiChatPanel` / `AiFunctionService`，形成可执行的 P0/P1/P2 迁移建议与风险登记，为后续 P0 契约设计任务提供依据。

## What I already know

- 用户已确认调研中的「ACP」指 Zed 的 Agent Client Protocol（`agentclientprotocol.com`）。
- 用户已确认 SDK 调研范围：t3code/Orca 内部编排包为主要借鉴对象；第三方 ACP SDK 只做能力盘点与选型评估，不直接引入依赖。
- 用户已确认「AI 对话」边界：以 `ChatService` 为主，`AiFunctionService` 为可选下游执行面。
- 用户已确认增强目标：两者都要，分阶段推进——先 P1 对话内委派/编排思路，再 P0/P1 的多 provider 接入；本轮只出报告，不直接做 PoC。
- 用户指定下载目录：`D:/workspace/workspace_ai/github/loop/`。
- 两个未完整下载的大压缩包已删除；报告不依赖它们。
- ACP 官方规范仓库已完整克隆：`D:/workspace/workspace_ai/github/loop/agent-client-protocol/`（commit `6ef7ceb`，2026-12-07）。
- t3code 关键一手资料：`D:/workspace/workspace_ai/github/loop/_refs/t3code-v0.1.11/`。
- Orca 关键一手资料：`D:/workspace/workspace_ai/github/loop/_refs/orca-main/`。
- 本仓 AI 对话契约文档：`docs/spec/ai-chat-service.md`；当前 `ChatService` 已是持续会话进程模型，具备常驻进程、FIFO 插话、工具审批、中断/取消、多会话并行、断线恢复等能力。

## Assumptions (temporary)

- 报告输出语言为简体中文。
- 报告只写入当前 Trellis 任务的 `research/` 目录，不改业务代码。
- 报告中的「可借鉴点」按 P0（低风险契约化）、P1（委派与幂等）、P2（worktree 隔离与多 provider）分层。
- 本任务只创建报告，不执行 `git commit` / `git push`。

## Open Questions

无。前置 5 个澄清问题已在对话中按推荐答案逐项确认。

## Requirements

- 输出正式调研报告，文件名为 `research/acp-mult-agent-orchestration-research.md`。
- 报告必须包含：目录、摘要、调研范围与信息源、ACP v1 子会话语义、t3code 委派机制、Orca 编排机制、WorkBench `ChatService` 能力映射矩阵、P0/P1/P2 迁移建议、风险登记、总结。
- 报告必须明确承接上一轮结论的修正点：ACP v1 已有 `subagents` 标准化语义；t3code 与 Orca 的 LICENSE 均为 MIT。
- 报告必须区分「可直接借鉴」「需改造借鉴」「明确不迁移」三类。
- 报告必须记录本仓同步约束：跨层契约、事件面、错误码、浏览器通道、质量门禁、Trellis 流程。
- 流程类内容按用户全局规范生成 Excalidraw 图；在本任务中落为三张 Excalidraw 源文件的生成说明与 JSON 文件：ACP 父子会话时序、t3code `delegate_task` 链路、WorkBench 迁移分层路线。
- 报告完成后，仅创建 B 任务（P0 子会话投影 + 能力协商设计），不启动 B、不写 B 的 PRD。

## Acceptance Criteria

- [ ] `research/acp-mult-agent-orchestration-research.md` 存在且为简体中文。
- [ ] 报告含目录、摘要、总结。
- [ ] 报告含数据类表格：能力映射矩阵、P0/P1/P2 迁移建议、风险登记、信息源清单。
- [ ] 报告含三张流程图的 Excalidraw 源文件或明确生成说明。
- [ ] 报告不引用已删除的不完整压缩包作为资料来源。
- [ ] B 任务已创建且状态为 planning。
- [ ] 本任务未执行 `git commit` / `git push`。
- [ ] 业务代码零改动。

## Definition of Done

- 调研报告完整落盘。
- Excalidraw 图源文件落盘或报告内给出可重建的完整 JSON。
- B 任务仅创建，不启动、不实现。
- 向用户报告文件路径、B 任务目录、未做的事（未 commit、未 push、未改业务代码）。

## Technical Approach

- 以已下载的一手资料为准，不重新抓取、不依赖外部未完成包。
- 从 ACP 规范 `docs/protocol/v1/` 提取 `subagents`、`initialization`、`tool-calls`、`elicitation`、`prompt-turn` 等关键语义。
- 从 t3code `v0.1.11` 提取 `orchestrator-mcp-server.md`、`orchestratorMcp.ts`、`OrchestratorMcpService.ts`、`ThreadManagementService.ts` 中的委派工具面、生命周期、幂等与权限策略。
- 从 Orca `main` 提取 `orchestration`/`orca-cli` skill 描述、README、LICENSE。
- 与本仓 `docs/spec/ai-chat-service.md`、`model/chat_session.go`、`service/chat_service.go` 的既有契约做映射。
- 报告完成后调用 `task.py create` 创建 B 任务。

## Decision (ADR-lite)

**Context**：用户要求「现在做 A，完了建 B 的任务，仅创建」。  
**Decision**：A 形成正式调研报告并落盘；B 仅创建任务目录，保持在 planning，不写 PRD、不 start。  
**Consequences**：调研成果可复用；后续 B 可独立进入 brainstorm，不会因提前启动而跳过需求澄清与 jsonl 整理。

## Out of Scope

- 不修改任何业务代码。
- 不执行 `git commit` / `git push`。
- 不下载或补齐已删除的两个大仓库源码包。
- 不实现 P0/P1/P2 任一方案。
- 不启动 B 任务，不写 B 的 PRD。

## Technical Notes

- ACP 规范仓库：`D:/workspace/workspace_ai/github/loop/agent-client-protocol/`
- ACP 关键文档：`docs/protocol/v1/subagents.mdx`、`initialization.mdx`、`tool-calls.mdx`、`elicitation.mdx`、`prompt-turn.mdx`、`overview.mdx`、`docs/libraries/community.mdx`
- t3code 关键资料：`D:/workspace/workspace_ai/github/loop/_refs/t3code-v0.1.11/`
- Orca 关键资料：`D:/workspace/workspace_ai/github/loop/_refs/orca-main/`
- 本仓关键契约：`docs/spec/ai-chat-service.md`、`model/chat_session.go`、`service/chat_service.go`、`docs/spec/cross-layer-contracts.md`
- 用户全局规范：文档简体中文；数据类内容用表格；流程类内容生成 Excalidraw 图；方案需目录、摘要、总结。
