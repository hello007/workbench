# -*- coding: utf-8 -*-
"""aof 结构化结果信封与错误码到下一步动作的映射（非门禁）。

本模块只承载两件事：①命令行结果的统一信封形态；②错误码到下一步动作的命令映射。
`task.py` 的 `--json` 输出与错误分支调用本模块；**非门禁**——不参与 `compliance-check.py`、
`checks`、送检与验收流程，也不改变任何退出码语义。

信封形态（与 AAC 报告的契约一致）：

- 成功：`{"status": "ok", "error": null, "data": {...}}`
- 失败：`{"status": "failed", "error": {"code", "message", "next"}, "data": {...}}`
- 用法错误：`{"status": "bad_input", "error": {...}, "data": {...}}`

`status` 与退出码的对应关系见 `EXIT_CODES`，只作展示与断言用；实际退出码仍由
`task.py` 按 `docs/agent-resources/conventions/process-cli-exit-code.md` 决定。

`next` 为可复制的下一步命令，文案与 `task.py` 既有错误提示同源；没有既有提示可对齐
的错误码映射为空串，不新造说法。仅使用 Python 标准库（ADR-0002）。
"""

from __future__ import annotations

import json
import sys

from aof_errors import (AofUsageError, E_COMPAT_BLOCKED, E_CONFIG_SYNTAX,
                        E_DOC_UNCONFIRMED, E_INVALID_TRANSITION, E_REV_CONFLICT,
                        E_TASK_NOT_FOUND)

# 信封状态到退出码的展示映射；不参与实际退出码计算
EXIT_CODES = {"ok": 0, "degraded": 0, "failed": 1, "bad_input": 2}

# 错误码 → 下一步命令。只收录 `task.py` 既有提示里能对齐的码，避免新造说法。
NEXT_ACTIONS = {
    E_TASK_NOT_FOUND: "python .aof/scripts/task.py list",
    E_INVALID_TRANSITION: "按提示用 --force 并填写 --note",
    E_REV_CONFLICT: "重新执行命令",
    E_CONFIG_SYNTAX: "修正 .aof/config.yml 后重试",
    E_COMPAT_BLOCKED: "按提示处理兼容阻断（确需绕过用 --force-ignore-compat）",
    E_DOC_UNCONFIRMED: "/aof-approve <文档>",
}


def envelope(status, *, code=None, message=None, data=None, next_action=None):
    """构造结果信封；`status` 非 ok 时填充 error 段，否则 error 为 None。"""
    error = None
    if status != "ok":
        error = {"code": code or "", "message": message or "", "next": next_action or ""}
    return {"status": status, "error": error, "data": data}


def error_envelope(exc):
    """由 `AofError` 构造错误信封：用法错误映射 bad_input，其余映射 failed。

    `suggestion` / `path` 非空时放入 data，供调用方定位；不改变错误消息文本。
    """
    status = "bad_input" if isinstance(exc, AofUsageError) else "failed"
    code = getattr(exc, "code", "") or ""
    extra = {}
    suggestion = getattr(exc, "suggestion", None)
    path = getattr(exc, "path", None)
    if suggestion:
        extra["suggestion"] = suggestion
    if path:
        extra["path"] = str(path)
    return envelope(status, code=code, message=str(exc), data=extra or None,
                    next_action=NEXT_ACTIONS.get(code, ""))


def emit(payload):
    """把信封打印到 stdout（UTF-8 由调用方 reconfigure），保留中文不转义。"""
    sys.stdout.write(json.dumps(payload, ensure_ascii=False) + "\n")
