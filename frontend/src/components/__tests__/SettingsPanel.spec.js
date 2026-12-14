import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import SettingsPanel from '../SettingsPanel.vue'
import AuditHistoryDialog from '../AuditHistoryDialog.vue'
import { useUiStore, useSettingsStore, DEFAULTS, DIFF_TOOL_PRESETS } from '../../store'
import { SIDEBAR_PANELS } from '../../store/sidebarPanels'

vi.mock('element-plus', async () => {
  const actual = await vi.importActual('element-plus')
  return {
    ...actual,
    ElMessage: { error: vi.fn(), success: vi.fn(), warning: vi.fn(), info: vi.fn() },
    ElMessageBox: { confirm: vi.fn() }
  }
})

// 令牌封禁区引入 useDeviceConnections（联动踢出编排数据源）：runtime mock 防止
// onMounted 调 EventsOn 触达缺失的 window.runtime（jsdom 无 Wails runtime）
vi.mock('../../../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn(() => () => {}),
  EventsOnMultiple: vi.fn(() => () => {}),
  EventsOff: vi.fn()
}))

// 封禁弹窗桩（连接管控四期）：本文件只断言设置面板接线（打开弹窗 / @banned 刷新），
// 弹窗内部表单与提交链由 BanTokenDialog 专属 spec 覆盖
vi.mock('../BanTokenDialog.vue', () => ({
  default: {
    name: 'BanTokenDialog',
    props: ['modelValue', 'token', 'connections'],
    emits: ['update:modelValue', 'banned'],
    template: '<div class="ban-token-dialog-stub" />'
  }
}))

vi.mock('../../../wailsjs/go/main/App', () => ({
  GetClaudeDefaultModel: vi.fn(() => Promise.resolve('')),
  GetSettings: vi.fn(),
  SaveSettings: vi.fn(),
  GetAppVersion: vi.fn(),
  CheckForUpdate: vi.fn(),
  SaveFileDialog: vi.fn(),
  ExportDiagnostics: vi.fn(),
  GetShellConfigs: vi.fn(),
  GetWebServeConfig: vi.fn(),
  SetWebServeConfig: vi.fn(),
  GetWebServeToken: vi.fn(),
  RegenerateWebToken: vi.fn(),
  ListWebTokens: vi.fn(),
  CreateWebToken: vi.fn(),
  RevokeWebToken: vi.fn(),
  UnbanWebToken: vi.fn(),
  SetIPBanConfig: vi.fn(),
  SetAuditConfig: vi.fn(),
  QueryAuditLog: vi.fn()
}))

vi.mock('@element-plus/icons-vue', () => ({
  WarningFilled: { template: '<i class="i-warn" />' },
  Key: { template: '<i class="i-key" />' }
}))

const stubs = {
  'el-dialog': {
    template: '<div v-if="modelValue" class="el-dialog"><slot /></div>',
    props: ['modelValue', 'title', 'width', 'closeOnClickModal', 'closeOnPressEscape', 'class', 'append'],
    emits: ['update:modelValue']
  },
  // 审计历史弹窗（AuditHistoryDialog）内嵌表格 stub：jsdom 下真实 el-table-column
  // 渲染期即调用默认插槽且无 row 参数，列模板 { row } 解构直接 TypeError；空 row
  // 兜底渲染即可满足显隐断言（渲染链细节由 AuditHistoryDialog 专属 spec 覆盖）
  'el-table': {
    template: '<div class="el-table-stub"><slot /></div>',
    props: ['data', 'size']
  },
  'el-table-column': {
    template: '<div class="el-table-col-stub"><slot :row="{}" /></div>',
    props: ['label', 'width', 'minWidth']
  },
  'el-switch': {
    template: '<input type="checkbox" :checked="modelValue" @change="onChange" />',
    props: ['modelValue', 'activeText', 'inactiveText'],
    emits: ['update:modelValue', 'change'],
    methods: {
      onChange(e) {
        const v = e.target.checked
        this.$emit('update:modelValue', v)
        this.$emit('change', v)
      }
    }
  },
  'el-input': {
    template: '<input :value="modelValue" :placeholder="placeholder" @input="$emit(\'update:modelValue\', $event.target.value)" @change="$emit(\'change\', $event.target.value)" @keyup="$emit(\'keyup\', $event)" />',
    props: ['modelValue', 'placeholder', 'size', 'type'],
    emits: ['update:modelValue', 'change', 'keyup']
  },
  'el-select': {
    template: '<select :value="modelValue" @change="onChange"><slot /></select>',
    props: ['modelValue', 'size'],
    emits: ['update:modelValue', 'change'],
    methods: {
      onChange(e) {
        const v = e.target.value
        this.$emit('update:modelValue', v)
        this.$emit('change', v)
      }
    }
  },
  'el-option': { template: '<option :value="value">{{ label }}</option>', props: ['label', 'value'] },
  // el-input-number stub：number input 形态，change 时转数值后双向 emit（对齐真实组件 change 载荷）；
  // 清空输入框时 emit valueOnClear（对齐真实组件 value-on-clear 语义，防 store 进 null/undefined）
  'el-input-number': {
    template: '<input type="number" class="el-input-number" :value="modelValue" @change="onChange" />',
    props: ['modelValue', 'min', 'max', 'step', 'stepStrictly', 'size', 'valueOnClear'],
    emits: ['update:modelValue', 'change'],
    methods: {
      onChange(e) {
        const raw = e.target.value
        if (raw === '') {
          const cleared = this.valueOnClear === undefined ? null : this.valueOnClear
          this.$emit('update:modelValue', cleared)
          this.$emit('change', cleared)
          return
        }
        const v = Number(raw)
        this.$emit('update:modelValue', v)
        this.$emit('change', v)
      }
    }
  },
  'el-button': {
    template: '<button v-bind="$attrs" :disabled="disabled || loading" @click="$emit(\'click\')"><slot /></button>',
    props: ['type', 'size', 'loading', 'disabled', 'text'],
    emits: ['click']
  },
  'el-icon': { template: '<i><slot /></i>', props: ['size'] },
  'el-tag': {
    // type 以 tag-<type> class 暴露（封禁徽标 warning/info 语义断言用；既有用例
    // 只断言文本与数量，加 class 不影响）
    template: '<span class="el-tag" :class="type ? \'tag-\' + type : \'\'"><slot /><span class="tag-close" @click.stop="$emit(\'close\')" /></span>',
    props: ['closable', 'size', 'type'],
    emits: ['close']
  },
  // el-radio-group + el-radio stub：用 provide/inject 传递选中态，
  // 原生 radio change 时由 group 向父组件 emit update:modelValue + change
  'el-radio-group': {
    template: '<div class="el-radio-group" :data-model="modelValue"><slot /></div>',
    props: ['modelValue'],
    emits: ['update:modelValue', 'change'],
    provide() {
      return { elRadioGroup: this }
    }
  },
  'el-radio': {
    template: '<label class="el-radio"><input type="radio" :value="value" :checked="isChecked" @change="onChange" /><span><slot /></span></label>',
    props: ['value'],
    inject: { elRadioGroup: { default: null } },
    computed: {
      isChecked() {
        return this.elRadioGroup && this.elRadioGroup.modelValue === this.value
      }
    },
    methods: {
      onChange() {
        if (this.elRadioGroup) {
          this.elRadioGroup.$emit('update:modelValue', this.value)
          this.elRadioGroup.$emit('change', this.value)
        }
      }
    }
  },
  // el-radio-button stub：与 el-radio 同构（provide/inject 桥接 group 选中态），
  // 供网络访问分区「绑定地址快捷切换」分段控件测试
  'el-radio-button': {
    template: '<label class="el-radio-button"><input type="radio" :value="value" :checked="isChecked" @change="onChange" /><span><slot /></span></label>',
    props: ['value'],
    inject: { elRadioGroup: { default: null } },
    computed: {
      isChecked() {
        return this.elRadioGroup && this.elRadioGroup.modelValue === this.value
      }
    },
    methods: {
      onChange() {
        if (this.elRadioGroup) {
          this.elRadioGroup.$emit('update:modelValue', this.value)
          this.elRadioGroup.$emit('change', this.value)
        }
      }
    }
  },
  // el-alert stub：默认插槽内容渲染（令牌一次性明文回显断言），close 事件透传
  'el-alert': {
    template: '<div class="el-alert" :class="type"><div class="el-alert__title">{{ title }}</div><slot /><span v-if="closable" class="el-alert__close" @click="$emit(\'close\')">x</span></div>',
    props: ['title', 'type', 'closable'],
    emits: ['close']
  },
  // el-date-picker stub：date 形态退化为一文本输入（change 双向 emit，令牌自定义过期档透传断言）
  'el-date-picker': {
    template: '<input class="el-date-picker" :value="modelValue || \'\'" :placeholder="placeholder" @change="$emit(\'update:modelValue\', $event.target.value)" />',
    props: ['modelValue', 'type', 'placeholder', 'disabledDate', 'size'],
    emits: ['update:modelValue']
  }
}

const baseSettings = (over = {}) => ({
  gpuDisabled: false,
  defaultShell: 'powershell',
  gitBashPath: 'C:\\Program Files\\Git\\bin\\bash.exe',
  wslDistro: '',
  terminalFontSize: 14,
  terminalFontFamily: '',
  terminalScrollback: 1000,
  obsidianPath: '',
  tessoaPath: '',
  searchExcludeDirs: ['node_modules'],
  searchExcludeFiles: ['.log'],
  shortcutCommandPalette: DEFAULTS.commandPalette,
  shortcutToggleTerminal: DEFAULTS.toggleTerminal,
  shortcutRename: DEFAULTS.rename,
  shortcutDelete: DEFAULTS.delete,
  webServe: { enabled: true, bindAddress: '127.0.0.1:36115' },
  ...over
})

// 网络访问分区 mock 默认返回值（形状对齐 model.WebServeConfig / 令牌 string）
const baseWebServeConfig = (over = {}) => ({
  enabled: true,
  bindAddress: '127.0.0.1:36115',
  running: true,
  accessUrls: ['http://127.0.0.1:36115', 'http://192.168.1.5:36115'],
  ...over
})

// 令牌列表 mock 默认值（形状对齐 model.WebTokenRecord，unix 秒；0 = 永不过期/未使用）
const baseWebTokens = (over = []) => (over !== null ? over : [])

async function createWrapper(settingsOver = {}, webServeOver = {}, webToken = 'a'.repeat(64), shellConfigsOver = null, tokensOver = undefined) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const { GetSettings, GetAppVersion, GetShellConfigs, GetWebServeConfig, GetWebServeToken, ListWebTokens } = await import('../../../wailsjs/go/main/App')
  GetSettings.mockResolvedValue(baseSettings(settingsOver))
  GetAppVersion.mockResolvedValue('1.0.0')
  // Shell 列表默认返回与原硬编码一致的 Windows 4 种（数据源已改后端拉取，兜底列表不变）；
  // 传 'fail' 模拟后端拉取失败
  if (shellConfigsOver === 'fail') {
    GetShellConfigs.mockRejectedValue(new Error('shell configs fail'))
  } else {
    GetShellConfigs.mockResolvedValue(shellConfigsOver === null
      ? [
          { type: 'powershell', displayName: 'PowerShell' },
          { type: 'cmd', displayName: 'CMD' },
          { type: 'gitbash', displayName: 'Git Bash' },
          { type: 'wsl', displayName: 'WSL' }
        ]
      : shellConfigsOver)
  }
  GetWebServeConfig.mockResolvedValue(baseWebServeConfig(webServeOver))
  GetWebServeToken.mockResolvedValue(webToken)
  // 令牌列表默认「默认」令牌单条（形状对齐 model.WebTokenStatus：record +
  // onlineConns）；tokensOver 显式传数组覆盖 / null 模拟拉取失败
  ListWebTokens.mockResolvedValue(tokensOver === undefined ? [
    { record: { id: 'tok-default', name: '默认', hash: '0'.repeat(64), createdAt: 1735689600, lastUsedAt: 0, expiresAt: 0, revoked: false }, onlineConns: 0 }
  ] : baseWebTokens(tokensOver))
  const uiStore = useUiStore()
  uiStore.settingsVisible = true
  const wrapper = mount(SettingsPanel, { global: { stubs, plugins: [pinia] } })
  await flushPromises()
  return wrapper
}

describe('SettingsPanel.vue', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('挂载时加载设置 + 版本号，渲染 5 个导航 tab', async () => {
    wrapper = await createWrapper()
    expect(wrapper.findAll('.settings-nav-item').length).toBe(5)
    expect(wrapper.text()).toContain('v1.0.0')
  })

  it('切换到终端 tab', async () => {
    wrapper = await createWrapper()
    const terminalTab = wrapper.findAll('.settings-nav-item')[1]
    await terminalTab.trigger('click')
    expect(terminalTab.classes()).toContain('is-active')
    expect(wrapper.text()).toContain('默认 Shell')
  })

  it('Shell 下拉数据源来自后端 GetShellConfigs，未设置 defaultShell 时取首项作平台默认', async () => {
    wrapper = await createWrapper({ defaultShell: '' }, {}, 'a'.repeat(64), [
      { type: 'bash', displayName: 'Bash' },
      { type: 'zsh', displayName: 'Zsh' }
    ])
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    // DOM 层断言（G11）：下拉渲染后端返回的两项，选中值收敛首项 bash（resolveDefaultShell 平台默认），
    // 不触达 setupState 内部结构（脆断）
    const options = wrapper.findAll('.default-shell-select option')
    expect(options.map(o => o.text())).toEqual(['Bash', 'Zsh'])
    expect(wrapper.find('.default-shell-select').element.value).toBe('bash')
  })

  it('GetShellConfigs 拉取失败时保留 Windows 兜底列表，defaultShell 回退 powershell', async () => {
    wrapper = await createWrapper({ defaultShell: '' }, {}, 'a'.repeat(64), 'fail')
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    // DOM 层断言（G11）：渲染出 Windows 兜底四项、无 Linux 选项残留、选中值收敛 powershell
    const options = wrapper.findAll('.default-shell-select option')
    expect(options.map(o => o.text())).toEqual(['PowerShell', 'CMD', 'Git Bash', 'WSL'])
    expect(wrapper.find('.default-shell-select').element.value).toBe('powershell')
  })

  it('存量跨平台残留设置收敛：settings 存 gitbash + Linux 列表 → 显示 bash，gitbash 条件渲染不误触发', async () => {
    // Windows 时期设置的 gitbash 在 Linux 主机：下拉无匹配项本会显示裸值并误渲染
    // Git Bash 路径配置项；resolveDefaultShell 收敛到首项 bash，四处消费一致
    wrapper = await createWrapper({ defaultShell: 'gitbash' }, {}, 'a'.repeat(64), [
      { type: 'bash', displayName: 'Bash' },
      { type: 'zsh', displayName: 'Zsh' },
      { type: 'fish', displayName: 'Fish' }
    ])
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    // DOM 层断言（G11）：选中值收敛首项 bash（下拉显示值与实际 PTY shellType 一致不留裸值）
    expect(wrapper.find('.default-shell-select').element.value).toBe('bash')
    // gitbash 条件渲染分支（Git Bash 路径输入框）不得出现
    expect(wrapper.text()).not.toContain('Git Bash 路径')
    // wsl 条件渲染分支（WSL 发行版输入框）同样不得出现
    expect(wrapper.text()).not.toContain('WSL 发行版')
  })

  it('切换到搜索 tab', async () => {
    wrapper = await createWrapper({ searchExcludeDirs: ['node_modules', 'dist'], searchExcludeFiles: ['.log'] })
    const searchTab = wrapper.findAll('.settings-nav-item')[2]
    await searchTab.trigger('click')
    expect(wrapper.findAll('.el-tag').length).toBeGreaterThanOrEqual(2)
  })

  it('切换到快捷键 tab 渲染可自定义 + 固定快捷键', async () => {
    wrapper = await createWrapper()
    const shortcutsTab = wrapper.findAll('.settings-nav-item')[3]
    await shortcutsTab.trigger('click')
    // 8 可自定义 + 5 固定（含 Alt+1..9 侧边栏面板切换说明行；快捷键行不含侧边栏
    // 顺序行——后者为独立 sidebar-order-item）
    expect(wrapper.findAll('.shortcut-item:not(.sidebar-order-item)').length).toBe(13)
    expect(wrapper.findAll('.sidebar-order-item').length).toBe(SIDEBAR_PANELS.length)
  })

  it('loadSettings 失败时 gpuEnabled 回退 true', async () => {
    const { GetSettings, GetAppVersion } = await import('../../../wailsjs/go/main/App')
    GetSettings.mockRejectedValue(new Error('fail'))
    GetAppVersion.mockResolvedValue('1.0.0')
    const pinia = createPinia()
    setActivePinia(pinia)
    const uiStore = useUiStore()
    uiStore.settingsVisible = true
    wrapper = mount(SettingsPanel, { global: { stubs, plugins: [pinia] } })
    await flushPromises()
    // gpuEnabled 回退 true（catch 分支）
    const sw = wrapper.find('input[type="checkbox"]')
    expect(sw.element.checked).toBe(true)
  })

  it('GetAppVersion 失败时回退 dev', async () => {
    const { GetSettings, GetAppVersion } = await import('../../../wailsjs/go/main/App')
    GetSettings.mockResolvedValue(baseSettings())
    GetAppVersion.mockRejectedValue(new Error('ver fail'))
    const pinia = createPinia()
    setActivePinia(pinia)
    const uiStore = useUiStore()
    uiStore.settingsVisible = true
    wrapper = mount(SettingsPanel, { global: { stubs, plugins: [pinia] } })
    await flushPromises()
    expect(wrapper.text()).toContain('vdev')
  })

  it('GPU 开关变更调用 SaveSettings 并提示需重启', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const sw = wrapper.find('input[type="checkbox"]')
    await sw.setValue(false)
    await sw.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
    expect(wrapper.find('.settings-restart-hint').exists()).toBe(true)
    expect(wrapper.text()).toContain('需重启应用')
  })

  it('GPU 保存失败时回滚 gpuEnabled', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockRejectedValue(new Error('save fail'))
    wrapper = await createWrapper()
    const sw = wrapper.find('input[type="checkbox"]')
    // VTU setValue 对 checkbox 不改 checked，手动置 false 后触发 change
    sw.element.checked = false
    await sw.trigger('change')
    await flushPromises()
    await nextTick()
    // 回滚：gpuEnabled 恢复 true（!gpuEnabled.value = !false = true）
    expect(sw.element.checked).toBe(true)
    // 失败时不提示需重启
    expect(wrapper.find('.settings-restart-hint').exists()).toBe(false)
  })

  it('检查更新：无新版本时 success 提示', async () => {
    const { ElMessage } = await import('element-plus')
    const { CheckForUpdate } = await import('../../../wailsjs/go/main/App')
    CheckForUpdate.mockResolvedValue({ hasUpdate: false, currentVer: '1.0.0' })
    wrapper = await createWrapper()
    await wrapper.findAll('button').find(b => b.text().includes('检查更新')).trigger('click')
    await flushPromises()
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('最新版本'))
  })

  it('导出诊断信息：选路径后调 ExportDiagnostics 并 success 提示', async () => {
    const { SaveFileDialog, ExportDiagnostics } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SaveFileDialog.mockResolvedValue('D:/tmp/diag.zip')
    ExportDiagnostics.mockResolvedValue(undefined)

    wrapper = await createWrapper()
    await wrapper.findAll('button').find(b => b.text().includes('导出诊断信息')).trigger('click')
    await flushPromises()

    expect(SaveFileDialog).toHaveBeenCalled()
    expect(ExportDiagnostics).toHaveBeenCalledWith('D:/tmp/diag.zip')
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('D:/tmp/diag.zip'))
  })

  it('导出诊断信息：用户取消选路径时不调 ExportDiagnostics', async () => {
    const { SaveFileDialog, ExportDiagnostics } = await import('../../../wailsjs/go/main/App')
    SaveFileDialog.mockResolvedValue('') // 取消返回空串

    wrapper = await createWrapper()
    await wrapper.findAll('button').find(b => b.text().includes('导出诊断信息')).trigger('click')
    await flushPromises()

    expect(ExportDiagnostics).not.toHaveBeenCalled()
  })

  it('检查更新：有新版本时 emit update-available', async () => {
    const { CheckForUpdate } = await import('../../../wailsjs/go/main/App')
    const info = { hasUpdate: true, latestVer: '1.1.0', currentVer: '1.0.0' }
    CheckForUpdate.mockResolvedValue(info)
    wrapper = await createWrapper()
    await wrapper.findAll('button').find(b => b.text().includes('检查更新')).trigger('click')
    await flushPromises()
    expect(wrapper.emitted('update-available')).toBeTruthy()
    expect(wrapper.emitted('update-available')[0]).toEqual([info])
  })

  it('检查更新：抛错时 error 提示', async () => {
    const { ElMessage } = await import('element-plus')
    const { CheckForUpdate } = await import('../../../wailsjs/go/main/App')
    CheckForUpdate.mockRejectedValue(new Error('net fail'))
    wrapper = await createWrapper()
    await wrapper.findAll('button').find(b => b.text().includes('检查更新')).trigger('click')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('net fail'))
  })

  it('添加排除目录：回车添加 + 去重', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({ searchExcludeDirs: ['node_modules'] })
    // 切到搜索 tab
    await wrapper.findAll('.settings-nav-item')[2].trigger('click')
    // 搜索 tab 内的添加输入框（搜索 tab 第二个 settings-tags 的 input）
    const addInput = wrapper.findAll('.settings-tags input')[0]
    await addInput.setValue('dist')
    await addInput.trigger('keyup', { key: 'Enter' })
    await nextTick()
    expect(wrapper.text()).toContain('dist')
    // 重复添加不生效
    const addBtn = wrapper.findAll('.settings-tags button')[0]
    await addInput.setValue('dist')
    await addBtn.trigger('click')
    // 仍只有一个 dist tag
    expect(wrapper.text().match(/dist/g)?.length).toBe(1)
    expect(SaveSettings).toHaveBeenCalled()
  })

  it('删除排除目录 tag', async () => {
    wrapper = await createWrapper({ searchExcludeDirs: ['node_modules', 'dist'] })
    await wrapper.findAll('.settings-nav-item')[2].trigger('click')
    expect(wrapper.text()).toContain('node_modules')
    // 点第一个 tag 的 close
    await wrapper.findAll('.tag-close')[0].trigger('click')
    await nextTick()
    expect(wrapper.text()).not.toContain('node_modules')
  })

  it('添加排除文件 + 删除', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({ searchExcludeFiles: ['.log'] })
    await wrapper.findAll('.settings-nav-item')[2].trigger('click')
    // 排除文件区的 input（第二个 settings-tags）
    const fileInput = wrapper.findAll('.settings-tags input')[1]
    await fileInput.setValue('.tmp')
    await fileInput.trigger('keyup', { key: 'Enter' })
    await nextTick()
    expect(wrapper.text()).toContain('.tmp')
    // 删除 .log
    const logTag = wrapper.findAll('.el-tag').find(t => t.text().includes('.log'))
    await logTag.find('.tag-close').trigger('click')
    await nextTick()
    expect(wrapper.text()).not.toContain('.log')
  })

  it('终端 tab：选 gitbash 展示 Git Bash 路径输入', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    const select = wrapper.find('.default-shell-select')
    await select.setValue('gitbash')
    await nextTick()
    expect(wrapper.text()).toContain('Git Bash 路径')
  })

  it('终端 tab：选 wsl 展示 WSL 发行版输入', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    await wrapper.find('.default-shell-select').setValue('wsl')
    await nextTick()
    expect(wrapper.text()).toContain('WSL 发行版')
  })

  it('终端 tab：渲染终端外观三项（字号/字体/回滚行数）', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    expect(wrapper.text()).toContain('终端外观')
    expect(wrapper.text()).toContain('字号')
    expect(wrapper.text()).toContain('字体')
    expect(wrapper.text()).toContain('回滚行数')
    expect(wrapper.find('.terminal-font-size-input').exists()).toBe(true)
    expect(wrapper.find('.terminal-font-select').exists()).toBe(true)
    expect(wrapper.find('.terminal-scrollback-input').exists()).toBe(true)
  })

  it('loadSettings 时经 store 加载已保存的终端外观三字段', async () => {
    wrapper = await createWrapper({ terminalFontSize: 18, terminalFontFamily: 'Consolas', terminalScrollback: 5000 })
    const store = useSettingsStore()
    expect(store.terminalFontSize).toBe(18)
    expect(store.terminalFontFamily).toBe('Consolas')
    expect(store.terminalScrollback).toBe(5000)
    // 数字输入框反映 store 值（设置页与工具栏 A-/A+ 双向同步的数据源）
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    expect(wrapper.find('.terminal-font-size-input').element.value).toBe('18')
  })

  it('字号变更触发 SaveSettings 且写入三字段', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const store = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    const fontSizeInput = wrapper.find('.terminal-font-size-input')
    await fontSizeInput.setValue('20')
    await fontSizeInput.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    expect(saved.terminalFontSize).toBe(20)
    expect(saved.terminalFontFamily).toBe(store.terminalFontFamily)
    expect(saved.terminalScrollback).toBe(store.terminalScrollback)
  })

  it('清空字号/回滚输入框时经 value-on-clear 回写默认值（store 不进 null/undefined）', async () => {
    wrapper = await createWrapper()
    const store = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')

    const fontSizeInput = wrapper.find('.terminal-font-size-input')
    await fontSizeInput.setValue('')
    await fontSizeInput.trigger('change')
    expect(store.terminalFontSize).toBe(14)

    const scrollbackInput = wrapper.find('.terminal-scrollback-input')
    await scrollbackInput.setValue('')
    await scrollbackInput.trigger('change')
    expect(store.terminalScrollback).toBe(5000)
  })

  it('终端外观保存失败时 error 提示', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SaveSettings.mockRejectedValue(new Error('disk full'))
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[1].trigger('click')
    const fontSizeInput = wrapper.find('.terminal-font-size-input')
    await fontSizeInput.setValue('16')
    await fontSizeInput.trigger('change')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('保存终端外观设置失败'))
  })

  it('obsidian 路径变更触发 SaveSettings', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    // general tab 的 obsidian 输入框（placeholder 含 Obsidian）
    const obsInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('Obsidian'))
    await obsInput.setValue('C:\\Obsidian.exe')
    await obsInput.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
  })

  it('修改其他设置项（obsidian 路径）不清空 diff 工具配置', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({ diffToolPath: 'C:\\tools\\diff.exe' })
    const store = useSettingsStore()
    expect(store.diffToolPath).toContain('tools')
    const obsInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('Obsidian'))
    await obsInput.setValue('C:\\Obsidian.exe')
    await obsInput.trigger('change')
    await flushPromises()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    // 全量覆盖写保留 store 中已配置的 diff 工具字段
    expect(saved.diffToolPath).toBe(store.diffToolPath)
    expect(saved.obsidianPath).toBe('C:\\Obsidian.exe')
  })

  it('修改其他设置项（tessoa 路径）随全量覆盖写保存', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const tessoaInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('tessoa'))
    await tessoaInput.setValue('C:\\Tools\\tessoa\\tessoa.exe')
    await tessoaInput.trigger('change')
    await flushPromises()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    expect(saved.tessoaPath).toBe('C:\\Tools\\tessoa\\tessoa.exe')
  })

  it('通用 tab 渲染主题单选（跟随系统/浅色/暗色）', async () => {
    wrapper = await createWrapper()
    expect(wrapper.text()).toContain('主题')
    expect(wrapper.text()).toContain('跟随系统')
    expect(wrapper.text()).toContain('浅色')
    expect(wrapper.text()).toContain('暗色')
  })

  it('主题单选绑定 settingsStore.themeMode（store 变化反映到选中态）', async () => {
    wrapper = await createWrapper()
    // createWrapper 内 setActivePinia 重置 pinia，须在其后取 store，确保与组件同实例
    const settingsStore = useSettingsStore()
    settingsStore.themeMode = 'dark'
    await nextTick()
    const group = wrapper.find('.el-radio-group')
    expect(group.exists()).toBe(true)
    // group stub 经 data-model 暴露当前 modelValue（v-model 绑定 store.themeMode）
    expect(group.attributes('data-model')).toBe('dark')
  })

  it('切换主题为 dark 触发 saveTheme（SaveSettings 被调用）', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const darkRadio = wrapper.find('input[type="radio"][value="dark"]')
    await darkRadio.setValue(true)
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
  })

  it('快捷键：点击可编辑区进入录制态', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    await wrapper.findAll('.shortcut-keys--editable')[0].trigger('click')
    await nextTick()
    expect(wrapper.find('.recording-hint').exists()).toBe(true)
  })

  it('快捷键：录制有效组合后写入 store', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const settingsStore = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const editable = wrapper.findAll('.shortcut-keys--editable')[0]
    await editable.trigger('click')
    await nextTick()
    // 按 Ctrl+K（不与默认/固定冲突）
    await editable.trigger('keydown', { key: 'k', ctrlKey: true })
    await flushPromises()
    expect(settingsStore.shortcutCommandPalette).toBe('Ctrl+K')
  })

  it('快捷键：Escape 取消录制', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const editable = wrapper.findAll('.shortcut-keys--editable')[0]
    await editable.trigger('click')
    await nextTick()
    expect(wrapper.find('.recording-hint').exists()).toBe(true)
    await editable.trigger('keydown', { key: 'Escape' })
    await nextTick()
    expect(wrapper.find('.recording-hint').exists()).toBe(false)
  })

  it('快捷键：与其他可自定义快捷键冲突时 warning', async () => {
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const editable = wrapper.findAll('.shortcut-keys--editable')[0] // commandPalette
    await editable.trigger('click')
    await nextTick()
    // 按 Ctrl+`（toggleTerminal 默认）→ 冲突
    await editable.trigger('keydown', { key: '`', ctrlKey: true })
    await nextTick()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('冲突'))
  })

  it('快捷键：与固定快捷键冲突时 warning', async () => {
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const editable = wrapper.findAll('.shortcut-keys--editable')[0]
    await editable.trigger('click')
    await nextTick()
    // 按 Ctrl+C（固定）→ 冲突
    await editable.trigger('keydown', { key: 'c', ctrlKey: true })
    await nextTick()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('固定快捷键'))
  })

  it('快捷键：录制 Alt+数字（侧边栏固定键）时拒绝且不写入', async () => {
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    const settingsStore = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const editable = wrapper.findAll('.shortcut-keys--editable')[0] // commandPalette
    await editable.trigger('click')
    await nextTick()
    await editable.trigger('keydown', { key: '1', altKey: true })
    await nextTick()
    // store.checkConflict 单点拦截，提示指向侧边栏面板切换
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('侧边栏'))
    expect(settingsStore.shortcutCommandPalette).toBe(DEFAULTS.commandPalette)
  })

  it('快捷键：重置单项恢复默认值', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({ shortcutCommandPalette: 'Ctrl+K' })
    const settingsStore = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    // 非默认 → 展示"重置"按钮
    const resetBtn = wrapper.findAll('button').find(b => b.text() === '重置')
    expect(resetBtn).toBeTruthy()
    await resetBtn.trigger('click')
    expect(settingsStore.shortcutCommandPalette).toBe(DEFAULTS.commandPalette)
  })

  it('快捷键：默认快捷键不展示重置按钮', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    // 全默认 → 无"重置"按钮（单项）
    const resetBtns = wrapper.findAll('button').filter(b => b.text() === '重置')
    expect(resetBtns.length).toBe(0)
  })

  it('快捷键：未配置的可自定义快捷键显示「未设置」占位', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    const rowOf = (action) => wrapper.findAll('.shortcut-item')
      .find(r => r.find('.shortcut-action').text() === action)

    // 打开个人数据面板默认不占固定键（store 默认空串）→ 按键区显示弱化占位
    const promptRow = rowOf('打开个人数据面板')
    expect(promptRow).toBeTruthy()
    expect(promptRow.find('.shortcut-unset').exists()).toBe(true)
    expect(promptRow.find('.shortcut-keys').text()).toContain('未设置')

    // 有默认值的快捷键行不出现占位
    expect(rowOf('打开命令面板').find('.shortcut-unset').exists()).toBe(false)
  })

  it('快捷键：重置所有恢复全部默认', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({
      shortcutCommandPalette: 'Ctrl+K',
      shortcutRename: 'F3'
    })
    const settingsStore = useSettingsStore()
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    await wrapper.findAll('button').find(b => b.text().includes('重置所有')).trigger('click')
    expect(settingsStore.shortcutCommandPalette).toBe(DEFAULTS.commandPalette)
    expect(settingsStore.shortcutRename).toBe(DEFAULTS.rename)
  })
})

// ---- 侧边栏顺序调整区（快捷键 tab 内；上移/下移相邻交换 + 恢复默认）----
describe('SettingsPanel.vue - 侧边栏顺序调整区', () => {
  // 默认顺序自真相源派生（settings.spec.js 同款先例），新增面板零修改跟随
  const DEFAULT_IDS = SIDEBAR_PANELS.map(p => p.id)
  const labelOf = (id) => SIDEBAR_PANELS.find(p => p.id === id).label
  const rowLabel = (i, id = SIDEBAR_PANELS[i].id) => `${i + 1}. ${labelOf(id)}`

  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  const openShortcutsTab = async (settingsOver = {}) => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper(settingsOver)
    await wrapper.findAll('.settings-nav-item')[3].trigger('click')
    return wrapper.findAll('.sidebar-order-item')
  }

  it('默认顺序渲染全部面板行（编号 + label），首尾行上移/下移按钮 disabled', async () => {
    const rows = await openShortcutsTab()
    expect(rows.length).toBe(DEFAULT_IDS.length)
    // 编号+label 自真相源派生；rows[8]/rows[9] 钉「第 9 位是 Alt 固定映射末位、
    // 第 10 位起靠自定义快捷键补位」的产品决策边界
    expect(rows[0].text()).toContain(rowLabel(0))
    expect(rows[8].text()).toContain(rowLabel(8))
    expect(rows[9].text()).toContain(rowLabel(9))
    const last = DEFAULT_IDS.length - 1
    expect(rows[last].text()).toContain(rowLabel(last))
    // 边界禁用：首行无上移、末行无下移（末行下标随面板数派生）
    expect(rows[0].findAll('button').find(b => b.text().includes('上移')).attributes('disabled')).toBeDefined()
    expect(rows[last].findAll('button').find(b => b.text().includes('下移')).attributes('disabled')).toBeDefined()
    expect(rows[0].findAll('button').find(b => b.text().includes('下移')).attributes('disabled')).toBeUndefined()
  })

  it('GetSettings 带 sidebarOrder 时列表按自定义顺序渲染（loadShortcuts 归一化生效）', async () => {
    const head = ['stats', 'directory']
    const rows = await openShortcutsTab({ sidebarOrder: [...head, ...DEFAULT_IDS.filter(id => !head.includes(id))] })
    expect(rows[0].text()).toContain(rowLabel(0, 'stats'))
    expect(rows[1].text()).toContain(rowLabel(1, 'directory'))
  })

  it('上移：相邻交换 + saveSidebarOrder 持久化 + DOM 即时重排', async () => {
    const rows = await openShortcutsTab()
    const settingsStore = useSettingsStore()
    await rows[1].findAll('button').find(b => b.text().includes('上移')).trigger('click')
    // store 顺序：ai 与 directory 交换
    expect(settingsStore.sidebarOrder[0]).toBe('ai')
    expect(settingsStore.sidebarOrder[1]).toBe('directory')
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    expect(SaveSettings).toHaveBeenCalledTimes(1)
    expect(SaveSettings.mock.calls[0][0].sidebarOrder[0]).toBe('ai')
    // DOM 即时重排（orderedPanels computed 响应式）
    await nextTick()
    expect(wrapper.findAll('.sidebar-order-item')[0].text()).toContain(rowLabel(0, 'ai'))
  })

  it('下移：首行下移与第 2 行交换', async () => {
    const rows = await openShortcutsTab()
    const settingsStore = useSettingsStore()
    await rows[0].findAll('button').find(b => b.text().includes('下移')).trigger('click')
    expect(settingsStore.sidebarOrder[0]).toBe('ai')
    expect(settingsStore.sidebarOrder[1]).toBe('directory')
  })

  it('恢复默认：自定义顺序一键回退默认序并持久化', async () => {
    const rows = await openShortcutsTab({ sidebarOrder: ['stats', ...DEFAULT_IDS.filter(id => id !== 'stats')] })
    const settingsStore = useSettingsStore()
    expect(settingsStore.sidebarOrder[0]).toBe('stats')
    await wrapper.findAll('button').find(b => b.text().includes('恢复默认')).trigger('click')
    expect(settingsStore.sidebarOrder).toEqual(DEFAULT_IDS)
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    expect(SaveSettings).toHaveBeenCalledTimes(1)
    await nextTick()
    expect(wrapper.findAll('.sidebar-order-item')[0].text()).toContain(rowLabel(0))
  })
})
// ---- 外部 diff 工具配置 ----

describe('SettingsPanel.vue - 外部 diff 工具配置区', () => {
  let wrapper

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('通用 tab 渲染外部 diff 工具配置区（预设/路径/参数模板）', async () => {
    wrapper = await createWrapper()
    expect(wrapper.text()).toContain('外部 diff 工具')
    expect(wrapper.find('.diff-tool-preset-select').exists()).toBe(true)
    const inputs = wrapper.findAll('input').map(i => i.attributes('placeholder'))
    expect(inputs.some(p => p?.includes('WinMergeU.exe'))).toBe(true)
    expect(inputs).toContain('{left} {right}')
  })

  it('通用 tab 渲染三向合并参数模板行（custom 可编辑提示占位符）', async () => {
    wrapper = await createWrapper()
    expect(wrapper.text()).toContain('三向合并参数模板')
    // custom 预设：输入行可编辑，placeholder 提示四占位符
    wrapper = await createWrapper({ diffToolName: 'custom' })
    const mergeInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('{base}'))
    expect(mergeInput).toBeTruthy()
  })

  it('loadSettings 时经 store 加载已保存的 diff 工具配置', async () => {
    wrapper = await createWrapper({ diffToolName: 'winmerge', diffToolPath: 'C:\\tools\\WinMergeU.exe', diffToolArgs: '{left} {right}' })
    const store = useSettingsStore()
    expect(store.diffToolName).toBe('winmerge')
    expect(store.diffToolPath).toBe('C:\\tools\\WinMergeU.exe')
  })

  it('路径 change 触发 SaveSettings 且写入三个 diffTool 字段', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const pathInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('WinMergeU.exe'))
    await pathInput.setValue('C:\\my\\diff.exe')
    await pathInput.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    expect(saved.diffToolPath).toBe('C:\\my\\diff.exe')
    expect(typeof saved.diffToolName).toBe('string')
    expect(typeof saved.diffToolArgs).toBe('string')
  })

  it('切换预设自动填充默认路径与参数模板并保存', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const store = useSettingsStore()
    const presetSelect = wrapper.find('.diff-tool-preset-select')
    await presetSelect.setValue('vscode')
    await presetSelect.trigger('change')
    await flushPromises()
    expect(store.diffToolName).toBe('vscode')
    expect(store.diffToolPath).toBe('code')
    expect(store.diffToolArgs).toBe('--diff --wait {left} {right}')
    expect(SaveSettings).toHaveBeenCalled()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    expect(saved.diffToolName).toBe('vscode')
  })

  it('已有自定义配置时切换预设需确认，取消则回退选中且不保存', async () => {
    const { ElMessageBox } = await import('element-plus')
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper({ diffToolName: 'custom', diffToolPath: 'C:\my\diff.exe', diffToolArgs: '{left} {right} --extra' })
    const store = useSettingsStore()
    const presetSelect = wrapper.find('.diff-tool-preset-select')
    await presetSelect.setValue('winmerge')
    await presetSelect.trigger('change')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    // 取消：选中回退旧预设，path/args 不被覆盖，未触发保存
    expect(store.diffToolName).toBe('custom')
    expect(store.diffToolPath).toBe('C:\my\diff.exe')
    expect(SaveSettings).not.toHaveBeenCalled()
  })

  it('已有自定义配置时切换预设确认通过则覆盖并保存', async () => {
    const { ElMessageBox } = await import('element-plus')
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    ElMessageBox.confirm.mockResolvedValue()
    wrapper = await createWrapper({ diffToolName: 'custom', diffToolPath: 'C:\my\diff.exe', diffToolArgs: '{left} {right} --extra' })
    const store = useSettingsStore()
    const presetSelect = wrapper.find('.diff-tool-preset-select')
    await presetSelect.setValue('winmerge')
    await presetSelect.trigger('change')
    await flushPromises()
    expect(store.diffToolName).toBe('winmerge')
    expect(store.diffToolPath).toBe(DIFF_TOOL_PRESETS.winmerge.path)
    expect(SaveSettings).toHaveBeenCalled()
  })

  it('预设切换保存失败时提示错误', async () => {
    const { ElMessage } = await import('element-plus')
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockRejectedValue(new Error('disk full'))
    wrapper = await createWrapper()
    const presetSelect = wrapper.find('.diff-tool-preset-select')
    await presetSelect.setValue('vscode')
    await presetSelect.trigger('change')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('保存外部 diff 工具配置失败'))
  })

  it('通用设置合并写：以磁盘为基底，diffTool/themeMode 不经通用保存覆盖', async () => {
    const { GetSettings, SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper({
      diffToolName: 'custom',
      diffToolPath: 'C:\disk\diff.exe',
      diffToolArgs: '{left} {right}',
      themeMode: 'dark'
    })
    const obsInput = wrapper.findAll('input').find(i => i.attributes('placeholder')?.includes('Obsidian'))
    await obsInput.setValue('C:\Obsidian.exe')
    await obsInput.trigger('change')
    await flushPromises()
    const calls = SaveSettings.mock.calls
    expect(calls.length).toBeGreaterThan(0)
    const saved = calls.at(-1)[0]
    // 磁盘 diffTool/themeMode 值原样透传（不被 store 内存值覆盖）
    expect(saved.diffToolPath).toBe('C:\disk\diff.exe')
    expect(saved.themeMode).toBe('dark')
    expect(saved.obsidianPath).toBe('C:\Obsidian.exe')
  })

  it('参数模板 change 触发 SaveSettings', async () => {
    const { SaveSettings } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue(true)
    wrapper = await createWrapper()
    const argsInput = wrapper.findAll('input').find(i => i.attributes('placeholder') === '{left} {right}')
    await argsInput.setValue('{left} {right} --norestore')
    await argsInput.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalled()
    const saved = SaveSettings.mock.calls.at(-1)[0]
    expect(saved.diffToolArgs).toBe('{left} {right} --norestore')
  })
})

// ---- 网络访问分区（浏览器访问通道） ----

describe('SettingsPanel.vue - 网络访问分区', () => {
  let wrapper

  // 切到网络访问 tab（第 5 个导航项）
  async function openNetworkTab() {
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
  }

  // 网络分区开关（class 锚点定位，与通用页 GPU 开关区分）
  function webSwitch() {
    return wrapper.find('input.webserve-switch')
  }

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('渲染浏览器访问分区（开关/绑定地址/运行状态/令牌/访问地址）', async () => {
    wrapper = await createWrapper()
    await openNetworkTab()
    expect(wrapper.text()).toContain('浏览器访问')
    expect(wrapper.text()).toContain('绑定地址')
    expect(wrapper.text()).toContain('运行状态')
    expect(wrapper.text()).toContain('访问令牌')
    expect(wrapper.text()).toContain('访问地址')
    expect(wrapper.text()).toContain('127.0.0.1:36115')
    // 运行中状态 tag
    expect(wrapper.text()).toContain('运行中')
  })

  it('挂载时加载配置与令牌，令牌默认遮蔽展示', async () => {
    wrapper = await createWrapper()
    await openNetworkTab()
    // 64 位令牌遮蔽为 24 个圆点
    expect(wrapper.text()).toContain('•'.repeat(24))
    expect(wrapper.text()).not.toContain('aaaa')
  })

  it('显示切换后令牌明文展示', async () => {
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '显示').trigger('click')
    await nextTick()
    expect(wrapper.text()).toContain('a'.repeat(64))
    // 按钮文案切换为「隐藏」
    expect(wrapper.findAll('button').some(b => b.text() === '隐藏')).toBe(true)
  })

  it('复制令牌成功提示', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '复制').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('a'.repeat(64))
    expect(ElMessage.success).toHaveBeenCalledWith('访问令牌已复制')
  })

  it('回环地址下切换开关直接保存（无风险确认）', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    const sw = webSwitch()
    sw.element.checked = false
    await sw.trigger('change')
    await flushPromises()
    expect(ElMessageBox.confirm).not.toHaveBeenCalled()
    expect(SetWebServeConfig).toHaveBeenCalledWith(false, '127.0.0.1:36115')
  })

  it('非回环地址保存时风险确认取消则不保存并回滚地址', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper()
    await openNetworkTab()
    // 修改绑定地址为非回环（setValue 触发 change → onBindAddressChange）
    const bindInput = wrapper.find('.webserve-bind-input')
    await bindInput.setValue('0.0.0.0:36115')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(SetWebServeConfig).not.toHaveBeenCalled()
    // 回滚：loadWebServeConfig 刷新后地址回到 mock 已保存值
    expect(bindInput.element.value).toBe('127.0.0.1:36115')
  })

  it('非回环地址保存时风险确认通过则保存新地址', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    ElMessageBox.confirm.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    const bindInput = wrapper.find('.webserve-bind-input')
    await bindInput.setValue('192.168.1.5:36115')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '192.168.1.5:36115')
  })

  it('绑定地址非法格式报错且不保存', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    const bindInput = wrapper.find('.webserve-bind-input')
    await bindInput.setValue('no-port-address')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('格式无效'))
    expect(SetWebServeConfig).not.toHaveBeenCalled()
    // 回滚为已保存地址
    expect(bindInput.element.value).toBe('127.0.0.1:36115')
  })

  it('重新生成令牌需二次确认并回填新令牌', async () => {
    const { RegenerateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    const { ElMessage } = await import('element-plus')
    ElMessageBox.confirm.mockResolvedValue()
    RegenerateWebToken.mockResolvedValue('f'.repeat(64))
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '重新生成默认令牌').trigger('click')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalledWith(
      expect.stringContaining('重新输入新令牌'),
      '重新生成默认令牌',
      expect.objectContaining({ type: 'warning' })
    )
    expect(RegenerateWebToken).toHaveBeenCalled()
    // 轮换后自动明文展示新令牌
    expect(wrapper.text()).toContain('f'.repeat(64))
    expect(ElMessage.success).toHaveBeenCalledWith('访问令牌已重新生成')
  })

  it('重新生成成功后同步更新本页令牌持久化（浏览器模式防 401 自锁）', async () => {
    const { RegenerateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    const { clearToken } = await import('../../transport/token')
    ElMessageBox.confirm.mockResolvedValue()
    const newToken = 'e'.repeat(64)
    RegenerateWebToken.mockResolvedValue(newToken)
    window.localStorage.removeItem('workbench.web.token')
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '重新生成默认令牌').trigger('click')
    await flushPromises()
    // 浏览器（serve）模式下本页令牌须同步轮换，否则旧令牌失效后本页后续请求 401 自锁
    expect(window.localStorage.getItem('workbench.web.token')).toBe(newToken)
    clearToken()
  })

  it('重新生成令牌取消则不调用', async () => {
    const { RegenerateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '重新生成默认令牌').trigger('click')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(RegenerateWebToken).not.toHaveBeenCalled()
  })

  // ---- 绑定地址快捷分段切换 ----

  // 分段控件（class 锚点定位）；stub 经 data-model 属性暴露当前选中态
  function bindModeGroup() {
    return wrapper.find('.webserve-bind-mode')
  }

  it('渲染绑定地址分段控件，回环地址时本地选中', async () => {
    wrapper = await createWrapper()
    await openNetworkTab()
    expect(bindModeGroup().exists()).toBe(true)
    expect(bindModeGroup().attributes('data-model')).toBe('local')
    expect(wrapper.text()).toContain('本地 127.0.0.1')
    expect(wrapper.text()).toContain('公网 0.0.0.0')
  })

  it('绑定为 0.0.0.0 时分段选中公网', async () => {
    wrapper = await createWrapper({}, { bindAddress: '0.0.0.0:36115' })
    await openNetworkTab()
    expect(bindModeGroup().attributes('data-model')).toBe('public')
  })

  it('手输自定义地址（后端已保存）时分段无选中', async () => {
    wrapper = await createWrapper({}, { bindAddress: '192.168.1.5:36115' })
    await openNetworkTab()
    expect(bindModeGroup().attributes('data-model')).toBe('')
  })

  it('分段切公网：风险确认通过后保存 0.0.0.0 并回填地址与分段态', async () => {
    const { SetWebServeConfig, GetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    ElMessageBox.confirm.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    // 保存后 loadWebServeConfig 重取配置，mock 返回新地址模拟后端已持久化
    GetWebServeConfig.mockResolvedValue(baseWebServeConfig({ bindAddress: '0.0.0.0:36115' }))
    await bindModeGroup().find('input[type="radio"][value="public"]').setValue(true)
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '0.0.0.0:36115')
    expect(wrapper.find('.webserve-bind-input').element.value).toBe('0.0.0.0:36115')
    expect(bindModeGroup().attributes('data-model')).toBe('public')
  })

  it('分段切公网取消确认：不保存，地址与分段态回弹本地', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper()
    await openNetworkTab()
    await bindModeGroup().find('input[type="radio"][value="public"]').setValue(true)
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(SetWebServeConfig).not.toHaveBeenCalled()
    expect(wrapper.find('.webserve-bind-input').element.value).toBe('127.0.0.1:36115')
    expect(bindModeGroup().attributes('data-model')).toBe('local')
  })

  it('分段切本地：直接保存无风险确认', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper({}, { bindAddress: '0.0.0.0:36115' })
    await openNetworkTab()
    await bindModeGroup().find('input[type="radio"][value="local"]').setValue(true)
    await flushPromises()
    expect(ElMessageBox.confirm).not.toHaveBeenCalled()
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '127.0.0.1:36115')
  })

  it('分段切换沿用当前绑定地址端口', async () => {
    const { SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    SetWebServeConfig.mockResolvedValue()
    ElMessageBox.confirm.mockResolvedValue()
    wrapper = await createWrapper({}, { bindAddress: '127.0.0.1:36999' })
    await openNetworkTab()
    await bindModeGroup().find('input[type="radio"][value="public"]').setValue(true)
    await flushPromises()
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '0.0.0.0:36999')
  })

  it('手输自定义地址保存后分段置空（自定义态）', async () => {
    const { SetWebServeConfig, GetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    // 保存后 loadWebServeConfig 重取配置，mock 返回自定义地址模拟后端已持久化
    GetWebServeConfig.mockResolvedValue(baseWebServeConfig({ bindAddress: '192.168.1.5:36115' }))
    const bindInput = wrapper.find('.webserve-bind-input')
    await bindInput.setValue('192.168.1.5:36115')
    await flushPromises()
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '192.168.1.5:36115')
    expect(bindModeGroup().attributes('data-model')).toBe('')
  })

  // ---- 复制带 token 链接 ----

  // 地址行复制按钮定位（首个地址行为回环 127.0.0.1）
  function firstUrlCopyBtn() {
    return wrapper.findAll('.webserve-url-row button').find(b => b.text() === '复制链接')
  }

  it('每个候选地址行可复制带 token 完整链接并附安全提示', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    await openNetworkTab()
    const rows = wrapper.findAll('.webserve-url-row')
    expect(rows.length).toBe(2)
    await firstUrlCopyBtn().trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(`http://127.0.0.1:36115/?token=${'a'.repeat(64)}`)
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('请勿外发'))
  })

  it('0.0.0.0 候选地址被过滤：不渲染也不产生复制入口', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    wrapper = await createWrapper({}, { accessUrls: ['http://0.0.0.0:36115', 'http://127.0.0.1:36115', 'http://192.168.1.5:36115'] })
    await openNetworkTab()
    // 仅回环 + 局域网两行，0.0.0.0 被防御性过滤
    expect(wrapper.findAll('.webserve-url-row').length).toBe(2)
    expect(wrapper.text()).not.toContain('0.0.0.0:36115')
    await firstUrlCopyBtn().trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(`http://127.0.0.1:36115/?token=${'a'.repeat(64)}`)
  })

  it('令牌未生成时复制链接给出警示且不写入剪贴板', async () => {
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    const { ElMessage } = await import('element-plus')
    // 挂载前即令牌为空（loadWebServeConfig 挂载时取令牌，挂载后覆盖不生效）
    wrapper = await createWrapper({}, {}, '')
    await openNetworkTab()
    await firstUrlCopyBtn().trigger('click')
    await flushPromises()
    expect(writeText).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('未生成'))
  })
})

// ---- TLS 设置区（内置 TLS：开关 + 证书路径留空 = 自签引导）----

describe('SettingsPanel.vue - TLS 设置区', () => {
  let wrapper

  async function openNetworkTab() {
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
  }

  function tlsSwitch() {
    return wrapper.find('input.webserve-tls-switch')
  }

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('TLS 开关默认关闭（settings 无 tls 字段时零值语义 = 纯 HTTP）', async () => {
    wrapper = await createWrapper()
    await openNetworkTab()
    expect(tlsSwitch().exists()).toBe(true)
    expect(tlsSwitch().element.checked).toBe(false)
  })

  it('loadWebServeConfig 读取已保存的 TLS 开关与证书路径', async () => {
    wrapper = await createWrapper({
      webServe: { enabled: true, bindAddress: '127.0.0.1:36115', tls: true, tlsCertPath: 'C:\\certs\\fullchain.pem', tlsKeyPath: 'C:\\certs\\privkey.pem' }
    })
    await openNetworkTab()
    expect(tlsSwitch().element.checked).toBe(true)
    const inputs = wrapper.findAll('.webserve-tls-input')
    expect(inputs.length).toBe(2)
    expect(inputs[0].element.value).toBe('C:\\certs\\fullchain.pem')
    expect(inputs[1].element.value).toBe('C:\\certs\\privkey.pem')
  })

  it('开启 TLS 保存：SaveSettings 收到 tls=true 与路径字段，SetWebServeConfig 使运行时生效', async () => {
    const { SaveSettings, SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue()
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    const sw = tlsSwitch()
    sw.element.checked = true
    await sw.trigger('change')
    await flushPromises()
    expect(SaveSettings).toHaveBeenCalledTimes(1)
    const payload = SaveSettings.mock.calls[0][0]
    expect(payload.webServe.tls).toBe(true)
    expect(payload.webServe.tlsCertPath).toBe('')
    expect(payload.webServe.tlsKeyPath).toBe('')
    // 未改段原样保留（整体提交语义）
    expect(payload.webServe.enabled).toBe(true)
    expect(payload.webServe.bindAddress).toBe('127.0.0.1:36115')
    expect(SetWebServeConfig).toHaveBeenCalledWith(true, '127.0.0.1:36115')
  })

  it('证书路径 change 透传到 SaveSettings（合并写基底）', async () => {
    const { SaveSettings, SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    SaveSettings.mockResolvedValue()
    SetWebServeConfig.mockResolvedValue()
    wrapper = await createWrapper()
    await openNetworkTab()
    // 先开 TLS 再填路径（路径输入仅在开启态渲染）
    const sw = tlsSwitch()
    sw.element.checked = true
    await sw.trigger('change')
    await flushPromises()
    const inputs = wrapper.findAll('.webserve-tls-input')
    await inputs[0].setValue('C:\\certs\\fullchain.pem')
    await inputs[0].trigger('change')
    await flushPromises()
    const payload = SaveSettings.mock.calls[SaveSettings.mock.calls.length - 1][0]
    expect(payload.webServe.tls).toBe(true)
    expect(payload.webServe.tlsCertPath).toBe('C:\\certs\\fullchain.pem')
    expect(payload.webServe.tlsKeyPath).toBe('')
  })

  it('E_TLS_CERT_INVALID 错误分流：证书无效错误提示', async () => {
    const { SaveSettings, SetWebServeConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SaveSettings.mockResolvedValue()
    SetWebServeConfig.mockRejectedValue({ code: 'E_TLS_CERT_INVALID', message: 'TLS 证书加载失败：私钥与证书不配对' })
    wrapper = await createWrapper()
    await openNetworkTab()
    const sw = tlsSwitch()
    sw.element.checked = true
    await sw.trigger('change')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith(expect.stringContaining('TLS 证书加载失败'))
  })
})

// ---- 令牌管理区（多 token：列表 / 新建明文一次性回显 / 撤销确认 / 状态 tag 分流）----

describe('SettingsPanel.vue - 令牌管理区', () => {
  let wrapper

  async function openNetworkTab() {
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
  }

  const rec = (over = {}) => ({
    id: 'tok-1',
    name: '手机',
    hash: '1'.repeat(64),
    createdAt: 1735689600,
    lastUsedAt: 0,
    expiresAt: 0,
    revoked: false,
    ...over
  })

  // ListWebTokens 条目形状（对齐 model.WebTokenStatus：record + onlineConns，
  // 连接管控任务）；rec() 保持纯 WebTokenRecord（CreateWebToken.record 消费）
  const tok = (over = {}, onlineConns = 0) => ({ record: rec(over), onlineConns })

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('列表渲染名称与状态 tag（有效/已过期/已撤销分流）', async () => {
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      tok({ id: 'tok-1', name: '手机' }),
      tok({ id: 'tok-2', name: '旧设备', expiresAt: 1000, revoked: false }),
      tok({ id: 'tok-3', name: '遗失设备', revoked: true })
    ])
    await openNetworkTab()
    expect(wrapper.text()).toContain('令牌管理')
    expect(wrapper.text()).toContain('手机')
    expect(wrapper.text()).toContain('旧设备')
    expect(wrapper.text()).toContain('遗失设备')
    const tags = wrapper.findAll('.token-list-row .el-tag')
    expect(tags.length).toBe(3)
    expect(tags[0].text()).toBe('有效')
    expect(tags[1].text()).toBe('已过期')
    expect(tags[2].text()).toBe('已撤销')
  })

  it('在线连接数徽标：onlineConns > 0 显示成功态徽标，0 隐藏', async () => {
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      tok({ id: 'tok-1', name: '手机' }, 2),
      tok({ id: 'tok-2', name: '闲置设备' }, 0)
    ])
    await openNetworkTab()
    const rows = wrapper.findAll('.token-list-row')
    expect(rows.length).toBe(2)
    // 在线徽标：计数与成功语义（与状态 tag 同 el-tag 形态）
    const badges = wrapper.findAll('.token-list-row .token-online-badge')
    expect(badges.length).toBe(1)
    expect(badges[0].text()).toBe('在线 2')
    // onlineConns=0 的行不渲染徽标
    expect(rows[1].find('.token-online-badge').exists()).toBe(false)
  })

  it('已撤销记录不显示撤销按钮，未撤销记录显示', async () => {
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      tok({ id: 'tok-1', name: '手机' }),
      tok({ id: 'tok-3', name: '遗失设备', revoked: true })
    ])
    await openNetworkTab()
    const rows = wrapper.findAll('.token-list-row')
    expect(rows.length).toBe(2)
    expect(rows[0].findAll('button').some(b => b.text() === '撤销')).toBe(true)
    expect(rows[1].findAll('button').some(b => b.text() === '撤销')).toBe(false)
  })

  it('新建令牌：调 CreateWebToken 且明文一次性回显（仅此一处可见）', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    const plain = 'b'.repeat(64)
    CreateWebToken.mockResolvedValue({ plainText: plain, record: rec({ id: 'tok-new', name: 'Mac' }) })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.find('input.token-name-input').setValue('Mac')
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    expect(CreateWebToken).toHaveBeenCalledWith('Mac', 0) // 永久档 expiresAt=0
    // 明文回显仅出现在 el-alert 内（列表只含哈希不含明文）
    expect(wrapper.text()).toContain(plain)
    expect(wrapper.text()).toContain('仅显示一次')
  })

  it('新建 7 天档：expiresAt 为当前时间 + 7 天（unix 秒）', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    CreateWebToken.mockResolvedValue({ plainText: 'b'.repeat(64), record: rec() })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.find('input.token-name-input').setValue('手机')
    // 切 7 天档（el-select stub 原生 select change）
    await wrapper.find('select.token-expiry-select').setValue('7')
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    const [, expiresAt] = CreateWebToken.mock.calls[0]
    const now = Math.floor(Date.now() / 1000)
    expect(expiresAt).toBeGreaterThanOrEqual(now + 7 * 86400 - 5)
    expect(expiresAt).toBeLessThanOrEqual(now + 7 * 86400 + 5)
  })

  it('新建名称为空时前端预拦截，不调 CreateWebToken', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    expect(CreateWebToken).not.toHaveBeenCalled()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('令牌名称'))
  })

  it('新建失败走 handleError 分流（E_TOKEN_EXPIRY_INVALID 预期拒绝 warning）', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    CreateWebToken.mockRejectedValue({ code: 'E_TOKEN_EXPIRY_INVALID', message: '有效期必须晚于当前时间' })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.find('input.token-name-input').setValue('Mac')
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalledWith('有效期必须晚于当前时间')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })

  it('明文回显 alert 关闭后明文不可再取', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    const plain = 'c'.repeat(64)
    CreateWebToken.mockResolvedValue({ plainText: plain, record: rec() })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.find('input.token-name-input').setValue('Mac')
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain(plain)
    // el-alert stub 的关闭入口（真实组件右上角 close 图标）触发 @close 清空
    await wrapper.find('.el-alert__close').trigger('click')
    await nextTick()
    expect(wrapper.text()).not.toContain(plain)
  })

  it('撤销令牌：单次确认通过后调 RevokeWebToken 并刷新列表', async () => {
    const { RevokeWebToken, ListWebTokens } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockResolvedValue()
    RevokeWebToken.mockResolvedValue()
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [tok({ id: 'tok-1', name: '手机' })])
    await openNetworkTab()
    // 撤销后刷新列表：mock 重设为已撤销态（createWrapper 的默认 mock 已返回未撤销初态）
    ListWebTokens.mockResolvedValue([tok({ id: 'tok-1', name: '手机', revoked: true })])
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '撤销').trigger('click')
    await flushPromises()
    // 单次确认（confirm-dialog 单次确认形态：confirm 恰一次）
    expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
    expect(RevokeWebToken).toHaveBeenCalledWith('tok-1')
    // 撤销后刷新列表，状态 tag 翻转为已撤销
    const tags = wrapper.findAll('.token-list-row .el-tag')
    expect(tags.length).toBe(1)
    expect(tags[0].text()).toBe('已撤销')
  })

  it('撤销确认取消则不调用 RevokeWebToken', async () => {
    const { RevokeWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '撤销').trigger('click')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
    expect(RevokeWebToken).not.toHaveBeenCalled()
  })

  it('撤销失败走 handleError 分流（E_TOKEN_NOT_FOUND 预期拒绝 warning）', async () => {
    const { RevokeWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessage, ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockResolvedValue()
    RevokeWebToken.mockRejectedValue({ code: 'E_TOKEN_NOT_FOUND', message: '令牌不存在或已被删除，请刷新列表' })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '撤销').trigger('click')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalledWith('令牌不存在或已被删除，请刷新列表')
  })

  it('复制一次性明文到剪贴板', async () => {
    const { CreateWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    const writeText = vi.fn().mockResolvedValue()
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    CreateWebToken.mockResolvedValue({ plainText: 'd'.repeat(64), record: rec() })
    wrapper = await createWrapper()
    await openNetworkTab()
    await wrapper.find('input.token-name-input').setValue('Mac')
    await wrapper.findAll('button').find(b => b.text() === '新建令牌').trigger('click')
    await flushPromises()
    await wrapper.find('.token-plain-row button').trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith('d'.repeat(64))
    expect(ElMessage.success).toHaveBeenCalledWith(expect.stringContaining('妥善保存'))
  })

  it('令牌列表拉取失败静默保留空态，不阻塞设置页', async () => {
    const { ListWebTokens } = await import('../../../wailsjs/go/main/App')
    ListWebTokens.mockRejectedValue(new Error('list fail'))
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, null)
    await openNetworkTab()
    expect(wrapper.text()).toContain('暂无令牌记录')
  })
})

// ---- 审计历史入口（连接管控三期，纯桌面面：浏览器通道隐藏 + 后端 RPC 面屏蔽） ----

describe('SettingsPanel.vue - 审计历史入口', () => {
  let wrapper = null

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('桌面通道（默认）渲染入口，点击打开审计历史弹窗', async () => {
    wrapper = await createWrapper()
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
    const btn = wrapper.findAll('button').find(b => b.text() === '查看审计日志')
    expect(btn).toBeTruthy()
    await btn.trigger('click')
    await nextTick()
    // v-model 透传：子组件 modelValue 置 true（子组件内部加载链由其专属 spec 覆盖）
    expect(wrapper.findComponent(AuditHistoryDialog).props('modelValue')).toBe(true)
  })

  it('浏览器通道（isBrowserChannel）隐藏入口（隐私红线）', async () => {
    // 组件在模块求值期捕获通道归属，须重置模块注册表后以 true 形态重新求值；
    // doMock 不提升、仅作用于本次动态导入
    vi.resetModules()
    vi.doMock('../../transport', () => ({ isBrowserChannel: () => true }))
    try {
      const { default: BrowserSettingsPanel } = await import('../SettingsPanel.vue')
      const pinia = createPinia()
      setActivePinia(pinia)
      const { GetSettings, GetAppVersion, GetShellConfigs, GetWebServeConfig, GetWebServeToken, ListWebTokens } = await import('../../../wailsjs/go/main/App')
      GetSettings.mockResolvedValue(baseSettings())
      GetAppVersion.mockResolvedValue('1.0.0')
      GetShellConfigs.mockResolvedValue([])
      GetWebServeConfig.mockResolvedValue(baseWebServeConfig())
      GetWebServeToken.mockResolvedValue('a'.repeat(64))
      ListWebTokens.mockResolvedValue([])
      const uiStore = useUiStore()
      uiStore.settingsVisible = true
      wrapper = mount(BrowserSettingsPanel, { global: { stubs, plugins: [pinia] } })
      await flushPromises()
      await wrapper.findAll('.settings-nav-item')[4].trigger('click')
      expect(wrapper.findAll('button').some(b => b.text() === '查看审计日志')).toBe(false)
    } finally {
      vi.doUnmock('../../transport')
      vi.resetModules()
    }
  })
})

// ---- 令牌封禁区（连接管控四期：封禁徽标 / 封禁解封按钮 / 弹窗接线）----

describe('SettingsPanel.vue - 令牌封禁区', () => {
  let wrapper

  async function openNetworkTab() {
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
  }

  const rec = (over = {}) => ({
    id: 'tok-1',
    name: '手机',
    hash: '1'.repeat(64),
    createdAt: 1735689600,
    lastUsedAt: 0,
    expiresAt: 0,
    revoked: false,
    ...over
  })

  const tok = (over = {}, onlineConns = 0) => ({ record: rec(over), onlineConns })

  // 封禁状态在 WebTokenStatus 顶层（join 形态，非 record 内）——对齐后端 ListWebTokens
  const withBan = (item, banOver = {}) => ({
    ...item,
    banned: true,
    bannedUntil: 0,
    banReason: '',
    ...banOver
  })

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  it('封禁徽标四态：永久/定时未到期/已过期/未封禁（reason 以 title 展示）', async () => {
    const futureUntil = Math.floor(Date.now() / 1000) + 3600
    const pastUntil = Math.floor(Date.now() / 1000) - 100
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      withBan(tok({ id: 'tok-1', name: '永久封禁' }), { banReason: '疑似泄露' }),
      withBan(tok({ id: 'tok-2', name: '限时封禁' }), { bannedUntil: futureUntil, banReason: '' }),
      withBan(tok({ id: 'tok-3', name: '过期封禁' }), { bannedUntil: pastUntil }),
      tok({ id: 'tok-4', name: '正常设备' })
    ])
    await openNetworkTab()
    const rows = wrapper.findAll('.token-list-row')
    expect(rows.length).toBe(4)
    // 永久：warning 语义 + reason title
    const badges = wrapper.findAll('.token-ban-badge')
    expect(badges.length).toBe(3)
    expect(badges[0].text()).toBe('已封禁（永久）')
    expect(badges[0].classes()).toContain('tag-warning')
    expect(badges[0].attributes('title')).toBe('疑似泄露')
    // 定时未到期：「已封禁 · 至 <时间>」warning 语义
    expect(badges[1].text()).toContain('已封禁 · 至 ')
    expect(badges[1].classes()).toContain('tag-warning')
    expect(badges[1].attributes('title')).toBe('')
    // 已过期：info 语义（记录保留、拒连已失效——对齐后端懒过期口径）
    expect(badges[2].text()).toBe('封禁已过期')
    expect(badges[2].classes()).toContain('tag-info')
    // 未封禁条目无徽标
    expect(rows[3].find('.token-ban-badge').exists()).toBe(false)
  })

  it('按钮分流：未封禁显示封禁、已封禁显示解封、已撤销两者皆无', async () => {
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      tok({ id: 'tok-1', name: '正常设备' }),
      withBan(tok({ id: 'tok-2', name: '已封设备' })),
      tok({ id: 'tok-3', name: '遗失设备', revoked: true })
    ])
    await openNetworkTab()
    const rows = wrapper.findAll('.token-list-row')
    expect(rows[0].findAll('button').some(b => b.text() === '封禁')).toBe(true)
    expect(rows[0].findAll('button').some(b => b.text() === '解封')).toBe(false)
    expect(rows[1].findAll('button').some(b => b.text() === '封禁')).toBe(false)
    expect(rows[1].findAll('button').some(b => b.text() === '解封')).toBe(true)
    // 已撤销条目封禁被后端 E_TOKEN_REVOKED 拒绝，前端不渲染两入口
    expect(rows[2].findAll('button').some(b => b.text() === '封禁')).toBe(false)
    expect(rows[2].findAll('button').some(b => b.text() === '解封')).toBe(false)
  })

  it('封禁按钮打开共享弹窗（目标为条目记录，connections 透传）', async () => {
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [tok({ id: 'tok-1', name: '手机' })])
    await openNetworkTab()
    expect(wrapper.findComponent({ name: 'BanTokenDialog' }).props('modelValue')).toBe(false)
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '封禁').trigger('click')
    await nextTick()
    const dialog = wrapper.findComponent({ name: 'BanTokenDialog' })
    expect(dialog.props('modelValue')).toBe(true)
    expect(dialog.props('token')).toEqual({ id: 'tok-1', name: '手机' })
    expect(Array.isArray(dialog.props('connections'))).toBe(true)
  })

  it('弹窗 @banned 刷新令牌列表（封禁状态 join 透出为徽标）', async () => {
    const { ListWebTokens } = await import('../../../wailsjs/go/main/App')
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [tok({ id: 'tok-1', name: '手机' })])
    await openNetworkTab()
    const callsBefore = ListWebTokens.mock.calls.length
    ListWebTokens.mockResolvedValue([
      withBan(tok({ id: 'tok-1', name: '手机' }), { banReason: '疑似泄露' })
    ])
    wrapper.findComponent({ name: 'BanTokenDialog' }).vm.$emit('banned')
    await flushPromises()
    expect(ListWebTokens.mock.calls.length).toBeGreaterThan(callsBefore)
    expect(wrapper.find('.token-ban-badge').text()).toBe('已封禁（永久）')
  })

  it('解封：单次确认通过后调 UnbanWebToken 并刷新列表（徽标消失）', async () => {
    const { UnbanWebToken, ListWebTokens } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockResolvedValue()
    UnbanWebToken.mockResolvedValue()
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      withBan(tok({ id: 'tok-1', name: '手机' }))
    ])
    await openNetworkTab()
    // 解封后刷新列表：mock 重设为未封禁态
    ListWebTokens.mockResolvedValue([tok({ id: 'tok-1', name: '手机' })])
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '解封').trigger('click')
    await flushPromises()
    // 单次确认（confirm-dialog 单次确认形态：confirm 恰一次）
    expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
    const [message, title] = ElMessageBox.confirm.mock.calls[0]
    expect(title).toBe('解封访问令牌')
    expect(message).toContain('手机')
    expect(UnbanWebToken).toHaveBeenCalledTimes(1)
    expect(UnbanWebToken).toHaveBeenCalledWith('tok-1')
    // 刷新后徽标消失（恢复可达）
    expect(wrapper.find('.token-ban-badge').exists()).toBe(false)
  })

  it('解封确认取消则不调用 UnbanWebToken', async () => {
    const { UnbanWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockRejectedValue('cancel')
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      withBan(tok({ id: 'tok-1', name: '手机' }))
    ])
    await openNetworkTab()
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '解封').trigger('click')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalledTimes(1)
    expect(UnbanWebToken).not.toHaveBeenCalled()
  })

  it('解封失败走 handleError 分流（E_TOKEN_NOT_FOUND 预期拒绝 warning）', async () => {
    const { UnbanWebToken } = await import('../../../wailsjs/go/main/App')
    const { ElMessage, ElMessageBox } = await import('element-plus')
    ElMessageBox.confirm.mockResolvedValue()
    UnbanWebToken.mockRejectedValue({ code: 'E_TOKEN_NOT_FOUND', message: '令牌不存在或已被删除，请刷新列表' })
    wrapper = await createWrapper({}, {}, 'a'.repeat(64), null, [
      withBan(tok({ id: 'tok-1', name: '手机' }))
    ])
    await openNetworkTab()
    await wrapper.findAll('.token-list-row button').find(b => b.text() === '解封').trigger('click')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalledWith('令牌不存在或已被删除，请刷新列表')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })
})

// ---- 自动封禁参数区（连接管控六期：四参数表单 + 保存+生效单点 + 恢复默认） ----

describe('SettingsPanel.vue - 自动封禁参数区', () => {
  let wrapper = null

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  // el-input-number 全局 stub 渲染为 <input class="el-input-number">（值在
  // element.value），选择器经 class 命中 stub input 本体
  function ipbanInputs() {
    return wrapper.findAll('.ipban-field input.el-input-number')
  }

  async function openNetwork(settingsOver = undefined) {
    wrapper = await createWrapper(settingsOver)
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
    await nextTick()
  }

  it('渲染六参数表单与操作按钮，GetSettings ipban 段回填（含十期趋势窗口）', async () => {
    await openNetwork({
      ipban: { threshold: 20, windowMinutes: 30, durationMinutes: 10, maxBanDurationMinutes: 120, aggregateSuggestThreshold: 7, trendWindowDays: 14 }
    })
    expect(wrapper.text()).toContain('自动封禁')
    const numbers = ipbanInputs()
    expect(numbers.length).toBe(6)
    expect(numbers[0].element.value).toBe('20')
    expect(numbers[1].element.value).toBe('30')
    expect(numbers[2].element.value).toBe('10')
    expect(numbers[3].element.value).toBe('120')
    expect(numbers[4].element.value).toBe('7')
    expect(numbers[5].element.value).toBe('14')
    expect(wrapper.text()).toContain('聚合建议阈值')
    expect(wrapper.text()).toContain('趋势窗口')
    expect(wrapper.findAll('button').some(b => b.text() === '恢复默认')).toBe(true)
    expect(wrapper.findAll('button').some(b => b.text() === '保存并生效')).toBe(true)
  })

  it('段缺失（老配置）回填默认值（含九期聚合建议阈值与十期趋势窗口）', async () => {
    await openNetwork()
    const numbers = ipbanInputs()
    expect(numbers[0].element.value).toBe('10')
    expect(numbers[1].element.value).toBe('10')
    expect(numbers[2].element.value).toBe('5')
    expect(numbers[3].element.value).toBe('60')
    expect(numbers[4].element.value).toBe('3')
    expect(numbers[5].element.value).toBe('7')
  })

  it('保存调用 SetIPBanConfig 七参（六参 + 白名单）并提示即时生效，随后回读归一值刷新表单', async () => {
    const { SetIPBanConfig, GetSettings } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetIPBanConfig.mockResolvedValue()
    // 首次 GetSettings（挂载回填）返回默认；保存后回读返回封顶被后端收敛的形态
    GetSettings.mockResolvedValueOnce(baseSettings())
      .mockResolvedValue(baseSettings({
        ipban: { threshold: 5, windowMinutes: 10, durationMinutes: 60, maxBanDurationMinutes: 60, whitelist: [] }
      }))
    await openNetwork()
    const numbers = ipbanInputs()
    await numbers[0].setValue('5')
    await numbers[2].setValue('60')
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(SetIPBanConfig).toHaveBeenCalledTimes(1)
    // 七参序：threshold/window/duration/maxBan/聚合建议阈值/趋势窗口/白名单（白名单恒末位）
    expect(SetIPBanConfig).toHaveBeenCalledWith(5, 10, 60, 60, 3, 7, [])
    expect(ElMessage.success).toHaveBeenCalledWith('自动封禁参数已保存并即时生效')
    // 回读归一值刷新表单（封顶=基础时长的收敛形态以生效值为准）
    expect(ipbanInputs()[3].element.value).toBe('60')
  })

  it('聚合建议阈值（九期）：保存透传第五位参，回读归一值刷新表单（越界后端收敛以生效值为准）', async () => {
    const { SetIPBanConfig, GetSettings } = await import('../../../wailsjs/go/main/App')
    SetIPBanConfig.mockResolvedValue()
    await openNetwork()
    // 覆盖恒定实现（openNetwork 期初次回填已消费 createWrapper 默认 mock），
    // 保存回读拿归一后段值（对齐「保存后回读白名单归一值」用例的 mock 时序先例）
    GetSettings.mockResolvedValue(baseSettings({
      ipban: { threshold: 10, windowMinutes: 10, durationMinutes: 5, maxBanDurationMinutes: 60, aggregateSuggestThreshold: 50, whitelist: [] }
    }))
    const numbers = ipbanInputs()
    // 输入越上限（前端 min/max 已挡边界，此处模拟直接改值形态）仍透传，后端 clamp 收敛
    await numbers[4].setValue('99')
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(SetIPBanConfig).toHaveBeenCalledWith(10, 10, 5, 60, 99, 7, [])
    // 回读归一值（后端收敛到上限 50）刷新表单
    expect(ipbanInputs()[4].element.value).toBe('50')
  })

  it('趋势窗口（十期）：保存透传第六位参（白名单恒末位），回读归一值刷新表单（越界后端收敛以生效值为准）', async () => {
    const { SetIPBanConfig, GetSettings } = await import('../../../wailsjs/go/main/App')
    SetIPBanConfig.mockResolvedValue()
    await openNetwork()
    GetSettings.mockResolvedValue(baseSettings({
      ipban: { threshold: 10, windowMinutes: 10, durationMinutes: 5, maxBanDurationMinutes: 60, trendWindowDays: 30, whitelist: [] }
    }))
    const numbers = ipbanInputs()
    // 输入越上限（前端 min/max 已挡边界，此处模拟直接改值形态）仍透传，后端 clamp 收敛
    await numbers[5].setValue('99')
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(SetIPBanConfig).toHaveBeenCalledWith(10, 10, 5, 60, 3, 99, [])
    // 回读归一值（后端收敛到上限 30）刷新表单
    expect(ipbanInputs()[5].element.value).toBe('30')
  })

  it('白名单编辑器（七期）：GetSettings 回填列表渲染为行，空列表显占位', async () => {
    await openNetwork({
      ipban: { threshold: 10, windowMinutes: 10, durationMinutes: 5, maxBanDurationMinutes: 60, whitelist: ['10.0.0.0/8', '192.168.1.20'] }
    })
    const rows = wrapper.findAll('.ipban-whitelist-row')
    expect(rows.length).toBe(2)
    expect(rows[0].find('input').element.value).toBe('10.0.0.0/8')
    expect(rows[1].find('input').element.value).toBe('192.168.1.20')
    // 空列表占位
    await rows[0].findAll('button').find(b => b.text() === '删除').trigger('click')
    await rows[0].findAll('button').find(b => b.text() === '删除').trigger('click')
    await nextTick()
    expect(wrapper.find('.ipban-whitelist-empty').text()).toContain('无可信网段')
  })

  it('白名单添加行 + 保存提取字符串列表透传第七参（白名单恒末位）', async () => {
    const { SetIPBanConfig } = await import('../../../wailsjs/go/main/App')
    SetIPBanConfig.mockResolvedValue()
    await openNetwork()
    expect(wrapper.find('.ipban-whitelist-empty').exists()).toBe(true)
    await wrapper.findAll('button').find(b => b.text() === '添加网段').trigger('click')
    await wrapper.findAll('button').find(b => b.text() === '添加网段').trigger('click')
    await nextTick()
    const rows = wrapper.findAll('.ipban-whitelist-row')
    await rows[0].find('input').setValue('10.0.0.0/8')
    await rows[1].find('input').setValue('  ')
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    // 空白行静默剔除，非空行透传
    expect(SetIPBanConfig).toHaveBeenCalledWith(10, 10, 5, 60, 3, 7, ['10.0.0.0/8'])
  })

  it('白名单非法条目行级标红 + 保存前置拦截不透传', async () => {
    const { SetIPBanConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetIPBanConfig.mockResolvedValue()
    await openNetwork()
    await wrapper.findAll('button').find(b => b.text() === '添加网段').trigger('click')
    await nextTick()
    const row = wrapper.findAll('.ipban-whitelist-row')[0]
    await row.find('input').setValue('not-a-cidr')
    await nextTick()
    expect(row.find('.ipban-whitelist-row-error').text()).toContain('格式无效')
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalledWith(expect.stringContaining('格式非法'))
    expect(SetIPBanConfig).not.toHaveBeenCalled()
  })

  it('保存后回读白名单归一值刷新行列表（非法条目被后端剔除，表单与生效集一致）', async () => {
    const { SetIPBanConfig, GetSettings } = await import('../../../wailsjs/go/main/App')
    SetIPBanConfig.mockResolvedValue()
    await openNetwork()
    // 覆盖恒定实现（openNetwork 期初次回填已消费 createWrapper 默认 mock），
    // 保存回读拿归一后白名单（后端剔除非法条目后的生效集）
    GetSettings.mockResolvedValue(baseSettings({
      ipban: { threshold: 10, windowMinutes: 10, durationMinutes: 5, maxBanDurationMinutes: 60, whitelist: ['10.0.0.0/8'] }
    }))
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    const rows = wrapper.findAll('.ipban-whitelist-row')
    expect(rows.length).toBe(1)
    expect(rows[0].find('input').element.value).toBe('10.0.0.0/8')
  })

  it('恢复默认回填六项默认值（不触发保存，含十期趋势窗口）', async () => {
    const { SetIPBanConfig } = await import('../../../wailsjs/go/main/App')
    await openNetwork({
      ipban: { threshold: 50, windowMinutes: 60, durationMinutes: 30, maxBanDurationMinutes: 600, aggregateSuggestThreshold: 25, trendWindowDays: 30 }
    })
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '恢复默认').trigger('click')
    await nextTick()
    const numbers = ipbanInputs()
    expect(numbers[0].element.value).toBe('10')
    expect(numbers[1].element.value).toBe('10')
    expect(numbers[2].element.value).toBe('5')
    expect(numbers[3].element.value).toBe('60')
    expect(numbers[4].element.value).toBe('3')
    expect(numbers[5].element.value).toBe('7')
    expect(SetIPBanConfig).not.toHaveBeenCalled()
  })

  it('保存失败走 handleError 分流（非预期拒绝 error 提示拼前缀）', async () => {
    const { SetIPBanConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetIPBanConfig.mockRejectedValue({ message: '保存设置失败: 磁盘满' })
    await openNetwork()
    await wrapper.find('.ipban-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith('保存自动封禁参数失败: 保存设置失败: 磁盘满')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })
})

// ---- 审计日志留存区（连接管控十一期：两参数表单 + 保存+生效单点 + 恢复默认） ----

describe('SettingsPanel.vue - 审计日志留存区', () => {
  let wrapper = null

  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    if (wrapper) {
      wrapper.unmount()
      wrapper = null
    }
  })

  // el-input-number 全局 stub 渲染为 <input class="el-input-number">（值在
  // element.value），选择器经 class 命中 stub input 本体
  function auditInputs() {
    return wrapper.findAll('.audit-field input.el-input-number')
  }

  async function openNetwork(settingsOver = undefined) {
    wrapper = await createWrapper(settingsOver)
    await wrapper.findAll('.settings-nav-item')[4].trigger('click')
    await nextTick()
  }

  it('渲染两参数表单与操作按钮，GetSettings audit 段回填', async () => {
    await openNetwork({ audit: { maxBytesMB: 8, depth: 4 } })
    expect(wrapper.text()).toContain('审计日志留存')
    const numbers = auditInputs()
    expect(numbers.length).toBe(2)
    expect(numbers[0].element.value).toBe('8')
    expect(numbers[1].element.value).toBe('4')
    expect(wrapper.text()).toContain('单文件上限')
    expect(wrapper.text()).toContain('轮转链深度')
    // 按钮查找限定 .audit-actions 容器：网络分区现有多个「保存并生效/恢复默认」
    // 小节（自动封禁先入模板），findAll 全局扫描会命中他节按钮
    const actions = wrapper.find('.audit-actions')
    expect(actions.findAll('button').some(b => b.text() === '恢复默认')).toBe(true)
    expect(actions.findAll('button').some(b => b.text() === '保存并生效')).toBe(true)
  })

  it('段缺失（老配置）回填默认值（5MB / 6 档）', async () => {
    await openNetwork()
    const numbers = auditInputs()
    expect(numbers[0].element.value).toBe('5')
    expect(numbers[1].element.value).toBe('6')
  })

  it('保存调用 SetAuditConfig 双参并提示即时生效，随后回读归一值刷新表单', async () => {
    const { SetAuditConfig, GetSettings } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetAuditConfig.mockResolvedValue()
    // 首次 GetSettings（挂载回填）返回默认；保存后回读返回后端收敛形态
    GetSettings.mockResolvedValueOnce(baseSettings())
      .mockResolvedValue(baseSettings({ audit: { maxBytesMB: 20, depth: 10 } }))
    await openNetwork()
    const numbers = auditInputs()
    await numbers[0].setValue('20')
    await numbers[1].setValue('10')
    await wrapper.find('.audit-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(SetAuditConfig).toHaveBeenCalledTimes(1)
    // 双参序：maxBytesMB / depth
    expect(SetAuditConfig).toHaveBeenCalledWith(20, 10)
    expect(ElMessage.success).toHaveBeenCalledWith('审计留存参数已保存并即时生效')
    // 回读归一值刷新表单（以生效值为准）
    expect(auditInputs()[0].element.value).toBe('20')
    expect(auditInputs()[1].element.value).toBe('10')
  })

  it('保存透传表单当前值（含界内自定义值，前端不改动入参）', async () => {
    const { SetAuditConfig } = await import('../../../wailsjs/go/main/App')
    SetAuditConfig.mockResolvedValue()
    await openNetwork({ audit: { maxBytesMB: 3, depth: 4 } })
    await wrapper.find('.audit-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(SetAuditConfig).toHaveBeenCalledWith(3, 4)
  })

  it('恢复默认回填两项默认值（不触发保存）', async () => {
    const { SetAuditConfig } = await import('../../../wailsjs/go/main/App')
    await openNetwork({ audit: { maxBytesMB: 15, depth: 9 } })
    await wrapper.find('.audit-actions').findAll('button').find(b => b.text() === '恢复默认').trigger('click')
    await nextTick()
    const numbers = auditInputs()
    expect(numbers[0].element.value).toBe('5')
    expect(numbers[1].element.value).toBe('6')
    expect(SetAuditConfig).not.toHaveBeenCalled()
  })

  it('保存失败走 handleError 分流（非预期拒绝 error 提示拼前缀）', async () => {
    const { SetAuditConfig } = await import('../../../wailsjs/go/main/App')
    const { ElMessage } = await import('element-plus')
    SetAuditConfig.mockRejectedValue({ message: '保存设置失败: 磁盘满' })
    await openNetwork()
    await wrapper.find('.audit-actions').findAll('button').find(b => b.text() === '保存并生效').trigger('click')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalledWith('保存审计留存参数失败: 保存设置失败: 磁盘满')
    expect(ElMessage.success).not.toHaveBeenCalled()
  })
})
