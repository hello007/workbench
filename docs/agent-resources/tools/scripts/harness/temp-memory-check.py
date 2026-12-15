#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""
temp-memory 审核到期检查

扫描 docs/agent-resources/temp-memory/ 下所有 TEMP-MEM-*.md 文件，
读取 frontmatter 中的 review_date 和 alert_message，判断是否超过阈值天数；
同时校验 frontmatter 的 item_count 与正文实际条目数是否一致。

frontmatter 格式（文件最顶部，--- 包裹）：
    ---
    name: active-context
    description: 待办事项清单与欠账
    review_date: 2026-08-10
    review_threshold_days: 5
    item_count: 2
    alert_message: "提醒话术"
    type: temp-memory
    ---

item_count 一致性校验按 frontmatter 的 name 字段选择计数规则
（规则见 _COUNT_RULES 注释），未知 name 跳过校验，向后兼容新增文件。

支持两种输出：
  --summary   纯文本摘要，适合拼接进通知
  --json      结构化 JSON
"""
from __future__ import annotations

import json
import re
import sys
from datetime import date, datetime
from pathlib import Path

DEFAULT_THRESHOLD_DAYS = 5
TEMP_MEM_DIR = "docs/agent-resources/temp-memory"


def _parse_frontmatter(content: str) -> dict:
    """极简 frontmatter 解析：只处理 key: value 形式，不依赖 PyYAML。

    返回字段字典。没有 frontmatter 返回空 dict。
    """
    lines = content.splitlines()
    if not lines or lines[0].strip() != "---":
        return {}

    end_idx = None
    for i in range(1, len(lines)):
        if lines[i].strip() == "---":
            end_idx = i
            break
    if end_idx is None:
        return {}

    result: dict = {}
    for line in lines[1:end_idx]:
        stripped = line.strip()
        if not stripped or stripped.startswith("#"):
            continue
        if ":" not in stripped:
            continue
        key, _, value = stripped.partition(":")
        key = key.strip()
        value = value.strip()
        # 去掉两端的引号
        if len(value) >= 2 and value[0] == value[-1] and value[0] in ('"', "'"):
            value = value[1:-1]
        result[key] = value
    return result


def _extract_body(content: str) -> list[str]:
    """返回剥离 frontmatter 后的正文行列表（无 frontmatter 时返回全部行）。"""
    lines = content.splitlines()
    if not lines or lines[0].strip() != "---":
        return lines
    for i in range(1, len(lines)):
        if lines[i].strip() == "---":
            return lines[i + 1:]
    return lines


def _strip_html_comments(body_lines: list[str]) -> list[str]:
    """移除 HTML 注释块（<!-- ... -->），避免注释中的示例行被计入条目数。

    注释块内的内容只是文件自身的填写说明，不是真实条目。
    """
    result = []
    in_comment = False
    for line in body_lines:
        stripped = line.strip()
        if in_comment:
            if "-->" in stripped:
                in_comment = False
            continue
        if stripped.startswith("<!--"):
            if "-->" not in stripped:
                in_comment = True
            continue
        result.append(line)
    return result


def _count_table_data_rows(body_lines: list[str]) -> int:
    """decisions 规则：正文 markdown 表格数据行数。

    统计以 | 开头的行，跳过每张表的表头行（表格块首行）与 |--- 形式的分隔行。
    """
    count = 0
    prev_is_table_line = False
    for line in body_lines:
        stripped = line.strip()
        if not stripped.startswith("|"):
            prev_is_table_line = False
            continue
        is_separator = re.match(r"^\|[-\s:|]*\|?$", stripped) is not None
        # 表格块的第一行是表头，不计入数据行
        is_header = not prev_is_table_line
        if not is_separator and not is_header:
            count += 1
        prev_is_table_line = True
    return count


def _count_bullet_items(body_lines: list[str]) -> int:
    """active-context 规则：正文 ## 小节下 - 开头的条目数。

    「## 更新时机」小节不计——那是文件自身的维护说明（含"不写入本文件"
    示例列表），不是待办条目；该小节是文件最后一个小节，进入后即跳过。
    """
    count = 0
    skip_rest = False
    for line in body_lines:
        stripped = line.strip()
        if stripped.startswith("## "):
            skip_rest = stripped == "## 更新时机"
            continue
        if skip_rest:
            continue
        if stripped.startswith("- "):
            count += 1
    return count


def _count_content_sections(body_lines: list[str]) -> int:
    """patterns 规则：正文 ## 内容小节数（「## 更新时机」不计）。"""
    count = 0
    for line in body_lines:
        stripped = line.strip()
        if stripped.startswith("## ") and stripped != "## 更新时机":
            count += 1
    return count


# item_count 一致性校验的计数规则表：frontmatter name -> 正文实际条目数计数函数。
# 未知 name 不在表内，跳过计数校验（向后兼容新增 temp-memory 文件）。
_COUNT_RULES = {
    "decisions": _count_table_data_rows,
    "active-context": _count_bullet_items,
    "patterns": _count_content_sections,
}


def find_temp_mem_files(repo_root: Path) -> list[Path]:
    """返回所有 TEMP-MEM-*.md 文件路径，按文件名排序。"""
    mem_dir = repo_root / TEMP_MEM_DIR
    if not mem_dir.is_dir():
        return []
    return sorted(mem_dir.glob("TEMP-MEM-*.md"))


def parse_file(file_path: Path) -> dict:
    """解析单个 temp-memory 文件，返回 {file, name, description, review_date, threshold_days, alert_message}。"""
    try:
        content = file_path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError):
        return {"file": file_path.name, "review_date": None}

    fm = _parse_frontmatter(content)
    review_date = fm.get("review_date")
    threshold_raw = fm.get("review_threshold_days")

    # 校验日期格式
    if review_date:
        try:
            datetime.strptime(review_date, "%Y-%m-%d")
        except ValueError:
            review_date = None

    # 解析阈值天数
    try:
        threshold_days = int(threshold_raw) if threshold_raw else DEFAULT_THRESHOLD_DAYS
    except (ValueError, TypeError):
        threshold_days = DEFAULT_THRESHOLD_DAYS

    # 解析 item_count
    item_count_raw = fm.get("item_count")
    try:
        item_count = int(item_count_raw) if item_count_raw is not None else None
    except (ValueError, TypeError):
        item_count = None

    alert_message = fm.get("alert_message")
    # 替换 {item_count} 占位符
    if alert_message and item_count is not None and "{item_count}" in alert_message:
        alert_message = alert_message.replace("{item_count}", str(item_count))

    # item_count 一致性校验：按 name 选计数规则数正文实际条目数，未知 name 跳过
    actual_count = None
    count_rule = _COUNT_RULES.get(fm.get("name") or "")
    if count_rule is not None:
        actual_count = count_rule(_strip_html_comments(_extract_body(content)))

    return {
        "file": file_path.name,
        "name": fm.get("name"),
        "description": fm.get("description"),
        "review_date": review_date,
        "threshold_days": threshold_days,
        "item_count": item_count,
        "alert_message": alert_message,
        "type": fm.get("type"),
        "actual_count": actual_count,
        "count_mismatch": item_count is not None and actual_count is not None and item_count != actual_count,
    }


def is_overdue(review_date_str: str | None, threshold_days: int, today: date) -> bool:
    if not review_date_str:
        return False
    try:
        review_date = datetime.strptime(review_date_str, "%Y-%m-%d").date()
    except ValueError:
        return False
    return (today - review_date).days > threshold_days


def check_all(repo_root: Path, threshold_days: int = DEFAULT_THRESHOLD_DAYS, today: date | None = None) -> dict:
    """检查所有 temp-memory 文件，返回结构化结果。

    单个文件的 frontmatter 里有 review_threshold_days 时优先用它，
    否则用全局 threshold_days。
    """
    if today is None:
        today = date.today()

    files = find_temp_mem_files(repo_root)
    all_items = []
    overdue_items = []

    for f in files:
        info = parse_file(f)
        info["path"] = f"{TEMP_MEM_DIR}/{f.name}"
        all_items.append(info)

        file_threshold = info.get("threshold_days") or threshold_days
        if is_overdue(info.get("review_date"), file_threshold, today):
            # item_count 为 0 时不提醒（没有待办内容无需审核）
            if info.get("item_count") == 0:
                continue
            days = (today - datetime.strptime(info["review_date"], "%Y-%m-%d").date()).days
            info["days_overdue"] = days
            info["threshold_used"] = file_threshold
            overdue_items.append(info)

    return {
        "default_threshold_days": threshold_days,
        "today": today.isoformat(),
        "total_files": len(all_items),
        "overdue_count": len(overdue_items),
        "all": all_items,
        "overdue": overdue_items,
    }


def format_summary(result: dict) -> str:
    """生成纯文本摘要。"""
    sections = []

    overdue = result["overdue"]
    if overdue:
        lines = []
        for item in overdue:
            text = item.get("alert_message") or f"{item['file']} 已超过 {item.get('threshold_used', 5)} 天未审核"
            lines.append(f"· {text}（{item['days_overdue']} 天）")

        if len(lines) == 1:
            sections.append(f"⏰ temp-memory 审核提醒：{lines[0][2:]}")
        else:
            sections.append(
                "⏰ temp-memory 审核提醒（{n} 项到期）：\n{list}".format(
                    n=len(lines),
                    list="\n".join(lines),
                )
            )

    # item_count 不一致告警：不受 overdue 条件限制，始终输出
    mismatched = [item for item in result["all"] if item.get("count_mismatch")]
    if mismatched:
        lines = []
        for item in mismatched:
            lines.append(
                "· {file}：frontmatter item_count={fm_count}，正文实际条目数={actual}".format(
                    file=item["file"],
                    fm_count=item.get("item_count"),
                    actual=item.get("actual_count"),
                )
            )
        sections.append(
            "⚠️ temp-memory item_count 与正文不一致（{n} 项）：\n{list}".format(
                n=len(lines),
                list="\n".join(lines),
            )
        )

    return "\n\n".join(sections)


def main():
    import argparse

    parser = argparse.ArgumentParser(description="temp-memory 审核到期检查")
    parser.add_argument("--repo", default=".", help="仓根路径，默认当前目录")
    parser.add_argument("--days", type=int, default=DEFAULT_THRESHOLD_DAYS, help="默认到期天数阈值，默认 5")
    parser.add_argument("--summary", action="store_true", help="输出纯文本摘要")
    parser.add_argument("--json", action="store_true", help="输出 JSON（默认）")
    args = parser.parse_args()

    repo_root = Path(args.repo).resolve()
    result = check_all(repo_root, threshold_days=args.days)

    if args.summary:
        summary = format_summary(result)
        if summary:
            print(summary)
        sys.exit(0)

    print(json.dumps(result, ensure_ascii=False, indent=2))


def _ensure_utf8_stdout():
    """Windows 控制台默认 GBK，emoji 和中文会炸。强制 UTF-8。"""
    if sys.platform.startswith("win"):
        try:
            sys.stdout.reconfigure(encoding="utf-8")
            sys.stderr.reconfigure(encoding="utf-8")
        except Exception:
            pass


if __name__ == "__main__":
    _ensure_utf8_stdout()
    main()
