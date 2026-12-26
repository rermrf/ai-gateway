import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Layers, Pencil, Plus, Trash2 } from 'lucide-react'
import { Link } from 'react-router-dom'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { providerApi, providerGroupApi, schedulingApi } from '@/api'
import { GroupPriceEditor, MultiplierBadge } from '@/components/GroupPricing'
import { cacheRate } from '@/lib/cacheUsage'
import { percent } from '@/lib/monitoring'
import { billedUSD } from '@/lib/pricing'
import { GroupUsersDialog } from '@/components/GroupAccess'
import { GroupPicker } from '@/components/GroupPicker'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input, SearchInput, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import type { GroupAccessMode, ProviderGroup } from '@/types'

const blank: ProviderGroup = {
    id: 0,
    name: '',
    description: '',
    enabled: true,
    isDefault: false,
    priceMultiplier: 1,
    maxConcurrency: 0,
    allowedModels: [],
    providerIds: [],
    accessMode: 'public',
}

function showError(error: unknown) {
    toast.error(apiErrorMessage(error, '分组操作失败，请重试'))
}

export function ProviderGroups() {
    const client = useQueryClient()
    const [access, setAccess] = useState<'all' | GroupAccessMode>('all')
    const [search, setSearch] = useState('')
    const [draft, setDraft] = useState<ProviderGroup | null>(null)
    const [rawMultiplier, setRawMultiplier] = useState('1')
    const number = Number(rawMultiplier)
    const multiplier =
        /^(?:\d+\.?\d{0,6}|\.\d{1,6})$/.test(rawMultiplier) && number >= 0.000001 && number <= 100
            ? number
            : undefined
    const [models, setModels] = useState('')
    const [removing, setRemoving] = useState<ProviderGroup | null>(null)
    const groups = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const providers = useQuery({ queryKey: ['providers'], queryFn: providerApi.list })
    const [managing, setManaging] = useState<ProviderGroup | null>(null)
    const loads = useQuery({
        queryKey: ['provider-group-loads'],
        queryFn: providerGroupApi.loads,
        refetchInterval: 5000,
        retry: false,
    })
    const channels = useQuery({
        queryKey: ['channel-loads'],
        queryFn: schedulingApi.loads,
        refetchInterval: 5000,
        retry: false,
    })
    const refresh = () => {
        for (const name of [
            'provider-groups',
            'my-provider-groups',
            'provider-group-loads',
            'group-users',
            'group-access',
            'available-models',
            'key-editor-models',
            'providers',
        ]) {
            client.invalidateQueries({ queryKey: [name] })
        }
    }
    const original = groups.data?.find((g) => g.id === draft?.id)
    const save = useMutation({
        mutationFn: providerGroupApi.save,
        onSuccess: (saved, previous) => {
            refresh()
            setDraft(null)
            toast.success('供应商分组已保存')
            if (saved.accessMode === 'exclusive' && (!previous.id || original?.accessMode === 'public'))
                setManaging(saved)
        },
        onError: showError,
    })
    const remove = useMutation({
        mutationFn: providerGroupApi.remove,
        onSuccess: () => {
            refresh()
            setRemoving(null)
            toast.success('分组已删除')
        },
        onError: showError,
    })
    const edit = (group: ProviderGroup) => {
        setDraft({ ...group, providerIds: undefined })
        setRawMultiplier(String(group.priceMultiplier ?? 1))
        setModels(group.allowedModels?.join('\n') ?? '')
    }
    const query = search.trim().toLowerCase()
    const channelsById = new Map(providers.data?.map(p => [p.id, p]))
    const visible = (groups.data ?? []).filter(g => {
        if (access !== 'all' && g.accessMode !== access) return false
        return !query || [g.name, g.description, ...(g.allowedModels ?? []), ...(g.providerIds ?? []).map(id => channelsById.get(id)?.name)]
            .join(' ').toLowerCase().includes(query)
    })
    const ready = providers.isSuccess && groups.isSuccess
    return (
        <div className="space-y-4">
            <PageHeader
                title="供应商分组"
                description="公开组自动开放给未受限用户，专属组按用户授权。每把密钥使用一个分组。"
                actions={
                    <Button onClick={() => edit(blank)} disabled={!ready}>
                        <Plus />
                        新建分组
                    </Button>
                }
            />
            <Card className="list-toolbar">
                <SegmentedControl ariaLabel="分组访问方式" value={access} onChange={setAccess} options={[
                    { value: 'all', label: '全部', badge: groups.data?.length },
                    { value: 'public', label: '公开' }, { value: 'exclusive', label: '专属' },
                ]} />
                <SearchInput
                    compact
                    value={search}
                    placeholder="搜索分组、渠道或模型白名单…"
                    onChange={(e) => setSearch(e.target.value)}
                    onClear={() => setSearch('')}
                    wrapperClassName="flex-[1_1_15rem] sm:max-w-sm"
                />
                <Button asChild size="sm" variant="surface">
                    <Link to="/load-balance">配置组内负载均衡</Link>
                </Button>
            </Card>
            {groups.isLoading && <LoadingState />}
            {(groups.isError || providers.isError) && (
                <LoadError label="分组或成员" retry={() => { groups.refetch(); providers.refetch() }} />
            )}
            {loads.isError && (
                <p className="text-[13px] text-warn">Redis 调度数据不可用，已隐藏实时并发和用量。</p>
            )}
            <div className="group-cards grid items-start gap-4">
                {visible.map((g) => {
                    const load = loads.isError ? undefined : loads.data?.[g.id]
                    const usage = load?.recent?.fiveHours
                    const members = (g.providerIds ?? []).map(id => channelsById.get(id)).filter(p => p != null)
                    return (
                        <Card key={g.id} className="min-w-0 space-y-3 p-4 sm:p-5">
                            <div className="flex items-start justify-between gap-3">
                                <div className="min-w-0">
                                    <div className="flex flex-wrap items-center gap-2">
                                        <Layers className="size-4 text-acc" />
                                        <h2 className="truncate text-[16px] font-semibold">{g.name}</h2>
                                        <span className="font-mono text-[12px] text-tx-3">#{g.id}</span>
                                        <Badge variant={g.accessMode === 'public' ? 'secondary' : 'accent'}>
                                            {g.accessMode === 'public' ? '公开' : '专属'}
                                        </Badge>
                                        <MultiplierBadge value={g.priceMultiplier} />
                                        {g.isDefault && <Badge variant="accent">默认</Badge>}
                                        <Badge variant={g.enabled ? 'ok' : 'neutral'} dot>
                                            {g.enabled ? '已启用' : '已停用'}
                                        </Badge>
                                    </div>
                                    <p className="mt-1 break-words text-[12px] text-tx-2">
                                        {g.description || '未填写描述'}
                                    </p>
                                </div>
                                <div className="flex shrink-0 gap-1">
                                    <Button
                                        size="sm"
                                        variant="light"
                                        disabled={!ready}
                                        onClick={() => edit(g)}
                                    >
                                        <Pencil />
                                        编辑
                                    </Button>
                                    <Button
                                        size="iconSm"
                                        variant="destructiveSoft"
                                        aria-label={`删除${g.name}`}
                                        disabled={g.isDefault || !!g.keyCount}
                                        onClick={() => setRemoving(g)}
                                    >
                                        <Trash2 />
                                    </Button>
                                </div>
                            </div>
                            <div className="grid grid-cols-2 gap-3 rounded-[12px] sm:grid-cols-4 bg-surface-2 px-3 py-3 text-[12px] text-tx-2">
                                {[
                                    ['健康渠道', `${load?.available ?? '—'}/${g.providerIds?.length ?? 0}`],
                                    g.accessMode === 'exclusive'
                                        ? ['授权用户', g.userCount ?? 0]
                                        : ['访问方式', '自动开放'],
                                    ['密钥', g.keyCount ?? 0],
                                    ['并发', `${load?.inFlight ?? '—'}/${g.maxConcurrency || '不限'}`],
                                ].map(([title, value]) => (
                                    <div key={title}>
                                        {title}
                                        <div className="mt-1 text-[15px] font-semibold text-tx tabular-nums">
                                            {value}
                                        </div>
                                    </div>
                                ))}
                            </div>
                            <div className="flex flex-wrap items-center justify-between gap-2 text-[12.5px] text-tx-2">
                                <span>
                                    近 5 小时 ·{' '}
                                    {usage
                                        ? `${usage.requests} 次 · ${(usage.input + usage.cached + usage.output).toLocaleString()} Token`
                                        : '暂无快照'}
                                </span>
                                {usage?.cost != null && (
                                    <span>
                                        实际消费{' '}
                                        <strong className="font-mono text-[14px] text-tx">
                                            {billedUSD.format(usage.cost)}
                                        </strong>
                                    </span>
                                )}
                            </div>
                            {load?.recent && (
                                <details className="text-[12px] text-tx-2">
                                    <summary className="cursor-pointer text-acc">查看用量明细</summary>
                                    <div className="mt-2 overflow-x-auto">
                                        <table className="w-full whitespace-nowrap text-right tabular-nums">
                                            <thead>
                                                <tr>
                                                    {[
                                                        '时段',
                                                        '请求',
                                                        '总输入',
                                                        '缓存读取',
                                                        '命中率',
                                                        '输出',
                                                        '实际消费',
                                                    ].map((v) => (
                                                        <th className="px-1 py-1 font-medium" key={v}>
                                                            {v}
                                                        </th>
                                                    ))}
                                                </tr>
                                            </thead>
                                            <tbody>
                                                {(
                                                    [
                                                        ['近 1 小时', load.recent.hour],
                                                        ['近 5 小时', load.recent.fiveHours],
                                                        ['近 24 小时', load.recent.day],
                                                    ] as const
                                                ).map(([period, totals]) => (
                                                    <tr key={period}>
                                                        <td className="p-1">{period}</td>
                                                        {[
                                                            totals.requests,
                                                            totals.input + totals.cached,
                                                            totals.cached,
                                                            percent(cacheRate(totals)),
                                                            totals.output,
                                                        ].map((v, i) => (
                                                            <td className="p-1" key={i}>
                                                                {v.toLocaleString()}
                                                            </td>
                                                        ))}
                                                        <td className="p-1 font-mono">
                                                            {totals.cost == null
                                                                ? '—'
                                                                : billedUSD.format(totals.cost)}
                                                        </td>
                                                    </tr>
                                                ))}
                                            </tbody>
                                        </table>
                                    </div>
                                </details>
                            )}
                            <p
                                className="truncate text-[13px] text-tx-2"
                                title={g.allowedModels?.join('、')}
                            >
                                模型 · {g.allowedModels?.join('、') || '组内可用模型'}
                            </p>
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                {g.enabled && (
                                    <Link
                                        className="text-[12.5px] font-medium text-acc hover:underline"
                                        to={'/model-rates?providerGroupId=' + g.id}
                                    >
                                        查看本组模型与费率
                                    </Link>
                                )}
                                {g.accessMode === 'exclusive' && (
                                    <Button variant="light" size="sm" onClick={() => setManaging(g)}>
                                        管理授权用户
                                    </Button>
                                )}
                            </div>
                            <details className="text-[13px]">
                                <summary className="cursor-pointer text-acc">
                                    查看渠道状态（{members.length}）
                                </summary>
                                <div className="mt-2 max-h-48 divide-y divide-line overflow-y-auto">
                                    {members.map((p) => {
                                        const stat = channels.isError ? undefined : channels.data?.[p.id]
                                        const state = !p.enabled
                                            ? '已停用'
                                            : !stat
                                              ? '暂无状态'
                                              : stat.health.isolated
                                                ? '已隔离'
                                                : stat.health.cooldownUntil
                                                  ? '冷却中'
                                                  : `并发 ${stat.inFlight}/${stat.limit || '不限'}`
                                        return (
                                            <div key={p.id} className="flex justify-between gap-3 py-2">
                                                <span className="truncate">{p.name}</span>
                                                <span className="shrink-0 text-tx-2">{state}</span>
                                            </div>
                                        )
                                    })}
                                </div>
                            </details>
                        </Card>
                    )
                })}
            </div>
            {!groups.isLoading && !groups.isError && !visible.length && (
                <EmptyState icon={<Layers />} title={groups.data?.length ? '没有匹配的分组' : '暂无供应商分组'}
                    action={groups.data?.length ? <Button variant="light" onClick={() => { setSearch(''); setAccess('all') }}>清除筛选</Button>
                        : <Button disabled={!ready} onClick={() => edit(blank)}>新建分组</Button>} />
            )}
            {managing && <GroupUsersDialog group={managing} onClose={() => setManaging(null)} />}
            <Dialog
                open={!!draft}
                title={draft?.id ? '编辑供应商分组' : '新建供应商分组'}
                size="lg"
                onClose={() => setDraft(null)}
                closeDisabled={save.isPending}
                footer={
                    <Button
                        type="submit"
                        form="provider-group-editor"
                        disabled={!ready || !multiplier || save.isPending || !draft?.name.trim()}
                    >
                        {draft?.accessMode === 'exclusive' && !draft.id ? '创建并授权' : '保存分组'}
                    </Button>
                }
            >
                {draft && (
                    <form
                        id="provider-group-editor"
                        className="space-y-4 pb-3"
                        onSubmit={(e) => {
                            e.preventDefault()
                            if (ready && multiplier && !save.isPending)
                                save.mutate({
                                    ...draft,
                                    priceMultiplier: multiplier,
                                    allowedModels: models
                                        .split(/[,，\n]/)
                                        .map((v) => v.trim())
                                        .filter(Boolean),
                                })
                        }}
                    >
                        <div className="grid gap-3 sm:grid-cols-2">
                            <div className="space-y-1">
                                <Label htmlFor="group-name">分组名称</Label>
                                <Input
                                    id="group-name"
                                    required
                                    maxLength={64}
                                    value={draft.name}
                                    onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                                />
                            </div>
                            <div className="space-y-1">
                                <Label htmlFor="group-max">分组并发上限（0 不限）</Label>
                                <Input
                                    id="group-max"
                                    type="number"
                                    required
                                    min={0}
                                    max={1000000}
                                    value={draft.maxConcurrency}
                                    onChange={(e) =>
                                        setDraft({ ...draft, maxConcurrency: Number(e.target.value) })
                                    }
                                />
                            </div>
                        </div>
                        <Input
                            aria-label="分组描述"
                            placeholder="分组描述（可选）"
                            maxLength={255}
                            value={draft.description}
                            onChange={(e) => setDraft({ ...draft, description: e.target.value })}
                        />
                        <section className="space-y-2">
                            <Label>访问类型</Label>
                            <SegmentedControl<GroupAccessMode>
                                ariaLabel="访问类型"
                                size="form"
                                equal
                                value={draft.accessMode}
                                options={[
                                    { value: 'public', label: '公开分组' },
                                    {
                                        value: 'exclusive',
                                        label: '专属分组',
                                        disabled: !!original?.isDefault,
                                    },
                                ]}
                                onChange={(accessMode) =>
                                    setDraft({
                                        ...draft,
                                        accessMode,
                                        isDefault: accessMode === 'public' && draft.isDefault,
                                    })
                                }
                            />
                            <p className="text-[12px] text-tx-2">
                                {draft.accessMode === 'public'
                                    ? '所有未受限的正常账号都可使用。例外情况在用户管理的「访问权限」中设置。'
                                    : '只有明确授权的用户可使用。保存后可在分组卡片中管理授权用户。'}
                                {original?.isDefault && ' 请先指定其他默认组，再更改访问类型。'}
                            </p>
                            {original && original.accessMode !== draft.accessMode && (
                                <p
                                    role="alert"
                                    className="rounded-[10px] bg-warn-soft px-3 py-2 text-[12px] text-warn"
                                >
                                    {draft.accessMode === 'public'
                                        ? '保存后，所有未受限用户都能使用本组渠道和价格。'
                                        : '保存后，未被明确授权的用户将失去访问权限，现有密钥不会自动换组。'}
                                </p>
                            )}
                        </section>
                        <div className="flex flex-wrap gap-5">
                            <Switch
                                label="启用分组"
                                disabled={draft.isDefault}
                                checked={draft.enabled}
                                onCheckedChange={(enabled) => setDraft({ ...draft, enabled })}
                            />
                            <Switch
                                label="创建密钥时默认选择"
                                checked={draft.isDefault}
                                disabled={!!original?.isDefault || draft.accessMode !== 'public'}
                                onCheckedChange={(isDefault) =>
                                    setDraft({ ...draft, isDefault, enabled: isDefault || draft.enabled })
                                }
                            />
                        </div>
                        <GroupPriceEditor
                            draft={draft}
                            raw={rawMultiplier}
                            value={multiplier}
                            onChange={setRawMultiplier}
                        />
                        <GroupPicker
                            title="成员渠道"
                            items={(providers.data ?? []).map((p) => ({ id: p.id, label: p.name }))}
                            selected={
                                draft.providerIds ??
                                groups.data?.find((g) => g.id === draft.id)?.providerIds ??
                                []
                            }
                            onChange={(providerIds) => setDraft({ ...draft, providerIds })}
                        />
                        <div className="space-y-1">
                            <Label htmlFor="group-models">允许的模型或别名（每行一个）</Label>
                            <Textarea
                                id="group-models"
                                placeholder="留空允许所有组内可用模型"
                                value={models}
                                onChange={(e) => setModels(e.target.value)}
                            />
                        </div>
                        <p className="text-[12px] text-tx-2">
                            停用分组或撤销授权后，对应密钥将无法发起新请求。更换默认组只影响新建密钥的默认选择。
                        </p>
                    </form>
                )}
            </Dialog>
            <ConfirmDialog
                open={!!removing}
                title="删除供应商分组"
                description={`确认删除「${removing?.name}」及其授权关系？渠道本身将保留。`}
                destructive
                loading={remove.isPending}
                onClose={() => setRemoving(null)}
                onConfirm={() => removing && remove.mutate(removing.id)}
            />
        </div>
    )
}
