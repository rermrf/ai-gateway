import * as React from 'react'
import { cn } from '@/lib/utils'

export interface SwitchProps {
    checked: boolean
    onCheckedChange: (checked: boolean) => void
    disabled?: boolean
    label?: string
    ariaLabel?: string
    tone?: 'ok' | 'accent'
    className?: string
}

export const Switch = React.forwardRef<HTMLButtonElement, SwitchProps>(
    (
        {
            checked,
            onCheckedChange,
            disabled = false,
            label,
            ariaLabel,
            tone = 'ok',
            className,
        },
        ref,
    ) => {
        const trackActive = tone === 'ok' ? 'bg-ok' : 'bg-acc'
        return (
            <button
                ref={ref}
                type="button"
                role="switch"
                aria-checked={checked}
                aria-label={ariaLabel ?? label}
                disabled={disabled}
                onClick={() => onCheckedChange(!checked)}
                className={cn(
                    'inline-flex items-center gap-2.5 text-[13px] text-tx select-none focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-45',
                    className,
                )}
            >
                <span
                    className={cn(
                        'relative inline-flex h-6 w-[42px] shrink-0 items-center rounded-full p-[2px] transition-colors duration-normal ease-flyme focus-visible:ring-2 focus-visible:ring-acc/40',
                        checked ? trackActive : 'bg-surface-3',
                    )}
                >
                    <span
                        className={cn(
                            'h-5 w-5 rounded-full bg-white shadow-thumb transition-transform duration-normal ease-flyme',
                            checked ? 'translate-x-[18px]' : 'translate-x-0',
                        )}
                    />
                </span>
                {label && <span className="text-[12.5px] text-tx-2">{label}</span>}
            </button>
        )
    },
)
Switch.displayName = 'Switch'
