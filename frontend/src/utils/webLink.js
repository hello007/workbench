/**
 * 网页地址缓存前端单点工具（侧边栏「个人数据」→「网页地址缓存」签页）。
 *
 * 两类职责，均由组件与单测共用，禁在组件内另造一套：
 * 1. openWebLink —— 外链打开唯一出口（docs/spec/url-opening.md）。
 * 2. 虚拟目录树派生 / 计数 / 筛选 / 路径归一纯函数（PR3 前置裁决 4/6）。
 *
 * 目录形态是「路径字符串归属」：每条网址的 Path 是所在目录键（正斜杠分段、
 * 空串 = 虚拟根），目录节点不落库，由 Path 集合在前端派生。
 */
import { BrowserOpenURL } from '../../wailsjs/runtime/runtime'
import { buildTree } from './branchFileTree'
import { buildFolderCountMap } from './assetFolder'

/**
 * 外链打开唯一出口（http(s) allowlist → runtime.BrowserOpenURL）。
 *
 * 非字符串与非 http(s) 协议直接返回 false：不抛异常、不弹 toast，调用方据
 * 返回值处理。桌面模式桌面桥与浏览器模式 serve 桥均由 runtime 承载，出口函数
 * 自身只负责协议守卫，不感知通道（docs/spec/url-opening.md）。
 *
 * @param {unknown} url 待打开的网址
 * @returns {boolean} true = 已交系统默认浏览器；false = 被协议守卫拒绝
 */
export function openWebLink(url) {
  if (typeof url !== 'string' || !/^https?:\/\//i.test(url)) return false
  BrowserOpenURL(url)
  return true
}

/**
 * 目录树伪叶子名：真实目录键不含 NUL（后端 normalizeWebLinkPath 明确拒绝），
 * 用它把「目录路径集合」转成 buildTree 期望的「文件路径列表」，再滤掉叶节点。
 */
const FOLDER_LEAF = '\u0000weblink-leaf'

/** 归一单条网址的目录键（防御后端历史脏数据；后端落盘前已做同口径归一）。 */
const normalizedFolderPath = (path) => String(path || '').replaceAll('\\', '/').replace(/^\/+|\/+$/g, '')

/** 大小写不敏感比较：对齐后端 webLinkPathPrefixMatch 的 strings.EqualFold。 */
const equalFoldPath = (a, b) => a.toLowerCase() === b.toLowerCase()

/**
 * 目录前缀边界匹配单点（PRD 第 16 节裁决 3）。
 *
 * 与后端 service/web_link.go webLinkPathPrefixMatch 同口径：先按「恰等或
 * prefix/」段边界判定，再忽略大小写（EqualFold），禁裸 startsWith —— 否则
 * 'a' 会误命中 'ab/x'。虚拟根 '' 恒匹配全体条目（目录树筛选语义；后端改键
 * 明确禁止空 oldPrefix，两者不冲突）。
 *
 * 消费方：filterWebLinks（列表筛选）、目录改键前端防环预检；目录树徽标计数
 * 由同口径的 normalizedFolderPath + buildFolderCountMap 派生。
 *
 * @param {unknown} relPath 网址的 Path
 * @param {unknown} folderPath 目录键（'' = 虚拟根）
 * @returns {boolean} relPath 是否落在 folderPath 目录或其任意深度子目录内
 */
export function webLinkPathBoundaryMatch(relPath, folderPath) {
  const prefix = normalizedFolderPath(folderPath)
  if (!prefix) return true
  const rel = normalizedFolderPath(relPath)
  if (equalFoldPath(rel, prefix)) return true
  return rel.length > prefix.length
    && rel[prefix.length] === '/'
    && equalFoldPath(rel.slice(0, prefix.length), prefix)
}

/**
 * 由网址 Path 集合派生虚拟目录节点树（不含固定虚拟根「全部网址」）。
 *
 * 复用 branchFileTree.buildTree 单点（扁平 path 列表 → 目录树），递归滤掉伪
 * 文件叶节点，只留目录节点 {path, name, children}；空目录不可见（无网址即无
 * 路径段），与调研结论一致。
 *
 * @param {Array<{path?: string}>} links 网址清单
 * @returns {Array<{path: string, name: string, children: Array}>} 目录节点数组
 */
export function buildWebLinkFolderTree(links) {
  const files = (links || []).map(link => {
    const dir = normalizedFolderPath(link?.path)
    return { path: dir ? `${dir}/${FOLDER_LEAF}` : FOLDER_LEAF }
  })
  const stripLeaves = (nodes) => (nodes || [])
    .filter(node => node.dir)
    .map(node => ({
      path: node.path,
      name: node.name,
      children: stripLeaves(node.children)
    }))
  return stripLeaves(buildTree(files))
}

/**
 * 目录递归计数（键 = 目录 path，虚拟根 '' = 全体条目数）。
 *
 * 复用 assetFolder.buildFolderCountMap 单点：把每条网址转成「所在目录 + 固定
 * 伪文件名」的伪文件条目，按条累加到所在目录及全部祖先目录。伪文件名固定
 * FOLDER_LEAF（PRD 第 16 节裁决 4），不依赖 link.id —— 手改脏数据里的 ID
 * 含 '/' 时不会被拆成目录段误计子目录。
 *
 * @param {Array<{path?: string}>} links 网址清单
 * @returns {Object<string, number>} 目录递归计数表
 */
export function buildWebLinkFolderCountMap(links) {
  const entries = (links || []).map(link => {
    const dir = normalizedFolderPath(link?.path)
    return { path: dir ? `${dir}/${FOLDER_LEAF}` : FOLDER_LEAF }
  })
  return buildFolderCountMap(entries)
}

/**
 * 列表筛选单点：关键词（标题 / 网址 / 标签 / 路径 / 备注）+ 状态 + 目录前缀
 * 边界，三者 AND 叠加。目录判定复用 webLinkPathBoundaryMatch（恰等或 `prefix/`
 * 段边界 + 大小写不敏感，'a' 不误命中 'ab/x'），禁裸 startsWith。
 *
 * @param {Array<object>} links 网址清单
 * @param {{keyword?: string, status?: 'unread'|'all'|'archived', folderPath?: string}} options
 * @returns {Array<object>} 过滤后的网址清单
 */
export function filterWebLinks(links, { keyword = '', status = 'all', folderPath = '' } = {}) {
  const kw = String(keyword || '').trim().toLowerCase()
  return (links || []).filter(link => {
    if (!webLinkPathBoundaryMatch(link?.path, folderPath)) return false
    if (status === 'unread' && (link.read || link.archived)) return false
    if (status === 'archived' && !link.archived) return false
    if (!kw) return true
    const haystack = [
      link.title, link.url, link.path, link.note,
      ...(Array.isArray(link.tags) ? link.tags : [])
    ].map(value => String(value ?? '').toLowerCase()).join('\u0000')
    return haystack.includes(kw)
  })
}

/**
 * 表单写入前的目录键归一：反斜杠转正斜杠、Trim 首尾 '/'、拒绝 NUL / % / _
 * 等破坏前缀匹配的字符。与后端 service/web_link.go normalizeWebLinkPath 同
 * 口径（后端为最终防线，前端只做即时反馈，不替代后端校验）。
 *
 * @param {unknown} raw 原始输入
 * @returns {{ok: boolean, path: string, message: string}} ok=false 时 message 为可展示的拒绝原因
 */
export function normalizeWebLinkPathInput(raw) {
  const path = String(raw ?? '').replaceAll('\\', '/').replace(/^\/+|\/+$/g, '')
  if (!path) return { ok: true, path: '', message: '' }
  const segments = path.split('/')
  for (const segment of segments) {
    if (segment === '' || segment === '.' || segment === '..') {
      return { ok: false, path: '', message: '目录路径不能包含空段或相对段（. / ..）' }
    }
    if (/[\x00%_|]/.test(segment)) {
      return { ok: false, path: '', message: '目录名不能包含 NUL / % / _ / | 等破坏前缀匹配的字符' }
    }
    if (/[\s\x00-\x1f\x7f]/.test(segment)) {
      return { ok: false, path: '', message: '目录名不能包含空白或控制字符' }
    }
  }
  return { ok: true, path: segments.join('/'), message: '' }
}

/**
 * 表单标签串 → 标签数组：中英文逗号分隔、可带 '#' 前缀、去首尾空白、丢空项、
 * 按原顺序去重。与后端 splitWebLinkTags + normalizeWebLinkTags 同口径。
 *
 * @param {unknown} text 逗号分隔的标签串
 * @returns {string[]} 标签数组
 */
export function parseWebLinkTags(text) {
  const out = []
  const seen = new Set()
  for (const part of String(text ?? '').split(/[,，]/)) {
    const tag = part.trim().replace(/^#/, '').trim()
    if (!tag || seen.has(tag)) continue
    seen.add(tag)
    out.push(tag)
  }
  return out
}
