import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import tr from '@/i18n/locales/tr'

export type WebLocale = 'tr' | 'en'

export const LOCALE_STORAGE_KEY = 'xhibia_locale'

function resolveInitialLocale(): WebLocale {
  if (typeof window !== 'undefined') {
    try {
      const stored = window.localStorage.getItem(LOCALE_STORAGE_KEY)
      if (stored === 'tr' || stored === 'en') {
        return stored
      }
    } catch {
      // Ignore storage access failures in restricted environments.
    }

    const browserLang = window.navigator.language?.toLowerCase() ?? ''
    if (browserLang.startsWith('tr')) {
      return 'tr'
    }
  }
  return 'en'
}

const initialLocale = resolveInitialLocale()

export const i18n = createI18n({
  legacy: false,
  locale: initialLocale,
  fallbackLocale: 'en',
  messages: {
    en,
    tr,
  },
})

export function syncDocumentLocale(locale: WebLocale): void {
  if (typeof document !== 'undefined') {
    document.documentElement.lang = locale
    document.title = i18n.global.t('app.pageTitle')
  }
}

export function setWebLocale(locale: WebLocale): void {
  i18n.global.locale.value = locale
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(LOCALE_STORAGE_KEY, locale)
    } catch {
      // Ignore storage write failures.
    }
  }
  syncDocumentLocale(locale)
}

export function getIntlLocale(): string {
  return i18n.global.locale.value === 'tr' ? 'tr-TR' : 'en-US'
}

syncDocumentLocale(initialLocale)
