import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import {
    Activity,
    AlertCircle,
    CheckCircle2,
    Clock,
    Globe,
    KeyRound,
    Power,
    PowerOff,
    RefreshCw,
    Server,
    ShieldAlert,
    X,
} from 'lucide-react'
import { toast } from 'sonner'

import { oauthProvidersApi, providerApi } from '@/api'
import { AnthropicOAuthPanel } from '@/components/AnthropicOAuthPanel'
import { OpenAIOAuthPanel } from '@/components/OpenAIOAuthPanel'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { cn } from '@/lib/utils'
import type {
    BatchProbeResult,
    BatchRefreshResult,
    Provider,
    ProviderOAuthStatus,
} from '@/types'

type HealthCategory = 'active' | 'expiring' | 'attention' | 'unbound'
type StatusFilter = 'all' | 'active' | 'expiring' | 'attention' | 'unbound' | 'issues'

const EXPIRING_WINDOW_MS = 24 * 60 * 60 * 1000

function getErrorMessage(err: unknown, fallback: string): string {
    if (isAxiosError<{ error?: string; msg?: string }>(err)) {
        return err.response?.data?.msg || err.response?.data?.error || fallback
    }
    return fallback
}

function classifyProvider(p: Provider, nowMs: number): HealthCategory {
    const st = p.oauth
    if (!st?.connected) return 'unbound'
    const expMs = st.expiresAt ? new Date(st.expiresAt).getTime() : NaN
    const isExpired = !Number.isNaN(expMs) && expMs <= nowMs
    if (st.status === 'error' || st.status === 'expired' || isExpired || st.isolated) {
        return 'attention'
    }
    if (!Number.isNaN(expMs) && expMs - nowMs <= EXPIRING_WINDOW_MS) {
        return 'expiring'
    }
    return 'active'
}

function formatShortCountdown(iso: string | undefined, nowMs: number): string | null {
    if (!iso) return null
    const target = new Date(iso).getTime()
    if (Number.isNaN(target)) return null
    const diffMs = target - nowMs
    if (diffMs <= 0) return null
    const totalSeconds = Math.ceil(diffMs / 1000)
    if (totalSeconds < 60) return `${totalSeconds} 秒`
    const minutes = Math.floor(totalSeconds / 60)
    const seconds = totalSeconds % 60
    if (minutes < 60) {
        return seconds > 0 ? `${minutes} 分 ${seconds} 秒` : `${minutes} 分钟`
    }
    const hours = Math.floor(minutes / 60)
    const remMin = minutes % 60
    return remMin > 0 ? `${hours} 小时 ${remMin} 分` : `${hours} 小时`
}

function formatRemaining(
    iso: string | undefined,
    nowMs: number,
): { text: string; tone: 'ok' | 'warn' | 'err' | 'muted' } {
    if (!iso) return { text: '未设置', tone: 'muted' }
    const target = new Date(iso).getTime()
    if (Number.isNaN(target)) return { text: '未知', tone: 'muted' }
    const diff = target - nowMs
    const absMinutes = Math.floor(Math.abs(diff) / 60000)
    const days = Math.floor(absMinutes / (60 * 24))
    const hours = Math.floor((absMinutes % (60 * 24)) / 60)
    const minutes = absMinutes % 60

    const span =
        days > 0
            ? `${days} 天 ${hours} 小时`
            : hours > 0
              ? `${hours} 小时 ${minutes} 分钟`
              : `${Math.max(minutes, 1)} 分钟`

    if (diff <= 0) return { text: `已过期 ${span}`, tone: 'err' }
    if (diff <= EXPIRING_WINDOW_MS) return { text: `剩余 ${span}`, tone: 'warn' }
    return { text: `剩余 ${span}`, tone: 'ok' }
}

function formatDateTime(iso?: string): string {
    if (!iso) return '—'
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString('zh-CN', { hour12: false })
}

function formatInterval(seconds?: number): string {
    if (!seconds || seconds <= 0) return '未配置'
    if (seconds >= 3600) return `每 ${Math.round(seconds / 3600)} 小时`
    if (seconds >= 60) return `每 ${Math.round(seconds / 60)} 分钟`
    return `每 ${seconds} 秒`
}

function maskProxyDisplay(raw?: string): string {
    if (!raw) return ''
    try {
        const u = new URL(raw)
        if (u.password) u.password = '****'
        return u.toString().replace(/\/$/, '')
    } catch {
        return raw.replace(/:\/\/([^:@/]+):([^@/]+)@/, '://$1:****@')
    }
}

function authMethodLabel(method?: string): string {
    switch (method) {
        case 'setup_token':
            return 'setup-token'
        case 'import':
            return 'JSON 导入'
        case 'pkce':
            return 'PKCE'
        default:
            return method || 'OAuth'
    }
}

export function OAuthCredentials() {
    const queryClient = useQueryClient()
    const [vendorFilter, setVendorFilter] = useState<'all' | 'openai' | 'anthropic'>('all')
    const [statusFilter, setStatusFilter] = useState<StatusFilter>('all')
    const [search, setSearch] = useState('')
    const [selectedIds, setSelectedIds] = useState<number[]>([])
    const [managingProvider, setManagingProvider] = useState<Provider | null>(null)
    const [rowRefreshingId, setRowRefreshingId] = useState<number | null>(null)
    const [rowProbingId, setRowProbingId] = useState<number | null>(null)
    const [rowTogglingId, setRowTogglingId] = useState<number | null>(null)
    const [lastRefreshReport, setLastRefreshReport] = useState<BatchRefreshResult | null>(null)
    const [lastProbeReport, setLastProbeReport] = useState<BatchProbeResult | null>(null)
    const [nowMs, setNowMs] = useState(() => Date.now())

    useEffect(() => {
        const timer = window.setInterval(() => setNowMs(Date.now()), 60_000)
        return () => window.clearInterval(timer)
    }, [])

    const { data, isLoading, isFetching, refetch } = useQuery({
        queryKey: ['oauth-providers'],
        queryFn: oauthProvidersApi.overview,
    })

    const invalidateAll = () => {
        queryClient.invalidateQueries({ queryKey: ['oauth-providers'] })
        queryClient.invalidateQueries({ queryKey: ['providers'] })
    }

    const batchRefreshMutation = useMutation({
        mutationFn: oauthProvidersApi.batchRefresh,
        onSuccess: (res) => {
            setLastProbeReport(null)
            setLastRefreshReport(res)
            invalidateAll()
            toast.success(
                `批量刷新完成：成功 ${res.refreshed}，跳过 ${res.skipped}，失败 ${res.failed}`,
            )
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '批量刷新失败'))
        },
    })

    const batchProbeMutation = useMutation({
        mutationFn: oauthProvidersApi.batchProbe,
        onSuccess: (res) => {
            setLastRefreshReport(null)
            setLastProbeReport(res)
            invalidateAll()
            toast.success(
                `连通性探测完成：正常 ${res.ok}，跳过 ${res.skipped}，失败 ${res.failed}`,
            )
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '批量探测失败'))
        },
    })

    const batchEnabledMutation = useMutation({
        mutationFn: ({ ids, enabled }: { ids: number[]; enabled: boolean }) =>
            oauthProvidersApi.batchSetEnabled(ids, enabled),
        onSuccess: (res) => {
            setSelectedIds([])
            invalidateAll()
            toast.success(
                `已${res.enabled ? '启用' : '禁用'} ${res.updated} 个订阅渠道`,
            )
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '批量更新渠道状态失败'))
        },
    })

    const rowRefreshMutation = useMutation({
        mutationFn: (p: Provider) =>
            p.type === 'anthropic'
                ? providerApi.refreshAnthropicOAuth(p.id)
                : providerApi.refreshOpenAIOAuth(p.id),
        onMutate: (p) => setRowRefreshingId(p.id),
        onSuccess: (_, p) => {
            invalidateAll()
            toast.success(`已刷新「${p.name}」的 OAuth 令牌`)
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '刷新令牌失败'))
        },
        onSettled: () => setRowRefreshingId(null),
    })

    const rowProbeMutation = useMutation({
        mutationFn: (p: Provider) => oauthProvidersApi.batchProbe([p.id]),
        onMutate: (p) => setRowProbingId(p.id),
        onSuccess: (res) => {
            const first = res.items[0]
            if (first?.outcome === 'ok') {
                toast.success(
                    `「${first.providerName}」连通正常（${first.modelCount} 个模型，${first.latencyMs}ms）`,
                )
            } else if (first) {
                toast.error(`「${first.providerName}」探测失败：${first.message || '请检查代理或令牌'}`)
            }
            setLastRefreshReport(null)
            setLastProbeReport(res)
            invalidateAll()
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '探测失败'))
        },
        onSettled: () => setRowProbingId(null),
    })

    const rowToggleMutation = useMutation({
        mutationFn: ({ id, enabled }: { id: number; enabled: boolean }) =>
            oauthProvidersApi.batchSetEnabled([id], enabled),
        onMutate: ({ id }) => setRowTogglingId(id),
        onSuccess: (res) => {
            invalidateAll()
            toast.success(res.enabled ? '渠道已启用' : '渠道已禁用')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '切换启用状态失败'))
        },
        onSettled: () => setRowTogglingId(null),
    })

    const items = useMemo(() => data?.items ?? [], [data?.items])
    const summary = data?.summary ?? {
        total: 0,
        connected: 0,
        active: 0,
        expiringSoon: 0,
        attention: 0,
        unbound: 0,
    }
    const job = data?.job

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return items.filter((p) => {
            if (vendorFilter !== 'all' && p.type !== vendorFilter) return false
            const cat = classifyProvider(p, nowMs)
            if (statusFilter === 'issues') {
                if (cat !== 'attention' && cat !== 'unbound') return false
            } else if (statusFilter !== 'all' && cat !== statusFilter) {
                return false
            }
            if (!q) return true
            return `${p.name} ${p.type} ${p.baseURL} ${p.oauth?.email || ''} ${p.oauth?.accountId || ''}`
                .toLowerCase()
                .includes(q)
        })
    }, [items, vendorFilter, statusFilter, search, nowMs])

    const validSelectedIds = useMemo(() => {
        const existing = new Set(items.map((p) => p.id))
        return selectedIds.filter((id) => existing.has(id))
    }, [items, selectedIds])

    const selectedSet = useMemo(() => new Set(validSelectedIds), [validSelectedIds])
    const visibleIds = useMemo(() => filtered.map((p) => p.id), [filtered])
    const allVisibleSelected =
        visibleIds.length > 0 && visibleIds.every((id) => selectedSet.has(id))

    const abnormalIds = useMemo(() => {
        return items
            .filter((p) => {
                const c = classifyProvider(p, nowMs)
                return c === 'attention' || c === 'unbound'
            })
            .map((p) => p.id)
    }, [items, nowMs])

    const openaiCount = items.filter((p) => p.type === 'openai').length
    const anthropicCount = items.filter((p) => p.type === 'anthropic').length

    const toggleSelectAllVisible = (checked: boolean) => {
        if (checked) {
            setSelectedIds([...new Set([...validSelectedIds, ...visibleIds])])
        } else {
            const visibleSet = new Set(visibleIds)
            setSelectedIds(validSelectedIds.filter((id) => !visibleSet.has(id)))
        }
    }

    const toggleRow = (id: number, checked: boolean) => {
        if (checked) {
            setSelectedIds([...new Set([...validSelectedIds, id])])
        } else {
            setSelectedIds(validSelectedIds.filter((v) => v !== id))
        }
    }

    const handleModalOAuthChange = (nextStatus: ProviderOAuthStatus) => {
        setManagingProvider((prev) => (prev ? { ...prev, oauth: nextStatus } : null))
        invalidateAll()
    }

    const batchBusy =
        batchRefreshMutation.isPending ||
        batchProbeMutation.isPending ||
        batchEnabledMutation.isPending

    return (
        <div className="space-y-5">
            <PageHeader
                title="OAuth 凭据管理"
                description="集中监控 ChatGPT 与 Claude 订阅令牌生命周期、异常诊断与端到端连通性，支持批量刷新与启停。"
                actions={
                    <>
                        <Button
                            variant="surface"
                            disabled={batchBusy || items.length === 0}
                            onClick={() => batchProbeMutation.mutate(undefined)}
                        >
                            <Activity
                                className={batchProbeMutation.isPending ? 'animate-pulse' : undefined}
                            />
                            {batchProbeMutation.isPending ? '探测中…' : '全量连通探测'}
                        </Button>
                        <Button
                            variant="light"
                            disabled={batchBusy || items.length === 0}
                            onClick={() =>
                                batchRefreshMutation.mutate({
                                    mode: 'expiring',
                                    expiringHours: 24,
                                })
                            }
                        >
                            <RefreshCw
                                className={batchRefreshMutation.isPending ? 'animate-spin' : undefined}
                            />
                            {batchRefreshMutation.isPending ? '刷新中…' : '刷新临期与异常'}
                        </Button>
                        <Button asChild>
                            <Link to="/providers">
                                <Server />
                                提供商管理
                            </Link>
                        </Button>
                    </>
                }
            />

            {/* Health Summary Cards */}
            <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <button
                    type="button"
                    onClick={() => setStatusFilter('all')}
                    className={cn(
                        'rounded-[16px] bg-surface p-4 text-left shadow-card transition-all hover:bg-surface-2/60',
                        statusFilter === 'all' && 'ring-1.5 ring-acc',
                    )}
                >
                    <div className="flex items-center justify-between">
                        <span className="text-[12.5px] font-medium text-tx-2">全部订阅渠道</span>
                        <span className="flex h-7 w-7 items-center justify-center rounded-[9px] bg-acc-soft text-acc">
                            <KeyRound className="h-3.5 w-3.5" />
                        </span>
                    </div>
                    <div className="mt-2 font-mono text-[24px] font-bold text-tx tabular-nums">
                        {summary.total}
                    </div>
                    <div className="mt-1 text-[11.5px] text-tx-3">
                        已绑定 {summary.connected} · 待授权 {summary.unbound}
                    </div>
                </button>

                <button
                    type="button"
                    onClick={() => setStatusFilter(statusFilter === 'active' ? 'all' : 'active')}
                    className={cn(
                        'rounded-[16px] bg-surface p-4 text-left shadow-card transition-all hover:bg-surface-2/60',
                        statusFilter === 'active' && 'ring-1.5 ring-ok',
                    )}
                >
                    <div className="flex items-center justify-between">
                        <span className="text-[12.5px] font-medium text-tx-2">活跃正常</span>
                        <span className="flex h-7 w-7 items-center justify-center rounded-[9px] bg-ok-soft text-ok">
                            <CheckCircle2 className="h-3.5 w-3.5" />
                        </span>
                    </div>
                    <div className="mt-2 font-mono text-[24px] font-bold text-ok tabular-nums">
                        {summary.active}
                    </div>
                    <div className="mt-1 text-[11.5px] text-tx-3">令牌有效且超过 24 小时</div>
                </button>

                <button
                    type="button"
                    onClick={() =>
                        setStatusFilter(statusFilter === 'expiring' ? 'all' : 'expiring')
                    }
                    className={cn(
                        'rounded-[16px] bg-surface p-4 text-left shadow-card transition-all hover:bg-surface-2/60',
                        statusFilter === 'expiring' && 'ring-1.5 ring-warn',
                    )}
                >
                    <div className="flex items-center justify-between">
                        <span className="text-[12.5px] font-medium text-tx-2">24h 内临期</span>
                        <span className="flex h-7 w-7 items-center justify-center rounded-[9px] bg-warn-soft text-warn">
                            <Clock className="h-3.5 w-3.5" />
                        </span>
                    </div>
                    <div className="mt-2 font-mono text-[24px] font-bold text-warn tabular-nums">
                        {summary.expiringSoon}
                    </div>
                    <div className="mt-1 text-[11.5px] text-tx-3">即将到期，可自动或手动预刷新</div>
                </button>

                <button
                    type="button"
                    onClick={() => setStatusFilter(statusFilter === 'issues' ? 'all' : 'issues')}
                    className={cn(
                        'rounded-[16px] bg-surface p-4 text-left shadow-card transition-all hover:bg-surface-2/60',
                        statusFilter === 'issues' && 'ring-1.5 ring-err',
                    )}
                >
                    <div className="flex items-center justify-between">
                        <span className="text-[12.5px] font-medium text-tx-2">异常 / 待授权</span>
                        <span className="flex h-7 w-7 items-center justify-center rounded-[9px] bg-err-soft text-err">
                            <ShieldAlert className="h-3.5 w-3.5" />
                        </span>
                    </div>
                    <div className="mt-2 font-mono text-[24px] font-bold text-err tabular-nums">
                        {summary.attention + summary.unbound}
                    </div>
                    <div className="mt-1 text-[11.5px] text-tx-3">
                        失效/报错 {summary.attention} · 待授权 {summary.unbound}
                    </div>
                </button>
            </div>

            {/* Background Auto-Refresh Job Strip */}
            {job && (
                <div className="flex flex-wrap items-center justify-between gap-2 rounded-[14px] bg-surface px-4 py-2.5 text-[12px] text-tx-2 shadow-item">
                    <div className="flex flex-wrap items-center gap-2">
                        <Badge variant={job.enabled ? 'ok' : 'neutral'} dot>
                            {job.enabled ? '后台预刷新运行中' : '后台预刷新已关闭'}
                        </Badge>
                        <span>巡检周期：{formatInterval(job.intervalSeconds)}</span>
                        <span className="text-tx-3">·</span>
                        <span>上次巡检：{formatDateTime(job.lastRunAt)}</span>
                        {job.lastRunAt && (
                            <>
                                <span className="text-tx-3">·</span>
                                <span>
                                    检查 {job.lastChecked} / 刷新 {job.lastRefreshed}
                                    {job.lastFailed > 0 ? ` / 失败 ${job.lastFailed}` : ''}
                                </span>
                            </>
                        )}
                    </div>
                    <Button
                        type="button"
                        size="sm"
                        variant="plain"
                        disabled={isFetching}
                        onClick={() => refetch()}
                    >
                        <RefreshCw className={isFetching ? 'animate-spin' : undefined} />
                        刷新状态
                    </Button>
                </div>
            )}

            {/* Batch Refresh Report */}
            {lastRefreshReport && (
                <Alert
                    variant={
                        lastRefreshReport.failed > 0
                            ? 'warn'
                            : lastRefreshReport.refreshed > 0
                              ? 'success'
                              : 'info'
                    }
                >
                    <RefreshCw />
                    <AlertDescription>
                        <div className="flex items-start justify-between gap-2">
                            <div>
                                <AlertTitle>
                                    批量刷新结果：成功 {lastRefreshReport.refreshed} · 跳过{' '}
                                    {lastRefreshReport.skipped} · 失败 {lastRefreshReport.failed}
                                </AlertTitle>
                                <div className="mt-1.5 space-y-1 text-[12px]">
                                    {lastRefreshReport.items.map((it) => (
                                        <div
                                            key={it.providerId}
                                            className="flex flex-wrap items-center gap-2"
                                        >
                                            <span className="font-semibold text-tx">
                                                {it.providerName}
                                            </span>
                                            <Badge
                                                variant={
                                                    it.outcome === 'refreshed'
                                                        ? 'ok'
                                                        : it.outcome === 'skipped'
                                                          ? 'neutral'
                                                          : 'err'
                                                }
                                            >
                                                {it.outcome === 'refreshed'
                                                    ? '已刷新'
                                                    : it.outcome === 'skipped'
                                                      ? '跳过'
                                                      : '失败'}
                                            </Badge>
                                            {it.message && (
                                                <span className="text-tx-2">{it.message}</span>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            </div>
                            <button
                                type="button"
                                aria-label="关闭刷新报告"
                                onClick={() => setLastRefreshReport(null)}
                                className="rounded-[6px] p-1 text-tx-3 hover:bg-surface-2 hover:text-tx"
                            >
                                <X className="h-3.5 w-3.5" />
                            </button>
                        </div>
                    </AlertDescription>
                </Alert>
            )}

            {/* Batch Probe Report */}
            {lastProbeReport && (
                <Alert variant={lastProbeReport.failed > 0 ? 'warn' : 'success'}>
                    <Activity />
                    <AlertDescription>
                        <div className="flex items-start justify-between gap-2">
                            <div>
                                <AlertTitle>
                                    连通性探测结果：正常 {lastProbeReport.ok} · 跳过{' '}
                                    {lastProbeReport.skipped} · 失败 {lastProbeReport.failed}
                                </AlertTitle>
                                <div className="mt-1.5 space-y-1 text-[12px]">
                                    {lastProbeReport.items.map((it) => (
                                        <div
                                            key={it.providerId}
                                            className="flex flex-wrap items-center gap-2"
                                        >
                                            <span className="font-semibold text-tx">
                                                {it.providerName}
                                            </span>
                                            <Badge
                                                variant={
                                                    it.outcome === 'ok'
                                                        ? 'ok'
                                                        : it.outcome === 'skipped'
                                                          ? 'neutral'
                                                          : 'err'
                                                }
                                            >
                                                {it.outcome === 'ok'
                                                    ? `正常 (${it.modelCount} 模型 · ${it.latencyMs}ms)`
                                                    : it.outcome === 'skipped'
                                                      ? '跳过'
                                                      : `失败 (${it.latencyMs}ms)`}
                                            </Badge>
                                            {it.outcome !== 'ok' && it.message && (
                                                <span className="text-tx-2">{it.message}</span>
                                            )}
                                        </div>
                                    ))}
                                </div>
                            </div>
                            <button
                                type="button"
                                aria-label="关闭探测报告"
                                onClick={() => setLastProbeReport(null)}
                                className="rounded-[6px] p-1 text-tx-3 hover:bg-surface-2 hover:text-tx"
                            >
                                <X className="h-3.5 w-3.5" />
                            </button>
                        </div>
                    </AlertDescription>
                </Alert>
            )}

            {/* Main Credentials Table */}
            <Card className="overflow-hidden">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-3.5">
                    <div className="flex flex-wrap items-center gap-2.5">
                        <SegmentedControl
                            ariaLabel="按厂商筛选"
                            value={vendorFilter}
                            onChange={setVendorFilter}
                            options={[
                                { value: 'all', label: '全部', badge: items.length },
                                { value: 'openai', label: 'OpenAI', badge: openaiCount },
                                { value: 'anthropic', label: 'Claude', badge: anthropicCount },
                            ]}
                        />
                        {abnormalIds.length > 0 && (
                            <Button
                                type="button"
                                size="sm"
                                variant="destructiveSoft"
                                onClick={() => setSelectedIds(abnormalIds)}
                            >
                                勾选全部异常 ({abnormalIds.length})
                            </Button>
                        )}
                    </div>
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder="搜索渠道名、邮箱或 Account ID…"
                        wrapperClassName="w-full sm:w-64"
                    />
                </div>

                {/* Selection Bulk Action Bar */}
                {validSelectedIds.length > 0 && (
                    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-acc-soft/50 px-5 py-2.5">
                        <span className="text-[12.5px] font-semibold text-tx">
                            已选择 {validSelectedIds.length} 个订阅渠道
                        </span>
                        <div className="flex flex-wrap items-center gap-1.5">
                            <Button
                                type="button"
                                size="sm"
                                variant="surface"
                                disabled={batchBusy}
                                onClick={() =>
                                    batchRefreshMutation.mutate({
                                        providerIds: validSelectedIds,
                                        mode: 'force',
                                    })
                                }
                            >
                                <RefreshCw
                                    className={
                                        batchRefreshMutation.isPending ? 'animate-spin' : undefined
                                    }
                                />
                                强制刷新
                            </Button>
                            <Button
                                type="button"
                                size="sm"
                                variant="surface"
                                disabled={batchBusy}
                                onClick={() => batchProbeMutation.mutate(validSelectedIds)}
                            >
                                <Activity />
                                连通性探测
                            </Button>
                            <Button
                                type="button"
                                size="sm"
                                variant="surface"
                                disabled={batchBusy}
                                onClick={() =>
                                    batchEnabledMutation.mutate({
                                        ids: validSelectedIds,
                                        enabled: true,
                                    })
                                }
                            >
                                <Power />
                                批量启用
                            </Button>
                            <Button
                                type="button"
                                size="sm"
                                variant="destructiveSoft"
                                disabled={batchBusy}
                                onClick={() =>
                                    batchEnabledMutation.mutate({
                                        ids: validSelectedIds,
                                        enabled: false,
                                    })
                                }
                            >
                                <PowerOff />
                                批量禁用
                            </Button>
                            <Button
                                type="button"
                                size="sm"
                                variant="plain"
                                onClick={() => setSelectedIds([])}
                            >
                                取消勾选
                            </Button>
                        </div>
                    </div>
                )}

                {isLoading ? (
                    <LoadingState />
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<KeyRound className="h-5 w-5" />}
                        title={items.length ? '没有匹配的 OAuth 订阅渠道' : '还没有配置 OAuth 订阅渠道'}
                        description={
                            items.length
                                ? '尝试切换筛选条件或清空搜索关键词。'
                                : '前往「提供商管理」添加 OpenAI 或 Anthropic 渠道并选择订阅 OAuth 登录方式。'
                        }
                        action={
                            !items.length && (
                                <Button asChild>
                                    <Link to="/providers">
                                        <Server />
                                        前往添加订阅渠道
                                    </Link>
                                </Button>
                            )
                        }
                    />
                ) : (
                    <Table>
                        <TableHeader>
                            <TableRow>
                                <TableHead className="w-10">
                                    <Checkbox
                                        checked={allVisibleSelected}
                                        onCheckedChange={toggleSelectAllVisible}
                                        aria-label="全选当前列表"
                                    />
                                </TableHead>
                                <TableHead>订阅渠道</TableHead>
                                <TableHead>厂商与账号</TableHead>
                                <TableHead>有效期与刷新</TableHead>
                                <TableHead>凭据状态</TableHead>
                                <TableHead>启用</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {filtered.map((provider) => {
                                const st = provider.oauth
                                const connected = Boolean(st?.connected)
                                const cat = classifyProvider(provider, nowMs)
                                const remaining = formatRemaining(st?.expiresAt, nowMs)
                                const cooldownRemaining = formatShortCountdown(
                                    st?.cooldownUntil,
                                    nowMs,
                                )
                                const backoffRemaining = formatShortCountdown(
                                    st?.nextRefreshAfter,
                                    nowMs,
                                )
                                const canRefresh =
                                    connected &&
                                    st?.authMethod !== 'setup_token' &&
                                    st?.hasRefreshToken !== false

                                const statusVariant =
                                    cat === 'active'
                                        ? 'ok'
                                        : cat === 'expiring' || cat === 'unbound'
                                          ? 'warn'
                                          : 'err'
                                const statusText =
                                    cat === 'active'
                                        ? '已授权'
                                        : cat === 'expiring'
                                          ? '24h 临期'
                                          : cat === 'unbound'
                                            ? '待授权'
                                            : st?.status === 'error'
                                              ? '刷新异常'
                                              : st?.isolated
                                                ? '路由已隔离'
                                                : '已过期'

                                return (
                                    <TableRow key={provider.id}>
                                        <TableCell>
                                            <Checkbox
                                                checked={selectedSet.has(provider.id)}
                                                onCheckedChange={(checked) =>
                                                    toggleRow(provider.id, checked)
                                                }
                                                aria-label={`选择 ${provider.name}`}
                                            />
                                        </TableCell>
                                        <TableCell>
                                            <div className="flex items-center gap-3">
                                                <Monogram
                                                    text={provider.name}
                                                    tone={
                                                        provider.type === 'anthropic'
                                                            ? 'warn'
                                                            : 'accent'
                                                    }
                                                    dot={provider.enabled ? 'ok' : 'neutral'}
                                                />
                                                <div className="min-w-0">
                                                    <div className="flex items-center gap-1.5 font-semibold text-tx">
                                                        <span className="truncate">
                                                            {provider.name}
                                                        </span>
                                                        {provider.isDefault && (
                                                            <Badge variant="accent">默认</Badge>
                                                        )}
                                                    </div>
                                                    <div
                                                        className="max-w-[210px] truncate font-mono text-[11.5px] text-tx-3"
                                                        title={provider.baseURL}
                                                    >
                                                        {provider.baseURL}
                                                    </div>
                                                    {provider.proxyMode === 'custom' &&
                                                        provider.proxyURL && (
                                                            <div
                                                                className="mt-0.5 flex items-center gap-1 text-[11px] text-acc"
                                                                title={`独立代理：${maskProxyDisplay(provider.proxyURL)}`}
                                                            >
                                                                <Globe className="h-3 w-3 shrink-0" />
                                                                <span className="max-w-[190px] truncate font-mono">
                                                                    {maskProxyDisplay(
                                                                        provider.proxyURL,
                                                                    )}
                                                                </span>
                                                            </div>
                                                        )}
                                                    {provider.proxyMode === 'direct' && (
                                                        <div className="mt-0.5 text-[11px] text-tx-3">
                                                            代理：强制直连
                                                        </div>
                                                    )}
                                                </div>
                                            </div>
                                        </TableCell>
                                        <TableCell>
                                            <div className="space-y-1">
                                                <div className="flex flex-wrap items-center gap-1.5">
                                                    <Badge
                                                        variant={
                                                            provider.type === 'anthropic'
                                                                ? 'warn'
                                                                : 'accent'
                                                        }
                                                    >
                                                        {provider.type === 'anthropic'
                                                            ? 'Claude'
                                                            : 'OpenAI'}
                                                    </Badge>
                                                    {st?.planType && (
                                                        <Badge variant="outline">
                                                            {st.planType.toUpperCase()}
                                                        </Badge>
                                                    )}
                                                    {connected && (
                                                        <Badge variant="neutral">
                                                            {authMethodLabel(st?.authMethod)}
                                                        </Badge>
                                                    )}
                                                </div>
                                                <div className="text-[12px] text-tx-2">
                                                    {st?.email ||
                                                        (connected ? '已绑定订阅账号' : '未绑定账号')}
                                                </div>
                                            </div>
                                        </TableCell>
                                        <TableCell>
                                            {connected ? (
                                                <div className="space-y-0.5 text-[12px] tabular-nums">
                                                    <div
                                                        className={cn(
                                                            'font-medium',
                                                            remaining.tone === 'ok' && 'text-ok',
                                                            remaining.tone === 'warn' && 'text-warn',
                                                            remaining.tone === 'err' && 'text-err',
                                                            remaining.tone === 'muted' && 'text-tx-3',
                                                        )}
                                                    >
                                                        {remaining.text}
                                                    </div>
                                                    <div className="text-[11px] text-tx-3">
                                                        到期：{formatDateTime(st?.expiresAt)}
                                                    </div>
                                                    {st?.lastRefreshedAt && (
                                                        <div className="text-[11px] text-tx-3">
                                                            上次更新：
                                                            {formatDateTime(st.lastRefreshedAt)}
                                                        </div>
                                                    )}
                                                </div>
                                            ) : (
                                                <span className="text-[12px] text-tx-3">—</span>
                                            )}
                                        </TableCell>
                                        <TableCell>
                                            <div className="max-w-[260px] space-y-1">
                                                <div className="flex flex-wrap items-center gap-1.5">
                                                    <Badge variant={statusVariant} dot>
                                                        {statusText}
                                                    </Badge>
                                                    {st?.isolated && (
                                                        <Badge
                                                            variant="err"
                                                            title={st.isolatedReason}
                                                        >
                                                            已隔离
                                                        </Badge>
                                                    )}
                                                    {cooldownRemaining && (
                                                        <Badge
                                                            variant="warn"
                                                            title={st?.cooldownReason}
                                                        >
                                                            冷却 {cooldownRemaining}
                                                        </Badge>
                                                    )}
                                                </div>
                                                {backoffRemaining && (
                                                    <div className="text-[11px] text-warn">
                                                        刷新退避中（第 {st?.retryCount ?? 1} 次）·{' '}
                                                        {backoffRemaining} 后重试
                                                    </div>
                                                )}
                                                {st?.cooldownReason && cooldownRemaining && (
                                                    <div className="text-[11px] text-tx-3">
                                                        {st.cooldownReason}
                                                    </div>
                                                )}
                                                {(st?.lastError || st?.isolatedReason) && (
                                                    <div
                                                        className="flex items-start gap-1 text-[11.5px] leading-snug text-err"
                                                        title={st.lastError || st.isolatedReason}
                                                    >
                                                        <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                                                        <span className="line-clamp-2 break-all">
                                                            {st.lastError || st.isolatedReason}
                                                        </span>
                                                    </div>
                                                )}
                                            </div>
                                        </TableCell>
                                        <TableCell>
                                            <Switch
                                                checked={provider.enabled}
                                                disabled={rowTogglingId === provider.id}
                                                onCheckedChange={(enabled) =>
                                                    rowToggleMutation.mutate({
                                                        id: provider.id,
                                                        enabled,
                                                    })
                                                }
                                                ariaLabel={`切换 ${provider.name} 启用状态`}
                                            />
                                        </TableCell>
                                        <TableCell className="text-right">
                                            <div className="inline-flex items-center gap-1.5">
                                                {canRefresh && (
                                                    <Button
                                                        type="button"
                                                        size="sm"
                                                        variant="surface"
                                                        disabled={rowRefreshingId === provider.id}
                                                        onClick={() =>
                                                            rowRefreshMutation.mutate(provider)
                                                        }
                                                    >
                                                        <RefreshCw
                                                            className={
                                                                rowRefreshingId === provider.id
                                                                    ? 'animate-spin'
                                                                    : undefined
                                                            }
                                                        />
                                                        刷新
                                                    </Button>
                                                )}
                                                {connected && (
                                                    <Button
                                                        type="button"
                                                        size="sm"
                                                        variant="surface"
                                                        disabled={rowProbingId === provider.id}
                                                        onClick={() =>
                                                            rowProbeMutation.mutate(provider)
                                                        }
                                                    >
                                                        <Activity
                                                            className={
                                                                rowProbingId === provider.id
                                                                    ? 'animate-pulse'
                                                                    : undefined
                                                            }
                                                        />
                                                        探测
                                                    </Button>
                                                )}
                                                <Button
                                                    type="button"
                                                    size="sm"
                                                    variant="light"
                                                    onClick={() => setManagingProvider(provider)}
                                                >
                                                    <KeyRound />
                                                    {connected ? '管理授权' : '去授权'}
                                                </Button>
                                            </div>
                                        </TableCell>
                                    </TableRow>
                                )
                            })}
                        </TableBody>
                    </Table>
                )}
            </Card>

            {/* In-place OAuth Authorization Dialog */}
            <Dialog
                open={!!managingProvider}
                onClose={() => setManagingProvider(null)}
                size="lg"
                title={
                    managingProvider
                        ? `授权管理 · ${managingProvider.name}`
                        : '授权管理'
                }
                description="完成订阅账号绑定、重新授权、手动刷新或解绑；变更将自动热重载到网关路由。"
                footer={
                    <Button
                        type="button"
                        variant="plain"
                        onClick={() => setManagingProvider(null)}
                    >
                        关闭
                    </Button>
                }
            >
                {managingProvider &&
                    (managingProvider.type === 'anthropic' ? (
                        <AnthropicOAuthPanel
                            providerId={managingProvider.id}
                            status={managingProvider.oauth}
                            onStatusChange={handleModalOAuthChange}
                        />
                    ) : (
                        <OpenAIOAuthPanel
                            providerId={managingProvider.id}
                            status={managingProvider.oauth}
                            onStatusChange={handleModalOAuthChange}
                        />
                    ))}
            </Dialog>
        </div>
    )
}
