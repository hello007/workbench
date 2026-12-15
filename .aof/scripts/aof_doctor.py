#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 只读健康诊断入口（L-02）。

诊断工具，非门禁：不进入 `compliance-check.py` 的 13 项、不进入 `checks`、送检与验收
流程，不接 hook 与 CI。本命令只读——不修改任何文件、不创建目录、不写 `__pycache__`。

用法：`python aof_doctor.py [仓库根] [--json]`（根目录默认 `.`）。

七项检查（id 固定）：

- `config`：`.aof/config.yml` 是否存在且可解析；
- `task-files`：`tasks/**/task.json` 是否可解析、为对象、含 `id`/`status`/`rev`/`schema_version`
  且 `status` 合法；
- `backups`：任务目录下 `task.json.bak` 是否可作为恢复来源；
- `sessions`：`.aof/sessions/*.json` 是否指向存在的任务；
- `versions`：`skills/VERSION`、`.aof/version.json` 与 `install.py` 兼容基线是否一致
  （无 `skills/` 的目标仓库跳过）；
- `log-dir`：`.aof/logs`（或 `.aof`）是否可写，判定过程不写探针文件；
- `mirror`：源码层 `skills/` 与产物层 `.aof/`、`.claude/` 是否逐字节一致（无 `skills/` 跳过）。

退出码：0 无 error 级问题；1 存在 error 级问题；2 入口参数/路径错误。非零退出不产生文件。
error 级仅限会阻断运行时使用的两项（`config`、`task-files`），其余为 warn。

顶层只依赖随装模块；`install.py` 与 `aof_platform.py` 在检查函数内部延迟加载，
目标仓库（无 `skills/`）自然落入 skip。仅使用 Python 标准库（ADR-0002）。
"""
from __future__ import annotations

import sys

# 零落盘：必须在导入同目录模块之前设置，避免写出 __pycache__
sys.dont_write_bytecode = True

import argparse
import hashlib
import importlib.util
import json
import os
from pathlib import Path

os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

import aof_common
import aof_config_yaml
import aof_contract
import aof_rules

CHECK_IDS = ("config", "task-files", "backups", "sessions", "versions", "log-dir", "mirror")
CHECK_NAMES = {
    "config": "配置语法",
    "task-files": "任务文件完整性",
    "backups": "备份可恢复性",
    "sessions": "会话绑定孤儿",
    "versions": "版本一致性",
    "log-dir": "日志目录可写",
    "mirror": "镜像层字节一致",
}
LEVEL_LABELS = {"ok": "通过", "warn": "警告", "error": "错误", "skip": "跳过"}

# task.json 的最小必要字段；status 另按 aof_rules.STATUSES 判定。
# rev 自 schema_version 2 起才存在（v1 旧任务无此字段），单独按版本判定。
TASK_REQUIRED_FIELDS = ("id", "status", "schema_version")
REV_MIN_SCHEMA = 2
LOG_DIR_NAME = "logs"  # 与 aof_log.LOG_DIR_PARTS 同值，避免为此引入日志模块
# 镜像四类：(类别, 产物根相对路径)；清单在检查时动态取自安装器
MIRROR_ROOTS = {
    "scripts": (aof_common.AOF_DIR, aof_common.SCRIPTS_DIR),
    "templates": (aof_common.AOF_DIR, aof_common.TEMPLATES_DIR),
    "skills": (".claude", "skills"),
    "agents": (".claude", "agents"),
}
_CHUNK = 1024 * 1024


def result(check_id, level, message, details=None):
    """构造一条检查结果。"""
    return {
        "id": check_id,
        "name": CHECK_NAMES[check_id],
        "level": level,
        "message": message,
        "details": list(details or []),
    }


def _digest(path):
    """文件 sha256 摘要，与安装清单口径一致（分块读取）。"""
    hasher = hashlib.sha256()
    with open(path, "rb") as stream:
        for chunk in iter(lambda: stream.read(_CHUNK), b""):
            hasher.update(chunk)
    return hasher.hexdigest()


def _load_source_module(root, filename):
    """延迟加载源码仓脚本模块，返回 `(module, reason)`。

    `module` 为 None 时 `reason` 说明不可用原因，供调用方转 skip/warn 消息。
    目标仓库没有 `skills/`，相关检查自然落入 skip。本工具零落盘、不写 `.aof/logs`，
    加载失败原因作为诊断消息输出给用户，属「等价留痕」，不静默吞掉异常。
    加载期间临时把脚本目录加入 `sys.path`，以解析模块自身的同目录导入。
    """
    path = root / "skills" / "scripts" / filename
    if not path.is_file():
        return None, f"未找到 skills/scripts/{filename}"
    scripts_dir = str(path.parent)
    sys.path.insert(0, scripts_dir)
    try:
        spec = importlib.util.spec_from_file_location(f"_aof_doctor_{path.stem}", path)
        if spec is None or spec.loader is None:
            return None, "无法创建模块加载规格"
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        return module, None
    except Exception as exc:  # 只影响对应检查，原因随诊断消息返回，不静默
        return None, f"{type(exc).__name__}: {exc}"
    finally:
        try:
            sys.path.remove(scripts_dir)
        except ValueError:
            pass


def _iter_task_files(root):
    tasks_dir = root / aof_common.TASKS_DIR
    if not tasks_dir.is_dir():
        return []
    return sorted(tasks_dir.rglob("task.json"))


def _read_json_object(path):
    """读取 JSON 并返回对象；失败返回 (None, 原因)。"""
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeDecodeError, json.JSONDecodeError) as exc:
        return None, f"无法解析（{exc}）"
    if not isinstance(data, dict):
        return None, "顶层不是对象"
    return data, None


# region: checks — 七项诊断


def check_config(root):
    aof_dir = root / aof_common.AOF_DIR
    path = aof_dir / aof_config_yaml.CONFIG_FILENAME
    if not path.exists():
        legacy = aof_dir / aof_config_yaml.LEGACY_CONFIG_FILENAME
        if legacy.exists():
            path = legacy
        else:
            return result("config", "error", f"未找到 {aof_common.AOF_DIR}/"
                          f"{aof_config_yaml.CONFIG_FILENAME}，疑似未安装或安装损坏")
    try:
        aof_config_yaml.load(path)
    except (aof_config_yaml.YamlError, OSError) as exc:
        return result("config", "error", f"配置无法解析：{exc}")
    return result("config", "ok", f"{path.relative_to(root).as_posix()} 解析通过")


def check_task_files(root):
    if not (root / aof_common.TASKS_DIR).is_dir():
        return result("task-files", "warn", f"缺少 {aof_common.TASKS_DIR}/ 目录")
    paths = _iter_task_files(root)
    problems = []
    for path in paths:
        rel = path.relative_to(root).as_posix()
        data, reason = _read_json_object(path)
        if data is None:
            problems.append(f"{rel}: {reason}")
            continue
        missing = [name for name in TASK_REQUIRED_FIELDS if name not in data]
        schema_version = data.get("schema_version")
        if not isinstance(schema_version, int):
            problems.append(f"{rel}: schema_version 非整数 {schema_version!r}")
            continue
        if schema_version >= REV_MIN_SCHEMA and "rev" not in data:
            missing.append("rev")
        if missing:
            problems.append(f"{rel}: 缺字段 {missing}")
            continue
        if data.get("status") not in aof_rules.STATUSES:
            problems.append(f"{rel}: 非法状态 {data.get('status')!r}")
    if problems:
        return result("task-files", "error", f"{len(problems)} 个 task.json 存在问题", problems)
    return result("task-files", "ok", f"检查 {len(paths)} 个 task.json，全部可解析")


def check_backups(root):
    tasks_dir = root / aof_common.TASKS_DIR
    if not tasks_dir.is_dir():
        return result("backups", "ok", "无 tasks/ 目录，无需检查备份")
    backups = sorted(tasks_dir.rglob("task.json.bak"))
    if not backups:
        return result("backups", "ok", "无 task.json.bak")
    problems = []
    for path in backups:
        rel = path.relative_to(root).as_posix()
        data, reason = _read_json_object(path)
        if data is None:
            problems.append(f"{rel}: {reason}")
            continue
        if "id" not in data:
            problems.append(f"{rel}: 缺 id 字段")
    if problems:
        return result("backups", "warn", f"{len(problems)} 个备份不可作为恢复来源", problems)
    return result("backups", "ok", f"检查 {len(backups)} 个 task.json.bak，均可恢复")


def check_sessions(root):
    sessions_dir = root / aof_common.AOF_DIR / aof_common.SESSIONS_DIR
    if not sessions_dir.is_dir():
        return result("sessions", "skip", "无会话绑定目录")
    bindings = sorted(sessions_dir.glob("*.json"))
    if not bindings:
        return result("sessions", "ok", "无会话绑定")
    problems = []
    for path in bindings:
        data, reason = _read_json_object(path)
        if data is None:
            problems.append(f"{path.name}: {reason}")
            continue
        task_id = data.get("task_id")
        if not isinstance(task_id, str) or not task_id:
            continue
        if not (root / aof_common.TASKS_DIR / task_id / "task.json").exists():
            problems.append(f"{path.name}: 绑定任务 {task_id} 不存在")
    if problems:
        return result("sessions", "warn", f"{len(problems)} 个会话绑定失效", problems)
    return result("sessions", "ok", f"检查 {len(bindings)} 个会话绑定，均有效")


def check_versions(root):
    source_version = root / "skills" / "VERSION"
    if not source_version.is_file():
        return result("versions", "skip", "无 skills/ 源码层，跳过版本比对")
    problems = []
    try:
        expected = source_version.read_text(encoding="utf-8").strip()
    except OSError as exc:
        return result("versions", "warn", f"无法读取 skills/VERSION：{exc}")
    installed_path = root / aof_common.AOF_DIR / "version.json"
    installed, reason = _read_json_object(installed_path)
    if installed is None:
        problems.append(f"{installed_path.relative_to(root).as_posix()}: {reason}")
    else:
        actual = installed.get("aofVersion")
        if actual != expected:
            problems.append(f"版本不一致：skills/VERSION={expected}，"
                            f"version.json={actual!r}")
        install_module, load_error = _load_source_module(root, "install.py")
        if install_module is None:
            problems.append(f"无法加载 install.py（{load_error}），跳过 schemaVersions 比对")
        else:
            compat = (installed.get("compat") or {}).get("schemaVersions")
            try:
                wanted = sorted(install_module.SUPPORTED_SCHEMA_VERSIONS)
                actual_versions = sorted(compat) if isinstance(compat, list) else None
            except TypeError:
                actual_versions = None
                wanted = None
            if actual_versions != wanted:
                problems.append(f"兼容范围不一致：install.py={wanted}，"
                                f"version.json={compat!r}")
    if problems:
        return result("versions", "warn", "存在版本不一致项", problems)
    return result("versions", "ok", f"版本 {expected} 一致")


def check_log_dir(root):
    aof_dir = root / aof_common.AOF_DIR
    if not aof_dir.is_dir():
        return result("log-dir", "skip", f"{aof_common.AOF_DIR}/ 缺失，跳过可写判定")
    logs_dir = aof_dir / LOG_DIR_NAME  # 不存在时判定其父目录
    target = logs_dir if logs_dir.exists() else aof_dir
    if os.access(target, os.W_OK):
        return result("log-dir", "ok", f"{target.relative_to(root).as_posix()} 可写")
    return result("log-dir", "warn",
                  f"{target.relative_to(root).as_posix()} 不可写或无法确认"
                  "（目录可写判定在部分平台不可靠）")


def check_mirror(root):
    source = root / "skills"
    if not source.is_dir():
        return result("mirror", "skip", "无 skills/ 源码层，跳过镜像比对")
    install_module, load_error = _load_source_module(root, "install.py")
    if install_module is None:
        return result("mirror", "skip", f"无法加载 install.py（{load_error}），跳过镜像比对")
    platform_module, platform_error = _load_source_module(root, "aof_platform.py")

    artifact_roots = {}
    for category, parts in MIRROR_ROOTS.items():
        path = root.joinpath(*parts)
        if path.is_dir():
            artifact_roots[category] = path
    if not artifact_roots:
        return result("mirror", "skip", "产物层未安装，跳过镜像比对")

    pairs = []
    for name in ("task.py",) + tuple(install_module.SCRIPTS_TO_INSTALL):
        pairs.append(("scripts", source / "scripts" / name,
                      artifact_roots["scripts"] / name))
    templates_src = source / "templates"
    if templates_src.is_dir() and "templates" in artifact_roots:
        for src in sorted(templates_src.glob("*.md")):
            pairs.append(("templates", src, artifact_roots["templates"] / src.name))
    if platform_module is not None:
        skills_root = artifact_roots.get("skills")
        if skills_root is not None:
            for skill in platform_module._SKILLS:
                for src in sorted((source / skill).glob("*.md")):
                    pairs.append(("skills", src, skills_root / skill / src.name))
        agents_root = artifact_roots.get("agents")
        if agents_root is not None:
            for agent in platform_module.PLATFORMS["claude_code"]["agents"]:
                pairs.append(("agents", source / "agents" / agent, agents_root / agent))

    problems = []
    checked = 0
    for category, src, dst in pairs:
        if category not in artifact_roots:
            continue
        checked += 1
        try:
            rel_dst = dst.relative_to(root).as_posix()
        except ValueError:
            rel_dst = str(dst)
        if not src.exists():
            problems.append(f"{src.relative_to(root).as_posix()}: 源码缺失（安装清单指向不存在的文件）")
        elif not dst.exists():
            problems.append(f"{rel_dst}: 产物缺失（请执行 python skills/scripts/install.py --upgrade）")
        else:
            try:
                same = _digest(src) == _digest(dst)
            except OSError as exc:
                problems.append(f"{rel_dst}: 无法读取（{exc}）")
                continue
            if not same:
                problems.append(f"{rel_dst}: 与源码不一致"
                                "（请执行 python skills/scripts/install.py --upgrade）")
    if platform_module is None:
        problems.append(f"无法加载 aof_platform.py（{platform_error}），技能与 agent 映射未比对")
    if problems:
        return result("mirror", "warn", f"{len(problems)} 处镜像问题", problems)
    return result("mirror", "ok", f"比对 {checked} 个文件，字节一致")


# endregion


def run_checks(root):
    """依次执行七项检查，返回结果列表（顺序固定）。"""
    root = Path(root)
    checks = [
        check_config(root),
        check_task_files(root),
        check_backups(root),
        check_sessions(root),
        check_versions(root),
        check_log_dir(root),
        check_mirror(root),
    ]
    return checks


def summarize(checks):
    summary = {"ok": 0, "warn": 0, "error": 0, "skip": 0}
    for item in checks:
        level = item.get("level")
        if level in summary:
            summary[level] += 1
    return summary


def render_text(checks, summary, root):
    lines = [f"aof doctor  根：{root}"]
    for item in checks:
        label = LEVEL_LABELS.get(item["level"], item["level"])
        lines.append(f"[{label}] {item['id']:<12} {item['message']}")
        for detail in item.get("details", []):
            lines.append(f"         - {detail}")
    lines.append(f"诊断汇总：error {summary['error']}，warn {summary['warn']}，"
                 f"ok {summary['ok']}，skip {summary['skip']}")
    return "\n".join(lines)


def build_payload(checks, summary, root):
    if summary["error"]:
        return aof_contract.envelope(
            "failed", code="E_DOCTOR_ISSUES",
            message=f"发现 {summary['error']} 项 error 级问题",
            data={"root": str(root), "checks": checks, "summary": summary},
            next_action="按输出逐项修复")
    return aof_contract.envelope(
        "ok", data={"root": str(root), "checks": checks, "summary": summary})


def main(argv=None):
    for stream in (sys.stdout, sys.stderr):
        if hasattr(stream, "reconfigure"):
            stream.reconfigure(encoding="utf-8")
    parser = argparse.ArgumentParser(
        prog="aof_doctor.py",
        description="aof 只读健康诊断（诊断工具，非门禁；不修改任何文件）")
    parser.add_argument("root", nargs="?", default=".",
                        help="仓库根目录（默认当前目录）")
    parser.add_argument("--json", action="store_true", help="输出 A-01 信封 JSON")
    args = parser.parse_args(argv)

    root = Path(args.root)
    if not root.exists() or not root.is_dir():
        print(f"错误: 仓库根不存在或不是目录：{root}", file=sys.stderr)
        return 2

    checks = run_checks(root)
    summary = summarize(checks)
    if args.json:
        aof_contract.emit(build_payload(checks, summary, root))
    else:
        print(render_text(checks, summary, root))
    return 1 if summary["error"] else 0


if __name__ == "__main__":
    sys.exit(main())
