import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { registerTokenBridge } from '@/api/client'
import { kioskApi } from '@/api/kioskApi'
import { i18n } from '@/i18n'
import {
  ALLOWED_KIOSK_ROLES,
  type AuthTokenBundle,
  type EventItem,
  type ScanHistoryEntry,
  type User,
} from '@/types/kiosk'

const MAX_HISTORY_ENTRIES = 25

export const useKioskStore = defineStore('kiosk', () => {
  const accessToken = ref<string | null>(null)
  const refreshToken = ref<string | null>(null)
  const user = ref<User | null>(null)
  const events = ref<EventItem[]>([])
  const lockedEvent = ref<EventItem | null>(null)
  const scanHistory = ref<ScanHistoryEntry[]>([])
  const isLoadingEvents = ref(false)
  const eventsError = ref<string | null>(null)

  const isAuthenticated = computed(() => Boolean(accessToken.value && user.value))
  const isEventLocked = computed(() => Boolean(lockedEvent.value))
  const scopedEventId = computed(() => user.value?.event_id ?? null)
  const lockedEventType = computed(() => lockedEvent.value?.event_type ?? null)
  const lockedEventSettings = computed(() => lockedEvent.value?.settings ?? null)
  const requiresBadgePrinting = computed(
    () => lockedEvent.value?.settings?.requires_badge_printing ?? true,
  )

  function clearSession(): void {
    accessToken.value = null
    refreshToken.value = null
    user.value = null
    events.value = []
    lockedEvent.value = null
    scanHistory.value = []
    eventsError.value = null
  }

  function applyBundle(bundle: AuthTokenBundle): void {
    accessToken.value = bundle.access_token
    refreshToken.value = bundle.refresh_token
    user.value = bundle.user
  }

  registerTokenBridge({
    getAccessToken: () => accessToken.value,
    getRefreshToken: () => refreshToken.value,
    onRefreshed: (bundle) => {
      applyBundle(bundle)
    },
    onRefreshFailed: () => {
      clearSession()
    },
  })

  async function fetchEvents(): Promise<EventItem[]> {
    isLoadingEvents.value = true
    eventsError.value = null
    try {
      const list = await kioskApi.listPublishedEvents()
      events.value = list

      if (lockedEvent.value) {
        const refreshed = list.find((item) => item.id === lockedEvent.value?.id)
        if (refreshed) {
          lockedEvent.value = refreshed
        }
      } else if (user.value?.event_id) {
        const scopedMatch = list.find((item) => item.id === user.value?.event_id)
        if (scopedMatch) {
          lockedEvent.value = scopedMatch
        }
      }

      return list
    } catch (error) {
      eventsError.value =
        error instanceof Error ? error.message : i18n.global.t('setup.loadEventsError')
      return []
    } finally {
      isLoadingEvents.value = false
    }
  }

  async function login(email: string, password: string): Promise<void> {
    const bundle = await kioskApi.login(email.trim(), password)

    if (!ALLOWED_KIOSK_ROLES.includes(bundle.user.role)) {
      try {
        await kioskApi.logout(bundle.refresh_token)
      } catch {
        // Ignore best-effort revocation for unauthorized role.
      }
      throw new Error(
        i18n.global.t('setup.roleNotAllowed', {
          role: i18n.global.t(`roles.${bundle.user.role}`),
        }),
      )
    }

    applyBundle(bundle)
    await fetchEvents()
  }

  function lockEvent(event: EventItem): void {
    if (lockedEvent.value?.id !== event.id) {
      scanHistory.value = []
    }
    lockedEvent.value = event
  }

  function unlockEvent(): void {
    lockedEvent.value = null
  }

  function recordScan(entry: Omit<ScanHistoryEntry, 'id'>): void {
    scanHistory.value = [
      {
        id: crypto.randomUUID(),
        ...entry,
      },
      ...scanHistory.value,
    ].slice(0, MAX_HISTORY_ENTRIES)
  }

  async function logout(): Promise<void> {
    const currentRefresh = refreshToken.value
    clearSession()
    if (currentRefresh) {
      try {
        await kioskApi.logout(currentRefresh)
      } catch {
        // Best-effort token revocation on operator sign-out.
      }
    }
  }

  return {
    accessToken,
    refreshToken,
    user,
    events,
    lockedEvent,
    scanHistory,
    isLoadingEvents,
    eventsError,
    isAuthenticated,
    isEventLocked,
    scopedEventId,
    lockedEventType,
    lockedEventSettings,
    requiresBadgePrinting,
    login,
    fetchEvents,
    lockEvent,
    unlockEvent,
    recordScan,
    logout,
  }
})
