# -*- coding: utf-8 -*-
"""aof 结构化运行日志（非门禁）。

本模块只做一件事：把关键运行事件追加到 `<仓库根>/.aof/logs/aof-YYYYMMDD.jsonl`，
供本地排障回查。日志不是审计轨迹，也不参与任何判定——**本模块不是门禁项，不进入
`compliance-check.py`、`checks`、送检与验收流程**；写日志的任何失败都被吞掉，
不改变命令退出码，不向 stdout 输出。

事件表（字段清单与此处同源，新增事件须同步本表）：

- `task_save`：`task.json` 原子写盘成功后发出。字段 `task_id`、`status`、`rev`。
- `status_change`：同一次写盘中，磁盘旧状态与本次新状态不同时追加。字段
  `task_id`、`from`、`to`、`actor`。
- `install_file`：安装器实际写入文件时发出（新装或覆盖，`kept` / `unchanged` 不记）。
  字段 `path`（目标相对路径）、`result`。
- `cli_error`：`task.py` 命令以 `AofUsageError` / `AofError` 结束时发出。字段
  `code`（错误码）、`exit`（退出码）。
- `degrade`：调用方选择降级继续（吞掉失败但留痕）时发出。字段 `site`
  （失败点符号名）、`reason`（ASCII 原因代码）与调用方附加字段。

记录形态：`{"ts": "2026-11-30T09:00:00Z", "event": "task_save", ...}`。
`ts` 与文件名日期统一取 UTC，保留窗口按天计算，默认 30 天，环境变量
`AOF_LOG_RETAIN_DAYS` 可覆盖。事件开关用环境变量 `AOF_LOG`：`off` 全部关闭，
`all` 或缺省全部开启，逗号分隔事件名（如 `task_save,cli_error`）只开启命中事件；
未知事件名视为笔误回退全部开启。仅使用 Python 标准库（ADR-0002）。
"""

from __future__ import annotations

import os
from datetime import datetime, timedelta, timezone
from pathlib import Path

import aof_io

DEFAULT_RETAIN_DAYS = 30
RETENTION_ENV = "AOF_LOG_RETAIN_DAYS"
SWITCH_ENV = "AOF_LOG"
# 事件开关的合法事件名；新增事件须同步模块 docstring 事件表与本集合，否则按非法取值回退 all
KNOWN_EVENTS = frozenset({"task_save", "status_change", "install_file", "cli_error", "degrade"})
LOG_DIR_PARTS = (".aof", "logs")
FILE_PREFIX = "aof-"
FILE_SUFFIX = ".jsonl"
DATE_FORMAT = "%Y%m%d"
TS_FORMAT = "%Y-%m-%dT%H:%M:%SZ"

# 每进程已执行过清理的目录：清理只在首次写入前做一次，避免每次写都扫目录
_pruned_dirs = set()


def utcnow() -> datetime:
    """当前 UTC 时间；独立成函数便于调用方与测试注入固定时钟。"""
    return datetime.now(timezone.utc)


def retention_days() -> int:
    """保留天数：环境变量覆盖默认值；非整数或 ≤0 回退默认，不因配置笔误清空日志。"""
    raw = os.environ.get(RETENTION_ENV)
    if raw is None:
        return DEFAULT_RETAIN_DAYS
    try:
        value = int(str(raw).strip())
    except (TypeError, ValueError):
        return DEFAULT_RETAIN_DAYS
    return value if value > 0 else DEFAULT_RETAIN_DAYS


def logs_dir(root=None) -> Path:
    """日志目录 `<root>/.aof/logs`；`root` 缺省取当前工作目录。"""
    base = Path(root) if root is not None else Path.cwd()
    return base.joinpath(*LOG_DIR_PARTS)


def log_path(root=None, now=None) -> Path:
    """当日日志文件路径，日期取 UTC。"""
    moment = now if now is not None else utcnow()
    return logs_dir(root) / f"{FILE_PREFIX}{moment.strftime(DATE_FORMAT)}{FILE_SUFFIX}"


def prune(root=None, now=None) -> int:
    """删除保留窗口外的日志文件，返回删除个数；单个删除失败忽略。

    窗口判定只看文件名里的 8 位日期，早于「当前 UTC 日期减保留天数」的文件删除。
    无法解析的文件名不参与删除，避免误删人工放入的文件。
    """
    moment = now if now is not None else utcnow()
    directory = logs_dir(root)
    if not directory.is_dir():
        return 0
    cutoff = (moment - timedelta(days=retention_days())).strftime(DATE_FORMAT)
    removed = 0
    for path in directory.glob(f"{FILE_PREFIX}*{FILE_SUFFIX}"):
        stamp = path.name[len(FILE_PREFIX):-len(FILE_SUFFIX)]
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
    directory = logs_dir(root)
    key = str(directory)
    if key in _pruned_dirs:
        return
    _pruned_dirs.add(key)
    try:
        prune(root, now)
    except Exception:
        pass


def parse_switch(raw: str | None = None) -> str | set[str] | None:
    """解析 `AOF_LOG` 开关：返回 `"off"`、事件名集合，或 `None`（全部启用）。

    取值 `off` 全部关闭；`all`、未设置、空串与仅空白全部启用；逗号分隔的事件名
    只启用命中事件。含未知事件名（不在 `KNOWN_EVENTS` 内）视为配置笔误，回退
    全部启用——不因拼写错误把日志静默关掉，与 `retention_days()` 的容错口径一致。
    """
    if raw is None:
        raw = os.environ.get(SWITCH_ENV)
    text = str(raw).strip() if raw is not None else ""
    tokens = [t.strip().lower() for t in text.split(",")]
    tokens = [t for t in tokens if t]
    if not tokens:
        return None
    if len(tokens) == 1 and tokens[0] == "off":
        return "off"
    if len(tokens) == 1 and tokens[0] == "all":
        return None
    if all(t in KNOWN_EVENTS for t in tokens):
        return set(tokens)
    return None


def is_enabled(event: str, *, raw: str | None = None) -> bool:
    """判断事件是否启用：`off` 全部关闭，事件名集合只放行命中项，`None` 全部启用。"""
    switch = parse_switch(raw)
    if switch == "off":
        return False
    if switch is None:
        return True
    return event in switch


def emit(event, *, root=None, now=None, **fields) -> None:
    """追加一条事件记录；任何失败都被吞掉，绝不影响调用方。

    参数：
        event：事件名，取值见模块 docstring 的事件表；
        root：仓库根目录（日志落在 `<root>/.aof/logs/`），缺省取当前工作目录；
        now：注入时钟（测试用），缺省取 `utcnow()`；
        **fields：附加字段；与固定字段 `ts` / `event` 重名时不覆盖固定字段。
    """
    try:
        if not is_enabled(event):
            return
        moment = now if now is not None else utcnow()
        if moment.tzinfo is None:
            moment = moment.replace(tzinfo=timezone.utc)
        _prune_once(root, moment)
        record = {"ts": moment.astimezone(timezone.utc).strftime(TS_FORMAT), "event": event}
        for key, value in fields.items():
            record.setdefault(key, value)
        target = logs_dir(root)
        target.mkdir(parents=True, exist_ok=True)
        aof_io.append_jsonl(
            target / f"{FILE_PREFIX}{moment.strftime(DATE_FORMAT)}{FILE_SUFFIX}", record
        )
    except Exception:
        pass


def degrade(site, reason, *, root=None, **fields) -> None:
    """记录一次降级：失败被吞掉但留痕，不改变调用方行为与输出。

    参数：
        site：失败点符号名（函数名），便于按来源过滤；
        reason：ASCII 原因代码（如 `binding_corrupt`）；
        root：仓库根目录，缺省取当前工作目录；
        **fields：附加字段，如 `file` / `task_id`。

    与 `emit` 相同，日志写入失败不影响调用方。
    """
    emit("degrade", root=root, site=site, reason=reason, **fields)
