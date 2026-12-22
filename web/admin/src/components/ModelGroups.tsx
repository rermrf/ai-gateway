import { useState } from 'react'
import { ChevronDown, Copy, Cpu, Layers, LockKeyhole, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'

import { MultiplierBadge } from '@/components/GroupPricing'
import { factor } from '@/lib/pricing'
import { Button } from '@/components/ui/button'
import { EmptyState, LoadingState } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import type { CatalogView } from '@/lib/modelCatalog'
import { cn } from '@/lib/utils'
import type { CatalogGroup } from '@/types'

export function CatalogSearch({ view }: { view: CatalogView }) {
    return (
        <SearchInput
            compact
            value={view.search}
            aria-label="搜索模型"
            placeholder="搜索模型名称…"
            onChange={(e) => view.setSearch(e.target.value)}
            onClear={() => view.setSearch('')}
            wrapperClassName="min-w-0 flex-1"
        />
    )
}

export function ModelGroupFilter({ view, compact = false }: { view: CatalogView; compact?: boolean }) {
    const { counts, selected, total, select } = view
    if (!counts.length) return null
    if (counts.length === 1) {
        return (
            <div className="inline-flex min-w-0 max-w-full items-center gap-2 text-[12.5px] text-tx-2">
                <Layers className="size-4 shrink-0 text-acc" />
                <span className="truncate" title={counts[0].name}>
                    {counts[0].name}
                </span>
                {counts[0].accessMode === 'exclusive' && <span className="shrink-0 text-acc">专属</span>}
                <MultiplierBadge value={counts[0].priceMultiplier} />
                <span className="shrink-0 tabular-nums text-tx-3">· {total} 个模型</span>
            </div>
        )
    }
    const options = [
        { id: 0, name: '全部分组', count: total, priceMultiplier: undefined, accessMode: undefined },
        ...counts,
    ]
    const many =
        counts.length > (compact ? 2 : 4) || counts.some((group) => group.name.length > (compact ? 6 : 10))
    const dropdown = (
        <label className="relative flex h-[34px] min-w-0 items-center rounded-[11px] bg-surface-2 px-3 text-[13px] focus-within:ring-2 focus-within:ring-acc/40">
            <Layers className="size-4 shrink-0 text-acc" />
            <select
                aria-label="按供应商分组筛选"
                value={selected?.id ?? 0}
                onChange={(e) => select(Number(e.target.value))}
                className="h-full w-full min-w-0 cursor-pointer appearance-none truncate bg-transparent pl-2 pr-5 font-medium text-tx outline-none"
            >
                {options.map((o) => (
                    <option key={o.id} value={o.id}>
                        {o.accessMode === 'exclusive' ? '专属 · ' : ''}
                        {o.name}
                        {o.id ? ' · ' + factor(o.priceMultiplier) : ''} · {o.count}
                    </option>
                ))}
            </select>
            <ChevronDown className="pointer-events-none absolute right-3 size-4 text-tx-3" />
        </label>
    )
    return (
        <div className={cn('min-w-0 [container-type:inline-size]', compact && 'compact-group-filter')}>
            <div className={many ? 'max-w-full' : 'model-group-dropdown'}>{dropdown}</div>
            {!many && (
                <div role="group" aria-label="按供应商分组筛选" className="model-group-tabs gap-1">
                    {options.map((o) => {
                        const active = o.id === (selected?.id ?? 0)
                        return (
                            <button
                                key={o.id}
                                type="button"
                                aria-pressed={active}
                                onClick={() => select(o.id)}
                                className={cn(
                                    'inline-flex h-[34px] min-w-0 items-center gap-1.5 rounded-[10px] px-2.5 text-[12.5px] font-medium transition-colors focus-visible:ring-2 focus-visible:ring-acc/40',
                                    active
                                        ? 'bg-acc-soft text-acc'
                                        : 'text-tx-2 hover:bg-surface-2 hover:text-tx',
                                )}
                            >
                                {o.id === 0 && <Layers className="size-3.5 shrink-0" />}
                                {o.accessMode === 'exclusive' && (
                                    <LockKeyhole className="size-3.5 shrink-0" aria-label="专属分组" />
                                )}
                                <span className="truncate" title={o.name}>
                                    {o.name}
                                </span>
                                {o.id > 0 && <MultiplierBadge value={o.priceMultiplier} />}
                                <span className="text-[11px] tabular-nums opacity-80">{o.count}</span>
                            </button>
                        )
                    })}
                </div>
            )}
        </div>
    )
}

export function ModelMemberships({
    groups,
    onSelect,
    limit = 2,
}: {
    groups: CatalogGroup[]
    onSelect: (id: number) => void
    limit?: number
}) {
    const [expanded, setExpanded] = useState(false)
    const unique = [...new Map(groups.map((g) => [g.id, g])).values()]
    const more = unique.length - limit
    if (!unique.length) return null
    return (
        <div
            className={cn(
                'flex min-w-0 flex-wrap items-center gap-1',
                expanded && 'max-h-36 overflow-y-auto py-1',
            )}
        >
            {(expanded ? unique : unique.slice(0, limit)).map((g) => (
                <button
                    type="button"
                    key={g.id}
                    title={g.name}
                    aria-label={`仅查看${g.name}`}
                    onClick={() => onSelect(g.id)}
                    className="inline-flex max-w-full items-center gap-1 truncate rounded-[6px] bg-surface-2 px-2 py-0.5 text-[11.5px] font-medium text-tx-2 transition-colors hover:bg-acc-soft hover:text-acc focus-visible:ring-2 focus-visible:ring-acc/40"
                >
                    {g.accessMode === 'exclusive' && (
                        <LockKeyhole className="size-3 shrink-0" aria-label="专属分组" />
                    )}
                    <span className="truncate">{g.name}</span>
                    <span
                        className={cn(
                            'shrink-0 font-mono text-[11px]',
                            g.priceMultiplier < 1 && 'text-ok',
                            g.priceMultiplier > 1 && 'text-warn',
                        )}
                    >
                        {factor(g.priceMultiplier)}
                    </span>
                </button>
            ))}
            {more > 0 && (
                <button
                    type="button"
                    aria-expanded={expanded}
                    onClick={() => setExpanded(!expanded)}
                    className="rounded-md px-1.5 py-0.5 text-[11.5px] font-medium text-acc hover:bg-acc-soft"
                >
                    {expanded ? '收起' : '+' + more}
                </button>
            )}
        </div>
    )
}

export function ModelName({ name }: { name: string }) {
    const copy = async () => {
        try {
            await navigator.clipboard.writeText(name)
            toast.success('已复制模型 ID')
        } catch {
            toast.error('复制失败，请手动复制模型 ID')
        }
    }
    return (
        <div className="flex min-w-0 items-center gap-1">
            <span className="break-all font-mono text-[13px] font-semibold text-tx">{name}</span>
            <Button
                type="button"
                variant="ghost"
                size="iconSm"
                aria-label={`复制模型 ${name}`}
                title="复制模型 ID"
                className="size-6 shrink-0 text-tx-3 hover:text-acc"
                onClick={copy}
            >
                <Copy />
            </Button>
        </div>
    )
}

export function CatalogEmpty({ view, admin = false }: { view: CatalogView; admin?: boolean }) {
    if (view.query.isLoading) return <LoadingState label="正在加载模型…" />
    const failed = view.query.isError
    const noGroups = !view.groups.length
    const searching = !!view.search.trim()
    const title = failed
        ? '模型加载失败'
        : view.invalidGroup
          ? '所选分组已不可用'
          : noGroups
            ? admin
                ? '暂无启用的分组'
                : '暂无已授权分组'
            : !view.rows.length
              ? '当前分组暂无可用模型'
              : '没有匹配的模型'
    return (
        <EmptyState
            className="py-7"
            icon={<Cpu className="size-5" />}
            title={title}
            description={!failed && noGroups && !admin ? '请联系管理员开通供应商分组。' : undefined}
            action={
                failed ? (
                    <Button variant="plain" size="sm" onClick={() => view.query.refetch()}>
                        <RefreshCw />
                        重试
                    </Button>
                ) : view.invalidGroup || (view.selected && !view.rows.length && view.groups.length > 1) ? (
                    <Button variant="light" size="sm" onClick={() => view.select(0)}>
                        查看全部分组
                    </Button>
                ) : (
                    searching && (
                        <Button variant="plain" size="sm" onClick={() => view.setSearch('')}>
                            清空搜索
                        </Button>
                    )
                )
            }
        />
    )
}
