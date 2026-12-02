/**
 * 网页地址缓存签页 E2E（PR3）。
 *
 * 链路：活动栏切「个人数据」（默认落在「网页地址缓存」签页）→ 新增一条网址 →
 * 搜索 → 目录前缀筛选 → 打开（RecordWebLinkOpen + BrowserOpenURL stub）→
 * 标记归档 → 常用网址区显示；另设一条用例覆盖剪贴板批量导入格式示例与明细。
 *
 * fixture 设计：
 * - 面板 v-show 常驻挂载，挂载即 ListWebLinks / ListFavoriteWebLinks，故用
 *   __rules__ 跨方法状态机表达「AddWebLink 之后有条目、UpdateWebLink 之后归档」，
 *   与调用次数无关（列表刷新、重试等触发点增减不会让断言失真）。
 * - BrowserOpenURL 由 e2e/wails-init.js 的 runtime stub 记入 __wailsCalls，
 *   用例经 getWailsCalls(page, 'BrowserOpenURL') 断言出口转发参数。
 * - 既有 LINK2（path='devil/docs'）用于目录前缀边界：选中 'dev' 不得误命中它。
 */
import { test, expect, getWailsCalls, openPanel } from './fixtures'

const LINK = {
  id: 'wl-e2e-0001',
  title: '接口文档',
  url: 'https://example.com/api',
  path: 'dev/docs',
  tags: ['后端', '文档'],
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

// 前缀边界数据：'dev' 不得误命中 'devil/docs'（folderPrefixMatch 恰等或 prefix/）
const LINK_SIBLING = {
  ...LINK,
  id: 'wl-e2e-0002',
  title: '边界网址',
  url: 'https://example.com/boundary',
  path: 'devil/docs',
  tags: [],
  note: ''
}

const LINK_ARCHIVED = { ...LINK, archived: true }

/**
 * __rules__ 后命中覆盖前命中：UpdateWebLink（归档）声明在最后，归档后列表
 * 返回归档态；打开动作只经 RecordWebLinkOpen（无对应规则），列表保持未归档。
 */
const BASE_OVERRIDES = {
  ListWebLinks: {
    __rules__: [
      { after: 'AddWebLink', value: [LINK, LINK_SIBLING] },
      { after: 'AddWebLinksFromText', value: [LINK, LINK_SIBLING] },
      { after: 'UpdateWebLink', value: [LINK_ARCHIVED, LINK_SIBLING] }
    ],
    __default__: [LINK_SIBLING]
  },
  ListFavoriteWebLinks: {
    __rules__: [{ after: 'AddWebLink', value: [LINK] }],
    __default__: []
  }
}

/** 打开首页并切到「个人数据」面板，确认默认签页为「网页地址缓存」 */
async function openWebLinkPanel(page) {
  await page.goto('/')
  await openPanel(page, 'personal-data')
  await expect(page.locator('[data-tab="web-links"]')).toHaveClass(/is-active/)
  await expect(page.locator('.web-link-panel')).toBeVisible()
}

test.describe('网页地址缓存：新增、检索、目录、打开与归档', () => {
  test.use({ wailsOverrides: BASE_OVERRIDES })

  test('新增一条网址 → 搜索 → 目录前缀筛选 → 打开 → 归档 → 常用网址区', async ({ page }) => {
    await openWebLinkPanel(page)

    // ---- 1. 新增：标题 + 网址 + 目录 + 标签 + 备注 ----
    await page.locator('.web-link-panel [data-action="create"]').click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '新增网址' })
    await expect(dialog).toBeVisible()
    // 格式示例与占位符均在弹窗内；data-field 落在 EP el-input 内层控件（§5.4）
    await dialog.locator('[data-field="title"]').fill(LINK.title)
    await dialog.locator('[data-field="url"]').fill(LINK.url)
    await dialog.locator('[data-field="path"]').fill(LINK.path)
    await dialog.locator('[data-field="tags"]').fill('#文档,后端')
    await dialog.locator('[data-field="note"]').fill(LINK.note)
    await dialog.locator('[data-action="save"]').click()
    await expect(dialog).toBeHidden()

    const row = page.locator('.web-link-panel [data-web-link-id="wl-e2e-0001"]')
    await expect(row).toBeVisible()
    await expect(row.locator('.link-title')).toHaveText(LINK.title)
    await expect(row.locator('.link-url')).toHaveText(LINK.url)
    // 卡片内不渲染目录路径，标签与备注按需展示
    await expect(row.locator('.link-path')).toHaveCount(0)
    await expect(row.locator('.link-tag')).toHaveCount(2)
    await expect(row.locator('.link-note')).toHaveText(LINK.note)

    // 保存入参：Path 归一、标签去 # 前缀与去重、source=manual
    const addCalls = await getWailsCalls(page, 'AddWebLink')
    expect(addCalls).toHaveLength(1)
    expect(addCalls[0].args[0]).toMatchObject({
      title: LINK.title,
      url: LINK.url,
      path: 'dev/docs',
      tags: ['文档', '后端'],
      note: LINK.note,
      source: 'manual'
    })

    // ---- 2. 搜索：命中标题；不命中给出空态 ----
    await page.locator('.web-link-panel [data-field="search"]').fill('接口文档')
    await expect(row).toBeVisible()
    await expect(page.locator('.web-link-panel [data-web-link-id="wl-e2e-0002"]')).toHaveCount(0)
    await page.locator('.web-link-panel [data-field="search"]').fill('无此网址')
    await expect(page.locator('.web-link-panel .link-empty')).toContainText('没有匹配')
    await page.locator('.web-link-panel [data-field="search"]').fill('')

    // ---- 3. 目录前缀筛选：'dev' 命中 dev/docs，不误命中 devil/docs ----
    await page.locator('.web-link-panel [data-folder-path="dev"]').click()
    await expect(row).toBeVisible()
    await expect(page.locator('.web-link-panel [data-web-link-id="wl-e2e-0002"]')).toHaveCount(0)
    // 点虚拟根恢复全量（正向内容断言）
    await page.locator('.web-link-panel [data-folder-path=""]').click()
    await expect(page.locator('.web-link-panel [data-web-link-id="wl-e2e-0002"]')).toBeVisible()

    // ---- 4. 打开：先记录访问，再经唯一外链出口转发 ----
    await row.locator('[data-action="open"]').click()
    await expect.poll(async () => (await getWailsCalls(page, 'RecordWebLinkOpen')).length).toBe(1)
    expect((await getWailsCalls(page, 'RecordWebLinkOpen'))[0].args).toEqual([LINK.id])
    // BrowserOpenURL 在 RecordWebLinkOpen resolve 后的微任务里写入，单独轮询避免竞态
    await expect.poll(async () => (await getWailsCalls(page, 'BrowserOpenURL')).length).toBe(1)
    expect((await getWailsCalls(page, 'BrowserOpenURL'))[0].args).toEqual([LINK.url])

    // ---- 5. 标记归档：UpdateWebLink 携带 archived=true 且全量带上其余字段 ----
    await row.locator('[data-action="archive"]').click()
    await expect.poll(async () => (await getWailsCalls(page, 'UpdateWebLink')).length).toBe(1)
    const archiveArgs = (await getWailsCalls(page, 'UpdateWebLink'))[0].args
    expect(archiveArgs[0]).toBe(LINK.id)
    expect(archiveArgs[1]).toMatchObject({ archived: true, title: LINK.title, url: LINK.url, path: LINK.path })
    await expect(row.locator('.link-flag--archive')).toBeVisible()

    // ---- 6. 常用网址区：固定置顶 + 补足由后端单点提供，前端只渲染 ----
    const favorite = page.locator('.favorite-section [data-favorite-id="wl-e2e-0001"]')
    await expect(favorite).toBeVisible()
    await expect(favorite).toContainText(LINK.title)
  })
})

test.describe('网页地址缓存：剪贴板批量导入', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      AddWebLinksFromText: { added: 2, skipped: ['https://dup.example.com：与既有记录重复，已跳过'], failed: ['第 3 行：字段过多'] }
    }
  })

  test('导入弹窗显示格式示例，提交后展示新增/跳过/失败明细', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="import"]').click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '从剪贴板批量导入' })
    await expect(dialog).toBeVisible()
    // 格式示例常驻（PR1 裁决 3），且明确支持「仅 URL」最简形态
    await expect(dialog).toContainText('网址 | 标题 | 标签1,标签2 | 目录路径')
    await expect(dialog).toContainText('也可只填网址')

    const text = 'https://example.com/a\nhttps://example.com/b | 标题 | #文档 | dev/docs'
    await dialog.locator('[data-field="import-text"]').fill(text)
    await dialog.locator('[data-action="import-confirm"]').click()

    expect((await getWailsCalls(page, 'AddWebLinksFromText'))[0].args).toEqual([text])
    await expect(dialog.locator('[data-result="added"]')).toContainText('2')
    await expect(dialog.locator('[data-result="skipped"]')).toContainText('1')
    await expect(dialog.locator('[data-result="failed"]')).toContainText('1')
    await expect(dialog).toContainText('与既有记录重复，已跳过')
    await expect(dialog).toContainText('字段过多')
    // 失败不影响已成功条目：导入后列表重建（既有边界条目仍在）
    await expect(page.locator('.web-link-panel [data-web-link-id="wl-e2e-0002"]')).toBeVisible()
  })
})

// PR4：E2E 只测桌面路径（默认分流，wails-init.js 已注入 window.go），浏览器
// 通道的 Blob 下载 / <input type=file> 由 src/utils/__tests__/webLinkFile.spec.js
// 的 vi.mock 注入覆盖，不为 E2E 伪造 isBrowserChannel() 全局态（裁决 7）。
const MOVED_LINK = { ...LINK, path: 'docs/api' }
const EXPORT_TEXT = '{"schemaVersion":1,"exportedAt":0,"links":[]}'

// 改键桩口径（PR6 校正表述，断言与桩数值形状均不变）：
// - MoveWebLinkFolder 返回 moved:1 / skipped:1 条，只驱动结果面板「已改键 N 条」
//   「N 条因重复被跳过」与逐条明细的渲染断言；明细里的 https://example.com/dup
//   是示意文本，不对应 ListWebLinks 列表中的实际条目。
// - ListWebLinks 是独立状态机：改键前后列表各 2 条由桩显式给定，「记录总数
//   2 → 2」断言只锁定 beforeTotal/afterTotal 取重拉列表长度、前端不按
//   moved/skipped 自行推导这一消费口径，不代表后端落盘后的条目数变化。
// - 后端 RewriteFolder 无条件落盘且源侧重复项不落库，真实改键总数必然减少；
//   该「源侧重复不落库 → 4 → 3」语义由组件单测 WebLinkCachePanel.spec.js
//   覆盖，E2E 桩不重复模拟，勿据本桩推断后端行为。
test.describe('网页地址缓存：目录改键（PR4 桌面路径）', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinks: {
        __rules__: [{ after: 'MoveWebLinkFolder', value: [MOVED_LINK, LINK_SIBLING] }],
        __default__: [LINK, LINK_SIBLING]
      },
      MoveWebLinkFolder: { moved: 1, skipped: ['https://example.com/dup：与既有记录重复，已跳过'] }
    }
  })

  test('选中目录 → 改键弹窗 → MoveWebLinkFolder → 明细与总数变化 → 重建目录树', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-folder-path="dev"]').click()
    await page.locator('.web-link-panel [data-action="move-folder"]').click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '目录重命名 / 移动' })
    await expect(dialog).toBeVisible()
    await expect(dialog.locator('[data-field="move-old"]')).toHaveValue('dev')
    await dialog.locator('[data-field="move-new"]').fill('docs/api')
    await dialog.locator('[data-action="move-confirm"]').click()

    await expect.poll(async () => (await getWailsCalls(page, 'MoveWebLinkFolder')).length).toBe(1)
    expect((await getWailsCalls(page, 'MoveWebLinkFolder'))[0].args).toEqual(['dev', 'docs/api'])
    await expect(dialog.locator('[data-result="moved"]')).toContainText('1')
    await expect(dialog.locator('[data-result="skipped"]')).toContainText('1 条因重复被跳过')
    await expect(dialog).toContainText('https://example.com/dup：与既有记录重复，已跳过')
    await expect(dialog.locator('[data-result="total"]')).toContainText('2 → 2')
    // 重拉列表：新路径生效；目录树由新 Path 集合重建出 docs 节点
    await expect(page.locator('.web-link-panel [data-folder-path="docs"]')).toHaveCount(1)
    await expect(page.locator('.web-link-panel [data-folder-path="docs"]').locator('.folder-node-badge')).toHaveText('1')
  })

  test('移到自身子树本地拦截，不调用 MoveWebLinkFolder', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="move-folder"]').click()
    const dialog = page.locator('.el-dialog').filter({ hasText: '目录重命名 / 移动' })
    await dialog.locator('[data-field="move-old"]').fill('dev')
    await dialog.locator('[data-field="move-new"]').fill('dev/sub')
    await dialog.locator('[data-action="move-confirm"]').click()
    await expect(page.locator('.el-message').filter({ hasText: '目录不能移入自身子树' })).toBeVisible()
    expect(await getWailsCalls(page, 'MoveWebLinkFolder')).toHaveLength(0)
  })
})

test.describe('网页地址缓存：JSON 导出（PR4 桌面路径）', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ExportWebLinksJSON: EXPORT_TEXT,
      SaveFileDialog: 'D:\\backup\\web_links.json'
    }
  })

  test('导出：ExportWebLinksJSON → SaveFileDialog → SaveFile(path, text, utf-8)', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="export-json"]').click()
    await expect.poll(async () => (await getWailsCalls(page, 'SaveFile')).length).toBe(1)
    expect((await getWailsCalls(page, 'ExportWebLinksJSON'))[0].args).toEqual([])
    expect((await getWailsCalls(page, 'SaveFileDialog'))[0].args).toEqual([
      'web_links.json',
      [{ DisplayName: 'JSON 文件', Pattern: '*.json' }]
    ])
    expect((await getWailsCalls(page, 'SaveFile'))[0].args).toEqual([
      'D:\\backup\\web_links.json', EXPORT_TEXT, 'utf-8'
    ])
  })
})

test.describe('网页地址缓存：JSON 导出取消（PR4 桌面路径）', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ExportWebLinksJSON: EXPORT_TEXT,
      SaveFileDialog: ''
    }
  })

  test('对话框返回空串时静默取消，不调用 SaveFile', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="export-json"]').click()
    await expect.poll(async () => (await getWailsCalls(page, 'SaveFileDialog')).length).toBe(1)
    expect(await getWailsCalls(page, 'SaveFile')).toHaveLength(0)
    await expect(page.locator('.el-message--error')).toHaveCount(0)
  })
})

// D1/D3：显式目录清单的创建、持久化可见性与删除守卫。ListWebLinkFolders 用
// __rules__ 状态机表达「创建后有目录、删除后回空」，与界面重拉次数无关。
const FOLDER_PATH = '工作/项目/文档'

test.describe('网页地址缓存：新建目录与显式目录清单', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinkFolders: {
        __rules__: [
          { after: 'CreateWebLinkFolder', value: [FOLDER_PATH] },
          { after: 'DeleteWebLinkFolder', value: [] }
        ],
        __default__: []
      },
      CreateWebLinkFolder: [FOLDER_PATH],
      DeleteWebLinkFolder: []
    }
  })

  test('新建三级中文目录：@opened 聚焦输入框，创建后树出现完整层级', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="create-folder"]').click()
    const dialog = page.locator('.el-dialog:visible').filter({ hasText: '新建目录' })
    await expect(dialog).toBeVisible()
    const pathInput = dialog.locator('[data-field="create-folder-path"]')
    await expect(pathInput).toBeFocused()
    await pathInput.fill(FOLDER_PATH)
    await dialog.locator('[data-action="create-folder-confirm"]').click()

    await expect.poll(async () => (await getWailsCalls(page, 'CreateWebLinkFolder')).length).toBe(1)
    expect((await getWailsCalls(page, 'CreateWebLinkFolder'))[0].args).toEqual([FOLDER_PATH])
    await expect(page.locator('.web-link-panel [data-folder-path="工作"]')).toBeVisible()
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目"]')).toBeVisible()
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目/文档"]')).toBeVisible()
    // 显式空目录的徽标为 0（计数口径仍只数网址）
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目/文档"] .folder-node-badge')).toHaveText('0')
  })

  test('新建目录输入非法路径本地拦截，不调 RPC', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="create-folder"]').click()
    const dialog = page.locator('.el-dialog:visible').filter({ hasText: '新建目录' })
    await dialog.locator('[data-field="create-folder-path"]').fill('dev/a_b')
    await dialog.locator('[data-action="create-folder-confirm"]').click()
    await expect(page.locator('.el-message').filter({ hasText: '目录名不能包含' })).toBeVisible()
    expect(await getWailsCalls(page, 'CreateWebLinkFolder')).toHaveLength(0)
  })
})

// D3：删除守卫的前端即时判定与 ElMessageBox.confirm 二次确认。
// EP 2.14 起 confirm 实例关闭后驻留 DOM，用 :visible + .first() 形态
// （docs/spec/confirm-dialog.md），禁裸 .el-message-box 严格模式定位。
test.describe('网页地址缓存：删除目录守卫与二次确认', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinks: [LINK, LINK_SIBLING],
      ListWebLinkFolders: {
        __rules__: [{ after: 'DeleteWebLinkFolder', value: [] }],
        __default__: ['dev/docs', FOLDER_PATH]
      },
      CreateWebLinkFolder: ['dev/docs', FOLDER_PATH],
      DeleteWebLinkFolder: []
    }
  })

  test('目录树下有网址时本地拒绝，不弹确认、不调 RPC', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-folder-path="dev/docs"]').click()
    await page.locator('.web-link-panel [data-action="delete-folder"]').click()
    await expect(page.locator('.el-message').filter({ hasText: '仍有网址' })).toBeVisible()
    expect(await getWailsCalls(page, 'DeleteWebLinkFolder')).toHaveLength(0)
    expect(await page.locator('.el-message-box:visible').count()).toBe(0)
  })

  test('虚拟根与非显式目录本地拒绝', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="delete-folder"]').click()
    await expect(page.locator('.el-message').filter({ hasText: '虚拟根目录不可删除' })).toBeVisible()
    await page.locator('.web-link-panel [data-folder-path="devil"]').click()
    await page.locator('.web-link-panel [data-action="delete-folder"]').click()
    await expect(page.locator('.el-message').filter({ hasText: '只能删除通过' })).toBeVisible()
    expect(await getWailsCalls(page, 'DeleteWebLinkFolder')).toHaveLength(0)
  })

  test('删除显式空目录：二次确认后 DeleteWebLinkFolder，确认后目录移除', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-folder-path="工作/项目/文档"]').click()
    await page.locator('.web-link-panel [data-action="delete-folder"]').click()
    const box = page.locator('.el-message-box:visible').first()
    await expect(box).toContainText('删除空目录')
    await box.locator('.el-message-box__btns .el-button--primary').click()
    await expect.poll(async () => (await getWailsCalls(page, 'DeleteWebLinkFolder')).length).toBe(1)
    expect((await getWailsCalls(page, 'DeleteWebLinkFolder'))[0].args).toEqual([FOLDER_PATH])
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目/文档"]')).toHaveCount(0)
  })
})

// D5/D7：el-autocomplete 输入即 v-model，5 个应用内 el-dialog 在 @opened 后聚焦。
const IMPORT_BACKUP_TEXT = '{"schemaVersion":1,"links":[],"folders":[]}'

test.describe('网页地址缓存：目录路径控件与弹窗聚焦', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinkFolders: [FOLDER_PATH],
      OpenFileDialog: 'D:\\backup\\web_links.json',
      ReadFileBytes: { base64: Buffer.from(IMPORT_BACKUP_TEXT).toString('base64'), error: '', tooLarge: false },
      ImportWebLinksJSON: { added: 1, skipped: [], failed: [] }
    }
  })

  test('新增弹窗聚焦标题；手输多级中文路径保存成功且不写显式清单', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="create"]').click()
    const dialog = page.locator('.el-dialog:visible').filter({ hasText: '新增网址' })
    await expect(dialog.locator('[data-field="title"]')).toBeFocused()
    await dialog.locator('[data-field="url"]').fill(LINK.url)
    // EP el-autocomplete 把 data-field 透给内层 input（e2e-testing.md §5.4）
    await dialog.locator('[data-field="path"]').fill(FOLDER_PATH)
    await dialog.locator('[data-action="save"]').click()
    await expect(dialog).toBeHidden()
    await expect.poll(async () => (await getWailsCalls(page, 'AddWebLink')).length).toBe(1)
    expect((await getWailsCalls(page, 'AddWebLink'))[0].args[0].path).toBe(FOLDER_PATH)
    expect(await getWailsCalls(page, 'CreateWebLinkFolder')).toHaveLength(0)
  })

  test('目录候选来自合并后目录树，点选建议项回填路径', async ({ page }) => {
    await openWebLinkPanel(page)
    await page.locator('.web-link-panel [data-action="create"]').click()
    const dialog = page.locator('.el-dialog:visible').filter({ hasText: '新增网址' })
    // 先等 @opened 自动聚焦落定，否则 focus-trap 的初始聚焦会在 fill 之后夺回焦点，
    // autocomplete 随 blur 关闭候选下拉（E2E 与动画时点竞速，非产品缺陷）。
    await expect(dialog.locator('[data-field="title"]')).toBeFocused()
    const pathInput = dialog.locator('[data-field="path"]')
    await pathInput.fill('工作')
    // 定位加 :visible 避开 EP 2.14 persistent popper 关闭后驻留 DOM 的隐藏实例。
    const option = page.locator('.el-autocomplete__popper:visible [role="option"]').filter({ hasText: FOLDER_PATH }).first()
    await expect(option).toBeVisible()
    await option.click()
    await expect(pathInput).toHaveValue(FOLDER_PATH)
    await dialog.locator('[data-field="url"]').fill(LINK.url)
    await dialog.locator('[data-action="save"]').click()
    await expect.poll(async () => (await getWailsCalls(page, 'AddWebLink')).length).toBe(1)
    expect((await getWailsCalls(page, 'AddWebLink'))[0].args[0].path).toBe(FOLDER_PATH)
  })

  test('批量导入 / 改键 / 新建目录聚焦输入框，结果弹窗聚焦「关闭」按钮', async ({ page }) => {
    await openWebLinkPanel(page)

    await page.locator('.web-link-panel [data-action="import"]').click()
    const importDialog = page.locator('.el-dialog:visible').filter({ hasText: '从剪贴板批量导入' })
    await expect(importDialog.locator('[data-field="import-text"]')).toBeFocused()
    await importDialog.locator('[data-action="import-close"]').click()
    await expect(importDialog).toBeHidden()

    await page.locator('.web-link-panel [data-action="move-folder"]').click()
    const moveDialog = page.locator('.el-dialog:visible').filter({ hasText: '目录重命名 / 移动' })
    await expect(moveDialog.locator('[data-field="move-old"]')).toBeFocused()
    await moveDialog.locator('[data-action="move-close"]').click()
    await expect(moveDialog).toBeHidden()

    await page.locator('.web-link-panel [data-action="create-folder"]').click()
    const createDialog = page.locator('.el-dialog:visible').filter({ hasText: '新建目录' })
    await expect(createDialog.locator('[data-field="create-folder-path"]')).toBeFocused()
    await createDialog.locator('[data-action="create-folder-cancel"]').click()
    await expect(createDialog).toBeHidden()

    await page.locator('.web-link-panel [data-action="import-json"]').click()
    const resultDialog = page.locator('.el-dialog:visible').filter({ hasText: 'JSON 导入结果' })
    await expect(resultDialog).toBeVisible()
    await expect(resultDialog.locator('[data-action="file-result-close"]')).toBeFocused()
    expect((await getWailsCalls(page, 'ImportWebLinksJSON'))[0].args).toEqual([IMPORT_BACKUP_TEXT])
  })
})

// D8：纯显式空目录改键（网址与清单命中其一即可）与删除目录级联移除显式子目录。
// ListWebLinks 置空，目录树只由 ListWebLinkFolders 清单派生；ListWebLinkFolders
// 用 __rules__ 表达「改键后清单前缀改写」。确认弹窗按 docs/spec/confirm-dialog.md
// 用 :visible + .first()，禁 waitForTimeout，全部以 data-* 语义锚定位。
const EMPTY_FOLDER_TREE = ['工作/项目/文档']
const REWRITTEN_FOLDER_TREE = ['新项目/项目/文档']

test.describe('网页地址缓存：空目录改键（D8 第 1 项）', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinks: [],
      ListFavoriteWebLinks: [],
      ListWebLinkFolders: {
        __rules__: [{ after: 'MoveWebLinkFolder', value: REWRITTEN_FOLDER_TREE }],
        __default__: EMPTY_FOLDER_TREE
      },
      MoveWebLinkFolder: { moved: 0, skipped: [] }
    }
  })

  test('选中纯显式空目录后改键：MoveWebLinkFolder 带原/新前缀，结果面板显示 0 条', async ({ page }) => {
    await openWebLinkPanel(page)
    await expect(page.locator('.web-link-panel [data-folder-path="工作"]')).toBeVisible()
    await page.locator('.web-link-panel [data-folder-path="工作"]').click()
    await page.locator('.web-link-panel [data-action="move-folder"]').click()
    const dialog = page.locator('.el-dialog:visible').filter({ hasText: '目录重命名 / 移动' })
    await expect(dialog.locator('[data-field="move-old"]')).toBeFocused()
    await expect(dialog.locator('[data-field="move-old"]')).toHaveValue('工作')
    await dialog.locator('[data-field="move-new"]').fill('新项目')
    await dialog.locator('[data-action="move-confirm"]').click()

    await expect.poll(async () => (await getWailsCalls(page, 'MoveWebLinkFolder')).length).toBe(1)
    expect((await getWailsCalls(page, 'MoveWebLinkFolder'))[0].args).toEqual(['工作', '新项目'])
    await expect(dialog.locator('[data-result="moved"]')).toContainText('0')
    // 改键后经 reloadAndRebuildFolders 重拉清单：新前缀层级可见、旧前缀消失
    await expect(page.locator('.web-link-panel [data-folder-path="新项目"]')).toBeVisible()
    await expect(page.locator('.web-link-panel [data-folder-path="新项目/项目/文档"]')).toBeVisible()
    await expect(page.locator('.web-link-panel [data-folder-path="工作"]')).toHaveCount(0)
  })
})

test.describe('网页地址缓存：级联删除显式子目录（D8 第 2 项）', () => {
  test.use({
    wailsOverrides: {
      ...BASE_OVERRIDES,
      ListWebLinks: [],
      ListFavoriteWebLinks: [],
      ListWebLinkFolders: ['工作', '工作/项目', '工作/项目/文档', '归档'],
      DeleteWebLinkFolder: ['归档']
    }
  })

  test('确认文案明示 2 个显式子目录，删除后父与子层级一并消失、无关目录保留', async ({ page }) => {
    await openWebLinkPanel(page)
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目/文档"]')).toBeVisible()
    await page.locator('.web-link-panel [data-folder-path="工作"]').click()
    await page.locator('.web-link-panel [data-action="delete-folder"]').click()

    const box = page.locator('.el-message-box:visible').first()
    await expect(box).toContainText('将一并删除 2 个显式子目录')
    await box.locator('.el-message-box__btns .el-button--primary').click()

    await expect.poll(async () => (await getWailsCalls(page, 'DeleteWebLinkFolder')).length).toBe(1)
    expect((await getWailsCalls(page, 'DeleteWebLinkFolder'))[0].args).toEqual(['工作'])
    // 删除成功后 RPC 已返回完整清单，前端直接采用（不再重复 load）：父与全部
    // 显式子层级消失，无关目录保留，成功提示与 4 → 1 的实际删除数一致。
    await expect(page.locator('.web-link-panel [data-folder-path="工作"]')).toHaveCount(0)
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目"]')).toHaveCount(0)
    await expect(page.locator('.web-link-panel [data-folder-path="工作/项目/文档"]')).toHaveCount(0)
    await expect(page.locator('.web-link-panel [data-folder-path="归档"]')).toBeVisible()
    await expect(page.locator('.el-message').filter({ hasText: '已删除 3 个显式目录' })).toBeVisible()
  })
})
