import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useSearchParams } from 'react-router-dom'
import { Trophy } from 'lucide-react'

import { adminApiKeyApi, adminUserApi } from '@/api'
import { leaderboard, sortLabels, type UsageEntry } from '@/api/channelUsage'
import { ChannelUsageDialog } from '@/components/ChannelUsage'
import { Select } from '@/components/ui/input'
import { cacheRate } from '@/lib/cacheUsage'
import { percent } from '@/lib/monitoring'
import { billedUSD } from '@/lib/pricing'
import { Badge } from '@/components/ui/badge'
import { Card } from '@/components/ui/card'
import { EmptyState, LoadingState, Monogram, PageHeader } from '@/components/ui/empty-state'
import { SegmentedControl } from '@/components/ui/segmented'
import {
    Table,
    TableBody,
    TableCell,
    TableHead,
    TableHeader,
    TableRow,
} from '@/components/ui/table'

const dimensionLabels: Record<string, string> = {
    channel_id: '渠道',
    provider_group_id: '分组',
    user_id: '用户',
    api_key_id: 'API 密钥',
    client_ip: '客户端 IP',
}

export function UsageLeaderboard() {
    const [params, setParams] = useSearchParams()
    const selected = params.get('dimension') ?? ''
    const dimension = Object.hasOwn(dimensionLabels, selected) ? selected : 'user_id'
    const [sort, setSort] = useState('requests')
    const [channel, setChannel] = useState<UsageEntry | null>(null)
    const [days, setDays] = useState<'1' | '7' | '30' | '90'>('30')
    const [limit, setLimit] = useState<'5' | '10' | '20' | '50'>('10')

    const { data = [], isLoading, isError } = useQuery({
        queryKey: ['usage-leaderboard', dimension, days, limit, sort],
        queryFn: ({ signal }) => leaderboard({ dimension, days, limit, sort }, signal),
    })

    const usersQuery = useQuery({
        queryKey: ['users'],
        queryFn: adminUserApi.list,
        enabled: dimension === 'user_id',
    })

    const keysQuery = useQuery({
        queryKey: ['api-keys', 'admin', 'leaderboard-lookup'],
        queryFn: adminApiKeyApi.list,
        enabled: dimension === 'api_key_id',
    })

    const userMap = useMemo(() => {
        const map = new Map<string, { username: string; role: string }>()
        for (const u of usersQuery.data ?? []) {
            map.set(String(u.id), { username: u.username, role: u.role })
        }
        return map
    }, [usersQuery.data])

    const keyMap = useMemo(() => {
        const map = new Map<string, { name: string; masked: string }>()
        for (const k of keysQuery.data ?? []) {
            map.set(String(k.id), { name: k.name, masked: k.key })
        }
        return map
    }, [keysQuery.data])

    const maxTokens = Math.max(1, ...data.map((entry) => entry.totalTokens))
    const totalSum = data.reduce((acc, entry) => acc + entry.totalTokens, 0)

    const renderIdentity = (entry: UsageEntry) => {
        if (dimension === 'channel_id' || dimension === 'provider_group_id') {
            const label = entry.name || dimensionLabels[dimension]
            return (
                <div className="break-all sm:max-w-56">
                    {dimension === 'channel_id' ? (
                        <button type="button" className="text-left font-semibold text-acc hover:underline"
                            onClick={() => setChannel(entry)}>{label}</button>
                    ) : <span className="font-semibold">{label}</span>}
                    <div className="font-mono text-[11px] text-tx-3">ID #{entry.value}</div>
                </div>
            )
        }
        if (dimension === 'user_id') {
            const u = userMap.get(entry.value)
            if (u) {
                return (
                    <div className="flex items-center gap-2.5">
                        <Monogram
                            text={u.username}
                            tone={u.role === 'admin' ? 'accent' : 'ok'}
                            size="sm"
                        />
                        <div>
                            <div className="font-semibold text-tx">{u.username}</div>
                            <div className="font-mono text-[11px] text-tx-3">ID #{entry.value}</div>
                        </div>
                    </div>
                )
            }
            return <span className="font-mono font-semibold text-tx">用户 #{entry.value || '—'}</span>
        }
        if (dimension === 'api_key_id') {
            const k = keyMap.get(entry.value)
            if (k) {
                return (
                    <div>
                        <div className="font-semibold text-tx">{k.name}</div>
                        <div className="font-mono text-[11.5px] text-tx-3">
                            #{entry.value} · {k.masked}
                        </div>
                    </div>
                )
            }
            return <span className="font-mono font-semibold text-tx">Key #{entry.value || '—'}</span>
        }
        return <span className="font-mono font-semibold text-tx">{entry.value || '—'}</span>
    }

    return (
        <div className="space-y-4">
            <PageHeader
                title="使用量排行榜"
                description="点击渠道名称查看用量明细。Token 占比按当前榜单内各项的总和计算。"
            />

            <Card className="flex flex-wrap items-center justify-between gap-3 p-4">
                <div className="flex flex-wrap items-center gap-3">
                    <div className="flex items-center gap-2">
                        <span className="shrink-0 text-[12.5px] font-medium text-tx-2">维度</span>
                        <SegmentedControl
                            size="sm" ariaLabel="统计维度"
                            value={dimension}
                            onChange={dimension => setParams({ dimension }, { replace: true })}
                            options={Object.entries(dimensionLabels).map(([value, label]) => ({ value, label: value === 'client_ip' ? 'IP' : label }))}
                        />
                    </div>
                    <div className="flex items-center gap-2">
                        <span className="text-[12.5px] font-medium text-tx-2">周期</span>
                        <SegmentedControl
                            ariaLabel="时间范围"
                            value={days}
                            onChange={setDays}
                            options={[
                                { value: '1', label: '24h' },
                                { value: '7', label: '7 天' },
                                { value: '30', label: '30 天' },
                                { value: '90', label: '90 天' },
                            ]}
                        />
                    </div>
                </div>
                <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[12.5px] font-medium text-tx-2">排序</span>
                    <div className="w-32">
                        <Select compact aria-label="排序指标" value={sort} onChange={event => setSort(event.target.value)}>
                            {Object.entries(sortLabels).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                        </Select>
                    </div>
                    <div className="flex items-center gap-2">
                        <span className="text-[12.5px] font-medium text-tx-2">数量</span>
                        <SegmentedControl
                            size="sm"
                            ariaLabel="显示条数"
                            value={limit}
                            onChange={setLimit}
                            options={[
                                { value: '5', label: 'Top 5' },
                                { value: '10', label: 'Top 10' },
                                { value: '20', label: 'Top 20' },
                                { value: '50', label: 'Top 50' },
                            ]}
                        />
                    </div>
                </div>
            </Card>

            <Card className="overflow-hidden">
                {isLoading ? (
                    <LoadingState />
                ) : isError ? (
                    <div className="py-12 text-center text-[13px] text-err">
                        排行榜数据加载失败，请稍后重试
                    </div>
                ) : data.length === 0 ? (
                    <EmptyState
                        icon={<Trophy className="h-5 w-5" />}
                        title="当前时间范围内暂无调用排行"
                        description="尝试切换更长的时间周期或更换统计维度。"
                    />
                ) : (
                    <Table className="responsive-table usageleaderboard-table tabular-nums [&_td]:px-2 [&_th]:px-2">
                        <TableHeader>
                            <TableRow>
                                <TableHead className="w-16">排名</TableHead>
                                <TableHead>{dimensionLabels[dimension]}</TableHead>
                                <TableHead className="text-right">请求数</TableHead>
                                <TableHead className="text-right">错误 / 429</TableHead>
                                <TableHead className="text-right">普通输入</TableHead>
                                <TableHead className="text-right">缓存命中率</TableHead>
                                <TableHead className="text-right">用户费用</TableHead>
                                <TableHead className="text-right">输入 Token</TableHead>
                                <TableHead className="text-right">输出 Token</TableHead>
                                <TableHead className="min-w-[160px] text-right">
                                    总 Token 与占比
                                </TableHead>
                            </TableRow>
                        </TableHeader>
                        <TableBody>
                            {data.map((entry, index) => {
                                const barPct = Math.max(
                                    2,
                                    Math.round((entry.totalTokens / maxTokens) * 100),
                                )
                                const sharePct =
                                    totalSum > 0
                                        ? ((entry.totalTokens / totalSum) * 100).toFixed(1)
                                        : '0.0'
                                return (
                                    <TableRow key={`${entry.value}-${index}`}>
                                        <TableCell>
                                            {index === 0 ? (
                                                <Badge variant="warn">
                                                    <Trophy className="h-3 w-3" />
                                                    #1
                                                </Badge>
                                            ) : index === 1 ? (
                                                <Badge variant="accent">#2</Badge>
                                            ) : index === 2 ? (
                                                <Badge variant="ok">#3</Badge>
                                            ) : (
                                                <span className="pl-2 font-mono text-[12.5px] text-tx-3">
                                                    #{index + 1}
                                                </span>
                                            )}
                                        </TableCell>
                                        <TableCell className="row-title">{renderIdentity(entry)}</TableCell>
                                        <TableCell className="text-right" data-label="请求数">
                                            <Badge variant="neutral" className="font-mono">
                                                {entry.requestCount.toLocaleString()}
                                            </Badge>
                                        </TableCell>
                                        <TableCell className="text-right" data-label="错误 / 429">
                                            {entry.errorCount.toLocaleString()} / {entry.limitedCount.toLocaleString()}
                                        </TableCell>
                                        <TableCell className="text-right" data-label="普通输入" title={'未拆分输入 ' + entry.unknownInputTokens.toLocaleString()}>
                                            {entry.uncachedTokens.toLocaleString()}{entry.unknownInputTokens > 0 && ' *'}
                                        </TableCell>
                                        <TableCell className="text-right" data-label="缓存命中率">{percent(cacheRate(entry))}</TableCell>
                                        <TableCell className="text-right" data-label="用户费用">{billedUSD.format(entry.cost)}</TableCell>
                                        <TableCell className="text-right font-mono text-tx-2" data-label="输入 Token">
                                            {entry.inputTokens.toLocaleString()}
                                        </TableCell>
                                        <TableCell className="text-right font-mono text-tx-2" data-label="输出 Token">
                                            {entry.outputTokens.toLocaleString()}
                                        </TableCell>
                                        <TableCell data-label="总 Token 与占比">
                                            <div className="flex items-center justify-end gap-3">
                                                <div className="hidden h-1.5 w-12 overflow-hidden rounded-full bg-surface-3 2xl:block">
                                                    <div
                                                        className="h-full rounded-full bg-acc transition-all duration-normal"
                                                        style={{ width: `${barPct}%` }}
                                                    />
                                                </div>
                                                <span className="min-w-[44px] text-right font-mono text-[12px] text-tx-2">
                                                    {sharePct}%
                                                </span>
                                                <span className="min-w-[82px] text-right font-mono font-bold text-tx">
                                                    {entry.totalTokens.toLocaleString()}
                                                </span>
                                            </div>
                                        </TableCell>
                                    </TableRow>
                                )
                            })}
                        </TableBody>
                    </Table>
                )}
            </Card>
            {data.some(row => row.unknownInputTokens > 0) && (
                <p className="text-xs text-tx-2">* 上游未提供有效的缓存读数，普通输入不含无法拆分的部分。</p>
            )}
            {channel && <ChannelUsageDialog channel={{ id: Number(channel.value), name: channel.name || '渠道' }}
                days={days} onClose={() => setChannel(null)} />}
        </div>
    )
}
