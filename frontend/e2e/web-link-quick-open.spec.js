/**
 * 网址速开弹窗 E2E（PR5，桌面默认通道）。
 *
 * 链路：Ctrl+Alt+W → 弹窗可见 → 输入关键词 → 回车 → BrowserOpenURL stub 记录
 * 出口转发参数 + RecordWebLinkOpen 记录访问 → 弹窗自动关闭；另覆盖 Esc 关闭与
 * 非 http(s) 守卫（手改脏数据下提示且不记录、不关闭）。
 *
 * 双通道口径（PRD 第 18 节裁决 6）：E2E 只测桌面默认通道，浏览器通道等价性由
 * components/__tests__/WebLinkQuickOpenDialog.spec.js 的 vi.mock 注入两种取值覆盖，
 * 本文件不伪造 isBrowserChannel() 全局态。速开弹窗不调用任何仅桌面方法。
 *
 * 键盘挂载竞态（e2e-testing.md §6.1）：goto 返回早于 Home onMounted 注册全局
 * keydown，按键 + 断言整体包进 expect(fn).toPass() 重试（置位幂等）。
 */
import { test, expect, getWailsCalls, activityPanel } from './fixtures'

/** 形状对齐 model.WebLink（含全量字段，避免 fixture 偏离真实契约） */
const LINK = {
  id: 'wl-quick-0001',
  title: '接口文档',
  url: 'https://example.com/api',
  path: 'dev/api',
  tags: ['后端'],
  note: '待评审',
  source: 'manual',
  createdAt: 1735689600000,
  updatedAt: 1735689600000,
  lastOpenedAt: 0,
  openCount: 0,
  read: false,
  archived: false,
  pinned: false
}

const LINK_SECOND = {
  ...LINK,
  id: 'wl-quick-0002',
  title: '发布清单',
  url: 'https://example.com/release',
  path: 'dev/ops',
  tags: ['运维'],
  note: ''
}

/** 手改脏数据：非 http(s) 协议，后端落盘 allowlist 不会写入，出口守卫必须拒绝 */
const DIRTY_LINK = {
  ...LINK,
  id: 'wl-quick-dirty',
  title: '脏数据链接',
  url: 'javascript:alert(1)',
  tags: [],
  note: ''
}

/** 打开首页并唤起速开弹窗，返回弹窗与目标输入框定位器 */
async function openQuickOpenDialog(page) {
  await page.goto('/')
  // 先等挂载确认，再按键（Home 全局 keydown 注册晚于 goto load 事件）
  await expect(activityPanel(page, 'directory')).toBeVisible()
  const dialog = page.locator('.web-link-quick-open-dialog')
  await expect(async () => {
    await page.keyboard.press('Control+Alt+w')
    await expect(dialog).toBeVisible()
  }).toPass({ timeout: 10_000 })
  const input = dialog.locator('[data-field="quick-open-keyword"]')
  await expect(input).toBeFocused()
  return { dialog, input }
}

test.describe('网址速开：快捷键、检索与外链出口', () => {
  test.use({ wailsOverrides: { ListWebLinks: [LINK, LINK_SECOND] } })

  test('Ctrl+Alt+W → 关键词 → 回车：出口转发 URL、记录打开、自动关闭', async ({ page }) => {
    const { dialog, input } = await openQuickOpenDialog(page)

    // 无关键词展示全量、不截断（裁决 2）
    await expect(dialog.locator('[data-action="quick-open-item"]')).toHaveCount(2)
    await expect(dialog.locator('[data-web-link-id="wl-quick-0002"]')).toBeVisible()

    await input.fill('接口')
    await expect(dialog.locator('[data-action="quick-open-item"]')).toHaveCount(1)
    await expect(dialog.locator('[data-web-link-id="wl-quick-0001"]')).toBeVisible()

    await input.press('Enter')
    await expect(dialog).toBeHidden()

    // 裁决 4 链路顺序：先经唯一外链出口（BrowserOpenURL），再记录访问，最后关闭
    await expect.poll(async () => (await getWailsCalls(page, 'BrowserOpenURL')).length).toBe(1)
    expect((await getWailsCalls(page, 'BrowserOpenURL'))[0].args).toEqual([LINK.url])
    await expect.poll(async () => (await getWailsCalls(page, 'RecordWebLinkOpen')).length).toBe(1)
    expect((await getWailsCalls(page, 'RecordWebLinkOpen'))[0].args).toEqual([LINK.id])
    const all = await getWailsCalls(page)
    expect(all.findIndex(c => c.method === 'BrowserOpenURL'))
      .toBeLessThan(all.findIndex(c => c.method === 'RecordWebLinkOpen'))
  })

  test('上下键选择第二项，回车打开对应网址', async ({ page }) => {
    const { dialog, input } = await openQuickOpenDialog(page)

    await input.press('ArrowDown')
    await expect(dialog.locator('[data-web-link-id="wl-quick-0002"]')).toHaveClass(/quick-open-item--active/)
    await input.press('Enter')
    await expect(dialog).toBeHidden()

    await expect.poll(async () => (await getWailsCalls(page, 'BrowserOpenURL')).length).toBe(1)
    expect((await getWailsCalls(page, 'BrowserOpenURL'))[0].args).toEqual([LINK_SECOND.url])
    expect((await getWailsCalls(page, 'RecordWebLinkOpen'))[0].args).toEqual([LINK_SECOND.id])
  })

  test('CloseOnPressEscape：Esc 关闭弹窗，不产生任何打开副作用', async ({ page }) => {
    const { dialog, input } = await openQuickOpenDialog(page)
    await input.fill('接口')
    await input.press('Escape')
    await expect(dialog).toBeHidden()
    expect(await getWailsCalls(page, 'BrowserOpenURL')).toHaveLength(0)
    expect(await getWailsCalls(page, 'RecordWebLinkOpen')).toHaveLength(0)
  })
})

test.describe('网址速开：非 http(s) 守卫', () => {
  test.use({ wailsOverrides: { ListWebLinks: [DIRTY_LINK] } })

  test('回车后提示 http(s) 限制，零出口转发、零记录、弹窗保持打开', async ({ page }) => {
    const { dialog, input } = await openQuickOpenDialog(page)
    await input.fill('脏数据')
    await expect(dialog.locator('[data-action="quick-open-item"]')).toHaveCount(1)
    await input.press('Enter')

    await expect(page.locator('.el-message').filter({ hasText: 'http(s)' })).toBeVisible()
    expect(await getWailsCalls(page, 'BrowserOpenURL')).toHaveLength(0)
    expect(await getWailsCalls(page, 'RecordWebLinkOpen')).toHaveLength(0)
    await expect(dialog).toBeVisible()
  })
})
