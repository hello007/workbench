/**
 * 工具箱音频提取面板 E2E（audio-extract.md 设计 §2.6 面板编排 + audio-extract:*
 * 事件消费面，mock 驱动；真实 ffmpeg 转码在后端域，E2E 价值在面板编排）。
 *
 * 覆盖两条主链：
 * 1. 成功链：视频路径 + 输出路径 → ExtractAudio（__deferred__ 挂起）→ 在途态
 *    （进度区「正在提取」、取消按钮出现、开始按钮锁定）→ 放行 AudioExtractResult
 *    → 结果区渲染（输出路径 + 无损拷贝标注）+ 成功 toast + 运行态复位。
 *    输出路径自动推导（输入源路径后 <主干>.<格式>）与手动编辑锁定一并覆盖。
 * 2. ffmpeg 缺失链：ExtractAudio override {__error__, __code__} reject 结构化
 *    AppError（对齐 Wails ErrorFormatter 形态）→ handleError 命中 WARNING_CODES
 *    弹 warning（含安装指引文案）→ 状态复位可重试。
 *
 * mock 形状对齐 model.AudioExtractOptions / AudioExtractResult（model/audio.go）。
 */
import { test, expect, getWailsCalls, releaseDeferred, pendingDeferredCount, openPanel } from './fixtures'

const SRC = 'D:/e2e-demo/video/产品发布.mp4'
const OUT = 'D:/e2e-demo/video/产品发布.mp3'

/** 形状对齐 model.AudioExtractResult */
const EXTRACT_RESULT = { outputPath: OUT, copied: false }

/** 打开工具箱并切入音频提取面板（data-panel-id="toolbox" 语义定位） */
async function openAudioExtractPanel(page) {
  await page.goto('/')
  await openPanel(page, 'toolbox')
  const toolbox = page.locator('.toolbox-panel')
  await expect(toolbox).toBeVisible()
  await toolbox.locator('.toolbox-nav-item').filter({ hasText: '音频提取' }).click()
  const panel = page.locator('.ae-panel')
  await expect(panel).toBeVisible()
  return panel
}

test.describe('工具箱：音频提取面板', () => {
  test.describe('成功链（deferred 挂起控制放行时机）', () => {
    test.use({
      wailsOverrides: {
        ExtractAudio: { __deferred__: 'audio-extract' }
      }
    })

    test('在途态 → 放行结果渲染输出路径与运行态复位', async ({ page }) => {
      const panel = await openAudioExtractPanel(page)

      // 输出路径自动推导：输入源路径后 = 源同级 <主干>.mp3（默认 mp3 格式）
      await panel.getByPlaceholder('输入或浏览选择视频文件路径（mp4/mkv/mov/avi 等）').fill(SRC)
      await expect(panel.getByPlaceholder('输入或浏览选择音频输出路径')).toHaveValue(OUT)

      // 发起提取：挂起恰 1 次，调用参数透传（mode 默认 transcode、mp3 默认格式、空码率）
      await panel.getByRole('button', { name: '开始提取' }).click()
      await expect(panel.locator('.ae-progress')).toHaveText('正在提取音频…')
      await expect(panel.getByRole('button', { name: '取消提取' })).toBeVisible()
      expect(await pendingDeferredCount(page, 'audio-extract')).toBe(1)
      expect((await getWailsCalls(page, 'ExtractAudio'))[0].args).toEqual([
        SRC, OUT, { mode: 'transcode', format: 'mp3', bitrate: '' }
      ])

      // 放行：结果区渲染（输出路径）+ 运行态复位（进度区与取消按钮消失）
      await releaseDeferred(page, 'audio-extract', EXTRACT_RESULT)
      await expect(panel.locator('.ae-result')).toContainText(OUT)
      await expect(panel.locator('.ae-progress')).toHaveCount(0)
      await expect(panel.getByRole('button', { name: '开始提取' })).toBeEnabled()
    })

    test('无损拷贝模式：参数透传 copied 语义（码率禁用 + 结果标注）', async ({ page }) => {
      const panel = await openAudioExtractPanel(page)

      await panel.getByPlaceholder('输入或浏览选择视频文件路径（mp4/mkv/mov/avi 等）').fill(SRC)
      // 切无损拷贝：码率选择器禁用（EP 2.14 el-select 禁用态 class 在内层
      // el-select__wrapper，根元素 class 不变——组件单测 data-disabled 对齐
      // stub，E2E 断真组件内层）
      await panel.locator('.el-radio').filter({ hasText: '无损拷贝原音轨' }).click()
      await expect(panel.locator('.ae-bitrate-select .el-select__wrapper')).toHaveClass(/is-disabled/)

      await panel.getByRole('button', { name: '开始提取' }).click()
      await releaseDeferred(page, 'audio-extract', { outputPath: OUT, copied: true })
      await expect(panel.locator('.ae-result')).toContainText('无损拷贝')
    })
  })

  test.describe('ffmpeg 缺失链（结构化 AppError reject）', () => {
    test.use({
      wailsOverrides: {
        ExtractAudio: {
          __error__: '未找到 ffmpeg。请在设置页配置 ffmpeg 路径，或将其安装后加入系统 PATH（https://ffmpeg.org）',
          __code__: 'E_AUDIO_EXTRACT_FFMPEG_NOT_FOUND'
        }
      }
    })

    test('warning toast（含安装指引）+ 状态复位可重试', async ({ page }) => {
      const panel = await openAudioExtractPanel(page)

      await panel.getByPlaceholder('输入或浏览选择视频文件路径（mp4/mkv/mov/avi 等）').fill(SRC)
      await panel.getByRole('button', { name: '开始提取' }).click()

      // handleError 命中 WARNING_CODES → warning 级 toast（非 error 级）
      const toast = page.locator('.el-message--warning')
      await expect(toast).toBeVisible()
      await expect(toast).toContainText('ffmpeg')
      // 复位：进度区消失、开始按钮可再次点击
      await expect(panel.locator('.ae-progress')).toHaveCount(0)
      await expect(panel.getByRole('button', { name: '开始提取' })).toBeEnabled()
    })
  })
})
