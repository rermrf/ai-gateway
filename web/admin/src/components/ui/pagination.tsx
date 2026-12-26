import { ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from 'lucide-react'

import { Button } from './button'
import { Select } from './input'

interface Props {
    total: number
    page: number
    size: number
    onChange: (page: number, size: number) => void
    disabled?: boolean
}

export function Pagination({ total, page, size, onChange, disabled }: Props) {
    const pages = Math.max(1, Math.ceil(total / size))
    if (total <= 10 && page === 1) return null
    const start = (page - 1) * size + 1
    return (
        <nav aria-label="列表分页" className="pagination flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-3 text-xs tabular-nums text-tx-2">
            <span aria-live="polite">{start <= total ? `${start}–${Math.min(page * size, total)} / ` : ''}共 {total} 条</span>
            <div className="flex items-center gap-1">
                <div className="mr-1 w-[100px]">
                    <Select compact aria-label="每页条数" value={size} disabled={disabled} className="h-[30px] px-2 pr-6 text-xs"
                        onChange={e => onChange(1, Number(e.target.value))}>
                        {[10, 20, 50, 100].map(n => <option key={n} value={n}>{n} 条 / 页</option>)}
                    </Select>
                </div>
                {pages > 4 && <Button size="iconSm" variant="ghost" aria-label="首页" disabled={disabled || page === 1} onClick={() => onChange(1, size)}><ChevronsLeft /></Button>}
                <Button size="iconSm" variant="plain" aria-label="上一页" disabled={disabled || page <= 1} onClick={() => onChange(page - 1, size)}><ChevronLeft /></Button>
                <span className="min-w-12 text-center font-medium text-tx">{page} / {pages}</span>
                <Button size="iconSm" variant="plain" aria-label="下一页" disabled={disabled || page >= pages} onClick={() => onChange(page + 1, size)}><ChevronRight /></Button>
                {pages > 4 && <Button size="iconSm" variant="ghost" aria-label="末页" disabled={disabled || page >= pages} onClick={() => onChange(pages, size)}><ChevronsRight /></Button>}
            </div>
        </nav>
    )
}
