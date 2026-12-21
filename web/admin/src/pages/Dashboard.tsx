import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { format } from 'date-fns'
import {
    Activity,
    AlertCircle,
    ArrowRight,
    Building2,
    Clock,
    Coins,
    Cpu,
    Database,
    History,
    Key,
    RefreshCw,
    Server,
    Trophy,
    Users,
    Wallet,
} from 'lucide-react'

import apiClient from '@/api/client'
import { dashboardApi, modelApi, userApi } from '@/api'
import { useAuth } from '@/contexts/AuthContext'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SearchInput } from '@/components/ui/input'
import { EmptyState, PageHeader } from '@/components/ui/empty-state'
import type { ApiResponse, PaginatedResponse, UsageLog, WalletSummary } from '@/types'

const dollars = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: 6,
    maximumFractionDigits: 6,
})

function formatDuration(ms?: number) {
    if (ms == null) return '—'
    return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(2)} s`
}

interface BalancePanelProps {
    platform?: boolean
    summary?: WalletSummary
    loading: boolean
    failed: boolean
}

function BalancePanel({ platform = false, summary, loading, failed }: BalancePanelProps) {
    const Icon = platform ? Building2 : Wallet
    const title = platform ? '平台资金汇总' : '我的钱包'

    return (
        <Card aria-label={title} className="min-w-0">
            <CardHeader className="flex-row items-center justify-between space-y-0 pb-3">
                <div className="flex items-center gap-2.5">
                    <span
                        className={
                            platform
                                ? 'flex h-8 w-8 items-center justify-center rounded-[10px] bg-acc-soft text-acc'
                                : 'flex h-8 w-8 items-center justify-center rounded-[10px] bg-ok-soft text-ok'
                        }
                    >
                        <Icon className="h-4 w-4" />
                    </span>
                    <CardTitle>{title}</CardTitle>
                </div>
                <Badge variant="neutral">USD</Badge>
            </CardHeader>
            <CardContent>
                {loading ? (
                    <div className="grid gap-3 sm:grid-cols-2">
                        <div className="h-[82px] animate-pulse rounded-[14px] bg-surface-2" />
                        <div className="h-[82px] animate-pulse rounded-[14px] bg-surface-2" />
                    </div>
                ) : failed || !summary ? (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>余额加载失败，请点击右上角刷新重试</AlertDescription>
                    </Alert>
                ) : (
                    <dl className="grid gap-3 sm:grid-cols-2">
                        <div className="min-w-0 rounded-[14px] bg-surface-2 px-4 py-3.5">
                            <dt className="text-[12px] font-medium text-tx-2">
                                {platform ? '平台总余额' : '当前可用余额'}
                            </dt>
                            <dd className="mt-1.5 break-all font-mono text-[23px] font-bold leading-tight tracking-tight text-ok tabular-nums">
                                {dollars.format(summary.balance)}
                            </dd>
                        </div>
                        <div className="min-w-0 rounded-[14px] bg-surface-2 px-4 py-3.5">
                            <dt className="text-[12px] font-medium text-tx-2">
                                {platform ? '全平台累计已用' : '累计已用金额'}
                            </dt>
                            <dd className="mt-1.5 break-all font-mono text-[23px] font-bold leading-tight tracking-tight text-tx tabular-nums">
                                {dollars.format(summary.usedBalance)}
                            </dd>
                        </div>
                    </dl>
                )}
            </CardContent>
        </Card>
    )
}

export function Dashboard() {
    const { user } = useAuth()
    const isAdmin = user?.role === 'admin'

    const wallet = useQuery({
        queryKey: ['wallet-summary', user?.id],
        queryFn: userApi.getWalletSummary,
        enabled: !!user?.id,
        staleTime: 0,
    })
    const adminStats = useQuery({
        queryKey: ['admin-stats', user?.id],
        queryFn: dashboardApi.getStats,
        enabled: isAdmin,
        staleTime: 0,
    })
    const userStats = useQuery({
        queryKey: ['user-stats', user?.id],
        queryFn: userApi.getUsage,
        enabled: !!user?.id && !isAdmin,
        staleTime: 0,
    })
    const recentLogs = useQuery({
        queryKey: ['dashboard-recent-logs', isAdmin ? 'admin' : 'user', user?.id],
        queryFn: async () => {
            const res = await apiClient.get<ApiResponse<PaginatedResponse<UsageLog>>>(
                `/${isAdmin ? 'admin' : 'user'}/usage-logs`,
                { params: { page: 1, pageSize: 6 } },
            )
            return res.data.data
        },
        enabled: !!user?.id,
        staleTime: 0,
    })

    const stats = isAdmin ? adminStats : userStats
    const usage = isAdmin ? adminStats.data?.usage : userStats.data
    const refreshing = wallet.isFetching || stats.isFetching || recentLogs.isFetching

    const totalTokens = usage ? usage.totalInputTokens + usage.totalOutputTokens : undefined
    const successRate =
        usage && usage.totalRequests > 0
            ? `${((usage.successCount / usage.totalRequests) * 100).toFixed(1)}% 成功率`
            : undefined

    const cards = [
        ...(isAdmin
            ? [
                  {
                      title: '总用户数',
                      value: adminStats.data?.userCount?.toLocaleString(),
                      sub: '已注册平台账号',
                      icon: Users,
                      tone: 'bg-acc-soft text-acc',
                  },
                  {
                      title: 'API 密钥数',
                      value: adminStats.data?.apiKeyCount?.toLocaleString(),
                      sub: '全平台有效密钥',
                      icon: Key,
                      tone: 'bg-warn-soft text-warn',
                  },
              ]
            : []),
        {
            title: '总请求数',
            value: usage?.totalRequests.toLocaleString(),
            sub: successRate ?? '网关调用总次数',
            icon: Activity,
            tone: 'bg-ok-soft text-ok',
        },
        {
            title: isAdmin ? '总消耗 Token' : '消耗 Token',
            value: totalTokens?.toLocaleString(),
            sub: usage
                ? `输入 ${usage.totalInputTokens.toLocaleString()} · 输出 ${usage.totalOutputTokens.toLocaleString()}`
                : '输入与输出合计',
            icon: Database,
            tone: 'bg-acc-soft text-acc',
        },
        ...(!isAdmin
            ? [
                  {
                      title: '平均响应延迟',
                      value: usage ? `${usage.avgLatencyMs} ms` : undefined,
                      sub: usage
                          ? `成功 ${usage.successCount} · 失败 ${usage.errorCount}`
                          : '端到端平均耗时',
                      icon: Clock,
                      tone: 'bg-warn-soft text-warn',
                  },
              ]
            : []),
    ]

    return (
        <div className="space-y-5">
            <PageHeader
                title={`欢迎回来，${user?.username ?? ''}`}
                description="累计已用金额为钱包扣费减去退款，不包含充值记录。"
                actions={
                    <Button
                        variant="surface"
                        disabled={refreshing}
                        onClick={() => {
                            wallet.refetch()
                            stats.refetch()
                            recentLogs.refetch()
                        }}
                    >
                        <RefreshCw className={refreshing ? 'animate-spin' : undefined} />
                        刷新数据
                    </Button>
                }
            />

            <div className={isAdmin ? 'grid gap-3.5 xl:grid-cols-2' : 'grid gap-3.5'}>
                {isAdmin && (
                    <BalancePanel
                        platform
                        summary={adminStats.data?.platformWallet}
                        loading={adminStats.isLoading}
                        failed={adminStats.isError}
                    />
                )}
                <BalancePanel
                    summary={wallet.data}
                    loading={wallet.isLoading}
                    failed={wallet.isError}
                />
            </div>

            <section className="space-y-3">
                <div className="flex items-center justify-between px-1">
                    <h2 className="text-[14px] font-semibold text-tx">
                        {isAdmin ? '平台运行指标' : '我的使用统计'}
                    </h2>
                    {usage && usage.errorCount > 0 && (
                        <Badge variant="warn" dot>
                            异常请求 {usage.errorCount.toLocaleString()}
                        </Badge>
                    )}
                </div>

                {stats.isError ? (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>统计数据加载失败，请刷新重试</AlertDescription>
                    </Alert>
                ) : (
                    <div
                        className={`grid gap-3.5 sm:grid-cols-2 ${isAdmin ? 'xl:grid-cols-4' : 'lg:grid-cols-3'}`}
                    >
                        {cards.map(({ title, value, sub, icon: Icon, tone }) => (
                            <Card key={title} className="p-5">
                                <div className="flex items-center justify-between gap-2">
                                    <span className="text-[12.5px] font-medium text-tx-2">
                                        {title}
                                    </span>
                                    <span
                                        className={`flex h-8 w-8 items-center justify-center rounded-[10px] ${tone}`}
                                    >
                                        <Icon className="h-4 w-4" />
                                    </span>
                                </div>
                                <div className="mt-3 font-mono text-[26px] font-bold leading-none tracking-tight text-tx tabular-nums">
                                    {stats.isLoading ? (
                                        <div className="h-7 w-24 animate-pulse rounded-[8px] bg-surface-2" />
                                    ) : (
                                        value ?? '—'
                                    )}
                                </div>
                                <p className="mt-2.5 truncate text-[12px] text-tx-3" title={sub}>
                                    {sub}
                                </p>
                            </Card>
                        ))}
                    </div>
                )}
            </section>

            {/* Lower Two-Column Activity & Overview (ShellMate Monitor-Overview Layout) */}
            <div className="grid gap-3.5 xl:grid-cols-[1.55fr_1fr]">
                <RecentActivityCard
                    isAdmin={isAdmin}
                    logs={recentLogs.data?.data ?? []}
                    total={recentLogs.data?.total ?? 0}
                    loading={recentLogs.isLoading}
                />
                {isAdmin ? <AdminQuickOverview /> : <AvailableModels />}
            </div>
        </div>
    )
}

function RecentActivityCard({
    isAdmin,
    logs,
    total,
    loading,
}: {
    isAdmin: boolean
    logs: UsageLog[]
    total: number
    loading: boolean
}) {
    return (
        <Card className="flex flex-col">
            <CardHeader className="flex-row items-center justify-between space-y-0 pb-3">
                <div className="flex items-center gap-2.5">
                    <span className="flex h-8 w-8 items-center justify-center rounded-[10px] bg-surface-2 text-tx-2">
                        <History className="h-4 w-4" />
                    </span>
                    <div>
                        <CardTitle>近期调用记录</CardTitle>
                        <p className="mt-0.5 text-[12px] text-tx-3 tabular-nums">
                            {isAdmin ? '全平台最近请求' : '我的最近请求'} · 共{' '}
                            {total.toLocaleString()} 条
                        </p>
                    </div>
                </div>
                <Button asChild size="sm" variant="light">
                    <Link to={isAdmin ? '/admin/audit-logs' : '/usage-logs'}>
                        查看全部
                        <ArrowRight />
                    </Link>
                </Button>
            </CardHeader>
            <CardContent className="flex-1">
                {loading ? (
                    <div className="space-y-2">
                        {Array.from({ length: 4 }).map((_, i) => (
                            <div
                                key={i}
                                className="h-14 animate-pulse rounded-[12px] bg-surface-2"
                            />
                        ))}
                    </div>
                ) : logs.length === 0 ? (
                    <EmptyState
                        icon={<Activity className="h-5 w-5" />}
                        title="暂无调用记录"
                        description="当客户端通过网关请求模型后，最新记录会实时呈现在这里。"
                        className="py-8"
                    />
                ) : (
                    <div className="space-y-2">
                        {logs.map((log) => {
                            const ok = log.statusCode >= 200 && log.statusCode < 300
                            const warn = log.statusCode >= 400 && log.statusCode < 500
                            const dotColor = ok ? 'bg-ok' : warn ? 'bg-warn' : 'bg-err'
                            const tokens = log.inputTokens + log.outputTokens
                            return (
                                <Link
                                    key={log.id}
                                    to={isAdmin ? '/admin/audit-logs' : '/usage-logs'}
                                    className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] bg-surface-2 px-3.5 py-2.5 transition-colors duration-fast hover:bg-surface-3/70"
                                >
                                    <div className="flex min-w-0 items-center gap-2.5">
                                        <span
                                            className={`h-2 w-2 shrink-0 rounded-full ${dotColor}`}
                                        />
                                        <div className="min-w-0">
                                            <div className="flex items-center gap-2">
                                                <span className="truncate font-mono text-[13px] font-semibold text-tx">
                                                    {log.model}
                                                </span>
                                                {log.channelName && (
                                                    <Badge variant="neutral">
                                                        {log.channelName}
                                                    </Badge>
                                                )}
                                            </div>
                                            <div className="mt-0.5 text-[11.5px] text-tx-3 tabular-nums">
                                                {format(new Date(log.createdAt), 'MM-dd HH:mm:ss')} ·
                                                #{log.id}
                                                {log.apiKeyName ? ` · ${log.apiKeyName}` : ''}
                                            </div>
                                        </div>
                                    </div>
                                    <div className="flex items-center gap-3 text-right font-mono text-[12px] tabular-nums">
                                        <div>
                                            <div className="font-medium text-tx">
                                                {tokens.toLocaleString()} tok
                                            </div>
                                            <div className="text-[11px] text-tx-3">
                                                {formatDuration(log.latencyMs)}
                                            </div>
                                        </div>
                                        <Badge variant={ok ? 'ok' : warn ? 'warn' : 'err'}>
                                            {log.statusCode}
                                        </Badge>
                                    </div>
                                </Link>
                            )
                        })}
                    </div>
                )}
            </CardContent>
        </Card>
    )
}

function AdminQuickOverview() {
    const { data } = useQuery({
        queryKey: ['available-models'],
        queryFn: modelApi.listAvailable,
    })

    const models = data ?? []
    const shortcuts = [
        {
            to: '/providers',
            title: '提供商配置',
            desc: '管理上游渠道与协议',
            icon: Server,
            tone: 'bg-acc-soft text-acc',
        },
        {
            to: '/model-rates',
            title: '模型费率',
            desc: '定价与阶梯配置',
            icon: Coins,
            tone: 'bg-ok-soft text-ok',
        },
        {
            to: '/admin/users',
            title: '用户与充值',
            desc: '审核账号与余额充值',
            icon: Users,
            tone: 'bg-warn-soft text-warn',
        },
        {
            to: '/admin/leaderboard',
            title: '使用量排行',
            desc: '洞察高频消费来源',
            icon: Trophy,
            tone: 'bg-acc-soft text-acc',
        },
    ]

    return (
        <div className="flex flex-col gap-3.5">
            <Card>
                <CardHeader className="pb-3">
                    <CardTitle>快捷管理</CardTitle>
                </CardHeader>
                <CardContent className="grid gap-2.5 sm:grid-cols-2">
                    {shortcuts.map(({ to, title, desc, icon: Icon, tone }) => (
                        <Link
                            key={to}
                            to={to}
                            className="group flex items-center gap-3 rounded-[14px] bg-surface-2 p-3 transition-colors duration-fast hover:bg-surface-3/80"
                        >
                            <span
                                className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-[10px] ${tone}`}
                            >
                                <Icon className="h-4 w-4" />
                            </span>
                            <div className="min-w-0 flex-1">
                                <div className="truncate text-[13px] font-semibold text-tx group-hover:text-acc">
                                    {title}
                                </div>
                                <div className="truncate text-[11.5px] text-tx-3">{desc}</div>
                            </div>
                        </Link>
                    ))}
                </CardContent>
            </Card>

            <Card className="flex-1">
                <CardHeader className="flex-row items-center justify-between space-y-0 pb-3">
                    <div className="flex items-center gap-2">
                        <CardTitle>当前开放模型</CardTitle>
                        <Badge variant="accent">{models.length}</Badge>
                    </div>
                    <Button asChild size="sm" variant="ghost">
                        <Link to="/model-rates">
                            费率设置
                            <ArrowRight />
                        </Link>
                    </Button>
                </CardHeader>
                <CardContent>
                    {models.length === 0 ? (
                        <p className="py-4 text-center text-[12.5px] text-tx-3">
                            尚未配置任何可用模型
                        </p>
                    ) : (
                        <div className="flex flex-wrap gap-1.5">
                            {models.slice(0, 16).map((model) => (
                                <span
                                    key={model}
                                    className="rounded-[8px] bg-surface-2 px-2.5 py-1 font-mono text-[12px] text-tx"
                                >
                                    {model}
                                </span>
                            ))}
                            {models.length > 16 && (
                                <Badge variant="neutral">+{models.length - 16} 个</Badge>
                            )}
                        </div>
                    )}
                </CardContent>
            </Card>
        </div>
    )
}

function AvailableModels() {
    const [search, setSearch] = useState('')
    const { data: models, isLoading, error } = useQuery({
        queryKey: ['available-models'],
        queryFn: modelApi.listAvailable,
    })

    const filtered = (models ?? []).filter((model) =>
        model.toLowerCase().includes(search.trim().toLowerCase()),
    )

    return (
        <Card className="flex flex-col">
            <CardHeader className="flex-row flex-wrap items-center justify-between gap-3 space-y-0 pb-3">
                <div className="flex items-center gap-2.5">
                    <span className="flex h-8 w-8 items-center justify-center rounded-[10px] bg-acc-soft text-acc">
                        <Cpu className="h-4 w-4" />
                    </span>
                    <div>
                        <CardTitle>可用模型</CardTitle>
                        <p className="mt-0.5 text-[12px] text-tx-3">
                            共 {models?.length ?? 0} 个开放模型
                        </p>
                    </div>
                </div>
                {(models?.length ?? 0) > 6 && (
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder="筛选模型…"
                        wrapperClassName="w-full sm:w-44"
                    />
                )}
            </CardHeader>
            <CardContent className="flex-1">
                {isLoading ? (
                    <div className="flex flex-wrap gap-2">
                        {Array.from({ length: 6 }).map((_, i) => (
                            <div
                                key={i}
                                className="h-7 w-28 animate-pulse rounded-[8px] bg-surface-2"
                            />
                        ))}
                    </div>
                ) : error ? (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>可用模型加载失败，请刷新重试</AlertDescription>
                    </Alert>
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<Cpu className="h-5 w-5" />}
                        title={search ? '没有匹配的模型' : '暂无可用模型'}
                        className="py-8"
                    />
                ) : (
                    <div className="flex flex-wrap gap-1.5">
                        {filtered.map((model) => (
                            <span
                                key={model}
                                className="rounded-[8px] bg-surface-2 px-2.5 py-1 font-mono text-[12px] font-medium text-tx"
                            >
                                {model}
                            </span>
                        ))}
                    </div>
                )}
            </CardContent>
        </Card>
    )
}
