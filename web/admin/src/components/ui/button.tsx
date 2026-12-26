import * as React from 'react'
import { Slot } from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const buttonVariants = cva(
    'inline-flex items-center justify-center gap-1.5 whitespace-nowrap font-medium transition-all duration-fast ease-flyme select-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc/40 disabled:pointer-events-none disabled:opacity-45 [&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0',
    {
        variants: {
            variant: {
                default: 'bg-[var(--action)] text-white shadow-item hover:brightness-110 active:brightness-95',
                plain: 'bg-surface-2 text-tx hover:bg-surface-3 active:opacity-85',
                surface: 'border border-line bg-surface text-tx shadow-item hover:border-acc/40 hover:text-acc active:bg-surface-2',
                light: 'bg-acc-soft text-acc hover:bg-acc/20 active:opacity-85',
                destructive: 'bg-[#c63545] text-white hover:brightness-110 active:opacity-85',
                destructiveSoft: 'bg-err-soft text-err hover:bg-err/20 active:opacity-85',
                ghost: 'text-tx-2 hover:bg-surface-3/60 hover:text-tx active:opacity-85',
            },
            size: {
                mini: 'h-6 rounded-[7px] px-2 text-[11.5px]',
                sm: 'h-[30px] rounded-lg px-2.5 text-[12px] [&_svg]:size-3.5',
                default: 'h-9 rounded-lg px-3.5 text-[13px]',
                lg: 'h-10 rounded-lg px-5 text-[13.5px]',
                icon: 'size-9 rounded-lg p-0',
                iconSm: 'size-[30px] rounded-lg p-0 [&_svg]:size-3.5',
            },
        },
        defaultVariants: {
            variant: 'default',
            size: 'default',
        },
    },
)

export interface ButtonProps
    extends React.ButtonHTMLAttributes<HTMLButtonElement>,
        VariantProps<typeof buttonVariants> {
    asChild?: boolean
}

const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
    ({ className, variant, size, asChild = false, ...props }, ref) => {
        const Comp = asChild ? Slot : 'button'
        return (
            <Comp
                className={cn(buttonVariants({ variant, size, className }))}
                ref={ref}
                {...props}
            />
        )
    },
)
Button.displayName = 'Button'

export { Button }
