<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { ArrowLeft, CheckCircle2, CreditCard, Tag, X, XCircle } from 'lucide-vue-next'
import { extractApiErrorCode, extractApiErrorMessage } from '@/api/client'
import { eventsApi, paymentsApi, ticketingApi } from '@/api/services'
import QrCodeCanvas from '@/components/QrCodeCanvas.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type { EventItem, PromoValidationResult, Ticket, TicketType } from '@/types/api'
import { formatDateTime, formatMoney } from '@/utils/format'

type Step = 'attendee' | 'payment' | 'issued' | 'failed'

const { t } = useI18n()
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
const requestKey = ref(crypto.randomUUID())

const collectCompanyInfo = computed(() => event.value?.settings?.collect_company_info === true)

const pendingTicket = ref<Ticket | null>(null)
const issuedTicket = ref<Ticket | null>(null)
const cardLast4 = ref('4242')
const failureReason = ref<string | null>(null)

const promoCodeInput = ref('')
const appliedPromo = ref<PromoValidationResult | null>(null)
const validatingPromo = ref(false)
const promoError = ref<string | null>(null)

const isPaidTier = computed(() => (ticketType.value?.price_minor ?? 0) > 0)
const effectiveTotalMinor = computed(() =>
  appliedPromo.value ? appliedPromo.value.final_price_minor : (ticketType.value?.price_minor ?? 0),
)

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
      errorMessage.value = t('checkout.missingEventContext')
      return
    }

    const types = await ticketingApi.listTicketTypes(resolvedEventId)
    const match = types.find((item) => item.id === ticketTypeId.value) ?? null
    if (!match) {
      errorMessage.value = t('checkout.tierNotFound')
      return
    }
    ticketType.value = match
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('checkout.loadError'))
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
      return t('checkout.salesNotStartedReason', { date: formatDateTime(tt.sales_starts_at) })
    }
  }
  if (tt.sales_ends_at) {
    const endMs = new Date(tt.sales_ends_at).getTime()
    if (!Number.isNaN(endMs) && now > endMs) {
      return t('checkout.salesEndedReason')
    }
  }
  if (tt.remaining_quota <= 0) {
    return t('checkout.soldOutReason')
  }
  return null
})

function mapCheckoutError(err: unknown): string {
  const code = extractApiErrorCode(err)
  switch (code) {
    case 'per_user_limit_reached':
      return ticketType.value?.max_per_user
        ? t('errors.per_user_limit_reached_count', { max: ticketType.value.max_per_user })
        : t('errors.per_user_limit_reached')
    case 'sales_not_started':
      return ticketType.value?.sales_starts_at
        ? t('errors.sales_not_started_at', { date: formatDateTime(ticketType.value.sales_starts_at) })
        : t('errors.sales_not_started')
    case 'sales_ended':
      return t('errors.sales_ended')
    case 'event_capacity_reached':
      return t('errors.event_capacity_reached')
    case 'sold_out':
      return t('errors.sold_out')
    case 'promo_not_found':
      return t('errors.promo_not_found')
    case 'promo_inactive':
      return t('errors.promo_inactive')
    case 'promo_expired':
      return t('errors.promo_expired')
    case 'promo_quota_exceeded':
      return t('errors.promo_quota_exceeded')
    default:
      return extractApiErrorMessage(err, t('checkout.purchaseError'))
  }
}

async function handleApplyPromoCode(): Promise<void> {
  if (!ticketType.value) return
  const trimmed = promoCodeInput.value.trim()
  if (!trimmed) return

  promoError.value = null
  validatingPromo.value = true
  try {
    const result = await ticketingApi.validatePromoCode({
      event_id: ticketType.value.event_id,
      ticket_type_id: ticketType.value.id,
      code: trimmed,
    })
    appliedPromo.value = result
    promoCodeInput.value = result.code
  } catch (err) {
    appliedPromo.value = null
    promoError.value = extractApiErrorMessage(err, t('checkout.promoValidateError'))
  } finally {
    validatingPromo.value = false
  }
}

function handleRemovePromoCode(): void {
  appliedPromo.value = null
  promoCodeInput.value = ''
  promoError.value = null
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
      promo_code: appliedPromo.value?.code ?? null,
      idempotency_key: requestKey.value,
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

    errorMessage.value = t('checkout.unexpectedStatus', { status: ticket.status })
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

    failureReason.value = payment.failure_reason || t('checkout.paymentDeclinedDefault')
    step.value = 'failed'
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('checkout.paymentConfirmError'))
  } finally {
    submitting.value = false
  }
}

function resetCheckout(): void {
  pendingTicket.value = null
  issuedTicket.value = null
  failureReason.value = null
  errorMessage.value = null
  promoError.value = null
  cardLast4.value = '4242'
  requestKey.value = crypto.randomUUID()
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
      <span>
        {{ event ? t('checkout.backToEvent', { title: event.title }) : t('checkout.backToEvents') }}
      </span>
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
          <p class="text-xs font-medium text-slate-500">{{ t('checkout.headerLabel') }}</p>
          <h1 class="mt-1 text-lg font-semibold text-slate-900">{{ ticketType.name }}</h1>
          <p v-if="event" class="text-sm text-slate-500">{{ event.title }} · {{ event.venue }}</p>
        </div>
        <div class="text-right">
          <p class="text-lg font-semibold text-slate-900">
            {{ formatMoney(effectiveTotalMinor, ticketType.currency) }}
          </p>
          <p v-if="appliedPromo" class="text-xs text-slate-400 line-through">
            {{ formatMoney(ticketType.price_minor, ticketType.currency) }}
          </p>
          <p class="text-xs text-slate-500">
            {{ t('checkout.leftCount', { count: ticketType.remaining_quota }) }}
            <template v-if="ticketType.max_per_user">
              · {{ t('checkout.maxPerPersonShort', { max: ticketType.max_per_user }) }}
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
            {{ t('checkout.attendeeName') }}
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
            {{ t('checkout.attendeeEmail') }}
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
              {{ t('checkout.companyOptional') }}
            </label>
            <input
              id="attendee-company"
              v-model="attendeeCompany"
              name="attendee_company"
              type="text"
              autocomplete="organization"
              maxlength="150"
              :placeholder="t('checkout.companyPlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="attendee-title" class="block text-sm font-medium text-slate-700">
              {{ t('checkout.jobTitleOptional') }}
            </label>
            <input
              id="attendee-title"
              v-model="attendeeTitle"
              name="attendee_title"
              type="text"
              autocomplete="organization-title"
              maxlength="120"
              :placeholder="t('checkout.jobTitlePlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <!-- Promo Code & Price Breakdown (Paid Tickets Only) -->
        <div v-if="isPaidTier" class="space-y-3 rounded-md border border-slate-200 bg-slate-50/70 p-3.5">
          <div>
            <label for="checkout-promo-code" class="block text-xs font-medium text-slate-700">
              {{ t('checkout.promoLabel') }}
            </label>

            <div v-if="appliedPromo" class="mt-1.5 flex items-center justify-between gap-2 rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-800">
              <div class="inline-flex items-center gap-1.5 font-medium">
                <Tag class="h-3.5 w-3.5 text-emerald-600" />
                <span>{{ t('checkout.promoApplied', { code: appliedPromo.code }) }}</span>
              </div>
              <button
                type="button"
                class="inline-flex items-center gap-1 font-medium text-emerald-700 hover:text-emerald-950 cursor-pointer"
                @click="handleRemovePromoCode"
              >
                <X class="h-3.5 w-3.5" />
                <span>{{ t('common.remove') }}</span>
              </button>
            </div>

            <div v-else class="mt-1.5 flex gap-2">
              <input
                id="checkout-promo-code"
                v-model="promoCodeInput"
                type="text"
                maxlength="50"
                :disabled="validatingPromo || submitting"
                :placeholder="t('checkout.promoPlaceholder')"
                class="block flex-1 rounded-md border border-slate-300 bg-white px-3 py-1.5 font-mono text-sm text-slate-900 placeholder:font-sans placeholder:text-slate-400 focus:border-slate-900 focus:outline-none disabled:bg-slate-100"
                @keydown.enter.prevent="handleApplyPromoCode"
              />
              <button
                type="button"
                :disabled="validatingPromo || submitting || !promoCodeInput.trim()"
                class="rounded-md border border-slate-300 bg-white px-3.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer"
                @click="handleApplyPromoCode"
              >
                {{ validatingPromo ? t('checkout.promoApplying') : t('checkout.promoApply') }}
              </button>
            </div>

            <p v-if="promoError" role="alert" class="mt-1.5 text-xs text-rose-700">
              {{ promoError }}
            </p>
          </div>

          <dl class="space-y-1 border-t border-slate-200 pt-2.5 text-xs">
            <div class="flex items-center justify-between text-slate-600">
              <dt>{{ t('checkout.subtotal') }}</dt>
              <dd>{{ formatMoney(ticketType.price_minor, ticketType.currency) }}</dd>
            </div>
            <div v-if="appliedPromo" class="flex items-center justify-between font-medium text-emerald-700">
              <dt>{{ t('checkout.discount') }} ({{ appliedPromo.code }})</dt>
              <dd>-{{ formatMoney(appliedPromo.discount_minor, ticketType.currency) }}</dd>
            </div>
            <div class="flex items-center justify-between border-t border-slate-200 pt-1.5 text-sm font-semibold text-slate-900">
              <dt>{{ t('checkout.total') }}</dt>
              <dd>{{ formatMoney(effectiveTotalMinor, ticketType.currency) }}</dd>
            </div>
          </dl>
        </div>

        <button
          type="submit"
          :disabled="submitting || purchaseUnavailableReason !== null"
          class="w-full rounded-md bg-slate-900 px-4 py-2.5 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60 cursor-pointer"
        >
          {{
            submitting
              ? t('checkout.processing')
              : effectiveTotalMinor === 0
                ? t('checkout.issueFreeTicket')
                : t('checkout.continueToPayment')
          }}
        </button>
      </form>

      <!-- Step 2: Test Payment Confirmation (Paid Tickets) -->
      <form v-else-if="step === 'payment' && pendingTicket" class="mt-5 space-y-4" @submit.prevent="handleConfirmPayment">
        <div class="rounded-md border border-slate-200 bg-slate-50 p-3 text-xs text-slate-600">
          <div class="flex items-center gap-2 font-medium text-slate-800">
            <CreditCard class="h-4 w-4" />
            <span>{{ t('checkout.simulatedGateway') }}</span>
          </div>
          <p class="mt-1">
            {{ t('checkout.simulatedGatewayHintStart') }}
            <code class="rounded bg-white px-1.5 py-0.5 font-semibold text-emerald-700">4242</code>
            {{ t('checkout.simulatedGatewaySucceeds') }}
            <code class="rounded bg-white px-1.5 py-0.5 font-semibold text-rose-700">0000</code>
            {{ t('checkout.simulatedGatewayDeclines') }}
          </p>
        </div>

        <div>
          <label for="card-last4" class="block text-sm font-medium text-slate-700">
            {{ t('checkout.cardLast4') }}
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
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 font-mono text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            placeholder="4242"
          />
        </div>

        <button
          type="submit"
          :disabled="submitting || purchaseUnavailableReason !== null"
          class="w-full rounded-md bg-slate-900 px-4 py-2.5 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60 cursor-pointer"
        >
          {{
            submitting
              ? t('checkout.confirmingPayment')
              : t('checkout.payAmount', { amount: formatMoney(effectiveTotalMinor, ticketType.currency) })
          }}
        </button>
      </form>

      <!-- Step 3: Issued QR Ticket -->
      <div v-else-if="step === 'issued' && issuedTicket" class="mt-6 text-center">
        <div class="inline-flex items-center gap-2 rounded-full border border-emerald-200 bg-emerald-50 px-3 py-1 text-sm font-medium text-emerald-700">
          <CheckCircle2 class="h-4 w-4" />
          <span>{{ t('checkout.ticketIssued') }}</span>
        </div>

        <p class="mt-3 text-sm text-slate-600">
          {{
            t('checkout.ticketIssuedMessage', {
              name: issuedTicket.attendee_name,
              email: issuedTicket.attendee_email,
            })
          }}
        </p>

        <div v-if="issuedTicket.qr_token" class="mt-6 flex justify-center">
          <QrCodeCanvas :value="issuedTicket.qr_token" :size="200" />
        </div>

        <div class="mt-5 flex items-center justify-center gap-3 text-xs text-slate-500">
          <StatusBadge :status="issuedTicket.status" />
          <span class="font-mono">{{ t('checkout.ticketNumber', { id: issuedTicket.id }) }}</span>
        </div>

        <div class="mt-6 flex justify-center gap-3">
          <RouterLink
            to="/my-tickets"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
          >
            {{ t('checkout.viewMyTickets') }}
          </RouterLink>
          <RouterLink
            to="/"
            class="rounded-md border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            {{ t('checkout.browseEvents') }}
          </RouterLink>
        </div>
      </div>

      <!-- Step 4: Payment Declined -->
      <div v-else-if="step === 'failed'" class="mt-6 text-center">
        <div class="inline-flex items-center gap-2 rounded-full border border-rose-200 bg-rose-50 px-3 py-1 text-sm font-medium text-rose-700">
          <XCircle class="h-4 w-4" />
          <span>{{ t('checkout.paymentDeclined') }}</span>
        </div>

        <p class="mt-3 text-sm text-slate-600">
          {{ failureReason }}
        </p>

        <div class="mt-6 flex justify-center gap-3">
          <button
            type="button"
            class="rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 cursor-pointer"
            @click="resetCheckout"
          >
            {{ t('checkout.tryAgain') }}
          </button>
          <RouterLink
            to="/my-tickets"
            class="rounded-md border border-slate-200 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            {{ t('nav.myTickets') }}
          </RouterLink>
        </div>
      </div>
    </div>
  </main>
</template>
