import type { EventSettings, EventType } from '@/types/api'

export const EVENT_TYPE_OPTIONS: ReadonlyArray<{ value: EventType; label: string }> = [
  { value: 'exhibition', label: 'Exhibition' },
  { value: 'conference', label: 'Conference' },
  { value: 'concert', label: 'Concert' },
  { value: 'gallery', label: 'Gallery' },
]

export const EVENT_TYPE_DEFAULT_SETTINGS: Readonly<Record<EventType, EventSettings>> = {
  exhibition: {
    has_exhibitors: true,
    requires_badge_printing: true,
    allow_walk_in_sales: true,
    collect_company_info: true,
  },
  conference: {
    has_exhibitors: true,
    requires_badge_printing: true,
    allow_walk_in_sales: true,
    collect_company_info: true,
  },
  concert: {
    has_exhibitors: false,
    requires_badge_printing: false,
    allow_walk_in_sales: false,
    collect_company_info: false,
  },
  gallery: {
    has_exhibitors: false,
    requires_badge_printing: false,
    allow_walk_in_sales: true,
    collect_company_info: false,
  },
}

export const EVENT_CAPABILITY_FLAGS: ReadonlyArray<{
  key: keyof EventSettings
  label: string
  hint: string
}> = [
  {
    key: 'has_exhibitors',
    label: 'Exhibitors & product catalog',
    hint: 'Enable exhibitor directory and catalog tabs on the event page.',
  },
  {
    key: 'requires_badge_printing',
    label: 'Kiosk badge printing (A6 PDF)',
    hint: 'Print visitor badges on check-in instead of fast QR-only entry.',
  },
  {
    key: 'allow_walk_in_sales',
    label: 'Allow walk-in sales',
    hint: 'Permit on-site ticket purchases at the venue desk.',
  },
  {
    key: 'collect_company_info',
    label: 'Collect company info',
    hint: 'Capture organization and job title fields during registration.',
  },
]

export function getPresetSettings(eventType: EventType): EventSettings {
  return { ...EVENT_TYPE_DEFAULT_SETTINGS[eventType] }
}

export function formatEventTypeLabel(eventType: EventType): string {
  return EVENT_TYPE_OPTIONS.find((option) => option.value === eventType)?.label ?? eventType
}
