import { ListFilter, X } from 'lucide-react'
import { chipsOf, type LogFilter, methods, noFilter, olderTimes, statuses, times } from '../lib/filter'
import { t } from '../lib/lang'
import { Button, Field, Select, Text } from '../ui/controls'
import { Popover } from '../ui/overlay'

interface FieldsProps {
  value: LogFilter
  onChange: (part: Partial<LogFilter>) => void
  /** 事件和 Caddy 訊息沒有狀態碼和方法，只分有沒有錯誤。 */
  plain?: boolean
  /** 可以選「7 天以前」這種，清除時用。 */
  older?: boolean
}

/** 篩選的欄位。篩選和清除用同一份。 */
export function FilterFields({ value, onChange, plain, older }: FieldsProps) {
  return (
    <>
      <Field label={t('狀態')}>{(p) => <Select {...p} value={value.status} options={plain ? statuses().slice(0, 2) : statuses()} onChange={(status) => onChange({ status })} />}</Field>
      {!plain && <Field label={t('方法')}>{(p) => <Select {...p} value={value.method} options={methods()} onChange={(method) => onChange({ method })} />}</Field>}
      <Field label={t('時間')}>{(p) => <Select {...p} value={value.time} options={[...times().slice(0, -1), ...(older ? olderTimes() : []), ...times().slice(-1)]} onChange={(time) => onChange({ time })} />}</Field>
      {value.time === 'custom' && (
        <>
          <Field label={t('從｜時間')}>{(p) => <Text {...p} type="datetime-local" value={value.since} onChange={(since) => onChange({ since })} />}</Field>
          <Field label={t('到｜時間')}>{(p) => <Text {...p} type="datetime-local" value={value.until} onChange={(until) => onChange({ until })} />}</Field>
        </>
      )}
    </>
  )
}

/** 工具列的「篩選」。只有圖示，旁邊寫設了幾項。 */
export function FilterButton({ value, onChange, plain }: Omit<FieldsProps, 'older'>) {
  const count = chipsOf(value).length
  return (
    <Popover
      label={count > 0 ? `${t('篩選')} ${count}` : t('篩選')}
      button={
        <>
          <ListFilter />
          {count > 0 && <span className="count">{count}</span>}
        </>
      }
    >
      {(close) => (
        <>
          <div className="fields" data-compact="">
            <FilterFields value={value} onChange={onChange} plain={plain} />
          </div>
          <footer>
            <Button tone="quiet" disabled={count === 0} onClick={() => onChange({ ...noFilter, search: value.search })}>
              {t('清除篩選')}
            </Button>
            <Button tone="fill" onClick={close}>
              {t('完成')}
            </Button>
          </footer>
        </>
      )}
    </Popover>
  )
}

/** 工具列下面：目前的條件，可以一個一個拿掉，和符合幾筆。least 是 total 沒有數完，實際上更多。 */
export function FilterChips({ value, total, least, onChange }: { value: LogFilter; total?: number; least?: boolean; onChange: (part: Partial<LogFilter>) => void }) {
  return (
    <p className="marks chosen">
      {chipsOf(value).map(({ text, off }) => (
        <button type="button" className="chip" key={text} aria-label={t('移除篩選：{name}', text)} onClick={() => onChange(off)}>
          {text}
          <X />
        </button>
      ))}
      {total !== undefined && <small role="status">{least ? t('符合{count}筆以上', total) : t('符合{n}筆', total)}</small>}
    </p>
  )
}
