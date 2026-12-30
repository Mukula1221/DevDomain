import { useEffect, useState } from 'react'
import { useDraft, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { crateLink, dotted } from '../lib/crates'
import { t } from '../lib/lang'
import { type FieldErrors, messageOf } from '../lib/problems'
import { argsOf, engineTitle, filled, freeName, hasValue, needOfStack, openersOf, toSave, usual } from '../lib/stacks'
import type { Stack, StackArg, StackFile, StackRead } from '../lib/types'
import { navigate } from '../router'
import { useApp } from '../state'
import { Button, Check, CodeInput, Field, Select, TextField } from '../ui/controls'
import { Fold, Form, Loading } from '../ui/page'
import { useCrates } from './crates'
import { exampleFolder, FolderField } from './folder-field'
import { EnvField } from './launch-fields'
import { Notice } from './status'

interface Answer<T> {
  key: string
  got?: T
  wrong: string
}

/** 問一次，key 換了就重問。等的時候是 undefined。wait 是打字停下來多久才問。 */
export function useAnswer<T>(key: string, ask: () => Promise<T>, wait = 0): Partial<Answer<T>> {
  const [answer, setAnswer] = useState<Answer<T>>()
  const [turn, setTurn] = useState(0)
  const wrong = answer?.key === key && answer.wrong !== ''
  // 去別的地方改好檔案再回來時，自己再問一次
  useEffect(() => {
    if (!wrong) return
    const again = () => setTurn((n) => n + 1)
    window.addEventListener('focus', again)
    return () => window.removeEventListener('focus', again)
  }, [wrong])
  useEffect(() => {
    if (!key) return
    let left = false
    const timer = window.setTimeout(() => {
      ask().then(
        (got) => left || setAnswer({ key, got, wrong: '' }),
        (e: unknown) => left || setAnswer({ key, wrong: messageOf(e) }),
      )
    }, wait)
    return () => {
      left = true
      window.clearTimeout(timer)
    }
  }, [key, turn]) // ask 只跟 key 有關
  return key && answer?.key === key ? answer : {}
}

/** 資料夾裡的 compose 檔和 Dockerfile。 */
export const useStackFiles = (folder: string) => useAnswer<{ files: StackFile[] }>(folder.trim(), () => api.host.stackFiles(folder.trim()), 400)

/** 檔案裡寫了什麼，要填哪些。 */
const useRead = (engine: string, file: string, folder: string) => useAnswer<StackRead>(engine && file ? `${engine}\n${file}` : '', () => api.host.readStack({ engine, file, folder }))

interface FieldsProps {
  value: Stack
  read: StackRead
  errors: FieldErrors
  onChange: (part: Partial<Stack>) => void
}

/** 一個變數一格。檔案裡有預設值的寫在格子裡，已經有值的可以不填。 */
function Values({ args, value, errors, onChange }: Pick<FieldsProps, 'value' | 'errors' | 'onChange'> & { args: StackArg[] }) {
  return args.map((a) => (
    <TextField
      key={a.name}
      wide
      label={a.name}
      tip={a.required && !a.set ? t('必填') : undefined}
      error={errors[`values.${a.name}`]}
      value={value.values[a.name] ?? ''}
      placeholder={a.set ? t('已設定') : a.default}
      onChange={(v) => onChange({ values: { ...value.values, [a.name]: v } })}
    />
  ))
}

function ComposeFields({ value, read, errors, onChange }: FieldsProps) {
  const normal = usual(read)
  const services = read.services ?? []
  // 沒有選的時候是平常會啟動的全部
  const chosen = value.services.length > 0 ? value.services : normal
  const args = argsOf(read)
  const ready = args.filter(hasValue)
  return (
    <>
      <Field label={t('要啟動的服務')} error={errors.services}>
        <div className="checks files">
          {services.map((s) => (
            <Check
              key={s.name}
              checked={chosen.includes(s.name)}
              label={s.name}
              tip={dotted(s.builds ? t('從 Dockerfile 建置') : s.image, s.profiles.length > 0 ? `profile: ${s.profiles.join(', ')}` : '')}
              onChange={(on) => onChange({ services: services.map((x) => x.name).filter((n) => (n === s.name ? on : chosen.includes(n))) })}
            />
          ))}
        </div>
      </Field>
      {args.length > 0 && <p className="fine">{t('填寫的值只在從 DevDomain 啟動時取代 .env，不會修改檔案。以純文字儲存，請勿包含密碼。')}</p>}
      <Values args={args.filter((a) => !hasValue(a))} value={value} errors={errors} onChange={onChange} />
      {ready.length > 0 && (
        <Fold title={t('已有值的變數')} note={t('來自 .env、環境變數或預設值')} changed={ready.filter((a) => value.values[a.name]).length} broken={ready.some((a) => errors[`values.${a.name}`])}>
          <Values args={ready} value={value} errors={errors} onChange={onChange} />
        </Fold>
      )}
    </>
  )
}

function DockerfileFields({ value, read, errors, onChange }: FieldsProps) {
  const { stages = [] } = read.dockerfile ?? {}
  return (
    <>
      <TextField label="port" tip={t('container 裡的 port。寫成 8080:3000 時，固定從 8080 連線。')} error={errors.ports} value={value.ports} placeholder="3000" onChange={(ports) => onChange({ ports })} />
      <EnvField value={value.env} placeholder="NODE_ENV=development" error={errors.env} onChange={(env) => onChange({ env })}>
        {(read.envFile || value.envFile) && <Check checked={value.envFile} label={t('讀取 .env')} onChange={(envFile) => onChange({ envFile })} />}
      </EnvField>
      <Field label={t('保留的資料夾')} tip={t('每行一個。/data 存放在 volume，./src:/app/src 對應到電腦的資料夾。')} error={errors.keep}>
        {(p) => <CodeInput {...p} least={2} value={value.keep} placeholder="/data" onChange={(keep) => onChange({ keep })} />}
      </Field>
      <Fold title={t('進階')} note={t('建置的資料夾、階段和參數')} changed={[value.context, value.target, ...Object.values(value.values)].filter((x) => x.trim()).length} broken={Object.keys(errors).some((e) => e === 'context' || e.startsWith('values.'))}>
        <TextField wide label={t('建置的資料夾')} tip={t('留空時使用 Dockerfile 所在的資料夾。')} error={errors.context} value={value.context} onChange={(context) => onChange({ context })} />
        {stages.length > 0 && (
          <Field label={t('建置階段')}>{(p) => <Select {...p} value={value.target} options={[['', t('最後一個')], ...stages.map((s) => [s, s] as const)]} onChange={(target) => onChange({ target })} />}</Field>
        )}
        <Values args={argsOf(read)} value={value} errors={errors} onChange={onChange} />
      </Fold>
    </>
  )
}

/** 新增和修改用同一組欄位。檔案裡已經寫好的不用再填，所以兩種問的不一樣。 */
export const StackFields = (props: FieldsProps) => (props.read.dockerfile ? <DockerfileFields {...props} /> : <ComposeFields {...props} />)

/** 選到已經新增過的檔案。 */
export const AlreadyAdded = ({ name, onAnother }: { name: string; onAnother: () => void }) => (
  <Notice mild title={t('這個檔案已新增為{name}。', name)}>
    <Button className="btn-small" onClick={onAnother}>
      {t('另外新增一組')}
    </Button>
  </Notice>
)

/** 新增：選資料夾和檔案，再填檔案裡沒有寫的。 */
export function NewStack({ folder: first = '' }: { folder?: string }) {
  const { refresh } = useApp()
  const [folder, setFolder] = useState(first)
  const [picked, setPicked] = useState('')
  const [chosen, setChosen] = useState('')
  const [draft, setDraft] = useState<Stack>()
  const [another, setAnother] = useState('') // 已經新增過，還要另外新增一組的檔案
  const { found: all } = useCrates() // 填到一半才打開 docker 的話，也要馬上能用
  const engines = openersOf(all?.engines ?? [])
  const { got: found, wrong } = useStackFiles(folder)
  const files = found?.files ?? []
  const file = files.find((f) => f.path === picked)?.path ?? files[0]?.path ?? ''
  const engine = engines.includes(chosen) ? chosen : (engines[0] ?? '')
  const { got: read, wrong: unread } = useRead(engine, file, folder)
  const added = another === file ? undefined : read?.added
  // 換了檔案就重新帶入
  const value = !read || added ? undefined : draft?.file === file && draft.engine === engine ? draft : filled(file, engine, read)
  const saved = value && toSave(value, read!)
  const { form, busy, errors, submit } = useSubmit([''], { value: saved, ask: () => [api.host.check('stack', saved)], always: ['name'], from: `${engine} ${file}` })
  const addAnother = () => {
    const first = filled(file, engine, read!)
    setDraft({ ...first, name: all ? freeName(first.name, engine, all) : first.name })
    setAnother(file)
  }
  const add = () =>
    submit(async () => {
      const { id, need } = await api.host.saveStack(saved!)
      await api.host.actStack(id, 'create')
      await refresh()
      navigate(crateLink(need), { replace: true })
    })
  return (
    <Form form={form} dirty adding submit={added ? t('開啟設定') : t('新增並啟動')} busy={busy} errors={errors} onSubmit={() => (added ? navigate(`/containers/${added.id}`) : value && void add())} onDiscard={() => navigate('/containers')}>
      <div className="fields">
        <FolderField value={folder} placeholder={exampleFolder('shop')} error={wrong || undefined} onChange={setFolder} />
        {found && files.length === 0 && <p>{t('這個資料夾沒有 compose 檔或 Dockerfile。')}</p>}
        {files.length > 0 && (
          <Field label={t('檔案')} error={errors.file ?? (unread || undefined)}>
            {(p) => <Select {...p} value={file} options={files.map((f) => [f.path, f.name] as const)} onChange={setPicked} />}
          </Field>
        )}
        {files.length > 0 && all && engines.length === 0 && <p>{t('docker 和 podman 都未執行')}</p>}
        {files.length > 0 && engines.length > 1 && (
          <Field label={t('執行位置')} error={errors.engine}>
            {(p) => <Select {...p} value={engine} options={engines.map((e) => [e, engineTitle(e)] as const)} onChange={setChosen} />}
          </Field>
        )}
        {added && <AlreadyAdded name={added.name} onAnother={addAnother} />}
        {value && read && (
          <>
            <TextField label={t('名稱')} error={errors.name} value={value.name} onChange={(name) => setDraft({ ...value, name })} />
            <StackFields value={value} read={read} errors={errors} onChange={(part) => setDraft({ ...value, ...part })} />
          </>
        )}
        {file && engine && !read && !unread && <Loading />}
      </div>
    </Form>
  )
}

function EditFields({ stack, read, need }: { stack: Stack; read: StackRead; need: ReturnType<typeof needOfStack> }) {
  const { refresh, notify } = useApp()
  const { draft, dirty, set, stored, discard } = useDraft({ ...stack, services: stack.services.length > 0 ? stack.services : usual(read) })
  const { form, busy, errors, submit, clear } = useSubmit([stack.id], { value: draft, ask: () => [api.host.check('stack', toSave(draft, read))] })
  const save = () =>
    submit(async () => {
      await api.host.saveStack(toSave(draft, read))
      await stored(refresh)
      notify(t('已儲存{name}', stack.name))
      navigate(crateLink(need), { discard: true })
    })
  return (
    <Form form={form} dirty={dirty} busy={busy} errors={errors} onSubmit={() => void save()} onDiscard={() => (discard(), clear())}>
      <div className="fields">
        <Field label={t('名稱')}>{stack.name}</Field>
        <Field label={t('檔案')} error={errors.file}>
          <code>{stack.file}</code>
        </Field>
        <StackFields value={draft} read={read} errors={errors} onChange={set} />
      </div>
    </Form>
  )
}

/** 修改。名稱和檔案建立之後不能改。 */
export function EditStack({ id }: { id: string }) {
  const { got: stack, wrong } = useAnswer(id, () => api.host.stack(id))
  const { got: all } = useAnswer(`all ${id}`, () => api.host.containers())
  const { got: read, wrong: unread } = useRead(stack?.engine ?? '', stack?.file ?? '', '')
  const now = all?.stacks.find((s) => s.id === id)
  if (wrong || unread) return <p className="form-error">{wrong || unread}</p>
  return stack && read && now ? <EditFields stack={stack} read={read} need={needOfStack(now)} /> : <Loading />
}
