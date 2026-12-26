import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Coins, Lock, Pencil, Trash2, Users as UsersIcon } from 'lucide-react'
import { toast } from 'sonner'

import { adminUserApi, schedulingApi } from '@/api'
import { ConcurrencyField, ConcurrencyMeter, ConcurrencyNotice } from '@/components/RequestConcurrency'
import { UserAccessDialog } from '@/components/GroupAccess'
import apiClient, { apiErrorMessage } from '@/api/client'
import type { ApiResponse, User, Wallet } from '@/types'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Card } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { Input, SearchInput } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const statusMeta: Record<User['status'], { label: string; variant: 'ok' | 'warn' | 'err' }> = {
    active: { label: '正常', variant: 'ok' },
    pending: { label: '待审核', variant: 'warn' },
    disabled: { label: '已禁用', variant: 'err' },
}

const dollars = new Intl.NumberFormat('en-US', {
    style: 'currency',
    currency: 'USD',
    minimumFractionDigits: 6,
    maximumFractionDigits: 6,
})

const TOP_UP_PRESETS = ['5', '10', '50', '100']

export function Users() {
    const queryClient = useQueryClient()
    const [search, setSearch] = useState('')
    const [statusFilter, setStatusFilter] = useState<'all' | User['status']>('all')

    const loads = useQuery({
        queryKey: ['request-loads', 'admin/users'],
        queryFn: ({ signal }) => schedulingApi.requestLoads('admin/users', signal),
        staleTime: 0, refetchInterval: 5000, retry: false,
    })
    const [maxConcurrency, setMaxConcurrency] = useState('0')
    const [editingUser, setEditingUser] = useState<User | null>(null)
    const [editForm, setEditForm] = useState<{ role: User['role']; status: User['status'] }>({
        role: 'user',
        status: 'active',
    })
    const [topUpUser, setTopUpUser] = useState<User | null>(null)
    const [topUpAmount, setTopUpAmount] = useState('10.0')
    const [deletingUser, setDeletingUser] = useState<User | null>(null)

    const { data: users = [], isLoading, isError, refetch } = useQuery({
        queryKey: ['users'],
        queryFn: adminUserApi.list,
    })

    const [grantUser, setGrantUser] = useState<User | null>(null)

    const topUpWallet = useQuery({
        queryKey: ['admin-user-wallet', topUpUser?.id],
        queryFn: async () => {
            const res = await apiClient.get<ApiResponse<Wallet>>(
                `/admin/users/${topUpUser!.id}/wallet`,
            )
            return res.data.data
        },
        enabled: !!topUpUser?.id,
        staleTime: 0,
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, ...data }: { id: number; role: string; status: string; maxConcurrency?: number }) =>
            adminUserApi.update(id, { email: '', ...data }),
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['users'] })
            queryClient.invalidateQueries({ queryKey: ['provider-groups'] })
            queryClient.invalidateQueries({ queryKey: ['request-loads'] })
            setEditingUser(null)
            toast.success('用户信息已更新')
        },
        onError: (error: unknown) => {
            toast.error(apiErrorMessage(error, '更新用户信息失败'))
        },
    })

    const deleteMutation = useMutation({
        mutationFn: adminUserApi.delete,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['users'] })
            queryClient.invalidateQueries({ queryKey: ['provider-groups'] })
            setDeletingUser(null)
            toast.success('用户已删除')
        },
        onError: () => {
            toast.error('删除用户失败')
        },
    })

    const topUpMutation = useMutation({
        mutationFn: (data: { id: number; amount: number }) =>
            adminUserApi.topUp(data.id, data.amount),
        onSuccess: () => {
            setTopUpUser(null)
            queryClient.invalidateQueries({ queryKey: ['admin-stats'] })
            queryClient.invalidateQueries({ queryKey: ['wallet-summary'] })
            queryClient.invalidateQueries({ queryKey: ['admin-user-wallet'] })
            toast.success('充值成功，用户余额已更新')
        },
        onError: (error: unknown) => {
            toast.error(apiErrorMessage(error, '充值失败，请检查金额后重试'))
        },
    })

    const openEdit = (user: User) => {
        setEditingUser(user)
        setMaxConcurrency(String(loads.data?.users[user.id]?.limit ?? user.maxConcurrency ?? 0))
        setEditForm({ role: user.role, status: user.status })
    }

    const handleEditSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (!editingUser || updateMutation.isPending) return
        updateMutation.mutate({
            id: editingUser.id,
            role: editForm.role,
            status: editForm.status,
            maxConcurrency: Number(maxConcurrency),
        })
    }

    const handleTopUpSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (!topUpUser || topUpMutation.isPending) return
        const amount = parseFloat(topUpAmount)
        if (!Number.isFinite(amount) || amount <= 0) {
            toast.error('请输入有效的正数金额')
            return
        }
        topUpMutation.mutate({ id: topUpUser.id, amount })
    }

    const counts = useMemo(() => {
        let active = 0
        let pending = 0
        let disabled = 0
        for (const u of users) {
            if (u.status === 'active') active += 1
            else if (u.status === 'pending') pending += 1
            else disabled += 1
        }
        return { active, pending, disabled }
    }, [users])

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return users.filter((u) => {
            if (statusFilter !== 'all' && u.status !== statusFilter) return false
            if (!q) return true
            return `${u.id} ${u.username} ${u.email}`.toLowerCase().includes(q)
        })
    }, [users, search, statusFilter])

    const parsedTopUp = parseFloat(topUpAmount)
    const validTopUp = Number.isFinite(parsedTopUp) && parsedTopUp >= 0.01

    const { listRef, rows: pageRows, pagination } = useListPage(filtered, [search, statusFilter])

    return (
        <div className="space-y-4">
            <PageHeader
                title="用户管理"
                description="管理用户权限与余额。并发和 RPM 每 5 秒刷新。"
            />

            <ConcurrencyNotice loads={loads.data} failed={loads.isError} />
            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <div className="list-toolbar">
                    <SegmentedControl
                        ariaLabel="按用户状态筛选"
                        value={statusFilter}
                        onChange={setStatusFilter}
                        options={[
                            { value: 'all', label: '全部', badge: users.length },
                            { value: 'active', label: '正常', badge: counts.active, badgeTone: 'ok' },
                            {
                                value: 'pending',
                                label: '待审核',
                                badge: counts.pending,
                                badgeTone: counts.pending > 0 ? 'warn' : 'neutral',
                            },
                            { value: 'disabled', label: '已禁用', badge: counts.disabled },
                        ]}
                    />
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder="搜索 ID、用户名或邮箱…"
                        wrapperClassName="w-full sm:w-64"
                    />
                </div>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <LoadError label="用户" retry={() => refetch()} />
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<UsersIcon className="h-5 w-5" />}
                        title={users.length ? '没有匹配的用户' : '暂无平台用户'}
                        action={!!users.length && <Button variant="light" onClick={() => { setSearch(''); setStatusFilter('all') }}>清除筛选</Button>}
                    />
                ) : (
                    <Table className="responsive-table users-table whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>用户</TableHead>
                                <TableHead>邮箱</TableHead>
                                <TableHead>角色</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead>总并发</TableHead>
                                <TableHead>RPM</TableHead>
                                <TableHead>注册日期</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {pageRows.map((u) => {
                                const st = statusMeta[u.status] ?? {
                                    label: u.status,
                                    variant: 'neutral' as const,
                                }
                                const userLoad = loads.data?.users[u.id]
                                return (
                                    <TableRow key={u.id}>
                                        <TableCell className="row-title">
                                            <div className="flex items-center gap-3">
                                                <Monogram
                                                    text={u.username}
                                                    tone={
                                                        u.role === 'admin'
                                                            ? 'accent'
                                                            : u.status === 'pending'
                                                                ? 'warn'
                                                                : 'ok'
                                                    }
                                                    dot={
                                                        u.status === 'active'
                                                            ? 'ok'
                                                            : u.status === 'pending'
                                                                ? 'warn'
                                                                : 'neutral'
                                                    }
                                                />
                                                <div>
                                                    <div className="font-semibold text-tx">
                                                        {u.username}
                                                    </div>
                                                    <div className="font-mono text-[11.5px] text-tx-3">
                                                        ID #{u.id}
                                                    </div>
                                                </div>
                                            </div>
                                        </TableCell>
                                        <TableCell className="user-email text-tx-2">
                                            {u.email || '—'}
                                        </TableCell>
                                        <TableCell>
                                            <Badge variant={u.role === 'admin' ? 'accent' : 'neutral'}>
                                                {u.role === 'admin' ? '管理员' : '普通用户'}
                                            </Badge>
                                            {u.restrictPublicGroups && <div className="mt-1 text-[11.5px] text-tx-3">仅指定分组</div>}
                                        </TableCell>
                                        <TableCell className="row-status">
                                            <Badge variant={st.variant} dot>
                                                {st.label}
                                            </Badge>
                                        </TableCell>
                                        <TableCell data-label="总并发">
                                            <ConcurrencyMeter load={loads.isError ? undefined : loads.data?.users[u.id]}
                                                configured={u.maxConcurrency ?? 0} enabled={loads.data?.enabled} />
                                        </TableCell>
                                        <TableCell className="font-mono text-[12.5px] text-tx-2 tabular-nums" data-label="RPM">
                                            {loads.isError || userLoad?.rpm == null
                                                ? '—'
                                                : userLoad.rpm.toLocaleString()}
                                        </TableCell>
                                        <TableCell className="font-mono text-[12.5px] text-tx-3 tabular-nums" data-label="注册日期">
                                            {new Date(u.createdAt).toLocaleDateString()}
                                        </TableCell>
                                        <TableCell className="row-actions text-right">
                                            <div className="inline-flex flex-wrap items-center justify-end gap-1.5">
                                                <Button
                                                    size="sm"
                                                    variant="plain"
                                                    onClick={() => {
                                                        setTopUpAmount('10.0')
                                                        setTopUpUser(u)
                                                    }}
                                                >
                                                    <Coins />
                                                    充值
                                                </Button>
                                                <Button size="sm" variant="plain" onClick={() => setGrantUser(u)}>
                                                    访问权限
                                                </Button>
                                                <Button
                                                    size="sm"
                                                    variant="light"
                                                    onClick={() => openEdit(u)}
                                                >
                                                    <Pencil />
                                                    编辑
                                                </Button>
                                                {u.id !== 1 ? (
                                                    <Button
                                                        size="iconSm"
                                                        variant="destructiveSoft"
                                                        aria-label={`删除 ${u.username}`}
                                                        onClick={() => setDeletingUser(u)}
                                                    >
                                                        <Trash2 />
                                                    </Button>
                                                ) : (
                                                    <span
                                                        title="系统初始管理员不可删除"
                                                        className="inline-flex h-7 w-7 items-center justify-center rounded-[8px] text-tx-3/50"
                                                    >
                                                        <Lock className="h-3.5 w-3.5" />
                                                    </span>
                                                )}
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

            {grantUser && <UserAccessDialog user={grantUser} onClose={() => setGrantUser(null)} />}

            {/* Edit User Role & Status */}
            <Dialog
                open={!!editingUser}
                onClose={() => setEditingUser(null)}
                closeDisabled={updateMutation.isPending}
                size="sm"
                title={editingUser ? `编辑用户 · ${editingUser.username}` : ''}
                description="设置账号角色、状态和所有密钥共享的并发上限。"
                footer={
                    <>
                        <Button
                            type="button"
                            variant="plain"
                            onClick={() => setEditingUser(null)}
                            disabled={updateMutation.isPending}
                        >
                            取消
                        </Button>
                        <Button
                            type="submit"
                            form="edit-user-form"
                            disabled={updateMutation.isPending}
                        >
                            {updateMutation.isPending ? '保存中…' : '保存更改'}
                        </Button>
                    </>
                }
            >
                <form id="edit-user-form" onSubmit={handleEditSubmit} className="space-y-4 pb-2">
                    <div className="space-y-1.5">
                        <Label>账号角色</Label>
                        <SegmentedControl
                            equal
                            size="form"
                            ariaLabel="账号角色"
                            value={editForm.role}
                            onChange={(role) => setEditForm((prev) => ({ ...prev, role }))}
                            options={[
                                { value: 'user', label: '普通用户' },
                                { value: 'admin', label: '管理员' },
                            ]}
                        />
                    </div>
                    <div className="space-y-1.5">
                        <Label>账号状态</Label>
                        <SegmentedControl
                            equal
                            size="form"
                            ariaLabel="账号状态"
                            value={editForm.status}
                            onChange={(status) => setEditForm((prev) => ({ ...prev, status }))}
                            options={[
                                { value: 'active', label: '正常' },
                                { value: 'pending', label: '待审核' },
                                { value: 'disabled', label: '已禁用' },
                            ]}
                        />
                    </div>
                    <ConcurrencyField id="user-max-concurrency" label="用户总并发上限"
                        value={maxConcurrency} onChange={setMaxConcurrency}
                        hint="跨密钥、分组和模型合计。降低上限不打断进行中的请求。" />
                    <ConcurrencyNotice loads={loads.data} failed={loads.isError} />
                </form>
            </Dialog>

            {/* Top Up Wallet */}
            <Dialog
                open={!!topUpUser}
                onClose={() => setTopUpUser(null)}
                closeDisabled={topUpMutation.isPending}
                size="sm"
                title={topUpUser ? `余额充值 · ${topUpUser.username}` : ''}
                description="充值金额将即时记入该用户的 USD 钱包余额。"
                footer={
                    <>
                        <Button
                            type="button"
                            variant="plain"
                            onClick={() => setTopUpUser(null)}
                            disabled={topUpMutation.isPending}
                        >
                            取消
                        </Button>
                        <Button
                            type="submit"
                            form="top-up-form"
                            disabled={topUpMutation.isPending || !validTopUp}
                        >
                            {topUpMutation.isPending ? '充值中…' : validTopUp ? `确认充值 $${parsedTopUp.toFixed(2)}` : '确认充值'}
                        </Button>
                    </>
                }
            >
                <form id="top-up-form" onSubmit={handleTopUpSubmit} className="space-y-4 pb-2">
                    <div className="grid grid-cols-2 gap-2.5 rounded-[14px] bg-surface-2 p-3.5">
                        <div>
                            <div className="text-[11.5px] text-tx-3">当前钱包余额</div>
                            <div className="mt-1 font-mono text-[15px] font-bold text-tx tabular-nums">
                                {topUpWallet.isLoading
                                    ? '读取中…'
                                    : topUpWallet.data
                                        ? dollars.format(topUpWallet.data.balance)
                                        : '—'}
                            </div>
                        </div>
                        <div>
                            <div className="text-[11.5px] text-tx-3">充值后预计</div>
                            <div className="mt-1 font-mono text-[15px] font-bold text-ok tabular-nums">
                                {topUpWallet.data && validTopUp
                                    ? dollars.format(topUpWallet.data.balance + parsedTopUp)
                                    : '—'}
                            </div>
                        </div>
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="topup-amount" required>
                            充值金额 (USD)
                        </Label>
                        <Input
                            id="topup-amount"
                            data-initial-focus
                            type="number"
                            className="font-mono text-[15px]"
                            step="0.01"
                            min="0.01"
                            value={topUpAmount}
                            onChange={(e) => setTopUpAmount(e.target.value)}
                            required
                        />
                    </div>

                    <div className="flex flex-wrap gap-2">
                        {TOP_UP_PRESETS.map((preset) => (
                            <Button
                                key={preset}
                                type="button"
                                size="sm"
                                aria-pressed={Number(topUpAmount) === Number(preset)}
                                variant={Number(topUpAmount) === Number(preset) ? 'light' : 'plain'}
                                onClick={() => setTopUpAmount(preset)}
                            >
                                {`+$${preset}`}
                            </Button>
                        ))}
                    </div>
                </form>
            </Dialog>

            <ConfirmDialog
                open={!!deletingUser}
                onClose={() => setDeletingUser(null)}
                onConfirm={() => deletingUser && deleteMutation.mutate(deletingUser.id)}
                loading={deleteMutation.isPending}
                destructive
                title="删除用户账号"
                confirmLabel="确认删除"
                description={
                    <>
                        确定要永久删除用户{' '}
                        <strong className="text-tx">{deletingUser?.username}</strong>{' '}
                        吗？此操作不可恢复。
                    </>
                }
            />
        </div>
    )
}
