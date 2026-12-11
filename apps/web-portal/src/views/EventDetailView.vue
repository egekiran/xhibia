<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  ArrowLeft,
  Bell,
  Building2,
  Calendar,
  CheckCircle2,
  ExternalLink,
  MapPin,
  Package,
  Ticket,
} from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { eventsApi, ticketingApi } from '@/api/services'
import EventTypeBadge from '@/components/EventTypeBadge.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import { useAuthStore } from '@/stores/auth'
import type {
  EventCapacity,
  EventItem,
  Exhibitor,
  Product,
  TicketType,
  WaitlistEntry,
} from '@/types/api'
import { formatAttributeValue, formatDateRange, formatDateTime, formatMoney } from '@/utils/format'

type TabKey = 'tickets' | 'exhibitors' | 'products'

const { t } = useI18n()
const auth = useAuthStore()
const route = useRoute()
const slug = computed(() => String(route.params.slug ?? ''))

const event = ref<EventItem | null>(null)
const eventCapacity = ref<EventCapacity | null>(null)
const ticketTypes = ref<TicketType[]>([])
const exhibitors = ref<Exhibitor[]>([])
const products = ref<Product[]>([])
const myWaitlist = ref<WaitlistEntry[]>([])
const waitlistBusyTierId = ref<string | null>(null)
const waitlistNotice = ref<string | null>(null)
const waitlistError = ref<string | null>(null)

const activeTab = ref<TabKey>('tickets')
const selectedCategory = ref('')
const loading = ref(true)
const errorMessage = ref<string | null>(null)

const tabs = computed<ReadonlyArray<{ key: TabKey; label: string }>>(() => [
  { key: 'tickets', label: t('eventDetail.tabs.tickets') },
  { key: 'exhibitors', label: t('eventDetail.tabs.exhibitors') },
  { key: 'products', label: t('eventDetail.tabs.products') },
])

const hasExhibitors = computed(() => event.value?.settings?.has_exhibitors ?? true)

const visibleTabs = computed(() =>
  hasExhibitors.value ? tabs.value : tabs.value.filter((tab) => tab.key === 'tickets'),
)

const categories = computed(() => {
  const unique = new Set<string>()
  for (const product of products.value) {
    if (product.category) {
      unique.add(product.category)
    }
  }
  return Array.from(unique).sort()
})

const filteredProducts = computed(() => {
  if (!selectedCategory.value) {
    return products.value
  }
  return products.value.filter((p) => p.category === selectedCategory.value)
})

const exhibitorMap = computed(() => {
  const map = new Map<string, Exhibitor>()
  for (const ex of exhibitors.value) {
    map.set(ex.id, ex)
  }
  return map
})

const waitingByTier = computed(() => {
  const map = new Map<string, WaitlistEntry>()
  for (const entry of myWaitlist.value) {
    if (entry.status === 'waiting') {
      map.set(entry.ticket_type_id, entry)
    }
  }
  return map
})

async function loadMyWaitlist(): Promise<void> {
  if (!auth.isAuthenticated) {
    myWaitlist.value = []
    return
  }
  try {
    myWaitlist.value = await ticketingApi.listMyWaitlist()
  } catch {
    myWaitlist.value = []
  }
}

async function handleJoinWaitlist(tt: TicketType): Promise<void> {
  if (!auth.isAuthenticated || waitlistBusyTierId.value) return
  waitlistBusyTierId.value = tt.id
  waitlistNotice.value = null
  waitlistError.value = null
  try {
    const entry = await ticketingApi.joinWaitlist(tt.id, {
      attendee_name: auth.user?.name,
      attendee_email: auth.user?.email,
    })
    await loadMyWaitlist()
    waitlistNotice.value = t('eventDetail.waitlistJoined', {
      position: entry.position ?? 1,
      tier: tt.name,
    })
  } catch (err) {
    waitlistError.value = extractApiErrorMessage(err, t('eventDetail.waitlistError'))
  } finally {
    waitlistBusyTierId.value = null
  }
}

async function handleLeaveWaitlist(tt: TicketType): Promise<void> {
  if (!auth.isAuthenticated || waitlistBusyTierId.value) return
  waitlistBusyTierId.value = tt.id
  waitlistNotice.value = null
  waitlistError.value = null
  try {
    await ticketingApi.leaveWaitlist(tt.id)
    await loadMyWaitlist()
    waitlistNotice.value = t('eventDetail.waitlistLeft', { tier: tt.name })
  } catch (err) {
    waitlistError.value = extractApiErrorMessage(err, t('eventDetail.waitlistError'))
  } finally {
    waitlistBusyTierId.value = null
  }
}

function handleTabKeydown(e: KeyboardEvent, index: number): void {
  if (e.key !== 'ArrowRight' && e.key !== 'ArrowLeft') return
  const currentTabs = visibleTabs.value
  if (currentTabs.length <= 1) return
  e.preventDefault()
  const nextIndex =
    e.key === 'ArrowRight'
      ? (index + 1) % currentTabs.length
      : (index - 1 + currentTabs.length) % currentTabs.length
  const nextTab = currentTabs[nextIndex]
  if (nextTab) {
    activeTab.value = nextTab.key
    document.getElementById(`event-tab-${nextTab.key}`)?.focus()
  }
}

type TicketSaleState = 'available' | 'not_started' | 'ended' | 'sold_out'

function getTicketSaleState(tt: TicketType): TicketSaleState {
  const now = Date.now()
  if (tt.sales_starts_at) {
    const startMs = new Date(tt.sales_starts_at).getTime()
    if (!Number.isNaN(startMs) && now < startMs) {
      return 'not_started'
    }
  }
  if (tt.sales_ends_at) {
    const endMs = new Date(tt.sales_ends_at).getTime()
    if (!Number.isNaN(endMs) && now > endMs) {
      return 'ended'
    }
  }
  if (
    tt.remaining_quota <= 0 ||
    (eventCapacity.value?.remaining !== null &&
      eventCapacity.value?.remaining !== undefined &&
      eventCapacity.value.remaining <= 0)
  ) {
    return 'sold_out'
  }
  return 'available'
}

async function loadEventDetail(): Promise<void> {
  if (!slug.value) return
  loading.value = true
  errorMessage.value = null
  selectedCategory.value = ''

  try {
    const loadedEvent = await eventsApi.getBySlug(slug.value)
    event.value = loadedEvent

    const capacityPromise = ticketingApi
      .getEventCapacity(loadedEvent.id)
      .catch(() => null)
    const waitlistPromise = loadMyWaitlist()

    if (!loadedEvent.settings.has_exhibitors) {
      activeTab.value = 'tickets'
      const [loadedTypes, loadedCapacity] = await Promise.all([
        ticketingApi.listTicketTypes(loadedEvent.id),
        capacityPromise,
        waitlistPromise,
      ])
      ticketTypes.value = loadedTypes
      eventCapacity.value = loadedCapacity
      exhibitors.value = []
      products.value = []
      return
    }

    const [loadedTypes, loadedCapacity, loadedExhibitors, loadedProducts] = await Promise.all([
      ticketingApi.listTicketTypes(loadedEvent.id),
      capacityPromise,
      eventsApi.listApprovedExhibitors(loadedEvent.slug),
      eventsApi.listProducts(loadedEvent.slug),
      waitlistPromise,
    ])

    ticketTypes.value = loadedTypes
    eventCapacity.value = loadedCapacity
    exhibitors.value = loadedExhibitors
    products.value = loadedProducts
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('eventDetail.loadError'))
  } finally {
    loading.value = false
  }
}

onMounted(loadEventDetail)
watch(slug, loadEventDetail)
</script>

<template>
  <main class="mx-auto max-w-6xl px-4 py-8 sm:px-6">
    <RouterLink
      to="/"
      class="inline-flex items-center gap-1.5 text-sm font-medium text-slate-600 hover:text-slate-900"
    >
      <ArrowLeft class="h-4 w-4" />
      <span>{{ t('eventDetail.backToAll') }}</span>
    </RouterLink>

    <div
      v-if="errorMessage"
      role="alert"
      class="mt-6 rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
    >
      {{ errorMessage }}
    </div>

    <div v-else-if="loading" class="mt-6 space-y-4">
      <div class="h-36 animate-pulse rounded-lg border border-slate-200 bg-white p-6" />
      <div class="h-56 animate-pulse rounded-lg border border-slate-200 bg-white p-6" />
    </div>

    <template v-else-if="event">
      <section class="mt-4 rounded-lg border border-slate-200 bg-white p-6">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5">
            <StatusBadge :status="event.status" />
            <EventTypeBadge :type="event.event_type" />
          </div>
          <span class="font-mono text-xs text-slate-400">/{{ event.slug }}</span>
        </div>

        <h1 class="mt-3 text-2xl font-semibold tracking-tight text-slate-900">
          {{ event.title }}
        </h1>

        <p v-if="event.description" class="mt-2 max-w-3xl text-sm leading-relaxed text-slate-600">
          {{ event.description }}
        </p>

        <div class="mt-5 flex flex-wrap gap-x-6 gap-y-2 border-t border-slate-100 pt-4 text-sm text-slate-700">
          <div class="flex items-center gap-2">
            <Calendar class="h-4 w-4 text-slate-400" />
            <span>{{ formatDateRange(event.starts_at, event.ends_at) }}</span>
          </div>
          <div class="flex items-center gap-2">
            <MapPin class="h-4 w-4 text-slate-400" />
            <span>{{ event.venue }}</span>
          </div>
        </div>
      </section>

      <!-- Accessible Tabs -->
      <section class="mt-6">
        <div
          role="tablist"
          :aria-label="t('eventDetail.sectionsAria')"
          class="flex flex-nowrap gap-1 overflow-x-auto border-b border-slate-200"
        >
          <button
            v-for="(tab, idx) in visibleTabs"
            :id="`event-tab-${tab.key}`"
            :key="tab.key"
            type="button"
            role="tab"
            :aria-selected="activeTab === tab.key"
            :tabindex="activeTab === tab.key ? 0 : -1"
            class="inline-flex shrink-0 items-center gap-2 px-4 py-3 text-sm font-medium text-slate-600 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-slate-900 aria-selected:text-slate-900 cursor-pointer"
            @click="activeTab = tab.key"
            @keydown="handleTabKeydown($event, idx)"
          >
            <Ticket v-if="tab.key === 'tickets'" class="h-4 w-4" />
            <Building2 v-else-if="tab.key === 'exhibitors'" class="h-4 w-4" />
            <Package v-else class="h-4 w-4" />
            <span>{{ tab.label }}</span>
            <span class="rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600">
              {{
                tab.key === 'tickets'
                  ? ticketTypes.length
                  : tab.key === 'exhibitors'
                    ? exhibitors.length
                    : products.length
              }}
            </span>
          </button>
        </div>

        <!-- Tickets Panel -->
        <div
          role="tabpanel"
          aria-labelledby="event-tab-tickets"
          :hidden="activeTab !== 'tickets'"
        >
          <div class="pt-5">
            <div
              v-if="waitlistNotice"
              role="status"
              class="mb-4 flex items-center justify-between gap-3 rounded-md border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-900"
            >
              <div class="flex items-center gap-2">
                <CheckCircle2 class="h-4 w-4 shrink-0 text-emerald-600" />
                <span>{{ waitlistNotice }}</span>
              </div>
              <button
                type="button"
                class="text-xs font-medium text-emerald-700 hover:text-emerald-900 cursor-pointer"
                @click="waitlistNotice = null"
              >
                {{ t('common.dismiss') }}
              </button>
            </div>

            <div
              v-if="waitlistError"
              role="alert"
              class="mb-4 rounded-md border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
            >
              {{ waitlistError }}
            </div>
            <div
              v-if="ticketTypes.length === 0"
              class="rounded-lg border border-slate-200 bg-white px-6 py-10 text-center text-sm text-slate-500"
            >
              {{ t('eventDetail.noTickets') }}
            </div>

            <div v-else class="space-y-3">
              <div
                v-for="tt in ticketTypes"
                :key="tt.id"
                class="flex flex-col gap-4 rounded-lg border border-slate-200 bg-white p-5 sm:flex-row sm:items-center sm:justify-between"
              >
                <div class="space-y-1.5">
                  <div class="flex flex-wrap items-center gap-2">
                    <h2 class="text-base font-semibold text-slate-900">{{ tt.name }}</h2>
                    <span
                      class="rounded bg-slate-900 px-2 py-0.5 text-xs font-medium text-white"
                    >
                      {{ tt.badge_label || tt.name }}
                    </span>
                    <span
                      v-if="tt.section"
                      class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium text-slate-700"
                    >
                      {{ tt.section }}
                    </span>
                  </div>
                  <p class="text-sm text-slate-500">
                    {{ t('eventDetail.remainingQuota', { remaining: tt.remaining_quota, total: tt.quota }) }}
                    <span v-if="tt.max_per_user" class="ml-1.5 text-xs text-slate-500">
                      · {{ t('eventDetail.maxPerPerson', { max: tt.max_per_user }) }}
                    </span>
                  </p>
                  <p
                    v-if="getTicketSaleState(tt) === 'not_started' && tt.sales_starts_at"
                    class="text-xs font-medium text-amber-700"
                  >
                    {{ t('eventDetail.salesOpen', { date: formatDateTime(tt.sales_starts_at) }) }}
                  </p>
                  <p
                    v-else-if="getTicketSaleState(tt) === 'ended' && tt.sales_ends_at"
                    class="text-xs text-slate-500"
                  >
                    {{ t('eventDetail.salesClosed', { date: formatDateTime(tt.sales_ends_at) }) }}
                  </p>
                  <p
                    v-else-if="tt.sales_ends_at"
                    class="text-xs text-slate-500"
                  >
                    {{ t('eventDetail.salesClose', { date: formatDateTime(tt.sales_ends_at) }) }}
                  </p>
                  <ul
                    v-if="tt.perks && tt.perks.length > 0"
                    class="flex flex-wrap gap-1.5 pt-1"
                  >
                    <li
                      v-for="perk in tt.perks"
                      :key="perk"
                      class="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs text-slate-700"
                    >
                      {{ perk }}
                    </li>
                  </ul>
                </div>

                <div class="flex items-center justify-between gap-4 sm:justify-end">
                  <span class="text-lg font-semibold text-slate-900">
                    {{ formatMoney(tt.price_minor, tt.currency) }}
                  </span>

                  <RouterLink
                    v-if="getTicketSaleState(tt) === 'available'"
                    :to="{
                      path: `/checkout/${tt.id}`,
                      query: { eventId: event.id, slug: event.slug },
                    }"
                    class="inline-flex items-center rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
                  >
                    {{ tt.price_minor === 0 ? t('eventDetail.getTicket') : t('eventDetail.buyTicket') }}
                  </RouterLink>
                  <button
                    v-else-if="getTicketSaleState(tt) === 'not_started'"
                    type="button"
                    disabled
                    class="cursor-not-allowed rounded-md border border-amber-200 bg-amber-50 px-4 py-2 text-sm font-medium text-amber-800"
                  >
                    {{ t('eventDetail.salesNotStarted') }}
                  </button>
                  <button
                    v-else-if="getTicketSaleState(tt) === 'ended'"
                    type="button"
                    disabled
                    class="cursor-not-allowed rounded-md border border-slate-200 bg-slate-100 px-4 py-2 text-sm font-medium text-slate-500"
                  >
                    {{ t('eventDetail.salesEnded') }}
                  </button>
                  <div
                    v-else-if="tt.sold_count >= tt.quota"
                    class="flex flex-wrap items-center justify-end gap-2"
                  >
                    <template v-if="auth.isAuthenticated">
                      <template v-if="waitingByTier.get(tt.id)">
                        <span
                          class="inline-flex items-center gap-1.5 rounded-md border border-amber-200 bg-amber-50 px-3 py-1.5 text-xs font-medium text-amber-800"
                        >
                          <Bell class="h-3.5 w-3.5" />
                          <span>
                            {{
                              waitingByTier.get(tt.id)?.position
                                ? t('eventDetail.onWaitlistPosition', {
                                    position: waitingByTier.get(tt.id)?.position,
                                  })
                                : t('eventDetail.onWaitlist')
                            }}
                          </span>
                        </span>
                        <button
                          type="button"
                          :disabled="waitlistBusyTierId === tt.id"
                          class="rounded-md border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
                          @click="handleLeaveWaitlist(tt)"
                        >
                          {{
                            waitlistBusyTierId === tt.id
                              ? t('eventDetail.leavingWaitlist')
                              : t('eventDetail.leaveWaitlist')
                          }}
                        </button>
                      </template>
                      <button
                        v-else
                        type="button"
                        :disabled="waitlistBusyTierId === tt.id"
                        class="inline-flex items-center gap-1.5 rounded-md border border-slate-900 bg-white px-4 py-2 text-sm font-medium text-slate-900 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
                        @click="handleJoinWaitlist(tt)"
                      >
                        <Bell class="h-4 w-4" />
                        <span>
                          {{
                            waitlistBusyTierId === tt.id
                              ? t('eventDetail.joiningWaitlist')
                              : t('eventDetail.joinWaitlist')
                          }}
                        </span>
                      </button>
                    </template>
                    <RouterLink
                      v-else
                      :to="{ path: '/login', query: { redirect: route.fullPath } }"
                      class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
                    >
                      <Bell class="h-3.5 w-3.5" />
                      <span>{{ t('eventDetail.signInForWaitlist') }}</span>
                    </RouterLink>
                  </div>
                  <button
                    v-else
                    type="button"
                    disabled
                    class="cursor-not-allowed rounded-md border border-slate-200 bg-slate-100 px-4 py-2 text-sm font-medium text-slate-400"
                  >
                    {{ t('eventDetail.soldOut') }}
                  </button>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Exhibitors Panel -->
        <div
          v-if="hasExhibitors"
          role="tabpanel"
          aria-labelledby="event-tab-exhibitors"
          :hidden="activeTab !== 'exhibitors'"
        >
          <div class="pt-5">
            <div
              v-if="exhibitors.length === 0"
              class="rounded-lg border border-slate-200 bg-white px-6 py-10 text-center text-sm text-slate-500"
            >
              {{ t('eventDetail.noExhibitors') }}
            </div>

            <div v-else class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <div
                v-for="exhibitor in exhibitors"
                :key="exhibitor.id"
                class="flex flex-col justify-between rounded-lg border border-slate-200 bg-white p-5"
              >
                <div>
                  <div class="flex items-center justify-between gap-2">
                    <h2 class="text-base font-semibold text-slate-900">
                      {{ exhibitor.company_name }}
                    </h2>
                    <span
                      v-if="exhibitor.booth_number"
                      class="shrink-0 rounded border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-xs font-medium text-slate-700"
                    >
                      {{ t('eventDetail.booth', { number: exhibitor.booth_number }) }}
                    </span>
                  </div>
                  <p v-if="exhibitor.description" class="mt-2 text-sm text-slate-600">
                    {{ exhibitor.description }}
                  </p>
                </div>

                <div v-if="exhibitor.website" class="mt-4 border-t border-slate-100 pt-3">
                  <a
                    :href="exhibitor.website"
                    target="_blank"
                    rel="noopener noreferrer"
                    class="inline-flex items-center gap-1 text-xs font-medium text-slate-700 hover:text-slate-900"
                  >
                    <span>{{ t('eventDetail.visitWebsite') }}</span>
                    <ExternalLink class="h-3.5 w-3.5" />
                  </a>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Products Catalog Panel -->
        <div
          v-if="hasExhibitors"
          role="tabpanel"
          aria-labelledby="event-tab-products"
          :hidden="activeTab !== 'products'"
        >
          <div class="pt-5">
            <div v-if="categories.length > 0" class="mb-4 flex flex-wrap items-center gap-2">
              <button
                type="button"
                :class="[
                  'rounded-md border px-3 py-1.5 text-xs font-medium cursor-pointer',
                  selectedCategory === ''
                    ? 'border-slate-900 bg-slate-900 text-white'
                    : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400',
                ]"
                @click="selectedCategory = ''"
              >
                {{ t('eventDetail.allCategories') }}
              </button>
              <button
                v-for="cat in categories"
                :key="cat"
                type="button"
                :class="[
                  'rounded-md border px-3 py-1.5 text-xs font-medium capitalize cursor-pointer',
                  selectedCategory === cat
                    ? 'border-slate-900 bg-slate-900 text-white'
                    : 'border-slate-200 bg-white text-slate-700 hover:border-slate-400',
                ]"
                @click="selectedCategory = cat"
              >
                {{ cat }}
              </button>
            </div>

            <div
              v-if="filteredProducts.length === 0"
              class="rounded-lg border border-slate-200 bg-white px-6 py-10 text-center text-sm text-slate-500"
            >
              {{ t('eventDetail.noProducts') }}
            </div>

            <div v-else class="grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
              <article
                v-for="product in filteredProducts"
                :key="product.id"
                class="flex flex-col justify-between rounded-lg border border-slate-200 bg-white p-5"
              >
                <div>
                  <div class="flex items-center justify-between gap-2">
                    <span class="rounded border border-slate-200 bg-slate-50 px-2 py-0.5 text-xs font-medium capitalize text-slate-700">
                      {{ product.category }}
                    </span>
                    <span v-if="product.sku" class="font-mono text-xs text-slate-400">
                      {{ product.sku }}
                    </span>
                  </div>

                  <h2 class="mt-2.5 text-base font-semibold text-slate-900">
                    {{ product.name }}
                  </h2>

                  <p
                    v-if="exhibitorMap.get(product.exhibitor_id)"
                    class="mt-0.5 text-xs font-medium text-slate-500"
                  >
                    {{ exhibitorMap.get(product.exhibitor_id)?.company_name }}
                    <template v-if="exhibitorMap.get(product.exhibitor_id)?.booth_number">
                      · {{ t('eventDetail.booth', { number: exhibitorMap.get(product.exhibitor_id)?.booth_number }) }}
                    </template>
                  </p>

                  <p v-if="product.description" class="mt-2 text-sm text-slate-600">
                    {{ product.description }}
                  </p>
                </div>

                <!-- Dynamic product attributes -->
                <dl
                  v-if="Object.keys(product.attributes).length > 0"
                  class="mt-4 divide-y divide-slate-100 rounded-md border border-slate-100 bg-slate-50/70 px-3 py-1 text-xs"
                >
                  <div
                    v-for="[attrKey, attrVal] in Object.entries(product.attributes)"
                    :key="attrKey"
                    class="flex items-baseline justify-between gap-3 py-1.5"
                  >
                    <dt class="font-medium capitalize text-slate-500">
                      {{ attrKey.replace(/_/g, ' ') }}
                    </dt>
                    <dd class="text-right font-medium text-slate-900">
                      {{ formatAttributeValue(attrVal) }}
                    </dd>
                  </div>
                </dl>
              </article>
            </div>
          </div>
        </div>
      </section>
    </template>
  </main>
</template>
