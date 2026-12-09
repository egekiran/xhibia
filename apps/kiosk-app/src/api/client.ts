import axios, {
  AxiosError,
  type AxiosInstance,
  type InternalAxiosRequestConfig,
} from 'axios'
import type { AuthTokenBundle } from '@/types/kiosk'

const API_BASE_URL = (
  import.meta.env.VITE_API_BASE_URL || 'http://localhost:8080/api/v1'
).replace(/\/+$/, '')

interface RetriableRequestConfig extends InternalAxiosRequestConfig {
  _retry?: boolean
}

interface TokenBridge {
  getAccessToken: () => string | null
  getRefreshToken: () => string | null
  onRefreshed: (bundle: AuthTokenBundle) => void
  onRefreshFailed: () => void
}

let tokenBridge: TokenBridge | null = null
let activeRefreshPromise: Promise<string | null> | null = null

export function registerTokenBridge(bridge: TokenBridge): void {
  tokenBridge = bridge
}

export const apiClient: AxiosInstance = axios.create({
  baseURL: API_BASE_URL,
  timeout: 15_000,
  headers: {
    Accept: 'application/json',
    'Content-Type': 'application/json',
  },
})

apiClient.interceptors.request.use((config: InternalAxiosRequestConfig) => {
  const token = tokenBridge?.getAccessToken()
  if (token && !config.headers.Authorization) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

async function refreshAccessToken(): Promise<string | null> {
  if (!tokenBridge) {
    return null
  }

  const refreshToken = tokenBridge.getRefreshToken()
  if (!refreshToken) {
    tokenBridge.onRefreshFailed()
    return null
  }

  try {
    const response = await axios.post<{ data: AuthTokenBundle }>(
      `${API_BASE_URL}/auth/refresh`,
      { refresh_token: refreshToken },
      {
        timeout: 10_000,
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
        },
      },
    )

    const bundle = response.data.data
    tokenBridge.onRefreshed(bundle)
    return bundle.access_token
  } catch {
    tokenBridge.onRefreshFailed()
    return null
  }
}

apiClient.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const originalRequest = error.config as RetriableRequestConfig | undefined
    const requestUrl = originalRequest?.url ?? ''
    const isAuthEndpoint =
      requestUrl.includes('/auth/login') || requestUrl.includes('/auth/refresh')

    if (
      error.response?.status === 401 &&
      originalRequest &&
      !originalRequest._retry &&
      !isAuthEndpoint &&
      tokenBridge?.getRefreshToken()
    ) {
      originalRequest._retry = true
      if (!activeRefreshPromise) {
        activeRefreshPromise = refreshAccessToken().finally(() => {
          activeRefreshPromise = null
        })
      }

      const newToken = await activeRefreshPromise
      if (newToken) {
        originalRequest.headers.Authorization = `Bearer ${newToken}`
        return apiClient.request(originalRequest)
      }
    }

    return Promise.reject(error)
  },
)

export interface ParsedApiError {
  status: number | null
  code: string
  message: string
}

export function extractApiError(error: unknown): ParsedApiError {
  if (axios.isAxiosError(error)) {
    const status = error.response?.status ?? null
    const data = error.response?.data as
      | {
          error?: string
          message?: string
          errors?: Record<string, string[]>
        }
      | undefined

    const validationMessage = data?.errors
      ? Object.values(data.errors).flat()[0]
      : undefined

    const message =
      validationMessage ||
      data?.message ||
      (status === null
        ? 'Cannot reach the Xhibia API gateway. Check network connectivity.'
        : `Request failed with status ${status}.`)

    return {
      status,
      code: data?.error || (status ? `http_${status}` : 'network_error'),
      message,
    }
  }

  if (error instanceof Error) {
    return {
      status: null,
      code: 'client_error',
      message: error.message,
    }
  }

  return {
    status: null,
    code: 'unknown_error',
    message: 'An unexpected error occurred.',
  }
}
