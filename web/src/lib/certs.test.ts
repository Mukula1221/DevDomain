import { expect, it } from 'vitest'
import { certNote, certTroubles } from './certs'
import { app, site } from './fixtures'
import type { OwnCert } from './types'

const now = Date.parse('2026-12-30T00:00:00Z')
const cert = (notAfter: string, broken = false): OwnCert => ({ id: 'a', names: ['shop.test'], issuer: 'My CA', notAfter, broken })

it('快到期、過期和讀不出來的才要說', () => {
  expect(certNote(cert('2027-03-01T00:00:00Z'), '14d', now)).toBe('')
  expect(certNote(cert('2027-01-05T00:00:00Z'), '14d', now)).toMatch(/2027.*到期/)
  expect(certNote(cert('2026-12-01T00:00:00Z'), '14d', now)).toContain('過期了')
  expect(certNote(cert('2027-01-05T00:00:00Z'), '0s', now)).toBe('')
  expect(certNote(cert('0001-01-01T00:00:00Z', true), '14d', now)).toContain('讀不出來')
  expect(certNote(undefined, '14d', now)).toBe('')
})

it('列出要提醒的網域，暫停中的不列', () => {
  const own = (domain: string, over = {}) => {
    const s = site(domain, over)
    return { ...s, options: { ...s.options, cert: 'a' } }
  }
  const state = app([own('shop'), own('blog', { paused: true }), site('plain')], [], { certs: { a: cert('2026-12-01T00:00:00Z') } })
  expect(certTroubles(state, now).map((x) => x.site.domains[0])).toEqual(['shop.localhost'])
})
