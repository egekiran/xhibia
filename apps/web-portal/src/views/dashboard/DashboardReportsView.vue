<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Bell,
  CheckCircle2,
  Download,
  RefreshCw,
  Ticket as TicketIcon,
  Wallet,
} from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi, ticketingApi } from '@/api/services'
import { useAuthStore } from '@/stores/auth'
import type {
  AttendeeExportFilters,
  EventItem,
  EventSummaryReport,
  PaymentChannel,
} from '@/types/api'
import { formatEventTypeLabel } from '@/utils/eventTypes'
import { formatCurrency } from '@/utils/format'

const auth = useAuthStore()
const { t } = useI18n()

const events = ref<EventItem[]>([])
const loadingEvents = ref(true)
const selectedEventId = ref('')

const summary = ref<EventSummaryReport | null>(null)
const loadingSummary = ref(false)
const pageError = ref<string | null>(null)
const exportNotice = ref<string | null>(null)
const exportError = ref<string | null>(null)
const exporting = ref(false)

const exportFilters = reactive<{
  status: '' | 'issued' | 'checked_in' | 'cancelled'
  ticket_type_id: string
  payment_channel: '' | PaymentChannel
  q: string
}>({
  status: '',
  ticket_type_id: '',
  payment_channel: '',
  q: '',
})

const isScopedOrganizer = computed(
  () => auth.role === 'organizer' && Boolean(auth.user?.event_id),
)

const selectedEvent = computed<EventItem | null>(
  () => events.value.find((ev) => ev.id === selectedEventId.value) ?? null,
)

function channelLabel(channel: PaymentChannel): string {
  switch (channel) {
    case 'cash':
      return t('dashboardReports.channels.cash')
    case 'pos':
      return t('dashboardReports.channels.pos')
    case 'free':
      return t('dashboardReports.channels.free')
    default:
      return t('dashboardReports.channels.online')
  }
}

function tierFillPercent(sold: number, quota: number): number {
  if (quota <= 0) return 0
  return Math.min(100, Math.round((sold / quota) * 100))
}

function formatRate(rate: number): string {
  return Number.isInteger(rate) ? String(rate) : rate.toFixed(1)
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
    pageError.value = extractApiErrorMessage(err, t('dashboardReports.feedback.loadEventsFailed'))
  } finally {
    loadingEvents.value = false
  }
}

async function loadSummary(): Promise<void> {
  if (!selectedEventId.value) {
    summary.value = null
    return
  }
  loadingSummary.value = true
  pageError.value = null
  try {
    summary.value = await ticketingApi.getEventSummary(selectedEventId.value)
  } catch (err) {
    pageError.value = extractApiErrorMessage(err, t('dashboardReports.feedback.loadSummaryFailed'))
    summary.value = null
  } finally {
    loadingSummary.value = false
  }
}

async function handleExportCsv(): Promise<void> {
  if (!selectedEventId.value || exporting.value) return
  exporting.value = true
  exportError.value = null
  exportNotice.value = null

  const filters: AttendeeExportFilters = {}
  if (exportFilters.status) filters.status = exportFilters.status
  if (exportFilters.ticket_type_id) filters.ticket_type_id = exportFilters.ticket_type_id
  if (exportFilters.payment_channel) filters.payment_channel = exportFilters.payment_channel
  if (exportFilters.q.trim()) filters.q = exportFilters.q.trim()

  try {
    const blob = await ticketingApi.exportEventAttendeesCsv(selectedEventId.value, filters)
    const blobUrl = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = blobUrl
    const fileKey = selectedEvent.value?.slug || selectedEventId.value
    link.download = `attendees-${fileKey}.csv`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    URL.revokeObjectURL(blobUrl)
    exportNotice.value = t('dashboardReports.feedback.exportReady')
  } catch (err) {
    exportError.value = extractApiErrorMessage(err, t('dashboardReports.feedback.exportFailed'))
  } finally {
    exporting.value = false
  }
}

watch(selectedEventId, () => {
  exportFilters.ticket_type_id = ''
  exportNotice.value = null
  exportError.value = null
  void loadSummary()
})

onMounted(() => {
  void loadEvents()
})
</script>

<template>
  <div class="space-y-6">
    <!-- Header + Event Selector -->
    <div class="rounded-lg border border-slate-200 bg-white p-5">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
        <div>
          <h1 class="text-xl font-semibold tracking-tight text-slate-900">
            {{ t('dashboardReports.title') }}
          </h1>
          <p class="mt-1 text-sm text-slate-500">
            {{ t('dashboardReports.subtitle') }}
          </p>
        </div>

        <button
          type="button"
          :disabled="!selectedEventId || loadingSummary"
          class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
          @click="loadSummary"
        >
          <RefreshCw :class="['h-4 w-4', loadingSummary ? 'animate-spin' : '']" />
          <span>{{ t('common.refresh') }}</span>
        </button>
      </div>

      <div class="mt-4 flex flex-wrap items-center gap-2.5 border-t border-slate-100 pt-4">
        <label for="reports-event-select" class="text-xs font-medium text-slate-600">
          {{ t('dashboardReports.activeEvent') }}
        </label>
        <select
          id="reports-event-select"
          v-model="selectedEventId"
          :disabled="loadingEvents || isScopedOrganizer || events.length === 0"
          class="min-w-[260px] rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm font-medium text-slate-900 focus:border-slate-900 focus:outline-none disabled:bg-slate-50 disabled:text-slate-600"
        >
          <option v-if="events.length === 0" value="">
            {{ t('dashboardReports.noPublishedEvents') }}
          </option>
          <option v-for="ev in events" :key="ev.id" :value="ev.id">
            {{ ev.title }} ({{ formatEventTypeLabel(ev.event_type) }})
          </option>
        </select>
      </div>
    </div>

    <!-- Error Banner -->
    <div
      v-if="pageError"
      role="alert"
      class="rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ pageError }}
    </div>

    <!-- Loading Skeleton -->
    <div v-if="loadingSummary && !summary" class="space-y-4">
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div
          v-for="n in 4"
          :key="n"
          class="h-28 animate-pulse rounded-lg border border-slate-200 bg-white"
        />
      </div>
      <div class="h-56 animate-pulse rounded-lg border border-slate-200 bg-white" />
    </div>

    <template v-else-if="summary">
      <!-- 4 Clean KPI Cards -->
      <div class="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <div class="rounded-lg border border-slate-200 bg-white p-4">
          <div class="flex items-center justify-between text-slate-500">
            <span class="text-xs font-medium">{{ t('dashboardReports.kpiActiveTickets') }}</span>
            <TicketIcon class="h-4 w-4 text-slate-400" />
          </div>
          <p class="mt-2 text-2xl font-semibold tracking-tight text-slate-900">
            {{ summary.total_active_tickets }}
          </p>
          <p class="mt-1 text-xs text-slate-500">
            {{ t('dashboardReports.kpiCancelledSubtitle', { count: summary.total_cancelled }) }}
          </p>
        </div>

        <div class="rounded-lg border border-slate-200 bg-white p-4">
          <div class="flex items-center justify-between text-slate-500">
            <span class="text-xs font-medium">{{ t('dashboardReports.kpiCheckedIn') }}</span>
            <CheckCircle2 class="h-4 w-4 text-slate-400" />
          </div>
          <p class="mt-2 text-2xl font-semibold tracking-tight text-slate-900">
            {{ summary.total_checked_in }}
          </p>
          <p class="mt-1 text-xs text-slate-500">
            {{
              t('dashboardReports.kpiCheckInRateSubtitle', {
                rate: formatRate(summary.check_in_rate),
              })
            }}
          </p>
        </div>

        <div class="rounded-lg border border-slate-200 bg-white p-4">
          <div class="flex items-center justify-between text-slate-500">
            <span class="text-xs font-medium">{{ t('dashboardReports.kpiNetRevenue') }}</span>
            <Wallet class="h-4 w-4 text-slate-400" />
          </div>
          <p class="mt-2 text-2xl font-semibold tracking-tight text-slate-900">
            {{ formatCurrency(summary.net_revenue_minor, summary.currency) }}
          </p>
          <p class="mt-1 text-xs text-slate-500">
            {{
              t('dashboardReports.kpiDiscountsSubtitle', {
                amount: formatCurrency(summary.total_discount_minor, summary.currency),
              })
            }}
          </p>
        </div>

        <div class="rounded-lg border border-slate-200 bg-white p-4">
          <div class="flex items-center justify-between text-slate-500">
            <span class="text-xs font-medium">{{ t('dashboardReports.kpiWaitlistWaiting') }}</span>
            <Bell class="h-4 w-4 text-slate-400" />
          </div>
          <p class="mt-2 text-2xl font-semibold tracking-tight text-slate-900">
            {{ summary.waitlist_waiting_count }}
          </p>
          <p class="mt-1 text-xs text-slate-500">
            {{ t('dashboardReports.kpiWaitlistSubtitle') }}
          </p>
        </div>
      </div>

      <!-- Ticket Tier Breakdown Table -->
      <section class="rounded-lg border border-slate-200 bg-white">
        <div class="border-b border-slate-200 px-5 py-4">
          <h2 class="text-base font-semibold text-slate-900">
            {{ t('dashboardReports.tierBreakdownTitle') }}
          </h2>
          <p class="mt-0.5 text-xs text-slate-500">
            {{ t('dashboardReports.tierBreakdownSubtitle') }}
          </p>
        </div>

        <div v-if="summary.tiers.length === 0" class="px-5 py-8 text-center text-sm text-slate-500">
          {{ t('dashboardReports.noTiers') }}
        </div>

        <div v-else class="overflow-x-auto">
          <table
            :aria-label="t('dashboardReports.tierTableAria')"
            class="min-w-full divide-y divide-slate-200 text-left text-sm"
          >
            <thead class="bg-slate-50 text-xs font-semibold text-slate-600">
              <tr>
                <th scope="col" class="px-4 py-3">{{ t('dashboardReports.colTierName') }}</th>
                <th scope="col" class="px-4 py-3">{{ t('dashboardReports.colBadgeSection') }}</th>
                <th scope="col" class="px-4 py-3">{{ t('dashboardReports.colSoldQuota') }}</th>
                <th scope="col" class="px-4 py-3 text-right">
                  {{ t('dashboardReports.colCheckedIn') }}
                </th>
                <th scope="col" class="px-4 py-3 text-right">
                  {{ t('dashboardReports.colNetRevenue') }}
                </th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-100 bg-white">
              <tr v-for="tier in summary.tiers" :key="tier.ticket_type_id">
                <td class="px-4 py-3 font-medium text-slate-900">
                  {{ tier.name }}
                </td>
                <td class="px-4 py-3">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span
                      class="rounded bg-slate-900 px-2 py-0.5 text-xs font-medium text-white"
                    >
                      {{ tier.badge_label || tier.name }}
                    </span>
                    <span
                      v-if="tier.section"
                      class="rounded border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs text-slate-700"
                    >
                      {{ tier.section }}
                    </span>
                  </div>
                </td>
                <td class="px-4 py-3">
                  <div class="min-w-[140px]">
                    <div class="flex items-center justify-between text-xs text-slate-700">
                      <span class="font-medium">{{ tier.sold_count }} / {{ tier.quota }}</span>
                      <span class="text-slate-500">
                        {{ tierFillPercent(tier.sold_count, tier.quota) }}%
                      </span>
                    </div>
                    <div class="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-slate-100">
                      <div
                        class="h-full rounded-full bg-slate-900 transition-all"
                        :style="{ width: `${tierFillPercent(tier.sold_count, tier.quota)}%` }"
                      />
                    </div>
                  </div>
                </td>
                <td class="px-4 py-3 text-right text-slate-700">
                  {{ tier.checked_in_count }}
                </td>
                <td class="px-4 py-3 text-right font-medium text-slate-900">
                  {{ formatCurrency(tier.net_revenue_minor, tier.currency) }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </section>

      <!-- Bottom Grid: Payment Channels + Attendee CSV Export -->
      <div class="grid gap-6 lg:grid-cols-2">
        <!-- Payment Channel Breakdown Card -->
        <section class="rounded-lg border border-slate-200 bg-white">
          <div class="border-b border-slate-200 px-5 py-4">
            <h2 class="text-base font-semibold text-slate-900">
              {{ t('dashboardReports.channelBreakdownTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-500">
              {{ t('dashboardReports.channelBreakdownSubtitle') }}
            </p>
          </div>

          <div class="overflow-x-auto">
            <table class="min-w-full divide-y divide-slate-100 text-left text-sm">
              <thead class="bg-slate-50 text-xs font-semibold text-slate-600">
                <tr>
                  <th scope="col" class="px-5 py-2.5">{{ t('dashboardReports.colChannel') }}</th>
                  <th scope="col" class="px-5 py-2.5 text-right">
                    {{ t('dashboardReports.colTickets') }}
                  </th>
                  <th scope="col" class="px-5 py-2.5 text-right">
                    {{ t('dashboardReports.colNetRevenue') }}
                  </th>
                </tr>
              </thead>
              <tbody class="divide-y divide-slate-100 bg-white">
                <tr v-for="ch in summary.payment_channels" :key="ch.channel">
                  <td class="px-5 py-3 font-medium text-slate-900">
                    {{ channelLabel(ch.channel) }}
                  </td>
                  <td class="px-5 py-3 text-right text-slate-700">{{ ch.count }}</td>
                  <td class="px-5 py-3 text-right font-medium text-slate-900">
                    {{ formatCurrency(ch.net_revenue_minor, summary.currency) }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <!-- Attendee CSV Export Panel -->
        <section class="rounded-lg border border-slate-200 bg-white p-5">
          <div>
            <h2 class="text-base font-semibold text-slate-900">
              {{ t('dashboardReports.exportTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-500">
              {{ t('dashboardReports.exportSubtitle') }}
            </p>
          </div>

          <div
            v-if="exportError"
            role="alert"
            class="mt-4 rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
          >
            {{ exportError }}
          </div>

          <div
            v-if="exportNotice"
            role="status"
            class="mt-4 flex items-center justify-between gap-2 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-800"
          >
            <span>{{ exportNotice }}</span>
            <button
              type="button"
              class="font-medium text-emerald-700 hover:text-emerald-900 cursor-pointer"
              @click="exportNotice = null"
            >
              {{ t('common.dismiss') }}
            </button>
          </div>

          <form class="mt-4 space-y-3" @submit.prevent="handleExportCsv">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label
                  for="export-filter-status"
                  class="block text-xs font-medium text-slate-700"
                >
                  {{ t('dashboardReports.filterStatus') }}
                </label>
                <select
                  id="export-filter-status"
                  v-model="exportFilters.status"
                  class="mt-1 w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                >
                  <option value="">{{ t('common.allStatuses') }}</option>
                  <option value="issued">{{ t('status.issued') }}</option>
                  <option value="checked_in">{{ t('status.checked_in') }}</option>
                  <option value="cancelled">{{ t('status.cancelled') }}</option>
                </select>
              </div>

              <div>
                <label
                  for="export-filter-channel"
                  class="block text-xs font-medium text-slate-700"
                >
                  {{ t('dashboardReports.filterChannel') }}
                </label>
                <select
                  id="export-filter-channel"
                  v-model="exportFilters.payment_channel"
                  class="mt-1 w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                >
                  <option value="">{{ t('dashboardReports.allChannels') }}</option>
                  <option value="online">{{ t('dashboardReports.channels.online') }}</option>
                  <option value="cash">{{ t('dashboardReports.channels.cash') }}</option>
                  <option value="pos">{{ t('dashboardReports.channels.pos') }}</option>
                  <option value="free">{{ t('dashboardReports.channels.free') }}</option>
                </select>
              </div>
            </div>

            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label
                  for="export-filter-tier"
                  class="block text-xs font-medium text-slate-700"
                >
                  {{ t('dashboardReports.filterTier') }}
                </label>
                <select
                  id="export-filter-tier"
                  v-model="exportFilters.ticket_type_id"
                  class="mt-1 w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                >
                  <option value="">{{ t('dashboardReports.allTiers') }}</option>
                  <option
                    v-for="tier in summary.tiers"
                    :key="tier.ticket_type_id"
                    :value="tier.ticket_type_id"
                  >
                    {{ tier.name }}
                  </option>
                </select>
              </div>

              <div>
                <label
                  for="export-filter-query"
                  class="block text-xs font-medium text-slate-700"
                >
                  {{ t('dashboardReports.filterSearch') }}
                </label>
                <input
                  id="export-filter-query"
                  v-model="exportFilters.q"
                  type="search"
                  :placeholder="t('dashboardReports.filterSearchPlaceholder')"
                  class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
                />
              </div>
            </div>

            <div class="pt-2">
              <button
                type="submit"
                :disabled="exporting || !selectedEventId"
                class="inline-flex items-center gap-2 rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-50 cursor-pointer"
              >
                <Download class="h-4 w-4" />
                <span>
                  {{
                    exporting
                      ? t('dashboardReports.exporting')
                      : t('dashboardReports.exportButton')
                  }}
                </span>
              </button>
            </div>
          </form>
        </section>
      </div>
    </template>
  </div>
</template>
