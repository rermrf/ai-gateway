import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { CheckCircle2, Copy, History, Key, Pencil, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { apiKeyApi, adminApiKeyApi, adminUserApi, providerGroupApi, schedulingApi } from '@/api'
import type { APIKey } from '@/types'
import { GroupPriceNotice, MultiplierBadge } from '@/components/GroupPricing'
import { billedUSD, factor } from '@/lib/pricing'
import { AdminKeyLimit, ConcurrencyMeter, ConcurrencyNotice } from '@/components/RequestConcurrency'
import { ApiKeyEditor } from '@/components/ApiKeyEditor'
import { useAuth } from '@/contexts/AuthContext'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Pagination } from '@/components/ui/pagination'
import { useListPage } from '@/lib/useListPage'
import { Card } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { EmptyState, LoadError, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { SearchInput, Select } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

interface ApiKeysProps {
    mode?: 'user' | 'admin'
}

export function ApiKeys({ mode = 'user' }: ApiKeysProps) {
    const isAdmin = mode === 'admin'
    const queryClient = useQueryClient()
    const { user } = useAuth()
    const [params, setParams] = useSearchParams()
    const creating = !isAdmin && params.get('create') === '1'
    const newGroup = !isAdmin && Number(params.get('newGroup')) > 0 ? Number(params.get('newGroup')) : undefined
    const [editor, setEditor] = useState<APIKey | 'new' | null>(null)
    const closeEditor = () => {
        setEditor(null)
        if (newGroup || creating) {
            const next = new URLSearchParams(params)
            next.delete('newGroup')
            next.delete('create')
            setParams(next, { replace: true })
        }
    }
    const [limiting, setLimiting] = useState<APIKey | null>(null)
    const loadScope = isAdmin ? 'admin/api-keys' : 'user/api-keys'
    const loads = useQuery({
        queryKey: ['request-loads', loadScope, user?.id],
        queryFn: ({ signal }) => schedulingApi.requestLoads(loadScope, signal),
        staleTime: 0, refetchInterval: 5000, retry: false,
    })
    const userLoad = user && !loads.isError ? loads.data?.users[user.id] : undefined
    const [newKey, setNewKey] = useState<string | null>(null)
    const [deletingKey, setDeletingKey] = useState<APIKey | null>(null)
    const [search, setSearch] = useState('')
    const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all')

    const { data: keys = [], isLoading, isError, refetch } = useQuery({
        queryKey: ['api-keys', mode, user?.id],
        queryFn: isAdmin ? adminApiKeyApi.list : apiKeyApi.list,
        staleTime: 0,
    })

    const allGroups = useQuery({
        queryKey: ['provider-groups'], queryFn: providerGroupApi.list, enabled: isAdmin, staleTime: 0,
    })
    const available = useQuery({
        queryKey: ['my-provider-groups', user?.id], queryFn: providerGroupApi.available, enabled: !isAdmin, staleTime: 0,
    })
    const groups = isAdmin ? allGroups : available
    const [moving, setMoving] = useState<APIKey | null>(null)
    const [target, setTarget] = useState(0)
    const ownerAccess = useQuery({
        queryKey: ['group-access', moving?.userId],
        queryFn: () => providerGroupApi.access(moving!.userId!),
        enabled: isAdmin && !!moving?.userId,
        staleTime: 0,
        gcTime: 0,
    })
    const choices = (allGroups.data ?? []).filter(g =>
        g.enabled && ownerAccess.data?.availableGroupIds.includes(g.id) && g.id !== moving?.providerGroupId,
    )
    const currentGroup = allGroups.data?.find(g => g.id === moving?.providerGroupId)
    const destination = choices.find(g => g.id === target)
    const allowed = destination?.allowedModels ?? []
    const incompatible = !!allowed.length && moving?.allowedModels?.some(m => !allowed.includes(m))
    const rebind = useMutation({
        mutationFn: adminApiKeyApi.setGroup,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['api-keys'] })
            queryClient.invalidateQueries({ queryKey: ['provider-groups'] })
            setMoving(null)
            toast.success('密钥分组已更新')
        },
        onError: (err: unknown) => toast.error(apiErrorMessage(err, '分组保存失败，请重试')),
    })

    const usersQuery = useQuery({
        queryKey: ['users'],
        queryFn: adminUserApi.list,
        enabled: isAdmin,
    })

    const userMap = useMemo(() => {
        const map = new Map<number, string>()
        for (const u of usersQuery.data ?? []) {
            map.set(u.id, u.username)
        }
        return map
    }, [usersQuery.data])

    const deleteMutation = useMutation({
        mutationFn: isAdmin ? adminApiKeyApi.delete : apiKeyApi.delete,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['api-keys'] })
            queryClient.invalidateQueries({ queryKey: ['provider-groups'] })
            toast.success('密钥已删除')
            setDeletingKey(null)
        },
        onError: () => {
            toast.error('删除失败，请稍后重试')
        },
    })

    const copyKey = async (keyOrId: string | number) => {
        if (!navigator.clipboard) {
            toast.error('浏览器无法访问剪贴板，请使用 HTTPS 或 localhost')
            return
        }
        try {
            if (typeof keyOrId === 'string') {
                await navigator.clipboard.writeText(keyOrId)
            } else if (typeof ClipboardItem !== 'undefined' && navigator.clipboard.write) {
                const text = apiKeyApi
                    .reveal(keyOrId)
                    .then((key) => new Blob([key], { type: 'text/plain' }))
                await navigator.clipboard.write([new ClipboardItem({ 'text/plain': text })])
            } else {
                await navigator.clipboard.writeText(await apiKeyApi.reveal(keyOrId))
            }
            toast.success('完整密钥已复制')
        } catch {
            toast.error('复制失败，请检查网络和剪贴板权限后重试')
        }
    }

    const enabledCount = keys.filter((k) => k.enabled).length

    const filtered = useMemo(() => {
        const q = search.trim().toLowerCase()
        return keys.filter((k) => {
            if (statusFilter === 'enabled' && !k.enabled) return false
            if (statusFilter === 'disabled' && k.enabled) return false
            if (!q) return true
            const owner = k.userId != null ? userMap.get(k.userId) ?? '' : ''
            const groupName = groups.data?.find(g => g.id === k.providerGroupId)?.name ?? ''
            return `${groupName} ${k.name} ${k.key} ${owner} ${k.userId ?? ''}`.toLowerCase().includes(q)
        })
    }, [groups.data, keys, search, statusFilter, userMap])

    const { listRef, rows: pageRows, pagination } = useListPage(filtered, [mode, search, statusFilter])

    return (
        <div className="space-y-4">
            <PageHeader
                title={isAdmin ? '系统密钥' : '我的 API 密钥'}
                description={
                    isAdmin
                        ? '管理所有用户的密钥分组与并发上限。'
                        : '管理调用凭证、额度与访问白名单。'
                }
                actions={
                    !isAdmin && (
                        <Button
                            onClick={() => {
                                setEditor('new')
                                setNewKey(null)
                            }}
                        >
                            <Plus />
                            创建密钥
                        </Button>
                    )
                }
            />

            <ConcurrencyNotice loads={loads.data} failed={loads.isError} />
            {!isAdmin && userLoad && (
                <Card className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                    <div className="min-w-0 flex-[1_1_10rem]">
                        <h2 className="text-[14px] font-semibold">我的总并发</h2>
                        <p className="mt-0.5 text-[12px] text-tx-2">跨密钥和分组共享，每 5 秒刷新。</p>
                    </div>
                    <ConcurrencyMeter load={userLoad} enabled={loads.data?.enabled} configured={userLoad.limit} />
                </Card>
            )}

            {newKey && !isAdmin && (
                <Card className="p-5">
                    <div className="flex flex-wrap items-start justify-between gap-3">
                        <div className="flex items-start gap-3">
                            <span className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-[10px] bg-ok-soft text-ok">
                                <CheckCircle2 className="h-4 w-4" />
                            </span>
                            <div>
                                <h2 className="text-[15px] font-semibold text-tx">密钥创建成功</h2>
                                <p className="mt-0.5 text-[12.5px] text-tx-2">
                                    请妥善保存完整密钥，之后也可以在下方列表点击密钥直接复制。
                                </p>
                            </div>
                        </div>
                        <Button size="sm" variant="plain" onClick={() => setNewKey(null)}>
                            完成
                        </Button>
                    </div>
                    <div className="mt-4 flex items-center gap-2 rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                        <button
                            type="button"
                            className="flex-1 cursor-pointer break-all text-left font-mono text-[13px] text-tx"
                            onClick={() => copyKey(newKey)}
                            title="点击复制完整密钥"
                        >
                            {newKey}
                        </button>
                        <Button
                            size="sm"
                            variant="light"
                            aria-label="复制新密钥"
                            onClick={() => copyKey(newKey)}
                        >
                            <Copy />
                            复制
                        </Button>
                    </div>
                </Card>
            )}

            <Card ref={listRef} className="scroll-mt-4 overflow-hidden">
                <div className="list-toolbar">
                    <SegmentedControl
                        ariaLabel="按状态筛选密钥"
                        value={statusFilter}
                        onChange={setStatusFilter}
                        options={[
                            { value: 'all', label: '全部', badge: keys.length },
                            { value: 'enabled', label: '有效', badge: enabledCount, badgeTone: 'ok' },
                            {
                                value: 'disabled',
                                label: '已禁用',
                                badge: keys.length - enabledCount,
                            },
                        ]}
                    />
                    <SearchInput
                        compact
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        placeholder={isAdmin ? '搜索分组、密钥或所属用户…' : '搜索分组、密钥名称或前缀…'}
                        wrapperClassName="w-full sm:w-64"
                    />
                </div>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <LoadError label="密钥" retry={() => refetch()} />
                ) : filtered.length === 0 ? (
                    <EmptyState
                        icon={<Key className="h-5 w-5" />}
                        title={keys.length ? '没有匹配的密钥' : '暂无 API 密钥'}
                        description={
                            keys.length
                                ? '尝试修改筛选条件或清空搜索关键词。'
                                : isAdmin
                                    ? '平台当前还没有任何用户创建的 API 密钥。'
                                    : '点击右上角创建一个新密钥，即可通过网关调用各类模型。'
                        }
                        action={
                            keys.length ? (
                                <Button variant="light" onClick={() => { setSearch(''); setStatusFilter('all') }}>清除筛选</Button>
                            ) : !isAdmin && (
                                <Button
                                    onClick={() => {
                                        setEditor('new')
                                        setNewKey(null)
                                    }}
                                >
                                    <Plus />
                                    创建密钥
                                </Button>
                            )
                        }
                    />
                ) : (
                    <Table className="key-capacity-table whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                {isAdmin && <TableHead>所属用户</TableHead>}
                                <TableHead>密钥</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead>密钥并发</TableHead>
                                <TableHead>额度使用</TableHead>
                                <TableHead>访问限制</TableHead>
                                <TableHead>有效期 / 创建时间</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {pageRows.map((key) => {
                                const ratio =
                                    key.quota && key.quota > 0
                                        ? Math.min(100, (key.usedAmount / key.quota) * 100)
                                        : 0
                                const exceeded = key.quota !== null && key.usedAmount >= key.quota
                                const barColor = exceeded
                                    ? 'bg-err'
                                    : ratio >= 75
                                        ? 'bg-warn'
                                        : 'bg-acc'
                                const keyGroup = groups.data?.find(g => g.id === key.providerGroupId)
                                const ownerName =
                                    key.userId != null ? userMap.get(key.userId) : undefined

                                return (
                                    <TableRow key={key.id}>
                                        <TableCell className="key-title font-semibold text-tx">
                                            <div className="flex items-center gap-1">
                                                <span className="block max-w-44 truncate" title={key.name}>{key.name}</span>
                                                <Button asChild size="iconSm" variant="ghost" className="size-6 shrink-0">
                                                    <Link to={(isAdmin ? '/admin/audit-logs' : '/usage-logs') + '?apiKeyId=' + key.id}
                                                        aria-label={'查看 ' + key.name + ' 的调用记录'} title="查看调用记录">
                                                        <History />
                                                    </Link>
                                                </Button>
                                            </div>
                                            <div className="mt-1 flex max-w-44 items-center gap-1.5 truncate text-[12px] font-normal text-tx-2" title={keyGroup?.name}>
                                                {keyGroup && <MultiplierBadge value={keyGroup.priceMultiplier} />}
                                                {keyGroup?.name ??
                                                    (groups.isError ? '分组加载失败' : groups.isLoading ? '…' : '分组不可用')}
                                            </div>
                                        </TableCell>
                                        {isAdmin && (
                                            <TableCell>
                                                <div className="flex items-center gap-2">
                                                    <Monogram
                                                        text={ownerName || String(key.userId ?? '?')}
                                                        tone={key.userId === 1 ? 'accent' : 'ok'}
                                                        size="sm"
                                                    />
                                                    <div>
                                                        <div className="text-[13px] font-medium text-tx">
                                                            {ownerName || `用户 #${key.userId ?? '—'}`}
                                                        </div>
                                                        {ownerName && key.userId != null && (
                                                            <div className="font-mono text-[11px] text-tx-3">
                                                                ID #{key.userId}
                                                            </div>
                                                        )}
                                                    </div>
                                                </div>
                                            </TableCell>
                                        )}
                                        <TableCell className="key-value font-mono text-[12.5px] text-tx-2">
                                            {isAdmin ? (
                                                key.key
                                            ) : (
                                                <button
                                                    type="button"
                                                    className="inline-flex items-center gap-1.5 rounded-[7px] px-2 py-1 transition-colors hover:bg-acc-soft hover:text-acc focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-acc/40"
                                                    title="点击复制完整密钥"
                                                    aria-label={`复制 ${key.name} 的完整密钥`}
                                                    onClick={() => copyKey(key.id)}
                                                >
                                                    <span>{key.key}</span>
                                                    <Copy className="h-3.5 w-3.5" />
                                                </button>
                                            )}
                                        </TableCell>
                                        <TableCell className="key-status">
                                            <Badge variant={key.enabled ? 'ok' : 'err'} dot>
                                                {key.enabled ? '有效' : '已禁用'}
                                            </Badge>
                                        </TableCell>
                                        <TableCell>
                                            <span className="mobile-key-label hidden text-[11.5px] text-tx-3">密钥并发</span>
                                            <ConcurrencyMeter load={loads.isError ? undefined : loads.data?.keys[key.id]}
                                                configured={Math.min(key.maxConcurrency || Infinity, key.adminMaxConcurrency || Infinity)}
                                                enabled={loads.data?.enabled} />
                                        </TableCell>
                                        <TableCell>
                                            <span className="mobile-key-label hidden text-[11.5px] text-tx-3">额度使用</span>
                                            {key.quota === null ? (
                                                <div className="space-y-0.5">
                                                    <Badge variant="ok">无限额度</Badge>
                                                    <div className="font-mono text-[11.5px] text-tx-3 tabular-nums">
                                                        已用 {billedUSD.format(key.usedAmount)}
                                                    </div>
                                                </div>
                                            ) : (
                                                <div className="min-w-[min(140px,100%)] space-y-1.5">
                                                    <div className="flex items-center justify-between gap-2 font-mono text-[12px] tabular-nums">
                                                        <span className="text-tx">
                                                            {billedUSD.format(key.usedAmount)} / $
                                                            {key.quota.toFixed(2)}
                                                        </span>
                                                        {exceeded && (
                                                            <Badge variant="err">已超限</Badge>
                                                        )}
                                                    </div>
                                                    <div className="h-1.5 w-full overflow-hidden rounded-full bg-surface-3">
                                                        <div
                                                            className={`h-full rounded-full transition-all duration-normal ${barColor}`}
                                                            style={{ width: `${ratio}%` }}
                                                        />
                                                    </div>
                                                </div>
                                            )}
                                        </TableCell>
                                        <TableCell>
                                            <div className="flex flex-col items-start gap-0.5">
                                                <span
                                                    className="text-[12px] text-tx-2"
                                                    title={key.allowedIps?.join('、')}
                                                >
                                                    IP ·{' '}
                                                    {key.allowedIps?.length
                                                        ? `${key.allowedIps.length} 条白名单`
                                                        : '不限'}
                                                </span>
                                                <span
                                                    className="text-[12px] text-tx-3"
                                                    title={key.allowedModels?.join('、')}
                                                >
                                                    模型 ·{' '}
                                                    {key.allowedModels?.length
                                                        ? `${key.allowedModels.length} 个指定`
                                                        : '组内不限'}
                                                </span>
                                            </div>
                                        </TableCell>
                                        <TableCell className="text-[12.5px] text-tx-2 tabular-nums">
                                            <div>{key.expiresAt ? new Date(key.expiresAt).toLocaleString() : '永久有效'}</div>
                                            <div className="mt-1 text-[11.5px] text-tx-3" title={new Date(key.createdAt).toLocaleString()}>
                                                创建于 {new Date(key.createdAt).toLocaleDateString()}
                                            </div>
                                        </TableCell>
                                        <TableCell className="key-actions text-right">
                                            <div className="inline-flex items-center justify-end gap-1.5">
                                                {isAdmin && <Button size="sm" variant="plain" title="设置并发上限"
                                                    aria-label={`设置 ${key.name} 的并发上限`} onClick={() => setLimiting(key)}>并发</Button>}
                                                {isAdmin && (
                                                    <Button size="sm" variant="light" disabled={!allGroups.isSuccess} title="更换供应商分组"
                                                        aria-label={`更换 ${key.name} 的供应商分组`}
                                                        onClick={() => { setTarget(0); setMoving(key) }}>
                                                        换组
                                                    </Button>
                                                )}
                                                {!isAdmin && (
                                                    <Button
                                                        size="sm"
                                                        variant="light"
                                                        aria-label={`编辑 ${key.name}`}
                                                        onClick={() => {
                                                            setNewKey(null)
                                                            setEditor(key)
                                                        }}
                                                    >
                                                        <Pencil />
                                                        编辑
                                                    </Button>
                                                )}
                                                <Button
                                                    size="iconSm"
                                                    variant="destructiveSoft"
                                                    aria-label={`删除 ${key.name}`}
                                                    onClick={() => setDeletingKey(key)}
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

            {limiting && isAdmin && <AdminKeyLimit apiKey={limiting} onClose={() => setLimiting(null)} />}
            {moving && isAdmin && (
                <Dialog open onClose={() => setMoving(null)} closeDisabled={rebind.isPending}
                    title={'更换分组 · ' + moving.name}
                    description="仅可选择密钥所有者已获授权的其他分组。原模型白名单和额度保留，换组后无法续接原分组的历史响应。"
                    footer={<Button disabled={!destination || incompatible || rebind.isPending || allGroups.isError || !ownerAccess.isSuccess || ownerAccess.isFetching}
                        onClick={() => rebind.mutate({ id: moving.id, providerGroupId: target })}>确认更换</Button>}>
                    {ownerAccess.isLoading ? <LoadingState /> : ownerAccess.isError || !moving.userId ? (
                        <p role="alert" className="text-err">无法读取密钥所有者的权限。</p>
                    ) : ownerAccess.data?.status !== 'active' ? <p className="text-warn">账号未激活，无法更换分组。</p>
                        : choices.length ? <Select aria-label="目标供应商分组" value={target} onChange={e => setTarget(Number(e.target.value))}>
                        <option disabled value={0}>选择目标分组</option>
                        {choices.map(g => <option key={g.id} value={g.id}>{g.accessMode === 'public' ? '公开' : '专属'} · {g.name} · {factor(g.priceMultiplier)}</option>)}
                    </Select> : <p className="text-[13px] text-tx-2">暂无其他可选分组，请先在用户管理中授权。</p>}
                    {destination && <div className="mt-3">
                        <GroupPriceNotice before={currentGroup?.priceMultiplier} after={destination.priceMultiplier} />
                    </div>}
                    {incompatible && <p role="alert" className="mt-2 text-[12px] text-warn">当前密钥的白名单超出目标分组模型范围，请联系密钥所有者调整。</p>}
                </Dialog>
            )}

            {(editor || newGroup || creating) && !isAdmin && (
                <ApiKeyEditor
                    initialGroupId={newGroup}
                    userLimit={userLoad?.limit}
                    apiKey={editor && editor !== 'new' ? editor : undefined}
                    onClose={closeEditor}
                    onSaved={(value) => {
                        closeEditor()
                        setNewKey(value ?? null)
                        queryClient.invalidateQueries({ queryKey: ['api-keys'] })
                        queryClient.invalidateQueries({ queryKey: ['request-loads'] })
                        queryClient.invalidateQueries({ queryKey: ['provider-groups'] })
                    }}
                />
            )}

            <ConfirmDialog
                open={!!deletingKey}
                onClose={() => setDeletingKey(null)}
                onConfirm={() => deletingKey && deleteMutation.mutate(deletingKey.id)}
                loading={deleteMutation.isPending}
                destructive
                title="删除 API 密钥"
                confirmLabel="确认删除"
                description={
                    <>
                        确定要删除密钥 <strong className="text-tx">{deletingKey?.name}</strong>{' '}
                        吗？使用该密钥的客户端将立即失去访问权限。
                    </>
                }
            />
        </div>
    )
}
