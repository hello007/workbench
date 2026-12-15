#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
SessionStart Hook - 注入 temp-memory 审核到期提醒

调用 docs/agent-resources/tools/scripts/absf-harness/temp-memory-check.py --summary
读取 TEMP-MEM-*.md 的 frontmatter，若存在超期未审核的临时记忆文件，
就在 SessionStart 上下文中注入 <temp-memory-alerts> 块。

Best-effort：脚本缺失、解析失败、无到期项时均不注入任何内容，不阻塞会话启动。
"""
from __future__ import annotations

import warnings
warnings.filterwarnings("ignore")

import json
import os
import re
import subprocess
import sys
from io import StringIO
from pathlib import Path


# Force UTF-8 on stdin/stdout/stderr on Windows.
if sys.platform.startswith("win"):
    import io as _io
    for _stream_name in ("stdin", "stdout", "stderr"):
        _stream = getattr(sys, _stream_name, None)
        if _stream is None:
            continue
        if hasattr(_stream, "reconfigure"):
            try:
                _stream.reconfigure(encoding="utf-8", errors="replace")  # type: ignore[union-attr]
            except Exception:
                pass
        elif hasattr(_stream, "detach"):
            try:
                setattr(sys, _stream_name, _io.TextIOWrapper(_stream.detach(), encoding="utf-8", errors="replace"))
            except Exception:
                pass


def _normalize_windows_shell_path(path_str: str) -> str:
    """把 Git Bash / MSYS2 / Cygwin 风格的 Unix 路径转成 Windows 真实路径。"""
    if not isinstance(path_str, str) or not path_str:
        return path_str
    if not sys.platform.startswith("win"):
        return path_str

    p = path_str.strip()
    if re.match(r"^[A-Za-z]:[\/]", p):
        return p

    m = re.match(r"^/([A-Za-z])/(.*)", p)
    if m:
        drive, rest = m.group(1).upper(), m.group(2)
        rest = rest.replace('/', '\\')
        return f"{drive}:\\{rest}"

    m = re.match(r"^/cygdrive/([A-Za-z])/(.*)", p)
    if m:
        drive, rest = m.group(1).upper(), m.group(2)
        rest = rest.replace('/', '\\')
        return f"{drive}:\\{rest}"

    m = re.match(r"^/mnt/([A-Za-z])/(.*)", p)
    if m:
        drive, rest = m.group(1).upper(), m.group(2)
        rest = rest.replace('/', '\\')
        return f"{drive}:\\{rest}"

    return path_str


def _detect_platform(input_data: dict) -> str | None:
    env_map = {
        "ZCODE_PROJECT_DIR": "zcode",
        "CURSOR_PROJECT_DIR": "cursor",
        "CODEBUDDY_PROJECT_DIR": "codebuddy",
        "FACTORY_PROJECT_DIR": "droid",
        "GEMINI_PROJECT_DIR": "gemini",
        "QODER_PROJECT_DIR": "qoder",
        "KIRO_PROJECT_DIR": "kiro",
        "COPILOT_PROJECT_DIR": "copilot",
        "TRAE_PROJECT_DIR": "trae",
        "CLAUDE_PROJECT_DIR": "claude",
    }
    for env_name, platform in env_map.items():
        if os.environ.get(env_name):
            return platform
    script_parts = set(Path(sys.argv[0]).parts)
    if ".claude" in script_parts:
        return "claude"
    if ".cursor" in script_parts:
        return "cursor"
    if ".gemini" in script_parts:
        return "gemini"
    if ".qoder" in script_parts:
        return "qoder"
    if ".codebuddy" in script_parts:
        return "codebuddy"
    if ".factory" in script_parts:
        return "droid"
    if ".kiro" in script_parts:
        return "kiro"
    if ".trae" in script_parts:
        return "trae"
    if ".zcode" in script_parts:
        return "zcode"
    return None


def should_skip_injection() -> bool:
    if os.environ.get("TRELLIS_HOOKS") == "0":
        return True
    if os.environ.get("TRELLIS_DISABLE_HOOKS") == "1":
        return True
    non_interactive_vars = [
        "CLAUDE_NON_INTERACTIVE",
        "QODER_NON_INTERACTIVE",
        "CODEBUDDY_NON_INTERACTIVE",
        "FACTORY_NON_INTERACTIVE",
        "CURSOR_NON_INTERACTIVE",
        "GEMINI_NON_INTERACTIVE",
        "KIRO_NON_INTERACTIVE",
        "COPILOT_NON_INTERACTIVE",
        "TRAE_NON_INTERACTIVE",
        "ZCODE_NON_INTERACTIVE",
    ]
    return any(os.environ.get(var) == "1" for var in non_interactive_vars)


def _resolve_project_dir(hook_input: dict) -> Path:
    project_dir_env_vars = [
        "CLAUDE_PROJECT_DIR",
        "QODER_PROJECT_DIR",
        "CODEBUDDY_PROJECT_DIR",
        "FACTORY_PROJECT_DIR",
        "CURSOR_PROJECT_DIR",
        "GEMINI_PROJECT_DIR",
        "KIRO_PROJECT_DIR",
        "COPILOT_PROJECT_DIR",
        "TRAE_PROJECT_DIR",
        "ZCODE_PROJECT_DIR",
    ]
    for var in project_dir_env_vars:
        val = os.environ.get(var)
        if val:
            return Path(_normalize_windows_shell_path(val)).resolve()
    return Path(_normalize_windows_shell_path(hook_input.get("cwd", "."))).resolve()


def _run_temp_memory_check(repo_root: Path) -> str:
    """调用 temp-memory-check.py --summary，返回提醒文本；无到期或出错返回空串。"""
    script_path = (
        repo_root / "docs" / "agent-resources" / "tools" / "scripts"
        / "harness" / "temp-memory-check.py"
    )
    if not script_path.is_file():
        script_path = (
            repo_root / "docs" / "agent-resources" / "tools" / "scripts"
            / "absf-harness" / "temp-memory-check.py"
        )
    if not script_path.is_file():
        return ""

    try:
        env = os.environ.copy()
        env["PYTHONIOENCODING"] = "utf-8"
        result = subprocess.run(
            [sys.executable, "-W", "ignore", str(script_path), "--summary"],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=5,
            cwd=str(repo_root),
            env=env,
        )
    except (subprocess.TimeoutExpired, FileNotFoundError, PermissionError):
        return ""

    if result.returncode != 0:
        return ""
    return result.stdout.strip()


def _build_context(summary: str) -> str:
    buf = StringIO()
    buf.write("<temp-memory-alerts>\n")
    buf.write(summary)
    buf.write("\n</temp-memory-alerts>\n")
    return buf.getvalue()


def main():
    if should_skip_injection():
        sys.exit(0)

    try:
        hook_input = json.loads(sys.stdin.read())
        if not isinstance(hook_input, dict):
            hook_input = {}
    except (json.JSONDecodeError, ValueError):
        hook_input = {}

    repo_root = _resolve_project_dir(hook_input)
    summary = _run_temp_memory_check(repo_root)

    if not summary:
        # 无到期提醒 → 不注入额外上下文，输出空结果
        context_text = ""
    else:
        context_text = _build_context(summary)

    platform = _detect_platform(hook_input)

    if platform == "kiro":
        print(context_text, flush=True)
        return

    result: dict[str, object] = {
        "hookSpecificOutput": {
            "hookEventName": "SessionStart",
            "additionalContext": context_text,
        },
    }
    # ZCode 会同时读取 additional_context 和 hookSpecificOutput.additionalContext，
    # 导致上下文重复；其他平台保留共享输出格式。
    if platform != "zcode":
        result["additional_context"] = context_text

    print(json.dumps(result, ensure_ascii=False), flush=True)


if __name__ == "__main__":
    main()