package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/model"
)

// newSettingsSvc 创建指向临时配置文件的 SettingsService。
func newSettingsSvc(t *testing.T) *SettingsService {
	t.Helper()
	return NewSettingsService(filepath.Join(t.TempDir(), "settings.json"))
}

// TestSettingsLoad_NotExists 配置文件不存在时返回空设置且不报错。
func TestSettingsLoad_NotExists(t *testing.T) {
	svc := newSettingsSvc(t)
	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load 不存在文件不应报错: %v", err)
	}
	if got == nil {
		t.Fatal("Load 不应返回 nil")
	}
	if got.DefaultShell != "" {
		t.Errorf("空设置 DefaultShell 应为空串, got %q", got.DefaultShell)
	}
}

// TestSettingsLoad_Valid 合法配置文件正确反序列化。
func TestSettingsLoad_Valid(t *testing.T) {
	svc := newSettingsSvc(t)
	want := &model.AppSettings{
		DefaultShell:           "powershell",
		ShortcutCommandPalette: "Ctrl+P",
		SearchExcludeDirs:      []string{"node_modules", ".git"},
	}
	if err := svc.Save(want); err != nil {
		t.Fatalf("Save 前置: %v", err)
	}

	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.DefaultShell != "powershell" {
		t.Errorf("DefaultShell: got %q, want powershell", got.DefaultShell)
	}
	if got.ShortcutCommandPalette != "Ctrl+P" {
		t.Errorf("ShortcutCommandPalette: got %q", got.ShortcutCommandPalette)
	}
	if len(got.SearchExcludeDirs) != 2 {
		t.Errorf("SearchExcludeDirs len: got %d, want 2", len(got.SearchExcludeDirs))
	}
}

// TestSettingsLoad_InvalidJSON 损坏 JSON 时吞错返回空设置（不向上抛）。
func TestSettingsLoad_InvalidJSON(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	svc := NewSettingsService(p)

	got, err := svc.Load()
	if err != nil {
		t.Fatalf("损坏 JSON 应吞错返回 nil 错误, got %v", err)
	}
	if got == nil || got.DefaultShell != "" {
		t.Errorf("损坏 JSON 应回退空设置, got %+v", got)
	}
}

// TestSettingsSave_RoundTrip 保存后新建服务重新加载，内容一致。
func TestSettingsSave_RoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	svc1 := NewSettingsService(p)
	want := &model.AppSettings{GitBashPath: "C:\\git\\bin\\bash.exe", WslDistro: "Ubuntu"}
	if err := svc1.Save(want); err != nil {
		t.Fatalf("Save: %v", err)
	}

	svc2 := NewSettingsService(p)
	got, err := svc2.Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if got.GitBashPath != "C:\\git\\bin\\bash.exe" || got.WslDistro != "Ubuntu" {
		t.Errorf("round-trip 不一致: %+v", got)
	}
}

// TestSettingsSave_RoundTrip_ShortcutOpenPromptLibrary 提示词面板自定义快捷键
// 的 Save→Get 往返。
//
// 回归背景：该字段曾以 Go 名 ShortcutPrompt / json key "shortcutPrompt" 落库，
// 而前端 store 读写 "shortcutOpenPromptLibrary"。Go 反序列化对未知键静默忽略，
// 保存看似成功但重启后自定义快捷键恒为空（功能实际不可用），且前端单测直接
// 赋值 store 值掩盖了该问题。此处同时断言磁盘 JSON 键名，防再次漂移。
func TestSettingsSave_RoundTrip_ShortcutOpenPromptLibrary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	svc := NewSettingsService(path)

	if err := svc.Save(&model.AppSettings{ShortcutOpenPromptLibrary: "Ctrl+Alt+K"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	// 新实例读盘（绕过内存缓存），验证键名可原样回读
	reloaded := NewSettingsService(path)
	got, err := reloaded.Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if got.ShortcutOpenPromptLibrary != "Ctrl+Alt+K" {
		t.Errorf("ShortcutOpenPromptLibrary = %q, want Ctrl+Alt+K", got.ShortcutOpenPromptLibrary)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取落盘文件: %v", err)
	}
	if !strings.Contains(string(raw), `"shortcutOpenPromptLibrary"`) {
		t.Errorf("落盘 JSON 缺少键 shortcutOpenPromptLibrary: %s", raw)
	}
}

// TestSettingsSave_RoundTrip_ShortcutOpenOverview 概览面板自定义快捷键的
// Save→Get 往返。回归背景：前端 settings.js 早已读写 "shortcutOpenOverview"，
// 但 model.AppSettings 缺该字段，Go 反序列化静默忽略未知键，自定义快捷键
// 重启即丢失；同时断言磁盘 JSON 键名，防再次漂移。
func TestSettingsSave_RoundTrip_ShortcutOpenOverview(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	svc := NewSettingsService(path)

	if err := svc.Save(&model.AppSettings{ShortcutOpenOverview: "Ctrl+Alt+O"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded := NewSettingsService(path)
	got, err := reloaded.Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if got.ShortcutOpenOverview != "Ctrl+Alt+O" {
		t.Errorf("ShortcutOpenOverview = %q, want Ctrl+Alt+O", got.ShortcutOpenOverview)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取落盘文件: %v", err)
	}
	if !strings.Contains(string(raw), `"shortcutOpenOverview"`) {
		t.Errorf("落盘 JSON 缺少键 shortcutOpenOverview: %s", raw)
	}
}

// TestSettingsSave_RoundTrip_ShortcutOpenWebLinks 网址速开弹窗自定义快捷键的
// Save→Get 往返（默认 Ctrl+Alt+W，json key 与前端 settings store 逐字一致）。
func TestSettingsSave_RoundTrip_ShortcutOpenWebLinks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	svc := NewSettingsService(path)

	if err := svc.Save(&model.AppSettings{ShortcutOpenWebLinks: "Ctrl+Alt+W"}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded := NewSettingsService(path)
	got, err := reloaded.Load()
	if err != nil {
		t.Fatalf("Load after save: %v", err)
	}
	if got.ShortcutOpenWebLinks != "Ctrl+Alt+W" {
		t.Errorf("ShortcutOpenWebLinks = %q, want Ctrl+Alt+W", got.ShortcutOpenWebLinks)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取落盘文件: %v", err)
	}
	if !strings.Contains(string(raw), `"shortcutOpenWebLinks"`) {
		t.Errorf("落盘 JSON 缺少键 shortcutOpenWebLinks: %s", raw)
	}
}

// TestSettingsLoad_WebServeDefaults 配置文件不存在时 webServe 段补默认值：
// 默认开启（桌面同开 HTTP）+ 回环默认地址。
func TestSettingsLoad_WebServeDefaults(t *testing.T) {
	svc := newSettingsSvc(t)
	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.WebServe == nil {
		t.Fatal("webServe 段缺失时应补默认值而非 nil")
	}
	if !got.WebServe.Enabled {
		t.Error("webServe 段缺失（老配置升级）应默认开启")
	}
	if got.WebServe.BindAddress != model.DefaultWebServeBindAddress {
		t.Errorf("BindAddress 应为默认回环地址, got %q", got.WebServe.BindAddress)
	}
}

// TestSettingsLoad_WebServeExplicitDisabled 显式关闭（enabled:false）被尊重，
// 不被默认值覆盖；地址为空仅补默认地址。
func TestSettingsLoad_WebServeExplicitDisabled(t *testing.T) {
	svc := newSettingsSvc(t)
	if err := svc.Save(&model.AppSettings{
		WebServe: &model.WebServeSettings{Enabled: false},
	}); err != nil {
		t.Fatalf("Save 前置: %v", err)
	}

	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.WebServe == nil {
		t.Fatal("webServe 段不应为 nil")
	}
	if got.WebServe.Enabled {
		t.Error("用户显式关闭应被尊重，不得回退为开启")
	}
	if got.WebServe.BindAddress != model.DefaultWebServeBindAddress {
		t.Errorf("地址为空应补默认回环地址, got %q", got.WebServe.BindAddress)
	}
}

// TestSettingsLoad_WebServeMissingSegmentOldConfig 老配置文件（无 webServe 段）
// 升级加载后补默认开启段；其余字段不受影响。
func TestSettingsLoad_WebServeMissingSegmentOldConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	// 手写不含 webServe 段的旧版本配置
	if err := os.WriteFile(p, []byte(`{"defaultShell":"cmd","themeMode":"dark"}`), 0o644); err != nil {
		t.Fatalf("准备旧配置: %v", err)
	}

	got, err := NewSettingsService(p).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.DefaultShell != "cmd" || got.ThemeMode != "dark" {
		t.Errorf("既有字段应原样保留: %+v", got)
	}
	if got.WebServe == nil || !got.WebServe.Enabled {
		t.Error("无 webServe 段的老配置应默认开启浏览器访问")
	}
}

// TestSettingsLoad_InvalidJSON_WebServeDefaults 配置损坏降级时 webServe 段同样
// 补默认值（不阻塞启动，桌面同开语义保持）。
func TestSettingsLoad_InvalidJSON_WebServeDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("准备损坏配置: %v", err)
	}

	got, err := NewSettingsService(p).Load()
	if err != nil {
		t.Fatalf("损坏 JSON 应吞错, got %v", err)
	}
	if got.WebServe == nil || !got.WebServe.Enabled ||
		got.WebServe.BindAddress != model.DefaultWebServeBindAddress {
		t.Errorf("损坏降级应补 webServe 默认值, got %+v", got.WebServe)
	}
}

// TestSettingsSave_RoundTrip_WebServe webServe 段持久化 round-trip：
// 显式关闭 + 自定义地址写盘后重读一致。
func TestSettingsSave_RoundTrip_WebServe(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	svc1 := NewSettingsService(p)
	if err := svc1.Save(&model.AppSettings{
		WebServe: &model.WebServeSettings{Enabled: false, BindAddress: "192.168.1.5:36115"},
	}); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := NewSettingsService(p).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.WebServe == nil || got.WebServe.Enabled ||
		got.WebServe.BindAddress != "192.168.1.5:36115" {
		t.Errorf("webServe 段 round-trip 不一致: %+v", got.WebServe)
	}
}

// TestSettingsLoad_TerminalDefaults 老配置（无终端外观字段）升级加载后
// 字号/回滚行数补默认值，字体保留空串语义（默认 Cascadia Code 栈）。
func TestSettingsLoad_TerminalDefaults(t *testing.T) {
	svc := newSettingsSvc(t)
	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TerminalFontSize != model.DefaultTerminalFontSize {
		t.Errorf("TerminalFontSize 缺省应补 %d, got %d", model.DefaultTerminalFontSize, got.TerminalFontSize)
	}
	if got.TerminalScrollback != model.DefaultTerminalScrollback {
		t.Errorf("TerminalScrollback 缺省应补 %d, got %d", model.DefaultTerminalScrollback, got.TerminalScrollback)
	}
	if got.TerminalFontFamily != "" {
		t.Errorf("TerminalFontFamily 缺省应保留空串, got %q", got.TerminalFontFamily)
	}
}

// TestSettingsLoad_TerminalClamp 手改配置文件写入越界值时 clamp 收敛到
// 合法区间（字号 10-24、回滚 1000-10000），界内用户取值原样保留。
func TestSettingsLoad_TerminalClamp(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(p, []byte(`{"terminalFontSize":99,"terminalScrollback":1}`), 0o644); err != nil {
		t.Fatalf("准备越界配置: %v", err)
	}

	got, err := NewSettingsService(p).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TerminalFontSize != model.MaxTerminalFontSize {
		t.Errorf("字号越界应收敛到上限 %d, got %d", model.MaxTerminalFontSize, got.TerminalFontSize)
	}
	if got.TerminalScrollback != model.MinTerminalScrollback {
		t.Errorf("回滚越界应收敛到下限 %d, got %d", model.MinTerminalScrollback, got.TerminalScrollback)
	}

	// 界内取值原样保留
	if err := os.WriteFile(p, []byte(`{"terminalFontSize":18,"terminalScrollback":5000}`), 0o644); err != nil {
		t.Fatalf("准备界内配置: %v", err)
	}
	got, err = NewSettingsService(p).Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.TerminalFontSize != 18 || got.TerminalScrollback != 5000 {
		t.Errorf("界内取值应原样保留, got fontSize=%d scrollback=%d", got.TerminalFontSize, got.TerminalScrollback)
	}
}

// TestSettingsLoad_CacheHit 缓存语义（素材缩略图 PR3 起）：首次 Load 读盘并写入
// 缓存，后续 Load 命中直接返回同一指针；Save 落盘成功后缓存整体换新为保存入参。
// 守护热路径契约（画廊逐卡片 GetAssetThumb 解析分辨率档位，不落盘）。
func TestSettingsLoad_CacheHit(t *testing.T) {
	svc := newSettingsSvc(t)
	first, err := svc.Load()
	if err != nil {
		t.Fatalf("首次 Load: %v", err)
	}
	second, err := svc.Load()
	if err != nil {
		t.Fatalf("二次 Load: %v", err)
	}
	if first != second {
		t.Fatal("缓存命中应返回同一指针（不重复读盘构造新对象）")
	}

	next := &model.AppSettings{DefaultShell: "cmd"}
	if err := svc.Save(next); err != nil {
		t.Fatalf("Save: %v", err)
	}
	third, err := svc.Load()
	if err != nil {
		t.Fatalf("Save 后 Load: %v", err)
	}
	if third != next {
		t.Fatal("Save 成功后缓存应整体换新为保存入参（整体替换语义）")
	}
}

// TestSettingsLoad_CacheSkipsDiskReload 缓存命中后手改盘上配置文件不再即时生效
// （service/settings.go 语义变化登记的行为面：运行期手改 settings.json 须重启
// 应用，与 data-atomic-write 整体覆盖模型口径一致）。
func TestSettingsLoad_CacheSkipsDiskReload(t *testing.T) {
	p := filepath.Join(t.TempDir(), "settings.json")
	svc := NewSettingsService(p)
	if _, err := svc.Load(); err != nil {
		t.Fatalf("预热缓存: %v", err)
	}

	if err := os.WriteFile(p, []byte(`{"defaultShell":"cmd"}`), 0o644); err != nil {
		t.Fatalf("手改盘上配置: %v", err)
	}
	got, err := svc.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.DefaultShell != "" {
		t.Fatalf("缓存命中不应重读盘上手改值, got DefaultShell=%q", got.DefaultShell)
	}
}

// TestSettingsSave_FailureKeepsCache Save 落盘失败时缓存保持旧值不换新（失败
// 不应让内存态与磁盘态脱钩——下次 Load 仍返回最后成功保存的配置）。
func TestSettingsSave_FailureKeepsCache(t *testing.T) {
	svc := newSettingsSvc(t)
	if _, err := svc.Load(); err != nil {
		t.Fatalf("预热缓存: %v", err)
	}

	// 落盘失败构造：configPath 父路径指向已存在的文件（MkdirAll 报 ENOTDIR，
	// 跨平台稳定的确定性失败，不依赖权限/占用等环境态）
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatalf("准备阻塞文件: %v", err)
	}
	svc.configPath = filepath.Join(blocker, "settings.json")

	if err := svc.Save(&model.AppSettings{DefaultShell: "cmd"}); err == nil {
		t.Fatal("父路径为文件时 Save 应报错")
	}
	got, err := svc.Load()
	if err != nil {
		t.Fatalf("失败后 Load: %v", err)
	}
	if got.DefaultShell != "" {
		t.Fatalf("Save 失败缓存应保持旧值, got DefaultShell=%q", got.DefaultShell)
	}
}

// TestSettingsLoad_AssetsThumbSmallWidthMigration 存量 small 档默认宽度迁移
// （320 → 640）：Load 迁移并写回磁盘，迁移标记一次性；显式非旧默认值不迁移。
func TestSettingsLoad_AssetsThumbSmallWidthMigration(t *testing.T) {
	t.Run("旧默认值迁移并写回", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		raw := `{"assets":{"auto":true,"smallWidth":320,"hdWidth":1600,"smallQuotaMB":1024,"hdQuotaMB":1024}}`
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatalf("写入前置配置: %v", err)
		}
		svc := NewSettingsService(path)
		got, err := svc.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.Assets == nil || got.Assets.SmallWidth != model.DefaultAssetThumbSmallWidth {
			t.Fatalf("旧默认应迁移为 %d, got %+v", model.DefaultAssetThumbSmallWidth, got.Assets)
		}
		if !svc.ConsumeAssetsThumbMigration() {
			t.Fatal("首次 Load 应置迁移标记")
		}
		if svc.ConsumeAssetsThumbMigration() {
			t.Fatal("迁移标记应一次性消费")
		}
		// 写回磁盘：新实例读到已迁移值，且不再判定迁移（否则每次启动都清档重建）
		svc2 := NewSettingsService(path)
		got2, err := svc2.Load()
		if err != nil {
			t.Fatalf("二次 Load: %v", err)
		}
		if got2.Assets.SmallWidth != model.DefaultAssetThumbSmallWidth {
			t.Fatalf("磁盘应已写回迁移值, got %d", got2.Assets.SmallWidth)
		}
		if svc2.ConsumeAssetsThumbMigration() {
			t.Fatal("写回后再次加载不应判定迁移")
		}
	})

	t.Run("显式非旧默认值不迁移", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "settings.json")
		raw := `{"assets":{"smallWidth":480}}`
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatalf("写入前置配置: %v", err)
		}
		svc := NewSettingsService(path)
		got, err := svc.Load()
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if got.Assets.SmallWidth != 480 {
			t.Fatalf("显式值 480 不应迁移, got %d", got.Assets.SmallWidth)
		}
		if svc.ConsumeAssetsThumbMigration() {
			t.Fatal("未迁移不应置标记")
		}
	})
}
