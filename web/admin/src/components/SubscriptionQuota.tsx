import { useIsMutating, useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Gauge, Loader2 } from 'lucide-react'
import { toast } from 'sonner'

import { oauthProvidersApi } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { AccountQuota, Provider, QuotaWindow } from '@/types'

const dateTime = new Intl.DateTimeFormat('zh-CN', {
    month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', hour12: false,
})
const fmt = (value: string) => dateTime.format(new Date(value))

function updatedAt(at: string, now: number) {
    const minutes = Math.floor((now - Date.parse(at)) / 60_000)
    if (minutes < 1) return '刚刚更新'
    if (minutes < 60) return minutes + ' 分钟前'
    if (minutes < 1440) return Math.floor(minutes / 60) + ' 小时前'
    return fmt(at)
}

function WindowMeter({ label, current, previous, warning, now }: {
    label: string
    current?: QuotaWindow
    previous?: QuotaWindow
    warning: number
    now: number
}) {
    const sample = current ?? previous
    const used = sample?.usedPercent
    const reset = sample?.resetAt && Date.parse(sample.resetAt) <= now
    const stale = !current || reset
    const tone = stale ? 'text-tx-3' : used == null ? '' : used >= 100 ? 'text-err' : used >= warning ? 'text-warn' : 'text-acc'
    const value = used == null ? '—' : Math.floor(used * 10 + 1e-9) / 10 + '%'
    return (
        <div className="grid grid-cols-[2.25rem_minmax(0,1fr)_auto_7rem] items-center gap-1.5 text-xs tabular-nums"
            title={sample && label + ' · ' + fmt(sample.observedAt) + ' 更新' + (sample.resetAt ? ' · ' + fmt(sample.resetAt) + ' 重置' : '')}>
            <span className="text-tx-2">{label}</span>
            <div className="h-1.5 overflow-hidden rounded-full bg-surface-3">
                {used != null && !reset && (
                    <div role="meter" aria-label={label + (stale ? '上次记录' : '已用')}
                        aria-valuemin={0} aria-valuemax={100} aria-valuenow={used}
                        className={cn('h-full rounded-full bg-current', tone)}
                        style={{ width: used + '%' }} />
                )}
            </div>
            <span className={cn('min-w-12 text-right font-semibold', stale || (used != null && used >= warning) ? tone : '')}>
                {sample && stale && <span className="mr-1 text-[11px] font-normal">上次</span>}{value}
            </span>
            <span className="text-right text-[11.5px] text-tx-2">
                {reset ? '已重置，待更新' : sample?.resetAt ? fmt(sample.resetAt) + ' 重置' : sample ? '重置时间未知' : '暂无数据'}
            </span>
        </div>
    )
}

function QueryQuota({ id, busy, retryAt }: { id: number; busy: boolean; retryAt?: string }) {
    const client = useQueryClient()
    const mutationKey = ['query-quota', id]
    const pending = useIsMutating({ mutationKey }) > 0 || busy
    const refresh = useMutation({
        mutationKey,
        mutationFn: () => oauthProvidersApi.refreshQuota(id),
        onSuccess: () => toast.success('订阅额度已更新'),
        onError: (error: unknown) => {
            const message = isAxiosError<{ msg?: string }>(error) && error.response?.data?.msg
            toast.error(message || '查询未成功，已保留最近一次记录')
        },
        onSettled: async () => {
            void client.invalidateQueries({ queryKey: ['provider-group-loads'] })
            void client.invalidateQueries({ queryKey: ['channel-loads'] })
            await client.invalidateQueries({ queryKey: ['subscription-quotas'] })
        },
    })
    return (
        <Button size="mini" variant="ghost" className="text-acc" disabled={pending || !!retryAt}
            onClick={() => refresh.mutate()}
            title={retryAt ? fmt(retryAt) + ' 后可重试' : '向上游查询额度，每个订阅账号每分钟最多一次'}>
            {pending ? <Loader2 className="animate-spin" /> : <Gauge />}
            {pending ? '查询中' : '查额度'}
        </Button>
    )
}

interface Props {
    provider: Provider
    quota?: AccountQuota
    warning?: number
    loading: boolean
    failed: boolean
    refreshing: boolean
    nowMs: number
}

export function SubscriptionQuota({ provider, quota, warning, loading, failed, refreshing, nowMs }: Props) {
    if (!provider.oauth?.connected) return <span>授权后可查看额度</span>
    if (!provider.enabled) return <span>渠道已禁用</span>
    if (loading) return <span>额度加载中…</span>
    if (!quota || warning == null) return <span>{failed ? '额度暂不可用' : '未参与额度监控'}</span>
    const last = quota.lastKnown
    const latest = [quota.fiveHour, quota.sevenDay, last?.fiveHour, last?.sevenDay, quota.unified]
        .filter(w => w != null).sort((a, b) => Date.parse(b.observedAt) - Date.parse(a.observedAt))[0]

    return (
        <div className="space-y-1 text-tx">
            <div className="flex min-h-6 flex-wrap items-center gap-x-2 gap-y-1 text-[11.5px]">
                {quota.state === 'warning' ? (
                    <Badge variant="warn">额度预警</Badge>
                ) : quota.state === 'exhausted' ? (
                    <Badge variant="err">额度耗尽</Badge>
                ) : (
                    <span className="text-tx-2">{quota.state !== 'unknown' ? '已用额度' : last ? '上次额度' : refreshing ? '正在补查额度' : '暂无额度数据'}</span>
                )}
                {latest && <span className="text-tx-3" title={fmt(latest.observedAt) + ' 更新'}>{updatedAt(latest.observedAt, nowMs)}</span>}
                {quota.channels.length > 1 && <span className="text-tx-2">{quota.channels.length} 渠道共享</span>}
                <div className="ml-auto">
                    {quota.queryChannel ? (
                        <QueryQuota id={quota.queryChannel} busy={refreshing} retryAt={quota.retryAt} />
                    ) : (
                        <span className="text-tx-3">仅采集响应头</span>
                    )}
                </div>
            </div>
            {quota.unified && <p className="text-xs text-err">订阅额度耗尽，上游未指定窗口</p>}
            {(quota.fiveHour || quota.sevenDay || last) && (
                <>
                    <WindowMeter label="5 小时" current={quota.fiveHour} previous={last?.fiveHour} warning={warning} now={nowMs} />
                    <WindowMeter label="7 天" current={quota.sevenDay} previous={last?.sevenDay} warning={warning} now={nowMs} />
                </>
            )}
            {quota.retryAt ? (
                <p className="text-[11.5px] text-warn">查询失败，{fmt(quota.retryAt)} 后可重试</p>
            ) : last && (
                <p className="text-[11.5px] text-tx-3">灰色为历史记录，不参与调度</p>
            )}
        </div>
    )
}

export function QuotaDetails({ quota, names }: { quota: AccountQuota; names: Map<number, string> }) {
    const five = quota.fiveHour ?? quota.lastKnown?.fiveHour
    const week = quota.sevenDay ?? quota.lastKnown?.sevenDay
    return (
        <div className="min-w-0 space-y-1">
            {quota.channels.length > 1 && (
                <p>共享渠道 · {quota.channels.map((id) => names.get(id) ?? '#' + id).join('、')}</p>
            )}
            {([['5 小时', five], ['7 天', week]] as const).map(([label, sample]) =>
                sample && (
                    <p key={label}>
                        {label}额度 · {sample.source === 'headers' ? '响应头' : '主动查询'} · {fmt(sample.observedAt)} 更新
                    </p>
                ),
            )}
            {quota.resumeAt && <p>预计恢复调度 · {fmt(quota.resumeAt)}</p>}
        </div>
    )
}
