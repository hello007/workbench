import { describe, it, expect, vi, beforeEach } from 'vitest'
import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime'
import {
  openWebLink,
  buildWebLinkFolderTree,
  collectWebLinkFolderPaths,
  buildWebLinkFolderCountMap,
  webLinkPathBoundaryMatch,
  webLinkPathEqualFold,
  filterWebLinks,
  normalizeWebLinkPathInput,
  parseWebLinkTags,
  formatWebLinkTimestamp
} from '../webLink'

// mock 单一数据源之外的运行时桩：openWebLink 经 runtime.BrowserOpenURL 出网，
// 单测只断言协议守卫与转发参数，不触达真实 Wails runtime（jsdom 无该全局）。
// 路径按仓内 20+ 处先例写相对说明符（vite/vitest 无 wailsjs 裸别名）。
vi.mock('../../../wailsjs/runtime/runtime', () => ({
  BrowserOpenURL: vi.fn()
}))

describe('openWebLink', () => {
  beforeEach(() => vi.clearAllMocks())

  it('http 网址调用 BrowserOpenURL 且原样转发、返回 true', () => {
    expect(openWebLink('http://example.com/docs?q=1')).toBe(true)
    expect(BrowserOpenURL).toHaveBeenCalledTimes(1)
    expect(BrowserOpenURL).toHaveBeenCalledWith('http://example.com/docs?q=1')
  })

  it('https 网址与大小写混写协议同样放行', () => {
    expect(openWebLink('https://example.com/a')).toBe(true)
    expect(openWebLink('HTTPS://example.com/b')).toBe(true)
    expect(BrowserOpenURL).toHaveBeenNthCalledWith(1, 'https://example.com/a')
    expect(BrowserOpenURL).toHaveBeenNthCalledWith(2, 'HTTPS://example.com/b')
  })

  it('javascript: 与 file: 与 vscode: 协议均被拒绝且不调用 BrowserOpenURL', () => {
    expect(openWebLink('javascript:alert(1)')).toBe(false)
    expect(openWebLink('file:///C:/Windows/win.ini')).toBe(false)
    expect(openWebLink('vscode://file/D:/repo/a.go:1')).toBe(false)
    expect(BrowserOpenURL).not.toHaveBeenCalled()
  })

  it('空串与非字符串入参均被拒绝且不调用 BrowserOpenURL', () => {
    expect(openWebLink('')).toBe(false)
    expect(openWebLink(null)).toBe(false)
    expect(openWebLink(undefined)).toBe(false)
    expect(openWebLink(123)).toBe(false)
    expect(openWebLink({ url: 'https://example.com' })).toBe(false)
    expect(BrowserOpenURL).not.toHaveBeenCalled()
  })

  it('缺协议或协议的相对串被拒绝（守卫在出口内而非调用方）', () => {
    expect(openWebLink('example.com')).toBe(false)
    expect(openWebLink('//example.com/a')).toBe(false)
    expect(openWebLink('ftp://example.com/a')).toBe(false)
    expect(BrowserOpenURL).not.toHaveBeenCalled()
  })
})

const links = [
  { id: 'l1', title: '接口文档', url: 'https://example.com/api', path: 'dev/api', tags: ['后端', '文档'], note: '待评审', read: false, archived: false, openCount: 0 },
  { id: 'l2', title: '发布清单', url: 'https://example.com/release', path: 'dev/ops', tags: ['运维'], note: '', read: true, archived: false, openCount: 3 },
  { id: 'l3', title: '旧稿', url: 'https://example.com/old', path: 'archive', tags: [], note: '', read: false, archived: true, openCount: 1 },
  { id: 'l4', title: '根目录网址', url: 'https://example.com/root', path: '', tags: [], note: '', read: false, archived: false, openCount: 0 }
]

describe('buildWebLinkFolderTree', () => {
  it('由 Path 集合派生多层级目录、滤掉伪叶节点、目录在前字典序', () => {
    expect(buildWebLinkFolderTree(links)).toEqual([
      {
        path: 'archive', name: 'archive', children: []
      },
      {
        path: 'dev', name: 'dev', children: [
          { path: 'dev/api', name: 'api', children: [] },
          { path: 'dev/ops', name: 'ops', children: [] }
        ]
      }
    ])
  })

  it('空清单与全部根目录网址均产出空树（固定虚拟根由组件前置）', () => {
    expect(buildWebLinkFolderTree([])).toEqual([])
    expect(buildWebLinkFolderTree(null)).toEqual([])
    expect(buildWebLinkFolderTree([links[3]])).toEqual([])
  })
})

describe('buildWebLinkFolderCountMap', () => {
  it('递归计数含虚拟根，根直置网址只计根', () => {
    const map = buildWebLinkFolderCountMap(links)
    expect(map['']).toBe(4)
    expect(map.dev).toBe(2)
    expect(map['dev/api']).toBe(1)
    expect(map['dev/ops']).toBe(1)
    expect(map.archive).toBe(1)
  })

  it('空清单返回仅含根键的零计数', () => {
    expect(buildWebLinkFolderCountMap([])).toEqual({ '': 0 })
  })

  it('计数按条累加、与文件名无关：脏 ID 含 / 不误计子目录', () => {
    const rows = [
      { id: 'dev/fake', path: 'dev/api' },
      { id: 'x/y/z', path: 'dev/ops' }
    ]
    const map = buildWebLinkFolderCountMap(rows)
    expect(map['']).toBe(2)
    expect(map.dev).toBe(2)
    expect(map['dev/api']).toBe(1)
    expect(map['dev/ops']).toBe(1)
    expect(map['dev/fake']).toBeUndefined()
    expect(map['x/y']).toBeUndefined()
  })
})

describe('webLinkPathEqualFold（删除守卫路径相等单点）', () => {
  it('大小写不敏感全等，与后端 strings.EqualFold 同口径', () => {
    expect(webLinkPathEqualFold('工作/DEV', '工作/dev')).toBe(true)
    expect(webLinkPathEqualFold('工作/dev', '工作/dev')).toBe(true)
    expect(webLinkPathEqualFold('', '')).toBe(true)
  })

  it('相邻前缀与子目录不得误判为全等', () => {
    expect(webLinkPathEqualFold('dev', 'devil/docs')).toBe(false)
    expect(webLinkPathEqualFold('工作', '工作/项目')).toBe(false)
    expect(webLinkPathEqualFold('工作/项目', '工作/项目/文档')).toBe(false)
  })

  it('非字符串脏数据不抛异常且按空串归一', () => {
    expect(webLinkPathEqualFold(null, undefined)).toBe(true)
    expect(webLinkPathEqualFold('dev', null)).toBe(false)
    expect(webLinkPathEqualFold(123, 123)).toBe(true)
  })
})

describe('webLinkPathBoundaryMatch（PRD 第 16 节裁决 3）', () => {
  it('大小写不敏感：工作/DEV 与 工作/dev 视为同目录', () => {
    expect(webLinkPathBoundaryMatch('工作/DEV', '工作/dev')).toBe(true)
    expect(webLinkPathBoundaryMatch('工作/DEV/docs', '工作/dev')).toBe(true)
    expect(webLinkPathBoundaryMatch('工作/dev', '工作/DEV')).toBe(true)
    expect(webLinkPathBoundaryMatch('工作/DEV/docs', '工作/DEV')).toBe(true)
  })

  it('先按段边界再忽略大小写：a 不误命中 ab/x', () => {
    expect(webLinkPathBoundaryMatch('ab/x', 'a')).toBe(false)
    expect(webLinkPathBoundaryMatch('ab', 'a')).toBe(false)
    expect(webLinkPathBoundaryMatch('a/x', 'a')).toBe(true)
    expect(webLinkPathBoundaryMatch('a', 'a')).toBe(true)
    expect(webLinkPathBoundaryMatch('A/x', 'a')).toBe(true)
  })

  it('虚拟根恒匹配，反斜杠与首尾斜杠归一后再比较', () => {
    expect(webLinkPathBoundaryMatch('dev/api', '')).toBe(true)
    expect(webLinkPathBoundaryMatch('', '')).toBe(true)
    expect(webLinkPathBoundaryMatch('\\dev\\api\\', 'dev')).toBe(true)
    expect(webLinkPathBoundaryMatch('DEV/api', '/dev/')).toBe(true)
  })
})

describe('filterWebLinks', () => {
  it('目录前缀边界：a 不误命中 ab/x', () => {
    const rows = [
      { id: 'a1', path: 'a/x', title: 'A' },
      { id: 'b1', path: 'ab/x', title: 'B' },
      { id: 'b2', path: 'ab', title: 'C' }
    ]
    expect(filterWebLinks(rows, { folderPath: 'a' }).map(r => r.id)).toEqual(['a1'])
    expect(filterWebLinks(rows, { folderPath: '' }).map(r => r.id)).toEqual(['a1', 'b1', 'b2'])
  })

  it('目录筛选大小写不敏感：选中 工作/dev 同时命中 工作/DEV 下的条目', () => {
    const rows = [
      { id: 'x1', path: '工作/DEV/docs' },
      { id: 'x2', path: '工作/dev/api' },
      { id: 'x3', path: '工作/other' }
    ]
    expect(filterWebLinks(rows, { folderPath: '工作/dev' }).map(r => r.id)).toEqual(['x1', 'x2'])
    expect(filterWebLinks(rows, { folderPath: '工作/DEV' }).map(r => r.id)).toEqual(['x1', 'x2'])
  })

  it('命中目录自身与任意深度子目录', () => {
    expect(filterWebLinks(links, { folderPath: 'dev' }).map(l => l.id)).toEqual(['l1', 'l2'])
    expect(filterWebLinks(links, { folderPath: 'dev/api' }).map(l => l.id)).toEqual(['l1'])
  })

  it('关键词覆盖标题 / 网址 / 标签 / 路径 / 备注且大小写不敏感', () => {
    expect(filterWebLinks(links, { keyword: 'API' }).map(l => l.id)).toEqual(['l1'])
    expect(filterWebLinks(links, { keyword: '后端' }).map(l => l.id)).toEqual(['l1'])
    expect(filterWebLinks(links, { keyword: '待评审' }).map(l => l.id)).toEqual(['l1'])
    expect(filterWebLinks(links, { keyword: 'archive' }).map(l => l.id)).toEqual(['l3'])
  })

  it('状态筛选未读 / 全部 / 归档与目录、关键词 AND 叠加', () => {
    expect(filterWebLinks(links, { status: 'unread' }).map(l => l.id)).toEqual(['l1', 'l4'])
    expect(filterWebLinks(links, { status: 'archived' }).map(l => l.id)).toEqual(['l3'])
    expect(filterWebLinks(links, { status: 'all' })).toHaveLength(4)
    expect(filterWebLinks(links, { status: 'unread', folderPath: 'dev', keyword: '接口' }).map(l => l.id)).toEqual(['l1'])
  })
})

describe('normalizeWebLinkPathInput', () => {
  it('反斜杠转正斜杠、Trim 首尾斜杠、保留中间层级', () => {
    expect(normalizeWebLinkPathInput('\\dev\\docs\\')).toEqual({ ok: true, path: 'dev/docs', message: '' })
    expect(normalizeWebLinkPathInput('/dev/api/')).toEqual({ ok: true, path: 'dev/api', message: '' })
  })

  it('空串归一为虚拟根目录键（合法）', () => {
    expect(normalizeWebLinkPathInput('')).toEqual({ ok: true, path: '', message: '' })
    expect(normalizeWebLinkPathInput('///')).toEqual({ ok: true, path: '', message: '' })
  })

  it('拒绝 NUL / % / _ / | 与相对段、空段、空白控制字符', () => {
    expect(normalizeWebLinkPathInput('dev/a_b').ok).toBe(false)
    expect(normalizeWebLinkPathInput('dev/a%b').ok).toBe(false)
    expect(normalizeWebLinkPathInput('dev/a|b').ok).toBe(false)
    expect(normalizeWebLinkPathInput('dev/../etc').ok).toBe(false)
    expect(normalizeWebLinkPathInput('dev//api').ok).toBe(false)
    expect(normalizeWebLinkPathInput('dev/a b').ok).toBe(false)
  })
})

describe('parseWebLinkTags', () => {
  it('中英文逗号分隔、去 # 前缀、去空白与空项、按原顺序去重', () => {
    expect(parseWebLinkTags('#文档, 后端，文档, ,')).toEqual(['文档', '后端'])
    expect(parseWebLinkTags('')).toEqual([])
    expect(parseWebLinkTags(null)).toEqual([])
  })
})

// 显式目录清单（D1/D4/D7）：空目录可见、两种来源合并、候选路径同源
describe('buildWebLinkFolderTree 显式目录清单', () => {
  it('不传 folders 时与旧调用形态等价（向后兼容）', () => {
    expect(buildWebLinkFolderTree(links)).toEqual(buildWebLinkFolderTree(links, []))
    expect(buildWebLinkFolderTree(null, undefined)).toEqual([])
  })

  it('显式空目录可见：/ 分段与中文路径派生完整三级层级', () => {
    expect(buildWebLinkFolderTree([], ['工作/项目/文档'])).toEqual([
      {
        path: '工作', name: '工作', children: [
          {
            path: '工作/项目', name: '项目', children: [
              { path: '工作/项目/文档', name: '文档', children: [] }
            ]
          }
        ]
      }
    ])
  })

  it('显式清单与网址 Path 求并集、同父层级合并且重复路径不产生双节点', () => {
    const rows = [{ path: 'dev/api' }, { path: 'dev' }]
    expect(buildWebLinkFolderTree(rows, ['dev/docs', 'dev/api'])).toEqual([
      {
        path: 'dev', name: 'dev', children: [
          { path: 'dev/api', name: 'api', children: [] },
          { path: 'dev/docs', name: 'docs', children: [] }
        ]
      }
    ])
  })

  it('folders 非数组时按空清单降级，且不改入参', () => {
    const rows = [{ path: 'dev/api' }]
    expect(buildWebLinkFolderTree(rows, null)).toEqual(buildWebLinkFolderTree(rows))
    expect(rows).toEqual([{ path: 'dev/api' }])
  })

  it('计数徽标仍只数网址：显式空目录不计入任何计数', () => {
    const map = buildWebLinkFolderCountMap(links)
    expect(map['工作/项目/文档']).toBeUndefined()
    expect(map['']).toBe(4)
  })
})

describe('collectWebLinkFolderPaths', () => {
  it('深度优先收集全部路径（含中间层级），不含虚拟根空串', () => {
    const nodes = buildWebLinkFolderTree([], ['工作/项目/文档', '工作/项目/接口'])
    // 同级顺序沿用 buildTree 的 name 字典序（'接' 码位小于 '文'）
    expect(collectWebLinkFolderPaths(nodes)).toEqual([
      '工作', '工作/项目', '工作/项目/接口', '工作/项目/文档'
    ])
  })

  it('空树返回空数组，候选列表天然不含虚拟根', () => {
    expect(collectWebLinkFolderPaths([])).toEqual([])
    expect(collectWebLinkFolderPaths(null)).toEqual([])
  })
})

describe('formatWebLinkTimestamp', () => {
  it('Unix 毫秒格式化为本地时间串', () => {
    expect(formatWebLinkTimestamp(1000)).toBe(new Date(1000).toLocaleString('zh-CN'))
  })

  it('0 / 负值 / 非数字返回占位符，0 的「从未打开」语义由调用方分流', () => {
    expect(formatWebLinkTimestamp(0)).toBe('-')
    expect(formatWebLinkTimestamp(-5)).toBe('-')
    expect(formatWebLinkTimestamp(undefined)).toBe('-')
    expect(formatWebLinkTimestamp('not-a-number')).toBe('-')
  })
})
