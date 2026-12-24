import type { Stats } from '@/api/monitoring'
import type { CacheStats, UsageLog } from '@/types'

import { ratio } from './monitoring'

function hitRate(read?: number, input?: number) {
    if (read == null || input == null || input <= 0 || read < 0 || read > input) return undefined
    return ratio(read, input)
}

export function cacheRate(stats?: CacheStats) {
    return hitRate(stats?.cacheReadTokens, stats?.cacheInputTokens)
}

export function sampledCacheRate(stats?: Stats | null) {
    return hitRate(stats?.cache_read, stats?.cache_input)
}

// 优先使用网关返回的标准化输入。兼容滚动升级期间仍返回旧字段的实例。
export function logTokens(log: UsageLog) {
    const read = log.cachedTokens
    const write = log.cacheWriteTokens
    const separate = log.provider === 'anthropic'
    const context = log.contextTokens ?? (separate ? log.inputTokens + (read ?? 0) + (write ?? 0) : log.inputTokens)
    const eligible = log.cacheInputTokens ?? (['openai', 'chat_completions', 'anthropic', 'responses'].includes(log.provider) ? context : 0)
    const rate = log.inputTokens < 0 || (write ?? 0) < 0 ? undefined : hitRate(read, eligible)
    const ordinary = separate ? log.inputTokens : rate == null ? undefined : context - (read ?? 0)
    return { context, read, write, ordinary, rate }
}

export function sampledTokens(stats?: Stats | null) {
    return {
        contextTokens: stats?.context,
        outputTokens: stats?.output,
        cacheInputTokens: stats?.cache_input,
        cacheReadTokens: stats?.cache_read,
        cacheWriteTokens: stats?.cache_write,
    }
}
