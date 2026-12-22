import type { ModelRate } from '@/types'

export const usd = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 14,
})

export const billedUSD = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: 4,
    maximumFractionDigits: 8,
})

export function factor(value = 1) {
    return value.toString() + '×'
}

// 管理端预览使用与服务端相同的 8 位单价和 6 位倍率。最终报价与扣费均由服务端计算。
export function previewPrice(base: number, multiplier: number) {
    const units = BigInt(base.toFixed(8).replace('.', ''))
    const scaled = units * BigInt(Math.round(multiplier * 1e6))
    return usd.format(Number(scaled) / 1e14)
}

export function matches(pattern: string, model: string) {
    return pattern.endsWith('*') ? model.startsWith(pattern.slice(0, -1)) : pattern === model
}

export function activeRates(rates: ModelRate[]) {
    return rates
        .filter((rate) => rate.enabled)
        .sort(
            (a, b) =>
                Number(a.modelPattern.endsWith('*')) - Number(b.modelPattern.endsWith('*')) ||
                b.modelPattern.length - a.modelPattern.length,
        )
}
