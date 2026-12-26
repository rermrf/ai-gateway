import type { LucideIcon } from 'lucide-react'

import { cn } from '@/lib/utils'
import { Card } from './card'

interface Metric {
    title: string
    value: string
    note: string
    icon: LucideIcon
    tone?: string
    loading?: boolean
}

export function MetricGrid({ label, items }: { label: string; items: Metric[] }) {
    return (
        <section aria-label={label} className={cn('grid grid-cols-2 gap-3', items.length === 5 ? 'dashboard-metrics' : 'xl:grid-cols-4')}>
            {items.map(({ title, value, note, icon: Icon, tone = 'bg-acc-soft text-acc', loading }) => (
                <Card key={title} className="p-3.5 sm:p-4">
                    <div className="flex items-center justify-between gap-1 text-[13px] font-medium text-tx-2 max-[360px]:text-xs">
                        {title}
                        <span className={cn('grid size-7 shrink-0 place-items-center rounded-lg max-[360px]:size-5', tone)}><Icon className="size-4" /></span>
                    </div>
                    {loading ? <div className="mt-2 h-12 animate-pulse rounded-lg bg-surface-2" /> : (
                        <>
                            <p className="mt-1 break-all text-[clamp(18px,2vw,26px)] font-semibold leading-tight tracking-tight tabular-nums" title={value}>{value}</p>
                            <p className="mt-1.5 text-xs tabular-nums text-tx-3">{note}</p>
                        </>
                    )}
                </Card>
            ))}
        </section>
    )
}
