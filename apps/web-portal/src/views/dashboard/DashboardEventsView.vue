<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, ArrowRight, Check, Copy, KeyRound, Pencil, Plus, Tag, Ticket, Webhook, X } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi, ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import EventTypeBadge from '@/components/EventTypeBadge.vue'
import EventWebhooksModal from '@/components/EventWebhooksModal.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import TicketSegmentDraftList from '@/components/TicketSegmentDraftList.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  DiscountType,
  EventApiKeyCreated,
  EventItem,
  EventSettings,
  EventStatus,
  EventType,
  PromoCode,
  TicketType,
} from '@/types/api'
import {
  EVENT_CAPABILITY_FLAG_KEYS,
  EVENT_TYPE_VALUES,
  formatEventTypeLabel,
  getPresetSettings,
} from '@/utils/eventTypes'
import { formatDateRange, formatDateTime, formatMoney } from '@/utils/format'
import {
  getBadgeLabelPresets,
  MAX_PERKS_PER_SEGMENT,
  normalizeNumericInput,
  toCreateTicketTypePayload,
  validateSegmentDrafts,
  type TicketSegmentDraft,
} from '@/utils/ticketSegments'

const auth = useAuthStore()
const { t } = useI18n()

const badgeLabelPresets = computed(() => getBadgeLabelPresets())

const events = ref<EventItem[]>([])
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const feedbackMessage = ref<string | null>(null)

const selectedEventForTiers = ref<EventItem | null>(null)
const selectedEventTicketTypes = ref<TicketType[]>([])
const loadingTiers = ref(false)
const webhookModalEvent = ref<EventItem | null>(null)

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

function parseOptionalPositiveInt(raw: string | number | null | undefined): number | null {
  const trimmed = normalizeNumericInput(raw)
  if (!trimmed) return null
  const parsed = Number.parseInt(trimmed, 10)
  return Number.isFinite(parsed) && parsed >= 1 && String(parsed) === trimmed ? parsed : null
}

function validateEventDetails(): string | null {
  if (!eventForm.title.trim()) return t('dashboardEvents.validation.titleRequired')
  if (!eventForm.venue.trim()) return t('dashboardEvents.validation.venueRequired')
  if (!eventForm.starts_at || !eventForm.ends_at) return t('dashboardEvents.validation.datesRequired')
  const startMs = new Date(eventForm.starts_at).getTime()
  const endMs = new Date(eventForm.ends_at).getTime()
  if (Number.isNaN(startMs) || Number.isNaN(endMs) || endMs <= startMs) {
    return t('dashboardEvents.validation.endAfterStart')
  }
  if (!editingEvent.value && !eventForm.organizer_id.trim()) {
    return t('dashboardEvents.validation.organizerRequired')
  }
  if (
    normalizeNumericInput(eventForm.max_capacity) &&
    parseOptionalPositiveInt(eventForm.max_capacity) === null
  ) {
    return t('dashboardEvents.validation.capacityInvalid')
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

// Promo Codes Modal
const promoModalEvent = ref<EventItem | null>(null)
const promoCodes = ref<PromoCode[]>([])
const loadingPromos = ref(false)
const savingPromo = ref(false)
const togglingPromoId = ref<string | null>(null)
const promoModalError = ref<string | null>(null)
const promoModalNotice = ref<string | null>(null)
const promoDisplayCurrency = ref('TRY')
const promoForm = reactive<{
  code: string
  discount_type: DiscountType
  discount_value: string | number
  max_uses: string | number
  expires_at: string
}>({
  code: '',
  discount_type: 'percentage',
  discount_value: '20',
  max_uses: '',
  expires_at: '',
})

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
    errorMessage.value = extractApiErrorMessage(err, t('dashboardEvents.loadError'))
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
      feedbackMessage.value = t('dashboardEvents.feedback.eventUpdated', { title: updated.title })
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

    // Step 2: Sync optional overall venue capacity once.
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
        draft.error = extractApiErrorMessage(segErr, t('dashboardEvents.feedback.segmentCreateFailed'))
      }
    }

    await selectEventTiers(targetEvent)

    if (failedCount > 0) {
      createStep.value = 'segments'
      eventModalError.value = t('dashboardEvents.feedback.partialSegmentFailure', {
        title: targetEvent.title,
        count: failedCount,
      })
      return
    }

    const totalCreatedTiers = segmentDrafts.value.filter((d) => d.status === 'created').length
    const title = targetEvent.title
    closeEventModal()
    feedbackMessage.value =
      totalCreatedTiers > 0
        ? t('dashboardEvents.feedback.eventCreatedWithTiers', { title, count: totalCreatedTiers })
        : t('dashboardEvents.feedback.eventCreated', { title })
  } catch (err) {
    eventModalError.value = extractApiErrorMessage(
      err,
      editingEvent.value
        ? t('dashboardEvents.feedback.updateEventFailed')
        : t('dashboardEvents.feedback.createEventFailed'),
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
    feedbackMessage.value = t('dashboardEvents.feedback.statusUpdated', {
      title: updated.title,
      status: t(`status.${updated.status}`),
    })
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('dashboardEvents.feedback.statusUpdateFailed'))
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
      errorMessage.value = t('dashboardEvents.validation.maxPerUserInvalid')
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
    feedbackMessage.value = t('dashboardEvents.feedback.tierCreated', {
      name: created.name,
      event: target.title,
    })
    await selectEventTiers(target)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('dashboardEvents.feedback.tierCreateFailed'))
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
    errorMessage.value = extractApiErrorMessage(err, t('dashboardEvents.feedback.apiKeyFailed'))
  } finally {
    generatingKey.value = false
  }
}

async function copyApiKey(): Promise<void> {
  if (!createdApiKey.value) return
  await navigator.clipboard.writeText(createdApiKey.value.api_key)
  copiedKey.value = true
}

function formatPromoDiscount(promo: PromoCode): string {
  if (promo.discount_type === 'percentage') {
    return `${promo.discount_value}%`
  }
  return formatMoney(promo.discount_value, promoDisplayCurrency.value)
}

async function openPromoModal(event: EventItem): Promise<void> {
  promoModalEvent.value = event
  promoCodes.value = []
  promoModalError.value = null
  promoModalNotice.value = null
  promoForm.code = ''
  promoForm.discount_type = 'percentage'
  promoForm.discount_value = '20'
  promoForm.max_uses = ''
  promoForm.expires_at = ''
  promoDisplayCurrency.value =
    selectedEventForTiers.value?.id === event.id
      ? (selectedEventTicketTypes.value[0]?.currency ?? 'TRY')
      : 'TRY'

  loadingPromos.value = true
  try {
    const [loadedPromos, loadedTiers] = await Promise.all([
      ticketingApi.listPromoCodes(event.id),
      selectedEventForTiers.value?.id === event.id
        ? Promise.resolve(selectedEventTicketTypes.value)
        : ticketingApi.listTicketTypes(event.id).catch(() => []),
    ])
    promoCodes.value = loadedPromos
    if (loadedTiers[0]?.currency) {
      promoDisplayCurrency.value = loadedTiers[0].currency
    }
  } catch (err) {
    promoModalError.value = extractApiErrorMessage(err, t('dashboardEvents.promoLoadFailed'))
  } finally {
    loadingPromos.value = false
  }
}

async function handleCreatePromoCode(): Promise<void> {
  if (!promoModalEvent.value) return
  promoModalError.value = null
  promoModalNotice.value = null

  const normalizedCode = promoForm.code.trim()
  if (!normalizedCode) {
    promoModalError.value = t('dashboardEvents.promoValidationCodeRequired')
    return
  }

  let discountValueInt = 0
  const rawVal = normalizeNumericInput(promoForm.discount_value)
  if (promoForm.discount_type === 'percentage') {
    const parsedPct = Number.parseInt(rawVal, 10)
    if (!Number.isFinite(parsedPct) || parsedPct < 1 || parsedPct > 100 || String(parsedPct) !== rawVal) {
      promoModalError.value = t('dashboardEvents.promoValidationPercentageRange')
      return
    }
    discountValueInt = parsedPct
  } else {
    const parsedFixed = Number.parseFloat(rawVal)
    if (!Number.isFinite(parsedFixed) || parsedFixed <= 0) {
      promoModalError.value = t('dashboardEvents.promoValidationFixedPositive')
      return
    }
    discountValueInt = Math.round(parsedFixed * 100)
    if (discountValueInt <= 0) {
      promoModalError.value = t('dashboardEvents.promoValidationFixedPositive')
      return
    }
  }

  const maxUses = parseOptionalPositiveInt(promoForm.max_uses)
  if (normalizeNumericInput(promoForm.max_uses) && maxUses === null) {
    promoModalError.value = t('dashboardEvents.promoValidationMaxUsesInvalid')
    return
  }

  const expiresAt = promoForm.expires_at ? new Date(promoForm.expires_at).toISOString() : null

  savingPromo.value = true
  try {
    const created = await ticketingApi.createPromoCode(promoModalEvent.value.id, {
      code: normalizedCode,
      discount_type: promoForm.discount_type,
      discount_value: discountValueInt,
      max_uses: maxUses,
      expires_at: expiresAt,
      is_active: true,
    })
    promoCodes.value = [created, ...promoCodes.value]
    promoForm.code = ''
    promoForm.max_uses = ''
    promoForm.expires_at = ''
    promoModalNotice.value = t('dashboardEvents.promoCreatedFeedback', { code: created.code })
  } catch (err) {
    promoModalError.value = extractApiErrorMessage(err, t('dashboardEvents.promoCreateFailed'))
  } finally {
    savingPromo.value = false
  }
}

async function handleTogglePromoActive(promo: PromoCode): Promise<void> {
  togglingPromoId.value = promo.id
  promoModalError.value = null
  promoModalNotice.value = null
  try {
    const updated = await ticketingApi.updatePromoCode(promo.id, {
      is_active: !promo.is_active,
    })
    promoCodes.value = promoCodes.value.map((item) => (item.id === updated.id ? updated : item))
    promoModalNotice.value = t('dashboardEvents.promoStatusUpdatedFeedback', { code: updated.code })
  } catch (err) {
    promoModalError.value = extractApiErrorMessage(err, t('dashboardEvents.promoUpdateFailed'))
  } finally {
    togglingPromoId.value = null
  }
}

onMounted(loadEvents)
</script>

<template>
  <div class="space-y-6">
    <div class="flex flex-wrap items-center justify-between gap-4">
      <div>
        <h1 class="text-xl font-semibold text-slate-900">{{ t('dashboardEvents.title') }}</h1>
        <p class="mt-0.5 text-sm text-slate-500">
          {{ t('dashboardEvents.subtitle') }}
        </p>
      </div>

      <button
        v-if="auth.hasRole('super_admin')"
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-slate-800 cursor-pointer"
        @click="openCreateEventModal"
      >
        <Plus class="h-4 w-4" />
        <span>{{ t('dashboardEvents.newEvent') }}</span>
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
        :aria-label="t('dashboardEvents.tableAria')"
        class="data-table-wrapper"
      >
        <table class="w-full border-collapse text-left text-sm">
          <thead class="border-b border-slate-200 bg-slate-50 text-xs font-semibold text-slate-600">
            <tr>
              <th scope="col" class="px-4 py-3">{{ t('dashboardEvents.colEvent') }}</th>
              <th scope="col" class="px-4 py-3">{{ t('dashboardEvents.colDates') }}</th>
              <th scope="col" class="px-4 py-3">{{ t('dashboardEvents.colStatus') }}</th>
              <th scope="col" class="px-4 py-3 text-right">{{ t('dashboardEvents.colActions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100">
            <tr v-if="loading">
              <td colspan="4" class="px-4 py-8 text-center text-slate-400">
                {{ t('dashboardEvents.loadingEvents') }}
              </td>
            </tr>
            <tr v-else-if="events.length === 0">
              <td colspan="4" class="px-4 py-8 text-center text-slate-500">
                {{ t('dashboardEvents.noEvents') }}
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
                    class="text-left font-medium text-slate-900 hover:underline cursor-pointer"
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
                    class="rounded border border-emerald-200 bg-emerald-50 px-2.5 py-1 text-xs font-medium text-emerald-700 hover:bg-emerald-100 cursor-pointer"
                    @click="handleUpdateStatus(event, 'published')"
                  >
                    {{ t('dashboardEvents.publish') }}
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                    @click="openEditEventModal(event)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                    <span>{{ t('common.edit') }}</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                    @click="openTicketTypeModal(event)"
                  >
                    <Ticket class="h-3.5 w-3.5" />
                    <span>{{ t('dashboardEvents.addTierShort') }}</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                    @click="openPromoModal(event)"
                  >
                    <Tag class="h-3.5 w-3.5" />
                    <span>{{ t('dashboardEvents.promoCodesButton') }}</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                    @click="webhookModalEvent = event"
                  >
                    <Webhook class="h-3.5 w-3.5" />
                    <span>{{ t('dashboardEvents.webhooksButton') }}</span>
                  </button>
                  <button
                    type="button"
                    class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
                    @click="openApiKeyModal(event)"
                  >
                    <KeyRound class="h-3.5 w-3.5" />
                    <span>{{ t('dashboardEvents.apiKeyButton') }}</span>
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
            {{ t('dashboardEvents.tiersHeading', { title: selectedEventForTiers.title }) }}
          </h2>
          <p class="text-xs text-slate-500">
            {{ t('dashboardEvents.liveInventory') }}
            <template v-if="selectedEventForTiers.max_capacity !== null">
              · {{ t('dashboardEvents.totalVenueCapacity') }}
              <strong>{{ selectedEventForTiers.max_capacity }}</strong>
            </template>
          </p>
        </div>
        <button
          type="button"
          class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50 cursor-pointer"
          @click="openTicketTypeModal(selectedEventForTiers)"
        >
          <Plus class="h-3.5 w-3.5" />
          <span>{{ t('dashboardEvents.addTier') }}</span>
        </button>
      </div>

      <p v-if="loadingTiers" class="mt-4 text-xs text-slate-400">
        {{ t('dashboardEvents.loadingTiers') }}
      </p>
      <p v-else-if="selectedEventTicketTypes.length === 0" class="mt-4 text-xs text-slate-500">
        {{ t('dashboardEvents.noTiers') }}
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
                class="rounded bg-slate-900 px-1.5 py-0.5 text-[11px] font-medium text-white"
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
              {{
                t('dashboardEvents.soldSummary', {
                  sold: tt.sold_count,
                  quota: tt.quota,
                  remaining: tt.remaining_quota,
                })
              }}
              <template v-if="tt.max_per_user">
                · {{ t('dashboardEvents.maxPerUserShort', { max: tt.max_per_user }) }}
              </template>
            </p>
            <p
              v-if="tt.sales_starts_at || tt.sales_ends_at"
              class="text-[11px] text-slate-500"
            >
              <template v-if="tt.sales_starts_at">
                {{ t('dashboardEvents.opensAt', { date: formatDateTime(tt.sales_starts_at) }) }}
              </template>
              <template v-if="tt.sales_starts_at && tt.sales_ends_at"> · </template>
              <template v-if="tt.sales_ends_at">
                {{ t('dashboardEvents.closesAt', { date: formatDateTime(tt.sales_ends_at) }) }}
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
      :title="
        editingEvent
          ? t('dashboardEvents.editEventTitle', { title: editingEvent.title })
          : t('dashboardEvents.createEventTitle')
      "
      :max-width-class="editingEvent ? 'max-w-xl' : 'max-w-2xl'"
      @close="closeEventModal"
    >
      <form class="space-y-4" novalidate @submit.prevent="handleSaveEvent">
        <!-- 2-Step Tabs (Create Mode Only) -->
        <div
          v-if="!editingEvent"
          role="tablist"
          :aria-label="t('dashboardEvents.createStepsAria')"
          class="flex gap-1 border-b border-slate-200"
        >
          <button
            type="button"
            role="tab"
            :aria-selected="createStep === 'details'"
            :disabled="createdEventInModal !== null"
            class="px-3.5 py-2 text-sm font-medium text-slate-600 hover:text-slate-900 disabled:cursor-not-allowed disabled:opacity-50 aria-selected:text-slate-900 cursor-pointer"
            @click="createStep = 'details'"
          >
            {{ t('dashboardEvents.step1Tab') }}
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="createStep === 'segments'"
            class="inline-flex items-center gap-1.5 px-3.5 py-2 text-sm font-medium text-slate-600 hover:text-slate-900 aria-selected:text-slate-900 cursor-pointer"
            @click="goToSegmentsStep"
          >
            <span>{{ t('dashboardEvents.step2Tab') }}</span>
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
          {{
            t('dashboardEvents.savedEventNotice', {
              title: createdEventInModal.title,
              id: createdEventInModal.id,
            })
          }}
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
            <label for="evt-title" class="block text-sm font-medium text-slate-700">
              {{ t('dashboardEvents.fieldTitle') }}
            </label>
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
              <label for="evt-type" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldEventType') }}
              </label>
              <select
                id="evt-type"
                v-model="eventForm.event_type"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
                @change="handleEventTypeChange"
              >
                <option v-for="eventType in EVENT_TYPE_VALUES" :key="eventType" :value="eventType">
                  {{ formatEventTypeLabel(eventType) }}
                </option>
              </select>
            </div>
            <div>
              <label for="evt-status" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldStatus') }}
              </label>
              <select
                id="evt-status"
                v-model="eventForm.status"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              >
                <option value="published">{{ t('status.published') }}</option>
                <option value="draft">{{ t('status.draft') }}</option>
                <option v-if="editingEvent" value="archived">{{ t('status.archived') }}</option>
              </select>
            </div>
          </div>

          <fieldset class="rounded-md border border-slate-200 bg-slate-50/70 p-3.5">
            <legend class="px-1 text-xs font-semibold text-slate-700">
              {{ t('dashboardEvents.capabilityFlagsLegend') }}
            </legend>
            <p class="mb-2.5 text-xs text-slate-500">
              {{ t('dashboardEvents.capabilityFlagsHint') }}
            </p>
            <div class="grid gap-2.5 sm:grid-cols-2">
              <label
                v-for="flagKey in EVENT_CAPABILITY_FLAG_KEYS"
                :key="flagKey"
                :for="`evt-flag-${flagKey}`"
                class="flex items-start gap-2.5 rounded-md border border-slate-200 bg-white p-2.5 text-xs cursor-pointer hover:border-slate-300"
              >
                <input
                  :id="`evt-flag-${flagKey}`"
                  v-model="eventForm.settings[flagKey]"
                  type="checkbox"
                  class="mt-0.5 h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
                />
                <span>
                  <span class="block font-medium text-slate-900">
                    {{ t(`capabilities.${flagKey}.label`) }}
                  </span>
                  <span class="block text-[11px] text-slate-500">
                    {{ t(`capabilities.${flagKey}.hint`) }}
                  </span>
                </span>
              </label>
            </div>
          </fieldset>

          <div class="grid gap-3 sm:grid-cols-2">
            <div v-if="!editingEvent">
              <label for="evt-slug" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldSlugOptional') }}
              </label>
              <input
                id="evt-slug"
                v-model="eventForm.slug"
                type="text"
                :placeholder="t('dashboardEvents.fieldSlugPlaceholder')"
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div :class="editingEvent ? 'sm:col-span-2' : ''">
              <label for="evt-venue" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldVenue') }}
              </label>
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
              <label for="evt-start" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldStartsAt') }}
              </label>
              <input
                id="evt-start"
                v-model="eventForm.starts_at"
                type="datetime-local"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
            </div>
            <div>
              <label for="evt-end" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldEndsAt') }}
              </label>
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
                {{ t('dashboardEvents.fieldMaxCapacity') }}
              </label>
              <input
                id="evt-max-cap"
                v-model="eventForm.max_capacity"
                type="number"
                min="1"
                step="1"
                :placeholder="t('dashboardEvents.fieldMaxCapacityPlaceholder')"
                class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
              />
              <p class="mt-1 text-[11px] text-slate-500">
                {{ t('dashboardEvents.fieldMaxCapacityHint') }}
              </p>
            </div>
            <div v-if="!editingEvent">
              <label for="evt-organizer" class="block text-sm font-medium text-slate-700">
                {{ t('dashboardEvents.fieldOrganizerId') }}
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
            <label for="evt-desc" class="block text-sm font-medium text-slate-700">
              {{ t('dashboardEvents.fieldDescription') }}
            </label>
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
              class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
              @click="createStep = 'details'"
            >
              <ArrowLeft class="h-4 w-4" />
              <span>{{ t('dashboardEvents.backToDetails') }}</span>
            </button>
          </div>

          <div class="flex flex-wrap items-center justify-end gap-2">
            <button
              type="button"
              class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
              @click="closeEventModal"
            >
              {{ createdEventInModal ? t('common.close') : t('common.cancel') }}
            </button>

            <button
              v-if="!editingEvent && createStep === 'details'"
              type="button"
              class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-900 hover:bg-slate-50 cursor-pointer"
              @click="goToSegmentsStep"
            >
              <span>{{ t('dashboardEvents.nextTicketSegments') }}</span>
              <ArrowRight class="h-4 w-4" />
            </button>

            <button
              type="submit"
              :disabled="savingEvent"
              class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60 cursor-pointer"
            >
              {{
                savingEvent
                  ? editingEvent
                    ? t('common.saving')
                    : createdEventInModal
                      ? t('dashboardEvents.retryingSegments')
                      : t('dashboardEvents.creating')
                  : editingEvent
                    ? t('common.saveChanges')
                    : failedSegmentCount > 0
                      ? t('dashboardEvents.retryFailedSegments', { count: failedSegmentCount })
                      : pendingSegmentCount > 0
                        ? t('dashboardEvents.createEventAndSegments', { count: pendingSegmentCount })
                        : t('dashboardEvents.createEventSubmit')
              }}
            </button>
          </div>
        </div>
      </form>
    </BaseModal>

    <!-- Create Ticket Type Modal -->
    <BaseModal
      :open="ticketTypeModalEvent !== null"
      :title="t('dashboardEvents.addTierModalTitle', { title: ticketTypeModalEvent?.title ?? '' })"
      max-width-class="max-w-xl"
      @close="ticketTypeModalEvent = null"
    >
      <form class="space-y-4" @submit.prevent="handleCreateTicketType">
        <div>
          <label for="tt-name" class="block text-sm font-medium text-slate-700">
            {{ t('segments.tierName') }}
          </label>
          <input
            id="tt-name"
            v-model="ticketTypeForm.name"
            type="text"
            required
            :placeholder="t('dashboardEvents.tierNamePlaceholder')"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="grid gap-3 sm:grid-cols-3">
          <div>
            <label for="tt-price" class="block text-sm font-medium text-slate-700">
              {{ t('segments.priceLabel') }}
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
            <label for="tt-currency" class="block text-sm font-medium text-slate-700">
              {{ t('segments.currency') }}
            </label>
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
            <label for="tt-quota" class="block text-sm font-medium text-slate-700">
              {{ t('segments.quota') }}
            </label>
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
              {{ t('segments.badgeLabelOptional') }}
            </label>
            <input
              id="tt-badge-label"
              v-model="ticketTypeForm.badge_label"
              type="text"
              maxlength="50"
              :placeholder="t('segments.badgeLabelPlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
            <div class="mt-2 flex flex-wrap gap-1.5">
              <button
                v-for="preset in badgeLabelPresets"
                :key="preset"
                type="button"
                :class="[
                  'rounded-md border px-2 py-0.5 text-xs font-medium transition-colors cursor-pointer',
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
              {{ t('segments.sectionOptional') }}
            </label>
            <input
              id="tt-section"
              v-model="ticketTypeForm.section"
              type="text"
              maxlength="100"
              :placeholder="t('segments.sectionPlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
            <p class="mt-1 text-[11px] text-slate-500">
              {{ t('dashboardEvents.sectionHint') }}
            </p>
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-3">
          <div>
            <label for="tt-sales-start" class="block text-sm font-medium text-slate-700">
              {{ t('segments.salesStartsAt') }}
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
              {{ t('segments.salesEndsAt') }}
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
              {{ t('segments.maxPerUser') }}
            </label>
            <input
              id="tt-max-per-user"
              v-model="ticketTypeForm.max_per_user"
              type="number"
              min="1"
              step="1"
              :placeholder="t('common.unlimited')"
              class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div class="rounded-md border border-slate-200 bg-slate-50/70 p-3">
          <div class="flex items-center justify-between gap-2">
            <label for="tt-perk-input" class="text-xs font-semibold text-slate-700">
              {{ t('segments.perksOptional') }}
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
              :placeholder="t('dashboardEvents.perksPlaceholder')"
              class="block flex-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
              @keydown.enter.prevent="addPerkTag"
            />
            <button
              type="button"
              :disabled="!perkDraft.trim() || ticketTypeForm.perks.length >= MAX_PERKS"
              class="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50 cursor-pointer"
              @click="addPerkTag"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>{{ t('common.add') }}</span>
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
                :aria-label="t('segments.removePerkAria', { perk })"
                class="text-slate-400 hover:text-rose-600 cursor-pointer"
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
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="ticketTypeModalEvent = null"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            :disabled="savingTicketType"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60 cursor-pointer"
          >
            {{ savingTicketType ? t('common.saving') : t('dashboardEvents.createTierSubmit') }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- One-Time API Key Modal -->
    <BaseModal
      :open="apiKeyModalEvent !== null"
      :title="t('dashboardEvents.apiKeyModalTitle', { title: apiKeyModalEvent?.title ?? '' })"
      @close="apiKeyModalEvent = null"
    >
      <div v-if="createdApiKey" class="space-y-4">
        <div class="rounded-md border border-amber-200 bg-amber-50 p-3 text-xs text-amber-800">
          {{ t('dashboardEvents.apiKeyOnceWarning') }}
        </div>

        <div>
          <p class="text-xs font-medium text-slate-500">
            {{ t('dashboardEvents.apiKeyHeaderLabel') }}
          </p>
          <div class="mt-1 flex items-center gap-2">
            <code class="block flex-1 overflow-x-auto rounded border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-xs text-slate-900">
              {{ createdApiKey.api_key }}
            </code>
            <button
              type="button"
              class="inline-flex shrink-0 items-center gap-1 rounded-md border border-slate-200 bg-white px-3 py-2 text-xs font-medium text-slate-800 hover:bg-slate-50 cursor-pointer"
              @click="copyApiKey"
            >
              <Check v-if="copiedKey" class="h-3.5 w-3.5 text-emerald-600" />
              <Copy v-else class="h-3.5 w-3.5" />
              <span>{{ copiedKey ? t('common.copied') : t('common.copy') }}</span>
            </button>
          </div>
        </div>

        <div class="flex justify-end">
          <button
            type="button"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 cursor-pointer"
            @click="apiKeyModalEvent = null"
          >
            {{ t('common.done') }}
          </button>
        </div>
      </div>

      <form v-else class="space-y-4" @submit.prevent="handleGenerateApiKey">
        <p class="text-sm text-slate-600">
          {{ t('dashboardEvents.apiKeyIntro') }}
        </p>

        <div>
          <label for="apikey-name" class="block text-sm font-medium text-slate-700">
            {{ t('dashboardEvents.apiKeyLabel') }}
          </label>
          <input
            id="apikey-name"
            v-model="apiKeyName"
            type="text"
            required
            :placeholder="t('dashboardEvents.apiKeyPlaceholder')"
            class="mt-1 block w-full rounded-md border border-slate-300 px-3 py-2 text-sm focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="flex justify-end gap-2 pt-2">
          <button
            type="button"
            class="rounded-md border border-slate-200 px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="apiKeyModalEvent = null"
          >
            {{ t('common.cancel') }}
          </button>
          <button
            type="submit"
            :disabled="generatingKey"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60 cursor-pointer"
          >
            {{ generatingKey ? t('dashboardEvents.generatingKey') : t('dashboardEvents.generateKey') }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- Promo Codes Modal -->
    <BaseModal
      :open="promoModalEvent !== null"
      :title="t('dashboardEvents.promoModalTitle', { title: promoModalEvent?.title ?? '' })"
      max-width-class="max-w-2xl"
      @close="promoModalEvent = null"
    >
      <div class="space-y-5">
        <div
          v-if="promoModalError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ promoModalError }}
        </div>

        <div
          v-if="promoModalNotice"
          role="status"
          class="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-700"
        >
          {{ promoModalNotice }}
        </div>

        <!-- Create Promo Code Form -->
        <form
          class="space-y-3 rounded-md border border-slate-200 bg-slate-50/70 p-4"
          @submit.prevent="handleCreatePromoCode"
        >
          <p class="text-xs font-semibold text-slate-700">
            {{ t('dashboardEvents.promoCreateHeading') }}
          </p>

          <div class="grid gap-3 sm:grid-cols-3">
            <div>
              <label for="promo-code-input" class="block text-xs font-medium text-slate-700">
                {{ t('dashboardEvents.promoFieldCode') }}
              </label>
              <input
                id="promo-code-input"
                v-model="promoForm.code"
                type="text"
                maxlength="50"
                required
                :placeholder="t('dashboardEvents.promoFieldCodePlaceholder')"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 font-mono text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </div>

            <div>
              <label for="promo-type-select" class="block text-xs font-medium text-slate-700">
                {{ t('dashboardEvents.promoFieldType') }}
              </label>
              <select
                id="promo-type-select"
                v-model="promoForm.discount_type"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              >
                <option value="percentage">{{ t('dashboardEvents.promoTypePercentage') }}</option>
                <option value="fixed">{{ t('dashboardEvents.promoTypeFixed') }}</option>
              </select>
            </div>

            <div>
              <label for="promo-value-input" class="block text-xs font-medium text-slate-700">
                {{
                  promoForm.discount_type === 'percentage'
                    ? t('dashboardEvents.promoFieldValuePercentage')
                    : t('dashboardEvents.promoFieldValueFixed')
                }}
              </label>
              <input
                id="promo-value-input"
                v-model="promoForm.discount_value"
                type="number"
                :min="promoForm.discount_type === 'percentage' ? 1 : 0.01"
                :max="promoForm.discount_type === 'percentage' ? 100 : undefined"
                :step="promoForm.discount_type === 'percentage' ? 1 : 0.01"
                required
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label for="promo-max-uses" class="block text-xs font-medium text-slate-700">
                {{ t('dashboardEvents.promoFieldMaxUses') }}
              </label>
              <input
                id="promo-max-uses"
                v-model="promoForm.max_uses"
                type="number"
                min="1"
                step="1"
                :placeholder="t('common.unlimited')"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </div>

            <div>
              <label for="promo-expires-at" class="block text-xs font-medium text-slate-700">
                {{ t('dashboardEvents.promoFieldExpiresAt') }}
              </label>
              <input
                id="promo-expires-at"
                v-model="promoForm.expires_at"
                type="datetime-local"
                class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </div>
          </div>

          <div class="flex justify-end">
            <button
              type="submit"
              :disabled="savingPromo"
              class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-60 cursor-pointer"
            >
              <Plus class="h-3.5 w-3.5" />
              <span>
                {{
                  savingPromo
                    ? t('dashboardEvents.promoCreating')
                    : t('dashboardEvents.promoCreateSubmit')
                }}
              </span>
            </button>
          </div>
        </form>

        <!-- Promo Codes Table -->
        <div v-if="loadingPromos" class="py-6 text-center text-xs text-slate-400">
          {{ t('dashboardEvents.promoListLoading') }}
        </div>
        <div
          v-else-if="promoCodes.length === 0"
          class="rounded-md border border-dashed border-slate-200 py-6 text-center text-xs text-slate-500"
        >
          {{ t('dashboardEvents.promoListEmpty') }}
        </div>
        <div v-else class="overflow-x-auto rounded-md border border-slate-200">
          <table class="w-full border-collapse text-left text-xs">
            <thead class="border-b border-slate-200 bg-slate-50 font-semibold text-slate-600">
              <tr>
                <th scope="col" class="px-3 py-2">{{ t('dashboardEvents.promoColCode') }}</th>
                <th scope="col" class="px-3 py-2">{{ t('dashboardEvents.promoColDiscount') }}</th>
                <th scope="col" class="px-3 py-2">{{ t('dashboardEvents.promoColUsage') }}</th>
                <th scope="col" class="px-3 py-2">{{ t('dashboardEvents.promoColExpires') }}</th>
                <th scope="col" class="px-3 py-2">{{ t('dashboardEvents.promoColStatus') }}</th>
                <th scope="col" class="px-3 py-2 text-right">{{ t('dashboardEvents.colActions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100 bg-white">
              <tr v-for="promo in promoCodes" :key="promo.id" class="hover:bg-slate-50/70">
                <td class="whitespace-nowrap px-3 py-2.5 font-mono font-semibold text-slate-900">
                  {{ promo.code }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 font-medium text-slate-800">
                  {{ formatPromoDiscount(promo) }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-slate-600">
                  {{ promo.used_count }} / {{ promo.max_uses ?? t('common.unlimited') }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-slate-600">
                  {{ promo.expires_at ? formatDateTime(promo.expires_at) : t('dashboardEvents.promoNoExpiry') }}
                </td>
                <td class="whitespace-nowrap px-3 py-2.5">
                  <span
                    :class="[
                      'inline-flex items-center rounded-md border px-2 py-0.5 text-[11px] font-medium',
                      promo.is_active
                        ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
                        : 'border-slate-200 bg-slate-100 text-slate-600',
                    ]"
                  >
                    {{ promo.is_active ? t('dashboardEvents.promoActive') : t('dashboardEvents.promoInactive') }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3 py-2.5 text-right">
                  <button
                    type="button"
                    :disabled="togglingPromoId === promo.id"
                    class="rounded border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50 cursor-pointer"
                    @click="handleTogglePromoActive(promo)"
                  >
                    {{
                      promo.is_active
                        ? t('dashboardEvents.promoToggleDeactivate')
                        : t('dashboardEvents.promoToggleActivate')
                    }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </BaseModal>

    <EventWebhooksModal :event="webhookModalEvent" @close="webhookModalEvent = null" />
  </div>
</template>
