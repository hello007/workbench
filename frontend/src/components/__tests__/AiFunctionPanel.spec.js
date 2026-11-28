import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ElMessage, ElMessageBox } from 'element-plus'
import AiFunctionPanel from '../AiFunctionPanel.vue'
import AiFunctionRunner from '../AiFunctionRunner.vue'
import { useUiStore } from '../../store/ui'

// Wails 事件 handler 注册表（EventsOn mock 捕获）
const eventHandlers = {}

vi.mock('../../../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn((name, cb) => {
    eventHandlers[name] = cb
  }),
  EventsOff: vi.fn()
}))

const runAiFunctionMock = vi.fn(() => Promise.resolve('task-1'))
const runAiFollowUpMock = vi.fn(() => Promise.resolve('task-2'))
const runAiAnswerMock = vi.fn(() => Promise.resolve('task-3'))
const openWithDefaultAppMock = vi.fn(() => Promise.resolve())
const openInExplorerMock = vi.fn(() => Promise.resolve())
const getAiTaskOutputMock = vi.fn(() => Promise.resolve('完整输出全文\n含多行'))

vi.mock('../../../wailsjs/go/main/App', () => ({
  GetClaudeDefaultModel: vi.fn(() => Promise.resolve('')),
  GetAiFunctions: vi.fn(() =>
    Promise.resolve([
      {
        id: 'weekly-report',
        name: '生成周报',
        description: '周报描述',
        icon: 'Calendar',
        command: '/ab-weekly-report',
        cwd: 'D:\\proj',
        params: null,
        followUps: [{ id: 'confirm', label: '确认落盘', promptTemplate: '落盘' }],
        completion: 'open_dir',
        tags: ['周报'],
        pinned: true
      },
      {
        id: 'speech-doc',
        name: '发言稿',
        description: '发言稿描述',
        icon: 'Microphone',
        command: '/ab-office:agree-slides',
        cwd: 'D:\\ppt',
        params: { type: 'file', label: '源文档', textFieldKey: 'file' },
        followUps: [],
        completion: 'preview',
        tags: ['文档']
      },
      {
        id: 'meeting-list',
        name: '查看/取消腾讯会议',
        description: '会议列表描述',
        icon: 'Clock',
        command: '/tencent-meeting-mcp',
        cwd: 'D:\\meeting',
        params: { type: 'none' },
        followUps: [
          {
            id: 'cancel-meeting',
            label: '取消会议',
            promptTemplate: '/tencent-meeting-mcp 取消会议 {{meeting}}'
          }
        ],
        completion: 'none',
        tags: ['会议']
      }
    ])
  ),
  RunAiFunction: (...args) => runAiFunctionMock(...args),
  RunAiFollowUp: (...args) => runAiFollowUpMock(...args),
  RunAiAnswer: (...args) => runAiAnswerMock(...args),
  CancelAiTask: vi.fn(),
  GetAiConcurrencyStatus: vi.fn(() => Promise.resolve({ running: 0, queued: 0, max: 3 })),
  GetFunctionUsageCounts: vi.fn(() =>
    Promise.resolve({ 'weekly-report': 5, 'speech-doc': 12, 'meeting-list': 1 })
  ),
  GetAiTaskOutput: (...args) => getAiTaskOutputMock(...args),
  RemoveAiTask: vi.fn(() => Promise.resolve(true)),
  OpenInExplorer: (...args) => openInExplorerMock(...args),
  OpenWithDefaultApp: (...args) => openWithDefaultAppMock(...args),
  GetFileTree: vi.fn(() => Promise.resolve([]))
}))

const stubs = {
  'el-dialog': {
    template: '<div v-if="modelValue" class="dlg"><slot /></div>',
    props: ['modelValue', 'title', 'width', 'top', 'appendToBody', 'destroyOnClose']
  },
  'el-empty': { template: '<div class="empty" />' },
  'el-tabs': { template: '<div class="tabs"><slot /></div>', props: ['modelValue'] },
  'el-tab-pane': { template: '<div class="tab-pane"><slot /></div>', props: ['label', 'name'] },
  'el-tag': { template: '<span class="tag"><slot /></span>', props: ['size', 'type', 'effect'] },
  // 补答输入区用 setValue 模拟真实输入：声明 emits 后 onUpdate:modelValue 不走 $attrs，
  // 由 input 事件 emit 触发组件写草稿（其余 el-input 用例仍通过 vm 直接赋值，不受影响）
  'el-input': {
    props: ['modelValue', 'placeholder', 'clearable', 'size', 'prefixIcon'],
    emits: ['update:modelValue'],
    template: '<input class="el-input" :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />'
  },
  'el-switch': { template: '<span class="el-switch" />', props: ['modelValue'] },
  'el-tooltip': { template: '<span class="el-tooltip"><slot /></span>', props: ['content', 'placement'] },
  // 声明 emits 后 click 监听器不进 $attrs，避免透传 onClick 与 $emit('click') 双触发；
  // 透传原生事件对象，使卡片「转到 AI 对话运行」的 @click.stop 修饰符能调用 stopPropagation
  'el-button': {
    emits: ['click'],
    template: '<button v-bind="$attrs" @click="$emit(\'click\', $event)"><slot /></button>'
  },
  'el-icon': { template: '<span><slot /></span>' },
  'el-table': {
    template: '<div class="el-table"><slot /></div>',
    props: ['data', 'size', 'border']
  },
  // 行 stub：固定行数据供「操作」列 scoped slot 渲染详情/取消按钮（与 mock 会议表格数据一致，
  // 含隐藏列字段——列不渲染但数据在行内，供「详情」复制）
  'el-table-column': {
    props: ['prop', 'label', 'width', 'fixed'],
    data() {
      return {
        stubRow: {
          会议主题: '评审会',
          会议号: '123-456',
          开始时间: '2026-09-09 10:00',
          结束时间: '2026-09-09 11:00',
          时长: '60分钟',
          入会链接: 'https://meeting.tencent.com/dm/r/abc123',
          入会密码: '无',
          状态: '未开始'
        }
      }
    },
    template: '<div class="el-table-col"><span class="col-label">{{ label }}</span><slot :row="stubRow" /></div>'
  },
  // 功能 Tab 内容 stub：声明 props/emits，测试用 $emit('run', params) 模拟点运行
  AiFunctionRunner: {
    props: ['fn'],
    emits: ['run'],
    template: '<div class="ai-runner-stub" />'
  },
  AiFunctionConfigDialog: true,
  // 历史抽屉 stub：声明 props 以断言下钻入参（时间窗 + 状态集合）透传与关闭复位
  AiTaskHistoryPanel: {
    props: ['visible', 'initialRange', 'initialStatuses'],
    emits: ['update:visible'],
    template: '<div class="ai-history-stub" />'
  }
}

const createWrapper = () =>
  mount(AiFunctionPanel, {
    // 组件经 v-show 常驻挂载（Home 主区互斥展示），无 visible prop，挂载即加载并渲染
    global: { stubs }
  })

// 点卡片打开功能 Tab，并在功能 Tab 内触发 run（模拟 Runner 运行按钮）
const runFromCard = async (wrapper, idx, params = {}) => {
  await wrapper.findAll('.ai-card')[idx].trigger('click')
  await flushPromises()
  const runners = wrapper.findAllComponents(AiFunctionRunner)
  runners[runners.length - 1].vm.$emit('run', params)
  await flushPromises()
}

beforeEach(() => {
  // 组件经 useUiStore 消费概览下钻信箱（M4/M5 打开历史抽屉），挂载前需激活 pinia
  setActivePinia(createPinia())
  vi.clearAllMocks()
  localStorage.clear()
  for (const k of Object.keys(eventHandlers)) delete eventHandlers[k]
})

afterEach(() => {
  vi.restoreAllMocks()
})
enableAutoUnmount(afterEach)

describe('AiFunctionPanel', () => {
  it('渲染功能卡片列表', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    const cards = wrapper.findAll('.ai-card')
    expect(cards.length).toBe(3)
    expect(cards[0].text()).toContain('生成周报')
    expect(cards[1].text()).toContain('发言稿')
    expect(cards[2].text()).toContain('查看/取消腾讯会议')
  })

  it('点击无参功能卡片打开功能 Tab 而非直接运行，Runner 收到正确 fn', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await wrapper.findAll('.ai-card')[0].trigger('click')
    await flushPromises()
    // 点卡片只打开功能 Tab，不直接调 RunAiFunction
    expect(runAiFunctionMock).not.toHaveBeenCalled()
    const runner = wrapper.findComponent(AiFunctionRunner)
    expect(runner.exists()).toBe(true)
    expect(runner.props('fn')).toMatchObject({ id: 'weekly-report', name: '生成周报' })
  })

  it('有参功能点击卡片同样打开功能 Tab（参数录入内嵌 Runner）', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await wrapper.findAll('.ai-card')[1].trigger('click')
    await flushPromises()
    expect(runAiFunctionMock).not.toHaveBeenCalled()
    const runner = wrapper.findComponent(AiFunctionRunner)
    expect(runner.exists()).toBe(true)
    expect(runner.props('fn')).toMatchObject({ id: 'speech-doc' })
  })

  it('功能 Tab 触发 run：RunAiFunction 以正确参数调用 + 新任务 Tab 出现 + 自动切换，功能 Tab 保留', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 1, { file: 'D:\\doc\\a.md' })
    expect(runAiFunctionMock).toHaveBeenCalledWith('speech-doc', { file: 'D:\\doc\\a.md' })
    // 新任务 Tab 出现（输出区渲染）
    expect(wrapper.find('.task-output').exists()).toBe(true)
    // 自动切到新任务 Tab
    expect(wrapper.vm.activeTabId).toBe('task-1')
    // 功能 Tab 保留（可反复运行）
    expect(wrapper.findAllComponents(AiFunctionRunner).length).toBe(1)
  })

  it('主段复用同功能空闲任务 Tab：命中最新非运行中条目原位替换不新增，全部运行中则新增', async () => {
    runAiFunctionMock
      .mockReturnValueOnce(Promise.resolve('task-1'))
      .mockReturnValueOnce(Promise.resolve('task-2'))
      .mockReturnValueOnce(Promise.resolve('task-3'))
    const wrapper = createWrapper()
    await flushPromises()
    // 第一次运行：无空闲同功能 Tab，新增
    await runFromCard(wrapper, 1, { file: 'D:\\doc\\a.md' })
    expect(wrapper.vm.tasks.length).toBe(1)
    // 任务完成 → 空闲
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()
    // 第二次运行同功能：复用该空闲 Tab，数组长度不变、内容替换为新任务
    await runFromCard(wrapper, 1, { file: 'D:\\doc\\b.md' })
    expect(wrapper.vm.tasks.length).toBe(1)
    expect(wrapper.vm.tasks[0]).toMatchObject({
      taskId: 'task-2',
      functionId: 'speech-doc',
      queued: true,
      running: false,
      output: '',
      error: '',
      canceled: false
    })
    // 旧输出/会话等历史一并清空
    expect(wrapper.vm.tasks[0].sessionId).toBe('')
    expect(wrapper.vm.activeTabId).toBe('task-2')
    // 第三次运行：同功能 Tab 仍在排队中（queued=true），不可复用，新增 Tab
    await runFromCard(wrapper, 1, { file: 'D:\\doc\\c.md' })
    expect(wrapper.vm.tasks.length).toBe(2)
    expect(wrapper.vm.activeTabId).toBe('task-3')
  })

  it('同功能功能 Tab 已存在时再点卡片仅切回不重复开', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    expect(wrapper.vm.activeTabId).toBe('task-1')
    // 再点同功能卡片：切回已有功能 Tab，不新开
    await wrapper.findAll('.ai-card')[0].trigger('click')
    await flushPromises()
    expect(wrapper.findAllComponents(AiFunctionRunner).length).toBe(1)
    expect(wrapper.vm.activeTabId).toBe('func:weekly-report')
  })

  it('ai-task:output 事件追加输出，done 后触发完成动作', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    expect(runAiFunctionMock).toHaveBeenCalledWith('weekly-report', {})

    // 流式输出
    eventHandlers['ai-task:output']({ taskId: 'task-1', text: '第一段输出' })
    await flushPromises()
    expect(wrapper.find('.task-output').text()).toContain('第一段输出')

    // 完成（completion=open_dir → 打开 cwd）
    eventHandlers['ai-task:done']({
      taskId: 'task-1',
      sessionId: 's1',
      error: '',
      canceled: false,
      output: '第一段输出'
    })
    await flushPromises()
    expect(wrapper.find('.task-toolbar .tag').text()).toBe('已完成')
    expect(openInExplorerMock).toHaveBeenCalledWith('D:\\proj')
  })

  it('done 带错误时展示失败状态且不触发完成动作', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})

    eventHandlers['ai-task:done']({
      taskId: 'task-1',
      error: 'boom',
      canceled: false
    })
    await flushPromises()
    expect(wrapper.find('.task-toolbar .tag').text()).toBe('失败')
    expect(openInExplorerMock).not.toHaveBeenCalled()
  })

  it('排队态：ai-task:queued 后 Tab 显示排队中，ai-task:started 转运行中', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    // doRunMain 初始即 queued（后端先排队后执行）
    expect(wrapper.vm.tasks[0].queued).toBe(true)
    expect(wrapper.vm.tasks[0].running).toBe(false)
    expect(wrapper.find('.task-toolbar .tag').text()).toBe('排队中')

    // started 事件转运行中
    eventHandlers['ai-task:started']({ taskId: 'task-1' })
    await flushPromises()
    expect(wrapper.vm.tasks[0].queued).toBe(false)
    expect(wrapper.vm.tasks[0].running).toBe(true)
    expect(wrapper.find('.task-toolbar .tag').text()).toBe('运行中')
  })

  it('done 带 metrics 时底栏展示耗时/token/成本摘要', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})

    eventHandlers['ai-task:done']({
      taskId: 'task-1',
      error: '',
      canceled: false,
      metrics: {
        durationMs: 8268,
        numTurns: 1,
        costUsd: 0.14502,
        usage: { inputTokens: 28919, outputTokens: 17, cacheReadInputTokens: 0 }
      }
    })
    await flushPromises()
    const footer = wrapper.find('.task-footer')
    expect(footer.exists()).toBe(true)
    const metricsText = footer.find('.metrics-text').text()
    expect(metricsText).toContain('8s')         // 耗时
    expect(metricsText).toContain('28.9k')      // 入 token（k 进制）
    expect(metricsText).toContain('0.145')      // 成本三位小数
    // cacheReadInputTokens=0 不展示缓存读，numTurns=1 不展示轮次
    expect(metricsText).not.toContain('缓存读')
    expect(metricsText).not.toContain('轮')
  })

  it('输出超 256KB 时前端截断保留末尾窗口并标记 truncated', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})

    // 模拟 started 转运行中（截断在 onOutput 累加时触发）
    eventHandlers['ai-task:started']({ taskId: 'task-1' })
    await flushPromises()

    // 灌入超 256KB 输出（300KB），触发截断
    const big = 'x'.repeat(300 * 1024)
    eventHandlers['ai-task:output']({ taskId: 'task-1', text: big })
    await flushPromises()
    expect(wrapper.vm.tasks[0].truncated).toBe(true)
    // 截断后 output 仅保留末尾 256KB + 顶部提示
    expect(wrapper.vm.tasks[0].output.length).toBeLessThan(300 * 1024)
    expect(wrapper.vm.tasks[0].output).toContain('已省略前')
  })

  it('会议列表输出 markdown 表格时渲染表格视图（隐藏列不渲染），行内取消走确认后续段', async () => {
    const confirmSpy = vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue()
    const wrapper = createWrapper()
    await flushPromises()
    // meeting-list（第三张卡，无参）
    await runFromCard(wrapper, 2, {})
    expect(runAiFunctionMock).toHaveBeenCalledWith('meeting-list', {})

    eventHandlers['ai-task:output']({
      taskId: 'task-1',
      text: '| 会议主题 | 会议号 | 开始时间 | 结束时间 | 时长 | 入会链接 | 入会密码 | 状态 |\n' +
            '| --- | --- | --- | --- | --- | --- | --- | --- |\n' +
            '| 评审会 | 123-456 | 2026-09-09 10:00 | 2026-09-09 11:00 | 60分钟 | https://meeting.tencent.com/dm/r/abc123 | 无 | 未开始 |'
    })
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()

    // 表格视图生效：表格容器 + 动态列头，文本视图与 followup-bar 双隐藏
    expect(wrapper.find('.task-table').exists()).toBe(true)
    expect(wrapper.find('.task-output').exists()).toBe(false)
    expect(wrapper.find('.followup-bar').exists()).toBe(false)
    const labels = wrapper.findAll('.col-label').map((n) => n.text())
    // 可见列 + 操作列正常渲染
    expect(labels).toEqual(
      expect.arrayContaining(['会议主题', '会议号', '开始时间', '结束时间', '状态', '操作'])
    )
    // 隐藏列不渲染（数据仍在行内，经「详情」按钮复制补全）
    expect(labels).toEqual(
      expect.not.arrayContaining(['时长', '入会链接', '入会密码'])
    )

    // 行内取消：确认弹窗 → RunAiFollowUp 携带该行会议标识
    const cancelBtn = wrapper.findAll('.task-table button').find((b) => b.text().includes('取消'))
    expect(cancelBtn).toBeTruthy()
    await cancelBtn.trigger('click')
    await flushPromises()
    expect(confirmSpy).toHaveBeenCalled()
    expect(runAiFollowUpMock).toHaveBeenCalledWith('task-1', 'cancel-meeting', {
      meeting: '评审会（会议号 123-456）'
    })
    confirmSpy.mockRestore()
  })

  it('行内「详情」按钮组装完整会议信息（含隐藏列）复制到剪贴板', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const wrapper = createWrapper()
    await flushPromises()
    // meeting-list（第三张卡，无参）
    await runFromCard(wrapper, 2, {})

    eventHandlers['ai-task:output']({
      taskId: 'task-1',
      text: '| 会议主题 | 会议号 | 开始时间 | 结束时间 | 时长 | 入会链接 | 入会密码 | 状态 |\n' +
            '| --- | --- | --- | --- | --- | --- | --- | --- |\n' +
            '| 评审会 | 123-456 | 2026-09-09 10:00 | 2026-09-09 11:00 | 60分钟 | https://meeting.tencent.com/dm/r/abc123 | 无 | 未开始 |'
    })
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()

    const detailBtn = wrapper.findAll('.task-table button').find((b) => b.text().includes('详情'))
    expect(detailBtn).toBeTruthy()
    await detailBtn.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledTimes(1)
    expect(writeText).toHaveBeenCalledWith(
      '会议主题：评审会\n' +
      '会议时间：2026-09-09 10:00-2026-09-09 11:00\n' +
      '时长：60分钟\n' +
      '入会链接：https://meeting.tencent.com/dm/r/abc123\n' +
      '#腾讯会议：123-456\n' +
      '入会密码：无'
    )
  })

  // === 3.3 流式文件适配：copy/preview 改调 GetAiTaskOutput、meetingTable 用 tableExtracted ===

  it('copyOutput 调 GetAiTaskOutput 全量读取（不依赖已截断的展示文本）', async () => {
    const writeText = vi.fn(() => Promise.resolve())
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 2, {}) // meeting-list
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()

    // 直接调 copyOutput（meeting-list 无复制按钮，测方法行为）
    await wrapper.vm.copyOutput(wrapper.vm.tasks[0])
    await flushPromises()
    // 应调 GetAiTaskOutput 取全量，而非取已截断的 t.output
    expect(getAiTaskOutputMock).toHaveBeenCalledWith('task-1')
    expect(writeText).toHaveBeenCalledWith('完整输出全文\n含多行')
  })

  it('previewOutput 调 GetAiTaskOutput 全量读取后提取 .html 路径', async () => {
    getAiTaskOutputMock.mockResolvedValueOnce('产物路径 D:\\out\\slides.html 已生成')
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 2, {})
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()

    await wrapper.vm.previewOutput(wrapper.vm.tasks[0])
    await flushPromises()
    expect(getAiTaskOutputMock).toHaveBeenCalledWith('task-1')
    expect(openWithDefaultAppMock).toHaveBeenCalledWith('D:\\out\\slides.html')
  })

  it('meetingTable 优先用后端预解析 tableExtracted，不依赖展示文本', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 2, {}) // meeting-list（followUps 含 cancel-meeting）

    // done 事件携带后端预解析表格（模拟 3.3 后端返回），output 为空也能渲染表格
    eventHandlers['ai-task:done']({
      taskId: 'task-1',
      error: '',
      canceled: false,
      tableExtracted: {
        headers: ['会议主题', '会议号', '开始时间', '结束时间', '时长', '入会链接', '入会密码', '状态'],
        rows: [{ 会议主题: '评审会', 会议号: '123-456', 开始时间: '10:00', 结束时间: '11:00', 时长: '60分钟', 入会链接: 'url', 入会密码: '无', 状态: '未开始' }]
      }
    })
    await flushPromises()

    // tableExtracted 优先：output 为空仍渲染表格视图
    expect(wrapper.vm.tasks[0].tableExtracted).toBeTruthy()
    expect(wrapper.find('.task-table').exists()).toBe(true)
    const labels = wrapper.findAll('.col-label').map((n) => n.text())
    expect(labels).toEqual(expect.arrayContaining(['会议主题', '会议号', '操作']))
  })

  it('搜索框按名称/描述/标签模糊匹配过滤列表', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    wrapper.vm.keyword = '周报'
    await flushPromises()
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual(['weekly-report'])
    wrapper.vm.keyword = '会议'
    await flushPromises()
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual(['meeting-list'])
    wrapper.vm.keyword = ''
    await flushPromises()
    expect(wrapper.vm.filteredFunctions.length).toBe(3)
  })

  it('tag chips 点击筛选含该标签的功能项，再次点击取消', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    expect(wrapper.vm.allTags).toEqual(expect.arrayContaining(['周报', '文档', '会议']))
    wrapper.vm.toggleTag('会议')
    await flushPromises()
    expect(wrapper.vm.selectedTags).toEqual(['会议'])
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual(['meeting-list'])
    wrapper.vm.toggleTag('会议')
    await flushPromises()
    expect(wrapper.vm.selectedTags).toEqual([])
    expect(wrapper.vm.filteredFunctions.length).toBe(3)
  })

  it('pinned 功能项始终排在列表最前并标记 pinned class', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    expect(wrapper.vm.filteredFunctions[0].id).toBe('weekly-report')
    expect(wrapper.findAll('.ai-card')[0].classes()).toContain('ai-card-pinned')
    // 取消 weekly-report 置顶、给 meeting-list 置顶，meeting-list 应排到第一
    const fns = wrapper.vm.functions
    fns.find((f) => f.id === 'weekly-report').pinned = false
    fns.find((f) => f.id === 'meeting-list').pinned = true
    await flushPromises()
    expect(wrapper.vm.filteredFunctions[0].id).toBe('meeting-list')
  })

  it('频次模式：pinned 仍最前，未 pinned 按运行次数降序（次数相同保持配置文件顺序）', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    wrapper.vm.sortByFrequency = true
    await flushPromises()
    // 频次 mock：weekly-report 5 / speech-doc 12 / meeting-list 1；pinned weekly-report 仍第一
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual([
      'weekly-report',
      'speech-doc',
      'meeting-list'
    ])
    // 取消 pinned 后纯频次降序：speech-doc(12) > weekly-report(5) > meeting-list(1)
    wrapper.vm.functions.find((f) => f.id === 'weekly-report').pinned = false
    await flushPromises()
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual([
      'speech-doc',
      'weekly-report',
      'meeting-list'
    ])
  })

  it('关闭频次模式恢复第 5 批行为（pinned 优先 + 配置文件顺序）', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    wrapper.vm.sortByFrequency = true
    await flushPromises()
    wrapper.vm.sortByFrequency = false
    await flushPromises()
    expect(wrapper.vm.filteredFunctions.map((f) => f.id)).toEqual([
      'weekly-report',
      'speech-doc',
      'meeting-list'
    ])
  })

  it('频次角标仅频次模式显示，无计数的功能项不显示角标', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    expect(wrapper.find('.ai-card-count').exists()).toBe(false)
    wrapper.vm.sortByFrequency = true
    await flushPromises()
    const counts = wrapper.findAll('.ai-card-count').map((n) => n.text())
    expect(counts).toEqual(['5 次', '12 次', '1 次'])
    // 关闭后角标消失
    wrapper.vm.sortByFrequency = false
    await flushPromises()
    expect(wrapper.find('.ai-card-count').exists()).toBe(false)
  })

  it('概览 M5 下钻：打开历史抽屉并透传时间窗与多状态集合，关闭后复位', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    const historyPanel = wrapper.findComponent(stubs.AiTaskHistoryPanel)
    expect(historyPanel.exists()).toBe(true)
    expect(historyPanel.props('visible')).toBe(false)

    // 模拟概览 M5 卡片下钻：信箱写入后由面板 watch 消费并打开抽屉
    useUiStore().pushOverviewDrillRequest('ai', { range: 'week', statuses: ['failed', 'timeout'] })
    await flushPromises()
    expect(historyPanel.props('visible')).toBe(true)
    expect(historyPanel.props('initialRange')).toBe('week')
    expect(historyPanel.props('initialStatuses')).toEqual(['failed', 'timeout'])

    // 关闭抽屉后清空入参：下次手动打开不被上次下钻筛选残留限制
    wrapper.vm.historyVisible = false
    await flushPromises()
    expect(historyPanel.props('initialRange')).toBe('')
    expect(historyPanel.props('initialStatuses')).toEqual([])
  })

  it('排序模式持久化：开关写入 localStorage，初始化读取恢复', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    expect(wrapper.vm.sortByFrequency).toBe(false)
    wrapper.vm.sortByFrequency = true
    await flushPromises()
    expect(localStorage.getItem('ai-function-sort-by-frequency')).toBe('1')
    wrapper.unmount()
    // 重新挂载：从 localStorage 恢复开启态
    const wrapper2 = createWrapper()
    await flushPromises()
    expect(wrapper2.vm.sortByFrequency).toBe(true)
    wrapper2.unmount()
  })

  // ===== b2 长描述截断 + b3 通用补答续段 / 引导兜底 =====

  it('卡片描述带 title 保留完整长文本（含换行），正文不做富文本渲染', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    const longDesc = '版本发布说明与变更日志生成流程，' + '长描述'.repeat(40) + '\n第二行说明'
    wrapper.vm.functions[0].description = longDesc
    await flushPromises()
    const desc = wrapper.findAll('.ai-card-desc')[0]
    expect(desc.attributes('title')).toBe(longDesc)
    expect(desc.text()).toBe(longDesc)
  })

  it('补答入口按会话与运行态显隐，且与既有后续段按钮并存', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    // 初始排队中且无 sessionId：隐藏
    expect(wrapper.find('.answer-bar').exists()).toBe(false)
    // 运行中：隐藏
    eventHandlers['ai-task:started']({ taskId: 'task-1' })
    await flushPromises()
    expect(wrapper.find('.answer-bar').exists()).toBe(false)
    // done 但未返回 sessionId：隐藏
    eventHandlers['ai-task:done']({ taskId: 'task-1', error: '', canceled: false })
    await flushPromises()
    expect(wrapper.find('.answer-bar').exists()).toBe(false)
    // done 且带 sessionId：显示，既有 followup-bar 同时保留
    eventHandlers['ai-task:done']({ taskId: 'task-1', sessionId: 'sess-1', error: '', canceled: false })
    await flushPromises()
    expect(wrapper.find('.answer-bar').exists()).toBe(true)
    expect(wrapper.find('.followup-bar').exists()).toBe(true)
    // 已取消（即使有 sessionId）：隐藏
    eventHandlers['ai-task:done']({ taskId: 'task-1', sessionId: 'sess-1', error: '', canceled: true })
    await flushPromises()
    expect(wrapper.find('.answer-bar').exists()).toBe(false)
  })

  it('空答案禁用提交，补答提交在途重复点击只调用一次 RunAiAnswer', async () => {
    let resolveAnswer
    runAiAnswerMock.mockImplementationOnce(() => new Promise((resolve) => { resolveAnswer = resolve }))
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    eventHandlers['ai-task:done']({ taskId: 'task-1', sessionId: 'sess-1', error: '', canceled: false })
    await flushPromises()

    const submitBtn = wrapper.find('[data-action="submit-answer"]')
    expect(submitBtn.attributes('disabled')).toBeDefined()
    await wrapper.find('.answer-bar .el-input').setValue('  版本号 v1.0.7  ')
    await flushPromises()
    expect(wrapper.find('[data-action="submit-answer"]').attributes('disabled')).toBeUndefined()

    // 第一次点击进入在途态，后续点击与直接重入都不得再发起请求
    await submitBtn.trigger('click')
    await submitBtn.trigger('click')
    await wrapper.vm.submitAnswer(wrapper.vm.tasks[0])
    expect(runAiAnswerMock).toHaveBeenCalledTimes(1)
    expect(runAiAnswerMock).toHaveBeenCalledWith('task-1', '版本号 v1.0.7')

    resolveAnswer('task-3')
    await flushPromises()
  })

  it('提交补答成功后新开任务 Tab，completion 为 none 且字段按后续段口径初始化', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    eventHandlers['ai-task:done']({ taskId: 'task-1', sessionId: 'sess-1', error: '', canceled: false })
    await flushPromises()
    await wrapper.find('.answer-bar .el-input').setValue('版本号 v1.0.7')
    await flushPromises()
    await wrapper.find('[data-action="submit-answer"]').trigger('click')
    await flushPromises()

    expect(runAiAnswerMock).toHaveBeenCalledWith('task-1', '版本号 v1.0.7')
    expect(wrapper.vm.tasks.length).toBe(2)
    const answerTask = wrapper.vm.tasks[1]
    expect(answerTask).toMatchObject({
      taskId: 'task-3',
      functionId: 'weekly-report',
      name: '生成周报 · 补答',
      prompt: '版本号 v1.0.7',
      output: '',
      outputSize: 0,
      outputFile: '',
      tableExtracted: null,
      truncated: false,
      running: false,
      queued: true,
      error: '',
      canceled: false,
      sessionId: '',
      metrics: null,
      completion: 'none',
      cwd: 'D:\\proj'
    })
    expect(answerTask.followUps).toEqual([{ id: 'confirm', label: '确认落盘', promptTemplate: '落盘' }])
    expect(wrapper.vm.activeTabId).toBe('task-3')
    expect(wrapper.vm.answerDrafts['task-1']).toBe('')
  })

  it('RunAiAnswer 失败时弹出含引导文案的错误提示，不静默失败也不新增 Tab', async () => {
    const errorSpy = vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
    runAiAnswerMock.mockRejectedValueOnce(new Error('会话已失效'))
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    eventHandlers['ai-task:done']({ taskId: 'task-1', sessionId: 'sess-1', error: '', canceled: false })
    await flushPromises()
    await wrapper.find('.answer-bar .el-input').setValue('继续')
    await flushPromises()
    await wrapper.find('[data-action="submit-answer"]').trigger('click')
    await flushPromises()

    expect(errorSpy).toHaveBeenCalledTimes(1)
    expect(errorSpy.mock.calls[0][0]).toContain('会话已失效')
    expect(errorSpy.mock.calls[0][0]).toContain('转到 AI 对话运行')
    expect(wrapper.vm.tasks.length).toBe(1)
  })

  it('卡片「转到 AI 对话运行」写入一次性信箱并切到 ai-chat，不打开功能 Tab', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    const btn = wrapper.find('[data-action="goto-ai-chat"]')
    expect(btn.exists()).toBe(true)
    await btn.trigger('click')
    await flushPromises()

    const store = useUiStore()
    expect(store.todoPromptRequest).toMatchObject({
      text: '请在正确工作目录下继续：/ab-weekly-report\n工作目录：D:\\proj'
    })
    expect(store.todoPromptRequest.seq).toBeGreaterThan(0)
    expect(store.activePanel).toBe('ai-chat')
    // @click.stop 阻断冒泡，整卡的 openFunctionTab 不触发
    expect(wrapper.vm.activeTabId).toBe('')
    expect(wrapper.findAllComponents(AiFunctionRunner).length).toBe(0)
  })

  it('纯 prompt 功能项「转到 AI 对话运行」写入提示词模板而非空命令', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    wrapper.vm.gotoAiChat({
      id: 'code-review',
      command: '',
      params: { promptTemplate: '审查 {{diff}} 并给出建议' },
      cwd: 'D:\\proj'
    })
    await flushPromises()

    const store = useUiStore()
    expect(store.todoPromptRequest.text).toContain('审查 {{diff}} 并给出建议')
    expect(store.todoPromptRequest.text).not.toContain('请在正确工作目录下继续：\n')
    expect(store.todoPromptRequest.text).toContain('工作目录：D:\\proj')
    expect(store.activePanel).toBe('ai-chat')
  })

  it('补答入口在任务失败（仍带 sessionId）时隐藏，与后续段按钮守卫一致', async () => {
    const wrapper = createWrapper()
    await flushPromises()
    await runFromCard(wrapper, 0, {})
    eventHandlers['ai-task:done']({
      taskId: 'task-1',
      sessionId: 'sess-1',
      error: '执行超时（上限 10 分钟）',
      canceled: false
    })
    await flushPromises()

    expect(wrapper.find('.answer-bar').exists()).toBe(false)
    expect(wrapper.find('.followup-bar').exists()).toBe(false)
  })
})
