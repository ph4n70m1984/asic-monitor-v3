<script setup lang="ts">
import { ref } from 'vue'
import { authAPI } from '../api/client'

const emit = defineEmits<{
  (e: 'authenticated'): void
  (e: 'go-home'): void
}>()

type Step = 'password' | '2fa'
const step = ref<Step>('password')
const methods = ref<('totp' | 'webauthn')[]>([])
const twoFAMode = ref<'webauthn' | 'totp' | 'recovery'>('totp')

const username = ref('admin')
const password = ref('')
const code = ref('')
const loading = ref(false)
const error = ref('')

async function submitPassword() {
  error.value = ''
  loading.value = true
  try {
    const res = await authAPI.login(username.value.trim(), password.value)
    if (!res['2fa_required']) {
      emit('authenticated')
      return
    }
    methods.value = res.methods || []
    if (methods.value.includes('webauthn')) {
      twoFAMode.value = 'webauthn'
    } else {
      twoFAMode.value = 'totp'
    }
    step.value = '2fa'
  } catch (e: any) {
    error.value = e.message || 'Ошибка входа'
  } finally {
    loading.value = false
  }
}

async function submitWebAuthn() {
  error.value = ''
  loading.value = true
  try {
    await authAPI.loginWebAuthn()
    emit('authenticated')
  } catch (e: any) {
    error.value = e.message || 'Не удалось подтвердить Passkey / биометрию'
  } finally {
    loading.value = false
  }
}

async function submitCode() {
  error.value = ''
  loading.value = true
  try {
    if (twoFAMode.value === 'recovery') {
      await authAPI.verifyRecovery(code.value.trim())
    } else {
      await authAPI.verifyTOTP(code.value.trim())
    }
    emit('authenticated')
  } catch (e: any) {
    error.value = e.message || 'Неверный код'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <div class="flex min-h-screen items-center justify-center bg-[#121316] px-4 text-white font-sans antialiased">
    <div class="w-full max-w-sm space-y-6 rounded-2xl bg-[#1a1b1f] border border-[#26282e] p-7 shadow-2xl">
      <div class="flex items-center justify-between -mt-1">
        <button
          type="button"
          @click="emit('go-home')"
          class="inline-flex items-center gap-1.5 text-xs text-gray-400 hover:text-white transition"
        >
          <span>←</span>
          <span>На главную</span>
        </button>
      </div>

      <div class="text-center space-y-2">
        <div class="inline-flex h-12 w-12 items-center justify-center rounded-xl bg-emerald-500/10 border border-emerald-500/20 text-emerald-400">
          <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z" />
          </svg>
        </div>
        <h1 class="text-xl font-semibold tracking-tight">ASIC Monitor</h1>
        <p class="text-xs text-gray-400">
          {{ step === 'password' ? 'Вход в систему' : 'Двухфакторная аутентификация' }}
        </p>
      </div>

      <div
        v-if="error"
        class="rounded-lg bg-red-500/10 border border-red-500/30 px-3 py-2 text-xs text-red-300"
      >
        {{ error }}
      </div>

      <form v-if="step === 'password'" class="space-y-4" @submit.prevent="submitPassword">
        <div class="space-y-1">
          <label class="text-xs text-gray-400">Логин</label>
          <input
            v-model="username"
            type="text"
            autocomplete="username"
            required
            class="w-full rounded-lg bg-[#22242b] border border-[#2d3039] px-3 py-2.5 text-sm text-white outline-none focus:border-emerald-500/60"
          />
        </div>
        <div class="space-y-1">
          <label class="text-xs text-gray-400">Пароль</label>
          <input
            v-model="password"
            type="password"
            autocomplete="current-password"
            required
            class="w-full rounded-lg bg-[#22242b] border border-[#2d3039] px-3 py-2.5 text-sm text-white outline-none focus:border-emerald-500/60"
          />
        </div>
        <button
          type="submit"
          :disabled="loading"
          class="w-full rounded-lg bg-emerald-500 hover:bg-emerald-600 disabled:opacity-50 py-2.5 text-sm font-semibold text-[#121316] transition active:scale-[0.98]"
        >
          {{ loading ? 'Вход...' : 'Войти' }}
        </button>
      </form>

      <div v-else class="space-y-4">
        <div v-if="twoFAMode === 'webauthn'" class="space-y-4 text-center">
          <button
            @click="submitWebAuthn"
            :disabled="loading"
            class="mx-auto flex h-24 w-24 items-center justify-center rounded-full bg-emerald-500/10 border-2 border-emerald-500/50 text-emerald-400 shadow-[0_0_24px_rgba(16,185,129,0.2)] transition hover:bg-emerald-500/20 active:scale-95"
          >
            <svg class="h-11 w-11" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 11c0 3.517-1.009 6.799-2.753 9.571m-3.44-2.04l.054-.09A13.916 13.916 0 008 11a4 4 0 118 0c0 1.017-.07 2.019-.203 3m-2.118 6.844A21.88 21.88 0 0015.171 17m3.839 1.132c.645-2.266.99-4.659.99-7.132A8 8 0 008 4.07M3 15.364c.64-1.319 1-2.8 1-4.364 0-1.457.39-2.823 1.07-4" />
            </svg>
          </button>
          <p class="text-xs text-gray-400">Нажмите для входа по Passkey, отпечатку или YubiKey</p>
        </div>

        <form v-else class="space-y-3" @submit.prevent="submitCode">
          <div class="space-y-1">
            <label class="text-xs text-gray-400">
              {{ twoFAMode === 'recovery' ? 'Резервный код (XXXXX-XXXXX)' : 'Код из приложения (6 цифр)' }}
            </label>
            <input
              v-model="code"
              type="text"
              autocomplete="one-time-code"
              :placeholder="twoFAMode === 'recovery' ? 'ABCDE-12345' : '000000'"
              required
              class="w-full rounded-lg bg-[#22242b] border border-[#2d3039] px-3 py-2.5 text-center text-base tracking-widest text-white outline-none focus:border-emerald-500/60"
            />
          </div>
          <button
            type="submit"
            :disabled="loading"
            class="w-full rounded-lg bg-emerald-500 hover:bg-emerald-600 disabled:opacity-50 py-2.5 text-sm font-semibold text-[#121316] transition"
          >
            {{ loading ? 'Проверка...' : 'Подтвердить' }}
          </button>
        </form>

        <div class="flex flex-wrap items-center justify-center gap-3 pt-2 text-[11px] text-gray-400">
          <button
            v-if="methods.includes('webauthn') && twoFAMode !== 'webauthn'"
            @click="twoFAMode = 'webauthn'; error = ''"
            class="hover:text-emerald-400"
          >
            Passkey / Биометрия
          </button>
          <button
            v-if="methods.includes('totp') && twoFAMode !== 'totp'"
            @click="twoFAMode = 'totp'; code = ''; error = ''"
            class="hover:text-emerald-400"
          >
            2FA-код (TOTP)
          </button>
          <button
            v-if="twoFAMode !== 'recovery'"
            @click="twoFAMode = 'recovery'; code = ''; error = ''"
            class="hover:text-emerald-400"
          >
            Резервные коды
          </button>
          <button
            @click="step = 'password'; password = ''; code = ''; error = ''"
            class="hover:text-white"
          >
            Назад
          </button>
        </div>
      </div>
    </div>
  </div>
</template>