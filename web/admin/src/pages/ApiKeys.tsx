import { useMemo, useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Copy, Key, Pencil, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { apiKeyApi, adminApiKeyApi, adminUserApi } from '@/api'
import type { APIKey } from '@/types'
import { ApiKeyEditor } from '@/components/ApiKeyEditor'
import { useAuth } from '@/contexts/AuthContext'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/dialog'
import { EmptyState, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

interface ApiKeysProps {
    mode?: 'user' | 'admin'
}

export function ApiKeys({ mode = 'user' }: ApiKeysProps) {
    const isAdmin = mode === 'admin'
    const queryClient = useQueryClient()
    const { user } = useAuth()
    const [editor, setEditor] = useState<APIKey | 'new' | null>(null)
    const [newKey, setNewKey] = useState<string | null>(null)
    const [deletingKey, setDeletingKey] = useState<APIKey | null>(null)
    const [search, setSearch] = useState('')
    const [statusFilter, setStatusFilter] = useState<'all' | 'enabled' | 'disabled'>('all')

    const { data: keys = [], isLoading, isError } = useQuery({
        queryKey: ['api-keys', mode, user?.id],
        queryFn: isAdmin ? adminApiKeyApi.list : apiKeyApi.list,
        staleTime: 0,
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
            return `${k.name} ${k.key} ${owner} ${k.userId ?? ''}`.toLowerCase().includes(q)
        })
    }, [keys, search, statusFilter, userMap])

    return (
        <div className="space-y-5">
            <PageHeader
                title={isAdmin ? '系统密钥管理' : '我的 API 密钥'}
                description={
                    isAdmin
                        ? '查看和管理平台全部用户的 API 访问密钥与归属关系。'
                        : '创建用于调用 OpenAI / Anthropic 兼容接口的访问凭证，支持额度与白名单限制。'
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

            <Card className="overflow-hidden">
                <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-3.5">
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
                        placeholder={isAdmin ? '搜索名称、密钥或所属用户…' : '搜索密钥名称或前缀…'}
                        wrapperClassName="w-full sm:w-64"
                    />
                </div>

                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <div className="py-12 text-center text-[13px] text-err">
                        密钥加载失败，请刷新重试
                    </div>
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
                            !isAdmin &&
                            !keys.length && (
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
                    <Table className="whitespace-nowrap">
                        <TableHeader>
                            <TableRow>
                                <TableHead>名称</TableHead>
                                {isAdmin && <TableHead>所属用户</TableHead>}
                                <TableHead>密钥</TableHead>
                                <TableHead>状态</TableHead>
                                <TableHead>额度使用</TableHead>
                                <TableHead>访问限制</TableHead>
                                <TableHead>有效期</TableHead>
                                <TableHead>创建时间</TableHead>
                                <TableHead className="text-right">操作</TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {filtered.map((key) => {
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
                                const ownerName =
                                    key.userId != null ? userMap.get(key.userId) : undefined

                                return (
                                    <TableRow key={key.id}>
                                        <TableCell className="font-semibold text-tx">
                                            {key.name}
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
                                        <TableCell className="font-mono text-[12.5px] text-tx-2">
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
                                        <TableCell>
                                            <Badge variant={key.enabled ? 'ok' : 'err'} dot>
                                                {key.enabled ? '有效' : '已禁用'}
                                            </Badge>
                                        </TableCell>
                                        <TableCell>
                                            {key.quota === null ? (
                                                <div className="space-y-0.5">
                                                    <Badge variant="ok">无限额度</Badge>
                                                    <div className="font-mono text-[11.5px] text-tx-3 tabular-nums">
                                                        已用 ${key.usedAmount.toFixed(4)}
                                                    </div>
                                                </div>
                                            ) : (
                                                <div className="min-w-[140px] space-y-1.5">
                                                    <div className="flex items-center justify-between gap-2 font-mono text-[12px] tabular-nums">
                                                        <span className="text-tx">
                                                            ${key.usedAmount.toFixed(4)} / $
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
                                                        : '不限'}
                                                </span>
                                            </div>
                                        </TableCell>
                                        <TableCell className="text-[12.5px] text-tx-2 tabular-nums">
                                            {key.expiresAt
                                                ? new Date(key.expiresAt).toLocaleString()
                                                : '永久有效'}
                                        </TableCell>
                                        <TableCell className="text-[12.5px] text-tx-3 tabular-nums">
                                            {new Date(key.createdAt).toLocaleString()}
                                        </TableCell>
                                        <TableCell className="text-right">
                                            <div className="inline-flex items-center gap-1.5">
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
            </Card>

            {editor && !isAdmin && (
                <ApiKeyEditor
                    apiKey={editor === 'new' ? undefined : editor}
                    onClose={() => setEditor(null)}
                    onSaved={(value) => {
                        setEditor(null)
                        setNewKey(value ?? null)
                        queryClient.invalidateQueries({ queryKey: ['api-keys'] })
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
