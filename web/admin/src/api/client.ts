import axios, { isAxiosError } from 'axios'

const apiClient = axios.create({
    baseURL: '/api',
    timeout: 10000,
    headers: {
        'Content-Type': 'application/json',
    },
})

// Request interceptor
apiClient.interceptors.request.use((config) => {
    const token = localStorage.getItem('token')
    if (token) {
        config.headers.Authorization = `Bearer ${token}`
    }
    return config
})

// Response interceptor
apiClient.interceptors.response.use(
    (response) => response,
    (error) => {
        if (error.response?.status === 401) {
            localStorage.removeItem('token')
            localStorage.removeItem('user')
            // Redirect to login if not already there
            if (window.location.pathname !== '/login' && window.location.pathname !== '/register') {
                window.location.href = '/login'
            }
        }
        return Promise.reject(error)
    }
)

// 管理端返回 msg，部分中间件使用 error。不要将代理响应、请求对象或原始异常渲染到界面。
export function apiErrorMessage(error: unknown, fallback: string) {
    if (!isAxiosError<{ msg?: unknown; error?: unknown }>(error)) return fallback
    const response = error.response
    const { msg, error: reason } = response?.data ?? {}
    if (typeof msg === 'string' && msg.trim()) return msg
    if (typeof reason === 'string' && reason.trim()) return reason
    if (error.code === 'ECONNABORTED' || error.code === 'ETIMEDOUT') return `${fallback}（请求超时）`
    return response ? `${fallback}（HTTP ${response.status}）` : fallback
}

export default apiClient

