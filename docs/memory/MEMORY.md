# Memory Index

- [WorkBench 数据写入约束](workbench-data-write-constraint.md) — 手改产物 JSON 前仍须关闭 workbench.exe（整体覆盖模型不变）；崩溃截断损坏已由原子写消除（2026-09-24 收口）
- [任务收口流程](../AGENTS.md) — 任务收口统一走 /aof-finish，提交走 /aof-commit（2026-12-14 trellis 卸载，原 Trellis 收尾入口条目随迁失效删除）
