import { createContext, useContext } from 'react'

export type ThemeMode = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'

export interface ThemeContextValue {
    mode: ThemeMode
    resolved: ResolvedTheme
    setMode: (mode: ThemeMode) => void
    toggle: () => void
}

export const THEME_STORAGE_KEY = 'ai-gateway-theme'

export const ThemeContext = createContext<ThemeContextValue | undefined>(undefined)

export function useTheme() {
    const ctx = useContext(ThemeContext)
    if (!ctx) {
        throw new Error('useTheme must be used within a ThemeProvider')
    }
    return ctx
}
