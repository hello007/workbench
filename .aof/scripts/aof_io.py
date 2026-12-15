# -*- coding: utf-8 -*-
"""aof 原子写与 JSONL 读写原语。

本模块是写盘路径的唯一实现：`task.py` 的会话绑定、历史归档、任务保存与备份、
journal 追加、metrics 落盘均经此处的原语完成替换。

实现要点（`docs/reports/2026-11-30-aac-aof-工程实践对比分析.md` §2.7 [P-01]）：
同目录 `mkstemp` → 写入 + `flush` + `os.fsync` → `os.replace` → 目录 fsync。
目标文件只经一次 `os.replace` 替换，任何时刻磁盘上都是完整旧内容或完整新内容；
失败时清理临时文件后原样重抛异常，不吞掉原始错误上下文。

目录 fsync 在 Windows 无对应语义，按平台先行跳过；其它平台失败时向 stderr
打一条警告后继续，不改变主流程结果。仅使用 Python 标准库（ADR-0002）。
"""

from __future__ import annotations

import json
import os
import sys
import tempfile
from pathlib import Path

TMP_PREFIX = ".aofio-"
TMP_SUFFIX = ".tmp"


def _fsync_dir(directory) -> None:
    """对目录做 fsync，持久化 `os.replace` 产生的目录项变更。

    Windows 无目录 fsync 语义（`os.open` 目录本身即失败），直接返回且不告警；
    其它平台失败时打一条警告后继续，避免网络盘降级静默。
    """
    if os.name == "nt":
        return
    try:
        fd = os.open(str(directory), os.O_RDONLY)
    except OSError as e:
        print(f"警告: 目录 fsync 降级（{directory}）：{e}", file=sys.stderr)
        return
    try:
        os.fsync(fd)
    except OSError as e:
        print(f"警告: 目录 fsync 降级（{directory}）：{e}", file=sys.stderr)
    finally:
        os.close(fd)


def atomic_write_bytes(path, data, *, fsync=True) -> None:
    """原子写字节：目标文件保持旧内容或变为完整新内容，不产生半写。

    参数：
        path：目标文件路径，其父目录必须已存在；
        data：要写入的字节；
        fsync：是否在替换前后做文件与目录 fsync（默认 True）。
    """
    p = Path(path)
    fd, tmp = tempfile.mkstemp(dir=str(p.parent), prefix=TMP_PREFIX, suffix=TMP_SUFFIX)
    try:
        stream = os.fdopen(fd, "wb")
        fd = None  # 交出 fd 所有权，避免异常路径重复关闭
        with stream:
            stream.write(data)
            stream.flush()
            if fsync:
                os.fsync(stream.fileno())
        os.replace(tmp, p)
    except BaseException:
        if fd is not None:
            os.close(fd)
        raise
    finally:
        try:
            os.unlink(tmp)
        except OSError:
            pass
    if fsync:
        _fsync_dir(p.parent)


def atomic_write_json(path, obj, *, fsync=True, indent=2) -> None:
    """原子写 JSON：`ensure_ascii=False`、缩进可调、不追加尾部换行。

    序列化参数与 `json.dump(obj, f, ensure_ascii=False, indent=2)` 逐字节一致，
    保证存量文件替换后不产生内容漂移。
    """
    text = json.dumps(obj, ensure_ascii=False, indent=indent)
    atomic_write_bytes(path, text.encode("utf-8"), fsync=fsync)


def append_jsonl(path, record, *, fsync=False) -> None:
    """向 JSONL 追加一条记录（单行 JSON + 换行符）。

    追加型写入默认不做 fsync：高频日志逐条刷盘代价过高，且单行追加本身
    不会破坏既有内容。
    """
    p = Path(path)
    line = json.dumps(record, ensure_ascii=False) + "\n"
    with open(p, "ab") as stream:
        stream.write(line.encode("utf-8"))
        if fsync:
            stream.flush()
            os.fsync(stream.fileno())


def read_jsonl_skip_bad(path) -> list:
    """读取 JSONL：跳过空行、不可解析行与非对象行；文件不存在返回空列表。"""
    p = Path(path)
    if not p.exists():
        return []
    records = []
    with open(p, "r", encoding="utf-8", errors="replace") as stream:
        for line in stream:
            line = line.strip()
            if not line:
                continue
            try:
                record = json.loads(line)
            except json.JSONDecodeError:
                continue
            if isinstance(record, dict):
                records.append(record)
    return records
