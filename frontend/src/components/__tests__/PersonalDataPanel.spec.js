import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { mount, flushPromises, enableAutoUnmount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import PersonalDataPanel from '../PersonalDataPanel.vue'
import { useUiStore } from '../../store'

// 两个签页组件用轻量桩：容器单测只断言签页接线（默认签页 / 切换 / 常驻挂载），
// 子组件业务链分别由 PromptLibraryPanel.spec.js 与 WebLinkCachePanel.spec.js 覆盖。
vi.mock('../PromptLibraryPanel.vue', () => ({
  default: { name: 'PromptLibraryPanel', template: '<div class="prompt-panel-stub" />' }
}))
vi.mock('../WebLinkCachePanel.vue', () => ({
  default: { name: 'WebLinkCachePanel', template: '<div class="web-link-panel-stub" />' }
}))

enableAutoUnmount(afterEach)

const mountPanel = () => {
  const pinia = createPinia()
  setActivePinia(pinia)
  return mount(PersonalDataPanel, {
    global: {
      plugins: [pinia],
      stubs: { 'el-icon': true }
    }
  })
}

describe('PersonalDataPanel', () => {
  beforeEach(() => vi.clearAllMocks())

  it('默认签页为「网页地址缓存」（uiStore.personalDataTab 内存态）', async () => {
    const wrapper = await mountPanel()
    const ui = useUiStore()
    expect(ui.personalDataTab).toBe('web-links')
    expect(wrapper.find('[data-tab="web-links"]').classes()).toContain('is-active')
    expect(wrapper.find('[data-tab="prompts"]').classes()).not.toContain('is-active')
  })

  it('两个签页子组件均被挂载（v-show 常驻，不因切换卸载）', async () => {
    const wrapper = await mountPanel()
    expect(wrapper.findComponent({ name: 'PromptLibraryPanel' }).exists()).toBe(true)
    expect(wrapper.findComponent({ name: 'WebLinkCachePanel' }).exists()).toBe(true)
  })

  it('点击「提示词」签页切换 activeTab，两个子组件仍挂载', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-action="tab-prompts"]').trigger('click')
    await flushPromises()
    const ui = useUiStore()
    expect(ui.personalDataTab).toBe('prompts')
    expect(wrapper.find('[data-tab="prompts"]').classes()).toContain('is-active')
    expect(wrapper.find('[data-tab="web-links"]').classes()).not.toContain('is-active')
    expect(wrapper.findComponent({ name: 'PromptLibraryPanel' }).exists()).toBe(true)
    expect(wrapper.findComponent({ name: 'WebLinkCachePanel' }).exists()).toBe(true)
  })

  it('签页状态可切回并保留在 uiStore（内存态，不落入会话快照）', async () => {
    const wrapper = await mountPanel()
    await wrapper.find('[data-tab="prompts"]').trigger('click')
    await wrapper.find('[data-tab="web-links"]').trigger('click')
    expect(useUiStore().personalDataTab).toBe('web-links')
  })
})
