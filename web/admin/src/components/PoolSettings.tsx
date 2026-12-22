import { Checkbox } from '@/components/ui/checkbox'
import { Input, Select } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import type { CreateLoadBalanceGroupRequest, Provider, SchedulerPreferences } from '@/types'

interface Props {
    preferences?: SchedulerPreferences
    providers: Provider[]
    form: CreateLoadBalanceGroupRequest
    onChange: (form: CreateLoadBalanceGroupRequest) => void
}

export function PoolSettings({ providers, form, onChange, preferences }: Props) {
    const { members, stickyEnabled } = form
    const available = new Set(providers.map((p) => p.name))
    const names = [
        ...available,
        ...members.map((m) => m.providerName).filter((name) => !available.has(name)),
    ]
    const update = (name: string, field: 'weight' | 'priority', value: number) => {
        onChange({
            ...form,
            members: members.map((m) => (m.providerName === name ? { ...m, [field]: value } : m)),
        })
    }
    return (
        <>
            {form.inheritProviders ? (
                <p className="rounded-[12px] bg-surface-2 p-3 text-[13px] text-tx-2">
                    按实际请求的模型匹配组内渠道。优先使用已配置的模型列表，未配置时查询上游。查询失败或未列出该模型的渠道不会参与调度。
                </p>
            ) : (
                <div className="space-y-2">
                    <div className="flex items-center justify-between text-[13px]">
                        <span className="font-semibold">成员渠道 · 已选 {members.length}</span>
                        <span className="text-[12px] text-tx-2">优先级越小越优先</span>
                    </div>
                    <div className="max-h-56 divide-y divide-line overflow-y-auto rounded-[12px] bg-surface-2 px-3">
                        {!names.length && (
                            <p className="py-3 text-[13px] text-tx-2">请先在提供商管理中添加渠道。</p>
                        )}
                        {names.map((name) => {
                            const member = members.find((m) => m.providerName === name)
                            const provider = providers.find((p) => p.name === name)
                            return (
                                <div key={name} className="flex items-center justify-between gap-2 py-2.5">
                                    <Checkbox
                                        checked={!!member}
                                        className="min-w-0 flex-1"
                                        label={
                                            <span className="block truncate">
                                                {name}
                                                {!provider
                                                    ? '（缺失）'
                                                    : !provider.enabled
                                                      ? '（已禁用）'
                                                      : ''}
                                            </span>
                                        }
                                        onCheckedChange={(checked) =>
                                            onChange({
                                                ...form,
                                                members: checked
                                                    ? [
                                                          ...members,
                                                          {
                                                              providerName: name,
                                                              priority: members.length + 1,
                                                              weight: 1,
                                                          },
                                                      ]
                                                    : members.filter((m) => m.providerName !== name),
                                            })
                                        }
                                    />
                                    {member && (
                                        <div className="flex gap-2">
                                            {(['weight', 'priority'] as const).map((field) => (
                                                <label key={field} className="w-20 text-[11px] text-tx-2">
                                                    {field === 'weight' ? '权重' : '优先级'}
                                                    <Input
                                                        compact
                                                        type="number"
                                                        required
                                                        min={field === 'weight' ? 1 : 0}
                                                        max={1000000}
                                                        value={member[field]}
                                                        onChange={(e) =>
                                                            update(name, field, Number(e.target.value))
                                                        }
                                                    />
                                                </label>
                                            ))}
                                        </div>
                                    )}
                                </div>
                            )
                        })}
                    </div>
                </div>
            )}
            <section className="space-y-3 rounded-[14px] bg-surface-2 px-4 py-3">
                <div className="flex items-center justify-between">
                    <Label>粘性会话</Label>
                    <Switch
                        checked={stickyEnabled}
                        ariaLabel="粘性会话"
                        onCheckedChange={(checked) => onChange({ ...form, stickyEnabled: checked })}
                    />
                </div>
                {stickyEnabled && (
                    <>
                        {preferences?.enabled === false && (
                            <p className="text-[12px] text-warn">
                                全局粘性已关闭，请在系统设置开启后使用。
                            </p>
                        )}
                        <div className="grid gap-3 sm:grid-cols-2">
                            <div className="space-y-1">
                                <Label htmlFor="sticky-scope">绑定粒度</Label>
                                <Select
                                    id="sticky-scope"
                                    value={form.stickyScope}
                                    onChange={(e) => onChange({ ...form, stickyScope: e.target.value })}
                                >
                                    <option value="">跟随全局配置</option>
                                    <option value="session">会话</option>
                                    <option value="thread">线程</option>
                                    <option value="api_key">网关 API Key</option>
                                </Select>
                            </div>
                            <div className="space-y-1">
                                <Label htmlFor="sticky-lifetime">最大绑定时长（秒）</Label>
                                <Input
                                    id="sticky-lifetime"
                                    type="number"
                                    min={0}
                                    max={2592000}
                                    placeholder={`继承全局 · ${preferences?.maxLifetime || '不限'}`}
                                    value={
                                        form.stickyMaxLifetime == null || form.stickyMaxLifetime < 0
                                            ? ''
                                            : form.stickyMaxLifetime
                                    }
                                    onChange={(e) =>
                                        onChange({
                                            ...form,
                                            stickyMaxLifetime:
                                                e.target.value === '' ? -1 : Number(e.target.value),
                                        })
                                    }
                                />
                            </div>
                            <div className="space-y-1">
                                <Label htmlFor="sticky-mode">原渠道满载时</Label>
                                <Select
                                    id="sticky-mode"
                                    value={form.stickyMode}
                                    onChange={(e) => onChange({ ...form, stickyMode: e.target.value })}
                                >
                                    <option value="">跟随全局配置</option>
                                    <option value="soft">软粘性 · 临时切换</option>
                                    <option value="strict">严格粘性 · 返回 429</option>
                                </Select>
                            </div>
                            <div className="space-y-1">
                                <Label htmlFor="sticky-ttl">空闲过期时间（秒）</Label>
                                <Input
                                    id="sticky-ttl"
                                    type="number"
                                    min={0}
                                    max={604800}
                                    value={form.stickyTTL}
                                    required
                                    onChange={(e) =>
                                        onChange({ ...form, stickyTTL: Number(e.target.value) })
                                    }
                                />
                            </div>
                        </div>
                        <p className="break-words text-[12px] text-tx-2">
                            空闲时间填 0 继承全局设置。最大时长留空继承，填 0
                            不限。到期后，下一次可迁移请求重新调度。
                        </p>
                    </>
                )}
            </section>
        </>
    )
}
