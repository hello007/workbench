# -*- coding: utf-8 -*-
"""aof 跨脚本统一异常基类与错误码表。

本模块是错误类型与错误码的唯一来源：`task.py`、`aof_config_yaml.py`、
`aof-evidence-export.py`、`aof-repo-aggregate.py` 的自定义异常统一继承于此。

错误码只作为异常属性（`e.code`）与后续日志字段使用，**不进入用户可见输出**：
命令行 stderr 仍只打印中文消息，码值不拼接、不展示。

退出码语义保持不变（docs/agent-resources/conventions/process-cli-exit-code.md）：
`AofUsageError` 及其子类对应参数/路径错误（退出码 2），其余 `AofError` 对应
业务判定（退出码 1）。仅使用 Python 标准库（ADR-0002）。
"""

from __future__ import annotations

E_INTERNAL = "internal"
DEFAULT_CODE = E_INTERNAL

E_CONFIG_SYNTAX = "config_syntax"
E_TASK_NOT_FOUND = "task_not_found"
E_TASK_EXISTS = "task_exists"
E_INVALID_TRANSITION = "invalid_transition"
E_STATE_INVALID = "state_invalid"
E_REV_CONFLICT = "rev_conflict"
E_IO_FAILURE = "io_failure"
E_USAGE_INVALID = "usage_invalid"
E_JSON_INVALID = "json_invalid"
E_COMPAT_BLOCKED = "compat_blocked"
E_ARTIFACT_MISSING = "artifact_missing"
E_DOC_UNCONFIRMED = "doc_unconfirmed"


class AofError(Exception):
    """业务错误，向用户输出原因后退出（退出码 1）。

    `message` 是唯一位置参数，其余关键字化：既有 `raise AofError("...")` 调用无需改动。
    未显式给码的抛出点取 `DEFAULT_CODE`。
    """

    def __init__(self, message, *, code=DEFAULT_CODE, suggestion=None, path=None):
        self.message = message
        self.code = code
        self.suggestion = suggestion
        self.path = path
        super().__init__(message)


class AofUsageError(AofError):
    """参数与路径错误（退出码 2）；与业务判定分开，避免把参数问题伪装成业务问题。"""
