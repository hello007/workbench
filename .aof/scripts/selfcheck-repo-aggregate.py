#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-repo-aggregate 自检 —— 构造 3 个临时仓，端到端验证多仓聚合报表。

覆盖任务 2026-11-11-multi-repo-static-aggregation（B3）PRD 验收标准 1–5：
三仓单页可见、指标与 aof-metrics 口径一致、HTML 无外链可离线、
运行期数据读取与缺失降级、异常路径退出码 2 且不产生产物、重复仓库去重。
仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库真实 tasks/，可随时重复执行。

用法：python selfcheck-repo-aggregate.py
"""
import json
import subprocess
import sys
import tempfile
from datetime import datetime, timedelta
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import FAILURES, check, exit_code

HERE = Path(__file__).resolve().parent
AGG_PY = HERE / "aof-repo-aggregate.py"
METRICS_PY = HERE / "aof-metrics.py"
BASE = datetime(2026, 11, 1, 10, 0, 0)


def ts(minutes):
    return (BASE + timedelta(minutes=minutes)).isoformat()


def write_task(tasks_root, tid, title, status, history, archived=False, month="2026-11"):
    if archived:
        d = tasks_root / "archive" / month / tid
    else:
        d = tasks_root / tid
    d.mkdir(parents=True, exist_ok=True)
    data = {
        "id": tid, "title": title, "slug": tid, "owner": "selftest",
        "status": status, "created_at": ts(0),
        "updated_at": history[-1]["at"] if history else ts(0),
        "history": history, "progress_notes": [],
    }
    (d / "task.json").write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
    return d


def make_repo(root, name, tasks, with_metrics_for=None):
    """构造一个仓：root/<name>/tasks/...；tasks 为(任务id, 标题, 状态, 归档)列表。"""
    repo = root / name
    tasks_root = repo / "tasks"
    for idx, (tid, title, status, archived) in enumerate(tasks):
        history = [{"at": ts(0), "from": None, "to": "planning", "actor": "selftest", "note": "创建任务"}]
        if status in ("done", "implementing", "checking"):
            history.append({"at": ts(30), "from": "planning", "to": "designing",
                            "actor": "selftest", "note": "确认 PRD"})
            history.append({"at": ts(60), "from": "designing", "to": "implementing",
                            "actor": "selftest", "note": "确认实现计划"})
        if status in ("done", "checking"):
            history.append({"at": ts(120), "from": "implementing", "to": "checking",
                            "actor": "selftest", "note": "送检"})
        if status == "done":
            history.append({"at": ts(180), "from": "checking", "to": "done",
                            "actor": "selftest", "note": "验收通过"})
        d = write_task(tasks_root, tid, title, status, history, archived=archived)
        (d / "journal.md").write_text(
            f"# 会话日志：{title}\n\n## {ts(5)} 起草\n\n- 正文不应出现在报表中。\n"
            f"\n## {ts(170)} 收口\n\n- 正文不应出现在报表中。\n",
            encoding="utf-8")
        if with_metrics_for and tid == with_metrics_for:
            (d / "metrics.json").write_text(json.dumps({
                "schema_version": 1, "task_id": tid, "generated_at": ts(180),
                "source": "transcript", "sessions": ["s-1"], "missing_sessions": [],
                "main": {"tokens": {"input": 100, "output": 50, "cache_creation": 0,
                                    "cache_read": 0, "total": 150},
                         "turns": 7, "tools": {"Bash": 3},
                         "duration": {"first_ts": ts(0), "last_ts": ts(180),
                                      "wall_seconds": 3600.0}},
                "subagent": {"tokens": {"input": 0, "output": 0, "cache_creation": 0,
                                        "cache_read": 0, "total": 0},
                             "turns": 0, "tools": {},
                             "duration": {"first_ts": None, "last_ts": None,
                                          "wall_seconds": 0.0}},
            }, ensure_ascii=False), encoding="utf-8")
    return repo


def run_agg(*args):
    return subprocess.run([sys.executable, str(AGG_PY), *args],
                          capture_output=True, text=True, encoding="utf-8")


def main():
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)
        repo_a = make_repo(root, "repo-a",
                           [("task-a1", "甲仓任务一", "done", False),
                            ("task-a2", "甲仓任务二", "implementing", False)],
                           with_metrics_for="task-a1")
        repo_b = make_repo(root, "repo-b", [("task-b1", "乙仓任务", "done", True)])
        repo_c = make_repo(root, "repo-c", [("task-c1", "丙仓任务", "done", False),
                                            ("task-c2", "丙仓任务二", "done", False)])
        out_json = root / "report.json"
        out_html = root / "report.html"

        # A-01 三仓输入成功产出
        r = run_agg("--repo", str(repo_a), "--repo", str(repo_b), "--repo", str(repo_c),
                    "--json-out", str(out_json), "--html-out", str(out_html))
        check("A-01 三仓聚合退出码 0", r.returncode == 0, r.stderr.strip())

        report = json.loads(out_json.read_text(encoding="utf-8")) if out_json.is_file() else {}
        names = [x["name"] for x in report.get("repos", [])]
        check("A-02 JSON 含三仓分组", names == ["repo-a", "repo-b", "repo-c"], f"实际：{names}")
        check("A-03 summary.tasks 为各仓任务数之和",
              report.get("summary", {}).get("tasks") == 5,
              f"实际：{report.get('summary')}")

        html_text = out_html.read_text(encoding="utf-8") if out_html.is_file() else ""
        check("A-04 HTML 含三个仓库名",
              all(n in html_text for n in ("repo-a", "repo-b", "repo-c")))
        check("A-05 HTML 无外链与脚本",
              not any(tok in html_text for tok in ("http://", "https://", "<script", "<link")),
              "发现外部引用或脚本标签")

        # A-06 口径一致：与 aof-metrics.py 单仓输出对比
        r = subprocess.run([sys.executable, str(METRICS_PY), "--root", str(repo_a / "tasks"), "--json"],
                           capture_output=True, text=True, encoding="utf-8")
        single = json.loads(r.stdout) if r.returncode == 0 else {}
        agg_a = report["repos"][0]["aggregate"]
        keys = ("total", "done", "first_pass_rate", "rework_total")
        check("A-06 与 aof-metrics 单仓口径一致",
              all(single.get(k) == agg_a.get(k) for k in keys),
              f"{ {k: (single.get(k), agg_a.get(k)) for k in keys} }")
        check("A-07 周期中位一致",
              (single.get("cycle") or {}).get("median_h") == (agg_a.get("cycle") or {}).get("median_h"))

        # A-08 运行期数据与缺失降级
        tasks_a = {t["id"]: t for t in report["repos"][0]["tasks"]}
        rt = tasks_a.get("task-a1", {}).get("runtime") or {}
        check("A-08 含 metrics.json 的任务读取运行期数值",
              rt.get("tokens_total") == 150 and rt.get("turns") == 7, f"实际：{rt}")
        check("A-09 无 metrics.json 的任务运行期为 null",
              tasks_a.get("task-a2", {}).get("runtime") is None)

        # A-10 journal 只摘最后标题且正文不进产物
        check("A-10 journal 摘要为最后一节标题",
              tasks_a.get("task-a1", {}).get("journal_last") == f"{ts(170)} 收口",
              f"实际：{tasks_a.get('task-a1', {}).get('journal_last')}")
        check("A-11 journal 正文不出现在产物",
              "正文不应出现在报表中" not in html_text and
              "正文不应出现在报表中" not in out_json.read_text(encoding="utf-8"))

        # A-12 归档任务命中
        tasks_b = report["repos"][1]["tasks"]
        check("A-12 归档任务被扫描且标记",
              len(tasks_b) == 1 and tasks_b[0]["archived"] is True)

        # A-13 重复仓库去重
        r = run_agg("--repo", str(repo_a), "--repo", str(repo_a), "--json-out", str(root / "dup.json"))
        dup = json.loads((root / "dup.json").read_text(encoding="utf-8")) if r.returncode == 0 else {}
        check("A-13 重复仓库去重为单仓",
              r.returncode == 0 and len(dup.get("repos", [])) == 1, r.stderr.strip())

        # A-14 异常路径：不存在路径 exit 2 且不产生产物
        bad_json = root / "bad.json"
        r = run_agg("--repo", str(root / "no-such-repo"), "--json-out", str(bad_json))
        check("A-14 不存在仓库退出码 2", r.returncode == 2, f"实际：{r.returncode}")
        check("A-15 错误路径不产生产物文件", not bad_json.exists())
        check("A-16 错误信息写入标准错误", "仓库路径不存在" in r.stderr, r.stderr.strip())

        # A-17 缺 tasks/ 的目录同样拒绝
        empty = root / "empty-repo"
        empty.mkdir()
        r = run_agg("--repo", str(empty))
        check("A-17 缺少 tasks/ 退出码 2", r.returncode == 2, f"实际：{r.returncode}")

        # A-18 未指定输出时 JSON 打印到标准输出
        r = run_agg("--repo", str(repo_b))
        check("A-18 默认输出 JSON 到标准输出",
              r.returncode == 0 and json.loads(r.stdout)["summary"]["repos"] == 1,
              r.stderr.strip())

        # A-19 HTML 数据转义
        repo_x = make_repo(root, "repo-x", [("task-x1", "<script>alert(1)</script> & 标题", "done", False)])
        r = run_agg("--repo", str(repo_x), "--html-out", str(root / "x.html"))
        x_html = (root / "x.html").read_text(encoding="utf-8") if r.returncode == 0 else ""
        check("A-19 任务标题中的标签被转义",
              "<script>alert(1)</script>" not in x_html and "&lt;script&gt;" in x_html)

    print()
    if FAILURES:
        print(f"失败 {len(FAILURES)} 项：{FAILURES}")
    else:
        print("全部断言通过")
    return exit_code()


if __name__ == "__main__":
    sys.exit(main())
