import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { isAxiosError } from 'axios'
import { Activity, Gauge, Globe, KeyRound, Pencil, Plus, RefreshCw, Server, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { useMonitoring } from '@/api/monitoring'
import type { Overview } from '@/api/monitoring'
import { cacheRate, sampledCacheRate } from '@/lib/cacheUsage'
import { firstRate, percent, sampleLabel } from '@/lib/monitoring'
import { AnthropicOAuthPanel } from '@/components/AnthropicOAuthPanel'
import { ModelSelector } from '@/components/ModelSelector'
import { OpenAIOAuthPanel } from '@/components/OpenAIOAuthPanel'
import { ProviderHeaders } from '@/components/ProviderHeaders'
import { ChannelCapacity } from '@/components/ChannelCapacity'
import { providerApi, providerGroupApi, proxySettingsApi, schedulingApi } from '@/api'
import { GroupPicker } from '@/components/GroupPicker'
import type {
    CreateProviderRequest,
    Provider,
    ProviderAuthType,
    ProviderGroup,
    ProviderOAuthStatus,
    ProviderProxyMode,
    ProxyProbeResult,
} from '@/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { Input, SearchInput, Select } from '@/components/ui/input'
import { FormSection } from '@/components/ui/form-section'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const DEFAULT_OPENAI_OAUTH_BASE_URL = 'https://chatgpt.com/backend-api/codex'
const DEFAULT_ANTHROPIC_OAUTH_BASE_URL = 'https://api.anthropic.com'

const protocolNames: Record<'auto' | 'chat_completions' | 'responses', string> = {
    auto: '自动（双协议）',
    chat_completions: '仅 Chat Completions',
    responses: '仅 Responses',
}

const emptyForm: CreateProviderRequest = {
    name: '',
    type: 'openai',
    authType: 'api_key',
    openaiProtocol: 'auto',
    headerPolicy: { mode: 'auto' },
    apiKey: '',
    baseURL: '',
    proxyMode: 'global',
    proxyURL: '',
    models: [],
    timeoutMs: 60000,
    maxConcurrency: 0,
    concurrencyGroupId: 0,
    isDefault: false,
    enabled: true,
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

function isOpenAIOAuthProvider(p: { type: string; authType?: ProviderAuthType }): boolean {
    return p.type === 'openai' && p.authType === 'openai_oauth'
}

function isAnthropicOAuthProvider(p: { type: string; authType?: ProviderAuthType }): boolean {
    return p.type === 'anthropic' && p.authType === 'anthropic_oauth'
}

function isOAuthProvider(p: { type: string; authType?: ProviderAuthType }): boolean {
    return isOpenAIOAuthProvider(p) || isAnthropicOAuthProvider(p)
}

export function Providers() {
    const queryClient = useQueryClient()
    const [params, setParams] = useSearchParams()
    const creating = params.get('create') === '1'
    const [status, setStatus] = useState('all')
    const [search, setSearch] = useState('')
    const [typeFilter, setTypeFilter] = useState<'all' | 'openai' | 'anthropic'>('all')

    const [connectionVersion, setConnectionVersion] = useState(0)
    const [editingURL, setEditingURL] = useState(false)
    const [useDynamicModels, setUseDynamicModels] = useState(false)
    const [modalOpen, setModalOpen] = useState(false)
    const [editingId, setEditingId] = useState<number | null>(null)
    const [editingOAuth, setEditingOAuth] = useState<ProviderOAuthStatus | undefined>(undefined)
    const [deletingProvider, setDeletingProvider] = useState<Provider | null>(null)
    const [refreshingId, setRefreshingId] = useState<number | null>(null)
    const [proxyProbe, setProxyProbe] = useState<ProxyProbeResult | null>(null)
    const [formData, setFormData] = useState<CreateProviderRequest>(emptyForm)

    const { data: providers = [], isLoading, isError, refetch } = useQuery({
        queryKey: ['providers'],
        queryFn: providerApi.list,
    })

    const quality = useMonitoring<Overview>('channels', '1h')
    const channels = new Map(quality.data?.channels.map(row => [row.id, row]))
    const accessGroups = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const groupsByProvider = useMemo(() => {
        const byProvider = new Map<number, ProviderGroup[]>()
        for (const group of accessGroups.data ?? []) {
            for (const id of group.providerIds ?? []) {
                const entries = byProvider.get(id) ?? []
                entries.push(group)
                byProvider.set(id, entries)
            }
        }
        return byProvider
    }, [accessGroups.data])
    const currentGroups = editingId ? groupsByProvider.get(editingId) : undefined
    const memberships = formData.providerGroupIds ?? currentGroups?.map(g => g.id) ?? []

    const loads = useQuery({
        queryKey: ['channel-loads'],
        queryFn: schedulingApi.loads,
        refetchInterval: 5000,
        retry: false,
    })
    const groups = useQuery({
        queryKey: ['concurrency-groups'],
        queryFn: schedulingApi.groups,
    })

    const closeModal = () => {
        if (creating) setParams({}, { replace: true })
        setModalOpen(false)
        setEditingId(null)
        setEditingOAuth(undefined)
        setEditingURL(false)
        setUseDynamicModels(false)
        setProxyProbe(null)
        setFormData(emptyForm)
    }

    const refreshProviders = () => {
        for (const key of ['providers', 'provider-groups', 'monitoring', 'channel-loads', 'key-editor-models', 'available-models']) {
            queryClient.invalidateQueries({ queryKey: [key] })
        }
    }

    const createMutation = useMutation({
        mutationFn: providerApi.create,
        onSuccess: (created) => {
            refreshProviders()
            if (isOAuthProvider(created)) {
                if (creating) setParams({}, { replace: true })
                setModalOpen(true)
                const isClaude = isAnthropicOAuthProvider(created)
                setEditingId(created.id)
                setEditingOAuth(created.oauth ?? { connected: false })
                setFormData({
                    name: created.name,
                    type: created.type,
                    authType: created.authType || (isClaude ? 'anthropic_oauth' : 'openai_oauth'),
                    openaiProtocol: isClaude ? undefined : created.openaiProtocol || 'responses',
                    apiKey: '',
                    headerPolicy: created.headerPolicy ?? { mode: 'auto' },
                    baseURL: created.baseURL,
                    proxyMode: created.proxyMode || 'global',
                    proxyURL: created.proxyURL || '',
                    models: created.models || [],
                    timeoutMs: created.timeoutMs,
                    maxConcurrency: created.maxConcurrency ?? 0,
                    concurrencyGroupId: created.concurrencyGroupId ?? 0,
                    isDefault: created.isDefault,
                    enabled: created.enabled,
                })
                setConnectionVersion((v) => v + 1)
                toast.success(
                    isClaude
                        ? '提供商已创建，请继续完成 Claude 订阅账号授权'
                        : '提供商已创建，请继续完成 ChatGPT 订阅账号授权',
                )
                return
            }
            toast.success('提供商已添加')
            closeModal()
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '添加提供商失败')
        },
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: number; data: CreateProviderRequest }) =>
            providerApi.update(id, data),
        onSuccess: () => {
            refreshProviders()
            toast.success('提供商配置已更新')
            closeModal()
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '更新提供商失败')
        },
    })

    const deleteMutation = useMutation({
        mutationFn: providerApi.delete,
        onSuccess: () => {
            refreshProviders()
            toast.success('提供商已删除')
            setDeletingProvider(null)
        },
        onError: () => {
            toast.error('删除失败，请稍后重试')
        },
    })

    const quickRefreshMutation = useMutation({
        mutationFn: (provider: Provider) =>
            isAnthropicOAuthProvider(provider)
                ? providerApi.refreshAnthropicOAuth(provider.id)
                : providerApi.refreshOpenAIOAuth(provider.id),
        onMutate: (provider) => setRefreshingId(provider.id),
        onSuccess: () => {
            refreshProviders()
            toast.success('OAuth 令牌已刷新')
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '刷新 OAuth 令牌失败')
        },
        onSettled: () => setRefreshingId(null),
    })

    const proxyProbeMutation = useMutation({
        mutationFn: proxySettingsApi.test,
        onSuccess: (res) => {
            setProxyProbe(res)
            if (res.ok) {
                toast.success(res.message)
            } else {
                toast.error(res.message)
            }
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '代理连通性测试失败')
        },
    })

    const openCreate = () => {
        setEditingId(null)
        setEditingOAuth(undefined)
        setEditingURL(false)
        setUseDynamicModels(false)
        setProxyProbe(null)
        setConnectionVersion((v) => v + 1)
        setFormData(emptyForm)
        setModalOpen(true)
    }

    const startEdit = (provider: Provider) => {
        setEditingURL(false)
        setUseDynamicModels(!provider.models?.length)
        setProxyProbe(null)
        setConnectionVersion((v) => v + 1)
        setEditingId(provider.id)
        setEditingOAuth(provider.oauth)
        setFormData({
            name: provider.name,
            type: provider.type,
            authType: provider.authType || 'api_key',
            openaiProtocol: provider.openaiProtocol || 'auto',
            apiKey: provider.apiKey || '',
            headerPolicy: { ...provider.headerPolicy, mode: provider.headerPolicy?.mode || 'minimal' },
            baseURL: provider.baseURL,
            proxyMode: provider.proxyMode || 'global',
            proxyURL: provider.proxyURL || '',
            models: provider.models || [],
            timeoutMs: provider.timeoutMs,
            maxConcurrency: provider.maxConcurrency ?? 0,
            concurrencyGroupId: provider.concurrencyGroupId ?? 0,
            isDefault: provider.isDefault,
            enabled: provider.enabled,
        })
        setModalOpen(true)
    }

    const changeConnection = (field: 'type' | 'baseURL' | 'apiKey', value: string) => {
        setConnectionVersion((v) => v + 1)
        setFormData((prev) => ({
            ...prev,
            ...(field === 'type'
                ? {
                      authType: 'api_key' as const,
                      baseURL: '',
                      apiKey: '',
                      models: [],
                      openaiProtocol: 'auto' as const,
                      headerPolicy: { mode: 'auto' as const },
                  }
                : {}),
            ...(field === 'baseURL' &&
            prev.baseURL &&
            !editingURL &&
            prev.authType !== 'openai_oauth' &&
            prev.authType !== 'anthropic_oauth'
                ? { apiKey: '' }
                : {}),
            [field]: value.trim(),
        }))
        if (field === 'type') {
            setEditingOAuth(undefined)
        }
        if (field === 'baseURL') setEditingURL(true)
    }

    const changeAuthType = (nextAuthType: ProviderAuthType) => {
        setConnectionVersion((v) => v + 1)
        const defaultLimit = !editingId && loads.isSuccess && !isOAuthProvider(formData) &&
            nextAuthType !== 'api_key' && !formData.maxConcurrency ? 2 : formData.maxConcurrency
        if (nextAuthType === 'openai_oauth') {
            setUseDynamicModels((prev) => prev || !formData.models?.length)
            setFormData((prev) => ({
                ...prev,
                authType: 'openai_oauth',
                maxConcurrency: defaultLimit,
                apiKey: '',
                openaiProtocol: 'responses',
                baseURL:
                    !prev.baseURL || prev.baseURL.includes('api.openai.com')
                        ? DEFAULT_OPENAI_OAUTH_BASE_URL
                        : prev.baseURL,
            }))
        } else if (nextAuthType === 'anthropic_oauth') {
            setUseDynamicModels((prev) => prev || !formData.models?.length)
            setFormData((prev) => ({
                ...prev,
                authType: 'anthropic_oauth',
                maxConcurrency: defaultLimit,
                apiKey: '',
                baseURL: prev.baseURL || DEFAULT_ANTHROPIC_OAUTH_BASE_URL,
            }))
        } else {
            setFormData((prev) => ({
                ...prev,
                authType: 'api_key',
                openaiProtocol: prev.type === 'openai' ? 'auto' : prev.openaiProtocol,
                headerPolicy:
                    prev.headerPolicy?.mode === 'account_lock' ||
                    prev.headerPolicy?.mode === 'official_only'
                        ? { ...prev.headerPolicy, mode: 'auto', pass: [] }
                        : prev.headerPolicy,
                baseURL:
                    prev.baseURL === DEFAULT_OPENAI_OAUTH_BASE_URL ? '' : prev.baseURL,
            }))
        }
    }

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return providers.filter((p) => {
            if (typeFilter !== 'all' && p.type !== typeFilter) return false
            if (status === 'enabled' && !p.enabled) return false
            if (status === 'disabled' && p.enabled) return false
            if (status === 'oauth' && !isOAuthProvider(p)) return false
            const memberships = groupsByProvider.get(p.id)
            if (status === 'ungrouped' && (!accessGroups.isSuccess || memberships)) return false
            if (!q) return true
            return [p.name, p.type, p.baseURL, p.oauth?.email, ...(p.models ?? []), ...(memberships?.map(g => g.name) ?? [])].join(' ')
                .toLowerCase()
                .includes(q)
        })
    }, [providers, search, typeFilter, status, groupsByProvider, accessGroups.isSuccess])

    const openaiCount = providers.filter((p) => p.type === 'openai').length
    const anthropicCount = providers.filter((p) => p.type === 'anthropic').length

    const isOpenAIOAuthForm = isOpenAIOAuthProvider(formData)
    const isAnthropicOAuthForm = isAnthropicOAuthProvider(formData)
    const isOAuthForm = isOpenAIOAuthForm || isAnthropicOAuthForm
    const hasModels = Boolean(formData.models?.length)
    const canSave = hasModels || useDynamicModels || (isOAuthForm && !editingId)
    const saving = createMutation.isPending || updateMutation.isPending

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (!canSave || saving) return
        if (editingId) {
            updateMutation.mutate({ id: editingId, data: formData })
        } else {
            createMutation.mutate(formData)
        }
    }

    const handleOAuthStatusChange = (nextStatus: ProviderOAuthStatus) => {
        setEditingOAuth(nextStatus)
        setConnectionVersion((v) => v + 1)
        refreshProviders()
    }

    return (
        <div className="space-y-4">
            <PageHeader
                title="提供商管理"
                description="管理上游渠道、认证方式和可用模型。"
                actions={
                    <Button onClick={openCreate}>
                        <Plus />
                        添加提供商
                    </Button>
                }
            />

            {loads.isError && (
                <div role="status" className="rounded-[12px] bg-warn-soft px-4 py-3 text-[13px] text-warn">
                    无法读取 Redis 调度数据。启用并发限制的渠道在 Redis 不可用时会拒绝新请求。
                </div>
            )}
            <Card className="overflow-hidden">
                <div className="list-toolbar">
                    <SegmentedControl
                        ariaLabel="按协议类型筛选"
                        value={typeFilter}
                        onChange={setTypeFilter}
                        options={[
                            { value: 'all', label: '全部', badge: providers.length },
                            { value: 'openai', label: 'OpenAI', badge: openaiCount },
                            { value: 'anthropic', label: 'Anthropic', badge: anthropicCount },
                        ]}
                    />
                    <div className="flex min-w-0 flex-[1_1_20rem] items-center gap-2 sm:max-w-[420px]">
                        <div className="w-28 shrink-0">
                            <Select compact aria-label="渠道筛选" value={status} onChange={e => setStatus(e.target.value)}>
                                <option value="all">全部渠道</option>
                                <option value="enabled">已启用</option>
                                <option value="disabled">已禁用</option>
                                <option value="oauth">OAuth 订阅</option>
                                <option value="ungrouped" disabled={!accessGroups.isSuccess}>未分组</option>
                            </Select>
                        </div>
                        <SearchInput compact value={search} onChange={e => setSearch(e.target.value)}
                            onClear={() => setSearch('')} placeholder="搜索名称、分组或模型…"
                            wrapperClassName="min-w-0 flex-1" />
                    </div>
                </div>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <LoadError label="提供商" retry={() => refetch()} />
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<Server className="h-5 w-5" />}
                        title={providers.length ? '没有匹配的提供商' : '还没有配置提供商'}
                        description={
                            providers.length
                                ? '尝试更换筛选条件或清空搜索关键词。'
                                : '添加第一个 OpenAI 或 Anthropic 上游渠道以开始转发请求。'
                        }
                        action={
                            providers.length ? (
                                <Button variant="light" onClick={() => { setSearch(''); setTypeFilter('all'); setStatus('all') }}>清除筛选</Button>
                            ) : (
                                <Button onClick={openCreate}>
                                    <Plus />
                                    添加提供商
                                </Button>
                            )
                        }
                    />
                ) : (
                    <Table className="responsive-table provider-table">
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                <TableHead>协议与认证</TableHead>
                                <TableHead>Base URL / 账号</TableHead>
                                <TableHead>并发与会话</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {filtered.map((provider) => {
                                const oauthMode = isOAuthProvider(provider)
                                const anthropicOAuth = isAnthropicOAuthProvider(provider)
                                const oauthConnected = Boolean(provider.oauth?.connected)
                                const canQuickRefresh =
                                    oauthMode &&
                                    oauthConnected &&
                                    provider.oauth?.authMethod !== 'setup_token'
                                const oauthBadgeVariant = !oauthConnected
                                    ? 'warn'
                                    : provider.oauth?.status === 'error'
                                      ? 'err'
                                      : provider.oauth?.status === 'expired'
                                        ? 'warn'
                                        : 'ok'
                                const channel = channels.get(provider.id)
                                const rate = sampledCacheRate(channel?.stats) ?? cacheRate(loads.data?.[provider.id]?.recent?.hour)
                                const summary = channel && quality.data
                                    ? sampleLabel(channel, quality.data.metricsAvailable) || (channel.stats?.initial
                                        ? '首试成功率 ' + percent(firstRate(channel.stats))
                                        : '仅承接切换')
                                    : quality.isError ? '监控不可用' : '查看质量'
                                const oauthBadgeText = !oauthConnected
                                    ? '待授权'
                                    : provider.oauth?.status === 'error'
                                      ? '刷新异常'
                                      : provider.oauth?.status === 'expired'
                                        ? '已过期'
                                        : '已授权'

                                return (
                                    <TableRow key={provider.id}>
                                        <TableCell className="row-title">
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
                                                    <div className="flex items-center gap-2 font-semibold text-tx">
                                                        <span className="truncate">
                                                            {provider.name}
                                                        </span>
                                                        {provider.isDefault && (
                                                            <Badge variant="accent">默认</Badge>
                                                        )}
                                                    </div>
                                                    <div className="text-[11.5px] text-tx-3 tabular-nums">
                                                        {accessGroups.isSuccess && (groupsByProvider.get(provider.id)?.map(g => g.name).join('、') || '未分组')}
                                                        {accessGroups.isSuccess && ' · '}{provider.timeoutMs / 1000}s 超时
                                                    </div>
                                                    <Link className="text-[12px] text-acc hover:underline" to={'/admin/monitoring?channel=' + provider.id}>
                                                        1h · {summary}{rate != null && ' · 缓存 ' + percent(rate)}
                                                    </Link>
                                                </div>
                                            </div>
                                        </TableCell>
                                        <TableCell>
                                            <div className="flex flex-col items-start gap-1">
                                                <div className="flex flex-wrap items-center gap-1.5">
                                                    <Badge
                                                        variant={
                                                            provider.type === 'anthropic'
                                                                ? 'warn'
                                                                : 'accent'
                                                        }
                                                    >
                                                        {provider.type === 'anthropic'
                                                            ? 'Anthropic'
                                                            : 'OpenAI'}
                                                    </Badge>
                                                    {oauthMode && (
                                                        <Badge variant="secondary">
                                                            {anthropicOAuth
                                                                ? 'Claude 订阅'
                                                                : 'ChatGPT 订阅'}
                                                        </Badge>
                                                    )}
                                                </div>
                                                {provider.type === 'openai' ? (
                                                    <span className="text-[11.5px] text-tx-3">
                                                        {oauthMode
                                                            ? 'Responses（OAuth）'
                                                            : protocolNames[
                                                                  provider.openaiProtocol || 'auto'
                                                              ]}
                                                    </span>
                                                ) : (
                                                    oauthMode && (
                                                        <span className="text-[11.5px] text-tx-3">
                                                            Messages（OAuth）
                                                        </span>
                                                    )
                                                )}
                                                <span className="text-xs text-tx-2">
                                                    {provider.models?.length ? provider.models.length + ' 个模型' : '动态获取模型'}
                                                </span>
                                            </div>
                                        </TableCell>
                                        <TableCell>
                                            <div className="space-y-0.5">
                                                <span
                                                    className="block max-w-[min(19vw,288px)] truncate font-mono text-[12.5px] text-tx-2"
                                                    title={provider.baseURL}
                                                >
                                                    {provider.baseURL}
                                                </span>
                                                {oauthMode && (
                                                    <div className="flex items-center gap-1.5 text-[11.5px] text-tx-3">
                                                        <span className="truncate">
                                                            {provider.oauth?.email ||
                                                                (oauthConnected
                                                                    ? '已绑定订阅账号'
                                                                    : '未绑定账号')}
                                                        </span>
                                                        {provider.oauth?.planType && (
                                                            <Badge variant="outline">
                                                                {provider.oauth.planType.toUpperCase()}
                                                            </Badge>
                                                        )}
                                                    </div>
                                                )}
                                                {provider.proxyMode === 'custom' && provider.proxyURL && (
                                                    <div
                                                        className="flex items-center gap-1 text-[11px] text-acc"
                                                        title={`渠道独立代理：${maskProxyDisplay(provider.proxyURL)}`}
                                                    >
                                                        <Globe className="h-3 w-3 shrink-0" />
                                                        <span className="max-w-[220px] truncate font-mono">
                                                            {maskProxyDisplay(provider.proxyURL)}
                                                        </span>
                                                    </div>
                                                )}
                                                {provider.proxyMode === 'direct' && (
                                                    <div className="text-[11px] text-tx-3">
                                                        代理：强制直连
                                                    </div>
                                                )}
                                            </div>
                                        </TableCell>
                                        <TableCell data-label="并发与会话">
                                            <ChannelCapacity
                                                provider={provider}
                                                load={loads.isError ? undefined : loads.data?.[provider.id]}
                                                group={groups.data?.find((g) => g.id === provider.concurrencyGroupId)}
                                            />
                                        </TableCell>
                                        <TableCell className="row-status">
                                            <div className="flex flex-col items-start gap-1">
                                                <Badge
                                                    variant={provider.enabled ? 'ok' : 'err'}
                                                    dot
                                                >
                                                    {provider.enabled ? '已启用' : '已禁用'}
                                                </Badge>
                                                {oauthMode && (
                                                    <Badge variant={oauthBadgeVariant} dot>
                                                        {oauthBadgeText}
                                                    </Badge>
                                                )}
                                            </div>
                                        </TableCell>
                                        <TableCell className="row-actions text-right">
                                            <div className="inline-flex items-center gap-1.5">
                                                {canQuickRefresh && (
                                                    <Button
                                                        size="sm"
                                                        variant="surface"
                                                        disabled={refreshingId === provider.id}
                                                        onClick={() =>
                                                            quickRefreshMutation.mutate(provider)
                                                        }
                                                    >
                                                        <RefreshCw
                                                            className={
                                                                refreshingId === provider.id
                                                                    ? 'animate-spin'
                                                                    : undefined
                                                            }
                                                        />
                                                        刷新
                                                    </Button>
                                                )}
                                                <Button
                                                    size="sm"
                                                    variant="light"
                                                    onClick={() => startEdit(provider)}
                                                >
                                                    {oauthMode && !oauthConnected ? (
                                                        <>
                                                            <KeyRound />
                                                            去授权
                                                        </>
                                                    ) : (
                                                        <>
                                                            <Pencil />
                                                            编辑
                                                        </>
                                                    )}
                                                </Button>
                                                <Button
                                                    size="iconSm"
                                                    variant="destructiveSoft"
                                                    aria-label={`删除 ${provider.name}`}
                                                    onClick={() => setDeletingProvider(provider)}
                                                >
                                                    <Trash2 />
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

            {/* Create / Edit Dialog */}
            <Dialog
                open={modalOpen || creating}
                onClose={closeModal}
                closeDisabled={saving}
                size="lg"
                title={editingId ? '编辑提供商' : '添加提供商'}
                description={isOAuthForm ? '订阅渠道需完成账号授权后才能调用。' : '填入上游地址和 API Key 后自动探测模型。'}
                footer={
                    <>
                        {!canSave && <span className="mr-auto text-xs text-tx-2">选择模型或动态获取</span>}
                        <Button type="button" variant="plain" onClick={closeModal} disabled={saving}>
                            {editingId && isOAuthForm ? '完成关闭' : '取消'}
                        </Button>
                        <Button
                            type="submit"
                            form="provider-editor-form"
                            disabled={!canSave || saving}
                        >
                            {saving
                                ? '保存中…'
                                : editingId
                                  ? '保存修改'
                                  : isOAuthForm
                                    ? '创建并去授权'
                                    : '添加提供商'}
                        </Button>
                    </>
                }
            >
                <form id="provider-editor-form" onSubmit={handleSubmit} className="space-y-3.5 pb-2">
                    <div className="grid gap-3 sm:grid-cols-[0.9fr_1.1fr]">
                        <div className="min-w-0 space-y-1.5">
                            <Label>服务类型</Label>
                            <SegmentedControl
                                equal
                                size="form"
                                ariaLabel="服务类型"
                                value={formData.type}
                                onChange={(val) => changeConnection('type', val)}
                                options={[
                                    { value: 'openai', label: 'OpenAI 兼容' },
                                    { value: 'anthropic', label: 'Anthropic' },
                                ]}
                            />
                        </div>

                        <div className="min-w-0 space-y-1.5">
                            <Label>认证方式</Label>
                            <SegmentedControl
                                equal
                                size="form"
                                ariaLabel="渠道认证方式"
                                value={formData.authType || 'api_key'}
                                onChange={(val) => changeAuthType(val as ProviderAuthType)}
                                options={
                                    formData.type === 'anthropic'
                                        ? [
                                              { value: 'api_key', label: 'API Key' },
                                              {
                                                  value: 'anthropic_oauth',
                                                  label: 'Claude 订阅',
                                              },
                                          ]
                                        : [
                                              { value: 'api_key', label: 'API Key' },
                                              {
                                                  value: 'openai_oauth',
                                                  label: 'ChatGPT 订阅',
                                              },
                                          ]
                                }
                            />
                        </div>

                    </div>

                    <div className="grid gap-3.5 sm:grid-cols-2">
                        <div className="space-y-1.5 sm:col-span-2">
                            <Label htmlFor="provider-name" required>
                                名称
                            </Label>
                            <Input
                                id="provider-name"
                                value={formData.name}
                                onChange={(e) =>
                                    setFormData((prev) => ({ ...prev, name: e.target.value }))
                                }
                                placeholder={
                                    isAnthropicOAuthForm
                                        ? '例如：claude-max'
                                        : isOpenAIOAuthForm
                                          ? '例如：chatgpt-plus'
                                          : '例如：my-openai'
                                }
                                required
                            />
                        </div>
                        <div className={isOAuthForm ? 'space-y-1.5 sm:col-span-2' : 'space-y-1.5'}>
                            <Label htmlFor="provider-url" required={!isOAuthForm}>
                                Base URL
                            </Label>
                            <Input
                                id="provider-url"
                                type="url"
                                className="font-mono"
                                value={formData.baseURL}
                                onChange={(e) => changeConnection('baseURL', e.target.value)}
                                onBlur={() => setEditingURL(false)}
                                placeholder={
                                    formData.type === 'anthropic'
                                        ? 'https://api.anthropic.com'
                                        : isOAuthForm
                                          ? DEFAULT_OPENAI_OAUTH_BASE_URL
                                          : 'https://api.openai.com/v1'
                                }
                                required={!isOAuthForm}
                            />
                            {isOpenAIOAuthForm && (
                                <p className="text-[12px] text-tx-3">
                                    默认指向 ChatGPT 订阅 Responses 后端（
                                    <code className="font-mono">
                                        {DEFAULT_OPENAI_OAUTH_BASE_URL}
                                    </code>
                                    ），仅支持 Responses 协议且自动启用流式转发与非流式聚合。
                                </p>
                            )}
                            {isAnthropicOAuthForm && (
                                <p className="text-[12px] text-tx-3">
                                    默认指向 Anthropic 官方接口（
                                    <code className="font-mono">
                                        {DEFAULT_ANTHROPIC_OAUTH_BASE_URL}
                                    </code>
                                    ），使用 Bearer OAuth 认证并自动合并{' '}
                                    <code className="font-mono">anthropic-beta</code> 请求头。
                                </p>
                            )}
                        </div>
                        {!isOAuthForm && (
                            <div className="space-y-1.5">
                                <Label htmlFor="provider-key" required>
                                    API Key
                                </Label>
                                <Input
                                    id="provider-key"
                                    type="password"
                                    autoComplete="new-password"
                                    className="font-mono"
                                    value={formData.apiKey}
                                    onChange={(e) => changeConnection('apiKey', e.target.value)}
                                    placeholder="请输入上游 API Key"
                                    required
                                />
                            </div>
                        )}
                    </div>

                    {isOpenAIOAuthForm && editingId && (
                        <OpenAIOAuthPanel
                            providerId={editingId}
                            status={editingOAuth}
                            onStatusChange={handleOAuthStatusChange}
                        />
                    )}
                    {isAnthropicOAuthForm && editingId && (
                        <AnthropicOAuthPanel
                            providerId={editingId}
                            status={editingOAuth}
                            onStatusChange={handleOAuthStatusChange}
                        />
                    )}

                    {formData.type === 'openai' && !isOAuthForm && (
                        <div className="space-y-1.5">
                            <Label htmlFor="upstream-protocol">上游接口协议</Label>
                            <Select
                                id="upstream-protocol"
                                value={formData.openaiProtocol || 'auto'}
                                onChange={(e) =>
                                    setFormData((prev) => ({
                                        ...prev,
                                        openaiProtocol: e.target.value as Provider['openaiProtocol'],
                                        headerPolicy: e.target.value === 'chat_completions' && prev.headerPolicy?.mode === 'codex'
                                            ? { ...prev.headerPolicy, mode: 'minimal' }
                                            : prev.headerPolicy,
                                    }))
                                }
                            >
                                {Object.entries(protocolNames).map(([value, label]) => (
                                    <option key={value} value={value}>
                                        {label}
                                    </option>
                                ))}
                            </Select>
                            <p className="text-[12px] text-tx-3">
                                自动模式按客户端协议转发，Anthropic 请求转为 Chat；上游仅支持单一接口时请手动指定。
                            </p>
                        </div>
                    )}

                    <ModelSelector
                        key={`${connectionVersion}-${editingURL}-${editingId ?? 'new'}-${Boolean(editingOAuth?.connected)}`}
                        provider={editingURL ? { ...formData, baseURL: '' } : formData}
                        providerId={editingId}
                        oauthConnected={Boolean(editingOAuth?.connected)}
                        onChange={(models) => {
                            setUseDynamicModels(false)
                            setFormData((prev) => ({ ...prev, models }))
                        }}
                    />

                    {!hasModels && (
                        <Checkbox
                            checked={useDynamicModels}
                            onCheckedChange={setUseDynamicModels}
                            label={
                                <span className="text-[12.5px] text-tx-2">
                                    不指定固定模型，查询时动态获取上游全部模型
                                </span>
                            }
                        />
                    )}

                    <div className="space-y-1.5">
                        {accessGroups.isSuccess ? <>
                            <GroupPicker title="所属供应商分组"
                                items={accessGroups.data.map(g => ({ id: g.id, label: g.name + (g.enabled ? '' : '（已停用）') }))}
                                selected={memberships}
                                onChange={providerGroupIds => setFormData({ ...formData, providerGroupIds })} />
                            {!memberships.length && <p className="text-[12px] text-warn">未分组的渠道无法被网关密钥使用。</p>}
                        </> : <p className="text-[12px] text-tx-2">{accessGroups.isError ? '分组加载失败，保存时将保留原有分组。' : '正在加载分组…'}</p>}
                    </div>

                    <div className="grid gap-3 sm:grid-cols-2">
                        <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                            <div>
                                <div className="text-[13px] font-semibold text-tx">启用渠道</div>
                                <div className="text-[11.5px] text-tx-2">允许网关转发至该渠道</div>
                            </div>
                            <Switch
                                checked={formData.enabled}
                                onCheckedChange={(enabled) =>
                                    setFormData((prev) => ({ ...prev, enabled }))
                                }
                                ariaLabel="启用渠道"
                            />
                        </div>
                        <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                            <div>
                                <div className="text-[13px] font-semibold text-tx">设为默认</div>
                                <div className="text-[11.5px] text-tx-2">未命中路由规则时兜底</div>
                            </div>
                            <Switch
                                tone="accent"
                                checked={formData.isDefault}
                                onCheckedChange={(isDefault) =>
                                    setFormData((prev) => ({ ...prev, isDefault }))
                                }
                                ariaLabel="设为默认"
                            />
                        </div>
                    </div>

                    <h3 className="border-t border-line pt-4 text-sm font-semibold">高级设置</h3>
                    <FormSection icon={Gauge} title="超时与并发"
                        summary={[(formData.timeoutMs / 1000) + 's', formData.maxConcurrency ? '并发 ' + formData.maxConcurrency : '不限并发', formData.concurrencyGroupId ? '共享组' : ''].filter(Boolean).join(' · ')}>
                        <div className="grid gap-3 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="provider-timeout">超时时间 (ms)</Label>
                                <Input surface="window"
                                    id="provider-timeout"
                                    type="number"
                                    min={1000}
                                    step={1000}
                                    value={formData.timeoutMs}
                                    onChange={(e) =>
                                        setFormData((prev) => ({
                                            ...prev,
                                            timeoutMs: parseInt(e.target.value, 10) || 60000,
                                        }))
                                    }
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="channel-limit">渠道并发上限</Label>
                                <Input surface="window" id="channel-limit" type="number" min={0} max={1000000} required
                                    value={formData.maxConcurrency ?? 0}
                                    onChange={(e) => setFormData({ ...formData, maxConcurrency: Number(e.target.value) })} />
                                <p className="text-[12px] text-tx-2">0 表示渠道自身不限。启用限制需要 Redis。</p>
                            </div>
                            <div className="space-y-1.5 sm:col-span-2">
                                <Label htmlFor="capacity-group">共享并发组</Label>
                                <Select surface="window" id="capacity-group" value={String(formData.concurrencyGroupId ?? 0)}
                                    onChange={(e) => setFormData({ ...formData, concurrencyGroupId: Number(e.target.value) })}>
                                    <option value="0">{isOAuthForm ? '自动按订阅账号共享' : '独立渠道'}</option>
                                    {groups.data?.map((group) => (
                                        <option key={group.id} value={String(group.id)}>{group.name} · 上限 {group.maxConcurrency}</option>
                                    ))}
                                </Select>
                                <p className="text-[12px] text-tx-2">
                                    {groups.isError ? '并发组读取失败，请重试。' : '在「负载均衡」管理共享组。渠道和共享组同时生效。'}
                                </p>
                            </div>
                            {isOAuthForm && !formData.concurrencyGroupId && (
                                <p className="text-[12px] text-tx-2 sm:col-span-2">
                                    同厂商同账号的自动分组渠道共享最小的非零上限。无账号 ID 时仅限制单个渠道，可手动选组。
                                </p>
                            )}
                        </div>
                    </FormSection>

                    <FormSection icon={Globe} title="出站网络代理"
                        summary={formData.proxyMode === 'custom' ? '渠道独立代理' : formData.proxyMode === 'direct' ? '强制直连' : '跟随全局代理'}>
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex items-center gap-1.5 text-[13px] font-semibold text-tx">
                                <span>代理模式</span>
                            </div>
                            <Button
                                type="button"
                                size="sm"
                                variant="surface"
                                disabled={
                                    proxyProbeMutation.isPending ||
                                    (formData.proxyMode === 'custom' && !formData.proxyURL?.trim())
                                }
                                onClick={() =>
                                    proxyProbeMutation.mutate({
                                        mode: formData.proxyMode || 'global',
                                        proxyURL:
                                            formData.proxyMode === 'custom'
                                                ? formData.proxyURL?.trim()
                                                : undefined,
                                        targetURL:
                                            formData.baseURL.trim() ||
                                            (formData.type === 'anthropic'
                                                ? DEFAULT_ANTHROPIC_OAUTH_BASE_URL
                                                : 'https://auth.openai.com/.well-known/openid-configuration'),
                                    })
                                }
                            >
                                <Activity
                                    className={
                                        proxyProbeMutation.isPending ? 'animate-pulse' : undefined
                                    }
                                />
                                {proxyProbeMutation.isPending ? '测试中…' : '测试连通性'}
                            </Button>
                        </div>
                        <SegmentedControl
                            equal
                            size="form"
                            ariaLabel="渠道代理模式"
                            value={formData.proxyMode || 'global'}
                            onChange={(val) => {
                                const next = val as ProviderProxyMode
                                setProxyProbe(null)
                                setFormData((prev) => ({
                                    ...prev,
                                    proxyMode: next,
                                    proxyURL: next === 'custom' ? prev.proxyURL || '' : '',
                                }))
                            }}
                            options={[
                                { value: 'global', label: '跟随全局' },
                                { value: 'custom', label: '独立代理' },
                                { value: 'direct', label: '直连' },
                            ]}
                        />
                        {formData.proxyMode === 'custom' && (
                            <div className="space-y-1.5">
                                <Label htmlFor="provider-proxy-url" required>
                                    独立代理地址
                                </Label>
                                <Input
                                    id="provider-proxy-url"
                                    surface="window"
                                    className="font-mono"
                                    value={formData.proxyURL || ''}
                                    onChange={(e) => {
                                        setProxyProbe(null)
                                        setFormData((prev) => ({
                                            ...prev,
                                            proxyURL: e.target.value,
                                        }))
                                    }}
                                    placeholder="http://127.0.0.1:7890 或 socks5://user:pass@1.2.3.4:1080"
                                    required
                                />
                            </div>
                        )}
                        <p className="text-[11.5px] leading-relaxed text-tx-3">
                            {formData.proxyMode === 'custom'
                                ? '支持 http / https / socks5 / socks5h，自动覆盖该渠道的推理转发、模型探测与 OAuth 授权/自动刷新全链路。'
                                : formData.proxyMode === 'direct'
                                  ? '忽略全局代理与环境变量直接连接上游，适合国内直连或内网自建模型服务。'
                                  : '默认继承「系统设置 → 全局代理」配置；全局代理关闭时自动回退进程环境变量。'}
                        </p>
                        {proxyProbe && (
                            <div
                                className={`rounded-[10px] px-3 py-2 text-[12px] ${
                                    proxyProbe.ok
                                        ? 'bg-ok-soft text-ok'
                                        : 'bg-err-soft text-err'
                                }`}
                            >
                                {proxyProbe.message}（出口：{proxyProbe.effectiveProxy}）
                            </div>
                        )}
                    </FormSection>

                    <ProviderHeaders
                        policy={formData.headerPolicy ?? { mode: 'minimal' }}
                        type={formData.type}
                        protocol={formData.openaiProtocol}
                        oauth={isOAuthForm}
                        onChange={(headerPolicy) => setFormData((prev) => ({ ...prev, headerPolicy }))}
                    />

                </form>
            </Dialog>

            <ConfirmDialog
                open={!!deletingProvider}
                onClose={() => setDeletingProvider(null)}
                onConfirm={() => deletingProvider && deleteMutation.mutate(deletingProvider.id)}
                loading={deleteMutation.isPending}
                destructive
                title="删除提供商"
                confirmLabel="确认删除"
                description={
                    <>
                        确定要删除提供商 <strong className="text-tx">{deletingProvider?.name}</strong>{' '}
                        吗？删除后关联的路由与 OAuth 凭据将一并失效。
                    </>
                }
            />
        </div>
    )
}
