# -*- coding: utf-8 -*-
"""aof 契约纯判定层（非门禁）。

承载状态机与平台接缝的常量与纯判定函数：无 IO、无副作用、仅标准库。
`task.py` 的 `change_status()` 与 `aof_platform.py` 的接缝常量从这里取值；
业务副作用（history 写入、blocked_from、文档确认态重置）仍留在调用方。
契约锚点按 ADR-0022 用 `文件路径#符号名` 书写，不写行号。
"""

STATUSES = ["planning", "designing", "implementing", "checking", "done", "blocked"]
ORDER = ["planning", "designing", "implementing", "checking", "done"]  # blocked 不参与次序
# 正向：仅允许相邻下一状态（docs/agent-resources/adrs/0003）
FORWARD = {"planning": "designing", "designing": "implementing",
           "implementing": "checking", "checking": "done"}
# 反向：仅允许相邻回退
BACKWARD = {"implementing": "designing", "designing": "planning",
            "checking": "implementing", "done": "checking"}

# 能力分级（N5）：4 接缝 × 平台的 full / degraded / manual 三档，键集合固定。
# full 为平台原生机制等价；degraded 为有平台侧替代但注入时机或形态有损；
# manual 为平台无等价机制、该接缝退化为人工执行——降级口径见契约与 ADR-0025。
SEAM_KEYS = ("skills_assembly", "command_surface", "hook_events", "sub_agents")
SEAM_LEVELS = ("full", "degraded", "manual")


def transition_kind(frm, to):
    """分类一次状态流转，返回以下七种字符串之一。

    - ``unknown``：目标状态不在 ``STATUSES`` 内
    - ``same``：源与目标相同
    - ``from_blocked``：源为 blocked，须用 unblock 解除，不能用 set 直接改
    - ``to_blocked``：目标为 blocked，调用方须要求填写原因
    - ``forward``：相邻正向
    - ``backward``：相邻回退
    - ``illegal``：其余（跳步、跨级回退等）

    判定顺序与 ``task.py`` 原 ``change_status()`` 的内联分支一致。
    """
    if to not in STATUSES:
        return "unknown"
    if frm == to:
        return "same"
    if frm == "blocked":
        return "from_blocked"
    if to == "blocked":
        return "to_blocked"
    if FORWARD.get(frm) == to:
        return "forward"
    if BACKWARD.get(frm) == to:
        return "backward"
    return "illegal"


def can_transition(frm, to):
    """仅相邻正向或回退返回 True；同态、未知、非法与 blocked 特例均返回 False。"""
    return transition_kind(frm, to) in ("forward", "backward")
