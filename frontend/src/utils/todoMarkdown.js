/**
 * 临时待办 Markdown 自动识别与渲染单点（docs/spec/temp-todo.md「Markdown 预览」）。
 *
 * 识别（D1 强特征+阈值）：命中围栏代码块、GFM 表格分隔行、ATX 标题、引用、
 * 任务列表任一强特征即判定为 Markdown；否则弱特征（无序/有序列表、行内代码、
 * 加粗、Markdown 链接）按类别计分，总分 ≥2 才判定。每类弱特征整篇至多计 1 分，
 * 避免纯编号清单、单独 #标签、裸 URL、文件路径被误判。
 *
 * 渲染（D3 基础 Markdown）：独立 markdown-it 实例（html:false 防 XSS、
 * linkify 自动链接、breaks 保留单换行），代码块走 highlight.js，未识别语言
 * 回退 plaintext；不含 chatMarkdown 的对话选择题与终端执行围栏定制。
 */
import MarkdownIt from 'markdown-it'
import hljs from 'highlight.js/lib/core'
import javascript from 'highlight.js/lib/languages/javascript'
import typescript from 'highlight.js/lib/languages/typescript'
import xml from 'highlight.js/lib/languages/xml'
import css from 'highlight.js/lib/languages/css'
import jsonLang from 'highlight.js/lib/languages/json'
import sql from 'highlight.js/lib/languages/sql'
import go from 'highlight.js/lib/languages/go'
import yaml from 'highlight.js/lib/languages/yaml'
import markdown from 'highlight.js/lib/languages/markdown'
import bash from 'highlight.js/lib/languages/bash'
import shell from 'highlight.js/lib/languages/shell'
import python from 'highlight.js/lib/languages/python'
import plaintext from 'highlight.js/lib/languages/plaintext'
import { debug } from './debug'

// 语言注册与 chatMarkdown.js 同一套（hljs 为模块单例，重复注册幂等）；
// 未识别语言统一回退 plaintext，必须注册，否则 highlight 回调会报错。
hljs.registerLanguage('javascript', javascript)
hljs.registerLanguage('typescript', typescript)
hljs.registerLanguage('xml', xml)
hljs.registerLanguage('html', xml)
hljs.registerLanguage('css', css)
hljs.registerLanguage('json', jsonLang)
hljs.registerLanguage('sql', sql)
hljs.registerLanguage('go', go)
hljs.registerLanguage('yaml', yaml)
hljs.registerLanguage('markdown', markdown)
hljs.registerLanguage('bash', bash)
hljs.registerLanguage('shell', shell)
hljs.registerLanguage('python', python)
hljs.registerLanguage('plaintext', plaintext)

// 强特征：任一命中即判定为 Markdown
const FENCE_RE = /^ {0,3}(`{3,}|~{3,})/
const ATX_HEADING_RE = /^ {0,3}#{1,6}\s+\S/
const BLOCKQUOTE_RE = /^ {0,3}>\s/
const TASK_LIST_RE = /^\s*[-*+]\s+\[[ xX]\]\s+\S/
// GFM 表格分隔行：允许前后管道与对齐冒号，须配合「本行含 | 且上一行含 |」判定
const TABLE_SEPARATOR_RE = /^ {0,3}\|?\s*:?-{3,}:?\s*(?:\|\s*:?-{3,}:?\s*)*\|?\s*$/

// 弱特征：每类整篇至多计 1 分，累计 ≥2 判定
const UNORDERED_LIST_RE = /^\s*[-*+]\s+\S/
const ORDERED_LIST_RE = /^\s*\d{1,9}[.)]\s+\S/
const INLINE_CODE_RE = /`[^`\n]+`/
const BOLD_RE = /\*\*[^*\n]+\*\*|__[^_\n]+__/
const MD_LINK_RE = /\[[^\]\n]+\]\([^)\n]+\)/

/**
 * 判断文本是否为 Markdown（强特征 + 弱特征阈值，口径见文件头注释）。
 * @param {unknown} text 待办正文原文
 * @returns {boolean}
 */
export function isMarkdownText(text) {
  if (typeof text !== 'string') return false
  const normalized = text.replace(/\r\n?/g, '\n')
  if (!normalized.trim()) return false
  const lines = normalized.split('\n')
  const weakKinds = new Set()
  let prevLineHasPipe = false
  for (const line of lines) {
    if (
      FENCE_RE.test(line) ||
      ATX_HEADING_RE.test(line) ||
      BLOCKQUOTE_RE.test(line) ||
      TASK_LIST_RE.test(line)
    ) {
      return true
    }
    if (line.includes('|') && prevLineHasPipe && TABLE_SEPARATOR_RE.test(line)) {
      return true
    }
    if (UNORDERED_LIST_RE.test(line)) weakKinds.add('ul')
    if (ORDERED_LIST_RE.test(line)) weakKinds.add('ol')
    if (INLINE_CODE_RE.test(line)) weakKinds.add('code')
    if (BOLD_RE.test(line)) weakKinds.add('bold')
    if (MD_LINK_RE.test(line)) weakKinds.add('link')
    prevLineHasPipe = line.includes('|')
  }
  return weakKinds.size >= 2
}

const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true,
  highlight(code, lang) {
    const language = lang && hljs.getLanguage(lang) ? lang : 'plaintext'
    try {
      return `<pre class="hljs"><code>${hljs.highlight(code, { language, ignoreIllegals: true }).value}</code></pre>`
    } catch {
      return `<pre class="hljs"><code>${md.utils.escapeHtml(code)}</code></pre>`
    }
  }
})

/**
 * 渲染待办正文为 Markdown HTML。
 * 未命中识别或渲染异常时返回空串，由调用方回退展示原文（降级不丢内容）。
 * @param {unknown} text 待办正文原文
 * @returns {string} HTML；空串表示按纯文本展示
 */
export function renderTodoMarkdown(text) {
  if (!isMarkdownText(text)) return ''
  try {
    return md.render(String(text))
  } catch (e) {
    debug.warn('todoMarkdown 渲染失败，降级为纯文本展示', e)
    return ''
  }
}
