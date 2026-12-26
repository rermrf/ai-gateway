import * as React from 'react'
import { ChevronDown, Eye, EyeOff, Search, X } from 'lucide-react'

import { cn } from '@/lib/utils'

type FieldSurface = 'card' | 'window'
interface FieldStyle {
    surface?: FieldSurface
    compact?: boolean
}

function fieldStyle({ surface = 'card', compact }: FieldStyle) {
    return cn(
        'w-full min-w-0 rounded-lg border px-3 text-[13px] text-tx placeholder:text-tx-3 transition-colors duration-fast disabled:cursor-not-allowed disabled:opacity-50',
        'focus-within:border-acc focus-within:ring-2 focus-within:ring-acc/15 focus:outline-none',
        compact ? 'h-[34px]' : 'h-[38px]',
        surface === 'window' ? 'border-line bg-surface' : 'border-transparent bg-surface-2 hover:border-line',
    )
}

type InputProps = React.ComponentPropsWithoutRef<'input'> & FieldStyle
const Input = React.forwardRef<HTMLInputElement, InputProps>(
    ({ className, surface, compact, ...props }, ref) => (
        <input ref={ref} className={cn(fieldStyle({ surface, compact }), className)} {...props} />
    ),
)
Input.displayName = 'Input'

function PasswordInput({ className, ...props }: Omit<InputProps, 'type'>) {
    const [visible, setVisible] = React.useState(false)
    return (
        <div className="relative min-w-0">
            <Input {...props} type={visible ? 'text' : 'password'} className={cn('pr-10', className)} />
            <button type="button" aria-label={visible ? '隐藏密码' : '显示密码'} aria-controls={props.id}
                disabled={props.disabled} onClick={() => setVisible(!visible)}
                className="absolute inset-y-0 right-0 flex w-10 items-center justify-center rounded-lg text-tx-3 hover:text-acc">
                {visible ? <EyeOff className="size-4" /> : <Eye className="size-4" />}
            </button>
        </div>
    )
}

const Textarea = React.forwardRef<HTMLTextAreaElement, React.ComponentPropsWithoutRef<'textarea'> & Pick<FieldStyle, 'surface'>>(
    ({ className, surface, ...props }, ref) => (
        <textarea ref={ref} className={cn(fieldStyle({ surface }), 'block h-auto resize-y py-2.5', className)} {...props} />
    ),
)
Textarea.displayName = 'Textarea'

// 原生选择器保留表单校验、键盘定位及系统移动端选择面板。
const Select = React.forwardRef<HTMLSelectElement, React.ComponentPropsWithoutRef<'select'> & FieldStyle>(
    ({ className, surface, compact, ...props }, ref) => (
        <div className="relative w-full min-w-0">
            <select ref={ref} className={cn(fieldStyle({ surface, compact }), 'cursor-pointer appearance-none truncate pr-8', className)} {...props} />
            <ChevronDown aria-hidden className="pointer-events-none absolute right-2.5 top-1/2 size-4 -translate-y-1/2 text-tx-2" />
        </div>
    ),
)
Select.displayName = 'Select'

type SearchInputProps = Omit<InputProps, 'type'> & {
    onClear?: () => void
    wrapperClassName?: string
}

function SearchInput({ className, wrapperClassName, surface, compact, value, onClear, onKeyDown, ...props }: SearchInputProps) {
    const input = React.useRef<HTMLInputElement>(null)
    const canClear = !!value && !!onClear && !props.disabled && !props.readOnly
    return (
        <div className={cn(fieldStyle({ surface, compact }), 'group flex items-center gap-2', wrapperClassName)}>
            <Search aria-hidden className="size-4 shrink-0 text-tx-3 group-focus-within:text-acc" />
            <input ref={input} type="text" inputMode="search" aria-label={props.placeholder} value={value}
                className={cn('min-w-0 flex-1 bg-transparent placeholder:text-tx-3 focus:outline-none disabled:opacity-50', className)}
                onKeyDown={event => {
                    onKeyDown?.(event)
                    if (event.key === 'Escape' && canClear && !event.nativeEvent.isComposing && !event.defaultPrevented) {
                        event.preventDefault()
                        onClear()
                    }
                }} {...props} />
            {canClear && (
                <button type="button" aria-label="清除搜索" className="-mr-1 flex size-6 shrink-0 items-center justify-center rounded-full text-tx-3 hover:bg-surface-3 hover:text-tx"
                    onClick={() => { onClear(); input.current?.focus() }}>
                    <X className="size-3.5" />
                </button>
            )}
        </div>
    )
}

export { Input, PasswordInput, Textarea, Select, SearchInput }
