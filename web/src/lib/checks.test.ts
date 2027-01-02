import { describe, expect, it } from 'vitest'
import { checkAll, openServers } from './checks'
import type { AppState, Project } from './types'

const project = (name: string, open: boolean): Project => ({
  id: name, folder: '', name, note: '', title: '', redirect: false, off: false, group: '', install: false, files: '', wake: false, idle: '', console: false, badge: false, now: 'main', picked: false, conflicts: [], failures: [], folders: [], guesses: {}, missing: [], gone: false,
  servers: [{ path: 'web', label: '', front: true, port: 3000, sure: true, command: '', env: '', skip: false, remote: '', away: false, anyCert: false }],
  copies: [{ key: 'main', title: '主資料夾', branch: '', domain: '', servers: [{ path: 'web', ports: [3000], state: 'running', ours: false, open, line: '', waiting: false, stuck: false, group: '', for: '' }] }],
})
const fine = {
  app: { version: '0.5.0', hostDetected: true, listenHint: '127.0.0.1' }, service: { state: 'running', message: '' }, caddy: { current: '2.11.9', newer: false, skipped: false }, release: { current: '0.5.0', newer: false, skipped: false },
  config: {}, error: null, host: { enabled: true, online: true, state: { version: '0.5.0', elevated: false, projects: [project('shop', false)] } },
} as unknown as AppState
const change = (over: object) => ({ ...fine, ...over }) as AppState
const wrong = (state: AppState, trusted: boolean | null = true) => checkAll(state, trusted, 'windows').filter((c) => c.tone !== 'ok').map((c) => c.id)

describe('檢查環境', () => {
  it('都正常時沒有要處理的', () => expect(wrong(fine)).toEqual([]))

  it.each([
    ['Caddy 停了', change({ service: { state: 'restarting', message: 'port 被佔用' } }), ['caddy', 'cert']],
    ['設定檔壞了', change({ config: null, error: { message: '第 3 行' } }), ['config']],
    ['不是用 up 啟動的', change({ host: { enabled: false, online: false, state: null } }), ['host']],
    ['背景程式沒開', change({ host: { enabled: true, online: false, state: null } }), ['host']],
    ['版本不一樣', change({ host: { ...fine.host, state: { ...fine.host.state!, version: '0.4.0' } } }), ['host']],
    ['連不回電腦', change({ app: { ...fine.app, hostDetected: false, listenHint: '172.17.0.1' }, host: { enabled: true, online: false, state: null } }), ['host', 'address']],
    ['開給整個網路', change({ host: { ...fine.host, state: { ...fine.host.state!, projects: [project('shop', true)] } } }), ['network']],
    ['Caddy 有新版', change({ caddy: { ...fine.caddy, newer: true, latest: '2.12.0' } }), ['version']],
    ['DevDomain 有新版', change({ release: { ...fine.release, newer: true, latest: '0.6.0' } }), ['release']],
    ['DevDomain 的新版略過了', change({ release: { ...fine.release, newer: true, skipped: true, latest: '0.6.0' } }), []],
  ])('%s', (_name, state, ids) => {
    expect(wrong(state)).toEqual(ids)
    for (const c of checkAll(state, true, 'windows')) if (c.tone === 'warn' || c.tone === 'bad') expect(c.fix, c.id).toBeTruthy()
  })

  it('不信任憑證時給可以複製的指令', () => {
    const cert = (os: 'windows' | 'linux') => checkAll(fine, false, os).find((c) => c.id === 'cert')
    expect(cert('windows')?.command).toBe('.\\devdomain trust')
    expect(cert('linux')?.command).toBe('./devdomain.sh trust')
  })

  it('只用 docker run 開的，電腦上沒有 devdomain 指令，給的要能直接貼到終端機', () => {
    const alone = change({ app: { ...fine.app, uiPort: 8900 }, host: { enabled: false, online: false, state: null } })
    const command = (os: 'windows' | 'linux', id: string) => checkAll(alone, false, os).find((c) => c.id === id)?.command
    expect(command('windows', 'host')).toBe('irm http://127.0.0.1:8900/connect.ps1 | iex')
    expect(command('linux', 'host')).toBe('curl -fsSL http://127.0.0.1:8900/connect.sh | sh')
    expect(command('windows', 'cert')).toMatch(/^irm http:\/\/127\.0\.0\.1:8900\/api\/cert\/root\.crt .*certutil -user -addstore Root/)
    expect(command('linux', 'cert')).toContain('update-ca-certificates')
  })

  it('說得出是哪個 server 開給整個網路', () => expect(openServers([project('shop', true), project('blog', false)])).toEqual(['shop（3000）']))
})
