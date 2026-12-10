<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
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

const { t } = useI18n()
const canvasRef = ref<HTMLCanvasElement | null>(null)
const hasRenderError = ref(false)

async function renderQr(): Promise<void> {
  if (!canvasRef.value || !props.value) {
    return
  }
  hasRenderError.value = false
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
    hasRenderError.value = true
  }
}

onMounted(renderQr)
watch(() => [props.value, props.size], renderQr)
</script>

<template>
  <div class="inline-flex flex-col items-center gap-2">
    <canvas
      v-if="!hasRenderError"
      ref="canvasRef"
      class="rounded-md border border-slate-200 bg-white p-2"
      :aria-label="t('common.qrCodeAria')"
    />
    <p v-else class="text-xs text-rose-600">{{ t('common.qrRenderError') }}</p>
    <code class="max-w-[240px] truncate rounded bg-slate-100 px-2 py-1 text-[11px] text-slate-600">
      {{ value }}
    </code>
  </div>
</template>
