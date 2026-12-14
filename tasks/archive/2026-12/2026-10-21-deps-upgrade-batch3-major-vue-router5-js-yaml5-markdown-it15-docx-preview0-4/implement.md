# 实现计划：deps-upgrade-batch3 四 major 收尾（vue-router5/js-yaml5/markdown-it15/docx-preview0.4）

> 任务：2026-10-21-deps-upgrade-batch3-major-vue-router5-js-yaml5-markdown-it15-docx-preview0-4 ｜ 状态：designing ｜ 确认命令：`/aof-approve implement`（确认后进入 implementing，开始编码）

<!-- 前置：design.md 已确认。每一步必须有可验证的产出。 -->

## 1. 分步执行清单

| 步骤 | 内容 | 涉及文件 | 验证方式 | 预期产出 |
| --- | --- | --- | --- | --- |
| 1 |  |  |  |  |

## 2. 涉及文件列表

<!-- 完整路径列表；此清单同时作为上下文注入清单（M2 FR-11）。 -->

- `path/to/file`

## 3. 必读检查单

<!-- 进入 implementing 时生成并读取：①全局规范（tasks/specs/ 全量，目录缺失时标注「未检测到规范目录」）②定位规范（docs/agent-resources/conventions/ 中 frontmatter targets 命中涉及文件的条目，写命中依据）③自主补录（按 index-convention.md 场景判断补录，写补录理由）。读取完成后执行 python .aof/scripts/task.py spec-read 留痕；每条已读条目在行尾追加「（已读 <日期>）」。两源均缺失时整节降级为「无规范可定位」，仍须 spec-read --result "no-specs" 留痕。 -->

### 3.1 全局规范

- `tasks/specs/<文件名>`（未检测到规范目录时本行替换为：未检测到规范目录）

### 3.2 定位规范（targets 命中）

- `docs/agent-resources/conventions/<文件名>` — 命中依据：targets `<标签>` ↔ 涉及文件 `<路径>`（无命中时本行替换为：无 targets 命中）

### 3.3 自主补录

- 无

## 4. 验证命令

<!-- 每步与整体完成时执行的命令：构建、测试、检查。 -->

```bash
# 示例
```

## 5. 回滚检查点

<!-- 每个可独立回退的检查点：完成到哪一步、如何回退。 -->

## 6. 完成定义

<!-- 全部满足才算实现完成、可送检（回复「确认」或执行 /aof-check）。 -->
