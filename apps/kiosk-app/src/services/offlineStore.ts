import type {
  CheckinBadge,
  OfflineCheckinResult,
  OfflineStats,
  PendingCheckinRecord,
  SnapshotPass,
} from '@/types/kiosk'
import { isTauriRuntime } from '@/utils/badgePdf'

const PASSES_STORAGE_PREFIX = 'xhibia_kiosk_passes_'
const PENDING_STORAGE_PREFIX = 'xhibia_kiosk_pending_'

interface OfflineStoreAdapter {
  saveSnapshot(eventId: string, passes: SnapshotPass[]): Promise<OfflineStats>
  checkInOffline(
    eventId: string,
    qrToken: string,
    checkedInAt: string,
  ): Promise<OfflineCheckinResult>
  markLocalCheckedIn(eventId: string, qrToken: string, checkedInAt: string): Promise<void>
  listPendingSync(eventId: string): Promise<PendingCheckinRecord[]>
  markSynced(eventId: string, qrTokens: string[]): Promise<OfflineStats>
  getOfflineStats(eventId: string): Promise<OfflineStats>
}

function readBrowserJson<T>(key: string, fallback: T): T {
  try {
    const raw = window.localStorage.getItem(key)
    if (!raw) return fallback
    return JSON.parse(raw) as T
  } catch {
    return fallback
  }
}

function writeBrowserJson<T>(key: string, value: T): void {
  try {
    window.localStorage.setItem(key, JSON.stringify(value))
  } catch {
    // Ignore storage quota errors in restricted browser modes.
  }
}

function passesKey(eventId: string): string {
  return `${PASSES_STORAGE_PREFIX}${eventId}`
}

function pendingKey(eventId: string): string {
  return `${PENDING_STORAGE_PREFIX}${eventId}`
}

const browserOfflineStore: OfflineStoreAdapter = {
  async saveSnapshot(eventId: string, passes: SnapshotPass[]): Promise<OfflineStats> {
    const existingPasses = readBrowserJson<Record<string, SnapshotPass>>(passesKey(eventId), {})
    const pendingList = readBrowserJson<PendingCheckinRecord[]>(pendingKey(eventId), [])
    const pendingByToken = new Map<string, PendingCheckinRecord>()
    for (const item of pendingList) {
      pendingByToken.set(item.qr_token, item)
    }

    const nextPasses: Record<string, SnapshotPass> = {}

    // Keep any locally pending pass even if it has not appeared in the server response yet.
    for (const [token, existing] of Object.entries(existingPasses)) {
      if (pendingByToken.has(token)) {
        nextPasses[token] = existing
      }
    }

    for (const pass of passes) {
      const token = pass.qr_token.trim()
      if (!token) continue
      const pending = pendingByToken.get(token)
      nextPasses[token] = pending
        ? {
            ...pass,
            qr_token: token,
            perks: Array.isArray(pass.perks) ? pass.perks : [],
            status: 'checked_in',
            checked_in_at: pending.checked_in_at,
          }
        : {
            ...pass,
            qr_token: token,
            perks: Array.isArray(pass.perks) ? pass.perks : [],
          }
    }

    writeBrowserJson(passesKey(eventId), nextPasses)
    return {
      cached_count: Object.keys(nextPasses).length,
      pending_count: pendingList.length,
    }
  },

  async checkInOffline(
    eventId: string,
    qrToken: string,
    checkedInAt: string,
  ): Promise<OfflineCheckinResult> {
    const token = qrToken.trim()
    if (!token) {
      return { status: 'not_found', badge: null }
    }

    const passes = readBrowserJson<Record<string, SnapshotPass>>(passesKey(eventId), {})
    const match = passes[token]
    if (!match) {
      return { status: 'not_found', badge: null }
    }

    if (match.status === 'checked_in') {
      return { status: 'already_checked_in', badge: null }
    }

    if (match.status !== 'issued') {
      return { status: 'not_found', badge: null }
    }

    passes[token] = {
      ...match,
      status: 'checked_in',
      checked_in_at: checkedInAt,
    }
    writeBrowserJson(passesKey(eventId), passes)

    const pending = readBrowserJson<PendingCheckinRecord[]>(pendingKey(eventId), [])
    if (!pending.some((item) => item.qr_token === token)) {
      pending.push({
        qr_token: token,
        event_id: eventId,
        checked_in_at: checkedInAt,
        created_at: checkedInAt,
      })
      writeBrowserJson(pendingKey(eventId), pending)
    }

    const badge: CheckinBadge = {
      ticket_id: match.ticket_id,
      event_id: eventId,
      attendee_name: match.attendee_name,
      attendee_email: match.attendee_email,
      attendee_company: match.attendee_company,
      attendee_title: match.attendee_title,
      ticket_type_name: match.ticket_type_name,
      section: match.section,
      perks: Array.isArray(match.perks) ? match.perks : [],
      badge_label: match.badge_label,
      checked_in_at: checkedInAt,
    }

    return { status: 'ok', badge }
  },

  async markLocalCheckedIn(
    eventId: string,
    qrToken: string,
    checkedInAt: string,
  ): Promise<void> {
    const token = qrToken.trim()
    if (!token) return
    const passes = readBrowserJson<Record<string, SnapshotPass>>(passesKey(eventId), {})
    const match = passes[token]
    if (!match) return
    passes[token] = {
      ...match,
      status: 'checked_in',
      checked_in_at: checkedInAt,
    }
    writeBrowserJson(passesKey(eventId), passes)
  },

  async listPendingSync(eventId: string): Promise<PendingCheckinRecord[]> {
    return readBrowserJson<PendingCheckinRecord[]>(pendingKey(eventId), [])
  },

  async markSynced(eventId: string, qrTokens: string[]): Promise<OfflineStats> {
    const removeSet = new Set(qrTokens.map((t) => t.trim()).filter(Boolean))
    const pending = readBrowserJson<PendingCheckinRecord[]>(pendingKey(eventId), [])
    const remaining = pending.filter((item) => !removeSet.has(item.qr_token))
    writeBrowserJson(pendingKey(eventId), remaining)

    const passes = readBrowserJson<Record<string, SnapshotPass>>(passesKey(eventId), {})
    return {
      cached_count: Object.keys(passes).length,
      pending_count: remaining.length,
    }
  },

  async getOfflineStats(eventId: string): Promise<OfflineStats> {
    const passes = readBrowserJson<Record<string, SnapshotPass>>(passesKey(eventId), {})
    const pending = readBrowserJson<PendingCheckinRecord[]>(pendingKey(eventId), [])
    return {
      cached_count: Object.keys(passes).length,
      pending_count: pending.length,
    }
  },
}

const tauriOfflineStore: OfflineStoreAdapter = {
  async saveSnapshot(eventId: string, passes: SnapshotPass[]): Promise<OfflineStats> {
    const { invoke } = await import('@tauri-apps/api/core')
    return invoke<OfflineStats>('kiosk_save_snapshot', { eventId, passes })
  },

  async checkInOffline(
    eventId: string,
    qrToken: string,
    checkedInAt: string,
  ): Promise<OfflineCheckinResult> {
    const { invoke } = await import('@tauri-apps/api/core')
    return invoke<OfflineCheckinResult>('kiosk_check_in_offline', {
      eventId,
      qrToken,
      checkedInAt,
    })
  },

  async markLocalCheckedIn(
    eventId: string,
    qrToken: string,
    checkedInAt: string,
  ): Promise<void> {
    const { invoke } = await import('@tauri-apps/api/core')
    await invoke<void>('kiosk_mark_local_checked_in', {
      eventId,
      qrToken,
      checkedInAt,
    })
  },

  async listPendingSync(eventId: string): Promise<PendingCheckinRecord[]> {
    const { invoke } = await import('@tauri-apps/api/core')
    return invoke<PendingCheckinRecord[]>('kiosk_list_pending_sync', { eventId })
  },

  async markSynced(eventId: string, qrTokens: string[]): Promise<OfflineStats> {
    const { invoke } = await import('@tauri-apps/api/core')
    return invoke<OfflineStats>('kiosk_mark_synced', { eventId, qrTokens })
  },

  async getOfflineStats(eventId: string): Promise<OfflineStats> {
    const { invoke } = await import('@tauri-apps/api/core')
    return invoke<OfflineStats>('kiosk_get_offline_stats', { eventId })
  },
}

function activeAdapter(): OfflineStoreAdapter {
  return isTauriRuntime() ? tauriOfflineStore : browserOfflineStore
}

export const offlineStore: OfflineStoreAdapter = {
  saveSnapshot: (eventId, passes) => activeAdapter().saveSnapshot(eventId, passes),
  checkInOffline: (eventId, qrToken, checkedInAt) =>
    activeAdapter().checkInOffline(eventId, qrToken, checkedInAt),
  markLocalCheckedIn: (eventId, qrToken, checkedInAt) =>
    activeAdapter().markLocalCheckedIn(eventId, qrToken, checkedInAt),
  listPendingSync: (eventId) => activeAdapter().listPendingSync(eventId),
  markSynced: (eventId, qrTokens) => activeAdapter().markSynced(eventId, qrTokens),
  getOfflineStats: (eventId) => activeAdapter().getOfflineStats(eventId),
}
