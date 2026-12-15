#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-evidence-export 自检 —— 构造临时任务夹具，端到端验证单任务证据包导出。

覆盖任务 2026-11-17-static-audit-evidence-package（FR-38）PRD 验收标准 AC-01～AC-09：
done 任务导出与八键契约、非 done 与不存在任务的拒绝、非法根目录与非法输出路径的退出码、
双指纹三态、存量缺字段保持 null、checks/check_results/history 全量搬运、
JSON 与 Markdown 同源、离线扫描、默认 stdout 行为、幂等与标题清单跳过围栏代码块；
另含任务 2026-12-14-evidence-negative-assertion 的 ES-16：summary 按 expect 退出码线索
判定符合性——负向断言（expect exit=1 且 count=0）实跑 exit=1 判符合，线索不符仍暴露。
仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库真实 tasks/，产物只落在系统临时目录，可随时重复执行。

用法：python selfcheck-evidence.py
"""
import json
import subprocess
import sys
import tempfile
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import check, exit_code

HERE = Path(__file__).resolve().parent
EXPORT_PY = HERE / "aof-evidence-export.py"

TASK_ID = "2026-11-01-evidence-demo"
PRD_TEXT = "# PRD：示例\n\n正文\n\n```bash\n# 代码块内的井号不是标题\n```\n\n## 1. 背景与目标\n\n## 2. 验收标准\n"


def run(args):
    return subprocess.run([sys.executable, str(EXPORT_PY), *args],
                          capture_output=True, text=True, encoding="utf-8", errors="replace")


def task_json(**overrides):
    data = {
        "schema_version": 3,
        "id": TASK_ID,
        "slug": "evidence-demo",
        "title": "证据包自检任务",
        "status": "done",
        "created_at": "2026-11-01T10:00:00+08:00",
        "updated_at": "2026-11-01T12:00:00+08:00",
        "owner": "selftest",
        "branch": None,
        "engine": "claude_code",
        "capability_profile": {"context_injection": "hook", "verification": "subagent",
                               "command_surface": "slash"},
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": "2026-11-01T10:10:00+08:00",
                    "approved_by": "selftest", "sha256": "PLACEHOLDER"},
            "design": {"path": "design.md", "approved_at": None, "approved_by": None},
            "implement": {"path": "implement.md", "approved_at": None, "approved_by": None},
        },
        "verification": {
            "status": "passed", "by": "aof-verifier", "at": "2026-11-01T11:00:00+08:00",
            "executor": "subagent", "checks_mode": "deterministic",
            "checks_degrade_reason": None, "submitted_session": "session-x",
            "notes": "验收通过",
            "checks": [
                {"id": "E-01", "desc": "", "command": "python -c 'pass'",
                 "expect": "exit=0", "required": True},
                {"id": "E-02", "desc": "", "command": "python -c 'pass'",
                 "expect": "exit=0", "required": True},
            ],
            "check_results": [
                {"id": "E-01", "exit_code": 0, "at": "2026-11-01T10:40:00+08:00", "note": "通过"},
                {"id": "E-02", "exit_code": 0, "at": "2026-11-01T10:41:00+08:00", "note": "通过"},
            ],
        },
        "history": [
            {"at": "2026-11-01T10:00:00+08:00", "from": None, "to": "planning",
             "actor": "selftest", "note": "创建任务"},
            {"at": "2026-11-01T11:00:00+08:00", "from": "checking", "to": "done",
             "actor": "aof-verifier", "note": "验收通过"},
        ],
        "progress_notes": [{"at": "2026-11-01T10:30:00+08:00", "by": "selftest",
                            "text": "过程随笔不应进入证据包"}],
    }
    data.update(overrides)
    return data


def write_task(root, data, archived=True, month="2026-11"):
    base = root / "archive" / month if archived else root
    tdir = base / data["id"]
    tdir.mkdir(parents=True, exist_ok=True)
    (tdir / "prd.md").write_text(PRD_TEXT, encoding="utf-8")
    (tdir / "task.json").write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
    return tdir


def sha_of(path):
    import hashlib
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def fixture(tmp, **overrides):
    """构造归档 done 任务并把 prd 的确认指纹置为当前内容哈希。"""
    root = Path(tmp) / "tasks"
    data = task_json(**overrides)
    tdir = write_task(root, data)
    if data["artifacts"]["prd"].get("sha256") == "PLACEHOLDER":
        data["artifacts"]["prd"]["sha256"] = sha_of(tdir / "prd.md")
        (tdir / "task.json").write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
    return root, data, tdir


def case_happy_path(tmp):
    root, _, _ = fixture(tmp)
    out_json = Path(tmp) / "e.json"
    out_md = Path(tmp) / "e.md"
    p = run(["--task", TASK_ID, "--root", str(root),
             "--json-out", str(out_json), "--md-out", str(out_md)])
    check("ES-01 导出 done 任务退出 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("ES-01 两个产物均已生成", out_json.is_file() and out_md.is_file())
    if not out_json.is_file():
        return
    evidence = json.loads(out_json.read_text(encoding="utf-8"))
    expected = {"schema_version", "generated_at", "generator", "task", "artifacts",
                "verification", "history", "summary"}
    check("ES-01 顶层八键齐全", set(evidence) == expected, str(sorted(evidence)))
    check("ES-01 schema_version 为 1", evidence.get("schema_version") == 1)
    check("ES-02 归档标记与归档月正确",
          evidence["task"]["archived"] is True and evidence["task"]["archive_month"] == "2026-11")


def case_rejections(tmp):
    root, data, _ = fixture(tmp)
    running = task_json(status="implementing")
    write_task(root, running, archived=False)
    out = Path(tmp) / "reject.json"
    p = run(["--task", TASK_ID, "--root", str(root), "--json-out", str(out)])
    check("ES-03 非 done 任务退出 1", p.returncode == 1, str(p.returncode))
    check("ES-03 非 done 任务提示当前状态", "implementing" in (p.stdout + p.stderr))
    check("ES-03 非 done 任务不产生产物", not out.exists())

    absent = Path(tmp) / "absent.json"
    p = run(["--task", "no-such-task", "--root", str(root), "--json-out", str(absent)])
    check("ES-04 任务不存在退出 1", p.returncode == 1, str(p.returncode))
    check("ES-04 任务不存在不产生产物", not absent.exists())

    p = run(["--task", TASK_ID, "--root", str(Path(tmp) / "not-there")])
    check("ES-05 根目录不存在退出 2", p.returncode == 2, str(p.returncode))

    empty = Path(tmp) / "empty-root"
    empty.mkdir()
    p = run(["--task", TASK_ID, "--root", str(empty)])
    check("ES-05b 根目录缺少 tasks/ 退出 2", p.returncode == 2, str(p.returncode))
    check("ES-05b 缺 tasks/ 时提示缺失而非任务不存在", "tasks/" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())

    p = run(["--task", TASK_ID, "--root", str(root),
             "--json-out", str(Path(tmp) / "no-dir" / "e.json")])
    check("ES-06 输出父目录不存在退出 2", p.returncode == 2, str(p.returncode))
    check("ES-06 输出父目录不存在不产生产物", not (Path(tmp) / "no-dir").exists())


def case_repo_root(tmp):
    """单独夹具：仅归档 done 任务，验证 --root 传仓根时自动落 tasks/。"""
    fixture(tmp)
    out = Path(tmp) / "by-repo.json"
    p = run(["--task", TASK_ID, "--root", str(Path(tmp)), "--json-out", str(out)])
    check("ES-05c 传仓根时自动落 tasks/", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("ES-05c 仓根模式下产物生成", out.is_file())


def case_drift(tmp):
    root, data, tdir = fixture(tmp)
    out = Path(tmp) / "drift.json"
    p = run(["--task", TASK_ID, "--root", str(root), "--json-out", str(out)])
    check("ES-07 未改动时导出成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    if p.returncode != 0:
        return
    evidence = json.loads(out.read_text(encoding="utf-8"))
    check("ES-07 文档未改动 drift 为 false", evidence["artifacts"]["prd"]["drift"] is False,
          str(evidence["artifacts"]["prd"]["drift"]))
    check("ES-07 缺失文档 current_sha256 为 null",
          evidence["artifacts"]["design"]["current_sha256"] is None)
    check("ES-07 缺失文档 drift 为 null", evidence["artifacts"]["design"]["drift"] is None)

    (tdir / "prd.md").write_text(PRD_TEXT + "\n追加一行\n", encoding="utf-8")
    p = run(["--task", TASK_ID, "--root", str(root), "--json-out", str(out)])
    evidence = json.loads(out.read_text(encoding="utf-8"))
    check("ES-08 文档改动后 drift 为 true", evidence["artifacts"]["prd"]["drift"] is True,
          str(evidence["artifacts"]["prd"]["drift"]))
    check("ES-08 漂移文档计入 summary",
          evidence["summary"]["drift_docs"] == 1, str(evidence["summary"]["drift_docs"]))


def case_legacy_null(tmp):
    data = task_json(engine=None, capability_profile=None)
    data["verification"]["executor"] = None
    root, _, _ = fixture(tmp, engine=None, capability_profile=None)
    # fixture 重新写回时以 override 后的数据为准，此处再覆盖 verification.executor
    tdir = root / "archive" / "2026-11" / TASK_ID
    stored = json.loads((tdir / "task.json").read_text(encoding="utf-8"))
    stored["verification"]["executor"] = None
    (tdir / "task.json").write_text(json.dumps(stored, ensure_ascii=False), encoding="utf-8")

    out_json = Path(tmp) / "legacy.json"
    out_md = Path(tmp) / "legacy.md"
    p = run(["--task", TASK_ID, "--root", str(root),
             "--json-out", str(out_json), "--md-out", str(out_md)])
    check("ES-09 存量缺字段任务导出成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    evidence = json.loads(out_json.read_text(encoding="utf-8"))
    check("ES-09 engine 保持 null", evidence["task"]["engine"] is None)
    check("ES-09 capability_profile 保持 null", evidence["task"]["capability_profile"] is None)
    check("ES-09 executor 保持 null", evidence["verification"]["executor"] is None)
    check("ES-09 存量无分级保持 null", evidence["task"]["capability_grading"] is None)
    md = out_md.read_text(encoding="utf-8")
    check("ES-09 Markdown 标注未记录", "未记录" in md)
    check("ES-09 产物不含推断值", "claude_code" not in md)


def case_grading_review(tmp):
    """N5：任务带分级与人工复核时，证据包给出逐接缝对象并搬运复核记录。"""
    root, _, _ = fixture(tmp)
    tdir = root / "archive" / "2026-11" / TASK_ID
    stored = json.loads((tdir / "task.json").read_text(encoding="utf-8"))
    grading = {"skills_assembly": "full", "command_surface": "degraded",
               "hook_events": "degraded", "sub_agents": "full"}
    stored["capability_grading"] = grading
    stored["verification"]["capability_snapshot"] = {
        "at": "2026-11-01T10:50:00+08:00", "platform": stored["engine"], "seams": dict(grading),
        "degraded": ["command_surface", "hook_events"], "runtime": ["semantic-only"]}
    stored["verification"]["manual_review"] = {
        "reviewed_by": "selftest", "confirmed_at": "2026-11-01T10:55:00+08:00",
        "items": [{"criterion": "AC-01", "result": "passed", "evidence": "命令输出 0"}]}
    (tdir / "task.json").write_text(json.dumps(stored, ensure_ascii=False), encoding="utf-8")

    out_json = Path(tmp) / "grading.json"
    out_md = Path(tmp) / "grading.md"
    p = run(["--task", TASK_ID, "--root", str(root),
             "--json-out", str(out_json), "--md-out", str(out_md)])
    check("ES-15 带分级任务导出成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    evidence = json.loads(out_json.read_text(encoding="utf-8"))
    g = evidence["task"]["capability_grading"]
    check("ES-15 分级为对象且四接缝齐全",
          isinstance(g, dict) and set(g["seams"]) == set(grading), str(g))
    check("ES-15 平台取自任务引擎", g["platform"] == stored["engine"], str(g.get("platform")))
    check("ES-15 实际执行含验收器与复核标记",
          g["actual"] == {"executor": "subagent", "reviewed": True}, str(g["actual"]))
    check("ES-15 降级项取送检快照",
          g["degraded"] == {"seams": ["command_surface", "hook_events"], "runtime": ["semantic-only"]},
          str(g["degraded"]))
    check("ES-15 人工复核记录已搬运",
          evidence["verification"]["manual_review"]["reviewed_by"] == "selftest")
    check("ES-15 证据包 schema 仍为 v1", evidence["schema_version"] == 1)
    md = out_md.read_text(encoding="utf-8")
    check("ES-15 Markdown 含逐接缝分级", "command_surface=degraded" in md)
    check("ES-15 Markdown 含复核人", "selftest" in md)


def case_full_payload(tmp):
    root, data, _ = fixture(tmp)
    out_json = Path(tmp) / "full.json"
    out_md = Path(tmp) / "full.md"
    run(["--task", TASK_ID, "--root", str(root),
         "--json-out", str(out_json), "--md-out", str(out_md)])
    evidence = json.loads(out_json.read_text(encoding="utf-8"))
    v = evidence["verification"]
    check("ES-10 checks 与 check_results 条数一致",
          len(v["checks"]) == len(v["check_results"]) == 2,
          f'{len(v["checks"])}/{len(v["check_results"])}')
    check("ES-10 逐项保留 exit_code 与 note",
          all(r["exit_code"] == 0 and r["note"] == "通过" for r in v["check_results"]))
    check("ES-10 history 全量搬运", len(evidence["history"]) == len(data["history"]))
    check("ES-10 progress_notes 不入包", "progress_notes" not in evidence)
    check("ES-10 过程随笔文本不入包",
          "过程随笔" not in out_json.read_text(encoding="utf-8"))
    md = out_md.read_text(encoding="utf-8")
    for i in range(1, 7):
        check(f"ES-11 Markdown 含第 {i} 章", f"## {i}. " in md)
    check("ES-11 Markdown 与 JSON 检查数一致",
          f"共 {evidence['summary']['checks_total']} 项" in md)


def case_offline_and_headings(tmp):
    root, _, _ = fixture(tmp)
    out_md = Path(tmp) / "offline.md"
    run(["--task", TASK_ID, "--root", str(root), "--md-out", str(out_md)])
    md = out_md.read_text(encoding="utf-8")
    for token in ("<script", "<link", "<img", "<iframe", "](http"):
        check(f"ES-12 离线约束：不含 {token}", token not in md)
    check("ES-12 标题清单跳过围栏代码块", "代码块内的井号不是标题" not in md)
    check("ES-12 标题清单含正文标题", "1. 背景与目标" in md)


def case_stdout_default(tmp):
    root, _, _ = fixture(tmp)
    before = {p.name for p in Path(tmp).iterdir()}
    p = run(["--task", TASK_ID, "--root", str(root)])
    check("ES-13 未给输出参数退出 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("ES-13 JSON 打印到标准输出", p.stdout.lstrip().startswith("{"))
    check("ES-13 不产生文件", {p.name for p in Path(tmp).iterdir()} == before)


def case_idempotent(tmp):
    root, _, _ = fixture(tmp)
    a, b = Path(tmp) / "a.json", Path(tmp) / "b.json"
    run(["--task", TASK_ID, "--root", str(root), "--json-out", str(a)])
    run(["--task", TASK_ID, "--root", str(root), "--json-out", str(b)])
    da = json.loads(a.read_text(encoding="utf-8"))
    db = json.loads(b.read_text(encoding="utf-8"))
    da.pop("generated_at", None)
    db.pop("generated_at", None)
    check("ES-14 重复导出除生成时间外一致", da == db)


def case_negative_assertion(tmp):
    """ES-16：负向断言（expect exit=1 且 count=0）实跑 exit=1 判符合；线索不符仍暴露。"""
    verification = {
        "status": "passed", "by": "aof-verifier", "at": "2026-11-01T11:00:00+08:00",
        "executor": "subagent", "checks_mode": "deterministic",
        "checks_degrade_reason": None, "submitted_session": "session-x",
        "notes": None,
        "checks": [
            {"id": "NEG-01", "desc": "", "command": "grep -c forbidden-pattern file",
             "expect": "exit=1 且 count=0", "required": True},
            {"id": "POS-01", "desc": "", "command": "python -c 'pass'",
             "expect": "exit=0", "required": True},
        ],
        "check_results": [
            {"id": "NEG-01", "exit_code": 1, "at": "2026-11-01T10:40:00+08:00",
             "note": "count=0 符合预期"},
            {"id": "POS-01", "exit_code": 1, "at": "2026-11-01T10:41:00+08:00",
             "note": "意外失败"},
        ],
    }
    root, _, _ = fixture(tmp, verification=verification)
    out_json = Path(tmp) / "neg.json"
    out_md = Path(tmp) / "neg.md"
    p = run(["--task", TASK_ID, "--root", str(root),
             "--json-out", str(out_json), "--md-out", str(out_md)])
    check("ES-16 负向断言夹具导出成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    if p.returncode != 0:
        return
    s = json.loads(out_json.read_text(encoding="utf-8"))["summary"]
    check("ES-16 负向符合不计 required_failed（仅线索不符计）",
          s["required_failed"] == 1, str(s))
    check("ES-16 负向符合计入 passed", s["checks_passed"] == 1, str(s))
    check("ES-16 failed 与 total 自洽", s["checks_failed"] == 1 and s["checks_total"] == 2,
          str(s))
    md = out_md.read_text(encoding="utf-8")
    check("ES-16 Markdown 负向行结论为符合", "| 符合 |" in md)
    check("ES-16 Markdown 线索不符行结论为不符", "| 不符 |" in md)


def main():
    for case in (case_happy_path, case_rejections, case_repo_root, case_drift, case_legacy_null,
                 case_grading_review, case_full_payload, case_offline_and_headings,
                 case_stdout_default, case_idempotent, case_negative_assertion):
        with tempfile.TemporaryDirectory() as tmp:
            case(tmp)
    return exit_code()


if __name__ == "__main__":
    sys.exit(main())
