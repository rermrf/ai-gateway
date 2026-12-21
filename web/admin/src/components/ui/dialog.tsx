import { useEffect } from 'react'
import type { ReactNode } from 'react'
import { X } from 'lucide-react'
import { cn } from '@/lib/utils'
import { Button } from './button'

export interface DialogProps {
    open: boolean
    onClose: () => void
    title?: ReactNode
    description?: ReactNode
    headerExtra?: ReactNode
    children: ReactNode
    footer?: ReactNode
    size?: 'sm' | 'md' | 'lg' | 'xl'
    closeDisabled?: boolean
    className?: string
    bodyClassName?: string
}

const sizeClasses = {
    sm: 'max-w-[420px]',
    md: 'max-w-[540px]',
    lg: 'max-w-[660px]',
    xl: 'max-w-[780px]',
}

export function Dialog({
    open,
    onClose,
    title,
    description,
    headerExtra,
    children,
    footer,
    size = 'md',
    closeDisabled = false,
    className,
    bodyClassName,
}: DialogProps) {
    useEffect(() => {
        if (!open) return
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape' && !closeDisabled) {
                event.preventDefault()
                onClose()
            }
        }
        const prevOverflow = document.body.style.overflow
        document.body.style.overflow = 'hidden'
        window.addEventListener('keydown', onKeyDown)
        return () => {
            document.body.style.overflow = prevOverflow
            window.removeEventListener('keydown', onKeyDown)
        }
    }, [open, onClose, closeDisabled])

    if (!open) return null

    return (
        <div
            className="animate-flyme-fade fixed inset-0 z-50 flex items-center justify-center bg-scrim p-4 backdrop-blur-[4px]"
            role="presentation"
        >
            <div
                role="dialog"
                aria-modal="true"
                className={cn(
                    'animate-flyme-modal flex max-h-[90vh] w-full flex-col overflow-hidden rounded-[22px] bg-surface text-tx shadow-modal',
                    sizeClasses[size],
                    className,
                )}
            >
                {title !== undefined && (
                    <div className="flex shrink-0 items-start justify-between gap-3 px-6 pt-5 pb-3">
                        <div className="min-w-0">
                            <h2 className="text-[19px] font-bold leading-snug tracking-tight text-tx">
                                {title}
                            </h2>
                            {description && (
                                <p className="mt-1 text-[12.5px] leading-relaxed text-tx-2">
                                    {description}
                                </p>
                            )}
                        </div>
                        <div className="flex shrink-0 items-center gap-2">
                            {headerExtra}
                            <button
                                type="button"
                                aria-label="关闭"
                                disabled={closeDisabled}
                                onClick={onClose}
                                className="flex h-[30px] w-[30px] items-center justify-center rounded-[9px] bg-surface-2 text-tx-2 transition-colors duration-fast hover:bg-surface-3 hover:text-tx disabled:opacity-45"
                            >
                                <X className="h-4 w-4" />
                            </button>
                        </div>
                    </div>
                )}

                <div className={cn('min-h-0 flex-1 overflow-y-auto px-6 py-2', bodyClassName)}>
                    {children}
                </div>

                {footer && (
                    <div className="flex shrink-0 items-center justify-end gap-2 border-t border-line px-6 py-4">
                        {footer}
                    </div>
                )}
            </div>
        </div>
    )
}

export interface ConfirmDialogProps {
    open: boolean
    onClose: () => void
    onConfirm: () => void
    title: string
    description: ReactNode
    confirmLabel?: string
    cancelLabel?: string
    destructive?: boolean
    loading?: boolean
}

export function ConfirmDialog({
    open,
    onClose,
    onConfirm,
    title,
    description,
    confirmLabel = '确认',
    cancelLabel = '取消',
    destructive = false,
    loading = false,
}: ConfirmDialogProps) {
    return (
        <Dialog
            open={open}
            onClose={onClose}
            title={title}
            size="sm"
            closeDisabled={loading}
            footer={
                <>
                    <Button type="button" variant="plain" onClick={onClose} disabled={loading}>
                        {cancelLabel}
                    </Button>
                    <Button
                        type="button"
                        variant={destructive ? 'destructive' : 'default'}
                        onClick={onConfirm}
                        disabled={loading}
                    >
                        {loading ? '处理中…' : confirmLabel}
                    </Button>
                </>
            }
        >
            <div className="pb-2 text-[13px] leading-relaxed text-tx-2">{description}</div>
        </Dialog>
    )
}
