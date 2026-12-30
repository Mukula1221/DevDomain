import { millisOf } from './captures'
import { t } from './lang'
import { fullDate } from './time'
import type { AppState, OwnCert, Site } from './types'

/** 自己的憑證要提醒什麼。沒有要提醒的是空白。 */
export function certNote(cert: OwnCert | undefined, warn: string, now: number): string {
  if (!cert) return ''
  if (cert.broken) return t('無法讀取自訂憑證，暫時使用 DevDomain 簽發的憑證')
  const left = Date.parse(cert.notAfter) - now
  if (left <= 0) return t('自訂憑證已於{date}過期', fullDate(cert.notAfter))
  return left < millisOf(warn) ? t('自訂憑證將於{date}到期', fullDate(cert.notAfter)) : ''
}

/** 要提醒的網域。暫停中的不急。 */
export function certTroubles({ config, certs }: AppState, now: number): { site: Site; text: string }[] {
  if (!config) return []
  return config.sites.flatMap((site) => {
    const text = site.paused || !site.options.cert ? '' : certNote(certs[site.options.cert], config.settings.certWarn, now)
    return text ? [{ site, text }] : []
  })
}
