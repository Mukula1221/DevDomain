import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { afterEach, describe, expect, it } from 'vitest'
import { change, current, languages, list, pick, rich, sentences, t, use } from './lang'

afterEach(() => use('zh-TW', {}))

describe('選語言', () => {
  it.each([
    [['de-AT', 'en'], 'de'],
    [['zh-CN'], 'zh-TW'],
    [['pt-PT'], 'pt-BR'],
    [['sv', 'ko'], 'ko'],
    [['sv'], 'en'],
    [[], 'en'],
  ])('瀏覽器說 %j 時用 %s', (wanted, code) => expect(pick(wanted)).toBe(code))

  it('每一種都載入得到', async () => {
    for (const { code } of languages) {
      await change(code)
      expect(current()).toBe(code)
    }
  }, 30_000) // 第一次要轉換十八個翻譯檔，電腦忙的時候會超過預設的 5 秒

  it('很快換了兩次，以最後一次為準', async () => {
    await Promise.all([change('de'), change('ja')])
    expect(current()).toBe('ja')
  })
})

describe('說一句話', () => {
  it('中文和英文、數字中間空一格，標點旁邊不用', () => {
    expect(t('停止{name}', 'shop')).toBe('停止 shop')
    expect(t('停止{name}', '伺服器')).toBe('停止伺服器')
    expect(t('沒有符合「{what}」的結果。', 'shop')).toBe('沒有符合「shop」的結果。')
  })

  it('別的語言照翻譯寫的，內容可以換順序', () => {
    use('de', { '{name}的{server}': '{server} von {name}', '、': ', ' })
    expect(t('{name}的{server}', 'shop', 'web')).toBe('web von shop')
    expect(list(['a', 'b'])).toBe('a, b')
    expect(sentences('Eins.', false, 'Zwei.')).toBe('Eins. Zwei.')
  })

  it('列出好幾個名稱時，中文和日文用頓號，別的語言用逗號加空格', async () => {
    for (const { code } of languages) {
      await change(code)
      expect(`${code} ${list(['web', 'api'])}`).toMatch(['zh-TW', 'nan-TW', 'ja'].includes(code) ? / web、api$/ : / web[,،] api$/)
    }
  })

  it('照數量分單數和複數', () => {
    use('ru', { '{n}個網域': { one: '{n} домен', few: '{n} домена', many: '{n} доменов', other: '{n} домена' } })
    expect([1, 2, 5, 11, 21].map((n) => t('{n}個網域', n))).toEqual(['1 домен', '2 домена', '5 доменов', '11 доменов', '21 домен'])
  })

  it('｜後面是給翻譯的人看的，不會顯示', () => {
    expect(t('開｜開關')).toBe('開')
  })

  it('句子裡的連結和元件', () => {
    const node = rich('還沒信任憑證，<a>照著做一次</a>。{command}也可以', { a: (text) => createElement('a', { href: '/' }, text), command: createElement('code', null, 'trust') })
    expect(renderToStaticMarkup(node)).toBe('還沒信任憑證，<a href="/">照著做一次</a>。<code>trust</code> 也可以')
  })
})
