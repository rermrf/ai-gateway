import type { ReactNode } from 'react'
import { ChevronDown } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

export function FormSection({ title, icon: Icon, summary, children }: {
    title: string
    icon: LucideIcon
    summary: string
    children: ReactNode
}) {
    return (
        <details className="group min-w-0 rounded-xl bg-surface-2">
            <summary className="flex cursor-pointer list-none items-center gap-2 rounded-xl px-4 py-3 text-[13px] focus-visible:outline-acc [&::-webkit-details-marker]:hidden">
                <Icon className="size-4 shrink-0 text-tx-2" />
                <span className="shrink-0 font-semibold">{title}</span>
                <span className="ml-auto truncate text-xs text-tx-2" title={summary}>{summary}</span>
                <ChevronDown className="size-4 shrink-0 text-tx-3 transition-transform group-open:rotate-180" />
            </summary>
            <div className="space-y-3 px-4 pb-4">{children}</div>
        </details>
    )
}
