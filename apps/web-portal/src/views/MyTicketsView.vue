<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { QrCode, Ticket as TicketIcon } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import QrCodeCanvas from '@/components/QrCodeCanvas.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import type { Ticket } from '@/types/api'
import { formatDateTime } from '@/utils/format'

const tickets = ref<Ticket[]>([])
const loading = ref(true)
const errorMessage = ref<string | null>(null)
const selectedTicket = ref<Ticket | null>(null)

async function loadTickets(): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    tickets.value = await ticketingApi.listMyTickets()
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load your tickets.')
  } finally {
    loading.value = false
  }
}

onMounted(loadTickets)
</script>

<template>
  <main class="mx-auto max-w-5xl px-4 py-8 sm:px-6">
    <div class="border-b border-slate-200 pb-5">
      <h1 class="text-2xl font-semibold tracking-tight text-slate-900">My Tickets</h1>
      <p class="mt-1 text-sm text-slate-500">
        View your admission passes and display scannable QR codes at event check-in.
      </p>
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
      <p class="mt-3 text-sm font-medium text-slate-900">You don't have any tickets yet</p>
      <p class="mt-1 text-sm text-slate-500">Browse upcoming events to reserve your pass.</p>
      <RouterLink
        to="/"
        class="mt-4 inline-flex rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
      >
        Explore Events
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
              {{ ticket.ticket_type_name || 'Event Pass' }}
            </h2>
            <span
              class="rounded bg-slate-900 px-2 py-0.5 text-[11px] font-semibold uppercase tracking-wide text-white"
            >
              {{ ticket.badge_label || ticket.ticket_type_name || 'Event Pass' }}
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
            Issued {{ formatDateTime(ticket.created_at) }}
            <template v-if="ticket.checked_in_at">
              · Checked in {{ formatDateTime(ticket.checked_in_at) }}
            </template>
          </p>
        </div>

        <div class="flex items-center gap-2">
          <button
            v-if="ticket.qr_token"
            type="button"
            class="inline-flex items-center gap-2 rounded-md border border-slate-200 bg-white px-3.5 py-2 text-sm font-medium text-slate-900 hover:bg-slate-50"
            @click="selectedTicket = ticket"
          >
            <QrCode class="h-4 w-4" />
            <span>Show QR Pass</span>
          </button>
          <span v-else class="text-xs text-slate-400">No QR available</span>
        </div>
      </div>
    </div>

    <BaseModal
      :open="selectedTicket !== null"
      :title="selectedTicket?.ticket_type_name || 'Ticket QR Pass'"
      max-width-class="max-w-sm"
      @close="selectedTicket = null"
    >
      <div v-if="selectedTicket" class="flex flex-col items-center text-center">
        <div class="flex flex-wrap items-center justify-center gap-1.5">
          <span
            class="rounded bg-slate-900 px-2.5 py-0.5 text-xs font-semibold uppercase tracking-wide text-white"
          >
            {{ selectedTicket.badge_label || selectedTicket.ticket_type_name || 'Event Pass' }}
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
          Present this QR code at any on-site check-in kiosk.
        </p>
      </div>
    </BaseModal>
  </main>
</template>
