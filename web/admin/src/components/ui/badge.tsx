import * as React from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const badgeVariants = cva(
    'inline-flex items-center gap-1.5 rounded-[6px] px-2 py-0.5 text-[11.5px] font-medium leading-4 whitespace-nowrap transition-colors',
    {
        variants: {
            variant: {
                default: 'bg-surface-3 text-tx-2',
                neutral: 'bg-surface-3 text-tx-2',
                secondary: 'bg-surface-2 text-tx-2',
                accent: 'bg-acc-soft text-acc',
                ok: 'bg-ok-soft text-ok',
                warn: 'bg-warn-soft text-warn',
                err: 'bg-err-soft text-err',
                destructive: 'bg-err-soft text-err',
                solid: 'bg-acc text-white',
                outline: 'border border-line text-tx-2',
            },
        },
        defaultVariants: {
            variant: 'neutral',
        },
    },
)

const dotColorMap: Record<NonNullable<VariantProps<typeof badgeVariants>['variant']>, string> = {
    default: 'bg-tx-3',
    neutral: 'bg-tx-3',
    secondary: 'bg-tx-3',
    accent: 'bg-acc',
    ok: 'bg-ok',
    warn: 'bg-warn',
    err: 'bg-err',
    destructive: 'bg-err',
    solid: 'bg-white',
    outline: 'bg-tx-3',
}

export interface BadgeProps
    extends React.HTMLAttributes<HTMLSpanElement>,
        VariantProps<typeof badgeVariants> {
    dot?: boolean
}

function Badge({ className, variant = 'neutral', dot = false, children, ...props }: BadgeProps) {
    const tone = variant ?? 'neutral'
    return (
        <span className={cn(badgeVariants({ variant: tone }), className)} {...props}>
            {dot && <span className={cn('h-1.5 w-1.5 shrink-0 rounded-full', dotColorMap[tone])} />}
            {children}
        </span>
    )
}

export { Badge }
