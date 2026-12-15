package model

import (
	"net"
	"strings"
)

// DefaultWebServeBindAddress 浏览器访问通道默认绑定地址（回环，仅本机浏览器可达）。
// 远程访问须显式改绑（设置页确认或 --listen 命令行覆盖），改绑非回环地址会向
// 局域网暴露整机文件、终端与 AI agent 能力，建议配合隧道使用。
const DefaultWebServeBindAddress = "127.0.0.1:36115"

// WebServeSettings 浏览器访问通道配置（settings.json 的 webServe 段）。
type WebServeSettings struct {
	Enabled     bool   `json:"enabled"`     // 桌面模式是否同开 HTTP 服务（默认 true）
	BindAddress string `json:"bindAddress"` // HTTP 监听地址 host:port（默认回环 127.0.0.1:36115）
	// TLS 是否启用 HTTPS/WSS（默认 false = 纯 HTTP，向后兼容老配置零值语义）。
	// TLS 是显式决策项，EnsureWebServeDefaults 不补默认值。
	TLS bool `json:"tls"`
	// TLSCertPath / TLSKeyPath 用户自带证书的 PEM 文件路径（tls=true 时生效）。
	// 双空 = 自签引导（首次自动生成并持久化 data/tls_cert.pem / data/tls_key.pem）；
	// 仅填其一为无效配置，启动时报 E_TLS_CERT_INVALID。
	TLSCertPath string `json:"tlsCertPath,omitempty"`
	TLSKeyPath  string `json:"tlsKeyPath,omitempty"`
}

// WebServeConfig 浏览器访问通道配置与运行状态（GetWebServeConfig 返回）。
// 在持久化配置之上附带派生信息：服务运行状态与候选访问地址（回环 + 本机局域网 IP）。
type WebServeConfig struct {
	Enabled     bool     `json:"enabled"`     // 是否启用（持久化配置）
	BindAddress string   `json:"bindAddress"` // 监听地址 host:port（持久化配置）
	Running     bool     `json:"running"`     // HTTP 服务当前是否运行中
	AccessUrls  []string `json:"accessUrls"`  // 候选访问地址（含回环与本机局域网 IPv4，同网段设备可达）
}

// 素材缩略图设置默认值与取值边界（素材管理面板内设置区，PRD D2；前端 settings
// store 的对应常量与此对齐）。宽度为 Export 目标像素（高按 16:9 自算，不在设置
// 面板暴露）；配额 MB 为单档位 PNG 缓存上限（LRU 淘汰依据）。
const (
	// LegacyAssetThumbSmallWidth 旧版 small 档默认宽度（2026-11 由 320 提升至 640）。
	// 仅用于存量配置一次性迁移判定：显式值恰等于旧默认值时视为「未自定义」并升级
	// 为新默认，其余值（含用户主动选择的其他宽度）原样保留。service 层据此判定
	// 本次加载是否发生迁移，进而触发旧分辨率缓存重建。
	// 未来再次调整 DefaultAssetThumbSmallWidth 时须同步推进本常量，避免对上一版本
	// 默认值重复迁移。
	LegacyAssetThumbSmallWidth    = 320
	DefaultAssetThumbSmallWidth   = 640
	MinAssetThumbSmallWidth       = 120
	MaxAssetThumbSmallWidth       = 800
	DefaultAssetThumbHDWidth      = 1600
	MinAssetThumbHDWidth          = 480
	MaxAssetThumbHDWidth          = 3840
	DefaultAssetThumbSmallQuotaMB = 1024
	DefaultAssetThumbHDQuotaMB    = 1024
	MinAssetThumbQuotaMB          = 64
	MaxAssetThumbQuotaMB          = 8192
)

// AssetThumbsSettings 素材缩略图设置段（素材管理面板内设置区，D2 五项）。
// 段指针形态区分「老配置缺失（→ 默认）」与显式取值（对齐 WebServe 先例）。
type AssetThumbsSettings struct {
	Auto         bool `json:"auto"`         // 扫描完成后自动生成缩略图（默认 true）
	SmallWidth   int  `json:"smallWidth"`   // 画廊小图宽度 px（默认 640，clamp 120-800；高按 16:9 自算）
	HDWidth      int  `json:"hdWidth"`      // 详情高清宽度 px（默认 1600，clamp 480-3840）
	SmallQuotaMB int  `json:"smallQuotaMB"` // 小图缓存上限 MB（默认 1024，clamp 64-8192）
	HDQuotaMB    int  `json:"hdQuotaMB"`    // 高清缓存上限 MB（默认 1024，clamp 64-8192）
}

// DefaultAssetThumbsSettings 素材缩略图默认设置（老配置升级与损坏降级统一入口）。
func DefaultAssetThumbsSettings() AssetThumbsSettings {
	return AssetThumbsSettings{
		Auto:         true,
		SmallWidth:   DefaultAssetThumbSmallWidth,
		HDWidth:      DefaultAssetThumbHDWidth,
		SmallQuotaMB: DefaultAssetThumbSmallQuotaMB,
		HDQuotaMB:    DefaultAssetThumbHDQuotaMB,
	}
}

// normalize 零值回退默认，越界 clamp 收敛（Auto 为 bool 无 clamp 语义，显式
// false 被尊重；对齐 clampTerminalInt 模式）。
func (s *AssetThumbsSettings) normalize() {
	s.SmallWidth = clampAssetThumbInt(s.SmallWidth, MinAssetThumbSmallWidth, MaxAssetThumbSmallWidth, DefaultAssetThumbSmallWidth)
	s.HDWidth = clampAssetThumbInt(s.HDWidth, MinAssetThumbHDWidth, MaxAssetThumbHDWidth, DefaultAssetThumbHDWidth)
	s.SmallQuotaMB = clampAssetThumbInt(s.SmallQuotaMB, MinAssetThumbQuotaMB, MaxAssetThumbQuotaMB, DefaultAssetThumbSmallQuotaMB)
	s.HDQuotaMB = clampAssetThumbInt(s.HDQuotaMB, MinAssetThumbQuotaMB, MaxAssetThumbQuotaMB, DefaultAssetThumbHDQuotaMB)
}

// NormalizeAssetThumbsSettings 归一化入口：nil（老配置缺失/降级）→ 默认值；
// 非 nil → 拷贝 normalize 后返回，不改写入参（调用方可能传入共享的设置缓存
// 指针，原地改会与并发读者竞态）。
func NormalizeAssetThumbsSettings(s *AssetThumbsSettings) AssetThumbsSettings {
	if s == nil {
		return DefaultAssetThumbsSettings()
	}
	out := *s
	out.normalize()
	return out
}

// EnsureAssetsThumbsDefaults 补全素材缩略图段默认值并收敛越界值：
//   - 段缺失（nil，含老配置升级与配置文件损坏降级）→ 五项全默认；
//   - 段存在 → 存量默认值迁移、零值回退默认、越界 clamp（Auto 显式 false 尊重用户关闭）。
//
// 经 AppSettings.EnsureAllDefaults 在 SettingsService.Load/Save 与
// App.GetSettings 降级分支统一调用，保证缩略图链路消费方拿到的段始终完整可用。
func (s *AppSettings) EnsureAssetsThumbsDefaults() {
	if s.Assets == nil {
		def := DefaultAssetThumbsSettings()
		s.Assets = &def
		return
	}
	// 存量默认值一次性迁移：显式值恰为旧默认（320）时升级为当前默认（640）。
	// 置于 normalize 之前——normalize 只做零值回退与越界收敛，不会改写 320。
	// 幂等：迁移后值不再等于旧默认，重复调用无副作用；用户在设置面板显式改回
	// 320 时，下次加载仍会再次迁移（320 已不再是受支持的「未自定义」语义）。
	if s.Assets.SmallWidth == LegacyAssetThumbSmallWidth {
		s.Assets.SmallWidth = DefaultAssetThumbSmallWidth
	}
	s.Assets.normalize()
}

// clampAssetThumbInt 零值回退默认，越界收敛到 [min, max]。
func clampAssetThumbInt(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// 终端外观默认值与取值边界（设置页控件与工具栏 A-/A+ 快捷调节共用同一边界；
// 前端 settings store 的 TERMINAL_APPEARANCE_DEFAULTS 等常量与此对齐）。
// 回滚行数默认 5000（大输出场景可回看更多历史；仅改默认值常量，已持久化的
// 老配置值不被覆盖——零值补默认路径才生效），范围边界 MIN=1000/MAX=10000 不变。
const (
	DefaultTerminalFontSize   = 14
	MinTerminalFontSize       = 10
	MaxTerminalFontSize       = 24
	DefaultTerminalScrollback = 5000
	MinTerminalScrollback     = 1000
	MaxTerminalScrollback     = 10000
)

// IP 封禁参数默认值与取值边界（连接管控六期：自动封禁治理参数化；前端 settings
// store 的对应常量与此对齐）。阈值为滑动窗口内认证失败次数（下限 3 防偶发误伤，
// 1~2 次即封对合法用户输错密码场景过激）；窗口/时长/递增封顶均为分钟口径。
const (
	DefaultIPBanThreshold       = 10
	MinIPBanThreshold           = 3
	MaxIPBanThreshold           = 100
	DefaultIPBanWindowMinutes   = 10
	MinIPBanWindowMinutes       = 1
	MaxIPBanWindowMinutes       = 120
	DefaultIPBanDurationMinutes = 5
	MinIPBanDurationMinutes     = 1
	MaxIPBanDurationMinutes     = 60
	DefaultIPBanMaxBanMinutes   = 60
	MinIPBanMaxBanMinutes       = 5
	MaxIPBanMaxBanMinutes       = 1440
	// 网段聚合建议阈值（连接管控九期）：同聚合网段（IPv4 /24、IPv6 /64）内自动
	// 封禁条目达到该数即产出网段封禁建议（下限 2 保证建议至少指向「多源」，单条
	// 自动封禁无网段级洞察价值；上限防误配出无意义的大数）。
	DefaultIPBanAggregateSuggestThreshold = 3
	MinIPBanAggregateSuggestThreshold     = 2
	MaxIPBanAggregateSuggestThreshold     = 50
	// 攻击趋势回看窗口天数（连接管控十期）：审计历史聚合的天级时间桶数量（消费面
	// service.IPBanService.QueryAuditTrend，默认 7 天）。上限 30 跟审计留存现实走
	// ——留存能力由审计轮转链决定（连接管控十一期多档链：默认 5MB×6 档合计 35MB，
	// 可经 AuditSettings 调至 20MB×10 档合计 220MB），窗口超出留存的部分桶恒空，
	// 由 earliestTs 诚实标注而非静默降级；下限 1 保证窗口语义成立。
	DefaultIPBanTrendWindowDays = 7
	MinIPBanTrendWindowDays     = 1
	MaxIPBanTrendWindowDays     = 30
)

// IPBanSettings IP 认证失败自动封禁参数段（连接管控六期，settings.json 的 ipban
// 段；七期扩可信网段白名单）。指针形态区分「老配置缺失（→ 默认）」与显式取值
// （对齐 WebServe/Assets 先例）。MaxBanDurationMinutes 为递增封禁的封顶上限
// （反复触发封越久，见 service.IPBanService 递增公式），normalize 时收敛不低于
// DurationMinutes（基础时长超过封顶的组合无意义）。
type IPBanSettings struct {
	Threshold             int `json:"threshold"`             // 滑动窗口内失败达到该次数即自动封禁（默认 10，clamp 3-100）
	WindowMinutes         int `json:"windowMinutes"`         // 滑动窗口长度分钟（默认 10，clamp 1-120）
	DurationMinutes       int `json:"durationMinutes"`       // 基础封禁时长分钟（首次触发，默认 5，clamp 1-60）
	MaxBanDurationMinutes int `json:"maxBanDurationMinutes"` // 递增封禁封顶分钟（默认 60，clamp 5-1440，恒 ≥ DurationMinutes）
	// AggregateSuggestThreshold 网段聚合建议触发阈值（连接管控九期）：同聚合网段
	// 内自动封禁条目达到该数产出网段封禁建议（消费面 service.IPBanService.
	// AggregateSuggestions，默认 3，clamp 2-50）。
	AggregateSuggestThreshold int `json:"aggregateSuggestThreshold"`
	// TrendWindowDays 攻击趋势回看窗口天数（连接管控十期）：审计历史聚合的
	// 天级时间桶数量（消费面 service.IPBanService.QueryAuditTrend，默认 7，
	// clamp 1-30——上限跟审计留存现实走，留存由 AuditSettings 轮转链参数化
	// （连接管控十一期），超留存窗口由 earliestTs 诚实标注）。
	TrendWindowDays int `json:"trendWindowDays"`
	// Whitelist 可信网段白名单（连接管控七期）：CIDR 串列表（裸 IP 合法，消费层
	// 自动补 /32 //128）。命中来源认证失败完全不计数不封禁（NAT 共享出口等可信
	// 场景豁免），生效中封禁追溯放行。normalize 剔除非法条目（静默收敛不失败），
	// 合法条目保留原字符串（不做 CIDR 规范化改写，前端回显与用户输入一致）。
	Whitelist []string `json:"whitelist"`
}

// DefaultIPBanSettings IP 封禁参数默认设置（老配置升级与损坏降级统一入口，
// 数值与五期硬编码常量 service.IPBanThreshold/IPBanWindow/IPBanDuration 对齐）。
func DefaultIPBanSettings() IPBanSettings {
	return IPBanSettings{
		Threshold:                 DefaultIPBanThreshold,
		WindowMinutes:             DefaultIPBanWindowMinutes,
		DurationMinutes:           DefaultIPBanDurationMinutes,
		MaxBanDurationMinutes:     DefaultIPBanMaxBanMinutes,
		Whitelist:                 []string{},
		AggregateSuggestThreshold: DefaultIPBanAggregateSuggestThreshold,
		TrendWindowDays:           DefaultIPBanTrendWindowDays,
	}
}

// normalize 零值回退默认，越界 clamp 收敛；封顶下限收敛不低于基础时长（用户
// 手改配置出「基础 60 / 封顶 5」组合时封顶被抬到 60，保证 escalate 公式单调）；
// 白名单逐条校验剔除非法条目（七期）。
func (s *IPBanSettings) normalize() {
	s.Threshold = clampIPBanInt(s.Threshold, MinIPBanThreshold, MaxIPBanThreshold, DefaultIPBanThreshold)
	s.WindowMinutes = clampIPBanInt(s.WindowMinutes, MinIPBanWindowMinutes, MaxIPBanWindowMinutes, DefaultIPBanWindowMinutes)
	s.DurationMinutes = clampIPBanInt(s.DurationMinutes, MinIPBanDurationMinutes, MaxIPBanDurationMinutes, DefaultIPBanDurationMinutes)
	s.MaxBanDurationMinutes = clampIPBanInt(s.MaxBanDurationMinutes, MinIPBanMaxBanMinutes, MaxIPBanMaxBanMinutes, DefaultIPBanMaxBanMinutes)
	if s.MaxBanDurationMinutes < s.DurationMinutes {
		s.MaxBanDurationMinutes = s.DurationMinutes
	}
	s.AggregateSuggestThreshold = clampIPBanInt(s.AggregateSuggestThreshold, MinIPBanAggregateSuggestThreshold, MaxIPBanAggregateSuggestThreshold, DefaultIPBanAggregateSuggestThreshold)
	s.TrendWindowDays = clampIPBanInt(s.TrendWindowDays, MinIPBanTrendWindowDays, MaxIPBanTrendWindowDays, DefaultIPBanTrendWindowDays)
	s.Whitelist = normalizeIPBanWhitelist(s.Whitelist)
}

// normalizeIPBanWhitelist 白名单归一（连接管控七期）：逐条去首尾空白后校验
// （CIDR 串或裸 IP 均合法——裸 IP 由消费层 service.ApplyConfig 解析时自动补
// /32 //128，此处只验合法性），非法条目剔除（对齐 clamp 收敛哲学：手改
// settings.json 的脏数据静默剔除不报错，UI 保存后回读归一值刷新表单）；合法
// 条目保留（去空白后的）原字符串。恒返回非 nil 切片（nil/全非法 → 空切片，
// 消费方与前端列表恒得稳定形态）。
func normalizeIPBanWhitelist(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(item); err == nil {
			out = append(out, item)
			continue
		}
		if ip := net.ParseIP(item); ip != nil {
			out = append(out, item)
		}
	}
	return out
}

// NormalizeIPBanSettings 归一化入口：nil（老配置缺失/降级）→ 默认值；
// 非 nil → 拷贝 normalize 后返回，不改写入参（调用方可能传入共享的设置缓存
// 指针，原地改会与并发读者竞态，对齐 NormalizeAssetThumbsSettings 先例）。
func NormalizeIPBanSettings(s *IPBanSettings) IPBanSettings {
	if s == nil {
		return DefaultIPBanSettings()
	}
	out := *s
	out.normalize()
	return out
}

// EnsureIPBanDefaults 补全 IP 封禁参数段默认值并收敛越界值：
//   - 段缺失（nil，含老配置升级与配置文件损坏降级）→ 参数全默认 + 白名单空切片；
//   - 段存在 → 零值回退默认、越界 clamp、封顶不低于基础时长、白名单非法条目剔除
//     （含九期聚合建议阈值的零值回默认与 clamp）。
//
// 经 AppSettings.EnsureAllDefaults 在 SettingsService.Load/Save 与
// App.GetSettings 降级分支统一调用，保证 IPBanService 消费方拿到的段始终完整可用。
func (s *AppSettings) EnsureIPBanDefaults() {
	if s.IPBan == nil {
		def := DefaultIPBanSettings()
		s.IPBan = &def
		return
	}
	s.IPBan.normalize()
}

// clampIPBanInt 零值回退默认，越界收敛到 [min, max]。
func clampIPBanInt(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// 审计日志留存默认值与取值边界（连接管控十一期：审计 JSONL 多档轮转链留存参数化；
// 前端 settings store 的对应常量与此对齐）。maxBytes 为单文件字节上限 MB（默认 5MB
// 为既有现值）；depth 为轮转链档位深度（默认 6）——默认档总容量 = (depth+1)×maxBytes
// = 35MB（6 档历史 30MB + 主文件 5MB），足以撑满十期趋势面默认 7 天回看窗口；
// 深度上限 10 时总容量封顶 220MB。
const (
	DefaultAuditMaxBytesMB = 5
	MinAuditMaxBytesMB     = 1
	MaxAuditMaxBytesMB     = 20
	DefaultAuditDepth      = 6
	MinAuditDepth          = 2
	MaxAuditDepth          = 10
)

// AuditSettings 审计日志留存设置段（连接管控十一期，settings.json 的 audit 段）。
// 语义为审计 JSONL 多档轮转链留存参数，消费面 service.AuditLogger（写侧超限链式
// rename 轮转、读侧 readSnapshot 按 depth 构造档位列表）。指针形态区分「老配置
// 缺失（→ 默认）」与显式取值（对齐 IPBan 先例）。
type AuditSettings struct {
	MaxBytesMB int `json:"maxBytesMB"` // 审计日志单文件大小上限 MB（默认 5，clamp 1-20）
	Depth      int `json:"depth"`      // 轮转链档位深度（默认 6，clamp 2-10；总容量 = (depth+1)×maxBytes）
}

// DefaultAuditSettings 审计留存默认设置（老配置升级与损坏降级统一入口，数值与
// 既有硬编码常量 service.webAuditMaxBytes / webAuditMaxRotationDepth 对齐）。
func DefaultAuditSettings() AuditSettings {
	return AuditSettings{
		MaxBytesMB: DefaultAuditMaxBytesMB,
		Depth:      DefaultAuditDepth,
	}
}

// normalize 零值回退默认，越界 clamp 收敛（对齐 clampIPBanInt 模式）。
func (s *AuditSettings) normalize() {
	s.MaxBytesMB = clampAuditInt(s.MaxBytesMB, MinAuditMaxBytesMB, MaxAuditMaxBytesMB, DefaultAuditMaxBytesMB)
	s.Depth = clampAuditInt(s.Depth, MinAuditDepth, MaxAuditDepth, DefaultAuditDepth)
}

// NormalizeAuditSettings 归一化入口：nil（老配置缺失/降级）→ 默认值；
// 非 nil → 拷贝 normalize 后返回，不改写入参（调用方可能传入共享的设置缓存
// 指针，原地改会与并发读者竞态，对齐 NormalizeIPBanSettings 先例）。
func NormalizeAuditSettings(s *AuditSettings) AuditSettings {
	if s == nil {
		return DefaultAuditSettings()
	}
	out := *s
	out.normalize()
	return out
}

// EnsureAuditDefaults 补全审计留存段默认值并收敛越界值：
//   - 段缺失（nil，含老配置升级与配置文件损坏降级）→ 两项全默认；
//   - 段存在 → 零值回退默认、越界 clamp。
//
// 经 AppSettings.EnsureAllDefaults 在 SettingsService.Load/Save 与
// App.GetSettings 降级分支统一调用，保证 AuditLogger 装配与 SetAuditConfig
// 消费方拿到的段始终完整可用。
func (s *AppSettings) EnsureAuditDefaults() {
	if s.Audit == nil {
		def := DefaultAuditSettings()
		s.Audit = &def
		return
	}
	s.Audit.normalize()
}

// clampAuditInt 零值回退默认，越界收敛到 [min, max]。
func clampAuditInt(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

// 个人看板设置项默认值与取值边界（docs/spec/dashboard-metrics.md M2 阈值）。
// 设置页提供 7/14/30 三档，后端只做零值回退与 [1,30] 越界收敛——接受任意天数
// 是为了兼容将来 T8 规则提醒自定义阈值，避免口径在两处各立一套边界。
const (
	DefaultDashboardStaleRepoDays = 7
	minDashboardStaleRepoDays     = 1
	maxDashboardStaleRepoDays     = 30
)

// DashboardSettings 个人看板设置段（侧边栏「概览」面板）。
//
// 指针形态区分「老配置缺失 → 默认 7 天」与显式取值（对齐 IPBan/Audit 先例）；
// 加载后经 EnsureDashboardDefaults 补全，消费方拿到的段始终完整可用。
type DashboardSettings struct {
	// StaleRepoDays M2「久未推进仓库」阈值天数，默认 7，范围 [1,30]。
	StaleRepoDays int `json:"staleRepoDays"`
}

// DefaultDashboardSettings 返回个人看板设置段默认值。
func DefaultDashboardSettings() DashboardSettings {
	return DashboardSettings{StaleRepoDays: DefaultDashboardStaleRepoDays}
}

// EnsureDashboardDefaults 补全个人看板设置段：
//   - 段缺失（nil，含老配置升级与配置文件损坏降级）→ 全默认；
//   - 段存在 → 零值回退默认、越界收敛。
//
// 经 AppSettings.EnsureAllDefaults 统一调用，新消费点无需再手抄默认值。
func (s *AppSettings) EnsureDashboardDefaults() {
	if s.Dashboard == nil {
		def := DefaultDashboardSettings()
		s.Dashboard = &def
		return
	}
	s.Dashboard.normalize()
}

// normalize 零值回退默认，越界收敛到 [minDashboardStaleRepoDays, maxDashboardStaleRepoDays]。
func (d *DashboardSettings) normalize() {
	if d.StaleRepoDays == 0 {
		d.StaleRepoDays = DefaultDashboardStaleRepoDays
		return
	}
	if d.StaleRepoDays < minDashboardStaleRepoDays {
		d.StaleRepoDays = minDashboardStaleRepoDays
		return
	}
	if d.StaleRepoDays > maxDashboardStaleRepoDays {
		d.StaleRepoDays = maxDashboardStaleRepoDays
	}
}

// AppSettings 应用设置
type AppSettings struct {
	GpuDisabled        bool   `json:"gpuDisabled"`
	DefaultShell       string `json:"defaultShell"`       // 默认 Shell 类型：powershell/cmd/gitbash/wsl
	GitBashPath        string `json:"gitBashPath"`        // Git Bash 自定义路径
	WslDistro          string `json:"wslDistro"`          // WSL 发行版名称
	TerminalFontSize   int    `json:"terminalFontSize"`   // 终端字号（pt），默认 14，范围 10-24
	TerminalFontFamily string `json:"terminalFontFamily"` // 终端字体族，空值走默认 Cascadia Code 字体栈
	TerminalScrollback int    `json:"terminalScrollback"` // 终端回滚行数，默认 5000，范围 1000-10000
	// TerminalOscNotifyEnabled 终端 OSC 9/777/99 通知转应用内提示的总开关
	// （默认 false 关闭：终端程序输出的通知类转义序列默认不弹提示，零打扰）。
	// bool 零值即默认值，与 GpuDisabled 等现有标量 bool 字段同款语义，
	// 不进 EnsureTerminalDefaults 补默认；标量字段随 AppSettings 值拷贝自然携带，
	// 无需 PrivateCopy 单独处理。
	TerminalOscNotifyEnabled bool     `json:"terminalOscNotifyEnabled"`
	SearchExcludeDirs        []string `json:"searchExcludeDirs"`      // 搜索排除目录
	SearchExcludeFiles       []string `json:"searchExcludeFiles"`     // 搜索排除文件模式
	ShortcutCommandPalette   string   `json:"shortcutCommandPalette"` // 命令面板快捷键，默认 "Ctrl+P"
	ShortcutToggleTerminal   string   `json:"shortcutToggleTerminal"` // 切换终端快捷键，默认 "Ctrl+`"
	ShortcutRename           string   `json:"shortcutRename"`         // 重命名快捷键，默认 "F2"
	ShortcutDelete           string   `json:"shortcutDelete"`         // 删除快捷键，默认 "Delete"
	// ShortcutQuickTodo 临时待办「从剪贴板快速记录」快捷键，默认 "Ctrl+Alt+N"。
	// 选 Ctrl+Alt+N 而非 Ctrl+Shift+N：后者在浏览器访问模式下被 Chrome/Edge 吞掉
	// （打开隐身窗口）。标量字段零值即默认（前端 DEFAULTS 兜底），不进
	// EnsureAllDefaults / PrivateCopy。
	ShortcutQuickTodo string `json:"shortcutQuickTodo"`
	// ShortcutOpenPromptLibrary 打开「个人数据」面板的快捷键，默认空（不占用任何
	// 按键，由用户在设置页按需录制）。第 10 个侧边栏面板不在 Alt+1..9 固定映射内，
	// 可达性靠该自定义键补位。一级面板改名后 json key 刻意保持不变，避免老设置
	// 被反序列化静默丢弃。标量字段零值即默认，不进 EnsureAllDefaults / PrivateCopy。
	// json key 必须与前端 settings store 的 shortcutOpenPromptLibrary 完全一致：
	// 不一致时保存会被 Go 反序列化静默丢弃，重启后自定义快捷键恒为空。
	ShortcutOpenPromptLibrary string `json:"shortcutOpenPromptLibrary"`
	// ShortcutOpenOverview 打开「概览」面板的快捷键。前端 settings.js 早已读写
	// "shortcutOpenOverview"，此前本结构体缺该字段导致 Go 反序列化静默忽略未知键，
	// 自定义快捷键重启即丢失；补齐字段即可让 Save→Get 往返闭环。
	// 标量字段零值即默认（前端 DEFAULTS 兜底），不进 EnsureAllDefaults / PrivateCopy。
	ShortcutOpenOverview string `json:"shortcutOpenOverview"`
	// ShortcutOpenWebLinks 打开网址速开弹窗的快捷键，默认 "Ctrl+Alt+W"。
	// 前端 loadShortcuts 对空值兜底默认值，清空/重置一律恢复默认键（无「禁用」语义）。
	// json key 必须与前端 settings store 的 shortcutOpenWebLinks 逐字一致。
	ShortcutOpenWebLinks string `json:"shortcutOpenWebLinks"`
	// SidebarOrder 侧边栏面板顺序（面板 id 列表，如 ["directory","ai",...]）。空值
	// = 默认顺序（向后兼容：老配置无此字段解析为 nil，前端归一化为默认顺序）。
	// 纯存储无后端语义：面板 id 合法性、缺失补齐与未知剔除归一化均在前端进行
	// （后端无面板 id 知识）。标量切片字段，零值即默认，不进 EnsureAllDefaults/
	// PrivateCopy（对齐 SearchExcludeDirs 先例）。
	SidebarOrder      []string `json:"sidebarOrder"`
	ObsidianPath      string   `json:"obsidianPath"`      // Obsidian 可执行文件自定义路径，留空表示未配置
	TessoaPath        string   `json:"tessoaPath"`        // tessoa 可执行文件自定义路径，留空表示未配置（打开资源管理器时优先探测 tessoa）
	FfmpegPath        string   `json:"ffmpegPath"`        // ffmpeg 可执行文件自定义路径，留空表示未配置（工具箱音频提取优先使用，未配置回退 PATH 探测，对齐 TessoaPath 先例）
	ThemeMode         string   `json:"themeMode"`         // 主题模式：system(跟随系统)/light/dark，空值按 system 处理
	DiffToolName      string   `json:"diffToolName"`      // 外部 diff 工具预设名：beyondcompare/winmerge/vscode/custom
	DiffToolPath      string   `json:"diffToolPath"`      // 外部 diff 工具可执行文件路径，留空表示未配置
	DiffToolArgs      string   `json:"diffToolArgs"`      // 外部 diff 工具参数模板，支持 {left} {right} 占位符
	DiffToolMergeArgs string   `json:"diffToolMergeArgs"` // 三向合并参数模板（custom 预设用），支持 {base} {local} {remote} {merged} 占位符；预设名非 custom 时由后端内置模板接管，本字段不消费
	// WebServe 浏览器访问通道配置段。指针形态区分「段缺失（老配置升级，视为未
	// 配置 → 默认开启）」与「显式 enabled:false（用户主动关闭）」——Go bool 零值
	// 为 false，非指针无法表达「默认 true」语义。加载后经 EnsureWebServeDefaults 补全。
	WebServe *WebServeSettings `json:"webServe,omitempty"`
	// Assets 素材缩略图设置段（素材管理面板设置区 D2 五项）。指针形态区分
	// 「老配置缺失 → 默认」与显式取值（对齐 WebServe 先例），加载后经
	// EnsureAssetsThumbsDefaults 补全。
	Assets *AssetThumbsSettings `json:"assets,omitempty"`
	// IPBan IP 认证失败自动封禁参数段（连接管控六期）。指针形态区分「老配置
	// 缺失 → 默认」与显式取值（对齐 WebServe/Assets 先例），加载后经
	// EnsureIPBanDefaults 补全；运行期经 SetIPBanConfig「保存+生效」单点热更。
	IPBan *IPBanSettings `json:"ipban,omitempty"`
	// Audit 审计日志留存设置段（连接管控十一期）。指针形态区分「老配置
	// 缺失 → 默认」与显式取值（对齐 IPBan 先例），加载后经
	// EnsureAuditDefaults 补全；运行期经 SetAuditConfig「保存+生效」单点热更。
	Audit *AuditSettings `json:"audit,omitempty"`
	// Dashboard 个人看板设置段（侧边栏「概览」M2 久未推进阈值）。指针形态区分
	// 「老配置缺失 → 默认 7 天」与显式取值（对齐 Audit 先例），加载后经
	// EnsureDashboardDefaults 补全。
	Dashboard *DashboardSettings `json:"dashboard,omitempty"`
}

// EnsureAllDefaults 各设置段默认值补全的 Ensure 串联单点：service.SettingsService
// Load 缓存 miss 分支、Save 入口与 App.GetSettings 降级分支三处消费。新增设置段
// （新指针段或新标量默认值组）时仅在此追加一行对应 EnsureXxx，禁止在消费点手抄
// 串联——手抄串联已连续漏配四处（六期加 IPBan 段漏降级分支、十一期加 Audit 段
// 漏降级分支 + 写入口漏拷等），单点化后新段天然覆盖全部消费点。
func (s *AppSettings) EnsureAllDefaults() {
	s.EnsureWebServeDefaults()
	s.EnsureTerminalDefaults()
	s.EnsureAssetsThumbsDefaults()
	s.EnsureIPBanDefaults()
	s.EnsureAuditDefaults()
	s.EnsureDashboardDefaults()
}

// PrivateCopy 指针段私有拷贝单点：值拷贝后将全部指针段（WebServe/Assets/IPBan/
// Audit）逐段再拷贝出新地址。三个设置写入口（SetWebServeConfig / SetIPBanConfig /
// SetAuditConfig）的合并写基底统一经此构造，保证传入 SettingsService.Save 的
// 对象不与 GetSettings 缓存共享任何指针段——Save 入口 Ensure 的 normalize 含
// 无条件字段赋值，作用于共享指针时与并发读者构成无同步写读竞态（值恒等故无
// 实际危害，但违反「消费方只读禁改」纪律，见 service/settings.go 并发口径）。
// 新增指针段时仅在此追加一段拷贝；TLS 等段内字段随段拷贝自然携带，无需单独处理。
// 段拷贝为浅拷贝：段内深字段（如 IPBan.Whitelist 切片）仍与原段共享底层数组，
// 消费方一律以整体替换段收尾、禁原地改段内切片（Whitelist 归一新建切片返回，
// 不改共享底层数组，现链路无污染）。
func (s *AppSettings) PrivateCopy() AppSettings {
	c := *s
	if s.WebServe != nil {
		seg := *s.WebServe
		c.WebServe = &seg
	}
	if s.Assets != nil {
		seg := *s.Assets
		c.Assets = &seg
	}
	if s.IPBan != nil {
		seg := *s.IPBan
		c.IPBan = &seg
	}
	if s.Audit != nil {
		seg := *s.Audit
		c.Audit = &seg
	}
	if s.Dashboard != nil {
		seg := *s.Dashboard
		c.Dashboard = &seg
	}
	return c
}

// EnsureWebServeDefaults 补全 webServe 段默认值：
//   - 段缺失（nil，含老配置升级与配置文件损坏降级）→ 默认开启 + 回环默认地址；
//   - 段存在但地址为空 → 仅补默认地址，enabled 尊重用户显式取值。
//
// 经 AppSettings.EnsureAllDefaults 在 SettingsService.Load/Save 与
// App.GetSettings 降级分支统一调用，保证所有消费方（桌面 startup、--serve
// 地址解析、前端 GetSettings）拿到的段始终完整可用。
func (s *AppSettings) EnsureWebServeDefaults() {
	if s.WebServe == nil {
		s.WebServe = &WebServeSettings{Enabled: true, BindAddress: DefaultWebServeBindAddress}
		return
	}
	if s.WebServe.BindAddress == "" {
		s.WebServe.BindAddress = DefaultWebServeBindAddress
	}
	// TLS 段零值即向后兼容默认（tls=false = 纯 HTTP；证书路径双空 = 自签引导），
	// 刻意不补默认值：TLS 是显式决策项，老配置升级必须保持原纯 HTTP 行为不变。
}

// EnsureTerminalDefaults 补全终端外观默认值并收敛越界值：
//   - 字号/回滚行数零值（老配置升级、字段缺失、损坏降级）→ 补默认（14 / 5000）；
//   - 手改配置文件越界值 → clamp 收敛到合法区间（字号 10-24、回滚 1000-10000），
//     防 xterm 拿到异常配置（字号过小不可读、过大破坏布局，scrollback 超限放大内存）；
//   - TerminalFontFamily 空串即默认 Cascadia Code 字体栈，不强制填充；
//   - TerminalOscNotifyEnabled bool 零值即默认（false 关闭），无需补默认。
//
// 经 AppSettings.EnsureAllDefaults 在 SettingsService.Load/Save 与
// App.GetSettings 降级分支统一调用，保证前端 GetSettings 拿到的三字段始终可用。
func (s *AppSettings) EnsureTerminalDefaults() {
	s.TerminalFontSize = clampTerminalInt(s.TerminalFontSize, MinTerminalFontSize, MaxTerminalFontSize, DefaultTerminalFontSize)
	s.TerminalScrollback = clampTerminalInt(s.TerminalScrollback, MinTerminalScrollback, MaxTerminalScrollback, DefaultTerminalScrollback)
}

// clampTerminalInt 零值回退默认，越界收敛到 [min, max]。
func clampTerminalInt(v, min, max, def int) int {
	if v == 0 {
		return def
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
