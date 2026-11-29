package service

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"workbench/model"
)

func newTestWebLinkService(t *testing.T) *WebLinkService {
	t.Helper()
	return NewWebLinkService(filepath.Join(t.TempDir(), "web_links.json"))
}

func mustListWebLink(t *testing.T, svc *WebLinkService) []model.WebLink {
	t.Helper()
	list, err := svc.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	return list
}

func isWebLinkCode(err error, code string) bool {
	var appErr *model.AppError
	return errors.As(err, &appErr) && appErr.Code == code
}

func TestWebLinkAddAndList(t *testing.T) {
	svc := newTestWebLinkService(t)
	svc.now = fixedClock(time.UnixMilli(1000))

	created, err := svc.Add(model.WebLinkDraft{
		Title: "  中文文档 ",
		URL:   "HTTP://EXAMPLE.com:80/a/./b/../c",
		Path:  "工作\\文档",
		Tags:  []string{" 前端 ", "前端", "", "后端"},
		Note:  "第一行\n第二行",
	})
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if created.ID == "" {
		t.Fatal("Add() 未生成 ID")
	}
	if created.URL != "http://example.com/a/c" {
		t.Errorf("URL 未归一，got %q", created.URL)
	}
	if created.Title != "中文文档" {
		t.Errorf("标题未归一，got %q", created.Title)
	}
	if created.Path != "工作/文档" {
		t.Errorf("路径未归一（反斜杠未转正斜杠），got %q", created.Path)
	}
	if len(created.Tags) != 2 || created.Tags[0] != "前端" || created.Tags[1] != "后端" {
		t.Errorf("标签未归一去重，got %v", created.Tags)
	}
	if created.Note != "第一行\n第二行" {
		t.Errorf("备注未保留换行，got %q", created.Note)
	}
	if created.Source != "manual" {
		t.Errorf("来源未回落 manual，got %q", created.Source)
	}
	if created.CreatedAt != 1000 || created.UpdatedAt != 1000 {
		t.Errorf("时间戳 = (%d,%d), want (1000,1000)", created.CreatedAt, created.UpdatedAt)
	}
	if created.LastOpenedAt != 0 || created.OpenCount != 0 || created.Read || created.Archived || created.Pinned {
		t.Errorf("新增记录不应带打开/已读/归档/固定态，got %+v", created)
	}

	list, err := svc.List()
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("List() = %+v, want 单条且 ID 一致", list)
	}
}

func TestWebLinkAddUpdateRejectsDuplicateURL(t *testing.T) {
	svc := newTestWebLinkService(t)

	// 既有两条：first 用 RFC 3986 等价形态录入（归一后 http://example.com/a/），
	// second 为独立网址；两者标题均为中文，覆盖中文数据路径。
	first, err := svc.Add(model.WebLinkDraft{
		Title: "中文网址一",
		URL:   "HTTP://EXAMPLE.com:80/a/./",
		Path:  "工作/文档",
	})
	if err != nil {
		t.Fatalf("前置 Add(first) error = %v", err)
	}
	second, err := svc.Add(model.WebLinkDraft{Title: "中文网址二", URL: "https://example.com/b"})
	if err != nil {
		t.Fatalf("前置 Add(second) error = %v", err)
	}
	before := mustListWebLink(t, svc)

	t.Run("新增撞车被拒（RFC 3986 等价形态）", func(t *testing.T) {
		_, err := svc.Add(model.WebLinkDraft{
			Title: "重复的中文标题",
			URL:   "http://example.com:80/a/", // 与 first 归一化后相同
			Path:  "另一个目录",
		})
		if !isWebLinkCode(err, model.ErrCodeWebLinkDuplicate) {
			t.Fatalf("Add() error = %v, want %s", err, model.ErrCodeWebLinkDuplicate)
		}
		var appErr *model.AppError
		if !errors.As(err, &appErr) || !strings.Contains(appErr.Message, "http://example.com/a") {
			t.Errorf("重复错误应含归一化后的网址，便于理解，got %v", err)
		}
		if list := mustListWebLink(t, svc); len(list) != len(before) {
			t.Fatalf("重复新增被拒后列表不应变化，got %d 条, want %d", len(list), len(before))
		}
	})

	t.Run("编辑改 URL 撞车被拒", func(t *testing.T) {
		_, err := svc.Update(second.ID, model.WebLinkDraft{
			Title: "改标题并撞车",
			URL:   "HTTP://EXAMPLE.com:80/a/", // 与 first 归一化后相同
		})
		if !isWebLinkCode(err, model.ErrCodeWebLinkDuplicate) {
			t.Fatalf("Update() error = %v, want %s", err, model.ErrCodeWebLinkDuplicate)
		}
		for _, l := range mustListWebLink(t, svc) {
			if l.ID == second.ID && (l.Title != "中文网址二" || l.URL != "https://example.com/b") {
				t.Errorf("撞车编辑被拒后字段被改，got %+v", l)
			}
		}
	})

	t.Run("编辑不改 URL 放行", func(t *testing.T) {
		updated, err := svc.Update(second.ID, model.WebLinkDraft{
			Title: "只改标题",
			URL:   "https://example.com/b", // 与自身原 URL 完全一致
			Tags:  []string{"新标签"},
			Read:  true,
		})
		if err != nil {
			t.Fatalf("编辑不改 URL 应放行，Update() error = %v", err)
		}
		if updated.Title != "只改标题" || !updated.Read || len(updated.Tags) != 1 {
			t.Errorf("编辑结果 = %+v, want 标题/标签/已读均生效", updated)
		}
	})

	t.Run("自身 ID 不误判", func(t *testing.T) {
		// 传自身原 URL 的归一化等价形态：归一化后与自身相等，须放行，
		// 不得把自身判成「与其他记录重复」。
		updated, err := svc.Update(first.ID, model.WebLinkDraft{
			Title: "改写中文标题",
			URL:   "http://example.com/a/",
		})
		if err != nil {
			t.Fatalf("自身归一化等价 URL 不应被判重复，Update() error = %v", err)
		}
		if updated.Title != "改写中文标题" || updated.URL != "http://example.com/a/" {
			t.Errorf("编辑结果 = %+v", updated)
		}

		// 单点函数直测：排除自身 ID 后不冲突；不排除自身则命中（证明排除生效）；
		// 改成其他记录的 URL 仍须判定冲突。
		links := mustListWebLink(t, svc)
		if _, dup := webLinkURLConflict(links, first.ID, "http://example.com/a/"); dup {
			t.Error("排除自身 ID 后不应判定冲突")
		}
		if _, dup := webLinkURLConflict(links, "", "http://example.com/a/"); !dup {
			t.Error("不排除自身 ID 时应命中自身原 URL（排除逻辑的对照面）")
		}
		if _, dup := webLinkURLConflict(links, first.ID, "https://example.com/b"); !dup {
			t.Error("改 URL 撞上其他记录应判定冲突")
		}
	})

	t.Run("编辑改到全新 URL 放行", func(t *testing.T) {
		updated, err := svc.Update(second.ID, model.WebLinkDraft{
			Title: "改到全新网址",
			URL:   "https://example.com/new",
		})
		if err != nil {
			t.Fatalf("改到全新 URL 不应被误拒，Update() error = %v", err)
		}
		if updated.URL != "https://example.com/new" {
			t.Errorf("编辑结果 URL = %q", updated.URL)
		}
	})

	t.Run("去重拒绝后合法新增仍可落盘", func(t *testing.T) {
		created, err := svc.Add(model.WebLinkDraft{Title: "合法新网址", URL: "https://example.com/c"})
		if err != nil {
			t.Fatalf("合法新增不应被误拒，Add() error = %v", err)
		}
		if created.ID == "" {
			t.Error("合法新增未生成 ID")
		}
		if list := mustListWebLink(t, svc); len(list) != len(before)+1 {
			t.Errorf("合法新增后条数 = %d, want %d", len(list), len(before)+1)
		}
	})
}

func TestWebLinkUpdateDeleteAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "web_links.json")
	svc := NewWebLinkService(path)
	svc.now = fixedClock(time.UnixMilli(1000))
	created, err := svc.Add(model.WebLinkDraft{Title: "旧标题", URL: "http://example.com/old", Note: "旧备注"})
	if err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}

	// 重载后仍可读到全量字段（持久化验证）
	reloaded := NewWebLinkService(path)
	list, err := reloaded.List()
	if err != nil || len(list) != 1 || list[0].ID != created.ID || list[0].Note != "旧备注" {
		t.Fatalf("重载结果 = %+v, err = %v", list, err)
	}

	reloaded.now = fixedClock(time.UnixMilli(5000))
	if _, err := reloaded.RecordOpen(created.ID); err != nil {
		t.Fatalf("前置 RecordOpen() error = %v", err)
	}
	updated, err := reloaded.Update(created.ID, model.WebLinkDraft{
		Title:    "新标题",
		URL:      "https://EXAMPLE.com:443/new",
		Path:     "归档/中文",
		Tags:     []string{"标签", "标签"},
		Source:   "import", // 前端尝试伪造来源，后端须保留原值
		Read:     true,
		Archived: true,
		Pinned:   true,
	})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.URL != "https://example.com/new" || updated.Title != "新标题" {
		t.Errorf("编辑后的 URL/标题 = (%q,%q)", updated.URL, updated.Title)
	}
	if updated.CreatedAt != 1000 || updated.UpdatedAt != 5000 {
		t.Errorf("编辑时间字段 = (%d,%d), want (1000,5000)", updated.CreatedAt, updated.UpdatedAt)
	}
	if updated.LastOpenedAt != 5000 || updated.OpenCount != 1 {
		t.Errorf("编辑不应改打开态 = (%d,%d), want (5000,1)", updated.LastOpenedAt, updated.OpenCount)
	}
	if updated.Source != "manual" {
		t.Errorf("编辑不应改来源，got %q", updated.Source)
	}
	if !updated.Read || !updated.Archived || !updated.Pinned {
		t.Errorf("已读/归档/固定标志未生效，got %+v", updated)
	}
	if len(updated.Tags) != 1 || updated.Tags[0] != "标签" {
		t.Errorf("编辑后标签未去重，got %v", updated.Tags)
	}

	if err := reloaded.Delete(created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if list := mustListWebLink(t, reloaded); len(list) != 0 {
		t.Errorf("删除后仍有 %d 条", len(list))
	}
	if err := reloaded.Delete(created.ID); !isWebLinkCode(err, model.ErrCodeWebLinkNotFound) {
		t.Errorf("重复删除 error = %v, want %s", err, model.ErrCodeWebLinkNotFound)
	}
	if _, err := reloaded.Update("missing", model.WebLinkDraft{URL: "http://example.com"}); !isWebLinkCode(err, model.ErrCodeWebLinkNotFound) {
		t.Errorf("更新不存在条目 error = %v, want %s", err, model.ErrCodeWebLinkNotFound)
	}
}

func TestWebLinkRejectsInvalidInput(t *testing.T) {
	cases := []struct {
		name string
		url  string
		path string
		code string
	}{
		{"空网址", "", "", model.ErrCodeWebLinkURLInvalid},
		{"javascript 协议", "javascript:alert(1)", "", model.ErrCodeWebLinkURLInvalid},
		{"file 协议", "file:///C:/secret", "", model.ErrCodeWebLinkURLInvalid},
		{"vscode 协议", "vscode://file/a", "", model.ErrCodeWebLinkURLInvalid},
		{"ftp 协议", "ftp://example.com/a", "", model.ErrCodeWebLinkURLInvalid},
		{"无协议", "//example.com/a", "", model.ErrCodeWebLinkURLInvalid},
		{"缺主机名", "http:///a", "", model.ErrCodeWebLinkURLInvalid},
		{"空白字符", "http://exa mple.com", "", model.ErrCodeWebLinkURLInvalid},
		{"畸形转义", "https://example.com/%zz", "", model.ErrCodeWebLinkURLInvalid},
		{"非法目录字符", "http://example.com/a", "a/%b", model.ErrCodeWebLinkPathInvalid},
		{"相对段目录", "http://example.com/a", "a/../b", model.ErrCodeWebLinkPathInvalid},
		{"空段目录", "http://example.com/a", "a//b", model.ErrCodeWebLinkPathInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := newTestWebLinkService(t)
			_, err := svc.Add(model.WebLinkDraft{URL: tc.url, Path: tc.path})
			if !isWebLinkCode(err, tc.code) {
				t.Fatalf("Add() error = %v, want %s", err, tc.code)
			}
			if list := mustListWebLink(t, svc); len(list) != 0 {
				t.Errorf("非法输入不应落盘，got %d 条", len(list))
			}
		})
	}
}

func TestWebLinkNormalizeURL(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"http://EXAMPLE.com", "http://example.com/"},
		{"http://example.com:80/", "http://example.com/"},
		{"HTTPS://Example.COM:443", "https://example.com/"},
		{"http://example.com/a/./b/../c", "http://example.com/a/c"},
		{"http://example.com/%2e%2e/x", "http://example.com/x"},
		{"http://example.com/%7euser", "http://example.com/~user"},
		{"http://example.com/a//b", "http://example.com/a//b"},
		{"http://example.com/a/?q=%7e#%41", "http://example.com/a/?q=~#A"},
		{"http://[::1]:80/", "http://[::1]/"},
		{"http://example.com/中文", "http://example.com/" + url.PathEscape("中文")},
		{"https://example.com:8443/a/", "https://example.com:8443/a/"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := normalizeWebLinkURL(tc.raw)
			if err != nil {
				t.Fatalf("normalizeWebLinkURL(%q) error = %v", tc.raw, err)
			}
			if got != tc.want {
				t.Errorf("normalizeWebLinkURL(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
	// 归一化幂等：等价形态互相等价
	left, _ := normalizeWebLinkURL("http://EXAMPLE.com")
	right, _ := normalizeWebLinkURL("http://example.com:80/")
	if left != right {
		t.Errorf("RFC 3986 等价形态归一后不相等: %q vs %q", left, right)
	}
}

func TestWebLinkMergeDeduplicatesByNormalizedURL(t *testing.T) {
	existing := []model.WebLink{
		{ID: "e1", URL: "http://EXAMPLE.com"},
		{ID: "e2", URL: "https://example.com/other"},
	}
	incoming := []model.WebLink{
		{ID: "i1", URL: "http://example.com:80/"},        // 与 e1 重复
		{ID: "i2", URL: "http://example.com/a/./b/../c"}, // 新
		{ID: "i3", URL: "http://example.com/a/c"},        // 与 i2 重复（本批内）
		{ID: "i4", URL: "javascript:alert(1)"},           // 非法协议
	}
	merged, skipped := mergeWebLinks(existing, incoming)
	if len(merged) != 3 || merged[0].ID != "e1" || merged[1].ID != "e2" || merged[2].ID != "i2" {
		t.Fatalf("merged = %+v, want e1/e2/i2（保留既有、跳过重复）", merged)
	}
	if len(skipped) != 3 {
		t.Fatalf("skipped = %v, want 3 条明细", skipped)
	}
	if !strings.Contains(skipped[0], "http://example.com/") || !strings.Contains(skipped[0], "重复") {
		t.Errorf("重复明细不可理解，got %q", skipped[0])
	}
}

func TestWebLinkRecordOpenOnlyTouchesTwoFields(t *testing.T) {
	svc := newTestWebLinkService(t)
	clock := time.UnixMilli(1000)
	svc.now = func() time.Time { return clock }
	created, err := svc.Add(model.WebLinkDraft{Title: "中文标题", URL: "http://example.com/a", Read: true, Archived: true, Pinned: true})
	if err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}

	clock = time.UnixMilli(2000)
	opened, err := svc.RecordOpen(created.ID)
	if err != nil {
		t.Fatalf("RecordOpen() error = %v", err)
	}
	if opened.LastOpenedAt != 2000 || opened.OpenCount != 1 {
		t.Errorf("打开态 = (%d,%d), want (2000,1)", opened.LastOpenedAt, opened.OpenCount)
	}
	if opened.CreatedAt != 1000 || opened.UpdatedAt != 1000 {
		t.Errorf("打开不应改创建/编辑时间，got (%d,%d)", opened.CreatedAt, opened.UpdatedAt)
	}
	if !opened.Read || !opened.Archived || !opened.Pinned {
		t.Errorf("打开不应清除已读/归档/固定态，got %+v", opened)
	}
	list := mustListWebLink(t, svc)
	if len(list) != 1 || list[0].ID != created.ID {
		t.Errorf("打开后记录应保留，got %+v", list)
	}

	clock = time.UnixMilli(3000)
	if _, err := svc.RecordOpen(created.ID); err != nil {
		t.Fatalf("第二次 RecordOpen() error = %v", err)
	}
	again := mustListWebLink(t, svc)
	if again[0].LastOpenedAt != 3000 || again[0].OpenCount != 2 {
		t.Errorf("累计打开次数错误，got %+v", again[0])
	}
	if _, err := svc.RecordOpen("missing"); !isWebLinkCode(err, model.ErrCodeWebLinkNotFound) {
		t.Errorf("打开不存在条目 error = %v, want %s", err, model.ErrCodeWebLinkNotFound)
	}
}

func TestWebLinkFavoriteOrdering(t *testing.T) {
	links := []model.WebLink{
		{ID: "c", URL: "http://example.com/c", OpenCount: 5, CreatedAt: 30},
		{ID: "archived", URL: "http://example.com/archived", OpenCount: 99, Archived: true},
		{ID: "p1", URL: "http://example.com/p1", Pinned: true, OpenCount: 0, CreatedAt: 10},
		{ID: "p2", URL: "http://example.com/p2", Pinned: true, Archived: true, OpenCount: 0, CreatedAt: 20},
		{ID: "d", URL: "http://example.com/d", OpenCount: 7, CreatedAt: 40},
		{ID: "e", URL: "http://example.com/e", OpenCount: 7, CreatedAt: 40}, // 与 d 同键，ID 升序在前
		{ID: "f", URL: "http://example.com/f", OpenCount: 1, LastOpenedAt: 900, CreatedAt: 10},
		{ID: "g", URL: "http://example.com/g", OpenCount: 1, LastOpenedAt: 800, CreatedAt: 10},
		{ID: "h", URL: "http://example.com/h", OpenCount: 1, LastOpenedAt: 800, CreatedAt: 50},
		{ID: "i", URL: "http://example.com/i", OpenCount: 0, CreatedAt: 60},
		{ID: "j", URL: "http://example.com/j", OpenCount: 0, CreatedAt: 70},
		{ID: "k", URL: "http://example.com/k", OpenCount: 0, CreatedAt: 80},
	}
	got := favoriteWebLinks(links, WebLinkFavoriteLimit)
	if len(got) != 8 {
		t.Fatalf("常用网址条数 = %d, want 8", len(got))
	}
	// 固定项内部同样按键链排序：p2 的 CreatedAt=20 > p1 的 10，故 p2 在前；
	// 已归档的固定项仍显示（p2）。
	if got[0].ID != "p2" || got[1].ID != "p1" {
		t.Errorf("固定项未置顶（含已归档固定项），got %s,%s", got[0].ID, got[1].ID)
	}
	for _, l := range got {
		if l.ID == "archived" {
			t.Error("已归档非固定项不应参与自动补足")
		}
	}
	// 自动补足段：d/e（7 次，ID 升序）→ c（5 次）→ f（最近打开 900）→
	// h（最近打开 800 且 CreatedAt=50）→ g（同 800 但 CreatedAt=10）。
	wantTail := []string{"d", "e", "c", "f", "h", "g"}
	for i, want := range wantTail {
		if got[i+2].ID != want {
			t.Errorf("第 %d 位 = %s, want %s（键链 OpenCount→LastOpenedAt→CreatedAt→ID）", i+3, got[i+2].ID, want)
		}
	}
	// 固定项超过上限时不截断
	manyPinned := make([]model.WebLink, 0, 10)
	for i := 0; i < 10; i++ {
		manyPinned = append(manyPinned, model.WebLink{ID: string(rune('a' + i)), URL: "http://example.com/" + string(rune('a'+i)), Pinned: true})
	}
	if got := favoriteWebLinks(manyPinned, WebLinkFavoriteLimit); len(got) != 10 {
		t.Errorf("固定项超上限时被截断 = %d, want 10", len(got))
	}
}

func TestWebLinkFavoritesService(t *testing.T) {
	svc := newTestWebLinkService(t)
	for i := 0; i < 3; i++ {
		if _, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/" + string(rune('a'+i))}); err != nil {
			t.Fatalf("前置 Add() error = %v", err)
		}
	}
	got, err := svc.Favorites()
	if err != nil {
		t.Fatalf("Favorites() error = %v", err)
	}
	if len(got) != 3 {
		t.Errorf("Favorites() = %d 条, want 3（不足 8 条时全量返回）", len(got))
	}
}

func TestWebLinkRewriteFolderBoundaryAndMerge(t *testing.T) {
	links := []model.WebLink{
		{ID: "1", URL: "http://example.com/1", Path: "a"},
		{ID: "2", URL: "http://example.com/2", Path: "a/x"},
		{ID: "3", URL: "http://example.com/3", Path: "ab/x"},
		{ID: "4", URL: "http://example.com/4", Path: ""},
	}

	t.Run("恰等或 prefix 边界，不误命中 ab/x", func(t *testing.T) {
		next, moved, skipped, err := rewriteWebLinkPath(links, "a", "b")
		if err != nil {
			t.Fatalf("rewriteWebLinkPath() error = %v", err)
		}
		if moved != 2 || len(skipped) != 0 || len(next) != 4 {
			t.Fatalf("moved=%d skipped=%v next=%d, want (2, 空, 4)", moved, skipped, len(next))
		}
		byID := map[string]string{}
		for _, l := range next {
			byID[l.ID] = l.Path
		}
		if byID["1"] != "b" || byID["2"] != "b/x" {
			t.Errorf("后代未改键，got %v", byID)
		}
		if byID["3"] != "ab/x" || byID["4"] != "" {
			t.Errorf("非后代被误改，got %v", byID)
		}
	})

	t.Run("允许移到根", func(t *testing.T) {
		next, _, _, err := rewriteWebLinkPath(links, "a", "")
		if err != nil {
			t.Fatalf("rewriteWebLinkPath() error = %v", err)
		}
		byID := map[string]string{}
		for _, l := range next {
			byID[l.ID] = l.Path
		}
		if byID["1"] != "" || byID["2"] != "x" {
			t.Errorf("移到根未剥前导斜杠，got %v", byID)
		}
	})

	t.Run("禁止移入自身子树与操作虚拟根", func(t *testing.T) {
		for _, tc := range []struct{ old, new string }{
			{"a", "a/sub"}, {"a", "a"}, {"A/x", "a/x/y"}, {"", "b"},
		} {
			_, _, _, err := rewriteWebLinkPath(links, tc.old, tc.new)
			if !isWebLinkCode(err, model.ErrCodeWebLinkFolderMoveInvalid) {
				t.Errorf("rewriteWebLinkPath(%q,%q) error = %v, want %s", tc.old, tc.new, err, model.ErrCodeWebLinkFolderMoveInvalid)
			}
		}
	})

	t.Run("旧前缀零命中与非法前缀", func(t *testing.T) {
		if _, _, _, err := rewriteWebLinkPath(links, "not-exist", "b"); !isWebLinkCode(err, model.ErrCodeWebLinkFolderMoveInvalid) {
			t.Errorf("零命中 error = %v, want %s", err, model.ErrCodeWebLinkFolderMoveInvalid)
		}
		if _, _, _, err := rewriteWebLinkPath(links, "a", "b/%x"); !isWebLinkCode(err, model.ErrCodeWebLinkPathInvalid) {
			t.Errorf("非法新前缀 error = %v, want %s", err, model.ErrCodeWebLinkPathInvalid)
		}
	})

	t.Run("目标合并：重复 URL 保留目标侧并给明细", func(t *testing.T) {
		withTarget := append([]model.WebLink{}, links...)
		withTarget = append(withTarget, model.WebLink{ID: "target", URL: "http://EXAMPLE.com:80/1", Path: "b"})
		next, moved, skipped, err := rewriteWebLinkPath(withTarget, "a", "b")
		if err != nil {
			t.Fatalf("rewriteWebLinkPath() error = %v", err)
		}
		if moved != 1 || len(skipped) != 1 {
			t.Fatalf("moved=%d skipped=%v, want (1, 1 条明细)", moved, skipped)
		}
		if !strings.Contains(skipped[0], "重复") {
			t.Errorf("合并明细不可理解，got %q", skipped[0])
		}
		foundTarget, foundSource1 := false, false
		for _, l := range next {
			if l.ID == "target" {
				foundTarget = true
			}
			if l.ID == "1" {
				foundSource1 = true
			}
		}
		if !foundTarget || foundSource1 {
			t.Errorf("应保留目标侧、跳过源侧，next = %+v", next)
		}
	})
}

func TestWebLinkRewriteFolderServiceAtomic(t *testing.T) {
	svc := newTestWebLinkService(t)
	if _, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/1", Path: "中文目录/子目录"}); err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}
	if _, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/2", Path: "中文目录"}); err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}
	result, err := svc.RewriteFolder("中文目录", "新目录")
	if err != nil || result.Moved != 2 {
		t.Fatalf("RewriteFolder() = %+v, err = %v, want Moved=2", result, err)
	}
	list := mustListWebLink(t, svc)
	for _, l := range list {
		if !strings.HasPrefix(l.Path, "新目录") {
			t.Errorf("改键后 Path = %q", l.Path)
		}
	}

	// 目录占位目标文件：util.SaveJSON 的 rename 恒失败，制造稳定落盘错误
	path := svc.configPath
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RewriteFolder("新目录", "另一目录"); err == nil || !strings.Contains(err.Error(), "保存网址失败") {
		t.Fatalf("落盘失败应返回保存错误, got %v", err)
	}
	for _, l := range mustListWebLink(t, svc) {
		if l.Path == "另一目录" || !strings.HasPrefix(l.Path, "新目录") {
			t.Errorf("落盘失败后内存态未回滚，Path = %q", l.Path)
		}
	}
}

func TestWebLinkSaveFailureRollsBackAllMutations(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "web_links.json")
	svc := NewWebLinkService(path)
	clock := time.UnixMilli(1000)
	svc.now = func() time.Time { return clock }
	first, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/1", Title: "第一条"})
	if err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}
	clock = time.UnixMilli(2000)
	if _, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/2", Title: "第二条"}); err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	assertSaveFailed := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), "保存网址失败") {
			t.Fatalf("落盘失败应返回保存错误, got %v", err)
		}
	}

	assertSaveFailed(t, func() error { _, err := svc.Add(model.WebLinkDraft{URL: "http://example.com/3"}); return err }())
	if list := mustListWebLink(t, svc); len(list) != 2 {
		t.Fatalf("Add 失败后条数 = %d, want 2（内存态未回滚）", len(list))
	}
	assertSaveFailed(t, func() error {
		_, err := svc.Update(first.ID, model.WebLinkDraft{URL: "http://example.com/1", Title: "改标题"})
		return err
	}())
	if list := mustListWebLink(t, svc); list[1].Title != "第一条" || list[1].UpdatedAt != 1000 {
		t.Errorf("Update 失败后字段 = %+v, want 原值", list[1])
	}
	assertSaveFailed(t, svc.Delete(first.ID))
	if list := mustListWebLink(t, svc); len(list) != 2 {
		t.Fatalf("Delete 失败后条数 = %d, want 2", len(list))
	}
	assertSaveFailed(t, func() error { _, err := svc.RecordOpen(first.ID); return err }())
	if list := mustListWebLink(t, svc); list[1].OpenCount != 0 || list[1].LastOpenedAt != 0 {
		t.Errorf("RecordOpen 失败后打开态 = %+v, want 零值", list[1])
	}
	assertSaveFailed(t, func() error { _, err := svc.AddFromText("http://example.com/4\n"); return err }())
	_, importErr := svc.ImportJSON(`{"schemaVersion":1,"links":[{"id":"x","url":"http://example.com/5"}]}`)
	if importErr == nil {
		t.Error("导入落盘失败应返回错误")
	} else if !isWebLinkCode(importErr, model.ErrCodeWebLinkImportInvalid) {
		t.Errorf("导入落盘失败 error = %v, want %s", importErr, model.ErrCodeWebLinkImportInvalid)
	}
	if list := mustListWebLink(t, svc); len(list) != 2 {
		t.Errorf("批量导入失败后条数 = %d, want 2", len(list))
	}
}

func TestWebLinkRewriteFolderAllSourceSkippedStillPersists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "web_links.json")
	// 存量文件：a / b 两目录各一条 RFC 3986 等价 URL。单条新增已强制去重，
	// 等价形态只能来自旧版数据或手改 data/web_links.json；目录合并必须能处理。
	raw := `{"schemaVersion":1,"links":[
		{"id":"src","title":"源侧中文标题","url":"HTTP://EXAMPLE.com:80/a/./","path":"a","createdAt":10,"updatedAt":10},
		{"id":"target","title":"目标侧中文标题","url":"http://example.com/a/","path":"b","createdAt":20,"updatedAt":20}
	]}`
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewWebLinkService(path)
	if list := mustListWebLink(t, svc); len(list) != 2 {
		t.Fatalf("前置存量数据应为 2 条，got %d", len(list))
	}

	result, err := svc.RewriteFolder("a", "b")
	if err != nil {
		t.Fatalf("RewriteFolder() error = %v", err)
	}
	if result.Moved != 0 {
		t.Errorf("Moved = %d, want 0（源侧全部因归一化 URL 重复被跳过）", result.Moved)
	}
	if len(result.Skipped) != 1 || !strings.Contains(result.Skipped[0], "重复") {
		t.Errorf("Skipped = %v, want 恰 1 条重复明细", result.Skipped)
	}

	list := mustListWebLink(t, svc)
	if len(list) != 1 || list[0].ID != "target" || list[0].Path != "b" {
		t.Fatalf("改键后内存列表 = %+v, want 只剩目标侧 1 条", list)
	}

	// 重载新 service 验证磁盘态同步：旧实现以 moved>0 为落盘门槛，moved=0 时
	// 跳过 commitLocked，界面返回「已跳过」但记录总数不变（P1-1 根因）。
	reloaded, err := NewWebLinkService(path).List()
	if err != nil {
		t.Fatalf("重载 List() error = %v", err)
	}
	if len(reloaded) != 1 || reloaded[0].ID != "target" {
		t.Errorf("重载后磁盘态 = %+v, want 只剩目标侧 1 条（内存与磁盘不得分叉）", reloaded)
	}
}

func TestWebLinkLoadCorruptAndDirtyEntries(t *testing.T) {
	t.Run("损坏文件降级空列表并恰好留底一份", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "web_links.json")
		if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		list, err := NewWebLinkService(path).List()
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if len(list) != 0 {
			t.Fatalf("损坏文件应降级空列表，got %+v", list)
		}
		matches, _ := filepath.Glob(path + ".bak.*")
		if len(matches) != 1 {
			t.Errorf("损坏留底备份 = %v, want 恰好 1 份", matches)
		}
	})

	t.Run("脏条目剔除 + 归一 + 未知版本降级", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "web_links.json")
		raw := `{"schemaVersion":1,"links":[
			{"id":"a","title":"有效","url":"HTTP://EXAMPLE.com:80/a/./b","path":"中文\\目录","tags":[" 甲 ","甲"],"createdAt":10,"updatedAt":0},
			{"id":"","title":"无ID","url":"http://example.com/x"},
			{"id":"b","title":"非http","url":"javascript:alert(1)"},
			{"id":"c","title":"非法路径","url":"http://example.com/y","path":"a/%b"}
		]}`
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		list, err := NewWebLinkService(path).List()
		if err != nil {
			t.Fatalf("List() error = %v", err)
		}
		if len(list) != 1 || list[0].ID != "a" {
			t.Fatalf("脏条目未剔除，got %+v", list)
		}
		if list[0].URL != "http://example.com/a/b" || list[0].Path != "中文/目录" {
			t.Errorf("加载期未归一，got %+v", list[0])
		}
		if list[0].UpdatedAt != 10 || list[0].Source != "manual" {
			t.Errorf("加载期未回填，got %+v", list[0])
		}
		if len(list[0].Tags) != 1 || list[0].Tags[0] != "甲" {
			t.Errorf("加载期标签未归一，got %v", list[0].Tags)
		}

		if err := os.WriteFile(path, []byte(`{"schemaVersion":99,"links":[]}`), 0o644); err != nil {
			t.Fatal(err)
		}
		list, err = NewWebLinkService(path).List()
		if err != nil || len(list) != 0 {
			t.Errorf("未知 schemaVersion 应降级空列表，got %+v, err = %v", list, err)
		}
	})

	t.Run("未知版本文件恰好留底一份", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "web_links.json")
		raw := `{"schemaVersion":99,"links":[{"id":"a","title":"中文标题","url":"http://example.com/a"}]}`
		if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
			t.Fatal(err)
		}
		list, err := NewWebLinkService(path).List()
		if err != nil || len(list) != 0 {
			t.Fatalf("未知版本应降级空列表，got %+v, err = %v", list, err)
		}
		matches, _ := filepath.Glob(path + ".bak.*")
		if len(matches) != 1 {
			t.Fatalf("未知版本留底备份 = %v, want 恰好 1 份（后续写入全量覆盖前须留原始字节）", matches)
		}
		backed, err := os.ReadFile(matches[0])
		if err != nil {
			t.Fatalf("读取留底文件失败: %v", err)
		}
		if string(backed) != raw {
			t.Errorf("留底内容与原文件不一致，got %q, want %q", string(backed), raw)
		}
	})
}

func TestWebLinkAddFromText(t *testing.T) {
	svc := newTestWebLinkService(t)
	text := strings.Join([]string{
		"HTTP://EXAMPLE.com:80/a | 中文标题 | #前端, 后端,前端 | 工作\\文档",
		"",
		"javascript:alert(1) | 危险输入",
		"http://example.com/b | 标题 | 标签 | a | 多余段",
		"http://example.com:80/a | 重复网址",
		"https://example.org/c | 另一个中文标题",
	}, "\n")
	result, err := svc.AddFromText(text)
	if err != nil {
		t.Fatalf("AddFromText() error = %v", err)
	}
	if result.Added != 2 {
		t.Errorf("Added = %d, want 2", result.Added)
	}
	if len(result.Failed) != 2 {
		t.Errorf("Failed = %v, want 2 条（非 http(s) + 字段过多）", result.Failed)
	}
	if len(result.Skipped) != 1 || !strings.Contains(result.Skipped[0], "重复") {
		t.Errorf("Skipped = %v, want 1 条重复明细", result.Skipped)
	}
	list := mustListWebLink(t, svc)
	if len(list) != 2 {
		t.Fatalf("落盘条数 = %d, want 2", len(list))
	}
	var first model.WebLink
	for _, l := range list {
		if l.URL == "http://example.com/a" {
			first = l
		}
	}
	if first.Title != "中文标题" || first.Path != "工作/文档" || first.Source != "clipboard" {
		t.Errorf("批量行字段 = %+v", first)
	}
	if len(first.Tags) != 2 || first.Tags[0] != "前端" || first.Tags[1] != "后端" {
		t.Errorf("批量标签未归一，got %v", first.Tags)
	}
}

func TestWebLinkExportImport(t *testing.T) {
	svc := newTestWebLinkService(t)
	svc.now = fixedClock(time.UnixMilli(1000))
	if _, err := svc.Add(model.WebLinkDraft{
		Title: "中文标题", URL: "http://example.com/a", Path: "工作/文档",
		Tags: []string{"标签"}, Note: "备注", Read: true, Pinned: true,
	}); err != nil {
		t.Fatalf("前置 Add() error = %v", err)
	}
	if _, err := svc.RecordOpen(mustListWebLink(t, svc)[0].ID); err != nil {
		t.Fatalf("前置 RecordOpen() error = %v", err)
	}

	text, err := svc.ExportJSON()
	if err != nil {
		t.Fatalf("ExportJSON() error = %v", err)
	}
	var exported struct {
		SchemaVersion int             `json:"schemaVersion"`
		ExportedAt    int64           `json:"exportedAt"`
		Links         []model.WebLink `json:"links"`
	}
	if err := json.Unmarshal([]byte(text), &exported); err != nil {
		t.Fatalf("导出文本不是合法 JSON: %v", err)
	}
	if exported.SchemaVersion != 1 || exported.ExportedAt != 1000 || len(exported.Links) != 1 {
		t.Fatalf("导出结构 = %+v", exported)
	}
	link := exported.Links[0]
	if link.Title != "中文标题" || link.URL != "http://example.com/a" || link.Path != "工作/文档" ||
		link.Note != "备注" || link.Source != "manual" || !link.Read || !link.Pinned ||
		link.LastOpenedAt != 1000 || link.OpenCount != 1 || len(link.Tags) != 1 {
		t.Errorf("导出未覆盖全量字段，got %+v", link)
	}

	// 导出文件再次导入等价空操作
	result, err := svc.ImportJSON(text)
	if err != nil {
		t.Fatalf("ImportJSON(导出文本) error = %v", err)
	}
	if result.Added != 0 || len(result.Skipped) != 1 || len(mustListWebLink(t, svc)) != 1 {
		t.Errorf("导出再导入应为空操作，got %+v, 列表 %d 条", result, len(mustListWebLink(t, svc)))
	}

	// 合法导入：新增一条 + 跳过一条重复
	other := `{"schemaVersion":1,"exportedAt":2000,"links":[
		{"id":"n1","title":"新增","url":"HTTP://EXAMPLE.com:80/new/./x","path":"新目录","tags":[" 甲 ","甲"],"source":"import","createdAt":10,"updatedAt":10},
		{"id":"n2","title":"重复","url":"http://example.com/a"}
	]}`
	result, err = svc.ImportJSON(other)
	if err != nil {
		t.Fatalf("ImportJSON(合法文本) error = %v", err)
	}
	if result.Added != 1 || len(result.Skipped) != 1 {
		t.Errorf("导入结果 = %+v, want Added=1 且 1 条跳过明细", result)
	}
	list := mustListWebLink(t, svc)
	if len(list) != 2 {
		t.Fatalf("导入后条数 = %d, want 2", len(list))
	}
	for _, l := range list {
		if l.ID == "n1" {
			if l.URL != "http://example.com/new/x" || l.Path != "新目录" || l.Source != "import" || len(l.Tags) != 1 {
				t.Errorf("导入条目未归一，got %+v", l)
			}
		}
	}

	// 整批校验失败：任一条非法即整批拒绝且不落盘
	invalidCases := []string{
		`{not json`,
		`{"schemaVersion":99,"links":[]}`,
		`{"schemaVersion":1,"links":[{"id":"x","url":"javascript:alert(1)"}]}`,
		`{"schemaVersion":1,"links":[{"id":"x","url":"http://example.com/x","path":"a/%b"}]}`,
		`{"schemaVersion":1,"links":[{"id":"x","url":"http://example.com/x","createdAt":"不是数字"}]}`,
	}
	for _, raw := range invalidCases {
		if _, err := svc.ImportJSON(raw); !isWebLinkCode(err, model.ErrCodeWebLinkImportInvalid) {
			t.Errorf("ImportJSON(%s) error = %v, want %s", raw, err, model.ErrCodeWebLinkImportInvalid)
		}
	}
	if len(mustListWebLink(t, svc)) != 2 {
		t.Errorf("整批校验失败不应改变列表，got %d 条", len(mustListWebLink(t, svc)))
	}
}
