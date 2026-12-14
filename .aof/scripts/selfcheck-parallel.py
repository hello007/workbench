#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 并行能力自检 —— 在临时目录构造多会话环境，验证会话隔离与并发安全。

仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库的真实 tasks/ 与 .aof/sessions/，可随时重复执行。

用法：python skills/scripts/selfcheck-parallel.py
"""
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import (AOF_SCRIPTS, FAILURES, TASK_PY, TEMPLATES, check, run,
                               task_id_of, write_config)

# 斜杠命令判定：`/aof-` 前必须是行首或空白；路径片段（如 scripts/aof-evidence-export.py）不算命令
SLASH_CMD_RE = re.compile(r"(?<![A-Za-z0-9])/aof-")


def has_slash_command(text):
    return bool(SLASH_CMD_RE.search(text))


def setup(root):
    (root / ".aof").mkdir(parents=True, exist_ok=True)
    (root / "tasks").mkdir(parents=True, exist_ok=True)
    (root / AOF_SCRIPTS).mkdir(parents=True, exist_ok=True)
    # 同目录依赖一并复制：aof_config_yaml（配置解析）、aof_errors（异常基类）与 aof_io（原子写）
    for name in ("task.py", "aof_config_yaml.py", "aof_contract.py", "aof_errors.py",
                 "aof_common.py", "aof_events.py", "aof_io.py", "aof_log.py", "aof_rules.py"):
        shutil.copyfile(TASK_PY.parent / name, root / AOF_SCRIPTS / name)
    if TEMPLATES.exists():
        shutil.copytree(TEMPLATES, root / ".aof" / "templates", dirs_exist_ok=True)
    (root / ".aof" / ".developer").write_text("name=selftest\n", encoding="utf-8")


def assert_binding_isolation(root):
    a = run(root, "create", "--title", "自检任务甲", "--slug", "task-a", session="alpha")
    b = run(root, "create", "--title", "自检任务乙", "--slug", "task-b", session="beta")
    check("创建两个任务", a.returncode == 0 and b.returncode == 0, (a.stderr + b.stderr).strip())
    id_a, id_b = task_id_of(root, "task-a"), task_id_of(root, "task-b")
    if not id_a or not id_b:
        check("任务 id 可解析", False)
        return None, None

    sa = run(root, "status", session="alpha")
    sb = run(root, "status", session="beta")
    head_a = sa.stdout.splitlines()[0] if sa.stdout.splitlines() else ""
    head_b = sb.stdout.splitlines()[0] if sb.stdout.splitlines() else ""
    check("会话 alpha 解析到自己的任务", id_a in head_a, head_a)
    check("会话 beta 解析到自己的任务", id_b in head_b, head_b)

    override = run(root, "status", "--task", id_b, session="alpha")
    check("--task 显式指定覆盖会话绑定", id_b in override.stdout)

    fallback = run(root, "status")
    check("无会话标识回退 .active", id_b in fallback.stdout)
    return id_a, id_b


def assert_concurrent_write(root, id_a):
    code = (
        "import sys, json\n"
        f"sys.path.insert(0, {str(root / AOF_SCRIPTS)!r})\n"
        "import task\n"
        "cfg = task.load_config()\n"
        f"tid = {id_a!r}\n"
        "d1 = task.load_task(cfg, tid)\n"
        "d2 = task.load_task(cfg, tid)\n"
        "d1['progress_notes'].append({'at': task.now_iso(), 'by': 'p1', 'text': 'first'})\n"
        "task.save_task(cfg, tid, d1)\n"
        "d2['progress_notes'].append({'at': task.now_iso(), 'by': 'p2', 'text': 'second'})\n"
        "try:\n"
        "    task.save_task(cfg, tid, d2)\n"
        "    print('NO_CONFLICT')\n"
        "except task.AofError as e:\n"
        "    print('CONFLICT:' + str(e))\n"
    )
    p = subprocess.run([sys.executable, "-c", code], cwd=str(root), capture_output=True,
                       text=True, encoding="utf-8", errors="replace")
    check("并发第二次写入被 rev 拒绝", "CONFLICT:" in p.stdout, p.stdout + p.stderr)
    disk = json.loads((root / "tasks" / id_a / "task.json").read_text(encoding="utf-8"))
    texts = [n.get("text") for n in disk.get("progress_notes", [])]
    check("冲突后磁盘内容保持首次写入", "first" in texts and "second" not in texts)


def assert_done_cleanup(root, id_a, id_b):
    p = run(root, "set", "done", "--force", "--note", "自检收尾", "--task", id_a, session="alpha")
    check("任务可流转至 done", p.returncode == 0, p.stderr.strip())
    sessions = root / ".aof" / "sessions"
    check("done 后指向该任务的绑定被清除", not (sessions / "alpha.json").exists())
    check("指向其他任务的绑定保留", (sessions / "beta.json").exists())


def assert_hook_lines(root, id_b):
    p = run(root, "hook", "prompt", session="beta", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("UserPromptSubmit 注入 3 行", len(lines) == 3, f"实际 {len(lines)} 行")

    p = run(root, "hook", "session-start", session="beta", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("SessionStart 注入不超过 5 行", 1 <= len(lines) <= 5, f"实际 {len(lines)} 行")

    run(root, "set", "done", "--force", "--note", "自检收尾", "--task", id_b, session="beta")
    p = run(root, "hook", "prompt", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("done 态注入完成提示且无下一步动作",
          len(lines) == 3 and "已完成" in p.stdout and "下一步" not in p.stdout,
          f"输出：{p.stdout.strip()}")


def assert_no_task_hint(root):
    """无可用任务时的启动提示：仅 startup 注入，开关可关闭，未完成任务数并入第三行。"""
    p = run(root, "hook", "session-start", stdin_text='{"source":"startup"}')
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("无任务 startup 注入 3 行提示", len(lines) == 3, f"实际 {len(lines)} 行")
    check("提示含风暴默认入口与脚本保底入口",
          "/aof-brainstorm" in p.stdout
          and "python .aof/scripts/task.py create" in p.stdout, p.stdout.strip())
    check("提示不再把 /aof-create 作为下一步",
          not re.search(r"(?<![A-Za-z0-9])/aof-create(?![A-Za-z0-9])", p.stdout), p.stdout.strip())
    check("提示含首条回复确认指令", "首条回复" in p.stdout, p.stdout.strip())

    for source in ("clear", "compact", "resume"):
        p = run(root, "hook", "session-start", stdin_text=json.dumps({"source": source}))
        check(f"source={source} 不注入无任务提示", not p.stdout.strip(), p.stdout.strip())

    p = run(root, "hook", "session-start", stdin_text="{}")
    check("无 source 字段按 startup 提示", bool(p.stdout.strip()), p.stdout.strip())

    p = run(root, "hook", "prompt", stdin_text='{"source":"startup"}')
    check("UserPromptSubmit 不注入无任务提示", not p.stdout.strip(), p.stdout.strip())

    run(root, "create", "--title", "未完成甲", "--slug", "pending-a")
    run(root, "create", "--title", "未完成乙", "--slug", "pending-b")
    (root / "tasks" / ".active").unlink(missing_ok=True)
    p = run(root, "hook", "session-start", stdin_text='{"source":"startup"}')
    check("提示附未完成任务数",
          "2 个未完成任务" in p.stdout and "/aof-resume" in p.stdout, p.stdout.strip())

    write_config(root, {"tasks_root": "tasks", "hooks": {"no_task_hint": False}})
    p = run(root, "hook", "session-start", stdin_text='{"source":"startup"}')
    check("hooks.no_task_hint=false 时无任务静默", not p.stdout.strip(), p.stdout.strip())


def assert_invalid_key(root):
    for bad in ("../evil", "a/b", "a.b", "x" * 65):
        p = run(root, "status", "--session", bad)
        check(f"非法会话标识被拒绝：{bad[:12]}", p.returncode != 0, p.stdout.strip())
    # 显式空串不等于「未提供」：必须报错，不得静默回退 .active
    p = run(root, "status", "--session", "")
    check("--session 空串被拒绝", p.returncode != 0, (p.stdout + p.stderr).strip())
    p = run(root, "status", session="")
    check("AOF_SESSION 空串被拒绝", p.returncode != 0, (p.stdout + p.stderr).strip())
    stray = [p.name for p in (root / ".aof" / "sessions").glob("*.json")]
    check("非法标识未产生绑定文件", "evil.json" not in stray and not any("evil" in s for s in stray))


def assert_v1_upgrade(root):
    tid = "2026-01-01-v1-compat"
    d = root / "tasks" / tid
    d.mkdir(parents=True, exist_ok=True)
    legacy = {
        "schema_version": 1, "id": tid, "slug": "v1-compat", "title": "v1 兼容任务",
        "status": "planning", "blocked_from": None,
        "created_at": "2026-01-01T00:00:00+08:00", "updated_at": "2026-01-01T00:00:00+08:00",
        "owner": "selftest", "branch": None, "meta": {}, "progress_notes": [],
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": None, "approved_by": None},
            "design": {"path": "design.md", "approved_at": None, "approved_by": None},
            "implement": {"path": "implement.md", "approved_at": None, "approved_by": None},
        },
        "verification": {"status": "pending", "by": None, "at": None,
                         "notes": None, "submitted_session": None},
        "history": [],
    }
    (d / "task.json").write_text(json.dumps(legacy, ensure_ascii=False, indent=2), encoding="utf-8")
    p = run(root, "note", "v1 兼容性写入", "--task", tid)
    check("v1 task.json 可正常读取写入", p.returncode == 0, p.stderr.strip())
    disk = json.loads((d / "task.json").read_text(encoding="utf-8"))
    check("保存后 schema_version 升至 3", disk.get("schema_version") == 3, str(disk.get("schema_version")))
    check("保存后写入 rev 且递增", isinstance(disk.get("rev"), int) and disk["rev"] >= 1)


def assert_degraded_prompt(root):
    """degraded 安装态提示改写（问题清单 D-02）：config 分级为 dsh 形态时提示无斜杠命令。

    同场景内先以「无 capability_grading 的 config」对照断言斜杠保留（分级缺失不推断），
    再改写为 degraded 断言脚本化文案——同一产出点两态对照，防止单边断言恒真。
    """
    write_config(root, {"tasks_root": "tasks"})
    run(root, "create", "--title", "降级态自检", "--slug", "degraded-a", session="alpha")
    # 对照：分级缺失（存量安装态）→ 提示保持斜杠原文
    p = run(root, "status", session="alpha")
    check("分级缺失时 status 保留斜杠命令", "/aof-approve" in p.stdout, p.stdout.strip())

    write_config(root, {
        "tasks_root": "tasks",
        "capability_grading": {"skills_assembly": "full", "command_surface": "degraded",
                               "hook_events": "degraded", "sub_agents": "full"},
    })

    p = run(root, "status", session="alpha")
    check("degraded status 下一步无斜杠命令", not has_slash_command(p.stdout), p.stdout.strip())
    check("degraded status 下一步含脚本命令", "python .aof/scripts/task.py approve prd" in p.stdout,
          p.stdout.strip())

    p = run(root, "hook", "prompt", session="alpha", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("degraded prompt 注入 3 行且无斜杠命令",
          len(lines) == 3 and not has_slash_command(p.stdout), f"实际 {len(lines)} 行：{p.stdout.strip()}")

    p = run(root, "hook", "session-start", session="alpha", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("degraded session-start 行数约束保持且无斜杠命令",
          1 <= len(lines) <= 5 and not has_slash_command(p.stdout),
          f"实际 {len(lines)} 行：{p.stdout.strip()}")

    run(root, "set", "done", "--force", "--note", "自检收尾", "--task",
        task_id_of(root, "degraded-a"), session="alpha")
    p = run(root, "hook", "prompt", stdin_text="{}")
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("degraded done 态注入 3 行、无下一步且无斜杠命令",
          len(lines) == 3 and "下一步" not in p.stdout and not has_slash_command(p.stdout),
          f"输出：{p.stdout.strip()}")
    check("degraded done 态完成提示含脚本收口", "task.py finish" in p.stdout, p.stdout.strip())

    # 留一个未完成任务，供无任务提示断言「未完成数并入脚本 resume 入口」
    run(root, "create", "--title", "降级态未完成", "--slug", "degraded-b", session="alpha")
    (root / "tasks" / ".active").unlink(missing_ok=True)
    p = run(root, "hook", "session-start", stdin_text='{"source":"startup"}')
    lines = [l for l in p.stdout.splitlines() if l.strip()]
    check("degraded 无任务 startup 注入 3 行且无斜杠命令",
          len(lines) == 3 and not has_slash_command(p.stdout)
          and "python .aof/scripts/task.py create" in p.stdout,
          f"实际 {len(lines)} 行：{p.stdout.strip()}")
    check("degraded 无任务提示含脚本 resume 入口",
          "python .aof/scripts/task.py resume --task" in p.stdout
          and "1 个未完成任务" in p.stdout, p.stdout.strip())

    p = run(root, "status")
    check("degraded 无活跃 status 摘要无斜杠命令", not has_slash_command(p.stdout), p.stdout.strip())


def main():
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    if not TASK_PY.exists():
        print(f"错误: 未找到 {TASK_PY}", file=sys.stderr)
        return 1
    with tempfile.TemporaryDirectory(prefix="aof-selfcheck-") as tmp:
        root = Path(tmp)
        setup(root)
        ids = assert_binding_isolation(root)
        if ids:
            id_a, id_b = ids
            assert_concurrent_write(root, id_a)
            # 顺序约束：done 清理会删除绑定，必须在 hook 的 done 态测试之前执行，
            # 否则 beta 绑定被提前清除，无法验证「其他任务绑定保留」
            assert_done_cleanup(root, id_a, id_b)
            assert_hook_lines(root, id_b)
        assert_invalid_key(root)
        assert_v1_upgrade(root)
    with tempfile.TemporaryDirectory(prefix="aof-selfcheck-nohint-") as tmp:
        hint_root = Path(tmp)
        setup(hint_root)
        assert_no_task_hint(hint_root)
    with tempfile.TemporaryDirectory(prefix="aof-selfcheck-degraded-") as tmp:
        deg_root = Path(tmp)
        setup(deg_root)
        assert_degraded_prompt(deg_root)
    print()
    if FAILURES:
        print(f"自检未通过：{len(FAILURES)} 项失败")
        for f in FAILURES:
            print(f"  - {f}")
        return 1
    print("自检通过：会话隔离、并发保护、绑定清理、注入行数、无任务提示、标识校验、schema 升级均正常")
    return 0


if __name__ == "__main__":
    sys.exit(main())
