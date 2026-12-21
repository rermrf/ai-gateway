import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import {
    THEME_STORAGE_KEY,
    ThemeContext,
    type ResolvedTheme,
    type ThemeMode,
} from './theme'

function readStoredMode(): ThemeMode {
    try {
        const raw = localStorage.getItem(THEME_STORAGE_KEY)
        if (raw === 'light' || raw === 'dark' || raw === 'system') return raw
    } catch {
        // ignore storage access errors
    }
    return 'system'
}

function getSystemTheme(): ResolvedTheme {
    if (typeof window !== 'undefined' && window.matchMedia) {
        return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
    }
    return 'light'
}

export function ThemeProvider({ children }: { children: ReactNode }) {
    const [mode, setModeState] = useState<ThemeMode>(readStoredMode)
    const [systemTheme, setSystemTheme] = useState<ResolvedTheme>(getSystemTheme)

    const resolved: ResolvedTheme = mode === 'system' ? systemTheme : mode

    useEffect(() => {
        const root = document.documentElement
        root.classList.toggle('dark', resolved === 'dark')
    }, [resolved])

    useEffect(() => {
        if (typeof window === 'undefined' || !window.matchMedia) return
        const mql = window.matchMedia('(prefers-color-scheme: dark)')
        const onChange = (event: MediaQueryListEvent) => {
            setSystemTheme(event.matches ? 'dark' : 'light')
        }
        mql.addEventListener('change', onChange)
        return () => mql.removeEventListener('change', onChange)
    }, [])

    const setMode = useCallback((next: ThemeMode) => {
        setModeState(next)
        try {
            localStorage.setItem(THEME_STORAGE_KEY, next)
        } catch {
            // ignore storage errors
        }
    }, [])

    const toggle = useCallback(() => {
        setMode(resolved === 'dark' ? 'light' : 'dark')
    }, [resolved, setMode])

    return (
        <ThemeContext.Provider value={{ mode, resolved, setMode, toggle }}>
            {children}
        </ThemeContext.Provider>
    )
}
