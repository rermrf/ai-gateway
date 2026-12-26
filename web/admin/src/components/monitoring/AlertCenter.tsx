import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Bell, CheckCircle2, Clock, ListChecks } from 'lucide-react'

import type { AlertRecord, AlertReport, AlertRule } from '@/api/monitoring'
import { MetricsNotice } from '@/components/monitoring/MetricsNotice'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { count, date } from '@/lib/monitoring'
import { cn } from '@/lib/utils'

const names: Record<string, string> = {
    AIGatewayMetricsScrapeDown: '指标抓取中断',
    AIGatewayBillingEnqueueFailed: '计费任务保存失败',
    AIGatewayBillingManualRequired: '计费待人工处理',
    AIGatewayBillingBacklogOld: '计费任务积压',
    AIGatewayResponsePollingOverdue: '后台响应轮询逾期',
    AIGatewayBillingSpoolOld: '本地计费文件积压',
    AIGatewaySnapshotUnavailable: '积压快照不可用',
    AIGatewayJobStalled: '定时任务停滞',
    AIGatewayGenerationFailureRateHigh: '在线生成失败率过高',
    AIGatewayUpstream429RateHigh: '上游限流频繁',
    AIGatewayDependencyFailureRateHigh: '依赖服务故障率过高',
    AIGatewayMySQLPoolPressure: '数据库连接池压力过高',
    AIGatewayTraceExportFailed: '追踪导出失败',
    AIGatewayLogExportFailed: '日志导出失败',
    AIGatewayChannelSwitchRateHigh: '渠道切换频繁',
}

const states = {
    pending: ['等待触发', 'warn'], firing: ['触发中', 'err'], resolved: ['已恢复', 'ok'], inactive: ['未触发', 'neutral'],
} as const

function targetName(target: AlertRecord['target']) {
    return [target.channel && (target.channel === 'other' ? '其他渠道' : '渠道 #' + target.channel), target.provider,
        target.task, target.source, target.system, target.instance].filter(Boolean).join(' · ') || '整个网关'
}

function RuleInfo({ rule }: { rule: AlertRule }) {
    return (
        <div className="min-w-52 max-w-md whitespace-normal">
            <div className="flex items-center gap-2 font-semibold" title={rule.name}>
                <Badge variant={rule.severity === 'critical' ? 'err' : 'warn'}>{rule.severity === 'critical' ? '严重' : '警告'}</Badge>
                {names[rule.name] ?? rule.name}
            </div>
            <p className="mt-1 text-xs leading-relaxed text-tx-2">{rule.summary}</p>
        </div>
    )
}

function interval(seconds: number) {
    if (!seconds) return '立即'
    return seconds % 60 ? seconds + ' 秒' : seconds / 60 + ' 分钟'
}

function RuleList({ rules }: { rules: AlertRule[] }) {
    return (
        <Table className="whitespace-nowrap">
            <TableHeader><TableRow>
                {['告警规则', '当前状态', '持续时间要求', '规则评估', '上次评估'].map(h => <TableHead key={h}>{h}</TableHead>)}
            </TableRow></TableHeader>
            <TableBody>
                {rules.map(r => (
                    <TableRow key={r.name}>
                        <TableCell><RuleInfo rule={r} /></TableCell>
                        <TableCell><Badge variant={states[r.state][1]}>{states[r.state][0]}</Badge></TableCell>
                        <TableCell>{interval(r.holdSeconds)}</TableCell>
                        <TableCell>{r.health === 'ok' ? '正常' : <Badge variant="warn">待检查</Badge>}</TableCell>
                        <TableCell>{date(r.lastEvaluation)}</TableCell>
                    </TableRow>
                ))}
            </TableBody>
        </Table>
    )
}

export function AlertCenter({ data, period }: { data: AlertReport; period: string }) {
    const [tab, setTab] = useState('active')
    const [search, setSearch] = useState('')
    if (!data.active || !data.rules) return <MetricsNotice issue={data.metricsIssue} />
    if (!data.rules.length) return <Alert variant="warn">未找到网关告警规则，请检查 Prometheus 的规则文件。</Alert>
    const active = data.active.filter(a => a.state === 'firing')
    const pending = data.active.filter(a => a.state === 'pending')
    const tabs = [
        { id: 'active', label: '触发中', value: active.length, icon: Bell, tone: active.length ? 'text-err' : 'text-tx' },
        { id: 'pending', label: '等待触发', value: pending.length, icon: Clock, tone: pending.length ? 'text-warn' : 'text-tx' },
        { id: 'resolved', label: '时段内已恢复', value: data.resolved?.length, icon: CheckCircle2, tone: 'text-ok' },
        { id: 'rules', label: '告警规则', value: data.rules.length, icon: ListChecks, tone: 'text-acc' },
    ]
    const rules = new Map(data.rules.map(r => [r.name, r]))
    const matches = (rule: AlertRule, text = '') => [names[rule.name], rule.name, rule.summary, text].join(' ').toLowerCase().includes(search.trim().toLowerCase())
    const selected = (tab === 'active' ? active : tab === 'pending' ? pending : data.resolved ?? [])
        .filter(r => matches(rules.get(r.name)!, targetName(r.target)))
    const selectedRules = data.rules.filter(r => matches(r))
    const healthy = data.rules.filter(r => r.health === 'ok').length
    return (
        <>
            <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
                {tabs.map(t => (
                    <button key={t.id} aria-pressed={tab === t.id} onClick={() => { setTab(t.id); setSearch('') }}
                        className={cn('rounded-[18px] bg-surface p-4 text-left shadow-card transition hover:bg-surface-2', tab === t.id && 'ring-2 ring-acc')}>
                        <span className="flex items-center justify-between text-[13px] text-tx-2">{t.label}<t.icon className={'h-4 w-4 ' + t.tone} /></span>
                        <span className={'mt-1 block text-2xl font-bold tabular-nums ' + t.tone}>{count(t.value)}</span>
                    </button>
                ))}
            </div>
            {healthy !== data.rules.length && <Alert variant="warn">{data.rules.length - healthy} 条规则评估异常，请在「告警规则」中检查。</Alert>}
            {!data.resolved && <Alert variant="warn">历史触发样本暂不可用，仍可查看当前状态和规则。</Alert>}
            <Card className="overflow-hidden">
                <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line p-4">
                    <div className="text-[13px] text-tx-2">规则评估正常 {healthy} / {data.rules.length} · {date(data.asOf)} 更新</div>
                    <SearchInput compact placeholder="搜索规则、渠道或实例" wrapperClassName="sm:w-60"
                        value={search} onChange={e => setSearch(e.target.value)} onClear={() => setSearch('')} />
                </div>
                {tab === 'resolved' && !data.resolved ? <EmptyState icon={<Clock />} title="恢复记录暂不可用" /> :
                    !(tab === 'rules' ? selectedRules : selected).length ? (
                        <EmptyState icon={search ? <Bell /> : <CheckCircle2 />} title={search ? '没有匹配的记录' :
                            tab === 'active' ? '当前没有正在触发的告警' : tab === 'pending' ? '当前没有等待触发的告警' : '所选时段内没有恢复记录'} />
                    ) : tab === 'rules' ? <RuleList rules={selectedRules} /> : (
                        <Table className="whitespace-nowrap">
                            <TableHeader><TableRow>
                                {['告警', '影响范围', '状态', tab === 'resolved' ? '首次观测' : '条件开始满足', tab === 'resolved' ? '约恢复于' : '持续时间要求']
                                    .map(h => <TableHead key={h}>{h}</TableHead>)}
                            </TableRow></TableHeader>
                            <TableBody>
                                {selected.map((r, i) => {
                                    const target = targetName(r.target)
                                    const rule = rules.get(r.name)!
                                    return (
                                        <TableRow key={i}>
                                            <TableCell><RuleInfo rule={rule} /></TableCell>
                                            <TableCell>{r.target.channel && /^\d+$/.test(r.target.channel)
                                                ? <Link className="text-acc hover:underline" to={'?view=quality&period=' + period + '&channel=' + r.target.channel}>{target}</Link>
                                                : target}</TableCell>
                                            <TableCell><Badge dot variant={states[r.state][1]}>{states[r.state][0]}</Badge></TableCell>
                                            <TableCell>{r.clipped && '≤ '}{date(r.since)}</TableCell>
                                            <TableCell>{r.until ? date(r.until) : interval(rule.holdSeconds)}</TableCell>
                                        </TableRow>
                                    )
                                })}
                            </TableBody>
                        </Table>
                    )}
                <p className="border-t border-line px-4 py-3 text-xs leading-relaxed text-tx-2">
                    当前状态来自 Prometheus。时间范围仅作用于恢复记录，按 {interval(data.stepSeconds)} 分组估算，短暂恢复可能合并。规则移除或评估异常时不推断恢复。
                </p>
            </Card>
        </>
    )
}
