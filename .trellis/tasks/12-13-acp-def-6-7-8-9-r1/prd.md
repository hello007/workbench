# ACP 遗留缺陷清扫（DEF-6/7/8/9 + R1）

## 目录

| 章节 | 内容 |
|---|---|
| 1 | 摘要 |
| 2 | Goal |
| 3 | What I already know |
| 4 | 硬边界 |
| 5 | 收敛结论总表（Q1–Q3） |
| 6 | Requirements（四工作包） |
| 7 | Acceptance Criteria |
| 8 | 技术方案与跨层同步 |
| 9 | 测试矩阵 |
| 10 | Decision (ADR-lite) |
| 11 | Out of Scope |
| 12 | Technical Notes |

## 1. 摘要

清扫 ACP P2 验收与真机复验发现的 4 项登记缺陷 + 1 项待核实疑点，全部修复到可证伪：**DEF-6+R1 子会话落索引**（`ChatSession.ParentID` 字段，投影启动重建/孙代 cwd/删除级联清理一举修四）、**DEF-7** done 追加选中守卫（一行）、**DEF-8** 子会话来源定型卡只读降级、**DEF-9** restore 时后端重发未决审批事件（零契约面变更）。

## 2. Goal

恢复 P2 阶段完整质量态：重启后父会话历史子消息可见、孙代委派可用、审批等待期页面重开可恢复、历史卡片不可误点；全部带可证伪断言与 spec 同步。

## 3. What I already know

- 来源登记：`.trellis/tasks/archive/2026-12/12-13-acp-p2/acceptance.md`（缺陷登记 + 待办登记节）与 `docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md`「杂项欠账」区。
- 代码事实（已核）：
  - `model/chat_session.go:71-81` `ChatSession`：无父子字段；`Messages` 索引不落。
  - `service/chat_service.go:191-199` `chatApproval`（requestID/chatSessionID/sourceSessionID/turnID/toolName/input/description）；`:231` `approvals map[requestID→审批]`。
  - `service/chat_delegation.go:455-460`：父 cwd 经 `GetChatSession(chatSessionID)`（读索引）获取，注释自认「父会话查无时 cwd 留空」——R1 实锤（子会话不落索引 → 孙代 cwd 空 → `E_CHAT_WORKTREE_NOT_GIT_REPO`）。
  - `frontend/src/store/aiChat.js:289` `runChat(prompt)` 单参（本轮验收教训：直调四参传错位）。
  - Wails 类型约束：新字段基础 string、禁具名 string；model 字段变更须手动同步 `wailsjs` 三处（本轮仅 `models.ts`）。

## 4. 硬边界

| 硬边界 | 约束 |
|---|---|
| 不碰已归档任务 | `12-13-acp-p2`、`12-13-acp-p2-def-1-4` 及其余归档产物只读 |
| P2 契约面零破坏 | `emitChatTaskEvent` 单点、二维判别、workState 五态、`stopReason` 仅 idle、成本不变量、`server/ws.go`、`AiFunctionService`、`applySink` |
| 向后兼容 | 新字段 `omitempty`；旧 sessions.json 无键不受影响；消息文件格式零变更 |
| 测试纪律 | `t.TempDir()`/`util/testutil` 复用/零 sleep/零固定端口 |
| 完成流程 | 不 commit/push/归档（完成经用户确认后统一提交，归档走 finish-work） |

## 5. 收敛结论总表

| 编号 | 主题 | 收敛结论 |
|---|---|---|
| Q1 | DEF-6 方案 | **子会话落索引（一举修四）**：`ChatSession.ParentID`（omitempty）+ 委派 spawn 时子会话元数据落 sessions.json + loadIndex 沿 ParentID 重建 subagents 投影；顺带修 R1（孙代 cwd 经索引可得）与磁盘孤儿（删除父会话沿索引清理子条目+子消息文件）；前端会话列表过滤子会话（parentId 非空不入 UI 列表） |
| Q2 | DEF-9 方案 | **restore 时后端重发审批事件（零契约面变更）**：`ListChatActiveTasks` 后端实现顺带把该范围未决审批重发 `chat-approval:request` → 前端 approvalQueue 自然重建、弹窗走既有 W6 调度；前端 `onApprovalRequest` 加 requestId 去重一行 |
| Q3 | DEF-8 口径 | **仅子会话来源定型卡只读**：带 sessionId 的定型消息中 chat-question 卡片只读禁点+样式降级（已答 map 命中显已答选区，未命中显「子会话已结束」）；父会话卡片保持现状 |
| — | DEF-7 | 一行守卫直接修：追加块补 `result.chatSessionId === selectedChatSessionId` 前置 |
| — | R1 | 由 Q1 自带：子会话落索引后 `GetChatSession` 可得 cwd，零额外改动（补验证断言） |

## 6. Requirements（四工作包）

### P1（DEF-6 + R1）：子会话落索引

- `model/chat_session.go` `ChatSession` 加 `ParentID string json:"parentId,omitempty"`（基础 string）。
- `delegateTaskInternal` spawn 成功后：子会话条目落索引（`ID=childID`、`DirectoryID=父.DirectoryID`、`Title`（含子任务摘要，具体格式实现定）、`Cwd=worktree 路径`、`ParentID=父 id`、`CreatedAt/UpdatedAt`）；失败回滚路径同步摘条目。
- 启动加载（`loadIndex` 后或 ChatService 初始化）：沿 `ParentID` 重建 `subagents` 投影（visited 防环，幂等）。
- `ListChatSessions`（目录过滤）排除 `parentId` 非空项——子会话不入前端列表。
- 删除父会话：沿索引闭包级联摘子条目 + 删子消息文件（进程 kill 链 DEF-4 已有，此处补持久化条目与文件清理）。
- R1 验证断言：子会话内委派孙代 → cwd 正确解析、worktree 创建成功。

### P2（DEF-7）：done 追加守卫

- `aiChat.js` 追加块补 `result.chatSessionId === selectedChatSessionId.value` 前置，非当前会话直接丢弃。

### P3（DEF-8）：子会话来源定型卡只读

- 渲染门栏：带 `sessionId` 的定型消息中 `chat-question` 卡片只读禁点+样式降级（已答 map 命中显已答选区；未命中显「子会话已结束，不可再回答」类文案）。
- 父会话卡片（无 sessionId）零改动。
- `aiChat.js` 失真注释更正。

### P4（DEF-9）：restore 时重发未决审批事件

- `ListChatActiveTasks` 后端实现：返回前把该范围（空 id=全部）的未决审批逐条重发 `chat-approval:request`（经既有事件出口，载荷形态与首次注册一致）。
- 前端 `onApprovalRequest` 加 requestId 去重（已在队列/展示中则跳过）。
- 注释写明副作用语义（恢复专用方法）。

## 7. Acceptance Criteria

- [ ] P1：重启后（新建 ChatService 同 data 根）父会话 `GetChatSession` 含子定型消息（带 sessionId）；子会话不出现在列表；删除父会话后子条目+子消息文件消失；孙代委派 cwd 正确、worktree 创建成功。
- [ ] P2：后台完成的其他会话子回复不再挂错视图（守卫用例）。
- [ ] P3：带 sessionId 定型卡只读（点击零调用），父卡片行为不变（用例）。
- [ ] P4：restore 后审批弹窗重弹（后端重发 + 前端去重用例）；重复重发不产生重复弹窗。
- [ ] 门禁全绿：`go vet` + `go test ./...` + `coverage-check.sh` 四层 + `npm test` + `test:coverage` 四指标 + `npm run e2e`。
- [ ] spec 同步：`ai-chat-service.md` §2（子会话落索引）/§10（删除级联清理补文件）/§11（聚合边界更新）；temp-memory 欠账对应条目清除。
- [ ] 提交与归档经用户确认。

## 8. 技术方案与跨层同步

| 同步项 | 判定 |
|---|---|
| `model.ChatSession.ParentID` | **触发**——`models.ts` 手同步（`parentId?: string`）；App.js/App.d.ts 零签名变更不动 |
| 新 App 方法/RPC | **不触发**（P4 走 ListChatActiveTasks 副作用，零新方法；`RPCHiddenMethods` 不动） |
| 事件前缀/载荷 | 不触发（重发用既有 `chat-approval:request` 形态） |
| `applySink`/`server/ws.go` | 不触发 |
| 错误码 | 不触发 |

## 9. 测试矩阵（摘要）

| 包 | 断言点 |
|---|---|
| P1 | 子会话条目落盘含 parentId；重启重建投影（新 ChatService 同 data 根）；列表过滤；删除级联清条目+文件；孙代 cwd/worktree；失败回滚摘条目 |
| P2 | 非选中会话子回复不挂错（守卫用例） |
| P3 | 子来源定型卡只读零调用；父卡片可点回归 |
| P4 | restore 重发审批事件（载荷/顺序）；前端去重；requires_action 轮恢复可应答 |

## 10. Decision (ADR-lite)

- **Context**：P0「运行时态不落盘」契约针对调度态（投影/幂等表/DAG）；但子会话消息文件已持久化，缺的只是父子关系索引；R1 与磁盘孤儿同源于「子会话不落索引」。
- **Decision**：子会话落索引（ParentID 字段）为 DEF-6/R1/孤儿三问题的共同根修复；DEF-9 用 restore 副作用重发（零契约面）；DEF-8 精确限定子来源定型卡。
- **Consequences**：sessions.json 体积小幅增长（子条目）；会话列表/删除/统计路径需过滤核对；「运行时态不落盘」契约需在 spec 修订表述（调度态仍内存，会话元数据落盘属既有语义）。

## 11. Out of Scope

- R2（滞留审批跨会话 UI 提示）、W3 防误关人工目视项（复验遗留，独立处理）。
- P1 之外的调度态持久化（幂等表/DAG 注册表仍内存，属既有契约）。
- 不碰已归档任务；不改事件出口/通道/错误码。

## 12. Technical Notes

- 输入材料：`archive/2026-12/12-13-acp-p2/acceptance.md`、`TEMP-MEM-activeContext.md`、`docs/spec/ai-chat-service.md` §2/§10/§11。
- 关键文件：`service/chat_service.go`（loadIndex 重建/审批重发/GetChatSession 聚合与删除链）、`service/chat_delegation.go`（子会话条目落盘 + R1 验证）、`model/chat_session.go`、`frontend/wailsjs/go/models.ts`、`frontend/src/store/aiChat.js`（DEF-7/8/9）、`frontend/src/components/AiChatPanel.vue`（DEF-8 渲染门栏）。
- 风险点：ListChatActiveTasks 副作用重发的重复弹窗（前端去重兜底）；子会话条目与会话统计/导入导出路径的兼容核对。
