# -*- coding: utf-8 -*-
"""aof 审计事件流（append-only，非门禁）。

本模块只做一件事：把任务状态流转与归档收口追加到 `<仓库根>/.aof/events/YYYYMMDD.jsonl`，
供跨会话追溯「何时、谁、做了什么」。事件流是审计轨迹，不参与任何判定——**本模块不是门禁项，
不进入 `compliance-check.py`、`checks`、送检与验收流程**；写事件的任何失败都被吞掉，不改变
命令退出码，不向 stdout 输出。

事件表（字段清单与此处同源，新增事件须同步本表）：

- `status_change`：`task.json` 写盘后，磁盘旧状态与本次新状态不同时追加。字段
  `task_id`、`from`、`to`、`actor`、`rev`。
- `task_archive`：归档收口写 `journal.md` 成功后追加。字段 `task_id`、`status`、
  `actor`、`commits`、`dst`。

记录形态：`{"ts": "2026-12-02T07:00:00Z", "event": "status_change", "task_id": "..."}`。
`ts` 与文件名日期统一取 UTC。按天分片，默认保留 180 天，环境变量
`AOF_EVENT_RETAIN_DAYS` 可覆盖。与 `.aof/logs/` 的运行日志职责不同：运行日志保留 30 天
用于本地排障，事件流保留更久用于审计追溯。仅使用 Python 标准库（ADR-0002）。
"""

from __future__ import annotations

import os
from datetime import datetime, timedelta, timezone
from pathlib import Path

import aof_io
import aof_log

DEFAULT_RETAIN_DAYS = 180
RETENTION_ENV = "AOF_EVENT_RETAIN_DAYS"
EVENTS_DIR_PARTS = (".aof", "events")
FILE_SUFFIX = ".jsonl"
DATE_FORMAT = "%Y%m%d"
TS_FORMAT = "%Y-%m-%dT%H:%M:%SZ"

# 每进程已执行过清理的目录：清理只在首次写入前做一次，避免每次写都扫目录
_pruned_dirs = set()


def utcnow() -> datetime:
    """当前 UTC 时间；独立成函数便于调用方与测试注入固定时钟。"""
    return datetime.now(timezone.utc)


def retention_days() -> int:
    """保留天数：环境变量覆盖默认值；非整数或 ≤0 回退默认，不因配置笔误清空事件。"""
    raw = os.environ.get(RETENTION_ENV)
    if raw is None:
        return DEFAULT_RETAIN_DAYS
    try:
        value = int(str(raw).strip())
    except (TypeError, ValueError):
        return DEFAULT_RETAIN_DAYS
    return value if value > 0 else DEFAULT_RETAIN_DAYS


def events_dir(root=None) -> Path:
    """事件目录 `<root>/.aof/events`；`root` 缺省取当前工作目录。"""
    base = Path(root) if root is not None else Path.cwd()
    return base.joinpath(*EVENTS_DIR_PARTS)


def event_path(root=None, now=None) -> Path:
    """当日事件文件路径，日期取 UTC。"""
    moment = now if now is not None else utcnow()
    return events_dir(root) / f"{moment.strftime(DATE_FORMAT)}{FILE_SUFFIX}"


def prune(root=None, now=None) -> int:
    """删除保留窗口外的事件文件，返回删除个数；单个删除失败忽略。

    窗口判定只看文件名里的 8 位日期，早于「当前 UTC 日期减保留天数」的文件删除。
    无法解析的文件名不参与删除，避免误删人工放入的文件。
    """
    moment = now if now is not None else utcnow()
    directory = events_dir(root)
    if not directory.is_dir():
        return 0
    cutoff = (moment - timedelta(days=retention_days())).strftime(DATE_FORMAT)
    removed = 0
    for path in directory.glob(f"*{FILE_SUFFIX}"):
        stamp = path.name[:-len(FILE_SUFFIX)]
        if len(stamp) != 8 or not stamp.isdigit() or stamp >= cutoff:
            continue
        try:
            path.unlink()
            removed += 1
        except OSError:
            continue
    return removed


def _prune_once(root, now) -> None:
    """每个目录在本进程内只清理一次。"""
    directory = events_dir(root)
    key = str(directory)
    if key in _pruned_dirs:
        return
    _pruned_dirs.add(key)
    try:
        prune(root, now)
    except Exception:
        pass


def emit(event, *, root=None, now=None, **fields) -> None:
    """追加一条审计事件；任何失败都被吞掉，绝不影响调用方。

    参数：
        event：事件名，取值见模块 docstring 的事件表；
        root：仓库根目录（事件落在 `<root>/.aof/events/`），缺省取当前工作目录；
        now：注入时钟（测试用），缺省取 `utcnow()`；
        **fields：附加字段；与固定字段 `ts` / `event` 重名时不覆盖固定字段。
    """
    try:
        moment = now if now is not None else utcnow()
        if moment.tzinfo is None:
            moment = moment.replace(tzinfo=timezone.utc)
        _prune_once(root, moment)
        record = {"ts": moment.astimezone(timezone.utc).strftime(TS_FORMAT), "event": event}
        for key, value in fields.items():
            record.setdefault(key, value)
        target = events_dir(root)
        target.mkdir(parents=True, exist_ok=True)
        aof_io.append_jsonl(
            target / f"{moment.strftime(DATE_FORMAT)}{FILE_SUFFIX}", record
        )
    except Exception:
        # 事件流属观测产物：失败留痕但不阻断主流程（process-failure-policy.md）
        aof_log.degrade("aof_events_emit", "event_write_failed",
                        root=root, source_event=event)
