import { createContext, type ReactNode, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react'
import { api } from './lib/api'
import { auto, change as changeLang, resolve } from './lib/lang'
import { messageOf } from './lib/problems'
import type { Preferences } from './lib/types'
import { useApp } from './state'

/** 只改有寫的。view 的值是 null 就忘掉。 */
interface PreferenceChange {
  mode?: Preferences['mode']
  color?: Preferences['color']
  lang?: string
  view?: Record<string, string | null>
}

function merge(old: Preferences, { view, ...rest }: PreferenceChange): Preferences {
  const next = { ...old, ...rest, view: { ...old.view } }
  for (const [name, value] of Object.entries(view ?? {})) {
    if (value === null) delete next.view[name]
    else next.view[name] = value
  }
  return next
}

/** 後端送出網頁時就寫在最外層，不用等第一次讀取，畫面才不會閃一下。 */
function first(): Preferences {
  const { mode = 'auto', color = 'blue', lang = auto, view = '{}' } = document.documentElement.dataset
  return { mode, color, lang, view: JSON.parse(view) } as Preferences
}

const Context = createContext<{ preferences: Preferences; change: (part: PreferenceChange) => void } | null>(null)

export function usePreferences() {
  const value = useContext(Context)
  if (!value) throw new Error('PreferencesProvider')
  return value
}

/** 記住某個畫面上次選的東西。 */
export function useRemembered(name: string, fallback: string): [string, (value: string) => void] {
  const { preferences, change } = usePreferences()
  return [preferences.view[name] ?? fallback, useCallback((value: string) => change({ view: { [name]: value === fallback ? null : value } }), [change, name, fallback])]
}

export function PreferencesProvider({ children }: { children: ReactNode }) {
  const { state, refresh, notify } = useApp()
  const [start] = useState(first)
  const [pending, setPending] = useState<PreferenceChange[]>([]) // 改了還沒存好的，先套用在畫面上
  const last = useRef(Promise.resolve()) // 一個一個送，同時送的話先改的可能後到
  const saved = state?.preferences ?? start
  const preferences = useMemo(() => pending.reduce(merge, saved), [saved, pending])

  useEffect(() => {
    document.documentElement.dataset.mode = preferences.mode
    document.documentElement.dataset.color = preferences.color
  }, [preferences.mode, preferences.color])

  // 在別的分頁換了語言，這裡也會跟著換
  useEffect(() => {
    changeLang(resolve(preferences.lang)).catch((e) => notify(messageOf(e), 'bad'))
  }, [preferences.lang, notify])

  const change = useCallback(
    (part: PreferenceChange) => {
      setPending((all) => [...all, part])
      last.current = last.current.then(async () => {
        try {
          await api.savePreferences(part)
          await refresh()
        } catch (e) {
          notify(messageOf(e), 'bad')
        } finally {
          setPending((all) => all.filter((p) => p !== part))
        }
      })
    },
    [refresh, notify],
  )
  return <Context value={useMemo(() => ({ preferences, change }), [preferences, change])}>{children}</Context>
}
