<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Calendar, LayoutDashboard, LogIn, LogOut, Ticket, UserPlus } from 'lucide-vue-next'
import LanguageSwitcher from '@/components/LanguageSwitcher.vue'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const { t } = useI18n()

async function handleLogout(): Promise<void> {
  await auth.logout()
  await router.push('/')
}
</script>

<template>
  <header class="sticky top-0 z-30 border-b border-slate-200 bg-white">
    <div class="mx-auto flex h-14 max-w-6xl items-center justify-between px-4 sm:px-6">
      <div class="flex items-center gap-6">
        <RouterLink
          to="/"
          class="flex items-center gap-2 text-base font-bold tracking-tight text-slate-900"
        >
          <span class="flex h-7 w-7 items-center justify-center rounded-md bg-slate-900 text-xs font-bold text-white">
            X
          </span>
          <span>{{ t('app.brand') }}</span>
        </RouterLink>

        <nav :aria-label="t('nav.primaryAria')" class="flex items-center gap-1 text-sm">
          <RouterLink
            to="/"
            class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-100 text-slate-900"
          >
            <Calendar class="h-4 w-4" />
            <span>{{ t('nav.events') }}</span>
          </RouterLink>

          <RouterLink
            v-if="auth.isAuthenticated"
            to="/my-tickets"
            class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-100 text-slate-900"
          >
            <Ticket class="h-4 w-4" />
            <span>{{ t('nav.myTickets') }}</span>
          </RouterLink>

          <RouterLink
            v-if="auth.canAccessDashboard"
            to="/dashboard"
            class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-100 text-slate-900"
          >
            <LayoutDashboard class="h-4 w-4" />
            <span>{{ t('nav.dashboard') }}</span>
          </RouterLink>
        </nav>
      </div>

      <div class="flex items-center gap-2.5">
        <LanguageSwitcher />

        <template v-if="auth.isAuthenticated && auth.user">
          <div class="hidden items-center gap-2 border-r border-slate-200 pr-3 text-right sm:flex">
            <div>
              <p class="text-xs font-medium text-slate-900">{{ auth.user.name }}</p>
              <p class="text-[11px] font-medium text-slate-500">
                {{ t(`roles.${auth.user.role}`) }}
              </p>
            </div>
          </div>
          <button
            type="button"
            class="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-3 py-1.5 text-sm font-medium text-slate-700 hover:bg-slate-50 hover:text-slate-900 cursor-pointer"
            @click="handleLogout"
          >
            <LogOut class="h-4 w-4" />
            <span class="hidden sm:inline">{{ t('nav.signOut') }}</span>
          </button>
        </template>

        <template v-else>
          <RouterLink
            to="/login"
            class="inline-flex items-center gap-1.5 rounded-md px-3 py-1.5 text-sm font-medium text-slate-700 hover:bg-slate-100 hover:text-slate-900"
          >
            <LogIn class="h-4 w-4" />
            <span>{{ t('nav.signIn') }}</span>
          </RouterLink>
          <RouterLink
            to="/register"
            class="inline-flex items-center gap-1.5 rounded-md bg-slate-900 px-3 py-1.5 text-sm font-medium text-white hover:bg-slate-800"
          >
            <UserPlus class="h-4 w-4" />
            <span>{{ t('nav.createAccount') }}</span>
          </RouterLink>
        </template>
      </div>
    </div>
  </header>
</template>
