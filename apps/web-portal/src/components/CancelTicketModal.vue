<script setup lang="ts">
import { ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { extractApiErrorMessage } from '@/api/client'
import { ticketingApi } from '@/api/services'
import BaseModal from '@/components/BaseModal.vue'
import type { CancelTicketResult } from '@/types/api'

const props = defineProps<{
  open: boolean
  ticketId: string | null
  attendeeName: string
  ticketTypeName: string
}>()

const emit = defineEmits<{
  close: []
  cancelled: [result: CancelTicketResult]
}>()

const { t } = useI18n()

const reason = ref('')
const submitting = ref(false)
const errorMessage = ref<string | null>(null)

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      reason.value = ''
      errorMessage.value = null
      submitting.value = false
    }
  },
)

async function handleConfirm(): Promise<void> {
  if (!props.ticketId || submitting.value) return
  submitting.value = true
  errorMessage.value = null
  try {
    const result = await ticketingApi.cancelTicket(props.ticketId, reason.value.trim() || undefined)
    emit('cancelled', result)
    emit('close')
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('cancelTicketModal.failed'))
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <BaseModal
    :open="open"
    :title="t('cancelTicketModal.title')"
    max-width-class="max-w-md"
    @close="emit('close')"
  >
    <form class="space-y-4" @submit.prevent="handleConfirm">
      <div
        v-if="errorMessage"
        role="alert"
        class="rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700"
      >
        {{ errorMessage }}
      </div>

      <p class="text-sm text-slate-700">
        {{
          t('cancelTicketModal.confirmMessage', {
            name: attendeeName,
            tier: ticketTypeName,
          })
        }}
      </p>

      <p class="rounded-md border border-slate-200 bg-slate-50 px-3 py-2 text-xs text-slate-600">
        {{ t('cancelTicketModal.refundNotice') }}
      </p>

      <div>
        <label for="cancel-ticket-reason" class="block text-xs font-medium text-slate-700">
          {{ t('cancelTicketModal.reasonLabel') }}
        </label>
        <input
          id="cancel-ticket-reason"
          v-model="reason"
          type="text"
          maxlength="255"
          :placeholder="t('cancelTicketModal.reasonPlaceholder')"
          class="mt-1 w-full rounded-md border border-slate-300 px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
        />
      </div>

      <div class="flex items-center justify-end gap-2 border-t border-slate-100 pt-4">
        <button
          type="button"
          :disabled="submitting"
          class="rounded-md border border-slate-300 bg-white px-3.5 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-50 cursor-pointer"
          @click="emit('close')"
        >
          {{ t('cancelTicketModal.keepTicket') }}
        </button>
        <button
          type="submit"
          :disabled="submitting"
          class="rounded-md bg-rose-600 px-4 py-2 text-sm font-medium text-white hover:bg-rose-700 disabled:opacity-50 cursor-pointer"
        >
          {{
            submitting ? t('cancelTicketModal.cancelling') : t('cancelTicketModal.confirmButton')
          }}
        </button>
      </div>
    </form>
  </BaseModal>
</template>
