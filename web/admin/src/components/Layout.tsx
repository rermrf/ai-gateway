import { useEffect, useMemo, useRef, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import { ChevronDown, LogOut, Menu, PanelLeftClose, PanelLeftOpen, Search, Settings, X, Zap } from 'lucide-react'

import { CommandPalette } from '@/components/CommandPalette'
import { Button } from '@/components/ui/button'
import { Monogram } from '@/components/ui/empty-state'
import { Kbd } from '@/components/ui/kbd'
import { ThemeToggle } from '@/components/ui/theme-toggle'
import { useAuth } from '@/contexts/AuthContext'
import { navigationGroups, shortcuts } from '@/lib/navigation'
import { useModalFocus } from '@/lib/useModalFocus'
import { cn } from '@/lib/utils'

const shortcut = /Mac|iPhone|iPad/.test(navigator.platform) ? '⌘K' : 'Ctrl K'
const railKey = 'ai-gateway-sidebar-rail'

function readRailState() {
    try {
        return localStorage.getItem(railKey) === '1'
    } catch {
        return false
    }
}

export function Layout({ children }: { children: React.ReactNode }) {
    const { pathname, search } = useLocation()
    const { user, logout } = useAuth()
    const [rail, setRail] = useState(readRailState)
    const [mobileOpen, setMobileOpen] = useState(false)
    const [paletteOpen, setPaletteOpen] = useState(false)
    const [collapsedAt, setCollapsedAt] = useState<Record<string, string | undefined>>({})
    const admin = user?.role === 'admin'
    const groups = useMemo(() => navigationGroups(admin), [admin])
    const paletteItems = useMemo(() => [
        ...groups.flatMap(group => group.items.map(item => ({ ...item, group: group.title }))),
        ...shortcuts(admin),
    ], [groups, admin])
    const currentPath = pathname === '/settings' && new URLSearchParams(search).get('tab') === 'models'
        ? '/settings?tab=models' : pathname
    const currentLabel = paletteItems.find(item => item.path === currentPath)?.label ?? 'AI Gateway'
    const drawerRef = useModalFocus<HTMLElement>(mobileOpen)
    const sidebarRef = useRef<HTMLElement>(null)
    const mainRef = useRef<HTMLElement>(null)

    useEffect(() => {
        document.title = currentLabel + ' · AI Gateway'
        mainRef.current?.scrollTo(0, 0)
        sidebarRef.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ block: 'nearest' })
        return () => { document.title = 'AI Gateway' }
    }, [currentLabel])

    useEffect(() => {
        const desktop = window.matchMedia('(min-width: 1024px)')
        const closeDrawer = () => setMobileOpen(false)
        const onKeyDown = (event: KeyboardEvent) => {
            if (event.isComposing || event.defaultPrevented || event.repeat) return
            if (event.key === 'Escape') closeDrawer()
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
                if (document.querySelector('body > div > [role="dialog"]')) return
                event.preventDefault()
                closeDrawer()
                setPaletteOpen(prev => !prev)
            }
            if (event.key !== '/' || event.metaKey || event.ctrlKey || event.altKey || document.querySelector('[aria-modal="true"]')) return
            if (event.target instanceof Element && event.target.closest('input, textarea, select, [contenteditable]')) return
            const field = mainRef.current?.querySelector<HTMLInputElement>('input[inputmode="search"]:enabled')
            if (field?.getClientRects().length) {
                event.preventDefault()
                field.focus()
                field.select()
            }
        }
        window.addEventListener('keydown', onKeyDown)
        desktop.addEventListener('change', closeDrawer)
        return () => {
            window.removeEventListener('keydown', onKeyDown)
            desktop.removeEventListener('change', closeDrawer)
        }
    }, [])

    const toggleRail = () => {
        setRail(!rail)
        try {
            localStorage.setItem(railKey, rail ? '0' : '1')
        } catch {
            // 浏览器禁用存储时仅保留当前窗口偏好。
        }
    }
    const openPalette = () => {
        setMobileOpen(false)
        setPaletteOpen(true)
    }
    const sidebar = (compact: boolean, close?: () => void) => (
        <div className="flex h-full flex-col gap-3 px-3 py-4">
            <div className={cn('flex shrink-0 items-center', compact ? 'flex-col gap-2' : 'justify-between pl-1')}>
                <Link to="/" onClick={close} aria-label="AI Gateway 首页" className="flex min-w-0 items-center gap-2.5 rounded-lg">
                    <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-[var(--action)] text-white shadow-item">
                        <Zap className="size-5 fill-current" />
                    </span>
                    {!compact && <span className="text-[16px] font-bold tracking-tight">AI Gateway</span>}
                </Link>
                {close ? <Button variant="ghost" size="icon" onClick={close} aria-label="关闭菜单" data-initial-focus><X /></Button>
                    : <Button variant="ghost" size="iconSm" onClick={toggleRail} title={compact ? '展开侧边栏' : '折叠为窄栏'}
                        aria-label={compact ? '展开侧边栏' : '折叠为窄栏'}>
                        {compact ? <PanelLeftOpen /> : <PanelLeftClose />}
                    </Button>}
            </div>
            <button type="button" onClick={openPalette} aria-label="快捷跳转" title={`快捷跳转 (${shortcut})`}
                className={cn('flex h-9 shrink-0 items-center gap-2 rounded-lg border border-line bg-win text-[13px] text-tx-3 hover:border-acc/40 hover:text-acc',
                    compact ? 'mx-auto w-9 justify-center' : 'px-2.5')}>
                <Search className="size-4 shrink-0" />
                {!compact && <><span className="min-w-0 flex-1 truncate text-left">搜索页面或操作…</span><Kbd className="border border-line bg-surface">{shortcut}</Kbd></>}
            </button>
            <nav aria-label="主导航" className="sidebar-nav min-h-0 flex-1 space-y-3 overflow-y-auto overscroll-contain px-0.5 pb-1">
                {groups.map((group, index) => {
                    const activeGroup = group.items.some(item => item.path === currentPath)
                    const collapsed = !compact && !!collapsedAt[group.title] && (!activeGroup || collapsedAt[group.title] === currentPath)
                    return (
                        <div key={group.title} className="space-y-0.5">
                            {compact ? index > 0 && <div className="mx-auto my-2 h-px w-5 bg-line" /> : (
                                <button type="button" aria-expanded={!collapsed}
                                    onClick={() => setCollapsedAt(prev => ({ ...prev, [group.title]: collapsed ? undefined : currentPath }))}
                                    className="flex h-6 w-full items-center justify-between rounded-md px-2.5 text-[11.5px] font-medium text-tx-3 hover:text-tx">
                                    {group.title}<ChevronDown className={cn('size-3 transition-transform', collapsed && '-rotate-90')} />
                                </button>
                            )}
                            {!collapsed && group.items.map(({ path, label, icon: Icon }) => (
                                <Link key={path} to={path} onClick={close} title={compact ? label : undefined} aria-label={label}
                                    aria-current={currentPath === path ? 'page' : undefined}
                                    className={cn('sidebar-link flex h-9 items-center rounded-lg text-[13.5px] transition-colors',
                                        compact ? 'mx-auto w-9 justify-center' : 'gap-3 px-2.5',
                                        currentPath === path ? 'bg-acc-soft font-semibold text-acc' : 'font-medium text-tx-2 hover:bg-surface-2 hover:text-tx')}>
                                    <Icon className="size-[17px] shrink-0" />
                                    {!compact && <span className="truncate">{label}</span>}
                                </Link>
                            ))}
                        </div>
                    )
                })}
            </nav>
            <div className="shrink-0 space-y-2 border-t border-line pt-3">
                <Link to="/settings?tab=profile" onClick={close} title={user?.username} aria-label="个人资料"
                    className={cn('flex items-center gap-2.5 rounded-lg hover:text-acc', compact ? 'justify-center' : 'px-2')}>
                    <Monogram text={user?.username ?? 'U'} size={compact ? 'sm' : 'md'} />
                    {!compact && <div className="min-w-0">
                        <div className="truncate text-[13px] font-semibold">{user?.username}</div>
                        <div className="text-[11.5px] text-tx-3">{admin ? '管理员' : '普通用户'}</div>
                    </div>}
                </Link>
                <div className={cn('flex items-center gap-1', compact && 'flex-col')}>
                    <Button asChild size={compact ? 'icon' : 'default'} variant={currentPath === '/settings' ? 'light' : 'ghost'}
                        className={compact ? '' : 'mr-auto px-2'} aria-label="系统设置" title="系统设置">
                        <Link to="/settings" onClick={close}><Settings />{!compact && '系统设置'}</Link>
                    </Button>
                    <ThemeToggle />
                    <Button size="icon" variant="ghost" aria-label="退出登录" title="退出登录" onClick={logout} className="hover:bg-err-soft hover:text-err"><LogOut /></Button>
                </div>
            </div>
        </div>
    )

    return (
        <div data-workspace-shell className="flex h-dvh overflow-hidden bg-win text-tx">
            <a href="#workspace" className="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-50 focus:bg-surface focus:p-3">跳到主要内容</a>
            <aside ref={sidebarRef} inert={paletteOpen} className={cn('hidden shrink-0 border-r border-line bg-surface transition-[width] duration-chrome ease-flyme lg:block', rail ? 'w-[68px]' : 'w-[224px] xl:w-[236px]')}>
                {sidebar(rail)}
            </aside>
            {mobileOpen && (
                <div className="animate-flyme-fade fixed inset-0 z-40 flex bg-scrim backdrop-blur-sm lg:hidden" onClick={() => setMobileOpen(false)}>
                    <aside ref={drawerRef} role="dialog" aria-modal="true" aria-label="导航菜单" tabIndex={-1}
                        className="h-full w-[288px] max-w-full bg-surface shadow-modal outline-none" onClick={event => event.stopPropagation()}>
                        {sidebar(false, () => setMobileOpen(false))}
                    </aside>
                </div>
            )}
            <div className="flex min-w-0 flex-1 flex-col overflow-hidden" inert={mobileOpen || paletteOpen}>
                <header className="flex h-14 shrink-0 items-center justify-between gap-2 border-b border-line bg-surface px-3 lg:hidden">
                    <Button size="icon" variant="ghost" onClick={() => setMobileOpen(true)} aria-label="打开菜单"><Menu /></Button>
                    <span className="flex-1 truncate text-[15px] font-semibold">AI Gateway</span>
                    <Button size="icon" variant="ghost" onClick={openPalette} aria-label="快捷搜索"><Search /></Button>
                    <ThemeToggle />
                </header>
                <main id="workspace" tabIndex={-1} ref={mainRef} className="min-h-0 min-w-0 flex-1 overflow-y-auto outline-none">
                    <div className="workspace mx-auto w-full max-w-[1536px] px-3 pb-8 pt-4 sm:px-5 lg:py-6 xl:px-7">
                        {children}
                    </div>
                </main>
            </div>
            {paletteOpen && <CommandPalette onClose={() => setPaletteOpen(false)} navItems={paletteItems} currentPath={currentPath} />}
        </div>
    )
}
