import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

vi.mock('element-plus', () => ({
  ElMessage: {
    warning: vi.fn(),
    error: vi.fn(),
    success: vi.fn(),
    info: vi.fn()
  }
}))

import { ElMessage } from 'element-plus'
import { handleError, handleGitError, isGitOperationInProgress, ErrorCode } from '../error'

describe('error', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  afterEach(() => {
    vi.restoreAllMocks()
  })

  describe('handleError - code 路径（Wails ErrorFormatter 结构化对象）', () => {
    it('GitInProgress code 弹 warning 且不拼前缀', () => {
      const err = { code: ErrorCode.GitInProgress, message: '该仓库有 Git 操作进行中，请稍后重试' }
      handleError('提交失败: ', err)
      expect(ElMessage.warning).toHaveBeenCalledTimes(1)
      expect(ElMessage.warning).toHaveBeenCalledWith('该仓库有 Git 操作进行中，请稍后重试')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })

    it('无 code 的结构化对象走 error 并拼前缀', () => {
      const err = { message: '网络超时' }
      handleError('推送失败: ', err)
      expect(ElMessage.error).toHaveBeenCalledWith('推送失败: 网络超时')
      expect(ElMessage.warning).not.toHaveBeenCalled()
    })

    it('GitLocked code 弹 warning 引导且不拼前缀（锁残留分流，非 error）', () => {
      const err = {
        code: ErrorCode.GitLocked,
        message: 'Git 锁文件被占用：D:/repo/.git/index.lock。若确认没有其他 Git 进程正在操作该仓库（如编辑器打开的 git commit），可手动删除该文件后重试。'
      }
      handleError('提交失败: ', err)
      expect(ElMessage.warning).toHaveBeenCalledTimes(1)
      expect(ElMessage.warning).toHaveBeenCalledWith(err.message)
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })

  describe('handleError - 兼容裸 Error 路径', () => {
    it('裸 Error 无 code 走 error', () => {
      handleError('拉取失败: ', new Error('认证失败'))
      expect(ElMessage.error).toHaveBeenCalledWith('拉取失败: 认证失败')
    })

    it('null/undefined 回退空字符串', () => {
      handleError('操作失败: ', null)
      expect(ElMessage.error).toHaveBeenCalledWith('操作失败: ')
    })

    it('字符串错误回退 String()', () => {
      handleError('操作失败: ', '字符串错误')
      expect(ElMessage.error).toHaveBeenCalledWith('操作失败: 字符串错误')
    })
  })

  describe('handleError - 兜底：message 字段缺失/非字符串的对象形态', () => {
    it('无 message 字段的普通对象产出 JSON 摘要而非 "[object Object]"', () => {
      handleError('操作失败: ', { code: 'E_X' })
      expect(ElMessage.error).toHaveBeenCalledWith('操作失败: {"code":"E_X"}')
    })

    it('message 字段为非字符串值时整体 JSON 序列化', () => {
      handleError('操作失败: ', { code: 'E_Y', message: { detail: '结构化详情' } })
      expect(ElMessage.error).toHaveBeenCalledWith(
        '操作失败: {"code":"E_Y","message":{"detail":"结构化详情"}}'
      )
    })

    it('循环引用对象不抛错（退回 String()）', () => {
      const circular = {}
      circular.self = circular
      expect(() => handleError('操作失败: ', circular)).not.toThrow()
      expect(ElMessage.error).toHaveBeenCalledTimes(1)
    })

    it('字符串错误仍走 String() 原样', () => {
      handleError('操作失败: ', '裸字符串')
      expect(ElMessage.error).toHaveBeenCalledWith('操作失败: 裸字符串')
    })
  })

  describe('isGitOperationInProgress', () => {
    it('code 路径识别', () => {
      expect(isGitOperationInProgress({ code: ErrorCode.GitInProgress, message: 'x' })).toBe(true)
    })

    it('文案路径兜底（未迁移裸 Error）', () => {
      expect(isGitOperationInProgress(new Error('该仓库有 Git 操作进行中，请稍后重试: D:/repo'))).toBe(true)
    })

    it('普通失败不识别', () => {
      expect(isGitOperationInProgress({ code: null, message: '普通失败' })).toBe(false)
      expect(isGitOperationInProgress(new Error('提交失败'))).toBe(false)
    })

    it('null/undefined 返回 false', () => {
      expect(isGitOperationInProgress(null)).toBe(false)
      expect(isGitOperationInProgress(undefined)).toBe(false)
    })
  })

  describe('AI 对话委派错误码登记（ACP P1 阶段 7 / P2 Q3 DAG）', () => {
    it('E_CHAT_DELEGATE_CONFLICT / E_CHAT_DELEGATE_NOT_FOUND / E_CHAT_DELEGATE_CYCLE 取值与后端一致', () => {
      expect(ErrorCode.ChatDelegateConflict).toBe('E_CHAT_DELEGATE_CONFLICT')
      expect(ErrorCode.ChatDelegateNotFound).toBe('E_CHAT_DELEGATE_NOT_FOUND')
      expect(ErrorCode.ChatDelegateCycle).toBe('E_CHAT_DELEGATE_CYCLE')
    })

    it('三码均为预期拒绝类（进 WARNING_CODES），handleError 走 warning 分流不拼前缀', () => {
      handleError('委派失败: ', { code: ErrorCode.ChatDelegateConflict, message: '同一 requestId 的委派参数冲突' })
      handleError('委派失败: ', { code: ErrorCode.ChatDelegateNotFound, message: '委派任务不存在' })
      handleError('委派失败: ', { code: ErrorCode.ChatDelegateCycle, message: '依赖关系成环' })
      expect(ElMessage.warning).toHaveBeenCalledTimes(3)
      expect(ElMessage.warning).toHaveBeenNthCalledWith(1, '同一 requestId 的委派参数冲突')
      expect(ElMessage.warning).toHaveBeenNthCalledWith(2, '委派任务不存在')
      expect(ElMessage.warning).toHaveBeenNthCalledWith(3, '依赖关系成环')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })

  describe('worktree 隔离错误码登记（ACP P2 Q1）', () => {
    it('三码取值与后端一致', () => {
      expect(ErrorCode.ChatWorktreeCreateFailed).toBe('E_CHAT_WORKTREE_CREATE_FAILED')
      expect(ErrorCode.ChatWorktreeRemoveFailed).toBe('E_CHAT_WORKTREE_REMOVE_FAILED')
      expect(ErrorCode.ChatWorktreeNotGitRepo).toBe('E_CHAT_WORKTREE_NOT_GIT_REPO')
    })

    it('三码均为预期拒绝类（进 WARNING_CODES），handleError 走 warning 分流不拼前缀', () => {
      handleError('委派失败: ', { code: ErrorCode.ChatWorktreeCreateFailed, message: '创建 worktree 失败' })
      handleError('清理失败: ', { code: ErrorCode.ChatWorktreeRemoveFailed, message: '回收 worktree 失败' })
      handleError('委派失败: ', { code: ErrorCode.ChatWorktreeNotGitRepo, message: '父会话目录不是 Git 仓库' })
      expect(ElMessage.warning).toHaveBeenCalledTimes(3)
      expect(ElMessage.warning).toHaveBeenNthCalledWith(1, '创建 worktree 失败')
      expect(ElMessage.warning).toHaveBeenNthCalledWith(2, '回收 worktree 失败')
      expect(ElMessage.warning).toHaveBeenNthCalledWith(3, '父会话目录不是 Git 仓库')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })

  describe('IP 封禁域新增错误码登记（连接管控八期）', () => {
    it('E_IP_BAN_CIDR_INVALID / E_IP_BAN_CIDR_WHITELISTED 取值与后端一致', () => {
      expect(ErrorCode.IPBanCidrInvalid).toBe('E_IP_BAN_CIDR_INVALID')
      expect(ErrorCode.IPBanCidrWhitelisted).toBe('E_IP_BAN_CIDR_WHITELISTED')
    })

    it('两码均为预期拒绝类（进 WARNING_CODES），handleError 走 warning 分流不拼前缀', () => {
      handleError('封禁失败: ', { code: ErrorCode.IPBanCidrInvalid, message: '网段格式无效' })
      handleError('封禁失败: ', { code: ErrorCode.IPBanCidrWhitelisted, message: '网段被白名单完全覆盖' })
      expect(ElMessage.warning).toHaveBeenCalledTimes(2)
      expect(ElMessage.warning).toHaveBeenNthCalledWith(1, '网段格式无效')
      expect(ElMessage.warning).toHaveBeenNthCalledWith(2, '网段被白名单完全覆盖')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })

  describe('素材拆分落点归属冲突错误码（落点归属校验）', () => {
    it('E_ASSETS_SPLIT_OUTPUT_CONFLICT 取值与后端一致', () => {
      expect(ErrorCode.AssetsSplitOutputConflict).toBe('E_ASSETS_SPLIT_OUTPUT_CONFLICT')
    })

    it('预期拒绝类（进 WARNING_CODES），handleError 走 warning 分流不拼前缀', () => {
      handleError('拆分失败: ', { code: ErrorCode.AssetsSplitOutputConflict, message: '该源文件的拆分产物目录已被另一源文件占用（B.pptx），请先改名或移动后再拆分' })
      expect(ElMessage.warning).toHaveBeenCalledWith('该源文件的拆分产物目录已被另一源文件占用（B.pptx），请先改名或移动后再拆分')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })

  describe('handleGitError 兼容别名', () => {
    it('与 handleError 行为一致', () => {
      const err = { code: ErrorCode.GitInProgress, message: '操作进行中' }
      handleGitError('前缀: ', err)
      expect(ElMessage.warning).toHaveBeenCalledWith('操作进行中')
      expect(ElMessage.error).not.toHaveBeenCalled()
    })
  })
})
