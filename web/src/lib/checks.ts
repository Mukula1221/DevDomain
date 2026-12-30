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
  else if (service.state === 'restarting') add('caddy', 'bad', t('Caddy 反覆停止'), { fix: service.message || t('若最近修改過設定，請先還原到上一筆變更。'), link: { to: '/settings/backup', text: t('開啟變更紀錄') } })
  else add('caddy', 'wait', t('Caddy 準備中'))

  if (config) add('config', 'ok', t('設定檔正常'))
  else add('config', 'bad', t('無法讀取設定檔'), { fix: error?.message, link: { to: '/settings/backup', text: t('從變更紀錄還原') } })

  if (service.state !== 'running' || trusted === null) add('cert', 'wait', t('尚未檢查憑證'))
  else if (trusted) add('cert', 'ok', t('這個瀏覽器已信任憑證'))
  else add('cert', 'bad', t('這個瀏覽器尚未信任憑證'), { fix: t('開啟網域時會顯示「不安全」的警告。請執行一次：'), command: host.enabled ? commandOf(os, 'trust') : trustCommand(os, app.uiPort) })

  const local = host.state
  if (!host.enabled) add('host', 'warn', t('尚未連接這台電腦'), { fix: t('container 無法讀取或啟動這台電腦上的專案。請在終端機執行以下指令，會安裝相同版本並保留設定：'), command: connectCommand(os, app.uiPort) })
  else if (!host.online || !local) add('host', 'bad', t('無法偵測這台電腦上的伺服器'), { fix: t('背景程式 devdomain-host 未執行。請執行以下指令：'), command: up })
  else if (local.version !== app.version) add('host', 'warn', t('背景程式版本不一致'), { fix: t('背景程式為{old}，DevDomain 為{version}。請執行以下指令更新：', local.version, app.version), command: up })
  else if (local.elevated) add('host', 'warn', t('背景程式以系統管理員權限執行'), { fix: t('由 DevDomain 啟動的伺服器也會取得相同權限。請使用一般終端機重新執行：'), command: `${commandOf(os, 'down')}\n${up}` })
  else add('host', 'ok', t('自動偵測專案正常'))

  // 有背景程式時，自己新增的網域也是它在連，開在哪個位址都連得到
  if (app.hostDetected || host.online) add('address', 'ok', t('container 可連線到這台電腦'))
  else add('address', 'warn', t('自訂網域的伺服器需要變更位址'), { fix: t('無法連線到 127.0.0.1 上的伺服器，啟動時請加上 --host {address}。', app.listenHint) })

  const open = openServers(local?.projects ?? [])
  if (open.length > 0) add('network', 'warn', t('有伺服器開放給整個網路'), { fix: t('{names}。同一個網路的使用者可直接連線。啟動指令加上 --host 127.0.0.1（Next.js 為 -H 127.0.0.1）可限制為僅這台電腦，網域不受影響。', list(open)) })
  else if (local) add('network', 'ok', t('伺服器僅限這台電腦連線'))

  for (const [id, name, v] of [['release', 'DevDomain', release], ['version', 'Caddy', caddy]] as const)
    if (v.newer && !v.skipped) add(id, 'warn', t('{name} {latest}已推出', name, v.latest), { fix: t('新版可能包含安全性修正。'), link: { to: '/settings/version', text: t('前往更新') } })
  return out
}
