#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 父子任务自检 —— 在临时目录构造父子任务，验证两层关系、汇总展示与收口告警。

覆盖 PRD FR-01～FR-05 的关键行为。仅依赖 Python 标准库（ADR-0002）。
全部断言通过返回 0，任一项失败返回 1。脚本不读写仓库的真实 tasks/ 与 .aof/，可随时重复执行。

用法：python skills/scripts/selfcheck-hierarchy.py
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
from datetime import datetime
from pathlib import Path

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import (FAILURES, check, make_root, read_task, run, task_id_of,
                               write_config)

import aof_config_yaml


def case_create_child(tmp):
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    p = run(root, "create", "--title", "子任务", "--slug", "child", "--parent", pid)
    cid = task_id_of(root, "child")
    check("H-01 子任务创建成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("H-01 子任务写入 parent", bool(cid) and read_task(root, cid).get("parent") == pid)
    check("H-01 schema_version 升至 3", read_task(root, cid).get("schema_version") == 3,
          str(read_task(root, cid).get("schema_version")))
    check("H-01 父任务无 parent", read_task(root, pid).get("parent") is None)

    p = run(root, "status", "--task", pid)
    check("H-02 父任务 status 含子任务汇总", "子任务：1 个（planning 1）" in p.stdout, p.stdout.strip())
    p = run(root, "status", "--task", cid)
    check("H-02 无子任务时不输出汇总", "子任务：" not in p.stdout, p.stdout.strip())


def case_parent_active(tmp):
    """H-17～H-19：建子任务后活跃指针与会话绑定停留在父任务，建根任务行为不变。"""
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    active_file = root / "tasks" / ".active"

    p = run(root, "create", "--title", "子任务", "--slug", "child", "--parent", pid)
    focus = active_file.read_text(encoding="utf-8").strip()
    check("H-17 子任务创建后活跃指针指向父任务", focus == pid, focus)
    check("H-17 输出提示父任务为活跃",
          "保持在父任务" in p.stdout and pid in p.stdout, p.stdout.strip())

    run(root, "create", "--title", "子任务B", "--slug", "child-b", "--parent", pid, session="s1")
    binding = json.loads((root / ".aof" / "sessions" / "s1.json").read_text(encoding="utf-8"))
    check("H-18 带会话建子任务后绑定指向父任务", binding.get("task_id") == pid, str(binding))

    p = run(root, "create", "--title", "独立任务", "--slug", "standalone", session="s1")
    sid = task_id_of(root, "standalone")
    focus = active_file.read_text(encoding="utf-8").strip()
    check("H-19 建根任务后活跃指针指向新任务", focus == sid, focus)
    check("H-19 根任务输出沿用原文案", "任务已创建并设为活跃" in p.stdout, p.stdout.strip())


def case_reject_invalid_parent(tmp):
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    run(root, "create", "--title", "子任务", "--slug", "child", "--parent", pid)
    cid = task_id_of(root, "child")

    p = run(root, "create", "--title", "孤儿", "--slug", "orphan", "--parent", "2020-01-01-nope")
    check("H-03 父任务不存在被拒绝", p.returncode != 0 and "任务不存在" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    check("H-03 未产生孤儿目录", not (root / "tasks" / "2020-01-01-orphan").exists()
          and task_id_of(root, "orphan") is None)

    p = run(root, "create", "--title", "孙任务", "--slug", "grand", "--parent", cid)
    check("H-04 三层嵌套被拒绝", p.returncode != 0 and "最多两层" in (p.stdout + p.stderr),
          (p.stdout + p.stderr).strip())
    check("H-04 未产生孙任务目录", task_id_of(root, "grand") is None)

    run(root, "set", "done", "--force", "--note", "自检置 done", "--task", pid)
    p = run(root, "create", "--title", "晚到子任务", "--slug", "late-child", "--parent", pid)
    check("H-05 已完成父任务拒绝新子任务",
          p.returncode != 0 and "已完成" in (p.stdout + p.stderr), (p.stdout + p.stderr).strip())
    check("H-05 未产生晚到子任务目录", task_id_of(root, "late-child") is None)


def case_list_tree(tmp):
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    run(root, "create", "--title", "子任务A", "--slug", "child-a", "--parent", pid)
    run(root, "create", "--title", "子任务B", "--slug", "child-b", "--parent", pid)
    ca = task_id_of(root, "child-a")
    cb = task_id_of(root, "child-b")

    p = run(root, "list")
    lines = [ln for ln in p.stdout.splitlines() if ln.strip()]
    child_lines = [ln for ln in lines if ca in ln or cb in ln]
    check("H-06 默认 list 子任务不缩进",
          all(not (ln.startswith("        ") or ln.startswith("    *")) for ln in child_lines),
          str(child_lines))
    check("H-06 默认 list 保留表头", lines and lines[0].startswith("活跃"), p.stdout.strip())

    p = run(root, "list", "--tree")
    lines = p.stdout.splitlines()
    parent_line = next((i for i, ln in enumerate(lines) if pid in ln), -1)
    child_idx = [i for i, ln in enumerate(lines) if ca in ln or cb in ln]
    check("H-07 --tree 子任务缩进四空格", bool(child_idx)
          and all(lines[i].startswith("    ") for i in child_idx), p.stdout.strip())
    check("H-07 --tree 子任务位于父任务之后", parent_line >= 0 and bool(child_idx)
          and min(child_idx) > parent_line, p.stdout.strip())

    run(root, "set", "done", "--force", "--note", "自检归档父任务", "--task", pid)
    p = run(root, "finish", "--task", pid, "--no-commit", "--skip-distill")
    check("H-08 父任务可独立收口", p.returncode == 0, (p.stdout + p.stderr).strip())
    p = run(root, "list", "--tree")
    orphan = [ln for ln in p.stdout.splitlines() if ca in ln or cb in ln]
    check("H-08 父任务归档后子任务平铺并标注",
          bool(orphan) and all("（父任务已归档）" in ln for ln in orphan), p.stdout.strip())
    check("H-08 平铺子任务无缩进",
          all(not (ln.startswith("        ") or ln.startswith("    *")) for ln in orphan),
          p.stdout.strip())

    p = run(root, "list", "--tree", "--status", "planning")
    check("H-09 --status 过滤保留子任务",
          p.returncode == 0 and any(ca in ln for ln in p.stdout.splitlines()), p.stdout.strip())


def case_finish_warning(tmp):
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    run(root, "create", "--title", "子任务", "--slug", "child", "--parent", pid)
    cid = task_id_of(root, "child")
    run(root, "set", "done", "--force", "--note", "自检收口告警", "--task", pid)

    p = run(root, "finish", "--task", pid, "--no-commit", "--skip-distill")
    check("H-10 收口退出码为 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("H-10 未完成子任务写入告警", cid in p.stderr and "未完成子任务" in p.stderr,
          p.stderr.strip())
    month = datetime.now().strftime("%Y-%m")
    check("H-10 父任务仍完成归档",
          (root / "tasks" / "archive" / month / pid).is_dir())


def case_archived_child_counted(tmp):
    """H-12/H-13：子任务归档后父任务汇总不回落，树形展示保留并标注。"""
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "parent")
    pid = task_id_of(root, "parent")
    run(root, "create", "--title", "子任务", "--slug", "child", "--parent", pid)
    cid = task_id_of(root, "child")

    p = run(root, "status", "--task", pid)
    check("H-12 初始汇总为 1 个 planning",
          "子任务：1 个（planning 1）" in p.stdout, p.stdout.strip())

    run(root, "set", "done", "--force", "--note", "自检归档子任务", "--task", cid)
    p = run(root, "finish", "--task", cid, "--no-commit", "--skip-distill")
    check("H-12 子任务收口成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("H-12 子任务已离开活跃目录", not (root / "tasks" / cid).exists())

    p = run(root, "status", "--task", pid)
    check("H-12 归档后汇总数量不回落",
          "子任务：1 个" in p.stdout, p.stdout.strip())
    check("H-12 归档子任务计入 done", "done 1" in p.stdout, p.stdout.strip())

    p = run(root, "list", "--tree")
    lines = p.stdout.splitlines()
    kid = [ln for ln in lines if cid in ln]
    check("H-13 归档子任务仍随父任务展示", bool(kid), p.stdout.strip())
    check("H-13 归档子任务带「已归档」标注",
          bool(kid) and "（已归档）" in kid[0], p.stdout.strip())
    check("H-13 归档子任务不进入顶层",
          bool(kid) and all(ln.startswith("    ") for ln in kid), p.stdout.strip())


def case_legacy_v2(tmp):
    root = make_root(tmp, with_git=False)
    tid = "2026-01-01-legacy"
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    legacy = {
        "schema_version": 2, "rev": 0, "id": tid, "slug": "legacy", "title": "存量任务",
        "status": "planning", "blocked_from": None,
        "created_at": "2026-01-01T00:00:00+08:00", "updated_at": "2026-01-01T00:00:00+08:00",
        "owner": "selftest", "branch": None, "meta": {}, "progress_notes": [],
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": None, "approved_by": None},
            "design": {"path": "design.md", "approved_at": None, "approved_by": None},
            "implement": {"path": "implement.md", "approved_at": None, "approved_by": None},
        },
        "verification": {"status": "pending", "by": None, "at": None,
                         "notes": None, "submitted_session": None, "executor": "manual"},
        "history": [],
    }
    (d / "task.json").write_text(json.dumps(legacy, ensure_ascii=False, indent=2), encoding="utf-8")
    p = run(root, "note", "存量任务写入验证", "--task", tid)
    check("H-11 v2 任务可读写", p.returncode == 0, (p.stdout + p.stderr).strip())
    disk = read_task(root, tid)
    check("H-11 保存后 schema_version 为 3", disk.get("schema_version") == 3,
          str(disk.get("schema_version")))
    check("H-11 缺少 parent 视为根任务", disk.get("parent") is None)
    p = run(root, "status", "--task", tid)
    check("H-11 存量任务 status 正常", p.returncode == 0 and "子任务：" not in p.stdout,
          (p.stdout + p.stderr).strip())


def _advance_to_checking(root, tid):
    """把指定任务推进到 checking：写文档、确认三件套、声明一条必需检查并送检。"""
    tdir = root / "tasks" / tid
    (tdir / "design.md").write_text("# 设计\n", encoding="utf-8")
    (tdir / "implement.md").write_text(
        "# 实现计划\n\n## 2. 涉及文件列表\n\n- `x.py`\n", encoding="utf-8")
    run(root, "approve", "prd", "--task", tid)
    run(root, "approve", "design", "--task", tid)
    run(root, "checks", "add", "--id", "gate", "--command", "python -c 'pass'",
        "--expect", "exit=0", "--task", tid)
    run(root, "approve", "implement", "--task", tid)
    run(root, "submit", "--task", tid)


def case_children_gate(tmp):
    """H-14/H-15：父任务验收的子任务门禁（默认 block，配置 warn 降级）。"""
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "父任务", "--slug", "gate-parent")
    pid = task_id_of(root, "gate-parent")
    run(root, "create", "--title", "子任务", "--slug", "gate-child", "--parent", pid)
    cid = task_id_of(root, "gate-child")
    _advance_to_checking(root, pid)
    run(root, "check-result", "--id", "gate", "--exit-code", "0", "--task", pid)
    p = run(root, "verify", "passed", "--executor", "subagent", "--task", pid)
    out = p.stdout + p.stderr
    check("H-14 默认 block 拒绝父任务 passed",
          p.returncode != 0 and "未完成子任务" in out and cid in out, out.strip())
    check("H-14 状态仍为 checking", read_task(root, pid)["status"] == "checking",
          read_task(root, pid)["status"])

    cfg_path = root / ".aof" / aof_config_yaml.CONFIG_FILENAME
    cfg = aof_config_yaml.load(cfg_path) if cfg_path.exists() else {}
    cfg.setdefault("verification", {})["children_gate"] = "warn"
    write_config(root, cfg)
    p = run(root, "verify", "passed", "--executor", "subagent", "--task", pid)
    check("H-15 warn 模式放行", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("H-15 stderr 保留子任务告警", "未完成子任务" in p.stderr, p.stderr.strip())
    check("H-15 状态为 done", read_task(root, pid)["status"] == "done",
          read_task(root, pid)["status"])


def case_done_backward(tmp):
    """H-16：done 的相邻回退为 checking，跨级仍被拒绝。"""
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "自检 done 回退", "--slug", "done-back")
    tid = task_id_of(root, "done-back")
    _advance_to_checking(root, tid)
    run(root, "check-result", "--id", "gate", "--exit-code", "0")
    run(root, "verify", "passed", "--executor", "subagent")
    p = run(root, "set", "implementing", "--note", "跳步纠正")
    check("H-16 done 不能跨级回退到 implementing",
          p.returncode != 0 and "非法流转" in (p.stdout + p.stderr), (p.stdout + p.stderr).strip())
    p = run(root, "set", "checking", "--note", "验收结论纠正")
    check("H-16 done 可相邻回退到 checking",
          p.returncode == 0 and read_task(root, tid)["status"] == "checking",
          (p.stdout + p.stderr).strip())
    check("H-16 回退保留 implement 确认记录",
          bool(read_task(root, tid)["artifacts"]["implement"].get("approved_at")),
          str(read_task(root, tid)["artifacts"]["implement"]))


def main():
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    cases = [("子任务创建与汇总", case_create_child),
             ("子任务创建后活跃指针", case_parent_active),
             ("非法父任务拒绝", case_reject_invalid_parent),
             ("层级列表展示", case_list_tree),
             ("收口告警", case_finish_warning),
             ("归档子任务汇总", case_archived_child_counted),
             ("存量任务兼容", case_legacy_v2),
             ("父任务子任务门禁", case_children_gate),
             ("done 相邻回退", case_done_backward)]
    for name, fn in cases:
        with tempfile.TemporaryDirectory(prefix="aof-hierarchy-") as tmp:
            fn(tmp)
    print()
    if FAILURES:
        print(f"自检未通过：{len(FAILURES)} 项失败")
        for f in FAILURES:
            print(f"  - {f}")
        return 1
    print("自检通过：两层父子关系、进度汇总、树形展示、收口告警与存量任务兼容均正常")
    return 0


if __name__ == "__main__":
    sys.exit(main())
