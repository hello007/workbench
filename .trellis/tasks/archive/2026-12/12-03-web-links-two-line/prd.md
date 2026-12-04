# 网址卡片标签并入标题行改两行布局

## Goal

上一轮已把网址卡片压为两行主结构，但标签与备注共占第三行，有标签的条目仍为三行（实测 84px）。本轮把标签上移到标题行，使绝大多数条目稳定为两行；备注仅在非空时独占第三行。

## Requirements

- 第一行 `.link-head` 顺序：标题（`flex: 1 1 auto` + 单行截断）→ 标签（`flex-shrink: 0`）→ 已读/已归档/已固定标记 → 打开次数（右对齐）。
- 第二行 `.link-foot` 保持不变：网址（可压缩截断）+ 6 个图标操作按钮。
- 第三行改为备注专属：仅 `link.note` 非空时渲染，单行截断 + `title` 全文；标签不再参与该行。
- `.link-head` 增加 `overflow: hidden` 兜底，标签过多时不撑破卡片。
- 无标签无备注条目恒为两行；有标签无备注仍为两行；有备注为三行。
- 不改后端、左侧目录树、常用网址区、顶部标题栏。

## Acceptance Criteria

- [x] 有标签、无备注的条目为两行，高度约 64px
- [x] 标签渲染在 `.link-head` 内，位于标题之后
- [x] 备注非空时独占第三行，单行截断且 `title` 有全文
- [x] 标签存在但备注为空时无第三行
- [x] `.link-tag` / `.link-note` / `data-action` 选择器语义不变，单测 51 通过、E2E 16 通过

## Definition of Done

- 单测更新「无备注不渲染备注行」「标签在标题行」断言
- 前端全量单测通过；`web-link-cache.spec.js` E2E 通过

## Out of Scope (explicit)

- 标签数量上限与折叠（「+N」）
- 备注多行展示
- 后端与数据契约

## Technical Notes

- 组件：`frontend/src/components/WebLinkCachePanel.vue`（模板 132-196，样式 `.link-head` / `.link-meta` / `.link-tag` / `.link-note`）
- 上一轮任务：`.trellis/tasks/archive/2026-12/12-02-web-links-density`
