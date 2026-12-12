import { apiClient } from '@/api/client'
import type {
  ApiEnvelope,
  AttendeeExportFilters,
  CancelTicketResult,
  DeskAttendee,
  DeskBadge,
  EventApiKeyCreated,
  EventCapacity,
  EventItem,
  EventSettings,
  EventStatus,
  EventSummaryReport,
  EventType,
  Exhibitor,
  ExhibitorImportResult,
  ExhibitorInvitee,
  ExhibitorStaff,
  ExhibitorStatus,
  PaginatedResponse,
  PaymentRecord,
  Product,
  ProductAttributeValue,
  PromoCode,
  PromoValidationResult,
  DiscountType,
  Ticket,
  TicketType,
  WaitlistEntry,
  WalkInPaymentMethod,
  WebhookDelivery,
  WebhookEndpoint,
  WebhookEndpointCreated,
  WebhookEventType,
} from '@/types/api'

export interface CreateEventPayload {
  organizer_id: string
  title: string
  slug?: string
  description?: string
  venue: string
  starts_at: string
  ends_at: string
  status?: EventStatus
  event_type?: EventType
  settings?: Partial<EventSettings>
  max_capacity?: number | null
}

export interface UpdateEventPayload {
  title?: string
  description?: string | null
  venue?: string
  starts_at?: string
  ends_at?: string
  status?: EventStatus
  event_type?: EventType
  settings?: Partial<EventSettings>
  max_capacity?: number | null
}

export interface CreateExhibitorPayload {
  owner_user_id?: string | null
  company_name: string
  booth_number?: string | null
  description?: string | null
  website?: string | null
  status?: ExhibitorStatus
  staff_quota?: number
  invitee_quota?: number
}

export interface UpdateExhibitorQuotasPayload {
  staff_quota?: number
  invitee_quota?: number
}

export interface AddExhibitorStaffPayload {
  name: string
  email: string
  title?: string | null
}

export interface AddExhibitorInviteePayload {
  name: string
  email: string
  company?: string | null
  title?: string | null
}

export interface UpsertProductPayload {
  name: string
  sku?: string | null
  category: string
  description?: string | null
  attributes: Record<string, ProductAttributeValue>
  is_active?: boolean
}

export interface CreateTicketTypePayload {
  event_id: string
  name: string
  price_minor: number
  currency: string
  quota: number
  is_active?: boolean
  section?: string | null
  perks?: string[]
  badge_label?: string | null
  sales_starts_at?: string | null
  sales_ends_at?: string | null
  max_per_user?: number | null
}

export interface PurchaseTicketPayload {
  event_id: string
  ticket_type_id: string
  attendee_name: string
  attendee_email: string
  attendee_company?: string | null
  attendee_title?: string | null
  promo_code?: string | null
  idempotency_key: string
}

export interface CreatePromoCodePayload {
  code: string
  discount_type: DiscountType
  discount_value: number
  max_uses?: number | null
  expires_at?: string | null
  is_active?: boolean
}

export interface UpdatePromoCodePayload {
  is_active?: boolean
  max_uses?: number | null
  expires_at?: string | null
}

export interface ValidatePromoCodePayload {
  event_id: string
  ticket_type_id: string
  code: string
}

export interface CreateWebhookPayload {
  url: string
  description?: string | null
  subscribed_events: WebhookEventType[]
  is_active?: boolean
}

export interface UpdateWebhookPayload {
  url?: string
  description?: string | null
  subscribed_events?: WebhookEventType[]
  is_active?: boolean
}

export interface ListDeskAttendeesParams {
  q?: string
  status?: 'valid' | 'issued' | 'checked_in' | 'cancelled'
  limit?: number
}

export interface UpdateDeskAttendeePayload {
  attendee_name?: string
  attendee_company?: string | null
  attendee_title?: string | null
}

export interface CreateWalkInTicketPayload {
  event_id: string
  ticket_type_id: string
  attendee_name: string
  attendee_email: string
  attendee_company?: string | null
  attendee_title?: string | null
  payment_method: WalkInPaymentMethod
  mark_checked_in?: boolean
  idempotency_key: string
}

export const eventsApi = {
  async listPublished(perPage = 50): Promise<EventItem[]> {
    const res = await apiClient.get<PaginatedResponse<EventItem>>('/events', {
      params: { per_page: perPage },
    })
    return res.data.data
  },

  async getBySlug(slug: string): Promise<EventItem> {
    const res = await apiClient.get<ApiEnvelope<EventItem>>(`/events/${encodeURIComponent(slug)}`)
    return res.data.data
  },

  async listApprovedExhibitors(slug: string, perPage = 100): Promise<Exhibitor[]> {
    const res = await apiClient.get<PaginatedResponse<Exhibitor>>(
      `/events/${encodeURIComponent(slug)}/exhibitors`,
      { params: { per_page: perPage } },
    )
    return res.data.data
  },

  async listProducts(
    slug: string,
    params?: { category?: string; exhibitor_id?: string; per_page?: number },
  ): Promise<Product[]> {
    const res = await apiClient.get<PaginatedResponse<Product>>(
      `/events/${encodeURIComponent(slug)}/products`,
      { params: { per_page: 100, ...params } },
    )
    return res.data.data
  },

  async createEvent(payload: CreateEventPayload): Promise<EventItem> {
    const res = await apiClient.post<ApiEnvelope<EventItem>>('/events', payload)
    return res.data.data
  },

  async updateEvent(eventId: string, payload: UpdateEventPayload): Promise<EventItem> {
    const res = await apiClient.patch<ApiEnvelope<EventItem>>(`/events/${eventId}`, payload)
    return res.data.data
  },

  async createApiKey(eventId: string, name: string): Promise<EventApiKeyCreated> {
    const res = await apiClient.post<ApiEnvelope<EventApiKeyCreated>>(
      `/events/${eventId}/api-keys`,
      { name },
    )
    return res.data.data
  },

  async createExhibitor(eventId: string, payload: CreateExhibitorPayload): Promise<Exhibitor> {
    const res = await apiClient.post<ApiEnvelope<Exhibitor>>(
      `/events/${eventId}/exhibitors`,
      payload,
    )
    return res.data.data
  },

  async importExhibitorsCsv(eventId: string, file: File): Promise<ExhibitorImportResult> {
    const formData = new FormData()
    formData.append('file', file)
    const res = await apiClient.post<ApiEnvelope<ExhibitorImportResult>>(
      `/events/${encodeURIComponent(eventId)}/exhibitors/import`,
      formData,
      {
        headers: {
          'Content-Type': 'multipart/form-data',
        },
        timeout: 60000,
      },
    )
    return res.data.data
  },

  async updateExhibitorQuotas(
    exhibitorId: string,
    payload: UpdateExhibitorQuotasPayload,
  ): Promise<Exhibitor> {
    const res = await apiClient.patch<ApiEnvelope<Exhibitor>>(
      `/exhibitors/${encodeURIComponent(exhibitorId)}/quotas`,
      payload,
    )
    return res.data.data
  },

  async listExhibitorStaff(exhibitorId: string): Promise<ExhibitorStaff[]> {
    const res = await apiClient.get<ApiEnvelope<ExhibitorStaff[]>>(
      `/exhibitors/${encodeURIComponent(exhibitorId)}/staff`,
    )
    return res.data.data
  },

  async addExhibitorStaff(
    exhibitorId: string,
    payload: AddExhibitorStaffPayload,
  ): Promise<ExhibitorStaff> {
    const res = await apiClient.post<ApiEnvelope<ExhibitorStaff>>(
      `/exhibitors/${encodeURIComponent(exhibitorId)}/staff`,
      payload,
    )
    return res.data.data
  },

  async listExhibitorInvitees(exhibitorId: string): Promise<ExhibitorInvitee[]> {
    const res = await apiClient.get<ApiEnvelope<ExhibitorInvitee[]>>(
      `/exhibitors/${encodeURIComponent(exhibitorId)}/invitees`,
    )
    return res.data.data
  },

  async addExhibitorInvitee(
    exhibitorId: string,
    payload: AddExhibitorInviteePayload,
  ): Promise<ExhibitorInvitee> {
    const res = await apiClient.post<ApiEnvelope<ExhibitorInvitee>>(
      `/exhibitors/${encodeURIComponent(exhibitorId)}/invitees`,
      payload,
    )
    return res.data.data
  },

  async createProduct(exhibitorId: string, payload: UpsertProductPayload): Promise<Product> {
    const res = await apiClient.post<ApiEnvelope<Product>>(
      `/exhibitors/${exhibitorId}/products`,
      payload,
    )
    return res.data.data
  },

  async updateProduct(
    exhibitorId: string,
    productId: string,
    payload: Partial<UpsertProductPayload>,
  ): Promise<Product> {
    const res = await apiClient.patch<ApiEnvelope<Product>>(
      `/exhibitors/${exhibitorId}/products/${productId}`,
      payload,
    )
    return res.data.data
  },

  async deleteProduct(exhibitorId: string, productId: string): Promise<void> {
    await apiClient.delete(`/exhibitors/${exhibitorId}/products/${productId}`)
  },
}

export const ticketingApi = {
  async listTicketTypes(eventId: string): Promise<TicketType[]> {
    const res = await apiClient.get<ApiEnvelope<TicketType[]>>('/tickets/types', {
      params: { event_id: eventId },
    })
    return res.data.data
  },

  async createTicketType(payload: CreateTicketTypePayload): Promise<TicketType> {
    const res = await apiClient.post<ApiEnvelope<TicketType>>('/tickets/types', payload)
    return res.data.data
  },

  async setEventCapacity(eventId: string, maxCapacity: number | null): Promise<EventCapacity> {
    const res = await apiClient.put<ApiEnvelope<EventCapacity>>(
      `/tickets/events/${encodeURIComponent(eventId)}/capacity`,
      { max_capacity: maxCapacity },
    )
    return res.data.data
  },

  async getEventCapacity(eventId: string): Promise<EventCapacity> {
    const res = await apiClient.get<ApiEnvelope<EventCapacity>>(
      `/tickets/events/${encodeURIComponent(eventId)}/capacity`,
    )
    return res.data.data
  },

  async listPromoCodes(eventId: string): Promise<PromoCode[]> {
    const res = await apiClient.get<ApiEnvelope<PromoCode[]>>(
      `/tickets/events/${encodeURIComponent(eventId)}/promo-codes`,
    )
    return res.data.data
  },

  async createPromoCode(eventId: string, payload: CreatePromoCodePayload): Promise<PromoCode> {
    const res = await apiClient.post<ApiEnvelope<PromoCode>>(
      `/tickets/events/${encodeURIComponent(eventId)}/promo-codes`,
      payload,
    )
    return res.data.data
  },

  async updatePromoCode(
    promoCodeId: string,
    payload: UpdatePromoCodePayload,
  ): Promise<PromoCode> {
    const res = await apiClient.patch<ApiEnvelope<PromoCode>>(
      `/tickets/promo-codes/${encodeURIComponent(promoCodeId)}`,
      payload,
    )
    return res.data.data
  },

  async validatePromoCode(payload: ValidatePromoCodePayload): Promise<PromoValidationResult> {
    const res = await apiClient.post<ApiEnvelope<PromoValidationResult>>(
      '/tickets/promo-codes/validate',
      payload,
    )
    return res.data.data
  },

  async purchaseTicket(payload: PurchaseTicketPayload): Promise<Ticket> {
    const res = await apiClient.post<ApiEnvelope<Ticket>>('/tickets/purchase', payload)
    return res.data.data
  },

  async finalizeTicket(ticketId: string): Promise<Ticket> {
    const res = await apiClient.post<ApiEnvelope<Ticket>>(`/tickets/${ticketId}/finalize`)
    return res.data.data
  },

  async cancelTicket(ticketId: string, reason?: string): Promise<CancelTicketResult> {
    const trimmed = reason?.trim()
    const payload = trimmed ? { reason: trimmed } : {}
    const res = await apiClient.post<ApiEnvelope<CancelTicketResult>>(
      `/tickets/${encodeURIComponent(ticketId)}/cancel`,
      payload,
    )
    return res.data.data
  },

  async listMyTickets(): Promise<Ticket[]> {
    const res = await apiClient.get<ApiEnvelope<Ticket[]>>('/tickets/my')
    return res.data.data
  },

  async joinWaitlist(
    ticketTypeId: string,
    payload?: { attendee_name?: string; attendee_email?: string },
  ): Promise<WaitlistEntry> {
    const res = await apiClient.post<ApiEnvelope<WaitlistEntry>>(
      `/tickets/types/${encodeURIComponent(ticketTypeId)}/waitlist`,
      payload ?? {},
    )
    return res.data.data
  },

  async leaveWaitlist(ticketTypeId: string): Promise<WaitlistEntry> {
    const res = await apiClient.delete<ApiEnvelope<WaitlistEntry>>(
      `/tickets/types/${encodeURIComponent(ticketTypeId)}/waitlist`,
    )
    return res.data.data
  },

  async listMyWaitlist(): Promise<WaitlistEntry[]> {
    const res = await apiClient.get<ApiEnvelope<WaitlistEntry[]>>('/tickets/waitlist/my')
    return res.data.data
  },

  async listEventWaitlist(eventId: string): Promise<WaitlistEntry[]> {
    const res = await apiClient.get<ApiEnvelope<WaitlistEntry[]>>(
      `/tickets/events/${encodeURIComponent(eventId)}/waitlist`,
    )
    return res.data.data
  },

  async getEventSummary(eventId: string): Promise<EventSummaryReport> {
    const res = await apiClient.get<ApiEnvelope<EventSummaryReport>>(
      `/tickets/events/${encodeURIComponent(eventId)}/summary`,
    )
    return res.data.data
  },

  async exportEventAttendeesCsv(
    eventId: string,
    filters?: AttendeeExportFilters,
  ): Promise<Blob> {
    const params: Record<string, string> = {}
    if (filters?.status) params.status = filters.status
    if (filters?.ticket_type_id) params.ticket_type_id = filters.ticket_type_id
    if (filters?.payment_channel) params.payment_channel = filters.payment_channel
    if (filters?.q?.trim()) params.q = filters.q.trim()

    const res = await apiClient.get<Blob>(
      `/tickets/events/${encodeURIComponent(eventId)}/attendees/export`,
      {
        params,
        responseType: 'blob',
        headers: {
          Accept: 'text/csv',
        },
      },
    )
    return res.data
  },

  async listWebhooks(eventId: string): Promise<WebhookEndpoint[]> {
    const res = await apiClient.get<ApiEnvelope<WebhookEndpoint[]>>(
      `/tickets/events/${encodeURIComponent(eventId)}/webhooks`,
    )
    return res.data.data
  },

  async createWebhook(
    eventId: string,
    payload: CreateWebhookPayload,
  ): Promise<WebhookEndpointCreated> {
    const res = await apiClient.post<ApiEnvelope<WebhookEndpointCreated>>(
      `/tickets/events/${encodeURIComponent(eventId)}/webhooks`,
      payload,
    )
    return res.data.data
  },

  async updateWebhook(
    webhookId: string,
    payload: UpdateWebhookPayload,
  ): Promise<WebhookEndpoint> {
    const res = await apiClient.patch<ApiEnvelope<WebhookEndpoint>>(
      `/tickets/webhooks/${encodeURIComponent(webhookId)}`,
      payload,
    )
    return res.data.data
  },

  async deleteWebhook(webhookId: string): Promise<void> {
    await apiClient.delete(`/tickets/webhooks/${encodeURIComponent(webhookId)}`)
  },

  async listWebhookDeliveries(webhookId: string, limit = 20): Promise<WebhookDelivery[]> {
    const res = await apiClient.get<ApiEnvelope<WebhookDelivery[]>>(
      `/tickets/webhooks/${encodeURIComponent(webhookId)}/deliveries`,
      { params: { limit } },
    )
    return res.data.data
  },

  async sendTestWebhook(webhookId: string): Promise<WebhookDelivery> {
    const res = await apiClient.post<ApiEnvelope<WebhookDelivery>>(
      `/tickets/webhooks/${encodeURIComponent(webhookId)}/test`,
    )
    return res.data.data
  },
}

export const deskApi = {
  async listDeskAttendees(
    eventId: string,
    params?: ListDeskAttendeesParams,
  ): Promise<DeskAttendee[]> {
    const res = await apiClient.get<ApiEnvelope<DeskAttendee[]>>(
      `/desk/events/${encodeURIComponent(eventId)}/attendees`,
      { params },
    )
    return res.data.data
  },

  async updateDeskAttendee(
    ticketId: string,
    payload: UpdateDeskAttendeePayload,
  ): Promise<Ticket> {
    const res = await apiClient.patch<ApiEnvelope<Ticket>>(
      `/desk/tickets/${encodeURIComponent(ticketId)}/attendee`,
      payload,
    )
    return res.data.data
  },

  async printDeskBadge(ticketId: string, markCheckedIn = true): Promise<DeskBadge> {
    const res = await apiClient.post<ApiEnvelope<DeskBadge>>(
      `/desk/tickets/${encodeURIComponent(ticketId)}/badge`,
      { mark_checked_in: markCheckedIn },
    )
    return res.data.data
  },

  async createWalkInTicket(payload: CreateWalkInTicketPayload): Promise<DeskBadge> {
    const res = await apiClient.post<ApiEnvelope<DeskBadge>>('/desk/walk-in', payload)
    return res.data.data
  },
}

export const paymentsApi = {
  async getPayment(paymentId: string): Promise<PaymentRecord> {
    const res = await apiClient.get<PaymentRecord>(`/payments/${paymentId}`)
    return res.data
  },

  async confirmPayment(paymentId: string, cardLast4: string): Promise<PaymentRecord> {
    const res = await apiClient.post<PaymentRecord>(`/payments/${paymentId}/confirm`, {
      card_last4: cardLast4,
    })
    return res.data
  },
}
