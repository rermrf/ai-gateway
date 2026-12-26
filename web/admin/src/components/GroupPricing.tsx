import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ArrowRight } from 'lucide-react'

import { modelApi, modelRateApi } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useAuth } from '@/contexts/AuthContext'
import { activeRates, factor, matches, previewPrice, usd } from '@/lib/pricing'
import type { ProviderGroup } from '@/types'

export function MultiplierBadge({ value = 1 }: { value?: number }) {
    return (
        <Badge
            variant={value < 1 ? 'ok' : value > 1 ? 'warn' : 'neutral'}
            className="shrink-0 font-mono tabular-nums"
            title="模型计费倍率"
        >
            {factor(value)}
        </Badge>
    )
}

export function GroupPriceNotice({ before, after }: { before?: number; after: number }) {
    const higher = before != null && after > before
    return (
        <div className="flex flex-wrap items-center gap-1.5 text-[12px] text-tx-2">
            {before != null && before !== after && (
                <>
                    <MultiplierBadge value={before} />
                    <ArrowRight className="size-3.5" />
                </>
            )}
            <MultiplierBadge value={after} />
            {higher ? (
                <span role="alert" className="font-medium text-warn">
                    新分组倍率更高，请确认费用变化。
                </span>
            ) : (
                <span>模型按基础价的 {Number((after * 100).toFixed(4))}% 计费，工具按次另计。</span>
            )}
        </div>
    )
}

export function GroupPriceEditor({
    draft,
    raw,
    value,
    onChange,
}: {
    draft: ProviderGroup
    raw: string
    value?: number
    onChange: (text: string) => void
}) {
    const { user } = useAuth()
    const [sample, setSample] = useState('')
    const rates = useQuery({ queryKey: ['modelRates'], queryFn: modelRateApi.list, staleTime: 0 })
    const catalog = useQuery({
        queryKey: ['available-models', user?.id, 'admin', 'catalog'],
        queryFn: ({ signal }) => modelApi.catalog('admin', signal),
        enabled: !!draft.id && draft.enabled,
        retry: false,
    })
    const active = activeRates(rates.data ?? [])
    const models = catalog.data?.groups.find((g) => g.id === draft.id)?.models ?? []
    const examples = models.flatMap((m) => {
        const rate = active.find((r) => matches(r.modelPattern, m.actualModel ?? m.modelName))
        return rate ? [{ label: m.modelName, rate }] : []
    })
    const choices = examples.length ? examples : active.map((rate) => ({ label: rate.modelPattern, rate }))
    const selected = choices.find((c) => c.label === sample) ?? choices[0]
    return (
        <section className="space-y-3 rounded-[14px] bg-surface-2 p-3.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <Label htmlFor="price-multiplier" required>
                    模型计费倍率
                </Label>
                <div className="flex items-center gap-1.5">
                    <Input
                        id="price-multiplier"
                        inputMode="decimal"
                        value={raw}
                        surface="window"
                        required
                        className="h-8 w-28 text-right font-mono"
                        onChange={(e) => onChange(e.target.value)}
                    />
                    <span aria-hidden className="text-tx-2">
                        ×
                    </span>
                </div>
            </div>
            <div className="flex flex-wrap gap-1.5">
                {[0.5, 0.8, 1, 1.2, 1.5, 2].map((m) => (
                    <Button
                        key={m}
                        type="button"
                        size="sm"
                        aria-pressed={value === m}
                        onClick={() => onChange(String(m))}
                        variant={value === m ? 'default' : 'surface'}
                    >
                        {factor(m)}
                    </Button>
                ))}
            </div>
            {!value ? (
                <p role="alert" className="text-[12px] text-err">
                    请输入 0.000001 至 100 的倍率，最多 6 位小数。
                </p>
            ) : (
                <GroupPriceNotice before={draft.id ? draft.priceMultiplier : undefined} after={value} />
            )}
            {selected && value ? (
                <div className="space-y-2 rounded-[12px] bg-surface p-3 text-[12px]">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="font-medium">
                            {examples.length ? '已保存模型' : '全局费率'}示例 · 美元 / 百万 Token
                        </span>
                        <div className="min-w-0 flex-[1_1_10rem]">
                            <Select
                                compact
                                aria-label="选择预览模型"
                                value={selected.label}
                                onChange={(e) => setSample(e.target.value)}
                            >
                                {choices.map((c) => (
                                    <option key={c.label} value={c.label}>
                                        {c.label}
                                    </option>
                                ))}
                            </Select>
                        </div>
                    </div>
                    <div className="grid grid-cols-[auto_1fr_1fr] items-center gap-2 text-right tabular-nums">
                        <span />
                        <span className="text-tx-3">基础单价</span>
                        <span className="text-tx-3">分组单价</span>
                        {(['promptPrice', 'completionPrice'] as const).map((field, i) => (
                            <div key={field} className="contents">
                                <span className="text-left text-tx-2">{i ? '输出' : '输入'}</span>
                                <span className="break-all font-mono">
                                    {usd.format(selected.rate[field])}
                                </span>
                                <span className="break-all font-mono font-semibold text-acc">
                                    {previewPrice(selected.rate[field], value)}
                                </span>
                            </div>
                        ))}
                        {([
                            ['缓存读取', selected.rate.cacheReadPrice],
                            ['写入 5 分钟', selected.rate.cacheWrite5mPrice],
                            ['写入 1 小时', selected.rate.cacheWrite1hPrice],
                        ] as const).map(([label, amount]) => amount != null && (
                            <div className="contents" key={label}>
                                <span className="text-left text-tx-2">{label}</span>
                                <span className="break-all font-mono">{usd.format(amount)}</span>
                                <span className="break-all font-mono font-semibold text-acc">{previewPrice(amount, value)}</span>
                            </div>
                        ))}
                    </div>
                </div>
            ) : (
                value && (
                    <p className="text-[12px] text-tx-3">
                        {rates.isLoading
                            ? '正在读取费率…'
                            : rates.isError
                              ? '费率读取失败，暂时无法预览'
                              : '暂无已启用的费率可供预览'}
                    </p>
                )
            )}
            <p className="text-[11.5px] text-tx-3">
                基础档和长上下文阶梯均使用此倍率。保存后对新请求生效。
            </p>
        </section>
    )
}
