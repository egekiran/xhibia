<script setup lang="ts">
import { reactive, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, History, Send, Trash2 } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import StatusBadge from '@/components/StatusBadge.vue'
import type {
  EventItem,
  WebhookDelivery,
  WebhookEndpoint,
  WebhookEventType,
} from '@/types/api'
import { formatDateTime } from '@/utils/format'

const ALL_WEBHOOK_EVENTS: WebhookEventType[] = [
  'ticket.issued',
  'ticket.cancelled',
  'checkin.recorded',
]

const props = defineProps<{
  event: EventItem | null
}>()

const emit = defineEmits<{
  close: []
}>()

const { t, te } = useI18n()

const endpoints = ref<WebhookEndpoint[]>([])
const loading = ref(false)
const saving = ref(false)
const errorMessage = ref<string | null>(null)
const noticeMessage = ref<string | null>(null)

const createdSecret = ref<string | null>(null)
const copiedSecret = ref(false)

const togglingId = ref<string | null>(null)
const testingId = ref<string | null>(null)
const deletingId = ref<string | null>(null)

const expandedWebhookId = ref<string | null>(null)
const deliveriesByWebhook = reactive<Record<string, WebhookDelivery[]>>({})
const loadingDeliveriesId = ref<string | null>(null)

const form = reactive<{
  url: string
  description: string
  subscribed_events: WebhookEventType[]
}>({
  url: '',
  description: '',
  subscribed_events: [...ALL_WEBHOOK_EVENTS],
})

const EVENT_LABEL_KEY: Record<string, string> = {
  'ticket.issued': 'webhooksModal.events.ticketIssued',
  'ticket.cancelled': 'webhooksModal.events.ticketCancelled',
  'checkin.recorded': 'webhooksModal.events.checkinRecorded',
  'webhook.test': 'webhooksModal.events.webhookTest',
}

function eventLabel(ev: string): string {
  const key = EVENT_LABEL_KEY[ev]
  return key && te(key) ? t(key) : ev
}

function toggleEventSubscription(ev: WebhookEventType): void {
  if (form.subscribed_events.includes(ev)) {
    form.subscribed_events = form.subscribed_events.filter((item) => item !== ev)
  } else {
    form.subscribed_events = [...form.subscribed_events, ev]
  }
}

async function loadEndpoints(eventId: string): Promise<void> {
  loading.value = true
  errorMessage.value = null
  try {
    endpoints.value = await ticketingApi.listWebhooks(eventId)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function handleCreate(): Promise<void> {
  if (!props.event || saving.value) return
  errorMessage.value = null
  noticeMessage.value = null

  const trimmedUrl = form.url.trim()
  if (!trimmedUrl) {
    errorMessage.value = t('webhooksModal.validationUrlRequired')
    return
  }
  if (form.subscribed_events.length === 0) {
    errorMessage.value = t('webhooksModal.validationEventsRequired')
    return
  }

  saving.value = true
  try {
    const created = await ticketingApi.createWebhook(props.event.id, {
      url: trimmedUrl,
      description: form.description.trim() || null,
      subscribed_events: [...form.subscribed_events],
      is_active: true,
    })
    createdSecret.value = created.secret
    copiedSecret.value = false
    const { secret: _discard, ...endpointItem } = created
    void _discard
    endpoints.value = [endpointItem, ...endpoints.value]
    form.url = ''
    form.description = ''
    form.subscribed_events = [...ALL_WEBHOOK_EVENTS]
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.createFailed'))
  } finally {
    saving.value = false
  }
}

async function copySecret(): Promise<void> {
  if (!createdSecret.value) return
  await navigator.clipboard.writeText(createdSecret.value)
  copiedSecret.value = true
}

async function handleToggleActive(ep: WebhookEndpoint): Promise<void> {
  togglingId.value = ep.id
  errorMessage.value = null
  noticeMessage.value = null
  try {
    const updated = await ticketingApi.updateWebhook(ep.id, { is_active: !ep.is_active })
    endpoints.value = endpoints.value.map((item) =>
      item.id === updated.id
        ? {
            ...updated,
            last_delivery_status: item.last_delivery_status,
            last_delivered_at: item.last_delivered_at,
          }
        : item,
    )
    noticeMessage.value = t('webhooksModal.statusUpdatedFeedback')
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.updateFailed'))
  } finally {
    togglingId.value = null
  }
}

async function loadDeliveries(webhookId: string): Promise<void> {
  loadingDeliveriesId.value = webhookId
  try {
    deliveriesByWebhook[webhookId] = await ticketingApi.listWebhookDeliveries(webhookId, 20)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.deliveriesFailed'))
  } finally {
    loadingDeliveriesId.value = null
  }
}

async function toggleDeliveries(webhookId: string): Promise<void> {
  if (expandedWebhookId.value === webhookId) {
    expandedWebhookId.value = null
    return
  }
  expandedWebhookId.value = webhookId
  await loadDeliveries(webhookId)
}

async function handleSendTest(ep: WebhookEndpoint): Promise<void> {
  testingId.value = ep.id
  errorMessage.value = null
  noticeMessage.value = null
  try {
    const delivery = await ticketingApi.sendTestWebhook(ep.id)
    endpoints.value = endpoints.value.map((item) =>
      item.id === ep.id
        ? {
            ...item,
            last_delivery_status: delivery.status,
            last_delivered_at: delivery.delivered_at,
          }
        : item,
    )
    if (delivery.status === 'succeeded') {
      noticeMessage.value = t('webhooksModal.testSucceeded', {
        code: delivery.response_status ?? 200,
        attempts: delivery.attempt_count,
      })
    } else {
      errorMessage.value = t('webhooksModal.testFailedResult', {
        detail: delivery.error_message || `HTTP ${delivery.response_status ?? 'error'}`,
      })
    }
    if (expandedWebhookId.value === ep.id) {
      await loadDeliveries(ep.id)
    }
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.testFailed'))
  } finally {
    testingId.value = null
  }
}

async function handleDelete(ep: WebhookEndpoint): Promise<void> {
  deletingId.value = ep.id
  errorMessage.value = null
  noticeMessage.value = null
  try {
    await ticketingApi.deleteWebhook(ep.id)
    endpoints.value = endpoints.value.filter((item) => item.id !== ep.id)
    if (expandedWebhookId.value === ep.id) {
      expandedWebhookId.value = null
    }
    noticeMessage.value = t('webhooksModal.deletedFeedback')
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('webhooksModal.deleteFailed'))
  } finally {
    deletingId.value = null
  }
}

watch(
  () => props.event,
  (ev) => {
    endpoints.value = []
    errorMessage.value = null
    noticeMessage.value = null
    createdSecret.value = null
    copiedSecret.value = false
    expandedWebhookId.value = null
    form.url = ''
    form.description = ''
    form.subscribed_events = [...ALL_WEBHOOK_EVENTS]
    if (ev) {
      void loadEndpoints(ev.id)
    }
  },
  { immediate: true },
)
</script>

<template>
  <BaseModal
    :open="event !== null"
    :title="t('webhooksModal.title', { title: event?.title ?? '' })"
    max-width-class="max-w-3xl"
    @close="emit('close')"
  >
    <div class="space-y-5">
      <div
        v-if="errorMessage"
        role="alert"
        class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
      >
        {{ errorMessage }}
      </div>

      <div
        v-if="noticeMessage"
        role="status"
        class="rounded-md border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-700"
      >
        {{ noticeMessage }}
      </div>

      <!-- One-time Signing Secret Callout -->
      <div
        v-if="createdSecret"
        role="status"
        class="rounded-md border border-amber-300 bg-amber-50 p-3.5 text-xs text-amber-950"
      >
        <p class="font-semibold">{{ t('webhooksModal.secretBannerTitle') }}</p>
        <p class="mt-0.5 text-amber-900">{{ t('webhooksModal.secretBannerNotice') }}</p>
        <div class="mt-2 flex items-center gap-2">
          <code
            class="flex-1 overflow-x-auto rounded border border-amber-200 bg-white px-2.5 py-1.5 font-mono text-xs text-slate-900"
          >
            {{ createdSecret }}
          </code>
          <button
            type="button"
            class="inline-flex shrink-0 items-center gap-1 rounded-md bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 cursor-pointer"
            @click="copySecret"
          >
            <Check v-if="copiedSecret" class="h-3.5 w-3.5" />
            <Copy v-else class="h-3.5 w-3.5" />
            <span>{{ copiedSecret ? t('common.copied') : t('common.copy') }}</span>
          </button>
        </div>
        <p class="mt-1.5 text-[11px] text-amber-800">
          {{ t('webhooksModal.secretHeaderHint') }}
        </p>
      </div>

      <!-- Create Webhook Form -->
      <form
        class="space-y-3 rounded-md border border-slate-200 bg-slate-50/70 p-4"
        @submit.prevent="handleCreate"
      >
        <p class="text-xs font-semibold text-slate-800">{{ t('webhooksModal.createHeading') }}</p>

        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label for="wh-url" class="block text-xs font-medium text-slate-700">
              {{ t('webhooksModal.urlLabel') }}
            </label>
            <input
              id="wh-url"
              v-model="form.url"
              type="url"
              required
              maxlength="500"
              :placeholder="t('webhooksModal.urlPlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
            />
          </div>
          <div>
            <label for="wh-desc" class="block text-xs font-medium text-slate-700">
              {{ t('webhooksModal.descriptionLabel') }}
            </label>
            <input
              id="wh-desc"
              v-model="form.description"
              type="text"
              maxlength="200"
              :placeholder="t('webhooksModal.descriptionPlaceholder')"
              class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-1.5 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
            />
          </div>
        </div>

        <div>
          <span class="block text-xs font-medium text-slate-700">
            {{ t('webhooksModal.eventsLabel') }}
          </span>
          <div class="mt-1.5 flex flex-wrap gap-2">
            <label
              v-for="ev in ALL_WEBHOOK_EVENTS"
              :key="ev"
              class="inline-flex items-center gap-2 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-800 cursor-pointer hover:border-slate-300"
            >
              <input
                type="checkbox"
                :checked="form.subscribed_events.includes(ev)"
                class="h-3.5 w-3.5 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
                @change="toggleEventSubscription(ev)"
              />
              <span>{{ eventLabel(ev) }}</span>
            </label>
          </div>
        </div>

        <div class="flex justify-end">
          <button
            type="submit"
            :disabled="saving"
            class="rounded-md bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50 cursor-pointer"
          >
            {{ saving ? t('webhooksModal.creating') : t('webhooksModal.createButton') }}
          </button>
        </div>
      </form>

      <!-- Endpoints List -->
      <div v-if="loading" class="py-6 text-center text-xs text-slate-500">
        {{ t('webhooksModal.loading') }}
      </div>
      <div
        v-else-if="endpoints.length === 0"
        class="rounded-md border border-dashed border-slate-200 py-8 text-center text-xs text-slate-500"
      >
        {{ t('webhooksModal.empty') }}
      </div>
      <div v-else class="space-y-3">
        <div
          v-for="ep in endpoints"
          :key="ep.id"
          class="rounded-md border border-slate-200 bg-white p-4"
        >
          <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
            <div class="min-w-0 space-y-1.5">
              <div class="flex flex-wrap items-center gap-2">
                <p class="truncate font-mono text-xs font-semibold text-slate-900">
                  {{ ep.url }}
                </p>
                <span
                  :class="[
                    'rounded border px-2 py-0.5 text-[11px] font-medium',
                    ep.is_active
                      ? 'border-emerald-200 bg-emerald-50 text-emerald-700'
                      : 'border-slate-200 bg-slate-100 text-slate-500',
                  ]"
                >
                  {{ ep.is_active ? t('webhooksModal.active') : t('webhooksModal.inactive') }}
                </span>
                <StatusBadge v-if="ep.last_delivery_status" :status="ep.last_delivery_status" />
              </div>

              <p v-if="ep.description" class="text-xs text-slate-600">{{ ep.description }}</p>

              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  v-for="ev in ep.subscribed_events"
                  :key="ev"
                  class="rounded border border-slate-200 bg-slate-50 px-2 py-0.5 text-[11px] font-medium text-slate-700"
                >
                  {{ eventLabel(ev) }}
                </span>
                <span class="font-mono text-[11px] text-slate-400">
                  {{ ep.secret_masked }}
                </span>
              </div>

              <p v-if="ep.last_delivered_at" class="text-[11px] text-slate-400">
                {{ t('webhooksModal.lastDelivery', { date: formatDateTime(ep.last_delivered_at) }) }}
              </p>
            </div>

            <div class="flex shrink-0 flex-wrap items-center gap-1.5">
              <button
                type="button"
                :disabled="togglingId === ep.id"
                class="rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
                @click="handleToggleActive(ep)"
              >
                {{ ep.is_active ? t('webhooksModal.deactivate') : t('webhooksModal.activate') }}
              </button>
              <button
                type="button"
                :disabled="testingId === ep.id"
                class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
                @click="handleSendTest(ep)"
              >
                <Send class="h-3 w-3" />
                <span>
                  {{ testingId === ep.id ? t('webhooksModal.sendingTest') : t('webhooksModal.sendTest') }}
                </span>
              </button>
              <button
                type="button"
                class="inline-flex items-center gap-1 rounded border border-slate-200 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
                @click="toggleDeliveries(ep.id)"
              >
                <History class="h-3 w-3" />
                <span>
                  {{
                    expandedWebhookId === ep.id
                      ? t('webhooksModal.hideDeliveries')
                      : t('webhooksModal.deliveries')
                  }}
                </span>
              </button>
              <button
                type="button"
                :disabled="deletingId === ep.id"
                class="inline-flex items-center gap-1 rounded border border-rose-200 bg-white px-2.5 py-1 text-xs font-medium text-rose-700 hover:bg-rose-50 disabled:opacity-50 cursor-pointer"
                @click="handleDelete(ep)"
              >
                <Trash2 class="h-3 w-3" />
                <span>
                  {{ deletingId === ep.id ? t('webhooksModal.deleting') : t('webhooksModal.delete') }}
                </span>
              </button>
            </div>
          </div>

          <!-- Inline Recent Deliveries Log -->
          <div
            v-if="expandedWebhookId === ep.id"
            class="mt-3 border-t border-slate-100 pt-3"
          >
            <p
              v-if="loadingDeliveriesId === ep.id"
              class="py-3 text-center text-xs text-slate-500"
            >
              {{ t('webhooksModal.loadingDeliveries') }}
            </p>
            <p
              v-else-if="!deliveriesByWebhook[ep.id] || deliveriesByWebhook[ep.id]?.length === 0"
              class="py-3 text-center text-xs text-slate-500"
            >
              {{ t('webhooksModal.noDeliveries') }}
            </p>
            <div v-else class="overflow-x-auto">
              <table class="min-w-full divide-y divide-slate-100 text-left text-xs">
                <thead class="bg-slate-50 font-semibold text-slate-600">
                  <tr>
                    <th scope="col" class="px-2.5 py-1.5">{{ t('webhooksModal.colEvent') }}</th>
                    <th scope="col" class="px-2.5 py-1.5">{{ t('webhooksModal.colStatus') }}</th>
                    <th scope="col" class="px-2.5 py-1.5">{{ t('webhooksModal.colHttp') }}</th>
                    <th scope="col" class="px-2.5 py-1.5">{{ t('webhooksModal.colAttempts') }}</th>
                    <th scope="col" class="px-2.5 py-1.5">{{ t('webhooksModal.colTime') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-100">
                  <tr v-for="d in deliveriesByWebhook[ep.id]" :key="d.id">
                    <td class="px-2.5 py-2 font-medium text-slate-800">
                      {{ eventLabel(d.event_type) }}
                      <p v-if="d.error_message" class="mt-0.5 text-[11px] font-normal text-rose-600">
                        {{ d.error_message }}
                      </p>
                    </td>
                    <td class="px-2.5 py-2">
                      <StatusBadge :status="d.status" />
                    </td>
                    <td class="px-2.5 py-2 font-mono text-slate-600">
                      {{ d.response_status ?? '—' }}
                    </td>
                    <td class="px-2.5 py-2 text-slate-600">{{ d.attempt_count }}</td>
                    <td class="whitespace-nowrap px-2.5 py-2 text-slate-500">
                      {{ formatDateTime(d.delivered_at) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>
    </div>
  </BaseModal>
</template>
