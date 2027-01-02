/** 版本紀錄的一段：標題，或下面的幾點。 */
export interface NotePart {
  title?: string
  items?: string[]
}

/** 把 CHANGELOG.md 的寫法整理成標題和條列。只認得會用到的：### 標題、- 條列、`程式`、[連結](網址)。 */
export function notesOf(text: string): NotePart[] {
  const out: NotePart[] = []
  for (const line of text.split('\n')) {
    const said = line
      .replace(/^(#+|-) +/, '')
      .replace(/`([^`]+)`/g, '$1')
      .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
      .trim()
    if (!said) continue
    if (line.startsWith('#')) out.push({ title: said })
    else if (out.at(-1)?.items) out.at(-1)!.items!.push(said)
    else out.push({ items: [said] })
  }
  return out
}
