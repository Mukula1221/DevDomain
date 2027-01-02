import { api } from '../lib/api'
import { balances } from '../lib/labels'
import { t } from '../lib/lang'
import { tabPath } from '../lib/places'
import { duration } from '../lib/requests'
import { activeTargets, ruleName, shareOf, splits, targetStats, targetStatus, withShare } from '../lib/targets'
import type { Rule, Site } from '../lib/types'
import { useStats } from '../pages/stats'
import { Link } from '../router'
import { useApp } from '../state'
import { Button } from '../ui/controls'
import { Dot, Empty } from '../ui/page'

/** 每個目標現在好不好、最近一小時分到幾次，也可以停用其中一個。 */
export function Targets({ site }: { site: Site }) {
  const { state, run, isBusy } = useApp()
  const { report } = useStats('1h', site.domains)
  const groups = splits(site)
  if (groups.length === 0) return <Empty>{t('只有一個目標，不需負載平衡。')}</Empty>
  const how = balances().find(([v]) => v === site.options.balance)?.[1]
  const paused = site.paused || state!.config!.paused
  return (
    <>
      <p className="fine">
        {t('負載平衡：{how}', how ?? '')} <Link className="btn btn-plain btn-small" to={tabPath({ path: `/site/${site.id}` }, 'settings')}>{t('變更設定')}</Link>
      </p>
      {groups.map(({ action, rule }) => {
        const active = activeTargets(action)
        const flip = (target: string, off: boolean) => {
          const shares = withShare(action, target, { off })
          const next: Site = rule < 0 ? { ...site, shares } : { ...site, rules: site.rules.map((r, i): Rule => (i === rule ? { ...r, shares } : r)) }
          return run(`target:${target}`, () => api.updateSite({ site: next }), { done: off ? t('已停用{target}', target) : t('已啟用{target}', target) })
        }
        return (
          <section key={rule}>
            {(rule >= 0 || groups.length > 1) && <h2>{rule < 0 ? t('整個網域') : ruleName(site.rules[rule]!)}</h2>}
            <table className="log targets">
              <thead>
                <tr>
                  <th>{t('目標')}</th>
                  <th>{t('狀態')}</th>
                  {site.options.balance === 'round_robin' && <th className="num">{t('比重')}</th>}
                  <th className="num">{t('處理中')}</th>
                  <th className="num">{t('最近 1 小時')}</th>
                  <th className="num">{t('錯誤｜次數')}</th>
                  <th className="num">{t('回應時間')}</th>
                  <th>
                    <span className="sr-only">{t('動作')}</span>
                  </th>
                </tr>
              </thead>
              <tbody>
                {action.targets.map((target) => {
                  const share = shareOf(action, target)
                  const status = targetStatus(state!, site.id, action, target)
                  const { count, failed, p50 } = targetStats(report, target)
                  return (
                    <tr key={target}>
                      <td dir="ltr">{target}</td>
                      <td>
                        <span className="target-state">
                          <Dot tone={paused ? 'paused' : status.tone} />
                          {paused ? t('已暫停') : status.text}
                        </span>
                      </td>
                      {site.options.balance === 'round_robin' && <td className="num">{share.weight}</td>}
                      <td className="num">{state!.targets[site.id]?.[target]?.active ?? 0}</td>
                      <td className="num">{count.toLocaleString('en')}</td>
                      <td className="num" data-tone={failed > 0 ? 'bad' : undefined}>
                        {failed.toLocaleString('en')}
                      </td>
                      <td className="num">{p50 === null ? '—' : duration(p50)}</td>
                      <td className="act">
                        <Button className="btn-small" busy={isBusy(`target:${target}`)} disabled={!share.off && active.length === 1} onClick={() => void flip(target, !share.off)}>
                          {share.off ? t('啟用｜目標') : t('停用')}
                        </Button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </section>
        )
      })}
    </>
  )
}
