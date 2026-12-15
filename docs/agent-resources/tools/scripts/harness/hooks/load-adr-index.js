#!/usr/bin/env node
/**
 * SessionStart Hook — 加载 ADR 索引
 *
 * 读取 index-adr.md 内容，注入到会话上下文中，
 * 让 agent 了解项目已有的架构决策。
 */

const fs = require("fs");
const path = require("path");

// hook 在项目根目录下执行（cwd 是项目根）
const INDEX_PATH = path.resolve("docs/agent-resources/index-adr.md");

function main() {
  let context = "";

  if (fs.existsSync(INDEX_PATH)) {
    const content = fs.readFileSync(INDEX_PATH, "utf-8").trim();
    if (content) {
      context = `架构决策记录（ADR）索引：\n${content}\n`;
    }
  }

  const output = {
    hookSpecificOutput: {
      hookEventName: "SessionStart",
      additionalContext: context,
    },
  };

  console.log(JSON.stringify(output));
}

main();
