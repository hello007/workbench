<template>
  <div class="personal-data-panel">
    <!-- 内部签页导航：横排 nav 项，active 左侧 3px 指示条 left:0（禁负 left，
         父容器 overflow:hidden 会裁剪负值）。两个签页常驻 v-show 挂载，与
         SettingsPanel.vue 的 tabs/activeTab/v-show 模式一致，切换不丢子组件态。 -->
    <div class="personal-data-nav">
      <div
        v-for="tab in tabs"
        :key="tab.id"
        class="personal-data-nav-item"
        :class="{ 'is-active': activeTab === tab.id }"
        :data-tab="tab.id"
        :data-action="`tab-${tab.id}`"
        @click="activeTab = tab.id"
      >
        {{ tab.label }}
      </div>
      <div class="personal-data-nav-tip">本地保存，打开后不自动删除</div>
    </div>

    <div class="personal-data-content">
      <div v-show="activeTab === 'prompts'" class="personal-data-pane">
        <PromptLibraryPanel />
      </div>
      <div v-show="activeTab === 'web-links'" class="personal-data-pane">
        <WebLinkCachePanel />
      </div>
    </div>
  </div>
</template>

<script setup>
import { computed } from 'vue'
import { useUiStore } from '../store'
import PromptLibraryPanel from './PromptLibraryPanel.vue'
import WebLinkCachePanel from './WebLinkCachePanel.vue'

// 签页状态是 uiStore 内存态（PR3 前置裁决 1）：不入会话快照、不改 model/session.go，
// 重启回默认「网页地址缓存」签页（用户痛点在网址）。不引入非法 activePanel 值。
const uiStore = useUiStore()
const activeTab = computed({
  get: () => uiStore.personalDataTab,
  set: (value) => { uiStore.personalDataTab = value }
})

const tabs = [
  { id: 'prompts', label: '提示词' },
  { id: 'web-links', label: '网页地址缓存' }
]
</script>

<style scoped>
/* Home 一级面板根元素完整 flex 约束链（frontend-visual-conventions.md）：
   flex:1 + min-height:0 + min-width:0 + display:flex + flex-direction:column
   + overflow:hidden，缺任一环终端展开时会被挤压或半屏残留。 */
.personal-data-panel {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  background: var(--bg-primary);
}

.personal-data-nav {
  flex-shrink: 0;
  display: flex;
  align-items: stretch;
  gap: var(--spacing-xs);
  padding: 0 var(--spacing-md);
  border-bottom: 1px solid var(--border-color);
  background: linear-gradient(135deg, var(--bg-secondary) 0%, var(--bg-tertiary) 100%);
}

.personal-data-nav-item {
  position: relative;
  padding: var(--spacing-sm) var(--spacing-md);
  font-size: 14px;
  font-weight: 500;
  color: var(--text-secondary);
  cursor: pointer;
  transition: background var(--transition-fast), color var(--transition-fast);
}

.personal-data-nav-item:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

.personal-data-nav-item.is-active {
  color: var(--primary-color);
  background: var(--primary-bg);
}

.personal-data-nav-item.is-active:hover {
  color: var(--primary-color);
  background: var(--primary-bg);
}

/* active 指示条：left:0 贴 item 左缘（父级 overflow:hidden 会裁剪负值），
   与 SettingsPanel .settings-nav-item.is-active::before 同款 */
.personal-data-nav-item.is-active::before {
  content: '';
  position: absolute;
  left: 0;
  top: 50%;
  transform: translateY(-50%);
  width: 3px;
  height: 20px;
  border-radius: 0 var(--radius-sm) var(--radius-sm) 0;
  background: var(--primary-light);
}

.personal-data-nav-tip {
  margin-left: auto;
  align-self: center;
  font-size: 12px;
  color: var(--text-tertiary);
}

.personal-data-content {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}

/* v-show 的两签页容器自身也需完整约束链：子组件 .prompt-panel /
   .web-link-panel 的 flex:1 才有可参照的父级高度 */
.personal-data-pane {
  flex: 1;
  min-height: 0;
  min-width: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
</style>
