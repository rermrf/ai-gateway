import type { MetricsIssue } from '@/api/monitoring'
import { Alert } from '@/components/ui/alert'

const messages = {
    disabled: '未启用 Prometheus。使用单文件部署时，在 .env 设置 COMPOSE_PROFILES=monitoring 后执行 docker compose up -d。',
    timeout: 'Prometheus 查询超时，请缩短时段或检查服务负载。',
    connection: '无法连接 Prometheus，请检查服务状态、查询地址和容器网络。',
    unavailable: 'Prometheus 未返回完整数据，请检查服务状态和查询日志。',
}

export function MetricsNotice({ issue = 'unavailable' }: { issue?: MetricsIssue }) {
    return <Alert variant={issue === 'disabled' ? 'info' : 'warn'}>{messages[issue]}</Alert>
}
