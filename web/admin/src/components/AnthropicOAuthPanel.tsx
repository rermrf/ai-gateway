import { useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import {
    AlertCircle,
    CheckCircle2,
    Copy,
    ExternalLink,
    KeyRound,
    RefreshCw,
    Unlink,
    Upload,
} from 'lucide-react'
import { toast } from 'sonner'

import { providerApi } from '@/api'
import type { OpenAIPKCEStartResult, ProviderOAuthStatus } from '@/types'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'

interface AnthropicOAuthPanelProps {
    providerId: number
    status?: ProviderOAuthStatus
    onStatusChange: (status: ProviderOAuthStatus) => void
}

function getErrorMessage(err: unknown, fallback: string): string {
    if (isAxiosError<{ error?: string; msg?: string }>(err)) {
        return err.response?.data?.msg || err.response?.data?.error || fallback
    }
    return fallback
}

function formatDateTime(iso?: string): string {
    if (!iso) return '未知'
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString('zh-CN', { hour12: false })
}

function methodLabel(method?: string): string {
    switch (method) {
        case 'setup_token':
            return 'setup-token'
        case 'import':
            return '.credentials.json 导入'
        default:
            return 'PKCE 登录'
    }
}

export function AnthropicOAuthPanel({
    providerId,
    status,
    onStatusChange,
}: AnthropicOAuthPanelProps) {
    const fileInputRef = useRef<HTMLInputElement>(null)
    const [method, setMethod] = useState<'pkce' | 'setup_token' | 'import'>('pkce')
    const [showAuthForm, setShowAuthForm] = useState(!status?.connected)
    const [pkceSession, setPkceSession] = useState<OpenAIPKCEStartResult | null>(null)
    const [callbackInput, setCallbackInput] = useState('')
    const [setupToken, setSetupToken] = useState('')
    const [credsJson, setCredsJson] = useState('')

    const startMutation = useMutation({
        mutationFn: () => providerApi.startAnthropicOAuth(providerId),
        onSuccess: (res) => {
            setPkceSession(res)
            window.open(res.authorizeURL, '_blank', 'noopener,noreferrer')
            toast.success('已生成 Claude 登录链接，请在新窗口完成授权')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '生成登录链接失败'))
        },
    })

    const completeMutation = useMutation({
        mutationFn: () =>
            providerApi.completeAnthropicOAuth(providerId, {
                callbackURL: callbackInput.trim(),
                state: pkceSession?.state,
            }),
        onSuccess: (nextStatus) => {
            setPkceSession(null)
            setCallbackInput('')
            setShowAuthForm(false)
            onStatusChange(nextStatus)
            toast.success('Claude 订阅账号已授权绑定')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '完成授权失败，请检查粘贴的授权码或回调链接'))
        },
    })

    const importMutation = useMutation({
        mutationFn: (raw: string) => providerApi.importAnthropicAuth(providerId, raw.trim()),
        onSuccess: (nextStatus) => {
            setSetupToken('')
            setCredsJson('')
            setShowAuthForm(false)
            onStatusChange(nextStatus)
            toast.success('Claude 订阅凭据已校验并导入成功')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '导入凭据失败'))
        },
    })

    const refreshMutation = useMutation({
        mutationFn: () => providerApi.refreshAnthropicOAuth(providerId),
        onSuccess: (nextStatus) => {
            onStatusChange(nextStatus)
            toast.success('Claude OAuth 令牌已刷新')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '刷新令牌失败'))
        },
    })

    const disconnectMutation = useMutation({
        mutationFn: () => providerApi.disconnectAnthropicOAuth(providerId),
        onSuccess: () => {
            setPkceSession(null)
            setCallbackInput('')
            setSetupToken('')
            setCredsJson('')
            setShowAuthForm(true)
            onStatusChange({ connected: false })
            toast.success('已解绑 Claude 订阅账号')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '解绑失败'))
        },
    })

    const handleFileSelect = (e: React.ChangeEvent<HTMLInputElement>) => {
        const file = e.target.files?.[0]
        if (!file) return
        const reader = new FileReader()
        reader.onload = () => {
            if (typeof reader.result === 'string') {
                setCredsJson(reader.result)
            }
        }
        reader.onerror = () => toast.error('读取本地文件失败')
        reader.readAsText(file)
        e.target.value = ''
    }

    const copyAuthorizeURL = async () => {
        if (!pkceSession?.authorizeURL) return
        try {
            await navigator.clipboard.writeText(pkceSession.authorizeURL)
            toast.success('登录链接已复制')
        } catch {
            toast.error('复制失败，请手动选中复制')
        }
    }

    const connected = Boolean(status?.connected)
    const canRefresh =
        status?.authMethod !== 'setup_token' && status?.hasRefreshToken !== false
    const statusVariant = !connected
        ? 'warn'
        : status?.status === 'error'
          ? 'err'
          : status?.status === 'expired'
            ? 'warn'
            : 'ok'
    const statusLabel = !connected
        ? '待授权'
        : status?.status === 'error'
          ? '刷新异常'
          : status?.status === 'expired'
            ? '已过期'
            : '已授权'

    const busy =
        startMutation.isPending ||
        completeMutation.isPending ||
        importMutation.isPending ||
        refreshMutation.isPending ||
        disconnectMutation.isPending

    return (
        <fieldset className="min-w-0 space-y-3 rounded-[14px] bg-surface-2 p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                    <KeyRound className="h-4 w-4 text-warn" />
                    <span className="text-[13px] font-semibold text-tx">Claude 订阅账号授权</span>
                    <Badge variant={statusVariant} dot>
                        {statusLabel}
                    </Badge>
                </div>

                {connected && (
                    <div className="flex flex-wrap items-center gap-1.5">
                        {canRefresh && (
                            <Button
                                type="button"
                                size="sm"
                                variant="surface"
                                disabled={busy}
                                onClick={() => refreshMutation.mutate()}
                            >
                                <RefreshCw
                                    className={refreshMutation.isPending ? 'animate-spin' : undefined}
                                />
                                刷新令牌
                            </Button>
                        )}
                        <Button
                            type="button"
                            size="sm"
                            variant="surface"
                            disabled={busy}
                            onClick={() => setShowAuthForm((prev) => !prev)}
                        >
                            {showAuthForm ? '收起授权' : '重新授权'}
                        </Button>
                        <Button
                            type="button"
                            size="sm"
                            variant="destructiveSoft"
                            disabled={busy}
                            onClick={() => disconnectMutation.mutate()}
                        >
                            <Unlink />
                            解绑
                        </Button>
                    </div>
                )}
            </div>

            {connected && (
                <div className="space-y-2 rounded-[11px] bg-surface p-3 text-[12.5px]">
                    <div className="flex flex-wrap items-center gap-2 text-tx">
                        <CheckCircle2 className="h-4 w-4 shrink-0 text-ok" />
                        <span className="font-medium">
                            {status?.email || '已绑定 Claude 订阅账号'}
                        </span>
                        {status?.planType && (
                            <Badge variant="warn">{status.planType.toUpperCase()}</Badge>
                        )}
                        {status?.authMethod && (
                            <Badge variant="neutral">{methodLabel(status.authMethod)}</Badge>
                        )}
                    </div>
                    <div className="grid gap-1 text-[11.5px] text-tx-2 sm:grid-cols-2">
                        {status?.accountId && (
                            <div className="truncate font-mono" title={status.accountId}>
                                Account / Org: {status.accountId}
                            </div>
                        )}
                        <div>令牌有效期至：{formatDateTime(status?.expiresAt)}</div>
                        {status?.lastRefreshedAt && (
                            <div>最近更新：{formatDateTime(status.lastRefreshedAt)}</div>
                        )}
                    </div>
                    {status?.lastError && (
                        <Alert variant="destructive">
                            <AlertCircle />
                            <AlertDescription>{status.lastError}</AlertDescription>
                        </Alert>
                    )}
                </div>
            )}

            {(!connected || showAuthForm) && (
                <div className="space-y-3 rounded-[11px] bg-surface p-3.5">
                    <SegmentedControl
                        equal
                        size="sm"
                        ariaLabel="Claude 授权方式"
                        value={method}
                        onChange={(val) => setMethod(val as 'pkce' | 'setup_token' | 'import')}
                        options={[
                            { value: 'pkce', label: 'PKCE 登录' },
                            { value: 'setup_token', label: 'setup-token' },
                            { value: 'import', label: '导入凭据 JSON' },
                        ]}
                    />

                    {method === 'pkce' && (
                        <div className="space-y-3">
                            <Alert variant="info">
                                <AlertCircle />
                                <AlertDescription>
                                    <AlertTitle>两步完成 Claude 订阅登录</AlertTitle>
                                    <p>
                                        1. 点击下方按钮打开 Claude 授权页完成登录；
                                        <br />
                                        2. 授权成功后页面会展示一段{' '}
                                        <code className="font-mono text-[11.5px]">code#state</code>{' '}
                                        授权码（或跳转回调链接），复制并粘贴到下方提交即可。
                                    </p>
                                </AlertDescription>
                            </Alert>

                            <div className="flex flex-wrap items-center gap-2">
                                <Button
                                    type="button"
                                    size="sm"
                                    variant="light"
                                    disabled={busy}
                                    onClick={() => startMutation.mutate()}
                                >
                                    <ExternalLink />
                                    {startMutation.isPending
                                        ? '生成中…'
                                        : pkceSession
                                          ? '重新生成并打开登录页'
                                          : '生成并打开 Claude 登录页'}
                                </Button>
                                {pkceSession && (
                                    <Button
                                        type="button"
                                        size="sm"
                                        variant="surface"
                                        onClick={copyAuthorizeURL}
                                    >
                                        <Copy />
                                        复制登录链接
                                    </Button>
                                )}
                            </div>

                            {pkceSession && (
                                <div className="rounded-[9px] bg-surface-2 px-3 py-2 font-mono text-[11px] break-all text-tx-2">
                                    {pkceSession.authorizeURL}
                                </div>
                            )}

                            <div className="space-y-1.5">
                                <Label htmlFor="anthropic-oauth-callback">
                                    粘贴授权码（code#state）或回调 URL
                                </Label>
                                <Textarea
                                    id="anthropic-oauth-callback"
                                    surface="card"
                                    rows={2}
                                    className="font-mono text-[12px]"
                                    value={callbackInput}
                                    onChange={(e) => setCallbackInput(e.target.value)}
                                    placeholder="粘贴 code#state 或完整回调 URL"
                                />
                            </div>

                            <div className="flex justify-end">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!callbackInput.trim() || busy}
                                    onClick={() => completeMutation.mutate()}
                                >
                                    {completeMutation.isPending ? '换取令牌中…' : '完成授权'}
                                </Button>
                            </div>
                        </div>
                    )}

                    {method === 'setup_token' && (
                        <div className="space-y-3">
                            <p className="text-[12px] leading-relaxed text-tx-2">
                                在本机终端执行{' '}
                                <code className="font-mono text-tx">claude setup-token</code>{' '}
                                生成长期订阅令牌（以{' '}
                                <code className="font-mono text-tx">sk-ant-oat01-</code>{' '}
                                开头）并粘贴到下方。
                            </p>
                            <div className="space-y-1.5">
                                <Label htmlFor="anthropic-setup-token">Setup Token</Label>
                                <Input
                                    id="anthropic-setup-token"
                                    type="password"
                                    autoComplete="new-password"
                                    surface="card"
                                    className="font-mono text-[12px]"
                                    value={setupToken}
                                    onChange={(e) => setSetupToken(e.target.value)}
                                    placeholder="sk-ant-oat01-..."
                                />
                            </div>
                            <div className="flex justify-end">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!setupToken.trim() || busy}
                                    onClick={() => importMutation.mutate(setupToken)}
                                >
                                    {importMutation.isPending ? '导入中…' : '导入 setup-token'}
                                </Button>
                            </div>
                        </div>
                    )}

                    {method === 'import' && (
                        <div className="space-y-3">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <p className="text-[12px] text-tx-2">
                                    支持导入 Claude Code 本机{' '}
                                    <code className="font-mono">~/.claude/.credentials.json</code>{' '}
                                    或包含{' '}
                                    <code className="font-mono">claudeAiOauth</code> /{' '}
                                    <code className="font-mono">refreshToken</code> 的 JSON。
                                </p>
                                <input
                                    ref={fileInputRef}
                                    type="file"
                                    accept=".json,application/json"
                                    className="hidden"
                                    onChange={handleFileSelect}
                                />
                                <Button
                                    type="button"
                                    size="sm"
                                    variant="surface"
                                    disabled={busy}
                                    onClick={() => fileInputRef.current?.click()}
                                >
                                    <Upload />
                                    选择 JSON 文件
                                </Button>
                            </div>

                            <Textarea
                                surface="card"
                                rows={4}
                                className="font-mono text-[12px]"
                                value={credsJson}
                                onChange={(e) => setCredsJson(e.target.value)}
                                placeholder={
                                    '{\n  "claudeAiOauth": {\n    "accessToken": "sk-ant-oat01-...",\n    "refreshToken": "sk-ant-ort01-...",\n    "expiresAt": 1775212290694,\n    "subscriptionType": "pro"\n  }\n}'
                                }
                            />

                            <div className="flex justify-end">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!credsJson.trim() || busy}
                                    onClick={() => importMutation.mutate(credsJson)}
                                >
                                    {importMutation.isPending ? '校验导入中…' : '校验并导入'}
                                </Button>
                            </div>
                        </div>
                    )}
                </div>
            )}
        </fieldset>
    )
}
