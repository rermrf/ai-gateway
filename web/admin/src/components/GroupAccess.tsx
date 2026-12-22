import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { ChevronLeft, ChevronRight, Globe2, LockKeyhole } from 'lucide-react'
import { toast } from 'sonner'

import { providerGroupApi } from '@/api'
import { GroupPicker } from '@/components/GroupPicker'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog } from '@/components/ui/dialog'
import { LoadingState } from '@/components/ui/empty-state'
import { SearchInput } from '@/components/ui/input'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { factor } from '@/lib/pricing'
import type { GroupAccess, GroupUser, ProviderGroup, User } from '@/types'

function useAccessSaved(onClose: () => void) {
    const client = useQueryClient()
    return () => {
        for (const name of [
            'provider-groups',
            'group-users',
            'group-access',
            'users',
            'my-provider-groups',
            'key-editor-models',
            'available-models',
        ]) {
            client.invalidateQueries({ queryKey: [name] })
        }
        toast.success('访问权限已保存')
        onClose()
    }
}

function reportError(err: unknown) {
    toast.error(
        (isAxiosError<{ msg: string }>(err) && err.response?.data.msg) || '权限保存失败，请刷新重试',
    )
}

export function UserAccessDialog({ user, onClose }: { user: User; onClose: () => void }) {
    const groups = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const access = useQuery({
        queryKey: ['group-access', user.id],
        queryFn: () => providerGroupApi.access(user.id),
        gcTime: 0,
        staleTime: 0,
    })
    const [changes, setChanges] = useState<GroupAccess>()
    const draft = changes ?? access.data
    const save = useMutation({
        mutationFn: providerGroupApi.authorize,
        onSuccess: useAccessSaved(onClose),
        onError: reportError,
    })
    const granted = new Set(draft?.providerGroupIds)
    const restricted = draft?.restrictPublicGroups
    const visible = (groups.data ?? []).filter(
        (g) => g.enabled && ((!restricted && g.accessMode === 'public') || granted.has(g.id)),
    )
    const active = draft?.status === 'active'
    const ready =
        groups.isSuccess && access.isSuccess && !!draft && !groups.isFetching && !access.isFetching
    const section = (mode: ProviderGroup['accessMode']) => {
        const options = (groups.data ?? []).filter((g) => g.accessMode === mode)
        if (!options.length || !draft) return null
        const ids = new Set(options.map((g) => g.id))
        return (
            <GroupPicker
                key={mode}
                title={mode === 'public' ? '允许使用的公开分组' : '专属分组授权'}
                items={options.map((g) => ({
                    id: g.id,
                    label: g.name + ' · ' + factor(g.priceMultiplier) + (g.enabled ? '' : '（已停用）'),
                }))}
                selected={draft.providerGroupIds.filter((id) => ids.has(id))}
                onChange={(next) =>
                    setChanges({
                        ...draft,
                        providerGroupIds: [...draft.providerGroupIds.filter((id) => !ids.has(id)), ...next],
                    })
                }
            />
        )
    }
    return (
        <Dialog
            open
            title={'访问权限 · ' + user.username}
            onClose={onClose}
            closeDisabled={save.isPending}
            description="权限变更对新请求和 WebSocket 下一轮生效，密钥不会自动换组。"
            footer={
                <>
                    <Button variant="plain" disabled={save.isPending} onClick={onClose}>
                        取消
                    </Button>
                    <Button
                        disabled={!ready || !changes || save.isPending}
                        variant={restricted && !granted.size ? 'destructive' : 'default'}
                        onClick={() =>
                            draft &&
                            save.mutate({
                                id: user.id,
                                restrictPublicGroups: draft.restrictPublicGroups,
                                providerGroupIds: draft.providerGroupIds,
                            })
                        }
                    >
                        {restricted && !granted.size ? '撤销全部权限' : '保存权限'}
                    </Button>
                </>
            }
        >
            {access.isError || groups.isError ? (
                <p role="alert" className="text-err">
                    权限加载失败，请重新打开。
                </p>
            ) : !draft || !groups.data ? (
                <LoadingState />
            ) : (
                <div className="space-y-4 pb-2">
                    <div className="flex items-center justify-between gap-2 rounded-[14px] bg-surface-2 p-3.5">
                        <div>
                            <div className="flex items-center gap-2 text-[13px] font-semibold">
                                <Globe2 className="size-4 text-acc" />
                                自动访问所有公开分组
                            </div>
                            <p className="mt-1 text-[12px] text-tx-2">
                                {restricted ? '仅可使用下方勾选的分组。' : '包含今后新增的公开分组。'}
                            </p>
                        </div>
                        <Switch
                            ariaLabel="自动访问所有公开分组"
                            checked={!restricted}
                            onCheckedChange={(allow) =>
                                setChanges({ ...draft, restrictPublicGroups: !allow })
                            }
                        />
                    </div>
                    {restricted && section('public')}
                    {section('exclusive')}
                    <div className="space-y-2">
                        <h3 className="text-[13px] font-semibold">
                            保存后可用分组 · {active ? visible.length : 0}
                        </h3>
                        {!active ? (
                            <p className="text-[12px] text-warn">账号未激活，授权将在账号激活后生效。</p>
                        ) : !visible.length ? (
                            <p role="alert" className="text-[12px] text-warn">
                                没有可用分组，所有密钥将无法调用模型。
                            </p>
                        ) : (
                            <div className="flex max-h-32 flex-wrap gap-1.5 overflow-auto">
                                {visible.map((g) => (
                                    <Badge
                                        key={g.id}
                                        variant={g.accessMode === 'exclusive' ? 'accent' : 'neutral'}
                                    >
                                        {g.accessMode === 'exclusive' && <LockKeyhole className="size-3" />}
                                        {g.name} · {factor(g.priceMultiplier)}
                                    </Badge>
                                ))}
                            </div>
                        )}
                    </div>
                </div>
            )}
        </Dialog>
    )
}

export function GroupUsersDialog({ group, onClose }: { group: ProviderGroup; onClose: () => void }) {
    const [search, setSearch] = useState('')
    const [q, setQuery] = useState('')
    const [page, setPage] = useState(1)
    const [filter, setFilter] = useState<'all' | 'granted'>('all')
    const [changes, setChanges] = useState(new Map<number, boolean>())
    const pageSize = 10
    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(search.trim())
            setPage(1)
        }, 250)
        return () => window.clearTimeout(timer)
    }, [search])
    const users = useQuery({
        queryKey: ['group-users', group.id, q, page, filter],
        queryFn: ({ signal }) =>
            providerGroupApi.users(
                group.id,
                { q, page, pageSize, grantedOnly: filter === 'granted' },
                signal,
            ),
        staleTime: 0,
    })
    const save = useMutation({
        mutationFn: providerGroupApi.changeUsers,
        onSuccess: useAccessSaved(onClose),
        onError: reportError,
    })
    const total = users.data?.total ?? 0
    const pages = Math.max(1, Math.ceil(total / pageSize))
    const rows = users.data?.data ?? []
    const added: number[] = []
    const removed: number[] = []
    changes.forEach((add, id) => (add ? added : removed).push(id))
    const toggle = (items: GroupUser[], grant: boolean) => {
        const next = new Map(changes)
        for (const item of items) {
            if (grant === item.granted) next.delete(item.id)
            else next.set(item.id, grant)
        }
        setChanges(next)
    }
    const pending = search.trim() !== q || users.isLoading
    return (
        <Dialog
            open
            title={'管理授权用户 · ' + group.name}
            onClose={onClose}
            closeDisabled={save.isPending}
            description="仅修改勾选变化的用户，跨页保留选择。撤销后，原分组密钥将无法发起新请求。"
            footer={
                <>
                    <span className="mr-auto text-[12px] text-tx-2">
                        新增 {added.length} · 撤销 {removed.length}
                    </span>
                    <Button variant="plain" onClick={onClose} disabled={save.isPending}>
                        取消
                    </Button>
                    <Button
                        disabled={
                            save.isPending ||
                            !changes.size ||
                            changes.size > 1024 ||
                            users.isError ||
                            pending
                        }
                        onClick={() =>
                            save.mutate({ id: group.id, addUserIds: added, removeUserIds: removed })
                        }
                    >
                        保存授权
                    </Button>
                </>
            }
        >
            <div className="space-y-3 pb-2">
                <div className="flex flex-wrap items-center gap-2">
                    <SearchInput
                        compact
                        aria-label="搜索授权用户"
                        placeholder="搜索用户名或 ID"
                        maxLength={64}
                        value={search}
                        onChange={(e) => setSearch(e.target.value)}
                        onClear={() => setSearch('')}
                        wrapperClassName="min-w-0 flex-[1_1_12rem]"
                    />
                    <SegmentedControl
                        value={filter}
                        ariaLabel="授权状态"
                        size="sm"
                        options={[
                            { value: 'all', label: '全部用户' },
                            { value: 'granted', label: '已授权' },
                        ]}
                        onChange={(value) => {
                            setFilter(value)
                            setPage(1)
                        }}
                    />
                </div>
                {changes.size > 1024 && (
                    <p role="alert" className="text-warn">
                        每次最多修改 1024 人，请分批保存。
                    </p>
                )}
                {pending ? (
                    <LoadingState />
                ) : users.isError ? (
                    <p role="alert" className="py-4 text-err">
                        加载失败，请检查分组是否仍为专属。
                    </p>
                ) : (
                    <>
                        <div className="flex items-center justify-between text-[12px] text-tx-2">
                            共 {total} 人
                            <div className="flex gap-1">
                                <Button variant="plain" size="mini" onClick={() => toggle(rows, true)}>
                                    全选本页
                                </Button>
                                <Button variant="ghost" size="mini" onClick={() => toggle(rows, false)}>
                                    取消本页
                                </Button>
                            </div>
                        </div>
                        <div className="divide-y divide-line rounded-[12px] bg-surface-2 px-3">
                            {rows.map((u) => (
                                <div className="flex items-center gap-2 py-2.5" key={u.id}>
                                    <Checkbox
                                        className="min-w-0 flex-1"
                                        checked={changes.get(u.id) ?? u.granted}
                                        ariaLabel={u.username}
                                        onCheckedChange={(checked) => toggle([u], checked)}
                                        label={
                                            <span className="block truncate">
                                                {u.username} <span className="text-tx-3">#{u.id}</span>
                                            </span>
                                        }
                                    />
                                    {u.status !== 'active' && (
                                        <Badge>{u.status === 'disabled' ? '已禁用' : '待审核'}</Badge>
                                    )}
                                    {changes.has(u.id) && (
                                        <Badge variant={changes.get(u.id) ? 'ok' : 'warn'}>
                                            {changes.get(u.id) ? '待授权' : '待撤销'}
                                        </Badge>
                                    )}
                                </div>
                            ))}
                            {!rows.length && (
                                <p className="py-8 text-center text-[13px] text-tx-2">没有匹配的用户</p>
                            )}
                        </div>
                    </>
                )}
                <div className="flex items-center justify-center gap-3">
                    <Button
                        variant="plain"
                        size="iconSm"
                        aria-label="上一页"
                        disabled={pending || page <= 1}
                        onClick={() => setPage(page - 1)}
                    >
                        <ChevronLeft />
                    </Button>
                    <span className="text-[12px] tabular-nums text-tx-2">
                        {page} / {pages}
                    </span>
                    <Button
                        variant="plain"
                        size="iconSm"
                        aria-label="下一页"
                        disabled={pending || page >= pages}
                        onClick={() => setPage(page + 1)}
                    >
                        <ChevronRight />
                    </Button>
                </div>
            </div>
        </Dialog>
    )
}
