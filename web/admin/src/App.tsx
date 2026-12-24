import React from 'react'
import { BrowserRouter, Routes, Route, Navigate, Outlet, useLocation, Link } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ShieldAlert } from 'lucide-react'
import { Toaster } from 'sonner'

import { Layout } from '@/components/Layout'
import { Login } from '@/pages/Login'
import { Register } from '@/pages/Register'
import { OAuthCallback } from '@/pages/OAuthCallback'
import { useAuth } from '@/contexts/AuthContext'
import { AuthProvider } from '@/contexts/AuthProvider'
import { ThemeProvider } from '@/contexts/ThemeContext'
import { useTheme } from '@/contexts/theme'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { LoadingState } from '@/components/ui/empty-state'

const Dashboard = React.lazy(() => import('@/pages/Dashboard').then(m => ({ default: m.Dashboard })))
const Monitoring = React.lazy(() => import('@/pages/Monitoring').then(m => ({ default: m.Monitoring })))
const Providers = React.lazy(() => import('@/pages/Providers').then(m => ({ default: m.Providers })))
const ProviderGroups = React.lazy(() => import('@/pages/ProviderGroups').then(m => ({ default: m.ProviderGroups })))
const OAuthCredentials = React.lazy(() => import('@/pages/OAuthCredentials').then(m => ({ default: m.OAuthCredentials })))
const RoutingRules = React.lazy(() => import('@/pages/RoutingRules').then(m => ({ default: m.RoutingRules })))
const LoadBalance = React.lazy(() => import('@/pages/LoadBalance').then(m => ({ default: m.LoadBalance })))
const ModelRates = React.lazy(() => import('@/pages/ModelRates').then(m => ({ default: m.ModelRates })))
const ApiKeys = React.lazy(() => import('@/pages/ApiKeys').then(m => ({ default: m.ApiKeys })))
const Settings = React.lazy(() => import('@/pages/Settings').then(m => ({ default: m.Settings })))
const Users = React.lazy(() => import('@/pages/Users').then(m => ({ default: m.Users })))
const AuditLogs = React.lazy(() => import('@/pages/AuditLogs').then(m => ({ default: m.AuditLogs })))
const UsageLeaderboard = React.lazy(() => import('@/pages/UsageLeaderboard').then(m => ({ default: m.UsageLeaderboard })))

const queryClient = new QueryClient({
    defaultOptions: {
        queries: {
            staleTime: 1000 * 60, // 1 分钟
            retry: 1,
        },
    },
})

function RequireAuth({ children, roles }: { children: React.ReactNode; roles?: string[] }) {
    const { isAuthenticated, user } = useAuth()
    const location = useLocation()

    if (!isAuthenticated) {
        return <Navigate to="/login" state={{ from: location }} replace />
    }

    if (roles && user && !roles.includes(user.role)) {
        return (
            <div className="flex min-h-[60vh] items-center justify-center p-4">
                <Card className="w-full max-w-sm">
                    <CardContent className="flex flex-col items-center py-8 text-center">
                        <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-[14px] bg-err-soft text-err">
                            <ShieldAlert className="h-6 w-6" />
                        </div>
                        <h2 className="text-[16px] font-semibold text-tx">无权访问该页面</h2>
                        <p className="mt-1 text-[13px] text-tx-2">
                            此页面仅限管理员账号访问。
                        </p>
                        <Button asChild className="mt-5">
                            <Link to="/">返回仪表盘</Link>
                        </Button>
                    </CardContent>
                </Card>
            </div>
        )
    }

    return children
}

function ThemedToaster() {
    const { resolved } = useTheme()
    return (
        <Toaster
            theme={resolved}
            position="top-center"
            toastOptions={{
                style: {
                    borderRadius: '14px',
                    background: 'rgb(var(--card))',
                    color: 'rgb(var(--tx))',
                    border: '1px solid var(--line)',
                    boxShadow: 'var(--shadow-card)',
                },
            }}
        />
    )
}

class PageBoundary extends React.Component<React.PropsWithChildren> {
    state = { failed: false }

    static getDerivedStateFromError() {
        return { failed: true }
    }

    render() {
        if (this.state.failed) {
            return (
                <Card className="flex flex-wrap items-center justify-center gap-3 p-6" role="alert">
                    页面加载失败，请刷新后重试。
                    <Button onClick={() => window.location.reload()}>刷新页面</Button>
                </Card>
            )
        }
        return this.props.children
    }
}

function Workspace() {
    const { pathname } = useLocation()
    return (
        <RequireAuth>
            <Layout>
                <PageBoundary key={pathname}>
                    <React.Suspense fallback={<LoadingState label="正在加载页面…" />}>
                        <Outlet />
                    </React.Suspense>
                </PageBoundary>
            </Layout>
        </RequireAuth>
    )
}

function App() {
    return (
        <QueryClientProvider client={queryClient}>
            <ThemeProvider>
                <AuthProvider>
                    <BrowserRouter>
                        <Routes>
                            <Route path="/login" element={<Login />} />
                            <Route path="/register" element={<Register />} />
                            <Route path="/oauth/callback" element={<OAuthCallback />} />

                            <Route element={<Workspace />}>
                                <Route index element={<Dashboard />} />
                                <Route path="/api-keys" element={<ApiKeys />} />
                                <Route path="/usage-logs" element={<AuditLogs scope="user" />} />
                                <Route path="/settings" element={<Settings />} />

                                <Route element={<RequireAuth roles={['admin']}><Outlet /></RequireAuth>}>
                                    <Route path="/admin/monitoring" element={<Monitoring />} />
                                    <Route path="/admin/audit-logs" element={<AuditLogs scope="admin" />} />
                                    <Route path="/admin/leaderboard" element={<UsageLeaderboard />} />
                                    <Route path="/providers" element={<Providers />} />
                                    <Route path="/provider-groups" element={<ProviderGroups />} />
                                    <Route path="/oauth-credentials" element={<OAuthCredentials />} />
                                    <Route path="/routing-rules" element={<RoutingRules />} />
                                    <Route path="/load-balance" element={<LoadBalance />} />
                                    <Route path="/model-rates" element={<ModelRates />} />
                                    <Route path="/admin/api-keys" element={<ApiKeys mode="admin" />} />
                                    <Route path="/admin/users" element={<Users />} />
                                </Route>
                            </Route>
                        </Routes>
                    </BrowserRouter>
                    <ThemedToaster />
                </AuthProvider>
            </ThemeProvider>
        </QueryClientProvider>
    )
}

export default App
