# Research: 网址目录控件、弹窗聚焦与跨层契约

- **Query**：在「个人数据」→「网页地址缓存」实现目录路径「可选已有 / 可手输多级新路径」控件、应用内 `el-dialog` 打开后自动聚焦、`data/web_links.json` 增加持久化目录清单并新增 Go 侧目录创建/删除/列举方法。需回答四问：UI 控件方案对比（含 EP 2.14.5 行为与单测桩）、聚焦既有实现与统一 helper 落点、`schemaVersion` 演进与 Go 单测断言面、新增 3 个 App 方法 + 1~2 个错误码的跨层同步清单。
- **Scope**：内部检索（仓内源码、任务 PRD、`docs/spec/`、本机 `frontend/node_modules/element-plus@2.14.5` 源码）。未联网查询外部文档，EP 行为结论全部来自本机安装版本的源码，已在「取证方式」注明。
- **Date**：2026-12-01
- **任务目录**：`.trellis/tasks/12-01-web-links-folder-create-autofocus/`（PRD 裁决见 `prd.md:24-71`）

## 0. 取证方式与文件清单

版本核对：`frontend/node_modules/element-plus/package.json` = `2.14.5`；`frontend/package.json` 声明 `element-plus: 2.14.5`、`vue: ~3.5.42`；Go 1.26.10 / Wails v2.16.0 见 `AGENTS.md` §1 技术栈表。外部搜索工具（exa / tavily）在本次会话未暴露，故 EP 行为以本地 `node_modules` 编译产物源码为据，不引用未核实的官方文档表述。

| 文件 | 用途 |
|---|---|
| `frontend/src/components/WebLinkCachePanel.vue` | 目标面板：4 个 `el-dialog`、目录路径现状、草稿构造与提交 |
| `frontend/src/components/__tests__/WebLinkCachePanel.spec.js` | 目标面板单测桩（`vi.mock` + `global.stubs`）与 payload 断言 |
| `frontend/src/components/AiChatPanel.vue`、`__tests__/AiChatPanel.spec.js` | 仓内唯一 `el-select allow-create` 先例及其单测桩 |
| `frontend/src/components/AssetsPanel.vue`、`__tests__/AssetsPanel.spec.js` | 「去 allow-create、改选择器 + 新建按钮」先例与 `ElSelectStub` |
| `frontend/src/utils/webLink.js`、`webLinkFile.js` | 路径归一单点、双通道导入导出文本进出 |
| `frontend/src/utils/focusInput.js`、`__tests__/focusInput.spec.js` | 聚焦单点工具及其单测 |
| `frontend/src/components/FolderTree.vue`、`__tests__/FolderTree.spec.js` | `@opened` 聚焦先例、「禁 `@open`」注释与断言形态 |
| `frontend/src/components/PromptLibraryPanel.vue`、`TempTodoPanel.vue` 及各自 spec | 另两处 `@opened` + `focusInputAtEnd` 实现与 dialog 桩 |
| `service/web_link.go`、`service/web_link_test.go` | `webLinkFile` / `loadLocked` / `ExportJSON` / `ImportJSON` / `saveLocked` 与全部 Go 断言 |
| `model/web_link.go`、`model/app_error.go`、`frontend/src/utils/error.js` | 契约结构、六个错误码、`ErrorCode` / `WARNING_CODES` |
| `app_web_link.go`、`app_services.go`、`main.go` | 10 个 App 方法、`webLinkSvc` 两处装配、`RPCHiddenMethods` |
| `frontend/wailsjs/go/main/App.js`、`App.d.ts`、`frontend/wailsjs/go/models.ts` | Wails 绑定三处手同步形态 |
| `docs/spec/web-links.md`、`cross-layer-contracts.md`、`data-atomic-write.md`、`logging-and-errors.md` | 网址域深度契约、跨层规则、原子写、错误码表 |

---

## 1. 目录路径控件方案对比

### 1.1 现状与仓内先例

| 位置 | 事实 |
|---|---|
| `WebLinkCachePanel.vue:175-176` | 「目录路径」当前是纯 `el-input`：`v-model="draft.path"`，`placeholder="如 dev/docs，留空表示根目录"` |
| `WebLinkCachePanel.vue:492` | `emptyDraft()` 中 `path: ''`，空串即虚拟根 |
| `WebLinkCachePanel.vue:521-530` | 保存前调 `normalizeWebLinkPathInput(draft.value.path)`，归一结果进 `payload.path`；非法即 `ElMessage.warning` 且不提交 |
| `WebLinkCachePanel.spec.js:283-305`、`:309-318` | 既有断言：`\dev\docs\` 归一为 `dev/docs` 后提交 `mocks.add`；含 `_` 的非法路径拒绝提交 |
| `AiChatPanel.vue:143-161` | 仓内**唯一** `allow-create` 消费点：`filterable` + `allow-create` + `default-first-option`，`el-option :value="m.value" :label="m.label"`，`@change="persistChatSettings"`；注释 `:143-144` 说明「空值 = claude 默认模型」 |
| `AiChatPanel.vue:512` | 「allow-create 支持自定义输入，空值 = claude 默认模型」 |
| `AiChatPanel.spec.js:195-205` | `el-select` 桩 = 原生 `<select :value="modelValue" @change="onChange">`，`onChange` 同时 emit `update:modelValue` 与 `change`；`el-option` 桩 = `<option :value="value">{{ label }}</option>` |
| `AiChatPanel.spec.js:1321-1331` | `allow-create` 相关用例实际只 `setValue('sonnet')` 断言 `SaveChatSettings`，**未**模拟「回车创建」 |
| `AssetsPanel.vue:783-798` | 反向先例：PRD D6 明确「树形标签选择（去 allow-create）」+ 独立「+ 新建标签」按钮替代「输入即建」 |
| `AssetsPanel.spec.js:281-285`、`:329` | `ElSelectStub` 仅透传 props（含 `allowCreate`/`filterable`）无交互；`el-option` 桩渲染 `<option>` |
| `frontend/src` 全量 Grep | `el-autocomplete` / `ElAutocomplete` / `el-cascader` / `ElCascader` **零命中**；`filterable` 其他消费点：`AiFunctionCreateDialog.vue:53`、`BranchCompareView.vue:19`/`:33`、`AssetTagTreeSelect.vue:32`、`ContentPanel.vue:314` |

### 1.2 EP 2.14.5 行为取证（本地 `node_modules` 源码）

| 命题 | 源码证据 | 结论 |
|---|---|---|
| `allow-create` 必须与 `filterable` 同用 | `select/src/useSelect.mjs:112-119`：`showNewOption` = `props.filterable && props.allowCreate && states.inputValue !== "" && !hasExistingOption`；`select/src/select2.mjs:212` 内部输入框 `readonly: !_ctx.filterable`；`select2.mjs:199` 无 `filterable` 时输入区带 `is("hidden", true)` | **是**。无 `filterable` 时用户不能键入，创建项也不会渲染，`allow-create` 单独使用不生效 |
| 回车创建的值如何进入 `v-model` | `select2.mjs:308-312`：`showNewOption` 渲染 `<el-option :value="states.inputValue" created>`（不传 `label`）；`useSelect.mjs:484-487` 回车 → `selectOption()`（`:417-423`）→ `handleOptionSelect()`（`:328-348`）→ 单选分支 `:339` `emit("update:modelValue", option.value)`、`:340` `emitChange`；`useOption.mjs:23-25` `currentLabel = props.label ?? props.value` | 创建项的 **value 就是用户键入的原始 `inputValue`**，回车（或点该项）后才写 `v-model`；`default-first-option` 让创建项成为默认高亮（`useSelect.mjs:172`、`:203-208`） |
| 键入本身是否写 `v-model` | `useSelect.mjs:270-276`：`onInput` 只 `states.inputValue = event.target.value` 并 `onInputChange`（`:266-269` 仅展开下拉 + `handleQueryChange`），无 `emit(UPDATE_MODEL_EVENT)` | **不写**。用户手输新路径后若不回车/不点创建项直接保存，`draft.path` 仍是旧值，这是本控件最易漏的行为陷阱 |
| `value` / `label` 口径 | `useSelect.mjs:112-118` 的 `hasExistingOption` 用 `option.currentLabel === states.inputValue` **全等**比较（不 trim、不归一、大小写敏感）；`useOption.mjs:46` 过滤用 `new RegExp(escapeStringRegexp(query), "i").test(String(currentLabel))` | 若选项 `label ≠ value`（如根目录项 `label="全部网址"`、`value=""`），「是否已有该项」按 label 判定而非 value；建议选项 `value` 与 `label` 都用同一路径字符串 |
| 含 `/` 与中文的多级路径 | `el-option` 的 value 是任意字符串（`select2.mjs:310`）；`useOption.mjs:46` 对检索串做 `escapeStringRegexp`，`/`、中文、正则元字符不作为语法解析 | **可承载**。`/`、中文、多级段均可作为创建项 value；但 value 是**未经归一的原始串**（可能含 `\`、首尾空格、空段），必须在提交时经 `normalizeWebLinkPathInput`（`webLink.js:144-160`）归一，后端另有 `normalizeWebLinkPath` 最终防线（`service/web_link.go:698-725`） |
| 空串表示虚拟根如何表达 | `hooks/use-empty-values/index.mjs:9-13`：`DEFAULT_EMPTY_VALUES = ["", undefined, null]`；`useSelect.mjs:80-82` `hasModelValue` 把 `''` 判为**空值**；`:142-145` 空值时显示 `placeholder` 而非 `states.selectedLabel`；`:84-86` `showClearBtn` 也依赖 `hasModelValue` | `<el-option value="" label="全部网址（根目录）">` 能写入 `v-model=''`，但**界面显示的是 placeholder，不是选中标签**，且 `clearable` 的清除图标不会出现；「全部网址」文案只能由 `placeholder` 承载，或改用非空哨兵值在提交前映射回 `''`（哨兵值绝不能透传给后端 `normalizeWebLinkPath`，否则被当成真实目录名） |
| 清空后的值 | `useSelect.mjs:315-326` `deleteSelected` 取 `valueOnClear.value` 并 `emit(UPDATE_MODEL_EVENT, value)`；`use-empty-values/index.mjs:14` `DEFAULT_VALUE_ON_CLEAR = undefined`，`:44-50` 未显式传入即回落 `undefined` | 若加 `clearable`，须显式 `:value-on-clear="''"`，否则 `draft.path` 变 `undefined` 破坏字符串语义。仓内同类先例：`AssetsPanel.vue:1075`/`:1090`/`:1100`/`:1110`、`SettingsPanel.vue:198` 等，且 `AGENTS.md:167` 关键规则明记「`el-input-number` 必带 `:value-on-clear`」 |
| `el-autocomplete` 口径 | `autocomplete/src/autocomplete.d.ts:91-93`：`valueKey` 默认 `"value"`、`modelValue` 默认 `''`、`debounce` 默认 300；`:59-61` `selectWhenUnmatched`；`:212`/`:218` 事件 `update:modelValue` / `select`；`autocomplete.vue_...mjs:136-148` 回车无高亮项时仅 `selectWhenUnmatched` 才 emit `select`；`:165-171` `handleSelect` emit `item[valueKey]` 进 `v-model`；`:131-135` `handleClear` 固定 emit `''` | 天生「输入即 v-model」，空串是天然根；但建议数据是对象数组且需 `fetch-suggestions` 回调，选中与手输走两条事件链，本仓零消费点 |
| `el-cascader` 口径 | `cascader/src/cascader.d.ts:151` 有 `filterable`、`:215` 有 `props`，该目录全量 Grep **未见 `allowCreate`**；`cascader.vue.d.ts:48-49`/`:116-117` 有 `checkStrictly` / `emitPath`；`cascader.d.ts:208`/`:221` `modelValue` 类型为 `CascaderValue` | 有层级检索但**无「创建任意新值」属性**；选中值是层级结构（由 `emitPath` 决定是否路径数组），与后端单个 `Path` 字符串需双向换算；手输全新多级路径须自行造节点 |

### 1.3 四方案对比

| 方案 | 选已有目录 | 手输新路径（含 `/` 中文多级） | 空串虚拟根 | 单测桩可断言性 | 仓内先例 | 主要约束 |
|---|---|---|---|---|---|---|
| A. `el-select filterable + allow-create + default-first-option` | 下拉选择，value 直接是路径串 | 键入后回车/点创建项即写入 v-model，任意字符可承载 | 可写 `''`，但显示为 placeholder；`clearable` 须 `:value-on-clear="''"` | 已有原生 `<select>` 桩（`AiChatPanel.spec.js:195-205`）可断言选择；「回车创建」需自建带 input+enter 的桩，或断言最终提交 payload | `AiChatPanel.vue:145-161` | 键入不写 v-model；创建值是原始未归一串；`hasExistingOption` 按 label 全等判定 |
| B. `el-autocomplete` | `fetch-suggestions` 返回候选对象，选中 emit 其 `valueKey` | 输入即 `v-model`，无需回车；`selectWhenUnmatched` 控制无匹配回车 | 默认 `''`，`handleClear` 恒 emit `''`，语义最自然 | 本仓无桩先例；需自建 `fetch-suggestions` 与 `select` 事件桩 | 零命中 | 建议项必须对象数组；下拉与输入两套事件；`debounce` 300ms 需 `vi.waitFor` 类断言 |
| C. `el-cascader` | 层级树选择 | 无 `allowCreate`，无法直接创建任意新路径 | 需额外根选项 + 数组/字符串换算 | 本仓无桩先例；`AssetTagTreeSelect.spec.js:49` 是树选择桩形态参考 | 零命中（`AssetTagTreeSelect.vue:32` 仅 `filterable` 树选择） | 选项必须是完整层级树，显式空目录与中间层级需构造；value 形状与 `model.WebLink.Path` 不一致 |
| D. 自定义 `el-input` + 下拉建议 / 保留输入框 + 独立下拉 | 下拉点击回填输入框 | 输入框本身就是 v-model，零创建语义 | 天然空串，placeholder 可直写「留空表示根目录」 | 完全可控：`ElInputStub`（`WebLinkCachePanel.spec.js:127-132`）+ 简单列表桩即可断言两种路径 | `AssetsPanel.vue:783-798`（选择器 + 独立「+ 新建」按钮，明确「去 allow-create」） | 需自行实现下拉显隐、键盘交互、点击外部关闭；会带来新的全局监听面（`AGENTS.md:140` E2E 监听计数规则） |

### 1.4 推荐方案与理由

**推荐 A（`el-select filterable + allow-create + default-first-option`）**，理由：

1. 单控件同时满足「从已有目录选择」与「手输新路径」，`v-model` 值直接就是 `draft.path` 字符串，与 `model.WebLink.Path`（`model/web_link.go:17`）及 `MoveWebLinkFolder(oldPrefix, newPrefix string)`（`app_web_link.go:44`）口径一致，无需形状换算。
2. 仓内已有可拷贝的实现与单测桩（`AiChatPanel.vue:145-161`、`AiChatPanel.spec.js:195-205`），改动面最小；`PRD.md:70` 的临时假设也点名该控件。
3. 相较 C，无需构造层级 options；相较 B/D，无需新建建议回调或自定义下拉交互面。

采用 A 时按源码行为必须配套的四点（均为 EP 2.14.5 已验证行为，不是推测）：

| 配套项 | 依据 |
|---|---|
| `default-first-option`，并保留 `filterable`（二者缺一 `allow-create` 不生效） | `useSelect.mjs:112-119`、`:172`、`:203-208`；`select2.mjs:212` |
| 选项 `value` 与 `label` 同为路径字符串；根目录项用 `value=""` + `placeholder` 承载「全部网址」文案，或哨兵值在提交前映射 | `useSelect.mjs:80-82`、`:112-118`、`:142-145`；`useOption.mjs:23-25` |
| 如启用 `clearable`，显式 `:value-on-clear="''"` | `useSelect.mjs:315-326`；`use-empty-values/index.mjs:14`、`:44-50` |
| 提交前必经 `normalizeWebLinkPathInput`（`WebLinkCachePanel.vue:521-530`）；并在交互上提示「手输后需回车确认」或改用 `@blur`/`@keydown.enter` 兜底，防「键入未回车直接保存」丢值 | `useSelect.mjs:270-276`；`webLink.js:144-160`；`service/web_link.go:698-725` |

若产品侧要求「键入即生效、无需回车」，则 **D** 更贴合（输入框天然 v-model、空串根零歧义），但须接受自定义下拉带来的键盘与监听面；`AssetsPanel.vue:783-798` 是该取舍的仓内先例。

### 1.5 单测桩下如何断言

`WebLinkCachePanel.spec.js` 的 EP 处理形态是**局部 mock + 全局 stubs**，不是整包 `vi.mock`：

- `:24-31` 仅 `vi.mock('element-plus', ...)` 用 `vi.importActual` 展开后替换 `ElMessage` / `ElMessageBox`；其余 EP 组件由 `:134-153` 的 `global.stubs` 提供（当前有 `el-input`、`el-button`、`el-checkbox`、`el-dialog`、`el-tree`，**无 `el-select` / `el-option`**）。
- 因此新增控件须补 `el-select` / `el-option` 桩。可复用 `AiChatPanel.spec.js:195-206` 的原生 `<select>` 桩断言「选已有目录」；若要断言「回车创建新路径」，必须自建带 `input` + `keyup.enter` 并 emit `update:modelValue` 的桩，或把「已选/新建值 → 归一后 payload」抽为纯函数下沉 `webLink.spec.js` 同款单测。**不可把 EP 内部 `created` option、focus-trap 等行为当断言目标**：`FolderTree.spec.js:109-111` 已用同类注释说明桩无法复现真机行为，`WebLinkCachePanel.spec.js:91-93`、`:563-565` 亦明确「自造 el-tree 桩断言展开行为会假绿」。
- 断言落点保持在「提交结果」而非控件内部：`WebLinkCachePanel.spec.js:295-305`（`mocks.add` 的完整 payload，含 `path: 'dev/docs'`）、`:349-355`（`mocks.update` 的 `expect.objectContaining`）、`:309-318`（非法路径拒绝提交 + warning）。中文与多级路径用例应沿用 `WebLinkCachePanel.spec.js:290` 的反斜杠归一用例形态，扩展为 `工作/项目/文档`。
- 若改用真实 EP 组件做控件级断言，参考 `WebLinkCachePanel.spec.js:576-592` 的 `plugins: [ElementPlus]` 挂载形态；注意 `:125-126` 注释记载的「真机 EP `inheritAttrs:false` 与单根 fallthrough 桩」差异（`docs/spec/e2e-testing.md` §5.4），`data-field` 语义锚在真机组件上不一定落到原生 input。

---

## 2. `el-dialog` 打开后自动聚焦

### 2.1 既有实现清单

| 位置 | 实现 |
|---|---|
| `FolderTree.vue:118-125`、`:139-146` | 新建/重命名两弹窗 `@opened="onCreateDialogOpen"` / `@opened="onRenameDialogOpen"`，输入框 `ref="createInputRef"`（`:127`）/ `ref="renameInputRef"`（`:149`） |
| `FolderTree.vue:528-546` | ref 声明与**组件内局部 helper**：`focusDialogInput = (inputRef) => nextTick(() => inputRef.value?.focus?.())`，两个 `@opened` 回调复用；`:537-541` 注释写明时点理由与真机实测 |
| `PromptLibraryPanel.vue:81-89`、`:91-98` | `@opened="focusEditorAtStart"` + `@closed="resetEditorDraft"`，`ref="titleInputRef"`；`:174` import `focusInputAtEnd`，`:281-284` 回调直接 `focusInputAtEnd(titleInputRef.value)` |
| `TempTodoPanel.vue:350-358`、`:362-370` | 全屏编辑弹窗 `@opened="focusEditorDialog"`，`ref="dialogInputRef"`；`:478` import，`:849-851` 走 `focusInputAtEnd`；`:801-819` 非弹窗的行内新建/编辑同样复用该工具 |
| `frontend/src/utils/focusInput.js:17-28` | `resolveInputElement`：优先 `target.textarea` / `target.input`，再 `matches('textarea, input')` / `$el.querySelector('textarea, input')`；**只处理 input/textarea，不处理 button** |
| `frontend/src/utils/focusInput.js:40-53` | `focusInputAtEnd`：focus + `setSelectionRange(end, end)` + 滚动到底；`:4-8` 注释明确「新建/编辑入口打开后统一走这里，避免三处各写一遍」 |
| `WebLinkQuickOpenDialog.vue:122-130` | 非 `@opened` 路径：`watch(visible)` + `nextTick` 聚焦；`PRD.md:98` 明确不在本次范围 |
| `AiTaskHistoryPanel.vue:10`、`AuditHistoryDialog.vue:11` | 全仓仅有的两处 `@open`，用于加载数据，**不用于聚焦** |
| `FolderTree.spec.js:108-118` | dialog 桩 `emits: [... 'opened']` + `watch modelValue(v,o){ if (v && !o) this.$emit('opened') }`；`el-input` 桩显式 `methods: { focus() {...} }` |
| `FolderTree.spec.js:216-232` | `:216` 注释「jsdom 对游离元素 focus 不生效，须 `attachTo` 挂载」；`:218-224` / `:226-232` 两用例 `mountTree({}, { attachTo: document.body })` + `await nextTick()` + `expect(...element).toBe(document.activeElement)` |
| `PromptLibraryPanel.spec.js:56-71`、`TempTodoPanel.spec.js:101-117` | 另一种桩形态：`watch modelValue(value) { if (value) this.$nextTick(() => this.$emit('opened')); else this.$emit('closed') }`，注释说明「延后一 tick 等输入框渲染完」 |
| `WebLinkQuickOpenDialog.spec.js:85`、`:96` | 桩「暴露 focus() 供聚焦断言」：`methods: { focus() { mocks.inputFocus() } }` |
| `focusInput.spec.js:49-81` | 工具层单测：光标末尾、滚动到底、ElInput 实例 `{ textarea }` 形态、找不到元素返回 `false` |
| `WebLinkCachePanel.vue:163-191`、`:195-227`、`:232-258`、`:262-281` | 目标面板 4 个 `el-dialog`，**均无 `@opened` / `ref`**；第一个可编辑组件分别是 `data-field="title"`、`data-field="import-text"`、`data-field="move-old"`；第 4 个（JSON 导入结果）无可编辑组件，仅「关闭」按钮 |
| `WebLinkCachePanel.spec.js:147-151`、`:127-132` | 现有 dialog 桩只有 `modelValue` 渲染 + `emits: ['update:modelValue']`，**不 emit `opened`**；`ElInputStub` 无 `focus()`；`:581` 真实 el-tree 组的 dialog 桩同样无 `opened` |
| `PRD.md:10-18`、`:58-64`、`:96-100` | 弹窗清单表、D5「结果弹窗聚焦关闭按钮」裁决、Out of Scope 限定「其他面板弹窗聚焦」不做 |

### 2.2 `@opened` 时点与「禁 `@open`」原因

EP 2.14.5 `dialog/src/use-dialog.mjs` 的事件顺序可直接核对：

- `:144-158`：`watch(modelValue)` 在值变 true 后 `open()` → `rendered.value = true` → `nextTick(() => emit("open"))`，即 `@open` 发生在**打开动画刚开始**；
- `:54`、`80-82`：`onAfterEnter` 绑定 `afterEnter()`，`emit("opened")` 在 **transition after-enter（动画完全结束）** 触发；`:83-88` `closed` 在 after-leave；`:124-126` 另有 `openAutoFocus`（本仓未使用）。
- `FolderTree.vue:537-541` 给出真机结论：「`@open` 时点早于 EP dialog focus-trap 的初始聚焦（其会把焦点夺回 dialog wrapper），`nextTick` 里的 input focus 会被覆盖——jsdom 测试桩无 focus-trap 行为故测不出，真机 EP 2.14.5 实测不获焦」；`FolderTree.spec.js:109-111` 桩注释复述同一口径。

因此：聚焦绑定必须挂在 `@opened`，并在回调内 `nextTick` 等弹窗内 ref/输入框渲染落定（`FolderTree.vue:542-544`、`PromptLibraryPanel.spec.js:64-69` 桩注释）。`@open` 只在动画起始触发，此时 focus-trap 尚未完成初始聚焦，后续聚焦会被夺回。

### 2.3 统一 helper 落点建议

**建议落在 `frontend/src/utils/focusInput.js`，新增「`@opened` + `nextTick` 聚焦」工具函数，组件内只保留一行回调**；理由：

1. `focusInput.js:4-8` 的文件注释已把「新建/编辑入口打开后统一走这里」写为设计意图，`PromptLibraryPanel.vue:174` 与 `TempTodoPanel.vue:478` 已经 import；`FolderTree.vue:542-546` 的局部 helper 是唯一未收敛的重复实现，且它只调 `focus()`，不带「光标置末尾 + 滚动到底」（`focusInput.js:40-53`）。
2. 本任务 `WebLinkCachePanel.vue` 有 4 个既有弹窗 + PRD 待新增的「新建目录」弹窗，共 5 处；若每处写局部函数会形成 5 份 `nextTick` 重复。
3. 结果弹窗聚焦「关闭」按钮（`PRD.md:58-64` D5）**不能复用 `focusInputAtEnd`**：`focusInput.js:17-28` 的 `resolveInputElement` 只查 `textarea, input`，button 会返回 `null`。故工具函数需提供「可编辑元素走 `focusInputAtEnd`，按钮走 `$el.focus()` / 原生 `focus()`」两个分支，或结果弹窗单独用组件内一行处理。

| 项 | 建议形态 | 依据 |
|---|---|---|
| 工具落点 | `frontend/src/utils/focusInput.js` 新增导出函数（如 `focusDialogFirst(ref)`），内部 `nextTick(() => ...)`；组件侧 `@opened="onXxxOpened"` 一行调用 | `focusInput.js:4-8`；`PromptLibraryPanel.vue:281-284`；`TempTodoPanel.vue:849-851` |
| 备选（不推荐） | 组件内局部 helper，形态同 `FolderTree.vue:542-546` | 与三处既有 `focusInputAtEnd` 消费点分叉，光标末尾语义丢失 |
| ref 命名 | 沿用 `xxxInputRef` / `xxxCloseRef` 后缀：`titleInputRef`、`importTextRef`、`moveOldInputRef`、`createFolderInputRef`、`fileResultCloseRef` | `PromptLibraryPanel.vue:92` `titleInputRef`；`TempTodoPanel.vue:363` `dialogInputRef`；`FolderTree.vue:531`/`:535` `createInputRef`/`renameInputRef` |
| dialog 桩 | 必须 `emits` 含 `opened`，并 `watch modelValue` 在变 true 时（可 `$nextTick` 延后一 tick）emit `opened`；关闭 emit `closed` | `FolderTree.spec.js:111`；`PromptLibraryPanel.spec.js:56-71`；`TempTodoPanel.spec.js:101-117`；现有 `WebLinkCachePanel.spec.js:147-151` 缺该形态，须补 |
| 挂载与断言 | `mount(..., { attachTo: document.body })` + `await nextTick()` + `expect(el.element).toBe(document.activeElement)`；用例名标注 `@opened` 时点 | `FolderTree.spec.js:216-232` |
| input 桩 | 若走 `focusInputAtEnd`，`ElInputStub`（`:127-132`）无需补 `focus()`（`resolveInputElement` 回退 `$el.querySelector`）；若沿用 `FolderTree` 的 `ref.value?.focus?.()`，则必须补 `methods: { focus() {...} }` | `focusInput.js:17-28`；`FolderTree.spec.js:112-118`；`WebLinkQuickOpenDialog.spec.js:96` |
| 按钮桩 | `el-button` 桩（`:137-141`）渲染原生 `<button>`，需让 ref 能取到 `$el` 或直接对 DOM 调 focus + spy 断言；不能靠 `focusInputAtEnd` | `focusInput.js:17-28`；`PRD.md:58-64` |

---

## 3. `folders` 字段与 `schemaVersion` 演进策略

### 3.1 现有链路（逐行）

| 环节 | 位置 | 现有语义 |
|---|---|---|
| 版本常量 | `service/web_link.go:21-23` | `webLinkSchemaVersion = 1` |
| 顶层结构 | `:34-41` | `webLinkFile{SchemaVersion int, ExportedAt int64(omitempty), Links []model.WebLink}`；注释明确「落盘文件与导入导出文本共用顶层结构」「加元字段不必再做结构迁移」；`ExportedAt` 仅导出文本写入（`:35`） |
| 落盘 | `:512-519` `saveLocked` | `webLinkFile{SchemaVersion: webLinkSchemaVersion, Links: s.links}`，`Links==nil` 收敛为 `[]`，统一 `util.SaveJSON` |
| 写路径 | `:521-531` `commitLocked` | 先换内存态再 `saveLocked`，失败回滚 `s.links`；`Add`/`Update`/`Delete`/`RecordOpen`/`AddFromText`/`ImportJSON`/`RewriteFolder` 全部走此单点（`:120`、`:167`、`:190`、`:218`、`:283`、`:430`、`:311`） |
| 加载 | `:440-510` `loadLocked` | 文件缺失 = 空列表（`:445-452`）；解析失败 `BackupCorruptFile` + Warn + 降级空列表（`:455-463`）；版本非 0/1 同样留底降级（`:464-473`）；逐条清洗 ID/URL/Path、归一标签与来源、`UpdatedAt<=0` 回落（`:475-506`） |
| 导出 | `:331-354` `ExportJSON` | `json.MarshalIndent(webLinkFile{SchemaVersion: webLinkSchemaVersion, ExportedAt: now, Links: links}, "", "  ")`；纯文本出 |
| 导入 | `:363-435` `ImportJSON` | `json.Unmarshal` 严格解析（`:365-367`）；版本 `0` 或 `1` 放行，其余 `E_WEB_LINK_IMPORT_INVALID`（`:368-371`）；逐条归一 URL/Path/Tags/Title/Note/Source、补时间戳与 ID（`:386-425`）；`mergeWebLinks` 按归一 URL 去重（`:427`）、`added>0` 才 `commitLocked`（`:428-434`） |
| 规格口径 | `docs/spec/web-links.md:23`、`:50-58`、`:156` | 顶层 `{schemaVersion:1, links:[...]}`；写路径整体原子写、失败回滚；「兼容 0（老备份无版本字段）与 1，其余整批拒绝，`exportedAt` 仅写入导出文本」 |
| 原子写 | `docs/spec/data-atomic-write.md:5-16`、`:30-48`、`:54-59` | `data/` JSON 只能 `util.SaveJSON`（`MarshalIndent → CreateTemp → Sync → Rename`），禁新增 `os.WriteFile` 直写或自建 temp+rename；损坏留底走 `BackupCorruptFile`（按内容 SHA-256 前 12 位命名，同内容恒一份，失败 best effort 不阻断）；新增落盘点核对清单 3 项 |

### 3.2 是否需要提升 `schemaVersion`

| 策略 | 对现有代码的影响 | 兼容性后果 |
|---|---|---|
| **保持 1，新增可选 `folders` 字段**（`json:"folders,omitempty"` 或不带 omitempty 但允许空数组） | `webLinkFile`（`:34-41`）加一个字段；`saveLocked`（`:514`）、`ExportJSON`（`:345-349`）填该字段；`loadLocked`（`:455-473`）与 `ImportJSON`（`:368-371`）的 0/1 判定**零改动**；旧文件解析时字段为零值 `nil` | 旧 0/1 文件照常加载；旧导出文本（无 folders）照常导入；新导出文本被旧版应用导入时 `json.Unmarshal` 静默忽略未知字段，仍可用；代价是版本号无法区分「v1 无 folders」与「v1 有 folders」 |
| **提升到 2** | 必须把 `loadLocked:464` 与 `ImportJSON:368` 两处的兼容集合从 `{0, 1}` 扩为 `{0, 1, 2}`（漏一处：老文件被当未知版本留底降级空列表，`service/web_link_test.go:751-757` 形态）；`saveLocked:514`、`ExportJSON:346` 写 2；`docs/spec/web-links.md:23`、`:156` 与 `AGENTS.md` 相关口径同步 | 新导出文本 `schemaVersion=2` 被**只认 0/1 的旧版应用**导入会命中 `service/web_link.go:368-371` 整批拒绝，与 `PRD.md:93`「旧导出文件仍可导入」的向后兼容目标方向相反；旧 0/1 文件仍可加载的前提是兼容集合确实扩了 |

**结论（基于现有代码）**：`folders` 是「新增可选顶层字段」，Go `json.Unmarshal` 与 `json.Marshal` 天然双向容错，保持 `schemaVersion=1` 是改动面最小且不破坏 `PRD.md:93` 兼容口径的策略；若裁决升 2，必须显式接受「新导出文本旧版不可导入」并同步上述两处兼容判定与文档。任务 `PRD.md:32` 只要求「`schemaVersion` 演进须保持对 0/1 旧文件的向后兼容」，未裁决是否升号，故两种策略均需列为待裁决点。

### 3.3 未知字段与旧文件的处理（现状）

- `service/web_link.go:365` 使用标准 `json.Unmarshal([]byte(text), &file)`，未启用 `DisallowUnknownFields`：**未知字段静默忽略**；缺失字段取零值（新增 slice 字段为 `nil`）。`docs/spec/web-links.md:156` 的「导出文件再次导入全部命中重复，等价于空操作」在网址维度成立；若 `folders` 也参与导入合并，则该等价性只在 `links` 维度成立，目录清单维度会新增条目——这是 `service/web_link_test.go:861-868` 断言语义的扩展点，须在实现裁决后同步。
- 字段**类型错误**仍整批拒绝：`:365-367` 的 `WrapAppError(ErrCodeWebLinkImportInvalid, "导入文件不是合法的网址 JSON", err)`；单测 `service/web_link_test.go:900` 以 `createdAt:"不是数字"` 锚定该行为。新增 `folders` 若声明为 `[]string` 而导入文本给对象，同样由该分支拒绝。
- 旧文件无 `schemaVersion`（=0）由 `:368` 放行；`loadLocked:464` 同样放行 0/1。`ExportedAt` 带 `omitempty`（`:39`），落盘文件不带该字段（`:35`、`:514`）。
- 损坏与未知版本留底仍按 `docs/spec/data-atomic-write.md:30-48`：`BackupCorruptFile` 内容摘要命名、同内容恒一份、失败不阻断降级；`:50-52` 另提醒「原子写不解决整体覆盖丢数据，手改 data 前须关 workbench.exe」。

### 3.4 导出 / 导入备份携带目录清单的落点

| 落点 | 具体形态 | 依据 |
|---|---|---|
| 结构 | `webLinkFile` 加目录清单字段（落盘与导出文本共用同一结构） | `service/web_link.go:34-41` 注释；`docs/spec/web-links.md:23` |
| 导出 | `ExportJSON`（`:345-349`）构造 `webLinkFile` 时填入内存清单；`exportedAt` 保持仅导出文本写入 | `:35`、`:331-354` |
| 导入 | `ImportJSON` 从 `file.Folders` 读取，逐项复用 `normalizeWebLinkPath`（`:698-725`）归一，按「既有清单保留、新入去重」与 `mergeWebLinks`（`:781-801`）同一次 `commitLocked` 落盘；整批校验失败不落盘（`:363-435`） | `PRD.md:54` D4（批量导入与文件导入「不写显式清单」是另一裁决，若采纳则导入备份携带清单需 D4 复核）；`docs/spec/web-links.md:156` |
| 落盘 | `saveLocked`（`:512-519`）统一 `util.SaveJSON`；目录清单与 `links` 必须进同一次 `webLinkFile` 序列化，避免「网址写成功、目录写失败」半态；`commitLocked`（`:521-531`）失败同时回滚两者 | `docs/spec/data-atomic-write.md:5-16`；`docs/spec/web-links.md:53-58` |
| 加载 | `loadLocked`（`:475-506`）在逐条清洗 `links` 的同时清洗目录清单（去空/非法/重复、大小写口径与 `webLinkPathPrefixMatch` 一致，`:727-739`） | `:437-439` 注释「未知 schemaVersion 降级空列表，不阻塞面板打开」 |
| 前端 | `frontend/src/utils/webLinkFile.js` 只做文本进出（`:40-49` 导出、`:75-79` 导入），**零改动**；桌面还原文本仍走 `decodeBase64Utf8`（`:88`），禁裸 `atob`（`docs/spec/web-links.md:152`）；`PRD.md:34-40` D2 明确双通道 IO 与 §5 契约零改动 | `docs/spec/web-links.md:144-156` |
| 改键联动 | `PRD.md:42-48` D3：`MoveWebLinkFolder` 内同步改写显式目录清单中旧前缀条目（含子树），与网址 `Path` 一次原子落盘；现实现 `RewriteFolder`（`:295-315`）→ `rewriteWebLinkPath`（`:803-852`）只处理 `links` | `docs/spec/web-links.md:68`、`:95` |

### 3.5 会受影响的 Go 单测断言面（`service/web_link_test.go`）

| 用例 / 行号 | 现有断言 | 新增 `folders` 后的受影响面 |
|---|---|---|
| `TestWebLinkExportImport` `:826-910` | `:843-847` 用一个匿名 struct 解析导出文本（`SchemaVersion`/`ExportedAt`/`Links`）；`:851` `exported.SchemaVersion != 1`；`:854-859` 导出全量字段；`:861-868` 导出再导入 `Added=0` + 1 条跳过；`:871-892` `other` 文本新增 1 条 + 跳过 1 条；`:895-906` 五组整批校验失败 | 匿名 struct 需加同名字段才能断言备份携带；`:851` 与升 2 策略直接冲突；`other`/`invalidCases` 需补「带 folders 的文本」「folders 类型错」「未知顶层字段被忽略」三组；导出再导入的「空操作」语义须按 3.3 重新表述 |
| `TestWebLinkLoadCorruptAndDirtyEntries` `:702-783` | `:703-720` 损坏文件降级 + 恰好 1 份留底；`:722-758` 脏条目剔除 + `schemaVersion:99` 降级空列表；`:760-782` 未知版本恰好 1 份留底且内容逐字节一致 | 须补「`schemaVersion` 0 与 1 且无 `folders` 的老文件正常加载、目录清单为空」；若升 2 还得补「2 正常加载、99 仍降级」；留底份数断言不得因新增字段多写一份 |
| `TestWebLinkSaveFailureRollsBackAllMutations` `:599-656` | `:614-619` 把目标路径换成目录制造落盘失败；`:627-655` 逐写路径断言「保存网址失败」+ 内存态回滚，含 `:647` `ImportJSON` 落盘失败返回 `E_WEB_LINK_IMPORT_INVALID` | 目录清单写路径若与 `links` 同一 `commitLocked`，须补「目录清单同样回滚」；若另起写路径则该用例覆盖不到 |
| `TestWebLinkRewriteFolderAllSourceSkippedStillPersists` `:658-700` | `:663-666` 手工构造 `schemaVersion:1` 存量文件；`:675-699` `Moved=0` 仍原子落盘、重载后只剩目标侧 1 条 | D3 改键同步目录清单后，须补「清单前缀同步改写」「重载后磁盘清单一致」断言 |
| 其余写路径用例 `TestWebLinkAddAndList` `:35`、`TestWebLinkUpdateDeleteAndPersist` `:208`、`TestWebLinkAddFromText` `:785` 等 | 通过 `mustListWebLink` / 重载 `NewWebLinkService(path).List()` 校验磁盘态 | `saveLocked` 是唯一落盘出口，新增字段进入每次写出的 JSON；重载读取须容忍/正确解析该字段 |
| 新增目录方法自身 | 现无对应用例 | 需新增：路径归一（复用 `normalizeWebLinkPath`）、重复目录拒绝、删除守卫（有网址落入该目录或任意子目录时拒绝，按 `webLinkPathPrefixMatch :727-739` 边界）、改键同步、导出导入携带、0/1 兼容、损坏留底「恰好 1 份」 |
| 门禁 | `AGENTS.md:134` | `service ≥76%` 基线不变，新增分支须补测试维持覆盖率 |

前端连带断言面（非 Go，但同批改）：`frontend/src/components/__tests__/WebLinkCachePanel.spec.js`（新增弹窗与目录树）、`frontend/e2e/web-link-cache.spec.js:248-278`（`ExportWebLinksJSON` → `SaveFile(path, text, 'utf-8')` 调用链，`EXPORT_TEXT` 常量若写死顶层结构需同步）、`frontend/src/utils/__tests__/webLinkFile.spec.js`（导入文本透传）。

---

## 4. 跨层契约同步清单（新增 3 个 App 方法 + 1~2 个错误码）

### 4.1 现状

| 面 | 位置 | 事实 |
|---|---|---|
| App 方法 | `app_web_link.go:11-61` | 10 个一一委托 `a.webLinkSvc` 的方法；`:7-9` 注释「按 ADR 决策 12 对浏览器访问通道全量开放，刻意不加入 `RPCHiddenMethods`」 |
| model 结构 | `model/web_link.go:13-72` | `WebLink`、`WebLinkDraft`、`WebLinkImportResult`、`WebLinkFolderMoveResult`，字段全部带 json tag；`:7-8` 明确「目录节点不落库，由 Path 集合在前端派生」（本次 D1 要改此口径） |
| 装配 | `app_services.go:121-126`（字段）、`:310-311`（构造） | `webLinkSvc *service.WebLinkService` 两处已存在 |
| 隐藏清单 | `main.go:262` | `RPCHiddenMethods` 现 10 项，**不含任何网址方法** |
| 绑定 | `frontend/wailsjs/go/main/App.js:65-71` 等 10 处；`App.d.ts:37-39` 等 10 处；`models.ts:4124-4219` | `App.js` 形态 `export function Xxx(arg1) { return window['go']['main']['App']['Xxx'](arg1); }`；`App.d.ts` 形态 `export function Xxx(arg1:model.WebLinkDraft):Promise<model.WebLink>;`；`models.ts` 为 class + `createFrom` + constructor 逐字段 `this.x = source["x"]` |
| 错误码 | `model/app_error.go:152-161`（6 个常量）、`frontend/src/utils/error.js:64-71`（`ErrorCode`）、`:151-155`（`WARNING_CODES` 中 5 个）、`docs/spec/logging-and-errors.md:113-118`（§4.3 表）、`docs/spec/web-links.md:100-111` | 6 个 `E_WEB_LINK_*`；`WebLinkImportInvalid` 为 error 级、其余 5 个 warning；`main.go:268-274` `formatAppError` 把 `AppError` 转 `{code, message}` 供 `handleError` 分流 |
| 规格 | `docs/spec/web-links.md:85-99`（§3.1 十方法表）、`:113-121`（§3.3 同步点位）、`:158-168`（§6 目录口径）、`:254`（总结）；`AGENTS.md:231-232`；`docs/spec/README.md:70` | 「十个 App 方法 / 六个错误码 / `wailsjs` 三处手同步 / `AppServices` 两处装配」被多处文档登记，改数量时须一并核 |

### 4.2 新增 3 个 App 方法（创建 / 列举 / 删除目录）必须手同步的文件与形态

| # | 文件 | 具体形态 | 依据 |
|---|---|---|---|
| 1 | `service/web_link.go` | 新增 service 方法，写路径统一 `commitLocked`（`:521-531`），目录清单纳入同一 `webLinkFile` 一次落盘；列举返回副本；删除守卫按 `webLinkPathPrefixMatch`（`:727-739`）判定「有网址落入该目录或子树」 | `PRD.md:26-32` D1、`:42-48` D3；`docs/spec/web-links.md:50-58` |
| 2 | `app_web_link.go` | 在 `:11-61` 追加 3 个 `func (a *App) Xxx(...) (..., error)`，一一 `return a.webLinkSvc.Xxx(...)`；参数顺序与数量是三处绑定真相源 | `docs/spec/cross-layer-contracts.md:19-20`；`docs/spec/web-links.md:85-99` |
| 3 | `model/web_link.go`（若新增结果 struct） | 新增导出 struct，字段带 json tag；若只返回 `[]string` 或 `error` 则本文件零改动 | `model/web_link.go:54-72` 现有结果结构形态 |
| 4 | `frontend/wailsjs/go/main/App.js` | 按方法字母序插入 `export function Xxx(arg1) { return window['go']['main']['App']['Xxx'](arg1); }`，零参方法用 `()` | `App.js:65-71`、`:413-415`；`docs/spec/cross-layer-contracts.md:15-16` |
| 5 | `frontend/wailsjs/go/main/App.d.ts` | `export function Xxx(arg1:string):Promise<model.Xxx>;`（无返回值 `Promise<void>`；切片 `Array<model.Xxx>`） | `App.d.ts:37-39`、`:189`、`:211`；`docs/spec/cross-layer-contracts.md:16-17` |
| 6 | `frontend/wailsjs/go/models.ts` | 若新增 struct：`export class Xxx { 字段声明; static createFrom(source){ return new Xxx(source) }; constructor(source:any={}){ if ('string'===typeof source) source=JSON.parse(source); this.f = source["f"]; ... } }`；`omitempty` 对应 `?:` | `models.ts:4124-4219`；`docs/spec/cross-layer-contracts.md:53-59`、`:62-64` |
| 7 | `app_services.go` | **复用现有 `webLinkSvc` 则零改动**（`:126`、`:311`）；若另起独立 service，才需 `AppServices` 字段 + `NewAppServices` 构造行两处，且构造纯 new、生命周期副作用留 startup/shutdown | `AGENTS.md:135`；`docs/spec/web-links.md:118` |
| 8 | `main.go:262` | **禁加入** `RPCHiddenMethods`（决策 12 全量开放）；本次 3 个方法同 10 个既有方法 | `app_web_link.go:7-9`；`docs/spec/web-links.md:119`、`:131`；`AGENTS.md:231` |
| 9 | `web_serve.go applySink` | 仅「新增带事件的 service」才需补 `SetEventSink`；目录方法是纯数据面无事件，零改动 | `AGENTS.md:174`；`app_services.go:123-125` 注释「不发生前端事件，web_serve.go applySink 无需同步」 |
| 10 | `frontend/src/components/WebLinkCachePanel.vue` | `:291-300` 的 `import { ... } from '../../wailsjs/go/main/App'` 补 3 个方法；面板调用点按位置参数传参（非对象参数） | `docs/spec/cross-layer-contracts.md:138` |
| 11 | `frontend/src/components/__tests__/WebLinkCachePanel.spec.js` | `:8-22` `vi.hoisted` mocks 补 3 个 spy；`:34-43` `vi.mock('../../../wailsjs/go/main/App')` 补 3 条映射；`beforeEach`（`:167-180`）补默认返回值 | 现有 7 个网址方法的 mock 形态 |
| 12 | `frontend/e2e/` | `wails-mock-defaults.js` 为 mock 单一数据源；`web-link-cache.spec.js:53-62` 的 `__rules__` 状态机若新增目录交互需补规则；新增 spec 目录须同步 vitest `test.exclude` | `AGENTS.md:137`；`docs/spec/e2e-testing.md` |
| 13 | `docs/spec/web-links.md` | §3.1（`:85-99`）方法表 10 → 13；§6（`:158-168`）「空目录不可见，不提供预建、删除」按 D1/D3 改写；§1.1（`:23`）顶层结构补字段；总结（`:254`）「十个 App 方法」同步 | `PRD.md:91` DoD |
| 14 | `AGENTS.md` 关键规则 + `docs/spec/README.md:70` | `:231`、`:232` 与索引摘要中的「10 个方法 / 6 个错误码」数量、目录口径须同步；新增钩子级规则行受两档字符上限（普通 ≤250、钩子密集 ≤350）约束，超限细节下沉 `docs/spec/` | `AGENTS.md:120-125` 两级分流规则；`docs/spec/README.md:70` |
| 15 | `README.md` | 按 `AGENTS.md` 文档语言约定 + `PRD.md:92`，功能完成后确认是否需要更新 | `PRD.md:88-95` |

### 4.3 新增 1~2 个错误码的「四处同步」+ 文档面

| 处 | 文件与具体形态 | 依据 |
|---|---|---|
| ① Go 常量 | `model/app_error.go:152-161` 网址域段追加 `ErrCodeXxx = "E_WEB_LINK_XXX"` + 中文注释（触发条件与分流档） | `docs/spec/web-links.md:111`；`model/app_error.go:152-155` 段注释写明「六个码中前五个 warning，导入整批校验失败 error」须同步数量 |
| ② 前端常量 | `frontend/src/utils/error.js:64-71` `ErrorCode` 追加 `Xxx: 'E_WEB_LINK_XXX'`；**warning 类**还须在 `:106-156` `WARNING_CODES` 追加 `ErrorCode.Xxx`，error 类**不加入** | `error.js:105` 注释「预期拒绝类错误码（用户可重试），弹 warning 而非 error」；`:151-155` 现 5 个网址码 |
| ③ 规格表 | `docs/spec/logging-and-errors.md` §4.3 错误码表（`:113-118` 网址域 6 行）追加行；同时 `docs/spec/web-links.md:100-109` §3.2 六码表扩为 7~8 行、标题「六个错误码」改数量 | `docs/spec/web-links.md:111`；`logging-and-errors.md:113-118` |
| ④ service 抛出点 | `model.NewAppError(model.ErrCodeXxx, "中文可读原因")` / `WrapAppError`；前端 `handleError` 按 `error.code` 分流，`formatAppError`（`main.go:268-274`）负责 `{code, message}` | `service/web_link.go:108`、`:140`、`:184`、`:208`、`:366`、`:369`、`:812`；`error.js:158-164` |
| 附带 | `AGENTS.md:232`「6 个 `E_WEB_LINK_*` 四处同步」、`docs/spec/README.md:70` 索引摘要同步数量；错误码命名以保持 `E_WEB_LINK_` 前缀为准，具体名称由实现裁决，本报告不臆造 | `AGENTS.md:232`；`docs/spec/README.md:70` |

### 4.4 `model/` 具名 string 类型别名 / Go 与 Wails 陷阱

| 陷阱 | 证据与后果 |
|---|---|
| 具名 string 类型作方法参数/返回值 | `docs/spec/cross-layer-contracts.md:202-239`：`App.d.ts` 保留 `model.X` 引用，但 `wails generate module` **不生成** `export type X = string`，须手补；未补时 `npm run build` 报 `MISSING_EXPORT`，`npm test`（vitest/esbuild）不报类型错误、易漏；struct 字段位的具名 string 被解析为普通 `string`，不触发（`:215-216`） |
| 规避形态 | 本次目录路径参数沿用 `MoveWebLinkFolder(oldPrefix, newPrefix string)`（`app_web_link.go:44`）的普通 `string` 口径即可，无需引入 `type WebLinkFolderPath string`；若确需具名类型，须在 `models.ts` 手补别名并跑 `npm run build` 验证（`cross-layer-contracts.md:230-232`） |
| 绑定三处错位的表现 | `cross-layer-contracts.md:23-26`：只改 `App.js` 会前端传参错位且**静默不报错**；只改 `App.d.ts` 类型提示与运行时分叉；`wailsjs/` 不入库（`:11`、`:59`、`:217`） |
| 浏览器 RPC 签名约束 | `frontend/src/utils/error.js:99`、`docs/spec/logging-and-errors.md:121`：`E_RPC_METHOD_UNSUPPORTED` 明确「签名形态不受支持，如变参」；`E_RPC_ARG_COUNT_MISMATCH` / `E_RPC_ARG_TYPE_MISMATCH`（`error.js:100-101`）说明参数个数与类型由反射严格校验，故 `App.js` / `App.d.ts` / Go 三处参数个数必须一致 |
| 生成产物口径并存 | `AGENTS.md:55` 写「`frontend/wailsjs/` 生成产物不入库，任何层禁止手改」、`AGENTS.md:131` 与 `docs/spec/web-links.md:117` 又要求「App 方法签名变更须手动同步三处」且「**禁跑 `wails generate module`**（生成会覆盖手补内容）」；`AGENTS.md:63` / `:274-275` 规定干净检出先 `wails generate module` 生成再构建。本次环境已有 `wailsjs/` 文件且按 `web-links.md:117` 手补，勿在改动后跑生成覆盖 |
| 结构体字段映射 | `docs/spec/cross-layer-contracts.md:56-59`：字段名按 json tag、非 Go 字段名；`omitempty` → TS `?:`；只加声明不加 constructor 赋值 → 运行时 `undefined`（`:63`） |

### 4.5 相关的浏览器通道与文档口径

- 决策 12 全量开放：`docs/spec/web-links.md:124-142`（与父任务隐私约定差异已在 `:130-133` 显式登记，缓解措施见 `:135-142`）；新增 3 个目录方法沿用该裁决，`main.go:262` 零改动。
- `docs/spec/web-links.md:113-121` §3.3 的同步点位表另有：`SIDEBAR_PANELS` / `panelIconMap` / `Home.vue` v-show / `SettingsPanel.vue` 快捷键（新增面板才触发，本次**不涉及**）、设置段 `EnsureAllDefaults()` / `PrivateCopy()` 两单点（本次**不涉及**）、`uiStore.personalDataTab` 内存态。
- `PRD.md:34-40` D2 明确 `webLinkFile.js` 双通道 IO 与 `docs/spec/web-links.md` §5 零改动；`PRD.md:96-100` Out of Scope 明确速开弹窗与其他面板弹窗聚焦不做。

---

## 相关规范

- `docs/spec/web-links.md` —— 网址域深度契约（§1 落盘、§3 跨层、§5 导入导出、§6 目录口径、§10 验证矩阵）
- `docs/spec/cross-layer-contracts.md` —— App 签名三处同步、model struct 同步、具名 string 别名、base64 解码、Wails 对话框桥接
- `docs/spec/data-atomic-write.md` —— `util.SaveJSON` 原子写、`BackupCorruptFile` 留底命名、整体覆盖丢数据边界
- `docs/spec/logging-and-errors.md` §4.3 —— 错误码表与分流档
- `docs/spec/e2e-testing.md` §5.2/§5.3/§5.4、§12 —— 语义锚、真实 EP 组件、桩与真机 `inheritAttrs` 差异、window 监听计数
- `docs/spec/frontend-visual-conventions.md` —— 面板根 flex 约束链、新工具禁 `el-dialog`（工具箱规则，非本面板）
- `AGENTS.md` §4 关键规则、§7 硬性约束、§8 常见坑点

## Caveats / 未确认事项

1. **未联网核对 EP 官方文档**：本报告所有 EP 2.14.5 行为结论取自本机 `frontend/node_modules/element-plus@2.14.5` 的编译产物源码（`useSelect.mjs`、`select2.mjs`、`useOption.mjs`、`use-empty-values/index.mjs`、`use-dialog.mjs`、`autocomplete.d.ts`、`cascader.d.ts` 等），行号均指该本机文件；官方文档措辞未取证，若需对外引用须另查。
2. **控件最终选型与目录清单字段名/类型未裁决**：`PRD.md:66-71` 的 Assumptions 仍是临时假设；本报告按「`folders` 顶层字段」推演，字段名、`[]string` 还是 struct 切片、导入是否合并清单（与 `PRD.md:50-56` D4「批量导入与文件导入不写显式清单」存在语义张力）均须实现前裁决，本报告不代为实现定名。
3. **`schemaVersion` 是否升 2 未裁决**：`PRD.md:32`/`:93` 只要求 0/1 兼容；两种策略的取舍见 3.2，升 2 会破坏「新导出文本旧版可导入」，须用户确认。
4. **新增错误码名称与数量未定**：任务描述为「1~2 个」，具体常量名、warning/error 档位由实现裁决；本报告只列同步点位与形态。
5. **`wailsjs` 手改口径在仓内并存**：`AGENTS.md:55`（禁手改生成产物）与 `AGENTS.md:131` / `docs/spec/web-links.md:117`（须手补三处、禁跑生成）表述不一致；本任务按后者执行并已在 4.4 标注，勿在补完后跑 `wails generate module`。
6. **`el-cascader` 的 `allowCreate`**：本报告仅能确认 `cascader/src/` 目录内未声明该属性（`cascader.d.ts:151` 只有 `filterable`），未逐行通读全部 cascader 源码，若考虑该方案须再核其完整 props。
7. 本次为**只读检索 + 写研究文件**，未修改任何代码、测试或规范文档；所有「建议」均为基于现有实现的落点分析，未执行 `go test` / `npm test` / `npm run build` 验证。
