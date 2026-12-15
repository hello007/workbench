package service

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"workbench/model"
)

// 音频提取事件名（工具箱「音频提取」，ffmpeg 外部进程提取视频音轨）。
const (
	audioExtractProgressEvent = "audio-extract:progress" // 开始提取（载荷 {srcPath, phase}）
	audioExtractDoneEvent     = "audio-extract:done"     // 终态·成功/取消（载荷 {srcPath, outPath}；取消也发 done 不发 error，对齐 PptxSplitService 取消语义）
	audioExtractErrorEvent    = "audio-extract:error"    // 终态·执行失败（载荷 {srcPath, message}）
)

// stderrTailMax 错误消息携带的 ffmpeg stderr 尾部摘要上限（字节）。
// 转码日志可达数十 KB（流信息 + 逐帧进度行），根因通常在末尾几行
// （编码器不兼容 / 输出不可写等），只取尾部避免错误消息爆炸。
const stderrTailMax = 4096

// ErrAudioExtractCancelled 音频提取被用户取消（对齐 ErrAssetsCancelled 模式：
// 独立业务域建独立中性取消 sentinel，前端按 E_AUDIO_EXTRACT_CANCELLED 走
// warning 中性提示，非 error 误报）。
var ErrAudioExtractCancelled = model.NewAppError(model.ErrCodeAudioExtractCancelled, "音频提取已取消")

// errFfmpegNotFound ffmpeg 双级定位失败（配置路径未配置/失效且 PATH 探测无果）。
var errFfmpegNotFound = model.NewAppError(model.ErrCodeAudioExtractFfmpegNotFound,
	"未找到 ffmpeg。请在设置页配置 ffmpeg 路径，或将其安装后加入系统 PATH（https://ffmpeg.org）")

// ffmpegLookPath 包级变量注入 exec.LookPath，单测可替换 stub 探测环境依赖。
var ffmpegLookPath = exec.LookPath

// ffmpegSupportedFormats 支持的输出格式白名单（两种模式共用：输出容器由
// 输出文件扩展名与 Format 共同确定）。
var ffmpegSupportedFormats = map[string]bool{
	"mp3":  true,
	"wav":  true,
	"aac":  true,
	"flac": true,
}

// ffmpegTranscodeCodecs 重编码模式的目标音频编码器映射（-c:a 参数取值）。
var ffmpegTranscodeCodecs = map[string]string{
	"mp3":  "libmp3lame",
	"aac":  "aac",
	"wav":  "pcm_s16le",
	"flac": "flac",
}

// bitratePattern 码率格式校验（如 "192k"；非空时须为 1-4 位数字 + 可选 k 后缀，
// 防御性格式校验——参数经 exec.Command 参数数组传递不经 shell，无注入面，
// 校验目的为尽早拒绝笔误而非安全屏障）。
var bitratePattern = regexp.MustCompile(`^\d{1,4}k?$`)

// AudioExtractService 音频提取服务（工具箱「音频提取」）：ffmpeg 外部进程编排入口。
//
// 提取为长操作（docs/spec/logging-and-errors.md 取消链路契约）：Extract 内部
// 派生可取消 ctx 并登记取消注册表（键 = normalizeRepoKey(srcPath)，与
// GitService 取消注册表同键规范化语义），Cancel 从另一调用线命中在途操作；
// 取消错误映射 ErrAudioExtractCancelled（E_AUDIO_EXTRACT_CANCELLED）。
// 进度/终态事件经 sinkHolder 出口推送（audio-extract:* 前缀）。
type AudioExtractService struct {
	sinkHolder // 事件出口持有器（audio-extract:* 事件推送），构造注入 + serve 模式经 SetEventSink 切换

	opMu    sync.Mutex              // 保护 cancels 的并发读写（职责对齐 GitService.opMu）
	cancels map[string]*cancelEntry // 源文件规范化路径 -> 在途提取注册条目（复用 git.go 的 cancelEntry，同包共享）
}

// NewAudioExtractService 创建音频提取服务。
// ctx 仅用于构造注入 Wails 桌面事件出口（PptxSplitService 同款构造注入模式；
// 允许 nil/Background——wailsEventSink 对非 Wails 上下文集中防护静默跳过）。
func NewAudioExtractService(ctx context.Context) *AudioExtractService {
	s := &AudioExtractService{}
	s.SetEventSink(NewWailsEventSink(ctx))
	return s
}

// resolveFfmpegExecutable ffmpeg 可执行文件双级定位（对齐 resolveTessoaExecutable
// 先例）：配置路径非空且存在非目录文件 → 直接使用；否则 exec.LookPath("ffmpeg")
// 搜索 PATH。双失败返回 E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND（warning 引导级，
// 消息含安装指引，前端按 code 分流展示）。
func resolveFfmpegExecutable(configured string) (string, error) {
	if configured != "" {
		if info, err := os.Stat(configured); err == nil && !info.IsDir() {
			return configured, nil
		}
	}
	path, err := ffmpegLookPath("ffmpeg")
	if err != nil {
		return "", errFfmpegNotFound
	}
	return path, nil
}

// validateAudioExtractOptions 参数白名单校验：模式/格式非法或码率格式不匹配
// 返回 E_AUDIO_EXTRACT_INVALID_PARAMS（warning，前端表单已挡、后端防御保留）。
func validateAudioExtractOptions(opts model.AudioExtractOptions) error {
	if opts.Mode != model.AudioExtractModeTranscode && opts.Mode != model.AudioExtractModeCopy {
		return model.NewAppError(model.ErrCodeAudioExtractInvalidParams,
			fmt.Sprintf("提取模式非法：%q（仅支持 transcode/copy）", opts.Mode))
	}
	if !ffmpegSupportedFormats[opts.Format] {
		return model.NewAppError(model.ErrCodeAudioExtractInvalidParams,
			fmt.Sprintf("输出格式非法：%q（仅支持 mp3/wav/aac/flac）", opts.Format))
	}
	if opts.Bitrate != "" && !bitratePattern.MatchString(opts.Bitrate) {
		return model.NewAppError(model.ErrCodeAudioExtractInvalidParams,
			fmt.Sprintf("码率格式非法：%q（如 192k）", opts.Bitrate))
	}
	return nil
}

// buildFfmpegArgs 构造 ffmpeg 命令参数（纯函数，单测表驱动断言参数序列）：
//   - transcode：-y -i <src> -vn -c:a <codec> [-b:a <bitrate>] <out>；
//     Bitrate 仅 mp3/aac 消费（wav/flac 无损编码无码率概念，静默忽略）；
//   - copy：-y -i <src> -vn -c:a copy <out>。
//
// 输出容器由 outPath 扩展名确定，调用方保证与 opts.Format 一致（前端默认
// 文件名 = 源主干.格式）。
func buildFfmpegArgs(srcPath, outPath string, opts model.AudioExtractOptions) []string {
	args := []string{"-y", "-i", srcPath, "-vn", "-c:a"}
	if opts.Mode == model.AudioExtractModeCopy {
		args = append(args, "copy")
	} else {
		args = append(args, ffmpegTranscodeCodecs[opts.Format])
		if opts.Bitrate != "" && (opts.Format == "mp3" || opts.Format == "aac") {
			args = append(args, "-b:a", opts.Bitrate)
		}
	}
	return append(args, outPath)
}

// stderrTail 取 stderr 缓冲尾部摘要（超上限截尾，保留根因行）。
func stderrTail(buf *strings.Builder) string {
	msg := strings.TrimRight(buf.String(), "\r\n")
	if len(msg) > stderrTailMax {
		msg = msg[len(msg)-stderrTailMax:]
	}
	if msg == "" {
		return "无错误输出"
	}
	return msg
}

// registerCancel 登记在途提取的可取消入口。键经 normalizeRepoKey 规范化
// （filepath.Abs 归一，相对/绝对路径形式命中同键），对齐 GitService.registerCancel
// 单点语义：同键重复注册为覆盖写（后注册者在途，取消命中最新操作），注销经
// 条目指针比对不误删新注册项。
func (s *AudioExtractService) registerCancel(srcPath string, cancel context.CancelFunc) *cancelEntry {
	key := normalizeRepoKey(srcPath)
	entry := &cancelEntry{cancel: cancel}
	s.opMu.Lock()
	if s.cancels == nil {
		s.cancels = make(map[string]*cancelEntry)
	}
	s.cancels[key] = entry
	s.opMu.Unlock()
	return entry
}

// unregisterCancel 注销在途提取注册条目（defer LIFO 调用）。条目指针比对：
// 同键已被覆盖注册（新在途任务）时不误删新条目，对齐 GitService 同名方法。
func (s *AudioExtractService) unregisterCancel(srcPath string, entry *cancelEntry) {
	key := normalizeRepoKey(srcPath)
	s.opMu.Lock()
	if cur, ok := s.cancels[key]; ok && cur == entry {
		delete(s.cancels, key)
	}
	s.opMu.Unlock()
}

// Cancel 取消指定源文件的在途提取（从另一调用线命中）。返回是否命中在途
// 操作；无在途操作时幂等返回 false。命中即摘除注册条目并触发 cancel——
// 与 unregisterCancel 的指针比对互不冲突：先摘除后注销时 unregister 的
// delete 因条目已不在 map 而空操作。
func (s *AudioExtractService) Cancel(srcPath string) bool {
	key := normalizeRepoKey(srcPath)
	s.opMu.Lock()
	entry, ok := s.cancels[key]
	if ok {
		delete(s.cancels, key)
	}
	s.opMu.Unlock()
	if !ok {
		return false
	}
	entry.cancel()
	return true
}

// Extract 提取视频文件的音频轨为独立音频文件：调用 ffmpeg 外部进程完成
// 重编码或无损拷贝（参数形态见 buildFfmpegArgs）。阻塞至 ffmpeg 退出；
// 取消经 Cancel（另一调用线）触发，ctx 取消同样生效。
//
// 事件序列：audio-extract:progress（开始）→ audio-extract:done（成功与取消
// 共用终态，取消不发 error，对齐 PptxSplitService 取消语义）/ audio-extract:error
// （执行失败）。取消返回 ErrAudioExtractCancelled（E_AUDIO_EXTRACT_CANCELLED，
// warning 中性提示）；失败返回 E_AUDIO_EXTRACT_FAILED（message 含 stderr 尾部
// 摘要，无损拷贝容器不兼容等场景引导改用重编码模式）。
func (s *AudioExtractService) Extract(ctx context.Context, srcPath, outPath string, opts model.AudioExtractOptions, configuredFfmpegPath string) (model.AudioExtractResult, error) {
	if err := validateAudioExtractOptions(opts); err != nil {
		return model.AudioExtractResult{}, err
	}
	// ctx 已取消直接返回（含「取消竞态发生在定位/执行前」形态，对齐取消单测
	// 稳定构造：预取消 ctx 在 Start 前命中，不依赖 ffmpeg 是否真实存在）。
	if ctx.Err() != nil {
		return model.AudioExtractResult{}, ErrAudioExtractCancelled
	}
	ffmpegPath, err := resolveFfmpegExecutable(configuredFfmpegPath)
	if err != nil {
		return model.AudioExtractResult{}, err
	}

	extractCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	entry := s.registerCancel(srcPath, cancel)
	defer s.unregisterCancel(srcPath, entry)

	emitEvent(s.eventSink(), audioExtractProgressEvent, map[string]any{
		"srcPath": srcPath,
		"phase":   "extracting",
	})

	var stderrBuf strings.Builder
	cmd := exec.CommandContext(extractCtx, ffmpegPath, buildFfmpegArgs(srcPath, outPath, opts)...)
	cmd.Stderr = &stderrBuf
	runErr := cmd.Run()

	// 失败分支先判 ctx 取消再判命令错误（对齐 searchWithRipgrep 收口：取消与
	// 被杀进程的非零退出码外观一致，ctx 判定才能区分取消与真失败；被杀进程
	// 的 runErr 形态随平台与 Go 版本差异不稳定，不参与取消判定）。
	if runErr != nil {
		if extractCtx.Err() != nil || ctx.Err() != nil {
			emitEvent(s.eventSink(), audioExtractDoneEvent, map[string]any{
				"srcPath": srcPath,
				"outPath": "",
			})
			return model.AudioExtractResult{}, ErrAudioExtractCancelled
		}
		message := fmt.Sprintf("音频提取失败（%s → %s）：%s；无损拷贝模式要求源音轨编码与目标容器兼容，不兼容时请改用重编码模式",
			filepath.Base(srcPath), filepath.Base(outPath), stderrTail(&stderrBuf))
		emitEvent(s.eventSink(), audioExtractErrorEvent, map[string]any{
			"srcPath": srcPath,
			"message": message,
		})
		return model.AudioExtractResult{}, model.WrapAppError(model.ErrCodeAudioExtractFailed, message, runErr)
	}

	emitEvent(s.eventSink(), audioExtractDoneEvent, map[string]any{
		"srcPath": srcPath,
		"outPath": outPath,
	})
	return model.AudioExtractResult{
		OutputPath: outPath,
		Copied:     opts.Mode == model.AudioExtractModeCopy,
	}, nil
}
