#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""transcript 运行指标解析（B1）：Claude Code transcript JSONL → 每任务聚合数值。

只产聚合数值（token/轮次/工具计数/墙钟耗时），零正文——prompt 文本与工具输入输出
不进任何字段。行级白名单：仅 ``type`` 为 ``user`` / ``assistant`` 的行参与统计
（实测存在 system/ai-title/attachment 等非对话行类型，白名单天然免疫未知类型）；
行级损坏跳过并计数，不中断（沿 A1「损坏跳过」先例）。

派发型子 agent 的 transcript 不在主会话文件内，而位于
``<transcript 根>/<项目目录>/<主会话 sessionId>/subagents/agent-<agentId>.jsonl``，
配套 ``agent-<agentId>.meta.json`` 提供 ``agentType``。子 agent 文件按「一文件一 agent」
整份聚合进 subagent 组，并按 ``agentType`` 分组明细（任务
``2026-11-16-subagent-metrics-aggregation`` 的 PRD FR-01/FR-02）。

供 ``task.py`` 的 ``transcript-metrics`` / ``transcript-metrics-refresh`` 子命令 lazy import；
纯函数可被单元测试直接加载（importlib 模式，沿 ``test_metrics.py`` 先例）。口径依据任务
``2026-11-11-transcript-metrics-aggregation`` 的 PRD FR-02/FR-03/FR-04 与
``docs/agent-resources/reference/claude-code-transcript-format.md``。
"""

import json
from datetime import datetime, timezone
from pathlib import Path

METRICS_SCHEMA_VERSION = 1

# 子 agent 文件缺少 meta 或 agentType 非法时的归集桶（沿 unclassified 先例，不剔除）
UNKNOWN_AGENT_TYPE = "unknown"

# 子 agent transcript 位于 <主会话目录>/subagents/agent-*.jsonl
_SUBAGENT_DIR = "subagents"
_SUBAGENT_GLOB = "agent-*.jsonl"

# 参与统计的行类型白名单
_DIALOG_TYPES = ("user", "assistant")

# usage 字段 → 落盘键名；主合计 total 只含 input+output，cache 两字段单列（FR-02）
_USAGE_KEYS = {
    "input_tokens": "input",
    "output_tokens": "output",
    "cache_creation_input_tokens": "cache_creation",
    "cache_read_input_tokens": "cache_read",
}


def locate_transcript(root, key):
    """在 transcript 根目录（``~/.claude/projects``）下按会话 key 定位 JSONL 文件。

    session key 全局唯一且文件名即 key，因此不依赖「项目路径→目录名」的跨平台
    转换规则，直接枚举一层目录匹配（设计 T2）。找不到返回 None。
    """
    root = Path(root)
    if not root.is_dir():
        return None
    for sub in sorted(root.iterdir()):
        if not sub.is_dir():
            continue
        p = sub / f"{key}.jsonl"
        if p.exists():
            return p
    return None


def locate_session_files(root, key):
    """定位一个会话的主 transcript 与其派发的子 agent transcript。

    返回 ``(主会话路径|None, 子 agent 路径列表)``。子 agent 文件位于
    ``<root>/<项目目录>/<key>/subagents/agent-*.jsonl``，按文件名排序保证幂等。
    目录缺失返回空列表；不抛异常（沿「缺失不打断」先例）。
    """
    root = Path(root)
    if not root.is_dir():
        return None, []
    main, subs = None, []
    for sub in sorted(root.iterdir()):
        if not sub.is_dir():
            continue
        if main is None:
            p = sub / f"{key}.jsonl"
            if p.exists():
                main = p
        d = sub / key / _SUBAGENT_DIR
        if d.is_dir():
            subs.extend(sorted(d.glob(_SUBAGENT_GLOB)))
    return main, subs


def read_agent_type(jsonl_path):
    """读取子 agent 文件配套 meta 的 ``agentType``。

    meta 路径为把 ``.jsonl`` 换成 ``.meta.json``。文件缺失、JSON 损坏或字段非非空
    字符串时返回 ``unknown``——不剔除、不补猜（PRD D2 派生约束）。
    """
    path = Path(jsonl_path)
    meta = path.parent / f"{path.stem}.meta.json"
    try:
        with open(meta, encoding="utf-8", errors="replace") as f:
            data = json.load(f)
    except (OSError, json.JSONDecodeError):
        return UNKNOWN_AGENT_TYPE
    if not isinstance(data, dict):
        return UNKNOWN_AGENT_TYPE
    value = data.get("agentType")
    if isinstance(value, str) and value.strip():
        return value.strip()
    return UNKNOWN_AGENT_TYPE


def parse_ts(value):
    """解析 ISO8601 时间戳；先归一 Z 后缀（Python 3.10 及以下 fromisoformat 不认）。

    无时区后缀的时间串按 UTC 处理——避免 naive 与 aware datetime 混合比较抛 TypeError
    （审查发现：崩溃违背父 D5「失败不阻塞」精神）。
    """
    if not isinstance(value, str) or not value:
        return None
    try:
        dt = datetime.fromisoformat(value.replace("Z", "+00:00"))
    except ValueError:
        return None
    if dt.tzinfo is None:
        dt = dt.replace(tzinfo=timezone.utc)
    return dt


def read_events(path):
    """逐行读取 JSONL，返回 (事件列表, 损坏行数)。损坏行跳过计数。

    非 UTF-8 字节按 errors="replace" 解码——替换符使该行 JSON 解析失败计入损坏，
    而非整文件读取崩溃（审查发现：编码异常也属行级损坏，不中断）。
    """
    events = []
    corrupt = 0
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            line = line.strip()
            if not line:
                continue
            try:
                obj = json.loads(line)
            except json.JSONDecodeError:
                corrupt += 1
                continue
            if isinstance(obj, dict):
                events.append(obj)
            else:
                corrupt += 1
    return events, corrupt


def _new_acc():
    return {
        "tokens": {"input": 0, "output": 0, "cache_creation": 0, "cache_read": 0, "total": 0},
        "turns": 0,
        "tools": {},
        "first": None,  # 内部累加用 datetime，finalize 时转 isoformat 字符串
        "last": None,
    }


def _add_usage(acc, usage):
    t = acc["tokens"]
    for field, key in _USAGE_KEYS.items():
        v = usage.get(field)
        if isinstance(v, int) and not isinstance(v, bool):
            t[key] += v
    t["total"] = t["input"] + t["output"]


def _is_tool_result(event):
    """user 行是否为工具结果回执（content 列表含 tool_result 块）。"""
    msg = event.get("message")
    if not isinstance(msg, dict):
        return False
    content = msg.get("content")
    if not isinstance(content, list):
        return False
    return any(isinstance(b, dict) and b.get("type") == "tool_result" for b in content)


def _count_turn(acc, event):
    """轮次计数：user 侧真实 prompt 行——排除 isMeta 行与工具结果回执行（FR-02）。"""
    if event.get("isMeta") is True:
        return
    if _is_tool_result(event):
        return
    msg = event.get("message")
    content = msg.get("content") if isinstance(msg, dict) else None
    if isinstance(content, str):
        if content.strip():
            acc["turns"] += 1
    elif isinstance(content, list):
        # 结构化 prompt（text 块组成，且已在上面排除工具回执）计入
        if any(isinstance(b, dict) and b.get("type") == "text" for b in content):
            acc["turns"] += 1


def _touch_ts(acc, ts):
    if acc["first"] is None or ts < acc["first"]:
        acc["first"] = ts
    if acc["last"] is None or ts > acc["last"]:
        acc["last"] = ts


def _merge_tools(dst, src):
    for name, n in src.items():
        dst[name] = dst.get(name, 0) + n


def _merge_acc(dst, src):
    """中间累加结构合并。"""
    for k in dst["tokens"]:
        dst["tokens"][k] += src["tokens"][k]
    dst["turns"] += src["turns"]
    _merge_tools(dst["tools"], src["tools"])
    if src["first"] is not None and (dst["first"] is None or src["first"] < dst["first"]):
        dst["first"] = src["first"]
    if src["last"] is not None and (dst["last"] is None or src["last"] > dst["last"]):
        dst["last"] = src["last"]


def _finalize(acc):
    wall = 0.0
    if acc["first"] is not None and acc["last"] is not None:
        wall = (acc["last"] - acc["first"]).total_seconds()
    return {
        "tokens": dict(acc["tokens"]),
        "turns": acc["turns"],
        "tools": {k: acc["tools"][k] for k in sorted(acc["tools"])},
        "duration": {
            "first_ts": acc["first"].isoformat() if acc["first"] else None,
            "last_ts": acc["last"].isoformat() if acc["last"] else None,
            "wall_seconds": round(wall, 3),
        },
    }


def _accumulate_one(acc, ev):
    """把一个对话行累加进给定累加结构（不含分组判定）。"""
    typ = ev.get("type")
    ts = parse_ts(ev.get("timestamp"))
    if ts is not None:
        _touch_ts(acc, ts)
    msg = ev.get("message")
    if not isinstance(msg, dict):
        return
    if typ == "assistant":
        usage = msg.get("usage")
        if isinstance(usage, dict):
            _add_usage(acc, usage)
        content = msg.get("content")
        if isinstance(content, list):
            for block in content:
                if isinstance(block, dict) and block.get("type") == "tool_use":
                    name = block.get("name")
                    if isinstance(name, str) and name:
                        acc["tools"][name] = acc["tools"].get(name, 0) + 1
    else:
        _count_turn(acc, ev)


def _group_acc(events):
    """按 isSidechain 分组做中间累加（datetime 比较，时区安全）。"""
    accs = {"main": _new_acc(), "subagent": _new_acc()}
    for ev in events:
        if ev.get("type") not in _DIALOG_TYPES:
            continue
        acc = accs["subagent"] if ev.get("isSidechain") is True else accs["main"]
        _accumulate_one(acc, ev)
    return accs


def _acc_whole_file(events):
    """整份文件累加为单个结构：子 agent 文件「一文件一 agent」，不按 isSidechain 再分。"""
    acc = _new_acc()
    for ev in events:
        if ev.get("type") not in _DIALOG_TYPES:
            continue
        _accumulate_one(acc, ev)
    return acc


def group_metrics(events):
    """按 isSidechain 分组聚合四类指标（父 D4：main/subagent 不合并）。"""
    accs = _group_acc(events)
    return {"main": _finalize(accs["main"]), "subagent": _finalize(accs["subagent"])}


def aggregate_sessions(transcript_root, keys):
    """定位并聚合多个会话的 transcript（FR-04 多会话求和 + 子 agent 聚合）。

    合并在中间累加结构上做（datetime 比较，跨时区偏移排序正确），跨度由
    finalize 统一重算——避免对 finalized 字符串做字典序比较导致混合时区错序、
    以及合并后 wall_seconds 未重算的错值（审查发现）。

    每个 key 除主会话文件外，还枚举其 ``subagents/agent-*.jsonl``：子 agent 文件
    整份计入 subagent 组，并按配套 meta 的 ``agentType`` 分组明细（一文件一 agent）。

    返回 (groups|None, subagent_by_type, sessions, missing, corrupt_lines, subagent_files)：
    - groups：{"main": …, "subagent": …}；全部 key 均无任何 transcript（主与会话子目录
      皆空）时为 None，调用方据此产出 unavailable 降级文件
    - subagent_by_type：{agentType: 同构聚合结构}；无子 agent 时为 {}
    - sessions：成功定位（主文件或子 agent 文件任一存在）的会话 key 列表（sorted 稳定序）
    - missing：[{"key", "reason"}] 缺失说明
    - corrupt_lines：全部文件的损坏行合计（设计 T3 计数落盘）
    - subagent_files：成功读取的子 agent 文件数（供人工核对，缓解「收口时未写完」风险）
    """
    sessions, missing, corrupt_total, subagent_files = [], [], 0, 0
    merged = None
    type_accs = {}
    for key in sorted(keys):
        main_path, sub_paths = locate_session_files(transcript_root, key)
        if main_path is None and not sub_paths:
            missing.append({"key": key, "reason": "transcript 文件不存在"})
            continue
        sessions.append(key)
        if merged is None:
            merged = {"main": _new_acc(), "subagent": _new_acc()}
        if main_path is not None:
            events, corrupt = read_events(main_path)
            corrupt_total += corrupt
            accs = _group_acc(events)
            _merge_acc(merged["main"], accs["main"])
            _merge_acc(merged["subagent"], accs["subagent"])
        for sp in sub_paths:
            events, corrupt = read_events(sp)
            corrupt_total += corrupt
            subagent_files += 1
            acc = _acc_whole_file(events)
            _merge_acc(merged["subagent"], acc)
            _merge_acc(type_accs.setdefault(read_agent_type(sp), _new_acc()), acc)
    if merged is None:
        return None, {}, sessions, missing, corrupt_total, subagent_files
    groups = {"main": _finalize(merged["main"]), "subagent": _finalize(merged["subagent"])}
    by_type = {t: _finalize(a) for t, a in sorted(type_accs.items())}
    return groups, by_type, sessions, missing, corrupt_total, subagent_files


def unavailable_payload(task_id, reason):
    """降级最小结构（父 D5）：不补猜数值、附技术原因。"""
    return {
        "schema_version": METRICS_SCHEMA_VERSION,
        "task_id": task_id,
        "generated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "source": "unavailable",
        "reason": reason,
    }


def build_payload(task_id, groups, sessions, missing, corrupt_lines,
                  subagent_by_type=None, subagent_files=0):
    """正常落盘结构（schema v1）：仅聚合数值、会话 key、工具枚举名与技术说明，零正文。

    ``subagent_by_type`` / ``subagent_files`` 为新增可选字段（PRD D3：schema 保持 1）：
    按 agentType 分组的子 agent 数值与成功读取的子 agent 文件数。旧调用方不传时
    分别落为 ``{}`` 与 0，语义与「未派发子 agent」一致。
    """
    return {
        "schema_version": METRICS_SCHEMA_VERSION,
        "task_id": task_id,
        "generated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "source": "transcript",
        "sessions": sessions,
        "missing_sessions": missing,
        "corrupt_lines": corrupt_lines,
        "subagent_files": subagent_files,
        "main": groups["main"],
        "subagent": groups["subagent"],
        "subagent_by_type": subagent_by_type or {},
    }
