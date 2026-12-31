import type { Status } from './items'
import { t } from './lang'
import type { Crate, CrateStatus, Need } from './types'

export const crateStatus = (state: CrateStatus): Status =>
  ({
    running: { tone: 'on', text: t('執行中') } as const,
    starting: { tone: 'moving', text: t('啟動中') } as const,
    unhealthy: { tone: 'bad', text: t('健康檢查未通過') } as const,
    stopped: { tone: 'off', text: t('未執行') } as const,
    missing: { tone: 'off', text: t('尚未建立') } as const,
    '': { tone: 'off', text: t('無法取得狀態') } as const,
  })[state]

/** 沒有名稱的是整個 compose 檔，寫 compose 專案的名稱或檔名。 */
export const nameOf = ({ name, file, project = '' }: Pick<Need, 'name' | 'file'> & { project?: string }) => name || project || file.split(/[\\/]/).at(-1)!

/** 在網址裡怎麼寫是哪一個。整個 compose 的後面多一條斜線，裡面可能有同名的 container。 */
export const crateKey = (need: Pick<Need, 'engine' | 'name' | 'file' | 'project'>): string => `${need.engine}-${nameOf(need)}${need.name ? '' : '/'}`

export const crateLinkTo = (find: string): string => `/containers?${new URLSearchParams({ find })}`
/** 「Containers」頁的那一項。 */
export const crateLink = (need: Need): string => crateLinkTo(crateKey(need))

/** 大概是做什麼的，用來選圖示。 */
export const kindOf = ({ image, web }: Pick<Crate, 'image' | 'web'>): 'data' | 'web' | 'other' =>
  /postgres|pgvector|postgis|timescale|mysql|mariadb|mssql|sqlserver|mongo|redis|valkey|elasticsearch|opensearch|clickhouse|cassandra|neo4j|oracle|minio/i.test(image) ? 'data' : web > 0 ? 'web' : 'other'

/** 畫面上的稱呼。在 compose 裡的寫服務名稱，完整的名稱前面都是專案名稱。 */
export const shortOf = ({ name, project, service }: Pick<Crate, 'name' | 'project' | 'service'>): string => (project && service) || name

/** image 不用寫是從哪裡下載的，docker.io 是預設的。 */
export const imageOf = (image: string): string => image.replace(/^docker\.io\/(library\/)?/, '')

/** docker 自己取的編號有 64 個字，只寫前面就認得出來。 */
export const shortId = (text: string): string => (/^[0-9a-f]{64}$/.test(text) ? `${text.slice(0, 12)}…` : text)

/** 在 WSL 裡的寫成 docker@Ubuntu，後面是 WSL 的名稱。 */
export const splitEngine = (engine: string): [program: string, distro: string] => {
  const [program, distro = ''] = engine.split('@')
  return [program!, distro]
}

/** 畫面上寫在哪一個 WSL 裡，這台電腦自己的是空白。 */
export const whereIs = (engine: string): string => {
  const [, distro] = splitEngine(engine)
  return distro && `WSL ${distro}`
}

/** 句子裡的稱呼，例如 podman 或 docker（WSL Ubuntu）。 */
export const engineName = (engine: string): string => (whereIs(engine) ? t('{what}（{why}）', splitEngine(engine)[0], whereIs(engine)) : engine)

/** 網址裡用的名稱。WSL 裡外可能有一樣的名稱，指令也是這樣寫。 */
export const idOf = ({ engine, name }: Pick<Need, 'engine' | 'name'>): string => [name, splitEngine(engine)[1]].filter(Boolean).join('@')

/** 用點隔開，空白的不寫。 */
export const dotted = (...parts: string[]): string => parts.filter(Boolean).join(' · ')
