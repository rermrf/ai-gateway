import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Check, Copy, RefreshCw } from 'lucide-react'
import { toast } from 'sonner'

import { modelFailureText, sourceNames, subscriptionModelsApi, type ModelDirectory } from '@/api/subscriptionModels'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog } from '@/components/ui/dialog'
import { Input, SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { formatDateTime } from '@/lib/oauthStatus'
import type { Provider } from '@/types'

function errorMessage(error: unknown, fallback: string) {
    return isAxiosError<{ msg?: string }>(error) && error.response?.data?.msg || fallback
}

export function SubscriptionModelsDialog({ provider, onClose }: { provider: Provider; onClose: () => void }) {
    const { id, name } = provider
    const client = useQueryClient()
    const [search, setSearch] = useState('')
    const [manual, setManual] = useState('')
    const [extra, setExtra] = useState<string[]>([])
    const [selection, setSelection] = useState<string[]>()
    const [mode, setMode] = useState<'fixed' | 'dynamic'>()
    const [confirm, setConfirm] = useState('')
    const queryKey = ['subscription-models', id]
    const directory = useQuery({
        queryKey,
        queryFn: async ({ signal }) => {
            const value = await subscriptionModelsApi.load(id, false, signal)
            void client.invalidateQueries({ queryKey: ['subscription-models', 'list'] })
            return value
        },
        refetchOnWindowFocus: false, retry: false, gcTime: 0,
    })
    const invalidate = () => {
        for (const key of ['key-editor-models', 'available-models', 'subscription-models']) {
            void client.invalidateQueries({ queryKey: [key] })
        }
    }
    const refresh = useMutation({
        mutationFn: () => subscriptionModelsApi.load(id, true),
        onSuccess: (value: ModelDirectory) => {
            client.setQueryData(queryKey, value)
            void client.invalidateQueries({ queryKey: ['subscription-models', 'list'] })
            for (const key of ['key-editor-models', 'available-models']) void client.invalidateQueries({ queryKey: [key] })
            if (!value.failure) toast.success('已同步 ' + (value.models?.length ?? 0) + ' 个模型')
        },
        onError: err => toast.error(errorMessage(err, '同步失败，保留上次结果')),
    })
    const save = useMutation({
        mutationFn: (models: string[]) => subscriptionModelsApi.save(id, models),
        onSuccess: () => {
            onClose()
            void client.invalidateQueries({ queryKey: ['providers'] })
            void client.invalidateQueries({ queryKey: ['oauth-providers'] })
            invalidate()
            toast.success('模型设置已保存')
        },
        onError: err => toast.error(errorMessage(err, '模型设置保存失败，请重试')),
    })
    const test = useMutation({
        mutationFn: (model: string) => subscriptionModelsApi.test(id, model),
        onSuccess: () => toast.success('验证成功，未更改开放范围'),
        onError: err => toast.error(errorMessage(err, '验证失败，请稍后重试')),
        onSettled: () => {
            setConfirm('')
            invalidate()
            void client.invalidateQueries({ queryKey: ['subscription-quotas'] })
        },
    })
    const data = directory.data
    const checked = selection ?? data?.fixed ?? []
    const dynamic = (mode ?? (data?.fixed?.length ? 'fixed' : 'dynamic')) === 'dynamic'
    const upstream = new Map((data?.models ?? []).map(m => [m.id, m]))
    const models = [...new Set([...upstream.keys(), ...(data?.fixed ?? []), ...extra, ...Object.keys(data?.checks ?? {}), ...(data?.candidates ?? [])])]
    const shown = models.filter(key => (key + ' ' + (upstream.get(key)?.displayName || '')).toLowerCase().includes(search.trim().toLowerCase()))
    const busy = refresh.isPending || test.isPending || save.isPending || directory.isFetching
    const add = () => {
        const ids = manual.split(/[,，\s]+/).filter(Boolean)
        if (ids.some(key => key.includes('*') || key.length > 255)) return toast.error('请填写完整模型 ID，不支持通配符')
        setExtra([...new Set([...extra, ...ids])])
        setSelection([...new Set([...checked, ...ids])])
        setMode('fixed')
        setManual('')
        setSearch('')
    }
    const copy = async (key: string) => {
        try {
            await navigator.clipboard.writeText(key)
            toast.success('模型 ID 已复制')
        } catch { toast.error('复制失败，请手动复制模型 ID') }
    }
    return (
        <Dialog open size="xl" title="订阅模型" description={name + ' · #' + id} onClose={onClose}
            closeDisabled={test.isPending || save.isPending} bodyClassName="space-y-3 pb-3 text-xs"
            footer={<>
                <span className="mr-auto text-xs text-tx-2">{dynamic ? '使用动态目录' : '已选 ' + checked.length + ' 个模型'}</span>
                <Button variant="plain" onClick={onClose} disabled={test.isPending || save.isPending}>关闭</Button>
                <Button onClick={() => save.mutate(dynamic ? [] : checked)}
                    disabled={busy || !data || mode == null || !!confirm || (!dynamic && !checked.length)}>保存设置</Button>
            </>}>
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-2 text-tx-2">
                    {data && <Badge variant="accent">{sourceNames[data.source]}</Badge>}
                    {data && <span>当前开放 {data.effective?.length ?? 0} 个</span>}
                    {data?.syncedAt && <span>上次同步 {formatDateTime(data.syncedAt)}</span>}
                </div>
                <Button variant="light" size="sm" disabled={busy || !!confirm}
                    onClick={() => refresh.mutate()}><RefreshCw className={busy ? 'animate-spin' : undefined} />刷新模型</Button>
            </div>
            {directory.isLoading && <p className="py-8 text-center text-tx-2">正在读取模型目录…</p>}
            {directory.isError && <p role="alert" className="text-err">模型目录读取失败，请检查渠道是否已启用并完成授权。</p>}
            {data && <>
                {data.failure && <div role="status" className="rounded-xl bg-warn-soft p-3 leading-relaxed text-warn">
                    {modelFailureText(data)}{data.retryAt && ' 可按需重试时间 ' + formatDateTime(data.retryAt)}
                </div>}
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <SegmentedControl ariaLabel="开放方式" size="sm" value={dynamic ? 'dynamic' : 'fixed'}
                        onChange={val => {
                            if (val === 'fixed' && selection == null && !data.fixed?.length) setSelection(data.effective ?? [])
                            setMode(val)
                        }} options={[{ value: 'dynamic', label: '动态获取' }, { value: 'fixed', label: '固定开放' }]} />
                    <SearchInput compact aria-label="搜索订阅模型" placeholder="搜索模型名称或 ID" value={search}
                        disabled={test.isPending} onChange={e => { setSearch(e.target.value); setConfirm('') }} onClear={() => setSearch('')} wrapperClassName="min-w-0 flex-1 sm:max-w-[260px]" />
                </div>
                <p className="leading-relaxed text-tx-2">
                    {dynamic ? '动态模式跟随上游目录。勾选或手动添加会切换为固定开放。' : '仅开放勾选的模型，分组和密钥限制继续生效。'}
                    预设仅供选择，实际权限以上游为准。
                </p>
                <div className="flex gap-2">
                    <Input compact aria-label="手动添加模型 ID" className="min-w-0 flex-1" value={manual} placeholder="手动添加模型 ID，多个用逗号分隔"
                        onChange={e => setManual(e.target.value)} disabled={busy || !!confirm} onKeyDown={e => { if (e.key === 'Enter' && manual.trim()) add() }} />
                    <Button variant="surface" disabled={!manual.trim() || busy} onClick={add}>添加</Button>
                </div>
                <div className="divide-y divide-line rounded-xl border border-line px-3">
                    {!shown.length && <p className="py-6 text-center text-tx-3">没有匹配的模型</p>}
                    {shown.map(key => {
                        const model = upstream.get(key)
                        const check = data.checks?.[key]
                        const isChecked = dynamic ? !!data.effective?.includes(key) : checked.includes(key)
                        const origin = model ? (data.failure || data.source === 'snapshot' ? '快照' : '已发现') : data.candidates?.includes(key) ? '预设' : '手动'
                        return <div key={key} className="py-2.5">
                            <div className="flex items-center gap-2">
                                <Checkbox ariaLabel={'开放 ' + key} checked={isChecked} disabled={busy}
                                    onCheckedChange={value => {
                                        const ids = dynamic ? data.effective ?? [] : checked
                                        setMode('fixed')
                                        setSelection(value ? [...ids, key] : ids.filter(item => item !== key))
                                    }} />
                                <div className="min-w-0 flex-1 space-y-1">
                                    <div className="flex flex-wrap items-center gap-1.5">
                                        <span className="break-all font-mono text-[12.5px] font-semibold text-tx">{key}</span>
                                        <Badge variant="neutral">{origin}</Badge>
                                        {check && <Badge title={formatDateTime(check.at)} variant={check.available ? 'ok' : 'err'}>
                                            {check.available ? '已验证' : '上游已拒绝'}
                                        </Badge>}
                                    </div>
                                    {model && <p className="break-words text-tx-2">
                                        {[model.displayName !== key && model.displayName,
                                            model.contextWindow && '上下文 ' + model.contextWindow.toLocaleString(),
                                            model.maxOutputTokens && '输出上限 ' + model.maxOutputTokens.toLocaleString(),
                                            model.reasoningLevels?.join(' / '), model.inputModalities?.join(' + '),
                                            model.parallelTools && '并行工具', model.searchTool && '搜索', model.applyPatch && '应用补丁'].filter(Boolean).join(' · ')}
                                    </p>}
                                </div>
                                <Button size="iconSm" variant="ghost" aria-label={'复制 ' + key} title="复制模型 ID" onClick={() => copy(key)}><Copy /></Button>
                                <Button variant="light" size="sm" disabled={busy || !!confirm || data.failure === 'auth'}
                                    onClick={() => setConfirm(key)}>验证</Button>
                            </div>
                            {confirm === key && <div className="mt-2 space-y-2 rounded-lg bg-warn-soft p-3">
                                <p className="leading-relaxed text-tx">将通过本渠道向 {key} 发送一条简短推理请求，会消耗上游订阅额度。验证不会自动开放模型。</p>
                                <div className="flex justify-end gap-2">
                                    <Button variant="surface" size="sm" disabled={test.isPending} onClick={() => setConfirm('')}>取消</Button>
                                    <Button size="sm" disabled={test.isPending} onClick={() => test.mutate(key)}>
                                        <Check />{test.isPending ? '验证中…' : '确认验证'}
                                    </Button>
                                </div>
                            </div>}
                        </div>
                    })}
                </div>
            </>}
        </Dialog>
    )
}
