import { useState, type ReactNode } from 'react'

import { userApi } from '@/api'
import type { LoginResponse, User } from '@/types'

import { AuthContext } from './AuthContext'

function readStoredUser(): User | null {
    const saved = localStorage.getItem('user')
    if (!saved || !localStorage.getItem('token')) return null
    try {
        const user = JSON.parse(saved)
        if (!Number.isInteger(user?.id) || !['user', 'admin'].includes(user.role)) return null
        return user
    } catch {
        return null
    }
}

export function AuthProvider({ children }: { children: ReactNode }) {
    const [user, setUser] = useState<User | null>(readStoredUser)
    const [token, setToken] = useState(() => localStorage.getItem('token'))

    const updateUser = (updatedUser: User) => {
        setUser(updatedUser)
        localStorage.setItem('user', JSON.stringify(updatedUser))
    }

    const login = (data: LoginResponse) => {
        localStorage.setItem('token', data.token)
        setToken(data.token)
        updateUser({
            id: data.userId,
            username: data.username,
            role: data.role === 'admin' ? 'admin' : 'user',
            email: '',
            status: 'active',
            createdAt: 0,
        })
        userApi
            .getProfile()
            .then((profile) => {
                if (localStorage.getItem('token') === data.token && profile.id === data.userId) {
                    updateUser(profile)
                }
            })
            .catch(() => {
                // 补充资料失败时继续使用登录响应，不向控制台写入带认证信息的请求对象。
            })
    }

    const logout = () => {
        localStorage.removeItem('token')
        localStorage.removeItem('user')
        setToken(null)
        setUser(null)
        window.location.href = '/login'
    }

    return (
        <AuthContext.Provider
            value={{ user, token, isAuthenticated: !!token && !!user, login, logout, updateUser }}
        >
            {children}
        </AuthContext.Provider>
    )
}
