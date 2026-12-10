<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  CheckCircle2,
  Printer,
  RotateCcw,
  X,
} from 'lucide-vue-next'
import type { CheckinBadge, GeneratedBadgePdf } from '@/types/kiosk'
import { isTauriRuntime, spoolBadgePdf, type BadgeSpoolResult } from '@/utils/badgePdf'

const props = defineProps<{
  open: boolean
  eventTitle: string
  badge: CheckinBadge | null
  pdf: GeneratedBadgePdf | null
}>()

const emit = defineEmits<{
  close: []
  nextVisitor: []
}>()

const { t } = useI18n()

const dialogRef = ref<HTMLDialogElement | null>(null)
const isSpooling = ref(false)
const spoolResult = ref<BadgeSpoolResult | null>(null)
const spoolError = ref<string | null>(null)

const directPrinterMode = isTauriRuntime()

watch(
  () => props.open,
  (isOpen) => {
    const dialog = dialogRef.value
    if (!dialog) {
      return
    }
    if (isOpen && !dialog.open) {
      spoolResult.value = null
      spoolError.value = null
      dialog.showModal()
    } else if (!isOpen && dialog.open) {
      dialog.close()
    }
  },
  { flush: 'post' },
)

onBeforeUnmount(() => {
  if (dialogRef.value?.open) {
    dialogRef.value.close()
  }
})

function handleDialogClose(): void {
  if (dialogRef.value) {
    dialogRef.value.returnValue = ''
  }
  if (props.open) {
    emit('close')
  }
}

function handleBackdropClick(event: MouseEvent): void {
  const dialog = dialogRef.value
  if (!dialog || event.target !== dialog) {
    return
  }
  const rect = dialog.getBoundingClientRect()
  const clickedOutside =
    event.clientX < rect.left ||
    event.clientX > rect.right ||
    event.clientY < rect.top ||
    event.clientY > rect.bottom

  if (clickedOutside) {
    dialog.close()
  }
}

async function handlePrintBadge(): Promise<void> {
  if (!props.pdf) {
    return
  }
  isSpooling.value = true
  spoolError.value = null
  try {
    spoolResult.value = await spoolBadgePdf(props.pdf)
  } catch (error) {
    spoolError.value =
      error instanceof Error ? error.message : t('badgeModal.spoolError')
  } finally {
    isSpooling.value = false
  }
}

function handleNextVisitor(): void {
  dialogRef.value?.close()
  emit('nextVisitor')
}
</script>

<template>
  <dialog
    ref="dialogRef"
    aria-labelledby="badge-modal-title"
    closedby="any"
    class="m-auto w-[min(94vw,56rem)] max-h-[92vh] rounded-xl border border-slate-200 bg-white p-0 text-slate-900 shadow-2xl backdrop:bg-slate-950/60"
    @close="handleDialogClose"
    @click="handleBackdropClick"
  >
    <div v-if="badge && pdf" class="flex max-h-[92vh] flex-col">
      <div class="flex items-center justify-between border-b border-slate-200 px-6 py-4">
        <div>
          <h2 id="badge-modal-title" class="text-lg font-semibold text-slate-900">
            {{ t('badgeModal.title') }}
          </h2>
          <p class="text-xs font-mono text-slate-500">
            {{ pdf.filename }}
          </p>
        </div>

        <button
          type="button"
          :aria-label="t('badgeModal.closeAria')"
          class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-slate-200 text-slate-600 hover:bg-slate-100 hover:text-slate-900 cursor-pointer"
          @click="dialogRef?.close()"
        >
          <X class="h-5 w-5" />
        </button>
      </div>

      <div class="grid flex-1 gap-6 overflow-y-auto p-6 md:grid-cols-[1fr_20rem]">
        <div
          class="flex min-h-[26rem] flex-col overflow-hidden rounded-lg border border-slate-200 bg-slate-100"
        >
          <iframe
            :src="pdf.blobUrl"
            :title="t('badgeModal.iframeTitle')"
            class="h-[32rem] w-full border-0 bg-white"
          />
        </div>

        <div class="flex flex-col justify-between space-y-5">
          <div class="space-y-4">
            <div class="rounded-lg border border-slate-200 bg-slate-50 p-4">
              <p class="text-xs font-medium text-slate-500">
                {{ t('badgeModal.eventLabel') }}
              </p>
              <p class="mt-0.5 text-sm font-semibold text-slate-900">
                {{ eventTitle }}
              </p>

              <p class="mt-3 text-xs font-medium text-slate-500">
                {{ t('badgeModal.attendeeLabel') }}
              </p>
              <p class="mt-0.5 text-base font-bold text-slate-900">
                {{ badge.attendee_name }}
              </p>
              <p
                v-if="badge.attendee_company || badge.attendee_title"
                class="text-xs font-medium text-slate-700"
              >
                <template v-if="badge.attendee_title">{{ badge.attendee_title }}</template>
                <template v-if="badge.attendee_title && badge.attendee_company"> · </template>
                <template v-if="badge.attendee_company">{{ badge.attendee_company }}</template>
              </p>
              <p class="text-xs text-slate-600">
                {{ badge.attendee_email }}
              </p>

              <p class="mt-3 text-xs font-medium text-slate-500">
                {{ t('badgeModal.badgeTierLabel') }}
              </p>
              <div class="mt-1 flex flex-wrap items-center gap-1.5">
                <span
                  class="inline-flex rounded-md bg-slate-900 px-2.5 py-0.5 text-xs font-semibold text-white"
                >
                  {{ badge.badge_label || badge.ticket_type_name }}
                </span>
                <span
                  v-if="badge.section"
                  class="inline-flex rounded-md border border-slate-300 bg-white px-2 py-0.5 text-xs font-semibold text-slate-800"
                >
                  {{ badge.section }}
                </span>
              </div>
              <p
                v-if="badge.badge_label && badge.badge_label !== badge.ticket_type_name"
                class="mt-1 text-xs text-slate-600"
              >
                {{ badge.ticket_type_name }}
              </p>
            </div>

            <div class="rounded-lg border border-slate-200 bg-white p-3.5 text-xs text-slate-600">
              <p class="font-semibold text-slate-800">
                {{ t('badgeModal.printTargetLabel') }}:
                {{
                  directPrinterMode
                    ? t('badgeModal.directPrinter')
                    : t('badgeModal.browserDownload')
                }}
              </p>
              <p class="mt-1">
                {{
                  directPrinterMode
                    ? t('badgeModal.directPrinterHint')
                    : t('badgeModal.browserDownloadHint')
                }}
              </p>
            </div>

            <div
              v-if="spoolResult"
              role="status"
              class="rounded-lg border border-emerald-200 bg-emerald-50 p-3.5 text-xs text-emerald-900"
            >
              <div class="flex items-center gap-2 font-semibold">
                <CheckCircle2 class="h-4 w-4 shrink-0 text-emerald-600" />
                <span>
                  {{
                    spoolResult.mode === 'tauri'
                      ? t('badgeModal.spooledSuccess')
                      : t('badgeModal.downloadedSuccess')
                  }}
                </span>
              </div>
              <p class="mt-1.5 break-all font-mono text-[11px] text-emerald-800">
                {{ spoolResult.location }}
              </p>
            </div>

            <div
              v-if="spoolError"
              role="alert"
              class="flex items-start gap-2 rounded-lg border border-red-200 bg-red-50 p-3.5 text-xs text-red-800"
            >
              <AlertCircle class="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
              <span>{{ spoolError }}</span>
            </div>
          </div>

          <div class="space-y-2.5 border-t border-slate-200 pt-4">
            <button
              type="button"
              :disabled="isSpooling"
              class="inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-60 cursor-pointer"
              @click="handlePrintBadge"
            >
              <Printer class="h-4 w-4" />
              {{ isSpooling ? t('badgeModal.printing') : t('badgeModal.printBadge') }}
            </button>

            <button
              type="button"
              class="inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-lg border border-slate-300 bg-white px-4 text-sm font-semibold text-slate-800 hover:bg-slate-50 cursor-pointer"
              @click="handleNextVisitor"
            >
              <RotateCcw class="h-4 w-4" />
              {{ t('badgeModal.nextVisitor') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </dialog>
</template>
