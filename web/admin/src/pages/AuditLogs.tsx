import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { format } from 'date-fns'
import { ChevronLeft, ChevronRight, RefreshCw, Search } from 'lucide-react'

import apiClient from '@/api/client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { useAuth } from '@/contexts/AuthContext'
import { protocolRoute } from '@/lib/protocol'
import type { ApiResponse, PaginatedResponse, UsageLog } from '@/types'

function duration(ms?: number) {
    if (ms == null) return '—'
    return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(2)} s`
}

function thinking(log: UsageLog) {
    const modes: Record<string, string> = { enabled: '开启', disabled: '关闭', adaptive: '自适应' }
    const mode = log.thinkingMode
    return [log.reasoningEffort, mode && (modes[mode] || mode)].filter(Boolean).join(' · ') || '—'
}

function LogRow({ log, admin }: { log: UsageLog, admin: boolean }) {
    const route = protocolRoute(log.clientProtocol, log.provider)
    const stream = log.isStream == null ? '' : log.isStream ? '流式' : '非流式'
    const muted = 'mt-1 text-xs text-muted-foreground'
    return (
        <TableRow>
            <TableCell title={format(new Date(log.createdAt), 'yyyy-MM-dd HH:mm:ss.SSS')}>
                {format(new Date(log.createdAt), 'MM-dd HH:mm:ss')}
                <div className={muted}>#{log.id} {stream}</div>
            </TableCell>
            {admin && <TableCell>{log.userId}</TableCell>}
            <TableCell>
                <div className="max-w-40 truncate font-medium" title={log.apiKeyName}>{log.apiKeyName || '—'}</div>
                <div className={`${muted} font-mono`}>{log.apiKeyId != null && `#${log.apiKeyId} `}{log.apiKeyMasked}</div>
            </TableCell>
            <TableCell>
                <div className="max-w-56 truncate font-medium" title={log.model}>{log.model}</div>
                <div className={muted}>{log.channelName || '—'}</div>
            </TableCell>
            <TableCell>
                {route.text}
                {route.mode && (
                    <Badge variant="outline" className={route.mode === '原生' ? 'ml-2 text-emerald-600' : 'ml-2 text-blue-600'}>
                        {route.mode}
                    </Badge>
                )}
            </TableCell>
            <TableCell>
                {thinking(log)}
                {log.thinkingBudget != null && <div className={muted}>预算 {log.thinkingBudget.toLocaleString()}</div>}
            </TableCell>
            <TableCell className="text-right">{log.inputTokens.toLocaleString()} / {log.outputTokens.toLocaleString()}</TableCell>
            <TableCell className="text-right">
                {log.cachedTokens?.toLocaleString() ?? '—'}
                {log.cacheWriteTokens != null && <div className={muted}>写入 {log.cacheWriteTokens.toLocaleString()}</div>}
            </TableCell>
            <TableCell className="text-right">
                {log.cost != null ? `$${log.cost.toLocaleString('en-US', { maximumFractionDigits: 8 })}` : '—'}
                {log.tierAboveTokens != null && <div className={muted}>{log.tierAboveTokens ? `> ${log.tierAboveTokens.toLocaleString()} Token` : '基础价'}</div>}
            </TableCell>
            <TableCell className="text-right">{duration(log.firstTokenMs)}</TableCell>
            <TableCell className="text-right">{duration(log.latencyMs)}</TableCell>
            <TableCell>
                <Badge title={log.errorMessage} variant={log.statusCode >= 200 && log.statusCode < 300 ? 'secondary' : 'destructive'}>
                    {log.statusCode}
                </Badge>
            </TableCell>
            <TableCell>
                {log.clientIp || '—'}
                <div className={`${muted} max-w-36 truncate`} title={log.userAgent}>{log.userAgent || '—'}</div>
            </TableCell>
            <TableCell className="font-mono text-xs" title={log.requestId}>{log.requestId?.slice(0, 8) || '—'}</TableCell>
        </TableRow>
    )
}

export function AuditLogs({ scope }: { scope: 'admin' | 'user' }) {
    const { user } = useAuth()
    const admin = scope === 'admin'
    const [page, setPage] = useState(1)
    const [pageSize, setPageSize] = useState(20)
    const [filters, setFilters] = useState<Record<string, string>>({})
    const { data, isLoading, isError, isFetching, refetch } = useQuery({
        queryKey: ['usage-logs', scope, user?.id, page, pageSize, filters],
        queryFn: async ({ signal }) => {
            const res = await apiClient.get<ApiResponse<PaginatedResponse<UsageLog>>>(`/${scope}/usage-logs`, {
                params: { page, pageSize, ...filters }, signal,
            })
            return res.data.data
        },
        staleTime: 0,
    })

    const pageCount = Math.max(1, Math.ceil((data?.total ?? 0) / pageSize))
    const reset = () => { setFilters({}); setPage(1) }
    return (
        <div className="space-y-4">
            <div className="flex items-center justify-between gap-3">
                <p className="text-sm text-muted-foreground">{admin ? '全部用户' : '仅本人'} · 共 {data?.total ?? 0} 条调用记录</p>
                <Button variant="outline" size="sm" disabled={isFetching} onClick={() => refetch()}>
                    <RefreshCw className={`mr-2 h-4 w-4 ${isFetching ? 'animate-spin' : ''}`} />刷新
                </Button>
            </div>
            <form className="grid grid-cols-2 gap-3 rounded-lg border bg-card p-4 lg:grid-cols-4 xl:grid-cols-5"
                onReset={reset} onSubmit={event => {
                    event.preventDefault()
                    const params: Record<string, string> = {}
                    new FormData(event.currentTarget).forEach((raw, key) => {
                        const value = String(raw).trim()
                        if (value) params[key] = key === 'from' || key === 'to' ? new Date(value).toISOString() : value
                    })
                    setPage(1)
                    setFilters(params)
                }}>
                {admin && <Input name="userId" aria-label="用户 ID" type="number" min="1" placeholder="用户 ID" />}
                <Input name="apiKeyId" aria-label="密钥 ID" type="number" min="1" placeholder="密钥 ID" />
                <Input name="model" aria-label="模型名称" placeholder="模型名称" />
                <Input name="channel" aria-label="渠道名称" placeholder="渠道名称" />
                <Input name="effort" aria-label="思考档位" placeholder="思考档位，如 high" />
                <Input name="statusCode" aria-label="状态码" type="number" min="100" max="599" placeholder="状态码" />
                {admin && <Input name="clientIp" aria-label="客户端 IP" placeholder="客户端 IP" />}
                <label className="flex items-center gap-2 whitespace-nowrap text-sm">从<Input className="min-w-0" name="from" type="datetime-local" /></label>
                <label className="flex items-center gap-2 whitespace-nowrap text-sm">至<Input className="min-w-0" name="to" type="datetime-local" /></label>
                <div className="flex gap-2">
                    <Button type="submit"><Search className="mr-2 h-4 w-4" />查询</Button>
                    <Button type="reset" variant="outline">重置</Button>
                </div>
            </form>
            <div className="rounded-lg border bg-card">
                <Table className="whitespace-nowrap tabular-nums">
                    <TableHeader>
                        <TableRow>
                            <TableHead>调用时间</TableHead>
                            {admin && <TableHead>用户 ID</TableHead>}
                            <TableHead>使用的密钥</TableHead>
                            <TableHead>模型 / 渠道</TableHead>
                            <TableHead>协议与转发方式</TableHead>
                            <TableHead>思考程度</TableHead>
                            <TableHead className="text-right">输入 / 输出</TableHead>
                            <TableHead className="text-right">缓存命中</TableHead>
                            <TableHead className="text-right">费用 / 档位</TableHead>
                            <TableHead className="text-right">首字时长</TableHead>
                            <TableHead className="text-right">请求用时</TableHead>
                            <TableHead>状态</TableHead>
                            <TableHead>客户端 IP</TableHead>
                            <TableHead>请求 ID</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {data?.data.map(log => <LogRow key={log.id} log={log} admin={admin} />)}
                        {!data?.data.length && <TableRow>
                            <TableCell colSpan={admin ? 14 : 13} className="h-24 text-center text-muted-foreground">
                                {isLoading ? '加载中…' : isError ? '加载失败，请刷新重试' : '暂无符合条件的调用记录'}
                            </TableCell>
                        </TableRow>}
                    </TableBody>
                </Table>
            </div>
            <p className="text-xs leading-5 text-muted-foreground">输入、输出和缓存按 Token 计。思考程度显示请求设置，首字时长从网关收到请求算到首个有效流式输出。缺少数据时显示 —。</p>
            <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
                <label>每页 <select className="rounded-md border bg-transparent px-2 py-1.5" value={pageSize}
                    onChange={event => { setPageSize(Number(event.target.value)); setPage(1) }}>
                    {[10, 20, 50, 100].map(size => <option key={size} value={size}>{size}</option>)}
                </select> 条</label>
                <div className="flex items-center gap-3">
                    <Button size="icon" variant="outline" aria-label="上一页" onClick={() => setPage(page - 1)} disabled={page === 1 || isLoading}><ChevronLeft /></Button>
                    {page} / {pageCount}
                    <Button size="icon" variant="outline" aria-label="下一页" onClick={() => setPage(page + 1)} disabled={page >= pageCount || isLoading}><ChevronRight /></Button>
                </div>
            </div>
        </div>
    )
}
