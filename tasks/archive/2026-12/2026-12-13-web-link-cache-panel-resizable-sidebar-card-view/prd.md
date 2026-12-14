# PRD：网页地址缓存页优化——目录宽度可拖拽 + 卡片视图

> 状态：定稿（2026-12-13 用户确认两项待决点：宽度 localStorage 持久化；详情走 el-drawer 侧滑抽屉）

## 1. 背景与目标

「个人数据 → 网页地址缓存」面板（`frontend/src/components/WebLinkCachePanel.vue`）当前存在两处体验短板：

1. 左侧目录树固定 `width: 208px`，层级深的目录名展示不全且无法调整；
2. 右侧网址为纯行式列表，信息密度低，备注全文、目录路径、时间类元数据无入口查看。

目标：在零后端改动、零新增依赖前提下，补齐目录宽度拖拽与卡片式视图两个交互能力。

## 2. 需求一：左侧目录宽度可拖拽

### 2.1 现状

- `.folder-sidebar` 固定 `width: 208px; flex-shrink: 0`（`WebLinkCachePanel.vue` style 段）；
- 项目内先例：`Home.vue` `.resize-bar`（ns-resize 高度拖拽，mousedown → document mousemove/mouseup 模式），无第三方 splitter 依赖。

### 2.2 方案

| 项 | 决策 |
|---|---|
| 宽度承载 | `sidebarWidth = ref(208)`，`:style="{ width: sidebarWidth + 'px' }"` 绑定 `.folder-sidebar` |
| 拖拽条 | 目录树与右侧列表之间插入 4px 垂直条 `.folder-resize-bar`，`cursor: col-resize`，hover 高亮主色 |
| 拖拽逻辑 | mousedown 启动 → document mousemove 按 `clientX - 面板左边界` 计算宽 → mouseup 结束并摘除监听；拖拽期间 `user-select: none` 防选中文本 |
| 范围钳制 | 最小 160px（对齐现有 900px 断点宽度），最大 420px |
| 恢复默认 | 双击拖拽条回到 208px |
| 持久化 | `localStorage`（键 `webLink.sidebarWidth`），重启保留；有 AiFunctionPanel 先例。**已定稿** |
| 断点兜底 | `@media (max-width: 900px)` 维持 160px，CSS `min-width/max-width` 兜底拖拽值 |

### 2.3 验收

- 拖拽条可横向拖拽改变目录宽度，松手后保持；
- 160/420 双向钳制生效，双击恢复默认；
- 拖拽不误选目录树文本，不影响右侧列表交互。

## 3. 需求二：卡片式视图

### 3.1 视图切换

- 状态筛选条（未读/全部/归档）行右侧追加列表 ⇄ 卡片双 icon 切换按钮（`data-action="view-list"` / `data-action="view-card"`）；
- `viewMode = ref('list')`，默认列表视图，现状不动。

### 3.2 卡片网格与单卡信息

- 容器：`display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr))`，响应式多列；
- 单卡必要信息：标题（600 字重，单行省略）、URL（主色，单行省略）、标签、状态 flag（已读/归档/固定）、打开次数；
- 卡内 hover 浮出操作按钮行（打开/编辑/已读/归档/固定/删除），与行内列表同一套 `data-action`；
- 点击卡片主体打开详情（`@click` 单入口，禁 mousedown+click 双绑；卡内操作按钮 `@click.stop` 防冒泡误开详情）。

### 3.3 详情展示

**形式已定稿：`el-drawer` 侧滑抽屉**（2026-12-13 用户裁决）。关键行为约束：

- `append-to-body` + `@opened` 聚焦（无输入控件时聚焦「打开」或「关闭」按钮）；
- **点击遮罩（空白位置）自动关闭**：保持 `close-on-click-modal` 默认 true，显式写出防回归；
- 抽屉尺寸 `min(480px, 92vw)`，方向右侧。

| 字段组 | 内容 |
|---|---|
| 主体 | 标题、URL（打开/复制入口）、目录路径、标签、备注全文 |
| 状态 | 已读/归档/固定、打开次数 |
| 元数据 | 创建时间、更新时间、最近打开时间（0 = 从未打开）、来源（manual/clipboard/import） |
| 操作 | 底部「打开 / 编辑」按钮 |

- 时间戳毫秒 → 本地时间格式化；`lastOpenedAt === 0` 显示「从未打开」。

### 3.4 验收

- 列表 ⇄ 卡片切换即时生效、筛选/搜索/目录联动在两种视图下行为一致；
- 卡片显示必要信息，详情弹窗可见备注全文 / 目录路径 / 三时间 / 来源；
- 现有 E2E 锚（`data-web-link-id`、`data-action`）在两种视图下均保持。

## 4. 改动清单

| 文件 | 改动 |
|---|---|
| `frontend/src/components/WebLinkCachePanel.vue` | 拖拽条 + `sidebarWidth` + `viewMode` + 卡片模板/样式 + 详情弹窗 |
| `frontend/src/components/__tests__/WebLinkCachePanel.spec.js` | 新增单测：拖拽钳制/双击复位、视图切换、卡片渲染、详情弹窗字段 |
| `docs/spec/web-links.md` | 定稿后追加新交互契约行 |
| `README.md` | 按文档约定确认是否需更新 |

后端 Go 侧零改动（`ListWebLinks` 已返回全部所需字段，`model/web_link.go` 无契约变化，`wailsjs` 无同步点）。

## 5. 待确认点（已全部定稿）

1. 目录宽度持久化：**`localStorage` 持久化**（2026-12-13 用户确认）。
2. 详情形式：**`el-drawer` 侧滑抽屉，点击遮罩自动关闭**（2026-12-13 用户确认）。
3. 卡片网格最小卡宽：240px 起步，实现期可按观感在 220–280 间微调。
