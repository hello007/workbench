#!/usr/bin/env node
/**
 * SessionStart Hook — 加载 Workflow 上下文
 *
 * 读取环境变量 AGENT_WORKFLOWS，加载对应的 workflow 文档，
 * 拼接成 additionalContext 注入到 Claude 会话中。
 *
 * 输出格式（SessionStart hook 协议）：
 * {
 *   "hookSpecificOutput": {
 *     "hookEventName": "SessionStart",
 *     "additionalContext": "..."
 *   }
 * }
 */

const fs = require("fs");
const path = require("path");

// workflow 目录（相对于项目根目录）
// hook 在项目根目录下执行（cwd 是项目根）
const WORKFLOWS_DIR = path.resolve("docs/agent-resources/workflows");
const INDEX_PATH = path.resolve("docs/agent-resources/index-workflows.md");

/**
 * 解析 frontmatter，返回 { data, body }
 * @param {string} content
 * @returns {{ data: Object, body: string }}
 */
function parseFrontmatter(content) {
  const match = content.match(/^---\r?\n([\s\S]*?)\r?\n---\r?\n?/);
  if (!match) {
    return { data: {}, body: content };
  }
  const fmText = match[1];
  const body = content.slice(match[0].length);
  const data = {};
  for (const line of fmText.split(/\r?\n/)) {
    const colonIdx = line.indexOf(":");
    if (colonIdx === -1) continue;
    const key = line.slice(0, colonIdx).trim();
    let value = line.slice(colonIdx + 1).trim();
    if (
      (value.startsWith('"') && value.endsWith('"')) ||
      (value.startsWith("'") && value.endsWith("'"))
    ) {
      value = value.slice(1, -1);
    }
    if (key) data[key] = value;
  }
  return { data, body };
}

/**
 * 加载单个 workflow 文档
 * @param {string} name workflow name
 * @returns {{ name: string, title: string, body: string }|null}
 */
function loadWorkflow(name) {
  const filePath = path.join(WORKFLOWS_DIR, `${name}.md`);
  if (!fs.existsSync(filePath)) {
    return null;
  }
  const content = fs.readFileSync(filePath, "utf-8");
  const { data, body } = parseFrontmatter(content);
  return {
    name: data.name || name,
    title: data.title || name,
    body: body.trim(),
  };
}

/**
 * 从环境变量中获取选中的 workflow name 列表
 * @returns {string[]}
 */
function getSelectedWorkflows() {
  const envVal = process.env.AGENT_WORKFLOWS;
  if (!envVal || envVal.trim() === "") {
    return [];
  }
  return envVal
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

/**
 * 加载 workflow 索引文件内容
 * @returns {string}
 */
function loadIndex() {
  if (!fs.existsSync(INDEX_PATH)) {
    return "";
  }
  return fs.readFileSync(INDEX_PATH, "utf-8").trim();
}

function main() {
  const selected = getSelectedWorkflows();
  const indexContent = loadIndex();

  const loaded = [];
  for (const name of selected) {
    const wf = loadWorkflow(name);
    if (wf) {
      loaded.push(wf);
    }
  }

  // 拼接上下文：先放索引（始终注入），再放选中的 workflow 详情
  const parts = [];

  if (indexContent) {
    parts.push(`可用工作流索引：\n${indexContent}`);
  }

  if (loaded.length > 0) {
    const titles = loaded.map((w) => w.title).join(" + ");
    const sections = loaded
      .map((w) => {
        return `===== ${w.title} =====\n${w.body}`;
      })
      .join("\n\n");
    parts.push(
      `当前工作模式：${titles}\n\n以下是当前会话的工作流约束，请严格遵循：\n\n${sections}`
    );
  }

  const context = parts.length > 0 ? parts.join("\n\n") + "\n" : "";

  const output = {
    hookSpecificOutput: {
      hookEventName: "SessionStart",
      additionalContext: context,
    },
  };

  console.log(JSON.stringify(output));
}

main();
