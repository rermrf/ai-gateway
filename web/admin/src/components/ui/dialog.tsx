import { useEffect, useId } from 'react'
import type { ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { X } from 'lucide-react'

import { useModalFocus } from '@/lib/useModalFocus'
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
    const dialogRef = useModalFocus<HTMLDivElement>(open)
    const titleId = useId()
    const descriptionId = useId()
    useEffect(() => {
        if (!open) return
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key !== 'Escape' || event.isComposing || event.defaultPrevented || event.repeat) return
            const dialogs = document.querySelectorAll('[aria-modal="true"]')
            if (dialogs[dialogs.length - 1] !== dialogRef.current) return
            event.preventDefault()
            if (!closeDisabled) onClose()
        }
        window.addEventListener('keydown', onKeyDown)
        return () => window.removeEventListener('keydown', onKeyDown)
    }, [open, onClose, closeDisabled, dialogRef])

    if (!open) return null

    return createPortal(
        <div
            className="animate-flyme-fade fixed inset-0 z-50 flex items-center justify-center bg-scrim p-2 backdrop-blur-[4px] sm:p-4"
            role="presentation"
        >
            <div
                ref={dialogRef}
                tabIndex={-1}
                aria-labelledby={title !== undefined ? titleId : undefined}
                aria-describedby={description ? descriptionId : undefined}
                onInvalidCapture={event => {
                    // 表单校验失败时同时展开包裹字段的高级设置。
                    for (let node = event.target as HTMLElement | null; node && node !== dialogRef.current; node = node.parentElement) {
                        if (node instanceof HTMLDetailsElement) node.open = true
                    }
                }}
                role="dialog"
                aria-modal="true"
                className={cn(
                    'animate-flyme-modal flex max-h-[calc(100dvh-1rem)] w-full min-w-0 flex-col overflow-hidden rounded-[18px] bg-surface text-tx shadow-modal outline-none sm:max-h-[90dvh]',
                    sizeClasses[size],
                    className,
                )}
            >
                {title !== undefined && (
                    <div className="flex shrink-0 items-start justify-between gap-3 border-b border-line px-4 py-4 sm:px-6">
                        <div className="min-w-0">
                            <h2 id={titleId} className="break-words text-[19px] font-bold leading-snug tracking-tight text-tx">
                                {title}
                            </h2>
                            {description && (
                                <p id={descriptionId} className="mt-1 break-words text-[12.5px] leading-relaxed text-tx-2">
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

                <div className={cn('min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-4 [overflow-wrap:anywhere] sm:px-6', bodyClassName)}>
                    {children}
                </div>

                {footer && (
                    <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 border-t border-line px-4 py-3 sm:px-6 sm:py-4">
                        {footer}
                    </div>
                )}
            </div>
        </div>,
        document.body,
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
                    <Button type="button" variant="plain" data-initial-focus onClick={onClose} disabled={loading}>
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
