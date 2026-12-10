<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  AlertCircle,
  Calendar,
  Eye,
  EyeOff,
  Lock,
  LogOut,
  MapPin,
  RefreshCw,
  ScanLine,
  ShieldCheck,
} from 'lucide-vue-next'
import { extractApiError } from '@/api/client'
import { useKioskStore } from '@/stores/kiosk'
import type { EventItem } from '@/types/kiosk'

const store = useKioskStore()

const email = ref('')
const password = ref('')
const showPassword = ref(false)
const isSubmitting = ref(false)
const loginError = ref<string | null>(null)

const visibleEvents = computed<EventItem[]>(() => {
  if (!store.scopedEventId) {
    return store.events
  }
  const matching = store.events.filter((item) => item.id === store.scopedEventId)
  return matching.length > 0 ? matching : store.events
})

function formatDateRange(startsAt: string, endsAt: string): string {
  const start = new Date(startsAt)
  const end = new Date(endsAt)
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) {
    return startsAt
  }
  const formatter = new Intl.DateTimeFormat('en-US', {
    month: 'short',
    day: 'numeric',
    year: 'numeric',
  })
  return `${formatter.format(start)} – ${formatter.format(end)}`
}

async function handleLogin(): Promise<void> {
  if (!email.value.trim() || !password.value) {
    return
  }

  loginError.value = null
  isSubmitting.value = true
  try {
    await store.login(email.value, password.value)
    password.value = ''
  } catch (error) {
    loginError.value = extractApiError(error).message
  } finally {
    isSubmitting.value = false
  }
}

async function handleLogout(): Promise<void> {
  await store.logout()
}
</script>

<template>
  <div class="min-h-screen bg-slate-50 text-slate-900 flex flex-col">
    <header class="border-b border-slate-200 bg-white">
      <div class="mx-auto flex max-w-5xl items-center justify-between px-6 py-4">
        <div class="flex items-center gap-3">
          <div
            class="flex h-10 w-10 items-center justify-center rounded-lg bg-slate-900 text-white"
          >
            <ScanLine class="h-5 w-5" />
          </div>
          <div>
            <p class="text-base font-semibold tracking-tight text-slate-900">
              Xhibia Check-in Kiosk
            </p>
            <p class="text-xs text-slate-500">
              Self-Service Terminal Setup
            </p>
          </div>
        </div>

        <div v-if="store.isAuthenticated && store.user" class="flex items-center gap-3">
          <div class="text-right">
            <p class="text-sm font-medium text-slate-900">{{ store.user.name }}</p>
            <p class="text-xs uppercase tracking-wider text-slate-500">
              {{ store.user.role }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex min-h-11 items-center gap-2 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 cursor-pointer"
            @click="handleLogout"
          >
            <LogOut class="h-4 w-4" />
            Sign Out
          </button>
        </div>
      </div>
    </header>

    <main class="mx-auto flex w-full max-w-5xl flex-1 items-center justify-center px-6 py-10">
      <!-- Step 1: Operator Authentication -->
      <section
        v-if="!store.isAuthenticated"
        class="w-full max-w-md rounded-xl border border-slate-200 bg-white p-8 shadow-xs"
      >
        <div class="mb-6">
          <div
            class="mb-3 inline-flex items-center gap-2 rounded-md border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-700"
          >
            <ShieldCheck class="h-3.5 w-3.5" />
            Authorized Operator Only
          </div>
          <h1 class="text-2xl font-semibold tracking-tight text-slate-900">
            Unlock Kiosk Terminal
          </h1>
          <p class="mt-1.5 text-sm text-slate-600">
            Sign in with a <span class="font-medium text-slate-900">kiosk</span>,
            <span class="font-medium text-slate-900">organizer</span>, or
            <span class="font-medium text-slate-900">super_admin</span> account.
          </p>
        </div>

        <div
          v-if="loginError"
          role="alert"
          class="mb-5 flex items-start gap-2.5 rounded-lg border border-red-200 bg-red-50 px-3.5 py-3 text-sm text-red-800"
        >
          <AlertCircle class="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
          <span>{{ loginError }}</span>
        </div>

        <form class="space-y-4" @submit.prevent="handleLogin">
          <div>
            <label
              for="kiosk-email"
              class="mb-1.5 block text-sm font-medium text-slate-700"
            >
              Operator Email
            </label>
            <input
              id="kiosk-email"
              v-model="email"
              name="email"
              type="email"
              autocomplete="username"
              spellcheck="false"
              required
              placeholder="kiosk@xhibia.local"
              class="block min-h-12 w-full rounded-lg border border-slate-300 bg-white px-3.5 text-base text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none focus:ring-2 focus:ring-slate-900/10"
            />
          </div>

          <div>
            <label
              for="kiosk-password"
              class="mb-1.5 block text-sm font-medium text-slate-700"
            >
              Password
            </label>
            <div class="relative">
              <input
                id="kiosk-password"
                v-model="password"
                name="password"
                :type="showPassword ? 'text' : 'password'"
                autocomplete="current-password"
                required
                placeholder="Enter operator password"
                class="block min-h-12 w-full rounded-lg border border-slate-300 bg-white pl-3.5 pr-12 text-base text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none focus:ring-2 focus:ring-slate-900/10"
              />
              <button
                type="button"
                :aria-label="showPassword ? 'Hide password' : 'Show password'"
                :aria-pressed="showPassword"
                class="absolute inset-y-0 right-0 flex w-11 items-center justify-center text-slate-500 hover:text-slate-900 cursor-pointer"
                @click="showPassword = !showPassword"
              >
                <EyeOff v-if="showPassword" class="h-5 w-5" />
                <Eye v-else class="h-5 w-5" />
              </button>
            </div>
          </div>

          <button
            type="submit"
            :disabled="isSubmitting"
            class="mt-2 inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-lg bg-slate-900 px-5 text-base font-semibold text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60 cursor-pointer"
          >
            {{ isSubmitting ? 'Authenticating...' : 'Sign In & Configure Kiosk' }}
          </button>
        </form>
      </section>

      <!-- Step 2: Select & Lock Event -->
      <section v-else class="w-full space-y-6">
        <div class="flex flex-wrap items-end justify-between gap-4">
          <div>
            <h1 class="text-2xl font-semibold tracking-tight text-slate-900">
              Lock Terminal to an Event
            </h1>
            <p class="mt-1 text-sm text-slate-600">
              All QR scans on this kiosk will be validated strictly against the locked event.
            </p>
          </div>

          <button
            type="button"
            :disabled="store.isLoadingEvents"
            class="inline-flex min-h-11 items-center gap-2 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60 cursor-pointer"
            @click="store.fetchEvents()"
          >
            <RefreshCw
              class="h-4 w-4"
              :class="{ 'animate-spin': store.isLoadingEvents }"
            />
            Refresh Events
          </button>
        </div>

        <div
          v-if="store.scopedEventId"
          class="rounded-lg border border-slate-200 bg-white px-4 py-3 text-sm text-slate-700"
        >
          This operator token is scoped to event ID
          <code class="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-xs text-slate-900">
            {{ store.scopedEventId }}
          </code>.
        </div>

        <div
          v-if="store.eventsError"
          role="alert"
          class="flex items-start gap-2.5 rounded-lg border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-800"
        >
          <AlertCircle class="mt-0.5 h-4 w-4 shrink-0 text-red-600" />
          <span>{{ store.eventsError }}</span>
        </div>

        <div
          v-if="store.isLoadingEvents"
          class="rounded-xl border border-slate-200 bg-white p-10 text-center text-sm text-slate-500"
        >
          Loading published events...
        </div>

        <div
          v-else-if="visibleEvents.length === 0"
          class="rounded-xl border border-dashed border-slate-300 bg-white p-10 text-center"
        >
          <p class="text-base font-medium text-slate-900">
            No published events available
          </p>
          <p class="mt-1 text-sm text-slate-500">
            Publish an event in the Xhibia Web Portal, then refresh this list.
          </p>
        </div>

        <div v-else class="grid gap-4 md:grid-cols-2">
          <article
            v-for="event in visibleEvents"
            :key="event.id"
            class="flex flex-col justify-between rounded-xl border border-slate-200 bg-white p-6 transition-colors hover:border-slate-400"
          >
            <div>
              <div class="mb-2 flex flex-wrap items-center justify-between gap-2">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    class="inline-flex items-center rounded-md border border-emerald-200 bg-emerald-50 px-2 py-0.5 text-xs font-medium uppercase tracking-wide text-emerald-800"
                  >
                    {{ event.status }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-md border border-slate-200 bg-slate-100 px-2 py-0.5 text-xs font-medium capitalize text-slate-700"
                  >
                    {{ event.event_type }}
                  </span>
                  <span
                    class="inline-flex items-center rounded-md border px-2 py-0.5 text-xs font-medium"
                    :class="
                      event.settings.requires_badge_printing
                        ? 'border-sky-200 bg-sky-50 text-sky-700'
                        : 'border-teal-200 bg-teal-50 text-teal-700'
                    "
                  >
                    {{ event.settings.requires_badge_printing ? 'Badge Printing' : 'Fast QR Entry' }}
                  </span>
                </div>
                <span
                  v-if="store.scopedEventId === event.id"
                  class="inline-flex items-center rounded-md bg-slate-900 px-2 py-0.5 text-xs font-medium text-white"
                >
                  Assigned Event
                </span>
              </div>

              <h2 class="text-lg font-semibold text-slate-900">
                {{ event.title }}
              </h2>

              <div class="mt-3 space-y-1.5 text-sm text-slate-600">
                <p v-if="event.venue" class="flex items-center gap-2">
                  <MapPin class="h-4 w-4 shrink-0 text-slate-400" />
                  <span>{{ event.venue }}</span>
                </p>
                <p class="flex items-center gap-2">
                  <Calendar class="h-4 w-4 shrink-0 text-slate-400" />
                  <span>{{ formatDateRange(event.starts_at, event.ends_at) }}</span>
                </p>
              </div>
            </div>

            <button
              type="button"
              class="mt-6 inline-flex min-h-12 w-full items-center justify-center gap-2 rounded-lg bg-slate-900 px-4 text-sm font-semibold text-white hover:bg-slate-800 cursor-pointer"
              @click="store.lockEvent(event)"
            >
              <Lock class="h-4 w-4" />
              Lock Kiosk to This Event
            </button>
          </article>
        </div>
      </section>
    </main>
  </div>
</template>
