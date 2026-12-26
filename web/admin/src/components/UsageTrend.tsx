import { useId, useState } from 'react'
import { format } from 'date-fns'
import { ArrowRight, ChartSpline } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

import { Card, CardHeader } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { SegmentedControl } from '@/components/ui/segmented'
import { cacheRate } from '@/lib/cacheUsage'
import { billedUSD } from '@/lib/pricing'
import { count, percent } from '@/lib/monitoring'
import type { CacheStats, DashboardTrend, UsageStats } from '@/types'

interface TrendPoint extends CacheStats {
    cost?: number
    outputTokens?: number
    label: string
    requests?: number
}

interface UsageTrendProps {
    platform: boolean
    period: string
    onPeriodChange: (period: string) => void
    rows: TrendPoint[]
    range?: Pick<DashboardTrend, 'from' | 'to'>
    usage?: UsageStats
    loading: boolean
    failed: boolean
}

const platformPeriods = [
    { value: '1h', label: '1 小时' },
    { value: '24h', label: '24 小时' },
    { value: '7d', label: '7 天' },
]
const personalPeriods = [{ value: '7', label: '7 天' }, { value: '30', label: '30 天' }]

export type Metric = 'requests' | 'tokens' | 'cache'

export function TrendSwitch({ value, onChange }: { value: Metric; onChange: (value: Metric) => void }) {
    return (
        <SegmentedControl size="sm" ariaLabel="趋势指标" value={value} onChange={onChange} options={[
            { value: 'requests', label: '请求量' },
            { value: 'tokens', label: 'Token 用量' },
            { value: 'cache', label: '缓存命中率' },
        ]} />
    )
}

export function UsageTrend({ platform, period, onPeriodChange, rows, range, usage, loading, failed }: UsageTrendProps) {
    const [metric, setMetric] = useState<Metric>('requests')
    const fallback = !platform && metric === 'requests' && !loading && !rows.length && usage && usage.totalRequests > 0
    return (
        <Card className="flex min-w-0 flex-col">
            <CardHeader className="trend-header flex-row flex-wrap items-center justify-between gap-2 space-y-0">
                <TrendSwitch value={metric} onChange={setMetric} />
                <SegmentedControl size="sm" ariaLabel="趋势时段" value={period}
                    options={platform ? platformPeriods : personalPeriods} onChange={onPeriodChange} />
            </CardHeader>
            {loading ? (
                <div className="mx-5 mb-5 h-48 animate-pulse rounded-xl bg-surface-2" />
            ) : fallback ? (
                <div className="flex flex-1 flex-col justify-center gap-4 px-5 pb-5 text-xs text-tx-2">
                    <p>{failed ? '趋势加载失败' : '此时段暂无趋势样本'}，以下为累计请求统计。</p>
                    {[
                        { label: '成功请求', value: usage.successCount, tone: 'bg-acc' },
                        { label: '异常请求', value: usage.errorCount, tone: 'bg-warn' },
                    ].map(({ label, value, tone }) => (
                        <div key={label}>
                            <div className="mb-2 flex justify-between">
                                {label}<span className="font-medium tabular-nums text-tx">{count(value)} 次</span>
                            </div>
                            <div className="h-2 overflow-hidden rounded-full bg-surface-2">
                                <div className={'h-full rounded-full ' + tone} style={{ width: value / usage.totalRequests * 100 + '%' }} />
                            </div>
                        </div>
                    ))}
                    <Link className="self-start text-acc hover:underline" to="/usage-logs">查看使用记录</Link>
                </div>
            ) : (
                <UsageSeries rows={rows} source={platform ? 'platform' : 'personal'} period={period} metric={metric} failed={failed} />
            )}
            {range && (
                <div className="mx-5 flex flex-wrap items-center justify-between gap-2 border-t border-line py-3 text-xs text-tx-2">
                    <span>已入库 · {format(range.from, 'MM-dd HH:mm')} 至 {format(range.to, 'MM-dd HH:mm')}</span>
                    <Link className="inline-flex items-center gap-1 text-acc hover:underline"
                        to={'/admin/audit-logs?' + new URLSearchParams({ from: range.from, to: range.to })}>
                        查看时段明细 <ArrowRight className="size-3.5" />
                    </Link>
                </div>
            )}
        </Card>
    )
}

type SeriesProps = Pick<UsageTrendProps, 'period' | 'rows' | 'failed'> & {
    metric: Metric | 'cost'
    source: 'platform' | 'personal' | 'monitoring' | 'channel'
    totals?: Omit<TrendPoint, 'label'>
}

export function UsageSeries({ rows, totals, source, period, metric, failed }: SeriesProps) {
    const fillId = useId()
    const isCache = metric === 'cache'
    const isCost = metric === 'cost'
    const name = isCost ? '用户费用' : isCache ? '缓存命中率' : metric === 'tokens' ? 'Token 用量' : '请求量'
    const points = rows.map(row => {
        const tokens = row.contextTokens != null && row.outputTokens != null ? row.contextTokens + row.outputTokens : undefined
        return { label: row.label, value: isCost ? row.cost : isCache ? cacheRate(row) : metric === 'tokens' ? tokens : row.requests }
    })
    const samples = points.filter(point => point.value != null).length
    const empty = (source === 'platform' || source === 'channel') && !rows.some(row => row.requests)
    if (!samples || empty) return (
        <EmptyState className="flex-1 py-6" icon={<ChartSpline className="size-5" />}
            title={failed ? '趋势加载失败，请刷新重试' : empty ? '此时段暂无调用记录' : '此时段暂无' + name + '样本'}
            description={isCache && !empty && !failed ? '仅统计上游明确报告缓存读取量且总输入有效的请求。' : undefined} />
    )
    const sum = (key: keyof Omit<TrendPoint, 'label'>) => {
        if (totals?.[key] != null) return totals[key]
        const values = rows.map(row => row[key]).filter(n => n != null)
        return values.length ? values.reduce((a, b) => a + b, 0) : undefined
    }
    const input = sum('contextTokens')
    const output = sum('outputTokens')
    const read = sum('cacheReadTokens')
    const eligible = sum('cacheInputTokens')
    const total = isCost ? billedUSD.format(sum('cost') ?? 0) : isCache ? percent(cacheRate({ cacheReadTokens: read, cacheInputTokens: eligible }))
        : count(metric === 'requests' ? sum('requests') : (input ?? 0) + (output ?? 0))
    const note = isCost ? '已记录的用户费用' : isCache ? '读取 ' + count(read) + ' / 有效输入 ' + count(eligible) + ' · 写入 ' + count(sum('cacheWriteTokens'))
        : metric === 'tokens' ? '总输入 ' + count(input) + ' · 输出 ' + count(output)
        : source === 'personal' ? '次请求 · 按有调用的日期统计' : '次请求'
    return (
        <>
            <div className="mb-3 flex flex-wrap items-baseline gap-x-2 px-5 text-xs text-tx-2">
                <span className="text-[20px] font-semibold tabular-nums text-tx">{total}</span>
                <span>{note}</span>
                {source === 'monitoring' && <span>按监控采样估算</span>}
                {failed && <span className="text-warn">刷新失败，显示上次结果</span>}
            </div>
            <div className="min-h-40 min-w-0 flex-1 overflow-hidden px-3 pb-3">
                <ResponsiveContainer width="100%" height="100%" minHeight={150}>
                    <AreaChart data={points} margin={{ top: 8, right: 12, bottom: 0, left: 0 }}>
                        <defs>
                            <linearGradient id={fillId} x1="0" y1="0" x2="0" y2="1">
                                <stop offset="0%" stopColor="rgb(var(--acc))" stopOpacity={0.22} />
                                <stop offset="100%" stopColor="rgb(var(--acc))" stopOpacity={0.015} />
                            </linearGradient>
                        </defs>
                        <CartesianGrid vertical={false} stroke="var(--line)" strokeDasharray="4 4" />
                        <XAxis dataKey="label" fontSize={11} tickMargin={9} minTickGap={22}
                            tickLine={false} axisLine={false} stroke="rgb(var(--tx3))"
                            tickFormatter={label => source !== 'personal' && source !== 'channel' && period !== '7d' ? label.slice(-5) : label} />
                        <YAxis fontSize={11} width={46} tickLine={false} axisLine={false} allowDecimals={isCost}
                            domain={isCache ? [0, 100] : [0, 'auto']} stroke="rgb(var(--tx3))"
                            tickFormatter={n => isCache ? n + '%' : n.toLocaleString('zh-CN', { notation: 'compact' })} />
                        <Tooltip cursor={{ stroke: 'rgb(var(--acc))', strokeDasharray: '4 4' }}
                            contentStyle={{ background: 'rgb(var(--card))', borderRadius: 12, border: '1px solid var(--line)', fontSize: 12 }}
                            formatter={v => isCost ? billedUSD.format(Number(v)) : isCache ? percent(Number(v)) : count(Number(v)) + (metric === 'tokens' ? ' Token' : ' 次')} />
                        <Area type="monotone" name={name} dataKey="value" stroke="rgb(var(--acc))"
                            fill={`url(#${fillId})`} strokeWidth={2.5} isAnimationActive={false}
                            dot={samples < 12 || isCache ? { r: 2.5, fill: 'rgb(var(--card))' } : false} />
                    </AreaChart>
                </ResponsiveContainer>
            </div>
        </>
    )
}
