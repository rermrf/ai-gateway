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
import { Label } from '@/components/ui/label'
import { SegmentedControl } from '@/components/ui/segmented'
import { Textarea } from '@/components/ui/input'

interface OpenAIOAuthPanelProps {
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

export function OpenAIOAuthPanel({
    providerId,
    status,
    onStatusChange,
}: OpenAIOAuthPanelProps) {
    const fileInputRef = useRef<HTMLInputElement>(null)
    const [method, setMethod] = useState<'pkce' | 'import'>('pkce')
    const [showAuthForm, setShowAuthForm] = useState(!status?.connected)
    const [pkceSession, setPkceSession] = useState<OpenAIPKCEStartResult | null>(null)
    const [callbackURL, setCallbackURL] = useState('')
    const [authJson, setAuthJson] = useState('')

    const startMutation = useMutation({
        mutationFn: () => providerApi.startOpenAIOAuth(providerId),
        onSuccess: (res) => {
            setPkceSession(res)
            window.open(res.authorizeURL, '_blank', 'noopener,noreferrer')
            toast.success('已生成 OpenAI 登录链接，请在新窗口完成登录')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '生成登录链接失败'))
        },
    })

    const completeMutation = useMutation({
        mutationFn: () =>
            providerApi.completeOpenAIOAuth(providerId, {
                callbackURL: callbackURL.trim(),
            }),
        onSuccess: (nextStatus) => {
            setPkceSession(null)
            setCallbackURL('')
            setShowAuthForm(false)
            onStatusChange(nextStatus)
            toast.success('ChatGPT 订阅账号已授权绑定')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '完成授权失败，请检查回调链接'))
        },
    })

    const importMutation = useMutation({
        mutationFn: () => providerApi.importOpenAIAuthJson(providerId, authJson.trim()),
        onSuccess: (nextStatus) => {
            setAuthJson('')
            setShowAuthForm(false)
            onStatusChange(nextStatus)
            toast.success('凭据已校验并导入成功')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '导入 auth.json 失败'))
        },
    })

    const refreshMutation = useMutation({
        mutationFn: () => providerApi.refreshOpenAIOAuth(providerId),
        onSuccess: (nextStatus) => {
            onStatusChange(nextStatus)
            toast.success('OAuth 令牌已刷新')
        },
        onError: (err) => {
            toast.error(getErrorMessage(err, '刷新令牌失败'))
        },
    })

    const disconnectMutation = useMutation({
        mutationFn: () => providerApi.disconnectOpenAIOAuth(providerId),
        onSuccess: () => {
            setPkceSession(null)
            setCallbackURL('')
            setShowAuthForm(true)
            onStatusChange({ connected: false })
            toast.success('已解绑 ChatGPT 订阅账号')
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
                setAuthJson(reader.result)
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
    const statusVariant =
        !connected
            ? 'warn'
            : status?.status === 'error'
              ? 'err'
              : status?.status === 'expired'
                ? 'warn'
                : 'ok'
    const statusLabel =
        !connected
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
                    <KeyRound className="h-4 w-4 text-acc" />
                    <span className="text-[13px] font-semibold text-tx">ChatGPT 订阅账号授权</span>
                    <Badge variant={statusVariant} dot>
                        {statusLabel}
                    </Badge>
                </div>

                {connected && (
                    <div className="flex flex-wrap items-center gap-1.5">
                        {status?.hasRefreshToken !== false && (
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
                            {status?.email || '已绑定 ChatGPT 订阅账号'}
                        </span>
                        {status?.planType && (
                            <Badge variant="accent">{status.planType.toUpperCase()}</Badge>
                        )}
                        {status?.authMethod && (
                            <Badge variant="neutral">
                                {status.authMethod === 'import' ? 'auth.json 导入' : 'PKCE 登录'}
                            </Badge>
                        )}
                    </div>
                    <div className="grid gap-1 text-[11.5px] text-tx-2 sm:grid-cols-2">
                        {status?.accountId && (
                            <div className="truncate font-mono" title={status.accountId}>
                                Account ID: {status.accountId}
                            </div>
                        )}
                        <div>令牌有效期至：{formatDateTime(status?.expiresAt)}</div>
                        {status?.lastRefreshedAt && (
                            <div>最近刷新：{formatDateTime(status.lastRefreshedAt)}</div>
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
                        ariaLabel="OAuth 授权方式"
                        value={method}
                        onChange={(val) => setMethod(val as 'pkce' | 'import')}
                        options={[
                            { value: 'pkce', label: '浏览器 PKCE 登录' },
                            { value: 'import', label: '导入 auth.json' },
                        ]}
                    />

                    {method === 'pkce' ? (
                        <div className="space-y-3">
                            <Alert variant="info">
                                <AlertCircle />
                                <AlertDescription>
                                    <AlertTitle>两步完成订阅登录（兼容远程部署）</AlertTitle>
                                    <p>
                                        1. 点击下方按钮打开 OpenAI 登录页完成授权；
                                        <br />
                                        2. 登录成功后浏览器会跳转到{' '}
                                        <code className="font-mono text-[11.5px]">
                                            http://localhost:1455/auth/callback?...
                                        </code>
                                        （页面显示无法访问属正常现象），直接复制地址栏完整链接粘贴到下方并提交即可。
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
                                          : '生成并打开 OpenAI 登录页'}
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
                                <Label htmlFor="openai-oauth-callback">粘贴回调 URL</Label>
                                <Textarea
                                    id="openai-oauth-callback"
                                    surface="card"
                                    rows={2}
                                    className="font-mono text-[12px]"
                                    value={callbackURL}
                                    onChange={(e) => setCallbackURL(e.target.value)}
                                    placeholder="http://localhost:1455/auth/callback?code=...&state=..."
                                />
                            </div>

                            <div className="flex justify-end">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!callbackURL.trim() || busy}
                                    onClick={() => completeMutation.mutate()}
                                >
                                    {completeMutation.isPending ? '换取令牌中…' : '完成授权'}
                                </Button>
                            </div>
                        </div>
                    ) : (
                        <div className="space-y-3">
                            <div className="flex flex-wrap items-center justify-between gap-2">
                                <p className="text-[12px] text-tx-2">
                                    支持导入本机 Codex CLI 生成的{' '}
                                    <code className="font-mono">~/.codex/auth.json</code>{' '}
                                    或包含{' '}
                                    <code className="font-mono">refresh_token</code> 的 JSON。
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
                                value={authJson}
                                onChange={(e) => setAuthJson(e.target.value)}
                                placeholder={'{\n  "tokens": {\n    "access_token": "...",\n    "refresh_token": "...",\n    "id_token": "...",\n    "account_id": "..."\n  }\n}'}
                            />

                            <div className="flex justify-end">
                                <Button
                                    type="button"
                                    size="sm"
                                    disabled={!authJson.trim() || busy}
                                    onClick={() => importMutation.mutate()}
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
