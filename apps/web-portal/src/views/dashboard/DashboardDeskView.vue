<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import {
  CheckCircle2,
  Download,
  Pencil,
  Plus,
  Printer,
  RefreshCw,
  Search,
  Ticket as TicketIcon,
} from 'lucide-vue-next'
import { deskApi, eventsApi, ticketingApi } from '@/api/services'
import { extractApiErrorCode, extractApiErrorMessage } from '@/api/client'
import BaseModal from '@/components/BaseModal.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  DeskAttendee,
  DeskBadge,
  EventItem,
  PaymentChannel,
  TicketType,
  WalkInPaymentMethod,
} from '@/types/api'
import {
  generateDeskBadgePdf,
  triggerBadgeDownload,
  type GeneratedBadgePdf,
} from '@/utils/badgePdf'
import { formatDateTime, formatMoney } from '@/utils/format'

const auth = useAuthStore()

// Event & catalog state
const events = ref<EventItem[]>([])
const loadingEvents = ref(true)
const selectedEventId = ref('')
const ticketTypes = ref<TicketType[]>([])
const loadingTiers = ref(false)

// Attendee table state
const attendees = ref<DeskAttendee[]>([])
const loadingAttendees = ref(false)
const searchQuery = ref('')
const statusFilter = ref<'all' | 'issued' | 'checked_in' | 'cancelled'>('all')
const pageError = ref<string | null>(null)
const bannerNotice = ref<{ title: string; detail: string } | null>(null)
const printingTicketId = ref<string | null>(null)

let searchDebounceTimer: ReturnType<typeof setTimeout> | null = null

const isScopedKiosk = computed(() => auth.role === 'kiosk' && Boolean(auth.user?.event_id))

const selectedEvent = computed<EventItem | null>(
  () => events.value.find((ev) => ev.id === selectedEventId.value) ?? null,
)

const requiresBadgePrinting = computed(
  () => selectedEvent.value?.settings.requires_badge_printing ?? true,
)

const allowWalkInSales = computed(
  () => selectedEvent.value?.settings.allow_walk_in_sales ?? false,
)

const collectCompanyInfo = computed(
  () => selectedEvent.value?.settings.collect_company_info ?? false,
)

// Edit Attendee Modal state
const editModalOpen = ref(false)
const editingAttendee = ref<DeskAttendee | null>(null)
const editSubmitting = ref(false)
const editError = ref<string | null>(null)
const editForm = reactive({
  attendee_name: '',
  attendee_company: '',
  attendee_title: '',
})

// Walk-in Sale Modal state
const walkInModalOpen = ref(false)
const walkInSubmitting = ref(false)
const walkInError = ref<string | null>(null)
const walkInIdempotencyKey = ref('')
const walkInForm = reactive({
  ticket_type_id: '',
  attendee_name: '',
  attendee_email: '',
  attendee_company: '',
  attendee_title: '',
  payment_method: 'free' as WalkInPaymentMethod,
  mark_checked_in: true,
})

const selectedWalkInTier = computed<TicketType | null>(
  () => ticketTypes.value.find((t) => t.id === walkInForm.ticket_type_id) ?? null,
)

const isSelectedTierPaid = computed(() => (selectedWalkInTier.value?.price_minor ?? 0) > 0)

// Badge Preview Modal state
const badgeModalOpen = ref(false)
const activeBadge = ref<DeskBadge | null>(null)
const activeBadgePdf = ref<GeneratedBadgePdf | null>(null)
const badgeIframeRef = ref<HTMLIFrameElement | null>(null)

function generateIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return `walkin-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`
}

function revokeActivePdf(): void {
  if (activeBadgePdf.value?.blobUrl) {
    URL.revokeObjectURL(activeBadgePdf.value.blobUrl)
  }
  activeBadgePdf.value = null
}

function paymentChannelLabel(channel: PaymentChannel | undefined): string {
  switch (channel) {
    case 'cash':
      return 'Cash'
    case 'pos':
      return 'POS'
    case 'free':
      return 'Free'
    default:
      return 'Online'
  }
}

function formatWalkInError(err: unknown): string {
  const code = extractApiErrorCode(err)
  switch (code) {
    case 'sold_out':
      return 'This ticket tier is sold out.'
    case 'event_capacity_reached':
      return 'Total event venue capacity has been reached.'
    case 'invalid_input':
      return extractApiErrorMessage(err, 'Please verify attendee fields and payment method.')
    case 'forbidden':
      return 'You do not have permission to issue walk-in tickets for this event.'
    default:
      return extractApiErrorMessage(err, 'Could not complete walk-in sale.')
  }
}

async function loadEvents(): Promise<void> {
  loadingEvents.value = true
  pageError.value = null
  try {
    const list = await eventsApi.listPublished(100)
    events.value = list
    const scopedId = auth.user?.event_id
    if (scopedId && list.some((ev) => ev.id === scopedId)) {
      selectedEventId.value = scopedId
    } else if (!selectedEventId.value && list[0]) {
      selectedEventId.value = list[0].id
    }
  } catch (err) {
    pageError.value = extractApiErrorMessage(err, 'Failed to load events.')
  } finally {
    loadingEvents.value = false
  }
}

async function loadTicketTypes(): Promise<void> {
  if (!selectedEventId.value) {
    ticketTypes.value = []
    return
  }
  loadingTiers.value = true
  try {
    ticketTypes.value = await ticketingApi.listTicketTypes(selectedEventId.value)
  } catch {
    ticketTypes.value = []
  } finally {
    loadingTiers.value = false
  }
}

async function loadAttendees(): Promise<void> {
  if (!selectedEventId.value) {
    attendees.value = []
    return
  }
  loadingAttendees.value = true
  pageError.value = null
  try {
    attendees.value = await deskApi.listDeskAttendees(selectedEventId.value, {
      q: searchQuery.value.trim() || undefined,
      status: statusFilter.value === 'all' ? undefined : statusFilter.value,
      limit: 50,
    })
  } catch (err) {
    pageError.value = extractApiErrorMessage(err, 'Failed to load attendees.')
    attendees.value = []
  } finally {
    loadingAttendees.value = false
  }
}

function scheduleAttendeeSearch(): void {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
  }
  searchDebounceTimer = setTimeout(() => {
    void loadAttendees()
  }, 300)
}

function triggerImmediateSearch(): void {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
    searchDebounceTimer = null
  }
  void loadAttendees()
}

async function presentBadgeResult(badge: DeskBadge): Promise<void> {
  if (requiresBadgePrinting.value && selectedEvent.value) {
    revokeActivePdf()
    activeBadge.value = badge
    activeBadgePdf.value = await generateDeskBadgePdf(badge, selectedEvent.value.title)
    badgeModalOpen.value = true
    return
  }

  const label = badge.badge_label || badge.ticket_type_name
  const sectionSuffix = badge.section ? ` · ${badge.section}` : ''
  const reprintSuffix = badge.reprint ? ' (Already checked in)' : ''
  bannerNotice.value = {
    title: badge.checked_in_at ? `Entry Approved — ${badge.attendee_name}` : `Ticket Issued — ${badge.attendee_name}`,
    detail: `${label}${sectionSuffix}${reprintSuffix}`,
  }
}

async function handlePrintOrCheckIn(attendee: DeskAttendee): Promise<void> {
  printingTicketId.value = attendee.ticket_id
  pageError.value = null
  bannerNotice.value = null
  try {
    const badge = await deskApi.printDeskBadge(attendee.ticket_id, true)
    await loadAttendees()
    await presentBadgeResult(badge)
  } catch (err) {
    pageError.value = extractApiErrorMessage(err, 'Failed to prepare attendee badge.')
  } finally {
    printingTicketId.value = null
  }
}

function openEditModal(attendee: DeskAttendee): void {
  editingAttendee.value = attendee
  editForm.attendee_name = attendee.attendee_name
  editForm.attendee_company = attendee.attendee_company ?? ''
  editForm.attendee_title = attendee.attendee_title ?? ''
  editError.value = null
  editModalOpen.value = true
}

function closeEditModal(): void {
  editModalOpen.value = false
  editingAttendee.value = null
  editError.value = null
}

async function submitEditAttendee(): Promise<void> {
  if (!editingAttendee.value) return
  const trimmedName = editForm.attendee_name.trim()
  if (!trimmedName) {
    editError.value = 'Attendee name is required.'
    return
  }

  editSubmitting.value = true
  editError.value = null
  try {
    await deskApi.updateDeskAttendee(editingAttendee.value.ticket_id, {
      attendee_name: trimmedName,
      attendee_company: editForm.attendee_company.trim() || null,
      attendee_title: editForm.attendee_title.trim() || null,
    })
    closeEditModal()
    bannerNotice.value = {
      title: 'Attendee Updated',
      detail: `Saved profile changes for ${trimmedName}.`,
    }
    await loadAttendees()
  } catch (err) {
    editError.value = extractApiErrorMessage(err, 'Failed to update attendee details.')
  } finally {
    editSubmitting.value = false
  }
}

function syncDefaultPaymentMethod(tierId: string): void {
  const tier = ticketTypes.value.find((t) => t.id === tierId)
  if (!tier) return
  if (tier.price_minor === 0) {
    walkInForm.payment_method = 'free'
  } else if (walkInForm.payment_method === 'free') {
    walkInForm.payment_method = 'cash'
  }
}

async function openWalkInModal(): Promise<void> {
  if (!allowWalkInSales.value || !selectedEventId.value) return
  walkInError.value = null
  walkInForm.attendee_name = ''
  walkInForm.attendee_email = ''
  walkInForm.attendee_company = ''
  walkInForm.attendee_title = ''
  walkInForm.mark_checked_in = true
  walkInIdempotencyKey.value = generateIdempotencyKey()

  await loadTicketTypes()
  const firstAvailable =
    ticketTypes.value.find((t) => t.is_active && t.remaining_quota > 0) ?? ticketTypes.value[0]
  walkInForm.ticket_type_id = firstAvailable?.id ?? ''
  syncDefaultPaymentMethod(walkInForm.ticket_type_id)
  walkInModalOpen.value = true
}

function closeWalkInModal(): void {
  walkInModalOpen.value = false
  walkInError.value = null
}

async function submitWalkInSale(): Promise<void> {
  if (!selectedEventId.value) return
  const name = walkInForm.attendee_name.trim()
  const email = walkInForm.attendee_email.trim()
  if (!walkInForm.ticket_type_id) {
    walkInError.value = 'Please select a ticket tier.'
    return
  }
  if (!name) {
    walkInError.value = 'Attendee name is required.'
    return
  }
  if (!email || !email.includes('@')) {
    walkInError.value = 'A valid attendee email is required.'
    return
  }

  const tier = selectedWalkInTier.value
  const paymentMethod: WalkInPaymentMethod =
    tier && tier.price_minor === 0 ? 'free' : walkInForm.payment_method

  walkInSubmitting.value = true
  walkInError.value = null
  bannerNotice.value = null
  try {
    const badge = await deskApi.createWalkInTicket({
      event_id: selectedEventId.value,
      ticket_type_id: walkInForm.ticket_type_id,
      attendee_name: name,
      attendee_email: email,
      attendee_company: collectCompanyInfo.value
        ? walkInForm.attendee_company.trim() || null
        : null,
      attendee_title: collectCompanyInfo.value ? walkInForm.attendee_title.trim() || null : null,
      payment_method: paymentMethod,
      mark_checked_in: walkInForm.mark_checked_in,
      idempotency_key: walkInIdempotencyKey.value || generateIdempotencyKey(),
    })

    closeWalkInModal()
    await Promise.all([loadAttendees(), loadTicketTypes()])
    await presentBadgeResult(badge)
  } catch (err) {
    walkInError.value = formatWalkInError(err)
  } finally {
    walkInSubmitting.value = false
  }
}

function closeBadgeModal(): void {
  badgeModalOpen.value = false
  activeBadge.value = null
  revokeActivePdf()
}

function handlePrintIframe(): void {
  const frameWin = badgeIframeRef.value?.contentWindow
  if (frameWin) {
    frameWin.focus()
    frameWin.print()
    return
  }
  if (activeBadgePdf.value) {
    window.open(activeBadgePdf.value.blobUrl, '_blank', 'noopener,noreferrer')
  }
}

function handleDownloadPdf(): void {
  if (activeBadgePdf.value) {
    triggerBadgeDownload(activeBadgePdf.value)
  }
}

watch(selectedEventId, () => {
  bannerNotice.value = null
  void Promise.all([loadAttendees(), loadTicketTypes()])
})

watch(statusFilter, () => {
  void loadAttendees()
})

watch(
  () => walkInForm.ticket_type_id,
  (tierId) => {
    syncDefaultPaymentMethod(tierId)
  },
)

onMounted(() => {
  void loadEvents()
})

onBeforeUnmount(() => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer)
  }
  revokeActivePdf()
})
</script>

<template>
  <div class="space-y-6">
    <!-- Header + Event Selector -->
    <div class="rounded-lg border border-slate-200 bg-white p-5">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
        <div>
          <h1 class="text-xl font-semibold tracking-tight text-slate-900">On-Site Desk</h1>
          <p class="mt-1 text-sm text-slate-500">
            Look up attendees, edit badge details, reprint A6 passes, and process box office walk-in sales.
          </p>
        </div>

        <div class="flex flex-col items-start gap-1 sm:items-end">
          <button
            type="button"
            :disabled="!selectedEvent || !allowWalkInSales"
            :title="
              allowWalkInSales
                ? 'Issue a new walk-in ticket at the box office'
                : 'Walk-in sales disabled for this event'
            "
            class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3.5 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:bg-slate-300 disabled:text-slate-600"
            @click="openWalkInModal"
          >
            <Plus class="h-4 w-4" />
            <span>Walk-in Sale</span>
          </button>
          <p v-if="selectedEvent && !allowWalkInSales" class="text-xs text-slate-500">
            Walk-in sales disabled for this event
          </p>
        </div>
      </div>

      <div class="mt-4 flex flex-col gap-3 border-t border-slate-100 pt-4 sm:flex-row sm:items-center sm:justify-between">
        <div class="flex items-center gap-2.5">
          <label for="desk-event-select" class="text-xs font-medium uppercase tracking-wider text-slate-500">
            Active Event
          </label>
          <select
            id="desk-event-select"
            v-model="selectedEventId"
            :disabled="loadingEvents || isScopedKiosk || events.length === 0"
            class="min-w-[240px] rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium text-slate-900 focus:border-slate-900 focus:outline-none disabled:bg-slate-50 disabled:text-slate-600"
          >
            <option v-if="events.length === 0" value="">No published events</option>
            <option v-for="ev in events" :key="ev.id" :value="ev.id">
              {{ ev.title }} ({{ ev.event_type }})
            </option>
          </select>
        </div>

        <!-- Event capability pills -->
        <div v-if="selectedEvent" class="flex flex-wrap items-center gap-1.5 text-xs">
          <span
            :class="[
              'inline-flex items-center rounded-md border px-2 py-0.5 font-medium',
              requiresBadgePrinting
                ? 'border-slate-300 bg-slate-100 text-slate-800'
                : 'border-sky-200 bg-sky-50 text-sky-700',
            ]"
          >
            {{ requiresBadgePrinting ? 'Badge Printing' : 'Fast QR Entry' }}
          </span>
          <span
            :class="[
              'inline-flex items-center rounded-md border px-2 py-0.5 font-medium',
              allowWalkInSales
                ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
                : 'border-slate-200 bg-slate-50 text-slate-500',
            ]"
          >
            {{ allowWalkInSales ? 'Walk-in Sales Enabled' : 'Walk-in Sales Disabled' }}
          </span>
          <span
            :class="[
              'inline-flex items-center rounded-md border px-2 py-0.5 font-medium',
              collectCompanyInfo
                ? 'border-indigo-200 bg-indigo-50 text-indigo-700'
                : 'border-slate-200 bg-slate-50 text-slate-500',
            ]"
          >
            {{ collectCompanyInfo ? 'Company Info' : 'Standard Profile' }}
          </span>
        </div>
      </div>
    </div>

    <!-- Error / Success Banners -->
    <div
      v-if="pageError"
      role="alert"
      class="rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ pageError }}
    </div>

    <div
      v-if="bannerNotice"
      role="status"
      class="flex items-start justify-between gap-3 rounded-md border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900"
    >
      <div class="flex items-start gap-2.5">
        <CheckCircle2 class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
        <div>
          <p class="font-semibold">{{ bannerNotice.title }}</p>
          <p class="text-xs text-emerald-800">{{ bannerNotice.detail }}</p>
        </div>
      </div>
      <button
        type="button"
        class="text-xs font-medium text-emerald-700 hover:text-emerald-900"
        @click="bannerNotice = null"
      >
        Dismiss
      </button>
    </div>

    <!-- Search & Filter Bar -->
    <div class="rounded-lg border border-slate-200 bg-white">
      <div class="flex flex-col gap-3 border-b border-slate-200 p-4 sm:flex-row sm:items-center">
        <form class="relative flex-1" @submit.prevent="triggerImmediateSearch">
          <Search
            class="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-400"
          />
          <input
            v-model="searchQuery"
            type="search"
            placeholder="Search attendee by name, email, or company..."
            aria-label="Search attendees"
            class="w-full rounded-md border border-slate-300 bg-white py-2 pl-9 pr-3 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
            @input="scheduleAttendeeSearch"
          />
        </form>

        <div class="flex items-center gap-2">
          <select
            v-model="statusFilter"
            aria-label="Filter by ticket status"
            class="rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-800 focus:border-slate-900 focus:outline-none"
          >
            <option value="all">All Statuses</option>
            <option value="issued">Issued</option>
            <option value="checked_in">Checked In</option>
            <option value="cancelled">Cancelled</option>
          </select>

          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="triggerImmediateSearch"
          >
            <RefreshCw :class="['h-4 w-4', loadingAttendees ? 'animate-spin' : '']" />
            <span>Refresh</span>
          </button>
        </div>
      </div>

      <!-- Attendees Table -->
      <div v-if="loadingAttendees && attendees.length === 0" class="p-8 text-center text-sm text-slate-500">
        Loading attendees...
      </div>

      <div v-else-if="attendees.length === 0" class="p-8 text-center text-sm text-slate-500">
        No attendees match the current filters.
      </div>

      <div v-else class="overflow-x-auto">
        <table class="min-w-full divide-y divide-slate-200 text-left text-sm">
          <thead class="bg-slate-50 text-xs font-semibold uppercase tracking-wider text-slate-500">
            <tr>
              <th scope="col" class="px-4 py-3">Attendee</th>
              <th scope="col" class="px-4 py-3">Email</th>
              <th scope="col" class="px-4 py-3">Ticket Segment</th>
              <th scope="col" class="px-4 py-3">Status</th>
              <th scope="col" class="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 bg-white">
            <tr v-for="attendee in attendees" :key="attendee.ticket_id" class="hover:bg-slate-50/70">
              <td class="px-4 py-3 align-top">
                <div class="flex items-center gap-2">
                  <span class="font-medium text-slate-900">{{ attendee.attendee_name }}</span>
                  <span
                    class="inline-flex items-center rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 text-[11px] font-medium text-slate-600"
                  >
                    {{ paymentChannelLabel(attendee.payment_channel) }}
                  </span>
                </div>
                <p
                  v-if="attendee.attendee_company || attendee.attendee_title"
                  class="mt-0.5 text-xs text-slate-500"
                >
                  <span v-if="attendee.attendee_company" class="font-medium text-slate-700">
                    {{ attendee.attendee_company }}
                  </span>
                  <span v-if="attendee.attendee_company && attendee.attendee_title"> · </span>
                  <span v-if="attendee.attendee_title">{{ attendee.attendee_title }}</span>
                </p>
              </td>

              <td class="px-4 py-3 align-top text-slate-600">
                {{ attendee.attendee_email }}
              </td>

              <td class="px-4 py-3 align-top">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    class="inline-flex items-center rounded bg-slate-900 px-2 py-0.5 text-xs font-semibold uppercase tracking-wide text-white"
                  >
                    {{ attendee.badge_label || attendee.ticket_type_name }}
                  </span>
                  <span
                    v-if="attendee.section"
                    class="inline-flex items-center rounded border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700"
                  >
                    {{ attendee.section }}
                  </span>
                </div>
                <p
                  v-if="attendee.badge_label && attendee.badge_label !== attendee.ticket_type_name"
                  class="mt-1 text-xs text-slate-500"
                >
                  {{ attendee.ticket_type_name }}
                </p>
              </td>

              <td class="px-4 py-3 align-top">
                <StatusBadge :status="attendee.status" />
                <p v-if="attendee.checked_in_at" class="mt-1 text-xs text-slate-500">
                  {{ formatDateTime(attendee.checked_in_at) }}
                </p>
              </td>

              <td class="px-4 py-3 align-top text-right">
                <div class="inline-flex items-center justify-end gap-2">
                  <button
                    type="button"
                    :disabled="attendee.status === 'cancelled'"
                    class="inline-flex items-center gap-1 rounded-md border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-40"
                    @click="openEditModal(attendee)"
                  >
                    <Pencil class="h-3.5 w-3.5" />
                    <span>Edit</span>
                  </button>

                  <button
                    type="button"
                    :disabled="
                      attendee.status === 'cancelled' ||
                      attendee.status === 'pending_payment' ||
                      printingTicketId === attendee.ticket_id
                    "
                    class="inline-flex items-center gap-1 rounded-md bg-slate-900 px-2.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:bg-slate-300 disabled:text-slate-600"
                    @click="handlePrintOrCheckIn(attendee)"
                  >
                    <Printer v-if="requiresBadgePrinting" class="h-3.5 w-3.5" />
                    <CheckCircle2 v-else class="h-3.5 w-3.5" />
                    <span v-if="printingTicketId === attendee.ticket_id">Working...</span>
                    <span v-else-if="attendee.status === 'checked_in'">
                      {{ requiresBadgePrinting ? 'Reprint Badge' : 'Checked In' }}
                    </span>
                    <span v-else>
                      {{ requiresBadgePrinting ? 'Print Badge' : 'Check In' }}
                    </span>
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <!-- Edit Attendee Modal -->
    <BaseModal :open="editModalOpen" title="Edit Attendee Details" @close="closeEditModal">
      <form class="space-y-4" @submit.prevent="submitEditAttendee">
        <div
          v-if="editError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ editError }}
        </div>

        <div>
          <label for="edit-attendee-name" class="block text-xs font-medium text-slate-700">
            Attendee Name <span class="text-rose-600">*</span>
          </label>
          <input
            id="edit-attendee-name"
            v-model="editForm.attendee_name"
            type="text"
            required
            maxlength="160"
            class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label for="edit-attendee-company" class="block text-xs font-medium text-slate-700">
            Company / Organization
          </label>
          <input
            id="edit-attendee-company"
            v-model="editForm.attendee_company"
            type="text"
            maxlength="150"
            placeholder="e.g. Acme Robotics"
            class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label for="edit-attendee-title" class="block text-xs font-medium text-slate-700">
            Job Title
          </label>
          <input
            id="edit-attendee-title"
            v-model="editForm.attendee_title"
            type="text"
            maxlength="120"
            placeholder="e.g. VP of Engineering"
            class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div class="flex items-center justify-end gap-2 border-t border-slate-100 pt-4">
          <button
            type="button"
            class="rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="closeEditModal"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="editSubmitting"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          >
            {{ editSubmitting ? 'Saving...' : 'Save Changes' }}
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- Walk-in Sale Modal -->
    <BaseModal :open="walkInModalOpen" title="Box Office Walk-in Sale" @close="closeWalkInModal">
      <form class="space-y-4" @submit.prevent="submitWalkInSale">
        <div
          v-if="walkInError"
          role="alert"
          class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
        >
          {{ walkInError }}
        </div>

        <div>
          <label for="walkin-tier" class="block text-xs font-medium text-slate-700">
            Ticket Tier <span class="text-rose-600">*</span>
          </label>
          <select
            id="walkin-tier"
            v-model="walkInForm.ticket_type_id"
            required
            :disabled="loadingTiers || ticketTypes.length === 0"
            class="mt-1 w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          >
            <option v-if="ticketTypes.length === 0" value="">No active ticket tiers available</option>
            <option
              v-for="tier in ticketTypes"
              :key="tier.id"
              :value="tier.id"
              :disabled="!tier.is_active || tier.remaining_quota <= 0"
            >
              {{ tier.name }} — {{ formatMoney(tier.price_minor, tier.currency) }} ({{ tier.remaining_quota }} left)
            </option>
          </select>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label for="walkin-name" class="block text-xs font-medium text-slate-700">
              Attendee Name <span class="text-rose-600">*</span>
            </label>
            <input
              id="walkin-name"
              v-model="walkInForm.attendee_name"
              type="text"
              required
              maxlength="160"
              placeholder="Full name"
              class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>

          <div>
            <label for="walkin-email" class="block text-xs font-medium text-slate-700">
              Attendee Email <span class="text-rose-600">*</span>
            </label>
            <input
              id="walkin-email"
              v-model="walkInForm.attendee_email"
              type="email"
              required
              maxlength="255"
              placeholder="visitor@company.com"
              class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div v-if="collectCompanyInfo" class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label for="walkin-company" class="block text-xs font-medium text-slate-700">
              Company / Organization
            </label>
            <input
              id="walkin-company"
              v-model="walkInForm.attendee_company"
              type="text"
              maxlength="150"
              placeholder="e.g. Nova Robotics"
              class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>

          <div>
            <label for="walkin-title" class="block text-xs font-medium text-slate-700">
              Job Title
            </label>
            <input
              id="walkin-title"
              v-model="walkInForm.attendee_title"
              type="text"
              maxlength="120"
              placeholder="e.g. Solutions Architect"
              class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <!-- Payment Method -->
        <div>
          <span class="block text-xs font-medium text-slate-700">Payment Method</span>
          <div v-if="isSelectedTierPaid" class="mt-1.5 grid grid-cols-2 gap-2">
            <label
              :class="[
                'flex cursor-pointer items-center justify-center gap-2 rounded-md border px-3 py-2 text-sm font-medium',
                walkInForm.payment_method === 'cash'
                  ? 'border-slate-900 bg-slate-900 text-white'
                  : 'border-slate-300 bg-white text-slate-700 hover:bg-slate-50',
              ]"
            >
              <input
                v-model="walkInForm.payment_method"
                type="radio"
                name="walkin_payment_method"
                value="cash"
                class="sr-only"
              />
              <span>Cash</span>
            </label>

            <label
              :class="[
                'flex cursor-pointer items-center justify-center gap-2 rounded-md border px-3 py-2 text-sm font-medium',
                walkInForm.payment_method === 'pos'
                  ? 'border-slate-900 bg-slate-900 text-white'
                  : 'border-slate-300 bg-white text-slate-700 hover:bg-slate-50',
              ]"
            >
              <input
                v-model="walkInForm.payment_method"
                type="radio"
                name="walkin_payment_method"
                value="pos"
                class="sr-only"
              />
              <span>POS Terminal</span>
            </label>
          </div>
          <div
            v-else
            class="mt-1.5 flex items-center justify-between rounded-md border border-slate-200 bg-slate-50 px-3 py-2 text-sm text-slate-700"
          >
            <span class="font-medium">Free Admission</span>
            <span class="text-xs text-slate-500">Auto-selected for 0-price tier</span>
          </div>
        </div>

        <label class="flex items-center gap-2.5 text-sm text-slate-700">
          <input
            v-model="walkInForm.mark_checked_in"
            type="checkbox"
            class="h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
          />
          <span>Check in immediately</span>
        </label>

        <div class="flex items-center justify-end gap-2 border-t border-slate-100 pt-4">
          <button
            type="button"
            class="rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="closeWalkInModal"
          >
            Cancel
          </button>
          <button
            type="submit"
            :disabled="walkInSubmitting || !walkInForm.ticket_type_id"
            class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          >
            <TicketIcon class="h-4 w-4" />
            <span>{{ walkInSubmitting ? 'Issuing...' : 'Issue Walk-in Ticket' }}</span>
          </button>
        </div>
      </form>
    </BaseModal>

    <!-- A6 Badge PDF Preview Modal -->
    <BaseModal
      :open="badgeModalOpen"
      :title="activeBadge?.reprint ? 'A6 Visitor Badge (Reprint)' : 'A6 Visitor Badge Ready'"
      max-width-class="max-w-2xl"
      @close="closeBadgeModal"
    >
      <div v-if="activeBadge && activeBadgePdf" class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2 rounded-md border border-slate-200 bg-slate-50 px-3.5 py-2.5">
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-sm font-semibold text-slate-900">{{ activeBadge.attendee_name }}</span>
              <span
                class="rounded bg-slate-900 px-2 py-0.5 text-xs font-semibold uppercase tracking-wide text-white"
              >
                {{ activeBadge.badge_label || activeBadge.ticket_type_name }}
              </span>
              <span
                v-if="activeBadge.section"
                class="rounded border border-slate-300 bg-white px-2 py-0.5 text-xs font-medium text-slate-700"
              >
                {{ activeBadge.section }}
              </span>
              <span
                v-if="activeBadge.reprint"
                class="rounded border border-amber-300 bg-amber-50 px-2 py-0.5 text-xs font-medium text-amber-800"
              >
                Reprint
              </span>
            </div>
            <p
              v-if="activeBadge.attendee_company || activeBadge.attendee_title"
              class="mt-1 text-xs text-slate-600"
            >
              <span v-if="activeBadge.attendee_company" class="font-medium text-slate-800">
                {{ activeBadge.attendee_company }}
              </span>
              <span v-if="activeBadge.attendee_company && activeBadge.attendee_title"> · </span>
              <span v-if="activeBadge.attendee_title">{{ activeBadge.attendee_title }}</span>
            </p>
          </div>

          <span class="text-xs font-medium text-slate-500">
            Channel: {{ paymentChannelLabel(activeBadge.payment_channel) }}
          </span>
        </div>

        <iframe
          ref="badgeIframeRef"
          :src="activeBadgePdf.blobUrl"
          title="A6 Visitor Badge PDF Preview"
          class="h-[460px] w-full rounded-md border border-slate-200 bg-slate-100"
        />

        <div class="flex items-center justify-end gap-2 border-t border-slate-100 pt-3">
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
            @click="handleDownloadPdf"
          >
            <Download class="h-4 w-4" />
            <span>Download PDF</span>
          </button>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
            @click="handlePrintIframe"
          >
            <Printer class="h-4 w-4" />
            <span>Print Badge</span>
          </button>
        </div>
      </div>
    </BaseModal>
  </div>
</template>
