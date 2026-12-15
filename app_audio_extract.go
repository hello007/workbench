package main

import (
	"context"

	"workbench/model"
)

// ===== 音频提取（工具箱） =====
//
// 委托 AudioExtractService：ffmpeg 外部进程提取视频音轨（重编码/无损拷贝双
// 模式）+ 取消注册表（进度事件、取消错误码映射在 service 层收敛）。跨层契约
// 见 docs/spec/cross-layer-contracts.md：新增 App 方法与 model 导出 struct 须
// 同步 frontend/wailsjs/ 三处（App.js / App.d.ts / models.ts）。
//
// 对浏览器访问通道全量开放，刻意不加入 main.go 的 RPCHiddenMethods（对齐
// PPT 拆分三方法先例：本地文件工具，浏览器模式经手输路径兜底可用）。

// ExtractAudio 提取视频文件的音频轨为独立音频文件（重编码或无损拷贝，参数
// 见 model.AudioExtractOptions）。输出路径由前端经 SaveFileDialog 选定（桌面）
// 或手动输入（浏览器模式）。提取为可取消长操作：进度经 audio-extract:progress
// 事件推送，终态经 audio-extract:done（成功与取消共用）/ audio-extract:error；
// 取消经 CancelAudioExtract，取消属预期拒绝（前端按 warning 中性提示，非 error）。
// ffmpeg 定位 = 设置页 ffmpegPath 配置优先 → PATH 探测回退，双失败返回
// E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND（warning，含安装指引）。
func (a *App) ExtractAudio(srcPath, outPath string, opts model.AudioExtractOptions) (model.AudioExtractResult, error) {
	configured := ""
	if a.settingsSvc != nil {
		if cfg, err := a.settingsSvc.Load(); err == nil && cfg != nil {
			configured = cfg.FfmpegPath
		}
	}
	return a.audioExtractSvc.Extract(context.Background(), srcPath, outPath, opts, configured)
}

// CancelAudioExtract 取消指定源文件的在途音频提取。返回是否命中在途操作；
// 无在途操作时幂等返回 false。
func (a *App) CancelAudioExtract(srcPath string) bool {
	return a.audioExtractSvc.Cancel(srcPath)
}
