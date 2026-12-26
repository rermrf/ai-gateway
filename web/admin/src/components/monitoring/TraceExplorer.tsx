import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { ArrowUpRight, ChevronRight, GitBranch, RefreshCw } from 'lucide-react'

import { useMonitoring } from '@/api/monitoring'
import type { Generation, Stage, Timeline, TraceDetail, TraceList } from '@/api/monitoring'
import { Alert } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { date, duration } from '@/lib/monitoring'

const names: Record<string, string> = {
    'gateway.auth': '密钥鉴权', 'gateway.balance': '余额校验', 'gateway.route': '路由匹配',
    'gateway.pricing': '费率查询', 'gateway.admission': '调度与准入', 'gateway.convert': '协议转换',
    'gateway.upstream': '上游请求', 'gateway.sse.delivery': '流式交付', 'gateway.write': '响应写出',
    'gateway.generation': '生成与交付', 'billing.enqueue': '计费任务入库', 'billing.settle': '计费结算',
    'responses.settle': '后台响应结算',
}
const outcomes: Record<string, string> = {
    completed: '成功', accepted: '已受理', incomplete: '未完成', cancelled: '已取消', upstream_cancelled: '上游取消',
    http_error: '上游响应异常', provider_error: '上游调用失败', upstream_error: '上游异常', headers_timeout: '响应头超时',
    first_output_timeout: '首字超时', idle_timeout: '输出超时', timeout: '请求超时', transport_error: '连接异常',
    downstream_blocked: '下游阻塞', lease_lost: '租约丢失', early_eof: '提前断开', rejected: '已拒绝',
    success: '成功', failed: '失败', written: '已写出', write_error: '写出失败', response_storage: '响应保存失败', billing_persist: '计费保存失败',
    client_cancelled: '客户端取消', invalid_request: '请求无效', upstream_limited: '上游限流', upstream_auth: '上游鉴权失败',
    balance: '余额不足', client_limit: '客户端并发受限', capacity: '容量不足', scheduler: '调度不可用', quota: '额度耗尽',
    upstream_timeout: '上游超时', unavailable: '渠道不可用', internal: '内部异常', missing_terminal: '缺少终态',
}
const transports: Record<string, string> = { http: '普通请求', sse: '流式请求', websocket: '双向连接' }
const kind: Record<string, string> = { initial: '首试', retry: '重试', failover: '切换' }
const filters = [
    { value: '', label: '全部' }, { value: 'failed', label: '失败' },
    { value: 'retry', label: '多次尝试' }, { value: 'slow', label: '耗时 ≥ 5 秒' },
]
const isTrace = (id: string) => /^[0-9a-f]{32}$/.test(id)
const isExecution = (id: string) => /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(id)

function outcome(value?: string) {
    return value ? outcomes[value] ?? '未知' : '—'
}

function Result({ row }: { row: Generation }) {
    return (
        <Badge dot variant={row.result === 'completed' ? 'ok' : row.result === 'failed' ? 'err' : 'warn'}>
            {outcome(row.result)}
        </Badge>
    )
}

function timing(ms: number) {
    if (ms > 0 && ms < 0.01) return '< 0.01 毫秒'
    return ms < 10 ? Number(ms.toFixed(2)) + ' 毫秒' : duration(ms)
}

function stageLabel(s: Stage) {
    if (s.name !== 'gateway.upstream') return names[s.name]
    return [kind[s.kind ?? ''] || '上游请求', s.channel && '渠道 #' + s.channel, s.status].filter(Boolean).join(' · ')
}

const stageGrid = 'grid grid-cols-[minmax(0,1fr)_74px_60px] items-center gap-x-2 gap-y-1 py-2 sm:grid-cols-[160px_minmax(0,1fr)_96px_118px]'

function Waterfall({ row }: { row: Timeline }) {
    const width = Math.max(1, row.durationMs, ...row.stages.map(s => s.offsetMs + s.durationMs))
    const position = (ms: number) => (ms / width) * 100 + '%'
    return (
        <div className="space-y-4 pb-4 text-[13px]">
            <div className="flex flex-wrap items-center gap-2">
                <Result row={row} />
                {row.reason !== row.result && <span>{outcome(row.reason)}</span>}
                <span className="text-tx-2">{transports[row.transport]} · {date(row.at)}{row.model && ' · ' + row.model}</span>
                <Link className="inline-flex items-center gap-1 text-acc hover:underline sm:ml-auto" to={'/admin/audit-logs?executionId=' + row.executionId}>
                    查看审计日志 <ArrowUpRight className="h-4 w-4" />
                </Link>
            </div>
            <div className="grid grid-cols-3 gap-2">
                {[['请求耗时', duration(row.durationMs)], ['首字等待', duration(row.firstMs)], ['上游尝试', row.attempts + ' 次']].map(([key, value]) => (
                    <Card variant="nested" key={key} className="p-3">
                        <p className="text-xs text-tx-2">{key}</p>
                        <p className="mt-1 font-semibold tabular-nums sm:text-lg">{value}</p>
                    </Card>
                ))}
            </div>
            <div className="space-y-1 text-xs text-tx-2">
                <div className="break-all">执行 ID · {row.executionId}</div>
                <div className="break-all">追踪 ID · {row.traceId}</div>
            </div>
            <div className="min-w-0 text-xs tabular-nums sm:text-[13px]">
                <div className={stageGrid + ' text-xs text-tx-2'}>
                    <span>处理阶段</span>
                    <div className="hidden justify-between sm:flex"><span>0 毫秒</span><span>{timing(width)}</span></div>
                    <span className="text-right">耗时</span><span className="text-right">结果</span>
                </div>
                {row.stages.map((stage, i) => {
                    const upstream = stage.name === 'gateway.upstream'
                    const failed = stage.result && !['success', 'completed', 'written', 'accepted', 'cancelled', 'upstream_cancelled', 'incomplete'].includes(stage.result)
                    const color = failed ? 'bg-err' : upstream ? 'bg-ok' : stage.name.startsWith('billing.') ? 'bg-warn' : 'bg-acc'
                    return (
                        <div key={i} className={stageGrid + ' border-t border-line'}>
                            <div>
                                <div className="font-medium">{stageLabel(stage)}</div>
                                <div className="mt-0.5 text-[11px] text-tx-3">+{timing(stage.offsetMs)}
                                    {stage.headersMs != null && ' · 响应头 ' + timing(stage.headersMs)}</div>
                            </div>
                            <div className="relative col-span-3 row-start-2 h-3 rounded bg-surface-2 sm:col-span-1 sm:row-auto sm:h-4">
                                <div className={'absolute inset-y-0.5 min-w-0.5 rounded sm:inset-y-1 ' + color}
                                    style={{ left: 'min(' + position(stage.offsetMs) + ', 100% - 2px)', width: position(stage.durationMs) }} />
                                {row.firstMs != null && <span className="absolute -inset-y-1 border-l border-dashed border-tx-2 sm:-inset-y-4" style={{ left: position(row.firstMs) }} />}
                            </div>
                            <div className="text-right">{timing(stage.durationMs)}</div>
                            <div className={'text-right text-xs ' + (failed ? 'text-err' : 'text-tx-2')}>{stage.status === 429 ? '限流' : outcome(stage.result)}</div>
                        </div>
                    )
                })}
            </div>
            <p className="text-xs leading-relaxed text-tx-2">
                {row.firstMs != null && '竖虚线标记首次有效输出。'}各阶段可能并行，请勿将耗时相加。异步计费可能晚于响应结束，补偿任务或后台轮询可能在独立链路中。
            </p>
        </div>
    )
}

function TraceDialog({ id, execution, close }: { id: string; execution: string; close: () => void }) {
    const path = 'traces/' + id + (execution ? '?executionId=' + execution : '')
    const result = useMonitoring<TraceDetail>(path, '1h')
    return (
        <Dialog open onClose={close} size="xl" className="max-w-[920px]" title="请求链路详情"
            headerExtra={<Button size="iconSm" variant="plain" aria-label="刷新链路" onClick={() => result.refetch()}>
                <RefreshCw className={result.isFetching ? 'animate-spin' : ''} />
            </Button>}>
            {result.isLoading ? <LoadingState /> : result.data?.disabled ? <Alert>未启用 Tempo 链路追踪。</Alert> : !result.data?.available ?
                <Alert variant="warn">链路服务暂不可用，请检查 Tempo 查询地址。</Alert> :
                result.data.timeline ? <Waterfall row={result.data.timeline} /> :
                    <EmptyState icon={<GitBranch />} title="暂未找到这条请求链路" description="可能仍在写入、未采样或已超过保留期。可稍后刷新，或按执行 ID 查询审计日志。"
                        action={execution && <Link className="text-acc" to={'/admin/audit-logs?executionId=' + execution}>查看审计日志</Link>} />}
        </Dialog>
    )
}

export function TraceExplorer({ data, period, loading }: { data?: TraceList; period: string; loading: boolean }) {
    const [params, setParams] = useSearchParams()
    const execution = params.get('executionId') ?? ''
    const trace = params.get('traceId') ?? ''
    const bucket = Number(params.get('bucketEnd'))
    const filter = params.get('filter') ?? ''
    const [value, setValue] = useState(execution || trace)
    const [invalid, setInvalid] = useState(false)
    const base = { view: 'traces', period }
    const reset = () => {
        setValue('')
        setInvalid(false)
        setParams(base, { replace: true })
    }
    const open = (row: Generation) => {
        const next = new URLSearchParams(params)
        next.set('traceId', row.traceId)
        next.set('turn', row.executionId)
        setParams(next)
    }
    const close = () => {
        const next = new URLSearchParams(params)
        next.delete('traceId')
        next.delete('turn')
        setParams(next, { replace: true })
        if (!execution) setValue('')
    }
    const turn = params.get('turn') ?? execution
    return (
        <>
            <Card className="overflow-hidden">
                <div className="space-y-3 p-4">
                    <form className="flex flex-wrap gap-2" onSubmit={e => {
                        e.preventDefault()
                        const id = value.trim().toLowerCase()
                        if (!id) { reset(); return }
                        setInvalid(!isTrace(id) && !isExecution(id))
                        if (isTrace(id)) setParams({ ...base, traceId: id })
                        else if (isExecution(id)) setParams({ ...base, executionId: id })
                    }}>
                        <SearchInput wrapperClassName="min-w-44 flex-1" compact value={value} placeholder="输入执行 ID 或追踪 ID"
                            onClear={reset} onChange={e => { setInvalid(false); setValue(e.target.value) }} />
                        <Button type="submit">查询链路</Button>
                    </form>
                    {(invalid || (trace && !isTrace(trace))) && <Alert variant="warn">请输入完整的执行 ID 或 32 位十六进制追踪 ID。</Alert>}
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <SegmentedControl size="sm" className="flex-wrap" options={filters} value={filter} ariaLabel="链路筛选" onChange={v => {
                            setValue('')
                            setInvalid(false)
                            setParams({ ...base, filter: v, ...(bucket ? { bucketEnd: String(bucket) } : {}) }, { replace: true })
                        }} />
                        <span className="text-xs text-tx-2">最多展示 50 条已采样链路</span>
                    </div>
                    {bucket > 0 && Number.isFinite(new Date(bucket * 1000).getTime()) && <div className="text-xs text-tx-2">
                        正在查看截至 {date(bucket * 1000)} 的趋势时间段 <button onClick={reset} className="ml-2 text-acc">查看整个时段</button>
                    </div>}
                </div>
                {loading ? <LoadingState /> : data?.disabled ? <Alert>未启用 Tempo 链路追踪。</Alert> : !data?.available ? <Alert variant="warn">无法查询链路，请检查 Tempo 连接或缩短查询时段。</Alert> :
                    !data.rows?.length ? <EmptyState icon={<GitBranch />} title="没有匹配的链路" description="新请求进入搜索可能需要约 30 秒。可尝试直接输入追踪 ID。" /> : (
                        <Table className="responsive-table metric-table whitespace-nowrap tabular-nums">
                            <TableHeader><TableRow>
                                {['生成开始', '执行 ID', '请求类型', '模型', '上游尝试', '生成耗时', '结果', '详情'].map(h => <TableHead key={h}>{h}</TableHead>)}
                            </TableRow></TableHeader>
                            <TableBody>
                                {data.rows.map(row => (
                                    <TableRow key={row.executionId} className="cursor-pointer" onClick={() => open(row)}>
                                        <TableCell data-label="生成开始">{date(row.at)}</TableCell>
                                        <TableCell data-label="执行 ID"><button title={row.executionId} aria-label={'查看链路 ' + row.executionId} className="font-mono text-acc">{row.executionId.slice(0, 8)}</button></TableCell>
                                        <TableCell data-label="请求类型">{row.background ? '后台提交' : transports[row.transport] ?? '未知'}</TableCell>
                                        <TableCell className="row-title font-medium">{row.model ?? '—'}</TableCell>
                                        <TableCell data-label="上游尝试">{row.attempts}</TableCell>
                                        <TableCell data-label="生成耗时">{duration(row.durationMs)}</TableCell>
                                        <TableCell className="row-status"><Result row={row} /></TableCell>
                                        <TableCell className="row-detail"><ChevronRight className="h-4 w-4 text-tx-3" /></TableCell>
                                    </TableRow>
                                ))}
                            </TableBody>
                        </Table>
                    )}
                <p className="border-t border-line p-4 text-xs leading-relaxed text-tx-2">
                    点击请求查看处理时间线。模型未在采集清单中时显示横线。列表显示生成阶段的耗时，详情还包含入口鉴权等阶段。
                </p>
            </Card>
            {isTrace(trace) && (!turn || isExecution(turn)) && <TraceDialog id={trace} execution={turn} close={close} />}
        </>
    )
}
