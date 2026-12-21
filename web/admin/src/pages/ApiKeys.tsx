import { useState } from 'react'
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus, Trash2, Pencil, Copy } from 'lucide-react'
import { toast } from 'sonner'

import { apiKeyApi, adminApiKeyApi } from '@/api'
import type { APIKey } from '@/types'
import { ApiKeyEditor } from '@/components/ApiKeyEditor'
import { useAuth } from '@/contexts/AuthContext'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'

interface ApiKeysProps {
    mode?: 'user' | 'admin'
}

export function ApiKeys({ mode = 'user' }: ApiKeysProps) {
    const isAdmin = mode === 'admin'
    const queryClient = useQueryClient()
    const { user } = useAuth()
    const [editor, setEditor] = useState<APIKey | 'new' | null>(null)
    const [newKey, setNewKey] = useState<string | null>(null)
    const { data: keys, isLoading, isError } = useQuery({
        queryKey: ['api-keys', mode, user?.id],
        queryFn: isAdmin ? adminApiKeyApi.list : apiKeyApi.list,
        staleTime: 0,
    })

    const deleteMutation = useMutation({
        mutationFn: isAdmin ? adminApiKeyApi.delete : apiKeyApi.delete,
        onSuccess: () => {
            queryClient.invalidateQueries({ queryKey: ['api-keys'] })
        },
    })

    const copyKey = async (keyOrId: string | number) => {
        if (!navigator.clipboard) {
            toast.error('浏览器无法访问剪贴板，请使用 HTTPS 或 localhost')
            return
        }
        try {
            if (typeof keyOrId === 'string') {
                await navigator.clipboard.writeText(keyOrId)
            } else if (typeof ClipboardItem !== 'undefined' && navigator.clipboard.write) {
                // 在点击事件中立即发起写入，避免等待接口时丢失浏览器的用户手势权限。
                const text = apiKeyApi.reveal(keyOrId).then(key => new Blob([key], { type: 'text/plain' }))
                await navigator.clipboard.write([new ClipboardItem({ 'text/plain': text })])
            } else {
                await navigator.clipboard.writeText(await apiKeyApi.reveal(keyOrId))
            }
            toast.success('完整密钥已复制')
        } catch {
            toast.error('复制失败，请检查网络和剪贴板权限后重试')
        }
    }

    return (
        <div className="space-y-6">
            <div className="flex items-center justify-between">
                <h2 className="text-2xl font-bold">{isAdmin ? '系统密钥管理' : 'API 密钥管理'}</h2>
                {!isAdmin && (
                    <Button onClick={() => { setEditor('new'); setNewKey(null) }}>
                        <Plus className="mr-2 h-4 w-4" />
                        创建密钥
                    </Button>
                )}
            </div>

            {/* 新创建的密钥显示 (User Only) */}
            {newKey && !isAdmin && (
                <Card className="border-green-200 bg-green-50">
                    <CardHeader>
                        <CardTitle className="text-green-700">密钥创建成功</CardTitle>
                    </CardHeader>
                    <CardContent>
                        <p className="text-sm text-green-600 mb-2">
                            完整密钥仅在此处显示，之后可点击列表中的密钥复制。
                        </p>
                        <div className="flex items-center gap-2 p-3 bg-white rounded-md border">
                            <button type="button" className="flex-1 cursor-pointer break-all text-left font-mono text-sm"
                                onClick={() => copyKey(newKey)} title="复制完整密钥">
                                {newKey}
                            </button>
                            <Button size="sm" variant="outline" aria-label="复制新密钥" onClick={() => copyKey(newKey)}>
                                <Copy className="h-4 w-4" />
                            </Button>
                        </div>
                        <Button
                            className="mt-4"
                            variant="outline"
                            onClick={() => setNewKey(null)}
                        >
                            完成
                        </Button>
                    </CardContent>
                </Card>
            )}

            {editor && !isAdmin && (
                <ApiKeyEditor
                    apiKey={editor === 'new' ? undefined : editor}
                    onClose={() => setEditor(null)}
                    onSaved={value => {
                        setEditor(null)
                        setNewKey(value ?? null)
                        queryClient.invalidateQueries({ queryKey: ['api-keys'] })
                    }}
                />
            )}

            <Card>
                <CardHeader>
                    <CardTitle>密钥列表</CardTitle>
                </CardHeader>
                <CardContent>
                    {isLoading ? (
                        <div className="text-center py-8 text-muted-foreground">加载中...</div>
                    ) : isError ? (
                        <div className="py-8 text-center text-destructive">密钥加载失败，请刷新重试</div>
                    ) : !keys?.length ? (
                        <div className="text-center py-8 text-muted-foreground">暂无 API 密钥</div>
                    ) : (
                        <div className="overflow-x-auto">
                            <table className="w-full whitespace-nowrap text-sm [&_td]:pr-5 [&_th]:pr-5">
                                <thead>
                                    <tr className="border-b text-left text-sm text-muted-foreground">
                                        <th className="pb-3 font-medium">名称</th>
                                        <th className="pb-3 font-medium">密钥</th>
                                        <th className="pb-3 font-medium">状态</th>
                                        <th className="pb-3 font-medium">额度使用 (已用 / 总额)</th>
                                        <th className="pb-3 font-medium">访问限制</th>
                                        <th className="pb-3 font-medium">有效期</th>
                                        <th className="pb-3 font-medium">创建时间</th>
                                        <th className="pb-3 font-medium">操作</th>
                                    </tr>
                                </thead>
                                <tbody>
                                    {keys.map((key) => (
                                        <tr key={key.id} className="border-b last:border-0">
                                            <td className="py-3 font-medium">{key.name}</td>
                                            <td className="py-3 font-mono text-sm text-muted-foreground">
                                                {isAdmin ? key.key : (
                                                    <button
                                                        type="button"
                                                        className="inline-flex cursor-pointer items-center gap-2 rounded py-1 hover:text-primary focus-visible:ring-2 focus-visible:ring-ring"
                                                        title="点击复制完整密钥"
                                                        aria-label={`复制 ${key.name} 的完整密钥`}
                                                        onClick={() => copyKey(key.id)}
                                                    >
                                                        {key.key}
                                                        <Copy className="h-3.5 w-3.5" />
                                                    </button>
                                                )}
                                            </td>
                                            <td className="py-3">
                                                <span
                                                    className={`rounded-full px-2 py-1 text-xs ${key.enabled
                                                        ? 'bg-green-100 text-green-700'
                                                        : 'bg-red-100 text-red-700'
                                                        }`}
                                                >
                                                    {key.enabled ? '有效' : '已禁用'}
                                                </span>
                                            </td>
                                            <td className="py-3 text-sm">
                                                {key.quota === null ? (
                                                    <span className="group relative inline-flex items-center">
                                                        <button type="button" aria-describedby={`used-${key.id}`}
                                                            className="cursor-help text-green-700 underline decoration-dotted underline-offset-4 dark:text-green-400">
                                                            无限
                                                        </button>
                                                        <span id={`used-${key.id}`} role="tooltip"
                                                            className="pointer-events-none invisible absolute left-full z-10 ml-2 rounded-md bg-foreground px-2.5 py-1.5 text-xs tabular-nums text-background shadow-md group-hover:visible group-focus-within:visible">
                                                            已用额度 {key.usedAmount.toFixed(4)}
                                                        </span>
                                                    </span>
                                                ) : (
                                                    <span>
                                                        {key.usedAmount.toFixed(4)} / {key.quota.toFixed(2)}
                                                        {key.usedAmount >= key.quota && (
                                                            <span className="ml-2 text-red-500 text-xs">(已超限)</span>
                                                        )}
                                                    </span>
                                                )}
                                            </td>
                                            <td className="py-3 text-xs text-muted-foreground">
                                                <div title={key.allowedIps?.join('、')}>IP · {key.allowedIps?.length ? `${key.allowedIps.length} 条` : '不限'}</div>
                                                <div title={key.allowedModels?.join('、')}>模型 · {key.allowedModels?.length ? `${key.allowedModels.length} 个` : '不限'}</div>
                                            </td>
                                            <td className="py-3 text-sm text-muted-foreground">
                                                {key.expiresAt ? new Date(key.expiresAt).toLocaleString() : '永久有效'}
                                            </td>
                                            <td className="py-3 text-sm text-muted-foreground">
                                                {new Date(key.createdAt).toLocaleString()}
                                            </td>
                                            <td className="py-3">
                                                {!isAdmin && (
                                                    <Button size="sm" variant="ghost" aria-label={`编辑 ${key.name}`}
                                                        onClick={() => { setNewKey(null); setEditor(key) }}>
                                                        <Pencil className="mr-1.5 h-4 w-4" />编辑
                                                    </Button>
                                                )}
                                                <Button
                                                    size="sm"
                                                    aria-label={`删除 ${key.name}`}
                                                    variant="ghost"
                                                    onClick={() => {
                                                        if (confirm('确定要删除此密钥吗？')) {
                                                            deleteMutation.mutate(key.id)
                                                        }
                                                    }}
                                                    disabled={deleteMutation.isPending}
                                                >
                                                    <Trash2 className="h-4 w-4 text-destructive" />
                                                </Button>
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
