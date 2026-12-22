import { useState } from 'react'

import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { ProviderGroup } from '@/types'

interface PickerProps {
    title: string
    items: { id: number; label: string }[]
    selected: number[]
    onChange: (ids: number[]) => void
}

export function GroupPicker({ title, items, selected, onChange }: PickerProps) {
    const [filter, setFilter] = useState('')
    const visible = items.filter((item) => item.label.toLowerCase().includes(filter.trim().toLowerCase()))
    const chosen = new Set(selected)
    const toggle = (ids: number[], checked: boolean) => {
        const next = new Set(selected)
        for (const id of ids) {
            if (checked) next.add(id)
            else next.delete(id)
        }
        onChange([...next])
    }
    return (
        <section className="space-y-2 rounded-[14px] bg-surface-2 p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-[13px] font-semibold">
                    {title} · 已选 {selected.length}
                </span>
                <div className="flex gap-1">
                    <Button
                        type="button"
                        size="mini"
                        variant="surface"
                        onClick={() =>
                            toggle(
                                visible.map((i) => i.id),
                                true,
                            )
                        }
                    >
                        全选当前
                    </Button>
                    <Button
                        type="button"
                        size="mini"
                        variant="ghost"
                        onClick={() =>
                            toggle(
                                visible.map((i) => i.id),
                                false,
                            )
                        }
                    >
                        取消当前
                    </Button>
                </div>
            </div>
            {items.length > 6 && (
                <Input
                    compact
                    surface="window"
                    value={filter}
                    placeholder={`搜索${title}`}
                    onChange={(e) => setFilter(e.target.value)}
                />
            )}
            <div className="grid max-h-48 gap-2 overflow-auto py-1 sm:grid-cols-2">
                {visible.map((item) => (
                    <Checkbox
                        key={item.id}
                        ariaLabel={item.label}
                        label={<span className="block truncate">{item.label}</span>}
                        checked={chosen.has(item.id)}
                        onCheckedChange={(checked) => toggle([item.id], checked)}
                    />
                ))}
                {!visible.length && <p className="text-[12px] text-tx-2">暂无可选项</p>}
            </div>
        </section>
    )
}

export function GroupScope({
    groups,
    value,
    onChange,
}: {
    groups: ProviderGroup[]
    value?: number
    onChange: (id: number) => void
}) {
    return (
        <div className="space-y-1.5">
            <Label htmlFor="group-scope">适用供应商分组</Label>
            <Select
                id="group-scope"
                value={String(value ?? 0)}
                onChange={(e) => onChange(Number(e.target.value))}
            >
                <option value="0">全局规则 · 仍受密钥分组限制</option>
                {groups.map((g) => (
                    <option value={String(g.id)} key={g.id}>
                        {g.name}
                        {g.enabled ? '' : '（已停用）'}
                    </option>
                ))}
            </Select>
        </div>
    )
}
