# 实现计划：工具箱：视频音频提取

> 任务：2026-12-15-toolbox-video-audio-extract ｜ 状态：designing ｜ 确认命令：`/aof-approve implement`（确认后进入 implementing，开始编码）

<!-- 前置：design.md 已确认。每一步必须有可验证的产出。 -->

## 1. 分步执行清单

| 步骤 | 内容 | 涉及文件 | 验证方式 | 预期产出 |
| --- | --- | --- | --- | --- |
| 1 | 后端契约层：model 新增 AudioExtractOptions/AudioExtractResult 与模式常量；AppSettings 加 `FfmpegPath` 顶层标量字段；错误码常量表加四个 `E_AUDIO_EXTRACT_*` | `model/audio.go`（新）、`model/settings.go`、`model/app_error.go` | `go build ./...` exit=0 | 契约 struct 与错误码就位 |
| 2 | service 层：`resolveFfmpegExecutable`（配置优先→`ffmpegLookPath` 注入回退）、`buildFfmpegArgs` 纯函数、Extract 编排（CommandContext + registerCancel/unregisterCancel + stderr 尾部摘要 + 事件三件套 + 取消映射）、Cancel | `service/audio_extract.go`（新） | `go build ./...` | service 主体完成，构造纯 new |
| 3 | service 测试：命令构造表驱动、定位三态（注入 stub）、参数校验、取消语义、stub 进程失败语义、fake EventSink 事件链；集成用例（ffmpeg 缺失 t.Skip） | `service/audio_extract_test.go`（新） | `go test ./service/ -run TestAudioExtract\|TestBuildFfmpegArgs\|TestResolveFfmpegExecutable -v` exit=0 | design §7.1 前三条检查项可跑通 |
| 4 | App 层与装配：ExtractAudio/CancelAudioExtract 薄委托方法（注释带 wailsjs 三处同步契约说明）；app_services 两处装配；web_serve.go applySink 补 SetEventSink 行；核对 main.go RPCHiddenMethods 维持不加入 | `app_audio_extract.go`（新）、`app_services.go`、`web_serve.go`、`main.go`（仅核对） | `go vet ./...` exit=0；grep 装配命中 | design §7.1 装配核对项可跑通 |
| 5 | wailsjs 同步：`wails generate module` 生成后核对 App.js/App.d.ts 新方法签名与 models.ts 两个 interface；如出现具名 string 缺别名手动补（本设计全内置类型，预期零补） | `frontend/wailsjs/`（生成产物） | grep ExtractAudio ≥2 命中（design §7.1） | 前端绑定可调用 |
| 6 | 前端错误码与设置透传：error.js 四处同步（ErrorCode + WARNING_CODES + 分流）；settings store 透传 ffmpegPath；SettingsPanel 外部工具路径区块加 ffmpegPath 输入框 | `frontend/src/utils/error.js`、`frontend/src/store/settings.js`、`frontend/src/components/SettingsPanel.vue` | grep E_AUDIO_EXTRACT_CANCELLED 两文件命中（design §7.1） | 错误分流与设置链路闭环 |
| 7 | Panel 与入口：AudioExtractPanel.vue（表单联动/双对话框 try-catch+手输/覆盖 confirm/事件闭包注销/取消按钮/安装指引文案）；ToolboxPanel tools 数组加第 8 项 + 图标 import | `frontend/src/components/AudioExtractPanel.vue`（新）、`frontend/src/components/ToolboxPanel.vue` | dev 启动手测切换挂载；组件单测先行通过 | 工具箱入口可用 |
| 8 | 前端单测：表单联动（拷贝/无损禁码率）、事件三件套消费与卸载注销、错误码分流、对话框 catch 兜底、手输覆盖 confirm | `frontend/src/components/AudioExtractPanel.spec.js`（新） | `npm test -- --run AudioExtractPanel` exit=0 | design §7.1 前端检查项可跑通 |
| 9 | E2E：wails-mock-defaults.js 补 ExtractAudio/CancelAudioExtract mock（对齐 model 真实形状，基础表必须登记防 vitest TypeError）；新 spec 平铺 `frontend/e2e/`（无新目录，vitest test.exclude 零改动） | `frontend/src/test/wails-mock-defaults.js`、`frontend/e2e/audio-extract.spec.js`（新） | `npm run e2e` 音频提取相关用例通过 | E2E 双流绿 |
| 10 | 全量回归：design §7.1 全部检查项实跑核对；确认 README.md 是否需更新（新功能入工具箱介绍） | — | `go vet ./...`、`go test ./...`、`cd frontend && npm test` 全 exit=0 | 回归门禁全绿 |

## 2. 涉及文件列表

- `model/audio.go`（新建）
- `model/settings.go`
- `model/app_error.go`
- `service/audio_extract.go`（新建）
- `service/audio_extract_test.go`（新建）
- `app_audio_extract.go`（新建）
- `app_services.go`
- `web_serve.go`
- `main.go`（仅核对 RPCHiddenMethods，预期零改动）
- `frontend/src/utils/error.js`
- `frontend/src/store/settings.js`
- `frontend/src/components/SettingsPanel.vue`
- `frontend/src/components/ToolboxPanel.vue`
- `frontend/src/components/AudioExtractPanel.vue`（新建）
- `frontend/src/components/AudioExtractPanel.spec.js`（新建）
- `frontend/src/test/wails-mock-defaults.js`（E2E 与 vitest 两张 mock 表单一数据源）
- `frontend/e2e/audio-extract.spec.js`（新建，平铺既有目录）
- `frontend/wailsjs/`（生成产物不入库，仅生成后核对）

## 3. 必读检查单

### 3.1 全局规范

- 未检测到规范目录

### 3.2 定位规范（targets 命中）

- `docs/agent-resources/conventions/coding-api-contracts.md` — 命中依据：targets `[api, transport, go]` ↔ 涉及文件 `model/audio.go`、`model/settings.go`、`app_audio_extract.go`（Go 契约与 Wails 绑定）（已读 2026-12-15；实物核对：工具箱存量 Panel 直调 wailsjs 为既有模式，AudioExtractPanel 对齐 PptSplitPanel 先例）
- `docs/agent-resources/conventions/coding-api-integration.md` — 命中依据：targets `[api, transport, router, util]` ↔ 涉及文件 `web_serve.go`（浏览器通道 applySink）、model 契约（已读 2026-12-15）
- `docs/agent-resources/conventions/coding-error-handling.md` — 命中依据：targets `[api, vue, store, composable]` ↔ 涉及文件 `frontend/src/utils/error.js`、AudioExtractPanel.vue（错误码分流）（已读 2026-12-15）
- `docs/agent-resources/conventions/coding-vue-style.md` — 命中依据：targets `[vue, store, composable]` ↔ 涉及文件 `frontend/src/components/AudioExtractPanel.vue`、`frontend/src/store/settings.js`、`frontend/src/components/SettingsPanel.vue`（已读 2026-12-15）
- `docs/agent-resources/conventions/project-boundaries.md` — 命中依据：targets `[vue, store, composable, transport, go, util]` ↔ 全部涉及文件（分层依赖方向）（已读 2026-12-15）
- `docs/agent-resources/conventions/process-build-quality.md` — 命中依据：targets `[package.json, config, go]` ↔ Go 回归门禁命令（无 lint 现状）（已读 2026-12-15）
- `docs/agent-resources/conventions/testing-strategy.md` — 命中依据：targets `[test]` ↔ `service/audio_extract_test.go`、`AudioExtractPanel.spec.js`（已读 2026-12-15；实物核对：组件 spec 同级放置非 __tests__，对齐存量惯例）

### 3.3 自主补录

- `docs/spec/app-services-assembly.md` — 补录理由：新增 service 装配两单点规则直接约束步骤 4（已读 2026-12-15）
- `docs/spec/logging-and-errors.md` — 补录理由：错误码四处同步、取消链路 registerCancel/mapCancelError 模式约束步骤 1/2/4（已读 2026-12-15；新增错误码六步含本 spec §4.3 表同步，收口时补行）
- `docs/spec/process-management.md` — 补录理由：外部进程终止语义与 ExitError.Stderr 拼接约束步骤 2（已读 2026-12-15）
- `docs/spec/e2e-testing.md` — 补录理由：E2E mock 单一数据源与 fixtures 约束步骤 9（已读 2026-12-15）
- `docs/spec/browser-channel.md` — 补录理由：新增带事件 service 须补 applySink SetEventSink 行（§2.5 钩子）约束步骤 4（已读 2026-12-15）

## 4. 验证命令

```bash
# 步骤级
go build ./...
go vet ./...
go test ./service/ -run "TestAudioExtract|TestBuildFfmpegArgs|TestResolveFfmpegExecutable" -v
wails generate module
cd frontend && npm test -- --run AudioExtractPanel

# 整体（design §7.1 全量）
go vet ./...
go test ./...
cd frontend && npm test
```

## 5. 回滚检查点

| 检查点 | 完成标志 | 回退方式 |
| --- | --- | --- |
| CP1 后端契约+service+测试（步骤 1-3） | `go test ./service/` 绿 | 未提交前 `git checkout -- model/ service/`；提交后 revert 单提交 |
| CP2 App 层+装配+生成（步骤 4-5） | `go vet ./...` + grep 命中 | 同上按文件回退 |
| CP3 前端全链（步骤 6-8） | `npm test` 绿 | 按文件回退；wailsjs 重新 generate 即净 |
| CP4 E2E+回归（步骤 9-10） | 全部门禁绿 | 单提交 revert 整体摘除（纯增量） |

## 6. 完成定义

- [ ] design §7.1 确定性验证清单全部检查项实跑通过（强制项 exit=0）
- [ ] FR-01～FR-08 全部落地：工具入口可切换、双模式命令构造正确、ffmpeg 三态定位、SaveFileDialog+手输兜底、事件三件套+取消语义、契约全同步面无遗漏
- [ ] AGENTS.md 关键规则核对：app-services-assembly 两处、错误码四处、wailsjs 三处、applySink 一处、RPCHiddenMethods 判定留痕
- [ ] 后端与前端全量回归命令 exit=0
- [ ] README.md 按需更新（工具箱功能介绍）已评估
- [ ] 提交不在本任务范围（由用户显式触发 /aof-commit）
