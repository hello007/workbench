package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"workbench/model"
	"workbench/util"
)

const (
	// webLinkSchemaVersion data/web_links.json 与导入导出文本的结构版本。
	webLinkSchemaVersion = 1
	// WebLinkFavoriteLimit 常用网址自动补足上限（固定项超出该数量时不截断）。
	WebLinkFavoriteLimit = 8
	// WebLinkTitleMaxRunes 标题长度上限（rune），超出截断并记 Warn。
	WebLinkTitleMaxRunes = 200
	// WebLinkNoteMaxRunes 备注长度上限（rune）。
	WebLinkNoteMaxRunes = 2000
	// WebLinkURIMaxRunes 网址长度上限（rune），超长 URL 撑坏列表与落盘。
	WebLinkURIMaxRunes = 4096
)

// webLinkFile data/web_links.json 与导入导出文本共用的顶层结构。
// ExportedAt 仅导出文本写入（omitempty）；落盘文件不带该字段。
// 顶层用对象而非裸数组：加 schemaVersion 等元字段不必再做结构迁移。
type webLinkFile struct {
	SchemaVersion int             `json:"schemaVersion"`
	ExportedAt    int64           `json:"exportedAt,omitempty"`
	Links         []model.WebLink `json:"links"`
}

// WebLinkService 网页地址缓存服务（侧边栏「个人数据」→「网页地址缓存」签页）。
//
// 惰性加载 + 内存缓存：首次访问读盘，此后以内存为准，每次写操作整体原子落盘。
// 条目数量由用户手工维护（通常几十条），整体重写成本可忽略。
//
// 全部写路径都先构造全量新列表，经 commitLocked 一次性落盘；落盘失败回滚
// 内存态，不出现「界面显示已改、磁盘仍是旧值」的半态。
//
// 注入点（测试用）：now 时钟。
type WebLinkService struct {
	configPath string

	mu     sync.Mutex
	links  []model.WebLink
	loaded bool

	now func() time.Time
}

// NewWebLinkService 创建网址缓存服务实例（configPath 通常为 data/web_links.json）。
func NewWebLinkService(configPath string) *WebLinkService {
	return &WebLinkService{
		configPath: configPath,
		now:        time.Now,
	}
}

// List 返回全部条目，按创建时间降序（同毫秒按 ID 降序稳定排序）。返回值是副本。
func (s *WebLinkService) List() ([]model.WebLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return nil, fmt.Errorf("加载网址失败: %w", err)
	}

	out := make([]model.WebLink, len(s.links))
	copy(out, s.links)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt > out[j].CreatedAt
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// Add 单条新增。URL 经 http(s) allowlist 与 RFC 3986 归一；标题为空时回落为
// 归一后的 URL；归一化 URL 与既有记录重复时拒绝（E_WEB_LINK_DUPLICATE）。
// ID / 时间戳 / 打开计数一律由后端生成，前端不可伪造。
func (s *WebLinkService) Add(draft model.WebLinkDraft) (model.WebLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLink{}, fmt.Errorf("加载网址失败: %w", err)
	}

	link, err := draftToWebLink(draft, s.now().UnixMilli())
	if err != nil {
		return model.WebLink{}, err
	}
	// 单条新增同样拒绝重复：归一化 URL 与既有任一条冲突即拒绝，不落盘。
	// 判定复用 webLinkURLKeys 单点（与 mergeWebLinks 同一归一化口径）。
	if conflict, dup := webLinkURLConflict(s.links, "", link.URL); dup {
		return model.WebLink{}, model.NewAppError(model.ErrCodeWebLinkDuplicate,
			"该网址已存在："+conflict)
	}
	id, err := newWebLinkID()
	if err != nil {
		return model.WebLink{}, err
	}
	link.ID = id

	next := make([]model.WebLink, 0, len(s.links)+1)
	next = append(next, s.links...)
	next = append(next, link)
	if err := s.commitLocked(next); err != nil {
		return model.WebLink{}, fmt.Errorf("保存网址失败: %w", err)
	}
	return link, nil
}

// Update 全量替换一条记录的可编辑字段（标题 / URL / 路径 / 标签 / 备注 /
// 已读 / 归档 / 固定）。CreatedAt / LastOpenedAt / OpenCount / Source 保留原值，
// UpdatedAt 由后端刷新——已读、归档、固定三个标志的切换同样走本方法。
// 改 URL 撞上其他记录返回 E_WEB_LINK_DUPLICATE；编辑不改 URL 时放行。
func (s *WebLinkService) Update(id string, draft model.WebLinkDraft) (model.WebLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLink{}, fmt.Errorf("加载网址失败: %w", err)
	}

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return model.WebLink{}, model.NewAppError(model.ErrCodeWebLinkNotFound, "网址记录不存在，可能已被删除")
	}

	prev := s.links[idx]
	link, err := draftToWebLink(draft, 0)
	if err != nil {
		return model.WebLink{}, err
	}
	// 编辑不改 URL 时放行（含存量重复记录场景，不阻断标题/标签等字段编辑）；
	// 改 URL 撞上其他记录时拒绝，排除自身 ID 防误判。判定复用 webLinkURLKeys
	// 单点（与 mergeWebLinks 同一归一化口径），不另造一套比较逻辑。
	if link.URL != prev.URL {
		if conflict, dup := webLinkURLConflict(s.links, id, link.URL); dup {
			return model.WebLink{}, model.NewAppError(model.ErrCodeWebLinkDuplicate,
				"该网址已存在："+conflict)
		}
	}
	link.ID = prev.ID
	link.CreatedAt = prev.CreatedAt
	link.UpdatedAt = s.now().UnixMilli()
	link.LastOpenedAt = prev.LastOpenedAt
	link.OpenCount = prev.OpenCount
	link.Source = prev.Source

	next := make([]model.WebLink, len(s.links))
	copy(next, s.links)
	next[idx] = link
	if err := s.commitLocked(next); err != nil {
		return model.WebLink{}, fmt.Errorf("保存网址失败: %w", err)
	}
	return link, nil
}

// Delete 物理删除一条网址记录。
func (s *WebLinkService) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return fmt.Errorf("加载网址失败: %w", err)
	}

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return model.NewAppError(model.ErrCodeWebLinkNotFound, "网址记录不存在，可能已被删除")
	}

	next := make([]model.WebLink, 0, len(s.links)-1)
	next = append(next, s.links[:idx]...)
	next = append(next, s.links[idx+1:]...)
	if err := s.commitLocked(next); err != nil {
		return fmt.Errorf("保存网址失败: %w", err)
	}
	return nil
}

// RecordOpen 记录一次打开：仅更新 LastOpenedAt 与 OpenCount++。
// 刻意不删除、不自动归档、不刷新 UpdatedAt（打开不算编辑）。
func (s *WebLinkService) RecordOpen(id string) (model.WebLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLink{}, fmt.Errorf("加载网址失败: %w", err)
	}

	idx := s.indexOfLocked(id)
	if idx < 0 {
		return model.WebLink{}, model.NewAppError(model.ErrCodeWebLinkNotFound, "网址记录不存在，可能已被删除")
	}

	link := s.links[idx]
	link.LastOpenedAt = s.now().UnixMilli()
	link.OpenCount++

	next := make([]model.WebLink, len(s.links))
	copy(next, s.links)
	next[idx] = link
	if err := s.commitLocked(next); err != nil {
		return model.WebLink{}, fmt.Errorf("保存网址失败: %w", err)
	}
	return link, nil
}

// AddFromText 剪贴板批量新增：每行一条，以 '|' 分隔四个可选字段
// 「URL | 标题 | 标签1,标签2 | 目录路径」。空行跳过；单行非法（非 http(s)、
// 路径非法、字段过多）计入 Failed 明细，不影响其余行成功；与既有记录归一化
// URL 重复的条目计入 Skipped 明细。全部条目一次原子落盘，失败无半态。
func (s *WebLinkService) AddFromText(text string) (model.WebLinkImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLinkImportResult{}, fmt.Errorf("加载网址失败: %w", err)
	}

	now := s.now().UnixMilli()
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	incoming := make([]model.WebLink, 0, len(lines))
	failed := []string{}
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) > 4 {
			failed = append(failed, fmt.Sprintf("第 %d 行：字段过多，最多 4 段（网址 | 标题 | 标签 | 目录）", i+1))
			continue
		}
		urlRaw := strings.TrimSpace(parts[0])
		title, tagsRaw, pathRaw := "", "", ""
		if len(parts) > 1 {
			title = strings.TrimSpace(parts[1])
		}
		if len(parts) > 2 {
			tagsRaw = strings.TrimSpace(parts[2])
		}
		if len(parts) > 3 {
			pathRaw = strings.TrimSpace(parts[3])
		}
		link, err := draftToWebLink(model.WebLinkDraft{
			Title:  title,
			URL:    urlRaw,
			Path:   pathRaw,
			Tags:   splitWebLinkTags(tagsRaw),
			Source: "clipboard",
		}, now)
		if err != nil {
			failed = append(failed, fmt.Sprintf("第 %d 行 %s：%s", i+1, urlRaw, webLinkErrMessage(err)))
			continue
		}
		id, err := newWebLinkID()
		if err != nil {
			return model.WebLinkImportResult{}, err
		}
		link.ID = id
		incoming = append(incoming, link)
	}

	merged, skipped := mergeWebLinks(s.links, incoming)
	added := len(merged) - len(s.links)
	if added > 0 {
		if err := s.commitLocked(merged); err != nil {
			return model.WebLinkImportResult{}, fmt.Errorf("保存网址失败: %w", err)
		}
	}
	return model.WebLinkImportResult{Added: added, Skipped: skipped, Failed: failed}, nil
}

// RewriteFolder 目录重命名 / 移动共用的前缀改键入口。
//
// 旧前缀下的全部后代 Path 按「恰等或 prefix/」边界一次性改写；新前缀为空串
// 表示移到虚拟根。禁止移入自身子树；目标侧已存在同 URL 记录时保留目标侧、
// 跳过源侧并计入明细（与导入共用 mergeWebLinks 去重单点）。
func (s *WebLinkService) RewriteFolder(oldPrefix, newPrefix string) (model.WebLinkFolderMoveResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLinkFolderMoveResult{}, fmt.Errorf("加载网址失败: %w", err)
	}

	next, moved, skipped, err := rewriteWebLinkPath(s.links, oldPrefix, newPrefix)
	if err != nil {
		return model.WebLinkFolderMoveResult{}, err
	}
	// 无条件落盘：rewriteWebLinkPath 在源侧零命中时已提前返回错误，走到此处
	// 必有新列表。源侧条目全部因归一化 URL 重复被跳过时 moved=0，但 next 已
	// 删除这些重复项，仍须原子落盘——否则界面返回「已跳过」而记录总数不变，
	// 内存与磁盘分叉（PRD 3.3 / 第 13 节裁决 5 / 验收 13）。
	if err := s.commitLocked(next); err != nil {
		return model.WebLinkFolderMoveResult{}, fmt.Errorf("保存网址失败: %w", err)
	}
	return model.WebLinkFolderMoveResult{Moved: moved, Skipped: skipped}, nil
}

// Favorites 常用网址：固定项全部置顶，不足 WebLinkFavoriteLimit 条时按
// OpenCount → LastOpenedAt → CreatedAt → ID 键链补足；已归档链接不参与自动
// 补足（固定项即使归档仍显示）。口径集中在 favoriteWebLinks 单点，供本期面板
// 与后续概览入口共用。
func (s *WebLinkService) Favorites() ([]model.WebLink, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return nil, fmt.Errorf("加载网址失败: %w", err)
	}
	return favoriteWebLinks(s.links, WebLinkFavoriteLimit), nil
}

// ExportJSON 导出全量字段为 JSON 文本（{schemaVersion, exportedAt, links}）。
// 纯文本出，不弹文件对话框、不感知桌面 / 浏览器通道。
func (s *WebLinkService) ExportJSON() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return "", fmt.Errorf("加载网址失败: %w", err)
	}
	links := make([]model.WebLink, len(s.links))
	copy(links, s.links)
	if links == nil {
		links = []model.WebLink{}
	}
	raw, err := json.MarshalIndent(webLinkFile{
		SchemaVersion: webLinkSchemaVersion,
		ExportedAt:    s.now().UnixMilli(),
		Links:         links,
	}, "", "  ")
	if err != nil {
		return "", fmt.Errorf("导出网址失败: %w", err)
	}
	return string(raw), nil
}

// ImportJSON 导入 JSON 文本（{schemaVersion, exportedAt, links}）。
//
// 整批校验：JSON 合法性、字段类型（json.Unmarshal 严格解析）、schemaVersion
// 兼容、每条 URL 的 http(s) allowlist 与归一化、路径归一、标签归一；任一条
// 非法即整批拒绝且不落盘。校验通过后按归一化 URL 去重（重复跳过并计明细），
// 其余追加，一次性原子落盘、失败无半态。不做整批覆盖 / 整批替换；导出文件
// 再次导入全部命中重复，等价于空操作。
func (s *WebLinkService) ImportJSON(text string) (model.WebLinkImportResult, error) {
	var file webLinkFile
	if err := json.Unmarshal([]byte(text), &file); err != nil {
		return model.WebLinkImportResult{}, model.WrapAppError(model.ErrCodeWebLinkImportInvalid, "导入文件不是合法的网址 JSON", err)
	}
	if file.SchemaVersion != 0 && file.SchemaVersion != webLinkSchemaVersion {
		return model.WebLinkImportResult{}, model.NewAppError(model.ErrCodeWebLinkImportInvalid,
			fmt.Sprintf("导入文件的 schemaVersion=%d 不兼容，当前支持 %d", file.SchemaVersion, webLinkSchemaVersion))
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.loadLocked(); err != nil {
		return model.WebLinkImportResult{}, fmt.Errorf("加载网址失败: %w", err)
	}

	now := s.now().UnixMilli()
	existingIDs := make(map[string]struct{}, len(s.links))
	for _, l := range s.links {
		existingIDs[l.ID] = struct{}{}
	}
	incoming := make([]model.WebLink, 0, len(file.Links))
	for i, link := range file.Links {
		normalized, err := normalizeWebLinkURL(link.URL)
		if err != nil {
			return model.WebLinkImportResult{}, model.NewAppError(model.ErrCodeWebLinkImportInvalid,
				fmt.Sprintf("导入第 %d 条网址非法：%s", i+1, webLinkErrMessage(err)))
		}
		path, err := normalizeWebLinkPath(link.Path)
		if err != nil {
			return model.WebLinkImportResult{}, model.NewAppError(model.ErrCodeWebLinkImportInvalid,
				fmt.Sprintf("导入第 %d 条目录路径非法：%s", i+1, webLinkErrMessage(err)))
		}
		link.URL = normalized
		link.Path = path
		link.Tags = normalizeWebLinkTags(link.Tags)
		link.Title = normalizeWebLinkText(link.Title, WebLinkTitleMaxRunes)
		link.Note = normalizeWebLinkText(link.Note, WebLinkNoteMaxRunes)
		link.Source = normalizeWebLinkSource(link.Source)
		if link.CreatedAt <= 0 {
			link.CreatedAt = now
		}
		if link.UpdatedAt <= 0 {
			link.UpdatedAt = link.CreatedAt
		}
		if link.LastOpenedAt < 0 {
			link.LastOpenedAt = 0
		}
		if link.OpenCount < 0 {
			link.OpenCount = 0
		}
		if link.ID == "" {
			link.ID, err = newWebLinkID()
		} else if _, dup := existingIDs[link.ID]; dup {
			link.ID, err = newWebLinkID()
		}
		if err != nil {
			return model.WebLinkImportResult{}, err
		}
		existingIDs[link.ID] = struct{}{}
		incoming = append(incoming, link)
	}

	merged, skipped := mergeWebLinks(s.links, incoming)
	added := len(merged) - len(s.links)
	if added > 0 {
		if err := s.commitLocked(merged); err != nil {
			return model.WebLinkImportResult{}, model.WrapAppError(model.ErrCodeWebLinkImportInvalid, "导入网址落盘失败", err)
		}
	}
	return model.WebLinkImportResult{Added: added, Skipped: skipped, Failed: []string{}}, nil
}

// loadLocked 惰性加载（调用方须持 s.mu）。文件缺失视为空列表；解析失败走
// util.BackupCorruptFile 留底后降级空列表，不阻塞面板打开；未知 schemaVersion
// 同样降级空列表，避免按新结构误读未来版本文件。
func (s *WebLinkService) loadLocked() error {
	if s.loaded {
		return nil
	}

	raw, err := os.ReadFile(s.configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.links = []model.WebLink{}
			s.loaded = true
			return nil
		}
		return err
	}

	var file webLinkFile
	if uerr := json.Unmarshal(raw, &file); uerr != nil {
		_, _ = util.BackupCorruptFile(s.configPath, raw)
		Logger().Warn("web link file corrupt, fallback to empty list",
			"path", s.configPath, "err", uerr)
		s.links = []model.WebLink{}
		s.loaded = true
		return nil
	}
	if file.SchemaVersion != 0 && file.SchemaVersion != webLinkSchemaVersion {
		// 未知版本与损坏文件同属「无法按当前结构安全读取」：留底原始字节后再降级，
		// 避免后续任意写入以空列表全量覆盖原文件且现场无据可查。
		_, _ = util.BackupCorruptFile(s.configPath, raw)
		Logger().Warn("web link file schema version unsupported, fallback to empty list",
			"path", s.configPath, "version", file.SchemaVersion)
		s.links = []model.WebLink{}
		s.loaded = true
		return nil
	}

	links := make([]model.WebLink, 0, len(file.Links))
	for i, link := range file.Links {
		reason := ""
		if link.ID == "" {
			reason = "missing id"
		} else {
			normalized, err := normalizeWebLinkURL(link.URL)
			if err != nil {
				reason = webLinkErrMessage(err)
			} else {
				link.URL = normalized
			}
		}
		if reason == "" {
			path, err := normalizeWebLinkPath(link.Path)
			if err != nil {
				reason = webLinkErrMessage(err)
			} else {
				link.Path = path
			}
		}
		if reason != "" {
			Logger().Warn("web link entry skipped", "index", i, "id", link.ID, "reason", reason)
			continue
		}
		link.Tags = normalizeWebLinkTags(link.Tags)
		link.Source = normalizeWebLinkSource(link.Source)
		if link.UpdatedAt <= 0 {
			link.UpdatedAt = link.CreatedAt
		}
		links = append(links, link)
	}
	s.links = links
	s.loaded = true
	return nil
}

// saveLocked 整体原子落盘（调用方须持 s.mu），统一走 util.SaveJSON。
func (s *WebLinkService) saveLocked() error {
	file := webLinkFile{SchemaVersion: webLinkSchemaVersion, Links: s.links}
	if file.Links == nil {
		file.Links = []model.WebLink{}
	}
	return util.SaveJSON(s.configPath, file)
}

// commitLocked 一次性替换内存态并落盘，失败回滚（调用方须持 s.mu）。
// 所有写路径共用本单点：落盘失败时 s.links 回到调用前的值，无半态。
func (s *WebLinkService) commitLocked(next []model.WebLink) error {
	prev := s.links
	s.links = next
	if err := s.saveLocked(); err != nil {
		s.links = prev
		return err
	}
	return nil
}

// indexOfLocked 按 ID 查找下标，未命中返回 -1（调用方须持 s.mu）。
func (s *WebLinkService) indexOfLocked(id string) int {
	for i := range s.links {
		if s.links[i].ID == id {
			return i
		}
	}
	return -1
}

// normalizeWebLinkURL URL 归一化单点：RFC 3986 §6.2.2（scheme/host 大小写、
// 百分号编码、默认端口）与 §6.2.3（点段、空路径）+ http(s) allowlist。
//
// 消费入口：新增 / 编辑 / 剪贴板批量导入 / 文件导入 / 目录改键去重 / 加载期
// 脏条目剔除。所有 URL 落盘前必经本函数，javascript: / file: / vscode: 等协议
// 在非 http(s) 判定处被拒，不进入列表。
func normalizeWebLinkURL(raw string) (string, error) {
	invalid := func(msg string) (string, error) {
		return "", model.NewAppError(model.ErrCodeWebLinkURLInvalid, msg)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return invalid("网址不能为空")
	}
	if len([]rune(raw)) > WebLinkURIMaxRunes {
		return invalid("网址过长")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return invalid("网址包含空白或控制字符")
		}
	}

	u, err := url.Parse(raw)
	if err != nil {
		return invalid("网址格式不正确：" + err.Error())
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return invalid("仅支持 http(s) 协议的网址")
	}
	if u.Host == "" || u.Opaque != "" {
		return invalid("网址缺少主机名")
	}

	host := strings.ToLower(u.Hostname())
	if host == "" {
		return invalid("网址缺少主机名")
	}
	netHost := host
	if strings.Contains(host, ":") { // IPv6 字面量需重新包上方括号
		netHost = "[" + host + "]"
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = "" // 默认端口归一：http://example.com:80/ ≡ http://example.com/
	}
	if port != "" {
		netHost += ":" + port
	}
	userinfo := ""
	if u.User != nil {
		userinfo = u.User.String() + "@"
	}

	path := removeURLDotSegments(normalizePercentEncoding(u.EscapedPath()))
	if path == "" {
		path = "/" // 空路径归一为 '/'
	}
	query := normalizePercentEncoding(u.RawQuery)
	fragment := normalizePercentEncoding(u.EscapedFragment())

	out := scheme + "://" + userinfo + netHost + path
	if u.ForceQuery || query != "" {
		out += "?" + query
	}
	if fragment != "" {
		out += "#" + fragment
	}
	return out, nil
}

// normalizePercentEncoding 百分号编码归一（RFC 3986 §6.2.2.1/§6.2.2.2）：
// 十六进制统一大写；未保留字符（ALPHA / DIGIT / '-' '.' '_' '~'）的百分号
// 编码解码回原字符，其余保留 %XX 大写形式。解码在前，使 %2e 归一为 '.' 后
// 能被点段移除，避免编码绕过。
func normalizePercentEncoding(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == '%' && i+2 < len(s) && isHexDigit(s[i+1]) && isHexDigit(s[i+2]) {
			value := hexDigit(s[i+1])<<4 | hexDigit(s[i+2])
			if isUnreservedByte(byte(value)) {
				b.WriteByte(byte(value))
			} else {
				b.WriteByte('%')
				b.WriteByte(upperHexDigit(s[i+1]))
				b.WriteByte(upperHexDigit(s[i+2]))
			}
			i += 3
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func isHexDigit(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexDigit(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

func upperHexDigit(c byte) byte {
	if c >= 'a' && c <= 'f' {
		return c - 'a' + 'A'
	}
	return c
}

func isUnreservedByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		c == '-' || c == '.' || c == '_' || c == '~'
}

// removeURLDotSegments 移除 URL path 中的 '.' / '..' 段（RFC 3986 §5.2.4）。
// 按 '/' 分段处理并保留空段（'/a//b' 与 '/a/b' 不等价，不可合并），保留尾部
// 斜杠（'/a/' 与 '/a' 不等价）；'..' 不越过绝对路径根。
func removeURLDotSegments(p string) string {
	if p == "" {
		return ""
	}
	segments := strings.Split(p, "/")
	out := make([]string, 0, len(segments))
	for i, seg := range segments {
		last := i == len(segments)-1
		switch seg {
		case ".":
			if last {
				out = append(out, "")
			}
		case "..":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
			if last {
				out = append(out, "")
			}
		default:
			out = append(out, seg)
		}
	}
	return strings.Join(out, "/")
}

// normalizeWebLinkPath 目录键归一（相对虚拟根）：'\'→'/'、去首尾 '/'、
// 拒绝空段 / '.' / '..' / NUL / '%' / '_' / 控制字符 / '|'（批量录入分隔符）。
// 空串表示虚拟根，合法。这些字符会破坏「恰等或 prefix/」前缀匹配或 SQLite
// LIKE 通配语义，写入前一律拒绝。
func normalizeWebLinkPath(path string) (string, error) {
	invalid := func(msg string) (string, error) {
		return "", model.NewAppError(model.ErrCodeWebLinkPathInvalid, msg)
	}
	p := strings.Trim(strings.ReplaceAll(path, "\\", "/"), "/")
	if p == "" {
		return "", nil
	}
	segments := strings.Split(p, "/")
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			return invalid("目录路径不能包含空段或相对段（. / ..）")
		}
		if strings.ContainsAny(seg, "\x00%_|") {
			return invalid("目录名不能包含 NUL / % / _ / | 等破坏前缀匹配的字符")
		}
		for _, r := range seg {
			if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
				return invalid("目录名不能包含空白或控制字符")
			}
		}
	}
	return strings.Join(segments, "/"), nil
}

// webLinkPathPrefixMatch 「恰等或 prefix/」边界匹配单点（大小写不敏感，
// 对齐 service/assets_db.go stripDirPathPrefix）。返回含前导 '/' 的后缀，
// 调用方直接拼新前缀；不命中返回 ok=false。禁裸 strings.HasPrefix，
// 否则 'a' 会误命中 'ab/x'。
func webLinkPathPrefixMatch(rel, prefix string) (suffix string, ok bool) {
	if strings.EqualFold(rel, prefix) {
		return "", true
	}
	if len(rel) > len(prefix) && rel[len(prefix)] == '/' && strings.EqualFold(rel[:len(prefix)], prefix) {
		return rel[len(prefix):], true
	}
	return "", false
}

// webLinkURLKeys 按归一化 URL 收集键集合（去重判定单点）。
//
// mergeWebLinks（文件导入 / 剪贴板批量 / 目录合并）与 webLinkURLConflict
// （单条新增 / 编辑）共用本函数，保证「归一化 URL 相同即重复」口径一致，
// 禁另造一套比较逻辑（如裸 EqualFold 或只比 host 不比 path）。
// excludeID 非空时排除该 ID 的记录（编辑排除自身，不误判）；既有记录加载期
// 已经 normalizeWebLinkURL 校验，对异常 URL 仅保守回落原串。
func webLinkURLKeys(links []model.WebLink, excludeID string) map[string]struct{} {
	keys := make(map[string]struct{}, len(links))
	for _, link := range links {
		if excludeID != "" && link.ID == excludeID {
			continue
		}
		key, err := normalizeWebLinkURL(link.URL)
		if err != nil {
			key = link.URL
		}
		keys[key] = struct{}{}
	}
	return keys
}

// webLinkURLConflict 判定候选 URL 是否与既有记录冲突（单条新增 / 编辑共用）。
// 命中返回归一化后的冲突 URL 供错误提示，未命中返回 ok=false。归一化与键
// 集合均复用 webLinkURLKeys（与 mergeWebLinks 同源），不另造一套。
func webLinkURLConflict(existing []model.WebLink, excludeID, candidateURL string) (string, bool) {
	key, err := normalizeWebLinkURL(candidateURL)
	if err != nil {
		return "", false // 非法 URL 由 draftToWebLink 先行拒绝，此处不重复报错
	}
	if _, hit := webLinkURLKeys(existing, excludeID)[key]; hit {
		return key, true
	}
	return "", false
}

// mergeWebLinks 按归一化 URL 去重合并单点：existing 全部保留（不覆盖），
// incoming 中与既有记录或本批前序条目重复的条目跳过并计入可理解明细。
// 消费入口：文件导入 / 剪贴板批量导入 / 目录合并；既有键集合复用
// webLinkURLKeys 单点，与单条新增/编辑的冲突判定同口径。
func mergeWebLinks(existing, incoming []model.WebLink) ([]model.WebLink, []string) {
	merged := make([]model.WebLink, 0, len(existing)+len(incoming))
	merged = append(merged, existing...)
	seen := webLinkURLKeys(existing, "")

	skipped := []string{}
	for _, link := range incoming {
		key, err := normalizeWebLinkURL(link.URL)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("%s：%s", link.URL, webLinkErrMessage(err)))
			continue
		}
		if _, dup := seen[key]; dup {
			skipped = append(skipped, fmt.Sprintf("%s：与既有记录重复，已跳过", key))
			continue
		}
		seen[key] = struct{}{}
		merged = append(merged, link)
	}
	return merged, skipped
}

// rewriteWebLinkPath 目录前缀改键单点：按「恰等或 prefix/」边界把旧前缀下
// 全部后代 Path 改写为新前缀，目标侧（不在旧前缀下的记录）与改写后的源侧
// 经 mergeWebLinks 合并去重（保留目标侧、跳过源侧并给明细）。
//
// 禁止移入自身子树、禁止操作虚拟根 oldPrefix=”、旧前缀零命中直接拒绝；
// newPrefix=” 表示移到根（剥去后缀前导 '/'）。一次性构造全量新列表返回，
// 由调用方原子落盘，失败无半态。
func rewriteWebLinkPath(links []model.WebLink, oldPrefix, newPrefix string) ([]model.WebLink, int, []string, error) {
	invalid := func(msg string) ([]model.WebLink, int, []string, error) {
		return nil, 0, nil, model.NewAppError(model.ErrCodeWebLinkFolderMoveInvalid, msg)
	}
	oldPath, err := normalizeWebLinkPath(oldPrefix)
	if err != nil {
		return nil, 0, nil, err
	}
	newPath, err := normalizeWebLinkPath(newPrefix)
	if err != nil {
		return nil, 0, nil, err
	}
	if oldPath == "" {
		return invalid("虚拟根目录不可重命名或移动")
	}
	if _, inside := webLinkPathPrefixMatch(newPath, oldPath); inside {
		return invalid("目录不能移入自身子树")
	}

	target := make([]model.WebLink, 0, len(links))
	source := make([]model.WebLink, 0)
	for _, link := range links {
		suffix, ok := webLinkPathPrefixMatch(link.Path, oldPath)
		if !ok {
			target = append(target, link)
			continue
		}
		relocated := link
		if newPath == "" {
			relocated.Path = strings.TrimPrefix(suffix, "/")
		} else {
			relocated.Path = newPath + suffix
		}
		source = append(source, relocated)
	}
	if len(source) == 0 {
		return invalid("旧目录下没有网址，无需改键")
	}

	merged, skipped := mergeWebLinks(target, source)
	moved := len(merged) - len(target)
	return merged, moved, skipped, nil
}

// favoriteWebLinks 常用网址口径单点：固定项（含已归档）全部置顶，不足 limit
// 条时按 OpenCount 降序 → LastOpenedAt 降序 → CreatedAt 降序 → ID 升序从
// 未归档非固定项补足；固定项多于 limit 时不截断。键链末级 ID 保证全序稳定。
func favoriteWebLinks(links []model.WebLink, limit int) []model.WebLink {
	if limit <= 0 {
		limit = WebLinkFavoriteLimit
	}
	less := func(a, b model.WebLink) bool {
		if a.OpenCount != b.OpenCount {
			return a.OpenCount > b.OpenCount
		}
		if a.LastOpenedAt != b.LastOpenedAt {
			return a.LastOpenedAt > b.LastOpenedAt
		}
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt > b.CreatedAt
		}
		return a.ID < b.ID
	}

	pinned := make([]model.WebLink, 0)
	candidates := make([]model.WebLink, 0, len(links))
	for _, link := range links {
		switch {
		case link.Pinned:
			pinned = append(pinned, link)
		case !link.Archived:
			candidates = append(candidates, link)
		}
	}
	sort.Slice(pinned, func(i, j int) bool { return less(pinned[i], pinned[j]) })
	out := append([]model.WebLink{}, pinned...)
	if len(out) < limit {
		sort.Slice(candidates, func(i, j int) bool { return less(candidates[i], candidates[j]) })
		need := limit - len(out)
		if need > len(candidates) {
			need = len(candidates)
		}
		out = append(out, candidates[:need]...)
	}
	return out
}

// draftToWebLink 把草稿归一为可落盘记录（不含 ID）。now 为创建 / 更新时间，
// 由调用方从 s.now() 取得；ID 由调用方生成。
func draftToWebLink(d model.WebLinkDraft, now int64) (model.WebLink, error) {
	normalized, err := normalizeWebLinkURL(d.URL)
	if err != nil {
		return model.WebLink{}, err
	}
	path, err := normalizeWebLinkPath(d.Path)
	if err != nil {
		return model.WebLink{}, err
	}
	title := normalizeWebLinkText(d.Title, WebLinkTitleMaxRunes)
	if title == "" {
		title = normalizeWebLinkText(normalized, WebLinkTitleMaxRunes)
	}
	return model.WebLink{
		Title:     title,
		URL:       normalized,
		Path:      path,
		Tags:      normalizeWebLinkTags(d.Tags),
		Note:      normalizeWebLinkText(d.Note, WebLinkNoteMaxRunes),
		Source:    normalizeWebLinkSource(d.Source),
		CreatedAt: now,
		UpdatedAt: now,
		Read:      d.Read,
		Archived:  d.Archived,
		Pinned:    d.Pinned,
	}, nil
}

// normalizeWebLinkTags 标签归一：去首尾空白、丢弃空项、按原顺序去重（照
// service/temp_todo.go normalizeTempTodoTags）。不排序：输入顺序带分组意图。
func normalizeWebLinkTags(tags []string) []string {
	if len(tags) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// splitWebLinkTags 剪贴板批量录入的标签段：按中英文逗号分隔，可带 '#' 前缀。
func splitWebLinkTags(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '，' })
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		tag := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(part), "#"))
		if tag != "" {
			out = append(out, tag)
		}
	}
	return out
}

// normalizeWebLinkText 标题 / 备注归一：去首尾空白、超长截断并记 Warn。
// 刻意保留内部换行与缩进（备注常含多行说明）。
func normalizeWebLinkText(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) > maxRunes {
		Logger().Warn("web link text truncated", "runeLen", len(runes), "limit", maxRunes)
		text = string(runes[:maxRunes])
	}
	return text
}

// normalizeWebLinkSource 来源归一：小写去空白，空值回落 manual；保留未知取值
// 以为后续自动采集留扩展点。
func normalizeWebLinkSource(source string) string {
	source = strings.ToLower(strings.TrimSpace(source))
	if source == "" {
		return "manual"
	}
	return source
}

// webLinkErrMessage 提取 AppError 的中文消息（明细里不暴露 "[E_XXX]" 前缀）。
func webLinkErrMessage(err error) string {
	var appErr *model.AppError
	if errors.As(err, &appErr) {
		return appErr.Message
	}
	return err.Error()
}

// newWebLinkID 生成 16 位小写 hex 随机 ID；熵源不可用时退化为纳秒时间戳。
func newWebLinkID() (string, error) {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("w%d", time.Now().UnixNano()), nil
	}
	return hex.EncodeToString(buf), nil
}
