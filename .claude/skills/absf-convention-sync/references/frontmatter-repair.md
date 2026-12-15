# Frontmatter 修复指南

针对已初始化但 convention 文件缺少 frontmatter 的老项目，使用本指南补全 `title` / `scope` / `targets`。

## 触发场景

- 老项目的 `docs/agent-resources/conventions/` 下文件没有 YAML frontmatter
- 运行项目级技能 `absf-convention-sync`（名称裸写，不加插件前缀）时检测到 frontmatter 缺失
- 手动给新增的 convention 文件补 frontmatter

## 修复流程

### 第一步：扫描定位

扫描 `docs/agent-resources/conventions/` 下所有 `.md` 文件，分类：

| 类别 | 判定条件 | 处理方式 |
|------|---------|---------|
| 完整 | 有 `title`、`scope`、`targets` 三个字段 | 跳过 |
| 不完整 | 有 frontmatter 但缺字段 | 补全缺失字段 |
| 缺失 | 完全没有 frontmatter（文件首行是 `#` 标题） | 全新生成 |

### 第二步：推断字段

#### title

- 优先取文件首行 `# ` 后的文本
- 如果首行不是标题，取文件名去扩展名后转为中文描述

#### scope（范围标签）

根据**文件名关键词**匹配，命中即加入：

| 文件名包含 | scope 标签 |
|-----------|-----------|
| `java` | `java` |
| `spring` / `spring-boot` | `spring-boot` |
| `api` / `contract` / `契约` | `api` |
| `persistence` / `mapper` / `mybatis` / `持久化` | `persistence`, `database` |
| `error` / `exception` / `异常` / `错误` | `exception`, `error-handling` |
| `test` / `测试` | `testing`, `quality` |
| `build` / `quality` / `format` / `格式化` / `规范检查` | `build`, `quality`, `tooling` |
| `review` / `评审` | `code-review`, `process` |
| `workflow` / `开发流程` | `workflow`, `process` |
| `release` / `发布` | `release`, `process` |
| `module` / `边界` / `架构` | `architecture`, `module`, `build` |
| `vue` / `component` / `组件` | `vue`, `coding-style` |
| `typescript` / `ts` | `typescript`, `coding-style` |
| `state` / `store` / `状态` | `state-management`, `store` |
| `integration` / `router` / `网络` / `路由` | `api`, `integration`, `router` |
| `docs` / `mermaid` / `文档` | `docs` |
| `coding-style` / `编码风格` | `coding-style` |

根据正文内容补充：正文里高频出现的关键词也可以加入 scope（如正文反复提到 `事务` 则加 `transaction`）。

#### targets（代码对象类型）

根据文件名和正文语义推断，优先从下表中选：

| 约定主题 | 典型 targets |
|---------|-------------|
| Java 编码风格 | `[java]` |
| Spring Boot 编码 | `[controller, service, mapper, repository, dto, entity, config, properties]` |
| API 契约（后端） | `[controller, dto]` |
| API 契约（前端） | `[api, ts]` |
| 异常与错误处理 | `[java]` 或 `[ts, vue]`（按技术栈） |
| 持久化 | `[mapper, repository, entity, xml]` |
| 测试策略 | `[test]` |
| 构建质量 / 格式化 | `[pom, java]` 或 `[package.json, ts, vue]` |
| 模块边界 | `[pom, module]` 或 `[package.json, ts, vue]` |
| 代码评审 / 工作流 / 发布 | `[java, pom]` 或 `[ts, vue]`（按技术栈） |
| Vue 组件规范 | `[vue, component]` |
| TypeScript 规范 | `[ts]` |
| 状态管理 | `[store, composable]` |
| API 集成 / 路由 | `[api, router]` |

**判断原则**：
- 正文里出现的代码对象类型（Controller、Service、DTO、Entity 等）都是候选 targets
- 宁少勿滥——拿不准的不加，避免生成无效的规则路径
- 如果确实覆盖不了（如纯流程类文档），targets 可以留空数组，此时不生成 rules 指针和 OCR 规则

### 第三步：确认写入

生成修复前后的对比清单，**逐个文件确认**后再写入。格式：

```
### coding-java-style.md
新增 frontmatter:
  title: Java 编码风格
  scope: [java, coding-style]
  targets: [java]
```

全部确认后批量写入。每个文件在首行插入 frontmatter，原有内容下移。

## 验证

修复完成后，运行 `absf-convention-sync` 验证：
- 所有 convention 文件都能被正确识别
- 生成的 rules 指针数量和路径符合预期
- 生成的 OCR rule.json 路径和内容合理

## 注意事项

- **不修改正文**：修复只涉及文件头部的 frontmatter，不改动正文的任何内容
- **不确定就保守**：拿不准的 scope/targets 宁可少加也不要错加，错加会导致 rules 匹配到不该匹配的文件
- **纯流程类文档**（如 process-code-review.md）targets 选主要作用对象即可，不强求全覆盖
