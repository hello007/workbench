package model

// WebLink 网页地址缓存条目（侧边栏「个人数据」→「网页地址缓存」签页，
// data/web_links.json）。
//
// 与 Prompt / TempTodo 同构：扁平 JSON 清单 + 16 位 hex ID + Unix 毫秒时间戳。
// Path 是相对虚拟根的目录键（正斜杠分段、空串表示根目录）。目录节点有两个
// 来源：网址 Path 集合，以及 data/web_links.json 顶层 folders 显式目录清单
// （手动新建的空目录持久化，刷新/重启后仍可见）；二者在前端求并集后派生。
// 目录清单不新增 model struct，列举/创建/删除三方法均返回普通 []string。
// URL 落盘前经 http(s) allowlist 与 RFC 3986 语法归一。
//
// 打开动作只更新 LastOpenedAt 与 OpenCount，不自动删除、不自动归档；已读 /
// 归档 / 固定由用户手动标记。Source 为后续自动采集预留扩展点，本期仅使用
// manual / clipboard / import 三个值。
type WebLink struct {
	ID    string   `json:"id"`    // 16 位小写 hex 随机 ID；熵源失败退化为 w<纳秒>
	Title string   `json:"title"` // 标题，去首尾空白；为空时后端回落为归一后的 URL
	URL   string   `json:"url"`   // 归一后的 http(s) URL（RFC 3986 §6.2.2/§6.2.3）
	Path  string   `json:"path"`  // 虚拟目录键，空串表示根目录
	Tags  []string `json:"tags"`  // 自由文本标签，去首尾空白 + 丢弃空项 + 按原顺序去重
	Note  string   `json:"note"`  // 备注，保留换行
	// Source 录入来源：manual（单条新增）/ clipboard（剪贴板批量）/ import（文件导入）。
	// 保留未知取值，供后续自动采集扩展，不做白名单硬拒。
	Source string `json:"source"`
	// CreatedAt 创建时间（Unix 毫秒）。编辑不改变该字段。
	CreatedAt int64 `json:"createdAt"`
	// UpdatedAt 最近编辑时间（Unix 毫秒）；创建时等于 CreatedAt。
	// 打开动作刻意不刷新该字段（打开不算编辑）。
	UpdatedAt int64 `json:"updatedAt"`
	// LastOpenedAt 最近打开时间（Unix 毫秒）；0 = 从未打开。
	LastOpenedAt int64 `json:"lastOpenedAt"`
	// OpenCount 累计打开次数；每次打开 +1。
	OpenCount int  `json:"openCount"`
	Read      bool `json:"read"`     // 用户手动标记已读
	Archived  bool `json:"archived"` // 用户手动归档；归档项不参与常用网址自动补足
	Pinned    bool `json:"pinned"`   // 固定置顶；即使归档仍显示在常用网址
}

// WebLinkDraft 新增 / 编辑入参。
//
// 与 WebLink 的区别：不含 ID 与任何时间戳 / 打开计数——这些字段一律由 service
// 填充，禁止前端伪造。已读 / 归档 / 固定三个标志也并入本结构，编辑时全量替换
// （不单独造三个 setter 方法）。
type WebLinkDraft struct {
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	Path     string   `json:"path"`
	Tags     []string `json:"tags"`
	Note     string   `json:"note"`
	Source   string   `json:"source"`
	Read     bool     `json:"read"`
	Archived bool     `json:"archived"`
	Pinned   bool     `json:"pinned"`
}

// WebLinkImportResult 批量导入 / 文件导入结果。
//
// Skipped 是「按归一化 URL 与既有记录重复而跳过」的可理解明细（保留既有记录，
// 不覆盖）；Failed 是剪贴板逐行解析中「非 http(s) / 非法路径」的失败明细。
// 文件导入走整批校验，任一条非法即整体失败，不产生逐条明细。
type WebLinkImportResult struct {
	Added   int      `json:"added"`
	Skipped []string `json:"skipped"`
	Failed  []string `json:"failed"`
}

// WebLinkFolderMoveResult 目录重命名 / 移动结果。
//
// Moved 是实际迁入新前缀的条目数；Skipped 是目标侧已存在同 URL 记录时
// 「保留目标侧、跳过源侧」的可理解明细。
type WebLinkFolderMoveResult struct {
	Moved   int      `json:"moved"`
	Skipped []string `json:"skipped"`
}
