#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""transcript-metrics 自检 —— 临时仓构造绑定与 transcript 夹具，端到端验证指标生成。

覆盖任务 2026-11-11-transcript-metrics-aggregation FR-01/04/05/06/07/08：
正常生成与口径、幂等、全局开关三态、降级两分支、损坏行跳过、收口后拒绝、
收口挂点在技能文档中的登记。仅依赖 Python 标准库（ADR-0002）。
全部断言通过返回 0，任一项失败返回 1。脚本不读写仓库真实 tasks/ 与真实
~/.claude/projects（transcript 根经 --transcript-root 注入临时目录），可重复执行。

用法：python skills/scripts/selfcheck-transcript-metrics.py
"""
import json
import shutil
import sys
import tempfile
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import FAILURES, check, exit_code, write_config

import aof_config_yaml

HERE = Path(__file__).resolve().parent
TID = "2026-11-01-tt1"


def make_repo(tmp, status="implementing", config=None):
    """临时仓：安装态脚本 + 最小 task.json + 两个会话绑定。"""
    root = Path(tmp)
    scripts = root / ".aof" / "scripts"
    scripts.mkdir(parents=True, exist_ok=True)
    shutil.copyfile(HERE / "task.py", scripts / "task.py")
    shutil.copyfile(HERE / "aof_transcript.py", scripts / "aof_transcript.py")
    shutil.copyfile(HERE / "aof_common.py", scripts / "aof_common.py")
    shutil.copyfile(HERE / "aof_config_yaml.py", scripts / "aof_config_yaml.py")
    shutil.copyfile(HERE / "aof_errors.py", scripts / "aof_errors.py")
    shutil.copyfile(HERE / "aof_events.py", scripts / "aof_events.py")
    shutil.copyfile(HERE / "aof_io.py", scripts / "aof_io.py")
    shutil.copyfile(HERE / "aof_log.py", scripts / "aof_log.py")
    shutil.copyfile(HERE / "aof_contract.py", scripts / "aof_contract.py")
    shutil.copyfile(HERE / "aof_rules.py", scripts / "aof_rules.py")
    tdir = root / "tasks" / TID
    tdir.mkdir(parents=True, exist_ok=True)
    task = {"schema_version": 3, "id": TID, "slug": "tt1", "title": "自检任务",
            "status": status, "created_at": "2026-11-01T10:00:00+08:00",
            "updated_at": "2026-11-01T10:00:00+08:00", "rev": 1, "history": []}
    (tdir / "task.json").write_text(json.dumps(task), encoding="utf-8")
    for k in ("sess-aaa1", "sess-aaa2"):
        (root / ".aof" / "sessions").mkdir(parents=True, exist_ok=True)
        (root / ".aof" / "sessions" / f"{k}.json").write_text(
            json.dumps({"task_id": TID, "bound_at": "2026-11-01T10:00:00+08:00"}), encoding="utf-8")
    if config is not None:
        write_config(root, config)
    return root


def u(ts, content, side=False):
    return json.dumps({"type": "user", "timestamp": ts, "isSidechain": side,
                       "message": {"role": "user", "content": content}})


def a(ts, inp, out, tools=(), side=False):
    return json.dumps({"type": "assistant", "timestamp": ts, "isSidechain": side,
                       "message": {"role": "assistant",
                                   "content": [{"type": "tool_use", "id": "tu", "name": n, "input": {}}
                                               for n in tools],
                                   "usage": {"input_tokens": inp, "output_tokens": out,
                                             "cache_creation_input_tokens": 0,
                                             "cache_read_input_tokens": 0}}})


def make_transcripts(root, files, subagents=None):
    """按 ~/.claude/projects/<项目目录>/<key>.jsonl 结构造夹具；返回 transcript 根（tx 层）。

    subagents 结构：{会话 key: {agent id: {"type": agentType 或 None, "lines": [...]}}}，
    落到 ``<key>/subagents/agent-<id>.jsonl`` 与配套 ``.meta.json``。
    """
    tx = root / "tx"
    proj = tx / "proj"
    proj.mkdir(parents=True, exist_ok=True)
    for key, lines in files.items():
        (proj / f"{key}.jsonl").write_text("\n".join(lines), encoding="utf-8")
    for key, agents in (subagents or {}).items():
        sd = proj / key / "subagents"
        sd.mkdir(parents=True, exist_ok=True)
        for aid, spec in agents.items():
            (sd / f"agent-{aid}.jsonl").write_text("\n".join(spec["lines"]), encoding="utf-8")
            if spec.get("type") is not None:
                (sd / f"agent-{aid}.meta.json").write_text(json.dumps({
                    "agentType": spec["type"], "description": "d", "toolUseId": "call_1",
                    "spawnDepth": 1, "requestShape": "background",
                    "requestNonInteractive": True,
                }), encoding="utf-8")
    return tx


def run(root, tx=None, subcmd="transcript-metrics"):
    """隔离会话标识调用安装态 task.py；AOF_SESSION 不注入（绑定靠文件扫描）。"""
    import os
    import subprocess
    env = dict(os.environ)
    for k in ("AOF_SESSION", "CLAUDE_CODE_SESSION_ID"):
        env.pop(k, None)
    args = [sys.executable, str(root / ".aof" / "scripts" / "task.py"), subcmd, "--task", TID]
    if tx is not None:
        args += ["--transcript-root", str(tx)]
    return subprocess.run(args, cwd=str(root), capture_output=True, text=True,
                          encoding="utf-8", errors="replace", env=env)


def metrics_of(root):
    return json.loads((root / "tasks" / TID / "metrics.json").read_text(encoding="utf-8"))


def main():
    tmp = tempfile.TemporaryDirectory()

    # TM-01 正常生成：双会话求和、分组、零正文
    r1 = make_repo(str(Path(tmp.name) / "r1"))
    tx1 = make_transcripts(r1, {
        "sess-aaa1": [u("2026-11-01T10:00:00Z", "修复登录超时"), a("2026-11-01T10:00:30Z", 100, 10, ("Read",))],
        "sess-aaa2": [u("2026-11-01T11:00:00Z", "继续排查"), a("2026-11-01T11:00:20Z", 200, 20, ("Read", "Edit"))],
    })
    p1 = run(r1, tx1)
    check("TM-01 exit0", p1.returncode == 0, p1.stderr)
    if p1.returncode == 0:
        m1 = metrics_of(r1)
        check("TM-01 tokens_sum", m1["main"]["tokens"]["total"] == 330, str(m1["main"]))
        check("TM-01 turns", m1["main"]["turns"] == 2, str(m1["main"]))
        check("TM-01 tools", m1["main"]["tools"] == {"Edit": 1, "Read": 2}, str(m1["main"]["tools"]))
        check("TM-01 sessions_sorted", m1["sessions"] == ["sess-aaa1", "sess-aaa2"], str(m1["sessions"]))
        check("TM-01 schema_v1", m1["schema_version"] == 1 and m1["source"] == "transcript", str(m1.get("source")))
        check("TM-01 zero_leak", "修复登录超时" not in json.dumps(m1, ensure_ascii=False))
        check("TM-01 subagent_zero", m1["subagent"]["tokens"]["total"] == 0, str(m1["subagent"]))

        # TM-02 幂等：重复执行输出一致（generated_at 除外；按原文本比对，键序漂移也算失败）
        run(r1, tx1)
        strip_gen = lambda s: "\n".join(l for l in s.splitlines() if '"generated_at"' not in l)
        t1a = strip_gen((r1 / "tasks" / TID / "metrics.json").read_text(encoding="utf-8"))
        run(r1, tx1)
        t1b = strip_gen((r1 / "tasks" / TID / "metrics.json").read_text(encoding="utf-8"))
        check("TM-02 idempotent", t1a == t1b)

    # TM-03 开关关闭：不产出
    r3 = make_repo(str(Path(tmp.name) / "r3"), config={"metrics": {"enabled": False}})
    p3 = run(r3, make_transcripts(r3, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "q")]}))
    check("TM-03 exit0", p3.returncode == 0, p3.stderr)
    check("TM-03 no_file", not (r3 / "tasks" / TID / "metrics.json").exists())

    # TM-04 非法值：回退默认开启并 stderr 告警
    r4 = make_repo(str(Path(tmp.name) / "r4"), config={"metrics": {"enabled": "yes"}})
    p4 = run(r4, make_transcripts(r4, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "q")]}))
    check("TM-04 exit0", p4.returncode == 0, p4.stderr)
    check("TM-04 warn", "metrics.enabled" in p4.stderr, p4.stderr)
    check("TM-04 produced", p4.returncode == 0 and metrics_of(r4)["source"] == "transcript")

    # TM-05 降级-无绑定
    r5 = make_repo(str(Path(tmp.name) / "r5"))
    (r5 / ".aof" / "sessions" / "sess-aaa1.json").unlink()
    (r5 / ".aof" / "sessions" / "sess-aaa2.json").unlink()
    p5 = run(r5, Path(tmp.name) / "r5" / "tx")
    check("TM-05 exit0", p5.returncode == 0, p5.stderr)
    if p5.returncode == 0:
        m5 = metrics_of(r5)
        check("TM-05 unavailable", m5["source"] == "unavailable", str(m5.get("source")))
        check("TM-05 reason", "无会话 key 可定位" in m5.get("reason", ""), m5.get("reason", ""))

    # TM-06 降级-绑定在但 transcript 全缺失
    r6 = make_repo(str(Path(tmp.name) / "r6"))
    p6 = run(r6, r6 / "tx")  # tx 目录不存在
    check("TM-06 exit0", p6.returncode == 0, p6.stderr)
    if p6.returncode == 0:
        m6 = metrics_of(r6)
        check("TM-06 unavailable", m6["source"] == "unavailable", str(m6.get("source")))
        check("TM-06 reason", "缺失" in m6.get("reason", ""), m6.get("reason", ""))

    # TM-07 损坏行跳过计数
    r7 = make_repo(str(Path(tmp.name) / "r7"))
    tx7 = make_transcripts(r7, {"sess-aaa1": ["{broken", json.dumps([1]),
                                               u("2026-11-01T10:00:00Z", "q"),
                                               a("2026-11-01T10:00:10Z", 5, 1)]})
    p7 = run(r7, tx7)
    check("TM-07 exit0", p7.returncode == 0, p7.stderr)
    if p7.returncode == 0:
        m7 = metrics_of(r7)
        check("TM-07 corrupt", m7["corrupt_lines"] == 2, str(m7.get("corrupt_lines")))
        check("TM-07 still_counts", m7["main"]["tokens"]["total"] == 6, str(m7["main"]["tokens"]))

    # TM-08 done 拒绝：保护最终快照
    r8 = make_repo(str(Path(tmp.name) / "r8"), status="done")
    p8 = run(r8, make_transcripts(r8, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "q")]}))
    check("TM-08 exit1", p8.returncode == 1, f"rc={p8.returncode} {p8.stderr}")
    check("TM-08 no_file", not (r8 / "tasks" / TID / "metrics.json").exists())

    # TM-10 子 agent 文件发现与 agentType 分组：整份计入 subagent 组，主组不受影响
    r10 = make_repo(str(Path(tmp.name) / "r10"))
    tx10 = make_transcripts(
        r10, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "主链"), a("2026-11-01T10:00:10Z", 100, 10)]},
        subagents={"sess-aaa1": {
            "v1": {"type": "aof-verifier", "lines": [
                u("2026-11-01T10:05:00Z", "验收", side=True),
                a("2026-11-01T10:05:10Z", 40, 4, ("Read",), side=True),
                a("2026-11-01T10:05:20Z", 60, 6, ("Read",), side=True)]},
            "r1": {"type": "aof-research", "lines": [
                a("2026-11-01T10:06:00Z", 10, 1, side=True)]},
            "n1": {"type": None, "lines": [
                a("2026-11-01T10:07:00Z", 5, 1, side=True)]},
        }})
    p10 = run(r10, tx10)
    check("TM-10 exit0", p10.returncode == 0, p10.stderr)
    if p10.returncode == 0:
        m10 = metrics_of(r10)
        check("TM-10 subagent_tokens", m10["subagent"]["tokens"]["total"] == 127,
              str(m10["subagent"]["tokens"]))
        check("TM-10 main_unchanged", m10["main"]["tokens"]["total"] == 110,
              str(m10["main"]["tokens"]))
        check("TM-10 subagent_files", m10["subagent_files"] == 3, str(m10.get("subagent_files")))
        check("TM-10 by_type_keys", sorted(m10["subagent_by_type"]) ==
              ["aof-research", "aof-verifier", "unknown"], str(sorted(m10["subagent_by_type"])))
        check("TM-10 verifier_bucket", m10["subagent_by_type"]["aof-verifier"]["tokens"]["total"] == 110,
              str(m10["subagent_by_type"]["aof-verifier"]["tokens"]))
        check("TM-10 unknown_bucket", m10["subagent_by_type"]["unknown"]["tokens"]["total"] == 6,
              str(m10["subagent_by_type"]["unknown"]["tokens"]))
        check("TM-10 zero_leak", "验收" not in json.dumps(m10, ensure_ascii=False))

    # TM-11 无子 agent 目录：subagent 组记 0 且不降级（PRD FR-05）
    r11 = make_repo(str(Path(tmp.name) / "r11"))
    p11 = run(r11, make_transcripts(r11, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "q")]}))
    check("TM-11 exit0", p11.returncode == 0, p11.stderr)
    if p11.returncode == 0:
        m11 = metrics_of(r11)
        check("TM-11 source", m11["source"] == "transcript", str(m11.get("source")))
        check("TM-11 subagent_zero", m11["subagent"]["tokens"]["total"] == 0, str(m11["subagent"]))
        check("TM-11 by_type_empty", m11["subagent_by_type"] == {}, str(m11.get("subagent_by_type")))
        check("TM-11 files_zero", m11["subagent_files"] == 0, str(m11.get("subagent_files")))

    # TM-12 收口补采：done 任务凭 submitted_session 覆盖验收子 agent；普通调用仍拒绝
    r12 = make_repo(str(Path(tmp.name) / "r12"), status="done")
    tpath = r12 / "tasks" / TID / "task.json"
    tdata = json.loads(tpath.read_text(encoding="utf-8"))
    tdata["verification"] = {"status": "passed", "submitted_session": "sess-aaa1"}
    tpath.write_text(json.dumps(tdata), encoding="utf-8")
    for k in ("sess-aaa1", "sess-aaa2"):  # 模拟 verify passed 转 done 后的绑定清理
        (r12 / ".aof" / "sessions" / f"{k}.json").unlink()
    tx12 = make_transcripts(
        r12, {"sess-aaa1": [u("2026-11-01T10:00:00Z", "主链"), a("2026-11-01T10:00:10Z", 100, 10)]},
        subagents={"sess-aaa1": {"v1": {"type": "aof-verifier", "lines": [
            a("2026-11-01T10:05:10Z", 40, 4, ("Read",), side=True)]}}})
    p12 = run(r12, tx12, subcmd="transcript-metrics-refresh")
    check("TM-12 refresh_exit0", p12.returncode == 0, p12.stderr)
    if p12.returncode == 0:
        m12 = metrics_of(r12)
        check("TM-12 refresh_subagent", m12["subagent"]["tokens"]["total"] == 44,
              str(m12["subagent"]["tokens"]))
        check("TM-12 refresh_type", m12["subagent_by_type"].get("aof-verifier", {}).get(
            "tokens", {}).get("total") == 44, str(m12.get("subagent_by_type")))
        check("TM-12 refresh_files", m12["subagent_files"] == 1, str(m12.get("subagent_files")))
    p12b = run(r12, tx12)  # 普通调用在 done 上仍拒绝
    check("TM-12 done_still_refused", p12b.returncode != 0, f"rc={p12b.returncode}")

    # TM-09 挂点登记：aof-check 含 transcript-metrics 且位于 submit 之前（送检快照）；
    # aof-finish 含 transcript-metrics-refresh 且位于 task.py finish 之前（归档前补采验收成本）
    check_skill = finish_skill = None
    for cand in (Path("skills") / "aof-check" / "SKILL.md",
                 Path(".claude") / "skills" / "aof-check" / "SKILL.md"):
        if cand.exists():
            check_skill = cand
            break
    for cand in (Path("skills") / "aof-finish" / "SKILL.md",
                 Path(".claude") / "skills" / "aof-finish" / "SKILL.md"):
        if cand.exists():
            finish_skill = cand
            break
    check("TM-09 skill_found", check_skill is not None, "aof-check SKILL.md 未找到")
    if check_skill is not None:
        text = check_skill.read_text(encoding="utf-8")
        idx_hook = text.find("transcript-metrics")
        idx_submit = text.find("task.py submit")
        check("TM-09 hook_registered", idx_hook >= 0)
        check("TM-09 hook_before_submit",
              idx_hook >= 0 and idx_submit >= 0 and idx_hook < idx_submit,
              f"hook@{idx_hook} submit@{idx_submit}")
    if finish_skill is not None:
        text = finish_skill.read_text(encoding="utf-8")
        idx_refresh = text.find("transcript-metrics-refresh")
        idx_finish = text.find("task.py finish")
        check("TM-09 finish_refresh_registered", idx_refresh >= 0,
              "aof-finish 应含收口补采步骤（凭 submitted_session 覆盖验收子 agent）")
        check("TM-09 finish_refresh_before_finish",
              idx_refresh >= 0 and idx_finish >= 0 and idx_refresh < idx_finish,
              f"refresh@{idx_refresh} finish@{idx_finish}")

    tmp.cleanup()
    sys.exit(exit_code())


if __name__ == "__main__":
    main()
