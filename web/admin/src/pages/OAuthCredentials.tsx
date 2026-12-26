import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
    Activity,
    Boxes,
    Gauge,
    KeyRound,
    Power,
    PowerOff,
    RefreshCw,
    Plus,
    Settings2,
    X,
} from 'lucide-react'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { oauthProvidersApi, providerApi } from '@/api'
import { subscriptionModelsApi, type SubscriptionChannel } from '@/api/subscriptionModels'
import { SubscriptionModelsDialog } from '@/components/SubscriptionModelsDialog'
import { AnthropicOAuthPanel } from '@/components/AnthropicOAuthPanel'
import { OpenAIOAuthPanel } from '@/components/OpenAIOAuthPanel'
import { AddSubscriptionDialog } from '@/components/AddSubscriptionDialog'
import { useTodayUsage } from '@/api/channelUsage'
import { OAuthCredentialRow } from '@/components/OAuthCredentialRow'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { classifyProvider, formatDateTime, type HealthCategory } from '@/lib/oauthStatus'
import { useQuotaRefresh } from '@/lib/useQuotaRefresh'
import { cn } from '@/lib/utils'
import type {
    AccountQuota,
    BatchProbeResult,
    BatchRefreshResult,
    Provider,
    ProviderOAuthStatus,
} from '@/types'

import './OAuthCredentials.css'

type QuotaState = AccountQuota['state'] | 'history'

function quotaStatus(account?: AccountQuota): QuotaState | undefined {
    return account?.state === 'unknown' && account.lastKnown ? 'history' : account?.state
}

function formatInterval(seconds?: number): string {
    if (!seconds || seconds <= 0) return '未配置'
    if (seconds >= 3600) return `每 ${Math.round(seconds / 3600)} 小时`
    if (seconds >= 60) return `每 ${Math.round(seconds / 60)} 分钟`
    return `每 ${seconds} 秒`
}

function StatusFilters<T extends string>({ label, options, value, onChange }: {
    label: string
    options: readonly (readonly [T, string, number, string])[]
    value: T | null
    onChange: (next: T | null) => void
}) {
    return (
        <div role="group" aria-label={label} className="flex flex-wrap items-center gap-1 text-[12px]">
            <span className="mr-1 font-medium text-tx-2">{label}</span>
            {options.map(([key, text, count, tone]) => (
                <button
                    key={key}
                    type="button"
                    aria-pressed={key === value}
                    onClick={() => onChange(key === value ? null : key)}
                    className={cn(
                        'flex items-center gap-1 rounded-lg px-1.5 py-1 transition-colors sm:gap-1.5 sm:px-2',
                        key === value ? 'bg-acc-soft text-acc ring-1 ring-inset ring-acc/50' : 'bg-surface-2 text-tx-2 hover:bg-surface-3',
                    )}
                >
                    {text}
                    <span className={cn('font-semibold tabular-nums', count ? tone : 'text-tx-3')}>{count}</span>
                </button>
            ))}
        </div>
    )
}

export function OAuthCredentials() {
    const [params, setParams] = useSearchParams()
    const channel = params.get('channel')
    const adding = params.get('create') === '1'
    const showAdd = (open: boolean) => {
        const next = new URLSearchParams(params)
        if (open) next.set('create', '1')
        else next.delete('create')
        setParams(next, { replace: true })
    }
    const [quotaFilter, setQuotaFilter] = useState<QuotaState | null>(null)
    const queryClient = useQueryClient()
    const today = useTodayUsage()
    const [vendorFilter, setVendorFilter] = useState<'all' | 'openai' | 'anthropic'>('all')
    const [statusFilter, setStatusFilter] = useState<HealthCategory | null>(null)
    const [search, setSearch] = useState('')
    const [createdId, setCreatedId] = useState<number>()
    const [pendingDisable, setPendingDisable] = useState<{ ids: number[]; hidden: number } | null>(null)
    const [selectedIds, setSelectedIds] = useState<number[]>([])
    const [managingProvider, setManagingProvider] = useState<Provider | null>(null)
    const [modelChannel, setModelChannel] = useState<SubscriptionChannel | null>(null)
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

    const { data, isLoading, isFetching, isError, refetch } = useQuery({
        queryKey: ['oauth-providers'],
        queryFn: oauthProvidersApi.overview,
    })

    const directories = useQuery({
        queryKey: ['subscription-models', 'list'],
        queryFn: ({ signal }) => subscriptionModelsApi.list(signal),
        select: rows => new Map(rows.map(row => [row.id, row])),
        refetchInterval: 60_000, retry: false,
    })

    const report = useQuery({
        queryKey: ['subscription-quotas'],
        queryFn: ({ signal }) => oauthProvidersApi.quotas(signal),
        refetchInterval: 15_000,
        retry: false,
        staleTime: 0,
    })

    const invalidateAll = () => {
        for (const key of ['subscription-models', 'key-editor-models', 'available-models']) {
            void queryClient.invalidateQueries({ queryKey: [key] })
        }
        queryClient.invalidateQueries({ queryKey: ['oauth-providers'] })
        queryClient.invalidateQueries({ queryKey: ['subscription-quotas'] })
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
            toast.error(apiErrorMessage(err, '批量刷新失败'))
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
            toast.error(apiErrorMessage(err, '批量探测失败'))
        },
    })

    const refreshModels = useMutation({
        mutationFn: async (ids: number[]) => {
            let success = 0
            for (let i = 0; i < ids.length; i += 12) {
                const res = await oauthProvidersApi.batchProbe(ids.slice(i, i + 12))
                success += res.ok
            }
            return success
        },
        onSuccess: (success, ids) => {
            const message = '模型同步成功 ' + success + ' 个渠道，共 ' + ids.length + ' 个'
            if (success === ids.length) toast.success(message)
            else toast.warning(message + '，请查看各渠道的模型状态')
        },
        onError: () => toast.error('部分模型未能同步，保留上次结果'),
        onSettled: invalidateAll,
    })
    const batchEnabledMutation = useMutation({
        mutationFn: ({ ids, enabled }: { ids: number[]; enabled: boolean }) =>
            oauthProvidersApi.batchSetEnabled(ids, enabled),
        onSuccess: (res) => {
            setPendingDisable(null)
            setSelectedIds([])
            invalidateAll()
            toast.success(
                `已${res.enabled ? '启用' : '禁用'} ${res.updated} 个订阅渠道`,
            )
        },
        onError: (err) => {
            toast.error(apiErrorMessage(err, '批量更新渠道状态失败'))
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
            toast.error(apiErrorMessage(err, '刷新令牌失败'))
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
            toast.error(apiErrorMessage(err, '探测失败'))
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
            toast.error(apiErrorMessage(err, '切换启用状态失败'))
        },
        onSettled: () => setRowTogglingId(null),
    })

    const items = useMemo(() => {
        const rows = data?.items ?? []
        const created = rows.find((row) => row.id === createdId)
        return created ? [created, ...rows.filter((row) => row.id !== createdId)] : rows
    }, [data?.items, createdId])
    const job = data?.job
    const quotas = report.data
    const byChannel = useMemo(() => {
        const result = new Map<number, AccountQuota>()
        for (const account of quotas?.accounts ?? []) {
            for (const id of account.channels) result.set(id, account)
        }
        return result
    }, [quotas])
    const names = useMemo(() => new Map(items.map((p) => [p.id, p.name])), [items])
    const credentials = useMemo(() => items.map((p) => ({
        provider: p,
        category: classifyProvider(p, nowMs),
        quota: p.enabled && p.oauth?.connected ? byChannel.get(p.id) : undefined,
    })), [items, nowMs, byChannel])
    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return credentials.filter(({ provider: p, category, quota }) => {
            if (channel && String(p.id) !== channel) return false
            if (vendorFilter !== 'all' && p.type !== vendorFilter) return false
            if (statusFilter && category !== statusFilter) return false
            if (quotaFilter && quotaStatus(quota) !== quotaFilter) return false
            if (!q) return true
            return [p.id, p.name, p.type, p.baseURL, p.oauth?.email, p.oauth?.accountId]
                .join(' ').toLowerCase().includes(q)
        })
    }, [credentials, channel, vendorFilter, statusFilter, quotaFilter, search])

    const clearFilters = () => {
        setVendorFilter('all')
        setStatusFilter(null)
        setQuotaFilter(null)
        setSearch('')
        setParams({}, { replace: true })
    }
    const validSelectedIds = useMemo(() => selectedIds.filter((id) => names.has(id)), [names, selectedIds])
    const selectedSet = useMemo(() => new Set(validSelectedIds), [validSelectedIds])
    const visibleIds = useMemo(() => filtered.map(({ provider }) => provider.id), [filtered])
    const quotaRefresh = useQuotaRefresh(quotas?.accounts, visibleIds, validSelectedIds,
        report.isFetchedAfterMount && report.isSuccess && !report.isFetching && !adding && !quotas?.historyUnavailable)
    const selectedVisible = visibleIds.filter(id => selectedSet.has(id)).length
    const allVisibleSelected = selectedVisible > 0 && selectedVisible === visibleIds.length
    const hiddenCount = validSelectedIds.length - selectedVisible
    const abnormalIds = filtered
        .filter(({ category }) => category === 'attention' || category === 'unbound')
        .map(({ provider }) => provider.id)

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

    const modelTargets = (validSelectedIds.length ? validSelectedIds : visibleIds)
        .filter(id => directories.data?.has(id))
    const batchBusy =
        refreshModels.isPending ||
        batchRefreshMutation.isPending ||
        batchProbeMutation.isPending ||
        batchEnabledMutation.isPending

    const selectVisible = (
        <Checkbox checked={allVisibleSelected} indeterminate={selectedVisible > 0 && !allVisibleSelected} onCheckedChange={toggleSelectAllVisible}
            ariaLabel="全选当前列表" disabled={!visibleIds.length} />
    )

    return (
        <div className="space-y-2.5 sm:space-y-4">
            <PageHeader
                className="[&_h1]:tracking-normal"
                title="OAuth 凭据"
                description={data && (
                    <>
                        {items.length} 个渠道 · 已绑定 {data.summary.connected} 个
                        {quotas && ` · ${quotas.accounts.length} 个监控账号`}
                    </>
                )}
                actions={
                    <>
                        <Button
                            variant="surface"
                            className="hidden sm:inline-flex"
                            disabled={batchBusy || items.length === 0}
                            onClick={() => batchProbeMutation.mutate(undefined)}
                        >
                            <Activity
                                className={batchProbeMutation.isPending ? 'animate-pulse' : undefined}
                            />
                            {batchProbeMutation.isPending ? '探测中…' : '全量探测'}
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
                            {batchRefreshMutation.isPending ? '刷新中…' : '刷新临期及异常令牌'}
                        </Button>
                        <Button onClick={() => showAdd(true)}><Plus />添加订阅</Button>
                    </>
                }
            />

            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-line bg-surface px-4 py-2 text-[12px] text-tx-2">
                <details className="min-w-0 max-sm:w-full">
                    <summary className="cursor-pointer">
                        <span className="sm:hidden">更多操作</span>
                        <span className="hidden sm:inline">
                            {job ? (job.enabled ? '令牌预刷新已开启' : '令牌预刷新已关闭') : '任务状态'}
                            {quotas && (quotas.monitorOnly ? ' · 额度仅监控' : ' · 按额度调度')}
                            {quotas?.autoRefresh && ' · 定时查询已开启'}
                        </span>
                    </summary>
                    <div className="mt-2 space-y-1 pl-3">
                        <Button variant="surface" size="sm" className="sm:hidden"
                            disabled={batchBusy || items.length === 0}
                            onClick={() => batchProbeMutation.mutate(undefined)}>
                            <Activity />{batchProbeMutation.isPending ? '探测中…' : '全量探测'}
                        </Button>
                        {job && !job.enabled && <p className="sm:hidden">令牌预刷新已关闭</p>}
                        {job?.enabled && (
                            <p>
                                {formatInterval(job.intervalSeconds)}巡检 · 上次 {formatDateTime(job.lastRunAt)}
                                {job.lastRunAt && ` · 检查 ${job.lastChecked} · 刷新 ${job.lastRefreshed} · 失败 ${job.lastFailed}`}
                            </p>
                        )}
                        {quotas && (
                            <p>
                                {quotas.monitorOnly ? '额度不影响调度' : `${quotas.warningPercent}% 预警，耗尽后暂停分配`}
                                {quotas.autoRefresh ? ' · 定时查询已开启' : ' · 定时查询已关闭'}
                                {' · 每 15 秒同步快照，首次缺失或已重置时按需补查 · 每账号每分钟最多查询一次'}
                            </p>
                        )}
                    </div>
                </details>
                <div className="flex flex-wrap gap-1">
                    <Button variant="ghost" size="sm" asChild>
                        <Link to="/providers">提供商管理</Link>
                    </Button>
                    <Button variant="ghost" size="sm" asChild>
                        <Link to="/settings?tab=scheduler"><Settings2 />调度设置</Link>
                    </Button>
                    <Button size="sm" variant="ghost" disabled={isFetching}
                        onClick={() => { refetch(); report.refetch(); today.refetch(); directories.refetch() }}>
                        <RefreshCw className={isFetching ? 'animate-spin' : undefined} />
                        刷新列表
                    </Button>
                </div>
            </div>
            {directories.isError && (
                <div role="alert" className="flex items-center gap-2 text-xs text-warn">
                    模型状态暂不可用<Button variant="surface" size="sm" onClick={() => directories.refetch()}>重试</Button>
                </div>
            )}
            {quotas?.historyUnavailable && (
                <p role="alert" className="text-xs text-warn">暂时无法读取历史额度，当前仅显示调度缓存中的记录。</p>
            )}
            {(isError || report.isError) && (
                <div role="alert" className="flex flex-wrap items-center gap-3 text-[13px] text-err">
                    {isError ? '凭据加载失败' : '额度加载失败'}
                    {(isError ? data : quotas) && '，当前显示上次结果'}
                    <Button size="sm" variant="surface" onClick={() => isError ? refetch() : report.refetch()}>
                        重试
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
                                <div className="mt-1.5 max-h-48 space-y-1 overflow-auto break-all text-[12px]">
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
                                <div className="mt-1.5 max-h-48 space-y-1 overflow-auto break-all text-[12px]">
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
                                            {!!it.models?.length && <details className="w-full text-xs text-tx-2">
                                                <summary className="cursor-pointer text-acc">查看模型 ID</summary>
                                                <div className="mt-1 flex flex-wrap gap-1.5">
                                                    {it.models.map(id => <code className="break-all rounded-md bg-surface px-2 py-1" key={id}>{id}</code>)}
                                                </div>
                                            </details>}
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

            <Card className="credentials overflow-hidden">
                <div className="space-y-3 px-4 py-3">
                    <div className="flex flex-wrap items-center gap-2.5">
                        <SegmentedControl
                            ariaLabel="按厂商筛选"
                            value={vendorFilter}
                            onChange={setVendorFilter}
                            className="max-w-full"
                            size="sm"
                            options={[
                                { value: 'all', label: '全部', badge: items.length },
                                { value: 'openai', label: 'Codex', badge: openaiCount },
                                { value: 'anthropic', label: 'Claude', badge: anthropicCount },
                            ]}
                        />
                        <SearchInput
                            compact aria-label="搜索凭据"
                            value={search}
                            onChange={(e) => setSearch(e.target.value)}
                            onClear={() => setSearch('')}
                            placeholder="搜索渠道、邮箱或 ID"
                            wrapperClassName="min-w-0 flex-[1_1_14rem] sm:ml-auto sm:max-w-sm"
                        />
                        {channel && <Badge variant="accent">渠道 #{channel}</Badge>}
                        {filtered.length !== items.length && <span role="status" className="text-xs tabular-nums text-tx-2">匹配 {filtered.length} / {items.length}</span>}
                        {(channel || vendorFilter !== 'all' || search || statusFilter || quotaFilter) && (
                            <Button variant="ghost" size="sm" onClick={clearFilters}><X />清除筛选</Button>
                        )}
                    </div>
                    <div className="flex flex-wrap items-center gap-x-6 gap-y-1">
                        <StatusFilters<HealthCategory>
                            label="凭据"
                            value={statusFilter}
                            onChange={setStatusFilter}
                            options={[
                                ['active', '正常', credentials.filter((c) => c.category === 'active').length, 'text-ok'],
                                ['expiring', '临期', credentials.filter((c) => c.category === 'expiring').length, 'text-warn'],
                                ['attention', '异常', credentials.filter((c) => c.category === 'attention').length, 'text-err'],
                                ['unbound', '待授权', credentials.filter((c) => c.category === 'unbound').length, 'text-tx'],
                            ]}
                        />
                        {quotas && (
                            <StatusFilters<QuotaState>
                                label="额度"
                                value={quotaFilter}
                                onChange={setQuotaFilter}
                                options={[
                                    ['normal', '正常', quotas.accounts.filter((a) => a.state === 'normal').length, 'text-ok'],
                                    ['warning', '预警', quotas.accounts.filter((a) => a.state === 'warning').length, 'text-warn'],
                                    ['exhausted', '耗尽', quotas.accounts.filter((a) => a.state === 'exhausted').length, 'text-err'],
                                    ['history', '历史', quotas.accounts.filter((a) => quotaStatus(a) === 'history').length, 'text-tx-2'],
                                    ['unknown', '未知', quotas.accounts.filter((a) => quotaStatus(a) === 'unknown').length, 'text-tx'],
                                ]}
                            />
                        )}
                        <Button size="sm" variant="light" className="sm:ml-auto"
                            disabled={!modelTargets.length || batchBusy}
                            onClick={() => refreshModels.mutate(modelTargets)}>
                            <Boxes className={refreshModels.isPending ? 'animate-pulse' : undefined} />
                            {refreshModels.isPending ? '同步中…' : validSelectedIds.length ? '同步所选模型' : '批量同步模型'}
                        </Button>
                        <Button size="sm" variant="light"
                            disabled={quotaRefresh.pending || !quotaRefresh.count || batchBusy}
                            title="按订阅账号去重，仅查询支持主动查询且未处于退避中的账号"
                            onClick={quotaRefresh.refresh}>
                            <Gauge className={quotaRefresh.pending ? 'animate-pulse' : undefined} />
                            {quotaRefresh.pending ? quotaRefresh.filling ? '补查缺失额度中…' : '正在刷新额度…'
                                : (validSelectedIds.length ? '刷新所选额度' : '批量刷新额度') + '（' + quotaRefresh.count + '）'}
                        </Button>
                    </div>
                </div>
                {/* Selection Bulk Action Bar */}
                {validSelectedIds.length > 0 && (
                    <div className="flex flex-wrap items-center justify-between gap-2 border-y border-line bg-acc-soft px-4 py-3">
                        <span className="text-[12.5px] font-semibold text-tx">
                            已选 {validSelectedIds.length} 个渠道{hiddenCount > 0 && `（含 ${hiddenCount} 个隐藏渠道）`}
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
                                强制刷新令牌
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
                                onClick={() => setPendingDisable({ ids: validSelectedIds, hidden: hiddenCount })}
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
                ) : isError && !data ? null : filtered.length === 0 ? (
                    <EmptyState
                        icon={<KeyRound className="h-5 w-5" />}
                        title={items.length ? '没有匹配的 OAuth 订阅渠道' : '还没有配置 OAuth 订阅渠道'}
                        description={
                            items.length
                                ? '尝试切换筛选条件或清空搜索关键词。'
                                : '登录 ChatGPT、Claude 或导入已有凭据，授权后自动创建并命名渠道。'
                        }
                        action={
                            items.length ? (
                                <Button variant="plain" onClick={clearFilters}>清除筛选</Button>
                            ) : (
                                <Button onClick={() => showAdd(true)}><Plus />添加订阅</Button>
                            )
                        }
                    />
                ) : (
                    <>
                        <div className="credential-mobile-select flex flex-wrap items-center justify-between gap-2 border-y border-line bg-surface-2 px-4 py-2">
                            <div className="flex items-center gap-2 text-[12px]">{selectVisible}全选当前 {filtered.length} 个渠道</div>
                            {abnormalIds.length > 0 && (
                                <Button variant="ghost" size="mini" onClick={() => setSelectedIds(abnormalIds)}>勾选异常与待授权</Button>
                            )}
                        </div>
                        <div className="credential-grid credential-head border-y border-line bg-surface-2 px-4 py-2 text-[12px] text-tx-2">
                            <div className="flex items-center gap-3">{selectVisible}渠道与账号 ({filtered.length})</div>
                            <div>凭据状态</div>
                            <div>订阅额度 · 已用比例与重置时间</div>
                            <div className="text-center">启用</div>
                            <div className="text-right">
                                {abnormalIds.length > 0 && (
                                    <Button variant="ghost" size="mini" className="mr-2 text-acc" onClick={() => setSelectedIds(abnormalIds)}>
                                        勾选异常与待授权
                                    </Button>
                                )}
                                操作
                            </div>
                        </div>
                        <ul className="divide-y divide-line">
                            {filtered.map(({ provider, category, quota }) => (
                                <OAuthCredentialRow
                                    today={today}
                                    directory={directories.data?.get(provider.id)}
                                    onModels={() => setModelChannel(provider)}
                                    key={provider.id}
                                    provider={provider}
                                    category={category}
                                    quota={quota}
                                    quotaRefreshing={quotaRefresh.refreshing.has(quota?.queryChannel ?? 0)}
                                    warning={quotas?.warningPercent}
                                    loading={report.isLoading}
                                    failed={report.isError}
                                    nowMs={nowMs}
                                    names={names}
                                    selected={selectedSet.has(provider.id)}
                                    refreshing={rowRefreshingId === provider.id}
                                    probing={rowProbingId === provider.id}
                                    toggling={rowTogglingId === provider.id}
                                    onSelect={(checked) => toggleRow(provider.id, checked)}
                                    onToggle={(enabled) => rowToggleMutation.mutate({ id: provider.id, enabled })}
                                    onRefresh={() => rowRefreshMutation.mutate(provider)}
                                    onProbe={() => rowProbeMutation.mutate(provider)}
                                    onManage={() => setManagingProvider(provider)}
                                />
                            ))}
                        </ul>
                    </>
                )}
            </Card>

            {pendingDisable && <ConfirmDialog open destructive title="批量禁用订阅渠道？" confirmLabel="确认禁用"
                description={`将禁用 ${pendingDisable.ids.length} 个渠道${pendingDisable.hidden ? `，包括当前筛选隐藏的 ${pendingDisable.hidden} 个渠道` : ''}。禁用后不再分配新请求。`}
                loading={batchEnabledMutation.isPending} onClose={() => setPendingDisable(null)}
                onConfirm={() => batchEnabledMutation.mutate({ ids: pendingDisable.ids, enabled: false })} />}
            {modelChannel && <SubscriptionModelsDialog provider={modelChannel} onClose={() => setModelChannel(null)} />}
            {adding && (
                <AddSubscriptionDialog
                    initialVendor={vendorFilter === 'anthropic' ? 'anthropic' : 'openai'}
                    onClose={() => showAdd(false)}
                    onCreated={(channel, openModels) => {
                        setCreatedId(channel.id)
                        clearFilters()
                        invalidateAll()
                        if (openModels) setModelChannel(channel)
                        for (const key of ['provider-groups', 'monitoring', 'channel-loads']) {
                            queryClient.invalidateQueries({ queryKey: [key] })
                        }
                    }}
                />
            )}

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
