import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { apiClient, registerSessionExpiredListener, tokenStorage } from '@/api/client'
import type { ApiEnvelope, AuthTokenBundle, User, UserRole } from '@/types/api'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const initialized = ref(false)
  const loading = ref(false)

  const isAuthenticated = computed(() => user.value !== null && tokenStorage.getAccessToken() !== null)
  const role = computed<UserRole | null>(() => user.value?.role ?? null)

  function hasRole(...roles: UserRole[]): boolean {
    return user.value !== null && roles.includes(user.value.role)
  }

  const canAccessDashboard = computed(() =>
    hasRole('super_admin', 'organizer', 'exhibitor', 'kiosk'),
  )
  const canManageEvents = computed(() => hasRole('super_admin', 'organizer'))
  const canManageCatalog = computed(() => hasRole('super_admin', 'organizer', 'exhibitor'))
  const canOperateDesk = computed(() => hasRole('super_admin', 'organizer', 'kiosk'))

  function clearSession(): void {
    tokenStorage.clear()
    user.value = null
  }

  registerSessionExpiredListener(() => {
    user.value = null
  })

  async function initialize(): Promise<void> {
    if (initialized.value) {
      return
    }
    initialized.value = true

    if (!tokenStorage.getAccessToken() && !tokenStorage.getRefreshToken()) {
      return
    }

    try {
      await fetchMe()
    } catch {
      clearSession()
    }
  }

  async function fetchMe(): Promise<User> {
    const res = await apiClient.get<ApiEnvelope<User>>('/auth/me')
    user.value = res.data.data
    return res.data.data
  }

  async function login(email: string, password: string): Promise<User> {
    loading.value = true
    try {
      const res = await apiClient.post<ApiEnvelope<AuthTokenBundle>>('/auth/login', {
        email,
        password,
      })
      const bundle = res.data.data
      tokenStorage.setTokens(bundle.access_token, bundle.refresh_token)
      user.value = bundle.user
      initialized.value = true
      return bundle.user
    } finally {
      loading.value = false
    }
  }

  async function register(name: string, email: string, password: string): Promise<User> {
    loading.value = true
    try {
      const res = await apiClient.post<ApiEnvelope<AuthTokenBundle>>('/auth/register', {
        name,
        email,
        password,
      })
      const bundle = res.data.data
      tokenStorage.setTokens(bundle.access_token, bundle.refresh_token)
      user.value = bundle.user
      initialized.value = true
      return bundle.user
    } finally {
      loading.value = false
    }
  }

  async function logout(): Promise<void> {
    const refreshToken = tokenStorage.getRefreshToken()
    try {
      if (refreshToken) {
        await apiClient.post('/auth/logout', { refresh_token: refreshToken })
      }
    } catch {
      // Clear local session even if server-side revocation fails.
    } finally {
      clearSession()
    }
  }

  return {
    user,
    initialized,
    loading,
    isAuthenticated,
    role,
    canAccessDashboard,
    canManageEvents,
    canManageCatalog,
    canOperateDesk,
    hasRole,
    initialize,
    fetchMe,
    login,
    register,
    logout,
    clearSession,
  }
})
