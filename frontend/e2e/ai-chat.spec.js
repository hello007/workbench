/**
 * AI 对话工作台 E2E（mock 后端 chat-task:* 事件流，测「多会话对话 UI 链路正确性」）。
 *
 * 真实链路中 RunChat 起 claude CLI 子进程并经 Wails 事件推送
 * queued/started/output/done；E2E 以 {__value__, __preEvents__, __events__} 描述符
 * mock 该异步事件流——queued/started 先于 resolve 派发（对齐后端「先 emit 再返回」
 * 时序，wails-init.js 派发至 EventsOn 注册的回调），覆盖核心链路：
 * 1. 对话闭环：添加目录 -> 目录出现在侧栏 -> 选中（自动选中最近会话）->
 *    发送消息（RunChat 参数正确）-> 流式输出渲染 -> done 后消息定型 + 会话标题自动生成
 * 2. 会话切换：会话下拉（类 /resume）查看会话列表 -> 切换到历史会话 -> 消息随之加载
 *
 * mock 数据形状对齐 model.ChatDirectory / ChatSession / ChatMessage /
 * ChatTaskRunResult（见 model/chat_session.go json tag）。
 * done 事件 delayMs 延后派发，为「流式中」断言留出确定性观察窗口
 * （模式同 ai-function.spec.js 取消链路的 done 延迟派发）。
 */
import { test, expect, getWailsCalls, emitWailsEvent, openPanel } from './fixtures'

const PROMPT = '帮我梳理这个项目的目录结构'
const REPLY = '这是 AI 的回复：**加粗要点**。\n'

/** AI 对话侧栏目录项（形状对齐 model.ChatDirectory） */
const CHAT_DIR = {
  id: 'chatdir-1',
  path: 'D:/e2e-demo/demo-repo',
  displayName: '示例项目',
  sortOrder: 0,
  createdAt: 1757400000000
}

/** 初始会话：消息为空、无 claude session id（首通对话前） */
const EMPTY_SESSION = {
  id: 'chatsession-e2e-1',
  directoryId: 'chatdir-1',
  title: '新会话',
  cwd: 'D:/e2e-demo/demo-repo',
  claudeSessionId: '',
  createdAt: 1757400000000,
  updatedAt: 1757400000000,
  messages: []
}

/** done 重载后的定型会话：user + assistant 两条消息，claude session id 已产生 */
const FINAL_SESSION = {
  ...EMPTY_SESSION,
  claudeSessionId: 'claude-e2e-1',
  updatedAt: 1757400060000,
  messages: [
    { role: 'user', content: PROMPT, timestamp: 1757400001000, taskId: 'chattask-e2e-1' },
    { role: 'assistant', content: REPLY, timestamp: 1757400002000 }
  ]
}

/** RunChat 描述符：queued/started 在 resolve 前同步派发（真实时序：后端先 emit 再返回），
 * output 立即派发、done 延迟 2.5s，留出流式态断言窗口 */
const RUN_CHAT_WITH_STREAM_WINDOW = {
  __value__: 'chattask-e2e-1',
  __preEvents__: [
    { event: 'chat-task:queued', payload: { taskId: 'chattask-e2e-1' } },
    { event: 'chat-task:started', payload: { taskId: 'chattask-e2e-1', chatSessionId: 'chatsession-e2e-1' } }
  ],
  __events__: [
    {
      event: 'chat-task:output',
      delayMs: 300,
      payload: { taskId: 'chattask-e2e-1', chatSessionId: 'chatsession-e2e-1', text: REPLY }
    },
    {
      event: 'chat-task:done',
      delayMs: 2500,
      payload: {
        taskId: 'chattask-e2e-1',
        chatSessionId: 'chatsession-e2e-1',
        claudeSessionId: 'claude-e2e-1',
        reply: REPLY,
        exitCode: 0,
        error: '',
        canceled: false
      }
    }
  ]
}

/** AI 对话面板公共前置：打开首页并切到 AI 对话面板（data-panel-id="ai-chat" 语义定位） */
async function openAiChatPage(page) {
  await page.setViewportSize({ width: 1920, height: 1080 })
  await page.goto('/')
  // 活动画板第 3 项为 AI 对话入口（data-panel-id 语义定位，禁硬编码 nth）
  await openPanel(page, 'ai-chat')
  await expect(page.locator('.ai-chat-panel')).toBeVisible()
}

// ===== ACP P1 阶段 6 共用 fixture：委派事件流（子公告 + 子 output/done）=====
// 载荷形状对齐 model.ChatTaskState / ChatTaskRunResult（requestId / eventSeq /
// workState / stopReason / sessionId），事件经 fixtures 的 emitWailsEvent 路由。
const DELEGATE_CHILD_ID = 'child-e2e-1'
const DELEGATE_PARENT_ID = 'chatsession-e2e-1'
const DELEGATE_CHILD_TASK = 'chattask-child-e2e-1'
const DELEGATE_REQUEST_ID = 'req-e2e-1'
const DELEGATE_SESSION = { ...EMPTY_SESSION, title: '委派任务' }
const DELEGATE_CHILD_QUESTION =
  '子任务需要确认部署方式：\n\n```chat-question\n' +
  JSON.stringify({
    questions: [{ question: '子任务部署环境？', options: [{ label: '物理机' }, { label: '容器化' }] }]
  }, null, 2) + '\n```'

/** 父轮定型 → 子公告（preEvents）→ 子 output → 子 done 的委派事件流 */
const runChatWithChild = (childReply, costUsd = 0) => ({
  __value__: 'chattask-e2e-1',
  __preEvents__: [
    { event: 'chat-task:queued', payload: { taskId: 'chattask-e2e-1', workState: 'waiting', eventSeq: 0 } },
    {
      event: 'chat-task:started',
      payload: { taskId: 'chattask-e2e-1', chatSessionId: DELEGATE_PARENT_ID, sessionId: DELEGATE_PARENT_ID, workState: 'running', eventSeq: 1 }
    },
    {
      event: 'chat-task:subagent',
      payload: {
        taskId: '', chatSessionId: DELEGATE_PARENT_ID, sessionId: DELEGATE_CHILD_ID,
        childSessionId: DELEGATE_CHILD_ID, parentSessionId: DELEGATE_PARENT_ID,
        workState: 'running', requestId: DELEGATE_REQUEST_ID
      }
    }
  ],
  __events__: [
    {
      event: 'chat-task:done', delayMs: 40,
      payload: {
        taskId: 'chattask-e2e-1', chatSessionId: DELEGATE_PARENT_ID, sessionId: DELEGATE_PARENT_ID,
        workState: 'idle', stopReason: 'end_turn', eventSeq: 2,
        reply: '父轮完成', claudeSessionId: 'claude-e2e-1', exitCode: 0, error: '', canceled: false
      }
    },
    {
      event: 'chat-task:output', delayMs: 120,
      payload: {
        taskId: DELEGATE_CHILD_TASK, chatSessionId: DELEGATE_PARENT_ID, sessionId: DELEGATE_CHILD_ID,
        requestId: DELEGATE_REQUEST_ID, workState: 'running', eventSeq: 1, text: childReply
      }
    },
    {
      event: 'chat-task:done', delayMs: 2000,
      payload: {
        taskId: DELEGATE_CHILD_TASK, chatSessionId: DELEGATE_PARENT_ID, sessionId: DELEGATE_CHILD_ID,
        requestId: DELEGATE_REQUEST_ID, workState: 'idle', stopReason: 'end_turn', eventSeq: 2,
        reply: childReply, costUsd, exitCode: 0, error: '', canceled: false
      }
    }
  ]
})

/** 委派用例公共前置：打开 AI 对话面板并选中示例目录 */
async function openDelegateChat(page) {
  await openAiChatPage(page)
  await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()
  await expect(page.locator('.session-btn-label')).toHaveText('委派任务')
}

test.describe('AI 对话工作台', () => {
  test.describe('对话闭环', () => {
    test.use({
      wailsOverrides: {
        // ListChatDirectories 序列：面板挂载加载为空 -> 添加目录后重载返回新目录项
        ListChatDirectories: { __sequence__: [[], [CHAT_DIR]] },
        AddChatDirectory: CHAT_DIR,
        // GetChatSession 序列：选中目录自动选中会话（空消息）-> done 后重载定型消息
        GetChatSession: { __sequence__: [EMPTY_SESSION, FINAL_SESSION] },
        RunChat: RUN_CHAT_WITH_STREAM_WINDOW
      }
    })

    test('添加目录 -> 发送消息 -> 流式输出 -> done 后消息定型', async ({ page }) => {
      await openAiChatPage(page)

      // 添加目录：弹窗填路径与显示名（面板「添加目录」按钮入口）
      await page.locator('.panel-actions').getByRole('button', { name: '添加目录' }).click()
      const dialog = page.locator('.el-dialog:visible')
      await dialog.getByPlaceholder('例如: D:\\workspace\\demo').fill('D:/e2e-demo/demo-repo')
      await dialog.getByPlaceholder('留空则取目录名，例如: 项目管理').fill('示例项目')
      await dialog.getByRole('button', { name: '确定' }).click()

      // 目录出现在侧栏
      await expect(page.locator('.chat-dir-item', { hasText: '示例项目' })).toBeVisible()

      // 选中目录：加载会话列表并自动选中最近会话（按钮标题由「选择会话」变「新会话」）
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()
      await expect(page.locator('.session-btn-label')).toHaveText('新会话')

      // 输入需求发送
      await page.getByPlaceholder('输入需求').fill(PROMPT)
      await page.locator('.chat-send-btn').click()

      // RunChat 参数正确（会话 id + prompt + 权限模式 + 模型）
      const runCalls = await getWailsCalls(page, 'RunChat')
      expect(runCalls).toEqual([
        { method: 'RunChat', args: ['chatsession-e2e-1', PROMPT, 'default', ''] }
      ])

      // F2 回归（生产时序）：queued/started 事件先于 RunChat resolve 派发后，
      // resolve 即运行态——状态行不得停留在「排队等待中」
      await expect(page.locator('.chat-input-status')).toHaveText('回复生成中…')

      // 流式输出：assistant 气泡流式渲染（is-streaming 光标 + markdown 加粗）
      const streaming = page.locator('.chat-msg-bubble.is-streaming')
      await expect(streaming).toBeVisible()
      await expect(streaming.locator('strong')).toHaveText('加粗要点')

      // done 后消息定型：流式光标消失，消息区定型渲染 user + assistant 内容
      await expect(page.locator('.chat-msg-bubble.is-streaming')).toHaveCount(0)
      await expect(page.locator('.chat-msg-row.user .chat-msg-text')).toHaveText(PROMPT)
      await expect(page.locator('.chat-msg-md strong')).toHaveText('加粗要点')

      // 首条消息自动生成会话标题（默认标题未被用户改过时，以前 20 字覆盖）
      await expect
        .poll(() => getWailsCalls(page, 'UpdateChatSessionTitle'))
        .toEqual([{ method: 'UpdateChatSessionTitle', args: ['chatsession-e2e-1', PROMPT] }])
    })

    test('运行中插话：流式未完成时再发消息直接入队（不弹确认不取消）', async ({ page }) => {
      await openAiChatPage(page)

      await page.locator('.panel-actions').getByRole('button', { name: '添加目录' }).click()
      const dialog = page.locator('.el-dialog:visible')
      await dialog.getByPlaceholder('例如: D:\\workspace\\demo').fill('D:/e2e-demo/demo-repo')
      await dialog.getByRole('button', { name: '确定' }).click()
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()
      await expect(page.locator('.session-btn-label')).toHaveText('新会话')

      // 第一条消息：done 延迟 2.5s，制造流式窗口
      await page.getByPlaceholder('输入需求').fill(PROMPT)
      await page.locator('.chat-send-btn').click()
      await expect(page.locator('.chat-msg-bubble.is-streaming')).toBeVisible()

      // 流式中直接发第二条（插话）：无确认弹窗、RunChat 第二次调用
      const SECOND = '补充一下：重点看 service 层'
      await page.getByPlaceholder('输入需求').fill(SECOND)
      await page.locator('.chat-send-btn').click()

      await expect
        .poll(async () => (await getWailsCalls(page, 'RunChat')).length, { timeout: 5000 })
        .toBe(2)
      const runCalls = await getWailsCalls(page, 'RunChat')
      expect(runCalls[1]).toEqual({
        method: 'RunChat',
        args: ['chatsession-e2e-1', SECOND, 'default', '']
      })
      // 插话 user 气泡就地追加（两条 user 消息）
      await expect(page.locator('.chat-msg-row.user .chat-msg-text')).toHaveText([PROMPT, SECOND])
      // 停止按钮出现（有在途轮次），发送按钮仍在（发送恒可用）
      await expect(page.locator('.chat-stop-btn')).toBeVisible()
      await expect(page.locator('.chat-send-btn')).toBeVisible()
      // 无任何确认弹窗（持续会话模型：切换/插话不打断）
      await expect(page.locator('.el-message-box')).toHaveCount(0)
    })

    test('停止按钮：中断当前轮（CancelChatTask 按在途轮次调用）', async ({ page }) => {
      await openAiChatPage(page)

      await page.locator('.panel-actions').getByRole('button', { name: '添加目录' }).click()
      const dialog = page.locator('.el-dialog:visible')
      await dialog.getByPlaceholder('例如: D:\\workspace\\demo').fill('D:/e2e-demo/demo-repo')
      await dialog.getByRole('button', { name: '确定' }).click()
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()

      await page.getByPlaceholder('输入需求').fill(PROMPT)
      await page.locator('.chat-send-btn').click()
      await expect(page.locator('.chat-stop-btn')).toBeVisible()

      await page.locator('.chat-stop-btn').click()
      await expect
        .poll(() => getWailsCalls(page, 'CancelChatTask'))
        .toEqual([{ method: 'CancelChatTask', args: ['chattask-e2e-1'] }])
    })
  })

  test.describe('工具授权审批', () => {
    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [EMPTY_SESSION],
        GetChatSession: EMPTY_SESSION,
        RunChat: 'chattask-approval-1'
      }
    })

    test('审批请求弹窗：允许应答 RespondChatApprovalForSession(requestId, 来源会话, true)', async ({ page }) => {
      await openAiChatPage(page)
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()
      await expect(page.locator('.session-btn-label')).toHaveText('新会话')

      await page.getByPlaceholder('输入需求').fill('创建一个目录')
      await page.locator('.chat-send-btn').click()

      // 后端下发审批请求（chat-approval:request 事件）
      await emitWailsEvent(page, 'chat-approval:request', {
        requestId: 'approval-req-1',
        chatSessionId: 'chatsession-e2e-1',
        taskId: 'chattask-approval-1',
        toolName: 'Bash',
        input: { command: 'mkdir demo', description: '' },
        description: '创建目录 demo'
      })

      // 审批弹窗：工具名 + 描述 + 入参
      const box = page.locator('.el-message-box')
      await expect(box).toBeVisible()
      await expect(box).toContainText('工具授权：Bash')
      await expect(box).toContainText('创建目录 demo')
      await expect(box).toContainText('mkdir demo')

      // 允许：按 requestId 应答
      await box.getByRole('button', { name: '允许' }).click()
      await expect
        .poll(() => getWailsCalls(page, 'RespondChatApprovalForSession'))
        .toEqual([{ method: 'RespondChatApprovalForSession', args: ['approval-req-1', 'chatsession-e2e-1', true] }])
    })

    test('审批请求弹窗：拒绝应答 RespondChatApprovalForSession(requestId, 来源会话, false)', async ({ page }) => {
      await openAiChatPage(page)
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()

      await page.getByPlaceholder('输入需求').fill('删除文件')
      await page.locator('.chat-send-btn').click()

      await emitWailsEvent(page, 'chat-approval:request', {
        requestId: 'approval-req-2',
        chatSessionId: 'chatsession-e2e-1',
        taskId: 'chattask-approval-1',
        toolName: 'Bash',
        input: { command: 'rm -rf tmp' },
        description: ''
      })
      const box = page.locator('.el-message-box')
      await expect(box).toBeVisible()

      // 拒绝：行为 deny + 拒绝原因回传模型
      await box.getByRole('button', { name: '拒绝' }).click()
      await expect
        .poll(() => getWailsCalls(page, 'RespondChatApprovalForSession'))
        .toEqual([{ method: 'RespondChatApprovalForSession', args: ['approval-req-2', 'chatsession-e2e-1', false] }])
    })

    test('审批请求失效（轮结束自动拒绝）：cancelled 撤队列不再重复弹窗', async ({ page }) => {
      // 弹窗确认挂起：审批仍在展示时收到 cancelled
      await openAiChatPage(page)
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()

      await page.getByPlaceholder('输入需求').fill('建目录')
      await page.locator('.chat-send-btn').click()

      await emitWailsEvent(page, 'chat-approval:request', {
        requestId: 'approval-req-3',
        chatSessionId: 'chatsession-e2e-1',
        taskId: 'chattask-approval-1',
        toolName: 'Bash',
        input: {},
        description: ''
      })
      await expect(page.locator('.el-message-box')).toBeVisible()

      // 轮结束自动拒绝：cancelled 事件不影响已展示弹窗（用户应答时后端报已失效静默降级）
      await emitWailsEvent(page, 'chat-approval:cancelled', {
        requestId: 'approval-req-3',
        chatSessionId: 'chatsession-e2e-1',
        reason: '该轮对话已结束，审批请求已失效'
      })
      await expect(page.locator('.el-message-box')).toBeVisible()
      await expect
        .poll(() => getWailsCalls(page, 'RespondChatApprovalForSession').then((c) => c.length))
        .toBe(0)
    })
  })

  test.describe('会话切换', () => {
    // 两条历史会话（列表按最近活跃降序：B 在前默认选中，A 为更早会话）
    const SESSION_B = {
      id: 'chatsession-b',
      directoryId: 'chatdir-1',
      title: '重构方案讨论',
      cwd: 'D:/e2e-demo/demo-repo',
      claudeSessionId: 'claude-b',
      createdAt: 1757400000000,
      updatedAt: 1757400900000
    }
    const SESSION_A = {
      id: 'chatsession-a',
      directoryId: 'chatdir-1',
      title: '初始调研',
      cwd: 'D:/e2e-demo/demo-repo',
      claudeSessionId: 'claude-a',
      createdAt: 1757300000000,
      updatedAt: 1757310000000
    }
    const SESSION_B_FULL = {
      ...SESSION_B,
      messages: [
        { role: 'user', content: '梳理重构方案', timestamp: 1757400001000 },
        { role: 'assistant', content: 'B 的回复内容', timestamp: 1757400002000 }
      ]
    }
    const SESSION_A_FULL = {
      ...SESSION_A,
      messages: [
        { role: 'user', content: '调研现有模块划分', timestamp: 1757300001000 }
      ]
    }

    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [SESSION_B, SESSION_A],
        // GetChatSession 序列：默认选中 B -> 切换到 A
        GetChatSession: { __sequence__: [SESSION_B_FULL, SESSION_A_FULL] }
      }
    })

    test('会话下拉查看列表并切换：进入历史会话加载其消息', async ({ page }) => {
      await openAiChatPage(page)

      // 选中目录后默认选中最近更新会话（重构方案讨论）
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()
      await expect(page.locator('.session-btn-label')).toHaveText('重构方案讨论')
      await expect(page.locator('.chat-msg-row.user .chat-msg-text')).toHaveText('梳理重构方案')

      // 打开会话下拉（类 /resume），切到更早的「初始调研」
      await page.locator('.session-btn').click()
      await page.locator('.session-menu .session-menu-title', { hasText: '初始调研' }).click()

      // 会话按钮标题与消息区切换到目标会话
      await expect(page.locator('.session-btn-label')).toHaveText('初始调研')
      await expect(page.locator('.chat-msg-row.user .chat-msg-text')).toHaveText('调研现有模块划分')

      // GetChatSession 按切换顺序加载两份消息
      const calls = await getWailsCalls(page, 'GetChatSession')
      expect(calls.map((c) => c.args[0])).toEqual(['chatsession-b', 'chatsession-a'])
    })
  })

  test.describe('选择题卡片交互', () => {
    // 围栏 JSON 契约（唯一契约源 frontend/src/utils/chatMarkdown.js parseChatQuestion）：
    // { questions: [{ question, options: [{ label, description? }], multiSelect? }] }
    // 渲染为 .chat-question 卡片（题目 + 选项按钮 + 初始禁用的「发送选择」提交钮）；
    // 点选/提交交互由 AiChatPanel 在气泡容器上事件委托处理（v-html 内无法绑 Vue 事件）
    const QUESTION_JSON = {
      questions: [
        {
          question: '部署环境选哪种？',
          options: [{ label: '物理机' }, { label: '容器化', description: 'K8s 集群部署' }]
        },
        {
          question: '是否启用灰度发布？',
          options: [{ label: '启用' }, { label: '不启用' }]
        }
      ]
    }
    // assistant 消息携带 ```chat-question JSON``` 围栏（真实链路：RunChat output
    // 事件流式累积后随 done 持久化；本用例直接经 GetChatSession 会话 fixture 注入，
    // 事件流渲染已由「对话闭环」用例覆盖，此处聚焦卡片渲染与交互链）
    const QUESTION_CONTENT =
      '为确认部署方案，请回答以下问题：\n\n' +
      '```chat-question\n' +
      JSON.stringify(QUESTION_JSON, null, 2) +
      '\n```'
    const QUESTION_SESSION = {
      id: 'chatsession-e2e-1',
      directoryId: 'chatdir-1',
      // 非默认标题：提交答案不触发首条消息自动改名（UpdateChatSessionTitle 不出现）
      title: '部署方案确认',
      cwd: 'D:/e2e-demo/demo-repo',
      claudeSessionId: 'claude-e2e-1',
      createdAt: 1757400000000,
      updatedAt: 1757400000000
    }
    const QUESTION_SESSION_FULL = {
      ...QUESTION_SESSION,
      messages: [
        { role: 'user', content: '帮我确认部署方案', timestamp: 1757400001000, taskId: 'chattask-q1' },
        // taskId 必带（model.ChatMessage.TaskID）：卡片提交经 data-task-id 对号
        // 标记已答（renderMsgMarkdown 据此在重渲染时兜底追加置灰类）
        { role: 'assistant', content: QUESTION_CONTENT, timestamp: 1757400002000, taskId: 'chattask-q1' }
      ]
    }

    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [QUESTION_SESSION],
        GetChatSession: QUESTION_SESSION_FULL,
        // 提交答案走 runChat 常规链路：RunChat 第二轮返回新任务 id（答案文本本轮
        // 无 output/done 事件不影响被断言面——置灰在 runChat resolve 后即写入）
        RunChat: 'chattask-answer-2'
      }
    })

    test('卡片渲染 → 点选启用提交 → 提交置灰并按题序回传答案消息', async ({ page }) => {
      await openAiChatPage(page)
      await page.locator('.chat-dir-item', { hasText: '示例项目' }).click()

      // 卡片渲染：两道题 + 选项 + 提交钮初始禁用；description 进选项 title 提示
      const card = page.locator('.chat-question')
      await expect(card).toBeVisible()
      const items = card.locator('.chat-question-item')
      await expect(items).toHaveCount(2)
      // 按题目文本语义锚定条目，避免列表下标漂移造成假绿
      const q1 = items.filter({ hasText: '部署环境选哪种？' })
      const q2 = items.filter({ hasText: '是否启用灰度发布？' })
      await expect(q1.locator('.chat-question-title')).toHaveText('部署环境选哪种？')
      await expect(q2.locator('.chat-question-title')).toHaveText('是否启用灰度发布？')
      await expect(q1.locator('.chat-question-option')).toHaveCount(2)
      const submit = card.locator('.chat-question-submit')
      await expect(submit).toBeDisabled()
      await expect(submit).toHaveText('发送选择')
      await expect(
        q1.locator('.chat-question-option', { hasText: '容器化' })
      ).toHaveAttribute('title', 'K8s 集群部署')

      // 点选选项：selected 态 + 单选 radio 语义（同题重选清除前选）
      await q1.locator('.chat-question-option', { hasText: '物理机' }).click()
      await expect(q1.locator('.chat-question-option', { hasText: '物理机' })).toHaveClass(/selected/)
      await q1.locator('.chat-question-option', { hasText: '容器化' }).click()
      await expect(q1.locator('.chat-question-option', { hasText: '容器化' })).toHaveClass(/selected/)
      await expect(q1.locator('.chat-question-option', { hasText: '物理机' })).not.toHaveClass(/selected/)

      // 每题至少选中一项才启用提交（第 2 题未答仍禁用）
      await expect(submit).toBeDisabled()
      await q2.locator('.chat-question-option', { hasText: '不启用' }).click()
      await expect(submit).toBeEnabled()

      // 提交：答案按题序拼文本作为新消息发出（用户气泡就地追加 + RunChat 回传）
      await submit.click()
      const answerText =
        '用户通过选项卡片回答：\n1. 部署环境选哪种？：容器化\n2. 是否启用灰度发布？：不启用'
      const answerBubble = page
        .locator('.chat-msg-row.user .chat-msg-text')
        .filter({ hasText: '用户通过选项卡片回答' })
      await expect(answerBubble).toBeVisible()
      await expect(answerBubble).toContainText('1. 部署环境选哪种？：容器化')
      await expect(answerBubble).toContainText('2. 是否启用灰度发布？：不启用')
      await expect(page.locator('.chat-input-status')).toHaveText('回复生成中…')
      await expect.poll(async () => getWailsCalls(page, 'RunChat')).toEqual([
        { method: 'RunChat', args: ['chatsession-e2e-1', answerText, 'default', ''] }
      ])

      // 卡片置灰（chat-question-answered：store 标记 + renderMsgMarkdown 兜底重渲染）
      await expect(page.locator('.chat-question')).toHaveClass(/chat-question-answered/)
    })
  })

  test.describe('委派入口与子会话投影', () => {
    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [DELEGATE_SESSION],
        // 选中目录加载一次空会话，父/子 done 重载定型会话（序列耗尽 hold last）
        GetChatSession: {
          __sequence__: [
            DELEGATE_SESSION,
            { ...DELEGATE_SESSION, messages: [{ role: 'user', content: '委派分析登录模块', timestamp: 1757400001000, taskId: 'chattask-e2e-1' }] }
          ]
        },
        RunChat: runChatWithChild('子任务分析完成', 0.75)
      }
    })

    test('底栏委派入口只写输入框，重复点击不叠加，发送仅一次 RunChat', async ({ page }) => {
      await openDelegateChat(page)

      const button = page.locator('[data-action="delegate-task"]')
      await expect(button).toBeVisible()
      await button.click()
      await expect(page.getByPlaceholder('输入需求')).toHaveValue('/delegate ')
      await button.click()
      await expect(page.getByPlaceholder('输入需求')).toHaveValue('/delegate ')
      expect(await getWailsCalls(page, 'RunChat')).toEqual([])

      await page.getByPlaceholder('输入需求').fill('/delegate 分析登录模块')
      await page.locator('.chat-send-btn').click()
      await expect
        .poll(() => getWailsCalls(page, 'RunChat'))
        .toEqual([{ method: 'RunChat', args: [DELEGATE_PARENT_ID, '/delegate 分析登录模块', 'default', ''] }])
    })

    test('斜杠补全 /delegate 与底栏入口共用路径，不重复触发对话', async ({ page }) => {
      await openDelegateChat(page)

      await page.getByPlaceholder('输入需求').fill('/dele')
      await expect(page.locator('.skill-popup-cmd', { hasText: '/delegate' })).toBeVisible()
      await page.getByPlaceholder('输入需求').press('Enter')
      await expect(page.getByPlaceholder('输入需求')).toHaveValue('/delegate ')
      expect(await getWailsCalls(page, 'RunChat')).toEqual([])

      await page.locator('.chat-send-btn').click()
      await expect
        .poll(() => getWailsCalls(page, 'RunChat'))
        .toEqual([{ method: 'RunChat', args: [DELEGATE_PARENT_ID, '/delegate', 'default', ''] }])
    })

    test('子会话按 sessionId 分桶并带来源锚，成本只出现在子卡片', async ({ page }) => {
      await openDelegateChat(page)
      await page.getByPlaceholder('输入需求').fill('委派分析登录模块')
      await page.locator('.chat-send-btn').click()

      // 来源锚：组标签与来源标签均带 child/parent 维度，语义定位不依赖列表下标。
      // 合并为一次 poll 读取，避免 done 摘除流式任务时两次断言之间元素消失。
      const groupLabel = page.locator('.chat-subagent-group-label[data-session-id="child-e2e-1"]')
      await expect
        .poll(() => groupLabel.evaluateAll((els) => els.map((el) => ({
          session: el.dataset.sessionId, parent: el.dataset.parentSessionId
        }))))
        .toEqual([{ session: 'child-e2e-1', parent: 'chatsession-e2e-1' }])
      await expect(page.locator('.chat-subagent-tag[data-session-id="child-e2e-1"]')).toBeVisible()
      await expect(page.locator('.chat-msg-bubble.is-streaming', { hasText: '子任务分析完成' })).toBeVisible()

      // 子成本只在子卡片展示，父会话消息不带该字段
      const cost = page.locator('[data-cost-usd="0.75"]')
      await expect(cost).toBeVisible()
      const parentRows = page.locator('.chat-msg-row').filter({ hasNot: page.locator('.chat-subagent-tag') })
      await expect(parentRows.filter({ hasText: '$0.75' })).toHaveCount(0)
    })
  })

  test.describe('子会话问题卡片与审批来源', () => {
    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [DELEGATE_SESSION],
        GetChatSession: { __sequence__: [DELEGATE_SESSION, { ...DELEGATE_SESSION, messages: [] }] },
        RunChat: runChatWithChild(DELEGATE_CHILD_QUESTION, 0),
        RespondChatSubagentQuestion: null,
        RespondChatApprovalForSession: null
      }
    })

    test('子问题卡片带来源锚，流式窗口内点选后按子会话路由应答而非 runChat', async ({ page }) => {
      await openDelegateChat(page)
      await page.getByPlaceholder('输入需求').fill('委派确认部署')
      await page.locator('.chat-send-btn').click()

      // P3 后定型子卡只读（见下条用例），点选交互须在流式窗口内完成（子 done
      // 延迟 2000ms）：应答调用同步派发，不受随后 done 定型重绘影响。
      const card = page.locator('.chat-question[data-source-session-id="child-e2e-1"]')
      await expect(card).toBeVisible()
      // 窗口钉住：卡片须仍处流式非只读态才可点选——定型重绘若先到，本断言超时
      // 即红且语义明确，不落成点选后零应答的间接失败。
      await expect(card).not.toHaveClass(/chat-question-read-only/)
      const submit = card.locator('.chat-question-submit')
      await expect(submit).toBeDisabled()
      await card.locator('.chat-question-option', { hasText: '容器化' }).click()
      await expect(submit).toBeEnabled()
      await submit.click()

      // 子轮 done 定型后：回填定型子卡经已答 map 命中置灰（answered 优先于只读降级）
      await expect(page.locator('.chat-msg-bubble.is-streaming')).toHaveCount(0)
      await expect
        .poll(() => getWailsCalls(page, 'RespondChatSubagentQuestion'))
        .toEqual([{
          method: 'RespondChatSubagentQuestion',
          args: [
            DELEGATE_CHILD_ID, DELEGATE_REQUEST_ID, DELEGATE_CHILD_TASK,
            '用户通过选项卡片回答：\n1. 子任务部署环境？：容器化'
          ]
        }])
      // 只有初始发送一次 RunChat：答案走子会话应答，不写成父会话新消息
      await expect.poll(async () => (await getWailsCalls(page, 'RunChat')).length).toBe(1)
      await expect(card).toHaveClass(/chat-question-answered/)
      await expect(page.locator('.chat-question-readonly-note')).toHaveCount(0)
    })

    test('子会话来源定型卡只读（DEF-8）：定型后点击兜底拦截零应答调用', async ({ page }) => {
      await openDelegateChat(page)
      await page.getByPlaceholder('输入需求').fill('委派确认部署')
      await page.locator('.chat-send-btn').click()

      // 等子轮 done 定型：回填的定型子卡带只读降级（子轮已终态，应答无处投递）。
      // 只读类与说明文案是定型终态唯一信号，直接等待可穿过父/子 done 的中间态。
      const card = page.locator('.chat-question[data-source-session-id="child-e2e-1"]')
      await expect(card).toHaveClass(/chat-question-read-only/)
      await expect(card.locator('.chat-question-readonly-note')).toHaveText('子会话已结束，不可再回答')

      // 样式层 pointer-events:none 已断真实指针交互；此处以程序化 click 验证 JS
      // 兜底拦截（onChatQuestionClick 命中只读类直接返回）。提交腿的 el.click() 是
      // no-op（disabled 提交钮天然不可点），仅保留作回归哨兵；真正的兜底拦截由
      // 选项点击腿 + 组件单测覆盖：零应答调用、选项不进选中态、不写成父会话
      // 新消息（RunChat 仅初始发送一次）
      await card.locator('.chat-question-option', { hasText: '容器化' }).evaluate((el) => el.click())
      await card.locator('.chat-question-submit').evaluate((el) => el.click())
      await expect.poll(async () => (await getWailsCalls(page, 'RespondChatSubagentQuestion')).length).toBe(0)
      await expect.poll(async () => (await getWailsCalls(page, 'RunChat')).length).toBe(1)
      await expect(card.locator('.chat-question-option', { hasText: '容器化' })).not.toHaveClass(/selected/)
    })

    test('子会话审批弹窗显示来源会话并按来源路由应答', async ({ page }) => {
      await openDelegateChat(page)
      await emitWailsEvent(page, 'chat-approval:request', {
        requestId: 'req-approval-child',
        chatSessionId: DELEGATE_PARENT_ID,
        sourceSessionId: DELEGATE_CHILD_ID,
        taskId: DELEGATE_CHILD_TASK,
        toolName: 'Bash',
        input: { command: 'git status' },
        description: '查看工作区状态'
      })

      const box = page.locator('.el-message-box')
      await expect(box).toContainText('来源子会话：child-e2e-1')
      await expect(box).toContainText('子会话 child-e2e-1')
      await box.getByRole('button', { name: '允许' }).click()
      await expect
        .poll(() => getWailsCalls(page, 'RespondChatApprovalForSession'))
        .toEqual([{
          method: 'RespondChatApprovalForSession',
          args: ['req-approval-child', DELEGATE_CHILD_ID, true]
        }])
    })
  })

  // ===== ACP P1 阶段 8：事件恢复与 requestId 二维判别 =====
  // 覆盖可观察的 UI 收敛面；父子映射本身为 store 内存态、无 UI 锚，
  // 由 aiChat.spec.js 的 restoreChatTaskState 用例直接断言（见用例 B 注释）。
  test.describe('委派事件恢复', () => {
    // ListChatActiveTasks 调用序：① 初始打开面板（无任务）② 切回仍报在途
    // ③ 切回首次查无 ④ 点击「重试」二次查无。耗尽后 hold last。
    test.use({
      wailsOverrides: {
        ListChatDirectories: [CHAT_DIR],
        ListChatSessions: [DELEGATE_SESSION],
        GetChatSession: DELEGATE_SESSION,
        ListChatActiveTasks: {
          __sequence__: [
            [],
            [{
              taskId: 'chattask-restore-e2e', chatSessionId: DELEGATE_PARENT_ID,
              sessionId: 'child-restore-e2e', requestId: 'req-restore-e2e',
              workState: 'running', eventSeq: 1, reply: '子回复'
            }],
            [],
            []
          ]
        }
      }
    })

    test('同 requestId：同序号补发忽略 / 高序号推进 / 序号回退按新纪元重置', async ({ page }) => {
      await openDelegateChat(page)
      const child = 'child-replay-e2e'
      const requestId = 'req-replay-e2e'
      const taskId = 'chattask-replay-e2e'
      await emitWailsEvent(page, 'chat-task:subagent', {
        taskId: '', chatSessionId: DELEGATE_PARENT_ID, sessionId: child,
        childSessionId: child, parentSessionId: DELEGATE_PARENT_ID,
        workState: 'running', requestId
      })
      const output = (seq, text) => ({
        taskId, chatSessionId: DELEGATE_PARENT_ID, sessionId: child,
        requestId, workState: 'running', eventSeq: seq, text
      })
      const bubble = page.locator('.chat-msg-bubble.is-streaming')

      await emitWailsEvent(page, 'chat-task:output', output(1, '首帧'))
      await expect(bubble).toContainText('首帧')
      // 同序号补发帧：基准不回退、正文不重复累加
      await emitWailsEvent(page, 'chat-task:output', output(1, '补发帧'))
      await expect(bubble).toContainText('首帧')
      await expect(bubble).not.toContainText('补发帧')
      // 高序号真实增量：应用并推进基准
      await emitWailsEvent(page, 'chat-task:output', output(2, '增量'))
      await expect(bubble).toContainText('首帧增量')
      // 序号回退：跨进程重放按新纪元接受并重置基准；随后同序号帧仍按补发忽略
      await emitWailsEvent(page, 'chat-task:output', output(1, '新纪元'))
      await expect(bubble).toContainText('首帧增量新纪元')
      await emitWailsEvent(page, 'chat-task:output', output(1, '新纪元补发'))
      await expect(bubble).not.toContainText('新纪元补发')
    })

    // 父子映射（subagentSessions）为 store 内存态、无 UI 锚，其「在途保留 /
    // 历史丢弃」由 aiChat.spec.js 的 restoreChatTaskState 用例直接断言；本例
    // 只验证可观察面：在途恢复保分组、首次查无留占位、二次查无收敛摘除。
    test('面板切回按在途白名单恢复子轮次，二次查无才摘除流式分组', async ({ page }) => {
      await openDelegateChat(page)
      const child = 'child-restore-e2e'
      await emitWailsEvent(page, 'chat-task:subagent', {
        taskId: '', chatSessionId: DELEGATE_PARENT_ID, sessionId: child,
        childSessionId: child, parentSessionId: DELEGATE_PARENT_ID,
        workState: 'running', requestId: 'req-restore-e2e'
      })
      await emitWailsEvent(page, 'chat-task:output', {
        taskId: 'chattask-restore-e2e', chatSessionId: DELEGATE_PARENT_ID, sessionId: child,
        requestId: 'req-restore-e2e', workState: 'running', eventSeq: 1, text: '子回复'
      })
      const group = page.locator(`.chat-subagent-group-label[data-session-id="${child}"]`)
      await expect(group).toBeVisible()

      // 切走再切回：后端仍报在途 -> 子轮次与来源分组保留，不出现 unknown 占位
      await openPanel(page, 'directory')
      await openPanel(page, 'ai-chat')
      await expect(group).toBeVisible()
      await expect(page.locator('.chat-unknown-hint')).toHaveCount(0)

      // 首次查无：unknown 占位保留已累积回复，不把最后 running 当当前态
      await openPanel(page, 'directory')
      await openPanel(page, 'ai-chat')
      await expect(page.locator('.chat-unknown-hint')).toBeVisible()
      await expect(group).toBeVisible()

      // 二次查无：摘除轮次，流式分组消失且历史公告不重建（不复用旧映射造幽灵分组）
      await page.locator('.chat-unknown-hint').getByRole('button', { name: '重试' }).click()
      await expect(group).toHaveCount(0)
      await expect(page.locator('.chat-msg-bubble.is-streaming')).toHaveCount(0)
    })
  })
})
