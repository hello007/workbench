#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
.claude/settings.json 管理字段条目级合并

把模板 settings 中由 harness 管理的 5 个字段合并进目标工程 settings：

    permissions / enabledMcpjsonServers / enabledPlugins /
    extraKnownMarketplaces / hooks

合并语义统一为「不存在才追加，已存在保留现值」：不覆盖用户或其他插件
（如 aof 任务工作流）已注册的条目、键与标量，不注入模板中的非管理字段。
目标 settings 文件不存在时，按模板整份写入。

hooks 分两段处理：

1. 归一：遍历目标 hooks 的全部事件，删除命令命中本产品标记的 hook 条目；
   过滤后为空的 matcher 组一并移除，事件数组为空时保留空数组。
2. 追加：只遍历模板事件，按 matcher 值相等定位目标组（键缺失视为相等），
   同事件任一组已存在同命令则跳过，否则追加进同 matcher 组或新建组。

本产品 hook 命令的识别口径（命令中的反斜杠先归一为斜杠，再做子串判定）：

    docs/agent-resources/tools/scripts/harness/hooks/       （现行形态）
    docs/agent-resources/tools/scripts/absf-harness/hooks/  （历史形态）

用法：

    python merge-settings.py --settings .claude/settings.json \
        --template <skill>/assets/base/.claude/settings.json [--dry-run]

stdout 输出 JSON 摘要；退出码 0 成功 / 1 读取、解析或写入失败 / 2 参数错误。
"""
from __future__ import annotations

import argparse
import copy
import json
import os
import sys

MANAGED_FIELDS = (
    "permissions",
    "enabledMcpjsonServers",
    "enabledPlugins",
    "extraKnownMarketplaces",
    "hooks",
)

HARNESS_HOOK_MARKERS = (
    "docs/agent-resources/tools/scripts/harness/hooks/",
    "docs/agent-resources/tools/scripts/absf-harness/hooks/",
)


def _normalize_command(command):
    """把命令中的反斜杠归一为斜杠，便于跨平台做子串与相等判定。"""
    return str(command).replace("\\", "/")


def _is_harness_hook(hook):
    """判断一个 hook 对象是否属于本产品。"""
    if not isinstance(hook, dict):
        return False
    command = hook.get("command")
    if command is None:
        return False
    normalized = _normalize_command(command)
    return any(marker in normalized for marker in HARNESS_HOOK_MARKERS)


def _format_value(value):
    """把值渲染为变更清单中的可读串。"""
    if isinstance(value, str):
        return value
    if isinstance(value, (dict, list)):
        return json.dumps(value, ensure_ascii=False, sort_keys=True)
    return json.dumps(value)


def _type_name(value):
    return type(value).__name__


def _warn(fields, field, message):
    fields[field]["warn"].append(message)


def _add(fields, field, path, value):
    fields[field]["added"].append("%s:%s" % (path, _format_value(value)))


def _remove(fields, field, path, value):
    fields[field]["removed"].append("%s:%s" % (path, _format_value(value)))


def _merge_permissions(disk, template, path, fields):
    """permissions 逐键合并；返回合并后的对象。"""
    if not isinstance(disk, dict):
        _warn(
            fields,
            "permissions",
            "%s: 磁盘类型 %s 与模板类型 dict 不匹配，保留磁盘值"
            % (path, _type_name(disk)),
        )
        return disk
    if not isinstance(template, dict):
        return disk
    for key, template_value in template.items():
        child_path = "%s.%s" % (path, key)
        if key not in disk:
            disk[key] = copy.deepcopy(template_value)
            _add(fields, "permissions", child_path, template_value)
            continue
        disk_value = disk[key]
        if isinstance(disk_value, list) and isinstance(template_value, list):
            for item in template_value:
                if item not in disk_value:
                    disk_value.append(copy.deepcopy(item))
                    _add(fields, "permissions", child_path, item)
        elif isinstance(disk_value, dict) and isinstance(template_value, dict):
            disk[key] = _merge_permissions(disk_value, template_value, child_path, fields)
        elif isinstance(disk_value, (dict, list)) or isinstance(template_value, (dict, list)):
            _warn(
                fields,
                "permissions",
                "%s: 磁盘类型 %s 与模板类型 %s 不匹配，保留磁盘值"
                % (child_path, _type_name(disk_value), _type_name(template_value)),
            )
    return disk


def _merge_list(disk, template, field, path, fields):
    """数组并集合并，保留磁盘顺序，返回合并后的数组。"""
    if not isinstance(disk, list):
        _warn(
            fields,
            field,
            "%s: 磁盘类型 %s 与模板类型 list 不匹配，保留磁盘值"
            % (path, _type_name(disk)),
        )
        return disk
    if not isinstance(template, list):
        return disk
    for item in template:
        if item not in disk:
            disk.append(copy.deepcopy(item))
            _add(fields, field, path, item)
    return disk


def _merge_dict_by_key(disk, template, field, path, fields):
    """对象按键合并：键缺失则追加模板值，键存在保留磁盘值。"""
    if not isinstance(disk, dict):
        _warn(
            fields,
            field,
            "%s: 磁盘类型 %s 与模板类型 dict 不匹配，保留磁盘值"
            % (path, _type_name(disk)),
        )
        return disk
    if not isinstance(template, dict):
        return disk
    for key, template_value in template.items():
        if key not in disk:
            disk[key] = copy.deepcopy(template_value)
            _add(fields, field, "%s.%s" % (path, key), template_value)
    return disk


def _command_exists(groups, command):
    """判断同一事件下是否已存在相同命令（斜杠归一后比较）。"""
    target = _normalize_command(command)
    for group in groups:
        if not isinstance(group, dict):
            continue
        hooks = group.get("hooks")
        if not isinstance(hooks, list):
            continue
        for hook in hooks:
            if not isinstance(hook, dict):
                continue
            existing = hook.get("command")
            if existing is not None and _normalize_command(existing) == target:
                return True
    return False


def _matcher_equals(template_group, target_group):
    """matcher 值完全相等；两侧键缺失视为相等，单侧缺失视为不相等。"""
    template_has = "matcher" in template_group
    target_has = "matcher" in target_group
    if not template_has and not target_has:
        return True
    if template_has != target_has:
        return False
    return template_group.get("matcher") == target_group.get("matcher")


def _normalize_hooks(settings_hooks, fields):
    """第一段：删除本产品旧条目，并移除过滤后为空的 matcher 组。"""
    for event, groups in list(settings_hooks.items()):
        if not isinstance(groups, list):
            _warn(
                fields,
                "hooks",
                "hooks.%s: 磁盘类型 %s 与模板类型 list 不匹配，保留磁盘值"
                % (event, _type_name(groups)),
            )
            continue
        kept_groups = []
        for group in groups:
            if not isinstance(group, dict):
                kept_groups.append(group)
                continue
            hooks = group.get("hooks")
            if not isinstance(hooks, list):
                kept_groups.append(group)
                continue
            kept_hooks = []
            for hook in hooks:
                if _is_harness_hook(hook):
                    _remove(fields, "hooks", "hooks.%s" % event, hook.get("command"))
                else:
                    kept_hooks.append(hook)
            if len(kept_hooks) == len(hooks):
                kept_groups.append(group)
                continue
            if kept_hooks:
                group["hooks"] = kept_hooks
                kept_groups.append(group)
            # kept_hooks 为空：整组丢弃
        if len(kept_groups) != len(groups):
            settings_hooks[event] = kept_groups


def _append_hooks(settings_hooks, template_hooks, fields):
    """第二段：只遍历模板事件，按 matcher 分组追加缺失的本产品条目。"""
    for event, template_groups in template_hooks.items():
        if not isinstance(template_groups, list):
            continue
        if event not in settings_hooks:
            settings_hooks[event] = []
        target_groups = settings_hooks[event]
        if not isinstance(target_groups, list):
            _warn(
                fields,
                "hooks",
                "hooks.%s: 目标事件不是数组，无法追加，保留磁盘值" % event,
            )
            continue
        for template_group in template_groups:
            if not isinstance(template_group, dict):
                continue
            template_hooks_in_group = template_group.get("hooks")
            if not isinstance(template_hooks_in_group, list):
                continue
            pending = []
            for hook in template_hooks_in_group:
                if not isinstance(hook, dict):
                    continue
                command = hook.get("command")
                if command is None:
                    continue
                if _command_exists(target_groups, command):
                    continue
                pending.append(hook)
            if not pending:
                continue

            matched_group = None
            for target_group in target_groups:
                if not isinstance(target_group, dict):
                    continue
                if not _matcher_equals(template_group, target_group):
                    continue
                target_hooks = target_group.get("hooks")
                if isinstance(target_hooks, list):
                    matched_group = target_group
                    break

            if matched_group is not None:
                for hook in pending:
                    matched_group["hooks"].append(copy.deepcopy(hook))
                    _add(
                        fields,
                        "hooks",
                        "hooks.%s" % event,
                        hook.get("command"),
                    )
            else:
                new_group = {}
                for key, value in template_group.items():
                    if key == "hooks":
                        continue
                    new_group[key] = copy.deepcopy(value)
                new_group["hooks"] = []
                for hook in pending:
                    new_group["hooks"].append(copy.deepcopy(hook))
                    _add(
                        fields,
                        "hooks",
                        "hooks.%s" % event,
                        hook.get("command"),
                    )
                target_groups.append(new_group)


def _merge_settings(settings, template, fields):
    """原地合并 5 个管理字段，返回合并后的 settings。"""
    if "permissions" in template:
        if "permissions" not in settings:
            settings["permissions"] = copy.deepcopy(template["permissions"])
            _add(fields, "permissions", "permissions", template["permissions"])
        else:
            settings["permissions"] = _merge_permissions(
                settings["permissions"], template["permissions"], "permissions", fields
            )

    if "enabledMcpjsonServers" in template:
        if "enabledMcpjsonServers" not in settings:
            settings["enabledMcpjsonServers"] = copy.deepcopy(
                template["enabledMcpjsonServers"]
            )
            _add(
                fields,
                "enabledMcpjsonServers",
                "enabledMcpjsonServers",
                template["enabledMcpjsonServers"],
            )
        else:
            settings["enabledMcpjsonServers"] = _merge_list(
                settings["enabledMcpjsonServers"],
                template["enabledMcpjsonServers"],
                "enabledMcpjsonServers",
                "enabledMcpjsonServers",
                fields,
            )

    if "enabledPlugins" in template:
        if "enabledPlugins" not in settings:
            settings["enabledPlugins"] = copy.deepcopy(template["enabledPlugins"])
            _add(
                fields,
                "enabledPlugins",
                "enabledPlugins",
                template["enabledPlugins"],
            )
        else:
            settings["enabledPlugins"] = _merge_dict_by_key(
                settings["enabledPlugins"],
                template["enabledPlugins"],
                "enabledPlugins",
                "enabledPlugins",
                fields,
            )

    if "extraKnownMarketplaces" in template:
        if "extraKnownMarketplaces" not in settings:
            settings["extraKnownMarketplaces"] = copy.deepcopy(
                template["extraKnownMarketplaces"]
            )
            _add(
                fields,
                "extraKnownMarketplaces",
                "extraKnownMarketplaces",
                template["extraKnownMarketplaces"],
            )
        else:
            settings["extraKnownMarketplaces"] = _merge_dict_by_key(
                settings["extraKnownMarketplaces"],
                template["extraKnownMarketplaces"],
                "extraKnownMarketplaces",
                "extraKnownMarketplaces",
                fields,
            )

    template_hooks = template.get("hooks")
    if isinstance(template_hooks, dict):
        if "hooks" not in settings:
            settings["hooks"] = {}
        if not isinstance(settings["hooks"], dict):
            _warn(
                fields,
                "hooks",
                "hooks: 磁盘类型 %s 与模板类型 dict 不匹配，保留磁盘值"
                % _type_name(settings["hooks"]),
            )
        else:
            _normalize_hooks(settings["hooks"], fields)
            _append_hooks(settings["hooks"], template_hooks, fields)

    return settings


def _empty_fields():
    return {
        field: {"added": [], "removed": [], "warn": []}
        for field in MANAGED_FIELDS
    }


def _ensure_utf8_stdout():
    """Windows 控制台默认 GBK，强制 stdout/stderr 使用 UTF-8，避免中文输出乱码。"""
    if sys.platform == "win32":
        try:
            sys.stdout.reconfigure(encoding="utf-8")
            sys.stderr.reconfigure(encoding="utf-8")
        except Exception:
            pass


def _read_json(path):
    with open(path, "r", encoding="utf-8-sig") as handle:
        return json.load(handle)


def _write_json(path, payload):
    parent = os.path.dirname(os.path.abspath(path))
    if parent and not os.path.isdir(parent):
        os.makedirs(parent)
    with open(path, "w", encoding="utf-8", newline="\n") as handle:
        handle.write(json.dumps(payload, ensure_ascii=False, indent=2) + "\n")


def parse_args(argv=None):
    parser = argparse.ArgumentParser(
        description="按条目级合并 .claude/settings.json 的 5 个 harness 管理字段"
    )
    parser.add_argument("--settings", required=True, help="目标 settings 文件路径")
    parser.add_argument("--template", required=True, help="模板 settings 文件路径")
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="只输出变更摘要，不写盘",
    )
    return parser.parse_args(argv)


def main(argv=None):
    _ensure_utf8_stdout()
    args = parse_args(argv)

    try:
        template = _read_json(args.template)
    except (OSError, ValueError) as exc:
        sys.stderr.write("读取或解析模板失败: %s\n" % exc)
        return 1
    if not isinstance(template, dict):
        sys.stderr.write("模板顶层必须是 JSON 对象\n")
        return 1

    fields = _empty_fields()
    created = False
    changed = False

    try:
        if not os.path.exists(args.settings):
            created = True
            changed = True
            _merge_settings({}, template, fields)
            settings = template
            if not args.dry_run:
                _write_json(args.settings, settings)
        else:
            settings = _read_json(args.settings)
            if not isinstance(settings, dict):
                sys.stderr.write("settings 顶层必须是 JSON 对象\n")
                return 1
            original = copy.deepcopy(settings)
            _merge_settings(settings, template, fields)
            changed = settings != original
            if changed and not args.dry_run:
                _write_json(args.settings, settings)
    except (OSError, ValueError) as exc:
        sys.stderr.write("读取、解析或写入 settings 失败: %s\n" % exc)
        return 1

    summary = {
        "settings_path": os.path.abspath(args.settings),
        "dry_run": bool(args.dry_run),
        "created": created,
        "changed": changed,
        "fields": fields,
    }
    sys.stdout.write(json.dumps(summary, ensure_ascii=False, indent=2) + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
