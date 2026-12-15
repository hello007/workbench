<template>
  <div class="ae-panel">
    <div class="tool-panel-titlebar">
      <span class="tool-panel-title">音频提取</span>
      <span class="tool-panel-titlebar-hint">从视频文件中提取音频轨为独立音频文件（ffmpeg）</span>
    </div>

    <!-- 源文件路径：手动输入 + 浏览按钮（桌面端原生对话框桥接；serve 浏览器
         通道对话框不可用时手输仍可用） -->
    <div class="ae-field">
      <span class="ae-field-label">视频路径</span>
      <div class="ae-path-row">
        <el-input
          v-model="srcPath"
          placeholder="输入或浏览选择视频文件路径（mp4/mkv/mov/avi 等）"
          :disabled="extracting"
        />
        <el-button :disabled="extracting" @click="browseFile">浏览</el-button>
      </div>
    </div>

    <!-- 提取模式：重编码（默认，跨容器通用）/ 无损拷贝（秒级，仅源音轨与目标
         容器兼容时可用，不兼容时按失败提示改用重编码） -->
    <div class="ae-field">
      <span class="ae-field-label">提取模式</span>
      <el-radio-group v-model="mode" :disabled="extracting">
        <el-radio value="transcode">重编码</el-radio>
        <el-radio value="copy">无损拷贝原音轨</el-radio>
      </el-radio-group>
    </div>

    <!-- 输出格式与码率：copy 模式格式仍可选（输出容器由扩展名确定，源音轨编码
         与容器不兼容时执行失败并引导改用重编码）；码率仅重编码且 mp3/aac 消费 -->
    <div class="ae-field">
      <span class="ae-field-label">输出格式</span>
      <div class="ae-format-row">
        <el-select v-model="format" class="ae-format-select" :disabled="extracting">
          <el-option v-for="f in FORMAT_OPTIONS" :key="f.value" :label="f.label" :value="f.value" />
        </el-select>
        <el-select
          v-model="bitrate"
          class="ae-bitrate-select"
          :disabled="extracting || mode !== 'transcode' || !BITRATE_APPLICABLE.includes(format)"
        >
          <el-option v-for="b in BITRATE_OPTIONS" :key="b.value" :label="b.label" :value="b.value" />
        </el-select>
      </div>
    </div>

    <!-- 输出路径：SaveFileDialog 选定（桌面，自带覆盖确认）+ 手输兜底（浏览器
         通道）；未手动修改时按源文件主干 + 当前格式自动推导 -->
    <div class="ae-field">
      <span class="ae-field-label">输出路径</span>
      <div class="ae-path-row">
        <el-input v-model="outPath" placeholder="输入或浏览选择音频输出路径" :disabled="extracting" @input="markOutPathTouched" />
        <el-button :disabled="extracting" @click="browseOutput">浏览</el-button>
      </div>
    </div>

    <div class="ae-hint">
      {{ modeHint }}已存在的输出文件将被覆盖。ffmpeg 未安装时请在「设置 → 外部应用 → ffmpeg 程序路径」配置，或将其加入系统 PATH。
    </div>

    <!-- 进度态：MVP 粗粒度（audio-extract:progress 事件驱动，不解析转码百分比） -->
    <div v-if="extracting" class="ae-progress">正在提取音频…</div>

    <!-- 结果展示：输出文件 + 「打开文件夹」（经 OpenInExplorer 桥接资源管理器） -->
    <div v-if="result" class="ae-result">
      <div class="ae-result-head">
        <div class="ae-result-summary">
          已提取{{ result.copied ? '（无损拷贝）' : '' }}：{{ result.outputPath }}
        </div>
        <el-button size="small" @click="openOutputDir">打开文件夹</el-button>
      </div>
    </div>

    <div class="ae-actions">
      <el-button v-if="extracting" type="warning" @click="cancelExtract">取消提取</el-button>
      <el-button type="primary" :loading="extracting" @click="startExtract">开始提取</el-button>
    </div>
  </div>
</template>

<script setup>
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  ExtractAudio,
  CancelAudioExtract,
  CheckFileExists,
  OpenFileDialog,
  SaveFileDialog,
  OpenInExplorer
} from '../../wailsjs/go/main/App'
// 仅引 EventsOn：用其返回的「注销本监听器」闭包在组件卸载时调用，精准移除
// 本组件的 audio-extract:* 监听器。禁用 EventsOff——会误删其他监听方
// （PptSplitPanel 同款注释语义）。
import { EventsOn } from '../../wailsjs/runtime/runtime'
import { handleError } from '../utils/error'

// 工具箱内嵌面板（对齐 PptSplitPanel 模式）：无 modelValue/visible 概念，事件
// 监听随组件挂载注册、卸载注销（工具切换 = 卸载重挂）。关闭工具箱（组件卸载）
// 时在途提取后台继续跑属可接受语义（与 PPT 拆分「关闭不取消」一致）。

// ---- 常量 ----
// 输出格式选项（与后端 model 音频提取域白名单一致：mp3/wav/aac/flac）
const FORMAT_OPTIONS = [
  { value: 'mp3', label: 'MP3（通用）' },
  { value: 'wav', label: 'WAV（无损）' },
  { value: 'aac', label: 'AAC（通用）' },
  { value: 'flac', label: 'FLAC（无损）' }
]
// 码率选项（后端仅 mp3/aac 消费；wav/flac 无损编码无码率概念，选择器禁用）
const BITRATE_OPTIONS = [
  { value: '', label: '默认码率' },
  { value: '128k', label: '128 kbps' },
  { value: '192k', label: '192 kbps' },
  { value: '256k', label: '256 kbps' },
  { value: '320k', label: '320 kbps' }
]
// 码率适用的格式集合（与后端 buildFfmpegArgs 消费面一致）
const BITRATE_APPLICABLE = ['mp3', 'aac']

// ---- 表单 ----
const srcPath = ref('')
const mode = ref('transcode')
const format = ref('mp3')
const bitrate = ref('')
const outPath = ref('')
// 用户是否手动编辑过输出路径：手动修改后不再自动推导（防覆盖用户输入）
let outPathTouched = false

// 源文件主干（去扩展名 + 去引号），输出路径自动推导用
const srcStem = () => {
  const p = (srcPath.value || '').trim()
  if (!p) return ''
  const normalized = p.replaceAll('\\', '/')
  const name = normalized.split('/').pop() || ''
  const dot = name.lastIndexOf('.')
  return dot > 0 ? name.slice(0, dot) : name
}

// 输出路径自动推导：源文件或格式变化且用户未手动编辑时，重算为源同级 <主干>.<格式>
watch([srcPath, format], () => {
  if (outPathTouched) return
  const stem = srcStem()
  if (!stem) {
    outPath.value = ''
    return
  }
  const p = srcPath.value.trim()
  const sep = p.includes('\\') ? '\\' : '/'
  const dir = p.slice(0, p.length - (p.split(sep).pop() || '').length)
  outPath.value = dir + stem + '.' + format.value
})

const markOutPathTouched = () => {
  outPathTouched = true
}

// 模式提示文案：无损拷贝明示容器兼容性限制（失败时后端 message 亦引导改用重编码）
const modeHint = computed(() => {
  if (mode.value === 'copy') {
    return '无损拷贝不重编码、秒级完成，但要求源音轨编码与目标容器兼容（如 AAC → M4A/MP4）；不兼容时提取失败，请改用重编码。'
  }
  return '重编码将音频轨转码为所选格式（跨容器通用）；码率仅对 MP3/AAC 生效，WAV/FLAC 为无损编码不设码率。'
})

// ---- 提取状态 ----
const extracting = ref(false)
// 提取结果 model.AudioExtractResult { outputPath, copied }（Promise 返回值写入）
const result = ref(null)
// 本面板在途提取的源路径：audio-extract:* 事件载荷 srcPath 的过滤依据，
// 防其他入口发起的提取事件串入本面板状态（对齐 PptSplitPanel pendingSrcPath）
let pendingSrcPath = null

const resetExtractState = () => {
  extracting.value = false
  pendingSrcPath = null
}

const startExtract = async () => {
  const src = srcPath.value.trim()
  const out = outPath.value.trim()
  if (!src) {
    ElMessage.warning('请输入视频文件路径')
    return
  }
  if (!out) {
    ElMessage.warning('请输入输出音频路径')
    return
  }
  // 手输输出路径的覆盖确认：SaveFileDialog 自带覆盖确认不经此逻辑；手输路径
  // 无法经对话框确认覆盖，提交前经 CheckFileExists 探测 + ElMessageBox 确认
  // （单次确认链；探测失败降级不拦截——对齐对话框调用 catch 先例，不阻塞主流程）
  if (outPathTouched) {
    let exists = false
    try {
      exists = await CheckFileExists(out)
    } catch {
      exists = false
    }
    if (exists) {
      try {
        await ElMessageBox.confirm(`输出文件已存在：${out}`, '覆盖确认', {
          type: 'warning',
          confirmButtonText: '覆盖',
          cancelButtonText: '取消'
        })
      } catch {
        return
      }
    }
  }
  extracting.value = true
  result.value = null
  pendingSrcPath = src
  try {
    const res = await ExtractAudio(src, out, { mode: mode.value, format: format.value, bitrate: bitrate.value })
    result.value = res || null
    if (res) ElMessage.success('音频提取完成')
  } catch (error) {
    // 错误经 handleError 按 code 分流：FFMPEG_NOT_FOUND/CANCELLED/INVALID_PARAMS
    // 弹 warning（含安装指引/中性取消提示），FAILED 弹 error（含 stderr 摘要）
    handleError('音频提取失败: ', error)
  } finally {
    resetExtractState()
  }
}

// 取消在途提取：后端经 audio-extract:done 事件 + Promise reject
// （E_AUDIO_EXTRACT_CANCELLED，handleError 命中 WARNING_CODES 弹中性 warning）
// 双通道收尾
const cancelExtract = async () => {
  try {
    await CancelAudioExtract(pendingSrcPath)
  } catch (error) {
    handleError('取消提取失败: ', error)
  }
}

// 浏览选择视频文件：桌面端经后端桥接原生对话框；serve 浏览器通道对话框不可用
// （后端守卫返回错误），对齐 PptSplitPanel browseFile 先例 catch 静默返回（输入框
// 手动输入路径仍可用）
const browseFile = async () => {
  let path
  try {
    path = await OpenFileDialog('选择视频文件', [
      { DisplayName: '视频文件', Pattern: '*.mp4;*.mkv;*.mov;*.avi;*.webm;*.flv;*.ts;*.m4v' },
      { DisplayName: '全部文件', Pattern: '*.*' }
    ])
  } catch {
    return
  }
  if (!path) return
  // OpenFileDialog 可能返回数组或单字符串，统一取首个
  const filePath = Array.isArray(path) ? path[0] : path
  if (filePath) srcPath.value = filePath
}

// 浏览选择输出路径：桌面端保存对话框（自带覆盖确认）；serve 浏览器通道不可用
// 时 catch 静默返回（输入框手动输入路径仍可用），对齐 browseFile 先例
const browseOutput = async () => {
  const stem = srcStem()
  let path
  try {
    path = await SaveFileDialog(stem ? `${stem}.${format.value}` : `audio.${format.value}`, [
      { DisplayName: '音频文件', Pattern: '*.mp3;*.wav;*.aac;*.flac' }
    ])
  } catch {
    return
  }
  if (!path) return
  outPath.value = Array.isArray(path) ? path[0] : path
  outPathTouched = true
}

// 打开输出目录（桌面端资源管理器桥接）：打开失败与调用异常均 warning 中性提示，
// 对齐 PptSplitPanel openOutputDir 先例，不阻塞主流程
const openOutputDir = async () => {
  if (!result.value?.outputPath) return
  const dir = result.value.outputPath.replaceAll('\\', '/').split('/').slice(0, -1).join('\\')
  try {
    const ok = await OpenInExplorer(dir)
    if (!ok) ElMessage.warning('打开输出文件夹失败')
  } catch {
    ElMessage.warning('打开输出文件夹失败')
  }
}

// ---- audio-extract:* 事件监听（挂载注册 / 卸载闭包精准注销） ----
// MVP 粗粒度进度：progress 仅驱动「正在提取」态展示，不解析转码百分比；
// done 是成功与取消共用终态（后端取消不发 error），结果写入由 Promise 返回值
// 承担（与 PptSplitPanel done 事件先于 Promise 到达的竞态处理一致）；
// error 时提示统一由 Promise reject 走 handleError 分流，此处仅复位状态。
const onProgress = (payload) => {
  if (!payload || payload.srcPath !== pendingSrcPath) return
  // 粗粒度态由 extracting ref 驱动，此处无需额外写入
}

const onDone = (payload) => {
  if (!payload || payload.srcPath !== pendingSrcPath) return
  resetExtractState()
}

const onError = (payload) => {
  if (!payload || payload.srcPath !== pendingSrcPath) return
  resetExtractState()
}

let offProgress = null
let offDone = null
let offError = null

const registerListeners = () => {
  offProgress = EventsOn('audio-extract:progress', onProgress)
  offDone = EventsOn('audio-extract:done', onDone)
  offError = EventsOn('audio-extract:error', onError)
}

const unregisterListeners = () => {
  if (offProgress) { offProgress(); offProgress = null }
  if (offDone) { offDone(); offDone = null }
  if (offError) { offError(); offError = null }
}

onMounted(() => {
  registerListeners()
})

onBeforeUnmount(() => {
  unregisterListeners()
})
</script>

<style scoped>
.ae-panel {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-md);
}

.ae-field {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
}

.ae-field-label {
  font-size: 13px;
  color: var(--text-secondary);
}

.ae-path-row {
  display: flex;
  gap: var(--spacing-sm);
}

.ae-path-row .el-input {
  flex: 1;
}

.ae-format-row {
  display: flex;
  gap: var(--spacing-sm);
}

.ae-format-select {
  width: 180px;
}

.ae-bitrate-select {
  width: 140px;
}

.ae-hint {
  font-size: 12px;
  line-height: 1.5;
  color: var(--text-tertiary);
}

.ae-progress {
  padding: var(--spacing-sm) var(--spacing-md);
  font-size: 13px;
  color: var(--primary-color);
  background: var(--primary-bg);
  border-radius: var(--radius-md);
}

.ae-result {
  padding: var(--spacing-sm) var(--spacing-md);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-light);
  border-radius: var(--radius-md);
}

.ae-result-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-sm);
}

.ae-result-summary {
  font-size: 13px;
  font-weight: 500;
  color: var(--success-color, var(--el-color-success));
  word-break: break-all;
}

.ae-actions {
  display: flex;
  gap: var(--spacing-sm);
}
</style>
