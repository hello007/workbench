# 会话日志：临时待办支持 Markdown 预览

## 2026-12-28T19:21:03+08:00 归档收口

- 操作人：unknown
- 任务：2026-12-28-temp-todo-markdown-preview 临时待办支持 Markdown 预览
- 状态：done（验收通过于 2026-12-28T19:02:20+08:00，by aof-verifier）
- 关联提交：`ba242b90`
- 归档位置：tasks/archive/2026-12/2026-12-28-temp-todo-markdown-preview

### 本次做了什么

1. 新增 `frontend/src/utils/todoMarkdown.js`：`isMarkdownText` 按强特征+弱特征阈值识别 Markdown，`renderTodoMarkdown` 用独立 markdown-it 实例 + highlight.js 渲染（`html:false` 防 XSS），不复用 `chatMarkdown.js` 的对话围栏定制。
2. `TempTodoPanel.vue` 待办区与已完成区命中 Markdown 时渲染 `.todo-markdown`，块级内容以 `max-height:4.8em` + `overflow:hidden` 折叠（替代对块级子元素不可靠的 `-webkit-line-clamp`），沿用「展开/收起」与 `isTextOverflowing`；链接点击经 `openWebLink` 外开；复制、转提示词、编辑、搜索、标签仍使用原文。
3. 新增 `todoMarkdown.spec.js`（23 项）与 `TempTodoPanel.spec.js`「Markdown 预览」组（6 项）；全量 3307 项单测与 `npm run build` 通过；真实 `temp_todos.json` 21 条中 2 条识别为 Markdown（表格条目 `table=true` 与含编号列表+行内代码的长文），其余保持纯文本。
4. 同步 `docs/spec/temp-todo.md` §10、`README.md`、`AGENTS.md` 关键规则行；沉淀 `docs/agent-resources/conventions/coding-vue-style.md`「块级内容折叠」约定并同步 `.opencodereview/rule.json`。
5. 独立验收（aof-verifier）Spec 轴 AC-01～AC-09 全部通过，Standards 轴符合。

### 遗留项

- 本地运行的 `D:\Program Files\WorkBench\workbench.exe` 尚未重新构建替换，新预览效果需发版或重新打包后可验证。
- 截断判定与折叠在真实版面（块级 Markdown 子元素的 `max-height` 折叠）以真机手工观察为准，jsdom 单测无法测布局。
