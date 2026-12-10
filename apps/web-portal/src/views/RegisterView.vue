<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { Eye, EyeOff } from 'lucide-vue-next'
import { extractApiErrorMessage } from '@/api/client'
import { useAuthStore } from '@/stores/auth'

const auth = useAuthStore()
const router = useRouter()
const { t } = useI18n()

const name = ref('')
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const errorMessage = ref<string | null>(null)

async function handleSubmit(): Promise<void> {
  errorMessage.value = null
  try {
    await auth.register(name.value.trim(), email.value.trim(), password.value)
    await router.push('/')
  } catch (err) {
    errorMessage.value = extractApiErrorMessage(err, t('auth.registerError'))
  }
}
</script>

<template>
  <div class="mx-auto max-w-md px-4 py-14">
    <div class="rounded-lg border border-slate-200 bg-white p-6">
      <h1 class="text-xl font-semibold text-slate-900">{{ t('auth.registerTitle') }}</h1>
      <p class="mt-1 text-sm text-slate-500">
        {{ t('auth.registerSubtitle') }}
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
          <label for="register-name" class="block text-sm font-medium text-slate-700">
            {{ t('auth.fullName') }}
          </label>
          <input
            id="register-name"
            v-model="name"
            name="name"
            type="text"
            autocomplete="name"
            enterkeyhint="next"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            :placeholder="t('auth.fullNamePlaceholder')"
          />
        </div>

        <div>
          <label for="register-email" class="block text-sm font-medium text-slate-700">
            {{ t('auth.email') }}
          </label>
          <input
            id="register-email"
            v-model="email"
            name="email"
            type="email"
            autocomplete="username"
            spellcheck="false"
            enterkeyhint="next"
            required
            class="mt-1 block w-full rounded-md border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            :placeholder="t('auth.emailPlaceholder')"
          />
        </div>

        <div>
          <label for="register-password" class="block text-sm font-medium text-slate-700">
            {{ t('auth.password') }}
          </label>
          <div class="relative mt-1">
            <input
              id="register-password"
              v-model="password"
              name="new-password"
              :type="showPassword ? 'text' : 'password'"
              autocomplete="new-password"
              minlength="8"
              enterkeyhint="done"
              required
              class="block w-full rounded-md border border-slate-300 bg-white py-2 pl-3 pr-10 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              :placeholder="t('auth.passwordPlaceholder')"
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
          {{ auth.loading ? t('auth.creatingAccount') : t('auth.createAccountButton') }}
        </button>
      </form>

      <p class="mt-5 text-center text-sm text-slate-600">
        {{ t('auth.alreadyHaveAccount') }}
        <RouterLink to="/login" class="font-medium text-slate-900 underline underline-offset-2">
          {{ t('auth.signInLink') }}
        </RouterLink>
      </p>
    </div>
  </div>
</template>
