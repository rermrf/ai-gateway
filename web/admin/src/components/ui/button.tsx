import * as React from 'react'
import { Slot } from '@radix-ui/react-slot'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const buttonVariants = cva(
    'inline-flex items-center justify-center gap-1.5 whitespace-nowrap font-medium transition-all duration-fast ease-flyme select-none focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc/40 disabled:pointer-events-none disabled:opacity-45 [&_svg]:pointer-events-none [&_svg]:size-4 [&_svg]:shrink-0',
    {
        variants: {
            variant: {
                default: 'bg-acc text-white hover:brightness-105 active:opacity-85',
                plain: 'bg-surface-2 text-tx hover:bg-surface-3 active:opacity-85',
                secondary: 'bg-surface-2 text-tx hover:bg-surface-3 active:opacity-85',
                outline: 'bg-surface-2 text-tx hover:bg-surface-3 active:opacity-85',
                surface: 'bg-surface text-tx shadow-item hover:bg-surface-2 active:opacity-85',
                light: 'bg-acc-soft text-acc hover:bg-acc/20 active:opacity-85',
                destructive: 'bg-err text-white hover:brightness-105 active:opacity-85',
                destructiveSoft: 'bg-err-soft text-err hover:bg-err/20 active:opacity-85',
                ghost: 'text-tx-2 hover:bg-surface-3/60 hover:text-tx active:opacity-85',
                link: 'text-acc underline-offset-4 hover:underline',
            },
            size: {
                mini: 'h-6 rounded-[7px] px-2 text-[11.5px]',
                sm: 'h-7 rounded-[9px] px-2.5 text-[12px] [&_svg]:size-3.5',
                default: 'h-[34px] rounded-[11px] px-3.5 text-[13px]',
                lg: 'h-10 rounded-[13px] px-5 text-[13.5px]',
                icon: 'h-[34px] w-[34px] rounded-[10px] p-0',
                iconSm: 'h-7 w-7 rounded-[8px] p-0 [&_svg]:size-3.5',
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
