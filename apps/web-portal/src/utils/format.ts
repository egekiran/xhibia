import { getIntlLocale, i18n } from '@/i18n'

export function formatDateRange(startsAt: string, endsAt: string): string {
  const start = new Date(startsAt)
  const end = new Date(endsAt)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    return `${startsAt} – ${endsAt}`
  }

  const intlLocale = getIntlLocale()
  const sameYear = start.getFullYear() === end.getFullYear()
  const sameDay =
    sameYear && start.getMonth() === end.getMonth() && start.getDate() === end.getDate()

  const dateFmt = new Intl.DateTimeFormat(intlLocale, {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  })

  if (sameDay) {
    return dateFmt.format(start)
  }

  const startFmt = new Intl.DateTimeFormat(intlLocale, {
    month: 'short',
    day: 'numeric',
    ...(sameYear ? {} : { year: 'numeric' }),
  })

  return `${startFmt.format(start)} – ${dateFmt.format(end)}`
}

export function formatDateTime(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) {
    return iso
  }
  return new Intl.DateTimeFormat(getIntlLocale(), {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  }).format(d)
}

export function formatCurrency(amountMinor: number, currency: string): string {
  const major = amountMinor / 100
  try {
    return new Intl.NumberFormat(getIntlLocale(), {
      style: 'currency',
      currency: currency.toUpperCase(),
      minimumFractionDigits: 2,
    }).format(major)
  } catch {
    return `${major.toFixed(2)} ${currency.toUpperCase()}`
  }
}

export function formatMoney(amountMinor: number, currency: string): string {
  if (amountMinor === 0) {
    return i18n.global.t('common.free')
  }
  return formatCurrency(amountMinor, currency)
}

export function formatAttributeValue(value: unknown): string {
  if (Array.isArray(value)) {
    return value.map((item) => formatAttributeValue(item)).join(', ')
  }
  if (typeof value === 'boolean') {
    return value ? i18n.global.t('common.yes') : i18n.global.t('common.no')
  }
  if (value === null || value === undefined) {
    return '—'
  }
  if (typeof value === 'object') {
    return JSON.stringify(value)
  }
  return String(value)
}
