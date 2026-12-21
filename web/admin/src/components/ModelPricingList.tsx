import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Coins } from 'lucide-react'

import { modelApi } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Card, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState, LoadingState } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const fmt = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    maximumFractionDigits: 6,
})

export function ModelPricingList() {
    const [search, setSearch] = useState('')
    const { data: models = [], isLoading } = useQuery({
        queryKey: ['models-pricing'],
        queryFn: modelApi.listWithPricing,
    })

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        if (!q) return models
        return models.filter((m) => m.modelName.toLowerCase().includes(q))
    }, [models, search])

    return (
        <Card className="overflow-hidden">
            <CardHeader className="flex-row flex-wrap items-center justify-between gap-3 space-y-0 border-b border-line py-4">
                <div>
                    <CardTitle>可用模型及价格</CardTitle>
                    <p className="mt-0.5 text-[12px] text-tx-2">
                        单位：美元 / 百万 Token（$/1M tokens）
                    </p>
                </div>
                {models.length > 0 && (
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder="筛选模型名称…"
                        wrapperClassName="w-full sm:w-56"
                    />
                )}
            </CardHeader>

            {isLoading ? (
                <LoadingState />
            ) : filtered.length === 0 ? (
                <EmptyState
                    icon={<Coins className="h-5 w-5" />}
                    title={models.length ? '没有匹配的模型' : '暂无可用模型'}
                />
            ) : (
                <Table className="tabular-nums">
                    <TableHeader>
                        <TableRow>
                            <TableHead>模型名称</TableHead>
                            <TableHead className="text-right">输入价格</TableHead>
                            <TableHead className="text-right">输出价格</TableHead>
                        </TableRow>
                    </TableHeader>
                    <TableBody>
                        {filtered.map((model) => (
                            <TableRow key={model.modelName}>
                                <TableCell>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <span className="font-mono text-[13px] font-medium text-tx">
                                            {model.modelName}
                                        </span>
                                        {!!model.tiers?.length && (
                                            <Badge variant="accent">
                                                含 {model.tiers.length} 档阶梯
                                            </Badge>
                                        )}
                                    </div>
                                </TableCell>
                                <TableCell className="text-right font-mono">
                                    {model.promptPrice > 0 ? (
                                        <span className="text-tx">{fmt.format(model.promptPrice)}</span>
                                    ) : (
                                        <span className="text-tx-3">免费 / 未定价</span>
                                    )}
                                </TableCell>
                                <TableCell className="text-right font-mono">
                                    {model.completionPrice > 0 ? (
                                        <span className="text-tx">
                                            {fmt.format(model.completionPrice)}
                                        </span>
                                    ) : (
                                        <span className="text-tx-3">免费 / 未定价</span>
                                    )}
                                </TableCell>
                            </TableRow>
                        ))}
                    </TableBody>
                </Table>
            )}
        </Card>
    )
}
