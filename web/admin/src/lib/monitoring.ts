import { format } from 'date-fns'

import type { Channel, Stats } from '@/api/monitoring'

export const states = {
    ready: ['可用', 'ok'], warning: ['额度预警', 'warn'], disabled: ['已禁用', 'neutral'],
    expired: ['授权过期', 'err'], inactive: ['未参与调度', 'neutral'], unknown: ['状态未知', 'neutral'], unbound: ['待授权', 'warn'],
    isolated: ['已隔离', 'err'], cooling: ['冷却中', 'warn'], exhausted: ['额度耗尽', 'err'], full: ['满载', 'warn'],
} as const

export const quotaStates = { normal: '正常', warning: '预警', exhausted: '耗尽', unknown: '未知' }

export const errors = {
    limited: '限流', timeout: '超时', auth: '鉴权失败', server: '上游服务错误',
    interrupted: '中断', other_error: '其他错误',
}

export function ratio(num?: number, den?: number) {
    return num == null || !den ? undefined : (100 * num) / den
}

export function requestTotals(s?: Stats | null) {
    if (!s || !['completed', 'failed', 'rejected', 'cancelled', 'incomplete', 'accepted'].some(key => s[key] != null)) return {}
    const completed = s.completed ?? 0
    const failed = s.failed ?? 0
    const other = (s.rejected ?? 0) + (s.cancelled ?? 0) + (s.incomplete ?? 0) + (s.accepted ?? 0)
    return { completed, failed, other, total: completed + failed + other, rate: ratio(completed, completed + failed) }
}

export function firstRate(s?: Stats) {
    return ratio(s?.first_success, s?.initial)
}

export function deliveredRate(s?: Stats) {
    if (s?.delivered == null || s.failed == null) return undefined
    return ratio(s.delivered, s.delivered + s.failed)
}

export function percent(value?: number) {
    return value == null ? '—' : value.toLocaleString('zh-CN', { maximumFractionDigits: 1 }) + '%'
}

export function count(value?: number) {
    return value == null ? '—' : Math.round(value).toLocaleString('zh-CN')
}

export function duration(ms?: number | null) {
    if (ms == null) return '—'
    return ms < 1000 ? Math.round(ms) + ' 毫秒' : (ms / 1000).toFixed(2) + ' 秒'
}

export function date(value?: string | number) {
    return value ? format(new Date(value), 'MM-dd HH:mm:ss') : '—'
}

export function sampleLabel(channel: Channel, available: boolean) {
    if (!channel.tracked && !channel.stats) return '未单独采集'
    if (!available) return '指标不可用'
    if (channel.stats?.attempt == null) return '暂无采样'
    if (!channel.stats.attempt) return '暂无请求'
    return ''
}

export function traceLink(executionId?: string, traceId?: string) {
    const params = new URLSearchParams({ view: 'traces', period: '7d' })
    if (executionId) params.set('executionId', executionId)
    if (traceId) params.set('traceId', traceId)
    return '/admin/monitoring?' + params
}

export const endToEndHint = '端到端 TPS = 输出 Token 数 ÷ 请求总耗时（秒），包含首字等待和推理时间。'
const speedFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 1 })
const detailSpeedFormat = new Intl.NumberFormat('en-US', { maximumFractionDigits: 2 })

export function outputSpeed(speed?: number, detail = false) {
    if (speed == null || !Number.isFinite(speed) || speed <= 0) return '—'
    if (speed < (detail ? 0.01 : 0.1)) return detail ? '<0.01 t/s' : '<0.1 t/s'
    return `${(detail ? detailSpeedFormat : speedFormat).format(speed)} t/s`
}
