<script setup lang="ts">
import { computed } from 'vue'
import type { EventType } from '@/types/api'
import { formatEventTypeLabel } from '@/utils/eventTypes'

const props = defineProps<{
  type: EventType
}>()

const badgeClasses = computed(() => {
  switch (props.type) {
    case 'exhibition':
      return 'border-slate-200 bg-slate-100 text-slate-700'
    case 'conference':
      return 'border-indigo-200 bg-indigo-50 text-indigo-700'
    case 'concert':
      return 'border-violet-200 bg-violet-50 text-violet-700'
    case 'gallery':
      return 'border-teal-200 bg-teal-50 text-teal-700'
  }
})
</script>

<template>
  <span
    :class="[
      'inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium',
      badgeClasses,
    ]"
  >
    {{ formatEventTypeLabel(type) }}
  </span>
</template>
