import { ChevronDown } from 'lucide-react'

import { cacheRate, logTokens } from '@/lib/cacheUsage'
import { count, duration, percent, ratio } from '@/lib/monitoring'
import type { UsageLog, UsageStats } from '@/types'

const rateHint = '缓存读取 ÷ 已上报缓存数据的总输入，写入只计入分母'

export function CacheIndicator({ rate, read }: { rate?: number; read?: number }) {
    return (
        <div className="inline-flex max-w-full min-w-14 flex-col gap-1 text-right tabular-nums"
            title={rate == null ? '未上报或无有效输入' : rateHint}>
            <span className="flex flex-wrap items-baseline justify-end gap-x-2">
                {read != null && <span className="text-[11.5px] text-tx-3">{count(read)}</span>}
                <span className={rate ? 'font-semibold text-acc' : 'font-medium text-tx-2'}>{percent(rate)}</span>
            </span>
            {rate != null && <span className="h-1 overflow-hidden rounded-full bg-surface-3">
                <span className="block h-full rounded-full bg-acc" style={{ width: rate + '%' }} />
            </span>}
        </div>
    )
}

export function LogSummary({ stats }: { stats: UsageStats }) {
    const rate = cacheRate(stats)
    return (
        <details className="group rounded-xl bg-surface-2 px-3.5 text-xs text-tx-2 tabular-nums">
            <summary className="flex cursor-pointer list-none items-center gap-2 py-3 [&::-webkit-details-marker]:hidden">
                <span className="grid flex-1 grid-cols-2 gap-x-2 gap-y-2 text-[12px] sm:grid-cols-4">
                    {[
                        ['总输入', count(stats.contextTokens)],
                        ['输出', count(stats.totalOutputTokens)],
                        ['缓存读取', rate == null ? '—' : count(stats.cacheReadTokens)],
                        ['缓存命中率', percent(rate)],
                    ].map(([label, value]) => (
                        <span className="flex flex-wrap items-baseline gap-x-2" key={label}>
                            {label}<strong className={'break-all text-[13px] ' + (label === '缓存命中率' && rate ? 'text-acc' : 'text-tx')}>{value}</strong>
                        </span>
                    ))}
                </span>
                <ChevronDown className="size-4 shrink-0 transition-transform group-open:rotate-180" />
            </summary>
            <div className="space-y-2 border-t border-line py-3 leading-relaxed">
                <p>全部匹配的 {count(stats.totalRequests)} 条记录中，{count(stats.cacheSamples)} 条有有效缓存数据。{rateHint}。</p>
                <div className="flex flex-wrap gap-x-5 gap-y-1">
                    <span>有效输入 {count(stats.cacheInputTokens)}</span>
                    <span>缓存写入 {count(stats.cacheWriteTokens)}</span>
                    <span>命中请求占比 {percent(ratio(stats.cacheHits, stats.cacheSamples))}</span>
                    <span>平均首字耗时 · 命中 {duration(stats.cacheHitFirstMs)} / 未命中 {duration(stats.cacheMissFirstMs)}</span>
                </div>
            </div>
        </details>
    )
}

export function TokenBreakdown({ log }: { log: UsageLog }) {
    const { context, read, write, ordinary, rate } = logTokens(log)
    const parts = [
        { name: '缓存读取', value: read, color: 'bg-acc' },
        { name: '缓存写入', value: write, color: 'bg-warn' },
        { name: '普通输入', value: ordinary, color: 'bg-tx-3' },
    ]
    return (
        <section className="space-y-3 rounded-[14px] bg-surface-2 p-3.5 tabular-nums">
            <div className="flex flex-wrap items-baseline justify-between gap-2">
                <h3 className="font-semibold">Token 用量</h3>
                <div className="text-xs text-tx-2" title={rateHint}>缓存命中率
                    <strong className={'ml-2 text-base ' + (rate ? 'text-acc' : 'text-tx')}>{percent(rate)}</strong>
                </div>
            </div>
            {rate != null && (
                <div className="flex h-2 overflow-hidden rounded-full bg-surface-3">
                    {parts.map(({ name, color, value }) => (
                        <div key={name} className={color} style={{ width: (ratio(value, context) ?? 0) + '%' }} />
                    ))}
                </div>
            )}
            <div className="grid grid-cols-3 gap-2 text-xs">
                {parts.map(({ name, value, color }) => (
                    <div key={name}>
                        <div className="flex items-center gap-1.5 text-tx-2"><span className={'size-2 rounded-full ' + color} />{name}</div>
                        <div className="mt-1 break-all text-[13px] font-semibold">{count(value)}</div>
                    </div>
                ))}
            </div>
            {log.provider === 'anthropic' && (log.claudePrefixStatus || write != null) && (
                <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-tx-2">
                    {write != null && write > 0 && (
                        log.cacheWrite5mTokens == null && log.cacheWrite1hTokens == null
                            ? <span>上游未区分写入时长</span>
                            : <span>写入明细 · 5 分钟 {count(log.cacheWrite5mTokens)} · 1 小时 {count(log.cacheWrite1hTokens)}</span>
                    )}
                    {log.claudePrefixStatus && (
                        <span title="仅比较本实例最近 30 分钟同一会话的工具定义和系统指令，实际命中以上游报告为准">
                            工具与系统前缀 · {{ first: '首次观测', same: '相同', changed: '已变化', unknown: '缺少会话标识' }[log.claudePrefixStatus]}
                        </span>
                    )}
                </div>
            )}
            <div className="flex flex-wrap justify-between gap-2 border-t border-line pt-2.5 text-xs text-tx-2">
                <span>总输入 {count(context)}</span>
                <span>输出 {count(log.outputTokens)}</span>
                <span>合计 {count(context + log.outputTokens)}</span>
            </div>
            <p className="text-xs text-tx-2">
                {rate == null ? '缓存数据未上报或无有效输入，未计入缓存命中率。' : '总输入已包含缓存读取和写入，输出不参与命中率计算。'}
            </p>
        </section>
    )
}
