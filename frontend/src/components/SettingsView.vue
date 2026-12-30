<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { farmAdapter } from '../api/farmAdapter'
import { apiRequest } from '../api/client'
import SecuritySettings from './SecuritySettings.vue'
import UsersAdmin from './UsersAdmin.vue'
import type {
  MonitorThresholds,
  PushSettings,
  PollingSettings,
  VendorCredentials,
  UpdateCheckResult
} from '../types/farm'

export type SettingsSection =
  | 'index'
  | 'security'
  | 'users'
  | 'monitoring'
  | 'credentials'
  | 'push'
  | 'plugins'
  | 'backup'
  | 'about'

export interface PluginItem {
  id: string
  name: string
  version: string
  description: string
  enabled: boolean
}

const props = defineProps<{
  theme: 'dark' | 'light'
  thresholds: MonitorThresholds
  vendorCreds: VendorCredentials
  polling: PollingSettings
  push: PushSettings
  updateInfo: UpdateCheckResult | null
  checkingUpdate: boolean
  installingUpdate: boolean
  updateStatusMsg: string
  updateErrorMsg: string
  testPushMsg: string
  plugins?: PluginItem[]
  userRole?: string
}>()

const emit = defineEmits<{
  (e: 'save-thresholds', val: MonitorThresholds): void
  (e: 'save-vendor-creds', val: VendorCredentials): void
  (e: 'save-polling', val: PollingSettings): void
  (e: 'save-push', val: PushSettings): void
  (e: 'test-push'): void
  (e: 'check-updates'): void
  (e: 'install-update'): void
  (e: 'config-imported'): void
  (e: 'toggle-plugin', pluginId: string, enabled: boolean): void
  (e: 'configure-plugin', pluginId: string): void
}>()

// Навигация и поиск
const activeSection = ref<SettingsSection>('index')
const searchQuery = ref('')

// Проверка роли для раздела «Пользователи и квоты» (только PWA + admin)
const currentRole = ref<string>(props.userRole || '')
const isAdmin = computed(() => currentRole.value === 'admin')

watch(() => props.userRole, (val) => {
  if (val) currentRole.value = val
})

onMounted(async () => {
  if (farmAdapter.isPWA && !currentRole.value) {
    try {
      const me = await apiRequest<{ role?: string }>('/api/auth/me')
      if (me?.role) currentRole.value = me.role
    } catch {
      // игнорируем, если не удалось получить роль
    }
  }
})

// Стек технологий проекта для раздела «О приложении»
const techStack = [
  {
    group: 'Языки',
    items: ['Go 1.23', 'Rust (stable)', 'TypeScript', 'Vue 3 SFC', 'C/C++ (FFI / NDK)']
  },
  {
    group: 'Платформы и UI',
    items: ['Wails v3', 'Vue 3', 'Tailwind CSS', 'Android (Kotlin / Gradle)', 'Windows (MinGW-w64)']
  },
  {
    group: 'Ядро, сеть и агенты',
    items: ['asic-rs / asic-rs-ffi', 'cgo (Rust FFI)', 'WireGuard (userspace)', 'Relay REST API', 'OpenWrt (aarch64 musl / zig cc)']
  },
  {
    group: 'Сборка и CI/CD',
    items: ['Node.js 20', 'CMake & Ninja', 'Zig 0.13.0', 'UPX', 'GitHub Actions']
  }
]

// Локальные формы
const thresholdsForm = ref<MonitorThresholds>({ ...props.thresholds })
const thresholdsSavedMsg = ref(false)

const vendorCredsForm = ref<VendorCredentials>({
  bitmain: { ...props.vendorCreds.bitmain },
  whatsminer: { ...props.vendorCreds.whatsminer },
  vnish: { ...props.vendorCreds.vnish }
})
const vendorCredsSavedMsg = ref(false)
const showVendorPasswords = ref(false)

const pollingForm = ref<PollingSettings>({ ...props.polling })
const pollingSavedMsg = ref(false)
const scanPresets = [0, 2, 5, 15, 30]
const pollPresets = [10, 30, 60, 120]

const pushForm = ref<PushSettings>({
  ...props.push,
  notifyWhitelist: props.push.notifyWhitelist ?? true
})
const pushSavedMsg = ref(false)
const offlinePresets = [1, 3, 5, 10, 15]

// Состояние резервной копии / импорта настроек
const backupOpen = ref(false)
const backupJsonText = ref('')
const backupStatusMsg = ref('')
const backupErrorMsg = ref('')
const backupBusy = ref(false)
const confirmImport = ref(false)
let confirmImportTimer: ReturnType<typeof setTimeout> | null = null
const fileInputRef = ref<HTMLInputElement | null>(null)

// Заготовка списка плагинов (если не переданы с бэкенда)
const localPlugins = ref<PluginItem[]>(props.plugins ? [...props.plugins] : [])

watch(() => props.plugins, (v) => {
  if (v) localPlugins.value = [...v]
}, { deep: true })

watch(() => props.thresholds, (v) => { thresholdsForm.value = { ...v } }, { deep: true })
watch(() => props.vendorCreds, (v) => {
  vendorCredsForm.value = {
    bitmain: { ...v.bitmain },
    whatsminer: { ...v.whatsminer },
    vnish: { ...v.vnish }
  }
}, { deep: true })
watch(() => props.polling, (v) => { pollingForm.value = { ...v } }, { deep: true })
watch(() => props.push, (v) => {
  pushForm.value = {
    ...v,
    notifyWhitelist: v.notifyWhitelist ?? true
  }
}, { deep: true })

// Описание категорий для главного экрана настроек и поиска
const sections = computed(() => {
  const activePlugins = localPlugins.value.filter(p => p.enabled).length
  const scanStr = pollingForm.value.scan_interval_mins > 0
    ? `скан ${pollingForm.value.scan_interval_mins}м`
    : 'скан вручную'

  const list = [
    ...(farmAdapter.isPWA
      ? [
          {
            id: 'security' as SettingsSection,
            title: 'Профиль и безопасность (2FA)',
            subtitle: 'Пароль, TOTP и ключи WebAuthn / Passkeys',
            keywords: 'профиль пароль 2fa totp webauthn passkey ключ безопасность аутентификатор yubikey faceid touchid сессии',
            badge: 'Web',
            badgeCls: 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30',
            icon: 'shield'
          }
        ]
      : []),
    ...(farmAdapter.isPWA && isAdmin.value
      ? [
          {
            id: 'users' as SettingsSection,
            title: 'Пользователи и квоты',
            subtitle: 'Создание аккаунтов, лимиты площадок/ASIC и срок доступа',
            keywords: 'пользователи юзеры роли админ квота лимит срок доступ блокировка создание users rbac',
            badge: 'Admin',
            badgeCls: 'bg-sky-500/15 text-sky-500 border-sky-500/30',
            icon: 'users'
          }
        ]
      : []),
    {
      id: 'monitoring' as SettingsSection,
      title: 'Мониторинг и аварии',
      subtitle: `${pollingForm.value.poll_interval_sec}с • ${scanStr} • нагрев ${thresholdsForm.value.hot_temp_c}°C`,
      keywords: 'уставки хешрейт температура авария перегрев интервал опрос сканирование дежурный фоновый режим android',
      badge: pollingForm.value.duty_mode ? 'Дежурный' : '',
      badgeCls: 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30',
      icon: 'activity'
    },
    {
      id: 'credentials' as SettingsSection,
      title: 'Доступ к ASIC',
      subtitle: 'Bitmain, Whatsminer, Vnish',
      keywords: 'пароль логин доступ api bitmain antminer whatsminer microbt vnish root admin super',
      badge: '',
      badgeCls: '',
      icon: 'key'
    },
    {
      id: 'push' as SettingsSection,
      title: 'Уведомления (Push)',
      subtitle: pushForm.value.enabled
        ? `Вкл • задержка ${pushForm.value.offlineDelayMins} мин${pushForm.value.notifyWhitelist !== false ? ' • БС' : ''}`
        : 'Выключены',
      keywords: 'push пуш уведомления алерт оффлайн задержка повтор кулдаун тест бс белый список whitelist',
      badge: pushForm.value.enabled ? 'Вкл' : 'Выкл',
      badgeCls: pushForm.value.enabled
        ? 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30'
        : 'bg-slate-500/15 text-slate-400 border-slate-500/30',
      icon: 'bell'
    },
    {
      id: 'plugins' as SettingsSection,
      title: 'Плагины и модули',
      subtitle: localPlugins.value.length > 0
        ? `${activePlugins} из ${localPlugins.value.length} активны`
        : 'Расширения (скоро)',
      keywords: 'плагин plugin модуль расширение интеграция telegram mqtt webhook grafana',
      badge: localPlugins.value.length > 0 ? String(activePlugins) : '',
      badgeCls: 'bg-sky-500/15 text-sky-500 border-sky-500/30',
      icon: 'puzzle'
    },
    {
      id: 'backup' as SettingsSection,
      title: 'Резервная копия',
      subtitle: 'Экспорт и импорт JSON',
      keywords: 'бэкап backup резервная копия экспорт импорт json файл перенос настроек',
      badge: '',
      badgeCls: '',
      icon: 'database'
    },
    {
      id: 'about' as SettingsSection,
      title: 'О приложении',
      subtitle: `Версия v${props.updateInfo?.current_version || '3.0.0'} • стек и модули`,
      keywords: 'версия обновление update скачать установить changelog о приложении стек библиотеки языки go rust vue wails',
      badge: props.updateInfo?.has_update ? `v${props.updateInfo.latest_version}` : '',
      badgeCls: 'bg-sky-500/15 text-sky-500 border-sky-500/30',
      icon: 'info'
    }
  ]

  return list
})

const filteredSections = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return sections.value
  return sections.value.filter(s =>
    s.title.toLowerCase().includes(q) ||
    s.subtitle.toLowerCase().includes(q) ||
    s.keywords.toLowerCase().includes(q)
  )
})

const activeSectionMeta = computed(() =>
  sections.value.find(s => s.id === activeSection.value) || null
)

const openSection = (id: SettingsSection) => {
  activeSection.value = id
}

const goBack = () => {
  activeSection.value = 'index'
}

// Обработчики сохранения
const onSaveThresholds = () => {
  emit('save-thresholds', { ...thresholdsForm.value })
  thresholdsSavedMsg.value = true
  setTimeout(() => (thresholdsSavedMsg.value = false), 2500)
}

const onSaveVendorCreds = () => {
  emit('save-vendor-creds', {
    bitmain: { user: vendorCredsForm.value.bitmain.user.trim(), pass: vendorCredsForm.value.bitmain.pass },
    whatsminer: { user: vendorCredsForm.value.whatsminer.user.trim(), pass: vendorCredsForm.value.whatsminer.pass },
    vnish: { user: vendorCredsForm.value.vnish.user.trim(), pass: vendorCredsForm.value.vnish.pass }
  })
  vendorCredsSavedMsg.value = true
  setTimeout(() => (vendorCredsSavedMsg.value = false), 2500)
}

const onSavePolling = () => {
  const payload: PollingSettings = {
    poll_interval_sec: Math.min(3600, Math.max(5, Number(pollingForm.value.poll_interval_sec) || 30)),
    scan_interval_mins: Math.min(1440, Math.max(0, Number(pollingForm.value.scan_interval_mins) ?? 5)),
    duty_mode: Boolean(pollingForm.value.duty_mode)
  }
  pollingForm.value = { ...payload }
  emit('save-polling', payload)
  pollingSavedMsg.value = true
  setTimeout(() => (pollingSavedMsg.value = false), 2500)
}

const onSavePush = () => {
  const payload: PushSettings = {
    enabled: pushForm.value.enabled,
    offlineDelayMins: Math.max(0, Number(pushForm.value.offlineDelayMins) || 0),
    cooldownMins: Math.max(1, Number(pushForm.value.cooldownMins) || 15),
    notifyWhitelist: pushForm.value.notifyWhitelist ?? true
  }
  pushForm.value = { ...payload }
  emit('save-push', payload)
  pushSavedMsg.value = true
  setTimeout(() => (pushSavedMsg.value = false), 2500)
}

const onTogglePlugin = (plugin: PluginItem) => {
  plugin.enabled = !plugin.enabled
  emit('toggle-plugin', plugin.id, plugin.enabled)
}

// Экспорт / Импорт JSON
const handleExportJSON = async () => {
  if (backupBusy.value) return
  backupBusy.value = true
  backupErrorMsg.value = ''
  backupStatusMsg.value = ''
  confirmImport.value = false
  try {
    const raw = await farmAdapter.exportConfig()
    backupJsonText.value = raw || ''
    backupOpen.value = true

    if ((window as any).wails?.setClipboardText) {
      ;(window as any).wails.setClipboardText(backupJsonText.value)
      backupStatusMsg.value = 'Конфиг сформирован и скопирован в буфер обмена'
    } else if (navigator.clipboard && backupJsonText.value) {
      await navigator.clipboard.writeText(backupJsonText.value)
      backupStatusMsg.value = 'Конфиг сформирован и скопирован в буфер обмена'
    } else {
      backupStatusMsg.value = 'Конфиг сформирован — вы можете скопировать его ниже'
    }
  } catch (err: any) {
    backupErrorMsg.value = err?.message || String(err) || 'Ошибка экспорта настроек'
  } finally {
    backupBusy.value = false
  }
}

const handleDownloadFile = () => {
  if (!backupJsonText.value) return
  try {
    const blob = new Blob([backupJsonText.value], { type: 'application/json;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    const stamp = new Date().toISOString().slice(0, 10)
    a.href = url
    a.download = `asic-monitor-backup-${stamp}.json`
    a.click()
    URL.revokeObjectURL(url)
    backupStatusMsg.value = 'Файл бэкапа скачан'
  } catch (err: any) {
    backupErrorMsg.value = err?.message || 'Не удалось скачать файл'
  }
}

const triggerFilePick = () => {
  backupErrorMsg.value = ''
  backupStatusMsg.value = ''
  confirmImport.value = false
  backupOpen.value = true
  fileInputRef.value?.click()
}

const handleFileSelected = async (ev: Event) => {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    backupJsonText.value = (await file.text()).replace(/^\uFEFF/, '')
    backupStatusMsg.value = `Загружен файл ${file.name} — проверьте и нажмите «Применить бэкап»`
  } catch {
    backupErrorMsg.value = 'Не удалось прочитать выбранный файл'
  } finally {
    input.value = ''
  }
}

const handleImportJSON = async () => {
  if (backupBusy.value) return
  const trimmed = backupJsonText.value.replace(/^\uFEFF/, '').trim()
  if (!trimmed) {
    backupErrorMsg.value = 'Вставьте JSON или выберите файл бэкапа'
    return
  }

  // Безопасное двухэтапное подтверждение вместо блокирующего window.confirm()
  if (!confirmImport.value) {
    confirmImport.value = true
    backupErrorMsg.value = ''
    backupStatusMsg.value = 'Нажмите кнопку ещё раз для подтверждения перезаписи настроек'
    if (confirmImportTimer) clearTimeout(confirmImportTimer)
    confirmImportTimer = setTimeout(() => {
      confirmImport.value = false
    }, 5000)
    return
  }

  if (confirmImportTimer) {
    clearTimeout(confirmImportTimer)
    confirmImportTimer = null
  }
  confirmImport.value = false
  backupBusy.value = true
  backupErrorMsg.value = ''
  backupStatusMsg.value = ''
  try {
    await farmAdapter.importConfig(trimmed)
    backupStatusMsg.value = 'Настройки успешно восстановлены из бэкапа'
    emit('config-imported')
  } catch (err: any) {
    console.error('ImportConfigJSON error:', err)
    backupErrorMsg.value = err?.message || String(err) || 'Ошибка импорта настроек'
  } finally {
    backupBusy.value = false
  }
}
</script>

<template>
  <main class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-4">
    <!-- ==================== УРОВЕНЬ 1: ИНДЕКС КАТЕГОРИЙ + ПОИСК ==================== -->
    <template v-if="activeSection === 'index'">
      <div class="relative">
        <svg
          class="w-4 h-4 absolute left-3.5 top-1/2 -translate-y-1/2 opacity-50 pointer-events-none"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2.2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <circle cx="11" cy="11" r="8" />
          <path d="m21 21-4.3-4.3" />
        </svg>
        <input
          v-model="searchQuery"
          type="text"
          placeholder="Поиск по настройкам (пароль, 2FA, пользователи, пуш, скан...)"
          class="w-full pl-10 pr-9 py-2.5 rounded-2xl border text-sm font-medium transition focus:outline-emerald-500"
          :class="theme === 'light'
            ? 'bg-white border-slate-200 text-slate-900 placeholder-slate-400'
            : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100 placeholder-zinc-500'"
        />
        <button
          v-if="searchQuery"
          type="button"
          @click="searchQuery = ''"
          class="w-6 h-6 rounded-full absolute right-2.5 top-1/2 -translate-y-1/2 flex items-center justify-center text-xs opacity-60 hover:opacity-100"
        >
          ✕
        </button>
      </div>

      <div
        class="rounded-2xl border overflow-hidden divide-y"
        :class="theme === 'light'
          ? 'bg-white border-slate-200 divide-slate-100'
          : 'bg-[#1a1b1e] border-zinc-800 divide-zinc-800/80'"
      >
        <div
          v-if="filteredSections.length === 0"
          class="p-6 text-center text-sm"
          :class="theme === 'light' ? 'text-slate-400' : 'text-zinc-500'"
        >
          Ничего не найдено по запросу «{{ searchQuery }}»
        </div>

        <button
          v-for="item in filteredSections"
          :key="item.id"
          type="button"
          @click="openSection(item.id)"
          class="w-full px-4 py-3.5 flex items-center justify-between gap-3 text-left transition"
          :class="theme === 'light' ? 'hover:bg-slate-50 active:bg-slate-100' : 'hover:bg-[#222429] active:bg-zinc-800'"
        >
          <div class="flex items-center gap-3.5 min-w-0">
            <div
              class="w-9 h-9 rounded-xl flex items-center justify-center shrink-0 border"
              :class="theme === 'light'
                ? 'bg-slate-50 border-slate-200 text-slate-700'
                : 'bg-[#121316] border-zinc-800 text-zinc-300'"
            >
              <!-- Иконки категорий -->
              <svg v-if="item.icon === 'shield'" class="w-4 h-4 text-emerald-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                <path d="m9 12 2 2 4-4" />
              </svg>
              <svg v-else-if="item.icon === 'users'" class="w-4 h-4 text-sky-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
                <circle cx="9" cy="7" r="4" />
                <path d="M22 21v-2a4 4 0 0 0-3-3.87" />
                <path d="M16 3.13a4 4 0 0 1 0 7.75" />
              </svg>
              <svg v-else-if="item.icon === 'activity'" class="w-4 h-4 text-emerald-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M22 12h-4l-3 9L9 3l-3 9H2" />
              </svg>
              <svg v-else-if="item.icon === 'key'" class="w-4 h-4 text-amber-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="7.5" cy="15.5" r="5.5" />
                <path d="m21 2-9.6 9.6" />
                <path d="m15.5 7.5 3 3L22 7l-3-3" />
              </svg>
              <svg v-else-if="item.icon === 'bell'" class="w-4 h-4 text-indigo-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M6 8a6 6 0 0 1 12 0c0 7 3 9 3 9H3s3-2 3-9" />
                <path d="M10.3 21a1.94 1.94 0 0 0 3.4 0" />
              </svg>
              <svg v-else-if="item.icon === 'puzzle'" class="w-4 h-4 text-sky-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M19.439 7.85c-.049.322.059.648.289.878l1.568 1.568c.47.47.706 1.087.706 1.704s-.235 1.233-.706 1.704l-1.611 1.611a.98.98 0 0 1-.837.276c-.47-.07-.802-.48-.968-.925a2.501 2.501 0 1 0-3.214 3.214c.446.166.855.497.925.968a.979.979 0 0 1-.276.837l-1.61 1.61a2.404 2.404 0 0 1-1.705.707 2.402 2.402 0 0 1-1.704-.706l-1.568-1.568a1.026 1.026 0 0 0-.877-.29c-.493.074-.84.504-1.02.968a2.5 2.5 0 1 1-3.237-3.237c.464-.18.894-.527.967-1.02a1.026 1.026 0 0 0-.289-.877l-1.568-1.568A2.402 2.402 0 0 1 1.998 12c0-.617.236-1.234.706-1.704L4.23 8.77c.24-.24.581-.353.917-.303.515.077.877.528 1.073 1.01a2.5 2.5 0 1 0 3.259-3.259c-.482-.196-.933-.558-1.01-1.073-.05-.336.062-.676.303-.917l1.525-1.525A2.402 2.402 0 0 1 12 1.998c.617 0 1.234.236 1.704.706l1.568 1.568c.23.23.556.338.877.29.493-.074.84-.504 1.02-.968a2.5 2.5 0 1 1 3.237 3.237c-.464.18-.894.527-.967 1.02Z" />
              </svg>
              <svg v-else-if="item.icon === 'database'" class="w-4 h-4 text-teal-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <ellipse cx="12" cy="5" rx="9" ry="3" />
                <path d="M3 5v14a9 3 0 0 0 18 0V5" />
                <path d="M3 12a9 3 0 0 0 18 0" />
              </svg>
              <svg v-else class="w-4 h-4 text-slate-400" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="12" cy="12" r="10" />
                <path d="M12 16v-4" />
                <path d="M12 8h.01" />
              </svg>
            </div>

            <div class="min-w-0">
              <div class="font-extrabold text-[15px] leading-tight truncate">{{ item.title }}</div>
              <div class="text-xs mt-0.5 truncate" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                {{ item.subtitle }}
              </div>
            </div>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <span
              v-if="item.badge"
              class="px-2 py-0.5 rounded-full border text-[11px] font-bold"
              :class="item.badgeCls"
            >
              {{ item.badge }}
            </span>
            <svg
              class="w-4 h-4 opacity-40"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="m9 18 6-6-6-6" />
            </svg>
          </div>
        </button>
      </div>
    </template>

    <!-- ==================== УРОВЕНЬ 2: ПОДЭКРАН РАЗДЕЛА ==================== -->
    <template v-else>
      <!-- Шапка возврата -->
      <div class="flex items-center gap-2.5">
        <button
          type="button"
          @click="goBack"
          class="px-3 py-2 rounded-xl border text-xs font-extrabold flex items-center gap-1.5 transition"
          :class="theme === 'light'
            ? 'bg-white hover:bg-slate-100 border-slate-200 text-slate-800'
            : 'bg-[#1a1b1e] hover:bg-zinc-800 border-zinc-800 text-zinc-200'"
        >
          <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
            <path d="m15 18-6-6 6-6" />
          </svg>
          <span>Назад</span>
        </button>
        <h2 class="font-extrabold text-base truncate">{{ activeSectionMeta?.title }}</h2>
      </div>

      <!-- РАЗДЕЛ: Профиль и безопасность (2FA) — только в Web/PWA -->
      <SecuritySettings v-if="activeSection === 'security' && farmAdapter.isPWA" :theme="theme" />

      <!-- РАЗДЕЛ: Пользователи и квоты — только в Web/PWA для admin -->
      <UsersAdmin v-else-if="activeSection === 'users' && farmAdapter.isPWA && isAdmin" :theme="theme" />

      <!-- РАЗДЕЛ: Мониторинг и аварии (Уставки + Интервалы + Режим Дежурный) -->
      <div v-else-if="activeSection === 'monitoring'" class="space-y-4">
        <section
          class="p-4 rounded-2xl border space-y-4"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div class="flex items-center justify-between">
            <div>
              <h3 class="font-extrabold text-[15px]">Уставки аварий и нагрева</h3>
              <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                Пороги срабатывания индикаторов «Горячие» и «Сбои»
              </p>
            </div>
            <span v-if="thresholdsSavedMsg" class="text-xs font-bold text-emerald-500">Сохранено</span>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
            <div>
              <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
                Мин. хешрейт (TH/s)
              </label>
              <input
                v-model.number="thresholdsForm.min_hashrate_th"
                type="number"
                min="0"
                step="5"
                class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
              />
            </div>
            <div>
              <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
                Порог «Горячие» (°C)
              </label>
              <input
                v-model.number="thresholdsForm.hot_temp_c"
                type="number"
                min="30"
                max="110"
                class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
              />
            </div>
            <div>
              <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
                Критич. темп. (°C)
              </label>
              <input
                v-model.number="thresholdsForm.alarm_temp_c"
                type="number"
                min="35"
                max="115"
                class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>

          <button
            @click="onSaveThresholds"
            class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
          >
            Сохранить уставки
          </button>
        </section>

        <section
          class="p-4 rounded-2xl border space-y-4"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div class="flex items-center justify-between gap-2">
            <div>
              <h3 class="font-extrabold text-[15px]">Интервалы опроса и сканирования</h3>
              <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                Редкий скан снижает нагрузку на CPU, VPN и батарею
              </p>
            </div>
            <span v-if="pollingSavedMsg" class="text-xs font-bold text-emerald-500">Сохранено</span>
          </div>

          <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
            <div>
              <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
                Сканирование подсети (минут)
              </label>
              <input
                v-model.number="pollingForm.scan_interval_mins"
                type="number"
                min="0"
                max="1440"
                step="1"
                class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
              />
              <div class="flex flex-wrap gap-1.5 mt-2">
                <button
                  v-for="m in scanPresets"
                  :key="m"
                  type="button"
                  @click="pollingForm.scan_interval_mins = m"
                  class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
                  :class="pollingForm.scan_interval_mins === m
                    ? 'bg-emerald-600 text-white border-emerald-600'
                    : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
                >
                  {{ m === 0 ? 'Вручную' : `${m} мин` }}
                </button>
              </div>
            </div>

            <div>
              <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
                Опрос известных ASIC (секунд)
              </label>
              <input
                v-model.number="pollingForm.poll_interval_sec"
                type="number"
                min="5"
                max="3600"
                step="5"
                class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
              />
              <div class="flex flex-wrap gap-1.5 mt-2">
                <button
                  v-for="sec in pollPresets"
                  :key="sec"
                  type="button"
                  @click="pollingForm.poll_interval_sec = sec"
                  class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
                  :class="pollingForm.poll_interval_sec === sec
                    ? 'bg-emerald-600 text-white border-emerald-600'
                    : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
                >
                  {{ sec }} сек
                </button>
              </div>
            </div>
          </div>

          <label
            class="flex items-center justify-between gap-3 p-3 rounded-xl border cursor-pointer select-none"
            :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
          >
            <div>
              <div class="text-sm font-bold">Режим «Дежурный» (фоновый сервис Android)</div>
              <div class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                Держит тихое уведомление и не даёт системе усыпить мониторинг при выключенном экране
              </div>
            </div>
            <input
              v-model="pollingForm.duty_mode"
              type="checkbox"
              class="w-5 h-5 accent-emerald-600 rounded cursor-pointer shrink-0"
            />
          </label>

          <button
            type="button"
            @click="onSavePolling"
            class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
          >
            Сохранить интервалы
          </button>
        </section>
      </div>

      <!-- РАЗДЕЛ: Доступ к ASIC -->
      <section
        v-else-if="activeSection === 'credentials'"
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Используется, если в настройках площадки логин и пароль не заданы вручную
          </p>
          <div class="flex items-center gap-2 shrink-0">
            <span v-if="vendorCredsSavedMsg" class="text-xs font-bold text-emerald-500">Сохранено</span>
            <button
              type="button"
              @click="showVendorPasswords = !showVendorPasswords"
              class="px-2.5 py-1.5 rounded-xl border text-xs font-bold transition"
              :class="theme === 'light'
                ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700'
                : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300'"
            >
              {{ showVendorPasswords ? 'Скрыть' : 'Показать' }}
            </button>
          </div>
        </div>

        <div class="space-y-3">
          <div
            class="p-3 rounded-xl border space-y-2"
            :class="theme === 'light' ? 'bg-amber-50/50 border-amber-200/80' : 'bg-[#121316] border-zinc-800'"
          >
            <div class="flex items-center justify-between">
              <span class="text-xs font-extrabold text-amber-600">Bitmain (Antminer Stock)</span>
              <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. root / root</span>
            </div>
            <div class="grid grid-cols-2 gap-2.5">
              <input
                v-model="vendorCredsForm.bitmain.user"
                type="text"
                placeholder="Логин (root)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.bitmain.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (root)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>

          <div
            class="p-3 rounded-xl border space-y-2"
            :class="theme === 'light' ? 'bg-sky-50/50 border-sky-200/80' : 'bg-[#121316] border-zinc-800'"
          >
            <div class="flex items-center justify-between">
              <span class="text-xs font-extrabold text-sky-600">Whatsminer (MicroBT)</span>
              <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. super / super</span>
            </div>
            <div class="grid grid-cols-2 gap-2.5">
              <input
                v-model="vendorCredsForm.whatsminer.user"
                type="text"
                placeholder="Логин (super)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.whatsminer.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (super)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>

          <div
            class="p-3 rounded-xl border space-y-2"
            :class="theme === 'light' ? 'bg-emerald-50/50 border-emerald-200/80' : 'bg-[#121316] border-zinc-800'"
          >
            <div class="flex items-center justify-between">
              <span class="text-xs font-extrabold text-emerald-600">Vnish (прошивка Antminer)</span>
              <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. admin / admin</span>
            </div>
            <div class="grid grid-cols-2 gap-2.5">
              <input
                v-model="vendorCredsForm.vnish.user"
                type="text"
                placeholder="Логин (admin)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.vnish.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (admin)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>
        </div>

        <button
          type="button"
          @click="onSaveVendorCreds"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить пароли ASIC
        </button>
      </section>

      <!-- РАЗДЕЛ: Push-уведомления -->
      <section
        v-else-if="activeSection === 'push'"
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Задержка перед отправкой пуша при потере связи или сбое ASIC
          </p>
          <span v-if="pushSavedMsg" class="text-xs font-bold text-emerald-500 shrink-0">Сохранено</span>
        </div>

        <label
          class="flex items-center justify-between p-3 rounded-xl border cursor-pointer select-none"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
        >
          <span class="text-sm font-bold">Уведомления включены</span>
          <input
            v-model="pushForm.enabled"
            type="checkbox"
            class="w-5 h-5 accent-emerald-600 rounded cursor-pointer"
          />
        </label>

        <label
          class="flex items-center justify-between gap-3 p-3 rounded-xl border cursor-pointer select-none"
          :class="[
            theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800',
            { 'opacity-50 pointer-events-none': !pushForm.enabled }
          ]"
        >
          <div class="min-w-0">
            <div class="text-sm font-bold">Уведомлять о режиме БС</div>
            <div class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Пуш при включении или снятии режима белых списков на площадке
            </div>
          </div>
          <input
            v-model="pushForm.notifyWhitelist"
            type="checkbox"
            class="w-5 h-5 accent-violet-600 rounded cursor-pointer shrink-0"
          />
        </label>

        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3" :class="{ 'opacity-50 pointer-events-none': !pushForm.enabled }">
          <div>
            <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
              Задержка до пуша (минут)
            </label>
            <input
              v-model.number="pushForm.offlineDelayMins"
              type="number"
              min="0"
              max="1440"
              step="1"
              class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
            <div class="flex flex-wrap gap-1.5 mt-2">
              <button
                v-for="m in offlinePresets"
                :key="m"
                type="button"
                @click="pushForm.offlineDelayMins = m"
                class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
                :class="pushForm.offlineDelayMins === m
                  ? 'bg-emerald-600 text-white border-emerald-600'
                  : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
              >
                {{ m }} мин
              </button>
            </div>
          </div>

          <div>
            <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
              Повторный пуш не чаще (минут)
            </label>
            <input
              v-model.number="pushForm.cooldownMins"
              type="number"
              min="1"
              max="1440"
              step="1"
              class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
            <p class="text-[11px] mt-2" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              0 мин — уведомлять сразу при обрыве
            </p>
          </div>
        </div>

        <button
          type="button"
          @click="onSavePush"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить настройки пушей
        </button>

        <button
          type="button"
          @click="emit('test-push')"
          class="w-full py-2.5 rounded-xl border text-xs font-extrabold transition"
          :class="theme === 'light'
            ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
            : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
        >
          🔔 Тест цветных push-уведомлений (🔴 / 🟢)
        </button>
        <div v-if="testPushMsg" class="text-xs font-bold text-emerald-500 text-center">
          {{ testPushMsg }}
        </div>
      </section>

      <!-- РАЗДЕЛ: Плагины и модули (каркас для расширения) -->
      <section
        v-else-if="activeSection === 'plugins'"
        class="p-4 rounded-2xl border space-y-3"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div v-if="localPlugins.length === 0" class="py-8 text-center space-y-2">
          <div class="text-sm font-extrabold">Плагины пока не установлены</div>
          <p class="text-xs max-w-sm mx-auto" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Здесь будут отображаться внешние модули (Telegram-бот, MQTT/Home Assistant, экспорт в Grafana, автоперезагрузка и др.) с отдельными настройками и переключателем активности.
          </p>
        </div>

        <div v-else class="space-y-2.5">
          <div
            v-for="p in localPlugins"
            :key="p.id"
            class="p-3.5 rounded-xl border flex items-center justify-between gap-3"
            :class="theme === 'light' ? 'bg-slate-50/70 border-slate-200' : 'bg-[#121316] border-zinc-800'"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <span class="font-extrabold text-sm truncate">{{ p.name }}</span>
                <span class="text-[11px] font-mono opacity-60">v{{ p.version }}</span>
              </div>
              <div class="text-xs mt-0.5 truncate" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                {{ p.description }}
              </div>
            </div>

            <div class="flex items-center gap-2 shrink-0">
              <button
                type="button"
                @click="emit('configure-plugin', p.id)"
                class="px-2.5 py-1.5 rounded-lg border text-xs font-bold transition"
                :class="theme === 'light'
                  ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
                  : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
              >
                Настроить
              </button>
              <button
                type="button"
                @click="onTogglePlugin(p)"
                class="px-2.5 py-1.5 rounded-lg text-xs font-bold transition"
                :class="p.enabled
                  ? 'bg-emerald-600 hover:bg-emerald-500 text-white'
                  : (theme === 'light' ? 'bg-slate-200 text-slate-600' : 'bg-zinc-800 text-zinc-400')"
              >
                {{ p.enabled ? 'Вкл' : 'Выкл' }}
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- РАЗДЕЛ: Резервная копия настроек (Экспорт / Импорт JSON) -->
      <section
        v-else-if="activeSection === 'backup'"
        class="p-4 rounded-2xl border space-y-3"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Экспорт и импорт площадок, VPN, паролей вендоров, уставок и плагинов в JSON
          </p>
          <button
            type="button"
            @click="backupOpen = !backupOpen"
            class="px-2.5 py-1.5 rounded-xl border text-xs font-bold transition shrink-0"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300'"
          >
            {{ backupOpen ? 'Скрыть JSON' : 'Показать JSON' }}
          </button>
        </div>

        <input
          ref="fileInputRef"
          type="file"
          accept=".json,application/json"
          class="hidden"
          @change="handleFileSelected"
        />

        <div class="grid grid-cols-2 gap-2.5">
          <button
            type="button"
            :disabled="backupBusy"
            @click="handleExportJSON"
            class="py-2.5 px-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold transition"
          >
            Экспорт (копировать)
          </button>

          <button
            type="button"
            :disabled="backupBusy"
            @click="triggerFilePick"
            class="py-2.5 px-3 rounded-xl border text-xs font-extrabold transition"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            Импорт из файла
          </button>
        </div>

        <div v-if="backupStatusMsg" class="text-xs font-bold text-emerald-500">
          {{ backupStatusMsg }}
        </div>
        <div v-if="backupErrorMsg" class="text-xs font-bold text-red-500">
          {{ backupErrorMsg }}
        </div>

        <div v-if="backupOpen" class="space-y-2 pt-1">
          <textarea
            v-model="backupJsonText"
            rows="8"
            placeholder='Вставьте JSON-бэкап или нажмите «Экспорт (копировать)»...'
            class="w-full p-3 rounded-xl border text-xs font-mono"
            :class="theme === 'light'
              ? 'bg-slate-50 border-slate-300 text-slate-900'
              : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />

          <div class="flex items-center gap-2">
            <button
              type="button"
              :disabled="backupBusy || !backupJsonText.trim()"
              @click="handleImportJSON"
              class="flex-1 py-2.5 rounded-xl disabled:opacity-40 text-white text-xs font-extrabold transition"
              :class="confirmImport
                ? 'bg-amber-600 hover:bg-amber-500'
                : 'bg-sky-600 hover:bg-sky-500'"
            >
              {{ confirmImport ? 'Подтвердить перезапись' : 'Применить бэкап' }}
            </button>

            <button
              v-if="backupJsonText.trim()"
              type="button"
              @click="handleDownloadFile"
              class="px-3.5 py-2.5 rounded-xl border text-xs font-extrabold transition"
              :class="theme === 'light'
                ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
                : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
            >
              Скачать .json
            </button>
          </div>
        </div>
      </section>

      <!-- РАЗДЕЛ: О приложении и обновления -->
      <div v-else-if="activeSection === 'about'" class="space-y-4">
        <section
          class="p-4 rounded-2xl border space-y-3"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div class="flex items-center justify-between gap-2">
            <div>
              <h3 class="font-extrabold text-[15px]">ASIC Monitor</h3>
              <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
                Текущая версия: v{{ updateInfo?.current_version || '3.0.0' }}
              </p>
            </div>

            <button
              type="button"
              :disabled="checkingUpdate"
              @click="emit('check-updates')"
              class="px-3.5 py-2 rounded-xl border text-xs font-bold transition"
              :class="theme === 'light'
                ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
                : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
            >
              {{ checkingUpdate ? 'Проверка...' : 'Проверить' }}
            </button>
          </div>

          <div v-if="updateStatusMsg" class="text-xs font-bold text-emerald-500">
            {{ updateStatusMsg }}
          </div>
          <div v-if="updateErrorMsg" class="text-xs font-bold text-red-500">
            {{ updateErrorMsg }}
          </div>

          <button
            v-if="updateInfo?.has_update"
            type="button"
            :disabled="installingUpdate"
            @click="emit('install-update')"
            class="w-full py-3 rounded-xl bg-sky-600 hover:bg-sky-500 text-white text-sm font-extrabold"
          >
            {{ installingUpdate ? 'Скачивание и установка...' : `Скачать и установить v${updateInfo.latest_version}` }}
          </button>
        </section>

        <section
          class="p-4 rounded-2xl border space-y-3.5"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div>
            <h3 class="font-extrabold text-[15px]">Стек и используемые модули</h3>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Языки, библиотеки и инструменты сборки проекта
            </p>
          </div>

          <div class="space-y-3">
            <div v-for="block in techStack" :key="block.group" class="space-y-1.5">
              <div class="text-[11px] font-bold uppercase tracking-wider opacity-60">
                {{ block.group }}
              </div>
              <div class="flex flex-wrap gap-1.5">
                <span
                  v-for="tech in block.items"
                  :key="tech"
                  class="px-2.5 py-1 rounded-lg border text-xs font-mono font-bold"
                  :class="theme === 'light'
                    ? 'bg-slate-50 border-slate-200 text-slate-800'
                    : 'bg-[#121316] border-zinc-800 text-zinc-200'"
                >
                  {{ tech }}
                </span>
              </div>
            </div>
          </div>
        </section>
      </div>
    </template>
  </main>
</template>