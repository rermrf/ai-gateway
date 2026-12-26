import { useMemo, useRef, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { format } from 'date-fns'
import {
    AlertCircle,
    ChevronLeft,
    ChevronRight,
    Copy,
    FileText,
    RefreshCw,
    RotateCcw,
    Search,
    SlidersHorizontal,
    X,
} from 'lucide-react'
import { toast } from 'sonner'

import { adminUserApi } from '@/api'
import apiClient from '@/api/client'
import { CacheIndicator, LogSummary, TokenBreakdown } from '@/components/CacheUsage'
import { BillingFailures } from '@/components/BillingFailures'
import { useAuth } from '@/contexts/AuthContext'
import { MultiplierBadge } from '@/components/GroupPricing'
import { billedUSD, usd } from '@/lib/pricing'
import { logTokens } from '@/lib/cacheUsage'
import { count, endToEndHint, outputSpeed, traceLink } from '@/lib/monitoring'
import { protocolRoute } from '@/lib/protocol'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input, Select } from '@/components/ui/input'
import { Pagination } from '@/components/ui/pagination'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { ApiResponse, PaginatedResponse, UsageLog, UsageStats } from '@/types'

function duration(ms?: number) {
    if (ms == null) return '—'
    return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(2)} s`
}

function thinking(log: UsageLog) {
    const modes: Record<string, string> = {
        enabled: '开启',
        disabled: '关闭',
        adaptive: '自适应',
    }
    const mode = log.thinkingMode
    return [log.reasoningEffort, mode && (modes[mode] || mode)].filter(Boolean).join(' · ') || ''
}

function statusVariant(code: number): 'ok' | 'warn' | 'err' {
    if (code >= 200 && code < 300) return 'ok'
    if (code >= 400 && code < 500) return 'warn'
    return 'err'
}

function OutputMetrics({ log }: { log: UsageLog }) {
    const metrics = [
        ['端到端 TPS', outputSpeed(log.outputTokensPerSecond, true)],
        ['生成速度（估算）', outputSpeed(log.decodeTokensPerSecond, true)],
        ['推理 Token', count(log.reasoningTokens)],
    ]
    return (
        <section aria-label="输出速度" className="space-y-2 rounded-[14px] border border-line p-3.5">
            <dl className="grid grid-cols-3 items-end gap-2 text-xs text-tx-2">
                {metrics.map(([label, value]) => (
                    <div key={label}>
                        <dt>{label}</dt>
                        <dd className="mt-1 break-words font-mono text-[13px] font-semibold text-tx">{value}</dd>
                    </div>
                ))}
            </dl>
            <div className="space-y-1 text-xs leading-relaxed text-tx-2">
                <p>{endToEndHint}</p>
                {log.outputTokensReported == null && log.outputTokensPerSecond != null && <p>历史记录按已保存的输出量估算，无法还原生成速度。</p>}
                {log.outputTokensReported === false && log.outputTokens > 0 && <p>上游未报告最终输出量，不计算速度。</p>}
                {log.outputTokensReported && log.outputTokensPerSecond != null && log.decodeTokensPerSecond == null && <p>
                    {log.isStream ? '缺少有效的流式样本，无法估算生成速度。' : '非流式请求没有分段计时，无法估算生成速度。'}
                </p>}
                {log.decodeTokensPerSecond != null && <p>{log.reasoningTokens == null
                    ? '上游未区分推理用量，生成速度按总输出和首末输出间隔估算。'
                    : '生成速度按首末非推理输出间隔估算，已扣除推理 Token。'}</p>}
                {log.reasoningTokens != null && <p>推理 Token 已计入总输出，不重复计费。</p>}
            </div>
        </section>
    )
}

function LogRow({
    log,
    admin,
    userName,
    onInspect,
}: {
    log: UsageLog
    admin: boolean
    userName?: string
    onInspect: (log: UsageLog) => void
}) {
    const route = protocolRoute(log.clientProtocol, log.provider, true)
    const stream = log.isStream == null ? '' : log.isStream ? '流式' : '非流式'
    const thinkLabel = thinking(log)
    const tokens = logTokens(log)
    const sub = 'mt-0.5 text-[11.5px] text-tx-3'

    return (
        <TableRow onClick={() => onInspect(log)} className="group cursor-pointer">
            <TableCell title={format(new Date(log.createdAt), 'yyyy-MM-dd HH:mm:ss.SSS')}>
                <div className="font-mono text-[12.5px] font-medium text-tx">
                    {format(new Date(log.createdAt), 'MM-dd HH:mm:ss')}
                </div>
                <div className={`${sub} font-mono`}>
                    #{log.id}
                    {stream ? ` · ${stream}` : ''}
                </div>
            </TableCell>

            <TableCell>
                <div className="flex items-center gap-1.5">
                    {admin && (
                        <Badge variant="neutral" className="max-w-28 font-mono" title={userName}>
                            <span className="truncate">{userName ? `${userName} #${log.userId}` : `#${log.userId}`}</span>
                        </Badge>
                    )}
                    <span className="max-w-[110px] truncate font-medium text-tx" title={log.apiKeyName}>
                        {log.apiKeyName || '—'}
                    </span>
                </div>
                <div className={`${sub} font-mono`}>
                    {log.apiKeyMasked || (log.apiKeyId != null ? `Key #${log.apiKeyId}` : '—')}
                </div>
            </TableCell>

            <TableCell>
                <div
                    className="max-w-[200px] truncate font-mono text-[12.5px] font-semibold text-tx"
                    title={log.model}
                >
                    {log.model}
                </div>
                <div className={`${sub} log-route flex items-center gap-1.5`}>
                    {log.providerGroupName && <span className="max-w-24 truncate" title={log.providerGroupName}>
                        {log.providerGroupName} /
                    </span>}
                    <span className="max-w-[120px] truncate" title={log.channelName}>
                        {log.channelName || '—'}
                    </span>
                    <span>{route.text}</span>
                    {route.mode && (
                        <Badge variant={route.mode === '原生' ? 'ok' : 'accent'}>{route.mode}</Badge>
                    )}
                </div>
            </TableCell>

            <TableCell className="text-right font-mono text-[12.5px]" data-label="总输入 / 输出">
                <div>
                    {tokens.context.toLocaleString()}
                    <span className="text-tx-3"> / </span>
                    {log.outputTokens.toLocaleString()}
                </div>
                {thinkLabel && <div className={sub}>{thinkLabel}</div>}
            </TableCell>
            <TableCell data-label="缓存命中率" className="log-cache text-right">
                <CacheIndicator rate={tokens.rate} read={tokens.read} />
            </TableCell>

            <TableCell className="text-right font-mono text-[12.5px]" data-label="费用">
                <div className="font-medium text-tx">
                    {log.cost != null
                        ? `$${log.cost.toLocaleString('en-US', { minimumFractionDigits: 4, maximumFractionDigits: 8 })}`
                        : '—'}
                </div>
                <div className={sub}>
                    {log.priceMultiplier != null && log.cost != null && <span className="mr-1">{log.priceMultiplier}× ·</span>}
                    {log.tierAboveTokens != null
                        ? log.tierAboveTokens
                            ? `> ${log.tierAboveTokens.toLocaleString()}`
                            : '基础价'
                        : '—'}
                </div>
            </TableCell>

            <TableCell className="text-right font-mono text-[12.5px]" data-label="耗时">
                <div className="font-medium text-tx">{duration(log.latencyMs)}</div>
                <div className={sub}>首字 {duration(log.firstTokenMs)}</div>
            </TableCell>

            <TableCell className="log-speed text-right font-mono text-[12.5px]" data-label="端到端 TPS" title={endToEndHint}>
                {outputSpeed(log.outputTokensPerSecond)}
            </TableCell>

            <TableCell>
                <Badge title={log.errorMessage} variant={statusVariant(log.statusCode)} dot>
                    {log.statusCode}
                </Badge>
            </TableCell>

            <TableCell className="w-8 pl-0 pr-2 text-right text-tx-3 transition-colors group-hover:text-acc">
                <button type="button" aria-label={'查看调用详情 #' + log.id} className="ml-auto flex size-7 items-center justify-center rounded-md hover:bg-acc-soft">
                    <ChevronRight className="size-4" />
                </button>
            </TableCell>
        </TableRow>
    )
}

const filterLabels: Record<string, string> = {
    requestId: '请求 ID', executionId: '执行 ID', upstreamRequestId: '上游请求 ID',
    channelId: '渠道 ID', accountChannelId: '订阅所属渠道 ID', attributed: '仅统计渠道用量',
    model: '模型', channel: '渠道', statusCode: '状态码', userId: '用户 ID',
    apiKeyId: '密钥 ID', providerGroupId: '分组 ID', effort: '思考档位',
    clientIp: '客户端 IP', from: '开始时间', to: '结束时间', cache: '缓存状态',
}

const cacheStates: Record<string, string> = { hit: '有命中', miss: '未命中', unknown: '无有效样本' }

type Filters = Record<string, string>

function filterText(key: string, value: string) {
    if (key === 'attributed') return filterLabels[key]
    const text = key === 'from' || key === 'to' ? format(new Date(value), 'yyyy-MM-dd HH:mm:ss')
        : key === 'cache' ? cacheStates[value] : value
    return filterLabels[key] + ' · ' + text
}

function linkedFilters(params: URLSearchParams) {
    const filters: Filters = {}
    const executionId = params.get('executionId')?.slice(0, 36)
    const requestId = params.get('requestId')?.slice(0, 128)
    const model = params.get('model')
    if (model) filters.model = model
    if (params.get('attributed') === '1') filters.attributed = '1'
    if (executionId) filters.executionId = executionId
    if (requestId) filters.requestId = requestId
    for (const key of ['apiKeyId', 'channelId', 'userId', 'providerGroupId', 'accountChannelId']) {
        const value = params.get(key)
        if (value && /^[1-9]\d*$/.test(value)) filters[key] = value
    }
    for (const key of ['from', 'to']) {
        const value = params.get(key)
        if (value && Number.isFinite(Date.parse(value))) filters[key] = new Date(value).toISOString()
    }
    return filters
}

function LogFilters({ admin, applied, onApply }: {
    admin: boolean
    applied: Filters
    onApply: (filters: Filters) => void
}) {
    const [edits, setEdits] = useState<Filters>({})
    const draft = { ...applied, ...edits }
    for (const key of ['from', 'to']) {
        if (applied[key] && !(key in edits)) draft[key] = format(new Date(applied[key]), "yyyy-MM-dd'T'HH:mm:ss")
    }
    const [expanded, setExpanded] = useState(false)
    const field = (name: string) => ({
        name,
        'aria-label': filterLabels[name],
        placeholder: filterLabels[name],
        value: draft[name] ?? '',
        onChange: (event: React.ChangeEvent<HTMLInputElement>) => setEdits({ ...edits, [name]: event.target.value }),
    })
    const submit = (event: React.FormEvent) => {
        event.preventDefault()
        if (draft.from && draft.to && new Date(draft.from) > new Date(draft.to)) {
            setExpanded(true)
            toast.error('开始时间不能晚于结束时间')
            return
        }
        const filters: Filters = {}
        for (const [key, raw] of Object.entries(draft)) {
            const value = raw.trim()
            if (!value) continue
            if (key === 'from' || key === 'to') {
                filters[key] = key in edits ? new Date(value).toISOString() : applied[key]
            } else {
                filters[key] = value
            }
        }
        setEdits({})
        onApply(filters)
    }
    const remove = (key: string) => {
        const next = { ...applied }
        delete next[key]
        const pending = { ...edits }
        delete pending[key]
        setEdits(pending)
        onApply(next)
    }
    return (
        <form className="space-y-3 p-3.5 sm:p-4" onSubmit={submit}
            onReset={() => { setEdits({}); onApply({}) }}>
            <div className="log-filter-grid grid gap-2.5">
                <Input compact {...field('model')} inputMode="search" placeholder="模型名称" />
                <Input compact {...field('channel')} placeholder="渠道名称" />
                <Input compact {...field('statusCode')} type="number" min="100" max="599" />
                <div className="flex flex-wrap items-center gap-2">
                    <Button type="button" variant={expanded ? 'light' : 'plain'}
                        aria-expanded={expanded} aria-controls="more-log-filters" onClick={() => setExpanded(!expanded)}>
                        <SlidersHorizontal />高级筛选
                    </Button>
                    <Button type="reset" variant="plain" aria-label="重置筛选"><RotateCcw />重置</Button>
                    <Button type="submit" className="max-sm:flex-1"><Search />查询</Button>
                </div>
            </div>
            <div hidden={!expanded} id="more-log-filters" className="space-y-2.5 border-t border-line pt-3"
                onInvalidCapture={() => setExpanded(true)}>
                <div className={admin ? 'grid gap-2.5 sm:grid-cols-3' : 'grid gap-2.5 sm:grid-cols-2'}>
                    <Input compact {...field('requestId')} maxLength={128} />
                    <Input compact {...field('executionId')} maxLength={36} />
                    {admin && <Input compact {...field('upstreamRequestId')} maxLength={128} />}
                </div>
                <div className={admin ? 'grid grid-cols-2 gap-2.5 sm:grid-cols-3 xl:grid-cols-6' : 'grid grid-cols-2 gap-2.5 sm:grid-cols-4'}>
                    {admin && <Input compact {...field('userId')} type="number" min="1" />}
                    <Input compact {...field('apiKeyId')} type="number" min="1" />
                    <Input compact {...field('channelId')} type="number" min="1" />
                    <Input compact {...field('providerGroupId')} type="number" min="1" />
                    <Input compact {...field('effort')} />
                    {admin && <Input compact {...field('clientIp')} />}
                    <Select compact aria-label="缓存状态" value={draft.cache ?? ''}
                        onChange={e => setEdits({ ...edits, cache: e.target.value })}>
                        <option value="">全部缓存状态</option>
                        {Object.entries(cacheStates).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
                    </Select>
                </div>
                <div className="flex flex-wrap items-center gap-2 text-xs text-tx-2">
                    快选时段
                    {[[1, '近 1 小时'], [24, '近 24 小时'], [168, '近 7 天']].map(([hours, label]) => (
                        <Button key={hours} type="button" size="mini" variant="plain" onClick={() => {
                            const now = Date.now()
                            const local = (value: number) => format(value, "yyyy-MM-dd'T'HH:mm:ss")
                            setEdits({ ...edits, from: local(now - Number(hours) * 3600000), to: local(now) })
                        }}>{label}</Button>
                    ))}
                </div>
                <div className="grid gap-2.5 sm:grid-cols-2">
                    {['from', 'to'].map(key => (
                        <label key={key} className="flex items-center gap-2 text-[13px] text-tx-2">
                            {filterLabels[key]}
                            <Input compact {...field(key)} className="min-w-0 flex-1" type="datetime-local" step={1} />
                        </label>
                    ))}
                </div>
            </div>
            {Object.keys(applied).length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5 text-xs text-tx-2">
                    已筛选
                    {Object.entries(applied).map(([key, value]) => (
                        <button type="button" key={key} aria-label={'移除' + filterLabels[key]} onClick={() => remove(key)}
                            className="inline-flex max-w-full items-center gap-1 rounded-md bg-acc-soft px-2 py-1 text-acc hover:bg-acc/20">
                            <span className="truncate" title={value}>{filterText(key, value)}</span>
                            <X className="size-3 shrink-0" />
                        </button>
                    ))}
                </div>
            )}
        </form>
    )
}

export function AuditLogs({ scope }: { scope: 'admin' | 'user' }) {
    const { user } = useAuth()
    const admin = scope === 'admin'
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)
    const [params, setParams] = useSearchParams()
    const [localFilters, setLocalFilters] = useState<Filters>({})
    const linked = linkedFilters(params)
    if (!admin) {
        delete linked.accountChannelId
        delete linked.userId
    }
    const filters = { ...linked, ...localFilters }
    const [selectedLog, setSelectedLog] = useState<UsageLog | null>(null)
    const route = protocolRoute(selectedLog?.clientProtocol, selectedLog?.provider)
    const selectedProtocol = route.mode ? `${route.text} · ${route.mode}` : route.text

    const { data, isLoading, isError, isFetching, refetch } = useQuery({
        queryKey: ['usage-logs', scope, user?.id, page, pageSize, filters],
        queryFn: async ({ signal }) => {
            const res = await apiClient.get<ApiResponse<PaginatedResponse<UsageLog>>>(
                `/${scope}/usage-logs`,
                { params: { page, pageSize, ...filters }, signal },
            )
            return res.data.data
        },
        staleTime: 0,
    })

    const summary = useQuery({
        queryKey: ['usage-summary', scope, user?.id, filters],
        queryFn: async ({ signal }) => {
            const res = await apiClient.get<ApiResponse<UsageStats>>(`/${scope}/usage-logs`, {
                params: { ...filters, summary: 1 }, signal,
            })
            return res.data.data
        },
        staleTime: 0,
    })
    const usersQuery = useQuery({
        queryKey: ['users'],
        queryFn: adminUserApi.list,
        enabled: admin,
    })

    const userMap = useMemo(() => {
        const map = new Map<number, string>()
        for (const u of usersQuery.data ?? []) {
            map.set(u.id, u.username)
        }
        return map
    }, [usersQuery.data])

    const listRef = useRef<HTMLDivElement>(null)
    const logs = data?.data ?? []
    const selectedIndex = logs.findIndex(log => log.id === selectedLog?.id)
    const applyFilters = (next: Filters) => {
        const remaining = new URLSearchParams(params)
        const local = { ...next }
        for (const [key, value] of Object.entries(linked)) {
            if (value === next[key]) delete local[key]
            else remaining.delete(key)
        }
        if (remaining.toString() !== params.toString()) setParams(remaining, { replace: true })
        setPage(1)
        setLocalFilters(local)
    }

    const copyText = async (text: string, label: string) => {
        try {
            await navigator.clipboard.writeText(text)
            toast.success(`${label}已复制`)
        } catch {
            toast.error('复制失败，请检查浏览器剪贴板权限')
        }
    }

    return (
        <div className="space-y-4">
            <PageHeader
                title={admin ? '审计日志' : '使用记录'}
                description={`${admin ? '全平台' : '我的'}调用记录${data ? ' · 共 ' + data.total.toLocaleString() + ' 条' : ''} · 选择记录查看详情`}
                actions={
                    <>
                        {admin && <BillingFailures />}
                        <Button variant="surface" disabled={isFetching || summary.isFetching} onClick={() => { refetch(); summary.refetch() }}>
                            <RefreshCw className={isFetching || summary.isFetching ? 'animate-spin' : undefined} />
                            刷新
                        </Button>
                    </>
                }
            />

            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <div className="border-b border-line">
                    <LogFilters admin={admin} applied={filters} onApply={applyFilters} />
                    {summary.isError ? <p className="px-4 pb-3 text-xs text-warn">用量汇总暂不可用，请刷新重试。</p>
                        : summary.data?.contextTokens != null && summary.data.totalRequests > 0 && (
                            <div className="px-3.5 pb-3.5 sm:px-4"><LogSummary stats={summary.data} /></div>
                        )}
                </div>
                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <div className="p-5">
                        <Alert variant="destructive">
                            <AlertCircle />
                            <AlertDescription>调用记录加载失败，请刷新重试</AlertDescription>
                        </Alert>
                    </div>
                ) : !data?.data?.length ? (
                    <EmptyState
                        icon={<FileText className="h-5 w-5" />}
                        title="暂无符合条件的调用记录"
                        description={Object.keys(filters).length ? '请更换筛选条件，或重置后查看全部调用。' : '通过网关发起请求后，可在这里查看耗时、Token 消耗和费用。'}
                    />
                ) : (
                    <Table className="log-table whitespace-nowrap tabular-nums">
                        <TableHeader>
                            <TableRow>
                                <TableHead>调用时间</TableHead>
                                <TableHead>{admin ? '用户 / 密钥' : '使用的密钥'}</TableHead>
                                <TableHead>模型 / 渠道与协议</TableHead>
                                <TableHead className="text-right">总输入 / 输出</TableHead>
                                <TableHead className="text-right">缓存读取 / 命中率</TableHead>
                                <TableHead className="text-right">费用</TableHead>
                                <TableHead className="text-right">总用时 / 首字</TableHead>
                                <TableHead className="text-right" title={endToEndHint}>端到端 TPS</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="w-8" />
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {data.data.map((log) => (
                                <LogRow
                                    key={log.id}
                                    log={log}
                                    admin={admin}
                                    userName={userMap.get(log.userId)}
                                    onInspect={setSelectedLog}
                                />
                            ))}
                        </TableBody>
                    </Table>
                )}
                {data && <Pagination page={page} size={pageSize} total={data.total} disabled={isFetching}
                    onChange={(next, size) => {
                        setPage(next)
                        setPageSize(size)
                        listRef.current?.scrollIntoView({ block: 'start' })
                    }} />}
            </Card>
            <p className="px-1 text-xs leading-relaxed text-tx-3">
                总输入包含缓存读写，费用单位为美元。{endToEndHint}「—」表示无有效样本。
            </p>

            <Dialog
                open={!!selectedLog}
                onClose={() => setSelectedLog(null)}
                size="lg"
                title={selectedLog ? `调用详情 #${selectedLog.id}` : ''}
                description={
                    selectedLog
                        ? format(new Date(selectedLog.createdAt), 'yyyy-MM-dd HH:mm:ss.SSS')
                        : undefined
                }
                headerExtra={
                    selectedLog && (
                        <Badge variant={statusVariant(selectedLog.statusCode)} dot>
                            HTTP {selectedLog.statusCode}
                        </Badge>
                    )
                }
                footer={<>
                    {selectedIndex >= 0 && logs.length > 1 && <div className="mr-auto flex items-center gap-2">
                        <Button variant="plain" size="icon" aria-label="上一条记录" disabled={selectedIndex === 0} onClick={() => setSelectedLog(logs[selectedIndex - 1])}><ChevronLeft /></Button>
                        <span role="status" className="text-xs tabular-nums text-tx-2">本页 {selectedIndex + 1} / {logs.length}</span>
                        <Button variant="plain" size="icon" aria-label="下一条记录" disabled={selectedIndex === logs.length - 1} onClick={() => setSelectedLog(logs[selectedIndex + 1])}><ChevronRight /></Button>
                    </div>}
                    <Button variant="plain" onClick={() => setSelectedLog(null)}>关闭</Button>
                </>}
            >
                {selectedLog && (
                    <div className="space-y-3 pb-2 text-[13px]">
                        {selectedLog.errorMessage && (
                            <Alert variant="destructive">
                                <AlertCircle />
                                <AlertDescription className="break-all font-mono text-[12px]">
                                    {selectedLog.errorMessage}
                                </AlertDescription>
                            </Alert>
                        )}

                        <TokenBreakdown log={selectedLog} />
                        <OutputMetrics log={selectedLog} />
                        {selectedLog.cost != null && selectedLog.baseCost != null && selectedLog.priceMultiplier != null && (
                            <section className="space-y-2.5 rounded-[14px] border border-line p-3.5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <h3 className="font-semibold">计费明细</h3>
                                    <span className="text-[12px] text-tx-2">
                                        {selectedLog.tierAboveTokens ? '输入超过 ' + selectedLog.tierAboveTokens.toLocaleString() + ' Token' : '基础档'}
                                    </span>
                                </div>
                                {([
                                    [selectedLog.cacheReadUnitPrice == null ? '计费输入' : '普通输入',
                                        selectedLog.cacheReadUnitPrice == null ? selectedLog.inputTokens : logTokens(selectedLog).ordinary ?? selectedLog.inputTokens,
                                        selectedLog.inputUnitPrice, selectedLog.inputCost],
                                    ...(selectedLog.cacheReadUnitPrice == null ? [] : [
                                        ['缓存读取', selectedLog.cachedTokens ?? 0, selectedLog.cacheReadUnitPrice, selectedLog.cacheReadCost] as const,
                                    ]),
                                    ...(selectedLog.cacheWrite5mUnitPrice == null ? [] : [
                                        ['写入 5 分钟', selectedLog.billedWrite5m ?? 0, selectedLog.cacheWrite5mUnitPrice, selectedLog.cacheWrite5mCost] as const,
                                    ]),
                                    ...(selectedLog.cacheWrite1hUnitPrice == null ? [] : [
                                        ['写入 1 小时', selectedLog.billedWrite1h ?? 0, selectedLog.cacheWrite1hUnitPrice, selectedLog.cacheWrite1hCost] as const,
                                    ]),
                                    ['输出', selectedLog.outputTokens, selectedLog.outputUnitPrice, selectedLog.outputCost],
                                ] as const).map(([title, tokens, unit, amount]) => (
                                    <div className="flex flex-wrap items-center justify-between gap-1 text-[12px] text-tx-2" key={title}>
                                        <span>{title} {tokens.toLocaleString()} Token · {unit == null ? '—' : usd.format(unit)} / 百万</span>
                                        <span className="font-mono">{amount == null ? '—' : usd.format(amount)}</span>
                                    </div>
                                ))}
                                <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line pt-2">
                                    <span>模型基础费用 × 分组倍率</span>
                                    <span className="flex items-center gap-2 font-mono">{usd.format(selectedLog.baseCost)} <MultiplierBadge value={selectedLog.priceMultiplier} /></span>
                                </div>
                                <div className="flex items-center justify-between gap-2 text-[12px] text-tx-2">
                                    <span>工具费用（不乘倍率）</span><span className="font-mono">{billedUSD.format(selectedLog.toolCost ?? 0)}</span>
                                </div>
                                <div className="flex items-center justify-between rounded-[10px] bg-acc-soft px-3 py-2 font-semibold text-acc">
                                    实际扣费<span className="font-mono">{billedUSD.format(selectedLog.cost)}</span>
                                </div>
                            </section>
                        )}
                        {!!selectedLog.providerGroupId && <div className="text-tx-2">
                            供应商分组 · {selectedLog.providerGroupName} #{selectedLog.providerGroupId}
                        </div>}
                        {admin && selectedLog.executionId && (
                            <Link to={traceLink(selectedLog.executionId)} className="text-acc hover:underline">查看请求链路</Link>
                        )}
                        {[
                            ['执行 ID', selectedLog.executionId],
                            ['最终上游请求 ID', admin ? selectedLog.upstreamRequestId : undefined],
                        ].map(([label, value]) => value && label && (
                            <button key={label} type="button" className="block break-all text-left font-mono text-xs text-tx-2 hover:underline"
                                title="点击复制" onClick={() => copyText(value, label)}>
                                {label} · {value}
                            </button>
                        ))}
                        {selectedLog.requestId && (
                            <div className="flex items-center justify-between gap-3 rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                                <div className="min-w-0">
                                    <div className="text-[11.5px] text-tx-3">请求 ID</div>
                                    <div className="mt-0.5 break-all font-mono text-[12.5px] text-tx">
                                        {selectedLog.requestId}
                                    </div>
                                </div>
                                <Button
                                    size="sm"
                                    variant="surface"
                                    onClick={() => copyText(selectedLog.requestId!, '请求 ID')}
                                >
                                    <Copy />
                                    复制
                                </Button>
                            </div>
                        )}

                        <div className="grid gap-2.5 sm:grid-cols-2">
                            {[
                                ...(admin
                                    ? [
                                          [
                                              '所属用户',
                                              userMap.get(selectedLog.userId)
                                                  ? `${userMap.get(selectedLog.userId)} (ID #${selectedLog.userId})`
                                                  : `ID #${selectedLog.userId}`,
                                              false,
                                          ] as const,
                                      ]
                                    : []),
                                ['模型名称', selectedLog.model, true] as const,
                                ['上游渠道', (selectedLog.channelName || '—') + (selectedLog.channelId ? ' #' + selectedLog.channelId : '') + (selectedLog.localReject ? ' · 本地拒绝' : ''), false] as const,
                                ['粘性会话', selectedLog.stickyHit ? '命中' : '未命中', false] as const,
                                ['调度耗时', `${selectedLog.scheduleMs ?? 0} ms`, true] as const,
                                ['跳过满载渠道', `${selectedLog.capacitySkips ?? 0} 次`, false] as const,
                                ['上游故障转移', `${selectedLog.failovers ?? 0} 次`, false] as const,
                                [
                                    '协议与转发方式',
                                    selectedProtocol,
                                    false,
                                ] as const,
                                [
                                    '使用的密钥',
                                    `${selectedLog.apiKeyName || '—'} (${selectedLog.apiKeyMasked || '—'})`,
                                    true,
                                ] as const,
                                [
                                    '流式模式',
                                    selectedLog.isStream ? '流式 SSE' : '非流式',
                                    false,
                                ] as const,
                                ...(selectedLog.baseCost == null ? [[
                                    '总费用 / 档位',
                                    selectedLog.cost != null
                                        ? `$${selectedLog.cost.toLocaleString('en-US', { minimumFractionDigits: 4, maximumFractionDigits: 8 })}${selectedLog.tierAboveTokens ? ` (> ${selectedLog.tierAboveTokens.toLocaleString()})` : ''}`
                                        : '—',
                                    true,
                                ] as const] : []),
                                [
                                    '首字 / 总延迟',
                                    `${duration(selectedLog.firstTokenMs)} / ${duration(selectedLog.latencyMs)}`,
                                    true,
                                ] as const,
                                [
                                    '思考设置',
                                    [
                                        thinking(selectedLog),
                                        selectedLog.thinkingBudget != null
                                            ? `预算 ${selectedLog.thinkingBudget.toLocaleString()}`
                                            : '',
                                    ]
                                        .filter(Boolean)
                                        .join(' · ') || '—',
                                    false,
                                ] as const,
                                ['客户端 IP', selectedLog.clientIp || '—', true] as const,
                            ].map(([label, val, mono]) => (
                                <div
                                    key={label}
                                    className="rounded-[12px] bg-surface-2 px-3.5 py-2.5"
                                >
                                    <div className="text-[11.5px] text-tx-3">{label}</div>
                                    <div
                                        className={`mt-1 break-all text-tx ${mono ? 'font-mono text-[12.5px]' : 'font-medium'}`}
                                    >
                                        {val}
                                    </div>
                                </div>
                            ))}
                        </div>

                        {selectedLog.userAgent && (
                            <div className="rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                                <div className="text-[11.5px] text-tx-3">User-Agent</div>
                                <div className="mt-1 break-all font-mono text-[12px] text-tx-2">
                                    {selectedLog.userAgent}
                                </div>
                            </div>
                        )}
                    </div>
                )}
            </Dialog>
        </div>
    )
}
