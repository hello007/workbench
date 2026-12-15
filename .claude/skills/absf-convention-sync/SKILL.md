---
name: absf-convention-sync
description: "扫描 docs/agent-resources/conventions/ 下的约定文件，基于 frontmatter 和正文语义，通过三层递进（targets 映射 → 语义推断 → 项目结构收窄）精确生成规则路径，统一派生所有产物：Claude Code rules 指针（.claude/rules/）和 OpenCodeReview 评审规则（.opencodereview/rule.json）。缺少 frontmatter 的文件会自动检测并提示修补。新增 convention 文件自动被发现，无需修改 skill。当修改、新增、删除约定文件后，或提交前需要同步规则派生物时使用；convention 变更后必须执行一次以保持 rules 和 OCR 规则与约定同步。调用名：项目级技能，名称裸写（如 absf-convention-sync），不加插件前缀。"
argument-hint: "[--rules | --ocr]  默认全量生成"
---

# absf-convention-sync：约定同步器

扫描 `docs/agent-resources/conventions/` 目录下的所有约定文件，读取 frontmatter 元数据和正文内容，统一生成两类派生物：

1. **Claude Code rules 指针** → `.claude/rules/*.md`
2. **OpenCodeReview 评审规则** → `.opencodereview/rule.json`

> **平台说明**：DeepSeek Harness（DSH）没有 rules 机制，DSH 目标只生成 `.opencodereview/rule.json`；下文所有 `.claude/rules/` 示例仅适用于 Claude Code 目标。双平台项目按 Claude 目标生成即可。

**新增约定不需要改 skill**——新建或修改 convention 文件（带好 frontmatter）后，重新执行本 skill 即可。

**参数**：
- 无参数：同时生成两类产物
- `--rules`：只生成 Claude rules 指针
- `--ocr`：只生成 OCR rule.json

---

## 一、frontmatter 规范

每个 convention 文件开头必须有 YAML frontmatter：

```markdown
---
title: <文档标题>
scope: [<范围标签数组>]
targets: [<代码对象类型数组>]
---
```

| 字段 | 说明 |
|------|------|
| `title` | 文档标题，用于生成指针标题和规则名称 |
| `scope` | 适用范围标签，用于语义分类和检索过滤 |
| `targets` | 适用的代码对象类型（小写），**编译为 glob 路径映射** |

> frontmatter 是通用元数据，不绑定任何单一工具。两类产物都从它推导而来。
> 老项目缺少 frontmatter？同步过程中会自动检测并提示修补，详见 `references/frontmatter-repair.md`。

---

## 二、三层递进式路径生成

路径生成不是简单的 targets → glob 查表，而是**三层递进、逐层精确**：

```
第一层：targets 标签映射（粗分类 · 基础兜底）
    ↓
第二层：正文语义推断（精确定位 · 根据内容调整）
    ↓
第三层：项目结构收窄（落地到实际路径 · 结合项目扫描）
```

每一层都在上一层的基础上做收窄或修正，上一层失败时 fallback 到更上层结果。

### 第一层：targets 标签映射（基础兜底）

将 frontmatter 中的 `targets` 标签按技术栈映射为默认 glob 路径。这是最基础的一层，保证有路径可用。

完整映射表见 `references/targets-mapping.md`。

**核心映射（摘要）**：

| 类别 | 关键 targets | 典型 glob |
|------|-------------|----------|
| Java 通用 | `java` | `**/*.java` |
| Controller | `controller` | `**/*Controller.java` |
| Service | `service` | `**/*Service.java` |
| 持久化 | `mapper`, `repository`, `entity`, `xml` | `**/*Mapper.java` 等 |
| 数据对象 | `dto`, `vo`, `bo`, `req`, `resp`, `do` | `**/*DTO.java` 等 |
| 公共组件 | `exception`, `enums`, `util`, `constant`, `converter` | `**/*Exception.java` 等 |
| 配置 | `config`, `properties` | `**/*Config*.java` |
| 测试 | `test` | `**/src/test/java/**/*.java`（Java）/ `**/*.{test,spec}.{ts,js,vue}`（前端） |
| 构建 | `pom`, `module` / `package.json` | `**/pom.xml` / `**/package.json` |
| TypeScript | `ts` | `**/*.ts` |
| Vue 组件 | `vue`, `component`, `view`, `layout` | `**/*.vue` 等 |
| 状态管理 | `store`, `composable` | `**/stores/**/*.ts` 等 |
| API / 路由 | `api`, `router` | `**/api/**/*.ts` 等 |
| 类型 | `types`, `util`, `hook`, `directive` | `**/types/**/*.ts` 等 |
| 文档 | `docs` | `**/docs-wiki/**/*.md` |

### 第二层：正文语义推断（精确定位）

读取 convention 正文内容，根据关键词和技术特征，对第一层的 glob 做调整。常见调整模式：

**Java / Spring Boot 侧**：

| 正文关键词 | 调整动作 |
|-----------|---------|
| MyBatis-Plus / BaseMapper / LambdaQuery | `mapper` 保留，`repository` 降级（并入 mapper），排除 `dao` |
| JPA / Spring Data JPA / @Entity | `repository` 保留，`mapper` 降级，排除 `xml` |
| DDD / 领域驱动 / 聚合根 / 值对象 | 增加 `domain-object`、`bo` 相关路径 |
| 异常处理 / 错误码 / BusinessException | 增加 `exception`、`enums`（错误码枚举）路径 |
| RESTful / @RestController / 接口设计 | `controller` 保留，增加 `dto`、`req`、`resp` 路径 |
| 事务 / @Transactional / 事务边界 | 聚焦到 `service`，排除 controller 和 mapper |
| 配置 / @Configuration / @Value | 聚焦到 `config`、`properties`、`yml`/`yaml` 配置文件 |
| 工具类 / 工具方法 | 聚焦到 `util`、`constant` |
| 设计模式 / 策略 / 工厂 / 模板 | 增加对应模式类后缀（`*Strategy`、`*Factory` 等） |

**前端 / Vue 侧**：

| 正文关键词 | 调整动作 |
|-----------|---------|
| Pinia / Vuex / 状态管理 | 聚焦到 `store` |
| Composable / 组合式函数 / 复用逻辑 | 聚焦到 `composable`、`hook` |
| 组件 / Props / Emit / SFC | 聚焦到 `vue`、`component` |
| 页面 / 路由 / 视图 | 增加 `view`、`layout`、`router` 路径 |
| 类型定义 / 接口 / 泛型 | 增加 `types` 路径 |
| 样式 / CSS / SCSS / 样式隔离 | 增加 `style` 路径 |
| 网络请求 / Axios / Fetch / 拦截器 | 聚焦到 `api` |
| 错误处理 / 异常捕获 / 降级 | 聚焦到 `api`、`vue`（全局 errorHandler） |

> **调整原则**：只收窄不放宽（或精确替换），不会凭空增加 convention 正文中没有依据的路径。调整后路径数量可能变多（拆分更细），但每条的覆盖范围更精确。

### 第三层：项目结构收窄（落地到实际路径）

扫描目标项目的实际目录结构，把第二层的 glob 进一步收窄到项目中真实存在的路径。

**常见收窄方式**：

1. **包路径收窄**：识别项目 Java 包前缀（如 `com.abc.order`），把 `**/*Service.java` 收窄为 `**/com/abc/**/service/**/*Service.java`
2. **模块路径收窄**：识别多模块项目的模块名，按模块分布收窄路径
3. **目录命名收窄**：前端项目组件放 `components/` 还是 `src/components/`，API 层叫 `api/` 还是 `services/`，对齐实际命名
4. **命名后缀收窄**：项目 DTO 实际叫 `*DTO` 还是 `*Req`/`*Resp`，调整 glob 后缀
5. **单模块 vs 多模块**：单模块项目路径较浅，多模块项目路径按模块分布

**收窄失败 fallback**：
- 项目结构太分散 / 识别不出规律 → 保留第二层结果
- 项目文件太少（新项目 / 空项目）→ 保留第二层结果
- 收窄后路径数量爆炸（>20 条）→ 回退到较宽的第二层 glob，避免过度碎片化

> 第三层是**项目级精确化**的关键。同一个 convention 在不同项目中 sync 出的 paths 可能不同，这是预期行为。

---

## 三、生成 Claude rules 指针

### 产物

**写入位置**：`.claude/rules/` 目录，每个 convention 文件对应一个指针文件。

命名规则：文件名与 convention 文件保持一致。如 `coding-java-style.md` → `.claude/rules/coding-java-style.md`。

### 文件内容模板

```markdown
---
paths:
  - "<glob1>"
  - "<glob2>"
---

# <title>

编写对应代码时必须遵循 `docs/agent-resources/conventions/<filename>`。
```

### 样例

**源文件**：`docs/agent-resources/conventions/coding-java-style.md`
```markdown
---
title: Java 编码风格
scope: [java, coding-style]
targets: [java]
---

# Java 编码风格

命名应表达业务含义...
```

**生成的指针**：`.claude/rules/coding-java-style.md`
```markdown
---
paths:
  - "**/*.java"
---

# Java 编码风格

编写对应代码时必须遵循 `docs/agent-resources/conventions/coding-java-style.md`。
```

**另一个样例（多 targets）**：

**源文件**：`docs/agent-resources/conventions/coding-api-contracts.md`
```markdown
---
title: API 契约
scope: [api, controller, dto]
targets: [controller, dto]
---
```

**生成的指针**：`.claude/rules/coding-api-contracts.md`
```markdown
---
paths:
  - "**/*Controller.java"
  - "**/*DTO.java"
---

# API 契约

编写对应代码时必须遵循 `docs/agent-resources/conventions/coding-api-contracts.md`。
```

### 生成逻辑

1. 遍历所有 convention 文件
2. **第一层（targets 映射）**：读取每个文件的 `targets`，查映射表得到默认 glob 列表
3. **第二层（语义推断）**：读取正文内容，根据关键词调整 glob（增删或替换更精确的路径模式）
4. **第三层（结构收窄）**：扫描项目实际目录结构，将 glob 收窄到真实存在的路径；收窄失败则 fallback 到第二层结果
5. 按路径去重、排序
6. 生成对应指针文件
7. 删除已不存在的 convention 对应的旧指针文件（清理）

> 如果 `targets` 为空或无有效映射，跳过该文件（不生成指针）。
> 三层递进的详细规则见「二、三层递进式路径生成」。

---

## 四、生成 OCR rule.json

### 产物

**写入位置**：`.opencodereview/rule.json`。

所有 convention 文件的规则合并到这一个 JSON 文件中，按 path 分组。

### 生成步骤

#### 1. 推导规则条目

根据每个 convention 文件的 `targets` + `scope` + 正文语义，经过三层递进式路径生成（详见「二、三层递进式路径生成」），得到精确的 path 列表，再结合正文提取审查要点。多个 convention 贡献同一条 path 时，内容合并去重。

#### 2. 提取审查要点

- 用审查视角的祈使句重述（"必须"、"不得"、"应"）
- 每条规则 5–10 个要点
- 同一约定条款只放在最相关的 1–2 条规则里，避免重复
- 通用约束放通用路径，层特有约束放对应层

> 每条要点必须能在至少一个 convention 文件中找到依据，不得凭空捏造。

#### 3. 合并与排序

- 按 `path` 去重合并
- `merge_system_rule` 全部设为 `true`
- 排序：按架构层次从外到内（视图/Controller → 业务/Service → 持久化/Mapper → 配置 → 测试 → 通用 → 构建 → 文档）

#### 4. 输出格式

```json
{
  "rules": [
    {
      "path": "**/*Controller.java",
      "rule": "Controller 代码审查规则：\n1. ...\n2. ...",
      "merge_system_rule": true
    }
  ]
}
```

### 样例

假设有两个 convention 文件：`coding-java-style.md`（targets: `[java]`）和 `coding-api-contracts.md`（targets: `[controller, dto]`）。

**生成的** `.opencodereview/rule.json`：

```json
{
  "rules": [
    {
      "path": "**/*Controller.java",
      "rule": "Controller 代码审查规则：\n1. 职责边界：Controller 只做协议适配、参数校验、业务调用和响应转换，不得包含核心业务规则\n2. 入参校验：必须使用结构化校验，不得只依赖 Service 内部隐式失败\n3. 异常处理：不用大段 try-catch 包裹业务调用，交给统一异常处理机制\n4. 类型使用：入参使用明确的 Request/DTO 类型，不直接接收持久化 Entity\n5. 兼容性：新增接口必须保持路径、HTTP 方法、参数命名与项目现有风格一致",
      "merge_system_rule": true
    },
    {
      "path": "**/*DTO.java",
      "rule": "DTO 代码审查规则：\n1. 稳定性：字段命名、类型和必填语义必须稳定，不得随内部实体变化而变化\n2. 校验注解：入参 DTO 必须有结构化校验注解（@NotNull、@NotBlank、@Valid 等）\n3. 类型选择：时间、金额、枚举、分页等字段必须采用项目统一表达\n4. 兼容性：新增字段应保持向后兼容；删除字段、改变字段类型都属于破坏性变更",
      "merge_system_rule": true
    },
    {
      "path": "**/*.java",
      "rule": "Java 通用代码审查规则：\n1. 命名规范：命名应表达业务含义，不得单独使用 data、info、handle、process 等宽泛命名\n2. 空值处理：公共方法必须明确空值语义；集合返回值优先返回空集合而不是 null\n3. 数值精度：金额等精确数值不得使用 float/double，必须使用 BigDecimal\n4. 时间处理：优先使用 java.time 类型，涉及时区、过期时间时必须显式说明时区来源\n5. 日志规范：日志必须包含业务标识但不得输出敏感信息；捕获异常应保留异常对象\n6. 可见性：类型和成员默认使用最小可见性\n7. 代码清理：不得提交未使用代码、注释掉的旧代码和临时调试输出",
      "merge_system_rule": true
    }
  ]
}
```

---

## 五、执行流程

### 第一步：扫描与 frontmatter 检查

1. 确认 `docs/agent-resources/conventions/` 目录存在
2. 扫描所有 `.md` 文件，逐份检查 frontmatter
3. 分类统计：完整 / 不完整 / 缺失
4. 判断项目技术栈（Java / 前端 / 混合）以选择正确的映射列

### 第二步：自动修补 frontmatter（如有缺失）

如果检测到缺少 frontmatter 或字段不完整的文件：

1. 根据文件名 + 正文关键词自动推断 `title` / `scope` / `targets`（推断规则见 `references/frontmatter-repair.md`）
2. 生成**修补清单**，列出每个文件的修补前后对比
3. **向用户确认后再写入**——不静默修改源文件
4. 用户确认后批量写入，继续后续同步流程

> 如果用户不确认修补，跳过这些文件，只对有完整 frontmatter 的文件生成产物，并在报告中标注跳过了哪些文件。

### 第三步：项目结构扫描（为路径精确化做准备）

扫描目标项目的实际目录结构，用于第三层路径收窄：

1. **Java 项目**：
   - 识别源码根目录（`src/main/java/`、`src/test/java/`）
   - 识别顶层包名（如 `com.abc.project`）
   - 识别模块结构（多模块项目的模块名、各模块的包路径）
   - 统计各分层类的命名模式（Controller / Service / Mapper / DTO / Entity 等的实际后缀与分布）
2. **前端项目**：
   - 识别源码根目录（`src/`）
   - 识别目录分层（`api/`、`stores/`、`composables/`、`views/`、`components/`、`utils/`、`router/` 等的实际命名与位置）
   - 统计文件类型分布（`.vue`、`.ts`、配置文件等）
3. 输出结构摘要，供后续路径收窄使用

> 新项目或文件数量过少（< 20 个源文件）时，跳过结构扫描，路径精确化只做到第二层。

### 第四步：路径精确化（三层递进）

对每个有完整 frontmatter 的 convention 文件，执行三层递进路径生成：

1. **第一层：targets 映射** → 查映射表得到默认 glob
2. **第二层：语义推断** → 读取正文，根据关键词调整 glob
3. **第三层：结构收窄** → 结合项目结构扫描结果，将 glob 收窄到实际路径

逐层收窄，上一层失败则 fallback。结果写入内存供产物生成使用。

> 三层递进的详细规则见「二、三层递进式路径生成」。

### 第五步：生成产物

1. 如果 `--rules` 或无参数：生成 Claude rules 指针
2. 如果 `--ocr` 或无参数：生成 OCR rule.json
3. 清理已失效的旧产物（convention 已删除对应的指针/规则）

> **【强制】每次同步必须全量重写所有派生物。** rules 指针与 rule.json 即使经三层推导后内容与现有文件完全一致，也必须重新写一遍，以刷新文件修改时间。不得自行判断“某产物内容没变就跳过”。
>
> 原因：Stop hook（`check-convention-sync.js`）以“派生物 mtime 是否新于 convention 源文件”判定同步是否完成。只重写发生变化的产物，会让内容无需变化（如仅改正文、frontmatter 的 targets 未变）的指针因 mtime 仍旧而被误判为未同步，导致返工。全量重写可一次性对齐所有 mtime。
>
> 不必担心污染提交：git 按内容而非 mtime 判定改动，重写后内容未变的文件不会进入 `git status`，不会被暂存或提交。

### 报告

生成完成后向用户报告：

- **Frontmatter 修补**：修补了 N 个文件，跳过 M 个（如适用）
- **路径精确化**：共处理 N 个 convention，其中 M 个经过第三层项目结构收窄，K 个停在第二层（新项目/结构不足）
- **Claude rules**：生成 N 个指针文件，新增 X 个，删除 Y 个
- **OCR 规则**：生成 N 条规则，新增 X 条 path，删除 Y 条
- **内容变更**：哪些规则的审查要点有明显更新（简述）
- **新增类型**：发现的映射表未覆盖的新对象类型
- **收窄示例**：列出 2–3 个收窄效果最明显的例子（如 `**/*.java` → `**/com/abc/**/service/*Service.java`），让用户直观感受精确化效果

---

## 参考文档

- `references/targets-mapping.md` — 完整的 targets → glob 映射速查表
- `references/frontmatter-repair.md` — 老项目 frontmatter 修复指南

---

## 注意事项

- **convention 文件是唯一真理来源**：所有产物严格基于约定文件，不得加入个人经验或外部知识
- **不反向修改源文件**：本 skill 只读取、生成，不修改 convention 文件（自动修补除外，且必须经用户确认）
- **frontmatter 是通用元数据**：字段设计考虑多工具复用，不要加产物专属字段
- **产物全量重写**：每次同步都重写全部派生物（含内容未变的），以对齐 mtime、避免被 Stop hook 误判；详见「第五步」
