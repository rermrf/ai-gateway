import {
    Activity, Coins, Cpu, GitBranch, Globe, History, Info, Key, KeyRound, Layers, LayoutDashboard,
    Palette, Plus, Scale, Server, Settings, Shield, Trophy, User, Users,
} from 'lucide-react'
import type { LucideIcon } from 'lucide-react'

export interface NavItem {
    path: string
    label: string
    icon: LucideIcon
    keywords?: string
}

export const monitoringViews = [
    { value: 'summary', label: '运行总览' },
    { value: 'quality', label: '渠道质量' },
    { value: 'load', label: '调度与并发' },
    { value: 'models', label: '模型性能' },
    { value: 'accounts', label: '账号健康' },
    { value: 'errors', label: '错误分析' },
    { value: 'traces', label: '请求链路' },
    { value: 'alerts', label: '告警中心' },
] as const

export function settingsSections(admin: boolean) {
    return [
        { id: 'profile', label: '个人资料', icon: User },
        { id: 'password', label: '安全与密码', icon: KeyRound },
        { id: 'appearance', label: '外观偏好', icon: Palette },
        ...(admin ? [
            { id: 'scheduler', label: '粘性会话与调度', icon: Activity },
            { id: 'proxy', label: '全局代理', icon: Globe },
        ] : []),
        { id: 'models', label: '模型价格', icon: Cpu },
        { id: 'about', label: '关于系统', icon: Info },
    ]
}

const dashboard = { path: '/', label: '仪表盘', icon: LayoutDashboard, keywords: 'dashboard stats wallet 余额 统计 钱包' }
const personal = [
    { path: '/api-keys', label: '我的密钥', icon: Key, keywords: 'apikey token key' },
    { path: '/usage-logs', label: '使用记录', icon: History, keywords: 'logs history 调用 明细' },
    { path: '/settings?tab=models', label: '模型价格', icon: Cpu, keywords: 'models pricing 可用模型 参考定价' },
]

export function navigationGroups(admin: boolean): { title: string; items: NavItem[] }[] {
    if (!admin) return [{ title: '个人工作台', items: [dashboard, ...personal] }]
    return [
        {
            title: '运行与用量',
            items: [
                dashboard,
                { path: '/admin/monitoring', label: '运行监控', icon: Activity, keywords: 'monitoring' },
                { path: '/admin/audit-logs', label: '审计日志', icon: Shield, keywords: 'audit usage 全局日志 计费补偿' },
                { path: '/admin/leaderboard', label: '用量排行', icon: Trophy, keywords: 'rank top usage 排行榜 消耗排行 渠道用量 分组用量' },
            ],
        },
        {
            title: '接入与路由',
            items: [
                { path: '/providers', label: '提供商', icon: Server, keywords: 'openai anthropic upstream 渠道 供应商' },
                { path: '/oauth-credentials', label: 'OAuth 凭据', icon: KeyRound, keywords: 'subscription chatgpt claude token refresh 订阅 批量刷新' },
                { path: '/provider-groups', label: '供应商分组', icon: Layers, keywords: 'group 渠道分组 授权 资源池' },
                { path: '/routing-rules', label: '路由规则', icon: GitBranch, keywords: 'routing match model 转发' },
                { path: '/load-balance', label: '负载均衡', icon: Scale, keywords: 'lb failover weighted 策略 sticky 粘性会话 共享并发组' },
            ],
        },
        {
            title: '用户与计费',
            items: [
                { path: '/admin/users', label: '用户管理', icon: Users, keywords: 'user role 充值 账号 审核' },
                { path: '/admin/api-keys', label: '系统密钥', icon: KeyRound, keywords: 'admin keys 全部密钥' },
                { path: '/model-rates', label: '模型费率', icon: Coins, keywords: 'pricing price rate models.dev 定价 价格' },
            ],
        },
        { title: '个人工作台', items: personal },
    ]
}

export function shortcuts(admin: boolean) {
    return [
        { path: '/settings', label: '系统设置', group: '设置', keywords: 'settings', icon: Settings },
        { path: '/api-keys?create=1', label: '创建 API 密钥', group: '快捷操作', keywords: '新建 添加 key', icon: Plus },
        ...settingsSections(admin).filter(s => s.id !== 'models').map(s => ({
            path: '/settings?tab=' + s.id, label: s.label, group: '系统设置', icon: s.icon,
        })),
        ...(admin ? [
            { path: '/providers?create=1', label: '添加 API Key 渠道', group: '快捷操作', keywords: '新建 渠道 提供商 供应商', icon: Plus },
            { path: '/oauth-credentials?create=1', label: '添加 OAuth 订阅', group: '快捷操作', keywords: '订阅 授权 登录 ChatGPT Codex Claude 导入', icon: Plus },
            ...monitoringViews.map(v => ({
                path: '/admin/monitoring?view=' + v.value, label: v.label, group: '运行监控', icon: Activity,
            })),
        ] : []),
    ]
}
