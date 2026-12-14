#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-metrics —— 任务质量基线报告：只读扫描 tasks/（含 archive）输出 15 组指标。

来源：任务 2026-11-10-aof-metrics-probe（A1），探针原型经独立子代理审核通过后正式化。
仅依赖 Python 标准库（ADR-0002）；只读，不写入 tasks/（task.py 仍是唯一写入者）。

指标口径（变更需走变更记录，防止口径漂移）：
  - 质量指标基准：只计 status == "done" 的任务（含归档）。一次通过率、返工任务数/次数、
    验收结论分布、验收执行器分布均基于该子集。
    活任务（planning/designing/implementing/checking/blocked）会随验收动作流转，
    若计入质量指标将产生「被度量的流程改变度量结果」的自指漂移
    （v3.3 修订，见任务 2026-11-10-aof-metrics-probe 验收复盘）。
  - 描述性指标：总数、状态分布、阶段耗时、人工干预、blocked 率、周期，基于全量任务。
  - 周期：created_at → history 中最后一个 to=done 的 at；无 history 的 done 任务退化为 updated_at。
  - 返工：history 中 from=checking && to=implementing 的条数。验收失败回退同样是返工语义，
    但只统计已完成子集的，活任务的回退不会污染质量指标。
  - blocked 段：不计入任何阶段耗时；blocked 率 = 出现过 to=blocked 的任务数 / 总数。
  - 人工干预：history 条数 + progress_notes 条数（近似）。
  - 验收执行器：verification.executor（缺失计为 unknown）。
  - 返工失败分类（FR-30）：done 任务 history 中 from=checking 且 to∈{implementing, blocked}
    的条目按 failure_kind 归类；缺失或非法值记为 unclassified，不剔除、不猜测。
    分类覆盖率 = 已分类事件 / 全部返工事件。该指标复用 done 子集口径（见 v3.3 修订）。
  - 任务规模分桶（FR-36）：从任务同目录 implement.md「涉及文件列表」派生声明文件数，
    done 子集按 ≤5 / 6–15 / 16+ 分桶；缺失或解析为空的任务单列 unscoped，不猜测、不剔除。
  - 失败分类生效时点分层（FR-36）：返工事件 at 与 FR30_EFFECTIVE_AT 比较，
    分 before / after / unknown；after 未分类事件逐条列出。全局覆盖率语义不变。
  - 证据链完整性（FR-42）：done 任务按 capability_grading 与 engine 两个落地时点分层，
    五项齐全（engine / capability_grading / executor / checks / 三文档确认指纹）判定；
    两段独立统计不互斥拆分，created_at 缺失归 unknown_created，不猜测、不剔除。
  - 工作窗周期（摩擦口径，v3.30）：work_cycle_h = 墙钟周期与工作窗（周一至周五
    09:00–18:00 本机本地时区）交集的小时数；确认等待与人未响应仍计入，剔除的只有
    作息造成的窗外等待（docs/reports/2026-11-27-aof-等待构成细分与C-03评估.md §4，
    非工作时间占超阈值合计 66%～90%）。cycle_h 为 None 的任务 work_cycle_h 同为 None，
    cycle_h 非空则 work_cycle_h 必非空。工作窗起止可用 --work-start/--work-end 覆盖，
    工作日（weekday < 5）不提供覆盖；基线数值变化说明见 docs/aof/变更记录.md v3.30。

用法：
  python aof-metrics.py [--root tasks] [--json] [--out <报告路径>]
                        [--fr30-effective-at <ISO8601>]
                        [--work-start HH:MM] [--work-end HH:MM]
退出码：0 正常；2 任务根目录不存在或参数非法（含 HH:MM 格式非法、work_start >= work_end）。
"""
import argparse
import glob
import json
import os
import re
import statistics
import sys
from collections import Counter, defaultdict
from datetime import datetime, time as dtime, timedelta

# 失败分类枚举以 task.py 为唯一权威；显式加入脚本目录，兼容命令行与 importlib 加载两种入口
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from task import FAILURE_KINDS, parse_implement_files  # noqa: E402

STAGE_ORDER = ("planning", "designing", "implementing", "checking")
REWORK_TARGETS = ("implementing", "blocked")
UNCLASSIFIED = "unclassified"
# FR-30 落地提交 4b5bc43 的时点；下游仓库可用 --fr30-effective-at 覆盖
FR30_EFFECTIVE_AT = "2026-11-11T15:31:48+08:00"
# 任务规模分桶（FR-36）：按 implement.md 声明文件数；上界 None 表示无上界
SCALE_BUCKETS = (("≤5", 1, 5), ("6–15", 6, 15), ("16+", 16, None))
UNSCOPED = "unscoped"
PERIODS = ("before", "after", "unknown")
# 证据链完整性（FR-42）两段起点：主口径取五项中最后实现项（capability_grading，提交 04c243f），
# 参照组取 engine 字段落地（提交 89e9866）；时点为历史事实，不提供 CLI 覆盖
EVIDENCE_PRIMARY_SINCE = "2026-11-19T10:46:20+08:00"
EVIDENCE_REFERENCE_SINCE = "2026-11-14T12:21:06+08:00"
EVIDENCE_CRITERIA = ("engine", "capability_grading", "executor", "checks", "artifact_sha256")
ARTIFACT_NAMES = ("prd", "design", "implement")
# 工作窗周期（摩擦口径，v3.30）：默认周一至周五 09:00–18:00 本地；CLI 覆盖起止钟点，
# 工作日判定 weekday < 5 不提供覆盖。算法逐字移植自
# tasks/archive/2026-11/2026-11-27-wait-out-of-critical-path-assessment/analysis-wait-breakdown.py
# 的 work_split（两脚本读数可互核）。
WORK_START = dtime(9, 0)
WORK_END = dtime(18, 0)


def parse_ts(s):
    """解析 ISO 时间戳；非法或缺失返回 None（容错旧数据）。"""
    if not s:
        return None
    try:
        return datetime.fromisoformat(s)
    except (TypeError, ValueError):
        return None


def as_aware(dt):
    """把无时区时间戳按本机时区补全，便于与带时区的生效时点比较。"""
    return dt.astimezone() if dt is not None and dt.tzinfo is None else dt


def period_of(event_at, cutoff):
    """返工事件所属期间：早于生效时点 before，等于或晚于 after，缺失/非法 unknown。"""
    t = as_aware(parse_ts(event_at))
    if t is None or cutoff is None:
        return "unknown"
    return "before" if t < cutoff else "after"


def scale_bucket(scale_files):
    """声明文件数所属规模桶；缺失或 0 归 unscoped。"""
    if not scale_files:
        return UNSCOPED
    for name, low, high in SCALE_BUCKETS:
        if scale_files >= low and (high is None or scale_files <= high):
            return name
    return UNSCOPED


def is_quality_base(row):
    """质量指标基准：只计已完成（done）任务。

    活任务状态会随验收动作流转（submit/verify），计入质量指标会使指标
    随验收流程自身漂移（v3.3 修订）。描述性指标不受此限制。
    """
    return row["status"] == "done"


def normalize_kind(value):
    """合法五类原样返回；缺失、空串、非法值统一记为 unclassified（FR-30）。"""
    text = value.strip() if isinstance(value, str) else ""
    return text if text in FAILURE_KINDS else UNCLASSIFIED


def failure_summary(quality):
    """汇总 done 任务的返工失败分类，返回固定六键分布与分类覆盖率（FR-30）。

    分母为返工事件总数而非任务数：多轮返工各计一次，与 history 返工口径一致。
    未归类事件单列 unclassified 桶，剔除即掩盖数据缺口。
    """
    dist = {kind: 0 for kind in FAILURE_KINDS + (UNCLASSIFIED,)}
    for row in quality:
        for event in row.get("rework_events") or []:
            dist[normalize_kind(_event_kind(event))] += 1
    total = sum(dist.values())
    classified = total - dist[UNCLASSIFIED]
    return {
        "failure_dist": dist,
        "failure_coverage": {
            "classified": classified,
            "total": total,
            "pct": round(classified / total * 100, 1) if total else None,
        },
    }


def _event_kind(event):
    """兼容事件字典与旧版纯 failure_kind 值。"""
    return event.get("kind") if isinstance(event, dict) else event


def _event_at(event):
    return event.get("at") if isinstance(event, dict) else None


def _event_task(event, row):
    return event.get("id") if isinstance(event, dict) and event.get("id") else row.get("id")


def scale_summary(quality):
    """按 implement.md 声明文件数分桶汇总 done 任务（FR-36）。

    unscoped 单列，不剔除；桶内一次通过率以本桶 done 任务为分母。
    """
    names = [name for name, _, _ in SCALE_BUCKETS] + [UNSCOPED]
    acc = {name: {"n": 0, "first_pass": 0, "rework_tasks": 0, "cycles": [], "work_cycles": []}
           for name in names}
    for row in quality:
        bucket = scale_bucket(row.get("scale_files"))
        item = acc[bucket]
        item["n"] += 1
        if row.get("reworks", 0) == 0:
            item["first_pass"] += 1
        else:
            item["rework_tasks"] += 1
        if row.get("cycle_h") is not None:
            item["cycles"].append(row["cycle_h"])
        if row.get("work_cycle_h") is not None:
            item["work_cycles"].append(row["work_cycle_h"])
    return {
        name: {
            "n": item["n"],
            "first_pass_rate": round(item["first_pass"] / item["n"] * 100, 1) if item["n"] else None,
            "rework_tasks": item["rework_tasks"],
            "cycle_median_h": pctile_mid(item["cycles"]),
            # 摩擦口径（v3.30）：与 cycle_median_h 并列，供新旧口径对比
            "work_cycle_median_h": pctile_mid(item["work_cycles"]),
        }
        for name, item in acc.items()
    }


CAPABILITY_UNRECORDED = "unrecorded"


def grading_signature(row):
    """能力分组签名（N5）：`<引擎>|<降级接缝逗号列表>`；无降级为 `none`，缺分级为 unrecorded。"""
    grading = row.get("capability_grading")
    if not isinstance(grading, dict) or not grading:
        return CAPABILITY_UNRECORDED
    degraded = sorted(k for k, v in grading.items() if v != "full")
    return f"{row.get('engine') or 'unknown'}|{','.join(degraded) or 'none'}"


def capability_summary(quality):
    """按能力等级与降级接缝分桶汇总 done 任务（N5）；unrecorded 单列，不剔除。"""
    acc = {}
    for row in quality:
        key = grading_signature(row)
        item = acc.setdefault(key, {"n": 0, "first_pass": 0, "rework_tasks": 0, "cycles": []})
        item["n"] += 1
        if row.get("reworks", 0) == 0:
            item["first_pass"] += 1
        else:
            item["rework_tasks"] += 1
        if row.get("cycle_h") is not None:
            item["cycles"].append(row["cycle_h"])
    return {
        key: {
            "n": item["n"],
            "first_pass_rate": round(item["first_pass"] / item["n"] * 100, 1) if item["n"] else None,
            "rework_tasks": item["rework_tasks"],
            "cycle_median_h": pctile_mid(item["cycles"]),
        }
        for key, item in sorted(acc.items())
    }


def _evidence_missing(row):
    """返回任务缺失的证据项列表（空列表=五项齐全）。

    判定口径：engine / capability_grading 非空；executor 缺失在 load_tasks 已规整为
    unknown，故按 unknown 判缺；checks 非空（含 semantic-only 声明项）；三文档确认指纹齐全。
    """
    missing = []
    if not row.get("engine"):
        missing.append("engine")
    if not row.get("capability_grading"):
        missing.append("capability_grading")
    if row.get("ver_executor") in (None, "unknown"):
        missing.append("executor")
    if not (row.get("checks_n") or 0):
        missing.append("checks")
    sha = row.get("artifact_sha256") or {}
    if any(not (sha.get(name) or "") for name in ARTIFACT_NAMES):
        missing.append("artifact_sha256")
    return missing


def evidence_integrity(quality):
    """证据链完整性（FR-42）：done 任务按两个落地时点分层做五项齐全判定。

    分层口径（process-metrics-acceptance-scope 规则 6）：判定对象为任务创建时点 created_at，
    等于边界归入该段（>=），起点为脚本常量；created_at 缺失或非法归 unknown_created，
    不进任何段。两段独立统计、不互斥拆分，primary 的任务集合是 reference 的子集。
    """
    def summary(since):
        since_dt = as_aware(parse_ts(since))
        n = complete = 0
        missing_acc = Counter()
        for row in quality:
            created = as_aware(parse_ts(row.get("created_at")))
            if created is None or created < since_dt:
                continue
            n += 1
            lacking = _evidence_missing(row)
            if lacking:
                missing_acc.update(lacking)
            else:
                complete += 1
        return {
            "since": since,
            "n": n,
            "complete": complete,
            "rate": round(complete / n * 100, 1) if n else None,
            "missing": {k: missing_acc[k] for k in EVIDENCE_CRITERIA if missing_acc.get(k)},
        }

    unknown_created = sum(1 for row in quality if parse_ts(row.get("created_at")) is None)
    return {
        "primary": summary(EVIDENCE_PRIMARY_SINCE),
        "reference": summary(EVIDENCE_REFERENCE_SINCE),
        "unknown_created": unknown_created,
        "criteria": list(EVIDENCE_CRITERIA),
    }


def period_summary(quality, cutoff):
    """按 FR-30 生效时点切分返工事件，返回三段覆盖率（FR-36）。

    after 段另列未分类事件明细；unknown 段只计数不猜测。
    """
    cutoff_dt = as_aware(parse_ts(cutoff)) if isinstance(cutoff, str) else as_aware(cutoff)
    acc = {period: {"classified": 0, "total": 0} for period in PERIODS}
    after_unclassified = []
    for row in quality:
        for event in row.get("rework_events") or []:
            period = period_of(_event_at(event), cutoff_dt)
            item = acc[period]
            item["total"] += 1
            if normalize_kind(_event_kind(event)) != UNCLASSIFIED:
                item["classified"] += 1
            elif period == "after":
                after_unclassified.append({
                    "id": _event_task(event, row),
                    "at": _event_at(event),
                })
    result = {}
    for period, item in acc.items():
        result[period] = {
            "classified": item["classified"],
            "total": item["total"],
            "pct": round(item["classified"] / item["total"] * 100, 1) if item["total"] else None,
        }
    result["after"]["unclassified_events"] = sorted(
        after_unclassified, key=lambda e: (e.get("at") or "", e.get("id") or ""))
    return result


def split_stages(history, created):
    """按 history 相邻事件切分阶段耗时（分钟）。

    blocked 段不计入任何阶段；时间戳缺失的事件仅推动状态游标、不产生耗时。
    返回 {stage: 分钟数}，仅含 STAGE_ORDER 四个阶段。
    """
    stage_min = defaultdict(float)
    cur, start = "planning", created
    for e in history:
        t, to = parse_ts(e.get("at")), e.get("to")
        if t and start and cur in STAGE_ORDER and to in STAGE_ORDER + ("done", "blocked"):
            stage_min[cur] += (t - start).total_seconds() / 60
        cur, start = to, t
    return dict(stage_min)


def work_cycle_hours(created, done_at, work_start=WORK_START, work_end=WORK_END):
    """工作窗周期（小时）：墙钟周期 [created, done_at] 与工作窗交集的小时数，round 2 位。

    任一端点缺失返回 None（与 cycle_h 的 None 语义对齐）。先把两端转为本地时区再
    逐日迭代——工作窗 09:00/18:00 是本地钟面时刻，直接用原 tzinfo 会把窗算成
    原时区钟面；逐日迭代处理跨夜任务（窗外夜间段不计、次日窗内段计入）与
    周末任务（周六周日整段不计）。
    """
    if created is None or done_at is None:
        return None
    start_l = as_aware(created).astimezone()
    end_l = as_aware(done_at).astimezone()
    if start_l >= end_l:
        return 0.0
    total_in = 0.0
    cur = start_l
    tz = start_l.tzinfo
    while cur < end_l:
        day = cur.date()
        seg_end = min(datetime.combine(day, dtime(23, 59, 59), tzinfo=tz), end_l)
        if cur.weekday() < 5:
            ws = datetime.combine(day, work_start, tzinfo=tz)
            we = datetime.combine(day, work_end, tzinfo=tz)
            lo, hi = max(cur, ws), min(seg_end, we)
            if lo < hi:
                total_in += (hi - lo).total_seconds()
        cur = seg_end + timedelta(seconds=1)
    return round(total_in / 3600, 2)


def load_tasks(root, work_start=WORK_START, work_end=WORK_END):
    """只读加载 tasks/*/task.json 与 tasks/archive/*/*/task.json；损坏文件跳过。"""
    paths = (glob.glob(os.path.join(root, "*", "task.json"))
             + glob.glob(os.path.join(root, "archive", "*", "*", "task.json")))
    rows = []
    for p in paths:
        try:
            with open(p, encoding="utf-8") as f:
                d = json.load(f)
        except (OSError, json.JSONDecodeError):
            continue
        created = parse_ts(d.get("created_at"))
        history = d.get("history") or []
        done_at = None
        for e in history:
            if e.get("to") == "done":
                done_at = parse_ts(e.get("at")) or done_at
        if not done_at and d.get("status") == "done":
            done_at = parse_ts(d.get("updated_at"))
        cycle_h = round((done_at - created).total_seconds() / 3600, 2) if created and done_at else None
        # 摩擦口径（v3.30）：墙钟与工作窗交集；端点缺失随 cycle_h 同为 None
        work_cycle_h = work_cycle_hours(created, done_at, work_start, work_end)
        ver = d.get("verification") or {}
        task_id = d.get("id", os.path.basename(os.path.dirname(p)))
        # 规模信号（FR-36）：同目录 implement.md 的声明文件数；缺失或空列表为 None
        scale_files = None
        impl = os.path.join(os.path.dirname(p), "implement.md")
        if os.path.exists(impl):
            try:
                with open(impl, encoding="utf-8") as f:
                    parsed = parse_implement_files(f.read())
            except OSError:
                parsed = []
            scale_files = len(parsed) or None
        rows.append({
            "id": task_id,
            "status": d.get("status"),
            "parent": d.get("parent"),
            "cycle_h": cycle_h,
            "work_cycle_h": work_cycle_h,
            "scale_files": scale_files,
            "reworks": sum(1 for e in history if e.get("from") == "checking" and e.get("to") == "implementing"),
            # 返工事件分类（FR-30）：比 reworks 多计 checking→blocked，不改既有返工口径
            "rework_events": [{"id": task_id, "at": e.get("at"), "kind": e.get("failure_kind")}
                              for e in history
                              if e.get("from") == "checking" and e.get("to") in REWORK_TARGETS],
            "blocked": any(e.get("to") == "blocked" for e in history),
            "stage_min": split_stages(history, created),
            "ver_status": ver.get("status"),
            "ver_executor": ver.get("executor") or "unknown",
            # 能力分级（N5）：引擎 + 接缝等级；缺失的任务归 unrecorded，不推断
            "engine": d.get("engine"),
            "capability_grading": d.get("capability_grading"),
            "interventions": len(history) + len(d.get("progress_notes") or []),
            # 证据链完整性（FR-42）：创建时点原样保留供分层判定；checks 与三文档确认指纹供五项判定
            "created_at": d.get("created_at"),
            "checks_n": len(ver.get("checks") or []),
            "artifact_sha256": {name: ((d.get("artifacts") or {}).get(name) or {}).get("sha256")
                                for name in ARTIFACT_NAMES},
        })
    return rows


def pctile_mid(values):
    return round(statistics.median(values), 1) if values else None


def aggregate(rows, fr30_effective_at=FR30_EFFECTIVE_AT):
    total = len(rows)
    done = sum(1 for r in rows if r["status"] == "done")
    cycles = [r["cycle_h"] for r in rows if r["cycle_h"] is not None]
    work_cycles = [r["work_cycle_h"] for r in rows if r.get("work_cycle_h") is not None]
    # 质量指标统一基于 done 子集：活任务（含验收失败回退中的任务）不参与
    quality = [r for r in rows if is_quality_base(r)]
    first_pass = sum(1 for r in quality if r["reworks"] == 0)
    agg = {
        "total": total,
        "done": done,
        "status_dist": dict(Counter(r["status"] for r in rows)),
        "first_pass_base": len(quality),
        "first_pass_rate": round(first_pass / len(quality) * 100, 1) if quality else None,
        "rework_tasks": sum(1 for r in quality if r["reworks"] > 0),
        "rework_total": sum(r["reworks"] for r in quality),
        "blocked_rate": round(sum(1 for r in rows if r["blocked"]) / total * 100, 1) if total else None,
        "ver_status_dist": dict(Counter(r["ver_status"] for r in quality)),
        "ver_executor_dist": dict(Counter(r["ver_executor"] for r in quality)),
        "interventions_median": pctile_mid([r["interventions"] for r in rows]),
        "cycle": {
            "n": len(cycles),
            "median_h": pctile_mid(cycles),
            "mean_h": round(statistics.mean(cycles), 1) if cycles else None,
            "min_h": min(cycles) if cycles else None,
            "max_h": max(cycles) if cycles else None,
        },
        # 摩擦口径（v3.30）：与 cycle 同构键组，基于 work_cycle_h 非空的全量任务
        "work_cycle": {
            "n": len(work_cycles),
            "median_h": pctile_mid(work_cycles),
            "mean_h": round(statistics.mean(work_cycles), 1) if work_cycles else None,
            "min_h": min(work_cycles) if work_cycles else None,
            "max_h": max(work_cycles) if work_cycles else None,
        },
        "stage_median_min": {},
    }
    for stage in STAGE_ORDER:
        vals = [r["stage_min"][stage] for r in rows if r["stage_min"].get(stage)]
        agg["stage_median_min"][stage] = pctile_mid(vals)
    agg.update(failure_summary(quality))
    # FR-36 新增：规模分桶与 FR-30 生效时点分层；既有键语义不变
    agg["fr30_effective_at"] = fr30_effective_at
    agg["scale_buckets"] = scale_summary(quality)
    agg["failure_coverage_by_period"] = period_summary(quality, fr30_effective_at)
    # N5 新增：能力等级与降级接缝分组；既有键语义不变
    agg["capability_buckets"] = capability_summary(quality)
    # FR-42 新增：证据链完整性双时点分层；既有键语义不变
    agg["evidence_integrity"] = evidence_integrity(quality)
    return agg


def render_md(agg, root, work_start=WORK_START, work_end=WORK_END):
    c = agg["cycle"]
    wc = agg["work_cycle"]
    lines = [
        "# aof 任务质量基线报告",
        "",
        f"> 数据源：`{root}/`（含 archive），共 {agg['total']} 个任务（done {agg['done']}）。aof-metrics 只读生成。",
        "> 注意：样本为本仓单机单人的任务实例，可作内部基线，不能代表组织水平。",
        "> 口径：质量指标（一次通过率/返工/验收分布）仅基于已完成 done 任务，活任务不参与，避免验收动作造成自指漂移。",
        f"> FR-30 生效时点：{agg['fr30_effective_at']}（可用 --fr30-effective-at 覆盖）。",
        f"> 工作窗口径：周一至周五 {work_start.strftime('%H:%M')}–{work_end.strftime('%H:%M')} 本地时区"
        f"（默认常量，可用 --work-start/--work-end 覆盖起止钟点）；"
        "工作窗周期 = 墙钟周期与工作窗交集，确认等待与人未响应仍计入，剔除的只有非工作时间等待（v3.30）。",
        "> 任务规模信号：implement.md「涉及文件列表」的声明文件数；分桶 ≤5 / 6–15 / 16+，不可解析归 unscoped。",
        "> 能力分组：按 task.json 的 engine + 降级接缝签名分桶；缺分级的任务归 unrecorded，不推断。",
        "",
        "## 核心指标",
        "",
        "| 指标 | 数值 |",
        "| --- | --- |",
        f"| 一次通过率 | {agg['first_pass_rate']}%（分母 {agg['first_pass_base']} 个已完成 done 任务；返工任务 {agg['rework_tasks']} 个，累计返工 {agg['rework_total']} 次） |",
        f"| 任务周期（中位/均值/最短/最长，小时） | {c['median_h']} / {c['mean_h']} / {c['min_h']} / {c['max_h']} |",
        f"| 工作窗周期（中位/均值/最短/最长，小时） | {wc['median_h']} / {wc['mean_h']} / {wc['min_h']} / {wc['max_h']} |",
        f"| blocked 率 | {agg['blocked_rate']}% |",
        f"| 人工干预（中位，history+notes 条） | {agg['interventions_median']} |",
        "",
        "## 任务规模分桶",
        "",
        "> 口径：按 done 任务的 implement.md 声明文件数分桶；unscoped 为缺失或解析为空的任务，不剔除。",
        "",
        "| 规模桶 | 任务数 | 一次通过率 | 返工任务 | 周期中位（小时） | 工作窗周期中位（小时） |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    for bucket, item in agg["scale_buckets"].items():
        fp = f"{item['first_pass_rate']}%" if item["first_pass_rate"] is not None else "—"
        lines.append(f"| {bucket} | {item['n']} | {fp} | {item['rework_tasks']} | "
                     f"{item['cycle_median_h']} | {item['work_cycle_median_h']} |")
    lines += [
        "",
        "## 能力等级分组",
        "",
        "> 口径：按 done 任务的 engine 与降级接缝集合分桶；`unrecorded` 为缺能力分级的任务，不剔除。",
        "> 样本量小，分组读数仅作观察，不作 Go/No-Go 依据。",
        "",
        "| 能力签名 | 任务数 | 一次通过率 | 返工任务 | 周期中位（小时） |",
        "| --- | --- | --- | --- | --- |",
    ]
    for key, item in agg["capability_buckets"].items():
        fp = f"{item['first_pass_rate']}%" if item["first_pass_rate"] is not None else "—"
        lines.append(f"| {key} | {item['n']} | {fp} | {item['rework_tasks']} | {item['cycle_median_h']} |")
    ei = agg["evidence_integrity"]
    lines += [
        "",
        "## 证据链完整性",
        "",
        "> 口径：done 任务按创建时点分层（等于边界归入该段）；五项齐全 = engine / "
        "capability_grading / executor / checks / 三文档确认指纹均非空；两段独立统计不互斥，"
        "缺项列为缺失该证据项的任务数；创建时点缺失的任务不分层、单列。",
        "",
        "| 分层 | 起点 | 任务数 | 五项齐全 | 完整率 | 缺项 |",
        "| --- | --- | --- | --- | --- | --- |",
    ]
    ei_labels = (("primary", "主口径（grading 落地后）"), ("reference", "参照组（engine 落地后）"))
    for key, label in ei_labels:
        item = ei[key]
        rate = f"{item['rate']}%" if item["rate"] is not None else "—"
        miss = "、".join(f"{k}×{v}" for k, v in item["missing"].items()) or "—"
        lines.append(f"| {label} | {item['since']} | {item['n']} | {item['complete']} | {rate} | {miss} |")
    lines.append(f"\n创建时点缺失、无法分层的 done 任务：{ei['unknown_created']} 个（不剔除）。")
    lines += [
        "",
        "## 阶段耗时中位（分钟）",
        "",
        "| 阶段 | 中位耗时 |",
        "| --- | --- |",
    ]
    for stage in STAGE_ORDER:
        lines.append(f"| {stage} | {agg['stage_median_min'][stage]} |")
    lines += [
        "",
        "## 验收分布",
        "",
        f"- 结论：{agg['ver_status_dist']}",
        f"- 执行器：{agg['ver_executor_dist']}",
        "",
        "## 返工失败分类",
        "",
        "> 口径：仅统计 done 任务的返工事件（checking→implementing / checking→blocked）；"
        "unclassified 为未归类返工，不剔除。",
        "",
        "| 分类 | 次数 | 占比 |",
        "| --- | --- | --- |",
    ]
    cov = agg["failure_coverage"]
    for kind, n in agg["failure_dist"].items():
        share = f"{n / cov['total'] * 100:.1f}%" if cov["total"] else "—"
        lines.append(f"| {kind} | {n} | {share} |")
    pct_txt = f"{cov['pct']}%" if cov["pct"] is not None else "—"
    lines += [
        "",
        f"分类覆盖率：{pct_txt}（{cov['classified']}/{cov['total']} 次返工已归类）",
        "",
        "## 失败分类生效时点分层",
        "",
        f"> 口径：返工事件 at 与生效时点 {agg['fr30_effective_at']} 比较；"
        "缺失或非法时间戳归 unknown，分母含逃生阀事件。",
        "",
        "| 期间 | 已分类 | 返工事件 | 覆盖率 |",
        "| --- | --- | --- | --- |",
    ]
    labels = {"before": "生效前", "after": "生效后", "unknown": "时间未知"}
    for period in PERIODS:
        item = agg["failure_coverage_by_period"][period]
        period_pct = f"{item['pct']}%" if item["pct"] is not None else "—"
        lines.append(f"| {labels[period]} | {item['classified']} | {item['total']} | {period_pct} |")
    after_events = agg["failure_coverage_by_period"]["after"].get("unclassified_events") or []
    if after_events:
        lines += ["", "生效后未分类事件（不剔除）："]
        for event in after_events:
            lines.append(f"- `{event['id']}`：{event['at'] or '时间缺失'}")
    lines += [
        "",
        "## 状态分布",
        "",
        f"- {agg['status_dist']}",
        "",
    ]
    return "\n".join(lines)


def parse_hhmm(value):
    """解析 HH:MM 钟点为 time；非法返回 None。"""
    m = re.fullmatch(r"(\d{1,2}):(\d{2})", (value or "").strip())
    if not m:
        return None
    try:
        return dtime(int(m.group(1)), int(m.group(2)))
    except ValueError:
        return None


def main():
    # 与 task.py 一致：无论终端 locale 如何，管道输出统一 UTF-8，供自检与下游按 UTF-8 解码
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser(description="aof 任务质量基线报告（aof-metrics）")
    ap.add_argument("--root", default="tasks", help="任务根目录（默认 tasks）")
    ap.add_argument("--json", action="store_true", help="输出 JSON 而非 Markdown")
    ap.add_argument("--out", default=None, help="报告写入路径（默认打印到 stdout）")
    ap.add_argument("--fr30-effective-at", default=FR30_EFFECTIVE_AT,
                    help=f"FR-30 生效时点（ISO8601，默认 {FR30_EFFECTIVE_AT}）")
    ap.add_argument("--work-start", default="09:00",
                    help="工作窗开始（HH:MM，默认 09:00，工作日固定周一至周五）")
    ap.add_argument("--work-end", default="18:00",
                    help="工作窗结束（HH:MM，默认 18:00，工作日固定周一至周五）")
    args = ap.parse_args()

    if not os.path.isdir(args.root):
        print(f"错误：任务根目录不存在：{args.root}", file=sys.stderr)
        return 2
    if parse_ts(args.fr30_effective_at) is None:
        ap.error(f"--fr30-effective-at 不是合法 ISO8601 时间戳：{args.fr30_effective_at}")
    work_start = parse_hhmm(args.work_start)
    if work_start is None:
        ap.error(f"--work-start 不是合法 HH:MM：{args.work_start}")
    work_end = parse_hhmm(args.work_end)
    if work_end is None:
        ap.error(f"--work-end 不是合法 HH:MM：{args.work_end}")
    if work_start >= work_end:
        ap.error(f"--work-start 必须早于 --work-end：{args.work_start} >= {args.work_end}")
    agg = aggregate(load_tasks(args.root, work_start, work_end),
                    fr30_effective_at=args.fr30_effective_at)
    if args.json:
        out = json.dumps(agg, ensure_ascii=False, indent=2)
    else:
        out = render_md(agg, args.root, work_start, work_end)
    if args.out:
        with open(args.out, "w", encoding="utf-8", newline="\n") as f:
            f.write(out)
        print(f"报告已写入：{args.out}")
    else:
        print(out)
    return 0


if __name__ == "__main__":
    sys.exit(main())
