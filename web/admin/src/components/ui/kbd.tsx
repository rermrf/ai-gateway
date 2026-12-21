import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
    return (
        <kbd
            className={cn(
                'inline-flex shrink-0 items-center rounded-[6px] bg-surface-2 px-1.5 py-0.5 font-sans text-[11px] font-medium leading-4 text-tx-3',
                className,
            )}
        >
            {children}
        </kbd>
    )
}
