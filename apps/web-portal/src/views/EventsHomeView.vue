<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ArrowRight, Calendar, MapPin, Search } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi } from '@/api/services'
import EventTypeBadge from '@/components/EventTypeBadge.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import type { EventItem } from '@/types/api'
import { formatDateRange } from '@/utils/format'

const events = ref<EventItem[]>([])
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const searchQuery = ref('')

const filteredEvents = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return events.value
  return events.value.filter(
    (e) =>
      e.title.toLowerCase().includes(q) ||
      e.venue.toLowerCase().includes(q) ||
      (e.description ?? '').toLowerCase().includes(q),
  )
})

async function loadEvents(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    events.value = await eventsApi.listPublished(50)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load published events.')
  } finally {
    loading.value = false
  }
}

onMounted(loadEvents)
</script>

<template>
  <main class="mx-auto max-w-6xl px-4 py-8 sm:px-6">
    <div class="flex flex-col gap-4 border-b border-slate-200 pb-6 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-semibold tracking-tight text-slate-900">Upcoming Events</h1>
        <p class="mt-1 text-sm text-slate-500">
          Browse published exhibitions, explore exhibitor catalogs, and book tickets.
        </p>
      </div>

      <div class="relative w-full sm:w-72">
        <label for="event-search" class="sr-only">Search events</label>
        <Search class="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-slate-400" />
        <input
          id="event-search"
          v-model="searchQuery"
          type="search"
          enterkeyhint="search"
          placeholder="Search by title or venue..."
          class="w-full rounded-md border border-slate-300 bg-white py-2 pl-9 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
        />
      </div>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="mt-6 rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div v-else-if="loading" class="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      <div
        v-for="n in 3"
        :key="n"
        class="h-48 animate-pulse rounded-lg border border-slate-200 bg-white p-5"
      >
        <div class="h-4 w-20 rounded bg-slate-200" />
        <div class="mt-4 h-5 w-3/4 rounded bg-slate-200" />
        <div class="mt-3 h-4 w-1/2 rounded bg-slate-100" />
        <div class="mt-2 h-4 w-2/3 rounded bg-slate-100" />
      </div>
    </div>

    <div
      v-else-if="filteredEvents.length === 0"
      class="mt-8 rounded-lg border border-slate-200 bg-white px-6 py-12 text-center"
    >
      <p class="text-sm font-medium text-slate-900">No published events found</p>
      <p class="mt-1 text-sm text-slate-500">
        {{
          searchQuery
            ? 'Try adjusting your search query.'
            : 'Published events will appear here once created by an organizer.'
        }}
      </p>
    </div>

    <div v-else class="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
      <RouterLink
        v-for="event in filteredEvents"
        :key="event.id"
        :to="`/events/${event.slug}`"
        class="group flex flex-col justify-between rounded-lg border border-slate-200 bg-white p-5 transition-colors hover:border-slate-400"
      >
        <div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-1.5">
              <StatusBadge :status="event.status" />
              <EventTypeBadge :type="event.event_type" />
            </div>
            <span class="truncate text-xs font-mono text-slate-400">/{{ event.slug }}</span>
          </div>

          <h2 class="mt-3 text-base font-semibold text-slate-900 group-hover:underline">
            {{ event.title }}
          </h2>

          <p v-if="event.description" class="mt-1.5 line-clamp-2 text-sm text-slate-600">
            {{ event.description }}
          </p>
        </div>

        <div class="mt-5 space-y-2 border-t border-slate-100 pt-4 text-xs text-slate-600">
          <div class="flex items-center gap-2">
            <Calendar class="h-3.5 w-3.5 shrink-0 text-slate-400" />
            <span>{{ formatDateRange(event.starts_at, event.ends_at) }}</span>
          </div>
          <div class="flex items-center justify-between gap-2">
            <div class="flex items-center gap-2 truncate">
              <MapPin class="h-3.5 w-3.5 shrink-0 text-slate-400" />
              <span class="truncate">{{ event.venue }}</span>
            </div>
            <span class="inline-flex shrink-0 items-center gap-1 font-medium text-slate-900">
              View
              <ArrowRight class="h-3.5 w-3.5" />
            </span>
          </div>
        </div>
      </RouterLink>
    </div>
  </main>
</template>
