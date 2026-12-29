import { millisOf } from './captures'
import { t } from './lang'
import { fullDate } from './time'
import type { AppState, OwnCert, Site } from './types'

/** 自己的憑證要提醒什麼。沒有要提醒的是空白。 */
export function certNote(cert: OwnCert | undefined, warn: string, now: number): string {
  if (!cert) return ''
  if (cert.broken) return t('自己的憑證讀不出來，先用 DevDomain 簽的')
  const left = Date.parse(cert.notAfter) - now
  if (left <= 0) return t('自己的憑證{date}過期了', fullDate(cert.notAfter))
  return left < millisOf(warn) ? t('自己的憑證{date}到期', fullDate(cert.notAfter)) : ''
}

/** 要提醒的網域。暫停中的不急。 */
export function certTroubles({ config, certs }: AppState, now: number): { site: Site; text: string }[] {
  if (!config) return []
  return config.sites.flatMap((site) => {
    const text = site.paused || !site.options.cert ? '' : certNote(certs[site.options.cert], config.settings.certWarn, now)
    return text ? [{ site, text }] : []
  })
}
