import { useState } from 'react'
import { Link } from 'react-router-dom'
import { format } from 'date-fns'
import { CartesianGrid, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

import { periods, useMonitoring } from '@/api/monitoring'
import type { Channel, ChannelDetail, MonitoringEvent, Stats } from '@/api/monitoring'
import { MetricsNotice } from '@/components/monitoring/MetricsNotice'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { Dialog } from '@/components/ui/dialog'
import { LoadingState } from '@/components/ui/empty-state'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { sampledCacheRate } from '@/lib/cacheUsage'
import { count, date, deliveredRate, duration, errors, firstRate, percent, quotaStates, ratio, states, traceLink } from '@/lib/monitoring'

const series = {
    rates: { name: '成功率', keys: ['first', 'final'], labels: ['首试成功率', '最终成功率'], unit: '%' },
    cache: { name: '缓存命中率', keys: ['cacheRate'], labels: ['缓存命中率'], unit: '%' },
    attempts: { name: '尝试次数', keys: ['attempt', 'limited', 'switched'], labels: ['全部尝试', '限流', '切换请求'], unit: ' 次' },
    latency: { name: '首字延迟', keys: ['firstMs'], labels: ['平均首字延迟'], unit: ' 毫秒' },
    speed: { name: '生成速度', keys: ['speed'], labels: ['流式生成速度（估算）'], unit: ' t/s' },
    quota: { name: '额度用量', keys: ['quota5h', 'quota7d'], labels: ['5 小时已用', '7 天已用'], unit: '%' },
}

const colors = ['rgb(var(--acc))', 'rgb(var(--ok))', 'rgb(var(--warn))']

function Trend({ data, oauth, period }: { data: ChannelDetail; oauth: boolean; period: string }) {
    const [metric, setMetric] = useState<keyof typeof series>('rates')
    const { keys, labels, unit } = series[metric]
    const rows = data.trend?.map(({ at, stats }) => ({
        ...stats, at, cacheRate: sampledCacheRate(stats), first: firstRate(stats), final: deliveredRate(stats),
    }))
    const ranged = unit === '%'
    return (
        <div className="space-y-3">
            <SegmentedControl size="sm" className="flex-wrap" ariaLabel="趋势指标" value={metric} onChange={setMetric}
                options={(Object.keys(series) as (keyof typeof series)[]).filter(k => oauth || k !== 'quota')
                    .map(value => ({ value, label: series[value].name }))} />
            {!rows ? <MetricsNotice issue={data.metricsIssue} /> :
                !rows.some((row: Stats) => keys.some(k => row[k] != null)) ? (
                    <p className="py-8 text-center text-tx-2">所选时段暂无{series[metric].name}样本</p>
                ) : (
                    <>
                        <div className="flex flex-wrap justify-center gap-4 text-[12px] text-tx-2">
                            {labels.map((label, i) => (
                                <span key={label} className="inline-flex items-center gap-1.5">
                                    <i className="h-2 w-2 rounded-full" style={{ background: colors[i] }} />{label}
                                </span>
                            ))}
                        </div>
                        <div className="h-44">
                            <ResponsiveContainer width="100%" height="100%">
                                <LineChart data={rows} margin={{ top: 6, left: 0, right: 18, bottom: 0 }}>
                                    <CartesianGrid vertical={false} stroke="var(--line)" />
                                    <XAxis dataKey="at" axisLine={false} tickLine={false} minTickGap={28} fontSize={11}
                                        stroke="rgb(var(--tx3))" tickFormatter={v => format(v, period === '7d' ? 'MM-dd HH:mm' : 'HH:mm')} />
                                    <YAxis width={48} axisLine={false} tickLine={false} fontSize={11} stroke="rgb(var(--tx3))"
                                        domain={[0, ranged ? 100 : 'auto']} unit={ranged ? '%' : undefined} />
                                    <Tooltip labelFormatter={v => date(v)} contentStyle={{ background: 'rgb(var(--card))', border: '1px solid var(--line)', borderRadius: 12 }}
                                        formatter={v => Number(v).toLocaleString('zh-CN', { maximumFractionDigits: metric === 'attempts' ? 0 : 1 }) + unit} />
                                    {keys.map((key, i) => (
                                        <Line key={key} dataKey={key} name={labels[i]} stroke={colors[i]} strokeWidth={2}
                                            dot={{ r: 3, strokeDasharray: 'none', fill: colors[i] }} isAnimationActive={false} strokeDasharray={i === 1 ? '5 3' : undefined} />
                                    ))}
                                </LineChart>
                            </ResponsiveContainer>
                        </div>
                    </>
                )}
            <p className="text-xs text-tx-2">
                {metric === 'cache' && '按最终上游渠道统计缓存读取占有效输入的比例，无有效样本的时间段留空。'}
                {metric === 'latency' && '从发出本次上游请求到收到首段有效流式输出。'}
                {metric === 'speed' && '按流式请求的首末输出间隔汇总估算，不含首字等待。上游单独报告推理用量时，扣除推理 Token。'}
                {metric === 'rates' && '最终成功率包含重试和切换后成功的请求，缺少样本的时段留空。'}
                {metric === 'quota' && '展示该渠道采集到的有效额度快照，过期数据留空。'}
            </p>
        </div>
    )
}

const outcomes: Record<string, string> = {
    completed: '完成', accepted: '已受理', incomplete: '未完成', cancelled: '已取消', upstream_cancelled: '上游取消',
    http_error: '上游响应异常', provider_error: '上游调用失败', upstream_error: '上游异常', headers_timeout: '响应头超时',
    first_output_timeout: '首字超时', idle_timeout: '输出超时', timeout: '请求超时', transport_error: '连接异常',
    downstream_blocked: '下游阻塞', lease_lost: '租约丢失', early_eof: '提前断开', rejected: '拒绝',
    success: '刷新成功', failed: '刷新失败',
}

function AuditLink({ id }: { id?: string }) {
    if (!id) return <>—</>
    return (
        <Link to={'/admin/audit-logs?executionId=' + encodeURIComponent(id)} className="text-acc hover:underline" title={id}>
            审计 · {id.slice(0, 8)}
        </Link>
    )
}

function Events({ rows, channels, refresh = false }: { rows: MonitoringEvent[] | null; channels: Channel[]; refresh?: boolean }) {
    if (!rows) return <Alert variant="warn">Loki 日志暂不可用。</Alert>
    if (!rows.length) return <p className="text-tx-2">所选时段暂无日志。</p>
    const channelName = (id: number) => channels.find(c => c.id === id)?.name ?? '#' + id
    const headings = refresh ? ['时间', '结果', '耗时'] : ['时间', '尝试与去向', '上游结果', '耗时', '关联记录']
    return (
        <Table className="whitespace-nowrap tabular-nums [&_td]:px-2 [&_th]:px-2">
            <TableHeader><TableRow>
                {headings.map(h => <TableHead key={h}>{h}</TableHead>)}
            </TableRow></TableHeader>
            <TableBody>
                {rows.map((row, index) => {
                    const changed = row.previousId && row.previousId !== row.channelId
                    return (
                        <TableRow key={index}>
                            <TableCell>{date(row.at)}</TableCell>
                            {!refresh && <TableCell>
                                {changed && row.previousId ? channelName(row.previousId) + ' → ' + channelName(row.channelId)
                                    : row.kind === 'retry' ? '同渠道重试' : row.kind === 'failover' ? '切换接入' : '首试'}
                            </TableCell>}
                            <TableCell>
                                <Badge variant={['success', 'completed'].includes(row.result) ? 'ok' : 'warn'}>
                                    {row.status} {row.status === 429 ? '上游限流' : outcomes[row.result] ?? '未知'}
                                </Badge>
                            </TableCell>
                            <TableCell>{duration(row.durationMs)}</TableCell>
                            {!refresh && <TableCell>
                                <AuditLink id={row.executionId} />
                                {(row.executionId || row.traceId) && <Link to={traceLink(row.executionId, row.traceId)} className="ml-3 text-acc hover:underline">查看链路</Link>}
                                {row.traceId && <details className="mt-1 text-xs text-tx-2"><summary className="cursor-pointer">追踪编号</summary>{row.traceId}</details>}
                            </TableCell>}
                        </TableRow>
                    )
                })}
            </TableBody>
        </Table>
    )
}

function Requests({ rows }: { rows: ChannelDetail['requests'] }) {
    if (!rows) return <Alert variant="warn">入库请求暂不可用。</Alert>
    if (!rows.length) return <p className="text-tx-2">所选时段暂无以该渠道结束的入库请求。</p>
    return (
        <Table className="whitespace-nowrap tabular-nums [&_td]:px-2 [&_th]:px-2">
            <TableHeader><TableRow>
                {['时间', '模型', '状态码', '耗时', '切换次数', '关联记录'].map(h => <TableHead key={h}>{h}</TableHead>)}
            </TableRow></TableHeader>
            <TableBody>
                {rows.map((row, i) => (
                    <TableRow key={i}>
                        <TableCell>{date(row.at)}</TableCell>
                        <TableCell>{row.model}</TableCell>
                        <TableCell>{row.status}</TableCell>
                        <TableCell>{duration(row.latencyMs)}</TableCell>
                        <TableCell>{row.failovers}</TableCell>
                        <TableCell>
                            <AuditLink id={row.executionId} />
                            {row.executionId && <Link to={traceLink(row.executionId)} className="ml-3 text-acc hover:underline">查看链路</Link>}
                        </TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    )
}

function Subscription({ data, channel }: { data: ChannelDetail; channel: Channel }) {
    const quota = data.quota
    return (
        <>
            <div className="flex justify-between gap-3">
                <h3 className="font-semibold">订阅额度 · {quota ? quotaStates[quota.state] : '暂无快照'}{data.monitorOnly && '（仅监控）'}</h3>
                <Link to={'/oauth-credentials?channel=' + channel.id} className="text-acc hover:underline">管理授权</Link>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
                {(['fiveHour', 'sevenDay'] as const).map((key, i) => {
                    const window = quota?.[key] ?? quota?.lastKnown?.[key]
                    return (
                        <Card variant="nested" className="p-3" key={i}>
                            {i === 0 ? '5 小时' : '7 天'}{!quota?.[key] && window ? '上次记录' : '已用'} {percent(window?.usedPercent)}
                            <div className="mt-1 text-xs text-tx-2">重置时间 {date(window?.resetAt)}</div>
                            {window && <div className="text-xs text-tx-2">采集时间 {date(window.observedAt)}</div>}
                        </Card>
                    )
                })}
            </div>
            <h3 className="font-semibold">授权刷新记录 · 最近 40 条</h3>
            {data.logsDisabled ? <Alert>未启用 Loki 日志。</Alert> : <Events rows={data.refreshes} channels={[channel]} refresh />}
        </>
    )
}

interface Props {
    channel: Channel
    channels: Channel[]
    period: string
    onClose: () => void
}

export function ChannelDetails({ channel, channels, period, onClose }: Props) {
    const { data, isLoading, isError } = useMonitoring<ChannelDetail>('channels/' + channel.id, period)
    const [section, setSection] = useState('attempts')
    const s = channel.stats
    const labels = [
        ['尝试成功率', percent(ratio(s?.success, s?.attempt))],
        ['首试成功率', percent(firstRate(s))],
        ['最终成功率', percent(deliveredRate(s))],
        ['切换后成功', count(s?.recovered) + ' / ' + count(s?.switched)],
    ]
    return (
        <Dialog open onClose={onClose} size="xl" className="max-w-[920px]" bodyClassName="space-y-4 pb-6 text-[13px]"
            title={<span className="break-all">{channel.name} · 渠道详情</span>}
            description={'#' + channel.id + ' · ' + states[channel.state][0] + ' · 近 ' + periods.find(p => p.value === period)?.label}>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                {labels.map(([key, value]) => (
                    <Card variant="nested" key={key} className="p-3">
                        <div className="text-xs text-tx-2">{key}</div>
                        <div className="mt-1 text-lg font-semibold tabular-nums">{value}</div>
                    </Card>
                ))}
            </div>
            {isLoading && <LoadingState />}
            {isError && <Alert variant="warn">渠道详情加载失败，请稍后重试。</Alert>}
            {data && (
                <>
                    <Trend data={data} period={period} oauth={channel.oauth} />
                    <div className="flex flex-wrap items-center gap-2">
                        <h3 className="font-semibold">错误分布</h3>
                        {Object.entries(errors).map(([key, title]) => (
                            <Badge key={key} variant={s?.[key] ? 'warn' : 'neutral'}>{title} {count(s?.[key])}</Badge>
                        ))}
                    </div>
                    <div className="border-t border-line pt-4">
                        <SegmentedControl className="flex-wrap" ariaLabel="渠道记录" value={section} onChange={setSection} options={[
                            { value: 'attempts', label: '上游尝试与切换' }, { value: 'requests', label: '入库请求' },
                            ...(channel.oauth ? [{ value: 'subscription', label: '额度与授权' }] : []),
                        ]} />
                    </div>
                    {section === 'attempts' && <>
                        <p className="text-xs text-tx-2">最近 40 条相关尝试，箭头表示渠道切换方向。未入库的请求可能查不到审计记录。</p>
                        {data.logsDisabled ? <Alert>未启用 Loki 日志，仍可查看入库请求。</Alert> : <Events rows={data.attempts} channels={channels} />}
                    </>}
                    {section === 'requests' && <>
                        <p className="text-xs text-tx-2">仅列出最终由本渠道处理的最近 20 条请求。</p>
                        <Requests rows={data.requests} />
                    </>}
                    {section === 'subscription' && channel.oauth && <Subscription data={data} channel={channel} />}
                </>
            )}
        </Dialog>
    )
}
