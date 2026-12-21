import { useEffect, useRef } from 'react'
import { useNavigate, useSearchParams } from 'react-router-dom'
import { isAxiosError } from 'axios'
import { Loader2, Zap } from 'lucide-react'
import { toast } from 'sonner'

import { useAuth } from '@/contexts/AuthContext'
import apiClient from '@/api/client'
import type { LoginResponse } from '@/types'

export function OAuthCallback() {
    const [searchParams] = useSearchParams()
    const navigate = useNavigate()
    const { login } = useAuth()
    const processed = useRef(false)

    useEffect(() => {
        const code = searchParams.get('code')
        const state = searchParams.get('state')

        if (!code || !state) {
            toast.error('登录失败：缺少必要的参数')
            navigate('/login')
            return
        }

        if (processed.current) return
        processed.current = true

        const handleCallback = async () => {
            try {
                const res = await apiClient.get<{ code: number; data?: LoginResponse; msg?: string }>(
                    '/oauth/linuxdo/callback',
                    { params: { code, state } },
                )

                if (res.data.code === 0 && res.data.data) {
                    login(res.data.data)
                    toast.success('登录成功')
                    navigate('/')
                } else {
                    throw new Error(res.data.msg || '登录失败')
                }
            } catch (error: unknown) {
                console.error('OAuth callback error:', error)
                const msg = isAxiosError<{ msg?: string; error?: string }>(error)
                    ? error.response?.data?.msg || error.response?.data?.error || error.message
                    : error instanceof Error
                        ? error.message
                        : '登录失败，请重试'
                toast.error(msg)
                navigate('/login')
            }
        }

        handleCallback()
    }, [searchParams, navigate, login])

    return (
        <div className="flex min-h-screen items-center justify-center bg-win px-4">
            <div className="animate-flyme-modal flex w-full max-w-[360px] flex-col items-center rounded-[24px] bg-surface p-8 text-center shadow-modal">
                <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-[15px] bg-acc-soft text-acc">
                    <Zap className="h-6 w-6" />
                </div>
                <Loader2 className="mb-3 h-6 w-6 animate-spin text-acc" />
                <h1 className="text-[17px] font-semibold text-tx">正在完成授权登录…</h1>
                <p className="mt-1 text-[13px] text-tx-2">请稍候，正在验证您的身份信息</p>
            </div>
        </div>
    )
}
