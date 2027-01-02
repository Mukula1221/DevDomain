// 把網頁裡的錯誤送給 DevDomain，寫進伺服器的 log。接在 connect.js 後面，專案有打開才會有。
;(() => {
  const MOST = 20 // 一秒最多幾則
  const LONGEST = 4000
  const { fetch, console } = window
  const { error: print } = console
  let waiting = []
  let timer

  const write = (value) => {
    if (value instanceof Error) {
      const head = `${value.name}: ${value.message}`
      const stack = value.stack ?? ''
      return stack.startsWith(value.name) ? stack : `${head}\n${stack}`.trim() // Firefox 和 Safari 的 stack 沒有第一行
    }
    if (typeof value !== 'object' || value === null) return String(value)
    try {
      return JSON.stringify(value) ?? String(value)
    } catch {
      return String(value) // 自己指到自己的物件
    }
  }

  /** 照 console 的規則把 %s 這些換掉。React 的錯誤都是這樣寫的。 */
  const format = (args) => {
    const rest = [...args]
    const out = []
    if (typeof rest[0] === 'string') {
      const text = rest.shift()
      out.push(text.replace(/%([sdifoOc%])/g, (all, kind) => (kind === '%' ? '%' : rest.length === 0 ? all : kind === 'c' ? (rest.shift(), '') : write(rest.shift()))))
    }
    return [...out, ...rest.map(write)].join(' ')
  }

  const flush = () => {
    clearTimeout(timer)
    timer = undefined
    const body = JSON.stringify(waiting)
    const leaving = document.visibilityState === 'hidden'
    waiting = []
    if (body === '[]') return
    fetch.call(window, '__PATH__', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body, keepalive: leaving && body.length < 60_000 }).catch(() => {})
  }

  const add = (kind, value) => {
    const text = String(value).replaceAll(location.origin, '').slice(0, LONGEST)
    const last = waiting.at(-1)
    if (last?.kind === kind && last.text === text) {
      last.times++
      return
    }
    if (waiting.length >= MOST) return
    waiting.push({ kind, text, times: 1 })
    timer ??= setTimeout(flush, 1000)
  }

  addEventListener(
    'error',
    (e) => {
      if (e instanceof ErrorEvent) {
        if (/^ResizeObserver loop/.test(e.message)) return // 瀏覽器自己的提醒，不是程式錯了
        add('error', e.error ? write(e.error) : `${e.message} (${e.filename}:${e.lineno}:${e.colno})`)
      } else if (e.target instanceof Element) {
        add('load', e.target.currentSrc || e.target.src || e.target.href || e.target.localName)
      }
    },
    true, // 圖片和程式載入失敗時不會往上傳，要在往下的時候聽
  )
  addEventListener('unhandledrejection', (e) => add('promise', write(e.reason)))
  addEventListener('pagehide', flush)
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush())
  console.error = function (...args) {
    print.apply(this, args)
    try {
      add('console', format(args))
    } catch {
      // 印錯誤的時候不能再出錯
    }
  }
})()
