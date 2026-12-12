export type UserRole = 'super_admin' | 'organizer' | 'exhibitor' | 'visitor' | 'kiosk'

export interface User {
  id: string
  name: string
  email: string
  role: UserRole
  event_id: string | null
  is_active: boolean
  created_at: string
  updated_at: string
}

export interface AuthTokenBundle {
  token_type: string
  access_token: string
  expires_in: number
  refresh_token: string
  user: User
}

export type EventStatus = 'draft' | 'published' | 'archived'

export type EventType = 'exhibition' | 'conference' | 'concert' | 'gallery'

export interface EventSettings {
  has_exhibitors: boolean
  requires_badge_printing: boolean
  allow_walk_in_sales: boolean
  collect_company_info: boolean
}

export interface EventItem {
  id: string
  organizer_id: string
  title: string
  slug: string
  description: string | null
  venue: string
  starts_at: string
  ends_at: string
  status: EventStatus
  event_type: EventType
  settings: EventSettings
  max_capacity: number | null
  created_at: string
  updated_at: string
}

export interface EventCapacity {
  event_id: string
  max_capacity: number | null
  total_sold: number
  remaining: number | null
}

export interface EventApiKeyCreated {
  id: string
  event_id: string
  name: string
  key_prefix: string
  api_key: string
  is_active: boolean
  created_at: string
}

export type ExhibitorStatus = 'pending' | 'approved' | 'rejected'

export interface Exhibitor {
  id: string
  event_id: string
  owner_user_id: string | null
  company_name: string
  booth_number: string | null
  description: string | null
  website: string | null
  status: ExhibitorStatus
  staff_quota: number
  invitee_quota: number
  staff_count: number
  invitee_count: number
  created_at: string
  updated_at: string
}

export interface ExhibitorStaff {
  id: string
  event_id: string
  exhibitor_id: string
  name: string
  full_name: string
  email: string
  title: string | null
  created_at: string
  updated_at: string
}

export interface ExhibitorInvitee {
  id: string
  event_id: string
  exhibitor_id: string
  name: string
  full_name: string
  email: string
  company: string | null
  company_name: string | null
  title: string | null
  created_at: string
  updated_at: string
}

export interface ExhibitorImportRowError {
  row: number
  email: string
  reason: string
}

export interface ExhibitorImportResult {
  total_rows: number
  created: number
  skipped: number
  failed: number
  errors: ExhibitorImportRowError[]
}

export type ProductAttributeValue =
  | string
  | number
  | boolean
  | null
  | ProductAttributeValue[]
  | { [key: string]: ProductAttributeValue }

export interface Product {
  id: string
  event_id: string
  exhibitor_id: string
  name: string
  sku: string | null
  category: string
  description: string | null
  attributes: Record<string, ProductAttributeValue>
  is_active: boolean
  created_at: string
  updated_at: string
}

export interface TicketType {
  id: string
  event_id: string
  name: string
  price_minor: number
  currency: string
  quota: number
  sold_count: number
  remaining_quota: number
  is_active: boolean
  section: string | null
  perks: string[]
  badge_label: string | null
  sales_starts_at: string | null
  sales_ends_at: string | null
  max_per_user: number | null
  created_at: string
  updated_at: string
}

export type TicketStatus = 'pending_payment' | 'issued' | 'cancelled' | 'checked_in'

export type PaymentChannel = 'online' | 'cash' | 'pos' | 'free'

export type WalkInPaymentMethod = 'free' | 'cash' | 'pos'

export type DiscountType = 'percentage' | 'fixed'

export interface PromoCode {
  id: string
  event_id: string
  code: string
  discount_type: DiscountType
  discount_value: number
  max_uses: number | null
  used_count: number
  expires_at: string | null
  is_active: boolean
  created_at: string
}

export interface PromoValidationResult {
  code: string
  discount_type: DiscountType
  discount_value: number
  original_price_minor: number
  discount_minor: number
  final_price_minor: number
}

export interface Ticket {
  id: string
  event_id: string
  ticket_type_id: string
  ticket_type_name?: string
  currency?: string
  section?: string | null
  perks?: string[]
  badge_label?: string | null
  user_id: string
  idempotency_key: string
  attendee_name: string
  attendee_email: string
  attendee_company?: string | null
  attendee_title?: string | null
  payment_id: string | null
  payment_channel?: PaymentChannel
  issued_by_user_id?: string | null
  promo_code_id?: string | null
  discount_minor?: number
  final_price_minor?: number | null
  status: TicketStatus
  qr_token: string | null
  checked_in_at: string | null
  cancelled_at?: string | null
  cancelled_by_user_id?: string | null
  cancellation_reason?: string | null
  refund_id?: string | null
  created_at: string
  updated_at: string
}

export interface CancelTicketResult extends Ticket {
  refunded_amount_minor: number
  refund_status?: string
}

export type WaitlistStatus = 'waiting' | 'notified' | 'cancelled'

export interface WaitlistEntry {
  id: string
  event_id: string
  ticket_type_id: string
  ticket_type_name?: string
  user_id: string
  attendee_name: string
  attendee_email: string
  status: WaitlistStatus
  position?: number | null
  notified_at?: string | null
  created_at: string
}

export interface TierSummaryItem {
  ticket_type_id: string
  name: string
  badge_label: string | null
  section: string | null
  quota: number
  sold_count: number
  checked_in_count: number
  cancelled_count: number
  net_revenue_minor: number
  currency: string
}

export interface PaymentChannelSummaryItem {
  channel: PaymentChannel
  count: number
  net_revenue_minor: number
}

export interface EventSummaryReport {
  event_id: string
  total_active_tickets: number
  total_checked_in: number
  total_cancelled: number
  check_in_rate: number
  waitlist_waiting_count: number
  gross_revenue_minor: number
  total_discount_minor: number
  net_revenue_minor: number
  currency: string
  tiers: TierSummaryItem[]
  payment_channels: PaymentChannelSummaryItem[]
}

export interface AttendeeExportFilters {
  status?: 'issued' | 'checked_in' | 'cancelled'
  ticket_type_id?: string
  payment_channel?: PaymentChannel
  q?: string
}

export type WebhookEventType = 'ticket.issued' | 'ticket.cancelled' | 'checkin.recorded'

export type WebhookDeliveryStatus = 'succeeded' | 'failed'

export interface WebhookEndpoint {
  id: string
  event_id: string
  url: string
  description: string | null
  secret_masked: string
  subscribed_events: WebhookEventType[]
  is_active: boolean
  last_delivery_status?: WebhookDeliveryStatus | null
  last_delivered_at?: string | null
  created_at: string
  updated_at: string
}

export interface WebhookEndpointCreated extends WebhookEndpoint {
  secret: string
}

export interface WebhookDelivery {
  id: string
  webhook_endpoint_id: string
  event_type: string
  status: WebhookDeliveryStatus
  response_status: number | null
  attempt_count: number
  error_message: string | null
  delivered_at: string
}

export interface DeskAttendee {
  ticket_id: string
  event_id: string
  ticket_type_id: string
  attendee_name: string
  attendee_email: string
  attendee_company: string | null
  attendee_title: string | null
  status: TicketStatus
  checked_in_at: string | null
  qr_token: string | null
  ticket_type_name: string
  badge_label: string | null
  section: string | null
  payment_channel: PaymentChannel
  created_at: string
}

export interface DeskBadge {
  ticket_id: string
  event_id: string
  attendee_name: string
  attendee_email: string
  attendee_company: string | null
  attendee_title: string | null
  ticket_type_name: string
  badge_label: string | null
  section: string | null
  perks: string[]
  qr_token: string | null
  checked_in_at: string | null
  payment_channel: PaymentChannel
  reprint: boolean
}

export type PaymentStatus = 'pending' | 'paid' | 'failed' | 'refunded'

export interface PaymentRecord {
  id: string
  idempotency_key: string
  event_id: string
  order_id: string
  user_id: string
  amount_minor: number
  currency: string
  status: PaymentStatus
  card_last4: string | null
  failure_reason: string | null
  created_at: string
  updated_at: string
}

export interface ApiEnvelope<T> {
  data: T
}

export interface PaginatedResponse<T> {
  data: T[]
  meta?: {
    current_page: number
    last_page: number
    per_page: number
    total: number
  }
}
