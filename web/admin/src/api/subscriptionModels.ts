import type { QueryClient } from '@tanstack/react-query'
import { isAxiosError } from 'axios'

import type { ApiResponse, Provider } from '@/types'
import apiClient from './client'

export type SubscriptionChannel = Pick<Provider, 'id' | 'name' | 'type'>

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

// 目录加载和手动刷新都可能更新网关缓存，不重复触发当前详情请求。
export function invalidateModelLists(client: QueryClient) {
    void client.invalidateQueries({ queryKey: ['subscription-models', 'list'] })
    void client.invalidateQueries({ queryKey: ['key-editor-models'] })
    void client.invalidateQueries({ queryKey: ['available-models'] })
}

export function modelFailureText(dir: ModelDirectory, type: string) {
    switch (dir.failure) {
        case 'auth': return '授权已失效，请重新授权。'
        case 'forbidden': return '订阅无权读取模型列表。可手动选择模型，或验证单个模型的推理权限。'
        case 'unsupported': return '该上游未提供模型目录，请选择候选或手动添加。'
        case 'empty': return type === 'openai'
            ? 'Codex 目录中没有可见模型，请检查网关的客户端版本和订阅权限。'
            : '上游未返回可用模型，请检查订阅权限和模型配置。'
        case 'limited': return '上游限制了目录查询频率，请稍后重试。'
        case 'unavailable': return '暂时无法同步上游目录，请检查网络和代理设置。'
        default: return dir.failure ? '模型目录同步失败，请稍后重试。' : ''
    }
}

export function modelLoadError(error: unknown) {
    if (isAxiosError<{ msg?: string }>(error)) {
        if (error.code === 'ECONNABORTED' || error.code === 'ETIMEDOUT') return '获取模型超时，请稍后重试。'
        const response = error.response
        if (typeof response?.data?.msg === 'string' && response.data.msg) return response.data.msg
        if (response) return `模型目录请求失败（HTTP ${response.status}），请检查网关及代理日志。`
    }
    return '无法读取模型目录，请检查网络连接后重试。'
}

export function modelOrigin(dir: ModelDirectory, id: string, discovered: boolean) {
    if (discovered) return dir.failure || dir.source === 'snapshot' ? '快照' : '已发现'
    if (dir.fixed?.includes(id)) return '固定'
    return dir.candidates?.includes(id) ? '预设' : '手动'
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
