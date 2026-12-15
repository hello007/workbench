# aof 任务迁移撞名序号从 -2 开始（重复迁移产生假副本与孤儿目录）

| 项 | 值 |
|----|----|
| 分类 | Git 与提交 |
| 创建时间 | 2026-12-14 |

## 现象

用 `python .aof/scripts/task.py migrate` / `migrate-all`（或 `create`）批量迁移 Trellis 任务时，对**同一个源任务重复执行迁移**，生成的任务 id 不是预期的 `…-1` 后缀，而是 `…-2` 后缀（如 `2026-06-09-00-bootstrap-guidelines-2`）；且因归档目标目录已存在，`archive` 报「归档目标已存在」失败，在 `tasks/` 下残留 status=done 但未归档的**孤儿任务目录**。

## 原因

`cmd_migrate` 的 slug 去重循环是**先加后赋**（`.aof/scripts/task.py:1916-1919`）：

```python
base, n = slug, 1
while (tasks_dir(cfg) / f"{date}-{slug}").exists():
    n += 1
    slug = f"{base}-{n}"
task_id = f"{date}-{slug}"
```

循环先检查 `base` 本身，命中后**先 n+=1 得 2 再赋值**——首个序号候选就是 `-2`，`-1` 永远不会被生成或检查。因此重复迁移同一源任务时：

1. 第一次 `migrate` 在 `tasks/` 生成无后缀 id，`archive` 因 `tasks/archive/<月>/<id>` 已存在而失败 → 孤儿目录留在 `tasks/`；
2. 第二次 `migrate` 撞孤儿目录 → 直接得到 `-2` 后缀 id → 归档为假副本。

另注意：migrate 的撞名检查只查 `tasks/` 活跃目录，**不查 `tasks/archive/`**——跨月同名同 createdAt 的源任务不会在 migrate 阶段报错，而是在 archive 阶段报「归档目标已存在」。

## 临时解法（agent 行动手册）

批量迁移前先清点，迁移后核对数量与源严格一致：

```bash
# 迁移前：确认 tasks/ 下无同名残留（孤儿目录会让迁移产出 -2 副本）
ls tasks/

# 迁移后：核对任务数与源数一致；多出的带序号目录即为假副本
ls tasks/archive/2026-12/ | wc -l

# 删除假副本前先核对内容：假副本与正身的 task.json 仅时间戳/id 差异，
# 文档差异仅为模板补齐文档中的 TASK_ID 占位符（源缺文档时 migrate 会用模板补齐）——无独有数据
```

## 永久解法（待人为决策）

- 方案 1：批量迁移脚本对同源任务做幂等跳过（处理前检查该源目录名的 history note 是否已存在于 aof 任务）。
- 方案 2：修 `cmd_migrate` 撞名循环为「先检查 base-1」语义（`slug = f"{base}-{n}"` 后再自增），使首个候选为 `-1`；改动 aof 脚本属上游产品文件，需在 aof 源码仓决策。

审核状态、最后审核日期等管理元数据统一在 `../index-troubleshooting.md` 维护，本条目不单独记录。
