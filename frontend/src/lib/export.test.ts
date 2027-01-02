import { expect, it } from 'vitest'
import { noteFormats, requestFormats, tableFormats } from './export'

it('每種格式都說給誰用，代碼跟後端一樣', () => {
  const codes = (list: ReturnType<typeof noteFormats>) => list.map(([code]) => code)
  expect(codes(requestFormats())).toEqual(['xlsx', 'csv', 'jsonl', 'combined', 'common', 'vcombined', 'w3c', 'har', 'ecs', 'otlp'])
  expect(codes(noteFormats())).toEqual(['xlsx', 'csv', 'jsonl', 'syslog'])
  expect(codes(tableFormats())).toEqual(['xlsx', 'csv', 'jsonl'])
  expect([...requestFormats(), ...noteFormats()].every(([, name, about]) => name && about)).toBe(true)
})
