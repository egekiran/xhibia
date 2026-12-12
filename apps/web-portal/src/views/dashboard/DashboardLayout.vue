<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { BarChart3, CalendarCog, Package, ScanLine } from 'lucide-vue-next'
import LanguageSwitcher from '@/components/LanguageSwitcher.vue'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const { t } = useI18n()
</script>

<template>
  <div class="mx-auto flex max-w-6xl flex-col gap-6 px-4 py-8 sm:px-6 lg:flex-row">
    <aside class="w-full shrink-0 lg:w-60">
      <div class="rounded-lg border border-slate-200 bg-white p-3">
        <div class="flex items-center justify-between gap-2 px-2.5 pb-2.5">
          <p class="text-xs font-semibold text-slate-500">
            {{ t('nav.management') }}
          </p>
          <LanguageSwitcher />
        </div>
        <nav :aria-label="t('nav.dashboardAria')" class="space-y-1 text-sm">
          <RouterLink
            v-if="auth.canManageEvents"
            to="/dashboard/events"
            class="flex items-center gap-2 rounded-md px-2.5 py-2 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-900 text-white hover:bg-slate-900 hover:text-white"
          >
            <CalendarCog class="h-4 w-4 shrink-0" />
            <span>{{ t('nav.eventsAndKeys') }}</span>
          </RouterLink>

          <RouterLink
            v-if="auth.canOperateDesk"
            to="/dashboard/desk"
            class="flex items-center gap-2 rounded-md px-2.5 py-2 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-900 text-white hover:bg-slate-900 hover:text-white"
          >
            <ScanLine class="h-4 w-4 shrink-0" />
            <span>{{ t('nav.onSiteDesk') }}</span>
          </RouterLink>

          <RouterLink
            v-if="auth.canManageCatalog"
            to="/dashboard/catalog"
            class="flex items-center gap-2 rounded-md px-2.5 py-2 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-900 text-white hover:bg-slate-900 hover:text-white"
          >
            <Package class="h-4 w-4 shrink-0" />
            <span>{{ t('nav.exhibitorsAndProducts') }}</span>
          </RouterLink>

          <RouterLink
            v-if="auth.canManageEvents"
            to="/dashboard/reports"
            class="flex items-center gap-2 rounded-md px-2.5 py-2 font-medium text-slate-600 hover:bg-slate-100 hover:text-slate-900"
            active-class="bg-slate-900 text-white hover:bg-slate-900 hover:text-white"
          >
            <BarChart3 class="h-4 w-4 shrink-0" />
            <span>{{ t('nav.reports') }}</span>
          </RouterLink>
        </nav>
      </div>
    </aside>

    <main class="min-w-0 flex-1">
      <RouterView />
    </main>
  </div>
</template>
