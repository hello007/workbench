#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""锚点可达性告警自检 —— 在临时目录端到端验证 E-02 的告警、回显与触发时点。

覆盖：不可达告警且不阻断（A-01）、全可达零告警（A-02）、行内容回显（A-03，E-02 同构）、
数据文件字段路径提示（A-04）、触发时点正确性（A-05）、回退后重新确认路径（A-06）、
无锚点静默（A-07）。
仅依赖 Python 标准库（ADR-0002）。全部断言通过返回 0，任一项失败返回 1。
脚本不读写仓库真实 tasks/，可随时重复执行。

用法：python skills/scripts/selfcheck-anchors.py
"""
import sys
import tempfile
from pathlib import Path
import os

# 只读检查零落盘：本进程与子进程都不写字节码（须在导入同目录模块之前设置）
sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from _selfcheck_common import FAILURES, check, exit_code, make_root, run, task_id_of

SAMPLE_LINES = [
    "# sample header",
    'executor = "manual_review"',
    'manual_review = "enabled"',
    "# filler 3",
    "# filler 4",
    "# filler 5",
    "# filler 6",
    "# filler 7",
    "# filler 8",
    "# filler 9",
]


def make_sample(root):
    d = root / "skills" / "scripts"
    d.mkdir(parents=True, exist_ok=True)
    (root / "data.json").write_text('{"k": "v"}\n{"k2": "v2"}\n', encoding="utf-8")
    (d / "sample.py").write_text("\n".join(SAMPLE_LINES) + "\n", encoding="utf-8")


def new_task(root, slug, prd_text=None, design_text=None):
    run(root, "create", "--title", f"自检 {slug}", "--slug", slug)
    tid = task_id_of(root, slug)
    tdir = root / "tasks" / tid
    if prd_text is not None:
        (tdir / "prd.md").write_text(prd_text, encoding="utf-8")
    (tdir / "design.md").write_text(design_text or "# 设计\n", encoding="utf-8")
    (tdir / "implement.md").write_text("# 实现计划\n", encoding="utf-8")
    return tid


def case_unreachable(tmp):
    """A-01：不可达锚点告警且不阻断——missing 与 out_of_range 各一，命令退出 0、流转 designing。"""
    root = make_root(tmp)
    make_sample(root)
    prd = ("## 5. 验收标准\n\n"
           "- AC-01 見 `skills/scripts/missing.py:1` 存在\n"
           "- AC-02 見 `skills/scripts/sample.py:99` 在范围内\n")
    tid = new_task(root, "anchors-unreachable", prd_text=prd)
    p = run(root, "approve", "prd")
    check("A-01 不可达锚点输出告警", "锚点不可达 `skills/scripts/missing.py:1`（文件不存在）" in p.stderr,
          p.stderr.strip())
    check("A-01 行号超界含文件行数", "行号超界（文件共 10 行）" in p.stderr, p.stderr.strip())
    check("A-01 告警不阻断退出 0", p.returncode == 0, f"rc={p.returncode}")
    st = run(root, "status")
    check("A-01 状态流转 designing", "designing" in st.stdout, st.stdout.strip())


def case_all_reachable(tmp):
    """A-02：全部锚点可达时零告警。"""
    root = make_root(tmp)
    make_sample(root)
    prd = "## 5. 验收标准\n\n- AC-01 見 `skills/scripts/sample.py:1-3` 覆盖三行\n"
    tid = new_task(root, "anchors-reachable", prd_text=prd)
    p = run(root, "approve", "prd")
    check("A-02 全可达无告警", p.returncode == 0 and "锚点不可达" not in p.stderr, p.stderr.strip())


def case_echo_mismatch(tmp):
    """A-03：行号可达但内容错位（E-02 同构）——告警含实际行内容供对照。"""
    root = make_root(tmp)
    make_sample(root)
    prd = ("## 5. 验收标准\n\n"
           "- AC-01 `skills/scripts/sample.py:1-2` 同时含 sample header 与 executor\n")
    tid = new_task(root, "anchors-echo", prd_text=prd)
    p = run(root, "approve", "prd")
    check("A-03 可达锚点输出回显提示", "提示: 锚点 `skills/scripts/sample.py:1-2` 处实际内容" in p.stderr,
          p.stderr.strip())
    check("A-03 回显含第 1 行实际内容", "1: # sample header" in p.stderr, p.stderr.strip())
    check("A-03 回显含第 2 行实际内容", '2: executor = "manual_review"' in p.stderr, p.stderr.strip())
    check("A-03 回显不阻断", p.returncode == 0, f"rc={p.returncode}")


def case_data_file_hint(tmp):
    """A-04：数据文件行号锚点附加字段路径提示（约定规则 4 口径）。"""
    root = make_root(tmp)
    make_sample(root)
    prd = "## 5. 验收标准\n\n- AC-01 `data.json:1-2` 含 k 与 k2 字段\n"
    tid = new_task(root, "anchors-data", prd_text=prd)
    p = run(root, "approve", "prd")
    check("A-04 数据文件锚点回显", "提示: 锚点 `data.json:1-2` 处实际内容" in p.stderr,
          p.stderr.strip())
    check("A-04 附加字段路径提示", "建议写字段路径" in p.stderr, p.stderr.strip())
    check("A-04 不阻断", p.returncode == 0, f"rc={p.returncode}")


def case_trigger_points(tmp):
    """A-05：时点正确性——approve design 触发 design.md 检查；approve implement 与 submit 不触发。"""
    root = make_root(tmp)
    make_sample(root)
    bad = "- AC-01 見 `skills/scripts/missing.py:1`\n"
    tid = new_task(root, "anchors-points",
                   prd_text="## 5. 验收标准\n\n- AC-01 見 `skills/scripts/sample.py:1`\n",
                   design_text=f"## 7. 测试策略\n\n{bad}")
    p_prd = run(root, "approve", "prd")
    check("A-05 prd 确认可达锚点无告警", "锚点不可达" not in p_prd.stderr, p_prd.stderr.strip())
    p_design = run(root, "approve", "design")
    check("A-05 design 确认触发 design.md 锚点告警", "锚点不可达 `skills/scripts/missing.py:1`" in p_design.stderr,
          p_design.stderr.strip())
    run(root, "checks", "add", "--id", "selfcheck-baseline",
        "--command", "python -c 'pass'", "--expect", "exit=0", "--optional")
    p_impl = run(root, "approve", "implement")
    check("A-05 implement 确认不触发锚点告警", p_impl.returncode == 0 and "锚点不可达" not in p_impl.stderr,
          p_impl.stderr.strip())
    run(root, "checks", "mode", "semantic-only", "--reason", "自检构造任务：仅语义验收")
    p_submit = run(root, "submit")
    check("A-05 submit 不触发锚点告警", p_submit.returncode == 0 and "锚点不可达" not in p_submit.stderr,
          p_submit.stderr.strip())


def case_reconfirm(tmp):
    """A-06：回退到 planning 后重新确认 prd.md 同样触发告警（FR-43 回退路径）。"""
    root = make_root(tmp)
    make_sample(root)
    tid = new_task(root, "anchors-reconfirm",
                   prd_text="## 5. 验收标准\n\n- AC-01 見 `skills/scripts/missing.py:1`\n")
    run(root, "approve", "prd")
    run(root, "approve", "design")
    run(root, "checks", "add", "--id", "selfcheck-baseline",
        "--command", "python -c 'pass'", "--expect", "exit=0", "--optional")
    run(root, "approve", "implement")
    run(root, "set", "designing", "--note", "回退修订 PRD")
    run(root, "set", "planning", "--note", "回退修订 PRD")
    p = run(root, "approve", "prd", session="reconfirm")
    check("A-06 回退后重新确认触发锚点告警", "锚点不可达 `skills/scripts/missing.py:1`" in p.stderr,
          p.stderr.strip())
    check("A-06 重新确认不阻断", p.returncode == 0, f"rc={p.returncode}")


def case_silent_no_anchor(tmp):
    """A-07：纯命令形态证据（无锚点）的 prd.md 静默通过。"""
    root = make_root(tmp)
    prd = "## 5. 验收标准\n\n- AC-01 执行 python -m unittest discover 返回 0\n"
    tid = new_task(root, "anchors-silent", prd_text=prd)
    p = run(root, "approve", "prd")
    check("A-07 无锚点静默", p.returncode == 0 and "锚点不可达" not in p.stderr
          and "实际内容" not in p.stderr, p.stderr.strip())


def main():
    cases = [case_unreachable, case_all_reachable, case_echo_mismatch, case_data_file_hint,
             case_trigger_points, case_reconfirm, case_silent_no_anchor]
    with tempfile.TemporaryDirectory(prefix="selfcheck-anchors-") as tmp:
        for i, case in enumerate(cases):
            case(Path(tmp) / f"case{i}")
    if FAILURES:
        print(f"\n[FAIL] {len(FAILURES)} 项断言失败：{'、'.join(FAILURES)}")
        return 1
    print("\n全部断言通过（A-01～A-07）")
    return 0


if __name__ == "__main__":
    sys.exit(main())
