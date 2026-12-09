import { apiClient } from '@/api/client'
import type { AuthTokenBundle, CheckinBadge, EventItem } from '@/types/kiosk'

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

  async scanCheckin(qrToken: string, eventId: string): Promise<CheckinBadge> {
    const response = await apiClient.post<{ data: CheckinBadge }>('/checkin/scan', {
      qr_token: qrToken,
      event_id: eventId,
    })
    return response.data.data
  },
}
