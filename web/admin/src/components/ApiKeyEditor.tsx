import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { format } from 'date-fns'
import { AlertCircle, Plus, ShieldCheck } from 'lucide-react'
import { toast } from 'sonner'

import { apiKeyApi, providerGroupApi } from '@/api'
import { ConcurrencyField } from '@/components/RequestConcurrency'
import { GroupPriceNotice } from '@/components/GroupPricing'
import { billedUSD, factor } from '@/lib/pricing'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog } from '@/components/ui/dialog'
import { FormSection } from '@/components/ui/form-section'
import { Input, SearchInput, Select, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { useAuth } from '@/contexts/AuthContext'
import type { APIKey, CreateAPIKeyRequest } from '@/types'

interface ApiKeyEditorProps {
    apiKey?: APIKey
    initialGroupId?: number
    userLimit?: number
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

export function ApiKeyEditor({ apiKey, initialGroupId, userLimit, onClose, onSaved }: ApiKeyEditorProps) {
    const [name, setName] = useState(apiKey?.name ?? '')
    const [enabled, setEnabled] = useState(apiKey?.enabled ?? true)
    const [maxConcurrency, setMaxConcurrency] = useState(String(apiKey?.maxConcurrency ?? 0))
    const [quota, setQuota] = useState(apiKey?.quota != null ? String(apiKey.quota) : '')
    const [ips, setIps] = useState(apiKey?.allowedIps?.join('\n') ?? '')
    const [selected, setSelected] = useState(apiKey?.allowedModels ?? [])
    const [search, setSearch] = useState('')
    const [expiresAt, setExpiresAt] = useState(apiKey?.expiresAt)

    const { user } = useAuth()
    const [choice, setChoice] = useState(apiKey?.providerGroupId ?? initialGroupId)
    const groups = useQuery({
        queryKey: ['my-provider-groups', user?.id],
        queryFn: providerGroupApi.available,
        staleTime: 0,
    })
    const groupId = choice ?? groups.data?.find((g) => g.isDefault)?.id
    const group = groups.data?.find((g) => g.id === groupId)
    const original = groups.data?.find((g) => g.id === apiKey?.providerGroupId)
    const allowed = group?.allowedModels ?? []
    const outside = allowed.length ? selected.filter((m) => !allowed.includes(m)) : []

    const {
        data: available = [],
        isLoading,
        isError,
    } = useQuery({
        queryKey: ['key-editor-models', user?.id, group?.id],
        queryFn: () => providerGroupApi.models(group!.id),
        enabled: !!group,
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

    const canSave = !!group && !groups.isError && !outside.length && !!name.trim() && !save.isPending
    const handleSubmit = (event: React.FormEvent) => {
        event.preventDefault()
        if (!canSave) return
        save.mutate({
            name: name.trim(),
            providerGroupId: groupId,
            maxConcurrency: Number(maxConcurrency),
            enabled,
            quota: quota.trim() ? Number(quota) : null,
            expiresAt: expiresAt ?? null,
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
            description="选择密钥所属分组，按需设置用量和访问限制。"
            footer={
                <>
                    <Button type="button" variant="plain" onClick={onClose} disabled={save.isPending}>
                        取消
                    </Button>
                    <Button type="submit" form="api-key-editor-form" disabled={!canSave}>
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
                                (save.error.response?.data?.msg || save.error.response?.data?.error)) ||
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

                <div className="space-y-1.5">
                    <Label htmlFor="key-provider-group" required>
                        供应商分组
                    </Label>
                    <Select
                        id="key-provider-group"
                        required
                        value={group?.id ?? ''}
                        disabled={!groups.data?.length || groups.isError}
                        onChange={(e) => {
                            setChoice(Number(e.target.value))
                            setSearch('')
                        }}
                    >
                        {!group && (
                            <option value="" disabled>
                                {groups.isLoading ? '正在加载分组…' : '请选择已授权的分组'}
                            </option>
                        )}
                        {(['public', 'exclusive'] as const).map((mode) =>
                            groups.data
                                ?.filter((g) => g.accessMode === mode)
                                .map((g) => (
                                    <option value={g.id} key={g.id}>
                                        {mode === 'public' ? '公开' : '专属'} · {g.name} ·{' '}
                                        {factor(g.priceMultiplier)}
                                        {g.isDefault ? '（默认）' : ''}
                                    </option>
                                )),
                        )}
                    </Select>
                    <p className="text-[12px] text-tx-2">
                        {groups.isError
                            ? '分组读取失败，请刷新重试。'
                            : groups.isLoading
                              ? ''
                              : !groups.data?.length
                                ? '暂无可用分组，请联系管理员授权。'
                                : !group
                                  ? choice
                                      ? '原分组已停用或授权已撤销，请重新选择。'
                                      : '没有可用的默认组，请手动选择分组。'
                                  : '此密钥只能使用所选分组的渠道和模型。'}
                    </p>
                    {group && (
                        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[12px] bg-surface-2 px-3 py-2.5">
                            <GroupPriceNotice
                                before={original?.priceMultiplier}
                                after={group.priceMultiplier}
                            />
                            <a
                                href={`/settings?tab=models&providerGroupId=${group.id}`}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="text-[12px] font-medium text-acc hover:underline"
                            >
                                查看本组价格 ↗
                            </a>
                        </div>
                    )}
                    {!!group && !!allowed.length && (
                        <details className="text-[12px] text-tx-2">
                            <summary className="cursor-pointer text-acc">
                                查看分组白名单（{allowed.length}）
                            </summary>
                            <div className="mt-1 max-h-24 overflow-auto break-all font-mono">
                                {allowed.join('、')}
                            </div>
                        </details>
                    )}
                    {!!outside.length && (
                        <p role="alert" className="text-[12px] text-warn">
                            请在下方「访问白名单」取消超出分组权限的模型，或更换分组 · {outside.join('、')}
                        </p>
                    )}
                </div>

                <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                    <div>
                        <div className="text-[13px] font-semibold text-tx">启用此密钥</div>
                        <div className="text-[11.5px] text-tx-2">
                            关闭后将拒绝此密钥的所有请求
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
                                已使用 {billedUSD.format(apiKey.usedAmount)}，保存后保留历史用量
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

                <ConcurrencyField
                    id="key-max-concurrency"
                    label="此密钥的并发上限"
                    value={maxConcurrency}
                    onChange={setMaxConcurrency}
                    hint={`用户总上限 ${userLimit == null ? '—' : userLimit || '不限'} · 管理员对此密钥的上限 ${apiKey?.adminMaxConcurrency || '不限'}。所有限制同时生效。`}
                />
                <FormSection title="访问白名单" icon={ShieldCheck}
                    summary={`IP ${entries(ips).length || '不限'} · 模型 ${selected.length || '组内不限'}`}>
                    <div className="space-y-1.5">
                        <Label htmlFor="key-ips">IP 白名单</Label>
                        <Textarea surface="window"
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

                    <div className="space-y-2.5">
                        <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2">
                                <span className="text-[13px] font-semibold text-tx">模型白名单</span>
                                <Badge variant={selected.length ? 'accent' : 'neutral'}>
                                    {selected.length ? `已选 ${selected.length} 个` : '不限'}
                                </Badge>
                            </div>
                            {selected.length > 0 && (
                                <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])}>
                                    清空限制
                                </Button>
                            )}
                        </div>

                        {group && (
                            <p className="break-words text-[12px] text-tx-2">
                                {group.name} ·{' '}
                                {isLoading
                                    ? '正在读取模型…'
                                    : isError
                                      ? '目录暂时不可用'
                                      : (available?.length ?? 0) + ' 个可用模型'}
                            </p>
                        )}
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
                                        label={<span className="break-all font-mono text-[12px]">{model}</span>}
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
                            按请求中的模型 ID 精确匹配；不勾选时允许访问组内全部可用模型。
                        </p>
                    </div>
                </FormSection>
            </form>
        </Dialog>
    )
}
