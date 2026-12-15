# 会话日志：工具箱：视频音频提取

## 2026-12-15T17:56:10+08:00 归档收口

- 操作人：liuyang
- 任务：2026-12-15-toolbox-video-audio-extract 工具箱：视频音频提取
- 状态：done（验收通过于 2026-12-15T17:52:00+08:00，by aof-verifier）
- 关联提交：`7be01533`
- 归档位置：tasks/archive/2026-12/2026-12-15-toolbox-video-audio-extract

### 本次做了什么

- 工具箱新增第 8 个工具「音频提取」：ffmpeg 外部进程提取视频音轨，重编码（mp3/wav/aac/flac + mp3/aac 码率）与无损拷贝（`-vn -c:a copy`）双模式；输出路径 SaveFileDialog + 手输兜底，手输路径经 `CheckFileExists` + `ElMessageBox` 覆盖确认。
- ffmpeg 双级定位（设置页 `FfmpegPath` 配置优先 → `exec.LookPath` 回退，对齐 tessoa 先例；顶层标量字段双单点零改动）；不随包分发规避 GPL 合规。
- 长任务仓库固定模式全套落地：`audio-extract:progress/done/error` 三件套 + registerCancel/unregisterCancel + 独立取消码 `E_AUDIO_EXTRACT_CANCELLED`（对齐 E_ASSETS_CANCELLED 模式，确立「新增业务域默认独立取消码」方向）；取消只发 done 不发 error。
- 契约同步面零遗漏：app_services 装配 2 处、applySink 1 行、错误码四处、wailsjs 三处生成核对、RPCHiddenMethods 判定不入清单（对齐 PPT 拆分先例）。
- 测试：service 单测 24 用例（命令构造/定位三态/校验/取消/失败/事件载荷，端到端用例无 ffmpeg 环境显式 skip）；前端 24 + E2E 3 用例；回归 go test 7 包、npm test 138 文件全绿。
- 沉淀 2 条：logging-and-errors.md（错误码表四码 + 新域取消码取向）、e2e-testing.md §5.5（EP 2.14 el-select 禁用态 class 落内层 wrapper，E2E 两次假失败后实跑修正）。

### 遗留项

- 端到端产物验证（AC-7）在本机无 ffmpeg 环境未实跑（显式 skip），首次在有 ffmpeg 的环境跑 `go test ./service/ -run TestAudioExtractRealFfmpegIntegration -v` 须核对通过。
- `ToolboxPanel.spec.js` 硬编码工具名单与 tools 数组不同源（本次 7→8 手工同步 5 处才恢复绿）——与既有「组件单测硬编码侧边栏名单」欠账同族，已并入 TEMP-MEM-activeContext.md 记录，待统一决策同源化方案。
