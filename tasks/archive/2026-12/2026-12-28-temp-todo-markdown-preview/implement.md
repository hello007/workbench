# 实现计划：临时待办支持 Markdown 预览

> 任务：2026-12-28-temp-todo-markdown-preview ｜ 状态：designing ｜ 确认命令：`/aof-approve implement`（确认后进入 implementing，开始编码）

前置：`design.md` 已确认（本计划依赖其 §2 契约、§3 取舍与 §7.1 检查清单）。

## 1. 分步执行清单

| 步骤 | 内容 | 涉及文件 | 验证方式 | 预期产出 |
| --- | --- | --- | --- | --- |
| 1 | 新建 `todoMarkdown.js`：`isMarkdownText`（D1 强特征+阈值）与 `renderTodoMarkdown`（独立 markdown-it + hljs，`html:false`/`linkify:true`/`breaks:true`） | `frontend/src/utils/todoMarkdown.js` | 步骤 2 单测 | 两导出函数 |
| 2 | 新建 `todoMarkdown.spec.js`：强特征五类、弱特征阈值、反例、空输入、CRLF；表格/代码块/转义/链接/未识别语言 | `frontend/src/utils/__tests__/todoMarkdown.spec.js` | `cd frontend && npx vitest run src/utils/__tests__/todoMarkdown.spec.js` | 单测全绿 |
| 3 | 改造 `TempTodoPanel.vue`：待办区/已完成区 v-html 分支、`todoMarkdownHtml` 缓存、`onTodoTextClick` 外链委托、`.todo-markdown` 样式与 `max-height` 折叠 | `frontend/src/components/TempTodoPanel.vue` | 步骤 4 单测 + 真机观察 | 命中条目渲染 Markdown，未命中纯文本不变 |
| 4 | 补充 `TempTodoPanel.spec.js` 用例：两区渲染、纯文本不渲染、折叠展开、复制/转提示词原文、外链委托 `openWebLink` | `frontend/src/components/__tests__/TempTodoPanel.spec.js` | `cd frontend && npx vitest run src/components/__tests__/TempTodoPanel.spec.js` | 组件单测全绿 |
| 5 | 同步契约文档，核对 README/AGENTS | `docs/spec/temp-todo.md`、`README.md`、`AGENTS.md` | grep 核对 + `git diff --stat` | 文档与代码一致 |
| 6 | 全量回归 | 无新增文件 | `cd frontend && npm test`、`npm run build` | exit=0 |

## 2. 涉及文件列表

- `frontend/src/utils/todoMarkdown.js`（新建）
- `frontend/src/utils/__tests__/todoMarkdown.spec.js`（新建）
- `frontend/src/components/TempTodoPanel.vue`（修改）
- `frontend/src/components/__tests__/TempTodoPanel.spec.js`（修改）
- `docs/spec/temp-todo.md`（修改）
- `README.md`（核对，按需修改）
- `AGENTS.md`（核对，按需修改）

## 3. 必读检查单

### 3.1 全局规范

- 未检测到规范目录（`tasks/specs/` 不存在）（已读 2026-12-28）

### 3.2 定位规范（targets 命中）

- `docs/agent-resources/conventions/coding-vue-style.md` — 命中依据：targets `vue` ↔ 涉及文件 `frontend/src/components/TempTodoPanel.vue`（已读 2026-12-28）
- `docs/agent-resources/conventions/coding-error-handling.md` — 命中依据：targets `vue` ↔ 涉及文件 `frontend/src/components/TempTodoPanel.vue`（已读 2026-12-28）
- `docs/agent-resources/conventions/coding-api-integration.md` — 命中依据：targets `util` ↔ 涉及文件 `frontend/src/utils/todoMarkdown.js`（已读 2026-12-28）
- `docs/agent-resources/conventions/project-boundaries.md` — 命中依据：targets `vue`、`util` ↔ 涉及文件 `TempTodoPanel.vue`、`todoMarkdown.js`（已读 2026-12-28）
- `docs/agent-resources/conventions/testing-strategy.md` — 命中依据：targets `test` ↔ 涉及文件 `frontend/src/**/__tests__/*.spec.js`（已读 2026-12-28）

### 3.3 自主补录

- `docs/spec/temp-todo.md` — 临时待办域契约（数据模型、展示/折叠契约、单测锚点）的直接文档（已读 2026-12-28）
- `docs/spec/url-opening.md` — 外链必须走 `openWebLink` 唯一出口（已读 2026-12-28）
- `docs/spec/frontend-visual-conventions.md` — 卡片样式与 CSS 变量约定（已读 2026-12-28）

进入 implementing 后生成并读取本检查单，执行 `python .aof/scripts/task.py spec-read` 留痕。

## 4. 验证命令

```bash
cd frontend
npx vitest run src/utils/__tests__/todoMarkdown.spec.js
npx vitest run src/components/__tests__/TempTodoPanel.spec.js
npm test
npm run build

cd ..
grep -c "export function isMarkdownText\|export function renderTodoMarkdown" frontend/src/utils/todoMarkdown.js
grep -c "todo-markdown\|onTodoTextClick\|openWebLink" frontend/src/components/TempTodoPanel.vue
grep -c "Markdown" docs/spec/temp-todo.md
```

## 5. 回滚检查点

| 检查点 | 回退方式 |
| --- | --- |
| 步骤 1-2 完成（工具与单测） | 删除 `todoMarkdown.js` 与 `todoMarkdown.spec.js`，主代码未动 |
| 步骤 3-4 完成（组件接入） | `git checkout -- frontend/src/components/TempTodoPanel.vue frontend/src/components/__tests__/TempTodoPanel.spec.js`，恢复纯文本展示 |
| 步骤 5-6 完成（文档与回归） | 回退文档改动；功能回退同上一行 |

无数据与配置副作用。

## 6. 完成定义

- `todoMarkdown.js` 两导出函数与单测落地，覆盖 PRD AC-01～AC-03。
- `TempTodoPanel.vue` 待办区/已完成区渲染、折叠展开、原文操作、外链委托全部通过组件单测，覆盖 AC-04～AC-07。
- `npm test` 与 `npm run build` exit 0，覆盖 AC-08。
- `docs/spec/temp-todo.md` 已补充 Markdown 预览节，README/AGENTS 处理结论明确，覆盖 AC-09。
- 7.1 确定性验证清单逐条实跑通过。
