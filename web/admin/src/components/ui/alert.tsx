import * as React from 'react'
import { cva, type VariantProps } from 'class-variance-authority'
import { cn } from '@/lib/utils'

const alertVariants = cva(
    'flex w-full items-start gap-2.5 rounded-[12px] px-3.5 py-2.5 text-[13px] leading-relaxed [&>svg]:mt-0.5 [&>svg]:h-4 [&>svg]:w-4 [&>svg]:shrink-0',
    {
        variants: {
            variant: {
                default: 'bg-acc-soft text-tx [&>svg]:text-acc',
                info: 'bg-acc-soft text-tx [&>svg]:text-acc',
                success: 'bg-ok-soft text-tx [&>svg]:text-ok',
                warn: 'bg-warn-soft text-tx [&>svg]:text-warn',
                destructive: 'bg-err-soft text-tx [&>svg]:text-err',
            },
        },
        defaultVariants: {
            variant: 'default',
        },
    },
)

const Alert = React.forwardRef<
    HTMLDivElement,
    React.HTMLAttributes<HTMLDivElement> & VariantProps<typeof alertVariants>
>(({ className, variant, ...props }, ref) => (
    <div
        ref={ref}
        role="alert"
        className={cn(alertVariants({ variant }), className)}
        {...props}
    />
))
Alert.displayName = 'Alert'

const AlertTitle = React.forwardRef<
    HTMLParagraphElement,
    React.HTMLAttributes<HTMLParagraphElement>
>(({ className, ...props }, ref) => (
    <h5
        ref={ref}
        className={cn('mb-0.5 text-[13.5px] font-semibold leading-snug', className)}
        {...props}
    />
))
AlertTitle.displayName = 'AlertTitle'

const AlertDescription = React.forwardRef<
    HTMLDivElement,
    React.HTMLAttributes<HTMLDivElement>
>(({ className, ...props }, ref) => (
    <div
        ref={ref}
        className={cn('min-w-0 flex-1 text-[12.5px] leading-relaxed [&_p]:leading-relaxed', className)}
        {...props}
    />
))
AlertDescription.displayName = 'AlertDescription'

export { Alert, AlertTitle, AlertDescription }
