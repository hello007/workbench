# PRD：工具箱 tools 与侧边栏名单同源派生重构

> 任务：2026-12-15-toolbox-tools-derived-spec ｜ 状态：planning ｜ 确认命令：`/aof-approve prd`（确认后进入 designing）
> 预计改动文件数：12

## 1. 背景与目标

测试 spec 中「面板/工具清单」的数量与名单断言长期靠手工同步，漂移已在真实变更中**两次兑现**（2026-12-15，见 `docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md` 挂账条目）：

1. `tools` 数组加第 8 项「音频提取」（7be01533）时，`ToolboxPanel.spec.js` 手工同步改 5 处才恢复绿；
2. 同批 E2E `toolbox-panel.spec.js:49` 漏改，CI E2E 确定性失败（修复 2d50009c）。

组件单测侧边栏 id 名单（ActivityBar/SettingsPanel/Home 五处硬编码）存在同款风险。本任务将两份名单（工具箱 tools、侧边栏面板）的测试断言收敛为同源派生，目标是：**新增/删除工具或面板时，只改真相源一处，全部 spec 与守护脚本自动跟随，CI 不再因名单漂移失败**。

## 2. 确认事实

| 锚点 | 事实 | 来源 |
| --- | --- | --- |
| `frontend/src/components/ToolboxPanel.vue:54-63` | `tools` 数组真相源，当前 8 项，含 `{id, name, icon, component}` 四字段 | 会话勘察 |
| `frontend/src/components/__tests__/ToolboxPanel.spec.js:94-105` | 数量断言 `toBe(8)` + 完整名单字面量数组（双硬编码） | 会话勘察 |
| `frontend/e2e/toolbox-panel.spec.js:47-49` | E2E 数量断言 `toHaveCount(8)`（硬编码，今日刚由 7 修至 8） | 会话勘察 |
| `frontend/src/store/sidebarPanels.js:10,30` | 侧边栏真相源 `SIDEBAR_PANELS` + 派生常量 `SIDEBAR_DEFAULT_ORDER`（已同源化，E2E 已派生消费） | 会话勘察 |
| temp-memory 挂账条目 | 组件单测侧边栏 id 名单硬编码五处：`ActivityBar.spec.js`（3 处）、`SettingsPanel.spec.js:810`、`Home.spec.js:1578`（部分仅 9 项，靠 `normalizeSidebarOrder` 补齐形成假通过）；**行号为记录值，设计期须逐处精确核实** | temp-memory 条目 |
| `scripts/check-e2e-sidebar-panels.mjs` | 现有守护：三步扫描（selftest + e2e + `frontend/src`），同行 ≥3 个已知面板 id 字面量即拦截，合法行 `sidebar-panels-allow` 豁免；**只覆盖 SIDEBAR_PANELS id，不覆盖工具箱 tools id** | AGENTS.md 关键规则 + ci.yml 步骤 2.7 |
| AGENTS.md「E2E 侧边栏禁 import settings.js」 | E2E 派生消费的合法对象是纯 JS 模块（`sidebarPanels.js` 先例），禁 import 运行时组件/设置模块 | AGENTS.md 关键规则 |
| CI E2E 失败日志（run 49537482267） | `toHaveCount(7)` 对 8 项失败，retry 3 次确定性复现 | 会话取证 |

## 3. 用户故事

1. 作为开发者，我希望新增/删除工具或侧边栏面板时只改真相源一处，以便全部测试断言与守护脚本自动跟随、不再出现 CI 名单漂移失败。
2. 作为维护者，我希望守护脚本覆盖组件单测目录，以便硬编码名单回流（新写或回归）在提交前被 CI 拦截并给出 file:line。

## 4. 功能需求清单

| 编号 | 需求 | 优先级 | 验收摘要 |
| --- | --- | --- | --- |
| FR-01 | 工具箱清单抽纯数据模块（如 `frontend/src/config/toolboxTools.js`，导出 `{id, name}` 列表；icon/组件映射留在 `ToolboxPanel.vue` 内按 id 关联，模块禁 import 运行时组件与 Element Plus 图标） | 必须 | 模块零组件依赖；ToolboxPanel.vue 渲染行为不变 |
| FR-02 | `ToolboxPanel.spec.js` 数量与名单断言改为从该模块派生（删除 `toBe(8)` 与名单字面量） | 必须 | 组件单测绿；spec 内无 8 项名单字面量 |
| FR-03 | `toolbox-panel.spec.js` 数量断言从该模块派生（E2E import 纯 JS 模块合法，对齐 sidebarPanels 先例） | 必须 | E2E 绿；无 `toHaveCount(8)` 字面量 |
| FR-04 | 组件单测侧边栏五处硬编码 id 名单（ActivityBar.spec.js 3 处、SettingsPanel.spec.js、Home.spec.js）改从 `SIDEBAR_PANELS`/`SIDEBAR_DEFAULT_ORDER` 派生；「9 项靠 normalizeSidebarOrder 补齐」的假通过形态一并消除 | 必须 | 三 spec 绿；grep 无 ≥3 面板 id 同行字面量（豁免行除外） |
| FR-05 | `check-e2e-sidebar-panels.mjs` 扫描面扩展：组件单测目录纳入扫描；工具箱 tools id 名单纳入同款同行 ≥3 id 字面量拦截（新增 id 清单从 FR-01 模块派生）；`--selftest` 自证同步扩展 | 必须 | selftest 绿；注入违规 fixture 被拦 |
| FR-06 | 文档同步：AGENTS.md 关键规则行（E2E 侧边栏规则行补工具箱派生钩子，遵守两档上限）、`docs/spec/e2e-testing.md §12.4` 扩展、temp-memory 挂账条目清账删除、README 若有相关章节同步 | 必须 | 文档与实现一致 |

## 5. 验收标准

1. `cd frontend && npm test -- --run` 全绿（组件单测含派生改造后全部 spec）。
2. `cd frontend && npm run e2e` 全绿（`toolbox-panel.spec.js` 派生断言生效）。
3. `node scripts/check-dep-consistency.mjs` 绿（若 FR-01 涉及 package.json 变更则必须；纯内部模块则跑通即可）。
4. `node scripts/check-e2e-sidebar-panels.mjs --selftest && node scripts/check-e2e-sidebar-panels.mjs && node scripts/check-e2e-sidebar-panels.mjs frontend/src` 三步全绿；**反证**：手工注入同行 3 个工具 id 字面量的临时文件被拦截（自证后删除）。
5. `grep -n "toHaveCount(8)" frontend/e2e/toolbox-panel.spec.js` 零命中（数量已派生）；`grep -rn "拷贝到" frontend/src/components/__tests__/ToolboxPanel.spec.js` 零命中（名单已派生）。
6. FR-04 五处派生后，`grep -rn -E "settings|fileManager|gitInfo" frontend/src/components/__tests__/ActivityBar.spec.js` 等三文件中同名单列表字面量零残留（豁免注释除外）。
7. 派生模拟验证（防漂移有效性自证）：临时在真相源加一个假工具/假面板 id，仅改真相源后跑 FR-01/FR-02/FR-04 相关 spec——数量断言自动跟随、无手工同步需求；验证后还原。

## 6. 非目标范围

- 不改 `ToolboxPanel.vue` 与侧边栏组件的运行时渲染行为（icon/组件映射、`normalizeSidebarOrder` 迁移语义原样保留）。
- 不改 `SIDEBAR_PANELS` 真相源结构与其 E2E 既有派生消费（仅组件单测侧派生）。
- 不扩 `check-e2e-sidebar-panels.mjs` 到 spec 之外的目录（如前端业务源码内合法出现的面板 id 文案）。
- 不处理 `main.spec.js` / E2E 侧边栏顺序（`SIDEBAR_DEFAULT_ORDER` 已派生，无欠账）。

## 7. 风险与依赖

- **E2E import 边界**：`toolboxTools.js` 必须保持纯数据（零组件/零 Element Plus import），否则触碰「E2E 禁 import 运行时模块」边界或拖慢 E2E 构建——设计期确定模块形态并写明禁令。
- **icon 关联方式**：tools 抽离后 `ToolboxPanel.vue` 需按 id 关联 icon 与内容组件，映射写法（对象字面量 vs find）由设计期定，注意保持 tree-shaking 与懒加载语义不变。
- **假通过消除风险**：五处硬编码中「9 项补齐」用例依赖 `normalizeSidebarOrder` 的补齐行为，派生后须逐用例核对该用例原意（补齐路径覆盖 vs 名单钉住），避免派生后断言恒真。
- **守护脚本误伤**：扫描面扩到组件单测后，业务组件源码内含 ≥3 个面板 id 的合法行（如注释）可能被误拦——沿用 `sidebar-panels-allow` 行内豁免机制处理。
- **文档行宽约束**：AGENTS.md 关键规则行有 250/350 字符两档上限，超限须当场下沉 `docs/spec/` 再回写钩子。
