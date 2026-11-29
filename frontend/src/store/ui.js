import { ref } from 'vue'
import { acceptHMRUpdate, defineStore } from 'pinia'

/**
 * UI 临时态 store
 *
 * 收敛原 Home.vue 本地 ref：activePanel + 终端3(terminalVisible/Height/Dir)
 * + 弹窗 visible×7(settingsVisible/updateDialogVisible/commandPaletteVisible/
 *   repoFilterVisible/webLinkQuickOpenVisible + contentSearchInit +
 *   repoFilterInitialDirId) + appVersion。
 * 批次4 实现：纯 UI 态剥离 Home.vue，子组件直读直写 store，消除 visible/activePanel prop 透传。
 * 数据态（directories/selectedDirectoryId/selectedNode 等）仍留 Home.vue，批次5/6 处理。
 */
export const useUiStore = defineStore('ui', () => {
  // 活动栏当前面板：面板 id 以 store/sidebarPanels.js 的 SIDEBAR_PANELS 为准
  const activePanel = ref('directory')

  // 终端3：可见性 / 高度 / 跟随目录
  const terminalVisible = ref(false)
  const terminalHeight = ref(200)
  const terminalDir = ref('')

  // 终端整窗全屏态（PR4/D5）：true 时 TerminalPanel 根元素 fixed 覆盖整窗
  // （含 ActivityBar/FileTree）。与 terminalVisible 独立维度，但全屏必然可见
  // （切换入口在终端面板工具栏）；快照链路经 useSessionState 双向流转，
  // 恢复侧仅接受 visible=true 时的 fullscreen=true（防御非法组合）。
  const terminalFullscreen = ref(false)

  // 终端 tab 快照镜像（崩溃恢复用）：TerminalPanel 持有的 tab 列表（workDir/shellType）
  // 与活动下标的只读投影，供 useSessionState 构建/恢复 data/session.json 的终端快照。
  // 仅承载可恢复配置，不含 isExited 等运行时状态；tab 状态真源仍在 TerminalPanel 的
  // useTerminalTabs，本镜像由其同步写入，恢复时由 useSessionState 写回、TerminalPanel 消费。
  const terminalTabsSnapshot = ref([])
  const terminalActiveIndex = ref(0)

  // 终端命令送入通道（AI 对话 × 终端联动一期）：AiChatPanel 代码块「在终端执行」
  // 按钮写入，TerminalPanel watch seq 消费。一次性信箱语义——消费即清空（置 null），
  // 不持久化、不入会话消息记录。seq 单调递增作 watch 依赖：同命令两次点击
  // （对象内容相同）靠 seq 变化保证不被 watch 的依赖比较去重丢失。
  const terminalPendingCmd = ref(null) // { dir: 'D:/xxx', cmd: 'git status', seq: 1 }
  let terminalCmdSeq = 0

  /**
   * 写入待送入终端的命令（AiChatPanel「在终端执行」唯一写入入口）
   * @param {string} dir 目标终端工作目录（会话 cwd）
   * @param {string} cmd 命令原文（原样写入 PTY 输入行，不带换行不自动回车）
   */
  function pushTerminalPendingCmd(dir, cmd) {
    terminalCmdSeq += 1
    terminalPendingCmd.value = { dir, cmd, seq: terminalCmdSeq }
  }

  // 文件行归属预览请求信箱（提交历史/文件 diff 追溯联动）：CommitHistory 与
  // FileDiffDialog 的「行归属」右键命令写入，Home watch seq 消费（切选中节点到目标
  // 文件 + 打开预览 + 自动开启行归属标注）。一次性信箱语义——消费即清空（置 null），
  // 不持久化。seq 单调递增：同文件两次点击靠 seq 变化保证不被 watch 依赖比较去重丢失。
  const traceBlameRequest = ref(null) // { absPath: 'D:/xxx/repo/file.go', seq: 1 }
  let traceBlameSeq = 0

  /**
   * 写入待预览并开启行归属的文件请求（唯一写入入口 useTraceBlame composable）
   * @param {string} absPath 文件绝对路径（仓库根 + 仓库相对路径已拼接）
   */
  function pushTraceBlameRequest(absPath) {
    traceBlameSeq += 1
    traceBlameRequest.value = { absPath, seq: traceBlameSeq }
  }

  // 待填入 AI 输入框的文本信箱：写入方为 TempTodoPanel「转提示词」与
  // AiFunctionPanel「转到 AI 对话运行」，AiChatPanel watch seq 消费并追加到输入框。
  // 一次性信箱语义——消费即清空，不持久化。seq 由本 store 单点递增：同一文本
  // 连续两次写入靠 seq 变化保证不被 watch 依赖比较去重丢失。
  const todoPromptRequest = ref(null) // { text: '待填入 AI 输入框的文本', seq: 1 }
  let todoPromptSeq = 0

  /**
   * 写入待填入 AI 输入框的文本（两处写入方共用，seq 由本 store 单点递增）
   * @param {string} text 待填入 AI 输入框的文本（空白内容忽略）
   */
  function pushTodoPrompt(text) {
    const value = String(text ?? '')
    if (!value.trim()) return
    todoPromptSeq += 1
    todoPromptRequest.value = { text: value, seq: todoPromptSeq }
  }

  // 概览面板下钻信箱（个人看板 T1）：OverviewView 卡片点击写入 target + payload，
  // Home 切好面板后由目标面板 watch seq 消费（M3 → TempTodoPanel 定位最老条目；
  // M4/M5 → AiFunctionPanel 打开历史抽屉并设时间窗）。一次性信箱语义——消费即
  // 清空，不持久化。seq 单调递增：同一卡片连续两次点击靠 seq 变化保证不被 watch
  // 的依赖比较去重丢失。
  const overviewDrillRequest = ref(null) // { target: 'todo'|'ai', payload: {...}, seq: 1 }
  let overviewDrillSeq = 0

  /**
   * 写入概览卡片下钻请求（唯一写入入口 OverviewView）
   * @param {'todo'|'ai'} target 目标面板
   * @param {object} payload 目标面板消费的载荷（todoId/range 等）
   */
  function pushOverviewDrillRequest(target, payload = {}) {
    overviewDrillSeq += 1
    overviewDrillRequest.value = { target, payload, seq: overviewDrillSeq }
  }

  // 概览面板进入来源信箱（个人看板 T4 Go/No-Go 门槛取证）：三个显式入口
  // （点击图标 click / 自定义快捷键 shortcut / Alt+数字 alt）写入，
  // OverviewView watch 命中 overview 时读取并消费即清空。一次性信箱语义——
  // 不持久化、不入会话快照；会话恢复写回、切档、手刷、TTL 命中均不写源，
  // 故不落盘（G1 只数「主动打开」）。
  const overviewEntrySource = ref('')

  /**
   * 写入概览面板进入来源（三个显式入口唯一写入口）
   * @param {'click'|'shortcut'|'alt'} source 主动打开来源
   */
  function setOverviewEntrySource(source) {
    overviewEntrySource.value = source
  }

  // 待办数据变更通知（临时待办二期）：跨组件新增入口（AI 回复 / 代码预览右键
  // 「存为待办」）落条后递增，TempTodoPanel watch 该值重拉列表。面板自身增删改
  // 仍走本地 load()，不经此通知。
  const tempTodoChangeSeq = ref(0)

  /** 通知待办面板数据已变更（跨组件写入入口调用），面板 watch 后重拉 */
  function notifyTempTodoChanged() {
    tempTodoChangeSeq.value += 1
  }

  // 弹窗 visible×7：设置 / 更新提示 / 命令面板 / 仓库筛选 / 网址速开
  // + 内容搜索初始串 + 仓库筛选初始目录 id
  const settingsVisible = ref(false)
  const updateDialogVisible = ref(false)
  const updateInfo = ref({})
  const commandPaletteVisible = ref(false)
  const contentSearchInit = ref('')
  const repoFilterVisible = ref(false)
  // 仓库筛选器打开时初始锁定的工作目录 id（由 DirectoryTree 右键"仓库筛选器"触发，
  // 优先于 currentDirId）。每次打开后由 RepoFilterDialog 内 watch 消费，无需在此重置。
  const repoFilterInitialDirId = ref('')

  // 网址速开弹窗可见态（PR2 只留快捷键置位入口，PR5 实现弹窗本体与外链出口）。
  // 与 commandPaletteVisible 同款：Ctrl+Alt+W 重复按幂等置 true，关闭由弹窗
  // v-model 复位；不入会话快照（弹窗态不跨重启恢复）。
  const webLinkQuickOpenVisible = ref(false)

  // 「个人数据」容器内部签页（PR3 前置裁决 1）：纯内存态，不入会话快照，
  // 重启回默认「网页地址缓存」签页。不引入非法 activePanel，也不改
  // model/session.go / app_session.go / models.ts 跨层契约。
  const personalDataTab = ref('web-links')

  // 应用版本号（DirectoryTree :version 与 SettingsPanel "关于" 区均消费）
  const appVersion = ref('')

  /**
   * 切换终端可见性
   * 收起时同步还原全屏态（维护「fullscreen ⇒ visible」不变式）：全屏态下快捷键
   * toggleTerminal 若只切 visible，会留下 fullscreen=true/visible=false 非法组合
   * （fixed 层被 v-show 隐藏但快照仍记全屏，再展开时意外直达全屏态）。
   */
  function toggleTerminal() {
    if (terminalVisible.value) {
      terminalFullscreen.value = false
    }
    terminalVisible.value = !terminalVisible.value
  }

  /**
   * 切换终端整窗全屏态（工具栏最大化/还原按钮共用入口）
   * 全屏必然可见：面板隐藏时进入全屏先展开面板（防御非法组合）。
   */
  function toggleTerminalFullscreen() {
    if (!terminalVisible.value) {
      terminalVisible.value = true
    }
    terminalFullscreen.value = !terminalFullscreen.value
  }

  /**
   * 统一打开仓库筛选器入口：
   *   - 携带 dirId（DirectoryTree 右键触发）-> 锁定到右键所选项
   *   - 无 dirId（FileTreePanel 空白右键 / 工具栏按钮）-> 回退当前选中目录（由 RepoFilterDialog 取 currentDirId）
   * 关键：无 dirId 入口必须显式重置 initialDirId 为空，避免残留上次右键锁定的目录。
   */
  function openRepoFilter(dirId = '') {
    repoFilterInitialDirId.value = dirId || ''
    repoFilterVisible.value = true
  }

  return {
    activePanel,
    terminalVisible,
    terminalHeight,
    terminalDir,
    terminalFullscreen,
    terminalTabsSnapshot,
    terminalActiveIndex,
    terminalPendingCmd,
    pushTerminalPendingCmd,
    traceBlameRequest,
    pushTraceBlameRequest,
    overviewDrillRequest,
    pushOverviewDrillRequest,
    overviewEntrySource,
    setOverviewEntrySource,
    todoPromptRequest,
    pushTodoPrompt,
    tempTodoChangeSeq,
    notifyTempTodoChanged,
    settingsVisible,
    updateDialogVisible,
    updateInfo,
    commandPaletteVisible,
    contentSearchInit,
    repoFilterVisible,
    repoFilterInitialDirId,
    webLinkQuickOpenVisible,
    personalDataTab,
    appVersion,
    toggleTerminal,
    toggleTerminalFullscreen,
    openRepoFilter
  }
})

if (import.meta.hot) {
  import.meta.hot.accept(acceptHMRUpdate(useUiStore, import.meta.hot))
}
