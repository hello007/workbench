# PRD：工具箱：视频音频提取

> 任务：2026-12-15-toolbox-video-audio-extract ｜ 状态：planning ｜ 确认命令：`/aof-approve prd`（确认后进入 designing）
> 预计改动文件数：10

<!-- 预计改动文件数用于判定 ≤5 桶文档内容豁免（规则见 /aof-approve）：填正整数；
     无法估算时整行删除，按完整三文档流程执行。该行为正文声明，不写入 task.json。 -->

## 1. 背景与目标

在 WorkBench 工具箱新增工具：从视频文件中提取音频轨，输出为独立音频文件。用户无需掌握 ffmpeg 命令行，在工具箱内选视频文件、选格式即可完成提取；转码期间有状态反馈且可取消。

**关键决议摘要**（详见各章节）：ffmpeg 走「设置路径优先 → PATH 回退」双级定位，不随包分发；提供重编码与无损拷贝双模式；输出路径经 SaveFileDialog 选定；首版圈定单文件、粗粒度进度。

## 2. 确认事实

勘察来源：aof-research 只读勘察（2026-12-15），锚点行号来自本次实读。

### 2.1 工具箱注册机制

- 工具列表 = `frontend/src/components/ToolboxPanel.vue:53-61` 的 `tools` 数组（id/name/icon/component 四字段），右侧经 `<component :is>` 切换（`frontend/src/components/ToolboxPanel.vue:32`、`activeToolComponent` computed `:64`）——切换即卸载重建。
- 现有 7 工具：拷贝到 / 进程管理 / 端口占用 / JSON/YAML 工具 / 环境变量 / hosts 文件 / PPT 拆分。
- 新增工具 = 新 XxxPanel.vue + tools 数组加一行 + 图标 import（`frontend/src/components/ToolboxPanel.vue:40-48`）。无 panelIconMap 改动（该 map 是一级面板用，`frontend/src/components/ActivityBar.vue:448`）。
- 工具箱本身是第 4 个一级面板（`frontend/src/store/sidebarPanels.js:14`），本次不动一级面板。

### 2.2 外部二进制先例（音视频处理必须经 ffmpeg 外部进程）

- go.mod 无任何音视频库（`go.mod:7-19`），纯 Go 提取音频不现实；可行路径 = 调 ffmpeg 外部进程。
- rg 分发先例：不内嵌不随包，仅启动时 `exec.LookPath("rg")` 探测 PATH（`service/content_search.go:42,47-53`），缺失降级。
- 「配置路径优先 → LookPath 回退」先例：tessoa（`service/tessoa.go:12-20`）；多命令名枚举 LookPath：`service/chat_cli_discovery.go:43-55`。
- 仓库无统一「查找可执行文件」util 函数，各 service 直接用 LookPath。

### 2.3 长任务模式（仓库固定模式）

- service 持 `sinkHolder` + `opMu/cancels map`；registerCancel（键规范化、覆盖写）→ defer LIFO unregisterCancel（条目指针比对防误删）→ 取消错误经 `mapCancelError` 映射 `E_GIT_CANCELLED`（warning 中性）。样本：`service/pptx_split_service.go:60-136`、`service/git.go:43-46`。
- 进度事件：`<域>:progress`（载荷 map）+ 终态 `<域>:done`/`<域>:error`；取消只发 done 不发 error（`service/pptx_split_service.go:124,130,134`）。
- 事件出口：service 层统一 `emitEvent(s.eventSink(), ...)`（`service/event_sink.go:53-58`）。
- 新增带事件 service 须在 `web_serve.go` applySink 补 `SetEventSink` 行（现状 8 服务各一行，`web_serve.go:361-378`）；service 装配 2 处（`app_services.go:71,250` pptxSplitSvc 先例）。
- 前端消费先例：Promise reject + 事件双通道、进度写 ref、卸载注销闭包（`frontend/src/components/PptSplitPanel.vue:195-233,357-374,138-142`）。

### 2.4 跨层契约同步面

- App 方法先例：`app_pptx.go:21,31,38`（三方法薄委托 service；注释 12-14 行明示 wailsjs 三处同步契约）。
- wailsjs 为生成产物不入库，本实仓当前不存在——干净检出须先 `wails generate module`。
- model 导出 struct 先例（json tag 即前端契约）：`model/pptx.go:8-33`。
- RPCHiddenMethods 单点：`main.go:273`；纯桌面数据面方法须入清单；判定先例注释：`app_web_link.go:8`、`app_services.go:125`。
- 错误码四处同步：后端真相源 `model/app_error.go`（E_GIT_CANCELLED `:54`、E_ASSETS_CANCELLED `:103`）+ 前端 `frontend/src/utils/error.js`（ErrorCode `:10`、WARNING_CODES `:114`、分流判定 `:222`）。
- 具名 string 类型作绑定参数须手动补 `export type X = string`（AGENTS.md 关键规则，wails generate 不生成别名）。
- 新增设置段须走双单点规则：`AppSettings.EnsureAllDefaults()`（三处消费）+ `AppSettings.PrivateCopy()`（AGENTS.md 关键规则）。

### 2.5 文件对话框与产物输出

- 桌面模式对话框 = App 层薄封装 Wails runtime 三方法：OpenFileDialog/OpenDirectoryDialog/SaveFileDialog（`app_preview.go:40-75`，serve 无头模式由 `wailsRuntimeUnavailable` 前置拒绝）。
- 前端分流先例：PptSplitPanel catch 静默返回 + 手动输入路径兜底，不做 isBrowserChannel 预判（`frontend/src/components/PptSplitPanel.vue:205-219`）。
- 产物输出两先例：PPT 拆分 = 源文件同级同名文件夹后端自动定（`service/pptx_split.go:127-128`）；导出类 = 前端 SaveFileDialog 选路径后端只写指定路径（`app_asset_cart.go:48`）。
- 文件树刷新统一出口：`frontend/src/components/FileTreePanel.vue:1223`（refreshAfterFileOp），Home.vue 调用点 `:797,818`；PptSplitPanel 未接树刷新。

## 3. 用户故事

- 作为开发者，我希望在工具箱里选择一个视频文件并一键提取其音频轨为独立音频文件，以便不必安装/记忆 ffmpeg 命令即可完成音轨提取。
- 作为开发者，我希望提取过程有状态反馈且可取消，以便长视频转码时可以中断并知道当前状态。
- 作为开发者，我希望在工具无法找到 ffmpeg 时得到明确的错误提示与安装指引，以便自助恢复而不是面对无解释的失败。

## 4. 功能需求清单

| 编号 | 需求 | 优先级 | 验收摘要 |
| --- | --- | --- | --- |
| FR-01 | 工具箱新增「音频提取」工具入口（tools 数组第 8 项，新 Panel 组件经 `<component :is>` 切换） | 必须 | grep tools 数组含新工具 id；组件随切换挂载 |
| FR-02 | 选择视频文件：桌面模式走 OpenFileDialog（`app_preview.go` 先例），serve 无头模式对话框拒绝后走手动输入路径兜底 | 必须 | 双模式各可完成路径输入；对话框不可用时 UI 提供手输框 |
| FR-03 | 重编码模式：输出格式下拉 mp3/wav/aac/flac，默认 mp3；可选码率参数 | 必须 | 单测断言命令构造按格式/码率生成对应 ffmpeg 参数 |
| FR-04 | 无损拷贝模式：`-vn -acodec copy` 抽轨，秒级完成 | 必须 | 单测断言拷贝模式命令参数；产出文件可被 ffmpeg 识别 |
| FR-05 | ffmpeg 定位：设置段配置路径优先 → `exec.LookPath("ffmpeg")` 回退；双失败返回明确错误码（warning 级）并在面板给出安装指引文案 | 必须 | 注入式单测覆盖三态（配置命中/PATH 命中/双失败） |
| FR-06 | 输出路径：前端 SaveFileDialog 选定（桌面），默认值 = 源文件同级 `<主干>.<格式>`；serve 模式手输兜底 | 必须 | 产物落点 = 用户选定路径；默认值推导单测 |
| FR-07 | 长任务与取消：遵循仓库固定模式（`<域>:progress/done/error` 事件三件套、registerCancel/unregisterCancel、取消映射 `E_GIT_CANCELLED` 只发 done） | 必须 | 事件链与取消路径单测；applySink 注册行存在 |
| FR-08 | 契约同步：App 方法、model struct、wailsjs 三处、错误码四处、app_services 装配两处、applySink 一处、设置段双单点，全部按 AGENTS.md 关键规则同步 | 必须 | 各同步点 grep 核对（见验收标准） |

## 5. 验收标准

<!-- 每条证据命令须编写期实跑确认后方可随 PRD 确认；命令形态中的占位（如事件域前缀、service 文件名）在 design 定案后回填再实跑。 -->

1. **工具入口注册**：`grep -n "audioExtract\|音频提取" frontend/src/components/ToolboxPanel.vue` 命中 tools 数组新增条目；新 Panel 组件文件存在于 `frontend/src/components/`。
2. **ffmpeg 定位三态**：service 层单测覆盖「配置路径命中」「PATH 命中」「双失败返回错误码」三态；双失败错误码已在 `model/app_error.go` 与 `frontend/src/utils/error.js`（ErrorCode + 分流）四处同步，`grep -n <新错误码>` 各命中。
3. **命令构造**：单测断言重编码四格式 + 码率参数、拷贝模式 `-vn -acodec copy` 参数正确生成。
4. **取消语义**：ctx 预取消单测返回 `E_GIT_CANCELLED`（warning 级）；`grep -n "registerCancel\|unregisterCancel" <新 service 文件>` 命中。
5. **事件链与浏览器通道**：新 service 在 `web_serve.go` applySink 有 `SetEventSink` 行（`grep -n "SetEventSink" web_serve.go` 行数较现状 +1）；`app_services.go` 字段 + 构造两处命中。
6. **跨层契约**：`wails generate module` 后 wailsjs 三处（App.js/App.d.ts/models.ts）含新方法签名；具名 string 类型（若有）手动补别名。
7. **端到端产物**（集成测试，ffmpeg 可用环境）：对测试视频执行提取，产物文件存在、大小 > 0 且 `ffprobe` 识别为对应格式；ffmpeg 不可用环境该用例跳过并显式标注。
8. **回归门禁**：`go vet ./...`、`go test ./...`、`cd frontend && npm test` 全部通过。

## 6. 非目标范围

- 文件夹批量提取（对齐 PPT 拆分批量先例的能力，二期评估）。
- 精细百分比进度（解析 ffmpeg stderr `time=`），首版仅「处理中」状态 + 退出码判定。
- 音轨元信息预览（时长/编码/码率展示）与多音轨选择。
- 音频剪辑、压缩、混音等衍生处理能力。
- 视频转视频、视频压缩等非音频提取能力。
- ffmpeg 随包分发（涉及 GPL/LGPL 许可证合规评估，不做）。

## 7. 风险与依赖

- **ffmpeg 外部依赖**：工具可用性取决于用户环境。缓解：双级定位 + 明确错误码 + 安装指引文案；不随包分发的决策规避 GPL 合规风险。
- **集成测试环境依赖**：端到端产物验证（AC-7）需真实 ffmpeg；CI 环境若无 ffmpeg 须跳过并标注，单测以命令构造断言为主不依赖真实二进制。
- **取消进程回收**：ffmpeg 进程取消时须确保子进程被终止（对齐仓库取消模式 + 进程回收先例），避免僵尸进程；Windows 平台进程终止语义见 `docs/spec/process-management.md`（禁 taskkill SUCCESS 当已退出）。具体方案 design 阶段定。
- **无损拷贝兼容性**：`-acodec copy` 仅在源音轨编码与目标容器兼容时可用；失败时 ffmpeg 报错，UI 须将 stderr 摘要透出（错误信息透出先例：拼 `ExitError.Stderr`，`docs/spec/process-management.md`）。
