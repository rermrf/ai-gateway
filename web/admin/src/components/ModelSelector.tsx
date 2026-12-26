import { useEffect, useState } from 'react'
import { isAxiosError } from 'axios'
import { Plus, RefreshCw } from 'lucide-react'

import { providerApi } from '@/api'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input, SearchInput } from '@/components/ui/input'
import type { CreateProviderRequest } from '@/types'

interface ModelSelectorProps {
    provider: CreateProviderRequest
    providerId?: number | null
    oauthConnected?: boolean
    onChange: (models: string[]) => void
}

export function ModelSelector({
    provider,
    providerId,
    oauthConnected,
    onChange,
}: ModelSelectorProps) {
    const { type, authType, baseURL, apiKey, proxyMode, proxyURL, models = [] } = provider
    const isOAuth =
        (type === 'openai' && authType === 'openai_oauth') ||
        (type === 'anthropic' && authType === 'anthropic_oauth')
    const headerPolicy = isOAuth ? undefined : provider.headerPolicy
    const oauthBrand = type === 'anthropic' ? 'Claude' : 'ChatGPT'
    const [refresh, setRefresh] = useState(0)
    const [available, setAvailable] = useState<string[]>([])
    const [search, setSearch] = useState('')
    const [manual, setManual] = useState('')
    const [error, setError] = useState('')
    const proxyReady = proxyMode !== 'custom' || Boolean(proxyURL?.trim())
    const ready = isOAuth
        ? Boolean(providerId && oauthConnected)
        : Boolean(baseURL.trim() && apiKey.trim() && proxyReady)
    const pendingHeaders = Boolean(
        headerPolicy?.set?.some(({ name, value }) => !name || !value.trim()) ||
        headerPolicy?.pass?.some((name) => !name),
    )
    const [fetching, setFetching] = useState(ready)
    const loading = fetching && !pendingHeaders

    useEffect(() => {
        if (!ready || pendingHeaders) return
        const controller = new AbortController()
        const { signal } = controller
        const timer = window.setTimeout(async () => {
            setFetching(true)
            try {
                const ids =
                    isOAuth && providerId
                        ? await providerApi.fetchModelsById(providerId, signal, refresh > 0)
                        : await providerApi.fetchModels(
                              { type, baseURL, apiKey, headerPolicy, proxyMode, proxyURL },
                              signal,
                          )
                if (!signal.aborted) {
                    setAvailable(ids)
                    setError('')
                }
            } catch (err) {
                if (signal.aborted) return
                const message = isAxiosError<{ msg?: string }>(err) && err.response?.data?.msg
                setError(message || '获取模型失败，请检查连接或手动添加模型')
            } finally {
                if (!signal.aborted) setFetching(false)
            }
        }, 600)
        return () => {
            window.clearTimeout(timer)
            controller.abort()
        }
    }, [ready, isOAuth, providerId, type, baseURL, apiKey, headerPolicy, proxyMode, proxyURL, pendingHeaders, refresh])

    const selected = new Set(models)
    const options = [...new Set([...available, ...models])]
    const visible = options.filter((id) =>
        id.toLowerCase().includes(search.trim().toLowerCase()),
    )

    const addManual = () => {
        const ids = manual
            .split(/[,，\n]/)
            .map((id) => id.trim())
            .filter(Boolean)
        if (!ids.length) return
        onChange([...new Set([...models, ...ids])])
        setManual('')
        setSearch('')
    }

    const notReadyHint = isOAuth
        ? providerId
            ? `完成上方 ${oauthBrand} 账号授权后将自动探测订阅可用模型，也可手动添加`
            : `点击「创建并去授权」并绑定 ${oauthBrand} 账号后，将自动探测订阅可用模型`
        : '填写 Base URL 和 API Key 后将自动探测上游模型列表'

    return (
        <fieldset className="min-w-0 space-y-3 rounded-[14px] bg-surface-2 p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                    <span className="text-[13px] font-semibold text-tx">支持的模型</span>
                    <Badge variant={selected.size > 0 ? 'accent' : 'neutral'}>
                        已选 {selected.size} 个
                    </Badge>
                </div>
                <Button
                    type="button"
                    size="sm"
                    variant="surface"
                    disabled={!ready || pendingHeaders || loading}
                    onClick={() => {
                        setError('')
                        setFetching(true)
                        setRefresh((n) => n + 1)
                    }}
                >
                    <RefreshCw className={loading ? 'animate-spin' : undefined} />
                    {loading ? '获取中…' : '重新获取'}
                </Button>
            </div>

            <p
                role="status"
                className={`text-[12px] leading-relaxed ${error ? 'text-err' : 'text-tx-2'}`}
            >
                {pendingHeaders
                    ? '请补全或移除空白请求头，再获取模型'
                    : !ready
                    ? notReadyHint
                    : loading
                      ? '正在获取供应商模型…'
                      : error ||
                        (available.length
                            ? `已探测到 ${available.length} 个模型，请勾选需要开放的模型`
                            : '供应商未返回模型列表，可直接手动添加')}
            </p>

            {options.length > 0 && (
                <>
                    <div className="flex flex-wrap items-center gap-2">
                        <SearchInput
                            surface="window"
                            compact
                            wrapperClassName="min-w-36 flex-1"
                            aria-label="搜索模型"
                            placeholder="搜索已发现的模型…"
                            value={search}
                            onChange={(e) => setSearch(e.target.value)}
                            onClear={() => setSearch('')}
                            onKeyDown={(e) => {
                                if (e.key === 'Enter') e.preventDefault()
                            }}
                        />
                        <Button
                            type="button"
                            variant="surface"
                            size="sm"
                            disabled={!visible.length}
                            onClick={() => onChange([...new Set([...models, ...visible])])}
                        >
                            {search.trim() ? '全选结果' : '全选'}
                        </Button>
                        <Button
                            type="button"
                            variant="surface"
                            size="sm"
                            disabled={!selected.size}
                            onClick={() => onChange([])}
                        >
                            清空
                        </Button>
                    </div>

                    <div className="grid max-h-40 gap-1 overflow-y-auto rounded-[11px] bg-surface p-2 sm:grid-cols-2">
                        {visible.map((id) => (
                            <div
                                key={id}
                                className="flex items-center rounded-[8px] px-2 py-1.5 transition-colors hover:bg-surface-2"
                            >
                                <Checkbox
                                    checked={selected.has(id)}
                                    onCheckedChange={(checked) =>
                                        onChange(
                                            checked
                                                ? [...models, id]
                                                : models.filter((model) => model !== id),
                                        )
                                    }
                                    label={
                                        <span className="break-all font-mono text-[12px]">
                                            {id}
                                        </span>
                                    }
                                    className="w-full"
                                />
                            </div>
                        ))}
                        {!visible.length && (
                            <span className="col-span-full py-4 text-center text-[12px] text-tx-3">
                                没有匹配的模型
                            </span>
                        )}
                    </div>
                </>
            )}

            <div className="flex gap-2">
                <Input
                    surface="window"
                    compact
                    aria-label="手动输入模型"
                    placeholder="手动添加模型 ID，多个用逗号分隔"
                    value={manual}
                    onChange={(e) => setManual(e.target.value)}
                    onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                            e.preventDefault()
                            addManual()
                        }
                    }}
                />
                <Button
                    type="button"
                    variant="surface"
                    disabled={!manual.trim()}
                    onClick={addManual}
                >
                    <Plus />
                    添加
                </Button>
            </div>
        </fieldset>
    )
}
