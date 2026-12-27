import type { AppState } from './types'

export type LogView = 'requests' | 'messages' | 'server'

/** 上次看的是 server log，但是現在一個專案都沒有時，改看連線。狀態還沒讀到時先不動，才不會閃一下。 */
export const viewToShow = (chosen: LogView, state: AppState | null): LogView => (chosen === 'server' && state && !state.host.state?.projects.length ? 'requests' : chosen)
