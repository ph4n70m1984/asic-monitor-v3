<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { apiRequest } from '../api/client'

defineProps<{
  theme: 'dark' | 'light'
}>()

interface AdminUser {
  id: number
  username: string
  role: 'admin' | 'user'
  max_sites: number
  max_miners: number
  used_sites: number
  expires_at: string | null
  is_expired: boolean
  is_active: boolean
  totp_enabled: boolean
  created_at: string
}

const users = ref<AdminUser[]>([])
const loading = ref(true)
const errMsg = ref('')
const okMsg = ref('')

// Быстрые пресеты срока + произвольная дата
const durationPresets = [
  { value: '24h', label: 'Сутки' },
  { value: '7d', label: 'Неделя' },
  { value: '30d', label: 'Месяц' },
  { value: '365d', label: 'Год' },
  { value: 'unlimited', label: 'Бессрочно' },
  { value: 'custom', label: 'Дата' },
]

// Форматирование Date -> value для <input type="datetime-local"> (в локальном времени)
const toLocalInput = (d: Date): string => {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

const defaultCustomDate = (): string => {
  const d = new Date()
  d.setMonth(d.getMonth() + 1)
  d.setHours(23, 59, 0, 0)
  return toLocalInput(d)
}

// Форма создания нового пользователя
const showCreate = ref(false)
const createForm = ref({
  username: '',
  password: '',
  role: 'user' as 'user' | 'admin',
  max_sites: 0,
  max_miners: 0,
  duration: '30d',
  custom_date: defaultCustomDate(),
})
const createBusy = ref(false)

// Модалка редактирования
const editingUser = ref<AdminUser | null>(null)
const editForm = ref({
  role: 'user' as 'user' | 'admin',
  max_sites: 0,
  max_miners: 0,
  duration: '', // пусто = не менять текущий срок
  custom_date: defaultCustomDate(),
  password: '', // пусто = не менять пароль
})
const editBusy = ref(false)

const showOk = (msg: string) => {
  okMsg.value = msg
  errMsg.value = ''
  setTimeout(() => {
    if (okMsg.value === msg) okMsg.value = ''
  }, 4000)
}

const resolveDuration = (mode: string, customDate: string): { value: string | null; error?: string } => {
  if (mode !== 'custom') return { value: mode }
  if (!customDate) return { value: null, error: 'Укажите дату окончания доступа' }
  const parsed = new Date(customDate)
  if (Number.isNaN(parsed.getTime())) return { value: null, error: 'Некорректная дата' }
  return { value: parsed.toISOString() }
}

const loadUsers = async () => {
  loading.value = true
  errMsg.value = ''
  try {
    const res = await apiRequest<AdminUser[]>('/api/v1/admin/users')
    users.value = Array.isArray(res) ? res : []
  } catch (err: any) {
    errMsg.value = err?.message || 'Не удалось загрузить пользователей'
  } finally {
    loading.value = false
  }
}

onMounted(loadUsers)

const handleCreate = async () => {
  errMsg.value = ''
  if (createForm.value.username.trim().length < 3) {
    errMsg.value = 'Логин должен быть не короче 3 символов'
    return
  }
  if (createForm.value.password.length < 6) {
    errMsg.value = 'Пароль должен быть не короче 6 символов'
    return
  }

  const dur = resolveDuration(createForm.value.duration, createForm.value.custom_date)
  if (dur.error || !dur.value) {
    errMsg.value = dur.error || 'Некорректный срок доступа'
    return
  }

  createBusy.value = true
  try {
    await apiRequest('/api/v1/admin/users', {
      method: 'POST',
      body: JSON.stringify({
        username: createForm.value.username.trim(),
        password: createForm.value.password,
        role: createForm.value.role,
        max_sites: Math.max(0, Number(createForm.value.max_sites) || 0),
        max_miners: Math.max(0, Number(createForm.value.max_miners) || 0),
        duration: dur.value,
      }),
    })
    showCreate.value = false
    createForm.value = {
      username: '',
      password: '',
      role: 'user',
      max_sites: 0,
      max_miners: 0,
      duration: '30d',
      custom_date: defaultCustomDate(),
    }
    showOk('Пользователь создан')
    await loadUsers()
  } catch (err: any) {
    errMsg.value = err?.message || 'Ошибка создания пользователя'
  } finally {
    createBusy.value = false
  }
}

const openEdit = (u: AdminUser) => {
  editingUser.value = u
  editForm.value = {
    role: u.role,
    max_sites: u.max_sites,
    max_miners: u.max_miners,
    duration: '',
    custom_date: u.expires_at ? toLocalInput(new Date(u.expires_at)) : defaultCustomDate(),
    password: '',
  }
}

const handleSaveEdit = async () => {
  if (!editingUser.value) return
  errMsg.value = ''

  const payload: Record<string, any> = {
    role: editForm.value.role,
    max_sites: Math.max(0, Number(editForm.value.max_sites) || 0),
    max_miners: Math.max(0, Number(editForm.value.max_miners) || 0),
  }

  if (editForm.value.duration) {
    const dur = resolveDuration(editForm.value.duration, editForm.value.custom_date)
    if (dur.error || !dur.value) {
      errMsg.value = dur.error || 'Некорректный срок доступа'
      return
    }
    payload.duration = dur.value
  }

  if (editForm.value.password.trim()) payload.password = editForm.value.password

  editBusy.value = true
  try {
    await apiRequest(`/api/v1/admin/users/${editingUser.value.id}`, {
      method: 'PUT',
      body: JSON.stringify(payload),
    })
    editingUser.value = null
    showOk('Изменения сохранены')
    await loadUsers()
  } catch (err: any) {
    errMsg.value = err?.message || 'Ошибка сохранения'
  } finally {
    editBusy.value = false
  }
}

const toggleActive = async (u: AdminUser) => {
  errMsg.value = ''
  try {
    await apiRequest(`/api/v1/admin/users/${u.id}`, {
      method: 'PUT',
      body: JSON.stringify({ is_active: !u.is_active }),
    })
    showOk(u.is_active ? `Пользователь ${u.username} заблокирован` : `Пользователь ${u.username} разблокирован`)
    await loadUsers()
  } catch (err: any) {
    errMsg.value = err?.message || 'Не удалось изменить статус'
  }
}

const handleDelete = async (u: AdminUser) => {
  if (!confirm(`Удалить пользователя «${u.username}» и все его сессии?`)) return
  errMsg.value = ''
  try {
    await apiRequest(`/api/v1/admin/users/${u.id}`, { method: 'DELETE' })
    showOk(`Пользователь ${u.username} удалён`)
    await loadUsers()
  } catch (err: any) {
    errMsg.value = err?.message || 'Не удалось удалить пользователя'
  }
}

const formatExpiry = (iso: string | null) => {
  if (!iso) return 'Бессрочно'
  try {
    return new Date(iso).toLocaleString('ru-RU', {
      day: '2-digit',
      month: '2-digit',
      year: 'numeric',
      hour: '2-digit',
      minute: '2-digit',
    })
  } catch {
    return iso
  }
}
</script>

<template>
  <section
    class="rounded-2xl border p-4 space-y-4"
    :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
  >
    <!-- Заголовок -->
    <div class="flex items-center justify-between gap-2">
      <div>
        <h3 class="text-[15px] font-extrabold">Пользователи и квоты</h3>
        <p class="text-xs mt-0.5" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
          Лимиты площадок, ASIC и срок действия доступа (0 = без ограничений)
        </p>
      </div>
      <button
        type="button"
        @click="showCreate = !showCreate"
        class="px-3 py-2 rounded-xl text-xs font-extrabold whitespace-nowrap transition"
        :class="showCreate
          ? (theme === 'light' ? 'bg-slate-200 text-slate-800' : 'bg-zinc-800 text-zinc-200')
          : 'bg-emerald-600 hover:bg-emerald-500 text-white'"
      >
        {{ showCreate ? 'Закрыть' : '+ Добавить' }}
      </button>
    </div>

    <div v-if="okMsg" class="text-xs font-bold text-emerald-500">{{ okMsg }}</div>
    <div v-if="errMsg" class="text-xs font-bold text-red-500">{{ errMsg }}</div>

    <!-- Форма создания -->
    <div
      v-if="showCreate"
      class="rounded-xl border p-3.5 space-y-3"
      :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'"
    >
      <div class="text-xs font-extrabold">Новый пользователь</div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
        <input
          v-model="createForm.username"
          type="text"
          placeholder="Логин (мин. 3 символа)"
          class="w-full px-3 py-2 rounded-xl border text-sm font-medium"
          :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
        />
        <input
          v-model="createForm.password"
          type="password"
          placeholder="Пароль (мин. 6 символов)"
          class="w-full px-3 py-2 rounded-xl border text-sm font-medium"
          :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
        />
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
        <div>
          <label class="block text-[11px] font-bold opacity-70 mb-1">Роль</label>
          <select
            v-model="createForm.role"
            class="w-full px-3 py-2 rounded-xl border text-sm font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
          >
            <option value="user">Пользователь</option>
            <option value="admin">Админ</option>
          </select>
        </div>
        <div>
          <label class="block text-[11px] font-bold opacity-70 mb-1">Макс. площадок (0=∞)</label>
          <input
            v-model.number="createForm.max_sites"
            type="number"
            min="0"
            class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
          />
        </div>
        <div>
          <label class="block text-[11px] font-bold opacity-70 mb-1">Макс. ASIC (0=∞)</label>
          <input
            v-model.number="createForm.max_miners"
            type="number"
            min="0"
            class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
          />
        </div>
      </div>

      <div class="space-y-2">
        <label class="block text-[11px] font-bold opacity-70">Срок действия доступа</label>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="p in durationPresets"
            :key="p.value"
            type="button"
            @click="createForm.duration = p.value"
            class="px-2.5 py-1.5 rounded-lg border text-xs font-bold transition"
            :class="createForm.duration === p.value
              ? 'bg-emerald-600 text-white border-emerald-600'
              : (theme === 'light' ? 'bg-white border-slate-300 text-slate-700' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-300')"
          >
            {{ p.label }}
          </button>
        </div>
        <div v-if="createForm.duration === 'custom'" class="pt-1">
          <input
            v-model="createForm.custom_date"
            type="datetime-local"
            class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
          />
        </div>
      </div>

      <button
        type="button"
        :disabled="createBusy"
        @click="handleCreate"
        class="w-full py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold disabled:opacity-50"
      >
        {{ createBusy ? 'Создание...' : 'Создать пользователя' }}
      </button>
    </div>

    <!-- Список пользователей -->
    <div v-if="loading" class="text-xs opacity-60">Загрузка...</div>
    <div v-else-if="users.length === 0" class="text-xs opacity-60 text-center py-4">Пользователи не найдены</div>

    <div v-else class="space-y-2.5">
      <div
        v-for="u in users"
        :key="u.id"
        class="rounded-xl border p-3.5 space-y-2.5"
        :class="theme === 'light' ? 'bg-slate-50/70 border-slate-200' : 'bg-[#121316] border-zinc-800'"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0 space-y-1">
            <div class="flex items-center flex-wrap gap-1.5">
              <span class="font-extrabold text-sm truncate">{{ u.username }}</span>
              <span
                class="px-2 py-0.5 rounded-full border text-[10px] font-bold"
                :class="u.role === 'admin'
                  ? 'bg-sky-500/15 text-sky-500 border-sky-500/30'
                  : 'bg-slate-500/15 text-slate-400 border-slate-500/30'"
              >
                {{ u.role === 'admin' ? 'Admin' : 'User' }}
              </span>
              <span
                v-if="!u.is_active"
                class="px-2 py-0.5 rounded-full border text-[10px] font-bold bg-red-500/15 text-red-500 border-red-500/30"
              >
                Заблокирован
              </span>
              <span
                v-else-if="u.is_expired"
                class="px-2 py-0.5 rounded-full border text-[10px] font-bold bg-amber-500/15 text-amber-500 border-amber-500/30"
              >
                Истёк
              </span>
              <span
                v-else
                class="px-2 py-0.5 rounded-full border text-[10px] font-bold bg-emerald-500/15 text-emerald-500 border-emerald-500/30"
              >
                Активен
              </span>
            </div>

            <div class="text-[11px] flex flex-wrap gap-x-3 gap-y-0.5" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
              <span>Площадки: <b>{{ u.used_sites }} / {{ u.max_sites === 0 ? '∞' : u.max_sites }}</b></span>
              <span>ASIC: <b>{{ u.max_miners === 0 ? '∞' : u.max_miners }}</b></span>
              <span>До: <b>{{ formatExpiry(u.expires_at) }}</b></span>
              <span v-if="u.totp_enabled" class="text-emerald-500 font-bold">TOTP</span>
            </div>
          </div>

          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              @click="openEdit(u)"
              class="px-2.5 py-1.5 rounded-lg border text-[11px] font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
            >
              Изменить
            </button>
            <button
              type="button"
              @click="toggleActive(u)"
              class="px-2.5 py-1.5 rounded-lg border text-[11px] font-bold"
              :class="u.is_active
                ? (theme === 'light' ? 'bg-amber-50 border-amber-300 text-amber-800' : 'bg-amber-500/10 border-amber-500/40 text-amber-300')
                : (theme === 'light' ? 'bg-emerald-50 border-emerald-300 text-emerald-800' : 'bg-emerald-500/10 border-emerald-500/40 text-emerald-300')"
            >
              {{ u.is_active ? 'Блок' : 'Разблок' }}
            </button>
            <button
              type="button"
              @click="handleDelete(u)"
              class="px-2.5 py-1.5 rounded-lg text-[11px] font-bold text-red-500 hover:bg-red-500/10"
            >
              Удалить
            </button>
          </div>
        </div>
      </div>
    </div>

    <!-- Модалка редактирования -->
    <div
      v-if="editingUser"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 px-4 backdrop-blur-xs"
      @click.self="editingUser = null"
    >
      <div
        class="w-full max-w-md rounded-2xl border p-5 space-y-4 shadow-2xl"
        :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
      >
        <div class="flex items-center justify-between">
          <h4 class="text-sm font-extrabold">Редактирование: {{ editingUser.username }}</h4>
          <button type="button" @click="editingUser = null" class="text-xs opacity-60 hover:opacity-100 px-1.5 py-1">✕</button>
        </div>

        <div class="grid grid-cols-3 gap-2.5">
          <div>
            <label class="block text-[11px] font-bold opacity-70 mb-1">Роль</label>
            <select
              v-model="editForm.role"
              class="w-full px-2.5 py-2 rounded-xl border text-xs font-bold"
              :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'"
            >
              <option value="user">User</option>
              <option value="admin">Admin</option>
            </select>
          </div>
          <div>
            <label class="block text-[11px] font-bold opacity-70 mb-1">Площадки (0=∞)</label>
            <input
              v-model.number="editForm.max_sites"
              type="number"
              min="0"
              class="w-full px-2.5 py-2 rounded-xl border text-xs font-mono font-bold"
              :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'"
            />
          </div>
          <div>
            <label class="block text-[11px] font-bold opacity-70 mb-1">ASIC (0=∞)</label>
            <input
              v-model.number="editForm.max_miners"
              type="number"
              min="0"
              class="w-full px-2.5 py-2 rounded-xl border text-xs font-mono font-bold"
              :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'"
            />
          </div>
        </div>

        <div class="space-y-2">
          <label class="block text-[11px] font-bold opacity-70">Продлить / изменить срок</label>
          <div class="flex flex-wrap gap-1.5">
            <button
              type="button"
              @click="editForm.duration = ''"
              class="px-2.5 py-1 rounded-lg border text-[11px] font-bold"
              :class="editForm.duration === ''
                ? 'bg-sky-600 text-white border-sky-600'
                : (theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700')"
            >
              Не менять
            </button>
            <button
              v-for="p in durationPresets"
              :key="p.value"
              type="button"
              @click="editForm.duration = p.value"
              class="px-2.5 py-1 rounded-lg border text-[11px] font-bold"
              :class="editForm.duration === p.value
                ? 'bg-emerald-600 text-white border-emerald-600'
                : (theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700')"
            >
              {{ p.label }}
            </button>
          </div>
          <div v-if="editForm.duration === 'custom'" class="pt-1">
            <input
              v-model="editForm.custom_date"
              type="datetime-local"
              class="w-full px-3 py-2 rounded-xl border text-xs font-mono font-bold"
              :class="theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
          </div>
        </div>

        <div>
          <label class="block text-[11px] font-bold opacity-70 mb-1">Сброс пароля (необязательно)</label>
          <input
            v-model="editForm.password"
            type="password"
            placeholder="Оставьте пустым, чтобы не менять"
            class="w-full px-3 py-2 rounded-xl border text-xs"
            :class="theme === 'light' ? 'bg-slate-50 border-slate-300' : 'bg-[#121316] border-zinc-700'"
          />
        </div>

        <div class="flex items-center justify-end gap-2 pt-1">
          <button
            type="button"
            @click="editingUser = null"
            class="px-3.5 py-2 rounded-xl border text-xs font-bold"
            :class="theme === 'light' ? 'border-slate-300' : 'border-zinc-700'"
          >
            Отмена
          </button>
          <button
            type="button"
            :disabled="editBusy"
            @click="handleSaveEdit"
            class="px-4 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold disabled:opacity-50"
          >
            {{ editBusy ? 'Сохранение...' : 'Сохранить' }}
          </button>
        </div>
      </div>
    </div>
  </section>
</template>