import { Plus, Trash2 } from 'lucide-react'
import { t } from '../lib/lang'
import type { FieldErrors } from '../lib/problems'
import { conditionKinds, conditionOps, needsValue } from '../lib/targets'
import type { Condition, Rule, Site } from '../lib/types'
import { Button, Check, Field, IconButton, Select, Text } from '../ui/controls'
import { ActionFields } from './action-fields'
import { turnInto, useTypes } from './types'

const examples: Record<Condition['kind'], [name: string, value: string]> = { method: ['', 'POST PUT'], header: ['X-Version', '2'], query: ['debug', '1'], cookie: ['beta', '1'] }

/** 除了路徑，還要符合什麼。 */
function Conditions({ value, error, onChange }: { value: Condition[]; error?: string; onChange: (when: Condition[]) => void }) {
  const set = (i: number, part: Partial<Condition>) => onChange(value.map((c, j) => (j === i ? { ...c, ...part } : c)))
  return (
    <Field label={t('條件')} tip={t('全部符合才照這條規則。')} error={error}>
      <div className="stack">
        {value.map((c, i) => {
          const [name, content] = examples[c.kind]
          return (
            <div className="row condition" key={i}>
              <Select aria-label={t('看哪裡')} value={c.kind} options={conditionKinds()} onChange={(kind) => set(i, kind === 'method' ? { kind, name: '', op: 'is' } : { kind })} />
              {c.kind !== 'method' && <Text aria-label={t('條件的名稱')} placeholder={name} value={c.name} autoCapitalize="none" onChange={(next) => set(i, { name: next })} />}
              <Select aria-label={t('怎麼比')} value={c.op} options={conditionOps(c.kind)} onChange={(op) => set(i, { op })} />
              {needsValue(c) && <Text aria-label={t('條件的內容')} placeholder={content} value={c.value} autoCapitalize="none" onChange={(next) => set(i, { value: next })} />}
              <IconButton label={t('移除第{number}個條件', i + 1)} onClick={() => onChange(value.filter((_, j) => j !== i))}>
                <Trash2 />
              </IconButton>
            </div>
          )
        })}
        <Button tone="quiet" className="add" onClick={() => onChange([...value, { kind: 'header', name: '', op: 'is', value: '' }])}>
          <Plus />
          {t('加條件')}
        </Button>
      </div>
    </Field>
  )
}

type PathMode = 'keep' | 'strip' | 'replace'

/** 送給伺服器的路徑要不要改。 */
function SentPath({ rule, error, onChange }: { rule: Rule; error?: string; onChange: (part: Partial<Rule>) => void }) {
  const path = rule.path || '/api'
  const mode: PathMode = rule.rewrite ? 'replace' : rule.stripPrefix ? 'strip' : 'keep'
  const after = mode === 'keep' ? `${path}/users` : `${mode === 'replace' ? rule.rewrite.replace(/\/$/, '') : ''}/users`
  const modes: [PathMode, string][] = [
    ['keep', t('照原樣')],
    ['strip', t('去掉{path}', path)],
    ['replace', t('換成別的')],
  ]
  return (
    <Field label={t('送出的路徑')} tip={mode === 'keep' || rule.exact ? undefined : t('{before}會變成{after}。', `${path}/users`, after)} error={error}>
      <Select aria-label={t('送出的路徑')} value={mode} options={modes} onChange={(next) => onChange({ stripPrefix: next === 'strip', rewrite: next === 'replace' ? '/' : '' })} />
      {mode === 'replace' && <Text aria-label={t('換成哪個路徑')} placeholder="/v2" autoCapitalize="none" value={rule.rewrite} onChange={(rewrite) => onChange({ rewrite: rewrite || '/' })} />}
    </Field>
  )
}

interface Props {
  site: Site
  errors: FieldErrors
  onChange: (rules: Rule[]) => void
  make: () => Rule
}

/** 某一段路徑，或符合某些條件的請求，要接到別的地方。 */
export function Rules({ site, errors, onChange, make }: Props) {
  const types = useTypes(site.rules.find((r) => r.type === 'project')?.type ?? site.type)
  const set = (i: number, part: Partial<Rule>) => onChange(site.rules.map((r, j) => (j === i ? { ...r, ...part } : r)))
  return (
    <section>
      <h2>{t('路徑規則')}</h2>
      <p className="fine">{t('某一段路徑要接到別的地方時才加，例如 /api 接到後端。')}</p>
      {site.rules.map((r, i) => {
        const prefix = `rules[${i}].`
        return (
          <div className="fields" key={i}>
            <Field label={t('路徑')} tip={r.when.length > 0 ? t('空白是整個網域。') : undefined} error={errors[`${prefix}path`]}>
              {(p) => (
                <>
                  <div className="row row-tight">
                    <Text {...p} value={r.path === '/' && !r.exact ? '' : r.path} placeholder={'\u200e/api'} autoCapitalize="none" onChange={(path) => set(i, { path })} />
                    <IconButton label={t('移除路徑規則{path}', r.path || i + 1)} onClick={() => onChange(site.rules.filter((_, j) => j !== i))}>
                      <Trash2 />
                    </IconButton>
                  </div>
                  <Check checked={r.exact} label={t('只有這個路徑，下面的不算')} onChange={(exact) => set(i, { exact })} />
                </>
              )}
            </Field>
            <Conditions value={r.when} error={errors[`${prefix}when`]} onChange={(when) => set(i, { when })} />
            <Field label={t('轉到')} error={errors[`${prefix}type`]}>
              {(p) => <Select {...p} value={r.type} options={types} onChange={(type) => set(i, turnInto(r, type))} />}
            </Field>
            <ActionFields value={r} prefix={prefix} errors={errors} site={site} onChange={(part) => set(i, part)} />
            {['proxy', 'project', 'files', 'php'].includes(r.type) && <SentPath rule={r} error={errors[`${prefix}rewrite`]} onChange={(part) => set(i, part)} />}
          </div>
        )
      })}
      <Button tone="quiet" className="add" onClick={() => onChange([...site.rules, make()])}>
        <Plus />
        {t('加路徑規則')}
      </Button>
    </section>
  )
}
