import { ChevronRight } from 'lucide-react'
import { allOf } from '../lib/items'
import { t } from '../lib/lang'
import { duration } from '../lib/requests'
import { hostsOf, type Scope } from '../lib/scope'
import { useStats } from '../pages/stats'
import { Link } from '../router'
import { useApp } from '../state'

/** 最近一小時的摘要，放在「連線」最上面，點了看統計。of 是統計那一頁要選哪一個。 */
export function Recent({ scope, of }: { scope: Scope; of: string }) {
  const app = useApp()
  const total = useStats('1h', hostsOf(scope, allOf(app))).report?.total
  const facts = !total ? [] : total.count === 0 ? [t('最近一小時沒有連線')] : [t('最近一小時{n}次', total.count), total.failed > 0 && t('{n}次出錯', total.failed), total.p95 !== null && t('慢的時候{time}', duration(total.p95))]
  return (
    <p className="recent">
      {facts.filter(Boolean).join(t('，'))}{' '}
      <Link to={`/logs/stats?${new URLSearchParams({ of })}`}>
        {t('看統計')}
        <ChevronRight />
      </Link>
    </p>
  )
}
