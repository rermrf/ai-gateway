import { cn } from '@/lib/utils'

export type SegmentBadgeTone = 'neutral' | 'accent' | 'ok' | 'warn' | 'err'

export interface SegmentOption<T extends string = string> {
    value: T
    label: string
    badge?: string | number
    badgeTone?: SegmentBadgeTone
    disabled?: boolean
}

const badgeTones: Record<SegmentBadgeTone, string> = {
    neutral: 'bg-surface-3 text-tx-2',
    accent: 'bg-acc-soft text-acc',
    ok: 'bg-ok-soft text-ok',
    warn: 'bg-warn-soft text-warn',
    err: 'bg-err-soft text-err',
}

export interface SegmentedControlProps<T extends string = string> {
    value: T
    onChange: (value: T) => void
    options: SegmentOption<T>[]
    size?: 'sm' | 'md' | 'form'
    equal?: boolean
    className?: string
    ariaLabel?: string
}

export function SegmentedControl<T extends string = string>({
    value,
    onChange,
    options,
    size = 'md',
    equal = false,
    className,
    ariaLabel,
}: SegmentedControlProps<T>) {
    const heightClass =
        size === 'sm'
            ? 'h-7 px-2.5 text-[12px] rounded-[8px]'
            : size === 'form'
                ? 'h-8 px-3.5 text-[13px] rounded-[9px]'
                : 'h-7 px-3 text-[12.5px] rounded-[8px]'

    const trackRadius = size === 'form' ? 'rounded-[12px]' : 'rounded-[11px]'

    return (
        <div
            role="radiogroup"
            aria-label={ariaLabel}
            className={cn(
                'inline-flex max-w-full items-center gap-0.5 bg-surface-3 p-[3px] select-none',
                !equal && 'flex-wrap',
                trackRadius,
                equal && 'flex w-full',
                className,
            )}
        >
            {options.map((opt) => {
                const active = opt.value === value
                const tone = opt.badgeTone ?? 'neutral'
                return (
                    <button
                        key={opt.value}
                        type="button"
                        role="radio"
                        aria-checked={active}
                        disabled={opt.disabled}
                        tabIndex={active || !options.some(o => o.value === value && !o.disabled) ? 0 : -1}
                        onClick={() => { if (!active) onChange(opt.value) }}
                        onKeyDown={event => {
                            const keys = ['ArrowLeft', 'ArrowUp', 'ArrowRight', 'ArrowDown', 'Home', 'End']
                            if (!keys.includes(event.key)) return
                            event.preventDefault()
                            const enabled = options.filter(o => !o.disabled)
                            const index = enabled.indexOf(opt)
                            const next = event.key === 'Home' ? 0 : event.key === 'End' ? enabled.length - 1
                                : (index + (keys.indexOf(event.key) < 2 ? -1 : 1) + enabled.length) % enabled.length
                            const buttons = event.currentTarget.parentElement?.querySelectorAll<HTMLButtonElement>('button:enabled')
                            buttons?.[next]?.focus()
                            onChange(enabled[next].value)
                        }}
                        className={cn(
                            'inline-flex max-w-full items-center justify-center gap-1.5 whitespace-nowrap transition-all duration-fast ease-flyme focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc/40 disabled:cursor-not-allowed disabled:opacity-45',
                            heightClass,
                            equal && 'min-w-0 flex-1',
                            opt.badge !== undefined && 'pr-2',
                            active
                                ? 'bg-surface font-semibold text-tx shadow-item'
                                : 'font-medium text-tx-2 hover:bg-surface/50 hover:text-tx',
                        )}
                    >
                        <span className="truncate">{opt.label}</span>
                        {opt.badge !== undefined && (
                            <span
                                className={cn(
                                    'rounded-[6px] px-1.5 py-0.5 text-[11px] font-medium leading-[14px] tabular-nums',
                                    active && tone === 'neutral'
                                        ? 'bg-surface-2 text-tx-2'
                                        : badgeTones[tone],
                                )}
                            >
                                {opt.badge}
                            </span>
                        )}
                    </button>
                )
            })}
        </div>
    )
}
