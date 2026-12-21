// Provider 类型定义
export type ProviderAuthType = 'api_key' | 'openai_oauth' | 'anthropic_oauth'
export type ProviderProxyMode = 'global' | 'direct' | 'custom'

export interface GlobalProxySettings {
    enabled: boolean
    url: string
    noProxy: string
    envFallback?: string
}

export interface ProxyProbeResult {
    ok: boolean
    statusCode?: number
    latencyMs: number
    effectiveProxy: string
    targetURL: string
    message: string
}

export interface ProviderOAuthStatus {
    connected: boolean
    hasRefreshToken?: boolean
    authMethod?: string
    accountId?: string
    email?: string
    planType?: string
    expiresAt?: string
    lastRefreshedAt?: string
    status?: string
    lastError?: string
    retryCount?: number
    nextRefreshAfter?: string
    isolated?: boolean
    isolatedReason?: string
    cooldownUntil?: string
    cooldownReason?: string
}

export interface OAuthProvidersSummary {
    total: number
    connected: number
    active: number
    expiringSoon: number
    attention: number
    unbound: number
}

export interface OAuthRefreshJobSnapshot {
    enabled: boolean
    intervalSeconds: number
    lastRunAt?: string
    lastChecked: number
    lastRefreshed: number
    lastFailed: number
    lastError?: string
}

export interface OAuthProvidersOverview {
    items: Provider[]
    summary: OAuthProvidersSummary
    job: OAuthRefreshJobSnapshot
}

export interface BatchRefreshItem {
    providerId: number
    providerName: string
    providerType: string
    outcome: 'refreshed' | 'skipped' | 'failed'
    message?: string
    status?: ProviderOAuthStatus
}

export interface BatchRefreshResult {
    total: number
    refreshed: number
    skipped: number
    failed: number
    items: BatchRefreshItem[]
}

export interface BatchProbeItem {
    providerId: number
    providerName: string
    providerType: string
    outcome: 'ok' | 'skipped' | 'failed'
    message?: string
    modelCount: number
    models?: string[]
    latencyMs: number
}

export interface BatchProbeResult {
    total: number
    ok: number
    skipped: number
    failed: number
    items: BatchProbeItem[]
}

export interface OpenAIPKCEStartResult {
    authorizeURL: string
    state: string
    redirectURI: string
    expiresIn: number
}

export interface HeaderPolicy {
    mode:
        | 'auto'
        | 'minimal'
        | 'codex'
        | 'claude_code'
        | 'custom'
        | 'account_lock'
        | 'official_only'
    pass?: string[]
    set?: { name: string; value: string }[]
}

export interface Provider {
    id: number
    name: string
    type: string // openai, anthropic
    authType?: ProviderAuthType
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    headerPolicy?: HeaderPolicy
    apiKey: string
    baseURL: string
    proxyMode?: ProviderProxyMode
    proxyURL?: string
    models?: string[] // Optional list of models
    timeoutMs: number
    isDefault: boolean
    enabled: boolean
    oauth?: ProviderOAuthStatus
    createdAt: number
    updatedAt: number
}

export interface CreateProviderRequest {
    name: string
    type: string
    authType?: ProviderAuthType
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    headerPolicy?: HeaderPolicy
    apiKey: string
    baseURL: string
    proxyMode?: ProviderProxyMode
    proxyURL?: string
    models?: string[]
    timeoutMs: number
    isDefault: boolean
    enabled: boolean
}

// 路由规则类型定义
export interface RoutingRule {
    id: number
    ruleType: string
    pattern: string
    providerName: string
    actualModel: string
    priority: number
    enabled: boolean
    createdAt: string
    updatedAt: string
}

export interface CreateRoutingRuleRequest {
    ruleType: string
    pattern: string
    providerName: string
    actualModel?: string
    priority?: number
    enabled?: boolean
}

// 负载均衡类型定义
export interface LoadBalanceGroup {
    id: number
    name: string
    modelPattern: string
    strategy: string
    enabled: boolean
    createdAt: string
    updatedAt: string
}

export interface CreateLoadBalanceGroupRequest {
    name: string
    modelPattern: string
    strategy: string
    enabled?: boolean
}

// API Key 类型定义
export interface APIKey {
    allowedIps?: string[] | null
    allowedModels?: string[] | null
    id: number
    userId?: number
    key: string
    name: string
    enabled: boolean
    quota: number | null
    usedAmount: number
    createdAt: string
    expiresAt?: string
}

export interface CreateAPIKeyRequest {
    allowedIps?: string[]
    allowedModels?: string[]
    name: string
    enabled?: boolean
    quota?: number
    expiresAt?: string
}

// 仪表盘统计类型定义
export interface DashboardStats {
    userCount: number
    apiKeyCount: number
    usage: UsageStats
    platformWallet: WalletSummary
}

// API 响应类型
export interface ApiResponse<T> {
    data: T
    message?: string
    error?: string
}

// ========== Auth & User Types ==========

export interface User {
    id: number
    username: string
    email: string
    role: 'user' | 'admin'
    status: 'active' | 'disabled' | 'pending'
    createdAt: number
}

export interface LoginResponse {
    token: string
    userId: number
    username: string
    role: string
}

export interface LoginRequest {
    username: string
    password: string
}

export interface RegisterRequest {
    username: string
    email: string
    password: string
}

export interface UpdateProfileRequest {
    email: string
}

export interface ChangePasswordRequest {
    oldPassword: string
    newPassword: string
}

export interface UsageStats {
    totalRequests: number
    totalInputTokens: number
    totalOutputTokens: number
    avgLatencyMs: number
    successCount: number
    errorCount: number
}

export interface DailyUsage {
    date: string
    requests: number
    inputTokens: number
    outputTokens: number
}
// ========== Model Rate ==========

export interface RateTier {
    aboveTokens: number
    promptPrice: number
    completionPrice: number
}

export interface CatalogPrice {
    tiers?: RateTier[] | null
    providerId: string
    provider: string
    modelId: string
    name: string
    input: number
    output: number
    tiered?: boolean
    deprecated?: boolean
}

export interface ModelRate {
    tiers?: RateTier[] | null
    id: number
    modelPattern: string
    promptPrice: number
    completionPrice: number
    enabled: boolean
    createdAt: string
    updatedAt: string
}

export interface CreateModelRateRequest {
    tiers?: RateTier[] | null
    modelPattern: string
    promptPrice: number
    completionPrice: number
    enabled: boolean
}

export interface ModelWithPricing {
    tiers?: RateTier[] | null
    modelName: string
    promptPrice: number
    completionPrice: number
}

// ========== Wallet ==========

export interface WalletSummary {
    balance: number
    usedBalance: number
}

export interface Wallet {
    id: number
    userId: number
    balance: number
    updatedAt: string
}

export interface WalletTransaction {
    id: number
    walletId: number
    type: string
    amount: number
    balanceBefore: number
    balanceAfter: number
    referenceId: string
    description: string
    createdAt: string
}

export interface TopUpRequest {
    amount: number
}

// ========== Audit Logs ==========

export interface UsageLog {
    tierAboveTokens?: number
    cost?: number
    id: number
    userId: number
    apiKeyId?: number
    apiKeyName?: string
    apiKeyMasked?: string
    channelId?: number
    channelName?: string
    clientProtocol?: string
    reasoningEffort?: string
    thinkingMode?: string
    thinkingBudget?: number
    cachedTokens?: number
    cacheWriteTokens?: number
    firstTokenMs?: number
    isStream?: boolean
    errorMessage?: string
    model: string
    provider: string
    inputTokens: number
    outputTokens: number
    latencyMs: number
    statusCode: number
    clientIp?: string
    userAgent?: string
    requestId?: string
    createdAt: string
}

export interface PaginatedResponse<T> {
    data: T[]
    total: number
    page: number
    size: number
}
