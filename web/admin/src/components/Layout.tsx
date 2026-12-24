import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import {
    ChevronDown,
    ChevronRight,
    LogOut,
    Menu,
    Moon,
    PanelLeftClose,
    PanelLeftOpen,
    Search,
    Settings,
    Sun,
    X,
    Zap,
} from 'lucide-react'

import { navigationGroups, shortcuts } from '@/lib/navigation'
import { useModalFocus } from '@/lib/useModalFocus'
import { cn } from '@/lib/utils'
import { useAuth } from '@/contexts/AuthContext'
import { useTheme } from '@/contexts/theme'
import { Kbd } from '@/components/ui/kbd'
import { Monogram } from '@/components/ui/empty-state'
import { CommandPalette, type PaletteNavItem } from '@/components/CommandPalette'

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K'
const RAIL_STORAGE_KEY = 'ai-gateway-sidebar-rail'

function readRailState() {
    try {
        return localStorage.getItem(RAIL_STORAGE_KEY) === '1'
    } catch {
        return false
    }
}

export function Layout({ children }: { children: React.ReactNode }) {
    const location = useLocation()
    const { user, logout } = useAuth()
    const { resolved, toggle } = useTheme()

    const [rail, setRail] = useState(readRailState)
    const [mobileOpen, setMobileOpen] = useState(false)
    const [paletteOpen, setPaletteOpen] = useState(false)
    const [collapsedAt, setCollapsedAt] = useState<Record<string, string | undefined>>({})

    const isAdmin = user?.role === 'admin'
    const visibleGroups = useMemo(() => navigationGroups(isAdmin), [isAdmin])
    const paletteItems = useMemo<PaletteNavItem[]>(() => [
        ...visibleGroups.flatMap(group => group.items.map(item => ({ ...item, group: group.title }))),
        ...shortcuts(isAdmin),
    ], [visibleGroups, isAdmin])
    const drawerRef = useModalFocus<HTMLElement>(mobileOpen)
    const currentPath = location.pathname === '/settings' && new URLSearchParams(location.search).get('tab') === 'models'
        ? '/settings?tab=models' : location.pathname
    const currentLabel = paletteItems.find(item => item.path === currentPath)?.label ?? 'AI Gateway'
    const mainRef = useRef<HTMLElement>(null)
    const sidebarRef = useRef<HTMLElement>(null)

    useEffect(() => {
        document.title = currentLabel + ' · AI Gateway'
        mainRef.current?.scrollTo(0, 0)
        sidebarRef.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest' })
        return () => { document.title = 'AI Gateway' }
    }, [currentLabel])

    const toggleRail = () => {
        setRail((prev) => {
            const next = !prev
            try {
                localStorage.setItem(RAIL_STORAGE_KEY, next ? '1' : '0')
            } catch {
                // ignore storage errors
            }
            return next
        })
    }

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.key === 'Escape') setMobileOpen(false)
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
                event.preventDefault()
                if (document.querySelector('body > div > [role="dialog"]')) return
                setMobileOpen(false)
                setPaletteOpen((prev) => !prev)
            }
        }
        window.addEventListener('keydown', onKeyDown)
        return () => window.removeEventListener('keydown', onKeyDown)
    }, [])

    const renderSidebarBody = (isCompact: boolean, onNavigate?: () => void) => {
        const settingsActive = currentPath === '/settings'
        return (
            <div className="flex h-full flex-col px-3 py-3">
                {/* Brand Header */}
                <div
                    className={cn(
                        'flex shrink-0 items-center pb-3',
                        isCompact ? 'flex-col gap-2' : 'justify-between px-1.5 pt-1',
                    )}
                >
                    <Link
                        to="/"
                        onClick={onNavigate}
                        aria-label="AI Gateway 首页"
                        className="flex min-w-0 items-center gap-2.5 rounded-md"
                    >
                        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px] bg-acc text-white shadow-item">
                            <Zap className="h-4 w-4 fill-current" />
                        </span>
                        {!isCompact && (
                            <div className="min-w-0">
                                <div className="truncate text-[16px] font-bold leading-tight tracking-tight text-tx">
                                    AI Gateway
                                </div>
                                <div className="truncate text-[11.5px] leading-tight text-tx-2">
                                    {user?.role === 'admin' ? '管理员控制台' : '开发者控制台'}
                                </div>
                            </div>
                        )}
                    </Link>

                    {!onNavigate && (
                        <button
                            type="button"
                            onClick={toggleRail}
                            title={isCompact ? '展开侧边栏' : '折叠为窄栏'}
                            aria-label={isCompact ? '展开侧边栏' : '折叠为窄栏'}
                            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] text-tx-2 transition-colors duration-fast hover:bg-surface-3/70 hover:text-tx"
                        >
                            {isCompact ? (
                                <PanelLeftOpen className="h-4 w-4" />
                            ) : (
                                <PanelLeftClose className="h-4 w-4" />
                            )}
                        </button>
                    )}

                    {onNavigate && (
                        <button
                            type="button"
                            onClick={onNavigate}
                            aria-label="关闭菜单"
                            data-initial-focus
                            className="flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] bg-surface-2 text-tx-2 hover:bg-surface-3 hover:text-tx"
                        >
                            <X className="h-4 w-4" />
                        </button>
                    )}
                </div>

                {/* Quick Command Search Trigger */}
                {isCompact ? (
                    <button
                        type="button"
                        onClick={() => setPaletteOpen(true)}
                        title={`快捷跳转 (${shortcut})`}
                        aria-label="快捷跳转"
                        className="mx-auto mb-3 flex h-10 w-10 shrink-0 items-center justify-center rounded-[12px] bg-surface text-tx-2 shadow-item transition-colors hover:text-acc"
                    >
                        <Search className="h-4 w-4" />
                    </button>
                ) : (
                    <button
                        type="button"
                        onClick={() => {
                            onNavigate?.()
                            setPaletteOpen(true)
                        }}
                        className="mb-3 flex h-[38px] w-full shrink-0 items-center gap-2 rounded-[12px] bg-surface px-3 text-left text-[13px] text-tx-3 shadow-item transition-colors duration-fast hover:text-tx-2 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc/40"
                    >
                        <Search className="h-4 w-4 shrink-0" />
                        <span className="min-w-0 flex-1 truncate">搜索页面或操作…</span>
                        <Kbd>{shortcut}</Kbd>
                    </button>
                )}

                {/* Grouped Navigation */}
                <nav aria-label="主导航" className={cn('sidebar-nav min-h-0 flex-1 overflow-y-auto px-0.5 pb-2', isCompact ? 'space-y-1' : 'space-y-2')}>
                    {visibleGroups.map((group, groupIndex) => {
                        // 快捷跳转时展开目标分组，仍允许在当前页面手动收起。
                        const activeGroup = group.items.some(item => item.path === currentPath)
                        const isCollapsed = !!collapsedAt[group.title] && (!activeGroup || collapsedAt[group.title] === currentPath)
                        return (
                            <div key={group.title} className="space-y-0.5">
                                {isCompact && groupIndex > 0 && (
                                    <div className="mx-auto my-2 h-px w-5 bg-line" />
                                )}
                                {!isCompact && (
                                    <button
                                        type="button"
                                        aria-expanded={!isCollapsed}
                                        onClick={() => setCollapsedAt(prev => ({
                                            ...prev, [group.title]: isCollapsed ? undefined : currentPath,
                                        }))}
                                        className="flex h-6 w-full items-center gap-1.5 px-3 text-[11.5px] font-semibold text-tx-3 transition-colors hover:text-tx"
                                    >
                                        <span className="flex-1 truncate text-left">{group.title}</span>
                                        {isCollapsed ? <ChevronRight className="size-3" /> : <ChevronDown className="size-3" />}
                                    </button>
                                )}

                                {(!isCollapsed || isCompact) && (
                                    <div className="space-y-0.5">
                                        {group.items.map((item) => {
                                            const Icon = item.icon
                                            const active = currentPath === item.path
                                            return (
                                                <Link
                                                    key={item.path}
                                                    to={item.path}
                                                    onClick={onNavigate}
                                                    title={isCompact ? item.label : undefined}
                                                    aria-label={item.label}
                                                    aria-current={active ? 'page' : undefined}
                                                    className={cn(
                                                        'sidebar-link group flex items-center rounded-[11px] transition-all duration-fast ease-flyme',
                                                        isCompact
                                                            ? 'mx-auto h-9 w-9 justify-center'
                                                            : 'h-9 gap-2.5 px-2',
                                                        active
                                                            ? 'bg-surface font-semibold text-acc shadow-item'
                                                            : 'font-medium text-tx-2 hover:bg-surface/55 hover:text-tx',
                                                    )}
                                                >
                                                    <span
                                                        className={cn(
                                                            'flex h-7 w-7 shrink-0 items-center justify-center rounded-[8px] transition-colors',
                                                            active
                                                                ? 'bg-acc-soft text-acc'
                                                                : 'text-tx-2 group-hover:text-tx',
                                                        )}
                                                    >
                                                        <Icon className="h-4 w-4" />
                                                    </span>
                                                    {!isCompact && (
                                                        <span className="truncate text-[13.5px]">
                                                            {item.label}
                                                        </span>
                                                    )}
                                                </Link>
                                            )
                                        })}
                                    </div>
                                )}
                            </div>
                        )
                    })}
                </nav>

                {/* Bottom Floating Status Island (ShellMate Footer) */}
                {isCompact ? (
                    <div className="mt-2 flex shrink-0 flex-col items-center gap-1.5 rounded-[14px] bg-surface p-1.5 shadow-card">
                        <div
                            title={`${user?.username ?? ''} (${user?.role === 'admin' ? '管理员' : '成员'})`}
                            className="pb-1 border-b border-line"
                        >
                            <Monogram
                                text={user?.username ?? 'U'}
                                tone={user?.role === 'admin' ? 'accent' : 'ok'}
                                dot="ok"
                                size="sm"
                            />
                        </div>
                        <button
                            type="button"
                            onClick={toggle}
                            title={resolved === 'dark' ? '切换浅色外观' : '切换深色外观'}
                            aria-label="切换外观主题"
                            className="flex h-8 w-8 items-center justify-center rounded-[9px] text-tx-2 transition-colors hover:bg-surface-2 hover:text-tx"
                        >
                            {resolved === 'dark' ? (
                                <Sun className="h-4 w-4" />
                            ) : (
                                <Moon className="h-4 w-4" />
                            )}
                        </button>
                        <Link
                            to="/settings"
                            title="系统设置"
                            aria-label="系统设置"
                            className={cn(
                                'flex h-8 w-8 items-center justify-center rounded-[9px] transition-colors',
                                settingsActive
                                    ? 'bg-acc-soft text-acc'
                                    : 'text-tx-2 hover:bg-surface-2 hover:text-tx',
                            )}
                        >
                            <Settings className="h-4 w-4" />
                        </Link>
                        <button
                            type="button"
                            onClick={logout}
                            title="退出登录"
                            aria-label="退出登录"
                            className="flex h-8 w-8 items-center justify-center rounded-[9px] text-tx-2 transition-colors hover:bg-err-soft hover:text-err"
                        >
                            <LogOut className="h-4 w-4" />
                        </button>
                    </div>
                ) : (
                    <div className="mt-2 flex shrink-0 items-center gap-2.5 rounded-[14px] bg-surface p-2.5 shadow-card">
                        <Monogram
                            text={user?.username ?? 'U'}
                            tone={user?.role === 'admin' ? 'accent' : 'ok'}
                            dot="ok"
                            size="md"
                        />
                        <div className="min-w-0 flex-1">
                            <p className="truncate text-[13px] font-semibold leading-tight text-tx">
                                {user?.username}
                            </p>
                            <p className="mt-0.5 truncate text-[11.5px] leading-tight text-tx-2">
                                {user?.role === 'admin' ? '管理员' : '成员'}
                            </p>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                            <button
                                type="button"
                                onClick={toggle}
                                title={resolved === 'dark' ? '切换浅色外观' : '切换深色外观'}
                                aria-label="切换外观主题"
                                className="flex h-7 w-7 items-center justify-center rounded-[8px] bg-surface-2 text-tx-2 transition-colors hover:bg-surface-3 hover:text-tx"
                            >
                                {resolved === 'dark' ? (
                                    <Sun className="h-3.5 w-3.5" />
                                ) : (
                                    <Moon className="h-3.5 w-3.5" />
                                )}
                            </button>
                            <Link
                                to="/settings"
                                onClick={onNavigate}
                                title="系统设置"
                                aria-label="系统设置"
                                className={cn(
                                    'flex h-7 w-7 items-center justify-center rounded-[8px] transition-colors',
                                    settingsActive
                                        ? 'bg-acc-soft text-acc'
                                        : 'bg-surface-2 text-tx-2 hover:bg-surface-3 hover:text-tx',
                                )}
                            >
                                <Settings className="h-3.5 w-3.5" />
                            </Link>
                            <button
                                type="button"
                                onClick={logout}
                                title="退出登录"
                                aria-label="退出登录"
                                className="flex h-7 w-7 items-center justify-center rounded-[8px] bg-surface-2 text-tx-2 transition-colors hover:bg-err-soft hover:text-err"
                            >
                                <LogOut className="h-3.5 w-3.5" />
                            </button>
                        </div>
                    </div>
                )}
            </div>
        )
    }

    return (
        <div className="flex h-dvh overflow-hidden bg-win text-tx">
            {/* Desktop Sidebar */}
            <aside
                ref={sidebarRef}
                className={cn(
                    'hidden shrink-0 border-r border-line transition-[width] duration-chrome ease-flyme lg:block',
                    rail ? 'w-[68px]' : 'w-[236px] xl:w-[248px]',
                )}
            >
                {renderSidebarBody(rail)}
            </aside>

            {/* Mobile Drawer */}
            {mobileOpen && (
                <div
                    className="animate-flyme-fade fixed inset-0 z-40 flex bg-scrim backdrop-blur-[4px] lg:hidden"
                    onClick={() => setMobileOpen(false)}
                >
                    <aside
                        ref={drawerRef}
                        role="dialog"
                        aria-modal="true"
                        aria-label="导航菜单"
                        tabIndex={-1}
                        className="h-full w-[280px] max-w-full bg-win shadow-modal outline-none"
                        onClick={(event) => event.stopPropagation()}
                    >
                        {renderSidebarBody(false, () => setMobileOpen(false))}
                    </aside>
                </div>
            )}

            {/* Main Workspace */}
            <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
                {/* Mobile Top Bar */}
                <header className="flex h-14 shrink-0 items-center justify-between gap-3 px-4 lg:hidden">
                    <div className="flex min-w-0 items-center gap-2.5">
                        <button
                            type="button"
                            onClick={() => setMobileOpen(true)}
                            aria-label="打开菜单"
                            className="flex h-9 w-9 items-center justify-center rounded-[11px] bg-surface text-tx shadow-item"
                        >
                            <Menu className="h-4 w-4" />
                        </button>
                        <span className="truncate text-[15px] font-semibold text-tx">
                            AI Gateway
                        </span>
                    </div>
                    <div className="flex items-center gap-2">
                        <button
                            type="button"
                            onClick={() => setPaletteOpen(true)}
                            aria-label="快捷搜索"
                            className="flex h-9 w-9 items-center justify-center rounded-[11px] bg-surface text-tx-2 shadow-item"
                        >
                            <Search className="h-4 w-4" />
                        </button>
                        <button
                            type="button"
                            onClick={toggle}
                            aria-label="切换主题"
                            className="flex h-9 w-9 items-center justify-center rounded-[11px] bg-surface text-tx-2 shadow-item"
                        >
                            {resolved === 'dark' ? (
                                <Sun className="h-4 w-4" />
                            ) : (
                                <Moon className="h-4 w-4" />
                            )}
                        </button>
                    </div>
                </header>

                <main ref={mainRef} className="min-h-0 min-w-0 flex-1 overflow-y-auto">
                    <div className="workspace mx-auto w-full max-w-[1440px] px-3 pt-2 pb-8 sm:px-5 lg:py-6 xl:px-7">
                        {children}
                    </div>
                </main>
            </div>

            {paletteOpen && (
                <CommandPalette
                    open={paletteOpen}
                    onClose={() => setPaletteOpen(false)}
                    navItems={paletteItems}
                    currentPath={currentPath}
                />
            )}
        </div>
    )
}
