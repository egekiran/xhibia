import type { CreateTicketTypePayload } from '@/api/services'
import type { EventType } from '@/types/api'

export const BADGE_LABEL_PRESETS = [
  'Visitor',
  'VIP',
  'Exhibitor',
  'Staff',
  'Press',
  'Student',
] as const

export const MAX_PERKS_PER_SEGMENT = 10

export type SupportedCurrency = 'TRY' | 'USD' | 'EUR'

export interface TicketSegmentDraft {
  id: string
  name: string
  price_major: string | number
  currency: SupportedCurrency
  quota: number
  badge_label: string
  section: string
  max_per_user: string | number
  sales_starts_at: string
  sales_ends_at: string
  perks: string[]
  perkDraft: string
  showAdvanced: boolean
  status: 'pending' | 'created' | 'failed'
  error: string | null
}

export function normalizeNumericInput(raw: string | number | null | undefined): string {
  if (raw === null || raw === undefined) return ''
  return String(raw).trim()
}

export function createEmptySegmentDraft(
  overrides: Partial<Omit<TicketSegmentDraft, 'id' | 'status' | 'error'>> = {},
): TicketSegmentDraft {
  return {
    id: crypto.randomUUID(),
    name: '',
    price_major: '0',
    currency: 'TRY',
    quota: 100,
    badge_label: '',
    section: '',
    max_per_user: '',
    sales_starts_at: '',
    sales_ends_at: '',
    perks: [],
    perkDraft: '',
    showAdvanced: false,
    status: 'pending',
    error: null,
    ...overrides,
  }
}

export function createPresetSegmentDrafts(eventType: EventType): TicketSegmentDraft[] {
  switch (eventType) {
    case 'exhibition':
      return [
        createEmptySegmentDraft({
          name: 'Standard Visitor',
          price_major: '0',
          quota: 500,
          badge_label: 'Visitor',
          section: 'Expo Hall',
          perks: ['Exhibition Floor Access'],
        }),
        createEmptySegmentDraft({
          name: 'VIP Pass',
          price_major: '1500',
          quota: 50,
          badge_label: 'VIP',
          section: 'VIP Lounge',
          max_per_user: '2',
          perks: ['VIP Lounge Access', 'Priority Check-in'],
        }),
      ]
    case 'conference':
      return [
        createEmptySegmentDraft({
          name: 'Standard Delegate',
          price_major: '750',
          quota: 300,
          badge_label: 'Visitor',
          section: 'Main Auditorium',
          perks: ['All Keynote Sessions'],
        }),
        createEmptySegmentDraft({
          name: 'VIP Delegate',
          price_major: '2000',
          quota: 50,
          badge_label: 'VIP',
          section: 'Front Row & Lounge',
          max_per_user: '2',
          perks: ['VIP Lounge Access', 'Speaker Networking'],
        }),
      ]
    case 'concert':
      return [
        createEmptySegmentDraft({
          name: 'General Admission',
          price_major: '500',
          quota: 500,
          badge_label: 'Visitor',
          section: 'Main Floor',
          max_per_user: '4',
        }),
        createEmptySegmentDraft({
          name: 'Front Stage',
          price_major: '1500',
          quota: 100,
          badge_label: 'VIP',
          section: 'Front Stage',
          max_per_user: '2',
          perks: ['Early Entry', 'Front Stage Pit'],
        }),
      ]
    case 'gallery':
      return [
        createEmptySegmentDraft({
          name: 'Standard Entry',
          price_major: '200',
          quota: 200,
          badge_label: 'Visitor',
          section: 'Main Gallery',
        }),
        createEmptySegmentDraft({
          name: 'Student Pass',
          price_major: '0',
          quota: 100,
          badge_label: 'Student',
          section: 'Main Gallery',
          max_per_user: '1',
          perks: ['Student ID Required'],
        }),
      ]
  }
}

export function validateSegmentDrafts(drafts: TicketSegmentDraft[]): string | null {
  for (let i = 0; i < drafts.length; i++) {
    const draft = drafts[i]
    if (!draft || draft.status === 'created') continue

    const label = draft.name.trim() || `Segment #${i + 1}`

    if (!draft.name.trim()) {
      return `Segment #${i + 1}: tier name is required.`
    }

    const priceStr = normalizeNumericInput(draft.price_major) || '0'
    const parsedPrice = Number.parseFloat(priceStr)
    if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
      return `${label}: price must be 0 or greater.`
    }

    if (!Number.isInteger(Number(draft.quota)) || Number(draft.quota) < 1) {
      return `${label}: quota must be a whole number of at least 1.`
    }

    const maxPerUserStr = normalizeNumericInput(draft.max_per_user)
    if (maxPerUserStr) {
      const parsedMax = Number.parseInt(maxPerUserStr, 10)
      if (!Number.isFinite(parsedMax) || parsedMax < 1 || String(parsedMax) !== maxPerUserStr) {
        return `${label}: max per user must be a whole number of at least 1.`
      }
    }

    if (draft.sales_starts_at && draft.sales_ends_at) {
      const startMs = new Date(draft.sales_starts_at).getTime()
      const endMs = new Date(draft.sales_ends_at).getTime()
      if (!Number.isNaN(startMs) && !Number.isNaN(endMs) && endMs <= startMs) {
        return `${label}: sales end time must be after sales start time.`
      }
    }

    const pendingPerkCount = draft.perkDraft.trim() ? 1 : 0
    if (draft.perks.length + pendingPerkCount > MAX_PERKS_PER_SEGMENT) {
      return `${label}: at most ${MAX_PERKS_PER_SEGMENT} perks are allowed.`
    }
  }

  return null
}

export function toCreateTicketTypePayload(
  eventId: string,
  draft: TicketSegmentDraft,
): CreateTicketTypePayload {
  const perks = [...draft.perks]
  const pendingPerk = draft.perkDraft.trim()
  if (pendingPerk && perks.length < MAX_PERKS_PER_SEGMENT && !perks.includes(pendingPerk)) {
    perks.push(pendingPerk)
  }

  const priceMinor = Math.round(
    Number.parseFloat(normalizeNumericInput(draft.price_major) || '0') * 100,
  )
  const maxPerUserStr = normalizeNumericInput(draft.max_per_user)
  const maxPerUser = maxPerUserStr ? Number.parseInt(maxPerUserStr, 10) : null

  return {
    event_id: eventId,
    name: draft.name.trim(),
    price_minor: Number.isFinite(priceMinor) && priceMinor >= 0 ? priceMinor : 0,
    currency: draft.currency.toUpperCase(),
    quota: Number(draft.quota),
    badge_label: draft.badge_label.trim() || null,
    section: draft.section.trim() || null,
    perks,
    sales_starts_at: draft.sales_starts_at ? new Date(draft.sales_starts_at).toISOString() : null,
    sales_ends_at: draft.sales_ends_at ? new Date(draft.sales_ends_at).toISOString() : null,
    max_per_user: maxPerUser,
  }
}
