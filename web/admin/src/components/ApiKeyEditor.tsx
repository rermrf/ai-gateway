import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { format } from 'date-fns'
import { X } from 'lucide-react'
import { toast } from 'sonner'

import { apiKeyApi, modelApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { APIKey, CreateAPIKeyRequest } from '@/types'

interface ApiKeyEditorProps {
    apiKey?: APIKey
    onClose: () => void
    onSaved: (fullKey?: string) => void
}

function entries(raw: string) {
    return [...new Set(raw.split(/[,，\n]/).map(item => item.trim()).filter(Boolean))]
}

export function ApiKeyEditor({ apiKey, onClose, onSaved }: ApiKeyEditorProps) {
    const dialog = useRef<HTMLDialogElement>(null)
    const [selected, setSelected] = useState(apiKey?.allowedModels ?? [])
    const [search, setSearch] = useState('')
    const [expiresAt, setExpiresAt] = useState(apiKey?.expiresAt)
    const { data: available = [], isLoading, isError } = useQuery({
        queryKey: ['key-editor-models'],
        queryFn: modelApi.listAvailable,
        retry: false,
    })
    const models = [...new Set([...(available ?? []), ...selected])]
        .filter(model => model.toLowerCase().includes(search.trim().toLowerCase()))
    const save = useMutation({
        mutationFn: async (data: CreateAPIKeyRequest) => {
            if (apiKey) {
                await apiKeyApi.update(apiKey.id, data)
                return
            }
            return (await apiKeyApi.create(data)).key
        },
        onSuccess: value => {
            if (apiKey) toast.success('密钥设置已保存')
            onSaved(value)
        },
    })
    useEffect(() => {
        const el = dialog.current
        el?.showModal()
        return () => el?.close()
    }, [])

    return (
        <dialog ref={dialog} aria-labelledby="key-editor-title" onCancel={event => {
            event.preventDefault()
            if (!save.isPending) onClose()
        }} className="m-auto max-h-[90vh] w-[min(38rem,94vw)] overflow-y-auto rounded-xl border bg-card text-card-foreground shadow-xl backdrop:bg-black/40">
            <form onSubmit={event => {
                event.preventDefault()
                const fields = new FormData(event.currentTarget)
                const quota = fields.get('quota')
                save.mutate({
                    name: String(fields.get('name')).trim(),
                    enabled: fields.has('enabled'),
                    quota: quota ? Number(quota) : undefined,
                    expiresAt,
                    allowedIps: entries(String(fields.get('ips'))),
                    allowedModels: selected,
                })
            }}>
                <div className="sticky top-0 z-10 flex items-center justify-between border-b bg-card px-6 py-3">
                    <h2 id="key-editor-title" className="text-lg font-semibold">{apiKey ? '编辑 API 密钥' : '创建 API 密钥'}</h2>
                    <Button type="button" size="icon" variant="ghost" aria-label="关闭" onClick={onClose} disabled={save.isPending}><X className="h-4 w-4" /></Button>
                </div>
                <fieldset disabled={save.isPending} className="min-w-0 space-y-5 p-6 text-sm">
                    <div className="flex items-end gap-5">
                        <label className="flex-1 space-y-1.5 font-medium">名称
                            <Input name="name" defaultValue={apiKey?.name} maxLength={64} placeholder="my-api-key" required />
                        </label>
                        <label className="flex h-9 items-center gap-2"><input type="checkbox" name="enabled" defaultChecked={apiKey?.enabled ?? true} />启用密钥</label>
                    </div>
                    <div className="grid gap-4 sm:grid-cols-2">
                        <label className="space-y-1.5 font-medium">额度上限
                            <Input type="number" name="quota" min="0" step="any" defaultValue={apiKey?.quota ?? ''} placeholder="留空为无限" />
                            {apiKey && <span className="block text-xs font-normal text-muted-foreground">已用 {apiKey.usedAmount.toFixed(4)}，编辑后保留</span>}
                        </label>
                        <label className="space-y-1.5 font-medium">过期时间
                            <Input type="datetime-local" defaultValue={expiresAt ? format(new Date(expiresAt), "yyyy-MM-dd'T'HH:mm") : ''}
                                onChange={event => setExpiresAt(event.target.value ? new Date(event.target.value).toISOString() : undefined)} />
                            <span className="block text-xs font-normal text-muted-foreground">本地时间，留空永久有效</span>
                        </label>
                    </div>
                    <div className="space-y-1.5">
                        <label htmlFor="key-ips" className="font-medium">IP 白名单</label>
                        <textarea id="key-ips" name="ips" defaultValue={apiKey?.allowedIps?.join('\n')} rows={2}
                            placeholder="192.168.1.0/24, 127.0.0.1, ::1"
                            className="block w-full rounded-md border bg-transparent px-3 py-2 font-mono text-sm shadow-sm focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring" />
                        <p className="text-xs text-muted-foreground">支持 IPv4、IPv6 和 CIDR，每行一个或用逗号分隔。留空允许所有 IP。</p>
                    </div>
                    <div className="space-y-2">
                        <div className="flex items-center justify-between">
                            <label htmlFor="key-models" className="font-medium">模型白名单 · {selected.length ? `已选 ${selected.length} 个` : '不限'}</label>
                            {!!selected.length && <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])}>清空限制</Button>}
                        </div>
                        <div className="flex gap-2">
                            <Input id="key-models" value={search} placeholder="搜索或输入完整模型 ID" onChange={event => setSearch(event.target.value)}
                                onKeyDown={event => { if (event.key === 'Enter') event.preventDefault() }} />
                            <Button type="button" variant="outline" disabled={!search.trim()} onClick={() => {
                                setSelected([...new Set([...selected, ...entries(search)])])
                                setSearch('')
                            }}>添加 ID</Button>
                        </div>
                        <div className="max-h-40 overflow-y-auto rounded-md border p-1">
                            {models.map(model => <label key={model} className="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 hover:bg-muted">
                                <input type="checkbox" checked={selected.includes(model)} onChange={event => setSelected(
                                    event.target.checked ? [...selected, model] : selected.filter(id => id !== model),
                                )} />
                                <span className="break-all">{model}</span>
                            </label>)}
                            {!models.length && <p className="px-2 py-3 text-xs text-muted-foreground">
                                {isLoading ? '正在加载可用模型…' : isError ? '模型列表加载失败，可手动添加 ID' : '暂无匹配模型，可手动添加 ID'}
                            </p>}
                        </div>
                        <p className="text-xs text-muted-foreground">按请求中的模型 ID 精确匹配。不勾选时允许所有模型。</p>
                    </div>
                </fieldset>
                <div className="sticky bottom-0 space-y-2 border-t bg-card px-6 py-4">
                    {save.isError && <p role="alert" className="text-sm text-destructive">
                        {(isAxiosError(save.error) && save.error.response?.data?.msg) || '保存失败，请检查设置后重试'}
                    </p>}
                    <div className="flex justify-end gap-2">
                        <Button type="button" variant="outline" onClick={onClose} disabled={save.isPending}>取消</Button>
                        <Button type="submit" disabled={save.isPending}>{save.isPending ? '保存中…' : apiKey ? '保存修改' : '创建'}</Button>
                    </div>
                </div>
            </form>
        </dialog>
    )
}
