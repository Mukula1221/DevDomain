// DevDomain 加進頁面的程式：打到 localhost:5000 的請求，改送到對應的網域。
// 從 https 網域打開頁面時，後端只認得平常的網址，直接連會被瀏覽器擋下來。
;(() => {
  const table = __TABLE__
  const fix = (input) => {
    let url
    try {
      url = new URL(input instanceof Request ? input.url : input, document.baseURI)
    } catch {
      return null
    }
    const to = Object.hasOwn(table, url.host) ? table[url.host] : ''
    if (!to || !/^(http|ws)s?:$/.test(url.protocol)) return null
    return (url.protocol.startsWith('ws') ? 'wss://' : 'https://') + to + url.pathname + url.search + url.hash
  }

  const { fetch, XMLHttpRequest, navigator } = window
  // 不能直接 new Request(新網址, 舊的 Request)。Firefox 不會帶內容過去，POST 會變成空的。
  const copy = async (old, url) => {
    const { method, headers, mode, credentials, cache, redirect, keepalive, signal } = old
    const body = method === 'GET' || method === 'HEAD' ? undefined : await old.clone().arrayBuffer()
    return new Request(url, { method, headers, mode, credentials, cache, redirect, keepalive, signal, body })
  }
  window.fetch = async function (input, init) {
    const url = fix(input)
    if (!url) return fetch.call(window, input, init)
    return fetch.call(window, input instanceof Request ? await copy(input, url) : url, init)
  }
  const { open } = XMLHttpRequest.prototype
  XMLHttpRequest.prototype.open = function (method, url, ...rest) {
    return open.call(this, method, fix(url) ?? url, ...rest)
  }
  for (const name of ['WebSocket', 'EventSource']) {
    window[name] = new Proxy(window[name], {
      construct: (target, [url, ...rest], self) => Reflect.construct(target, [fix(url) ?? url, ...rest], self),
    })
  }
  const { sendBeacon } = navigator
  navigator.sendBeacon = (url, data) => sendBeacon.call(navigator, fix(url) ?? url, data)
})()
