import apiClient from './client'
import type {
    Provider,
    ProviderOAuthStatus,
    ProviderProxyMode,
    GlobalProxySettings,
    ProxyProbeResult,
    OpenAIPKCEStartResult,
    OAuthProvidersOverview,
    BatchRefreshResult,
    BatchProbeResult,
    CreateProviderRequest,
    RoutingRule,
    CreateRoutingRuleRequest,
    LoadBalanceGroup,
    CreateLoadBalanceGroupRequest,
    APIKey,
    CreateAPIKeyRequest,
    DashboardStats,
    ApiResponse,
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

} from '@/types'

// ========== Auth API ==========

export const authApi = {
    login: async (data: LoginRequest): Promise<ApiResponse<LoginResponse>> => {
        const res = await apiClient.post<ApiResponse<{ data: LoginResponse }>>('/auth/login', data)
        // Backend returns: { data: { ... } }, but wait, let's check backend response structure.
        // auth.go Login: c.JSON(http.StatusOK, gin.H{"data": LoginResponse{...}})
        // So response.data is { data: { ... } }
        // Our ApiResponse type is { data: T, ... }
        // So existing type works if we just cast it right.
        return res.data as any
    },

    register: async (data: RegisterRequest): Promise<ApiResponse<any>> => {
        const res = await apiClient.post<ApiResponse<any>>('/auth/register', data)
        return res.data
    },
}

// ========== Model API (User) ==========

export const modelApi = {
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
    getProfile: async (): Promise<UserResponse> => {
        const res = await apiClient.get<ApiResponse<UserResponse>>('/user/profile')
        return res.data.data
    },

    updateProfile: async (data: UpdateProfileRequest): Promise<UserResponse> => {
        const res = await apiClient.put<ApiResponse<UserResponse>>('/user/profile', data)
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

    getTransactions: async (page = 1, size = 20): Promise<{ data: WalletTransaction[], total: number }> => {
        const res = await apiClient.get<ApiResponse<{ data: WalletTransaction[], total: number }>>(`/user/wallet/transactions?page=${page}&size=${size}`)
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

interface UserResponse {
    id: number
    username: string
    email: string
    role: 'user' | 'admin'
    status: 'active' | 'disabled' | 'pending'
    createdAt: number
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

    fetchModelsById: async (id: number, signal: AbortSignal): Promise<string[]> => {
        const res = await apiClient.post<ApiResponse<{ models: string[] }>>(
            `/admin/providers/${id}/fetch-models`,
            {},
            { signal },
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

export const oauthProvidersApi = {
    overview: async (): Promise<OAuthProvidersOverview> => {
        const res = await apiClient.get<ApiResponse<OAuthProvidersOverview>>(
            '/admin/oauth-providers',
        )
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
        const res = await apiClient.put<ApiResponse<LoadBalanceGroup>>(`/admin/load-balance-groups/${id}`, data)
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
            signal, timeout: 20000,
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
    list: async (): Promise<UserResponse[]> => {
        const res = await apiClient.get<ApiResponse<UserResponse[]>>('/admin/users')
        return res.data.data
    },

    update: async (id: number, data: { email: string, role: string, status: string }): Promise<UserResponse> => {
        const res = await apiClient.put<ApiResponse<UserResponse>>(`/admin/users/${id}`, data)
        return res.data.data
    },

    delete: async (id: number): Promise<void> => {
        await apiClient.delete(`/admin/users/${id}`)
    },

    topUp: async (id: number, amount: number): Promise<void> => {
        await apiClient.post(`/admin/users/${id}/top-up`, { amount })
    }
}


// ========== Dashboard API ==========

export const dashboardApi = {
    getStats: async (): Promise<DashboardStats> => {
        const res = await apiClient.get<ApiResponse<DashboardStats>>('/admin/dashboard/stats')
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
        const res = await apiClient.put<ApiResponse<GlobalProxySettings>>(
            '/admin/settings/proxy',
            data,
        )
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
