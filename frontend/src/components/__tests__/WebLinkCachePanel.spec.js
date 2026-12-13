import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { h, nextTick, reactive, watch } from 'vue'
import ElementPlus from 'element-plus'
import WebLinkCachePanel from '../WebLinkCachePanel.vue'

// mocks 提升：文件级 mock 工厂与用例共享同一组 spy
const mocks = vi.hoisted(() => ({
  message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
  confirm: vi.fn(() => Promise.resolve(true)),
  list: vi.fn(),
  listFolders: vi.fn(),
  createFolder: vi.fn(),
  deleteFolder: vi.fn(),
  favorites: vi.fn(),
  add: vi.fn(),
  update: vi.fn(),
  remove: vi.fn(),
  recordOpen: vi.fn(),
  addFromText: vi.fn(),
  moveFolder: vi.fn(),
  exportFile: vi.fn(),
  importFile: vi.fn(),
  browserOpenURL: vi.fn()
}))

vi.mock('element-plus', async () => {
  const actual = await vi.importActual('element-plus')
  return {
    ...actual,
    ElMessage: mocks.message,
    ElMessageBox: { confirm: (...args) => mocks.confirm(...args) }
  }
})

// 裁决 2：组件直接 import wailsjs/go/main/App，单测按同一模块 ID 完整替换
vi.mock('../../../wailsjs/go/main/App', () => ({
  ListWebLinks: (...args) => mocks.list(...args),
  ListWebLinkFolders: (...args) => mocks.listFolders(...args),
  CreateWebLinkFolder: (...args) => mocks.createFolder(...args),
  DeleteWebLinkFolder: (...args) => mocks.deleteFolder(...args),
  ListFavoriteWebLinks: (...args) => mocks.favorites(...args),
  AddWebLink: (...args) => mocks.add(...args),
  UpdateWebLink: (...args) => mocks.update(...args),
  DeleteWebLink: (...args) => mocks.remove(...args),
  RecordWebLinkOpen: (...args) => mocks.recordOpen(...args),
  AddWebLinksFromText: (...args) => mocks.addFromText(...args),
  MoveWebLinkFolder: (...args) => mocks.moveFolder(...args)
}))

// PR4：文件 IO 走 webLinkFile.js 单点，组件单测只断言按钮触发与结果消费，
// 双通道分流链路由 src/utils/__tests__/webLinkFile.spec.js 覆盖。
vi.mock('../../utils/webLinkFile', () => ({
  exportWebLinks: (...args) => mocks.exportFile(...args),
  importWebLinks: (...args) => mocks.importFile(...args)
}))

// openWebLink 出口消费 runtime.BrowserOpenURL：mock 避免 jsdom 无 window.runtime
vi.mock('../../../wailsjs/runtime/runtime', () => ({
  BrowserOpenURL: (...args) => mocks.browserOpenURL(...args)
}))

vi.mock('@element-plus/icons-vue', () => {
  // name 避开 HTML 保留标签（link 会触发 Vue "reserved HTML elements" 警告）
  const stub = (name) => ({ name: `WebLinkIcon${name}`, template: `<span class="i-${name}" />` })
  return {
    Link: stub('Link'),
    Plus: stub('Plus'),
    Upload: stub('Upload'),
    TopRight: stub('TopRight'),
    EditPen: stub('EditPen'),
    Check: stub('Check'),
    Box: stub('Box'),
    Star: stub('Star'),
    Delete: stub('Delete'),
    Menu: stub('Menu'),
    Grid: stub('Grid')
  }
})

enableAutoUnmount(afterEach)

const makeLink = (over = {}) => ({
  id: 'l1',
  title: '接口文档',
  url: 'https://example.com/api',
  path: 'dev/api',
  tags: ['后端', '文档'],
  note: '待评审',
  source: 'manual',
  createdAt: 1000,
  updatedAt: 1000,
  lastOpenedAt: 0,
  openCount: 0,
  read: false,
  archived: false,
  pinned: false,
  ...over
})

const sampleLinks = [
  makeLink(),
  makeLink({ id: 'l2', title: '发布清单', url: 'https://example.com/release', path: 'dev/ops', tags: ['运维'], note: '', read: true, openCount: 3, pinned: true }),
  makeLink({ id: 'l3', title: '旧稿', url: 'https://example.com/old', path: 'archive', tags: [], note: '', archived: true }),
  // 边界数据：'dev' 前缀不得误命中 'devil/docs'（folderPrefixMatch 恰等或 prefix/）
  makeLink({ id: 'l4', title: '边界网址', url: 'https://example.com/boundary', path: 'devil/docs', tags: [], note: '' })
]

// el-tree 桩：仅用于展示/上报契约面（目录点击筛选 / 徽标计数），不用于断言
// 展开/收起行为——后者按 docs/spec/el-tree-expand-state.md 走真实 EP mount。
// 暴露近似真实 store.nodesMap，供组件 syncExpandedKeysFromStore / 批量操作消费。
const ElTreeStub = {
  name: 'ElTreeStub',
  props: ['data', 'nodeKey', 'props', 'currentNodeKey', 'expandOnClickNode', 'defaultExpandedKeys', 'highlightCurrent'],
  emits: ['node-click', 'node-expand', 'node-collapse'],
  setup(props, { slots, emit, expose }) {
    const childrenKey = props.props?.children || 'children'
    const keyOf = (node) => String(node[props.nodeKey || 'path'])
    const nodesMap = reactive({})
    const seed = (nodes) => {
      Object.keys(nodesMap).forEach(key => delete nodesMap[key])
      const walk = (list) => (list || []).forEach((node) => {
        nodesMap[keyOf(node)] = { expanded: (props.defaultExpandedKeys || []).includes(keyOf(node)) }
        walk(node[childrenKey])
      })
      walk(nodes)
    }
    watch(() => [props.data, props.defaultExpandedKeys], () => seed(props.data), { immediate: true })
    expose({ store: { nodesMap }, setCurrentKey: vi.fn() })
    // 递归渲染全部层级（桩只用于展示/上报契约面，展开显隐由真实 el-tree 组覆盖）
    const renderNodes = (nodes) => (nodes || []).map(node => h(
      'div',
      { class: 'el-tree-node-stub', onClick: (event) => { event.stopPropagation(); emit('node-click', node) } },
      [
        slots.default ? slots.default({ data: node }) : h('span', node.name),
        ...renderNodes(node[childrenKey])
      ]
    ))
    return () => h('div', { class: 'el-tree-stub' }, renderNodes(props.data))
  }
}

// EP 输入框桩：data-field 经单根 fallthrough 落在 input/textarea 自身
// （与 PromptLibraryPanel.spec.js 同款；真机 EP 的 inheritAttrs:false 见 e2e-testing.md §5.4）
const ElInputStub = {
  template: `<textarea v-if="type === 'textarea'" :value="modelValue" :placeholder="placeholder" @input="$emit('update:modelValue', $event.target.value)" />
    <input v-else :value="modelValue" :placeholder="placeholder" @input="$emit('update:modelValue', $event.target.value)" />`,
  props: ['modelValue', 'placeholder', 'type', 'rows', 'clearable', 'size', 'resize'],
  emits: ['update:modelValue']
}

// el-autocomplete 桩：EP 真机把 $attrs 透给内层 ElInput（data-field 落在原生
// input 上，见 e2e-testing.md §5.4），桩用单根 input + fallthrough 复现该形态；
// 输入即写 v-model，选中候选的 select 事件由用例显式 emit 驱动。
const ElAutocompleteStub = {
  name: 'ElAutocompleteStub',
  template: `<input :value="modelValue" :placeholder="placeholder" @input="$emit('update:modelValue', $event.target.value)" />`,
  props: ['modelValue', 'placeholder', 'fetchSuggestions', 'valueKey', 'selectWhenUnmatched', 'clearable', 'debounce'],
  emits: ['update:modelValue', 'select']
}

const stubs = {
  'el-icon': { template: '<i><slot /></i>' },
  'el-input': ElInputStub,
  'el-autocomplete': ElAutocompleteStub,
  'el-button': {
    template: '<button v-bind="$attrs" :disabled="disabled || loading" @click="$emit(\'click\')"><slot /></button>',
    props: ['disabled', 'type', 'size', 'loading', 'link'],
    emits: ['click']
  },
  'el-checkbox': {
    template: `<label><input type="checkbox" :checked="modelValue" @change="$emit('update:modelValue', $event.target.checked)" /><slot /></label>`,
    props: ['modelValue'],
    emits: ['update:modelValue']
  },
  'el-dialog': {
    template: `<div v-if="modelValue" class="stub-dialog"><div class="dialog-title">{{ title }}</div><slot /><div class="dialog-footer"><slot name="footer" /></div></div>`,
    props: ['modelValue', 'title', 'width', 'appendToBody', 'closeOnClickModal'],
    emits: ['update:modelValue', 'opened'],
    // 真机 EP 的 opened 在打开动画结束后触发；桩延后一 tick 等弹窗内容渲染完
    watch: {
      modelValue(value, old) {
        if (value && !old) this.$nextTick(() => this.$emit('opened'))
      }
    }
  },
  // el-drawer 桩：与 el-dialog 同款 v-if + opened 延后一 tick 形态；真机点击
  // 遮罩自动关闭由 EP 默认行为承载，桩只覆盖组件侧契约面（字段渲染/操作回调）。
  'el-drawer': {
    template: `<div v-if="modelValue" class="stub-drawer"><div class="drawer-title">{{ title }}</div><slot /></div>`,
    props: ['modelValue', 'title', 'size', 'appendToBody', 'closeOnClickModal'],
    emits: ['update:modelValue', 'opened'],
    watch: {
      modelValue(value, old) {
        if (value && !old) this.$nextTick(() => this.$emit('opened'))
      }
    }
  },
  'el-tree': ElTreeStub
}

const mountPanel = async (options = {}) => {
  const wrapper = mount(WebLinkCachePanel, {
    global: { stubs },
    ...options
  })
  await flushPromises()
  return wrapper
}

const rowOf = (wrapper, id) => wrapper.find(`[data-web-link-id="${id}"]`)

describe('WebLinkCachePanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.listFolders.mockResolvedValue([])
    mocks.createFolder.mockResolvedValue([])
    mocks.deleteFolder.mockResolvedValue([])
    mocks.favorites.mockResolvedValue([sampleLinks[1]])
    mocks.add.mockResolvedValue(makeLink())
    mocks.update.mockResolvedValue(makeLink())
    mocks.remove.mockResolvedValue(undefined)
    mocks.recordOpen.mockResolvedValue(makeLink({ openCount: 1 }))
    mocks.addFromText.mockResolvedValue({ added: 2, skipped: ['https://dup.example.com：与既有记录重复，已跳过'], failed: ['第 3 行：字段过多'] })
    mocks.moveFolder.mockResolvedValue({ moved: 2, skipped: [] })
    mocks.exportFile.mockResolvedValue({ path: 'web_links.json' })
    mocks.importFile.mockResolvedValue({ added: 2, skipped: ['https://dup.example.com：与既有记录重复，已跳过'], failed: [] })
    mocks.confirm.mockResolvedValue(true)
  })

  it('挂载拉取列表与常用网址，渲染标题 / 网址 / 标签 / 备注 / 打开次数，卡片内不渲染目录路径', async () => {
    const wrapper = await mountPanel()
    expect(mocks.list).toHaveBeenCalledTimes(1)
    expect(mocks.favorites).toHaveBeenCalledTimes(1)
    expect(wrapper.findAll('.link-item')).toHaveLength(4)
    const row = rowOf(wrapper, 'l1')
    expect(row.find('.link-title').text()).toBe('接口文档')
    expect(row.find('.link-url').text()).toBe('https://example.com/api')
    // 目录归属由左侧目录树承载，卡片内不再渲染路径
    expect(row.find('.link-path').exists()).toBe(false)
    expect(row.find('.link-note').text()).toBe('待评审')
    expect(row.findAll('.link-tag').map(t => t.text())).toEqual(['后端', '文档'])
    // 标签已并入标题行，不再单独占一行
    expect(row.find('.link-head').findAll('.link-tag')).toHaveLength(2)
    expect(row.find('.link-open-count').text()).toContain('0')
    // 单行截断的字段均以 title 提供全文
    expect(row.find('.link-title').attributes('title')).toBe('接口文档')
    expect(row.find('.link-url').attributes('title')).toBe('https://example.com/api')
    expect(row.find('.link-note').attributes('title')).toBe('待评审')
    expect(row.findAll('.link-tag').map(t => t.attributes('title'))).toEqual(['后端', '文档'])
    // 6 个图标操作入口常显，data-action 与可访问名保留
    const actions = row.find('.link-actions')
    expect(actions.findAll('button')).toHaveLength(6)
    expect(actions.find('[data-action="open"]').attributes('aria-label')).toBe('打开')
    expect(actions.find('[data-action="delete"]').attributes('title')).toBe('删除')
  })

  it('状态按钮的可访问名随条目状态翻转', async () => {
    const wrapper = await mountPanel()
    // l1 未读未归档未固定：按钮提示正向动作
    const unreadRow = rowOf(wrapper, 'l1')
    expect(unreadRow.find('[data-action="read"]').attributes('title')).toBe('标为已读')
    expect(unreadRow.find('[data-action="read"]').attributes('aria-label')).toBe('标为已读')
    expect(unreadRow.find('[data-action="archive"]').attributes('aria-label')).toBe('归档')
    expect(unreadRow.find('[data-action="pin"]').attributes('aria-label')).toBe('固定')

    // l2 已读且已固定：按钮提示反向动作
    const readRow = rowOf(wrapper, 'l2')
    expect(readRow.find('[data-action="read"]').attributes('title')).toBe('标为未读')
    expect(readRow.find('[data-action="read"]').attributes('aria-label')).toBe('标为未读')
    expect(readRow.find('[data-action="pin"]').attributes('title')).toBe('取消固定')

    // l3 已归档
    const archivedRow = rowOf(wrapper, 'l3')
    expect(archivedRow.find('[data-action="archive"]').attributes('title')).toBe('取消归档')
  })

  it('备注为空时不渲染备注行，标签不影响行数', async () => {
    mocks.list.mockResolvedValue([
      makeLink({ id: 'l9', title: '无备注', tags: ['后端'], note: '' }),
      makeLink({ id: 'l10', title: '有备注', tags: ['后端'], note: '补充说明' })
    ])
    const wrapper = await mountPanel()
    expect(rowOf(wrapper, 'l9').find('.link-note-row').exists()).toBe(false)
    expect(rowOf(wrapper, 'l10').find('.link-note-row').exists()).toBe(true)
  })

  it('常用网址区展示后端固定置顶条目，空清单时给出明确空态文案', async () => {
    const wrapper = await mountPanel()
    const item = wrapper.find('.favorite-section [data-favorite-id="l2"]')
    expect(item.exists()).toBe(true)
    expect(item.text()).toContain('发布清单')

    mocks.favorites.mockResolvedValue([])
    const emptyWrapper = await mountPanel()
    expect(emptyWrapper.find('.favorite-empty').text()).toContain('暂无常用网址')
  })

  it('搜索框覆盖标题 / 网址 / 标签 / 路径 / 备注', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-field="search"]').setValue('发布')
    expect(wrapper.findAll('.link-item')).toHaveLength(1)
    expect(rowOf(wrapper, 'l2').exists()).toBe(true)

    await wrapper.find('[data-field="search"]').setValue('运维')
    expect(wrapper.findAll('.link-item')).toHaveLength(1)
    expect(rowOf(wrapper, 'l2').exists()).toBe(true)

    await wrapper.find('[data-field="search"]').setValue('待评审')
    expect(wrapper.findAll('.link-item')).toHaveLength(1)
    expect(rowOf(wrapper, 'l1').exists()).toBe(true)

    await wrapper.find('[data-field="search"]').setValue('没有此内容')
    expect(wrapper.findAll('.link-item')).toHaveLength(0)
    expect(wrapper.find('.link-empty').text()).toContain('没有匹配')
  })

  it('状态筛选未读 / 全部 / 归档生效', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="status-unread"]').trigger('click')
    expect(wrapper.findAll('.link-item').map(r => r.attributes('data-web-link-id'))).toEqual(['l1', 'l4'])

    await wrapper.find('[data-action="status-archived"]').trigger('click')
    expect(wrapper.findAll('.link-item').map(r => r.attributes('data-web-link-id'))).toEqual(['l3'])

    await wrapper.find('[data-action="status-all"]').trigger('click')
    expect(wrapper.findAll('.link-item')).toHaveLength(4)
  })

  it('目录前缀边界：选中 dev 不误命中 devil/docs，根目录恢复全量', async () => {
    const wrapper = await mountPanel()
    // 语义锚定位目录节点（禁 findAll(...)[n]）
    await wrapper.find('[data-folder-path="dev"]').trigger('click')
    expect(wrapper.findAll('.link-item').map(r => r.attributes('data-web-link-id'))).toEqual(['l1', 'l2'])
    expect(rowOf(wrapper, 'l4').exists()).toBe(false)

    await wrapper.find('[data-folder-path=""]').trigger('click')
    expect(wrapper.findAll('.link-item')).toHaveLength(4)
  })

  it('目录徽标为递归计数：根 4 条、dev 2 条', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.find('[data-folder-path=""]').find('.folder-node-badge').text()).toBe('4')
    expect(wrapper.find('[data-folder-path="dev"]').find('.folder-node-badge').text()).toBe('2')
  })

  it('列表打开：先 RecordWebLinkOpen，再经 openWebLink 出口调用 BrowserOpenURL，最后重拉', async () => {
    const wrapper = await mountPanel()
    await rowOf(wrapper, 'l1').find('[data-action="open"]').trigger('click')
    await flushPromises()
    expect(mocks.recordOpen).toHaveBeenCalledWith('l1')
    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/api')
    expect(mocks.list).toHaveBeenCalledTimes(2)
    expect(mocks.favorites).toHaveBeenCalledTimes(2)
  })

  it('常用网址区点击同样经唯一外链出口打开', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('.favorite-section [data-favorite-id="l2"]').trigger('click')
    await flushPromises()
    expect(mocks.recordOpen).toHaveBeenCalledWith('l2')
    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/release')
  })

  it('落盘脏数据的非 http(s) URL 在出口内被拒（不调用 BrowserOpenURL）', async () => {
    mocks.list.mockResolvedValue([makeLink({ id: 'bad', url: 'javascript:alert(1)' })])
    mocks.favorites.mockResolvedValue([])
    const wrapper = await mountPanel()
    await rowOf(wrapper, 'bad').find('[data-action="open"]').trigger('click')
    await flushPromises()
    expect(mocks.recordOpen).toHaveBeenCalledWith('bad')
    expect(mocks.browserOpenURL).not.toHaveBeenCalled()
  })

  it('新增：Path 反斜杠归一 / 标签逗号解析后提交 AddWebLink', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    expect(dialog.find('.dialog-title').text()).toBe('新增网址')
    await dialog.find('[data-field="title"]').setValue('新增网址')
    await dialog.find('[data-field="url"]').setValue('https://example.com/new')
    await dialog.find('[data-field="path"]').setValue('\\dev\\docs\\')
    await dialog.find('[data-field="tags"]').setValue('#文档, 后端，文档')
    await dialog.find('[data-field="note"]').setValue('备注')
    await dialog.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(mocks.add).toHaveBeenCalledWith({
      title: '新增网址',
      url: 'https://example.com/new',
      path: 'dev/docs',
      tags: ['文档', '后端'],
      note: '备注',
      source: 'manual',
      read: false,
      archived: false,
      pinned: false
    })
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('新增：非法目录路径（含 _）前端归一拒绝且不提交', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="url"]').setValue('https://example.com/new')
    await dialog.find('[data-field="path"]').setValue('dev/a_b')
    await dialog.find('[data-action="save"]').trigger('click')
    expect(mocks.add).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()
  })

  it('新增：空网址不提交', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    await wrapper.find('.stub-dialog [data-action="save"]').trigger('click')
    expect(mocks.add).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()
  })

  it('保存撞车：E_WEB_LINK_DUPLICATE 经 handleError 分流为 warning', async () => {
    mocks.add.mockRejectedValue({ code: 'E_WEB_LINK_DUPLICATE', message: '该网址已存在：https://example.com/api' })
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    await wrapper.find('.stub-dialog [data-field="url"]').setValue('https://example.com/dup')
    await wrapper.find('.stub-dialog [data-action="save"]').trigger('click')
    await flushPromises()
    expect(mocks.message.warning).toHaveBeenCalledWith('该网址已存在：https://example.com/api')
    expect(mocks.message.error).not.toHaveBeenCalled()
  })

  it('编辑：回填草稿并全量提交 UpdateWebLink（保留其余可编辑字段）', async () => {
    const wrapper = await mountPanel()
    await rowOf(wrapper, 'l1').find('[data-action="edit"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    expect(dialog.find('.dialog-title').text()).toBe('编辑网址')
    expect(dialog.find('[data-field="title"]').element.value).toBe('接口文档')
    expect(dialog.find('[data-field="tags"]').element.value).toBe('后端, 文档')
    await dialog.find('[data-field="title"]').setValue('接口文档 v2')
    await dialog.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenCalledWith('l1', expect.objectContaining({
      title: '接口文档 v2',
      url: 'https://example.com/api',
      path: 'dev/api',
      tags: ['后端', '文档'],
      note: '待评审'
    }))
  })

  it('标记已读 / 归档 / 固定：经 UpdateWebLink 全量替换且翻转目标标志', async () => {
    const wrapper = await mountPanel()
    await rowOf(wrapper, 'l1').find('[data-action="read"]').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenLastCalledWith('l1', expect.objectContaining({ read: true, title: '接口文档', tags: ['后端', '文档'] }))

    await rowOf(wrapper, 'l1').find('[data-action="archive"]').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenLastCalledWith('l1', expect.objectContaining({ archived: true }))

    await rowOf(wrapper, 'l1').find('[data-action="pin"]').trigger('click')
    await flushPromises()
    expect(mocks.update).toHaveBeenLastCalledWith('l1', expect.objectContaining({ pinned: true }))
  })

  it('删除：二次确认后 DeleteWebLink；取消确认不删除', async () => {
    const wrapper = await mountPanel()
    mocks.confirm.mockRejectedValueOnce(false)
    await rowOf(wrapper, 'l1').find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(mocks.remove).not.toHaveBeenCalled()

    await rowOf(wrapper, 'l1').find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(mocks.remove).toHaveBeenCalledWith('l1')
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('批量导入：格式示例常驻、提交 AddWebLinksFromText 并展示新增/跳过/失败明细', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="import"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    // 格式示例挂在导入弹窗内，弹窗打开后才进入 DOM（v-if）
    expect(dialog.text()).toContain('网址 | 标题 | 标签1,标签2 | 目录路径')
    expect(dialog.find('.dialog-title').text()).toBe('从剪贴板批量导入')
    const text = 'https://example.com/a\nhttps://example.com/b | 标题 | #文档 | dev/docs'
    await dialog.find('[data-field="import-text"]').setValue(text)
    await dialog.find('[data-action="import-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.addFromText).toHaveBeenCalledWith(text)
    expect(dialog.find('[data-result="added"]').text()).toContain('2')
    expect(dialog.find('[data-result="skipped"]').text()).toContain('1')
    expect(dialog.find('[data-result="failed"]').text()).toContain('1')
    expect(dialog.text()).toContain('与既有记录重复，已跳过')
    expect(dialog.text()).toContain('字段过多')
    // 失败不影响已成功条目：导入后仍重拉列表重建目录树
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('批量导入：空文本不提交；结果缺省字段按空明细收敛', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="import"]').trigger('click')
    await wrapper.find('.stub-dialog [data-action="import-confirm"]').trigger('click')
    expect(mocks.addFromText).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()

    mocks.addFromText.mockResolvedValueOnce({ added: 1 })
    await wrapper.find('.stub-dialog [data-field="import-text"]').setValue('https://example.com/a')
    await wrapper.find('.stub-dialog [data-action="import-confirm"]').trigger('click')
    await flushPromises()
    const dialog = wrapper.find('.stub-dialog')
    expect(dialog.find('[data-result="skipped"]').text()).toContain('0')
    expect(dialog.find('[data-result="failed"]').text()).toContain('0')
  })

  it('加载失败与更新失败时经 handleError 提示，条目不存在时收敛重拉', async () => {
    mocks.update.mockRejectedValueOnce({ code: 'E_WEB_LINK_NOT_FOUND', message: '网址记录不存在，可能已被删除' })
    const wrapper = await mountPanel()
    await rowOf(wrapper, 'l1').find('[data-action="read"]').trigger('click')
    await flushPromises()
    expect(mocks.message.warning).toHaveBeenCalled()
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('目录改键：选中目录自动带入 → MoveWebLinkFolder → 明细与总数变化 → 重拉重建树', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-folder-path="dev"]').trigger('click')
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    expect(dialog.find('.dialog-title').text()).toBe('目录重命名 / 移动')
    expect(dialog.find('[data-field="move-old"]').element.value).toBe('dev')
    await dialog.find('[data-field="move-new"]').setValue('工作/dev')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.moveFolder).toHaveBeenCalledWith('dev', '工作/dev')
    expect(dialog.find('[data-result="moved"]').text()).toContain('2')
    expect(dialog.find('[data-result="skipped"]').text()).toContain('0 条因重复被跳过')
    expect(dialog.find('[data-result="total"]').text()).toContain('4 → 4')
    expect(mocks.list).toHaveBeenCalledTimes(2)
    // 目录树由 computed 重建，选中目录回虚拟根、展开面经 sync 收口重算
    expect(wrapper.vm.selectedFolder).toBe('')
    expect(wrapper.vm.expandedKeys).toContain('')
  })

  it('目录改键合并：展示「N 条因重复被跳过」逐条明细与重拉后的总数变化', async () => {
    mocks.moveFolder.mockResolvedValue({ moved: 1, skipped: ['https://example.com/api：与既有记录重复，已跳过'] })
    mocks.list.mockResolvedValueOnce(sampleLinks).mockResolvedValue(sampleLinks.slice(0, 3))
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="move-old"]').setValue('dev')
    await dialog.find('[data-field="move-new"]').setValue('docs')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    await flushPromises()
    expect(dialog.find('[data-result="skipped"]').text()).toContain('1 条因重复被跳过')
    expect(dialog.text()).toContain('https://example.com/api：与既有记录重复，已跳过')
    expect(dialog.find('[data-result="total"]').text()).toContain('4 → 3')
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('目录改键防环：相等 / 自身子树 / 大小写混写均本地拦截，不调 RPC', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="move-old"]').setValue('工作/DEV')
    for (const value of ['工作/DEV', '工作/DEV/sub', '工作/dev/sub']) {
      await dialog.find('[data-field="move-new"]').setValue(value)
      await dialog.find('[data-action="move-confirm"]').trigger('click')
      await flushPromises()
      expect(mocks.moveFolder).not.toHaveBeenCalled()
    }
    expect(mocks.message.warning).toHaveBeenCalled()
  })

  it('目录改键允许新路径为空串（移到根），两个输入经路径归一后提交', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="move-old"]').setValue('\\dev\\docs\\')
    await dialog.find('[data-field="move-new"]').setValue('')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.moveFolder).toHaveBeenCalledWith('dev/docs', '')
    expect(mocks.list).toHaveBeenCalledTimes(2)
  })

  it('虚拟根与非法目录路径本地拦截；后端拒绝经 handleError 分流为 warning', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    expect(mocks.moveFolder).not.toHaveBeenCalled()
    await dialog.find('[data-field="move-old"]').setValue('dev/a_b')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    expect(mocks.moveFolder).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()

    mocks.moveFolder.mockRejectedValue({ code: 'E_WEB_LINK_FOLDER_MOVE_INVALID', message: '目录不能移入自身子树' })
    await dialog.find('[data-field="move-old"]').setValue('dev')
    await dialog.find('[data-field="move-new"]').setValue('docs')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.message.warning).toHaveBeenCalledWith('目录不能移入自身子树')
  })

  it('导出 JSON 按钮触发 exportWebLinks 单点并提示落点', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="export-json"]').trigger('click')
    await flushPromises()
    expect(mocks.exportFile).toHaveBeenCalledTimes(1)
    expect(mocks.message.success).toHaveBeenCalledWith('网址备份已导出：web_links.json')
  })

  it('导出取消（单点返回 null）静默，不弹提示', async () => {
    mocks.exportFile.mockResolvedValue(null)
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="export-json"]').trigger('click')
    await flushPromises()
    expect(mocks.message.success).not.toHaveBeenCalled()
    expect(mocks.message.error).not.toHaveBeenCalled()
  })

  it('导入 JSON 按钮触发 importWebLinks 单点、展示 Added/Skipped/Failed 明细并重拉', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="import-json"]').trigger('click')
    await flushPromises()
    expect(mocks.importFile).toHaveBeenCalledTimes(1)
    expect(wrapper.find('[data-result="file-added"]').text()).toContain('2')
    expect(wrapper.find('[data-result="file-skipped"]').text()).toContain('1')
    expect(wrapper.find('[data-result="file-failed"]').text()).toContain('0')
    expect(wrapper.text()).toContain('与既有记录重复，已跳过')
    // 导入成功后重拉列表（同时刷新常用网址区）并重建目录树与展开面
    expect(mocks.list).toHaveBeenCalledTimes(2)
    expect(mocks.favorites).toHaveBeenCalledTimes(2)
  })

  it('导入取消（单点返回 null）静默、不弹结果、不重拉', async () => {
    mocks.importFile.mockResolvedValue(null)
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="import-json"]').trigger('click')
    await flushPromises()
    expect(wrapper.find('[data-result="file-added"]').exists()).toBe(false)
    expect(mocks.list).toHaveBeenCalledTimes(1)
  })

  it('导入整批校验失败经 handleError 分流为 error', async () => {
    mocks.importFile.mockRejectedValue({ code: 'E_WEB_LINK_IMPORT_INVALID', message: '导入文件不是合法的网址 JSON' })
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="import-json"]').trigger('click')
    await flushPromises()
    expect(mocks.message.error).toHaveBeenCalledWith('导入网址失败：导入文件不是合法的网址 JSON')
    expect(wrapper.find('[data-result="file-added"]').exists()).toBe(false)
  })

  // ---- 显式目录清单（D1/D3/D4/D7）----
  it('显式空目录可见：/ 分段与中文路径派生完整三级层级，徽标仍只数网址', async () => {
    mocks.listFolders.mockResolvedValue(['工作/项目/文档'])
    const wrapper = await mountPanel()
    expect(wrapper.find('[data-folder-path="工作"]').exists()).toBe(true)
    expect(wrapper.find('[data-folder-path="工作/项目"]').exists()).toBe(true)
    const leaf = wrapper.find('[data-folder-path="工作/项目/文档"]')
    expect(leaf.exists()).toBe(true)
    expect(leaf.find('.folder-node-badge').text()).toBe('0')
    expect(wrapper.find('[data-folder-path=""]').find('.folder-node-badge').text()).toBe('4')
  })

  it('显式清单与网址 Path 合并：同一路径只产生一个目录节点', async () => {
    mocks.listFolders.mockResolvedValue(['dev/api'])
    const wrapper = await mountPanel()
    expect(wrapper.findAll('[data-folder-path="dev/api"]')).toHaveLength(1)
  })

  it('新建目录：反斜杠多级路径归一后提交，成功后选中并展开新路径', async () => {
    mocks.listFolders.mockResolvedValueOnce([]).mockResolvedValue(['工作/项目/文档'])
    mocks.createFolder.mockResolvedValue(['工作/项目/文档'])
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    expect(dialog.find('.dialog-title').text()).toBe('新建目录')
    await dialog.find('[data-field="create-folder-path"]').setValue('\\工作\\项目\\文档\\')
    await dialog.find('[data-action="create-folder-confirm"]').trigger('click')
    await flushPromises()
    for (let i = 0; i < 4; i++) await nextTick()
    expect(mocks.createFolder).toHaveBeenCalledWith('工作/项目/文档')
    expect(wrapper.find('[data-folder-path="工作/项目/文档"]').exists()).toBe(true)
    expect(wrapper.vm.selectedFolder).toBe('工作/项目/文档')
    expect(wrapper.vm.expandedKeys).toContain('工作/项目/文档')
  })

  it('新建目录：空路径与非法路径本地拦截，不调 RPC', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-action="create-folder-confirm"]').trigger('click')
    expect(mocks.createFolder).not.toHaveBeenCalled()
    await dialog.find('[data-field="create-folder-path"]').setValue('dev/a_b')
    await dialog.find('[data-action="create-folder-confirm"]').trigger('click')
    expect(mocks.createFolder).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()
  })

  it('新建目录重复：E_WEB_LINK_FOLDER_EXISTS 经 handleError 分流为 warning', async () => {
    mocks.createFolder.mockRejectedValue({ code: 'E_WEB_LINK_FOLDER_EXISTS', message: '该目录已存在：dev' })
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="create-folder-path"]').setValue('dev')
    await dialog.find('[data-action="create-folder-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.message.warning).toHaveBeenCalledWith('该目录已存在：dev')
    expect(mocks.message.error).not.toHaveBeenCalled()
  })

  it('删除目录守卫：虚拟根 / 非显式清单 / 有网址落入均本地拦截，不调 RPC、不弹确认', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="delete-folder"]').trigger('click')
    expect(mocks.deleteFolder).not.toHaveBeenCalled()
    expect(mocks.confirm).not.toHaveBeenCalled()

    await wrapper.find('[data-folder-path="dev"]').trigger('click')
    await wrapper.find('[data-action="delete-folder"]').trigger('click')
    expect(mocks.deleteFolder).not.toHaveBeenCalled()
    expect(mocks.confirm).not.toHaveBeenCalled()

    mocks.listFolders.mockResolvedValue(['dev/api'])
    const occupied = await mountPanel()
    await occupied.find('[data-folder-path="dev/api"]').trigger('click')
    await occupied.find('[data-action="delete-folder"]').trigger('click')
    expect(mocks.deleteFolder).not.toHaveBeenCalled()
    expect(mocks.confirm).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalled()
  })

  it('删除空目录：二次确认后 DeleteWebLinkFolder，成功复位选中且目录不再出现', async () => {
    mocks.listFolders.mockResolvedValueOnce(['工作/项目/文档']).mockResolvedValue([])
    mocks.deleteFolder.mockResolvedValue([])
    const wrapper = await mountPanel()
    await wrapper.find('[data-folder-path="工作/项目/文档"]').trigger('click')
    await wrapper.find('[data-action="delete-folder"]').trigger('click')
    await flushPromises()
    for (let i = 0; i < 3; i++) await nextTick()
    expect(mocks.confirm).toHaveBeenCalled()
    expect(mocks.deleteFolder).toHaveBeenCalledWith('工作/项目/文档')
    expect(wrapper.vm.selectedFolder).toBe('')
    expect(wrapper.find('[data-folder-path="工作/项目/文档"]').exists()).toBe(false)
  })

  it('load() 目录清单单独失败：网址与常用网址仍渲染，目录清单保留旧值', async () => {
    mocks.listFolders
      .mockResolvedValueOnce(['工作/项目/文档'])
      .mockRejectedValueOnce(new Error('目录清单读取失败'))
    const wrapper = await mountPanel()
    expect(wrapper.find('[data-folder-path="工作/项目/文档"]').exists()).toBe(true)
    // 「打开」触发第二次 load：目录 RPC 单独失败，另外两个仍成功并赋值
    await wrapper.find('[data-web-link-id="l1"] [data-action="open"]').trigger('click')
    await flushPromises()
    expect(wrapper.findAll('.link-item')).toHaveLength(4)
    expect(wrapper.findAll('.favorite-item')).toHaveLength(1)
    expect(wrapper.find('[data-folder-path="工作/项目/文档"]').exists()).toBe(true)
    expect(mocks.message.error).toHaveBeenCalledWith(expect.stringContaining('加载目录清单失败'))
  })

  it('删除目录防重：确认与 RPC 在途期间双击只发一次删除请求', async () => {
    mocks.listFolders.mockResolvedValue(['工作/项目/文档'])
    let resolveConfirm
    mocks.confirm.mockImplementationOnce(() => new Promise((resolve) => { resolveConfirm = resolve }))
    const wrapper = await mountPanel()
    await wrapper.find('[data-folder-path="工作/项目/文档"]').trigger('click')
    const button = wrapper.find('[data-action="delete-folder"]')
    await button.trigger('click')
    await button.trigger('click')
    expect(mocks.confirm).toHaveBeenCalledTimes(1)
    expect(mocks.deleteFolder).not.toHaveBeenCalled()
    resolveConfirm(true)
    await flushPromises()
    expect(mocks.deleteFolder).toHaveBeenCalledTimes(1)
  })

  it('手输多级中文目录路径提交 AddWebLink，不写入显式目录清单（D4）', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="url"]').setValue('https://example.com/new')
    await dialog.find('[data-field="path"]').setValue('工作/项目/文档')
    await dialog.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(mocks.add).toHaveBeenCalledWith(expect.objectContaining({ path: '工作/项目/文档' }))
    // 清单写入由 CreateWebLinkFolder 零调用单独断言；listFolders 调用次数与
    // 「未写显式清单」无因果关系，不做调用次数断言（D9 审核修复第 11 项）。
    expect(mocks.createFolder).not.toHaveBeenCalled()
  })

  it('目录候选来自合并后目录树，选中候选回填并归一提交', async () => {
    mocks.listFolders.mockResolvedValue(['工作/项目/文档'])
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="create"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    const autocomplete = dialog.findComponent({ name: 'ElAutocompleteStub' })
    const cb = vi.fn()
    autocomplete.props('fetchSuggestions')('工作', cb)
    expect(cb).toHaveBeenCalledWith(expect.arrayContaining([{ value: '工作/项目/文档' }]))
    const all = []
    autocomplete.props('fetchSuggestions')('', value => all.push(...value))
    expect(all.some(item => item.value === '')).toBe(false) // 候选不含虚拟根空串

    await autocomplete.vm.$emit('select', { value: '工作/项目/文档' })
    await dialog.find('[data-field="url"]').setValue('https://example.com/new')
    await dialog.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(mocks.add).toHaveBeenCalledWith(expect.objectContaining({ path: '工作/项目/文档' }))
  })

  it('改键成功后经 reloadAndRebuildFolders 重拉目录清单，不另造刷新编排', async () => {
    mocks.listFolders.mockResolvedValue(['dev/api'])
    const wrapper = await mountPanel()
    expect(mocks.listFolders).toHaveBeenCalledTimes(1)
    await wrapper.find('[data-folder-path="dev"]').trigger('click')
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    const dialog = wrapper.find('.stub-dialog')
    await dialog.find('[data-field="move-new"]').setValue('docs')
    await dialog.find('[data-action="move-confirm"]').trigger('click')
    await flushPromises()
    expect(mocks.listFolders).toHaveBeenCalledTimes(2)
  })
})

// @opened 聚焦断言须挂载到 document.body（jsdom 对游离元素 focus 不生效，
// 见 docs/spec/e2e-testing.md §13 与 FolderTree.spec.js:216-232）。
describe('WebLinkCachePanel 五个应用内弹窗 @opened 自动聚焦', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.listFolders.mockResolvedValue([])
    mocks.createFolder.mockResolvedValue([])
    mocks.deleteFolder.mockResolvedValue([])
    mocks.favorites.mockResolvedValue([])
    mocks.add.mockResolvedValue(makeLink())
    mocks.update.mockResolvedValue(makeLink())
    mocks.remove.mockResolvedValue(undefined)
    mocks.recordOpen.mockResolvedValue(makeLink())
    mocks.addFromText.mockResolvedValue({ added: 0, skipped: [], failed: [] })
    mocks.moveFolder.mockResolvedValue({ moved: 0, skipped: [] })
    mocks.exportFile.mockResolvedValue(null)
    mocks.importFile.mockResolvedValue({ added: 1, skipped: [], failed: [] })
    mocks.confirm.mockResolvedValue(true)
  })

  afterEach(() => { document.body.innerHTML = '' })

  const mountAttached = () => mountPanel({ attachTo: document.body })
  const waitOpened = async () => {
    await flushPromises()
    for (let i = 0; i < 5; i++) await nextTick()
  }

  it('新增 / 编辑弹窗焦点落在第一个可编辑控件（标题）', async () => {
    const wrapper = await mountAttached()
    await wrapper.find('[data-action="create"]').trigger('click')
    await waitOpened()
    expect(document.activeElement).toBe(wrapper.find('.stub-dialog [data-field="title"]').element)
  })

  it('批量导入弹窗焦点落在 textarea', async () => {
    const wrapper = await mountAttached()
    await wrapper.find('[data-action="import"]').trigger('click')
    await waitOpened()
    expect(document.activeElement).toBe(wrapper.find('.stub-dialog [data-field="import-text"]').element)
  })

  it('目录改键弹窗焦点落在原路径输入框', async () => {
    const wrapper = await mountAttached()
    await wrapper.find('[data-action="move-folder"]').trigger('click')
    await waitOpened()
    expect(document.activeElement).toBe(wrapper.find('.stub-dialog [data-field="move-old"]').element)
  })

  it('新建目录弹窗焦点落在目录路径输入框', async () => {
    const wrapper = await mountAttached()
    await wrapper.find('[data-action="create-folder"]').trigger('click')
    await waitOpened()
    expect(document.activeElement).toBe(wrapper.find('.stub-dialog [data-field="create-folder-path"]').element)
  })

  it('JSON 导入结果弹窗无可编辑控件，焦点落在「关闭」按钮', async () => {
    const wrapper = await mountAttached()
    await wrapper.find('[data-action="import-json"]').trigger('click')
    await waitOpened()
    expect(document.activeElement).toBe(wrapper.find('.stub-dialog [data-action="file-result-close"]').element)
  })
})

// 展开面按 docs/spec/el-tree-expand-state.md §3：凡断言展开/收起/回放行为，
// 必须 mount 真实 EP el-tree（自造桩会假绿）。仅 stub 与本组无关的 dialog。
describe('WebLinkCachePanel 虚拟目录树展开面（真实 el-tree）', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.list.mockResolvedValue([
      makeLink({ id: 'a1', path: 'dev/api' }),
      makeLink({ id: 'a2', path: 'dev/ops/sub' }),
      makeLink({ id: 'a3', path: 'archive' })
    ])
    mocks.favorites.mockResolvedValue([])
    mocks.listFolders.mockResolvedValue([])
  })

  const mountRealTree = async () => {
    const wrapper = mount(WebLinkCachePanel, {
      global: {
        plugins: [ElementPlus],
        stubs: {
          'el-dialog': { template: '<div v-if="modelValue"><slot /><slot name="footer" /></div>', props: ['modelValue'] },
          'el-input': ElInputStub,
          'el-autocomplete': ElAutocompleteStub,
          'el-button': stubs['el-button'],
          'el-checkbox': stubs['el-checkbox'],
          'el-icon': stubs['el-icon']
        }
      }
    })
    await flushPromises()
    for (let i = 0; i < 4; i++) await nextTick()
    return wrapper
  }
  const realStore = (wrapper) => wrapper.vm.treeRef?.store

  it('首次加载全展开：根与各级目录均在可达展开面', async () => {
    const wrapper = await mountRealTree()
    const map = realStore(wrapper).nodesMap
    expect(map[''].expanded).toBe(true)
    expect(map.dev.expanded).toBe(true)
    expect(map['dev/api'].expanded).toBe(true)
    expect(map['dev/ops/sub'].expanded).toBe(true)
  })

  it('全部收起后 all nodes expanded=false，全部展开恢复全部层级', async () => {
    const wrapper = await mountRealTree()
    await wrapper.find('[data-action="collapse-all"]').trigger('click')
    for (let i = 0; i < 6; i++) await nextTick()
    Object.keys(realStore(wrapper).nodesMap).forEach(key => {
      expect(realStore(wrapper).nodesMap[key].expanded).toBe(false)
    })
    await wrapper.find('[data-action="expand-all"]').trigger('click')
    for (let i = 0; i < 6; i++) await nextTick()
    Object.keys(realStore(wrapper).nodesMap).forEach(key => {
      expect(realStore(wrapper).nodesMap[key].expanded).toBe(true)
    })
  })

  it('node-collapse 延到 nextTick 采集可达展开面：收起 dev 后子孙不回放翻回', async () => {
    const wrapper = await mountRealTree()
    const devRow = wrapper.findAll('.el-tree-node__content')
      .find(r => r.find('[data-folder-path="dev"]').exists())
    // EP 展开图标 @click.stop 在 VTU 合成事件下不回调，用 element.click() 真机路径
    devRow.find('.el-tree-node__expand-icon').element.click()
    for (let i = 0; i < 8; i++) await nextTick()
    expect(realStore(wrapper).nodesMap.dev.expanded).toBe(false)
    // 可达展开面过滤：断链后 dev 子孙从 expandedKeys 剔除，回放不再把它们
    // expand 到 dev 的祖先链上（EP 收起父节点本身不改子孙 expanded 值）
    expect(wrapper.vm.expandedKeys).not.toContain('dev/api')
    expect(wrapper.vm.expandedKeys).not.toContain('dev/ops')
    expect(wrapper.vm.expandedKeys).not.toContain('dev/ops/sub')
  })
})

// 目录宽度拖拽：宽度值在组件 setup 时读 localStorage（合法区间内取整，脏值
// 回落默认 208），拖拽期间 window mousemove/mouseup、松手持久化。localStorage
// 每用例清理防跨用例污染（真实 EP mount 组与本组共享 window 环境）。
describe('WebLinkCachePanel 目录宽度拖拽', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.localStorage.clear()
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.favorites.mockResolvedValue([])
    mocks.listFolders.mockResolvedValue([])
  })

  it('无持久化值时默认 208px', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 208px')
  })

  it('localStorage 合法值生效，脏值回落默认', async () => {
    window.localStorage.setItem('webLink.sidebarWidth', '300')
    let wrapper = await mountPanel()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 300px')
    wrapper.unmount()

    window.localStorage.setItem('webLink.sidebarWidth', '50')
    wrapper = await mountPanel()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 208px')
    wrapper.unmount()

    window.localStorage.setItem('webLink.sidebarWidth', 'not-a-number')
    wrapper = await mountPanel()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 208px')
  })

  // jsdom 不实现 MouseEvent.clientX（构造参数被忽略恒 0），经 defineProperty 注入
  const fireMouseEvent = (element, type, clientX) => {
    const event = new MouseEvent(type, { bubbles: true, cancelable: true })
    Object.defineProperty(event, 'clientX', { value: clientX })
    element.dispatchEvent(event)
  }
  const fireWindowMouseMove = (clientX) => {
    const event = new MouseEvent('mousemove')
    Object.defineProperty(event, 'clientX', { value: clientX })
    window.dispatchEvent(event)
  }

  it('mousedown + mousemove 更新宽度，mouseup 持久化并摘除监听', async () => {
    const wrapper = await mountPanel()
    const bar = wrapper.find('.folder-resize-bar')
    fireMouseEvent(bar.element, 'mousedown', 100)
    fireWindowMouseMove(200)
    await nextTick()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 308px')
    window.dispatchEvent(new MouseEvent('mouseup', {}))
    expect(window.localStorage.getItem('webLink.sidebarWidth')).toBe('308')
    // 松手后监听已摘除：再发 mousemove 宽度不再变化
    fireWindowMouseMove(900)
    await nextTick()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 308px')
  })

  it('拖拽宽度双向钳制 160/420', async () => {
    const wrapper = await mountPanel()
    const bar = wrapper.find('.folder-resize-bar')
    fireMouseEvent(bar.element, 'mousedown', 500)
    fireWindowMouseMove(-400)
    await nextTick()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 160px')
    fireWindowMouseMove(2000)
    await nextTick()
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 420px')
    window.dispatchEvent(new MouseEvent('mouseup', {}))
    expect(window.localStorage.getItem('webLink.sidebarWidth')).toBe('420')
  })

  it('双击恢复默认宽度并持久化', async () => {
    window.localStorage.setItem('webLink.sidebarWidth', '380')
    const wrapper = await mountPanel()
    await wrapper.find('.folder-resize-bar').trigger('dblclick')
    expect(wrapper.find('.folder-sidebar').attributes('style')).toContain('width: 208px')
    expect(window.localStorage.getItem('webLink.sidebarWidth')).toBe('208')
  })
})

// 视图切换与卡片：默认列表视图（既有形态与 E2E 锚不变）；卡片视图渲染必要
// 信息字段，操作按钮行 @click.stop 拦截冒泡（卡片主体 @click 单入口开详情，
// 禁 mousedown+click 双绑——本组不触发 mousedown 即验证行为面）。
describe('WebLinkCachePanel 视图切换与卡片视图', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.localStorage.clear()
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.favorites.mockResolvedValue([])
    mocks.listFolders.mockResolvedValue([])
    mocks.confirm.mockResolvedValue(true)
    mocks.remove.mockResolvedValue(null)
  })

  it('默认列表视图：无卡片网格', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.find('.link-item').exists()).toBe(true)
    expect(wrapper.find('.link-card-grid').exists()).toBe(false)
  })

  it('切换卡片视图：渲染卡片网格且保留 data-web-link-id 锚', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="view-card"]').trigger('click')
    expect(wrapper.find('.link-card-grid').exists()).toBe(true)
    expect(wrapper.find('.link-item').exists()).toBe(false)
    // E2E 锚同构：两种视图下 [data-web-link-id] 均可定位
    expect(wrapper.find('[data-web-link-id="l1"].link-card').exists()).toBe(true)
    const card = wrapper.find('[data-web-link-id="l1"]')
    expect(card.find('.card-title').text()).toBe('接口文档')
    expect(card.find('.card-url').text()).toBe('https://example.com/api')
    expect(card.findAll('.card-tags .link-tag').map(t => t.text())).toEqual(['后端', '文档'])
    expect(card.find('.card-foot .link-open-count').text()).toContain('打开 0 次')
  })

  it('卡片操作按钮点击不冒泡开详情（删除流程走通）', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="view-card"]').trigger('click')
    await wrapper.find('[data-web-link-id="l1"] [data-action="delete"]').trigger('click')
    expect(mocks.confirm).toHaveBeenCalled()
    expect(mocks.remove).toHaveBeenCalledWith('l1')
    // 冒泡被拦截：详情抽屉未打开
    expect(wrapper.find('.stub-drawer').exists()).toBe(false)
  })

  it('点击卡片主体打开详情抽屉', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="view-card"]').trigger('click')
    await wrapper.find('[data-web-link-id="l1"]').trigger('click')
    expect(wrapper.find('.stub-drawer').exists()).toBe(true)
  })

  it('切回列表视图：卡片网格消失', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="view-card"]').trigger('click')
    expect(wrapper.find('.link-card-grid').exists()).toBe(true)
    await wrapper.find('[data-action="view-list"]').trigger('click')
    expect(wrapper.find('.link-card-grid').exists()).toBe(false)
    expect(wrapper.find('.link-item').exists()).toBe(true)
  })
})

// 详情抽屉：展示列表不直接可见的字段（备注全文、目录路径、三时间、来源）；
// 「打开」先关抽屉再走 openWebLink 唯一出口；「编辑」关抽屉后走既有编辑弹窗。
describe('WebLinkCachePanel 网址详情抽屉', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    window.localStorage.clear()
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.favorites.mockResolvedValue([])
    mocks.listFolders.mockResolvedValue([])
    mocks.recordOpen.mockResolvedValue(makeLink({ openCount: 1, lastOpenedAt: 2000 }))
  })

  const openDetail = async (id = 'l1') => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="view-card"]').trigger('click')
    await wrapper.find(`[data-web-link-id="${id}"]`).trigger('click')
    await flushPromises()
    return wrapper
  }

  it('渲染全部字段：目录/备注/时间/来源/打开次数', async () => {
    const wrapper = await openDetail()
    const rows = wrapper.find('.stub-drawer').findAll('.detail-row')
    const rowText = (label) => {
      const row = rows.find(r => r.find('.detail-label').text() === label)
      return row ? row.find('.detail-value').text() : undefined
    }
    expect(rowText('标题')).toBe('接口文档')
    expect(rowText('网址')).toBe('https://example.com/api')
    expect(rowText('目录')).toBe('dev/api')
    expect(rowText('备注')).toBe('待评审')
    expect(rowText('来源')).toBe('手动新增')
    expect(rowText('打开次数')).toContain('0 次')
    // 毫秒时间戳经 formatWebLinkTimestamp 单点格式化
    expect(rowText('创建时间')).toBe(new Date(1000).toLocaleString('zh-CN'))
    expect(rowText('最近打开')).toBe('从未打开')
  })

  it('lastOpenedAt=0 锁住「从未打开」分流语义', async () => {
    const wrapper = await openDetail('l2')
    const rows = wrapper.find('.stub-drawer').findAll('.detail-row')
    const recent = rows.find(r => r.find('.detail-label').text() === '最近打开')
    expect(recent.find('.detail-value').text()).toBe('从未打开')
  })

  it('抽屉「打开」：关抽屉并走 openWebLink 唯一出口', async () => {
    const wrapper = await openDetail()
    await wrapper.find('[data-action="detail-open"]').trigger('click')
    await flushPromises()
    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/api')
    expect(wrapper.find('.stub-drawer').exists()).toBe(false)
  })

  it('抽屉「编辑」：关抽屉并打开既有编辑弹窗', async () => {
    const wrapper = await openDetail()
    await wrapper.find('[data-action="detail-edit"]').trigger('click')
    await nextTick()
    expect(wrapper.find('.stub-drawer').exists()).toBe(false)
    const dialogs = wrapper.findAll('.stub-dialog')
    expect(dialogs.some(d => d.find('.dialog-title').text() === '编辑网址')).toBe(true)
  })
})
