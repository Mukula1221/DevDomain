import { auto, languages, t } from '../lib/lang'
import { colors, modes } from '../lib/themes'
import { usePreferences } from '../preferences'
import { Field, Segmented, Select } from './controls'

/** 深淺色、色系和語言。選了馬上變，不用按儲存。 */
export function Appearance() {
  const { preferences, change } = usePreferences()
  return (
    <div className="fields">
      <Field label={t('深淺色')}>
        <Segmented label={t('深淺色')} value={preferences.mode} options={modes().map((m) => [m.value, m.title] as const)} onChange={(mode) => change({ mode })} />
      </Field>
      <Field label={t('色系')}>
        <div className="swatches">
          {colors().map((c) => (
            <label key={c.value} className="swatch" data-color={c.value}>
              <input type="radio" name="color" value={c.value} checked={preferences.color === c.value} onChange={() => change({ color: c.value })} />
              <span aria-hidden="true" />
              {c.title}
            </label>
          ))}
        </div>
      </Field>
      <Field label={t('語言')}>
        {(p) => <Select {...p} value={preferences.lang} options={[[auto, t('依瀏覽器設定')], ...languages.map((l) => [l.code, l.name, l.tag] as const)]} onChange={(lang) => change({ lang })} />}
      </Field>
    </div>
  )
}
