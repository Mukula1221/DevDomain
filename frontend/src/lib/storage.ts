import { bytesOf } from './amounts'
import { spoken } from './captures'
import { t } from './lang'
import { bytes } from './requests'
import type { AppState, Disk, Settings, StorageKind } from './types'

export const storageNames = (): Record<StorageKind, string> => ({
  captures: t('記錄的完整內容'),
  logs: t('連線記錄'),
  messages: t('Caddy 訊息'),
  servers: t('伺服器 log'),
  mail: t('信件'),
  events: t('事件'),
  history: t('變更紀錄'),
  bench: t('壓力測試結果'),
  stats: t('統計'),
})

/** 在使用者的電腦上，清掉之後那邊的磁碟馬上變多。信件只用 container 的人放在 container 裡。 */
export const onComputer = (kind: StorageKind, state: AppState) => kind === 'servers' || (kind === 'mail' && state.edge.by === 'host')

const settingNames = { captures: 'inspectHold', logs: 'logKeep', messages: 'logKeep', servers: 'logRuns', mail: 'mailKeep', events: 'eventKeep', history: 'historyKeep', bench: 'benchKeep', stats: 'statsDays' } satisfies Record<StorageKind, string>

/** 要留多久在哪裡改。 */
export const settingPath = (kind: StorageKind) => `${kind === 'mail' ? '/mail/settings' : '/settings/advanced'}?setting=${settingNames[kind]}`

/** 現在設定留多久。 */
export function keptText(kind: StorageKind, s: Settings, runs: number): string {
  const all = t('不刪除')
  const some = (n: number, say: (n: number) => string) => (n <= 0 ? all : say(n))
  switch (kind) {
    case 'captures':
      return s.inspectHold === '' ? all : t('保留{time}', spoken(s.inspectHold))
    case 'logs':
    case 'messages':
      return some(s.logKeep, (n) => t('保留{count}份舊檔案', n))
    case 'events':
      return some(s.eventKeep, (n) => t('保留{count}份舊檔案', n))
    case 'servers':
      return some(runs, (n) => t('各保留{count}次', n))
    case 'mail':
      return some(s.mailKeep, (n) => t('保留{count}封', n))
    case 'history':
      return some(s.historyKeep, (n) => t('保留{count}筆', n))
    case 'bench':
      return some(s.benchKeep, (n) => t('各保留{count}次', n))
    case 'stats':
      return t('保留{time}', spoken(`${s.statsDays}d`))
  }
}

export const diskText = (d: Disk) => [d.name, t('剩餘{free}，共{total}', bytes(d.free), bytes(d.total))].filter(Boolean).join(' ')

/** 快滿的那個磁碟，都夠用是 undefined。 */
export function lowDisk(state: AppState): { disk: Disk; computer: boolean } | undefined {
  const least = bytesOf(state.config?.settings.diskWarn ?? '')
  const there = state.host.state?.disk
  const low = (d?: Disk) => !!d && d.total > 0 && d.free < least
  if (low(there)) return { disk: there!, computer: true }
  return low(state.disk) ? { disk: state.disk, computer: false } : undefined
}
