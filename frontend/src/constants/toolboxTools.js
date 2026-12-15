// 工具箱功能清单唯一真相源：id 与展示名（数组序即 ToolboxPanel 左侧清单渲染序）。
// icon 与内容组件的运行时关联在 ToolboxPanel.vue 内按 id 完成，不进本模块——
// 本文件必须保持纯数据零 import（组件单测与 E2E spec 直接消费，E2E 禁 import
// 运行时组件/Element Plus，对齐 sidebarPanels.js 先例，见 docs/spec/e2e-testing.md §12.4）。
// 新增/删除工具只改本清单一处，两 spec 与 check-e2e-sidebar-panels.mjs 自动跟随。
// id 稳定不可改名（E2E 语义定位与守护脚本依赖，改名属破坏性变更）。
export const TOOLBOX_TOOLS = [
  { id: 'copyTo', name: '拷贝到' },
  { id: 'processManager', name: '进程管理' },
  { id: 'portList', name: '端口占用' },
  { id: 'jsonYamlTool', name: 'JSON/YAML 工具' },
  { id: 'envVars', name: '环境变量' },
  { id: 'hosts', name: 'hosts 文件' },
  { id: 'pptSplit', name: 'PPT 拆分' },
  { id: 'audioExtract', name: '音频提取' }
]
