#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""aof 任务工作流状态脚本 —— task.json 的唯一写入者。

设计依据：docs/aof/功能规格.md（FR-02/06/07/08/09/10）、docs/aof/数据与目录规范.md、docs/agent-resources/adrs/0002、0003。
仅依赖 Python 标准库，在任务仓库根目录下执行。

命令一览：
  init                          初始化 .aof/ 与 tasks/（install.py 调用）
  create --title <标题> [--slug <英文slug>] [--owner <负责人>] [--branch <分支>] [--desc <简述>]
  approve prd|design|implement [--actor <操作者>]   按阶段边界确认；上游漂移须先回退修订
  submit [--actor <操作者>]      prd/design 确认后被修订须先回退修订并重新确认
  verify passed|failed [--executor manual|subagent] [--by <验收人>] [--notes <备注>] [--to blocked] [--failure-kind <分类>]
  status                        查询任务状态与下一步动作
  set <状态> [--note <原因>] [--actor <操作者>]
  unblock [--note <备注>] [--actor <操作者>]
  list [--status <状态>] [--archived [--month YYYY-MM]]
  note <内容> [--actor <操作者>]
  distill [--task <任务id>] [--files <路径列表>] [--skipped <条数>] [--reason <原因>]
  resume [--task <任务id>]
  finish [--task <任务id>] [--all] [--no-commit] [--skip-distill] [--actor <操作者>]   任务收口：检查改动 + 会话日志 + 归档
  discard [--task <任务id>] [--note <原因>] [--actor <操作者>]       作废 planning/blocked 任务并归档
  commit-state <任务id> [<任务id> ...]                 提交已归档任务的归档结果（仅本任务目录）
  hook session-start|prompt     hook 入口，从 stdin 读取 Claude Code hook JSON

通用参数：--task <任务id>（默认读 tasks/.active）、--config <配置路径>
"""
import argparse
import json
import hashlib
import os
import re
import shutil
import subprocess
import sys
from datetime import datetime
from pathlib import Path

import aof_common  # 同目录伴随模块：正则、目录名与 slug 归一化的公共常量层（非门禁）
import aof_contract  # 同目录伴随模块：结构化结果信封与错误下一步动作（非门禁）
import aof_events  # 同目录伴随模块：append-only 审计事件流（非门禁，写失败不影响主流程）
import aof_io  # 同目录伴随模块：原子写原语
import aof_log  # 同目录伴随模块：结构化运行日志（非门禁，写失败不影响主流程）
import aof_rules  # 同目录伴随模块：状态机与接缝常量的纯判定层（非门禁）
from aof_config_yaml import (CONFIG_FILENAME, DEFAULT_CONFIG, LEGACY_CONFIG_FILENAME,
                             YamlError, dump as dump_config,
                             load as load_config_file, validate_config)
from aof_errors import (AofError, AofUsageError, E_CONFIG_SYNTAX, E_INVALID_TRANSITION,
                        E_JSON_INVALID, E_REV_CONFLICT, E_TASK_NOT_FOUND,
                        E_USAGE_INVALID)

# 可记录知识沉淀的状态：编码完成到收口之间（PRD FR-05）
DISTILL_STATUSES = ("implementing", "checking", "done")

# 历史归档上限（FR-14）：超出 history_limit 的记录转存后，归档文件只保留最近 N 条，
# 防止长期任务仓的 history-archive.json 无限追加；截断发生在追加之后，保留最新记录。
HISTORY_ARCHIVE_LIMIT = 500

# 检查阶段统一提示：送检输出、status 下一步、hook 注入三处共用，避免文案漂移（FR-10）
CHECK_HINT = ("验收由子 agent 独立执行（/aof-check）；本会话可直接派发"
              "（subagent 不受同会话校验），送检后立即执行，勿要求用户换会话；"
              "无派发能力时执行 /aof-check passed|failed")

# 确定性检查门禁提示：submit 硬校验、/aof-check 前置检查两处共用（FR-29）
CHECKS_BLOCK_HINT = ('送检前须声明确定性检查：design.md 第 7.1 节写验证清单，'
                     '或执行 python .aof/scripts/task.py checks mode semantic-only --reason "<原因>" 显式降级')
CHECKS_MODES = ("deterministic", "semantic-only")
# 声明一致性告警提示（E-03）：approve implement 与 submit 两处共用，仅提示不阻断
CHECKS_CONSISTENCY_HINT = ('处置：按 design.md 第 7.1 节清单执行 '
                           'python .aof/scripts/task.py checks add/clear 同步，'
                           '或修订 design.md 后重新确认')

# 验收失败分类（FR-30）：单值主因；事件级写 history，任务级写 verification.failure_kind
FAILURE_KINDS = ("doc-mismatch", "test-fail", "scope-creep", "incomplete", "env-blocked")
FAILURE_KINDS_HINT = " / ".join(FAILURE_KINDS)

# 收尾链路统一提示：done 态 status / hook 注入 / finish 门禁 / 三份技能文件共用（FR-25）
# 不含「下一步」字样：done 态 hook 注入要求 3 行且不得出现该词（selfcheck-parallel.py）
FINISH_FLOW_HINT = ("先 /aof-distill 沉淀知识（无可沉淀时 distill --skipped 0 --reason），"
                    "再 /aof-commit 提交，"
                    "导出证据包（python .aof/scripts/aof-evidence-export.py --task <任务id>，提示不阻断归档），"
                    "最后 /aof-finish 收口")

# region: degraded-hint — 降级态提示改写（D-02 / FR-01~03）
# degraded 安装态无斜杠命令面（如 dsh headless），提示中的斜杠命令改写为脚本等价形式；
# 无脚本等价物的命令（/aof-commit 代码提交、/aof-brainstorm 需求打磨属技能编排流程）映射为指路短语。
# 元组序即替换序：长键在前，避免 /aof-status 抢先吃掉 /aof-status list 等子命令形态。
DEGRADED_COMMAND_MAP = (
    ("/aof-approve prd", "python .aof/scripts/task.py approve prd"),
    ("/aof-approve design", "python .aof/scripts/task.py approve design"),
    ("/aof-approve implement", "python .aof/scripts/task.py approve implement"),
    ("/aof-approve", "python .aof/scripts/task.py approve"),
    ("/aof-status set ", "python .aof/scripts/task.py set "),
    ("/aof-status unblock", "python .aof/scripts/task.py unblock"),
    ("/aof-status list", "python .aof/scripts/task.py list"),
    ("/aof-status", "python .aof/scripts/task.py status"),
    ("/aof-check passed|failed", "python .aof/scripts/task.py verify passed|failed"),
    ("/aof-check", "python .aof/scripts/task.py submit"),
    ("/aof-commit --state", "python .aof/scripts/task.py commit-state"),
    ("/aof-commit", "见技能文档"),
    ("/aof-distill", "python .aof/scripts/task.py distill"),
    ("/aof-finish", "python .aof/scripts/task.py finish"),
    ("/aof-resume", "python .aof/scripts/task.py resume --task"),
    ("/aof-create", 'python .aof/scripts/task.py create --title "<标题>" --slug <slug>'),
    ("/aof-brainstorm 打磨需求", "需求打磨按技能文档操作"),
    ("/aof-brainstorm", "需求打磨按技能文档"),
)


def command_surface_level(cfg):
    """当前安装态命令面等级：full / degraded；分级缺失或取值非法返回 None，不推断（FR-03）。

    分级数据源是安装态 config 的 capability_grading（install.py 每次安装刷新），
    不读任务副本——提示反映「当前安装态怎么操作」，副本是创建时快照会漂移（PRD D3）。
    """
    grading = (cfg or {}).get("capability_grading")
    if not isinstance(grading, dict):
        return None
    level = grading.get("command_surface")
    return level if level in ("full", "degraded") else None


def degrade_copy(text, cfg):
    """degraded 安装态下把文案中的斜杠命令替换为脚本等价形式；其余分级恒等返回。

    full 态恒等返回是 claude_code 行为零变化的保证；None（分级缺失）同样恒等。
    """
    if command_surface_level(cfg) != "degraded":
        return text
    for slash, script in DEGRADED_COMMAND_MAP:
        text = text.replace(slash, script)
    return text


def finish_flow_hint(cfg):
    """收尾链路提示按分级取值：degraded 返回脚本版，其余返回 FINISH_FLOW_HINT。

    两个版本均不含「下一步」字样（done 态 hook 注入断言，selfcheck-parallel.py）。
    """
    if command_surface_level(cfg) == "degraded":
        return ('先 python .aof/scripts/task.py distill 沉淀知识'
                '（无可沉淀时加 --skipped 0 --reason "<原因>"），'
                '代码提交见技能文档，'
                '导出证据包（python .aof/scripts/aof-evidence-export.py --task <任务id>，提示不阻断归档），'
                '最后 python .aof/scripts/task.py finish 收口')
    return FINISH_FLOW_HINT


def developer_name():
    """本机开发者标识（.aof/.developer，name=xxx 格式，不入版本库）；多用户仓库各自维护。"""
    f = Path(aof_common.AOF_DIR) / ".developer"
    if not f.exists():
        return None
    for line in f.read_text(encoding="utf-8").splitlines():
        if line.startswith("name="):
            return line[5:].strip() or None
    return None

def now_iso():
    return datetime.now().astimezone().isoformat(timespec="seconds")


# region: config-locate — 配置与定位

def load_config(explicit=None):
    """读取运行时配置（默认 .aof/config.yml）。

    语法错误不兜底：以 AofUsageError 拒绝（退出码 2）并给出行列号，避免
    tasks_root 等改动失效后任务静默不可见。语义非法值沿用逐键回退默认 + 告警。
    """
    path = Path(explicit) if explicit else Path(aof_common.AOF_DIR) / CONFIG_FILENAME
    cfg = json.loads(json.dumps(DEFAULT_CONFIG))  # 深拷贝默认值
    if path.exists():
        try:
            raw = load_config_file(path)
        except YamlError as e:
            raise AofUsageError(str(e), code=E_CONFIG_SYNTAX) from e
        if not isinstance(raw, dict):
            raise AofUsageError(f"{path}: 配置根节点必须是映射")
        for k, v in raw.items():
            if isinstance(v, dict) and isinstance(cfg.get(k), dict):
                cfg[k].update(v)
            else:
                cfg[k] = v
    elif explicit is None:
        legacy = path.with_name(LEGACY_CONFIG_FILENAME)
        if legacy.exists():
            print(f"提示: 检测到旧配置 {legacy}（已不再读取）；请迁移为 {path}："
                  f"git mv {legacy} {path} 后补注释并重装", file=sys.stderr)
    # 配置校验：表驱动（CONFIG_SCHEMA），非法值回退默认并告警，避免静默降级
    # （如 same_session 拼错形同 warn）；E-04 Result 化——纯函数返回结构化结果，
    # 此处按序回放告警（文案与顺序逐字不变）并采用校验后的配置。
    result = validate_config(cfg)
    for msg in result["errors"]:
        print(msg, file=sys.stderr)
    cfg = result["value"]
    cfg["_path"] = str(path)
    return cfg


def tasks_dir(cfg):
    return Path(cfg["tasks_root"])


def active_file(cfg):
    return tasks_dir(cfg) / ".active"


def read_active(cfg):
    f = active_file(cfg)
    if f.exists():
        s = f.read_text(encoding="utf-8").strip()
        if s:
            return s
    return None


def write_active(cfg, task_id):
    tasks_dir(cfg).mkdir(parents=True, exist_ok=True)
    active_file(cfg).write_text(task_id + "\n", encoding="utf-8")


def task_path(cfg, task_id):
    if not aof_common.TASK_ID_RE.match(task_id or ""):
        raise AofError(f"非法任务 id：{task_id}（应为 YYYY-MM-DD-slug 格式，如 2026-11-02-login-fix）")
    return tasks_dir(cfg) / task_id / "task.json"


# region: session-binding — 会话级任务绑定（多会话并行）

def validate_session_key(key):
    """会话标识合法性：字母/数字/下划线/连字符，长度 1-64。"""
    return isinstance(key, str) and bool(aof_common.SESSION_KEY_RE.match(key))


def session_key(args=None):
    """解析会话标识，优先级：--session > AOF_SESSION > CLAUDE_CODE_SESSION_ID > 无。

    CLAUDE_CODE_SESSION_ID 由 Claude Code 的 Bash 环境自动注入，与 hook payload 的
    session_id 同值；该变量未经官方文档确认，故前两级作为稳定兜底。
    任何一级提供了非法值即报错而非静默跳过——静默降级会让用户误以为并行生效。
    """
    candidates = [
        (getattr(args, "session", None), "--session"),
        (os.environ.get("AOF_SESSION"), "环境变量 AOF_SESSION"),
        (os.environ.get("CLAUDE_CODE_SESSION_ID"), "环境变量 CLAUDE_CODE_SESSION_ID"),
    ]
    for raw, src in candidates:
        # None 表示该来源未提供；空串表示显式提供但为空，属非法值，必须报错而非静默回退
        if raw is None:
            continue
        key = str(raw).strip()
        if validate_session_key(key):
            return key
        raise AofError(f"非法会话标识：{key!r}（来源 {src}；仅允许字母、数字、下划线、连字符，长度 1-64；空值视为非法）")
    return None


def session_dir(cfg):
    return Path(aof_common.AOF_DIR) / aof_common.SESSIONS_DIR


def binding_path(cfg, key):
    return session_dir(cfg) / f"{key}.json"


def read_binding(cfg, key):
    """读会话绑定的任务 id；文件缺失或损坏返回 None（绑定属辅助状态，不阻断主流程）。"""
    if not key:
        return None
    p = binding_path(cfg, key)
    if not p.exists():
        return None
    try:
        data = json.loads(p.read_text(encoding="utf-8"))
    except json.JSONDecodeError:
        print(f"警告: 会话绑定文件损坏，已忽略：{p}", file=sys.stderr)
        return None
    tid = data.get("task_id")
    return tid if isinstance(tid, str) and tid else None


def write_binding(cfg, key, task_id):
    """原子写会话绑定；无会话标识时不写（回退 .active 模式）。"""
    if not key:
        return
    d = session_dir(cfg)
    d.mkdir(parents=True, exist_ok=True)
    aof_io.atomic_write_json(binding_path(cfg, key),
                             {"task_id": task_id, "bound_at": now_iso()})


def clear_bindings_for_task(cfg, task_id):
    """删除所有指向该任务的会话绑定，返回删除数。清理条件为任务完成状态，不设时间 TTL。"""
    d = session_dir(cfg)
    if not d.exists():
        return 0
    removed = 0
    for p in d.glob("*.json"):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            aof_log.degrade("clear_bindings_for_task", "binding_corrupt",
                            root=repo_root(cfg), file=p.name)
            continue
        if data.get("task_id") != task_id:
            continue
        try:
            p.unlink()
            removed += 1
        except OSError:
            pass
    return removed


def count_bindings(cfg):
    """任务 id -> 绑定会话数；跳过已 done 与已归档（不存在）的任务。"""
    d = session_dir(cfg)
    out = {}
    if not d.exists():
        return out
    for p in d.glob("*.json"):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            aof_log.degrade("count_bindings", "binding_corrupt",
                            root=repo_root(cfg), file=p.name)
            continue
        tid = data.get("task_id")
        if not tid:
            continue
        tp = tasks_dir(cfg) / tid / "task.json"
        if not tp.exists():
            continue
        try:
            status = json.loads(tp.read_text(encoding="utf-8")).get("status")
        except json.JSONDecodeError:
            aof_log.degrade("count_bindings", "task_corrupt",
                            root=repo_root(cfg), file=tid)
            continue
        if status == "done":
            continue
        out[tid] = out.get(tid, 0) + 1
    return out


def _task_exists(cfg, task_id: str) -> bool:
    """目标任务目录下 task.json 是否存在；id 形态非法视同不存在（对齐 hook 防御形态）。"""
    try:
        return task_path(cfg, task_id).exists()
    except AofError:
        return False


def resolve_task(cfg, args, allow_none=False):
    """解析目标任务，优先级：--task > 本会话绑定 > .active > 报错。

    allow_none=True 时无活跃任务返回 None 而不抛错，供纯查询命令（status）使用。
    显式 --task 不做存在性预检，缺失由 load_task 报「任务不存在」；非显式两级
    （会话绑定 / .active）属辅助状态（ADR-0005），悬空——指向目录无 task.json——
    时输出 stderr 警告并视为该级无值：绑定落下一级，指针按无活跃任务处理，
    不让兜底数据损坏卡死查询命令（fail-open + stderr 告警，见
    process-failure-policy 逐点策略表）。
    """
    explicit = getattr(args, "task", None)
    if explicit:
        return explicit
    key = session_key(args)
    if key:
        bound = read_binding(cfg, key)
        if bound and _task_exists(cfg, bound):
            return bound
        if bound:
            print(f"警告: 会话绑定悬空，已忽略：{bound}（目录无 task.json）", file=sys.stderr)
    task_id = read_active(cfg)
    if task_id and not _task_exists(cfg, task_id):
        print(f"警告: 活跃指针悬空，已忽略：{task_id}"
              f"（目录无 task.json；恢复 task.json 后可 archive，或删除目录壳）",
              file=sys.stderr)
        task_id = None
    if not task_id:
        if allow_none:
            return None
        raise AofError("无活跃任务：请用 --task <任务id> 指定，或先执行 resume/create；候选任务见 list")
    return task_id


def pick_task(cfg, args):
    """兼容旧调用名，语义同 resolve_task。"""
    return resolve_task(cfg, args)


# region: task-json-io — task.json 读写（原子写 / 备份 / 损坏恢复）

def load_task(cfg, task_id):
    p = task_path(cfg, task_id)
    if not p.exists():
        raise AofError(f"任务不存在：{task_id}（可执行 list 查看全部任务）",
                       code=E_TASK_NOT_FOUND)
    try:
        return json.loads(p.read_text(encoding="utf-8"))
    except json.JSONDecodeError:
        bak = p.parent / "task.json.bak"
        if bak.exists():
            try:
                data = json.loads(bak.read_text(encoding="utf-8"))
                shutil.copyfile(bak, p)
                print(f"警告: task.json 损坏，已从备份 {bak.name} 恢复", file=sys.stderr)
                return data
            except json.JSONDecodeError:
                aof_log.degrade("load_task", "task_backup_corrupt",
                                root=repo_root(cfg), task_id=task_id)
        raise AofError("task.json 与备份均损坏，需人工修复")


def _trim_history(cfg, task_id, data):
    """审计归档（FR-14）：history 超过上限的最早记录转存 history-archive.json。

    归档文件只保留最近 HISTORY_ARCHIVE_LIMIT 条，超出时截断最旧记录，防止长期
    任务仓无限追加。顺序为先归档后写主文件：中断窗口内归档与主文件可能短暂重复
    持有同批记录（宁重复不丢失）；归档写采用临时文件 + 原子替换，读取容错（损坏即重建）。
    """
    limit = cfg.get("history_limit", 50)
    if not limit or len(data["history"]) <= limit:
        return
    overflow, data["history"] = data["history"][:-limit], data["history"][-limit:]
    ap = tasks_dir(cfg) / task_id / "history-archive.json"
    try:
        old = json.loads(ap.read_text(encoding="utf-8")) if ap.exists() else []
        if not isinstance(old, list):
            raise ValueError("非数组")
    except (json.JSONDecodeError, ValueError):
        print(f"警告: {ap.name} 损坏，忽略旧归档内容并重建", file=sys.stderr)
        old = []
    merged = old + overflow
    if len(merged) > HISTORY_ARCHIVE_LIMIT:
        merged = merged[-HISTORY_ARCHIVE_LIMIT:]
    aof_io.atomic_write_json(ap, merged)
    print(f"提示: 历史记录超上限，最早 {len(overflow)} 条已归档至 {ap.name}", file=sys.stderr)


def _last_history_text(disk):
    h = disk.get("history") or []
    if not h:
        return "无"
    e = h[-1]
    return f"{e.get('at')} {e.get('from')}→{e.get('to')} by {e.get('actor')}"


def _log_saved(cfg, task_id, data, old_status):
    """写盘成功后记录运行日志（非门禁）：任务保存与状态变更两条。

    状态变更只在磁盘旧状态与本次新状态不同时记录——`change_status` 只改内存，
    在这里按落盘结果发事件，避免把未生效的变更写进日志。日志失败由 aof_log 吞掉。
    """
    root = repo_root(cfg)
    new_status = data.get("status")
    aof_log.emit("task_save", root=root, task_id=task_id,
                 status=new_status, rev=data.get("rev"))
    if old_status is not None and old_status != new_status:
        history = data.get("history") or []
        actor = history[-1].get("actor") if history else None
        aof_log.emit("status_change", root=root, task_id=task_id,
                     **{"from": old_status, "to": new_status, "actor": actor})
        aof_events.emit("status_change", root=root, task_id=task_id,
                        **{"from": old_status, "to": new_status,
                           "actor": actor, "rev": data.get("rev")})


def save_task(cfg, task_id, data):
    """写入 task.json：rev 乐观锁校验 + 原子替换 + 完成态清理会话绑定。

    比对与替换之间存在微秒级 TOCTOU 窗口（见 design.md T-02 残余风险），
    以人工操作频率衡量可接受，不引入跨平台文件锁换取该窗口的完全封闭。
    """
    p = task_path(cfg, task_id)
    expected = data.get("rev", 0)
    old_status = None
    if p.exists():
        try:
            disk = json.loads(p.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            raise AofError(f"task.json 损坏，无法安全写入：{p}（先执行 status 触发备份恢复）",
                           code=E_JSON_INVALID)
        old_status = disk.get("status")
        disk_rev = disk.get("rev", 0)
        if disk_rev != expected:
            raise AofError(
                f"任务已被其他会话修改（磁盘 rev={disk_rev}，本会话 rev={expected}；"
                f"当前状态 {disk.get('status')}，最近记录 {_last_history_text(disk)}）。请重新执行命令。",
                code=E_REV_CONFLICT)
    data["rev"] = expected + 1
    data["schema_version"] = 3
    data["updated_at"] = now_iso()
    _trim_history(cfg, task_id, data)
    if p.exists():
        # 备份同样原子写：半写备份会让「主文件坏」升级为「主文件与备份均损坏」
        aof_io.atomic_write_bytes(p.parent / "task.json.bak", p.read_bytes())
    aof_io.atomic_write_json(p, data)  # 原子替换，中断不产生半写主文件
    _log_saved(cfg, task_id, data, old_status)
    # 任务完成即清除指向它的会话绑定（design.md 2.4 清理调用点收口）
    if data.get("status") == "done":
        cleared = clear_bindings_for_task(cfg, task_id)
        if cleared:
            print(f"提示: 任务已完成，已清除 {cleared} 个会话绑定", file=sys.stderr)


def normalize_failure_kind(value):
    """失败分类归一：空串与缺失统一为 None，避免存量数据出现空字符串。"""
    if value is None:
        return None
    text = str(value).strip()
    return text or None


def failure_kind_error(result, kind, to):
    """校验验收失败分类组合，返回拒绝原因；None 表示合法（FR-30）。

    纯函数，供 unittest 覆盖全部拒绝分支；task.py 不执行任何外部命令。
    """
    kind = normalize_failure_kind(kind)
    if result == "passed":
        return "验收通过不接受 --failure-kind（该参数仅用于验收失败归类）" if kind else None
    if not kind:
        return f"验收失败必须归类：--failure-kind <{FAILURE_KINDS_HINT}>"
    if kind not in FAILURE_KINDS:
        return f"未知失败分类：{kind}（合法值：{FAILURE_KINDS_HINT}）"
    if kind == "env-blocked" and to != "blocked":
        return "env-blocked 必须置 blocked：追加 --to blocked，环境恢复后走 /aof-status unblock"
    return None


def add_history(data, frm, to, actor, note, failure_kind=None):
    entry = {"at": now_iso(), "from": frm, "to": to,
             "actor": actor or "unknown", "note": note or ""}
    kind = normalize_failure_kind(failure_kind)
    if kind:
        entry["failure_kind"] = kind
    data["history"].append(entry)


# region: state-machine — 状态机

RESET_ON_ROLLBACK = {"planning": ["prd", "design", "implement"],
                     "designing": ["design", "implement"],
                     "implementing": []}

# 阶段文档职责边界（FR-43）：文档只在对应阶段确认，确认下游文档前其前置文档不得有未复核漂移。
# checking 与 done 不开放确认：验收途中变更基准会让已验结论失去意义；done 任务已归档。
APPROVE_STATE = {"prd": "planning", "design": "designing", "implement": "designing"}
ALLOWED_APPROVE_STATES = {name: (state,) for name, state in APPROVE_STATE.items()}
APPROVE_PREREQS = {"prd": (), "design": ("prd",), "implement": ("prd", "design")}
SUBMIT_PREREQS = ("prd", "design")


def _reset_artifacts(data, to):
    """回退视为返工：重置目标状态及下游文档的确认状态，须重新确认（FRD 4.2）。"""
    names = RESET_ON_ROLLBACK.get(to, [])
    for name in names:
        data["artifacts"][name]["approved_at"] = None
        data["artifacts"][name]["approved_by"] = None
    if names:
        print(f"提示: 回退至 {to}，已重置确认状态（{', '.join(names)}），返工后需重新确认", file=sys.stderr)


def change_status(cfg, task_id, data, to, actor, note, force=False, failure_kind=None):
    frm = data["status"]
    kind = aof_rules.transition_kind(frm, to)
    if kind == "unknown":
        raise AofError(f"未知状态：{to}（合法值：{'/'.join(aof_rules.STATUSES)}）")
    if kind == "same":
        raise AofError(f"当前已是 {to}，无需变更")
    if force:
        # 跳步逃生阀（M2）：跳过相邻校验，原因必须留痕（cmd_set 强制 --note）
        if frm == "blocked":
            data["blocked_from"] = None
        elif (frm in aof_rules.ORDER and to in aof_rules.ORDER
              and aof_rules.ORDER.index(to) < aof_rules.ORDER.index(frm)):
            _reset_artifacts(data, to)  # 向上游跳步同样视为返工，与相邻回退口径一致
    elif kind == "from_blocked":
        raise AofError(degrade_copy("blocked 状态请用 /aof-status unblock 解除，不能用 set 直接改", cfg))
    elif kind == "to_blocked":
        pass
    elif kind == "forward":
        pass
    elif kind == "backward":
        _reset_artifacts(data, to)
    else:
        raise AofError(f"非法流转：{frm} → {to}。仅允许相邻正向（{frm}→{aof_rules.FORWARD.get(frm, '无')}）"
                       f"或相邻回退（{frm}→{aof_rules.BACKWARD.get(frm, '无')}）；如确需跳步用 --force 并填写原因",
                       code=E_INVALID_TRANSITION)
    if to == "blocked":
        if not note:
            raise AofError('标记 blocked 必须填写原因：--note "<原因>"')
        data["blocked_from"] = frm
    data["status"] = to
    add_history(data, frm, to, actor, (note or "") + ("（--force 跳步）" if force else ""),
                failure_kind=failure_kind)


def sha256_of_file(path):
    """返回文件内容的 SHA-256 十六进制摘要；文件不存在或不可读时返回 None。"""
    p = Path(path)
    if not p.is_file():
        return None
    try:
        return hashlib.sha256(p.read_bytes()).hexdigest()
    except OSError:
        return None


def artifact_drifted(data, cfg, task_id, name):
    """确认后的文档内容与确认时记录的 sha256 不一致时返回 True（FR-34）。

    无指纹（存量任务、未确认文档）视为不漂移，避免存量数据产生误报。
    """
    a = data["artifacts"][name]
    expected = a.get("sha256")
    if not expected or not a.get("approved_at"):
        return False
    return sha256_of_file(tasks_dir(cfg) / task_id / a["path"]) != expected


def approve_artifact(cfg, task_id, data, name, actor):
    """记录确认时间、确认人与文档内容指纹，供后续漂移提示（FR-34）。"""
    path = data["artifacts"][name]["path"]
    data["artifacts"][name].update(
        approved_at=now_iso(), approved_by=actor,
        sha256=sha256_of_file(tasks_dir(cfg) / task_id / path))


def drifted_artifacts(data, cfg, task_id):
    """返回确认后被修订的文档名列表，供确认前置告警使用。"""
    return [n for n in ("prd", "design", "implement") if artifact_drifted(data, cfg, task_id, n)]


def rollback_path(frm, to):
    """返回从 frm 到 to 的相邻回退状态序列（不含 frm）；同态或不可达返回空列表（FR-43）。

    只沿 aof_rules.BACKWARD 逐跳推导，不提供跳步；blocked 不在 ORDER 中，按不可达处理。
    """
    if frm == to:
        return []
    path = []
    cur = frm
    while cur != to:
        cur = aof_rules.BACKWARD.get(cur)
        if cur is None:
            return []
        path.append(cur)
    return path


def prereq_drifted(data, cfg, task_id, names):
    """按 names 顺序返回确认后被修订的前置文档名（FR-43）。"""
    return [n for n in names if artifact_drifted(data, cfg, task_id, n)]


def doc_remedy(doc, frm):
    """单个漂移文档的处置文案：相邻回退命令与修改后的确认顺序（FR-43）。"""
    target = APPROVE_STATE[doc]
    steps = rollback_path(frm, target)
    if not steps:
        return f"修改 {doc}.md 后执行 approve {doc} 重新确认"
    cmds = "；".join(f'python .aof/scripts/task.py set {s} --note "<原因>"' for s in steps)
    chain = "、".join(f"approve {n}" for n in ("prd", "design", "implement")
                     if aof_rules.ORDER.index(APPROVE_STATE[n])
                     >= aof_rules.ORDER.index(target))
    return f"先回退（{cmds}），修改 {doc}.md 后依次执行 {chain}"


def phase_boundary_error(docs, frm, scope):
    """阶段边界阻断文案；scope 取 approve 或 submit，仅影响首句（FR-43）。"""
    head = ("以下上游文档在确认后被修订，必须先回退到对应阶段修改并重新确认："
            if scope == "approve" else
            "以下验收基准在确认后被修订，必须先回退到对应阶段修改并重新确认：")
    return head + "；".join(f"{n}.md：{doc_remedy(n, frm)}" for n in docs)


def submit_drift_gate(data, cfg, task_id):
    """送检前的验收基准漂移列表（FR-43）。

    只覆盖 prd 与 design：两者是验收基准；implement.md 是实现台账，实现期会因
    检查单追加「（已读 <日期>）」等被频繁改动，纳入门禁只会制造阻断噪声。
    """
    return prereq_drifted(data, cfg, task_id, SUBMIT_PREREQS)


def artifact_line(data, cfg, task_id, name):
    a = data["artifacts"][name]
    state = f"已确认 {a['approved_at']} by {a['approved_by']}" if a.get("approved_at") else "未确认"
    if artifact_drifted(data, cfg, task_id, name):
        state += "；内容已变更（确认后修订）"
        st = data["status"]
        if (name in ("prd", "design") and st in aof_rules.ORDER
                and aof_rules.ORDER.index(st) > aof_rules.ORDER.index(APPROVE_STATE[name])):
            state += f"，须先回退至 {APPROVE_STATE[name]} 修改并确认"
    return f"  {a['path']}（{state}）"


def next_actions(data, cfg=None):
    st = data["status"]
    # done 分支的 /aof-commit 条目经通用映射后不成句，degraded 态整组改写（design §2.4）；
    # full 态原文保留（claude_code 行为零变化，AC-3）
    if st == "done" and command_surface_level(cfg) == "degraded":
        return ['执行 python .aof/scripts/task.py distill 沉淀知识（无可沉淀时加 --skipped 0 --reason "<原因>"）',
                "提交代码见技能文档（排除 tasks/）",
                f"导出证据包：python .aof/scripts/aof-evidence-export.py --task {data.get('id') or '<任务id>'}（提示，不阻断归档）",
                "python .aof/scripts/task.py finish 归档并记录会话日志",
                "python .aof/scripts/task.py list 查看其他任务"]
    acts = []
    if st == "planning":
        acts = ["直接描述需求，或 /aof-brainstorm 开始打磨", "编制 prd.md 后执行 /aof-approve prd"]
    elif st == "designing":
        acts = (["编制 design.md 后执行 /aof-approve design"]
                if not data["artifacts"]["design"].get("approved_at")
                else ["编制 implement.md 后执行 /aof-approve implement"])
        acts.append("回退：/aof-status set planning --note \"<原因>\"")
    elif st == "implementing":
        acts = ["按 implement.md 编码并自测，完成后回复「确认」送检并自动验收（或执行 /aof-check）",
                "回退：/aof-status set designing --note \"<原因>\""]
    elif st == "checking":
        acts = [CHECK_HINT,
                "回退：/aof-status set implementing --note \"<原因>\""]
    elif st == "done":
        acts = ["执行 /aof-distill 沉淀知识（无可沉淀时 distill --skipped 0 --reason）",
                "/aof-commit 提交代码（排除 tasks/）",
                f"导出证据包：python .aof/scripts/aof-evidence-export.py --task {data.get('id') or '<任务id>'}（提示，不阻断归档）",
                "/aof-finish 归档并记录会话日志",
                "/aof-status list 查看其他任务"]
    elif st == "blocked":
        acts = [f"/aof-status unblock 解除阻塞（回到 {data.get('blocked_from')}）"]
    return [degrade_copy(a, cfg) for a in acts]


# region: capability — 能力分级与人工复核（N5）
# 分级取值来自安装期 config 的任务副本；缺字段的存量任务一律「未记录」，不推断平台。
SEAM_LABELS = {"skills_assembly": "装配", "command_surface": "命令",
               "hook_events": "注入", "sub_agents": "子agent"}
REVIEW_RESULTS = ("passed", "failed")


def capability_grading_line(data):
    """能力分级摘要行：逐接缝展示等级与降级项数。"""
    grading = data.get("capability_grading")
    if not isinstance(grading, dict) or not grading:
        return "分级：未记录（存量任务）"
    parts = [f"{label}={grading.get(key, '未记录')}" for key, label in SEAM_LABELS.items()]
    degraded = [k for k in SEAM_LABELS if grading.get(k) and grading.get(k) != "full"]
    return f"分级：{' '.join(parts)}（降级 {len(degraded)} 项）"


def capability_snapshot(data):
    """送检时点的能力快照（N5）：平台分级 + 静态降级项 + 运行时降级项。"""
    grading = data.get("capability_grading")
    seams = dict(grading) if isinstance(grading, dict) and grading else None
    degraded = [k for k, v in (seams or {}).items() if v != "full"]
    runtime = []
    if (data.get("verification", {}).get("checks_mode") or "deterministic") == "semantic-only":
        runtime.append("semantic-only")
    return {"at": now_iso(), "platform": data.get("engine"), "seams": seams,
            "degraded": degraded, "runtime": runtime}


def load_manual_review(path):
    """读取并校验人工复核记录（N5）；路径与解析错误按参数错误（退出 2），内容不合规按业务错误（退出 1）。"""
    p = Path(path)
    if not p.exists():
        raise AofUsageError(f"复核文件不存在：{path}")
    try:
        raw = json.loads(p.read_text(encoding="utf-8"))
    except (OSError, json.JSONDecodeError) as e:
        raise AofUsageError(f"复核文件无法解析：{path}（{e}）")
    if not isinstance(raw, dict):
        raise AofUsageError("复核文件须为 JSON 对象")
    reviewed_by = str(raw.get("reviewed_by") or "").strip()
    if not reviewed_by:
        raise AofError("人工复核缺少复核人：复核文件须含非空 reviewed_by")
    items = raw.get("items")
    if not isinstance(items, list) or not items:
        raise AofError("人工复核缺少逐条结论：items 须为非空数组")
    clean = []
    for i, item in enumerate(items, 1):
        if not isinstance(item, dict):
            raise AofError(f"第 {i} 条复核结论须为对象")
        criterion = str(item.get("criterion") or "").strip()
        evidence = str(item.get("evidence") or "").strip()
        result = str(item.get("result") or "").strip()
        if not criterion or not evidence:
            raise AofError(f"第 {i} 条复核结论缺少 criterion 或 evidence")
        if result not in REVIEW_RESULTS:
            raise AofError(f"第 {i} 条复核结论的 result 须为 {'/'.join(REVIEW_RESULTS)}")
        if result == "failed":
            raise AofError(f"第 {i} 条复核结论为 failed：应改用 verify failed 并填写失败原因")
        clean.append({"criterion": criterion, "result": result, "evidence": evidence})
    return {"reviewed_by": reviewed_by, "confirmed_at": now_iso(), "items": clean}


def engine_line(data):
    """引擎与能力等级展示行（FR-41）：缺字段的存量任务标注「未记录」，不猜测平台。"""
    engine = data.get("engine")
    caps = data.get("capability_profile")
    if not engine and not caps:
        return "引擎：未记录｜能力：未记录（存量任务）"
    if not isinstance(caps, dict) or not caps:
        return f"引擎：{engine or '未记录'}｜能力：未记录"
    return (f"引擎：{engine or '未记录'}｜能力："
            f"注入={caps.get('context_injection', '未记录')} "
            f"验收={caps.get('verification', '未记录')} "
            f"命令={caps.get('command_surface', '未记录')}")


def status_block(cfg, task_id, data, extra_lines=None):
    lines = [f"任务：{task_id} {data['title']}",
             f"状态：{data['status']}" + (f"（阻塞前状态：{data['blocked_from']}）" if data["status"] == "blocked" else ""),
             "文档："]
    lines += [artifact_line(data, cfg, task_id, n) for n in ("prd", "design", "implement")]
    lines.append(engine_line(data))
    lines.append(capability_grading_line(data))
    if data.get("meta", {}).get("specs"):
        lines.append(f"规范：{', '.join(data['meta']['specs'])}（tasks/specs/）")
    locate = data.get("meta", {}).get("specsLocate")
    if locate:
        lines.append(f"规范留痕：{locate.get('at')} result={locate.get('result')}（{locate.get('checklist')}）")
    cv = checks_view(data)
    if data["status"] in ("implementing", "checking") or cv["checks"] or cv["mode"] == "semantic-only":
        if cv["mode"] == "semantic-only":
            lines.append(f"确定性检查：仅语义验收（原因：{cv['degrade_reason'] or '缺失'}）")
        else:
            done = f"，已记录结果 {len(cv['results'])} 项" if cv["results"] else ""
            lines.append(f"确定性检查：{len(cv['checks'])} 项{done}")
    if data["history"]:
        h = data["history"][-1]
        lines.append(f"最近历史：{h['at']} {h['from']}→{h['to']} by {h['actor']} {h['note']}")
    last_kind = normalize_failure_kind((data.get("verification") or {}).get("failure_kind"))
    if last_kind:
        lines.append(f"最近失败分类：{last_kind}")
    if extra_lines:
        lines += extra_lines
    lines.append("下一步：")
    lines += [f"  - {a}" for a in next_actions(data, cfg)]
    return "\n".join(lines)


def status_payload(cfg, task_id, data):
    """status --json 的 data 段：与 status_block 文本同源，不引入额外判定。"""
    artifacts = data.get("artifacts") or {}
    docs = {}
    for name in ("prd", "design", "implement"):
        item = artifacts.get(name) or {}
        docs[name] = {"approved": bool(item.get("approved_at")),
                      "approved_at": item.get("approved_at")}
    return {"id": task_id, "title": data["title"], "status": data["status"],
            "parent": data.get("parent"), "docs": docs,
            "next_actions": next_actions(data, cfg)}


def require_doc(cfg, task_id, name):
    p = tasks_dir(cfg) / task_id / name
    if not p.exists():
        raise AofError(f"缺少文档：{name} 不存在，先编制并写入 {p} 再确认")


# region: checks-gate — 确定性检查门禁（FR-29）
# task.py 只做状态判定与记录，不执行任何外部命令；checks 命令由 /aof-check 执行后回传结果。

def checks_view(data):
    """返回 verification 的 checks 视图，缺失字段按默认值补齐（兼容存量任务）。"""
    v = data.get("verification") or {}
    mode = v.get("checks_mode") or "deterministic"
    return {
        "mode": mode,
        "degrade_reason": v.get("checks_degrade_reason") or "",
        "checks": list(v.get("checks") or []),
        "results": list(v.get("check_results") or []),
    }


def checks_gate_blocked(v):
    """送检门禁判定：返回阻断原因；None 表示可送检。v 为 verification 字典。"""
    mode = v.get("checks_mode") or "deterministic"
    if mode == "semantic-only":
        if not (v.get("checks_degrade_reason") or "").strip():
            return "semantic-only 降级缺少原因（checks mode semantic-only --reason）"
        return None
    if not (v.get("checks") or []):
        return "未声明确定性检查（verification.checks 为空）"
    return None


def checks_coverage_gap(v):
    """返回未覆盖或退出码不符的必需检查 id 列表；expect 为文本型时只要求有结果记录。"""
    results = {r.get("id"): r for r in (v.get("check_results") or [])}
    gaps = []
    for c in (v.get("checks") or []):
        if not c.get("required", True):
            continue
        cid = c.get("id")
        r = results.get(cid)
        if r is None:
            gaps.append(cid)
            continue
        m = aof_common.EXPECT_EXIT_RE.match(str(c.get("expect") or "").strip())
        if m and r.get("exit_code") != int(m.group(1)):
            gaps.append(cid)
    return gaps


# region: commands — 命令实现

def cmd_init(args, cfg):
    Path(aof_common.AOF_DIR).mkdir(exist_ok=True)
    cfg_path = Path(cfg["_path"])
    if not cfg_path.exists():
        cfg_path.parent.mkdir(parents=True, exist_ok=True)
        cfg_path.write_text(dump_config(
            {k: v for k, v in cfg.items() if k != "_path"}), encoding="utf-8")
    tasks_dir(cfg).mkdir(parents=True, exist_ok=True)
    print(f"初始化完成：{cfg_path} 与 {tasks_dir(cfg)}/ 已就绪")


def cmd_create(args, cfg):
    if not args.title:
        raise AofError("--title 必填")
    args.owner = args.owner or developer_name()
    slug = args.slug or aof_common.slugify(args.title)
    if not aof_common.SLUG_RE.match(slug or ""):
        raise AofError(f'无法从标题自动生成合法 slug（中文标题不转拼音）："{args.title}"。'
                       "请用 --slug 指定英文意译，例如 --slug login-fix")
    today = datetime.now().strftime("%Y-%m-%d")
    base = slug
    n = 1
    while (tasks_dir(cfg) / f"{today}-{slug}").exists():
        n += 1
        slug = f"{base}-{n}"
    task_id = f"{today}-{slug}"
    parent = args.parent or None
    if parent:
        parent_data = load_task(cfg, parent)
        if parent_data.get("parent"):
            raise AofError(f"父任务 {parent} 自身也是子任务，层级最多两层，不能再挂子任务")
        if parent_data.get("status") == "done":
            raise AofError(f"父任务 {parent} 已完成，不能再挂子任务；请先回退父任务状态或另建根任务")
    tdir = tasks_dir(cfg) / task_id
    tdir.mkdir(parents=True, exist_ok=True)
    template = Path(aof_common.AOF_DIR) / aof_common.TEMPLATES_DIR / "prd.md"
    if not template.exists():
        raise AofError("缺少模板 .aof/templates/prd.md，请先运行 skills/scripts/install.py 安装")
    prd_text = template.read_text(encoding="utf-8").replace("{{TITLE}}", args.title).replace("{{TASK_ID}}", task_id)
    (tdir / "prd.md").write_text(prd_text, encoding="utf-8")
    data = {
        "schema_version": 1,
        "parent": parent,
        "id": task_id,
        "slug": slug,
        "title": args.title,
        "status": "planning",
        "blocked_from": None,
        "created_at": now_iso(),
        "updated_at": now_iso(),
        "owner": args.owner or cfg.get("user"),
        "branch": args.branch,
        # 引擎与能力等级：安装期平台事实的落盘副本（FR-41）；安装器未写入时为 None，不推断
        "engine": cfg.get("platform") or None,
        "capability_profile": dict(cfg["capabilities"]) if cfg.get("capabilities") else None,
        # 能力分级（N5）：安装期 config 的副本；缺失时为 None，不推断
        "capability_grading": dict(cfg["capability_grading"]) if isinstance(cfg.get("capability_grading"), dict) else None,
        "meta": {"description": args.desc} if args.desc else {},
        "progress_notes": [],
        "artifacts": {
            "prd": {"path": "prd.md", "approved_at": None, "approved_by": None},
            "design": {"path": "design.md", "approved_at": None, "approved_by": None},
            "implement": {"path": "implement.md", "approved_at": None, "approved_by": None},
        },
        "verification": {
            "status": "pending", "by": None, "at": None,
            "notes": None, "submitted_session": None, "executor": "manual",
            "checks_mode": "deterministic", "checks_degrade_reason": None,
            "checks": [], "check_results": [], "failure_kind": None,
            "capability_snapshot": None, "manual_review": None,
        },
        "history": [],
    }
    # FR-16：自动关联全局项目规范（tasks/specs/*.md），--spec 可显式挑选
    specs_dir = tasks_dir(cfg) / "specs"
    if args.spec is not None:
        data["meta"]["specs"] = args.spec
    elif specs_dir.exists():
        data["meta"]["specs"] = sorted(p.name for p in specs_dir.glob("*.md"))
    add_history(data, None, "planning", args.owner or "agent", "创建任务")
    save_task(cfg, task_id, data)
    # 活跃指针与会话绑定同源写入：建子任务时停留在父任务，批量拆分后不落到最后一个子任务
    active_target = parent or task_id
    write_active(cfg, active_target)
    write_binding(cfg, session_key(args), active_target)
    suffix = f"（同日同名冲突，已追加序号：{slug}）" if n > 1 else ""
    if parent:
        print(f"任务已创建：{task_id}{suffix}")
        print(f"活跃指针与会话绑定保持在父任务：{parent}（操作本子任务请加 --task {task_id}）")
    else:
        print(f"任务已创建并设为活跃：{task_id}{suffix}")
    print(f"目录：{tdir}")
    if data["meta"].get("specs"):
        print(f"已关联项目规范：{', '.join(data['meta']['specs'])}（tasks/specs/，可在 meta.specs 调整）")
    elif not specs_dir.exists() and not (repo_root(cfg) / "docs" / "agent-resources" / "conventions").exists():
        print("未检测到规范目录（tasks/specs/ 与 docs/agent-resources/conventions/ 均不存在），"
              "before-dev 将降级为无规范可定位")
    print(degrade_copy("初始状态：planning。下一步：直接描述需求，或 /aof-brainstorm 开始打磨，然后编制 prd.md", cfg))


def cmd_approve(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.actor = args.actor or developer_name()
    kind = args.kind
    st = data["status"]
    approve_hint = None
    if kind not in ALLOWED_APPROVE_STATES:
        raise AofError(f"未知确认对象：{kind}（应为 prd/design/implement）")
    allowed = ALLOWED_APPROVE_STATES[kind]
    if st not in allowed:
        steps = rollback_path(st, APPROVE_STATE[kind]) if st in aof_rules.ORDER else []
        hint = ""
        if steps:
            cmds = "；".join(f'python .aof/scripts/task.py set {s} --note "<原因>"'
                            for s in steps)
            hint = f"。如需修订 {kind}.md，请先回退：{cmds}"
        raise AofError(f"确认 {kind} 要求状态 {' 或 '.join(allowed)}，当前 {st}{hint}")
    # 阶段边界（FR-43）：前置文档存在未复核漂移时拒绝下游确认，提示回退而非告警
    drifted = prereq_drifted(data, cfg, task_id, APPROVE_PREREQS[kind])
    if drifted:
        raise AofError(degrade_copy(phase_boundary_error(drifted, st, "approve"), cfg))
    if kind == "implement" and not data["artifacts"]["design"].get("approved_at"):
        raise AofError(degrade_copy("design.md 尚未确认，先执行 /aof-approve design", cfg))
    if kind == "implement":
        # 确定性检查门禁前移（FR-29）：未声明检查时不得确认实现计划，避免 B3 类漏检
        blocked = checks_gate_blocked(data["verification"])
        if blocked:
            raise AofError(f"{blocked}。{CHECKS_BLOCK_HINT}")
        # 声明一致性告警（E-03）：§7.1 声明与注册不一致时 stderr 提示，不阻断；回退后重新确认同样经过
        for warn in checks_consistency_warnings(cfg, task_id, data):
            print(warn, file=sys.stderr)
    require_doc(cfg, task_id, f"{kind}.md")
    # 锚点可达性告警（E-02）：确认 prd/design 时检查文档内 file:line 锚点并回显实际行内容，
    # 仅提示不阻断；回退后重新确认（kind=prd/design）同样经过
    if kind in ("prd", "design"):
        for warn in anchor_reachability_warnings(cfg, task_id, kind):
            print(warn, file=sys.stderr)
    if kind == "prd":
        approve_artifact(cfg, task_id, data, "prd", args.actor)
        change_status(cfg, task_id, data, "designing", args.actor, "确认 PRD（prd.md）")
    elif kind == "design":
        approve_artifact(cfg, task_id, data, "design", args.actor)
        add_history(data, st, st, args.actor, "确认设计文档（design.md），停留 designing")
    else:
        approve_artifact(cfg, task_id, data, "implement", args.actor)
        change_status(cfg, task_id, data, "implementing", args.actor, "确认实现计划（implement.md）")
        approve_hint = ("已进入 implementing：按 implement.md「必读检查单」读取规范，"
                        "完成后执行 python .aof/scripts/task.py spec-read 留痕")
    save_task(cfg, task_id, data)
    print(status_block(cfg, task_id, load_task(cfg, task_id),
                       extra_lines=[approve_hint] if approve_hint else None))


def cmd_submit(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.actor = args.actor or developer_name()
    if data["status"] != "implementing":
        raise AofError(f"送检要求状态 implementing，当前 {data['status']}")
    # 阶段边界（FR-43）：验收基准（prd/design）确认后被修订须先回退修订；implement.md 不阻断
    drifted = submit_drift_gate(data, cfg, task_id)
    if drifted:
        raise AofError(phase_boundary_error(drifted, data["status"], "submit"))
    blocked = checks_gate_blocked(data["verification"])
    if blocked:
        raise AofError(f"{blocked}。{CHECKS_BLOCK_HINT}")
    # 声明一致性告警（E-03）：implementing 期 checks 仍可 add/clear（漂移窗口），送检时点复核
    for warn in checks_consistency_warnings(cfg, task_id, data):
        print(warn, file=sys.stderr)
    data["verification"]["submitted_session"] = session_key(args)
    snapshot = capability_snapshot(data)
    data["verification"]["capability_snapshot"] = snapshot
    degraded_count = len(snapshot["degraded"]) + len(snapshot["runtime"])
    change_status(cfg, task_id, data, "checking", args.actor,
                  f"送检（能力降级 {degraded_count} 项），等待独立验收")
    save_task(cfg, task_id, data)
    print(status_block(cfg, task_id, load_task(cfg, task_id)))
    print(degrade_copy(f"\n>>> 已送检（checking）：{CHECK_HINT} <<<", cfg))


def cmd_verify(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.by = args.by or developer_name()
    if data["status"] != "checking":
        raise AofError(degrade_copy(f"验收要求状态 checking，当前 {data['status']}（先执行 /aof-check 送检）", cfg))
    # 失败分类校验（FR-30）：failed 必填且须属五类；env-blocked 强制置 blocked
    kind_err = failure_kind_error(args.result, args.failure_kind, args.to)
    if kind_err:
        # failure_kind_error 是纯函数（unittest 覆盖），分级改写留在持 cfg 的调用点
        raise AofError(degrade_copy(kind_err, cfg))
    kind = normalize_failure_kind(args.failure_kind)
    # 同会话验收检查（FR-10：M1 默认 warn，可配置 block/off）；子 agent 执行器视为独立上下文，跳过
    mode = cfg.get("verification", {}).get("same_session", "warn")
    sub = data["verification"].get("submitted_session")
    cur = session_key(args)
    if args.executor != "subagent" and mode != "off" and sub and cur and sub == cur:
        msg = "送检与验收在同一会话，违反独立验收约束"
        if mode == "block":
            raise AofError(degrade_copy(f"{msg}（same_session=block，已阻断；请在新会话执行 /aof-check passed|failed）", cfg))
        print(degrade_copy(f"警告: {msg}（建议新会话执行 /aof-check passed|failed；当前为 warn 模式）", cfg), file=sys.stderr)
    v = data["verification"]
    # 人工复核门禁（N5）：人工验收通过必须带逐条复核记录，缺复核不得转 done
    if args.result == "passed" and args.executor == "manual":
        review_file = getattr(args, "review_file", None)
        if not review_file:
            raise AofError("人工验收必须提供逐条复核记录：verify passed --executor manual "
                           "--review-file <路径>（缺复核不得转 done）")
        v["manual_review"] = load_manual_review(review_file)
    v["by"] = args.by or "unknown"
    v["at"] = now_iso()
    v["executor"] = args.executor
    if args.result == "passed":
        # 子任务门禁（FR-24）：父任务存在未完成子任务时默认阻断，避免父任务被子任务未开工却记为 done
        pending = [r for r in task_records(cfg) if r["parent"] == task_id and r["status"] != "done"]
        if pending:
            detail = "、".join(f"{r['id']}（{r['status']}）" for r in pending)
            gate = cfg.get("verification", {}).get("children_gate", "block")
            if gate == "block":
                raise AofError(f"父任务存在未完成子任务，不能记为 done：{detail}；"
                               "先完成子任务，或把 verification.children_gate 设为 warn 仅告警")
            print(f"警告: 父任务存在未完成子任务：{detail}", file=sys.stderr)
        # semantic-only 为显式降级，跳过确定性门禁；其余模式要求结果覆盖全部必需检查
        if (v.get("checks_mode") or "deterministic") != "semantic-only":
            gap = checks_coverage_gap(v)
            if gap:
                raise AofError("确定性检查未覆盖或退出码不符：" + "、".join(gap)
                               + "；先逐条执行 checks 并执行 check-result 落盘")
        v["status"] = "passed"
        v["notes"] = args.notes or ""
        change_status(cfg, task_id, data, "done", v["by"], "验收通过")
    else:
        if not args.notes:
            raise AofError('验收失败必须填写原因：--notes "<失败原因>"')
        v["status"] = "failed"
        v["notes"] = args.notes
        v["failure_kind"] = kind
        to = "blocked" if args.to == "blocked" else "implementing"
        change_status(cfg, task_id, data, to, v["by"], f"验收失败：{args.notes}",
                      failure_kind=kind)
    save_task(cfg, task_id, data)
    print(status_block(cfg, task_id, load_task(cfg, task_id)))


def cmd_checks(args, cfg):
    """声明与查看确定性检查清单（FR-29）；声明仅限 designing/implementing。"""
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.actor = args.actor or developer_name()
    v = data.setdefault("verification", {})
    action = args.action
    if action == "list":
        view = checks_view(data)
        if args.json:
            print(json.dumps(view, ensure_ascii=False, indent=2))
            return
        line = f"确定性检查：{view['mode']}"
        if view["degrade_reason"]:
            line += f"（降级原因：{view['degrade_reason']}）"
        print(line)
        if not view["checks"]:
            print("检查项：（空）")
        for c in view["checks"]:
            req = "必需" if c.get("required", True) else "可选"
            print(f"  - {c.get('id')}｜{req}｜预期 {c.get('expect')}｜{c.get('command')}")
            if c.get("desc"):
                print(f"      {c['desc']}")
        for r in view["results"]:
            print(f"  结果 {r.get('id')}：exit={r.get('exit_code')} at={r.get('at')}")
        return
    if data["status"] not in ("designing", "implementing"):
        raise AofError(f"声明确定性检查仅允许 designing/implementing，当前 {data['status']}")
    if action == "add":
        cid = (args.id or "").strip()
        command = (args.command or "").strip()
        if not cid or not command:
            raise AofError("checks add 需要 --id 与 --command")
        item = {"id": cid, "desc": args.desc or "", "command": command,
                "expect": (args.expect or "exit=0").strip(), "required": not args.optional}
        v["checks"] = [c for c in (v.get("checks") or []) if c.get("id") != cid] + [item]
        v.setdefault("checks_mode", "deterministic")
        save_task(cfg, task_id, data)
        print(f"已声明检查项：{cid}（{item['expect']}）")
        return
    if action == "clear":
        v["checks"] = []
        v["check_results"] = []
        save_task(cfg, task_id, data)
        print("已清空确定性检查与历史结果")
        return
    if action == "mode":
        mode = (args.value or "").strip()
        if mode not in CHECKS_MODES:
            raise AofError(f"未知模式：{mode or '（空）'}（应为 {'/'.join(CHECKS_MODES)}）")
        reason = (args.reason or "").strip()
        if mode == "semantic-only" and not reason:
            raise AofError('semantic-only 必须填写原因：--reason "<为何无法声明确定性检查>"')
        v["checks_mode"] = mode
        v["checks_degrade_reason"] = reason or None
        save_task(cfg, task_id, data)
        print(f"确定性检查模式：{mode}" + (f"（原因：{reason}）" if reason else ""))
        return
    raise AofError(f"未知 checks 动作：{action}（应为 list/add/clear/mode）")


def cmd_check_result(args, cfg):
    """回传单条确定性检查结果（FR-29）；仅 checking 可写，由 /aof-check 执行后调用。"""
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    if data["status"] != "checking":
        raise AofError(f"check-result 仅允许 checking，当前 {data['status']}")
    v = data.setdefault("verification", {})
    known = {c.get("id") for c in (v.get("checks") or [])}
    if args.id not in known:
        raise AofError(f"未声明的检查项：{args.id}（先用 checks list 查看）")
    rec = {"id": args.id, "exit_code": args.exit_code, "at": now_iso(), "note": args.note}
    v["check_results"] = [r for r in (v.get("check_results") or []) if r.get("id") != args.id] + [rec]
    save_task(cfg, task_id, data)
    print(f"已记录检查结果：{args.id} exit={args.exit_code}")


def cmd_status(args, cfg):
    json_mode = getattr(args, "json", False)
    task_id = resolve_task(cfg, args, allow_none=True)
    if not task_id:
        if json_mode:
            aof_contract.emit(aof_contract.envelope("ok", data={"id": None, "next_actions": []}))
            return
        print_no_active_summary(cfg)
        return
    data = load_task(cfg, task_id)
    if json_mode:
        aof_contract.emit(aof_contract.envelope("ok", data=status_payload(cfg, task_id, data)))
        return
    summary = children_summary(cfg, task_id)
    print(status_block(cfg, task_id, data, [summary] if summary else None))
    key = session_key(args)
    if key:
        bound = read_binding(cfg, key)
        active = read_active(cfg)
        if bound != active:
            print(f"会话绑定：{bound or '（无）'}｜默认指针：{active or '（无）'}")


def cmd_set(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.actor = args.actor or developer_name()
    if args.force and not args.note:
        raise AofError('--force 跳步必须填写原因：--note "<原因>"')
    change_status(cfg, task_id, data, args.status, args.actor, args.note, force=args.force)
    save_task(cfg, task_id, data)
    print(degrade_copy("提示：优先使用 /aof-approve、/aof-check 完成流转（含文档校验）", cfg))
    print(status_block(cfg, task_id, load_task(cfg, task_id)))


def parse_implement_files(text):
    """解析 implement.md 文本「涉及文件列表」，返回文件路径列表；无节或无条目返回空列表。"""
    files, in_section = [], False
    for line in text.splitlines():
        if line.startswith("## "):
            in_section = "涉及文件" in line
            continue
        m = re.search(r"`([^`]+)`", line)
        if in_section and line.strip().startswith(("-", "*")) and m:
            files.append(m.group(1))
    return files


def implement_files(cfg, task_id):
    """从 implement.md「涉及文件列表」提取文件路径；文件缺失或无条目时返回空列表。"""
    impl = tasks_dir(cfg) / task_id / "implement.md"
    if not impl.exists():
        return []
    return parse_implement_files(impl.read_text(encoding="utf-8"))


# region: design-decl-check — design.md §7.1 声明一致性比对（E-03）
# 只告警不阻断：阻断类门禁仍只读 task.json（ADR-0021），本节为告警类检查读文档内容的边界（ADR-0026）。



def _design_checks_split_row(row):
    """按 "|" 切分表格行；先以占位符保护转义的 \\|，切分后还原为 | 并去除单元格首尾空白。"""
    protected = row.replace("\\|", "\x00")
    return [c.strip().replace("\x00", "|") for c in protected.strip().strip("|").split("|")]


def _design_checks_is_separator(cells):
    """判定表格分隔行（| --- | 样式）；semantic-only 行（| — | — | 仅语义验收 | 否 |）不匹配。"""
    return bool(cells) and all(
        re.fullmatch(r":?-{3,}:?", c) or c in ("—", "-") for c in cells)


def parse_design_checks(text):
    """解析 design.md 文本 §7.1 确定性验证清单表格，返回 (声明检查项 id 列表, 定位状态)。

    status 取值："ok"（表格已解析，ids 可为空）/ "no_section"（未找到 7.1 标题）/
    "no_table"（标题后无表格或表头列序不符）。解析规则与 /aof-approve 确认 implement
    步骤的成文规则一致，按表格行结构特征提取条目（约定 docs-derived-list-assertion）：
    含「7.1」的标题行 → 扫描至下一个标题行 → 首个以"|"开头的行块为表格 → 表头按
    「检查项/命令/预期/强制」关键词顺序匹配 → 数据行首列去反引号、\\| 还原为 |；
    跳过分隔行、占位行（首列 <id>）与 semantic-only 行（首列 —）；重复 id 按首现位置去重。
    """
    lines = text.splitlines()
    start = None
    for i, line in enumerate(lines):
        if line.startswith("#") and aof_common.DESIGN_CHECKS_HEADING_RE.match(line):
            start = i + 1
            break
    if start is None:
        return [], "no_section"
    rows = []
    for line in lines[start:]:
        if line.startswith("#"):
            break
        if line.strip().startswith("|"):
            rows.append(line.strip())
    if len(rows) < 2:
        return [], "no_table"
    header = _design_checks_split_row(rows[0])
    keys = ("检查项", "命令", "预期", "强制")
    if len(header) < 4 or any(k not in header[j] for j, k in enumerate(keys)):
        return [], "no_table"
    ids, seen = [], set()
    for row in rows[1:]:
        cells = _design_checks_split_row(row)
        if _design_checks_is_separator(cells):
            continue
        cid = cells[0].strip("`") if cells else ""
        if not cid or cid == "<id>" or cid in ("—", "-"):
            continue
        if cid not in seen:
            seen.add(cid)
            ids.append(cid)
    return ids, "ok"


def checks_consistency_warnings(cfg, task_id, data):
    """比对 design.md §7.1 声明与 verification.checks 注册 id 集合（E-03），返回 stderr 告警文案列表。

    空列表 = 一致或无需比对（semantic-only 降级、design.md 缺失——后者由 require_doc 与
    sha256 漂移检测独立兜底）。调用点位于 checks_gate_blocked 通过之后，checks 非空由门禁保证。
    告警仅提示不阻断，文案附可执行出口（约定 process-prompt-constraint-binding）。
    双向差：未注册（声明有注册无）与未声明（注册有声明无）分别列出，均保留原序。
    """
    v = data.get("verification") or {}
    if (v.get("checks_mode") or "deterministic") == "semantic-only":
        return []
    design = tasks_dir(cfg) / task_id / "design.md"
    if not design.exists():
        return []
    ids, status = parse_design_checks(design.read_text(encoding="utf-8"))
    if status != "ok":
        return ["警告: 未能从 design.md 定位 7.1 确定性验证清单，跳过声明一致性比对"
                "（处置：检查 design.md 第 7.1 节是否存在且符合模板四列格式）"]
    registered = [str(c.get("id") or "") for c in (v.get("checks") or [])]
    registered_set = set(registered)
    declared_set = set(ids)
    unregistered = [i for i in ids if i not in registered_set]
    undeclared = [r for r in registered if r not in declared_set]
    if not unregistered and not undeclared:
        return []
    parts = []
    if unregistered:
        parts.append(f"未注册 [{', '.join(unregistered)}]")
    if undeclared:
        parts.append(f"未声明 [{', '.join(undeclared)}]")
    return [f"警告: design.md 第 7.1 节声明检查与已注册检查项不一致："
            f"{'；'.join(parts)}。{CHECKS_CONSISTENCY_HINT}"]


# region: anchor-warning — 文档锚点可达性告警（E-02）
# 只告警不阻断：告警类检查可读文档内容的边界见 ADR-0026；数据文件行号锚点的字段路径口径
# 见约定 process-design-behavior-anchors 规则 4。

ANCHOR_ECHO_MAX_LINES = 5
ANCHOR_ECHO_MAX_WIDTH = 120
ANCHOR_WARN_MAX_ITEMS = 10
ANCHOR_WARN_HINT = "处置：核实锚点、回退到对应阶段修订文档后重新确认（本告警仅提示不阻断）"
ANCHOR_DATA_FILE_HINT = ("（提示: 数据文件按 process-design-behavior-anchors 规则 4 "
                         "建议写字段路径，确需行号须标注取数时点）")
ANCHOR_REASONS = {
    "bad_path": "仓外路径不参与检查",
    "missing": "文件不存在",
    "reversed": "区间倒序",
}


def parse_doc_anchors(text):
    """解析文档文本中反引号包裹的「路径:行号」「路径:行号-行号」锚点（E-02），返回锚点列表。

    每项 {raw, path, line_start, line_end}，同一锚点原文按首现位置去重。识别口径：path 字符
    集排除空白、反引号、表格分隔符与括号引号；path 须含 "." 或 "/"（文件特征）；排除含
    "://" 的 URL；行号为正整数，区间端缺省时与起点相同。其余形态（命令、grep 模式等）不产
    生条目；无锚点返回空列表（静默——验收标准证据形态多样，无锚点不算异常）。
    """
    anchors, seen = [], set()
    for m in aof_common.ANCHOR_RE.finditer(text):
        path = m.group(1)
        if ("." not in path and "/" not in path) or "://" in path:
            continue
        raw = m.group(0)
        if raw in seen:
            continue
        seen.add(raw)
        anchors.append({"raw": raw, "path": path, "line_start": int(m.group(2)),
                        "line_end": int(m.group(3)) if m.group(3) else int(m.group(2))})
    return anchors


def classify_anchor(anchor, repo_lines, docdir_lines):
    """判定单个锚点的可达性，返回 {verdict, echo_lines, total_lines, is_data_file}（纯函数）。

    入参为调用方读文件所得：repo_lines 与 docdir_lines 分别是仓根与文档目录两个候选位置的行
    列表，文件不存在或不可解码时为 None。verdict 判序：bad_path（绝对路径或含 ".." 段，拒绝
    读取仓外文件）→ missing（两处均不存在）→ reversed（start > end）→ out_of_range（行号
    超界或为 0）→ ok（echo_lines 为该区间实际行内容，供「行号可达但内容错位」类错误对照，
    E-02 原始案例即属此类，纯可达性检查防不了）。
    """
    path = Path(anchor["path"])
    is_data_file = anchor["path"].endswith(".json")
    if path.is_absolute() or ".." in path.parts:
        verdict, echo, total = "bad_path", [], 0
    else:
        lines = repo_lines if repo_lines is not None else docdir_lines
        if lines is None:
            verdict, echo, total = "missing", [], 0
        else:
            total = len(lines)
            start, end = anchor["line_start"], anchor["line_end"]
            if start > end:
                verdict, echo = "reversed", []
            elif start < 1 or end > total:
                verdict, echo = "out_of_range", []
            else:
                verdict, echo = "ok", lines[start - 1:end]
    return {**anchor, "verdict": verdict, "echo_lines": echo, "total_lines": total,
            "is_data_file": is_data_file}


def _anchor_echo_text(result):
    """把单个可达锚点的回显拼为提示文案：行内容截断与区间截断的定值见模块常量。"""
    lines, start = result["echo_lines"], result["line_start"]
    shown = []
    for i, text in enumerate(lines[:ANCHOR_ECHO_MAX_LINES]):
        if len(text) > ANCHOR_ECHO_MAX_WIDTH:
            text = text[:ANCHOR_ECHO_MAX_WIDTH] + "…"
        shown.append(f"{start + i}: {text}")
    body = "\n".join(shown)
    if len(lines) > ANCHOR_ECHO_MAX_LINES:
        body += f"\n…（区间共 {len(lines)} 行，已截断）"
    hint = ANCHOR_DATA_FILE_HINT if result["is_data_file"] else ""
    return f"提示: 锚点 {result['raw']} 处实际内容：\n{body}{hint}"


def format_anchor_warnings(results):
    """把 classify_anchor 结果列表拼为 stderr 文案列表（纯函数）。

    不可达锚点为「警告」（附处置出口），最多列 ANCHOR_WARN_MAX_ITEMS 条、溢出汇总计数；可达
    锚点为「提示」（实际行内容回显，供确认时对照声称内容）。两组各自保持文档顺序，警告在前。
    """
    warns, echoes = [], []
    for r in results:
        if r["verdict"] == "ok":
            echoes.append(_anchor_echo_text(r))
        else:
            reason = (f"行号超界（文件共 {r['total_lines']} 行）"
                      if r["verdict"] == "out_of_range" else ANCHOR_REASONS[r["verdict"]])
            warns.append(f"警告: 锚点不可达 {r['raw']}（{reason}）"
                         f"{ANCHOR_DATA_FILE_HINT if r['is_data_file'] else ''}。{ANCHOR_WARN_HINT}")
    out = list(warns[:ANCHOR_WARN_MAX_ITEMS])
    if len(warns) > ANCHOR_WARN_MAX_ITEMS:
        out.append(f"另有 {len(warns) - ANCHOR_WARN_MAX_ITEMS} 个不可达锚点未列出")
    out.extend(echoes)
    return out


def _read_lines(path):
    """读取文件行列表；不存在、目录或不可解码时返回 None（调用方据此判 missing）。"""
    try:
        return path.read_text(encoding="utf-8").splitlines()
    except (OSError, UnicodeDecodeError, ValueError):
        return None


def anchor_reachability_warnings(cfg, task_id, kind):
    """检查 prd.md/design.md 中 file:line 锚点的可达性（E-02），返回 stderr 文案列表。

    空列表 = 文档缺失（由 require_doc 独立兜底）或无锚点（静默）。路径基准按仓库书写惯例以
    仓根优先解析，不存在回退文档目录；绝对路径与含 ".." 段按 bad_path 拒绝读取。告警仅提示
    不阻断、不落盘、不改退出码（ADR-0026 告警类边界）；调用点在 cmd_approve 的 kind ∈
    {prd, design} 分支，初次确认与回退后重新确认均覆盖。
    """
    doc = tasks_dir(cfg) / task_id / f"{kind}.md"
    if not doc.exists():
        return []
    anchors = parse_doc_anchors(doc.read_text(encoding="utf-8"))
    if not anchors:
        return []
    root = repo_root(cfg)
    docdir = tasks_dir(cfg) / task_id
    results = []
    for a in anchors:
        p = Path(a["path"])
        outside = p.is_absolute() or ".." in p.parts
        repo_lines = None if outside else _read_lines(root / p)
        docdir_lines = None if (outside or repo_lines is not None) else _read_lines(docdir / p)
        results.append(classify_anchor(a, repo_lines, docdir_lines))
    return format_anchor_warnings(results)


def cmd_context(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    impl = tasks_dir(cfg) / task_id / "implement.md"
    if not impl.exists():
        raise AofError("implement.md 不存在，无法生成上下文清单")
    files = implement_files(cfg, task_id)
    if not files:
        raise AofError('implement.md「涉及文件列表」未解析到文件（条目格式：- `path/to/file`）')
    print("建议注入上下文（来自 implement.md 涉及文件清单，编辑该清单即可调整）：")
    for f in files:
        print(f"  {f}" + ("" if Path(f).exists() else "  [缺失]"))
    specs = data.get("meta", {}).get("specs") or []
    if specs:
        print("项目规范（meta.specs 关联，tasks/specs/）：")
        for s in specs:
            p = tasks_dir(cfg) / "specs" / s
            print(f"  {p}" + ("" if p.exists() else "  [缺失]"))


def archive_task(cfg, task_id):
    """移动任务目录至 tasks/archive/<YYYY-MM>/ 并清理活跃指针，返回目标路径。"""
    month = datetime.now().strftime("%Y-%m")
    dst = tasks_dir(cfg) / aof_common.ARCHIVE_DIR / month / task_id
    if dst.exists():
        raise AofError(f"归档目标已存在：{dst}")
    dst.parent.mkdir(parents=True, exist_ok=True)
    shutil.move(str(tasks_dir(cfg) / task_id), str(dst))
    if read_active(cfg) == task_id:
        active_file(cfg).unlink()
    return dst


def cmd_archive(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    if data["status"] != "done":
        raise AofError("仅 done 任务可归档")
    dst = archive_task(cfg, task_id)
    print(f"已归档：{dst}")


DISCARDABLE = {"planning", "blocked"}


def cmd_discard(args, cfg):
    """作废未开工任务：打 discarded 标记后归档，并摘除活跃指针与会话绑定。

    仅接受 planning / blocked——已开工的任务应走 finish，避免把已产生改动的任务
    当作「从未发生」；归档而非删除，保留可追溯。
    """
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    status = data["status"]
    if status not in DISCARDABLE:
        raise AofError(
            f"仅 planning / blocked 任务可作废；当前状态 {status}。"
            "已完成任务请用 finish，进行中任务请先 set 回退或直接 finish。")
    actor = args.actor or developer_name() or "agent"
    data["discarded"] = True
    data["discarded_at"] = now_iso()
    data["discarded_reason"] = args.note
    note = f"作废归档：{args.note}" if args.note else "作废归档"
    # 作废不改变流转语义，from == to 记录既表达事件又避免引入六状态机之外的值
    add_history(data, status, status, actor, note)
    save_task(cfg, task_id, data)
    dst = archive_task(cfg, task_id)
    cleared = clear_bindings_for_task(cfg, task_id)
    print(f"已作废归档：{dst}")
    if cleared:
        print(f"已清理会话绑定：{cleared} 个")
    print(degrade_copy("下一步：如需继续同一议题，直接描述需求或 /aof-brainstorm（任务 id 不可复用）", cfg))


# region: archive-finish — 归档收口（FR-01~FR-03）

def _posix(path):
    return str(path).replace("\\", "/")


def _git(*argv):
    """执行只读 git 命令；git 缺失、非仓库或命令失败时返回 None（不抛异常）。"""
    try:
        p = subprocess.run(["git", *argv], capture_output=True, text=True,
                           encoding="utf-8", errors="replace")
    except (OSError, ValueError):
        return None
    return p.stdout if p.returncode == 0 else None


def git_snapshot(scope, since=None):
    """返回 {"dirty": [...], "commits": [...]}；git 不可用时返回 None。

    dirty 走 `status --porcelain -uall -z`：-z 不加引号，规避 Windows 下
    core.quotepath 对非 ASCII 路径的转义；-uall 逐个列出未跟踪目录内的文件，
    否则新建目录会被折叠为单条 `?? <dir>/`，与清单里的文件路径无法比对。
    重命名/复制记录（X 为 R 或 C）之后紧跟一条旧路径记录，需一并消费。
    commits 以 since（ISO 8601，通常取 task.json 的 created_at）开时间窗，
    只采任务开始后的提交，避免 scope 覆盖的文件把历史提交混进关联提交。
    """
    if _git("rev-parse", "--is-inside-work-tree") is None:
        return None
    raw = _git("status", "--porcelain", "-uall", "-z")
    if raw is None:
        return None
    parts, dirty, i = raw.split("\0"), [], 0
    while i < len(parts):
        rec = parts[i]
        i += 1
        if len(rec) < 4:
            continue
        xy, path = rec[:2], rec[3:]
        dirty.append(_posix(path))
        if xy[0] in "RC" and i < len(parts):
            dirty.append(_posix(parts[i]))
            i += 1
    log_args = ["log", "--format=%h", "-n", "5"]
    if since:
        log_args += [f"--since={since}"]
    if scope:
        log_args += ["--", *scope]
    commits = [c.strip() for c in (_git(*log_args) or "").splitlines() if c.strip()]
    return {"dirty": dirty, "commits": commits}


def _in_scope(path, scope):
    """路径是否命中 implement.md 文件清单：条目以 / 结尾按目录前缀匹配，否则完全相等。"""
    for s in scope:
        s = _posix(s).strip()
        while s.startswith("./"):
            s = s[2:]
        if not s:
            continue
        if s.endswith("/"):
            if path.startswith(s):
                return True
        elif path == s:
            return True
    return False


def _dirty_hits(path, scope):
    """脏路径是否属于本任务：目录条目（以 / 结尾）按前缀匹配清单内文件。

    -uall 生效时未跟踪文件逐个列出，此分支只作防御——个别 git 版本或配置
    仍可能返回折叠目录条目，不能因此漏判。
    """
    if path.endswith("/"):
        return any(_posix(s).strip().startswith(path) for s in scope if _posix(s).strip())
    return _in_scope(path, scope)


def _git_proc(*argv):
    """执行 git 命令并返回 CompletedProcess；git 缺失时返回 None（不抛异常）。"""
    try:
        return subprocess.run(["git", *argv], capture_output=True, text=True,
                              encoding="utf-8", errors="replace")
    except (OSError, ValueError):
        return None


def _z_paths(raw):
    return [_posix(p) for p in (raw or "").split("\0") if p]


def archived_task_dir(cfg, task_id):
    """在 tasks/archive/<YYYY-MM>/ 下定位已归档任务目录；零匹配或多匹配均报错。"""
    if (not task_id or task_id in (".", "..") or "/" in task_id or "\\" in task_id
            or any(c in task_id for c in "*?[")):
        raise AofError(f"非法任务 id：{task_id}")
    root = tasks_dir(cfg) / aof_common.ARCHIVE_DIR
    matches = (sorted(p for p in root.glob(f"*/{task_id}") if (p / "task.json").exists())
               if root.exists() else [])
    if not matches:
        raise AofError(f"未找到已归档任务：{task_id}（先执行 finish 归档）")
    if len(matches) > 1:
        raise AofError("同名任务存在多个归档目录，请手工确认：\n  "
                       + "\n  ".join(_posix(m) for m in matches))
    return matches[0]


def cmd_commit_state(args, cfg):
    """提交已归档任务的归档结果；只暂存搬迁前后路径，不触碰其他任务与已暂存内容。"""
    ids, seen = [], set()
    for tid in args.task_ids:
        if tid not in seen:
            seen.add(tid)
            ids.append(tid)
    paths = []
    for tid in ids:
        dst = archived_task_dir(cfg, tid)
        old = _posix(tasks_dir(cfg) / tid)
        # 任务目录若从未入库，搬迁后旧路径不存在也无删除可暂存；
        # 直接传给 git add 会触发 pathspec did not match 而失败。
        if (tasks_dir(cfg) / tid).exists() or _git("ls-files", "--error-unmatch", "--", old) is not None:
            paths.append(old)
        paths.append(_posix(dst))
    # tasks/.gitignore 属安装生成的固定产品文件，随收口提交入库，
    # 否则收口后始终以未跟踪状态残留（2026-11-06 交付演练 E-01）；
    # 无变化时 git add 为 no-op，不影响既有降级路径。
    tasks_gitignore = tasks_dir(cfg) / ".gitignore"
    if tasks_gitignore.exists():
        paths.append(_posix(tasks_gitignore))
    if _git("rev-parse", "--is-inside-work-tree") is None:
        print("提示: git 不可用或当前目录不是 git 仓库，已跳过自动状态提交", file=sys.stderr)
        return
    ignored = [p for p in paths if _git("check-ignore", "-q", p) is not None]
    if ignored:
        print("提示: 以下路径被 .gitignore 排除，已跳过自动状态提交：", file=sys.stderr)
        for p in ignored:
            print(f"  {p}", file=sys.stderr)
        return
    add = _git_proc("add", "-A", "--", *paths)
    if add is None or add.returncode != 0:
        detail = "git 不可用" if add is None else (add.stderr.strip() or add.stdout.strip())
        raise AofError("暂存失败：\n  " + detail.replace("\n", "\n  "))
    staged = _z_paths(_git("diff", "--cached", "--name-only", "-z", "--", *paths))
    if not staged:
        print("提示: 本任务归档结果没有可提交的变更，已跳过", file=sys.stderr)
        return
    msg = "chore(task): 归档 " + "、".join(ids)
    com = _git_proc("commit", "-m", msg, "--", *paths)
    if com is None or com.returncode != 0:
        detail = "git 不可用" if com is None else (com.stderr.strip() or com.stdout.strip())
        raise AofError("自动状态提交失败（归档已保留）：\n  " + detail.replace("\n", "\n  ")
                       + f"\n手工补提交：python .aof/scripts/task.py commit-state {' '.join(ids)}")
    head = (_git("log", "-1", "--format=%h") or "").strip()
    print(f"已提交状态：{'、'.join(ids)}")
    print(f"提交：{head} {msg}")
    print("暂存清单：")
    for p in staged:
        print(f"  {p}")


def journal_entry(task_id, data, snapshot, dst_rel, actor):
    """生成 journal 的一节：确定性字段由脚本写，两节正文留给 agent 补写。"""
    v = data.get("verification") or {}
    if v.get("status") == "passed":
        status_line = f"done（验收通过于 {v.get('at') or '无记录'}，by {v.get('by') or 'unknown'}）"
    else:
        status_line = "done"
    if snapshot is None:
        commits = "（git 不可用，未记录）"
    else:
        commits = "、".join(f"`{c}`" for c in snapshot["commits"]) or "（未找到关联提交）"
    return "\n".join([
        f"## {now_iso()} 归档收口", "",
        f"- 操作人：{actor}",
        f"- 任务：{task_id} {data.get('title', '')}",
        f"- 状态：{status_line}",
        f"- 关联提交：{commits}",
        f"- 归档位置：{dst_rel}", "",
        "### 本次做了什么", "", "（待补写）", "",
        "### 遗留项", "", "（待补写）",
    ])


def append_journal(cfg, task_id, entry, title=None):
    """向任务目录的 journal.md 追加一节；不存在则新建并写一级标题。原子替换写入。"""
    p = tasks_dir(cfg) / task_id / "journal.md"
    if p.exists():
        body = p.read_text(encoding="utf-8")
        if body and not body.endswith("\n"):
            body += "\n"
    else:
        body = f"# 会话日志：{title or task_id}\n"
    body += "\n" + entry.rstrip() + "\n"
    aof_io.atomic_write_bytes(p, body.encode("utf-8"))
    return p


def _done_tasks(cfg):
    """tasks/ 下全部 done 且未归档的任务，按任务 id 排序。"""
    root = tasks_dir(cfg)
    out = []
    for d in sorted(root.iterdir()):
        if not d.is_dir() or d.name.startswith(".") or d.name in ("specs", aof_common.ARCHIVE_DIR):
            continue
        p = d / "task.json"
        if not p.exists():
            continue
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            print(f"警告: 跳过损坏任务 {d.name}", file=sys.stderr)
            continue
        if data.get("status") == "done":
            out.append((d.name, data))
    return out


def cmd_finish(args, cfg):
    actor = args.actor or developer_name() or "unknown"
    if args.all:
        targets = _done_tasks(cfg)
        if not targets:
            raise AofError("没有已完成且未归档的任务")
    else:
        task_id = pick_task(cfg, args)
        targets = [(task_id, load_task(cfg, task_id))]
    # 阶段一：全量校验，零副作用；任一目标不满足条件即整体不执行
    plans = []
    for task_id, data in targets:
        if data.get("status") != "done":
            raise AofError(f"仅 done 任务可归档收口：{task_id} 当前 {data.get('status')}")
        if not (data.get("meta") or {}).get("distill") and not getattr(args, "skip_distill", False):
            raise AofError(
                f"任务尚未沉淀知识：{task_id}。{finish_flow_hint(cfg)}。\n"
                f"本轮确无可沉淀内容时，先留痕：\n"
                f"  python .aof/scripts/task.py distill --task {task_id} --skipped 0 --reason \"<无沉淀原因>\"\n"
                f"确认跳过检查后归档：\n"
                f"  python .aof/scripts/task.py finish --task {task_id} --skip-distill")
        scope = implement_files(cfg, task_id)
        snapshot = git_snapshot(scope, since=data.get("created_at"))
        blocked, others = [], []
        if snapshot:
            for f in snapshot["dirty"]:
                if f.startswith("tasks/"):
                    continue  # 任务自身文档由收口动作产生，不参与阻断
                (blocked if _dirty_hits(f, scope) else others).append(f)
        if blocked:
            raise AofError("工作区存在本任务未提交改动，先完成提交再归档收口：\n  "
                           + "\n  ".join(blocked))
        plans.append((task_id, data, snapshot, others))
    # 父子关系（FR-05）：父任务收口时不阻断，仅提示未完成子任务
    all_records = task_records(cfg)
    for task_id, data in targets:
        pending = [r for r in all_records
                   if r["parent"] == task_id and r["status"] != "done"]
        if pending:
            detail = "、".join(f"{r['id']}（{r['status']}）" for r in pending)
            print(f"警告: 父任务存在未完成子任务：{detail}", file=sys.stderr)
    # 阶段二：逐条执行
    for task_id, data, snapshot, others in plans:
        if snapshot is None:
            print("提示: git 不可用或当前目录不是 git 仓库，已跳过未提交改动检查与提交记录", file=sys.stderr)
        if others:
            print("提示: 以下改动不在本任务文件清单内，未阻断：", file=sys.stderr)
            for f in others:
                print(f"  {f}", file=sys.stderr)
        month = datetime.now().strftime("%Y-%m")
        dst_rel = _posix(tasks_dir(cfg) / aof_common.ARCHIVE_DIR / month / task_id)
        append_journal(cfg, task_id, journal_entry(task_id, data, snapshot, dst_rel, actor),
                       data.get("title"))
        aof_events.emit("task_archive", root=repo_root(cfg), task_id=task_id,
                        status=data.get("status"), actor=actor,
                        commits=(snapshot["commits"] if snapshot else []), dst=dst_rel)
        dst = archive_task(cfg, task_id)
        clear_bindings_for_task(cfg, task_id)
        print(f"已归档：{dst}")
        print(f"会话日志：{_posix(dst / 'journal.md')}（待补写摘要）")
    if len(plans) > 1:
        print(f"本次归档 {len(plans)} 个任务：{', '.join(p[0] for p in plans)}")
    ids = "、".join(p[0] for p in plans)
    if getattr(args, "no_commit", False):
        tail = f"收口后提交任务状态：/aof-commit --state {ids}"
    else:
        tail = f"补写 journal 后自动提交任务状态：python .aof/scripts/task.py commit-state {ids}"
    # 收口前置校验已阻断 scope 内未提交改动，tasks/ 路径属收口动作自身产物；
    # others（任务外未提交改动）为空且 git 可用时不再提示提交
    # （2026-11-06 交付演练 E-03）；others 非空或 git 不可用（snapshot 为 None）时保留原提示。
    if all(s is not None and not o for _, _, s, o in plans):
        head = "工作区无未提交改动"
    else:
        head = "代码提交请在收口前完成（/aof-commit）"
    print(degrade_copy(f"下一步：{head}；" + tail, cfg))


TRELLIS_MAPPED = {"id", "name", "title", "status", "createdAt", "completedAt",
                  "assignee", "branch"}


def _norm_dt(value):
    try:
        return datetime.fromisoformat(str(value).replace("Z", "+00:00")).astimezone().isoformat(timespec="seconds")
    except (ValueError, TypeError):
        return None


def cmd_migrate(args, cfg):
    src = Path(args.src)
    tj = src / "task.json"
    if not tj.exists():
        raise AofError(f"未找到 {tj}")
    try:
        old = json.loads(tj.read_text(encoding="utf-8"))
    except json.JSONDecodeError:
        raise AofError(f"Trellis task.json 非严格 JSON，需人工处理：{tj}（见迁移手册第 4 节）")
    title = old.get("title") or old.get("name") or src.name
    slug = aof_common.slugify_compact(old.get("name") or title) or "migrated"
    created = _norm_dt(old.get("createdAt")) or now_iso()
    date = created[:10]
    base, n = slug, 1
    while (tasks_dir(cfg) / f"{date}-{slug}").exists():
        n += 1
        slug = f"{base}-{n}"
    task_id = f"{date}-{slug}"
    old_status = old.get("status")
    if old_status == "planning":
        new_status = "planning"
    elif old_status == "completed":
        new_status = "done"
    elif old_status == "in_progress":
        new_status = args.to or "implementing"
    else:
        raise AofError(f"未知 Trellis 状态：{old_status}，请人工处理 {src}")
    tdir = tasks_dir(cfg) / task_id
    tdir.mkdir(parents=True, exist_ok=True)
    copied = set()
    for doc in ("prd.md", "design.md", "implement.md"):
        src_doc = src / doc
        tpl = Path(aof_common.AOF_DIR) / aof_common.TEMPLATES_DIR / doc
        if src_doc.exists():
            shutil.copyfile(src_doc, tdir / doc)
            copied.add(doc)  # 仅真实迁移来的文档可继承确认标记，模板补齐的不算
        elif tpl.exists():
            (tdir / doc).write_text(
                tpl.read_text(encoding="utf-8").replace("{{TITLE}}", title).replace("{{TASK_ID}}", task_id),
                encoding="utf-8")
    # 文档确认标记：随迁移目标状态判定（planning 视为全部未确认；模板补齐的空文档不置确认）
    arts = {}
    for key, doc in (("prd", "prd.md"), ("design", "design.md"), ("implement", "implement.md")):
        approved = new_status != "planning" and doc in copied
        arts[key] = {"path": doc,
                     "approved_at": created if approved else None,
                     "approved_by": "trellis-migrate" if approved else None}
    data = {
        "schema_version": 1,
        "parent": None,
        "id": task_id,
        "slug": slug,
        "title": title,
        "status": new_status,
        "blocked_from": None,
        "created_at": created,
        "updated_at": now_iso(),
        "owner": old.get("assignee"),
        "branch": old.get("branch"),
        "meta": {k: v for k, v in old.items() if k not in TRELLIS_MAPPED},
        "progress_notes": [],
        "artifacts": arts,
        "verification": ({"status": "passed", "by": "trellis-migrate",
                          "at": _norm_dt(old.get("completedAt")) or now_iso(),
                          "notes": "自 Trellis 迁移", "submitted_session": None,
                          "executor": "manual"}
                         if new_status == "done" else
                         {"status": "pending", "by": None, "at": None,
                          "notes": None, "submitted_session": None,
                          "executor": "manual"}),
        "history": [],
    }
    add_history(data, None, new_status, "migrate", f"自 Trellis 迁移（原状态 {old_status}，原目录 {src.name}）")
    save_task(cfg, task_id, data)
    extra = f"，in_progress 已按 --to={args.to} 落位" if old_status == "in_progress" and args.to else ""
    print(f"已迁移：{src.name} -> {task_id}（{new_status}{extra}）")


def cmd_migrate_all(args, cfg):
    root = Path(args.src_root)
    if not root.is_dir():
        raise AofError(f"目录不存在：{root}")
    ok = fail = 0
    for d in sorted(root.iterdir()):
        if not d.is_dir() or d.name == aof_common.ARCHIVE_DIR or not (d / "task.json").exists():
            continue
        try:
            args.src = str(d)
            cmd_migrate(args, cfg)
            ok += 1
        except AofError as e:
            print(f"跳过 {d.name}：{e}", file=sys.stderr)
            fail += 1
    print(f"迁移完成：成功 {ok}，失败 {fail}（.trellis 原目录未做任何改动）")


def cmd_unblock(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    if data["status"] != "blocked":
        raise AofError(f"当前状态 {data['status']}，无需解除阻塞")
    to = data.get("blocked_from") or "planning"
    data["blocked_from"] = None
    add_history(data, "blocked", to, args.actor, args.note or "解除阻塞")
    data["status"] = to
    save_task(cfg, task_id, data)
    print(status_block(cfg, task_id, load_task(cfg, task_id)))


def list_archived(cfg, args):
    """只读列出 tasks/archive/<YYYY-MM>/ 下的任务；不参与状态流转。"""
    root = tasks_dir(cfg) / aof_common.ARCHIVE_DIR
    if not root.exists():
        print("（无归档任务）")
        return
    rows = []
    for month_dir in sorted(root.iterdir(), reverse=True):
        if not month_dir.is_dir() or (args.month and month_dir.name != args.month):
            continue
        for d in sorted(month_dir.iterdir()):
            p = d / "task.json"
            if not d.is_dir() or not p.exists():
                continue
            try:
                data = json.loads(p.read_text(encoding="utf-8"))
            except json.JSONDecodeError:
                print(f"警告: 跳过损坏的归档任务 {d.name}（{month_dir.name}）", file=sys.stderr)
                continue
            if data.get("discarded"):
                st = "discarded"  # 作废归档：status 保留原值，展示按作废标注
            else:
                st = data.get("status", "?")
            if args.status and data.get("status") != args.status:
                continue
            at = (data.get("verification") or {}).get("at") or "-"
            rows.append((month_dir.name, d.name, st, at, data.get("title", "")))
    if not rows:
        print("（无匹配的归档任务）")
        return
    print("归档月    任务id                         状态        验收时间                  标题")
    for month, tid, status, at, title in rows:
        print(f"{month:<8}  {tid:<30}  {status:<10}  {at:<24}  {title}")


def task_records(cfg):
    """扫描 tasks/ 下的任务，返回按更新时间倒序的记录（含 parent，供父子关系使用）。

    跳过损坏 task.json 并告警；specs 与隐藏目录不算任务。
    """
    root = tasks_dir(cfg)
    if not root.exists():
        return []
    rows = []
    for d in sorted(root.iterdir()):
        if not d.is_dir() or d.name.startswith(".") or d.name == "specs":
            continue
        p = d / "task.json"
        if not p.exists():
            continue
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except json.JSONDecodeError:
            print(f"警告: 跳过损坏任务 {d.name}（无可用备份）", file=sys.stderr)
            continue
        rows.append({"updated_at": data.get("updated_at", ""), "id": d.name,
                     "status": data.get("status", "?"), "title": data.get("title", ""),
                     "parent": data.get("parent") or None})
    rows.sort(key=lambda r: (r["updated_at"], r["id"], r["status"], r["title"]), reverse=True)
    return rows


def scan_tasks(cfg):
    """兼容旧调用：返回 (updated_at, 任务id, 状态, 标题) 四元组。"""
    return [(r["updated_at"], r["id"], r["status"], r["title"]) for r in task_records(cfg)]


def archived_records(cfg):
    """扫描 tasks/archive/<YYYY-MM>/<任务>/task.json，返回与 task_records 同构的记录。

    归档任务只用于父子关系汇总与树形展示，不参与状态流转，也不进入活跃列表。
    """
    root = tasks_dir(cfg) / aof_common.ARCHIVE_DIR
    if not root.exists():
        return []
    rows = []
    for month in sorted(root.iterdir()):
        if not month.is_dir() or not aof_common.ARCHIVE_MONTH_RE.match(month.name):
            continue
        for d in sorted(month.iterdir()):
            if not d.is_dir() or d.name.startswith("."):
                continue
            p = d / "task.json"
            if not p.exists():
                continue
            try:
                data = json.loads(p.read_text(encoding="utf-8"))
            except json.JSONDecodeError:
                print(f"警告: 跳过损坏的归档任务 {d.name}（无可用备份）", file=sys.stderr)
                continue
            rows.append({"updated_at": data.get("updated_at", ""), "id": d.name,
                         "status": data.get("status", "?"), "title": data.get("title", ""),
                         "parent": data.get("parent") or None, "archived": True})
    rows.sort(key=lambda r: (r["updated_at"], r["id"], r["status"], r["title"]), reverse=True)
    return rows


def children_of(cfg, task_id, archived=None):
    """某任务的直接子任务（含已归档）；关系不落盘，由 parent 字段派生。

    archived 传入已扫描的归档记录可避免同一进程内重复遍历归档目录。
    """
    rows = task_records(cfg)
    arch = archived_records(cfg) if archived is None else archived
    return [r for r in rows + list(arch) if r["parent"] == task_id]


def children_summary(cfg, task_id):
    """status 输出的子任务汇总行；无子任务返回 None。"""
    kids = children_of(cfg, task_id)
    if not kids:
        return None
    counts = {}
    for k in kids:
        counts[k["status"]] = counts.get(k["status"], 0) + 1
    dist = " / ".join(f"{s} {counts[s]}" for s in aof_rules.STATUSES if s in counts)
    return f"子任务：{len(kids)} 个（{dist}）"


def print_no_active_summary(cfg):
    """无活跃任务时的摘要：有任务给出最近 3 个与恢复命令，无任务提示需求入口。"""
    rows = scan_tasks(cfg)
    if not rows:
        print("无活跃任务，tasks/ 下暂无任务。")
        print(degrade_copy("下一步：直接描述需求，或 /aof-brainstorm（自动建任务）", cfg))
        return
    print(f"无活跃任务。tasks/ 下共 {len(rows)} 个任务，最近 {min(3, len(rows))} 个：")
    for _, tid, st, title in rows[:3]:
        print(f"  {tid}  {st}  {title}")
    print(degrade_copy("恢复：/aof-resume <任务id>｜查看全部：/aof-status list", cfg))


def _list_row(r, active, counts, suffix=""):
    mark = "*" if r["id"] == active else ""
    cnt = counts.get(r["id"], 0)
    cnt_s = str(cnt) if cnt else "-"
    return f"{mark:<3} {r['id']:<28} {r['status']:<14} {cnt_s:<4} {r['updated_at']:<21} {r['title']}{suffix}"


def _parent_location(cfg, parent_id):
    """父任务当前位置：active（tasks/ 下）/ archived（tasks/archive/ 下）/ missing。"""
    if (tasks_dir(cfg) / parent_id).exists():
        return "active"
    arch = tasks_dir(cfg) / aof_common.ARCHIVE_DIR
    if arch.exists():
        for month in arch.iterdir():
            if month.is_dir() and (month / parent_id).exists():
                return "archived"
    return "missing"


def print_tree(cfg, records, active, counts, status_filter=None, archived=()):
    """list --tree：根任务下缩进展示子任务；父任务已归档或缺失的子任务平铺到根层并标注。

    已归档子任务随父任务展示并标注「（已归档）」，但自身不进入顶层列表。
    """
    ids = {r["id"] for r in records}
    children = {}
    for r in list(records) + list(archived):
        if r["parent"] in ids:
            children.setdefault(r["parent"], []).append(r)
    roots = [r for r in records if r["parent"] not in ids]
    roots = [r for r in roots if not status_filter or r["status"] == status_filter]
    if not roots:
        print("（无匹配任务）")
        return
    print(f"{'活跃':<3} {'任务id':<28} {'状态':<14} {'绑定':<4} {'更新时间':<21} 标题")
    for r in roots:
        suffix = ""
        if r["parent"]:
            loc = _parent_location(cfg, r["parent"])
            suffix = "（父任务已归档）" if loc == "archived" else "（父任务缺失）"
        print(_list_row(r, active, counts, suffix))
        for kid in children.get(r["id"], []):
            kid_suffix = "（已归档）" if kid.get("archived") else ""
            print("    " + _list_row(kid, active, counts, kid_suffix))


def cmd_list(args, cfg):
    json_mode = getattr(args, "json", False)
    if json_mode and (getattr(args, "archived", False) or getattr(args, "tree", False)):
        raise AofUsageError("--json 不支持与 --archived / --tree 组合", code=E_USAGE_INVALID)
    if getattr(args, "archived", False):
        return list_archived(cfg, args)
    root = tasks_dir(cfg)
    if not root.exists():
        raise AofError(f"任务根目录不存在：{root}（先执行 init 或 install）")
    active = read_active(cfg)
    records = task_records(cfg)
    counts = count_bindings(cfg)
    if getattr(args, "tree", False):
        return print_tree(cfg, records, active, counts, args.status, archived_records(cfg))
    rows = [r for r in records if not args.status or r["status"] == args.status]
    if json_mode:
        tasks = [{"id": r["id"], "title": r["title"], "status": r["status"],
                  "parent": r["parent"], "updated_at": r["updated_at"],
                  "active": r["id"] == active, "bindings": counts.get(r["id"], 0)}
                 for r in rows]
        aof_contract.emit(aof_contract.envelope("ok", data={
            "count": len(tasks), "filter": {"status": args.status}, "tasks": tasks}))
        return
    if not rows:
        print("（无匹配任务）")
        return
    print(f"{'活跃':<3} {'任务id':<28} {'状态':<14} {'绑定':<4} {'更新时间':<21} 标题")
    for r in rows:
        print(_list_row(r, active, counts))


def cmd_note(args, cfg):
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    args.actor = args.actor or developer_name() or "agent"
    data["progress_notes"].append({"at": now_iso(), "by": args.actor, "text": args.text})
    save_task(cfg, task_id, data)
    print(f"已记录进度（{task_id}，共 {len(data['progress_notes'])} 条）")


def repo_root(cfg):
    """仓库根目录：按配置文件位于 <root>/.aof/config.yml 的层级约定推导。"""
    return Path(cfg["_path"]).resolve().parent.parent


def knowledge_root(cfg):
    """knowledge.root 解析后的绝对路径；相对路径以仓库根为基准。"""
    raw = (cfg.get("knowledge") or {}).get("root") or "docs/agent-resources"
    path = Path(raw)
    return path if path.is_absolute() else repo_root(cfg) / path


def run_sync_command(cfg):
    """执行 knowledge.sync_command（约定类沉淀后的派生同步），失败时抛 AofError。"""
    cmd = (cfg.get("knowledge") or {}).get("sync_command", "")
    if not cmd:
        print("本仓未配置 knowledge.sync_command，请按仓库约定执行派生同步")
        return
    result = subprocess.run(cmd, shell=True, cwd=str(repo_root(cfg)),
                            capture_output=True, text=True,
                            encoding="utf-8", errors="replace")
    if result.stdout.strip():
        print(result.stdout.rstrip())
    if result.stderr.strip():
        print(result.stderr.rstrip(), file=sys.stderr)
    if result.returncode != 0:
        raise AofError(f"knowledge.sync_command 执行失败（退出码 {result.returncode}），"
                       "沉淀标记已保留，修复命令后可重跑")


def cmd_distill(args, cfg):
    """记录知识沉淀结果：写入 meta.distill，供 /aof-finish 收口前检查（PRD FR-05）。"""
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    status = data.get("status")
    if status not in DISTILL_STATUSES:
        raise AofError(
            f"仅 {'/'.join(DISTILL_STATUSES)} 状态可记录知识沉淀：{task_id} 当前 {status}")
    files = []
    for raw in (args.files or "").split(","):
        path = raw.strip().replace("\\", "/")
        if path and path not in files:
            files.append(path)
    if args.skipped < 0:
        raise AofError("--skipped 不能为负数")
    reason = (args.reason or "").strip()
    if not files and args.skipped == 0 and not reason:
        raise AofError("未提供沉淀文件，也未声明跳过条数；至少提供 --files、--skipped > 0，"
                       "或 --skipped 0 加 --reason（本轮确无可沉淀内容）")
    if args.skipped > 0 and not reason:
        raise AofError("存在跳过条目时必须用 --reason 说明原因")
    actor = args.actor or developer_name() or "agent"
    meta = data.get("meta") or {}
    meta["distill"] = {
        "at": now_iso(),
        "by": actor,
        "files": files,
        "skipped": args.skipped,
        "reason": reason,
    }
    data["meta"] = meta
    save_task(cfg, task_id, data)
    print(f"已记录知识沉淀（{task_id}，{len(files)} 个文件，跳过 {args.skipped} 条）")
    root_dir = knowledge_root(cfg)
    if root_dir.exists() and not root_dir.is_dir():
        raise AofError(f"knowledge.root 指向的是文件而非目录：{root_dir}")
    if not root_dir.is_dir():
        root_dir.mkdir(parents=True, exist_ok=True)
        print(f"已创建沉淀根目录：{root_dir}")
    print(f"沉淀根目录：{root_dir}")
    if getattr(args, "sync", False):
        run_sync_command(cfg)


def cmd_spec_read(args, cfg):
    """记录开发前必读规范检查单的阅读留痕：写入 meta.specsLocate（before-dev）。"""
    task_id = pick_task(cfg, args)
    data = load_task(cfg, task_id)
    status = data.get("status")
    if status != "implementing":
        raise AofError(
            f"仅 implementing 状态可留痕规范阅读（检查单在该阶段生成与读取）：{task_id} 当前 {status}")
    meta = data.get("meta") or {}
    meta["specsLocate"] = {
        "at": now_iso(),
        "result": (args.result or "read").strip(),
        "checklist": (args.checklist or "implement.md 必读检查单").strip(),
    }
    data["meta"] = meta
    add_history(data, status, status, developer_name() or "agent",
                f"规范阅读留痕（result: {meta['specsLocate']['result']}）")
    save_task(cfg, task_id, data)
    print(f"已留痕规范阅读（{task_id}）：result={meta['specsLocate']['result']}，"
          f"checklist={meta['specsLocate']['checklist']}")


def cmd_resume(args, cfg):
    task_id = args.task or read_active(cfg)
    if not task_id:
        raise AofError("无活跃任务。请用 --task <任务id> 指定；候选任务见 list")
    data = load_task(cfg, task_id)
    write_active(cfg, task_id)
    write_binding(cfg, session_key(args), task_id)
    print(status_block(cfg, task_id, data))
    notes = data["progress_notes"][-3:]
    if notes:
        print("最近进度：")
        for n in notes:
            print(f"  {n['at']} [{n['by']}] {n['text']}")
    constraint = {
        "planning": "PRD 未确认前不得进入设计",
        "designing": "design 与 implement 均确认后才可开始编码",
        "implementing": "仅实现 implement.md 清单内容；文档修订须先回退到对应阶段，修改并重新确认后再送检",
        "checking": CHECK_HINT,
        "done": "任务已完结，禁止再改动",
        "blocked": "阻塞中，解除后回到原状态继续",
    }.get(data["status"], "")
    if constraint:
        print(f"当前状态约束：{constraint}")


# region: transcript-metrics — transcript 运行指标（B1）

def collect_bound_sessions(cfg, task_id):
    """扫描 .aof/sessions/ 收集绑定到该任务的会话 key（count_bindings 同款遍历）。

    返回 sorted 稳定序——聚合结果与遍历顺序无关，保证重复执行幂等（FR-08）。
    """
    d = session_dir(cfg)
    keys = []
    if not d.exists():
        return keys
    for p in sorted(d.glob("*.json")):
        try:
            data = json.loads(p.read_text(encoding="utf-8"))
        except (json.JSONDecodeError, OSError, UnicodeDecodeError):
            # 沿 read_binding 先例：绑定属辅助状态，损坏告警跳过，不阻断指标生成
            print(f"警告: 会话绑定文件损坏，已忽略：{p}", file=sys.stderr)
            continue
        if data.get("task_id") == task_id:
            keys.append(p.stem)
    return keys


def write_metrics_file(cfg, task_id, payload):
    """原子写 tasks/<id>/metrics.json（FR-08 落点；中断不产生半写文件）。"""
    p = task_path(cfg, task_id).parent / "metrics.json"
    aof_io.atomic_write_json(p, payload)


def _transcript_module():
    """延迟导入伴随模块 aof_transcript（与 task.py 同目录）。"""
    try:
        import aof_transcript as at  # lazy import：伴随模块与 task.py 同目录
    except ImportError:
        raise AofError("缺少伴随模块 aof_transcript.py（应与 task.py 同目录），请执行 install.py 同步安装态")
    return at


def _generate_metrics(cfg, task_id, keys, root, at):
    """聚合并原子写 metrics.json；返回 (payload|None, 降级原因|None)。"""
    groups, by_type, sessions, missing, corrupt, sub_files = at.aggregate_sessions(root, keys)
    if groups is None:
        reason = f"会话 transcript 全部缺失（{len(missing)} 个）" if keys else "无会话 key 可定位"
        write_metrics_file(cfg, task_id, at.unavailable_payload(task_id, reason))
        return None, reason
    payload = at.build_payload(task_id, groups, sessions, missing, corrupt, by_type, sub_files)
    write_metrics_file(cfg, task_id, payload)
    return payload, None


def _metrics_root(args):
    return getattr(args, "transcript_root", None) or Path.home() / ".claude" / "projects"


def cmd_transcript_metrics(args, cfg):
    """transcript-metrics 子命令：生成任务 transcript 运行指标（FR-01/FR-04～FR-08）。

    生成时点须在绑定清理之前（/aof-check 送检前置）；任务 done 后拒绝执行，
    保护收口最终快照不被降级文件覆盖（D5 最终性语义）。解析失败降级写
    source=unavailable 不阻塞（父 D5）。解析纯函数在伴随模块 aof_transcript.py。
    """
    metrics_cfg = cfg.get("metrics", {})
    if metrics_cfg.get("enabled") is False:
        print("提示: transcript 指标采集已关闭（metrics.enabled=false），跳过生成")
        return
    task_id = resolve_task(cfg, args)
    data = load_task(cfg, task_id)
    if data.get("status") == "done":
        raise AofError(f"任务已收口（done）：metrics.json 为收口最终快照，拒绝重新生成（{task_id}）")
    at = _transcript_module()
    keys = collect_bound_sessions(cfg, task_id)
    payload, reason = _generate_metrics(cfg, task_id, keys, _metrics_root(args), at)
    if payload is None:
        print(f"提示: transcript 指标降级写入（source=unavailable，原因：{reason}）")
        return
    mt = payload["main"]["tokens"]["total"]
    st = payload["subagent"]["tokens"]["total"]
    print(f"已写入 tasks/{task_id}/metrics.json（会话 {len(payload['sessions'])} 个，"
          f"main tokens={mt}，subagent tokens={st}（{len(payload['subagent_by_type'])} 组类型），"
          f"子 agent 文件 {payload['subagent_files']}，缺失 {len(payload['missing_sessions'])}，"
          f"损坏行 {payload['corrupt_lines']}）")


def collect_metrics_keys(cfg, task_id, data):
    """任务可归属的会话 key：绑定 key ∪ verification.submitted_session（去重排序）。

    收口补采用：verify passed 转 done 时绑定被清除，submitted_session 是仅存的会话标识。
    """
    keys = set(collect_bound_sessions(cfg, task_id))
    submitted = (data.get("verification") or {}).get("submitted_session")
    if isinstance(submitted, str) and submitted.strip():
        keys.add(submitted.strip())
    return sorted(keys)


def cmd_transcript_metrics_refresh(args, cfg):
    """transcript-metrics-refresh 子命令：收口补采（PRD FR-03/FR-04）。

    与 transcript-metrics 的唯一差异是会话 key 来源（绑定 ∪ submitted_session）且
    允许 done 状态——收口时绑定已清，凭 submitted_session 定位主会话目录并枚举其
    ``subagents/``，把验收子 agent 成本补进最终快照。不接受用户传入任意会话 key
    （防补采入口被误用为普通重算，PRD 风险 R3）。
    """
    metrics_cfg = cfg.get("metrics", {})
    if metrics_cfg.get("enabled") is False:
        print("提示: transcript 指标采集已关闭（metrics.enabled=false），跳过补采")
        return
    task_id = resolve_task(cfg, args)
    data = load_task(cfg, task_id)
    at = _transcript_module()
    keys = collect_metrics_keys(cfg, task_id, data)
    payload, reason = _generate_metrics(cfg, task_id, keys, _metrics_root(args), at)
    if payload is None:
        print(f"提示: transcript 指标降级写入（source=unavailable，原因：{reason}）")
        return
    st = payload["subagent"]["tokens"]["total"]
    print(f"已补采 tasks/{task_id}/metrics.json（会话 {len(payload['sessions'])} 个，"
          f"subagent tokens={st}（{len(payload['subagent_by_type'])} 组类型），"
          f"子 agent 文件 {payload['subagent_files']}，key 来源 {len(keys)} 个）")


def _hook_session_key(payload, args):
    """hook 进程的会话标识：payload 的 session_id 优先，其次环境变量链。"""
    sid = payload.get("session_id")
    if sid and validate_session_key(sid):
        return sid
    try:
        return session_key(args)
    except AofError as e:
        print(f"警告: {e}，本次注入按无会话标识处理", file=sys.stderr)
        return None


def hook_source(payload):
    """hook 触发来源；字段缺失或为空时按 startup 处理，保证旧版本与无 source 宿主仍可见提示。"""
    src = payload.get("source")
    if src is None:
        return "startup"
    src = str(src).strip()
    return src or "startup"


def unfinished_task_count(cfg):
    """全仓未完成任务数，不含已归档任务；用于无任务提示中的 resume 入口。"""
    return sum(1 for r in task_records(cfg) if r["status"] != "done")


def no_task_hint_lines(cfg):
    """无可用任务时的会话启动提示，固定三行；开关关闭时返回空列表。

    degraded 安装态三行整体改写：句内斜杠与脚本保底并存的原文经通用映射会产生重复表述，
    故按分级直接返回对应版本（design §2.4 done 分支同一取舍）。
    """
    hooks_cfg = cfg.get("hooks")
    if isinstance(hooks_cfg, dict) and hooks_cfg.get("no_task_hint", True) is False:
        return []
    if command_surface_level(cfg) == "degraded":
        lines = [
            "[aof] 无活跃任务；首条回复请用一句话确认已加载 aof 上下文",
            "[aof] 需求入口：单文件非行为性修改可直接做；2～5 文件或含文档同步建轻任务；其余建任务（需求含糊按技能文档打磨）",
            '[aof] 下一步：python .aof/scripts/task.py create --title "<标题>" --slug <slug> 新建任务',
        ]
        pending = unfinished_task_count(cfg)
        if pending:
            lines[-1] += f"；另有 {pending} 个未完成任务，可 python .aof/scripts/task.py resume --task <任务id>"
        return lines
    lines = [
        "[aof] 无活跃任务；首条回复请用一句话确认已加载 aof 上下文",
        "[aof] 需求入口：单文件非行为性修改可直接做；2～5 文件或含文档同步建轻任务；其余建任务（描述需求即进 /aof-brainstorm）",
        '[aof] 下一步：直接描述需求，或 /aof-brainstorm 开始打磨（自动建任务；脚本兜底 python .aof/scripts/task.py create --title "<标题>" --slug <slug>）',
    ]
    pending = unfinished_task_count(cfg)
    if pending:
        lines[-1] += f"；另有 {pending} 个未完成任务，可 /aof-resume"
    return lines


def cmd_hook(args, cfg):
    raw = sys.stdin.read().strip()
    payload = {}
    if raw:
        try:
            payload = json.loads(raw)
        except json.JSONDecodeError:
            payload = {}
    if not isinstance(payload, dict):
        payload = {}
    key = _hook_session_key(payload, args)
    # 会话身份来自 payload 或环境变量，不再落全局文件——多会话会互相覆盖（F-05）
    task_id = (read_binding(cfg, key) if key else None) or read_active(cfg)

    def emit_no_task_hint():
        """无可用任务时的启动提示：仅新会话注入，其余来源与 prompt 入口保持静默。"""
        if args.kind != "session-start" or hook_source(payload) != "startup":
            return
        for line in no_task_hint_lines(cfg):
            print(line)

    if not task_id:
        emit_no_task_hint()
        return
    try:
        has_task_file = task_path(cfg, task_id).exists()
    except AofError:
        has_task_file = False
    if not has_task_file:
        emit_no_task_hint()
        return
    try:
        data = load_task(cfg, task_id)
    except AofError:
        return  # 任务文件存在但损坏时静默跳过，避免用提示掩盖损坏

    def done_hint():
        # finish_flow_hint(cfg) 在 degraded 态返回脚本版（不含斜杠），剩余 /aof-status list 经映射改写
        return degrade_copy(f"已完成；{finish_flow_hint(cfg)}；或 /aof-status list 查看其他任务", cfg)

    if args.kind == "session-start":
        if not cfg.get("hooks", {}).get("session_start", True):
            return
        print(f"[aof] 活跃任务：{data['title']}（{task_id}）")
        print(f"[aof] 状态：{data['status']}")
        if data["status"] == "done":
            print(f"[aof] 下一步：{done_hint()}")
        else:
            acts = next_actions(data, cfg)
            print(f"[aof] 下一步：{acts[0] if acts else '无'}")
        print(f"[aof] 文档目录：{tasks_dir(cfg) / task_id}/")
        parallel = {k: v for k, v in count_bindings(cfg).items() if k != task_id}
        if parallel:
            print(degrade_copy(f"[aof] 并行任务：另有 {len(parallel)} 个任务在进行中（/aof-status list 查看）", cfg))
    elif args.kind == "prompt":
        if not cfg.get("hooks", {}).get("prompt_inject", True):
            return
        print(f"[aof] {data['title']}（{task_id}）")
        print(f"[aof] 状态：{data['status']}")
        if data["status"] == "done":
            print(f"[aof] {done_hint()}")
        else:
            acts = next_actions(data, cfg)
            print(f"[aof] 下一步：{acts[0] if acts else '无'}")


# region: entry — 入口

def build_parser():
    p = argparse.ArgumentParser(prog="task.py", description="aof 任务工作流状态脚本")
    p.add_argument("--config", default=None,
                   help="配置文件路径（默认 .aof/config.yml，YAML 子集）")
    sub = p.add_subparsers(dest="command", required=True)

    def add_task_opt(sp):
        sp.add_argument("--task", default=None, help="任务 id（默认读活跃指针）")
        sp.add_argument("--session", default=None,
                        help="会话标识（默认 AOF_SESSION 或 CLAUDE_CODE_SESSION_ID）")

    s = sub.add_parser("init", help="初始化目录与配置")
    s.set_defaults(func=cmd_init)

    s = sub.add_parser("create", help="创建任务")
    s.add_argument("--title", required=True, help="任务标题")
    s.add_argument("--slug", default=None, help="英文 slug（中文标题时必填）")
    s.add_argument("--owner", default=None, help="负责人")
    s.add_argument("--branch", default=None, help="关联分支")
    s.add_argument("--desc", default=None, help="简述")
    s.add_argument("--parent", default=None, help="父任务 id（父子关系最多两层）")
    s.add_argument("--spec", action="append", default=None,
                   help="仅关联指定规范文件名（可重复；缺省关联 tasks/specs/ 全部）")
    s.add_argument("--session", default=None,
                   help="会话标识（默认 AOF_SESSION 或 CLAUDE_CODE_SESSION_ID）")
    s.set_defaults(func=cmd_create)

    s = sub.add_parser("approve", help="确认文档")
    s.add_argument("kind", choices=["prd", "design", "implement"])
    add_task_opt(s)
    s.add_argument("--actor", default=None, help="操作者")
    s.set_defaults(func=cmd_approve)

    s = sub.add_parser("submit", help="送检")
    add_task_opt(s)
    s.add_argument("--actor", default=None, help="操作者")
    s.set_defaults(func=cmd_submit)

    s = sub.add_parser("verify", help="记录验收结果")
    s.add_argument("result", choices=["passed", "failed"])
    add_task_opt(s)
    s.add_argument("--by", default=None, help="验收人")
    s.add_argument("--executor", default="manual", choices=["manual", "subagent"],
                   help="验收执行器：subagent 表示主会话派生的子 agent（跳过同会话校验）")
    s.add_argument("--review-file", default=None,
                   help="人工复核记录 JSON 路径（verify passed --executor manual 必填；N5）")
    s.add_argument("--notes", default=None, help="验收备注/失败原因")
    s.add_argument("--to", default=None, choices=["blocked"], help="失败时改为置 blocked（默认回退 implementing）")
    s.add_argument("--failure-kind", default=None,
                   help=f"验收失败分类（failed 必填）：{FAILURE_KINDS_HINT}；env-blocked 须配 --to blocked")
    s.set_defaults(func=cmd_verify)

    s = sub.add_parser("checks", help="确定性检查清单：声明与查看（FR-29）")
    s.add_argument("action", choices=["list", "add", "clear", "mode"])
    s.add_argument("value", nargs="?", default=None,
                   help="mode 动作的模式值：deterministic / semantic-only")
    add_task_opt(s)
    s.add_argument("--id", default=None, help="检查项 id（add）")
    s.add_argument("--command", default=None, help="检查命令（add）")
    s.add_argument("--desc", default=None, help="检查项描述（add）")
    s.add_argument("--expect", default=None, help="预期判定，默认 exit=0（add）")
    s.add_argument("--optional", action="store_true", help="标记为非必需项（add）")
    s.add_argument("--reason", default=None, help="semantic-only 降级原因（mode 动作必填）")
    s.add_argument("--json", action="store_true", help="JSON 输出（list 动作）")
    s.add_argument("--actor", default=None, help="操作者")
    s.set_defaults(func=cmd_checks)

    s = sub.add_parser("check-result", help="回传确定性检查结果（仅 checking）")
    add_task_opt(s)
    s.add_argument("--id", required=True, help="检查项 id")
    s.add_argument("--exit-code", type=int, required=True, help="命令退出码；执行异常记 -1")
    s.add_argument("--note", default=None, help="备注")
    s.set_defaults(func=cmd_check_result)

    s = sub.add_parser("status", help="查询状态")
    add_task_opt(s)
    s.add_argument("--json", action="store_true", help="输出 JSON 信封")
    s.set_defaults(func=cmd_status)

    s = sub.add_parser("set", help="直接变更状态（不推荐，优先用确认命令）")
    s.add_argument("status", choices=aof_rules.STATUSES)
    add_task_opt(s)
    s.add_argument("--note", default=None, help="变更原因")
    s.add_argument("--actor", default=None, help="操作者")
    s.add_argument("--force", action="store_true", help="跳步逃生阀，必须配合 --note")
    s.set_defaults(func=cmd_set)

    s = sub.add_parser("unblock", help="解除阻塞")
    add_task_opt(s)
    s.add_argument("--note", default=None, help="备注")
    s.add_argument("--actor", default=None, help="操作者")
    s.set_defaults(func=cmd_unblock)

    s = sub.add_parser("list", help="任务列表")
    s.add_argument("--status", default=None, choices=aof_rules.STATUSES, help="按状态筛选")
    s.add_argument("--session", default=None,
                   help="会话标识（用于展示当前会话绑定，默认 AOF_SESSION 或 CLAUDE_CODE_SESSION_ID）")
    s.add_argument("--archived", action="store_true",
                   help="只读列出已归档任务（tasks/archive/）")
    s.add_argument("--month", default=None, help="配合 --archived 按归档月筛选（YYYY-MM）")
    s.add_argument("--tree", action="store_true", help="按父子层级展示（父任务下缩进列出子任务）")
    s.add_argument("--json", action="store_true", help="输出 JSON 信封（不与 --archived / --tree 组合）")
    s.set_defaults(func=cmd_list)

    s = sub.add_parser("note", help="追加进度记录")
    s.add_argument("text", help="进度内容")
    add_task_opt(s)
    s.add_argument("--actor", default=None, help="记录人")
    s.set_defaults(func=cmd_note)

    s = sub.add_parser("distill", help="记录知识沉淀结果（meta.distill）")
    add_task_opt(s)
    s.add_argument("--files", default="", help="已写入的知识文件路径，逗号分隔")
    s.add_argument("--skipped", type=int, default=0, help="未确认跳过的候选条数")
    s.add_argument("--reason", default=None, help="跳过原因（--skipped > 0 时必填）")
    s.add_argument("--sync", action="store_true",
                   help="写入标记后执行 knowledge.sync_command 派生同步（未配置时仅提示）")
    s.add_argument("--actor", default=None, help="操作者")
    s.set_defaults(func=cmd_distill)

    s = sub.add_parser("spec-read", help="记录必读规范检查单阅读留痕（meta.specsLocate）")
    add_task_opt(s)
    s.add_argument("--result", default="read",
                   help="阅读结论，约定值 read / no-specs，可附加说明")
    s.add_argument("--checklist", default="implement.md 必读检查单", help="检查单章节引用")
    s.set_defaults(func=cmd_spec_read)

    s = sub.add_parser("resume", help="恢复任务上下文")
    s.add_argument("--task", default=None, help="任务 id（默认读活跃指针）")
    s.set_defaults(func=cmd_resume)

    s = sub.add_parser("context", help="生成上下文注入清单（implement.md 涉及文件）")
    add_task_opt(s)
    s.set_defaults(func=cmd_context)

    s = sub.add_parser("archive", help="归档 done 任务至 tasks/archive/")
    add_task_opt(s)
    s.set_defaults(func=cmd_archive)

    s = sub.add_parser("discard", help="作废 planning/blocked 任务并归档（打 discarded 标记）")
    add_task_opt(s)
    s.add_argument("--note", default=None, help="作废原因")
    s.add_argument("--actor", default=None, help="操作人（默认读 .aof/.developer）")
    s.set_defaults(func=cmd_discard)

    s = sub.add_parser("finish", help="任务收口：检查改动 + 会话日志 + 归档")
    add_task_opt(s)
    s.add_argument("--all", action="store_true", help="归档全部 done 且未归档任务")
    s.add_argument("--no-commit", action="store_true",
                   help="关闭收口后的自动状态提交，改用 /aof-commit --state")
    s.add_argument("--skip-distill", action="store_true",
                   help="确认跳过知识沉淀检查（未执行 /aof-distill 时使用）")
    s.add_argument("--actor", default=None, help="操作人（默认读 .aof/.developer）")
    s.set_defaults(func=cmd_finish)

    s = sub.add_parser("commit-state", help="提交已归档任务的归档结果（仅本任务目录）")
    s.add_argument("task_ids", nargs="+", metavar="任务id", help="已归档任务 id")
    s.set_defaults(func=cmd_commit_state)

    s = sub.add_parser("migrate", help="迁移单个 Trellis 任务目录")
    s.add_argument("--src", required=True, help="Trellis 任务目录路径")
    s.add_argument("--to", default=None, choices=["designing", "implementing", "checking"],
                   help="in_progress 任务的目标状态（默认 implementing）")
    s.set_defaults(func=cmd_migrate)

    s = sub.add_parser("migrate-all", help="批量迁移 Trellis 任务目录")
    s.add_argument("--src-root", default=".trellis/tasks", help="Trellis 任务根目录")
    s.add_argument("--to", default=None, choices=["designing", "implementing", "checking"],
                   help="in_progress 任务的目标状态（默认 implementing）")
    s.set_defaults(func=cmd_migrate_all)

    s = sub.add_parser("transcript-metrics", help="生成任务 transcript 运行指标 metrics.json（B1）")
    add_task_opt(s)
    s.add_argument("--transcript-root", default=None, help=argparse.SUPPRESS)
    s.set_defaults(func=cmd_transcript_metrics)

    s = sub.add_parser("transcript-metrics-refresh",
                       help="收口补采：凭 submitted_session 重算 metrics.json，覆盖验收子 agent")
    add_task_opt(s)
    s.add_argument("--transcript-root", default=None, help=argparse.SUPPRESS)
    s.set_defaults(func=cmd_transcript_metrics_refresh)

    s = sub.add_parser("hook", help="hook 入口（stdin 接收 Claude Code hook JSON）")
    s.add_argument("kind", choices=["session-start", "prompt"])
    s.set_defaults(func=cmd_hook)

    return p


# `--json` 仅对这两个子命令提供成功信封；其余子命令传入即用法错误（checks 保留自身 --json）
JSON_SUBCOMMANDS = ("status", "list")
# 与 build_parser() 的子命令一一对应；test_contract.py 断言两者一致，新增子命令须同步
SUBCOMMANDS = ("init", "create", "approve", "submit", "verify", "checks", "check-result",
               "status", "set", "unblock", "list", "note", "distill", "spec-read",
               "resume", "context", "archive", "discard", "finish", "commit-state",
               "migrate", "migrate-all", "transcript-metrics", "transcript-metrics-refresh",
               "hook")


def split_json_flag(argv):
    """剥离 status / list 的 `--json`，返回（新参数列表, 是否 JSON 模式）。

    其余子命令带 `--json` 一律用法错误（退出 2，不执行副作用）；`checks` 保留自身参数。
    """
    argv = list(argv)
    if "--json" not in argv:
        return argv, False
    command = next((item for item in argv if item in SUBCOMMANDS), None)
    if command in JSON_SUBCOMMANDS:
        return [item for item in argv if item != "--json"], True
    if command == "checks":
        return argv, False
    raise AofUsageError("--json 仅支持 status / list 命令（checks list 使用其自身 --json）",
                       code=E_USAGE_INVALID)


def main(argv=None):
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")
        sys.stderr.reconfigure(encoding="utf-8")
    raw = list(sys.argv[1:] if argv is None else argv)
    requested_json = "--json" in raw
    json_mode = False
    log_root = Path.cwd()  # 配置加载失败时 repo_root(cfg) 不可得，回退当前工作目录
    try:
        raw, json_mode = split_json_flag(raw)
        args = build_parser().parse_args(raw)
        if json_mode:
            args.json = True
        cfg = load_config(args.config)
        log_root = repo_root(cfg)
        args.func(args, cfg)
    except AofUsageError as e:
        aof_log.emit("cli_error", root=log_root, code=e.code, exit=2)
        print(f"错误: {e}", file=sys.stderr)
        if requested_json:
            aof_contract.emit(aof_contract.error_envelope(e))
        return 2
    except AofError as e:
        aof_log.emit("cli_error", root=log_root, code=e.code, exit=1)
        print(f"错误: {e}", file=sys.stderr)
        if json_mode:
            aof_contract.emit(aof_contract.error_envelope(e))
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
