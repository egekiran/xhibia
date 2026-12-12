<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'

const props = defineProps<{
  status: string
}>()

const { t, te } = useI18n()

const config = computed(() => {
  const key = `status.${props.status}`
  const label = te(key) ? t(key) : props.status.replace(/_/g, ' ')

  switch (props.status) {
    case 'published':
    case 'approved':
    case 'issued':
    case 'paid':
    case 'notified':
    case 'succeeded':
      return {
        label,
        classes: 'border-emerald-200 bg-emerald-50 text-emerald-700',
      }
    case 'checked_in':
      return {
        label,
        classes: 'border-sky-200 bg-sky-50 text-sky-700',
      }
    case 'pending':
    case 'pending_payment':
    case 'draft':
    case 'waiting':
      return {
        label,
        classes: 'border-amber-200 bg-amber-50 text-amber-800',
      }
    case 'cancelled':
    case 'rejected':
    case 'failed':
    case 'archived':
      return {
        label,
        classes: 'border-rose-200 bg-rose-50 text-rose-700',
      }
    default:
      return {
        label,
        classes: 'border-slate-200 bg-slate-100 text-slate-700',
      }
  }
})
</script>

<template>
  <span
    :class="[
      'inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium',
      config.classes,
    ]"
  >
    {{ config.label }}
  </span>
</template>
