import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { ArrowUpRight, Save } from 'lucide-react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'

import { loadBalanceApi, schedulingApi } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { LoadingState } from '@/components/ui/empty-state'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { SchedulerPreferences } from '@/types'

const flags = [
    ['prefix', '多渠道前缀路由', '同时匹配多条前缀规则时，优先沿用同一渠道。'],
    [
        'promptCacheKey',
        '使用 prompt_cache_key 兜底',
        '缺少会话标识时使用请求中的缓存键。多个会话可能共用缓存键。',
    ],
    ['apiKeyFallback', '使用 API Key 兜底', '其他标识均缺失时，将同一网关密钥对同一模型的请求绑定到一起。'],
] as const

export function SchedulerSettings() {
    const client = useQueryClient()
    const [draft, setDraft] = useState<SchedulerPreferences | null>(null)
    const settings = useQuery({
        queryKey: ['scheduler-settings'],
        queryFn: schedulingApi.preferences,
        staleTime: 0,
    })
    const groups = useQuery({
        queryKey: ['load-balance-groups'],
        queryFn: loadBalanceApi.listGroups,
        staleTime: 0,
    })
    const redis = useQuery({
        queryKey: ['channel-loads'],
        queryFn: schedulingApi.loads,
        retry: false,
        refetchInterval: 15000,
    })
    const toggle = useMutation({
        mutationFn: schedulingApi.setSticky,
        onSuccess: async () => {
            await client.invalidateQueries({ queryKey: ['load-balance-groups'] })
            toast.success('策略组粘性设置已更新')
        },
        onError: (err: unknown) => {
            toast.error((isAxiosError<{ msg: string }>(err) && err.response?.data?.msg) || '更新策略组失败')
        },
    })
    const save = useMutation({
        mutationFn: schedulingApi.updatePreferences,
        onSuccess: (value) => {
            client.setQueryData(['scheduler-settings'], value)
            client.invalidateQueries({ queryKey: ['subscription-quotas'] })
            client.invalidateQueries({ queryKey: ['provider-group-loads'] })
            client.invalidateQueries({ queryKey: ['channel-loads'] })
            setDraft(null)
            toast.success('粘性会话与调度设置已保存')
        },
        onError: (err: unknown) => {
            toast.error(
                (isAxiosError<{ msg: string }>(err) && err.response?.data?.msg) || '保存失败，请重试',
            )
        },
    })
    if (settings.isLoading) return <LoadingState />
    const form = draft ?? settings.data
    if (!form)
        return (
            <Card className="p-5 text-[13px]">
                无法读取调度配置，请确认网关已更新。
                <Button variant="plain" onClick={() => settings.refetch()}>
                    重新加载
                </Button>
            </Card>
        )
    const set = (patch: Partial<SchedulerPreferences>) => setDraft({ ...form, ...patch })
    const active = groups.data?.filter((g) => g.enabled && g.stickyEnabled).length
    const valid = form.inputWeight + form.outputWeight + form.cachedWeight > 0
    return (
        <form
            className="space-y-4"
            onSubmit={(event) => {
                event.preventDefault()
                if (valid && draft && !save.isPending) save.mutate(form)
            }}
        >
            <fieldset className="min-w-0 space-y-4" disabled={save.isPending}>
                <Card>
                    <CardHeader className="border-b border-line">
                        <div className="flex flex-wrap items-center justify-between gap-3">
                            <CardTitle>粘性会话与调度</CardTitle>
                            <Badge
                                variant={redis.isError ? 'warn' : redis.isLoading ? 'neutral' : 'ok'}
                                dot
                            >
                                {redis.isError
                                    ? 'Redis 不可用'
                                    : redis.isLoading
                                      ? '检查 Redis'
                                      : 'Redis 已连接'}
                            </Badge>
                        </div>
                        <CardDescription>
                            适用于 API Key 和 OAuth 渠道。保存后对新请求生效，策略组可以单独覆盖默认值。
                        </CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-5 pt-5">
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <Label>全局启用粘性会话</Label>
                                <p className="mt-1 text-[12px] text-tx-2">
                                    关闭后跳过普通会话绑定，历史响应仍使用原渠道。
                                </p>
                            </div>
                            <Switch
                                checked={form.enabled}
                                ariaLabel="全局启用粘性会话"
                                onCheckedChange={(enabled) => set({ enabled })}
                            />
                        </div>
                        <div className="rounded-[12px] bg-surface-2 px-4 py-3 text-[13px]">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <span className="font-semibold">
                                    {active === undefined
                                        ? '按策略组开启粘性'
                                        : active
                                          ? `${active} 个启用的策略组已勾选粘性`
                                          : '还没有启用粘性的策略组'}
                                </span>
                                <Button asChild variant="surface" size="sm">
                                    <Link to="/load-balance">
                                        管理策略组
                                        <ArrowUpRight />
                                    </Link>
                                </Button>
                            </div>
                            {groups.isError && <p className="text-err">无法读取策略组，请稍后重试。</p>}
                            {groups.data?.length ? (
                                <>
                                    <p className="my-2 text-[12px] text-tx-2">
                                        组开关单独保存，立即生效。全局开关和策略组都启用时才会绑定。
                                    </p>
                                    <div className="max-h-56 divide-y divide-line overflow-y-auto">
                                        {groups.data.map((group) => (
                                            <div
                                                key={group.id}
                                                className="flex items-center justify-between gap-3 py-2"
                                            >
                                                <div className="min-w-0">
                                                    <div className="truncate">
                                                        {group.name} · {group.modelPattern}
                                                    </div>
                                                    <div className="text-[12px] text-tx-2">
                                                        {!group.enabled && '策略组已停用 · '}
                                                        {group.stickyMode === 'strict'
                                                            ? '严格粘性'
                                                            : group.stickyMode === 'soft'
                                                              ? '软粘性'
                                                              : '继承全局模式'}
                                                        {group.stickyMaxLifetime != null &&
                                                            (group.stickyMaxLifetime
                                                                ? ` · 最长 ${group.stickyMaxLifetime} 秒`
                                                                : ' · 时长不限')}
                                                    </div>
                                                </div>
                                                <Switch
                                                    ariaLabel={`${group.name} 粘性会话`}
                                                    checked={group.stickyEnabled}
                                                    disabled={toggle.isPending || save.isPending}
                                                    onCheckedChange={(enabled) =>
                                                        toggle.mutate({ id: group.id, enabled })
                                                    }
                                                />
                                            </div>
                                        ))}
                                    </div>
                                </>
                            ) : null}
                        </div>
                        {redis.isError && (
                            <p className="text-[13px] text-warn">
                                Redis 不可用时，粘性会话暂时失效，受并发限制的渠道无法接收新请求。
                            </p>
                        )}
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="scheduler-scope">默认绑定粒度</Label>
                                <Select
                                    id="scheduler-scope"
                                    value={form.scope}
                                    onChange={(e) => set({ scope: e.target.value })}
                                >
                                    <option value="session">会话 · 主线程与子任务共享</option>
                                    <option value="thread">线程 · 子任务独立调度</option>
                                    <option value="api_key">网关 API Key · 同模型共享</option>
                                </Select>
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="scheduler-mode">原渠道满载时</Label>
                                <Select
                                    id="scheduler-mode"
                                    value={form.mode}
                                    onChange={(e) => set({ mode: e.target.value })}
                                >
                                    <option value="soft">软粘性 · 临时借用其他渠道</option>
                                    <option value="strict">严格粘性 · 返回 429</option>
                                </Select>
                            </div>
                            {(['ttl', 'maxLifetime'] as const).map((key) => (
                                <div className="space-y-1.5" key={key}>
                                    <Label htmlFor={key}>
                                        {key === 'ttl' ? '空闲过期时间' : '最大绑定时长'}（秒）
                                    </Label>
                                    <Input
                                        id={key}
                                        required
                                        type="number"
                                        min={key === 'ttl' ? 1 : 0}
                                        max={key === 'ttl' ? 604800 : 2592000}
                                        value={form[key]}
                                        onChange={(e) => set({ [key]: Number(e.target.value) })}
                                    />
                                    <p className="text-[12px] text-tx-2">
                                        {form[key]
                                            ? `约 ${Number((form[key] / 60).toFixed(2))} 分钟。`
                                            : ''}
                                        {key === 'ttl'
                                            ? '请求成功后续期。'
                                            : '填 0 不限。到期后重新选路，不中断推理。'}
                                    </p>
                                </div>
                            ))}
                        </div>
                        <p className="text-[12px] text-tx-2">
                            Codex 默认读取 session-id。线程模式优先读取 thread-id，缺失时回退到会话标识。
                        </p>
                        {flags.map(([key, title, hint]) => (
                            <div key={key} className="flex items-center justify-between gap-4">
                                <div>
                                    <Label>{title}</Label>
                                    <p className="mt-1 text-[12px] text-tx-2">{hint}</p>
                                </div>
                                <Switch
                                    checked={form[key]}
                                    ariaLabel={title}
                                    onCheckedChange={(checked) => set({ [key]: checked })}
                                />
                            </div>
                        ))}
                    </CardContent>
                </Card>
                <Card>
                    <CardHeader>
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <CardTitle>订阅额度</CardTitle>
                            <Button variant="surface" size="sm" asChild>
                                <Link to="/oauth-credentials">
                                    查看凭据与额度
                                    <ArrowUpRight />
                                </Link>
                            </Button>
                        </div>
                        <CardDescription>
                            从 Codex 和 Claude 返回的额度信息识别 5 小时和 7
                            天窗口。历史读数仅供查看，不参与调度。
                        </CardDescription>
                    </CardHeader>
                    <CardContent className="space-y-4">
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <div className="text-[13px] font-medium">按订阅额度调度</div>
                                <p className="mt-1 text-[12px] text-tx-2">
                                    用量达到 90% 时减少新会话，耗尽后暂停分配。关闭后仅展示额度。
                                </p>
                            </div>
                            <Switch
                                ariaLabel="按订阅额度调度"
                                checked={!form.quotaMonitorOnly}
                                onCheckedChange={(enabled) => set({ quotaMonitorOnly: !enabled })}
                            />
                        </div>
                        <div className="flex items-center justify-between gap-4">
                            <div>
                                <div className="text-[13px] font-medium">定时查询额度</div>
                                <p className="mt-1 text-[12px] text-tx-2">
                                    每 5 分钟按需查询官方订阅。关闭后，打开凭据页仍会补查缺失或已重置的额度。自定义地址只采集响应头。
                                </p>
                            </div>
                            <Switch
                                ariaLabel="定时查询额度"
                                checked={!!form.quotaAutoRefresh}
                                onCheckedChange={(quotaAutoRefresh) => set({ quotaAutoRefresh })}
                            />
                        </div>
                    </CardContent>
                </Card>
                <Card>
                    <CardHeader>
                        <CardTitle>最低近期用量</CardTitle>
                        <CardDescription>
                            在负载均衡组选择此策略。最近 5 小时用量占 50%，最近 1 小时占 30%，并发使用率占
                            20%。以下权重仅影响调度，不改变计费。
                        </CardDescription>
                    </CardHeader>
                    <CardContent className="grid gap-4 sm:grid-cols-3">
                        {(
                            [
                                ['inputWeight', '普通输入'],
                                ['cachedWeight', '缓存读取'],
                                ['outputWeight', '输出'],
                            ] as const
                        ).map(([key, label]) => (
                            <div key={key} className="space-y-1.5">
                                <Label htmlFor={key}>{label}权重</Label>
                                <Input
                                    id={key}
                                    type="number"
                                    required
                                    min={0}
                                    max={100}
                                    step="any"
                                    value={form[key]}
                                    onChange={(e) => set({ [key]: Number(e.target.value) })}
                                />
                            </div>
                        ))}
                    </CardContent>
                    {!valid && <p className="px-5 pb-4 text-[13px] text-err">至少一项权重应大于 0。</p>}
                </Card>
            </fieldset>
            <div className="flex justify-end gap-2">
                <Button
                    variant="plain"
                    type="button"
                    disabled={!draft || save.isPending}
                    onClick={() => setDraft(null)}
                >
                    撤销修改
                </Button>
                <Button type="submit" disabled={!draft || !valid || save.isPending || toggle.isPending}>
                    <Save />
                    {save.isPending ? '保存中…' : '保存设置'}
                </Button>
            </div>
        </form>
    )
}
