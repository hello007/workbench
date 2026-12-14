#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 自检脚本公共模块 —— 临时环境构造、task.py 调用与断言输出。

5 个 selfcheck-*.py 共用本模块，避免同一辅助函数多份副本漂移。
仅依赖 Python 标准库（ADR-0002）。随 4 个自检脚本一同安装到 <target>/.aof/scripts/。
"""
import json
import os
import shutil
import subprocess
import sys
from pathlib import Path

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

import aof_config_yaml

HERE = Path(__file__).resolve().parent
TASK_PY = HERE / "task.py"
# 源码层 HERE 为 skills/scripts/，模板在 skills/templates/；安装后 HERE 为 .aof/scripts/，
# 模板在上一级 .aof/templates/——两种形态均命中「先查同目录、再查上一级」的探测顺序。
TEMPLATES = HERE / "templates" if (HERE / "templates").is_dir() else HERE.parent / "templates"
# 临时根内的脚本安装位置，与 install.py 的 AOF_SCRIPTS_DIR 一致
AOF_SCRIPTS = Path(".aof") / "scripts"

GIT_ENV = {"GIT_AUTHOR_NAME": "selftest", "GIT_AUTHOR_EMAIL": "selftest@example.com",
           "GIT_COMMITTER_NAME": "selftest", "GIT_COMMITTER_EMAIL": "selftest@example.com"}

FAILURES = []


def check(name, cond, detail=""):
    if cond:
        print(f"[PASS] {name}")
    else:
        print(f"[FAIL] {name}{('  ' + detail) if detail else ''}")
        FAILURES.append(name)


def exit_code():
    return 1 if FAILURES else 0


def run(root, *args, session=None, stdin_text=None):
    """在临时根目录下调用 task.py；隔离会话标识，避免受宿主环境影响。"""
    env = dict(os.environ)
    for k in ("AOF_SESSION", "CLAUDE_CODE_SESSION_ID"):
        env.pop(k, None)
    if session is not None:
        env["AOF_SESSION"] = session
    return subprocess.run(
        [sys.executable, str(root / AOF_SCRIPTS / "task.py"), *args],
        cwd=str(root), capture_output=True, text=True,
        encoding="utf-8", errors="replace", env=env,
        input=stdin_text if stdin_text is not None else "",
    )


def git(root, *args):
    return subprocess.run(["git", *args], cwd=str(root), capture_output=True, text=True,
                          encoding="utf-8", errors="replace", env={**os.environ, **GIT_ENV})


def make_root(tmp, with_git=True):
    root = Path(tmp)
    (root / ".aof").mkdir(parents=True, exist_ok=True)
    (root / "tasks").mkdir(parents=True, exist_ok=True)
    (root / AOF_SCRIPTS).mkdir(parents=True, exist_ok=True)
    # task.py 的同目录依赖须一并复制，否则临时环境导入失败：aof_config_yaml（配置）、
    # aof_errors（异常基类）与 aof_io（原子写）
    for name in ("task.py", "aof_common.py", "aof_config_yaml.py", "aof_contract.py",
                 "aof_errors.py", "aof_events.py", "aof_io.py", "aof_log.py", "aof_rules.py"):
        shutil.copyfile(HERE / name, root / AOF_SCRIPTS / name)
    if TEMPLATES.exists():
        shutil.copytree(TEMPLATES, root / ".aof" / "templates", dirs_exist_ok=True)
    (root / ".aof" / ".developer").write_text("name=selftest\n", encoding="utf-8")
    # 状态脚本导入同目录模块会产生 __pycache__，运行日志写入 .aof/logs/，
    # 审计事件写入 .aof/events/；临时仓需与安装器生成的 AOF_GITIGNORE 一致地忽略三者
    (root / ".aof" / ".gitignore").write_text(
        "__pycache__/\n*.pyc\nlogs/\nevents/\n", encoding="utf-8")
    if with_git:
        git(root, "init", "-q")
        git(root, "add", "-A")
        git(root, "commit", "-q", "-m", "init")
    return root


def write_config(root, data):
    """以 YAML 子集写入临时仓运行时配置（.aof/config.yml），覆盖既有内容。"""
    path = Path(root) / ".aof" / aof_config_yaml.CONFIG_FILENAME
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(aof_config_yaml.dump(data), encoding="utf-8")
    return path


def task_id_of(root, slug):
    for d in sorted((root / "tasks").iterdir()):
        tj = d / "task.json"
        if tj.exists():
            try:
                if json.loads(tj.read_text(encoding="utf-8")).get("slug") == slug:
                    return d.name
            except json.JSONDecodeError:
                continue
    return None


def drive_to_done(root, slug, files, distill=False):
    """创建任务并走完整状态机到 done；返回任务 id。"""
    run(root, "create", "--title", f"自检 {slug}", "--slug", slug)
    tid = task_id_of(root, slug)
    tdir = root / "tasks" / tid
    (tdir / "design.md").write_text("# 设计\n", encoding="utf-8")
    listing = "\n".join(f"- `{f}`" for f in files)
    (tdir / "implement.md").write_text(
        f"# 实现计划\n\n## 2. 涉及文件列表\n\n{listing}\n", encoding="utf-8")
    run(root, "approve", "prd")
    run(root, "approve", "design")
    # 确认 implement 前必须已声明确定性检查（FR-29 门禁前移）；占位项可选，随后统一显式降级
    run(root, "checks", "add", "--id", "selfcheck-baseline",
        "--command", "python -c 'pass'", "--expect", "exit=0", "--optional")
    run(root, "approve", "implement")
    # 自检构造的任务不声明确定性检查，按显式降级路径送检（FR-29）
    run(root, "checks", "mode", "semantic-only", "--reason", "自检构造任务：仅语义验收")
    run(root, "submit")
    # 自检构造走子 agent 执行器：人工验收需逐条复核记录（N5），与本处职责无关
    run(root, "verify", "passed", "--executor", "subagent", session="verifier")
    if distill:
        # 收口门禁要求先记录知识沉淀；本自检聚焦归档行为，统一补一条标记
        run(root, "distill", "--files", "docs/knowledge.md")
    return tid


def read_task(root, tid):
    return json.loads((root / "tasks" / tid / "task.json").read_text(encoding="utf-8"))
