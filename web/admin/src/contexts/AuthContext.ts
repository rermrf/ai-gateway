import { createContext, useContext } from 'react'

import type { LoginResponse, User } from '@/types'

interface AuthContextType {
    user: User | null
    token: string | null
    isAuthenticated: boolean
    login: (data: LoginResponse) => void
    logout: () => void
    updateUser: (user: User) => void
}

export const AuthContext = createContext<AuthContextType | undefined>(undefined)

export function useAuth() {
    const context = useContext(AuthContext)
    if (context === undefined) {
        throw new Error('useAuth must be used within an AuthProvider')
    }
    return context
}
