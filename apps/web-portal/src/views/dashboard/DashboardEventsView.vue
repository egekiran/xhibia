<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ArrowLeft, ArrowRight, Check, Copy, KeyRound, Pencil, Plus, Ticket, X } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi, ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import EventTypeBadge from '@/components/EventTypeBadge.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import TicketSegmentDraftList from '@/components/TicketSegmentDraftList.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  EventApiKeyCreated,
  EventItem,
  EventSettings,
  EventStatus,
  EventType,
  TicketType,
} from '@/types/api'
import {
  EVENT_CAPABILITY_FLAGS,
  EVENT_TYPE_OPTIONS,
  getPresetSettings,
} from '@/utils/eventTypes'
import { formatDateRange, formatDateTime, formatMoney } from '@/utils/format'
import {
  BADGE_LABEL_PRESETS,
  MAX_PERKS_PER_SEGMENT,
  normalizeNumericInput,
  toCreateTicketTypePayload,
  validateSegmentDrafts,
  type TicketSegmentDraft,
} from '@/utils/ticketSegments'

const auth = useAuthStore()

const events = ref<EventItem[]>([])
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const feedbackMessage = ref<string | null>(null)

const selectedEventForTiers = ref<EventItem | null>(null)
const selectedEventTicketTypes = ref<TicketType[]>([])
const loadingTiers = ref(false)

// Create / Edit Event Modal
type CreateEventStep = 'details' | 'segments'
const showEventModal = ref(false)
const editingEvent = ref<EventItem | null>(null)
const savingEvent = ref(false)
const createStep = ref<CreateEventStep>('details')
const eventModalError = ref<string | null>(null)
const segmentDrafts = ref<TicketSegmentDraft[]>([])
const createdEventInModal = ref<EventItem | null>(null)
const capacitySyncedInModal = ref(false)

const pendingSegmentCount = computed(
  () => segmentDrafts.value.filter((draft) => draft.status !== 'created').length,
)
const failedSegmentCount = computed(
  () => segmentDrafts.value.filter((draft) => draft.status === 'failed').length,
)

const eventForm = reactive<{
  organizer_id: string
  title: string
  slug: string
  venue: string
  description: string
  starts_at: string
  ends_at: string
  status: EventStatus
  event_type: EventType
  settings: EventSettings
  max_capacity: string | number
}>({
  organizer_id: auth.user?.id ?? '',
  title: '',
  slug: '',
  venue: '',
  description: '',
  starts_at: toLocalDateTimeInput(new Date(Date.now() + 7 * 86400000)),
  ends_at: toLocalDateTimeInput(new Date(Date.now() + 10 * 86400000)),
  status: 'published',
  event_type: 'exhibition',
  settings: getPresetSettings('exhibition'),
  max_capacity: '',
})

function toLocalDateTimeInput(dateInput: Date | string): string {
  const date = typeof dateInput === 'string' ? new Date(dateInput) : dateInput
  if (Number.isNaN(date.getTime())) {
    return new Date().toISOString().slice(0, 16)
  }
  const pad = (value: number): string => String(value).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

function handleEventTypeChange(): void {
  Object.assign(eventForm.settings, getPresetSettings(eventForm.event_type))
}

function openCreateEventModal(): void {
  editingEvent.value = null
  createStep.value = 'details'
  eventModalError.value = null
  createdEventInModal.value = null
  capacitySyncedInModal.value = false
  segmentDrafts.value = []
  eventForm.organizer_id = auth.user?.id ?? ''
  eventForm.title = ''
  eventForm.slug = ''
  eventForm.venue = ''
  eventForm.description = ''
  eventForm.starts_at = toLocalDateTimeInput(new Date(Date.now() + 7 * 86400000))
  eventForm.ends_at = toLocalDateTimeInput(new Date(Date.now() + 10 * 86400000))
  eventForm.status = 'published'
  eventForm.event_type = 'exhibition'
  Object.assign(eventForm.settings, getPresetSettings('exhibition'))
  eventForm.max_capacity = ''
  showEventModal.value = true
}

function openEditEventModal(event: EventItem): void {
  editingEvent.value = event
  createStep.value = 'details'
  eventModalError.value = null
  createdEventInModal.value = null
  capacitySyncedInModal.value = false
  segmentDrafts.value = []
  eventForm.organizer_id = event.organizer_id
  eventForm.title = event.title
  eventForm.slug = event.slug
  eventForm.venue = event.venue
  eventForm.description = event.description ?? ''
  eventForm.starts_at = toLocalDateTimeInput(event.starts_at)
  eventForm.ends_at = toLocalDateTimeInput(event.ends_at)
  eventForm.status = event.status
  eventForm.event_type = event.event_type
  Object.assign(eventForm.settings, event.settings)
  eventForm.max_capacity = event.max_capacity !== null ? String(event.max_capacity) : ''
  showEventModal.value = true
}

function closeEventModal(): void {
  showEventModal.value = false
  editingEvent.value = null
  createdEventInModal.value = null
  capacitySyncedInModal.value = false
  eventModalError.value = null
}

function validateEventDetails(): string | null {
  if (!eventForm.title.trim()) return 'Event title is required.'
  if (!eventForm.venue.trim()) return 'Venue is required.'
  if (!eventForm.starts_at || !eventForm.ends_at) return 'Start and end dates are required.'
  const startMs = new Date(eventForm.starts_at).getTime()
  const endMs = new Date(eventForm.ends_at).getTime()
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs <= startMs) {
    return 'End date must be after start date.'
  }
  if (!editingEvent.value && !eventForm.organizer_id.trim()) {
    return 'Organizer User UUID is required.'
  }
  if (
    normalizeNumericInput(eventForm.max_capacity) &&
    parseOptionalPositiveInt(eventForm.max_capacity) === null
  ) {
    return 'Total venue capacity must be a positive whole number.'
  }
  return null
}

function goToSegmentsStep(): void {
  eventModalError.value = null
  if (!createdEventInModal.value) {
    const detailsError = validateEventDetails()
    if (detailsError) {
      eventModalError.value = detailsError
      return
    }
  }
  createStep.value = 'segments'
}

function parseOptionalPositiveInt(raw: string | number | null | undefined): number | null {
  const trimmed = normalizeNumericInput(raw)
  if (!trimmed) return null
  const parsed = Number.parseInt(trimmed, 10)
  return Number.isFinite(parsed) && parsed >= 1 && String(parsed) === trimmed ? parsed : null
}

// Create Ticket Type Modal
const MAX_PERKS = MAX_PERKS_PER_SEGMENT
const ticketTypeModalEvent = ref<EventItem | null>(null)
const savingTicketType = ref(false)
const perkDraft = ref('')
const ticketTypeForm = reactive<{
  name: string
  price_major: string | number
  currency: string
  quota: number
  badge_label: string
  section: string
  perks: string[]
  sales_starts_at: string
  sales_ends_at: string
  max_per_user: string | number
}>({
  name: '',
  price_major: '0',
  currency: 'TRY',
  quota: 100,
  badge_label: '',
  section: '',
  perks: [],
  sales_starts_at: '',
  sales_ends_at: '',
  max_per_user: '',
})

// Generate API Key Modal
const apiKeyModalEvent = ref<EventItem | null>(null)
const apiKeyName = ref('')
const generatingKey = ref(false)
const createdApiKey = ref<EventApiKeyCreated | null>(null)
const copiedKey = ref(false)

async function loadEvents(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    events.value = await eventsApi.listPublished(50)
    const first = events.value[0]
    if (first && !selectedEventForTiers.value) {
      await selectEventTiers(first)
    }
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load events.')
  } finally {
    loading.value = false
  }
}

async function selectEventTiers(event: EventItem): Promise<void> {
  selectedEventForTiers.value = event
  loadingTiers.value = true
  try {
    selectedEventTicketTypes.value = await ticketingApi.listTicketTypes(event.id)
  } catch {
    selectedEventTicketTypes.value = []
  } finally {
    loadingTiers.value = false
  }
}

async function handleSaveEvent(): Promise<void> {
  eventModalError.value = null
  errorMessage.value = null
  feedbackMessage.value = null

  if (!createdEventInModal.value) {
    const detailsError = validateEventDetails()
    if (detailsError) {
      createStep.value = 'details'
      eventModalError.value = detailsError
      return
    }
  }

  if (!editingEvent.value) {
    const segmentError = validateSegmentDrafts(segmentDrafts.value)
    if (segmentError) {
      createStep.value = 'segments'
      eventModalError.value = segmentError
      return
    }
  }

  savingEvent.value = true
  try {
    const maxCapacity = parseOptionalPositiveInt(eventForm.max_capacity)

    if (editingEvent.value) {
      const updated = await eventsApi.updateEvent(editingEvent.value.id, {
        title: eventForm.title.trim(),
        venue: eventForm.venue.trim(),
        description: eventForm.description.trim() || null,
        starts_at: new Date(eventForm.starts_at).toISOString(),
        ends_at: new Date(eventForm.ends_at).toISOString(),
        status: eventForm.status,
        event_type: eventForm.event_type,
        settings: { ...eventForm.settings },
        max_capacity: maxCapacity,
      })
      await ticketingApi.setEventCapacity(updated.id, maxCapacity)
      events.value = events.value.map((item) => (item.id === updated.id ? updated : item))
      if (selectedEventForTiers.value?.id === updated.id) {
        selectedEventForTiers.value = updated
      }
      closeEventModal()
      feedbackMessage.value = `Event "${updated.title}" updated.`
      return
    }

    // Step 1: Create event once; never duplicate on partial-segment retry.
    let targetEvent = createdEventInModal.value
    if (!targetEvent) {
      targetEvent = await eventsApi.createEvent({
        organizer_id: eventForm.organizer_id.trim(),
        title: eventForm.title.trim(),
        slug: eventForm.slug.trim() || undefined,
        venue: eventForm.venue.trim(),
        description: eventForm.description.trim() || undefined,
        starts_at: new Date(eventForm.starts_at).toISOString(),
        ends_at: new Date(eventForm.ends_at).toISOString(),
        status: eventForm.status,
        event_type: eventForm.event_type,
        settings: { ...eventForm.settings },
        max_capacity: maxCapacity,
      })
      createdEventInModal.value = targetEvent
      events.value = [targetEvent, ...events.value]
    }

    // Step 2: Sync optional overall venue capacity to ticketing-service once.
    if (maxCapacity !== null && !capacitySyncedInModal.value) {
      await ticketingApi.setEventCapacity(targetEvent.id, maxCapacity)
      capacitySyncedInModal.value = true
    }

    // Step 3: Create each remaining ticket segment cleanly.
    let failedCount = 0
    for (const draft of segmentDrafts.value) {
      if (draft.status === 'created') continue
      try {
        await ticketingApi.createTicketType(toCreateTicketTypePayload(targetEvent.id, draft))
        draft.status = 'created'
        draft.error = null
      } catch (segErr) {
        failedCount++
        draft.status = 'failed'
        draft.error = extractApiErrorMessage(segErr, 'Failed to create this ticket segment.')
      }
    }

    await selectEventTiers(targetEvent)

    if (failedCount > 0) {
      createStep.value = 'segments'
      eventModalError.value = `Event "${targetEvent.title}" was created, but ${failedCount} ticket segment(s) failed. Fix the highlighted segment(s) and retry, or close to finish later.`
      return
    }

    const totalCreatedTiers = segmentDrafts.value.filter((d) => d.status === 'created').length
    const title = targetEvent.title
    closeEventModal()
    feedbackMessage.value =
      totalCreatedTiers > 0
        ? `Event "${title}" created with ${totalCreatedTiers} ticket segment${totalCreatedTiers === 1 ? '' : 's'}.`
        : `Event "${title}" created.`
  } catch (err) {
    eventModalError.value = extractApiErrorMessage(
      err,
      editingEvent.value ? 'Failed to update event.' : 'Failed to create event.',
    )
  } finally {
    savingEvent.value = false
  }
}

async function handleUpdateStatus(event: EventItem, nextStatus: EventStatus): Promise<void> {
  errorMessage.value = null
  feedbackMessage.value = null
  try {
    const updated = await eventsApi.updateEvent(event.id, { status: nextStatus })
    events.value = events.value.map((item) => (item.id === updated.id ? updated : item))
    feedbackMessage.value = `Updated "${updated.title}" status to ${updated.status}.`
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to update event status.')
  }
}

function openTicketTypeModal(event: EventItem): void {
  ticketTypeModalEvent.value = event
  ticketTypeForm.name = ''
  ticketTypeForm.price_major = '0'
  ticketTypeForm.currency = 'TRY'
  ticketTypeForm.quota = 100
  ticketTypeForm.badge_label = ''
  ticketTypeForm.section = ''
  ticketTypeForm.perks = []
  ticketTypeForm.sales_starts_at = ''
  ticketTypeForm.sales_ends_at = ''
  ticketTypeForm.max_per_user = ''
  perkDraft.value = ''
}

function addPerkTag(): void {
  const value = perkDraft.value.trim()
  if (!value || ticketTypeForm.perks.length >= MAX_PERKS) return
  if (!ticketTypeForm.perks.includes(value)) {
    ticketTypeForm.perks.push(value)
  }
  perkDraft.value = ''
}

function removePerkTag(index: number): void {
  ticketTypeForm.perks.splice(index, 1)
}

async function handleCreateTicketType(): Promise<void> {
  if (!ticketTypeModalEvent.value) return
  if (perkDraft.value.trim() && ticketTypeForm.perks.length < MAX_PERKS) {
    addPerkTag()
  }
  savingTicketType.value = true
  errorMessage.value = null
  feedbackMessage.value = null
  try {
    const maxPerUser = parseOptionalPositiveInt(ticketTypeForm.max_per_user)
    if (normalizeNumericInput(ticketTypeForm.max_per_user) && maxPerUser === null) {
      errorMessage.value = 'Max per user must be a positive whole number.'
      return
    }
    const salesStartsAt = ticketTypeForm.sales_starts_at
      ? new Date(ticketTypeForm.sales_starts_at).toISOString()
      : null
    const salesEndsAt = ticketTypeForm.sales_ends_at
      ? new Date(ticketTypeForm.sales_ends_at).toISOString()
      : null

    const priceMinor = Math.round(
      Number.parseFloat(normalizeNumericInput(ticketTypeForm.price_major) || '0') * 100,
    )
    const created = await ticketingApi.createTicketType({
      event_id: ticketTypeModalEvent.value.id,
      name: ticketTypeForm.name.trim(),
      price_minor: Number.isFinite(priceMinor) && priceMinor >= 0 ? priceMinor : 0,
      currency: ticketTypeForm.currency.toUpperCase(),
      quota: Number(ticketTypeForm.quota),
      badge_label: ticketTypeForm.badge_label.trim() || null,
      section: ticketTypeForm.section.trim() || null,
      perks: [...ticketTypeForm.perks],
      sales_starts_at: salesStartsAt,
      sales_ends_at: salesEndsAt,
      max_per_user: maxPerUser,
    })
    const target = ticketTypeModalEvent.value
    ticketTypeModalEvent.value = null
    feedbackMessage.value = `Ticket type "${created.name}" created for "${target.title}".`
    await selectEventTiers(target)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to create ticket type.')
  } finally {
    savingTicketType.value = false
  }
}

function openApiKeyModal(event: EventItem): void {
  apiKeyModalEvent.value = event
  apiKeyName.value = ''
  createdApiKey.value = null
  copiedKey.value = false
}

async function handleGenerateApiKey(): Promise<void> {
  if (!apiKeyModalEvent.value) return
  generatingKey.value = true
  errorMessage.value = null
  try {
    createdApiKey.value = await eventsApi.createApiKey(
      apiKeyModalEvent.value.id,
      apiKeyName.value.trim(),
    )
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to generate API key.')
  } finally {
    generatingKey.value = false
  }
}

async function copyApiKey(): Promise<void> {
  if (!createdApiKey.value) return
  await navigator.clipboard.writeText(createdApiKey.value.api_key)
  copiedKey.value = true
}

onMounted(loadEvents)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-xl font-semibold text-slate-900">Events, Tickets & API Keys</h1>
        <p class="mt-0.5 text-sm text-slate-500">
          Manage event lifecycle, configure ticket inventory tiers, and issue headless API keys.
        </p>
      </div>

      <button
        v-if="auth.hasRole('super_admin')"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-slate-800"
        @click="openCreateEventModal"
      >
        <Plus class="h-4 w-4" />
        <span>New Event</span>
      </button>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="rounded-md border border-rose-200 bg-rose-50 px-4 py-2.5 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div
      v-if="feedbackMessage"
      role="status"
      class="rounded-md border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-sm text-emerald-700"
    >
      {{ feedbackMessage }}
    </div>

    <!-- Events Table -->
    <div class="rounded-lg border border-slate-200 bg-white">
      <div
        tabindex="0"
        role="region"
        aria-label="Events table"
        class="data-table-wrapper"
      >
        <table class="w-full border-collapse text-left text-sm">
          <thead class="border-b border-slate-200 bg-slate-50 text-xs font-semibold uppercase tracking-wide text-slate-500">
            <tr>
              <th scope="col" class="px-4 py-3">Event</th>
              <th scope="col" class="px-4 py-3">Dates</th>
              <th scope="col" class="px-4 py-3">Status</th>
              <th scope="col" class="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-if="loading">
              <td colspan="4" class="px-4 py-8 text-center text-slate-400">Loading events...</td>
            </tr>
            <tr v-else-if="events.length === 0">
              <td colspan="4" class="px-4 py-8 text-center text-slate-500">
                No events available yet.
              </td>
            </tr>
            <tr
              v-for="event in events"
              :key="event.id"
              :class="[
                'hover:bg-slate-50',
                selectedEventForTiers?.id === event.id ? 'bg-slate-50/80' : '',
              ]"
            >
              <td class="px-4 py-3">
                <div class="flex flex-wrap items-center gap-2">
                  <button
                    type="button"
                    class="text-left font-medium text-slate-900 hover:underline"
                    @click="selectEventTiers(event)"
                  >
                    {{ event.title }}
                  </button>
                  <EventTypeBadge :type="event.event_type" />
                </div>
                <p class="text-xs text-slate-500">{{ event.venue }} · /{{ event.slug }}</p>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-xs text-slate-600">
                {{ formatDateRange(event.starts_at, event.ends_at) }}
              </td>
              <td class="whitespace-nowrap px-4 py-3">
                <StatusBadge :status="event.status" />
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="inline-flex items-center gap-1.5">
                  <button
                    v-if="event.status !== 'published'"
                    type="button"
                    class="rounded border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-xs font-medium text-emerald-700 hover:bg-emerald-100"
                    @click="handleUpdateStatus(event, 'published')"
                  >
                    Publish
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                    @click="openEditEventModal(event)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                    <span>Edit</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                    @click="openTicketTypeModal(event)"
                  >
                    <Ticket class="h-3.5 w-3.5" />
                    <span>+ Tier</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                    @click="openApiKeyModal(event)"
                  >
                    <KeyRound class="h-3.5 w-3.5" />
                    <span>API Key</span>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Ticket Tiers for Selected Event -->
    <div v-if="selectedEventForTiers" class="rounded-lg border border-slate-200 bg-white p-5">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="text-sm font-semibold text-slate-900">
            Ticket Tiers — {{ selectedEventForTiers.title }}
          </h2>
          <p class="text-xs text-slate-500">
            Live inventory from ticketing-service.
            <template v-if="selectedEventForTiers.max_capacity !== null">
              · Total Venue Capacity: <strong>{{ selectedEventForTiers.max_capacity }}</strong>
            </template>
          </p>
        </div>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50"
          @click="openTicketTypeModal(selectedEventForTiers)"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>Add Tier</span>
        </button>
      </div>

      <p v-if="loadingTiers" class="mt-4 text-xs text-slate-400">Loading ticket tiers...</p>
      <p v-else-if="selectedEventTicketTypes.length === 0" class="mt-4 text-xs text-slate-500">
        No ticket tiers configured for this event yet.
      </p>
      <div v-else class="mt-4 grid gap-3 sm:grid-cols-2">
        <div
          v-for="tt in selectedEventTicketTypes"
          :key="tt.id"
          class="flex items-start justify-between gap-3 rounded-md border border-slate-200 p-3 text-sm"
        >
          <div class="space-y-1">
            <div class="flex flex-wrap items-center gap-1.5">
              <p class="font-medium text-slate-900">{{ tt.name }}</p>
              <span
                class="rounded bg-slate-900 px-1.5 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-white"
              >
                {{ tt.badge_label || tt.name }}
              </span>
              <span
                v-if="tt.section"
                class="rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 text-[11px] font-medium text-slate-700"
              >
                {{ tt.section }}
              </span>
            </div>
            <p class="text-xs text-slate-500">
              Sold {{ tt.sold_count }} / {{ tt.quota }} ({{ tt.remaining_quota }} left)
              <template v-if="tt.max_per_user"> · Max {{ tt.max_per_user }}/user</template>
            </p>
            <p
              v-if="tt.sales_starts_at || tt.sales_ends_at"
              class="text-[11px] text-slate-500"
            >
              <template v-if="tt.sales_starts_at">
                Opens {{ formatDateTime(tt.sales_starts_at) }}
              </template>
              <template v-if="tt.sales_starts_at && tt.sales_ends_at"> · </template>
              <template v-if="tt.sales_ends_at">
                Closes {{ formatDateTime(tt.sales_ends_at) }}
              </template>
            </p>
            <div v-if="tt.perks && tt.perks.length > 0" class="flex flex-wrap gap-1 pt-0.5">
              <span
                v-for="perk in tt.perks"
                :key="perk"
                class="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-600"
              >
                {{ perk }}
              </span>
            </div>
          </div>
          <span class="shrink-0 font-semibold text-slate-900">
            {{ formatMoney(tt.price_minor, tt.currency) }}
          </span>
        </div>
      </div>
    </div>

    <!-- Create / Edit Event Modal -->
    <BaseModal
      :open="showEventModal"
      :title="editingEvent ? `Edit Event — ${editingEvent.title}` : 'Create Event'"
      :max-width-class="editingEvent ? 'max-w-xl' : 'max-w-2xl'"
      @close="closeEventModal"
    >
      <form class="space-y-4" novalidate @submit.prevent="handleSaveEvent">
        <!-- 2-Step Tabs (Create Mode Only) -->
        <div
          v-if="!editingEvent"
          role="tablist"
          aria-label="Create event steps"
          class="flex gap-1 border-b border-slate-200"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="createStep === 'details'"
            :disabled="createdEventInModal !== null"
            class="px-3.5 py-2 text-sm font-medium text-slate-600 hover:text-slate-900 disabled:cursor-not-allowed disabled:opacity-50 aria-selected:text-slate-900"
            @click="createStep = 'details'"
          >
            1. Event Details
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="createStep === 'segments'"
            class="inline-flex items-center gap-1.5 px-3.5 py-2 text-sm font-medium text-slate-600 hover:text-slate-900 aria-selected:text-slate-900"
            @click="goToSegmentsStep"
          >
            <span>2. Ticket Segments (Optional)</span>
            <span
              v-if="segmentDrafts.length > 0"
              class="rounded bg-slate-100 px-1.5 py-0.5 text-xs font-semibold text-slate-700"
            >
              {{ segmentDrafts.length }}
            </span>
          </button>
        </div>

        <div
          v-if="createdEventInModal"
          role="status"
          class="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-800"
        >
          Event <strong>{{ createdEventInModal.title }}</strong> is saved (ID:
          <code class="font-mono">{{ createdEventInModal.id }}</code>). Retrying will only submit remaining ticket segments.
        </div>

        <div
          v-if="eventModalError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-700"
        >
          {{ eventModalError }}
        </div>

        <!-- Step 1: Event Details (or full Edit Event view) -->
        <div v-if="editingEvent || createStep === 'details'" class="space-y-4">
          <div>
            <label for="evt-title" class="block text-sm font-medium text-slate-700">Title</label>
            <input
              id="evt-title"
              v-model="eventForm.title"
              type="text"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label for="evt-type" class="block text-sm font-medium text-slate-700">Event Type</label>
              <select
                id="evt-type"
                v-model="eventForm.event_type"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
                @change="handleEventTypeChange"
              >
                <option v-for="opt in EVENT_TYPE_OPTIONS" :key="opt.value" :value="opt.value">
                  {{ opt.label }}
                </option>
              </select>
            </div>
            <div>
              <label for="evt-status" class="block text-sm font-medium text-slate-700">Status</label>
              <select
                id="evt-status"
                v-model="eventForm.status"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              >
                <option value="published">Published</option>
                <option value="draft">Draft</option>
                <option v-if="editingEvent" value="archived">Archived</option>
              </select>
            </div>
          </div>

          <fieldset class="rounded-md border border-slate-200 bg-slate-50/70 p-3.5">
            <legend class="px-1 text-xs font-semibold uppercase tracking-wide text-slate-600">
              Capability Flags
            </legend>
            <p class="mb-2.5 text-xs text-slate-500">
              Pre-filled from the selected event type; toggle any flag to override for this event.
            </p>
            <div class="grid gap-2.5 sm:grid-cols-2">
              <label
                v-for="flag in EVENT_CAPABILITY_FLAGS"
                :key="flag.key"
                :for="`evt-flag-${flag.key}`"
                class="flex items-start gap-2.5 rounded-md border border-slate-200 bg-white p-2.5 text-xs cursor-pointer hover:border-slate-300"
              >
                <input
                  :id="`evt-flag-${flag.key}`"
                  v-model="eventForm.settings[flag.key]"
                  type="checkbox"
                  class="mt-0.5 h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
                />
                <span>
                  <span class="block font-medium text-slate-900">{{ flag.label }}</span>
                  <span class="block text-[11px] text-slate-500">{{ flag.hint }}</span>
                </span>
              </label>
            </div>
          </fieldset>

          <div class="grid gap-3 sm:grid-cols-2">
            <div v-if="!editingEvent">
              <label for="evt-slug" class="block text-sm font-medium text-slate-700">
                Slug (optional)
              </label>
              <input
                id="evt-slug"
                v-model="eventForm.slug"
                type="text"
                placeholder="auto-generated-if-blank"
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div :class="editingEvent ? 'sm:col-span-2' : ''">
              <label for="evt-venue" class="block text-sm font-medium text-slate-700">Venue</label>
              <input
                id="evt-venue"
                v-model="eventForm.venue"
                type="text"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label for="evt-start" class="block text-sm font-medium text-slate-700">Starts at</label>
              <input
                id="evt-start"
                v-model="eventForm.starts_at"
                type="datetime-local"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label for="evt-end" class="block text-sm font-medium text-slate-700">Ends at</label>
              <input
                id="evt-end"
                v-model="eventForm.ends_at"
                type="datetime-local"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label for="evt-max-cap" class="block text-sm font-medium text-slate-700">
                Total Venue Capacity (optional)
              </label>
              <input
                id="evt-max-cap"
                v-model="eventForm.max_capacity"
                type="number"
                min="1"
                step="1"
                placeholder="Unlimited (leave blank)"
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
              <p class="mt-1 text-[11px] text-slate-500">
                Caps total tickets sold across all tiers combined.
              </p>
            </div>
            <div v-if="!editingEvent">
              <label for="evt-organizer" class="block text-sm font-medium text-slate-700">
                Organizer User UUID
              </label>
              <input
                id="evt-organizer"
                v-model="eventForm.organizer_id"
                type="text"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 font-mono text-xs focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div>
            <label for="evt-desc" class="block text-sm font-medium text-slate-700">Description</label>
            <textarea
              id="evt-desc"
              v-model="eventForm.description"
              rows="2"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <!-- Step 2: Ticket Segments (Create Mode Only) -->
        <div v-else-if="!editingEvent && createStep === 'segments'">
          <TicketSegmentDraftList
            v-model="segmentDrafts"
            :event-type="eventForm.event_type"
            :disabled="savingEvent"
          />
        </div>

        <!-- Modal Footer Actions -->
        <div class="flex flex-wrap items-center justify-between gap-2 border-t border-slate-200 pt-3">
          <div>
            <button
              v-if="!editingEvent && createStep === 'segments' && !createdEventInModal"
              type="button"
              :disabled="savingEvent"
              class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50"
              @click="createStep = 'details'"
            >
              <ArrowLeft class="h-4 w-4" />
              <span>Back to Details</span>
            </button>
          </div>

          <div class="flex flex-wrap items-center justify-end gap-2">
            <button
              type="button"
              class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
              @click="closeEventModal"
            >
              {{ createdEventInModal ? 'Close' : 'Cancel' }}
            </button>

            <button
              v-if="!editingEvent && createStep === 'details'"
              type="button"
              class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-900 hover:bg-slate-50"
              @click="goToSegmentsStep"
            >
              <span>Next: Ticket Segments</span>
              <ArrowRight class="h-4 w-4" />
            </button>

            <button
              type="submit"
              :disabled="savingEvent"
              class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
            >
              {{
                savingEvent
                  ? editingEvent
                    ? 'Saving...'
                    : createdEventInModal
                      ? 'Retrying Segments...'
                      : 'Creating...'
                  : editingEvent
                    ? 'Save Changes'
                    : failedSegmentCount > 0
                      ? `Retry ${failedSegmentCount} Failed Segment${failedSegmentCount === 1 ? '' : 's'}`
                      : pendingSegmentCount > 0
                        ? `Create Event & ${pendingSegmentCount} Segment${pendingSegmentCount === 1 ? '' : 's'}`
                        : 'Create Event'
              }}
            </button>
          </div>
        </div>
      </form>
    </BaseModal>

    <!-- Create Ticket Type Modal -->
    <BaseModal
      :open="ticketTypeModalEvent !== null"
      :title="`Add Ticket Tier — ${ticketTypeModalEvent?.title ?? ''}`"
      max-width-class="max-w-xl"
      @close="ticketTypeModalEvent = null"
    >
      <form class="space-y-4" @submit.prevent="handleCreateTicketType">
        <div>
          <label for="tt-name" class="block text-sm font-medium text-slate-700">Tier name</label>
          <input
            id="tt-name"
            v-model="ticketTypeForm.name"
            type="text"
            required
            placeholder="General Admission or VIP Pass"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="grid gap-3 sm:grid-cols-3">
          <div>
            <label for="tt-price" class="block text-sm font-medium text-slate-700">
              Price (0 = Free)
            </label>
            <input
              id="tt-price"
              v-model="ticketTypeForm.price_major"
              type="number"
              min="0"
              step="0.01"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="tt-currency" class="block text-sm font-medium text-slate-700">Currency</label>
            <select
              id="tt-currency"
              v-model="ticketTypeForm.currency"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            >
              <option value="TRY">TRY</option>
              <option value="USD">USD</option>
              <option value="EUR">EUR</option>
            </select>
          </div>
          <div>
            <label for="tt-quota" class="block text-sm font-medium text-slate-700">Quota</label>
            <input
              id="tt-quota"
              v-model.number="ticketTypeForm.quota"
              type="number"
              min="1"
              required
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="tt-badge-label" class="block text-sm font-medium text-slate-700">
              Badge Label (optional)
            </label>
            <input
              id="tt-badge-label"
              v-model="ticketTypeForm.badge_label"
              type="text"
              maxlength="50"
              placeholder="Defaults to tier name"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
            <div class="mt-2 flex flex-wrap gap-1.5">
              <button
                v-for="preset in BADGE_LABEL_PRESETS"
                :key="preset"
                type="button"
                :class="[
                  'rounded-md border px-2 py-0.5 text-xs font-medium transition-colors',
                  ticketTypeForm.badge_label === preset
                    ? 'border-slate-900 bg-slate-900 text-white'
                    : 'border-slate-200 bg-slate-50 text-slate-700 hover:border-slate-400',
                ]"
                @click="ticketTypeForm.badge_label = preset"
              >
                {{ preset }}
              </button>
            </div>
          </div>

          <div>
            <label for="tt-section" class="block text-sm font-medium text-slate-700">
              Section / Zone (optional)
            </label>
            <input
              id="tt-section"
              v-model="ticketTypeForm.section"
              type="text"
              maxlength="100"
              placeholder="Block A, Front Stage, VIP Lounge..."
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
            <p class="mt-1 text-[11px] text-slate-500">
              Printed on passes and kiosk check-in banners when set.
            </p>
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-3">
          <div>
            <label for="tt-sales-start" class="block text-sm font-medium text-slate-700">
              Sales Starts At
            </label>
            <input
              id="tt-sales-start"
              v-model="ticketTypeForm.sales_starts_at"
              type="datetime-local"
              class="mt-1 block w-full rounded-md border border-slate-300 px-2.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="tt-sales-end" class="block text-sm font-medium text-slate-700">
              Sales Ends At
            </label>
            <input
              id="tt-sales-end"
              v-model="ticketTypeForm.sales_ends_at"
              type="datetime-local"
              class="mt-1 block w-full rounded-md border border-slate-300 px-2.5 py-2 text-xs focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="tt-max-per-user" class="block text-sm font-medium text-slate-700">
              Max Per User
            </label>
            <input
              id="tt-max-per-user"
              v-model="ticketTypeForm.max_per_user"
              type="number"
              min="1"
              step="1"
              placeholder="Unlimited"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div class="rounded-md border border-slate-200 bg-slate-50/70 p-3">
          <div class="flex items-center justify-between gap-2">
            <label for="tt-perk-input" class="text-xs font-semibold uppercase tracking-wide text-slate-700">
              Perks (optional)
            </label>
            <span class="text-[11px] text-slate-500">
              {{ ticketTypeForm.perks.length }} / {{ MAX_PERKS }}
            </span>
          </div>

          <div class="mt-2 flex gap-2">
            <input
              id="tt-perk-input"
              v-model="perkDraft"
              type="text"
              maxlength="120"
              :disabled="ticketTypeForm.perks.length >= MAX_PERKS"
              placeholder="e.g. Priority Entry, VIP Lounge Access"
              class="block flex-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              @keydown.enter.prevent="addPerkTag"
            />
            <button
              type="button"
              :disabled="!perkDraft.trim() || ticketTypeForm.perks.length >= MAX_PERKS"
              class="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50"
              @click="addPerkTag"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>Add</span>
            </button>
          </div>

          <div v-if="ticketTypeForm.perks.length > 0" class="mt-2.5 flex flex-wrap gap-1.5">
            <span
              v-for="(perk, idx) in ticketTypeForm.perks"
              :key="`${perk}-${idx}`"
              class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-2 py-0.5 text-xs text-slate-700"
            >
              <span>{{ perk }}</span>
              <button
                type="button"
                :aria-label="`Remove perk ${perk}`"
                class="text-slate-400 hover:text-rose-600"
                @click="removePerkTag(idx)"
              >
                <X class="h-3 w-3" />
              </button>
            </span>
          </div>
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="ticketTypeModalEvent = null"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="savingTicketType"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
          >
            {{ savingTicketType ? 'Saving...' : 'Create Ticket Tier' }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- One-Time Headless API Key Modal -->
    <BaseModal
      :open="apiKeyModalEvent !== null"
      :title="`Headless API Key — ${apiKeyModalEvent?.title ?? ''}`"
      @close="apiKeyModalEvent = null"
    >
      <div v-if="createdApiKey" class="space-y-4">
        <div class="rounded-md border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800">
          Copy this key now. For security, the plaintext key is only shown once and stored as a SHA-256 hash.
        </div>

        <div>
          <p class="text-xs font-medium text-slate-500">X-Event-API-Key</p>
          <div class="mt-1 flex items-center gap-2">
            <code class="block flex-1 overflow-x-auto rounded border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-xs text-slate-900">
              {{ createdApiKey.api_key }}
            </code>
            <button
              type="button"
              class="inline-flex shrink-0 items-center gap-1 rounded-md border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-800 hover:bg-slate-50"
              @click="copyApiKey"
            >
              <Check v-if="copiedKey" class="h-3.5 w-3.5 text-emerald-600" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copiedKey ? 'Copied' : 'Copy' }}</span>
            </button>
          </div>
        </div>

        <div class="flex justify-end">
          <button
            type="button"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
            @click="apiKeyModalEvent = null"
          >
            Done
          </button>
        </div>
      </div>

      <form v-else class="space-y-4" @submit.prevent="handleGenerateApiKey">
        <p class="text-sm text-slate-600">
          Generate a scoped <code class="rounded bg-slate-100 px-1 py-0.5 text-xs">evt_live_...</code> key for
          headless websites calling <code class="text-xs">/api/v1/events/external/*</code>.
        </p>

        <div>
          <label for="apikey-name" class="block text-sm font-medium text-slate-700">Key label</label>
          <input
            id="apikey-name"
            v-model="apiKeyName"
            type="text"
            required
            placeholder="Official Event Website"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="apiKeyModalEvent = null"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="generatingKey"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
          >
            {{ generatingKey ? 'Generating...' : 'Generate Key' }}
          </button>
        </div>
      </form>
    </BaseModal>
  </div>
</template>
