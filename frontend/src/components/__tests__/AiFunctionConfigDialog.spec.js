import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { ElMessage, ElMessageBox } from 'element-plus'
import ElementPlus from 'element-plus'
import AiFunctionConfigDialog from '../AiFunctionConfigDialog.vue'
import AiFunctionCreateDialog from '../AiFunctionCreateDialog.vue'

// seed 配置（覆盖 file/form/none + followUps + followUps.input=text 四种形态）
const seedData = [
  {
    id: 'speech-doc',
    name: '文档转 HTML 发言稿',
    icon: 'Microphone',
    command: '/ab-office:agree-slides',
    cwd: 'D:\\proj',
    permissionMode: 'bypassPermissions',
    timeoutMinutes: 15,
    completion: 'preview',
    params: {
      type: 'file',
      label: '选择源文档',
      startDir: 'D:\\工作\\Typora',
      extensions: ['.md', '.docx'],
      textFieldKey: 'file'
    },
    followUps: []
  },
  {
    id: 'weekly-report',
    name: '生成周报',
    icon: 'Calendar',
    command: '/ab-weekly-report',
    cwd: 'D:\\proj',
    permissionMode: 'bypassPermissions',
    timeoutMinutes: 20,
    completion: 'open_dir',
    params: null,
    followUps: [{ id: 'confirm-finalize', label: '确认落盘终稿', promptTemplate: '落盘', input: null }]
  },
  {
    id: 'meeting-book',
    name: '预约腾讯会议',
    icon: 'VideoCamera',
    command: '/tencent-meeting-mcp',
    cwd: 'D:\\proj',
    permissionMode: 'bypassPermissions',
    timeoutMinutes: 5,
    completion: 'copy',
    params: {
      type: 'form',
      label: '会议信息',
      promptTemplate: '主题{{topic}} 时间{{startTime}} 时长{{duration}}',
      fields: [
        { key: 'topic', label: '主题', type: 'text', required: true },
        { key: 'startTime', label: '开始时间', type: 'datetime', required: true },
        { key: 'duration', label: '时长', type: 'number', required: true }
      ]
    },
    followUps: []
  },
  {
    id: 'meeting-list',
    name: '查看/取消腾讯会议',
    icon: 'Clock',
    command: '/tencent-meeting-mcp',
    cwd: 'D:\\proj',
    permissionMode: 'bypassPermissions',
    timeoutMinutes: 5,
    completion: 'none',
    params: { type: 'none' },
    followUps: [
      {
        id: 'cancel-meeting',
        label: '取消会议',
        promptTemplate: '取消 {{meeting}}',
        input: { type: 'text', label: '要取消的会议', textFieldKey: 'meeting' }
      }
    ]
  }
]

// 模拟后端持久化：SaveAiFunctions 更新内存快照，GetAiFunctions 回读该快照。
// 与旧版「提交什么即回读什么」的镜像不同，这里复现真实 Go struct 往返语义：
// omitempty 省略空数组/false 字段、migrateFunction 补默认字段，
// 使回读校验类用例能鉴别真机行为而非恒真。
const normalizeLikeBackend = (f) => {
  const out = JSON.parse(JSON.stringify(f))
  for (const k of ['tags', 'outputSchema']) {
    if (Array.isArray(out[k]) && out[k].length === 0) delete out[k]
  }
  if (out.pinned === false) delete out.pinned
  if (!out.permissionMode) out.permissionMode = 'bypassPermissions'
  if (!out.timeoutMinutes) out.timeoutMinutes = 10
  if (!out.completion) out.completion = 'none'
  return out
}
let persistedFunctions = null
const saveAiFunctionsMock = vi.fn((list) => {
  persistedFunctions = JSON.parse(JSON.stringify(list)).map(normalizeLikeBackend)
  return Promise.resolve()
})
const getAiFunctionsMock = vi.fn(() =>
  Promise.resolve(JSON.parse(JSON.stringify(persistedFunctions ?? seedData)))
)
const exportAiFunctionsMock = vi.fn(() =>
  Promise.resolve(JSON.stringify({ schemaVersion: 2, functions: seedData }, null, 2))
)
// 导入预览：weekly-report 与本机 id 重复 → conflict；fresh-skill 本机无 → new；bad-item 缺 cwd → invalid
const importPreviewMock = vi.fn(() =>
  Promise.resolve({
    new: [{ id: 'fresh-skill', name: '全新功能', command: '/fresh', cwd: 'D:\\proj' }],
    conflict: [{ id: 'weekly-report', name: '生成周报（导入）', command: '/ab-weekly-report', cwd: 'D:\\proj' }],
    invalid: ['bad-item']
  })
)
const saveFileMock = vi.fn(() => Promise.resolve())
// 选中的导入文件路径
const openFileDialogMock = vi.fn(() => Promise.resolve('D:/tmp/ai_functions.json'))
const saveFileDialogMock = vi.fn(() => Promise.resolve('D:/tmp/exported.json'))
// 导入文件 base64 内容（解码后为 v2 JSON 文本，内容本身不影响——ImportAiFunctions 已 mock）
const readFileBytesMock = vi.fn(() =>
  Promise.resolve({ base64: btoa('{"schemaVersion":2,"functions":[]}'), error: '', tooLarge: false })
)

// 已发现 skill 列表（user/project/plugin 三类，覆盖命名空间拼接与 cwd 差异）
const discoveredSkills = [
  { name: 'drawio', description: '画图工具', command: '/drawio', cwd: '', source: 'user', sourceDir: '/h/skills/drawio', plugin: '' },
  { name: 'release', description: '发版流程', command: '/release', cwd: 'D:\\work', source: 'project', sourceDir: 'D:\\work\\.claude\\skills\\release', plugin: '' },
  { name: 'agree-slides', description: '生成幻灯片', command: '/ab-office:agree-slides', cwd: 'D:\\work', source: 'plugin', sourceDir: '/p/skills/agree-slides', plugin: 'ab-office' }
]
const refreshDiscoveredMock = vi.fn(() => Promise.resolve(discoveredSkills))

vi.mock('../../../wailsjs/go/main/App', () => ({
  GetClaudeDefaultModel: vi.fn(() => Promise.resolve('')),
  GetAiFunctions: (...args) => getAiFunctionsMock(...args),
  SaveAiFunctions: (...args) => saveAiFunctionsMock(...args),
  ExportAiFunctions: () => exportAiFunctionsMock(),
  ImportAiFunctions: (...args) => importPreviewMock(...args),
  SaveFile: (...args) => saveFileMock(...args),
  SaveFileDialog: (...args) => saveFileDialogMock(...args),
  OpenFileDialog: (...args) => openFileDialogMock(...args),
  ReadFileBytes: (...args) => readFileBytesMock(...args),
  GetDiscoveredSkills: vi.fn(() => Promise.resolve(discoveredSkills)),
  RefreshDiscoveredSkills: () => refreshDiscoveredMock(),
  // 子组件 AiFunctionCreateDialog 的绑定面（本 spec 不触发生成，仅需模块导出存在）
  GenerateAiFunctionDraft: vi.fn(() => Promise.resolve({ draft: null, warnings: [], renamed: false })),
  CancelAiFunctionDraft: vi.fn(() => Promise.resolve(false)),
  GetDiscoveredSkillsIn: vi.fn(() => Promise.resolve([])),
  OpenDirectoryDialog: vi.fn(() => Promise.resolve(''))
}))

// stub 外壳/折叠组件（避免 teleport 与 transition 在 jsdom 下的问题）；
// el-input/el-select/el-form/el-switch 等用真实 Element Plus（plugins 注入）
const stubs = {
  'el-dialog': {
    template: '<div v-if="modelValue" class="dlg"><slot /><slot name="footer" /></div>',
    props: ['modelValue', 'title', 'width', 'appendToBody', 'destroyOnClose']
  },
  'el-collapse': { template: '<div class="collapse"><slot /></div>', props: ['modelValue'] },
  'el-collapse-item': {
    template: '<div class="collapse-item" :data-name="name"><slot /></div>',
    props: ['title', 'name']
  },
  // el-table stub：渲染 data 行文本（name/description/command/cwd），支持行点击/双击事件
  'el-table': {
    template: `<div class="el-table"><div v-for="(row,i) in data" :key="i" class="el-table__row" @click="$emit('current-change',row)" @dblclick="$emit('row-dblclick',row)">{{ row.name }} {{ row.description }} {{ row.command }} {{ row.cwd }}</div></div>`,
    props: ['data'],
    emits: ['current-change', 'row-dblclick']
  },
  'el-table-column': { template: '<div class="col"><slot /></div>', props: ['prop', 'label', 'width'] },
  'el-tag': { template: '<span class="el-tag"><slot /></span>', props: ['type', 'size'] }
}

const createWrapper = async () => {
  // visible 初始 false 再 setProps true，触发 watch(props.visible) 调 load 拉取 seed
  const wrapper = mount(AiFunctionConfigDialog, {
    props: { visible: false },
    global: { plugins: [ElementPlus], stubs }
  })
  await flushPromises()
  await wrapper.setProps({ visible: true })
  await flushPromises()
  return wrapper
}

const clickItem = async (wrapper, id) => {
  const items = wrapper.findAll('.config-item')
  const target = items.find((n) => n.text().includes(id))
  await target.trigger('click')
  await flushPromises()
}

const clickSave = async (wrapper) => {
  const btns = wrapper.findAll('button')
  const saveBtn = btns.find((b) => b.text().includes('保存全部'))
  await saveBtn.trigger('click')
  await flushPromises()
}

// 找承载四块字段的原始 JSON textarea（含 "params" 键的那个，区别于 promptTemplate 等）
const findRawJsonArea = (wrapper) =>
  wrapper.findAll('textarea').find((t) => t.element.value.includes('"params"'))

beforeEach(() => {
  vi.clearAllMocks()
  persistedFunctions = null
  vi.spyOn(ElMessage, 'warning').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'success').mockImplementation(() => {})
  vi.spyOn(ElMessage, 'error').mockImplementation(() => {})
  // ElMessageBox.confirm 默认放行（用户点「继续导出」）；个别用例 mockRejectedValue 测取消
  vi.spyOn(ElMessageBox, 'confirm').mockResolvedValue('')
})

afterEach(() => {
  vi.restoreAllMocks()
})
enableAutoUnmount(afterEach)

describe('AiFunctionConfigDialog', () => {
  it('加载后列表显示四项 seed', async () => {
    const wrapper = await createWrapper()
    const items = wrapper.findAll('.config-item')
    expect(items.length).toBe(4)
    expect(wrapper.text()).toContain('文档转 HTML 发言稿')
    expect(wrapper.text()).toContain('生成周报')
  })

  it('选中 form 类型功能项（meeting-book）回填 promptTemplate 与 fields', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'meeting-book')
    // ParamsEditor 渲染 form 子表单：promptTemplate textarea 含 {{topic}}
    const templateArea = wrapper.findAll('textarea').find((t) =>
      t.element.value.includes('{{topic}}')
    )
    expect(templateArea).toBeTruthy()
    // fields 列表 3 项（key 输入框值为 topic/startTime/duration）
    const inputs = wrapper.findAll('input')
    const keys = inputs.filter((i) => ['topic', 'startTime', 'duration'].includes(i.element.value))
    expect(keys.length).toBe(3)
  })

  it('form 模式 promptTemplate 占位符与 fields 不一致时告警（不阻断保存）', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'meeting-book')
    const templateArea = wrapper.findAll('textarea').find((t) =>
      t.element.value.includes('{{topic}}')
    )
    await templateArea.setValue('主题{{topic}} 额外{{undefinedField}}')
    await flushPromises()
    expect(wrapper.text()).toContain('未在字段列表中定义')
    // 占位符告警不阻断保存
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalled()
  })

  it('选中 meeting-list 回填 followUps（cancel-meeting）与 input.text 配置', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'meeting-list')
    expect(wrapper.find('.fu-title').text()).toBe('取消会议')
    // input 配置 ParamsEditor 渲染（text 模式，textFieldKey=meeting）
    const meetingKey = wrapper.findAll('input').find((i) => i.element.value === 'meeting')
    expect(meetingKey).toBeTruthy()
  })

  it('followUps 字段级校验：清空 label 后保存失败，提示定位 followUps[0].label', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'meeting-list')
    // 清空 label（值为"取消会议"的那个 input）
    const labelInput = wrapper.findAll('input').find((i) => i.element.value === '取消会议')
    await labelInput.setValue('')
    await flushPromises()
    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('followUps[0].label')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })

  it('mcp http 校验：配 http server 无 url 保存失败提示定位', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'speech-doc')
    const rawArea = findRawJsonArea(wrapper)
    await rawArea.setValue(JSON.stringify({
      params: null,
      followUps: [],
      env: null,
      mcp: { mcpServers: { web: { type: 'http', url: '' } } }
    }))
    await rawArea.trigger('change')
    await flushPromises()
    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('web')
    expect(ElMessage.warning.mock.calls[0][0]).toContain('url')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })

  it('mcp stdio 录入：无 command 校验失败，填 command 后保存成功', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'speech-doc')
    const rawArea = findRawJsonArea(wrapper)
    // stdio 无 command → 校验失败
    await rawArea.setValue(JSON.stringify({
      params: null,
      followUps: [],
      env: null,
      mcp: { mcpServers: { fs: { type: 'stdio', command: '' } } }
    }))
    await rawArea.trigger('change')
    await flushPromises()
    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('stdio')
    expect(ElMessage.warning.mock.calls[0][0]).toContain('command')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()

    // stdio 有 command → 保存成功
    await rawArea.setValue(JSON.stringify({
      params: null,
      followUps: [],
      env: null,
      mcp: { mcpServers: { fs: { type: 'stdio', command: 'npx', args: ['-y', 'server'] } } }
    }))
    await rawArea.trigger('change')
    await flushPromises()
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalled()
  })

  it('原始 JSON 与表单双向同步：表单改 → JSON 更新', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    // 改 followUps[0].label（值为"确认落盘终稿"的那个 input）
    const labelInput = wrapper.findAll('input').find((i) => i.element.value === '确认落盘终稿')
    await labelInput.setValue('确认并落盘')
    await flushPromises()
    // 原始 JSON 自动同步含新 label
    const rawArea = findRawJsonArea(wrapper)
    expect(rawArea.element.value).toContain('确认并落盘')
  })

  it('原始 JSON 解析失败时阻断保存并提示，弹窗保持打开', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const rawArea = findRawJsonArea(wrapper)
    // 输入非法 JSON
    await rawArea.setValue('{ invalid json }}}')
    await rawArea.trigger('change')
    await flushPromises()
    expect(wrapper.find('.raw-error-msg').exists()).toBe(true)
    expect(wrapper.text()).toContain('JSON 解析失败')
    // 表单保持原值，但失败态未清除时不得落盘（避免「提示成功但值未变」）
    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('原始 JSON')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
    expect(wrapper.emitted('update:visible')).toBeFalsy()
  })

  it('保存成功调用 SaveAiFunctions 并 emit saved', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('saved')).toBeTruthy()
    expect(wrapper.emitted('update:visible')).toBeTruthy()
  })

  // ---- 导入 skill 流程（第 4 批 P1-1）----
  const openImportDialog = async (wrapper) => {
    const btn = wrapper.findAll('button').find((b) => b.text().includes('从已发现 skill 导入'))
    await btn.trigger('click')
    await flushPromises()
  }

  it('导入 skill：点按钮拉取列表，对话框显示三类 skill', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    await openImportDialog(wrapper)
    expect(wrapper.text()).toContain('drawio')
    expect(wrapper.text()).toContain('agree-slides')
    expect(wrapper.text()).toContain('/ab-office:agree-slides')
  })

  it('导入 skill：模糊搜索按名称/描述过滤', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    await openImportDialog(wrapper)
    const searchInput = wrapper.findAll('input').find((i) => i.element.placeholder?.includes('模糊搜索'))
    await searchInput.setValue('幻灯')
    await flushPromises()
    expect(wrapper.text()).toContain('agree-slides')
    expect(wrapper.text()).not.toContain('drawio')
  })

  it('导入 skill：刷新按钮调用 RefreshDiscoveredSkills', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    await openImportDialog(wrapper)
    refreshDiscoveredMock.mockClear()
    const refreshBtn = wrapper.findAll('button').find((b) => b.text().includes('刷新'))
    await refreshBtn.trigger('click')
    await flushPromises()
    expect(refreshDiscoveredMock).toHaveBeenCalledTimes(1)
  })

  it('导入 skill：选中行导入回填 command/cwd，已有 name 不覆盖', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report') // name=生成周报，command=/ab-weekly-report
    await openImportDialog(wrapper)
    const rows = wrapper.findAll('.el-table__row')
    const targetRow = rows.find((r) => r.text().includes('agree-slides'))
    await targetRow.trigger('click') // current-change 选中
    await flushPromises()
    const confirmBtn = wrapper.findAll('button').find((b) => b.text() === '导入')
    await confirmBtn.trigger('click')
    await flushPromises()
    // command 覆盖为插件命名空间命令
    const cmdInput = wrapper.findAll('input').find((i) => i.element.value.includes('/ab-office:agree-slides'))
    expect(cmdInput).toBeTruthy()
    // cwd 覆盖为 D:\work
    const cwdInput = wrapper.findAll('input').find((i) => i.element.value.includes('D:\\work'))
    expect(cwdInput).toBeTruthy()
    // name 保持"生成周报"（非空不覆盖）
    const nameInput = wrapper.findAll('input').find((i) => i.element.value === '生成周报')
    expect(nameInput).toBeTruthy()
  })

  // ---- 导出配置 ----
  const clickExport = async (wrapper) => {
    const btn = wrapper.findAll('button').find((b) => b.text().includes('导出配置'))
    await btn.trigger('click')
    await flushPromises()
  }

  it('导出配置：弹共享范围确认后调 ExportAiFunctions → SaveFileDialog → SaveFile 落盘', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    await clickExport(wrapper)
    expect(exportAiFunctionsMock).toHaveBeenCalledTimes(1)
    expect(saveFileDialogMock).toHaveBeenCalledTimes(1)
    expect(saveFileMock).toHaveBeenCalledTimes(1)
    // SaveFile 收到 schema v2 JSON 文本
    const [path, content] = saveFileMock.mock.calls[0]
    expect(path).toBe('D:/tmp/exported.json')
    expect(content).toContain('"schemaVersion": 2')
    expect(ElMessage.success).toHaveBeenCalled()
  })

  it('导出配置：共享范围确认取消时不导出', async () => {
    ElMessageBox.confirm.mockRejectedValueOnce('cancel')
    const wrapper = await createWrapper()
    await clickExport(wrapper)
    expect(exportAiFunctionsMock).not.toHaveBeenCalled()
    expect(saveFileMock).not.toHaveBeenCalled()
  })

  it('导出配置：SaveFileDialog 用户取消（返回空）不调 SaveFile', async () => {
    saveFileDialogMock.mockResolvedValueOnce('')
    const wrapper = await createWrapper()
    await clickExport(wrapper)
    expect(exportAiFunctionsMock).toHaveBeenCalled()
    expect(saveFileMock).not.toHaveBeenCalled()
  })

  // ---- 导入配置预览 ----
  const clickImportConfig = async (wrapper) => {
    const btn = wrapper.findAll('button').find((b) => b.text().includes('导入配置'))
    await btn.trigger('click')
    await flushPromises()
  }

  it('导入配置：选文件 → 读文本 → ImportAiFunctions 生成预览展示三类', async () => {
    const wrapper = await createWrapper()
    await clickImportConfig(wrapper)
    expect(openFileDialogMock).toHaveBeenCalledTimes(1)
    expect(readFileBytesMock).toHaveBeenCalledWith('D:/tmp/ai_functions.json')
    expect(importPreviewMock).toHaveBeenCalledTimes(1)
    // 预览对话框展示三类
    expect(wrapper.text()).toContain('将新增')
    expect(wrapper.text()).toContain('fresh-skill')
    expect(wrapper.text()).toContain('冲突')
    expect(wrapper.text()).toContain('weekly-report')
    expect(wrapper.text()).toContain('非法项')
    expect(wrapper.text()).toContain('bad-item')
  })

  it('导入配置：OpenFileDialog 取消（返回空）不解析', async () => {
    openFileDialogMock.mockResolvedValueOnce('')
    const wrapper = await createWrapper()
    await clickImportConfig(wrapper)
    expect(readFileBytesMock).not.toHaveBeenCalled()
    expect(importPreviewMock).not.toHaveBeenCalled()
  })

  it('导入配置：冲突项默认「跳过」，确认导入追加 New 不覆盖冲突项', async () => {
    const wrapper = await createWrapper()
    await clickImportConfig(wrapper)
    // 冲突项 weekly-report 默认 skip
    const applyBtn = wrapper.findAll('button').find((b) => b.text().includes('确认导入'))
    await applyBtn.trigger('click')
    await flushPromises()
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const merged = saveAiFunctionsMock.mock.calls[0][0]
    // 本机原有 4 项保留 + New 追加 1 项 = 5 项
    expect(merged.length).toBe(5)
    // weekly-report 保持本机原值（未被导入版覆盖，name 仍为"生成周报"而非"生成周报（导入）"）
    const wr = merged.find((f) => f.id === 'weekly-report')
    expect(wr.name).toBe('生成周报')
    // fresh-skill 已追加
    expect(merged.find((f) => f.id === 'fresh-skill')).toBeTruthy()
    // invalid 的 bad-item 不导入
    expect(merged.find((f) => f.id === 'bad-item')).toBeFalsy()
  })

  it('导入配置：冲突项标记「覆盖」后替换本机同名项', async () => {
    const wrapper = await createWrapper()
    await clickImportConfig(wrapper)
    // el-radio stub 不渲染，直接操作组件内部 conflictDecisions
    // 找组件实例设 weekly-report 为 overwrite
    const vm = wrapper.vm
    vm.conflictDecisions['weekly-report'] = 'overwrite'
    await flushPromises()
    const applyBtn = wrapper.findAll('button').find((b) => b.text().includes('确认导入'))
    await applyBtn.trigger('click')
    await flushPromises()
    const merged = saveAiFunctionsMock.mock.calls[0][0]
    // weekly-report 被导入版覆盖（name 变为"生成周报（导入）"）
    const wr = merged.find((f) => f.id === 'weekly-report')
    expect(wr.name).toBe('生成周报（导入）')
    // 仍 5 项（4 本机 + 1 New，覆盖不增数）
    expect(merged.length).toBe(5)
  })

  it('导入配置：ImportAiFunctions 报错时不落盘', async () => {
    importPreviewMock.mockRejectedValueOnce(new Error('解析失败: 非合法 JSON'))
    const wrapper = await createWrapper()
    await clickImportConfig(wrapper)
    expect(ElMessage.error).toHaveBeenCalled()
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })

  // ---- 自然语言创建入口 ----
  const clickCreate = async (wrapper) => {
    const btn = wrapper.findAll('button').find((b) => b.text().includes('自然语言创建'))
    expect(btn).toBeTruthy()
    await btn.trigger('click')
    await flushPromises()
  }

  const childDialog = (wrapper) => wrapper.findComponent(AiFunctionCreateDialog)

  it('点「自然语言创建」打开生成弹窗', async () => {
    const wrapper = await createWrapper()
    expect(childDialog(wrapper).props('visible')).toBe(false)
    await clickCreate(wrapper)
    expect(childDialog(wrapper).props('visible')).toBe(true)
  })

  it('生成草稿回填为新增项并选中，且不直接落盘', async () => {
    const wrapper = await createWrapper()
    await clickCreate(wrapper)
    const draft = {
      id: 'fresh-generated',
      name: '生成的周报功能',
      description: '把会议纪要转成周报',
      icon: 'Calendar',
      command: '',
      cwd: 'D:\\proj',
      tags: ['周报'],
      pinned: false,
      permissionMode: 'bypassPermissions',
      timeoutMinutes: 5,
      completion: 'none',
      params: { type: 'form', label: '输入', promptTemplate: '请生成周报：{{topic}}', fields: [] },
      followUps: []
    }
    childDialog(wrapper).vm.$emit('created', draft)
    await flushPromises()

    // 列表追加到 5 项，且新项被选中（右侧表单回填草稿字段）
    expect(wrapper.findAll('.config-item').length).toBe(5)
    const idInput = wrapper.findAll('input').find((i) => i.element.value === 'fresh-generated')
    expect(idInput).toBeTruthy()
    const nameInput = wrapper.findAll('input').find((i) => i.element.value === '生成的周报功能')
    expect(nameInput).toBeTruthy()
    // 未点「保存全部」→ 不落盘
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })

  it('纯 prompt 草稿（command 空 + promptTemplate 非空）可保存为新增项', async () => {
    const wrapper = await createWrapper()
    await clickCreate(wrapper)
    childDialog(wrapper).vm.$emit('created', {
      id: 'prompt-only',
      name: '纯提示词功能',
      command: '',
      cwd: '',
      params: { type: 'form', label: '输入', promptTemplate: '请生成周报：{{topic}}', fields: [] },
      followUps: []
    })
    await flushPromises()

    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const saved = saveAiFunctionsMock.mock.calls[0][0]
    const item = saved.find((f) => f.id === 'prompt-only')
    expect(item).toBeTruthy()
    expect(item.command).toBe('')
    expect(item.params.promptTemplate).toContain('请生成周报')
  })

  it('斜杠命令与提示词模板皆空时阻断保存', async () => {
    const wrapper = await createWrapper()
    const addBtn = wrapper.findAll('button').find((b) => b.text().includes('新增功能'))
    await addBtn.trigger('click')
    await flushPromises()
    wrapper.vm.editing.id = 'empty-both'
    wrapper.vm.editing.name = '两者皆空'
    wrapper.vm.editing.command = ''
    wrapper.vm.editing.params = null
    await flushPromises()

    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('至少填写一项')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })

  it('编辑已选中项后保存，回写后的列表随 SaveAiFunctions 落盘', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const nameInput = wrapper.findAll('input').find((i) => i.element.value === '生成周报')
    await nameInput.setValue('生成周报（修订）')
    await flushPromises()

    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const saved = saveAiFunctionsMock.mock.calls[0][0]
    const item = saved.find((f) => f.id === 'weekly-report')
    expect(item.name).toBe('生成周报（修订）')
  })

  it('删除选中项后保存，payload 不再包含该项', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const delBtn = wrapper.findAll('button').find((b) => b.text().includes('删除该功能'))
    await delBtn.trigger('click')
    await flushPromises()

    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const saved = saveAiFunctionsMock.mock.calls[0][0]
    expect(saved.length).toBe(seedData.length - 1)
    expect(saved.find((f) => f.id === 'weekly-report')).toBeFalsy()
  })

  it('草稿 ID 与列表内已有项冲突时自动加 -2 后缀并提示', async () => {
    const wrapper = await createWrapper()
    await clickCreate(wrapper)
    childDialog(wrapper).vm.$emit('created', {
      id: 'weekly-report',
      name: '重复 ID 的周报',
      command: '',
      cwd: '',
      params: { type: 'form', label: '输入', promptTemplate: 'x', fields: [] },
      followUps: []
    })
    await flushPromises()

    expect(ElMessage.warning).toHaveBeenCalled()
    const renamed = wrapper.findAll('input').find((i) => i.element.value === 'weekly-report-2')
    expect(renamed).toBeTruthy()
    // 原项未被覆盖
    expect(wrapper.findAll('.config-item').length).toBe(5)
  })

  // ---- 保存全部：编辑态即时回写、全量校验与回读校验 ----
  it('关闭弹窗（visible 变 false）前把编辑态回写列表', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '关闭前未保存的描述'
    await flushPromises()
    // 重开弹窗会重新加载磁盘配置，此处锁定关闭前不把编辑态留在 editing 里
    await wrapper.setProps({ visible: false })
    await flushPromises()
    expect(wrapper.vm.functions.find((f) => f.id === 'weekly-report').description)
      .toBe('关闭前未保存的描述')
  })

  it('改描述后点回当前项自身再保存，payload 含新描述', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '周报配置的新描述'
    await flushPromises()
    // 点回当前项自身不应把刚输入的描述覆盖成列表旧值
    await clickItem(wrapper, 'weekly-report')
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const payload = saveAiFunctionsMock.mock.calls[0][0]
    expect(payload.find((f) => f.id === 'weekly-report').description).toBe('周报配置的新描述')
  })

  it('改 A 项描述后切到 B 项再保存，A 的改动不丢', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = 'A 项修订后的描述'
    await flushPromises()
    await clickItem(wrapper, 'meeting-book')
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    const payload = saveAiFunctionsMock.mock.calls[0][0]
    expect(payload.find((f) => f.id === 'weekly-report').description).toBe('A 项修订后的描述')
  })

  it('ID 重复时阻断保存，给出定位提示且弹窗不关闭', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.id = 'meeting-book'
    await flushPromises()
    await clickSave(wrapper)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls[0][0]).toContain('重复')
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
    expect(wrapper.emitted('update:visible')).toBeFalsy()
  })

  it('保存后回读不一致时提示已提交但不关闭弹窗，并刷新父面板', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '待回读校验的新描述'
    await flushPromises()
    // 模拟落盘后读回的仍是旧配置（值未生效）
    getAiFunctionsMock.mockResolvedValueOnce(JSON.parse(JSON.stringify(seedData)))
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalledTimes(1)
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls.some((c) => String(c[0]).includes('回读值与提交值不一致'))).toBe(true)
    expect(ElMessage.success).not.toHaveBeenCalled()
    // 写入已成功，须刷新父面板，避免引导用户重复写盘
    expect(wrapper.emitted('saved')).toBeTruthy()
    expect(wrapper.emitted('update:visible')).toBeFalsy()
  })

  it('原始 JSON 解析失败后新增功能项，保存不被上一项残留失败态阻断', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const rawArea = findRawJsonArea(wrapper)
    await rawArea.setValue('{ not json')
    await rawArea.trigger('blur')
    await flushPromises()
    expect(wrapper.find('.raw-error-msg').exists()).toBe(true)

    const addBtn = wrapper.findAll('button').find((b) => b.text().includes('新增功能'))
    await addBtn.trigger('click')
    await flushPromises()
    // 新项的原始 JSON 已同步为表单合法值，上一项的失败态不应残留
    expect(wrapper.find('.raw-error-msg').exists()).toBe(false)

    wrapper.vm.editing.id = 'new-one'
    wrapper.vm.editing.name = '新功能'
    wrapper.vm.editing.command = '/new'
    await flushPromises()
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalled()
  })

  it('导入覆盖后保存不把导入前的编辑态旧值回写覆盖导入结果', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '导入前的草稿描述'
    await flushPromises()
    await clickImportConfig(wrapper)
    wrapper.vm.conflictDecisions['weekly-report'] = 'overwrite'
    await flushPromises()
    const applyBtn = wrapper.findAll('button').find((b) => b.text().includes('确认导入'))
    await applyBtn.trigger('click')
    await flushPromises()
    const imported = saveAiFunctionsMock.mock.calls.at(-1)[0]
    expect(imported.find((f) => f.id === 'weekly-report').name).toBe('生成周报（导入）')

    // 再点「保存全部」：导入前 editing 深拷贝不应回写覆盖刚落盘的导入值
    await clickSave(wrapper)
    const payload = saveAiFunctionsMock.mock.calls.at(-1)[0]
    expect(payload.find((f) => f.id === 'weekly-report').name).toBe('生成周报（导入）')
  })

  it('删除功能项后保存不被上一项残留的解析失败态误阻断', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const rawArea = findRawJsonArea(wrapper)
    await rawArea.setValue('{ not json')
    await rawArea.trigger('blur')
    await flushPromises()
    expect(wrapper.find('.raw-error-msg').exists()).toBe(true)

    const deleteBtn = wrapper.findAll('button').find((b) => b.text().includes('删除该功能'))
    await deleteBtn.trigger('click')
    await flushPromises()
    expect(wrapper.findAll('.config-item').length).toBe(3)

    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalled()
  })

  it('提交空 tags 而后端 omitempty 省略该键时不误报，保存成功并关闭弹窗', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '落盘后的新描述'
    wrapper.vm.editing.tags = []
    await flushPromises()
    await clickSave(wrapper)

    const submitted = saveAiFunctionsMock.mock.calls.at(-1)[0]
    expect(submitted.find((f) => f.id === 'weekly-report').tags).toEqual([])
    // 后端往返后空 tags 键被省略，回读校验仍须判为一致
    const readBack = await getAiFunctionsMock()
    expect(readBack.find((f) => f.id === 'weekly-report').tags).toBeUndefined()
    expect(ElMessage.success).toHaveBeenCalled()
    expect(wrapper.emitted('update:visible')).toBeTruthy()
  })

  it('后端迁移补齐默认字段时不误报，提交侧未填字段略过比对', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.permissionMode = ''
    wrapper.vm.editing.completion = ''
    await flushPromises()
    await clickSave(wrapper)

    const readBack = await getAiFunctionsMock()
    const hit = readBack.find((f) => f.id === 'weekly-report')
    expect(hit.permissionMode).toBe('bypassPermissions')
    expect(hit.completion).toBe('none')
    expect(ElMessage.success).toHaveBeenCalled()
    expect(wrapper.emitted('update:visible')).toBeTruthy()
  })

  it('回读校验覆盖非 description 字段，命令被改写时同样拦截', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.command = '/ab-weekly-report-v2'
    await flushPromises()
    // 落盘后读回的 command 仍是旧值，仅比对 description 会漏过
    getAiFunctionsMock.mockResolvedValueOnce(JSON.parse(JSON.stringify(seedData)))
    await clickSave(wrapper)
    expect(ElMessage.success).not.toHaveBeenCalled()
    expect(ElMessage.warning.mock.calls.some((c) => String(c[0]).includes('回读值与提交值不一致'))).toBe(true)
    expect(wrapper.emitted('saved')).toBeTruthy()
    expect(wrapper.emitted('update:visible')).toBeFalsy()
  })

  it('原始 JSON 写入 null followUps 元素时过滤非法项，不渲染崩溃且可继续保存', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    const rawArea = findRawJsonArea(wrapper)
    await rawArea.setValue('{"params":null,"followUps":[null],"env":null,"mcp":null}')
    await rawArea.trigger('blur')
    await flushPromises()

    expect(wrapper.vm.editing.followUps).toEqual([])
    await clickSave(wrapper)
    expect(saveAiFunctionsMock).toHaveBeenCalled()
    expect(ElMessage.success).toHaveBeenCalled()
  })

  it('保存全部后关闭再重开，配置管理可见落盘新值', async () => {
    const wrapper = await createWrapper()
    await clickItem(wrapper, 'weekly-report')
    wrapper.vm.editing.description = '落盘后的新描述'
    await flushPromises()
    await clickSave(wrapper)
    expect(ElMessage.success).toHaveBeenCalled()

    // 模拟父组件关闭弹窗后再次打开：重开走 load() 从磁盘快照重载
    await wrapper.setProps({ visible: false })
    await flushPromises()
    await wrapper.setProps({ visible: true })
    await flushPromises()
    await clickItem(wrapper, 'weekly-report')
    expect(wrapper.vm.editing.description).toBe('落盘后的新描述')
  })

  it('ID 仅尾部空格差异也判为重复', async () => {
    const wrapper = await createWrapper()
    wrapper.vm.functions[0].id = 'dup'
    wrapper.vm.functions[1].id = 'dup '
    await flushPromises()

    await clickSave(wrapper)
    expect(ElMessage.warning.mock.calls.some((c) => String(c[0]).includes('重复'))).toBe(true)
    expect(saveAiFunctionsMock).not.toHaveBeenCalled()
  })
})
