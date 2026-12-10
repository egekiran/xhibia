<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Html5Qrcode } from 'html5-qrcode'
import { AlertCircle, CameraOff } from 'lucide-vue-next'

const emit = defineEmits<{
  scanned: [qrToken: string]
  close: []
}>()

const { t } = useI18n()

const containerId = 'kiosk-webcam-reader'
const cameraError = ref<string | null>(null)
const isStarting = ref(true)

let scanner: Html5Qrcode | null = null
let hasDeliveredScan = false

async function stopScanner(): Promise<void> {
  if (!scanner) {
    return
  }
  const activeScanner = scanner
  scanner = null
  try {
    if (activeScanner.isScanning) {
      await activeScanner.stop()
    }
  } catch {
    // Ignore teardown errors when camera stream was not running.
  }
  try {
    activeScanner.clear()
  } catch {
    // Ignore DOM cleanup errors.
  }
}

onMounted(async () => {
  try {
    scanner = new Html5Qrcode(containerId)
    await scanner.start(
      { facingMode: 'environment' },
      { fps: 10, qrbox: { width: 220, height: 220 } },
      async (decodedText) => {
        const trimmed = decodedText.trim()
        if (!trimmed || hasDeliveredScan) {
          return
        }
        hasDeliveredScan = true
        await stopScanner()
        emit('scanned', trimmed)
      },
      () => {
        // Per-frame scan misses are expected while aligning QR code.
      },
    )
  } catch (error) {
    cameraError.value =
      error instanceof Error
        ? t('webcam.unavailableWithReason', { reason: error.message })
        : t('webcam.unavailableGeneric')
  } finally {
    isStarting.value = false
  }
})

onBeforeUnmount(() => {
  void stopScanner()
})
</script>

<template>
  <div class="rounded-xl border border-slate-200 bg-slate-50 p-4">
    <div class="mb-3 flex items-center justify-between">
      <p class="text-xs font-semibold text-slate-700">
        {{ t('webcam.title') }}
      </p>
      <button
        type="button"
        class="inline-flex items-center gap-1.5 rounded-md border border-slate-300 bg-white px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100 cursor-pointer"
        @click="emit('close')"
      >
        <CameraOff class="h-3.5 w-3.5" />
        {{ t('webcam.closeCamera') }}
      </button>
    </div>

    <div
      v-if="cameraError"
      role="alert"
      class="flex items-start gap-2 rounded-lg border border-amber-200 bg-amber-50 p-3 text-xs text-amber-900"
    >
      <AlertCircle class="mt-0.5 h-4 w-4 shrink-0 text-amber-700" />
      <span>{{ cameraError }}</span>
    </div>

    <p v-else-if="isStarting" class="py-6 text-center text-xs text-slate-500">
      {{ t('webcam.initializing') }}
    </p>

    <div
      :id="containerId"
      class="mx-auto max-w-sm overflow-hidden rounded-lg bg-slate-900"
    />
  </div>
</template>
