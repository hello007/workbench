# E2E 测试规范（方案 C 混合架构）

> 本文档规定 WorkBench E2E 测试的分层架构、mock 约束、调用断言模式、构建标签隔离与 CI 绑定生成要求。
> 最后更新：2026-12-14 · 来源任务：09-13-e2e-key-flows、09-13-e2e-submodule-ai-mock、10-21-e2e-coverage（挂起解析器 + EventsEmit 广播范式）、11-11-playwright-e2e（EP 输入框 data-* 落点）、11-14-e2e-focus-assertion（焦点与光标断言鉴别力）、11-20-e2e-sidebar-panels（侧边栏面板顺序同源）、12-14-component-test-sidebar-panel-id-hardcode（同源扩组件单测域）

## 1. 适用范围

- 前端 Playwright E2E（`frontend/e2e/`，vite preview web 版 + mock Wails 后端）
- 后端 Go 集成测试（`git_flows_integration_test.go` / `git_submodule_integration_test.go`，构建标签 `integration`）
- CI 中 E2E 与集成测试的运行（`.github/workflows/ci.yml`）

## 2. 架构分层（方案 C）

| 层 | 载体 | 覆盖范围 | 明确不覆盖 |
|---|---|---|---|
| 前端 E2E | Playwright 驱动 `vite preview` web 版，`window.go` / `window.runtime` 全 mock | UI 编排、跨组件流程、路由、用户操作链、bound method 调用参数、AI 任务事件流状态机 | 真实 Go 后端、Wails 桌面桥接（WebView2 / 原生对话框） |
| 后端集成测试 | `go test -tags=integration`，`t.TempDir()` 真实 git 仓库 fixture | service 链业务逻辑（提交/推送/分支/合并/变基/冲突/submodule 全链） | Wails 绑定层、前端 UI |
| 现有单测 | go test + Vitest | 组件/函数级行为 | 跨组件编排与全链路 |

前后端交界契约靠 `docs/spec/cross-layer-contracts.md` 纪律对齐（mock 返回值形状须对齐 `App.d.ts` / `models.ts` 真实签名），非自动验证——这是方案 C 的已知缝隙。

## 3. mock 单一数据源（两端共用）

- mock 默认返回值表唯一来源：`frontend/src/test/wails-mock-defaults.js`
  - 基础表 `WAILS_MOCK_DEFAULT_RETURN_VALUES` 供 vitest 全局兜底（`src/test/setup.js`）与 E2E 共用
  - `WAILS_MOCK_E2E_EXTRA_RETURN_VALUES` 为 E2E 专属补充表（仅影响 UI 断言的方法给具体返回值）
  - `WAILS_MOCK_E2E_RETURN_VALUES` 为 E2E 实际注入的合并表（基础表 + 补充表，后者优先）
- **禁止**在用例内硬编码与默认表重复的返回值；需要新方法返回值时先改 `wails-mock-defaults.js`
- **新增 Wails 绑定时两张表都要评估**：基础表缺项时 vitest 侧（setup.js 兜底路径）方法为 undefined 而非 resolve null（与 E2E 的 Proxy 兜底行为不同），组件内调用即 TypeError；至少登记基础表（可返回 null/空值，由组件 v-if 降级），UI 断言需要具体值时再加 E2E 补充表
- 表外方法经 Proxy 兜底 resolve null（链路不断裂），但影响 UI 断言的方法必须登记具体返回值
- mock 返回值形状对齐 `frontend/wailsjs/go/main/App.d.ts` / `models.ts` 真实签名（参数个数、字段名）

## 4. addInitScript 注入约束

`e2e/wails-init.js` 的 `injectWailsMocks` 经 `page.addInitScript` **序列化后**在浏览器页面上下文执行（早于应用任何脚本），因此：

- 函数体必须**自包含**：只能访问入参 `returnValues` 与浏览器全局，不得引用模块级 import / 闭包外变量（序列化后丢失）
- 入参必须**可结构化克隆**（纯 JSON 值），不得传函数、Symbol、循环引用
- 注入须覆盖两个页面全局：`window.go.main.App`（bound method 容器）与 `window.runtime`（EventsOn 等，常驻组件 setup 同步调用，缺失即渲染中断）

## 5. 调用断言模式（`__wailsCalls`）

- mock 后端每次 bound method 调用都 push `{method, args}` 到 `window.__wailsCalls`（按时间序）
- 用例经 `e2e/fixtures.js` 的 `getWailsCalls(page, method?)` 读取，断言「用户操作触发了正确的 bound method 与参数」
- 断言优先级：先断言用户可见 UI 结果（Element Plus 提示 / 列表 / 对话框状态），调用链断言（`getWailsCalls`）作补充，不断言组件内部实现细节

### 5.1 活动栏语义选择器（2026-11-03）

`ActivityBar.vue` 每个入口输出稳定数据属性，E2E 一律语义定位，**禁按类名 `.activity-bar-item` 硬编码 nth 索引**（含负数 nth）：

| 入口 | 属性 |
|---|---|
| 面板项（panels 循环） | `data-panel-id="<item.id>"`（directory / ai / ai-chat / toolbox / assets / dashboard / stats / branchcompare） |
| 设置（直连弹窗） | `data-action="settings"` |
| 终端（展开/收起） | `data-action="terminal"` |
| 多设备连接指示（条件渲染） | `data-action="devices"` |

用例经 `e2e/fixtures.js` 导出的辅助函数定位：

- `activityPanel(page, id)` → 面板入口 locator（也用于 active 态断言）
- `activityAction(page, action)` → 设置/终端/设备指示入口 locator
- `openPanel(page, id)` → 点击面板入口并返回 locator

**动机**：面板增删会让索引整体漂移（先例：新增「分支对比」panel 后 settings/terminal 由 7/8 顺移到 8/9，12 例用例点错入口）。语义定位后新增面板只需按 id 定位，既有用例零改动；组件侧须保持 `data-*` 属性稳定，重命名面板 id 视同破坏性变更。

### 5.2 组件单测沿用语义定位（2026-11-03）

`ActivityBar.spec.js` 的高亮与点击用例同样**禁按渲染下标定位**（`findAll('.activity-bar-item')[n]`），改用同一套 `data-panel-id` / `data-action` 语义锚：

- 高亮断言收敛为「活跃入口 ID 数组等于目标值」（扫 `.activity-bar-item.is-active`，映射 `data-panel-id || data-action`，终端活跃态同样覆盖；面板项不再逐个断言其他下标非活跃）；
- 点击用例直接 `find('[data-panel-id="<id>"]').trigger('click')`，设置入口走 `[data-action="settings"]`；
- 入口总数断言（设备指示隐藏时 10 = 8 面板 + 设置 + 终端）表达数量语义，可保留。

新增面板时需扩展语义属性总览用例的 ID 数组，并**新增对应的高亮/点击用例**（既有用例零改动，但新面板无现成用例可复用）。

### 5.3 表格列断言按表头解析列下标（2026-11-07）

el-table 类表格断言**禁硬编码 `td.nth(n)` 列下标**，先例辅助：`frontend/e2e/dashboard.spec.js` 的 `columnIndexOf(table, headerText)`——读表头行文本数组按 `indexOf(headerText)` 解析列下标，再用 `row.locator('td').nth(idx)` 取单元格；列增删自动跟随，既有用例零改动。

**假绿机理**（看板先例，2026-11-07 复核发现）：看板表格新增「最后提交」列后，原 `td.nth(4)` 静默漂移命中「未推送」列——该列对 legacy 行渲染 dim `0`（ahead=0），与目标列零值形态恰好同文本，内容断言恒过；叠加弱负断言（`not.toContainText('天前')`）错位后同样恒过，双重掩盖。即：**列下标漂移 + 零值形态文本撞车 + 负断言无守卫力**，三者叠加构成成片假绿。

**守卫契约**：

- 列断言一律经表头文本解析下标（`columnIndexOf` 单点），禁散写 `td.nth(n)`；
- 弱负断言（`not.toContainText(...)`）不具守卫力，定位类断言须用正向内容断言（先例：日期列断 `toContainText('/')`——zh-CN 日期含分隔符而相对时间不含）。

### 5.4 Element Plus 输入框的 data-* 属性落在内层控件（2026-11-11）

`el-input`（含 `type="textarea"` 形态，EP 无独立 `el-textarea` 组件）定义了 `inheritAttrs: false`，非 prop 属性经 `useAttrs` 过滤 class/style 后**绑定到内层 `<input>` / `<textarea>`**，不在组件根容器上。因此为测试加的 `data-field` / `data-fill-name` 定位写法是：

- ✅ `page.locator('[data-field="title"]')` / `locator('[data-fill-name="客户名称"]')` —— 直接命中输入控件，可 `.fill()`
- ❌ `locator('[data-field="title"] input')` —— 属性不在祖先容器上，元素永远等不到（表现为 30s 超时，而页面快照里输入框明明存在）

先例：`prompt-library.spec.js` 首次运行即因此超时。

**组件单测命中同类元素，但不是同一机理**：`PromptLibraryPanel.spec.js` 把 `el-input` mock 成单根 `<input>` / `<textarea>` 模板桩（`PromptLibraryPanel.spec.js:49-54`），VTU 默认 `inheritAttrs: true` 使 `data-field` 透传到该桩的根元素，故 `wrapper.find('[data-field="title"]')` 直接命中——与 EP 的 `inheritAttrs: false + useAttrs` 无关。两者结论一致（属性落在输入控件上）但成因不同，因此**桩结构变更（改成多根模板、或显式关闭属性继承）必须同步定位写法**，否则单测会先于 E2E 静默失效。

### 5.5 Element Plus el-select 禁用态断言落内层 wrapper（2026-12-15）

EP 2.14 `el-select` 的禁用态表现与根元素无关：根元素 class 恒为 `el-select <自定义 class>`，`is-disabled` 落在**内层 `.el-select__wrapper`** 上。断言禁用态**禁查根元素**（恒假通过 / 恒假失败两态皆有）：

- ✅ E2E：`expect(page.locator('.ae-bitrate-select .el-select__wrapper')).toHaveClass(/is-disabled/)`
- ❌ E2E：`expect(page.locator('.ae-bitrate-select')).toHaveClass(/is-disabled/)` —— 根元素无该 class，超时假失败
- ✅ 组件单测：stub 桩以自定义 `data-disabled` 属性承载禁用态（`data-disabled="1"/"0"`），断言读属性——桩是自绘 template 无 EP 内层结构，两测断言面**刻意不同源**，各自对齐真实 DOM 与桩 DOM

先例：`AudioExtractPanel`（码率选择器在无损拷贝/无损格式下禁用）——E2E 先按根元素 class 断言两次超时假失败，实跑修正为内层 wrapper 后通过；组件单测 `AudioExtractPanel.spec.js` 以 `data-disabled` 断言同态。

## 6. per-test 覆盖（wailsOverrides）

- 默认所有用例从 `./fixtures` import `{ test, expect }`（非 `@playwright/test`），自动注入 mock
- 用例 / describe 级动态行为经 `test.use({ wailsOverrides: { 方法名: 值 | 描述符 } })` 覆盖默认表
- value 描述符：纯值恒 resolve；`{__error__, __code__?}` reject（带 `__code__` 时对齐 Wails ErrorFormatter 的 `{code, message}` AppError 形态）；`{__sequence__: [...]}` 按序返回、耗尽后 hold last；`{__rules__: [{after: 'Method', value}, ...], __default__}` 跨方法状态机（按声明序评估「`after` 方法此前已被调用过」的全部命中规则，**后命中覆盖前命中**，全不命中回 `__default__`；用于「状态随后续方法调用切换」且查询次数会漂移的场景，如合并冲突 `Merge` 后进冲突、`AbortMerge` 后回干净，见 `merge.spec.js`）；`{__value__, __events__: [{event, payload, delayMs?}]}` resolve `__value__`（缺省 null）并按序经 `setTimeout` 派发 Wails 事件（`delayMs` 缺省 0；每次调用完整派发，无状态消费）
- `__events__` 派发机制：`wails-init.js` 的 `runtime.EventsOn/EventsOnMultiple/EventsOnce` 将回调登记到页面全局 `window.__wailsEventHandlers`（按事件名分组），描述符派发时逐一调用；`EventsOff` 移除该事件全部回调。用于模拟 AI 任务（`ai-task:queued/started/output/done`）等异步事件流——真实链路由后端 `runtime.EventsEmit` 推送，E2E 侧无需真实子进程
- **挂起解析器 `{ __deferred__: 'key' }`（2026-10-21 批量重试批次新增）**：调用即挂起（返回永不自行 settle 的 Promise），`{resolve, reject}` 按 FIFO 存入页面全局 `window.__wailsDeferred[key]`；用例先断言「在途中间态」（行级 loading / 信号量在途数 / 进度条），再经 `fixtures.js` 的 `releaseDeferred(page, key, value)` 手动放行、`pendingDeferredCount(page, key)` 读在途数。适用两类链路：批量重试编排（信号量 3 限流的第 4 个调用排队中间态，`command-palette-retry.spec.js`）与「resolve 时机需用例控制」的长操作（进程终止等待期行级防重、素材购物栏合并导出）。vitest 侧同形态先例为 `mockImplementation` + 捕获 resolver（logging-and-errors.md 批量重试节），E2E 描述符为其通用化
- **`emitWailsEvent(page, event, payload)`（同批新增）**：页面上下文调 mock 的 `runtime.EventsEmit`，驱动「事件先于 bound method resolve」的进度中间态——`__events__` 描述符的派发在 resolve 之后（setTimeout），不能表达真实后端合并/导出期间推送进度、promise 末步 resolve 的时序（`assets-cart.spec.js` 导出进度先事件后放行结果）
- **事件派发三硬化已实施（2026-10-21 第二批收口）**：三个派发点（`__preEvents__` 同步 / `__events__` setTimeout / `EventsEmit`）收敛到 `wails-init.js` 内部 `dispatch(name, args)` 单点——**快照拷贝（`slice()`）+ 正序遍历 + per-handler try/catch**（catch 内 console.error 不上抛）。快照+正序优于原记录的「倒序遍历」方向：正序保「handler 按注册序触发」的真实 runtime 语义，快照使 once 的 splice 自移除只影响 live 数组不影响遍历序列（索引位移跳过同此消除）。`EventsOn/EventsOnMultiple/EventsOnce` 均返回「按引用 splice 本 handler」的注销闭包（对齐真实 Wails runtime 契约，消除与 vitest 侧 mock 的唯一偏差点；组件 truthy 防御 `offX && offX()` 在 E2E 中从此真实生效）。基建自证守护：`frontend/e2e/wails-mock.spec.js` 3 用例（多 handler 含抛错者其余按注册序收到 / once 先注册暴露旧索引位移形态 / 闭包注销后注册表数量回落且派发仅剩者收到）
- **描述符嵌套限制（两次踩坑留痕）**：`{__sequence__: [...]}` 的序列元素**不解释描述符**——元素恒按普通值 resolve，无法表达「第 1 次带 `__events__` 事件流 + 第 2 次返回另一值」的复合序列；需此类编排时拆分用例（ai-chat.spec 选择题改走 GetChatSession 持久化消息路径）或以 `{__deferred__}` + `emitWailsEvent` 编排时序
- 每测试独享新页面，覆盖互不影响（无跨用例状态泄漏）

### 6.1 键盘快捷键入口的挂载竞态（command-palette 先例）

`page.goto('/')` 在 load 事件返回，而 Vue 应用挂载 + Home `onMounted` 的全局 `keydown` 注册晚于此——goto 后立即 `keyboard.press('Control+p')` 会**静默丢失按键**（监听未注册），命令面板不打开。处理范式（`command-palette-retry.spec.js` `searchKeyword`）：先 `expect(活动栏首项).toBeVisible()` 确认挂载，再把「按键 + 断言面板可见」整体包进 `expect(fn).toPass({ timeout })` 重试（重复按 Ctrl+P 幂等：已开时仅重设 `commandPaletteVisible = true`）。点击型入口（activity-bar-item 等）无此问题——Playwright 点击自带存在性等待。

## 7. 构建标签隔离（后端集成测试）

- 集成测试文件头 `//go:build integration`，默认 `go test ./...` 不编译，覆盖率门禁（`scripts/coverage-check.sh` 跑默认标签）不受影响
- CI 显式跑 `go test -tags=integration ./...`
- fixture 确定性约定（`git_flows_integration_test.go`）：
  - `t.TempDir()` 临时仓库 + 本地 bare 远程，不依赖网络
  - 显式 `symbolic-ref HEAD refs/heads/master`（规避 `init.defaultBranch` 差异）
  - 局部配置 `user.name/email`、`core.autocrlf=false`、`commit.gpgsign=false`（规避环境差异）
  - git 不在 PATH 时 skip 不 fail（CI 保证有 git）
- submodule fixture 约定（`git_submodule_integration_test.go`）：
  - 真实 `git submodule add <本地路径>` 产生标准 `.git/modules/<path>` clone 结构，无 fake 数据（单测侧 fake 与真实布局的差异在集成层天然规避）
  - `t.Setenv(GIT_CONFIG_COUNT/KEY_0/VALUE_0)` 注入 `protocol.file.allow=always`——git ≥2.38.1 默认禁 file transport，且 submodule clone 子进程不读父仓库局部 config（安全设计），仅环境变量可覆盖 fixture 命令与被测 App 链两类子进程
  - `RemoveSubmodule` 前置校验工作区干净，Add 后须 `itCommitAll` 提交再删

## 8. CI 绑定生成要求（wailsjs 不入库）

**事实**：`frontend/wailsjs/` 整目录在 `.gitignore`（自 commit 28ca710），CI 干净环境没有绑定文件，`vite build` 缺 `wailsjs/go/main/App` 模块必失败。

**CI 步骤**（`.github/workflows/ci.yml`；绑定生成本地 Windows 实测复现，`generate module` 仅解析 Go 代码产出 JS/TS 绑定文件，不构建前端、不依赖桌面 / WebView2 环境，ubuntu runner 适用）：

```yaml
- run: go install github.com/wailsapp/wails/v2/cmd/wails@v2
- run: wails generate module   # 重建 frontend/wailsjs/（App.js / App.d.ts / models.ts / runtime/）
```

**本地复现验证证据**（2026-09-13，wails CLI v2.12.0）：`rm -rf frontend/wailsjs && wails generate module` 完整重建绑定，`git status` 确认 wailsjs 仍被 ignore；重建后 `npm run build`、`npm test -- --run`、`npm run e2e` 全部通过。

**具名 string 类型别名（MergeMode 等）实测结论**：`wails generate module` 生成的 `models.ts` 不含 `export type MergeMode = string` 等别名，但 CI 无需补——前端运行时源码不 import `wailsjs/go/models`（纯 JS 项目，类型仅在 IDE 层消费），vite build 打包不涉及类型导出，实测 build 通过。仅当未来前端源码显式 `import { model } from wailsjs/go/models` 并以运行时位置引用缺失导出时，才会触发 MISSING_EXPORT（见 `cross-layer-contracts.md` 场景记录）。

## 9. 非 flaky 约定

- **禁止** `waitForTimeout` / 固定 sleep；全程依赖 `expect` 自动重试断言等待 UI（Playwright web-first assertion 自带轮询）
- 文件系统时序类断言遵循 `test-stability.md`（注入明确不等的时间值，不依赖 mtime 精度）
- 端口固定 4173 + strictPort（被占直接失败而非漂移，避免 url 探测错位）
- 本地 `retries=0` 暴露问题；CI `retries=2` 吸收偶发抖动 + `forbidOnly` 误提交 `.only` 直接失败
- 失败用例 `trace: 'retain-on-failure'`，本地 `npm run e2e:report` 复盘

## 10. CI 集成（.github/workflows/ci.yml）

| 项 | 取值 |
|---|---|
| 触发 | push(master) + pull_request；与 release.yml（tag v*）不冲突 |
| Runner | ubuntu-latest（git 预装，集成测试可跑；Playwright headless 原生支持） |
| 步骤顺序 | checkout → dist 占位（满足 `//go:embed`）→ Go 1.26 → Node 20 → GTK/WebKit apt 依赖 → wails CLI + `wails generate module` → go build（production 标签）+ go vet → go test → go test integration → npm ci → npm run build → playwright install → e2e → npm test（快的在前，失败即停） |
| 失败产物 | `.e2e-artifacts/report/` + `.e2e-artifacts/test-results/` 上传 artifact（`if: failure()`，保留 7 天）；`.` 前缀使 Go 展开 `./...` 时跳过，见 [test-stability.md](test-stability.md) §9 |
| 版本对齐 | Go 1.26 / Node 20 / npm cache 与 release.yml 一致 |

## 11. 真桌面 E2E 通道（e2e-desktop，2026-09-24）

mock 通道盲区的真实进程生命周期链路覆盖：会话状态真实持久化重启恢复、异常退出标记（crash.flag）强杀残留 → 重启检测。`npm run e2e:desktop`（前置：仓库根 `wails build`；非 Windows / 产物缺失自动 skip，CI Linux 天然跳过）。

* **通道形态**：真实 `workbench.exe` 桌面进程 + 浏览器通道（HTTP 页面 + token query 认证），真实后端方法/事件/文件落盘全保真；渲染端差异（系统浏览器 vs WebView2 窗口）不在验证目标内
* **选型实证**（Wails v2.16 + go-webview2 v1.0.23）：`createCoreWebView2EnvironmentWithOptions` 显式传参后，loader 层 `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` 环境变量与 HKCU 注册表策略**均被忽略**（含 debug 构建，4 路实测）——WebView2 `--remote-debugging-port` 无法外注入，Playwright `connectOverCDP` 路径不可行；若未来升级 Wails 暴露 BrowserArgs 选项可重评
* **实例隔离**（用户桌面常驻真实 workbench.exe，绝不触碰）：exe 复制改名 `workbench-e2e.exe`（Wails 默认 WebView2 profile 按 exe 名隔离）+ `--listen=127.0.0.1:<探测端口>`（避开 36115）+ cwd 独立临时目录（data/ 隔离）
* **确定性断言锚点**：文件系统（session.json 落盘、crash.flag 存在与否）与后端日志（"last session exited abnormally"）；**禁追 UI 弹窗**（ElNotification 8s 自动关闭与页面就绪存在时序竞争）
* **已知依赖库隐患**：go-webview2 `errorCallback` 在窗口销毁链中偶发 `os.Exit(1)` 跳过 shutdown 钩子——crash.flag 清除（shutdown 末尾）因此偶发缺失，正常关闭可能被误报「异常退出」；E2E 不对 flag 方向做强断言，隐患待 wails/go-webview2 升级后复查
* **vitest 收集隔离（常见错误）**：新增 E2E 通道目录（Playwright spec 所在目录）必须同步 `frontend/vitest.config.js` 的 `test.exclude`——Playwright spec 顶层 `test.skip(条件, 说明)` 在 vitest 环境非法，被误收集即报 `test.skip() can only be called inside test` 文件级失败（形态隐蔽：用例 0 失败但 files failed）。先例：`e2e/**` 2026-09-13 已排除；`e2e-desktop/**` 2026-09-23 落地时漏排除，2026-09-24 收口跑 `npm test` 才暴露

## 12. window 级监听计数用例与组件监听单测（2026-11-07）

**事故背景**：`terminal-tabs.spec.js:153` 全屏 ESC 用例的 window keydown 注册计数 hook，绝对基线断言 `toBe(0)` 因 `ddd0807`（2026-11-06）给 FolderTree 引入 window 级菜单监听而失败（基线实测 1）。根因不是 hook 误计数、不是组件缺陷，而是**新增合法注册点导致绝对基线断言过时**——时间线：`013032e`（10-13）AssetsPanel 以 v-show 常驻挂载进 Home → `bf5b2f7`（10-21）用例写入 `toBe(0)` 当时恰好成立 → `ddd0807`（11-06）FolderTree onMounted 注册 window keydown，基线自此变 1。

### 12.1 相对基线原则（禁令）

- window 级监听计数 hook 一律以操作后快照为基线取**相对增量**断言，**禁 `toBe(0)` 绝对断言**——任何组件未来合法注册同类型 window 监听都不得破坏用例
- hook 注释必须列全当前已知的 window 级注册点与排除面（先例：TerminalPanel 全屏监听 / FolderTree 菜单监听注册在 window；Home 全局快捷键在 document 不混入）
- **计数统一走 helper（2026-11-20 落地）**：`frontend/e2e/listenerCounter.js` 是 E2E 监听计数的唯一入口。`installListenerCounter(page, ['keydown'])` 在 `page.goto` 之前安装（覆写 `window.add/removeEventListener`、按事件类型分组、页面内幂等守卫），`listenerSnapshot(page)` 取基线，`listenerDelta(page, base)` 读相对增量 `{ [type]: { added, removed } }`；helper 只接受基线快照做 delta（缺基线或缺该类型统计即抛错），不提供「断言绝对值 = N」的便捷入口，断言留在 spec（先例 `terminal-tabs.spec.js` 全屏用例）
- **「禁内联覆写」已落为静态守护**：`scripts/check-e2e-listener-hooks.mjs` 扫描 `frontend/e2e/**`（脚本类扩展名），命中 `window.addEventListener =` / `window.removeEventListener =` / `addEventListener.bind(window)` / `removeEventListener.bind(window)` / `EventTarget.prototype.addEventListener` 即失败并报 `file:line`；唯一放行点是 `frontend/e2e/listenerCounter.js` 本体。CI 在依赖分档一致性检查之后跑 `--selftest` + 正式检查，本地可用 `npm run check:listener-hooks` 直跑。守护同时覆盖 `globalThis` / `self` / `Window.prototype` 别名形态与 `.ts/.mjs` 等扩展名；计数口径为 add/remove 调用次数（非有效注册数，原生去重与 no-op remove 也各计 1 次），基线快照与增量须在同一 document 内读取（`goto`/reload 归零，跨导航 delta 为负）。需要更复杂的监听观测（如 per-listener 身份追踪）时扩展 helper，不得绕过检查
- **不并入 helper 的例外**：`frontend/src/components/__tests__/FolderTree.spec.js` 的单测计数工具（`expect(counter.added).toBe(0)`）属 §12.2「常驻组件禁页面加载期常驻注册」的**设计校验**，语义是「未使用态应为零」而非「操作前后增量配对」，与 E2E helper 不同源、不迁移

### 12.2 常驻面板组件的 window 监听须随使用态挂载

AssetsPanel 以 `v-show` 常驻挂载在 `Home.vue`（非 `v-if`），其子组件 onMounted 里的 window 监听即**页面加载期全局污染源**。常驻挂载组件的 window 级监听须随使用态注册/注销（先例：FolderTree 右键菜单四监听随菜单态挂载——打开注册、关闭注销、`onBeforeUnmount` 兜底；同函数引用 + DOM 同 type+callback+capture 去重保证重复 add/remove 幂等）。

### 12.3 组件单测基建 gotcha（spy / 传播 / 实例泄漏）

| Gotcha | 症状 | 解法 |
|---|---|---|
| window spy 跨用例泄漏 | 后续用例再 `spyOn` 时 bind 到上一用例的 spy 自身，mockImplementation 透传即无限递归（计数爆炸 + `Maximum call stack size exceeded`） | spy 用例组独立 `describe` + `afterEach(() => vi.restoreAllMocks())` |
| 游离 DOM 传播盲区 | 未 `attachTo` 的 wrapper 不在文档树内，`trigger` 事件传播链**不含 window**——window 级捕获监听（如 contextmenu 收旧菜单）在单测中不可触达 | 该用例 `attachTo: document.body`；`window.dispatchEvent` 直派不经传播树不受影响 |
| 实例泄漏污染计数 | 前序用例 wrapper 未卸载且开着菜单，残留 window 监听被同文件后续用例的全局事件派发连带触发（多实例 × 监听数的注销计数） | 文件级 `enableAutoUnmount(afterEach)` 兜底卸载（触发 onBeforeUnmount 注销） |

### 12.4 侧边栏面板顺序同源（2026-11-20；2026-12-14 扩组件单测域；2026-12-15 扩工具箱 tools 双真相源）

**事故背景**：`f0cb6e5` 新增第 10 个面板（提示词）后，`frontend/e2e/sidebar-shortcuts.spec.js` 的 `DEFAULT_ORDER` 仍是 9 项、`toHaveLength(9)` 直接失败，直到任务 11-20-e2e-window 顺手修复。根因是「面板默认顺序」在业务侧与 E2E 侧各写一份，业务侧增删面板时测试侧无任何机制感知。**组件单测域同类事故**（12-14 任务）：`ActivityBar.spec.js` / `Home.spec.js` 各写一份 9 项名单（缺第 10/11 面板），靠 `normalizeSidebarOrder` 补齐缺项形成**假通过**——名单漂移被归一化掩盖，比 E2E 直接变红更隐蔽。

**工具箱域同类漂移两次兑现**（2026-12-15，任务 2026-12-15-toolbox-tools-derived-spec）：`tools` 数组加第 8 项「音频提取」（7be01533）时，`ToolboxPanel.spec.js` 手工同步（改 5 处才恢复绿），E2E `toolbox-panel.spec.js` 同款 `toHaveCount(7)` 漏改 → CI 确定性失败（retry 3 次同值）。工具箱清单自此纳入同源派生与静态守护（下文「双真相源」）。

**落地方案**：

- **真相源拆零依赖模块**：`frontend/src/store/sidebarPanels.js` 独占 `SIDEBAR_PANELS`（`id + label`，数组序即默认顺序）与派生的 `SIDEBAR_DEFAULT_ORDER`；`settings.js` 仅导入并重新导出，公共导出与消费面不变。**不得直接 import `settings.js`**——它静态依赖 `vue` / `pinia` / `wailsjs` 生成产物，后者在 E2E 的 node 运行时无法解析（无扩展名、非入库）。
- **工具箱双真相源（2026-12-15）**：`frontend/src/constants/toolboxTools.js` 独占 `TOOLBOX_TOOLS`（`{id, name}` 纯数据，数组序即清单渲染序），**必须零 import**（组件单测与 E2E 直接消费）；icon 与内容组件的运行时关联留在 `ToolboxPanel.vue` 内按 id 映射（`TOOLBOX_TOOL_VISUALS` 对象 + map 合成），不进真相源。id 稳定不可改名（E2E 语义定位与守护脚本依赖）。消费先例：`ToolboxPanel.spec.js`（数量 `TOOLBOX_TOOLS.length`、名单 `map(t => t.name)`）、`toolbox-panel.spec.js`（`toHaveCount(TOOLBOX_TOOLS.length)`）；单 id/单名语义定位（`hasText: '拷贝到'`）与「默认选中渲染序首项」下标 `[0]` 结构钉保留字面量。
- **E2E 派生断言**：spec 从 `../src/store/sidebarPanels` 导入 `SIDEBAR_PANELS`，顺序、数量、`Alt+N` 目标、tooltip 文案全部派生（`panelAt(n)`）；另断言活动栏 `[data-panel-id]` 渲染序列 `toEqual(DEFAULT_ORDER)`。面板增删时用例自动跟随，零手工同步。
- **组件单测同口径派生**（2026-12-14）：`ActivityBar` / `SettingsPanel` / `Home` / `settings` / `useSessionState` 各 spec 的名单、数量、`Alt+N` 位置断言、tooltip/顺序行 label 均自 `SIDEBAR_PANELS` / `SIDEBAR_DEFAULT_ORDER` 派生。**取舍依据**：被测契约是「组件渲染与快捷键映射 = 真相源全量同序」的结构契约，面板清单内容本身以真相源为产品决策记录，不在测试复述。**真产品决策保留字面量结构钉**：「Alt+1..9 固定映射仅覆盖前 9 位」（`sidebarShortcutIndex` 只认 1-9，数字 9 在真相源无机器表达）以下标断言保留；单 id 语义定位与逐面板高亮断言保留字面量。**自定义顺序构造**用 `head` 变量 + `SIDEBAR_DEFAULT_ORDER.filter(...)` 补齐（禁 9 项字面量名单依赖 normalize 补齐）。
- **静态守护防回流**：`scripts/check-e2e-sidebar-panels.mjs` 扫描 `frontend/e2e/**` **与 `frontend/src` 全量**（CI 三步：`--selftest` + 默认 e2e + `frontend/src`），同一行出现 **≥3 个**已知 id 字符串字面量（侧边栏面板与工具箱工具**双真相源合并清单**，2026-12-15 起后者纳入）即判「又写了一份名单」并报 `file:line`；收敛点双份——`sidebar-shortcuts.spec.js` 必须从 `store/sidebarPanels` 导入、`toolbox-panel.spec.js` 必须从 `constants/toolboxTools` 导入（仅 e2e 根下文件参与收敛点检查；组件单测靠名单拦截兜底）。阈值 3 使单 id 语义定位（`activityPanel(page, 'directory')`）与 2 项筛选条件放行。**豁免机制**：语义合法的 3+ id 行（去重测试输入、语义子集循环）加行内注释 `sidebar-panels-allow`（须附原因）显式跳行——opt-out 评审可见，宁误报不放过的精神不变。数量字面量（`toBe(11)`）不在扫描面，靠派生纪律与演练验证。
- **自证与 CI**：脚本带 `--selftest`（注入违规/合规 fixture，含阈值边界、嵌套目录 `.ts`、侧边栏与工具箱两收敛点未导入、豁免标记放行/无标记仍拦、工具箱双源合并计数、真相源空/重复 id 共 17 用例）；CI 在 2.6 监听守护之后跑 `--selftest` + e2e + `frontend/src` 三步，本地 `npm run check:sidebar-panels`。形态与 §12.1 监听守护一致。

**边界**：逐行正则不剥离注释（一行凑够 3 个 id 的注释同样报违规）；跨行数组（一行一个 id）不检测；只认真相源中已解析出的 id；`.vue` 不在扫描扩展名内。**验收演练**：临时向 `SIDEBAR_PANELS` 追加面板后组件单测须零修改全绿（12-14 任务以此抓出 `SettingsPanel.spec.js:355` 的 `toBe(11)` 数量钉漏网并修复）。

## 13. 焦点与光标断言的鉴别力（2026-11-14）

**问题**：`expect(selectionStart).toBe(value.length)` 在「打开弹窗即聚焦」场景**多数时候恒真**，不能证明组件调用了 `setSelectionRange`。

**机理**（Chromium 实测）：

1. 向输入控件写入 `value`（首次赋值或任意重新赋值）后，selection 被重置为 `(len, len)`；
2. 元素失焦后浏览器记忆其 selection，单纯 `focus()` 会**恢复记忆位置**；
3. 因此只有当「元素已存在 + 值自上次失焦后未被重写 + 值非空」时，`focus()` 恢复旧位置与 `setSelectionRange(len,len)` 才产生数值可分的差异。

### 13.1 判定表

| 条件 | 成立时的含义 |
|---|---|
| C1 关闭后草稿保留（值不变） | 重开时值不被重写 |
| C2 弹窗 DOM 复用（`destroy-on-close` 为默认 false 且未用 `v-if` 卸载） | 元素对象不变，selection 记忆生效 |
| C3 值非空 | `末尾 ≠ 0`，与「恢复旧位置 0」数值可分 |
| **C1 ∧ C2 ∧ C3** | **可鉴别** → 按 13.2 加固 |
| 任一不成立 | **不可鉴别** → 按 13.3 记录口径处理 |

### 13.2 可鉴别场景的四步加固

先例：`frontend/e2e/temp-todo-editor.spec.js:63-100`（加固段 `:85-99`）。

1. **基线**：`toHaveValue` + `toBeFocused` + `selectionStart/End === value.length`；
2. **制造差异**：`el.setSelectionRange(0, 0)`，同时写 `el.__e2eCaretProbe = 'kept'`（expando 探针）；
3. **走保留草稿的关闭路径**（右上角 X）；
4. **重开**：`toBeFocused` → 探针仍为 `kept` → `selectionStart/End === value.length`。

**为什么第 4 步才有鉴别力**：若实现只有 `focus()`，selection 恢复到失焦前的 0；只有 `@opened` 里的 `setSelectionRange(end)` 才能把它移回末尾。

**探针是前提守卫**：它把「DOM 复用」从隐含假设变成断言。若未来加 `destroy-on-close` 或改 `v-if`，节点重建会重新赋值、光标默认回末尾——第 4 步照样通过，但鉴别力归零；探针断言会让该降级**立刻失败**。

**约束**：

- 关闭路径只能选保留草稿的 X——ESC 会复位整条编辑并销毁编辑器（见 `@closed` 分支），保存路径同样退出编辑态，两者都无法制造「同值复用」态；
- 两次打开之间**禁** `fill()` / 改值，值一旦重写即回退到不可鉴别档；
- 等待 `@opened` 一律靠 `toBeFocused` 自动重试（`@opened` 在打开动画结束后触发），禁 `waitForTimeout`；
- 组件侧聚焦必须落在 `@opened`（打开动画结束）而非 `@open`——EP dialog 的 focus-trap 会在 `@open` 阶段把焦点夺回 dialog wrapper，`nextTick` 里的 `input.focus()` 随之被覆盖（先例实测记录 `frontend/src/components/FolderTree.vue:537-542`，jsdom 无 focus-trap 行为故单测测不出）；对应到 E2E，`@opened` 的触发时点由动画时长决定，因此只能用 `toBeFocused` 自动重试覆盖，禁固定等待。

### 13.3 不可鉴别场景的记录口径

两类在用户可见层无法区分：

- **每次打开都重新赋值**：`@closed` 复位草稿 → 重开重新赋初值（先例 `PromptLibraryPanel.vue:287-292`），节点虽复用但值已重写 → 浏览器默认末尾与 `setSelectionRange` 同形；
- **值恒空**：`末尾 = 0`，与任何实现同形。先例 `frontend/e2e/prompt-library-editor.spec.js:106-117` 的 `selectionStart === 0` 只守「值确为空 + 焦点就位」。

**记录要求**（缺任一条即视为无效覆盖）：

1. 用例头注释或断言旁注明「本断言只守焦点就位，不构成 `setSelectionRange` 鉴别」；
2. 写明不可鉴别的**具体成因**（重新赋值 / 值恒空 / 节点重建），条件变化时据此重评；
3. caret 的鉴别职责**下沉单测**：组件单测用 `vi.spyOn(HTMLTextAreaElement/HTMLInputElement.prototype, 'setSelectionRange')` 断言入参（先例 `TempTodoPanel.spec.js:418`、`PromptLibraryPanel.spec.js:446`）；单点工具 `focusInputAtEnd` 自身则由 `focusInput.spec.js:53` 先 `setSelectionRange(0, 0)` 归零、再断言真实 `selectionStart/End` 回到末尾。

**残余风险定性**：不补 E2E 属**可接受**——实现的唯一分歧点在单点工具 `focusInputAtEnd` 内部，已由单测锁定；但评审时**禁**以「E2E 已断言 selectionStart」为由认为该链已覆盖。

### 13.4 实现形态对照（决定该走哪一档）

| 实现形态 | 代码位置 | 档位 |
|---|---|---|
| `@opened` + `focusInputAtEnd`（focus + setSelectionRange(end) + scrollTop） | `frontend/src/utils/focusInput.js:40`，调用方 `TempTodoPanel.vue:688`、`PromptLibraryPanel.vue:283` | 值非空且草稿保留时可鉴别（13.2）；否则不可鉴别 |
| 弹窗 `focus()` + `select()` | `FileTreePanel.vue:1765`、`DirectoryTree.vue:557`、`AiChatPanel.vue:658` | 选区 `(0, len)` 与默认末尾天然不同，**一次断言即可鉴别**，无需四步技巧（当前缺焦点 E2E 断言，评估见任务 11-14-e2e-focus-assertion 的 `research/focus-entry-inventory.md`） |
| `nextTick` / `setTimeout` / `@opened` + `focus()` | `FileTreePanel.vue:1722,1850`、`DirectoryTree.vue:495`、`AiChatPanel.vue:615`、`ContentPanel.vue:1220`、`FolderTree.vue:543` | 不可鉴别（值恒空、每次重赋值或无 caret 实现） |

### 13.5 先例索引

| 场景 | 文件:行 | 写法 |
|---|---|---|
| 可鉴别（四步加固） | `frontend/e2e/temp-todo-editor.spec.js:63-100` | 置 0 + 探针 + X 关闭 + 重开再断言 |
| 不可鉴别（重新赋值） | `frontend/e2e/prompt-library-editor.spec.js:76-87` | 基线断言（残余风险在文件头 `:15-19` 声明，用例体内无） |
| 不可鉴别（值恒空） | `frontend/e2e/prompt-library-editor.spec.js:106-117` | 空串位置 0 |
| 单测 caret 入参 | `frontend/src/components/__tests__/TempTodoPanel.spec.js:418,469,879`；`PromptLibraryPanel.spec.js:446,463` | `spyOn(setSelectionRange)` + 入参断言 |
| 单测 caret 结果（单点工具） | `frontend/src/utils/__tests__/focusInput.spec.js:53,72` | 置 0 归零 → 调 `focusInputAtEnd` → 断言真实 `selectionStart/End` |
| 仅焦点断言（非光标） | `frontend/e2e/file-tree.spec.js:263`（筛选框）、`terminal-tabs.spec.js:211`（命令面板） | `toBeFocused` |
| 单测仅焦点断言（非光标） | `frontend/src/components/__tests__/FolderTree.spec.js:218,226` | 断言 `document.activeElement`（无 caret 断言） |

## 14. 相关文档

- [cross-layer-contracts.md](cross-layer-contracts.md) — mock 返回值形状契约依据（App.d.ts / models.ts 签名同步）
- [test-stability.md](test-stability.md) — 文件系统时序 flaky 规避
- [test-coverage-gate.md](test-coverage-gate.md) — 覆盖率门禁（E2E 不纳入门禁，构建标签 integration 隔离保证不影响）
- [frontend/e2e/README.md](../../frontend/e2e/README.md) — E2E 运行方式与用例约定（日常参考入口）
