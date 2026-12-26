import { useState } from 'react'
import { useNavigate, Link } from 'react-router-dom'
import { AlertCircle } from 'lucide-react'

import { apiErrorMessage } from '@/api/client'
import { authApi } from '@/api'
import { AuthShell } from '@/components/AuthShell'
import { Button } from '@/components/ui/button'
import { Input, PasswordInput } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Alert, AlertDescription } from '@/components/ui/alert'

export function Register() {
    const navigate = useNavigate()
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
        if (loading) return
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
            setError(apiErrorMessage(err, '注册失败，请稍后重试'))
        } finally {
            setLoading(false)
        }
    }

    return (
        <AuthShell title="注册账号" description="提交注册后，管理员审核通过即可登录。">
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
                        minLength={3}
                        maxLength={32}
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
                    <PasswordInput
                        id="password"
                        minLength={6}
                        placeholder="至少 6 位"
                        autoComplete="new-password"
                        value={formData.password}
                        onChange={handleChange}
                        required
                    />
                </div>

                <div className="space-y-1.5">
                    <Label htmlFor="confirmPassword">确认密码</Label>
                    <PasswordInput
                        id="confirmPassword"
                        minLength={6}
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
        </AuthShell>
    )
}
