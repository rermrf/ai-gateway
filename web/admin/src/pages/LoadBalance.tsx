import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Pencil, Plus, Scale, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { loadBalanceApi, providerGroupApi, providerApi, schedulingApi } from '@/api'
import { ConcurrencyGroups } from '@/components/ConcurrencyGroups'
import { PoolSettings } from '@/components/PoolSettings'
import type { CreateLoadBalanceGroupRequest, LoadBalanceGroup } from '@/types'
import { GroupScope } from '@/components/GroupPicker'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input, SearchInput, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const STRATEGIES: Array<{
    key: 'round-robin' | 'random' | 'weighted' | 'failover' | 'least-utilization' | 'least-connections' | 'least-usage'
    name: string
    tone: 'accent' | 'ok' | 'warn' | 'err' | 'neutral'
    desc: string
}> = [
    {
        key: 'round-robin',
        name: '轮询调度',
        tone: 'accent',
        desc: '按顺序均匀轮流分配请求到组内每个可用提供商，适合均等规格渠道。',
    },
    {
        key: 'random',
        name: '随机调度',
        tone: 'neutral',
        desc: '每次请求从健康提供商池中随机选取一个节点，开销极低。',
    },
    {
        key: 'weighted',
        name: '加权调度',
        tone: 'ok',
        desc: '按各提供商预设权重比例分发流量，适合不同配额或速率限制的上游。',
    },
    {
        key: 'failover',
        name: '故障转移',
        tone: 'warn',
        desc: '按优先级选择可用渠道，主渠道满载或不可用时尝试备用渠道。',
    },
    {
        key: 'least-usage',
        name: '最低近期用量',
        tone: 'accent',
        desc: '综合最近 5 小时和 1 小时的加权用量及当前并发使用率。成员权重越大，可分担的用量越多。',
    },
    {
        key: 'least-connections',
        name: '最小并发',
        tone: 'accent',
        desc: '优先选择当前推理请求数最少的渠道，相同时轮询。',
    },
    {
        key: 'least-utilization',
        name: '最低使用率',
        tone: 'ok',
        desc: '比较渠道与共享组中较高的并发使用率，优先选择占用比例更低的渠道。',
    },
]

const initialForm: CreateLoadBalanceGroupRequest = {
    providerGroupId: 0,
    inheritProviders: false,
    name: '',
    modelPattern: '',
    strategy: 'round-robin',
    enabled: true,
    stickyEnabled: true,
    stickyScope: '',
    stickyMaxLifetime: -1,
    stickyTTL: 0,
    stickyMode: '',
    members: [],
}

export function LoadBalance() {
    const queryClient = useQueryClient()
    const [search, setSearch] = useState('')
    const [strategy, setStrategy] = useState('')
    const [modalOpen, setModalOpen] = useState(false)
    const [editingId, setEditingId] = useState<number | null>(null)
    const [formData, setFormData] = useState<CreateLoadBalanceGroupRequest>(initialForm)
    const [deletingGroup, setDeletingGroup] = useState<LoadBalanceGroup | null>(null)

    const { data: groups = [], isLoading, isError, refetch } = useQuery({
        queryKey: ['load-balance-groups'],
        queryFn: loadBalanceApi.listGroups,
    })

    const scopes = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const { data: providers = [] } = useQuery({
        queryKey: ['providers'],
        queryFn: providerApi.list,
    })

    const { data: preferences, isError: preferencesError } = useQuery({
        queryKey: ['scheduler-settings'],
        queryFn: schedulingApi.preferences,
    })

    const query = search.trim().toLowerCase()
    const filtered = groups.filter(group => {
        if (strategy && group.strategy !== strategy) return false
        const scope = group.providerGroupId ? scopes.data?.find(g => g.id === group.providerGroupId)?.name : '全局'
        return !query || [group.name, group.modelPattern, scope, ...(group.members ?? []).map(m => m.providerName)]
            .join(' ').toLowerCase().includes(query)
    })
    const scope = scopes.data?.find(g => g.id === formData.providerGroupId)
    const scopedProviders = formData.providerGroupId ? providers.filter(p => scope?.providerIds?.includes(p.id)) : providers
    const scopeReady = scopes.isSuccess && (!formData.providerGroupId || !!scope)

    const closeModal = () => {
        setModalOpen(false)
        setEditingId(null)
        setFormData(initialForm)
    }

    const refreshRoutes = () => {
        for (const key of ['load-balance-groups', 'key-editor-models', 'available-models']) {
            queryClient.invalidateQueries({ queryKey: [key] })
        }
    }

    const createMutation = useMutation({
        mutationFn: loadBalanceApi.createGroup,
        onSuccess: () => {
            refreshRoutes()
            toast.success('负载均衡组已创建')
            closeModal()
        },
        onError: (err: unknown) => {
            toast.error(apiErrorMessage(err, '创建负载均衡组失败'))
        },
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: number; data: CreateLoadBalanceGroupRequest }) =>
            loadBalanceApi.updateGroup(id, data),
        onSuccess: () => {
            refreshRoutes()
            toast.success('负载均衡组已更新')
            closeModal()
        },
        onError: (err: unknown) => {
            toast.error(apiErrorMessage(err, '更新负载均衡组失败'))
        },
    })

    const deleteMutation = useMutation({
        mutationFn: loadBalanceApi.deleteGroup,
        onSuccess: () => {
            refreshRoutes()
            toast.success('负载均衡组已删除')
            setDeletingGroup(null)
        },
        onError: () => {
            toast.error('删除失败，请稍后重试')
        },
    })

    const openCreate = () => {
        setEditingId(null)
        setFormData(initialForm)
        setModalOpen(true)
    }

    const openEdit = (group: LoadBalanceGroup) => {
        setEditingId(group.id)
        setFormData({
            providerGroupId: group.providerGroupId ?? 0,
            inheritProviders: group.inheritProviders ?? false,
            name: group.name,
            modelPattern: group.modelPattern,
            strategy: group.strategy,
            enabled: group.enabled,
            stickyEnabled: group.stickyEnabled,
            stickyScope: group.stickyScope ?? '',
            stickyMaxLifetime: group.stickyMaxLifetime ?? -1,
            stickyTTL: group.stickyTTL,
            stickyMode: group.stickyMode,
            members: group.members ?? [],
        })
        setModalOpen(true)
    }

    const saving = createMutation.isPending || updateMutation.isPending

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (saving || !scopeReady || (!formData.inheritProviders && !formData.members.length) || !formData.name.trim() || !formData.modelPattern.trim()) return
        if (editingId) {
            updateMutation.mutate({ id: editingId, data: formData })
        } else {
            createMutation.mutate(formData)
        }
    }

    const { listRef, rows: pageRows, pagination } = useListPage(filtered, [search, strategy])

    return (
        <div className="space-y-4">
            <PageHeader
                title="负载均衡"
                description="管理多渠道流量分发与高可用故障转移策略组。"
                actions={
                    <Button onClick={openCreate}>
                        <Plus />
                        新建策略组
                    </Button>
                }
            />

            <Card className="flex flex-wrap items-center justify-between gap-3 px-5 py-4">
                <div className="space-y-1">
                    <div className="flex items-center gap-2 text-[14px] font-semibold">
                        粘性会话
                        <Badge variant={preferences?.enabled ? 'ok' : 'neutral'}>
                            {preferencesError ? '全局状态不可用' : !preferences ? '读取中' : preferences.enabled ? '全局已开启' : '全局已关闭'}
                        </Badge>
                    </div>
                    <p className="text-[12px] text-tx-2">
                        {groups.filter(g => g.stickyEnabled && g.enabled).length} 个启用的策略组已勾选粘性。编辑策略组可单独调整。
                    </p>
                </div>
                <Button asChild variant="surface" size="sm">
                    <Link to="/settings?tab=scheduler">粘性会话设置</Link>
                </Button>
            </Card>
            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <CardHeader className="flex-row flex-wrap items-center justify-between gap-2 space-y-0 border-b border-line py-3.5">
                    <div className="flex items-center gap-2">
                        <CardTitle>负载均衡组</CardTitle>
                        <Badge variant="neutral">{filtered.length} / {groups.length}</Badge>
                    </div>
                    <div className="flex min-w-0 flex-[1_1_21rem] gap-2 sm:max-w-md">
                        <div className="w-32 shrink-0">
                            <Select compact value={strategy} aria-label="按调度策略筛选" onChange={e => setStrategy(e.target.value)}>
                                <option value="">全部策略</option>
                                {STRATEGIES.map(({ key, name }) => <option key={key} value={key}>{name}</option>)}
                            </Select>
                        </div>
                        <SearchInput compact wrapperClassName="flex-1" value={search} onChange={e => setSearch(e.target.value)}
                            onClear={() => setSearch('')} placeholder="搜索策略组、分组、模型或渠道…" />
                    </div>
                </CardHeader>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <LoadError label="负载均衡组" retry={() => refetch()} />
                ) : groups.length > 0 && !filtered.length ? (
                    <EmptyState icon={<Scale />} title="没有匹配的策略组"
                        action={<Button variant="light" onClick={() => { setSearch(''); setStrategy('') }}>清除筛选</Button>} />
                ) : groups.length === 0 ? (
                    <EmptyState
                        icon={<Scale className="h-5 w-5" />}
                        title="暂无负载均衡组"
                        description="当您配置了多个同模型上游渠道时，可通过负载均衡组实现流量分摊与自动容灾。"
                        action={
                            <Button onClick={openCreate}>
                                <Plus />
                                新建策略组
                            </Button>
                        }
                    />
                ) : (
                    <Table className="responsive-table loadbalance-table whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                <TableHead>模型模式</TableHead>
                                <TableHead>调度策略</TableHead>
                                <TableHead>成员 / 粘性会话</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {pageRows.map((group) => (
                                <TableRow key={group.id}>
                                    <TableCell className="row-title font-semibold text-tx">
                                        {group.name}
                                        <div className="text-[12px] font-normal text-tx-2">
                                            {group.providerGroupId ? scopes.data?.find(g => g.id === group.providerGroupId)?.name ?? '分组不可用' : '全局'}
                                        </div>
                                    </TableCell>
                                    <TableCell className="font-mono text-[13px] text-tx-2" data-label="模型模式">
                                        {group.modelPattern}
                                    </TableCell>
                                    <TableCell data-label="调度策略">
                                        <Badge variant="accent" className="font-mono">
                                            {STRATEGIES.find(s => s.key === group.strategy)?.name ?? group.strategy}
                                        </Badge>
                                    </TableCell>
                                    <TableCell data-label="成员与会话">
                                        <div className="max-w-[200px] truncate" title={group.members?.map(m => m.providerName).join('、')}>
                                            {group.inheritProviders ? '自动继承组内渠道' : (group.members?.length ?? 0) + ' 个渠道'}
                                        </div>
                                        <div className="text-[12px] text-tx-2">
                                            {group.stickyEnabled
                                                ? `${group.stickyMode === 'strict' ? '严格' : group.stickyMode === 'soft' ? '软粘性' : '全局模式'} · ${group.stickyTTL ? group.stickyTTL + ' 秒' : '默认时长'}`
                                                : '未启用粘性'}
                                        </div>
                                    </TableCell>
                                    <TableCell className="row-status">
                                        <Badge variant={group.enabled ? 'ok' : 'err'} dot>
                                            {group.enabled ? '启用' : '禁用'}
                                        </Badge>
                                    </TableCell>
                                    <TableCell className="row-actions text-right">
                                        <div className="inline-flex items-center gap-1.5">
                                            <Button
                                                size="sm"
                                                variant="light"
                                                onClick={() => openEdit(group)}
                                            >
                                                <Pencil />
                                                编辑
                                            </Button>
                                            <Button
                                                size="iconSm"
                                                variant="destructiveSoft"
                                                aria-label={`删除 ${group.name}`}
                                                onClick={() => setDeletingGroup(group)}
                                                disabled={deleteMutation.isPending}
                                            >
                                                <Trash2 />
                                            </Button>
                                        </div>
                                    </TableCell>
                                </TableRow>
                            ))}
                        </TableBody>
                    </Table>
                )}
                <Pagination {...pagination} />
            </Card>

            <ConcurrencyGroups providers={providers} />
            <Card>
                <details>
                    <summary className="cursor-pointer px-5 py-4 text-sm font-semibold hover:text-acc">调度策略说明</summary>
                    <CardContent className="grid gap-3 sm:grid-cols-2">
                        {STRATEGIES.map((item) => (
                            <div
                                key={item.key}
                                className="space-y-1.5 rounded-[14px] bg-surface-2 p-4"
                            >
                                <div className="flex items-center gap-2">
                                    <span className="text-[13.5px] font-semibold text-tx">
                                        {item.name}
                                    </span>
                                    <Badge variant={item.tone} className="font-mono">
                                        {item.key}
                                    </Badge>
                                </div>
                                <p className="text-[12.5px] leading-relaxed text-tx-2">{item.desc}</p>
                            </div>
                        ))}
                    </CardContent>
                </details>
            </Card>

            <Dialog
                open={modalOpen}
                onClose={closeModal}
                closeDisabled={saving}
                size="lg"
                title={editingId ? '编辑负载均衡组' : '新建负载均衡组'}
                description="为匹配的模型配置多上游调度与容灾策略。"
                footer={
                    <>
                        <Button type="button" variant="plain" onClick={closeModal} disabled={saving}>
                            取消
                        </Button>
                        <Button
                            type="submit"
                            form="load-balance-form"
                            disabled={
                                saving || !scopeReady || (!formData.inheritProviders && !formData.members.length) || !formData.name.trim() || !formData.modelPattern.trim()
                            }
                        >
                            {saving ? '保存中…' : editingId ? '保存修改' : '创建策略组'}
                        </Button>
                    </>
                }
            >
                <form id="load-balance-form" onSubmit={handleSubmit} className="space-y-4 pb-2">
                    {scopes.isError && <p role="alert" className="text-warn">供应商分组读取失败，请刷新重试。</p>}
                    <GroupScope groups={scopes.data ?? []} value={formData.providerGroupId}
                        onChange={providerGroupId => setFormData({ ...formData, providerGroupId, members: [], inheritProviders: false })} />
                    <div className="grid gap-4 sm:grid-cols-2">
                        <div className="space-y-1.5">
                            <Label htmlFor="lb-name" required>
                                策略组名称
                            </Label>
                            <Input
                                id="lb-name"
                                value={formData.name}
                                onChange={(e) =>
                                    setFormData((prev) => ({ ...prev, name: e.target.value }))
                                }
                                placeholder="例如：gpt4-pool"
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="lb-pattern" required>
                                模型匹配模式
                            </Label>
                            <Input
                                id="lb-pattern"
                                className="font-mono"
                                value={formData.modelPattern}
                                onChange={(e) =>
                                    setFormData((prev) => ({
                                        ...prev,
                                        modelPattern: e.target.value,
                                    }))
                                }
                                placeholder="gpt-4* 或 claude-*"
                                required
                            />
                        </div>
                    </div>

                    <div className="space-y-1.5">
                        <Label>调度策略</Label>
                        <Select id="strategy" aria-label="调度策略" value={formData.strategy}
                            onChange={e => setFormData({ ...formData, strategy: e.target.value })}>
                            {STRATEGIES.map(s => <option key={s.key} value={s.key}>{s.name}</option>)}
                        </Select>
                        <p className="text-[12px] text-tx-2">{STRATEGIES.find(s => s.key === formData.strategy)?.desc}</p>
                    </div>
                    {!!formData.providerGroupId && <Switch label="自动继承组内支持该模型的渠道"
                        checked={!!formData.inheritProviders}
                        onCheckedChange={inheritProviders => setFormData({ ...formData, inheritProviders, members: [] })} />}
                    <PoolSettings form={formData} onChange={setFormData} providers={scopedProviders} preferences={preferences} />

                    <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                        <div>
                            <div className="text-[13px] font-semibold text-tx">启用策略组</div>
                            <div className="text-[11.5px] text-tx-2">
                                启用后匹配该模式的请求将按所选策略分发
                            </div>
                        </div>
                        <Switch
                            checked={formData.enabled ?? true}
                            onCheckedChange={(enabled) =>
                                setFormData((prev) => ({ ...prev, enabled }))
                            }
                            ariaLabel="启用策略组"
                        />
                    </div>
                </form>
            </Dialog>

            <ConfirmDialog
                open={!!deletingGroup}
                onClose={() => setDeletingGroup(null)}
                onConfirm={() => deletingGroup && deleteMutation.mutate(deletingGroup.id)}
                loading={deleteMutation.isPending}
                destructive
                title="删除负载均衡组"
                confirmLabel="确认删除"
                description={
                    <>
                        确定删除负载均衡组{' '}
                        <strong className="text-tx">{deletingGroup?.name}</strong> 吗？
                    </>
                }
            />
        </div>
    )
}
