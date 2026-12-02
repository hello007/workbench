/**
 * 输入控件聚焦并定位光标到文本末尾。
 *
 * 新建/编辑入口打开后统一走这里，避免三处各写一遍 focus + setSelectionRange：
 * - 原生 input / textarea 直接传入即可；
 * - Element Plus ElInput 实例取它暴露的 textarea / input；stub 组件没有该属性时
 *   回退到根元素内的 textarea/input，单测无需为 stub 额外实现转发；
 * - 长文本聚焦后滚动到底部，光标位置与可视区域保持一致。
 *
 * 应用内 el-dialog 的「@opened + nextTick 聚焦」单点见文件末尾 focusDialogFirst：
 * 有可编辑控件时走 focusInputAtEnd，无可编辑控件的结果弹窗走按钮原生 focus。
 */
import { nextTick } from 'vue'

const EDITABLE_SELECTOR = 'textarea, input'
const BUTTON_SELECTOR = 'button, [tabindex], a[href]'
const DIALOG_FOCUS_SELECTOR = `${EDITABLE_SELECTOR}, ${BUTTON_SELECTOR}`

/**
 * 按 selector 从目标解析原生元素单点。
 *
 * 目标可是原生元素（以自身为根）或组件实例（回落 $el 为根）；根自身命中
 * selector 时返回根，否则取根内首个匹配后代。resolveInputElement /
 * resolveButtonElement / focusDialogFirst 共用本函数，禁各写一份三段式解析链。
 *
 * @param {object|HTMLElement|null} target 原生元素 / 组件实例
 * @param {string} selector 可聚焦元素 CSS 选择器
 * @returns {HTMLElement|null}
 */
const resolveRootElement = (target, selector) => {
  if (!target) return null
  const root = typeof target.matches === 'function' ? target : target.$el
  if (!root || typeof root.matches !== 'function') return null
  if (root.matches(selector)) return root
  return typeof root.querySelector === 'function' ? root.querySelector(selector) : null
}

/**
 * 解析输入组件对应的原生可编辑元素。
 *
 * @param {object|HTMLElement|null} target ElInput 实例 / 组件实例 / 原生元素
 * @returns {HTMLElement|null}
 */
export const resolveInputElement = (target) => {
  if (!target) return null
  if (target.textarea) return target.textarea
  if (target.input) return target.input
  return resolveRootElement(target, EDITABLE_SELECTOR)
}

/** 解析按钮 / 组件根元素对应的原生可聚焦元素（结果类弹窗的「关闭」按钮用）。 */
export const resolveButtonElement = (target) => resolveRootElement(target, BUTTON_SELECTOR)

/**
 * 聚焦已解析出的原生元素；atEnd 时把光标放到文本末尾并滚动到底部。
 *
 * 入参必须是解析完成的原生元素，不再对目标做任何二次解析（D9 审核修复第 10 项）。
 * setSelectionRange 的能力判断用于兼容不同渲染环境（stub / 非输入元素），不是
 * 类型白名单——number 等类型同样有该方法但会抛错，本工具不接收此类输入。
 *
 * @param {HTMLElement|null} el 已解析的原生元素
 * @param {boolean} atEnd 是否为可编辑控件（定位光标到末尾）
 * @returns {boolean} 是否找到并可聚焦原生元素
 */
const focusResolvedElement = (el, atEnd) => {
  if (!el || typeof el.focus !== 'function') return false
  el.focus()
  if (!atEnd) return true
  const end = typeof el.value === 'string' ? el.value.length : 0
  if (typeof el.setSelectionRange === 'function') {
    el.setSelectionRange(end, end)
  }
  if (typeof el.scrollTop === 'number') {
    el.scrollTop = el.scrollHeight
  }
  return true
}

/**
 * 聚焦输入控件，把光标放到文本末尾并滚动到底部。
 *
 * @param {object|HTMLElement|null} target ElInput 实例 / 组件实例 / 原生元素
 * @returns {boolean} 是否找到并可聚焦原生元素
 */
export const focusInputAtEnd = (target) => focusResolvedElement(resolveInputElement(target), true)

/**
 * 解析 el-dialog 首个可聚焦元素：组合 selector **只解析一次**，命中元素后按自身
 * 是否可编辑决定「光标末尾」或「原生 focus」；ElInput 实例的 textarea/input 代理
 * 属性直接复用，不进入根元素解析链。禁「resolveInputElement 判一次 +
 * focusInputAtEnd 内部再解析一次」的重复解析（D9 审核修复第 10 项）。
 *
 * @param {object|HTMLElement|null} target 第一个可编辑组件 / 「关闭」按钮的组件实例或原生元素
 * @returns {{el: HTMLElement|null, atEnd: boolean}}
 */
const resolveDialogFirst = (target) => {
  if (!target) return { el: null, atEnd: false }
  const direct = target.textarea || target.input
  if (direct) return { el: direct, atEnd: true }
  const el = resolveRootElement(target, DIALOG_FOCUS_SELECTOR)
  const atEnd = !!el && typeof el.matches === 'function' && el.matches(EDITABLE_SELECTOR)
  return { el, atEnd }
}

/**
 * 判断是否为 Ctrl/Cmd + S 保存组合键（不区分 S 大小写）。
 * Shift、Alt 参与时不命中，把 Ctrl+Shift+S 等系统「另存为」留给系统；
 * 输入法组合中（isComposing）不命中，与其他快捷键入口保持同一口径。
 *
 * @param {KeyboardEvent} event
 * @returns {boolean}
 */
export const isSaveShortcut = (event) => {
  if (!event) return false
  if (event.isComposing || event.keyCode === 229) return false
  if (!(event.ctrlKey || event.metaKey)) return false
  if (event.altKey || event.shiftKey) return false
  return String(event.key).toLowerCase() === 's'
}

/**
 * el-dialog 打开后的统一聚焦单点：组件侧只写 `@opened="focusDialogFirst(xxxRef)"`。
 *
 * 必须挂在 @opened（打开动画结束）而非 @open：EP 2.14.5 的 focus-trap 会在
 * @open 阶段把焦点夺回 dialog wrapper，nextTick 里的 input.focus() 会被覆盖
 * （先例 FolderTree.vue:537-546，jsdom 测不出、真机实测不获焦）。
 * 可编辑控件走 focusInputAtEnd（聚焦 + 光标末尾 + 滚动到底）；结果类弹窗无
 * 编辑控件，改走按钮原生 focus。
 *
 * @param {object|HTMLElement|null} target 第一个可编辑组件 / 「关闭」按钮的组件实例或原生元素
 *        （模板中 `ref` 自动解包后传入，工具本身不接收未解包的 ref 对象）
 * @returns {Promise<boolean>} nextTick 后是否成功聚焦
 */
export const focusDialogFirst = (target) => nextTick(() => {
  const { el, atEnd } = resolveDialogFirst(target)
  return focusResolvedElement(el, atEnd)
})
