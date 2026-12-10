import { createI18n } from 'vue-i18n'
import ar from '@/i18n/locales/ar'
import en from '@/i18n/locales/en'
import es from '@/i18n/locales/es'
import fr from '@/i18n/locales/fr'
import ja from '@/i18n/locales/ja'
import ru from '@/i18n/locales/ru'
import tr from '@/i18n/locales/tr'
import zh from '@/i18n/locales/zh'

export type KioskLocale = 'tr' | 'en' | 'zh' | 'ja' | 'ar' | 'ru' | 'fr' | 'es'

export interface KioskLanguageOption {
  code: KioskLocale
  shortLabel: string
  nativeName: string
  intlLocale: string
  dir: 'ltr' | 'rtl'
}

export const KIOSK_LANGUAGES: ReadonlyArray<KioskLanguageOption> = [
  { code: 'tr', shortLabel: 'TR', nativeName: 'Türkçe', intlLocale: 'tr-TR', dir: 'ltr' },
  { code: 'en', shortLabel: 'EN', nativeName: 'English', intlLocale: 'en-US', dir: 'ltr' },
  { code: 'zh', shortLabel: '中文', nativeName: '中文', intlLocale: 'zh-CN', dir: 'ltr' },
  { code: 'ja', shortLabel: '日本語', nativeName: '日本語', intlLocale: 'ja-JP', dir: 'ltr' },
  { code: 'ar', shortLabel: 'العربية', nativeName: 'العربية', intlLocale: 'ar-SA', dir: 'rtl' },
  { code: 'ru', shortLabel: 'RU', nativeName: 'Русский', intlLocale: 'ru-RU', dir: 'ltr' },
  { code: 'fr', shortLabel: 'FR', nativeName: 'Français', intlLocale: 'fr-FR', dir: 'ltr' },
  { code: 'es', shortLabel: 'ES', nativeName: 'Español', intlLocale: 'es-ES', dir: 'ltr' },
]

export const KIOSK_LOCALE_STORAGE_KEY = 'xhibia_kiosk_locale'

const SUPPORTED_CODES = new Set<string>(KIOSK_LANGUAGES.map((item) => item.code))

function isKioskLocale(value: string): value is KioskLocale {
  return SUPPORTED_CODES.has(value)
}

function resolveInitialLocale(): KioskLocale {
  if (typeof window !== 'undefined') {
    try {
      const stored = window.localStorage.getItem(KIOSK_LOCALE_STORAGE_KEY)
      if (stored && isKioskLocale(stored)) {
        return stored
      }
    } catch {
      // Ignore storage access failures.
    }

    const prefix = (window.navigator.language?.toLowerCase() ?? '').split('-')[0] ?? ''
    if (isKioskLocale(prefix)) {
      return prefix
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
    tr,
    en,
    zh,
    ja,
    ar,
    ru,
    fr,
    es,
  },
})

export function getKioskLanguageOption(code: string): KioskLanguageOption {
  return KIOSK_LANGUAGES.find((item) => item.code === code) ?? KIOSK_LANGUAGES[1]!
}

export function syncKioskDocumentLocale(locale: KioskLocale): void {
  if (typeof document !== 'undefined') {
    const option = getKioskLanguageOption(locale)
    document.documentElement.lang = option.code
    document.documentElement.dir = option.dir
    document.title = i18n.global.t('app.title')
  }
}

export function setKioskLocale(locale: KioskLocale): void {
  i18n.global.locale.value = locale
  if (typeof window !== 'undefined') {
    try {
      window.localStorage.setItem(KIOSK_LOCALE_STORAGE_KEY, locale)
    } catch {
      // Ignore storage write failures.
    }
  }
  syncKioskDocumentLocale(locale)
}

export function getKioskIntlLocale(): string {
  return getKioskLanguageOption(i18n.global.locale.value).intlLocale
}

syncKioskDocumentLocale(initialLocale)
