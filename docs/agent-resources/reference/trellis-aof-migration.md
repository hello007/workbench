# trellis → aof 迁移契约与现状

> 2026-12-14 本仓任务管理体系从 Trellis 切换至 aof（提交 96e164d9）。本文记录迁移产生的数据布局契约与反查锚点，供后续定位历史任务、解读迁移数据时查阅。Trellis 已卸载，`.trellis/` 不复存在。

## 任务 id 生成规则

migrate 用源 Trellis task.json 的 `createdAt`（日期）与 `name` 生成 aof 任务 id：

```text
<aof id> = 2026-<createdAt 的 MM-DD>-<slugify(name)>
```

- 源目录名与 `name` 字段可能不同（如目录 `06-10-auto-update`、`name` 为 `auto-update`），以 `name` 为准做 slugify。
- 撞名时序号从 `-2` 起步（见 [aof-migrate-slug-dedup-starts-at-2.md](../troubleshooting/TS-003-aof-migrate-slug-dedup-starts-at-2.md)）。
- 个别源目录名本身带序号（如 `frontend-visual-conventions-7`），迁移后保留为 id 的一部分，非重复副本。

## 归档分桶

`archive_task`（`.aof/scripts/task.py:1544-1554`）按**归档执行月**分桶（`datetime.now()`），非任务创建月：

- 本仓 357 个 Trellis 归档任务全部落入 `tasks/archive/2026-12/`（2026-12-14 执行迁移）。
- Trellis 原按创建月分桶（2026-06 ~ 2026-12）的布局不复存在；按创建时间定位任务须看 id 前缀（id 保留了源 `createdAt` 日期）。

## 迁移范围与父子关系

| 项 | 迁移行为 |
|----|----------|
| task.json | 迁移并重写为 aof schema（`completed` → `done`，verification 置 `passed`/by `trellis-migrate`） |
| prd.md / design.md / implement.md | 存在则复制，缺失用模板补齐（模板补齐文档中的 TASK_ID 占位符替换为 aof id） |
| research/、implement.jsonl、check.jsonl 等 | **不迁移**——本仓 research 已于收尾时从 git 历史恢复 124 文件至对应 aof 任务目录 |
| 父子任务关系 | **不建 aof 正式绑定**（顶层 `parent` 恒为 null），源 parent 仅保留在 `meta.parent` 作记录 |

## 反查锚点

**aof task.json 的 `history[0].note` 是源目录权威锚点**：格式「自 Trellis 迁移（原状态 X，原目录 Y）」，`Y` 为 Trellis 源目录 basename。反查映射（源目录 → aof id）以 note + `created_at` 日期双重匹配最可靠——源目录名可能与 `name` 字段不一致，单靠 `name` 会漏配。

## 历史溯源死链说明

`docs/spec/`、`docs/archive/` 等文档中指向 `.trellis/tasks/...` 的考古引用已在卸载时改指 `tasks/archive/2026-12/<aof-id>/...`（53 处）；CHANGELOG.md 与 AGENTS.md 中的 `.trellis/spec/` 历史记录按约定保留原文。指向 research 子文件的引用若目标未恢复（该任务源侧无 research），属于死链，解读时以任务三文档为准。
