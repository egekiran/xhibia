import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { registerTokenBridge } from '@/api/client'
import { kioskApi } from '@/api/kioskApi'
import { i18n } from '@/i18n'
import { offlineStore } from '@/services/offlineStore'
import {
  ALLOWED_KIOSK_ROLES,
  type AuthTokenBundle,
  type EventItem,
  type ScanHistoryEntry,
  type User,
} from '@/types/kiosk'

const MAX_HISTORY_ENTRIES = 25
const SYNC_BATCH_LIMIT = 500
const DEVICE_ID_STORAGE_KEY = 'xhibia_kiosk_device_id'
const SNAPSHOT_REFRESH_MS = 60_000
const PENDING_SYNC_INTERVAL_MS = 15_000

function getOrCreateDeviceId(): string {
  try {
    const existing = window.localStorage.getItem(DEVICE_ID_STORAGE_KEY)
    if (existing && existing.trim()) {
      return existing.trim()
    }
    const generated = `kiosk-${crypto.randomUUID().slice(0, 12)}`
    window.localStorage.setItem(DEVICE_ID_STORAGE_KEY, generated)
    return generated
  } catch {
    return `kiosk-${Date.now()}`
  }
}

export const useKioskStore = defineStore('kiosk', () => {
  const accessToken = ref<string | null>(null)
  const refreshToken = ref<string | null>(null)
  const user = ref<User | null>(null)
  const events = ref<EventItem[]>([])
  const lockedEvent = ref<EventItem | null>(null)
  const scanHistory = ref<ScanHistoryEntry[]>([])
  const isLoadingEvents = ref(false)
  const eventsError = ref<string | null>(null)

  const deviceId = ref<string>(getOrCreateDeviceId())
  const isOnline = ref<boolean>(typeof navigator !== 'undefined' ? navigator.onLine : true)
  const isSyncing = ref<boolean>(false)
  const cachedPassCount = ref<number>(0)
  const pendingSyncCount = ref<number>(0)
  const lastSyncedAt = ref<string | null>(null)

  let snapshotTimerId: ReturnType<typeof setInterval> | null = null
  let pendingSyncTimerId: ReturnType<typeof setInterval> | null = null
  let listenersAttached = false

  const isAuthenticated = computed(() => Boolean(accessToken.value && user.value))
  const isEventLocked = computed(() => Boolean(lockedEvent.value))
  const scopedEventId = computed(() => user.value?.event_id ?? null)
  const lockedEventType = computed(() => lockedEvent.value?.event_type ?? null)
  const lockedEventSettings = computed(() => lockedEvent.value?.settings ?? null)
  const requiresBadgePrinting = computed(
    () => lockedEvent.value?.settings?.requires_badge_printing ?? true,
  )

  async function refreshOfflineStats(eventId?: string): Promise<void> {
    const targetEventId = eventId ?? lockedEvent.value?.id
    if (!targetEventId) {
      cachedPassCount.value = 0
      pendingSyncCount.value = 0
      return
    }
    try {
      const stats = await offlineStore.getOfflineStats(targetEventId)
      cachedPassCount.value = stats.cached_count
      pendingSyncCount.value = stats.pending_count
    } catch {
      // Keep previous counts if local store lookup fails transiently.
    }
  }

  async function refreshSnapshot(eventId?: string): Promise<boolean> {
    const targetEventId = eventId ?? lockedEvent.value?.id
    if (!targetEventId || !isAuthenticated.value || !isOnline.value) {
      return false
    }
    try {
      const snapshot = await kioskApi.fetchCheckinSnapshot(targetEventId)
      const stats = await offlineStore.saveSnapshot(targetEventId, snapshot.data)
      if (lockedEvent.value?.id === targetEventId) {
        cachedPassCount.value = stats.cached_count
        pendingSyncCount.value = stats.pending_count
        lastSyncedAt.value = snapshot.synced_at || new Date().toISOString()
      }
      return true
    } catch {
      return false
    }
  }

  async function syncPendingCheckins(eventId?: string): Promise<boolean> {
    const targetEventId = eventId ?? lockedEvent.value?.id
    if (!targetEventId || !isAuthenticated.value || !isOnline.value || isSyncing.value) {
      return false
    }

    isSyncing.value = true
    try {
      const pending = await offlineStore.listPendingSync(targetEventId)
      if (pending.length === 0) {
        pendingSyncCount.value = 0
        return true
      }

      for (let i = 0; i < pending.length; i += SYNC_BATCH_LIMIT) {
        const chunk = pending.slice(i, i + SYNC_BATCH_LIMIT)
        const syncResult = await kioskApi.syncOfflineCheckins(
          targetEventId,
          deviceId.value,
          chunk.map((item) => ({
            qr_token: item.qr_token,
            checked_in_at: item.checked_in_at,
          })),
        )
        const processedTokens = syncResult.results.map((r) => r.qr_token)
        const stats = await offlineStore.markSynced(targetEventId, processedTokens)
        if (lockedEvent.value?.id === targetEventId) {
          cachedPassCount.value = stats.cached_count
          pendingSyncCount.value = stats.pending_count
        }
      }

      lastSyncedAt.value = new Date().toISOString()
      return true
    } catch {
      return false
    } finally {
      isSyncing.value = false
    }
  }

  async function syncNow(): Promise<void> {
    const targetEventId = lockedEvent.value?.id
    if (!targetEventId) return
    if (typeof navigator !== 'undefined') {
      isOnline.value = navigator.onLine
    }
    if (!isOnline.value) return
    await syncPendingCheckins(targetEventId)
    await refreshSnapshot(targetEventId)
  }

  function handleWindowOnline(): void {
    isOnline.value = true
    void syncNow()
  }

  function handleWindowOffline(): void {
    isOnline.value = false
  }

  function startOfflineSyncLoops(): void {
    if (typeof window !== 'undefined' && !listenersAttached) {
      window.addEventListener('online', handleWindowOnline)
      window.addEventListener('offline', handleWindowOffline)
      listenersAttached = true
    }

    if (snapshotTimerId === null) {
      snapshotTimerId = setInterval(() => {
        if (isOnline.value && lockedEvent.value && isAuthenticated.value) {
          void refreshSnapshot(lockedEvent.value.id)
        }
      }, SNAPSHOT_REFRESH_MS)
    }

    if (pendingSyncTimerId === null) {
      pendingSyncTimerId = setInterval(() => {
        if (
          isOnline.value &&
          lockedEvent.value &&
          isAuthenticated.value &&
          pendingSyncCount.value > 0
        ) {
          void syncPendingCheckins(lockedEvent.value.id)
        }
      }, PENDING_SYNC_INTERVAL_MS)
    }
  }

  function stopOfflineSyncLoops(): void {
    if (typeof window !== 'undefined' && listenersAttached) {
      window.removeEventListener('online', handleWindowOnline)
      window.removeEventListener('offline', handleWindowOffline)
      listenersAttached = false
    }
    if (snapshotTimerId !== null) {
      clearInterval(snapshotTimerId)
      snapshotTimerId = null
    }
    if (pendingSyncTimerId !== null) {
      clearInterval(pendingSyncTimerId)
      pendingSyncTimerId = null
    }
  }

  function clearSession(): void {
    stopOfflineSyncLoops()
    accessToken.value = null
    refreshToken.value = null
    user.value = null
    events.value = []
    lockedEvent.value = null
    scanHistory.value = []
    eventsError.value = null
    cachedPassCount.value = 0
    pendingSyncCount.value = 0
    lastSyncedAt.value = null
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
          lockEvent(scopedMatch)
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
      lastSyncedAt.value = null
    }
    lockedEvent.value = event
    void refreshOfflineStats(event.id)
    if (isOnline.value) {
      void (async () => {
        await syncPendingCheckins(event.id)
        await refreshSnapshot(event.id)
      })()
    }
  }

  function unlockEvent(): void {
    stopOfflineSyncLoops()
    lockedEvent.value = null
    cachedPassCount.value = 0
    pendingSyncCount.value = 0
    lastSyncedAt.value = null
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
    deviceId,
    isOnline,
    isSyncing,
    cachedPassCount,
    pendingSyncCount,
    lastSyncedAt,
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
    refreshOfflineStats,
    refreshSnapshot,
    syncPendingCheckins,
    syncNow,
    startOfflineSyncLoops,
    stopOfflineSyncLoops,
  }
})
