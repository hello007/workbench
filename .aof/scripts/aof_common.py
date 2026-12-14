# -*- coding: utf-8 -*-
"""aof 公共常量层：正则、目录名与 slug 归一化。

本模块集中 task.py 使用的 7 个正则常量、6 个跨模块目录名常量与两个 slug
归一化函数（`docs/reports/2026-11-30-aac-aof-工程实践对比分析.md` §2.7 [M-02]）。
定位为非门禁的公共原语层：无 IO、无副作用、仅标准库。

新增代码优先引用本模块，不复写字面量与正则；存量调用按需迁移，
不要求全仓一次性统一。`slugify` 与 `slugify_compact` 分别对应「非字母数字
连续段替换为连字符」与「删除非字母数字字符」两种历史语义，调用方按
原有输入域选择，不可互相替代。
"""

from __future__ import annotations

import re

# ---------- 正则 ----------

# checks 结果回传的预期值（如 `exit=0`）
EXPECT_EXIT_RE = re.compile(r"^exit=(-?\d+)$")
# 任务 slug：小写字母数字，单词间单个连字符
SLUG_RE = re.compile(r"^[a-z0-9]+(-[a-z0-9]+)*$")
# 任务 id：日期前缀 + slug
TASK_ID_RE = re.compile(r"^\d{4}-\d{2}-\d{2}-[a-z0-9]+(-[a-z0-9]+)*$")
# 会话标识字符集刻意不含点号：从表示层排除「..」，避免拼接路径时出现目录穿越
SESSION_KEY_RE = re.compile(r"^[A-Za-z0-9_-]{1,64}$")
# 归档月份：YYYY-MM
ARCHIVE_MONTH_RE = re.compile(r"^\d{4}-\d{2}$")
# design 文档 §7.1 标题（排除 7.10、7.11 等更长编号）
DESIGN_CHECKS_HEADING_RE = re.compile(r"^#{1,6}\s+.*(?<![\d.])7\.1(?!\d)")
# 文档中的 `path:line` 或 `path:start-end` 锚点
ANCHOR_RE = re.compile(r"`([^`\s|<>()[\]{}\"']+):(\d+)(?:-(\d+))?`")

# ---------- 目录名 ----------

AOF_DIR = ".aof"
SCRIPTS_DIR = "scripts"
TASKS_DIR = "tasks"
ARCHIVE_DIR = "archive"
SESSIONS_DIR = "sessions"
TEMPLATES_DIR = "templates"

_DASH_RUN_RE = re.compile(r"-+")


def slugify(text) -> str:
    """非 `[a-z0-9]` 的连续段替换为 `-`，去首尾 `-`；纯中文等输入返回空串。

    与 task.py 新建任务时的原内联实现逐字符一致；空串兜底由调用方负责。
    """
    return _DASH_RUN_RE.sub("-", re.sub(r"[^a-z0-9]+", "-", str(text).lower())).strip("-")


def slugify_compact(text) -> str:
    """删除非 `[a-z0-9-]` 字符（不引入分隔符），压缩连续 `-`，去首尾；空串返回空串。

    与 task.py 迁移 Trellis 任务时的原内联实现逐字符一致，调用方以
    `or "migrated"` 兜底。
    """
    return _DASH_RUN_RE.sub("-", re.sub(r"[^a-z0-9-]", "", str(text).lower())).strip("-")
