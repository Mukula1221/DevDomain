import type { OS } from './browser'
import { connectCommand, trustCommand } from './container'
import { list, t } from './lang'
import { currentCopy, serverTitle } from './projects'
import type { AppState, Project } from './types'

export interface Check {
  id: string
  /** wait 是現在還查不出來。 */
  tone: 'ok' | 'warn' | 'bad' | 'wait'
  title: string
  fix?: string
  /** 可以複製的指令。 */
  command?: string
  /** 可以處理的頁面。 */
  link?: { to: string; text: string }
}

export const commandOf = (os: OS, rest: string) => `${os === 'windows' ? '.\\devdomain' : './devdomain.sh'} ${rest}`

/** 開在所有位址的 server，同一個網路的人也連得到。 */
export function openServers(projects: Project[]): string[] {
  return projects.flatMap((p) =>
    (currentCopy(p)?.servers ?? [])
      .filter((s) => s.open)
      .map((s) => {
        const server = p.servers.find((x) => x.path === s.path)
        const name = server && p.servers.length > 1 ? t('{name}的{server}', p.name, serverTitle(p, server)) : p.name
        return s.ports.length > 0 ? t('{what}（{ports}）', name, list(s.ports)) : name
      }),
  )
}

/** 一項一項檢查，有問題的說明怎麼修。DevDomain 起不來時看不到這個畫面，要用 devdomain doctor。 */
export function checkAll({ app, service, caddy, release, config, error, host }: AppState, trusted: boolean | null, os: OS): Check[] {
  const up = commandOf(os, 'up')
  const out: Check[] = []
  const add = (id: string, tone: Check['tone'], title: string, rest: Omit<Check, 'id' | 'tone' | 'title'> = {}) => out.push({ id, tone, title, ...rest })

  if (service.state === 'running') add('caddy', 'ok', t('Caddy {current}正在執行', caddy.current))
  else if (service.state === 'restarting') add('caddy', 'bad', t('Caddy 一直停掉'), { fix: service.message || t('最近改過設定的話，先還原到上一筆。'), link: { to: '/settings/history', text: t('打開變更紀錄') } })
  else add('caddy', 'wait', t('Caddy 還在準備'))

  if (config) add('config', 'ok', t('設定檔讀得到'))
  else add('config', 'bad', t('設定檔讀不出來'), { fix: error?.message, link: { to: '/settings/history', text: t('從變更紀錄還原') } })

  if (service.state !== 'running' || trusted === null) add('cert', 'wait', t('還沒檢查憑證'))
  else if (trusted) add('cert', 'ok', t('這個瀏覽器信任憑證'))
  else add('cert', 'bad', t('這個瀏覽器還不信任憑證'), { fix: t('打開網域會看到「不安全」的警告。執行一次就好：'), command: host.enabled ? commandOf(os, 'trust') : trustCommand(os, app.uiPort) })

  const local = host.state
  if (!host.enabled) add('host', 'warn', t('還沒接上這台電腦'), { fix: t('container 看不到這台電腦上的專案，也不能替你啟動。在終端機執行這一行，會裝上同一版，設定都留著：'), command: connectCommand(os, app.uiPort) })
  else if (!host.online || !local) add('host', 'bad', t('認不到這台電腦上的伺服器'), { fix: t('背景程式 devdomain-host 沒有在跑。執行這個指令就會恢復：'), command: up })
  else if (local.version !== app.version) add('host', 'warn', t('背景程式的版本不一樣'), { fix: t('背景程式是{old}，DevDomain 是{version}。執行這個指令會換成同一版：', local.version, app.version), command: up })
  else if (local.elevated) add('host', 'warn', t('背景程式有系統管理員權限'), { fix: t('從這裡啟動的伺服器也會有。用一般的終端機重新執行一次：'), command: `${commandOf(os, 'down')}\n${up}` })
  else add('host', 'ok', t('會自動接上專案'))

  // 有背景程式時，自己新增的網域也是它在連，開在哪個位址都連得到
  if (app.hostDetected || host.online) add('address', 'ok', t('連得回這台電腦'))
  else add('address', 'warn', t('自己新增的網域，伺服器要換一個位址'), { fix: t('伺服器開在 127.0.0.1 時連不到，啟動時加上 --host {address}。', app.listenHint) })

  const open = openServers(local?.projects ?? [])
  if (open.length > 0) add('network', 'warn', t('有伺服器開給整個網路'), { fix: t('{names}。同一個網路的人打開你電腦的位址就看得到。啟動指令加上 --host 127.0.0.1（Next.js 是 -H 127.0.0.1），就只有這台電腦能連，網域照樣能用。', list(open)) })
  else if (local) add('network', 'ok', t('伺服器都只有這台電腦連得到'))

  for (const [id, name, v] of [['release', 'DevDomain', release], ['version', 'Caddy', caddy]] as const)
    if (v.newer && !v.skipped) add(id, 'warn', t('{name} {latest}出了', name, v.latest), { fix: t('新版常常會修正安全性的問題。'), link: { to: '/settings/version', text: t('去更新') } })
  return out
}
