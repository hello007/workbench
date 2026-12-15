#!/usr/bin/env node
/**
 * Stop Hook — 结束前检查 convention 变更是否已同步
 *
 * 比较 docs/agent-resources/conventions/*.md 与其派生物的修改时间：
 *   - .claude/rules/<同名>.md
 *   - .opencodereview/rule.json
 * 只要存在源文件比派生物新（或派生物缺失），即判定为“有变更未同步”，
 * 输出 decision=block 阻止回合结束，指示调用项目级技能 absf-convention-sync
 * （Skill 工具、名称裸写，不是 absf-helper 插件技能）。
 * 同步完成后再次触发 Stop 检查即放行。
 *
 * 输入：stdin JSON（Stop hook 负载，本脚本不使用其内容）
 * 输出：JSON（decision / reason）
 */

const fs = require("fs");
const path = require("path");

// hook 运行时 cwd 为仓根
const CONVENTIONS_DIR = "docs/agent-resources/conventions";
const RULES_DIR = ".claude/rules";
const OCR_RULES = ".opencodereview/rule.json";

function mtime(file) {
  try {
    return fs.statSync(file).mtimeMs;
  } catch (_) {
    return null; // 产物缺失
  }
}

function stale(srcMtime, productMtime) {
  return productMtime === null || srcMtime > productMtime;
}

function main() {
  let sources = [];
  try {
    sources = fs
      .readdirSync(CONVENTIONS_DIR)
      .filter((f) => f.endsWith(".md"));
  } catch (_) {
    return; // 目录读不到（如 generic 栈无 conventions），静默放行
  }

  const ocrMtime = mtime(OCR_RULES);
  const unsynced = [];

  for (const file of sources) {
    const srcMtime = mtime(path.join(CONVENTIONS_DIR, file));
    const ruleMtime = mtime(path.join(RULES_DIR, file));
    // 规则指针缺失/过期，或 OCR 规则文件缺失/过期
    if (srcMtime !== null && (stale(srcMtime, ruleMtime) || stale(srcMtime, ocrMtime))) {
      unsynced.push(file);
    }
  }

  if (unsynced.length === 0) {
    return; // 已同步，放行
  }

  const output = {
    decision: "block",
    reason:
      "检测到约定文件有变更但规则派生物尚未同步：" +
      unsynced.join(", ") +
      "。请立即调用项目级技能 absf-convention-sync（使用 Skill 工具，名称裸写为 absf-convention-sync，裸名调用、不加 absf-helper: 前缀；它不是 absf-helper 插件技能）同步 .claude/rules/ 与 .opencodereview/rule.json，同步完成后再结束。",
  };

  console.log(JSON.stringify(output));
}

main();
