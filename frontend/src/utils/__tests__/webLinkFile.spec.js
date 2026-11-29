/**
 * webLinkFile.js 双通道文件 IO 单测（PRD 第 16 节裁决 5 / 7 / 8）。
 *
 * isBrowserChannel 经 vi.mock('../../transport') 注入（模块级替换），不伪造
 * window.go / window.runtime 等全局态；E2E 只测桌面路径，浏览器路径的
 * <a download> Blob 与 <input type="file"> + FileReader 分支由本文件覆盖。
 */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { exportWebLinks, importWebLinks } from '../webLinkFile'
import { isBrowserChannel } from '../../transport'
import { decodeBase64Utf8 } from '../base64'
import {
  ExportWebLinksJSON,
  ImportWebLinksJSON,
  SaveFileDialog,
  OpenFileDialog,
  ReadFileBytes,
  SaveFile
} from '../../../wailsjs/go/main/App'

vi.mock('../../transport', () => ({ isBrowserChannel: vi.fn() }))
vi.mock('../base64', () => ({ decodeBase64Utf8: vi.fn() }))
vi.mock('../../../wailsjs/go/main/App', () => ({
  ExportWebLinksJSON: vi.fn(),
  ImportWebLinksJSON: vi.fn(),
  SaveFileDialog: vi.fn(),
  OpenFileDialog: vi.fn(),
  ReadFileBytes: vi.fn(),
  SaveFile: vi.fn()
}))

const JSON_TEXT = '{"schemaVersion":1,"exportedAt":0,"links":[{"title":"中文文档"}]}'
const JSON_FILTERS = [{ DisplayName: 'JSON 文件', Pattern: '*.json' }]
const importResult = { added: 2, skipped: ['https://dup.example.com：与既有记录重复，已跳过'], failed: [] }

const originalCreateObjectURL = URL.createObjectURL
const originalRevokeObjectURL = URL.revokeObjectURL

describe('webLinkFile 桌面通道', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    isBrowserChannel.mockReturnValue(false)
    ExportWebLinksJSON.mockResolvedValue(JSON_TEXT)
    ImportWebLinksJSON.mockResolvedValue(importResult)
    SaveFileDialog.mockResolvedValue('')
    OpenFileDialog.mockResolvedValue('')
    ReadFileBytes.mockResolvedValue({ base64: '', error: '', tooLarge: false })
    SaveFile.mockResolvedValue(undefined)
    decodeBase64Utf8.mockReturnValue(JSON_TEXT)
  })

  it('导出：ExportWebLinksJSON → SaveFileDialog → SaveFile(path, text, utf-8)', async () => {
    SaveFileDialog.mockResolvedValue('D:\\backup\\web_links.json')
    const result = await exportWebLinks()
    expect(isBrowserChannel).toHaveBeenCalled()
    expect(ExportWebLinksJSON).toHaveBeenCalledTimes(1)
    expect(SaveFileDialog).toHaveBeenCalledWith('web_links.json', JSON_FILTERS)
    expect(SaveFile).toHaveBeenCalledWith('D:\\backup\\web_links.json', JSON_TEXT, 'utf-8')
    expect(result).toEqual({ path: 'D:\\backup\\web_links.json' })
  })

  it('导出取消（空串 / 空数组）静默返回 null，不写文件', async () => {
    expect(await exportWebLinks()).toBeNull()
    expect(SaveFile).not.toHaveBeenCalled()
    SaveFileDialog.mockResolvedValue([])
    expect(await exportWebLinks()).toBeNull()
    expect(SaveFile).not.toHaveBeenCalled()
  })

  it('导入：OpenFileDialog → ReadFileBytes → decodeBase64Utf8 → ImportWebLinksJSON', async () => {
    OpenFileDialog.mockResolvedValue(['D:\\backup\\web_links.json'])
    ReadFileBytes.mockResolvedValue({ base64: '5Lit5paH', error: '', tooLarge: false })
    decodeBase64Utf8.mockReturnValue(JSON_TEXT)
    const result = await importWebLinks()
    expect(OpenFileDialog).toHaveBeenCalledWith('选择网址备份文件', JSON_FILTERS)
    // 对话框数组形态照 AiFunctionConfigDialog.vue 先例统一取首个
    expect(ReadFileBytes).toHaveBeenCalledWith('D:\\backup\\web_links.json')
    expect(decodeBase64Utf8).toHaveBeenCalledWith('5Lit5paH')
    expect(ImportWebLinksJSON).toHaveBeenCalledWith(JSON_TEXT)
    expect(result).toEqual(importResult)
  })

  it('导入取消（空串）静默返回 null，不读文件、不调后端', async () => {
    expect(await importWebLinks()).toBeNull()
    expect(ReadFileBytes).not.toHaveBeenCalled()
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()
  })

  it('ReadFileBytes 的 error / tooLarge 上抛且绝不调用 ImportWebLinksJSON', async () => {
    OpenFileDialog.mockResolvedValue('x.json')
    ReadFileBytes.mockResolvedValue({ base64: '', error: '文件不存在', tooLarge: false })
    await expect(importWebLinks()).rejects.toThrow('读取文件失败')
    expect(decodeBase64Utf8).not.toHaveBeenCalled()
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()

    ReadFileBytes.mockResolvedValue({ base64: 'xxx', error: '', tooLarge: true })
    await expect(importWebLinks()).rejects.toThrow('文件过大')
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()
  })

  it('空 base64 以空文本交后端整批校验（E_WEB_LINK_IMPORT_INVALID 由调用方分流）', async () => {
    OpenFileDialog.mockResolvedValue('x.json')
    await importWebLinks()
    expect(decodeBase64Utf8).not.toHaveBeenCalled()
    expect(ImportWebLinksJSON).toHaveBeenCalledWith('')
  })
})

describe('webLinkFile 浏览器通道（vi.mock 注入 isBrowserChannel）', () => {
  let createObjectURL
  let revokeObjectURL

  beforeEach(() => {
    vi.clearAllMocks()
    isBrowserChannel.mockReturnValue(true)
    ExportWebLinksJSON.mockResolvedValue(JSON_TEXT)
    ImportWebLinksJSON.mockResolvedValue(importResult)
    createObjectURL = vi.fn(() => 'blob:mock-1')
    revokeObjectURL = vi.fn()
    URL.createObjectURL = createObjectURL
    URL.revokeObjectURL = revokeObjectURL
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    document.querySelectorAll('a[download], input[type="file"]').forEach(node => node.remove())
    if (originalCreateObjectURL) URL.createObjectURL = originalCreateObjectURL
    else delete URL.createObjectURL
    if (originalRevokeObjectURL) URL.revokeObjectURL = originalRevokeObjectURL
    else delete URL.revokeObjectURL
  })

  it('导出：Blob → 临时 <a download> → revokeObjectURL，且不调用原生对话框 / SaveFile', async () => {
    let anchorSnapshot = null
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function () {
      anchorSnapshot = { download: this.download, href: this.href }
    })
    const result = await exportWebLinks()
    expect(ExportWebLinksJSON).toHaveBeenCalledTimes(1)
    expect(createObjectURL).toHaveBeenCalledTimes(1)
    const blob = createObjectURL.mock.calls[0][0]
    expect(blob).toBeInstanceOf(Blob)
    expect(blob.type).toBe('application/json;charset=utf-8')
    expect(blob.size).toBe(new Blob([JSON_TEXT]).size)
    expect(anchorSnapshot.download).toBe('web_links.json')
    expect(anchorSnapshot.href).toContain('blob:mock-1')
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock-1')
    // 临时节点点击后立即移除，不留游离 DOM
    expect(document.querySelector('a[download]')).toBeNull()
    expect(SaveFileDialog).not.toHaveBeenCalled()
    expect(SaveFile).not.toHaveBeenCalled()
    expect(result).toEqual({ path: 'web_links.json' })
  })

  it('导入：<input type=file> → FileReader.readAsText(utf-8) → ImportWebLinksJSON', async () => {
    const file = new File([JSON_TEXT], 'web_links.json', { type: 'application/json' })
    const readAsText = vi.fn()
    class FakeFileReader {
      readAsText(target, encoding) {
        readAsText(target, encoding)
        this.result = '浏览器读出的中文文本'
        this.onload()
      }
    }
    vi.stubGlobal('FileReader', FakeFileReader)
    let inputSnapshot = null
    vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(function () {
      inputSnapshot = { type: this.type, accept: this.accept }
      Object.defineProperty(this, 'files', { configurable: true, value: [file] })
      this.dispatchEvent(new Event('change'))
    })
    const result = await importWebLinks()
    expect(inputSnapshot).toEqual({ type: 'file', accept: '.json,application/json' })
    expect(readAsText).toHaveBeenCalledWith(file, 'utf-8')
    expect(ImportWebLinksJSON).toHaveBeenCalledWith('浏览器读出的中文文本')
    expect(OpenFileDialog).not.toHaveBeenCalled()
    expect(ReadFileBytes).not.toHaveBeenCalled()
    expect(decodeBase64Utf8).not.toHaveBeenCalled()
    expect(document.querySelector('input[type="file"]')).toBeNull()
    expect(result).toEqual(importResult)
  })

  it('导入取消（cancel 事件 / change 无文件）静默返回 null，不调后端导入', async () => {
    vi.stubGlobal('FileReader', class { readAsText() {} })
    const clickSpy = vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(function () {
      this.dispatchEvent(new Event('cancel'))
    })
    expect(await importWebLinks()).toBeNull()
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()
    expect(document.querySelector('input[type="file"]')).toBeNull()

    clickSpy.mockImplementation(function () {
      Object.defineProperty(this, 'files', { configurable: true, value: [] })
      this.dispatchEvent(new Event('change'))
    })
    expect(await importWebLinks()).toBeNull()
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()
  })

  it('FileReader.onerror 上抛，交调用方 handleError 分流', async () => {
    const file = new File([JSON_TEXT], 'web_links.json', { type: 'application/json' })
    class FakeFileReader {
      readAsText() {
        this.error = new Error('读取中断')
        this.onerror()
      }
    }
    vi.stubGlobal('FileReader', FakeFileReader)
    vi.spyOn(HTMLInputElement.prototype, 'click').mockImplementation(function () {
      Object.defineProperty(this, 'files', { configurable: true, value: [file] })
      this.dispatchEvent(new Event('change'))
    })
    await expect(importWebLinks()).rejects.toThrow('读取中断')
    expect(ImportWebLinksJSON).not.toHaveBeenCalled()
  })
})
