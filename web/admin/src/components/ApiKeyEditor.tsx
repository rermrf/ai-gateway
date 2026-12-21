import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { format } from 'date-fns'
import { AlertCircle, Plus } from 'lucide-react'
import { toast } from 'sonner'

import { apiKeyApi, modelApi } from '@/api'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog } from '@/components/ui/dialog'
import { Input, SearchInput, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { APIKey, CreateAPIKeyRequest } from '@/types'

interface ApiKeyEditorProps {
    apiKey?: APIKey
    onClose: () => void
    onSaved: (fullKey?: string) => void
}

function entries(raw: string) {
    return [
        ...new Set(
            raw
                .split(/[,，\n]/)
                .map((item) => item.trim())
                .filter(Boolean),
        ),
    ]
}

export function ApiKeyEditor({ apiKey, onClose, onSaved }: ApiKeyEditorProps) {
    const [name, setName] = useState(apiKey?.name ?? '')
    const [enabled, setEnabled] = useState(apiKey?.enabled ?? true)
    const [quota, setQuota] = useState(apiKey?.quota != null ? String(apiKey.quota) : '')
    const [ips, setIps] = useState(apiKey?.allowedIps?.join('\n') ?? '')
    const [selected, setSelected] = useState(apiKey?.allowedModels ?? [])
    const [search, setSearch] = useState('')
    const [expiresAt, setExpiresAt] = useState(apiKey?.expiresAt)

    const { data: available = [], isLoading, isError } = useQuery({
        queryKey: ['key-editor-models'],
        queryFn: modelApi.listAvailable,
        retry: false,
    })

    const models = [...new Set([...(available ?? []), ...selected])].filter((model) =>
        model.toLowerCase().includes(search.trim().toLowerCase()),
    )

    const save = useMutation({
        mutationFn: async (data: CreateAPIKeyRequest) => {
            if (apiKey) {
                await apiKeyApi.update(apiKey.id, data)
                return
            }
            return (await apiKeyApi.create(data)).key
        },
        onSuccess: (value) => {
            if (apiKey) toast.success('密钥设置已保存')
            onSaved(value)
        },
    })

    const handleSubmit = (event: React.FormEvent) => {
        event.preventDefault()
        if (!name.trim() || save.isPending) return
        save.mutate({
            name: name.trim(),
            enabled,
            quota: quota.trim() ? Number(quota) : undefined,
            expiresAt,
            allowedIps: entries(ips),
            allowedModels: selected,
        })
    }

    return (
        <Dialog
            open
            onClose={onClose}
            closeDisabled={save.isPending}
            size="lg"
            title={apiKey ? '编辑 API 密钥' : '创建 API 密钥'}
            description="设置密钥名称、消费上限、有效期以及 IP / 模型白名单。"
            footer={
                <>
                    <Button type="button" variant="plain" onClick={onClose} disabled={save.isPending}>
                        取消
                    </Button>
                    <Button
                        type="submit"
                        form="api-key-editor-form"
                        disabled={save.isPending || !name.trim()}
                    >
                        {save.isPending ? '保存中…' : apiKey ? '保存修改' : '创建密钥'}
                    </Button>
                </>
            }
        >
            <form id="api-key-editor-form" onSubmit={handleSubmit} className="space-y-3.5 pb-2">
                {save.isError && (
                    <Alert variant="destructive">
                        <AlertCircle />
                        <AlertDescription>
                            {(isAxiosError<{ msg?: string; error?: string }>(save.error) &&
                                (save.error.response?.data?.msg ||
                                    save.error.response?.data?.error)) ||
                                '保存失败，请检查设置后重试'}
                        </AlertDescription>
                    </Alert>
                )}

                <div className="space-y-1.5">
                    <Label htmlFor="key-name" required>
                        密钥名称
                    </Label>
                    <Input
                        id="key-name"
                        value={name}
                        onChange={(e) => setName(e.target.value)}
                        maxLength={64}
                        placeholder="例如：生产服务 / 本地开发"
                        required
                    />
                </div>

                <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                    <div>
                        <div className="text-[13px] font-semibold text-tx">启用此密钥</div>
                        <div className="text-[11.5px] text-tx-2">
                            关闭后将立即拒绝所有使用此密钥的 API 请求
                        </div>
                    </div>
                    <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel="启用密钥" />
                </div>

                <div className="grid gap-4 sm:grid-cols-2">
                    <div className="space-y-1.5">
                        <Label htmlFor="key-quota">额度上限 (USD)</Label>
                        <Input
                            id="key-quota"
                            type="number"
                            min="0"
                            step="any"
                            className="font-mono"
                            value={quota}
                            onChange={(e) => setQuota(e.target.value)}
                            placeholder="留空为无限额度"
                        />
                        {apiKey && (
                            <p className="text-[11.5px] text-tx-3 tabular-nums">
                                已使用 ${apiKey.usedAmount.toFixed(4)}，保存后保留历史用量
                            </p>
                        )}
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="key-expires">过期时间</Label>
                        <Input
                            id="key-expires"
                            type="datetime-local"
                            defaultValue={
                                expiresAt ? format(new Date(expiresAt), "yyyy-MM-dd'T'HH:mm") : ''
                            }
                            onChange={(event) =>
                                setExpiresAt(
                                    event.target.value
                                        ? new Date(event.target.value).toISOString()
                                        : undefined,
                                )
                            }
                        />
                        <p className="text-[11.5px] text-tx-3">本地时间，留空表示永久有效</p>
                    </div>
                </div>

                <div className="space-y-1.5">
                    <Label htmlFor="key-ips">IP 白名单</Label>
                    <Textarea
                        id="key-ips"
                        rows={2}
                        className="font-mono"
                        value={ips}
                        onChange={(e) => setIps(e.target.value)}
                        placeholder="192.168.1.0/24, 127.0.0.1, ::1"
                    />
                    <p className="text-[11.5px] text-tx-3">
                        支持 IPv4、IPv6 和 CIDR，每行一个或逗号分隔；留空允许全部 IP。
                    </p>
                </div>

                <div className="space-y-2.5 rounded-[14px] bg-surface-2 p-3.5">
                    <div className="flex items-center justify-between gap-2">
                        <div className="flex items-center gap-2">
                            <span className="text-[13px] font-semibold text-tx">模型白名单</span>
                            <Badge variant={selected.length ? 'accent' : 'neutral'}>
                                {selected.length ? `已选 ${selected.length} 个` : '不限'}
                            </Badge>
                        </div>
                        {selected.length > 0 && (
                            <Button
                                type="button"
                                variant="ghost"
                                size="sm"
                                onClick={() => setSelected([])}
                            >
                                清空限制
                            </Button>
                        )}
                    </div>

                    <div className="flex gap-2">
                        <SearchInput
                            surface="window"
                            compact
                            wrapperClassName="flex-1"
                            id="key-models"
                            value={search}
                            placeholder="搜索或输入完整模型 ID"
                            onChange={(event) => setSearch(event.target.value)}
                            onClear={() => setSearch('')}
                            onKeyDown={(event) => {
                                if (event.key === 'Enter') event.preventDefault()
                            }}
                        />
                        <Button
                            type="button"
                            variant="surface"
                            disabled={!search.trim()}
                            onClick={() => {
                                setSelected([...new Set([...selected, ...entries(search)])])
                                setSearch('')
                            }}
                        >
                            <Plus />
                            添加 ID
                        </Button>
                    </div>

                    <div className="max-h-36 space-y-0.5 overflow-y-auto rounded-[11px] bg-surface p-2">
                        {models.map((model) => (
                            <div
                                key={model}
                                className="flex items-center rounded-[8px] px-2 py-1.5 transition-colors hover:bg-surface-2"
                            >
                                <Checkbox
                                    checked={selected.includes(model)}
                                    onCheckedChange={(checked) =>
                                        setSelected(
                                            checked
                                                ? [...selected, model]
                                                : selected.filter((id) => id !== model),
                                        )
                                    }
                                    label={
                                        <span className="break-all font-mono text-[12px]">
                                            {model}
                                        </span>
                                    }
                                    className="w-full"
                                />
                            </div>
                        ))}
                        {!models.length && (
                            <p className="py-4 text-center text-[12px] text-tx-3">
                                {isLoading
                                    ? '正在加载可用模型…'
                                    : isError
                                        ? '模型列表加载失败，可手动添加 ID'
                                        : '暂无匹配模型，可手动输入后点击添加'}
                            </p>
                        )}
                    </div>
                    <p className="text-[11.5px] text-tx-3">
                        按请求中的模型 ID 精确匹配；不勾选任何模型时允许访问全部模型。
                    </p>
                </div>
            </form>
        </Dialog>
    )
}
