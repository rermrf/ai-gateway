import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Coins, Download, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { modelApi, modelRateApi } from '@/api'
import { ModelRateEditor } from '@/components/ModelRateEditor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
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

const price = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 8,
})

function matches(pattern: string, model: string) {
    return pattern.endsWith('*') ? model.startsWith(pattern.slice(0, -1)) : pattern === model
}

export function ModelRates() {
    const [editor, setEditor] = useState<EditorState | null>(null)
    const [deletingRate, setDeletingRate] = useState<ModelRate | null>(null)
    const [search, setSearch] = useState('')
    const [filter, setFilter] = useState<'all' | 'enabled' | 'disabled'>('all')

    const queryClient = useQueryClient()
    const ratesQuery = useQuery({ queryKey: ['modelRates'], queryFn: modelRateApi.list })
    const modelsQuery = useQuery({ queryKey: ['available-models'], queryFn: modelApi.listAvailable })

    const rates = ratesQuery.data ?? []
    const models = modelsQuery.data ?? []
    const refresh = () => queryClient.invalidateQueries({ queryKey: ['modelRates'] })

    const toggle = useMutation({
        mutationFn: (rate: ModelRate) =>
            modelRateApi.update(rate.id, {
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
            setDeletingRate(null)
            return refresh()
        },
        onError: () => toast.error('删除失败，请重试'),
    })

    const pending = toggle.isPending || remove.isPending
    const enabled = rates.filter((rate) => rate.enabled)
    const unpriced = models.filter(
        (model) => !enabled.some((rate) => matches(rate.modelPattern, model)),
    )
    const query = search.trim().toLowerCase()
    const visible = rates.filter(
        (rate) =>
            rate.modelPattern.toLowerCase().includes(query) &&
            (filter === 'all' || rate.enabled === (filter === 'enabled')),
    )
    const missing = unpriced.filter((model) => model.toLowerCase().includes(query))
    const open = (model = '', useCatalog = false, rate?: ModelRate) =>
        setEditor({ initialModel: model, useCatalog, rate })

    return (
        <div className="space-y-5">
            <PageHeader
                title="模型费率"
                description="计价单位为美元 / 百万 Token；精确匹配规则优先，其次按最长前缀匹配（如 gpt-*）。"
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

            <Card className="overflow-hidden">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-3.5">
                    <SegmentedControl
                        ariaLabel="按费率状态筛选"
                        value={filter}
                        onChange={setFilter}
                        options={[
                            { value: 'all', label: '全部', badge: rates.length },
                            {
                                value: 'enabled',
                                label: '启用中',
                                badge: enabled.length,
                                badgeTone: 'ok',
                            },
                            {
                                value: 'disabled',
                                label: '已停用',
                                badge: rates.length - enabled.length,
                            },
                        ]}
                    />
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        aria-label="搜索规则和模型"
                        placeholder="搜索规则和模型…"
                        wrapperClassName="w-full sm:w-72"
                    />
                </div>

                {ratesQuery.isLoading ? (
                    <LoadingState />
                ) : ratesQuery.isError ? (
                    <div className="py-12 text-center text-[13px] text-err">
                        费率加载失败，请刷新重试
                    </div>
                ) : visible.length === 0 ? (
                    <EmptyState
                        icon={<Coins className="h-5 w-5" />}
                        title={rates.length ? '没有匹配的费率规则' : '暂无费率规则'}
                        description={
                            rates.length
                                ? '尝试更换筛选状态或搜索关键词。'
                                : '可点击右上角添加，或直接从下方的待定价模型快速导入参考价。'
                        }
                    />
                ) : (
                    <Table className="whitespace-nowrap">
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
                            {visible.map((rate) => (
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
                                    </TableCell>
                                    <TableCell className="text-[12px] leading-6 text-tx-2">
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
                                            <div className="font-medium text-tx">
                                                {price.format(rate[field])}
                                            </div>
                                            {rate.tiers?.map((tier) => (
                                                <div key={tier.aboveTokens} className="text-tx-2">
                                                    {price.format(tier[field])}
                                                </div>
                                            ))}
                                        </TableCell>
                                    ))}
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
            </Card>

            {ratesQuery.isSuccess && (
                <Card className="overflow-hidden">
                    <div
                        className={`flex flex-wrap items-center justify-between gap-3 px-5 py-3.5 ${missing.length > 0 || modelsQuery.isLoading || modelsQuery.isError ? 'border-b border-line' : ''}`}
                    >
                        <div className="flex flex-wrap items-center gap-2.5">
                            <h2 className="text-[14.5px] font-semibold text-tx">待定价模型</h2>
                            <Badge variant={missing.length > 0 ? 'warn' : 'ok'} dot>
                                {missing.length > 0
                                    ? `${missing.length} 个未定价`
                                    : models.length
                                        ? '已全部覆盖'
                                        : '0'}
                            </Badge>
                            <span className="text-[12px] text-tx-3">
                                {missing.length > 0
                                    ? '未匹配启用规则的模型按免费处理，已被通配符覆盖的不在此列'
                                    : query
                                        ? '当前搜索下无待定价模型'
                                        : '所有可用模型均已匹配有效费率规则'}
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
                        <div className="max-h-80 divide-y divide-line overflow-y-auto">
                            {missing.map((model) => {
                                const existing = rates.find((rate) => rate.modelPattern === model)
                                return (
                                    <div
                                        key={model}
                                        className="flex flex-wrap items-center justify-between gap-2 px-5 py-2.5 transition-colors hover:bg-surface-2/60"
                                    >
                                        <span className="break-all font-mono text-[13px] text-tx">
                                            {model}
                                        </span>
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
