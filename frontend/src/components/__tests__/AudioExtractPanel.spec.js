import { describe, it, expect, vi, beforeEach } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { ElMessage, ElMessageBox } from 'element-plus'
import AudioExtractPanel from '../AudioExtractPanel.vue'
import {
  ExtractAudio,
  CancelAudioExtract,
  CheckFileExists,
  OpenFileDialog,
  SaveFileDialog,
  OpenInExplorer
} from '../../../wailsjs/go/main/App'
import { ErrorCode } from '../../../src/utils/error'

vi.mock('element-plus', async () => {
  const actual = await vi.importActual('element-plus')
  return {
    ...actual,
    ElMessage: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
    // 覆盖确认弹窗：默认确认（resolve），用户取消用例 mockRejectedValue
    ElMessageBox: { confirm: vi.fn(() => Promise.resolve()) }
  }
})

vi.mock('../../../wailsjs/go/main/App', () => ({
  ExtractAudio: vi.fn(() => Promise.resolve({ outputPath: 'D:/v/sample.mp3', copied: false })),
  CancelAudioExtract: vi.fn(() => Promise.resolve(true)),
  CheckFileExists: vi.fn(() => Promise.resolve(false)),
  OpenFileDialog: vi.fn(() => Promise.resolve('')),
  SaveFileDialog: vi.fn(() => Promise.resolve('')),
  OpenInExplorer: vi.fn(() => Promise.resolve(true))
}))

// 捕获 EventsOn 注册的事件回调：用例内直接调回调模拟后端事件推送；off 闭包从
// eventHandlers 删除对应项，可断言注销行为（精准注销非 EventsOff 全局移除）
const eventHandlers = {}
let offFns = []
vi.mock('../../../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn((name, cb) => {
    eventHandlers[name] = cb
    const off = vi.fn(() => { delete eventHandlers[name] })
    offFns.push(off)
    return off
  }),
  EventsOff: vi.fn()
}))

// 模式切换 stub：真 EP 组件由 radio-group 统一接管 v-model，slot 内 radio 的
// emit 不会被 group 模板捕获，走 provide/inject 桥接（PptSplitPanel.spec 同款）
const stubs = {
  'el-radio-group': {
    template: '<div :class="{ \'is-disabled\': disabled }"><slot /></div>',
    props: ['modelValue', 'disabled'],
    emits: ['update:modelValue'],
    provide() {
      return { radioGroupStub: this }
    },
    methods: {
      select(value) {
        this.$emit('update:modelValue', value)
      }
    }
  },
  'el-radio': {
    template: '<label class="ae-radio" :data-value="value" :data-disabled="isDisabled ? \'1\' : \'0\'" @click="select"><slot /></label>',
    props: ['value', 'disabled'],
    inject: { radioGroupStub: { default: null } },
    computed: {
      isDisabled() {
        return !!this.disabled || !!(this.radioGroupStub && this.radioGroupStub.disabled)
      }
    },
    methods: {
      select() {
        if (this.isDisabled) return
        if (this.radioGroupStub) this.radioGroupStub.select(this.value)
        else this.$emit('update:modelValue', this.value)
      }
    }
  },
  'el-input': {
    template: '<input :value="modelValue" :placeholder="placeholder" :disabled="disabled" @input="onInput" />',
    props: ['modelValue', 'placeholder', 'disabled'],
    emits: ['update:modelValue', 'input'],
    methods: {
      onInput(e) {
        this.$emit('update:modelValue', e.target.value)
        this.$emit('input', e.target.value)
      }
    }
  },
  'el-select': {
    template: `<div class="ae-select" :data-value="modelValue" :data-disabled="disabled ? '1' : '0'"><slot /></div>`,
    props: ['modelValue', 'disabled'],
    emits: ['update:modelValue']
  },
  'el-option': { template: '<span />', props: ['label', 'value'] },
  'el-button': {
    template: '<button v-bind="$attrs" :disabled="disabled" @click="$emit(\'click\')"><slot /></button>',
    props: ['disabled', 'type', 'loading'],
    emits: ['click']
  }
}

const createWrapper = () => mount(AudioExtractPanel, { global: { stubs } })

const setInput = async (wrapper, value) => {
  await wrapper.find('input').setValue(value)
}

const clickButton = (wrapper, text) =>
  wrapper.findAll('button').find((b) => b.text() === text).trigger('click')

// 两个「浏览」按钮重名（源路径 / 输出路径）：按字段容器精确定位
const clickBrowseOutput = (wrapper) =>
  wrapper.findAll('.ae-path-row')[1].find('button').trigger('click')

const switchMode = async (wrapper, value) => {
  await wrapper.find(`.ae-radio[data-value="${value}"]`).trigger('click')
}

// 格式与码率 el-select（stub 根元素 class 由外部 class 合并保留）：
// 值/禁用态断言用 DOM 查询，值变更经 findComponent 拿组件实例 emit
const formatSelectEl = (wrapper) => wrapper.find('.ae-format-select')
const bitrateSelectEl = (wrapper) => wrapper.find('.ae-bitrate-select')
const formatSelectVm = (wrapper) => wrapper.findComponent('.ae-format-select')
const bitrateSelectVm = (wrapper) => wrapper.findComponent('.ae-bitrate-select')

describe('AudioExtractPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    ExtractAudio.mockImplementation(() => Promise.resolve({ outputPath: 'D:/v/sample.mp3', copied: false }))
    CancelAudioExtract.mockImplementation(() => Promise.resolve(true))
    CheckFileExists.mockImplementation(() => Promise.resolve(false))
    OpenFileDialog.mockImplementation(() => Promise.resolve(''))
    SaveFileDialog.mockImplementation(() => Promise.resolve(''))
    OpenInExplorer.mockImplementation(() => Promise.resolve(true))
    ElMessageBox.confirm.mockImplementation(() => Promise.resolve())
    for (const key of Object.keys(eventHandlers)) delete eventHandlers[key]
    offFns = []
  })

  // ==================== 事件监听生命周期 ====================

  it('挂载注册 audio-extract 三事件监听（progress/done/error）', () => {
    createWrapper()
    expect(Object.keys(eventHandlers).sort()).toEqual([
      'audio-extract:done',
      'audio-extract:error',
      'audio-extract:progress'
    ])
  })

  it('卸载时经 off 闭包精准注销全部监听（禁 EventsOff 全局移除）', () => {
    const wrapper = createWrapper()
    const fns = [...offFns]
    expect(fns.length).toBe(3)
    wrapper.unmount()
    fns.forEach((fn) => expect(fn).toHaveBeenCalled())
    expect(Object.keys(eventHandlers)).toHaveLength(0)
  })

  // ==================== 表单联动 ====================

  it('重编码 + mp3：码率可选（禁用态关闭）', () => {
    const wrapper = createWrapper()
    expect(bitrateSelectEl(wrapper).attributes('data-disabled')).toBe('0')
  })

  it('无损拷贝模式：码率禁用', async () => {
    const wrapper = createWrapper()
    await switchMode(wrapper, 'copy')
    expect(bitrateSelectEl(wrapper).attributes('data-disabled')).toBe('1')
  })

  it('重编码 + wav（无损格式）：码率禁用', async () => {
    const wrapper = createWrapper()
    formatSelectVm(wrapper).vm.$emit('update:modelValue', 'wav')
    await flushPromises()
    expect(bitrateSelectEl(wrapper).attributes('data-disabled')).toBe('1')
  })

  // ==================== 输出路径自动推导 ====================

  it('输入源路径后自动推导输出路径 = 源同级 <主干>.<格式>', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    expect(wrapper.findAll('input')[1].element.value).toBe('D:\\v\\sample.mp3')
  })

  it('格式切换联动扩展名（用户未手改输出路径时）', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    formatSelectVm(wrapper).vm.$emit('update:modelValue', 'flac')
    await flushPromises()
    expect(wrapper.findAll('input')[1].element.value).toBe('D:\\v\\sample.flac')
  })

  it('手动编辑输出路径后不再自动推导', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await wrapper.findAll('input')[1].setValue('E:\\else.mp3')
    formatSelectVm(wrapper).vm.$emit('update:modelValue', 'wav')
    await flushPromises()
    expect(wrapper.findAll('input')[1].element.value).toBe('E:\\else.mp3')
  })

  // ==================== 开始提取 ====================

  it('空视频路径点击开始：warning 不调后端', async () => {
    const wrapper = createWrapper()
    await clickButton(wrapper, '开始提取')
    expect(ElMessage.warning).toHaveBeenCalledWith('请输入视频文件路径')
    expect(ExtractAudio).not.toHaveBeenCalled()
  })

  it('空输出路径点击开始：warning 不调后端', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await wrapper.findAll('input')[1].setValue('')
    await clickButton(wrapper, '开始提取')
    expect(ElMessage.warning).toHaveBeenCalledWith('请输入输出音频路径')
    expect(ExtractAudio).not.toHaveBeenCalled()
  })

  it('开始提取：参数透传（mode/format/bitrate）且进行中禁用输入', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    formatSelectVm(wrapper).vm.$emit('update:modelValue', 'aac')
    await flushPromises()
    // 输出路径随格式联动为 aac，码率选 256k
    bitrateSelectVm(wrapper).vm.$emit('update:modelValue', '256k')
    await flushPromises()
    const clickPromise = clickButton(wrapper, '开始提取')
    expect(ExtractAudio).toHaveBeenCalledWith('D:\\v\\sample.mp4', 'D:\\v\\sample.aac', {
      mode: 'transcode',
      format: 'aac',
      bitrate: '256k'
    })
    await clickPromise
    await flushPromises()
    expect(ElMessage.success).toHaveBeenCalledWith('音频提取完成')
  })

  it('FFMPEG_NOT_FOUND reject：handleError 命中 WARNING_CODES 弹 warning', async () => {
    ExtractAudio.mockImplementation(() =>
      Promise.reject({ code: ErrorCode.AudioExtractFfmpegNotFound, message: '未找到 ffmpeg' })
    )
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalled()
    expect(ElMessage.error).not.toHaveBeenCalled()
    // 失败后状态复位：按钮可再次点击（extracting false）
    expect(wrapper.text()).not.toContain('正在提取音频')
  })

  it('FAILED reject：handleError 弹 error（非 warning）', async () => {
    ExtractAudio.mockImplementation(() =>
      Promise.reject({ code: ErrorCode.AudioExtractFailed, message: '音频提取失败：容器不兼容' })
    )
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(ElMessage.error).toHaveBeenCalled()
    expect(ElMessage.warning).not.toHaveBeenCalled()
  })

  it('提取成功渲染结果（outputPath + copied 标注）', async () => {
    ExtractAudio.mockImplementation(() => Promise.resolve({ outputPath: 'D:/v/sample.mp3', copied: true }))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(wrapper.text()).toContain('已提取（无损拷贝）：D:/v/sample.mp3')
  })

  // ==================== 取消与事件消费 ====================

  it('取消按钮调 CancelAudioExtract 并传本面板在途源路径', async () => {
    // 永挂 pending 保持 extracting 态（取消按钮 v-if 渲染）
    ExtractAudio.mockImplementation(() => new Promise(() => {}))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    await clickButton(wrapper, '取消提取')
    expect(CancelAudioExtract).toHaveBeenCalledWith('D:\\v\\sample.mp4')
    await flushPromises()
  })

  it('done 事件复位进行中状态（仅消费本面板 srcPath 的载荷）', async () => {
    ExtractAudio.mockImplementation(() => new Promise(() => {})) // 永挂 pending
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    expect(wrapper.text()).toContain('正在提取音频')
    // 他人载荷不消费
    eventHandlers['audio-extract:done']({ srcPath: 'OTHER.mp4', outPath: '' })
    await flushPromises()
    expect(wrapper.text()).toContain('正在提取音频')
    eventHandlers['audio-extract:done']({ srcPath: 'D:\\v\\sample.mp4', outPath: 'D:\\v\\sample.mp3' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('正在提取音频')
  })

  it('error 事件复位状态（提示由 Promise reject 分流承担，不双弹）', async () => {
    ExtractAudio.mockImplementation(() => new Promise(() => {})) // 永挂 pending
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    eventHandlers['audio-extract:error']({ srcPath: 'D:\\v\\sample.mp4', message: '失败' })
    await flushPromises()
    expect(wrapper.text()).not.toContain('正在提取音频')
    expect(ElMessage.error).not.toHaveBeenCalled()
  })

  // ==================== 对话框桥接（serve 手输兜底先例） ====================

  it('自动推导输出路径提交：不经覆盖确认（SaveFileDialog 语义独立）', async () => {
    CheckFileExists.mockImplementation(() => Promise.resolve(true))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4') // 未手动编辑 outPath
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(CheckFileExists).not.toHaveBeenCalled()
    expect(ExtractAudio).toHaveBeenCalled()
  })

  it('手输路径已存在：ElMessageBox 确认后提取', async () => {
    CheckFileExists.mockImplementation(() => Promise.resolve(true))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await wrapper.findAll('input')[1].setValue('D:\\v\\exists.mp3') // 手动编辑触发探测
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(CheckFileExists).toHaveBeenCalledWith('D:\\v\\exists.mp3')
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(ExtractAudio).toHaveBeenCalledWith('D:\\v\\sample.mp4', 'D:\\v\\exists.mp3', {
      mode: 'transcode', format: 'mp3', bitrate: ''
    })
  })

  it('手输路径已存在但用户取消确认：不提取', async () => {
    CheckFileExists.mockImplementation(() => Promise.resolve(true))
    ElMessageBox.confirm.mockImplementation(() => Promise.reject('cancel'))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await wrapper.findAll('input')[1].setValue('D:\\v\\exists.mp3')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(ElMessageBox.confirm).toHaveBeenCalled()
    expect(ExtractAudio).not.toHaveBeenCalled()
    expect(wrapper.text()).not.toContain('正在提取音频')
  })

  it('手输路径不存在：直接提取无确认', async () => {
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await wrapper.findAll('input')[1].setValue('D:\\v\\new.mp3')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    expect(CheckFileExists).toHaveBeenCalledWith('D:\\v\\new.mp3')
    expect(ElMessageBox.confirm).not.toHaveBeenCalled()
    expect(ExtractAudio).toHaveBeenCalled()
  })

  it('OpenFileDialog reject（serve 守卫）：静默返回，手输路径仍可用', async () => {
    OpenFileDialog.mockImplementation(() => Promise.reject(new Error('serve')))
    const wrapper = createWrapper()
    await clickButton(wrapper, '浏览')
    await flushPromises()
    expect(wrapper.findAll('input')[0].element.value).toBe('')
    await setInput(wrapper, 'D:\\v\\manual.mp4')
    expect(wrapper.findAll('input')[0].element.value).toBe('D:\\v\\manual.mp4')
  })

  it('SaveFileDialog resolve：写入输出路径并标记手动编辑', async () => {
    SaveFileDialog.mockImplementation(() => Promise.resolve('E:\\pick.mp3'))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickBrowseOutput(wrapper)
    await flushPromises()
    expect(SaveFileDialog).toHaveBeenCalledWith('sample.mp3', expect.any(Array))
    expect(wrapper.findAll('input')[1].element.value).toBe('E:\\pick.mp3')
    // 手动编辑标记生效：格式切换不再覆盖
    formatSelectVm(wrapper).vm.$emit('update:modelValue', 'wav')
    await flushPromises()
    expect(wrapper.findAll('input')[1].element.value).toBe('E:\\pick.mp3')
  })

  it('OpenInExplorer 失败：warning 中性提示不阻塞', async () => {
    OpenInExplorer.mockImplementation(() => Promise.resolve(false))
    const wrapper = createWrapper()
    await setInput(wrapper, 'D:\\v\\sample.mp4')
    await clickButton(wrapper, '开始提取')
    await flushPromises()
    await clickButton(wrapper, '打开文件夹')
    await flushPromises()
    expect(ElMessage.warning).toHaveBeenCalledWith('打开输出文件夹失败')
  })
})
