#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-evidence-export —— 单任务静态审计证据包：task.json + 三文档 → 单文件 JSON/Markdown。

来源：任务 2026-11-17-static-audit-evidence-package（平台化方案 N7 / 需求 FR-38）。
仅依赖 Python 标准库（ADR-0002）；只读扫描任务目录，除显式 --json-out / --md-out 外不写任何路径。

证据内容（字段定义见 design.md §2.4）：
  - 任务元信息与引擎能力：engine / capability_profile 原样搬运，缺字段保留 null，不推断。
  - 文档指纹：确认时指纹（artifacts.<name>.sha256）与导出时重算指纹并列，drift 三态。
  - 验收：verification 段全量搬运（含 checks 与 check_results、executor）；summary 按
    expect 文本中的退出码线索（exit=<n>）判定符合性——有线索按线索值判，纯文本型
    （无线索）与 verify 门禁口径一致只要求有结果记录（FR-29 校验语义）。
  - 状态流转：history 全量搬运；progress_notes 与 journal.md 不入包。

用法：
  python aof-evidence-export.py --task <任务id> [--root tasks]
                                [--json-out <文件>] [--md-out <文件>]
  两个输出参数均未指定时，JSON 打印到标准输出，Markdown 不产出。
退出码：0 正常；1 任务不存在或状态非 done；2 参数或路径不合法。
"""
import argparse
import json
import re
import sys
from datetime import datetime
from pathlib import Path

HERE = Path(__file__).resolve().parent
# task.py 是对外扩出哈希口径的唯一来源；同目录注入以兼容「源码层」与「安装态」两种位置
sys.path.insert(0, str(HERE))
from task import sha256_of_file  # noqa: E402
from aof_errors import AofError, AofUsageError  # noqa: E402

EVIDENCE_SCHEMA_VERSION = 1
GENERATOR_NAME = "aof-evidence-export"
ARTIFACT_NAMES = ("prd", "design", "implement")
FENCE_MARKERS = ("```", "~~~")
HEADING_RE = re.compile(r"^(#{1,6})[ 	]+(.+?)\s*$")
MISSING = "未记录"
# expect 文本中的期望退出码线索（子串搜索）。与门禁 aof_common.EXPECT_EXIT_RE
# （^exit=(-?\d+)$ 全串匹配）语义不同：门禁只在 expect 整体为退出码声明时判定放行；
# 本脚本从复合 expect（如「exit=1 且 count=0」）提取线索供审计判定，负向断言
# （实跑 exit=1 符合声明）不再被按 exit==0 硬判误计未通过。
EXPECT_EXIT_HINT_RE = re.compile(r"exit=(-?\d+)")


class ArgumentError(AofUsageError):
    """参数或路径不合法：退出码 2。"""


class TaskError(AofError):
    """任务不存在或状态不允许导出：退出码 1。"""


def parse_headings(text):
    """提取 Markdown ATX 标题文本，跳过围栏代码块内的行。

    围栏以去缩进后行首的 ``` 或 ~~~ 起止，同种标记闭合；围栏内的 # 不是标题。
    标题分隔按 CommonMark 允许一个以上空格（`##  标题` 亦为标题），仅排除 `#标题` 这种无分隔写法。
    """
    headings = []
    fence = None
    for raw in text.splitlines():
        line = raw.lstrip()
        if fence is not None:
            if line.startswith(fence):
                fence = None
            continue
        for marker in FENCE_MARKERS:
            if line.startswith(marker):
                fence = marker
                break
        if fence is not None:
            continue
        m = HEADING_RE.match(line)
        if m:
            headings.append(m.group(2).strip())
    return headings


def compute_drift(approved_sha256, current_sha256):
    """三态漂移：两值皆有且不等为 True，相等为 False，任一缺失为 None（未知）。"""
    if approved_sha256 is None or current_sha256 is None:
        return None
    return approved_sha256 != current_sha256


def locate_task(root, task_id):
    """定位任务目录：先活跃 tasks/<id>，再归档 tasks/archive/<月>/<id>。

    返回 (任务目录, 是否归档, 归档月)；均未命中返回 None。
    """
    active = root / task_id
    if (active / "task.json").is_file():
        return active, False, None
    archive = root / "archive"
    if archive.is_dir():
        for month_dir in sorted(p for p in archive.iterdir() if p.is_dir()):
            candidate = month_dir / task_id
            if (candidate / "task.json").is_file():
                return candidate, True, month_dir.name
    return None


def resolve_doc_path(task_dir, rel_path):
    """把 artifacts.path 解析为任务目录内文件；越出任务目录视为数据异常。"""
    if not rel_path:
        return None
    target = (task_dir / rel_path).resolve()
    if target != task_dir.resolve() and task_dir.resolve() not in target.parents:
        raise TaskError(f"文档路径越出任务目录：{rel_path}")
    return target


def build_artifacts(task_dir, data):
    """组装三份文档的指纹与标题清单；源缺该文档时字段为 null、headings 为空。"""
    artifacts = {}
    for name in ARTIFACT_NAMES:
        item = (data.get("artifacts") or {}).get(name) or {}
        rel_path = item.get("path")
        approved = item.get("sha256")
        doc_path = resolve_doc_path(task_dir, rel_path)
        current = sha256_of_file(doc_path) if doc_path is not None else None
        headings = []
        if doc_path is not None and doc_path.is_file():
            headings = parse_headings(doc_path.read_text(encoding="utf-8", errors="replace"))
        artifacts[name] = {
            "path": rel_path,
            "approved_at": item.get("approved_at"),
            "approved_by": item.get("approved_by"),
            "approved_sha256": approved,
            "current_sha256": current,
            "drift": compute_drift(approved, current),
            "headings": headings,
        }
    return artifacts


def build_verification(data):
    """搬运 verification 段；缺失时给出空结构，不猜测验收结论。"""
    v = data.get("verification") or {}
    checks = [{
        "id": c.get("id"),
        "desc": c.get("desc", ""),
        "command": c.get("command"),
        "expect": c.get("expect"),
        "required": bool(c.get("required", True)),
    } for c in (v.get("checks") or [])]
    results = [{
        "id": r.get("id"),
        "exit_code": r.get("exit_code"),
        "at": r.get("at"),
        "note": r.get("note", ""),
    } for r in (v.get("check_results") or [])]
    return {
        "status": v.get("status"),
        "by": v.get("by"),
        "at": v.get("at"),
        "executor": v.get("executor"),
        "checks_mode": v.get("checks_mode"),
        "checks_degrade_reason": v.get("checks_degrade_reason"),
        "submitted_session": v.get("submitted_session"),
        "notes": v.get("notes"),
        "checks": checks,
        "check_results": results,
        "manual_review": v.get("manual_review"),
    }


def build_capability_grading(data):
    """能力分级（N5）：平台静态分级 + 本次实际执行；任务无分级时返回 None，不推断。"""
    grading = data.get("capability_grading")
    if not isinstance(grading, dict) or not grading:
        return None
    v = data.get("verification") or {}
    snapshot = v.get("capability_snapshot") or {}
    return {
        "platform": data.get("engine"),
        "seams": dict(grading),
        "actual": {"executor": v.get("executor"),
                   "reviewed": bool(v.get("manual_review"))},
        "degraded": ({"seams": list(snapshot.get("degraded") or []),
                      "runtime": list(snapshot.get("runtime") or [])}
                     if snapshot else None),
    }


def expected_exit_code(expect: object) -> int | None:
    """从 expect 文本提取期望退出码线索：命中 exit=<n> 返回该值，否则返回 None。

    参数 expect 为 checks 声明的预期描述（自由文本，可能为 None）；复合表述如
    「exit=1 且 count=0」取首个 exit=<n> 线索；纯文本型（无线索）返回 None，
    由调用方按 verify 门禁口径只要求有结果记录（FR-29 校验语义）。
    """
    m = EXPECT_EXIT_HINT_RE.search(str(expect or ""))
    return int(m.group(1)) if m else None


def check_result_matches(check: dict, result: dict | None) -> bool:
    """单检查项结果符合性判定：无结果不符；有退出码线索按线索值判；文本型有记录即符合。

    check 为 verification.checks 条目，result 为 check_results 中对应条目（可能缺失）。
    文本型口径与 task.py 的 checks_coverage_gap 门禁一致，证据包不发明独立口径；
    退出码线索判定严于门禁（门禁对复合 expect 不判退出码），属审计呈现职责——
    如实反映实跑退出码与声明线索的一致性。
    """
    if result is None:
        return False
    expected = expected_exit_code(check.get("expect"))
    return expected is None or result.get("exit_code") == expected


def build_summary(verification, history, artifacts):
    """计数口径：逐检查项按 expect 线索判定符合性（期望退出码不符即未通过；文本型有记录即符合）。

    checks_passed/checks_failed 按 checks 声明逐项计（passed+failed=checks_total），
    孤儿结果（有结果无声明）不计入；required_failed 为必需项中不符合的条数。
    """
    results = {r["id"]: r for r in verification["check_results"]}
    checks = verification["checks"]
    passed = sum(1 for c in checks if check_result_matches(c, results.get(c["id"])))
    failed = len(checks) - passed
    required_failed = sum(1 for c in checks
                          if c["required"] and not check_result_matches(c, results.get(c["id"])))
    return {
        "checks_total": len(verification["checks"]),
        "checks_passed": passed,
        "checks_failed": failed,
        "required_failed": required_failed,
        "history_events": len(history),
        "drift_docs": sum(1 for a in artifacts.values() if a["drift"] is True),
    }


def build_evidence(task_dir, data, archived, archive_month, generated_at, generator_version):
    """组装证据字典；顶层键集固定为八键，不随任务差异增删。"""
    artifacts = build_artifacts(task_dir, data)
    verification = build_verification(data)
    history = [{
        "at": h.get("at"),
        "from": h.get("from"),
        "to": h.get("to"),
        "actor": h.get("actor"),
        "note": h.get("note", ""),
    } for h in (data.get("history") or [])]
    task = {
        "id": data.get("id"),
        "title": data.get("title"),
        "slug": data.get("slug"),
        "status": data.get("status"),
        "created_at": data.get("created_at"),
        "updated_at": data.get("updated_at"),
        "owner": data.get("owner"),
        "branch": data.get("branch"),
        "engine": data.get("engine"),
        "capability_profile": data.get("capability_profile"),
        # 能力分级（N5）：存量任务无分级时为 null，不推断
        "capability_grading": build_capability_grading(data),
        "archived": archived,
        "archive_month": archive_month,
    }
    return {
        "schema_version": EVIDENCE_SCHEMA_VERSION,
        "generated_at": generated_at,
        "generator": {"name": GENERATOR_NAME, "version": generator_version},
        "task": task,
        "artifacts": artifacts,
        "verification": verification,
        "history": history,
        "summary": build_summary(verification, history, artifacts),
    }


def escape_cell(value):
    """表格单元格转义：HTML 实体 + 竖线转义，换行与连续空白折叠为单空格。"""
    if value is None:
        return "—"
    s = str(value)
    s = s.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")
    s = s.replace("|", "\\|")
    return re.sub(r"\s+", " ", s).strip()


def _value(value, missing="—"):
    """单元格取值：None 统一以占位文本呈现，json 中的 null 语义由文本标注承接。"""
    return escape_cell(value if value is not None else missing)


def _code(value):
    """行内代码：内容含反引号时改用双反引号包裹，避免切断代码段。"""
    text = escape_cell(value)
    fence = "``" if "`" in text else "`"
    return f"{fence}{text}{fence}"


def render_markdown(evidence):
    """渲染六章 Markdown 证据包；全部数值取自同一证据字典，不二次计算。"""
    t = evidence["task"]
    a = evidence["artifacts"]
    v = evidence["verification"]
    s = evidence["summary"]
    lines = [
        f"# 任务证据包：{escape_cell(t['title'])}",
        "",
        f"> 任务 `{escape_cell(t['id'])}` ｜ 生成时间 {escape_cell(evidence['generated_at'])}"
        f" ｜ 生成器 {escape_cell(evidence['generator']['name'])} "
        f"{_value(evidence['generator']['version'])}"
        f" ｜ 证据包 schema v{evidence['schema_version']}",
        "",
        "## 1. 概要",
        "",
        "| 项 | 值 |",
        "| --- | --- |",
        f"| 任务 id | {escape_cell(t['id'])} |",
        f"| 状态 | {escape_cell(t['status'])} |",
        f"| 归档月 | {_value(t['archive_month'])} |",
        f"| 引擎 | {_value(t['engine'], MISSING)} |",
        f"| 验收结论 | {_value(v['status'], MISSING)} |",
        f"| 确定性检查 | 共 {s['checks_total']} 项，通过 {s['checks_passed']}，未通过 {s['checks_failed']} |",
        f"| 状态流转事件 | {s['history_events']} |",
        f"| 确认后被修订的文档 | {s['drift_docs']} |",
        "",
        "## 2. 任务与引擎",
        "",
        "| 项 | 值 |",
        "| --- | --- |",
        f"| 标题 | {escape_cell(t['title'])} |",
        f"| slug | {escape_cell(t['slug'])} |",
        f"| owner | {_value(t['owner'])} |",
        f"| branch | {_value(t['branch'])} |",
        f"| 创建时间 | {_value(t['created_at'])} |",
        f"| 最近更新 | {_value(t['updated_at'])} |",
        f"| 引擎 | {_value(t['engine'], MISSING)} |",
    ]
    profile = t["capability_profile"] or {}
    for key, label in (("context_injection", "能力·上下文注入"),
                       ("verification", "能力·独立验收"),
                       ("command_surface", "能力·命令面")):
        lines.append(f"| {label} | {_value(profile.get(key), MISSING)} |")
    grading = t["capability_grading"]
    if grading:
        seams_text = " ".join(f"{k}={v}" for k, v in grading["seams"].items())
        actual = grading["actual"]
        degraded = grading["degraded"] or {}
        degraded_text = "、".join((degraded.get("seams") or []) + (degraded.get("runtime") or [])) or "无"
        lines.append(f"| 能力分级 | {escape_cell(seams_text)} |")
        lines.append(f"| 实际执行 | 验收={_value(actual['executor'])}，"
                     f"已人工复核={'是' if actual['reviewed'] else '否'} |")
        lines.append(f"| 本次降级项 | {escape_cell(degraded_text)} |")
    else:
        lines.append(f"| 能力分级 | {_value(None, '未记录（存量任务）')} |")
    lines += ["", "## 3. 文档指纹", "",
              "| 文档 | 路径 | 确认时间 | 确认人 | 确认时指纹 | 当前指纹 | 漂移 | 章节数 |",
              "| --- | --- | --- | --- | --- | --- | --- | --- |"]
    for name in ARTIFACT_NAMES:
        item = a[name]
        drift = {True: "是", False: "否", None: "无法判定"}[item["drift"]]
        lines.append(
            f"| {name} | {_value(item['path'])} | {_value(item['approved_at'], MISSING)}"
            f" | {_value(item['approved_by'], MISSING)}"
            f" | {_value(item['approved_sha256'], MISSING)} | {_value(item['current_sha256'])}"
            f" | {drift} | {len(item['headings'])} |")
    lines.append("")
    for name in ARTIFACT_NAMES:
        lines.append(f"**{name}.md 章节清单**")
        lines.append("")
        if a[name]["headings"]:
            lines += [f"- {escape_cell(h)}" for h in a[name]["headings"]]
        else:
            lines.append("- （无）")
        lines.append("")
    lines += ["## 4. 验收", "", "| 项 | 值 |", "| --- | --- |",
              f"| 结论 | {_value(v['status'], MISSING)} |",
              f"| 验收人 | {_value(v['by'], MISSING)} |",
              f"| 验收时间 | {_value(v['at'], MISSING)} |",
              f"| 验收执行器 | {_value(v['executor'], MISSING)} |",
              f"| 检查模式 | {_value(v['checks_mode'], MISSING)} |",
              f"| 降级原因 | {_value(v['checks_degrade_reason'])} |",
              f"| 送检会话 | {_value(v['submitted_session'])} |",
              f"| 人工复核人 | {_value((v.get('manual_review') or {}).get('reviewed_by'))} |",
              f"| 人工复核时间 | {_value((v.get('manual_review') or {}).get('confirmed_at'))} |",
              f"| 人工复核条目数 | {_value(len(v['manual_review']['items']) if v.get('manual_review') else None)} |",
              f"| 备注 | {_value(v['notes'])} |",
              "", "## 5. 确定性检查", "",
              "| 检查项 | 命令 | 预期 | 强制 | 结果 | 退出码 | 执行时间 | 备注 |",
              "| --- | --- | --- | --- | --- | --- | --- | --- |"]
    results = {r["id"]: r for r in v["check_results"]}
    for c in v["checks"]:
        r = results.get(c["id"])
        outcome = "无结果" if r is None else ("符合" if check_result_matches(c, r) else "不符")
        lines.append(
            f"| {_value(c['id'])} | {_code(c['command'])} | {_value(c['expect'])}"
            f" | {'是' if c['required'] else '否'} | {outcome}"
            f" | {_value(None if r is None else r.get('exit_code'))}"
            f" | {_value(None if r is None else r.get('at'))}"
            f" | {_value(None if r is None else r.get('note'))} |")
    if not v["checks"]:
        lines.append("| （无声明） | — | — | — | — | — | — | — |")
    lines += ["", "## 6. 状态流转", "",
              "| 时间 | 从 | 到 | 操作者 | 备注 |",
              "| --- | --- | --- | --- | --- |"]
    for h in evidence["history"]:
        lines.append(f"| {_value(h['at'])} | {_value(h['from'])} | {_value(h['to'])}"
                     f" | {_value(h['actor'])} | {_value(h['note'])} |")
    if not evidence["history"]:
        lines.append("| — | — | — | — | （无） |")
    return "\n".join(lines) + "\n"


def detect_generator_version(here):
    """探测 aof 版本：安装态 .aof/version.json → 源码层 skills/VERSION → 仓库根 VERSION。

    任一不可读返回 None，不阻断导出。
    """
    candidates = ((here.parent / "version.json", "aofVersion"),
                  (here.parent / "VERSION", None),
                  (here.parent.parent / "VERSION", None))
    for path, key in candidates:
        if not path.is_file():
            continue
        try:
            if key is None:
                text = path.read_text(encoding="utf-8").strip()
                return text or None
            data = json.loads(path.read_text(encoding="utf-8"))
            value = data.get(key)
            return value if isinstance(value, str) and value.strip() else None
        except (OSError, ValueError):
            continue
    return None


def check_output_path(path_text):
    """校验输出路径：父目录须已存在且可写，目标不得是目录。"""
    path = Path(path_text)
    if path.is_dir():
        raise ArgumentError(f"输出路径是目录，需要文件路径：{path_text}")
    if not path.parent.is_dir():
        raise ArgumentError(f"输出目录不存在：{path.parent}")
    return path


def looks_like_task_root(root):
    """判定目录是否为任务根：目录名为 tasks、含 archive/、或含带 task.json 的子目录。

    `--root` 允许直接指向仓根（自动落一层 tasks/）；指向既非任务根又不含 tasks/ 的目录属参数错误，
    须在入口以退出码 2 拒绝，不得落到「任务不存在」（退出码 1）兜底。
    """
    if root.name == "tasks" or (root / "archive").is_dir():
        return True
    try:
        return any((d / "task.json").exists() for d in root.iterdir() if d.is_dir())
    except OSError:
        return False


def export(root, task_id, generated_at, generator_version):
    """导出单任务证据；非 done 任务与不存在的任务抛 TaskError。"""
    if not root.is_dir():
        raise ArgumentError(f"任务根目录不存在：{root}")
    if (root / "tasks").is_dir():
        # 传入仓根时落一层 tasks/；直接传任务根（默认 tasks）不走此分支
        root = root / "tasks"
    elif not looks_like_task_root(root):
        raise ArgumentError(f"任务根目录下缺少 tasks/：{root}")
    located = locate_task(root, task_id)
    if located is None:
        raise TaskError(f"任务不存在：{task_id}（根目录 {root}）")
    task_dir, archived, month = located
    try:
        data = json.loads((task_dir / "task.json").read_text(encoding="utf-8"))
    except (OSError, ValueError) as exc:
        raise TaskError(f"task.json 不可读或不是合法 JSON：{exc}") from exc
    if data.get("status") != "done":
        raise TaskError(
            f"任务状态为 {data.get('status')}，证据包只导出 done 任务（交付举证语义）")
    return build_evidence(task_dir, data, archived, month, generated_at, generator_version)


def main(argv=None):
    parser = argparse.ArgumentParser(
        prog="aof-evidence-export.py",
        description="导出单任务静态审计证据包（JSON / Markdown，零外链、零外部服务）")
    parser.add_argument("--task", required=True, help="任务 id（目录名）")
    parser.add_argument("--root", default="tasks", help="任务根目录（默认 tasks）")
    parser.add_argument("--json-out", default=None, help="JSON 证据包输出路径")
    parser.add_argument("--md-out", default=None, help="Markdown 证据包输出路径")
    args = parser.parse_args(argv)

    try:
        root = Path(args.root)
        targets = {}
        if args.json_out:
            targets["json"] = check_output_path(args.json_out)
        if args.md_out:
            targets["md"] = check_output_path(args.md_out)
        evidence = export(root, args.task,
                          datetime.now().astimezone().isoformat(timespec="seconds"),
                          detect_generator_version(HERE))
    except ArgumentError as exc:
        print(f"错误: {exc}", file=sys.stderr)
        return 2
    except TaskError as exc:
        print(f"错误: {exc}", file=sys.stderr)
        return 1

    json_text = json.dumps(evidence, ensure_ascii=False, indent=2) + "\n"
    if "json" in targets:
        targets["json"].write_text(json_text, encoding="utf-8")
    else:
        sys.stdout.write(json_text)
    if "md" in targets:
        targets["md"].write_text(render_markdown(evidence), encoding="utf-8")
    return 0


if __name__ == "__main__":
    sys.exit(main())
