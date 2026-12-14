# 组件单测硬编码侧边栏名单收敛

> 来源：`docs/agent-resources/temp-memory/TEMP-MEM-activeContext.md`「组件单测硬编码侧边栏名单」条目（原文行号 132/272/286 已漂移，实际点位见下）。

## Goal

组件单测中三份面板 id 字面量名单与真相源 `frontend/src/store/sidebarPanels.js` 的 `SIDEBAR_PANELS` 存在同类漂移风险（E2E 已于任务 11-20 治理并建 `scripts/check-e2e-sidebar-panels.mjs` 静态守护，扫描面仅 `frontend/e2e`）。本任务把三处名单收敛为同源派生，将静态守护扫描面扩展到 `frontend/src` 全量，使新增面板零 spec 修改。

## Decision (ADR-lite)

**Context**：字面量名单「钉住产品决策」vs「同源派生防漂移」的取舍。E2E 侧同一问题已在任务 11-20 选择「同源派生 + 静态守护」并固化进 AGENTS.md 关键规则；组件单测现存 3 处字面量名单，其中 2 处 9 项靠 `normalizeSidebarOrder` 补齐形成假通过（漂移已实际发生并被掩盖）。

**Decision**（2026-12-14 用户确认，方案 A）：**同源派生 + 扫描面扩全 `frontend/src` + 内联豁免标记**。被测契约是「组件渲染/快捷键映射 = SIDEBAR_PANELS 全量同序」（结构契约），面板清单内容本身以真相源为产品决策记录，不在测试中复述。

**Consequences**：
- 新增面板仅改 `sidebarPanels.js` 一处，全部单测自动跟随。
- 真相源误删面板不再被测试拦截（E2E 侧已接受同一取舍，护栏在评审与 UI）。
- 扫描面扩大后须以豁免标记放行语义合法的 3+ id 行（显式 opt-out，宁误报不放过精神不变）。

## Requirements

### 1. 名单派生化（消除假通过）

| 点位 | 改法 |
|---|---|
| `ActivityBar.spec.js:302` | `defaultIds` 9 项字面量 → `SIDEBAR_DEFAULT_ORDER.filter(...)` 派生（自定义顺序语义不变，名单含全量 11 项） |
| `SettingsPanel.spec.js:810` | `DEFAULT_IDS` 11 项字面量 → `SIDEBAR_PANELS.map(p => p.id)`（对齐 `settings.spec.js:396` 先例） |
| `Home.spec.js:1600` | 同 :302 派生 |

### 2. 位置/标签/编号断言派生口径（结构钉保留）

- `ActivityBar.spec.js:290-294`：label 自 `SIDEBAR_PANELS[i].label` 派生拼接；**保留**「Alt+1..9 仅覆盖前 9 位、第 10 项起无编号提示」结构断言（数字 9 是产品决策字面量，真相源无机器表达）。
- `SettingsPanel.spec.js:836-839`：`${i + 1}. ${SIDEBAR_PANELS[i].label}` 派生。
- `Home.spec.js:1592/1594`：`Alt+N → 第 N 项`位置断言改 `SIDEBAR_DEFAULT_ORDER[n-1]` 派生（契约是位置映射，非具体面板）。
- **保留字面量**：单 id 语义定位与逐面板高亮断言（`ActivityBar.spec.js:139-176` 等）——1-2 id 行扫描器本就放行，且属逐 id 语义钉。

### 3. 误报处置（扩面后 3 处）

| 行 | 处置 |
|---|---|
| `settings.spec.js:510` | 重写消报：`['stats', 'directory']` 提为变量复用（单行字面量降到阈值下，代码更清晰） |
| `useSessionState.spec.js:192` | 行尾豁免标记（语义子集循环，确需 3 id） |
| `settings.spec.js:435` | 行尾豁免标记（去重测试输入，确需 3 id） |

豁免标记形态：行内含 `sidebar-panels-allow` 注释即跳行，须附原因说明。

### 4. 扫描器与 CI

- `scripts/check-e2e-sidebar-panels.mjs`：新增豁免标记跳行逻辑；`--selftest` 补 fixture 用例（豁免行放行、无标记同形行仍拦）；头注释/用法/边界声明同步。
- `.github/workflows/ci.yml:74-75` 后追加第三步：`node scripts/check-e2e-sidebar-panels.mjs frontend/src`。
- `frontend/package.json` `check:sidebar-panels` 脚本保持不变（默认仍扫 e2e）。

### 5. 规范沉淀与清账

- `docs/spec/e2e-testing.md §12.4` 扩为「E2E + 组件单测」双域规则（豁免标记契约写入）。
- AGENTS.md「关键规则」对应行更新扫描面口径（≤250 字符档）。
- `temp-memory/TEMP-MEM-activeContext.md` 移除本欠账条目（按实际点位核对后清账）。

## Acceptance Criteria

- [x] `node scripts/check-e2e-sidebar-panels.mjs frontend/src` 通过（零违规；8 处命中 = 5 处随派生消除 + settings.spec.js:510 重写消报 + 2 处显式豁免）。
- [x] `node scripts/check-e2e-sidebar-panels.mjs --selftest` 通过（13 用例，含豁免标记放行/无标记仍拦两形态）。
- [x] 演练：临时向 `SIDEBAR_PANELS` 追加第 12 面板，五 spec 405/405 零修改全绿；演练抓出 `SettingsPanel.spec.js:355` 硬编码 `toBe(11)` 数量钉（扫描面之外）并派生修复，演练面板已还原。
- [x] 三处名单不再依赖 `normalizeSidebarOrder` 补齐缺项（9 项假通过消除）。
- [x] 相关 spec 通过：ActivityBar / SettingsPanel / Home / settings / useSessionState 共 405 用例。
- [x] 五处同步完成：CI 三步（ci.yml 2.7）、`docs/spec/e2e-testing.md §12.4` 双域化、AGENTS.md 关键规则行（v2.53）、`process-build-quality.md` 门禁表、temp-memory 条目清账。

## Definition of Done

- 单测全部通过；`--selftest` 通过；CI 静态守护三步绿。
- 规范文档与 AGENTS.md 同步；temp-memory 清账。
- 无行为变更（纯测试与守护面），无回滚风险点；改坏守护自身由 `--selftest` 拦截。

## Out of Scope

- E2E 侧回改（已治理）。
- `SIDEBAR_PANELS` 真相源结构与 `normalizeSidebarOrder` 语义变更。
- 扫描器重写（不剥注释/字符串的逐行模型保持，豁免走标记不走向法分析）。

## Technical Notes

- 真相源 `frontend/src/store/sidebarPanels.js` 零依赖，组件单测（vitest）与扫描器（node）均可直接 import/解析。
- 扫描器逐行计数阈值 3；`.vue` 不在 `SCRIPT_FILE_RE` 内，扩 `frontend/src` 不扫组件本体（SettingsPanel.vue:748 长行不受影响）。
- CI 调用点：`.github/workflows/ci.yml:74-75`；`frontend/package.json:18` `check:sidebar-panels`。
- 实测全 src 命中面即上文 8 处（5 处随派生消除 + 3 处豁免/重写），无其他隐藏命中。
