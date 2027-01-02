import { type KeyboardEvent, type PointerEvent, type ReactNode, type RefObject, useLayoutEffect, useRef, useState } from 'react'
import { ceiling, stack, ticksOf } from '../lib/chart'

export interface Series {
  /** 顏色用這個決定。 */
  key: string
  name: string
}

export const Legend = ({ series }: { series: readonly Series[] }) => (
  <ul className="legend">
    {series.map((s) => (
      <li key={s.key} data-part={s.key}>
        {s.name}
      </li>
    ))}
  </ul>
)

const HEIGHT = 150
/** 最上面留一點，有數字的至少有一點高度，疊起來可能會超過。 */
const ROOM = 10
/** 左邊寫數字的寬度。 */
const SIDE = 52
/** 橫軸兩個字中間至少隔多寬。 */
const APART = 62

/** 第一次畫之前就先量好，不然會先看到一張寬度不對的圖。 */
function useWidth(ref: RefObject<HTMLElement | null>): number {
  const [width, setWidth] = useState(0)
  useLayoutEffect(() => {
    setWidth(ref.current!.getBoundingClientRect().width)
    const watcher = new ResizeObserver(([entry]) => setWidth(entry!.contentRect.width))
    watcher.observe(ref.current!)
    return () => watcher.disconnect()
  }, [ref])
  return width
}

/** 上面兩個角是圓的長條。 */
function rounded(x: number, y: number, width: number, height: number): string {
  const r = Math.min(4, width / 2, height)
  return `M${x} ${y + height}V${y + r}Q${x} ${y} ${x + r} ${y}H${x + width - r}Q${x + width} ${y} ${x + width} ${y + r}V${y + height}Z`
}

interface ColumnsProps {
  label: string
  series: readonly Series[]
  /** 每一格的每一段有多高，順序跟 series 一樣，由下往上。 */
  columns: readonly (readonly number[])[]
  /** 橫軸要寫什麼。沒有的不用寫。 */
  names: readonly (string | undefined)[]
  format: (n: number) => string
  /** 只有整數，例如次數。 */
  whole?: boolean
  /** 滑到或用鍵盤移到一格時看到的。 */
  tip: (index: number) => ReactNode
  /** 同樣的內容，唸給看不到畫面的人聽。 */
  say: (index: number) => string
}

/** 一格一根長條的圖。滑過去或用左右鍵看每一格的數字。時間不管哪一種語言都是從左到右。 */
export function Columns({ label, series, columns, names, format, whole, tip, say }: ColumnsProps) {
  const box = useRef<HTMLDivElement>(null)
  const width = useWidth(box)
  const [at, setAt] = useState<number | null>(null)
  const count = columns.length
  const shown = at === null ? null : Math.min(at, count - 1)
  const top = ceiling(Math.max(...columns.map((parts) => parts.reduce((a, b) => a + b, 0))))
  const step = Math.max(0, width - SIDE) / count
  const gap = step >= 5 ? 2 : 1
  const wide = Math.max(1, Math.min(24, step - gap))
  const left = (i: number) => SIDE + i * step + (step - wide) / 2
  const heightOf = (n: number) => ROOM + HEIGHT - (n / top) * HEIGHT

  let last = -Infinity
  const written = names.flatMap((name, i) => {
    const x = SIDE + (i + 0.5) * step
    if (name === undefined || x - last < APART || x > width - 16) return []
    last = x
    return [{ name, x }]
  })

  const onPointer = (e: PointerEvent) => {
    const x = e.clientX - box.current!.getBoundingClientRect().left - SIDE
    setAt(x < 0 ? null : Math.min(count - 1, Math.floor(x / step)))
  }
  const onKeyDown = (e: KeyboardEvent) => {
    const from = shown ?? count - 1
    const to = { ArrowLeft: from - 1, ArrowDown: from - 1, ArrowRight: from + 1, ArrowUp: from + 1, PageDown: from - 10, PageUp: from + 10, Home: 0, End: count - 1 }[e.key]
    if (to === undefined) return
    e.preventDefault()
    setAt(Math.max(0, Math.min(count - 1, to)))
  }
  return (
    <div
      ref={box}
      className="chart"
      tabIndex={0}
      role="slider"
      aria-label={label}
      aria-valuemin={1}
      aria-valuemax={count}
      aria-valuenow={(shown ?? count - 1) + 1}
      aria-valuetext={say(shown ?? count - 1)}
      onPointerMove={onPointer}
      onPointerDown={onPointer}
      onPointerLeave={() => setAt(null)}
      onFocus={(e) => e.currentTarget.matches(':focus-visible') && setAt((now) => now ?? count - 1)}
      onBlur={() => setAt(null)}
      onKeyDown={onKeyDown}
    >
      <svg width={width} height={ROOM + HEIGHT + 24} aria-hidden="true">
        {ticksOf(top, whole).map((n) => (
          <g key={n}>
            <line x1={SIDE} x2={width} y1={heightOf(n)} y2={heightOf(n)} />
            <text x={SIDE - 8} y={heightOf(n)} dy="0.32em" textAnchor="end">
              {format(n)}
            </text>
          </g>
        ))}
        {shown !== null && <rect className="chart-at" x={SIDE + shown * step} y={ROOM} width={step} height={HEIGHT} />}
        {columns.map((parts, i) => {
          const pieces = stack(parts, top, HEIGHT)
          return pieces.map(({ index, y, height }, n) => {
            const between = n < pieces.length - 1 ? Math.min(2, height / 3) : 0 // 兩段中間留空，不用靠顏色也分得出來
            return n === pieces.length - 1 ? (
              <path key={`${i}/${index}`} data-part={series[index]!.key} d={rounded(left(i), ROOM + y, wide, height)} />
            ) : (
              <rect key={`${i}/${index}`} data-part={series[index]!.key} x={left(i)} y={ROOM + y + between} width={wide} height={height - between} />
            )
          })
        })}
        {written.map(({ name, x }) => (
          <text key={x} x={x} y={ROOM + HEIGHT + 17} textAnchor="middle">
            {name}
          </text>
        ))}
      </svg>
      {shown !== null && (
        // 靠近右邊時換到左邊，才不會超出去
        <div className="chart-tip" aria-hidden="true" data-side={shown > count / 2 ? 'left' : 'right'} style={{ left: SIDE + (shown + (shown > count / 2 ? 0 : 1)) * step }}>
          {tip(shown)}
        </div>
      )}
    </div>
  )
}
