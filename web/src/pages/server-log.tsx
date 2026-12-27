import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { api } from '../lib/api'
import { messageOf } from '../lib/problems'
import { after, serverTitle } from '../lib/projects'
import { dateTime } from '../lib/time'
import type { Project, ServerRun } from '../lib/types'
import { Select } from '../ui/controls'

const KEEP = 400_000 // 畫面上最多留幾個字，太多會變慢。完整的在檔案裡

export interface LogTarget {
  project: string
  server: string
  copy: string
}

export interface Reading {
  runs: ServerRun[] | null
  run: string
  text: string
  error: string
}

const blank: Reading = { runs: null, run: '', text: '', error: '' }

/** 每秒接著上次的位置往下讀。沒有指定是哪一次時，重新啟動過會自動換成新的。 */
export function useServerLog({ project, server, copy }: LogTarget, chosen: string, live: boolean): Reading {
  const [reading, setReading] = useState(blank)
  const at = useRef({ run: '', next: 0 })

  useEffect(() => {
    at.current = { run: chosen, next: 0 }
    setReading(blank)
  }, [project, server, copy, chosen])

  useEffect(() => {
    if (!project) return
    let timer = 0
    let stopped = false
    const tick = async () => {
      window.clearTimeout(timer)
      if (document.hidden) return
      try {
        const asked = at.current
        const part = await api.host.log({ project, server, copy, run: asked.run, after: asked.next })
        if (stopped) return
        const newest = part.runs.find((r) => !copy || r.copy === copy)?.id
        if (!chosen && asked.run && newest && newest !== part.run && part.text === '') {
          at.current = { run: newest, next: 0 }
          setReading((old) => ({ ...old, run: newest, text: '' }))
          return void tick()
        }
        const goesOn = asked.next > 0 && part.from === asked.next
        at.current = { run: part.run, next: part.next }
        setReading((old) => ({ runs: part.runs, run: part.run, text: goesOn ? (old.text + part.text).slice(-KEEP) : part.text, error: '' }))
      } catch (e) {
        if (!stopped) setReading((old) => ({ ...old, runs: old.runs ?? [], error: messageOf(e) }))
      }
      if (!stopped && live) timer = window.setTimeout(tick, 1000)
    }
    void tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      stopped = true
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [project, server, copy, chosen, live])
  return reading
}

const encode = (p: string, s: string) => JSON.stringify([p, s])

interface PickerProps {
  projects: Project[]
  target: LogTarget
  reading: Reading
  onTarget: (t: LogTarget) => void
  onRun: (id: string) => void
}

/** 選哪一個 server、哪一次啟動。 */
export function ServerLogPicker({ projects, target, reading: { runs, run }, onTarget, onRun }: PickerProps) {
  return (
    <>
      <Select
        aria-label="server"
        value={encode(target.project, target.server)}
        options={projects.flatMap((p) => p.servers.map((s) => [encode(p.id, s.path), p.servers.length > 1 ? `${p.name} 的${after(serverTitle(p, s))}` : p.name] as const))}
        onChange={(v) => {
          const [project, server] = JSON.parse(v) as [string, string]
          onTarget({ project, server, copy: '' })
        }}
      />
      {runs && runs.length > 0 && (
        <Select aria-label="哪一次啟動" value={run} options={runs.map((r) => [r.id, `${dateTime(r.started)} ${r.title}${r.active ? '（在跑）' : ''}`] as const)} onChange={onRun} />
      )}
    </>
  )
}

export function ServerLog({ reading: { runs, run, text, error }, words }: { reading: Reading; words: string }) {
  const box = useRef<HTMLPreElement>(null)
  const atEnd = useRef(true)

  // 正在看最後面時才跟著捲，往上找東西的時候不要拉走
  useLayoutEffect(() => {
    if (box.current && atEnd.current) box.current.scrollTop = box.current.scrollHeight
  }, [text, words])
  useEffect(() => {
    atEnd.current = true
  }, [run])

  if (runs === null) return <div className="skeleton" role="status" aria-label="讀取中" />
  if (error) return <p className="form-error">{error}</p>
  if (runs.length === 0) return <p className="empty">還沒有 log。從 DevDomain 啟動的 server 才有，自己開的在它自己的視窗裡。</p>
  const lines = words ? text.split('\n').filter((line) => line.toLowerCase().includes(words)) : null
  if (lines?.length === 0) return <p className="empty">沒有符合條件的記錄。</p>
  return (
    <pre
      className="console"
      ref={box}
      tabIndex={0}
      aria-label="server log"
      onScroll={(e) => {
        const el = e.currentTarget
        atEnd.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
      }}
    >
      {lines ? lines.join('\n') : text}
    </pre>
  )
}
