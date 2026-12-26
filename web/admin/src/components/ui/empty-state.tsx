import type { ReactNode } from 'react'
import { AlertCircle, Loader2, RefreshCw } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from './button'

export type MonogramTone = 'accent' | 'ok' | 'warn' | 'err' | 'neutral'

const toneClasses: Record<MonogramTone, string> = {
    accent: 'bg-acc-soft text-acc',
    ok: 'bg-ok-soft text-ok',
    warn: 'bg-warn-soft text-warn',
    err: 'bg-err-soft text-err',
    neutral: 'bg-surface-3 text-tx-2',
}

export function Monogram({
    text,
    tone = 'accent',
    dot,
    size = 'md',
    className,
}: {
    text: string
    tone?: MonogramTone
    dot?: 'ok' | 'warn' | 'err' | 'neutral'
    size?: 'sm' | 'md' | 'lg'
    className?: string
}) {
    const initials = text.trim().slice(0, 2).toUpperCase() || '?'
    const sizeClass =
        size === 'sm'
            ? 'h-7 w-7 rounded-[8px] text-[10.5px]'
            : size === 'lg'
                ? 'h-10 w-10 rounded-[12px] text-[13px]'
                : 'h-8 w-8 rounded-[10px] text-[11px]'

    const dotClass =
        dot === 'ok'
            ? 'bg-ok'
            : dot === 'warn'
                ? 'bg-warn'
                : dot === 'err'
                    ? 'bg-err'
                    : 'bg-tx-3'

    return (
        <span
            className={cn(
                'relative inline-flex shrink-0 items-center justify-center font-bold tracking-tight select-none',
                sizeClass,
                toneClasses[tone],
                className,
            )}
        >
            {initials}
            {dot && (
                <span
                    className={cn(
                        'absolute -right-0.5 -bottom-0.5 h-2.5 w-2.5 rounded-full border-2 border-surface',
                        dotClass,
                    )}
                />
            )}
        </span>
    )
}

export function PageHeader({
    title,
    description,
    actions,
    className,
}: {
    title: string
    description?: ReactNode
    actions?: ReactNode
    className?: string
}) {
    return (
        <header className={cn('page-header flex flex-wrap items-center justify-between gap-x-4 gap-y-3 pb-1', className)}>
            <div className="min-w-0 flex-[1_1_17rem]">
                <h1 className="text-[21px] font-bold leading-tight tracking-tight text-tx sm:text-2xl">
                    {title}
                </h1>
                {description && (
                    <p className="mt-1.5 max-w-3xl break-words text-[12.5px] leading-relaxed text-tx-2 sm:text-[13px]">{description}</p>
                )}
            </div>
            {actions && <div className="page-actions flex max-w-full flex-wrap items-center gap-2">{actions}</div>}
        </header>
    )
}

export function EmptyState({
    icon,
    title,
    description,
    action,
    className,
}: {
    icon: ReactNode
    title: string
    description?: string
    action?: ReactNode
    className?: string
}) {
    return (
        <div
            className={cn(
                'flex flex-col items-center justify-center px-6 py-12 text-center',
                className,
            )}
        >
            <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-[13px] bg-surface-2 text-tx-3">
                {icon}
            </div>
            <p className="text-[14px] font-semibold text-tx">{title}</p>
            {description && (
                <p className="mt-1 max-w-sm text-[12.5px] leading-relaxed text-tx-2">
                    {description}
                </p>
            )}
            {action && <div className="mt-4 flex flex-wrap justify-center gap-2">{action}</div>}
        </div>
    )
}

export function LoadingState({ label = '加载中…', className }: { label?: string; className?: string }) {
    return (
        <div
            role="status"
            className={cn(
                'flex items-center justify-center gap-2 py-12 text-[13px] text-tx-2',
                className,
            )}
        >
            <Loader2 className="h-4 w-4 animate-spin text-acc" />
            <span>{label}</span>
        </div>
    )
}

export function LoadError({ label, retry }: { label: string; retry: () => void }) {
    return (
        <div role="alert">
            <EmptyState icon={<AlertCircle className="size-5 text-err" />} title={label + '加载失败'}
                action={<Button variant="plain" onClick={retry}><RefreshCw />重新加载</Button>} />
        </div>
    )
}
