import { useState } from 'react'
import { useNavigate, Link } from 'react-router-dom'
import { isAxiosError } from 'axios'
import { AlertCircle, Moon, Sun, Zap } from 'lucide-react'

import { authApi } from '@/api'
import { useTheme } from '@/contexts/theme'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function Register() {
    const navigate = useNavigate()
    const { resolved, toggle } = useTheme()
    const [formData, setFormData] = useState({
        username: '',
        email: '',
        password: '',
        confirmPassword: '',
    })
    const [error, setError] = useState('')
    const [loading, setLoading] = useState(false)

    const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
        setFormData((prev) => ({ ...prev, [e.target.id]: e.target.value }))
    }

    const handleSubmit = async (e: React.FormEvent) => {
        e.preventDefault()
        setError('')

        if (formData.password !== formData.confirmPassword) {
            setError('两次输入的密码不一致')
            return
        }

        setLoading(true)
        try {
            await authApi.register({
                username: formData.username,
                email: formData.email,
                password: formData.password,
            })
            navigate('/login', { state: { message: '注册成功，请等待管理员审核' } })
        } catch (err: unknown) {
            console.error(err)
            const message = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.error || err.response?.data?.msg
                : undefined
            setError(message || '注册失败，请稍后重试')
        } finally {
            setLoading(false)
        }
    }

    return (
        <div className="relative flex min-h-screen items-center justify-center bg-win px-4 py-10">
            <button
                type="button"
                onClick={toggle}
                aria-label="切换外观主题"
                title={resolved === 'dark' ? '切换浅色外观' : '切换深色外观'}
                className="fixed top-5 right-5 flex h-9 w-9 items-center justify-center rounded-[11px] bg-surface text-tx-2 shadow-item transition-colors hover:text-tx"
            >
                {resolved === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>

            <div className="animate-flyme-modal w-full max-w-[420px] rounded-[24px] bg-surface p-7 shadow-modal sm:p-8">
                <div className="mb-6 flex flex-col items-center text-center">
                    <div className="mb-3.5 flex h-12 w-12 items-center justify-center rounded-[15px] bg-acc text-white shadow-card">
                        <Zap className="h-6 w-6 fill-current" />
                    </div>
                    <h1 className="text-[22px] font-bold tracking-tight text-tx">注册账号</h1>
                    <p className="mt-1 text-[13px] text-tx-2">创建您的 AI Gateway 账号</p>
                </div>

                <form onSubmit={handleSubmit} className="space-y-4">
                    {error && (
                        <Alert variant="destructive">
                            <AlertCircle />
                            <AlertDescription>{error}</AlertDescription>
                        </Alert>
                    )}

                    <div className="space-y-1.5">
                        <Label htmlFor="username">用户名</Label>
                        <Input
                            id="username"
                            type="text"
                            placeholder="3–32 个字符"
                            autoComplete="username"
                            value={formData.username}
                            onChange={handleChange}
                            required
                        />
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="email">邮箱</Label>
                        <Input
                            id="email"
                            type="email"
                            placeholder="name@example.com"
                            autoComplete="email"
                            value={formData.email}
                            onChange={handleChange}
                            required
                        />
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="password">密码</Label>
                        <Input
                            id="password"
                            type="password"
                            placeholder="至少 6 位"
                            autoComplete="new-password"
                            value={formData.password}
                            onChange={handleChange}
                            required
                        />
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="confirmPassword">确认密码</Label>
                        <Input
                            id="confirmPassword"
                            type="password"
                            placeholder="再次输入密码"
                            autoComplete="new-password"
                            value={formData.confirmPassword}
                            onChange={handleChange}
                            required
                        />
                    </div>

                    <Button type="submit" size="lg" className="mt-1 w-full" disabled={loading}>
                        {loading ? '注册中…' : '创建账号'}
                    </Button>
                </form>

                <p className="mt-6 text-center text-[13px] text-tx-2">
                    已有账号？{' '}
                    <Link to="/login" className="font-medium text-acc hover:underline">
                        直接登录
                    </Link>
                </p>
            </div>
        </div>
    )
}
