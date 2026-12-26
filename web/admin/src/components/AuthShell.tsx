import type { ReactNode } from 'react'
import { Zap } from 'lucide-react'

import { ThemeToggle } from '@/components/ui/theme-toggle'

export function AuthShell({ title, description, children }: { title: string; description: string; children: ReactNode }) {
    return (
        <main className="auth-shell flex min-h-dvh flex-col items-center px-4 py-6 text-tx">
            <div className="my-auto w-full max-w-[424px]">
                <div className="mb-5 flex items-center justify-between">
                    <div className="flex items-center gap-2.5 text-lg font-semibold tracking-tight">
                        <span className="grid size-9 place-items-center rounded-xl bg-[var(--action)] text-white"><Zap className="size-5 fill-current" /></span>
                        AI Gateway
                    </div>
                    <ThemeToggle />
                </div>
                <section className="animate-flyme-modal rounded-2xl border border-line bg-surface p-5 shadow-card sm:p-8">
                    <h1 className="text-[22px] font-bold tracking-tight">{title}</h1>
                    <p className="mb-6 mt-1 text-[13px] text-tx-2">{description}</p>
                    {children}
                </section>
            </div>
        </main>
    )
}
