import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Download, Pencil, Plus, Search, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { modelApi, modelRateApi } from '@/api'
import { ModelRateEditor } from '@/components/ModelRateEditor'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { ModelRate } from '@/types'

interface Editor {
    rate?: ModelRate
    initialModel: string
    useCatalog: boolean
}

const price = new Intl.NumberFormat('en-US', { style: 'currency', currency: 'USD', maximumFractionDigits: 8 })

function matches(pattern: string, model: string) {
    return pattern.endsWith('*') ? model.startsWith(pattern.slice(0, -1)) : pattern === model
}

export function ModelRates() {
    const [editor, setEditor] = useState<Editor | null>(null)
    const [search, setSearch] = useState('')
    const [filter, setFilter] = useState('all')
    const queryClient = useQueryClient()
    const ratesQuery = useQuery({ queryKey: ['modelRates'], queryFn: modelRateApi.list })
    const modelsQuery = useQuery({ queryKey: ['available-models'], queryFn: modelApi.listAvailable })
    const rates = ratesQuery.data ?? []
    const models = modelsQuery.data ?? []
    const refresh = () => queryClient.invalidateQueries({ queryKey: ['modelRates'] })
    const toggle = useMutation({
        mutationFn: (rate: ModelRate) => modelRateApi.update(rate.id, {
            modelPattern: rate.modelPattern,
            promptPrice: rate.promptPrice,
            completionPrice: rate.completionPrice,
            tiers: rate.tiers,
            enabled: !rate.enabled,
        }),
        onSuccess: (_, rate) => {
            toast.success(rate.enabled ? '费率已停用' : '费率已启用')
            return refresh()
        },
        onError: () => toast.error('更新失败，请刷新后重试'),
    })
    const remove = useMutation({
        mutationFn: modelRateApi.delete,
        onSuccess: () => {
            toast.success('费率已删除')
            return refresh()
        },
        onError: () => toast.error('删除失败，请重试'),
    })
    const pending = toggle.isPending || remove.isPending
    const enabled = rates.filter(rate => rate.enabled)
    const unpriced = models.filter(model => !enabled.some(rate => matches(rate.modelPattern, model)))
    const query = search.trim().toLowerCase()
    const visible = rates.filter(rate => rate.modelPattern.toLowerCase().includes(query) &&
        (filter === 'all' || rate.enabled === (filter === 'enabled')))
    const missing = unpriced.filter(model => model.toLowerCase().includes(query))
    const open = (model = '', useCatalog = false, rate?: ModelRate) => setEditor({ initialModel: model, useCatalog, rate })

    return (
        <div className="space-y-5">
            <header className="flex flex-wrap items-center justify-between gap-3">
                <div>
                    <h2 className="text-2xl font-bold tracking-tight">模型费率</h2>
                    <p className="mt-1 text-sm text-muted-foreground">美元 / 百万 Token · 精确规则优先，其次匹配最长前缀，如 gpt-*。</p>
                </div>
                <div className="flex flex-wrap gap-2">
                    <Button variant="outline" onClick={() => open('', true)}><Download className="mr-2 h-4 w-4" />从 models.dev 获取</Button>
                    <Button onClick={() => open()}><Plus className="mr-2 h-4 w-4" />添加费率</Button>
                </div>
            </header>
            <section className="rounded-xl border bg-card shadow-sm">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b p-4">
                    <div className="flex gap-1 rounded-lg bg-muted p-1">
                        {[
                            ['all', `全部 ${rates.length}`],
                            ['enabled', `启用中 ${enabled.length}`],
                            ['disabled', `已停用 ${rates.length - enabled.length}`],
                        ].map(([id, label]) => <button key={id} type="button" aria-pressed={filter === id} onClick={() => setFilter(id)}
                            className="rounded-md px-3 py-1.5 text-sm text-muted-foreground aria-pressed:bg-background aria-pressed:font-medium aria-pressed:text-foreground aria-pressed:shadow-sm">{label}</button>)}
                    </div>
                    <div className="relative w-full sm:w-72">
                        <Search className="absolute left-3 top-2.5 h-4 w-4 text-muted-foreground" />
                        <Input type="search" aria-label="搜索规则和模型" className="pl-9" placeholder="搜索规则和模型" value={search} onChange={e => setSearch(e.target.value)} />
                    </div>
                </div>
                <Table className="whitespace-nowrap [&_td]:px-4 [&_th]:px-4">
                    <TableHeader>
                        <TableRow>
                            <TableHead>模型 / 匹配规则</TableHead>
                            <TableHead>输入上下文</TableHead>
                            <TableHead className="text-right">输入价</TableHead>
                            <TableHead className="text-right">输出价</TableHead>
                            <TableHead>状态</TableHead>
                            <TableHead className="text-right">操作</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {visible.map(rate => <TableRow key={rate.id}>
                            <TableCell className="font-mono text-sm">{rate.modelPattern}</TableCell>
                            <TableCell className="text-xs leading-6 text-muted-foreground">
                                <div>{rate.tiers?.length ? '基础价' : '全部长度'}</div>
                                {rate.tiers?.map(tier => <div key={tier.aboveTokens}>&gt; {tier.aboveTokens.toLocaleString()} Token</div>)}
                            </TableCell>
                            {(['promptPrice', 'completionPrice'] as const).map(field => (
                                <TableCell key={field} className="text-right tabular-nums leading-6">
                                    <div>{price.format(rate[field])}</div>
                                    {rate.tiers?.map(tier => <div key={tier.aboveTokens}>{price.format(tier[field])}</div>)}
                                </TableCell>
                            ))}
                            <TableCell>
                                <button type="button" role="switch" aria-checked={rate.enabled} aria-label={`启用 ${rate.modelPattern}`} disabled={pending}
                                    onClick={() => toggle.mutate(rate)} className="flex items-center gap-2 text-xs disabled:opacity-50">
                                    <span className={`flex h-5 w-9 items-center rounded-full p-0.5 ${rate.enabled ? 'bg-emerald-600' : 'bg-slate-400'}`}>
                                        <span className={`h-4 w-4 rounded-full bg-white transition-transform ${rate.enabled ? 'translate-x-4' : ''}`} />
                                    </span>
                                    {rate.enabled ? '启用' : '停用'}
                                </button>
                            </TableCell>
                            <TableCell className="text-right">
                                <Button size="sm" variant="ghost" disabled={pending} onClick={() => open(rate.modelPattern, true, rate)}>查价</Button>
                                <Button size="sm" variant="ghost" disabled={pending} onClick={() => open(rate.modelPattern, false, rate)}><Pencil className="mr-1.5 h-3.5 w-3.5" />编辑</Button>
                                <Button size="icon" variant="ghost" disabled={pending} aria-label={`删除 ${rate.modelPattern}`}
                                    onClick={() => { if (confirm(`确定删除「${rate.modelPattern}」？没有其他匹配规则时将按免费计费。`)) remove.mutate(rate.id) }}>
                                    <Trash2 className="h-4 w-4 text-destructive" />
                                </Button>
                            </TableCell>
                        </TableRow>)}
                        {!visible.length && <TableRow><TableCell colSpan={6} className="h-28 text-center text-muted-foreground">
                            {ratesQuery.isLoading ? '加载中…' : ratesQuery.isError ? '费率加载失败，请刷新重试' : rates.length ? '没有匹配的规则' : '暂无费率规则，可从下方的模型开始定价。'}
                        </TableCell></TableRow>}
                    </TableBody>
                </Table>
            </section>
            {ratesQuery.isSuccess && <section className="rounded-xl border bg-card shadow-sm">
                <div className="flex items-center justify-between gap-3 p-4">
                    <div>
                        <h3 className="font-semibold">待定价模型 · {missing.length}</h3>
                        <p className="mt-1 text-xs text-muted-foreground">未匹配启用规则的模型按免费处理。通配符已覆盖的模型不在此列。</p>
                    </div>
                    <Button size="sm" variant="outline" onClick={() => modelsQuery.refetch()} disabled={modelsQuery.isFetching}>刷新模型</Button>
                </div>
                <div className="max-h-80 divide-y overflow-y-auto border-t">
                    {missing.map(model => {
                        const existing = rates.find(rate => rate.modelPattern === model)
                        return <div key={model} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2">
                            <span className="break-all font-mono text-sm">{model}</span>
                            <div className="flex gap-2">
                                <Button size="sm" variant="ghost" onClick={() => open(model, false, existing)}>{existing ? '编辑停用规则' : '手动定价'}</Button>
                                <Button size="sm" variant="outline" onClick={() => open(model, true, existing)}>从 models.dev 获取</Button>
                            </div>
                        </div>
                    })}
                    {!missing.length && <p className="p-5 text-center text-sm text-muted-foreground">
                        {modelsQuery.isLoading ? '正在读取网关模型…' : modelsQuery.isError ? '模型加载失败，可手动添加费率' : query ? '没有匹配的待定价模型' : models.length ? '所有可用模型都已匹配费率' : '暂无可用模型'}
                    </p>}
                </div>
            </section>}
            {editor && <ModelRateEditor {...editor} rates={rates} models={models} onClose={() => setEditor(null)} onSaved={() => {
                setEditor(null)
                toast.success(editor.rate ? '费率已更新' : '费率已创建')
                setFilter('all')
                setSearch('')
                refresh()
            }} />}
        </div>
    )
}
