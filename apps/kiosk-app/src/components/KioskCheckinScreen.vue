<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import axios from 'axios'
import {
  AlertTriangle,
  Camera,
  Clock,
  FileText,
  LogOut,
  MapPin,
  RefreshCw,
  RotateCcw,
  ScanLine,
  SlidersHorizontal,
  Unlock,
  Wifi,
  WifiOff,
  X,
  XCircle,
} from 'lucide-vue-next'
import { extractApiError } from '@/api/client'
import { kioskApi } from '@/api/kioskApi'
import BadgePreviewModal from '@/components/BadgePreviewModal.vue'
import KioskLanguageBar from '@/components/KioskLanguageBar.vue'
import WebcamScanner from '@/components/WebcamScanner.vue'
import { getKioskIntlLocale } from '@/i18n'
import { offlineStore } from '@/services/offlineStore'
import { useKioskStore } from '@/stores/kiosk'
import type { CheckinBadge, ScanResult } from '@/types/kiosk'
import { generateVisitorBadgePdf } from '@/utils/badgePdf'

const AUTO_RESET_SECONDS = 5
const ONLINE_SCAN_TIMEOUT_MS = 3_000

const store = useKioskStore()
const { t, locale } = useI18n()

const scannerInputRef = ref<HTMLInputElement | null>(null)
const qrInput = ref('')
const manualInput = ref('')
const isScanning = ref(false)
const showOperatorPanel = ref(false)
const showWebcam = ref(false)
const autoOpenBadgeModal = ref(false)
const badgeModalOpen = ref(false)
const scanResult = ref<ScanResult>({ kind: 'idle' })

const resetSecondsLeft = ref(0)
let resetIntervalId: ReturnType<typeof setInterval> | null = null

const activeEvent = computed(() => store.lockedEvent)
const requiresBadgePrinting = computed(() => store.requiresBadgePrinting)
const approvedCount = computed(
  () => store.scanHistory.filter((item) => item.status === 'success').length,
)
const blockedCount = computed(
  () => store.scanHistory.filter((item) => item.status !== 'success').length,
)

const stageKey = computed(() => {
  if (isScanning.value) return 'checking'
  return scanResult.value.kind
})

function getBadgeRoleLabel(badge: CheckinBadge): string {
  return (badge.badge_label || badge.ticket_type_name || t('checkin.visitorFallback')).trim()
}

function revokeResultPdf(result: ScanResult): void {
  if (result.kind === 'success' && result.pdf) {
    URL.revokeObjectURL(result.pdf.blobUrl)
  }
}

function clearAutoResetTimer(): void {
  if (resetIntervalId !== null) {
    clearInterval(resetIntervalId)
    resetIntervalId = null
  }
  resetSecondsLeft.value = 0
}

function startAutoResetTimer(): void {
  clearAutoResetTimer()
  if (badgeModalOpen.value) {
    return
  }
  resetSecondsLeft.value = AUTO_RESET_SECONDS
  resetIntervalId = setInterval(() => {
    if (badgeModalOpen.value) {
      return
    }
    if (resetSecondsLeft.value <= 1) {
      resetForNextVisitor()
    } else {
      resetSecondsLeft.value -= 1
    }
  }, 1000)
}

function focusScannerInput(): void {
  if (badgeModalOpen.value || showOperatorPanel.value) {
    return
  }
  void nextTick(() => {
    scannerInputRef.value?.focus({ preventScroll: true })
  })
}

function handleCanvasPointerDown(event: PointerEvent): void {
  const target = event.target as HTMLElement | null
  if (target?.closest('button, input, select, textarea, a, dialog, [data-operator-panel]')) {
    return
  }
  focusScannerInput()
}

function formatTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return iso
  }
  return new Intl.DateTimeFormat(getKioskIntlLocale(), {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(date)
}

function resetForNextVisitor(): void {
  clearAutoResetTimer()
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  badgeModalOpen.value = false
  qrInput.value = ''
  focusScannerInput()
}

function isNetworkOrServerFailure(error: unknown): boolean {
  if (!axios.isAxiosError(error)) {
    return false
  }
  const status = error.response?.status
  return status === undefined || status >= 500
}

async function applySuccessfulCheckin(
  badge: CheckinBadge,
  token: string,
  eventTitle: string,
  shouldPrintBadge: boolean,
  scannedAt: string,
): Promise<void> {
  const pdf = shouldPrintBadge
    ? await generateVisitorBadgePdf(badge, eventTitle, token)
    : null

  scanResult.value = {
    kind: 'success',
    qrToken: token,
    badge,
    pdf,
    scannedAt,
  }

  const roleLabel = getBadgeRoleLabel(badge)
  store.recordScan({
    qrToken: token,
    status: 'success',
    label: badge.attendee_name,
    detail: badge.section ? `${roleLabel} · ${badge.section}` : roleLabel,
    timestamp: scannedAt,
  })

  if (shouldPrintBadge && autoOpenBadgeModal.value && pdf) {
    badgeModalOpen.value = true
  } else {
    startAutoResetTimer()
  }
}

function applyDuplicateCheckin(token: string, scannedAt: string): void {
  scanResult.value = {
    kind: 'already_checked_in',
    qrToken: token,
    message: t('checkin.duplicateMessage'),
    scannedAt,
  }
  store.recordScan({
    qrToken: token,
    status: 'already_checked_in',
    label: t('checkin.historyDuplicateLabel'),
    detail: t('checkin.duplicateTitle'),
    timestamp: scannedAt,
  })
  startAutoResetTimer()
}

function applyInvalidCheckin(token: string, code: string, scannedAt: string): void {
  scanResult.value = {
    kind: 'invalid',
    qrToken: token,
    code,
    message: t('checkin.invalidMessage'),
    scannedAt,
  }
  store.recordScan({
    qrToken: token,
    status: 'invalid',
    label: t('checkin.historyInvalidLabel'),
    detail: t('checkin.invalidTitle'),
    timestamp: scannedAt,
  })
  startAutoResetTimer()
}

async function runOfflineCheckin(
  eventId: string,
  eventTitle: string,
  shouldPrintBadge: boolean,
  token: string,
  scannedAt: string,
): Promise<void> {
  const localResult = await offlineStore.checkInOffline(eventId, token, scannedAt)
  await store.refreshOfflineStats(eventId)

  if (localResult.status === 'ok') {
    await applySuccessfulCheckin(
      localResult.badge,
      token,
      eventTitle,
      shouldPrintBadge,
      scannedAt,
    )
    return
  }

  if (localResult.status === 'already_checked_in') {
    applyDuplicateCheckin(token, scannedAt)
    return
  }

  applyInvalidCheckin(token, 'offline_not_found', scannedAt)
}

async function processQrToken(rawToken: string): Promise<void> {
  const token = rawToken.trim()
  const currentEvent = activeEvent.value
  if (!token || !currentEvent || isScanning.value) {
    return
  }

  clearAutoResetTimer()
  isScanning.value = true
  qrInput.value = ''
  manualInput.value = ''
  showWebcam.value = false
  revokeResultPdf(scanResult.value)

  const scannedAt = new Date().toISOString()
  const shouldPrintBadge = currentEvent.settings.requires_badge_printing

  try {
    const browserOnline = typeof navigator === 'undefined' ? store.isOnline : navigator.onLine
    store.isOnline = browserOnline

    if (!browserOnline) {
      await runOfflineCheckin(
        currentEvent.id,
        currentEvent.title,
        shouldPrintBadge,
        token,
        scannedAt,
      )
      return
    }

    try {
      const badge = await kioskApi.scanCheckin(token, currentEvent.id, {
        timeoutMs: ONLINE_SCAN_TIMEOUT_MS,
      })
      try {
        await offlineStore.markLocalCheckedIn(currentEvent.id, token, badge.checked_in_at)
      } catch {
        // Best-effort local cache update after live check-in.
      }
      await applySuccessfulCheckin(
        badge,
        token,
        currentEvent.title,
        shouldPrintBadge,
        scannedAt,
      )
    } catch (error) {
      if (isNetworkOrServerFailure(error)) {
        await runOfflineCheckin(
          currentEvent.id,
          currentEvent.title,
          shouldPrintBadge,
          token,
          scannedAt,
        )
        return
      }

      const parsed = extractApiError(error)
      if (parsed.status === 409 || parsed.code === 'already_checked_in') {
        try {
          await offlineStore.markLocalCheckedIn(currentEvent.id, token, scannedAt)
        } catch {
          // Best-effort local cache backfill.
        }
        applyDuplicateCheckin(token, scannedAt)
      } else {
        applyInvalidCheckin(token, parsed.code, scannedAt)
      }
    }
  } finally {
    isScanning.value = false
    if (!badgeModalOpen.value) {
      focusScannerInput()
    }
  }
}

function handleHiddenScannerSubmit(): void {
  void processQrToken(qrInput.value)
}

function handleManualSubmit(): void {
  showOperatorPanel.value = false
  void processQrToken(manualInput.value)
}

function handleWebcamScan(decodedToken: string): void {
  showWebcam.value = false
  showOperatorPanel.value = false
  void processQrToken(decodedToken)
}

function handleOpenBadgeModal(): void {
  clearAutoResetTimer()
  badgeModalOpen.value = true
}

function handleBadgeModalClose(): void {
  badgeModalOpen.value = false
  if (scanResult.value.kind === 'success') {
    startAutoResetTimer()
  }
  focusScannerInput()
}

function handleSwitchEvent(): void {
  clearAutoResetTimer()
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  store.unlockEvent()
}

async function handleSignOut(): Promise<void> {
  clearAutoResetTimer()
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  await store.logout()
}

watch(showOperatorPanel, (isOpen) => {
  if (!isOpen) {
    focusScannerInput()
  }
})

watch(locale, () => {
  focusScannerInput()
})

onMounted(() => {
  store.startOfflineSyncLoops()
  void store.refreshOfflineStats()
  focusScannerInput()
})

onBeforeUnmount(() => {
  store.stopOfflineSyncLoops()
  clearAutoResetTimer()
  revokeResultPdf(scanResult.value)
})
</script>

<template>
  <div
    v-if="activeEvent"
    class="min-h-screen bg-slate-50 text-slate-900 flex flex-col"
    @pointerdown="handleCanvasPointerDown"
  >
    <!-- Minimalist Top Bar: Event Title + 8-Language Selector + Subtle Operator Trigger -->
    <header class="border-b border-slate-200 bg-white">
      <div class="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-4 px-6 py-4">
        <div class="flex min-w-0 items-center gap-3">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl bg-slate-900 text-white"
          >
            <ScanLine class="h-5 w-5" />
          </div>
          <div class="min-w-0">
            <h1 class="truncate text-lg font-semibold tracking-tight text-slate-900">
              {{ activeEvent.title }}
            </h1>
            <p
              v-if="activeEvent.venue"
              class="flex items-center gap-1 truncate text-xs text-slate-500"
            >
              <MapPin class="h-3.5 w-3.5 shrink-0 text-slate-400" />
              <span class="truncate">{{ activeEvent.venue }}</span>
            </p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2.5">
          <KioskLanguageBar />

          <button
            type="button"
            :aria-expanded="showOperatorPanel"
            :aria-label="t('checkin.operatorControls')"
            :title="t('checkin.operatorControls')"
            class="relative inline-flex h-10 w-10 items-center justify-center rounded-xl border border-slate-200 bg-white text-slate-500 hover:border-slate-300 hover:bg-slate-50 hover:text-slate-900 cursor-pointer"
            @click="showOperatorPanel = !showOperatorPanel"
          >
            <SlidersHorizontal class="h-4 w-4" />
            <span
              v-if="!store.isOnline"
              :title="t('checkin.statusOffline')"
              class="absolute -end-1 -top-1 h-2.5 w-2.5 rounded-full border-2 border-white bg-amber-500"
            />
            <span
              v-else-if="store.isSyncing || store.pendingSyncCount > 0"
              :title="t('checkin.statusSyncing')"
              class="absolute -end-1 -top-1 h-2.5 w-2.5 rounded-full border-2 border-white bg-sky-500"
              :class="{ 'animate-pulse': store.isSyncing }"
            />
          </button>
        </div>
      </div>
    </header>

    <!-- Always-ready hidden barcode wedge scanner input -->
    <form class="sr-only" @submit.prevent="handleHiddenScannerSubmit">
      <label for="kiosk-scanner-input">{{ t('checkin.scannerInputAria') }}</label>
      <input
        id="kiosk-scanner-input"
        ref="scannerInputRef"
        v-model="qrInput"
        type="text"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        :disabled="isScanning"
        tabindex="0"
      />
    </form>

    <!-- Centered Visitor Self-Service Canvas -->
    <main class="mx-auto flex w-full max-w-3xl flex-1 flex-col items-center justify-center px-6 py-10">
      <Transition name="kiosk-stage" mode="out-in">
        <!-- Verifying State -->
        <section
          v-if="stageKey === 'checking'"
          key="checking"
          role="status"
          aria-live="polite"
          class="flex w-full flex-col items-center rounded-2xl border border-slate-200 bg-white px-8 py-16 text-center shadow-xs"
        >
          <div class="relative flex h-24 w-24 items-center justify-center">
            <div class="h-14 w-14 rounded-full border-4 border-slate-200 border-t-slate-900 animate-spin" />
          </div>
          <h2 class="mt-6 text-2xl font-semibold tracking-tight text-slate-900">
            {{ t('checkin.checking') }}
          </h2>
        </section>

        <!-- Idle / Scan Prompt State -->
        <section
          v-else-if="scanResult.kind === 'idle'"
          key="idle"
          class="flex w-full flex-col items-center rounded-2xl border border-slate-200 bg-white px-8 py-14 text-center shadow-xs sm:px-12 sm:py-16"
        >
          <!-- Animated Pulsing QR Scan Frame -->
          <div class="relative flex h-36 w-36 items-center justify-center" aria-hidden="true">
            <span
              class="kiosk-ring-pulse absolute inset-0 rounded-3xl border-2 border-slate-300"
            />
            <div
              class="relative flex h-28 w-28 items-center justify-center overflow-hidden rounded-2xl border border-slate-200 bg-slate-50"
            >
              <!-- Crisp Corner Brackets + Minimal QR Glyph -->
              <svg
                viewBox="0 0 96 96"
                fill="none"
                class="h-24 w-24 text-slate-900"
              >
                <!-- Corner viewfinder brackets -->
                <path
                  d="M12 28V16a4 4 0 0 1 4-4h12M84 28V16a4 4 0 0 0-4-4H68M12 68v12a4 4 0 0 0 4 4h12M84 68v12a4 4 0 0 1-4 4H68"
                  stroke="currentColor"
                  stroke-width="3.5"
                  stroke-linecap="round"
                />
                <!-- Stylized minimal QR squares -->
                <rect x="24" y="24" width="18" height="18" rx="3" stroke="currentColor" stroke-width="3" />
                <rect x="30" y="30" width="6" height="6" rx="1" fill="currentColor" />
                <rect x="54" y="24" width="18" height="18" rx="3" stroke="currentColor" stroke-width="3" />
                <rect x="60" y="30" width="6" height="6" rx="1" fill="currentColor" />
                <rect x="24" y="54" width="18" height="18" rx="3" stroke="currentColor" stroke-width="3" />
                <rect x="30" y="60" width="6" height="6" rx="1" fill="currentColor" />
                <rect x="54" y="54" width="7" height="7" rx="1.5" fill="currentColor" />
                <rect x="65" y="54" width="7" height="7" rx="1.5" fill="currentColor" />
                <rect x="54" y="65" width="7" height="7" rx="1.5" fill="currentColor" />
                <rect x="65" y="65" width="7" height="7" rx="1.5" fill="currentColor" />
              </svg>

              <!-- Subtle animated scan line -->
              <div
                class="kiosk-scan-beam pointer-events-none absolute inset-x-3 h-0.5 rounded-full bg-slate-900/75"
              />
            </div>
          </div>

          <h2 class="mt-8 text-3xl font-semibold tracking-tight text-slate-900 sm:text-4xl">
            {{ t('checkin.idleTitle') }}
          </h2>
          <p class="mt-3 max-w-md text-base text-slate-600 sm:text-lg">
            {{ t('checkin.idleSubtitle') }}
          </p>
          <p
            v-if="requiresBadgePrinting"
            class="mt-4 inline-flex items-center gap-2 rounded-full border border-slate-200 bg-slate-50 px-4 py-1.5 text-sm text-slate-600"
          >
            {{ t('checkin.idleBadgeHint') }}
          </p>
        </section>

        <!-- Success State -->
        <section
          v-else-if="scanResult.kind === 'success'"
          key="success"
          role="status"
          aria-live="polite"
          class="flex w-full flex-col items-center rounded-2xl border border-emerald-200 bg-white px-8 py-12 text-center shadow-xs sm:px-12 sm:py-14"
        >
          <!-- Animated Checkmark -->
          <div
            class="kiosk-pop-in flex h-20 w-20 items-center justify-center rounded-full bg-emerald-600 text-white"
            aria-hidden="true"
          >
            <svg viewBox="0 0 48 48" fill="none" class="h-11 w-11">
              <path
                d="M12 25l8.5 8.5L36 16"
                stroke="currentColor"
                stroke-width="4.2"
                stroke-linecap="round"
                stroke-linejoin="round"
                class="kiosk-check-path"
              />
            </svg>
          </div>

          <!-- Warm Greeting -->
          <h2 class="mt-6 text-3xl font-semibold tracking-tight text-slate-900 sm:text-4xl">
            {{ t('checkin.welcome', { name: scanResult.badge.attendee_name }) }}
          </h2>

          <p
            v-if="scanResult.badge.attendee_title || scanResult.badge.attendee_company"
            class="mt-2 text-base text-slate-600"
          >
            <template v-if="scanResult.badge.attendee_title">
              {{ scanResult.badge.attendee_title }}
            </template>
            <template
              v-if="scanResult.badge.attendee_title && scanResult.badge.attendee_company"
            >
              ·
            </template>
            <template v-if="scanResult.badge.attendee_company">
              {{ scanResult.badge.attendee_company }}
            </template>
          </p>

          <!-- Badge Label & Section Pills -->
          <div class="mt-5 flex flex-wrap items-center justify-center gap-2">
            <span
              class="inline-flex items-center rounded-lg bg-slate-900 px-4 py-1.5 text-sm font-semibold text-white"
            >
              {{ getBadgeRoleLabel(scanResult.badge) }}
            </span>
            <span
              v-if="scanResult.badge.section"
              class="inline-flex items-center rounded-lg border border-slate-200 bg-slate-50 px-3.5 py-1.5 text-sm font-medium text-slate-800"
            >
              {{ scanResult.badge.section }}
            </span>
          </div>

          <!-- Badge Printing Instruction vs Fast Entry Instruction -->
          <div
            v-if="requiresBadgePrinting"
            class="mt-8 flex w-full max-w-md flex-col items-center rounded-xl border border-emerald-200 bg-emerald-50/70 px-6 py-5"
          >
            <!-- Subtle animated badge & lanyard icon -->
            <div class="kiosk-badge-float text-emerald-700" aria-hidden="true">
              <svg viewBox="0 0 64 64" fill="none" class="h-12 w-12">
                <path
                  d="M24 8l8 12 8-12"
                  stroke="currentColor"
                  stroke-width="2.5"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
                <rect
                  x="16"
                  y="20"
                  width="32"
                  height="36"
                  rx="4"
                  stroke="currentColor"
                  stroke-width="2.5"
                  fill="white"
                />
                <rect x="27" y="24" width="10" height="3" rx="1.5" fill="currentColor" />
                <line
                  x1="23"
                  y1="35"
                  x2="41"
                  y2="35"
                  stroke="currentColor"
                  stroke-width="2.5"
                  stroke-linecap="round"
                />
                <line
                  x1="26"
                  y1="43"
                  x2="38"
                  y2="43"
                  stroke="currentColor"
                  stroke-width="2"
                  stroke-linecap="round"
                  opacity="0.6"
                />
              </svg>
            </div>
            <p class="mt-2.5 text-lg font-medium text-emerald-950">
              {{ t('checkin.takeBadgeInstruction') }}
            </p>
          </div>

          <div
            v-else
            class="mt-8 w-full max-w-md rounded-xl border border-emerald-200 bg-emerald-50/70 px-6 py-5"
          >
            <p class="text-lg font-medium text-emerald-950">
              {{ t('checkin.entryApprovedInstruction') }}
            </p>
          </div>

          <!-- Action Buttons -->
          <div class="mt-8 flex flex-wrap items-center justify-center gap-3">
            <button
              v-if="requiresBadgePrinting && scanResult.pdf"
              type="button"
              class="inline-flex min-h-12 items-center justify-center gap-2 rounded-xl border border-slate-300 bg-white px-5 text-sm font-medium text-slate-800 hover:bg-slate-50 cursor-pointer"
              @click="handleOpenBadgeModal"
            >
              <FileText class="h-4 w-4" />
              {{ t('checkin.previewBadge') }}
            </button>

            <button
              type="button"
              class="inline-flex min-h-12 items-center justify-center gap-2 rounded-xl bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
              @click="resetForNextVisitor"
            >
              <RotateCcw class="h-4 w-4" />
              {{ t('checkin.nextVisitor') }}
            </button>
          </div>

          <!-- Subtle Auto-Reset Countdown -->
          <div v-if="resetSecondsLeft > 0" class="mt-6 w-full max-w-xs">
            <div class="h-1 w-full overflow-hidden rounded-full bg-slate-100">
              <div
                class="h-full origin-start rounded-full bg-emerald-500 transition-transform duration-1000 ease-linear"
                :style="{ transform: `scaleX(${resetSecondsLeft / AUTO_RESET_SECONDS})` }"
              />
            </div>
            <p class="mt-2 text-xs text-slate-400">
              {{ t('checkin.autoResetSeconds', { seconds: resetSecondsLeft }) }}
            </p>
          </div>
        </section>

        <!-- Error State: Duplicate / Already Used -->
        <section
          v-else-if="scanResult.kind === 'already_checked_in'"
          key="already_checked_in"
          role="alert"
          aria-live="assertive"
          class="flex w-full flex-col items-center rounded-2xl border border-amber-200 bg-white px-8 py-14 text-center shadow-xs sm:px-12"
        >
          <div
            class="kiosk-pop-in flex h-20 w-20 items-center justify-center rounded-full bg-amber-100 text-amber-700"
          >
            <AlertTriangle class="h-10 w-10" />
          </div>
          <h2 class="mt-6 text-2xl font-semibold tracking-tight text-slate-900 sm:text-3xl">
            {{ t('checkin.duplicateTitle') }}
          </h2>
          <p class="mt-3 max-w-md text-base text-slate-600 sm:text-lg">
            {{ t('checkin.duplicateMessage') }}
          </p>

          <button
            type="button"
            class="mt-8 inline-flex min-h-12 items-center justify-center gap-2 rounded-xl bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
            @click="resetForNextVisitor"
          >
            <RotateCcw class="h-4 w-4" />
            {{ t('checkin.nextVisitor') }}
          </button>

          <div v-if="resetSecondsLeft > 0" class="mt-6 w-full max-w-xs">
            <div class="h-1 w-full overflow-hidden rounded-full bg-slate-100">
              <div
                class="h-full origin-start rounded-full bg-amber-500 transition-transform duration-1000 ease-linear"
                :style="{ transform: `scaleX(${resetSecondsLeft / AUTO_RESET_SECONDS})` }"
              />
            </div>
            <p class="mt-2 text-xs text-slate-400">
              {{ t('checkin.autoResetSeconds', { seconds: resetSecondsLeft }) }}
            </p>
          </div>
        </section>

        <!-- Error State: Invalid QR -->
        <section
          v-else-if="scanResult.kind === 'invalid'"
          key="invalid"
          role="alert"
          aria-live="assertive"
          class="flex w-full flex-col items-center rounded-2xl border border-rose-200 bg-white px-8 py-14 text-center shadow-xs sm:px-12"
        >
          <div
            class="kiosk-pop-in flex h-20 w-20 items-center justify-center rounded-full bg-rose-100 text-rose-700"
          >
            <XCircle class="h-10 w-10" />
          </div>
          <h2 class="mt-6 text-2xl font-semibold tracking-tight text-slate-900 sm:text-3xl">
            {{ t('checkin.invalidTitle') }}
          </h2>
          <p class="mt-3 max-w-md text-base text-slate-600 sm:text-lg">
            {{ t('checkin.invalidMessage') }}
          </p>

          <button
            type="button"
            class="mt-8 inline-flex min-h-12 items-center justify-center gap-2 rounded-xl bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
            @click="resetForNextVisitor"
          >
            <RotateCcw class="h-4 w-4" />
            {{ t('checkin.tryAgain') }}
          </button>

          <div v-if="resetSecondsLeft > 0" class="mt-6 w-full max-w-xs">
            <div class="h-1 w-full overflow-hidden rounded-full bg-slate-100">
              <div
                class="h-full origin-start rounded-full bg-rose-500 transition-transform duration-1000 ease-linear"
                :style="{ transform: `scaleX(${resetSecondsLeft / AUTO_RESET_SECONDS})` }"
              />
            </div>
            <p class="mt-2 text-xs text-slate-400">
              {{ t('checkin.autoResetSeconds', { seconds: resetSecondsLeft }) }}
            </p>
          </div>
        </section>
      </Transition>
    </main>

    <!-- Discreet Operator Drawer (Manual QR, Camera, History, Switch Event, Sign Out) -->
    <div
      v-if="showOperatorPanel"
      data-operator-panel
      class="fixed inset-0 z-40 flex justify-end bg-slate-950/35"
      @click.self="showOperatorPanel = false"
    >
      <aside
        class="flex h-full w-full max-w-md flex-col border-s border-slate-200 bg-white shadow-xl"
      >
        <div class="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <div>
            <h2 class="text-base font-semibold text-slate-900">
              {{ t('checkin.operatorControls') }}
            </h2>
            <p v-if="store.user" class="text-xs text-slate-500">
              {{ store.user.name }} · {{ t(`roles.${store.user.role}`) }}
            </p>
          </div>
          <button
            type="button"
            :aria-label="t('checkin.closeOperatorMenu')"
            class="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 text-slate-600 hover:bg-slate-100 hover:text-slate-900 cursor-pointer"
            @click="showOperatorPanel = false"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <div class="flex-1 space-y-5 overflow-y-auto p-5">
          <!-- Connection & Offline Readiness Status -->
          <div class="space-y-3 rounded-xl border border-slate-200 bg-slate-50 p-3.5">
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-medium text-slate-600">
                {{ t('checkin.connectionStatus') }}
              </span>
              <span
                class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
                :class="
                  store.isSyncing
                    ? 'bg-sky-100 text-sky-800'
                    : store.isOnline
                      ? 'bg-emerald-100 text-emerald-800'
                      : 'bg-amber-100 text-amber-800'
                "
              >
                <Wifi v-if="store.isOnline" class="h-3.5 w-3.5" />
                <WifiOff v-else class="h-3.5 w-3.5" />
                {{
                  store.isSyncing
                    ? t('checkin.statusSyncing')
                    : store.isOnline
                      ? t('checkin.statusOnline')
                      : t('checkin.statusOffline')
                }}
              </span>
            </div>

            <div class="grid grid-cols-2 gap-2.5">
              <div class="rounded-lg border border-slate-200 bg-white px-3 py-2">
                <p class="text-xs text-slate-500">{{ t('checkin.cachedPasses') }}</p>
                <p class="mt-0.5 text-lg font-semibold text-slate-900">
                  {{ store.cachedPassCount }}
                </p>
              </div>
              <div class="rounded-lg border border-slate-200 bg-white px-3 py-2">
                <p class="text-xs text-slate-500">{{ t('checkin.pendingSync') }}</p>
                <p
                  class="mt-0.5 text-lg font-semibold"
                  :class="store.pendingSyncCount > 0 ? 'text-amber-700' : 'text-slate-900'"
                >
                  {{ store.pendingSyncCount }}
                </p>
              </div>
            </div>

            <p v-if="!store.isOnline" class="text-xs text-amber-800">
              {{ t('checkin.offlineModeHint') }}
            </p>

            <button
              type="button"
              :disabled="!store.isOnline || store.isSyncing"
              class="inline-flex min-h-9 w-full items-center justify-center gap-2 rounded-lg border border-slate-300 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer"
              @click="store.syncNow()"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': store.isSyncing }" />
              {{ store.isSyncing ? t('checkin.syncingNow') : t('checkin.syncNow') }}
            </button>
          </div>

          <!-- Manual QR Input -->
          <form class="space-y-2" @submit.prevent="handleManualSubmit">
            <label for="operator-manual-qr" class="block text-xs font-medium text-slate-700">
              {{ t('checkin.manualEntryLabel') }}
            </label>
            <div class="flex gap-2">
              <input
                id="operator-manual-qr"
                v-model="manualInput"
                type="text"
                autocomplete="off"
                autocapitalize="off"
                spellcheck="false"
                :placeholder="t('checkin.manualEntryPlaceholder')"
                class="min-h-10 flex-1 rounded-lg border border-slate-300 bg-white px-3 font-mono text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
              <button
                type="submit"
                :disabled="!manualInput.trim() || isScanning"
                class="rounded-lg bg-slate-900 px-4 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50 cursor-pointer"
              >
                {{ t('checkin.checkInAction') }}
              </button>
            </div>
          </form>

          <!-- Camera & Badge Preview Options -->
          <div class="space-y-3 rounded-xl border border-slate-200 bg-slate-50 p-3.5">
            <button
              type="button"
              class="inline-flex min-h-10 w-full items-center justify-center gap-2 rounded-lg border border-slate-300 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-100 cursor-pointer"
              @click="showWebcam = !showWebcam"
            >
              <Camera class="h-4 w-4" />
              {{ showWebcam ? t('checkin.hideCamera') : t('checkin.webcamScanner') }}
            </button>

            <label
              v-if="requiresBadgePrinting"
              class="flex items-center gap-2 text-xs font-medium text-slate-700 cursor-pointer"
            >
              <input
                v-model="autoOpenBadgeModal"
                type="checkbox"
                class="h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
              />
              <span>{{ t('checkin.autoOpenBadge') }}</span>
            </label>

            <WebcamScanner
              v-if="showWebcam"
              @scanned="handleWebcamScan"
              @close="showWebcam = false"
            />
          </div>

          <!-- Session Metrics -->
          <div class="grid grid-cols-2 gap-3">
            <div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
              <p class="text-xs font-medium text-slate-500">{{ t('checkin.checkedInCount') }}</p>
              <p class="mt-1 text-2xl font-bold text-emerald-700">
                {{ approvedCount }}
              </p>
            </div>
            <div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
              <p class="text-xs font-medium text-slate-500">{{ t('checkin.blockedCount') }}</p>
              <p class="mt-1 text-2xl font-bold text-slate-900">
                {{ blockedCount }}
              </p>
            </div>
          </div>

          <!-- Recent Scans -->
          <div>
            <div class="mb-2 flex items-center justify-between">
              <h3 class="text-xs font-semibold text-slate-600">
                {{ t('checkin.recentScans') }}
              </h3>
              <span class="text-xs text-slate-400">
                {{ t('checkin.loggedCount', { count: store.scanHistory.length }) }}
              </span>
            </div>

            <div
              v-if="store.scanHistory.length === 0"
              class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-200 py-8 text-center text-xs text-slate-400"
            >
              <Clock class="mb-2 h-5 w-5" />
              {{ t('checkin.noScansYet') }}
            </div>

            <ul v-else class="space-y-2">
              <li
                v-for="item in store.scanHistory"
                :key="item.id"
                class="rounded-lg border border-slate-200 bg-slate-50/70 p-3"
              >
                <div class="flex items-center justify-between gap-2">
                  <span
                    class="inline-flex items-center gap-1.5 text-xs font-semibold"
                    :class="{
                      'text-emerald-700': item.status === 'success',
                      'text-amber-700': item.status === 'already_checked_in',
                      'text-rose-700': item.status === 'invalid',
                    }"
                  >
                    <span
                      class="h-2 w-2 rounded-full"
                      :class="{
                        'bg-emerald-600': item.status === 'success',
                        'bg-amber-600': item.status === 'already_checked_in',
                        'bg-rose-600': item.status === 'invalid',
                      }"
                    />
                    {{ item.label }}
                  </span>
                  <span class="font-mono text-[11px] text-slate-400">
                    {{ formatTime(item.timestamp) }}
                  </span>
                </div>
                <p class="mt-1 truncate text-xs text-slate-600">
                  {{ item.detail }}
                </p>
              </li>
            </ul>
          </div>
        </div>

        <div class="flex items-center gap-2 border-t border-slate-200 p-4">
          <button
            type="button"
            class="inline-flex min-h-10 flex-1 items-center justify-center gap-2 rounded-lg border border-slate-300 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="handleSwitchEvent"
          >
            <Unlock class="h-4 w-4" />
            {{ t('checkin.switchEvent') }}
          </button>
          <button
            type="button"
            class="inline-flex min-h-10 flex-1 items-center justify-center gap-2 rounded-lg border border-slate-300 bg-white px-3 text-xs font-semibold text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="handleSignOut"
          >
            <LogOut class="h-4 w-4" />
            {{ t('checkin.signOut') }}
          </button>
        </div>
      </aside>
    </div>

    <BadgePreviewModal
      v-if="requiresBadgePrinting"
      :open="badgeModalOpen && scanResult.kind === 'success' && scanResult.pdf !== null"
      :event-title="activeEvent.title"
      :badge="scanResult.kind === 'success' ? scanResult.badge : null"
      :pdf="scanResult.kind === 'success' ? scanResult.pdf : null"
      @close="handleBadgeModalClose"
      @next-visitor="resetForNextVisitor"
    />
  </div>
</template>
