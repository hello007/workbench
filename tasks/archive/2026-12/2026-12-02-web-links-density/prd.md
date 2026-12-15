# 网址面板卡片信息密度优化

## Goal

网址缓存面板列表卡片整卡高度约 129px（上下 16px 内边距 + 四行内容：标题行 / 网址行 / 路径标签备注行 / 6 个文字按钮行），一屏可见条目偏少。改为紧凑两行结构（标签/备注存在时按需占第三行），无元信息条目高度降到约 58px，一屏可见条目接近翻倍，同时移除卡片内冗余的目录路径展示。

## Requirements

- **卡片改为两行主结构**：第一行标题 + 状态标记（已读/已归档/已固定）+ 打开次数；第二行网址 + 右侧 6 个图标操作按钮。
- **移除卡片内路径展示**（`.link-path`）：目录归属已由左侧目录树承载，卡片内路径冗余。
- **操作按钮图标化常显**：打开 / 编辑 / 标为已读（或标为未读）/ 归档（或取消归档）/ 固定（或取消固定）/ 删除，使用 Element Plus 图标，`aria-label` 与 `title` 携带中文动作名，`data-action` 属性保持不变。
- **标签与备注按需第三行**：仅当该条目有标签或备注时渲染；单行截断，`title` 提供完整文本；无标签无备注的条目保持两行。
- **单行截断策略**：标题、网址、备注均单行 `ellipsis`，完整内容经 `title` 提示，禁止长文本撑高卡片。
- **内边距与间距收紧**：卡片 `padding` 由 16px 降为 8px 12px，`margin-bottom` 由 8px 降为 6px，行高按 12px/14px 字号收紧。
- **压缩顶部标题栏**：`panel-header` 上下内边距由 16px 降为 8px（高度约 58px → 42px），标题与操作按钮字号不变；搜索框与按钮沿用 `size="small"`。
- **不动常用网址区**：`favorite-section` 本次保持不变。
- **不动后端与数据契约**：纯前端模板/样式调整。

## Acceptance Criteria

- [x] 无标签无备注条目卡片高度 ≤ 64px；有标签或备注条目 ≤ 88px（CSS 计算两行约 62px、三行约 82px；1280 宽窗口像素级实测待人工复核）
- [x] 标题、网址、状态标记、打开次数、标签、备注信息全部保留
- [x] 路径不再在卡片内渲染，目录归属仍可通过左侧目录树与选中态判断
- [x] 6 个操作按钮点击行为不变，`data-action` 选择器全部保留
- [x] 长标题 / 长网址 / 长备注 / 多标签不撑高单行，tooltip 可看全文
- [x] 窄窗口（< 900px）下网址可压缩，图标按钮不换行、不被裁切（代码层确认，无自动化视口用例）
- [x] 单测与 E2E 全绿（前端全量 3183 通过；`web-link-cache.spec.js` 16 通过；组件单测 51 通过）

## Definition of Done

- `WebLinkCachePanel.spec.js` 中 `.link-path` 断言移除或改为「路径不渲染」负断言，补充按需第三行与图标按钮可访问性断言
- `web-link-cache.spec.js` 中 `.link-path` 断言移除（改为目录树节点或目录徽标断言）
- `npm test` 与本机 E2E 相关用例通过
- 无硬编码颜色，沿用既有设计令牌

## Decision (ADR-lite)

**Context**：卡片四行 + 6 个文字按钮导致单条约 129px，浏览效率低。

**Decision**：
1. 紧凑两行卡片（用户选定）；
2. 移除卡片内路径（用户指定，目录树已承载）；
3. 操作按钮图标常显（用户选定，平衡密度与可发现性）；
4. 标签/备注按需第三行（用户选定，信息不丢失）；
5. 常用网址区不动（用户选定，控制范围）。

**Consequences**：图标按钮依赖 tooltip 传达动作语义，需保证 `aria-label` 完整；E2E 中依赖按钮文本的断言需改；无备注条目视觉高度更依赖标题/网址截断策略，超长内容必须走 tooltip。

## Out of Scope (explicit)

- 左侧目录树改造
- 顶部 `panel-header` 与 `favorite-section` 改造
- 后端 / 数据契约变更
- 卡片整体点击打开（仅保留「打开」图标按钮）
- 密度切换开关

## Technical Notes

- 组件：`frontend/src/components/WebLinkCachePanel.vue`（模板 132-159，样式 1151-1258）
- 单测：`frontend/src/components/__tests__/WebLinkCachePanel.spec.js:208-219`（断言 `.link-path` / `.link-note` / `.link-tag` / `.link-open-count`）
- E2E：`frontend/e2e/web-link-cache.spec.js:98`、`:228`（断言 `.link-path` 文本）
- 设计令牌：`--spacing-xs:4px / sm:8px / md:16px / radius-sm:4px / md:8px`
- 图标来源：`@element-plus/icons-vue`（组件已引入 Link / Plus / Upload，沿用同来源）
- 规范：`docs/spec/frontend-visual-conventions.md`、`docs/spec/design-tokens.md`
