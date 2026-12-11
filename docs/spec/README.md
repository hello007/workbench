# 规范沉淀（docs/spec/）

> 本目录承接原 `.trellis/spec/` 的项目规范沉淀职能（该目录已于 2026-09-07 废弃移除）。

## 体系用途

存放本项目的**详细规范文档**：跨层契约、接口约定、签名同步规则等需要完整上下文（触发条件、签名对照、错误矩阵、正反示例）才能表达的内容。

## 两级分流规则

| 内容级别 | 沉淀位置 | 判断标准 |
|---|---|---|
| 详细契约 / 主题文档 | `docs/spec/<topic>.md` | 需要多节结构（触发条件、契约、测试要求等）才能说清 |
| 钩子级关键规则 | 项目根 `AGENTS.md`「规范沉淀规则 → 关键规则」清单 | 每个 session 必知；行内 = 规则名 + 单点/禁令钩子 + 新增行指引，附指向本目录详细文档的链接 |

### 分档细则（钩子级关键规则行）

权威口径在 `AGENTS.md`「规范沉淀规则」第 2 条，本节为细则登记：

* **两档上限**（整行字符数，python `len()` UTF-8 码点，含文档列约 50 字符链接开销）：普通行 ≤250；钩子密集行（钩子 ≥7 个）与分期/合并行 ≤350
* **下沉判据**：「下次写代码要照着做的」（禁令、单点函数名、错误码、同步点位）留行内；「为什么/怎么踩的」（机理、日期、事故经过、签名演变史）下沉本目录对应文档
* **超限处置**：沉淀时新行超上限，当场把超出细节下沉 `docs/spec/` 再回写钩子，**禁先落行后治理**
* **现存行归属**（2026-10-28 全表瘦身 cd5e7e2 后；2026-10-29 hook-audit 实测）：60 数据行中 26 行为普通行（≤250），34 行为钩子密集行（钩子 ≥7，251-350 区间），零超 350——本条为该批行的显式口径承认，后续治理无口径争议
* 口径沿革：上任务曾用三档口径（A≤250/B≤200/C≤350，见归档任务 10-28-claude-md Q1 ADR），执行中 B/A 区分度低、C 档定义不含钩子密集行，2026-10-29 起以上述两档口径为唯一权威

执行 trellis 工作流 Phase 3.3（`trellis-update-spec`）时按上述规则分流写入，**禁止写入 `.trellis/spec/`**（该目录已废弃）。

## 文件索引

|文档|说明|
|---|---|
|[cross-layer-contracts.md](cross-layer-contracts.md)|Wails 绑定同步契约：App 方法签名变更须手动同步 `frontend/wailsjs/` 三处（App.js / App.d.ts / models.ts）；文件预览/保存的编码契约（UTF-8 / GBK）；Wails 事件多组件共听闭包注销（禁 EventsOff 全局移除）；崩溃恢复 UI 状态快照 `data/session.json`（TerminalSnapshot 指针字段 / Load 损坏降级）；新增/修改设置段双单点（EnsureAllDefaults + PrivateCopy）checklist|
|[test-coverage-gate.md](test-coverage-gate.md)|测试覆盖率分层门禁：后端 model/server ≥80% + service ≥76% 基线 + util ≥40% 排除 pty_windows.go + 主包不设门禁；前端 ≥70% 硬失败 exclude wailsjs；CI 脚本 scripts/coverage-check.sh 契约|
|[test-stability.md](test-stability.md)|测试稳定性规范（Flaky 规避）：依赖文件系统 mtime 时序判失效的测试在 NTFS 上 flaky，改注入陈旧缓存（modTime 明确落后）驱动失效分支，不用 time.Sleep；§8 前端重链路用例在 v8 插桩下耗时放大，用用例级超时 + 显式轮询参数兜底；§9 E2E 与 go test 并发：E2E 构建产物/工件落 `.` 前缀目录（Go 展开 `./...` 跳过），禁复用 `dist`/`test-results`，chat `started` 先于 `output`|
|[data-atomic-write.md](data-atomic-write.md)|data JSON 落盘原子写契约：全部 data JSON 持久化必须走 `util.SaveJSON`（CreateTemp 同目录 temp → fsync → os.Rename 替换，Windows 为 MoveFileEx REPLACE_EXISTING），禁新增 os.WriteFile 直写与自建 temp+rename（saveChatJSON/atomicWriteConfig 已收敛委托）；崩溃残留 `.<目标名>.tmp-*` 点文件无害不自动清扫；原子写不解决整体覆盖丢数据（last-writer-wins），手改 data 文件前仍须关 workbench.exe；损坏留底统一 `util.BackupCorruptFile` 按内容摘要命名 `<路径>.bak.<SHA-256 前 12 位>`（同内容恒一份，损坏留底禁时间戳命名、写前保险不适用；留底为原始字节非主数据持久化，直接 os.WriteFile 属 SaveJSON 强制口径的豁免）|
|[app-services-assembly.md](app-services-assembly.md)|AppServices 装配范式：`NewAppServices` 集中装配 + App 内嵌 `*AppServices` 字段提升保 133 委托方法与 Wails 绑定零 diff；AppServices 须在 package main；构造与生命周期副作用分离；新增 service 改动点 2 处|
|[logging-and-errors.md](logging-and-errors.md)|日志与错误处理规范：后端 slog + lumberjack 落盘 `data/logs/app.log`（禁 println）；AppError + Wails ErrorFormatter 结构化 error 跨层传递（源码核实 `CallbackMessage.Err any`）；前端 handleError 按 code 分流；新增错误码同步三处；Git 操作取消链路（util 层 ctx 变体 API、service 取消注册表模式、覆盖清单、锁残留探测 §9）；审计事件表与留存多档轮转链（§8/§8.1/§8.2）|
|[e2e-testing.md](e2e-testing.md)|E2E 测试规范（方案 C 混合架构）：前端 Playwright E2E（vite preview web 版 + mock Wails 后端，fixtures 注入）+ 后端 Go 集成测试（`//go:build integration` 标签隔离）；mock 单一数据源 `src/test/wails-mock-defaults.js`；`wailsjs/` 不入库，CI 须先 `wails generate module` 再 build|
|[perf-baseline.md](perf-baseline.md)|性能基线（v1.4 PR1）：Go benchmark（FileTree/ScanGitRepos/NewAppServices ns/op+B/op+allocs）+ 前端 bundle 体积（chunk 分布）+ MemStats 快照 + GUI 冷启动占位；PR4 优化前后对比的唯一数据依据；benchmark 不纳入覆盖率门禁；前端内存量化（§15 含文件树 2000 节点截断 §15.6）与驻留面（§16 含 FileDiffDialog 关闭释放双时机 §16.5）；soak/泄漏测试（§13/§14）；测试基建辅助 util/testutil 单一数据源（§17）；统计类派生聚合缓存两入口联动失效（§18）；素材拆分 replace 索引规模实测（§19.1，1208 页档）|
|[security-scan.md](security-scan.md)|安全扫描（v1.4 PR1）：govulncheck（Go 调用链分析）+ npm audit（官方 registry 绕过 npmmirror）；CI security job `continue-on-error` 不阻塞 PR；已知漏洞清单（xlsx 无补丁接受风险、go-git/go-billy/x/net/标准库已修复、npm undici high 已修复 §5.5、dev-only moderate 已出清 §5.6）；go.mod `toolchain` directive 与标准库漏洞修复|
|[ai-structured-output.md](ai-structured-output.md)|AI 结构化输出契约（v1.5 AI epic PR1）：claude CLI `--json-schema` tool use 强制结构化，与自由文本 result 解耦；`AiFunction.OutputSchema` → `buildClaudeArgs` → `parseStreamLine` 提取 structured_output → `AiTaskRunResult/AiTaskState.StructuredOutput` 透传前端只渲染不解析；纯 prompt skill 模式（Command 空 + PromptTemplate 驱动，validateFunctions 放宽）|
|[design-tokens.md](design-tokens.md)|设计令牌体系（v1.6 视觉现代化）：双主题变量分层（:root 亮/html.dark 暗，非颜色变量不重复声明）；主色改须同步 Element Plus `--el-color-primary` 派生（light-3~9 实色阶，暗色 light-9 用 rgba 透明度）否则组件割裂；冷暖灰统一蓝灰 Slate 色相禁混；阴影禁纯黑须带背景色相；`--terminal-bg` 须与 `useTerminal.js` LIGHT/DARK_TERMINAL_THEME.background 严格一致（改背景色不动终端）；Geist 四字重梯度 + font-display:swap + fallback 链|
|[frontend-visual-conventions.md](frontend-visual-conventions.md)|前端页面风格开发规范（v1.6 视觉现代化，与 design-tokens 互补）：配色按语义选色（primary/success/warning/danger/info）+ 蓝灰三档中性色阶（bg/text/border）；VSCode 式三列布局（ActivityBar 48px + FileTreePanel + ContentPanel）+ 面板 nav+content 二分；组件视觉模式（nav active 左侧指示条 `left:0` 防 overflow 裁剪禁负 left、卡片 hover `--shadow-sm`→`--shadow-md` 层级、section-title 字重梯度 h1-h3 600/`-0.01em` + h4-h6 500、kbd Geist 字体族、行内 style 禁用迁语义类）；四档间距/圆角内紧外松就近归并；弹窗 `min(像素,视口比例)` 响应式尺寸分档（设置 960×620、命令面板 720×480、小弹窗 420-600）；本文指南层引用变量名不重述取值|
|[confirm-dialog.md](confirm-dialog.md)|确认型弹框消费契约（EP 2.14.5 升级回归排查沉淀）：ElMessageBox.confirm 消费链三形态分类学（递归恒弹仅素材导出 runExport/顺序两段如 Obsidian 注册链与删除会话/单次确认）；EP 2.14 起 message-box 关闭后实例驻留 DOM + 关闭动画期重开正常（2.13.7 曾异常 reject）——E2E 递归/两段链须 `.first()`/`.last()` 或 `:visible`+`filter(hasText)`，裸选择器仅单次链安全；mock 是文件级 vi.mock('element-plus')（setup.js 仅 mock Wails）；同构组件无共享单点须各补守护且断言面拉齐；EP 再升级排查方法论（vitest 屏蔽面/E2E 真实暴露面/真机）|
|[browser-channel.md](browser-channel.md)|浏览器访问通道契约（v1.7 浏览器模式 epic）：service 层事件唯一出口 EventSink（wailsEventSink/WSHub/multicastSink 三实现 + sinkHolder 切换防竞态）；/api/rpc reflect 翻译层协议与 E_RPC_* 错误矩阵；WS 帧格式与升级前认证；token 三通道与热轮换语义；polyfill 注入时序（wrapper 调用时才解引用 window.go）；serve 模式 wailsRuntimeUnavailable 守卫（runtime.EventsEmit/对话框对非 Wails ctx 会 log.Fatalf 杀进程）|
|[terminal-multi-session.md](terminal-multi-session.md)|终端多会话契约（v1.7 终端优化 epic）：xterm 多实例（禁重挂载、隐藏容器 fit 静默失败、激活 refit、EventsOn 闭包注销）；tab 状态与实例分离（MAX_TERMINAL_TABS=8 前端单一来源）；快照 v2 多 tab 归一化（WorkDir 兼容降级、幂等、置空防复写）；Vue watch 多源引用比较陷阱（getter 投影）；全屏 z-index 层级表 1500 + fullscreen⇒visible 不变式 + ESC 冒泡过滤；外观设置热更契约（el-input-number 必带 :value-on-clear）|
|[process-management.md](process-management.md)|进程管理契约（工具箱「进程管理」）：三个 Wails 方法签名与 `mode` 禁用具名 string（MISSING_EXPORT 坑）；`IsSelf`/`IsSystem` 后端填充前端只消费；自我保护三层且**判据只用 PID**（E2E 改名 workbench-e2e.exe 致进程名判据失效）；**Windows 优雅停止能否生效取决于目标进程是否响应、无法按「有无窗口」预判**（本机实测 ping 响应退出 / cmd /k 拒绝且存活，推翻常见结论），故统一「发请求 → 5s 轮询实测存活 → 未退转强杀」，`SUCCESS` 只代表信号送达不等于已退出；默认视图状态无法识别时保守保留防中文系统空列表；netstat/tasklist 解析三硬约束 + 失败须拼 stderr + 终止命令必带超时|
|[pptx-split.md](pptx-split.md)|PPT 按页拆分契约（工具箱「PPT 拆分」）：纯 Go OOXML 最小编辑集（sldIdLst/rels/Content_Types/删 slide+notesSlide/剥离 custShowLst+extLst/跨页链接清理）与页序三跳映射（slide 文件名 ≠ 页序）；XML 编辑用「解析定位 + 字节删除」禁 Encoder 重序列化（保真度）；OPC 关系 Target 相对关系源 part 目录（非 `_rels/` 目录，实测踩坑）；取消复用 E_GIT_CANCELLED 不新增错误码；事件 `pptx-split:*` 仅 PptSplitDialog 监听（右键入口 Promise 直返规避共听面）；fixture 程序化构造禁依赖本机 Office|
|[assets-management.md](assets-management.md)|素材管理契约（侧边栏「素材管理」）：SQLite 只用 modernc.org/sqlite 纯 Go 零 CGO；FTS5 中文检索五契约（切分同源 splitFtsText 单点、detail=full 必须保留、standalone 表事务双写、trigram 禁用——2 字词静默 0 命中、弃 snippet() 改原文窗口）；单连接池自锁坑（SetMaxOpenConns(1) 下 rows 未 Close 再查 = 永久死锁）；FTS rowid 编码（文件 +id/幻灯片 -id）；派生产物排除按真实拆分布局 `<源文件名>/<源文件名>-NN.pptx` 同名文件夹判定（禁凭空目录名）；user_version 迁移 + Go 回填；事件 assets-scan:* 带 libraryId；standalone FTS 表不支持 'delete-all' 命令|
|[pptx-merge.md](pptx-merge.md)|多源页合并导出与素材购物栏契约（素材管理「购物栏」）：基底注入式合并（基底 = 清单首项源文件，母版/版式/主题整链注入等价「保留源格式」）；三重冲突消解（part 名分配器 / rId 递增 / sldId≥256 与 sldMasterId≥2147483648 两数字命名空间独立）；**sldId/sldMasterId 数字 id 解析禁 `xml:"id,attr"` 结构体标签**（恒命中 r:id，须按属性 Name.Space 精确解析）；XML 编辑「解析定位 + 字节编辑」；购物栏存储 data/asset_cart.json（条目键三处同构、stale 探测不预剔除、导出互斥 E_CART_EXPORT_IN_PROGRESS）、取消复用 E_GIT_CANCELLED、事件 assets-cart:export-*；MVP 边界（备注页剔除/嵌入字体剥离/尺寸混排不缩放仅 warning）|
|[go-git-deprecation.md](go-git-deprecation.md)|go-git 依赖出清契约（2026-10-21）：go-git/go-billy/gcfg 依赖链整体移除（v6 仅 beta 不升级）；`util.ResolveHead` 统一 HEAD 元数据解析（unborn 不报错由调用方分流）；`repoHasRemote` 手写 .git/config 解析对齐 go-git v5.19.2 三口径（`[remote "name"]` 子段计数不要求 url、裸 `[remote]` 段不计、**PlainOpen 默认不展开 commondir**——worktree 判 false）；refs 枚举走 `git for-each-ref`；**禁重新引入 go-git**|
|[frontend-dep-upgrade.md](frontend-dep-upgrade.md)|前端依赖分档钳制与升级 SOP（EP caret 漂移治理）：39 顶层依赖四档（exact 仅 element-plus 全家 / tilde 运行时 UI 面锁 minor 放 patch / caret 工具链 / url tarball）；CI 一致性检查 `scripts/check-dep-consistency.mjs`（ci.yml 步骤 2.5，未登记新依赖即失败强制归类，--selftest 注入漂移自证）；升级后必跑面（vitest 全量 + E2E 全量 + 确认弹框哨兵 5 spec + npm audit）；EP 升级 3.4 专项联动 confirm-dialog.md 排查方法论|
|[mermaid-rendering.md](mermaid-rendering.md)|mermaid 渲染契约（markdown 预览，v12 升级沉淀）：消费面锁定 `import('mermaid')` 包说明符 + initialize 五键（startOnLoad/securityLevel/layout/look/theme）+ `run({nodes, suppressErrors:true})`；v12 视觉保持双键 `layout:'dagre'`+`look:'classic'`（去键即吃 ELK/redux 新观感，ELK 1.46MB chunk 永不触发）；engines node>=22.12（CI 4 处 node 22，不得再降）；E2E mock 坑（PreviewFile 覆盖必含 `kind:'text'`，缺则静默走 CodeMirror 文本分支）；katex 链 audit 清零线与 security-scan.md 联动|
|[ai-chat-service.md](ai-chat-service.md)|AI 对话服务契约（ChatService）：chat-task:* 事件流与 ai-task:* 隔离；data/ai_chat/ 存储布局（索引与消息分离 + 损坏降级）；--resume 链路 session_id 回写；同会话串行保护（E_CHAT_IN_PROGRESS）；processFactory 注入点（多 CLI 扩展位）；assistant 回复在 done 事件前落盘；选择题走 chat-question 块契约（headless AskUserQuestion 被 CLI 自动应答须 `--disallowedTools` 禁用 + 首轮声明注入，声明不进落盘消息，前端 fence 渲染分流）；chat spawn `--permission-mode` 恒传（省略参数让 CLI 继承用户全局 settings `permissions.defaultMode`，审批协议被静默绕过，「默认」也显式传 default + 空串归一）；P2 能力字段契约收口：`chatCliCapabilitiesFor` 为能力唯一来源，语义为本仓已接入而非 CLI 原生能力，字段缺省等价全 false，ACP initialize 握手延后/条件触发|
|[assets-thumbs-com.md](assets-thumbs-com.md)|素材缩略图 COM 队列契约（assets-thumbs）：STA 专用 goroutine（LockOSThread + CoInitializeEx S_FALSE 放行）；Presentations/Slides 是属性须 GetProperty；超时唯一解=杀自启 COM 服务器进程（进程集合 {powerpnt.exe, wpp.exe}——WPS 接管形态，禁 taskkill /IM 全杀）；`jr.Result` 缓冲 1 恰一次写回；CreateInstance 0x8001010A 重试 5×1s；缓存键 `<fileID>-<3位页>.png`（slides.id 禁用）；跳转零可见双根因（owned PIDs 持久化识别崩溃残留 + WPS 应用级默认不可见须显式 Visible=msoTrue）；Export 瞬态重试与 Discard 重建落定等待；Export 目标路径必须绝对；设置段与前端消费（§9：AppSettings.assets 五项、GetAssetThumb 直拼 data URI、分辨率变更清档链、失败收集双复位、RetryAssetThumb 越界遏制、设置弹窗失败禁保存）|
|[linux-platform.md](linux-platform.md)|Linux 支持契约：Wails 桌面构建须 `-tags webkit2_41`（Ubuntu 24.04 移除 webkit2gtk-4.0）；无标签时桌面前端 CGO 不进依赖图；平台抽象选型（编译期双文件 / 运行时 GOOS 分支 / 纯逻辑抽无 tag 文件双侧同测）；自更新 Linux 资产名与 release.yml 打包名严格一致；build/ gitignore 白名单放行；测试平台断言拆 `_windows_test.go`/`_linux_test.go` 禁共享；前端 shell/目录兜底禁 'powershell'、'C:\\' 字面量统一走 settings store|
|[pptx-preview.md](pptx-preview.md)|pptx 文件树预览契约（COM 转 PDF + pdfjs viewer）：转换任务排进 assets-thumbs 既有 STA worker（禁建第二 COM 队列——双队列进程快照 diff 互杀）；失败/超时路径必须 Discard() 置脏；复用用户已开实例禁 SaveAs（走 ExportAsFixedFormat 发布语义），自启实例 SaveAs(32) 失败回退；缓存 data/pptx_preview_pdf/ 键=srcPath+size+mtime、LRU 512MB；在途防抖 chan 缓冲 1；前端代次守卫 + 卸载复位转换态；dev 模式 Vite SPA fallback 吞 /preview-pdf——vite.config.js 前置中间件提前 404 触发 Wails dev 回退（新增同源路由须同步加前缀判定）；隐藏页不导出/视频海报帧为预期行为|
|[branch-compare.md](branch-compare.md)|分支对比契约（侧边栏「分支对比」，移植 git-branch-compare 算法）：4 只读绑定与方向语义（文件树 diff 为 A→B）；配对在后端（贪心一配一 hash→patch-id→归一化 subject）；patch-id 管道 `log -p \| patch-id --stable` 走 `ExecutePipeline`（专用 2min 超时、失败降级不阻塞）；本服务 git 命令必带 UTF-8 `-c` 前缀（GitCommand 不默认带）；日志解析 %x00/%x01 范式；只读不抢 tryLockRepo、零新增错误码；diff 解析复用抽取后的 utils/diffParse.js|
|[stash-management.md](stash-management.md)|Stash 管理契约（Git 签页「Stash」tab）：pop/apply 冲突判定走 porcelain 未合并八态（DD/AU/UD/UA/DU/DA/UU/AA）非 stderr 文案解析；冲突详情须 `ExecuteWithCodesAndStderr`（白名单命中只回 stdout，CONFLICT 行走 stderr，util runFull 收口）；域内 git 调用全带 utf8Prefix（含 status，中文名否则八进制转义）；`On <branch>:` 主题无 SHA 段（-m 自定义正确形态）；变更类同 Commit 先例 tryLockRepo 不注册取消；autocrlf 下恢复内容断言须 CRLF 归一|
|[file-level-history.md](file-level-history.md)|文件级提交历史契约（文件树右键「查看历史」）：`GetFileCommitHistory(fileAbsPath, limit, offset)` 文件绝对路径单参数自包含（内部 FindGitRoot + Rel 换算）；`:(literal)` pathspec 禁 glob 解释（文件名可含元字符）；`pathAtCommit` 是 diff 查看的正确 pathspec（--follow 旧段路径漂移）；分页 = 返回满 limit 条即有下一页；FileHistoryDialog watch immediate + 关闭双时机（@closed + loadSeq 代次守卫）；解析 fail-soft（列表场景跳过+Warn）与 commit_history_cli fail-fast 的取舍边界|
|[temp-todo.md](temp-todo.md)|临时待办契约（侧边栏「临时待办」）：数据模型 `TempTodo`/`TempTodoDraft` 与 `data/temp_todos.json` 原子写；导出格式（`- HH:MM 正文  #标签`、两空格续行、`（已完成 HH:MM）`）；导入解析单点 `parseTempTodoMarkdown`（行识别矩阵、文件名日期 + 未来时刻钳制、去空白全等去重、重复开关）；`AddMany` 一次落盘失败整批回滚；入口仅桌面模式，`AddTempTodos` 不进 `RPCHiddenMethods`；编辑入口统一聚焦正文末尾、`Ctrl/Cmd+S` 保存、`ESC` 取消编辑|
|[conflict-resolve-inapp.md](conflict-resolve-inapp.md)|内嵌冲突解决契约（合并/变基/拣选冲突面板第一期）：3 绑定（选边/读内容/按原编码写回）；变更类走 tryLockRepo + 冲突列表成员校验前置；`isSafeRelativePath` 故意从严拒 `..`/冒号；**标记解析行尾 `\r` 必须逐字节保留**（CRLF 往返回归测试锁死）+ 块间 `lead` 上下文行；rebase 冲突 ours/theirs 语义反转 UI 须带提示；GBK 683KB-1MB 读写字限缝隙已知接受；冲突动线三触发点（选仓/单仓拉取/批量更新）切 tab + 红点角标|
|[terminal-chat-link.md](terminal-chat-link.md)|AI 对话 × 终端联动契约（代码块「在终端执行」）：后端零改动，链路 AiChatPanel→uiStore 信箱（seq 单调递增防去重、消费即清空）→TerminalPanel 直调 WriteTerminalInput；**命令结尾禁带换行**（=自动回车）且取 pre code textContent（勿存 data 属性）；事件委托分流顺序 chat-question→cmd-run→链接；时序三态（未就绪补偿/无 tab 新建/进程死重启重试）；fence 渲染形态锚点与 renderMsgMarkdown 替换、spec 整串断言三方联动|
|[aggregated-workspace.md](aggregated-workspace.md)|聚合视图（虚拟工作区）契约：收藏目录平铺的虚拟根 + 后端 `GetAggregatedRootNodes` 一次收口存在性判定与 git 徽标；`FileTreeNode.Missing` 失效占位（禁静默丢弃，文件类收藏跳过）；聚合树状态 key `treeState:__aggregated__` 与普通树隔离；筛选作用域聚合模式**不回退工作目录**（未点击目录即不拉取）、展开回溯按最长前缀收藏根；收藏增删后 `refreshAggregatedRoot` 重建根层；「设为工作目录」四步编排（复用/新增目录 → 退出聚合 → 切目录 → 定位）；`RPCHiddenMethods` 与 deepCopyNode 同步义务|
|[url-opening.md](url-opening.md)|外链打开出口单点 ADR（2026-11-05）：http(s) 外链禁 `window.open`/`location.href`（Wails WebView2 下内嵌导航不经系统 shell），唯一出口 `runtime.BrowserOpenURL` + 出口函数内 http(s) 前置校验；serve 桥 transport/events.js 属出口实现豁免；vscode:// 深链（CommandPalette）为已知待收口例外；仓内四先例（AiChatPanel/GitInfo/FilePreviewRenderer/useTerminal）与单测 stub 范式|
|[el-tree-expand-state.md](el-tree-expand-state.md)|el-tree 展开面维护契约：`FolderTree.syncExpandedKeysFromStore` 单点为可达展开面过滤（收起须连带剔除其展开中子孙，防 EP `default-expanded-keys` 回放祖先链翻回；收起须 `nextTick`，EP 事件早于落值）；批量展开/收起禁直改 `expandedKeys`，须经 `store.nodesMap` 并统一回写；展开/收起行为断言禁自造 el-tree 桩（假绿），须真实 EP mount|
|[prompt-library.md](prompt-library.md)|提示词管理契约（侧边栏「提示词」）：`Prompt` 模型与 `data/prompts.json` 原子写（标题/正文必填、100/20000 rune 上限、加载剔除脏条目）；占位符 `{{名称}}` / `{{名称:默认值}}` 宽松单行规则（名称≤30 码点、默认值≤200 码点、均不含花括号与换行，以首个半角冒号分隔；同名以首次定义为准、去重全部替换、三级回退：填写值→默认值→保留原样、不做转义）与前端单点 `utils/promptPlaceholders.js`（parsePlaceholder / extractPlaceholderDefs / applyPlaceholders）及 Go `renderPrompt` / `BuildStagePrompt` 同语义；复制两出口与失败保持弹窗；新增侧边栏面板六处同步清单（第 10 项起无 `Alt+数字` 固定映射，tooltip 禁拼 `Alt+N`）；编辑弹窗聚焦标题末尾、`Ctrl/Cmd+S` 保存、关闭复位草稿|
|[dashboard-metrics.md](dashboard-metrics.md)|个人数据看板指标口径契约（T0 锁定组合 A，T3 扩展五档）：主看板 5 模块 M1 待收尾仓库 / M2 久未推进仓库（默认 7 天可调）/ M3 待办积压 / M4 AI 成本 / M5 AI 成功率（canceled 不进分母）；M1–M3 快照/全量不加时间范围，控件仅覆盖 M4/M5 五档 今日/本周/近7/30/90（自然日边界、默认本周、无365），`AIOverview` 纯增量 `RangeKey`+`Selected` 且前端只读 `ai.selected`；失败态快照不复用 TTL、AI 90 天/2000 条保留上限常显、behind 标上次 fetch 近似；§10 为 T3 跨层 code-spec（签名/错误矩阵/测试断言点）|
|[overview-open-tracking.md](overview-open-tracking.md)|概览面板主动打开埋点（T4 门槛取证）：`RecordOverviewOpen` 白名单三档单点、`overviewEntrySource` 消费即清、`data/overview_opens.log` 独立 O_APPEND JSONL 禁复用 `AuditLogger`、双通道同文件、判定日只读不新增 RPC 出口；含七节 code-spec 与测试断言点|
|[web-links.md](web-links.md)|网页地址缓存契约（侧边栏「个人数据」）：`WebLink` 全字段与 `data/web_links.json` 原子写（含显式目录 `folders`，`schemaVersion` 保持 1、旧 0/1 兼容）、损坏留底、写路径失败回滚；六个单点（normalizeWebLinkURL / mergeWebLinks / rewriteWebLinkPath / webLinkPathBoundaryMatch / buildWebLinkFolderCountMap / openWebLink）+ 目录清单三 Go 单点（webLinkFolderExists / mergeWebLinkFolders / rewriteWebLinkFolderPaths）；13 个 App 方法、`wailsjs` 三处手同步禁令、8 个 `E_WEB_LINK_*` 四处同步、`AppServices` 两处装配；显式目录创建/删除守卫/改键同步防幽灵目录、`el-autocomplete` 路径候选（禁 `el-select allow-create`）、5 弹窗 `@opened` 聚焦（禁 `@open`）；决策 12 全量开放与父任务隐私约定差异（供父任务复核）；Go 只做文本进出，前端按 `isBrowserChannel()` 分流导入导出（浏览器禁原生对话框、禁裸 atob）；`Ctrl+Alt+W` 速开先消费返回值再记录；九项已接受边界（另两项审核后已修复并移入 §10 验证矩阵）与 T4 后续 PR|

## 新增文档约定

- 命名：`<topic>.md`，topic 用英文小写连字符（如 `cross-layer-contracts.md`）
- 每个文档聚焦一个主题，标题下加一段摘要说明适用范围
- 新增后须同步更新本 README 的文件索引表，并在 `AGENTS.md`「关键规则」清单补充对应的一句话入口（如有必要）

---

**迁移记录：** 2026-09-07 自 `.trellis/spec/backend/cross-layer-contracts.md` 经 `git mv` 迁入（保留 git 历史）；原 `.trellis/spec/` 下空模板与通用 guides 一并删除。

**最后更新：** 2026-11-29
