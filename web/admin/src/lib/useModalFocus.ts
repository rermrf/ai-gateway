import { useEffect, useRef } from 'react'

// 只在打开与关闭时移交焦点，避免数据轮询或输入引起的重渲染打断操作。
export function useModalFocus<T extends HTMLElement>(open: boolean) {
    const ref = useRef<T>(null)
    useEffect(() => {
        const container = ref.current
        if (!open || !container) return
        const previous = document.activeElement
        const focusable = () => Array.from(container.querySelectorAll<HTMLElement>(
            'button:enabled, input:enabled, select:enabled, textarea:enabled, a[href], summary, [tabindex]',
        )).filter(el => el.tabIndex >= 0 && el.getClientRects().length)
        const target = container.querySelector<HTMLElement>('[data-initial-focus]') ?? container
        target.focus({ preventScroll: true })
        const cycle = (event: KeyboardEvent) => {
            if (event.key !== 'Tab' || event.defaultPrevented) return
            const controls = focusable()
            const index = controls.indexOf(document.activeElement as HTMLElement)
            if (index === -1 || (event.shiftKey ? index === 0 : index === controls.length - 1)) {
                event.preventDefault()
                const next = event.shiftKey ? controls.at(-1) : controls[0]
                next?.focus()
            }
        }
        container.addEventListener('keydown', cycle)
        return () => {
            container.removeEventListener('keydown', cycle)
            if (previous instanceof HTMLElement && previous.isConnected) previous.focus({ preventScroll: true })
        }
    }, [open])
    return ref
}
