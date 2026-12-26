import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { GitBranch, Pencil, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { providerGroupApi, providerApi, routingRuleApi } from '@/api'
import type { RoutingRule, CreateRoutingRuleRequest } from '@/types'
import { GroupScope } from '@/components/GroupPicker'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Card } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, PageHeader } from '@/components/ui/empty-state'
import { Input, SearchInput, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const ruleTypeMeta: Record<string, { label: string; variant: 'accent' | 'ok' | 'warn' }> = {
    exact: { label: '精确匹配', variant: 'accent' },
    prefix: { label: '前缀匹配', variant: 'ok' },
    wildcard: { label: '通配符', variant: 'warn' },
}

const initialForm: CreateRoutingRuleRequest = {
    providerGroupId: 0,
    ruleType: 'exact',
    pattern: '',
    providerName: '',
    actualModel: '',
    priority: 0,
    enabled: true,
}

export function RoutingRules() {
    const queryClient = useQueryClient()
    const [modalOpen, setModalOpen] = useState(false)
    const [editingId, setEditingId] = useState<number | null>(null)
    const [deletingRule, setDeletingRule] = useState<RoutingRule | null>(null)
    const [typeFilter, setTypeFilter] = useState<'all' | 'exact' | 'prefix' | 'wildcard'>('all')
    const [search, setSearch] = useState('')
    const [formData, setFormData] = useState<CreateRoutingRuleRequest>(initialForm)

    const { data: rules = [], isLoading, isError, refetch } = useQuery({
        queryKey: ['routing-rules'],
        queryFn: routingRuleApi.list,
    })

    const scopes = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const { data: providers = [] } = useQuery({
        queryKey: ['providers'],
        queryFn: providerApi.list,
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
        for (const key of ['routing-rules', 'key-editor-models', 'available-models']) {
            queryClient.invalidateQueries({ queryKey: [key] })
        }
    }

    const createMutation = useMutation({
        mutationFn: routingRuleApi.create,
        onSuccess: () => {
            refreshRoutes()
            toast.success('路由规则已添加')
            closeModal()
        },
        onError: (err: unknown) => {
            toast.error(apiErrorMessage(err, '添加路由规则失败'))
        },
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: number; data: CreateRoutingRuleRequest }) =>
            routingRuleApi.update(id, data),
        onSuccess: () => {
            refreshRoutes()
            toast.success('路由规则已更新')
            closeModal()
        },
        onError: (err: unknown) => {
            toast.error(apiErrorMessage(err, '更新路由规则失败'))
        },
    })

    const deleteMutation = useMutation({
        mutationFn: routingRuleApi.delete,
        onSuccess: () => {
            refreshRoutes()
            toast.success('路由规则已删除')
            setDeletingRule(null)
        },
        onError: () => {
            toast.error('删除失败，请稍后重试')
        },
    })

    const openCreate = () => {
        setEditingId(null)
        setFormData({
            ...initialForm,
            providerName: providers[0]?.name ?? '',
        })
        setModalOpen(true)
    }

    const openEdit = (rule: RoutingRule) => {
        setEditingId(rule.id)
        setFormData({
            providerGroupId: rule.providerGroupId ?? 0,
            ruleType: rule.ruleType,
            pattern: rule.pattern,
            providerName: rule.providerName,
            actualModel: rule.actualModel || '',
            priority: rule.priority,
            enabled: rule.enabled,
        })
        setModalOpen(true)
    }

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return rules.filter((r) => {
            if (typeFilter !== 'all' && r.ruleType !== typeFilter) return false
            if (!q) return true
            const group = r.providerGroupId ? scopes.data?.find(g => g.id === r.providerGroupId)?.name : '全局'
            return [r.pattern, r.providerName, r.actualModel, group].join(' ').toLowerCase().includes(q)
        })
    }, [rules, scopes.data, typeFilter, search])

    const saving = createMutation.isPending || updateMutation.isPending
    const hasConfiguredProviders = !!formData.providerGroupId || providers.length > 0
    const providerKnown = scopedProviders.some((p) => p.name === formData.providerName)

    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (saving || !scopeReady || (formData.providerGroupId && !providerKnown)) return
        if (editingId) {
            updateMutation.mutate({ id: editingId, data: formData })
        } else {
            createMutation.mutate(formData)
        }
    }

    const { listRef, rows: pageRows, pagination } = useListPage(filtered, [search, typeFilter])

    return (
        <div className="space-y-4">
            <PageHeader
                title="路由规则"
                description="按模型名称匹配模式将请求定向路由到指定上游渠道，支持模型别名改写。"
                actions={
                    <Button onClick={openCreate}>
                        <Plus />
                        添加规则
                    </Button>
                }
            />

            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <div className="list-toolbar">
                    <SegmentedControl
                        ariaLabel="按匹配类型筛选"
                        value={typeFilter}
                        onChange={setTypeFilter}
                        options={[
                            { value: 'all', label: '全部', badge: rules.length },
                            {
                                value: 'exact',
                                label: '精确',
                                badge: rules.filter((r) => r.ruleType === 'exact').length,
                            },
                            {
                                value: 'prefix',
                                label: '前缀',
                                badge: rules.filter((r) => r.ruleType === 'prefix').length,
                            },
                            {
                                value: 'wildcard',
                                label: '通配符',
                                badge: rules.filter((r) => r.ruleType === 'wildcard').length,
                            },
                        ]}
                    />
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder="搜索模式、分组、渠道或模型…"
                        wrapperClassName="w-full sm:w-64"
                    />
                </div>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <LoadError label="路由规则" retry={() => refetch()} />
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<GitBranch className="h-5 w-5" />}
                        title={rules.length ? '没有匹配的路由规则' : '暂无路由规则'}
                        description={
                            rules.length
                                ? '尝试清空搜索或切换筛选条件。'
                                : '创建规则将特定模型请求路由至指定上游渠道。'
                        }
                        action={
                            rules.length ? (
                                <Button variant="light" onClick={() => { setSearch(''); setTypeFilter('all') }}>清除筛选</Button>
                            ) : (
                                <Button onClick={openCreate}>
                                    <Plus />
                                    添加规则
                                </Button>
                            )
                        }
                    />
                ) : (
                    <Table className="responsive-table routingrules-table whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>规则类型</TableHead>
                                <TableHead>匹配模式</TableHead>
                                <TableHead>目标提供商</TableHead>
                                <TableHead>映射实际模型</TableHead>
                                <TableHead className="text-right">优先级</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {pageRows.map((rule) => {
                                const meta = ruleTypeMeta[rule.ruleType] ?? {
                                    label: rule.ruleType,
                                    variant: 'neutral' as const,
                                }
                                return (
                                    <TableRow key={rule.id}>
                                        <TableCell>
                                            <Badge variant={meta.variant}>{meta.label}</Badge>
                                        </TableCell>
                                        <TableCell className="row-title font-mono text-[13px] font-semibold text-tx">
                                            {rule.pattern}
                                        <div className="text-[12px] font-normal text-tx-2">
                                            {rule.providerGroupId ? scopes.data?.find(g => g.id === rule.providerGroupId)?.name ?? '分组不可用' : '全局'}
                                        </div>
                                        </TableCell>
                                        <TableCell className="font-medium text-tx" data-label="目标提供商">
                                            {rule.providerName}
                                        </TableCell>
                                        <TableCell className="font-mono text-[12.5px] text-tx-2" data-label="映射实际模型">
                                            {rule.ruleType === 'exact' && rule.actualModel ? rule.actualModel : '保持原模型名'}
                                        </TableCell>
                                        <TableCell className="text-right font-mono tabular-nums text-tx-2" data-label="优先级">
                                            {rule.priority}
                                        </TableCell>
                                        <TableCell className="row-status">
                                            <Badge variant={rule.enabled ? 'ok' : 'err'} dot>
                                                {rule.enabled ? '启用' : '禁用'}
                                            </Badge>
                                        </TableCell>
                                        <TableCell className="row-actions text-right">
                                            <div className="inline-flex flex-wrap items-center justify-end gap-1.5">
                                                <Button
                                                    size="sm"
                                                    variant="light"
                                                    onClick={() => openEdit(rule)}
                                                >
                                                    <Pencil />
                                                    编辑
                                                </Button>
                                                <Button
                                                    size="iconSm"
                                                    variant="destructiveSoft"
                                                    aria-label={`删除规则 ${rule.pattern}`}
                                                    onClick={() => setDeletingRule(rule)}
                                                    disabled={deleteMutation.isPending}
                                                >
                                                    <Trash2 />
                                                </Button>
                                            </div>
                                        </TableCell>
                                    </TableRow>
                                )
                            })}
                        </TableBody>
                    </Table>
                )}
                <Pagination {...pagination} />
            </Card>

            <Dialog
                open={modalOpen}
                onClose={closeModal}
                closeDisabled={saving}
                size="md"
                title={editingId ? '编辑路由规则' : '添加路由规则'}
                description="匹配命中后将按优先级转发至指定提供商，可选改写上游模型名。"
                footer={
                    <>
                        <Button type="button" variant="plain" onClick={closeModal} disabled={saving}>
                            取消
                        </Button>
                        <Button
                            type="submit"
                            form="routing-rule-form"
                            disabled={
                                saving ||
                                !scopeReady || (!!formData.providerGroupId && !providerKnown) ||
                                !formData.pattern.trim() ||
                                !formData.providerName.trim()
                            }
                        >
                            {saving ? '保存中…' : editingId ? '保存修改' : '保存规则'}
                        </Button>
                    </>
                }
            >
                <form id="routing-rule-form" onSubmit={handleSubmit} className="space-y-4 pb-2">
                    {scopes.isError && <p role="alert" className="text-warn">供应商分组读取失败，请刷新重试。</p>}
                    <GroupScope groups={scopes.data ?? []} value={formData.providerGroupId}
                        onChange={providerGroupId => setFormData({ ...formData, providerGroupId, providerName: '' })} />
                    <div className="space-y-1.5">
                        <Label>匹配类型</Label>
                        <SegmentedControl
                            equal
                            size="form"
                            ariaLabel="匹配类型"
                            value={formData.ruleType}
                            onChange={(ruleType) =>
                                setFormData((prev) => ({ ...prev, ruleType }))
                            }
                            options={[
                                { value: 'exact', label: '精确匹配' },
                                { value: 'prefix', label: '前缀匹配' },
                                { value: 'wildcard', label: '通配符' },
                            ]}
                        />
                    </div>

                    <div className="grid gap-4 sm:grid-cols-2">
                        <div className="space-y-1.5">
                            <Label htmlFor="rule-pattern" required>
                                匹配模式
                            </Label>
                            <Input
                                id="rule-pattern"
                                data-initial-focus
                                className="font-mono"
                                value={formData.pattern}
                                onChange={(e) =>
                                    setFormData((prev) => ({ ...prev, pattern: e.target.value }))
                                }
                                placeholder="gpt-4 或 deepseek-*"
                                required
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="rule-provider" required>
                                目标提供商
                            </Label>
                            {hasConfiguredProviders ? (
                                <Select
                                    id="rule-provider"
                                    value={formData.providerName}
                                    onChange={(e) =>
                                        setFormData((prev) => ({
                                            ...prev,
                                            providerName: e.target.value,
                                        }))
                                    }
                                    required
                                >
                                    <option value="" disabled>
                                        请选择提供商
                                    </option>
                                    {!providerKnown && formData.providerName && (
                                        <option value={formData.providerName}>
                                            {formData.providerName}{formData.providerGroupId ? '（不在组内）' : '（自定义）'}
                                        </option>
                                    )}
                                    {scopedProviders.map((p) => (
                                        <option key={p.id} value={p.name}>
                                            {p.name} ({p.type})
                                        </option>
                                    ))}
                                </Select>
                            ) : (
                                <Input
                                    id="rule-provider"
                                    value={formData.providerName}
                                    onChange={(e) =>
                                        setFormData((prev) => ({
                                            ...prev,
                                            providerName: e.target.value,
                                        }))
                                    }
                                    placeholder="请先配置提供商或输入名称"
                                    required
                                />
                            )}
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="rule-model">实际模型（精确匹配时可改写）</Label>
                            <Input
                                id="rule-model"
                                disabled={formData.ruleType !== 'exact'}
                                className="font-mono"
                                value={formData.actualModel}
                                onChange={(e) =>
                                    setFormData((prev) => ({
                                        ...prev,
                                        actualModel: e.target.value,
                                    }))
                                }
                                placeholder="留空则沿用请求模型"
                            />
                        </div>
                        <div className="space-y-1.5">
                            <Label htmlFor="rule-priority">优先级</Label>
                            <Input
                                id="rule-priority"
                                type="number"
                                className="font-mono"
                                value={formData.priority ?? 0}
                                onChange={(e) =>
                                    setFormData((prev) => ({
                                        ...prev,
                                        priority: parseInt(e.target.value, 10) || 0,
                                    }))
                                }
                            />
                        </div>
                    </div>

                    <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                        <div>
                            <div className="text-[13px] font-semibold text-tx">启用规则</div>
                            <div className="text-[11.5px] text-tx-2">
                                创建后立即生效参与网关路由决策
                            </div>
                        </div>
                        <Switch
                            checked={formData.enabled ?? true}
                            onCheckedChange={(enabled) =>
                                setFormData((prev) => ({ ...prev, enabled }))
                            }
                            ariaLabel="启用规则"
                        />
                    </div>
                </form>
            </Dialog>

            <ConfirmDialog
                open={!!deletingRule}
                onClose={() => setDeletingRule(null)}
                onConfirm={() => deletingRule && deleteMutation.mutate(deletingRule.id)}
                loading={deleteMutation.isPending}
                destructive
                title="删除路由规则"
                confirmLabel="确认删除"
                description={
                    <>
                        确定删除匹配规则{' '}
                        <strong className="font-mono text-tx">{deletingRule?.pattern}</strong> 吗？
                    </>
                }
            />
        </div>
    )
}
