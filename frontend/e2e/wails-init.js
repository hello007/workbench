/**
 * Playwright E2E 的 Wails mock 注入函数。
 *
 * 本模块导出的 injectWailsMocks 会被 Playwright addInitScript 序列化后在
 * 浏览器页面上下文执行（早于应用任何脚本），因此函数体必须自包含：
 * 只能访问入参 returnValues 与浏览器全局，不得引用本文件的其他导入。
 *
 * 真实 Wails 桌面环境由 Go 侧注入两个页面全局对象：
 * - window.go.main.App —— bound method 容器（frontend/wailsjs/go/main/App.js
 *   的每个导出函数都转发到 window['go']['main']['App']['<方法名>']）
 * - window.runtime     —— Wails runtime API（frontend/wailsjs/runtime/runtime.js
 *   的 EventsOn / BrowserOpenURL 等都转发到 window.runtime.<方法名>）
 *
 * vite preview 纯浏览器环境两者均缺失，任何常驻组件（Home.vue 挂载的
 * ActivityBar / FileTreePanel / ContentPanel / AiFunctionPanel 等）在
 * setup / onMounted 同步调用即抛 TypeError，首页渲染中断，故必须补齐。
 *
 * 返回值描述符（returnValues 的 value 形态）：
 * - 纯 JSON 值（含数组）：每次调用 resolve 该值
 * - { __error__: string, __code__?: string }：reject。带 __code__ 时 reject 结构化
 *   {code, message}（对齐 Wails ErrorFormatter 的 AppError 形态），否则 reject Error
 * - { __sequence__: [v1, v2, ...] }：按序返回，序列耗尽后恒返回最后一个值
 * - { __rules__: [{ after: 'Method', value }, ...], __default__: v }：跨方法状态机——
 *   按声明序评估，命中「after 方法此前已被调用过」的规则依次覆盖（后命中覆盖前
 *   命中），全不命中回 __default__。
 *   适合「状态随其他方法调用而切换」的场景（如合并冲突：Merge 后进冲突、
 *   AbortMerge 后回干净），与轮询次数无关
 * - { __value__: v, __events__: [{ event, payload, delayMs? }], __preEvents__?: [...] }：
 *   resolve __value__（缺省 null）并派发 Wails 事件（模拟 AI 任务 queued/started/output/done
 *   等异步事件流）。每次调用都完整派发（无状态消费），delayMs 缺省 0。
 *   __preEvents__（可选）在 resolve 前同步派发，对齐真实后端「先 emit 再返回 bound call」
 *   的时序（如 chat-task:queued/started 先于 RunChat resolve 到达）；__events__ 在
 *   resolve 后按序经 setTimeout 派发（保持异步时序，可编排「运行中→完成」断言窗口）。
 * - { __deferred__: 'key' }：挂起解析器。调用即返回永不自行 settle 的 Promise，并把
 *   { resolve, reject } 按 FIFO 存入页面全局 window.__wailsDeferred[key]；用例先断言
 *   「在途中间态」（行级 loading / 信号量限流在途数 / 进度条），再经 fixtures.js 的
 *   releaseDeferred(page, key, value) 手动放行、pendingDeferredCount(page, key) 读在途数。
 *   用于批量重试编排（信号量 3 限流中间态）与长操作进度事件（素材购物栏合并导出）等
 *   「resolve 时机需由用例控制」的链路；用例结束未放行的挂起随页面销毁丢弃，无泄漏面。
 *
 * 调用记录：每次 bound method 调用都会 push 到 window.__wailsCalls
 * （{method, args}），用例经 fixtures.js 的 getWailsCalls 断言「UI 操作触发了
 * 正确的 Wails 调用与参数」。
 *
 * 事件注册：window.runtime.EventsOn/EventsOnMultiple/EventsOnce 将回调登记到
 * window.__wailsEventHandlers（按事件名分组），派发统一经 dispatch 单点
 * （快照拷贝 + 正序遍历 + per-handler try/catch，见其注释），EventsOff
 * 移除该事件全部回调——语义对齐 Wails runtime；EventsOn 系列返回「按引用
 * 注销本 handler」的闭包（对齐真实 Wails runtime 契约：组件卸载时精准注销
 * 自身监听器，多组件共听同事件不误删其余监听；vitest 侧组件 spec 的 runtime
 * mock 已是该形态，E2E mock 为唯一偏差点，本实现消除该偏差）。
 */

/**
 * 在页面上下文注入 Wails mock。
 * @param {Record<string, unknown>} returnValues 方法名 -> 默认返回值/描述符（纯 JSON，可结构化克隆）
 */
export function injectWailsMocks(returnValues) {
  // bound method 调用记录（按时间序），供用例断言调用链
  window.__wailsCalls = []

  /**
   * 同步派发一个 Wails 事件到全部已注册同名 handler（__preEvents__ /
   * __events__ / runtime.EventsEmit 三处派发点共用单点）：
   * 快照拷贝 + 正序遍历 + per-handler try/catch，语义对齐真实 Wails runtime——
   * - 快照拷贝：EventsOnce 的 splice 自移除只影响 live 数组、不影响本次遍历
   *   序列，消除「forEach live 数组中被移除元素之后的元素索引左移被跳过」；
   *   派发期间新注册的同名 handler 不进本次快照（边缘语义，不加特判）
   * - 正序遍历：保持 handler 按注册序触发的真实 runtime 语义
   * - try/catch：单个 handler 抛错不中断其余同名 handler、不上抛（真实 runtime
   *   事件派发不因订阅者异常中断），错误记 console 便于用例排查
   * @param {string} name 事件名
   * @param {Array} args 事件参数（逐个透传给 handler）
   */
  const dispatch = (name, args) => {
    const handlers = ((window.__wailsEventHandlers || {})[name] || []).slice()
    handlers.forEach((handler) => {
      try {
        handler(...args)
      } catch (e) {
        console.error('[wails-mock] event handler error:', name, e)
      }
    })
  }

  /**
   * 为指定方法名生成 mock 实现：记录调用 + 按描述符决定 resolve/reject。
   * @param {string} method
   */
  const methodFor = (method) => {
    const hasOwn = Object.prototype.hasOwnProperty.call(returnValues, method)
    const value = hasOwn ? returnValues[method] : null
    return (...args) => {
      window.__wailsCalls.push({ method: method, args: args })
      if (
        value && typeof value === 'object' && !Array.isArray(value)
      ) {
        if (value.__error__ !== undefined) {
          const err = value.__code__ !== undefined
            ? { code: value.__code__, message: value.__error__ }
            : new Error(value.__error__)
          return Promise.reject(err)
        }
        if (Array.isArray(value.__rules__)) {
          // 跨方法状态机：按声明序评估规则，命中「after 方法此前已被调用过」的
          // 规则依次覆盖 —— **后命中覆盖前命中**（把更晚发生的状态声明在后）；
          // 全不命中回 __default__（缺省 null）。
          // 用于「状态随其他方法调用而切换」的场景（如合并冲突：Merge 调用后
          // 进入冲突态、AbortMerge 后回到干净态）——GetConflictState 会被多个
          // 触发点（挂载/选仓/开 tab/执行后/中止后）各查一次，用次数序列描述
          // 会随触发点增减而失真（2026-11-03 CI e2e 缺陷根因）。调用记录已在
          // 上方 push，本调用自身也在表内，语义为「此前是否发生过」
          const hasBeenCalled = (m) =>
            (window.__wailsCalls || []).some((c) => c.method === m)
          let resolved = value.__default__ !== undefined ? value.__default__ : null
          for (const rule of value.__rules__) {
            if (rule && typeof rule.after === 'string' && hasBeenCalled(rule.after)) {
              resolved = rule.value !== undefined ? rule.value : resolved
            }
          }
          return Promise.resolve(resolved)
        }
        if (Array.isArray(value.__sequence__)) {
          const seq = value.__sequence__
          // 序列耗尽后恒返回最后一个值（hold last），空序列回退 null
          const next = seq.length > 1 ? seq.shift() : (seq[0] === undefined ? null : seq[0])
          return Promise.resolve(next)
        }
        if (Array.isArray(value.__events__)) {
          // __preEvents__：resolve 前同步派发，对齐真实后端「先 emit 再返回」时序
          // （前端事件 handler 在页面加载即注册，此时回调同步执行）
          const preEvents = Array.isArray(value.__preEvents__) ? value.__preEvents__ : []
          preEvents.forEach((ev) => dispatch(ev.event, [ev.payload]))
          // __events__：resolve 后按序经 setTimeout 派发（保持异步时序，
          // delayMs 支持用例编排「运行中→完成」等中间态断言窗口）
          value.__events__.forEach((ev) => {
            setTimeout(() => {
              dispatch(ev.event, [ev.payload])
            }, ev.delayMs || 0)
          })
          return Promise.resolve(value.__value__ !== undefined ? value.__value__ : null)
        }
        if (typeof value.__deferred__ === 'string') {
          // 挂起解析器：调用即挂起，{resolve, reject} 按 FIFO 入 window.__wailsDeferred[key]，
          // 由用例经 fixtures.js 的 releaseDeferred/pendingDeferredCount 手动放行/读数
          const key = value.__deferred__
          window.__wailsDeferred = window.__wailsDeferred || {}
          const bucket = (window.__wailsDeferred[key] = window.__wailsDeferred[key] || [])
          return new Promise((resolve, reject) => {
            bucket.push({ resolve: resolve, reject: reject })
          })
        }
      }
      return Promise.resolve(value)
    }
  }

  // 登记表内方法 + Proxy 兜底表外方法（同样记录调用、resolve null：
  // 新增组件引用未登记方法时链路不断裂，只需在 wails-mock-defaults.js
  // 为影响 UI 断言的方法补具体返回值）
  const methodCache = Object.create(null)
  for (const method of Object.keys(returnValues)) {
    methodCache[method] = methodFor(method)
  }
  const appProxy = new Proxy(methodCache, {
    get(target, prop) {
      if (typeof prop !== 'string') return undefined
      if (!Object.prototype.hasOwnProperty.call(target, prop)) {
        target[prop] = methodFor(prop)
      }
      return target[prop]
    }
  })
  window.go = { main: { App: appProxy } }

  // window.runtime stub：覆盖前端实际消费的 runtime API（EventsOn/EventsOff/
  // BrowserOpenURL 等，见 wailsjs/runtime/runtime.js 转发表）。
  // EventsOn/EventsOnMultiple/EventsOnce 将回调登记到 window.__wailsEventHandlers
  // （按事件名分组），供 __events__ 描述符派发；EventsOff 移除该事件全部回调。
  // EventsEmit 同步广播到已注册 handler（对齐真实 Wails runtime 语义：后端
  // EventsEmit → 前端全部同名 handler 收到），供用例经 fixtures.js 的
  // emitWailsEvent 驱动「事件先于 promise resolve」的进度中间态（导出/合并等）。
  window.__wailsEventHandlers = Object.create(null)
  const registerHandler = (name, callback, once) => {
    const handlers = (window.__wailsEventHandlers[name] = window.__wailsEventHandlers[name] || [])
    let wrapped
    // 按引用注销本 handler 的闭包：多组件共听同事件时只移除自身，不误删其余监听
    // （对齐真实 Wails runtime 的 EventsOn 返回取消函数契约，组件卸载即精准注销）
    const off = () => {
      const idx = handlers.indexOf(wrapped)
      if (idx >= 0) handlers.splice(idx, 1)
    }
    wrapped = once
      ? (...args) => {
          // once 自移除同样按引用定位：派发期间的 splice 只影响 live 数组，
          // dispatch 的快照遍历序列不受影响（同事件多 handler 不被索引位移跳过）
          off()
          callback(...args)
        }
      : callback
    handlers.push(wrapped)
    return off
  }
  // BrowserOpenURL 是外链打开唯一出口（docs/spec/url-opening.md）：E2E 下不弹真实
  // 系统浏览器，改记入 __wailsCalls（与 bound method 同一调用记录面），供用例经
  // fixtures.js getWailsCalls(page, 'BrowserOpenURL') 断言协议守卫后的转发参数。
  // 注意：桌面/浏览器通道下 window.runtime 均可能被替换，但 E2E 因 addInitScript
  // 已注入 window.go.main.App，installBrowserTransport() 判定桌面模式直接 return，
  // 故本 stub 稳定生效。
  window.runtime = {
    EventsOn: (name, callback) => registerHandler(name, callback, false),
    EventsOnMultiple: (name, callback) => registerHandler(name, callback, false),
    EventsOnce: (name, callback) => registerHandler(name, callback, true),
    EventsOff: (name) => {
      delete window.__wailsEventHandlers[name]
    },
    EventsOffAll: () => {
      window.__wailsEventHandlers = Object.create(null)
    },
    EventsEmit: function (name) {
      dispatch(name, Array.prototype.slice.call(arguments, 1))
    },
    BrowserOpenURL: (url) => {
      (window.__wailsCalls || (window.__wailsCalls = [])).push({ method: 'BrowserOpenURL', args: [url] })
    },
    WindowReload: () => {},
    LogPrint: () => {},
    LogTrace: () => {},
    LogDebug: () => {},
    LogInfo: () => {},
    LogWarning: () => {},
    LogError: () => {}
  }
}
