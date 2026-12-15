#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""确定性检查门禁自检 —— 在临时目录端到端验证 FR-29 的声明、阻断、结果回传与覆盖校验。

覆盖任务 2026-11-11-p0-verification-checks-gate：默认值兼容（C-01/C-11）、声明结构（C-02）、
降级原因必填（C-03）、空清单阻断送检（C-04）、semantic-only 放行（C-05）、结果回传状态约束（C-06）、
未覆盖拒绝 passed（C-07）、失败回退与证据保留（C-08）、全覆盖通过（C-09）、声明状态约束（C-10）。
另覆盖文档确认指纹与漂移提示（C-21/C-22，FR-34）与阶段文档职责边界、送检漂移门禁（C-35～C-42，FR-43）、
§7.1 声明与注册一致性告警（C-30～C-33，E-03）。
仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库真实 tasks/，可随时重复执行。

用法：python skills/scripts/selfcheck-checks.py
"""
import json
import sys
import tempfile
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import (FAILURES, check, exit_code, make_root, read_task, run,
                               task_id_of, write_config)
from task import FAILURE_KINDS


def new_task(root, slug):
    run(root, "create", "--title", f"自检 {slug}", "--slug", slug)
    tid = task_id_of(root, slug)
    tdir = root / "tasks" / tid
    (tdir / "design.md").write_text("# 设计\n", encoding="utf-8")
    (tdir / "implement.md").write_text("# 实现计划\n", encoding="utf-8")
    return tid


def approve_all(root):
    run(root, "approve", "prd")
    run(root, "approve", "design")
    # 确认 implement 前必须已声明确定性检查（FR-29 门禁前移）；占位项可选，不参与覆盖校验
    add_check(root, "selfcheck-baseline", "python -c 'pass'", "exit=0", optional=True)
    run(root, "approve", "implement")


def add_check(root, cid="ut", command="python -c 'pass'", expect="exit=0", optional=False):
    args = ["checks", "add", "--id", cid, "--command", command, "--expect", expect]
    if optional:
        args.append("--optional")
    return run(root, *args)


def case_defaults(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-default")
    v = read_task(root, tid)["verification"]
    check("C-01 新建任务 checks 为空", v.get("checks") == [], str(v.get("checks")))
    check("C-01 新建任务 checks_mode 为 deterministic", v.get("checks_mode") == "deterministic",
          str(v.get("checks_mode")))
    check("C-01 新建任务 check_results 为空", v.get("check_results") == [], str(v.get("check_results")))


def case_add_and_mode(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-add")
    approve_all(root)
    p = add_check(root, "ut", "python -m unittest discover -s skills/tests", "exit=0")
    check("C-02 checks add 成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    checks = read_task(root, tid)["verification"]["checks"]
    item = next((c for c in checks if c.get("id") == "ut"), {})
    check("C-02 结构完整", item.get("id") == "ut" and item.get("command", "").startswith("python")
          and item.get("expect") == "exit=0" and item.get("required") is True, str(item))
    p = run(root, "checks", "mode", "semantic-only")
    check("C-03 semantic-only 缺原因被拒", p.returncode != 0 and "必须填写原因" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    p = run(root, "checks", "mode", "semantic-only", "--reason", "无测试框架")
    check("C-03 带原因可设置", p.returncode == 0, (p.stdout + p.stderr).strip())
    v = read_task(root, tid)["verification"]
    check("C-03 原因落盘", v.get("checks_mode") == "semantic-only"
          and v.get("checks_degrade_reason") == "无测试框架", str(v.get("checks_degrade_reason")))


def case_blocked_submit(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-block")
    approve_all(root)
    run(root, "checks", "clear")
    p = run(root, "submit")
    check("C-04 空清单送检被拒", p.returncode != 0 and "未声明确定性检查" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    check("C-04 状态仍为 implementing", read_task(root, tid)["status"] == "implementing",
          read_task(root, tid)["status"])


def case_semantic_only(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-semantic")
    approve_all(root)
    run(root, "checks", "mode", "semantic-only", "--reason", "无测试框架仓库")
    p = run(root, "submit")
    check("C-05 semantic-only 可送检", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("C-05 状态为 checking", read_task(root, tid)["status"] == "checking",
          read_task(root, tid)["status"])
    p = run(root, "verify", "passed", "--executor", "subagent")
    check("C-05 semantic-only 跳过覆盖校验", p.returncode == 0, (p.stdout + p.stderr).strip())


def case_result_state(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-result")
    approve_all(root)
    add_check(root)
    p = run(root, "check-result", "--id", "ut", "--exit-code", "0")
    check("C-06 implementing 下 check-result 被拒", p.returncode != 0 and "仅允许 checking" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    run(root, "submit")
    p = run(root, "check-result", "--id", "ut", "--exit-code", "0")
    check("C-06 checking 下 check-result 成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    results = read_task(root, tid)["verification"]["check_results"]
    check("C-06 结果落盘", len(results) == 1 and results[0]["exit_code"] == 0, str(results))
    p = run(root, "check-result", "--id", "nope", "--exit-code", "0")
    check("C-06 未声明检查项被拒", p.returncode != 0 and "未声明" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())


def case_uncovered_passed(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-uncovered")
    approve_all(root)
    add_check(root)
    run(root, "submit")
    p = run(root, "verify", "passed", "--executor", "subagent")
    check("C-07 未覆盖时 verify passed 被拒", p.returncode != 0 and "未覆盖" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    check("C-07 状态仍为 checking", read_task(root, tid)["status"] == "checking",
          read_task(root, tid)["status"])


def case_failed_rollback(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-fail")
    approve_all(root)
    add_check(root, "ut", "python -m unittest", "exit=0")
    run(root, "submit")
    run(root, "check-result", "--id", "ut", "--exit-code", "1")
    p = run(root, "verify", "failed", "--executor", "subagent",
            "--notes", "python -m unittest → exit=1", "--failure-kind", "test-fail")
    check("C-08 失败回退成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    data = read_task(root, tid)
    check("C-08 状态回退 implementing", data["status"] == "implementing", data["status"])
    check("C-08 失败分类落盘", data["verification"].get("failure_kind") == "test-fail",
          str(data["verification"].get("failure_kind")))
    check("C-08 notes 保留命令与退出码", "exit=1" in (data["verification"].get("notes") or ""),
          str(data["verification"].get("notes")))
    check("C-08 history 记录验收失败",
          any(h.get("to") == "implementing" and h.get("note", "").startswith("验收失败")
              for h in data["history"]), str(data["history"][-1]))


def case_all_green(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-green")
    approve_all(root)
    add_check(root, "ut", "python -m unittest", "exit=0")
    add_check(root, "lint", "python -m py_compile x.py", "exit=0", optional=True)
    run(root, "submit")
    run(root, "check-result", "--id", "ut", "--exit-code", "0")
    p = run(root, "verify", "passed", "--executor", "subagent", "--notes", "全部通过")
    check("C-09 全覆盖且退出码符合时 passed", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("C-09 状态为 done", read_task(root, tid)["status"] == "done", read_task(root, tid)["status"])


def case_declare_state(tmp):
    root = make_root(tmp)
    tid = new_task(root, "checks-state")
    p = add_check(root)
    check("C-10 planning 下 checks add 被拒", p.returncode != 0 and "仅允许 designing/implementing" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    approve_all(root)
    add_check(root)
    run(root, "submit")
    p = add_check(root, "late")
    check("C-10 checking 下 checks add 被拒", p.returncode != 0, (p.stdout + p.stderr).strip())


def case_legacy_missing_fields(tmp):
    root = make_root(tmp, with_git=False)
    tid = "2026-01-01-legacy-checks"
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    legacy = {
        "schema_version": 3, "rev": 0, "id": tid, "slug": "legacy-checks", "title": "存量任务",
        "status": "implementing", "blocked_from": None,
        "created_at": "2026-01-01T00:00:00+08:00", "updated_at": "2026-01-01T00:00:00+08:00",
        "owner": "selftest", "branch": None, "meta": {}, "progress_notes": [],
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
            "design": {"path": "design.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
            "implement": {"path": "implement.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
        },
        "verification": {"status": "pending", "by": None, "at": None,
                         "notes": None, "submitted_session": None, "executor": "manual"},
        "history": [],
    }
    (d / "task.json").write_text(json.dumps(legacy, ensure_ascii=False, indent=2), encoding="utf-8")
    p = run(root, "status", "--task", tid)
    check("C-11 无 checks 字段的任务 status 正常", p.returncode == 0, (p.stdout + p.stderr).strip())
    p = run(root, "checks", "list", "--json", "--task", tid)
    ok = p.returncode == 0
    view = {}
    if ok:
        try:
            view = json.loads(p.stdout)
        except json.JSONDecodeError:
            ok = False
    check("C-11 checks list 默认 deterministic", ok and view.get("mode") == "deterministic",
          p.stdout.strip())
    p = run(root, "submit", "--task", tid)
    check("C-11 无声明送检被拒", p.returncode != 0 and "未声明确定性检查" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())


def checking_with_check(root, slug):
    """构造已送检且声明一项必需检查的任务，返回任务 id。"""
    tid = new_task(root, slug)
    approve_all(root)
    add_check(root)
    run(root, "submit")
    return tid


def case_kind_required(tmp):
    root = make_root(tmp)
    tid = checking_with_check(root, "kind-required")
    p = run(root, "verify", "failed", "--executor", "subagent", "--notes", "失败证据")
    out = p.stdout + p.stderr
    check("C-12 缺 --failure-kind 被拒", p.returncode != 0 and "--failure-kind" in out, out.strip())
    check("C-12 状态仍为 checking", read_task(root, tid)["status"] == "checking",
          read_task(root, tid)["status"])


def case_kind_invalid(tmp):
    root = make_root(tmp)
    tid = checking_with_check(root, "kind-invalid")
    p = run(root, "verify", "failed", "--executor", "subagent", "--notes", "x",
            "--failure-kind", "bogus")
    out = p.stdout + p.stderr
    check("C-13 非法分类被拒", p.returncode != 0, out.strip())
    check("C-13 错误列出五类合法值", all(k in out for k in FAILURE_KINDS), out.strip())
    check("C-13 状态仍为 checking", read_task(root, tid)["status"] == "checking",
          read_task(root, tid)["status"])


def case_env_blocked(tmp):
    root = make_root(tmp)
    tid = checking_with_check(root, "kind-env")
    p = run(root, "verify", "failed", "--executor", "subagent", "--notes", "工具链缺失",
            "--failure-kind", "env-blocked")
    check("C-14 env-blocked 未带 --to blocked 被拒",
          p.returncode != 0 and "--to blocked" in (p.stdout + p.stderr), (p.stdout + p.stderr).strip())
    p = run(root, "verify", "failed", "--executor", "subagent", "--notes", "工具链缺失",
            "--failure-kind", "env-blocked", "--to", "blocked")
    check("C-15 env-blocked 置 blocked 成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    data = read_task(root, tid)
    check("C-15 状态为 blocked", data["status"] == "blocked", data["status"])
    check("C-15 verification 记录分类", data["verification"].get("failure_kind") == "env-blocked",
          str(data["verification"].get("failure_kind")))
    check("C-15 history 条目带分类", data["history"][-1].get("failure_kind") == "env-blocked",
          str(data["history"][-1]))
    p = run(root, "status")
    check("C-15 status 显示最近失败分类", "最近失败分类：env-blocked" in p.stdout, p.stdout.strip())


def case_multi_round(tmp):
    root = make_root(tmp)
    tid = checking_with_check(root, "kind-multi")
    run(root, "check-result", "--id", "ut", "--exit-code", "1")
    run(root, "verify", "failed", "--executor", "subagent", "--notes", "首次失败",
        "--failure-kind", "test-fail")
    run(root, "submit")
    run(root, "check-result", "--id", "ut", "--exit-code", "1")
    run(root, "verify", "failed", "--executor", "subagent", "--notes", "二次失败",
        "--failure-kind", "scope-creep")
    data = read_task(root, tid)
    kinds = [h.get("failure_kind") for h in data["history"]
             if h.get("from") == "checking" and h.get("to") == "implementing"]
    check("C-16 两轮返工各留分类", kinds == ["test-fail", "scope-creep"], str(kinds))
    check("C-16 verification 记录最近一次", data["verification"].get("failure_kind") == "scope-creep",
          str(data["verification"].get("failure_kind")))


def case_passed_with_kind(tmp):
    root = make_root(tmp)
    tid = checking_with_check(root, "kind-passed")
    run(root, "check-result", "--id", "ut", "--exit-code", "0")
    p = run(root, "verify", "passed", "--executor", "subagent", "--notes", "全部通过",
            "--failure-kind", "test-fail")
    check("C-17 passed 带分类被拒",
          p.returncode != 0 and "--failure-kind" in (p.stdout + p.stderr), (p.stdout + p.stderr).strip())
    check("C-17 状态仍为 checking", read_task(root, tid)["status"] == "checking",
          read_task(root, tid)["status"])


def case_legacy_no_kind(tmp):
    root = make_root(tmp, with_git=False)
    tid = "2026-01-01-legacy-kind"
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    legacy = {
        "schema_version": 3, "rev": 0, "id": tid, "slug": "legacy-kind", "title": "存量任务",
        "status": "checking", "blocked_from": None,
        "created_at": "2026-01-01T00:00:00+08:00", "updated_at": "2026-01-01T00:00:00+08:00",
        "owner": "selftest", "branch": None, "meta": {}, "progress_notes": [],
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
            "design": {"path": "design.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
            "implement": {"path": "implement.md", "approved_at": "2026-01-01T00:00:00+08:00", "approved_by": "selftest"},
        },
        "verification": {
            "status": "pending", "by": None, "at": None, "notes": None,
            "submitted_session": None, "executor": "manual",
            "checks_mode": "deterministic", "checks": [
                {"id": "ut", "desc": "", "command": "python -m unittest", "expect": "exit=0", "required": True}],
            "check_results": [
                {"id": "ut", "exit_code": 0, "at": "2026-01-01T00:00:00+08:00", "note": None}],
        },
        "history": [{"at": "2026-01-01T00:00:00+08:00", "from": "implementing", "to": "checking",
                     "actor": "selftest", "note": "送检"}],
    }
    (d / "task.json").write_text(json.dumps(legacy, ensure_ascii=False, indent=2), encoding="utf-8")
    p = run(root, "status", "--task", tid)
    check("C-18 缺 failure_kind 时 status 正常", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("C-18 存量任务不显示分类行", "最近失败分类" not in p.stdout, p.stdout.strip())
    p = run(root, "verify", "passed", "--task", tid, "--executor", "subagent", "--notes", "全部通过")
    check("C-18 存量任务验收路径不受影响", p.returncode == 0, (p.stdout + p.stderr).strip())


def case_approve_gate(tmp):
    """C-19/C-20：确认 implement 的确定性检查门禁前移。"""
    root = make_root(tmp)
    tid = new_task(root, "checks-approve")
    run(root, "approve", "prd")
    run(root, "approve", "design")
    p = run(root, "approve", "implement")
    out = p.stdout + p.stderr
    check("C-19 未声明检查时确认 implement 被拒",
          p.returncode != 0 and "未声明确定性检查" in out, out.strip())
    check("C-19 状态仍为 designing", read_task(root, tid)["status"] == "designing",
          read_task(root, tid)["status"])
    add_check(root)
    p = run(root, "approve", "implement")
    check("C-19 已声明检查后确认成功",
          p.returncode == 0 and read_task(root, tid)["status"] == "implementing",
          (p.stdout + p.stderr).strip())
    root2 = make_root(Path(tmp) / "semantic")
    tid2 = new_task(root2, "checks-approve-semantic")
    run(root2, "approve", "prd")
    run(root2, "approve", "design")
    run(root2, "checks", "mode", "semantic-only", "--reason", "无测试框架")
    p = run(root2, "approve", "implement")
    check("C-20 semantic-only 可确认 implement",
          p.returncode == 0 and read_task(root2, tid2)["status"] == "implementing",
          (p.stdout + p.stderr).strip())


def case_artifact_drift(tmp):
    """C-21/C-22：文档确认指纹与漂移提示。"""
    root = make_root(tmp)
    tid = new_task(root, "checks-drift")
    approve_all(root)
    data = read_task(root, tid)
    check("C-21 确认时记录 sha256", bool(data["artifacts"]["prd"].get("sha256")),
          str(data["artifacts"]["prd"]))
    p = run(root, "status")
    check("C-21 未修改时不提示漂移", "内容已变更" not in p.stdout, p.stdout.strip())
    (root / "tasks" / tid / "prd.md").write_text("# PRD 修订\n", encoding="utf-8")
    p = run(root, "status")
    check("C-21 修改后提示漂移", "内容已变更（确认后修订）" in p.stdout, p.stdout.strip())
    check("C-22 漂移行提示回退状态", "须先回退至 planning" in p.stdout, p.stdout.strip())


def case_phase_boundary(tmp):
    """C-35～C-42：阶段文档职责边界与送检漂移门禁（FR-43）。"""
    root = make_root(tmp)
    # C-35/C-36：designing 下修改已确认 prd 后阻断 approve design，失败不写盘
    tid = new_task(root, "pb-prd-drift")
    run(root, "approve", "prd")
    tdir = root / "tasks" / tid
    rev_before = read_task(root, tid)["rev"]
    (tdir / "prd.md").write_text("# PRD 修订\n", encoding="utf-8")
    p = run(root, "approve", "design")
    out = p.stdout + p.stderr
    check("C-35 prd 漂移阻断 approve design",
          p.returncode != 0 and "必须先回退" in p.stderr and "set planning" in p.stderr,
          out.strip())
    data = read_task(root, tid)
    check("C-36 阻断不改写确认态与 rev",
          data["artifacts"]["design"]["approved_at"] is None and data["rev"] == rev_before,
          str(data["artifacts"]["design"]) + " rev=" + str(data["rev"]))
    # C-41：按提示回退并逐级重新确认后可继续
    p1 = run(root, "set", "planning", "--note", "修订 PRD")
    p2 = run(root, "approve", "prd")
    p3 = run(root, "approve", "design")
    add_check(root, "pb-baseline", "python -c 'pass'", "exit=0", optional=True)
    p4 = run(root, "approve", "implement")
    data = read_task(root, tid)
    check("C-41 回退后逐级确认可继续",
          all(x.returncode == 0 for x in (p1, p2, p3, p4))
          and data["status"] == "implementing",
          " ".join(x.stderr for x in (p1, p2, p3, p4)))
    # C-37：implementing 下三文档确认均被拒，且不写盘
    tid2 = new_task(root, "pb-reconfirm-blocked")
    approve_all(root)
    rev2 = read_task(root, tid2)["rev"]
    for kind in ("prd", "design", "implement"):
        p = run(root, "approve", kind)
        check(f"C-37 implementing 下 approve {kind} 被拒",
              p.returncode != 0 and "要求状态" in p.stderr and "当前 implementing" in p.stderr,
              (p.stdout + p.stderr).strip())
    check("C-37 被拒后 rev 不变", read_task(root, tid2)["rev"] == rev2, "")
    # C-38：design 漂移阻断 approve implement
    tid3 = new_task(root, "pb-design-drift")
    run(root, "approve", "prd")
    run(root, "approve", "design")
    (root / "tasks" / tid3 / "design.md").write_text("# 设计修订\n", encoding="utf-8")
    p = run(root, "approve", "implement")
    check("C-38 design 漂移阻断 approve implement",
          p.returncode != 0 and "必须先回退" in p.stderr and "approve design" in p.stderr,
          (p.stdout + p.stderr).strip())
    # C-39：仅 implement.md 漂移放行送检
    tid4 = new_task(root, "pb-implement-drift")
    approve_all(root)
    (root / "tasks" / tid4 / "implement.md").write_text(
        "# 实现计划\n\n（已读 2026-12-01）\n", encoding="utf-8")
    p = run(root, "submit")
    check("C-39 仅 implement 漂移仍可送检", p.returncode == 0,
          (p.stdout + p.stderr).strip())
    # C-40：prd 漂移阻断送检，提示两段相邻回退
    tid5 = new_task(root, "pb-submit-prd-drift")
    approve_all(root)
    (root / "tasks" / tid5 / "prd.md").write_text("# PRD 修订\n", encoding="utf-8")
    p = run(root, "submit")
    check("C-40 prd 漂移阻断送检",
          p.returncode != 0 and "必须先回退" in p.stderr and "set designing" in p.stderr
          and "set planning" in p.stderr, (p.stdout + p.stderr).strip())
    # C-42：正常确认链路不回归
    tid6 = new_task(root, "pb-normal")
    p1 = run(root, "approve", "prd")
    p2 = run(root, "approve", "design")
    add_check(root, "pb-normal", "python -c 'pass'", "exit=0", optional=True)
    p3 = run(root, "approve", "implement")
    p4 = run(root, "submit")
    data = read_task(root, tid6)
    check("C-42 正常链路全放行",
          all(x.returncode == 0 for x in (p1, p2, p3, p4)) and data["status"] == "checking",
          " ".join(x.stderr for x in (p1, p2, p3, p4)))


def case_capability_snapshot(tmp):
    """C-28：任务分级落盘、status 分级行与送检能力快照（N5）。"""
    root = make_root(tmp)
    write_config(root, {
        "platform": "dsh",
        "capabilities": {"context_injection": "skill-status", "verification": "subagent",
                         "command_surface": "slash-interactive"},
        "capability_grading": {"skills_assembly": "full", "command_surface": "degraded",
                               "hook_events": "degraded", "sub_agents": "full"},
    })
    tid = new_task(root, "capability-snapshot")
    data = read_task(root, tid)
    check("C-28 新建任务带能力分级",
          (data.get("capability_grading") or {}).get("command_surface") == "degraded",
          str(data.get("capability_grading")))
    status = run(root, "status")
    out = status.stdout + status.stderr
    check("C-28 status 显示分级行", "分级：" in out and "降级 2 项" in out, out.strip())
    approve_all(root)
    run(root, "submit")
    snap = read_task(root, tid)["verification"].get("capability_snapshot") or {}
    check("C-28 送检写能力快照",
          snap.get("platform") == "dsh"
          and snap.get("degraded") == ["command_surface", "hook_events"], str(snap))
    note = read_task(root, tid)["history"][-1]["note"]
    check("C-28 送检事件含降级项数", "送检（能力降级 2 项）" in note, note)


def case_manual_review_gate(tmp):
    """C-29：人工验收的逐条复核门禁（N5）。"""
    root = make_root(tmp)
    tid = checking_with_check(root, "manual-review")
    run(root, "check-result", "--id", "ut", "--exit-code", "0")
    p = run(root, "verify", "passed", "--executor", "manual", "--notes", "人工验收")
    out = p.stdout + p.stderr
    check("C-29 人工验收缺复核被拒", p.returncode == 1 and "--review-file" in out, out.strip())
    check("C-29 被拒后状态仍为 checking", read_task(root, tid)["status"] == "checking")

    missing = root / "no-such-review.json"
    p = run(root, "verify", "passed", "--executor", "manual", "--review-file", str(missing))
    check("C-29 复核文件不存在退出 2", p.returncode == 2, str(p.returncode))

    empty = root / "review-empty.json"
    empty.write_text(json.dumps({"reviewed_by": "", "items": []}), encoding="utf-8")
    p = run(root, "verify", "passed", "--executor", "manual", "--review-file", str(empty))
    check("C-29 复核内容不合规被拒", p.returncode == 1, (p.stdout + p.stderr).strip())

    failed_item = root / "review-failed.json"
    failed_item.write_text(json.dumps({"reviewed_by": "selftest", "items": [
        {"criterion": "AC-1", "result": "failed", "evidence": "输出不符"}]}), encoding="utf-8")
    p = run(root, "verify", "passed", "--executor", "manual", "--review-file", str(failed_item))
    check("C-29 含 failed 条目被拒", p.returncode == 1, (p.stdout + p.stderr).strip())

    good = root / "review-good.json"
    good.write_text(json.dumps({"reviewed_by": "selftest", "items": [
        {"criterion": "AC-1", "result": "passed", "evidence": "命令输出 exit=0"}]}), encoding="utf-8")
    p = run(root, "verify", "passed", "--executor", "manual", "--review-file", str(good))
    check("C-29 合法复核通过", p.returncode == 0, (p.stdout + p.stderr).strip())
    v = read_task(root, tid)["verification"]
    check("C-29 复核记录落盘",
          (v.get("manual_review") or {}).get("reviewed_by") == "selftest"
          and (v.get("manual_review") or {}).get("confirmed_at"), str(v.get("manual_review")))
    check("C-29 任务转 done", read_task(root, tid)["status"] == "done")


def case_checks_consistency(tmp):
    """C-30～C-33：§7.1 声明与注册一致性告警（E-03）——双向差、不阻断、semantic-only 跳过。"""
    # C-30 声明 8 注册 2：approve implement 输出 stderr 告警且 exit 0。
    # design.md 须在 approve design 之前定稿（确认后修订会触发 FR-37 送检漂移门禁）
    root = make_root(tmp)
    tid = new_task(root, "checks-consistency")
    tdir = root / "tasks" / tid
    run(root, "approve", "prd")
    rows = "\n".join(f"| c{i} | `python -c 'pass'` | exit=0 | 是 |" for i in range(8))
    (tdir / "design.md").write_text(
        "# 设计\n\n### 7.1 确定性验证清单\n\n"
        "| 检查项 | 命令 | 预期 | 是否强制 |\n| --- | --- | --- | --- |\n" + rows + "\n",
        encoding="utf-8")
    run(root, "approve", "design")
    add_check(root, "c0", "python -c 'pass'")
    add_check(root, "c1", "python -c 'pass'")
    p = run(root, "approve", "implement")
    check("C-30 声明与注册不一致时 stderr 告警且 exit 0",
          p.returncode == 0 and "第 7.1 节声明检查与已注册检查项不一致" in p.stderr
          and "未注册 [c2, c3" in p.stderr,
          (p.stdout + p.stderr).strip())
    check("C-30 告警不阻断，状态进入 implementing",
          read_task(root, tid)["status"] == "implementing", read_task(root, tid)["status"])
    # C-31 两集合一致（首次确认路径）：无一致性告警
    root4 = make_root(Path(tmp) / "consistent")
    new_task(root4, "checks-consistent")
    run(root4, "approve", "prd")
    (root4 / "tasks" / task_id_of(root4, "checks-consistent") / "design.md").write_text(
        "# 设计\n\n### 7.1 确定性验证清单\n\n"
        "| 检查项 | 命令 | 预期 | 是否强制 |\n| --- | --- | --- | --- |\n" + rows + "\n",
        encoding="utf-8")
    run(root4, "approve", "design")
    for i in range(8):
        add_check(root4, f"c{i}", "python -c 'pass'")
    p = run(root4, "approve", "implement")
    check("C-31 一致时无一致性告警",
          p.returncode == 0 and "声明检查与已注册检查项不一致" not in p.stderr,
          (p.stdout + p.stderr).strip())
    # C-32 implementing 期新增未声明检查后送检：submit 输出告警且不阻断
    add_check(root, "zz-late", "python -c 'pass'")
    p = run(root, "submit")
    check("C-32 送检时点提示未声明检查", p.returncode == 0 and "未声明 [zz-late]" in p.stderr,
          (p.stdout + p.stderr).strip())
    # C-33a semantic-only：跳过比对，无任何告警
    root2 = make_root(Path(tmp) / "semantic")
    tid2 = new_task(root2, "checks-consistency-semantic")
    run(root2, "approve", "prd")
    run(root2, "approve", "design")
    run(root2, "checks", "mode", "semantic-only", "--reason", "无测试框架")
    p = run(root2, "approve", "implement")
    check("C-33 semantic-only 无任何 stderr 告警", p.returncode == 0 and "警告:" not in p.stderr,
          (p.stdout + p.stderr).strip())
    # C-33b design.md 无 §7.1 表格：「无法比对」告警且不阻断
    root3 = make_root(Path(tmp) / "missing-table")
    tid3 = new_task(root3, "checks-consistency-missing")
    run(root3, "approve", "prd")
    run(root3, "approve", "design")
    add_check(root3, "ut", "python -c 'pass'")
    p = run(root3, "approve", "implement")
    check("C-33 表格缺失时无法比对告警且不阻断",
          p.returncode == 0 and "未能从 design.md 定位 7.1 确定性验证清单" in p.stderr
          and read_task(root3, tid3)["status"] == "implementing",
          (p.stdout + p.stderr).strip())


def case_submit_hint(tmp):
    """C-34：送检输出与 status 下一步使用 CHECK_HINT 当前文案（防提示回退，FR-10）。

    断言固定短语而非导入 CHECK_HINT：导入常量会让「改回旧文案」同时改断言，失去防护。
    """
    root = make_root(tmp)
    new_task(root, "checks-hint")
    approve_all(root)
    run(root, "checks", "mode", "semantic-only", "--reason", "自检占位")
    p = run(root, "submit")
    check("C-34 送检输出含派发约束", "本会话可直接派发" in p.stdout, p.stdout.strip())
    check("C-34 送检输出含换会话禁令", "勿要求用户换会话" in p.stdout, p.stdout.strip())
    p = run(root, "status")
    check("C-34 status 下一步含换会话禁令", "勿要求用户换会话" in p.stdout, p.stdout.strip())


def main():
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    cases = [case_defaults, case_add_and_mode, case_blocked_submit, case_semantic_only,
             case_result_state, case_uncovered_passed, case_failed_rollback, case_all_green,
             case_declare_state, case_legacy_missing_fields, case_kind_required,
             case_kind_invalid, case_env_blocked, case_multi_round, case_passed_with_kind,
             case_legacy_no_kind, case_approve_gate, case_artifact_drift,
             case_phase_boundary, case_capability_snapshot, case_manual_review_gate,
             case_checks_consistency, case_submit_hint]
    for fn in cases:
        with tempfile.TemporaryDirectory() as tmp:
            fn(tmp)
    print(f"\n{'全部通过' if not FAILURES else '存在失败项：' + ', '.join(FAILURES)}")
    return exit_code()


if __name__ == "__main__":
    sys.exit(main())
