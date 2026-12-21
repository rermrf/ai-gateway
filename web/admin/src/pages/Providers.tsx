import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2, Edit, Check, X } from 'lucide-react'

import { ModelSelector } from '@/components/ModelSelector'
import { providerApi } from '@/api'
import type { Provider, CreateProviderRequest } from '@/types'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'

const protocolNames = {
    auto: '自动（支持两种协议）',
    chat_completions: '仅 Chat Completions',
    responses: '仅 Responses',
}

export function Providers() {
    const queryClient = useQueryClient()
    const [connectionVersion, setConnectionVersion] = useState(0)
    const [editingURL, setEditingURL] = useState(false)
    const [useDynamicModels, setUseDynamicModels] = useState(false)
    const [showForm, setShowForm] = useState(false)
    const [editingId, setEditingId] = useState<number | null>(null)
    const [formData, setFormData] = useState<CreateProviderRequest>({
        name: '',
        type: 'openai',
        apiKey: '',
        baseURL: '',
        models: [],
        timeoutMs: 60000,
        isDefault: false,
        enabled: true,
    })

    const { data: providers, isLoading } = useQuery({
        queryKey: ['providers'],
        queryFn: providerApi.list,
    })

    const createMutation = useMutation({
        mutationFn: providerApi.create,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['providers'] })
            setShowForm(false)
            resetForm()
        },
    })

    const updateMutation = useMutation({
        mutationFn: ({ id, data }: { id: number; data: CreateProviderRequest }) =>
            providerApi.update(id, data),
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['providers'] })
            setEditingId(null)
            resetForm()
        },
    })

    const deleteMutation = useMutation({
        mutationFn: providerApi.delete,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['providers'] })
        },
    })

    const resetForm = () => {
        setEditingURL(false)
        setUseDynamicModels(false)
        setFormData({
            name: '',
            type: 'openai',
            apiKey: '',
            baseURL: '',
            models: [],
            timeoutMs: 60000,
            isDefault: false,
            enabled: true,
        })
    }

    const startEdit = (provider: Provider) => {
        setEditingURL(false)
        setUseDynamicModels(!provider.models?.length)
        setConnectionVersion(v => v + 1)
        setEditingId(provider.id)
        setFormData({
            name: provider.name,
            type: provider.type,
            openaiProtocol: provider.openaiProtocol || 'auto',
            apiKey: provider.apiKey,
            baseURL: provider.baseURL,
            models: provider.models || [],
            timeoutMs: provider.timeoutMs,
            isDefault: provider.isDefault,
            enabled: provider.enabled,
        })
    }

    const changeConnection = (field: 'type' | 'baseURL' | 'apiKey', value: string) => {
        // 连接变更时取消旧请求，避免向新地址自动发送已有密钥。
        setConnectionVersion(v => v + 1)
        setFormData(prev => ({
            ...prev,
            ...(field === 'type' ? { baseURL: '', apiKey: '', models: [], openaiProtocol: 'auto' as const } : {}),
            ...(field === 'baseURL' && prev.baseURL && !editingURL ? { apiKey: '' } : {}),
            [field]: value.trim(),
        }))
        if (field === 'baseURL') setEditingURL(true)
    }

    const hasModels = Boolean(formData.models?.length)
    const canSave = hasModels || useDynamicModels
    const handleSubmit = (e: React.FormEvent) => {
        e.preventDefault()
        if (!canSave) return
        if (editingId) {
            updateMutation.mutate({ id: editingId, data: formData })
        } else {
            createMutation.mutate(formData)
        }
    }

    return (
        <div className="space-y-6">
            <div className="flex items-center justify-between">
                <h2 className="text-2xl font-bold">提供商管理</h2>
                <Button onClick={() => setShowForm(true)} disabled={showForm || editingId !== null}>
                    <Plus className="mr-2 h-4 w-4" />
                    添加提供商
                </Button>
            </div>

            {/* 创建/编辑表单 */}
            {(showForm || editingId) && (
                <Card>
                    <CardHeader>
                        <CardTitle>{editingId ? '编辑提供商' : '添加提供商'}</CardTitle>
                    </CardHeader>
                    <CardContent>
                        <form onSubmit={handleSubmit} className="space-y-4">
                            <div className="grid gap-4 md:grid-cols-2">
                                <div>
                                    <label className="text-sm font-medium">名称</label>
                                    <Input
                                        value={formData.name}
                                        onChange={(e) => setFormData({ ...formData, name: e.target.value })}
                                        placeholder="my-openai"
                                        required
                                    />
                                </div>
                                <div>
                                    <label className="text-sm font-medium">类型</label>
                                    <select
                                        className="flex h-9 w-full rounded-md border border-input bg-transparent px-3 py-1 text-sm shadow-sm"
                                        value={formData.type}
                                        onChange={(e) => changeConnection('type', e.target.value)}
                                    >
                                        <option value="openai">OpenAI</option>
                                        <option value="anthropic">Anthropic</option>
                                    </select>
                                </div>
                                <div>
                                    <label htmlFor="provider-url" className="text-sm font-medium">Base URL</label>
                                    <Input
                                        id="provider-url"
                                        type="url"
                                        value={formData.baseURL}
                                        onChange={e => changeConnection('baseURL', e.target.value)}
                                        onBlur={() => setEditingURL(false)}
                                        placeholder={formData.type === 'anthropic' ? 'https://api.anthropic.com' : 'https://api.openai.com/v1'}
                                        required
                                    />
                                </div>
                                <div>
                                    <label htmlFor="provider-key" className="text-sm font-medium">API Key</label>
                                    <Input
                                        id="provider-key"
                                        type="password"
                                        autoComplete="new-password"
                                        value={formData.apiKey}
                                        onChange={e => changeConnection('apiKey', e.target.value)}
                                        placeholder="请输入 API Key"
                                        required
                                    />
                                </div>
                                <div>
                                    <label className="text-sm font-medium">超时时间 (ms)</label>
                                    <Input
                                        type="number"
                                        value={formData.timeoutMs}
                                        onChange={(e) => setFormData({ ...formData, timeoutMs: parseInt(e.target.value) })}
                                    />
                                </div>
                                <div className="flex items-center gap-4 pt-6">
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={formData.isDefault}
                                            onChange={(e) => setFormData({ ...formData, isDefault: e.target.checked })}
                                        />
                                        <span className="text-sm">默认</span>
                                    </label>
                                    <label className="flex items-center gap-2">
                                        <input
                                            type="checkbox"
                                            checked={formData.enabled}
                                            onChange={(e) => setFormData({ ...formData, enabled: e.target.checked })}
                                        />
                                        <span className="text-sm">启用</span>
                                    </label>
                                </div>
                            </div>
                            {formData.type === 'openai' && (
                                <div className="space-y-1">
                                    <label htmlFor="upstream-protocol" className="text-sm font-medium">上游接口</label>
                                    <select
                                        id="upstream-protocol"
                                        className="flex h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm shadow-sm"
                                        value={formData.openaiProtocol || 'auto'}
                                        onChange={e => setFormData({ ...formData, openaiProtocol: e.target.value as Provider['openaiProtocol'] })}
                                    >
                                        {Object.entries(protocolNames).map(([value, label]) => (
                                            <option key={value} value={value}>{label}</option>
                                        ))}
                                    </select>
                                    <p className="text-xs text-muted-foreground">
                                        自动模式按客户端协议转发，Anthropic 请求转为 Chat。上游只支持一种接口时，请选择对应接口以启用转换。
                                    </p>
                                </div>
                            )}
                            <ModelSelector
                                key={`${connectionVersion}-${editingURL}`}
                                provider={editingURL ? { ...formData, baseURL: '' } : formData}
                                onChange={models => {
                                    setUseDynamicModels(false)
                                    setFormData(prev => ({ ...prev, models }))
                                }}
                            />
                            {!hasModels && (
                                <label className="flex items-center gap-2 text-sm text-muted-foreground">
                                    <input type="checkbox" checked={useDynamicModels}
                                        onChange={e => setUseDynamicModels(e.target.checked)} />
                                    不指定模型，查询时动态获取上游全部模型
                                </label>
                            )}
                            <div className="flex gap-2">
                                <Button type="submit" disabled={!canSave || createMutation.isPending || updateMutation.isPending}>
                                    <Check className="mr-2 h-4 w-4" />
                                    保存
                                </Button>
                                <Button
                                    type="button"
                                    variant="outline"
                                    onClick={() => {
                                        setShowForm(false)
                                        setEditingId(null)
                                        resetForm()
                                    }}
                                >
                                    <X className="mr-2 h-4 w-4" />
                                    取消
                                </Button>
                            </div>
                        </form>
                    </CardContent>
                </Card>
            )}

            {/* 提供商列表 */}
            <Card>
                <CardHeader>
                    <CardTitle>提供商列表</CardTitle>
                </CardHeader>
                <CardContent>
                    {isLoading ? (
                        <div className="text-center py-8 text-muted-foreground">加载中...</div>
                    ) : !providers?.length ? (
                        <div className="text-center py-8 text-muted-foreground">暂无提供商</div>
                    ) : (
                        <div className="overflow-x-auto">
                            <table className="w-full">
                                <thead>
                                    <tr className="border-b text-left text-sm text-muted-foreground">
                                        <th className="pb-3 font-medium">名称</th>
                                        <th className="pb-3 font-medium">类型</th>
                                        <th className="pb-3 font-medium">Base URL</th>
                                        <th className="pb-3 font-medium">状态</th>
                                        <th className="pb-3 font-medium">操作</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {providers.map((provider) => (
                                        <tr key={provider.id} className="border-b last:border-0">
                                            <td className="py-3 font-medium">{provider.name}</td>
                                            <td className="py-3">
                                                <span className="rounded-full bg-secondary px-2 py-1 text-xs">
                                                    {provider.type}
                                                </span>
                                                {provider.type === 'openai' && (
                                                    <div className="mt-1 text-xs text-muted-foreground">
                                                        {protocolNames[provider.openaiProtocol || 'auto']}
                                                    </div>
                                                )}
                                            </td>
                                            <td className="py-3 text-sm text-muted-foreground">
                                                {provider.baseURL}
                                            </td>
                                            <td className="py-3">
                                                <span
                                                    className={`rounded-full px-2 py-1 text-xs ${provider.enabled
                                                        ? 'bg-green-100 text-green-700'
                                                        : 'bg-red-100 text-red-700'
                                                        }`}
                                                >
                                                    {provider.enabled ? '启用' : '禁用'}
                                                </span>
                                                {provider.isDefault && (
                                                    <span className="ml-2 rounded-full bg-blue-100 px-2 py-1 text-xs text-blue-700">
                                                        默认
                                                    </span>
                                                )}
                                            </td>
                                            <td className="py-3">
                                                <div className="flex gap-2">
                                                    <Button
                                                        size="sm"
                                                        variant="ghost"
                                                        onClick={() => startEdit(provider)}
                                                    >
                                                        <Edit className="h-4 w-4" />
                                                    </Button>
                                                    <Button
                                                        size="sm"
                                                        variant="ghost"
                                                        onClick={() => deleteMutation.mutate(provider.id)}
                                                        disabled={deleteMutation.isPending}
                                                    >
                                                        <Trash2 className="h-4 w-4 text-destructive" />
                                                    </Button>
                                                </div>
                                            </td>
                                        </tr>
                                    ))}
                                </tbody>
                            </table>
                        </div>
                    )}
                </CardContent>
            </Card>
        </div>
    )
}
