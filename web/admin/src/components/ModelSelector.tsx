import { useEffect, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'
import { Plus, RefreshCw } from 'lucide-react'

import { providerApi } from '@/api'
import { invalidateModelLists, modelFailureText, modelLoadError, modelOrigin, subscriptionModelsApi } from '@/api/subscriptionModels'
import type { ModelDirectory } from '@/api/subscriptionModels'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input, SearchInput } from '@/components/ui/input'
import { formatDateTime } from '@/lib/oauthStatus'
import type { CreateProviderRequest } from '@/types'

interface ModelSelectorProps {
    provider: CreateProviderRequest
    providerId?: number | null
    oauthConnected?: boolean
    onChange: (models: string[]) => void
}

interface ModelOptions {
    ids: string[]
    directory?: ModelDirectory
}

async function loadSubscription(id: number, signal: AbortSignal, refresh: boolean): Promise<ModelOptions> {
    try {
        const directory = await subscriptionModelsApi.load(id, refresh, signal)
        return { directory, ids: directory.models?.map(model => model.id) ?? [] }
    } catch (err) {
        // 停用等未装载的渠道没有运行时目录，仍可用已保存的 OAuth 凭据独立探测。
        if (signal.aborted || !isAxiosError(err) || err.response?.status !== 404) throw err
        return { ids: await providerApi.fetchModelsById(id, signal, refresh) }
    }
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
    const client = useQueryClient()
    const [{ ids: available, directory }, setOptions] = useState<ModelOptions>({ ids: [] })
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
                let result: ModelOptions
                if (isOAuth && providerId) {
                    result = await loadSubscription(providerId, signal, refresh > 0)
                } else {
                    const ids = await providerApi.fetchModels(
                        { type, baseURL, apiKey, headerPolicy, proxyMode, proxyURL },
                        signal,
                    )
                    result = { ids }
                }
                if (!signal.aborted) {
                    setOptions(result)
                    setError('')
                    if (result.directory) invalidateModelLists(client)
                }
            } catch (err) {
                if (signal.aborted) return
                setError(modelLoadError(err))
            } finally {
                if (!signal.aborted) setFetching(false)
            }
        }, 600)
        return () => {
            window.clearTimeout(timer)
            controller.abort()
        }
    }, [client, ready, isOAuth, providerId, type, baseURL, apiKey, headerPolicy, proxyMode, proxyURL, pendingHeaders, refresh])

    const selected = new Set(models)
    const discovered = new Set(available)
    const options = [...new Set([
        ...available, ...models, ...(directory?.fixed ?? []),
        ...Object.keys(directory?.checks ?? {}), ...(directory?.candidates ?? []),
    ])]
    const visible = options.filter((id) =>
        id.toLowerCase().includes(search.trim().toLowerCase()),
    )
    // 预设和已被拒绝的模型不能随目录批量勾选。
    const bulk = directory ? visible.filter(id => discovered.has(id) && directory.checks?.[id]?.available !== false) : visible
    const failure = directory && modelFailureText(directory, type)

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
                className={`text-[12px] leading-relaxed ${error ? 'text-err' : failure ? 'text-warn' : 'text-tx-2'}`}
            >
                {pendingHeaders
                    ? '请补全或移除空白请求头，再获取模型'
                    : !ready
                    ? notReadyHint
                    : loading
                      ? '正在获取供应商模型…'
                      : error || failure ||
                        (available.length
                            ? `已探测到 ${available.length} 个模型，请勾选需要开放的模型`
                            : '供应商未返回模型列表，可直接手动添加')}
            </p>
            {directory && (
                <p className="text-[12px] leading-relaxed text-tx-2">
                    使用已保存的连接配置。当前开放 {directory.effective?.length ?? 0} 个模型，预设不代表实际权限。
                    {directory.syncedAt && ` 上次同步 ${formatDateTime(directory.syncedAt)}。`}
                    {directory.retryAt && ` 可按需重试时间 ${formatDateTime(directory.retryAt)}。`}
                </p>
            )}

            {options.length > 0 && (
                <>
                    <div className="flex flex-wrap items-center gap-2">
                        <SearchInput
                            surface="window"
                            compact
                            wrapperClassName="min-w-36 flex-1"
                            aria-label="搜索模型"
                            placeholder="搜索模型 ID…"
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
                            disabled={!bulk.length}
                            onClick={() => onChange([...new Set([...models, ...bulk])])}
                        >
                            {directory ? '全选目录' : search.trim() ? '全选结果' : '全选'}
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
                                className="flex min-w-0 items-center gap-1 rounded-[8px] px-2 py-1.5 transition-colors hover:bg-surface-2"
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
                                    className="min-w-0 flex-1"
                                />
                                {directory && (directory.checks?.[id]
                                    ? <Badge variant={directory.checks[id].available ? 'ok' : 'err'}>
                                        {directory.checks[id].available ? '已验证' : '上游已拒绝'}
                                    </Badge>
                                    : <Badge>{modelOrigin(directory, id, discovered.has(id))}</Badge>)}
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
