import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { Activity, ArrowRightLeft, CheckCircle2, ChevronRight, RefreshCw, Server, Timer } from 'lucide-react'

import { oauthProvidersApi } from '@/api'
import { periods, useMonitoring } from '@/api/monitoring'
import type { AlertReport, Channel, LiveMetrics, ModelPerformance, Overview, RuntimeSummary, Stats, TraceList } from '@/api/monitoring'
import { MetricsNotice } from '@/components/monitoring/MetricsNotice'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { MetricGrid } from '@/components/ui/metric-grid'
import { Card } from '@/components/ui/card'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { SearchInput, Select } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { AlertCenter } from '@/components/monitoring/AlertCenter'
import { RuntimeOverview } from '@/components/monitoring/RuntimeOverview'
import { TraceExplorer } from '@/components/monitoring/TraceExplorer'
import { ChannelDetails } from '@/components/monitoring/ChannelDetails'
import { count, date, deliveredRate, duration, errors, firstRate, outputSpeed, percent, quotaStates, ratio, sampleLabel, states } from '@/lib/monitoring'
import { cacheRate, sampledCacheRate } from '@/lib/cacheUsage'
import { monitoringViews as views } from '@/lib/navigation'
import type { AccountQuota } from '@/types'

function Summary({ data }: { data: Overview }) {
    const rows = data.channels
    const ready = rows.filter(c => c.state === 'ready' || c.state === 'warning').length
    const totals: Stats = {}
    for (const { stats } of rows) {
        if (!stats) continue
        for (const key of ['initial', 'first_success', 'finished', 'delivered', 'failed', 'switched', 'recovered']) {
            const value = stats[key]
            if (value != null) totals[key] = (totals[key] ?? 0) + value
        }
    }
    const unknown = rows.some(c => c.state === 'unknown')
    const cards = [
        { title: '当前可用渠道', icon: Server, tone: 'text-acc bg-acc-soft', value: unknown ? '—' : ready + ' / ' + rows.length,
            note: unknown ? '部分渠道状态未知' : '含额度预警渠道' },
        { title: '首试成功率', icon: Timer, tone: 'text-acc bg-acc-soft', value: percent(firstRate(totals)),
            note: '首试 ' + count(totals.initial) + ' 次' },
        { title: '最终成功率', icon: CheckCircle2, tone: 'text-ok bg-ok-soft', value: percent(deliveredRate(totals)),
            note: '最终失败 ' + count(totals.failed) + ' 次' },
        { title: '渠道切换率', icon: ArrowRightLeft, tone: 'text-warn bg-warn-soft', value: percent(ratio(totals.switched, totals.finished)),
            note: '切换后成功 ' + count(totals.recovered) + ' 次' },
    ]
    return <MetricGrid label="渠道质量概览" items={cards} />
}

function Capacity({ current, limit }: { current: number; limit: number }) {
    const used = ratio(current, limit)
    return (
        <div className="min-w-20">
            {current} / {limit || '不限'}
            {used != null && (
                <div className="mt-1 h-1 w-full overflow-hidden rounded-full bg-surface-3">
                    <div className={used >= 100 ? 'h-full bg-warn' : 'h-full bg-acc'} style={{ width: Math.min(used, 100) + '%' }} />
                </div>
            )}
        </div>
    )
}

const headings: Record<string, string[]> = {
    quality: ['首试次数', '首试成功率', '最终成功率', '平均首字', '生成速度', '限流', '切换', '并发', '缓存命中率'],
    errors: ['尝试次数', ...Object.values(errors), '取消', '未完成'],
    load: ['渠道并发', '共享并发', '粘性会话', '冷却截止', '重试次数', '承接切换'],
    accounts: ['额度状态', '5 小时已用', '7 天已用', '凭据到期', '最近刷新', '下次重试', '凭据管理'],
}

function Cells({ row, view, account }: { row: Channel; view: string; account?: AccountQuota }) {
    const { stats, load } = row
    if (view === 'load') return (
        <>
            <TableCell data-label={headings.load[0]}>{load ? <Capacity current={load.inFlight} limit={load.limit} /> : '—'}</TableCell>
            <TableCell data-label={headings.load[1]}>{load?.sharedLimit ? <Capacity current={load.sharedInFlight} limit={load.sharedLimit} /> : '—'}</TableCell>
            <TableCell data-label={headings.load[2]}>{count(load?.sessions)}</TableCell>
            <TableCell data-label={headings.load[3]}>{date(row.cooldownUntil)}</TableCell>
            <TableCell data-label={headings.load[4]}>{count(stats?.retry)}</TableCell>
            <TableCell data-label={headings.load[5]}>{count(stats?.failover)}</TableCell>
        </>
    )
    if (view === 'accounts') return (
        <>
            <TableCell data-label={headings.accounts[0]}>{account ? quotaStates[account.state] : load?.quota ? quotaStates[load.quota] : '—'}</TableCell>
            <TableCell data-label={headings.accounts[1]}>{percent(account?.fiveHour?.usedPercent)}</TableCell>
            <TableCell data-label={headings.accounts[2]}>{percent(account?.sevenDay?.usedPercent)}</TableCell>
            <TableCell data-label={headings.accounts[3]}>{date(row.expiresAt)}</TableCell>
            <TableCell data-label={headings.accounts[4]}>{date(row.refreshedAt)}</TableCell>
            <TableCell data-label={headings.accounts[5]}>{date(row.retryAt)}</TableCell>
            <TableCell data-label={headings.accounts[6]}>
                <Link className="text-acc hover:underline" to={'/oauth-credentials?channel=' + row.id} onClick={e => e.stopPropagation()}>管理授权</Link>
            </TableCell>
        </>
    )
    if (view === 'errors') return (
        <>
            {['attempt', ...Object.keys(errors), 'cancelled', 'incomplete'].map((key, i) => (
                <TableCell data-label={headings.errors[i]} className={stats?.[key] && key in errors ? 'font-semibold text-err' : ''} key={key}>
                    {count(stats?.[key])}
                </TableCell>
            ))}
        </>
    )
    return (
        <>
            <TableCell data-label={headings.quality[0]}>{count(stats?.initial)}</TableCell>
            <TableCell data-label={headings.quality[1]} className="font-semibold">{percent(firstRate(stats))}</TableCell>
            <TableCell data-label={headings.quality[2]}>{percent(deliveredRate(stats))}</TableCell>
            <TableCell data-label={headings.quality[3]}>{duration(stats?.firstMs)}</TableCell>
            <TableCell data-label={headings.quality[4]} title="流式生成速度估算，不含首字等待">{outputSpeed(stats?.speed)}</TableCell>
            <TableCell data-label={headings.quality[5]} className={stats?.limited ? 'text-warn' : ''}>{count(stats?.limited)}</TableCell>
            <TableCell data-label={headings.quality[6]}>{count(stats?.switched)}</TableCell>
            <TableCell data-label={headings.quality[7]}>{load ? load.inFlight + ' / ' + (load.limit || '不限') : '—'}</TableCell>
            <TableCell data-label={headings.quality[8]}>{percent(sampledCacheRate(stats))}</TableCell>
        </>
    )
}

const orders: Record<string, (c: Channel) => number | undefined> = {
    '尝试次数最多': c => c.stats?.attempt,
    '首试成功率最低': c => {
        const rate = firstRate(c.stats)
        return rate == null ? undefined : -rate
    },
    '缓存命中率最高': c => sampledCacheRate(c.stats),
    '平均首字最慢': c => c.stats?.firstMs,
    '限流次数最多': c => c.stats?.limited,
    '切换次数最多': c => c.stats?.switched,
    '当前并发最高': c => c.load?.inFlight,
}

function Channels({ data, view, select, accounts }: {
    data: Overview
    view: string
    select: (id: number) => void
    accounts?: AccountQuota[]
}) {
    const byChannel = new Map<number, AccountQuota>()
    for (const account of accounts ?? []) {
        for (const id of account.channels) byChannel.set(id, account)
    }
    const [search, setSearch] = useState('')
    const [state, setState] = useState('')
    const [order, setOrder] = useState('尝试次数最多')
    const score = orders[order]
    const list = data.channels.filter(row =>
        (!state || row.state === state) && (view !== 'accounts' || row.oauth) &&
        [row.name, row.provider, '#' + row.id, states[row.state][0]].join(' ').toLowerCase().includes(search.trim().toLowerCase())
    ).sort((a, b) => (score(b) ?? -Infinity) - (score(a) ?? -Infinity) || a.id - b.id)
    return (
        <Card className="overflow-hidden">
            <div className="list-toolbar">
                <SearchInput compact wrapperClassName="sm:w-64" placeholder="搜索渠道、编号、状态" value={search}
                    onChange={e => setSearch(e.target.value)} onClear={() => setSearch('')} />
                <div className="flex min-w-0 flex-wrap items-center gap-2 text-xs text-tx-2">
                    <span role="status">{list.length} 个渠道</span>
                    <div className="w-32">
                        <Select compact aria-label="筛选渠道状态" value={state} onChange={e => setState(e.target.value)}>
                            <option value="">全部状态</option>
                            {Object.entries(states).map(([key, [label]]) => <option key={key} value={key}>{label}</option>)}
                        </Select>
                    </div>
                    <div className="w-40">
                        <Select compact aria-label="排序方式" value={order} onChange={e => setOrder(e.target.value)}>
                            {Object.keys(orders).map(name => <option value={name} key={name}>{name}</option>)}
                        </Select>
                    </div>
                </div>
            </div>
            {!list.length ? (
                <EmptyState icon={<Activity />} title={search || state ? '没有匹配的渠道' : view === 'accounts' ? '暂无订阅渠道' : '暂无渠道'}
                    action={(search || state) && <Button variant="light" onClick={() => { setSearch(''); setState('') }}>清除筛选</Button>} />
            ) : (
                <Table className="responsive-table metric-table whitespace-nowrap tabular-nums">
                    <TableHeader>
                        <TableRow>
                            {['渠道', '当前状态', ...headings[view], '详情'].map(label => <TableHead key={label}>{label}</TableHead>)}
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {list.map(row => {
                            const [label, tone] = states[row.state]
                            const hint = sampleLabel(row, data.metricsAvailable)
                            return (
                                <TableRow key={row.id} onClick={() => select(row.id)} className="cursor-pointer">
                                    <TableCell className="row-title">
                                        <button className="block max-w-[min(100%,12rem)] truncate font-semibold hover:text-acc" title={row.name}>{row.name}</button>
                                        <div className="mt-0.5 text-[11.5px] text-tx-3">#{row.id} · {hint || row.provider}</div>
                                    </TableCell>
                                    <TableCell className="row-status"><Badge dot variant={tone}>{label}</Badge></TableCell>
                                    <Cells row={row} view={view} account={byChannel.get(row.id)} />
                                    <TableCell className="row-detail"><ChevronRight className="h-4 w-4 text-tx-3" /></TableCell>
                                </TableRow>
                            )
                        })}
                    </TableBody>
                </Table>
            )}
            <div className="border-t border-line px-4 py-3 text-[12px] leading-relaxed text-tx-2">
                {view === 'quality' && '首试成功率只看第一次上游尝试。最终成功率按最先尝试的渠道归属，包含重试或切换后成功的请求，仅统计明确成功或失败的交付。切换率按已结束的请求计算。缓存命中率按最终渠道的有效输入 Token 加权。'}
                {view === 'errors' && '按每次上游尝试的结束原因统计。同一请求可能产生多次尝试，取消和未完成单独列出。'}
                {view === 'load' && '并发、会话和冷却时间为当前快照。重试和承接切换为所选时段内的上游尝试次数。'}
                {view === 'accounts' && '仅显示使用 OAuth 授权的渠道。点击渠道查看订阅额度和刷新记录，共用同一账号的渠道共享额度。'}
                {view !== 'accounts' && ' 时段次数按监控采样估算并取整，— 表示缺少样本或不适用。'}
            </div>
        </Card>
    )
}

const modelHeadings = ['模型', '请求数', '2xx 占比', '平均首字', '平均耗时', '输出词元', '发生切换的请求', '缓存命中率']

function Models({ rows }: { rows: ModelPerformance[] }) {
    const [search, setSearch] = useState('')
    const visible = rows.filter(row => row.model.toLowerCase().includes(search.trim().toLowerCase()))
    return (
        <Card className="overflow-hidden">
            <div className="list-toolbar">
                <SearchInput compact wrapperClassName="sm:w-64" value={search} onChange={e => setSearch(e.target.value)} onClear={() => setSearch('')} placeholder="搜索模型 ID…" />
                <span className="text-xs text-tx-2">{visible.length} / {rows.length} 个模型 · 按请求量取前 100，2xx 含流式中断</span>
            </div>
            {!visible.length ? <EmptyState icon={<Activity />} title={search ? '没有匹配的模型' : '所选时段暂无模型记录'} /> : (
                <Table className="responsive-table metric-table whitespace-nowrap tabular-nums">
                    <TableHeader><TableRow>
                        {modelHeadings.map(h => <TableHead key={h}>{h}</TableHead>)}
                    </TableRow></TableHeader>
                    <TableBody>
                        {visible.map(row => (
                            <TableRow key={row.model}>
                                <TableCell className="row-title font-semibold">
                                    <Link className="text-acc hover:underline" to={'/admin/audit-logs?' + new URLSearchParams({ model: row.model })} title="查看该模型的审计日志">{row.model}</Link>
                                </TableCell>
                                <TableCell data-label={modelHeadings[1]}>{count(row.requests)}</TableCell>
                                <TableCell data-label={modelHeadings[2]}>{percent(ratio(row.successful, row.requests))}</TableCell>
                                <TableCell data-label={modelHeadings[3]}>{duration(row.firstMs)}</TableCell>
                                <TableCell data-label={modelHeadings[4]}>{duration(row.latencyMs)}</TableCell>
                                <TableCell data-label={modelHeadings[5]}>{count(row.output)}</TableCell>
                                <TableCell data-label={modelHeadings[6]}>{count(row.switches)}</TableCell>
                                <TableCell data-label={modelHeadings[7]}>{percent(cacheRate(row))}</TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}
        </Card>
    )
}

export function Monitoring() {
    const [params, setParams] = useSearchParams()
    const period = periods.find(p => p.value === params.get('period'))?.value ?? '1h'
    const id = Number(params.get('channel'))
    const view = views.find(v => v.value === params.get('view'))?.value ?? (id > 0 ? 'quality' : 'summary')
    const isChannels = view in headings
    const overview = useMonitoring<Overview>('channels', period, isChannels)
    const models = useMonitoring<ModelPerformance[]>('models', period, view === 'models')
    const live = useMonitoring<LiveMetrics>('live', '1h', view === 'summary')
    const summary = useMonitoring<RuntimeSummary>('summary', period, view === 'summary')
    const alerts = useMonitoring<AlertReport>('alerts', period, view === 'alerts')
    const traceParams = new URLSearchParams()
    for (const key of ['executionId', 'filter', 'bucketEnd']) {
        const value = params.get(key)
        if (value) traceParams.set(key, value)
    }
    const traces = useMonitoring<TraceList>(traceParams.size ? 'traces?' + traceParams : 'traces', period, view === 'traces')
    const query = { models, alerts, summary, traces, quality: overview, load: overview, accounts: overview, errors: overview }[view]
    const changePeriod = (value: string) => {
        const next = new URLSearchParams({ period: value, view })
        if (view === 'traces') {
            for (const key of ['executionId', 'filter']) {
                const current = traceParams.get(key)
                if (current) next.set(key, current)
            }
        }
        setParams(next, { replace: true })
    }
    const data = isChannels ? overview.data : undefined
    const quotas = useQuery({
        queryKey: ['subscription-quotas'],
        queryFn: ({ signal }) => oauthProvidersApi.quotas(signal),
        enabled: view === 'accounts',
        refetchInterval: 30000,
        staleTime: 10000,
        retry: false,
    })
    const refresh = () => {
        query.refetch()
        if (view === 'accounts') quotas.refetch()
        if (view === 'summary') live.refetch()
    }
    const selected = data?.channels.find(c => c.id === id)
    const sampled = data?.channels.filter(c => c.stats?.attempt != null).length
    return (
        <div className="space-y-4">
            <PageHeader className="monitor-header" title="运行监控" description={
                <>{data ? '已采样 ' + sampled + ' / ' + data.channels.length + ' 个渠道 · ' : ''}
                    {query.dataUpdatedAt ? date(data?.asOf ?? query.dataUpdatedAt) + ' 更新 · ' : ''}
                    每 {period === '7d' && view !== 'alerts' ? '2 分钟' : '30 秒'}自动刷新</>
            } actions={
                <>
                    <SegmentedControl size="sm" className="flex-wrap" ariaLabel="统计时段" value={period} options={periods}
                        onChange={changePeriod} />
                    <Button variant="surface" className="max-sm:w-[34px] max-sm:p-0" aria-label="刷新" disabled={query.isFetching} onClick={refresh}>
                        <RefreshCw className={query.isFetching ? 'animate-spin' : ''} /><span className="hidden sm:inline">刷新</span>
                    </Button>
                </>
            } />
            <SegmentedControl size="sm" className="monitor-views" ariaLabel="监控视图" value={view} options={[...views]}
                onChange={value => setParams({ period, view: value }, { replace: true })} />
            {query.isLoading && view !== 'traces' && view !== 'summary' && <LoadingState />}
            {query.isError && <Alert variant="warn">{query.data ? '刷新失败，当前显示上次结果。' : '监控数据加载失败，请稍后刷新。'}</Alert>}
            {view === 'summary' && <>
                {live.isError && <Alert variant="warn">实时数据刷新失败。</Alert>}
                <RuntimeOverview live={live.data} summary={summary.data} period={period} />
            </>}
            {view === 'alerts' && alerts.data && <AlertCenter data={alerts.data} period={period} />}
            {view === 'traces' && <TraceExplorer key={period + traceParams.toString()} data={traces.data} period={period} loading={traces.isLoading} />}
            {view === 'models' && models.data && <Models rows={models.data} />}
            {data && (
                <>
                    {!!data.channels.length && !data.metricsAvailable && <MetricsNotice issue={data.metricsIssue} />}
                    {!!data.channels.length && !data.loadAvailable && <Alert variant="warn">无法获取调度快照，当前并发和可用状态可能缺失。</Alert>}
                    {view === 'quality' && <Summary data={data} />}
                    {view === 'accounts' && quotas.isError && <Alert variant="warn">暂时无法更新订阅额度。</Alert>}
                    {view === 'accounts' && quotas.data?.monitorOnly && <Alert>订阅额度仅用于监控，不影响当前调度。</Alert>}
                    <Channels key={view} data={data} view={view} accounts={view === 'accounts' ? quotas.data?.accounts : undefined} select={channel => setParams({ period, view, channel: String(channel) })} />
                    {id > 0 && !selected && <Alert variant="warn">找不到该渠道，请检查渠道是否已删除。</Alert>}
                    {selected && <ChannelDetails key={selected.id} channel={selected} channels={data.channels} period={period}
                        onClose={() => setParams({ period, view }, { replace: true })} />}
                </>
            )}
        </div>
    )
}
