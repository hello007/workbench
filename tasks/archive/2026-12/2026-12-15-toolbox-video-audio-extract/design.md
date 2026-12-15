# 设计：工具箱：视频音频提取

> 任务：2026-12-15-toolbox-video-audio-extract ｜ 状态：designing ｜ 确认命令：`/aof-approve design`（确认后解锁实现计划编制）

> 显式引用 PRD（任务 2026-12-15-toolbox-video-audio-extract）核心结论：本设计覆盖 FR-01～FR-08 全部需求；关键决议沿用 PRD 已决策 D1（ffmpeg 配置路径优先 → PATH 回退，不随包分发）、D2（重编码 + 无损拷贝双模式）、D3（SaveFileDialog 选输出路径）、D4（MVP 圈定：单文件、粗粒度进度、无元信息预览）。范围与 PRD §4/§6 严格一致。

## 1. 范围边界

**覆盖**（对齐 PRD FR 编号）：

- FR-01：工具箱第 8 个工具「音频提取」（id `audioExtract`），新 `AudioExtractPanel.vue` 经 `<component :is>` 切换。
- FR-02：源文件选择——桌面 OpenFileDialog / serve 手输兜底（对齐 `PptSplitPanel.vue:205-219` 先例）。
- FR-03/FR-04：双模式命令构造（转码四格式 + 码率；`-vn -acodec copy`）。
- FR-05：ffmpeg 双级定位（`model/settings.go` 新顶层字段 `FfmpegPath` → LookPath 回退）；双失败报新错误码 `E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND`（warning）+ 面板安装指引。
- FR-06：输出路径 SaveFileDialog（桌面）+ 手输兜底；手输路径已存在时前端 ElMessageBox 确认覆盖。
- FR-07：长任务固定模式：`audio-extract:progress/done/error` 事件三件套 + registerCancel/unregisterCancel + 取消映射新码 `E_AUDIO_EXTRACT_CANCELLED`（warning，只发 done 不发 error，对齐 `service/pptx_split_service.go:106-116` 注释语义）。
- FR-08：全套契约同步（§2 列明全部点位）。

**排除**：PRD §6 非目标全部条目（批量、精细百分比、元信息预览、剪辑压缩、随包分发等）。

## 2. 接口与数据契约

### 2.1 设置项（ffmpeg 路径）

- `model/settings.go` AppSettings **顶层标量字段**（非指针段，对齐 TessoaPath/ObsidianPath 先例）：

```go
FfmpegPath string `json:"ffmpegPath"` // ffmpeg 可执行文件自定义路径，留空表示未配置（音频提取时优先使用，未配置回退 PATH 探测）
```

- 标量字段零值即默认（空 = 未配置），**不进** `EnsureAllDefaults()` / `PrivateCopy()`（对齐 TessoaPath 现状，两单点零改动）。
- 读取链：App 层经 SettingsService.GetSettings 读 `FfmpegPath` 传入 service（对齐 tessoa configured 传参模式，`service/tessoa.go:12-20`）。
- 前端同步：`frontend/src/components/SettingsPanel.vue` 外部工具路径区块加 `ffmpegPath` 输入框（`:63,70` obsidianPath/tessoaPath 同款模式，onSettingsChange 整体保存）；前端 settings store 透传字段对齐 tessoaPath 全链。

### 2.2 model 契约（`model/audio.go` 新文件）

```go
// 提取模式
const (
    AudioExtractModeTranscode = "transcode" // 重编码为通用格式
    AudioExtractModeCopy      = "copy"      // 无损拷贝原音轨
)

type AudioExtractOptions struct {
    Mode    string `json:"mode"`    // transcode/copy
    Format  string `json:"format"`  // mp3/wav/aac/flac
    Bitrate string `json:"bitrate"` // 如 "192k"；仅 mp3/aac 消费，空 = 编码器默认
}

type AudioExtractResult struct {
    OutputPath string `json:"outputPath"` // 产物绝对路径
    Copied     bool   `json:"copied"`     // 是否无损拷贝模式
}
```

- 字段全部用内置 `string`/`bool`，**不用具名 string 类型**，规避 wails generate 不生成 models.ts 别名的坑（AGENTS.md 关键规则）。
- 校验在后端：Mode/Format/Bitrate 白名单校验，非法值返回 `E_AUDIO_EXTRACT_INVALID_PARAMS`（warning）。

### 2.3 App 方法（`app_audio_extract.go` 新文件，薄委托对齐 `app_pptx.go:21,31,38` 模式）

```go
// 提取音频：长任务，事件 audio-extract:progress/done/error
func (a *App) ExtractAudio(srcPath, outPath string, opts model.AudioExtractOptions) (model.AudioExtractResult, error)
// 取消提取：按源路径取消在册任务，返回是否命中
func (a *App) CancelAudioExtract(srcPath string) bool
```

- RPCHiddenMethods 判定：对齐 PPT 拆分先例（本地文件工具，浏览器通道开放可用，PptSplitPanel 在 serve 模式手输兜底即为证据），**不加入** `main.go:273` 清单；实现时核对全清单后维持。
- wailsjs 三处同步（App.js/App.d.ts/models.ts）：桌面仓库先 `wails generate module` 生成，逐处核对新增签名；models.ts 增 `AudioExtractOptions`/`AudioExtractResult` interface。

### 2.4 service 契约（`service/audio_extract.go` 新文件）

```go
type AudioExtractService struct {
    sinkHolder          // 事件出口（对齐 PptxSplitService）
    opMu    sync.Mutex
    cancels map[string]*cancelEntry
}

func (s *AudioExtractService) Extract(ctx context.Context, srcPath, outPath string, opts model.AudioExtractOptions, configuredFfmpegPath string) (model.AudioExtractResult, error)
func (s *AudioExtractService) Cancel(srcPath string) bool
```

- **ffmpeg 定位**：`resolveFfmpegExecutable(configured string) (string, error)` 纯函数对齐 `resolveTessoaExecutable`——configured 非空且存在非目录文件 → 用之；否则 `exec.LookPath("ffmpeg")`；双失败返回 `E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND`。LookPath 以包级变量 `ffmpegLookPath = exec.LookPath` 注入可测。
- **命令构造**（`buildFfmpegArgs(srcPath, outPath string, opts model.AudioExtractOptions) []string` 纯函数）：
  - transcode：`-y -i <src> -vn -c:a <codec> [-b:a <bitrate>] <out>`；codec 映射 mp3→`libmp3lame`、aac→`aac`、flac→`flac`、wav→`pcm_s16le`；Bitrate 仅 mp3/aac 透传。
  - copy：`-y -i <src> -vn -c:a copy <out>`。
- **执行编排**（对齐 `service/pptx_split_service.go:117-136` 模式）：`ctx` 派生 + `registerCancel`（键 `normalizeRepoKey(srcPath)`）+ `defer` unregisterCancel + `exec.CommandContext(ctx, ffmpegPath, args...)`，`stderr` 收集取尾部 4KB 摘要。
- **退出语义**：ctx.Err() != nil → 取消（E_AUDIO_EXTRACT_CANCELLED，发 done 不发 error）；exit != 0 → `E_AUDIO_EXTRACT_FAILED`（message 含 stderr 摘要）；exit == 0 → 成功。
- **事件**：`audio-extract:progress`（载荷 `{srcPath, phase:"extracting"}`，开始时发一次）→ 终态 `audio-extract:done`（载荷 `{srcPath, outPath}`）/ `audio-extract:error`（载荷 `{srcPath, message}`）；经 `emitEvent(s.eventSink(), ...)`（`service/event_sink.go:53-58`）。
- **装配**：`app_services.go` 字段 + 构造 2 处（`:71,250` 先例）；`web_serve.go` applySink 补 1 行 SetEventSink（`:361-378` 现状 8 行后追加）；构造纯 new，无生命周期副作用。

### 2.5 错误码（四处同步）

| 错误码 | 语义 | 级别 |
| --- | --- | --- |
| `E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND` | 配置路径与 PATH 均未找到 ffmpeg | warning |
| `E_AUDIO_EXTRACT_CANCELLED` | 提取被用户取消（对齐 `E_ASSETS_CANCELLED` 模式，`model/app_error.go:103`） | warning |
| `E_AUDIO_EXTRACT_FAILED` | ffmpeg 执行失败（message 携 stderr 摘要） | error |
| `E_AUDIO_EXTRACT_INVALID_PARAMS` | 模式/格式/码率非法 | warning |

- 后端 `model/app_error.go`（E_<域>_<状态> 常量表）+ 前端 `frontend/src/utils/error.js`（ErrorCode `:10` 区域 + WARNING_CODES `:114` Set + 分流 `:222`），共四处。

### 2.6 前端 Panel（`frontend/src/components/AudioExtractPanel.vue` 新文件）

- 表单：源文件路径（OpenFileDialog 浏览 + 手输兜底）、模式 radio（转码默认/拷贝）、格式 select（四格式，拷贝模式保持可选——容器不兼容时由 stderr 错误引导换转码）、码率 select（128k/192k/256k/320k，仅 mp3/aac 启用，其余禁用）、输出路径（SaveFileDialog + 手输兜底，默认文件名 = 源主干.格式）。
- 操作：开始提取 / 取消（调 `CancelAudioExtract`）；状态区渲染 progress/done/error 事件载荷。
- 事件监听：`EventsOn` 返回闭包注销（`PptSplitPanel.vue:138-142,357-374` 先例）；卸载时 `CancelAudioExtract` 不自动调用（任务可后台继续，仅注销监听——对齐 PptSplitPanel 语义）。
- 对话框调用 try-catch 静默 + 手输兜底（serve 无头守卫先例 `app_preview.go:40-75`）。
- 手输输出路径已存在 → ElMessageBox.confirm 确认覆盖；SaveFileDialog 自带覆盖确认。
- 产物不接文件树刷新（落点由用户任意指定，对齐 PptSplitPanel 现状）。

## 3. 关键技术取舍

| 取舍点 | 候选 | 选择与理由 |
| --- | --- | --- |
| ffmpeg 定位实现 | ① 独立 service 字段自探测 ② 对齐 tessoa resolveTessoaExecutable 纯函数 + configured 传参 | 选 ②：与仓库唯一「配置优先→PATH 回退」先例同构，纯函数可测；不做多命令名枚举（`chat_cli_discovery.go` 模式）——ffmpeg 命令名唯一，无 shim 嵌套问题 |
| 取消错误码 | ① 复用 E_GIT_CANCELLED（pptx 拆分先例）② 新码 E_AUDIO_EXTRACT_CANCELLED（assets 先例 `model/app_error.go:103`） | 选 ②：较新的 assets 先例表明独立业务域建独立中性取消码是现行方向；语义自解释不依赖 Git 语境；前端分流文案可定制 |
| stderr 处理 | ① 流式透传（可解析 time= 做进度）② 收集缓冲取尾部摘要 | 选 ②：D4 决议不做精细进度，流式解析成本不进 MVP；尾部摘要足够定位失败原因 |
| 进程终止 | ① CommandContext 自动 Kill ② 手工 Job 对象绑定 | 选 ①：ffmpeg 单进程无子进程树（对比终端 shell 场景），Go CommandContext 在 Windows 走 TerminateProcess 即可；不引入 conpty/Job 复杂度 |
| 设置项形态 | ① 独立指针设置段 ② AppSettings 顶层标量字段 | 选 ②：对齐 TessoaPath/ObsidianPath/DiffToolPath 现有先例——单路径字符串配置无多字段默认值需求，零值即默认，双单点零改动 |
| 拷贝模式格式列表 | ① 按源容器动态推导可用容器 ② 固定四格式 + 失败透出引导 | 选 ②：动态推导需解析源音轨编码（引入 ffprobe 依赖），MVP 不做；失败错误透出 stderr 摘要 + UI 引导换转码模式 |

## 4. 外部依赖

- **ffmpeg**：用户自备外部二进制（双级定位），无版本硬约束（转码/拷贝参数为 ffmpeg 多年稳定接口）；不随包分发（D1 决议，规避 GPL 合规）。集成测试用本机 ffmpeg 生成 fixture（`-f lavfi` 合成测试视频），缺失环境 `t.Skip` 显式跳过。
- **Go 标准库** `os/exec`：CommandContext + LookPath，零新第三方依赖（go.mod 不变）。
- **Element Plus** 既有组件（el-input/el-radio/el-select/el-button/ElMessageBox），零新依赖。

## 5. 兼容与迁移

- **向后兼容**：新增顶层设置字段 `ffmpegPath`——老配置 JSON 无此键解析为空串（零值即默认），无迁移动作；model/ 新 struct 为纯增量；错误码纯增量。
- **无存量数据迁移**：无 data/ 持久化文件、无 DB schema 变更。
- **浏览器通道**：App 方法不进 RPCHiddenMethods，浏览器模式与桌面模式行为一致（对话框不可用走手输兜底）。
- **灰度开关**：不需要——新工具纯增量入口，不影响既有工具。

## 6. 回滚方案

- 纯增量功能，回滚 = 移除工具箱 tools 数组条目（前端入口消失，后端代码无副作用）。
- 设置字段 `ffmpegPath` 残留无害（无消费方）；错误码残留无害。
- 无数据回滚需求（产物为用户目录音频文件，删除由用户自理）。
- 回退粒度：单次 `git revert` 提交即可整体摘除。

## 7. 测试策略

**分层**：

1. **后端单测**（`service/audio_extract_test.go`，对齐 testutil 辅助规则）：
   - `buildFfmpegArgs` 纯函数表驱动：四格式 × 有无码率 × 拷贝模式，断言参数序列逐项相等。
   - `resolveFfmpegExecutable` 三态：配置命中（tempfile 注入）/配置缺失走 `ffmpegLookPath` 注入 stub 命中/双失败返回 `E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND`。
   - 参数校验：非法 Mode/Format/Bitrate 返回 `E_AUDIO_EXTRACT_INVALID_PARAMS`。
   - 取消语义：`ctx` 预取消 → 返回 `E_AUDIO_EXTRACT_CANCELLED`（errors.As 断言 AppError.Code）。
   - ffmpeg stub（.bat/sh 脚本模拟退出码与 stderr）覆盖 exit != 0 → `E_AUDIO_EXTRACT_FAILED`。
   - 事件链：注入 fake EventSink 断言 progress/done/error 序列与载荷。
2. **后端集成**（环境 ffmpeg 可用时执行，缺失 `t.Skip`）：`-f lavfi` 生成 2s 测试视频 → 转码 mp3 / 拷贝到 mkv → 产物存在且 `ffprobe` 识别（或 exit 0 + 大小 > 0）。
3. **前端单测**（`AudioExtractPanel.spec.js`）：表单联动（拷贝/无损格式下码率禁用）、事件三件套消费与闭包注销、错误码分流（mock App 方法 reject AppError）、对话框 catch 静默手输兜底、手输覆盖 confirm。
4. **E2E**：工具箱切换到音频提取 → mock `ExtractAudio` 成功/失败两流（mock 数据对齐 `model.AudioExtractResult` 真实形状，进 `wails-mock-defaults.js`）；spec 归入既有 e2e 目录结构（新目录须同步 vitest `test.exclude`）。

### 7.1 确定性验证清单

| 检查项 | 命令 | 预期 | 是否强制 |
| --- | --- | --- | --- |
| cmd-args 单测 | `go test ./service/ -run TestBuildFfmpegArgs -v` | exit=0，全部 PASS | 是 |
| ffmpeg 定位三态单测 | `go test ./service/ -run TestResolveFfmpegExecutable -v` | exit=0，全部 PASS | 是 |
| 取消与失败语义单测 | `go test ./service/ -run TestAudioExtractCancel -v` | exit=0，全部 PASS | 是 |
| 后端全量回归 | `go vet ./...` | exit=0 | 是 |
| 后端全量回归 | `go test ./...` | exit=0 | 是 |
| 前端单测 | `cd frontend && npm test -- --run AudioExtractPanel` | exit=0，全部 PASS | 是 |
| 前端全量回归 | `cd frontend && npm test` | exit=0 | 是 |
| 契约同步核对 | `grep -c "ExtractAudio\|CancelAudioExtract" frontend/wailsjs/go/app/App.js` | 输出 ≥2（生成产物，CI 先 wails generate module） | 是 |
| 错误码四处同步 | `grep -rc "E_AUDIO_EXTRACT_CANCELLED" model/app_error.go frontend/src/utils/error.js` | 两文件各 ≥1 命中 | 是 |
| 装配同步核对 | `grep -c "AudioExtractService" app_services.go web_serve.go` | 两文件各 ≥1 命中 | 是 |

> 注：7.1 各命令在实现完成后、送检前全部实跑核对；mock 依赖的 wailsjs 生成产物按 §2 前置链先执行 `wails generate module`。
