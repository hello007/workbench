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

// 语言注册与 FilePreviewRenderer 同一套常规语言（hljs 为模块单例，注册幂等，
// 两处重复注册无副作用，仅为各自独立可加载）；plaintext 为额外注册项：
// 下方 highlight 回调对未识别语言固定回退 language:'plaintext'，漏注册会在
// 渲染时稳定触发 hljs「Could not find the language 'plaintext'」报错。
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

// markdown-it 实例：配置对齐 FilePreviewRenderer（html:false 防 XSS、linkify
// 自动链接），代码块走 highlight.js（未注册语言退化为 plaintext）。
// AI 回复中可能出现未闭合的代码围栏（流式中断场景），markdown-it 容错渲染，
// 无需额外处理。
const md = new MarkdownIt({
  html: false,
  linkify: true,
  breaks: true, // 对话场景单个换行即换行（与主流 AI 聊天 UI 一致；文件预览场景 breaks:false 不受影响）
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
 * 渲染 markdown 文本为 HTML（AI 对话 assistant 回复专用）。
 * 输入来自 claude CLI 回复文本，html:false 保证原始 HTML 被转义不注入。
 * @param {string} text markdown 文本
 * @param {string} sourceSessionId 子会话来源 id（P1 阶段 4）：非空时在 chat-question
 *   卡片根输出 data-source-session-id 锚与来源标签，父会话提问恒传空串。
 * @param {string} requestId 委派稳定键：随来源一起传给卡片供应答路由
 * @returns {string} HTML
 */
export function renderChatMarkdown(text, sourceSessionId = '', requestId = '') {
  if (!text) return ''
  return md.render(String(text), { sourceSessionId, requestId })
}

// ===== chat-question 选择题卡片渲染 =====
// 约定：模型在回复中输出 ```chat-question JSON``` 围栏承载选择题（格式见
// ChatService.chatQuestionPreamble），此处拦截该围栏渲染为可点选卡片；
// 点击与提交交互由 AiChatPanel 在气泡容器上事件委托处理（v-html 内无法绑 Vue 事件）。

// 默认 fence 渲染器（markdown-it 内置规则，显式保存以便普通代码块/非法 JSON 降级复用）
const defaultFence =
  md.renderer.rules.fence ||
  ((tokens, idx, options, env, self) => self.renderToken(tokens, idx, options))

/**
 * 校验并解析 chat-question 块 JSON。
 * @param {string} content 围栏内文本
 * @returns {Array|null} 合法返回 questions 数组（每项 {question, options:[{label,description?}], multiSelect?}），非法返回 null
 */
function parseChatQuestion(content) {
  let data
  try {
    data = JSON.parse(content)
  } catch {
    return null
  }
  const questions = data && data.questions
  if (!Array.isArray(questions) || questions.length === 0) return null
  for (const q of questions) {
    if (!q || typeof q.question !== 'string' || !q.question.trim()) return null
    if (!Array.isArray(q.options) || q.options.length === 0) return null
    for (const opt of q.options) {
      if (!opt || typeof opt.label !== 'string' || !opt.label.trim()) return null
    }
  }
  return questions
}

/**
 * 把合法 questions 渲染为选择题卡片 HTML（属性与文本均经 escapeHtml，防注入）。
 * 选项 data-q/data-idx 供点击委托定位；多选题项带 data-multi 与提示文案；
 * 提交按钮初始 disabled，选中任一项后由点击委托启用。
 * @param {Array} questions 已校验的问题数组
 * @param {string} sourceSessionId 子会话来源 id（空 = 父会话提问，不输出来源锚）
 * @param {string} requestId 委派稳定键（子会话卡片输出 data-request-id 供应答路由）
 * @returns {string} HTML
 */
function renderChatQuestionCard(questions, sourceSessionId = '', requestId = '') {
  const esc = md.utils.escapeHtml
  const source = sourceSessionId ? String(sourceSessionId) : ''
  const sourceAttr = source
    ? ` data-source-session-id="${esc(source)}" data-request-id="${esc(requestId || '')}"`
    : ''
  const sourceLabel = source
    ? `<div class="chat-question-source">来自子会话 ${esc(source)} 的提问</div>`
    : ''
  const items = questions
    .map((q, qi) => {
      const multi = q.multiSelect === true
      const opts = q.options
        .map((opt, oi) => {
          const title = typeof opt.description === 'string' && opt.description.trim()
            ? ` title="${esc(opt.description)}"`
            : ''
          return (
            `<button type="button" class="chat-question-option" data-q="${qi}" data-idx="${oi}"` +
            `${title}>${esc(opt.label)}</button>`
          )
        })
        .join('')
      const hint = multi ? '<span class="chat-question-hint">（可多选）</span>' : ''
      return (
        `<div class="chat-question-item" data-question="${esc(q.question)}"${multi ? ' data-multi="true"' : ''}>` +
        `<div class="chat-question-title">${esc(q.question)}${hint}</div>` +
        `<div class="chat-question-options">${opts}</div>` +
        `</div>`
      )
    })
    .join('')
  return (
    `<div class="chat-question"${sourceAttr}>` +
    sourceLabel +
    items +
    '<div class="chat-question-actions">' +
    '<button type="button" class="chat-question-submit" disabled>发送选择</button>' +
    '</div>' +
    '</div>'
  )
}

// fence 渲染分流：info 为 chat-question 且 JSON 合法渲染交互卡片；
// 其他围栏走默认代码块渲染，仅 shell 族语言（或无语言的单行内容）注入
// 「在终端执行」操作条（shouldWrapCmdRun），目录树/JSON/源码块不出按钮
// （未闭合围栏在流式期间同样按普通代码块容错显示，注入判定照常）

// 「在终端执行」操作条注入：普通代码块（非 chat-question）的 <pre> 外包一层
// .cmd-run-wrap 容器 + 头部操作条，按钮以 data-cmd-run 标记供事件委托定位。
// 命令原文不落 data 属性（多行/引号/长度受限），点击时经容器定位 pre>code 取
// textContent（天然还原 HTML 转义与高亮 span）。输出形态固定：AiChatPanel 的
// renderMsgMarkdown 字符串替换逻辑只命中 class="chat-question"/"cmd-run-btn"，
// 两者互不影响。
// 「在终端执行」按钮 tooltip 文案常量（导出共用：AiChatPanel 的无 cwd 置灰态
// 需把 tooltip 替换为「当前会话无工作目录」说明（PRD R3），常量共用防两处文案漂移）
export const CMD_RUN_BTN_TITLE = '写入全局底部终端（不自动回车，回车执行）'
export const CMD_RUN_BTN_TITLE_NO_CWD = '当前会话无工作目录，无法送入终端执行'

function wrapCmdRun(preHtml) {
  return (
    '<div class="cmd-run-wrap">' +
    '<div class="cmd-run-bar">' +
    '<button type="button" class="cmd-run-btn" data-cmd-run="true" ' +
    `title="${CMD_RUN_BTN_TITLE}">在终端执行</button>` +
    '</div>' +
    preHtml +
    '</div>'
  )
}

// 值得注入「在终端执行」的围栏语言白名单（shell 族）。目录树/JSON/文本/各语言
// 源码块不是命令，一律不注入（2026-11-03 真机反馈：目录结构被当命令出按钮）
const CMD_RUN_LANGS = new Set([
  'bash', 'sh', 'shell', 'zsh', 'fish',
  'powershell', 'pwsh', 'ps1',
  'cmd', 'batch', 'bat',
  'console', 'shell-session', 'terminal'
])

// shouldWrapCmdRun 判断围栏是否注入「在终端执行」操作条：
//   - 有语言标注：命中 shell 族白名单才注入（js/python/json/text/plaintext 等一律不注入）；
//   - 无语言标注：仅单行内容注入（单行裸围栏大概率是命令；目录树/结构化输出
//     都是多行，天然排除）；多行不注入。
function shouldWrapCmdRun(token) {
  const lang = (token.info || '').trim().split(/\s+/)[0].toLowerCase()
  if (lang) return CMD_RUN_LANGS.has(lang)
  // markdown-it 围栏内容固定带结尾换行，判定「单行」须先剥尾换行
  const content = (token.content || '').replace(/\n+$/, '')
  return content.trim().length > 0 && !content.includes('\n')
}

md.renderer.rules.fence = (tokens, idx, options, env, self) => {
  const token = tokens[idx]
  const lang = (token.info || '').trim().split(/\s+/)[0]
  if (lang !== 'chat-question') {
    const preHtml = defaultFence(tokens, idx, options, env, self)
    return shouldWrapCmdRun(token) ? wrapCmdRun(preHtml) : preHtml
  }
  const questions = parseChatQuestion(token.content)
  if (!questions) {
    const preHtml = defaultFence(tokens, idx, options, env, self)
    return shouldWrapCmdRun(token) ? wrapCmdRun(preHtml) : preHtml
  }
  return renderChatQuestionCard(questions, env?.sourceSessionId || '', env?.requestId || '')
}
