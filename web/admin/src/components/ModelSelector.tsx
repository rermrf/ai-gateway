import { useEffect, useState } from 'react'
import { isAxiosError } from 'axios'
import { RefreshCw } from 'lucide-react'

import { providerApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import type { CreateProviderRequest } from '@/types'

interface ModelSelectorProps {
    provider: CreateProviderRequest
    onChange: (models: string[]) => void
}

export function ModelSelector({ provider, onChange }: ModelSelectorProps) {
    const { type, baseURL, apiKey, models = [] } = provider
    const [refresh, setRefresh] = useState(0)
    const [available, setAvailable] = useState<string[]>([])
    const [search, setSearch] = useState('')
    const [manual, setManual] = useState('')
    const [error, setError] = useState('')
    const ready = Boolean(baseURL.trim() && apiKey.trim())
    const [loading, setLoading] = useState(ready)

    useEffect(() => {
        if (!ready) return
        const controller = new AbortController()
        const { signal } = controller
        const timer = window.setTimeout(async () => {
            try {
                const ids = await providerApi.fetchModels({ type, baseURL, apiKey }, signal)
                if (!signal.aborted) setAvailable(ids)
            } catch (err) {
                if (signal.aborted) return
                const message = isAxiosError(err) && err.response?.data?.msg
                setError(message || '获取模型失败，请检查连接或手动添加模型')
            } finally {
                if (!signal.aborted) setLoading(false)
            }
        }, refresh ? 0 : 600)
        return () => {
            window.clearTimeout(timer)
            controller.abort()
        }
    }, [ready, type, baseURL, apiKey, refresh])

    const selected = new Set(models)
    const options = [...new Set([...available, ...models])]
    const visible = options.filter(id => id.toLowerCase().includes(search.trim().toLowerCase()))
    const addManual = () => {
        const ids = manual.split(/[,，\n]/).map(id => id.trim()).filter(Boolean)
        onChange([...new Set([...models, ...ids])])
        setManual('')
        setSearch('')
    }

    return (
        <fieldset className="min-w-0 space-y-3 rounded-lg border p-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-sm font-medium">支持的模型 · 已选 {selected.size} 个</span>
                <Button type="button" size="sm" variant="outline" disabled={!ready || loading}
                    onClick={() => {
                        setError('')
                        setLoading(true)
                        setRefresh(n => n + 1)
                    }}>
                    <RefreshCw className={`mr-2 h-3.5 w-3.5 ${loading ? 'animate-spin' : ''}`} />
                    {loading ? '获取中…' : '重新获取'}
                </Button>
            </div>
            <p role="status" className={`text-sm ${error ? 'text-destructive' : 'text-muted-foreground'}`}>
                {!ready ? '填写 Base URL 和 API Key 后自动获取模型' : loading ? '正在获取供应商模型…'
                    : error || (available.length ? `获取到 ${available.length} 个模型，请勾选需要的模型` : '供应商未返回模型，可手动添加')}
            </p>
            {options.length > 0 && <>
                <div className="flex flex-wrap items-center gap-2">
                    <Input className="min-w-32 flex-1" aria-label="搜索模型" placeholder="搜索模型" value={search}
                        onChange={e => setSearch(e.target.value)} onKeyDown={e => { if (e.key === 'Enter') e.preventDefault() }} />
                    <Button type="button" variant="secondary" size="sm" disabled={!visible.length}
                        onClick={() => onChange([...new Set([...models, ...visible])])}>
                        {search.trim() ? '全选搜索结果' : '全选'}
                    </Button>
                    <Button type="button" variant="ghost" size="sm" disabled={!selected.size}
                        onClick={() => onChange([])}>清空选择</Button>
                </div>
                <div className="grid max-h-60 gap-1 overflow-y-auto sm:grid-cols-2">
                    {visible.map(id => (
                        <label key={id} className="flex cursor-pointer items-center gap-2 rounded px-2 py-1.5 text-sm hover:bg-muted">
                            <input type="checkbox" checked={selected.has(id)} onChange={e => onChange(
                                e.target.checked ? [...models, id] : models.filter(model => model !== id),
                            )} />
                            <span className="break-all">{id}</span>
                        </label>
                    ))}
                    {!visible.length && <span className="text-sm text-muted-foreground">没有匹配的模型</span>}
                </div>
            </>}
            <div className="flex gap-2">
                <Input aria-label="手动输入模型" placeholder="手动输入模型 ID，多个用逗号分隔" value={manual}
                    onChange={e => setManual(e.target.value)} onKeyDown={e => {
                        if (e.key === 'Enter') {
                            e.preventDefault()
                            addManual()
                        }
                    }} />
                <Button type="button" variant="outline" disabled={!manual.trim()} onClick={addManual}>添加模型</Button>
            </div>
        </fieldset>
    )
}
