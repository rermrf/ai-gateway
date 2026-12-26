import { useState } from 'react'
import { Link } from 'react-router-dom'
import { ChevronDown, KeyRound, RefreshCw } from 'lucide-react'

import {
    CatalogEmpty,
    CatalogSearch,
    ModelGroupFilter,
    ModelMemberships,
    ModelName,
} from '@/components/ModelGroups'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardTitle } from '@/components/ui/card'
import { useModelCatalog, type CatalogView, type ModelRow } from '@/lib/modelCatalog'
import { factor, usd } from '@/lib/pricing'
import { cn } from '@/lib/utils'
import type { CatalogGroup, CatalogModel } from '@/types'

type Price = CatalogModel['price']

// 多个组的基础价和阶梯都相同时只展示一次。
function quotesFor(row: ModelRow) {
    const quotes = new Map<string, { groups: CatalogGroup[]; price: Price; base: Price }>()
    for (const { group, model } of row.entries) {
        const key = JSON.stringify(
            model.price ? [group.priceMultiplier, model.price, model.basePrice] : null,
        )
        const quote = quotes.get(key) ?? { price: model.price, base: model.basePrice, groups: [] }
        quote.groups.push(group)
        quotes.set(key, quote)
    }
    return [...quotes.values()].sort(
        (a, b) => (a.price?.promptPrice ?? Infinity) - (b.price?.promptPrice ?? Infinity),
    )
}

function Amounts({
    price,
    unavailable = false,
    starting = false,
}: {
    price: Price
    unavailable?: boolean
    starting?: boolean
}) {
    return (
        <div className="catalog-amounts grid grid-cols-2 gap-2 text-right font-mono text-[13px] tabular-nums">
            {(['promptPrice', 'completionPrice'] as const).map((field, i) => (
                <div key={field} className="min-w-0 break-all">
                    <span className="catalog-price-label mr-1.5 font-sans text-[12px] text-tx-3">
                        {i ? '输出' : '输入'}
                    </span>
                    {unavailable ? (
                        '—'
                    ) : price ? (
                        <>
                            {usd.format(price[field])}
                            {starting && <span className="ml-1 font-sans text-[11px] text-tx-3">起</span>}
                        </>
                    ) : (
                        <span className="font-sans text-[12px] text-tx-3">未定价</span>
                    )}
                </div>
            ))}
            {!unavailable && price && ([
                ['缓存读取', price.cacheReadPrice],
                ['写入 5 分钟', price.cacheWrite5mPrice],
                ['写入 1 小时', price.cacheWrite1hPrice],
            ] as const).map(([label, amount]) => amount != null && (
                <div key={label} className="col-span-2 text-[12px] text-tx-2">
                    <span className="font-sans">{label} </span>{usd.format(amount)}{starting && ' 起'}
                </div>
            ))}
        </div>
    )
}

function PriceRow({ row, view }: { row: ModelRow; view: CatalogView }) {
    const [expanded, setExpanded] = useState(false)
    const quotes = quotesFor(row)
    const price = quotes[0].price
    const compare = quotes.length > 1
    const tiers = price?.tiers?.length ?? 0
    const adjusted = !!price && quotes[0].groups[0].priceMultiplier !== 1
    const canExpand = compare || tiers > 0 || adjusted
    const amounts = quotes.flatMap((q) => (q.price ? [q.price] : []))
    const lowestCachePrice = (field: 'cacheReadPrice' | 'cacheWrite5mPrice' | 'cacheWrite1hPrice') =>
        amounts.every((p) => p[field] != null)
            ? Math.min(...amounts.map((p) => p[field] ?? Infinity))
            : undefined
    const floor =
        compare && amounts.length === quotes.length
            ? {
                  promptPrice: Math.min(...amounts.map((p) => p.promptPrice)),
                  cacheReadPrice: lowestCachePrice('cacheReadPrice'),
                  cacheWrite5mPrice: lowestCachePrice('cacheWrite5mPrice'),
                  cacheWrite1hPrice: lowestCachePrice('cacheWrite1hPrice'),
                  completionPrice: Math.min(...amounts.map((p) => p.completionPrice)),
              }
            : undefined
    return (
        <li className="px-5 py-3">
            <div className="catalog-price-line">
                <div className="min-w-0 space-y-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                        <ModelName name={row.name} />
                        {canExpand && (
                            <button
                                type="button"
                                aria-expanded={expanded}
                                onClick={() => setExpanded(!expanded)}
                                className="inline-flex items-center gap-1 rounded-[7px] bg-acc-soft px-2 py-1 text-[11.5px] font-medium text-acc hover:bg-acc/20"
                            >
                                {compare ? '比较分组价格' : tiers ? tiers + ' 档阶梯' : '价格明细'}
                                <ChevronDown
                                    className={cn(
                                        'size-3.5 transition-transform',
                                        expanded && 'rotate-180',
                                    )}
                                />
                            </button>
                        )}
                    </div>
                    {view.showGroups && !(compare && expanded) && (
                        <ModelMemberships groups={row.entries.map((e) => e.group)} onSelect={view.select} />
                    )}
                </div>
                {compare && !floor ? (
                    <div className="catalog-compare text-[12px] text-tx-2">部分分组未定价</div>
                ) : (
                    <Amounts
                        price={floor ?? price}
                        starting={compare}
                        unavailable={view.query.data?.pricingUnavailable}
                    />
                )}
            </div>
            {expanded && canExpand && (
                <div className="mt-2 divide-y divide-line rounded-[12px] bg-surface-2">
                    {quotes.map((quote) => (
                        <div key={quote.groups[0].id} className="space-y-2 py-3">
                            <div className="catalog-price-line">
                                <div className="min-w-0 pl-3 text-[12px] text-tx-2">
                                    {compare ? (
                                        <ModelMemberships groups={quote.groups} onSelect={view.select} />
                                    ) : (
                                        '分组单价 · ' + factor(quote.groups[0].priceMultiplier)
                                    )}
                                </div>
                                <Amounts price={quote.price} />
                            </div>
                            {quote.base && quote.groups[0].priceMultiplier !== 1 && (
                                <div className="catalog-price-line text-tx-3">
                                    <span className="pl-3 text-[12px]">倍率前基础单价</span>
                                    <Amounts price={quote.base} />
                                </div>
                            )}
                            {quote.price?.tiers?.map((t) => (
                                <div key={t.aboveTokens} className="catalog-price-line">
                                    <div className="pl-3 text-[12px] text-tx-2">
                                        输入超过 {t.aboveTokens.toLocaleString()} Token
                                    </div>
                                    <Amounts price={{
                                        ...t, cacheReadPrice: t.cacheReadPrice ?? quote.price?.cacheReadPrice,
                                        cacheWrite5mPrice: t.cacheWrite5mPrice ?? quote.price?.cacheWrite5mPrice,
                                        cacheWrite1hPrice: t.cacheWrite1hPrice ?? quote.price?.cacheWrite1hPrice,
                                    }} />
                                </div>
                            ))}
                        </div>
                    ))}
                </div>
            )}
        </li>
    )
}

export function ModelPricingList() {
    const view = useModelCatalog('user')
    const { listRef, rows: pageRows, pagination } = useListPage(view.matching, [view.search, view.selected?.id])
    const activeGroup = view.selected ?? (view.groups.length === 1 ? view.groups[0] : undefined)
    return (
        <Card ref={listRef} className="min-w-0 scroll-mt-4 overflow-hidden [container-type:inline-size]">
            <div className="space-y-4 px-5 pb-3 pt-5">
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <div>
                        <div className="flex items-center gap-2">
                            <CardTitle>可用模型及价格</CardTitle>
                            {view.query.isSuccess && !view.invalidGroup && (
                                <Badge variant="secondary">{view.matching.length} 个模型</Badge>
                            )}
                        </div>
                        <p className="mt-1 text-[12px] text-tx-2">
                            美元 / 百万 Token · 已计入分组倍率，工具按次另计
                        </p>
                    </div>
                    <div className="flex w-full max-w-full items-center gap-1 sm:w-64">
                        <CatalogSearch view={view} />
                        <Button
                            size="icon"
                            variant="ghost"
                            aria-label="刷新模型和价格"
                            disabled={view.query.isFetching}
                            onClick={() => view.query.refetch()}
                        >
                            <RefreshCw className={view.query.isFetching ? 'animate-spin' : ''} />
                        </Button>
                    </div>
                </div>
                {view.groups.length > 0 && (
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="min-w-0 flex-[1_1_16rem]">
                            <ModelGroupFilter view={view} />
                        </div>
                        {activeGroup && !!activeGroup.models.length && !view.invalidGroup && (
                            <Button asChild size="sm" variant="light" className="ml-auto">
                                <Link to={`/api-keys?newGroup=${activeGroup.id}`}>
                                    <KeyRound />
                                    用此分组创建密钥
                                </Link>
                            </Button>
                        )}
                    </div>
                )}
                {view.query.data?.pricingUnavailable && (
                    <p role="alert" className="text-[12px] text-warn">
                        暂时无法读取价格，请刷新重试。
                    </p>
                )}
            </div>
            {view.invalidGroup || !view.matching.length ? (
                <CatalogEmpty view={view} />
            ) : (
                <>
                    <div className="catalog-price-line catalog-price-header bg-surface-2 px-5 py-2 text-[12px] font-medium text-tx-2">
                        <span>{view.showGroups ? '模型名称 / 可用分组' : '模型名称'}</span>
                        <div className="grid grid-cols-2 gap-2 text-right">
                            <span>输入价格</span>
                            <span>输出价格</span>
                        </div>
                    </div>
                    <ul key={view.selected?.id ?? 0} className="divide-y divide-line">
                        {pageRows.map((row) => (
                            <PriceRow key={row.name} row={row} view={view} />
                        ))}
                    </ul>
                    <Pagination {...pagination} />
                </>
            )}
        </Card>
    )
}
