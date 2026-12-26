import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Coins, Download, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { modelRateApi } from '@/api'
import { ModelRateEditor } from '@/components/ModelRateEditor'
import { CatalogEmpty, ModelGroupFilter, ModelMemberships } from '@/components/ModelGroups'
import { activeRates, factor, matches, previewPrice, usd } from '@/lib/pricing'
import { useModelCatalog, type ModelRow } from '@/lib/modelCatalog'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Card } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import type { ModelRate } from '@/types'

interface EditorState {
    rate?: ModelRate
    initialModel: string
    useCatalog: boolean
}

// 先分配有效的精确规则，再按前缀长度分配剩余模型，避免把被覆盖的规则当作实际报价。
function rateCoverage(rates: ModelRate[], rows: ModelRow[]) {
    const sorted = activeRates(rates)
    const applied = new Map(rows.map(row => [row, sorted.find(rate => matches(rate.modelPattern, row.name))]))
    return {
        coverage: rates.map(rate => {
            const covered = rows.filter(row => rate.enabled
                ? applied.get(row) === rate : matches(rate.modelPattern, row.name))
            const groups = covered.flatMap(row => row.entries.map(e => e.group))
            return { rate, covered, groups }
        }),
        unpriced: new Set(rows.filter(row => !applied.get(row))),
    }
}

function CoveredModels({ rows, wildcard }: { rows: ModelRow[]; wildcard: boolean }) {
    const names = rows.flatMap(row => {
        const aliases = [...new Set(row.entries.map(e => e.model.modelName).filter(name => name !== row.name))]
        return aliases.length ? [row.name + ' · 别名 ' + aliases.join('、')] : wildcard ? [row.name] : []
    })
    if (!names.length) return null
    return (
        <details className="mt-1 max-w-xs whitespace-normal text-[12px] text-tx-2">
            <summary className="cursor-pointer text-acc">{wildcard ? '匹配 ' + rows.length + ' 个计费模型' : '查看调用别名'}</summary>
            <ul className="mt-1 max-h-32 space-y-1 overflow-y-auto break-all font-mono">
                {names.map(name => <li key={name}>{name}</li>)}
            </ul>
        </details>
    )
}

export function ModelRates() {
    const view = useModelCatalog('admin', true)
    const multiplier = view.selected?.priceMultiplier ?? 1
    const { query: modelsQuery, search, setSearch } = view
    const [editor, setEditor] = useState<EditorState | null>(null)
    const [deletingRate, setDeletingRate] = useState<ModelRate | null>(null)
    const [filter, setFilter] = useState<'all' | 'enabled' | 'disabled'>('all')

    const queryClient = useQueryClient()
    const ratesQuery = useQuery({ queryKey: ['modelRates'], queryFn: modelRateApi.list })

    const rates = ratesQuery.data ?? []
    const models = view.rows.map(row => row.name)
    const refresh = () => {
        queryClient.invalidateQueries({ queryKey: ['available-models'] })
        return queryClient.invalidateQueries({ queryKey: ['modelRates'] })
    }

    const toggle = useMutation({
        mutationFn: (rate: ModelRate) =>
            modelRateApi.update(rate.id, {
                modelPattern: rate.modelPattern,
                promptPrice: rate.promptPrice,
                cacheReadPrice: rate.cacheReadPrice,
                cacheWrite5mPrice: rate.cacheWrite5mPrice,
                cacheWrite1hPrice: rate.cacheWrite1hPrice,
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
            setDeletingRate(null)
            return refresh()
        },
        onError: () => toast.error('删除失败，请重试'),
    })

    const pending = toggle.isPending || remove.isPending
    const query = search.trim().toLowerCase()
    const { coverage, unpriced } = useMemo(() => rateCoverage(ratesQuery.data ?? [], view.rows), [ratesQuery.data, view.rows])
    const matchesSearch = new Set(view.matching)
    const scoped = coverage.filter(({ covered }) => !view.selected || covered.length)
    const visible = scoped.filter(({ rate, covered }) =>
        (filter === 'all' || rate.enabled === (filter === 'enabled')) &&
        (rate.modelPattern.toLowerCase().includes(query) || covered.some(row => matchesSearch.has(row))),
    )
    const missing = view.matching.filter(row => unpriced.has(row))
    const open = (model = '', useCatalog = false, rate?: ModelRate) =>
        setEditor({ initialModel: model, useCatalog, rate })

    const { listRef, rows: pageRows, pagination } = useListPage(visible, [search, view.selected?.id, filter])

    return (
        <div className="space-y-4">
            <PageHeader
                title="模型费率"
                description="按实际计费模型匹配全局费率。精确规则优先，其次匹配最长前缀。价格单位为美元 / 百万 Token。"
                actions={
                    <>
                        <Button variant="surface" onClick={() => open('', true)}>
                            <Download />
                            从 models.dev 获取
                        </Button>
                        <Button onClick={() => open()}>
                            <Plus />
                            添加费率
                        </Button>
                    </>
                }
            />

            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <div className="space-y-3 border-b border-line px-3.5 py-4 sm:px-5">
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="min-w-0 flex-[1_1_22rem]">
                            {modelsQuery.isError ? (
                                <p className="text-[12px] text-warn">分组加载失败，请重试。</p>
                            ) : <ModelGroupFilter view={view} />}
                        </div>
                        <SearchInput compact value={search} onChange={e => setSearch(e.target.value)}
                            onClear={() => setSearch('')} aria-label="搜索规则和模型" placeholder="搜索规则、计费模型或别名…"
                            wrapperClassName="w-full sm:w-64" />
                    </div>
                    <div className="flex flex-wrap items-center justify-between gap-3">
                        <SegmentedControl
                            ariaLabel="按费率状态筛选"
                            size="sm"
                            value={filter}
                            onChange={setFilter}
                            options={[
                                { value: 'all', label: '全部', badge: scoped.length },
                                {
                                    value: 'enabled',
                                    label: '启用中',
                                    badge: scoped.filter(({ rate }) => rate.enabled).length,
                                    badgeTone: 'ok',
                                },
                                {
                                    value: 'disabled',
                                    label: '已停用',
                                    badge: scoped.filter(({ rate }) => !rate.enabled).length,
                                },
                            ]}
                        />
                        <span className="text-[12px] text-tx-2">
                            {view.selected ? '显示分组单价（' + factor(multiplier) + '），编辑会修改全局基础费率' : '当前为全局基础单价，选择分组查看实际报价'}
                        </span>
                    </div>
                </div>

                {view.hasGroupFilter && modelsQuery.isError ? (
                    <CatalogEmpty view={view} admin />
                ) : modelsQuery.isLoading && view.hasGroupFilter ? (
                    <LoadingState label="正在读取分组…" />
                ) : view.invalidGroup ? (
                    <CatalogEmpty view={view} admin />
                ) : ratesQuery.isLoading ? (
                    <LoadingState />
                ) : ratesQuery.isError ? (
                    <LoadError label="费率" retry={() => ratesQuery.refetch()} />
                ) : visible.length === 0 ? (
                    <EmptyState
                        icon={<Coins className="h-5 w-5" />}
                        title={rates.length ? '没有匹配的费率规则' : '暂无费率规则'}
                        action={(filter !== 'all' || search) && <Button variant="light" onClick={() => { setFilter('all'); setSearch('') }}>清除筛选</Button>}
                        description={
                            rates.length
                                ? '尝试更换筛选状态或搜索关键词。'
                                : '可点击右上角添加，或直接从下方的待定价模型快速导入参考价。'
                        }
                    />
                ) : (
                    <Table className="rate-coverage-table whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>模型 / 匹配规则</TableHead>
                                <TableHead>输入上下文</TableHead>
                                <TableHead className="text-right">{view.selected ? '分组输入价' : '基础输入价'}</TableHead>
                                <TableHead className="text-right">{view.selected ? '分组输出价' : '基础输出价'}</TableHead>
                                <TableHead className="text-right">缓存读写价</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {pageRows.map(({ rate, groups, covered }) => (
                                <TableRow key={rate.id}>
                                    <TableCell>
                                        <div className="flex items-center gap-2">
                                            <span className="font-mono text-[13px] font-semibold text-tx">
                                                {rate.modelPattern}
                                            </span>
                                            {rate.modelPattern.endsWith('*') && (
                                                <Badge variant="accent">前缀</Badge>
                                            )}
                                        </div>
                                        <CoveredModels rows={covered} wildcard={rate.modelPattern.endsWith('*')} />
                                        {view.showGroups && !!groups.length && (
                                            <div className="mt-1.5 max-w-64">
                                                <ModelMemberships groups={groups} onSelect={view.select} />
                                            </div>
                                        )}
                                    </TableCell>
                                    <TableCell className="text-[12px] leading-6 text-tx-2">
                                        <span className="rate-mobile-title hidden text-[11px] text-tx-3">输入上下文</span>
                                        <div>{rate.tiers?.length ? '基础价' : '全部长度'}</div>
                                        {rate.tiers?.map((tier) => (
                                            <div key={tier.aboveTokens} className="font-mono">
                                                &gt; {tier.aboveTokens.toLocaleString()} Token
                                            </div>
                                        ))}
                                    </TableCell>
                                    {(['promptPrice', 'completionPrice'] as const).map((field) => (
                                        <TableCell
                                            key={field}
                                            className="text-right font-mono leading-6 tabular-nums"
                                        >
                                            <span className="rate-mobile-title hidden font-sans text-[11px] text-tx-3">{field === 'promptPrice' ? '输入价' : '输出价'}</span>
                                            <div className="font-medium text-tx">
                                                {multiplier !== 1 && <span className="mr-1.5 hidden text-[11px] font-normal text-tx-3 md:inline">{usd.format(rate[field])} →</span>}
                                                {previewPrice(rate[field], multiplier)}
                                            </div>
                                            {rate.tiers?.map((tier) => (
                                                <div key={tier.aboveTokens} className="text-tx-2">
                                                    {previewPrice(tier[field], multiplier)}
                                                </div>
                                            ))}
                                        </TableCell>
                                    ))}
                                    <TableCell className="text-right font-mono leading-6 tabular-nums">
                                        <span className="rate-mobile-title hidden font-sans text-[11px] text-tx-3">缓存读写价</span>
                                        {[rate, ...(rate.tiers ?? [])].map((item, index) => {
                                            const read = item.cacheReadPrice ?? rate.cacheReadPrice
                                            const short = item.cacheWrite5mPrice ?? rate.cacheWrite5mPrice
                                            const long = item.cacheWrite1hPrice ?? rate.cacheWrite1hPrice
                                            return (
                                                <div key={index} className="whitespace-normal text-[12px]">
                                                    {index > 0 && (short != null || long != null) && <span>第 {index} 档 · </span>}
                                                    {read == null ? '—' : '读 ' + previewPrice(read, multiplier)}
                                                    {short != null && <div className="text-tx-2">写 5m {previewPrice(short, multiplier)}</div>}
                                                    {long != null && <div className="text-tx-2">写 1h {previewPrice(long, multiplier)}</div>}
                                                </div>
                                            )
                                        })}
                                    </TableCell>
                                    <TableCell>
                                        <Switch
                                            checked={rate.enabled}
                                            disabled={pending}
                                            ariaLabel={`启用 ${rate.modelPattern}`}
                                            label={rate.enabled ? '启用' : '停用'}
                                            onCheckedChange={() => toggle.mutate(rate)}
                                        />
                                    </TableCell>
                                    <TableCell className="text-right">
                                        <div className="inline-flex items-center gap-1.5">
                                            <Button
                                                size="sm"
                                                variant="plain"
                                                disabled={pending}
                                                onClick={() => open(rate.modelPattern, true, rate)}
                                            >
                                                查价
                                            </Button>
                                            <Button
                                                size="sm"
                                                variant="light"
                                                disabled={pending}
                                                onClick={() => open(rate.modelPattern, false, rate)}
                                            >
                                                <Pencil />
                                                编辑
                                            </Button>
                                            <Button
                                                size="iconSm"
                                                variant="destructiveSoft"
                                                disabled={pending}
                                                aria-label={`删除 ${rate.modelPattern}`}
                                                onClick={() => setDeletingRate(rate)}
                                            >
                                                <Trash2 />
                                            </Button>
                                        </div>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
                <Pagination {...pagination} />
            </Card>

            {ratesQuery.isSuccess && !view.invalidGroup && (!view.hasGroupFilter || modelsQuery.isSuccess) && (
                <Card className="overflow-hidden">
                    <div
                        className={`flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 ${missing.length > 0 || modelsQuery.isLoading || modelsQuery.isError ? 'border-b border-line' : ''}`}
                    >
                        <div className="flex flex-wrap items-center gap-2.5">
                            <h2 className="text-[14.5px] font-semibold text-tx">待定价模型</h2>
                            <Badge variant={missing.length > 0 ? 'warn' : view.matching.length ? 'ok' : 'neutral'} dot>
                                {missing.length > 0
                                    ? `${missing.length} 个未定价`
                                    : modelsQuery.isError ? '加载失败' : modelsQuery.isLoading ? '加载中'
                                        : !view.matching.length ? '无模型' : '已全部覆盖'}
                            </Badge>
                            <span className="text-[12px] text-tx-3">
                                {missing.length > 0
                                    ? '未匹配启用规则的模型按免费处理，已被通配符覆盖的不在此列'
                                    : query ? '当前搜索下无待定价模型'
                                        : view.matching.length ? '当前范围内的计费模型均已匹配有效规则' : ''}
                            </span>
                        </div>
                        <Button
                            size="sm"
                            variant="plain"
                            onClick={() => modelsQuery.refetch()}
                            disabled={modelsQuery.isFetching}
                        >
                            <RefreshCw
                                className={modelsQuery.isFetching ? 'animate-spin' : undefined}
                            />
                            刷新模型
                        </Button>
                    </div>

                    {(missing.length > 0 || modelsQuery.isLoading || modelsQuery.isError) && (
                        <div className="max-h-[50dvh] divide-y divide-line overflow-y-auto overscroll-contain">
                            {missing.map(({ name: model, entries }) => {
                                const aliases = [...new Set(entries.map(e => e.model.modelName).filter(name => name !== model))]
                                const existing = rates.find((rate) => rate.modelPattern === model)
                                return (
                                    <div
                                        key={model}
                                        className="flex flex-wrap items-center justify-between gap-2 px-5 py-2.5 transition-colors hover:bg-surface-2/60"
                                    >
                                        <div className="min-w-0 space-y-1">
                                            <div className="break-all font-mono text-[13px] font-medium text-tx">{model}</div>
                                            {!!aliases.length && <div className="break-all text-[12px] text-tx-2">调用别名 · {aliases.join('、')}</div>}
                                            {view.showGroups && <ModelMemberships groups={entries.map(e => e.group)} onSelect={view.select} />}
                                        </div>
                                        <div className="flex items-center gap-1.5">
                                            <Button
                                                size="sm"
                                                variant="plain"
                                                onClick={() => open(model, false, existing)}
                                            >
                                                {existing ? '编辑停用规则' : '手动定价'}
                                            </Button>
                                            <Button
                                                size="sm"
                                                variant="light"
                                                onClick={() => open(model, true, existing)}
                                            >
                                                <Download />
                                                获取参考价
                                            </Button>
                                        </div>
                                    </div>
                                )
                            })}
                            {!missing.length && (
                                <p className="px-5 py-5 text-center text-[13px] text-tx-3">
                                    {modelsQuery.isLoading
                                        ? '正在读取网关模型…'
                                        : '模型加载失败，可手动添加费率'}
                                </p>
                            )}
                        </div>
                    )}
                </Card>
            )}

            {editor && (
                <ModelRateEditor
                    {...editor}
                    rates={rates}
                    models={models}
                    onClose={() => setEditor(null)}
                    onSaved={() => {
                        setEditor(null)
                        toast.success(editor.rate ? '费率已更新' : '费率已创建')
                        setFilter('all')
                        setSearch('')
                        refresh()
                    }}
                />
            )}

            <ConfirmDialog
                open={!!deletingRate}
                onClose={() => setDeletingRate(null)}
                onConfirm={() => deletingRate && remove.mutate(deletingRate.id)}
                loading={remove.isPending}
                destructive
                title="删除模型费率"
                confirmLabel="确认删除"
                description={
                    <>
                        确定删除规则{' '}
                        <strong className="font-mono text-tx">{deletingRate?.modelPattern}</strong>{' '}
                        吗？没有其他匹配规则时，对应模型将按免费计费。
                    </>
                }
            />
        </div>
    )
}
