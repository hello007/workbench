#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof-repo-aggregate —— 多仓静态聚合报表：各仓任务流 → 单文件 JSON/HTML。

来源：任务 2026-11-11-multi-repo-static-aggregation（B3），承接平台化方案 F7。
仅依赖 Python 标准库（ADR-0002）；只读，不写入任何仓库的 tasks/。

口径（与 aof-metrics.py 完全一致，本脚本不复制统计逻辑）：
  - 磁盘状态指标：直接调用 aof-metrics.py 的 load_tasks + aggregate，跨仓可比性由同源保证。
  - 运行期数据：任务目录存在 metrics.json 时读取 main 组的令牌总数、轮次与墙钟时长；
    缺失或不可解析记为 null，不猜测、不阻断。
  - journal 摘要：只取 journal.md 中最后一个二级标题，正文不进入产物。
  - 仓库清单只由 --repo 指定，不扫描上级目录、不读配置文件。

用法：
  python aof-repo-aggregate.py --repo <仓根路径> [--repo <仓根路径> ...]
                               [--json-out <文件>] [--html-out <文件>]
  --json-out / --html-out 均未指定时，JSON 打印到标准输出，HTML 不产出。
退出码：0 正常；2 参数或仓库路径不合法。
"""
import argparse
import html
import importlib.util
import json
import sys
from datetime import datetime
from pathlib import Path

HERE = Path(__file__).resolve().parent
# aof-metrics.py 自身也依赖同目录 task.py（FAILURE_KINDS），导入前保证脚本目录在搜索路径上
sys.path.insert(0, str(HERE))

from aof_errors import AofUsageError  # noqa: E402


def _load_metrics_module():
    """以 importlib 加载 aof-metrics.py（文件名含连字符，无法直接 import）。"""
    spec = importlib.util.spec_from_file_location("aof_metrics_for_repo_aggregate",
                                                  HERE / "aof-metrics.py")
    if spec is None or spec.loader is None:  # pragma: no cover - 文件缺失属安装损坏
        raise ImportError(f"找不到 aof-metrics.py：{HERE / 'aof-metrics.py'}")
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


aof_metrics = _load_metrics_module()

JOURNAL_HEADING = "## "


class RepoError(AofUsageError):
    """仓库路径不合法：不存在、不是目录、缺少 tasks/ 子目录。"""


def normalize_repos(paths):
    """校验仓库路径并按 resolve 后路径去重，保留首次出现顺序。

    非法路径抛 RepoError；返回绝对路径列表（非空）。
    """
    seen = set()
    repos = []
    for raw in paths:
        p = Path(raw).expanduser()
        if not p.is_dir():
            raise RepoError(f"仓库路径不存在或不是目录：{raw}")
        if not (p / "tasks").is_dir():
            raise RepoError(f"仓库缺少 tasks/ 目录（未安装 aof 或路径指错）：{raw}")
        key = str(p.resolve())
        if key in seen:
            continue
        seen.add(key)
        repos.append(p.resolve())
    if not repos:
        raise RepoError("至少需要指定一个 --repo")
    return repos


def journal_last_heading(path):
    """取 journal.md 中最后一个二级标题；文件缺失或无二级标题返回 None。"""
    f = path / "journal.md"
    if not f.is_file():
        return None
    try:
        lines = f.read_text(encoding="utf-8", errors="replace").splitlines()
    except OSError:
        return None
    last = None
    for line in lines:
        if line.startswith(JOURNAL_HEADING):
            last = line[len(JOURNAL_HEADING):].strip() or None
    return last


def task_runtime(path):
    """读取任务目录 metrics.json 的运行期数值；缺失或不可解析返回 None。"""
    f = path / "metrics.json"
    if not f.is_file():
        return None
    try:
        data = json.loads(f.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError):
        return None
    main = data.get("main") or {}
    tokens = main.get("tokens") or {}
    duration = main.get("duration") or {}
    return {
        "source": data.get("source"),
        "tokens_total": tokens.get("total"),
        "turns": main.get("turns"),
        "wall_seconds": duration.get("wall_seconds"),
    }


def iter_task_dirs(tasks_root):
    """遍历 tasks/*/ 与 tasks/archive/*/*/ 下含 task.json 的目录，产出 (目录, 是否归档)。"""
    if not tasks_root.is_dir():
        return
    for d in sorted(tasks_root.iterdir()):
        if d.is_dir() and (d / "task.json").is_file():
            yield d, False
    archive = tasks_root / "archive"
    if not archive.is_dir():
        return
    for month in sorted(archive.iterdir()):
        if not month.is_dir():
            continue
        for d in sorted(month.iterdir()):
            if d.is_dir() and (d / "task.json").is_file():
                yield d, True


def scan_details(tasks_root):
    """扫描任务目录细节（标题、状态、归档标记、journal 摘要、运行期数值），按任务 id 索引。"""
    details = {}
    for d, archived in iter_task_dirs(tasks_root):
        try:
            data = json.loads((d / "task.json").read_text(encoding="utf-8"))
        except (OSError, json.JSONDecodeError):
            continue
        tid = data.get("id") or d.name
        details[tid] = {
            "id": tid,
            "title": data.get("title"),
            "status": data.get("status"),
            "archived": archived,
            "journal_last": journal_last_heading(d),
            "runtime": task_runtime(d),
        }
    return details


def collect_repo(repo_path):
    """汇总单个仓库：指标来自 aof-metrics.py，明细来自独立扫描，二者按任务 id 合并。"""
    tasks_root = repo_path / "tasks"
    rows = aof_metrics.load_tasks(str(tasks_root))
    by_id = {row["id"]: row for row in rows}
    details = scan_details(tasks_root)
    tasks = []
    for tid, detail in sorted(details.items()):
        row = by_id.get(tid) or {}
        tasks.append({
            "id": tid,
            "title": detail["title"],
            "status": row.get("status") or detail["status"],
            "archived": detail["archived"],
            "cycle_h": row.get("cycle_h"),
            "reworks": row.get("reworks", 0),
            "ver_status": row.get("ver_status"),
            "journal_last": detail["journal_last"],
            "runtime": detail["runtime"],
        })
    return {
        "name": repo_path.name,
        "path": str(repo_path),
        "aggregate": aof_metrics.aggregate(rows),
        "tasks": tasks,
    }


def build_report(repo_paths):
    """组装完整报表结构（JSON 契约见 design.md §2.2）。"""
    repos = [collect_repo(p) for p in repo_paths]
    return {
        "schema_version": 1,
        "generated_at": datetime.now().astimezone().isoformat(timespec="seconds"),
        "generator": "aof-repo-aggregate",
        "repos": repos,
        "summary": {
            "repos": len(repos),
            "tasks": sum(len(r["tasks"]) for r in repos),
        },
    }


def render_json(report):
    return json.dumps(report, ensure_ascii=False, indent=2)


def _fmt(value, suffix=""):
    return "—" if value is None else f"{value}{suffix}"


def _esc(value):
    return html.escape("" if value is None else str(value))


STYLE = """
body { font-family: -apple-system, "Segoe UI", "Microsoft YaHei", sans-serif; margin: 0; padding: 24px; color: #1f2328; background: #f6f8fa; }
h1 { font-size: 22px; margin: 0 0 8px; }
h2 { font-size: 17px; margin: 0 0 8px; }
.meta { color: #59636e; font-size: 13px; margin: 2px 0; }
section { background: #ffffff; border: 1px solid #d1d9e0; border-radius: 6px; padding: 16px; margin: 16px 0; }
table { border-collapse: collapse; width: 100%; font-size: 13px; }
th, td { border-bottom: 1px solid #d1d9e0; padding: 6px 8px; text-align: left; vertical-align: top; }
th { background: #f6f8fa; font-weight: 600; }
td.num { text-align: right; font-variant-numeric: tabular-nums; }
.tag { display: inline-block; padding: 1px 6px; border-radius: 10px; background: #eaeef2; font-size: 12px; }
.warn { color: #9a6700; }
""".strip()


def render_scale_buckets(agg):
    """规模桶表：数据取自 aggregate 的 scale_buckets，与 aof-metrics 同源。"""
    buckets = agg.get("scale_buckets") or {}
    parts = ["<h3>规模桶</h3>", "<table>",
             "<tr><th>规模桶</th><th>任务数</th><th>一次通过率</th>"
             "<th>返工任务</th><th>周期中位（小时）</th></tr>"]
    for name, item in buckets.items():
        parts.append(
            "<tr>"
            f"<td>{_esc(name)}</td>"
            f'<td class="num">{_esc(item.get("n"))}</td>'
            f'<td class="num">{_fmt(item.get("first_pass_rate"), "%")}</td>'
            f'<td class="num">{_esc(item.get("rework_tasks"))}</td>'
            f'<td class="num">{_fmt(item.get("cycle_median_h"))}</td>'
            "</tr>"
        )
    parts.append("</table>")
    return parts


def render_failure_coverage(agg):
    """失败分类覆盖表：数据取自 aggregate 的 failure_coverage_by_period。

    after 段附带的 unclassified_events 明细不是计数项，跳过，保留 JSON 端口径。
    """
    periods = agg.get("failure_coverage_by_period") or {}
    parts = ["<h3>失败分类覆盖</h3>", "<table>",
             "<tr><th>期间</th><th>已分类</th><th>事件总数</th><th>覆盖率</th></tr>"]
    for name, item in periods.items():
        if not isinstance(item, dict):
            continue
        parts.append(
            "<tr>"
            f"<td>{_esc(name)}</td>"
            f'<td class="num">{_esc(item.get("classified"))}</td>'
            f'<td class="num">{_esc(item.get("total"))}</td>'
            f'<td class="num">{_fmt(item.get("pct"), "%")}</td>'
            "</tr>"
        )
    parts.append("</table>")
    return parts


def render_html(report):
    """渲染单文件 HTML：样式内联、无脚本、无外部引用，可离线打开。"""
    total = report["summary"]
    parts = [
        "<!DOCTYPE html>",
        '<html lang="zh-CN">',
        "<head>",
        '<meta charset="utf-8">',
        "<title>aof 多仓聚合报表</title>",
        f"<style>\n{STYLE}\n</style>",
        "</head>",
        "<body>",
        "<header>",
        "<h1>aof 多仓聚合报表</h1>",
        f'<p class="meta">生成时间：{_esc(report["generated_at"])} ｜ 仓库数：{total["repos"]} ｜ 任务总数：{total["tasks"]}</p>',
        '<p class="meta">口径：质量指标（一次通过率、返工、验收分布）仅基于 done 任务；'
        "描述性指标（状态分布、周期、blocked 率）基于全量任务。数据只读自各仓 tasks/ 目录。</p>",
        '<p class="meta">运行期数据来自任务目录的 metrics.json；缺失时显示「—」，不影响报表生成。</p>',
        "</header>",
    ]

    # 跨仓汇总
    parts.append('<section class="summary">')
    parts.append("<h2>跨仓汇总</h2>")
    parts.append("<table>")
    parts.append("<tr><th>仓库</th><th>任务数</th><th>done</th><th>一次通过率</th>"
                 "<th>周期中位（小时）</th><th>返工次数</th><th>blocked 率</th></tr>")
    for repo in report["repos"]:
        agg = repo["aggregate"]
        parts.append(
            "<tr>"
            f"<td>{_esc(repo['name'])}</td>"
            f'<td class="num">{_esc(agg.get("total"))}</td>'
            f'<td class="num">{_esc(agg.get("done"))}</td>'
            f'<td class="num">{_fmt(agg.get("first_pass_rate"), "%")}</td>'
            f'<td class="num">{_fmt((agg.get("cycle") or {}).get("median_h"))}</td>'
            f'<td class="num">{_esc(agg.get("rework_total"))}</td>'
            f'<td class="num">{_fmt(agg.get("blocked_rate"), "%")}</td>'
            "</tr>"
        )
    parts.append("</table>")
    parts.append("</section>")

    # 每仓明细
    for repo in report["repos"]:
        parts.append('<section class="repo">')
        parts.append(f"<h2>{_esc(repo['name'])}</h2>")
        parts.append(f'<p class="meta">路径：{_esc(repo["path"])}</p>')
        parts.extend(render_scale_buckets(repo["aggregate"]))
        parts.extend(render_failure_coverage(repo["aggregate"]))
        parts.append("<h3>任务明细</h3>")
        if len(repo["tasks"]) > 200:
            parts.append('<p class="meta warn">任务数超过 200，页面较长；需要程序化处理请使用 JSON 输出。</p>')
        parts.append("<table>")
        parts.append("<tr><th>任务</th><th>标题</th><th>状态</th><th>归档</th>"
                     "<th>周期（小时）</th><th>返工</th><th>验收</th>"
                     "<th>运行期令牌</th><th>轮次</th><th>journal 摘要</th></tr>")
        for task in repo["tasks"]:
            runtime = task.get("runtime") or {}
            status = _esc(task.get("status"))
            archived = "是" if task.get("archived") else "否"
            parts.append(
                "<tr>"
                f"<td>{_esc(task.get('id'))}</td>"
                f"<td>{_esc(task.get('title'))}</td>"
                f'<td><span class="tag">{status}</span></td>'
                f"<td>{archived}</td>"
                f'<td class="num">{_fmt(task.get("cycle_h"))}</td>'
                f'<td class="num">{_esc(task.get("reworks"))}</td>'
                f"<td>{_esc(task.get('ver_status'))}</td>"
                f'<td class="num">{_fmt(runtime.get("tokens_total"))}</td>'
                f'<td class="num">{_fmt(runtime.get("turns"))}</td>'
                f"<td>{_esc(task.get('journal_last'))}</td>"
                "</tr>"
            )
        parts.append("</table>")
        parts.append("</section>")

    parts.extend(["</body>", "</html>", ""])
    return "\n".join(parts)


def _write(path, text):
    with open(path, "w", encoding="utf-8", newline="\n") as f:
        f.write(text)


def main():
    # 与 task.py / aof-metrics.py 一致：管道输出统一 UTF-8
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    ap = argparse.ArgumentParser(description="aof 多仓静态聚合报表（aof-repo-aggregate）")
    ap.add_argument("--repo", action="append", default=[],
                    help="仓库根路径，可重复指定（至少一个）")
    ap.add_argument("--json-out", default=None, help="JSON 写文件（默认打印到标准输出）")
    ap.add_argument("--html-out", default=None, help="HTML 写文件（不指定则不产出）")
    args = ap.parse_args()

    try:
        repo_paths = normalize_repos(args.repo)
    except RepoError as exc:
        print(f"错误：{exc}", file=sys.stderr)
        return 2

    report = build_report(repo_paths)

    if args.json_out:
        _write(args.json_out, render_json(report) + "\n")
        print(f"JSON 已写入：{args.json_out}")
    else:
        print(render_json(report))

    if args.html_out:
        _write(args.html_out, render_html(report))
        print(f"HTML 已写入：{args.html_out}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
