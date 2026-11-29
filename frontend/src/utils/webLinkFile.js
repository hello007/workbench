/**
 * 网页地址缓存 JSON 导入导出文件 IO 单点（PRD 第 16 节裁决 5）。
 *
 * Go 侧只提供纯文本进出（ExportWebLinksJSON / ImportWebLinksJSON），不弹对话框、
 * 不感知通道；文件选择按 isBrowserChannel() 分流：
 * - 桌面模式：SaveFileDialog + SaveFile / OpenFileDialog + ReadFileBytes；
 * - 浏览器访问模式：<a download> Blob / <input type="file"> + FileReader。
 *
 * app_preview.go 的 wailsRuntimeUnavailable 守卫保持原样：浏览器通道根本不调用
 * 两个原生对话框方法，因此不存在「绕过守卫」或「守卫拒绝后无功能」的问题。
 * ReadFileBytes 返回的是 *model.FileBytes（base64 / error 字段，非 error 返回值），
 * 还原文本必须走 decodeBase64Utf8，禁裸 atob（中文 UTF-8 双重编码乱码）。
 */
import {
  ExportWebLinksJSON,
  ImportWebLinksJSON,
  SaveFileDialog,
  OpenFileDialog,
  ReadFileBytes,
  SaveFile
} from '../../wailsjs/go/main/App'
import { isBrowserChannel } from '../transport'
import { decodeBase64Utf8 } from './base64'

const WEB_LINK_FILE_NAME = 'web_links.json'
const JSON_FILTERS = [{ DisplayName: 'JSON 文件', Pattern: '*.json' }]

/** 对话框返回值统一取首个：照 AiFunctionConfigDialog.vue 先例兼容数组形态。 */
const firstPath = (picked) => {
  const path = Array.isArray(picked) ? picked[0] : picked
  return typeof path === 'string' ? path : ''
}

/**
 * 导出全量网址为 JSON 文件。
 *
 * @returns {Promise<{path: string}|null>} 成功返回落点（浏览器通道为下载文件名），
 *   用户取消返回 null（静默，调用方不弹错误）
 */
export async function exportWebLinks() {
  const text = await ExportWebLinksJSON()
  if (isBrowserChannel()) {
    downloadJsonText(text)
    return { path: WEB_LINK_FILE_NAME }
  }
  const path = firstPath(await SaveFileDialog(WEB_LINK_FILE_NAME, JSON_FILTERS))
  if (!path) return null
  await SaveFile(path, text, 'utf-8')
  return { path }
}

/** 浏览器通道下载：Blob → 临时 <a download> 触发 → 立即回收 URL 与节点。 */
function downloadJsonText(text) {
  const url = URL.createObjectURL(new Blob([text], { type: 'application/json;charset=utf-8' }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = WEB_LINK_FILE_NAME
  document.body.appendChild(anchor)
  try {
    anchor.click()
  } finally {
    anchor.remove()
    URL.revokeObjectURL(url)
  }
}

/**
 * 导入 JSON 备份：按通道读取文本后交后端整批校验合并。
 *
 * 整批校验失败（E_WEB_LINK_IMPORT_INVALID）与文件读取失败均上抛，由调用方
 * 经 handleError 分流；用户取消返回 null，不弹错误。
 *
 * @returns {Promise<object|null>} 后端 WebLinkImportResult，或 null（取消）
 */
export async function importWebLinks() {
  const text = isBrowserChannel() ? await pickBrowserFileText() : await pickDesktopFileText()
  if (text === null) return null
  return await ImportWebLinksJSON(text)
}

/** 桌面模式：原生打开对话框 → ReadFileBytes → base64 还原 UTF-8 文本。 */
async function pickDesktopFileText() {
  const path = firstPath(await OpenFileDialog('选择网址备份文件', JSON_FILTERS))
  if (!path) return null
  const bytes = await ReadFileBytes(path)
  if (bytes?.error) throw new Error('读取文件失败：' + bytes.error)
  if (bytes?.tooLarge) throw new Error('文件过大（超 50MB），无法导入')
  return bytes?.base64 ? decodeBase64Utf8(bytes.base64) : ''
}

/**
 * 浏览器模式：临时 <input type="file"> 选文件 → FileReader.readAsText(utf-8)。
 * 取消（cancel 事件 / 无选中文件）返回 null；不在 window 上注册任何监听
 * （E2E window 级监听计数规则：常驻面板不得新增全局监听）。
 */
function pickBrowserFileText() {
  const input = document.createElement('input')
  input.type = 'file'
  input.accept = '.json,application/json'
  document.body.appendChild(input)
  return new Promise((resolve, reject) => {
    const finish = (error, text) => {
      input.remove()
      if (error) reject(error)
      else resolve(text)
    }
    input.addEventListener('cancel', () => finish(null, null))
    input.addEventListener('change', () => {
      const file = input.files?.[0]
      if (!file) {
        finish(null, null)
        return
      }
      const reader = new FileReader()
      reader.onload = () => finish(null, String(reader.result ?? ''))
      reader.onerror = () => finish(reader.error || new Error('读取文件失败'))
      reader.readAsText(file, 'utf-8')
    })
    input.click()
  })
}
