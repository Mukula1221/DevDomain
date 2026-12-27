import { colors, modes } from '../lib/themes'
import { usePreferences } from '../preferences'
import { Segmented } from './controls'

/** 深淺色和色系。選了馬上變，不用按儲存。 */
export function Appearance() {
  const { preferences, change } = usePreferences()
  return (
    <div className="appearance">
      <Segmented label="深淺色" value={preferences.mode} options={modes.map((m) => [m.value, m.title] as const)} onChange={(mode) => change({ mode })} />
      <fieldset className="swatches">
        <legend className="sr-only">色系</legend>
        {colors.map((c) => (
          <label key={c.value} className="swatch" data-color={c.value}>
            <input type="radio" name="color" value={c.value} checked={preferences.color === c.value} onChange={() => change({ color: c.value })} />
            <span aria-hidden="true" />
            {c.title}
          </label>
        ))}
      </fieldset>
    </div>
  )
}
