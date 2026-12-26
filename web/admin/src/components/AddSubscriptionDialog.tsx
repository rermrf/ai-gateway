import { useRef, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { AlertCircle, Check, Copy, ExternalLink, Settings2, Upload } from 'lucide-react'
import { toast } from 'sonner'

import { apiErrorMessage } from '@/api/client'
import { oauthProvidersApi, providerGroupApi, schedulingApi } from '@/api'
import type { NewSubscription } from '@/api'
import type { SubscriptionChannel } from '@/api/subscriptionModels'
import { ChannelCostField } from '@/components/ChannelCostField'
import { GroupPicker } from '@/components/GroupPicker'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { FormSection } from '@/components/ui/form-section'
import { Input, Select, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'
import type { OpenAIPKCEStartResult, ProviderProxyMode } from '@/types'

type Vendor = NewSubscription['type']
type Method = 'login' | 'json' | 'setup'

interface Props {
    initialVendor: Vendor
    onClose: () => void
    onCreated: (channel: SubscriptionChannel, openModels: boolean) => void
}

const vendors = [
    { type: 'openai', title: 'ChatGPT', detail: 'Codex · Responses' },
    { type: 'anthropic', title: 'Claude', detail: 'Anthropic · Messages' },
] as const

export function AddSubscriptionDialog({ initialVendor, onClose, onCreated }: Props) {
    const [vendor, setVendor] = useState<Vendor>(initialVendor)
    const [method, setMethod] = useState<Method>('login')
    const [session, setSession] = useState<OpenAIPKCEStartResult>()
    const [value, setValue] = useState('')
    const [issue, setIssue] = useState('')
    const [reading, setReading] = useState(false)
    const [groupIds, setGroupIds] = useState<number[]>([])
    const [enabled, setEnabled] = useState(true)
    const [costMultiplier, setCostMultiplier] = useState<number | null>(null)
    const [limit, setLimit] = useState<string>()
    const [proxyMode, setProxyMode] = useState<ProviderProxyMode>('global')
    const [proxyURL, setProxyURL] = useState('')
    const file = useRef<HTMLInputElement>(null)
    const groups = useQuery({ queryKey: ['provider-groups'], queryFn: providerGroupApi.list, staleTime: 0 })
    const loads = useQuery({ queryKey: ['channel-loads'], queryFn: schedulingApi.loads, retry: false })
    const concurrency = limit ?? (loads.isSuccess ? '2' : '0')
    const claude = vendor === 'anthropic'
    const login = method === 'login'
    const jsonFile = claude ? '.credentials.json' : 'auth.json'

    const resetInput = (next: Method) => {
        setMethod(next)
        setValue('')
        setIssue('')
        setSession(undefined)
    }
    const start = useMutation({
        mutationFn: () => oauthProvidersApi.start(vendor),
        gcTime: 0,
        onSuccess: (result) => {
            setSession(result)
            setValue('')
            window.open(result.authorizeURL, '_blank', 'noopener,noreferrer')
        },
        onError: (err) => setIssue(apiErrorMessage(err, '生成登录链接失败，请重试。')),
    })
    const create = useMutation({
        mutationFn: () => oauthProvidersApi.create({
            type: vendor,
            ...(login ? { callbackURL: value.trim(), state: session?.state } : { authInput: value.trim() }),
            providerGroupIds: groupIds,
            maxConcurrency: Number(concurrency),
            costMultiplier,
            enabled,
            proxyMode,
            proxyURL: proxyMode === 'custom' ? proxyURL.trim() : undefined,
        }),
        gcTime: 0,
        retry: false,
        onSuccess: (result) => {
            if (!result.reloaded) {
                toast.warning(`已添加 ${result.name}，但网关重载失败。请检查服务日志，无需重复添加。`)
            } else {
                toast.success(`订阅已添加 · ${result.name}`, {
                    description: !enabled ? '渠道已停用，启用后可同步订阅模型。'
                        : groupIds.length ? undefined : '尚未分组，可在提供商管理中分配渠道。',
                })
            }
            onCreated({ id: result.id, name: result.name, type: vendor }, enabled && result.reloaded)
        },
        onError: (err) => {
            setIssue(apiErrorMessage(err, '无法确认保存结果，请先刷新订阅列表再重试。'))
        },
    })
    const busy = reading || start.isPending || create.isPending
    const readFile = async (selected: File) => {
        setReading(true)
        setIssue('')
        setValue('')
        try {
            const text = await selected.text()
            JSON.parse(text)
            setValue(text)
        } catch {
            setIssue('文件无法读取或 JSON 格式不正确，请重新选择。')
        } finally {
            setReading(false)
        }
    }
    const ready = Boolean(value.trim()) && (!login || !!session) && concurrency !== '' && !loads.isPending &&
        (proxyMode !== 'custom' || !!proxyURL.trim())
    return (
        <Dialog open size="md" title="添加 OAuth 订阅" onClose={onClose} closeDisabled={busy}
            description="授权或导入成功后自动创建渠道。渠道名包含完整邮箱，调用用户也能在使用记录中看到。"
            footer={<>
                <Button variant="plain" onClick={onClose} disabled={busy}>取消</Button>
                <Button type="submit" form="subscription-form" disabled={busy || !ready}>
                    {create.isPending ? '正在添加…' : login ? '完成授权并添加' : '导入并添加'}
                </Button>
            </>}
        >
            <form id="subscription-form" className="space-y-4 pb-1" onSubmit={(event) => {
                event.preventDefault()
                if (!ready || busy) return
                if (method === 'json') {
                    try { JSON.parse(value) } catch {
                        setIssue('请粘贴完整的 JSON 对象，或选择本地文件。')
                        return
                    }
                }
                setIssue('')
                create.mutate()
            }}>
                <fieldset disabled={busy} className="min-w-0 space-y-4">
                    <div className="grid grid-cols-2 gap-2.5" role="group" aria-label="订阅类型">
                        {vendors.map(({ type, title, detail }) => (
                            <button type="button" key={type} aria-pressed={vendor === type}
                                onClick={() => {
                                    if (vendor !== type) {
                                        setVendor(type)
                                        resetInput('login')
                                    }
                                }}
                                className={cn('rounded-xl border px-3.5 py-3 text-left transition-colors focus-visible:outline-acc',
                                    vendor === type ? 'border-acc bg-acc-soft text-acc' : 'border-line hover:bg-surface-2')}>
                                <span className="flex items-center justify-between text-sm font-semibold">
                                    {title}{vendor === type && <Check className="size-4" />}
                                </span>
                                <span className="mt-1 block text-xs text-tx-2">{detail}</span>
                            </button>
                        ))}
                    </div>
                    <SegmentedControl<Method> equal size="form" ariaLabel="接入方式" value={method}
                        onChange={resetInput} options={[
                            { value: 'login', label: '网页登录' },
                            { value: 'json', label: '导入 JSON' },
                            ...(claude ? [{ value: 'setup' as const, label: 'Setup Token' }] : []),
                        ]} />
                    {login ? (
                        <div className="space-y-3">
                            <div className="flex flex-wrap items-center gap-2">
                                <Button type="button" variant="light" onClick={() => { setIssue(''); start.mutate() }}>
                                    <ExternalLink />{start.isPending ? '正在生成…' : session ? '重新发起登录' : `登录 ${claude ? 'Claude' : 'ChatGPT'}`}
                                </Button>
                                {session && <>
                                    <Button asChild variant="surface" size="sm">
                                        <a href={session.authorizeURL} target="_blank" rel="noopener noreferrer">打开登录页</a>
                                    </Button>
                                    <Button type="button" variant="ghost" size="sm" onClick={async () => {
                                        try {
                                            await navigator.clipboard.writeText(session.authorizeURL)
                                            toast.success('已复制登录链接')
                                        } catch { toast.error('请右键复制「打开登录页」的链接') }
                                    }}><Copy />复制链接</Button>
                                </>}
                            </div>
                            <p className="text-xs leading-relaxed text-tx-2">
                                {claude ? '登录后复制完整授权码（code#state）或回调地址，粘贴到下方。'
                                    : '登录后复制浏览器地址栏中的完整回调地址。即使显示无法连接，也可以复制地址。'}
                                {session && ` 链接有效期为 ${Math.ceil(session.expiresIn / 60)} 分钟。`}
                            </p>
                            <Textarea aria-label={claude ? '授权码或回调地址' : '回调地址'} rows={2}
                                placeholder={claude ? '粘贴授权码或回调地址' : '粘贴完整回调地址'}
                                autoComplete="off" spellCheck={false} value={value} disabled={!session}
                                onChange={(e) => { setValue(e.target.value); setIssue('') }} />
                        </div>
                    ) : method === 'setup' ? (
                        <div className="space-y-2">
                            <Label htmlFor="subscription-token">Claude Setup Token</Label>
                            <Input id="subscription-token" type="password" autoComplete="new-password" value={value}
                                placeholder="粘贴 claude setup-token 生成的令牌"
                                onChange={(e) => { setValue(e.target.value); setIssue('') }} />
                        </div>
                    ) : (
                        <div className="space-y-2">
                            <div className="flex items-center justify-between">
                                <Label htmlFor="subscription-json">{jsonFile}</Label>
                                <input hidden type="file" ref={file} accept=".json,application/json"
                                    onChange={(event) => {
                                        const selected = event.target.files?.[0]
                                        event.target.value = ''
                                        if (selected) void readFile(selected)
                                    }} />
                                <Button variant="surface" size="sm" type="button" onClick={() => file.current?.click()}>
                                    <Upload />选择文件
                                </Button>
                            </div>
                            <Textarea id="subscription-json" rows={4} autoComplete="off" spellCheck={false}
                                className="font-mono text-xs" value={value} placeholder={`粘贴 ${jsonFile} 内容，或选择本地文件`}
                                onChange={(e) => { setValue(e.target.value); setIssue('') }} />
                        </div>
                    )}
                    <div className="space-y-1.5">
                        {groups.isSuccess ? (
                            <GroupPicker title="所属供应商分组" selected={groupIds} onChange={setGroupIds}
                                items={groups.data.map((g) => ({ id: g.id, label: g.name + (g.enabled ? '' : '（已停用）') }))} />
                        ) : groups.isError ? (
                            <Button type="button" variant="ghost" onClick={() => groups.refetch()}>分组加载失败，点击重试</Button>
                        ) : <p className="text-xs text-tx-2">正在加载分组…</p>}
                        {!groupIds.length && <p className="text-xs text-warn">未分组时密钥无法调用，可在添加后分配。</p>}
                    </div>
                    <FormSection icon={Settings2} title="渠道设置"
                        summary={`${enabled ? '启用' : '停用'} · ${Number(concurrency) ? '并发 ' + concurrency : '不限并发'} · ${proxyMode === 'global' ? '全局代理' : proxyMode === 'direct' ? '直连' : '独立代理'}`}>
                        <div className="flex items-center justify-between">
                            <Label>添加后启用</Label>
                            <Switch checked={enabled} onCheckedChange={setEnabled} ariaLabel="添加后启用" />
                        </div>
                        <div className="grid grid-cols-2 gap-3">
                            <label className="space-y-1.5 text-xs text-tx-2">并发上限（0 不限）
                                <Input surface="window" type="number" min={0} max={1000000} required
                                    value={concurrency} onChange={(e) => setLimit(e.target.value)} />
                            </label>
                            <div className="space-y-1.5">
                                <Label htmlFor="subscription-proxy">代理模式</Label>
                                <Select surface="window" id="subscription-proxy" value={proxyMode}
                                    onChange={(e) => setProxyMode(e.target.value as ProviderProxyMode)}>
                                    <option value="global">跟随全局</option>
                                    <option value="direct">直连</option>
                                    <option value="custom">独立代理</option>
                                </Select>
                            </div>
                        </div>
                        {proxyMode === 'custom' && <Input type="url" required maxLength={512} surface="window"
                            aria-label="代理地址" placeholder="https://proxy.example.com:8080" value={proxyURL}
                            onChange={(e) => setProxyURL(e.target.value)} />}
                        <ChannelCostField value={costMultiplier} onChange={setCostMultiplier} />
                        <p className="text-xs text-tx-2">默认动态获取模型，超时 60 秒。添加并启用后将自动打开订阅模型，可改为固定开放。</p>
                    </FormSection>
                </fieldset>
                {issue && <Alert variant="destructive" role="alert"><AlertCircle /><AlertDescription>{issue}</AlertDescription></Alert>}
            </form>
        </Dialog>
    )
}
