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
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
})
const fmt = (value: string) => dateTime.format(new Date(value))

function WindowMeter({ label, sample, warning }: { label: string; sample?: QuotaWindow; warning: number }) {
    const used = sample?.usedPercent
    const tone = used == null ? '' : used >= 100 ? 'text-err' : used >= warning ? 'text-warn' : 'text-acc'
    return (
        <div className="grid grid-cols-[2.25rem_minmax(0,1fr)_3rem_7rem] items-center gap-1.5 text-[12px] tabular-nums">
            <span className="text-tx-2">{label}</span>
            <div className="h-1.5 overflow-hidden rounded-full bg-surface-3">
                {used != null && (
                    <div
                        role="meter"
                        aria-label={label + '已用'}
                        aria-valuemin={0}
                        aria-valuemax={100}
                        aria-valuenow={used}
                        className={cn('h-full rounded-full bg-current', tone)}
                        style={{ width: used + '%' }}
                    />
                )}
            </div>
            <span className={cn('text-right font-semibold', used != null && used >= warning && tone)}>
                {used == null ? '—' : Math.floor(used * 10 + 1e-9) / 10 + '%'}
            </span>
            <span className="text-right text-[11.5px] text-tx-2">
                {sample?.resetAt ? fmt(sample.resetAt) + ' 重置' : sample ? '重置时间未知' : '暂无数据'}
            </span>
        </div>
    )
}

// 多个渠道可能共用同一个查询入口，切换筛选时也要保留请求中的状态。
function QueryQuota({ id }: { id: number }) {
    const client = useQueryClient()
    const mutationKey = ['query-quota', id]
    const pending = useIsMutating({ mutationKey }) > 0
    const refresh = useMutation({
        mutationKey,
        mutationFn: () => oauthProvidersApi.refreshQuota(id),
        onSuccess: async () => {
            client.invalidateQueries({ queryKey: ['provider-group-loads'] })
            client.invalidateQueries({ queryKey: ['channel-loads'] })
            await client.invalidateQueries({ queryKey: ['subscription-quotas'] })
            toast.success('订阅额度已更新')
        },
        onError: (error: unknown) => {
            const message = isAxiosError<{ msg?: string }>(error) && error.response?.data?.msg
            toast.error(message || '查询未成功，已保留最近一次有效数据')
        },
    })
    return (
        <Button
            size="mini"
            variant="ghost"
            className="text-acc"
            disabled={pending}
            onClick={() => refresh.mutate()}
            title="向上游查询额度，每个订阅账号每分钟最多一次"
        >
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
}

export function SubscriptionQuota({ provider, quota, warning, loading, failed }: Props) {
    if (!provider.oauth?.connected) return <span>授权后可查看额度</span>
    if (!provider.enabled) return <span>渠道已禁用</span>
    if (loading) return <span>额度加载中…</span>
    if (!quota || warning == null) return <span>{failed ? '额度暂不可用' : '未参与额度监控'}</span>

    return (
        <div className="space-y-1 text-tx">
            <div className="flex min-h-6 flex-wrap items-center gap-x-2 gap-y-1 text-[11.5px]">
                {quota.state === 'warning' ? (
                    <Badge variant="warn">额度预警</Badge>
                ) : quota.state === 'exhausted' ? (
                    <Badge variant="err">额度耗尽</Badge>
                ) : (
                    <span className="text-tx-2">{quota.state === 'unknown' ? '暂无额度数据' : '已用额度'}</span>
                )}
                {quota.channels.length > 1 && (
                    <span className="text-tx-2">{quota.channels.length} 渠道共享</span>
                )}
                <div className="ml-auto">
                    {quota.queryChannel ? (
                        <QueryQuota id={quota.queryChannel} />
                    ) : (
                        <span className="text-tx-3">仅采集响应头</span>
                    )}
                </div>
            </div>
            {(quota.fiveHour || quota.sevenDay) && (
                <>
                    <WindowMeter label="5 小时" sample={quota.fiveHour} warning={warning} />
                    <WindowMeter label="7 天" sample={quota.sevenDay} warning={warning} />
                </>
            )}
        </div>
    )
}

export function QuotaDetails({ quota, names }: { quota: AccountQuota; names: Map<number, string> }) {
    return (
        <div className="min-w-0 space-y-1">
            {quota.channels.length > 1 && (
                <p>共享渠道 · {quota.channels.map((id) => names.get(id) ?? '#' + id).join('、')}</p>
            )}
            {([['5 小时', quota.fiveHour], ['7 天', quota.sevenDay]] as const).map(([label, sample]) =>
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
