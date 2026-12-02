// focusInput.js 输入聚焦与快捷键判定测试
// 覆盖：原生元素、ElInput 实例代理、stub 根元素回退、光标末尾、滚动到底、保存组合键矩阵
import { describe, it, expect, vi, afterEach } from 'vitest'
import { focusInputAtEnd, focusDialogFirst, isSaveShortcut, resolveInputElement, resolveButtonElement } from '../focusInput'

const createTextarea = (value = '') => {
  const el = document.createElement('textarea')
  el.value = value
  document.body.appendChild(el)
  return el
}

afterEach(() => {
  document.body.innerHTML = ''
  vi.restoreAllMocks()
})

describe('resolveInputElement', () => {
  it('优先取 ElInput 实例暴露的 textarea', () => {
    const textarea = createTextarea()
    const component = { textarea, input: document.createElement('input') }
    expect(resolveInputElement(component)).toBe(textarea)
  })

  it('无 textarea 时取 input', () => {
    const input = document.createElement('input')
    const component = { input }
    expect(resolveInputElement(component)).toBe(input)
  })

  it('原生元素直接返回', () => {
    const textarea = createTextarea()
    expect(resolveInputElement(textarea)).toBe(textarea)
  })

  it('stub 组件回退到根元素内的可编辑控件', () => {
    const wrapper = document.createElement('div')
    const textarea = document.createElement('textarea')
    wrapper.appendChild(textarea)
    expect(resolveInputElement({ $el: wrapper })).toBe(textarea)
  })

  it('空值与非输入元素返回 null', () => {
    expect(resolveInputElement(null)).toBeNull()
    expect(resolveInputElement(document.createElement('div'))).toBeNull()
  })

  it('按钮解析与输入解析共用根元素单点：原生按钮与组件实例均可解析', () => {
    const button = document.createElement('button')
    expect(resolveButtonElement(button)).toBe(button)
    expect(resolveButtonElement({ $el: button })).toBe(button)
    const wrapper = document.createElement('div')
    wrapper.appendChild(button)
    expect(resolveButtonElement({ $el: wrapper })).toBe(button)
    expect(resolveButtonElement(null)).toBeNull()
    expect(resolveButtonElement({})).toBeNull()
  })
})

describe('focusInputAtEnd', () => {
  it('聚焦后光标落在文本末尾', () => {
    const textarea = createTextarea('已有内容')
    // jsdom 写 value 时会把光标放到末尾，先归零才能验证工具自身把光标移回末尾
    textarea.setSelectionRange(0, 0)
    const focusSpy = vi.spyOn(textarea, 'focus')

    expect(focusInputAtEnd(textarea)).toBe(true)
    expect(focusSpy).toHaveBeenCalledTimes(1)
    expect(textarea.selectionStart).toBe(4)
    expect(textarea.selectionEnd).toBe(4)
  })

  it('长文本同时滚动到底部', () => {
    const textarea = createTextarea('x'.repeat(200))
    // jsdom 不做布局，scrollHeight 恒 0；用属性覆写模拟溢出
    Object.defineProperty(textarea, 'scrollHeight', { value: 480, configurable: true })
    focusInputAtEnd(textarea)
    expect(textarea.scrollTop).toBe(480)
  })

  it('ElInput 实例走其 textarea 并定位末尾', () => {
    const textarea = createTextarea('abc')
    textarea.setSelectionRange(0, 0)
    expect(focusInputAtEnd({ textarea })).toBe(true)
    expect(textarea.selectionStart).toBe(3)
  })

  it('找不到可编辑元素时返回 false 且不抛错', () => {
    expect(focusInputAtEnd(null)).toBe(false)
    expect(focusInputAtEnd({})).toBe(false)
  })
})

describe('isSaveShortcut', () => {
  const event = (overrides) => ({
    ctrlKey: false,
    metaKey: false,
    altKey: false,
    shiftKey: false,
    key: 's',
    ...overrides
  })

  it('Ctrl+S 与 Cmd+S 命中，大小写不敏感', () => {
    expect(isSaveShortcut(event({ ctrlKey: true }))).toBe(true)
    expect(isSaveShortcut(event({ metaKey: true }))).toBe(true)
    expect(isSaveShortcut(event({ ctrlKey: true, key: 'S' }))).toBe(true)
  })

  it('缺少 Ctrl/Cmd 或带 Alt/Shift 时不命中', () => {
    expect(isSaveShortcut(event({}))).toBe(false)
    expect(isSaveShortcut(event({ ctrlKey: true, altKey: true }))).toBe(false)
    expect(isSaveShortcut(event({ ctrlKey: true, shiftKey: true }))).toBe(false)
  })

  it('非 S 键与空事件不命中', () => {
    expect(isSaveShortcut(event({ ctrlKey: true, key: 'a' }))).toBe(false)
    expect(isSaveShortcut(null)).toBe(false)
  })

  it('输入法组合中不命中', () => {
    expect(isSaveShortcut(event({ ctrlKey: true, isComposing: true }))).toBe(false)
    expect(isSaveShortcut(event({ ctrlKey: true, keyCode: 229 }))).toBe(false)
  })
})

// el-dialog 统一聚焦单点：@opened 回调内 nextTick 后聚焦（EP focus-trap 时点）
describe('focusDialogFirst', () => {
  const createButton = () => {
    const el = document.createElement('button')
    el.textContent = '关闭'
    document.body.appendChild(el)
    return el
  }

  it('返回 Promise，调用当下不聚焦、nextTick 后才聚焦（@opened 时点语义）', async () => {
    const input = createTextarea('已有内容')
    const pending = focusDialogFirst(input)
    expect(pending).toBeInstanceOf(Promise)
    expect(document.activeElement).not.toBe(input)
    await expect(pending).resolves.toBe(true)
    expect(document.activeElement).toBe(input)
  })

  it('可编辑控件走 focusInputAtEnd：聚焦并把光标放到文本末尾', async () => {
    const textarea = createTextarea('abc')
    textarea.setSelectionRange(0, 0)
    expect(await focusDialogFirst(textarea)).toBe(true)
    expect(document.activeElement).toBe(textarea)
    expect(textarea.selectionStart).toBe(3)
    expect(textarea.selectionEnd).toBe(3)
  })

  it('ElInput 实例（textarea 代理）同样走 focusInputAtEnd', async () => {
    const textarea = createTextarea('xyz')
    textarea.setSelectionRange(0, 0)
    expect(await focusDialogFirst({ textarea })).toBe(true)
    expect(document.activeElement).toBe(textarea)
    expect(textarea.selectionStart).toBe(3)
  })

  it('同一目标只解析一次：复用已解析元素聚焦，不二次读取根元素', async () => {
    const wrapper = document.createElement('div')
    const textarea = createTextarea('abc')
    wrapper.appendChild(textarea)
    document.body.appendChild(wrapper)
    textarea.setSelectionRange(0, 0)
    let reads = 0
    const target = {}
    Object.defineProperty(target, '$el', {
      get() {
        reads += 1
        return wrapper
      }
    })
    expect(await focusDialogFirst(target)).toBe(true)
    expect(reads).toBe(1)
    expect(document.activeElement).toBe(textarea)
    expect(textarea.selectionStart).toBe(3)
  })

  it('结果弹窗的「关闭」按钮走原生 focus（原生元素与组件实例两种形态）', async () => {
    const nativeButton = createButton()
    expect(await focusDialogFirst(nativeButton)).toBe(true)
    expect(document.activeElement).toBe(nativeButton)

    const stubButton = createButton()
    expect(await focusDialogFirst({ $el: stubButton })).toBe(true)
    expect(document.activeElement).toBe(stubButton)
  })

  it('找不到可聚焦元素时返回 false 且不抛错', async () => {
    await expect(focusDialogFirst(null)).resolves.toBe(false)
    await expect(focusDialogFirst({})).resolves.toBe(false)
    await expect(focusDialogFirst(document.createElement('div'))).resolves.toBe(false)
  })
})
