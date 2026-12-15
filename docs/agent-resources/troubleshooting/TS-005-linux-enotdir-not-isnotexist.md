# Linux 下「父路径是文件」的 open 错误不被 os.IsNotExist 认（降级测试仅 CI Linux 失败）

| 项 | 值 |
|----|----|
| 分类 | 测试与 CI（Go 跨平台错误语义） |
| 创建时间 | 2026-12-15 |

## 现象

`TestOverviewOpenLog_WriteFailureDegrades` 在 CI `test` job（Linux）确定性失败：构造「父路径是普通文件」→ `Record` 写失败降级（预期）→ `ReadAll` 断言不应报错，实际报 `open /tmp/.../blocker/overview_opens.log: not a directory`。本地 Windows 与 CI `test-windows` 全绿。

## 原因

同一非法路径形态，两平台 `os.Open` 返回的错误码不同，`os.IsNotExist` 的判定结果相反：

| 平台 | 错误 | `os.IsNotExist(err)` |
|------|------|----------------------|
| Linux | `ENOTDIR`（"not a directory"） | **false** → ReadAll 返回错误 |
| Windows | `ERROR_PATH_NOT_FOUND`（Go os 层映射进 `fs.ErrNotExist`） | **true** → 按「文件不存在」降级 |

实现只写了 `if os.IsNotExist(err) { return 空 }`，Linux 语义下「父是文件」不走降级分支——写失败降级后立即 ReadAll 的链路仅在 Linux CI 暴露。这是 `syscall.Errno.Is`（unix 侧 `ErrNotExist` 只认 `ENOENT`）与 windows 侧（`ERROR_FILE_NOT_FOUND`/`ERROR_PATH_NOT_FOUND` 均算）的固有语义差。

## 解法

读侧显式归一 ENOTDIR，与「文件不存在」同走降级分支：

```go
f, err := os.Open(l.path)
if os.IsNotExist(err) || errors.Is(err, syscall.ENOTDIR) {
    return []Entry{}, nil
}
```

`syscall.ENOTDIR` 在 Windows syscall 包有常量定义（模拟值，实际错误不会命中），双平台编译安全。先例：`service/overview_open_log.go` `ReadAll`（附双平台差异注释）。

## 验证

- `GOOS=linux go build ./service/` 交叉编译通过。
- `go test ./service/ -run TestOverviewOpenLog -count=1` 本地绿；CI `test` job「后端单元测试」转绿。
- 排查指纹：失败信息含 `not a directory`（而非 `no such file`）、仅 Linux job 失败，即查读侧降级分支是否漏 ENOTDIR。

## 关联

同类「写失败降级后立即读」形态的 service 均适用（SessionService / temp-todo / web-links 等损坏降级读侧若父路径可被文件阻断，须同款归一）。
