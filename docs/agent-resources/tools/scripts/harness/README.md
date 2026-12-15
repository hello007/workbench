# Harness 运行时脚本与工具箱

项目专属的 Agent Harness 基础设施工具集合，负责会话启动钩子注入与临时记忆自动化巡检。

所有脚本零外部依赖，使用 Node.js 与 Python 标准库。

## 目录结构

```text
harness/
├── temp-memory-check.py             # 临时会话记忆巡检脚本（检查到期日与条目计数）
├── merge-settings.py                # .claude/settings.json 5 个管理字段条目级合并
└── hooks/                           # 生命周期钩子脚本
    ├── load-workflow.js             # SessionStart: 动态注入当前选中的工作流到会话上下文
    ├── load-adr-index.js            # SessionStart: 动态注入 ADR 架构决策索引
    ├── check-convention-sync.js     # Stop: 检查 conventions 与 rules/OCR 规则是否同步，未同步则阻止结束
    └── inject-temp-memory-alerts.py # SessionStart: 检查并注入临时记忆超期告警
```

## 脚本说明

### 1. temp-memory-check.py

检查 `docs/agent-resources/temp-memory/` 下各临时记忆文件的审核日期，超过阈值未审核则输出提醒；同时校验 frontmatter 的 `item_count` 与正文实际条目数是否一致。

```bash
# 输出结构化 JSON（默认）
python docs/agent-resources/tools/scripts/harness/temp-memory-check.py

# 输出纯文本摘要（供 hook 拼接）
python docs/agent-resources/tools/scripts/harness/temp-memory-check.py --summary

# 自定义到期阈值（默认 5 天）
python docs/agent-resources/tools/scripts/harness/temp-memory-check.py --days 7
```

### 2. merge-settings.py

把模板 `.claude/settings.json` 的 5 个管理字段（`permissions` / `enabledMcpjsonServers` / `enabledPlugins` / `extraKnownMarketplaces` / `hooks`）按条目级合并进目标工程：先归一本产品旧 hook 条目，再只追加缺失条目，保留第三方插件与用户自定义配置。目标文件不存在时按模板整份写入。

```bash
# 只输出变更摘要，不写盘
python docs/agent-resources/tools/scripts/harness/merge-settings.py \
  --settings .claude/settings.json \
  --template <skill>/assets/base/.claude/settings.json \
  --dry-run

# 实跑合并
python docs/agent-resources/tools/scripts/harness/merge-settings.py \
  --settings .claude/settings.json \
  --template <skill>/assets/base/.claude/settings.json
```

### 3. 生命周期钩子（hooks/）

在 `.claude/settings.json` 的 `hooks` 中注册生效：
- **`load-workflow.js`**（SessionStart）：读取 `AGENT_WORKFLOWS` 环境变量，自动将对应工作流正文挂载至会话上下文；
- **`load-adr-index.js`**（SessionStart）：读取 `docs/agent-resources/index-adr.md`，向会话注入项目既有决策索引；
- **`check-convention-sync.js`**（Stop）：比较 `conventions/*.md` 与派生物（`.claude/rules/<同名>.md`、`.opencodereview/rule.json`）的修改时间，存在源文件比派生物新（或派生物缺失）时输出 `decision: block` 阻止回合结束，指示调用项目级技能 `absf-convention-sync`（名称裸写，不加插件前缀）；conventions 目录不存在时静默放行；
- **`inject-temp-memory-alerts.py`**（SessionStart）：调用 `temp-memory-check.py --summary`，若有超期未审条目，自动注入 `<temp-memory-alerts>` 告警。

Stop hook 注册片段：

```json
"Stop": [
  {
    "hooks": [
      {
        "type": "command",
        "command": "node docs/agent-resources/tools/scripts/harness/hooks/check-convention-sync.js",
        "timeout": 10
      }
    ]
  }
]
```
