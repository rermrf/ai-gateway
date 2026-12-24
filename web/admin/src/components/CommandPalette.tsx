import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { LogOut, Monitor, Moon, Search, Sun } from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

import type { NavItem } from '@/lib/navigation'
import { useTheme } from '@/contexts/theme'
import { useAuth } from '@/contexts/AuthContext'
import { Kbd } from '@/components/ui/kbd'
import { useModalFocus } from '@/lib/useModalFocus'
import { cn } from '@/lib/utils'

export interface PaletteNavItem extends NavItem {
    group: string
}

interface PaletteEntry {
    id: string
    group: string
    label: string
    hint?: string
    badge?: string
    icon: LucideIcon
    run: () => void
}

export function CommandPalette({
    open,
    onClose,
    navItems,
    currentPath,
}: {
    open: boolean
    onClose: () => void
    navItems: PaletteNavItem[]
    currentPath: string
}) {
    const dialogRef = useModalFocus<HTMLDivElement>(open)
    const navigate = useNavigate()
    const { mode, setMode } = useTheme()
    const { logout } = useAuth()
    const [query, setQuery] = useState('')
    const [selectedIndex, setSelectedIndex] = useState(0)
    const inputRef = useRef<HTMLInputElement>(null)

    const activeRef = useRef<HTMLButtonElement>(null)
    const entries = useMemo<PaletteEntry[]>(() => {
        const q = query.trim().toLowerCase().replace(/\s+/g, '')
        const matches = (text: string) => text.toLowerCase().replace(/\s+/g, '').includes(q)
        const navEntries: PaletteEntry[] = navItems
            .filter(item => matches([item.label, item.group, item.path, item.keywords].join(' ')))
            .sort((a, b) => Number(matches(b.label)) - Number(matches(a.label)))
            .map((item) => ({
                id: `nav:${item.path}`,
                group: '页面导航',
                label: item.label,
                hint: item.group,
                badge: item.path === currentPath ? '当前页' : undefined,
                icon: item.icon,
                run: () => {
                    navigate(item.path)
                    onClose()
                },
            }))

        const actionDefs: PaletteEntry[] = [
            {
                id: 'theme:light',
                group: '外观与操作',
                label: '切换为浅色外观',
                hint: 'Flyme 12 浅色',
                badge: mode === 'light' ? '已启用' : undefined,
                icon: Sun,
                run: () => {
                    setMode('light')
                    onClose()
                },
            },
            {
                id: 'theme:dark',
                group: '外观与操作',
                label: '切换为深色外观',
                hint: 'Flyme 12 深色',
                badge: mode === 'dark' ? '已启用' : undefined,
                icon: Moon,
                run: () => {
                    setMode('dark')
                    onClose()
                },
            },
            {
                id: 'theme:system',
                group: '外观与操作',
                label: '外观跟随系统',
                hint: '自动适应系统深浅模式',
                badge: mode === 'system' ? '已启用' : undefined,
                icon: Monitor,
                run: () => {
                    setMode('system')
                    onClose()
                },
            },
            {
                id: 'action:logout',
                group: '外观与操作',
                label: '退出登录',
                hint: '返回登录界面',
                icon: LogOut,
                run: () => {
                    onClose()
                    logout()
                },
            },
        ]

        const filteredActions = actionDefs.filter((act) => {
            return matches([act.label, act.hint, act.id, act.id.startsWith('theme:') ? '主题' : ''].join(' '))
        })

        return [...navEntries, ...filteredActions]
    }, [query, navItems, currentPath, mode, navigate, onClose, setMode, logout])

    const activeIndex = entries.length === 0 ? 0 : Math.min(selectedIndex, entries.length - 1)

    useEffect(() => {
        activeRef.current?.scrollIntoView({ block: 'nearest' })
    }, [activeIndex, query])

    useEffect(() => {
        if (!open) return
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.isComposing || event.keyCode === 229) return
            if (event.key === 'Escape') {
                event.preventDefault()
                onClose()
            } else if (event.key === 'ArrowDown') {
                event.preventDefault()
                setSelectedIndex((prev) => (entries.length ? (prev + 1) % entries.length : 0))
            } else if (event.key === 'ArrowUp') {
                event.preventDefault()
                setSelectedIndex((prev) =>
                    entries.length ? (prev - 1 + entries.length) % entries.length : 0,
                )
            } else if (event.key === 'Enter' && event.target === inputRef.current && entries[activeIndex]) {
                event.preventDefault()
                entries[activeIndex].run()
            }
        }
        window.addEventListener('keydown', onKeyDown)
        return () => window.removeEventListener('keydown', onKeyDown)
    }, [open, onClose, entries, activeIndex])

    if (!open) return null

    const groups = Array.from(new Set(entries.map((entry) => entry.group)))
    let flatIndex = -1

    return (
        <div
            className="animate-flyme-fade fixed inset-0 z-50 flex items-start justify-center bg-scrim px-4 pt-[12vh] backdrop-blur-[4px]"
            onClick={onClose}
            role="presentation"
        >
            <div
                ref={dialogRef}
                role="dialog"
                aria-modal="true"
                aria-label="快捷命令面板"
                onClick={(event) => event.stopPropagation()}
                className="animate-flyme-modal flex max-h-[70vh] w-full max-w-[540px] flex-col overflow-hidden rounded-[22px] bg-surface text-tx shadow-modal"
            >
                <div className="flex items-center gap-2.5 border-b border-line px-4 py-3.5">
                    <Search className="h-4 w-4 shrink-0 text-tx-3" />
                    <input
                        ref={inputRef}
                        data-initial-focus
                        type="text"
                        aria-label="搜索页面和操作"
                        role="combobox"
                        aria-expanded="true"
                        aria-controls="palette-options"
                        aria-activedescendant={entries.length ? 'command-' + activeIndex : undefined}
                        value={query}
                        onChange={(event) => {
                            setQuery(event.target.value)
                            setSelectedIndex(0)
                        }}
                        placeholder="搜索页面、功能或切换外观…"
                        className="min-w-0 flex-1 bg-transparent text-[14px] text-tx placeholder:text-tx-3 focus:outline-none"
                    />
                    <Kbd>esc</Kbd>
                </div>

                <div role="listbox" id="palette-options" aria-label="搜索结果" className="min-h-0 flex-1 overflow-y-auto p-2">
                    {entries.length === 0 ? (
                        <div className="py-10 text-center text-[13px] text-tx-3">
                            没有匹配的功能或页面
                        </div>
                    ) : (
                        groups.map((group) => (
                            <div key={group} className="mb-2 last:mb-0">
                                <div className="px-3 py-1.5 text-[11.5px] font-semibold text-tx-3">
                                    {group}
                                </div>
                                <div className="space-y-0.5">
                                    {entries
                                        .filter((entry) => entry.group === group)
                                        .map((entry) => {
                                            flatIndex += 1
                                            const idx = flatIndex
                                            const selected = idx === activeIndex
                                            const Icon = entry.icon
                                            return (
                                                <button
                                                    key={entry.id}
                                                    type="button"
                                                    role="option"
                                                    id={'command-' + idx}
                                                    ref={selected ? activeRef : undefined}
                                                    aria-selected={selected}
                                                    tabIndex={-1}
                                                    onMouseMove={() => setSelectedIndex(idx)}
                                                    onClick={entry.run}
                                                    className={cn(
                                                        'flex w-full items-center gap-3 rounded-[11px] px-3 py-2.5 text-left transition-colors duration-fast',
                                                        selected
                                                            ? 'bg-acc-soft text-acc'
                                                            : 'text-tx hover:bg-surface-2',
                                                    )}
                                                >
                                                    <Icon
                                                        className={cn(
                                                            'h-4 w-4 shrink-0',
                                                            selected ? 'text-acc' : 'text-tx-2',
                                                        )}
                                                    />
                                                    <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium">
                                                        {entry.label}
                                                    </span>
                                                    {entry.hint && (
                                                        <span
                                                            className={cn(
                                                                'hidden text-[12px] sm:inline',
                                                                selected ? 'text-acc/80' : 'text-tx-3',
                                                            )}
                                                        >
                                                            {entry.hint}
                                                        </span>
                                                    )}
                                                    {entry.badge && (
                                                        <span className="rounded-[6px] bg-surface-2 px-2 py-0.5 text-[11px] font-medium text-tx-2">
                                                            {entry.badge}
                                                        </span>
                                                    )}
                                                </button>
                                            )
                                        })}
                                </div>
                            </div>
                        ))
                    )}
                </div>

                <div className="flex items-center gap-4 border-t border-line bg-surface-2/50 px-4 py-2.5 text-[11.5px] text-tx-3">
                    <span>↑↓ 选择</span>
                    <span>↵ 执行</span>
                    <span>esc 关闭</span>
                </div>
            </div>
        </div>
    )
}
