<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { KIOSK_LANGUAGES, setKioskLocale, type KioskLocale } from '@/i18n'

const props = withDefaults(
  defineProps<{
    compact?: boolean
  }>(),
  {
    compact: false,
  },
)

const { t, locale } = useI18n()

const activeCode = computed(() => locale.value)

function handleSelect(code: KioskLocale): void {
  setKioskLocale(code)
}
</script>

<template>
  <div
    role="group"
    :aria-label="t('language.ariaLabel')"
    class="inline-flex flex-wrap items-center gap-1 rounded-xl border border-slate-200 bg-slate-100/80 p-1"
  >
    <button
      v-for="lang in KIOSK_LANGUAGES"
      :key="lang.code"
      type="button"
      :lang="lang.code"
      :title="lang.nativeName"
      :aria-pressed="activeCode === lang.code"
      :class="[
        'rounded-lg font-medium transition-colors cursor-pointer select-none',
        props.compact ? 'min-h-8 px-2.5 text-xs' : 'min-h-10 px-3 text-sm',
        activeCode === lang.code
          ? 'bg-slate-900 text-white shadow-xs'
          : 'text-slate-700 hover:bg-white hover:text-slate-900',
      ]"
      @click="handleSelect(lang.code)"
    >
      {{ lang.shortLabel }}
    </button>
  </div>
</template>
