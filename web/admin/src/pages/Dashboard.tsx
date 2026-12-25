import { useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { format } from 'date-fns'
import {
    Activity, AlertCircle, ArrowRight, ArrowUpRight, ChartNoAxesCombined, CheckCircle2,
    Coins, Cpu, Database, HardDrive, History, Key, Plus, RefreshCw, Server, User, Users, Wallet,
} from 'lucide-react'

import { dashboardApi, trafficApi, userApi } from '@/api'
import apiClient from '@/api/client'
import { CatalogEmpty, CatalogSearch, ModelGroupFilter, ModelMemberships, ModelName } from '@/components/ModelGroups'
import { UsageTrend } from '@/components/UsageTrend'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { SegmentedControl } from '@/components/ui/segmented'
import { useAuth } from '@/contexts/AuthContext'
import { cacheRate, logTokens } from '@/lib/cacheUsage'
import { useModelCatalog, type CatalogView } from '@/lib/modelCatalog'
import { count, duration, percent, ratio } from '@/lib/monitoring'
import type { ApiResponse, DashboardStats, PaginatedResponse, UsageLog, WalletSummary } from '@/types'

const shortCount = (value?: number) => value != null && value >= 10000
    ? value.toLocaleString('zh-CN', { notation: 'compact', maximumFractionDigits: 1 }) : count(value)

const dollars = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: 6,
    maximumFractionDigits: 6,
})

export function Dashboard() {
    const { user } = useAuth()
    const [params, setParams] = useSearchParams()
    const isAdmin = user?.role === 'admin'
    const platform = isAdmin && params.get('scope') !== 'user'
    const scope = platform ? 'admin' : 'user'
    const [platformPeriod, setPlatformPeriod] = useState('24h')
    const [personalPeriod, setPersonalPeriod] = useState('7')
    const catalog = useModelCatalog(scope)
    const wallet = useQuery({
        queryKey: ['wallet-summary', user?.id],
        queryFn: userApi.getWalletSummary,
        enabled: !platform,
        staleTime: 0,
    })
    const adminStats = useQuery({
        queryKey: ['admin-stats', user?.id],
        queryFn: dashboardApi.getStats,
        enabled: platform,
        staleTime: 0,
    })
    const userStats = useQuery({
        queryKey: ['user-stats', user?.id],
        queryFn: userApi.getUsage,
        enabled: !platform,
        staleTime: 0,
    })
    const traffic = useQuery({
        queryKey: ['traffic', scope, user?.id],
        queryFn: platform ? trafficApi.admin : trafficApi.user,
        refetchInterval: 5000,
        staleTime: 0,
        retry: false,
    })
    const platformTrend = useQuery({
        queryKey: ['admin-dashboard-trend', user?.id, platformPeriod],
        queryFn: ({ signal }) => dashboardApi.getTrend(platformPeriod, signal),
        enabled: platform,
        staleTime: 10000,
        refetchInterval: platformPeriod === '7d' ? 120000 : 30000,
        retry: false,
    })
    const daily = useQuery({
        queryKey: ['daily-usage', user?.id, personalPeriod],
        queryFn: () => userApi.getDailyUsage(Number(personalPeriod)),
        enabled: !platform,
        staleTime: 0,
    })
    const recentLogs = useQuery({
        queryKey: ['dashboard-recent-logs', scope, user?.id],
        queryFn: async ({ signal }) => {
            const res = await apiClient.get<ApiResponse<PaginatedResponse<UsageLog>>>(
                `/${scope}/usage-logs`, { params: { page: 1, pageSize: 6 }, signal },
            )
            return res.data.data
        },
        staleTime: 0,
    })

    const stats = platform ? adminStats : userStats
    const usage = platform ? adminStats.data?.usage : userStats.data
    const trend = platform ? platformTrend : daily
    const range = platform ? platformTrend.data : undefined
    const rows = platform
        ? range?.points.map((point, index) => ({
            ...point,
            label: format(Date.parse(range.from) + (index + 1) * range.stepSeconds * 1000, 'MM-dd HH:mm'),
        })) ?? []
        : [...(daily.data ?? [])].sort((a, b) => a.date.localeCompare(b.date))
            .map(row => ({ ...row, label: row.date.slice(5, 10), contextTokens: row.contextTokens ?? row.inputTokens }))
    const input = usage?.contextTokens ?? usage?.totalInputTokens
    const rate = cacheRate(usage)
    const queries = [stats, trend, recentLogs, catalog.query, ...(!platform ? [wallet] : [])]
    const refreshing = queries.some(q => q.isFetching)
    const trafficAvailable = !traffic.isError && traffic.data?.available && traffic.data.rpm != null
    const cards = [
        {
            title: platform ? '网关 RPM' : '我的 RPM',
            value: trafficAvailable ? count(traffic.data?.rpm ?? undefined) : '—',
            sub: trafficAvailable ? '近 60 秒 · 5 秒刷新' : '实时速率暂不可用',
            loading: traffic.isLoading,
            icon: Activity, tone: 'bg-acc-soft text-acc',
        },
        {
            title: '累计请求',
            value: count(usage?.totalRequests),
            sub: '平均耗时 ' + duration(usage?.avgLatencyMs),
            loading: stats.isLoading,
            icon: ChartNoAxesCombined, tone: 'bg-acc-soft text-acc',
        },
        {
            title: '累计成功率',
            value: percent(ratio(usage?.successCount, usage?.totalRequests)),
            sub: '成功 ' + shortCount(usage?.successCount) + ' · 异常 ' + shortCount(usage?.errorCount),
            loading: stats.isLoading,
            icon: CheckCircle2, tone: 'bg-ok-soft text-ok',
        },
        {
            title: '累计缓存命中率',
            value: percent(rate),
            sub: rate == null ? '暂无有效缓存样本' : '读取 ' + shortCount(usage?.cacheReadTokens) + ' Token',
            loading: stats.isLoading,
            icon: HardDrive, tone: 'bg-acc-soft text-acc',
        },
        {
            title: '累计 Token',
            value: usage && input != null ? count(input + usage.totalOutputTokens) : '—',
            sub: '输入 ' + shortCount(input) + ' · 输出 ' + shortCount(usage?.totalOutputTokens),
            loading: stats.isLoading,
            icon: Database, tone: 'bg-warn-soft text-warn',
        },
    ]

    return (
        <div className="space-y-4">
            <PageHeader
                title="仪表盘"
                className="dashboard-header"
                description={`欢迎回来，${user?.username ?? ''}${stats.dataUpdatedAt ? ' · 统计更新于 ' + format(stats.dataUpdatedAt, 'HH:mm:ss') : ''}`}
                actions={
                    <>
                        {isAdmin && (
                            <SegmentedControl ariaLabel="数据范围" value={scope} options={[
                                { value: 'admin', label: '平台概览' },
                                { value: 'user', label: '个人用量' },
                            ]} onChange={value => setParams(value === 'user' ? { scope: 'user' } : {})} />
                        )}
                        <Button variant="surface" disabled={refreshing} aria-label="刷新数据" title="刷新数据"
                            className="max-sm:size-[34px] max-sm:p-0"
                            onClick={() => [...queries, traffic].forEach(q => q.refetch())}>
                            <RefreshCw className={refreshing ? 'animate-spin' : ''} />
                            <span className="hidden sm:inline">刷新</span>
                        </Button>
                        <Button asChild className="max-sm:px-2.5">
                            {platform ? <Link to={'/admin/monitoring?period=' + platformPeriod}><Activity />运行监控</Link>
                                : <Link to="/api-keys?create=1"><Plus />创建密钥</Link>}
                        </Button>
                    </>
                }
            />
            {(stats.isError || (!usage && !stats.isLoading)) && (
                <Alert variant="destructive"><AlertCircle /><AlertDescription>用量统计加载失败，请刷新重试。</AlertDescription></Alert>
            )}
            <section aria-label={platform ? '平台运行指标' : '我的使用统计'} className="dashboard-metrics grid grid-cols-2 gap-3 sm:gap-4">
                {cards.map(({ title, value, sub, icon: Icon, tone, loading }) => (
                    <Card key={title} className="min-w-0 p-3.5 sm:p-4">
                        <div className="flex items-center justify-between gap-1 text-[13px] font-medium text-tx-2 max-[360px]:text-xs">
                            {title}
                            <span className={'flex size-7 shrink-0 items-center justify-center rounded-[9px] max-[360px]:size-5 ' + tone}>
                                <Icon className="size-4" />
                            </span>
                        </div>
                        {loading ? <div className="mt-1.5 h-12 animate-pulse rounded-md bg-surface-2" /> : (
                            <>
                                <p className="mt-1 truncate text-[clamp(18px,2.1vw,26px)] font-bold leading-tight tracking-tight tabular-nums" title={value}>{value}</p>
                                <p className="mt-1.5 truncate text-xs tabular-nums text-tx-3" title={sub}>{sub}</p>
                            </>
                        )}
                    </Card>
                ))}
            </section>
            <div className="dashboard-grid grid gap-4">
                <UsageTrend platform={platform} period={platform ? platformPeriod : personalPeriod}
                    onPeriodChange={platform ? setPlatformPeriod : setPersonalPeriod}
                    rows={rows} range={range}
                    usage={usage} loading={trend.isLoading} failed={trend.isError} />
                <AccountOverview platform={platform} stats={adminStats.data}
                    summary={platform ? adminStats.data?.platformWallet : wallet.data}
                    loading={platform ? adminStats.isLoading : wallet.isLoading}
                    failed={platform ? adminStats.isError : wallet.isError} />
                <RecentActivityCard platform={platform} logs={recentLogs.data?.data ?? []}
                    loading={recentLogs.isLoading} failed={recentLogs.isError} />
                <AvailableModels view={catalog} admin={platform} />
            </div>
        </div>
    )
}

function AccountOverview({ platform, stats, summary, loading, failed }: {
    platform: boolean
    stats?: DashboardStats
    summary?: WalletSummary
    loading: boolean
    failed: boolean
}) {
    const links = platform ? [
        { to: '/admin/users', title: '用户管理', icon: Users, value: count(stats?.userCount) },
        { to: '/admin/api-keys', title: '系统密钥', icon: Key, value: count(stats?.apiKeyCount) },
        { to: '/providers', title: '提供商', icon: Server },
        { to: '/model-rates', title: '模型费率', icon: Coins },
    ] : [
        { to: '/api-keys', title: '我的密钥', icon: Key },
        { to: '/usage-logs', title: '使用记录', icon: History },
        { to: '/settings?tab=models', title: '模型价格', icon: Coins },
        { to: '/settings?tab=profile', title: '个人资料', icon: User },
    ]
    return (
        <Card className="flex min-w-0 flex-col justify-between gap-4 p-4 sm:p-5">
            <div>
                <div className="flex items-center gap-2">
                    <Wallet className="size-[18px] text-acc" />
                    <CardTitle>{platform ? '平台总余额' : '我的可用余额'}</CardTitle>
                    <Badge variant="secondary" className="ml-auto">USD</Badge>
                </div>
                {loading ? <div className="mt-3 h-16 animate-pulse rounded-md bg-surface-2" /> : failed || !summary ? (
                    <p role="alert" className="mt-4 text-[13px] text-err">余额加载失败，请刷新重试。</p>
                ) : (
                    <>
                        <p className="my-2 break-all text-[26px] font-bold tracking-tight tabular-nums text-acc">
                            {dollars.format(summary.balance)}
                        </p>
                        <p className="text-[12.5px] tabular-nums text-tx-2" title="钱包扣费减去退款，不包含充值记录">
                            累计已用 <span className="ml-1 font-medium text-tx">{dollars.format(summary.usedBalance)}</span>
                        </p>
                    </>
                )}
            </div>
            <div className="grid grid-cols-2 gap-2 border-t border-line pt-4">
                {links.map(({ to, title, icon: Icon, value }) => (
                    <Link key={to} to={to} className="group flex min-h-11 items-center gap-2 rounded-lg bg-surface-2 px-3 text-[13px] font-medium transition-colors hover:bg-acc-soft hover:text-acc">
                        <Icon className="size-4 shrink-0 text-tx-2 group-hover:text-acc" />
                        <span className="truncate">{title}</span>
                        {value ? <span className="ml-auto text-xs tabular-nums text-tx-2">{value}</span>
                            : <ArrowUpRight className="ml-auto size-3.5 text-tx-3" />}
                    </Link>
                ))}
            </div>
        </Card>
    )
}

function RecentActivityCard({ platform, logs, loading, failed }: {
    platform: boolean
    logs: UsageLog[]
    loading: boolean
    failed: boolean
}) {
    const path = platform ? '/admin/audit-logs' : '/usage-logs'
    return (
        <Card className="min-w-0">
            <CardHeader className="flex-row items-center justify-between space-y-0">
                <div className="flex items-center gap-2">
                    <History className="size-[18px] text-acc" />
                    <CardTitle>近期调用</CardTitle>
                </div>
                <Button asChild size="sm" variant="light"><Link to={path}>查看全部<ArrowRight /></Link></Button>
            </CardHeader>
            <CardContent>
                {loading ? <LoadingState /> : failed ? (
                    <p role="alert" className="py-8 text-center text-err">调用记录加载失败，请刷新重试。</p>
                ) : !logs.length ? (
                    <EmptyState icon={<Activity className="size-5" />} title="暂无调用记录"
                        description="通过网关请求模型后，将在这里显示最近的调用。" />
                ) : (
                    <ul className="divide-y divide-line">
                        {logs.map(log => {
                            const id: Record<string, string> | undefined = log.executionId ? { executionId: log.executionId } : log.requestId ? { requestId: log.requestId } : undefined
                            const tokens = logTokens(log)
                            const ok = log.statusCode >= 200 && log.statusCode < 300
                            const warn = log.statusCode >= 400 && log.statusCode < 500
                            return (
                                <li key={log.id}>
                                    <Link to={{ pathname: path, search: id ? new URLSearchParams(id).toString() : '' }}
                                        className="group -mx-2 flex items-center gap-3 rounded-lg px-2 py-2.5 transition-colors hover:bg-surface-2">
                                        <div className="min-w-0 flex-1">
                                            <p className="truncate font-mono text-[13px] font-semibold group-hover:text-acc" title={log.model}>{log.model}</p>
                                            <p className="mt-0.5 truncate text-[11.5px] tabular-nums text-tx-3">
                                                {[format(new Date(log.createdAt), 'MM-dd HH:mm:ss'), '#' + log.id, log.channelName, log.providerGroupName, log.apiKeyName].filter(Boolean).join(' · ')}
                                            </p>
                                        </div>
                                        <div className="shrink-0 text-right text-xs tabular-nums">
                                            <p className="font-medium">{count(tokens.context + log.outputTokens)} tok</p>
                                            <p className="mt-0.5 text-[11.5px] text-tx-3">{tokens.rate != null && <span className="mr-2 text-acc">缓存 {percent(tokens.rate)}</span>}{duration(log.latencyMs)}</p>
                                        </div>
                                        <Badge variant={ok ? 'ok' : warn ? 'warn' : 'err'} dot>{log.statusCode}</Badge>
                                    </Link>
                                </li>
                            )
                        })}
                    </ul>
                )}
            </CardContent>
        </Card>
    )
}

function AvailableModels({ view, admin }: { view: CatalogView; admin: boolean }) {
    const params = new URLSearchParams()
    if (!admin) params.set('tab', 'models')
    if (view.selected) params.set('providerGroupId', String(view.selected.id))
    if (view.search.trim()) params.set('model', view.search.trim())
    return (
        <Card className="min-w-0 flex-1">
            <CardHeader className="flex-row flex-wrap items-center justify-between gap-2 space-y-0">
                <div className="flex items-center gap-2">
                    <span className="flex items-center text-acc">
                        <Cpu className="size-[18px]" />
                    </span>
                    <CardTitle>{admin ? '平台开放模型' : '可用模型'}</CardTitle>
                    {view.query.isSuccess && !view.invalidGroup && <Badge variant="secondary">{view.matching.length}</Badge>}
                </div>
                <Button asChild size="sm" variant="light">
                    <Link to={{ pathname: admin ? '/model-rates' : '/settings', search: params.toString() }}>
                        {admin ? '管理费率' : '查看价格'}<ArrowRight />
                    </Link>
                </Button>
            </CardHeader>
            <CardContent className="space-y-2.5">
                {view.groups.length > 0 && <>
                    <CatalogSearch view={view} />
                    <ModelGroupFilter view={view} compact />
                </>}
                {view.invalidGroup || !view.matching.length ? <CatalogEmpty view={view} admin={admin} /> : (
                    <ul key={view.selected?.id ?? 0} className="max-h-72 divide-y divide-line overflow-y-auto border-t border-line">
                        {view.matching.map(row => (
                            <li key={row.name} className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5 py-2">
                                <ModelName name={row.name} />
                                {view.showGroups && <ModelMemberships groups={row.entries.map(e => e.group)} onSelect={view.select} limit={1} />}
                            </li>
                        ))}
                    </ul>
                )}
            </CardContent>
        </Card>
    )
}
