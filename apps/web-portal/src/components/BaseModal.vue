<script setup lang="ts">
import { onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { X } from 'lucide-vue-next'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    maxWidthClass?: string
  }>(),
  {
    maxWidthClass: 'max-w-lg',
  },
)

const emit = defineEmits<{
  close: []
}>()

const dialogRef = ref<HTMLDialogElement | null>(null)
const titleId = useId()
const { t } = useI18n()
let pressedOutside = false

function isOutsideDialog(e: PointerEvent, dialog: HTMLDialogElement): boolean {
  const rect = dialog.getBoundingClientRect()
  return e.clientX < rect.left || e.clientX > rect.right || e.clientY < rect.top || e.clientY > rect.bottom
}

function handlePointerDown(e: PointerEvent): void {
  const dialog = dialogRef.value
  if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return
  pressedOutside = isOutsideDialog(e, dialog)
}

function handlePointerUp(e: PointerEvent): void {
  const dialog = dialogRef.value
  if (!dialog || 'closedBy' in HTMLDialogElement.prototype) return
  if (pressedOutside && isOutsideDialog(e, dialog)) {
    dialog.close()
  }
  pressedOutside = false
}

function handleNativeClose(): void {
  if (dialogRef.value) {
    dialogRef.value.returnValue = ''
  }
  if (props.open) {
    emit('close')
  }
}

watch(
  () => props.open,
  (isOpen) => {
    const dialog = dialogRef.value
    if (!dialog) return
    if (isOpen && !dialog.open) {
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
</script>

<template>
  <dialog
    ref="dialogRef"
    closedby="any"
    :aria-labelledby="titleId"
    :class="[
      'm-auto max-h-[90vh] w-[calc(100%-2rem)] overflow-hidden rounded-lg border border-slate-200 bg-white p-0 text-slate-900 shadow-lg open:flex open:flex-col',
      maxWidthClass,
    ]"
    @close="handleNativeClose"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
  >
    <div class="flex shrink-0 items-center justify-between border-b border-slate-200 px-5 py-4">
      <h1 :id="titleId" class="text-base font-semibold text-slate-900">
        {{ title }}
      </h1>
      <button
        type="button"
        :aria-label="t('common.closeModal')"
        class="rounded-md p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900 focus-visible:outline-2 focus-visible:outline-slate-900 cursor-pointer"
        @click="emit('close')"
      >
        <X class="h-4 w-4" />
      </button>
    </div>
    <div class="min-h-0 flex-1 overflow-y-auto overscroll-contain p-5">
      <slot />
    </div>
  </dialog>
</template>
