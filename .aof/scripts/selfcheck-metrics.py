#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-metrics 自检 —— 在临时目录构造 4 类任务，端到端验证指标口径与 CLI 行为。

覆盖任务 2026-11-10-aof-metrics-probe FR-01/02/03/04：已验收分母、blocked 段排除、
返工计数、双格式一致、--out 写文件、异常路径退出码 2。
仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库真实 tasks/，可随时重复执行。

用法：python skills/scripts/selfcheck-metrics.py
"""
import json
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import FAILURES, check, exit_code

HERE = Path(__file__).resolve().parent
METRICS_PY = HERE / "aof-metrics.py"
BASE = datetime(2026, 11, 1, 10, 0, 0, tzinfo=timezone(timedelta(hours=8)))


def ts(minutes):
    return (BASE + timedelta(minutes=minutes)).isoformat()


def write_task(root, tid, status, history, verification=None, notes=0):
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    task = {
        "id": tid, "title": tid, "slug": tid, "owner": "selftest",
        "status": status, "created_at": ts(0),
        "updated_at": history[-1]["at"] if history else ts(0),
        "history": history,
        "progress_notes": [f"note-{i}" for i in range(notes)],
    }
    if verification is not None:
        task["verification"] = verification
    (d / "task.json").write_text(json.dumps(task, ensure_ascii=False), encoding="utf-8")


def run_metrics(root, *args):
    return subprocess.run([sys.executable, str(METRICS_PY), *args],
                          cwd=str(root), capture_output=True, text=True,
                          encoding="utf-8", errors="replace")


def case_dataset(root):
    """4 类任务：planning 未验收 / 一次通过 done / 两次返工 done / blocked 未完成。"""
    # T1 planning：不进分母
    write_task(root, "2026-11-01-t1-planning", "planning",
               [{"at": ts(5), "from": "planning", "to": "designing"}])
    # T2 一次通过：checking 30 分钟后 done
    h2 = [
        {"at": ts(30), "from": "planning", "to": "designing"},
        {"at": ts(60), "from": "designing", "to": "implementing"},
        {"at": ts(90), "from": "implementing", "to": "checking"},
        {"at": ts(120), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-01-t2-pass", "done", h2,
               verification={"status": "passed", "executor": "subagent"})
    # T3 两次返工：checking→implementing ×2
    h3 = [
        {"at": ts(10), "from": "planning", "to": "designing"},
        {"at": ts(20), "from": "designing", "to": "implementing"},
        {"at": ts(30), "from": "implementing", "to": "checking"},
        {"at": ts(40), "from": "checking", "to": "implementing"},
        {"at": ts(50), "from": "implementing", "to": "checking"},
        {"at": ts(60), "from": "checking", "to": "implementing"},
        {"at": ts(80), "from": "implementing", "to": "checking"},
        {"at": ts(100), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-01-t3-rework", "done", h3,
               verification={"status": "passed", "executor": "subagent"}, notes=2)
    # T4 blocked 未完成：blocked 段不计阶段
    h4 = [
        {"at": ts(10), "from": "planning", "to": "blocked"},
        {"at": ts(70), "from": "blocked", "to": "implementing"},
    ]
    write_task(root, "2026-11-01-t4-blocked", "implementing", h4)


def case_metrics(root):
    case_dataset(root)
    p = run_metrics(root, "--json")
    check("M-01 退出码 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    agg = json.loads(p.stdout)

    check("M-02 总数 4 / done 2", agg["total"] == 4 and agg["done"] == 2, json.dumps(agg["status_dist"]))
    # 分母 = T2 + T3（只计 done）；T1 planning、T4 implementing 均为活任务，不计
    check("M-03 质量基准分母 2（只计 done 任务）", agg["first_pass_base"] == 2,
          f"first_pass_base={agg['first_pass_base']}")
    check("M-04 一次通过率 50.0%（1/2）", agg["first_pass_rate"] == 50.0, str(agg["first_pass_rate"]))
    check("M-05 返工任务 1 个 / 累计 2 次", agg["rework_tasks"] == 1 and agg["rework_total"] == 2,
          f"{agg['rework_tasks']}/{agg['rework_total']}")
    check("M-06 blocked 率 25.0%", agg["blocked_rate"] == 25.0, str(agg["blocked_rate"]))
    # 周期：T2 = 120 分钟 = 2.0h；T3 = 100 分钟 ≈ 1.67h → 中位 (2.0+1.67)/2 = 1.83（n=2）
    check("M-07 周期 n=2 且数值在 [1.6, 2.1]", agg["cycle"]["n"] == 2 and 1.6 <= agg["cycle"]["median_h"] <= 2.1,
          json.dumps(agg["cycle"]))
    # 阶段：T4 planning 10 分钟后 blocked→implementing 60 分钟不计
    # planning 段：T1=5, T2=30, T3=10, T4=10 → 中位 10.0
    check("M-08 planning 阶段中位 10.0（blocked 段排除）",
          agg["stage_median_min"]["planning"] == 10.0, json.dumps(agg["stage_median_min"]))
    # implementing 段：T2=30，T3=10+10+20=40（T4 blocked 后首段不计）→ 中位 35.0
    check("M-09 implementing 阶段中位 35.0", agg["stage_median_min"]["implementing"] == 35.0,
          json.dumps(agg["stage_median_min"]))
    # 执行器/验收结论：质量指标基于 done 子集，T1、T4 活任务的默认 executor 不参与
    check("M-10 执行器分布仅含 done 子集（subagent=2）",
          agg["ver_executor_dist"] == {"subagent": 2},
          json.dumps(agg["ver_executor_dist"]))
    # 人工干预：T1=1, T2=4, T3=8+2=10, T4=2 → 中位 (4+2)/2=3.0（描述性指标，全量）
    check("M-11 干预计数中位 3.0", agg["interventions_median"] == 3.0, str(agg["interventions_median"]))

    # 自指防护：把活任务 T4 改成送检后验收失败回退的状态，质量指标不得改变
    p4 = root / "tasks" / "2026-11-01-t4-blocked" / "task.json"
    d4 = json.loads(p4.read_text(encoding="utf-8"))
    d4["status"] = "checking"
    d4["verification"] = {"status": "failed", "executor": "subagent"}
    d4["history"].append({"at": ts(80), "from": "checking", "to": "implementing",
                          "note": "验收失败：模拟"})
    p4.write_text(json.dumps(d4, ensure_ascii=False), encoding="utf-8")
    agg2 = json.loads(run_metrics(root, "--json").stdout)
    keys = ("first_pass_base", "first_pass_rate", "rework_tasks", "rework_total",
            "ver_status_dist", "ver_executor_dist")
    check("M-19 活任务送检/失败回退不改变任何质量指标",
          all(agg2[k] == agg[k] for k in keys),
          "; ".join(f"{k}: {agg[k]} → {agg2[k]}" for k in keys if agg2[k] != agg[k]))


def case_dual_format(root):
    case_dataset(root)
    pj = run_metrics(root, "--json")
    pm = run_metrics(root)
    check("M-12 Markdown 模式退出码 0", pm.returncode == 0, (pm.stdout + pm.stderr).strip())
    aj = json.loads(pj.stdout)
    # Markdown 关键数值与 JSON 一致
    ok = (f"{aj['first_pass_rate']}%" in pm.stdout
          and f"分母 {aj['first_pass_base']} 个已完成 done 任务" in pm.stdout
          and f"累计返工 {aj['rework_total']} 次" in pm.stdout)
    check("M-13 Markdown 与 JSON 数值一致", ok,
          pm.stdout[:200])
    out = root / "report.md"
    po = run_metrics(root, "--out", str(out))
    check("M-14 --out 写文件成功", po.returncode == 0 and out.exists(), (po.stdout + po.stderr).strip())
    if out.exists():
        # print() 会比写文件多一个行尾换行，比较时归一化
        check("M-15 --out 内容与 stdout 模式一致",
              out.read_text(encoding="utf-8").rstrip("\n") == pm.stdout.rstrip("\n"),
              "文件内容与 stdout 不一致")


def case_edge(root):
    pe = run_metrics(root, "--root", "no-such-dir")
    check("M-16 异常路径退出码 2", pe.returncode == 2, (pe.stdout + pe.stderr).strip())
    # 空目录：正常退出、无指标不崩溃
    (root / "tasks").mkdir(parents=True, exist_ok=True)
    pe2 = run_metrics(root, "--json")
    agg = json.loads(pe2.stdout)
    check("M-17 空任务目录输出 None 指标", pe2.returncode == 0 and agg["total"] == 0
          and agg["first_pass_rate"] is None, pe2.stdout[:200])
    # 损坏 JSON 跳过
    (root / "tasks" / "broken-task").mkdir()
    (root / "tasks" / "broken-task" / "task.json").write_text("{not json", encoding="utf-8")
    pe3 = run_metrics(root, "--json")
    check("M-18 损坏 JSON 跳过不崩溃", pe3.returncode == 0 and json.loads(pe3.stdout)["total"] == 0,
          (pe3.stdout + pe3.stderr).strip()[:200])


def case_failure_kinds(root):
    """分类数据集：两轮已分类返工 / 一轮未分类返工 / 一次 checking→blocked 的 env-blocked。"""
    h_kind = [
        {"at": ts(10), "from": "planning", "to": "designing"},
        {"at": ts(20), "from": "designing", "to": "implementing"},
        {"at": ts(30), "from": "implementing", "to": "checking"},
        {"at": ts(40), "from": "checking", "to": "implementing", "failure_kind": "test-fail"},
        {"at": ts(50), "from": "implementing", "to": "checking"},
        {"at": ts(60), "from": "checking", "to": "implementing", "failure_kind": "scope-creep"},
        {"at": ts(80), "from": "implementing", "to": "checking"},
        {"at": ts(90), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-02-t1-kinds", "done", h_kind,
               verification={"status": "passed", "executor": "subagent"})
    h_plain = [
        {"at": ts(10), "from": "planning", "to": "designing"},
        {"at": ts(20), "from": "designing", "to": "implementing"},
        {"at": ts(30), "from": "implementing", "to": "checking"},
        {"at": ts(40), "from": "checking", "to": "implementing"},
        {"at": ts(60), "from": "implementing", "to": "checking"},
        {"at": ts(70), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-02-t2-plain", "done", h_plain,
               verification={"status": "passed", "executor": "subagent"})
    h_env = [
        {"at": ts(10), "from": "planning", "to": "designing"},
        {"at": ts(20), "from": "designing", "to": "implementing"},
        {"at": ts(30), "from": "implementing", "to": "checking"},
        {"at": ts(40), "from": "checking", "to": "blocked", "failure_kind": "env-blocked"},
        {"at": ts(50), "from": "blocked", "to": "implementing"},
        {"at": ts(60), "from": "implementing", "to": "checking"},
        {"at": ts(70), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-02-t3-env", "done", h_env,
               verification={"status": "passed", "executor": "subagent"})

    agg = json.loads(run_metrics(root, "--json").stdout)
    expected = {"doc-mismatch": 0, "test-fail": 1, "scope-creep": 1,
                "incomplete": 0, "env-blocked": 1, "unclassified": 1}
    check("M-20 分类分布固定六键且数值符合构造", agg["failure_dist"] == expected,
          json.dumps(agg["failure_dist"]))
    cov = agg["failure_coverage"]
    check("M-21 覆盖率分母为返工事件总数（3/4）",
          cov["classified"] == 3 and cov["total"] == 4 and cov["pct"] == 75.0, json.dumps(cov))
    check("M-21 分布加总等于 total",
          sum(agg["failure_dist"].values()) == cov["total"], json.dumps(agg["failure_dist"]))
    # checking→blocked 只进分类分布，不改既有返工口径（3 次 checking→implementing，不含 env 的 blocked）
    check("M-21 blocked 返工不计入 rework_total", agg["rework_total"] == 3, str(agg["rework_total"]))

    # M-23：补充分类不改变任何既有质量指标，但分布随之变化（证明条目被读取）
    keys = ("first_pass_base", "first_pass_rate", "rework_tasks", "rework_total",
            "ver_status_dist", "ver_executor_dist")
    p2 = root / "tasks" / "2026-11-02-t2-plain" / "task.json"
    d2 = json.loads(p2.read_text(encoding="utf-8"))
    for e in d2["history"]:
        if e.get("from") == "checking" and e.get("to") == "implementing":
            e["failure_kind"] = "incomplete"
    p2.write_text(json.dumps(d2, ensure_ascii=False), encoding="utf-8")
    agg2 = json.loads(run_metrics(root, "--json").stdout)
    check("M-23 补充分类不改变既有质量指标",
          all(agg2[k] == agg[k] for k in keys),
          "; ".join(f"{k}: {agg[k]} → {agg2[k]}" for k in keys if agg2[k] != agg[k]))
    check("M-23 分类补录后 unclassified 归零",
          agg2["failure_dist"]["incomplete"] == 1 and agg2["failure_dist"]["unclassified"] == 0,
          json.dumps(agg2["failure_dist"]))


def write_implement(root, tid, count):
    path = root / "tasks" / tid / "implement.md"
    lines = ["# 实现计划", "", "## 2. 涉及文件列表", ""]
    lines += [f"- `src/file_{i}.py`" for i in range(count)]
    path.write_text("\n".join(lines) + "\n", encoding="utf-8")


def case_scale_and_period(root):
    """FR-36：规模分桶（含 unscoped）与 FR-30 生效时点分层（含边界与 unknown）。"""
    done_ver = {"status": "passed", "executor": "subagent"}
    h1 = [
        {"at": ts(10), "from": "planning", "to": "implementing"},
        {"at": ts(20), "from": "implementing", "to": "checking"},
        {"at": ts(30), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-03-t1-small", "done", h1, verification=done_ver)
    write_implement(root, "2026-11-03-t1-small", 4)

    h2 = [
        {"at": ts(10), "from": "planning", "to": "implementing"},
        {"at": ts(20), "from": "implementing", "to": "checking"},
        {"at": "2026-11-11T15:00:00+08:00", "from": "checking", "to": "implementing",
         "failure_kind": "test-fail"},
        {"at": ts(40), "from": "implementing", "to": "checking"},
        {"at": ts(50), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-03-t2-mid", "done", h2, verification=done_ver)
    write_implement(root, "2026-11-03-t2-mid", 10)

    h3 = [
        {"at": ts(10), "from": "planning", "to": "implementing"},
        {"at": ts(20), "from": "implementing", "to": "checking"},
        {"at": "2026-11-11T15:31:48+08:00", "from": "checking", "to": "implementing",
         "failure_kind": "doc-mismatch"},
        {"at": ts(40), "from": "implementing", "to": "checking"},
        {"at": "2026-11-11T16:00:00+08:00", "from": "checking", "to": "implementing"},
        {"at": ts(60), "from": "implementing", "to": "checking"},
        {"at": ts(70), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-03-t3-large", "done", h3, verification=done_ver)
    write_implement(root, "2026-11-03-t3-large", 20)

    h4 = [
        {"at": ts(10), "from": "planning", "to": "implementing"},
        {"at": ts(20), "from": "implementing", "to": "checking"},
        {"at": None, "from": "checking", "to": "implementing", "failure_kind": "incomplete"},
        {"at": ts(40), "from": "implementing", "to": "checking"},
        {"at": ts(50), "from": "checking", "to": "done"},
    ]
    write_task(root, "2026-11-03-t4-unscoped", "done", h4, verification=done_ver)

    agg = json.loads(run_metrics(root, "--json").stdout)
    buckets = agg["scale_buckets"]
    check("M-24 规模四桶 n 符合构造且加总等于 done",
          [buckets[b]["n"] for b in ("≤5", "6–15", "16+", "unscoped")] == [1, 1, 1, 1]
          and sum(buckets[b]["n"] for b in buckets) == agg["done"],
          json.dumps(buckets))
    check("M-25 桶内一次通过率符合构造",
          buckets["≤5"]["first_pass_rate"] == 100.0
          and buckets["6–15"]["first_pass_rate"] == 0.0
          and buckets["unscoped"]["first_pass_rate"] == 0.0,
          json.dumps(buckets))

    periods = agg["failure_coverage_by_period"]
    check("M-26 期间分层含边界归 after 与 unknown",
          periods["before"]["total"] == 1 and periods["after"]["total"] == 2
          and periods["unknown"]["total"] == 1
          and periods["after"]["classified"] == 1 and periods["after"]["pct"] == 50.0,
          json.dumps(periods))
    check("M-26 after 未分类事件逐条列出",
          len(periods["after"]["unclassified_events"]) == 1
          and periods["after"]["unclassified_events"][0]["id"] == "2026-11-03-t3-large",
          json.dumps(periods["after"]))

    pm = run_metrics(root)
    check("M-29 Markdown 规模与期间段数值和 JSON 一致",
          "| ≤5 | 1 | 100.0% | 0 |" in pm.stdout
          and "| 生效后 | 1 | 2 | 50.0% |" in pm.stdout
          and "`2026-11-03-t3-large`" in pm.stdout,
          pm.stdout[:400])

    override = json.loads(run_metrics(root, "--json", "--fr30-effective-at",
                                      "2026-11-11T15:45:00+08:00").stdout)
    check("M-27 --fr30-effective-at 覆盖改变期间归属",
          override["failure_coverage_by_period"]["before"]["total"] == 2
          and override["failure_coverage_by_period"]["after"]["total"] == 1,
          json.dumps(override["failure_coverage_by_period"]))

    bad = run_metrics(root, "--json", "--fr30-effective-at", "not-a-time")
    check("M-28 非法 --fr30-effective-at 退出码 2", bad.returncode == 2,
          (bad.stdout + bad.stderr).strip())


def case_kind_empty(tmp):
    root = tmp
    (root / "tasks").mkdir(parents=True, exist_ok=True)
    agg = json.loads(run_metrics(root, "--json").stdout)
    check("M-22 无返工时六键全 0", set(agg["failure_dist"]) == {
        "doc-mismatch", "test-fail", "scope-creep", "incomplete", "env-blocked", "unclassified"}
        and sum(agg["failure_dist"].values()) == 0, json.dumps(agg["failure_dist"]))
    cov = agg["failure_coverage"]
    check("M-22 无返工时 total=0、pct=None",
          cov == {"classified": 0, "total": 0, "pct": None}, json.dumps(cov))


def write_evidence_task(root, tid, created_at, engine="claude_code", grading=True,
                        executor="subagent", checks=1, sha=None):
    """证据链完整性用例构造：五项字段与创建时点可控，artifacts 带三文档确认指纹。"""
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    digest = sha if sha is not None else {"prd": "p", "design": "d", "implement": "i"}
    task = {
        "id": tid, "title": tid, "slug": tid, "owner": "selftest",
        "status": "done", "created_at": created_at, "updated_at": ts(120),
        "engine": engine,
        "capability_grading": {"skills_assembly": "full", "command_surface": "full",
                               "hook_events": "full", "sub_agents": "full"} if grading else None,
        "verification": {"status": "passed", "executor": executor,
                         "checks": [{"id": f"c{i}"} for i in range(checks)]},
        "artifacts": {name: {"path": f"{name}.md", "approved_at": ts(90),
                             "approved_by": "selftest", "sha256": digest.get(name)}
                      for name in ("prd", "design", "implement")},
        "history": [{"at": ts(120), "from": "checking", "to": "done"}],
        "progress_notes": [],
    }
    (d / "task.json").write_text(json.dumps(task, ensure_ascii=False), encoding="utf-8")


def case_evidence(root):
    """FR-42：五项判定、双时点分层、边界归属、创建时点缺失与 Markdown 一致。"""
    write_evidence_task(root, "2026-11-20-e-complete-a", "2026-11-20T10:00:00+08:00")
    write_evidence_task(root, "2026-11-20-e-complete-b", "2026-11-21T10:00:00+08:00")
    write_evidence_task(root, "2026-11-20-e-no-grading", "2026-11-20T11:00:00+08:00", grading=False)
    write_evidence_task(root, "2026-11-15-e-transition", "2026-11-15T10:00:00+08:00", grading=False)
    write_evidence_task(root, "2026-11-19-e-boundary", "2026-11-19T10:46:20+08:00")
    write_evidence_task(root, "2026-11-20-e-unknown", None)
    p = run_metrics(root, "--json")
    check("M-30 退出码 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    ei = json.loads(p.stdout)["evidence_integrity"]
    primary = ei["primary"]
    check("M-30 主口径分母与齐全数符合构造",
          primary["n"] == 4 and primary["complete"] == 3 and primary["rate"] == 75.0,
          json.dumps(primary))
    check("M-31 缺项按键计数", primary["missing"] == {"capability_grading": 1},
          json.dumps(primary["missing"]))
    check("M-32 边界等值归主口径且过渡期任务只进参照组",
          ei["reference"]["n"] == 5 and ei["reference"]["missing"] == {"capability_grading": 2}
          and ei["reference"]["complete"] == 3,
          json.dumps(ei["reference"]))
    check("M-32 创建时点缺失归 unknown 不分层", ei["unknown_created"] == 1, json.dumps(ei))
    pm = run_metrics(root)
    check("M-33 Markdown 证据链节与 JSON 一致",
          "## 证据链完整性" in pm.stdout
          and "| 主口径（grading 落地后） | 2026-11-19T10:46:20+08:00 | 4 | 3 | 75.0% |" in pm.stdout
          and "创建时点缺失、无法分层的 done 任务：1 个" in pm.stdout,
          pm.stdout[:600])


def case_work_cycle(root):
    """v3.30 摩擦口径：work_cycle 键组、work≤cycle 不变量、CLI 覆盖、桶内键、双格式。

    用绝对时间戳构造（不依赖 BASE 的星期）：W1 跨夜任务（周三 20:00 → 周四 10:00，
    窗内仅周四 09:00–10:00 共 1.0h）；W2 全窗内任务（周三 10:00 → 12:00，2.0h）。
    2026-11-25 为周三、2026-11-26 为周四。
    """
    for tid, created, done in (
            ("2026-11-25-w1-overnight", "2026-11-25T20:00:00+08:00", "2026-11-26T10:00:00+08:00"),
            ("2026-11-25-w2-inwindow", "2026-11-25T10:00:00+08:00", "2026-11-25T12:00:00+08:00")):
        d = root / "tasks" / tid
        d.mkdir(parents=True, exist_ok=True)
        (d / "task.json").write_text(json.dumps({
            "id": tid, "status": "done", "created_at": created,
            "updated_at": done,
            "history": [{"from": "planning", "to": "done", "at": done}],
        }, ensure_ascii=False), encoding="utf-8")
    pj = run_metrics(root, "--json")
    check("M-34 work_cycle 退出码 0", pj.returncode == 0, (pj.stdout + pj.stderr).strip())
    agg = json.loads(pj.stdout)
    wc = agg["work_cycle"]
    # W1 墙钟 14.0h/工作窗 1.0h；W2 墙钟 2.0h/工作窗 2.0h → 中位 (1.0+2.0)/2
    check("M-34 work_cycle 键组 n=2 中位 1.5",
          wc["n"] == 2 and wc["median_h"] == 1.5, json.dumps(wc))
    check("M-35 work_cycle 中位 ≤ cycle 中位（不变量）",
          wc["median_h"] <= agg["cycle"]["median_h"],
          f"{wc['median_h']} vs {agg['cycle']['median_h']}")
    buckets = agg["scale_buckets"]
    uns = buckets.get("unscoped") or {}
    check("M-36 规模桶含 work_cycle_median_h 且 ≤ cycle_median_h",
          uns.get("work_cycle_median_h") == 1.5 and uns.get("cycle_median_h") == 8.0,
          json.dumps({k: uns.get(k) for k in ("n", "cycle_median_h", "work_cycle_median_h")}))
    # CLI 覆盖窗 19:00–23:00：W1 窗内仅周三 20:00–23:00 共 3.0h；W2 窗内 0.0h → 中位 1.5
    po = run_metrics(root, "--json", "--work-start", "19:00", "--work-end", "23:00")
    agg2 = json.loads(po.stdout)
    check("M-37 --work-start/--work-end 覆盖生效（W1→3.0、W2→0.0，中位 1.5）",
          po.returncode == 0 and agg2["work_cycle"]["n"] == 2
          and agg2["work_cycle"]["median_h"] == 1.5,
          json.dumps(agg2["work_cycle"]))
    pm = run_metrics(root)
    check("M-38 Markdown 工作窗周期行与 JSON 一致",
          pm.returncode == 0 and str(wc["median_h"]) in pm.stdout
          and "工作窗周期" in pm.stdout, pm.stdout[:200])


def main():
    cases = [case_metrics, case_dual_format, case_edge, case_failure_kinds,
             case_scale_and_period, case_kind_empty, case_evidence, case_work_cycle]
    for case in cases:
        with tempfile.TemporaryDirectory() as tmp:
            case(Path(tmp))
    print(f"\n共 {len(FAILURES)} 项失败" if FAILURES else "\n全部通过")
    return exit_code()


if __name__ == "__main__":
    sys.exit(main())
