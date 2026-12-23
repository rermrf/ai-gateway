import { useMemo, useState } from 'react'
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
} from 'lucide-react'
import { toast } from 'sonner'

import { adminUserApi } from '@/api'
import apiClient from '@/api/client'
import { BillingFailures } from '@/components/BillingFailures'
import { useAuth } from '@/contexts/AuthContext'
import { MultiplierBadge } from '@/components/GroupPricing'
import { billedUSD, usd } from '@/lib/pricing'
import { protocolRoute } from '@/lib/protocol'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { ApiResponse, PaginatedResponse, UsageLog } from '@/types'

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
                        <Badge variant="neutral" className="font-mono">
                            {userName ? `${userName} #${log.userId}` : `#${log.userId}`}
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
                <div className={`${sub} flex items-center gap-1.5`}>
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

            <TableCell className="text-right font-mono text-[12.5px]">
                <div>
                    {log.inputTokens.toLocaleString()}
                    <span className="text-tx-3"> / </span>
                    {log.outputTokens.toLocaleString()}
                </div>
                <div className={sub}>
                    {log.cachedTokens ? `缓存 ${log.cachedTokens.toLocaleString()}` : thinkLabel || '无缓存'}
                </div>
            </TableCell>

            <TableCell className="text-right font-mono text-[12.5px]">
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

            <TableCell className="text-right font-mono text-[12.5px]">
                <div className="font-medium text-tx">{duration(log.latencyMs)}</div>
                <div className={sub}>首字 {duration(log.firstTokenMs)}</div>
            </TableCell>

            <TableCell>
                <Badge title={log.errorMessage} variant={statusVariant(log.statusCode)} dot>
                    {log.statusCode}
                </Badge>
            </TableCell>

            <TableCell className="w-8 pr-3 text-right text-tx-3 transition-colors group-hover:text-acc">
                <ChevronRight className="ml-auto h-4 w-4" />
            </TableCell>
        </TableRow>
    )
}

export function AuditLogs({ scope }: { scope: 'admin' | 'user' }) {
    const { user } = useAuth()
    const admin = scope === 'admin'
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)
    const [filters, setFilters] = useState<Record<string, string>>({})
    const [showAdvanced, setShowAdvanced] = useState(false)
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

    const pageCount = Math.max(1, Math.ceil((data?.total ?? 0) / pageSize))
    const activeFilterCount = Object.keys(filters).length

    const reset = () => {
        setFilters({})
        setPage(1)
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
                description={`${admin ? '平台全部用户' : '仅本人账号'} · 共 ${(data?.total ?? 0).toLocaleString()} 条调用记录，点击任意行可查看协议、IP、请求 ID 与完整报错。`}
                actions={
                    <>
                        {admin && <BillingFailures />}
                        <Button variant="surface" disabled={isFetching} onClick={() => refetch()}>
                            <RefreshCw className={isFetching ? 'animate-spin' : undefined} />
                            刷新
                        </Button>
                    </>
                }
            />

            <Card className="p-4">
                <form
                    className="space-y-3"
                    onReset={reset}
                    onSubmit={(event) => {
                        event.preventDefault()
                        const params: Record<string, string> = {}
                        new FormData(event.currentTarget).forEach((raw, key) => {
                            const value = String(raw).trim()
                            if (value) {
                                params[key] =
                                    key === 'from' || key === 'to'
                                        ? new Date(value).toISOString()
                                        : value
                            }
                        })
                        setPage(1)
                        setFilters(params)
                    }}
                >
                    <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4 xl:grid-cols-[1fr_1fr_10rem_auto]">
                        <Input compact name="model" aria-label="模型名称" placeholder="模型名称" />
                        <Input
                            compact
                            name="channel"
                            aria-label="渠道名称"
                            placeholder="渠道名称"
                        />
                        <Input
                            compact
                            name="statusCode"
                            aria-label="状态码"
                            type="number"
                            min="100"
                            max="599"
                            placeholder="状态码（如 200）"
                        />
                        <div className="flex flex-wrap items-center gap-2">
                            <Button
                                type="button"
                                variant={showAdvanced ? 'light' : 'plain'}
                                onClick={() => setShowAdvanced((v) => !v)}
                            >
                                <SlidersHorizontal />
                                高级筛选
                                {activeFilterCount > 0 && (
                                    <Badge variant="accent" className="ml-0.5">
                                        {activeFilterCount}
                                    </Badge>
                                )}
                            </Button>
                            <Button type="submit">
                                <Search />
                                查询
                            </Button>
                            <Button type="reset" variant="plain" aria-label="重置筛选">
                                <RotateCcw />
                                重置
                            </Button>
                        </div>
                    </div>

                    {showAdvanced && (
                        <div className="space-y-2.5 border-t border-line pt-3">
                            <div className="grid gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
                                {admin && (
                                    <Input
                                        compact
                                        name="userId"
                                        aria-label="用户 ID"
                                        type="number"
                                        min="1"
                                        placeholder="用户 ID"
                                    />
                                )}
                                <Input
                                    compact
                                    name="apiKeyId"
                                    aria-label="密钥 ID"
                                    type="number"
                                    min="1"
                                    placeholder="密钥 ID"
                                />
                                <Input
                                    compact
                                    name="providerGroupId"
                                    aria-label="供应商分组 ID"
                                    type="number"
                                    min="1"
                                    placeholder="供应商分组 ID"
                                />
                                <Input
                                    compact
                                    name="effort"
                                    aria-label="思考档位"
                                    placeholder="思考档位（如 high）"
                                />
                                {admin && (
                                    <Input
                                        compact
                                        name="clientIp"
                                        aria-label="客户端 IP"
                                        placeholder="客户端 IP"
                                    />
                                )}
                            </div>
                            <div className="grid gap-2.5 sm:grid-cols-2">
                                <div className="flex items-center gap-2">
                                    <Label className="w-14 shrink-0">开始时间</Label>
                                    <Input
                                        compact
                                        className="min-w-0 flex-1"
                                        name="from"
                                        type="datetime-local"
                                    />
                                </div>
                                <div className="flex items-center gap-2">
                                    <Label className="w-14 shrink-0">结束时间</Label>
                                    <Input
                                        compact
                                        className="min-w-0 flex-1"
                                        name="to"
                                        type="datetime-local"
                                    />
                                </div>
                            </div>
                        </div>
                    )}
                </form>
            </Card>

            <Card className="overflow-hidden">
                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <div className="p-5">
                        <Alert variant="destructive">
                            <AlertCircle />
                            <AlertDescription>调用记录加载失败，请刷新重试</AlertDescription>
                        </Alert>
                    </div>
                ) : !data?.data.length ? (
                    <EmptyState
                        icon={<FileText className="h-5 w-5" />}
                        title="暂无符合条件的调用记录"
                        description="发起模型请求后，详细耗时、Token 消耗与费用信息会实时展示在这里。"
                    />
                ) : (
                    <Table className="whitespace-nowrap tabular-nums">
                        <TableHeader>
                            <TableRow>
                                <TableHead>调用时间</TableHead>
                                <TableHead>{admin ? '用户 / 密钥' : '使用的密钥'}</TableHead>
                                <TableHead>模型 / 渠道与协议</TableHead>
                                <TableHead className="text-right">输入 / 输出</TableHead>
                                <TableHead className="text-right">费用</TableHead>
                                <TableHead className="text-right">总用时 / 首字</TableHead>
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
            </Card>

            <div className="flex flex-wrap items-center justify-between gap-3 px-1 text-[12.5px] text-tx-2">
                <p className="text-[12px] text-tx-3">
                    输入、输出与缓存按 Token 计；点击任一行可查看请求 ID、客户端 IP、User-Agent 与思考配置。
                </p>
                <div className="flex flex-wrap items-center gap-3">
                    <div className="flex items-center gap-2">
                        <span>每页</span>
                        <div className="w-[74px]">
                            <Select
                                surface="window"
                                compact
                                aria-label="每页条数"
                                value={pageSize}
                                onChange={(event) => {
                                    setPageSize(Number(event.target.value))
                                    setPage(1)
                                }}
                            >
                                {[10, 20, 50, 100].map((size) => (
                                    <option key={size} value={size}>
                                        {size}
                                    </option>
                                ))}
                            </Select>
                        </div>
                        <span>条</span>
                    </div>
                    <div className="flex items-center gap-2 tabular-nums">
                        <Button
                            size="icon"
                            variant="surface"
                            aria-label="上一页"
                            onClick={() => setPage(page - 1)}
                            disabled={page === 1 || isLoading}
                        >
                            <ChevronLeft />
                        </Button>
                        <span className="min-w-[54px] text-center font-mono text-[12.5px] text-tx">
                            {page} / {pageCount}
                        </span>
                        <Button
                            size="icon"
                            variant="surface"
                            aria-label="下一页"
                            onClick={() => setPage(page + 1)}
                            disabled={page >= pageCount || isLoading}
                        >
                            <ChevronRight />
                        </Button>
                    </div>
                </div>
            </div>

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
                footer={
                    <Button variant="plain" onClick={() => setSelectedLog(null)}>
                        关闭
                    </Button>
                }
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

                        {selectedLog.cost != null && selectedLog.baseCost != null && selectedLog.priceMultiplier != null && (
                            <section className="space-y-2.5 rounded-[14px] border border-line p-3.5">
                                <div className="flex flex-wrap items-center justify-between gap-2">
                                    <h3 className="font-semibold">计费明细</h3>
                                    <span className="text-[12px] text-tx-2">
                                        {selectedLog.tierAboveTokens ? '输入超过 ' + selectedLog.tierAboveTokens.toLocaleString() + ' Token' : '基础档'}
                                    </span>
                                </div>
                                {([
                                    ['输入', selectedLog.inputTokens, selectedLog.inputUnitPrice, selectedLog.inputCost],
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
                                ['上游渠道', selectedLog.channelName || '—', false] as const,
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
                                [
                                    '输入 / 输出 Token',
                                    `${selectedLog.inputTokens.toLocaleString()} / ${selectedLog.outputTokens.toLocaleString()}`,
                                    true,
                                ] as const,
                                [
                                    '缓存读取 / 写入',
                                    `${selectedLog.cachedTokens?.toLocaleString() ?? '—'} / ${selectedLog.cacheWriteTokens?.toLocaleString() ?? '—'}`,
                                    true,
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
