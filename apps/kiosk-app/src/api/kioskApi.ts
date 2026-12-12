import { apiClient } from '@/api/client'
import type {
  AuthTokenBundle,
  CheckinBadge,
  CheckinSnapshotResponse,
  CheckinSyncResponse,
  EventItem,
} from '@/types/kiosk'

export const kioskApi = {
  async login(email: string, password: string): Promise<AuthTokenBundle> {
    const response = await apiClient.post<{ data: AuthTokenBundle }>('/auth/login', {
      email,
      password,
    })
    return response.data.data
  },

  async logout(refreshToken: string): Promise<void> {
    await apiClient.post('/auth/logout', { refresh_token: refreshToken })
  },

  async listPublishedEvents(): Promise<EventItem[]> {
    const response = await apiClient.get<{ data: EventItem[] }>('/events', {
      params: { per_page: 100 },
    })
    return response.data.data
  },

  async scanCheckin(
    qrToken: string,
    eventId: string,
    options?: { timeoutMs?: number },
  ): Promise<CheckinBadge> {
    const response = await apiClient.post<{ data: CheckinBadge }>(
      '/checkin/scan',
      {
        qr_token: qrToken,
        event_id: eventId,
      },
      options?.timeoutMs ? { timeout: options.timeoutMs } : undefined,
    )
    return response.data.data
  },

  async fetchCheckinSnapshot(eventId: string): Promise<CheckinSnapshotResponse> {
    const response = await apiClient.get<CheckinSnapshotResponse>(
      `/checkin/events/${eventId}/snapshot`,
      { timeout: 10_000 },
    )
    return response.data
  },

  async syncOfflineCheckins(
    eventId: string,
    deviceId: string,
    records: Array<{ qr_token: string; checked_in_at: string }>,
  ): Promise<CheckinSyncResponse> {
    const response = await apiClient.post<{ data: CheckinSyncResponse }>(
      `/checkin/events/${eventId}/sync`,
      {
        device_id: deviceId,
        records,
      },
      { timeout: 10_000 },
    )
    return response.data.data
  },
}
