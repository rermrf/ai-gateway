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

export interface QuotaWindow {
    usedPercent: number
    observedAt: string
    resetAt?: string
    source: 'headers' | 'usage'
}

export interface AccountQuota {
    lastKnown?: { fiveHour?: QuotaWindow; sevenDay?: QuotaWindow }
    retryAt?: string
    needsQuery?: boolean
    unified?: QuotaWindow
    channels: number[]
    queryChannel?: number
    state: 'normal' | 'warning' | 'exhausted' | 'unknown'
    resumeAt?: string
    fiveHour?: QuotaWindow
    sevenDay?: QuotaWindow
}

export interface QuotaRefreshResult {
    updated: number
    limited: number
    skipped: number
    failed: number
}

export interface QuotaReport {
    historyUnavailable?: boolean
    accounts: AccountQuota[]
    monitorOnly: boolean
    autoRefresh: boolean
    warningPercent: number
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
    costMultiplier?: number | null
    providerGroupIds?: number[]
    id: number
    name: string
    type: string // openai, anthropic
    authType?: ProviderAuthType
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    headerPolicy?: HeaderPolicy
    apiKey: string
    baseURL: string
    maxConcurrency?: number
    concurrencyGroupId?: number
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
    costMultiplier?: number | null
    providerGroupIds?: number[]
    name: string
    type: string
    authType?: ProviderAuthType
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    headerPolicy?: HeaderPolicy
    apiKey: string
    baseURL: string
    maxConcurrency?: number
    concurrencyGroupId?: number
    proxyMode?: ProviderProxyMode
    proxyURL?: string
    models?: string[]
    timeoutMs: number
    isDefault: boolean
    enabled: boolean
}

// 路由规则类型定义
export interface RoutingRule {
    providerGroupId?: number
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
    providerGroupId?: number
    ruleType: string
    pattern: string
    providerName: string
    actualModel?: string
    priority?: number
    enabled?: boolean
}

// 负载均衡类型定义
export interface ConcurrencyGroup {
    id: number
    name: string
    maxConcurrency: number
}

export interface SchedulerPreferences {
    quotaMonitorOnly: boolean
    quotaAutoRefresh: boolean
    enabled: boolean
    ttl: number
    maxLifetime: number
    mode: string
    scope: string
    prefix: boolean
    promptCacheKey: boolean
    apiKeyFallback: boolean
    inputWeight: number
    cachedWeight: number
    outputWeight: number
}

interface UsageTotals extends CacheStats {
    cost: number
    input: number
    cached: number
    output: number
    requests: number
}

export interface ChannelLoad {
    sharedRecent?: ChannelLoad['recent']
    quotaState?: AccountQuota['state']
    recent?: { hour: UsageTotals; fiveHours: UsageTotals; day: UsageTotals }
    weightedHour: number
    weightedFiveHours: number
    inFlight: number
    limit: number
    sharedInFlight: number
    sharedLimit: number
    sessions: number
    health: {
        isolated: boolean
        isolatedReason?: string
        cooldownUntil?: string
        cooldownReason?: string
    }
}

export interface LoadBalanceMember {
    providerName: string
    weight: number
    priority: number
}

interface SchedulingSettings {
    inheritProviders?: boolean
    providerGroupId?: number
    stickyScope: string
    stickyMaxLifetime: number | null
    stickyEnabled: boolean
    stickyMode: string
    stickyTTL: number
    members: LoadBalanceMember[]
}

export interface LoadBalanceGroup extends SchedulingSettings {
    id: number
    name: string
    modelPattern: string
    strategy: string
    enabled: boolean
    createdAt: string
    updatedAt: string
}

export interface CreateLoadBalanceGroupRequest extends SchedulingSettings {
    name: string
    modelPattern: string
    strategy: string
    enabled?: boolean
}

// API Key 类型定义
export interface RequestLoad {
    limit: number
    inFlight: number | null
    rpm?: number | null
}

export interface Traffic {
    rpm: number | null
    windowSeconds: number
    available: boolean
}

export interface RequestLoads {
    enabled: boolean
    available: boolean
    users: Record<number, RequestLoad>
    keys: Record<number, RequestLoad>
}

export interface APIKey {
    maxConcurrency: number
    adminMaxConcurrency: number
    providerGroupId?: number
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
    maxConcurrency?: number
    providerGroupId?: number
    allowedIps?: string[]
    allowedModels?: string[]
    name: string
    enabled?: boolean
    quota?: number | null
    expiresAt?: string | null
}

// 仪表盘统计类型定义
export interface DashboardStats {
    userCount: number
    apiKeyCount: number
    usage: UsageStats
    platformWallet: WalletSummary
}

export interface DashboardTrend {
    from: string
    to: string
    stepSeconds: number
    points: Array<CacheStats & { requests: number; outputTokens: number }>
}

// API 响应类型
export interface ApiResponse<T> {
    data: T
    message?: string
    error?: string
}

// ========== Auth & User Types ==========

export interface User {
    maxConcurrency?: number
    restrictPublicGroups?: boolean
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

export interface CacheStats {
    contextTokens?: number
    cacheInputTokens?: number
    cacheReadTokens?: number
    cacheWriteTokens?: number
    cacheSamples?: number
    cacheHits?: number
}

export interface UsageStats extends CacheStats {
    cacheHitFirstMs?: number | null
    cacheMissFirstMs?: number | null
    totalRequests: number
    totalInputTokens: number
    totalOutputTokens: number
    avgLatencyMs: number
    successCount: number
    errorCount: number
}

export interface DailyUsage extends CacheStats {
    date: string
    requests: number
    inputTokens: number
    outputTokens: number
}
// ========== Model Rate ==========

export interface RateTier {
    aboveTokens: number
    promptPrice: number
    cacheReadPrice?: number | null
    cacheWrite5mPrice?: number | null
    cacheWrite1hPrice?: number | null
    completionPrice: number
}

export interface CatalogPrice {
    cacheReadPrice?: number | null
    cacheWrite5mPrice?: number | null
    cacheWrite1hPrice?: number | null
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
    cacheReadPrice?: number | null
    cacheWrite5mPrice?: number | null
    cacheWrite1hPrice?: number | null
    completionPrice: number
    enabled: boolean
    createdAt: string
    updatedAt: string
}

export interface CreateModelRateRequest {
    tiers?: RateTier[] | null
    modelPattern: string
    promptPrice: number
    cacheReadPrice?: number | null
    cacheWrite5mPrice?: number | null
    cacheWrite1hPrice?: number | null
    completionPrice: number
    enabled: boolean
}

export interface ModelWithPricing {
    tiers?: RateTier[] | null
    modelName: string
    promptPrice: number
    cacheReadPrice?: number | null
    cacheWrite5mPrice?: number | null
    cacheWrite1hPrice?: number | null
    completionPrice: number
}

export interface CatalogModel {
    modelName: string
    actualModel?: string
    basePrice?: Omit<ModelWithPricing, 'modelName'>
    price?: Omit<ModelWithPricing, 'modelName'>
}

export interface CatalogGroup {
    accessMode: GroupAccessMode
    priceMultiplier: number
    id: number
    name: string
    isDefault: boolean
    models: CatalogModel[]
}

export interface ModelCatalog {
    groups: CatalogGroup[]
    pricingUnavailable?: boolean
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

export interface BillingTask {
    id: string
    userId: number
    model: string
    requestId: string
    attempts: number
    lastError: string
    nextAttemptAt?: string
    createdAt: string
}

export interface UsageLog {
    localReject?: boolean
    executionId?: string
    upstreamRequestId?: string
    priceMultiplier?: number
    baseCost?: number
    inputCost?: number
    outputCost?: number
    claudePrefixStatus?: 'first' | 'same' | 'changed' | 'unknown'
    cacheWrite5mTokens?: number
    cacheWrite1hTokens?: number
    billedWrite5m?: number
    billedWrite1h?: number
    cacheWrite5mUnitPrice?: number
    cacheWrite1hUnitPrice?: number
    cacheWrite5mCost?: number
    cacheWrite1hCost?: number
    cacheReadUnitPrice?: number
    cacheReadCost?: number
    inputUnitPrice?: number
    outputUnitPrice?: number
    toolCost?: number
    providerGroupName?: string
    providerGroupId?: number
    tierAboveTokens?: number
    cost?: number
    id: number
    userId: number
    apiKeyId?: number
    apiKeyName?: string
    apiKeyMasked?: string
    channelId?: number
    channelName?: string
    stickyHit?: boolean
    capacitySkips?: number
    failovers?: number
    scheduleMs?: number
    clientProtocol?: string
    reasoningEffort?: string
    thinkingMode?: string
    thinkingBudget?: number
    contextTokens?: number
    cacheInputTokens?: number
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

export type GroupAccessMode = 'public' | 'exclusive'

export interface GroupAccess {
    status: User['status']
    restrictPublicGroups: boolean
    providerGroupIds: number[]
    availableGroupIds: number[]
}

export interface GroupUser extends Pick<User, 'id' | 'username' | 'status'> {
    granted: boolean
}

export interface ProviderGroup {
    accessMode: GroupAccessMode
    userCount?: number
    priceMultiplier: number
    id: number
    name: string
    description: string
    enabled: boolean
    isDefault: boolean
    maxConcurrency: number
    allowedModels: string[] | null
    providerIds?: number[]
    keyCount?: number
}

export type AvailableGroup = Pick<ProviderGroup, 'accessMode' | 'priceMultiplier' | 'id' | 'name' | 'isDefault' | 'allowedModels'>

export interface ProviderGroupLoad {
    inFlight: number
    available: number
    recent?: ChannelLoad['recent']
}
