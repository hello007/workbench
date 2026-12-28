/**
 * todoMarkdown.js 测试
 * 覆盖：isMarkdownText 强特征/弱特征阈值与反例（AC-01/AC-02）、
 *       renderTodoMarkdown 表格/代码高亮/转义/链接/未识别语言（AC-03）
 */
import { describe, it, expect, vi } from 'vitest'
import { isMarkdownText, renderTodoMarkdown } from '../todoMarkdown'

describe('isMarkdownText - 强特征命中', () => {
  it('围栏代码块判定为 Markdown', () => {
    expect(isMarkdownText('```js\nconst a = 1\n```')).toBe(true)
    expect(isMarkdownText('~~~\ntext\n~~~')).toBe(true)
  })

  it('ATX 标题判定为 Markdown', () => {
    expect(isMarkdownText('# 标题')).toBe(true)
    expect(isMarkdownText('## 二级标题\n正文')).toBe(true)
  })

  it('引用判定为 Markdown', () => {
    expect(isMarkdownText('> 一段引用')).toBe(true)
  })

  it('任务列表判定为 Markdown', () => {
    expect(isMarkdownText('- [ ] 未完成\n- [x] 已完成')).toBe(true)
  })

  it('GFM 表格分隔行（前置表头含管道）判定为 Markdown', () => {
    const table = [
      '| # | 仓库 | 路径 |',
      '| --- | --- | --- |',
      '| 1 | asgf | D:/work |'
    ].join('\n')
    expect(isMarkdownText(table)).toBe(true)
  })

  it('CRLF 换行的表格同样命中', () => {
    const table = '| a | b |\r\n| --- | --- |\r\n| 1 | 2 |'
    expect(isMarkdownText(table)).toBe(true)
  })
})

describe('isMarkdownText - 弱特征阈值', () => {
  it('有序列表 + 行内代码两类弱特征达到阈值', () => {
    expect(isMarkdownText('1. 执行 `npm test`')).toBe(true)
  })

  it('无序列表 + 加粗两类弱特征达到阈值', () => {
    expect(isMarkdownText('- **重要**：先备份')).toBe(true)
  })

  it('行内代码 + Markdown 链接两类弱特征达到阈值', () => {
    expect(isMarkdownText('`openWebLink` 见 [文档](https://example.com)')).toBe(true)
  })

  it('同类弱特征重复多行仍只计 1 分，不触发', () => {
    expect(isMarkdownText('1. 第一条\n2. 第二条\n3. 第三条')).toBe(false)
    expect(isMarkdownText('- 第一条\n- 第二条')).toBe(false)
    expect(isMarkdownText('**粗体一** 和 **粗体二**')).toBe(false)
  })
})

describe('isMarkdownText - 反例不误判', () => {
  it('普通编号清单不触发', () => {
    expect(isMarkdownText('1. 周报生成\n2. changeLog 生成')).toBe(false)
  })

  it('行首无空格的 #标签不触发', () => {
    expect(isMarkdownText('#标签 #另一个标签')).toBe(false)
  })

  it('裸 URL 不触发', () => {
    expect(isMarkdownText('https://example.com/docs')).toBe(false)
  })

  it('Windows 路径与普通中文文本不触发', () => {
    expect(isMarkdownText('D:/workspace/MicroProduct/absf/absf-console')).toBe(false)
    expect(isMarkdownText('优化侧边栏“AI功能”的以下内容：保存不生效。')).toBe(false)
  })

  it('单独水平线 --- 不触发', () => {
    expect(isMarkdownText('---')).toBe(false)
  })

  it('空值与非字符串输入返回 false', () => {
    expect(isMarkdownText('')).toBe(false)
    expect(isMarkdownText('   \n\t')).toBe(false)
    expect(isMarkdownText(null)).toBe(false)
    expect(isMarkdownText(undefined)).toBe(false)
    expect(isMarkdownText(123)).toBe(false)
  })
})

describe('renderTodoMarkdown - 渲染与安全', () => {
  it('非 Markdown 文本返回空串（调用方回退纯文本）', () => {
    expect(renderTodoMarkdown('普通文本')).toBe('')
    expect(renderTodoMarkdown('1. 周报\n2. 日志')).toBe('')
    expect(renderTodoMarkdown(null)).toBe('')
  })

  it('GFM 表格渲染为 table 结构', () => {
    const html = renderTodoMarkdown('| 仓库 | 路径 |\n| --- | --- |\n| asgf | D:/work |')
    expect(html).toContain('<table>')
    expect(html).toContain('<thead>')
    expect(html).toContain('<tbody>')
    expect(html).toContain('<th>仓库</th>')
    expect(html).toContain('<td>asgf</td>')
  })

  it('围栏代码块走 hljs 高亮，未识别语言不报错', () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    try {
      const goHtml = renderTodoMarkdown('```go\nfunc main() {}\n```')
      expect(goHtml).toContain('<pre class="hljs">')
      expect(goHtml).toContain('hljs-keyword')

      const unknownHtml = renderTodoMarkdown('```nolang\nplain content\n```')
      expect(unknownHtml).toContain('<pre class="hljs">')
      expect(unknownHtml).toContain('plain content')
      const hljsErrors = errorSpy.mock.calls.filter((args) =>
        args.some((a) => String(a).includes("Could not find the language"))
      )
      expect(hljsErrors).toHaveLength(0)
    } finally {
      errorSpy.mockRestore()
    }
  })

  it('原始 HTML 被转义不注入（html:false）', () => {
    const html = renderTodoMarkdown('# 标题\n\n<script>alert(1)</script>')
    expect(html).not.toContain('<script>')
    expect(html).toContain('&lt;script&gt;')
  })

  it('javascript: 链接不产出可点击 href', () => {
    const html = renderTodoMarkdown('# x\n\n[点我](javascript:alert(1))')
    expect(html).not.toContain('href="javascript:')
    expect(html).not.toContain('<a href')
  })

  it('http(s) 链接产出 a 标签，单换行按 breaks 保留为 br', () => {
    const html = renderTodoMarkdown('# 标题\n\n第一行\n第二行\n\n[文档](https://example.com)')
    expect(html).toContain('<a href="https://example.com">文档</a>')
    expect(html).toContain('<br>')
  })

  it('不包含 chatMarkdown 的对话定制结构', () => {
    const html = renderTodoMarkdown('```chat-question\n{"questions":[]}\n```')
    expect(html).not.toContain('chat-question')
    expect(html).not.toContain('cmd-run')
  })
})
