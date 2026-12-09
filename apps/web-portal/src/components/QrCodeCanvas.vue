<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import QRCode from 'qrcode'

const props = withDefaults(
  defineProps<{
    value: string
    size?: number
  }>(),
  {
    size: 200,
  },
)

const canvasRef = ref<HTMLCanvasElement | null>(null)
const errorMessage = ref<string | null>(null)

async function renderQr(): Promise<void> {
  if (!canvasRef.value || !props.value) {
    return
  }
  errorMessage.value = null
  try {
    await QRCode.toCanvas(canvasRef.value, props.value, {
      width: props.size,
      margin: 2,
      color: {
        dark: '#0f172a',
        light: '#ffffff',
      },
    })
  } catch {
    errorMessage.value = 'Unable to render QR code.'
  }
}

onMounted(renderQr)
watch(() => [props.value, props.size], renderQr)
</script>

<template>
  <div class="inline-flex flex-col items-center gap-2">
    <canvas
      v-if="!errorMessage"
      ref="canvasRef"
      class="rounded-md border border-slate-200 bg-white p-2"
      aria-label="Ticket QR code"
    />
    <p v-else class="text-xs text-rose-600">{{ errorMessage }}</p>
    <code class="max-w-[240px] truncate rounded bg-slate-100 px-2 py-1 text-[11px] text-slate-600">
      {{ value }}
    </code>
  </div>
</template>
