<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted } from 'vue'
import { Events, Call } from '@wailsio/runtime'
import { FarmService } from '../bindings/asic-monitor/internal/service'
import SiteAccordion, { SiteGroupView, MinerView, ScanProgress } from './components/SiteAccordion.vue'
import SiteModal, { SiteConfig } from './components/SiteModal.vue'
import VPNModal, { VPNProfileConfig } from './components/VPNModal.vue'

interface MonitorThresholds {
  min_hashrate_th: number
  hot_temp_c: number
  alarm_temp_c: number
}

interface PushSettings {
  enabled: boolean
  offlineDelayMins: number
  cooldownMins: number
}

interface PollingSettings {
  poll_interval_sec: number
  scan_interval_mins: number
  duty_mode: boolean
}

interface CredPair {
  user: string
  pass: string
}

interface VendorCredentials {
  bitmain: CredPair
  whatsminer: CredPair
  vnish: CredPair
}

interface DashboardState {
  total_count: number
  active_count: number
  alarm_count: number
  offline_count: number
  hot_count: number
  paused_count: number
  active_vpns: number
  total_hash_th: number
  total_power_kw: number
  efficiency_j_th: number
  updated_at: string
  thresholds: MonitorThresholds
  logs: string[]
  sites: SiteGroupView[]
}

interface UpdateCheckResult {
  current_version: string
  latest_version: string
  has_update: boolean
  asset_name?: string
  asset_size_mb?: number
  download_url?: string
  release_url?: string
  notes?: string
}

const theme = ref<'dark' | 'light'>((localStorage.getItem('asic_theme') as 'dark' | 'light') || 'light')
const activeTab = ref<'farm' | 'sites' | 'logs' | 'settings'>('farm')
const filter = ref<'all' | 'alarm' | 'offline' | 'hot' | 'paused'>('all')
const density = ref<'normal' | 'compact'>('compact')
const searchQuery = ref('')
const selectedIPs = ref<string[]>([])
const reconnectingVPN = ref(false)

// Состояние автообновления
const updateInfo = ref<UpdateCheckResult | null>(null)
const updateBannerDismissed = ref(false)
const checkingUpdate = ref(false)
const installingUpdate = ref(false)
const updateStatusMsg = ref('')
const updateErrorMsg = ref('')
const testPushMsg = ref('')

const toggleTheme = () => {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
  localStorage.setItem('asic_theme', theme.value)
}

const state = ref<DashboardState>({
  total_count: 0,
  active_count: 0,
  alarm_count: 0,
  offline_count: 0,
  hot_count: 0,
  paused_count: 0,
  active_vpns: 0,
  total_hash_th: 0,
  total_power_kw: 0,
  efficiency_j_th: 0,
  updated_at: '--:--:--',
  thresholds: { min_hashrate_th: 150, hot_temp_c: 60, alarm_temp_c: 62 },
  logs: [],
  sites: []
})

const thresholdsForm = ref<MonitorThresholds>({
  min_hashrate_th: 150,
  hot_temp_c: 60,
  alarm_temp_c: 62
})
const thresholdsSavedMsg = ref(false)

const pushForm = ref<PushSettings>({
  enabled: true,
  offlineDelayMins: 5,
  cooldownMins: 15
})
const pushSavedMsg = ref(false)
const offlinePresets = [1, 3, 5, 10, 15]

const pollingForm = ref<PollingSettings>({
  poll_interval_sec: 30,
  scan_interval_mins: 5,
  duty_mode: false
})
const pollingSavedMsg = ref(false)
const scanPresets = [0, 2, 5, 15, 30]
const pollPresets = [10, 30, 60, 120]

const vendorCredsForm = ref<VendorCredentials>({
  bitmain: { user: 'root', pass: 'root' },
  whatsminer: { user: 'super', pass: 'super' },
  vnish: { user: 'admin', pass: 'admin' }
})
const vendorCredsSavedMsg = ref(false)
const showVendorPasswords = ref(false)

const siteConfigs = ref<SiteConfig[]>([])
const vpnProfiles = ref<VPNProfileConfig[]>([])

const siteModalOpen = ref(false)
const editingSite = ref<SiteConfig | null>(null)

const vpnModalOpen = ref(false)
const editingVPN = ref<VPNProfileConfig | null>(null)

const batchProgress = ref<{ action: string; current: number; total: number; worker: string } | null>(null)
const scanProgress = ref<ScanProgress | null>(null)

let unsubState: (() => void) | null = null
let unsubBatch: (() => void) | null = null
let unsubScan: (() => void) | null = null
let unsubUpdate: (() => void) | null = null
let unsubPush: (() => void) | null = null
let lastDutySummary = ''

const syncAndroidDutyService = (enabled: boolean) => {
  const wailsBridge = (window as any).wails
  if (!wailsBridge) return

  if (!enabled) {
    lastDutySummary = ''
    if (typeof wailsBridge.stopForegroundService === 'function') {
      wailsBridge.stopForegroundService()
    }
    return
  }

  if (typeof wailsBridge.startForegroundService !== 'function') return

  const ph = ((state.value.total_hash_th || 0) / 1000).toFixed(2)
  const title = `Дежурный: ${state.value.total_count} ASIC • ${ph} PH/s`
  const text = `Сбои: ${state.value.alarm_count} | Оффлайн: ${state.value.offline_count} • ${state.value.updated_at}`
  const summaryKey = `${title}|${text}`
  if (summaryKey === lastDutySummary) return
  lastDutySummary = summaryKey

  wailsBridge.startForegroundService(JSON.stringify({ title, text }))
}

const applyState = (raw: any) => {
  if (!raw || typeof raw !== 'object') return
  state.value = {
    ...state.value,
    ...raw,
    logs: Array.isArray(raw.logs) ? raw.logs : [],
    sites: Array.isArray(raw.sites) ? raw.sites : []
  }
  if (pollingForm.value.duty_mode) {
    syncAndroidDutyService(true)
  }
}

const sendNativePush = (payload: any) => {
  const data = Array.isArray(payload) ? payload[0] : payload
  if (!data) return
  const jsonStr = typeof data === 'string' ? data : JSON.stringify(data)
  if ((window as any).wails?.postNotification) {
    ;(window as any).wails.postNotification(jsonStr)
  } else {
    console.warn('window.wails.postNotification недоступен')
  }
}

const checkUpdates = async (silent = true) => {
  if (checkingUpdate.value) return
  checkingUpdate.value = true
  if (!silent) {
    updateErrorMsg.value = ''
    updateStatusMsg.value = ''
  }
  try {
    const res = await Call.ByName('asic-monitor/internal/service.FarmService.CheckForUpdate') as UpdateCheckResult
    if (res) {
      updateInfo.value = res
      if (res.has_update) {
        updateBannerDismissed.value = false
      } else if (!silent) {
        updateStatusMsg.value = `Установлена актуальная версия (v${res.current_version})`
      }
    }
  } catch (err: any) {
    if (!silent) {
      updateErrorMsg.value = err?.message || String(err) || 'Не удалось проверить обновления'
    }
  } finally {
    checkingUpdate.value = false
  }
}

const installUpdateNow = async () => {
  if (installingUpdate.value) return
  installingUpdate.value = true
  updateErrorMsg.value = ''
  updateStatusMsg.value = 'Скачивание обновления...'
  try {
    const msg = await Call.ByName('asic-monitor/internal/service.FarmService.DownloadAndInstallUpdate') as string
    updateStatusMsg.value = msg || 'Запуск установки...'
  } catch (err: any) {
    updateErrorMsg.value = err?.message || String(err) || 'Ошибка установки обновления'
    updateStatusMsg.value = ''
  } finally {
    installingUpdate.value = false
  }
}

const handleTestPush = async () => {
  try {
    sendNativePush({
      title: '🔴 ПРОБЛЕМА: TEST-ASIC.01 (Тест)',
      body: 'ОФФЛАЙН (нет связи с 192.168.1.254) • IP: 192.168.1.254',
      color: '#DC2626'
    })
    setTimeout(() => {
      sendNativePush({
        title: '🟢 ВОССТАНОВЛЕН: TEST-ASIC.01 (Тест)',
        body: 'В сети • 110 TH/s • 54.5°C • IP: 192.168.1.254',
        color: '#16A34A'
      })
    }, 3000)

    const res = await Call.ByName('asic-monitor/internal/service.FarmService.TestPushNotifications') as string
    testPushMsg.value = res || 'Тест отправлен'
    setTimeout(() => (testPushMsg.value = ''), 5000)
  } catch (err: any) {
    testPushMsg.value = err?.message || String(err)
  }
}

const loadInitial = async () => {
  try {
    const initial = await FarmService.GetDashboardState()
    applyState(initial)
    if (initial?.thresholds) {
      thresholdsForm.value = { ...initial.thresholds }
    }
    try {
      const ps = await Call.ByName('asic-monitor/internal/service.FarmService.GetPushSettings') as PushSettings
      if (ps) {
        pushForm.value = {
          enabled: ps.enabled ?? true,
          offlineDelayMins: ps.offlineDelayMins ?? 5,
          cooldownMins: ps.cooldownMins || 15
        }
      }
    } catch (e) {
      console.warn('Не удалось загрузить настройки пушей:', e)
    }
    try {
      const pollCfg = await Call.ByName('asic-monitor/internal/service.FarmService.GetPollingSettings') as PollingSettings
      if (pollCfg) {
        pollingForm.value = {
          poll_interval_sec: pollCfg.poll_interval_sec || 30,
          scan_interval_mins: pollCfg.scan_interval_mins ?? 5,
          duty_mode: Boolean(pollCfg.duty_mode)
        }
        syncAndroidDutyService(pollingForm.value.duty_mode)
      }
    } catch (e) {
      console.warn('Не удалось загрузить интервалы опроса:', e)
    }
    try {
      const vc = await Call.ByName('asic-monitor/internal/service.FarmService.GetVendorCredentials') as VendorCredentials
      if (vc) {
        vendorCredsForm.value = {
          bitmain: { user: vc.bitmain?.user ?? 'root', pass: vc.bitmain?.pass ?? 'root' },
          whatsminer: { user: vc.whatsminer?.user ?? 'super', pass: vc.whatsminer?.pass ?? 'super' },
          vnish: { user: vc.vnish?.user ?? 'admin', pass: vc.vnish?.pass ?? 'admin' }
        }
      }
    } catch (e) {
      console.warn('Не удалось загрузить пароли ASIC:', e)
    }
    const sites = await FarmService.GetSites()
    siteConfigs.value = Array.isArray(sites) ? (sites as any) : []
    const vpns = await FarmService.GetVPNProfiles()
    vpnProfiles.value = Array.isArray(vpns) ? vpns : []
  } catch (err) {
    console.error('Ошибка загрузки:', err)
  }
}

onMounted(async () => {
  await loadInitial()
  unsubState = Events.On('farm:state', (ev: any) => {
    applyState(ev?.data !== undefined ? ev.data : ev)
  })
  unsubBatch = Events.On('farm:batch_progress', (ev: any) => {
    const p = ev?.data !== undefined ? ev.data : ev
    if (!p) return
    batchProgress.value = p.current >= p.total ? null : p
  })
  unsubScan = Events.On('farm:scan_progress', (ev: any) => {
    const sp = ev?.data !== undefined ? ev.data : ev
    if (!sp) return
    scanProgress.value = sp.active ? sp : null
  })
  unsubUpdate = Events.On('app:update_progress', (ev: any) => {
    const up = ev?.data !== undefined ? ev.data : ev
    if (!up) return
    if (up.status === 'downloading') {
      updateStatusMsg.value = `Скачивание v${up.version}...`
    } else if (up.status === 'installing') {
      updateStatusMsg.value = `Установка v${up.version}...`
      if (up.path && (window as any).wails?.installApk) {
        ;(window as any).wails.installApk(up.path)
      }
    }
  })
  unsubPush = Events.On('app:push_notification', (ev: any) => {
    const raw = ev?.data !== undefined ? ev.data : ev
    sendNativePush(raw)
  })

  setTimeout(() => {
    checkUpdates(true)
  }, 3000)
})

onUnmounted(() => {
  if (unsubState) unsubState()
  if (unsubBatch) unsubBatch()
  if (unsubScan) unsubScan()
  if (unsubUpdate) unsubUpdate()
  if (unsubPush) unsubPush()
})

const totalPH = computed(() => ((state.value.total_hash_th || 0) / 1000).toFixed(2))

const handleReconnectVPN = async () => {
  if (reconnectingVPN.value) return
  reconnectingVPN.value = true
  try {
    await Call.ByName('asic-monitor/internal/service.FarmService.ReconnectVPN')
  } catch (err) {
    console.error('Ошибка ReconnectVPN:', err)
  } finally {
    setTimeout(() => {
      reconnectingVPN.value = false
    }, 1200)
  }
}

const handleRemoveWorker = async (siteId: string, worker: string) => {
  if (!confirm(`Удалить оффлайн-воркер «${worker}» из реестра мониторинга?`)) return
  await Call.ByName('asic-monitor/internal/service.FarmService.RemoveWorker', siteId, worker)
}

const toggleSelectIP = (ip: string) => {
  const idx = selectedIPs.value.indexOf(ip)
  if (idx !== -1) selectedIPs.value.splice(idx, 1)
  else selectedIPs.value.push(ip)
}

const selectSiteAll = (ips: string[]) => {
  const allIncluded = ips.length > 0 && ips.every(ip => selectedIPs.value.includes(ip))
  if (allIncluded) {
    selectedIPs.value = selectedIPs.value.filter(ip => !ips.includes(ip))
  } else {
    const set = new Set([...selectedIPs.value, ...ips])
    selectedIPs.value = Array.from(set)
  }
}

const handleToggleMiner = async (m: MinerView) => {
  const act = m.is_mining ? 'pause' : 'resume'
  if (!confirm(`${m.is_mining ? 'Остановить майнинг' : 'Запустить'} ${m.worker} (${m.ip})?`)) return
  await FarmService.ControlMiner(m.ip, act)
}

const handleRestartMiner = async (m: MinerView) => {
  if (!confirm(`Перезагрузить майнер ${m.worker} (${m.ip})?`)) return
  await FarmService.ControlMiner(m.ip, 'restart')
}

const handleRescanSite = async (siteId: string) => {
  await FarmService.RescanSite(siteId)
}

const handleSiteBatchAction = async (siteId: string, siteName: string, action: 'resume' | 'pause') => {
  const label = action === 'resume'
    ? `Запустить все устройства на площадке «${siteName}»`
    : `Остановить все устройства на площадке «${siteName}»`
  if (!confirm(`${label}?`)) return
  await FarmService.SmoothBatchAction(siteId, action, 3)
}

const saveThresholds = async () => {
  await FarmService.SaveThresholds(thresholdsForm.value)
  thresholdsSavedMsg.value = true
  setTimeout(() => (thresholdsSavedMsg.value = false), 2500)
}

const savePushSettings = async () => {
  const payload: PushSettings = {
    enabled: pushForm.value.enabled,
    offlineDelayMins: Math.max(0, Number(pushForm.value.offlineDelayMins) || 0),
    cooldownMins: Math.max(1, Number(pushForm.value.cooldownMins) || 15)
  }
  pushForm.value = { ...payload }
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePushSettings', payload)
  pushSavedMsg.value = true
  setTimeout(() => (pushSavedMsg.value = false), 2500)
}

const savePollingSettings = async () => {
  const payload: PollingSettings = {
    poll_interval_sec: Math.min(3600, Math.max(5, Number(pollingForm.value.poll_interval_sec) || 30)),
    scan_interval_mins: Math.min(1440, Math.max(0, Number(pollingForm.value.scan_interval_mins) ?? 5)),
    duty_mode: Boolean(pollingForm.value.duty_mode)
  }
  pollingForm.value = { ...payload }
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePollingSettings', payload)
  lastDutySummary = ''
  syncAndroidDutyService(payload.duty_mode)
  pollingSavedMsg.value = true
  setTimeout(() => (pollingSavedMsg.value = false), 2500)
}

const saveVendorCredentials = async () => {
  const payload: VendorCredentials = {
    bitmain: {
      user: vendorCredsForm.value.bitmain.user.trim(),
      pass: vendorCredsForm.value.bitmain.pass
    },
    whatsminer: {
      user: vendorCredsForm.value.whatsminer.user.trim(),
      pass: vendorCredsForm.value.whatsminer.pass
    },
    vnish: {
      user: vendorCredsForm.value.vnish.user.trim(),
      pass: vendorCredsForm.value.vnish.pass
    }
  }
  vendorCredsForm.value = JSON.parse(JSON.stringify(payload))
  await Call.ByName('asic-monitor/internal/service.FarmService.SaveVendorCredentials', payload)
  vendorCredsSavedMsg.value = true
  setTimeout(() => (vendorCredsSavedMsg.value = false), 2500)
}

const openAddVPN = () => {
  editingVPN.value = null
  vpnModalOpen.value = true
}

const openEditVPN = (vp: VPNProfileConfig) => {
  editingVPN.value = vp
  vpnModalOpen.value = true
}

const handleSaveVPN = async (saved: VPNProfileConfig) => {
  const list = [...vpnProfiles.value]
  const idx = list.findIndex(v => v.id === saved.id)
  if (idx !== -1) list[idx] = saved
  else list.push(saved)

  await FarmService.SaveVPNProfiles(list)
  vpnProfiles.value = list
  vpnModalOpen.value = false
  applyState(await FarmService.GetDashboardState())
}

const deleteVPN = async (id: string) => {
  if (!confirm('Удалить этот VPN-туннель?')) return
  const list = vpnProfiles.value.filter(v => v.id !== id)
  await FarmService.SaveVPNProfiles(list)
  vpnProfiles.value = list
  applyState(await FarmService.GetDashboardState())
}

const openAddSite = () => {
  editingSite.value = null
  siteModalOpen.value = true
}

const openEditSite = (sc: SiteConfig) => {
  editingSite.value = sc
  siteModalOpen.value = true
}

const handleSaveSite = async (saved: SiteConfig) => {
  const list = [...siteConfigs.value]
  const idx = list.findIndex(s => s.id === saved.id)
  if (idx !== -1) list[idx] = saved
  else list.push(saved)

  await FarmService.SaveSites(list as any)
  siteConfigs.value = list
  siteModalOpen.value = false
  applyState(await FarmService.GetDashboardState())
}

const deleteSite = async (id: string) => {
  if (!confirm('Удалить площадку из мониторинга?')) return
  const list = siteConfigs.value.filter(s => s.id !== id)
  await FarmService.SaveSites(list as any)
  siteConfigs.value = list
  applyState(await FarmService.GetDashboardState())
}

const vpnBadgeText = (sc: SiteConfig) => {
  if (sc.vpn_mode === 'direct') return 'Локальная сеть'
  if (sc.vpn_mode === 'profile') {
    const found = vpnProfiles.value.find(v => v.id === sc.vpn_profile_id)
    return found ? `VPN: ${found.name}` : 'VPN не выбран'
  }
  return 'Авто VPN (по AllowedIPs)'
}
</script>

<template>
  <div
    class="min-h-screen flex flex-col pb-24 select-none transition-colors text-[14px]"
    :class="theme === 'light' ? 'bg-[#f4f6f9] text-slate-900' : 'bg-[#121316] text-zinc-100'"
  >
    <!-- Верхняя шапка со статусом VPN и кнопкой реконнекта -->
    <header
      class="sticky top-0 z-30 px-4 pt-3 pb-2.5 flex items-center justify-between gap-2 transition-colors"
      :class="theme === 'light' ? 'bg-[#f4f6f9]/95 backdrop-blur-xs' : 'bg-[#121316]/95 backdrop-blur-xs'"
    >
      <div class="flex items-center gap-2.5 min-w-0">
        <span class="w-7 h-7 rounded-full bg-amber-400 text-white font-black text-sm flex items-center justify-center shadow-2xs shrink-0">
          ₿
        </span>
        <span class="font-extrabold text-[18px] tracking-tight truncate">
          ASIC Monitor <span class="font-semibold opacity-60">• v{{ updateInfo?.current_version || '3.0.0' }}</span>
        </span>
      </div>

      <div class="flex items-center gap-2 shrink-0">
        <!-- Статус VPN + кнопка реконнекта -->
        <div
          class="inline-flex items-center rounded-full border overflow-hidden"
          :class="state.active_vpns > 0
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-300' : 'bg-emerald-500/15 border-emerald-500/30')
            : (theme === 'light' ? 'bg-slate-200/70 border-slate-300' : 'bg-zinc-800 border-zinc-700')"
        >
          <button
            type="button"
            @click="activeTab = 'sites'"
            class="inline-flex items-center gap-1.5 pl-3 pr-2 py-1.5 text-xs font-extrabold transition"
            :class="state.active_vpns > 0
              ? (theme === 'light' ? 'text-emerald-800' : 'text-emerald-300')
              : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
            title="Управление VPN-туннелями"
          >
            <svg class="w-3 h-3" viewBox="0 0 24 24" fill="currentColor">
              <path d="M12 2a5 5 0 0 0-5 5v3H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8a2 2 0 0 0-2-2h-1V7a5 5 0 0 0-5-5zm3 8H9V7a3 3 0 1 1 6 0v3z"/>
            </svg>
            <span>{{ state.active_vpns > 0 ? `VPN: OK (${state.active_vpns})` : 'VPN: OFF' }}</span>
          </button>

          <button
            v-if="vpnProfiles.length > 0"
            type="button"
            :disabled="reconnectingVPN"
            @click="handleReconnectVPN"
            class="px-2.5 py-1.5 border-l flex items-center justify-center transition"
            :class="state.active_vpns > 0
              ? (theme === 'light' ? 'border-emerald-300 text-emerald-800 hover:bg-emerald-100' : 'border-emerald-500/30 text-emerald-300 hover:bg-emerald-500/25')
              : (theme === 'light' ? 'border-slate-300 text-slate-600 hover:bg-slate-200' : 'border-zinc-700 text-zinc-300 hover:bg-zinc-700')"
            title="Переподключить WG (перепривязать UDP-сокет к текущей сети)"
          >
            <svg class="w-3.5 h-3.5" :class="{ 'animate-spin': reconnectingVPN }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>
        </div>

        <!-- Переключатель темы -->
        <button
          @click="toggleTheme"
          class="w-9 h-9 rounded-full border flex items-center justify-center transition"
          :class="theme === 'light'
            ? 'bg-white border-slate-200 text-slate-700'
            : 'bg-[#1e2025] border-zinc-800 text-zinc-200'"
          title="Сменить тему"
        >
          <svg v-if="theme === 'dark'" class="w-4 h-4 text-amber-300" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
          </svg>
          <svg v-else class="w-4 h-4 text-slate-700" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
          </svg>
        </button>
      </div>
    </header>

    <!-- Интерактивное уведомление о новой версии (установка в 1 тап) -->
    <div
      v-if="updateInfo?.has_update && !updateBannerDismissed"
      class="w-full max-w-3xl mx-auto px-3.5 pb-2.5"
    >
      <div
        @click="installUpdateNow"
        role="button"
        tabindex="0"
        class="rounded-2xl border-2 px-4 py-3 flex items-center justify-between gap-3 cursor-pointer transition shadow-sm"
        :class="theme === 'light'
          ? 'bg-sky-50 hover:bg-sky-100/90 border-sky-400 text-sky-950'
          : 'bg-sky-950/60 hover:bg-sky-900/60 border-sky-500/60 text-sky-100'"
      >
        <div class="flex items-center gap-3 min-w-0">
          <div class="w-9 h-9 rounded-xl bg-sky-500 text-white flex items-center justify-center shrink-0 shadow-2xs">
            <svg v-if="installingUpdate" class="w-5 h-5 animate-spin" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4">
              <path d="M21 12a9 9 0 1 1-6.219-8.56" />
            </svg>
            <svg v-else class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" />
              <polyline points="7 10 12 15 17 10" />
              <line x1="12" y1="15" x2="12" y2="3" />
            </svg>
          </div>

          <div class="min-w-0">
            <div class="font-extrabold text-[14px] leading-tight truncate">
              {{ installingUpdate ? (updateStatusMsg || 'Загрузка обновления...') : `Доступна новая версия v${updateInfo.latest_version}` }}
            </div>
            <div class="text-xs opacity-80 mt-0.5 truncate">
              <template v-if="updateErrorMsg">
                <span class="text-red-500 font-bold">{{ updateErrorMsg }}</span>
              </template>
              <template v-else>
                Нажмите, чтобы скачать и установить{{ updateInfo.asset_size_mb ? ` (${updateInfo.asset_size_mb.toFixed(1)} МБ)` : '' }}
              </template>
            </div>
          </div>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <span class="px-3 py-1.5 rounded-xl bg-sky-600 text-white text-xs font-extrabold">
            {{ installingUpdate ? '...' : 'Обновить' }}
          </span>
          <button
            type="button"
            @click.stop="updateBannerDismissed = true"
            class="w-7 h-7 rounded-lg flex items-center justify-center opacity-60 hover:opacity-100 text-xs font-bold"
            title="Скрыть"
          >
            ✕
          </button>
        </div>
      </div>
    </div>

    <!-- ВКЛАДКА 1: ФЕРМА -->
    <main v-if="activeTab === 'farm'" class="flex-1 w-full max-w-3xl mx-auto px-3.5 space-y-3.5">
      <!-- Сводная карточка -->
      <section
        class="rounded-2xl border-2 px-4 py-3.5 shadow-xs transition-colors"
        :class="theme === 'light'
          ? 'bg-white border-emerald-200/90'
          : 'bg-[#1a1b1e] border-emerald-500/30'"
      >
        <div class="font-extrabold text-[16px]" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
          Все площадки: {{ state.total_count }} ASIC • {{ totalPH }} PH/s
        </div>
        <div class="mt-1 text-[13px] font-medium" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
          Сбои: {{ state.alarm_count }} | Оффлайн: {{ state.offline_count }} | Горячие: {{ state.hot_count }} | Пауза: {{ state.paused_count }}
        </div>
        <div v-if="batchProgress" class="mt-1.5 text-xs font-mono font-bold text-amber-600">
          Выполнение {{ batchProgress.action }}: {{ batchProgress.current }}/{{ batchProgress.total }} ({{ batchProgress.worker }})
        </div>
      </section>

      <!-- Фильтры-пилюли -->
      <section class="flex items-center gap-2 overflow-x-auto pb-0.5 no-scrollbar">
        <button
          @click="filter = 'all'"
          class="px-4 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
          :class="filter === 'all'
            ? (theme === 'light' ? 'bg-emerald-50 text-emerald-800 border-emerald-500' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500')
            : (theme === 'light' ? 'bg-white text-slate-700 border-slate-200' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
        >
          Все ({{ state.total_count }})
        </button>

        <button
          @click="filter = 'offline'"
          class="px-4 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
          :class="filter === 'offline'
            ? (theme === 'light' ? 'bg-red-100 text-red-900 border-red-500' : 'bg-red-500/25 text-red-200 border-red-500')
            : (theme === 'light' ? 'bg-white text-slate-700 border-slate-200' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
        >
          Оффлайн ({{ state.offline_count }})
        </button>

        <button
          @click="filter = 'alarm'"
          class="px-4 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
          :class="filter === 'alarm'
            ? (theme === 'light' ? 'bg-red-50 text-red-700 border-red-400' : 'bg-red-500/20 text-red-300 border-red-500')
            : (theme === 'light' ? 'bg-white text-slate-700 border-slate-200' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
        >
          Сбои ({{ state.alarm_count }})
        </button>

        <button
          @click="filter = 'hot'"
          class="px-4 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
          :class="filter === 'hot'
            ? (theme === 'light' ? 'bg-amber-100 text-amber-900 border-amber-400' : 'bg-amber-500/25 text-amber-200 border-amber-500')
            : (theme === 'light' ? 'bg-amber-50/80 text-amber-900 border-amber-200' : 'bg-[#1a1b1e] text-amber-300 border-zinc-800')"
        >
          Горячие ≥{{ state.thresholds?.hot_temp_c || 60 }}° ({{ state.hot_count }})
        </button>

        <button
          @click="filter = 'paused'"
          class="px-4 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
          :class="filter === 'paused'
            ? (theme === 'light' ? 'bg-slate-200 text-slate-900 border-slate-400' : 'bg-zinc-700 text-white border-zinc-500')
            : (theme === 'light' ? 'bg-white text-slate-700 border-slate-200' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
        >
          Пауза ({{ state.paused_count }})
        </button>
      </section>

      <!-- Пустое состояние -->
      <div
        v-if="!state.sites || state.sites.length === 0"
        class="rounded-2xl border border-dashed p-8 text-center space-y-3"
        :class="theme === 'light' ? 'border-slate-300 bg-white' : 'border-zinc-800 bg-[#1a1b1e]'"
      >
        <div class="text-base font-bold">Площадки ещё не добавлены</div>
        <p class="text-[13px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
          Добавьте подсеть ASIC или настройте WireGuard VPN во вкладке «Площадки»
        </p>
        <div class="flex justify-center gap-2.5">
          <button
            @click="openAddVPN"
            class="px-4 py-2.5 rounded-xl border text-[13px] font-bold"
            :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-100'"
          >
            + VPN
          </button>
          <button @click="openAddSite" class="px-4 py-2.5 rounded-xl bg-emerald-600 text-white text-[13px] font-bold">
            + Площадка
          </button>
        </div>
      </div>

      <!-- Карточки площадок -->
      <div class="space-y-3">
        <SiteAccordion
          v-for="(site, idx) in (state.sites || [])"
          :key="site.id"
          :site="site"
          :filter="filter"
          :search-query="searchQuery"
          :density="density"
          :theme="theme"
          :selected-i-ps="selectedIPs"
          :default-expanded="idx === 0"
          :scan-progress="scanProgress"
          :hot-temp="state.thresholds?.hot_temp_c"
          @toggle-miner="handleToggleMiner"
          @restart-miner="handleRestartMiner"
          @rescan-site="handleRescanSite"
          @site-batch-action="handleSiteBatchAction"
          @remove-worker="handleRemoveWorker"
          @toggle-select="toggleSelectIP"
          @select-site-all="selectSiteAll"
        />
      </div>
    </main>

    <!-- ВКЛАДКА 2: ПЛОЩАДКИ И VPN -->
    <main v-else-if="activeTab === 'sites'" class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-6">
      <section class="space-y-3">
        <div class="flex items-center justify-between">
          <div>
            <h2 class="font-extrabold text-base">WireGuard VPN-туннели ({{ vpnProfiles.length }})</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Маршрутизация по AllowedIPs
            </p>
          </div>
          <button
            @click="openAddVPN"
            class="px-3.5 py-2 rounded-xl border text-[13px] font-bold transition"
            :class="theme === 'light' ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-100'"
          >
            + Добавить VPN
          </button>
        </div>

        <div class="space-y-2">
          <div
            v-for="vp in vpnProfiles"
            :key="vp.id"
            class="p-3.5 rounded-2xl border flex items-center justify-between gap-3"
            :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
          >
            <div>
              <div class="font-bold text-[15px]">{{ vp.name }}</div>
              <div class="text-xs text-emerald-600 font-semibold">Активен</div>
            </div>

            <div class="flex items-center gap-2">
              <button
                @click="openEditVPN(vp)"
                class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
                :class="theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
              >
                Изменить
              </button>
              <button @click="deleteVPN(vp.id)" class="px-3 py-1.5 rounded-xl bg-red-500/15 hover:bg-red-500/25 text-xs font-bold text-red-500">
                ✕
              </button>
            </div>
          </div>
        </div>
      </section>

      <section class="space-y-3">
        <div class="flex items-center justify-between">
          <h2 class="font-extrabold text-base">Площадки и подсети ({{ siteConfigs.length }})</h2>
          <button
            @click="openAddSite"
            class="px-3.5 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-[13px] font-bold"
          >
            + Добавить площадку
          </button>
        </div>

        <div class="space-y-2.5">
          <div
            v-for="sc in siteConfigs"
            :key="sc.id"
            class="p-4 rounded-2xl border flex items-center justify-between gap-3"
            :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
          >
            <div>
              <div class="font-bold text-[15px]">{{ sc.name }}</div>
              <div class="text-xs font-mono mt-0.5" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
                {{ sc.cidr }} • {{ vpnBadgeText(sc) }}
              </div>
            </div>

            <div class="flex items-center gap-2">
              <button
                @click="handleRescanSite(sc.id); activeTab = 'farm'"
                class="px-3 py-1.5 rounded-xl bg-emerald-500/15 hover:bg-emerald-500/25 border border-emerald-500/30 text-xs font-bold text-emerald-600"
              >
                Скан
              </button>
              <button
                @click="openEditSite(sc)"
                class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
                :class="theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
              >
                Настроить
              </button>
              <button @click="deleteSite(sc.id)" class="px-3 py-1.5 rounded-xl bg-red-500/15 hover:bg-red-500/25 text-xs font-bold text-red-500">
                ✕
              </button>
            </div>
          </div>
        </div>
      </section>
    </main>

    <!-- ВКЛАДКА 3: ЛОГИ -->
    <main v-else-if="activeTab === 'logs'" class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-3">
      <h2 class="font-extrabold text-base">Журнал событий и команд</h2>
      <div
        class="rounded-2xl border p-4 font-mono text-[13px] space-y-1.5 max-h-[74vh] overflow-y-auto"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div v-if="!state.logs || state.logs.length === 0" :class="theme === 'light' ? 'text-slate-400' : 'text-zinc-500'">
          Журнал пока пуст
        </div>
        <div
          v-for="(l, idx) in (state.logs || [])"
          :key="idx"
          class="border-b pb-1.5"
          :class="theme === 'light' ? 'text-slate-800 border-slate-100' : 'text-zinc-300 border-zinc-800/80'"
        >
          {{ l }}
        </div>
      </div>
    </main>

    <!-- ВКЛАДКА 4: НАСТРОЙКИ -->
    <main v-else class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-5">
      <!-- Карточка 1: Уставки мониторинга -->
      <section
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between">
          <div>
            <h2 class="font-extrabold text-base">Уставки мониторинга и аварий</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Пороги срабатывания индикаторов «Горячие» и «Сбои»
            </p>
          </div>
          <span v-if="thresholdsSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
          </div>
          <div>
            <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
              Критич. темп. аварии (°C)
            </label>
            <input
              v-model.number="thresholdsForm.alarm_temp_c"
              type="number"
              min="35"
              max="115"
              class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
          </div>
        </div>

        <button
          @click="saveThresholds"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить уставки
        </button>
      </section>

      <!-- Карточка 2: Логин и пароль по производителям ASIC -->
      <section
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <div>
            <h2 class="font-extrabold text-base">Доступ к ASIC (Bitmain / Whatsminer / Vnish)</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Используется, если в настройках площадки логин и пароль не заданы вручную
            </p>
          </div>
          <div class="flex items-center gap-2 shrink-0">
            <span v-if="vendorCredsSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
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
          <!-- Bitmain -->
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
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.bitmain.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (root)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>

          <!-- Whatsminer -->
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
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.whatsminer.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (super)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>

          <!-- Vnish -->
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
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
              <input
                v-model="vendorCredsForm.vnish.pass"
                :type="showVendorPasswords ? 'text' : 'password'"
                placeholder="Пароль (admin)"
                class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
                :class="theme === 'light'
                  ? 'bg-white border-slate-300 text-slate-900'
                  : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
              />
            </div>
          </div>
        </div>

        <button
          type="button"
          @click="saveVendorCredentials"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить пароли ASIC
        </button>
      </section>

      <!-- Карточка 3: Интервалы сканирования и опроса + Режим Дежурный -->
      <section
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <div>
            <h2 class="font-extrabold text-base">Интервалы сканирования и опроса</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Редкий скан подсети снижает нагрузку на CPU, VPN и расход батареи
            </p>
          </div>
          <span v-if="pollingSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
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
              Держит тихое уведомление в шторке и не даёт системе усыпить мониторинг при выключенном экране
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
          @click="savePollingSettings"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить интервалы
        </button>
      </section>

      <!-- Карточка 4: Настройки Push-уведомлений -->
      <section
        class="p-4 rounded-2xl border space-y-4"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <div>
            <h2 class="font-extrabold text-base">Push-уведомления</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Задержка перед отправкой пуша при потере связи или сбое ASIC
            </p>
          </div>
          <span v-if="pushSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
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
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900'
                : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            />
            <p class="text-[11px] mt-2" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              0 мин — уведомлять сразу при обрыве
            </p>
          </div>
        </div>

        <button
          type="button"
          @click="savePushSettings"
          class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
        >
          Сохранить настройки пушей
        </button>

        <button
          type="button"
          @click="handleTestPush"
          class="w-full py-2.5 rounded-xl border text-xs font-extrabold transition"
          :class="theme === 'light'
            ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
            : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
        >
          🔔 Тест цветных push-уведомлений (🔴 / 🟢)
        </button>
        <div v-if="testPushMsg" class="text-xs font-bold text-emerald-600 text-center">
          {{ testPushMsg }}
        </div>
      </section>

      <!-- Карточка 5: Обновление приложения -->
      <section
        class="p-4 rounded-2xl border space-y-3"
        :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
      >
        <div class="flex items-center justify-between gap-2">
          <div>
            <h2 class="font-extrabold text-base">Обновление приложения</h2>
            <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Текущая версия: v{{ updateInfo?.current_version || '3.0.0' }}
            </p>
          </div>

          <button
            type="button"
            :disabled="checkingUpdate"
            @click="checkUpdates(false)"
            class="px-3.5 py-2 rounded-xl border text-xs font-bold transition"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            {{ checkingUpdate ? 'Проверка...' : 'Проверить' }}
          </button>
        </div>

        <div v-if="updateStatusMsg" class="text-xs font-bold text-emerald-600">
          {{ updateStatusMsg }}
        </div>
        <div v-if="updateErrorMsg" class="text-xs font-bold text-red-500">
          {{ updateErrorMsg }}
        </div>

        <button
          v-if="updateInfo?.has_update"
          type="button"
          :disabled="installingUpdate"
          @click="installUpdateNow"
          class="w-full py-3 rounded-xl bg-sky-600 hover:bg-sky-500 text-white text-sm font-extrabold"
        >
          {{ installingUpdate ? 'Скачивание и установка...' : `Скачать и установить v${updateInfo.latest_version}` }}
        </button>
      </section>
    </main>

    <!-- Нижняя панель навигации -->
    <nav
      class="fixed bottom-0 inset-x-0 z-30 border-t grid grid-cols-4 py-2 px-1"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#18191d] border-zinc-800'"
    >
      <button
        @click="activeTab = 'farm'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'farm'
          ? 'text-emerald-600'
          : (theme === 'light' ? 'text-slate-500' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>
        </svg>
        <span>Ферма</span>
      </button>

      <button
        @click="activeTab = 'sites'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'sites'
          ? 'text-emerald-600'
          : (theme === 'light' ? 'text-slate-500' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/>
        </svg>
        <span>Площадки</span>
      </button>

      <button
        @click="activeTab = 'logs'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'logs'
          ? 'text-emerald-600'
          : (theme === 'light' ? 'text-slate-500' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>
        </svg>
        <span>Логи</span>
      </button>

      <button
        @click="activeTab = 'settings'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'settings'
          ? 'text-emerald-600'
          : (theme === 'light' ? 'text-slate-500' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l-.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>
        </svg>
        <span>Настройки</span>
      </button>
    </nav>

    <!-- Модалка площадки -->
    <SiteModal
      v-if="siteModalOpen"
      :site="editingSite"
      :vpn-profiles="vpnProfiles"
      :theme="theme"
      @close="siteModalOpen = false"
      @save="handleSaveSite"
    />

    <!-- Модалка VPN-профиля -->
    <VPNModal
      v-if="vpnModalOpen"
      :profile="editingVPN"
      :theme="theme"
      @close="vpnModalOpen = false"
      @save="handleSaveVPN"
    />
  </div>
</template>