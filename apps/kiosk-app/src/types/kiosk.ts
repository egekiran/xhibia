export type UserRole = 'super_admin' | 'organizer' | 'exhibitor' | 'visitor' | 'kiosk'

export const ALLOWED_KIOSK_ROLES: readonly UserRole[] = [
  'kiosk',
  'organizer',
  'super_admin',
] as const

export interface User {
  id: string
  name: string
  email: string
  role: UserRole
  event_id: string | null
  is_active: boolean
}

export interface AuthTokenBundle {
  token_type: string
  access_token: string
  expires_in: number
  refresh_token: string
  user: User
}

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
  venue: string | null
  starts_at: string
  ends_at: string
  status: 'draft' | 'published' | 'archived'
  event_type: EventType
  settings: EventSettings
}

export interface CheckinBadge {
  ticket_id: string
  event_id: string
  attendee_name: string
  attendee_email: string
  attendee_company: string | null
  attendee_title: string | null
  ticket_type_name: string
  section: string | null
  perks: string[]
  badge_label: string | null
  checked_in_at: string
}

export type CheckinResponse = CheckinBadge

export interface GeneratedBadgePdf {
  bytes: Uint8Array
  blobUrl: string
  filename: string
}

export type ScanResult =
  | { kind: 'idle' }
  | {
      kind: 'success'
      qrToken: string
      badge: CheckinBadge
      pdf: GeneratedBadgePdf | null
      scannedAt: string
    }
  | {
      kind: 'already_checked_in'
      qrToken: string
      message: string
      scannedAt: string
    }
  | {
      kind: 'invalid'
      qrToken: string
      code: string
      message: string
      scannedAt: string
    }

export interface ScanHistoryEntry {
  id: string
  qrToken: string
  status: 'success' | 'already_checked_in' | 'invalid'
  label: string
  detail: string
  timestamp: string
}

export interface SnapshotPass {
  ticket_id: string
  qr_token: string
  attendee_name: string
  attendee_email: string
  attendee_company: string | null
  attendee_title: string | null
  ticket_type_name: string
  badge_label: string | null
  section: string | null
  perks: string[]
  status: 'issued' | 'checked_in' | string
  checked_in_at: string | null
}

export interface CheckinSnapshotResponse {
  data: SnapshotPass[]
  synced_at: string
  total: number
}

export interface PendingCheckinRecord {
  qr_token: string
  event_id: string
  checked_in_at: string
  created_at: string
}

export interface OfflineStats {
  cached_count: number
  pending_count: number
}

export type OfflineCheckinResult =
  | { status: 'ok'; badge: CheckinBadge }
  | { status: 'already_checked_in'; badge: null }
  | { status: 'not_found'; badge: null }

export interface CheckinSyncRecordResult {
  qr_token: string
  status: 'synced' | 'already_checked_in' | 'rejected'
  reason?: string
}

export interface CheckinSyncResponse {
  synced: number
  already_checked_in: number
  rejected: number
  results: CheckinSyncRecordResult[]
}
