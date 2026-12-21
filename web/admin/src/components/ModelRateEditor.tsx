import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Check, Plus, RefreshCw, Search, Trash2, X } from 'lucide-react'

import { modelRateApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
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
        const names = new Map(data?.map(row => [row.providerId, row.provider || row.providerId]))
        return [...names].sort((a, b) => a[1].localeCompare(b[1]))
    }, [data])
    const results = useMemo(() => {
        const q = search.trim().toLowerCase()
        const matches = (data ?? []).filter(row => (!provider || provider === row.providerId) &&
            `${row.modelId} ${row.name} ${row.provider} ${row.providerId}`.toLowerCase().includes(q))
        const score = (row: CatalogPrice) => (row.modelId.toLowerCase() === q ? 4 : 0) +
            (row.deprecated ? 0 : 2) + (['openai', 'anthropic', 'google', 'deepseek'].includes(row.providerId) ? 1 : 0)
        return matches.sort((a, b) => score(b) - score(a))
    }, [data, provider, search])

    return (
        <section className="space-y-3 rounded-lg border bg-muted/20 p-3 text-sm" aria-label="models.dev 参考报价">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium">models.dev · 参考单价</span>
                <div className="flex items-center gap-2 text-xs text-muted-foreground">
                    {dataUpdatedAt > 0 && `获取于 ${new Date(dataUpdatedAt).toLocaleTimeString()}`}
                    <Button type="button" variant="outline" size="sm" disabled={isFetching} onClick={() => refetch()}>
                        <RefreshCw className={`mr-1.5 h-3.5 w-3.5 ${isFetching ? 'animate-spin' : ''}`} />刷新报价
                    </Button>
                </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-[1fr_12rem]">
                <div className="relative">
                    <Search className="absolute left-3 top-2.5 h-4 w-4 text-muted-foreground" />
                    <Input type="search" className="bg-background pl-9" aria-label="搜索参考模型" placeholder="搜索模型 ID、名称或供应商"
                        value={search} onChange={event => { setSearch(event.target.value); setLimit(30) }}
                        onKeyDown={event => { if (event.key === 'Enter') event.preventDefault() }} />
                </div>
                <select aria-label="报价供应商" value={provider} className="h-9 min-w-0 rounded-md border bg-background px-2"
                    onChange={event => { setProvider(event.target.value); setLimit(30) }}>
                    <option value="">全部供应商</option>
                    {providers.map(([id, name]) => <option key={id} value={id}>{name} · {id}</option>)}
                </select>
            </div>
            {isError && <p role="alert" className="text-destructive">获取失败。{data ? '下方保留上次报价。' : '请重试或切换到手动定价。'}</p>}
            {isFetching && !data && <p role="status">正在获取公开报价…</p>}
            {data && !results.length && (
                <p className="text-muted-foreground">没有匹配报价。自定义模型可搜索对应的原始型号。
                    <Button type="button" variant="link" size="sm" onClick={() => { setProvider(''); setSearch('') }}>查看全部</Button>
                </p>
            )}
            {results.length > 0 && <div className="max-h-56 overflow-y-auto rounded-md border bg-background">
                <div className="sticky top-0 grid grid-cols-[minmax(0,1fr)_5rem_5rem] bg-muted px-3 py-2 text-right text-xs text-muted-foreground">
                    <span className="text-left">{results.length.toLocaleString()} 条报价 · 点击填入</span><span>输入 ($)</span><span>输出 ($)</span>
                </div>
                {results.slice(0, limit).map(row => (
                    <button type="button" key={`${row.providerId}:${row.modelId}`} onClick={() => onPick(row)}
                        className="grid w-full grid-cols-[minmax(0,1fr)_5rem_5rem] items-center border-t px-3 py-2 text-right text-xs tabular-nums hover:bg-accent focus-visible:bg-accent">
                        <div className="min-w-0 text-left">
                            <div className="break-all font-medium">{row.modelId}</div>
                            <div className="mt-0.5 text-muted-foreground">{row.provider || row.providerId} · {row.providerId}{row.tiered && ` · ${row.tiers?.length} 个阶梯`}{row.deprecated && ' · 已弃用'}</div>
                        </div>
                        <span>{row.input}</span><span>{row.output}</span>
                    </button>
                ))}
                {results.length > limit && <Button type="button" variant="ghost" className="w-full" onClick={() => setLimit(limit + 30)}>更多报价</Button>}
            </div>}
            <p className="text-xs text-muted-foreground">选择后会填入基础价和全部上下文阶梯，替换表单中的旧阶梯。缓存等附加费不单独计价。</p>
        </section>
    )
}

type TierDraft = Record<keyof RateTier, string>

function toDraft(tier: RateTier): TierDraft {
    return { aboveTokens: String(tier.aboveTokens), promptPrice: String(tier.promptPrice), completionPrice: String(tier.completionPrice) }
}

function TierEditor({ tiers, onChange }: { tiers: TierDraft[], onChange: (next: TierDraft[]) => void }) {
    const change = (index: number, key: keyof TierDraft, value: string) => {
        onChange(tiers.map((tier, i) => i === index ? { ...tier, [key]: value } : tier))
    }
    return (
        <section className="space-y-2 rounded-lg border p-3">
            <div className="flex items-center justify-between">
                <h3 className="font-semibold">上下文阶梯价</h3>
                <Button type="button" variant="outline" size="sm" onClick={() => onChange([...tiers, { aboveTokens: '', promptPrice: '', completionPrice: '' }])}>
                    <Plus className="mr-1 h-4 w-4" />添加阶梯
                </Button>
            </div>
            <p className="text-xs leading-5 text-muted-foreground">输入 Token 超过阈值时，整次请求按满足条件的最高档计费。等于阈值仍用前一档。</p>
            {tiers.length > 0 && <div className="grid grid-cols-[1.25fr_1fr_1fr_2rem] gap-2 text-xs text-muted-foreground">
                <span>超过 (Token)</span><span>输入 $/1M</span><span>输出 $/1M</span>
            </div>}
            {tiers.map((tier, i) => (
                <div key={i} className="grid grid-cols-[1.25fr_1fr_1fr_2rem] gap-2">
                    <Input type="number" aria-label={`第 ${i + 1} 档阈值`} min="1" step="1" required placeholder="200000"
                        value={tier.aboveTokens} onChange={e => change(i, 'aboveTokens', e.target.value)} />
                    <Input type="number" aria-label={`第 ${i + 1} 档输入价`} min="0" step="0.00000001" required
                        value={tier.promptPrice} onChange={e => change(i, 'promptPrice', e.target.value)} />
                    <Input type="number" aria-label={`第 ${i + 1} 档输出价`} min="0" step="0.00000001" required
                        value={tier.completionPrice} onChange={e => change(i, 'completionPrice', e.target.value)} />
                    <Button type="button" variant="ghost" size="icon" aria-label={`删除第 ${i + 1} 档`} onClick={() => onChange(tiers.filter((_, j) => j !== i))}>
                        <Trash2 className="h-4 w-4 text-destructive" />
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

export function ModelRateEditor({ rate, initialModel, useCatalog, models, rates, onClose, onSaved }: ModelRateEditorProps) {
    const dialog = useRef<HTMLDialogElement>(null)
    const [pattern, setPattern] = useState(initialModel)
    const [input, setInput] = useState(rate?.promptPrice.toString() ?? '')
    const [output, setOutput] = useState(rate?.completionPrice.toString() ?? '')
    const [enabled, setEnabled] = useState(rate?.enabled ?? true)
    const [tiers, setTiers] = useState(() => rate?.tiers?.map(toDraft) ?? [])
    const limits = tiers.map(tier => tier.aboveTokens).filter(Boolean).map(Number)
    const invalidTiers = limits.some(n => n <= 0 || !Number.isSafeInteger(n)) || new Set(limits).size !== limits.length
    const [catalog, setCatalog] = useState(useCatalog)
    const [reference, setReference] = useState<CatalogPrice>()
    const duplicate = rates.some(item => item.id !== rate?.id && item.modelPattern.toLowerCase() === pattern.trim().toLowerCase())
    const save = useMutation({
        mutationFn: (data: CreateModelRateRequest) => rate ? modelRateApi.update(rate.id, data) : modelRateApi.create(data),
        onSuccess: onSaved,
    })
    useEffect(() => {
        const el = dialog.current
        el?.showModal()
        return () => el?.close()
    }, [])

    return (
        <dialog ref={dialog} aria-labelledby="rate-title" className="m-auto max-h-[92vh] w-[min(42rem,94vw)] overflow-y-auto rounded-xl border bg-card text-card-foreground shadow-xl backdrop:bg-black/40"
            onCancel={event => { event.preventDefault(); if (!save.isPending) onClose() }}>
            <form onSubmit={event => {
                event.preventDefault()
                if (duplicate || invalidTiers || catalog || save.isPending) return
                save.mutate({
                    modelPattern: pattern.trim(), promptPrice: Number(input), completionPrice: Number(output), enabled,
                    tiers: tiers.map(tier => ({
                        aboveTokens: Number(tier.aboveTokens), promptPrice: Number(tier.promptPrice), completionPrice: Number(tier.completionPrice),
                    })).sort((a, b) => a.aboveTokens - b.aboveTokens),
                })
            }}>
                <header className="sticky top-0 z-10 flex items-center justify-between border-b bg-card px-6 py-3">
                    <h2 id="rate-title" className="text-lg font-semibold">{rate ? '编辑模型费率' : '添加模型费率'}</h2>
                    <Button type="button" size="icon" variant="ghost" aria-label="关闭" disabled={save.isPending} onClick={onClose}><X className="h-4 w-4" /></Button>
                </header>
                <fieldset disabled={save.isPending} className="min-w-0 space-y-4 p-6 text-sm">
                    <label className="block space-y-1.5 font-medium">网关模型 / 匹配规则
                        <Input list="gateway-models" placeholder="选择本地模型，或输入模型 ID、前缀规则" maxLength={128}
                            value={pattern} onChange={event => setPattern(event.target.value)} required />
                    </label>
                    <datalist id="gateway-models">{models.map(id => <option value={id} key={id} />)}</datalist>
                    {duplicate && <p role="alert" className="text-destructive">该规则已存在，请在列表中编辑对应费率。</p>}
                    <div className="flex gap-1 rounded-lg bg-muted p-1">
                        {['手动定价', '从 models.dev 获取'].map((label, i) => (
                            <button key={label} type="button" aria-pressed={catalog === (i === 1)} onClick={() => setCatalog(i === 1)}
                                className="flex-1 rounded-md px-2 py-2 text-muted-foreground aria-pressed:bg-background aria-pressed:font-medium aria-pressed:text-foreground aria-pressed:shadow-sm">{label}</button>
                        ))}
                    </div>
                    {catalog && <PricePicker target={pattern} onPick={quote => {
                        if (!pattern.trim() || (!rate && !initialModel && pattern === reference?.modelId)) setPattern(quote.modelId)
                        setInput(String(quote.input))
                        setOutput(String(quote.output))
                        setTiers(quote.tiers?.map(toDraft) ?? [])
                        setReference(quote)
                        setCatalog(false)
                    }} />}
                    {reference && <div className="space-y-1 rounded-md border bg-muted/30 p-3 text-xs">
                        <div className="flex items-center gap-1.5 font-medium"><Check className="h-4 w-4" />已填入 models.dev 参考价，可继续调整</div>
                        <p className="break-all">{reference.providerId} / {reference.modelId} · 输入 ${reference.input} · 输出 ${reference.output}</p>
                        {reference.tiered && <p>报价含 {reference.tiers?.length} 个上下文阶梯，请在下方核对。</p>}
                        {reference.modelId !== pattern.trim() && <p className="font-medium">保存后将按此价格为「{pattern}」计费，请核对映射。</p>}
                    </div>}
                    <div className="grid grid-cols-2 gap-4">
                        <label className="space-y-1.5 font-medium">输入价 ($ / 1M)
                            <Input type="number" min="0" step="0.00000001" value={input} placeholder="0.00" required onChange={e => setInput(e.target.value)} />
                        </label>
                        <label className="space-y-1.5 font-medium">输出价 ($ / 1M)
                            <Input type="number" min="0" step="0.00000001" value={output} placeholder="0.00" required onChange={e => setOutput(e.target.value)} />
                        </label>
                    </div>
                    <TierEditor tiers={tiers} onChange={setTiers} />
                    {invalidTiers && <p role="alert" className="text-destructive">阈值必须是互不重复的正整数。</p>}
                    {!!rate?.tiers?.length && !tiers.length && <p className="text-amber-700">保存后将移除原有阶梯，所有输入长度均使用基础价。</p>}
                    {rate && <p className="text-xs text-muted-foreground">当前费率 · 输入 ${rate.promptPrice} / 输出 ${rate.completionPrice}，保存后生效。</p>}
                    <label className="flex items-center gap-2"><input type="checkbox" checked={enabled} onChange={e => setEnabled(e.target.checked)} />启用这条费率</label>
                </fieldset>
                <footer className="sticky bottom-0 space-y-2 border-t bg-card px-6 py-4">
                    {save.isError && <p role="alert" className="text-sm text-destructive">{(isAxiosError(save.error) && save.error.response?.data?.msg) || '费率保存失败，请重试'}</p>}
                    <div className="flex justify-end gap-2">
                        <Button type="button" variant="outline" onClick={onClose} disabled={save.isPending}>取消</Button>
                        <Button type="submit" disabled={save.isPending || invalidTiers || duplicate || !pattern.trim() || !input || !output || catalog}>
                            {save.isPending ? '保存中…' : '保存费率'}
                        </Button>
                    </div>
                </footer>
            </form>
        </dialog>
    )
}
