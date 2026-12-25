import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { Activity, ArrowRight, CheckCircle2, HardDrive, Layers, Zap } from 'lucide-react'
import { format } from 'date-fns'
import { CartesianGrid, Bar, BarChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'

import type { LiveMetrics, RuntimeSummary } from '@/api/monitoring'
import { TrendSwitch, UsageSeries, type Metric } from '@/components/UsageTrend'
import { sampledCacheRate, sampledTokens } from '@/lib/cacheUsage'
import { Alert } from '@/components/ui/alert'
import { Card } from '@/components/ui/card'
import { count, date, percent, requestTotals } from '@/lib/monitoring'

const results = [
    { key: 'completed', label: '成功', color: 'rgb(var(--acc))' },
    { key: 'failed', label: '失败', color: 'rgb(var(--err))' },
    { key: 'other', label: '其他结果', color: 'rgb(var(--warn))' },
] as const

export function RuntimeOverview({ summary, live, period }: { summary?: RuntimeSummary; live?: LiveMetrics; period: string }) {
    const navigate = useNavigate()
    const [metric, setMetric] = useState<Metric>('requests')
    const rate = sampledCacheRate(summary?.totals)
    const sum = requestTotals(summary?.totals)
    const tpm = live?.input != null && live.output != null ? live.input + live.output : undefined
    const cards = [
        { title: '每分钟请求数', icon: Activity, value: count(live?.rpm ?? undefined), note: '近 60 秒进入调度的请求' },
        { title: '每分钟词元数', icon: Zap, value: count(tpm), note: '输入 ' + count(live?.input ?? undefined) + ' · 输出 ' + count(live?.output ?? undefined) },
        { title: '当前并发', icon: Layers, value: count(live?.inFlight ?? undefined), note: '各渠道在途请求之和' },
        { title: '最终成功率', icon: CheckCircle2, value: percent(sum.rate), note: '所选时段 · 失败 ' + count(sum.failed) + ' 次' },
        { title: '缓存命中率', icon: HardDrive, value: percent(rate), note: rate == null ? '暂无有效缓存样本' : '所选时段 · 读取 ' + count(summary?.totals?.cache_read) },
    ]
    const rows = summary?.trend?.map(({ at, stats }) => ({ at, ...requestTotals(stats) }))
    const minutes = (summary?.stepSeconds ?? 0) / 60
    const traces = '/admin/monitoring?view=traces&period=' + period
    return (
        <>
            <div className="dashboard-metrics grid grid-cols-2 gap-3">
                {cards.map(({ title, icon: Icon, value, note }) => (
                    <Card key={title} className="min-w-0 p-3.5 sm:p-4">
                        <div className="flex items-center justify-between text-[13px] text-tx-2">
                            {title}<span className="rounded-[9px] bg-acc-soft p-1.5 text-acc"><Icon className="h-4 w-4" /></span>
                        </div>
                        <div className="my-1 break-all text-[25px] font-bold tabular-nums">{value}</div>
                        <div className="text-xs text-tx-2">{note}</div>
                    </Card>
                ))}
            </div>
            {live && (live.rpm == null || live.inFlight == null) && <Alert variant="warn">调度存储暂不可用，部分实时数据缺失。</Alert>}
            {summary && (!summary.totals || !summary.trend) && <Alert variant="warn">Prometheus 暂时无法提供完整的时段数据。</Alert>}
            <Card className="space-y-4 p-4 sm:p-5">
                <TrendSwitch value={metric} onChange={setMetric} />
                {metric !== 'requests' ? (
                    <div className="-mx-3 flex h-72 flex-col">
                        <UsageSeries metric={metric} period={period} source="monitoring" failed={!summary}
                            rows={summary?.trend?.map(({ at, stats }) => ({ label: format(at, 'MM-dd HH:mm'), ...sampledTokens(stats) })) ?? []}
                            totals={sampledTokens(summary?.totals)} />
                    </div>
                ) : <>
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <div>
                            <h2 className="text-[15px] font-semibold">在线请求量趋势</h2>
                            <p className="mt-1 text-xs text-tx-2">共 {count(sum.total)} 次{minutes > 0 && ' · 每 ' + (minutes >= 60 ? minutes / 60 + ' 小时' : minutes + ' 分钟') + ' 一组'} · 点击柱形查看该时段的链路</p>
                        </div>
                        <div className="flex flex-wrap gap-3 text-xs text-tx-2">
                            {results.map(r => (
                                <span key={r.key} className="inline-flex items-center gap-1">
                                    <i className="h-2 w-2 rounded-sm" style={{ background: r.color }} />{r.label} {count(sum[r.key])}
                                </span>
                            ))}
                        </div>
                    </div>
                    {rows?.some(r => r.total != null) ? (
                        <div className="h-60">
                            <ResponsiveContainer width="100%" height="100%">
                                <BarChart data={rows} margin={{ left: -18, right: 6, top: 6 }}>
                                    <CartesianGrid vertical={false} stroke="var(--line)" />
                                    <XAxis dataKey="at" fontSize={11} tickLine={false} axisLine={false} stroke="rgb(var(--tx3))"
                                        minTickGap={24} tickFormatter={v => format(v, period === '7d' ? 'MM-dd HH:mm' : 'HH:mm')} />
                                    <YAxis fontSize={11} tickLine={false} axisLine={false} allowDecimals={false} stroke="rgb(var(--tx3))" />
                                    <Tooltip cursor={{ fill: 'var(--accs)' }} labelFormatter={v => '截至 ' + date(v)}
                                        contentStyle={{ background: 'rgb(var(--card))', borderRadius: 12, border: '1px solid var(--line)', fontSize: 12 }}
                                        formatter={v => count(Number(v)) + ' 次'} />
                                    {results.map(r => <Bar key={r.key} dataKey={r.key} name={r.label} stackId="requests" cursor="pointer" maxBarSize={32}
                                        fill={r.color} isAnimationActive={false} onClick={(_, index) => navigate(traces + '&bucketEnd=' + rows[index].at / 1000)} />)}
                                </BarChart>
                            </ResponsiveContainer>
                        </div>
                    ) : <p className="py-14 text-center text-sm text-tx-2">暂无趋势样本</p>}
                </>}
                <div className="grid grid-cols-2 gap-2 border-t border-line pt-4 sm:grid-cols-4">
                    {['failed', 'cancelled', 'rejected', 'incomplete'].map((key, i) => (
                        <div className="rounded-xl bg-surface-2 p-3 text-xs text-tx-2" key={key}>
                            {['失败', '已取消', '已拒绝', '未完成'][i]}
                            <div className="mt-1 font-semibold text-tx">{count(sum.total == null ? undefined : summary?.totals?.[key] ?? 0)} 次</div>
                        </div>
                    ))}
                </div>
                <div className="flex flex-wrap gap-x-5 gap-y-2 text-[13px] text-acc">
                    {[[traces + '&filter=failed', '查看失败链路'], [traces + '&filter=retry', '查看多次尝试'], ['?view=alerts&period=' + period, '查看告警中心']].map(([to, label]) => (
                        <Link className="inline-flex items-center gap-1 hover:underline" key={to} to={to}>{label}<ArrowRight className="h-3.5 w-3.5" /></Link>
                    ))}
                </div>
            </Card>
            <p className="text-xs leading-relaxed text-tx-2">
                实时数据每 10 秒刷新{live && '，最近更新于 ' + date(live.asOf)}。词元仅统计上游报告的用量。请求量按在线生成结束时间估算，重试不重复计数。
                缓存命中率按有效输入 Token 加权，未上报缓存的请求不参与计算。成功率仅计入成功与失败。其他结果包含取消、拒绝、未完成和已受理。横线表示没有有效样本。
            </p>
        </>
    )
}
