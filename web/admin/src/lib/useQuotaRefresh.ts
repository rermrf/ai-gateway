import { useEffect, useRef } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { oauthProvidersApi } from '@/api'
import type { AccountQuota, QuotaRefreshResult } from '@/types'

interface Batch {
    ids: number[]
    missingOnly: boolean
}

export function useQuotaRefresh(accounts: AccountQuota[] | undefined, visible: number[], selected: number[], allowFill: boolean) {
    const client = useQueryClient()
    const attempted = useRef(new Set<string>())
    const mounted = useRef(false)
    useEffect(() => {
        mounted.current = true
        return () => { mounted.current = false }
    }, [])
    const { mutate, variables, isPending } = useMutation({
        mutationKey: ['batch-quota'],
        mutationFn: async ({ ids, missingOnly }: Batch) => {
            const total: QuotaRefreshResult = { updated: 0, limited: 0, failed: 0, skipped: 0 }
            for (let i = 0; i < ids.length; i += 12) {
                if (missingOnly && (!mounted.current || document.hidden)) break
                const result = await oauthProvidersApi.batchQuota(ids.slice(i, i + 12), missingOnly)
                total.updated += result.updated
                total.limited += result.limited
                total.failed += result.failed
                total.skipped += result.skipped
                if (i + 12 < ids.length) void client.invalidateQueries({ queryKey: ['subscription-quotas'] })
            }
            return total
        },
        onSuccess: (result, { missingOnly }) => {
            if (missingOnly) return
            const note = '已更新 ' + result.updated + ' 个账号 · 限频 ' + result.limited
                + ' · 跳过 ' + result.skipped + ' · 失败 ' + result.failed
            if (result.failed || result.limited) toast.warning(note)
            else toast.success(note)
        },
        onError: () => toast.error('额度查询未完成，保留最近一次记录'),
        onSettled: async () => {
            void client.invalidateQueries({ queryKey: ['provider-group-loads'] })
            void client.invalidateQueries({ queryKey: ['channel-loads'] })
            await client.invalidateQueries({ queryKey: ['subscription-quotas'] })
        },
    })

    // 同一账号的多个渠道只提交一个查询入口。每次访问每个缺失窗口最多自动提交一次。
    useEffect(() => {
        if (!allowFill || !accounts || isPending || document.hidden) return
        const shown = new Set(visible)
        const ids: number[] = []
        for (const account of accounts) {
            if (!account.needsQuery || !account.queryChannel || account.retryAt || !account.channels.some(id => shown.has(id))) continue
            const key = [account.queryChannel, account.lastKnown?.fiveHour?.resetAt, account.lastKnown?.sevenDay?.resetAt].join('/')
            if (attempted.current.has(key)) continue
            attempted.current.add(key)
            ids.push(account.queryChannel)
        }
        if (ids.length) mutate({ ids, missingOnly: true })
    }, [accounts, visible, allowFill, isPending, mutate])

    const targets = new Set(selected.length ? selected : visible)
    const ids = (accounts ?? []).flatMap(account =>
        account.queryChannel && !account.retryAt && account.channels.some(id => targets.has(id)) ? [account.queryChannel] : [])
    return {
        count: ids.length,
        refreshing: new Set(isPending ? variables.ids : []),
        pending: isPending,
        filling: isPending && variables.missingOnly,
        refresh: () => mutate({ ids, missingOnly: false }),
    }
}
