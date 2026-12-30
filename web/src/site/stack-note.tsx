import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { api } from '../lib/api'
import { list, t } from '../lib/lang'
import { poll } from '../lib/poll'
import { messageOf } from '../lib/problems'
import type { StackImage, StackState } from '../lib/types'
import { useApp } from '../state'
import { Button, IconButton } from '../ui/controls'
import { Confirm, Dialog } from '../ui/overlay'
import { Empty, Loading } from '../ui/page'
import { Console } from './log'
import { Alarm } from './status'

/** 建立、建置和下載時印出來的。 */
export function StackLog({ stack, onClose }: { stack: StackState; onClose: () => void }) {
  const [text, setText] = useState<string>()
  const [wrong, setWrong] = useState('')
  const { id } = stack
  useEffect(
    () =>
      poll(async () => {
        try {
          setText((await api.host.stackLog(id)).text)
          setWrong('')
        } catch (e) {
          setWrong(messageOf(e))
        }
        return 1000
      }),
    [id],
  )
  const title = t('{name}的建置 log', stack.name)
  return (
    <Dialog wide title={title} onClose={onClose}>
      {wrong ? <p className="form-error">{wrong}</p> : text === undefined ? <Loading /> : text.trim() === '' ? <Empty>{t('尚無 log。')}</Empty> : <Console text={text} words="" run={id} label={title} />}
    </Dialog>
  )
}

/** 啟動失敗的原因，可以重試和看 log。 */
export function StackNote({ stack, onDone }: { stack: StackState; onDone?: () => void }) {
  const { run, isBusy } = useApp()
  const [reading, setReading] = useState(false)
  const act = (action: 'create' | 'pull' | 'dismiss') => run(`stack:${stack.id}`, () => api.host.actStack(stack.id, action)).then(onDone)
  return (
    <Alarm title={stack.unloaded ? t('{name}的 image 下載失敗', stack.name) : t('{what}啟動失敗', stack.name)} detail={stack.wrong}>
      <span className="grow" />
      <Button className="btn-small" busy={isBusy(`stack:${stack.id}`)} onClick={() => act(stack.unloaded ? 'pull' : 'create')}>
        {t('重試')}
      </Button>
      <Button tone="quiet" className="btn-small" onClick={() => setReading(true)}>
        {t('檢視 log')}
      </Button>
      <IconButton label={t('關閉')} onClick={() => act('dismiss')}>
        <X />
      </IconButton>
      {reading && <StackLog stack={stack} onClose={() => setReading(false)} />}
    </Alarm>
  )
}

/** 會換掉哪些 image。視窗放在卡片裡，用 li 的話會套到卡片清單的樣式。 */
export function ImageList({ images }: { images: StackImage[] }) {
  return (
    <>
      <div className="images" role="list">
        {images.map(({ name, services, loose }) => (
          <div key={name} role="listitem">
            {name ? <code>{name}</code> : t('從 Dockerfile 建置')}
            {loose && <span className="chip">{t('未指定版本')}</span>}
            <small>{list(services)}</small>
          </div>
        ))}
      </div>
      {images.some((m) => m.loose && m.data) && <p className="form-error">{t('資料庫未指定版本。換成新的大版本後，可能無法讀取原本的資料。請先備份，或在檔案中指定版本，例如 postgres:18。')}</p>}
    </>
  )
}

/** 下載新版，再用它重新建立 container。 */
export function PullStack({ stack, onClose, onDone }: { stack: StackState; onClose: () => void; onDone: () => void }) {
  const { run } = useApp()
  const [images, setImages] = useState<StackImage[]>()
  const [wrong, setWrong] = useState('')
  const { id, name } = stack
  useEffect(() => {
    let left = false
    api.host.stackImages(id).then(
      (got) => left || setImages(got.images),
      (e: unknown) => left || setWrong(messageOf(e)),
    )
    return () => {
      left = true
    }
  }, [id])
  const key = `stack:${id}`
  const start = async () => images !== undefined && run(key, () => api.host.actStack(id, 'pull')).then((ok) => (onDone(), ok))
  return (
    <Confirm title={t('要更新{name}的 image 嗎？', name)} confirm={t('下載並重新建立')} busyKey={key} safe={!images?.some((m) => m.loose && m.data)} onClose={onClose} onConfirm={start}>
      <p>{t('下載後會重新建立 container，volume 中的資料會保留。')}</p>
      {wrong ? <p className="form-error">{wrong}</p> : images ? <ImageList images={images} /> : <p>{t('讀取中')}</p>}
    </Confirm>
  )
}

/** 只從清單移除，container 照樣留著。 */
export function DropStack({ stack, onClose, onDone }: { stack: StackState; onClose: () => void; onDone: () => void }) {
  const { run } = useApp()
  const key = `stack:${stack.id}`
  return (
    <Confirm title={t('要從清單移除{name}嗎？', stack.name)} confirm={t('移除')} busyKey={key} onClose={onClose} onConfirm={() => run(key, () => api.host.dropStack(stack.id), { done: t('已移除{name}', stack.name) }).then((ok) => (onDone(), ok))}>
      <p>{t('只移除 DevDomain 記錄的設定，container 不受影響。')}</p>
    </Confirm>
  )
}
