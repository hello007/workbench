package service

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"workbench/model"
	"workbench/util/testutil"
)

// TestBuildFfmpegArgs 命令构造表驱动：transcode 四格式编码器映射、码率仅
// mp3/aac 透传、copy 模式零转码参数（design §7.1 cmd-args 检查项）。
func TestBuildFfmpegArgs(t *testing.T) {
	cases := []struct {
		name string
		src  string
		out  string
		opts model.AudioExtractOptions
		want []string
	}{
		{
			name: "transcode_mp3_带码率",
			src:  `C:\v\a.mp4`, out: `C:\v\a.mp3`,
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3", Bitrate: "192k"},
			want: []string{"-y", "-i", `C:\v\a.mp4`, "-vn", "-c:a", "libmp3lame", "-b:a", "192k", `C:\v\a.mp3`},
		},
		{
			name: "transcode_mp3_无码率_走编码器默认",
			src:  "a.mp4", out: "a.mp3",
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3"},
			want: []string{"-y", "-i", "a.mp4", "-vn", "-c:a", "libmp3lame", "a.mp3"},
		},
		{
			name: "transcode_aac_带码率",
			src:  "a.mp4", out: "a.m4a",
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "aac", Bitrate: "256k"},
			want: []string{"-y", "-i", "a.mp4", "-vn", "-c:a", "aac", "-b:a", "256k", "a.m4a"},
		},
		{
			name: "transcode_wav_码率被忽略_无损无码率概念",
			src:  "a.mp4", out: "a.wav",
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "wav", Bitrate: "320k"},
			want: []string{"-y", "-i", "a.mp4", "-vn", "-c:a", "pcm_s16le", "a.wav"},
		},
		{
			name: "transcode_flac_码率被忽略",
			src:  "a.mp4", out: "a.flac",
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "flac", Bitrate: "128k"},
			want: []string{"-y", "-i", "a.mp4", "-vn", "-c:a", "flac", "a.flac"},
		},
		{
			name: "copy_无损拷贝_零转码参数",
			src:  "a.mp4", out: "a.mp3",
			opts: model.AudioExtractOptions{Mode: model.AudioExtractModeCopy, Format: "mp3"},
			want: []string{"-y", "-i", "a.mp4", "-vn", "-c:a", "copy", "a.mp3"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := buildFfmpegArgs(tc.src, tc.out, tc.opts)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("参数序列不符\n got=%v\nwant=%v", got, tc.want)
			}
		})
	}
}

// TestResolveFfmpegExecutable ffmpeg 双级定位三态（design §7.1 ffmpeg-locate
// 检查项）：配置命中 / 配置缺失走 PATH / 双失败报 E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND。
func TestResolveFfmpegExecutable(t *testing.T) {
	t.Run("配置路径命中_直接使用不探测PATH", func(t *testing.T) {
		configured := filepath.Join(t.TempDir(), "ffmpeg-stub.exe")
		testutil.WriteFile(t, configured, "stub")
		got, err := resolveFfmpegExecutable(configured)
		if err != nil {
			t.Fatalf("配置命中不应报错: %v", err)
		}
		if got != configured {
			t.Fatalf("期望使用配置路径 %s，got %s", configured, got)
		}
	})

	t.Run("配置为空_回退PATH探测命中", func(t *testing.T) {
		orig := ffmpegLookPath
		t.Cleanup(func() { ffmpegLookPath = orig })
		ffmpegLookPath = func(string) (string, error) { return `C:\tools\ffmpeg.exe`, nil }
		got, err := resolveFfmpegExecutable("")
		if err != nil {
			t.Fatalf("PATH 命中不应报错: %v", err)
		}
		if got != `C:\tools\ffmpeg.exe` {
			t.Fatalf("期望 PATH 命中结果，got %s", got)
		}
	})

	t.Run("配置失效且PATH无果_报FFMPEG_NOT_FOUND", func(t *testing.T) {
		orig := ffmpegLookPath
		t.Cleanup(func() { ffmpegLookPath = orig })
		ffmpegLookPath = func(string) (string, error) { return "", errors.New("not found") }
		// 配置路径指向不存在文件：Stat 失败须落回 PATH 探测（本用例探测也无果）
		_, err := resolveFfmpegExecutable(filepath.Join(t.TempDir(), "missing.exe"))
		var appErr *model.AppError
		if !errors.As(err, &appErr) {
			t.Fatalf("期望 AppError，got %T: %v", err, err)
		}
		if appErr.Code != model.ErrCodeAudioExtractFfmpegNotFound {
			t.Fatalf("期望 %s，got %s", model.ErrCodeAudioExtractFfmpegNotFound, appErr.Code)
		}
	})

	t.Run("配置路径为目录_视为未配置落回PATH", func(t *testing.T) {
		orig := ffmpegLookPath
		t.Cleanup(func() { ffmpegLookPath = orig })
		dir := t.TempDir()
		ffmpegLookPath = func(string) (string, error) { return "/path-from-lookup", nil }
		got, err := resolveFfmpegExecutable(dir)
		if err != nil || got != "/path-from-lookup" {
			t.Fatalf("目录配置应落回 PATH（got=%s err=%v）", got, err)
		}
	})
}

// TestValidateAudioExtractOptions 参数白名单校验（design §2.2）。
func TestValidateAudioExtractOptions(t *testing.T) {
	valid := model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3", Bitrate: "192k"}
	if err := validateAudioExtractOptions(valid); err != nil {
		t.Fatalf("合法参数不应报错: %v", err)
	}

	cases := []struct {
		name string
		opts model.AudioExtractOptions
	}{
		{"模式非法", model.AudioExtractOptions{Mode: "whatever", Format: "mp3"}},
		{"格式非法", model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "ogg"}},
		{"码率格式非法", model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3", Bitrate: "fast"}},
		{"空模式", model.AudioExtractOptions{Format: "mp3"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAudioExtractOptions(tc.opts)
			var appErr *model.AppError
			if !errors.As(err, &appErr) || appErr.Code != model.ErrCodeAudioExtractInvalidParams {
				t.Fatalf("期望 %s，got %v", model.ErrCodeAudioExtractInvalidParams, err)
			}
		})
	}

	if err := validateAudioExtractOptions(model.AudioExtractOptions{Mode: model.AudioExtractModeCopy, Format: "mp3"}); err != nil {
		t.Fatalf("copy 模式合法参数不应报错: %v", err)
	}
}

// TestAudioExtractCancel 取消语义（design §7.1 cancel-semantics 检查项）：
// ctx 预先 cancel（exec.CommandContext 对已取消 ctx 在 Start 前返回，无慢命令
// 依赖，docs/spec/logging-and-errors.md §9 取消单测稳定构造），提取返回
// E_AUDIO_EXTRACT_CANCELLED 且只发 done 不发 error（取消语义对齐 PptxSplitService）。
func TestAudioExtractCancel(t *testing.T) {
	svc := NewAudioExtractService(nil)
	sink := &fakeEventSink{}
	svc.SetEventSink(sink)

	ctx, cancel := context.WithCancel(context.Background())
	cancel() // 预取消

	src := filepath.Join(t.TempDir(), "video.mp4")
	out := filepath.Join(t.TempDir(), "audio.mp3")
	_, err := svc.Extract(ctx, src, out, model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3"}, "ffmpeg-anywhere")

	var appErr *model.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("期望 AppError，got %T: %v", err, err)
	}
	if appErr.Code != model.ErrCodeAudioExtractCancelled {
		t.Fatalf("期望 %s，got %s", model.ErrCodeAudioExtractCancelled, appErr.Code)
	}
	if !errors.Is(err, ErrAudioExtractCancelled) {
		t.Fatalf("取消 sentinel errors.Is 不命中: %v", err)
	}
	// 预取消（执行前命中）不发任何事件：progress 仅在定位成功后、执行开始时发；
	// 「运行中取消只发 done 不发 error」语义由 Extract 取消分支代码锚点
	// （service/audio_extract.go 取消分支仅 emitEvent done）保证，无 ffmpeg
	// 环境不做运行中取消的进程级构造（禁平台分叉测试共享）。
	if len(sink.calls) != 0 {
		t.Fatalf("预取消不应发任何事件，got %d 条", len(sink.calls))
	}

	// Cancel 后注册表已清空：再次 Cancel 幂等返回 false
	if svc.Cancel(src) {
		t.Fatal("已取消任务不应再次命中")
	}
}

// TestAudioExtractFailed 执行失败语义：ffmpeg 路径指向真实存在但不可执行的
// 文件（跨平台 Start 必失败且 ctx 未取消），返回 E_AUDIO_EXTRACT_FAILED 且
// message 含源文件名；事件序列 progress → error（无 done）。
func TestAudioExtractFailed(t *testing.T) {
	svc := NewAudioExtractService(nil)
	sink := &fakeEventSink{}
	svc.SetEventSink(sink)

	dir := t.TempDir()
	badFfmpeg := filepath.Join(dir, "not-executable.txt")
	testutil.WriteFile(t, badFfmpeg, "this is not an executable")
	src := filepath.Join(dir, "video.mp4")
	out := filepath.Join(dir, "audio.mp3")

	_, err := svc.Extract(context.Background(), src, out,
		model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3"}, badFfmpeg)

	var appErr *model.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("期望 AppError，got %T: %v", err, err)
	}
	if appErr.Code != model.ErrCodeAudioExtractFailed {
		t.Fatalf("期望 %s，got %s", model.ErrCodeAudioExtractFailed, appErr.Code)
	}
	if !strings.Contains(appErr.Message, filepath.Base(src)) {
		t.Fatalf("失败消息应含源文件标识: %s", appErr.Message)
	}
	assertAudioExtractEventSeq(t, sink, []string{audioExtractProgressEvent, audioExtractErrorEvent})
}

// TestAudioExtractFfmpegNotFound 事件面：双失败定位错误在事件推送前返回，
// 不产生任何事件（progress 仅在定位成功后发）。
func TestAudioExtractFfmpegNotFound(t *testing.T) {
	orig := ffmpegLookPath
	t.Cleanup(func() { ffmpegLookPath = orig })
	ffmpegLookPath = func(string) (string, error) { return "", errors.New("not found") }

	svc := NewAudioExtractService(nil)
	sink := &fakeEventSink{}
	svc.SetEventSink(sink)

	_, err := svc.Extract(context.Background(), "a.mp4", "a.mp3",
		model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3"}, "")
	var appErr *model.AppError
	if !errors.As(err, &appErr) || appErr.Code != model.ErrCodeAudioExtractFfmpegNotFound {
		t.Fatalf("期望 %s，got %v", model.ErrCodeAudioExtractFfmpegNotFound, err)
	}
	if len(sink.calls) != 0 {
		t.Fatalf("定位失败不应发任何事件，got %d 条", len(sink.calls))
	}
}

// assertAudioExtractEventSeq 断言捕获的事件名序列逐项相等（载荷不参与比对，
// 各用例按需自行深入）。
func assertAudioExtractEventSeq(t *testing.T, sink *fakeEventSink, want []string) {
	t.Helper()
	sink.mu.Lock()
	defer sink.mu.Unlock()
	if len(sink.calls) != len(want) {
		t.Fatalf("事件数不符：got %d 条，want %d 条 %v", len(sink.calls), len(want), want)
	}
	for i, name := range want {
		if sink.calls[i].name != name {
			t.Fatalf("第 %d 个事件不符：got %s，want %s", i, sink.calls[i].name, name)
		}
	}
}

// TestAudioExtractProgressPayload 进度与终态事件载荷形状（前端消费契约，
// 字段名对齐 design §2.4：srcPath/phase、srcPath/outPath）。
func TestAudioExtractProgressPayload(t *testing.T) {
	svc := NewAudioExtractService(nil)
	sink := &fakeEventSink{}
	svc.SetEventSink(sink)

	dir := t.TempDir()
	badFfmpeg := filepath.Join(dir, "not-executable.txt")
	testutil.WriteFile(t, badFfmpeg, "stub")
	src := filepath.Join(dir, "video.mp4")

	// 用失败路径驱动 progress（定位成功后立即发），校验载荷字段名
	_, _ = svc.Extract(context.Background(), src, filepath.Join(dir, "a.mp3"),
		model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3"}, badFfmpeg)

	if len(sink.calls) == 0 {
		t.Fatal("应至少发出 progress 事件")
	}
	progress, ok := sink.calls[0].data[0].(map[string]any)
	if !ok {
		t.Fatalf("progress 载荷应为 map，got %T", sink.calls[0].data[0])
	}
	if progress["srcPath"] != src {
		t.Fatalf("progress.srcPath 不符: %v", progress["srcPath"])
	}
	if progress["phase"] != "extracting" {
		t.Fatalf("progress.phase 不符: %v", progress["phase"])
	}
}

// TestAudioExtractRealFfmpegIntegration 端到端产物验证（design §5 AC-7）：
// 本机 ffmpeg 可用时生成 1s 测试视频并提取 mp3，断言产物存在、大小 > 0；
// ffmpeg 缺失环境显式 t.Skip（对齐 rg 无匹配回归 skip 先例，禁环境隐式依赖）。
func TestAudioExtractRealFfmpegIntegration(t *testing.T) {
	ffmpegPath, err := ffmpegLookPath("ffmpeg")
	if err != nil {
		t.Skip("本机无 ffmpeg，跳过端到端产物验证（单测面已覆盖命令构造与错误语义）")
	}

	dir := t.TempDir()
	video := filepath.Join(dir, "sample.mp4")
	// lavfi 合成 1s 测试视频（含音频轨 sine），不依赖外部 fixture 文件
	gen := exec.Command(ffmpegPath, "-y", "-f", "lavfi",
		"-i", "testsrc=duration=1:size=128x96:rate=10", "-f", "lavfi",
		"-i", "sine=frequency=440:duration=1", "-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-shortest", video)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg 生成测试视频失败（功能受限环境）: %v: %s", err, out)
	}

	svc := NewAudioExtractService(nil)
	out := filepath.Join(dir, "sample.mp3")
	res, err := svc.Extract(context.Background(), video, out,
		model.AudioExtractOptions{Mode: model.AudioExtractModeTranscode, Format: "mp3", Bitrate: "128k"}, "")
	if err != nil {
		t.Fatalf("提取不应报错: %v", err)
	}
	if res.OutputPath != out || res.Copied {
		t.Fatalf("结果不符: %+v", res)
	}
	info, err := os.Stat(out)
	if err != nil {
		t.Fatalf("产物应存在: %v", err)
	}
	if info.Size() == 0 {
		t.Fatal("产物大小应 > 0")
	}
}
