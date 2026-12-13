// ACP P2 真机鉴别脚本（浏览器模式 34115，验收任务临时工件，不入 e2e 目录）
// 目标：干净实例下验证 DEF-2（子会话在途气泡）与 W5 聚合、W3 审批链
import { chromium } from 'playwright'

const BASE = 'http://localhost:34115'
const TAG = (t, d) => console.log(`[${t}]`, typeof d === 'string' ? d : JSON.stringify(d))
const TMP = 'D:\\workspace\\workspace_ai\\tmp'

const browser = await chromium.launch()
const page = await browser.newPage()
page.on('console', m => { if (m.text().includes('★')) TAG('console-evt', m.text()) })
await page.goto(BASE, { waitUntil: 'domcontentloaded', timeout: 60000 })
await page.waitForTimeout(3000)

// --- 1. 探测面板与 store ---
const panels = await page.evaluate(() =>
  Array.from(document.querySelectorAll('[data-panel-id]')).map(e => e.dataset.panelId))
TAG('panels', panels)

const storeKeys = await page.evaluate(() => {
  const app = document.querySelector('#app').__vue_app__
  const s = app.config.globalProperties.$pinia._s.get('aiChat')
  return Object.keys(s || {})
})
TAG('store-keys', storeKeys)

// --- 2. 切到 AI 对话面板 ---
const aichatPanel = panels.find(p => /chat/i.test(p))
if (!aichatPanel) throw new Error('找不到 AI 对话面板 id')
await page.click(`[data-panel-id="${aichatPanel}"]`)
await page.waitForTimeout(800)

// --- 3. 目录：找 tmp 目录或新建 ---
const dirInfo = await page.evaluate((tmp) => {
  const app = document.querySelector('#app').__vue_app__
  const s = app.config.globalProperties.$pinia._s.get('aiChat')
  const found = (s.chatDirectories || []).find(d => d.path && d.path.replace(/\//g, '\\').toLowerCase().includes('workspace_ai\\tmp'))
  return { found: found ? { id: found.id, path: found.path } : null, methods: Object.keys(s).filter(k => /dir|session/i.test(k)) }
}, TMP)
TAG('dir', dirInfo)

let dirId = dirInfo.found?.id
if (!dirId) {
  dirId = await page.evaluate(async (tmp) => {
    const app = document.querySelector('#app').__vue_app__
    const s = app.config.globalProperties.$pinia._s.get('aiChat')
    const fn = s.addChatDirectory || s.createChatDirectory
    if (!fn) return null
    try { const r = await fn(tmp, 'acp-verify'); return r?.id || r || null } catch (e) { return 'ERR:' + e.message }
  }, TMP)
  TAG('dir-created', dirId)
}
if (!dirId || String(dirId).startsWith('ERR')) throw new Error('目录建立失败: ' + dirId)
await page.evaluate((id) => {
  const app = document.querySelector('#app').__vue_app__
  app.config.globalProperties.$pinia._s.get('aiChat').selectChatDirectory(id)
}, dirId)
await page.waitForTimeout(1000)

// --- 4. 新建会话（cwd 继承目录）---
const sess = await page.evaluate(async (dirId) => {
  const app = document.querySelector('#app').__vue_app__
  const s = app.config.globalProperties.$pinia._s.get('aiChat')
  const fn = s.createChatSession || s.addChatSession
  if (!fn) return { err: 'no-method', avail: Object.keys(s).filter(k => /session/i.test(k)) }
  try { const r = await fn(dirId, 'acp-verify'); return { id: r?.id || r, sel: s.selectedChatSessionId } } catch (e) { return { err: e.message } }
}, dirId)
TAG('session', sess)
if (!sess.id) throw new Error('会话建立失败: ' + JSON.stringify(sess))
const sessionId = typeof sess.id === 'string' ? sess.id : sess.id
await page.waitForTimeout(800)

// --- 5. 挂直听计数（浏览器模式 window.runtime shim）---
await page.evaluate(() => {
  window.__evtLog = []
  const names = ['chat-task:queued', 'chat-task:started', 'chat-task:output', 'chat-task:done', 'chat-task:subagent', 'chat-approval:request']
  for (const n of names) window.runtime.EventsOn(n, e => window.__evtLog.push({ n, sid: e?.sessionId, csid: e?.chatSessionId, req: e?.requestId, seq: e?.eventSeq }))
})

// --- 6. 发委派 prompt（store.runChat 直调，语义同 UI 发送链）---
const prompt = '请用 delegate_task 委派子任务 F2E：requestId 用 "f2e"，无依赖，任务：创建 f2e.txt 内容 1，然后 sleep 30，最后汇报完成。'
const sent = await page.evaluate(async ([sid, p]) => {
  const app = document.querySelector('#app').__vue_app__
  const s = app.config.globalProperties.$pinia._s.get('aiChat')
  const fn = s.runChat
  if (!fn) return { err: 'no-runChat' }
  const r = await fn(sid, p, 'default', '')
  return { taskID: r?.taskID ?? r, err: r?.error?.message || null }
}, [sessionId, prompt])
TAG('sent', sent)

// --- 7. 等 delegate_task 审批弹窗 → 点「允许」（显式应答，合法路径）---
let approvalClicked = false
try {
  await page.waitForSelector('.el-message-box', { timeout: 90000 })
  const boxText = await page.evaluate(() => document.querySelector('.el-message-box')?.innerText?.slice(0, 200))
  TAG('approval-box', boxText)
  const btns = await page.evaluate(() => Array.from(document.querySelectorAll('.el-message-box__btns button')).map(b => b.innerText))
  TAG('approval-btns', btns)
  await page.evaluate(() => {
    const allow = Array.from(document.querySelectorAll('.el-message-box__btns button')).find(b => b.innerText.includes('允许'))
    if (allow) allow.click()
  })
  approvalClicked = true
  TAG('approval', 'clicked-allow')
} catch { TAG('approval', 'no-box-90s（可能审批未触发或已自动放行）') }

// --- 8. 在途窗口轮询：store.chatTasks + 子气泡 DOM（30s 内每 3s 采样）---
const samples = []
for (let i = 0; i < 10; i++) {
  await page.waitForTimeout(3000)
  const snap = await page.evaluate(() => {
    const app = document.querySelector('#app').__vue_app__
    const s = app.config.globalProperties.$pinia._s.get('aiChat')
    return {
      tasks: Object.values(s.chatTasks || {}).map(t => ({ taskId: t.taskId, sessionId: t.sessionId, ws: t.workState, req: t.requestId, replyLen: (t.reply || '').length })),
      bubbleDom: !!document.querySelector('.chat-subagent-group-label'),
      subagentTagDom: Array.from(document.querySelectorAll('.chat-subagent-tag')).map(e => e.dataset.sessionId),
      evt: (window.__evtLog || []).slice(-6)
    }
  })
  samples.push(snap)
  if (snap.tasks.length === 0 && i >= 3 && snap.evt.some(e => e.n === 'chat-task:done' && e.req === 'f2e')) break
}
TAG('window-samples', samples)

// --- 9. 等子任务 done → 定型消息检查（W5 聚合 + 来源标签）---
for (let i = 0; i < 60; i++) {
  await page.waitForTimeout(3000)
  const done = await page.evaluate(() => {
    const app = document.querySelector('#app').__vue_app__
    const s = app.config.globalProperties.$pinia._s.get('aiChat')
    return {
      inFlight: Object.keys(s.chatTasks || {}).length,
      tagDom: Array.from(document.querySelectorAll('.chat-subagent-tag')).map(e => e.dataset.sessionId),
      lastMsgs: (s.chatMessages || []).slice(-3).map(m => ({ role: m.role, sid: m.sessionId || '', content: (m.content || '').slice(0, 60) }))
    }
  })
  if (done.inFlight === 0 && done.lastMsgs.some(m => m.content.includes('完成') || m.content.includes('汇报'))) { TAG('final', done); break }
  if (i === 59) TAG('final-timeout', done)
}

await page.screenshot({ path: '.trellis/tasks/12-13-acp-p2-def-1-4/tmp-verify-final.png', fullPage: false })
await browser.close()
TAG('done', 'script-finished')
