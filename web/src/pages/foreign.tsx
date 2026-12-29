import { useState } from 'react'
import { api } from '../lib/api'
import { optionLabels } from '../lib/labels'
import { list, t } from '../lib/lang'
import { describeAction } from '../lib/sites'
import { ruleName } from '../lib/targets'
import type { Config, ForeignPlan, Found, LeftOut, Options, Site } from '../lib/types'
import { useApp } from '../state'
import { Button, Check, Field, Text } from '../ui/controls'
import { Dialog } from '../ui/overlay'

/** 使用者可以改的：要不要加，和要叫什麼。 */
interface Choice {
  on: boolean
  domains: string
}

const split = (text: string) => text.toLowerCase().split(/[\s,、]+/).filter(Boolean)
const full = (domain: string) => (domain.includes('.') ? domain : `${domain}.localhost`)

/** 改了名稱之後，別的網域轉到它的也要跟著改。 */
export function rename(sites: Site[], names: Map<string, string>): Site[] {
  const fix = <T extends { type: string; redirectTo: string }>(a: T): T => {
    const host = /^https:\/\/([^/]+)/.exec(a.redirectTo)?.[1]
    const to = host && names.get(host)
    return a.type === 'redirect' && to ? { ...a, redirectTo: a.redirectTo.replace(host, to) } : a
  }
  return sites.map((s) => fix({ ...s, rules: s.rules.map(fix) }))
}

const quiet: (keyof Options)[] = ['https', 'custom', 'passwordHash']

function Left({ all }: { all: LeftOut[] }) {
  return (
    <ul className="left-out">
      {all.map((l, i) => (
        <li key={i}>
          <span>{t('第{line}行：{why}', l.line, l.why)}</span>
          <code dir="ltr">{l.text}</code>
        </li>
      ))}
    </ul>
  )
}

function One({ found, choice, taken, usual, onChange }: { found: Found; choice: Choice; taken: string[]; usual: Options; onChange: (c: Choice) => void }) {
  const { site, names, left, problems, waits } = found
  const labels = optionLabels()
  const also = (Object.keys(labels) as (keyof Options)[]).filter((k) => !quiet.includes(k) && JSON.stringify(site.options[k]) !== JSON.stringify(usual[k])).map((k) => labels[k])
  const error = problems.length > 0 ? t('不能加進來：{why}', problems.join(' ')) : taken.length > 0 ? t('已經有{names}了，要換一個名稱', list(taken)) : ''
  return (
    <li className="found" data-off={!choice.on || undefined}>
      <Check checked={choice.on} label={names.length > 0 ? list(names) : t('第{line}行', found.line)} onChange={(on) => onChange({ ...choice, on })} />
      <Field label={t('網域')} error={error}>
        {(p) => <Text {...p} value={choice.domains} onChange={(domains) => onChange({ on: true, domains })} />}
      </Field>
      <dl className="changes">
        <dt>{t('接到哪裡')}</dt>
        <dd>
          <span>
            <bdi>{describeAction(site)}</bdi>
          </span>
          {site.rules.map((r, i) => (
            <span key={i}>
              <bdi>{[`${ruleName(r)} → ${describeAction(r)}`, r.rewrite ? t('換成{path}', r.rewrite) : r.stripPrefix ? t('去掉{path}', r.path) : ''].filter(Boolean).join(' · ')}</bdi>
            </span>
          ))}
        </dd>
        {also.length > 0 && (
          <>
            <dt>{t('也設好了')}</dt>
            <dd>{list(also)}</dd>
          </>
        )}
        {site.options.custom && (
          <>
            <dt>{labels.custom}</dt>
            <dd>
              <pre dir="ltr">{site.options.custom}</pre>
            </dd>
          </>
        )}
        {left.length > 0 && (
          <>
            <dt>{t('要注意的')}</dt>
            <dd>
              <Left all={left} />
            </dd>
          </>
        )}
      </dl>
      {waits && <p className="fine">{t('會先暫停。看過資料夾和密碼，再按「恢復」。')}</p>}
    </li>
  )
}

/** 匯入 nginx 或 Caddy 的設定檔。先列出會加進什麼，現有的網域不會動。 */
export function Foreign({ plan, config, usual, onClose }: { plan: ForeignPlan; config: Config; usual: Options; onClose: () => void }) {
  const { run, notify, isBusy } = useApp()
  const [choices, setChoices] = useState<Choice[]>(() => plan.sites.map((f) => ({ on: f.taken.length === 0 && f.problems.length === 0, domains: f.site.domains.join(' ') })))
  const domains = choices.map((c) => split(c.domains).map(full))
  const now = new Set(config.sites.flatMap((s) => s.domains))
  const takenBy = (i: number) => domains[i]!.filter((d) => now.has(d) || domains.some((other, j) => j < i && choices[j]!.on && other.includes(d)))
  const chosen = plan.sites.flatMap((f, i) => (choices[i]!.on && f.problems.length === 0 && domains[i]!.length > 0 && takenBy(i).length === 0 ? [{ ...f.site, domains: domains[i]! }] : []))
  const load = async () => {
    const names = new Map(plan.sites.map((f, i) => [f.site.domains[0]!, domains[i]![0] ?? '']))
    const { waiting } = await api.importConfig({ ...config, sites: rename(chosen, names), forwards: [] }, true)
    if (waiting.length > 0) notify(t('{names}先暫停了。看過資料夾和密碼，再按「恢復」。', list(waiting)), 'bad')
  }
  return (
    <Dialog
      title={plan.from === 'nginx' ? t('匯入 nginx 的設定') : t('匯入 Caddyfile')}
      wide
      onClose={onClose}
      footer={
        <>
          <Button data-first="" onClick={onClose}>
            {t('取消')}
          </Button>
          <Button tone="fill" busy={isBusy('import')} disabled={chosen.length === 0} onClick={async () => (await run('import', load, { done: t('已加進{what}', t('{n}個網域', chosen.length)) })) && onClose()}>
            {t('加進{what}', t('{n}個網域', chosen.length))}
          </Button>
        </>
      }
    >
      <ul className="found-list">
        {plan.sites.map((f, i) => (
          <One key={i} found={f} choice={choices[i]!} taken={takenBy(i)} usual={usual} onChange={(c) => setChoices(choices.map((x, j) => (j === i ? c : x)))} />
        ))}
      </ul>
      {(plan.left.length > 0 || plan.unused.length > 0) && (
        <dl className="changes">
          {plan.left.length > 0 && (
            <>
              <dt>{t('沒有加進來')}</dt>
              <dd>
                <Left all={plan.left} />
              </dd>
            </>
          )}
          {plan.unused.length > 0 && (
            <>
              <dt>{t('在這裡用不到')}</dt>
              <dd>
                <bdi>{plan.unused.join(' ')}</bdi>
              </dd>
            </>
          )}
        </dl>
      )}
    </Dialog>
  )
}
