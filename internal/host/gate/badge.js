// 在網頁的右下角標示現在看的是哪個分支。接在 connect.js 後面，專案有打開才會有。
;(() => {
  if (window.top !== window) return // 只標在最外面那一頁
  const show = () => {
    const box = document.createElement('devdomain-badge')
    const root = box.attachShadow({ mode: 'closed' }) // 網頁的樣式不會影響到，也不會影響網頁
    const style = document.createElement('style')
    style.textContent = `
      :host { all: initial !important; position: fixed !important; inset: auto 12px 12px auto !important; z-index: 2147483647 !important; }
      button { all: unset; box-sizing: border-box; display: block; max-width: min(320px, 60vw); overflow: hidden; padding: 6px 12px; border-radius: 999px; background: __COLOR__; box-shadow: 0 0 0 1px #fff8, 0 2px 8px #0004; color: #fff; font: 600 12px/1.4 system-ui, sans-serif; text-overflow: ellipsis; white-space: nowrap; cursor: pointer; opacity: .9; }
      button:hover { opacity: 1; }
      button:focus-visible { outline: 2px solid #fff; outline-offset: -4px; }
      @media print { :host { display: none !important; } }`
    const button = document.createElement('button')
    button.type = 'button'
    button.textContent = __BRANCH__
    button.title = __HIDE__
    button.addEventListener('click', () => box.remove())
    root.append(style, button)
    document.documentElement.append(box)
  }
  // 等網頁自己都放好了才放，React 接手畫面的時候才不會對不起來
  if (document.readyState === 'complete') setTimeout(show)
  else addEventListener('load', () => setTimeout(show))
})()
