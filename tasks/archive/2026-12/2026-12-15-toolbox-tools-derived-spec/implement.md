# 实现计划：工具箱 tools 与侧边栏名单同源派生重构

> 任务：2026-12-15-toolbox-tools-derived-spec ｜ 状态：designing ｜ 确认命令：`/aof-approve implement`（确认后进入 implementing，开始编码）

## 1. 分步执行清单

| 步骤 | 内容 | 涉及文件 | 验证方式 | 预期产出 |
| --- | --- | --- | --- | --- |
| 1 | 新建真相源模块（8 项 `{id, name}`，零 import） | `frontend/src/constants/toolboxTools.js`（新） | `grep -nE "^import" <file>` exit=1；与 `ToolboxPanel.vue:54-63` 逐项比对 id/name 全等 | 纯数据模块 |
| 2 | 组件改消费：import 真相源 + `TOOLBOX_TOOL_VISUALS` 按 id 关联 icon/component，`tools` 由 map 合成；渲染逻辑零变化 | `frontend/src/components/ToolboxPanel.vue` | `cd frontend && npx vitest run src/components/__tests__/ToolboxPanel.spec.js` 绿（改造后步骤 3 使其派生化，本步先绿剩余用例） | 组件行为不变 |
| 3 | 组件单测派生：数量 `TOOLBOX_TOOLS.length`、名单 `TOOLBOX_TOOLS.map(t => t.name)`，删除 `toBe(8)` 与名单字面量 | `frontend/src/components/__tests__/ToolboxPanel.spec.js` | 该 spec 绿；`grep -n "TOOLBOX_TOOLS" <file>` exit=0 | 名单/数量同源 |
| 4 | E2E 派生：import 真相源，`toHaveCount(TOOLBOX_TOOLS.length)` 替换 `toHaveCount(8)`；注释同步 | `frontend/e2e/toolbox-panel.spec.js` | `grep -n "toHaveCount(8)" <file>` exit=1；`grep -n "TOOLBOX_TOOLS" <file>` exit=0 | E2E 同源 |
| 5 | 守护脚本扩展：源码解析 `TOOLBOX_TOOLS` 追加已知 id 清单（对齐 `:123` 解析形态）；`--selftest` 增工具箱违规/合规 fixture；实现期反证（临时注入 3 工具 id 同行文件被拦，验后删除） | `scripts/check-e2e-sidebar-panels.mjs` | `--selftest` 绿；三步扫描绿 | 漂移拦截面覆盖工具箱 |
| 6 | FR-04 核实确认：跑三条正向 grep（ActivityBar/SettingsPanel/Home），记录结果到任务 journal | 无代码改动 | §7.1 `derived-*` 三条 exit=0 | 五处派生现状坐实 |
| 7 | 防漂移有效性自证：`TOOLBOX_TOOLS` 临时加假 id → 仅改真相源 → 组件单测数量自动跟随 → 还原 | `frontend/src/constants/toolboxTools.js`（临时） | 步骤自述流程走通 | PRD 验收 7 闭环 |
| 8 | 文档同步：AGENTS.md 关键规则行补工具箱派生钩子（守 250/350 上限）、`docs/spec/e2e-testing.md §12.4` 扩展、temp-memory 挂账条目清账（含 FR-04 核实结论与两次漂移兑现记录）、README 相关章节核对 | 4 个文档文件 | 文档与实现一致；行宽合规 | 知识沉淀闭环 |
| 9 | 全量验证：跑 §7.1 全部强制检查项 | — | 全绿 | 达成完成定义 |

## 2. 涉及文件列表

- `frontend/src/constants/toolboxTools.js`（新增）
- `frontend/src/components/ToolboxPanel.vue`
- `frontend/src/components/__tests__/ToolboxPanel.spec.js`
- `frontend/e2e/toolbox-panel.spec.js`
- `scripts/check-e2e-sidebar-panels.mjs`
- `AGENTS.md`
- `docs/spec/e2e-testing.md`
- `docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md`
- `README.md`（仅核对，如无相关章节则零改动）

## 3. 必读检查单

### 3.1 全局规范

- 未检测到规范目录（`tasks/specs/` 不存在）

### 3.2 定位规范（targets 命中）

- `docs/agent-resources/conventions/coding-vue-style.md` — 命中依据：targets `vue` ↔ 涉及文件 `frontend/src/components/ToolboxPanel.vue`（已读 2026-12-15）
- `docs/agent-resources/conventions/testing-strategy.md` — 命中依据：targets `test` ↔ 涉及文件 `__tests__/*.spec.js`、`e2e/*.spec.js`（已读 2026-12-15）
- `docs/agent-resources/conventions/project-boundaries.md` — 命中依据：targets `vue,store` ↔ 涉及文件 `frontend/src/components/**`、`frontend/src/constants/**`（已读 2026-12-15）
- `docs/agent-resources/conventions/process-build-quality.md` — 命中依据：targets `config` ↔ 涉及文件 `scripts/check-e2e-sidebar-panels.mjs`（CI 门禁脚本）（已读 2026-12-15）

### 3.3 自主补录

- `docs/spec/e2e-testing.md`（§12/§12.4）— 补录理由：本任务直接改 E2E 断言形态与守护脚本，属该 spec 管辖面（AGENTS.md 关键规则行指向文档）（已读 2026-12-15）
- `docs/spec/frontend-visual-conventions.md`（工具箱面板化节）— 补录理由：`ToolboxPanel.vue` 结构改造须对齐「新工具禁走 el-dialog、XxxPanel 经 `<component :is>` 切换」既有契约（已读 2026-12-15）

## 4. 验证命令

```bash
# 步骤级（对应 §7.1 检查项）
cd frontend && npm test -- --run
cd frontend && npx playwright test e2e/toolbox-panel.spec.js
node scripts/check-e2e-sidebar-panels.mjs --selftest
node scripts/check-e2e-sidebar-panels.mjs
node scripts/check-e2e-sidebar-panels.mjs frontend/src

# 整体完成
go vet ./...
node scripts/check-dep-consistency.mjs
```

## 5. 回滚检查点

- 检查点 1（步骤 1-2 后）：模块与组件改造可独立 revert（spec 尚未动，组件单测暂回内联形态即可绿）。
- 检查点 2（步骤 3-4 后）：两 spec 派生化可独立 revert；真相源模块保留无害。
- 检查点 3（步骤 5 后）：守护脚本单文件 revert，不影响测试绿。
- 全批回滚：revert 全部提交即回到任务前状态（无数据/配置/开关残留）。

## 6. 完成定义

1. `design.md §7.1` 全部强制检查项 exit 码符合预期（13 条中 12 强制 + 1 可选跑通）。
2. 防漂移自证（步骤 7）流程走通并记录。
3. FR-04 三条正向 grep 绿（五处派生现状坐实）。
4. 文档同步四处落地（AGENTS.md / e2e-testing.md / temp-memory / README 核对结论）。
5. `go vet ./...` 绿（仓库守门，虽本任务无 Go 改动）。
