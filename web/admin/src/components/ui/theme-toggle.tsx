import { Moon, Sun } from 'lucide-react'

import { useTheme } from '@/contexts/theme'
import { Button } from './button'

export function ThemeToggle() {
    const { resolved, toggle } = useTheme()
    const dark = resolved === 'dark'
    return (
        <Button type="button" variant="ghost" size="icon" onClick={toggle}
            aria-label="切换外观主题" title={dark ? '切换浅色外观' : '切换深色外观'}>
            {dark ? <Sun /> : <Moon />}
        </Button>
    )
}
