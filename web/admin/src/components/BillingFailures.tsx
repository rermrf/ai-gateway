import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ChevronLeft, ChevronRight, ReceiptText, RefreshCw, RotateCcw } from 'lucide-react'
import { toast } from 'sonner'

import apiClient from '@/api/client'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState } from '@/components/ui/empty-state'
import type { ApiResponse, BillingTask, PaginatedResponse } from '@/types'

const pageSize = 10
const endpoint = '/admin/billing/tasks'
const time = (value: string) => new Date(value).toLocaleString('zh-CN', { hour12: false })

export function BillingFailures() {
    const [open, setOpen] = useState(false)
    const [page, setPage] = useState(1)
    const client = useQueryClient()
    const tasks = useQuery({
        queryKey: ['billing-tasks', page],
        queryFn: async ({ signal }) => {
            const res = await apiClient.get<ApiResponse<PaginatedResponse<BillingTask>>>(endpoint, {
                params: { page, pageSize }, signal,
            })
            return res.data.data
        },
        refetchInterval: open ? 10_000 : 60_000,
        retry: false,
        staleTime: 0,
    })
    const retry = useMutation({
        mutationFn: (id: string) => apiClient.post(`${endpoint}/${id}/retry`),
        onSuccess: () => {
            toast.success('结算已完成')
            client.invalidateQueries({ queryKey: ['usage-logs'] })
        },
        onError: () => toast.error('未能确认结算，请查看任务状态'),
        onSettled: () => client.invalidateQueries({ queryKey: ['billing-tasks'] }),
    })
    const total = tasks.data?.total ?? 0
    const pages = Math.max(1, Math.ceil(total / pageSize))
    return (
        <>
            <Button
                variant={total ? 'destructiveSoft' : 'surface'}
                onClick={() => { setOpen(true); tasks.refetch() }}
            >
                <ReceiptText />
                计费补偿{tasks.isError ? ' · 加载失败' : total ? ` · ${total}` : ''}
            </Button>
            <Dialog
                title="计费补偿"
                description={tasks.data && `共 ${total} 笔结算失败`}
                open={open}
                onClose={() => { setOpen(false); setPage(1) }}
                size="lg"
                footer={
                    <>
                        <Button variant="ghost" size="sm" disabled={tasks.isFetching} onClick={() => tasks.refetch()}>
                            <RefreshCw className={tasks.isFetching ? 'animate-spin' : undefined} />刷新
                        </Button>
                        <Button variant="plain" size="iconSm" aria-label="上一页" disabled={page <= 1} onClick={() => setPage(page - 1)}>
                            <ChevronLeft />
                        </Button>
                        <span className="text-[12px] tabular-nums">{page} / {Math.max(page, pages)}</span>
                        <Button variant="plain" size="iconSm" aria-label="下一页" disabled={page >= pages} onClick={() => setPage(page + 1)}>
                            <ChevronRight />
                        </Button>
                    </>
                }
            >
                {tasks.isLoading ? <LoadingState /> : tasks.isError ? (
                    <p role="alert" className="py-4 text-err">暂时无法读取计费任务</p>
                ) : !tasks.data?.data.length ? (
                    <EmptyState icon={<ReceiptText />} title={total ? '本页任务已处理' : '暂无失败的计费任务'} />
                ) : (
                    <ul className="divide-y divide-line">
                        {tasks.data.data.map((task) => (
                            <li key={task.id} className="space-y-1 py-3 text-[12px] text-tx-2">
                                <div className="flex flex-wrap items-center gap-2">
                                    <span className="break-all text-[13px] font-semibold text-tx">
                                        用户 #{task.userId} · {task.model}
                                    </span>
                                    <Badge variant={task.nextAttemptAt ? 'warn' : 'err'}>
                                        {task.nextAttemptAt ? '待重试' : '需人工处理'}
                                    </Badge>
                                    <Button variant="light" size="sm" className="ml-auto"
                                        disabled={retry.isPending} onClick={() => retry.mutate(task.id)}>
                                        <RotateCcw className={retry.isPending && retry.variables === task.id ? 'animate-spin' : undefined} />
                                        重试结算
                                    </Button>
                                </div>
                                <p className="text-err">{task.lastError} · 已失败 {task.attempts} 次</p>
                                <p>创建于 {time(task.createdAt)}{task.nextAttemptAt && ` · 下次重试 ${time(task.nextAttemptAt)}`}</p>
                                <p className="break-all">结算 ID · {task.id}</p>
                                {task.requestId && <p className="break-all">请求 ID · {task.requestId}</p>}
                            </li>
                        ))}
                    </ul>
                )}
            </Dialog>
        </>
    )
}
