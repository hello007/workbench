#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 归档收口自检 —— 在临时目录构造 git 仓库与任务，验证 /aof-finish 行为。

仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库的真实 tasks/ 与 .aof/，可随时重复执行。

用法：python skills/scripts/selfcheck-finish.py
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

from _selfcheck_common import (AOF_SCRIPTS, FAILURES, check, drive_to_done, git, make_root,
                               run, task_id_of)


def case_not_done(tmp):
    root = make_root(tmp)
    run(root, "create", "--title", "自检未完成", "--slug", "not-done")
    tid = task_id_of(root, "not-done")
    p = run(root, "finish")
    check("C-01 非 done 任务被拒绝", p.returncode != 0 and "仅 done" in (p.stderr + p.stdout))
    check("C-01 未发生归档", (root / "tasks" / tid).exists()
          and not (root / "tasks" / "archive").exists())


def case_full_flow(tmp):
    root = make_root(tmp)
    (root / "src").mkdir()
    (root / "src" / "app.py").write_text("x = 1\n", encoding="utf-8")
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "base")
    tid = drive_to_done(root, "finish-case", ["src/app.py"], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")

    # C-02 命中清单的未提交改动 → 阻断
    (root / "src" / "app.py").write_text("x = 2\n", encoding="utf-8")
    p = run(root, "finish")
    check("C-02 命中清单脏文件阻断", p.returncode != 0 and "未提交改动" in (p.stderr + p.stdout),
          (p.stdout + p.stderr).strip())
    check("C-02 未发生归档", (root / "tasks" / tid).exists()
          and not (root / "tasks" / "archive").exists())

    # C-03 不在清单内的脏文件 → 仅提示
    git(root, "checkout", "--", "src/app.py")
    (root / "src" / "other.py").write_text("y = 1\n", encoding="utf-8")
    p = run(root, "finish")
    check("C-03 非清单脏文件仅提示", p.returncode == 0
          and "不在本任务文件清单内" in p.stderr, (p.stdout + p.stderr).strip())
    check("S-01 默认输出自动提交提示",
          "commit-state" in p.stdout and tid in p.stdout, p.stdout.strip())
    month = datetime.now().strftime("%Y-%m")
    dst = root / "tasks" / "archive" / month / tid
    check("C-06 归档到 tasks/archive/<YYYY-MM>/", dst.is_dir())
    check("C-06 活跃指针已清理", not (root / "tasks" / ".active").exists()
          or tid not in (root / "tasks" / ".active").read_text(encoding="utf-8"))

    # C-04 journal 结构
    jp = dst / "journal.md"
    text = jp.read_text(encoding="utf-8") if jp.exists() else ""
    check("C-04 journal 含一级标题", text.startswith("# 会话日志："))
    check("C-04 journal 含元数据字段", all(k in text for k in
          ("- 操作人：selftest", "- 任务：", "- 状态：done", "- 关联提交：", "- 归档位置：")))
    check("C-04 journal 含待补写章节", "### 本次做了什么" in text and "### 遗留项" in text)

    # C-07 list --archived
    p = run(root, "list", "--archived")
    check("C-07 list --archived 列出归档任务", tid in p.stdout, p.stdout.strip())
    p = run(root, "list", "--archived", "--month", "1999-01")
    check("C-07 --month 过滤生效", tid not in p.stdout)


def case_journal_append(tmp):
    root = make_root(tmp, with_git=False)
    run(root, "create", "--title", "自检追加", "--slug", "append-case")
    tid = task_id_of(root, "append-case")
    code = (
        "import sys\n"
        f"sys.path.insert(0, {str(root / AOF_SCRIPTS)!r})\n"
        "import task\n"
        "cfg = task.load_config()\n"
        f"task.append_journal(cfg, {tid!r}, '## 第一节' + chr(10) * 2 + '甲', '标题')\n"
        f"p = task.append_journal(cfg, {tid!r}, '## 第二节' + chr(10) * 2 + '乙', '标题')\n"
        "print(open(p, encoding='utf-8').read())\n"
    )
    p = subprocess.run([sys.executable, "-c", code], cwd=str(root), capture_output=True,
                       text=True, encoding="utf-8", errors="replace",
                       env={**os.environ, "PYTHONIOENCODING": "utf-8"})
    out = p.stdout
    check("C-05 journal 追加不覆盖", p.returncode == 0 and "第一节" in out and "第二节" in out,
          p.stderr.strip())
    check("C-05 一级标题只出现一次", out.count("# 会话日志：") == 1)


def case_untracked_dir(tmp):
    """新建目录内从未提交过的文件：git 默认会把整个目录折叠为 `?? dir/`，不得漏判。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "untracked-dir", ["src/newmod.py"], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    (root / "src").mkdir()
    (root / "src" / "newmod.py").write_text("v = 1\n", encoding="utf-8")
    p = run(root, "finish")
    check("C-10 未跟踪新目录内的清单文件阻断", p.returncode != 0
          and "未提交改动" in (p.stderr + p.stdout), (p.stdout + p.stderr).strip())
    check("C-10 未发生归档", (root / "tasks" / tid).exists())


def case_finish_all(tmp):
    root = make_root(tmp)
    tid_a = drive_to_done(root, "all-a", [], distill=True)
    tid_b = drive_to_done(root, "all-b", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "two tasks")
    p = run(root, "finish", "--all")
    check("C-08 --all 归档两个任务", p.returncode == 0 and "本次归档 2 个任务" in p.stdout,
          (p.stdout + p.stderr).strip())
    check("C-08 两个任务目录均已移出",
          not (root / "tasks" / tid_a).exists() and not (root / "tasks" / tid_b).exists())
    check("S-02 批量提示含全部任务 id",
          "commit-state" in p.stdout and tid_a in p.stdout and tid_b in p.stdout,
          p.stdout.strip())


def case_no_git(tmp):
    root = make_root(tmp, with_git=False)
    drive_to_done(root, "nogit", ["src/app.py"], distill=True)
    (root / "src").mkdir(exist_ok=True)
    (root / "src" / "app.py").write_text("x = 1\n", encoding="utf-8")
    p = run(root, "finish")
    check("C-09 非 git 目录可正常归档", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("C-09 输出降级提示", "git 不可用" in p.stderr)
    month = datetime.now().strftime("%Y-%m")
    jp = root / "tasks" / "archive" / month / task_id_of_path(root, "nogit") / "journal.md"
    text = jp.read_text(encoding="utf-8") if jp.exists() else ""
    check("C-09 journal 标注 git 不可用", "（git 不可用，未记录）" in text)


def task_id_of_path(root, slug):
    for month_dir in sorted((root / "tasks" / "archive").iterdir()):
        for d in sorted(month_dir.iterdir()):
            tj = d / "task.json"
            if tj.exists() and json.loads(tj.read_text(encoding="utf-8")).get("slug") == slug:
                return d.name
    return slug


def archived_dir(root, tid):
    return root / "tasks" / "archive" / datetime.now().strftime("%Y-%m") / tid


def fill_journal(root, tid):
    jp = archived_dir(root, tid) / "journal.md"
    jp.write_text(jp.read_text(encoding="utf-8").replace("（待补写）", "已完成"),
                  encoding="utf-8")


def commit_paths(root, rev="HEAD"):
    p = git(root, "show", "--name-only", "--format=", rev)
    return [x.strip().replace("\\", "/") for x in p.stdout.splitlines() if x.strip()]


def case_commit_state(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "commit-case", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    p = run(root, "finish", "--task", tid)
    check("T-01 收口成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    fill_journal(root, tid)
    p = run(root, "commit-state", tid)
    out = p.stdout + p.stderr
    check("T-01 自动提交成功", p.returncode == 0, out.strip())
    msg = git(root, "log", "-1", "--format=%s").stdout.strip()
    check("T-01 提交信息为 chore(task)", msg == f"chore(task): 归档 {tid}", msg)
    paths = commit_paths(root)
    check("T-01 仅含本任务归档前后路径",
          bool(paths) and all(x.startswith("tasks/") and tid in x for x in paths), str(paths))
    month = datetime.now().strftime("%Y-%m")
    body = git(root, "show", f"HEAD:tasks/archive/{month}/{tid}/journal.md").stdout
    check("T-01 提交内容已补写 journal", "已完成" in body and "（待补写）" not in body)


def case_commit_isolation(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "iso-main", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    run(root, "finish", "--task", tid)
    run(root, "create", "--title", "其他任务", "--slug", "iso-other")
    other_id = task_id_of(root, "iso-other")
    p = run(root, "commit-state", tid)
    check("T-02 隔离提交成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    paths = commit_paths(root)
    check("T-02 不含其他任务目录",
          bool(paths) and all(other_id not in x for x in paths), str(paths))
    dirty = git(root, "status", "--porcelain").stdout
    check("T-02 其他任务仍未提交", other_id in dirty)


def case_commit_keeps_staged(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "staged-case", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    run(root, "finish", "--task", tid)
    (root / "notes.txt").write_text("keep\n", encoding="utf-8")
    git(root, "add", "notes.txt")
    p = run(root, "commit-state", tid)
    check("T-03 自动提交成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    paths = commit_paths(root)
    check("T-03 无关暂存内容不进入提交", "notes.txt" not in paths, str(paths))
    still = git(root, "diff", "--cached", "--name-only").stdout
    check("T-03 无关暂存内容保留在索引", "notes.txt" in still, still)


def case_commit_all(tmp):
    root = make_root(tmp)
    tid_a = drive_to_done(root, "commit-all-a", [], distill=True)
    tid_b = drive_to_done(root, "commit-all-b", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "two tasks")
    before = int(git(root, "rev-list", "--count", "HEAD").stdout.strip())
    run(root, "finish", "--all")
    p = run(root, "commit-state", tid_a, tid_b)
    check("T-04 批量提交成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    after = int(git(root, "rev-list", "--count", "HEAD").stdout.strip())
    msg = git(root, "log", "-1", "--format=%s").stdout.strip()
    check("T-04 只产生一笔提交", after == before + 1, f"{before} -> {after}")
    check("T-04 提交信息含全部任务 id", tid_a in msg and tid_b in msg, msg)


def case_commit_hook_reject(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "hook-case", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    run(root, "finish", "--task", tid)
    hook = root / ".git" / "hooks" / "pre-commit"
    hook.write_text("#!/bin/sh\nexit 1\n", encoding="utf-8", newline="\n")
    os.chmod(hook, 0o755)
    p = run(root, "commit-state", tid)
    out = p.stdout + p.stderr
    check("T-05 提交失败非零退出", p.returncode != 0 and "自动状态提交失败" in out, out.strip())
    check("T-05 归档目录保留", archived_dir(root, tid).is_dir())
    check("T-05 输出手工补提交命令", "commit-state" in out)


def case_commit_no_git(tmp):
    root = make_root(tmp, with_git=False)
    tid = drive_to_done(root, "commit-nogit", [], distill=True)
    run(root, "finish", "--task", tid)
    p = run(root, "commit-state", tid)
    check("T-06 非 git 降级退出 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("T-06 输出降级提示", "git 不可用" in p.stderr)


def case_commit_ignored(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "ignored-case", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    (root / ".gitignore").write_text("tasks/archive/\n", encoding="utf-8")
    run(root, "finish", "--task", tid)
    p = run(root, "commit-state", tid)
    check("T-07 路径被忽略时降级退出 0", p.returncode == 0, (p.stdout + p.stderr).strip())
    check("T-07 输出排除提示", "排除" in p.stderr, p.stderr.strip())


def case_commit_untracked_task(tmp):
    """任务目录从未提交过：旧路径不存在也无删除可暂存，不得因此暂存失败。"""
    root = make_root(tmp)
    tid = drive_to_done(root, "untracked-task", [], distill=True)
    p = run(root, "finish", "--task", tid)
    check("T-09 未入库任务收口成功", p.returncode == 0, (p.stdout + p.stderr).strip())
    fill_journal(root, tid)
    p = run(root, "commit-state", tid)
    out = p.stdout + p.stderr
    check("T-09 未入库任务自动提交成功", p.returncode == 0, out.strip())
    paths = commit_paths(root)
    check("T-09 提交含归档路径与 tasks/.gitignore",
          bool(paths) and all(x.startswith("tasks/")
                              and (tid in x or x == "tasks/.gitignore") for x in paths),
          str(paths))


def case_gitignore_commit(tmp):
    """tasks/.gitignore 未入库时随收口提交（2026-11-06 交付演练 E-01）；
    任务外无未提交改动时 finish 末行不再提示提交（E-03 干净态）。"""
    root = make_root(tmp)
    (root / "tasks" / ".gitignore").write_text(
        "# aof 运行时文件\n.active\ntask.json.bak\n*.tmp\n", encoding="utf-8")
    tid = drive_to_done(root, "gitignore-case", [], distill=True)
    p = run(root, "finish", "--task", tid)
    out = p.stdout + p.stderr
    check("T-10 含未入库 .gitignore 收口成功", p.returncode == 0, out.strip())
    check("T-10 任务外无改动时末行不提示提交", "工作区无未提交改动" in out
          and "代码提交请在收口前完成" not in out, out.strip())
    fill_journal(root, tid)
    p = run(root, "commit-state", tid)
    out = p.stdout + p.stderr
    check("T-11 自动提交成功", p.returncode == 0, out.strip())
    paths = commit_paths(root)
    check("T-11 提交含 tasks/.gitignore 与归档路径",
          "tasks/.gitignore" in paths
          and any(x.startswith("tasks/archive/") and tid in x for x in paths), str(paths))
    # 内容判据（process-negative-assertion-scope.md 规则 6）：diff --quiet 判已跟踪零差异，
    # ls-files --others 判无未跟踪文件，不用 git status --porcelain 判空（stat 缓存与行尾转换假象）
    diff_clean = git(root, "diff", "--quiet").returncode == 0
    untracked = git(root, "ls-files", "--others", "--exclude-standard").stdout.strip()
    check("T-11 提交后工作区收净", diff_clean and untracked == "",
          f"diff_clean={diff_clean} untracked={untracked}")


def case_finish_tail_dirty(tmp):
    """任务外存在未提交改动时：finish 不阻断，末行保留提交提醒（2026-11-06 交付演练 E-03 脏态）。"""
    root = make_root(tmp)
    (root / "src").mkdir()
    (root / "src" / "base.py").write_text("b = 1\n", encoding="utf-8")
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "base")
    tid = drive_to_done(root, "tail-dirty", ["src/base.py"], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    (root / "src" / "extra.py").write_text("e = 1\n", encoding="utf-8")
    p = run(root, "finish", "--task", tid)
    out = p.stdout + p.stderr
    check("T-12 任务外脏文件不阻断", p.returncode == 0
          and "不在本任务文件清单内" in p.stderr, out.strip())
    check("T-12 任务外有改动时末行保留提交提醒", "代码提交请在收口前完成" in out, out.strip())
    check("T-12 归档完成", archived_dir(root, tid).is_dir())


def case_finish_no_commit(tmp):
    root = make_root(tmp)
    tid = drive_to_done(root, "no-commit-case", [], distill=True)
    git(root, "add", "-A")
    git(root, "commit", "-q", "-m", "task docs")
    p = run(root, "finish", "--task", tid, "--no-commit")
    out = p.stdout + p.stderr
    check("T-08 --no-commit 收口成功", p.returncode == 0, out.strip())
    check("T-08 提示手工状态提交",
          "/aof-commit --state" in p.stdout and "commit-state" not in p.stdout, p.stdout.strip())


def main():
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    cases = [("未完成任务拒绝", case_not_done), ("完整流程", case_full_flow),
             ("journal 追加", case_journal_append), ("未跟踪目录", case_untracked_dir),
             ("批量归档", case_finish_all),
             ("非 git 降级", case_no_git),
             ("自动状态提交", case_commit_state),
             ("提交路径隔离", case_commit_isolation),
             ("保留无关暂存", case_commit_keeps_staged),
             ("批量合并提交", case_commit_all),
             ("hook 拒绝提交", case_commit_hook_reject),
             ("提交非 git 降级", case_commit_no_git),
             ("忽略路径降级", case_commit_ignored),
             ("未入库任务提交", case_commit_untracked_task),
             ("gitignore 随收口入库", case_gitignore_commit),
             ("finish 末行任务外改动", case_finish_tail_dirty),
             ("--no-commit 开关", case_finish_no_commit)]
    for name, fn in cases:
        with tempfile.TemporaryDirectory(prefix="aof-finish-") as tmp:
            fn(tmp)
    print()
    if FAILURES:
        print(f"自检未通过：{len(FAILURES)} 项失败")
        for f in FAILURES:
            print(f"  - {f}")
        return 1
    print("自检通过：归档前置检查、journal 写入、批量归档、归档检索、自动状态提交与 git 降级均正常")
    return 0


if __name__ == "__main__":
    sys.exit(main())
