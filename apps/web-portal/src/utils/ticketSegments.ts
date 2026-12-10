import type { CreateTicketTypePayload } from '@/api/services'
import { i18n } from '@/i18n'
import type { EventType } from '@/types/api'

export const BADGE_LABEL_PRESET_KEYS = [
  'visitor',
  'vip',
  'exhibitor',
  'staff',
  'press',
  'student',
] as const

export function getBadgeLabelPresets(): string[] {
  return BADGE_LABEL_PRESET_KEYS.map((key) => i18n.global.t(`badgePresets.${key}`))
}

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
  const t = i18n.global.t
  switch (eventType) {
    case 'exhibition':
      return [
        createEmptySegmentDraft({
          name: t('segmentPresets.exhibition.standardName'),
          price_major: '0',
          quota: 500,
          badge_label: t('badgePresets.visitor'),
          section: t('segmentPresets.exhibition.standardSection'),
          perks: [t('segmentPresets.exhibition.standardPerk')],
        }),
        createEmptySegmentDraft({
          name: t('segmentPresets.exhibition.vipName'),
          price_major: '1500',
          quota: 50,
          badge_label: t('badgePresets.vip'),
          section: t('segmentPresets.exhibition.vipSection'),
          max_per_user: '2',
          perks: [t('segmentPresets.exhibition.vipPerk1'), t('segmentPresets.exhibition.vipPerk2')],
        }),
      ]
    case 'conference':
      return [
        createEmptySegmentDraft({
          name: t('segmentPresets.conference.standardName'),
          price_major: '750',
          quota: 300,
          badge_label: t('badgePresets.visitor'),
          section: t('segmentPresets.conference.standardSection'),
          perks: [t('segmentPresets.conference.standardPerk')],
        }),
        createEmptySegmentDraft({
          name: t('segmentPresets.conference.vipName'),
          price_major: '2000',
          quota: 50,
          badge_label: t('badgePresets.vip'),
          section: t('segmentPresets.conference.vipSection'),
          max_per_user: '2',
          perks: [t('segmentPresets.conference.vipPerk1'), t('segmentPresets.conference.vipPerk2')],
        }),
      ]
    case 'concert':
      return [
        createEmptySegmentDraft({
          name: t('segmentPresets.concert.standardName'),
          price_major: '500',
          quota: 500,
          badge_label: t('badgePresets.visitor'),
          section: t('segmentPresets.concert.standardSection'),
          max_per_user: '4',
        }),
        createEmptySegmentDraft({
          name: t('segmentPresets.concert.vipName'),
          price_major: '1500',
          quota: 100,
          badge_label: t('badgePresets.vip'),
          section: t('segmentPresets.concert.vipSection'),
          max_per_user: '2',
          perks: [t('segmentPresets.concert.vipPerk1'), t('segmentPresets.concert.vipPerk2')],
        }),
      ]
    case 'gallery':
      return [
        createEmptySegmentDraft({
          name: t('segmentPresets.gallery.standardName'),
          price_major: '200',
          quota: 200,
          badge_label: t('badgePresets.visitor'),
          section: t('segmentPresets.gallery.standardSection'),
        }),
        createEmptySegmentDraft({
          name: t('segmentPresets.gallery.studentName'),
          price_major: '0',
          quota: 100,
          badge_label: t('badgePresets.student'),
          section: t('segmentPresets.gallery.studentSection'),
          max_per_user: '1',
          perks: [t('segmentPresets.gallery.studentPerk')],
        }),
      ]
  }
}

export function validateSegmentDrafts(drafts: TicketSegmentDraft[]): string | null {
  const t = i18n.global.t
  for (let i = 0; i < drafts.length; i++) {
    const draft = drafts[i]
    if (!draft || draft.status === 'created') continue

    const label = draft.name.trim() || t('segments.segmentNumber', { number: i + 1 })

    if (!draft.name.trim()) {
      return t('segments.validation.nameRequired', { number: i + 1 })
    }

    const priceStr = normalizeNumericInput(draft.price_major) || '0'
    const parsedPrice = Number.parseFloat(priceStr)
    if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
      return t('segments.validation.priceInvalid', { label })
    }

    if (!Number.isInteger(Number(draft.quota)) || Number(draft.quota) < 1) {
      return t('segments.validation.quotaInvalid', { label })
    }

    const maxPerUserStr = normalizeNumericInput(draft.max_per_user)
    if (maxPerUserStr) {
      const parsedMax = Number.parseInt(maxPerUserStr, 10)
      if (!Number.isFinite(parsedMax) || parsedMax < 1 || String(parsedMax) !== maxPerUserStr) {
        return t('segments.validation.maxPerUserInvalid', { label })
      }
    }

    if (draft.sales_starts_at && draft.sales_ends_at) {
      const startMs = new Date(draft.sales_starts_at).getTime()
      const endMs = new Date(draft.sales_ends_at).getTime()
      if (!Number.isNaN(startMs) && !Number.isNaN(endMs) && endMs <= startMs) {
        return t('segments.validation.salesWindowInvalid', { label })
      }
    }

    const pendingPerkCount = draft.perkDraft.trim() ? 1 : 0
    if (draft.perks.length + pendingPerkCount > MAX_PERKS_PER_SEGMENT) {
      return t('segments.validation.maxPerksExceeded', { label, max: MAX_PERKS_PER_SEGMENT })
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
