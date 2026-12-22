import { useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'

import { modelApi } from '@/api'
import { useAuth } from '@/contexts/AuthContext'
import type { CatalogGroup, CatalogModel } from '@/types'

export interface ModelRow {
    name: string
    entries: { group: CatalogGroup; model: CatalogModel }[]
}

const noGroups: CatalogGroup[] = []

// 个人目录按可请求的名称合并，管理费率时按实际计费目标合并。
function collect(groups: CatalogGroup[], byTarget: boolean) {
    const rows = new Map<string, ModelRow>()
    for (const group of groups) {
        for (const model of group.models) {
            const name = byTarget ? (model.actualModel ?? model.modelName) : model.modelName
            const row = rows.get(name) ?? { name, entries: [] }
            row.entries.push({ group, model })
            rows.set(name, row)
        }
    }
    return [...rows.values()].sort((a, b) => a.name.localeCompare(b.name, 'en', { numeric: true }))
}

export function useModelCatalog(scope: 'admin' | 'user', byTarget = false) {
    const { user } = useAuth()
    const [params, setParams] = useSearchParams()
    const search = params.get('model') ?? ''
    const setFilter = (key: string, value: string) => {
        const next = new URLSearchParams(params)
        if (value) next.set(key, value)
        else next.delete(key)
        setParams(next, { replace: true, preventScrollReset: true })
    }
    const setSearch = (value: string) => setFilter('model', value)
    const query = useQuery({
        queryKey: ['available-models', user?.id, scope, 'catalog'],
        queryFn: ({ signal }) => modelApi.catalog(scope, signal),
        enabled: !!user?.id,
        staleTime: 0,
        retry: false,
    })
    const groups = query.isError ? noGroups : (query.data?.groups ?? noGroups)
    const id = Number(params.get('providerGroupId'))
    const selected = groups.find((group) => group.id === id)
    const select = (groupId: number) => setFilter('providerGroupId', groupId ? String(groupId) : '')
    const all = useMemo(() => collect(groups, byTarget), [groups, byTarget])
    const rows = useMemo(() => (selected ? collect([selected], byTarget) : all), [all, selected, byTarget])
    const term = search.trim().toLowerCase()
    const matching = rows.filter(
        (row) =>
            row.name.toLowerCase().includes(term) ||
            (byTarget && row.entries.some(({ model }) => model.modelName.toLowerCase().includes(term))),
    )
    const counts = groups.map((group) => ({
        id: group.id,
        name: group.name,
        accessMode: group.accessMode,
        priceMultiplier: group.priceMultiplier,
        count: group.models.length,
    }))
    const total = useMemo(
        () =>
            byTarget
                ? new Set(groups.flatMap((group) => group.models.map((m) => m.modelName))).size
                : all.length,
        [groups, byTarget, all],
    )
    return {
        query,
        groups,
        selected,
        select,
        counts,
        total,
        rows,
        matching,
        search,
        setSearch,
        hasGroupFilter: !!id,
        invalidGroup: !!id && !selected && query.isSuccess,
        showGroups: !selected && groups.length > 1,
    }
}

export type CatalogView = ReturnType<typeof useModelCatalog>
