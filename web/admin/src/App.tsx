import React from 'react'
import { BrowserRouter, Routes, Route, Navigate, useLocation, Link } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ShieldAlert } from 'lucide-react'
import { Toaster } from 'sonner'

import { Layout } from '@/components/Layout'
import { Dashboard } from '@/pages/Dashboard'
import { Providers } from '@/pages/Providers'
import { ProviderGroups } from '@/pages/ProviderGroups'
import { OAuthCredentials } from '@/pages/OAuthCredentials'
import { RoutingRules } from '@/pages/RoutingRules'
import { LoadBalance } from '@/pages/LoadBalance'
import { ModelRates } from '@/pages/ModelRates'
import { ApiKeys } from '@/pages/ApiKeys'
import { Settings } from '@/pages/Settings'
import { Login } from '@/pages/Login'
import { Register } from '@/pages/Register'
import { OAuthCallback } from '@/pages/OAuthCallback'
import { Users } from '@/pages/Users'
import { AuditLogs } from '@/pages/AuditLogs'
import { UsageLeaderboard } from '@/pages/UsageLeaderboard'
import { useAuth } from '@/contexts/AuthContext'
import { AuthProvider } from '@/contexts/AuthProvider'
import { ThemeProvider } from '@/contexts/ThemeContext'
import { useTheme } from '@/contexts/theme'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'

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
            <div className="flex min-h-screen items-center justify-center bg-win p-4">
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

                            <Route
                                path="/"
                                element={
                                    <RequireAuth>
                                        <Layout>
                                            <Dashboard />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/providers"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <Providers />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/provider-groups"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <ProviderGroups />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/oauth-credentials"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <OAuthCredentials />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/routing-rules"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <RoutingRules />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/load-balance"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <LoadBalance />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/model-rates"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <ModelRates />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/api-keys"
                                element={
                                    <RequireAuth>
                                        <Layout>
                                            <ApiKeys />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/usage-logs"
                                element={
                                    <RequireAuth>
                                        <Layout>
                                            <AuditLogs key="user" scope="user" />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/admin/api-keys"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <ApiKeys mode="admin" />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/admin/users"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <Users />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/admin/audit-logs"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <AuditLogs key="admin" scope="admin" />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/admin/leaderboard"
                                element={
                                    <RequireAuth roles={['admin']}>
                                        <Layout>
                                            <UsageLeaderboard />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />

                            <Route
                                path="/settings"
                                element={
                                    <RequireAuth>
                                        <Layout>
                                            <Settings />
                                        </Layout>
                                    </RequireAuth>
                                }
                            />
                        </Routes>
                    </BrowserRouter>
                    <ThemedToaster />
                </AuthProvider>
            </ThemeProvider>
        </QueryClientProvider>
    )
}

export default App
