import type { Provider } from '@/types'

export type HealthCategory = 'active' | 'expiring' | 'attention' | 'unbound'

const EXPIRING_WINDOW_MS = 24 * 60 * 60 * 1000

export function classifyProvider(p: Provider, nowMs: number): HealthCategory {
    const st = p.oauth
    if (!st?.connected) return 'unbound'
    const expMs = st.expiresAt ? new Date(st.expiresAt).getTime() : NaN
    const isExpired = !Number.isNaN(expMs) && expMs <= nowMs
    if (st.status === 'error' || st.status === 'expired' || isExpired || st.isolated) {
        return 'attention'
    }
    if (!Number.isNaN(expMs) && expMs - nowMs <= EXPIRING_WINDOW_MS) {
        return 'expiring'
    }
    return 'active'
}

export function formatDateTime(iso?: string): string {
    if (!iso) return '—'
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString('zh-CN', { hour12: false })
}
