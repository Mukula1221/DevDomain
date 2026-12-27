import { Check, X } from 'lucide-react'
import type { ReactNode } from 'react'
import type { AppState } from '../lib/types'
import { useRemembered } from '../preferences'
import { Link } from '../router'
import { IconButton } from '../ui/controls'

/** 記住使用者打開過網域，開始的步驟才知道第三步做完了。 */
export function useOpened(): [boolean, () => void] {
  const [value, set] = useRemembered('opened', '')
  return [value !== '', () => value === '' && set('1')]
}

export function useSteps(state: AppState | null, trusted: boolean | null) {
  const [opened] = useOpened()
  return [
    { done: trusted === true, title: '讓瀏覽器信任憑證', text: <><Link to="/cert">照著做一次</Link>，之後打開網域就不會有警告。</> },
    { done: (state?.config?.sites.length ?? 0) + (state?.host.state?.projects.length ?? 0) > 0, title: '把專案的開發 server 開起來', text: '照平常的方式開就好，Visual Studio、npm run dev 都可以。專案會自己出現在這裡。' },
    { done: opened, title: '點網域打開', text: '看到的就是你的專案，網址是 https。' },
  ]
}

export function Steps({ steps }: { steps: { done: boolean; title: string; text: ReactNode }[] }) {
  return (
    <ol className="guide-steps">
      {steps.map((s, i) => (
        <li key={s.title} data-done={s.done || undefined}>
          <span aria-hidden="true">{s.done ? <Check /> : i + 1}</span>
          <div>
            <b>
              {s.title}
              {s.done && <span className="sr-only">，已完成</span>}
            </b>
            {!s.done && <p>{s.text}</p>}
          </div>
        </li>
      ))}
    </ol>
  )
}

/** 第一次使用的步驟要不要出現。做完或關掉就不再出現，之後在「說明」頁看得到。 */
export function useGuide(state: AppState | null, trusted: boolean | null): boolean {
  const [closed] = useRemembered('guide', '')
  const steps = useSteps(state, trusted)
  return state !== null && closed === '' && steps.some((s) => !s.done)
}

export function Guide({ state, trusted }: { state: AppState; trusted: boolean | null }) {
  const [, setGuide] = useRemembered('guide', '')
  const steps = useSteps(state, trusted)
  return (
    <section className="guide" aria-label="開始使用">
      <header>
        <h2>開始使用</h2>
        <IconButton label="不再顯示" onClick={() => setGuide('closed')}>
          <X />
        </IconButton>
      </header>
      <Steps steps={steps} />
    </section>
  )
}
