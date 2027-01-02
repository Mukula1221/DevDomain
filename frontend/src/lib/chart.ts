/** 有數字的一段至少這麼高，幾百筆裡有一筆錯誤也要看得到。 */
const LEAST = 3

/** 座標軸最上面的數字，剛好蓋過最大的。一半也要是好讀的數字。 */
export function ceiling(max: number): number {
  if (max <= 0) return 1
  const power = 10 ** Math.floor(Math.log10(max))
  return [1, 2, 4, 6, 8, 10].find((n) => n * power >= max)! * power
}

/** 縱軸要寫的數字。whole 是只有整數，例如次數。 */
export const ticksOf = (top: number, whole = false) => (whole && top < 2 ? [0, top] : [0, top / 2, top])

/** 一根長條的每一段，由下往上疊。0 的沒有。 */
export function stack(parts: readonly number[], top: number, height: number): { index: number; y: number; height: number }[] {
  let y = height
  return parts.flatMap((n, index) => {
    if (n <= 0) return []
    const tall = Math.max(LEAST, (n / top) * height)
    y -= tall
    return [{ index, y, height: tall }]
  })
}
