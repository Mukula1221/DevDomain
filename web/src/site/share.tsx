import { Smartphone } from 'lucide-react'
import { type FormEvent, useEffect, useState } from 'react'
import { useNow, useSubmit } from '../hooks'
import { api } from '../lib/api'
import { currentOS } from '../lib/browser'
import { spoken } from '../lib/captures'
import { connectCommand } from '../lib/container'
import { type Item, shortName } from '../lib/items'
import { t } from '../lib/lang'
import { addressesOf, durations, shareKey, sharesOf, usualOf } from '../lib/share'
import type { PhoneShare, ShareAddress, ShareLink } from '../lib/types'
import { useApp } from '../state'
import { Button, Field, Select } from '../ui/controls'
import { Copyable, Dialog } from '../ui/overlay'

const titleOf = (item: Item) => t('用手機看{name}', item.project && !item.site ? item.project.name : shortName(item.domain))

/** 正在分享的：QR code、網址、還剩多久。 */
function Shared({ share, known, title, onClose }: { share: PhoneShare; known: ShareLink | null; title: string; onClose: () => void }) {
  const { run, isBusy } = useApp()
  const now = useNow(10_000)
  const [link, setLink] = useState(known)
  const id = share.id
  useEffect(() => {
    if (link?.id !== id) void run('share-link', async () => setLink(await api.host.share(id)))
  }, [id, link, run])
  const shown = link?.id === id ? link : null
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <Button busy={isBusy('unshare')} onClick={() => void run('unshare', () => api.host.unshare(id), { done: t('已停止分享') })}>
          {t('停止分享')}
        </Button>
      }
    >
      <div className="share">
        {shown && (
          <svg className="qr" viewBox={`-4 -4 ${shown.size + 8} ${shown.size + 8}`} role="img" aria-label={t('打開網址的 QR code')}>
            <path d={shown.path} />
          </svg>
        )}
        <p>{t('用手機的相機掃描，或打開下面的網址。')}</p>
        <p className="fine">
          {t('還剩{time}', spoken(Date.parse(share.until) - now))}
          {share.seen > 0 && <span>{t('{n}台裝置看過', share.seen)}</span>}
        </p>
      </div>
      {shown && <Copyable label={t('給手機打開的網址')} text={shown.url} />}
      <p className="fine">{t('手機打不開的話，先確認跟這台電腦在同一個網路，再看防火牆有沒有擋住 devdomain-host。')}</p>
    </Dialog>
  )
}

function ShareForm({ item, title, onDone, onClose }: { item: Item; title: string; onDone: (link: ShareLink) => void; onClose: () => void }) {
  const { state, refresh } = useApp()
  const { shareFor, shareAddress } = state!.config!.settings
  const { form, busy, errors, submit } = useSubmit()
  const [found, setFound] = useState<ShareAddress[] | null>(null)
  const [picked, setPicked] = useState(shareAddress)
  const [long, setLong] = useState(usualOf(shareFor))
  useEffect(() => {
    void submit(async () => setFound((await api.host.sharing()).addresses))
    // submit 每次畫都是新的，只要問一次
  }, [])
  const list = addressesOf(found ?? [], shareAddress)
  const address = picked || list[0]?.ip || ''
  const start = (e: FormEvent) => {
    e.preventDefault()
    void submit(async () => {
      onDone(await api.share({ of: [shareKey(item)], for: long, address }))
      await refresh()
    })
  }
  return (
    <Dialog
      title={title}
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>{t('取消')}</Button>
          <Button tone="fill" type="submit" form="share" busy={busy} disabled={!address}>
            {t('開始分享')}
          </Button>
        </>
      }
    >
      <form id="share" ref={form} onSubmit={start}>
        <p>{t('同一個網路的手機，打開連結就看得到這個網站。沒有連結的人看不到。')}</p>
        <div className="fields">
          {list.length > 1 && (
            <Field label={t('哪一個網路')}>{(p) => <Select {...p} value={address} options={list.map((a) => [a.ip, a.name ? t('{name}（{address}）', a.name, a.ip) : a.ip] as const)} onChange={setPicked} />}</Field>
          )}
          <Field label={t('多久之後關掉')}>{(p) => <Select {...p} data-first="" value={long} options={durations(shareFor).map((d) => [d, spoken(d)] as const)} onChange={setLong} />}</Field>
        </div>
        {found && !address && <p className="error form-error">{t('這台電腦沒有連上區域網路，找不到手機連得到的位址。')}</p>}
        {errors.other && <p className="error form-error">{errors.other}</p>}
        {currentOS() !== 'linux' && <p className="fine">{t('第一次用的時候，系統可能會問要不要讓 devdomain-host 接受連線，請選允許。')}</p>}
      </form>
    </Dialog>
  )
}

export function ShareDialog({ item, onClose }: { item: Item; onClose: () => void }) {
  const { state } = useApp()
  const [link, setLink] = useState<ShareLink | null>(null)
  const { host, app } = state!
  const title = titleOf(item)
  const share = sharesOf(state, [shareKey(item)])[0]
  if (!host.enabled || !host.online)
    return (
      <Dialog title={title} onClose={onClose}>
        {host.enabled ? (
          <p>{t('背景程式沒有在跑，現在不能分享。')}</p>
        ) : (
          <>
            <p>{t('要先把 DevDomain 接上這台電腦，手機才連得到。在終端機執行這一行：')}</p>
            <Copyable label={t('接上這台電腦的指令')} text={connectCommand(currentOS(), app.uiPort)} />
          </>
        )}
      </Dialog>
    )
  return share ? <Shared share={share} known={link} title={title} onClose={onClose} /> : <ShareForm item={item} title={title} onDone={setLink} onClose={onClose} />
}

/** 標題下面的標籤：正在分享的寫出來，按了看 QR code 或停止。 */
export function ShareMark({ item }: { item: Item }) {
  const { state } = useApp()
  const now = useNow(10_000)
  const [open, setOpen] = useState(false)
  const share = sharesOf(state, [shareKey(item)])[0]
  return (
    <>
      {share && (
        <p className="marks">
          <button type="button" className="chip" onClick={() => setOpen(true)}>
            <Smartphone aria-hidden="true" />
            {t('分享中，還剩{time}', spoken(Date.parse(share.until) - now))}
          </button>
        </p>
      )}
      {open && <ShareDialog item={item} onClose={() => setOpen(false)} />}
    </>
  )
}