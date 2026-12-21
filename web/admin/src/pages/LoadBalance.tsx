import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Pencil, Plus, Scale, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { loadBalanceApi } from '@/api'
import type { CreateLoadBalanceGroupRequest, LoadBalanceGroup } from '@/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const STRATEGIES: Array<{
    key: 'round-robin' | 'random' | 'weighted' | 'failover'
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
        desc: '优先使用主提供商，仅在超时或错误达到阈值时自动切换至备用渠道。',
    },
]

const initialForm: CreateLoadBalanceGroupRequest = {
    name: '',
    modelPattern: '',
    strategy: 'round-robin',
    enabled: true,
}

export function LoadBalance() {
    const queryClient = useQueryClient()
    const [modalOpen, setModalOpen] = useState(false)
    const [editingId, setEditingId] = useState<number | null>(null)
    const [formData, setFormData] = useState<CreateLoadBalanceGroupRequest>(initialForm)
    const [deletingGroup, setDeletingGroup] = useState<LoadBalanceGroup | null>(null)

    const { data: groups = [], isLoading } = useQuery({
        queryKey: ['load-balance-groups'],
        queryFn: loadBalanceApi.listGroups,
    })

    const closeModal = () => {
        setModalOpen(false)
        setEditingId(null)
        setFormData(initialForm)
    }

    const createMutation = useMutation({
        mutationFn: loadBalanceApi.createGroup,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['load-balance-groups'] })
            toast.success('负载均衡组已创建')
            closeModal()
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.error || err.response?.data?.msg
                : undefined
            toast.error(msg || '创建负载均衡组失败')
        },
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: number; data: CreateLoadBalanceGroupRequest }) =>
            loadBalanceApi.updateGroup(id, data),
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['load-balance-groups'] })
            toast.success('负载均衡组已更新')
            closeModal()
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.error || err.response?.data?.msg
                : undefined
            toast.error(msg || '更新负载均衡组失败')
        },
    })

    const deleteMutation = useMutation({
        mutationFn: loadBalanceApi.deleteGroup,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['load-balance-groups'] })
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
            name: group.name,
            modelPattern: group.modelPattern,
            strategy: group.strategy,
            enabled: group.enabled,
        })
        setModalOpen(true)
    }

    const saving = createMutation.isPending || updateMutation.isPending

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (saving || !formData.name.trim() || !formData.modelPattern.trim()) return
        if (editingId) {
            updateMutation.mutate({ id: editingId, data: formData })
        } else {
            createMutation.mutate(formData)
        }
    }

    return (
        <div className="space-y-5">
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

            <Card className="overflow-hidden">
                <CardHeader className="flex-row items-center justify-between space-y-0 border-b border-line py-4">
                    <div className="flex items-center gap-2">
                        <CardTitle>负载均衡组</CardTitle>
                        <Badge variant="neutral">{groups.length}</Badge>
                    </div>
                </CardHeader>

                {isLoading ? (
                    <LoadingState />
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
                    <Table className="whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                <TableHead>模型模式</TableHead>
                                <TableHead>调度策略</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {groups.map((group) => (
                                <TableRow key={group.id}>
                                    <TableCell className="font-semibold text-tx">
                                        {group.name}
                                    </TableCell>
                                    <TableCell className="font-mono text-[13px] text-tx-2">
                                        {group.modelPattern}
                                    </TableCell>
                                    <TableCell>
                                        <Badge variant="accent" className="font-mono">
                                            {group.strategy}
                                        </Badge>
                                    </TableCell>
                                    <TableCell>
                                        <Badge variant={group.enabled ? 'ok' : 'err'} dot>
                                            {group.enabled ? '启用' : '禁用'}
                                        </Badge>
                                    </TableCell>
                                    <TableCell className="text-right">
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
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle>调度策略说明</CardTitle>
                </CardHeader>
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
            </Card>

            <Dialog
                open={modalOpen}
                onClose={closeModal}
                closeDisabled={saving}
                size="md"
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
                                saving || !formData.name.trim() || !formData.modelPattern.trim()
                            }
                        >
                            {saving ? '保存中…' : editingId ? '保存修改' : '创建策略组'}
                        </Button>
                    </>
                }
            >
                <form id="load-balance-form" onSubmit={handleSubmit} className="space-y-4 pb-2">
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
                        <SegmentedControl
                            equal
                            size="form"
                            ariaLabel="调度策略"
                            value={formData.strategy}
                            onChange={(strategy) => setFormData((prev) => ({ ...prev, strategy }))}
                            options={STRATEGIES.map((s) => ({ value: s.key, label: s.name }))}
                        />
                    </div>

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
