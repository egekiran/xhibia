<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRoute } from 'vue-router'
import { ArrowLeft, CheckCircle2, CreditCard, XCircle } from 'lucide-vue-next'
import { extractApiErrorCode, extractApiErrorMessage } from '@/api/client'
import { eventsApi, paymentsApi, ticketingApi } from '@/api/services'
import QrCodeCanvas from '@/components/QrCodeCanvas.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type { EventItem, Ticket, TicketType } from '@/types/api'
import { formatDateTime, formatMoney } from '@/utils/format'

type Step = 'attendee' | 'payment' | 'issued' | 'failed'

const route = useRoute()
const auth = useAuthStore()

const ticketTypeId = computed(() => String(route.params.ticketTypeId ?? ''))
const eventId = computed(() => (typeof route.query.eventId === 'string' ? route.query.eventId : ''))
const eventSlug = computed(() => (typeof route.query.slug === 'string' ? route.query.slug : ''))

const event = ref<EventItem | null>(null)
const ticketType = ref<TicketType | null>(null)
const loading = ref(true)
const submitting = ref(false)
const errorMessage = ref<string | null>(null)

const step = ref<Step>('attendee')
const attendeeName = ref(auth.user?.name ?? '')
const attendeeEmail = ref(auth.user?.email ?? '')
const attendeeCompany = ref('')
const attendeeTitle = ref('')
const idempotencyKey = ref(crypto.randomUUID())

const collectCompanyInfo = computed(() => event.value?.settings?.collect_company_info === true)

const pendingTicket = ref<Ticket | null>(null)
const issuedTicket = ref<Ticket | null>(null)
const cardLast4 = ref('4242')
const failureReason = ref<string | null>(null)

async function loadCheckoutData(): Promise<void> {
  loading.value = true
  errorMessage.value = null

  try {
    let resolvedEventId = eventId.value

    if (eventSlug.value) {
      event.value = await eventsApi.getBySlug(eventSlug.value)
      resolvedEventId = event.value.id
    }

    if (!resolvedEventId) {
      errorMessage.value = 'Missing event context for this ticket tier. Please select a ticket from an event page.'
      return
    }

    const types = await ticketingApi.listTicketTypes(resolvedEventId)
    const match = types.find((t) => t.id === ticketTypeId.value) ?? null
    if (!match) {
      errorMessage.value = 'Ticket type not found or no longer active.'
      return
    }
    ticketType.value = match
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Failed to load checkout details.')
  } finally {
    loading.value = false
  }
}

const purchaseUnavailableReason = computed<string | null>(() => {
  const tt = ticketType.value
  if (!tt) return null
  const now = Date.now()
  if (tt.sales_starts_at) {
    const startMs = new Date(tt.sales_starts_at).getTime()
    if (!Number.isNaN(startMs) && now < startMs) {
      return `Sales for this tier have not started yet. Sales open on ${formatDateTime(tt.sales_starts_at)}.`
    }
  }
  if (tt.sales_ends_at) {
    const endMs = new Date(tt.sales_ends_at).getTime()
    if (!Number.isNaN(endMs) && now > endMs) {
      return 'Sales for this ticket tier have ended.'
    }
  }
  if (tt.remaining_quota <= 0) {
    return 'This ticket tier is currently sold out.'
  }
  return null
})

function mapCheckoutError(err: unknown): string {
  const code = extractApiErrorCode(err)
  switch (code) {
    case 'per_user_limit_reached':
      return ticketType.value?.max_per_user
        ? `You have reached the per-person limit of ${ticketType.value.max_per_user} ticket(s) for this tier.`
        : 'You have reached the maximum number of tickets allowed per person for this tier.'
    case 'sales_not_started':
      return ticketType.value?.sales_starts_at
        ? `Ticket sales have not started yet (opens ${formatDateTime(ticketType.value.sales_starts_at)}).`
        : 'Ticket sales for this tier have not started yet.'
    case 'sales_ended':
      return 'Ticket sales for this tier have ended.'
    case 'event_capacity_reached':
      return 'This event has reached its total venue capacity and is no longer accepting new tickets.'
    case 'sold_out':
      return 'This ticket tier is sold out.'
    default:
      return extractApiErrorMessage(err, 'Unable to purchase ticket.')
  }
}

async function handleReserveOrPurchase(): Promise<void> {
  if (!ticketType.value || purchaseUnavailableReason.value) return
  errorMessage.value = null
  submitting.value = true

  try {
    const ticket = await ticketingApi.purchaseTicket({
      event_id: ticketType.value.event_id,
      ticket_type_id: ticketType.value.id,
      attendee_name: attendeeName.value.trim(),
      attendee_email: attendeeEmail.value.trim(),
      attendee_company: collectCompanyInfo.value ? attendeeCompany.value.trim() || null : null,
      attendee_title: collectCompanyInfo.value ? attendeeTitle.value.trim() || null : null,
      idempotency_key: idempotencyKey.value,
    })

    if (ticket.status === 'issued' && ticket.qr_token) {
      issuedTicket.value = ticket
      step.value = 'issued'
      return
    }

    if (ticket.status === 'pending_payment' && ticket.payment_id) {
      pendingTicket.value = ticket
      step.value = 'payment'
      return
    }

    errorMessage.value = `Unexpected ticket status: ${ticket.status}`
  } catch (err) {
    errorMessage.value = mapCheckoutError(err)
  } finally {
    submitting.value = false
  }
}

async function handleConfirmPayment(): Promise<void> {
  if (!pendingTicket.value?.payment_id) return
  errorMessage.value = null
  submitting.value = true

  try {
    const payment = await paymentsApi.confirmPayment(
      pendingTicket.value.payment_id,
      cardLast4.value.trim(),
    )
    const finalized = await ticketingApi.finalizeTicket(pendingTicket.value.id)

    if (finalized.status === 'issued' && finalized.qr_token) {
      issuedTicket.value = finalized
      step.value = 'issued'
      return
    }

    failureReason.value =
      payment.failure_reason || 'Payment was declined and your ticket reservation was released.'
    step.value = 'failed'
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, 'Payment confirmation failed.')
  } finally {
    submitting.value = false
  }
}

function resetCheckout(): void {
  pendingTicket.value = null
  issuedTicket.value = null
  failureReason.value = null
  errorMessage.value = null
  cardLast4.value = '4242'
  idempotencyKey.value = crypto.randomUUID()
  step.value = 'attendee'
}

onMounted(loadCheckoutData)
</script>

<template>
  <main class="mx-auto max-w-xl px-4 py-10 sm:px-6">
    <RouterLink
      :to="eventSlug ? `/events/${eventSlug}` : '/'"
      class="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 hover:text-slate-900"
    >
      <ArrowLeft class="h-4 w-4" />
      <span>{{ event ? `Back to ${event.title}` : 'Back to events' }}</span>
    </RouterLink>

    <div v-if="loading" class="mt-6 h-64 animate-pulse rounded-lg border border-slate-200 bg-white p-6" />

    <div
      v-else-if="errorMessage && !ticketType"
      role="alert"
      class="mt-6 rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div v-else-if="ticketType" class="mt-5 rounded-lg border border-slate-200 bg-white p-6">
      <!-- Order summary header -->
      <div class="flex items-start justify-between gap-4 border-b border-slate-200 pb-4">
        <div>
          <p class="text-xs font-medium uppercase tracking-wide text-slate-500">Ticket Checkout</p>
          <h1 class="mt-1 text-lg font-semibold text-slate-900">{{ ticketType.name }}</h1>
          <p v-if="event" class="text-sm text-slate-500">{{ event.title }} · {{ event.venue }}</p>
        </div>
        <div class="text-right">
          <p class="text-lg font-semibold text-slate-900">
            {{ formatMoney(ticketType.price_minor, ticketType.currency) }}
          </p>
          <p class="text-xs text-slate-500">
            {{ ticketType.remaining_quota }} left
            <template v-if="ticketType.max_per_user">
              · Max {{ ticketType.max_per_user }}/person
            </template>
          </p>
        </div>
      </div>

      <div
        v-if="purchaseUnavailableReason && step === 'attendee'"
        role="alert"
        class="mt-4 rounded-md border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-800"
      >
        {{ purchaseUnavailableReason }}
      </div>

      <div
        v-if="errorMessage"
        role="alert"
        class="mt-4 rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-700"
      >
        {{ errorMessage }}
      </div>

      <!-- Step 1: Attendee Information -->
      <form v-if="step === 'attendee'" class="mt-5 space-y-4" @submit.prevent="handleReserveOrPurchase">
        <div>
          <label for="attendee-name" class="block text-sm font-medium text-slate-700">
            Attendee full name
          </label>
          <input
            id="attendee-name"
            v-model="attendeeName"
            name="attendee_name"
            type="text"
            autocomplete="name"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div>
          <label for="attendee-email" class="block text-sm font-medium text-slate-700">
            Attendee email (PDF ticket delivery)
          </label>
          <input
            id="attendee-email"
            v-model="attendeeEmail"
            name="attendee_email"
            type="email"
            autocomplete="email"
            spellcheck="false"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
        </div>

        <div v-if="collectCompanyInfo" class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="attendee-company" class="block text-sm font-medium text-slate-700">
              Company / Organization (optional)
            </label>
            <input
              id="attendee-company"
              v-model="attendeeCompany"
              name="attendee_company"
              type="text"
              autocomplete="organization"
              maxlength="150"
              placeholder="Acme Robotics"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="attendee-title" class="block text-sm font-medium text-slate-700">
              Job Title (optional)
            </label>
            <input
              id="attendee-title"
              v-model="attendeeTitle"
              name="attendee_title"
              type="text"
              autocomplete="organization-title"
              maxlength="120"
              placeholder="Product Manager"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <button
          type="submit"
          :disabled="submitting || purchaseUnavailableReason !== null"
          class="w-full rounded-md bg-slate-900 px-4 py-2.5 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60"
        >
          {{
            submitting
              ? 'Processing...'
              : ticketType.price_minor === 0
                ? 'Issue Free Ticket'
                : 'Continue to Payment'
          }}
        </button>
      </form>

      <!-- Step 2: Dummy Payment Confirmation (Paid Tickets) -->
      <form v-else-if="step === 'payment' && pendingTicket" class="mt-5 space-y-4" @submit.prevent="handleConfirmPayment">
        <div class="rounded-md border border-slate-200 bg-slate-50 p-3 text-xs text-slate-600">
          <div class="flex items-center gap-2 font-medium text-slate-800">
            <CreditCard class="h-4 w-4" />
            <span>Simulated Payment Gateway</span>
          </div>
          <p class="mt-1">
            Enter 4 digits to simulate checkout:
            <code class="rounded bg-white px-1.5 py-0.5 font-semibold text-emerald-700">4242</code>
            succeeds,
            <code class="rounded bg-white px-1.5 py-0.5 font-semibold text-rose-700">0000</code>
            declines and releases the reserved quota.
          </p>
        </div>

        <div>
          <label for="card-last4" class="block text-sm font-medium text-slate-700">
            Card last 4 digits
          </label>
          <input
            id="card-last4"
            v-model="cardLast4"
            name="card_last4"
            type="text"
            inputmode="numeric"
            pattern="\d{4}"
            maxlength="4"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-mono text-sm tracking-widest text-slate-900 focus:border-slate-900 focus:outline-none"
            placeholder="4242"
          />
        </div>

        <div v-if="collectCompanyInfo" class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="attendee-company" class="block text-sm font-medium text-slate-700">
              Company / Organization (optional)
            </label>
            <input
              id="attendee-company"
              v-model="attendeeCompany"
              name="attendee_company"
              type="text"
              autocomplete="organization"
              maxlength="150"
              placeholder="Acme Robotics"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="attendee-title" class="block text-sm font-medium text-slate-700">
              Job Title (optional)
            </label>
            <input
              id="attendee-title"
              v-model="attendeeTitle"
              name="attendee_title"
              type="text"
              autocomplete="organization-title"
              maxlength="120"
              placeholder="Product Manager"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <button
          type="submit"
          :disabled="submitting || purchaseUnavailableReason !== null"
          class="w-full rounded-md bg-slate-900 px-4 py-2.5 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60"
        >
          {{ submitting ? 'Confirming payment...' : `Pay ${formatMoney(ticketType.price_minor, ticketType.currency)}` }}
        </button>
      </form>

      <!-- Step 3: Issued QR Ticket -->
      <div v-else-if="step === 'issued' && issuedTicket" class="mt-6 text-center">
        <div class="inline-flex items-center gap-2 rounded-full border border-emerald-200 bg-emerald-50 px-3 py-1 text-sm font-medium text-emerald-700">
          <CheckCircle2 class="h-4 w-4" />
          <span>Ticket Issued</span>
        </div>

        <p class="mt-3 text-sm text-slate-600">
          Your QR pass has been issued for <strong>{{ issuedTicket.attendee_name }}</strong> and
          emailed to <strong>{{ issuedTicket.attendee_email }}</strong>.
        </p>

        <div v-if="issuedTicket.qr_token" class="mt-6 flex justify-center">
          <QrCodeCanvas :value="issuedTicket.qr_token" :size="200" />
        </div>

        <div class="mt-5 flex items-center justify-center gap-3 text-xs text-slate-500">
          <StatusBadge :status="issuedTicket.status" />
          <span class="font-mono">Ticket {{ issuedTicket.id }}</span>
        </div>

        <div class="mt-6 flex justify-center gap-3">
          <RouterLink
            to="/my-tickets"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
          >
            View My Tickets
          </RouterLink>
          <RouterLink
            to="/"
            class="rounded-md border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            Browse Events
          </RouterLink>
        </div>
      </div>

      <!-- Step 4: Payment Declined -->
      <div v-else-if="step === 'failed'" class="mt-6 text-center">
        <div class="inline-flex items-center gap-2 rounded-full border border-rose-200 bg-rose-50 px-3 py-1 text-sm font-medium text-rose-700">
          <XCircle class="h-4 w-4" />
          <span>Payment Declined</span>
        </div>

        <p class="mt-3 text-sm text-slate-600">
          {{ failureReason }}
        </p>

        <div class="mt-6 flex justify-center gap-3">
          <button
            type="button"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
            @click="resetCheckout"
          >
            Try Again
          </button>
          <RouterLink
            to="/my-tickets"
            class="rounded-md border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            My Tickets
          </RouterLink>
        </div>
      </div>
    </div>
  </main>
</template>
