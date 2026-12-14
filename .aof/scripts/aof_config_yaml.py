#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 运行时配置（`.aof/config.yml`）的 YAML 子集解析、序列化与按行改写。

子集范围（docs/aof/功能规格.md FR-15）：
- 行注释：独占一行，或值后的行内注释（引号内的 `#` 不算注释）；
- 两层映射（顶层键 → 子键），子键下可挂标量项块列表；
- 标量：true/false、十进制整数、null/~、单引号或双引号字符串、裸字符串。

不支持并显式报错：Tab 缩进、多行块字符串（`|`/`>`）、锚点（`&`/`*`）、流式语法（`{}`/`[]`）、
多文档（`---`）、重复键、超过三层的嵌套。

仅使用 Python 标准库（ADR-0002），供 task.py 与 install.py 共用。
"""

from __future__ import annotations

import copy
import re
from pathlib import Path

from aof_errors import AofUsageError, E_CONFIG_SYNTAX

CONFIG_FILENAME = "config.yml"
LEGACY_CONFIG_FILENAME = "config.json"

# 安装器维护的受管键：每次安装按平台取值表刷新，用户手改会被覆盖
MANAGED_KEYS = ("platform", "capabilities", "capability_grading")

# 默认配置：配置键的唯一真值来源（task.py 从这里导入）
DEFAULT_CONFIG = {
    "tasks_root": "tasks",
    "hooks": {"session_start": True, "prompt_inject": True, "no_task_hint": True},
    "verification": {"same_session": "warn", "children_gate": "block"},
    "history_limit": 50,
    "knowledge": {"root": "docs/agent-resources", "sync_command": ""},
    "metrics": {"enabled": True},
    "harness_init": {"source": ""},
    # 安装态平台标识与能力等级（install.py 按平台取值表写入；缺失表示安装器未写入）
    "platform": None,
    "capabilities": {},
}

# 每个配置键的中文说明：生成模板与追加缺失键时写入行内注释
CONFIG_COMMENTS = {
    "tasks_root": "任务实例根目录（默认 tasks）",
    "hooks": "会话与回合注入开关",
    "hooks.session_start": "SessionStart 是否注入任务摘要（true/false）",
    "hooks.prompt_inject": "UserPromptSubmit 是否每回合注入状态摘要（true/false）",
    "hooks.no_task_hint": "无活跃任务时是否提示创建任务（true/false）",
    "verification": "验收校验策略",
    "verification.same_session": "同会话人工验收：warn 告警放行 / block 阻断 / off 不校验",
    "verification.children_gate": "父任务验收子任务门禁：block 拒绝 / warn 告警放行",
    "history_limit": "状态历史保留条数（非负整数，默认 50）",
    "knowledge": "知识沉淀配置",
    "knowledge.root": "沉淀根目录（相对仓库根，默认 docs/agent-resources）",
    "knowledge.sync_command": "约定沉淀后的派生同步命令（空字符串表示不执行）",
    "metrics": "任务度量配置",
    "metrics.enabled": "是否采集任务度量（true/false）",
    "harness_init": "absf-harness-init 工程规范集成配置",
    "harness_init.source": "源仓库地址（git URL 或本地路径，空 = 不集成；凭证由环境自理，aof 不存储）",
    "platform": "安装平台标识（安装器维护，勿手改）",
    "capabilities": "平台能力等级（安装器维护，勿手改）",
    "capabilities.context_injection": "上下文注入方式：hook / skill-status",
    "capabilities.verification": "验收执行方式：subagent / manual",
    "capabilities.command_surface": "命令面：slash / slash-interactive / description",
    "capability_grading": "四接缝能力分级（安装器维护，勿手改）",
    "capability_grading.skills_assembly": "技能装配：full / degraded / manual",
    "capability_grading.command_surface": "命令面：full / degraded / manual",
    "capability_grading.hook_events": "hook 事件：full / degraded / manual",
    "capability_grading.sub_agents": "子 agent：full / degraded / manual",
}

# 语义校验表（C-01）：键路径、取值域规则、回退值路径与告警文案。
# 顺序即告警输出顺序，须与历史行为一致；容器整体项须排在其子键项之前。
# 受管键（MANAGED_KEYS）不在此表内，其重装语义只由安装器承担。
CONFIG_SCHEMA = (
    {
        "path": "verification.same_session",
        "rule": ("choice", ("warn", "block", "off")),
        "fallback": ("verification", "same_session"),
        "message": "警告: verification.same_session 非法值 {value!r}，按 warn 处理",
    },
    {
        "path": "verification.children_gate",
        "rule": ("choice", ("warn", "block")),
        "fallback": ("verification", "children_gate"),
        "message": "警告: verification.children_gate 非法值 {value!r}，按 block 处理",
    },
    {
        "path": "history_limit",
        "rule": ("nonneg_int",),
        "fallback": ("history_limit",),
        "message": "警告: history_limit 非法值 {value!r}，按 50 处理",
    },
    {
        "path": "hooks.no_task_hint",
        "rule": ("bool",),
        "fallback": ("hooks", "no_task_hint"),
        "message": "警告: hooks.no_task_hint 非法值 {value!r}，按 true 处理",
    },
    {
        "path": "knowledge",
        "rule": ("mapping",),
        "fallback": ("knowledge",),
        "message": "警告: knowledge 配置非法值 {value!r}，按默认值处理",
    },
    {
        "path": "knowledge.root",
        "parent": "knowledge",
        "rule": ("nonempty_str",),
        "fallback": ("knowledge", "root"),
        "message": "警告: knowledge.root 非法值 {value!r}，按 docs/agent-resources 处理",
    },
    {
        "path": "knowledge.sync_command",
        "parent": "knowledge",
        "rule": ("str",),
        "fallback": ("knowledge", "sync_command"),
        "message": "警告: knowledge.sync_command 非法值 {value!r}，按空处理",
    },
    {
        "path": "metrics",
        "rule": ("mapping",),
        "fallback": ("metrics",),
        "message": "警告: metrics 配置非法值 {value!r}，按默认值处理",
    },
    {
        "path": "metrics.enabled",
        "parent": "metrics",
        "rule": ("bool",),
        "fallback": ("metrics", "enabled"),
        "message": "警告: metrics.enabled 非法值 {value!r}，按 true 处理",
    },
    {
        "path": "harness_init",
        "rule": ("mapping",),
        "fallback": ("harness_init",),
        "message": "警告: harness_init 配置非法值 {value!r}，按默认值处理",
    },
    {
        "path": "harness_init.source",
        "parent": "harness_init",
        "rule": ("str",),
        "fallback": ("harness_init", "source"),
        "message": "警告: harness_init.source 非法值 {value!r}，按空处理",
    },
)


def _get_path(mapping, path):
    """按点号路径取值；任一中间层不是映射时返回 None。"""
    current = mapping
    for part in path.split("."):
        if not isinstance(current, dict):
            return None
        current = current.get(part)
    return current


def _set_path(mapping, path, value):
    """按点号路径就地写值；缺失的中间层补空映射。"""
    parts = path.split(".")
    current = mapping
    for part in parts[:-1]:
        child = current.get(part)
        if not isinstance(child, dict):
            child = {}
            current[part] = child
        current = child
    current[parts[-1]] = value


def _fallback_value(defaults, path):
    """从默认配置按路径取回退值，深拷贝避免共享可变对象。"""
    current = defaults
    for part in path:
        current = current[part]
    return copy.deepcopy(current)


def _matches(rule, value):
    """按规则判定取值是否合法。"""
    kind = rule[0]
    if kind == "choice":
        return value in rule[1]
    if kind == "nonneg_int":
        return isinstance(value, int) and not isinstance(value, bool) and value >= 0
    if kind == "bool":
        return isinstance(value, bool)
    if kind == "mapping":
        return isinstance(value, dict)
    if kind == "nonempty_str":
        return isinstance(value, str) and bool(value.strip())
    if kind == "str":
        return isinstance(value, str)
    raise ValueError(f"未知的配置校验规则：{kind}")


def validate_config(cfg: dict, defaults: dict = None) -> dict:
    """按 CONFIG_SCHEMA 校验并返回结构化结果（E-04 Result 化，纯函数）。

    - 深拷贝入参后按表顺序校验：非法值回退默认并产出告警文案，入参 `cfg` 零修改；
    - 返回 `{"ok": <无回退为 True>, "errors": [<告警文案，按表顺序>],
             "value": <校验后配置副本>, "reverted": [<回退键路径>]}`；
    - 带 `parent` 的子键项在父容器非映射时跳过（父级不可解析时不单独告警子键）；
      容器整体项非法时整组回退为默认值；
    - 回退值从 `defaults`（默认 `DEFAULT_CONFIG`）按 `fallback` 路径深拷贝；
    - 语法错误不在此层：`loads()` 抛 `YamlError`，I/O 与不可恢复错误维持异常路径。
    """
    base = DEFAULT_CONFIG if defaults is None else defaults
    value = copy.deepcopy(cfg)
    failed_containers = set()
    errors = []
    reverted = []
    for item in CONFIG_SCHEMA:
        path = item["path"]
        parent = item.get("parent")
        if parent and (parent in failed_containers
                       or not isinstance(_get_path(value, parent), dict)):
            continue
        current = _get_path(value, path)
        if _matches(item["rule"], current):
            continue
        errors.append(item["message"].format(value=current))
        _set_path(value, path, _fallback_value(base, item["fallback"]))
        reverted.append(path)
        if item["rule"][0] == "mapping":
            failed_containers.add(path)
    return {"ok": not reverted, "errors": errors, "value": value,
            "reverted": reverted}


_KEY_RE = re.compile(r"^([A-Za-z_][A-Za-z0-9_-]*)\s*:(?:\s+(.*))?$")
_INT_RE = re.compile(r"^-?\d+$")
_PLAIN_RE = re.compile(r"^[A-Za-z0-9_./\u4e00-\u9fff-]+$")
_RESERVED_PLAIN = {"true", "false", "null", "~"}


class YamlError(AofUsageError):
    """配置语法错误：携带文件路径与行列号，供调用方原样展示。"""

    def __init__(self, path, line, col, message):
        super().__init__(f"{path}:{line}:{col}: {message}",
                         code=E_CONFIG_SYNTAX, path=str(path))
        self.line = line
        self.col = col
        # message 保留原始描述（不含定位前缀）；str() 仍为 `path:line:col: message`
        self.message = message


def _error(path, line, col, message):
    raise YamlError(path, line, col, message)


def _strip_comment(text):
    """去掉行内注释；引号内的 `#` 保留。返回去注释后的文本（右侧空白已去除）。"""
    quote = None
    i = 0
    while i < len(text):
        ch = text[i]
        if quote:
            if quote == '"' and ch == "\\":
                i += 2
                continue
            if ch == quote:
                if quote == "'" and i + 1 < len(text) and text[i + 1] == "'":
                    i += 2
                    continue
                quote = None
        else:
            if ch in ("'", '"'):
                quote = ch
            elif ch == "#" and (i == 0 or text[i - 1].isspace()):
                return text[:i].rstrip()
        i += 1
    return text.rstrip()


def _indent_of(raw):
    stripped = raw.lstrip(" ")
    return len(raw) - len(stripped), stripped


def _parse_quoted(text, path, lineno, col):
    quote = text[0]
    out = []
    i = 1
    while i < len(text):
        ch = text[i]
        if ch == quote:
            if quote == "'" and i + 1 < len(text) and text[i + 1] == "'":
                out.append("'")
                i += 2
                continue
            tail = text[i + 1:].strip()
            if tail:
                _error(path, lineno, col + i, f"引号字符串后存在多余内容：{tail!r}")
            return "".join(out)
        if quote == '"' and ch == "\\":
            if i + 1 >= len(text):
                _error(path, lineno, col + i, "转义符后缺少字符")
            nxt = text[i + 1]
            mapping = {'"': '"', "\\": "\\", "n": "\n", "t": "\t"}
            if nxt not in mapping:
                _error(path, lineno, col + i, f"不支持的转义：\\{nxt}")
            out.append(mapping[nxt])
            i += 2
            continue
        out.append(ch)
        i += 1
    _error(path, lineno, col, "引号字符串未闭合")


def _parse_scalar(text, path, lineno, col):
    text = text.strip()
    if text == "":
        return None
    if text[0] in ("'", '"'):
        return _parse_quoted(text, path, lineno, col)
    if text[0] in "{[&*":
        _error(path, lineno, col, "不支持流式语法或锚点（本配置仅支持块风格标量）")
    if re.match(r"^[|>][+-]?\d*$", text):
        _error(path, lineno, col, "不支持多行块字符串（| / >）")
    if text == "null" or text == "~":
        return None
    if text == "true":
        return True
    if text == "false":
        return False
    if _INT_RE.match(text):
        return int(text)
    return text


def _split_key(text, path, lineno, col):
    m = _KEY_RE.match(text)
    if not m:
        _error(path, lineno, col, f"无法解析的配置行：{text!r}")
    return m.group(1), (m.group(2) or "")


class _Entry:
    __slots__ = ("idx", "line", "indent", "text")

    def __init__(self, idx, line, indent, text):
        self.idx = idx       # 0 基原始行号
        self.line = line     # 1 基行号（报错用）
        self.indent = indent
        self.text = text


def _entries(raw_lines, path):
    result = []
    for idx, raw in enumerate(raw_lines):
        indent, stripped = _indent_of(raw)
        if stripped.startswith("\t") or "\t" in raw[:indent + 1]:
            _error(path, idx + 1, indent + 1, "缩进只允许空格，检测到 Tab")
        if stripped == "":
            continue
        content = _strip_comment(stripped)
        if content == "":
            continue
        if indent == 0 and content.startswith("---"):
            _error(path, idx + 1, 1, "不支持多文档分隔符 ---")
        result.append(_Entry(idx, idx + 1, indent, content))
    return result


def _parse_block(entries, pos, indent, depth, path):
    if pos >= len(entries):
        return None, pos
    if entries[pos].text.startswith("- "):
        return _parse_list(entries, pos, indent, path)
    return _parse_map(entries, pos, indent, depth, path)


def _parse_list(entries, pos, indent, path):
    items = []
    while pos < len(entries):
        entry = entries[pos]
        if entry.indent != indent or not entry.text.startswith("- "):
            break
        raw = entry.text[2:].strip()
        if raw == "" or raw.startswith("- ") or raw.endswith(":"):
            _error(path, entry.line, entry.indent + 3, "列表项仅支持标量")
        items.append(_parse_scalar(raw, path, entry.line, entry.indent + 3))
        pos += 1
    return items, pos


def _parse_map(entries, pos, indent, depth, path, spans=None):
    result = {}
    while pos < len(entries):
        entry = entries[pos]
        if entry.indent < indent:
            break
        if entry.indent > indent:
            _error(path, entry.line, entry.indent + 1, "缩进层级不一致")
        if entry.text.startswith("- "):
            _error(path, entry.line, entry.indent + 1, "映射中不允许列表项")
        key, rest = _split_key(entry.text, path, entry.line, entry.indent + 1)
        if key in result:
            _error(path, entry.line, entry.indent + 1, f"重复键：{key}")
        start_idx = entry.idx
        pos += 1
        if rest.strip() != "":
            result[key] = _parse_scalar(rest, path, entry.line, entry.indent + len(key) + 2)
        elif pos < len(entries) and entries[pos].indent > indent:
            if not entries[pos].text.startswith("- ") and depth >= 2:
                _error(path, entries[pos].line, entries[pos].indent + 1,
                       "嵌套层级超过 2 层，配置仅支持两层映射与标量列表")
            child, pos = _parse_block(entries, pos, entries[pos].indent, depth + 1, path)
            result[key] = child
        else:
            result[key] = None
        if spans is not None and depth == 1:
            spans[key] = (start_idx, _block_end_hint(entry.idx, entries, pos))
    return result, pos


def _block_end_hint(start_idx, entries, pos):
    """顶层键块结束位置（0 基、开区间）：下一个顶层键之前；由后续按原文精修。"""
    if pos < len(entries):
        return entries[pos].idx
    return start_idx + 1


def _block_end(raw_lines, start):
    """按原文精修块区间：键行起，吞并其后缩进行与空行，遇首个顶格非空行终止。"""
    end = start + 1
    while end < len(raw_lines):
        raw = raw_lines[end]
        if raw.strip() == "":
            end += 1
            continue
        indent, _ = _indent_of(raw)
        if indent > 0:
            end += 1
            continue
        break
    # 尾随空行归还给后续内容，避免替换时连带删除分组间隔
    while end > start + 1 and raw_lines[end - 1].strip() == "":
        end -= 1
    return end


def parse_spans(text, path="<config>"):
    """解析文本并返回 (数据, 顶层键区间)。区间为 0 基行号 [start, end)。"""
    raw_lines = text.splitlines()
    entries = _entries(raw_lines, path)
    if not entries:
        return {}, {}
    if entries[0].indent != 0:
        _error(path, entries[0].line, entries[0].indent + 1, "顶层键不得缩进")
    if entries[0].text.startswith("- "):
        _error(path, entries[0].line, 1, "配置根节点必须是映射")
    spans = {}
    data, pos = _parse_map(entries, 0, 0, 1, path, spans)
    if pos < len(entries):
        entry = entries[pos]
        _error(path, entry.line, entry.indent + 1, "无法解析的内容（缩进或结构异常）")
    for key, (start, _end) in list(spans.items()):
        spans[key] = (start, _block_end(raw_lines, start))
    return data, spans


def loads(text, path="<config>"):
    data, _ = parse_spans(text, path)
    return data


def load(path):
    path = Path(path)
    return loads(path.read_text(encoding="utf-8"), str(path))


def _needs_quote(value):
    if value == "" or value != value.strip():
        return True
    if value in _RESERVED_PLAIN or _INT_RE.match(value):
        return True
    if not _PLAIN_RE.match(value):
        return True
    return False


def _dump_scalar(value):
    if value is True:
        return "true"
    if value is False:
        return "false"
    if value is None:
        return "null"
    if isinstance(value, int):
        return str(value)
    text = str(value)
    if _needs_quote(text):
        escaped = (text.replace("\\", "\\\\").replace('"', '\\"')
                   .replace("\n", "\\n").replace("\t", "\\t"))
        return f'"{escaped}"'
    return text


def _dump_lines(data, indent=0, out=None):
    if out is None:
        out = []
    pad = " " * indent
    for key, value in data.items():
        if isinstance(value, dict):
            out.append(f"{pad}{key}:")
            _dump_lines(value, indent + 2, out)
        elif isinstance(value, list):
            out.append(f"{pad}{key}:")
            for item in value:
                out.append(f"{pad}  - {_dump_scalar(item)}")
        else:
            out.append(f"{pad}{key}: {_dump_scalar(value)}")
    return out


def dump(data):
    """序列化为本模块支持的 YAML 子集文本（不含注释）。"""
    lines = _dump_lines(data)
    return "\n".join(lines) + ("\n" if lines else "")


def _comment(path_key):
    return CONFIG_COMMENTS.get(path_key, "")


def _annotated_lines(data, indent=0, out=None, prefix=""):
    if out is None:
        out = []
    pad = " " * indent
    for key, value in data.items():
        name = f"{prefix}{key}"
        comment = _comment(name)
        suffix = f"   # {comment}" if comment else ""
        if isinstance(value, dict):
            out.append(f"{pad}{key}:{suffix}")
            _annotated_lines(value, indent + 2, out, name + ".")
        elif isinstance(value, list):
            out.append(f"{pad}{key}:{suffix}")
            for item in value:
                out.append(f"{pad}  - {_dump_scalar(item)}")
        else:
            out.append(f"{pad}{key}: {_dump_scalar(value)}{suffix}")
    return out


def render_template(data):
    """安装器首次生成配置时的注释模板。"""
    lines = [
        "# aof 运行时配置（安装器生成，可手工修改）",
        "# 重装时仅刷新 platform / capabilities / capability_grading 三个受管键，其余行与注释保留",
        "",
    ]
    lines.extend(_annotated_lines(data))
    return "\n".join(lines) + "\n"


def replace_managed(text, values):
    """按行替换受管键块。

    返回 (新文本, 已替换键列表, 定位失败键列表)。定位失败时不改该键，交由调用方告警；
    文本无变化时返回原文本。
    """
    raw_lines = text.splitlines()
    _, spans = parse_spans(text, "<config>")
    replaced, failed = [], []
    # 自下而上替换，避免行号偏移
    targets = []
    for key in MANAGED_KEYS:
        if key not in values:
            continue
        if key not in spans:
            failed.append(key)
            continue
        start, end = spans[key]
        block = _annotated_lines({key: values[key]})
        targets.append((start, end, key, block))
    for start, end, key, block in sorted(targets, key=lambda item: item[0], reverse=True):
        raw_lines[start:end] = block
        replaced.append(key)
    new_text = "\n".join(raw_lines) + ("\n" if text.endswith("\n") or not text else "")
    if not text.strip():
        new_text = text
    if new_text == text and not replaced and not failed:
        return text, [], []
    return new_text, replaced, failed


def _render_group(key, value):
    lines = []
    comment = _comment(key)
    head = f"{key}:" if isinstance(value, (dict, list)) else f"{key}: {_dump_scalar(value)}"
    head += f"   # {comment}" if comment else ""
    lines.append(head)
    if isinstance(value, dict):
        for child, child_value in value.items():
            child_comment = _comment(f"{key}.{child}")
            suffix = f"   # {child_comment}" if child_comment else ""
            lines.append(f"  {child}: {_dump_scalar(child_value)}{suffix}")
    elif isinstance(value, list):
        for item in value:
            lines.append(f"  - {_dump_scalar(item)}")
    return lines


def append_missing(text, defaults=None, comments=None):
    """把默认配置中缺失的用户偏好键按注释追加到文件。

    分组存在时插到该组块末尾（缩进 2 空格）；分组不存在时整组追加到文件末尾。
    受管键不参与追加（由 replace_managed 负责）。返回 (新文本, 新增键点号名列表)。
    """
    defaults = DEFAULT_CONFIG if defaults is None else defaults
    raw_lines = text.splitlines()
    data, spans = parse_spans(text, "<config>")
    added = []

    def insert_lines(at, lines):
        nonlocal raw_lines
        raw_lines[at:at] = lines

    # 自下而上插入，避免行号偏移：先收集待插入项
    pending = []
    appended_tail = []
    for key, value in defaults.items():
        if key in MANAGED_KEYS:
            continue
        if key not in data:
            appended_tail.extend(_render_group(key, value))
            if isinstance(value, dict) and value:
                added.extend(f"{key}.{child}" for child in value)
            else:
                added.append(key)
            continue
        if not isinstance(value, dict):
            continue
        present = data.get(key)
        if present is None:
            present = {}
        elif not isinstance(present, dict):
            continue
        missing_children = [child for child in value if child not in present]
        if not missing_children:
            continue
        start, end = spans[key]
        insert_at = end
        block = []
        for child in missing_children:
            child_comment = _comment(f"{key}.{child}")
            suffix = f"   # {child_comment}" if child_comment else ""
            block.append(f"  {child}: {_dump_scalar(value[child])}{suffix}")
            added.append(f"{key}.{child}")
        pending.append((insert_at, block))

    for insert_at, block in sorted(pending, key=lambda item: item[0], reverse=True):
        insert_lines(insert_at, block)

    if appended_tail:
        if raw_lines and raw_lines[-1].strip() != "":
            raw_lines.append("")
        raw_lines.extend(appended_tail)

    if not raw_lines:
        return text, added
    new_text = "\n".join(raw_lines) + ("\n" if text.endswith("\n") or not text else "")
    return new_text, added
