import { useQuery } from '@tanstack/react-query'
import { Activity, Building2, Clock, Database, Key, RefreshCw, Users, Wallet } from 'lucide-react'

import { dashboardApi, modelApi, userApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { useAuth } from '@/contexts/AuthContext'
import type { WalletSummary } from '@/types'

const dollars = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 8,
})

interface BalancePanelProps {
    platform?: boolean
    summary?: WalletSummary
    loading: boolean
    failed: boolean
}

function BalancePanel({ platform = false, summary, loading, failed }: BalancePanelProps) {
    const Icon = platform ? Building2 : Wallet
    const title = platform ? '平台汇总' : '我的钱包'
    return (
        <Card aria-label={title} className="min-w-0">
            <CardHeader className="flex-row items-center justify-between space-y-0 pb-4">
                <CardTitle className="flex items-center gap-2 text-base">
                    <Icon className={platform ? 'h-5 w-5 text-blue-600' : 'h-5 w-5 text-emerald-600'} />
                    {title}
                </CardTitle>
                <span className="text-xs text-muted-foreground">USD</span>
            </CardHeader>
            <CardContent>
                {loading ? (
                    <div className="h-14 animate-pulse rounded bg-muted" />
                ) : failed || !summary ? (
                    <p role="alert" className="text-sm text-destructive">余额加载失败，请刷新重试</p>
                ) : (
                    <dl className="grid gap-4 sm:grid-cols-2">
                        <div className="min-w-0">
                            <dt className="text-sm text-muted-foreground">{platform ? '平台总余额' : '当前余额'}</dt>
                            <dd className="mt-1 break-all text-2xl font-semibold tabular-nums text-emerald-700 dark:text-emerald-400">
                                {dollars.format(summary.balance)}
                            </dd>
                        </div>
                        <div className="min-w-0 sm:border-l sm:pl-5">
                            <dt className="text-sm text-muted-foreground">{platform ? '所有用户累计已用' : '累计已用余额'}</dt>
                            <dd className="mt-1 break-all text-2xl font-semibold tabular-nums">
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

    const stats = isAdmin ? adminStats : userStats
    const usage = isAdmin ? adminStats.data?.usage : userStats.data
    const refreshing = wallet.isFetching || stats.isFetching
    const cards = [
        ...(isAdmin ? [
            { title: '总用户数', value: adminStats.data?.userCount, icon: Users, color: 'text-blue-500 bg-blue-500/10' },
            { title: 'API 密钥数', value: adminStats.data?.apiKeyCount, icon: Key, color: 'text-orange-500 bg-orange-500/10' },
        ] : []),
        { title: '总请求数', value: usage?.totalRequests, icon: Activity, color: 'text-green-500 bg-green-500/10' },
        {
            title: isAdmin ? '总消耗 Token' : '消耗 Token',
            value: usage && usage.totalInputTokens + usage.totalOutputTokens,
            icon: Database, color: 'text-purple-500 bg-purple-500/10',
        },
        ...(!isAdmin ? [
            { title: '平均延迟', value: usage && `${usage.avgLatencyMs} ms`, icon: Clock, color: 'text-yellow-600 bg-yellow-500/10' },
        ] : []),
    ]

    return (
        <div className="space-y-6">
            <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                    <h2 className="text-2xl font-bold tracking-tight">欢迎回来，{user?.username}</h2>
                    <p className="mt-1 text-sm text-muted-foreground">累计已用为钱包扣费减去退款，不含充值。</p>
                </div>
                <Button variant="outline" size="sm" disabled={refreshing} onClick={() => {
                    wallet.refetch()
                    stats.refetch()
                }}>
                    <RefreshCw className={`mr-2 h-4 w-4 ${refreshing ? 'animate-spin' : ''}`} />刷新
                </Button>
            </div>

            <div className={isAdmin ? 'grid gap-4 xl:grid-cols-2' : 'grid gap-4'}>
                {isAdmin && <BalancePanel platform summary={adminStats.data?.platformWallet} loading={adminStats.isLoading} failed={adminStats.isError} />}
                <BalancePanel summary={wallet.data} loading={wallet.isLoading} failed={wallet.isError} />
            </div>

            <section className="space-y-3">
                <h3 className="text-lg font-semibold">{isAdmin ? '平台使用统计' : '我的使用统计'}</h3>
                {stats.isError ? (
                    <p role="alert" className="text-sm text-destructive">统计数据加载失败，请刷新重试</p>
                ) : (
                    <div className={`grid gap-4 md:grid-cols-2 ${isAdmin ? 'lg:grid-cols-4' : 'lg:grid-cols-3'}`}>
                        {cards.map(({ title, value, icon: Icon, color }) => (
                            <Card key={title}>
                                <CardHeader className="flex-row items-center justify-between space-y-0 pb-2">
                                    <CardTitle className="text-sm font-medium text-muted-foreground">{title}</CardTitle>
                                    <span className={`rounded-full p-2 ${color}`}><Icon className="h-4 w-4" /></span>
                                </CardHeader>
                                <CardContent className="text-2xl font-bold tabular-nums">
                                    {stats.isLoading ? <div className="h-8 w-16 animate-pulse rounded bg-muted" /> : value?.toLocaleString() ?? '—'}
                                </CardContent>
                            </Card>
                        ))}
                    </div>
                )}
            </section>
            {!isAdmin && <AvailableModels />}
        </div>
    )
}

function AvailableModels() {
    const { data: models, isLoading, error } = useQuery({
        queryKey: ['available-models'],
        queryFn: modelApi.listAvailable,
    })

    if (isLoading) return <div className="text-muted-foreground">加载模型中...</div>
    if (error) return <div className="text-red-500">加载模型失败</div>

    return (
        <Card>
            <CardHeader>
                <CardTitle className="flex items-center gap-2">
                    <Database className="h-5 w-5 text-blue-600" />
                    可用模型列表
                </CardTitle>
            </CardHeader>
            <CardContent className="flex flex-wrap gap-2">
                {models?.map(model => (
                    <span key={model} className="rounded-full bg-secondary px-3 py-1 text-sm font-medium">{model}</span>
                ))}
                {!models?.length && <div className="text-muted-foreground">暂无可用模型</div>}
            </CardContent>
        </Card>
    )
}
