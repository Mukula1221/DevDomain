import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { api } from '../lib/api'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import { mainServer, serverTitle } from '../lib/projects'
import { dateTime } from '../lib/time'
import type { Project, ServerRun } from '../lib/types'
import { useSearch } from '../router'
import { Select } from '../ui/controls'
import { Empty, Loading } from '../ui/page'
import { Power } from './power'
import { LogToolbar } from './requests'

const KEEP = 400_000 // 畫面上最多留幾個字，太多會變慢。完整的在檔案裡
const EVERY = 1000

interface Target {
  project: string
  server: string
  copy: string
}

interface Reading {
  runs: ServerRun[] | null
  run: string
  text: string
  error: string
}

const blank: Reading = { runs: null, run: '', text: '', error: '' }

/** 每秒接著上次的位置往下讀。沒有指定是哪一次時，重新啟動過會自動換成新的。 */
function useServerLog({ project, server, copy }: Target, chosen: string, live: boolean): Reading {
  const [reading, setReading] = useState(blank)
  const at = useRef({ run: '', next: 0 })

  useEffect(() => {
    at.current = { run: chosen, next: 0 }
    setReading(blank)
  }, [project, server, copy, chosen])

  useEffect(
    () =>
      poll(async () => {
        const asked = at.current
        try {
          const part = await api.host.log({ project, server, copy, run: asked.run, after: asked.next })
          if (asked !== at.current) return 0 // 等的時候換了一個，重新問
          const newest = part.runs.find((r) => !copy || r.copy === copy)?.id
          if (!chosen && asked.run && newest && newest !== part.run && part.text === '') {
            at.current = { run: newest, next: 0 }
            setReading((old) => ({ ...old, run: newest, text: '' }))
            return 0
          }
          const goesOn = asked.next > 0 && part.from === asked.next
          at.current = { run: part.run, next: part.next }
          setReading((old) => ({ runs: part.runs, run: part.run, text: goesOn ? (old.text + part.text).slice(-KEEP) : part.text, error: '' }))
        } catch (e) {
          setReading((old) => ({ ...old, runs: old.runs ?? [], error: messageOf(e) }))
        }
        return live ? EVERY : null
      }),
    [project, server, copy, chosen, live],
  )
  return reading
}

/** 看起來像錯誤或警告的行，標出來比較好找。 */
function toneOf(line: string): 'bad' | 'warn' | 'own' | undefined {
  if (/^\[\d\d\/\d\d \d\d:\d\d:\d\d\] /.test(line)) return 'own' // DevDomain 自己寫的
  if (/\b(error|failed|exception|fatal|unhandled)\b|錯誤|失敗/i.test(line)) return 'bad'
  if (/\bwarn(ing)?\b|警告/i.test(line)) return 'warn'
}

function Console({ text, words, run }: { text: string; words: string; run: string }) {
  const box = useRef<HTMLDivElement>(null)
  const atEnd = useRef(true)
  const lines = useMemo(() => text.replace(/\n$/, '').split('\n').filter((l) => !words || l.toLowerCase().includes(words)), [text, words])

  // 正在看最後面時才跟著捲，往上找東西的時候不要拉走
  useLayoutEffect(() => {
    if (box.current && atEnd.current) box.current.scrollTop = box.current.scrollHeight
  }, [lines])
  useEffect(() => {
    atEnd.current = true
  }, [run])

  if (words && lines.length === 0) return <Empty>沒有符合條件的記錄。</Empty>
  return (
    <div
      className="console"
      ref={box}
      tabIndex={0}
      role="log"
      aria-label="server log"
      onScroll={(e) => {
        const el = e.currentTarget
        atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
      }}
    >
      {lines.map((line, i) => (
        <div key={i} data-tone={toneOf(line)}>
          {line || ' '}
        </div>
      ))}
    </div>
  )
}

/** 從 DevDomain 啟動的 server 印出來的內容。 */
export function ServerLog({ project }: { project: Project }) {
  const search = useSearch()
  const [server, setServer] = useState(() => new URLSearchParams(search).get('server') || (project.failures[0]?.path ?? mainServer(project)?.path ?? ''))
  const [run, setRun] = useState('')
  const [live, setLive] = useState(true)
  const [query, setQuery] = useState('')
  const [copy, setCopy] = useState(() => new URLSearchParams(search).get('copy') ?? project.failures[0]?.copy ?? '')
  const reading = useServerLog({ project: project.id, server, copy }, run, live)
  const { runs, text, error } = reading
  return (
    <>
      <LogToolbar live={live} onLive={setLive} query={query} onQuery={setQuery}>
        {project.servers.length > 1 && (
          <Select
            aria-label="server"
            value={server}
            options={project.servers.map((s) => [s.path, serverTitle(project, s)] as const)}
            onChange={(next) => {
              setServer(next)
              setRun('')
              setCopy('')
            }}
          />
        )}
        {runs && runs.length > 0 && (
          <Select
            aria-label="哪一次啟動"
            value={reading.run}
            options={runs.map((r) => [r.id, `${dateTime(r.started)} ${r.title}${r.active ? '（在跑）' : ''}`] as const)}
            onChange={setRun}
          />
        )}
      </LogToolbar>
      {error ? (
        <p className="form-error">{error}</p>
      ) : runs === null ? (
        <Loading />
      ) : runs.length === 0 ? (
        <Empty>
          <p>還沒有 log。從這裡啟動的 server 才有，自己開的在它自己的視窗裡。</p>
          <Power project={project} />
        </Empty>
      ) : (
        <Console text={text} words={query.trim().toLowerCase()} run={reading.run} />
      )}
    </>
  )
}
