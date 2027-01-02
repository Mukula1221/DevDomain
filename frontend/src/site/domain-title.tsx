import { Copy } from 'lucide-react'
import { useCopy } from '../hooks'
import { type Item, shortName } from '../lib/items'
import { t } from '../lib/lang'
import { IconButton } from '../ui/controls'
import { Kind } from './kind'

/** 網域頁最上面的名稱和「複製網址」。還沒有網域的 container 沒有網址可以複製。 */
export function DomainTitle({ item, url = item.url }: { item: Item; url?: string }) {
  const copy = useCopy()
  const short = shortName(item.domain)
  return (
    <>
      <Kind of={item.container ? 'container' : 'domain'} />
      <span className="domain">
        {short}
        {short !== item.domain && <small>.localhost</small>}
      </span>
      {url && (
        <IconButton label={t('複製網址')} onClick={() => copy(url, t('已複製網址'))}>
          <Copy />
        </IconButton>
      )}
    </>
  )
}
