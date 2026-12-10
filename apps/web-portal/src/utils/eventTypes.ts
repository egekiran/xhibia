import { i18n } from '@/i18n'
import type { EventSettings, EventType } from '@/types/api'

export const EVENT_TYPE_VALUES: ReadonlyArray<EventType> = [
  'exhibition',
  'conference',
  'concert',
  'gallery',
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

export const EVENT_CAPABILITY_FLAG_KEYS: ReadonlyArray<keyof EventSettings> = [
  'has_exhibitors',
  'requires_badge_printing',
  'allow_walk_in_sales',
  'collect_company_info',
]

export function getPresetSettings(eventType: EventType): EventSettings {
  return { ...EVENT_TYPE_DEFAULT_SETTINGS[eventType] }
}

export function formatEventTypeLabel(eventType: EventType): string {
  return i18n.global.t(`eventTypes.${eventType}`)
}
