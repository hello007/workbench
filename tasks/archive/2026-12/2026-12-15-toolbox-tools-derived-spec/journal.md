# 会话日志：工具箱 tools 与侧边栏名单同源派生重构

## 2026-12-15T22:00:18+08:00 归档收口

- 操作人：unknown
- 任务：2026-12-15-toolbox-tools-derived-spec 工具箱 tools 与侧边栏名单同源派生重构
- 状态：done（验收通过于 2026-12-15T21:49:30+08:00，by aof-verifier）
- 关联提交：`7e075f1a`
- 归档位置：tasks/archive/2026-12/2026-12-15-toolbox-tools-derived-spec

### 本次做了什么

- 抽 `constants/toolboxTools.js` 纯数据真相源（8 项 id/name，零 import），`ToolboxPanel.vue` 按 id 关联 icon/组件映射，渲染行为零变化
- 两 spec（组件单测 + E2E）数量/名单/下标/标题断言全派生，消除工具箱清单两次漂移兑现的手工同步根因；`check-e2e-sidebar-panels.mjs` 扩双源合并拦截 + 工具箱收敛点（selftest 13→17 用例）
- FR-04 核实确认型关闭：五处侧边栏组件单测经实读均为已派生现状（temp-memory 条目描述过时），清账并纠正记录路径（Home.spec 实在 views/__tests__/）
- 文档同步：AGENTS.md 关键规则行（301 字符密集档）、e2e-testing.md §12.4（双真相源 + 事故记录 + selftest 用例数）、沉淀 TS-004/TS-005 两条排障（8.3 短名、ENOTDIR 双平台差）
- 防漂移自证（真相源加假 id 仅改一处、断言跟随）与反证（违规注入被拦）均通过；第 1 轮验收 failed（spec 内第二用例 toolNames 字面量漏改）修正后第 2 轮 passed

### 遗留项

无（panelStubClass stub 结构为测试基建、新工具天然须补 stub，不在名单派生口径内；全量 E2E 由 CI 兜底）

