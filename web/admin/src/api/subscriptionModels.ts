import type { ApiResponse } from '@/types'
import apiClient from './client'

export interface SubscriptionModel {
    id: string
    displayName?: string
    contextWindow?: number
    maxContextWindow?: number
    maxOutputTokens?: number
    reasoningLevels?: string[]
    defaultReasoning?: string
    inputModalities?: string[]
    parallelTools?: boolean
    searchTool?: boolean
    applyPatch?: boolean
}

export interface ModelDirectory {
    id: number
    source: 'fixed' | 'upstream' | 'snapshot' | 'preset' | 'unknown'
    failure?: string
    syncedAt?: string
    retryAt?: string
    fixed: string[] | null
    effective: string[] | null
    models?: SubscriptionModel[]
    candidates?: string[]
    checks?: Record<string, { available: boolean; at: string }>
}

export const sourceNames = {
    fixed: '固定列表', upstream: '上游目录', snapshot: '历史快照', preset: '预设候选', unknown: '尚未同步',
}

export function modelFailureText(dir: ModelDirectory) {
    switch (dir.failure) {
        case 'auth': return '授权已失效，请重新授权。'
        case 'forbidden': return '订阅无权读取模型列表。可手动选择模型，或验证单个模型的推理权限。'
        case 'unsupported': return '该上游未提供模型目录，请选择候选或手动添加。'
        case 'empty': return '上游返回了空目录，请检查模型配置。'
        case 'limited': return '上游限制了目录查询频率，请稍后重试。'
        case 'unavailable': return '暂时无法同步上游目录，请检查网络和代理设置。'
        default: return ''
    }
}

const path = (id: number) => '/admin/oauth-providers/' + id + '/models'

export const subscriptionModelsApi = {
    list: async (signal: AbortSignal) => {
        const response = await apiClient.get<ApiResponse<ModelDirectory[]>>('/admin/oauth-providers/models', { signal })
        return response.data.data
    },
    load: async (id: number, refresh = false, signal?: AbortSignal) => {
        const res = await apiClient.post<ApiResponse<ModelDirectory>>(
            path(id), { action: refresh ? 'refresh' : 'load' }, { signal, timeout: 15000 },
        )
        return res.data.data
    },
    save: async (id: number, models: string[]) => {
        await apiClient.put(path(id), { models })
    },
    test: async (id: number, model: string) => {
        await apiClient.post(path(id), { model, action: 'test', confirm: true }, { timeout: 35000 })
    },
}
