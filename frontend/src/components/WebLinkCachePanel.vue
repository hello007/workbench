<template>
  <div class="web-link-panel">
    <!-- 顶部标题栏：风格对齐 PromptLibraryPanel / TempTodoPanel 的 .panel-header -->
    <div class="panel-header">
      <div class="panel-heading">
        <span class="panel-title">
          <el-icon :size="18" class="panel-title-icon"><Link /></el-icon>
          网页地址缓存
        </span>
        <span class="panel-subtitle">
          共 {{ links.length }} 条<template v-if="filteredLinks.length !== links.length">，当前显示 {{ filteredLinks.length }} 条</template>
        </span>
      </div>
      <div class="panel-actions">
        <el-input
          v-model="keyword"
          size="small"
          clearable
          placeholder="搜索标题 / 网址 / 标签 / 路径 / 备注"
          class="web-link-search"
          data-field="search"
        />
        <el-button size="small" data-action="import" @click="startImport">
          <el-icon class="btn-icon"><Upload /></el-icon>
          批量导入
        </el-button>
        <el-button size="small" :loading="fileBusy" data-action="export-json" @click="exportJson">导出 JSON</el-button>
        <el-button size="small" :loading="fileBusy" data-action="import-json" @click="importJson">导入 JSON</el-button>
        <el-button type="primary" size="small" data-action="create" @click="startCreate">
          <el-icon class="btn-icon"><Plus /></el-icon>
          新增
        </el-button>
      </div>
    </div>

    <!-- 常用网址区（顶部，PR3 前置裁决 3）：数据与列表同源，固定置顶 + 8 条补足
         由后端 ListFavoriteWebLinks 单点提供，前端只渲染不自行排序。 -->
    <div class="favorite-section">
      <div class="section-heading">
        <span class="section-title">常用网址</span>
        <span class="section-hint">固定置顶，其余按打开次数补足</span>
      </div>
      <div v-if="!favorites.length" class="favorite-empty">暂无常用网址，固定网址或打开几次后会自动出现在这里</div>
      <div v-else class="favorite-list">
        <button
          v-for="link in favorites"
          :key="link.id"
          type="button"
          class="favorite-item"
          :data-favorite-id="link.id"
          data-action="favorite-open"
          :title="link.url"
          @click="openLink(link)"
        >
          <span class="favorite-title">{{ link.title || link.url }}</span>
          <span class="favorite-meta">{{ link.openCount }} 次</span>
        </button>
      </div>
    </div>

    <div class="web-link-body">
      <!-- 左侧虚拟目录树：由 ListWebLinks 返回的 Path 集合经 buildWebLinkFolderTree
           派生，固定虚拟根「全部网址」path=''（裁决 4）。本轮支持浏览/选中/筛选
           与工具栏「改键」入口（PR4），不做目录删除 / 拖拽排序 / 预建空目录。 -->
      <aside class="folder-sidebar">
        <div class="folder-sidebar-head">
          <span class="folder-sidebar-title">目录</span>
          <div class="folder-sidebar-actions">
            <button type="button" data-action="expand-all" @click="expandAllFolders">全部展开</button>
            <button type="button" data-action="collapse-all" @click="collapseAllFolders">全部收起</button>
            <button type="button" data-action="move-folder" @click="openMoveFolder">改键</button>
          </div>
        </div>
        <div class="folder-tree-scroll">
          <el-tree
            ref="treeRef"
            :data="treeData"
            node-key="path"
            :props="treeProps"
            :expand-on-click-node="false"
            :default-expanded-keys="expandedKeys"
            :current-node-key="selectedFolder"
            highlight-current
            @node-click="onNodeClick"
            @node-expand="onNodeExpand"
            @node-collapse="onNodeCollapse"
          >
            <template #default="scope">
              <!-- scope 守卫：未注册/未桩 el-tree 的测试环境插槽以无参形态渲染，
                   直接解构 { data } 会炸渲染链（对齐 FolderTree.vue 先例） -->
              <span
                v-if="scope && scope.data"
                class="folder-node"
                :class="{ 'is-root': scope.data.path === '' }"
                :data-folder-path="scope.data.path"
              >
                <span class="folder-node-name" :title="scope.data.path === '' ? '全部网址' : scope.data.path">{{ scope.data.name }}</span>
                <span class="folder-node-badge">{{ badgeOf(scope.data) }}</span>
              </span>
            </template>
          </el-tree>
          <div v-if="!folderNodes.length" class="folder-tree-hint">暂无目录，新增网址时填写目录路径即可分组</div>
        </div>
      </aside>

      <!-- 右侧列表 -->
      <div class="link-main">
        <div class="status-filter">
          <button
            v-for="item in statusOptions"
            :key="item.id"
            type="button"
            class="status-tab"
            :class="{ 'is-active': statusFilter === item.id }"
            :data-status="item.id"
            :data-action="`status-${item.id}`"
            @click="statusFilter = item.id"
          >{{ item.label }}</button>
        </div>

        <div v-if="loading" class="link-empty">正在加载网址…</div>
        <div v-else-if="!filteredLinks.length" class="link-empty">
          <template v-if="keyword.trim()">没有匹配「{{ keyword.trim() }}」的网址</template>
          <template v-else-if="statusFilter === 'archived'">暂无归档网址</template>
          <template v-else-if="statusFilter === 'unread'">暂无未读网址</template>
          <template v-else>暂无网址，点击右上角「新增」或用「批量导入」粘贴网址清单</template>
        </div>

        <div
          v-for="link in filteredLinks"
          :key="link.id"
          class="link-item"
          :data-web-link-id="link.id"
        >
          <div class="link-head">
            <span class="link-title">{{ link.title || link.url }}</span>
            <span v-if="link.read" class="link-flag">已读</span>
            <span v-if="link.archived" class="link-flag link-flag--archive">已归档</span>
            <span v-if="link.pinned" class="link-flag link-flag--pin">已固定</span>
            <span class="link-open-count">打开 {{ link.openCount || 0 }} 次</span>
          </div>
          <div class="link-url">{{ link.url }}</div>
          <div class="link-meta">
            <span v-if="link.path" class="link-path">{{ link.path }}</span>
            <span v-for="tag in link.tags || []" :key="tag" class="link-tag">{{ tag }}</span>
            <span v-if="link.note" class="link-note">{{ link.note }}</span>
          </div>
          <div class="link-actions">
            <el-button link size="small" data-action="open" @click="openLink(link)">打开</el-button>
            <el-button link size="small" data-action="edit" @click="startEdit(link)">编辑</el-button>
            <el-button link size="small" data-action="read" @click="toggleFlag(link, 'read')">{{ link.read ? '标为未读' : '标为已读' }}</el-button>
            <el-button link size="small" data-action="archive" @click="toggleFlag(link, 'archived')">{{ link.archived ? '取消归档' : '归档' }}</el-button>
            <el-button link size="small" data-action="pin" @click="toggleFlag(link, 'pinned')">{{ link.pinned ? '取消固定' : '固定' }}</el-button>
            <el-button link size="small" class="link-delete-btn" data-action="delete" @click="removeLink(link)">删除</el-button>
          </div>
        </div>
      </div>
    </div>

    <!-- 新增 / 编辑弹窗：URL 非法与重复由后端 E_WEB_LINK_* 错误码经 handleError
         分流，前端只做错误展示、不自行判重（PR1 裁决 4）。Path 写入前经
         normalizeWebLinkPathInput 归一，非法即时提示且不提交。 -->
    <el-dialog
      v-model="editorVisible"
      :title="editingId ? '编辑网址' : '新增网址'"
      width="min(640px, 80vw)"
      append-to-body
      :close-on-click-modal="false"
    >
      <div class="editor-form">
        <label class="form-label" for="web-link-title">标题</label>
        <el-input v-model="draft.title" data-field="title" placeholder="可留空，后端自动使用网址" />
        <label class="form-label" for="web-link-url">网址</label>
        <el-input v-model="draft.url" data-field="url" placeholder="https://example.com/docs" />
        <label class="form-label" for="web-link-path">目录路径</label>
        <el-input v-model="draft.path" data-field="path" placeholder="如 dev/docs，留空表示根目录" />
        <label class="form-label" for="web-link-tags">标签</label>
        <el-input v-model="draft.tags" data-field="tags" placeholder="用逗号分隔，如 文档, 后端" />
        <label class="form-label" for="web-link-note">备注</label>
        <el-input v-model="draft.note" type="textarea" :rows="4" resize="vertical" class="web-link-note" data-field="note" placeholder="补充说明" />
        <div class="form-flags">
          <el-checkbox v-model="draft.read" data-field="read">已读</el-checkbox>
          <el-checkbox v-model="draft.archived" data-field="archived">归档</el-checkbox>
          <el-checkbox v-model="draft.pinned" data-field="pinned">固定</el-checkbox>
        </div>
      </div>
      <template #footer>
        <el-button data-action="cancel" @click="editorVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" data-action="save" @click="saveEditor">保存</el-button>
      </template>
    </el-dialog>

    <!-- 剪贴板批量导入弹窗：格式示例常驻显示（PR1 裁决 3），支持「仅 URL」最简
         形态；失败明细不影响已成功条目（后端一次原子落盘保证）。 -->
    <el-dialog
      v-model="importVisible"
      title="从剪贴板批量导入"
      width="min(720px, 86vw)"
      append-to-body
      :close-on-click-modal="false"
    >
      <div class="import-format" v-pre>每行一条：网址 | 标题 | 标签1,标签2 | 目录路径</div>
      <div class="import-example" v-pre>示例：https://example.com/docs | 接口文档 | #文档,后端 | dev/docs</div>
      <div class="import-hint">也可只填网址（最简形态），标题 / 标签 / 目录可省略；标签可带 # 前缀；空行跳过。重复网址与非 http(s) 输入会分别计入跳过、失败明细。</div>
      <el-input
        v-model="importText"
        type="textarea"
        :rows="10"
        resize="vertical"
        class="web-link-import-text"
        data-field="import-text"
        placeholder="粘贴网址清单，每行一条"
      />
      <div v-if="importResult" class="import-result">
        <div class="import-summary">
          <span data-result="added">新增 {{ importResult.added }} 条</span>
          <span data-result="skipped">跳过重复 {{ importResult.skipped.length }} 条</span>
          <span data-result="failed">失败 {{ importResult.failed.length }} 条</span>
        </div>
        <div v-for="(item, idx) in importResult.skipped" :key="`s-${idx}`" class="import-detail">跳过：{{ item }}</div>
        <div v-for="(item, idx) in importResult.failed" :key="`f-${idx}`" class="import-detail import-detail--failed">失败：{{ item }}</div>
      </div>
      <template #footer>
        <el-button data-action="import-close" @click="importVisible = false">关闭</el-button>
        <el-button type="primary" :loading="importing" data-action="import-confirm" @click="submitImport">导入</el-button>
      </template>
    </el-dialog>

    <!-- 目录重命名 / 移动（PR4，第 13 节裁决 2：改路径单一表单，重命名=改末段、
         移动=改父路径，不拆两个 RPC）。原路径由选中目录自动带入且可编辑；新路径
         留空 = 移到虚拟根。前端防环与路径归一后交后端二次校验。 -->
    <el-dialog
      v-model="moveVisible"
      title="目录重命名 / 移动"
      width="min(560px, 80vw)"
      append-to-body
      :close-on-click-modal="false"
    >
      <div class="editor-form">
        <label class="form-label">原路径</label>
        <el-input v-model="moveDraft.oldPath" data-field="move-old" placeholder="选中目录自动带入，也可手填，如 dev/docs" />
        <label class="form-label">新路径</label>
        <el-input v-model="moveDraft.newPath" data-field="move-new" placeholder="留空表示移到根目录" />
        <div class="import-hint">重命名改末段、移动改父路径；新路径不能等于原路径或位于其子树内；目标已存在时允许合并，同网址保留目标侧原记录并跳过源侧。</div>
        <div v-if="moveResult" class="import-result">
          <div class="import-summary">
            <span data-result="moved">已改键 {{ moveResult.moved }} 条</span>
            <span data-result="skipped">{{ moveResult.skipped.length }} 条因重复被跳过</span>
            <span data-result="total">记录总数 {{ moveResult.beforeTotal }} → {{ moveResult.afterTotal }}</span>
          </div>
          <div v-for="(item, idx) in moveResult.skipped" :key="`m-${idx}`" class="import-detail">跳过：{{ item }}</div>
        </div>
      </div>
      <template #footer>
        <el-button data-action="move-close" @click="moveVisible = false">关闭</el-button>
        <el-button type="primary" :loading="moving" data-action="move-confirm" @click="submitMoveFolder">改键</el-button>
      </template>
    </el-dialog>

    <!-- JSON 导入结果：Added / Skipped / Failed 明细。整批校验失败（E_WEB_LINK_
         IMPORT_INVALID）与文件读取失败由 handleError 分流，不进本弹窗。 -->
    <el-dialog
      v-model="fileResultVisible"
      title="JSON 导入结果"
      width="min(640px, 82vw)"
      append-to-body
      :close-on-click-modal="false"
    >
      <div v-if="fileResult" class="import-result">
        <div class="import-summary">
          <span data-result="file-added">新增 {{ fileResult.added }} 条</span>
          <span data-result="file-skipped">跳过重复 {{ fileResult.skipped.length }} 条</span>
          <span data-result="file-failed">失败 {{ fileResult.failed.length }} 条</span>
        </div>
        <div v-for="(item, idx) in fileResult.skipped" :key="`fs-${idx}`" class="import-detail">跳过：{{ item }}</div>
        <div v-for="(item, idx) in fileResult.failed" :key="`ff-${idx}`" class="import-detail import-detail--failed">失败：{{ item }}</div>
      </div>
      <template #footer>
        <el-button data-action="file-result-close" @click="fileResultVisible = false">关闭</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { Link, Plus, Upload } from '@element-plus/icons-vue'
// 裁决 2：直接 import wailsjs/go/main/App（照 PromptLibraryPanel.vue:166 先例），
// transport/index.js 只做浏览器通道代理安装，并非业务封装层。
import {
  ListWebLinks,
  ListFavoriteWebLinks,
  AddWebLink,
  UpdateWebLink,
  DeleteWebLink,
  RecordWebLinkOpen,
  AddWebLinksFromText,
  MoveWebLinkFolder
} from '../../wailsjs/go/main/App'
import { ErrorCode, handleError } from '../utils/error'
import { exportWebLinks, importWebLinks } from '../utils/webLinkFile'
import {
  openWebLink,
  buildWebLinkFolderTree,
  buildWebLinkFolderCountMap,
  webLinkPathBoundaryMatch,
  filterWebLinks,
  normalizeWebLinkPathInput,
  parseWebLinkTags
} from '../utils/webLink'

const links = ref([])
const favorites = ref([])
const loading = ref(false)
const keyword = ref('')
// 默认「全部」：不隐藏任何记录（新增/归档后条目仍可见）。三档筛选语义由
// filterWebLinks 单点收口：unread = 未读且未归档，archived = 已归档，all = 全量。
const statusFilter = ref('all')
const selectedFolder = ref('')
const statusOptions = [
  { id: 'unread', label: '未读' },
  { id: 'all', label: '全部' },
  { id: 'archived', label: '归档' }
]

const folderNodes = computed(() => buildWebLinkFolderTree(links.value))
const folderCountMap = computed(() => buildWebLinkFolderCountMap(links.value))
const treeData = computed(() => [
  { path: '', name: '全部网址', children: folderNodes.value }
])
const treeProps = { label: 'name', children: 'children' }
const badgeOf = (data) => folderCountMap.value[data?.path ?? ''] || 0

const filteredLinks = computed(() => filterWebLinks(links.value, {
  keyword: keyword.value,
  status: statusFilter.value,
  folderPath: selectedFolder.value
}))

// ---- 展开面（裁决 4 / docs/spec/el-tree-expand-state.md）----
// expandedKeys 经 default-expanded-keys 回放；可达展开面过滤是唯一收口单点，
// 三条写路径（节点展开/全展/全收）统一调用 syncExpandedKeysFromStore。
const treeRef = ref(null)
const expandedKeys = ref([''])
let treeEverLoaded = false
const collectAllPaths = (nodes, acc = []) => {
  for (const node of nodes || []) {
    acc.push(node.path)
    collectAllPaths(node.children, acc)
  }
  return acc
}
watch(folderNodes, (nodes, prev) => {
  if (!nodes || nodes.length === 0) {
    if (prev && prev.length > 0) {
      expandedKeys.value = ['']
      treeEverLoaded = false
    }
    return
  }
  if (!treeEverLoaded) {
    expandedKeys.value = [''].concat(collectAllPaths(nodes))
    treeEverLoaded = true
  }
}, { immediate: true })

const onNodeExpand = (data) => {
  const key = data?.path ?? ''
  if (!expandedKeys.value.includes(key)) {
    expandedKeys.value = expandedKeys.value.concat(key)
  }
}
// node-collapse 事件早于 node.expanded 落值（EP 2.14.5 实测），必须延到下一 tick
// 再采集展开面，否则会把刚收起的节点原样写回、default-expanded-keys 回放翻回展开态。
const onNodeCollapse = () => {
  nextTick(syncExpandedKeysFromStore)
}
// 可达展开面过滤：只收集「根到该节点路径上每个父节点均展开」的 key，收起 X 时
// 其展开中的子孙因祖先链断被一并剔除，回放无 expand 落 X 祖先链。
const syncExpandedKeysFromStore = () => {
  const nodesMap = treeRef.value?.store?.nodesMap
  if (!nodesMap) return
  const keys = []
  const walk = (nodes, ancestorsExpanded) => {
    for (const node of nodes || []) {
      const key = node.path ?? ''
      const expanded = !!nodesMap[key]?.expanded
      if (expanded && ancestorsExpanded) keys.push(key)
      walk(node.children, ancestorsExpanded && expanded)
    }
  }
  const rootExpanded = !!nodesMap['']?.expanded
  if (rootExpanded) keys.push('')
  walk(folderNodes.value, rootExpanded)
  expandedKeys.value = keys
}
// 批量展开/收起经 store.nodesMap 直赋（default-expanded-keys 仅对新建 Node 生效，
// 直赋不触发 node-expand/node-collapse 事件），操作后统一 sync 收口。
const expandAllFolders = () => {
  const nodesMap = treeRef.value?.store?.nodesMap
  if (!nodesMap) return
  Object.keys(nodesMap).forEach((key) => { nodesMap[key].expanded = true })
  syncExpandedKeysFromStore()
}
const collapseAllFolders = () => {
  const nodesMap = treeRef.value?.store?.nodesMap
  if (!nodesMap) return
  Object.keys(nodesMap).forEach((key) => { nodesMap[key].expanded = false })
  syncExpandedKeysFromStore()
}
const onNodeClick = (data) => {
  selectedFolder.value = data?.path ?? ''
  treeRef.value?.setCurrentKey?.(selectedFolder.value)
}

// ---- 数据加载 ----
const load = async () => {
  loading.value = true
  try {
    const [list, fav] = await Promise.all([ListWebLinks(), ListFavoriteWebLinks()])
    links.value = Array.isArray(list) ? list : []
    favorites.value = Array.isArray(fav) ? fav : []
  } catch (e) {
    handleError('加载网址失败：', e)
  } finally {
    loading.value = false
  }
}
onMounted(load)

// ---- 打开：先记录 LastOpenedAt / OpenCount，再经唯一外链出口打开，
// 最后重拉列表与常用网址区刷新计数（brief 3.2）。----
const openLink = async (link) => {
  try {
    await RecordWebLinkOpen(link.id)
  } catch (e) {
    handleError('记录打开失败：', e)
  }
  openWebLink(link.url)
  await load()
}

// ---- 增删改：UpdateWebLink 全量替换可编辑字段，切换标志时须把其余字段
// 一并带回（否则标题/标签/备注会被清空）。draftFromLink 是唯一构造单点。----
const draftFromLink = (link, overrides = {}) => ({
  title: link.title || '',
  url: link.url || '',
  path: link.path || '',
  tags: Array.isArray(link.tags) ? [...link.tags] : [],
  note: link.note || '',
  source: link.source || 'manual',
  read: !!link.read,
  archived: !!link.archived,
  pinned: !!link.pinned,
  ...overrides
})

const toggleFlag = async (link, flag) => {
  try {
    await UpdateWebLink(link.id, draftFromLink(link, { [flag]: !link[flag] }))
    await load()
  } catch (e) {
    handleError('更新网址失败：', e)
    if (e?.code === ErrorCode.WebLinkNotFound) await load()
  }
}

const removeLink = async (link) => {
  try {
    await ElMessageBox.confirm(
      `确定删除网址「${link.title || link.url}」吗？此操作不可撤销。`,
      '删除网址',
      { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' }
    )
  } catch {
    return
  }
  try {
    await DeleteWebLink(link.id)
    await load()
  } catch (e) {
    handleError('删除网址失败：', e)
    if (e?.code === ErrorCode.WebLinkNotFound) await load()
  }
}

// ---- 新增 / 编辑表单 ----
const editorVisible = ref(false)
const editingId = ref('')
const saving = ref(false)
const emptyDraft = () => ({ title: '', url: '', path: '', tags: '', note: '', read: false, archived: false, pinned: false })
const draft = ref(emptyDraft())

const startCreate = () => {
  editingId.value = ''
  draft.value = emptyDraft()
  editorVisible.value = true
}
const startEdit = (link) => {
  editingId.value = link.id
  draft.value = {
    title: link.title || '',
    url: link.url || '',
    path: link.path || '',
    tags: (link.tags || []).join(', '),
    note: link.note || '',
    read: !!link.read,
    archived: !!link.archived,
    pinned: !!link.pinned
  }
  editorVisible.value = true
}

const saveEditor = async () => {
  if (saving.value) return
  if (!draft.value.url.trim()) {
    ElMessage.warning('网址不能为空')
    return
  }
  const normalizedPath = normalizeWebLinkPathInput(draft.value.path)
  if (!normalizedPath.ok) {
    ElMessage.warning(normalizedPath.message)
    return
  }
  const payload = {
    title: draft.value.title,
    url: draft.value.url,
    path: normalizedPath.path,
    tags: parseWebLinkTags(draft.value.tags),
    note: draft.value.note,
    source: 'manual',
    read: !!draft.value.read,
    archived: !!draft.value.archived,
    pinned: !!draft.value.pinned
  }
  saving.value = true
  try {
    if (editingId.value) {
      await UpdateWebLink(editingId.value, payload)
    } else {
      await AddWebLink(payload)
    }
    editorVisible.value = false
    await load()
  } catch (e) {
    // URL 非法 / 重复 / 目录非法均由后端 E_WEB_LINK_* 错误码经 handleError 分流
    handleError('保存网址失败：', e)
    if (e?.code === ErrorCode.WebLinkNotFound) await load()
  } finally {
    saving.value = false
  }
}

// ---- 剪贴板批量导入 ----
const importVisible = ref(false)
const importText = ref('')
const importResult = ref(null)
const importing = ref(false)
const startImport = () => {
  importText.value = ''
  importResult.value = null
  importVisible.value = true
}
const submitImport = async () => {
  if (importing.value) return
  if (!importText.value.trim()) {
    ElMessage.warning('请先粘贴网址清单')
    return
  }
  importing.value = true
  try {
    const result = await AddWebLinksFromText(importText.value)
    importResult.value = {
      added: Number(result?.added) || 0,
      skipped: Array.isArray(result?.skipped) ? result.skipped : [],
      failed: Array.isArray(result?.failed) ? result.failed : []
    }
    // 导入后重拉列表，目录树由 computed 从新 Path 集合重建
    await load()
  } catch (e) {
    handleError('批量导入失败：', e)
  } finally {
    importing.value = false
  }
}

// ---- 目录改键（PR4）与 JSON 导入导出 ----
// 重拉列表 + 重建目录树与展开面共用单点：computed 由新 Path 集合重建目录树，
// 展开面经 store.nodesMap 直赋 + syncExpandedKeysFromStore 收口（裁决 6）；
// 选中目录重置到虚拟根，避免旧路径失效后列表空白；常用网址区随 load 刷新。
const reloadAndRebuildFolders = async () => {
  await load()
  selectedFolder.value = ''
  treeRef.value?.setCurrentKey?.('')
  await nextTick()
  expandAllFolders()
}

const moveVisible = ref(false)
const moveDraft = ref({ oldPath: '', newPath: '' })
const moveResult = ref(null)
const moving = ref(false)
const openMoveFolder = () => {
  moveDraft.value = { oldPath: selectedFolder.value, newPath: '' }
  moveResult.value = null
  moveVisible.value = true
}
const submitMoveFolder = async () => {
  if (moving.value) return
  const oldInput = normalizeWebLinkPathInput(moveDraft.value.oldPath)
  if (!oldInput.ok) { ElMessage.warning(oldInput.message); return }
  const newInput = normalizeWebLinkPathInput(moveDraft.value.newPath)
  if (!newInput.ok) { ElMessage.warning(newInput.message); return }
  if (!oldInput.path) { ElMessage.warning('虚拟根目录不可重命名或移动，请先选择目录'); return }
  // 前端防环：相等或移入自身子树（含大小写混写，与后端 EqualFold 同口径），
  // 后端 rewriteWebLinkPath 另有二次校验；新路径为空串 = 移到根，不拦截。
  if (webLinkPathBoundaryMatch(newInput.path, oldInput.path)) {
    ElMessage.warning('目录不能移入自身子树：新路径不能等于原路径或以其开头')
    return
  }
  const beforeTotal = links.value.length
  moving.value = true
  try {
    const result = await MoveWebLinkFolder(oldInput.path, newInput.path)
    await reloadAndRebuildFolders()
    moveResult.value = {
      moved: Number(result?.moved) || 0,
      skipped: Array.isArray(result?.skipped) ? result.skipped : [],
      beforeTotal,
      afterTotal: links.value.length
    }
  } catch (e) {
    handleError('目录改键失败：', e)
  } finally {
    moving.value = false
  }
}

// 导入导出：文件 IO 走 webLinkFile.js 按通道分流，组件只消费结果与错误。
// 取消（对话框空串 / 文件选择取消）返回 null，静默不弹提示。
const fileBusy = ref(false)
const fileResultVisible = ref(false)
const fileResult = ref(null)
const exportJson = async () => {
  if (fileBusy.value) return
  fileBusy.value = true
  try {
    const result = await exportWebLinks()
    if (result) ElMessage.success('网址备份已导出：' + result.path)
  } catch (e) {
    handleError('导出网址失败：', e)
  } finally {
    fileBusy.value = false
  }
}
const importJson = async () => {
  if (fileBusy.value) return
  fileBusy.value = true
  try {
    const result = await importWebLinks()
    if (!result) return
    fileResult.value = {
      added: Number(result?.added) || 0,
      skipped: Array.isArray(result?.skipped) ? result.skipped : [],
      failed: Array.isArray(result?.failed) ? result.failed : []
    }
    fileResultVisible.value = true
    await reloadAndRebuildFolders()
  } catch (e) {
    // E_WEB_LINK_IMPORT_INVALID 整批校验失败 / 读取文件失败经 handleError 分流
    handleError('导入网址失败：', e)
  } finally {
    fileBusy.value = false
  }
}
</script>

<style scoped>
.web-link-panel {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  background: var(--bg-primary);
  overflow: hidden;
}

.panel-header {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-md);
  padding-block: var(--spacing-md);
  padding-inline: var(--spacing-md);
  border-bottom: 1px solid var(--border-color);
  background: linear-gradient(135deg, var(--bg-secondary) 0%, var(--bg-tertiary) 100%);
}

.panel-heading {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  min-width: 0;
}

.panel-title {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--text-primary);
  white-space: nowrap;
}

.panel-title-icon {
  color: var(--primary-color);
}

.panel-subtitle {
  font-size: 12px;
  color: var(--text-tertiary);
  white-space: nowrap;
}

.panel-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  flex: 0 1 auto;
  min-width: 0;
}

.web-link-search {
  flex: 0 1 280px;
  min-width: 160px;
}

.btn-icon {
  margin-right: 2px;
}

/* 常用网址区：主层之上的次层卡片，内嵌列表走弱层 */
.favorite-section {
  flex-shrink: 0;
  padding: var(--spacing-sm) var(--spacing-md);
  border-bottom: 1px solid var(--border-light);
  background: var(--bg-secondary);
}

.section-heading {
  display: flex;
  align-items: baseline;
  gap: var(--spacing-sm);
  margin-bottom: var(--spacing-xs);
}

.section-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.section-hint {
  font-size: 12px;
  color: var(--text-tertiary);
}

.favorite-empty {
  font-size: 12px;
  color: var(--text-tertiary);
  padding: var(--spacing-xs) 0;
}

.favorite-list {
  display: flex;
  flex-wrap: wrap;
  gap: var(--spacing-xs);
}

.favorite-item {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
  max-width: 220px;
  padding: var(--spacing-xs) var(--spacing-sm);
  border: 1px solid var(--border-light);
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: 12px;
  cursor: pointer;
  transition: border-color var(--transition-fast), color var(--transition-fast);
}

.favorite-item:hover {
  border-color: var(--primary-light);
  color: var(--primary-color);
}

.favorite-title {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.favorite-meta {
  flex-shrink: 0;
  color: var(--text-tertiary);
}

/* 主体二分：左目录树固定宽，右列表 flex:1 且仅自身滚动 */
.web-link-body {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
}

.folder-sidebar {
  width: 208px;
  flex-shrink: 0;
  display: flex;
  flex-direction: column;
  min-height: 0;
  border-right: 1px solid var(--border-color);
  background: var(--bg-secondary);
}

.folder-sidebar-head {
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--spacing-xs);
  padding: var(--spacing-sm);
  border-bottom: 1px solid var(--border-light);
}

.folder-sidebar-title {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.folder-sidebar-actions {
  display: flex;
  gap: var(--spacing-xs);
}

.folder-sidebar-actions button {
  padding: 2px 4px;
  border: none;
  background: transparent;
  color: var(--text-tertiary);
  font-size: 12px;
  cursor: pointer;
}

.folder-sidebar-actions button:hover {
  color: var(--primary-color);
}

.folder-tree-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: var(--spacing-xs);
}

.folder-node {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
  min-width: 0;
  font-size: 13px;
  user-select: none;
}

.folder-node-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.folder-node-badge {
  margin-left: auto;
  flex-shrink: 0;
  font-size: 11px;
  color: var(--text-tertiary);
}

.folder-tree-hint {
  padding: var(--spacing-sm);
  font-size: 12px;
  color: var(--text-tertiary);
}

.link-main {
  flex: 1;
  min-width: 0;
  min-height: 0;
  overflow-y: auto;
  padding: var(--spacing-md);
}

.status-filter {
  display: flex;
  gap: var(--spacing-xs);
  margin-bottom: var(--spacing-md);
}

.status-tab {
  position: relative;
  padding: var(--spacing-xs) var(--spacing-md);
  border: 1px solid var(--border-light);
  border-radius: var(--radius-sm);
  background: var(--bg-secondary);
  color: var(--text-secondary);
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
  transition: background var(--transition-fast), color var(--transition-fast);
}

.status-tab:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.status-tab.is-active {
  background: var(--primary-bg);
  color: var(--primary-color);
  border-color: var(--primary-light);
}

.link-empty {
  padding: var(--spacing-xl) var(--spacing-md);
  text-align: center;
  font-size: 13px;
  color: var(--text-tertiary);
}

.link-item {
  padding: var(--spacing-md);
  margin-bottom: var(--spacing-sm);
  border: 1px solid var(--border-light);
  border-radius: var(--radius-md);
  background: var(--bg-secondary);
  transition: border-color var(--transition-fast), box-shadow var(--transition-fast);
}

.link-item:hover {
  border-color: var(--primary-light);
  box-shadow: var(--shadow-sm);
}

.link-head {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
  min-width: 0;
}

.link-title {
  font-size: 14px;
  font-weight: 600;
  color: var(--text-primary);
  word-break: break-word;
}

.link-flag {
  flex-shrink: 0;
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  font-size: 11px;
  color: var(--success-color);
  background: var(--bg-tertiary);
}

.link-flag--archive {
  color: var(--info-color);
}

.link-flag--pin {
  color: var(--warning-color);
}

.link-open-count {
  margin-left: auto;
  flex-shrink: 0;
  font-size: 12px;
  color: var(--text-tertiary);
}

.link-url {
  margin-top: var(--spacing-xs);
  font-size: 12px;
  color: var(--primary-color);
  word-break: break-all;
}

.link-meta {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--spacing-xs);
  margin-top: var(--spacing-xs);
  font-size: 12px;
  color: var(--text-tertiary);
}

.link-path {
  padding: 1px 6px;
  border: 1px solid var(--border-light);
  border-radius: var(--radius-sm);
}

.link-tag {
  padding: 1px 6px;
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
}

.link-note {
  width: 100%;
  white-space: pre-wrap;
  word-break: break-word;
  color: var(--text-secondary);
}

.link-actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--spacing-xs);
  margin-top: var(--spacing-sm);
}

.link-actions .el-button {
  padding: 0;
  height: auto;
  color: var(--text-tertiary);
}

.link-actions .el-button:hover {
  color: var(--primary-color);
}

.link-actions .link-delete-btn:hover {
  color: var(--danger-color);
}

/* 表单：标签与控件纵向排列，宽度交弹窗自身约束，禁用行内 style */
.editor-form {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
}

.form-label {
  margin-top: var(--spacing-xs);
  font-size: 13px;
  font-weight: 500;
  color: var(--text-secondary);
}

.form-flags {
  display: flex;
  gap: var(--spacing-md);
  margin-top: var(--spacing-sm);
}

/* EP 非 autosize textarea 会写内联 min-height:31px，类规则须 !important 压过
   （frontend-visual-conventions.md §6） */
.web-link-note :deep(.el-textarea__inner),
.web-link-import-text :deep(.el-textarea__inner) {
  min-height: 96px !important;
}

.import-format {
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.import-example {
  margin-top: var(--spacing-xs);
  padding: var(--spacing-sm);
  border-radius: var(--radius-sm);
  background: var(--bg-tertiary);
  color: var(--text-secondary);
  font-size: 12px;
  word-break: break-all;
}

.import-hint {
  margin-block: var(--spacing-sm);
  font-size: 12px;
  color: var(--text-tertiary);
}

.import-result {
  margin-top: var(--spacing-sm);
  padding: var(--spacing-sm);
  border: 1px solid var(--border-light);
  border-radius: var(--radius-md);
  background: var(--bg-tertiary);
}

.import-summary {
  display: flex;
  flex-wrap: wrap;
  gap: var(--spacing-md);
  font-size: 13px;
  font-weight: 500;
  color: var(--text-primary);
}

.import-detail {
  margin-top: var(--spacing-xs);
  font-size: 12px;
  color: var(--text-tertiary);
  word-break: break-all;
}

.import-detail--failed {
  color: var(--danger-color);
}

@media (max-width: 900px) {
  .panel-subtitle,
  .section-hint {
    display: none;
  }

  .web-link-search {
    flex-basis: 160px;
  }

  .folder-sidebar {
    width: 160px;
  }
}
</style>
