<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{
  status: string
}>()

const config = computed(() => {
  switch (props.status) {
    case 'published':
    case 'approved':
    case 'issued':
    case 'paid':
      return {
        label: props.status.replace('_', ' '),
        classes: 'border-emerald-200 bg-emerald-50 text-emerald-700',
      }
    case 'checked_in':
      return {
        label: 'checked in',
        classes: 'border-sky-200 bg-sky-50 text-sky-700',
      }
    case 'pending':
    case 'pending_payment':
    case 'draft':
      return {
        label: props.status.replace('_', ' '),
        classes: 'border-amber-200 bg-amber-50 text-amber-800',
      }
    case 'cancelled':
    case 'rejected':
    case 'failed':
    case 'archived':
      return {
        label: props.status.replace('_', ' '),
        classes: 'border-rose-200 bg-rose-50 text-rose-700',
      }
    default:
      return {
        label: props.status,
        classes: 'border-slate-200 bg-slate-100 text-slate-700',
      }
  }
})
</script>

<template>
  <span
    :class="[
      'inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium capitalize',
      config.classes,
    ]"
  >
    {{ config.label }}
  </span>
</template>
