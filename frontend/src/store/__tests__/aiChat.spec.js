import { describe, it, expect, vi, beforeEach } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { flushPromises } from '@vue/test-utils'
import { useAiChatStore } from '..'
import {
  ListChatDirectories,
  AddChatDirectory,
  UpdateChatDirectory,
  RemoveChatDirectory,
  ReorderChatDirectories,
  ListChatSessions,
  CreateChatSession,
  GetChatSession,
  DeleteChatSession,
  UpdateChatSessionTitle,
  RunChat,
  CancelChatTask,
  ListChatActiveTasks,
  RespondChatSubagentQuestion,
  ListChatTemplates,
  AddChatTemplate,
  UpdateChatTemplate,
  RemoveChatTemplate,
  GetChatSettings,
  SaveChatSettings,
  DiscoverChatClis,
  GetClaudeDefaultModel
} from '../../../wailsjs/go/main/App'

// AI 对话全域绑定 mock（形状对齐 model.ChatDirectory / ChatSession / ChatTemplate
// / ChatSettings 与 App.d.ts 签名）。vi.mock 提升到文件顶部，上方静态 import
// 拿到的即这里的 mock。
vi.mock('../../../wailsjs/go/main/App', () => ({
  GetClaudeDefaultModel: vi.fn(() => Promise.resolve('')),
  ListChatDirectories: vi.fn(() => Promise.resolve([
    { id: 'chatdir-1', path: 'C:\\projects\\app', displayName: '项目管理', sortOrder: 0, createdAt: 1000 },
    { id: 'chatdir-2', path: 'C:\\work\\server', displayName: 'server', sortOrder: 1, createdAt: 2000 }
  ])),
  AddChatDirectory: vi.fn(() => Promise.resolve({
    id: 'chatdir-3', path: 'C:\\new\\dir', displayName: 'dir', sortOrder: 2, createdAt: 3000
  })),
  UpdateChatDirectory: vi.fn(() => Promise.resolve()),
  RemoveChatDirectory: vi.fn(() => Promise.resolve()),
  ReorderChatDirectories: vi.fn(() => Promise.resolve()),
  ListChatSessions: vi.fn(() => Promise.resolve([
    // 后端按最近活跃降序返回：首个 = 最近更新会话
    { id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'C:\\projects\\app', createdAt: 2, updatedAt: 200 },
    { id: 'chatsession-old', directoryId: 'chatdir-1', title: '旧会话', cwd: 'C:\\projects\\app', createdAt: 1, updatedAt: 100 }
  ])),
  CreateChatSession: vi.fn(() => Promise.resolve({
    id: 'chatsession-new2', directoryId: 'chatdir-1', title: '新会话', cwd: 'C:\\projects\\app', createdAt: 3, updatedAt: 300
  })),
  GetChatSession: vi.fn((id) => Promise.resolve({
    id, directoryId: 'chatdir-1', title: '会话', cwd: 'C:\\projects\\app', createdAt: 1, updatedAt: 100,
    messages: [
      { role: 'user', content: '第一问', timestamp: 1, taskId: 't1' },
      { role: 'assistant', content: '第一答', timestamp: 2, taskId: 't1' }
    ]
  })),
  DeleteChatSession: vi.fn(() => Promise.resolve()),
  UpdateChatSessionTitle: vi.fn(() => Promise.resolve()),
  RunChat: vi.fn(() => Promise.resolve('chattask-1')),
  CancelChatTask: vi.fn(() => Promise.resolve(true)),
  ListChatActiveTasks: vi.fn(() => Promise.resolve([])),
  RespondChatApproval: vi.fn(() => Promise.resolve()),
  RespondChatSubagentQuestion: vi.fn(() => Promise.resolve()),
  GetChatTaskState: vi.fn(() => Promise.resolve(null)),
  ListChatTemplates: vi.fn(() => Promise.resolve([
    { id: 'tpl-dir', scope: 'directory', directoryId: 'chatdir-1', name: '目录模板', content: 'D' },
    { id: 'tpl-global', scope: 'global', directoryId: '', name: '全局模板', content: 'G' }
  ])),
  AddChatTemplate: vi.fn(() => Promise.resolve({
    id: 'tpl-new', scope: 'directory', directoryId: 'chatdir-1', name: 'n', content: 'c'
  })),
  UpdateChatTemplate: vi.fn(() => Promise.resolve()),
  RemoveChatTemplate: vi.fn(() => Promise.resolve()),
  GetChatSettings: vi.fn(() => Promise.resolve({ permissionMode: 'default', modelName: '', launcher: '' })),
  SaveChatSettings: vi.fn(() => Promise.resolve()),
  DiscoverChatClis: vi.fn(() => Promise.resolve([
    { name: 'claude', path: 'C:\\tools\\claude.cmd' }
  ]))
}))

vi.mock('../../../utils/debug', () => ({
  debug: { log: vi.fn(), error: vi.fn(), warn: vi.fn() }
}))

// 选中目录（chatdir-1）的标准前置：目录加载 + 选中 + 会话列表加载
async function setupWithDirectory() {
  const store = useAiChatStore()
  await store.loadChatDirectories()
  store.selectChatDirectory('chatdir-1')
  await store.loadChatSessions()
  return store
}

describe('aiChat store', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    // 每个 it 独立 pinia 实例，避免 store 状态跨用例污染
    setActivePinia(createPinia())
  })

  // ===== 目录域（PR2）=====

  it('loadChatDirectories 加载列表，返回 null 时降级空数组', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()
    expect(store.chatDirectories.length).toBe(2)
    expect(store.chatDirectories[0].displayName).toBe('项目管理')

    ListChatDirectories.mockResolvedValueOnce(null)
    await store.loadChatDirectories()
    expect(store.chatDirectories).toEqual([])
  })

  it('loadChatDirectories 加载失败静默降级不抛错', async () => {
    ListChatDirectories.mockRejectedValueOnce(new Error('boom'))
    const store = useAiChatStore()
    await expect(store.loadChatDirectories()).resolves.toBeUndefined()
    expect(store.chatDirectories).toEqual([])
  })

  it('选中项被移除后 loadChatDirectories 复位选中', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()
    store.selectChatDirectory('chatdir-2')
    expect(store.selectedChatDirectoryId).toBe('chatdir-2')

    // 列表重载后不再含 chatdir-2（模拟移除后的重载）
    ListChatDirectories.mockResolvedValueOnce([
      { id: 'chatdir-1', path: 'C:\\projects\\app', displayName: '项目管理', sortOrder: 0, createdAt: 1000 }
    ])
    await store.loadChatDirectories()
    expect(store.selectedChatDirectoryId).toBe('')
    expect(store.selectedChatDirectory).toBeNull()
  })

  it('addChatDirectory 调后端并触发重载，返回目录项', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()

    const item = await store.addChatDirectory('C:\\new\\dir', '')
    expect(AddChatDirectory).toHaveBeenCalledWith('C:\\new\\dir', '')
    expect(item.id).toBe('chatdir-3')
    // mock 无状态：重载返回基准 2 项，断言「初始加载 + add 后重载」共两次调用
    expect(ListChatDirectories).toHaveBeenCalledTimes(2)
    expect(store.chatDirectories.length).toBe(2)
  })

  it('addChatDirectory 后端报错时向上冒泡', async () => {
    AddChatDirectory.mockRejectedValueOnce({ message: '目录不存在: x' })
    const store = useAiChatStore()
    await expect(store.addChatDirectory('x', '')).rejects.toEqual({ message: '目录不存在: x' })
  })

  it('updateChatDirectory / removeChatDirectory / reorderChatDirectories 调后端并重载', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()

    await store.updateChatDirectory('chatdir-1', '新名')
    expect(UpdateChatDirectory).toHaveBeenCalledWith('chatdir-1', '新名')

    await store.removeChatDirectory('chatdir-1')
    expect(RemoveChatDirectory).toHaveBeenCalledWith('chatdir-1')

    await store.reorderChatDirectories(['chatdir-2', 'chatdir-1'])
    expect(ReorderChatDirectories).toHaveBeenCalledWith(['chatdir-2', 'chatdir-1'])
  })

  it('containsPath 规范化路径查重（分隔符与大小写不敏感）', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()

    expect(store.containsPath('C:\\projects\\app')).toBe(true)
    expect(store.containsPath('C:/PROJECTS/APP')).toBe(true)
    expect(store.containsPath('C:/other')).toBe(false)
    expect(store.containsPath('')).toBe(false)
  })

  it('selectChatDirectory 更新选中且 selectedChatDirectory 指向对应项', async () => {
    const store = useAiChatStore()
    await store.loadChatDirectories()

    store.selectChatDirectory('chatdir-2')
    expect(store.selectedChatDirectoryId).toBe('chatdir-2')
    expect(store.selectedChatDirectory.displayName).toBe('server')

    store.selectChatDirectory('chatdir-missing')
    expect(store.selectedChatDirectory).toBeNull()
  })

  // ===== 会话域（PR3）=====

  it('loadChatSessions 默认选中最近更新会话并加载其消息', async () => {
    const store = await setupWithDirectory()
    expect(ListChatSessions).toHaveBeenCalledWith('chatdir-1')
    expect(store.selectedChatSessionId).toBe('chatsession-new')
    expect(GetChatSession).toHaveBeenCalledWith('chatsession-new')
    expect(store.chatMessages.length).toBe(2)
    expect(store.chatMessages[0].content).toBe('第一问')
  })

  it('loadChatSessions 目录未选中时复位会话选中', async () => {
    const store = useAiChatStore()
    await store.loadChatSessions()
    expect(store.selectedChatSessionId).toBe('')
    expect(store.chatMessages).toEqual([])
    expect(ListChatSessions).not.toHaveBeenCalled()
  })

  it('loadChatSessions 列表为空时清空选中与消息', async () => {
    ListChatSessions.mockResolvedValueOnce([])
    const store = await setupWithDirectory()
    expect(store.selectedChatSessionId).toBe('')
    expect(store.chatSessions).toEqual([])
    expect(GetChatSession).not.toHaveBeenCalled()
  })

  it('loadChatSessions 加载失败静默降级为空列表', async () => {
    ListChatSessions.mockRejectedValueOnce(new Error('boom'))
    const store = await setupWithDirectory()
    expect(store.chatSessions).toEqual([])
  })

  it('loadChatSessions await 期间目录已切换时丢弃迟到响应', async () => {
    const store = await setupWithDirectory()
    const baseline = store.chatSessions.map(s => s.id)
    let resolveLate
    ListChatSessions.mockImplementationOnce(() => new Promise((r) => { resolveLate = r }))
    const pending = store.loadChatSessions()
    // await 期间快速切到另一目录，随后旧目录的空列表响应迟到
    store.selectChatDirectory('chatdir-2')
    resolveLate([])
    await pending
    // 迟到响应被丢弃：不覆盖新目录视图、不误选旧目录会话
    expect(store.chatSessions.map(s => s.id)).toEqual(baseline)
    expect(store.selectedChatSessionId).toBe('chatsession-new')
  })

  it('selectChatSession 切换会话并加载对应消息', async () => {
    const store = await setupWithDirectory()
    GetChatSession.mockClear()
    await store.selectChatSession('chatsession-old')
    expect(GetChatSession).toHaveBeenCalledWith('chatsession-old')
    expect(store.selectedChatSessionId).toBe('chatsession-old')
    expect(store.selectedChatSession.id).toBe('chatsession-old')
  })

  it('selectChatSession 加载失败静默降级（消息清空面板可用）', async () => {
    const store = await setupWithDirectory()
    GetChatSession.mockRejectedValueOnce({ code: 'E_CHAT_SESSION_NOT_FOUND', message: '会话不存在' })
    await store.selectChatSession('chatsession-missing')
    expect(store.selectedChatSessionId).toBe('chatsession-missing')
    expect(store.chatMessages).toEqual([])
  })

  it('selectChatSession 迟到响应不覆盖新选中会话的消息', async () => {
    const store = await setupWithDirectory()
    let resolveLate
    GetChatSession.mockImplementationOnce(
      (id) => new Promise((r) => {
        resolveLate = () => r({ id, title: '旧会话', messages: [{ role: 'user', content: '迟到旧消息', timestamp: 1 }] })
      })
    )
    const late = store.selectChatSession('chatsession-old')
    // 快速连切：新选中会话先完成加载
    await store.selectChatSession('chatsession-new')
    resolveLate()
    await late
    // 迟到的旧会话响应被丢弃：消息保持新选中会话内容
    expect(store.selectedChatSessionId).toBe('chatsession-new')
    expect(store.chatMessages[0].content).toBe('第一问')
  })

  it('createChatSession 以当前目录建会话并选中', async () => {
    const store = await setupWithDirectory()
    const sess = await store.createChatSession()
    expect(CreateChatSession).toHaveBeenCalledWith('chatdir-1', '', 'C:\\projects\\app')
    expect(sess.id).toBe('chatsession-new2')
    expect(store.selectedChatSessionId).toBe('chatsession-new2')
  })

  it('createChatSession 未选目录时报错', async () => {
    const store = useAiChatStore()
    await expect(store.createChatSession()).rejects.toThrow('未选择目录')
  })

  it('deleteChatSession 删除当前选中会话后回退到剩余最近会话', async () => {
    const store = await setupWithDirectory()
    expect(store.selectedChatSessionId).toBe('chatsession-new')

    // 删除后 mock 重载返回剩余 1 条（后端按 UpdatedAt 降序）
    DeleteChatSession.mockImplementationOnce(async () => {
      ListChatSessions.mockResolvedValueOnce([
        { id: 'chatsession-old', directoryId: 'chatdir-1', title: '旧会话', cwd: 'C:\\p', createdAt: 1, updatedAt: 100 }
      ])
    })
    await store.deleteChatSession('chatsession-new')
    expect(DeleteChatSession).toHaveBeenCalledWith('chatsession-new')
    expect(store.selectedChatSessionId).toBe('chatsession-old')
  })

  it('deleteChatSession 删除非选中会话不影响当前选中', async () => {
    const store = await setupWithDirectory()
    await store.deleteChatSession('chatsession-old')
    expect(store.selectedChatSessionId).toBe('chatsession-new')
  })

  it('renameChatSession 调后端并同步本地列表与选中元数据', async () => {
    const store = await setupWithDirectory()
    await store.renameChatSession('chatsession-new', '改名')
    expect(UpdateChatSessionTitle).toHaveBeenCalledWith('chatsession-new', '改名')
    expect(store.chatSessions.find(s => s.id === 'chatsession-new').title).toBe('改名')
    expect(store.selectedChatSession.title).toBe('改名')
  })

  // ===== 任务域（持续会话模型：多轮次注册表 + 排队注入）=====

  it('runChat 以当前配置发送并乐观登记轮次与 user 气泡', async () => {
    const store = await setupWithDirectory()
    await store.saveChatSettings('acceptEdits', 'opus', '')

    const taskId = await store.runChat('帮我看看这个项目')
    expect(RunChat).toHaveBeenCalledWith('chatsession-new', '帮我看看这个项目', 'acceptEdits', 'opus')
    expect(taskId).toBe('chattask-1')
    expect(store.chatInFlight).toBe(true)
    expect(store.chatTasks['chattask-1'].chatSessionId).toBe('chatsession-new')
    // 空闲路径：会话无在途轮次，乐观置 running（started 事件先于 resolve 被忽略）
    expect(store.chatTasks['chattask-1'].status).toBe('running')
    // 乐观 user 气泡追加（GetChatSession 基准 2 条 + 1 条乐观）
    expect(store.chatMessages.length).toBe(3)
    expect(store.chatMessages[2].role).toBe('user')
    expect(store.chatMessages[2].content).toBe('帮我看看这个项目')
  })

  it('runChat 运行中再发（插话）被接受且乐观置 queued', async () => {
    const store = await setupWithDirectory()
    await store.runChat('第一问')
    RunChat.mockResolvedValueOnce('chattask-2')

    const taskId2 = await store.runChat('插话内容')
    expect(taskId2).toBe('chattask-2')
    expect(store.chatInFlight).toBe(true)
    // 会话已有在途轮次：本条将排队（busy 路径 started 事件后到正常对号）
    expect(store.chatTasks['chattask-2'].status).toBe('queued')
    expect(store.currentSessionChatTasks.length).toBe(2)
  })

  it('runChat 首条消息且默认标题时自动生成会话标题', async () => {
    // 预置空消息会话（首条消息场景）
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '新会话', cwd: 'C:\\p',
      createdAt: 1, updatedAt: 100, messages: []
    })
    const store = await setupWithDirectory()
    await store.runChat('这是一个超过二十个字的需求请帮我生成会话标题吧朋友')
    await flushPromises()
    expect(UpdateChatSessionTitle).toHaveBeenCalledWith(
      'chatsession-new',
      '这是一个超过二十个字的需求请帮我生成会话'
    )
  })

  it('runChat 会话标题按 Unicode 码点截断（emoji 不截半产生非法半代理）', async () => {
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '新会话', cwd: 'C:\\p',
      createdAt: 1, updatedAt: 100, messages: []
    })
    const store = await setupWithDirectory()
    await store.runChat('😀'.repeat(25))
    await flushPromises()
    const calledTitle = UpdateChatSessionTitle.mock.calls[0][1]
    expect(Array.from(calledTitle).length).toBe(20)
    expect(calledTitle).toBe('😀'.repeat(20))
  })

  it('runChat 非首条消息或标题已改时不自动生成标题', async () => {
    const store = await setupWithDirectory()
    // GetChatSession 返回标题已非默认
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '已有标题', cwd: 'C:\\p',
      createdAt: 1, updatedAt: 100,
      messages: [{ role: 'user', content: '旧消息', timestamp: 1, taskId: 't0' }]
    })
    await store.selectChatSession('chatsession-new')
    await store.runChat('第二轮')
    await Promise.resolve()
    await Promise.resolve()
    expect(UpdateChatSessionTitle).not.toHaveBeenCalled()
  })

  it('runChat 未选会话时报错', async () => {
    const store = useAiChatStore()
    await expect(store.runChat('hi')).rejects.toThrow('未选择会话')
  })

  it('queued/started/output 先于 RunChat resolve 到达时被安全忽略，resolve 后为 running', async () => {
    const store = await setupWithDirectory()
    let resolveRun
    RunChat.mockImplementationOnce(() => new Promise((r) => { resolveRun = r }))
    const pending = store.runChat('hi')
    // 真实时序：后端先 emit 事件再返回 bound call，此时本地轮次尚未登记
    store.onChatTaskQueued({ taskId: 'chattask-1' })
    store.onChatTaskStarted({ taskId: 'chattask-1', chatSessionId: 'chatsession-new' })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '早到增量' })
    expect(store.chatInFlight).toBe(false)
    resolveRun('chattask-1')
    await pending
    // resolve 即 running，早到的增量不被误记
    expect(store.chatTasks['chattask-1'].status).toBe('running')
    expect(store.chatTasks['chattask-1'].reply).toBe('')
  })

  it('onChatTaskStarted / onChatTaskOutput 按 taskId 对号更新，queued 不回退运行态', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    // resolve 即 running；不匹配 taskId 的 started 不改状态
    expect(store.chatTasks['chattask-1'].status).toBe('running')
    store.onChatTaskStarted({ taskId: 'other' })
    expect(store.chatTasks['chattask-1'].status).toBe('running')

    // 已 running 时同任务 queued 事件不回退为排队态（F2 回归）
    store.onChatTaskQueued({ taskId: 'chattask-1' })
    expect(store.chatTasks['chattask-1'].status).toBe('running')

    // started 幂等
    store.onChatTaskStarted({ taskId: 'chattask-1' })
    expect(store.chatTasks['chattask-1'].status).toBe('running')

    store.onChatTaskOutput({ taskId: 'chattask-1', text: '你' })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '好' })
    store.onChatTaskOutput({ taskId: 'other', text: '忽略' })
    expect(store.chatTasks['chattask-1'].reply).toBe('你好')
  })

  it('onChatTaskOutput thinking 增量分流累积：进 thinking 不进 reply', async () => {
    const store = await setupWithDirectory()
    await store.runChat('难题')

    store.onChatTaskOutput({ taskId: 'chattask-1', text: '让我想想', thinking: true })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '再想想', thinking: true })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '正文增量' })

    expect(store.chatTasks['chattask-1'].thinking).toBe('让我想想再想想')
    expect(store.chatTasks['chattask-1'].reply).toBe('正文增量')
  })

  it('done 后任务摘除即丢弃 thinking（零持久化：重载消息不含思考）', async () => {
    const store = await setupWithDirectory()
    await store.runChat('难题')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '思考内容', thinking: true })
    expect(store.chatTasks['chattask-1'].thinking).toBe('思考内容')

    await store.handleChatTaskDone({
      taskId: 'chattask-1', chatSessionId: 'chatsession-new', reply: '全文回复'
    })
    // 任务对象已摘除：思考内容随对象整体丢弃
    expect(store.chatTasks['chattask-1']).toBeUndefined()
    // 重载的消息（mock 基准 2 条）不含任何思考字段
    for (const m of store.chatMessages) {
      expect(m.thinking).toBeUndefined()
    }
  })

  it('排队轮 started 推进后转 running（插话轮正常对号）', async () => {
    const store = await setupWithDirectory()
    await store.runChat('第一问')
    RunChat.mockResolvedValueOnce('chattask-2')
    await store.runChat('插话')
    expect(store.chatTasks['chattask-2'].status).toBe('queued')

    store.onChatTaskStarted({ taskId: 'chattask-2', chatSessionId: 'chatsession-new' })
    expect(store.chatTasks['chattask-2'].status).toBe('running')
  })

  it('handleChatTaskDone 定型：摘除轮次 + 重载当前会话消息 + 重载列表', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '回复' })
    GetChatSession.mockClear()

    const handled = await store.handleChatTaskDone({
      taskId: 'chattask-1', chatSessionId: 'chatsession-new', reply: '回复全文', exitCode: 0
    })
    expect(handled).toBe(true)
    expect(store.chatInFlight).toBe(false)
    expect(ListChatSessions).toHaveBeenCalled()
    // 当前会话消息经 GetChatSession 重载定型（乐观态被覆盖）
    expect(GetChatSession).toHaveBeenCalledWith('chatsession-new')
    expect(store.chatMessages[store.chatMessages.length - 1].role).toBe('assistant')
  })

  it('handleChatTaskDone 不匹配 taskId 返回 false 且不清任务态', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    const handled = await store.handleChatTaskDone({ taskId: 'other' })
    expect(handled).toBe(false)
    expect(store.chatInFlight).toBe(true)
  })

  it('cancelChatTask 取消当前会话全部在途轮次，等 done 事件收尾', async () => {
    const store = await setupWithDirectory()
    await store.runChat('第一问')
    RunChat.mockResolvedValueOnce('chattask-2')
    await store.runChat('插话')

    await store.cancelChatTask()
    expect(CancelChatTask).toHaveBeenCalledWith('chattask-1')
    expect(CancelChatTask).toHaveBeenCalledWith('chattask-2')
    // 终态经 done 事件收尾（轮次仍登记）
    expect(store.chatInFlight).toBe(true)

    await store.handleChatTaskDone({ taskId: 'chattask-1', canceled: true })
    await store.handleChatTaskDone({ taskId: 'chattask-2', canceled: true })
    expect(store.chatInFlight).toBe(false)
  })

  it('cancelChatTask 无在途轮次返回 false', async () => {
    const store = await setupWithDirectory()
    expect(await store.cancelChatTask()).toBe(false)
    expect(CancelChatTask).not.toHaveBeenCalled()
  })

  it('restoreChatTaskState 以 ListChatActiveTasks 重建轮次注册表', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    ListChatActiveTasks.mockResolvedValueOnce([
      { taskId: 'chattask-1', chatSessionId: 'chatsession-new', running: true, queued: false, reply: '服务端累积回复' },
      { taskId: 'chattask-9', chatSessionId: 'chatsession-other', running: false, queued: true, reply: '' }
    ])
    await store.restoreChatTaskState()
    expect(store.chatTasks['chattask-1'].status).toBe('running')
    expect(store.chatTasks['chattask-1'].reply).toBe('服务端累积回复')
    expect(store.chatTasks['chattask-9'].status).toBe('queued')
  })

  it('restoreChatTaskState 查无轮次首次标 unknown 不清态，再次查无才摘除并重载（断线恢复 + done 丢失收敛）', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '已收到的部分回复' })
    GetChatSession.mockClear()

    // 首次查无：保留占位而非直接摘除（断线不得把历史 running 当当前态）
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    expect(store.chatTasks['chattask-1'].workState).toBe('unknown')
    expect(store.chatTasks['chattask-1'].status).toBe('unknown')
    expect(store.chatTasks['chattask-1'].reply).toBe('已收到的部分回复')
    expect(store.chatInFlight).toBe(false)
    expect(GetChatSession).not.toHaveBeenCalled()

    // 再次查无：按终态摘除并重载会话，防幽灵任务永久滞留
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    expect(store.chatTasks['chattask-1']).toBeUndefined()
    expect(GetChatSession).toHaveBeenCalledWith('chatsession-new')
  })

  it('restoreChatTaskState 拉取失败静默保留本地态', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    ListChatActiveTasks.mockRejectedValueOnce(new Error('boom'))
    await store.restoreChatTaskState()
    expect(store.chatInFlight).toBe(true)
  })

  it('restoreChatTaskState 采纳后端 workState / sessionId / eventSeq（requires_action 保持运行态）', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    ListChatActiveTasks.mockResolvedValueOnce([{
      taskId: 'chattask-1', chatSessionId: 'chatsession-new', sessionId: 'child-1',
      workState: 'requires_action', running: true, queued: false, eventSeq: 4,
      reply: '等待授权前的回复'
    }])
    await store.restoreChatTaskState()
    const task = store.chatTasks['chattask-1']
    expect(task.workState).toBe('requires_action')
    expect(task.status).toBe('running')
    expect(task.sessionId).toBe('child-1')
    // 后端真实字段（ChatTaskState.sessionId / eventSeq）落地，不是测试专用注入
    expect(task.lastEventSeq).toBe(4)
    expect(task.reply).toBe('等待授权前的回复')
  })

  it('unknown 任务按 eventSeq 判别：补发帧忽略、真实增量推进，done 终态仍可清理', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '已落盘回复' })
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()

    // 无 eventSeq 的旧形态帧：回退守卫不推进 unknown（兼容旧后端）
    store.onChatTaskStarted({ taskId: 'chattask-1', workState: 'running' })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '补发增量' })
    let task = store.chatTasks['chattask-1']
    expect(task.workState).toBe('unknown')
    expect(task.reply).toBe('已落盘回复')

    // 真实增量带更高业务序号：不得因 unknown 占位被吞掉
    store.onChatTaskStarted({ taskId: 'chattask-1', workState: 'running', eventSeq: 5 })
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '真实增量', eventSeq: 6 })
    task = store.chatTasks['chattask-1']
    expect(task.workState).toBe('running')
    expect(task.reply).toBe('已落盘回复真实增量')
    expect(task.lastEventSeq).toBe(6)

    // 序号回到基准的历史补发帧仍忽略（<= lastEventSeq）
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '迟到的补发', eventSeq: 6 })
    expect(store.chatTasks['chattask-1'].reply).not.toContain('迟到的补发')

    // 终态帧放行：done 到达后摘除
    await store.handleChatTaskDone({ taskId: 'chattask-1', chatSessionId: 'chatsession-new' })
    expect(store.chatTasks['chattask-1']).toBeUndefined()
  })

  it('序号回退按新纪元接受：新进程从 0 开始不得把新帧全判为补发', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '高序号', eventSeq: 9 })
    expect(store.chatTasks['chattask-1'].lastEventSeq).toBe(9)
    // 后端新进程/新轮次重新计数：seq=2 低于基准，视为新纪元并接受
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '新纪元', eventSeq: 2 })
    const task = store.chatTasks['chattask-1']
    expect(task.reply).toContain('新纪元')
    expect(task.lastEventSeq).toBe(2)
  })

  it('同 requestId 事件按二维基准判别：== 忽略 / > 应用推进 / < 新纪元重置', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')

    // 首次出现 requestId：按新轮次接受并置基准
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-1', eventSeq: 3, text: '甲' })
    expect(store.chatTasks['chattask-1'].requestId).toBe('req-1')
    expect(store.chatTasks['chattask-1'].reply).toBe('甲')
    expect(store.requestEventSeqs['req-1']).toBe(3)

    // 同序号的补发帧忽略；更高序号应用并推进
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-1', eventSeq: 3, text: '补发' })
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-1', eventSeq: 5, text: '乙' })
    expect(store.chatTasks['chattask-1'].reply).toBe('甲乙')
    expect(store.requestEventSeqs['req-1']).toBe(5)

    // 同 requestId 序号回退：跨进程重放视为新纪元，不得整批误判为补发
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-1', eventSeq: 2, text: '丙' })
    expect(store.chatTasks['chattask-1'].reply).toBe('甲乙丙')
    expect(store.chatTasks['chattask-1'].lastEventSeq).toBe(2)
    expect(store.requestEventSeqs['req-1']).toBe(2)
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-1', eventSeq: 2, text: '重复' })
    expect(store.chatTasks['chattask-1'].reply).not.toContain('重复')
  })

  it('requestId 变化按新轮次接受，旧基准清理；无 requestId 旧帧仍走 task 回退路径', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')

    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-a', eventSeq: 7, text: 'A' })
    expect(store.requestEventSeqs['req-a']).toBe(7)
    // 不同 requestId：身份变化即新轮次，序号虽小仍接受，旧身份基准摘除
    store.onChatTaskOutput({ taskId: 'chattask-1', requestId: 'req-b', eventSeq: 2, text: 'B' })
    expect(store.chatTasks['chattask-1'].requestId).toBe('req-b')
    expect(store.chatTasks['chattask-1'].reply).toBe('AB')
    expect(store.requestEventSeqs['req-a']).toBeUndefined()
    expect(store.requestEventSeqs['req-b']).toBe(2)

    // 无 requestId 的旧形态帧回退到 task.lastEventSeq：回退=新纪元，同号=补发
    store.onChatTaskOutput({ taskId: 'chattask-1', eventSeq: 1, text: 'C' })
    expect(store.chatTasks['chattask-1'].reply).toBe('ABC')
    expect(store.chatTasks['chattask-1'].lastEventSeq).toBe(1)
    store.onChatTaskOutput({ taskId: 'chattask-1', eventSeq: 1, text: 'D' })
    expect(store.chatTasks['chattask-1'].reply).not.toContain('D')
  })

  it('restoreChatTaskState 播种 requestId 二维基准并按在途重建，父子 sessionId 采纳后端', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    ListChatActiveTasks.mockResolvedValueOnce([{
      taskId: 'chattask-1', chatSessionId: 'chatsession-new', sessionId: 'child-1',
      requestId: 'req-child', workState: 'running', running: true, queued: false, eventSeq: 4,
      reply: '子会话回复'
    }])
    await store.restoreChatTaskState()
    const restored = store.chatTasks['chattask-1']
    expect(restored.chatSessionId).toBe('chatsession-new')
    expect(restored.sessionId).toBe('child-1')
    expect(restored.requestId).toBe('req-child')
    expect(restored.lastEventSeq).toBe(4)
    expect(store.requestEventSeqs['req-child']).toBe(4)

    // 后端查无两轮后摘除：对应 requestId 的旧基准一并清理
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    expect(store.chatTasks['chattask-1']).toBeUndefined()
    expect(store.requestEventSeqs['req-child']).toBeUndefined()

    // 新轮次复用同一 requestId 时基准以后端为准（跨进程新纪元）
    ListChatActiveTasks.mockResolvedValueOnce([{
      taskId: 'chattask-2', chatSessionId: 'chatsession-new', sessionId: 'child-2',
      requestId: 'req-child', workState: 'running', running: true, queued: false, eventSeq: 1
    }])
    await store.restoreChatTaskState()
    expect(store.requestEventSeqs['req-child']).toBe(1)
  })

  it('委派子轮次首帧无本地登记时按 requestId 建新轮次，父/子 sessionId 维度正确', async () => {
    const store = await setupWithDirectory()
    store.onChatSubagent({ childSessionId: 'child-1', parentSessionId: 'chatsession-new' })
    store.onChatTaskQueued({
      taskId: 'child-task', chatSessionId: 'chatsession-new', sessionId: 'child-1',
      requestId: 'req-delegate', workState: 'waiting', eventSeq: 1
    })
    const task = store.chatTasks['child-task']
    expect(task).toBeTruthy()
    expect(task.chatSessionId).toBe('chatsession-new')
    expect(task.sessionId).toBe('child-1')
    expect(task.requestId).toBe('req-delegate')
    expect(task.status).toBe('queued')
    expect(task.lastEventSeq).toBe(1)

    store.onChatTaskOutput({
      taskId: 'child-task', chatSessionId: 'chatsession-new', sessionId: 'child-1',
      requestId: 'req-delegate', workState: 'running', eventSeq: 2, text: '子回复'
    })
    expect(store.chatTasks['child-task'].reply).toBe('子回复')
    expect(store.currentSessionChatTasks.some(t => t.taskId === 'child-task')).toBe(true)
    expect(store.subagentSessions['child-1']).toBe('chatsession-new')

    await store.handleChatTaskDone({ taskId: 'child-task', chatSessionId: 'chatsession-new' })
    expect(store.chatTasks['child-task']).toBeUndefined()
    expect(store.requestEventSeqs['req-delegate']).toBeUndefined()
  })

  it('真机事件序列复现：父轮 done 摘除后，子轮公告 + queued/started/output 全链登记且分桶前提成立', async () => {
    // DEF-2 排查复现（12-13-acp-p2-def-1-4 W2）：验收真机序列为「父轮执行中被停止
    // 取消 → 模型已发起委派 → 子轮事件到达后气泡不显示」。此处按后端真实发射顺序
    // （chat_delegation.go: announceSubagent → queued(seq=1) → started(seq=2) →
    // output(seq=3+)，载荷含 requestId + eventSeq）逐帧驱动，若本链在 jsdom 下
    // 成立而真机不成立，差异必在 Wails 通道/事件注册层而非 store 判别逻辑。
    const store = await setupWithDirectory()
    RunChat.mockResolvedValueOnce('parent-task')
    await store.runChat('父任务')
    expect(store.chatTasks['parent-task']).toBeTruthy()

    // 父轮被会话停止取消：done 摘除 + 重载定型（真实链含 loadChatSessions/GetChatSession 异步）
    await store.handleChatTaskDone({
      taskId: 'parent-task', chatSessionId: 'chatsession-new', sessionId: 'chatsession-new',
      workState: 'idle', stopReason: 'cancelled'
    })
    expect(store.chatTasks['parent-task']).toBeUndefined()

    // 子轮事件序列（与后端 map 载荷逐字段同形）
    store.onChatSubagent({
      taskId: '', chatSessionId: 'chatsession-new', sessionId: 'child-e2e',
      childSessionId: 'child-e2e', parentSessionId: 'chatsession-new',
      workState: 'running', requestId: 'req-e2e'
    })
    store.onChatTaskQueued({
      taskId: 'child-task-e2e', chatSessionId: 'chatsession-new', sessionId: 'child-e2e',
      requestId: 'req-e2e', workState: 'waiting', eventSeq: 1
    })
    const queued = store.chatTasks['child-task-e2e']
    expect(queued).toBeTruthy()
    expect(queued.status).toBe('queued')

    store.onChatTaskStarted({
      taskId: 'child-task-e2e', chatSessionId: 'chatsession-new', sessionId: 'child-e2e',
      requestId: 'req-e2e', workState: 'running', eventSeq: 2
    })
    store.onChatTaskOutput({
      taskId: 'child-task-e2e', chatSessionId: 'chatsession-new', sessionId: 'child-e2e',
      requestId: 'req-e2e', workState: 'running', eventSeq: 3, text: '子流式回复'
    })
    const child = store.chatTasks['child-task-e2e']
    expect(child.status).toBe('running')
    expect(child.reply).toBe('子流式回复')
    expect(store.subagentSessions['child-e2e']).toBe('chatsession-new')

    // displayMessages 分桶三前提逐一成立：在途列表命中（tasks.length 门）、
    // chatSessionId = 当前选中会话（过滤器命中）、sessionId ≠ 选中会话（进子分组）
    const inFlight = store.currentSessionChatTasks.find(t => t.taskId === 'child-task-e2e')
    expect(inFlight).toBeTruthy()
    expect(inFlight.chatSessionId).toBe(store.selectedChatSessionId)
    expect(inFlight.sessionId).not.toBe(store.selectedChatSessionId)

    // 子轮 done 定型：摘除 + requestId 基准清理（父会话视图经本地补挂保留子消息）
    await store.handleChatTaskDone({
      taskId: 'child-task-e2e', chatSessionId: 'chatsession-new', sessionId: 'child-e2e',
      requestId: 'req-e2e', workState: 'idle', stopReason: 'end_turn', reply: '子流式回复'
    })
    expect(store.chatTasks['child-task-e2e']).toBeUndefined()
    const appended = store.chatMessages.find(m => m.sessionId === 'child-e2e')
    expect(appended).toBeTruthy()
    expect(appended.content).toBe('子流式回复')
  })

  it('子轮次成本只进子卡片消息，父会话消息不带成本字段', async () => {
    const store = await setupWithDirectory()
    await store.selectChatSession('chatsession-new')
    store.onChatTaskQueued({
      taskId: 'child-cost-task', chatSessionId: 'chatsession-new', sessionId: 'child-cost',
      requestId: 'req-cost', workState: 'waiting', eventSeq: 1
    })

    await store.handleChatTaskDone({
      taskId: 'child-cost-task', chatSessionId: 'chatsession-new', sessionId: 'child-cost',
      requestId: 'req-cost', reply: '子回复', costUsd: 0.75
    })

    const child = store.chatMessages.find(m => m.sessionId === 'child-cost')
    expect(child).toBeTruthy()
    expect(child.costUsd).toBe(0.75)
    // 父轮次 done 也注入 0.75（先在途登记，否则 handleChatTaskDone 早退无法取证）：
    // 守卫必须按 sessionId 拒绝回填，父消息零成本字段。
    store.onChatTaskQueued({
      taskId: 'parent-cost-task', chatSessionId: 'chatsession-new', sessionId: 'chatsession-new',
      requestId: 'req-parent', workState: 'running', eventSeq: 1
    })
    // 父轮 done 必须真实走到定型分支（accepted=true）：若任务未登记导致早退，
    // 任何「父消息无成本」断言都恒真，属于空跑。放宽 sessionId 守卫后本断言
    // 仍为真，但下方两条会立即变红（父轮被错误追加一条带 0.75 的消息）。
    const accepted = await store.handleChatTaskDone({
      taskId: 'parent-cost-task', chatSessionId: 'chatsession-new', sessionId: 'chatsession-new',
      reply: '父回复', costUsd: 0.75
    })
    expect(accepted).toBe(true)
    expect(store.chatMessages.some(m => m.taskId === 'parent-cost-task')).toBe(false)
    expect(store.chatMessages.some(m => m.costUsd === 0.75)).toBe(false)
  })

  it('DEF-5 聚合判重：重载已带回子定型消息时跳过本地补挂，不产生重复子气泡', async () => {
    // 后端时序为「先落盘子回复再发 done」：done 触发的 selectChatSession 重载经
    // W5 读取面聚合必然带回刚落盘的子定型消息（taskId+sessionId 同源）。无判重时
    // 本地补挂与之重复，父会话视图出现两条内容相同的子气泡（切走切回才消除）。
    const store = await setupWithDirectory()
    await store.selectChatSession('chatsession-new')
    store.onChatTaskQueued({
      taskId: 'child-dup-task', chatSessionId: 'chatsession-new', sessionId: 'child-dup',
      requestId: 'req-dup', workState: 'waiting', eventSeq: 1
    })
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', title: '父会话', messages: [
        { role: 'assistant', content: '子定型回复', timestamp: 2000,
          taskId: 'child-dup-task', sessionId: 'child-dup' }
      ]
    })
    await store.handleChatTaskDone({
      taskId: 'child-dup-task', chatSessionId: 'chatsession-new', sessionId: 'child-dup',
      requestId: 'req-dup', reply: '子定型回复', costUsd: 0.5
    })
    // 判重命中：不重复追加，父会话视图仅一条该子会话气泡
    const dupMsgs = store.chatMessages.filter(m => m.sessionId === 'child-dup')
    expect(dupMsgs).toHaveLength(1)
    expect(dupMsgs[0].taskId).toBe('child-dup-task')

    // 重载未带回（如子消息文件读取降级）：判重不命中，本地补挂照常兜底
    store.onChatTaskQueued({
      taskId: 'child-fallback-task', chatSessionId: 'chatsession-new', sessionId: 'child-fb',
      requestId: 'req-fb', workState: 'waiting', eventSeq: 1
    })
    GetChatSession.mockResolvedValueOnce({ id: 'chatsession-new', title: '父会话', messages: [] })
    await store.handleChatTaskDone({
      taskId: 'child-fallback-task', chatSessionId: 'chatsession-new', sessionId: 'child-fb',
      requestId: 'req-fb', reply: '兜底回复'
    })
    expect(store.chatMessages.filter(m => m.sessionId === 'child-fb')).toHaveLength(1)
  })

  it('DEF-7 追加守卫：非选中会话的子轮 done 不挂进当前会话消息流', async () => {
    const store = await setupWithDirectory()
    await store.selectChatSession('chatsession-new')
    const before = store.chatMessages.length

    // 后台父会话（chatsession-old）的子轮 done：父会话非当前选中 → 追加直接丢弃
    //（不补挂、不污染当前视图；该会话的定型子消息由其自身载入时的读取面聚合带回）
    store.onChatTaskQueued({
      taskId: 'bg-child-task', chatSessionId: 'chatsession-old', sessionId: 'bg-child',
      requestId: 'req-bg', workState: 'waiting', eventSeq: 1
    })
    const accepted = await store.handleChatTaskDone({
      taskId: 'bg-child-task', chatSessionId: 'chatsession-old', sessionId: 'bg-child',
      requestId: 'req-bg', reply: '后台子回复', costUsd: 0.5
    })
    expect(accepted).toBe(true)
    expect(store.chatMessages.length).toBe(before)
    expect(store.chatMessages.some(m => m.sessionId === 'bg-child')).toBe(false)
    expect(store.chatMessages.some(m => m.taskId === 'bg-child-task')).toBe(false)

    // 当前选中会话照常补挂（守卫不误伤，与 DEF-5 判重链共存）
    store.onChatTaskQueued({
      taskId: 'cur-child-task', chatSessionId: 'chatsession-new', sessionId: 'cur-child',
      requestId: 'req-cur', workState: 'waiting', eventSeq: 1
    })
    GetChatSession.mockResolvedValueOnce({ id: 'chatsession-new', title: '父会话', messages: [] })
    await store.handleChatTaskDone({
      taskId: 'cur-child-task', chatSessionId: 'chatsession-new', sessionId: 'cur-child',
      requestId: 'req-cur', reply: '当前会话子回复'
    })
    const appended = store.chatMessages.filter(m => m.sessionId === 'cur-child')
    expect(appended).toHaveLength(1)
    expect(appended[0].content).toBe('当前会话子回复')
  })

  it('unknown 占位不算在途：新提交轮次置 running 而非 queued', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskOutput({ taskId: 'chattask-1', text: '部分回复' })
    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    expect(store.chatTasks['chattask-1'].workState).toBe('unknown')
    expect(store.chatInFlight).toBe(false)

    RunChat.mockResolvedValueOnce('chattask-2')
    await store.runChat('新消息')
    // 与 chatInFlight 同口径：unknown 不参与 sessionBusy 判定
    expect(store.chatTasks['chattask-2'].workState).toBe('running')
    expect(store.chatTasks['chattask-2'].status).toBe('running')
  })

  it('onChatSubagent 记录父子投影且忽略空载荷，恢复时丢弃历史公告', async () => {
    const store = await setupWithDirectory()
    store.onChatSubagent({})
    expect(Object.keys(store.subagentSessions)).toHaveLength(0)
    store.onChatSubagent({
      childSessionId: 'child-1', parentSessionId: 'chatsession-new',
      sessionId: 'child-1', chatSessionId: 'chatsession-new'
    })
    expect(store.subagentSessions['child-1']).toBe('chatsession-new')

    ListChatActiveTasks.mockResolvedValueOnce([])
    await store.restoreChatTaskState()
    expect(Object.keys(store.subagentSessions)).toHaveLength(0)
  })

  it('restoreChatTaskState 保留仍在途子会话投影，仅丢弃历史公告', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatSubagent({ childSessionId: 'child-active', parentSessionId: 'chatsession-new' })
    store.onChatSubagent({ childSessionId: 'child-history', parentSessionId: 'chatsession-new' })
    // WS resume 补发的公告先填映射，随后切回面板恢复：在途子会话不得丢归属
    ListChatActiveTasks.mockResolvedValueOnce([{
      taskId: 'child-task', chatSessionId: 'chatsession-new', sessionId: 'child-active',
      workState: 'running', running: true, queued: false, eventSeq: 1, reply: ''
    }])
    await store.restoreChatTaskState()
    expect(store.subagentSessions['child-active']).toBe('chatsession-new')
    expect(store.subagentSessions['child-history']).toBeUndefined()
  })

  it('事件载荷 sessionId / workState 写入任务对象，运行时归属清晰', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    store.onChatTaskStarted({ taskId: 'chattask-1', sessionId: 'child-1', workState: 'running' })
    store.onChatTaskOutput({ taskId: 'chattask-1', sessionId: 'child-1', workState: 'running', text: '增量' })
    expect(store.chatTasks['chattask-1'].sessionId).toBe('child-1')
    expect(store.chatTasks['chattask-1'].workState).toBe('running')
    expect(store.chatTasks['chattask-1'].reply).toBe('增量')
  })

  it('claude 候选 capabilities.subagents=true，旧候选缺字段仍降级全 false', async () => {
    const store = await setupWithDirectory()
    // P1 后端真实形态：DiscoverChatClis 返回 claude 时附 capabilities，subagents 已置 true
    DiscoverChatClis.mockResolvedValueOnce([
      { name: 'claude', path: 'C:\\tools\\claude.cmd', capabilities: { subagents: true, cancel: true, resume: true } }
    ])
    await store.loadChatCliCandidates()
    expect(store.chatCliCandidates).toHaveLength(1)
    expect(store.chatCliCandidates[0].capabilities.subagents).toBe(true)
    expect(store.chatCliCandidates[0].capabilities.cancel).toBe(true)
    expect(store.chatCliCandidates[0].capabilities.resume).toBe(true)

    // 旧候选对象缺 capabilities 不报错，前端可选链读取降级全 false
    DiscoverChatClis.mockResolvedValueOnce([{ name: 'claude', path: 'C:\\tools\\claude.cmd' }])
    await store.loadChatCliCandidates()
    const legacy = store.chatCliCandidates[0]
    expect(legacy.capabilities).toBeUndefined()
    expect(legacy.capabilities?.subagents ?? false).toBe(false)
    // 正向消费口径：只有显式 true 才算已接入能力，字段缺省不构成任何能力
    const hasCapability = (candidate, key) => candidate?.capabilities?.[key] === true
    expect(hasCapability(legacy, 'subagents')).toBe(false)
    expect(hasCapability(legacy, 'cancel')).toBe(false)
    expect(hasCapability(legacy, 'resume')).toBe(false)
  })

  it('未知 CLI 候选与空能力对象均按全 false 降级，不推断或补值', async () => {
    const store = await setupWithDirectory()
    DiscoverChatClis.mockResolvedValueOnce([
      { name: 'ccr', path: 'C:\\tools\\ccr.cmd' },
      { name: 'unknown-cli', path: 'C:\\tools\\unknown.cmd', capabilities: {} }
    ])
    await store.loadChatCliCandidates()
    const hasCapability = (candidate, key) => candidate?.capabilities?.[key] === true
    for (const candidate of store.chatCliCandidates) {
      expect(hasCapability(candidate, 'subagents')).toBe(false)
      expect(hasCapability(candidate, 'cancel')).toBe(false)
      expect(hasCapability(candidate, 'resume')).toBe(false)
    }
    expect(store.chatCliCandidates[0].capabilities).toBeUndefined()
    expect(store.chatCliCandidates[1].capabilities).toEqual({})
  })

  it('多会话并行：后台会话轮次事件不串入当前会话视图', async () => {
    const store = await setupWithDirectory()
    await store.runChat('当前会话问题')

    // 模拟后台会话（chatsession-old）的在途轮次经恢复链路登记
    ListChatActiveTasks.mockResolvedValueOnce([
      { taskId: 'chattask-1', chatSessionId: 'chatsession-new', running: true, queued: false, reply: '当前回复' },
      { taskId: 'chattask-bg', chatSessionId: 'chatsession-old', running: true, queued: false, reply: '后台回复' }
    ])
    await store.restoreChatTaskState()
    // 当前会话视图只含本会话轮次（后台轮次不入流式气泡）
    expect(store.currentSessionChatTasks.length).toBe(1)
    expect(store.currentSessionChatTasks[0].taskId).toBe('chattask-1')

    // 后台会话流式输出只更新其注册表条目（taskId 对号）
    store.onChatTaskOutput({ taskId: 'chattask-bg', text: '后台增量' })
    expect(store.chatTasks['chattask-bg'].reply).toBe('后台回复后台增量')
    expect(store.chatTasks['chattask-1'].reply).toBe('当前回复')

    // 后台会话 done：重载列表但不动当前会话消息视图
    GetChatSession.mockClear()
    await store.handleChatTaskDone({ taskId: 'chattask-bg', chatSessionId: 'chatsession-old' })
    expect(GetChatSession).not.toHaveBeenCalled()
    expect(store.chatTasks['chattask-bg']).toBeUndefined()
    expect(store.chatTasks['chattask-1']).toBeDefined()
  })

  it('deleteChatSession 删除前取消该会话全部在途轮次（防孤儿消息复活）', async () => {
    const store = await setupWithDirectory()
    await store.runChat('hi')
    await store.deleteChatSession('chatsession-new')
    expect(CancelChatTask).toHaveBeenCalledWith('chattask-1')
    expect(DeleteChatSession).toHaveBeenCalledWith('chatsession-new')
  })

  // ===== 模板域（PR3）=====

  it('loadChatTemplates 按选中目录加载合并列表', async () => {
    const store = await setupWithDirectory()
    await store.loadChatTemplates()
    expect(ListChatTemplates).toHaveBeenCalledWith('chatdir-1')
    expect(store.chatTemplates.length).toBe(2)
  })

  it('chatTemplateGroups 按 scope 分组（目录域在前）', async () => {
    const store = await setupWithDirectory()
    await store.loadChatTemplates()
    expect(store.chatTemplateGroups.directory.map(t => t.id)).toEqual(['tpl-dir'])
    expect(store.chatTemplateGroups.global.map(t => t.id)).toEqual(['tpl-global'])
  })

  it('addChatTemplate 调后端并重载列表', async () => {
    const store = await setupWithDirectory()
    await store.addChatTemplate('directory', 'chatdir-1', 'n', 'c')
    expect(AddChatTemplate).toHaveBeenCalledWith('directory', 'chatdir-1', 'n', 'c')
    expect(ListChatTemplates).toHaveBeenCalled()
  })

  it('updateChatTemplate / removeChatTemplate 调后端并重载', async () => {
    const store = await setupWithDirectory()
    await store.updateChatTemplate('tpl-dir', '新名', '新内容')
    expect(UpdateChatTemplate).toHaveBeenCalledWith('tpl-dir', '新名', '新内容')

    await store.removeChatTemplate('tpl-dir')
    expect(RemoveChatTemplate).toHaveBeenCalledWith('tpl-dir')
  })

  it('loadChatTemplates 加载失败静默降级空列表', async () => {
    ListChatTemplates.mockRejectedValueOnce(new Error('boom'))
    const store = await setupWithDirectory()
    await store.loadChatTemplates()
    expect(store.chatTemplates).toEqual([])
  })

  // ===== 配置域（PR3）=====

  it('loadChatSettings 读取后端配置（含 launcher）', async () => {
    const store = useAiChatStore()
    await store.loadChatSettings()
    expect(store.chatSettings).toEqual({ permissionMode: 'default', modelName: '', launcher: '' })

    GetChatSettings.mockResolvedValueOnce({ permissionMode: 'plan', modelName: 'opus', launcher: 'C:\\tools\\mycli.cmd' })
    await store.loadChatSettings()
    expect(store.chatSettings).toEqual({ permissionMode: 'plan', modelName: 'opus', launcher: 'C:\\tools\\mycli.cmd' })
  })

  it('loadChatSettings 加载失败保留本地默认', async () => {
    GetChatSettings.mockRejectedValueOnce(new Error('boom'))
    const store = useAiChatStore()
    await store.loadChatSettings()
    expect(store.chatSettings).toEqual({ permissionMode: 'default', modelName: '', launcher: '' })
  })

  it('saveChatSettings 乐观更新本地并持久化（launcher 随三参保存）', async () => {
    const store = useAiChatStore()
    await store.saveChatSettings('bypassPermissions', 'sonnet', 'C:\\tools\\mycli.cmd')
    expect(store.chatSettings).toEqual({ permissionMode: 'bypassPermissions', modelName: 'sonnet', launcher: 'C:\\tools\\mycli.cmd' })
    expect(SaveChatSettings).toHaveBeenCalledWith('bypassPermissions', 'sonnet', 'C:\\tools\\mycli.cmd')
  })

  it('saveChatSettings 后端报错向上冒泡（本地保留乐观态）', async () => {
    SaveChatSettings.mockRejectedValueOnce({ message: '权限模式无效: x' })
    const store = useAiChatStore()
    await expect(store.saveChatSettings('bad', '', '')).rejects.toEqual({ message: '权限模式无效: x' })
    expect(store.chatSettings.permissionMode).toBe('bad')
  })

  it('loadChatCliCandidates 加载 PATH 扫描候选', async () => {
    const store = useAiChatStore()
    await store.loadChatCliCandidates()
    expect(store.chatCliCandidates.length).toBe(1)
    expect(store.chatCliCandidates[0]).toEqual({ name: 'claude', path: 'C:\\tools\\claude.cmd' })

    DiscoverChatClis.mockResolvedValueOnce(null)
    await store.loadChatCliCandidates()
    expect(store.chatCliCandidates).toEqual([])
  })

  it('loadChatCliCandidates 失败静默降级空列表', async () => {
    DiscoverChatClis.mockRejectedValueOnce(new Error('boom'))
    const store = useAiChatStore()
    await store.loadChatCliCandidates()
    expect(store.chatCliCandidates).toEqual([])
  })

  it('loadClaudeDefaultModel 加载 claude 设置解析的默认模型', async () => {
    const store = useAiChatStore()
    GetClaudeDefaultModel.mockResolvedValueOnce('glm-5.3-flash')
    await store.loadClaudeDefaultModel()
    expect(store.claudeDefaultModel).toBe('glm-5.3-flash')

    GetClaudeDefaultModel.mockResolvedValueOnce('')
    await store.loadClaudeDefaultModel()
    expect(store.claudeDefaultModel).toBe('')
  })

  it('loadClaudeDefaultModel 失败静默降级空串', async () => {
    GetClaudeDefaultModel.mockRejectedValueOnce(new Error('boom'))
    const store = useAiChatStore()
    await store.loadClaudeDefaultModel()
    expect(store.claudeDefaultModel).toBe('')
  })
})

// ===== 选择题卡片域 =====
// chat-question 已答标记：提交后置灰防重复作答；key 按会话+任务隔离；
// 仅内存态（应用重启恢复为未答，PRD B8 决策不落盘）
describe('aiChatStore 选择题卡片域', () => {
  it('默认未答；markChatQuestionAnswered 后同会话同任务判已答', () => {
    const store = useAiChatStore()
    expect(store.isChatQuestionAnswered('s1', 't1')).toBe(false)
    store.markChatQuestionAnswered('s1', 't1')
    expect(store.isChatQuestionAnswered('s1', 't1')).toBe(true)
  })

  it('已答标记按会话/任务隔离：他任务、他会话不受影响', () => {
    const store = useAiChatStore()
    store.markChatQuestionAnswered('s1', 't1')
    expect(store.isChatQuestionAnswered('s1', 't2')).toBe(false)
    expect(store.isChatQuestionAnswered('s2', 't1')).toBe(false)
  })

  it('空 sessionId/taskId 入参与查询均安全（历史消息 taskId 可能缺失）', () => {
    const store = useAiChatStore()
    store.markChatQuestionAnswered('', 't1')
    store.markChatQuestionAnswered('s1', '')
    expect(store.isChatQuestionAnswered('', 't1')).toBe(false)
    expect(store.isChatQuestionAnswered('s1', '')).toBe(false)
    expect(store.isChatQuestionAnswered(undefined, undefined)).toBe(false)
  })

  it('子会话已答 key 扩为 child:task:request；普通父提问兼容旧形态', () => {
    const store = useAiChatStore()
    store.markChatQuestionAnswered('child-1', 't1', 'req-1')
    expect(store.isChatQuestionAnswered('child-1', 't1', 'req-1')).toBe(true)
    expect(store.isChatQuestionAnswered('child-1', 't1')).toBe(false)
    expect(store.isChatQuestionAnswered('child-1', 't1', 'req-2')).toBe(false)
    expect(store.isChatQuestionAnswered('parent-1', 't1', 'req-1')).toBe(false)
    // 父会话旧形态仍按 session:task 命中
    store.markChatQuestionAnswered('parent-1', 't2')
    expect(store.isChatQuestionAnswered('parent-1', 't2')).toBe(true)
  })

  it('respondChatSubagentQuestion 按子会话路由应答，成功后标记已答、错误向上冒泡', async () => {
    const store = useAiChatStore()
    RespondChatSubagentQuestion.mockResolvedValueOnce(undefined)
    await store.respondChatSubagentQuestion('child-1', 't1', 'req-1', '1. 选环境：测试')
    expect(RespondChatSubagentQuestion).toHaveBeenCalledWith(
      'child-1', 'req-1', 't1', '1. 选环境：测试'
    )
    expect(store.isChatQuestionAnswered('child-1', 't1', 'req-1')).toBe(true)

    RespondChatSubagentQuestion.mockRejectedValueOnce(new Error('已失效'))
    await expect(store.respondChatSubagentQuestion('child-1', 't2', 'req-2', '答案'))
      .rejects.toThrow('已失效')
    expect(store.isChatQuestionAnswered('child-1', 't2', 'req-2')).toBe(false)
  })

  it('子轮次 done 把提问卡片回填父会话消息流（带来源/requestId，纯内存）', async () => {
    const store = await setupWithDirectory()
    await store.selectChatSession('chatsession-new')
    const baseCount = store.chatMessages.length
    store.chatTasks = {
      'task-child': {
        taskId: 'task-child', chatSessionId: 'chatsession-new', sessionId: 'child-1',
        status: 'running', workState: 'running'
      }
    }
    await store.handleChatTaskDone({
      taskId: 'task-child', chatSessionId: 'chatsession-new', sessionId: 'child-1',
      requestId: 'req-child', reply: '```chat-question\n{"questions":[]}\n```'
    })
    expect(store.chatMessages.length).toBe(baseCount + 1)
    const msg = store.chatMessages.at(-1)
    expect(msg.sessionId).toBe('child-1')
    expect(msg.requestId).toBe('req-child')
    expect(msg.taskId).toBe('task-child')
    expect(msg.content).toContain('chat-question')
  })
})

// ===== 子会话定型消息读取面聚合（DEF-5）=====
// 后端 GetChatSession 聚合子会话定型消息并填 sessionId 来源标记；store 原样入
// chatMessages，AiChatPanel 来源标签逻辑按 `msg.sessionId !== selectedChatSessionId`
// 消费。旧形态消息（无 sessionId 键）不受影响。
describe('aiChat store 子会话定型消息读取面聚合（DEF-5）', () => {
  it('带 sessionId 的子定型消息入 store.chatMessages 且命中来源标签判定，旧形态消息不受影响', async () => {
    const store = await setupWithDirectory()
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '会话', cwd: 'C:\\projects\\app',
      createdAt: 1, updatedAt: 100,
      messages: [
        { role: 'user', content: '父问', timestamp: 1, taskId: 't1' },
        { role: 'assistant', content: '子答（完成序平铺）', timestamp: 2, taskId: 't2', sessionId: 'chatsession-delegate-child' },
        { role: 'assistant', content: '旧形态答', timestamp: 3, taskId: 't3' }
      ]
    })
    await store.selectChatSession('chatsession-new')

    expect(store.chatMessages).toHaveLength(3)
    const tagged = store.chatMessages.filter(
      m => m.sessionId && m.sessionId !== store.selectedChatSessionId
    )
    expect(tagged).toHaveLength(1)
    expect(tagged[0].content).toBe('子答（完成序平铺）')
    expect(tagged[0].sessionId).toBe('chatsession-delegate-child')
    // 旧形态消息无 sessionId 键，不入来源标签桶
    expect(store.chatMessages[2].sessionId).toBeUndefined()
  })
})
