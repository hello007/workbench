import { ref, computed } from 'vue'
import { acceptHMRUpdate, defineStore } from 'pinia'
import {
  AddChatDirectory,
  ListChatDirectories,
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
  GetClaudeDefaultModel,
  GetDiscoveredSkills,
  RefreshDiscoveredSkills
} from '../../wailsjs/go/main/App'
import { normalizePath } from '../utils/pathMatch'
import { CLAUDE_BUILTIN_COMMANDS } from '../constants/claudeCommands'
import { debug } from '../utils/debug'

/**
 * AI 对话 store
 *
 * 管理 AI 对话工作台（ActivityBar「AI 对话」面板）全域状态：
 * - 目录域：侧栏常用目录列表 + 当前选中目录（PR2）
 * - 会话域：当前目录会话列表 + 选中会话消息（PR3）
 * - 任务域：在途对话任务态（queued/running + 流式回复累积），chat-task:* 事件驱动（PR3）
 * - 模板域：输入框模板（目录 + 全局合并，scope 标记）（PR3）
 * - 已装 skill 域：输入框 / 斜杠补全数据源（懒加载 + 会话 cwd 过滤）
 * - 配置域：权限模式 + 模型（持久化记忆）（PR3）
 *
 * 错误约定：load 静默降级（debug 日志 + 保留空列表，面板仍可用）；
 * 增删改 action 错误向上冒泡，由调用方（右键菜单 / AiChatPanel）handleError 分流提示。
 */
export const useAiChatStore = defineStore('aiChat', () => {
  // ===== 目录域（PR2）=====
  // 侧栏常用目录列表（后端按 SortOrder 升序返回，形状对齐 model.ChatDirectory）
  const chatDirectories = ref([])
  // 当前选中目录项 id：驱动侧栏高亮，右侧对话区消费
  const selectedChatDirectoryId = ref('')

  // 当前选中目录项对象（未选中或已被移除时为 null）
  const selectedChatDirectory = computed(() =>
    chatDirectories.value.find(d => d.id === selectedChatDirectoryId.value) || null
  )

  /**
   * 加载常用目录列表。
   * 选中项若已不在列表中（被移除/后端清空）则复位选中，避免悬空高亮。
   */
  async function loadChatDirectories() {
    try {
      chatDirectories.value = (await ListChatDirectories()) || []
      if (selectedChatDirectoryId.value &&
          !chatDirectories.value.some(d => d.id === selectedChatDirectoryId.value)) {
        selectedChatDirectoryId.value = ''
      }
    } catch (error) {
      debug.log('加载 AI 对话目录失败:', error)
    }
  }

  /**
   * 添加常用目录（displayName 为空时后端取目录名；重复路径后端幂等返回既有项）。
   * 成功后重载列表。错误向上冒泡由调用方提示。
   * @returns {Promise<object|null>} 后端返回的目录项
   */
  async function addChatDirectory(path, displayName = '') {
    const item = await AddChatDirectory(path, displayName)
    await loadChatDirectories()
    return item
  }

  /** 修改目录项显示名（成功后重载列表）。错误向上冒泡。 */
  async function updateChatDirectory(id, displayName) {
    await UpdateChatDirectory(id, displayName)
    await loadChatDirectories()
  }

  /** 移除目录项（仅移出侧栏，不影响该目录的会话与消息）。错误向上冒泡。 */
  async function removeChatDirectory(id) {
    await RemoveChatDirectory(id)
    await loadChatDirectories()
  }

  /** 按 ids 顺序持久化拖拽重排（成功后重载列表）。错误向上冒泡。 */
  async function reorderChatDirectories(ids) {
    await ReorderChatDirectories(ids)
    await loadChatDirectories()
  }

  /**
   * 列表中是否已含该路径（右键添加前的就地查重）。
   * 规范化比较（\ -> / + 小写），与后端 filepath.Abs 去重键对齐；
   * 后端同路径幂等返回既有项，此处前置拦截给出可读提示。
   */
  function containsPath(path) {
    const norm = normalizePath(path)
    return chatDirectories.value.some(d => normalizePath(d.path) === norm)
  }

  /** 选中目录项（侧栏点击）。会话/消息/模板加载由组件 watch selectedChatDirectoryId 驱动。 */
  function selectChatDirectory(id) {
    selectedChatDirectoryId.value = id
  }

  // ===== 会话域（PR3）=====
  // 当前目录的会话列表（后端按最近活跃降序返回，形状对齐 model.ChatSession，不含消息）
  const chatSessions = ref([])
  // 当前选中会话 id
  const selectedChatSessionId = ref('')
  // 当前选中会话的元数据（不含消息；消息单独存 chatMessages）
  const selectedChatSession = ref(null)
  // 当前选中会话的消息数组（GetChatSession 加载，发送/完成时乐观更新 + 重载定型）
  const chatMessages = ref([])

  // 默认会话标题：与后端 CreateChatSession 空标题默认值一致。
  // 标题自动生成依据：标题仍为本默认值时，首条用户消息发送成功后以前 20 字覆盖。
  const CHAT_DEFAULT_SESSION_TITLE = '新会话'

  /**
   * 加载当前目录的会话列表，并默认选中最近更新的会话（列表已降序，取首个）。
   * 目录未选中或加载为空时复位会话选中并清空消息。
   */
  async function loadChatSessions() {
    const dirId = selectedChatDirectoryId.value
    if (!dirId) {
      chatSessions.value = []
      resetChatSessionSelection()
      return
    }
    let sessions
    try {
      sessions = (await ListChatSessions(dirId)) || []
    } catch (error) {
      debug.log('加载 AI 对话会话列表失败:', error)
      sessions = []
    }
    // await 期间目录可能已被切换（快速连点 A→B）：丢弃迟到响应，
    // 防旧目录的会话列表覆盖新目录视图并误选旧目录会话
    if (selectedChatDirectoryId.value !== dirId) return
    chatSessions.value = sessions
    // 选中失效（切目录/被删）或尚无选中时默认取最近更新会话
    const stillExists = chatSessions.value.some(s => s.id === selectedChatSessionId.value)
    if (!stillExists) {
      const latest = chatSessions.value[0] || null
      if (latest) {
        await selectChatSession(latest.id)
      } else {
        resetChatSessionSelection()
      }
    }
  }

  /** 复位会话选中与消息（目录切换到空态/会话全删时）。 */
  function resetChatSessionSelection() {
    selectedChatSessionId.value = ''
    selectedChatSession.value = null
    chatMessages.value = []
  }

  /**
   * 切换选中会话并加载其消息。失败静默降级（消息置空，面板仍可用）。
   * @param {string} id 会话 id
   */
  async function selectChatSession(id) {
    selectedChatSessionId.value = id
    if (!id) {
      resetChatSessionSelection()
      return
    }
    try {
      const sess = await GetChatSession(id)
      // await 期间选中可能已切走（快速连切）：丢弃迟到响应，防旧会话消息覆盖新选中会话
      if (selectedChatSessionId.value !== id) return
      selectedChatSession.value = sess
      chatMessages.value = (sess && sess.messages) || []
    } catch (error) {
      if (selectedChatSessionId.value !== id) return
      debug.log('加载 AI 对话会话失败:', error)
      selectedChatSession.value = null
      chatMessages.value = []
    }
  }

  /**
   * 在当前目录新建会话并选中（空标题由后端默认「新会话」，cwd 取目录项路径）。
   * @returns {Promise<object>} 新建的会话对象
   */
  async function createChatSession() {
    const dir = selectedChatDirectory.value
    if (!dir) throw new Error('未选择目录')
    const sess = await CreateChatSession(dir.id, '', dir.path)
    await loadChatSessions()
    await selectChatSession(sess.id)
    return sess
  }

  /**
   * 删除会话。删的是当前选中会话时切换到剩余最近会话（无则清空）。
   * 删除前取消该会话全部在途轮次（防删除后常驻进程继续写孤儿消息文件）。
   * @param {string} id 会话 id
   */
  async function deleteChatSession(id) {
    for (const t of Object.values(chatTasks.value)) {
      if (t.chatSessionId === id) {
        CancelChatTask(t.taskId).catch((error) => {
          debug.log('删除前取消在途轮次失败:', error)
        })
      }
    }
    await DeleteChatSession(id)
    if (selectedChatSessionId.value === id) {
      selectedChatSessionId.value = ''
    }
    await loadChatSessions()
  }

  /** 修改会话标题（成功后同步本地列表项与选中元数据，避免整表重载）。 */
  async function renameChatSession(id, title) {
    await UpdateChatSessionTitle(id, title)
    const item = chatSessions.value.find(s => s.id === id)
    if (item) item.title = title
    if (selectedChatSession.value && selectedChatSession.value.id === id) {
      selectedChatSession.value.title = title
    }
  }

  // ===== 任务域 =====
  // 在途对话轮次注册表：taskId → { taskId, chatSessionId, status: 'queued'|'running', reply, thinking, prompt }。
  // 持续会话进程模型：同会话可有多条在途轮次（运行中插话 = 排队注入，前序轮
  // result 后依序执行），事件与轮次按 taskId 对号；终态（done）从表摘除。
  // thinking 为模型思考流式累积（仅流式展示，不进 reply；done 摘除即丢弃，零持久化）。
  const chatTasks = ref({})

  // 子会话运行时投影（childSessionId → parentSessionId）：仅由 chat-task:subagent
  // 公告填充，纯内存态（不落盘、不新增 App 查询方法）。P0 无真实委派来源，
  // 供事件消费方识别归属；面板切走再切回不重建历史公告（ACP 恢复丢弃规则）。
  const subagentSessions = ref({})

  // 委派 requestId → 已消费事件序号基准（P1 二维判别）：与 task.lastEventSeq
  // 并行存在——无 requestId 的旧形态事件继续走 task 上的序号回退路径。
  const requestEventSeqs = ref({})

  /** 记录某个 requestId 的事件基准（替换式写入，避免原地改动绕过响应式）。 */
  function rememberRequestEventSeq(requestId, seq) {
    if (!requestId) return
    requestEventSeqs.value = { ...requestEventSeqs.value, [requestId]: seq }
  }

  /** 摘除某个 requestId 的基准（轮次终态或跨进程重放换身份时）。 */
  function forgetRequestEventSeq(requestId) {
    if (!requestId || !(requestId in requestEventSeqs.value)) return
    const next = { ...requestEventSeqs.value }
    delete next[requestId]
    requestEventSeqs.value = next
  }

  /** 当前选中会话的在途轮次列表（插入序 = 提交先后）。 */
  const currentSessionChatTasks = computed(() =>
    Object.values(chatTasks.value).filter(t => t.chatSessionId === selectedChatSessionId.value)
  )

  /** 当前会话是否有活跃轮次（停止按钮与状态条展示依据；unknown 占位不算在途）。 */
  const chatInFlight = computed(() => currentSessionChatTasks.value.some(t => t.workState !== 'unknown'))

  /**
   * 发送一轮对话：RunChat 自由 prompt（权限模式/模型取当前配置）。
   * 运行中再发即排队注入（后端不再拒绝）。成功后登记轮次 + 追加本地 user 气泡；
   * 首条消息自动生成会话标题。
   * 乐观态判定：会话已有在途轮次时本条将排队（置 queued），否则置 running——
   * 空闲路径下 started 事件先于 RunChat resolve 发出（本地任务尚未登记被忽略），
   * busy 路径下 started 事件在轮次推进时到达（正常对号）。
   * @param {string} prompt 用户输入
   * @returns {Promise<string>} 任务 id
   */
  async function runChat(prompt) {
    const sessionId = selectedChatSessionId.value
    if (!sessionId) throw new Error('未选择会话')
    const isFirstTurn = !chatMessages.value.some(m => m.role === 'user')
    const settings = chatSettings.value
    const taskId = await RunChat(sessionId, prompt, settings.permissionMode, settings.modelName)
    // 与 chatInFlight 同口径：unknown 是断线恢复占位（非真实在途），不得据其
    // 把新提交的轮次误标为排队——否则停止按钮未显示却显示「排队等待中…」。
    const sessionBusy = Object.values(chatTasks.value).some(
      t => t.chatSessionId === sessionId && t.workState !== 'unknown'
    )
    chatTasks.value = {
      ...chatTasks.value,
      [taskId]: {
        taskId,
        chatSessionId: sessionId,
        sessionId,
        status: sessionBusy ? 'queued' : 'running',
        workState: sessionBusy ? 'waiting' : 'running',
        // 事件出口 per-task 业务序号基准：0 = 尚未消费任何事件（乐观登记）
        lastEventSeq: 0,
        // 普通 RunChat 轮次无委派 requestId；首帧带 requestId 时由二维判别统一置位
        requestId: '',
        reply: '',
        thinking: '',
        prompt
      }
    }
    chatMessages.value = [
      ...chatMessages.value,
      { role: 'user', content: prompt, timestamp: Date.now(), taskId }
    ]
    // 首条消息自动生成会话标题（默认标题未被用户改过时），失败不阻断对话。
    // Array.from 按 Unicode 码点截断，避免 UTF-16 码元截半 emoji 产生非法半代理
    if (isFirstTurn && selectedChatSession.value &&
        selectedChatSession.value.title === CHAT_DEFAULT_SESSION_TITLE) {
      const title = Array.from(prompt.replace(/\s+/g, ' ').trim()).slice(0, 20).join('')
      if (title) {
        renameChatSession(sessionId, title).catch((error) => {
          debug.log('会话标题自动生成失败:', error)
        })
      }
    }
    return taskId
  }

  /**
   * 取消当前会话的全部在途轮次（执行中发 interrupt 中断，排队中直接摘除，
   * 终态均经 done 事件收尾）。无在途轮次返回 false。
   */
  async function cancelChatTask() {
    const tasks = currentSessionChatTasks.value
    if (!tasks.length) return false
    await Promise.all(tasks.map(t => CancelChatTask(t.taskId)))
    return true
  }

  /**
   * 在途轮次状态恢复（事件丢失兜底）：拉后端全量在途轮次覆盖本地注册表。
   * 本地有而后端查无的轮次不立即清态——首次标 unknown 保留已累积回复占位
   * （断线恢复不得把最后 running/requires_action 当当前态），再次查无才按
   * 终态摘除并重载会话（done 丢失收敛，避免幽灵任务永久滞留）。
   */
  async function restoreChatTaskState() {
    let tasks
    try {
      tasks = (await ListChatActiveTasks('')) || []
    } catch (error) {
      debug.log('恢复对话任务状态失败:', error)
      return
    }
    const next = {}
    for (const st of tasks) {
      const workState = st.workState || (st.running ? 'running' : 'waiting')
      next[st.taskId] = {
        taskId: st.taskId,
        chatSessionId: st.chatSessionId,
        sessionId: st.sessionId || st.chatSessionId,
        status: workState === 'waiting' ? 'queued' : 'running',
        workState,
        // 后端事件出口已消费序号：浏览器 WS resume 补发的 <= 基准帧一律忽略
        lastEventSeq: st.eventSeq || 0,
        // 委派稳定键：与 eventSeq 组成二维判别基准，普通轮次为空串
        requestId: st.requestId || '',
        reply: st.reply || '',
        thinking: '',
        prompt: ''
      }
    }
    // 本地有而后端查无：首次标 unknown 保留占位；已 unknown 再次查无则摘除
    const lostSessions = new Set()
    for (const t of Object.values(chatTasks.value)) {
      if (next[t.taskId]) continue
      if (t.workState !== 'unknown') {
        next[t.taskId] = { ...t, status: 'unknown', workState: 'unknown' }
        continue
      }
      lostSessions.add(t.chatSessionId)
    }
    chatTasks.value = next
    // 二维基准按本轮在途任务重建：本地已不在途轮次的旧基准一并丢弃，
    // 避免跨进程新轮次复用同一 requestId 时被旧基准误判为补发帧。
    const nextSeqs = {}
    for (const t of Object.values(next)) {
      if (t.requestId) nextSeqs[t.requestId] = Number(t.lastEventSeq) || 0
    }
    requestEventSeqs.value = nextSeqs
    // 子会话投影保守清理：仅保留仍归属在途轮次的 child → parent 映射。
    // 不能无条件清空——WS resume 补发的公告可能先填充映射，切回面板再清空会
    // 丢失当前在端子会话的来源归属且不会重发；历史（已不在途）公告才丢弃。
    const activeSessionIds = new Set(
      Object.values(next).map(t => t.sessionId).filter(Boolean)
    )
    const keptSubagents = {}
    for (const [child, parent] of Object.entries(subagentSessions.value)) {
      if (activeSessionIds.has(child)) keptSubagents[child] = parent
    }
    subagentSessions.value = keptSubagents
    for (const sessionId of lostSessions) {
      if (sessionId === selectedChatSessionId.value) {
        await selectChatSession(sessionId)
      }
    }
  }

  // ----- chat-task:* 事件 handler（组件 EventsOn 绑定，按 taskId 对号）-----

  /** chat-task:subagent：子会话公告，父子映射单点填充（公告先于该子 ID 的其他事件）。 */
  function onChatSubagent(ev) {
    const child = ev?.childSessionId || ev?.sessionId
    const parent = ev?.parentSessionId || ev?.chatSessionId
    if (!child || !parent) return
    subagentSessions.value = { ...subagentSessions.value, [child]: parent }
  }

  /**
   * 取事件对应的在途轮次。普通父轮次由 runChat 乐观登记；委派子轮次无本地
   * 提交入口，首次带 requestId 的事件到达时按新轮次登记（chatSessionId 取
   * 后端事件投影的父会话 id，sessionId 取真实子会话 id）。无 requestId 的
   * 旧形态事件沿用 P0「未登记即忽略」，不凭空生成任务。
   */
  function taskForChatEvent(ev) {
    const taskID = ev?.taskId
    if (!taskID) return null
    const existing = chatTasks.value[taskID]
    if (existing) return existing
    if (!ev.requestId) return null
    const parent = ev.chatSessionId || selectedChatSessionId.value
    const task = {
      taskId: taskID,
      chatSessionId: parent,
      sessionId: ev.sessionId || parent,
      status: ev.workState === 'waiting' ? 'queued' : 'running',
      workState: ev.workState || 'running',
      lastEventSeq: 0,
      // requestId 由 shouldIgnoreTaskEvent 的「首次出现」分支统一置位并播种基准
      requestId: '',
      reply: '',
      thinking: '',
      prompt: ''
    }
    chatTasks.value = { ...chatTasks.value, [taskID]: task }
    return task
  }

  /**
   * chat-task:* 补发帧判别。事件载荷带 ChatService 事件出口分配的 per-task
   * 单调递增业务序号 eventSeq（不依赖 WSHub seq，P0 不改 server/ws.go），
   * P1 委派轮次另带稳定身份 requestId 组成二维键：
   *   - 首次出现该 requestId 或轮次身份变化：按新轮次接受并置基准；
   *   - 同一 requestId：seq === last 忽略（防补发）、seq > last 应用并推进、
   *     seq < last 视为跨进程重放的新纪元，重置基准后接受；
   *   - 无 requestId 的旧形态事件回退为 task.lastEventSeq 上的同口径判别。
   * 缺 eventSeq 的帧回退为「unknown 占位不推进非终态」兼容守卫，
   * done 终态帧始终放行（由 handleChatTaskDone 单独处理，不走本守卫）。
   * @returns {boolean} true 表示本帧应忽略
   */
  function shouldIgnoreTaskEvent(ev, task) {
    if (!task) return true
    const requestId = ev?.requestId || ''
    const seq = Number(ev?.eventSeq) || 0
    if (requestId) {
      if (task.requestId !== requestId) {
        // 身份变化：跨进程重放或同 taskId 被新委派复用，按新纪元重置
        forgetRequestEventSeq(task.requestId)
        task.requestId = requestId
        task.lastEventSeq = seq
        rememberRequestEventSeq(requestId, seq)
        return false
      }
      if (seq <= 0) return task.workState === 'unknown'
      const last = Number(requestEventSeqs.value[requestId]) || 0
      if (seq < last) {
        // 序号回退：新进程从 0 计数，重置基准后接受本帧
        task.lastEventSeq = seq
        rememberRequestEventSeq(requestId, seq)
        return false
      }
      if (seq === last) return true
      task.lastEventSeq = seq
      rememberRequestEventSeq(requestId, seq)
      return false
    }
    if (seq <= 0) return task.workState === 'unknown'
    const last = Number(task.lastEventSeq) || 0
    if (seq < last) {
      // 序号回退：视为新纪元，重置基准后接受本帧
      task.lastEventSeq = seq
      return false
    }
    if (seq === last) return true
    task.lastEventSeq = seq
    return false
  }

  /** chat-task:queued：排队兜底确认。仅补排队态，不把已运行的轮次回退为排队。 */
  function onChatTaskQueued(ev) {
    const task = taskForChatEvent(ev)
    if (shouldIgnoreTaskEvent(ev, task) || task.status === 'running') return
    task.status = 'queued'
    task.workState = ev?.workState || 'waiting'
    if (ev?.sessionId) task.sessionId = ev.sessionId
  }

  /** chat-task:started：轮次开始执行（排队轮推进，幂等）。后端保证 started 先于 output 投递。 */
  function onChatTaskStarted(ev) {
    const task = taskForChatEvent(ev)
    if (shouldIgnoreTaskEvent(ev, task)) return
    task.status = 'running'
    task.workState = ev?.workState || 'running'
    if (ev?.sessionId) task.sessionId = ev.sessionId
  }

  /**
   * chat-task:output：流式增量按 thinking 标记分流累积——思考增量进 thinking
   * （不进 reply，正文与思考分区渲染不依赖交错顺序）；done 摘除任务对象即整体
   * 丢弃思考内容（零持久化）。
   */
  function onChatTaskOutput(ev) {
    const task = taskForChatEvent(ev)
    if (shouldIgnoreTaskEvent(ev, task)) return
    if (ev.thinking) {
      task.thinking = (task.thinking || '') + (ev.text || '')
    } else {
      task.reply += ev.text || ''
    }
    if (ev?.sessionId) task.sessionId = ev.sessionId
  }

  /**
   * chat-task:done：轮次定型。从注册表摘除、重载会话列表（活跃时间排序变化）、
   * done 会话为当前选中会话时重载消息（与后端持久化对齐，覆盖乐观态）。
   * @param {object} result model.ChatTaskRunResult 形状
   * @returns {boolean} 是否为本 store 持有的轮次（供调用方决定是否提示）
   */
  async function handleChatTaskDone(result) {
    const task = chatTasks.value[result?.taskId]
    if (!task) return false
    const sessionId = task.chatSessionId
    // 终态清理 requestId 基准：done 帧始终放行，同 requestId 的跨进程重放
    // 到来时按「首次出现」新纪元接受，不被上一轮基准吞掉。
    forgetRequestEventSeq(task.requestId)
    const next = { ...chatTasks.value }
    delete next[result.taskId]
    chatTasks.value = next
    await loadChatSessions()
    if (sessionId === selectedChatSessionId.value) {
      await selectChatSession(sessionId)
    }
    // 子会话提问卡片回填父会话消息流：子轮次 done 后流式气泡被摘除，但提问
    // 卡片须留在父会话视图供用户继续作答。仅回填当前选中会话（DEF-7）：后台
    // 完成的其他会话子轮次不得挂进当前查看会话的消息流，其定型消息由后端
    // 读取面聚合在该会话载入时带回。W5 聚合后切会话/重启重载均经 GetChatSession
    // 带回带 sessionId 的定型子消息——本补挂仅为当前会话视图的即时兜底，
    // 重载后的子会话定型提问卡由面板只读门栏降级（DEF-8，已答置灰为内存态）。
    if (
      result?.sessionId && result?.reply && result.sessionId !== result.chatSessionId &&
      (!result.chatSessionId || result.chatSessionId === selectedChatSessionId.value)
    ) {
      // 判重（DEF-5 聚合去重）：上方 selectChatSession 重载经后端读取面聚合
      // （ChatMessage.SessionID 来源标记）可能已带回该子定型消息，落盘面时序为
      // 「先落盘回复再发 done」——重载结果必然包含刚落盘的子消息。无条件追加会
      // 与重载结果重复，父会话视图出现两条内容相同的子气泡（切走切回才消除）。
      // 按 taskId + sessionId 双键判重：重载已带回则跳过本地补挂；重载未带回
      // （如子消息文件读取降级、done 会话非当前选中会话）时照常补挂兜底。
      // 旧形态消息无 sessionId，判重天然不命中，行为不变。
      const aggregated = chatMessages.value.some(
        m => m.taskId === result.taskId && m.sessionId === result.sessionId
      )
      if (!aggregated) {
        chatMessages.value = [
          ...chatMessages.value,
          {
            role: 'assistant', content: result.reply, timestamp: Date.now(),
            taskId: result.taskId, sessionId: result.sessionId,
            requestId: result.requestId || '',
            // 子成本只随子轮次 done 进入子卡片；父会话消息与汇总均不带该字段
            costUsd: Number(result.costUsd) || 0
          }
        ]
      }
    }
    return true
  }

  // ===== 模板域（PR3）=====
  // 模板列表：后端合并返回「当前目录模板 + 全局模板」（scope 标记，目录在前）
  const chatTemplates = ref([])

  /**
   * 加载模板列表（按当前选中目录过滤目录域模板）。
   * 目录未选中时仅加载全局模板。
   */
  async function loadChatTemplates() {
    try {
      chatTemplates.value = (await ListChatTemplates(selectedChatDirectoryId.value)) || []
    } catch (error) {
      debug.log('加载 AI 对话模板失败:', error)
      chatTemplates.value = []
    }
  }

  /** 新增模板（成功后重载列表）。错误向上冒泡。 */
  async function addChatTemplate(scope, directoryId, name, content) {
    await AddChatTemplate(scope, directoryId, name, content)
    await loadChatTemplates()
  }

  /** 修改模板名与内容（成功后重载列表）。错误向上冒泡。 */
  async function updateChatTemplate(id, name, content) {
    await UpdateChatTemplate(id, name, content)
    await loadChatTemplates()
  }

  /** 删除模板（成功后重载列表）。错误向上冒泡。 */
  async function removeChatTemplate(id) {
    await RemoveChatTemplate(id)
    await loadChatTemplates()
  }

  /** 按 scope 分组（下拉两组展示）：{ directory: [...], global: [...] }。 */
  const chatTemplateGroups = computed(() => ({
    directory: chatTemplates.value.filter(t => t.scope === 'directory'),
    global: chatTemplates.value.filter(t => t.scope === 'global')
  }))

  // ===== 已装 skill 域（输入框 / 斜杠补全数据源）=====
  // 后端 SkillDiscoveryService 全量发现结果（用户级/对话目录/工作目录/插件四源）。
  // 懒加载：首次输入行首 / 触发拉取（带 fingerprint 缓存），不挂载即拉；
  // SKILL.md 内容修改不触发目录 mtime，由弹层「刷新」按钮调 Refresh 兜底。
  const discoveredSkills = ref([])
  const skillsLoaded = ref(false)
  const skillsLoading = ref(false)

  /**
   * 加载已发现 skill 列表。
   * @param {boolean} force true 走 RefreshDiscoveredSkills 强制重扫（刷新按钮），
   *   false 走 GetDiscoveredSkills（fingerprint 缓存，未变即命中）。失败静默降级空列表。
   */
  async function loadDiscoveredSkills(force = false) {
    if (skillsLoading.value) return
    if (!force && skillsLoaded.value) return
    skillsLoading.value = true
    try {
      const list = force ? await RefreshDiscoveredSkills() : await GetDiscoveredSkills()
      discoveredSkills.value = list || []
      skillsLoaded.value = true
    } catch (error) {
      debug.log('加载已装 skill 列表失败:', error)
    } finally {
      skillsLoading.value = false
    }
  }

  /** 强制重扫已装 skill（弹层「刷新」按钮）。 */
  async function refreshDiscoveredSkills() {
    await loadDiscoveredSkills(true)
  }

  /**
   * 会话级可用 skill：按当前选中会话 cwd 过滤来源——
   * user 恒可用；plugin cwd 空（用户级安装）恒可用、非空须匹配会话 cwd；
   * project 须匹配会话 cwd（真实 claude 以该 cwd 启动才可见）。无会话仅 user/plugin(user scope)。
   * 尾部追加 claude CLI 内置命令（CLAUDE_BUILTIN_COMMANDS，静态清单）：
   * 内置命令不参与 cwd 过滤且排在已装 skill 之后；按 command 全局保序去重
   * （后端 Windows 路径变体漏网时前端兜底，skill 与内置命令同名时 skill 优先）。
   */
  const availableDiscoveredSkills = computed(() => {
    const cwd = normalizePath(selectedChatSession.value?.cwd || '')
    const seen = new Set()
    const out = []
    const push = (item) => {
      if (seen.has(item.command)) return
      seen.add(item.command)
      out.push(item)
    }
    for (const s of discoveredSkills.value) {
      if (s.source === 'project' || (s.source === 'plugin' && s.cwd)) {
        if (!cwd || normalizePath(s.cwd || '') !== cwd) continue
      }
      push(s)
    }
    for (const c of CLAUDE_BUILTIN_COMMANDS) {
      push({ ...c, cwd: '', source: 'builtin', sourceDir: '', plugin: '' })
    }
    return out
  })

  // ===== 选择题卡片域 =====
  // 已提交的 chat-question 卡片：key = `${childSessionId}:${taskId}:${requestId}`。
  // 普通父会话提问 requestId 为空时保持旧形态 `${sessionId}:${taskId}`；
  // 子会话按 childSessionId 分桶（父会话 id 不参与），避免同 taskId 串桶。
  // 仅内存态（PRD B8 决策）：切换会话往返保留置灰，应用重启后恢复为未答可再点。
  const answeredChatQuestions = ref({})

  const questionKey = (sessionId, taskId, requestId) =>
    requestId ? `${sessionId}:${taskId}:${requestId}` : `${sessionId}:${taskId}`

  /** 指定会话的指定任务回复中的选择题卡片是否已提交过答案。 */
  function isChatQuestionAnswered(sessionId, taskId, requestId = '') {
    return !!(sessionId && taskId && answeredChatQuestions.value[questionKey(sessionId, taskId, requestId)])
  }

  /** 标记选择题卡片已提交答案（提交成功后调用，置灰防重复提交）。 */
  function markChatQuestionAnswered(sessionId, taskId, requestId = '') {
    if (sessionId && taskId) {
      answeredChatQuestions.value = {
        ...answeredChatQuestions.value,
        [questionKey(sessionId, taskId, requestId)]: true
      }
    }
  }

  /**
   * 子会话问题卡片应答：按 childSessionId + requestId + taskId 路由到子会话 stdin，
   * 禁走 runChat（否则写成父会话消息）。成功后标记已答防重复提交，错误向上冒泡。
   * @param {string} childSessionId 子会话 id（来源锚 data-source-session-id）
   * @param {string} taskId 产生问题的子轮次 id
   * @param {string} requestId 委派稳定键
   * @param {string} answers 按题序拼好的选择文本（含问题索引与选项值）
   */
  async function respondChatSubagentQuestion(childSessionId, taskId, requestId, answers) {
    await RespondChatSubagentQuestion(childSessionId, requestId, taskId, answers)
    markChatQuestionAnswered(childSessionId, taskId, requestId)
  }

  // ===== 配置域（PR3）=====
  // 执行配置（权限模式 + 模型 + 启动命令），持久化于后端 settings.json
  const chatSettings = ref({ permissionMode: 'default', modelName: '', launcher: '' })

  /** 加载执行配置（后端缺失/损坏已回默认，前端不再兜底）。 */
  async function loadChatSettings() {
    try {
      const settings = await GetChatSettings()
      if (settings) {
        chatSettings.value = {
          permissionMode: settings.permissionMode || 'default',
          modelName: settings.modelName || '',
          launcher: settings.launcher || ''
        }
      }
    } catch (error) {
      debug.log('加载 AI 对话设置失败:', error)
    }
  }

  /**
   * 保存执行配置：乐观更新本地 + 持久化。错误向上冒泡（调用方提示，
   * 本地值保留乐观态供本轮对话使用）。
   */
  async function saveChatSettings(permissionMode, modelName, launcher) {
    chatSettings.value = { permissionMode, modelName, launcher }
    await SaveChatSettings(permissionMode, modelName, launcher)
  }

  // ===== 启动命令候选域（PATH 发现扫描）=====
  // DiscoverChatClis 扫描结果（{name, path} 列表），启动命令下拉候选数据源。
  // 纯只读快照：面板挂载时拉一次即可，失败静默空列表（下拉仍有默认项兜底）。
  const chatCliCandidates = ref([])

  /** 加载 PATH 上的已知 AI CLI 候选（失败静默降级空列表）。 */
  async function loadChatCliCandidates() {
    try {
      chatCliCandidates.value = (await DiscoverChatClis()) || []
    } catch (error) {
      debug.log('扫描 AI 启动命令候选失败:', error)
      chatCliCandidates.value = []
    }
  }

  // claude 设置文件解析出的 CLI 默认模型（GetClaudeDefaultModel）：
  // 模型下拉「默认」选项回显真实默认值（如 env.ANTHROPIC_MODEL 的 glm-5.3-flash）。
  // 空串 = 设置文件缺失/无配置，前端回退通用文案。面板挂载时拉一次，失败静默。
  const claudeDefaultModel = ref('')

  /** 加载 claude 设置解析的默认模型（失败静默降级空串）。 */
  async function loadClaudeDefaultModel() {
    try {
      claudeDefaultModel.value = (await GetClaudeDefaultModel()) || ''
    } catch (error) {
      debug.log('读取 claude 默认模型失败:', error)
      claudeDefaultModel.value = ''
    }
  }

  return {
    // 目录域
    chatDirectories,
    selectedChatDirectoryId,
    selectedChatDirectory,
    loadChatDirectories,
    addChatDirectory,
    updateChatDirectory,
    removeChatDirectory,
    reorderChatDirectories,
    containsPath,
    selectChatDirectory,
    // 会话域
    chatSessions,
    selectedChatSessionId,
    selectedChatSession,
    chatMessages,
    loadChatSessions,
    selectChatSession,
    createChatSession,
    deleteChatSession,
    renameChatSession,
    // 任务域
    chatTasks,
    subagentSessions,
    requestEventSeqs,
    currentSessionChatTasks,
    chatInFlight,
    runChat,
    cancelChatTask,
    restoreChatTaskState,
    onChatTaskQueued,
    onChatTaskStarted,
    onChatTaskOutput,
    onChatSubagent,
    handleChatTaskDone,
    // 模板域
    chatTemplates,
    chatTemplateGroups,
    loadChatTemplates,
    addChatTemplate,
    updateChatTemplate,
    removeChatTemplate,
    // 配置域
    chatSettings,
    loadChatSettings,
    saveChatSettings,
    chatCliCandidates,
    loadChatCliCandidates,
    claudeDefaultModel,
    loadClaudeDefaultModel,
    // 已装 skill 域
    discoveredSkills,
    skillsLoaded,
    skillsLoading,
    loadDiscoveredSkills,
    refreshDiscoveredSkills,
    availableDiscoveredSkills,
    // 选择题卡片域
    isChatQuestionAnswered,
    markChatQuestionAnswered,
    respondChatSubagentQuestion
  }
})

if (import.meta.hot) {
  import.meta.hot.accept(acceptHMRUpdate(useAiChatStore, import.meta.hot))
}
