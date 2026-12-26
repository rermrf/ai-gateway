import { useQuery } from '@tanstack/react-query'
import { startOfDay } from 'date-fns'

import type { ApiResponse, CacheStats } from '@/types'
import apiClient from './client'

export interface UsageEntry extends CacheStats {
    dimension: string
    value: string
    name?: string
    requestCount: number
    successCount: number
    errorCount: number
    limitedCount: number
    failoverCount: number
    inputTokens: number
    outputTokens: number
    totalTokens: number
    uncachedTokens: number
    unknownInputTokens: number
    cacheWrite5mTokens: number
    cacheWrite1hTokens: number
    avgLatencyMs: number | null
    avgFirstMs: number | null
    cost: number
    standardCost: number | null
    upstreamCost: number | null
    profit: number | null
    pricedRequests: number
    estimatedRequests: number
}

export interface UsageRange {
    from: string
    to: string
}

interface UsageReport extends UsageRange {
    rows: UsageEntry[]
    stepSeconds?: number
}

export const sortLabels = {
    requests: '请求数', tokens: '总 Token', uncached: '普通输入', cache: '缓存命中率',
    cost: '用户费用', errors: '错误数',
}

export async function leaderboard(params: { dimension: string; days: string; limit: string; sort: string }, signal: AbortSignal) {
    const res = await apiClient.get<ApiResponse<UsageEntry[]>>('/admin/usage/leaderboard', { params, signal })
    return res.data.data
}

async function report(path: string, params: UsageRange, signal: AbortSignal) {
    const res = await apiClient.get<ApiResponse<UsageReport>>('/admin/usage/channels' + path, { params, signal })
    return res.data.data
}

export function useTodayUsage() {
    return useQuery({
        queryKey: ['channel-usage', 'today'],
        queryFn: ({ signal }) => {
            const now = new Date()
            return report('', { from: startOfDay(now).toISOString(), to: now.toISOString() }, signal)
        },
        select: data => new Map(data.rows.map(row => [Number(row.value), row])),
        refetchInterval: 60_000,
        staleTime: 15_000,
        retry: false,
    })
}

export function useUsageReport(id: number, view: 'summary' | 'trend' | 'breakdown', range: UsageRange,
    scope: 'account' | 'channel', dimension?: string) {
    const params = { ...range, scope, dimension }
    return useQuery({
        queryKey: ['channel-usage', id, view, params],
        queryFn: ({ signal }) => report('/' + id + (view === 'summary' ? '' : '/' + view), params, signal),
        staleTime: 30_000,
        retry: false,
    })
}
