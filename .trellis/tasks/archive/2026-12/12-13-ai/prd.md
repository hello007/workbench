# 优化 AI 功能卡片布局密度

## Goal

首页 AI 功能面板左侧卡片当前单张约 271×118px，可见卡片数量偏少。压缩卡片高度、重排卡片内信息，使同高度侧栏左侧可展示更多功能卡片，同时不丢关键信息。

## What I already know

* 唯一改动文件：`frontend/src/components/AiFunctionPanel.vue`（模板 56-87 行，样式 1056-1147 行）。
* 现卡片结构：标题行（34px 图标 + 名称 + 频次角标 + 置顶星标）→ 描述（两行截断，左缩进 44px）→ 独立操作行（「转到 AI 对话运行」文字按钮右对齐）。
* 侧栏宽度 292px，卡片宽度受限于此；高度主要由图标块、两行描述、独立操作行三段叠加。
* 消费面约束：`data-action="goto-ai-chat"` 被单测与 `frontend/e2e/ai-function.spec.js` 依赖；`.ai-card`、`.ai-card-desc`、`.ai-card-pinned`、`.ai-card-count` 被测试引用，类名不可改。
* 现测试：`frontend/src/components/__tests__/AiFunctionPanel.spec.js`（第 644 行断言 desc 的 title 属性，第 760 行断言 goto-ai-chat 按钮）。

## Requirements (evolving)

* 降低单卡高度，提升首屏可见卡片数量。
* 保留：名称、图标、置顶星标、频次角标、描述（可截断）、「转到 AI 对话运行」入口。
* 保留全部既有类名与 `data-action` 锚点，保证单测/E2E 不失效。

## Acceptance Criteria (evolving)

* [ ] 单卡高度从 118px 降至目标值（待定方案）。
* [ ] 「转到 AI 对话运行」仍可点击，且不触发整卡 `openFunctionTab`（冒泡阻断保持）。
* [ ] 描述全文仍可经 `title` 悬浮查看。
* [ ] `AiFunctionPanel.spec.js` 与 `e2e/ai-function.spec.js` 全部通过。

## Definition of Done

* 单测更新（如布局结构变化导致断言需调整）。
* `npm test` 与 `npm run build` 通过。
* 涉及视觉规范时对照 `docs/spec/frontend-visual-conventions.md`。

## Out of Scope

* 不改后端 AI 功能数据结构、不改筛选/排序逻辑。
* 不改右侧主区与标题栏布局。
* 不改卡片交互语义（点击打开功能 Tab）。

## Decision (ADR-lite)

**Context**：侧栏固定 292px，卡片高度由图标块（34px）、两行描述、独立操作行叠加而成。
**Decision**：采纳方案 A——图标块 34→26px，描述两行→单行截断，「转到对话」（title 保留「转到 AI 对话运行」）移入标题行右侧、悬停或键盘聚焦时显现；卡片 padding 10/12→8/10，卡片间距 8→6。单卡约 118→62px。
**Consequences**：首屏可见卡片数约翻倍；操作入口非常态可见，需悬停发现（桌面应用可接受）；卡片类名与 `data-action` 锚点全部保留，单测/E2E 不受影响。

## Technical Notes

* 布局候选方案应向用户确认：单行描述、操作入口位置、图标尺寸。
* 悬停显现靠 `.ai-card:hover .ai-card-actions` 与 `.ai-card:focus-within`，键盘 Tab 可达。
