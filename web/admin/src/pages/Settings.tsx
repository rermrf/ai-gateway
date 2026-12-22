import { useEffect, useRef, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import {
    Activity,
    AlertCircle,
    CheckCircle2,
    Coins,
    Globe,
    Info,
    KeyRound,
    Monitor,
    Moon,
    Palette,
    ShieldCheck,
    Sun,
    User as UserIcon,
    Zap,
} from 'lucide-react'
import { toast } from 'sonner'

import { proxySettingsApi, userApi } from '@/api'
import { SchedulerSettings } from '@/components/SchedulerSettings'
import { ModelPricingList } from '@/components/ModelPricingList'
import { useAuth } from '@/contexts/AuthContext'
import { useTheme, type ThemeMode } from '@/contexts/theme'
import type { ProxyProbeResult, User } from '@/types'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Monogram, PageHeader } from '@/components/ui/empty-state'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { cn } from '@/lib/utils'

type SettingsTab = 'profile' | 'password' | 'appearance' | 'scheduler' | 'proxy' | 'models' | 'about'

const SECTIONS: Array<{
    id: SettingsTab
    label: string
    icon: typeof UserIcon
    adminOnly?: boolean
}> = [
    { id: 'scheduler', label: '粘性会话与调度', icon: Activity, adminOnly: true },
    { id: 'profile', label: '个人资料', icon: UserIcon },
    { id: 'password', label: '安全与密码', icon: KeyRound },
    { id: 'appearance', label: '外观偏好', icon: Palette },
    { id: 'proxy', label: '全局代理', icon: Globe, adminOnly: true },
    { id: 'models', label: '模型及费率', icon: Coins },
    { id: 'about', label: '关于系统', icon: Info },
]

export function Settings() {
    const { user, updateUser } = useAuth()
    const [params, setParams] = useSearchParams()

    const isAdmin = user?.role === 'admin'
    const visibleSections = SECTIONS.filter((sec) => !sec.adminOnly || isAdmin)
    const activeTab = visibleSections.find((sec) => sec.id === params.get('tab'))?.id ?? 'profile'

    const activeSection = useRef<HTMLButtonElement>(null)
    useEffect(() => {
        const item = activeSection.current
        const nav = item?.parentElement
        if (item && nav && nav.scrollWidth > nav.clientWidth) {
            nav.scrollLeft = item.offsetLeft - (nav.clientWidth - item.offsetWidth) / 2
        }
    }, [activeTab, isAdmin])

    return (
        <div className="space-y-5">
            <PageHeader
                title="系统设置"
                description={isAdmin ? "管理粘性会话、渠道调度、全局代理和个人偏好。" : "管理个人资料、登录密码、界面外观和模型参考定价。"}
            />

            <div className="flex flex-col gap-5 md:flex-row md:items-start">
                {/* Left Section Navigation */}
                <nav
                    aria-label="设置分类"
                    className="relative flex min-w-0 shrink-0 gap-1 overflow-x-auto pb-1 md:w-[210px] md:flex-col md:overflow-visible md:pb-0"
                >
                    {visibleSections.map((sec) => {
                        const Icon = sec.icon
                        const active = activeTab === sec.id
                        return (
                            <button
                                key={sec.id}
                                ref={active ? activeSection : undefined}
                                aria-current={active ? 'page' : undefined}
                                type="button"
                                onClick={() => setParams({ tab: sec.id })}
                                className={cn(
                                    'flex h-[38px] shrink-0 items-center gap-2.5 rounded-[12px] px-3 text-[13.5px] transition-all duration-fast ease-flyme',
                                    active
                                        ? 'bg-surface font-semibold text-tx shadow-item'
                                        : 'font-medium text-tx-2 hover:bg-surface/55 hover:text-tx',
                                )}
                            >
                                <Icon className={cn('h-4 w-4', active ? 'text-acc' : 'text-tx-2')} />
                                <span>{sec.label}</span>
                            </button>
                        )
                    })}
                </nav>

                {/* Right Section Body */}
                <div className="min-w-0 flex-1 space-y-4">
                    {activeTab === 'scheduler' && isAdmin && <SchedulerSettings />}
                    {activeTab === 'profile' && (
                        <ProfileSettings
                            key={user?.id ?? 'guest'}
                            user={user}
                            updateUser={updateUser}
                        />
                    )}
                    {activeTab === 'password' && <PasswordSettings />}
                    {activeTab === 'appearance' && <AppearanceSettings />}
                    {activeTab === 'proxy' && isAdmin && <GlobalProxySettingsPanel />}
                    {activeTab === 'models' && <ModelPricingList />}
                    {activeTab === 'about' && <AboutSection />}
                </div>
            </div>
        </div>
    )
}

function ProfileSettings({
    user,
    updateUser,
}: {
    user: User | null
    updateUser: (user: User) => void
}) {
    const [email, setEmail] = useState(user?.email ?? '')
    const [saving, setSaving] = useState(false)
    const [message, setMessage] = useState('')
    const [error, setError] = useState('')

    const handleSave = async (e: React.FormEvent) => {
        e.preventDefault()
        setMessage('')
        setError('')
        setSaving(true)
        try {
            const updated = await userApi.updateProfile({ email })
            updateUser(updated)
            setMessage('个人资料已更新')
            toast.success('个人资料已更新')
        } catch (err: unknown) {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.error || err.response?.data?.msg
                : undefined
            setError(msg || '更新失败，请稍后重试')
        } finally {
            setSaving(false)
        }
    }

    return (
        <Card>
            <CardHeader className="border-b border-line pb-4">
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <div className="flex items-center gap-3">
                        <Monogram
                            text={user?.username ?? 'U'}
                            tone={user?.role === 'admin' ? 'accent' : 'ok'}
                            dot="ok"
                            size="lg"
                        />
                        <div>
                            <CardTitle>{user?.username || '当前账号'}</CardTitle>
                            <CardDescription>查看只读身份信息并更新联系邮箱</CardDescription>
                        </div>
                    </div>
                    <Badge variant={user?.role === 'admin' ? 'accent' : 'neutral'}>
                        {user?.role === 'admin' ? '管理员' : '普通用户'}
                    </Badge>
                </div>
            </CardHeader>
            <CardContent className="space-y-5 pt-5">
                {/* Distinct Read-Only Account Identity Strip */}
                <div className="grid gap-3 sm:grid-cols-3">
                    <div className="rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                        <div className="text-[11.5px] text-tx-3">用户名（不可修改）</div>
                        <div className="mt-1 font-mono text-[13.5px] font-semibold text-tx">
                            {user?.username || '—'}
                        </div>
                    </div>
                    <div className="rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                        <div className="text-[11.5px] text-tx-3">账号 ID</div>
                        <div className="mt-1 font-mono text-[13.5px] font-semibold text-tx">
                            #{user?.id ?? '—'}
                        </div>
                    </div>
                    <div className="rounded-[12px] bg-surface-2 px-3.5 py-2.5">
                        <div className="text-[11.5px] text-tx-3">权限角色</div>
                        <div className="mt-1 text-[13.5px] font-semibold text-tx">
                            {user?.role === 'admin' ? '管理员 (admin)' : '普通用户 (user)'}
                        </div>
                    </div>
                </div>

                {/* Editable Contact Form */}
                <form onSubmit={handleSave} className="space-y-4 border-t border-line pt-4">
                    {message && (
                        <Alert variant="success">
                            <CheckCircle2 />
                            <AlertDescription>{message}</AlertDescription>
                        </Alert>
                    )}
                    {error && (
                        <Alert variant="destructive">
                            <AlertCircle />
                            <AlertDescription>{error}</AlertDescription>
                        </Alert>
                    )}

                    <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
                        <div className="flex-1 space-y-1.5">
                            <Label htmlFor="settings-email">联系邮箱</Label>
                            <Input
                                id="settings-email"
                                value={email}
                                onChange={(e) => setEmail(e.target.value)}
                                type="email"
                                placeholder="name@example.com"
                            />
                        </div>
                        <Button type="submit" disabled={saving} className="h-[38px] shrink-0 px-5">
                            {saving ? '保存中…' : '保存更改'}
                        </Button>
                    </div>
                </form>
            </CardContent>
        </Card>
    )
}

function PasswordSettings() {
    const [form, setForm] = useState({
        oldPassword: '',
        newPassword: '',
        confirmPassword: '',
    })
    const [saving, setSaving] = useState(false)
    const [message, setMessage] = useState('')
    const [error, setError] = useState('')

    const handleSave = async (e: React.FormEvent) => {
        e.preventDefault()
        setMessage('')
        setError('')

        if (form.newPassword !== form.confirmPassword) {
            setError('两次输入的新密码不一致')
            return
        }

        setSaving(true)
        try {
            await userApi.changePassword({
                oldPassword: form.oldPassword,
                newPassword: form.newPassword,
            })
            setMessage('密码已成功修改')
            toast.success('密码修改成功')
            setForm({ oldPassword: '', newPassword: '', confirmPassword: '' })
        } catch (err: unknown) {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.error || err.response?.data?.msg
                : undefined
            setError(msg || '密码修改失败，请检查当前密码是否正确')
        } finally {
            setSaving(false)
        }
    }

    return (
        <Card>
            <CardHeader className="border-b border-line pb-4">
                <CardTitle>修改登录密码</CardTitle>
                <CardDescription>定期更新密码以保障控制台与 API 密钥管理安全</CardDescription>
            </CardHeader>
            <CardContent className="pt-5">
                <div className="grid gap-6 lg:grid-cols-[1fr_240px]">
                    <form onSubmit={handleSave} className="space-y-4">
                        {message && (
                            <Alert variant="success">
                                <CheckCircle2 />
                                <AlertDescription>{message}</AlertDescription>
                            </Alert>
                        )}
                        {error && (
                            <Alert variant="destructive">
                                <AlertCircle />
                                <AlertDescription>{error}</AlertDescription>
                            </Alert>
                        )}

                        <div className="space-y-1.5">
                            <Label htmlFor="old-pwd" required>
                                当前密码
                            </Label>
                            <Input
                                id="old-pwd"
                                type="password"
                                autoComplete="current-password"
                                value={form.oldPassword}
                                onChange={(e) => setForm({ ...form, oldPassword: e.target.value })}
                                required
                            />
                        </div>
                        <div className="grid gap-4 sm:grid-cols-2">
                            <div className="space-y-1.5">
                                <Label htmlFor="new-pwd" required>
                                    新密码
                                </Label>
                                <Input
                                    id="new-pwd"
                                    type="password"
                                    placeholder="至少 6 位"
                                    autoComplete="new-password"
                                    value={form.newPassword}
                                    onChange={(e) =>
                                        setForm({ ...form, newPassword: e.target.value })
                                    }
                                    required
                                />
                            </div>
                            <div className="space-y-1.5">
                                <Label htmlFor="confirm-pwd" required>
                                    确认新密码
                                </Label>
                                <Input
                                    id="confirm-pwd"
                                    type="password"
                                    placeholder="再次输入新密码"
                                    autoComplete="new-password"
                                    value={form.confirmPassword}
                                    onChange={(e) =>
                                        setForm({ ...form, confirmPassword: e.target.value })
                                    }
                                    required
                                />
                            </div>
                        </div>
                        <Button type="submit" disabled={saving}>
                            {saving ? '提交中…' : '更新密码'}
                        </Button>
                    </form>

                    <div className="flex flex-col justify-between rounded-[14px] bg-surface-2 p-4">
                        <div className="space-y-2.5">
                            <div className="flex items-center gap-2 text-[13px] font-semibold text-tx">
                                <ShieldCheck className="h-4 w-4 text-ok" />
                                安全建议
                            </div>
                            <ul className="space-y-1.5 text-[12px] leading-relaxed text-tx-2">
                                <li>· 密码长度不少于 6 个字符，建议混合大小写字母与数字。</li>
                                <li>· 避免与上游供应商 API Key 或其他平台密码相同。</li>
                                <li>· 修改后当前登录凭证保持有效，下次登录请使用新密码。</li>
                            </ul>
                        </div>
                    </div>
                </div>
            </CardContent>
        </Card>
    )
}

function AppearanceSettings() {
    const { mode, resolved, setMode } = useTheme()

    const options: Array<{
        value: ThemeMode
        title: string
        desc: string
        icon: typeof Sun
    }> = [
        {
            value: 'light',
            title: '浅色外观',
            desc: '冷灰画布与纯白浮起卡片，日间高通透度阅读体验',
            icon: Sun,
        },
        {
            value: 'dark',
            title: '深色外观',
            desc: '低对比度石墨黑背景与柔和电光蓝强调，适合暗光环境',
            icon: Moon,
        },
        {
            value: 'system',
            title: '跟随系统',
            desc: `根据操作系统深浅色偏好自动切换（当前为${resolved === 'dark' ? '深色' : '浅色'}）`,
            icon: Monitor,
        },
    ]

    return (
        <Card>
            <CardHeader className="border-b border-line pb-4">
                <CardTitle>主题与配色</CardTitle>
                <CardDescription>
                    基于 Flyme 12 低饱和配色体系，选择最适合当前环境的外观模式
                </CardDescription>
            </CardHeader>
            <CardContent className="pt-5">
                <div className="grid gap-3 sm:grid-cols-3">
                    {options.map((opt) => {
                        const Icon = opt.icon
                        const selected = mode === opt.value
                        return (
                            <button
                                key={opt.value}
                                type="button"
                                onClick={() => setMode(opt.value)}
                                className={cn(
                                    'flex flex-col items-start rounded-[16px] p-4 text-left transition-all duration-fast ease-flyme',
                                    selected
                                        ? 'bg-acc-soft ring-[1.5px] ring-acc'
                                        : 'bg-surface-2 hover:bg-surface-3/70',
                                )}
                            >
                                <div className="flex w-full items-center justify-between gap-2">
                                    <div className="flex items-center gap-2 text-[14px] font-bold text-tx">
                                        <span
                                            className={cn(
                                                'flex h-4 w-4 items-center justify-center rounded-full border',
                                                selected ? 'border-acc' : 'border-tx-3',
                                            )}
                                        >
                                            {selected && (
                                                <span className="h-2 w-2 rounded-full bg-acc" />
                                            )}
                                        </span>
                                        <span>{opt.title}</span>
                                    </div>
                                    <Icon
                                        className={cn(
                                            'h-4 w-4',
                                            selected ? 'text-acc' : 'text-tx-3',
                                        )}
                                    />
                                </div>
                                <p className="mt-2.5 text-[12.5px] leading-relaxed text-tx-2">
                                    {opt.desc}
                                </p>
                            </button>
                        )
                    })}
                </div>
            </CardContent>
        </Card>
    )
}

const PROXY_PROBE_TARGETS = [
    {
        label: 'OpenAI 认证端点（auth.openai.com）',
        url: 'https://auth.openai.com/.well-known/openid-configuration',
    },
    {
        label: 'ChatGPT Codex 后端（chatgpt.com）',
        url: 'https://chatgpt.com/backend-api/codex',
    },
    {
        label: 'Anthropic API（api.anthropic.com）',
        url: 'https://api.anthropic.com',
    },
    {
        label: 'Anthropic OAuth 认证（console.anthropic.com）',
        url: 'https://console.anthropic.com',
    },
]

function GlobalProxySettingsPanel() {
    const queryClient = useQueryClient()
    const [draft, setDraft] = useState<{
        enabled: boolean
        url: string
        noProxy: string
    } | null>(null)
    const [targetURL, setTargetURL] = useState(PROXY_PROBE_TARGETS[0].url)
    const [probeResult, setProbeResult] = useState<ProxyProbeResult | null>(null)

    const { data, isLoading } = useQuery({
        queryKey: ['admin-proxy-settings'],
        queryFn: proxySettingsApi.get,
    })

    const enabled = draft?.enabled ?? data?.enabled ?? false
    const url = draft?.url ?? data?.url ?? ''
    const noProxy = draft?.noProxy ?? data?.noProxy ?? ''

    const updateDraft = (patch: Partial<{ enabled: boolean; url: string; noProxy: string }>) => {
        setDraft({
            enabled: patch.enabled ?? enabled,
            url: patch.url ?? url,
            noProxy: patch.noProxy ?? noProxy,
        })
    }

    const saveMutation = useMutation({
        mutationFn: proxySettingsApi.update,
        onSuccess: (updated) => {
            setDraft(null)
            queryClient.setQueryData(['admin-proxy-settings'], updated)
            toast.success('全局代理配置已保存并热生效')
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '保存全局代理配置失败')
        },
    })

    const testMutation = useMutation({
        mutationFn: proxySettingsApi.test,
        onSuccess: (res) => {
            setProbeResult(res)
            if (res.ok) {
                toast.success(res.message)
            } else {
                toast.error(res.message)
            }
        },
        onError: (err: unknown) => {
            const msg = isAxiosError<{ error?: string; msg?: string }>(err)
                ? err.response?.data?.msg || err.response?.data?.error
                : undefined
            toast.error(msg || '代理连通性测试失败')
        },
    })

    const handleSave = (e: React.FormEvent) => {
        e.preventDefault()
        saveMutation.mutate({
            enabled,
            url: url.trim(),
            noProxy: noProxy.trim(),
        })
    }

    const handleTest = () => {
        setProbeResult(null)
        const trimmedUrl = url.trim()
        if (enabled && trimmedUrl) {
            testMutation.mutate({ mode: 'custom', proxyURL: trimmedUrl, targetURL })
            return
        }
        testMutation.mutate({ mode: 'global', targetURL })
    }

    return (
        <Card>
            <CardHeader className="border-b border-line pb-4">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                        <CardTitle>全局出站代理</CardTitle>
                        <CardDescription>
                            统一控制网关推理转发、模型列表探测、定价目录以及 OAuth 授权与后台自动刷新链路；支持在单个提供商中覆盖为独立代理或强制直连。
                        </CardDescription>
                    </div>
                    <Badge variant={enabled ? 'ok' : 'neutral'} dot>
                        {enabled ? '已启用' : '未启用'}
                    </Badge>
                </div>
            </CardHeader>
            <CardContent className="space-y-5 pt-5">
                {data?.envFallback && !enabled && (
                    <Alert variant="info">
                        <Info />
                        <AlertDescription>
                            当前全局代理开关处于关闭状态，未指定独立代理的渠道将自动回退进程环境变量代理：
                            <code className="ml-1 font-mono">{data.envFallback}</code>
                        </AlertDescription>
                    </Alert>
                )}

                <form onSubmit={handleSave} className="space-y-4">
                    <div className="flex items-center justify-between rounded-[14px] bg-surface-2 px-4 py-3">
                        <div>
                            <div className="text-[13.5px] font-semibold text-tx">启用全局代理</div>
                            <div className="text-[12px] text-tx-2">
                                所有代理模式为「跟随全局代理」的渠道（含 OAuth 自动刷新）将通过下方代理出口访问上游
                            </div>
                        </div>
                        <Switch
                            checked={enabled}
                            disabled={isLoading}
                            onCheckedChange={(checked) => {
                                updateDraft({ enabled: checked })
                                setProbeResult(null)
                            }}
                            ariaLabel="启用全局代理"
                        />
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="global-proxy-url" required={enabled}>
                            全局代理地址
                        </Label>
                        <Input
                            id="global-proxy-url"
                            className="font-mono"
                            disabled={isLoading}
                            value={url}
                            onChange={(e) => {
                                updateDraft({ url: e.target.value })
                                setProbeResult(null)
                            }}
                            placeholder="http://127.0.0.1:7890 或 socks5://user:pass@127.0.0.1:1080"
                            required={enabled}
                        />
                        <p className="text-[12px] text-tx-3">
                            支持 <code className="font-mono">http://</code>、
                            <code className="font-mono">https://</code>、
                            <code className="font-mono">socks5://</code> 与{' '}
                            <code className="font-mono">socks5h://</code>
                            （SOCKS5 自动远端 DNS 解析，支持携带认证账号密码）。
                        </p>
                    </div>

                    <div className="space-y-1.5">
                        <Label htmlFor="global-no-proxy">绕过列表（No Proxy，可选）</Label>
                        <Input
                            id="global-no-proxy"
                            className="font-mono"
                            disabled={isLoading}
                            value={noProxy}
                            onChange={(e) => updateDraft({ noProxy: e.target.value })}
                            placeholder="localhost,127.0.0.1,10.0.0.0/8,.internal"
                        />
                        <p className="text-[12px] text-tx-3">
                            逗号分隔的主机名、域名后缀（如 <code className="font-mono">.internal</code>
                            ）或 CIDR 网段，命中的目标将不经过全局代理。
                        </p>
                    </div>

                    <div className="rounded-[14px] bg-surface-2 p-4 space-y-3">
                        <div className="text-[13px] font-semibold text-tx">连通性测试</div>
                        <div className="flex flex-col gap-2.5 sm:flex-row sm:items-center">
                            <Select
                                surface="window"
                                value={targetURL}
                                onChange={(e) => setTargetURL(e.target.value)}
                                className="flex-1"
                            >
                                {PROXY_PROBE_TARGETS.map((item) => (
                                    <option key={item.url} value={item.url}>
                                        {item.label}
                                    </option>
                                ))}
                            </Select>
                            <Button
                                type="button"
                                variant="surface"
                                disabled={testMutation.isPending || (enabled && !url.trim())}
                                onClick={handleTest}
                                className="shrink-0"
                            >
                                <Activity
                                    className={testMutation.isPending ? 'animate-pulse' : undefined}
                                />
                                {testMutation.isPending ? '探测中…' : '测试连通性'}
                            </Button>
                        </div>
                        {probeResult && (
                            <Alert variant={probeResult.ok ? 'success' : 'destructive'}>
                                {probeResult.ok ? <CheckCircle2 /> : <AlertCircle />}
                                <AlertDescription>
                                    {probeResult.message}（出口：{probeResult.effectiveProxy}）
                                </AlertDescription>
                            </Alert>
                        )}
                    </div>

                    <div className="flex items-center gap-3 pt-1">
                        <Button type="submit" disabled={saveMutation.isPending || isLoading}>
                            {saveMutation.isPending ? '保存并热重载中…' : '保存并热生效'}
                        </Button>
                        <span className="text-[12px] text-tx-3">
                            保存后持久化到数据库并立即作用于所有全局模式渠道，无需重启服务。
                        </span>
                    </div>
                </form>
            </CardContent>
        </Card>
    )
}

function AboutSection() {
    const features = [
        ['双向协议转换', '原生兼容 OpenAI Chat / Responses 与 Anthropic Messages 接口'],
        ['流式 SSE 透传', '低延迟实时流式响应，完整记录首字时长（TTFT）'],
        ['多模态与工具调用', '统一支持 Function Calling、思考模式与图片视觉输入'],
        ['精准路由与容灾', '支持精确/前缀/通配符路由与加权/故障转移负载均衡'],
        ['细粒度计费与风控', '阶梯上下文定价、密钥额度上限、IP 与模型白名单'],
        ['多维度监控与审计', '实时调用详情审计、用户/密钥/IP 消耗排行与资金流水追踪'],
    ]

    return (
        <div className="space-y-4">
            <Card>
                <CardContent className="flex flex-wrap items-center gap-4 pt-5">
                    <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-[15px] bg-acc text-white shadow-card">
                        <Zap className="h-6 w-6 fill-current" />
                    </div>
                    <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-2">
                            <h3 className="text-[17px] font-bold text-tx">AI Gateway</h3>
                            <Badge variant="accent">Flyme 12 UI</Badge>
                        </div>
                        <p className="mt-1 text-[13px] leading-relaxed text-tx-2">
                            一个高性能、协议无关的通用 AI 网关，为团队与开发者提供统一的 LLM 接入、协议转换、计费和审计能力。
                        </p>
                    </div>
                </CardContent>
            </Card>

            <Card>
                <CardHeader>
                    <CardTitle>核心特性</CardTitle>
                </CardHeader>
                <CardContent className="grid gap-3 sm:grid-cols-2">
                    {features.map(([title, desc]) => (
                        <div key={title} className="rounded-[14px] bg-surface-2 p-3.5">
                            <div className="text-[13px] font-semibold text-tx">{title}</div>
                            <p className="mt-1 text-[12px] leading-relaxed text-tx-2">{desc}</p>
                        </div>
                    ))}
                </CardContent>
            </Card>
        </div>
    )
}
