# 设计：工具箱 tools 与侧边栏名单同源派生重构

> 任务：2026-12-15-toolbox-tools-derived-spec ｜ 状态：designing ｜ 确认命令：`/aof-approve design`（确认后解锁实现计划编制）

> 引用 PRD：任务 `2026-12-15-toolbox-tools-derived-spec`，覆盖 FR-01～FR-06；范围与 PRD 一致，FR-04 经设计期核实调整为**核实确认型**（见 §1）。

## 1. 范围边界

- **覆盖**：FR-01（tools 抽纯数据模块）、FR-02（组件单测派生）、FR-03（E2E 派生）、FR-05（守护脚本扩展）、FR-06（文档同步）；FR-04 按核实结论执行确认验收。
- **FR-04 核实结论（设计期实读证据）**：PRD 引 temp-memory 记录的五处硬编码**现状已全部派生**——`ActivityBar.spec.js:133`（`panelIds).toEqual(SIDEBAR_PANELS.map(...))`）、`ActivityBar.spec.js:289`（`toEqual(SIDEBAR_DEFAULT_ORDER)`）、`SettingsPanel.spec.js:810`（`const DEFAULT_IDS = SIDEBAR_PANELS.map(p => p.id)`，注释明言「新增面板零修改跟随」）、`Home.spec.js:15`（import `SIDEBAR_PANELS, SIDEBAR_DEFAULT_ORDER`）、`Home.spec.js:1698-1714`（名单/顺序均派生；文件实际位于 `frontend/src/views/__tests__/`，temp-memory 所记 `frontend/src/components/__tests__/Home.spec.js` 路径不存在）。FR-04 交付物 = 三条正向 grep 验收通过 + temp-memory 条目按核实结论清账（§7.1 `derived-*` 检查项），零代码改动。
- **排除**：PRD §6 非目标全部沿用（不改运行时渲染行为、不动 SIDEBAR_PANELS 结构、守护不扩出 spec 面）。

## 2. 接口与数据契约

### 2.1 新模块 `frontend/src/constants/toolboxTools.js`

```js
// 工具箱功能清单唯一真相源：id 与展示名（icon/内容组件由 ToolboxPanel.vue 按 id 关联）。
// 纯数据模块：禁止 import 任何组件 / Element Plus / store——E2E spec 直接消费本模块。
export const TOOLBOX_TOOLS = [
  { id: 'copyTo', name: '拷贝到' },
  { id: 'processManager', name: '进程管理' },
  { id: 'portList', name: '端口占用' },
  { id: 'jsonYamlTool', name: 'JSON/YAML 工具' },
  { id: 'envVars', name: '环境变量' },
  { id: 'hosts', name: 'hosts 文件' },
  { id: 'pptSplit', name: 'PPT 拆分' },
  { id: 'audioExtract', name: '音频提取' }
]
```

契约约束：数组顺序即渲染顺序；`id` 稳定（E2E 与守护脚本依赖，改名属破坏性变更须同步 `ToolboxPanel.vue` 映射与既有用例）；零 import（`grep -nE "^import"` 零命中）。

### 2.2 `ToolboxPanel.vue` 消费形态

```js
import { TOOLBOX_TOOLS } from '../constants/toolboxTools'
// icon 与内容组件按 id 关联（运行时依赖，留在组件内，不进真相源模块）
const TOOLBOX_TOOL_VISUALS = {
  copyTo: { icon: CopyDocument, component: CopyToPanel },
  // ...8 项
}
const tools = TOOLBOX_TOOLS.map((t) => ({ ...t, ...TOOLBOX_TOOL_VISUALS[t.id] }))
```

模板 `v-for="tool in tools"`、`activeToolId` 默认 `'copyTo'`、`activeToolComponent` 按 id find——三处逻辑不变。

### 2.3 消费面

| 消费方 | import | 派生断言 |
| --- | --- | --- |
| `ToolboxPanel.spec.js` | `import { TOOLBOX_TOOLS } from '../../constants/toolboxTools'` | `length` → `TOOLBOX_TOOLS.length`；名单 → `TOOLBOX_TOOLS.map(t => t.name)` |
| `e2e/toolbox-panel.spec.js` | `import { TOOLBOX_TOOLS } from '../src/constants/toolboxTools'`（对齐 `sidebar-shortcuts.spec.js` 先例 `../src/store/sidebarPanels`） | `toHaveCount(TOOLBOX_TOOLS.length)` |
| `check-e2e-sidebar-panels.mjs` | 源码解析（非 import，见 §3 取舍 3） | 已知 id 清单追加工具箱 8 id |

## 3. 关键技术取舍

1. **模块位置**：候选 `store/`（Pinia 语义不符）与 `constants/`（现仅 `claudeCommands.js`，纯常量语义吻合）。选 `frontend/src/constants/toolboxTools.js`。
2. **真相源粒度**：候选「整个 tools 数组（含 icon/component）抽出」与「仅 id/name 纯数据」。选后者——icon 是 Element Plus 图标组件、component 是 SFC，抽出即引入组件级 import，触碰「E2E 禁 import 运行时模块」边界且拖慢 E2E 构建；id/name 才是测试断言与守护脚本唯一需要的字段。
3. **守护脚本获取工具 id 的方式**：候选 `import`（脚本是 node ESM，可 import）与源码正则解析。选**源码解析**（对齐脚本现有 `sidebarPanels.js` 解析模式，`scripts/check-e2e-sidebar-panels.mjs:123` 同款形态）——脚本现有架构即「只认 source 模块中解析出的 id」，import 会引入对 `frontend/` 的运行时耦合且 selftest fixture 形态不一致。
4. **FR-04 处置**：候选「回退 planning 修订 PRD」与「design 落核实结论」。选后者——PRD「确认事实」明言五处行号为记录值、设计期须核实，核实结论落 design 属流程内动作；验收命令（正向 grep）现状即成立，无范围膨胀。
5. **名单字面量判据**：正向 grep（断言 spec 已 import 真相源）优于反向 grep 名单中文（编码风险 + 单 id 合法用例误报）。中文判据按模板要求转义/ASCII 化不可行时改用正向结构判据。

## 4. 外部依赖

- 无新增 npm 依赖；`check-e2e-sidebar-panels.mjs` 依赖 node 内置模块（现状同）。
- 测试链路依赖现状：Vitest + Vue Test Utils、Playwright（版本不变）。

## 5. 兼容与迁移

- 纯测试面与新增内部模块重构，无运行时契约变更：`ToolboxPanel.vue` 对外 props/emits/渲染 DOM（`.toolbox-nav-item` 结构）零变化。
- `TOOLBOX_TOOLS` id 集合与现 tools 数组逐一相等（8 项），无存量迁移。
- E2E `import '../src/constants/toolboxTools'` 需 Playwright 编译（ESM transform）支持——`sidebar-shortcuts.spec.js` 同形态已在线上跑通，无新增风险。

## 6. 回滚方案

- 全部改动单分支单批提交，回退 = revert 该批提交；无数据、无配置、无开关。
- 回滚后恢复点：`ToolboxPanel.vue` 恢复内联 tools 数组、spec 恢复字面量断言（即回滚提交本身，无中间态残留）。
- 守护脚本扩展独立可回退（脚本单文件），回退不影响测试绿。

## 7. 测试策略

- **组件单测**：`ToolboxPanel.spec.js` 数量/名单断言改派生后跑全量 `npm test -- --run`（防派生改造破坏既有用例语义）。
- **E2E**：`toolbox-panel.spec.js` 单 spec 本地跑（快速反馈），全量 E2E 由 CI 兜底。
- **守护脚本**：`--selftest` fixture 扩展（工具箱 id 违规样例自证）+ 三步扫描；反证测试（注入 3 id 同行临时文件被拦）在实现期做一次并删除。
- **防漂移有效性自证**（PRD 验收 7）：临时在 `TOOLBOX_TOOLS` 加假 id → 仅改真相源 → 组件单测数量断言自动跟随绿 → 还原。
- **FR-04 确认**：三条正向 grep（ActivityBar / SettingsPanel / Home）现状即应绿。

### 7.1 确定性验证清单

| 检查项 | 命令 | 预期 | 是否强制 |
| --- | --- | --- | --- |
| unit-frontend | `cd frontend && npm test -- --run` | exit=0 | 是 |
| e2e-toolbox | `cd frontend && npx playwright test e2e/toolbox-panel.spec.js` | exit=0 | 是 |
| guard-selftest | `node scripts/check-e2e-sidebar-panels.mjs --selftest` | exit=0 | 是 |
| guard-e2e | `node scripts/check-e2e-sidebar-panels.mjs` | exit=0 | 是 |
| guard-src | `node scripts/check-e2e-sidebar-panels.mjs frontend/src` | exit=0 | 是 |
| e2e-derived | `grep -n "TOOLBOX_TOOLS" frontend/e2e/toolbox-panel.spec.js` | exit=0 | 是 |
| no-count-literal | `grep -n "toHaveCount(8)" frontend/e2e/toolbox-panel.spec.js` | exit=1 | 是 |
| spec-derived | `grep -n "TOOLBOX_TOOLS" frontend/src/components/__tests__/ToolboxPanel.spec.js` | exit=0 | 是 |
| derived-activitybar | `grep -n "SIDEBAR_PANELS" frontend/src/components/__tests__/ActivityBar.spec.js` | exit=0 | 是 |
| derived-settings | `grep -n "DEFAULT_IDS = SIDEBAR_PANELS.map" frontend/src/components/__tests__/SettingsPanel.spec.js` | exit=0 | 是 |
| derived-home | `grep -n "SIDEBAR_DEFAULT_ORDER" frontend/src/views/__tests__/Home.spec.js` | exit=0 | 是 |
| module-pure | `grep -nE "^import" frontend/src/constants/toolboxTools.js` | exit=1 | 是 |
| dep-consistency | `node scripts/check-dep-consistency.mjs` | exit=0 | 否 |
