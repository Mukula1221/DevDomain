/** 每隔一段時間做一次。畫面切走就停，切回來馬上做。work 回傳下一次要隔幾毫秒，null 是不用再做。回傳停止用的函式。 */
export function poll(work: () => Promise<number | null>): () => void {
  const stop = () => {
    stopped = true
    window.clearTimeout(timer)
    document.removeEventListener('visibilitychange', tick)
  }
  let timer = 0
  let busy = false
  let stopped = false
  const tick = async () => {
    window.clearTimeout(timer)
    if (busy || stopped || document.hidden) return
    busy = true
    const next = await work()
    busy = false
    if (next === null) stop() // 不停掉的話，切回這個分頁時會再做一次
    else if (!stopped) timer = window.setTimeout(tick, next)
  }
  document.addEventListener('visibilitychange', tick)
  void tick()
  return stop
}
