# 设计：deps-upgrade-batch3 四 major 收尾（vue-router5/js-yaml5/markdown-it15/docx-preview0.4）

> 任务：2026-10-21-deps-upgrade-batch3-major-vue-router5-js-yaml5-markdown-it15-docx-preview0-4 ｜ 状态：designing ｜ 确认命令：`/aof-approve design`（确认后解锁实现计划编制）

<!-- 必须显式引用 PRD 的核心结论（任务 id + 关键 FR 编号），范围与 PRD 保持一致。 -->

## 1. 范围边界

<!-- 本设计覆盖哪些需求（引用 PRD FR 编号），明确排除哪些。 -->

## 2. 接口与数据契约

<!-- 模块/服务间接口、数据结构、文件格式定义。 -->

## 3. 关键技术取舍

<!-- 每个取舍给出：候选方案、选择、理由。 -->

## 4. 外部依赖

<!-- 依赖的库、服务、环境及版本约束。 -->

## 5. 兼容与迁移

<!-- 接口兼容策略、存量数据/配置迁移方案、灰度开关与回退条件。 -->

## 6. 回滚方案

<!-- 设计层面出问题时如何回退：开关、兼容策略、数据回滚。 -->

## 7. 测试策略

<!-- 单元/集成/端到端测试的分层安排与重点用例。 -->

### 7.1 确定性验证清单

<!-- 必填。本表是 task.json 的 verification.checks 唯一声明源：确认 implement 前由 agent 按本表逐条 checks add 注册（脚本不自动解析本表）。
     无测试框架的仓库写一行 `| — | — | 仅语义验收 | 否 |` 并在下方说明原因，随后执行
     python .aof/scripts/task.py checks mode semantic-only --reason "<原因>" 显式降级，不得留空。
     未声明 checks 且未显式降级时，`task.py approve implement` 会直接拒绝进入 implementing（脚本硬校验）。
     确认与送检时点脚本另复核本表声明与已注册检查项的 id 集合一致性，不一致时输出 stderr 告警（仅提示不阻断）。
     检查命令编写期自证（docs-derived-list-assertion.md 规则 7～10、process-negative-assertion-scope.md 规则 7～8）：
     每条命令须编写期实跑，核对 exit 码与命中内容后再定稿；引用数据文件字段前先核字段存在；
     断言对送检时点成立（history 留痕、tasks/** 递归）；中文判据以 \uXXXX 转义或 ASCII 结构化判据书写（cmd.exe/cp936 编码安全）。 -->

| 检查项 | 命令 | 预期 | 是否强制 |
| --- | --- | --- | --- |
| <id> | `<可执行命令>` | exit=0 | 是 |
