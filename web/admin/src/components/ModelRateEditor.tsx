import { useMemo, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { AlertCircle, CheckCircle2, Plus, RefreshCw, Trash2 } from 'lucide-react'

import { modelRateApi } from '@/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input, SearchInput, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import type { CatalogPrice, CreateModelRateRequest, ModelRate, RateTier } from '@/types'

interface PricePickerProps {
    target: string
    onPick: (price: CatalogPrice) => void
}

function PricePicker({ target, onPick }: PricePickerProps) {
    const [search, setSearch] = useState(target.replace(/\*$/, ''))
    const [provider, setProvider] = useState('')
    const [limit, setLimit] = useState(30)

    const { data, isFetching, isError, refetch, dataUpdatedAt } = useQuery({
        queryKey: ['models-dev-pricing'],
        queryFn: ({ signal }) => modelRateApi.catalog(signal),
        staleTime: 15 * 60 * 1000,
        gcTime: 15 * 60 * 1000,
        retry: false,
        refetchOnWindowFocus: false,
    })

    const providers = useMemo(() => {
        const names = new Map(data?.map((row) => [row.providerId, row.provider || row.providerId]))
        return [...names].sort((a, b) => a[1].localeCompare(b[1]))
    }, [data])

    const results = useMemo(() => {
        const q = search.trim().toLowerCase()
        const matched = (data ?? []).filter(
            (row) =>
                (!provider || provider === row.providerId) &&
                `${row.modelId} ${row.name} ${row.provider} ${row.providerId}`
                    .toLowerCase()
                    .includes(q),
        )
        const score = (row: CatalogPrice) =>
            (row.modelId.toLowerCase() === q ? 4 : 0) +
            (row.deprecated ? 0 : 2) +
            (['openai', 'anthropic', 'google', 'deepseek'].includes(row.providerId) ? 1 : 0)
        return matched.sort((a, b) => score(b) - score(a))
    }, [data, provider, search])

    return (
        <section
            className="space-y-3 rounded-[14px] bg-surface-2 p-4 text-[13px]"
            aria-label="models.dev 参考报价"
        >
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                    <span className="font-semibold text-tx">models.dev 参考单价</span>
                    {dataUpdatedAt > 0 && (
                        <span className="text-[11.5px] text-tx-3">
                            更新于 {new Date(dataUpdatedAt).toLocaleTimeString()}
                        </span>
                    )}
                </div>
                <Button
                    type="button"
                    variant="surface"
                    size="sm"
                    disabled={isFetching}
                    onClick={() => refetch()}
                >
                    <RefreshCw className={isFetching ? 'animate-spin' : undefined} />
                    刷新报价
                </Button>
            </div>

            <div className="grid gap-2 sm:grid-cols-[1fr_13rem]">
                <SearchInput
                    surface="window"
                    compact
                    aria-label="搜索参考模型"
                    placeholder="搜索模型 ID、名称或供应商…"
                    value={search}
                    onChange={(event) => {
                        setSearch(event.target.value)
                        setLimit(30)
                    }}
                    onClear={() => {
                        setSearch('')
                        setLimit(30)
                    }}
                    onKeyDown={(event) => {
                        if (event.key === 'Enter') event.preventDefault()
                    }}
                />
                <Select
                    surface="window"
                    compact
                    aria-label="报价供应商"
                    value={provider}
                    onChange={(event) => {
                        setProvider(event.target.value)
                        setLimit(30)
                    }}
                >
                    <option value="">全部供应商</option>
                    {providers.map(([id, name]) => (
                        <option key={id} value={id}>
                            {name} · {id}
                        </option>
                    ))}
                </Select>
            </div>

            {isError && (
                <Alert variant="destructive">
                    <AlertCircle />
                    <AlertDescription>
                        获取失败。{data ? '下方保留上次报价。' : '请重试或切换回手动定价。'}
                    </AlertDescription>
                </Alert>
            )}
            {isFetching && !data && (
                <p role="status" className="py-4 text-center text-[12.5px] text-tx-2">
                    正在获取公开报价…
                </p>
            )}
            {data && !results.length && (
                <div className="py-4 text-center text-[12.5px] text-tx-2">
                    没有匹配报价。自定义模型可搜索对应的原始型号，或{' '}
                    <button
                        type="button"
                        className="font-medium text-acc hover:underline"
                        onClick={() => {
                            setProvider('')
                            setSearch('')
                        }}
                    >
                        查看全部
                    </button>
                </div>
            )}
            {results.length > 0 && (
                <div className="max-h-56 overflow-y-auto rounded-[12px] bg-surface shadow-item">
                    <div className="sticky top-0 grid grid-cols-[minmax(0,1fr)_5.5rem_5.5rem] border-b border-line bg-surface px-3.5 py-2 text-right text-[11.5px] font-medium text-tx-3">
                        <span className="text-left">
                            {results.length.toLocaleString()} 条报价 · 点击自动填入
                        </span>
                        <span>输入 ($)</span>
                        <span>输出 ($)</span>
                    </div>
                    <div className="divide-y divide-line p-1">
                        {results.slice(0, limit).map((row) => (
                            <button
                                type="button"
                                key={`${row.providerId}:${row.modelId}`}
                                onClick={() => onPick(row)}
                                className="grid w-full grid-cols-[minmax(0,1fr)_5.5rem_5.5rem] items-center rounded-[9px] px-2.5 py-2 text-right text-[12px] tabular-nums transition-colors hover:bg-acc-soft focus-visible:bg-acc-soft focus-visible:outline-none"
                            >
                                <div className="min-w-0 pr-2 text-left">
                                    <div className="break-all font-mono font-medium text-tx">
                                        {row.modelId}
                                    </div>
                                    <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-[11px] text-tx-3">
                                        <span>
                                            {row.provider || row.providerId} · {row.providerId}
                                        </span>
                                        {row.cacheReadPrice != null && <span>缓存读取 ${row.cacheReadPrice}</span>}
                                        {row.cacheWrite5mPrice != null && <span>5 分钟写入 ${row.cacheWrite5mPrice}</span>}
                                        {row.cacheWrite1hPrice != null && <span>1 小时写入 ${row.cacheWrite1hPrice}</span>}
                                        {row.tiered && (
                                            <Badge variant="accent">
                                                {row.tiers?.length} 个阶梯
                                            </Badge>
                                        )}
                                        {row.deprecated && <Badge variant="warn">已弃用</Badge>}
                                    </div>
                                </div>
                                <span className="font-mono text-tx">{row.input}</span>
                                <span className="font-mono text-tx">{row.output}</span>
                            </button>
                        ))}
                    </div>
                    {results.length > limit && (
                        <div className="border-t border-line p-1.5">
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                className="w-full"
                                onClick={() => setLimit(limit + 30)}
                            >
                                加载更多报价
                            </Button>
                        </div>
                    )}
                </div>
            )}

            <p className="text-[11.5px] text-tx-3">
                选中后会填入基础价、缓存读写价及上下文阶梯。缺失的缓存报价会留空。
            </p>
        </section>
    )
}

type TierDraft = Record<keyof RateTier, string>

function toDraft(tier: RateTier): TierDraft {
    return {
        aboveTokens: String(tier.aboveTokens),
        promptPrice: String(tier.promptPrice),
        cacheReadPrice: tier.cacheReadPrice?.toString() ?? '',
        cacheWrite5mPrice: tier.cacheWrite5mPrice?.toString() ?? '',
        cacheWrite1hPrice: tier.cacheWrite1hPrice?.toString() ?? '',
        completionPrice: String(tier.completionPrice),
    }
}

function TierEditor({
    tiers,
    onChange,
}: {
    tiers: TierDraft[]
    onChange: (next: TierDraft[]) => void
}) {
    const change = (index: number, key: keyof TierDraft, value: string) => {
        onChange(tiers.map((tier, i) => (i === index ? { ...tier, [key]: value } : tier)))
    }

    return (
        <section className="space-y-2.5 rounded-[14px] bg-surface-2 p-4">
            <div className="flex items-center justify-between gap-2">
                <h3 className="text-[13px] font-semibold text-tx">上下文阶梯价</h3>
                <Button
                    type="button"
                    variant="surface"
                    size="sm"
                    onClick={() =>
                        onChange([
                            ...tiers,
                            { aboveTokens: '', promptPrice: '', cacheReadPrice: '', cacheWrite5mPrice: '', cacheWrite1hPrice: '', completionPrice: '' },
                        ])
                    }
                >
                    <Plus />
                    添加阶梯
                </Button>
            </div>
            <p className="text-[11.5px] leading-relaxed text-tx-2">
                按总输入超过的最高阈值选档，等于阈值时沿用前一档。缓存读写价留空时继承基础档对应价格。
            </p>
            {tiers.map((tier, i) => (
                <div key={i} className="flex items-start gap-2 border-t border-line pt-3">
                    <div className="grid min-w-0 flex-1 grid-cols-2 gap-2 sm:grid-cols-3">
                        {([
                            ['aboveTokens', '超过 (Token)'],
                            ['promptPrice', '输入价'],
                            ['completionPrice', '输出价'],
                            ['cacheReadPrice', '缓存读取价'],
                            ['cacheWrite5mPrice', '5 分钟写入价'],
                            ['cacheWrite1hPrice', '1 小时写入价'],
                        ] as const).map(([field, label]) => (
                            <label key={field} className="space-y-1 text-[11.5px] text-tx-2">
                                <span>{label}</span>
                                <Input
                                    surface="window"
                                    compact
                                    type="number"
                                    className="font-mono"
                                    aria-label={`第 ${i + 1} 档${label}`}
                                    min={field === 'aboveTokens' ? 1 : 0}
                                    step={field === 'aboveTokens' ? 1 : 0.00000001}
                                    required={!field.startsWith('cache')}
                                    placeholder={field.startsWith('cache') ? '继承' : undefined}
                                    value={tier[field]}
                                    onChange={(e) => change(i, field, e.target.value)}
                                />
                            </label>
                        ))}
                    </div>
                    <Button
                        type="button"
                        variant="destructiveSoft"
                        size="iconSm"
                        aria-label={`删除第 ${i + 1} 档`}
                        onClick={() => onChange(tiers.filter((_, j) => j !== i))}
                    >
                        <Trash2 />
                    </Button>
                </div>
            ))}
        </section>
    )
}

interface ModelRateEditorProps {
    rate?: ModelRate
    initialModel: string
    useCatalog: boolean
    models: string[]
    rates: ModelRate[]
    onClose: () => void
    onSaved: () => void
}

export function ModelRateEditor({
    rate,
    initialModel,
    useCatalog,
    models,
    rates,
    onClose,
    onSaved,
}: ModelRateEditorProps) {
    const [pattern, setPattern] = useState(initialModel)
    const [input, setInput] = useState(rate?.promptPrice.toString() ?? '')
    const [cacheRead, setCacheRead] = useState(rate?.cacheReadPrice?.toString() ?? '')
    const [write5m, setWrite5m] = useState(rate?.cacheWrite5mPrice?.toString() ?? '')
    const [write1h, setWrite1h] = useState(rate?.cacheWrite1hPrice?.toString() ?? '')
    const [output, setOutput] = useState(rate?.completionPrice.toString() ?? '')
    const [enabled, setEnabled] = useState(rate?.enabled ?? true)
    const [tiers, setTiers] = useState(() => rate?.tiers?.map(toDraft) ?? [])
    const [catalog, setCatalog] = useState(useCatalog)
    const [reference, setReference] = useState<CatalogPrice>()

    const limits = tiers
        .map((tier) => tier.aboveTokens)
        .filter(Boolean)
        .map(Number)
    const invalidTiers =
        limits.some((n) => n <= 0 || !Number.isSafeInteger(n)) ||
        new Set(limits).size !== limits.length
    const duplicate = rates.some(
        (item) =>
            item.id !== rate?.id &&
            item.modelPattern.toLowerCase() === pattern.trim().toLowerCase(),
    )

    const save = useMutation({
        mutationFn: (data: CreateModelRateRequest) =>
            rate ? modelRateApi.update(rate.id, data) : modelRateApi.create(data),
        onSuccess: onSaved,
    })

    const canSubmit =
        !save.isPending && !invalidTiers && !duplicate && !!pattern.trim() && !!input && !!output && !catalog

    return (
        <Dialog
            open
            onClose={onClose}
            closeDisabled={save.isPending}
            size="lg"
            title={rate ? '编辑模型费率' : '添加模型费率'}
            description="这里编辑全局基础单价，各分组会自动乘以计费倍率。支持精确模型 ID 与前缀通配符（如 claude-3-*）。"
            footer={
                <>
                    <Button type="button" variant="plain" onClick={onClose} disabled={save.isPending}>
                        取消
                    </Button>
                    <Button type="submit" form="model-rate-editor-form" disabled={!canSubmit}>
                        {save.isPending ? '保存中…' : '保存费率'}
                    </Button>
                </>
            }
        >
            <form
                id="model-rate-editor-form"
                className="space-y-4 pb-2"
                onSubmit={(event) => {
                    event.preventDefault()
                    if (!canSubmit) return
                    save.mutate({
                        modelPattern: pattern.trim(),
                        promptPrice: Number(input),
                        cacheReadPrice: cacheRead ? Number(cacheRead) : null,
                        cacheWrite5mPrice: write5m ? Number(write5m) : null,
                        cacheWrite1hPrice: write1h ? Number(write1h) : null,
                        completionPrice: Number(output),
                        enabled,
                        tiers: tiers
                            .map((tier) => ({
                                aboveTokens: Number(tier.aboveTokens),
                                promptPrice: Number(tier.promptPrice),
                                cacheReadPrice: tier.cacheReadPrice ? Number(tier.cacheReadPrice) : null,
                                cacheWrite5mPrice: tier.cacheWrite5mPrice ? Number(tier.cacheWrite5mPrice) : null,
                                cacheWrite1hPrice: tier.cacheWrite1hPrice ? Number(tier.cacheWrite1hPrice) : null,
                                completionPrice: Number(tier.completionPrice),
                            }))
                            .sort((a, b) => a.aboveTokens - b.aboveTokens),
                    })
                }}
            >
                {save.isError && (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>
                            {(isAxiosError<{ msg?: string; error?: string }>(save.error) &&
                                (save.error.response?.data?.msg ||
                                    save.error.response?.data?.error)) ||
                                '费率保存失败，请重试'}
                        </AlertDescription>
                    </Alert>
                )}

                <div className="space-y-1.5">
                    <Label htmlFor="rate-pattern" required>
                        网关模型 / 匹配规则
                    </Label>
                    <Input
                        id="rate-pattern"
                        list="gateway-models"
                        className="font-mono"
                        placeholder="选择本地模型，或输入模型 ID、前缀规则"
                        maxLength={128}
                        value={pattern}
                        onChange={(event) => setPattern(event.target.value)}
                        required
                    />
                    <datalist id="gateway-models">
                        {models.map((id) => (
                            <option value={id} key={id} />
                        ))}
                    </datalist>
                    {duplicate && (
                        <p role="alert" className="text-[12px] text-err">
                            该规则已存在，请在列表中编辑对应费率。
                        </p>
                    )}
                </div>

                <SegmentedControl
                    equal
                    size="form"
                    ariaLabel="定价来源"
                    value={catalog ? 'catalog' : 'manual'}
                    onChange={(v) => setCatalog(v === 'catalog')}
                    options={[
                        { value: 'manual', label: '手动定价' },
                        { value: 'catalog', label: '从 models.dev 获取' },
                    ]}
                />

                {catalog && (
                    <PricePicker
                        target={pattern}
                        onPick={(quote) => {
                            if (
                                !pattern.trim() ||
                                (!rate && !initialModel && pattern === reference?.modelId)
                            ) {
                                setPattern(quote.modelId)
                            }
                            setInput(String(quote.input))
                            setOutput(String(quote.output))
                            setCacheRead(quote.cacheReadPrice?.toString() ?? '')
                            setWrite5m(quote.cacheWrite5mPrice?.toString() ?? '')
                            setWrite1h(quote.cacheWrite1hPrice?.toString() ?? '')
                            setTiers(quote.tiers?.map(toDraft) ?? [])
                            setReference(quote)
                            setCatalog(false)
                        }}
                    />
                )}

                {reference && (
                    <Alert variant="success">
                        <CheckCircle2 />
                        <AlertDescription className="space-y-0.5">
                            <div className="font-semibold text-tx">
                                已填入 models.dev 参考价，可继续微调
                            </div>
                            <div className="break-all font-mono text-[12px] text-tx-2">
                                {reference.providerId} / {reference.modelId} · 输入 $
                                {reference.input} · 输出 ${reference.output}
                            </div>
                            {reference.tiered && (
                                <div>报价含 {reference.tiers?.length} 个上下文阶梯，请在下方核对。</div>
                            )}
                            {reference.modelId !== pattern.trim() && (
                                <div className="font-medium text-tx">
                                    保存后将按此价格为「{pattern}」计费，请核对映射。
                                </div>
                            )}
                        </AlertDescription>
                    </Alert>
                )}

                <div className="grid gap-4 sm:grid-cols-3">
                    <div className="space-y-1.5">
                        <Label htmlFor="rate-input" required>
                            输入价 ($ / 1M Token)
                        </Label>
                        <Input
                            id="rate-input"
                            type="number"
                            className="font-mono"
                            min="0"
                            step="0.00000001"
                            value={input}
                            placeholder="0.00"
                            required
                            onChange={(e) => setInput(e.target.value)}
                        />
                    </div>
                    <div className="space-y-1.5">
                        <Label htmlFor="rate-output" required>
                            输出价 ($ / 1M Token)
                        </Label>
                        <Input
                            id="rate-output"
                            type="number"
                            className="font-mono"
                            min="0"
                            step="0.00000001"
                            value={output}
                            placeholder="0.00"
                            required
                            onChange={(e) => setOutput(e.target.value)}
                        />
                    </div>
                    <div className="space-y-1.5">
                        <Label htmlFor="rate-cache-read">缓存读取价 ($ / 1M Token)</Label>
                        <Input
                            id="rate-cache-read"
                            type="number"
                            className="font-mono"
                            min="0"
                            step="0.00000001"
                            value={cacheRead}
                            placeholder="不单独计价"
                            onChange={(e) => setCacheRead(e.target.value)}
                        />
                    </div>
                </div>
                <p className="text-[12px] leading-relaxed text-tx-2">
                    缓存读取价填 0 表示免费。留空时沿用原规则，OpenAI 按全部输入计费，Anthropic 的缓存读取不另收费。
                </p>

                <div className="grid gap-4 sm:grid-cols-2">
                    {([
                        ['5m', '5 分钟', write5m, setWrite5m],
                        ['1h', '1 小时', write1h, setWrite1h],
                    ] as const).map(([ttl, label, value, setValue]) => (
                        <div key={ttl} className="space-y-1.5">
                            <Label htmlFor={`rate-write-${ttl}`}>Claude {label}写入价 ($ / 1M Token)</Label>
                            <Input id={`rate-write-${ttl}`} type="number" className="font-mono"
                                min="0" step="0.00000001" value={value} placeholder="不单独计价"
                                onChange={(event) => setValue(event.target.value)} />
                        </div>
                    ))}
                </div>
                <p className="text-[12px] text-tx-2">
                    仅 Claude 的缓存写入使用以上单价。留空不收费，未区分时长的写入按 5 分钟档计费。
                </p>

                <TierEditor tiers={tiers} onChange={setTiers} />

                {invalidTiers && (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>阈值必须是互不重复的正整数。</AlertDescription>
                    </Alert>
                )}

                {!!rate?.tiers?.length && !tiers.length && (
                    <Alert variant="warn">
                        <AlertCircle />
                        <AlertDescription>
                            保存后将移除原有阶梯，所有输入长度均使用基础价。
                        </AlertDescription>
                    </Alert>
                )}

                {rate && (
                    <p className="text-[12px] text-tx-3">
                        当前线上费率 · 输入 ${rate.promptPrice} / 输出 ${rate.completionPrice}
                        {rate.cacheReadPrice != null && ` / 缓存读取 $${rate.cacheReadPrice}`}，保存后立即生效。
                    </p>
                )}

                <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                    <div>
                        <div className="text-[13px] font-semibold text-tx">启用这条费率</div>
                        <div className="text-[11.5px] text-tx-2">
                            停用后该规则不参与请求计费匹配
                        </div>
                    </div>
                    <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel="启用这条费率" />
                </div>
            </form>
        </Dialog>
    )
}
