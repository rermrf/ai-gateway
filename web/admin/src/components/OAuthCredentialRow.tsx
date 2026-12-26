import { useState } from 'react'
import { Activity, Boxes, ChevronDown, KeyRound, RefreshCw } from 'lucide-react'

import { sourceNames, type ModelDirectory } from '@/api/subscriptionModels'
import type { useTodayUsage } from '@/api/channelUsage'
import { TodayUsage } from '@/components/ChannelUsage'
import { QuotaDetails, SubscriptionQuota } from '@/components/SubscriptionQuota'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import { formatDateTime, type HealthCategory } from '@/lib/oauthStatus'
import { cn } from '@/lib/utils'
import type { AccountQuota, Provider } from '@/types'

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

function formatRemaining(iso: string | undefined, nowMs: number): string {
    if (!iso) return '未设置有效期'
    const target = new Date(iso).getTime()
    if (Number.isNaN(target)) return '未知'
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

    if (diff <= 0) return `已过期 ${span}`
    return `剩余 ${span}`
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

interface Props {
    provider: Provider
    today: ReturnType<typeof useTodayUsage>
    directory?: ModelDirectory
    onModels: () => void
    category: HealthCategory
    nowMs: number
    names: Map<number, string>
    quota?: AccountQuota
    warning?: number
    quotaRefreshing: boolean
    loading: boolean
    failed: boolean
    selected: boolean
    refreshing: boolean
    probing: boolean
    toggling: boolean
    onSelect: (selected: boolean) => void
    onToggle: (enabled: boolean) => void
    onRefresh: () => void
    onProbe: () => void
    onManage: () => void
}

export function OAuthCredentialRow({
    provider, today, directory, onModels, category, nowMs, names, quota, quotaRefreshing, warning, loading, failed,
    selected, refreshing, probing, toggling, onSelect, onToggle, onRefresh, onProbe, onManage,
}: Props) {
    const [expanded, setExpanded] = useState(false)
    const { oauth, name, enabled, id } = provider
    const connected = oauth?.connected
    const canRefresh = connected && oauth.authMethod !== 'setup_token' && oauth.hasRefreshToken !== false
    const remaining = formatRemaining(oauth?.expiresAt, nowMs)
    const cooldown = formatShortCountdown(oauth?.cooldownUntil, nowMs)
    const backoff = formatShortCountdown(oauth?.nextRefreshAfter, nowMs)
    const reason = oauth?.lastError || oauth?.isolatedReason
    const status = {
        active: '已授权',
        expiring: '24h 内到期',
        unbound: '待授权',
        attention: oauth?.isolated ? '已隔离' : oauth?.status === 'error' ? '刷新异常' : '已过期',
    }[category]
    const account = oauth?.email || oauth?.accountId || (connected ? '已绑定账号' : '未绑定账号')
    const claude = provider.type === 'anthropic'

    return (
        <li className={cn('px-4 py-3.5', selected ? 'bg-acc-soft' : 'hover:bg-surface-2/40')}>
            <div className="credential-grid">
                <div className="flex min-w-0 items-center gap-3 [grid-area:identity]">
                    <Checkbox checked={selected} onCheckedChange={onSelect} ariaLabel={`选择 ${name}`} />
                    <div className="min-w-0 space-y-1">
                        <div className="flex items-center gap-1.5">
                            <span className="truncate font-semibold" title={name}>{name}</span>
                            {provider.isDefault && <Badge variant="accent">默认</Badge>}
                        </div>
                        <div className="truncate text-[12px] text-tx-2" title={account}>{account}</div>
                        <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant={claude ? 'warn' : 'accent'}>{claude ? 'Claude' : 'Codex'}</Badge>
                            {oauth?.planType && <Badge variant="outline">{oauth.planType.toUpperCase()}</Badge>}
                            <span className="text-[11px] text-tx-3">#{id}</span>
                        </div>
                        {enabled && connected && (
                            <button type="button" onClick={onModels} aria-label={'管理 ' + name + ' 的模型'}
                                title={directory?.syncedAt ? '上次同步 ' + formatDateTime(directory.syncedAt) : '查看支持的模型'}
                                className="flex max-w-full flex-wrap items-center gap-1 text-xs font-medium text-acc hover:underline">
                                <Boxes className="size-3.5" />
                                {directory?.effective?.length ? directory.effective.length + ' 个模型' : '查看模型'}
                                {directory && <span className={directory.failure ? 'text-warn' : 'text-tx-3'}>
                                    · {directory.failure === 'auth' ? '请重新授权' : sourceNames[directory.source]}
                                </span>}
                            </button>
                        )}
                        <TodayUsage provider={provider} today={today} />
                    </div>
                </div>
                <div className="credential-health flex min-w-0 flex-wrap items-center gap-1.5 text-[12px] text-tx-2 [grid-area:health]">
                    <Badge dot variant={category === 'active' ? 'ok' : category === 'attention' ? 'err' : 'warn'}>
                        {status}
                    </Badge>
                    {connected && (
                        <span title={formatDateTime(oauth.expiresAt)}>
                            {remaining}
                        </span>
                    )}
                    {cooldown && <span className="text-warn">冷却 {cooldown}</span>}
                    {backoff && <span className="text-warn">{backoff} 后重试</span>}
                    {reason && <span className="line-clamp-2 break-all text-err" title={reason}>{reason}</span>}
                </div>
                <div className="credential-quota min-w-0 text-[12px] text-tx-3 [grid-area:quota]">
                    <SubscriptionQuota
                        provider={provider}
                        quota={quota}
                        warning={warning}
                        nowMs={nowMs}
                        refreshing={quotaRefreshing}
                        loading={loading}
                        failed={failed}
                    />
                </div>
                <div className="justify-self-end [grid-area:enabled]">
                    <Switch checked={enabled} disabled={toggling} onCheckedChange={onToggle} ariaLabel={`切换 ${name} 启用状态`} />
                </div>
                <div className="credential-actions flex items-center justify-end gap-1 [grid-area:actions]">
                    {canRefresh && (
                        <Button variant="ghost" size="iconSm" disabled={refreshing} onClick={onRefresh}
                            title="刷新令牌" aria-label={`刷新 ${name} 的令牌`}>
                            <RefreshCw className={refreshing ? 'animate-spin' : undefined} />
                        </Button>
                    )}
                    {connected && (
                        <Button variant="ghost" size="iconSm" disabled={probing} onClick={onProbe}
                            title="连通性探测" aria-label={`探测 ${name} 连通性`}>
                            <Activity className={probing ? 'animate-pulse' : undefined} />
                        </Button>
                    )}
                    <Button variant="light" size="sm" onClick={onManage}>
                        <KeyRound />
                        {connected ? '管理授权' : '去授权'}
                    </Button>
                    <Button variant="ghost" size="iconSm" onClick={() => setExpanded(!expanded)}
                        aria-expanded={expanded} aria-label={`${name} 的详情`} title={expanded ? '收起详情' : '展开详情'}>
                        <ChevronDown className={cn('transition-transform', expanded && 'rotate-180')} />
                    </Button>
                </div>
            </div>
            {expanded && (
                <div className="mt-3 grid gap-2 break-all border-t border-line pt-3 text-[12px] text-tx-2 sm:grid-cols-2 sm:gap-4">
                    <div className="min-w-0 space-y-1">
                        <p>渠道地址 · {provider.baseURL}</p>
                        <p>代理 · {provider.proxyMode === 'custom' ? maskProxyDisplay(provider.proxyURL) : provider.proxyMode === 'direct' ? '强制直连' : '全局设置'}</p>
                        {connected && <p>授权方式 · {authMethodLabel(oauth.authMethod)}</p>}
                        {connected && oauth.accountId && <p>账号 ID · {oauth.accountId}</p>}
                        {backoff && <p>刷新退避 · 第 {oauth?.retryCount ?? 1} 次</p>}
                        {cooldown && oauth?.cooldownReason && <p>冷却原因 · {oauth.cooldownReason}</p>}
                        {oauth?.lastError && <p className="text-err">刷新异常 · {oauth.lastError}</p>}
                        {oauth?.isolatedReason && <p className="text-err">隔离原因 · {oauth.isolatedReason}</p>}
                    </div>
                    {connected && (
                        <div className="min-w-0 space-y-1">
                            <p>令牌到期 · {formatDateTime(oauth.expiresAt)}</p>
                            <p>上次刷新 · {formatDateTime(oauth.lastRefreshedAt)}</p>
                            {enabled && quota && <QuotaDetails quota={quota} names={names} />}
                        </div>
                    )}
                </div>
            )}
        </li>
    )
}
