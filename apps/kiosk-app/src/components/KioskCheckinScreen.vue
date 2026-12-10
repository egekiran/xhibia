<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import {
  AlertTriangle,
  Camera,
  CheckCircle2,
  Clock,
  FileText,
  Keyboard,
  Lock,
  LogOut,
  MapPin,
  Printer,
  RotateCcw,
  ScanLine,
  Unlock,
  XCircle,
  Zap,
} from 'lucide-vue-next'
import { extractApiError } from '@/api/client'
import { kioskApi } from '@/api/kioskApi'
import BadgePreviewModal from '@/components/BadgePreviewModal.vue'
import WebcamScanner from '@/components/WebcamScanner.vue'
import { useKioskStore } from '@/stores/kiosk'
import type { CheckinBadge, ScanResult } from '@/types/kiosk'
import { generateVisitorBadgePdf } from '@/utils/badgePdf'

const store = useKioskStore()

const scannerInputRef = ref<HTMLInputElement | null>(null)
const qrInput = ref('')
const isScanning = ref(false)
const showWebcam = ref(false)
const autoOpenBadgeModal = ref(true)
const badgeModalOpen = ref(false)
const scanResult = ref<ScanResult>({ kind: 'idle' })

const activeEvent = computed(() => store.lockedEvent)
const requiresBadgePrinting = computed(() => store.requiresBadgePrinting)
const approvedCount = computed(
  () => store.scanHistory.filter((item) => item.status === 'success').length,
)
const blockedCount = computed(
  () => store.scanHistory.filter((item) => item.status !== 'success').length,
)

function getBadgeRoleLabel(badge: CheckinBadge): string {
  return (badge.badge_label || badge.ticket_type_name || 'Visitor').trim()
}

function revokeResultPdf(result: ScanResult): void {
  if (result.kind === 'success' && result.pdf) {
    URL.revokeObjectURL(result.pdf.blobUrl)
  }
}

function focusScannerInput(): void {
  void nextTick(() => {
    scannerInputRef.value?.focus()
  })
}

function formatTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return iso
  }
  return new Intl.DateTimeFormat('en-US', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(date)
}

function formatDateTime(iso: string): string {
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) {
    return iso
  }
  return new Intl.DateTimeFormat('en-US', {
    dateStyle: 'medium',
    timeStyle: 'medium',
  }).format(date)
}

function resetForNextVisitor(): void {
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  badgeModalOpen.value = false
  qrInput.value = ''
  focusScannerInput()
}

async function processQrToken(rawToken: string): Promise<void> {
  const token = rawToken.trim()
  const currentEvent = activeEvent.value
  if (!token || !currentEvent || isScanning.value) {
    return
  }

  isScanning.value = true
  qrInput.value = ''
  showWebcam.value = false
  revokeResultPdf(scanResult.value)

  const scannedAt = new Date().toISOString()

  try {
    const badge = await kioskApi.scanCheckin(token, currentEvent.id)
    const shouldPrintBadge = currentEvent.settings.requires_badge_printing
    const pdf = shouldPrintBadge
      ? await generateVisitorBadgePdf(badge, currentEvent.title, token)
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

    if (shouldPrintBadge && autoOpenBadgeModal.value) {
      badgeModalOpen.value = true
    }
  } catch (error) {
    const parsed = extractApiError(error)

    if (parsed.status === 409 || parsed.code === 'already_checked_in') {
      scanResult.value = {
        kind: 'already_checked_in',
        qrToken: token,
        message: parsed.message || 'Badge already printed / ticket already checked in.',
        scannedAt,
      }
      store.recordScan({
        qrToken: token,
        status: 'already_checked_in',
        label: 'Duplicate Scan Blocked',
        detail: 'Already checked in (409)',
        timestamp: scannedAt,
      })
    } else {
      scanResult.value = {
        kind: 'invalid',
        qrToken: token,
        code: parsed.code,
        message: parsed.message || 'Invalid ticket for this event.',
        scannedAt,
      }
      store.recordScan({
        qrToken: token,
        status: 'invalid',
        label: 'Invalid Ticket',
        detail: parsed.message,
        timestamp: scannedAt,
      })
    }
  } finally {
    isScanning.value = false
    if (!badgeModalOpen.value) {
      focusScannerInput()
    }
  }
}

function handleFormSubmit(): void {
  void processQrToken(qrInput.value)
}

function handleWebcamScan(decodedToken: string): void {
  showWebcam.value = false
  void processQrToken(decodedToken)
}

function handleBadgeModalClose(): void {
  badgeModalOpen.value = false
  focusScannerInput()
}

function handleSwitchEvent(): void {
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  store.unlockEvent()
}

async function handleSignOut(): Promise<void> {
  revokeResultPdf(scanResult.value)
  scanResult.value = { kind: 'idle' }
  await store.logout()
}

onMounted(() => {
  focusScannerInput()
})

onBeforeUnmount(() => {
  revokeResultPdf(scanResult.value)
})
</script>

<template>
  <div v-if="activeEvent" class="min-h-screen bg-slate-50 text-slate-900 flex flex-col">
    <!-- Top Operator Bar -->
    <header class="border-b border-slate-200 bg-white">
      <div class="mx-auto flex max-w-7xl flex-wrap items-center justify-between gap-4 px-6 py-4">
        <div class="flex items-center gap-3.5">
          <div
            class="flex h-11 w-11 items-center justify-center rounded-lg bg-slate-900 text-white"
          >
            <ScanLine class="h-5 w-5" />
          </div>
          <div>
            <div class="flex flex-wrap items-center gap-2">
              <h1 class="text-lg font-bold tracking-tight text-slate-900">
                {{ activeEvent.title }}
              </h1>
              <span
                class="inline-flex items-center gap-1 rounded-md border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-xs font-semibold text-emerald-800"
              >
                <Lock class="h-3 w-3" />
                KIOSK LOCKED
              </span>
              <span
                class="inline-flex items-center gap-1 rounded-md border px-2 py-0.5 text-xs font-medium"
                :class="
                  requiresBadgePrinting
                    ? 'border-slate-200 bg-slate-100 text-slate-700'
                    : 'border-teal-200 bg-teal-50 text-teal-800'
                "
              >
                <Printer v-if="requiresBadgePrinting" class="h-3 w-3" />
                <Zap v-else class="h-3 w-3" />
                {{ requiresBadgePrinting ? 'Badge Printing Mode' : 'Fast QR Entry Mode' }}
              </span>
            </div>
            <p class="mt-0.5 flex items-center gap-1.5 text-xs text-slate-500">
              <MapPin v-if="activeEvent.venue" class="h-3.5 w-3.5" />
              <span>{{ activeEvent.venue || activeEvent.slug }}</span>
              <span aria-hidden="true">·</span>
              <span>Operator: {{ store.user?.name }} ({{ store.user?.role }})</span>
            </p>
          </div>
        </div>

        <div class="flex items-center gap-2.5">
          <button
            type="button"
            class="inline-flex min-h-11 items-center gap-2 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="handleSwitchEvent"
          >
            <Unlock class="h-4 w-4" />
            Switch Event
          </button>
          <button
            type="button"
            class="inline-flex min-h-11 items-center gap-2 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="handleSignOut"
          >
            <LogOut class="h-4 w-4" />
            Sign Out
          </button>
        </div>
      </div>
    </header>

    <!-- Main Kiosk Workspace -->
    <main class="mx-auto grid w-full max-w-7xl flex-1 gap-6 px-6 py-6 lg:grid-cols-[1fr_22rem]">
      <!-- Left Column: Scanner Input + High-Contrast Result State -->
      <div class="space-y-6">
        <section class="rounded-xl border border-slate-200 bg-white p-6 shadow-xs">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-2">
              <Keyboard class="h-4 w-4 text-slate-600" />
              <h2 class="text-base font-semibold text-slate-900">
                Scan Visitor QR Code
              </h2>
              <span
                class="rounded-md bg-slate-100 px-2 py-0.5 text-xs font-medium text-slate-600"
              >
                Keyboard Wedge Active
              </span>
            </div>

            <div class="flex items-center gap-3">
              <label
                v-if="requiresBadgePrinting"
                class="inline-flex items-center gap-2 text-xs font-medium text-slate-600 cursor-pointer"
              >
                <input
                  v-model="autoOpenBadgeModal"
                  type="checkbox"
                  class="h-4 w-4 rounded border-slate-300 text-slate-900 focus:ring-slate-900"
                />
                Auto-open badge preview
              </label>

              <button
                type="button"
                class="inline-flex min-h-10 items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-semibold text-slate-700 hover:bg-slate-50 cursor-pointer"
                @click="showWebcam = !showWebcam"
              >
                <Camera class="h-4 w-4" />
                {{ showWebcam ? 'Hide Camera' : 'Webcam Scanner' }}
              </button>
            </div>
          </div>

          <form class="flex flex-col gap-3 sm:flex-row" @submit.prevent="handleFormSubmit">
            <label for="qr-token-input" class="sr-only">
              QR Ticket Token
            </label>
            <input
              id="qr-token-input"
              ref="scannerInputRef"
              v-model="qrInput"
              type="text"
              autocomplete="off"
              autocapitalize="off"
              spellcheck="false"
              :disabled="isScanning"
              placeholder="Point hardware scanner or paste QR token and press Enter..."
              class="min-h-14 flex-1 rounded-lg border-2 border-slate-300 bg-white px-4 font-mono text-base text-slate-900 placeholder:font-sans placeholder:text-slate-400 focus:border-slate-900 focus:outline-none focus:ring-4 focus:ring-slate-900/10 disabled:bg-slate-50"
            />
            <button
              type="submit"
              :disabled="isScanning || !qrInput.trim()"
              class="inline-flex min-h-14 items-center justify-center gap-2 rounded-lg bg-slate-900 px-7 text-base font-semibold text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-50 cursor-pointer"
            >
              <ScanLine class="h-5 w-5" />
              {{ isScanning ? 'Checking...' : 'Check In' }}
            </button>
          </form>

          <div v-if="showWebcam" class="mt-4">
            <WebcamScanner
              @scanned="handleWebcamScan"
              @close="showWebcam = false"
            />
          </div>
        </section>

        <!-- Result State: IDLE -->
        <section
          v-if="scanResult.kind === 'idle'"
          class="flex min-h-[20rem] flex-col items-center justify-center rounded-xl border-2 border-dashed border-slate-300 bg-white p-10 text-center"
        >
          <div
            class="mb-4 flex h-16 w-16 items-center justify-center rounded-2xl border border-slate-200 bg-slate-50 text-slate-700"
          >
            <ScanLine class="h-8 w-8" />
          </div>
          <h3 class="text-2xl font-bold tracking-tight text-slate-900">
            Ready for Next Visitor
          </h3>
          <p class="mt-2 max-w-md text-sm text-slate-600">
            {{
              requiresBadgePrinting
                ? "Hold the attendee's QR ticket under the barcode scanner, paste a QR token above, or open the webcam scanner to validate entry and generate a printable A6 badge."
                : "Hold the attendee's QR ticket under the barcode scanner, paste a QR token above, or open the webcam scanner for instant gate entry verification."
            }}
          </p>
        </section>

        <!-- Result State: SUCCESS (200 OK) — Fast QR Entry Mode -->
        <section
          v-else-if="scanResult.kind === 'success' && !requiresBadgePrinting"
          role="status"
          aria-live="polite"
          class="rounded-xl border-2 border-emerald-700 bg-emerald-600 p-8 text-white shadow-sm"
        >
          <div class="flex flex-wrap items-start justify-between gap-4">
            <div class="flex items-center gap-4">
              <div
                class="flex h-14 w-14 shrink-0 items-center justify-center rounded-full bg-white text-emerald-700"
              >
                <CheckCircle2 class="h-9 w-9" />
              </div>
              <div>
                <p class="text-xs font-bold uppercase tracking-widest text-emerald-100">
                  Fast QR Entry Verified
                </p>
                <h3 class="text-4xl font-extrabold tracking-tight text-white">
                  Entry Approved
                </h3>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <span
                class="inline-flex items-center rounded-lg border border-white/40 bg-slate-950/80 px-4 py-2 text-sm font-extrabold uppercase tracking-wider text-white"
              >
                {{ getBadgeRoleLabel(scanResult.badge) }}
              </span>
              <span
                v-if="scanResult.badge.section"
                class="inline-flex items-center rounded-lg border border-white/40 bg-emerald-700 px-3.5 py-2 text-sm font-bold tracking-wide text-white"
              >
                {{ scanResult.badge.section }}
              </span>
            </div>
          </div>

          <div class="mt-6 rounded-lg bg-white/10 p-5 backdrop-blur-xs">
            <p class="text-xs font-semibold uppercase tracking-wider text-emerald-100">
              Attendee
            </p>
            <p class="mt-1 text-3xl font-bold tracking-tight text-white">
              {{ scanResult.badge.attendee_name }}
            </p>
            <p
              v-if="scanResult.badge.attendee_company || scanResult.badge.attendee_title"
              class="mt-1 text-base font-medium text-emerald-50"
            >
              <template v-if="scanResult.badge.attendee_title">
                {{ scanResult.badge.attendee_title }}
              </template>
              <template v-if="scanResult.badge.attendee_title && scanResult.badge.attendee_company">
                ·
              </template>
              <template v-if="scanResult.badge.attendee_company">
                {{ scanResult.badge.attendee_company }}
              </template>
            </p>
            <p class="mt-2 text-sm text-emerald-100">
              {{ scanResult.badge.ticket_type_name }}
              <template v-if="scanResult.badge.section">
                · Section: {{ scanResult.badge.section }}
              </template>
              · {{ scanResult.badge.attendee_email }} · Checked in at
              {{ formatTime(scanResult.badge.checked_in_at) }}
            </p>
            <div
              v-if="scanResult.badge.perks && scanResult.badge.perks.length > 0"
              class="mt-3 flex flex-wrap gap-1.5"
            >
              <span
                v-for="perk in scanResult.badge.perks"
                :key="perk"
                class="rounded-md bg-white/15 px-2.5 py-0.5 text-xs font-medium text-white"
              >
                {{ perk }}
              </span>
            </div>
          </div>

          <div class="mt-6">
            <button
              type="button"
              class="inline-flex min-h-14 w-full items-center justify-center gap-2 rounded-lg bg-white px-7 text-base font-bold text-emerald-900 shadow-xs hover:bg-emerald-50 cursor-pointer sm:w-auto"
              @click="resetForNextVisitor"
            >
              <RotateCcw class="h-5 w-5" />
              Next Visitor
            </button>
          </div>
        </section>

        <!-- Result State: SUCCESS (200 OK) — Badge Printing Mode -->
        <section
          v-else-if="scanResult.kind === 'success'"
          role="status"
          aria-live="polite"
          class="rounded-xl border-2 border-emerald-600 bg-emerald-50 p-7"
        >
          <div class="flex flex-wrap items-start justify-between gap-4">
            <div class="flex items-center gap-3">
              <div
                class="flex h-12 w-12 items-center justify-center rounded-full bg-emerald-600 text-white"
              >
                <CheckCircle2 class="h-7 w-7" />
              </div>
              <div>
                <p class="text-xs font-bold uppercase tracking-widest text-emerald-800">
                  Check-in Approved (200 OK)
                </p>
                <h3 class="text-3xl font-bold tracking-tight text-slate-900">
                  {{ scanResult.badge.attendee_name }}
                </h3>
                <p
                  v-if="scanResult.badge.attendee_company || scanResult.badge.attendee_title"
                  class="mt-0.5 text-sm font-medium text-slate-700"
                >
                  <template v-if="scanResult.badge.attendee_title">
                    {{ scanResult.badge.attendee_title }}
                  </template>
                  <template v-if="scanResult.badge.attendee_title && scanResult.badge.attendee_company">
                    ·
                  </template>
                  <template v-if="scanResult.badge.attendee_company">
                    {{ scanResult.badge.attendee_company }}
                  </template>
                </p>
              </div>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <span
                class="inline-flex items-center rounded-lg bg-slate-900 px-3.5 py-1.5 text-sm font-extrabold uppercase tracking-wider text-white"
              >
                {{ getBadgeRoleLabel(scanResult.badge) }}
              </span>
              <span
                v-if="scanResult.badge.section"
                class="inline-flex items-center rounded-lg border border-emerald-700 bg-white px-3.5 py-1.5 text-sm font-bold tracking-wide text-emerald-900"
              >
                {{ scanResult.badge.section }}
              </span>
            </div>
          </div>

          <dl class="mt-6 grid gap-4 rounded-lg border border-emerald-200 bg-white p-4 sm:grid-cols-2 lg:grid-cols-4">
            <div>
              <dt class="text-xs font-medium uppercase tracking-wider text-slate-500">
                Ticket Tier
              </dt>
              <dd class="mt-1 text-sm font-semibold text-slate-900">
                {{ scanResult.badge.ticket_type_name }}
              </dd>
            </div>
            <div>
              <dt class="text-xs font-medium uppercase tracking-wider text-slate-500">
                Section / Zone
              </dt>
              <dd class="mt-1 text-sm font-medium text-slate-900">
                {{ scanResult.badge.section || '—' }}
              </dd>
            </div>
            <div>
              <dt class="text-xs font-medium uppercase tracking-wider text-slate-500">
                Email
              </dt>
              <dd class="mt-1 truncate text-sm font-medium text-slate-900">
                {{ scanResult.badge.attendee_email }}
              </dd>
            </div>
            <div>
              <dt class="text-xs font-medium uppercase tracking-wider text-slate-500">
                Checked In At
              </dt>
              <dd class="mt-1 text-sm font-medium text-slate-900">
                {{ formatDateTime(scanResult.badge.checked_in_at) }}
              </dd>
            </div>
          </dl>

          <div
            v-if="scanResult.badge.perks && scanResult.badge.perks.length > 0"
            class="mt-3 flex flex-wrap items-center gap-1.5"
          >
            <span class="text-xs font-semibold uppercase tracking-wider text-emerald-800">
              Perks:
            </span>
            <span
              v-for="perk in scanResult.badge.perks"
              :key="perk"
              class="rounded-md border border-emerald-200 bg-white px-2 py-0.5 text-xs font-medium text-emerald-900"
            >
              {{ perk }}
            </span>
          </div>

          <div class="mt-6 flex flex-wrap items-center gap-3">
            <button
              type="button"
              class="inline-flex min-h-12 items-center justify-center gap-2 rounded-lg bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
              @click="badgeModalOpen = true"
            >
              <FileText class="h-4 w-4" />
              Preview &amp; Print Badge
            </button>
            <button
              type="button"
              class="inline-flex min-h-12 items-center justify-center gap-2 rounded-lg border border-emerald-700 bg-white px-6 text-sm font-semibold text-emerald-900 hover:bg-emerald-100/60 cursor-pointer"
              @click="resetForNextVisitor"
            >
              <RotateCcw class="h-4 w-4" />
              Next Visitor
            </button>
          </div>
        </section>

        <!-- Result State: ALREADY CHECKED IN (409 Conflict) -->
        <section
          v-else-if="scanResult.kind === 'already_checked_in'"
          role="alert"
          aria-live="assertive"
          class="rounded-xl border-2 border-amber-600 bg-amber-50 p-7"
        >
          <div class="flex items-start gap-4">
            <div
              class="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-amber-600 text-white"
            >
              <AlertTriangle class="h-7 w-7" />
            </div>
            <div class="flex-1">
              <p class="text-xs font-bold uppercase tracking-widest text-amber-800">
                Duplicate Entry Detected (409 Conflict)
              </p>
              <h3 class="mt-1 text-2xl font-bold tracking-tight text-slate-900">
                {{
                  requiresBadgePrinting
                    ? 'Badge Already Printed / Already Checked In'
                    : 'Ticket Already Checked In'
                }}
              </h3>
              <p class="mt-2 text-sm text-amber-950">
                {{ scanResult.message }}
              </p>
              <p class="mt-2 font-mono text-xs text-amber-900/80 break-all">
                QR: {{ scanResult.qrToken }}
              </p>

              <div class="mt-6">
                <button
                  type="button"
                  class="inline-flex min-h-12 items-center justify-center gap-2 rounded-lg bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
                  @click="resetForNextVisitor"
                >
                  <RotateCcw class="h-4 w-4" />
                  Next Visitor
                </button>
              </div>
            </div>
          </div>
        </section>

        <!-- Result State: INVALID / WRONG EVENT (400 / 404 / 403) -->
        <section
          v-else-if="scanResult.kind === 'invalid'"
          role="alert"
          aria-live="assertive"
          class="rounded-xl border-2 border-red-600 bg-red-50 p-7"
        >
          <div class="flex items-start gap-4">
            <div
              class="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-red-600 text-white"
            >
              <XCircle class="h-7 w-7" />
            </div>
            <div class="flex-1">
              <p class="text-xs font-bold uppercase tracking-widest text-red-800">
                Entry Denied
              </p>
              <h3 class="mt-1 text-2xl font-bold tracking-tight text-slate-900">
                Invalid Ticket for This Event
              </h3>
              <p class="mt-2 text-sm text-red-950">
                {{ scanResult.message }}
              </p>
              <p class="mt-2 font-mono text-xs text-red-900/80 break-all">
                QR: {{ scanResult.qrToken }}
              </p>

              <div class="mt-6">
                <button
                  type="button"
                  class="inline-flex min-h-12 items-center justify-center gap-2 rounded-lg bg-slate-900 px-6 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
                  @click="resetForNextVisitor"
                >
                  <RotateCcw class="h-4 w-4" />
                  Next Visitor
                </button>
              </div>
            </div>
          </div>
        </section>
      </div>

      <!-- Right Column: Session Metrics & Recent Scans -->
      <aside class="flex flex-col rounded-xl border border-slate-200 bg-white p-5">
        <div class="grid grid-cols-2 gap-3 border-b border-slate-200 pb-4">
          <div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
            <p class="text-xs font-medium text-slate-500">Checked In</p>
            <p class="mt-1 text-2xl font-bold text-emerald-700">
              {{ approvedCount }}
            </p>
          </div>
          <div class="rounded-lg border border-slate-200 bg-slate-50 p-3">
            <p class="text-xs font-medium text-slate-500">Blocked</p>
            <p class="mt-1 text-2xl font-bold text-slate-900">
              {{ blockedCount }}
            </p>
          </div>
        </div>

        <div class="mt-4 flex items-center justify-between">
          <h2 class="text-xs font-semibold uppercase tracking-wider text-slate-500">
            Recent Scans
          </h2>
          <span class="text-xs text-slate-400">
            {{ store.scanHistory.length }} logged
          </span>
        </div>

        <div
          v-if="store.scanHistory.length === 0"
          class="flex flex-1 flex-col items-center justify-center py-10 text-center text-xs text-slate-400"
        >
          <Clock class="mb-2 h-5 w-5" />
          No scans recorded in this session yet.
        </div>

        <ul v-else class="mt-3 flex-1 space-y-2 overflow-y-auto">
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
                  'text-red-700': item.status === 'invalid',
                }"
              >
                <span
                  class="h-2 w-2 rounded-full"
                  :class="{
                    'bg-emerald-600': item.status === 'success',
                    'bg-amber-600': item.status === 'already_checked_in',
                    'bg-red-600': item.status === 'invalid',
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
      </aside>
    </main>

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
