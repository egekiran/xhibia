<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { setWebLocale, type WebLocale } from '@/i18n'

const { t, locale } = useI18n()

const currentLocale = computed<WebLocale>(() => (locale.value === 'tr' ? 'tr' : 'en'))

function selectLocale(next: WebLocale): void {
  if (currentLocale.value !== next) {
    setWebLocale(next)
  }
}
</script>

<template>
  <div
    role="group"
    :aria-label="t('language.label')"
    class="inline-flex items-center rounded-md border border-slate-200 bg-slate-50 p-0.5 text-xs font-medium"
  >
    <button
      type="button"
      :aria-pressed="currentLocale === 'tr'"
      :aria-label="t('language.switchToTr')"
      :class="[
        'rounded px-2 py-1 transition-colors cursor-pointer',
        currentLocale === 'tr'
          ? 'bg-slate-900 text-white'
          : 'text-slate-600 hover:text-slate-900',
      ]"
      @click="selectLocale('tr')"
    >
      TR
    </button>
    <button
      type="button"
      :aria-pressed="currentLocale === 'en'"
      :aria-label="t('language.switchToEn')"
      :class="[
        'rounded px-2 py-1 transition-colors cursor-pointer',
        currentLocale === 'en'
          ? 'bg-slate-900 text-white'
          : 'text-slate-600 hover:text-slate-900',
      ]"
      @click="selectLocale('en')"
    >
      EN
    </button>
  </div>
</template>
