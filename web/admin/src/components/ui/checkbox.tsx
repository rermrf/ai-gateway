import * as React from 'react'
import { Check, Minus } from 'lucide-react'
import { cn } from '@/lib/utils'

export interface CheckboxProps {
    checked: boolean
    indeterminate?: boolean
    onCheckedChange: (checked: boolean) => void
    disabled?: boolean
    label?: React.ReactNode
    ariaLabel?: string
    className?: string
    name?: string
}

export const Checkbox = React.forwardRef<HTMLButtonElement, CheckboxProps>(
    (
        {
            checked,
            indeterminate = false,
            onCheckedChange,
            disabled = false,
            label,
            ariaLabel,
            className,
            name,
        },
        ref,
    ) => {
        return (
            <button
                ref={ref}
                type="button"
                role="checkbox"
                aria-checked={indeterminate ? 'mixed' : checked}
                aria-label={ariaLabel}
                disabled={disabled}
                onClick={() => onCheckedChange(!checked)}
                className={cn(
                    'group inline-flex items-center gap-2 text-left text-[13px] text-tx select-none focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-45',
                    className,
                )}
            >
                {name && <input type="hidden" name={name} value={checked ? 'on' : ''} />}
                <span
                    className={cn(
                        'flex h-[18px] w-[18px] shrink-0 items-center justify-center rounded-[6px] border transition-all duration-fast ease-flyme group-focus-visible:ring-2 group-focus-visible:ring-acc/30',
                        checked || indeterminate
                            ? 'border-transparent bg-[var(--action)] text-white'
                            : 'border-tx-3/65 bg-transparent group-hover:border-tx-2',
                    )}
                >
                    {indeterminate ? <Minus className="size-3.5 stroke-[2.5]" /> : checked && <Check className="size-3.5 stroke-[2.5]" />}
                </span>
                {label && <span className="min-w-0 leading-snug">{label}</span>}
            </button>
        )
    },
)
Checkbox.displayName = 'Checkbox'
