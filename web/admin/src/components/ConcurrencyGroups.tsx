import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Pencil, Plus, Trash2 } from 'lucide-react'
import { toast } from 'sonner'

import { schedulingApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmDialog, Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { ConcurrencyGroup, Provider } from '@/types'

function showError(err: unknown) {
    toast.error((isAxiosError<{ msg?: string }>(err) && err.response?.data.msg) || '并发组操作失败，请重试')
}

export function ConcurrencyGroups({ providers }: { providers: Provider[] }) {
    const client = useQueryClient()
    const [draft, setDraft] = useState<ConcurrencyGroup | null>(null)
    const [removing, setRemoving] = useState<ConcurrencyGroup | null>(null)
    const {
        data: groups = [],
        isLoading,
        isError,
    } = useQuery({
        queryKey: ['concurrency-groups'],
        queryFn: schedulingApi.groups,
    })
    function refresh() {
        client.invalidateQueries({ queryKey: ['concurrency-groups'] })
        client.invalidateQueries({ queryKey: ['channel-loads'] })
    }
    const save = useMutation({
        mutationFn: schedulingApi.save,
        onSuccess: () => {
            refresh()
            setDraft(null)
            toast.success('并发组已保存')
        },
        onError: showError,
    })
    const remove = useMutation({
        mutationFn: schedulingApi.remove,
        onSuccess: () => {
            refresh()
            setRemoving(null)
            toast.success('并发组已删除')
        },
        onError: showError,
    })
    return (
        <Card>
            <CardHeader className="flex-row items-center justify-between space-y-0">
                <CardTitle>共享并发组</CardTitle>
                <Button
                    size="sm"
                    variant="surface"
                    onClick={() => setDraft({ id: 0, name: '', maxConcurrency: 2 })}
                >
                    <Plus />
                    新建并发组
                </Button>
            </CardHeader>
            <CardContent className="space-y-3">
                <p className="text-[13px] text-tx-2">
                    在「提供商管理」将多个渠道加入同一并发组，共享上游并发额度。跨模型和负载均衡组累计。
                </p>
                {isError && <p className="text-[13px] text-err">无法加载共享并发组。</p>}
                {!isLoading && !isError && !groups.length && (
                    <p className="text-[12px] text-tx-3">尚未创建共享并发组</p>
                )}
                {groups.map((group) => {
                    const members = providers.filter((p) => p.concurrencyGroupId === group.id)
                    return (
                        <div
                            key={group.id}
                            className="flex items-center gap-3 rounded-[12px] bg-surface-2 px-4 py-3 text-[13px]"
                        >
                            <div className="min-w-0 flex-1">
                                <div className="truncate font-semibold">
                                    {group.name} · 上限 {group.maxConcurrency}
                                </div>
                                <p className="mt-1 break-words text-[12px] text-tx-2">
                                    {members.map((p) => p.name).join('、') || '暂无关联渠道'}
                                </p>
                            </div>
                            <Button variant="surface" size="sm" onClick={() => setDraft(group)}>
                                <Pencil />
                                编辑
                            </Button>
                            <Button
                                variant="ghost"
                                size="iconSm"
                                disabled={members.length > 0}
                                aria-label={`删除并发组 ${group.name}`}
                                onClick={() => setRemoving(group)}
                            >
                                <Trash2 />
                            </Button>
                        </div>
                    )
                })}
            </CardContent>
            <Dialog
                open={!!draft}
                onClose={() => setDraft(null)}
                closeDisabled={save.isPending}
                title={draft?.id ? '编辑共享并发组' : '新建共享并发组'}
                size="sm"
                footer={
                    <Button
                        form="capacity-editor"
                        type="submit"
                        disabled={save.isPending || !draft?.name.trim()}
                    >
                        保存
                    </Button>
                }
            >
                {draft && (
                    <form
                        id="capacity-editor"
                        className="space-y-3 pb-3"
                        onSubmit={(event) => {
                            event.preventDefault()
                            if (!save.isPending && draft.name.trim()) save.mutate(draft)
                        }}
                    >
                        <Label htmlFor="capacity-name">组名</Label>
                        <Input
                            id="capacity-name"
                            maxLength={64}
                            value={draft.name}
                            required
                            onChange={(event) => setDraft({ ...draft, name: event.target.value })}
                        />
                        <Label htmlFor="capacity-max">最大并发数</Label>
                        <Input
                            id="capacity-max"
                            type="number"
                            min={1}
                            max={1000000}
                            required
                            value={draft.maxConcurrency || ''}
                            onChange={(event) =>
                                setDraft({ ...draft, maxConcurrency: Number(event.target.value) })
                            }
                        />
                    </form>
                )}
            </Dialog>
            <ConfirmDialog
                open={!!removing}
                title="删除共享并发组"
                destructive
                loading={remove.isPending}
                description={`确定删除「${removing?.name}」？`}
                onClose={() => setRemoving(null)}
                onConfirm={() => removing && remove.mutate(removing.id)}
            />
        </Card>
    )
}
