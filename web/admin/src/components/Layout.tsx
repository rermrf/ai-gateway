import { useEffect, useMemo, useState } from 'react'
import { Link, useLocation } from 'react-router-dom'
import {
    ChevronDown,
    ChevronRight,
    Coins,
    GitBranch,
    Layers,
    History,
    Key,
    KeyRound,
    LayoutDashboard,
    LogOut,
    Menu,
    Moon,
    PanelLeftClose,
    PanelLeftOpen,
    Scale,
    Search,
    Server,
    Settings,
    Shield,
    Sun,
    Trophy,
    Users,
    X,
    Zap,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'
import { cn } from '@/lib/utils'
import { useAuth } from '@/contexts/AuthContext'
import { useTheme } from '@/contexts/theme'
import { Kbd } from '@/components/ui/kbd'
import { Monogram } from '@/components/ui/empty-state'
import { CommandPalette, type PaletteNavItem } from '@/components/CommandPalette'

interface NavItem {
    path: string
    label: string
    icon: LucideIcon
    roles: Array<'admin' | 'user'>
    keywords?: string
}

interface NavGroup {
    id: string
    title: string
    items: NavItem[]
}

const NAV_GROUPS: NavGroup[] = [
    {
        id: 'overview',
        title: '概览',
        items: [
            {
                path: '/',
                label: '仪表盘',
                icon: LayoutDashboard,
                roles: ['admin', 'user'],
                keywords: 'dashboard stats wallet 余额 统计',
            },
        ],
    },
    {
        id: 'personal',
        title: '个人工作台',
        items: [
            {
                path: '/api-keys',
                label: '我的密钥',
                icon: Key,
                roles: ['admin', 'user'],
                keywords: 'apikey token key',
            },
            {
                path: '/usage-logs',
                label: '使用记录',
                icon: History,
                roles: ['admin', 'user'],
                keywords: 'logs history 调用 记录',
            },
        ],
    },
    {
        id: 'gateway',
        title: '网关配置',
        items: [
            {
                path: '/providers',
                label: '提供商',
                icon: Server,
                roles: ['admin'],
                keywords: 'openai anthropic upstream 渠道 供应商',
            },
            {
                path: '/provider-groups',
                label: '供应商分组',
                icon: Layers,
                roles: ['admin'],
                keywords: 'group 渠道分组 授权 资源池',
            },
            {
                path: '/oauth-credentials',
                label: 'OAuth 凭据',
                icon: KeyRound,
                roles: ['admin'],
                keywords: 'oauth subscription chatgpt claude token refresh 订阅 凭据 批量刷新',
            },
            {
                path: '/routing-rules',
                label: '路由规则',
                icon: GitBranch,
                roles: ['admin'],
                keywords: 'routing match model 转发',
            },
            {
                path: '/load-balance',
                label: '负载均衡',
                icon: Scale,
                roles: ['admin'],
                keywords: 'lb failover weighted 策略 sticky 粘性会话',
            },
            {
                path: '/model-rates',
                label: '模型费率',
                icon: Coins,
                roles: ['admin'],
                keywords: 'pricing price rate models.dev 定价 价格',
            },
        ],
    },
    {
        id: 'governance',
        title: '平台治理',
        items: [
            {
                path: '/admin/users',
                label: '用户管理',
                icon: Users,
                roles: ['admin'],
                keywords: 'user role topup 充值 账号',
            },
            {
                path: '/admin/api-keys',
                label: '系统密钥',
                icon: Key,
                roles: ['admin'],
                keywords: 'admin keys 全部密钥',
            },
            {
                path: '/admin/audit-logs',
                label: '审计日志',
                icon: Shield,
                roles: ['admin'],
                keywords: 'audit usage 全局日志',
            },
            {
                path: '/admin/leaderboard',
                label: '排行榜',
                icon: Trophy,
                roles: ['admin'],
                keywords: 'rank top usage 消耗排行',
            },
        ],
    },
]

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
    const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({})

    const visibleGroups = useMemo(() => {
        if (!user) return []
        return NAV_GROUPS.map((group) => ({
            ...group,
            items: group.items.filter((item) => item.roles.includes(user.role)),
        })).filter((group) => group.items.length > 0)
    }, [user])

    const paletteItems = useMemo<PaletteNavItem[]>(() => {
        const list: PaletteNavItem[] = visibleGroups.flatMap((group) =>
            group.items.map((item) => ({
                path: item.path,
                label: item.label,
                group: group.title,
                keywords: item.keywords,
                icon: item.icon,
            })),
        )
        list.push({
            path: '/settings',
            label: '系统设置',
            group: '个人与系统',
            keywords: 'settings profile password theme about 个人资料 密码 模型价格',
            icon: Settings,
        })
        return list
    }, [visibleGroups])

    const currentLabel = useMemo(() => {
        const hit = paletteItems.find((item) => item.path === location.pathname)
        return hit?.label ?? 'AI Gateway'
    }, [paletteItems, location.pathname])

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

    const toggleGroup = (id: string) => {
        setCollapsedGroups((prev) => ({ ...prev, [id]: !prev[id] }))
    }

    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
                event.preventDefault()
                setPaletteOpen((prev) => !prev)
            }
        }
        window.addEventListener('keydown', onKeyDown)
        return () => window.removeEventListener('keydown', onKeyDown)
    }, [])

    const renderSidebarBody = (isCompact: boolean, onNavigate?: () => void) => {
        const settingsActive = location.pathname === '/settings'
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
                        className="flex min-w-0 items-center gap-2.5 focus-visible:outline-none"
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
                        title="快捷跳转 (⌘K)"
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
                        <Kbd>⌘K</Kbd>
                    </button>
                )}

                {/* Grouped Navigation */}
                <nav className={cn('min-h-0 flex-1 overflow-y-auto pr-0.5 pb-2', isCompact ? 'space-y-1.5' : 'space-y-3')}>
                    {visibleGroups.map((group, groupIndex) => {
                        const isCollapsed = !!collapsedGroups[group.id]
                        return (
                            <div key={group.id} className="space-y-1">
                                {isCompact && groupIndex > 0 && (
                                    <div className="mx-auto my-2 h-px w-5 bg-line" />
                                )}
                                {!isCompact && (
                                    <button
                                        type="button"
                                        onClick={() => toggleGroup(group.id)}
                                        className="flex h-6 w-full items-center gap-1.5 px-2 text-[12px] font-semibold text-tx-2 transition-colors hover:text-tx"
                                    >
                                        {isCollapsed ? (
                                            <ChevronRight className="h-3 w-3 shrink-0 text-tx-3" />
                                        ) : (
                                            <ChevronDown className="h-3 w-3 shrink-0 text-tx-3" />
                                        )}
                                        <span className="flex-1 truncate text-left">
                                            {group.title}
                                        </span>
                                        <span className="text-[11px] font-medium text-tx-3 tabular-nums">
                                            {group.items.length}
                                        </span>
                                    </button>
                                )}

                                {(!isCollapsed || isCompact) && (
                                    <div className="space-y-0.5">
                                        {group.items.map((item) => {
                                            const Icon = item.icon
                                            const active = location.pathname === item.path
                                            return (
                                                <Link
                                                    key={item.path}
                                                    to={item.path}
                                                    onClick={onNavigate}
                                                    title={isCompact ? item.label : undefined}
                                                    className={cn(
                                                        'group flex items-center rounded-[12px] transition-all duration-fast ease-flyme',
                                                        isCompact
                                                            ? 'mx-auto h-10 w-10 justify-center'
                                                            : 'h-[40px] gap-2.5 px-2',
                                                        active
                                                            ? 'bg-surface font-semibold text-tx shadow-item'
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
        <div className="flex h-screen overflow-hidden bg-win text-tx">
            {/* Desktop Sidebar */}
            <aside
                className={cn(
                    'hidden shrink-0 transition-[width] duration-chrome ease-flyme lg:block',
                    rail ? 'w-[68px]' : 'w-[268px]',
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
                        className="h-full w-[280px] bg-win shadow-modal"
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
                            {currentLabel}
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

                <main className="min-h-0 flex-1 overflow-y-auto">
                    <div className="mx-auto w-full max-w-[1440px] px-4 pt-2 pb-8 lg:px-7 lg:py-6">
                        {children}
                    </div>
                </main>
            </div>

            {paletteOpen && (
                <CommandPalette
                    open={paletteOpen}
                    onClose={() => setPaletteOpen(false)}
                    navItems={paletteItems}
                    currentPath={location.pathname}
                />
            )}
        </div>
    )
}
