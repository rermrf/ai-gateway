const labels: Record<string, [string, string]> = {
    openai: ['Chat', 'OpenAI Chat'],
    responses: ['Responses', 'OpenAI Responses'],
    anthropic: ['Anthropic', 'Anthropic'],
}

// 早期日志可能缺少入口协议，路由前失败的请求可能没有上游。
export function protocolRoute(client?: string, upstream?: string, short = false) {
    const name = (value: string) => labels[value]?.[short ? 0 : 1] ?? value
    if (!client || !upstream) {
        const text = client ? `入口 ${name(client)}` : upstream ? `上游 ${name(upstream)}` : '—'
        return { text, mode: null }
    }
    if (client === upstream) return { text: name(client), mode: '原生' }
    return { text: `${name(client)} → ${name(upstream)}`, mode: '转换' }
}
