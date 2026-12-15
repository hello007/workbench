<template>
  <el-dialog
    v-model="uiStore.settingsVisible"
    title="设置"
    width="min(960px, 86vw)"
    :close-on-click-modal="true"
    :close-on-press-escape="true"
    class="settings-dialog"
    append-to-body
  >
    <div class="settings-body">
      <!-- 左侧导航栏 -->
      <div class="settings-nav">
        <div
          v-for="tab in tabs"
          :key="tab.id"
          class="settings-nav-item"
          :class="{ 'is-active': activeTab === tab.id }"
          @click="activeTab = tab.id"
        >
          {{ tab.label }}
        </div>
      </div>
      <!-- 右侧内容区 -->
      <div class="settings-content">
        <!-- 通用页 -->
        <div v-show="activeTab === 'general'">
          <div class="settings-section-title">通用</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">主题</div>
              <div class="settings-item-desc">跟随系统主题，或手动切换浅色 / 暗色</div>
            </div>
            <el-radio-group v-model="settingsStore.themeMode" @change="onThemeChange">
              <el-radio value="system">跟随系统</el-radio>
              <el-radio value="light">浅色</el-radio>
              <el-radio value="dark">暗色</el-radio>
            </el-radio-group>
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">GPU 加速</div>
              <div class="settings-item-desc">使用 GPU 渲染 WebView 界面，关闭后可降低 GPU 占用</div>
            </div>
            <el-switch
              v-model="gpuEnabled"
              active-text="开启"
              inactive-text="关闭"
              @change="onGpuChange"
            />
          </div>
          <div v-if="needsRestart" class="settings-restart-hint">
            <el-icon :size="14"><WarningFilled /></el-icon>
            <span>GPU 设置已变更，需重启应用后生效</span>
          </div>
          <!-- 外部应用 -->
          <div class="settings-section-title settings-section-title--spaced">外部应用</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">Obsidian 程序路径</div>
              <div class="settings-item-desc">用 Obsidian 打开时优先使用该可执行文件；留空则尝试系统已注册的 Obsidian</div>
            </div>
            <el-input v-model="obsidianPath" size="small" class="input-w-xl" :placeholder="obsidianPathPlaceholder" @change="onSettingsChange" />
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">tessoa 程序路径</div>
              <div class="settings-item-desc">「打开资源管理器」优先使用 tessoa 打开；留空则自动探测 PATH 中的 tessoa，均不可用时使用系统资源管理器</div>
            </div>
            <el-input v-model="tessoaPath" size="small" class="input-w-xl" :placeholder="tessoaPathPlaceholder" @change="onSettingsChange" />
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">ffmpeg 程序路径</div>
              <div class="settings-item-desc">工具箱「音频提取」优先使用该可执行文件；留空则自动探测 PATH 中的 ffmpeg，均不可用时功能不可用并给出安装指引</div>
            </div>
            <el-input v-model="ffmpegPath" size="small" class="input-w-xl" :placeholder="ffmpegPathPlaceholder" @change="onSettingsChange" />
          </div>
          <!-- 外部 diff 工具 -->
          <div class="settings-section-title settings-section-title--spaced">外部 diff 工具</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">预设</div>
              <div class="settings-item-desc">选择常用 diff 工具自动填充路径与参数，均可手动修改</div>
            </div>
            <el-select :model-value="settingsStore.diffToolName" class="diff-tool-preset-select input-w-md" size="small" @change="onDiffToolPresetChange">
              <el-option v-for="(preset, key) in diffToolPresets" :key="key" :label="preset.label" :value="key" />
            </el-select>
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">可执行文件路径</div>
              <div class="settings-item-desc">留空表示未配置，diff 弹窗的「用外部工具打开」按钮将置灰</div>
            </div>
            <el-input v-model="settingsStore.diffToolPath" size="small" class="input-w-xl" :placeholder="diffToolPathPlaceholder" @change="onDiffToolChange" />
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">参数模板</div>
              <div class="settings-item-desc">须包含 {left} 与 {right} 占位符，分别替换为旧版本 / 新版本文件路径</div>
            </div>
            <el-input v-model="settingsStore.diffToolArgs" size="small" class="input-w-xl" placeholder="{left} {right}" @change="onDiffToolChange" />
          </div>
          <!-- 三向合并模板：仅自定义工具需手填；预设工具（Beyond Compare / WinMerge /
               VSCode / KDiff3 / Meld）由后端内置模板接管，冲突面板「外部合并」零配置 -->
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">三向合并参数模板</div>
              <div class="settings-item-desc">预设工具已内置无需填写；自定义工具须包含 {base} {local} {remote} {merged} 占位符，供冲突面板「外部合并」使用</div>
            </div>
            <el-input
              v-model="settingsStore.diffToolMergeArgs"
              size="small"
              class="input-w-xl"
              :placeholder="settingsStore.diffToolName === 'custom' ? '{base} {local} {remote} {merged}' : '预设工具已内置'"
              :disabled="settingsStore.diffToolName !== 'custom'"
              @change="onDiffToolChange"
            />
          </div>
          <!-- 版本与更新 -->
          <div class="settings-section-title settings-section-title--spaced">关于</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">当前版本</div>
              <div class="settings-item-desc">v{{ appVersion }}</div>
            </div>
            <el-button
              size="small"
              type="primary"
              :loading="checkingUpdate"
              @click="handleCheckUpdate"
            >检查更新</el-button>
          </div>
          <!-- 诊断信息导出：打包日志 + 版本/平台信息 + 会话快照为 zip，用户手动提交
               （桌面单用户无后端，「发送」实为导出） -->
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">诊断信息</div>
              <div class="settings-item-desc">导出日志与运行环境信息包（zip），遇到问题时提交给开发者</div>
            </div>
            <el-button
              size="small"
              :loading="exportingDiagnostics"
              @click="handleExportDiagnostics"
            >导出诊断信息</el-button>
          </div>
          <!-- 个人看板（概览面板）：M2 久未推进阈值，快照由后端按此计算 -->
          <div class="settings-section-title settings-section-title--spaced">个人看板</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">久未推进阈值</div>
              <div class="settings-item-desc">概览面板「久未推进仓库」的天数阈值，改动后下次刷新快照生效</div>
            </div>
            <el-select
              v-model="settingsStore.staleRepoDays"
              class="input-w-sm"
              size="small"
              @change="onDashboardSettingChange"
            >
              <el-option label="7 天" :value="7" />
              <el-option label="14 天" :value="14" />
              <el-option label="30 天" :value="30" />
            </el-select>
          </div>
        </div>
        <!-- 终端页 -->
        <div v-show="activeTab === 'terminal'">
          <div class="settings-section-title">终端</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">默认 Shell</div>
              <div class="settings-item-desc">终端面板使用的 Shell 类型</div>
            </div>
            <el-select v-model="defaultShell" class="default-shell-select input-w-md" size="small" @change="onSettingsChange">
              <el-option v-for="cfg in shellConfigs" :key="cfg.type" :label="cfg.displayName" :value="cfg.type" />
            </el-select>
          </div>
          <div v-if="defaultShell === 'gitbash'" class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">Git Bash 路径</div>
              <div class="settings-item-desc">自定义 Git Bash 可执行文件路径</div>
            </div>
            <el-input v-model="gitBashPath" size="small" class="input-w-lg" @change="onSettingsChange" />
          </div>
          <div v-if="defaultShell === 'wsl'" class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">WSL 发行版</div>
              <div class="settings-item-desc">指定 WSL 发行版名称（留空使用默认）</div>
            </div>
            <el-input v-model="wslDistro" size="small" class="input-w-lg" @change="onSettingsChange" />
          </div>
          <!-- 终端外观（R5/D4）：字号/字体/回滚行数，字号改动对已开终端实时生效 -->
          <div class="settings-section-title settings-section-title--spaced">终端外观</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">字号</div>
              <div class="settings-item-desc">终端文字大小（10-24），改动对已打开终端实时生效；工具栏 A-/A+ 可快捷调节</div>
            </div>
            <el-input-number
              v-model="settingsStore.terminalFontSize"
              class="terminal-font-size-input"
              :min="TERMINAL_FONT_SIZE_MIN"
              :max="TERMINAL_FONT_SIZE_MAX"
              :step="1"
              :value-on-clear="TERMINAL_APPEARANCE_DEFAULTS.fontSize"
              step-strictly
              size="small"
              @change="onTerminalAppearanceChange"
            />
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">字体</div>
              <div class="settings-item-desc">终端等宽字体，默认 Cascadia Code 栈</div>
            </div>
            <el-select v-model="settingsStore.terminalFontFamily" class="terminal-font-select input-w-md" size="small" @change="onTerminalAppearanceChange">
              <el-option v-for="opt in terminalFontOptions" :key="opt.value" :label="opt.label" :value="opt.value" />
            </el-select>
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">回滚行数</div>
              <div class="settings-item-desc">可回看的历史输出行数（默认 5000，范围 1000-10000），新建终端生效</div>
            </div>
            <el-input-number
              v-model="settingsStore.terminalScrollback"
              class="terminal-scrollback-input"
              :min="TERMINAL_SCROLLBACK_MIN"
              :max="TERMINAL_SCROLLBACK_MAX"
              :step="1000"
              :value-on-clear="TERMINAL_APPEARANCE_DEFAULTS.scrollback"
              step-strictly
              size="small"
              @change="onTerminalAppearanceChange"
            />
          </div>
          <!-- OSC 9/777/99 通知总开关（R3）：默认关闭零打扰，开启后终端程序输出的
               通知类转义序列转应用内 ElNotification（已开终端即时生效，handler 内
               实时判定）；同 tab 同内容 5 秒节流防刷屏 -->
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">终端 OSC 通知</div>
              <div class="settings-item-desc">终端程序经 OSC 9/777/99 发出的通知转为应用内提示（默认关闭；同内容 5 秒内只提示一次）</div>
            </div>
            <el-switch
              v-model="settingsStore.terminalOscNotifyEnabled"
              data-action="terminal-osc-notify"
              @change="onTerminalAppearanceChange"
            />
          </div>
        </div>
        <!-- 搜索页 -->
        <div v-show="activeTab === 'search'">
          <div class="settings-section-title">搜索</div>
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">排除目录</div>
              <div class="settings-item-desc">搜索时跳过这些目录</div>
            </div>
            <div class="settings-tags">
              <el-tag
                v-for="dir in excludeDirs"
                :key="dir"
                closable
                size="small"
                @close="removeExcludeDir(dir)"
              >{{ dir }}</el-tag>
              <el-input
                v-model="newExcludeDir"
                size="small"
                class="input-w-sm"
                placeholder="添加目录"
                @keyup.enter="addExcludeDir"
              />
              <el-button size="small" @click="addExcludeDir">添加</el-button>
            </div>
          </div>
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">排除文件</div>
              <div class="settings-item-desc">搜索时跳过这些扩展名的文件</div>
            </div>
            <div class="settings-tags">
              <el-tag
                v-for="file in excludeFiles"
                :key="file"
                closable
                size="small"
                @close="removeExcludeFile(file)"
              >{{ file }}</el-tag>
              <el-input
                v-model="newExcludeFile"
                size="small"
                class="input-w-sm"
                placeholder="如 .log"
                @keyup.enter="addExcludeFile"
              />
              <el-button size="small" @click="addExcludeFile">添加</el-button>
            </div>
          </div>
        </div>
        <!-- 快捷键页 -->
        <div v-show="activeTab === 'shortcuts'" ref="shortcutsTabRef" tabindex="-1" @keydown="handleRecordingKeydown">
          <div class="settings-section-header">
            <div class="settings-section-title">快捷键</div>
            <el-button size="small" @click="resetAllShortcuts">重置所有</el-button>
          </div>
          <div class="shortcut-list">
            <!-- 可自定义快捷键 -->
            <div
              v-for="item in customizableShortcuts"
              :key="item.key"
              class="shortcut-item"
              :class="{ 'shortcut-item--recording': recordingKey === item.key }"
            >
              <div class="shortcut-action">{{ item.action }}</div>
              <div class="shortcut-actions">
                <div
                  class="shortcut-keys shortcut-keys--editable"
                  @click="startRecording(item.key)"
                >
                  <template v-if="recordingKey === item.key">
                    <kbd class="recording-hint">请按下新快捷键...</kbd>
                  </template>
                  <template v-else>
                    <kbd v-if="!item.keys.length" class="shortcut-unset">未设置</kbd>
                    <kbd v-for="key in item.keys" :key="key">{{ key }}</kbd>
                  </template>
                </div>
                <el-button
                  v-if="!isDefault(item.key)"
                  size="small"
                  text
                  type="primary"
                  @click="resetShortcut(item.key)"
                >重置</el-button>
              </div>
            </div>

            <!-- 固定快捷键 -->
            <div v-for="s in fixedShortcuts" :key="s.action" class="shortcut-item shortcut-item--fixed">
              <div class="shortcut-action">{{ s.action }}</div>
              <div class="shortcut-keys">
                <kbd v-for="key in s.keys" :key="key">{{ key }}</kbd>
              </div>
            </div>

            <!-- 侧边栏顺序（Alt+数字按此顺序切换面板，编号即列表序号）：
                 上移/下移相邻交换，恢复默认一键回退；改动即时生效（store 响应式
                 驱动活动栏重排）并经 saveSidebarOrder 持久化 -->
            <div class="settings-section-header sidebar-order-header">
              <div class="settings-section-title">侧边栏顺序</div>
              <el-button size="small" @click="resetSidebarOrder">恢复默认</el-button>
            </div>
            <div class="sidebar-order-list">
              <div
                v-for="(p, idx) in settingsStore.orderedPanels"
                :key="p.id"
                class="shortcut-item sidebar-order-item"
              >
                <div class="shortcut-action">{{ idx + 1 }}. {{ p.label }}</div>
                <div class="shortcut-actions">
                  <el-button size="small" text :disabled="idx === 0" @click="moveSidebarPanel(idx, -1)">上移</el-button>
                  <el-button
                    size="small"
                    text
                    :disabled="idx === settingsStore.orderedPanels.length - 1"
                    @click="moveSidebarPanel(idx, 1)"
                  >下移</el-button>
                </div>
              </div>
            </div>
          </div>
        </div>
        <!-- 网络访问页（浏览器访问通道：桌面同开 HTTP，浏览器打开同一套界面） -->
        <div v-show="activeTab === 'network'">
          <div class="settings-section-title">网络访问</div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">浏览器访问</div>
              <div class="settings-item-desc">启动 HTTP 服务，浏览器打开与本机一致的界面（默认开启）</div>
            </div>
            <el-switch
              v-model="webEnabled"
              class="webserve-switch"
              active-text="开启"
              inactive-text="关闭"
              @change="onWebServeToggle"
            />
          </div>
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">绑定地址</div>
              <div class="settings-item-desc">快捷切换或手输 host:port；默认仅本机可达，改绑 0.0.0.0 会向局域网暴露本机能力</div>
            </div>
            <div class="webserve-bind-row">
              <el-radio-group :model-value="webBindMode" size="small" class="webserve-bind-mode" @change="onBindModeChange">
                <el-radio-button value="local">本地 127.0.0.1</el-radio-button>
                <el-radio-button value="public">公网 0.0.0.0</el-radio-button>
              </el-radio-group>
              <el-input
                v-model="webBindAddress"
                size="small"
                class="input-w-lg webserve-bind-input"
                placeholder="127.0.0.1:36115"
                @change="onBindAddressChange"
              />
            </div>
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">运行状态</div>
              <div class="settings-item-desc">{{ webRunning ? 'HTTP 服务运行中，浏览器可访问' : '服务未运行' }}</div>
            </div>
            <el-tag :type="webRunning ? 'success' : 'info'" size="small">{{ webRunning ? '运行中' : '已停止' }}</el-tag>
          </div>
          <div class="settings-item">
            <div class="settings-item-info">
              <div class="settings-item-label">访问令牌</div>
              <div class="settings-item-desc">「默认」令牌明文（初始引导/重新生成时写入兼容文件），浏览器首次访问须输入；每台设备建议在下方令牌管理中签发独立令牌</div>
            </div>
            <div class="webserve-token-actions">
              <span class="webserve-token-text" :title="tokenVisible ? webToken : ''">{{ tokenMask }}</span>
              <el-button size="small" text type="primary" @click="tokenVisible = !tokenVisible">{{ tokenVisible ? '隐藏' : '显示' }}</el-button>
              <el-button size="small" text type="primary" @click="copyToken">复制</el-button>
              <el-button size="small" text type="danger" @click="regenerateToken">重新生成默认令牌</el-button>
            </div>
          </div>
          <!-- 令牌管理（多 token，PR1）：GitHub PAT 式列表 + 新建（明文一次性回显）+ 撤销 -->
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">令牌管理</div>
              <div class="settings-item-desc">每台设备签发独立令牌，可单独撤销不影响其他设备；明文仅创建时显示一次，请立即复制保存</div>
            </div>
            <el-alert
              v-if="createdPlain"
              class="token-plain-alert"
              type="warning"
              :title="'新令牌仅显示一次，请立即复制保存，关闭后不可再查看'"
              :closable="true"
              @close="createdPlain = ''"
            >
              <div class="token-plain-row">
                <code class="token-plain-text">{{ createdPlain }}</code>
                <el-button size="small" text type="primary" @click="copyCreatedPlain">复制</el-button>
              </div>
            </el-alert>
            <div class="token-create-row">
              <el-input
                v-model="newTokenName"
                size="small"
                class="token-name-input"
                placeholder="令牌名称（如 手机 / Mac）"
                @keyup.enter="createToken"
              />
              <el-select v-model="tokenExpiry" size="small" class="token-expiry-select">
                <el-option label="永久" value="never" />
                <el-option label="7 天" value="7" />
                <el-option label="30 天" value="30" />
                <el-option label="自定义日期" value="custom" />
              </el-select>
              <el-date-picker
                v-if="tokenExpiry === 'custom'"
                v-model="customExpiryDate"
                type="date"
                size="small"
                class="token-expiry-date"
                placeholder="过期日期"
                :disabled-date="disablePastDate"
              />
              <el-button size="small" type="primary" :loading="creatingToken" @click="createToken">新建令牌</el-button>
            </div>
            <div class="token-list">
              <!-- 条目形状对齐 model.WebTokenStatus（record + onlineConns，连接管控
                   任务）：在线徽标 onlineConns>0 显示，计数与桌面明细面板行数同源
                   （同一连接明细缓存快照 join） -->
              <div v-for="item in webTokens" :key="item.record.id" class="token-list-row">
                <span class="token-name">{{ item.record.name }}</span>
                <el-tag size="small" :type="tokenStatus(item.record).tagType">{{ tokenStatus(item.record).label }}</el-tag>
                <el-tag v-if="item.onlineConns > 0" size="small" type="success" class="token-online-badge">在线 {{ item.onlineConns }}</el-tag>
                <!-- 封禁徽标（连接管控四期）：Banned=true 含已过期记录（后端 join
                     原样透出，「已过期」态由前端按 bannedUntil 判定）；banReason
                     非空时以原生 title 展示原因 -->
                <el-tag
                  v-if="banBadge(item)"
                  size="small"
                  :type="banBadge(item).tagType"
                  class="token-ban-badge"
                  :title="item.banReason || ''"
                >{{ banBadge(item).label }}</el-tag>
                <span class="token-meta">创建 {{ formatUnixTime(item.record.createdAt) }}</span>
                <span class="token-meta">{{ item.record.lastUsedAt ? '最后使用 ' + formatUnixTime(item.record.lastUsedAt) : '从未使用' }}</span>
                <span class="token-meta">{{ item.record.expiresAt ? '过期 ' + formatUnixTime(item.record.expiresAt) : '永久有效' }}</span>
                <!-- 封禁/解封与撤销并列（未撤销条目二选一渲染；已撤销条目封禁被
                     后端 E_TOKEN_REVOKED 拒绝，前端直接不渲染入口） -->
                <el-button v-if="!item.record.revoked && !item.banned" size="small" text type="warning" @click="openBanDialog(item.record)">封禁</el-button>
                <el-button v-if="!item.record.revoked && item.banned" size="small" text type="success" @click="unbanToken(item.record)">解封</el-button>
                <el-button v-if="!item.record.revoked" size="small" text type="danger" @click="revokeToken(item.record)">撤销</el-button>
              </div>
              <div v-if="!webTokens.length" class="webserve-url-empty">暂无令牌记录</div>
            </div>
          </div>
          <!-- TLS 加密传输（内置 TLS，PR2）：开关 + 用户证书路径（留空 = 自签引导） -->
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">HTTPS 加密（TLS）</div>
              <div class="settings-item-desc">开启后浏览器以 https/wss 访问；自签证书首次访问浏览器会提示不安全，需手动信任。证书/私钥留空 = 自动生成自签证书，两者须同时填写且为未加密 PEM 格式</div>
            </div>
            <el-switch
              v-model="webTlsEnabled"
              class="webserve-tls-switch"
              active-text="开启"
              inactive-text="关闭"
              @change="onTlsToggle"
            />
            <div v-if="webTlsEnabled" class="webserve-tls-paths">
              <el-input
                v-model="webTlsCertPath"
                size="small"
                class="webserve-tls-input"
                placeholder="证书路径留空 = 自签引导（如 C:\certs\fullchain.pem）"
                @change="onTlsPathChange"
              />
              <el-input
                v-model="webTlsKeyPath"
                size="small"
                class="webserve-tls-input"
                placeholder="私钥路径留空 = 自签引导（如 C:\certs\privkey.pem）"
                @change="onTlsPathChange"
              />
            </div>
          </div>
          <div class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">访问地址</div>
              <div class="settings-item-desc">服务运行时，浏览器打开以下地址；局域网地址仅同网段设备可达。复制链接内含令牌即凭据，请勿外发</div>
            </div>
            <div class="webserve-urls">
              <div v-for="url in webAccessUrls" :key="url" class="webserve-url-row">
                <code class="webserve-url">{{ url }}</code>
                <el-button size="small" text type="primary" @click="copyAccessLink(url)">复制链接</el-button>
              </div>
              <div v-if="!webAccessUrls.length" class="webserve-url-empty">暂无可用地址</div>
            </div>
          </div>
          <!-- 审计历史（连接管控三期）：认证/令牌生命周期/踢出动作全谱留痕查看。
               纯桌面面（隐私红线：他人 IP/token 明细仅走桌面出口）——浏览器通道
               入口隐藏（isBrowserChannel 启动期判定），后端 RPC 面 HiddenMethods
               兜底屏蔽（对浏览器呈现「方法不存在」） -->
          <div v-if="!browserChannel" class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">审计日志</div>
              <div class="settings-item-desc">浏览器访问通道安全事件留痕（认证 / 令牌生命周期 / 连接踢出），仅本机可查看</div>
            </div>
            <div>
              <el-button size="small" @click="auditHistoryVisible = true">查看审计日志</el-button>
            </div>
          </div>
          <!-- 审计日志留存参数（连接管控十一期）：审计 JSONL 多档轮转链的两参数
               （单文件上限 MB / 轮转链深度档），历史合计约 (深度+1)×上限 MB 封顶，
               撑满十期趋势回看窗口的留存保障。保存走 SetAuditConfig 专用单点
               （保存+即时生效，对齐 SetIPBanConfig 先例）；纯桌面面入口同自动
               封禁（参数与通道治理同语境，浏览器通道设置页隐藏） -->
          <div v-if="!browserChannel" class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">审计日志留存</div>
              <div class="settings-item-desc">审计日志按大小轮转并存为多档历史，历史合计约 {{ auditTotalCapacityMB }} MB 封顶。改动保存后即时生效，仅约束后续轮转（已超限文件不立即轮转）</div>
            </div>
            <div class="audit-fields">
              <div class="audit-field">
                <span class="ipban-field-label">单文件上限</span>
                <el-input-number
                  v-model="auditMaxBytesMB"
                  size="small"
                  :min="AUDIT_MAX_BYTES_MIN"
                  :max="AUDIT_MAX_BYTES_MAX"
                  :value-on-clear="AUDIT_DEFAULTS.maxBytesMB"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">MB（{{ AUDIT_MAX_BYTES_MIN }}-{{ AUDIT_MAX_BYTES_MAX }}）</span>
              </div>
              <div class="audit-field">
                <span class="ipban-field-label">轮转链深度</span>
                <el-input-number
                  v-model="auditDepth"
                  size="small"
                  :min="AUDIT_DEPTH_MIN"
                  :max="AUDIT_DEPTH_MAX"
                  :value-on-clear="AUDIT_DEFAULTS.depth"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">档（{{ AUDIT_DEPTH_MIN }}-{{ AUDIT_DEPTH_MAX }}，保留的历史档数）</span>
              </div>
            </div>
            <div class="audit-actions">
              <el-button size="small" text @click="resetAuditDefaults">恢复默认</el-button>
              <el-button size="small" type="primary" :loading="savingAudit" @click="saveAuditConfig">保存并生效</el-button>
            </div>
          </div>
          <!-- 自动封禁参数（连接管控六期）+ 可信网段白名单（七期）+ 聚合建议阈值
               （九期）+ 趋势窗口（十期）：认证失败频次达标自动封禁来源 IP 的六参数
               （阈值/窗口/基础时长/递增封顶/聚合建议阈值/趋势窗口）与 CIDR 白名单
               列表，保存同走 SetIPBanConfig 专用单点七参（保存+即时生效，对齐
               SetWebServeConfig 先例）；纯桌面面入口同审计日志（参数非隐私但与通道
               治理同语境，浏览器通道设置页隐藏） -->
          <div v-if="!browserChannel" class="settings-item settings-item--column">
            <div class="settings-item-info">
              <div class="settings-item-label">自动封禁</div>
              <div class="settings-item-desc">滑动窗口内认证失败达到阈值即自动封禁来源 IP；同一 IP 反复触发封禁时长翻倍递增至封顶。改动保存后即时生效，生效中的封禁不追溯调整</div>
            </div>
            <div class="ipban-fields">
              <div class="ipban-field">
                <span class="ipban-field-label">失败阈值</span>
                <el-input-number
                  v-model="ipBanThreshold"
                  size="small"
                  :min="IP_BAN_THRESHOLD_MIN"
                  :max="IP_BAN_THRESHOLD_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.threshold"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">次（{{ IP_BAN_THRESHOLD_MIN }}-{{ IP_BAN_THRESHOLD_MAX }}）</span>
              </div>
              <div class="ipban-field">
                <span class="ipban-field-label">统计窗口</span>
                <el-input-number
                  v-model="ipBanWindowMinutes"
                  size="small"
                  :min="IP_BAN_WINDOW_MIN"
                  :max="IP_BAN_WINDOW_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.windowMinutes"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">分钟（{{ IP_BAN_WINDOW_MIN }}-{{ IP_BAN_WINDOW_MAX }}）</span>
              </div>
              <div class="ipban-field">
                <span class="ipban-field-label">基础封禁时长</span>
                <el-input-number
                  v-model="ipBanDurationMinutes"
                  size="small"
                  :min="IP_BAN_DURATION_MIN"
                  :max="IP_BAN_DURATION_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.durationMinutes"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">分钟（{{ IP_BAN_DURATION_MIN }}-{{ IP_BAN_DURATION_MAX }}，首次触发）</span>
              </div>
              <div class="ipban-field">
                <span class="ipban-field-label">递增封顶</span>
                <el-input-number
                  v-model="ipBanMaxBanDurationMinutes"
                  size="small"
                  :min="IP_BAN_MAX_DURATION_MIN"
                  :max="IP_BAN_MAX_DURATION_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.maxBanDurationMinutes"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">分钟（{{ IP_BAN_MAX_DURATION_MIN }}-{{ IP_BAN_MAX_DURATION_MAX }}，不低于基础时长）</span>
              </div>
              <div class="ipban-field">
                <span class="ipban-field-label">聚合建议阈值</span>
                <el-input-number
                  v-model="ipBanAggregateSuggestThreshold"
                  size="small"
                  :min="IP_BAN_AGG_SUGGEST_MIN"
                  :max="IP_BAN_AGG_SUGGEST_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.aggregateSuggestThreshold"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">个来源（{{ IP_BAN_AGG_SUGGEST_MIN }}-{{ IP_BAN_AGG_SUGGEST_MAX }}，同网段封禁建议）</span>
              </div>
              <div class="ipban-field">
                <span class="ipban-field-label">趋势窗口</span>
                <el-input-number
                  v-model="ipBanTrendWindowDays"
                  size="small"
                  :min="IP_BAN_TREND_WINDOW_MIN"
                  :max="IP_BAN_TREND_WINDOW_MAX"
                  :value-on-clear="IP_BAN_DEFAULTS.trendWindowDays"
                  :step="1"
                  step-strictly
                  controls-position="right"
                />
                <span class="ipban-field-hint">天（{{ IP_BAN_TREND_WINDOW_MIN }}-{{ IP_BAN_TREND_WINDOW_MAX }}，攻击趋势回看窗口）</span>
              </div>
            </div>
            <!-- 可信网段白名单（连接管控七期）：CIDR 串或裸 IP 列表，命中来源认证
                 失败完全不计数不封禁（NAT 共享出口等可信场景豁免），生效中封禁
                 追溯放行。动态行增删 + 行级格式校验（非法行标红不阻断其他行）；
                 保存随下方「保存并生效」同按钮提交（SetIPBanConfig 第七参），后端
                 normalize 剔除非法条目并回读刷新 -->
            <div class="ipban-whitelist">
              <div class="ipban-whitelist-header">
                <span class="ipban-field-label">可信网段白名单</span>
                <el-button size="small" text @click="addWhitelistRow">添加网段</el-button>
              </div>
              <div class="ipban-whitelist-desc">命中的来源 IP 不参与自动封禁（如 NAT 共享出口）；支持 CIDR（10.0.0.0/8、2001:db8::/32）或裸 IP（自动按单机网段处理）。白名单条目即时豁免，含已生效封禁的追溯放行</div>
              <div v-if="ipBanWhitelist.length" class="ipban-whitelist-rows">
                <div v-for="(row, idx) in ipBanWhitelist" :key="idx" class="ipban-whitelist-row">
                  <el-input
                    v-model="row.value"
                    size="small"
                    placeholder="如 10.0.0.0/8 或 192.168.1.20"
                    maxlength="50"
                    :status="rowError(row) ? 'error' : ''"
                  />
                  <span v-if="rowError(row)" class="ipban-whitelist-row-error">{{ rowError(row) }}</span>
                  <el-button size="small" text class="ipban-whitelist-remove" @click="removeWhitelistRow(idx)">删除</el-button>
                </div>
              </div>
              <div v-else class="ipban-whitelist-empty">无可信网段——所有非回环来源均参与自动封禁计数</div>
            </div>
            <div class="ipban-actions">
              <el-button size="small" text @click="resetIPBanDefaults">恢复默认</el-button>
              <el-button size="small" type="primary" :loading="savingIPBan" @click="saveIPBanConfig">保存并生效</el-button>
            </div>
          </div>
        </div>
      </div>
    </div>
    <!-- 审计历史弹窗（连接管控三期，纯桌面面）：独立组件，v-model 控制显隐 -->
    <AuditHistoryDialog v-model="auditHistoryVisible" />
    <!-- 封禁令牌弹窗（连接管控四期，令牌管理条目入口）：确认提交与联动踢出在
         弹窗内完成，@banned 通知本面板刷新令牌列表（封禁状态 join 透出） -->
    <BanTokenDialog v-model="banDialogVisible" :token="banTarget" :connections="connections" @banned="onBanned" />
  </el-dialog>
</template>

<script setup>
import { ref, computed, watch, onMounted, nextTick } from 'vue'
import { WarningFilled, Key } from '@element-plus/icons-vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { GetSettings, SaveSettings, GetAppVersion, CheckForUpdate, GetShellConfigs, GetWebServeConfig, SetWebServeConfig, GetWebServeToken, RegenerateWebToken, ListWebTokens, CreateWebToken, RevokeWebToken, UnbanWebToken, SetIPBanConfig, SetAuditConfig, SaveFileDialog, ExportDiagnostics } from '../../wailsjs/go/main/App'
import { handleError } from '../utils/error'
import { validateWhitelistEntry } from '../utils/ipWhitelist'
import { setToken } from '../transport/token'
import { isBrowserChannel } from '../transport'
import { useDeviceConnections } from '../composables/useDeviceConnections'
import AuditHistoryDialog from './AuditHistoryDialog.vue'
import BanTokenDialog from './BanTokenDialog.vue'
import { useSettingsStore, useUiStore, formatDisplay, isValidShortcut, shortcutFromEvent, DEFAULTS, SIDEBAR_PANELS, diffToolPresetsFor, TERMINAL_APPEARANCE_DEFAULTS, TERMINAL_FONT_OPTIONS, TERMINAL_FONT_SIZE_MIN, TERMINAL_FONT_SIZE_MAX, TERMINAL_SCROLLBACK_MIN, TERMINAL_SCROLLBACK_MAX, FALLBACK_SHELL, resolveDefaultShell, IP_BAN_DEFAULTS, IP_BAN_THRESHOLD_MIN, IP_BAN_THRESHOLD_MAX, IP_BAN_WINDOW_MIN, IP_BAN_WINDOW_MAX, IP_BAN_DURATION_MIN, IP_BAN_DURATION_MAX, IP_BAN_MAX_DURATION_MIN, IP_BAN_MAX_DURATION_MAX, IP_BAN_AGG_SUGGEST_MIN, IP_BAN_AGG_SUGGEST_MAX, IP_BAN_TREND_WINDOW_MIN, IP_BAN_TREND_WINDOW_MAX, AUDIT_DEFAULTS, AUDIT_MAX_BYTES_MIN, AUDIT_MAX_BYTES_MAX, AUDIT_DEPTH_MIN, AUDIT_DEPTH_MAX } from '../store'

const emit = defineEmits(['update-available'])

const uiStore = useUiStore()

const tabs = [
  { id: 'general', label: '通用' },
  { id: 'terminal', label: '终端' },
  { id: 'search', label: '搜索' },
  { id: 'shortcuts', label: '快捷键' },
  { id: 'network', label: '网络访问' }
]

const activeTab = ref('general')
// 通道归属（启动期固定，非响应式）：浏览器通道隐藏审计历史入口（隐私红线，
// 见模板注释）；桌面通道（默认）可见
const browserChannel = isBrowserChannel()
// 审计历史弹窗显隐（AuditHistoryDialog v-model）
const auditHistoryVisible = ref(false)
const gpuEnabled = ref(true)
const needsRestart = ref(false)
const defaultShell = ref(FALLBACK_SHELL)
// Shell 下拉数据源：初始为 Windows 常见 Shell 兜底列表，loadSettings 时经后端
// GetShellConfigs 覆盖（按平台返回：Windows=powershell/cmd/gitbash/wsl、Linux=bash/zsh/fish/sh）；
// 后端拉取失败保留兜底列表（Git Bash 路径 / WSL 发行版分支依赖列表含对应 type，Windows 专属）
const shellConfigs = ref([
  { type: 'powershell', displayName: 'PowerShell' },
  { type: 'cmd', displayName: 'CMD' },
  { type: 'gitbash', displayName: 'Git Bash' },
  { type: 'wsl', displayName: 'WSL' }
])
const gitBashPath = ref('C:\\Program Files\\Git\\bin\\bash.exe')
const wslDistro = ref('')
const obsidianPath = ref('')
const tessoaPath = ref('')
const ffmpegPath = ref('')
const excludeDirs = ref([])
const excludeFiles = ref([])
const newExcludeDir = ref('')
const newExcludeFile = ref('')
const appVersion = ref('')
const checkingUpdate = ref(false)

const settingsStore = useSettingsStore()

// 外部 diff 工具预设表（G10 平台化：Windows 保留既有表，非 Windows 提供 meld/kdiff3 等
// Linux 常见工具；表随 isWindowsPlatform 变化自动切换，模板 el-select 直接遍历）
const diffToolPresets = computed(() => diffToolPresetsFor(settingsStore.isWindowsPlatform))

// 占位符平台化（G9，信号源与 R7 同源——settings store isWindowsPlatform，禁 UA）：
// Windows 保持历史文案逐字节不变，非 Windows 用对应平台真实可行的示例路径
const obsidianPathPlaceholder = computed(() =>
  settingsStore.isWindowsPlatform
    ? '如 C:\\Users\\me\\AppData\\Local\\Obsidian\\Obsidian.exe'
    : '如 /opt/Obsidian/obsidian'
)
const tessoaPathPlaceholder = computed(() =>
  settingsStore.isWindowsPlatform
    ? '如 C:\\Tools\\tessoa\\tessoa.exe'
    : '如 /opt/tessoa/tessoa'
)
const ffmpegPathPlaceholder = computed(() =>
  settingsStore.isWindowsPlatform
    ? '如 C:\\Tools\\ffmpeg\\bin\\ffmpeg.exe'
    : '如 /usr/local/bin/ffmpeg'
)
const diffToolPathPlaceholder = computed(() =>
  settingsStore.isWindowsPlatform
    ? '如 C:\\Program Files\\WinMerge\\WinMergeU.exe'
    : '如 meld'
)

// 终端字体下拉选项（value 空串 = 默认 Cascadia Code 栈）
const terminalFontOptions = TERMINAL_FONT_OPTIONS

// 切换预设：填充该预设的默认路径与参数模板并保存（仍可手动修改）。
// 模板用 :model-value 手动赋值（change 时 v-model 已写入新值，取消时无法回退）；
// 已有非当前预设默认值的自定义配置时先确认，防误点覆盖/清空已存配置。
const onDiffToolPresetChange = async (key) => {
  // 从当前平台预设表取值（G10：表随平台切换，key 不存在时忽略）
  const preset = diffToolPresets.value[key]
  if (!preset) return
  const prevName = settingsStore.diffToolName
  const hasCustomized =
    settingsStore.diffToolPath.trim() !== '' &&
    (settingsStore.diffToolPath !== preset.path || settingsStore.diffToolArgs !== preset.args)
  if (hasCustomized) {
    try {
      await ElMessageBox.confirm(
        '切换预设将覆盖当前已配置的路径与参数模板，是否继续？',
        '切换外部 diff 工具',
        { type: 'warning', confirmButtonText: '覆盖', cancelButtonText: '取消' }
      )
    } catch {
      // 取消：回退下拉选中值
      settingsStore.diffToolName = prevName
      return
    }
  }
  settingsStore.diffToolName = key
  settingsStore.diffToolPath = preset.path
  settingsStore.diffToolArgs = preset.args
  try {
    await settingsStore.saveDiffTool()
  } catch (e) {
    ElMessage.error('保存外部 diff 工具配置失败: ' + (e?.message || String(e)))
  }
}

// 路径 / 参数模板手动修改后保存
const onDiffToolChange = async () => {
  try {
    await settingsStore.saveDiffTool()
  } catch (e) {
    ElMessage.error('保存外部 diff 工具配置失败: ' + (e?.message || String(e)))
  }
}

// 终端外观三项（字号/字体/回滚行数）变更后保存（store 合并写）
const onTerminalAppearanceChange = async () => {
  try {
    await settingsStore.saveTerminalAppearance()
  } catch (e) {
    ElMessage.error('保存终端外观设置失败: ' + (e?.message || String(e)))
  }
}

// ===== 浏览器访问通道（网络访问分区）=====
const webEnabled = ref(false)
const webBindAddress = ref('127.0.0.1:36115')
const webRunning = ref(false)
const webAccessUrls = ref([])
const webToken = ref('')
const tokenVisible = ref(false)

// TLS 设置（内置 TLS）：开关 + 用户证书/私钥 PEM 路径（双空 = 自签引导）。
// 保存链：GetSettings 基底合并写（SaveSettings）→ SetWebServeConfig 使运行时
// 生效（后端读磁盘 TLS 配置决定是否平滑重启；证书加载失败 E_TLS_CERT_INVALID
// 在 startLocked 字段赋值前 fail-fast，服务保持原态不半死）
const webTlsEnabled = ref(false)
const webTlsCertPath = ref('')
const webTlsKeyPath = ref('')

// 令牌管理（多 token，PR1）：列表 + 新建表单 + 一次性明文回显
const webTokens = ref([])
const newTokenName = ref('')
const tokenExpiry = ref('never')
const customExpiryDate = ref(null)
const creatingToken = ref(false)
const createdPlain = ref('')

// 审计日志留存参数（连接管控十一期）：两参数表单（el-input-number clamp 与后端
// model clamp 边界一致）+ 保存（SetAuditConfig「保存+生效」专用单点，禁走通用
// SaveSettings 隐式联动）+ 恢复默认；初值经 loadWebServeConfig 的 GetSettings
// 回填（段缺失走默认）。auditTotalCapacityMB 供说明文案动态展示历史合计容量
// （(深度+1)×单文件上限，默认档 35MB）。保存后回读归一值刷新表单（越界在后端
// clamp 收敛，展示与生效值一致，六期纪律）。
const auditMaxBytesMB = ref(AUDIT_DEFAULTS.maxBytesMB)
const auditDepth = ref(AUDIT_DEFAULTS.depth)
const savingAudit = ref(false)
const auditTotalCapacityMB = computed(() => (auditDepth.value + 1) * auditMaxBytesMB.value)

/** 恢复默认：表单回填两项参数默认值（不落盘，保存动作显式提交） */
function resetAuditDefaults() {
  auditMaxBytesMB.value = AUDIT_DEFAULTS.maxBytesMB
  auditDepth.value = AUDIT_DEFAULTS.depth
}

/**
 * 保存审计留存参数（SetAuditConfig 专用单点：持久化 + ApplyConfig 即时生效）。
 * 两参显式透传（双 int）；后端 clamp 静默收敛无失败分支，成功提示即时生效语义；
 * 失败经 handleError 分流（通用失败分支覆盖）。保存后回读归一值刷新表单。
 */
async function saveAuditConfig() {
  savingAudit.value = true
  try {
    await SetAuditConfig(auditMaxBytesMB.value, auditDepth.value)
    ElMessage.success('审计留存参数已保存并即时生效')
  } catch (e) {
    handleError('保存审计留存参数失败: ', e)
  } finally {
    savingAudit.value = false
  }
  // 保存后回读归一值刷新表单（防前端展示与生效值漂移，对齐自动封禁保存链）
  try {
    const settings = await GetSettings()
    if (settings?.audit) {
      auditMaxBytesMB.value = settings.audit.maxBytesMB || AUDIT_DEFAULTS.maxBytesMB
      auditDepth.value = settings.audit.depth || AUDIT_DEFAULTS.depth
    }
  } catch {
    // 回读失败保持当前值
  }
}

// 自动封禁参数（连接管控六期）：六参数表单（el-input-number clamp 与后端
// model clamp 边界一致；九期扩聚合建议阈值、十期扩趋势窗口）+ 保存
// （SetIPBanConfig「保存+生效」专用单点）+ 恢复默认；初值经 loadWebServeConfig
// 的 GetSettings 回填（段缺失走默认）。可信网段白名单（七期）：{ value } 行对象
// 数组（v-model 绑定须可变行内字段），保存时提取字符串列表提交（SetIPBanConfig
// 第七参），后端 normalize 剔除非法条目，保存后回读归一值刷新表单。
const ipBanThreshold = ref(IP_BAN_DEFAULTS.threshold)
const ipBanWindowMinutes = ref(IP_BAN_DEFAULTS.windowMinutes)
const ipBanDurationMinutes = ref(IP_BAN_DEFAULTS.durationMinutes)
const ipBanMaxBanDurationMinutes = ref(IP_BAN_DEFAULTS.maxBanDurationMinutes)
const ipBanAggregateSuggestThreshold = ref(IP_BAN_DEFAULTS.aggregateSuggestThreshold)
const ipBanTrendWindowDays = ref(IP_BAN_DEFAULTS.trendWindowDays)
const ipBanWhitelist = ref([])
const savingIPBan = ref(false)

/** 恢复默认：表单回填六项参数默认值并清空白名单（不落盘，保存动作显式提交） */
function resetIPBanDefaults() {
  ipBanThreshold.value = IP_BAN_DEFAULTS.threshold
  ipBanWindowMinutes.value = IP_BAN_DEFAULTS.windowMinutes
  ipBanDurationMinutes.value = IP_BAN_DEFAULTS.durationMinutes
  ipBanMaxBanDurationMinutes.value = IP_BAN_DEFAULTS.maxBanDurationMinutes
  ipBanAggregateSuggestThreshold.value = IP_BAN_DEFAULTS.aggregateSuggestThreshold
  ipBanTrendWindowDays.value = IP_BAN_DEFAULTS.trendWindowDays
  ipBanWhitelist.value = []
}

/** 白名单行级格式校验（utils/ipWhitelist 单点，与后端 normalize 口径一致）；空行不报错（提交时剔除）。 */
function rowError(row) {
  const v = (row.value || '').trim()
  if (!v) return ''
  return validateWhitelistEntry(v)
}

function addWhitelistRow() {
  ipBanWhitelist.value.push({ value: '' })
}

function removeWhitelistRow(idx) {
  ipBanWhitelist.value.splice(idx, 1)
}

/**
 * 保存自动封禁参数与可信网段白名单（SetIPBanConfig 专用单点：持久化 +
 * ApplyConfig 即时生效）。存在格式非法行（非空且校验失败）时前置拦截——后端
 * normalize 会静默剔除，前端显式报错优于无声丢弃；空行静默剔除。趋势窗口
 * （十期第七参）显式透传不缺省——JSON 缺参会经后端零值收敛为默认 7，属契约
 * 漂移，须与表单值一致提交。成功提示即时生效语义；失败经 handleError 分流
 * （后端 clamp 静默收敛，无专属错误码，通用失败分支覆盖）。
 */
async function saveIPBanConfig() {
  if (ipBanWhitelist.value.some((row) => rowError(row))) {
    ElMessage.warning('白名单存在格式非法的条目，请修正后再保存')
    return
  }
  const whitelist = ipBanWhitelist.value
    .map((row) => (row.value || '').trim())
    .filter(Boolean)
  savingIPBan.value = true
  try {
    await SetIPBanConfig(
      ipBanThreshold.value,
      ipBanWindowMinutes.value,
      ipBanDurationMinutes.value,
      ipBanMaxBanDurationMinutes.value,
      ipBanAggregateSuggestThreshold.value,
      ipBanTrendWindowDays.value,
      whitelist
    )
    ElMessage.success('自动封禁参数已保存并即时生效')
  } catch (e) {
    handleError('保存自动封禁参数失败: ', e)
  } finally {
    savingIPBan.value = false
  }
  // 保存后回读归一值（封顶低于基础时长、趋势窗口越界等组合在后端收敛，表单以
  // 生效值为准）；白名单同样回读（非法条目被后端剔除，表单与生效集一致）
  try {
    const settings = await GetSettings()
    if (settings?.ipban) {
      ipBanThreshold.value = settings.ipban.threshold
      ipBanWindowMinutes.value = settings.ipban.windowMinutes
      ipBanDurationMinutes.value = settings.ipban.durationMinutes
      ipBanMaxBanDurationMinutes.value = settings.ipban.maxBanDurationMinutes
      ipBanAggregateSuggestThreshold.value = settings.ipban.aggregateSuggestThreshold || IP_BAN_DEFAULTS.aggregateSuggestThreshold
      ipBanTrendWindowDays.value = settings.ipban.trendWindowDays || IP_BAN_DEFAULTS.trendWindowDays
      const list = Array.isArray(settings.ipban.whitelist) ? settings.ipban.whitelist : []
      ipBanWhitelist.value = list.map((item) => ({ value: item }))
    }
  } catch {
    // 回读失败保持当前值
  }
}

/**
 * 令牌记录状态分流：已撤销 > 已过期（惰性失效，按 expiresAt 与当前时间判定，
 * 与后端认证判定同口径）> 有效。
 */
function tokenStatus(rec) {
  if (rec?.revoked) return { label: '已撤销', tagType: 'info' }
  if (rec?.expiresAt > 0 && rec.expiresAt * 1000 <= Date.now()) return { label: '已过期', tagType: 'warning' }
  return { label: '有效', tagType: 'success' }
}

/**
 * unix 秒 → 本地时间短格式（令牌列表展示用；0/空 = 未定义时刻，返回占位）。
 */
function formatUnixTime(sec) {
  if (!sec) return '—'
  const d = new Date(sec * 1000)
  const p = (n) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}`
}

/**
 * 自定义过期日期禁选过去（与后端 E_TOKEN_EXPIRY_INVALID 校验对齐的前端引导）。
 */
function disablePastDate(date) {
  return date.getTime() < Date.now() - 24 * 3600 * 1000
}

/**
 * 拉取令牌列表（进面板 / 新建撤销后刷新）。失败静默保留现列表：令牌管理为
 * 增强信息区，不阻塞其他设置页；操作类错误走 handleError 分流提示。
 */
async function loadWebTokens() {
  try {
    webTokens.value = await ListWebTokens() || []
  } catch {
    // 保留现列表
  }
}

/**
 * 由有效期档位换算后端 expiresAt（unix 秒；0 = 永不过期）：
 * 7/30 天档自当前时刻起算；自定义档取所选日期的当日末尾（23:59:59），
 * 保证「选择当天」语义为当天全天有效（对齐后端「须晚于当前时间」判定）。
 */
function computeExpiryUnix() {
  if (tokenExpiry.value === 'never') return 0
  if (tokenExpiry.value === '7' || tokenExpiry.value === '30') {
    return Math.floor(Date.now() / 1000) + Number(tokenExpiry.value) * 86400
  }
  if (tokenExpiry.value === 'custom' && customExpiryDate.value) {
    const d = new Date(customExpiryDate.value)
    d.setHours(23, 59, 59, 0)
    return Math.floor(d.getTime() / 1000)
  }
  return 0
}

/**
 * 新建令牌：名称必填（后端 E_TOKEN_NAME_REQUIRED 校验，前端预拦截空值），
 * 成功后明文一次性回显（el-alert warning，关闭后不可再取），列表刷新。
 */
async function createToken() {
  const name = newTokenName.value.trim()
  if (!name) {
    ElMessage.warning('请填写令牌名称（用于标识设备或用途）')
    return
  }
  if (creatingToken.value) return
  creatingToken.value = true
  try {
    const res = await CreateWebToken(name, computeExpiryUnix())
    createdPlain.value = res?.plainText || ''
    newTokenName.value = ''
    ElMessage.success(`令牌「${name}」已创建`)
    await loadWebTokens()
  } catch (e) {
    handleError('新建令牌失败: ', e)
  } finally {
    creatingToken.value = false
  }
}

/**
 * 复制一次性明文回显。
 */
async function copyCreatedPlain() {
  if (!createdPlain.value) return
  try {
    await navigator.clipboard.writeText(createdPlain.value)
    ElMessage.success('新令牌已复制，请妥善保存')
  } catch (e) {
    ElMessage.error('复制失败: ' + (e?.message || String(e)))
  }
}

/**
 * 撤销令牌：单次确认（对齐 confirm-dialog 单次确认形态；撤销立即生效，该设备
 * 下次连接须重新认证）→ 撤销 → 刷新列表。重复撤销幂等（后端 no-op 成功）。
 */
async function revokeToken(rec) {
  try {
    await ElMessageBox.confirm(
      `撤销后令牌「${rec.name}」立即失效：该设备下次连接时须重新认证，其他设备不受影响。是否继续？`,
      '撤销访问令牌',
      { type: 'warning', confirmButtonText: '撤销', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  try {
    await RevokeWebToken(rec.id)
    ElMessage.success(`令牌「${rec.name}」已撤销`)
    await loadWebTokens()
  } catch (e) {
    handleError('撤销令牌失败: ', e)
  }
}

// ===== 令牌封禁（连接管控四期）=====

// 封禁弹窗显隐与目标（{id, name}，BanTokenDialog v-model + token props）
const banDialogVisible = ref(false)
const banTarget = ref(null)
// 连接明细快照（联动踢出按 tokenID 过滤的编排数据源）：composable 自带 EventsOn
// 闭包精准注销（onBeforeUnmount），零手工监听管理
const { connections } = useDeviceConnections()

/**
 * 封禁徽标分流（对齐后端 ListWebTokens join 口径：Banned=true 含已过期记录，
 * 「已过期」态由前端按 bannedUntil 判定展示，拒连判定以服务层懒过期为准）：
 * 永久（bannedUntil=0）warning「已封禁（永久）」；定时未到期 warning「已封禁 ·
 * 至 <时间>」；已过期（0 < bannedUntil <= 当前时间）info「封禁已过期」（记录
 * 保留但拒连已失效，可解封清除）。未封禁返回 null（不渲染徽标）。
 */
function banBadge(item) {
  if (!item?.banned) return null
  if (!item.bannedUntil) return { label: '已封禁（永久）', tagType: 'warning' }
  if (item.bannedUntil * 1000 <= Date.now()) return { label: '封禁已过期', tagType: 'info' }
  return { label: `已封禁 · 至 ${formatUnixTime(item.bannedUntil)}`, tagType: 'warning' }
}

/**
 * 打开封禁弹窗（未封禁且未撤销条目；重复封禁刷新参数的语义由后端承担，此处
 * 已封禁条目入口切为「解封」不重复暴露）。
 */
function openBanDialog(rec) {
  banTarget.value = { id: rec.id, name: rec.name }
  banDialogVisible.value = true
}

/**
 * 解封令牌：单次确认（对齐 confirm-dialog 单次确认形态）→ 解封 → 刷新列表。
 * 未封禁解封为 no-op 成功（后端幂等）；删除封禁记录后该令牌新连接立即可达。
 */
async function unbanToken(rec) {
  try {
    await ElMessageBox.confirm(
      `解封后令牌「${rec.name}」立即恢复新连接可达（封禁记录删除）。是否解封？`,
      '解封访问令牌',
      { type: 'warning', confirmButtonText: '解封', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  try {
    await UnbanWebToken(rec.id)
    ElMessage.success(`令牌「${rec.name}」已解封`)
    await loadWebTokens()
  } catch (e) {
    handleError('解封令牌失败: ', e)
  }
}

/**
 * 封禁弹窗提交成功回调：刷新令牌列表（封禁状态 join 透出为徽标）。
 */
async function onBanned() {
  await loadWebTokens()
}

/**
 * TLS 开关变更：直接保存并使运行时生效（后端同地址同 TLS 配置为 no-op，
 * 开关变化触发平滑重启）。
 */
const onTlsToggle = async () => {
  await saveTlsSettings()
}

/**
 * 证书/私钥路径变更：保存并使运行时生效（路径错误 E_TLS_CERT_INVALID 由后端
 * Start 前置校验报错，服务保持原态；前端 handleError 分流提示后回刷真实状态）。
 */
const onTlsPathChange = async () => {
  await saveTlsSettings()
}

/**
 * TLS 设置保存链：GetSettings 基底合并写 → SetWebServeConfig 使运行时生效 →
 * 回刷运行状态（保存失败/回滚由 loadWebServeConfig 从后端取真实值兜底）。
 */
async function saveTlsSettings() {
  try {
    const settings = await GetSettings()
    // 段缺失防御（GetSettings 已 EnsureWebServeDefaults，理论不缺；mock/异常形态兜底）
    if (!settings.webServe) {
      settings.webServe = { enabled: webEnabled.value, bindAddress: webBindAddress.value }
    }
    settings.webServe.tls = webTlsEnabled.value
    settings.webServe.tlsCertPath = webTlsCertPath.value.trim()
    settings.webServe.tlsKeyPath = webTlsKeyPath.value.trim()
    await SaveSettings(settings)
    // 使运行时生效：SetWebServeConfig 以磁盘现有 TLS 配置为基底重启/保持
    await SetWebServeConfig(webEnabled.value, webBindAddress.value)
    ElMessage.success(webTlsEnabled.value ? 'TLS 已开启，浏览器请以 https:// 访问' : 'TLS 已关闭')
  } catch (e) {
    if (e && (e.code || e.message)) {
      handleError('保存 TLS 设置失败: ', e)
    }
  }
  await loadWebServeConfig()
}

// 令牌展示：隐藏态以圆点遮蔽（等长截断，长 hex 不撑破布局）；无令牌给占位
const tokenMask = computed(() => {
  if (!webToken.value) return '（未生成）'
  return tokenVisible.value ? webToken.value : '•'.repeat(Math.min(webToken.value.length, 24))
})

/**
 * 判断绑定地址 host 部分是否为回环（仅本机可达）。
 * 与后端 isLoopbackBind 判定对齐：127.0.0.1 / localhost / ::1 三种形态。
 */
function isLoopbackAddress(addr) {
  const idx = addr.lastIndexOf(':')
  if (idx <= 0) return false
  const host = addr.slice(0, idx).replace(/^\[|\]$/g, '').toLowerCase()
  return host === '127.0.0.1' || host === 'localhost' || host === '::1'
}

/**
 * 提取绑定地址的端口（校验 1-65535 合法性），非法返回空串。
 */
function portOf(addr) {
  const idx = addr.lastIndexOf(':')
  if (idx <= 0 || idx === addr.length - 1) return ''
  const port = addr.slice(idx + 1)
  const n = Number(port)
  return Number.isInteger(n) && n >= 1 && n <= 65535 ? port : ''
}

/**
 * 校验绑定地址为 host:port 形态且端口合法。
 */
function isValidBindAddress(addr) {
  return portOf(addr) !== ''
}

/**
 * 由绑定地址推导分段选中态：127.0.0.1 / localhost → local，
 * 0.0.0.0 → public，其他（手输自定义地址）→ ''（分段无选中）。
 */
function bindModeOf(addr) {
  const idx = addr.lastIndexOf(':')
  if (idx <= 0) return ''
  const host = addr.slice(0, idx).replace(/^\[|\]$/g, '').toLowerCase()
  if (host === '127.0.0.1' || host === 'localhost') return 'local'
  if (host === '0.0.0.0') return 'public'
  return ''
}

/**
 * 非回环绑定的风险确认弹窗：说明全盘文件/终端/agent 暴露风险与建议隧道。
 * 取消（reject）时由调用方回滚表单状态。
 */
function confirmNonLoopbackRisk() {
  return ElMessageBox.confirm(
    '绑定到非回环地址后，本机全部文件、终端与 AI agent 能力将暴露给局域网内设备，且服务未内置 TLS。远程访问建议使用 Tailscale / frp 等加密隧道。是否继续？',
    '暴露风险确认',
    { type: 'warning', confirmButtonText: '继续', cancelButtonText: '取消' }
  )
}

/**
 * 加载浏览器访问通道配置、令牌与 TLS 设置（弹窗打开 / 变更刷新时调用）。
 * 失败静默保持当前表单值：网络分区为增强信息，不阻塞其他设置页。
 */
async function loadWebServeConfig() {
  try {
    const cfg = await GetWebServeConfig()
    webEnabled.value = !!cfg?.enabled
    webBindAddress.value = cfg?.bindAddress || '127.0.0.1:36115'
    webRunning.value = !!cfg?.running
    // 防御性过滤 0.0.0.0：监听地址语义浏览器不可直连（后端 webAccessUrls 已排除，
    // 前端兜底——复制链接区不渲染、不产生 0.0.0.0 链接）
    webAccessUrls.value = (cfg?.accessUrls || []).filter(u => !u.includes('//0.0.0.0:'))
  } catch {
    // 保持默认值
  }
  try {
    // TLS 开关与证书路径经 GetSettings（整体读写 AppSettings）透传，段缺失时保持默认关闭
    const settings = await GetSettings()
    webTlsEnabled.value = !!settings?.webServe?.tls
    webTlsCertPath.value = settings?.webServe?.tlsCertPath || ''
    webTlsKeyPath.value = settings?.webServe?.tlsKeyPath || ''
    // 自动封禁参数回填（连接管控六期）：段缺失（老配置）时保持默认值；
    // 白名单列表回填（七期，段缺失/字段缺失降级空列表）；聚合建议阈值回填
    // （九期，老配置字段缺失走默认）；趋势窗口回填（十期，同款降级）
    ipBanThreshold.value = settings?.ipban?.threshold || IP_BAN_DEFAULTS.threshold
    ipBanWindowMinutes.value = settings?.ipban?.windowMinutes || IP_BAN_DEFAULTS.windowMinutes
    ipBanDurationMinutes.value = settings?.ipban?.durationMinutes || IP_BAN_DEFAULTS.durationMinutes
    ipBanMaxBanDurationMinutes.value = settings?.ipban?.maxBanDurationMinutes || IP_BAN_DEFAULTS.maxBanDurationMinutes
    ipBanAggregateSuggestThreshold.value = settings?.ipban?.aggregateSuggestThreshold || IP_BAN_DEFAULTS.aggregateSuggestThreshold
    ipBanTrendWindowDays.value = settings?.ipban?.trendWindowDays || IP_BAN_DEFAULTS.trendWindowDays
    const wl = settings?.ipban?.whitelist
    ipBanWhitelist.value = (Array.isArray(wl) ? wl : []).map((item) => ({ value: item }))
    // 审计留存参数回填（连接管控十一期）：段缺失（老配置）时保持默认值
    auditMaxBytesMB.value = settings?.audit?.maxBytesMB || AUDIT_DEFAULTS.maxBytesMB
    auditDepth.value = settings?.audit?.depth || AUDIT_DEFAULTS.depth
  } catch {
    // 保持当前值
  }
  try {
    webToken.value = await GetWebServeToken()
  } catch {
    webToken.value = ''
  }
  await loadWebTokens()
}

/**
 * 启用开关变更：非回环地址先风险确认，保存后刷新运行状态；
 * 取消确认 / 保存失败均统一从后端刷新真实状态回滚表单。
 */
const onWebServeToggle = async (val) => {
  try {
    if (val && !isLoopbackAddress(webBindAddress.value)) {
      await confirmNonLoopbackRisk()
    }
    await SetWebServeConfig(val, webBindAddress.value)
    ElMessage.success(val ? '浏览器访问已开启' : '浏览器访问已关闭')
  } catch (e) {
    if (e && (e.code || e.message)) {
      handleError('保存浏览器访问设置失败: ', e)
    }
  }
  await loadWebServeConfig()
}

/**
 * 分段选中态由当前绑定地址推导：手输自定义地址 / 后端回滚刷新均自动联动，
 * 无需单独维护状态。
 */
const webBindMode = computed(() => bindModeOf(webBindAddress.value))

/**
 * 保存绑定地址并使运行时生效（改址平滑重启）：开启状态下非回环地址先走风险
 * 确认（本地/公网分段与手输三个入口共用，按目标地址自然分流）；取消确认 /
 * 保存失败均静默（取消 reject 与无 code 错误不走 handleError）并从后端刷新
 * 回滚为已保存地址。
 */
async function saveBindAddress(addr) {
  try {
    if (webEnabled.value && !isLoopbackAddress(addr)) {
      await confirmNonLoopbackRisk()
    }
    await SetWebServeConfig(webEnabled.value, addr)
    ElMessage.success('绑定地址已保存，服务已按新地址生效')
  } catch (e) {
    if (e && (e.code || e.message)) {
      handleError('保存浏览器访问设置失败: ', e)
    }
  }
  await loadWebServeConfig()
}

/**
 * 分段切换：本地直接保存（无需确认）；公网（非回环）经 saveBindAddress 内置
 * 风险确认，取消则不保存。模板用 :model-value 手动赋值（不经 v-model 写入
 * 选中态），确认取消时选中态由地址推导自然回弹，无需手动恢复（参照
 * onDiffToolPresetChange 同款理由）。端口沿用当前绑定地址端口。
 */
async function onBindModeChange(mode) {
  if (mode !== 'local' && mode !== 'public') return
  const port = portOf(webBindAddress.value) || '36115'
  const addr = (mode === 'local' ? '127.0.0.1' : '0.0.0.0') + ':' + port
  if (addr === webBindAddress.value.trim()) return
  await saveBindAddress(addr)
}

/**
 * 绑定地址变更：格式校验 → 保存并使运行时生效（非回环风险确认由
 * saveBindAddress 内置）；格式非法 / 取消 / 失败均从后端刷新回滚为已保存地址。
 */
const onBindAddressChange = async () => {
  const addr = webBindAddress.value.trim()
  if (!isValidBindAddress(addr)) {
    ElMessage.error('绑定地址格式无效，须为 host:port（如 127.0.0.1:36115）')
    await loadWebServeConfig()
    return
  }
  await saveBindAddress(addr)
}

/**
 * 复制令牌到剪贴板。
 */
async function copyToken() {
  if (!webToken.value) return
  try {
    await navigator.clipboard.writeText(webToken.value)
    ElMessage.success('访问令牌已复制')
  } catch (e) {
    ElMessage.error('复制失败: ' + (e?.message || String(e)))
  }
}

/**
 * 复制带 token 的完整访问链接：http://<addr>:<port>/?token=<令牌>，粘贴浏览器即用。
 * 0.0.0.0 双保险拦截（列表加载时已过滤一次，此处防直接传入）；令牌未生成时
 * 警示不复制；成功提示附带安全提示（链接即凭据，勿外发）。
 */
async function copyAccessLink(url) {
  if (!url || url.includes('//0.0.0.0:')) return
  if (!webToken.value) {
    ElMessage.warning('访问令牌未生成，无法复制链接')
    return
  }
  try {
    await navigator.clipboard.writeText(`${url}/?token=${webToken.value}`)
    ElMessage.success('链接已复制；链接内含访问令牌即凭据，请勿外发')
  } catch (e) {
    ElMessage.error('复制失败: ' + (e?.message || String(e)))
  }
}

/**
 * 重新生成令牌：二次确认（已连接浏览器需重输）→ 轮换 → 回填展示新令牌。
 */
const regenerateToken = async () => {
  try {
    await ElMessageBox.confirm(
      '重新生成后，「默认」令牌立即更换，且全部已有令牌将被撤销：已连接的浏览器在下次连接时须重新输入新令牌。仅为某台设备换发凭据建议使用上方令牌管理的撤销 + 新建。是否继续？',
      '重新生成默认令牌',
      { type: 'warning', confirmButtonText: '重新生成', cancelButtonText: '取消' }
    )
  } catch {
    return
  }
  try {
    webToken.value = await RegenerateWebToken()
    // 浏览器（serve）模式下同步更新本页令牌，避免旧令牌轮换后本页后续请求
    // 401 自锁；桌面模式该写入仅落 localStorage，不参与 Wails 通道，无条件调用无副作用
    setToken(webToken.value)
    tokenVisible.value = true
    ElMessage.success('访问令牌已重新生成')
  } catch (e) {
    handleError('重新生成访问令牌失败: ', e)
  }
}

const shortcutsTabRef = ref(null)
const recordingKey = ref(null)
const recordingText = ref('')

const fixedShortcuts = [
  { action: '刷新当前节点', keys: ['F5'] },
  { action: '复制选中项', keys: ['Ctrl', 'C'] },
  { action: '剪切选中项', keys: ['Ctrl', 'X'] },
  { action: '粘贴', keys: ['Ctrl', 'V'] },
  // Alt+1..9 是侧边栏面板切换的固定快捷键（编号跟随侧边栏顺序），录制成自定义
  // 快捷键会让导航静默失效；冲突拦截在 store.checkConflict 单点（此处仅展示说明）
  { action: '切换侧边栏面板', keys: ['Alt', '1..9'] }
]

const shortcutLabels = {
  commandPalette: '打开命令面板',
  toggleTerminal: '切换终端面板',
  rename: '重命名',
  delete: '删除',
  quickTodo: '从剪贴板记为待办',
  openPromptLibrary: '打开个人数据面板',
  openOverview: '打开概览面板',
  openWebLinks: '打开网址速开',
  sidebarShortcut: '切换侧边栏面板（Alt+数字）'
}

const customizableShortcuts = computed(() => [
  { action: '打开命令面板', key: 'commandPalette', keys: formatDisplay(settingsStore.shortcutCommandPalette), customizable: true },
  { action: '切换终端面板', key: 'toggleTerminal', keys: formatDisplay(settingsStore.shortcutToggleTerminal), customizable: true },
  { action: '重命名', key: 'rename', keys: formatDisplay(settingsStore.shortcutRename), customizable: true },
  { action: '删除', key: 'delete', keys: formatDisplay(settingsStore.shortcutDelete), customizable: true },
  { action: '从剪贴板记为待办', key: 'quickTodo', keys: formatDisplay(settingsStore.shortcutQuickTodo), customizable: true },
  { action: '打开个人数据面板', key: 'openPromptLibrary', keys: formatDisplay(settingsStore.shortcutOpenPromptLibrary), customizable: true },
  { action: '打开概览面板', key: 'openOverview', keys: formatDisplay(settingsStore.shortcutOpenOverview), customizable: true },
  { action: '打开网址速开', key: 'openWebLinks', keys: formatDisplay(settingsStore.shortcutOpenWebLinks), customizable: true }
])

function startRecording(key) {
  recordingKey.value = key
  recordingText.value = ''
  nextTick(() => {
    shortcutsTabRef.value?.focus()
  })
}

function cancelRecording() {
  recordingKey.value = null
  recordingText.value = ''
}

function isDefault(key) {
  if (key === 'commandPalette') return settingsStore.shortcutCommandPalette === DEFAULTS.commandPalette
  if (key === 'toggleTerminal') return settingsStore.shortcutToggleTerminal === DEFAULTS.toggleTerminal
  if (key === 'rename') return settingsStore.shortcutRename === DEFAULTS.rename
  if (key === 'delete') return settingsStore.shortcutDelete === DEFAULTS.delete
  if (key === 'quickTodo') return settingsStore.shortcutQuickTodo === DEFAULTS.quickTodo
  if (key === 'openPromptLibrary') return settingsStore.shortcutOpenPromptLibrary === DEFAULTS.openPromptLibrary
  if (key === 'openOverview') return settingsStore.shortcutOpenOverview === DEFAULTS.openOverview
  if (key === 'openWebLinks') return settingsStore.shortcutOpenWebLinks === DEFAULTS.shortcutOpenWebLinks
  return true
}

function resetShortcut(key) {
  if (key === 'commandPalette') settingsStore.shortcutCommandPalette = DEFAULTS.commandPalette
  else if (key === 'toggleTerminal') settingsStore.shortcutToggleTerminal = DEFAULTS.toggleTerminal
  else if (key === 'rename') settingsStore.shortcutRename = DEFAULTS.rename
  else if (key === 'delete') settingsStore.shortcutDelete = DEFAULTS.delete
  else if (key === 'quickTodo') settingsStore.shortcutQuickTodo = DEFAULTS.quickTodo
  else if (key === 'openPromptLibrary') settingsStore.shortcutOpenPromptLibrary = DEFAULTS.openPromptLibrary
  else if (key === 'openOverview') settingsStore.shortcutOpenOverview = DEFAULTS.openOverview
  else if (key === 'openWebLinks') settingsStore.shortcutOpenWebLinks = DEFAULTS.shortcutOpenWebLinks
  settingsStore.saveShortcuts()
}

function resetAllShortcuts() {
  settingsStore.shortcutCommandPalette = DEFAULTS.commandPalette
  settingsStore.shortcutToggleTerminal = DEFAULTS.toggleTerminal
  settingsStore.shortcutRename = DEFAULTS.rename
  settingsStore.shortcutDelete = DEFAULTS.delete
  settingsStore.shortcutQuickTodo = DEFAULTS.quickTodo
  settingsStore.shortcutOpenPromptLibrary = DEFAULTS.openPromptLibrary
  settingsStore.shortcutOpenOverview = DEFAULTS.openOverview
  settingsStore.shortcutOpenWebLinks = DEFAULTS.shortcutOpenWebLinks
  settingsStore.saveShortcuts()
}

/**
 * 上移/下移侧边栏面板（delta -1 上移 / +1 下移）：在 orderedPanels 当前顺序上
 * 相邻交换后整体回写 sidebarOrder 并持久化。orderedPanels 为归一化顺序（面板
 * 全覆盖、无未知 id），交换结果直接作为新顺序，无需再次归一化；赋值后
 * orderedPanels computed 立即重算，活动栏即时重排（Alt+编号同步跟随）。
 */
function moveSidebarPanel(idx, delta) {
  const order = settingsStore.orderedPanels.map(p => p.id)
  const target = idx + delta
  if (target < 0 || target >= order.length) return
  ;[order[idx], order[target]] = [order[target], order[idx]]
  settingsStore.sidebarOrder = order
  settingsStore.saveSidebarOrder()
}

/**
 * 恢复默认侧边栏顺序（默认顺序 = SIDEBAR_PANELS 定义序）：回写后持久化，
 * 活动栏与 Alt+编号即时复位。
 */
function resetSidebarOrder() {
  settingsStore.sidebarOrder = SIDEBAR_PANELS.map(p => p.id)
  settingsStore.saveSidebarOrder()
}

function handleRecordingKeydown(e) {
  if (!recordingKey.value) return

  // 录制模式下拦截所有按键，阻止冒泡到 Home.vue 的全局处理器
  e.preventDefault()
  e.stopPropagation()

  if (e.key === 'Escape') {
    cancelRecording()
    return true
  }

  const shortcut = shortcutFromEvent(e)
  if (!shortcut || !isValidShortcut(shortcut)) return true

  const conflict = settingsStore.checkConflict(shortcut, recordingKey.value)
  if (conflict) {
    ElMessage.warning(`快捷键冲突：与"${shortcutLabels[conflict.key] || conflict.key}"相同`)
    return true
  }

  // 固定快捷键（F5 / Ctrl+C/X/V）不可覆盖
  const fixedValues = fixedShortcuts.map(s => s.keys.join('+'))
  if (fixedValues.includes(shortcut)) {
    ElMessage.warning(`快捷键冲突：与固定快捷键 "${shortcut}" 相同，不可覆盖`)
    return true
  }

  if (recordingKey.value === 'commandPalette') {
    settingsStore.shortcutCommandPalette = shortcut
  } else if (recordingKey.value === 'toggleTerminal') {
    settingsStore.shortcutToggleTerminal = shortcut
  } else if (recordingKey.value === 'rename') {
    settingsStore.shortcutRename = shortcut
  } else if (recordingKey.value === 'delete') {
    settingsStore.shortcutDelete = shortcut
  } else if (recordingKey.value === 'quickTodo') {
    settingsStore.shortcutQuickTodo = shortcut
  } else if (recordingKey.value === 'openPromptLibrary') {
    settingsStore.shortcutOpenPromptLibrary = shortcut
  } else if (recordingKey.value === 'openOverview') {
    settingsStore.shortcutOpenOverview = shortcut
  } else if (recordingKey.value === 'openWebLinks') {
    settingsStore.shortcutOpenWebLinks = shortcut
  }

  recordingKey.value = null
  recordingText.value = ''
  settingsStore.saveShortcuts()
  return true
}

// 弹窗打开时加载设置
watch(() => uiStore.settingsVisible, async (val) => {
  if (val) {
    await loadSettings()
  }
})

onMounted(async () => {
  await loadSettings()
})

async function loadSettings() {
  // Shell 下拉数据源从后端拉取（须先于 defaultShell 解析，未设置时取列表首项作平台默认）；
  // 拉取失败保留初始兜底列表，不阻塞后续设置加载
  try {
    const configs = await GetShellConfigs()
    if (Array.isArray(configs) && configs.length > 0) {
      shellConfigs.value = configs
      // 同步 store 平台信号缓存（G8-G10：占位符/预设表平台化判定输入，拉取失败保留旧值）
      settingsStore.cacheShellConfigs(configs)
    }
  } catch {
    // 保留兜底列表
  }
  try {
    const settings = await GetSettings()
    gpuEnabled.value = !settings.gpuDisabled
    // 默认 Shell 解析走与 store 同一 resolveDefaultShell 单一实现：用户设置在平台
    // 列表内才采用，未设置或跨平台残留值（如 Windows 时期的 gitbash/wsl 在 Linux 主机）
    // 收敛到列表首项，保证下拉显示值 / gitbash·wsl 条件渲染与实际 PTY shellType 一致；
    // 列表不可用时保留用户设置，最终兜底复用 store 的 FALLBACK_SHELL 单一常量
    defaultShell.value = resolveDefaultShell(settings.defaultShell, shellConfigs.value)
    gitBashPath.value = settings.gitBashPath || 'C:\\Program Files\\Git\\bin\\bash.exe'
    wslDistro.value = settings.wslDistro || ''
    obsidianPath.value = settings.obsidianPath || ''
    tessoaPath.value = settings.tessoaPath || ''
    ffmpegPath.value = settings.ffmpegPath || ''
    excludeDirs.value = settings.searchExcludeDirs || []
    excludeFiles.value = settings.searchExcludeFiles || []
    await settingsStore.loadShortcuts()
    await settingsStore.loadDiffTool()
    await settingsStore.loadTerminalAppearance()
  } catch {
    gpuEnabled.value = true
  }
  // 浏览器访问通道配置（独立加载，失败静默不阻塞其他设置页）
  await loadWebServeConfig()
  // 加载版本号
  try {
    appVersion.value = await GetAppVersion()
  } catch {
    appVersion.value = 'dev'
  }
}

async function handleCheckUpdate() {
  checkingUpdate.value = true
  try {
    const info = await CheckForUpdate()
    if (!info || !info.hasUpdate) {
      ElMessage.success(`当前已是最新版本 v${info?.currentVer || appVersion.value}`)
    } else {
      // 有新版本，通知父组件弹出更新弹窗
      emit('update-available', info)
    }
  } catch (e) {
    ElMessage.error('检查更新失败: ' + (e.message || String(e)))
  } finally {
    checkingUpdate.value = false
  }
}

// 导出诊断信息：SaveFileDialog 选路径（默认名含日期）→ 后端打包 zip → 成功提示路径
const exportingDiagnostics = ref(false)
async function handleExportDiagnostics() {
  if (exportingDiagnostics.value) return
  exportingDiagnostics.value = true
  try {
    const defaultName = `workbench-diagnostics-${new Date().toISOString().slice(0, 10)}.zip`
    const path = await SaveFileDialog(defaultName, [{ displayName: '诊断包 (*.zip)', pattern: '*.zip' }])
    if (!path) return // 用户取消
    await ExportDiagnostics(path)
    ElMessage.success(`诊断信息已导出: ${path}`)
  } catch (e) {
    handleError('导出诊断信息失败: ', e)
  } finally {
    exportingDiagnostics.value = false
  }
}

const addExcludeDir = () => {
  const val = newExcludeDir.value.trim()
  if (val && !excludeDirs.value.includes(val)) {
    excludeDirs.value.push(val)
    onSettingsChange()
  }
  newExcludeDir.value = ''
}

const removeExcludeDir = (tag) => {
  excludeDirs.value = excludeDirs.value.filter(d => d !== tag)
  onSettingsChange()
}

const addExcludeFile = () => {
  const val = newExcludeFile.value.trim()
  if (val && !excludeFiles.value.includes(val)) {
    excludeFiles.value.push(val)
    onSettingsChange()
  }
  newExcludeFile.value = ''
}

const removeExcludeFile = (tag) => {
  excludeFiles.value = excludeFiles.value.filter(f => f !== tag)
  onSettingsChange()
}

// 通用设置保存（合并写）：以磁盘现有设置为基底，仅覆盖本面板管理的通用字段。
// themeMode / diffTool 三字段不经此处写回（各走 saveTheme / saveDiffTool 合并写）——
// 否则 loadSettings 启动失败时 store 留默认值，任一次通用保存都会把磁盘配置静默清空。
async function saveGeneralSettings(gpuDisabled) {
  const settings = await GetSettings()
  settings.gpuDisabled = gpuDisabled
  settings.defaultShell = defaultShell.value
  settings.gitBashPath = gitBashPath.value
  settings.wslDistro = wslDistro.value
  settings.obsidianPath = obsidianPath.value
  settings.tessoaPath = tessoaPath.value
  settings.ffmpegPath = ffmpegPath.value
  settings.searchExcludeDirs = excludeDirs.value
  settings.searchExcludeFiles = excludeFiles.value
  await SaveSettings(settings)
}

const onGpuChange = async (val) => {
  try {
    await saveGeneralSettings(!val)
    needsRestart.value = true
  } catch {
    gpuEnabled.value = !gpuEnabled.value
  }
}

const onSettingsChange = async () => {
  try {
    await saveGeneralSettings(!gpuEnabled.value)
  } catch {
    // 回滚
  }
}

// 个人看板设置保存：基于后端完整设置合并写（store.saveDashboardSettings），
// 失败经 handleError 分流提示但不回滚 UI——下次打开设置页重新从后端加载。
const onDashboardSettingChange = async () => {
  try {
    await settingsStore.saveDashboardSettings()
  } catch (e) {
    handleError('保存个人看板设置失败: ', e)
  }
}

// 主题切换：走 store 合并写（GetSettings → 覆盖 themeMode → SaveSettings），
// 保留其他字段；切换即生效（App.vue watch resolvedTheme 已应用 dark class）
const onThemeChange = async () => {
  try {
    await settingsStore.saveTheme()
  } catch {
    // 保存失败不回滚 UI 状态：内存态主题已切换并即时生效，下次启动回退
  }
}
</script>

<style scoped>
/* 弹窗内容区背景
 * margin 负值与 el-dialog__body padding（同为 --spacing-lg）配对抵消，
 * 叠加弹窗容器 padding 归零（见 .el-dialog.settings-dialog 的 padding:0），
 * 三层配对方能使 settings-body 边缘到边缘填满 dialog body */
.settings-body {
  display: flex;
  height: min(560px, 78vh);
  margin: calc(-1 * var(--spacing-lg));
}

/* 左侧导航栏 */
.settings-nav {
  width: 200px;
  flex-shrink: 0;
  background: var(--bg-secondary);
  border-right: 1px solid var(--border-color);
  padding: var(--spacing-sm) 0;
}

/* nav-item：position:relative 供 ::before 指示条定位；
 * 指示条 left:0 贴 item 左缘——.settings-body 虽 margin 负值但无 overflow:hidden，
 * 不会裁剪溢出（参照 ActivityBar 同款约束，禁用负 left） */
.settings-nav-item {
  position: relative;
  padding: var(--spacing-sm) var(--spacing-lg);
  font-size: 14px;
  color: var(--text-secondary);
  cursor: pointer;
  transition: background var(--transition-fast), color var(--transition-fast);
}

.settings-nav-item:hover {
  background: var(--bg-tertiary);
  color: var(--text-primary);
}

/* active：左侧指示条 + 主色填充；
 * hover 不再额外反馈（避免与 active 状态重复，参照 ActivityBar 去冗余） */
.settings-nav-item.is-active {
  color: var(--primary-color);
  background: var(--primary-bg);
}

.settings-nav-item.is-active:hover {
  background: var(--primary-bg);
  color: var(--primary-color);
}

.settings-nav-item.is-active::before {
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

/* 右侧内容区 */
.settings-content {
  flex: 1;
  padding: var(--spacing-lg);
  overflow-y: auto;
  background: var(--bg-secondary);
}

/* section-title：对齐全局 h3 字重梯度（600 + 负字距）；
 * margin-bottom 取 sm（布局紧凑化：标题与内容贴紧，段间留白由卡片自身 padding 补足） */
.settings-section-title {
  font-size: 16px;
  font-weight: 600;
  letter-spacing: -0.01em;
  color: var(--text-primary);
  margin-bottom: var(--spacing-sm);
}

/* 段落间距：紧凑化后取 md（段落分组间仍保留一档呼吸感，标题内聚用 sm） */
.settings-section-title--spaced {
  margin-top: var(--spacing-md);
}

/* settings-item 卡片：默认 --shadow-sm，hover 升 --shadow-md（参照 DashboardView .card 模式）；
 * padding 上下收至 sm、左右保持 md（紧凑化：卡片内敛），卡片间距收至 sm */
.settings-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--spacing-sm) var(--spacing-md);
  background: var(--bg-secondary);
  border-radius: var(--radius-md);
  border: 1px solid var(--border-color);
  margin-bottom: var(--spacing-sm);
  box-shadow: var(--shadow-sm);
  transition: border-color var(--transition-fast), box-shadow var(--transition-fast);
}

.settings-item:hover {
  border-color: var(--primary-light);
  box-shadow: var(--shadow-md);
}

.settings-item-info {
  flex: 1;
  min-width: 0;
  margin-right: var(--spacing-md);
}

.settings-item-label {
  font-size: 14px;
  font-weight: 500;
  color: var(--text-primary);
}

.settings-item-desc {
  font-size: 12px;
  color: var(--text-secondary);
  margin-top: var(--spacing-xs);
}

/* restart-hint：用 --warning-color + color-mix 透明度叠加
 * （替代原 rgba(230,162,60,…) 硬编码，纯变量驱动，随主题切换） */
.settings-restart-hint {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  margin-top: var(--spacing-sm);
  padding: var(--spacing-sm) var(--spacing-md);
  background: color-mix(in srgb, var(--warning-color) 12%, transparent);
  border: 1px solid color-mix(in srgb, var(--warning-color) 35%, transparent);
  border-radius: var(--radius-md);
  color: var(--warning-color);
  font-size: 12px;
}

/* 快捷键空状态 */
.settings-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  padding: 60px var(--spacing-lg);
  color: var(--text-tertiary);
}

.settings-empty p {
  margin-top: var(--spacing-sm);
  font-size: 14px;
}

.settings-item--column {
  flex-direction: column;
  align-items: flex-start;
  gap: var(--spacing-sm);
}

.settings-tags {
  display: flex;
  flex-wrap: wrap;
  gap: var(--spacing-sm);
  width: 100%;
}

/* input/select 宽度语义类（替代行内 style="width:..."）
 * 归并位：sm=120 / md=140(140 与 180 归并) / lg=240 / xl=280，保持视觉等义 */
.input-w-sm { width: 120px; }
.input-w-md { width: 140px; }
.input-w-lg { width: 240px; }
.input-w-xl { width: 280px; }

/* ===== 网络访问分区 ===== */

/* 自动封禁参数（连接管控六期）：四字段纵向排布（标签 + 输入 + clamp 提示同行）；
 * 审计日志留存小节（连接管控十一期）复用同款布局（audit-* 并列选择器零重复），
 * 字段标签直接消费 ipban-field-label（同为 96px 定宽标签位） */
.ipban-fields,
.audit-fields {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
}
.ipban-field,
.audit-field {
  display: flex;
  align-items: center;
  gap: 10px;
}
.ipban-field-label {
  width: 96px;
  flex-shrink: 0;
  font-size: 13px;
  color: var(--text-secondary, var(--el-text-color-secondary));
}
.ipban-field :deep(.el-input-number),
.audit-field :deep(.el-input-number) {
  width: 120px;
}
.ipban-field-hint {
  font-size: 12px;
  color: var(--text-tertiary, var(--el-text-color-placeholder));
}
.ipban-actions,
.audit-actions {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
  width: 100%;
}

/* 可信网段白名单（连接管控七期）：头部（标签+添加钮）+ 说明 + 动态行列表 +
 * 空态占位；行 = 输入（弹性）+ 行级错误（弹性）+ 删除钮，非法行输入框标红
 * 不阻断其他行编辑 */
.ipban-whitelist {
  display: flex;
  flex-direction: column;
  gap: 8px;
  width: 100%;
  padding-top: 8px;
  border-top: 1px solid var(--border-color);
}
.ipban-whitelist-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.ipban-whitelist-header .ipban-field-label {
  width: auto;
}
.ipban-whitelist-desc {
  font-size: 12px;
  line-height: 1.6;
  color: var(--text-tertiary, var(--el-text-color-placeholder));
}
.ipban-whitelist-rows {
  display: flex;
  flex-direction: column;
  gap: 6px;
  width: 100%;
}
.ipban-whitelist-row {
  display: flex;
  align-items: center;
  gap: 8px;
  width: 100%;
}
.ipban-whitelist-row .el-input {
  max-width: 280px;
}
.ipban-whitelist-row-error {
  font-size: 11px;
  color: var(--danger-color);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.ipban-whitelist-remove {
  flex-shrink: 0;
}
.ipban-whitelist-empty {
  padding: 6px 10px;
  font-size: 12px;
  color: var(--text-tertiary, var(--el-text-color-placeholder));
  background: var(--bg-tertiary);
  border-radius: var(--radius-md);
}

/* 分段切换 + 自定义地址输入横排（窄窗换行防挤压） */
.webserve-bind-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--spacing-sm);
  width: 100%;
}

/* 令牌操作区：遮蔽文本 + 显示/复制/重新生成横向排布 */
.webserve-token-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-xs);
}

/* 令牌文本：等宽字体键帽风（对齐 kbd 字体族约定），超长截断防撑破布局 */
.webserve-token-text {
  max-width: 280px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding: 2px 8px;
  font-size: 12px;
  font-family: 'Geist', 'Consolas', 'Monaco', monospace;
  color: var(--text-primary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
}

/* 访问地址列表：纵向排布的地址行（地址 code + 复制链接按钮横排） */
.webserve-urls {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
  width: 100%;
}

.webserve-url-row {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  width: 100%;
}

.webserve-url {
  padding: 4px 8px;
  font-size: 12px;
  font-family: 'Geist', 'Consolas', 'Monaco', monospace;
  color: var(--text-secondary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  width: fit-content;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.webserve-url-empty {
  font-size: 12px;
  color: var(--text-tertiary);
}

/* 令牌管理区（多 token） */
/* 一次性明文回显 alert：等宽明文 + 复制按钮横排 */
.token-plain-alert {
  width: 100%;
}

.token-plain-row {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
  margin-top: var(--spacing-xs);
}

.token-plain-text {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  padding: 2px 8px;
  font-size: 12px;
  font-family: 'Geist', 'Consolas', 'Monaco', monospace;
  color: var(--text-primary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
}

/* 新建行：名称输入 + 有效期档位 +（自定义）日期 + 提交按钮 */
.token-create-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--spacing-sm);
  width: 100%;
}

.token-name-input {
  flex: 1;
  min-width: 160px;
}

.token-expiry-select {
  width: 120px;
}

.token-expiry-date {
  width: 140px;
}

/* 令牌列表：名称 + 状态 tag + 元信息横排的记录行 */
.token-list {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
  width: 100%;
}

.token-list-row {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--spacing-sm);
  width: 100%;
  padding: var(--spacing-xs) var(--spacing-sm);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-md);
}

.token-name {
  font-size: 12px;
  font-weight: 600;
  color: var(--text-primary);
  max-width: 160px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.token-meta {
  font-size: 11px;
  color: var(--text-tertiary);
}

/* TLS 区：证书/私钥路径纵向排布 */
.webserve-tls-paths {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-sm);
  width: 100%;
}

.webserve-tls-input {
  width: 100%;
}

/* 快捷键列表 */
.shortcut-list {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
}

/* 快捷键列表标题行 */
.settings-section-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: var(--spacing-sm);
}

.settings-section-header .settings-section-title {
  margin-bottom: 0;
}

.shortcut-actions {
  display: flex;
  align-items: center;
  gap: var(--spacing-sm);
}

.shortcut-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: var(--spacing-md);
  border-radius: var(--radius-md);
  border: 1px solid var(--border-color);
  transition: border-color var(--transition-fast);
}

.shortcut-item:hover {
  border-color: var(--primary-light);
}

.shortcut-action {
  font-size: 14px;
  color: var(--text-primary);
}

.shortcut-keys {
  display: flex;
  gap: var(--spacing-xs);
}

/* kbd 键帽：Geist 字体前缀 + 变量驱动阴影（禁硬编码色值）；
 * padding 收紧（2px 6px）贴合 12px 字号，消除键帽与文字间的空旷感 */
.shortcut-keys kbd {
  display: inline-block;
  padding: 2px 6px;
  font-size: 12px;
  font-family: 'Geist', 'Consolas', 'Monaco', monospace;
  color: var(--text-primary);
  background: var(--bg-tertiary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-sm);
  box-shadow: 0 1px 0 var(--border-color);
}

.shortcut-keys--editable {
  cursor: pointer;
  padding: var(--spacing-xs) var(--spacing-sm);
  border-radius: var(--radius-sm);
  transition: background var(--transition-fast);
}

/* 侧边栏顺序区：标题行与上方快捷键列表拉开间距，列表复用 shortcut-item 行样式 */
.sidebar-order-header {
  margin-top: var(--spacing-lg);
}

.sidebar-order-list {
  display: flex;
  flex-direction: column;
  gap: var(--spacing-xs);
}

.shortcut-keys--editable:hover {
  background: var(--primary-bg);
}

.shortcut-item--recording {
  border-color: var(--primary-color) !important;
  background: var(--primary-bg);
}

.shortcut-item--fixed .shortcut-keys kbd {
  opacity: 0.7;
}

/* 可自定义快捷键值为空（如「打开个人数据面板」默认不占用固定键）时展示「未设置」
   占位：弱化为说明文案（虚线无底色），与已生效键帽区分；仅显示层兜底，
   点击后仍按原有录制逻辑进入录制态 */
.shortcut-keys .shortcut-unset {
  color: var(--text-tertiary);
  background: transparent;
  border-style: dashed;
  box-shadow: none;
}

.recording-hint {
  color: var(--primary-color);
  font-style: italic;
  background: transparent !important;
  border: none !important;
  box-shadow: none !important;
  animation: blink 1.2s ease-in-out infinite;
}

@keyframes blink {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.4; }
}
</style>

<style>
/* 全局：el-dialog 主题适配（浅色/暗色经 CSS 变量随 resolvedTheme 切换）
 * 圆角 --radius-lg（容器外圈较软，内卡片 --radius-md，外松内紧层级）。
 * class 经 attrs 透传与 .el-dialog 落在同一元素，须用联合选择器，后代选择器匹配不到自身；
 * EP 2.14.5 容器自带 padding，此处归零，防负 margin 抵消 body padding 后仍残留边缘框 */
.el-dialog.settings-dialog {
  padding: 0;
  background: var(--bg-secondary);
  border: 1px solid var(--border-color);
  border-radius: var(--radius-lg);
}

.settings-dialog .el-dialog__header {
  background: var(--bg-secondary);
  border-bottom: 1px solid var(--border-color);
  border-radius: var(--radius-lg) var(--radius-lg) 0 0;
  padding: var(--spacing-md) var(--spacing-lg);
}

.settings-dialog .el-dialog__title {
  color: var(--text-primary);
  font-size: 16px;
  font-weight: 600;
}

.settings-dialog .el-dialog__headerbtn .el-dialog__close {
  color: var(--text-tertiary);
}

.settings-dialog .el-dialog__headerbtn:hover .el-dialog__close {
  color: var(--text-primary);
}

.settings-dialog .el-dialog__body {
  padding: var(--spacing-lg);
}

/* el-overlay 蓝灰着色（禁纯黑）——:has() 仅作用于含 settings-dialog 的遮罩，
 * 不影响其他弹窗；亮色 Slate-900 着色，暗色更深一档 Slate-950 着色 */
.el-overlay:has(.settings-dialog) {
  background-color: rgba(15, 23, 42, 0.5);
}

html.dark .el-overlay:has(.settings-dialog) {
  background-color: rgba(2, 6, 23, 0.6);
}
</style>
