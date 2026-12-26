import { useQuery } from '@tanstack/react-query'

import apiClient from '@/api/client'
import type { AccountQuota, ApiResponse, CacheStats } from '@/types'

export const periods = [
    { value: '15m', label: '15 分钟' },
    { value: '1h', label: '1 小时' },
    { value: '6h', label: '6 小时' },
    { value: '24h', label: '24 小时' },
    { value: '7d', label: '7 天' },
]

export type Stats = Partial<Record<string, number>>

export interface Channel {
    id: number
    name: string
    provider: string
    oauth: boolean
    expiresAt?: string
    refreshedAt?: string
    retryAt?: string
    state: 'ready' | 'warning' | 'disabled' | 'inactive' | 'unknown' | 'expired' | 'unbound' | 'isolated' | 'cooling' | 'exhausted' | 'full'
    cooldownUntil?: string
    load?: {
        inFlight: number
        limit: number
        sharedInFlight: number
        sharedLimit: number
        sessions: number
        quota?: AccountQuota['state']
    }
    tracked: boolean
    stats?: Stats
}

export type MetricsIssue = 'disabled' | 'timeout' | 'connection' | 'unavailable'

export interface Overview {
    metricsIssue?: MetricsIssue
    channels: Channel[]
    asOf: string
    metricsAvailable: boolean
    loadAvailable: boolean
}

export interface MonitoringEvent {
    at: number
    kind: string
    executionId?: string
    traceId?: string
    channelId: number
    previousId?: number
    status?: number
    attempt?: number
    durationMs?: number
    result: string
}

export interface ChannelDetail {
    logsDisabled?: boolean
    metricsIssue?: MetricsIssue
    trend: { at: number; stats: Stats }[] | null
    attempts: MonitoringEvent[] | null
    refreshes: MonitoringEvent[] | null
    requests: {
        at: string
        executionId: string
        model: string
        status: number
        latencyMs: number
        failovers: number
    }[] | null
    quota?: AccountQuota
    monitorOnly: boolean
}

export interface ModelPerformance extends CacheStats {
    model: string
    requests: number
    successful: number
    firstMs: number | null
    latencyMs: number
    output: number
    switches: number
}

export function useMonitoring<T>(path: string, period: string, enabled = true) {
    return useQuery({
        queryKey: ['monitoring', path, period],
        queryFn: async ({ signal }) => {
            const response = await apiClient.get<ApiResponse<T>>('/admin/monitoring/' + path, {
                params: { period }, signal,
            })
            return response.data.data
        },
        enabled,
        staleTime: 10000,
        refetchInterval: path === 'live' ? 10000 : path === 'alerts' ? 30000 : period === '7d' ? 120000 : 30000,
        retry: false,
    })
}

export interface LiveMetrics {
    asOf: string
    rpm: number | null
    inFlight: number | null
    input: number | null
    output: number | null
}

export interface RuntimeSummary {
    metricsIssue?: MetricsIssue
    asOf: string
    stepSeconds: number
    totals: Stats | null
    trend: { at: number; stats: Stats }[] | null
}

export interface AlertRule {
    name: string
    summary: string
    severity: string
    state: 'firing' | 'pending' | 'inactive'
    health: string
    holdSeconds: number
    lastEvaluation: string
}

export interface AlertRecord {
    name: string
    severity: string
    state: 'pending' | 'firing' | 'resolved'
    since: string
    until?: string
    clipped?: boolean
    target: {
        channel?: string
        provider?: string
        instance?: string
        system?: string
        source?: string
        task?: string
    }
}

export interface AlertReport {
    metricsIssue?: MetricsIssue
    asOf: string
    stepSeconds: number
    rules: AlertRule[] | null
    active: AlertRecord[] | null
    resolved: AlertRecord[] | null
}

export interface Generation {
    traceId: string
    executionId: string
    at: number
    transport: string
    model?: string
    attempts: number
    result: string
    reason: string
    durationMs: number
    background: boolean
}

export interface Stage {
    name: string
    offsetMs: number
    durationMs: number
    headersMs?: number
    result?: string
    channel?: number
    attempt?: number
    status?: number
    kind?: string
}

export interface Timeline extends Generation {
    firstMs?: number
    stages: Stage[]
}

export interface TraceList {
    disabled?: boolean
    available: boolean
    rows: Generation[] | null
}

export interface TraceDetail {
    disabled?: boolean
    available: boolean
    timeline: Timeline | null
}
