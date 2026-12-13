# ACP P2 验收缺陷修复（DEF-1~4）

## 1. 摘要

P2 阶段整体验收（`.trellis/tasks/12-13-acp-p2/acceptance.md`，2026-12-13）发现 4 项缺陷，本任务一次性修复并补齐可证伪断言：DEF-1 worktree exclude 定位改 common dir、DEF-2 前端子会话在途气泡不显示（先代码级定位再修）、DEF-3 审批弹窗禁遮罩/Esc 误关、DEF-4 删除父会话级联回收子会话进程。修复完成后由验收任务（`12-13-acp-p2`）按 acceptance.md 复验清单复验收口。

## 2. Goal

把验收登记的 4 项缺陷修复到可证伪：每项有明确根因、修复面、单测断言与 spec 回写；不改四项 P2 落地契约的既有语义（事件出口、二维判别、workState 五态、成本不变量零改动）。

## 3. 工作包与验收口径

### W1（DEF-1，后端）：`gitInfoExcludePath` linked worktree 分支定位改 common dir

- **根因**（验收实验钉住）：父会话自身为 linked worktree（`.git` 为文件）时，`service/chat_worktree.go:112` 按 gitdir 重定向把 exclude 写进私有 gitdir（`<主仓>.git/worktrees/<name>/info/exclude`），git 只读 common dir，忽略失效。
- **修复**：解析 `.git` 文件得 gitdir 后，检查 `<gitdir>/commondir` 文件（git 对 linked worktree 写入的 common 指针，相对路径以 gitdir 为基准）——存在则 common dir = 解析结果，exclude 定位 `<common>/info/exclude`；不存在（submodule：gitdir 即自身 common）回落现行为。普通仓（`.git` 目录）路径不变。
- **测试**：`TestDelegateWorktree_ParentIsLinkedWorktree` 断言②改断言 common dir 路径、断言③**翻转**（父 worktree `git status` 不含 `.worktree/`）；保留「未来 git 行为变化」注释语义按新事实改写。
- **spec 回写**：`docs/spec/ai-chat-service.md` §11 残余风险①改「已修复（2026-12-13，W1）」定性并更新行为描述。

### W2（DEF-2，前端）：子会话在途气泡真机不显示——先定位再修

- **现象**：真机两轮（委派 E2/E3，后端 spawn/公告/落盘/事件出口齐全）子会话在途气泡不显示、父会话定型记录无带来源标签的子消息；A7 E2E 全绿含子分组断言，与真机矛盾。
- **排查线索**：代码链已核对（后端 `chat_delegation.go:640-646` 公告+queued；前端 `aiChat.js` `taskForChatEvent` 登记 → `currentSessionChatTasks` → `AiChatPanel.vue:783` `displayMessages` 分桶）无静态发现。真机环境差异点：Wails runtime 事件通道 vs E2E mock；真机用户操作序列含「父轮被会话停止取消过」；`restoreChatTaskState` 恢复链。
- **排查路径**：单测复现全链（jsdom：模拟 subagent 公告 → queued/started/output 事件序列 → 断言分桶渲染），重点验证 ① 子轮 taskId 与事件载荷匹配 ② `requestId` 注入后判别分支 ③ 公告先行的 store 副作用 ④ 父轮取消后残留态对登记的影响。定位出根因则修复 + 断言；代码面定位不出则登记「需真机 DevTools」并回报，不盲修。

### W3（DEF-3，前端）：审批弹窗禁误关

- **根因**：`frontend/src/components/AiChatPanel.vue:1606` `ElMessageBox.confirm` 未配 `closeOnClickModal`，EP confirm 默认点遮罩关闭 → catch 分支静默发 deny。
- **修复**：审批弹窗补 `closeOnClickModal: false` 与 `closeOnPressEscape: false`（审批必须显式点「允许/拒绝」，Esc/遮罩误触不应产生拒绝应答）。参照 `docs/spec/confirm-dialog.md`（EP 2.14 弹窗驻留形态）。
- **测试**：组件单测断言弹窗配置（遮罩/Esc 关闭被禁用、点关闭仍走 deny 显式按钮语义）。

### W4（DEF-4，后端）：`DeleteChatSession` 级联回收子会话进程与 worktree

- **根因**：`service/chat_service.go:711-717` 仅 kill 父进程；子会话进程成孤儿，worktree 滞留最长 10 分钟、占进程槽位。
- **修复**：摘索引后在 `s.mu` 内沿 `subagents` 投影收集以被删会话为祖先的子会话 id 闭包（与 `clearSubagentProjectionLocked` 同源闭包语义），出锁后逐个 `killSession(子rt, "父会话删除级联")`——Kill 后 pump `sessionProcessExit` 自动走 `removeChatWorktree` 回收 worktree（闭环复用既有回收链，不新写回收分支）。锁序镜像现实现（收集锁内、kill 锁外）。
- **测试**：新单测——父 + 在途子（fake 进程工厂 + 临时仓 worktree），删除父 → 子进程被 Kill、子 worktree 被回收、子轮次失败收尾、事件序列符合既有终态契约。
- **spec 回写**：`docs/spec/ai-chat-service.md` §10（或 §11 Q1 段）删除级联语义补「父会话删除级联 kill 直接与间接子会话进程并回收 worktree」。

### W5（DEF-5，后端 + 跨层）：子会话定型消息聚合进父会话可见面

- **根因**（W2 排查发现的结构性缺失，非前端缺陷）：子轮 user/assistant 消息经 `appendMessages(rt.chatSessionID)` 落盘到子会话自己的消息文件 `messages/<childId>.json`（`chat_service.go:1830/2219`），父会话消息文件永远无子消息；`model.ChatMessage`（`model/chat_session.go:55-60`）无来源字段；前端 `handleChatTaskDone` 的本地补挂（`aiChat.js:561-572`）是运行时临时态，任何会话重载即冲掉。
- **修复**（读取面聚合，落盘单一真相源不变）：
  - `model.ChatMessage` 新增 `SessionID string json:"sessionId,omitempty"`（基础 string，非具名类型；omitempty 保持旧消息形态兼容，向后兼容）。
  - `GetChatSession(父)` 读取面聚合：读父消息文件后，按 `subagents` 投影找出以该会话为父（或祖先，沿闭包）的子会话，读子消息文件，子消息填 `SessionID=子id` 后按完成顺序追加平铺；投影清理（删除会话）后自然消失。落盘面零改动（子消息仍只落子文件，无双真相源）。
  - 前端 `wailsjs/models.ts` 手同步 `sessionId?: string`（关键规则：model 导出 struct 字段变更须手动同步三处；App.js/App.d.ts 无签名变更不动）。渲染来源标签逻辑已有（`msg.sessionId !== selectedChatSessionId` → `.chat-subagent-tag`），聚合后自动生效。
  - 聚合性能：子消息文件按需读取（仅父会话详情加载时），不做缓存。
- **测试**：后端 `GetChatSession` 聚合断言——子消息带 `sessionId`、按完成顺序平铺、无子会话时形态与旧版完全一致（omitempty 兼容）、投影清理后不再出现；前端 store 单测断言 done 重载后定型子消息带来源标签。

### W6（DEF-3 扩展，前端）：审批弹窗按会话隔离

- **需求**（用户指定）：a 会话的审批弹窗不得阻塞切到 b 会话正常交互（当前 ElMessageBox 全局模态遮罩全屏）。
- **修复**：审批队列按会话调度——`processApprovalQueue` 只弹 `req.chatSessionId === selectedChatSessionId` 的队首请求（非当前会话的留队列不弹不丢）；切走时展示中弹窗经 `ElMessageBox.close()` 收起（reject `'close'` 与用户点拒绝的 `'cancel'` 分流：`'close'` 且收起标志 → 不发任何应答、req 回队列头部；`'cancel'` → 照旧 deny）；`watch(selectedChatSessionId)` 切回时重弹。收起不是取消：不发 chat-approval 应答；`onApprovalCancelled` 撤队列逻辑不变。EP 2.14 实例驻留形态参照 `docs/spec/confirm-dialog.md` 守卫。
- **测试**：非当前会话队首不弹；展示中切走 → close 被调、`RespondChatApprovalForSession` 未被调（不发 deny）、req 回队列；切回重弹；显式拒绝仍发 deny；W3 断言不回退。

## 4. 硬边界

- 四项 P2 落地契约零改动：`emitChatTaskEvent` 单点、`requestId`+`eventSeq` 二维判别、`workState` 五态、`stopReason` 仅 idle、成本不变量、`server/ws.go`、`AiFunctionService`、`applySink` 现状。
- 错误码不新增（四项修复均不需要新码）。
- `model/` 导出 struct / App 方法签名 / `wailsjs` 生成面零改动。
- 修复后门禁不回退：后端四层 + 前端四指标 ≥ 既有基线。
- 测试纪律：`t.TempDir()`、`util/testutil` 复用、零 sleep/固定端口/mtime 时序。

## 5. Acceptance Criteria

- [x] W1：exclude 写 common dir（`chatGitCommonDir` commondir 指针解析，submodule 回落兼容），父 worktree `git status` 零 `.worktree/` 噪音，测试断言翻转通过，spec §11 残余风险①改「已修复」。
- [x] W2：代码面四环节排查（监听链/载荷/残留态/jsdom 全序列复现）零缺陷，差异收窄至 Wails 真机通道层——登记需真机 DevTools 定位（观测点清单在 acceptance.md），复现单测落盘；定型面结构性根因拆为 W5 修复。
- [x] W3：审批弹窗遮罩/Esc 误关被禁（仅审批一处，删除类确认框不动），显式按钮应答语义不变，组件单测断言在册。
- [x] W4：删除父会话级联 kill 闭包子进程（`collectSubagentDescendantRuntimesLocked`）并经 pump 既有链回收 worktree，新单测 `-count=3` 稳定，spec §10 删除级联语义补齐。
- [x] W5：子会话定型消息经 `GetChatSession` 读取面聚合进父会话（`ChatMessage.SessionID` omitempty 兼容、Timestamp 完成序、旧形态逐字段一致），`models.ts` 同步，前后端断言在册，spec §2/§11 回写。
- [x] W6：审批弹窗按会话调度（归属经 `subagentSessions` 投影映射、非当前会话队首滞留不跳队、切走收起 `'close'` 分流零应答、切回重弹），组件单测在册。
- [x] 门禁全绿：`go vet` + `go test ./... -count=1`（service 276s）+ `coverage-check.sh`（model 92.8 / server 90.3 / service 82.3 / util 61.0）+ `npm test`（3243 例）+ `test:coverage`（87.86/81.64/85.93/90.49）+ 全量 E2E 188 例；trellis-check 七项核查通过（2 处小问题自修：acceptance.md 复验清单回写、spec mock 转义）。
- [x] 修复结果回写 `12-13-acp-p2/acceptance.md` 复验清单（真机复验项 B②③④⑤ 与 DEF-2 DevTools 定位标注待用户复验）。
- [x] 全程不 commit / push / 归档（由用户决定）。

登记未修（非本任务范围，check 核查发现）：① 子会话消息文件磁盘孤儿（删除父会话后子文件无索引永不清理，既有行为）；② 其他会话滞留审批无 UI 提示（W6 范围决策，后端 settle 链保证有界）；③ 孙代委派生产路径疑点（`delegateTaskInternal:458` 经索引取父 cwd 而子会话不落索引，待核实，已登记 acceptance.md）。

## 6. Out of Scope

- 不动 P2 四项落地契约语义与既有测试口径（W1 测试断言翻转除外，属缺陷修正）。
- 不做真机复验（修复落地后由验收任务/用户按 acceptance.md 复验清单执行）。
- 不新增功能、不扩大契约面、不新增错误码。

## 7. Technical Notes

- 根因与复验清单真相源：`.trellis/tasks/12-13-acp-p2/acceptance.md` 缺陷登记节。
- 关键代码点：`service/chat_worktree.go:112`（W1）、`service/chat_service.go:683-723`（W4）、`frontend/src/components/AiChatPanel.vue:783/1565-1634`（W2/W3）、`frontend/src/store/aiChat.js:425-536`（W2）。
- git commondir 机制：linked worktree 的私有 gitdir 下有 `commondir` 文件（相对路径以 gitdir 为基准）；submodule 的 `.git` 文件指向主仓 `.git/modules/<name>`（自身即 common，无 commondir 文件）。
- 任务来源：验收任务 `12-13-acp-p2`（保持 in_progress，复验后收口）。
