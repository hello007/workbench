# 多层级树形组织既有实现调研（支撑「网址目录」形态决策）

> 调研日期：2026-11-28；方式：CodeGraph context/explore/node/trace + 定点 Grep/Read；**只读**，未修改业务代码。
> 对应任务：`.trellis/tasks/11-28-personal-data-sidebar-web-links/`。
> 用户已裁定：网址目录采用**路径字符串归属**（选项 1），本调研用于确认该形态与本仓既有语义的契合度及可复用资产。

## 1. 结论前置

**「`folder_path` 路径字符串 + 前端虚拟目录树」是与本仓既有「文件夹」语义最契合、改动面最小的形态**：目录节点不落库、由路径集合按 `/` 分段聚合渲染；选中目录即得到路径前缀；筛选走「恰等或 `prefix/`」边界匹配。不要建 `parent_id` 目录实体表，也不要用嵌套 JSON 树。

本仓唯一持久化节点树是素材 `tags.parent_id`（分类语义，多对多绑定），而素材的 `AssetFolderNode` 恰恰是**磁盘 `os.ReadDir` 派生、无 ID、无目录表**（`service/assets_folders.go:63-81`）；`folder_meta(folder_path PK)` / `folder_tags(folder_path,tag_id)` 明确以**路径字符串为目录键**，注释写明「目录无索引行（树为磁盘真实目录派生），路径是目录唯一稳定标识」，并刻意不用嵌套 JSON 以避免悬挂 ID（`service/assets_schema.go:208-235`）。这与用户选定的形态同构。

## 2. file:line 证据表

### 2.1 路径字符串归属的既有先例（最重要）

| 位置 | 内容 |
|---|---|
| `service/assets_schema.go:26-28` | `files.path` 存相对库根正斜杠路径；库根移动/换机后索引仍有效——路径而非 ID 作为归属锚点 |
| `service/assets_schema.go:208-235` | `folder_meta(folder_path PK)` / `folder_tags(folder_path,tag_id)`：目录无实体行，元数据以路径为键；明确不用内嵌 JSON |
| `service/assets_schema.go:129-149` | `split_records(source_rel_path PK, output_dir)`：注释明确「路径键而非 files.id 外键」 |
| `model/assets.go:330-335` | `AssetSearchOptions.FolderPath`：相对路径，`''` = 不筛选，与关键词/标签/facet AND 叠加 |
| `service/assets_db.go:3270-3289` | `assetsFolderFilter{prefix}` / `newAssetsFolderFilter`（`\`→`/`、Trim `/`、空返回 nil）/ `whereClause`：`col = ? OR col LIKE 'prefix/%' ESCAPE '\'` |
| `frontend/src/utils/assetFolder.js:16-19` | 前端同口径 `folderPrefixMatch`（`relPath===folderPath \|\| startsWith(folderPath+'/')`），防 `a` 误命中 `ab/x` |
| `frontend/src/components/FolderTree.vue:213-223` | 根「全部素材」是**前端固定虚拟节点**（`path=''`），后端树不含根——目录无需实体即可呈现树 |
| `service/favorites.go:15-20,28-30,41-62,65-94` | `FavoritesConfig` 扁平 JSON 数组；`normalizeFavoritePath`（`filepath.Clean`）；`Group` 只是单层字符串分组，无 parent_id；上限 100 条 |
| `service/asset_saved_search.go:27-37,49-56,65-112` | 扁平 JSON 清单 + 自增 ID + 重名拒绝 + 整文件原子重写 |

### 2.2 前端可复用组件 / 纯函数

| 位置 | 可复用资产 |
|---|---|
| `frontend/src/components/FolderTree.vue:31-43,192-225` | `el-tree` `node-key="path"` + `:default-expanded-keys` + `:current-node-key`；固定前置根 `{path:'',name:'...'}`；**虚拟目录树最贴合模板** |
| `FolderTree.vue:229-272` | `expandedKeys=ref([''])`、首次全展开 `collectAllPaths`、库切换复位、`onNodeExpand` 增量、`onNodeCollapse` 必须 `nextTick` |
| `FolderTree.vue:274-312` | `syncExpandedKeysFromStore`：「可达展开面」过滤，修复 EP 2.14.5 `default-expanded-keys` 回放 `autoExpandParent=true` 把收起节点弹回的 bug |
| `FolderTree.vue:314-342` | `expandAllFolders` / `collapseAllFolders`：直赋 `store.nodesMap[key].expanded`，统一收口同步 |
| `FolderTree.vue:499-525` | 目录拖拽落点前端防环：`sourcePath===path \|\| path.startsWith(sourcePath+'/')` 拒绝移入自身子树 |
| `frontend/src/utils/branchFileTree.js:27-54` | `buildTree(files)`：**扁平 path 列表 → 目录树**纯函数（按 `/` 分段聚合 Map、目录在前字典序），业务解耦，**可直接用于路径集合派生虚拟目录树** |
| `frontend/src/utils/assetFolder.js:29-44` | `buildFolderCountMap(fileEntries)`：逐段上溯给每个祖先目录累计递归计数 |
| `frontend/src/utils/pathMatch.js:11-13,23-32,42-50,61-66` | `normalizePath`（`\`→`/` + 小写）、`belongsToDir`（完整段边界）、`findOwningDirectory`、`joinRepoPath` |
| `frontend/src/utils/treeTruncate.js:17,20,31-50` | `FILE_TREE_NODE_LIMIT=2000` + NUL 合成 key 哨兵 `truncation-hint`；若单目录网址超 2000 可复用 |
| `frontend/src/components/BranchCompareFileTree.vue:5,47,78` | 自绘递归节点树（不依赖 el-tree），消费 `buildTree` |
| `frontend/src/utils/assetTagTree.js:33-205` | 平铺 parent_id → 树 / 子树闭包 / 落点换算 / 乐观更新（**仅真实节点树形态才需要**） |

### 2.3 真实节点树（备选形态，本任务不采用）

| 位置 | 内容 |
|---|---|
| `service/assets_schema.go:62-67,183-206` | `tags(id,name UNIQUE,color,parent_id)`；v6 迁移加 `sort_order` 并纯 SQL 回填组内连续序号 |
| `service/assets_tags.go:79-110,117-126` | `expandTagEdgesToClosure`（BFS + visited 兜底）、`expandTagDescendants` 筛选级联单点 |
| `service/assets_tags.go:263-320` | `moveTag` 防环主防线：沿 parent 链向上命中自身即拒；`visited` 防存量成环 |
| `service/assets_tags.go:389-430` | `deleteTagTree`：事务内读边集 → 闭包 → 三张绑定表解绑 → 删闭包 |
| `frontend/src/components/AssetTagManagerDialog.vue:85-94,271-284,315-338` | `el-tree draggable` + `:allow-drop` 前端防环、乐观更新失败回滚重拉、删除影响面 N/M |
| 全仓 Grep `parentId\|parent_id\|ParentID` | 仅 20 个文件命中，全部集中在 tags 及其测试；**不存在第二棵持久化 parent_id 树** |

### 2.4 后端路径迁移 / 删除闭包单点

| 位置 | 内容 |
|---|---|
| `service/assets_db.go:826-880` | `replaceFilePaths`：单事务批量 `UPDATE files SET path` + 目录元数据键前缀替换（`substr + length(?)` 处理中文字符数）+ `migrateSplitRecordsTx`；`RowsAffected==0` 上抛防虚报 |
| `service/assets_db.go:883-910` | `stripDirPathPrefix`（`EqualFold` + 目录边界 `/`）/ `migratedRelPath`（新前缀为空时剥 `/` 防拼成绝对路径）——**前缀迁移单点** |
| `service/assets_db.go:765-794,2915-2928,3366-3379` | `listFilesByPathPrefix` / `deleteSplitRecordsByPathPrefix` / `deleteFolderMetaByPathPrefix`：`path = ? OR path LIKE ? ESCAPE '\'` 恰等 + 前缀删除闭包；`escapeLikePattern` 单点转义 |
| `service/assets_folders.go:191-286` | `DeleteAssetFolder`：磁盘递归删 → 前缀列出 → `markFileLost` 软删 → 拆分记录前缀清理 → 目录元数据清理；`force` 二次确认 |
| `service/assets_folders.go:288-388` | `RenameAssetFolder` / `MoveAssetFolder` → `runFolderRelocate`，冲突预检 + 同事务改键 |

### 2.5 明确无现成模块

全仓 Grep `网址|书签|bookmark|UrlRecord` **零命中**：不存在网址记录实体、API、设置项或侧边栏面板，本需求是纯新增模块；可复用的是**模式与工具**，不是现成 API。

## 3. 落地形态映射（路径字符串方案）

| 需求点 | 直接复用 |
|---|---|
| 数据模型 | 每条链接 `Path`（相对根、`/` 分段、正斜杠、`''` = 根），照 `files.path` 口径；顶层对象 JSON `{"links":[...]}` 照 `service/prompt.go` |
| 目录树 | 由 `Path` 集合经 `branchFileTree.buildTree` 或 `buildFolderCountMap` 派生；固定虚拟根「全部网址」`path=''`，对齐 `FolderTree.vue:213-223` |
| 选中/筛选 | 选中 emit `folderPath`；前端 `folderPrefixMatch`、后端等价「恰等或 `prefix/`」边界匹配，禁裸 `startsWith` |
| 展开面 | 全量内存树 → 直赋 `store.nodesMap` + `syncExpandedKeysFromStore`；`onNodeCollapse` 须 `nextTick` |
| 目录重命名/移动 | **本任务不做**；若后续增强，照 `stripDirPathPrefix` + `migratedRelPath` 单事务批量改键（扁平 JSON 场景需自行实现原子写 + 备份，不能直接照搬 SQLite 事务模板） |
| 持久化 | 扁平 JSON 清单（`favorites.go` / `asset_saved_search.go` 形态）+ `util.SaveJSON` 原子写 + 内存归一 |
| 批量导入路径语法 | 每行一条，路径作为可选前缀字段；解析后统一归一（正斜杠、去首尾 `/`、拒绝 NUL/`%`/`_` 等破坏前缀匹配的字符） |

## 4. 风险点

1. **前缀边界口径漂移（最高）**：前端 `folderPrefixMatch` 与后端筛选必须同为「恰等或 `prefix/`」，禁裸 `startsWith`；`'a'` 误命中 `'ab/x'` 是仓内注释反复强调的静默错误。大小写需统一（前端 `normalizePath` 全转小写、后端 `EqualFold`）。
2. **路径分隔符与非法字符**：目录名若允许 `/`、NUL、`\`、`%`、`_`，路径方案直接崩；`treeTruncate.js` 的 NUL 合成 key 依赖「真实路径不含 NUL」。写入前必须统一归一，否则同目录出现多 key。
3. **空目录不可见**：路径集合派生目录树时没有网址的空目录不存在；用户已确认首版不预建空目录，需写进 Out of Scope。
4. **展开面漂移（EP 2.14.5 已踩坑）**：`onNodeCollapse` 必须 `nextTick` 后收口，store 直赋不触发事件，批量展开/收起后必须 `syncExpandedKeysFromStore` 且只收「可达展开面」。
5. **删除语义未定**：删目录时是「保留网址移到根」还是「级联删除」须明确并二次确认；本任务首版可不做目录删除（只做解绑/移出）。
6. **迁移原子性**：若后续做目录重命名，扁平 JSON 整文件重写需自行实现原子写 + 备份，SQLite 事务模板不可直接照搬。
7. **排序缺失**：路径方案没有目录自身 `sort_order`；若 UI 要目录拖拽排序需补「整组连续化重排」语义，首版不做。
8. **计数性能**：`buildFolderCountMap` 是全量内存 O(N×深度)；网址量大需评估；单目录超 2000 项需复用截断哨兵（且哨兵要在选中/右键/快捷键/expandAll 四处过滤）。
9. **无现成网址模块**：新增需同时处理 Wails 绑定三处手同步、`RPCHiddenMethods`（浏览器通道）、设置持久化、面板注册；仓内只有扁平顺序先例，无层级先例。
10. **收藏夹 `Group` 是单层字符串分组**，不可直接当多层级用，且上限 100 条。

## 5. 明确排除的备选

- **真实文件夹节点表（`parent_id`）**：仓内唯一模板 `tags` 是分类标签语义（多对多绑定、节点自带 color/count），不是单归属容器；照搬要新建整套目录 CRUD + 闭包 + 排序 + 防环，成本远高于收益。仅当产品要求「空目录独立存在 / 目录自身可重命名排序打标签 / 目录生命周期独立于网址」时才改走此形态（完整照抄 tags 方案 + 补齐「一条网址只属于一个目录」语义）。
- **嵌套 JSON 树**：仓内唯一嵌套 `children` 只出现在响应 DTO（`AssetFolderNode` / `FileTreeNode`），持久化侧全部扁平；`assets_schema.go:218-220` 明确写了不用内嵌 JSON 的理由（悬挂 ID、额外清扫链路）。
