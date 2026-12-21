import { ChevronDown, Plus, SlidersHorizontal, X } from 'lucide-react'

import { Button } from '@/components/ui/button'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { HeaderPolicy, Provider } from '@/types'

const labels: Record<HeaderPolicy['mode'], string> = {
    auto: '自动识别',
    minimal: '最小透传',
    codex: 'Codex',
    claude_code: 'Claude Code',
    custom: '自定义白名单',
    account_lock: '锁定账号画像',
    official_only: '按客户端标识筛选',
}

const oauthLabels: Partial<Record<HeaderPolicy['mode'], string>> = {
    auto: '自动识别 + 画像兜底',
    account_lock: '锁定账号画像',
    official_only: '按客户端标识筛选',
}

interface Props {
    policy: HeaderPolicy
    type: string
    protocol: Provider['openaiProtocol']
    oauth: boolean
    onChange: (policy: HeaderPolicy) => void
}

export function ProviderHeaders({ policy, type, protocol, oauth, onChange }: Props) {
    const { mode, pass = [], set = [] } = policy
    const anthropic = type === 'anthropic'
    const chatOnly = !anthropic && protocol === 'chat_completions'
    const limitReached = pass.length + set.length >= 32
    const officialName = anthropic ? 'Claude Code' : 'Codex'
    const isLegacyOAuthMode = oauth && mode !== 'auto' && mode !== 'account_lock' && mode !== 'official_only'

    const descriptions: Record<HeaderPolicy['mode'], string> = oauth
        ? {
              auto: `原生请求的标识符合 ${officialName} 特征时使用客户端提供的身份头。其他请求和模型探测使用渠道默认值。`,
              account_lock: `统一使用渠道配置的 ${officialName} 标识。同协议请求仍可透传协议版本、Beta 和功能头。`,
              official_only: `只接受协议和请求头符合 ${officialName} 特征的请求。负载均衡组会跳过不匹配的渠道。请求头由客户端提供，不能证明客户端身份。`,
              minimal: '兼容旧配置。透传同协议的版本和 Beta 头，客户端标识使用渠道默认值。',
              codex: '兼容旧配置。原生 Responses 请求匹配 Codex 标识时透传对应的客户端头。',
              claude_code: '兼容旧配置。原生 Messages 请求匹配 Claude Code 标识时透传对应的客户端头。',
              custom: '兼容旧配置。按下方白名单透传，未识别的客户端保留渠道默认标识。',
          }
        : {
              auto: chatOnly
                  ? 'Chat Completions 仅透传协议头。切换到 Responses 可自动识别 Codex。'
                  : anthropic
                    ? '原生 Messages 请求识别到 Claude Code 时，透传客户端标识与 SDK 版本信息。'
                    : '原生 Responses 请求识别到 Codex 时，透传客户端标识、请求 ID 和功能标记。',
              minimal: '仅透传同协议的版本和 Beta 请求头，保留旧渠道行为。',
              codex: '所有原生 Responses 请求都按 Codex 白名单转发已有的 User-Agent、Originator、请求 ID 和功能标记。',
              claude_code: '所有原生 Messages 请求都按 Claude Code 白名单转发已有的 User-Agent、X-App 和 SDK 信息。',
              custom: '除协议头外，仅同协议请求会转发下方指定的客户端请求头。每行填写一个完整名称。',
              account_lock: '仅 OAuth 订阅渠道支持锁定账号画像。',
              official_only: '仅 OAuth 订阅渠道支持官方客户端门禁。',
          }

    const summaryLabel = (oauth ? oauthLabels[mode] : undefined) ?? labels[mode]
    const updateFixed = (index: number, patch: Partial<(typeof set)[number]>) => {
        onChange({
            ...policy,
            set: set.map((entry, i) => i === index ? { ...entry, ...patch } : entry),
        })
    }

    return (
        <details className="group min-w-0 rounded-[14px] bg-surface-2">
            <summary className="flex cursor-pointer list-none items-center gap-2 rounded-[14px] px-4 py-3 text-[13px] text-tx focus-visible:outline-acc [&::-webkit-details-marker]:hidden">
                <SlidersHorizontal className="size-4 text-tx-2" />
                <span className="font-semibold">请求头设置</span>
                <span className="ml-auto text-[12px] text-tx-2">
                    {summaryLabel}{set.length > 0 && ` · ${set.length} 个固定值`}
                </span>
                <ChevronDown className="size-4 text-tx-3 transition-transform group-open:rotate-180" />
            </summary>
            <div className="space-y-3.5 px-4 pb-4">
                <div className="space-y-1.5">
                    <Label htmlFor="header-policy">{oauth ? 'OAuth 客户端画像策略' : '透传策略'}</Label>
                    <Select
                        id="header-policy"
                        surface="window"
                        value={mode}
                        onChange={(e) => {
                            const next = e.target.value as HeaderPolicy['mode']
                            if (mode !== next) onChange({ ...policy, mode: next, pass: [] })
                        }}
                    >
                        {oauth ? (
                            <>
                                <option value="auto">自动识别 + 画像兜底（单人推荐）</option>
                                <option value="account_lock">锁定账号画像（共享池推荐）</option>
                                <option value="official_only">仅匹配 {officialName} 标识</option>
                                {isLegacyOAuthMode && (
                                    <option value={mode}>兼容模式：{labels[mode]}</option>
                                )}
                            </>
                        ) : (
                            <>
                                <option value="auto">自动识别</option>
                                <option value="minimal">最小透传</option>
                                {anthropic ? (
                                    <option value="claude_code">Claude Code</option>
                                ) : (
                                    <option value="codex" disabled={chatOnly}>Codex</option>
                                )}
                                <option value="custom">自定义白名单</option>
                            </>
                        )}
                    </Select>
                    <p className="text-[12px] leading-5 text-tx-2">{descriptions[mode]}</p>
                </div>
                {mode === 'custom' && (
                    <div className="space-y-2">
                        <div className="flex items-center justify-between">
                            <Label>客户端透传</Label>
                            <Button type="button" variant="surface" size="sm" disabled={limitReached}
                                onClick={() => onChange({ ...policy, pass: [...pass, ''] })}>
                                <Plus />添加名称
                            </Button>
                        </div>
                        {pass.map((name, i) => (
                            <div key={i} className="flex items-center gap-2">
                                <Input compact surface="window" required maxLength={100}
                                    aria-label={`透传名称 ${i + 1}`} placeholder="X-Client-Request-Id"
                                    className="min-w-0 font-mono" value={name}
                                    onChange={(e) => onChange({ ...policy, pass: pass.map((n, j) => i === j ? e.target.value.trim() : n) })}
                                />
                                <Button type="button" variant="ghost" size="iconSm" aria-label={`移除透传名称 ${i + 1}`}
                                    onClick={() => onChange({ ...policy, pass: pass.filter((_, j) => j !== i) })}>
                                    <X />
                                </Button>
                            </div>
                        ))}
                    </div>
                )}
                <div className="space-y-2 border-t border-line pt-3">
                    <div className="flex items-center justify-between">
                        <Label>固定上游请求头</Label>
                        <Button type="button" variant="surface" size="sm" disabled={limitReached}
                            onClick={() => onChange({ ...policy, set: [...set, { name: '', value: '' }] })}>
                            <Plus />添加固定值
                        </Button>
                    </div>
                    {set.map((entry, i) => (
                        <div key={i} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto]">
                            <Input compact surface="window" required maxLength={100}
                                aria-label={`固定名称 ${i + 1}`} placeholder="X-App-Name"
                                className="min-w-0 font-mono" value={entry.name}
                                onChange={(e) => updateFixed(i, { name: e.target.value.trim() })}
                            />
                            <Input compact surface="window" required maxLength={2048} autoComplete="off"
                                aria-label={`固定值 ${i + 1}`} placeholder="AI-Gateway"
                                className="col-start-1 min-w-0 font-mono sm:col-auto" value={entry.value}
                                onChange={(e) => updateFixed(i, { value: e.target.value })}
                            />
                            <Button type="button" variant="ghost" size="iconSm" aria-label={`移除固定值 ${i + 1}`}
                                className="col-start-2 row-start-1 sm:col-auto sm:row-auto"
                                onClick={() => onChange({ ...policy, set: set.filter((_, j) => j !== i) })}>
                                <X />
                            </Button>
                        </div>
                    ))}
                    <p className="text-[12px] leading-5 text-tx-2">
                        固定值优先于客户端同名头，适用于推理和模型探测。{oauth && '订阅模型探测使用已保存的配置。'}
                        仅填写非敏感信息，固定值对管理员可见。认证、会话和连接控制头由网关管理。
                    </p>
                </div>
            </div>
        </details>
    )
}
