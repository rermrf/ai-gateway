import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'

import { adminApiKeyApi } from '@/api'
import { Button } from '@/components/ui/button'
import { Dialog } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import type { APIKey, RequestLoad, RequestLoads } from '@/types'

export function ConcurrencyField({
    id,
    label,
    hint,
    value,
    onChange,
}: {
    id: string
    label: string
    hint: string
    value: string
    onChange: (value: string) => void
}) {
    return (
        <div className="space-y-1.5">
            <Label htmlFor={id}>{label}</Label>
            <Input
                type="number"
                id={id}
                min={0}
                max={1000000}
                step={1}
                required
                inputMode="numeric"
                value={value}
                onChange={(e) => onChange(e.target.value)}
                aria-describedby={id + '-hint'}
            />
            <p id={id + '-hint'} className="text-[12px] text-tx-2">
                0 表示本项不限。{hint}
            </p>
        </div>
    )
}

export function ConcurrencyNotice({ loads, failed }: { loads?: RequestLoads; failed: boolean }) {
    if (!failed && (!loads || (loads.enabled && loads.available))) return null
    return (
        <p role="status" className="rounded-[12px] bg-warn-soft px-3 py-2 text-[12px] text-warn">
            {failed
                ? '实时并发读取失败，当前显示已保存的上限。'
                : !loads?.enabled
                  ? '服务端并发控制已关闭，当前配置的上限暂不执行。'
                  : 'Redis 暂不可用。实时并发未知，设置了并发限制的请求将返回 503。'}
        </p>
    )
}

export function ConcurrencyMeter({
    load,
    configured,
    enabled,
}: {
    load?: RequestLoad
    configured: number
    enabled?: boolean
}) {
    const n = load?.inFlight
    const limit = load?.limit ?? (Number.isFinite(configured) ? configured : 0)
    const full = enabled && limit > 0 && n != null && n >= limit
    return (
        <div className="min-w-[min(92px,100%)] space-y-1.5 text-[12px] tabular-nums">
            <div className="flex items-center gap-1.5">
                <span className={full ? 'font-semibold text-warn' : 'font-medium text-tx'}>{n ?? '—'}</span>
                <span className="text-tx-3">/ {limit || '不限'}</span>
                {full && <span className="text-[11px] font-medium text-warn">已满</span>}
            </div>
            {enabled && n != null && limit > 0 && (
                <div className="h-1 overflow-hidden rounded-full bg-surface-3">
                    <div
                        className={full ? 'h-full bg-warn' : 'h-full bg-acc'}
                        style={{ width: Math.min(100, (n * 100) / limit) + '%' }}
                    />
                </div>
            )}
        </div>
    )
}

export function AdminKeyLimit({ apiKey, onClose }: { apiKey: APIKey; onClose: () => void }) {
    const [value, setValue] = useState(String(apiKey.adminMaxConcurrency ?? 0))
    const client = useQueryClient()
    const save = useMutation({
        mutationFn: adminApiKeyApi.setConcurrency,
        onSuccess: () => {
            client.invalidateQueries({ queryKey: ['api-keys'] })
            client.invalidateQueries({ queryKey: ['request-loads'] })
            toast.success('密钥并发上限已更新')
            onClose()
        },
        onError: () => toast.error('保存失败，请检查上限后重试'),
    })
    return (
        <Dialog
            open
            onClose={onClose}
            closeDisabled={save.isPending}
            size="sm"
            title={'并发上限 · ' + apiKey.name}
            description="只修改管理员对这把密钥设置的上限。"
            footer={
                <>
                    <Button variant="plain" disabled={save.isPending} onClick={onClose}>
                        取消
                    </Button>
                    <Button type="submit" form="admin-key-limit" disabled={save.isPending}>
                        保存上限
                    </Button>
                </>
            }
        >
            <form
                id="admin-key-limit"
                className="pb-2"
                onSubmit={(e) => {
                    e.preventDefault()
                    if (!save.isPending) save.mutate({ id: apiKey.id, maxConcurrency: Number(value) })
                }}
            >
                <ConcurrencyField
                    id="admin-max-concurrency"
                    label="管理员上限"
                    value={value}
                    onChange={setValue}
                    hint={`持有人自设上限为 ${apiKey.maxConcurrency || '不限'}。两者取较小的非零值，仍受用户总上限约束。`}
                />
            </form>
        </Dialog>
    )
}
