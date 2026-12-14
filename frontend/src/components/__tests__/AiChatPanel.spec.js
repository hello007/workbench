import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { ElMessage, ElMessageBox, ElRadioGroup, ElRadioButton } from 'element-plus'
import AiChatPanel from '../AiChatPanel.vue'
import { useAiChatStore, useUiStore } from '../../store'
import { CMD_RUN_BTN_TITLE_NO_CWD } from '../../utils/chatMarkdown'
import { CLAUDE_BUILTIN_COMMANDS, DELEGATE_SLASH_COMMAND } from '../../constants/claudeCommands'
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
  RunChat,
  CancelChatTask,
  ListChatActiveTasks,
  RespondChatApprovalForSession,
  RespondChatSubagentQuestion,
  ListChatTemplates,
  AddChatTemplate,
  UpdateChatTemplate,
  RemoveChatTemplate,
  SaveChatSettings,
  DiscoverChatClis,
  GetDiscoveredSkills,
  RefreshDiscoveredSkills,
  OpenFileDialog,
  AddTempTodo
} from '../../../wailsjs/go/main/App'
// 断言监听器注销行为需引用 mock 本体
import { EventsOn, EventsOff, BrowserOpenURL } from '../../../wailsjs/runtime/runtime'

// Wails 事件 handler 注册表（EventsOn mock 捕获 + 返回注销闭包，对齐真实 runtime 行为）
const eventHandlers = {}
const offClosures = []
vi.mock('../../../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn((name, cb) => {
    eventHandlers[name] = cb
    const off = vi.fn(() => { delete eventHandlers[name] })
    offClosures.push(off)
    return off
  }),
  EventsOff: vi.fn(),
  BrowserOpenURL: vi.fn()
}))

vi.mock('element-plus', async () => {
  const actual = await vi.importActual('element-plus')
  return {
    ...actual,
    ElMessage: {
      error: vi.fn(),
      success: vi.fn(),
      warning: vi.fn(),
      info: vi.fn()
    },
    ElMessageBox: {
      confirm: vi.fn(),
      // W6 会话切换收起展示中弹窗用（真实 EP 的 ElMessageBox.close 关闭当前唯一实例）
      close: vi.fn()
    }
  }
})

vi.mock('../../../wailsjs/go/main/App', () => ({
  AddTempTodo: vi.fn(() => Promise.resolve({ id: 'todo-new', text: '', tags: [], createdAt: 0, completedAt: null })),
  GetClaudeDefaultModel: vi.fn(() => Promise.resolve('')),
  ListChatDirectories: vi.fn(() => Promise.resolve([
    { id: 'chatdir-1', path: 'D:\\workspace\\very-long-projects\\demo-projects\\alpha', displayName: '项目管理', sortOrder: 0, createdAt: 1000 },
    { id: 'chatdir-2', path: 'C:\\work\\server', displayName: 'server', sortOrder: 1, createdAt: 2000 }
  ])),
  AddChatDirectory: vi.fn(() => Promise.resolve({
    id: 'chatdir-9', path: 'D:\\new\\dir', displayName: 'dir', sortOrder: 2, createdAt: 3000
  })),
  UpdateChatDirectory: vi.fn(() => Promise.resolve()),
  RemoveChatDirectory: vi.fn(() => Promise.resolve()),
  ReorderChatDirectories: vi.fn(() => Promise.resolve()),
  ListChatSessions: vi.fn(() => Promise.resolve([
    // 后端按最近活跃降序：首个 = 最近更新
    { id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p', createdAt: 2, updatedAt: 200 },
    { id: 'chatsession-old', directoryId: 'chatdir-1', title: '旧会话', cwd: 'D:\\p', createdAt: 1, updatedAt: 100 }
  ])),
  CreateChatSession: vi.fn(() => Promise.resolve({
    id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300
  })),
  GetChatSession: vi.fn((id) => Promise.resolve({
    id, directoryId: 'chatdir-1', title: id === 'chatsession-new' ? '最近会话' : '旧会话', cwd: 'D:\\p', createdAt: 1, updatedAt: 100,
    contextTokens: 46000,
    messages: [
      { role: 'user', content: '第一问', timestamp: 1, taskId: 't1' },
      { role: 'assistant', content: '# 结论\n\n**要点一**\n\n```bash\nfmt.Println("hi")\n```', timestamp: 2, taskId: 't1' }
    ]
  })),
  // 单仓库状态快照（GetRepoStatus）：当前无前端消费方（对话状态栏精简版已移除
  // 分支段），保留 mock 防组件回归引入时缺 mock
  GetRepoStatus: vi.fn(() => Promise.resolve({
    path: 'D:\\p', name: 'p', branch: 'feature/ctx', dirty: true, ahead: 1, behind: 0,
    hasUpstream: true, detached: false, isRepo: true
  })),
  DeleteChatSession: vi.fn(() => Promise.resolve()),
  UpdateChatSessionTitle: vi.fn(() => Promise.resolve()),
  RunChat: vi.fn(() => Promise.resolve('chattask-1')),
  CancelChatTask: vi.fn(() => Promise.resolve(true)),
  ListChatActiveTasks: vi.fn(() => Promise.resolve([])),
  RespondChatApproval: vi.fn(() => Promise.resolve()),
  RespondChatApprovalForSession: vi.fn(() => Promise.resolve()),
  RespondChatSubagentQuestion: vi.fn(() => Promise.resolve()),
  GetChatTaskState: vi.fn(() => Promise.resolve(null)),
  ListChatTemplates: vi.fn(() => Promise.resolve([
    { id: 'tpl-dir', scope: 'directory', directoryId: 'chatdir-1', name: '目录模板', content: '目录模板内容' },
    { id: 'tpl-global', scope: 'global', directoryId: '', name: '全局模板', content: '全局模板内容' }
  ])),
  AddChatTemplate: vi.fn(() => Promise.resolve({ id: 'tpl-new', scope: 'directory', directoryId: 'chatdir-1', name: 'n', content: 'c' })),
  UpdateChatTemplate: vi.fn(() => Promise.resolve()),
  RemoveChatTemplate: vi.fn(() => Promise.resolve()),
  GetChatSettings: vi.fn(() => Promise.resolve({ permissionMode: 'default', modelName: '', launcher: '' })),
  SaveChatSettings: vi.fn(() => Promise.resolve()),
  DiscoverChatClis: vi.fn(() => Promise.resolve([
    { name: 'claude', path: 'C:\\tools\\claude.cmd' },
    { name: 'myai', path: 'C:\\tools\\myai.cmd' }
  ])),
  // 已装 skill 发现（/ 斜杠补全弹层数据源）：五条混合 fixture——user 恒可用、
  // project 匹配会话 cwd（D:\p）/不匹配各一条、plugin 空 cwd（用户级安装）恒可用 /
  // 绑定会话 cwd 各一条，覆盖 availableDiscoveredSkills 的会话级过滤
  GetDiscoveredSkills: vi.fn(() => Promise.resolve([
    { name: 'drawio', description: '画图工具', command: '/drawio', cwd: '', source: 'user', sourceDir: 'C:/h/.claude/skills/drawio', plugin: '' },
    { name: 'release', description: '发版流程', command: '/release', cwd: 'D:\\p', source: 'project', sourceDir: 'D:/p/.claude/skills/release', plugin: '' },
    { name: 'other', description: '别处项目级', command: '/other', cwd: 'C:\\other', source: 'project', sourceDir: 'C:/other/.claude/skills/other', plugin: '' },
    { name: 'agree-slides', description: '幻灯片', command: '/ab-office:agree-slides', cwd: '', source: 'plugin', sourceDir: 'C:/cache/ab-office/skills/agree-slides', plugin: 'ab-office' },
    { name: 'bound', description: '绑定目录插件', command: '/pplug:bound', cwd: 'D:\\p', source: 'plugin', sourceDir: 'C:/cache/pplug/skills/bound', plugin: 'pplug' }
  ])),
  RefreshDiscoveredSkills: vi.fn(() => Promise.resolve([
    { name: 'drawio2', description: '画图工具2', command: '/drawio2', cwd: '', source: 'user', sourceDir: 'C:/h/.claude/skills/drawio2', plugin: '' }
  ])),
  OpenFileDialog: vi.fn(() => Promise.resolve(''))
}))

vi.mock('../../../utils/debug', () => ({
  debug: { log: vi.fn(), error: vi.fn(), warn: vi.fn() }
}))

const defaultStubs = {
  'el-button': { template: '<button v-bind="$attrs"><slot /></button>' },
  'el-icon': { template: '<i><slot /></i>' },
  // el-input stub：单根动态组件区分 textarea/input，透传 $attrs（keydown 监听
  // 经 $attrs 落在原生元素上），暴露 focus()/select()/input 与真实组件对齐
  'el-input': {
    template: `<component
      :is="type === 'textarea' ? 'textarea' : 'input'"
      ref="el"
      :value="modelValue"
      v-bind="$attrs"
      @input="$emit('update:modelValue', $event.target.value)"
    />`,
    props: ['modelValue', 'placeholder', 'disabled', 'type'],
    emits: ['update:modelValue'],
    computed: {
      input() { return this.$refs.el }
    },
    methods: {
      focus() { this.$refs.el && this.$refs.el.focus && this.$refs.el.focus() },
      select() { this.$refs.el && this.$refs.el.select && this.$refs.el.select() }
    }
  },
  'el-form': { template: '<form><slot /></form>' },
  'el-form-item': { template: '<div><slot /></div>', props: ['label'] },
  'el-dialog': {
    // data-width 透出 width attribute（stub 不声明该 prop，落入 $attrs），供弹窗尺寸分档断言
    template: '<div v-if="modelValue" class="el-dialog" :data-width="$attrs.width"><slot /><slot name="footer" /></div>',
    props: ['modelValue'],
    emits: ['update:modelValue']
  },
  'el-empty': { template: '<div class="el-empty">{{ description }}</div>', props: ['description', 'imageSize'] },
  // el-dropdown stub：经 provide 向后代 el-dropdown-item 下发命令派发函数，
  // 使下拉项可 DOM 点击触发 @command（对齐真实 EP 组件的 item 点击行为）
  'el-dropdown': {
    template: '<div class="el-dropdown"><slot /><slot name="dropdown" /></div>',
    emits: ['command'],
    provide() {
      return { __dropdownCommand: (cmd) => this.$emit('command', cmd) }
    }
  },
  'el-dropdown-menu': { template: '<div class="el-dropdown-menu"><slot /></div>' },
  'el-dropdown-item': {
    template: '<div class="el-dropdown-item" :class="{ \'is-disabled\': disabled }" @click="onClick"><slot /></div>',
    props: ['command', 'disabled', 'divided'],
    inject: { __dropdownCommand: { default: null } },
    methods: {
      onClick() {
        if (this.disabled) return
        if (this.__dropdownCommand) this.__dropdownCommand(this.command)
      }
    }
  },
  'el-select': {
    template: '<select :value="modelValue" @change="onChange"><slot /></select>',
    props: ['modelValue', 'placeholder', 'size', 'filterable', 'allowCreate', 'defaultFirstOption'],
    emits: ['update:modelValue', 'change'],
    methods: {
      onChange(e) {
        this.$emit('update:modelValue', e.target.value)
        this.$emit('change', e.target.value)
      }
    }
  },
  'el-option': { template: '<option :value="value">{{ label }}</option>', props: ['value', 'label'] },
  'el-tooltip': { template: '<div><slot /></div>', props: ['content', 'placement'] },
  'el-tag': { template: '<span class="el-tag"><slot /></span>', props: ['size', 'type'] },
  // el-radio-group 不 stub：权限模式分段组走真 EP 组件（createWrapper 已全局注册
  // ElRadioGroup/ElRadioButton，group 的 v-model 事件链路 stub 无法模拟；stub 会
  // 截断 provide 上下文致真 radio-button 改值失效）。el-radio（模板弹窗 scope 选择）
  // 无交互断言，保留 stub 简化渲染
  'el-radio': { template: '<label><slot /></label>', props: ['value', 'disabled'] },
  Folder: { template: '<span>folder</span>' },
  Delete: { template: '<span>del</span>' },
  Plus: { template: '<span>plus</span>' },
  Edit: { template: '<span>edit</span>' },
  ChatDotRound: { template: '<span>chat</span>' },
  ArrowDown: { template: '<span>arrow-down</span>' },
  ChatLineRound: { template: '<span>chat-line</span>' },
  Document: { template: '<span>doc</span>' },
  Setting: { template: '<span>setting</span>' },
  Position: { template: '<span>position</span>' },
  VideoPause: { template: '<span>pause</span>' },
  Memo: { template: '<span>memo</span>' }
}

// 列表数据经 aiChat store（onMounted loadChatDirectories 驱动），mount 后统一 flushPromises。
function createWrapper() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const wrapper = mount(AiChatPanel, {
    // 权限模式分段组用真 EP 组件（radio-button 的 group v-model 链路 stub 难以模拟，
    // 真组件点击即改 modelValue）；其余组件仍走 defaultStubs 简化渲染
    global: {
      plugins: [pinia],
      stubs: defaultStubs,
      components: { ElRadioGroup, ElRadioButton }
    }
  })
  return wrapper
}

// 选中第一个目录的标准前置（走真实点击路径，触发 watch 加载会话与模板）
async function selectFirstDirectory(wrapper) {
  await wrapper.findAll('.chat-dir-item')[0].trigger('click')
  await flushPromises()
}

describe('AiChatPanel.vue', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
    for (const k of Object.keys(eventHandlers)) delete eventHandlers[k]
    offClosures.length = 0
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  describe('目录列表渲染', () => {
    it('挂载即加载目录并渲染列表项（显示名 + 短路径）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      expect(ListChatDirectories).toHaveBeenCalled()

      const items = wrapper.findAll('.chat-dir-item')
      expect(items.length).toBe(2)
      const names = wrapper.findAll('.chat-dir-name')
      expect(names[0].text()).toBe('项目管理')
      expect(names[1].text()).toBe('server')
    })

    it('长路径折叠为短路径展示（title 保留全路径）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      const paths = wrapper.findAll('.chat-dir-path')
      expect(paths[0].text()).toBe('.../demo-projects/alpha')
      expect(paths[1].text()).toBe('C:\\work\\server')
    })

    it('空列表显示空态与右键添加提示', async () => {
      ListChatDirectories.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      expect(wrapper.find('.chat-dirs-empty').exists()).toBe(true)
      expect(wrapper.find('.chat-dirs-hint').exists()).toBe(true)
      expect(wrapper.findAll('.chat-dir-item').length).toBe(0)
    })
  })

  describe('目录项交互', () => {
    it('点击目录项置选中态（is-active）并渲染右侧对话区工具条', async () => {
      wrapper = createWrapper()
      await flushPromises()

      const items = wrapper.findAll('.chat-dir-item')
      expect(items[0].classes()).not.toContain('is-active')
      await items[0].trigger('click')
      await flushPromises()

      const store = useAiChatStore()
      expect(store.selectedChatDirectoryId).toBe('chatdir-1')
      expect(wrapper.findAll('.chat-dir-item')[0].classes()).toContain('is-active')
      // 对话区渲染：会话下拉默认选中最近更新会话
      expect(wrapper.find('.chat-toolbar').exists()).toBe(true)
      expect(wrapper.find('.session-btn-label').text()).toBe('最近会话')
    })

    it('未选中时右侧占位文案为引导语', async () => {
      ListChatDirectories.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      expect(wrapper.find('.chat-main-empty').text()).toContain('从左侧选择目录开始')
    })

    it('确认后移除目录项并提示成功', async () => {
      ElMessageBox.confirm.mockResolvedValueOnce()
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.find('.chat-dir-remove').trigger('click')
      await flushPromises()

      expect(ElMessageBox.confirm).toHaveBeenCalled()
      expect(RemoveChatDirectory).toHaveBeenCalledWith('chatdir-1')
      expect(ElMessage.success).toHaveBeenCalledWith('已移除')
    })

    it('取消确认不移除目录项', async () => {
      ElMessageBox.confirm.mockRejectedValueOnce('cancel')
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.find('.chat-dir-remove').trigger('click')
      await flushPromises()

      expect(RemoveChatDirectory).not.toHaveBeenCalled()
    })

    it('移除目录确认文案如实说明历史会话不可达', async () => {
      ElMessageBox.confirm.mockResolvedValueOnce()
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.find('.chat-dir-remove').trigger('click')

      expect(ElMessageBox.confirm).toHaveBeenCalledWith(
        expect.stringContaining('历史会话'),
        '移除目录',
        expect.objectContaining({ type: 'warning' })
      )
    })

    it('移除失败走 handleError 报错提示', async () => {
      ElMessageBox.confirm.mockResolvedValueOnce()
      RemoveChatDirectory.mockRejectedValueOnce({ message: '目录项不存在' })
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.find('.chat-dir-remove').trigger('click')
      await flushPromises()

      expect(ElMessage.error).toHaveBeenCalledWith('移除失败: 目录项不存在')
    })

    it('拖拽结束按新序持久化排序', async () => {
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.vm.$.setupState.onDragEnd()
      expect(ReorderChatDirectories).toHaveBeenCalledWith(['chatdir-1', 'chatdir-2'])
    })

    it('排序保存失败回滚本地顺序并报错', async () => {
      ReorderChatDirectories.mockRejectedValueOnce({ message: '磁盘已满' })
      wrapper = createWrapper()
      await flushPromises()

      const state = wrapper.vm.$.setupState
      // 模拟拖拽后的本地新序（chatdir-2 拖到最前）
      state.localDirs = [
        { id: 'chatdir-2', path: 'C:\\work\\server', displayName: 'server', sortOrder: 1, createdAt: 2000 },
        { id: 'chatdir-1', path: 'D:\\workspace\\very-long-projects\\demo-projects\\alpha', displayName: '项目管理', sortOrder: 0, createdAt: 1000 }
      ]
      await state.onDragEnd()
      await flushPromises()

      // 持久化失败：本地顺序回滚为 store 真实顺序，不停留在未保存的拖拽结果
      expect(state.localDirs.map(d => d.id)).toEqual(['chatdir-1', 'chatdir-2'])
      expect(ElMessage.error).toHaveBeenCalledWith('排序保存失败: 磁盘已满')
    })

    it('重命名：DOM 路径点击编辑图标，对话框预填当前名，提交后调 UpdateChatDirectory 并关闭', async () => {
      wrapper = createWrapper()
      await flushPromises()

      await wrapper.findAll('.chat-dir-edit')[0].trigger('click')
      const dialog = wrapper.find('.el-dialog')
      expect(dialog.exists()).toBe(true)
      // 显示名输入框预填当前名（第 2 个 input，第 1 个为禁用的当前路径）
      const inputs = dialog.findAll('input')
      expect(inputs[1].element.value).toBe('项目管理')
      await inputs[1].setValue('新名')

      const okBtn = dialog.findAll('button').find(b => b.text() === '确定')
      await okBtn.trigger('click')
      await flushPromises()

      expect(UpdateChatDirectory).toHaveBeenCalledWith('chatdir-1', '新名')
      expect(ElMessage.success).toHaveBeenCalledWith('重命名成功')
      expect(wrapper.find('.el-dialog').exists()).toBe(false)
    })

    it('重命名：空名 warning 不调后端', async () => {
      wrapper = createWrapper()
      await flushPromises()

      wrapper.vm.$.setupState.renameTarget = { id: 'chatdir-1', path: 'D:\\a', displayName: '项目管理' }
      wrapper.vm.$.setupState.renameName = '   '
      await wrapper.vm.$.setupState.handleRename()

      expect(ElMessage.warning).toHaveBeenCalledWith('请输入显示名')
      expect(UpdateChatDirectory).not.toHaveBeenCalled()
    })
  })

  describe('添加目录对话框', () => {
    it('点击「添加目录」打开对话框，填表提交成功后关闭并刷新列表（DOM 路径）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      expect(wrapper.find('.el-dialog').exists()).toBe(false)

      await wrapper.find('.panel-actions button').trigger('click')
      expect(wrapper.find('.el-dialog').exists()).toBe(true)

      const inputs = wrapper.findAll('.el-dialog input')
      await inputs[0].setValue('D:\\new\\dir')
      await inputs[1].setValue('项目管理')
      const okBtn = wrapper.findAll('.el-dialog button').find(b => b.text() === '确定')
      await okBtn.trigger('click')
      await flushPromises()

      expect(AddChatDirectory).toHaveBeenCalledWith('D:\\new\\dir', '项目管理')
      expect(ElMessage.success).toHaveBeenCalledWith('已添加「dir」')
      expect(wrapper.find('.el-dialog').exists()).toBe(false)
    })

    it('路径为空时 warning 提示且不调后端', async () => {
      wrapper = createWrapper()
      await flushPromises()

      wrapper.vm.$.setupState.addForm.path = '   '
      await wrapper.vm.$.setupState.handleAdd()

      expect(ElMessage.warning).toHaveBeenCalledWith('请输入目录路径')
      expect(AddChatDirectory).not.toHaveBeenCalled()
    })

    it('重复路径 info 提示且不调后端', async () => {
      wrapper = createWrapper()
      await flushPromises()

      wrapper.vm.$.setupState.addForm.path = 'd:/WORKSPACE/VERY-LONG-PROJECTS/DEMO-PROJECTS/ALPHA'
      await wrapper.vm.$.setupState.handleAdd()

      expect(ElMessage.info).toHaveBeenCalledWith('该目录已在常用目录列表中')
      expect(AddChatDirectory).not.toHaveBeenCalled()
    })

    it('后端报错走 handleError 提示且对话框保持打开', async () => {
      AddChatDirectory.mockRejectedValueOnce({ message: '目录不存在: x' })
      wrapper = createWrapper()
      await flushPromises()

      // 先打开对话框再提交，报错后应保持打开不误关
      wrapper.vm.$.setupState.addDialogVisible = true
      wrapper.vm.$.setupState.addForm.path = 'D:\\bad'
      await wrapper.vm.$.setupState.handleAdd()
      await flushPromises()

      expect(ElMessage.error).toHaveBeenCalledWith('添加失败: 目录不存在: x')
      expect(wrapper.vm.$.setupState.addDialogVisible).toBe(true)
    })
  })

  describe('会话管理', () => {
    it('选中目录后加载会话列表并默认选中最近更新会话，消息气泡渲染', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(ListChatSessions).toHaveBeenCalledWith('chatdir-1')
      // 气泡：1 条 user + 1 条 assistant
      expect(wrapper.findAll('.chat-msg-row.user').length).toBe(1)
      const assistantRows = wrapper.findAll('.chat-msg-row.assistant')
      expect(assistantRows.length).toBe(1)
      // assistant markdown 渲染：标题与代码块
      expect(assistantRows[0].find('.chat-msg-md h1').exists()).toBe(true)
      expect(assistantRows[0].find('.chat-msg-md strong').text()).toBe('要点一')
      expect(assistantRows[0].find('.chat-msg-md pre.hljs').exists()).toBe(true)
    })

    it('空消息会话显示输入引导空态', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '空会话', cwd: 'D:\\p',
        createdAt: 1, updatedAt: 100, messages: []
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.find('.chat-messages-empty').exists()).toBe(true)
      expect(wrapper.find('.chat-messages-empty').text()).toContain('输入需求开始对话')
    })

    it('目录无会话时空态提示新建会话', async () => {
      ListChatSessions.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.find('.chat-messages-empty').text()).toContain('新建会话')
    })

    it('会话下拉 DOM 点击切换会话并加载对应消息', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      GetChatSession.mockClear()

      const item = wrapper.findAll('.session-menu .el-dropdown-item')
        .find(w => w.text().includes('旧会话'))
      await item.trigger('click')
      await flushPromises()

      expect(GetChatSession).toHaveBeenCalledWith('chatsession-old')
      expect(useAiChatStore().selectedChatSessionId).toBe('chatsession-old')
    })

    it('新建会话调 CreateChatSession 并选中新会话', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 建会话后重载列表：mock 固定返回 2 条 + created 不在列表，
      // 手动注入重载返回让选中链路完整
      CreateChatSession.mockImplementationOnce(async () => {
        ListChatSessions.mockResolvedValueOnce([
          { id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300 },
          { id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p', createdAt: 2, updatedAt: 200 }
        ])
        return { id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300 }
      })
      await wrapper.vm.$.setupState.handleNewSession()
      await flushPromises()

      expect(CreateChatSession).toHaveBeenCalledWith(
        'chatdir-1', '', 'D:\\workspace\\very-long-projects\\demo-projects\\alpha'
      )
      expect(useAiChatStore().selectedChatSessionId).toBe('chatsession-created')
    })

    it('删除当前会话：确认后调 DeleteChatSession', async () => {
      ElMessageBox.confirm.mockResolvedValueOnce()
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.vm.$.setupState.handleDeleteSession()
      await flushPromises()

      expect(ElMessageBox.confirm).toHaveBeenCalled()
      expect(DeleteChatSession).toHaveBeenCalledWith('chatsession-new')
      expect(ElMessage.success).toHaveBeenCalledWith('会话已删除')
    })

    it('删除会话取消确认不调后端', async () => {
      ElMessageBox.confirm.mockRejectedValueOnce('cancel')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.vm.$.setupState.handleDeleteSession()
      await flushPromises()

      expect(DeleteChatSession).not.toHaveBeenCalled()
    })

    it('会话下拉项渲染标题与更新时间', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const titles = wrapper.findAll('.session-menu .session-menu-title')
      expect(titles.length).toBe(2)
      expect(titles[0].text()).toBe('最近会话')
      expect(wrapper.findAll('.session-menu .session-menu-time')[0].text()).not.toBe('')
    })
  })

  describe('输入与发送', () => {
    it('输入框默认 6 行且已去除 autosize（固定 rows + 原生拖拽调高）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const ta = wrapper.find("textarea.chat-input")
      expect(ta.element.rows).toBe(6)
      // autosize 若未移除会经 stub $attrs 透传为 DOM attribute（其 JS 接管高度与原生 resize 冲突）
      expect(ta.element.getAttribute('autosize')).toBe(null)
      // 拖拽调高是 CSS resize:vertical 的 DOM 临时态（仅会话内有效），不持久化、不入会话快照，无断言支撑
    })

    it('Enter 发送：RunChat 以当前配置调用，输入框清空，乐观 user 气泡出现', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const ta = wrapper.find("textarea.chat-input")
      await ta.setValue('帮我看看这个项目')
      await ta.trigger('keydown.enter')
      await flushPromises()

      expect(RunChat).toHaveBeenCalledWith('chatsession-new', '帮我看看这个项目', 'default', '')
      expect(wrapper.vm.$.setupState.inputText).toBe('')
      // RunChat resolve 即运行态：状态行显示生成中而非排队等待（F2 回归）
      expect(wrapper.find('.chat-input-status').text()).toContain('回复生成中')
      // 基准 1 条 user + 乐观 1 条
      expect(wrapper.findAll('.chat-msg-row.user').length).toBe(2)
      // 流式 assistant 气泡出现
      expect(wrapper.find('.chat-msg-bubble.is-streaming').exists()).toBe(true)
      // 停止按钮出现（发送按钮切换）
      expect(wrapper.find('.chat-stop-btn').exists()).toBe(true)
    })

    it('Shift+Enter 换行不发送', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const ta = wrapper.find("textarea.chat-input")
      await ta.setValue('第一行')
      await ta.trigger('keydown', { key: 'Enter', shiftKey: true })

      expect(RunChat).not.toHaveBeenCalled()
    })

    it('中文 IME 组合输入的 Enter（isComposing）不发送', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const ta = wrapper.find("textarea.chat-input")
      await ta.setValue('nihao')
      // 构造 isComposing=true 的 keydown 模拟 IME 选词确认（普通 Event 实例可直赋属性）
      const evt = new Event('keydown', { bubbles: true, cancelable: true })
      evt.key = 'Enter'
      evt.isComposing = true
      ta.element.dispatchEvent(evt)
      await flushPromises()

      expect(RunChat).not.toHaveBeenCalled()
      // 输入保留，未被当作消息发送清空
      expect(ta.element.value).toBe('nihao')
    })

    it('空文本点击发送按钮 warning 且不调后端', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.find('.chat-send-btn').trigger('click')
      expect(ElMessage.warning).toHaveBeenCalledWith('请输入对话内容')
      expect(RunChat).not.toHaveBeenCalled()
    })

    it('权限与模型配置随发送参数传递', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const store = useAiChatStore()
      await store.saveChatSettings('acceptEdits', 'opus', '')
      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      expect(RunChat).toHaveBeenCalledWith('chatsession-new', 'hi', 'acceptEdits', 'opus')
    })

    it('无会话时直接输入自动新建会话再发送', async () => {
      ListChatSessions.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      CreateChatSession.mockImplementationOnce(async () => {
        ListChatSessions.mockResolvedValueOnce([
          { id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300 }
        ])
        return { id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300 }
      })
      wrapper.vm.$.setupState.inputText = '第一句'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      expect(CreateChatSession).toHaveBeenCalled()
      expect(RunChat).toHaveBeenCalledWith('chatsession-created', '第一句', 'default', '')
      // 建会话触发的草稿 watch（null→created）会把已捕获的原文存入空串键，
      // 发送成功须一并清除，防切回无会话态时已发送内容作为草稿复活
      expect(wrapper.vm.$.setupState.chatDrafts.get('')).toBeUndefined()
    })

    it('首发建会话挂起期间重复发送被忽略（防双击双会话双发）', async () => {
      ListChatSessions.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 建会话请求挂起：模拟后端延迟
      let resolveCreate
      CreateChatSession.mockImplementationOnce(
        () => new Promise((r) => { resolveCreate = r })
      )
      wrapper.vm.$.setupState.inputText = '第一句'
      const first = wrapper.vm.$.setupState.handleSend()
      const second = wrapper.vm.$.setupState.handleSend() // 挂起期间重入
      resolveCreate({ id: 'chatsession-created', directoryId: 'chatdir-1', title: '新会话', cwd: 'D:\\p', createdAt: 3, updatedAt: 300 })
      await Promise.all([first, second])
      await flushPromises()

      expect(CreateChatSession).toHaveBeenCalledTimes(1)
      expect(RunChat).toHaveBeenCalledTimes(1)
    })

    it('发送失败走 handleError 且输入保留', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      RunChat.mockRejectedValueOnce({ code: 'E_CHAT_IN_PROGRESS', message: '该会话有对话进行中' })
      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      // 预期拒绝类走 warning（handleError 分流）
      expect(ElMessage.warning).toHaveBeenCalledWith('该会话有对话进行中')
      expect(wrapper.vm.$.setupState.inputText).toBe('hi')
    })

    it('输入草稿按会话隔离：切走保存、切入恢复', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 会话 a（chatsession-new）输入草稿
      wrapper.vm.$.setupState.inputText = '会话A的草稿'
      // 切到会话 b（chatsession-old）：输入框清空
      await wrapper.vm.$.setupState.handleSelectSession('chatsession-old')
      await flushPromises()
      expect(wrapper.vm.$.setupState.inputText).toBe('')

      // 切回会话 a：草稿恢复
      await wrapper.vm.$.setupState.handleSelectSession('chatsession-new')
      await flushPromises()
      expect(wrapper.vm.$.setupState.inputText).toBe('会话A的草稿')
    })

    it('发送成功后清当前会话草稿（切走再切回不复活）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '待发送内容'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      expect(wrapper.vm.$.setupState.inputText).toBe('')
      // 强断言：发送成功立即清草稿 Map（不依赖切换时 inputText='' 的覆盖写回，
      // 后者会掩盖 delete 缺失使本用例恒真）
      expect(wrapper.vm.$.setupState.chatDrafts.get('chatsession-new')).toBeUndefined()

      // 切走再切回：草稿不应复活（发送成功已清）
      await wrapper.vm.$.setupState.handleSelectSession('chatsession-old')
      await flushPromises()
      await wrapper.vm.$.setupState.handleSelectSession('chatsession-new')
      await flushPromises()
      expect(wrapper.vm.$.setupState.inputText).toBe('')
    })

    it('停止按钮调 CancelChatTask', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.find('.chat-stop-btn').trigger('click')
      await flushPromises()
      expect(CancelChatTask).toHaveBeenCalledWith('chattask-1')
    })
  })

  describe('流式事件与在途恢复', () => {
    it('chat-task:output 增量追加流式气泡，done 后定型重载', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '测试流式'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '部分回复' })
      await flushPromises()
      expect(wrapper.find('.chat-msg-bubble.is-streaming').text()).toContain('部分回复')

      await eventHandlers['chat-task:done']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new', reply: '全文回复', exitCode: 0
      })
      await flushPromises()

      expect(wrapper.find('.chat-msg-bubble.is-streaming').exists()).toBe(false)
      // 定型：GetChatSession 重载（mock 返回基准 2 条消息）
      expect(wrapper.findAll('.chat-msg-row').length).toBe(2)
      // 发送按钮恢复
      expect(wrapper.find('.chat-send-btn').exists()).toBe(true)
    })

    it('子会话归属标签与 unknown 恢复占位：补发帧不推进状态，标签与回复保留', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '测试子会话'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      // 事件实际归属会话与父会话不同 → 流式气泡显示来源标签（P0 运行时投影）
      eventHandlers['chat-task:output']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new',
        sessionId: 'child-session-1', workState: 'running', text: '子会话回复', eventSeq: 3
      })
      await flushPromises()
      expect(wrapper.find('.chat-subagent-tag').text()).toContain('child-session-1')
      expect(wrapper.find('.chat-subagent-tag').attributes('data-session-id')).toBe('child-session-1')
      expect(wrapper.find('.chat-subagent-tag').attributes('data-parent-session-id')).toBe('chatsession-new')
      expect(wrapper.find('.chat-msg-bubble.is-streaming').text()).toContain('子会话回复')

      // 恢复查无 → unknown 不清态；同序号的补发帧被 eventSeq 守卫忽略
      ListChatActiveTasks.mockResolvedValueOnce([])
      await wrapper.vm.$.setupState.aiChatStore.restoreChatTaskState()
      await flushPromises()
      expect(wrapper.find('.chat-unknown-hint').exists()).toBe(true)
      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '补发增量', eventSeq: 3 })
      await flushPromises()
      expect(wrapper.find('.chat-msg-bubble.is-streaming').text()).not.toContain('补发增量')
      expect(wrapper.find('.chat-subagent-tag').text()).toContain('child-session-1')
    })

    it('状态条 workState 真相源：requires_action 显示等待工具授权', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '需要审批'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      expect(wrapper.find('.chat-input-status').text()).toContain('回复生成中')

      eventHandlers['chat-task:started']({ taskId: 'chattask-1', workState: 'requires_action', eventSeq: 1 })
      await flushPromises()
      expect(wrapper.find('.chat-input-status').text()).toContain('等待工具授权')
    })

    it('子会话按 sessionId 分桶：同来源气泡连续，组首仅渲染一个来源标题', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '子会话分组'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      eventHandlers['chat-task:output']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new', sessionId: 'child-A',
        workState: 'running', text: 'A1', eventSeq: 1
      })
      await flushPromises()

      // 另一来源的新轮次：即使事件交错到达，展示层仍按来源分桶连续排列
      RunChat.mockResolvedValueOnce('chattask-2')
      wrapper.vm.$.setupState.inputText = '第二条'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      eventHandlers['chat-task:output']({
        taskId: 'chattask-2', chatSessionId: 'chatsession-new', sessionId: 'child-B',
        workState: 'running', text: 'B1', eventSeq: 1
      })
      eventHandlers['chat-task:output']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new', sessionId: 'child-A',
        workState: 'running', text: 'A2', eventSeq: 2
      })
      await flushPromises()

      const labels = wrapper.findAll('.chat-subagent-group-label')
      expect(labels.length).toBe(2)
      expect(labels[0].text()).toContain('child-A')
      expect(labels[0].attributes('data-session-id')).toBe('child-A')
      expect(labels[0].attributes('data-parent-session-id')).toBe('chatsession-new')
      expect(labels[1].text()).toContain('child-B')
      expect(labels[1].attributes('data-session-id')).toBe('child-B')
      const texts = wrapper.findAll('.chat-msg-bubble.is-streaming').map(b => b.text())
      // 同一来源的两条更新落在同一气泡（按 taskId 对号），不同来源的气泡按分组顺序排列
      expect(texts).toHaveLength(2)
      expect(texts[0]).toContain('child-A')
      expect(texts[0].indexOf('A1')).toBeLessThan(texts[0].indexOf('A2'))
      expect(texts[1]).toContain('child-B')
      expect(texts[1]).toContain('B1')
    })

    it('子任务成本只在子会话卡片显示，父消息不呈现', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '委派子任务'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      // 子轮次 done：事件投影父会话、实际归属子会话，成本随结果返回
      await eventHandlers['chat-task:done']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new',
        sessionId: 'child-cost-1', requestId: 'req-cost',
        reply: '子回复', costUsd: 0.75
      })
      await flushPromises()

      const costs = wrapper.findAll('.chat-subagent-cost')
      expect(costs).toHaveLength(1)
      expect(costs[0].text()).toContain('$0.75')
      expect(costs[0].attributes('data-cost-usd')).toBe('0.75')
      expect(wrapper.find('.chat-subagent-tag').text()).toContain('child-cost-1')
      // 父会话消息来自历史加载，不带成本标签也不显示该数值
      const parentRows = wrapper.findAll('.chat-msg-row').filter(row => !row.find('.chat-subagent-tag').exists())
      expect(parentRows.length).toBeGreaterThan(0)
      expect(parentRows.some(row => row.text().includes('$0.75'))).toBe(false)
    })

    it('markdown 链接点击被拦截：外链经 BrowserOpenURL 打开且不触发 webview 导航', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
        createdAt: 1, updatedAt: 100,
        messages: [
          { role: 'assistant', content: '看 [文档](https://example.com/doc) 与 [相对](./notes.md)', timestamp: 2 }
        ]
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 拦截处理器在执行后会 stopPropagation，故在同容器（.chat-msg-md）上
      // 后置注册监听（同元素监听按注册序执行，晚于 Vue 处理器）读取 defaultPrevented
      let clickDefaultPrevented = null
      wrapper.find('.chat-msg-md').element.addEventListener('click', (e) => {
        clickDefaultPrevented = e.defaultPrevented
      })

      const links = wrapper.findAll('.chat-msg-md a')
      expect(links.length).toBe(2)

      // 外部链接：阻止默认导航 + 交系统浏览器打开
      await links[0].trigger('click')
      expect(BrowserOpenURL).toHaveBeenCalledWith('https://example.com/doc')
      expect(clickDefaultPrevented).toBe(true)

      // 相对链接：仅阻止导航（对话场景无应用内跳转语义），不交系统浏览器
      await links[1].trigger('click')
      expect(BrowserOpenURL).toHaveBeenCalledTimes(1)
      expect(clickDefaultPrevented).toBe(true)
    })

    it('用户上翻离开底部时暂停自动跟随，滚回底部附近恢复', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const el = wrapper.find('.chat-messages').element
      // jsdom 无布局：注入滚动度量（视口 400，内容 1000）
      Object.defineProperty(el, 'scrollHeight', { value: 1000, configurable: true })
      Object.defineProperty(el, 'clientHeight', { value: 400, configurable: true })

      // 用户上翻至距底 500px（> 40 阈值）→ 暂停跟随
      el.scrollTop = 100
      await wrapper.find('.chat-messages').trigger('scroll')

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      // 新消息到达但用户已上翻：不强制拽回底部
      expect(el.scrollTop).toBe(100)

      // 滚回底部附近（距底 10px ≤ 阈值）→ 恢复跟随
      el.scrollTop = 590
      await wrapper.find('.chat-messages').trigger('scroll')

      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '增量' })
      await flushPromises()
      await flushPromises()
      expect(el.scrollTop).toBe(1000)
    })

    it('done 失败提示与取消提示', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await eventHandlers['chat-task:done']({ taskId: 'chattask-1', error: '执行超时（上限 10 分钟）' })
      await flushPromises()
      expect(ElMessage.error).toHaveBeenCalledWith('对话失败: 执行超时（上限 10 分钟）')
    })

    it('不匹配 taskId 的 chat-task 事件被忽略', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-task:output']({ taskId: 'other-task', text: '不该出现' })
      await flushPromises()
      expect(wrapper.find('.chat-msg-bubble.is-streaming').exists()).toBe(false)
      expect(wrapper.findAll('.chat-msg-row.assistant').length).toBe(1)
    })

    it('在途任务时切换目录：不打断在途对话直接切换（持续会话模型）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.findAll('.chat-dir-item')[1].trigger('click')
      await flushPromises()

      // 不确认、不取消：后台会话继续运行
      expect(ElMessageBox.confirm).not.toHaveBeenCalled()
      expect(CancelChatTask).not.toHaveBeenCalled()
      expect(useAiChatStore().selectedChatDirectoryId).toBe('chatdir-2')
    })

    it('在途任务时切换会话：不打断在途对话直接切换', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.vm.$.setupState.handleSelectSession('chatsession-old')
      await flushPromises()

      expect(ElMessageBox.confirm).not.toHaveBeenCalled()
      expect(CancelChatTask).not.toHaveBeenCalled()
      expect(useAiChatStore().selectedChatSessionId).toBe('chatsession-old')
    })

    it('删除在途会话：确认后先取消该会话在途轮次再删除（防孤儿消息复活）', async () => {
      ElMessageBox.confirm.mockResolvedValue()
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.vm.$.setupState.handleDeleteSession()
      await flushPromises()

      // 一次确认（删除会话）；在途轮次取消由 store.deleteChatSession 统一处理
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
      expect(CancelChatTask).toHaveBeenCalledWith('chattask-1')
      expect(DeleteChatSession).toHaveBeenCalledWith('chatsession-new')
    })

    it('删除会话确认被拒时不删除不取消', async () => {
      ElMessageBox.confirm.mockRejectedValueOnce('cancel')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.vm.$.setupState.handleDeleteSession()
      await flushPromises()

      expect(CancelChatTask).not.toHaveBeenCalled()
      expect(DeleteChatSession).not.toHaveBeenCalled()
    })

    it('chat-approval:request 弹窗允许：带来源会话调 RespondChatApprovalForSession', async () => {
      wrapper = createWrapper()
      await flushPromises()
      // W6 会话隔离调度：审批只弹当前选中会话的请求，须先有选中会话
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-approval:request']({
        requestId: 'req-1', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Bash', input: { command: 'mkdir d1' }, description: '创建目录 d1'
      })
      await flushPromises()

      expect(ElMessageBox.confirm).toHaveBeenCalled()
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-1', 'chatsession-new', true)
    })

    it('chat-approval:request 弹窗拒绝：RespondChatApprovalForSession(requestId, 来源会话, false)', async () => {
      ElMessageBox.confirm.mockRejectedValueOnce('cancel')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-approval:request']({
        requestId: 'req-2', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Write', input: { path: 'x' }, description: ''
      })
      await flushPromises()

      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-2', 'chatsession-new', false)
    })

    it('子会话审批弹窗显示来源且按子会话 id 应答（父会话不代答）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      // 公告先于子事件（emitChatTaskEvent 单点批次）：子审批经 subagentSessions
      // 投影归属父会话视图，无投影则滞留不弹
      eventHandlers['chat-task:subagent']({
        taskId: '', chatSessionId: 'chatsession-new', sessionId: 'child-1',
        childSessionId: 'child-1', parentSessionId: 'chatsession-new',
        workState: 'running', requestId: 'req-child-delegate'
      })

      eventHandlers['chat-approval:request']({
        requestId: 'req-child', chatSessionId: 'child-1', taskId: 'child-task',
        sourceSessionId: 'child-1', toolName: 'Bash', input: {}, description: '子会话命令'
      })
      await flushPromises()

      const confirmArgs = ElMessageBox.confirm.mock.calls.at(-1)
      expect(confirmArgs[0]).toContain('来源子会话：child-1')
      expect(confirmArgs[1]).toContain('child-1')
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-child', 'child-1', true)
      // 不存在以父会话 id 应答子审批的入口（父代答被后端拒绝）
      expect(RespondChatApprovalForSession).not.toHaveBeenCalledWith('req-child', 'chatsession-new', true)
    })

    it('子会话审批无投影回退：经 chatTasks 在途轮次反查父会话（刷新后 subagentSessions 为空）', async () => {
      ElMessageBox.confirm.mockResolvedValue()
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      // webview 刷新后 subagentSessions 投影为空（历史公告事件不重放），仅
      // restoreChatTaskState 经 chat-task:queued 重建的在途轮次带二维身份
      //（sessionId=子 id、chatSessionId=父 id）——审批门控须经回退映射放行。
      eventHandlers['chat-task:queued']({
        taskId: 'child-task-restore', chatSessionId: 'chatsession-new', sessionId: 'child-restore-1',
        workState: 'running', eventSeq: 1, requestId: 'req-child-restore'
      })

      eventHandlers['chat-approval:request']({
        requestId: 'req-child-restore-ap', chatSessionId: 'child-restore-1', taskId: 'child-task-restore',
        sourceSessionId: 'child-restore-1', toolName: 'Bash', input: {}, description: '恢复后子会话命令'
      })
      await flushPromises()

      // 门控放行：弹窗展示归属父会话视图（来源标识仍为子 id），按子 id 应答
      const confirmArgs = ElMessageBox.confirm.mock.calls.at(-1)
      expect(confirmArgs[0]).toContain('来源子会话：child-restore-1')
      expect(confirmArgs[1]).toContain('child-restore-1')
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-child-restore-ap', 'child-restore-1', true)
    })

    it('审批弹窗非模态且禁 Esc 误关：modal 为 false、closeOnClickModal 与 closeOnPressEscape 均为 false、收起/拒绝可区分', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-approval:request']({
        requestId: 'req-guard', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Bash', input: { command: 'echo hi' }, description: ''
      })
      await flushPromises()

      // 非模态（无遮罩层）：弹窗展示期间目录树/会话列表可点击，用户切走会话/目录
      // 可触发 W6 收起链。Esc 误关会 reject confirm → catch 分支静默发送 deny 应答
      // （误触即误拒绝子会话工具调用），故 closeOnPressEscape 仍须显式禁用；
      // 无遮罩后 closeOnClickModal 自然无意义但保留无害（mock 环境只断言配置传递，
      // 不模拟遮罩行为）。
      const confirmOptions = ElMessageBox.confirm.mock.calls.at(-1)[2]
      expect(confirmOptions.modal).toBe(false)
      expect(confirmOptions.closeOnClickModal).toBe(false)
      expect(confirmOptions.closeOnPressEscape).toBe(false)
      // pointer-events 穿透标记（配全局 style.css :has 规则）：modal:false 只去遮罩
      // 视觉层，EP 全屏定位容器 .el-overlay-message-box 仍拦截点击，须 customClass
      // 命中「容器 none + 弹窗本体 auto」规则才真正放行页面其余区域
      expect(confirmOptions.customClass).toBe('approval-box-nonmodal')
      // 收起/拒绝可区分（EP 源码 messageBox.mjs：distinguishCancelAndClose 缺省
      // false 时 cancel 与 close 动作都 reject 'cancel'——W6 切走的 ElMessageBox.close()
      // 程序性收起会落 deny 分支，审批被消费、切回队列已空不重弹）。开启后
      // reject('close')（程序性收起/X 按钮）走收起分流，reject('cancel')（拒绝按钮）
      // 恒走 deny；下方 W6 收起用例手工 reject('close') 看不见缺省失配，本断言
      // 是该链路的承重守卫
      expect(confirmOptions.distinguishCancelAndClose).toBe(true)
      // 显式按钮应答语义不变：确认按钮 = 允许、取消按钮 = 拒绝
      expect(confirmOptions.confirmButtonText).toBe('允许')
      expect(confirmOptions.cancelButtonText).toBe('拒绝')
    })

    it('删除类确认框不受审批弹窗误关配置影响：保持 EP 默认（点遮罩取消）', async () => {
      ElMessageBox.confirm.mockRejectedValueOnce('cancel')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = 'hi'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      await wrapper.vm.$.setupState.handleDeleteSession()
      await flushPromises()

      const deleteOptions = ElMessageBox.confirm.mock.calls.at(-1)[2]
      expect(deleteOptions).not.toHaveProperty('closeOnClickModal', false)
      expect(deleteOptions).not.toHaveProperty('closeOnPressEscape', false)
      // 非模态仅审批一处：删除类确认框保持模态（EP 默认）；无 customClass →
      // 不命中 style.css 的 :has 穿透规则，模态行为不变
      expect(deleteOptions.modal).not.toBe(false)
      expect(deleteOptions.customClass).toBeUndefined()
      expect(DeleteChatSession).not.toHaveBeenCalled()
    })

    it('chat-approval:cancelled 撤销队列中的待弹审批', async () => {
      // 挂起不决。必须用 Once 而非持久 mockImplementation：本 mock 是模块级共享，
      // vi.clearAllMocks 不清实现队列，持久挂起实现会泄漏给后续所有用例
      // （其首个未自带实现的 confirm 调用将永挂，表现为下游用例超时/假失败）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-approval:request']({
        requestId: 'req-3', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      // 弹窗展示中收到 cancelled：用户应答时后端报已失效（静默降级）
      eventHandlers['chat-approval:cancelled']({ requestId: 'req-3', chatSessionId: 'chatsession-new' })
      expect(RespondChatApprovalForSession).not.toHaveBeenCalled()
      wrapper.unmount()
      wrapper = null
    })

    it('同 requestId 重复审批事件去重：展示中重发不重复弹窗不入队（restore 重发防叠）', async () => {
      // 展示挂起：confirm 永不决，展示中请求保持占用（用例收尾卸载清理）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const req = {
        requestId: 'req-dup-live', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Bash', input: {}, description: ''
      }
      eventHandlers['chat-approval:request'](req)
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
      expect(wrapper.vm.$.setupState.approvalQueue).toHaveLength(1)

      // P4 后端恢复链（ListChatActiveTasks 副作用）重发同一未决审批：展示中 → 跳过
      eventHandlers['chat-approval:request']({ ...req })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
      expect(wrapper.vm.$.setupState.approvalQueue).toHaveLength(1)

      wrapper.unmount()
      wrapper = null
    })

    it('同 requestId 重复审批事件去重：队列滞留项重发不叠条（W6 其他会话形态）', async () => {
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 当前会话请求占用展示（挂起）；其他会话请求经 W6 门控滞留队列（不弹不丢）
      eventHandlers['chat-approval:request']({
        requestId: 'req-live-a', chatSessionId: 'chatsession-new', taskId: 'chattask-1',
        toolName: 'Bash', input: {}, description: ''
      })
      eventHandlers['chat-approval:request']({
        requestId: 'req-queued-b', chatSessionId: 'chatsession-old', taskId: 'chattask-bg',
        toolName: 'Write', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      // 恢复链重发滞留中的 req-queued-b：已在队列 → 跳过，不叠条不二次弹
      eventHandlers['chat-approval:request']({
        requestId: 'req-queued-b', chatSessionId: 'chatsession-old', taskId: 'chattask-bg',
        toolName: 'Write', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
      expect(wrapper.vm.$.setupState.approvalQueue).toHaveLength(2)

      wrapper.unmount()
      wrapper = null
    })

    it('展示中弹窗收到 cancelled 后应答失效：按来源会话应答且静默降级不弹 error', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      // 子审批投影归属父会话视图（公告先行）
      eventHandlers['chat-task:subagent']({
        taskId: '', chatSessionId: 'chatsession-new', sessionId: 'child-1',
        childSessionId: 'child-1', parentSessionId: 'chatsession-new',
        workState: 'running', requestId: 'req-stale-delegate'
      })
      let resolveConfirm
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise((r) => { resolveConfirm = r }))
      RespondChatApprovalForSession.mockRejectedValueOnce(new Error('审批请求不存在或已失效'))
      eventHandlers['chat-approval:request']({
        requestId: 'req-stale-display', chatSessionId: 'child-1', sourceSessionId: 'child-1',
        taskId: 'task-stale', toolName: 'Bash', input: {}, description: '子会话工具授权'
      })
      await flushPromises()
      eventHandlers['chat-approval:cancelled']({
        requestId: 'req-stale-display', chatSessionId: 'child-1',
        sourceSessionId: 'child-1', reason: '任务已结束'
      })
      resolveConfirm('confirm')
      await flushPromises()
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-stale-display', 'child-1', true)
      expect(ElMessage.error).not.toHaveBeenCalled()
    })

    // ===== W6 审批弹窗按会话隔离：只弹当前会话 + 切走收起（不发 deny）+ 切回重弹 =====

    it('队首属其他会话时滞留不弹：当前会话请求排在后面也不跳队', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 他会话请求先入队（队首滞留），当前会话请求排在其后
      eventHandlers['chat-approval:request']({
        requestId: 'req-other-session', chatSessionId: 'chatsession-old', taskId: 't-old',
        toolName: 'Bash', input: {}, description: '他会话审批'
      })
      await flushPromises()
      expect(ElMessageBox.confirm).not.toHaveBeenCalled()

      eventHandlers['chat-approval:request']({
        requestId: 'req-current', chatSessionId: 'chatsession-new', taskId: 't-new',
        toolName: 'Bash', input: {}, description: '当前会话审批'
      })
      await flushPromises()
      // 队首门控：不跳过他会话请求取后项
      expect(ElMessageBox.confirm).not.toHaveBeenCalled()

      // 他会话请求被撤（轮终态 settle）后队首轮到当前会话请求
      // （弹窗实现必须在弹出前入队：Once 先进先出，后补队不作用于已发起的调用）
      ElMessageBox.confirm.mockResolvedValueOnce()
      eventHandlers['chat-approval:cancelled']({ requestId: 'req-other-session', chatSessionId: 'chatsession-old' })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
      expect(ElMessageBox.confirm.mock.calls[0][1]).toContain('Bash')
      await flushPromises()
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-current', 'chatsession-new', true)
    })

    it('展示中切走会话：程序性收起不发应答，请求回到队首', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹用永不 settle 的 pending promise（真实 EP 语义：ElMessageBox.close()
      // 静态方法只置 visible=false，不经 handleAction，confirm promise 挂起无
      // reject——收起语义由切换 watch 自管完成，测试不得手工 reject 补偿）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      eventHandlers['chat-approval:request']({
        requestId: 'req-collapse', chatSessionId: 'chatsession-new', taskId: 't-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      // 切走触发收起链（distinguishCancelAndClose: true 配置断言见上方非模态守卫
      // 用例，X 按钮路径依赖该配置分流）
      const store = useAiChatStore()
      store.selectChatSession('chatsession-old')
      await flushPromises()
      expect(ElMessageBox.close).toHaveBeenCalledTimes(1)

      // 收起不是取消：不发任何应答，请求滞留队首等待切回重弹；收起由 watch 自管
      // 完成——busy 复位、展示态清空、收起标志置后即清
      expect(RespondChatApprovalForSession).not.toHaveBeenCalled()
      const setup = wrapper.vm.$.setupState
      expect(setup.approvalQueue.map(r => r.requestId)).toEqual(['req-collapse'])
      expect(setup.approvalBusy).toBe(false)
      expect(setup.collapsedApprovalRequestId).toBe('')
    })

    it('切回原会话：收起过的请求重弹并按显式按钮应答', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹 pending（真实 EP：静态 close 后 confirm promise 挂起无 reject，
      // 切走收起由 watch 自管完成）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      eventHandlers['chat-approval:request']({
        requestId: 'req-repop', chatSessionId: 'chatsession-new', taskId: 't-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()

      const store = useAiChatStore()
      store.selectChatSession('chatsession-old')
      await flushPromises()
      expect(RespondChatApprovalForSession).not.toHaveBeenCalled()

      // 切回：队首属新选中会话即重弹同一请求，重弹后点「允许」照常应答
      ElMessageBox.confirm.mockResolvedValueOnce()
      store.selectChatSession('chatsession-new')
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(2)
      expect(ElMessageBox.confirm.mock.calls[1][1]).toContain('Bash')
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-repop', 'chatsession-new', true)
    })

    it('对照：无收起标志的 reject \'close\'（用户点右上角 X）走显式拒绝，队列清空照旧', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹捕获 reject（模拟用户点 X：handleClose → handleAction('close') →
      // reject 'close'，无收起标志命中）
      let rejectConfirm
      ElMessageBox.confirm.mockImplementationOnce(
        () => new Promise((_resolve, reject) => { rejectConfirm = reject })
      )
      eventHandlers['chat-approval:request']({
        requestId: 'req-x-deny', chatSessionId: 'chatsession-new', taskId: 't-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      rejectConfirm('close')
      await flushPromises()

      // X 是显式拒绝：发 deny 应答，请求出队（与收起路径「保留队列」对照）
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-x-deny', 'chatsession-new', false)
      const setup = wrapper.vm.$.setupState
      expect(setup.approvalQueue.map(r => r.requestId)).toEqual([])
      expect(setup.approvalBusy).toBe(false)
    })

    it('展示中切目录：目录变化无条件收起（不等会话列表重载），零应答且不重弹', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹 pending（真实 EP：静态 close 后 confirm promise 挂起无 reject，
      // 收起由切换 watch 自管完成）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      eventHandlers['chat-approval:request']({
        requestId: 'req-dir-collapse', chatSessionId: 'chatsession-new', taskId: 't-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      const store = useAiChatStore()
      // 切到目录 chatdir-2：重载返回该目录自己的会话列表（不含归属会话）——
      // 目录切换不重置选中会话，异步重载完成前选中会话仍指旧目录（真机窗口态），
      // 目录变化须无条件收起
      ListChatSessions.mockResolvedValueOnce([
        { id: 'chatsession-dir2', directoryId: 'chatdir-2', title: '目录二会话', cwd: 'C:\\w', createdAt: 5, updatedAt: 500 }
      ])
      store.selectChatDirectory('chatdir-2')
      await flushPromises()
      // 收起动作已发生（真实 EP 重复 close 为无害 no-op，此处断言「至少收到一次」）
      expect(ElMessageBox.close).toHaveBeenCalled()

      // 收起不是取消：零应答、请求滞留队首；窗口态 + 目录列表双重门控拦截重弹
      expect(RespondChatApprovalForSession).not.toHaveBeenCalled()
      const setup = wrapper.vm.$.setupState
      expect(setup.approvalQueue.map(r => r.requestId)).toEqual(['req-dir-collapse'])
      expect(setup.approvalBusy).toBe(false)
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
    })

    it('切回原目录：会话列表重载含归属会话后重弹并按显式按钮应答', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹 pending（真实 EP：静态 close 后 confirm promise 挂起无 reject，
      // 收起由切换 watch 自管完成）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      eventHandlers['chat-approval:request']({
        requestId: 'req-dir-repop', chatSessionId: 'chatsession-new', taskId: 't-1',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()

      const store = useAiChatStore()
      // 切走：目录二列表不含归属会话 → 重载后自动选中目录二会话（窗口态收敛）
      ListChatSessions.mockResolvedValueOnce([
        { id: 'chatsession-dir2', directoryId: 'chatdir-2', title: '目录二会话', cwd: 'C:\\w', createdAt: 5, updatedAt: 500 }
      ])
      store.selectChatDirectory('chatdir-2')
      await flushPromises()
      expect(RespondChatApprovalForSession).not.toHaveBeenCalled()

      // 切回目录一：列表含归属会话，重载后自动选回归属会话 → 门控放行重弹
      ElMessageBox.confirm.mockResolvedValueOnce()
      ListChatSessions.mockResolvedValueOnce([
        { id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p', createdAt: 2, updatedAt: 200 },
        { id: 'chatsession-old', directoryId: 'chatdir-1', title: '旧会话', cwd: 'D:\\p', createdAt: 1, updatedAt: 100 }
      ])
      store.selectChatDirectory('chatdir-1')
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(2)
      expect(ElMessageBox.confirm.mock.calls[1][1]).toContain('Bash')
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-dir-repop', 'chatsession-new', true)
    })

    it('展示中请求被 cancelled 撤队后切走：收起标志按展示中请求置位，不误挂队首（回归）', async () => {
      // code-review 发现 2 回归：旧实现按队首置收起标志——展示中 reqA 被
      // chat-approval:cancelled 撤出队列（弹窗保留）后队首漂移为他会话 reqC，
      // 切走时标志错挂 reqC：reqA 的 close 落 deny 分支；陈旧标志在 reqA 应答
      // 收尾不清，reqC 弹出后点 X 被误判为收起（deny 不发、弹窗重弹、轮次滞留
      // requires_action）。修复后收起目标恒为展示中请求（watch 闭包捕获）。
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 首弹 pending（真实 EP：静态 close 后 confirm promise 挂起无 reject，
      // reqA 的收起由切换 watch 自管完成）
      ElMessageBox.confirm.mockImplementationOnce(() => new Promise(() => {}))
      eventHandlers['chat-approval:request']({
        requestId: 'req-a', chatSessionId: 'chatsession-new', taskId: 't-a',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      // reqA 撤出队列（展示中弹窗保留），随后他会话 reqC 入队成队首
      eventHandlers['chat-approval:cancelled']({ requestId: 'req-a', chatSessionId: 'chatsession-new' })
      let rejectC
      ElMessageBox.confirm.mockImplementationOnce(
        () => new Promise((_resolve, reject) => { rejectC = reject })
      )
      eventHandlers['chat-approval:request']({
        requestId: 'req-c', chatSessionId: 'chatsession-old', taskId: 't-c',
        toolName: 'Bash', input: {}, description: ''
      })
      await flushPromises()
      // busy 拦截：reqC 不弹，队首滞留
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)

      // 切走：收起动作针对展示中的 reqA（而非队首 reqC）
      const store = useAiChatStore()
      store.selectChatSession('chatsession-old')
      await flushPromises()
      expect(ElMessageBox.close).toHaveBeenCalledTimes(1)

      // reqA 已撤出队列：收起（watch 自管）不回队、不发任何应答（尤其不得发 deny）
      expect(RespondChatApprovalForSession).not.toHaveBeenCalledWith('req-a', 'chatsession-new', false)
      const setup = wrapper.vm.$.setupState
      expect(setup.collapsedApprovalRequestId).toBe('')
      // busy 复位后 reqC 属新选中会话，按队首弹出
      expect(ElMessageBox.confirm).toHaveBeenCalledTimes(2)

      // reqC 点 X（reject 'close'）：无收起标志命中，恒走显式拒绝 deny
      rejectC('close')
      await flushPromises()
      expect(setup.approvalQueue.map(r => r.requestId)).toEqual([])
      expect(RespondChatApprovalForSession).toHaveBeenCalledWith('req-c', 'chatsession-old', false)
    })

    it('子会话审批取消提示来源子会话', async () => {
      wrapper = createWrapper()
      await flushPromises()
      eventHandlers['chat-approval:cancelled']({
        requestId: 'req-child-cancel', chatSessionId: 'child-1',
        sourceSessionId: 'child-1', reason: '子任务已取消'
      })
      expect(ElMessage.info).toHaveBeenCalledWith(expect.stringContaining('child-1'))
    })

    it('数据加载完成前卸载也能注销全部监听器（先注册后加载）', async () => {
      let resolveLoad
      ListChatDirectories.mockImplementationOnce(() => new Promise((r) => { resolveLoad = r }))
      wrapper = createWrapper()
      // 不 flushPromises：onMounted 内数据加载仍挂起时立即卸载
      wrapper.unmount()
      wrapper = null
      resolveLoad([
        { id: 'chatdir-1', path: 'D:\\p', displayName: '项目管理', sortOrder: 0, createdAt: 1000 }
      ])
      await flushPromises()

      const chatOffs = offClosures.slice(0, 4)
      expect(chatOffs.length).toBe(4)
      chatOffs.forEach((off) => expect(off).toHaveBeenCalled())
      ;['chat-task:queued', 'chat-task:started', 'chat-task:output', 'chat-task:done']
        .forEach((e) => expect(eventHandlers[e]).toBeUndefined())
    })

    it('卸载时经 EventsOn 返回闭包精准注销监听器（禁 EventsOff）', async () => {
      wrapper = createWrapper()
      await flushPromises()

      const events = ['chat-task:queued', 'chat-task:started', 'chat-task:output', 'chat-task:done']
      events.forEach((e) => expect(eventHandlers[e]).toBeTypeOf('function'))

      wrapper.unmount()
      wrapper = null
      await flushPromises()

      // 4 个注销闭包均被调用；EventsOff 全局移除未被使用
      const chatOffs = offClosures.slice(0, 4)
      expect(chatOffs.length).toBe(4)
      chatOffs.forEach((off) => expect(off).toHaveBeenCalled())
      expect(EventsOff).not.toHaveBeenCalled()
      events.forEach((e) => expect(eventHandlers[e]).toBeUndefined())
    })
  })

  describe('模板系统', () => {
    it('选中目录后加载合并模板列表（目录 + 全局两组渲染）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(ListChatTemplates).toHaveBeenCalledWith('chatdir-1')
      const groups = wrapper.findAll('.tpl-group-title')
      expect(groups.length).toBe(2)
      expect(groups[0].text()).toBe('本目录模板')
      expect(groups[1].text()).toBe('全局模板')
    })

    it('模板点击整段替换填入输入框', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.vm.$.setupState.applyTemplate('tpl-dir')
      expect(wrapper.vm.$.setupState.inputText).toBe('目录模板内容')
    })

    it('模板下拉「管理模板」打开管理弹窗', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.vm.$.setupState.tplDialogVisible).toBe(false)
      await wrapper.vm.$.setupState.applyTemplate('__manage_templates__')
      expect(wrapper.vm.$.setupState.tplDialogVisible).toBe(true)
    })

    it('管理弹窗对齐设置弹窗分档：宽 min(960px, 86vw)，正文 textarea 默认 12 行', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.find('.tpl-manage-item').trigger('click')
      const dialog = wrapper.find('.el-dialog')
      // 宽度分档与 SettingsPanel 的 settings-dialog 一致
      expect(dialog.attributes('data-width')).toBe('min(960px, 86vw)')
      expect(dialog.find('.tpl-manage-body').exists()).toBe(true)
      expect(dialog.find('.tpl-form textarea').element.rows).toBe(12)
    })

    it('新增目录模板：模板下拉 -> 管理弹窗 DOM 路径调 AddChatTemplate 并重置表单', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // 模板下拉点击「管理模板」打开弹窗
      await wrapper.find('.tpl-manage-item').trigger('click')
      expect(wrapper.find('.tpl-manage-body').exists()).toBe(true)

      const form = wrapper.find('.tpl-form')
      await form.find('input').setValue('新模板')
      await form.find('textarea').setValue('内容A')
      const addBtn = wrapper.findAll('.el-dialog button').find(b => b.text() === '新增')
      await addBtn.trigger('click')
      await flushPromises()

      expect(AddChatTemplate).toHaveBeenCalledWith('directory', 'chatdir-1', '新模板', '内容A')
      expect(ElMessage.success).toHaveBeenCalledWith('模板已新增')
      expect(wrapper.vm.$.setupState.tplForm.id).toBe('')
    })

    it('编辑模板：调 UpdateChatTemplate', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const state = wrapper.vm.$.setupState
      state.tplForm = { id: 'tpl-dir', scope: 'directory', name: '改名', content: '改内容' }
      await state.handleSaveTemplate()
      await flushPromises()

      expect(UpdateChatTemplate).toHaveBeenCalledWith('tpl-dir', '改名', '改内容')
      expect(ElMessage.success).toHaveBeenCalledWith('模板已更新')
    })

    it('模板表单校验：空名/空内容 warning 不调后端', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const state = wrapper.vm.$.setupState
      state.tplForm = { id: '', scope: 'global', name: '  ', content: 'c' }
      await state.handleSaveTemplate()
      expect(ElMessage.warning).toHaveBeenCalledWith('请输入模板名称')

      state.tplForm = { id: '', scope: 'global', name: 'n', content: ' ' }
      await state.handleSaveTemplate()
      expect(ElMessage.warning).toHaveBeenCalledWith('请输入模板内容')
      expect(AddChatTemplate).not.toHaveBeenCalled()
    })

    it('删除模板：确认后调 RemoveChatTemplate', async () => {
      ElMessageBox.confirm.mockResolvedValueOnce()
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await wrapper.vm.$.setupState.handleRemoveTemplate({ id: 'tpl-dir', name: '目录模板' })
      await flushPromises()

      expect(RemoveChatTemplate).toHaveBeenCalledWith('tpl-dir')
      expect(ElMessage.success).toHaveBeenCalledWith('模板已删除')
    })

    it('模板无数据时下拉显示占位项', async () => {
      ListChatTemplates.mockResolvedValueOnce([])
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.find('.tpl-menu').text()).toContain('暂无模板')
    })
  })

  describe('代码块「在终端执行」（终端联动一期）', () => {
    it('assistant 代码块渲染 cmd-run 操作条按钮，命令原文可经 pre>code textContent 还原', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const btn = wrapper.find('.chat-msg-md .cmd-run-btn')
      expect(btn.exists()).toBe(true)
      expect(btn.attributes('data-cmd-run')).toBe('true')
      // hljs 高亮 span 不破坏 textContent（点击委托按此取命令原文）；
      // 围栏固定带结尾换行，handler 侧剥除（防 PTY 自动回车）
      const code = wrapper.find('.chat-msg-md .cmd-run-wrap pre code')
      expect(code.element.textContent).toBe('fmt.Println("hi")\n')
    })

    it('点击按钮：打开底部终端、terminalDir 定位会话 cwd、pending 信箱写入命令原文', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const uiStore = useUiStore()
      expect(uiStore.terminalVisible).toBe(false)
      await wrapper.find('.chat-msg-md .cmd-run-btn').trigger('click')

      expect(uiStore.terminalVisible).toBe(true)
      expect(uiStore.terminalDir).toBe('D:\\p')
      expect(uiStore.terminalPendingCmd).toMatchObject({ dir: 'D:\\p', cmd: 'fmt.Println("hi")' })
      expect(uiStore.terminalPendingCmd.seq).toBeTypeOf('number')
    })

    it('会话无 cwd：按钮置灰（is-disabled）且点击不写通道', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '无 cwd 会话', cwd: '',
        createdAt: 1, updatedAt: 100,
        messages: [
          { role: 'assistant', content: '```bash\ngit status\n```', timestamp: 2 }
        ]
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const btn = wrapper.find('.chat-msg-md .cmd-run-btn')
      expect(btn.exists()).toBe(true)
      expect(btn.classes()).toContain('is-disabled')
      // 置灰态 tooltip 同步替换为「当前会话无工作目录」说明（PRD R3）
      expect(btn.attributes('title')).toBe(CMD_RUN_BTN_TITLE_NO_CWD)

      const uiStore = useUiStore()
      await btn.trigger('click')
      expect(uiStore.terminalPendingCmd).toBeNull()
      expect(uiStore.terminalVisible).toBe(false)
    })

    it('chat-question 卡片消息不注入 cmd-run 按钮（卡片渲染不回归）', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
        createdAt: 1, updatedAt: 100,
        messages: [
          { role: 'assistant', content: '```chat-question\n' + JSON.stringify({
            questions: [{ question: '选择环境', options: [{ label: '测试' }, { label: '生产' }] }]
          }) + '\n```', timestamp: 2 }
        ]
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.find('.chat-question').exists()).toBe(true)
      expect(wrapper.find('.cmd-run-btn').exists()).toBe(false)
    })
    it('子会话在途流式问题卡片带来源锚与标签，提交走子会话应答（禁 runChat）', async () => {
      // 在途子轮次经事件链登记（DEF-8 后交互窗口收窄为流式期：定型子卡只读，
      // 可交互应答只发生在轮次还活着的流式分桶气泡内）
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      eventHandlers['chat-task:queued']({
        taskId: 'task-child', chatSessionId: 'chatsession-new', sessionId: 'child-1',
        requestId: 'req-child', workState: 'waiting', eventSeq: 1
      })
      eventHandlers['chat-task:output']({
        taskId: 'task-child', chatSessionId: 'chatsession-new', sessionId: 'child-1',
        requestId: 'req-child', workState: 'running', eventSeq: 2,
        text: '```chat-question\n' + JSON.stringify({
          questions: [{ question: '选择环境', options: [{ label: '测试' }, { label: '生产' }] }]
        }) + '\n```'
      })
      await flushPromises()

      const card = wrapper.find('.chat-question')
      expect(card.exists()).toBe(true)
      // 流式在途子卡不降级只读（轮次还活着）
      expect(card.classes()).not.toContain('chat-question-read-only')
      expect(card.attributes('data-source-session-id')).toBe('child-1')
      expect(card.attributes('data-request-id')).toBe('req-child')
      expect(card.text()).toContain('来自子会话 child-1 的提问')

      await card.find('.chat-question-option').trigger('click')
      await card.find('.chat-question-submit').trigger('click')
      await flushPromises()

      expect(RespondChatSubagentQuestion).toHaveBeenCalledWith(
        'child-1', 'req-child', 'task-child', expect.stringContaining('测试')
      )
      expect(RunChat).not.toHaveBeenCalled()
      expect(wrapper.find('.chat-question').classes()).toContain('chat-question-answered')
    })

    it('子会话来源定型卡只读（DEF-8）：点击零应答调用，降级文案在册', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
        createdAt: 1, updatedAt: 100,
        messages: [
          {
            role: 'assistant', timestamp: 2, taskId: 'task-done-child',
            sessionId: 'child-done', requestId: 'req-done-child',
            content: '```chat-question\n' + JSON.stringify({
              questions: [{ question: '选择环境', options: [{ label: '测试' }, { label: '生产' }] }]
            }) + '\n```'
          }
        ]
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const card = wrapper.find('.chat-question')
      expect(card.exists()).toBe(true)
      expect(card.classes()).toContain('chat-question-read-only')
      expect(card.classes()).not.toContain('chat-question-answered')
      expect(card.text()).toContain('子会话已结束，不可再回答')

      await card.find('.chat-question-option').trigger('click')
      await card.find('.chat-question-submit').trigger('click')
      await flushPromises()

      // 只读拦截：零应答调用，选项不进入选中态，提交钮保持初始禁用
      expect(RespondChatSubagentQuestion).not.toHaveBeenCalled()
      expect(RunChat).not.toHaveBeenCalled()
      expect(card.find('.chat-question-option').classes()).not.toContain('selected')
      expect(card.find('.chat-question-submit').attributes('disabled')).toBeDefined()
    })

    it('父会话提问卡（无 sessionId）不受只读门栏影响：点选提交走 runChat', async () => {
      GetChatSession.mockResolvedValueOnce({
        id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
        createdAt: 1, updatedAt: 100,
        messages: [
          {
            role: 'assistant', timestamp: 2, taskId: 'task-parent-q',
            content: '```chat-question\n' + JSON.stringify({
              questions: [{ question: '选择环境', options: [{ label: '测试' }, { label: '生产' }] }]
            }) + '\n```'
          }
        ]
      })
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const card = wrapper.find('.chat-question')
      expect(card.classes()).not.toContain('chat-question-read-only')
      expect(card.text()).not.toContain('子会话已结束，不可再回答')

      await card.find('.chat-question-option').trigger('click')
      await card.find('.chat-question-submit').trigger('click')
      await flushPromises()

      expect(RunChat).toHaveBeenCalledTimes(1)
      expect(RespondChatSubagentQuestion).not.toHaveBeenCalled()
      expect(card.classes()).toContain('chat-question-answered')
    })
  })

  describe('权限与模型配置', () => {
    // 分段式按钮组交互辅助：点第 idx 个档位（PERMISSION_MODES 顺序：默认/接受编辑/规划/跳过确认）。
    // jsdom 对 label 合成点击不做 input 激活转发，须直接对内部 radio input 触发
    const clickPermSeg = async (wrapper, idx) => {
      const inputs = wrapper.findAll('.chat-perm-seg input[type="radio"]')
      await inputs[idx].setValue(true)
      await flushPromises()
    }

    it('权限模式分段组常驻输入盒底栏：切换持久化并调 SaveChatSettings（launcher 一并透传）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // DOM 序：工具条只剩模型下拉（select 仅 1 个），权限模式为输入盒内分段组
      const selects = wrapper.findAll('select')
      expect(selects.length).toBe(1)
      const seg = wrapper.find('.chat-perm-seg')
      expect(seg.exists()).toBe(true)
      expect(seg.findAll('.el-radio-button').length).toBe(6)
      await clickPermSeg(wrapper, 2) // 规划

      expect(SaveChatSettings).toHaveBeenCalledWith('plan', '', '')
      expect(useAiChatStore().chatSettings.permissionMode).toBe('plan')
    })

    it('选择 bypassPermissions 时警告提示', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      await clickPermSeg(wrapper, 5) // 跳过确认（六档末位）

      expect(ElMessage.warning).toHaveBeenCalledWith(
        expect.stringContaining('跳过确认')
      )
      expect(SaveChatSettings).toHaveBeenCalledWith('bypassPermissions', '', '')
    })

    it('权限模式非默认档分段组带警示强调类（is-elevated），默认档弱化', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(wrapper.find('.chat-perm-seg').classes()).not.toContain('is-elevated')
      await clickPermSeg(wrapper, 1) // 接受编辑
      expect(wrapper.find('.chat-perm-seg').classes()).toContain('is-elevated')
    })

    it('模型下拉切换持久化（allow-create 自定义值同样生效）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const selects = wrapper.findAll('select')
      await selects[0].setValue('sonnet')
      await flushPromises()

      expect(SaveChatSettings).toHaveBeenCalledWith('default', 'sonnet', '')
    })

    it('模型下拉首选项回显 claude 设置解析的默认模型，未解析到回退通用文案', async () => {
      const { GetClaudeDefaultModel } = await import('../../../wailsjs/go/main/App')
      GetClaudeDefaultModel.mockResolvedValue('glm-5.3-flash')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      // el-select stub 渲染原生 select，首 option 文本 = modelOptions[0].label
      const modelSelect = wrapper.findAll('select')[0]
      expect(modelSelect.element.options[0].text).toBe('默认（claude 设置：glm-5.3-flash）')

      // 空串（设置文件缺失/无配置）回退「默认模型」
      GetClaudeDefaultModel.mockResolvedValue('')
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      expect(wrapper.findAll('select')[0].element.options[0].text).toBe('默认模型')
    })
  })

  describe('启动命令下拉（AI 启动配置）', () => {
    it('挂载即扫描 PATH 候选并渲染下拉（默认项 + 候选 name/path + 指定路径）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(DiscoverChatClis).toHaveBeenCalled()
      const menu = wrapper.find('.launcher-menu')
      expect(menu.exists()).toBe(true)
      expect(menu.text()).toContain('claude·自动')
      expect(menu.text()).toContain('myai')
      expect(menu.text()).toContain('指定路径…')
      // 按钮默认显示 claude·自动
      expect(wrapper.find('.launcher-btn-label').text()).toBe('claude·自动')
    })

    it('点击候选切换 launcher 并持久化（透传候选 path）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      const item = wrapper.findAll('.launcher-menu .el-dropdown-item')
        .find(w => w.text().includes('myai'))
      await item.trigger('click')
      await flushPromises()

      expect(SaveChatSettings).toHaveBeenCalledWith('default', '', 'C:\\tools\\myai.cmd')
      expect(useAiChatStore().chatSettings.launcher).toBe('C:\\tools\\myai.cmd')
    })

    it('默认项清空 launcher 回默认 claude（按钮标签还原）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)
      // 预置非默认 launcher（须用面板挂载的同实例 store：createWrapper 内部
      // 另建 pinia，mount 前取到的 store 不驱动组件视图）
      const store = useAiChatStore()
      await store.saveChatSettings('default', '', 'C:\\tools\\myai.cmd')
      await flushPromises()
      expect(wrapper.find('.launcher-btn-label').text()).toContain('myai')

      await wrapper.vm.$.setupState.onLauncherCommand('__launcher_default__')
      await flushPromises()
      expect(SaveChatSettings).toHaveBeenCalledWith('default', '', '')
      expect(wrapper.find('.launcher-btn-label').text()).toBe('claude·自动')
    })

    it('指定路径：OpenFileDialog 选中 exe 回填绝对路径，按钮显示自定义文件名', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      OpenFileDialog.mockResolvedValueOnce('D:\\apps\\qwen-cli.exe')
      await wrapper.vm.$.setupState.onLauncherCommand('__launcher_pick__')
      await flushPromises()

      expect(OpenFileDialog).toHaveBeenCalledWith('选择 AI 启动程序', [
        { DisplayName: '可执行文件', Pattern: '*.exe;*.cmd;*.bat' }
      ])
      expect(SaveChatSettings).toHaveBeenCalledWith('default', '', 'D:\\apps\\qwen-cli.exe')
      expect(wrapper.find('.launcher-btn-label').text()).toBe('自定义：qwen-cli.exe')
    })

    it('指定路径：对话框取消（空串）不改动配置', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      OpenFileDialog.mockResolvedValueOnce('')
      await wrapper.vm.$.setupState.onLauncherCommand('__launcher_pick__')
      await flushPromises()

      expect(SaveChatSettings).not.toHaveBeenCalled()
    })

    it('扫描失败静默降级：下拉仅剩默认项可用', async () => {
      DiscoverChatClis.mockRejectedValueOnce(new Error('boom'))
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      expect(useAiChatStore().chatCliCandidates).toEqual([])
      const menu = wrapper.find('.launcher-menu')
      expect(menu.text()).toContain('claude·自动')
      expect(menu.text()).not.toContain('myai')
    })
  })

  describe('思考过程流式展示（仅流式，零持久化）', () => {
    it('chat-task:output thinking 增量渲染灰色思考块（正文上方），不进正文', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '难题'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()

      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '让我想想', thinking: true })
      await flushPromises()

      const bubble = wrapper.find('.chat-msg-bubble.is-streaming')
      const thinking = bubble.find('.chat-thinking')
      expect(thinking.exists()).toBe(true)
      expect(thinking.find('.chat-thinking-title').text()).toBe('思考中…')
      // 默认展开，思考文本在内容区
      expect(thinking.find('.chat-thinking-body').text()).toBe('让我想想')
      // 思考不进正文 markdown 区
      expect(bubble.find('.chat-msg-md').text()).not.toContain('让我想想')

      // 正文增量正常进正文区
      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '最终答案' })
      await flushPromises()
      expect(wrapper.find('.chat-msg-bubble.is-streaming .chat-msg-md').text()).toContain('最终答案')
    })

    it('思考块点标题可收起/展开（组件本地态），done 后整体丢弃不留空块', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '难题'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '思考内容', thinking: true })
      await flushPromises()

      // 默认展开 → 点标题收起 → 再点展开
      // jsdom 计算样式对未挂载树不可靠：用内联 style（v-show 直写）与箭头
      // 折叠类断言展开/收起态
      const body = () => wrapper.find('.chat-thinking-body')
      const arrow = () => wrapper.find('.chat-thinking-arrow')
      expect(arrow().classes()).not.toContain('is-collapsed')
      expect(body().attributes('style') || '').not.toContain('display: none')
      await wrapper.find('.chat-thinking-head').trigger('click')
      expect(arrow().classes()).toContain('is-collapsed')
      expect(body().attributes('style')).toContain('display: none')
      await wrapper.find('.chat-thinking-head').trigger('click')
      expect(arrow().classes()).not.toContain('is-collapsed')
      expect(body().attributes('style') || '').not.toContain('display: none')

      // done：任务摘除即丢弃，气泡定型后无思考块（历史消息无此块）
      await eventHandlers['chat-task:done']({
        taskId: 'chattask-1', chatSessionId: 'chatsession-new', reply: '全文回复'
      })
      await flushPromises()
      expect(wrapper.find('.chat-thinking').exists()).toBe(false)
      expect(wrapper.find('.chat-msg-bubble.is-streaming').exists()).toBe(false)
    })

    it('无思考输出的模型气泡形态与现状一致（不留空块）', async () => {
      wrapper = createWrapper()
      await flushPromises()
      await selectFirstDirectory(wrapper)

      wrapper.vm.$.setupState.inputText = '普通问题'
      await wrapper.vm.$.setupState.handleSend()
      await flushPromises()
      eventHandlers['chat-task:output']({ taskId: 'chattask-1', text: '普通回复' })
      await flushPromises()

      expect(wrapper.find('.chat-msg-bubble.is-streaming .chat-thinking').exists()).toBe(false)
    })
  })
})


// ===== skill 斜杠补全弹层 =====
// 行首 / 触发（对齐 claude CLI）：列表项 = 命令/名称/描述/来源标签，
// ↑↓ 移动高亮、Enter/Tab 补全（不发送）、Esc 关闭；数据源懒加载（首次 / 才拉）。
// 输入区仅在选中目录后渲染，用例统一 selectFirstDirectory 前置
describe('AiChatPanel.vue skill 斜杠补全弹层', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
    for (const k of Object.keys(eventHandlers)) delete eventHandlers[k]
    offClosures.length = 0
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  // 模拟输入到指定文本（setValue 触发 input 事件，caret = 文本末尾，
  // 经 el-input stub 的 $attrs 落入 onChatInput）
  const typeText = async (text) => {
    const ta = wrapper.find('textarea.chat-input')
    await ta.setValue(text)
    return ta
  }

  // 原生派发 keydown（可断言 defaultPrevented，规避 VTU 修饰符映射差异）
  const nativeKeydown = (ta, key, extra = {}) => {
    const evt = new Event('keydown', { bubbles: true, cancelable: true })
    evt.key = key
    Object.assign(evt, extra)
    ta.element.dispatchEvent(evt)
    return evt
  }

  // 复位会话选中（目录仍在，模拟「无选中会话」空态）：pinia setup store
  // 直接写 ref，触发 availableDiscoveredSkills 的 cwd 过滤回退分支
  const deselectSession = async () => {
    const store = useAiChatStore()
    store.selectedChatSessionId = ''
    store.selectedChatSession = null
    await flushPromises()
  }

  it('行首 / 弹层出现且懒加载只调一次：列表项命令/名称/描述/来源齐备', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    await typeText('/')
    await flushPromises()

    const popup = wrapper.find('.skill-popup')
    expect(popup.exists()).toBe(true)
    // 本地委派命令前置 + 已装 skill（cwd 过滤后） + claude 内置命令追加在后
    const cmds = wrapper.findAll('.skill-popup-cmd').map(n => n.text())
    expect(cmds).toEqual([
      DELEGATE_SLASH_COMMAND.command,
      '/drawio', '/release', '/ab-office:agree-slides', '/pplug:bound',
      ...CLAUDE_BUILTIN_COMMANDS.map(c => c.command)
    ])
    // 首项本地委派命令与末条已装 skill 的名称、来源标签渲染
    expect(wrapper.find('.skill-popup-name').text()).toBe('delegate')
    expect(wrapper.find('.skill-popup-source').text()).toBe('内置')
    expect(wrapper.findAll('.skill-popup-name')[1].text()).toBe('drawio')
    expect(wrapper.findAll('.skill-popup-source')[1].text()).toBe('用户级')
    // 懒加载：首次触发拉取一次；清空再敲不重复调用（skillsLoaded 标记）
    expect(GetDiscoveredSkills).toHaveBeenCalledTimes(1)
    await typeText('')
    await flushPromises()
    await typeText('/')
    await flushPromises()
    expect(GetDiscoveredSkills).toHaveBeenCalledTimes(1)
  })

  it('会话 cwd 过滤：project/plugin 绑定目录项按 cwd 放行；无会话仅 user + 空 cwd 插件；内置命令恒可用', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const cmds = () => wrapper.findAll('.skill-popup-cmd').map(n => n.text())
    const builtinCmds = CLAUDE_BUILTIN_COMMANDS.map(c => c.command)

    await typeText('/')
    await flushPromises()
    // release（project cwd=D:\p）与 pplug:bound（plugin cwd=D:\p）放行；
    // other（project cwd=C:\other）滤掉；user 与空 cwd 插件恒可用；内置命令恒可用
    expect(cmds()).toEqual([
      DELEGATE_SLASH_COMMAND.command,
      '/drawio', '/release', '/ab-office:agree-slides', '/pplug:bound', ...builtinCmds
    ])

    await deselectSession()
    await typeText('/')
    await flushPromises()
    // 无会话 cwd：project 与绑定目录 plugin 全部滤掉，委派与内置命令不受影响
    expect(cmds()).toEqual([
      DELEGATE_SLASH_COMMAND.command, '/drawio', '/ab-office:agree-slides', ...builtinCmds
    ])
  })

  it('继续输入过滤：/dr 只剩 drawio，/zzz 无匹配弹层消失', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    await typeText('/dr')
    await flushPromises()
    expect(wrapper.findAll('.skill-popup-cmd').map(n => n.text())).toEqual(['/drawio'])

    await typeText('/zzz')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(false)
  })

  it('↑↓ 移动高亮且循环不越界', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const ta = await typeText('/')
    await flushPromises()
    const items = () => wrapper.findAll('.skill-popup-list li')
    // 1 条本地委派命令 + 4 条已装 skill + 全部内置命令
    const total = 1 + 4 + CLAUDE_BUILTIN_COMMANDS.length
    expect(items().length).toBe(total)
    expect(items()[0].classes()).toContain('is-active')

    await ta.trigger('keydown', { key: 'ArrowDown' })
    expect(items()[1].classes()).toContain('is-active')
    for (let i = 0; i < total - 2; i++) {
      await ta.trigger('keydown', { key: 'ArrowDown' }) // 走到末项（高亮下标 total-1）
    }
    await ta.trigger('keydown', { key: 'ArrowDown' }) // 末项再下 = 回绕首项
    expect(items()[0].classes()).toContain('is-active')
    await ta.trigger('keydown', { key: 'ArrowUp' }) // 首项再上 = 回绕末项
    expect(items()[total - 1].classes()).toContain('is-active')
  })

  it('弹层打开时 Enter 补全不发送：值替换为命令+尾随空格，弹层关闭', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const ta = await typeText('/dr')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(true)

    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    // 补全而非发送
    expect(RunChat).not.toHaveBeenCalled()
    expect(wrapper.vm.$.setupState.inputText).toBe('/drawio ')
    // token 因尾随空格结束，弹层关闭
    expect(wrapper.find('.skill-popup').exists()).toBe(false)
  })

  it('Tab 补全：拦默认焦点跳转 + 值替换', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const ta = await typeText('/dr')
    await flushPromises()

    const evt = nativeKeydown(ta, 'Tab')
    expect(evt.defaultPrevented).toBe(true)
    expect(wrapper.vm.$.setupState.inputText).toBe('/drawio ')
    // 原生派发不经过 VTU 的 await 链路，等 DOM 刷新后再断言弹层关闭
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(false)
  })

  it('Esc 关闭：拦默认、弹层消失，其后 Enter 恢复发送', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const ta = await typeText('/')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(true)

    const evt = nativeKeydown(ta, 'Escape')
    expect(evt.defaultPrevented).toBe(true)
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(false)

    // Esc 后 Enter 走发送链路（prompt = '/'）
    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(RunChat).toHaveBeenCalledTimes(1)
    expect(RunChat.mock.calls[0][1]).toBe('/')
  })

  it('IME 组合中弹层打开的 Enter：不补全不发送', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    const ta = await typeText('/')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(true)

    const evt = nativeKeydown(ta, 'Enter', { isComposing: true })
    expect(evt.defaultPrevented).toBe(false)
    expect(RunChat).not.toHaveBeenCalled()
    expect(wrapper.vm.$.setupState.inputText).toBe('/')
    // 弹层保持打开（未消费）
    expect(wrapper.find('.skill-popup').exists()).toBe(true)
  })

  it('补全整段替换：token 后正文保留', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    // 光标须落在 token 内（首个空白后 token 已失活）：手设 value + selectionStart
    // 再派发 input，模拟「/dr 后补字回到 token 中部」
    const ta = wrapper.find('textarea.chat-input')
    ta.element.value = '/dr 画一张图'
    ta.element.setSelectionRange(2, 2)
    await ta.trigger('input')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(true)

    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    // applyCompletion 吸收 token 终点空格，正文保留
    expect(wrapper.vm.$.setupState.inputText).toBe('/drawio 画一张图')
  })

  it('无已装 skill 时弹层只显示内置命令', async () => {
    GetDiscoveredSkills.mockResolvedValueOnce([])
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    await typeText('/')
    await flushPromises()
    // 内置命令恒可用，弹层不空
    expect(wrapper.find('.skill-popup').exists()).toBe(true)
    expect(wrapper.findAll('.skill-popup-cmd').map(n => n.text()))
      .toEqual([DELEGATE_SLASH_COMMAND.command, ...CLAUDE_BUILTIN_COMMANDS.map(c => c.command)])
  })

  it('刷新按钮调 RefreshDiscoveredSkills 且列表更新', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    await typeText('/')
    await flushPromises()
    expect(wrapper.find('.skill-popup').exists()).toBe(true)

    await wrapper.find('.skill-popup-refresh').trigger('click')
    await flushPromises()
    expect(RefreshDiscoveredSkills).toHaveBeenCalledTimes(1)
    const cmds = wrapper.findAll('.skill-popup-cmd').map(n => n.text())
    expect(cmds).toContain('/drawio2')
    expect(cmds).not.toContain('/drawio')
  })
  it('委派意图斜杠补全：/dele 命中 /delegate，Enter 只补全不发送，随后的发送仅一次', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    const ta = await typeText('/dele')
    await flushPromises()
    expect(wrapper.findAll('.skill-popup-cmd').map(n => n.text())).toEqual(['/delegate'])

    await ta.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(RunChat).not.toHaveBeenCalled()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate ')
    expect(wrapper.find('.skill-popup').exists()).toBe(false)

    await wrapper.find('.chat-send-btn').trigger('click')
    await flushPromises()
    expect(RunChat).toHaveBeenCalledTimes(1)
    expect(RunChat.mock.calls[0][1]).toBe('/delegate')
  })
})

// ===== 输入底栏委派入口（data-action 语义锚）=====
// 入口与斜杠补全共用「插入意图文本」路径：点击只写输入框，不直接调用 runChat，
// 从而与补全确认不会重复触发同一对话或重复投递事件。
describe('AiChatPanel.vue 输入底栏委派入口', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
    for (const k of Object.keys(eventHandlers)) delete eventHandlers[k]
    offClosures.length = 0
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  const ready = async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
  }

  it('点击仅插入委派前缀，不发送消息；重复点击不叠加', async () => {
    await ready()
    const btn = wrapper.find('[data-action="delegate-task"]')
    expect(btn.exists()).toBe(true)

    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate ')
    expect(RunChat).not.toHaveBeenCalled()

    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate ')
    expect(RunChat).not.toHaveBeenCalled()
  })

  it('保留已输入的正文：先输入正文再点按钮，仅前置 /delegate，发送后一次 RunChat', async () => {
    await ready()
    await wrapper.find('textarea.chat-input').setValue('分析登录模块')
    await wrapper.find('[data-action="delegate-task"]').trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate 分析登录模块')

    await wrapper.find('.chat-send-btn').trigger('click')
    await flushPromises()
    expect(RunChat).toHaveBeenCalledTimes(1)
    expect(RunChat.mock.calls[0][1]).toBe('/delegate 分析登录模块')
  })

  it('半截委派 token 被补全而非拼接：/dele 与 /dele 正文均替换为 /delegate', async () => {
    await ready()
    const btn = wrapper.find('[data-action="delegate-task"]')

    await wrapper.find('textarea.chat-input').setValue('/dele')
    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate ')

    await wrapper.find('textarea.chat-input').setValue('/delegat 分析登录模块')
    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate 分析登录模块')
    expect(RunChat).not.toHaveBeenCalled()
  })

  it('精确命令名补尾随空格；同前缀异名命令 /delegation 保留为正文并前置委派入口', async () => {
    await ready()
    const btn = wrapper.find('[data-action="delegate-task"]')

    await wrapper.find('textarea.chat-input').setValue('/delegate')
    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate ')

    await wrapper.find('textarea.chat-input').setValue('/delegation 任务')
    await btn.trigger('click')
    await flushPromises()
    expect(wrapper.vm.$.setupState.inputText).toBe('/delegate /delegation 任务')
  })
})

// ===== 对话状态栏 =====
// 精简版两段：模型 │ 上下文渐变进度条（分支/目录/时间段已按需求移除）。
// 数据源：chatSettings/claudeDefaultModel、会话元数据 contextTokens（后端每轮
// result 采集回写）
describe('AiChatPanel.vue 对话状态栏', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
    for (const k of Object.keys(eventHandlers)) delete eventHandlers[k]
    offClosures.length = 0
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('选中会话后渲染两段：模型 + 上下文条（无分支/目录/时间）', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    await flushPromises()

    const bar = wrapper.find('.chat-statusline')
    expect(bar.exists()).toBe(true)
    // 模型段：无配置时回退 claude 设置默认模型（mock 空串 → 'claude'）
    expect(wrapper.find('.chat-statusline-model').text()).toBe('claude')
    // 上下文段：46000/200k = 23%，bar 填充宽度与 token 文本
    expect(wrapper.find('.chat-statusline-ctx-text').text()).toBe('46.0k/200k')
    const fill = wrapper.find('.chat-statusline-bar-fill')
    expect(fill.attributes('style')).toContain('width: 23%')
    // 23% 处于渐变前半段（青→黄），颜色含 rgb()
    expect(fill.attributes('style')).toContain('rgb(')
    // 精简版不再渲染分支/目录/时间段
    expect(wrapper.find('.chat-statusline-branch').exists()).toBe(false)
    expect(wrapper.find('.chat-statusline-dir').exists()).toBe(false)
    expect(wrapper.find('.chat-statusline-time').exists()).toBe(false)
  })

  it('glm-5 系模型上下文窗口按 1M 计', async () => {
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    // createWrapper 内部新建 pinia，须挂载后再写执行配置（乐观更新不走后端）
    const store = useAiChatStore()
    await store.saveChatSettings('default', 'glm-5.3-flash', '')
    await flushPromises()

    // 46000 / 1M = 4.6% → 文本 46.0k/1M
    expect(wrapper.find('.chat-statusline-ctx-text').text()).toBe('46.0k/1M')
  })

  it('无 contextTokens 时进度条空态（0%）', async () => {
    GetChatSession.mockImplementation((id) => Promise.resolve({
      id, directoryId: 'chatdir-1', title: 't', cwd: 'D:\\p', createdAt: 1, updatedAt: 100,
      messages: []
    }))
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)
    await flushPromises()

    expect(wrapper.find('.chat-statusline-ctx-text').text()).toBe('0/200k')
    expect(wrapper.find('.chat-statusline-bar-fill').attributes('style')).toContain('width: 0%')
  })

  it('未选会话不渲染状态栏', async () => {
    wrapper = createWrapper()
    await flushPromises()
    expect(wrapper.find('.chat-statusline').exists()).toBe(false)
  })
})

describe('临时待办联动（二期）', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
    vi.restoreAllMocks()
  })

  it('AI 回复有选区时右键弹出「存为待办」，点击落条并通知面板刷新', async () => {
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
      createdAt: 1, updatedAt: 100,
      messages: [{ role: 'assistant', content: '## 结论\n\n这段结论值得记下', timestamp: 2 }]
    })
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    const mdEl = wrapper.find('.chat-msg-md').element
    vi.spyOn(window, 'getSelection').mockReturnValue({
      toString: () => '  这段结论值得记下  ',
      anchorNode: mdEl
    })

    const uiStore = useUiStore()
    const beforeSeq = uiStore.tempTodoChangeSeq
    await wrapper.find('.chat-msg-md').trigger('contextmenu', { clientX: 20, clientY: 30 })
    await flushPromises()

    const item = wrapper.find('[data-action="save-todo"]')
    expect(item.exists()).toBe(true)
    await item.trigger('click')
    await flushPromises()

    // 语义锚单击只触发一次（禁 mousedown+click 双绑）
    expect(AddTempTodo).toHaveBeenCalledTimes(1)
    expect(AddTempTodo).toHaveBeenCalledWith('这段结论值得记下', [])
    expect(ElMessage.success).toHaveBeenCalledWith('已存为待办')
    expect(uiStore.tempTodoChangeSeq).toBe(beforeSeq + 1)
  })

  it('右键已清除 DOM 选区时回退同一气泡的最近一次选区缓存', async () => {
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
      createdAt: 1, updatedAt: 100,
      messages: [{ role: 'assistant', content: '缓存场景的回复', timestamp: 2 }]
    })
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    const mdEl = wrapper.find('.chat-msg-md').element
    const selectionSpy = vi.spyOn(window, 'getSelection').mockReturnValue({
      toString: () => '  缓存里的选区文本  ',
      anchorNode: mdEl
    })
    // 选中态（mouseup）先写入缓存，随后模拟右键清除 DOM 选区
    await wrapper.find('.chat-messages').trigger('mouseup')
    selectionSpy.mockReturnValue({ toString: () => '', anchorNode: null })

    await wrapper.find('.chat-msg-md').trigger('contextmenu', { clientX: 5, clientY: 6 })
    await flushPromises()

    const item = wrapper.find('[data-action="save-todo"]')
    expect(item.exists()).toBe(true)
    await item.trigger('click')
    await flushPromises()
    expect(AddTempTodo).toHaveBeenCalledWith('缓存里的选区文本', [])
  })

  it('无选区右键不接管，保留 WebView 原生菜单', async () => {
    GetChatSession.mockResolvedValueOnce({
      id: 'chatsession-new', directoryId: 'chatdir-1', title: '最近会话', cwd: 'D:\\p',
      createdAt: 1, updatedAt: 100,
      messages: [{ role: 'assistant', content: '这一段回复文本', timestamp: 2 }]
    })
    wrapper = createWrapper()
    await flushPromises()
    await selectFirstDirectory(wrapper)

    vi.spyOn(window, 'getSelection').mockReturnValue({ toString: () => '', anchorNode: null })
    const event = new MouseEvent('contextmenu', { bubbles: true, cancelable: true })
    wrapper.find('.chat-msg-md').element.dispatchEvent(event)
    await flushPromises()

    expect(wrapper.find('[data-action="save-todo"]').exists()).toBe(false)
    expect(event.defaultPrevented).toBe(false)
  })

  it('转提示词信箱消费：追加到输入框、切到 AI 面板并清空信箱', async () => {
    wrapper = createWrapper()
    await flushPromises()

    const uiStore = useUiStore()
    wrapper.vm.$.setupState.inputText = '已有需求'
    await flushPromises()
    uiStore.activePanel = 'directory'

    uiStore.pushTodoPrompt('待办里的提示词')
    await flushPromises()

    expect(wrapper.vm.$.setupState.inputText).toBe('已有需求\n\n待办里的提示词')
    expect(uiStore.activePanel).toBe('ai-chat')
    expect(uiStore.todoPromptRequest).toBe(null)
  })

  it('转提示词信箱消费：输入框为空时直接填入原文', async () => {
    wrapper = createWrapper()
    await flushPromises()

    const uiStore = useUiStore()
    uiStore.pushTodoPrompt('整段提示词')
    await flushPromises()

    expect(wrapper.vm.$.setupState.inputText).toBe('整段提示词')
    expect(uiStore.todoPromptRequest).toBe(null)
  })
})
