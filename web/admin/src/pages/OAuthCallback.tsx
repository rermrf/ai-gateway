import { useEffect, useRef } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { Loader2 } from 'lucide-react'
import { toast } from 'sonner'

import { AuthShell } from '@/components/AuthShell'
import { useAuth } from '@/contexts/AuthContext'
import apiClient, { apiErrorMessage } from '@/api/client'
import type { LoginResponse } from '@/types'

export function OAuthCallback() {
    const [searchParams] = useSearchParams()
    const navigate = useNavigate()
    const { login } = useAuth()
    const processed = useRef(false)

    useEffect(() => {
        if (processed.current) return
        processed.current = true
        const code = searchParams.get('code')
        const state = searchParams.get('state')

        if (!code || !state) {
            toast.error('登录失败：缺少必要的参数')
            navigate('/login', { replace: true })
            return
        }

        const handleCallback = async () => {
            try {
                const res = await apiClient.get<{ code: number; data?: LoginResponse; msg?: string }>(
                    '/oauth/linuxdo/callback',
                    { params: { code, state } },
                )

                if (res.data.code === 0 && res.data.data) {
                    login(res.data.data)
                    toast.success('登录成功')
                    navigate('/', { replace: true })
                } else {
                    toast.error(res.data.msg || '登录失败，请重试')
                    navigate('/login', { replace: true })
                }
            } catch (error: unknown) {
                toast.error(apiErrorMessage(error, '登录失败，请重试'))
                navigate('/login', { replace: true })
            }
        }

        handleCallback()
    }, [searchParams, navigate, login])

    return (
        <AuthShell title="正在完成授权登录" description="正在验证身份，请稍候。">
            <div role="status" className="flex items-center gap-2 text-sm text-acc">
                <Loader2 className="size-4 animate-spin" />验证中…
            </div>
        </AuthShell>
    )
}
