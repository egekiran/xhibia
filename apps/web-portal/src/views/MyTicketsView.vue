<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Bell, CheckCircle2, QrCode, Ticket as TicketIcon, XCircle } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import CancelTicketModal from '@/components/CancelTicketModal.vue'
import QrCodeCanvas from '@/components/QrCodeCanvas.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import type { CancelTicketResult, Ticket, WaitlistEntry } from '@/types/api'
import { formatDateTime, formatMoney } from '@/utils/format'

const { t } = useI18n()

const tickets = ref<Ticket[]>([])
const waitlistEntries = ref<WaitlistEntry[]>([])
const leavingWaitlistTierId = ref<string | null>(null)
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const notice = ref<{ title: string; detail: string } | null>(null)
const selectedTicket = ref<Ticket | null>(null)
const cancellingTicket = ref<Ticket | null>(null)

async function loadTickets(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    const [loadedTickets, loadedWaitlist] = await Promise.all([
      ticketingApi.listMyTickets(),
      ticketingApi.listMyWaitlist().catch(() => [] as WaitlistEntry[]),
    ])
    tickets.value = loadedTickets
    waitlistEntries.value = loadedWaitlist
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('myTickets.loadError'))
  } finally {
    loading.value = false
  }
}

async function handleLeaveWaitlist(entry: WaitlistEntry): Promise<void> {
  if (leavingWaitlistTierId.value) return
  leavingWaitlistTierId.value = entry.ticket_type_id
  errorMessage.value = null
  try {
    await ticketingApi.leaveWaitlist(entry.ticket_type_id)
    notice.value = {
      title: t('myTickets.waitlistLeftTitle'),
      detail: t('myTickets.waitlistLeftDetail', {
        tier: entry.ticket_type_name || t('myTickets.eventPass'),
      }),
    }
    await loadTickets()
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('myTickets.waitlistLeaveError'))
  } finally {
    leavingWaitlistTierId.value = null
  }
}

async function handleTicketCancelled(result: CancelTicketResult): Promise<void> {
  const detail =
    result.refunded_amount_minor > 0 && result.refund_id
      ? t('myTickets.cancelSuccessRefundDetail', {
          amount: formatMoney(result.refunded_amount_minor, result.currency || 'TRY'),
          refundId: result.refund_id,
        })
      : t('myTickets.cancelSuccessDetail')

  notice.value = {
    title: t('myTickets.cancelSuccessTitle'),
    detail,
  }
  await loadTickets()
}

onMounted(loadTickets)
</script>

<template>
  <main class="mx-auto max-w-5xl px-4 py-8 sm:px-6">
    <div class="border-b border-slate-200 pb-5">
      <h1 class="text-2xl font-semibold tracking-tight text-slate-900">{{ t('myTickets.title') }}</h1>
      <p class="mt-1 text-sm text-slate-500">
        {{ t('myTickets.subtitle') }}
      </p>
    </div>

    <div
      v-if="notice"
      role="status"
      class="mt-6 flex items-start justify-between gap-3 rounded-md border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900"
    >
      <div class="flex items-start gap-2.5">
        <CheckCircle2 class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600" />
        <div>
          <p class="font-semibold">{{ notice.title }}</p>
          <p class="text-xs text-emerald-800">{{ notice.detail }}</p>
        </div>
      </div>
      <button
        type="button"
        class="text-xs font-medium text-emerald-700 hover:text-emerald-900 cursor-pointer"
        @click="notice = null"
      >
        {{ t('common.dismiss') }}
      </button>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="mt-6 rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div v-else-if="loading" class="mt-6 space-y-3">
      <div v-for="n in 3" :key="n" class="h-24 animate-pulse rounded-lg border border-slate-200 bg-white" />
    </div>

    <div
      v-else-if="tickets.length === 0"
      class="mt-8 rounded-lg border border-slate-200 bg-white px-6 py-12 text-center"
    >
      <TicketIcon class="mx-auto h-8 w-8 text-slate-300" />
      <p class="mt-3 text-sm font-medium text-slate-900">{{ t('myTickets.emptyTitle') }}</p>
      <p class="mt-1 text-sm text-slate-500">{{ t('myTickets.emptyHint') }}</p>
      <RouterLink
        to="/"
        class="mt-4 inline-flex rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
      >
        {{ t('myTickets.exploreEvents') }}
      </RouterLink>
    </div>

    <div v-else class="mt-6 space-y-3">
      <div
        v-for="ticket in tickets"
        :key="ticket.id"
        class="flex flex-col gap-4 rounded-lg border border-slate-200 bg-white p-5 sm:flex-row sm:items-center sm:justify-between"
      >
        <div class="space-y-1.5">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-base font-semibold text-slate-900">
              {{ ticket.ticket_type_name || t('myTickets.eventPass') }}
            </h2>
            <span
              class="rounded bg-slate-900 px-2 py-0.5 text-xs font-medium text-white"
            >
              {{ ticket.badge_label || ticket.ticket_type_name || t('myTickets.eventPass') }}
            </span>
            <span
              v-if="ticket.section"
              class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700"
            >
              {{ ticket.section }}
            </span>
            <StatusBadge :status="ticket.status" />
          </div>
          <p class="text-sm text-slate-600">
            {{ ticket.attendee_name }} · {{ ticket.attendee_email }}
          </p>
          <ul
            v-if="ticket.perks && ticket.perks.length > 0"
            class="flex flex-wrap gap-1.5 pt-0.5"
          >
            <li
              v-for="perk in ticket.perks"
              :key="perk"
              class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs text-slate-700"
            >
              {{ perk }}
            </li>
          </ul>
          <p class="text-xs text-slate-400">
            {{ t('myTickets.issuedAt', { date: formatDateTime(ticket.created_at) }) }}
            <template v-if="ticket.checked_in_at">
              · {{ t('myTickets.checkedInAt', { date: formatDateTime(ticket.checked_in_at) }) }}
            </template>
            <template v-if="ticket.cancelled_at">
              · {{ t('myTickets.cancelledAt', { date: formatDateTime(ticket.cancelled_at) }) }}
            </template>
            <template v-if="ticket.refund_id">
              · {{ t('myTickets.refundIdTag', { id: ticket.refund_id }) }}
            </template>
          </p>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="ticket.qr_token && ticket.status !== 'cancelled'"
            type="button"
            class="inline-flex items-center gap-2 rounded-md border border-slate-200 bg-white px-3.5 py-2 text-sm font-medium text-slate-900 hover:bg-slate-50 cursor-pointer"
            @click="selectedTicket = ticket"
          >
            <QrCode class="h-4 w-4" />
            <span>{{ t('myTickets.showQrPass') }}</span>
          </button>
          <button
            v-if="ticket.status === 'issued'"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-rose-200 bg-white px-3 py-2 text-sm font-medium text-rose-700 hover:bg-rose-50 cursor-pointer"
            @click="cancellingTicket = ticket"
          >
            <XCircle class="h-4 w-4" />
            <span>{{ t('myTickets.cancelTicket') }}</span>
          </button>
          <span
            v-if="(!ticket.qr_token || ticket.status === 'cancelled') && ticket.status !== 'issued'"
            class="text-xs text-slate-400"
          >
            {{ t('myTickets.noQrAvailable') }}
          </span>
        </div>
      </div>
    </div>

    <!-- Waitlist Section -->
    <section v-if="!loading && waitlistEntries.length > 0" class="mt-10">
      <div class="border-b border-slate-200 pb-3">
        <div class="flex items-center gap-2">
          <Bell class="h-4 w-4 text-slate-700" />
          <h2 class="text-lg font-semibold text-slate-900">{{ t('myTickets.waitlistTitle') }}</h2>
        </div>
        <p class="mt-0.5 text-sm text-slate-500">
          {{ t('myTickets.waitlistSubtitle') }}
        </p>
      </div>

      <div class="mt-4 space-y-3">
        <div
          v-for="entry in waitlistEntries"
          :key="entry.id"
          class="flex flex-col gap-3 rounded-lg border border-slate-200 bg-white p-4 sm:flex-row sm:items-center sm:justify-between"
        >
          <div class="space-y-1">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="text-sm font-semibold text-slate-900">
                {{ entry.ticket_type_name || t('myTickets.eventPass') }}
              </h3>
              <StatusBadge :status="entry.status" />
              <span
                v-if="entry.status === 'waiting' && entry.position"
                class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700"
              >
                {{ t('myTickets.waitlistPosition', { position: entry.position }) }}
              </span>
            </div>
            <p v-if="entry.status === 'notified'" class="text-xs font-medium text-emerald-700">
              {{ t('myTickets.waitlistNotifiedHint') }}
            </p>
            <p class="text-xs text-slate-400">
              {{ t('myTickets.waitlistJoinedAt', { date: formatDateTime(entry.created_at) }) }}
              <template v-if="entry.notified_at">
                · {{ t('myTickets.waitlistNotifiedAt', { date: formatDateTime(entry.notified_at) }) }}
              </template>
            </p>
          </div>

          <div v-if="entry.status === 'waiting'" class="flex items-center">
            <button
              type="button"
              :disabled="leavingWaitlistTierId === entry.ticket_type_id"
              class="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
              @click="handleLeaveWaitlist(entry)"
            >
              {{
                leavingWaitlistTierId === entry.ticket_type_id
                  ? t('myTickets.waitlistLeaving')
                  : t('myTickets.waitlistLeave')
              }}
            </button>
          </div>
        </div>
      </div>
    </section>

    <BaseModal
      :open="selectedTicket !== null"
      :title="selectedTicket?.ticket_type_name || t('myTickets.qrModalTitle')"
      max-width-class="max-w-sm"
      @close="selectedTicket = null"
    >
      <div v-if="selectedTicket" class="flex flex-col items-center text-center">
        <div class="flex flex-wrap items-center justify-center gap-1.5">
          <span
            class="rounded bg-slate-900 px-2.5 py-0.5 text-xs font-medium text-white"
          >
            {{ selectedTicket.badge_label || selectedTicket.ticket_type_name || t('myTickets.eventPass') }}
          </span>
          <span
            v-if="selectedTicket.section"
            class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700"
          >
            {{ selectedTicket.section }}
          </span>
          <StatusBadge :status="selectedTicket.status" />
        </div>
        <p class="mt-2 text-sm font-medium text-slate-900">{{ selectedTicket.attendee_name }}</p>
        <p class="text-xs text-slate-500">{{ selectedTicket.attendee_email }}</p>

        <div v-if="selectedTicket.qr_token" class="mt-5">
          <QrCodeCanvas :value="selectedTicket.qr_token" :size="220" />
        </div>

        <p class="mt-4 text-xs text-slate-500">
          {{ t('myTickets.qrModalHint') }}
        </p>
      </div>
    </BaseModal>

    <CancelTicketModal
      :open="cancellingTicket !== null"
      :ticket-id="cancellingTicket?.id ?? null"
      :attendee-name="cancellingTicket?.attendee_name ?? ''"
      :ticket-type-name="cancellingTicket?.ticket_type_name || t('myTickets.eventPass')"
      @close="cancellingTicket = null"
      @cancelled="handleTicketCancelled"
    />
  </main>
</template>
