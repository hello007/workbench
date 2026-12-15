package model

// 音频提取（工具箱「音频提取」）契约 struct。
//
// 全部字段用内置 string/bool（不定义 type X string 具名类型）：wails generate
// 不为具名 string 在 models.ts 生成 `export type X = string` 别名，npm run build
// 会报 MISSING_EXPORT（vitest 不报，易漏），见 docs/spec/process-management.md
// mode 字段同款决策。字段 json tag 即前端契约，变更须同步 frontend/wailsjs/
// 三处（App.js / App.d.ts / models.ts）。

// 音频提取模式常量（AudioExtractOptions.Mode 取值）。
const (
	// AudioExtractModeTranscode 重编码为通用格式（Format 指定目标编码器）。
	AudioExtractModeTranscode = "transcode"
	// AudioExtractModeCopy 无损拷贝原音轨（仅源音轨编码与目标容器兼容时可用；
	// 不兼容时 ffmpeg 报错，错误消息透出引导改用重编码模式）。
	AudioExtractModeCopy = "copy"
)

// AudioExtractOptions 音频提取参数。
type AudioExtractOptions struct {
	// Mode 提取模式：transcode（重编码）/ copy（无损拷贝）。
	Mode string `json:"mode"`
	// Format 输出格式：mp3/wav/aac/flac（两种模式均消费——输出容器由输出文件
	// 扩展名与 Format 共同确定，copy 模式源音轨与容器不兼容时执行失败）。
	Format string `json:"format"`
	// Bitrate 音频码率（如 "192k"）；仅 transcode 模式且 Format 为 mp3/aac 时
	// 消费（wav/flac 无损编码无码率概念），空串 = 编码器默认码率。
	Bitrate string `json:"bitrate"`
}

// AudioExtractResult 音频提取结果。
type AudioExtractResult struct {
	// OutputPath 产物音频文件绝对路径（= 传入 outPath）。
	OutputPath string `json:"outputPath"`
	// Copied 是否无损拷贝模式（true = copy 模式秒级完成，false = 转码）。
	Copied bool `json:"copied"`
}
