import { lazy, Suspense, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { format, startOfDay, subDays, subHours } from 'date-fns'
import { ChartNoAxesCombined, RefreshCw } from 'lucide-react'
import { Link } from 'react-router-dom'

import { adminUserApi, oauthProvidersApi } from '@/api'
import { useUsageReport, type UsageEntry, type UsageRange, type useTodayUsage } from '@/api/channelUsage'
import type { Metric } from '@/components/UsageTrend'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { cacheRate } from '@/lib/cacheUsage'
import { count, duration, percent } from '@/lib/monitoring'
import { billedUSD, usd } from '@/lib/pricing'
import type { Provider } from '@/types'

const UsageSeries = lazy(() => import('@/components/UsageTrend').then(module => ({ default: module.UsageSeries })))
const compact = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 })
const money = (value: number | null) => value == null ? '—' : billedUSD.format(value)

type Channel = Pick<Provider, 'id' | 'name' | 'oauth'>

export function TodayUsage({ provider, today }: { provider: Channel; today: ReturnType<typeof useTodayUsage> }) {
    const [open, setOpen] = useState(false)
    const row = today.data?.get(provider.id)
    const label = today.isError ? '今日用量读取失败' : today.isLoading ? '正在读取用量…'
        : '今日 ' + compact.format(row?.requestCount ?? 0) + ' 次 · ' + compact.format(row?.totalTokens ?? 0)
            + ' Token · ' + usd.format(row?.cost ?? 0)
    return (
        <>
            <button type="button" className="flex max-w-full items-center gap-1 text-left text-xs font-medium tabular-nums text-acc hover:underline"
                aria-label={'查看 ' + provider.name + ' 的渠道用量'} onClick={() => setOpen(true)}
                title={row ? count(row.requestCount) + ' 次 · ' + count(row.totalTokens) + ' Token · 用户费用 ' + money(row.cost) : '查看渠道用量'}>
                <ChartNoAxesCombined className="size-3.5 shrink-0" />
                <span className="whitespace-normal">{label}</span>
            </button>
            {open && <ChannelUsageDialog channel={provider} onClose={() => setOpen(false)} />}
        </>
    )
}

function Summary({ row, account }: { row: UsageEntry; account: boolean }) {
    const [fixed, setFixed] = useState('')
    const stats = [
        ['请求数', count(row.requestCount), '成功 ' + count(row.successCount) + ' · 错误 ' + count(row.errorCount)],
        ['总 Token', count(row.totalTokens), '输出 ' + count(row.outputTokens)],
        ['缓存命中率', percent(cacheRate(row)), '有效样本 ' + count(row.cacheSamples) + ' 次'],
        ['用户费用', money(row.cost), '有计价记录 ' + count(row.pricedRequests) + ' 次'],
    ]
    return (
        <div className="space-y-3">
            <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {stats.map(([title, value, note]) => (
                    <div key={title} className="rounded-xl bg-surface-2 p-3">
                        <dt className="text-tx-2">{title}</dt>
                        <dd className="my-1 break-all text-base font-bold text-tx">{value}</dd>
                        <dd className="text-tx-3">{note}</dd>
                    </div>
                ))}
            </dl>
            <dl className="grid grid-cols-2 gap-x-4 gap-y-2 sm:grid-cols-3">
                {[
                    ['总输入', count(row.inputTokens)], ['普通输入', count(row.uncachedTokens)], ['未拆分输入', count(row.unknownInputTokens)],
                    ['缓存读取', count(row.cacheReadTokens)], ['缓存写入', count(row.cacheWriteTokens)],
                    ['写入 5m / 1h', count(row.cacheWrite5mTokens) + ' / ' + count(row.cacheWrite1hTokens)],
                    ['429 / 有切换', count(row.limitedCount) + ' / ' + count(row.failoverCount)],
                    ['平均首字', duration(row.avgFirstMs)], ['平均耗时', duration(row.avgLatencyMs)],
                    ['标准费用', money(row.standardCost)], ['预估采购', money(row.upstreamCost)], ['预估毛利', money(row.profit)],
                ].map(([title, value]) => (
                    <div key={title} className="flex flex-col gap-x-1 sm:flex-row sm:flex-wrap sm:justify-between">
                        <dt className="text-tx-2">{title}</dt><dd className="break-all font-medium text-tx">{value}</dd>
                    </div>
                ))}
            </dl>
            <details className="text-tx-2">
                <summary className="cursor-pointer text-acc">
                    统计口径 · 采购价已覆盖 {count(row.estimatedRequests)} / {count(row.pricedRequests)} 笔
                    {account && ' · 固定订阅费测算'}
                </summary>
                <div className="space-y-1 pt-2 leading-relaxed">
                    <p>按请求开始时间归入最终渠道，每次请求只计一次，排除本地拒绝。缓存命中率按有效输入 Token 加权。缓存读数缺失时，无法区分的输入单列。</p>
                    <p>采购估算按请求时的标准模型费用乘以渠道采购倍率，再加工具费。缺少采购价时不估算毛利。订阅实际支出以账单为准。</p>
                    {account && (
                        <div className="flex flex-wrap items-center gap-2 pt-1">
                            <label htmlFor="fixed-subscription">本时段分摊的订阅费（美元）</label>
                            <Input compact id="fixed-subscription" className="w-28" type="number" min={0} step="any" placeholder="仅本次测算"
                                value={fixed} onChange={event => setFixed(event.target.value)} />
                            {fixed && Number(fixed) >= 0 && <span>用户费用减订阅费 {money(row.cost - Number(fixed))}</span>}
                        </div>
                    )}
                </div>
            </details>
        </div>
    )
}

const columns = ['请求', '错误', '总 Token', '普通输入', '命中率', '用户费用']
const breakdowns = [
    { value: 'model', label: '模型', filter: 'model' },
    { value: 'user_id', label: '用户', filter: 'userId' },
    { value: 'api_key_id', label: 'API 密钥', filter: 'apiKeyId' },
    { value: 'provider_group_id', label: '分组', filter: 'providerGroupId' },
    { value: 'channel_id', label: '渠道', filter: 'channelId' },
]

function Report({ id, range, account }: { id: number; range: UsageRange; account: boolean }) {
    const [metric, setMetric] = useState<Metric | 'cost'>('tokens')
    const [dimension, setDimension] = useState('model')
    const scope = account ? 'account' : 'channel'
    const summary = useUsageReport(id, 'summary', range, scope)
    const trend = useUsageReport(id, 'trend', range, scope)
    const breakdown = useUsageReport(id, 'breakdown', range, scope, dimension)
    const users = useQuery({ queryKey: ['users'], queryFn: adminUserApi.list, enabled: dimension === 'user_id' })
    const row = summary.data?.rows[0]
    const step = trend.data?.stepSeconds ?? 0
    const points = (trend.data?.rows ?? []).map(item => ({
        ...item, requests: item.requestCount,
        label: format(Date.parse(range.from) + Number(item.value) * step * 1000, step >= 86400 ? 'MM-dd' : 'MM-dd HH:mm'),
    }))
    const current = breakdowns.find(b => b.value === dimension)!
    const audit = (value?: string) => {
        const params = new URLSearchParams({ ...range, attributed: '1' })
        params.set(account ? 'accountChannelId' : 'channelId', String(id))
        if (value) params.set(current.filter, value)
        return '/admin/audit-logs?' + params
    }
    const identity = (item: UsageEntry) => {
        if (dimension === 'provider_group_id' && item.value === '0') return '未分组'
        if (!item.value) return '未指定'
        if (dimension === 'model') return item.value
        const name = dimension === 'user_id' ? users.data?.find(u => String(u.id) === item.value)?.username : item.name
        return (name || current.label) + ' #' + item.value
    }
    return (
        <>
            {summary.isError ? <p className="text-err">用量读取失败，请刷新重试。</p>
                : row ? <Summary key={range.from + range.to} row={row} account={account} /> : <p>正在读取用量…</p>}
            <div className="flex min-w-0 flex-col rounded-xl border border-line">
                <div className="flex flex-wrap items-center justify-between gap-2 p-3">
                    <SegmentedControl size="sm" ariaLabel="趋势指标" value={metric} onChange={setMetric} options={[
                        { value: 'tokens', label: 'Token' }, { value: 'requests', label: '请求' },
                        { value: 'cache', label: '缓存命中率' }, { value: 'cost', label: '用户费用' },
                    ]} />
                    <Link className="text-acc hover:underline" to={audit()}>查看审计日志 →</Link>
                </div>
                {trend.isLoading ? <div className="h-40 animate-pulse bg-surface-2" /> :
                    <Suspense fallback={<div className="h-40 animate-pulse bg-surface-2" />}>
                        <UsageSeries source="channel" period={String(step)} rows={points} metric={metric} failed={trend.isError} />
                    </Suspense>}
            </div>
            <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <SegmentedControl size="sm" ariaLabel="明细维度" value={dimension} onChange={setDimension}
                        options={account ? breakdowns : breakdowns.slice(0, -1)} />
                    <span className="text-tx-3">按请求数取前 20 项</span>
                </div>
                {breakdown.isError ? <p className="text-err">明细读取失败，请刷新重试。</p> : breakdown.isLoading ? <p>正在读取明细…</p>
                    : !breakdown.data?.rows.length ? <p className="py-3 text-center text-tx-3">该时段暂无明细</p> : (
                        <Table className="channel-usage-breakdown whitespace-nowrap text-xs [&_td]:p-2 [&_th]:px-2">
                            <TableHeader><TableRow>
                                <TableHead>{current.label}</TableHead>
                                {columns.map(title =>
                                    <TableHead key={title} className="text-right">{title}</TableHead>)}
                            </TableRow></TableHeader>
                            <TableBody>
                                {breakdown.data.rows.map(item => (
                                    <TableRow key={item.value} className="text-right">
                                        <TableCell className="max-w-52 whitespace-normal break-all text-left">
                                            {item.value && (dimension !== 'provider_group_id' || item.value !== '0') ? <Link className="text-acc hover:underline" to={audit(item.value)}>{identity(item)}</Link> : identity(item)}
                                        </TableCell>
                                        {[count(item.requestCount), count(item.errorCount), count(item.totalTokens), count(item.uncachedTokens),
                                            percent(cacheRate(item)), money(item.cost)].map((value, index) => (
                                                <TableCell key={columns[index]} data-label={columns[index]}>{value}</TableCell>
                                            ))}
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    )}
            </div>
        </>
    )
}

const periods = [
    { value: 'today', label: '今天' }, { value: 'yesterday', label: '昨天' },
    { value: '7', label: '近 7 天' }, { value: '30', label: '近 30 天' },
    { value: 'custom', label: '自定义' },
]
const dateFormat = "yyyy-MM-dd'T'HH:mm"

export function ChannelUsageDialog({ channel, days, onClose }: {
    channel: Channel; days?: string; onClose: () => void
}) {
    const queryClient = useQueryClient()
    const [now, setNow] = useState(() => new Date())
    const [scope, setScope] = useState<'channel' | 'account'>('channel')
    const [period, setPeriod] = useState(days || 'today')
    const [start, setStart] = useState(() => format(startOfDay(subDays(now, 6)), dateFormat))
    const [end, setEnd] = useState(() => format(now, dateFormat))
    const account = scope === 'account'
    const quotas = useQuery({
        queryKey: ['subscription-quotas'],
        queryFn: ({ signal }) => oauthProvidersApi.quotas(signal),
        enabled: account, staleTime: 15_000, retry: false,
    })
    const quota = quotas.data?.accounts.find(q => q.channels.includes(channel.id))
    const windows = [
        { value: 'fiveHour', label: '本轮 5h', hours: 5, window: quota?.fiveHour ?? quota?.lastKnown?.fiveHour, previous: !quota?.fiveHour },
        { value: 'sevenDay', label: '本轮 7 天', hours: 168, window: quota?.sevenDay ?? quota?.lastKnown?.sevenDay, previous: !quota?.sevenDay },
    ].flatMap(item => {
        if (!account || !item.window?.resetAt) return []
        const reset = new Date(item.window.resetAt)
        const from = subHours(reset, item.hours)
        return from < now && now < reset ? [{ ...item, from, reset, used: item.window.usedPercent }] : []
    })
    const selected = windows.find(w => w.value === period)
    const options = days && !periods.some(p => p.value === days)
        ? [...periods, { value: days, label: days === '1' ? '近 24h' : '近 ' + days + ' 天' }] : periods
    const midnight = startOfDay(now)
    const from = selected?.from ?? (period === 'custom' ? new Date(start) : period === 'today' ? midnight
        : period === 'yesterday' ? subDays(midnight, 1) : subHours(now, 24 * Number(period)))
    const to = period === 'custom' ? new Date(end) : period === 'yesterday' ? midnight : now
    const valid = from < to && to.getTime() - from.getTime() <= 366 * 86400_000
    return (
        <Dialog open size="xl" title="渠道用量" description={channel.name + ' · #' + channel.id} onClose={onClose}
            className="max-w-[860px]" bodyClassName="space-y-4 text-xs tabular-nums">
            <div className="space-y-2">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    {channel.oauth?.connected && (
                        <SegmentedControl size="sm" ariaLabel="统计范围" value={scope} onChange={next => {
                            setScope(next)
                            if (period === 'fiveHour' || period === 'sevenDay') setPeriod('today')
                            setNow(new Date())
                        }} options={[{ value: 'channel', label: '仅此渠道' }, { value: 'account', label: '当前订阅账号' }]} />
                    )}
                    <SegmentedControl size="sm" ariaLabel="用量时段" value={period} onChange={next => {
                        setNow(new Date())
                        setPeriod(next)
                    }} options={[...options, ...windows]} />
                    <Button size="iconSm" variant="ghost" onClick={() => {
                        setNow(new Date())
                        if (period === 'custom' || period === 'yesterday') {
                            void queryClient.invalidateQueries({ queryKey: ['channel-usage', channel.id] })
                        }
                        void queryClient.invalidateQueries({ queryKey: ['channel-usage', 'today'] })
                        if (account) void quotas.refetch()
                    }} aria-label="刷新用量"><RefreshCw /></Button>
                </div>
                {period === 'custom' && (
                    <div className="grid gap-2 sm:grid-cols-2">
                        <Input compact type="datetime-local" aria-label="开始时间" value={start} onChange={e => setStart(e.target.value)} />
                        <Input compact type="datetime-local" aria-label="结束时间（不含）" value={end} onChange={e => setEnd(e.target.value)} />
                    </div>
                )}
                {account && <p className="leading-relaxed text-tx-2">
                    合并当前订阅在本网关有账号归属记录的渠道，旧记录和网关外请求不计入。{selected &&
                        (selected.previous ? '上次记录已用 ' : '上游已用 ') + percent(selected.used) + '，' + format(selected.reset, 'MM-dd HH:mm') + ' 重置。'}
                </p>}
                {valid && <p className="text-tx-3">{format(from, 'yyyy-MM-dd HH:mm:ss')} 至 {format(to, 'yyyy-MM-dd HH:mm:ss')} · 本地时间，截止时间不计入</p>}
            </div>
            {valid ? <Report key={scope} id={channel.id} account={account} range={{ from: from.toISOString(), to: to.toISOString() }} />
                : <p className="text-err">{period === 'custom' ? '请填写有效的起止时间，最长 366 天。' : '订阅窗口已失效，请切换时段。'}</p>}
        </Dialog>
    )
}
