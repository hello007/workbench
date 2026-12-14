#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 知识沉淀自检 —— 在临时目录构造任务，验证 distill 子命令与收口门禁行为。

仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库的真实 tasks/ 与 .aof/，可随时重复执行。

用法：python skills/scripts/selfcheck-distill.py
"""
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import (AOF_SCRIPTS, FAILURES, TASK_PY, TEMPLATES, check, drive_to_done,
                               write_config,
                               git, make_root, read_task, run, task_id_of)


def case_distill_writes(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-ok", [])
    p = run(root, "distill", "--files",
            "docs/agent-resources/reference/a.md,docs\\agent-resources\\reference\\b.md,"
            "docs/agent-resources/reference/a.md")
    data = read_task(root, tid)
    d = data.get("meta", {}).get("distill", {})
    check("D-01 distill 返回成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("D-01 meta.distill 字段齐全",
          all(k in d for k in ("at", "by", "files", "skipped", "reason")), str(d))
    check("D-01 路径去重并统一分隔符",
          d.get("files") == ["docs/agent-resources/reference/a.md",
                             "docs/agent-resources/reference/b.md"], str(d.get("files")))
    check("D-01 操作者取自 .developer", d.get("by") == "selftest", str(d.get("by")))


def case_status_rejected(tmp):
    root = make_root(tmp)
    run(root, "create", "--title", "自检 planning", "--slug", "distill-planning")
    tid = task_id_of(root, "distill-planning")
    p = run(root, "distill", "--files", "docs/a.md")
    check("D-02 planning 状态被拒绝", p.returncode != 0 and "状态" in (p.stderr + p.stdout),
          (p.stdout + p.stderr).strip())
    check("D-02 未写入 meta.distill", "distill" not in read_task(root, tid).get("meta", {}))


def case_skip_reason(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-skip", [])
    p = run(root, "distill", "--skipped", "2")
    check("D-03 跳过条数缺少原因被拒绝",
          p.returncode != 0 and "原因" in (p.stderr + p.stdout), (p.stdout + p.stderr).strip())
    p = run(root, "distill", "--skipped", "2", "--reason", "两条为一次性细节")
    d = read_task(root, tid).get("meta", {}).get("distill", {})
    check("D-03 带原因可记录", p.returncode == 0 and d.get("skipped") == 2
          and d.get("reason") == "两条为一次性细节", str(d))


def case_empty_rejected(tmp):
    root = make_root(tmp)
    drive_to_done(root, "distill-empty", [])
    p = run(root, "distill")
    check("D-04 无文件且无跳过被拒绝",
          p.returncode != 0 and "至少" in (p.stderr + p.stdout), (p.stdout + p.stderr).strip())


def case_finish_gate(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-gate", [])
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    p = run(root, "finish")
    check("D-05 未沉淀任务收口被拒绝",
          p.returncode != 0 and "尚未沉淀知识" in (p.stderr + p.stdout), (p.stdout + p.stderr).strip())
    check("D-05 未发生归档", (root / "tasks" / tid).exists())
    p = run(root, "finish", "--skip-distill")
    check("D-05 --skip-distill 可归档", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("D-05 已归档", not (root / "tasks" / tid).exists())


def case_finish_after_distill(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-then-finish", [])
    run(root, "distill", "--files", "docs/knowledge.md")
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    p = run(root, "finish")
    check("D-06 已沉淀任务可直接收口", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("D-06 已归档", not (root / "tasks" / tid).exists())


def case_config_defaults(tmp):
    root = make_root(tmp, with_git=False)
    code = (
        "import sys\n"
        f"sys.path.insert(0, {str(root / AOF_SCRIPTS)!r})\n"
        "import task\n"
        "cfg = task.load_config()\n"
        "print(cfg['knowledge']['root'])\n"
        "print(repr(cfg['knowledge']['sync_command']))\n"
    )
    p = subprocess.run([sys.executable, "-c", code], cwd=str(root), capture_output=True,
                       text=True, encoding="utf-8", errors="replace",
                       env={**os.environ, "PYTHONIOENCODING": "utf-8"})
    lines = p.stdout.strip().splitlines()
    check("D-07 knowledge 默认值可用",
          p.returncode == 0 and lines[:2] == ["docs/agent-resources", "''"], p.stdout + p.stderr)
    write_config(root, {"knowledge": {"root": "spec/", "sync_command": "echo sync"}})
    p = subprocess.run([sys.executable, "-c", code], cwd=str(root), capture_output=True,
                       text=True, encoding="utf-8", errors="replace",
                       env={**os.environ, "PYTHONIOENCODING": "utf-8"})
    lines = p.stdout.strip().splitlines()
    check("D-07 自定义 knowledge 生效",
          p.returncode == 0 and lines[:2] == ["spec/", "'echo sync'"], p.stdout + p.stderr)


def case_knowledge_root_reported(tmp):
    """D-08：distill 输出沉淀根目录，相对路径以仓库根为基准。"""
    root = make_root(tmp)
    drive_to_done(root, "distill-root", [])
    expected = str((root / "docs" / "agent-resources").resolve())
    p = run(root, "distill", "--files", "docs/a.md")
    check("D-08 默认根目录为仓库根下绝对路径",
          f"沉淀根目录：{expected}" in p.stdout, p.stdout.strip())

    write_config(root, {"knowledge": {"root": "spec/"}})
    p = run(root, "distill", "--files", "docs/a.md")
    expected_custom = str((root / "spec").resolve())
    check("D-08 自定义 knowledge.root 生效",
          f"沉淀根目录：{expected_custom}" in p.stdout, p.stdout.strip())


def case_files_dedup_edges(tmp):
    """D-09：路径去重覆盖重复项、反斜杠、空项与首尾空白。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-dedup", [])
    p = run(root, "distill", "--files",
            " docs/a.md ,docs/a.md,docs\\a.md,, spec/b.md ")
    d = read_task(root, tid).get("meta", {}).get("distill", {})
    check("D-09 去重后仅保留两个不同路径",
          p.returncode == 0 and d.get("files") == ["docs/a.md", "spec/b.md"],
          str(d.get("files")))


def case_reject_keeps_task_file(tmp):
    """D-10：状态拒绝时不改写 task.json（未确认即不落盘）。"""
    root = make_root(tmp)
    run(root, "create", "--title", "自检 planning", "--slug", "distill-guard")
    tid = task_id_of(root, "distill-guard")
    tj = root / "tasks" / tid / "task.json"
    before = tj.read_bytes()
    p = run(root, "distill", "--files", "docs/a.md")
    check("D-10 拒绝时 task.json 字节不变",
          p.returncode != 0 and tj.read_bytes() == before, (p.stdout + p.stderr).strip())


def case_missing_root_autocreate(tmp):
    """D-11：knowledge.root 指向不存在的目录时自动创建且不中断。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-missing-root", [])
    write_config(root, {"knowledge": {"root": "no-such-dir"}})
    p = run(root, "distill", "--files", "docs/a.md")
    d = read_task(root, tid).get("meta", {}).get("distill", {})
    check("D-11 缺失目录自动创建",
          "已创建沉淀根目录" in p.stdout and (root / "no-such-dir").is_dir(),
          p.stdout.strip())
    check("D-11 标记仍写入", p.returncode == 0 and bool(d.get("files")), str(d))


def case_sync_command(tmp):
    """D-12：--sync 执行 knowledge.sync_command；失败时保留沉淀标记。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-sync", [])

    p = run(root, "distill", "--files", "docs/a.md")
    check("D-12 未开启 --sync 时不执行派生同步",
          not (root / "sync.out").exists(), p.stdout.strip())

    write_config(root, {"knowledge": {"root": "docs/agent-resources",
                                      "sync_command": "echo SYNC-OK>sync.out"}})
    p = run(root, "distill", "--files", "docs/a.md", "--sync")
    out = root / "sync.out"
    check("D-12 sync_command 执行成功",
          p.returncode == 0 and out.exists() and "SYNC-OK" in out.read_text(encoding="utf-8"),
          (p.stdout + p.stderr).strip())

    write_config(root, {"knowledge": {"root": "docs/agent-resources",
                                      "sync_command": "exit 1"}})
    p = run(root, "distill", "--files", "docs/a.md", "--sync")
    d = read_task(root, tid).get("meta", {}).get("distill", {})
    check("D-12 执行失败返回非零",
          p.returncode != 0 and "执行失败" in (p.stderr + p.stdout),
          (p.stdout + p.stderr).strip())
    check("D-12 失败后沉淀标记保留", bool(d.get("files")), str(d))

    write_config(root, {"knowledge": {"root": "docs/agent-resources", "sync_command": ""}})
    p = run(root, "distill", "--files", "docs/a.md", "--sync")
    check("D-12 未配置时仅提示",
          p.returncode == 0 and "未配置 knowledge.sync_command" in p.stdout,
          (p.stdout + p.stderr).strip())


def load_task_module():
    """按文件路径加载 task.py，读取提示常量（不依赖 sys.path 或安装态）。"""
    import importlib.util
    spec = importlib.util.spec_from_file_location("aof_task_under_test", TASK_PY)
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod


def skill_files(name):
    """技能文件可能位于源码态（skills/<name>/）或安装态（.claude/skills/<name>/）。"""
    repo_root = TASK_PY.parent.parent  # 源码层为 skills/，安装态为仓库根
    return [p for p in (repo_root / name / "SKILL.md",
                        repo_root / ".claude" / "skills" / name / "SKILL.md")
            if p.exists()]


def case_finish_gate_hint(tmp):
    """收口门禁报错须给出带任务 id 的可复制命令（FR-03）。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-gate-hint", [])
    p = run(root, "finish")
    out = p.stdout + p.stderr
    check("D-13 门禁仍拒绝归档", p.returncode != 0 and "尚未沉淀知识" in out, out.strip())
    check("D-13 报错含留痕命令与实际任务 id",
          f"distill --task {tid} --skipped 0 --reason" in out, out.strip())
    check("D-13 报错含跳过归档命令",
          f"finish --task {tid} --skip-distill" in out, out.strip())


def case_skipped_zero(tmp):
    """确无可沉淀内容时 --skipped 0 加原因可留痕，随后收口放行（FR-03、AC-2）。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "distill-none", [])
    p = run(root, "distill", "--skipped", "0", "--reason", "本轮无可沉淀内容")
    d = read_task(root, tid).get("meta", {}).get("distill", {})
    check("D-14 skipped=0 加原因可记录", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("D-14 留痕字段为空文件与原因",
          d.get("files") == [] and d.get("skipped") == 0
          and d.get("reason") == "本轮无可沉淀内容", str(d))
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    p = run(root, "finish")
    check("D-14 留痕后收口放行", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("D-14 已归档", not (root / "tasks" / tid).exists())


def case_done_status_order(tmp):
    """done 态下一步按 distill、commit、finish 顺序给出（FR-01、AC-3）。"""
    root = make_root(tmp)
    drive_to_done(root, "distill-status-order", [])
    p = run(root, "status")
    out = p.stdout
    i1, i2, i3 = out.find("/aof-distill"), out.find("/aof-commit"), out.find("/aof-finish")
    check("D-15 done 态三步齐全", -1 not in (i1, i2, i3), out.strip())
    check("D-15 顺序为 distill 在 commit 前、commit 在 finish 前",
          -1 not in (i1, i2, i3) and i1 < i2 < i3, f"位置 {i1}/{i2}/{i3}")


def case_skill_hint_text(tmp):
    """三份技能文件的收尾提示须逐字引用 FINISH_FLOW_HINT（FR-02、AC-5）。"""
    hint = load_task_module().FINISH_FLOW_HINT
    check("D-16 常量不含「下一步」字样", "下一步" not in hint, hint)
    for name in ("aof-check", "aof-finish", "aof-commit"):
        paths = skill_files(name)
        if not paths:
            # 安装运行态下技能目录不在 .aof/ 同级，措辞一致性由源码仓自检覆盖
            check(f"D-16 {name} 技能文件缺失（安装运行态跳过）", True, "")
            continue
        check(f"D-16 {name} 逐字包含收尾提示",
              any(hint in p.read_text(encoding="utf-8") for p in paths),
              "、".join(str(p) for p in paths))


CASES = [case_distill_writes, case_status_rejected, case_skip_reason, case_empty_rejected,
         case_finish_gate, case_finish_after_distill, case_config_defaults,
         case_knowledge_root_reported, case_files_dedup_edges, case_reject_keeps_task_file,
         case_missing_root_autocreate, case_sync_command,
         case_finish_gate_hint, case_skipped_zero, case_done_status_order,
         case_skill_hint_text]


def main():
    for case in CASES:
        with tempfile.TemporaryDirectory(prefix="aof-distill-") as tmp:
            try:
                case(tmp)
            except Exception as e:  # 单个用例异常不阻断其余用例
                check(f"{case.__name__} 执行异常", False, repr(e))
    print()
    if FAILURES:
        print(f"未通过 {len(FAILURES)} 项：{', '.join(FAILURES)}")
        return 1
    print("全部通过")
    return 0


if __name__ == "__main__":
    sys.exit(main())
