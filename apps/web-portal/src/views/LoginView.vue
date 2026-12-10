<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Eye, EyeOff } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()
const { t } = useI18n()

const email = ref('')
const password = ref('')
const showPassword = ref(false)
const errorMessage = ref<string | null>(null)

async function handleSubmit(): Promise<void> {
  errorMessage.value = null
  try {
    await auth.login(email.value.trim(), password.value)
    const redirect = typeof route.query.redirect === 'string' ? route.query.redirect : '/'
    await router.push(redirect)
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('auth.invalidCredentials'))
  }
}
</script>

<template>
  <div class="mx-auto max-w-md px-4 py-14">
    <div class="rounded-lg border border-slate-200 bg-white p-6">
      <h1 class="text-xl font-semibold text-slate-900">{{ t('auth.loginTitle') }}</h1>
      <p class="mt-1 text-sm text-slate-500">
        {{ t('auth.loginSubtitle') }}
      </p>

      <div
        v-if="errorMessage"
        role="alert"
        class="mt-4 rounded-md border border-rose-200 bg-rose-50 px-3 py-2 text-sm text-rose-700"
      >
        {{ errorMessage }}
      </div>

      <form class="mt-5 space-y-4" @submit.prevent="handleSubmit">
        <div>
          <label for="login-email" class="block text-sm font-medium text-slate-700">
            {{ t('auth.email') }}
          </label>
          <input
            id="login-email"
            v-model="email"
            name="email"
            type="email"
            autocomplete="username"
            spellcheck="false"
            enterkeyhint="next"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 placeholder:text-slate-400 focus:border-slate-900 focus:outline-none"
            :placeholder="t('auth.emailPlaceholder')"
          />
        </div>

        <div>
          <label for="login-password" class="block text-sm font-medium text-slate-700">
            {{ t('auth.password') }}
          </label>
          <div class="relative mt-1">
            <input
              id="login-password"
              v-model="password"
              name="password"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="current-password"
              enterkeyhint="done"
              required
              class="block w-full rounded-md border border-slate-300 bg-white py-2 pl-3 pr-10 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
            <button
              type="button"
              :aria-label="showPassword ? t('auth.hidePassword') : t('auth.showPassword')"
              class="absolute inset-y-0 right-0 flex items-center px-3 text-slate-500 hover:text-slate-800 cursor-pointer"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" class="h-4 w-4" />
              <Eye v-else class="h-4 w-4" />
            </button>
          </div>
        </div>

        <button
          type="submit"
          :disabled="auth.loading"
          class="w-full rounded-md bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:cursor-not-allowed disabled:opacity-60 cursor-pointer"
        >
          {{ auth.loading ? t('auth.signingIn') : t('auth.signInButton') }}
        </button>
      </form>

      <p class="mt-5 text-center text-sm text-slate-600">
        {{ t('auth.newToXhibia') }}
        <RouterLink to="/register" class="font-medium text-slate-900 underline underline-offset-2">
          {{ t('auth.createAccountLink') }}
        </RouterLink>
      </p>
    </div>
  </div>
</template>
