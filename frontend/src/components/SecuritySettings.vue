<script setup lang="ts">
import { ref, computed, onMounted } from 'vue'
import { apiRequest } from '../api/client'

defineProps<{
  theme: 'dark' | 'light'
}>()

interface AuthMe {
  user_id: number
  username?: string
  '2fa_verified': boolean
  methods: string[]
}

interface WebAuthnCred {
  id: string
  name?: string
  created_at?: string
}

interface TOTPSetupRes {
  secret?: string
  otpauth_url?: string
  qr_code?: string
  recovery_codes?: string[]
}

const loading = ref(true)
const me = ref<AuthMe>({ user_id: 0, username: '', '2fa_verified': false, methods: [] })
const waCreds = ref<WebAuthnCred[]>([])

// Смена пароля
const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const revokeOthers = ref(true)
const pwdBusy = ref(false)
const pwdMsg = ref('')
const pwdErr = ref('')

// TOTP
const totpSetup = ref<TOTPSetupRes | null>(null)
const totpCode = ref('')
const totpDisablePass = ref('')
const totpDisableOpen = ref(false)
const totpBusy = ref(false)
const totpMsg = ref('')
const totpErr = ref('')

// WebAuthn / Passkeys
const waKeyName = ref('')
const waBusy = ref(false)
const waMsg = ref('')
const waErr = ref('')

const hasTOTP = computed(() => (me.value.methods || []).includes('totp'))
const hasWebAuthn = computed(() => (me.value.methods || []).includes('webauthn'))

const b64urlToBuf = (b64url: string): ArrayBuffer => {
  const pad = '='.repeat((4 - (b64url.length % 4)) % 4)
  const b64 = (b64url + pad).replace(/-/g, '+').replace(/_/g, '/')
  const raw = atob(b64)
  const out = new Uint8Array(raw.length)
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i)
  return out.buffer
}

const bufToB64url = (buf: ArrayBuffer | null): string => {
  if (!buf) return ''
  const bytes = new Uint8Array(buf)
  let s = ''
  for (let i = 0; i < bytes.byteLength; i++) s += String.fromCharCode(bytes[i])
  return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
}

const loadAll = async () => {
  loading.value = true
  try {
    const info = await apiRequest<AuthMe>('/api/auth/me')
    me.value = info
  } catch (err: any) {
    console.warn('auth/me error:', err)
  }
  try {
    const list = await apiRequest<WebAuthnCred[]>('/api/auth/webauthn/credentials')
    waCreds.value = Array.isArray(list) ? list : []
  } catch {
    waCreds.value = []
  } finally {
    loading.value = false
  }
}

onMounted(loadAll)

const handleChangePassword = async () => {
  pwdMsg.value = ''
  pwdErr.value = ''
  if (!currentPassword.value || !newPassword.value) {
    pwdErr.value = 'Заполните текущий и новый пароль'
    return
  }
  if (newPassword.value.length < 8) {
    pwdErr.value = 'Новый пароль должен быть не короче 8 символов'
    return
  }
  if (newPassword.value !== confirmPassword.value) {
    pwdErr.value = 'Пароли не совпадают'
    return
  }

  pwdBusy.value = true
  try {
    await apiRequest('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify({
        current_password: currentPassword.value,
        new_password: newPassword.value,
        revoke_others: revokeOthers.value,
      }),
    })
    currentPassword.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
    pwdMsg.value = 'Пароль успешно изменён'
  } catch (err: any) {
    pwdErr.value = err?.message || 'Ошибка смены пароля'
  } finally {
    pwdBusy.value = false
  }
}

const startTOTPSetup = async () => {
  totpErr.value = ''
  totpMsg.value = ''
  totpBusy.value = true
  try {
    totpSetup.value = await apiRequest<TOTPSetupRes>('/api/auth/totp/setup', { method: 'POST' })
    totpCode.value = ''
  } catch (err: any) {
    totpErr.value = err?.message || 'Не удалось начать настройку TOTP'
  } finally {
    totpBusy.value = false
  }
}

const verifyTOTPSetup = async () => {
  totpErr.value = ''
  totpMsg.value = ''
  const code = totpCode.value.replace(/\s+/g, '')
  if (code.length < 6) {
    totpErr.value = 'Введите 6-значный код из приложения'
    return
  }
  totpBusy.value = true
  try {
    await apiRequest('/api/auth/totp/verify', {
      method: 'POST',
      body: JSON.stringify({ code }),
    })
    totpSetup.value = null
    totpCode.value = ''
    totpMsg.value = 'TOTP успешно подключён'
    await loadAll()
  } catch (err: any) {
    totpErr.value = err?.message || 'Неверный код'
  } finally {
    totpBusy.value = false
  }
}

const disableTOTP = async () => {
  totpErr.value = ''
  totpMsg.value = ''
  if (!totpDisablePass.value) {
    totpErr.value = 'Введите пароль для подтверждения'
    return
  }
  totpBusy.value = true
  try {
    await apiRequest('/api/auth/totp/disable', {
      method: 'POST',
      body: JSON.stringify({ password: totpDisablePass.value }),
    })
    totpDisablePass.value = ''
    totpDisableOpen.value = false
    totpMsg.value = 'TOTP отключён'
    await loadAll()
  } catch (err: any) {
    totpErr.value = err?.message || 'Не удалось отключить TOTP'
  } finally {
    totpBusy.value = false
  }
}

const addWebAuthnKey = async () => {
  waErr.value = ''
  waMsg.value = ''
  if (!window.PublicKeyCredential || !navigator.credentials?.create) {
    waErr.value = 'Браузер не поддерживает WebAuthn / Passkeys (нужен HTTPS)'
    return
  }

  waBusy.value = true
  try {
    const begin = await apiRequest<any>('/api/auth/webauthn/register/begin', {
      method: 'POST',
      body: JSON.stringify({ name: waKeyName.value.trim() || undefined }),
    })

    const pub = begin.publicKey || begin
    const publicKey: PublicKeyCredentialCreationOptions = {
      ...pub,
      challenge: b64urlToBuf(pub.challenge),
      user: {
        ...pub.user,
        id: b64urlToBuf(pub.user.id),
      },
      excludeCredentials: Array.isArray(pub.excludeCredentials)
        ? pub.excludeCredentials.map((c: any) => ({ ...c, id: b64urlToBuf(c.id) }))
        : undefined,
    }

    const cred = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null
    if (!cred) throw new Error('Регистрация отменена')

    const att = cred.response as AuthenticatorAttestationResponse
    const payload = {
      id: cred.id,
      rawId: bufToB64url(cred.rawId),
      type: cred.type,
      name: waKeyName.value.trim() || undefined,
      response: {
        attestationObject: bufToB64url(att.attestationObject),
        clientDataJSON: bufToB64url(att.clientDataJSON),
      },
    }

    await apiRequest('/api/auth/webauthn/register/finish', {
      method: 'POST',
      body: JSON.stringify(payload),
    })

    waKeyName.value = ''
    waMsg.value = 'Ключ безопасности добавлен'
    await loadAll()
  } catch (err: any) {
    waErr.value = err?.message || 'Ошибка регистрации ключа'
  } finally {
    waBusy.value = false
  }
}

const deleteWebAuthnKey = async (id: string) => {
  if (!confirm('Удалить этот ключ безопасности?')) return
  waErr.value = ''
  waMsg.value = ''
  waBusy.value = true
  try {
    await apiRequest(`/api/auth/webauthn/credentials/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
    waMsg.value = 'Ключ удалён'
    await loadAll()
  } catch (err: any) {
    waErr.value = err?.message || 'Не удалось удалить ключ'
  } finally {
    waBusy.value = false
  }
}

const copyText = async (txt: string) => {
  try {
    await navigator.clipboard.writeText(txt)
  } catch {}
}
</script>

<template>
  <section
    class="rounded-2xl border p-4 space-y-5"
    :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
  >
    <div class="flex items-center justify-between gap-2">
      <div>
        <h3 class="text-[15px] font-extrabold">Профиль и безопасность (2FA)</h3>
        <p class="text-xs mt-0.5" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
          Пользователь: <span class="font-bold">{{ me.username || `#${me.user_id || '?'}` }}</span>
        </p>
      </div>
      <div class="flex items-center gap-1.5 text-[11px] font-extrabold">
        <span
          class="px-2 py-0.5 rounded-full border"
          :class="hasTOTP
            ? (theme === 'light' ? 'bg-emerald-50 text-emerald-800 border-emerald-400' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500/50')
            : (theme === 'light' ? 'bg-slate-100 text-slate-500 border-slate-300' : 'bg-zinc-800 text-zinc-400 border-zinc-700')"
        >
          TOTP: {{ hasTOTP ? 'ВКЛ' : 'ВЫКЛ' }}
        </span>
        <span
          class="px-2 py-0.5 rounded-full border"
          :class="hasWebAuthn
            ? (theme === 'light' ? 'bg-emerald-50 text-emerald-800 border-emerald-400' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500/50')
            : (theme === 'light' ? 'bg-slate-100 text-slate-500 border-slate-300' : 'bg-zinc-800 text-zinc-400 border-zinc-700')"
        >
          Passkey: {{ waCreds.length }}
        </span>
      </div>
    </div>

    <div v-if="loading" class="text-xs opacity-70">Загрузка настроек безопасности...</div>

    <!-- 1. Смена пароля -->
    <div class="space-y-2.5 pt-3 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
      <div class="text-[13px] font-extrabold">Смена пароля</div>
      <div class="grid gap-2">
        <input
          v-model="currentPassword"
          type="password"
          autocomplete="current-password"
          placeholder="Текущий пароль"
          class="w-full px-3 py-2 rounded-xl border text-[14px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
        />
        <input
          v-model="newPassword"
          type="password"
          autocomplete="new-password"
          placeholder="Новый пароль (мин. 8 символов)"
          class="w-full px-3 py-2 rounded-xl border text-[14px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
        />
        <input
          v-model="confirmPassword"
          type="password"
          autocomplete="new-password"
          placeholder="Повторите новый пароль"
          class="w-full px-3 py-2 rounded-xl border text-[14px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
        />
      </div>
      <label class="flex items-center gap-2 text-xs cursor-pointer">
        <input v-model="revokeOthers" type="checkbox" class="rounded" />
        <span>Завершить остальные активные сессии</span>
      </label>
      <div class="flex items-center gap-3">
        <button
          type="button"
          :disabled="pwdBusy"
          @click="handleChangePassword"
          class="px-3.5 py-2 rounded-xl bg-sky-600 hover:bg-sky-500 text-white text-xs font-extrabold disabled:opacity-50"
        >
          {{ pwdBusy ? 'Сохранение...' : 'Обновить пароль' }}
        </button>
        <span v-if="pwdMsg" class="text-xs font-bold text-emerald-500">{{ pwdMsg }}</span>
        <span v-if="pwdErr" class="text-xs font-bold text-red-500">{{ pwdErr }}</span>
      </div>
    </div>

    <!-- 2. TOTP -->
    <div class="space-y-2.5 pt-3 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
      <div class="flex items-center justify-between gap-2">
        <div>
          <div class="text-[13px] font-extrabold">Приложение-аутентификатор (TOTP)</div>
          <p class="text-xs opacity-70">Google Authenticator, Яндекс Ключ, Aegis, Bitwarden</p>
        </div>
        <button
          v-if="!hasTOTP && !totpSetup"
          type="button"
          :disabled="totpBusy"
          @click="startTOTPSetup"
          class="px-3 py-1.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold shrink-0"
        >
          Подключить
        </button>
        <button
          v-else-if="hasTOTP && !totpDisableOpen"
          type="button"
          @click="totpDisableOpen = true"
          class="px-3 py-1.5 rounded-xl border text-xs font-extrabold shrink-0"
          :class="theme === 'light' ? 'border-red-300 text-red-700 bg-red-50' : 'border-red-500/50 text-red-300 bg-red-500/10'"
        >
          Отключить
        </button>
      </div>

      <!-- Мастер подключения TOTP -->
      <div v-if="totpSetup" class="rounded-xl border p-3 space-y-3" :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'">
        <div v-if="totpSetup.qr_code" class="flex justify-center">
          <img :src="totpSetup.qr_code" alt="TOTP QR" class="w-44 h-44 rounded-lg bg-white p-2" />
        </div>
        <div v-if="totpSetup.secret" class="space-y-1">
          <div class="text-[11px] opacity-70">Секретный ключ (для ручного ввода):</div>
          <div class="flex items-center gap-2">
            <code class="flex-1 px-2.5 py-1.5 rounded-lg text-xs font-mono break-all" :class="theme === 'light' ? 'bg-white border border-slate-300' : 'bg-zinc-900 border border-zinc-700'">
              {{ totpSetup.secret }}
            </code>
            <button type="button" @click="copyText(totpSetup.secret!)" class="px-2.5 py-1.5 rounded-lg border text-xs font-bold" :class="theme === 'light' ? 'border-slate-300 bg-white' : 'border-zinc-700 bg-zinc-800'">
              Коп.
            </button>
          </div>
        </div>
        <div v-if="totpSetup.recovery_codes?.length" class="space-y-1">
          <div class="text-[11px] font-bold text-amber-500">Сохраните одноразовые коды восстановления:</div>
          <div class="grid grid-cols-2 gap-1 font-mono text-xs p-2 rounded-lg" :class="theme === 'light' ? 'bg-white border border-slate-300' : 'bg-zinc-900 border border-zinc-700'">
            <span v-for="rc in totpSetup.recovery_codes" :key="rc">{{ rc }}</span>
          </div>
        </div>
        <div class="flex items-center gap-2">
          <input
            v-model="totpCode"
            type="text"
            inputmode="numeric"
            maxlength="6"
            placeholder="Код из приложения (6 цифр)"
            class="flex-1 px-3 py-2 rounded-xl border text-[14px] font-mono tracking-widest"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-zinc-900 border-zinc-700 text-zinc-100'"
          />
          <button
            type="button"
            :disabled="totpBusy"
            @click="verifyTOTPSetup"
            class="px-3.5 py-2 rounded-xl bg-emerald-600 text-white text-xs font-extrabold"
          >
            Подтвердить
          </button>
          <button type="button" @click="totpSetup = null" class="px-2.5 py-2 text-xs opacity-70 hover:opacity-100">
            Отмена
          </button>
        </div>
      </div>

      <!-- Подтверждение отключения TOTP -->
      <div v-if="totpDisableOpen" class="flex items-center gap-2">
        <input
          v-model="totpDisablePass"
          type="password"
          placeholder="Текущий пароль для отключения"
          class="flex-1 px-3 py-2 rounded-xl border text-[14px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
        />
        <button type="button" :disabled="totpBusy" @click="disableTOTP" class="px-3 py-2 rounded-xl bg-red-600 text-white text-xs font-extrabold">
          Подтвердить
        </button>
        <button type="button" @click="totpDisableOpen = false; totpDisablePass = ''" class="px-2 py-2 text-xs opacity-70">
          Отмена
        </button>
      </div>

      <div v-if="totpMsg" class="text-xs font-bold text-emerald-500">{{ totpMsg }}</div>
      <div v-if="totpErr" class="text-xs font-bold text-red-500">{{ totpErr }}</div>
    </div>

    <!-- 3. WebAuthn / Passkeys -->
    <div class="space-y-2.5 pt-3 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
      <div>
        <div class="text-[13px] font-extrabold">Ключи доступа (WebAuthn / Passkeys)</div>
        <p class="text-xs opacity-70">FaceID, TouchID, Windows Hello, YubiKey</p>
      </div>

      <div v-if="waCreds.length" class="space-y-1.5">
        <div
          v-for="cred in waCreds"
          :key="cred.id"
          class="flex items-center justify-between gap-2 px-3 py-2 rounded-xl border"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
        >
          <div class="min-w-0">
            <div class="text-xs font-bold truncate">{{ cred.name || 'Ключ безопасности' }}</div>
            <div class="text-[11px] opacity-60 font-mono truncate">{{ cred.id }}</div>
          </div>
          <button
            type="button"
            :disabled="waBusy"
            @click="deleteWebAuthnKey(cred.id)"
            class="px-2.5 py-1 rounded-lg text-xs font-bold text-red-500 hover:bg-red-500/10 shrink-0"
          >
            Удалить
          </button>
        </div>
      </div>

      <div class="flex items-center gap-2">
        <input
          v-model="waKeyName"
          type="text"
          placeholder="Название ключа (например, iPhone или YubiKey)"
          class="flex-1 px-3 py-2 rounded-xl border text-[13px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
        />
        <button
          type="button"
          :disabled="waBusy"
          @click="addWebAuthnKey"
          class="px-3.5 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold whitespace-nowrap disabled:opacity-50"
        >
          {{ waBusy ? '...' : '+ Добавить ключ' }}
        </button>
      </div>
      <div v-if="waMsg" class="text-xs font-bold text-emerald-500">{{ waMsg }}</div>
      <div v-if="waErr" class="text-xs font-bold text-red-500">{{ waErr }}</div>
    </div>
  </section>
</template>