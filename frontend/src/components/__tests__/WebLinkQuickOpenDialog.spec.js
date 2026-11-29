/**
 * 网址速开弹窗组件单测（PR5）。
 *
 * 覆盖：开合与聚焦、关闭复位、五字段输入即过滤、上下键 + 回车 / 点击 / Esc、
 * openWebLink 守卫返回 false 时提示且零记录、loadSeq 代次竞态、双通道等价性。
 *
 * 数据面与出口均按组件真实 import 的模块 ID 替换：
 * - App 绑定（ListWebLinks / RecordWebLinkOpen）：'../../../wailsjs/go/main/App'
 * - runtime 出口（BrowserOpenURL，经 utils/webLink.js 的 openWebLink 单点消费）：
 *   '../../../wailsjs/runtime/runtime'
 * - isBrowserChannel：'../../transport'（决策 12 全量开放，组件不感知通道；注入
 *   两种取值用于断言打开链路一致，并锁定「零通道分叉」——组件一旦读取通道即失败）
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { nextTick } from 'vue'
import { createPinia, setActivePinia } from 'pinia'
import WebLinkQuickOpenDialog from '../WebLinkQuickOpenDialog.vue'
import { useUiStore } from '../../store'
import { isBrowserChannel } from '../../transport'
import { ListWebLinks, RecordWebLinkOpen } from '../../../wailsjs/go/main/App'
import { BrowserOpenURL } from '../../../wailsjs/runtime/runtime'
import { ElMessage } from 'element-plus'

const mocks = vi.hoisted(() => ({
  message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
  list: vi.fn(),
  recordOpen: vi.fn(),
  browserOpenURL: vi.fn(),
  inputFocus: vi.fn(),
  isBrowserChannel: vi.fn()
}))

vi.mock('element-plus', async () => {
  const actual = await vi.importActual('element-plus')
  return { ...actual, ElMessage: mocks.message }
})

// 组件 import '../../wailsjs/go/main/App'（相对 src/components/），本文件在
// src/components/__tests__/，按同一解析后模块 ID 替换（WebLinkCachePanel.spec.js 先例）。
vi.mock('../../../wailsjs/go/main/App', () => ({
  ListWebLinks: (...args) => mocks.list(...args),
  RecordWebLinkOpen: (...args) => mocks.recordOpen(...args)
}))

vi.mock('../../../wailsjs/runtime/runtime', () => ({
  BrowserOpenURL: (...args) => mocks.browserOpenURL(...args)
}))

// 决策 12：速开弹窗不调用任何仅桌面方法、不按通道隐藏入口。注入两种取值只为在
// 组件单测层证明「通道取值不改变打开链路」，并断言组件从未读取该判定（零分叉）。
vi.mock('../../transport', () => ({
  isBrowserChannel: mocks.isBrowserChannel
}))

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
  makeLink({ id: 'l2', title: '发布清单', url: 'https://example.com/release', path: 'dev/ops', tags: ['运维'], note: '' }),
  // 归档项：裁决 1 不额外排除归档，status='all' 下必须仍展示
  makeLink({ id: 'l3', title: '旧稿', url: 'https://example.com/old', path: 'archive', tags: [], note: '', archived: true }),
  makeLink({ id: 'l4', title: '根目录网址', url: 'https://example.com/root', path: '', tags: [], note: '' })
]

// Element Plus 桩：el-dialog 单根渲染 header/默认插槽；el-input 单根 input 透传
// data-field（§5.4 单测桩形态）并暴露 focus() 供聚焦断言。
const stubs = {
  'el-dialog': {
    template: '<div v-if="modelValue" class="web-link-quick-open-dialog"><div class="dialog-header"><slot name="header" /></div><slot /></div>',
    props: ['modelValue', 'showClose', 'closeOnClickModal', 'closeOnPressEscape', 'width', 'top'],
    emits: ['update:modelValue', 'close']
  },
  'el-input': {
    template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" @keydown="$emit(\'keydown\', $event)" />',
    props: ['modelValue', 'placeholder', 'size', 'clearable'],
    emits: ['update:modelValue', 'input', 'keydown'],
    methods: { focus() { mocks.inputFocus() } }
  },
  'el-icon': { template: '<i><slot /></i>' },
  Search: { template: '<span>search</span>' }
}

const mountDialog = (links = sampleLinks) => {
  const pinia = createPinia()
  setActivePinia(pinia)
  mocks.list.mockResolvedValue(links)
  const wrapper = mount(WebLinkQuickOpenDialog, {
    global: { plugins: [pinia], stubs }
  })
  return wrapper
}

/** 模拟 PR2 快捷键分支置位标志位 → watch(visible) 加载 + nextTick 聚焦 */
const openDialog = async (wrapper) => {
  useUiStore().webLinkQuickOpenVisible = true
  await nextTick()
  await flushPromises()
  await nextTick()
  await flushPromises()
  return wrapper
}

const keywordInput = (wrapper) => wrapper.find('[data-field="quick-open-keyword"]')
const itemOf = (wrapper, id) => wrapper.find(`[data-web-link-id="${id}"]`)
const visibleIds = (wrapper) => wrapper.findAll('[data-action="quick-open-item"]').map(el => el.attributes('data-web-link-id'))

describe('WebLinkQuickOpenDialog', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.isBrowserChannel.mockReturnValue(false)
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.recordOpen.mockResolvedValue(makeLink({ openCount: 1 }))
  })

  it('默认隐藏且不拉取数据；置位后打开、一次拉全量（含归档）并聚焦输入框', async () => {
    const wrapper = mountDialog()
    expect(wrapper.find('.web-link-quick-open-dialog').exists()).toBe(false)
    expect(mocks.list).not.toHaveBeenCalled()

    await openDialog(wrapper)

    expect(wrapper.find('.web-link-quick-open-dialog').exists()).toBe(true)
    expect(mocks.list).toHaveBeenCalledTimes(1)
    expect(mocks.inputFocus).toHaveBeenCalledTimes(1)
    // 无关键词展示全量、不截断；归档项不被额外排除（裁决 1）
    expect(visibleIds(wrapper)).toEqual(['l1', 'l2', 'l3', 'l4'])
    expect(itemOf(wrapper, 'l3').exists()).toBe(true)
  })

  it('关闭复位 keyword / selectedIndex / loadSeq，重开重新拉取且回到首项', async () => {
    const wrapper = mountDialog()
    await openDialog(wrapper)
    await keywordInput(wrapper).setValue('发布')
    await keywordInput(wrapper).trigger('keydown', { key: 'ArrowDown' })
    expect(keywordInput(wrapper).element.value).toBe('发布')

    // Esc 关闭（@keydown.esc.prevent → onClose）
    await keywordInput(wrapper).trigger('keydown', { key: 'Escape' })
    await nextTick()
    expect(useUiStore().webLinkQuickOpenVisible).toBe(false)
    expect(wrapper.find('.web-link-quick-open-dialog').exists()).toBe(false)

    await openDialog(wrapper)
    expect(mocks.list).toHaveBeenCalledTimes(2)
    expect(keywordInput(wrapper).element.value).toBe('')
    expect(visibleIds(wrapper)).toEqual(['l1', 'l2', 'l3', 'l4'])
    expect(itemOf(wrapper, 'l1').classes()).toContain('quick-open-item--active')
  })

  it('输入即同步过滤，关键词分别命中标题 / 网址 / 标签 / 路径 / 备注五字段', async () => {
    const wrapper = mountDialog()
    await openDialog(wrapper)
    const input = keywordInput(wrapper)

    await input.setValue('接口')
    expect(visibleIds(wrapper)).toEqual(['l1'])

    await input.setValue('release')
    expect(visibleIds(wrapper)).toEqual(['l2'])

    await input.setValue('运维')
    expect(visibleIds(wrapper)).toEqual(['l2'])

    await input.setValue('dev/api')
    expect(visibleIds(wrapper)).toEqual(['l1'])

    await input.setValue('待评审')
    expect(visibleIds(wrapper)).toEqual(['l1'])

    await input.setValue('无此网址')
    expect(visibleIds(wrapper)).toEqual([])
    expect(wrapper.find('.quick-open-empty').text()).toContain('没有匹配')

    // 无防抖、无 searchTimer：输入即刻由 computed 过滤，不产生额外 ListWebLinks 调用
    expect(mocks.list).toHaveBeenCalledTimes(1)
  })

  it('上下键改变激活项，回车打开选中项：先出口转发 URL，再记录，最后关闭', async () => {
    const wrapper = mountDialog()
    await openDialog(wrapper)
    const input = keywordInput(wrapper)

    await input.trigger('keydown', { key: 'ArrowDown' })
    expect(itemOf(wrapper, 'l2').classes()).toContain('quick-open-item--active')
    await input.trigger('keydown', { key: 'ArrowUp' })
    expect(itemOf(wrapper, 'l1').classes()).toContain('quick-open-item--active')
    // 下移越界钳制在末项，不产生无激活态
    for (let i = 0; i < 8; i++) await input.trigger('keydown', { key: 'ArrowDown' })
    expect(itemOf(wrapper, 'l4').classes()).toContain('quick-open-item--active')

    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(mocks.browserOpenURL).toHaveBeenCalledTimes(1)
    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/root')
    expect(mocks.recordOpen).toHaveBeenCalledTimes(1)
    expect(mocks.recordOpen).toHaveBeenCalledWith('l4')
    // 裁决 4 链路顺序：出口先于记录（invocationCallOrder 单调递增）
    expect(mocks.browserOpenURL.mock.invocationCallOrder[0])
      .toBeLessThan(mocks.recordOpen.mock.invocationCallOrder[0])
    expect(useUiStore().webLinkQuickOpenVisible).toBe(false)
  })

  it('点击结果项直接打开，Esc 关闭后不留任何打开副作用', async () => {
    const wrapper = mountDialog()
    await openDialog(wrapper)

    await itemOf(wrapper, 'l2').trigger('click')
    await flushPromises()
    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/release')
    expect(mocks.recordOpen).toHaveBeenCalledWith('l2')
    expect(useUiStore().webLinkQuickOpenVisible).toBe(false)

    // 重开后 Esc 关闭：仅可见态复位，不触发出口与记录
    await openDialog(wrapper)
    await keywordInput(wrapper).trigger('keydown', { key: 'Escape' })
    await nextTick()
    expect(useUiStore().webLinkQuickOpenVisible).toBe(false)
    expect(mocks.browserOpenURL).toHaveBeenCalledTimes(1)
    expect(mocks.recordOpen).toHaveBeenCalledTimes(1)
  })

  it('openWebLink 返回 false（非 http(s) 脏数据）时给出提示，不记录、不关闭弹窗', async () => {
    const dirty = makeLink({ id: 'dirty', title: '脏数据', url: 'javascript:alert(1)' })
    const wrapper = mountDialog([dirty])
    await openDialog(wrapper)

    await keywordInput(wrapper).trigger('keydown', { key: 'Enter' })
    await flushPromises()

    // 出口内守卫拒绝：runtime 零转发
    expect(mocks.browserOpenURL).not.toHaveBeenCalled()
    expect(mocks.recordOpen).not.toHaveBeenCalled()
    expect(mocks.message.warning).toHaveBeenCalledTimes(1)
    expect(mocks.message.warning.mock.calls[0][0]).toContain('http(s)')
    expect(useUiStore().webLinkQuickOpenVisible).toBe(true)
    expect(wrapper.find('.web-link-quick-open-dialog').exists()).toBe(true)
  })

  it('loadSeq 代次守卫：快速开 / 关 / 重开时旧 ListWebLinks resolve 不覆盖新状态', async () => {
    const wrapper = mountDialog()
    const ui = useUiStore()
    const resolvers = []
    mocks.list.mockImplementation(() => new Promise((resolve) => { resolvers.push(resolve) }))

    // 第一次打开：挂起请求 1
    ui.webLinkQuickOpenVisible = true
    await nextTick()
    await flushPromises()
    expect(resolvers).toHaveLength(1)

    // 关闭（代次递增使在途请求失效）
    ui.webLinkQuickOpenVisible = false
    await nextTick()
    await flushPromises()

    // 第二次打开：挂起请求 2
    ui.webLinkQuickOpenVisible = true
    await nextTick()
    await flushPromises()
    expect(resolvers).toHaveLength(2)

    const fresh = [makeLink({ id: 'new', title: '新列表' })]
    const stale = [makeLink({ id: 'old', title: '旧列表' })]
    // 新请求先 resolve，旧请求后 resolve（旧 resolve 不得覆盖）
    resolvers[1](fresh)
    await flushPromises()
    await nextTick()
    expect(visibleIds(wrapper)).toEqual(['new'])

    resolvers[0](stale)
    await flushPromises()
    await nextTick()
    expect(visibleIds(wrapper)).toEqual(['new'])
    expect(itemOf(wrapper, 'old').exists()).toBe(false)
    expect(wrapper.find('.quick-open-empty').exists()).toBe(false)
  })

  it('ListWebLinks 失败经通用错误面提示，不吞异常且不残留加载态', async () => {
    const wrapper = mountDialog()
    mocks.list.mockRejectedValue(new Error('读取失败'))
    await openDialog(wrapper)

    expect(mocks.message.error).toHaveBeenCalled()
    expect(wrapper.find('.quick-open-empty').exists()).toBe(true)
    expect(wrapper.find('.quick-open-empty').text()).toContain('暂无网址')
  })

  it('读取通道状态为零分叉：组件不调用 isBrowserChannel（决策 12 全量开放）', async () => {
    const wrapper = mountDialog()
    await openDialog(wrapper)
    expect(mocks.isBrowserChannel).not.toHaveBeenCalled()
  })
})

// 裁决 6：浏览器通道等价性由组件单测 vi.mock 注入 isBrowserChannel 两种取值断言
// 打开链路一致；E2E 只测桌面默认通道，不伪造 isBrowserChannel() 全局态。
describe.each([false, true])('双通道等价性（isBrowserChannel=%s）', (channel) => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.isBrowserChannel.mockReturnValue(channel)
    mocks.list.mockResolvedValue(sampleLinks)
    mocks.recordOpen.mockResolvedValue(makeLink({ openCount: 1 }))
  })

  it('数据面全量开放、打开链路与参数完全一致', async () => {
    expect(isBrowserChannel()).toBe(channel)
    // 清掉取值校验自身的调用记录：后续只观察「组件是否读取通道状态」
    mocks.isBrowserChannel.mockClear()
    const wrapper = mountDialog()
    await openDialog(wrapper)

    // 数据面不因通道跳过：全量列表照常拉取（含归档）
    expect(mocks.list).toHaveBeenCalledTimes(1)
    expect(visibleIds(wrapper)).toEqual(['l1', 'l2', 'l3', 'l4'])

    await keywordInput(wrapper).setValue('接口')
    await keywordInput(wrapper).trigger('keydown', { key: 'Enter' })
    await flushPromises()

    expect(mocks.browserOpenURL).toHaveBeenCalledWith('https://example.com/api')
    expect(mocks.recordOpen).toHaveBeenCalledWith('l1')
    expect(useUiStore().webLinkQuickOpenVisible).toBe(false)
    expect(mocks.message.warning).not.toHaveBeenCalled()
    // 组件不读取通道：两种取值下链路一致的根本原因（零通道分叉）
    expect(mocks.isBrowserChannel).not.toHaveBeenCalled()
  })
})
