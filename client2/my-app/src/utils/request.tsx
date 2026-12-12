import axios from 'axios'
import { BASE_URL } from '@/main'

const apiClient = axios.create()

apiClient.interceptors.request.use(config => {
    config.baseURL ??= BASE_URL
    const token = typeof window === 'undefined' ? null : window.localStorage.getItem('auth-token')
    if (token && !config.headers.has('Authorization')) {
        config.headers.set('Authorization', `Bearer ${token}`)
    }
    return config
})

export default apiClient
