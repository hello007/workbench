package main

import "workbench/model"

// 网页地址缓存数据面（侧边栏「个人数据」→「网页地址缓存」签页）。
//
// 一一委托 WebLinkService，App 层不承载业务规则。按 ADR 决策 12，以下方法
// 对浏览器访问通道全量开放，刻意不加入 main.go 的 RPCHiddenMethods；URL 落盘前
// 的 http(s) allowlist 与归一化由 service 层单点保证。

// ListWebLinks 列出全部网址记录（按创建时间降序）。
func (a *App) ListWebLinks() ([]model.WebLink, error) {
	return a.webLinkSvc.List()
}

// AddWebLink 单条新增网址（URL 经 http(s) allowlist 与 RFC 3986 归一化）。
func (a *App) AddWebLink(draft model.WebLinkDraft) (model.WebLink, error) {
	return a.webLinkSvc.Add(draft)
}

// UpdateWebLink 编辑网址记录；已读 / 归档 / 固定三个标志的切换同样走本方法，
// 时间戳与打开计数由后端维护，禁止前端伪造。
func (a *App) UpdateWebLink(id string, draft model.WebLinkDraft) (model.WebLink, error) {
	return a.webLinkSvc.Update(id, draft)
}

// DeleteWebLink 删除一条网址记录。
func (a *App) DeleteWebLink(id string) error {
	return a.webLinkSvc.Delete(id)
}

// RecordWebLinkOpen 记录一次打开：仅更新最近打开时间与次数，不删除、不归档。
func (a *App) RecordWebLinkOpen(id string) (model.WebLink, error) {
	return a.webLinkSvc.RecordOpen(id)
}

// AddWebLinksFromText 剪贴板批量新增（每行「网址 | 标题 | 标签 | 目录」）。
func (a *App) AddWebLinksFromText(text string) (model.WebLinkImportResult, error) {
	return a.webLinkSvc.AddFromText(text)
}

// MoveWebLinkFolder 目录重命名 / 移动共用入口：按前缀边界批量改写后代 Path，
// 目标侧已存在同 URL 记录时保留目标侧、跳过源侧并返回明细。
func (a *App) MoveWebLinkFolder(oldPrefix, newPrefix string) (model.WebLinkFolderMoveResult, error) {
	return a.webLinkSvc.RewriteFolder(oldPrefix, newPrefix)
}

// ListFavoriteWebLinks 常用网址：固定置顶 + 按打开次数等键链补足 8 条。
func (a *App) ListFavoriteWebLinks() ([]model.WebLink, error) {
	return a.webLinkSvc.Favorites()
}

// ExportWebLinksJSON 导出全量网址为 JSON 文本（前端按通道分流文件保存）。
func (a *App) ExportWebLinksJSON() (string, error) {
	return a.webLinkSvc.ExportJSON()
}

// ImportWebLinksJSON 导入 JSON 文本（整批校验 + 跳过重复合并，前端按通道分流文件读取）。
func (a *App) ImportWebLinksJSON(text string) (model.WebLinkImportResult, error) {
	return a.webLinkSvc.ImportJSON(text)
}

// ListWebLinkFolders 列出显式创建的目录清单（虚拟根不在清单内）。
// 与网址列表共用同一数据面，桌面与浏览器通道全量开放（决策 12）。
func (a *App) ListWebLinkFolders() ([]string, error) {
	return a.webLinkSvc.Folders()
}

// CreateWebLinkFolder 显式创建目录，支持 '/' 多级路径；返回更新后的完整清单。
// 路径参数沿用普通 string（不引入具名 string 类型，规避 models.ts 别名陷阱）。
func (a *App) CreateWebLinkFolder(path string) ([]string, error) {
	return a.webLinkSvc.CreateFolder(path)
}

// DeleteWebLinkFolder 删除显式创建的空目录；返回更新后的完整清单。
// 非清单目录或目录树下仍有网址由 service 二次拒绝，前端另有即时守卫。
func (a *App) DeleteWebLinkFolder(path string) ([]string, error) {
	return a.webLinkSvc.DeleteFolder(path)
}
