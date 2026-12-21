// Provider 类型定义
export interface Provider {
    id: number
    name: string
    type: string // openai, anthropic
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    apiKey: string
    baseURL: string
    models?: string[] // Optional list of models
    timeoutMs: number
    isDefault: boolean
    enabled: boolean
    createdAt: number
    updatedAt: number
}

export interface CreateProviderRequest {
    name: string
    type: string
    openaiProtocol?: 'auto' | 'chat_completions' | 'responses'
    apiKey: string
    baseURL: string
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
