import { expect, it } from 'vitest'

// 測試裡沒有真的瀏覽器，切換分頁時才會壞掉的測不出來，所以直接看程式怎麼寫
it('hook 每次都要呼叫到，接在 ||、&& 或 ? 後面的話，換分頁時整個畫面會變空白', () => {
  const files = import.meta.glob<string>('./**/*.{ts,tsx}', { query: '?raw', import: 'default', eager: true })
  const bad = Object.entries(files).flatMap(([file, text]) => (file.includes('.test.') ? [] : text.split('\n').flatMap((line, i) => (/(\|\||&&|\?)\s*use[A-Z]\w*\(/.test(line.replace(/\/\/.*/, '')) ? [`${file}:${i + 1}`] : []))))
  expect(Object.keys(files).length).toBeGreaterThan(50)
  expect(bad).toEqual([])
})
