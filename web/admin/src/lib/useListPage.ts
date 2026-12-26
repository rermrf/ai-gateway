import { useRef, useState } from 'react'

// 只截取已筛选的列表。后台轮询不会重置页码；筛选变更及删除末行时校正页码。
export function useListPage<T>(items: T[], filters: (string | number | undefined)[]) {
    const listRef = useRef<HTMLDivElement>(null)
    const key = JSON.stringify(filters)
    const [cursor, setCursor] = useState({ key, page: 1, size: 20 })
    const { size } = cursor
    const page = key === cursor.key ? Math.min(cursor.page, Math.max(1, Math.ceil(items.length / size))) : 1
    if (key !== cursor.key || page !== cursor.page) setCursor({ key, page, size })
    return {
        listRef,
        rows: items.slice((page - 1) * size, page * size),
        pagination: {
            total: items.length, page, size,
            onChange: (page: number, size: number) => {
                setCursor({ key, page, size })
                listRef.current?.scrollIntoView({ block: 'start' })
            },
        },
    }
}
