import * as React from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, Search, X } from 'lucide-react'
import { cn } from '@/lib/utils'

export type FieldSurface = 'card' | 'window'

const surfaceFill: Record<FieldSurface, string> = {
    card: 'bg-surface-2',
    window: 'bg-surface shadow-item',
}

export interface InputProps extends React.ComponentProps<'input'> {
    surface?: FieldSurface
    compact?: boolean
}

const Input = React.forwardRef<HTMLInputElement, InputProps>(
    ({ className, type, surface = 'card', compact = false, ...props }, ref) => {
        return (
            <input
                type={type}
                className={cn(
                    'flex w-full rounded-[11px] border border-transparent px-3 text-[13px] text-tx placeholder:text-tx-3 transition-colors duration-fast ease-flyme focus-visible:border-acc focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50 file:border-0 file:bg-transparent file:text-sm file:font-medium file:text-tx',
                    compact ? 'h-[34px]' : 'h-[38px]',
                    surfaceFill[surface],
                    className,
                )}
                ref={ref}
                {...props}
            />
        )
    },
)
Input.displayName = 'Input'

export interface TextareaProps extends React.ComponentProps<'textarea'> {
    surface?: FieldSurface
}

const Textarea = React.forwardRef<HTMLTextAreaElement, TextareaProps>(
    ({ className, surface = 'card', ...props }, ref) => {
        return (
            <textarea
                className={cn(
                    'flex w-full rounded-[11px] border border-transparent px-3 py-2.5 text-[13px] leading-relaxed text-tx placeholder:text-tx-3 transition-colors duration-fast ease-flyme focus-visible:border-acc focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50',
                    surfaceFill[surface],
                    className,
                )}
                ref={ref}
                {...props}
            />
        )
    },
)
Textarea.displayName = 'Textarea'

export interface SelectProps extends React.ComponentProps<'select'> {
    surface?: FieldSurface
    compact?: boolean
}

interface ParsedOption {
    value: string
    label: string
    disabled?: boolean
}

function parseOptions(children: React.ReactNode): ParsedOption[] {
    const list: ParsedOption[] = []
    React.Children.forEach(children, (child) => {
        if (!React.isValidElement(child)) return
        if (child.type === React.Fragment) {
            const fragProps = child.props as { children?: React.ReactNode }
            list.push(...parseOptions(fragProps.children))
            return
        }
        if (child.type === 'option') {
            const props = child.props as React.OptionHTMLAttributes<HTMLOptionElement>
            const label =
                typeof props.children === 'string' || typeof props.children === 'number'
                    ? String(props.children)
                    : React.Children.toArray(props.children).join('')
            const val = props.value !== undefined ? String(props.value) : label
            list.push({ value: val, label, disabled: props.disabled })
        }
    })
    return list
}

const Select = React.forwardRef<HTMLButtonElement, SelectProps>(
    (
        {
            className,
            surface = 'card',
            compact = false,
            children,
            value,
            defaultValue,
            onChange,
            disabled,
            id,
            name,
            'aria-label': ariaLabel,
        },
        ref,
    ) => {
        const options = React.useMemo(() => parseOptions(children), [children])
        const [internalValue, setInternalValue] = React.useState(
            defaultValue !== undefined ? String(defaultValue) : options[0]?.value ?? '',
        )
        const currentValue = value !== undefined ? String(value) : internalValue
        const selectedOption = options.find((opt) => opt.value === currentValue)

        const menuId = React.useId()
        const [open, setOpen] = React.useState(false)
        const [menuStyle, setMenuStyle] = React.useState<React.CSSProperties>({})
        const triggerRef = React.useRef<HTMLButtonElement>(null)
        const menuRef = React.useRef<HTMLDivElement>(null)

        React.useImperativeHandle(ref, () => triggerRef.current as HTMLButtonElement)

        const updatePosition = React.useCallback(() => {
            const el = triggerRef.current
            if (!el) return
            const rect = el.getBoundingClientRect()
            const viewportHeight = window.innerHeight
            const spaceBelow = viewportHeight - rect.bottom - 12
            const spaceAbove = rect.top - 12
            const estimatedHeight = Math.min(options.length * 34 + 12, 260)
            const openUpward = spaceBelow < estimatedHeight && spaceAbove > spaceBelow

            const width = Math.min(Math.max(rect.width, 120), window.innerWidth - 16)
            setMenuStyle({
                position: 'fixed',
                left: Math.max(8, Math.min(rect.left, window.innerWidth - width - 8)),
                width,
                ...(openUpward
                    ? { bottom: viewportHeight - rect.top + 6, maxHeight: Math.min(spaceAbove, 260) }
                    : { top: rect.bottom + 6, maxHeight: Math.min(spaceBelow, 260) }),
                zIndex: 70,
            })
        }, [options.length])

        React.useEffect(() => {
            if (!open) return
            updatePosition()
            const selected = menuRef.current?.querySelector<HTMLButtonElement>('button[aria-selected="true"]:enabled')
            const first = menuRef.current?.querySelector<HTMLButtonElement>('button:enabled')
            const focus = selected ?? first
            focus?.focus({ preventScroll: true })
            if (focus && menuRef.current) menuRef.current.scrollTop = Math.max(0, focus.offsetTop - 100)
            const onPointerDown = (event: MouseEvent) => {
                const target = event.target as Node
                if (
                    triggerRef.current?.contains(target) ||
                    menuRef.current?.contains(target)
                ) {
                    return
                }
                setOpen(false)
            }
            const onKeyDown = (event: KeyboardEvent) => {
                if (event.key === 'Escape' || event.key === 'Tab') {
                    if (event.key === 'Escape') {
                        event.preventDefault()
                        event.stopPropagation()
                    }
                    setOpen(false)
                    triggerRef.current?.focus()
                    return
                }
                const keys = ['ArrowDown', 'ArrowUp', 'Home', 'End']
                if (!keys.includes(event.key)) return
                event.preventDefault()
                const enabled = Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>('button:enabled') ?? [])
                const index = enabled.findIndex(option => option === document.activeElement)
                const next = event.key === 'Home' ? 0 : event.key === 'End' ? enabled.length - 1
                    : index + (event.key === 'ArrowDown' ? 1 : -1)
                enabled[(next + enabled.length) % enabled.length]?.focus()
            }
            window.addEventListener('mousedown', onPointerDown)
            window.addEventListener('keydown', onKeyDown, true)
            window.addEventListener('resize', updatePosition)
            window.addEventListener('scroll', updatePosition, true)
            return () => {
                window.removeEventListener('mousedown', onPointerDown)
                window.removeEventListener('keydown', onKeyDown, true)
                window.removeEventListener('resize', updatePosition)
                window.removeEventListener('scroll', updatePosition, true)
            }
        }, [open, updatePosition])

        const pick = (nextValue: string) => {
            if (value === undefined) {
                setInternalValue(nextValue)
            }
            if (onChange) {
                const syntheticEvent = {
                    target: { value: nextValue, name: name ?? '' },
                    currentTarget: { value: nextValue, name: name ?? '' },
                } as React.ChangeEvent<HTMLSelectElement>
                onChange(syntheticEvent)
            }
            setOpen(false)
            triggerRef.current?.focus()
        }

        return (
            <div className="relative w-full">
                {name && <input type="hidden" name={name} value={currentValue} />}
                <button
                    ref={triggerRef}
                    id={id}
                    type="button"
                    role="combobox"
                    aria-expanded={open}
                    aria-controls={open ? menuId : undefined}
                    onKeyDown={event => {
                        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                            event.preventDefault()
                            setOpen(true)
                        }
                    }}
                    aria-haspopup="listbox"
                    aria-label={ariaLabel}
                    disabled={disabled}
                    onClick={() => !disabled && setOpen((prev) => !prev)}
                    className={cn(
                        'flex w-full cursor-pointer items-center justify-between gap-2 rounded-[11px] border px-3 text-left text-[13px] transition-colors duration-fast ease-flyme focus-visible:border-acc focus-visible:outline-none disabled:cursor-not-allowed disabled:opacity-50',
                        compact ? 'h-[34px]' : 'h-[38px]',
                        open ? 'border-acc bg-surface-3' : cn('border-transparent', surfaceFill[surface]),
                        selectedOption ? 'text-tx' : 'text-tx-3',
                        className,
                    )}
                >
                    <span className="min-w-0 flex-1 truncate">
                        {selectedOption?.label ?? '请选择'}
                    </span>
                    <ChevronDown
                        className={cn(
                            'h-4 w-4 shrink-0 transition-transform duration-fast',
                            open ? 'rotate-180 text-acc' : 'text-tx-2',
                        )}
                    />
                </button>

                {open &&
                    createPortal(
                        <div
                            ref={menuRef}
                            id={menuId}
                            role="listbox"
                            style={menuStyle}
                            className="animate-flyme-modal overflow-y-auto rounded-[14px] border border-line bg-surface p-1 shadow-modal"
                        >
                            {options.map((opt) => {
                                const selected = opt.value === currentValue
                                return (
                                    <button
                                        key={`${opt.value}-${opt.label}`}
                                        type="button"
                                        role="option"
                                        tabIndex={-1}
                                        aria-selected={selected}
                                        disabled={opt.disabled}
                                        onClick={() => !opt.disabled && pick(opt.value)}
                                        className={cn(
                                            'flex w-full items-center justify-between gap-2 rounded-[9px] px-2.5 py-2 text-left text-[13px] transition-colors duration-fast focus-visible:outline-acc disabled:cursor-not-allowed disabled:opacity-45',
                                            selected
                                                ? 'bg-acc-soft font-semibold text-acc'
                                                : 'text-tx hover:bg-surface-2',
                                        )}
                                    >
                                        <span className="min-w-0 flex-1 truncate">{opt.label}</span>
                                        {selected && <Check className="h-3.5 w-3.5 shrink-0 text-acc" />}
                                    </button>
                                )
                            })}
                        </div>,
                        document.body,
                    )}
            </div>
        )
    },
)
Select.displayName = 'Select'

export interface SearchInputProps extends Omit<React.ComponentProps<'input'>, 'type'> {
    surface?: FieldSurface
    compact?: boolean
    shortcut?: React.ReactNode
    onClear?: () => void
    wrapperClassName?: string
}

const SearchInput = React.forwardRef<HTMLInputElement, SearchInputProps>(
    (
        {
            className,
            wrapperClassName,
            surface = 'card',
            compact = false,
            shortcut,
            value,
            onClear,
            ...props
        },
        ref,
    ) => {
        const hasValue = typeof value === 'string' && value.length > 0
        return (
            <div
                className={cn(
                    'group relative flex w-full items-center gap-2 rounded-[12px] border border-transparent px-3 transition-colors duration-fast ease-flyme focus-within:border-acc',
                    compact ? 'h-[34px] rounded-[11px]' : 'h-[38px]',
                    surfaceFill[surface],
                    wrapperClassName,
                )}
            >
                <Search className="h-4 w-4 shrink-0 text-tx-3 transition-colors duration-fast group-focus-within:text-acc" />
                <input
                    ref={ref}
                    type="text"
                    aria-label={props.placeholder}
                    value={value}
                    className={cn(
                        'min-w-0 flex-1 bg-transparent text-[13px] text-tx placeholder:text-tx-3 focus:outline-none disabled:cursor-not-allowed disabled:opacity-50',
                        className,
                    )}
                    {...props}
                />
                {hasValue && onClear && (
                    <button
                        type="button"
                        aria-label="清除搜索"
                        onClick={onClear}
                        className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-tx-3 transition-colors hover:bg-surface-3 hover:text-tx"
                    >
                        <X className="h-3 w-3" />
                    </button>
                )}
                {shortcut && !hasValue && <div className="shrink-0">{shortcut}</div>}
            </div>
        )
    },
)
SearchInput.displayName = 'SearchInput'

export { Input, Textarea, Select, SearchInput }
