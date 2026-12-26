import { Link } from 'react-router-dom'

import { Badge } from '@/components/ui/badge'
import { cacheRate } from '@/lib/cacheUsage'
import { percent } from '@/lib/monitoring'
import type { ChannelLoad, ConcurrencyGroup, Provider } from '@/types'

interface Props {
    provider: Provider
    load?: ChannelLoad
    group?: ConcurrencyGroup
}

export function ChannelCapacity({ provider, load, group }: Props) {
    if (!load) {
        return (
            <div className="text-[12px] text-tx-2">
                {provider.enabled ? '暂无调度数据' : '未参与调度'}
                <div>
                    上限 {provider.maxConcurrency || '不限'}
                    {group && ` · ${group.name}`}
                </div>
            </div>
        )
    }
    const { inFlight, limit, sharedInFlight, sharedLimit, health } = load
    const ratio = Math.max(limit ? inFlight / limit : 0, sharedLimit ? sharedInFlight / sharedLimit : 0)
    const status = health.isolated ? '已隔离' : health.cooldownUntil ? '冷却中' : ratio >= 1 ? '已满载' : ''
    return (
        <div className="min-w-[128px] space-y-1 text-[12px] tabular-nums">
            <div className="flex items-center gap-2 font-semibold">
                <span>
                    {inFlight} / {limit || '不限'}
                </span>
                {status && (
                    <Badge
                        variant={health.isolated ? 'err' : 'warn'}
                        title={health.isolatedReason || health.cooldownReason}
                    >
                        {status}
                    </Badge>
                )}
            </div>
            {(load.quotaState === 'warning' || load.quotaState === 'exhausted') && (
                <Link to={`/oauth-credentials?channel=${provider.id}`} className="block hover:underline">
                    <Badge variant={load.quotaState === 'warning' ? 'warn' : 'err'}>
                        {load.quotaState === 'warning' ? '订阅额度预警' : '订阅额度耗尽'}
                    </Badge>
                </Link>
            )}
            {(limit > 0 || sharedLimit > 0) && (
                <div className="flex items-center gap-2 text-tx-2">
                    <div className="h-1.5 w-20 overflow-hidden rounded-full bg-surface-3">
                        <div
                            className={`h-full rounded-full ${ratio >= 1 ? 'bg-warn' : 'bg-acc'}`}
                            style={{ width: `${Math.min(100, ratio * 100)}%` }}
                        />
                    </div>
                    {Math.round(ratio * 100)}%
                </div>
            )}
            {sharedLimit > 0 && (
                <div className="text-tx-2">
                    {group?.name ?? '账号共享'} {sharedInFlight}/{sharedLimit}
                </div>
            )}
            <div className="text-tx-2">{load.sessions} 个粘性会话</div>
            {load.recent ? (
                <details className="text-tx-2">
                    <summary className="cursor-pointer text-acc">
                        本渠道近 5h 加权 {Math.round(load.weightedFiveHours).toLocaleString()}
                    </summary>
                    <div className="space-y-1 pt-1">
                        <div>近 1h 加权 {Math.round(load.weightedHour).toLocaleString()}</div>
                        {[load.recent, load.sharedRecent].map((recent, index) => recent && (
                            <div key={index} className="space-y-1">
                                <div className="font-semibold">{index ? group?.name || '共享账号' : '本渠道'}</div>
                                {([['hour', '1h'], ['fiveHours', '5h'], ['day', '24h']] as const).map(([key, label]) => {
                                    const usage = recent[key]
                                    return (
                                        <div key={key}>
                                            {label} · {usage.requests} 次 ·{' '}
                                            {(usage.input + usage.cached + usage.output).toLocaleString()} Token
                                            <div className="text-tx-3">缓存命中率 {percent(cacheRate(usage))}</div>
                                        </div>
                                    )
                                })}
                            </div>
                        ))}
                    </div>
                </details>
            ) : (
                <div className="text-tx-3">用量快照暂不可用</div>
            )}
        </div>
    )
}
