import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

export function ChannelCostField({ value, onChange }: {
    value?: number | null
    onChange: (value: number | null) => void
}) {
    return (
        <div className="space-y-1.5">
            <Label htmlFor="channel-cost">采购倍率（可选）</Label>
            <Input surface="window" type="number" id="channel-cost" min={0} max={100} step={0.000001}
                placeholder="留空不估算采购成本" value={value ?? ''}
                onChange={e => onChange(e.target.value === '' ? null : Number(e.target.value))} />
            <p className="text-xs text-tx-2">标准模型费 × 倍率 + 工具费。仅用于新请求的成本估算，不影响用户扣费。</p>
        </div>
    )
}
