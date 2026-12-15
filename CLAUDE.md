# CLAUDE.md

> **本文只放 Claude Code 专属内容**——改项目约定请改 `AGENTS.md`，不要往这里加。

**会话启动第一步：** 先读 @docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md

@AGENTS.md

---

## Claude Code 专属
### auto memory（第三层，不入库）

`AGENTS.md` 第 7 段「该读哪份文件」定义了入库共享内容（约定、决策记录、参考、排障库、工作流、临时会话记忆）。本机 `~/.claude/projects/.../memory/` 在那些之外：每次会话自动加载，放**只对本机/本人成立**的东西——本机环境路径、个人偏好，以及入库共享文件都不收的个人进度（在做什么、本次改了什么、什么还没提交）。
换台机器仍成立 → 写入库；否则 → 写这里。
### setting
配置修改规则：若项目配置了 `.claude/settings.json`，禁止直接修改团队共享配置，个人配置写入 `.claude/settings.local.json`。
### 不要再用 `@` 导入

`@` 在会话开始时全量载入，**不省 context**，与「按需读取」矛盾。全仓只保留**两类** `@`：
- **跨会话上下文**：`docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md`（记录待决事项与欠账，必须每次会话加载）
- **项目约定**：`AGENTS.md`（核心规则，必须驻留）
其余路径一律用反引号标注、需要时 Read。加新的 `@` 前先确认它真该一直驻留上下文。
