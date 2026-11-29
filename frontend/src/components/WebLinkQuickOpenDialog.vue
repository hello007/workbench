<template>
  <el-dialog
    v-model="visible"
    :show-close="false"
    :close-on-click-modal="true"
    :close-on-press-escape="true"
    width="min(720px, 70vw)"
    top="15vh"
    class="web-link-quick-open-dialog"
    @close="onClose"
  >
    <template #header>
      <el-input
        ref="searchInputRef"
        v-model="keyword"
        placeholder="搜索标题 / 网址 / 标签 / 路径 / 备注"
        size="large"
        clearable
        data-field="quick-open-keyword"
        @keydown.down.prevent="moveDown"
        @keydown.up.prevent="moveUp"
        @keydown.enter.prevent="selectCurrent"
        @keydown.esc.prevent="onClose"
      >
        <template #prefix>
          <el-icon><Search /></el-icon>
        </template>
      </el-input>
    </template>

    <div class="quick-open-content">
      <div v-if="loading" class="quick-open-empty">正在加载网址…</div>
      <div v-else-if="!filteredLinks.length" class="quick-open-empty">
        <template v-if="keyword.trim()">没有匹配「{{ keyword.trim() }}」的网址</template>
        <template v-else>暂无网址，请先在「个人数据」面板中新增</template>
      </div>
      <div
        v-for="(link, index) in filteredLinks"
        :key="link.id"
        class="quick-open-item"
        :class="{ 'quick-open-item--active': index === selectedIndex }"
        data-action="quick-open-item"
        :data-web-link-id="link.id"
        @click="selectItem(link)"
        @mouseenter="selectedIndex = index"
      >
        <div class="quick-open-item-title">{{ link.title || link.url }}</div>
        <div class="quick-open-item-url">{{ link.url }}</div>
        <div class="quick-open-item-meta">
          <span v-if="link.path" class="quick-open-item-path">{{ link.path }}</span>
          <span v-for="tag in link.tags || []" :key="tag" class="quick-open-item-tag">{{ tag }}</span>
          <span v-if="link.archived" class="quick-open-item-flag">已归档</span>
        </div>
      </div>
    </div>
  </el-dialog>
</template>

<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { Search } from '@element-plus/icons-vue'
import { ListWebLinks, RecordWebLinkOpen } from '../../wailsjs/go/main/App'
import { useUiStore } from '../store'
import { filterWebLinks, openWebLink } from '../utils/webLink'
import { handleError } from '../utils/error'

// Ctrl+Alt+W 速开弹窗（PR5）：与 CommandPalette 同构的轻量检索弹窗，只消费网址数据面。
// 决策 12 全量开放：本组件不感知通道、不隐藏入口、不调用任何仅桌面方法；桌面与浏览器
// 访问模式的查询与打开链路完全一致。外链只经 openWebLink 唯一出口（docs/spec/url-opening.md）。
const uiStore = useUiStore()

// 可见态消费 uiStore 标志位（PR2 快捷键分支置位），computed get/set 照 CommandPalette.vue:241
const visible = computed({
  get: () => uiStore.webLinkQuickOpenVisible,
  set: (val) => { uiStore.webLinkQuickOpenVisible = val }
})

const searchInputRef = ref(null)
const keyword = ref('')
const links = ref([])
const loading = ref(false)
const selectedIndex = ref(0)

// 打开时一次拉全量（含归档）；status='all' + folderPath='' 与列表默认档一致，
// 不额外排除归档、不造「常用」第二口径（PRD 第 18 节裁决 1）。关键词五字段覆盖由
// filterWebLinks 单点保证，输入即同步 computed 过滤，无防抖、无 searchTimer。
const filteredLinks = computed(() => filterWebLinks(links.value, {
  keyword: keyword.value,
  status: 'all',
  folderPath: ''
}))

// 代次守卫：每次加载取一个单调递增序号，快速开/关/重开时旧响应不得覆盖新状态。
// 关闭时递增代次使在途请求立即失效（PRD 第 18 节裁决 2/3）。
let loadSeq = 0

const load = async () => {
  const seq = ++loadSeq
  loading.value = true
  try {
    const list = await ListWebLinks()
    if (seq !== loadSeq) return
    links.value = Array.isArray(list) ? list : []
    selectedIndex.value = 0
  } catch (e) {
    if (seq !== loadSeq) return
    handleError('加载网址失败：', e)
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function reset() {
  loadSeq += 1
  keyword.value = ''
  selectedIndex.value = 0
  links.value = []
  loading.value = false
}

// 打开后 nextTick 聚焦输入框（照 CommandPalette.vue:453-465）；加载期间被关闭则不抢焦点。
watch(visible, async (val) => {
  if (!val) {
    reset()
    return
  }
  await load()
  await nextTick()
  if (visible.value) searchInputRef.value?.focus?.()
})

// 输入后选中项归零，避免沿用旧结果列表的下标打开错误条目。
watch(keyword, () => { selectedIndex.value = 0 })

function moveDown() {
  if (!filteredLinks.value.length) return
  selectedIndex.value = Math.min(selectedIndex.value + 1, filteredLinks.value.length - 1)
}

function moveUp() {
  selectedIndex.value = Math.max(selectedIndex.value - 1, 0)
}

function selectCurrent() {
  const link = filteredLinks.value[selectedIndex.value]
  if (link) selectItem(link)
}

// 打开链路（PRD 第 18 节裁决 4，与列表侧「先记录再打开」不同）：
// 先消费 openWebLink 返回值；协议守卫拒绝时提示、不记录、不关闭弹窗；放行后才记录访问并关闭。
// 禁在出口前另写一份协议正则——守卫只在 openWebLink 单点内。
async function selectItem(link) {
  if (!openWebLink(link.url)) {
    ElMessage.warning('该网址不是 http(s) 链接，已阻止打开，请检查网址记录')
    return
  }
  try {
    await RecordWebLinkOpen(link.id)
  } catch (e) {
    handleError('记录打开失败：', e)
  }
  visible.value = false
}

function onClose() {
  visible.value = false
}
</script>

<style scoped>
.web-link-quick-open-dialog :deep(.el-dialog__header) {
  padding: 15px 20px 10px;
  margin-right: 0;
}

.web-link-quick-open-dialog :deep(.el-dialog__body) {
  padding: 0 0 15px 0;
}

.quick-open-content {
  min-height: 60px;
  max-height: min(480px, 60vh);
  overflow-y: auto;
}

.quick-open-content::-webkit-scrollbar {
  width: 6px;
}

.quick-open-content::-webkit-scrollbar-track {
  background: transparent;
}

.quick-open-content::-webkit-scrollbar-thumb {
  background: var(--text-placeholder, #c0c4cc);
  border-radius: 3px;
}

.quick-open-content::-webkit-scrollbar-thumb:hover {
  background: var(--text-tertiary, #909399);
}

.quick-open-empty {
  padding: 20px;
  text-align: center;
  color: var(--text-tertiary, #909399);
}

.quick-open-item {
  padding: 10px 20px;
  cursor: pointer;
  transition: background 0.15s;
}

.quick-open-item:hover,
.quick-open-item--active {
  background: var(--bg-tertiary, #f5f7fa);
}

.quick-open-item-title {
  font-size: 14px;
  color: var(--text-primary, #303133);
  margin-bottom: 2px;
}

.quick-open-item-url,
.quick-open-item-meta {
  font-size: 12px;
  color: var(--text-tertiary, #909399);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.quick-open-item-meta {
  display: flex;
  gap: 8px;
  margin-top: 2px;
}

.quick-open-item-tag {
  color: var(--text-placeholder, #c0c4cc);
}

.quick-open-item-flag {
  color: var(--warning-color, #e6a23c);
}
</style>
