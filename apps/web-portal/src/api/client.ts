import axios, { AxiosError, type InternalAxiosRequestConfig } from 'axios'
import { i18n } from '@/i18n'
import type { ApiEnvelope, AuthTokenBundle } from '@/types/api'

const ACCESS_TOKEN_KEY = 'xhibia_access_token'
const REFRESH_TOKEN_KEY = 'xhibia_refresh_token'

export const API_BASE_URL = (import.meta.env.VITE_API_BASE_URL || '/api/v1').replace(/\/$/, '')

export const tokenStorage = {
  getAccessToken(): string | null {
    return localStorage.getItem(ACCESS_TOKEN_KEY)
  },
  getRefreshToken(): string | null {
    return localStorage.getItem(REFRESH_TOKEN_KEY)
  },
  setTokens(accessToken: string, refreshToken: string): void {
    localStorage.setItem(ACCESS_TOKEN_KEY, accessToken)
    localStorage.setItem(REFRESH_TOKEN_KEY, refreshToken)
  },
  clear(): void {
    localStorage.removeItem(ACCESS_TOKEN_KEY)
    localStorage.removeItem(REFRESH_TOKEN_KEY)
  },
}

interface RetryableConfig extends InternalAxiosRequestConfig {
  _retry?: boolean
}

type SessionExpiredListener = () => void
let onSessionExpired: SessionExpiredListener | null = null

export function registerSessionExpiredListener(listener: SessionExpiredListener): void {
  onSessionExpired = listener
}

export const apiClient = axios.create({
  baseURL: API_BASE_URL,
  headers: {
    Accept: 'application/json',
    'Content-Type': 'application/json',
  },
  timeout: 15000,
})

let refreshPromise: Promise<string | null> | null = null

async function performSilentRefresh(): Promise<string | null> {
  const refreshToken = tokenStorage.getRefreshToken()
  if (!refreshToken) {
    return null
  }

  try {
    const response = await axios.post<ApiEnvelope<AuthTokenBundle>>(
      `${API_BASE_URL}/auth/refresh`,
      { refresh_token: refreshToken },
      {
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
        },
        timeout: 10000,
      },
    )

    const bundle = response.data.data
    tokenStorage.setTokens(bundle.access_token, bundle.refresh_token)
    return bundle.access_token
  } catch {
    tokenStorage.clear()
    onSessionExpired?.()
    return null
  }
}

apiClient.interceptors.request.use((config) => {
  const token = tokenStorage.getAccessToken()
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

apiClient.interceptors.response.use(
  (response) => response,
  async (error: AxiosError) => {
    const originalRequest = error.config as RetryableConfig | undefined
    const status = error.response?.status

    const isAuthEndpoint =
      originalRequest?.url?.includes('/auth/login') ||
      originalRequest?.url?.includes('/auth/register') ||
      originalRequest?.url?.includes('/auth/refresh')

    if (status === 401 && originalRequest && !originalRequest._retry && !isAuthEndpoint) {
      originalRequest._retry = true

      if (!refreshPromise) {
        refreshPromise = performSilentRefresh().finally(() => {
          refreshPromise = null
        })
      }

      const newToken = await refreshPromise
      if (newToken) {
        originalRequest.headers.Authorization = `Bearer ${newToken}`
        return apiClient(originalRequest)
      }
    }

    return Promise.reject(error)
  },
)

export function extractApiErrorCode(err: unknown): string | null {
  if (axios.isAxiosError(err)) {
    const data = err.response?.data as { error?: unknown } | undefined
    if (typeof data?.error === 'string' && data.error.trim()) {
      return data.error.trim()
    }
  }
  return null
}

const TRANSLATED_ERROR_CODES = new Set([
  'sales_not_started',
  'sales_ended',
  'per_user_limit_reached',
  'event_capacity_reached',
  'staff_quota_exceeded',
  'invitee_quota_exceeded',
  'duplicate_staff_email',
  'duplicate_invitee_email',
  'already_checked_in',
  'sold_out',
  'forbidden',
  'invalid_input',
  'promo_not_found',
  'promo_inactive',
  'promo_expired',
  'promo_quota_exceeded',
  'duplicate_promo_code',
  'ticket_already_cancelled',
  'cannot_cancel_checked_in_ticket',
  'tier_not_sold_out',
  'already_on_waitlist',
  'invalid_webhook_url',
])

export function extractApiErrorMessage(err: unknown, fallback?: string): string {
  const code = extractApiErrorCode(err)
  if (code && TRANSLATED_ERROR_CODES.has(code)) {
    return i18n.global.t(`errors.${code}`)
  }

  if (axios.isAxiosError(err)) {
    const data = err.response?.data as
      | { message?: string; detail?: string; errors?: Record<string, string[]> }
      | undefined
    if (data?.errors) {
      const firstField = Object.values(data.errors)[0]
      if (firstField && firstField[0]) {
        return firstField[0]
      }
    }
    if (typeof data?.message === 'string' && data.message.trim()) {
      return data.message
    }
    if (typeof data?.detail === 'string' && data.detail.trim()) {
      return data.detail
    }
  }
  if (err instanceof Error && err.message) {
    return err.message
  }
  return fallback ?? i18n.global.t('errors.generic')
}
