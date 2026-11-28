<template>
  <el-dialog
    :model-value="visible"
    title="AI 功能配置管理"
    width="860px"
    class="ai-config-dialog"
    append-to-body
    destroy-on-close
    @update:model-value="$emit('update:visible', $event)"
  >
    <div class="config-layout">
      <!-- 左：功能项列表 -->
      <div class="config-list">
        <div
          v-for="f in functions"
          :key="f.id"
          class="config-item"
          :class="{ active: f.id === selectedId }"
          @click="select(f.id)"
        >
          <div class="config-item-name">{{ f.name }}</div>
          <div class="config-item-id">{{ f.id }}</div>
        </div>
        <el-button class="add-btn" size="small" @click="addNew">+ 新增功能</el-button>
        <el-button
          class="add-btn ai-create-btn"
          size="small"
          :disabled="browserChannel"
          :title="browserChannel ? '浏览器访问模式下不可用（生成需本地 claude 子进程）' : '用自然语言描述需求，由 AI 生成配置草稿'"
          @click="openCreate"
        >
          ✨ 自然语言创建
        </el-button>
        <div class="config-io-btns">
          <el-button size="small" @click="exportConfig">导出配置</el-button>
          <el-button size="small" @click="importConfig">导入配置</el-button>
        </div>
      </div>

      <!-- 右：编辑表单 -->
      <div class="config-form" v-if="editing">
        <el-form label-width="92px" size="small">
          <el-form-item label-width="0" class="import-row">
            <el-button type="primary" plain size="small" @click="openImport">从已发现 skill 导入</el-button>
            <span class="import-hint">导入后用下方表单补全参数/完成动作等字段</span>
          </el-form-item>
          <el-form-item label="ID" required>
            <el-input v-model="editing.id" placeholder="唯一标识，如 my-skill" />
          </el-form-item>
          <el-form-item label="名称" required>
            <el-input v-model="editing.name" />
          </el-form-item>
          <el-form-item label="描述">
            <el-input v-model="editing.description" />
          </el-form-item>
          <el-form-item label="斜杠命令">
            <el-input v-model="editing.command" placeholder="如 /ab-weekly-report（插件 skill 带命名空间）" />
            <div class="form-hint form-hint--block">
              斜杠命令与「参数 → 提示词模板」至少填写一项；纯 prompt 功能可留空
            </div>
          </el-form-item>
          <el-form-item label="工作目录">
            <el-input v-model="editing.cwd" placeholder="skill 所在项目根目录（决定 skill 发现与 env 生效）；纯 prompt 功能可留空" />
          </el-form-item>
          <el-form-item label="授权目录">
            <el-input v-model="addDirsText" placeholder="额外授权目录，逗号分隔（--add-dir）" />
          </el-form-item>
          <el-form-item label="权限模式">
            <el-select v-model="editing.permissionMode" style="width: 220px">
              <el-option label="bypassPermissions（放行）" value="bypassPermissions" />
              <el-option label="acceptEdits（放行编辑）" value="acceptEdits" />
              <el-option label="default（默认询问）" value="default" />
            </el-select>
          </el-form-item>
          <el-form-item label="超时(分钟)">
            <el-input-number v-model="editing.timeoutMinutes" :min="1" :max="120" />
          </el-form-item>
          <el-form-item label="完成动作">
            <el-select v-model="editing.completion" style="width: 220px">
              <el-option label="无" value="none" />
              <el-option label="打开产物目录" value="open_dir" />
              <el-option label="预览 HTML 产物" value="preview" />
              <el-option label="复制输出" value="copy" />
            </el-select>
          </el-form-item>
          <el-form-item label="图标">
            <el-input v-model="editing.icon" placeholder="Element Plus 图标名，如 MagicStick" style="width: 220px" />
          </el-form-item>
          <el-form-item label="标签">
            <el-input v-model="tagsText" placeholder="业务域标签，逗号分隔（如 周报,会议,文档）" />
          </el-form-item>
          <el-form-item label="置顶">
            <el-switch v-model="editing.pinned" />
            <span class="form-hint">置顶功能始终排在列表最前</span>
          </el-form-item>

          <!-- 高级字段：四块折叠面板 + 末项原始 JSON 兜底视图 -->
          <el-collapse v-model="activeNames" class="adv-collapse">
            <el-collapse-item title="参数（params）" name="params">
              <ParamsEditor ref="paramsEditorRef" v-model="editing.params" />
            </el-collapse-item>
            <el-collapse-item title="后续段（followUps）" name="followUps">
              <FollowUpsEditor ref="followUpsEditorRef" v-model="editing.followUps" />
            </el-collapse-item>
            <el-collapse-item title="环境变量（env）" name="env">
              <EnvEditor v-model="editing.env" />
            </el-collapse-item>
            <el-collapse-item title="MCP server（mcp）" name="mcp">
              <McpEditor ref="mcpEditorRef" v-model="editing.mcp" />
            </el-collapse-item>
            <el-collapse-item title="原始 JSON（高级）" name="raw">
              <el-input
                v-model="rawJsonText"
                type="textarea"
                :autosize="{ minRows: 6, maxRows: 16 }"
                :class="{ 'raw-error': rawJsonError }"
                @change="onRawJsonChange"
              />
              <div class="raw-error-msg" v-if="rawJsonError">{{ rawJsonError }}</div>
              <div class="raw-hint" v-else>
                与上方表单双向同步：表单改 → JSON 自动更新；JSON 编辑后失焦解析回写表单，解析失败标红且表单保持原值。
              </div>
            </el-collapse-item>
          </el-collapse>
        </el-form>
      </div>
      <div class="config-form config-empty" v-else>
        左侧选择或新增功能项
      </div>
    </div>

    <template #footer>
      <el-button
        v-if="editing"
        type="danger"
        plain
        @click="removeSelected"
      >
        删除该功能
      </el-button>
      <el-button @click="$emit('update:visible', false)">关闭</el-button>
      <el-button type="primary" :loading="saving" @click="save">保存全部</el-button>
    </template>

    <!-- 导入 skill 对话框：列出用户级/项目级/插件 skill，模糊搜索，选中回填 -->
    <el-dialog
      v-model="importVisible"
      title="从已发现 skill 导入"
      width="880px"
      append-to-body
      destroy-on-close
      class="ai-import-dialog"
    >
      <div class="import-toolbar">
        <el-input
          v-model="importKeyword"
          placeholder="按名称/描述模糊搜索"
          clearable
          size="small"
          style="width: 280px"
        />
        <el-button size="small" :loading="importLoading" @click="refreshImport">刷新</el-button>
        <span class="import-count">共 {{ filteredSkills.length }} 项</span>
      </div>
      <el-table
        :data="filteredSkills"
        v-loading="importLoading"
        height="400"
        size="small"
        highlight-current-row
        empty-text="未发现 skill（用户级 ~/.claude/skills、各工作目录 .claude/skills、已安装插件）"
        @current-change="onImportSelect"
        @row-dblclick="confirmImport"
      >
        <el-table-column prop="name" label="名称" width="160" show-overflow-tooltip />
        <el-table-column prop="description" label="描述" min-width="240" show-overflow-tooltip />
        <el-table-column label="来源" width="80">
          <template #default="{ row }">
            <el-tag size="small" :type="sourceTagType(row.source)">{{ sourceLabel(row.source) }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="command" label="命令" width="180" show-overflow-tooltip />
        <el-table-column label="目录" width="200" show-overflow-tooltip>
          <template #default="{ row }">{{ row.cwd || '（任意/待补）' }}</template>
        </el-table-column>
      </el-table>
      <template #footer>
        <el-button @click="importVisible = false">取消</el-button>
        <el-button type="primary" :disabled="!importSelected" @click="confirmImport">导入</el-button>
      </template>
    </el-dialog>

    <!-- 导入配置预览对话框：展示解析迁移后的 新增/冲突/非法 三类，冲突项逐项决策覆盖/跳过 -->
    <el-dialog
      v-model="previewVisible"
      title="导入配置预览"
      width="720px"
      append-to-body
      destroy-on-close
      class="ai-import-preview-dialog"
    >
      <div v-loading="previewLoading">
        <div class="preview-section" v-if="importPreview?.new?.length">
          <div class="preview-section-title">将新增（{{ importPreview.new.length }}）</div>
          <div class="preview-item" v-for="f in importPreview.new" :key="'n-' + f.id">
            <span class="preview-item-name">{{ f.name }}</span>
            <span class="preview-item-id">{{ f.id }}</span>
          </div>
        </div>
        <div class="preview-section" v-if="importPreview?.conflict?.length">
          <div class="preview-section-title">冲突（{{ importPreview.conflict.length }}）—— id 已存在，逐项决策</div>
          <div class="preview-item preview-conflict" v-for="f in importPreview.conflict" :key="'c-' + f.id">
            <span class="preview-item-name">{{ f.name }}</span>
            <span class="preview-item-id">{{ f.id }}</span>
            <el-radio-group v-model="conflictDecisions[f.id]" size="small">
              <el-radio value="overwrite">覆盖本机</el-radio>
              <el-radio value="skip">跳过</el-radio>
            </el-radio-group>
          </div>
        </div>
        <div class="preview-section" v-if="importPreview?.invalid?.length">
          <div class="preview-section-title preview-invalid-title">非法项（{{ importPreview.invalid.length }}）—— 不会导入</div>
          <div class="preview-item-id" v-for="id in importPreview.invalid" :key="'i-' + id">{{ id }}</div>
        </div>
        <div class="preview-empty" v-if="!previewLoading && !hasPreviewItems">
          无可导入项（配置为空或全部非法）
        </div>
      </div>
      <template #footer>
        <el-button @click="previewVisible = false">取消</el-button>
        <el-button type="primary" :disabled="!hasPreviewItems" :loading="importApplying" @click="applyImport">确认导入</el-button>
      </template>
    </el-dialog>

    <!-- 自然语言创建弹窗：AI 生成配置草稿，回填为新增项（不落盘，保存全部才写文件） -->
    <AiFunctionCreateDialog v-model:visible="createVisible" @created="onDraftCreated" />
  </el-dialog>
</template>

<script setup>
import { ref, computed, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { GetAiFunctions, SaveAiFunctions, ExportAiFunctions, ImportAiFunctions, SaveFile, SaveFileDialog, OpenFileDialog, ReadFileBytes, GetDiscoveredSkills, RefreshDiscoveredSkills } from '../../wailsjs/go/main/App'
import { decodeBase64Utf8 } from '../utils/base64'
import { isBrowserChannel } from '../transport'
import AiFunctionCreateDialog from './AiFunctionCreateDialog.vue'
import ParamsEditor from './ParamsEditor.vue'
import FollowUpsEditor from './FollowUpsEditor.vue'
import EnvEditor from './EnvEditor.vue'
import McpEditor from './McpEditor.vue'

const props = defineProps({
  visible: { type: Boolean, default: false }
})
const emit = defineEmits(['update:visible', 'saved'])

const functions = ref([])
const selectedId = ref('')
const editing = ref(null)
// 编辑态来源：select() 深拷贝列表项进 editing，此值记录被拷贝项的原 id，
// 保存时据此回写列表（新增项的 editing 与列表项是同一对象，来源 id 为空串，
// 回写/删除走对象身份兜底）。
const editingSourceId = ref('')
const addDirsText = ref('')
const tagsText = ref('')
const saving = ref(false)

// 自然语言创建弹窗：浏览器通道被后端 RPCHiddenMethods 屏蔽，入口禁用并提示
const browserChannel = isBrowserChannel()
const createVisible = ref(false)

const openCreate = () => {
  if (browserChannel) {
    ElMessage.warning('浏览器访问模式下不可用（生成需本地 claude 子进程）')
    return
  }
  createVisible.value = true
}

// 草稿回填：补默认字段 + 内存内 ID 唯一化（后端按磁盘配置避让，未保存的新增项需前端再兜底），
// 追加到列表末尾并选中，右侧表单可继续编辑；不直接落盘。
const onDraftCreated = (draft) => {
  if (!draft) return
  const item = JSON.parse(JSON.stringify(draft))
  item.addDirs = item.addDirs || []
  item.tags = item.tags || []
  item.followUps = item.followUps || []
  item.pinned = item.pinned || false
  if (!item.icon) item.icon = 'MagicStick'
  if (!item.permissionMode) item.permissionMode = 'bypassPermissions'
  if (!item.completion) item.completion = 'none'
  if (!item.timeoutMinutes) item.timeoutMinutes = 10

  // 内存内 ID 冲突：按 -2/-3 递增后缀，提示用户实际采用的新 ID
  const baseId = (item.id || '').trim()
  let finalId = baseId
  if (baseId && functions.value.some((f) => f.id === baseId)) {
    let n = 2
    while (functions.value.some((f) => f.id === `${baseId}-${n}`)) n++
    finalId = `${baseId}-${n}`
    item.id = finalId
    ElMessage.warning(`ID「${baseId}」与列表内已有项冲突，已改为「${finalId}」`)
  }

  functions.value.push(item)
  select(finalId)
  ElMessage.success('草稿已填入配置，确认后可点「保存全部」')
}

// 折叠面板：默认展开 params，其余收起
const activeNames = ref(['params'])

// 原始 JSON 兜底视图：与四块表单双向同步
const rawJsonText = ref('{}')
const rawJsonError = ref('')

// 子组件 ref（收集字段级校验）
const paramsEditorRef = ref()
const followUpsEditorRef = ref()
const mcpEditorRef = ref()

// 导入 skill 对话框状态
const importVisible = ref(false)
const importLoading = ref(false)
const importKeyword = ref('')
const importSkills = ref([])
const importSelected = ref(null)

// 模糊搜索：按名称/描述过滤（不区分大小写）
const filteredSkills = computed(() => {
  const kw = importKeyword.value.trim().toLowerCase()
  if (!kw) return importSkills.value
  return importSkills.value.filter(
    (s) =>
      (s.name || '').toLowerCase().includes(kw) ||
      (s.description || '').toLowerCase().includes(kw)
  )
})

// 打开导入对话框并拉取已发现 skill 列表（GetDiscoveredSkills 带 mtime 缓存，二次打开瞬时）
const openImport = async () => {
  importVisible.value = true
  importKeyword.value = ''
  importSelected.value = null
  importSkills.value = []
  importLoading.value = true
  try {
    importSkills.value = (await GetDiscoveredSkills()) || []
  } catch (e) {
    ElMessage.error('加载 skill 列表失败: ' + (e?.message || String(e)))
  } finally {
    importLoading.value = false
  }
}

// 强制重扫（清除缓存），供导入对话框「刷新」按钮调用
const refreshImport = async () => {
  importLoading.value = true
  try {
    importSkills.value = (await RefreshDiscoveredSkills()) || []
    importSelected.value = null
  } catch (e) {
    ElMessage.error('刷新失败: ' + (e?.message || String(e)))
  } finally {
    importLoading.value = false
  }
}

// el-table 选中行变更
const onImportSelect = (row) => {
  importSelected.value = row || null
}

// 确认导入：command/cwd 覆盖（导入核心目的是修正命名空间与目录），
// description/name 仅在当前为空时回填（保留用户已编辑的名称与描述）
const confirmImport = () => {
  const s = importSelected.value
  if (!s || !editing.value) return
  editing.value.command = s.command
  editing.value.cwd = s.cwd || ''
  if (!editing.value.description) editing.value.description = s.description || ''
  if (!editing.value.name) editing.value.name = s.name
  importVisible.value = false
  ElMessage.success(`已导入 ${s.command}`)
}

const sourceLabel = (src) => ({ user: '用户级', project: '项目级', plugin: '插件' }[src] || src)
const sourceTagType = (src) => ({ user: 'info', project: 'success', plugin: 'warning' }[src] || '')

// === 导出 / 导入整份配置 ===
// 导入预览对话框状态
const previewVisible = ref(false)
const previewLoading = ref(false)
const importApplying = ref(false)
const importPreview = ref(null) // { new, conflict, invalid }
const conflictDecisions = ref({}) // conflict.id -> 'overwrite' | 'skip'

// 预览是否有可导入项（new 或 conflict 任一非空）
const hasPreviewItems = computed(() => {
  const p = importPreview.value
  if (!p) return false
  return (p.new?.length || 0) > 0 || (p.conflict?.length || 0) > 0
})

// 导出配置：原样导出 schema v2 JSON，导出前提示 env/MCP 共享范围
const exportConfig = async () => {
  try {
    await ElMessageBox.confirm(
      '配置可能含 env（$ENV: 引用）与 MCP headers 等配置，原样导出。请确认共享范围后再保存。',
      '导出配置',
      { type: 'warning', confirmButtonText: '继续导出', cancelButtonText: '取消' }
    )
  } catch {
    return // 用户取消
  }
  let text
  try {
    text = await ExportAiFunctions()
  } catch (e) {
    ElMessage.error('导出失败: ' + (e?.message || String(e)))
    return
  }
  let path
  try {
    path = await SaveFileDialog('ai_functions.json', [{ DisplayName: 'JSON 文件', Pattern: '*.json' }])
  } catch {
    return // runtime 不可用或对话框异常，静默
  }
  if (!path) return // 用户取消
  try {
    await SaveFile(path, text, 'utf-8')
    ElMessage.success('配置已导出: ' + path)
  } catch (e) {
    ElMessage.error('写入导出文件失败: ' + (e?.message || String(e)))
  }
}

// 导入配置：选 JSON 文件 → 读文本 → 后端解析迁移生成预览（不落盘）→ 展示预览对话框
const importConfig = async () => {
  let path
  try {
    path = await OpenFileDialog('选择 AI 功能配置文件', [{ DisplayName: 'JSON 文件', Pattern: '*.json' }])
  } catch {
    return
  }
  if (!path) return // 用户取消（OpenFileDialog 取消返回空）
  // OpenFileDialog 可能返回数组或单字符串，统一取首个
  const filePath = Array.isArray(path) ? path[0] : path
  if (!filePath) return

  previewLoading.value = true
  previewVisible.value = true
  importPreview.value = null
  conflictDecisions.value = {}
  try {
    const bytes = await ReadFileBytes(filePath)
    if (bytes?.error) {
      ElMessage.error('读取文件失败: ' + bytes.error)
      previewVisible.value = false
      return
    }
    if (bytes?.tooLarge) {
      ElMessage.error('文件过大（超 50MB），无法导入')
      previewVisible.value = false
      return
    }
    // base64 → 文本（按 UTF-8 解码，含中文的配置文件不乱码）
    const text = bytes?.base64 ? decodeBase64Utf8(bytes.base64) : ''
    const preview = await ImportAiFunctions(text)
    importPreview.value = preview
    // 冲突项默认「跳过」（保守，避免误覆盖本机自定义）
    const decisions = {}
    for (const f of preview.conflict || []) {
      decisions[f.id] = 'skip'
    }
    conflictDecisions.value = decisions
  } catch (e) {
    ElMessage.error('导入解析失败: ' + (e?.message || String(e)))
    previewVisible.value = false
  } finally {
    previewLoading.value = false
  }
}

// 确认导入：New 全部追加 + Conflict 标记覆盖的替换 + 跳过的忽略 + Invalid 不导入，合并后落盘
const applyImport = async () => {
  const p = importPreview.value
  if (!p) return
  // 以本机当前列表为基底（保留本机已有，合并语义而非替换）
  const merged = functions.value.map((f) => ({ ...f }))
  const byId = new Map(merged.map((f, i) => [f.id, i]))

  // New 追加（本机不存在的）
  for (const f of p.new || []) {
    if (!byId.has(f.id)) {
      merged.push({ ...f })
      byId.set(f.id, merged.length - 1)
    }
  }
  // Conflict 标记覆盖的替换本机同名项
  for (const f of p.conflict || []) {
    if (conflictDecisions.value[f.id] === 'overwrite') {
      const idx = byId.get(f.id)
      if (idx !== undefined) {
        merged[idx] = { ...f }
      } else {
        merged.push({ ...f })
        byId.set(f.id, merged.length - 1)
      }
    }
    // 'skip' 忽略
  }

  importApplying.value = true
  try {
    await SaveAiFunctions(merged)
    functions.value = merged
    // 导入整体替换列表后，导入前的编辑态深拷贝已失效：清空并按当前选中 id 重新载入，
    // 避免后续 commitEditing() 把导入前旧值回写覆盖刚落盘的导入结果。
    const currentId = selectedId.value
    editing.value = null
    editingSourceId.value = ''
    rawJsonError.value = ''
    const nextItem = merged.find((f) => f.id === currentId) || merged[0]
    if (nextItem) {
      select(nextItem.id)
    } else {
      selectedId.value = ''
    }
    ElMessage.success(`导入完成：新增 ${p.new?.length || 0} 项，冲突覆盖 ${countOverwrite()} 项`)
    previewVisible.value = false
    emit('saved')
  } catch (e) {
    ElMessage.error('导入落盘失败: ' + (e?.message || String(e)))
  } finally {
    importApplying.value = false
  }
}

const countOverwrite = () => {
  const p = importPreview.value
  if (!p) return 0
  return (p.conflict || []).filter((f) => conflictDecisions.value[f.id] === 'overwrite').length
}

const selected = computed(() => functions.value.find((f) => f.id === selectedId.value) || null)

const load = async () => {
  try {
    functions.value = (await GetAiFunctions()) || []
    if (functions.value.length && !selectedId.value) {
      select(functions.value[0].id)
    }
  } catch (e) {
    ElMessage.error('加载配置失败: ' + (e?.message || String(e)))
  }
}

watch(
  () => props.visible,
  (v) => {
    if (!v) {
      // 关闭前把编辑态写回列表，避免草稿停留在 editing 未进 functions
      commitEditing()
      return
    }
    selectedId.value = ''
    editing.value = null
    editingSourceId.value = ''
    load()
  }
)

const select = (id) => {
  // 切换功能项（含点回当前项自身）前先回写，避免新输入的描述被列表旧值覆盖
  commitEditing()
  selectedId.value = id
  editingSourceId.value = id
  const f = functions.value.find((x) => x.id === id)
  if (!f) return
  // 深拷贝进编辑态（子组件直接改 editing.value.xxx 属性，reactive 触发更新）
  editing.value = JSON.parse(JSON.stringify(f))
  addDirsText.value = (f.addDirs || []).join(', ')
  tagsText.value = (f.tags || []).join(', ')
  activeNames.value = ['params']
  // 切换后原始 JSON 已同步为表单值，复位上一项残留的解析失败态
  rawJsonError.value = ''
  syncRawFromForm()
}

const addNew = () => {
  // 新增前回写当前编辑态，保留用户对上一项的未保存改动
  commitEditing()
  const item = {
    id: '',
    name: '',
    description: '',
    icon: 'MagicStick',
    command: '',
    cwd: '',
    addDirs: [],
    tags: [],
    pinned: false,
    env: null,
    mcp: null,
    permissionMode: 'bypassPermissions',
    timeoutMinutes: 10,
    completion: 'none',
    params: null,
    followUps: []
  }
  functions.value.push(item)
  editing.value = item
  // 新增项的 editing 与列表项同一对象，来源 id 记空串，保存/删除按对象身份兜底
  editingSourceId.value = ''
  selectedId.value = ''
  addDirsText.value = ''
  tagsText.value = ''
  activeNames.value = ['params']
  // 切换编辑目标后原始 JSON 已同步为表单合法值，复位上一项残留的解析失败态，
  // 否则 validateAll 会拿旧项的失败态误阻断新项的保存。
  rawJsonError.value = ''
  syncRawFromForm()
}

// 定位当前编辑项在列表中的下标：优先按来源 id（深拷贝编辑态），
// 新增项（来源 id 空）按对象身份；均未命中返回 -1。
const locateEditingIndex = () => {
  if (editingSourceId.value) {
    const idx = functions.value.findIndex((f) => f.id === editingSourceId.value)
    if (idx >= 0) return idx
  }
  const idx = functions.value.indexOf(editing.value)
  return idx
}

// 编辑态回写单点：归一化文本框字段后按来源定位写回 functions。
// 只回写不校验，切换功能项时允许存在未填完的中间态（校验统一在 validateAll）。
const commitEditing = () => {
  const item = editing.value
  if (!item) return
  item.id = (item.id || '').trim()
  item.name = (item.name || '').trim()
  item.command = (item.command || '').trim()
  item.cwd = (item.cwd || '').trim()
  item.addDirs = addDirsText.value.split(/[,，]/).map((s) => s.trim()).filter(Boolean)
  item.tags = tagsText.value.split(/[,，]/).map((s) => s.trim()).filter(Boolean)
  // params/followUps/env/mcp 已由子组件直接改 editing.value，followUps 兜底为 []
  item.followUps = item.followUps || []
  const idx = locateEditingIndex()
  if (idx >= 0) {
    functions.value[idx] = item
  } else {
    functions.value.push(item)
  }
  // 编辑态 ID 可能被改动，同步来源与选中 id，保证后续定位不漂移
  editingSourceId.value = item.id
  selectedId.value = item.id
}

const removeSelected = async () => {
  if (!editing.value) return
  // 删除前回写编辑态，按改动后的 ID 定位待删项
  commitEditing()
  const target = editing.value
  try {
    await ElMessageBox.confirm(`确定删除功能「${target.name || target.id}」？`, '删除确认', {
      type: 'warning'
    })
  } catch {
    return
  }
  const idx = locateEditingIndex()
  if (idx >= 0) functions.value.splice(idx, 1)
  editing.value = null
  selectedId.value = ''
  editingSourceId.value = ''
  // 删除后无编辑目标，复位上一项残留的解析失败态，避免 validateAll 误阻断后续保存
  rawJsonError.value = ''
}

// 表单 → 原始 JSON：四块字段任一变化即序列化；序列化结果与当前文本一致则不覆盖（避免 JSON 编辑时回写触发抖动）
const syncRawFromForm = () => {
  if (!editing.value) return
  const next = JSON.stringify(
    {
      params: editing.value.params || null,
      followUps: editing.value.followUps || [],
      env: editing.value.env || null,
      mcp: editing.value.mcp || null
    },
    null,
    2
  )
  if (next !== rawJsonText.value) {
    rawJsonText.value = next
  }
}

// 四块字段 deep watch：子组件改属性/增删即触发同步原始 JSON
watch(
  [
    () => editing.value?.params,
    () => editing.value?.followUps,
    () => editing.value?.env,
    () => editing.value?.mcp
  ],
  syncRawFromForm,
  { deep: true }
)

// 原始 JSON → 表单：失焦时解析，成功回写四块字段，失败标红且表单保持原值不回写
const onRawJsonChange = () => {
  try {
    const parsed = JSON.parse(rawJsonText.value || '{}')
    if (editing.value) {
      editing.value.params = parsed.params ?? null
      // 原始 JSON 不校验 schema：过滤非对象 followUps 元素，否则
      // FollowUpsEditor 的 v-for 读 fu.id 会直接渲染崩溃，用户拿到空白页而非提示
      editing.value.followUps = Array.isArray(parsed.followUps)
        ? parsed.followUps.filter((fu) => fu && typeof fu === 'object' && !Array.isArray(fu))
        : []
      editing.value.env = parsed.env ?? null
      editing.value.mcp = parsed.mcp ?? null
    }
    rawJsonError.value = ''
  } catch (e) {
    rawJsonError.value = 'JSON 解析失败: ' + (e?.message || String(e)) + '（表单保持原值，修正后再同步）'
  }
}

// 收集字段级校验错误：followUps / mcp 阻断保存；params 占位符不一致仅告警不阻断（ParamsEditor 内部已展示）
const collectErrors = () => {
  const errs = []
  const fuErrs = followUpsEditorRef.value?.validationErrors || []
  errs.push(...fuErrs)
  const mcpErrs = mcpEditorRef.value?.validationErrors || []
  errs.push(...mcpErrs)
  return errs
}

// 保存前统一校验整个列表：原始 JSON 失败态与逐项字段错误都阻断保存，
// 提示定位到「第 N 项（id）· 字段名」，避免只校验当前项漏掉其他项的非法值。
const validateAll = () => {
  if (rawJsonError.value) {
    ElMessage.warning('原始 JSON 解析失败，请修正后再保存')
    return false
  }
  const seenIds = new Set()
  for (let i = 0; i < functions.value.length; i++) {
    const f = functions.value[i]
    if (!f || typeof f !== 'object') {
      ElMessage.warning(`第 ${i + 1} 项不是有效配置对象`)
      return false
    }
    const where = `第 ${i + 1} 项（${f.id || '未填 ID'}）`
    if (!(f.id || '').trim()) {
      ElMessage.warning(`${where} · ID 不能为空`)
      return false
    }
    if (!(f.name || '').trim()) {
      ElMessage.warning(`${where} · 名称不能为空`)
      return false
    }
    const normalizedId = (f.id || '').trim()
    if (seenIds.has(normalizedId)) {
      ElMessage.warning(`${where} · ID「${f.id}」重复`)
      return false
    }
    seenIds.add(normalizedId)
    const hasCommand = (f.command || '').trim() !== ''
    const hasTemplate = !!f.params && typeof f.params === 'object' &&
      typeof f.params.promptTemplate === 'string' && f.params.promptTemplate.trim() !== ''
    if (!hasCommand && !hasTemplate) {
      ElMessage.warning(`${where} · 斜杠命令与「参数 → 提示词模板」至少填写一项`)
      return false
    }
    for (let j = 0; j < (f.followUps || []).length; j++) {
      const fu = f.followUps[j]
      if (!fu || typeof fu !== 'object') {
        ElMessage.warning(`${where} · followUps[${j}] 不是有效对象`)
        return false
      }
      if (!(fu.label || '').trim()) {
        ElMessage.warning(`${where} · followUps[${j}].label 不能为空`)
        return false
      }
      if (fu.input?.type === 'form' && !(fu.input.promptTemplate || '').trim()) {
        ElMessage.warning(`${where} · followUps[${j}].input 缺少 promptTemplate`)
        return false
      }
    }
    for (const [name, server] of Object.entries(f.mcp?.mcpServers || {})) {
      if (!server || typeof server !== 'object') {
        ElMessage.warning(`${where} · mcp server「${name}」不是有效对象`)
        return false
      }
      const type = server.type || 'http'
      if (type === 'http' && !(server.url || '').trim()) {
        ElMessage.warning(`${where} · mcp server「${name}」http 类型须填 url`)
        return false
      }
      if (type === 'stdio' && !(server.command || '').trim()) {
        ElMessage.warning(`${where} · mcp server「${name}」stdio 类型须填 command`)
        return false
      }
    }
  }
  // 当前选中项仍走子组件暴露的字段级校验，与上方逐项校验互为补充
  const errors = collectErrors()
  if (errors.length) {
    ElMessage.warning('配置校验失败：\n' + errors.join('\n'))
    return false
  }
  return true
}

const save = async () => {
  try {
    // 提交整个列表前先回写当前编辑态，再统一校验全部项
    commitEditing()
    if (!validateAll()) return
    await doSave()
  } catch (e) {
    // 原始 JSON 可写入任意结构，回写/校验抛错时给出提示而非静默失败
    ElMessage.error('保存配置失败: ' + (e?.message || String(e)))
  }
}

const doSave = async () => {
  saving.value = true
  try {
    await SaveAiFunctions(functions.value)
    // 回读校验：逐字段确认提交值已落盘（后端加载时可能补回内置 seed skill，
    // 故不按数组长度相等判定）。提交侧空值字段略过——后端加载会补
    // permissionMode/timeoutMinutes/completion 默认值，全量比对会误判为未落盘。
    let persisted
    try {
      persisted = (await GetAiFunctions()) || []
    } catch (e) {
      ElMessage.warning('配置已提交，但回读失败，请重新打开配置管理核对: ' + (e?.message || String(e)))
      emit('saved')
      return
    }
    const persistedById = new Map(persisted.map((f) => [f.id, f]))
    // 对象键排序后序列化：原始 JSON 粘贴的对象键顺序与后端 struct 序列化顺序可能不同
    const stable = (v) => {
      if (Array.isArray(v)) return v.map(stable)
      if (v && typeof v === 'object') {
        return Object.keys(v).sort().reduce((acc, k) => { acc[k] = stable(v[k]); return acc }, {})
      }
      return v
    }
    // 后端 struct 带 omitempty 的字段（tags / pinned / outputSchema）提交空值时回读会缺键；
    // migrateFunction 又会补 permissionMode/timeoutMinutes/completion 默认值。
    // 故统一「空」语义：提交侧为空即略过比对（后端省略或补默认值都不算丢值），
    // 提交侧非空而回读侧为空才判为丢值，两侧均非空时逐字段严格比对。
    const isEmptyValue = (v) =>
      v === undefined || v === null || v === '' || v === 0 || v === false ||
      (Array.isArray(v) && v.length === 0) ||
      (v && typeof v === 'object' && !Array.isArray(v) && Object.keys(v).length === 0)
    const fields = [
      'id', 'name', 'description', 'command', 'cwd', 'addDirs', 'tags',
      'params', 'followUps', 'env', 'mcp', 'permissionMode', 'timeoutMinutes', 'completion'
    ]
    const mismatched = functions.value.some((f) => {
      const hit = persistedById.get(f.id)
      if (!hit) return true
      return fields.some((k) => {
        const submitted = f[k]
        const readBack = hit[k]
        if (isEmptyValue(submitted)) return false
        if (isEmptyValue(readBack)) return true
        return JSON.stringify(stable(readBack)) !== JSON.stringify(stable(submitted))
      })
    })
    if (mismatched) {
      // 写入已成功，提示与事实一致；刷新父面板避免用户被引导重复写盘
      ElMessage.warning('配置已提交，但回读值与提交值不一致，请重新打开配置管理核对')
      emit('saved')
      return
    }
    ElMessage.success('配置已保存')
    emit('saved')
    emit('update:visible', false)
  } catch (e) {
    ElMessage.error('保存失败: ' + (e?.message || String(e)))
  } finally {
    saving.value = false
  }
}
</script>

<style scoped>
.config-layout {
  display: flex;
  gap: 12px;
  height: 520px;
}
.config-list {
  width: 200px;
  flex-shrink: 0;
  border-right: 1px solid var(--border-color);
  padding-right: 12px;
  overflow: auto;
}
/* 列表项 active 态：主色淡底 + 左侧 3px 主色指示条（伪元素实现） */
.config-item {
  position: relative;
  padding: 8px 10px;
  border-radius: var(--radius-sm);
  cursor: pointer;
  margin-bottom: 4px;
  transition: background 0.15s ease;
}
.config-item:hover {
  background: var(--bg-tertiary);
}
.config-item.active {
  background: var(--primary-bg);
}
.config-item.active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 8px;
  bottom: 8px;
  width: 3px;
  border-radius: 2px;
  background: var(--primary-color);
}
.config-item-name {
  font-size: 13px;
  font-weight: 500;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.config-item-id {
  font-family: Consolas, 'Cascadia Code', 'Courier New', monospace;
  font-size: 11px;
  color: var(--text-tertiary);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.add-btn {
  width: 100%;
  margin-top: 4px;
}
.ai-create-btn {
  margin-left: 0;
}
.config-io-btns {
  display: flex;
  gap: 6px;
  margin-top: 6px;
}
.config-io-btns .el-button {
  flex: 1;
}
/* 导入配置预览对话框 */
.preview-section {
  margin-bottom: 16px;
}
.preview-section-title {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-secondary);
  margin-bottom: 6px;
}
.preview-invalid-title {
  color: var(--danger-color, #f56c6c);
}
.preview-item {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 0;
  font-size: 13px;
}
.preview-conflict {
  flex-wrap: wrap;
}
.preview-item-name {
  font-weight: 500;
}
.preview-item-id {
  font-family: Consolas, 'Cascadia Code', 'Courier New', monospace;
  font-size: 12px;
  color: var(--text-tertiary);
}
.preview-empty {
  text-align: center;
  color: var(--text-tertiary);
  padding: 24px 0;
}
.config-form {
  flex: 1;
  overflow: auto;
}
.config-empty {
  display: flex;
  align-items: center;
  justify-content: center;
  color: var(--text-secondary);
}
/* 导入 skill 入口与对话框样式 */
.import-row {
  margin-bottom: 8px;
}
.import-row .el-button {
  margin-right: 8px;
}
.import-hint {
  font-size: 12px;
  color: var(--text-tertiary);
}
.form-hint {
  font-size: 12px;
  color: var(--text-tertiary);
  margin-left: 8px;
}
/* 跨行提示：占满 form-item 内容宽度，避免与输入框挤在同一行 */
.form-hint--block {
  display: block;
  width: 100%;
  margin-left: 0;
  margin-top: 2px;
  line-height: 1.5;
}
.import-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-bottom: 12px;
}
.import-count {
  font-size: 12px;
  color: var(--text-tertiary);
  margin-left: auto;
}
/* 高级字段折叠面板：无外框，与上方 el-form 一体 */
.adv-collapse {
  border: none;
  margin-top: 4px;
}
.adv-collapse :deep(.el-collapse-item__header) {
  font-size: 13px;
  font-weight: 600;
  color: var(--text-secondary);
  border-bottom: 1px solid var(--border-color);
}
.adv-collapse :deep(.el-collapse-item__wrap) {
  border-bottom: none;
}
.adv-collapse :deep(.el-collapse-item__content) {
  padding: 12px 0 4px;
}
/* 原始 JSON 兜底视图：等宽字体（代码语义），解析失败标红边框 */
.adv-collapse :deep(.el-textarea__inner) {
  font-family: Consolas, 'Cascadia Code', 'Courier New', monospace;
  font-size: 12px;
}
.raw-error :deep(.el-textarea__inner) {
  border-color: var(--danger-color, #f56c6c);
}
.raw-error-msg {
  color: var(--danger-color, #f56c6c);
  font-size: 12px;
  margin-top: 4px;
}
.raw-hint {
  font-size: 12px;
  color: var(--text-tertiary);
  margin-top: 4px;
  line-height: 1.5;
}

/* 动画可访问性：用户系统偏好减少动效时，禁用装饰过渡 */
@media (prefers-reduced-motion: reduce) {
  .config-item {
    transition: none !important;
  }
}
</style>

<style>
/* 弹窗外壳圆角：append-to-body 后 .el-dialog 挂在 body 下，
   scoped 选择器无法命中，用全局唯一样式类控制 */
.ai-config-dialog {
  border-radius: var(--radius-md);
  overflow: hidden;
}
</style>
