import apiClient from './client'
import type {
    Provider,
    ProviderGroup,
    GroupAccess,
    GroupUser,
    PaginatedResponse,
    AvailableGroup,
    ProviderGroupLoad,
    ProviderOAuthStatus,
    ProviderProxyMode,
    GlobalProxySettings,
    ProxyProbeResult,
    OpenAIPKCEStartResult,
    OAuthProvidersOverview,
    QuotaReport,
    QuotaRefreshResult,
    BatchRefreshResult,
    BatchProbeResult,
    CreateProviderRequest,
    RoutingRule,
    CreateRoutingRuleRequest,
    ChannelLoad,
    SchedulerPreferences,
    RequestLoads,
    ConcurrencyGroup,
    LoadBalanceGroup,
    CreateLoadBalanceGroupRequest,
    APIKey,
    CreateAPIKeyRequest,
    DashboardStats,
    DashboardTrend,
    Traffic,
    ApiResponse,
    User,
    LoginRequest,
    LoginResponse,
    RegisterRequest,
    UpdateProfileRequest,
    ChangePasswordRequest,
    UsageStats,
    DailyUsage,
    CatalogPrice,
    ModelRate,
    CreateModelRateRequest,
    Wallet,
    WalletSummary,
    WalletTransaction,
    ModelWithPricing,
    ModelCatalog,
} from '@/types'

// ========== Auth API ==========

type RegisteredUser = Pick<User, 'id' | 'username' | 'email' | 'role'>

export const authApi = {
    login: async (data: LoginRequest): Promise<ApiResponse<LoginResponse>> => {
        const res = await apiClient.post<ApiResponse<LoginResponse>>('/auth/login', data)
        return res.data
    },

    register: async (data: RegisterRequest): Promise<ApiResponse<RegisteredUser>> => {
        const res = await apiClient.post<ApiResponse<RegisteredUser>>('/auth/register', data)
        return res.data
    },
}

// ========== Model API (User) ==========

export const modelApi = {
    catalog: async (scope: 'admin' | 'user', signal: AbortSignal) => {
        const res = await apiClient.get<ApiResponse<ModelCatalog>>(`/${scope}/model-catalog`, {
            signal,
            timeout: 15000,
        })
        return res.data.data
    },

    listAvailable: async (): Promise<string[]> => {
        const res = await apiClient.get<ApiResponse<string[]>>('/user/models')
        return res.data.data
    },

    listWithPricing: async (): Promise<ModelWithPricing[]> => {
        const res = await apiClient.get<ApiResponse<ModelWithPricing[]>>('/user/models-with-pricing')
        return res.data.data
    },
}

// ========== User API ==========

export const userApi = {
    getProfile: async (): Promise<User> => {
        const res = await apiClient.get<ApiResponse<User>>('/user/profile')
        return res.data.data
    },

    updateProfile: async (data: UpdateProfileRequest): Promise<User> => {
        const res = await apiClient.put<ApiResponse<User>>('/user/profile', data)
        return res.data.data
    },

    changePassword: async (data: ChangePasswordRequest): Promise<void> => {
        await apiClient.put('/user/password', data)
    },

    listKeys: async (): Promise<APIKey[]> => {
        const res = await apiClient.get<ApiResponse<APIKey[]>>('/user/api-keys')
        return res.data.data
    },

    createKey: async (data: CreateAPIKeyRequest): Promise<{ data: APIKey; key: string }> => {
        const res = await apiClient.post<ApiResponse<{ data: APIKey; key: string }>>('/user/api-keys', data)
        return res.data.data
    },

    updateKey: async (id: number, data: CreateAPIKeyRequest): Promise<void> => {
        await apiClient.put(`/user/api-keys/${id}`, data)
    },

    revealKey: async (id: number): Promise<string> => {
        const res = await apiClient.post<ApiResponse<{ key: string }>>(`/user/api-keys/${id}/reveal`)
        return res.data.data.key
    },

    deleteKey: async (id: number): Promise<void> => {
        await apiClient.delete(`/user/api-keys/${id}`)
    },

    getWallet: async (): Promise<Wallet> => {
        const res = await apiClient.get<ApiResponse<Wallet>>('/user/wallet')
        return res.data.data
    },

    getWalletSummary: async (): Promise<WalletSummary> => {
        const res = await apiClient.get<ApiResponse<WalletSummary>>('/user/wallet/summary')
        return res.data.data
    },

    getTransactions: async (page = 1, size = 20): Promise<{ data: WalletTransaction[]; total: number }> => {
        const res = await apiClient.get<ApiResponse<{ data: WalletTransaction[]; total: number }>>(
            `/user/wallet/transactions?page=${page}&size=${size}`,
        )
        return res.data.data
    },

    getUsage: async (): Promise<UsageStats> => {
        const res = await apiClient.get<ApiResponse<UsageStats>>('/user/usage')
        return res.data.data
    },

    getDailyUsage: async (days: number = 30): Promise<DailyUsage[]> => {
        const res = await apiClient.get<ApiResponse<DailyUsage[]>>(`/user/usage/daily?days=${days}`)
        return res.data.data
    },
}

export const apiKeyApi = {
    list: userApi.listKeys,
    create: userApi.createKey,
    update: userApi.updateKey,
    reveal: userApi.revealKey,
    delete: userApi.deleteKey,
}

// ========== Admin API (Providers) ==========

export const providerApi = {
    fetchModels: async (
        {
            type,
            baseURL,
            apiKey,
            headerPolicy,
            proxyMode,
            proxyURL,
        }: Pick<
            CreateProviderRequest,
            'type' | 'baseURL' | 'apiKey' | 'headerPolicy' | 'proxyMode' | 'proxyURL'
        >,
        signal: AbortSignal,
    ): Promise<string[]> => {
        const res = await apiClient.post<ApiResponse<{ models: string[] }>>(
            '/admin/providers/fetch-models',
            { type, baseURL, apiKey, headerPolicy, proxyMode, proxyURL },
            { signal },
        )
        return res.data.data.models
    },

    fetchModelsById: async (id: number, signal: AbortSignal, refresh = true): Promise<string[]> => {
        const res = await apiClient.post<ApiResponse<{ models: string[] }>>(
            `/admin/providers/${id}/fetch-models`,
            {},
            { signal, params: { refresh: refresh ? 1 : 0 }, timeout: 15000 },
        )
        return res.data.data.models
    },

    startOpenAIOAuth: async (id: number): Promise<OpenAIPKCEStartResult> => {
        const res = await apiClient.post<ApiResponse<OpenAIPKCEStartResult>>(
            `/admin/providers/${id}/oauth/openai/start`,
        )
        return res.data.data
    },

    completeOpenAIOAuth: async (
        id: number,
        data: { callbackURL?: string; code?: string; state?: string },
    ): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/openai/complete`,
            data,
        )
        return res.data.data
    },

    importOpenAIAuthJson: async (id: number, authJson: string): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/openai/import`,
            { authJson },
        )
        return res.data.data
    },

    refreshOpenAIOAuth: async (id: number): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/openai/refresh`,
        )
        return res.data.data
    },

    disconnectOpenAIOAuth: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/providers/${id}/oauth/openai`)
    },

    startAnthropicOAuth: async (id: number): Promise<OpenAIPKCEStartResult> => {
        const res = await apiClient.post<ApiResponse<OpenAIPKCEStartResult>>(
            `/admin/providers/${id}/oauth/anthropic/start`,
        )
        return res.data.data
    },

    completeAnthropicOAuth: async (
        id: number,
        data: { callbackURL?: string; code?: string; state?: string },
    ): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/anthropic/complete`,
            data,
        )
        return res.data.data
    },

    importAnthropicAuth: async (id: number, authInput: string): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/anthropic/import`,
            { authInput },
        )
        return res.data.data
    },

    refreshAnthropicOAuth: async (id: number): Promise<ProviderOAuthStatus> => {
        const res = await apiClient.post<ApiResponse<ProviderOAuthStatus>>(
            `/admin/providers/${id}/oauth/anthropic/refresh`,
        )
        return res.data.data
    },

    disconnectAnthropicOAuth: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/providers/${id}/oauth/anthropic`)
    },

    list: async (): Promise<Provider[]> => {
        const res = await apiClient.get<ApiResponse<Provider[]>>('/admin/providers')
        return res.data.data
    },

    get: async (id: number): Promise<Provider> => {
        const res = await apiClient.get<ApiResponse<Provider>>(`/admin/providers/${id}`)
        return res.data.data
    },

    create: async (data: CreateProviderRequest): Promise<Provider> => {
        const res = await apiClient.post<ApiResponse<Provider>>('/admin/providers', data)
        return res.data.data
    },

    update: async (id: number, data: CreateProviderRequest): Promise<Provider> => {
        const res = await apiClient.put<ApiResponse<Provider>>(`/admin/providers/${id}`, data)
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/providers/${id}`)
    },
}

// ========== Admin API (OAuth Credentials Center) ==========

export interface NewSubscription {
    costMultiplier?: number | null
    type: 'openai' | 'anthropic'
    callbackURL?: string
    state?: string
    authInput?: string
    providerGroupIds: number[]
    proxyMode: ProviderProxyMode
    proxyURL?: string
    maxConcurrency: number
    enabled: boolean
}

export const oauthProvidersApi = {
    start: async (type: NewSubscription['type']) => {
        const res = await apiClient.post<ApiResponse<OpenAIPKCEStartResult>>('/admin/oauth-providers/start', { type })
        return res.data.data
    },
    create: async (input: NewSubscription) => {
        const res = await apiClient.post<ApiResponse<{ id: number; name: string; reloaded: boolean }>>(
            '/admin/oauth-providers', input, { timeout: 45000 },
        )
        return res.data.data
    },
    quotas: async (signal: AbortSignal) =>
        (await apiClient.get<ApiResponse<QuotaReport>>('/admin/oauth-providers/quota', { signal })).data.data,
    refreshQuota: async (id: number) => {
        await apiClient.post(`/admin/oauth-providers/${id}/quota`)
    },
    batchQuota: async (providerIds: number[], missingOnly: boolean) => {
        const res = await apiClient.post<ApiResponse<QuotaRefreshResult>>(
            '/admin/oauth-providers/batch-quota', { providerIds, missingOnly }, { timeout: 60000 },
        )
        return res.data.data
    },
    overview: async (): Promise<OAuthProvidersOverview> => {
        const res = await apiClient.get<ApiResponse<OAuthProvidersOverview>>('/admin/oauth-providers')
        return res.data.data
    },

    batchRefresh: async (data?: {
        providerIds?: number[]
        mode?: 'expiring' | 'force'
        expiringHours?: number
    }): Promise<BatchRefreshResult> => {
        const res = await apiClient.post<ApiResponse<BatchRefreshResult>>(
            '/admin/oauth-providers/batch-refresh',
            data ?? {},
            { timeout: 60000 },
        )
        return res.data.data
    },

    batchProbe: async (providerIds?: number[]): Promise<BatchProbeResult> => {
        const res = await apiClient.post<ApiResponse<BatchProbeResult>>(
            '/admin/oauth-providers/batch-probe',
            providerIds?.length ? { providerIds } : {},
            { timeout: 60000 },
        )
        return res.data.data
    },

    batchSetEnabled: async (
        providerIds: number[],
        enabled: boolean,
    ): Promise<{ updated: number; enabled: boolean }> => {
        const res = await apiClient.post<ApiResponse<{ updated: number; enabled: boolean }>>(
            '/admin/oauth-providers/batch-enabled',
            { providerIds, enabled },
        )
        return res.data.data
    },
}

// ========== Admin API (Routing Rules) ==========

export const routingRuleApi = {
    list: async (): Promise<RoutingRule[]> => {
        const res = await apiClient.get<ApiResponse<RoutingRule[]>>('/admin/routing-rules')
        return res.data.data
    },

    create: async (data: CreateRoutingRuleRequest): Promise<RoutingRule> => {
        const res = await apiClient.post<ApiResponse<RoutingRule>>('/admin/routing-rules', data)
        return res.data.data
    },

    update: async (id: number, data: CreateRoutingRuleRequest): Promise<RoutingRule> => {
        const res = await apiClient.put<ApiResponse<RoutingRule>>(`/admin/routing-rules/${id}`, data)
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/routing-rules/${id}`)
    },
}

// ========== Admin API (Load Balance) ==========

export const schedulingApi = {
    requestLoads: async (scope: 'admin/users' | 'admin/api-keys' | 'user/api-keys', signal: AbortSignal) =>
        (await apiClient.get<ApiResponse<RequestLoads>>(`/${scope}/load`, { signal })).data.data,
    setSticky: async ({ id, enabled }: { id: number; enabled: boolean }) => {
        await apiClient.put(`/admin/load-balance-groups/${id}/sticky`, { enabled })
    },
    preferences: async () => {
        const res = await apiClient.get<ApiResponse<SchedulerPreferences>>('/admin/settings/scheduler')
        return res.data.data
    },
    updatePreferences: async (settings: SchedulerPreferences) => {
        const res = await apiClient.put<ApiResponse<SchedulerPreferences>>(
            '/admin/settings/scheduler',
            settings,
        )
        return res.data.data
    },
    loads: async () => {
        const res = await apiClient.get<ApiResponse<Record<number, ChannelLoad>>>('/admin/providers/load')
        return res.data.data
    },
    groups: async () => {
        const res = await apiClient.get<ApiResponse<ConcurrencyGroup[]>>('/admin/concurrency-groups')
        return res.data.data
    },
    save: async ({ id, name, maxConcurrency }: ConcurrencyGroup) => {
        const path = '/admin/concurrency-groups'
        const data = { name, maxConcurrency }
        if (id) await apiClient.put(`${path}/${id}`, data)
        else await apiClient.post(path, data)
    },
    remove: async (id: number) => {
        await apiClient.delete(`/admin/concurrency-groups/${id}`)
    },
}

export const loadBalanceApi = {
    listGroups: async (): Promise<LoadBalanceGroup[]> => {
        const res = await apiClient.get<ApiResponse<LoadBalanceGroup[]>>('/admin/load-balance-groups')
        return res.data.data
    },

    createGroup: async (data: CreateLoadBalanceGroupRequest): Promise<LoadBalanceGroup> => {
        const res = await apiClient.post<ApiResponse<LoadBalanceGroup>>('/admin/load-balance-groups', data)
        return res.data.data
    },

    updateGroup: async (id: number, data: CreateLoadBalanceGroupRequest): Promise<LoadBalanceGroup> => {
        const res = await apiClient.put<ApiResponse<LoadBalanceGroup>>(
            `/admin/load-balance-groups/${id}`,
            data,
        )
        return res.data.data
    },

    deleteGroup: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/load-balance-groups/${id}`)
    },
}

// ========== Admin API (Model Rates) ==========

export const modelRateApi = {
    catalog: async (signal: AbortSignal): Promise<CatalogPrice[]> => {
        const res = await apiClient.get<ApiResponse<CatalogPrice[]>>('/admin/model-rates/catalog', {
            signal,
            timeout: 20000,
        })
        return res.data.data
    },

    list: async (): Promise<ModelRate[]> => {
        const res = await apiClient.get<ApiResponse<ModelRate[]>>('/admin/model-rates')
        return res.data.data
    },

    create: async (data: CreateModelRateRequest): Promise<ModelRate> => {
        const res = await apiClient.post<ApiResponse<ModelRate>>('/admin/model-rates', data)
        return res.data.data
    },

    update: async (id: number, data: CreateModelRateRequest): Promise<ModelRate> => {
        const res = await apiClient.put<ApiResponse<ModelRate>>(`/admin/model-rates/${id}`, data)
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/model-rates/${id}`)
    },
}

// ========== Admin API (API Keys) ==========

export const adminApiKeyApi = {
    setConcurrency: async ({ id, maxConcurrency }: { id: number; maxConcurrency: number }) => {
        await apiClient.put(`/admin/api-keys/${id}/concurrency`, { maxConcurrency })
    },
    setGroup: async ({ id, providerGroupId }: { id: number; providerGroupId: number }) => {
        await apiClient.put(`/admin/api-keys/${id}/provider-group`, { providerGroupId })
    },

    list: async (): Promise<APIKey[]> => {
        const res = await apiClient.get<ApiResponse<APIKey[]>>('/admin/api-keys')
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/api-keys/${id}`)
    },
}

// ========== Admin API (Users) ==========

export const adminUserApi = {
    list: async (): Promise<User[]> => {
        const res = await apiClient.get<ApiResponse<User[]>>('/admin/users')
        return res.data.data
    },

    update: async (
        id: number,
        data: { email: string; role: string; status: string; maxConcurrency?: number },
    ): Promise<User> => {
        const res = await apiClient.put<ApiResponse<User>>(`/admin/users/${id}`, data)
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/users/${id}`)
    },

    topUp: async (id: number, amount: number): Promise<void> => {
        await apiClient.post(`/admin/users/${id}/top-up`, { amount })
    },
}

// ========== Dashboard API ==========

export const dashboardApi = {
    getStats: async (): Promise<DashboardStats> => {
        const res = await apiClient.get<ApiResponse<DashboardStats>>('/admin/dashboard/stats')
        return res.data.data
    },
    getTrend: async (period: string, signal: AbortSignal): Promise<DashboardTrend> => {
        const res = await apiClient.get<ApiResponse<DashboardTrend>>('/admin/dashboard/trend', {
            params: { period }, signal,
        })
        return res.data.data
    },
}

export const trafficApi = {
    admin: async (): Promise<Traffic> => {
        const res = await apiClient.get<ApiResponse<Traffic>>('/admin/traffic')
        return res.data.data
    },
    user: async (): Promise<Traffic> => {
        const res = await apiClient.get<ApiResponse<Traffic>>('/user/traffic')
        return res.data.data
    },
}

// ========== Admin API (Proxy Settings) ==========

export const proxySettingsApi = {
    get: async (): Promise<GlobalProxySettings> => {
        const res = await apiClient.get<ApiResponse<GlobalProxySettings>>('/admin/settings/proxy')
        return res.data.data
    },

    update: async (data: {
        enabled: boolean
        url: string
        noProxy: string
    }): Promise<GlobalProxySettings> => {
        const res = await apiClient.put<ApiResponse<GlobalProxySettings>>('/admin/settings/proxy', data)
        return res.data.data
    },

    test: async (data: {
        mode?: ProviderProxyMode
        proxyURL?: string
        targetURL?: string
    }): Promise<ProxyProbeResult> => {
        const res = await apiClient.post<ApiResponse<ProxyProbeResult>>(
            '/admin/settings/proxy/test',
            data,
            { timeout: 20000 },
        )
        return res.data.data
    },
}

export const providerGroupApi = {
    list: async () =>
        (await apiClient.get<ApiResponse<ProviderGroup[]>>('/admin/provider-groups')).data.data,
    available: async () =>
        (await apiClient.get<ApiResponse<AvailableGroup[]>>('/user/provider-groups')).data.data,
    models: async (providerGroupId: number) =>
        (await apiClient.get<ApiResponse<string[]>>('/user/models', { params: { providerGroupId } })).data
            .data,
    loads: async () =>
        (await apiClient.get<ApiResponse<Record<number, ProviderGroupLoad>>>('/admin/provider-groups/load'))
            .data.data,
    save: async ({ id, ...data }: ProviderGroup) => {
        const res = id
            ? await apiClient.put<ApiResponse<ProviderGroup>>(`/admin/provider-groups/${id}`, data)
            : await apiClient.post<ApiResponse<ProviderGroup>>('/admin/provider-groups', data)
        return res.data.data
    },
    remove: async (id: number) => {
        await apiClient.delete(`/admin/provider-groups/${id}`)
    },
    access: async (id: number) =>
        (await apiClient.get<ApiResponse<GroupAccess>>(`/admin/users/${id}/provider-groups`)).data.data,
    authorize: async ({
        id,
        ...data
    }: { id: number } & Pick<GroupAccess, 'providerGroupIds' | 'restrictPublicGroups'>) => {
        await apiClient.put(`/admin/users/${id}/provider-groups`, data)
    },
    users: async (
        id: number,
        params: { q: string; page: number; pageSize: number; grantedOnly: boolean },
        signal: AbortSignal,
    ) =>
        (
            await apiClient.get<ApiResponse<PaginatedResponse<GroupUser>>>(
                `/admin/provider-groups/${id}/users`,
                { params, signal },
            )
        ).data.data,
    changeUsers: async ({ id, ...data }: { id: number; addUserIds: number[]; removeUserIds: number[] }) => {
        await apiClient.patch(`/admin/provider-groups/${id}/users`, data)
    },
}
