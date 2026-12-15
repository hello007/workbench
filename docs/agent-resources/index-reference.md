# 参考资料索引

> 本目录索引所有参考型文档（描述现状、供查阅）。内容易腐——引用具体数字、行号、清单前先核对代码。
> 所有文档位于 `docs/agent-resources/reference/` 目录。

## 架构与模块

| 文档 | 内容 | 适用场景 |
|------|------|----------|
| `docs/agent-resources/reference/architecture.md` | 项目架构总览、模块分层、依赖方向、版本管理 | 第一次了解项目架构、判断改动影响面 |

## 配置与变量

| 文档 | 内容 | 适用场景 |
|------|------|----------|
| `docs/agent-resources/reference/config-variables.md` | 配置项与构建变量清单、各层修改位置 | 新增或修改配置项、排查配置来源 |

## 文档治理

| 文档 | 内容 | 适用场景 |
|------|------|----------|
| `docs/agent-resources/reference/docs-management.md` | 文档治理规范、目录结构、状态流转 | 新增/修改正式文档、维护文档索引 |

## 内部机制

> 存放项目内部机制的深入说明，便于 agent 理解底层实现。
> 路径：`docs/agent-resources/reference/internal-mechanisms/`

| 文档 | 内容 | 适用场景 |
|------|------|----------|
| `docs/agent-resources/reference/trellis-aof-migration.md` | trellis→aof 迁移契约：id 生成规则、归档分桶按执行月、迁移范围（research 不随迁）、history note 反查锚点 | 定位迁移后历史任务、解读迁移数据、反查源目录映射 |
