<script setup lang="ts">
import { ref, shallowRef, computed, watch, onMounted, onUnmounted } from 'vue'
import { Events, Call } from '@wailsio/runtime'
import { FarmService } from '../bindings/asic-monitor/internal/service'
import { formatLocalTime, formatLastSeen } from './utils/time'
import MinerFlatList from './components/MinerFlatList.vue'
import type { MinerView, ScanProgress } from './components/SiteAccordion.vue'
import SiteModal, { SiteConfig } from './components/SiteModal.vue'
import VPNModal, { VPNProfileConfig } from './components/VPNModal.vue'
import MinerDetailSheet from './components/MinerDetailSheet.vue'
import PluginConfigModal, { type PluginManifest } from './components/PluginConfigModal.vue'
import PoolBatchModal, { type BatchPoolPayload } from './components/PoolBatchModal.vue'
import SitesView from './components/SitesView.vue'
import LogsView from './components/LogsView.vue'
import SettingsView from './components/SettingsView.vue'
import type {
  MonitorThresholds,
  PushSettings,
  PollingSettings,
  VendorCredentials,
  DashboardState,
  UpdateCheckResult
} from './types/farm'

export interface CommandStatusEvent {
  site_id: string
  command_id: string
  ip: string
  action: string
  status: 'queued' | 'sent' | 'ok' | 'error'
  error?: string
}

const WL_NOTIFY_STORAGE_KEY = 'asic_notify_wl'

const loadNotifyWhitelistPref = (): boolean => {
  const raw = localStorage.getItem(WL_NOTIFY_STORAGE_KEY)
  return raw === null ? true : raw === 'true'
}

const theme = ref<'dark' | 'light'>((localStorage.getItem('asic_theme') as 'dark' | 'light') || 'light')
const activeTab = ref<'farm' | 'sites' | 'logs' | 'settings'>('farm')
const filter = ref<'all' | 'alarm' | 'offline' | 'hot' | 'paused'>('all')
const selectedSiteId = ref<string>('all')
const searchQuery = ref('')
const selectedIPs = ref<string[]>([])
const reconnectingVPN = ref(false)
const refreshingAll = ref(false)
const refreshingSiteId = ref<string | null>(null)

// Шторка/модалка выбора площадки (для 9+ / 50–100 площадок)
const sitePickerOpen = ref(false)
const sitePickerQuery = ref('')
const sitePickerOnlyProblems = ref(false)

// Детальная карточка / шторка майнера
const inspectedMinerIP = ref<string | null>(null)
const inspectedMinerSite = ref<string>('')

// Массовая смена пулов
const poolModalOpen = ref(false)

// Плагины
const plugins = ref<PluginManifest[]>([])
const editingPlugin = ref<PluginManifest | null>(null)

// Состояние автообновления
const updateInfo = ref<UpdateCheckResult | null>(null)
const updateBannerDismissed = ref(false)
const checkingUpdate = ref(false)
const installingUpdate = ref(false)
const updateStatusMsg = ref('')
const updateErrorMsg = ref('')
const testPushMsg = ref('')

// Статусы доставки команд (queued -> sent -> ok / error)
const commandStatuses = ref<Record<string, CommandStatusEvent>>({})
const cmdToast = ref<CommandStatusEvent | null>(null)
let cmdToastTimer: ReturnType<typeof setTimeout> | null = null

const toggleTheme = () => {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
  localStorage.setItem('asic_theme', theme.value)
}

const state = shallowRef<DashboardState>({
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

const pushForm = ref<PushSettings>({
  enabled: true,
  offlineDelayMins: 5,
  cooldownMins: 15,
  notifyWhitelist: loadNotifyWhitelistPref()
})

const pollingForm = ref<PollingSettings>({
  poll_interval_sec: 30,
  scan_interval_mins: 5,
  duty_mode: false
})

const vendorCredsForm = ref<VendorCredentials>({
  bitmain: { user: 'root', pass: 'root' },
  whatsminer: { user: 'super', pass: 'super' },
  vnish: { user: 'admin', pass: 'admin' }
})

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
let unsubCmdStatus: (() => void) | null = null
let startupUpdateTimer: ReturnType<typeof setTimeout> | null = null
let periodicUpdateTimer: ReturnType<typeof setInterval> | null = null
let lastDutySummary = ''

// Порог переключения: до 8 площадок — сетка плиток, 9+ — селектор + проблемные
const compactSitesMode = computed(() => (state.value.sites || []).length > 8)

// Выбранная площадка (объект)
const selectedSite = computed(() =>
  selectedSiteId.value === 'all'
    ? null
    : (state.value.sites || []).find(s => s.id === selectedSiteId.value) || null
)

// Видимые площадки с учётом выбранной плитки
const visibleSites = computed(() => {
  const list = state.value.sites || []
  if (selectedSiteId.value === 'all') return list
  return list.filter(s => s.id === selectedSiteId.value)
})

// Плоский список майнеров для переключения ↑ / ↓ в Drawer
const flatVisibleMiners = computed<MinerView[]>(() =>
  visibleSites.value.flatMap(s => s.miners || [])
)

const inspectedMinerIndex = computed(() => {
  if (!inspectedMinerIP.value) return -1
  return flatVisibleMiners.value.findIndex(m => m.ip === inspectedMinerIP.value)
})

// Живой объект майнера для Drawer / Bottom Sheet (обновляется при каждом опросе)
const inspectedMiner = computed<MinerView | null>(() => {
  if (!inspectedMinerIP.value) return null
  for (const sg of state.value.sites || []) {
    const found = sg.miners.find(m => m.ip === inspectedMinerIP.value)
    if (found) return found
  }
  return null
})

// Объекты выбранных майнеров для модалки массовой смены пулов
const selectedMiners = computed<MinerView[]>(() => {
  if (selectedIPs.value.length === 0) return []
  const set = new Set(selectedIPs.value)
  const list: MinerView[] = []
  for (const sg of state.value.sites || []) {
    for (const m of sg.miners) {
      if (set.has(m.ip)) list.push(m)
    }
  }
  return list
})

const formatPoolHost = (rawUrl?: string): string => {
  if (!rawUrl) return ''
  const s = rawUrl.trim().replace(/^[a-zA-Z0-9+.-]+:\/\//, '').split('/')[0].split(':')[0]
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s
  const parts = s.split('.').filter(Boolean)
  return parts.length >= 2 ? parts.slice(-2).join('.') : s
}

const getSitePoolBadge = (site: { miners?: MinerView[] }) => {
  const counts = new Map<string, number>()
  for (const m of site.miners || []) {
    const h = formatPoolHost(m.pool_url || m.stratum_url)
    if (h) counts.set(h, (counts.get(h) || 0) + 1)
  }
  const sorted = Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  if (sorted.length === 0) return null
  if (sorted.length === 1) return { text: sorted[0][0], warn: false }
  return { text: `⚠ ${sorted.length} пула`, warn: true }
}

const isSiteStale = (s: { updated_unix?: number; is_stale?: boolean; vpn_label?: string; use_vpn?: boolean; cidr?: string }): boolean => {
  if (s.is_stale) return true
  const isAgent = s.vpn_label === 'Агент' || (!s.use_vpn && !s.cidr)
  if (!isAgent || !s.updated_unix || s.updated_unix <= 0) return false
  return (Math.floor(Date.now() / 1000) - s.updated_unix) > 180
}

const isSiteWhitelistActive = (s: any): boolean =>
  Boolean(s?.whitelist_check_enabled && s?.whitelist_active)

const isSiteProblem = (s: any): boolean =>
  isSiteStale(s) ||
  s.offline_count > 0 ||
  s.alarm_count > 0 ||
  Boolean(getSitePoolBadge(s)?.warn) ||
  isSiteWhitelistActive(s)

const problemSites = computed(() =>
  (state.value.sites || []).filter(isSiteProblem)
)

const filteredPickerSites = computed(() => {
  let list = state.value.sites || []
  if (sitePickerOnlyProblems.value) {
    list = list.filter(isSiteProblem)
  }
  const q = sitePickerQuery.value.trim().toLowerCase()
  if (q) {
    list = list.filter(s =>
      s.name.toLowerCase().includes(q) ||
      (getSitePoolBadge(s)?.text || '').toLowerCase().includes(q)
    )
  }
  // Проблемные всегда выше
  return [...list].sort((a, b) => {
    const pa = isSiteProblem(a) ? 0 : 1
    const pb = isSiteProblem(b) ? 0 : 1
    if (pa !== pb) return pa - pb
    return a.name.localeCompare(b.name, undefined, { numeric: true })
  })
})

const getSiteAgeLabel = (s: { updated_unix?: number; is_stale?: boolean }): string => {
  if (!s.updated_unix || s.updated_unix <= 0) return 'нет данных'
  return formatLastSeen(s.updated_unix)
}

const hasStaleSites = computed(() =>
  (state.value.sites || []).some(isSiteStale)
)

// Локальное время последнего обновления (без расхождения с UTC)
const lastUpdatedLocal = computed(() => {
  let maxUnix = 0
  for (const s of state.value.sites || []) {
    if (s.updated_unix && s.updated_unix > maxUnix) {
      maxUnix = s.updated_unix
    }
  }
  if (maxUnix > 0) return formatLocalTime(maxUnix)
  return state.value.updated_at || '--:--:--'
})

const selectSiteFromPicker = (id: string) => {
  selectedSiteId.value = id
  sitePickerOpen.value = false
}

const handleRefreshAll = async () => {
  if (refreshingAll.value) return
  refreshingAll.value = true
  try {
    const sites = state.value.sites || []
    for (const s of sites) {
      await FarmService.RescanSite(s.id)
    }
    applyState(await FarmService.GetDashboardState())
  } catch (err) {
    console.error('Ошибка принудительного обновления:', err)
  } finally {
    setTimeout(() => { refreshingAll.value = false }, 800)
  }
}

const openMinerDetail = (m: MinerView, siteName?: string) => {
  inspectedMinerIP.value = m.ip
  inspectedMinerSite.value = siteName || ''
}

const handleNavMiner = (delta: -1 | 1) => {
  const list = flatVisibleMiners.value
  const idx = inspectedMinerIndex.value
  if (idx === -1 || list.length === 0) return
  const next = list[(idx + delta + list.length) % list.length]
  if (!next) return
  const site = (state.value.sites || []).find(s => s.id === next.site_id)
  inspectedMinerIP.value = next.ip
  inspectedMinerSite.value = site?.name || ''
}

const formatActionLabel = (action: string): string => {
  switch (action) {
    case 'pause': return 'Пауза'
    case 'resume': return 'Старт'
    case 'restart': return 'Ребут'
    case 'set_pools': return 'Смена пулов'
    default: return action
  }
}

const handleCommandStatus = (raw: any) => {
  const ev = (Array.isArray(raw) ? raw[0] : raw) as CommandStatusEvent | undefined
  if (!ev || !ev.ip || !ev.status) return

  commandStatuses.value = {
    ...commandStatuses.value,
    [ev.ip]: ev
  }
  cmdToast.value = ev

  if (cmdToastTimer) clearTimeout(cmdToastTimer)
  if (ev.status === 'ok' || ev.status === 'error') {
    cmdToastTimer = setTimeout(() => {
      if (cmdToast.value?.command_id === ev.command_id) {
        cmdToast.value = null
      }
      if (commandStatuses.value[ev.ip]?.command_id === ev.command_id) {
        const next = { ...commandStatuses.value }
        delete next[ev.ip]
        commandStatuses.value = next
      }
    }, ev.status === 'error' ? 7000 : 4000)
  }
}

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
  const text = `Сбои: ${state.value.alarm_count} | Оффлайн: ${state.value.offline_count} • ${lastUpdatedLocal.value}`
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
    return
  }
  // Резерв для десктопного WebView / браузера
  if (typeof Notification !== 'undefined') {
    const parsed = typeof data === 'string' ? (() => { try { return JSON.parse(data) } catch { return {} } })() : data
    if (Notification.permission === 'granted') {
      new Notification(parsed.title || 'ASIC Monitor', { body: parsed.body || '' })
    } else if (Notification.permission !== 'denied') {
      Notification.requestPermission().then(perm => {
        if (perm === 'granted') {
          new Notification(parsed.title || 'ASIC Monitor', { body: parsed.body || '' })
        }
      })
    }
  }
}

const checkUpdates = async (silent = true) => {
  if (checkingUpdate.value || installingUpdate.value) return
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

// --- Управление плагинами (через сгенерированные биндинги FarmService) ---
const loadPlugins = async () => {
  try {
    const res = await FarmService.ListPlugins()
    plugins.value = Array.isArray(res) ? (res as unknown as PluginManifest[]) : []
  } catch (err) {
    console.error('loadPlugins error:', err)
  }
}

const handleTogglePlugin = async (pluginId: string, enabled: boolean) => {
  try {
    await FarmService.SetPluginEnabled(pluginId, enabled)
    await loadPlugins()
  } catch (err) {
    console.error('SetPluginEnabled error:', err)
  }
}

const handleConfigurePlugin = (pluginId: string) => {
  editingPlugin.value = plugins.value.find(p => p.id === pluginId) || null
}

const handleSavePluginConfig = async (pluginId: string, config: Record<string, any>) => {
  try {
    await FarmService.SavePluginConfig(pluginId, config)
    await loadPlugins()
  } catch (err) {
    console.error('SavePluginConfig error:', err)
  }
}

watch(activeTab, (tab) => {
  if (tab === 'settings') {
    loadPlugins()
  }
})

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
          cooldownMins: ps.cooldownMins || 15,
          notifyWhitelist: loadNotifyWhitelistPref()
        }
      }
    } catch {}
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
    } catch {}
    try {
      const vc = await Call.ByName('asic-monitor/internal/service.FarmService.GetVendorCredentials') as VendorCredentials
      if (vc) {
        vendorCredsForm.value = {
          bitmain: { user: vc.bitmain?.user ?? 'root', pass: vc.bitmain?.pass ?? 'root' },
          whatsminer: { user: vc.whatsminer?.user ?? 'super', pass: vc.whatsminer?.pass ?? 'super' },
          vnish: { user: vc.vnish?.user ?? 'admin', pass: vc.vnish?.pass ?? 'admin' }
        }
      }
    } catch {}
    const sites = await FarmService.GetSites()
    siteConfigs.value = Array.isArray(sites) ? (sites as any) : []
    const vpns = await FarmService.GetVPNProfiles()
    vpnProfiles.value = Array.isArray(vpns) ? vpns : []
    await loadPlugins()
  } catch (err) {
    console.error('Ошибка загрузки:', err)
  }
}

onMounted(async () => {
  await loadInitial()
  unsubState = Events.On('farm:state', (ev: any) => applyState(ev?.data !== undefined ? ev.data : ev))
  unsubBatch = Events.On('farm:batch_progress', (ev: any) => {
    const p = ev?.data !== undefined ? ev.data : ev
    if (p) batchProgress.value = p.current >= p.total ? null : p
  })
  unsubScan = Events.On('farm:scan_progress', (ev: any) => {
    const sp = ev?.data !== undefined ? ev.data : ev
    if (sp) scanProgress.value = sp.active ? sp : null
  })
  unsubUpdate = Events.On('app:update_progress', (ev: any) => {
    const up = ev?.data !== undefined ? ev.data : ev
    if (!up) return
    if (up.status === 'downloading') updateStatusMsg.value = `Скачивание v${up.version}...`
    else if (up.status === 'installing') {
      updateStatusMsg.value = `Установка v${up.version}...`
      if (up.path && (window as any).wails?.installApk) { (window as any).wails.installApk(up.path) }
    }
  })
  unsubPush = Events.On('app:push_notification', (ev: any) => {
    sendNativePush(ev?.data !== undefined ? ev.data : ev)
  })
  unsubCmdStatus = Events.On('farm:command_status', (ev: any) => {
    handleCommandStatus(ev?.data !== undefined ? ev.data : ev)
  })

  // Автоматическая тихая проверка обновлений при запуске и каждые 6 часов
  startupUpdateTimer = setTimeout(() => {
    checkUpdates(true)
  }, 3000)

  periodicUpdateTimer = setInterval(() => {
    checkUpdates(true)
  }, 6 * 60 * 60 * 1000)
})

onUnmounted(() => {
  if (startupUpdateTimer) clearTimeout(startupUpdateTimer)
  if (periodicUpdateTimer) clearInterval(periodicUpdateTimer)
  if (cmdToastTimer) clearTimeout(cmdToastTimer)
  unsubState?.()
  unsubBatch?.()
  unsubScan?.()
  unsubUpdate?.()
  unsubPush?.()
  unsubCmdStatus?.()
})

const totalPH = computed(() => ((state.value.total_hash_th || 0) / 1000).toFixed(2))

const handleReconnectVPN = async () => {
  if (reconnectingVPN.value) return
  reconnectingVPN.value = true
  try {
    await Call.ByName('asic-monitor/internal/service.FarmService.ReconnectVPN')
  } finally {
    setTimeout(() => { reconnectingVPN.value = false }, 1200)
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
  if (allIncluded) selectedIPs.value = selectedIPs.value.filter(ip => !ips.includes(ip))
  else selectedIPs.value = Array.from(new Set([...selectedIPs.value, ...ips]))
}

const runSelectedBatch = async (action: 'resume' | 'pause' | 'restart') => {
  const count = selectedIPs.value.length
  if (count === 0) return
  const labels = { resume: 'Запустить', pause: 'Остановить', restart: 'Перезагрузить' }
  if (!confirm(`${labels[action]} выбранные устройства (${count} шт.)?`)) return
  const ips = [...selectedIPs.value]
  selectedIPs.value = []
  await FarmService.BatchActionByIPs(ips, action, 2)
}

const handleApplyBatchPools = async (payload: BatchPoolPayload) => {
  poolModalOpen.value = false
  selectedIPs.value = []
  try {
    await Call.ByName('asic-monitor/internal/service.FarmService.BatchUpdatePools', payload)
    applyState(await FarmService.GetDashboardState())
  } catch (err) {
    console.error('BatchUpdatePools error:', err)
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
  if (refreshingSiteId.value === siteId) return
  refreshingSiteId.value = siteId
  try {
    await FarmService.RescanSite(siteId)
    applyState(await FarmService.GetDashboardState())
  } finally {
    setTimeout(() => {
      if (refreshingSiteId.value === siteId) refreshingSiteId.value = null
    }, 800)
  }
}

const handleSiteBatchAction = async (siteId: string, siteName: string, action: 'resume' | 'pause') => {
  const label = action === 'resume'
    ? `Запустить все устройства на площадке «${siteName}»`
    : `Остановить все устройства на площадке «${siteName}»`
  if (!confirm(`${label}?`)) return
  await FarmService.SmoothBatchAction(siteId, action, 3)
}

const saveThresholds = async (val: MonitorThresholds) => {
  thresholdsForm.value = { ...val }
  await FarmService.SaveThresholds(val)
}

const saveVendorCredentials = async (val: VendorCredentials) => {
  vendorCredsForm.value = JSON.parse(JSON.stringify(val))
  await Call.ByName('asic-monitor/internal/service.FarmService.SaveVendorCredentials', val)
}

const savePollingSettings = async (val: PollingSettings) => {
  pollingForm.value = { ...val }
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePollingSettings', val)
  lastDutySummary = ''
  syncAndroidDutyService(val.duty_mode)
}

const savePushSettings = async (val: PushSettings) => {
  const notifyWL = val.notifyWhitelist ?? true
  localStorage.setItem(WL_NOTIFY_STORAGE_KEY, String(notifyWL))

  pushForm.value = {
    enabled: val.enabled,
    offlineDelayMins: val.offlineDelayMins,
    cooldownMins: val.cooldownMins,
    notifyWhitelist: notifyWL
  }

  // В Go-бэкенд отправляем только существующие поля структуры PushSettings
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePushSettings', {
    enabled: val.enabled,
    offlineDelayMins: val.offlineDelayMins,
    cooldownMins: val.cooldownMins
  })
}

const openAddVPN = () => { editingVPN.value = null; vpnModalOpen.value = true }
const openEditVPN = (vp: VPNProfileConfig) => { editingVPN.value = vp; vpnModalOpen.value = true }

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

const openAddSite = () => { editingSite.value = null; siteModalOpen.value = true }
const openEditSite = (sc: SiteConfig) => { editingSite.value = sc; siteModalOpen.value = true }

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
  if (selectedSiteId.value === id) {
    selectedSiteId.value = 'all'
  }
  applyState(await FarmService.GetDashboardState())
}
</script>

<template>
  <div
    class="min-h-screen flex flex-col pb-24 select-none transition-colors text-[15px]"
    :class="theme === 'light' ? 'bg-[#f4f6f9] text-slate-900' : 'bg-[#121316] text-zinc-100'"
  >
    <!-- Верхняя шапка -->
    <header
      class="sticky top-0 z-30 px-4 pt-3 pb-2.5 flex items-center justify-between gap-2 transition-colors"
      :class="theme === 'light' ? 'bg-[#f4f6f9]/95 backdrop-blur-xs' : 'bg-[#121316]/95 backdrop-blur-xs'"
    >
      <div class="flex items-center gap-2.5 min-w-0">
        <span class="w-7 h-7 rounded-full bg-amber-400 text-white font-black text-sm flex items-center justify-center shadow-2xs shrink-0">
          ₿
        </span>
        <span class="font-extrabold text-[18px] tracking-tight truncate">
          ASIC Monitor <span class="font-semibold" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">• v{{ updateInfo?.current_version || '3.0.0' }}</span>
        </span>
      </div>

      <div class="flex items-center gap-2 shrink-0">
        <!-- Статус VPN + реконнект -->
        <div
          class="inline-flex items-center rounded-full border overflow-hidden"
          :class="state.active_vpns > 0
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-300' : 'bg-emerald-500/15 border-emerald-500/30')
            : (theme === 'light' ? 'bg-slate-200/80 border-slate-300' : 'bg-zinc-800 border-zinc-700')"
        >
          <button
            type="button"
            @click="activeTab = 'sites'"
            class="inline-flex items-center gap-1.5 pl-3 pr-2 py-1.5 text-xs font-extrabold transition"
            :class="state.active_vpns > 0
              ? (theme === 'light' ? 'text-emerald-800' : 'text-emerald-300')
              : (theme === 'light' ? 'text-slate-700' : 'text-zinc-400')"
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
              : (theme === 'light' ? 'border-slate-300 text-slate-700 hover:bg-slate-200' : 'border-zinc-700 text-zinc-300 hover:bg-zinc-700')"
            title="Переподключить WG"
          >
            <svg class="w-3.5 h-3.5" :class="{ 'animate-spin': reconnectingVPN }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>
        </div>

        <!-- Тема -->
        <button
          @click="toggleTheme"
          class="w-9 h-9 rounded-full border flex items-center justify-center transition"
          :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-800' : 'bg-[#1e2025] border-zinc-800 text-zinc-200'"
        >
          <svg v-if="theme === 'dark'" class="w-4 h-4 text-amber-300" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
          </svg>
          <svg v-else class="w-4 h-4 text-slate-800" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
            <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
          </svg>
        </button>
      </div>
    </header>

    <!-- Баннер OTA-обновления -->
    <div v-if="updateInfo?.has_update && !updateBannerDismissed" class="w-full max-w-3xl mx-auto px-3.5 pb-2.5">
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
          <div class="w-9 h-9 rounded-xl bg-sky-500 text-white flex items-center justify-center shrink-0">
            <svg v-if="installingUpdate" class="w-5 h-5 animate-spin" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4">
              <path d="M21 12a9 9 0 1 1-6.219-8.56" />
            </svg>
            <svg v-else class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4" /><polyline points="7 10 12 15 17 10" /><line x1="12" y1="15" x2="12" y2="3" />
            </svg>
          </div>
          <div class="min-w-0">
            <div class="font-extrabold text-[15px] leading-tight truncate">
              {{ installingUpdate ? (updateStatusMsg || 'Загрузка обновления...') : `Доступна новая версия v${updateInfo.latest_version}` }}
            </div>
            <div class="text-xs mt-0.5 truncate" :class="theme === 'light' ? 'text-sky-900' : 'opacity-80'">
              <span v-if="updateErrorMsg" class="text-red-500 font-bold">{{ updateErrorMsg }}</span>
              <span v-else>Нажмите, чтобы скачать и установить{{ updateInfo.asset_size_mb ? ` (${updateInfo.asset_size_mb.toFixed(1)} МБ)` : '' }}</span>
            </div>
          </div>
        </div>
        <div class="flex items-center gap-1.5 shrink-0">
          <span class="px-3 py-1.5 rounded-xl bg-sky-600 text-white text-xs font-extrabold">{{ installingUpdate ? '...' : 'Обновить' }}</span>
          <button type="button" @click.stop="updateBannerDismissed = true" class="w-7 h-7 rounded-lg flex items-center justify-center opacity-60 hover:opacity-100 text-xs font-bold">✕</button>
        </div>
      </div>
    </div>

    <!-- ВКЛАДКА 1: ФЕРМА -->
    <main v-if="activeTab === 'farm'" class="flex-1 w-full max-w-3xl mx-auto px-3.5 space-y-3">
      <!-- Сводная карточка с локальным временем обновления и кнопкой принудительного запроса -->
      <section
        class="rounded-2xl border-2 px-4 py-3 shadow-xs transition-colors"
        :class="theme === 'light' ? 'bg-white border-emerald-300' : 'bg-[#1a1b1e] border-emerald-500/30'"
      >
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="font-extrabold text-[17px]" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
              Все площадки: {{ state.total_count }} ASIC • {{ totalPH }} PH/s
              <span v-if="state.total_power_kw > 0" class="font-semibold text-[14px]" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
                • {{ state.total_power_kw.toFixed(1) }} кВт
              </span>
            </div>
            <div class="mt-0.5 text-[14px] font-medium" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
              Сбои: {{ state.alarm_count }} | Оффлайн: {{ state.offline_count }} | Горячие: {{ state.hot_count }} | Пауза: {{ state.paused_count }}
            </div>
            <div
              class="mt-1 text-[12px] font-mono flex items-center gap-1.5 flex-wrap"
              :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'"
            >
              <span>Обновлено: {{ lastUpdatedLocal }}</span>
              <span v-if="hasStaleSites" :class="theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold'">
                • есть устаревшие данные
              </span>
            </div>
          </div>

          <button
            type="button"
            :disabled="refreshingAll || (state.sites || []).length === 0"
            @click="handleRefreshAll"
            class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border text-[13px] font-extrabold transition disabled:opacity-40"
            :class="theme === 'light'
              ? 'bg-emerald-50 hover:bg-emerald-100 border-emerald-400 text-emerald-900'
              : 'bg-emerald-500/15 hover:bg-emerald-500/25 border-emerald-500/40 text-emerald-300'"
            title="Принудительно запросить свежие данные со всех площадок"
          >
            <svg
              class="w-4 h-4 shrink-0"
              :class="{ 'animate-spin': refreshingAll }"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2.4"
              stroke-linecap="round"
              stroke-linejoin="round"
            >
              <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
            <span>{{ refreshingAll ? 'Опрос...' : 'Обновить' }}</span>
          </button>
        </div>

        <div v-if="batchProgress" class="mt-1.5 text-xs font-mono font-bold text-amber-600">
          Выполнение {{ batchProgress.action }}: {{ batchProgress.current }}/{{ batchProgress.total }} ({{ batchProgress.worker }})
        </div>
        <div v-if="scanProgress?.active" class="mt-1.5 text-xs font-mono font-bold text-sky-500">
          Скан {{ scanProgress.site_name }}: {{ scanProgress.percent }}% (найдено {{ scanProgress.found }})
        </div>
      </section>

      <!-- РЕЖИМ 1 (до 8 площадок): компактная сетка плиток -->
      <section v-if="(state.sites || []).length > 1 && !compactSitesMode" class="grid grid-cols-2 sm:grid-cols-4 gap-2">
        <button
          type="button"
          @click="selectedSiteId = 'all'"
          class="px-3 py-2.5 rounded-xl border text-left transition min-w-0"
          :class="selectedSiteId === 'all'
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
            : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
        >
          <div class="text-[13px] font-bold truncate" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">Все площадки</div>
          <div class="mt-0.5 font-extrabold text-[15px] font-mono leading-tight">
            {{ state.active_count }}/{{ state.total_count }}
          </div>
          <div class="text-[12px] font-mono font-semibold truncate mt-0.5" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ totalPH }} PH/s</div>
        </button>

        <button
          v-for="s in (state.sites || [])"
          :key="s.id"
          type="button"
          @click="selectedSiteId = s.id"
          class="px-3 py-2.5 rounded-xl border text-left transition min-w-0"
          :class="selectedSiteId === s.id
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
            : isSiteWhitelistActive(s)
              ? (theme === 'light' ? 'bg-violet-50/80 border-violet-400 text-slate-900' : 'bg-violet-950/25 border-violet-500/50 text-zinc-100')
              : isSiteStale(s)
                ? (theme === 'light' ? 'bg-amber-50/80 border-amber-400 text-slate-900' : 'bg-amber-950/20 border-amber-500/50 text-zinc-100')
                : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
        >
          <div class="flex items-center justify-between gap-1.5 min-w-0">
            <div class="flex items-center gap-1.5 min-w-0">
              <span
                class="w-2 h-2 rounded-full shrink-0"
                :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500'))"
              />
              <span class="text-[13px] font-extrabold truncate">{{ s.name }}</span>
            </div>
            <span
              v-if="isSiteWhitelistActive(s)"
              class="px-1.5 py-0.5 rounded border text-[10px] font-bold whitespace-nowrap shrink-0"
              :class="theme === 'light'
                ? 'bg-violet-100 border-violet-300 text-violet-800'
                : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
              :title="s.whitelist_detail || 'Включён режим белых списков'"
            >
              🛡 БС
            </span>
            <span v-else-if="s.offline_count > 0" class="text-[11px] font-bold shrink-0" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.offline_count }} off</span>
          </div>

          <div class="mt-0.5 font-extrabold text-[15px] font-mono leading-tight truncate">
            {{ s.active_count }}/{{ s.total_count }}
            <span class="text-[12px] font-semibold" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ s.total_ph.toFixed(1) }}</span>
          </div>

          <div
            v-if="getSitePoolBadge(s)"
            class="text-[12px] font-mono truncate leading-tight mt-0.5"
            :class="getSitePoolBadge(s)?.warn
              ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold')
              : (theme === 'light' ? 'text-cyan-800 font-semibold' : 'text-cyan-300/90')"
          >
            {{ getSitePoolBadge(s)?.text }}
          </div>

          <div
            v-if="s.updated_unix && s.updated_unix > 0"
            class="text-[11px] font-mono font-medium truncate leading-tight mt-0.5"
            :class="isSiteStale(s)
              ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold')
              : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
          >
            {{ isSiteStale(s) ? `⚠ ${getSiteAgeLabel(s)}` : formatLocalTime(s.updated_unix) }}
          </div>
        </button>
      </section>

      <!-- РЕЖИМ 2 (9+ площадок, масштабируется до 100+): компактный селектор + только проблемные -->
      <section v-else-if="compactSitesMode" class="space-y-2">
        <button
          type="button"
          @click="sitePickerOpen = true"
          class="w-full px-3.5 py-2.5 rounded-xl border flex items-center justify-between gap-2 transition"
          :class="theme === 'light'
            ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900'
            : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100'"
        >
          <div class="flex items-center gap-2 min-w-0">
            <span class="text-[13px] font-bold shrink-0" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">Площадка:</span>
            <span class="text-[15px] font-extrabold truncate">
              {{ selectedSite ? selectedSite.name : `Все (${(state.sites || []).length})` }}
            </span>
            <span
              v-if="selectedSite && isSiteWhitelistActive(selectedSite)"
              class="px-1.5 py-0.5 rounded border text-[11px] font-bold whitespace-nowrap shrink-0"
              :class="theme === 'light'
                ? 'bg-violet-100 border-violet-300 text-violet-800'
                : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
              :title="selectedSite.whitelist_detail || 'Включён режим белых списков'"
            >
              🛡 БС
            </span>
            <span
              v-if="selectedSite && getSitePoolBadge(selectedSite)"
              class="text-[12px] font-mono font-semibold truncate"
              :class="getSitePoolBadge(selectedSite)?.warn
                ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold')
                : (theme === 'light' ? 'text-cyan-800' : 'text-cyan-400')"
            >
              • {{ getSitePoolBadge(selectedSite)?.text }}
            </span>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <span
              v-if="problemSites.length > 0"
              class="px-2 py-0.5 rounded-full text-[11px] font-bold border"
              :class="theme === 'light'
                ? 'bg-red-50 text-red-700 border-red-300'
                : 'bg-red-500/15 text-red-400 border-red-500/30'"
            >
              {{ problemSites.length }} с пробл.
            </span>
            <button
              v-if="selectedSite"
              type="button"
              @click.stop="selectedSiteId = 'all'"
              title="Сбросить на все площадки"
              class="w-6 h-6 rounded-full flex items-center justify-center text-xs font-bold"
              :class="theme === 'light' ? 'bg-slate-200 text-slate-800 hover:bg-slate-300' : 'bg-zinc-700 text-zinc-200 hover:bg-zinc-600'"
            >
              ✕
            </button>
            <span class="text-xs" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">▾</span>
          </div>
        </button>

        <!-- Лента только проблемных площадок -->
        <div v-if="problemSites.length > 0" class="flex items-center gap-1.5 overflow-x-auto pb-0.5 no-scrollbar">
          <button
            v-if="selectedSiteId !== 'all'"
            type="button"
            @click="selectedSiteId = 'all'"
            class="px-3 py-1.5 rounded-xl border text-[12px] font-bold whitespace-nowrap shrink-0 transition"
            :class="theme === 'light'
              ? 'bg-slate-100 border-slate-300 text-slate-800'
              : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
          >
            Все
          </button>

          <button
            v-for="s in problemSites"
            :key="s.id"
            type="button"
            @click="selectedSiteId = s.id"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-[12px] font-bold whitespace-nowrap shrink-0 transition"
            :class="selectedSiteId === s.id
              ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-emerald-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
              : isSiteWhitelistActive(s)
                ? (theme === 'light' ? 'bg-violet-50 border-violet-300 text-violet-900' : 'bg-violet-500/15 border-violet-500/40 text-violet-300')
                : (isSiteStale(s) || getSitePoolBadge(s)?.warn
                  ? (theme === 'light' ? 'bg-amber-50 border-amber-400 text-amber-900' : 'bg-amber-500/10 border-amber-500/40 text-amber-300')
                  : (theme === 'light' ? 'bg-red-50 border-red-300 text-red-900' : 'bg-red-500/10 border-red-500/40 text-red-300'))"
          >
            <span
              class="w-2 h-2 rounded-full shrink-0"
              :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.offline_count > 0 || s.alarm_count > 0 ? 'bg-red-500' : 'bg-amber-500'))"
            />
            <span>{{ s.name }}</span>
            <span v-if="isSiteWhitelistActive(s)" class="font-mono">🛡 БС</span>
            <span v-else-if="s.offline_count > 0" class="font-mono" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.offline_count }} off</span>
            <span v-else-if="s.alarm_count > 0" class="font-mono" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.alarm_count }} сб.</span>
            <span v-else-if="isSiteStale(s)" class="font-mono">⚠ {{ getSiteAgeLabel(s) }}</span>
            <span v-else-if="getSitePoolBadge(s)?.warn" class="font-mono">{{ getSitePoolBadge(s)?.text }}</span>
          </button>
        </div>
      </section>

      <!-- Поиск и фильтры -->
      <section class="space-y-2">
        <div v-if="state.total_count > 0" class="relative">
          <input
            v-model="searchQuery"
            type="text"
            placeholder="Поиск по воркеру, IP или модели..."
            class="w-full px-3.5 py-2.5 rounded-xl border text-[14px] font-medium"
            :class="theme === 'light'
              ? 'bg-white border-slate-300 text-slate-900 placeholder:text-slate-500'
              : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100 placeholder:text-zinc-500'"
          />
          <button
            v-if="searchQuery"
            type="button"
            @click="searchQuery = ''"
            class="absolute right-2.5 top-1/2 -translate-y-1/2 text-sm opacity-60 hover:opacity-100 px-1"
          >
            ✕
          </button>
        </div>

        <div class="flex items-center gap-2 overflow-x-auto pb-0.5 no-scrollbar">
          <button
            @click="filter = 'all'"
            class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
            :class="filter === 'all'
              ? (theme === 'light' ? 'bg-emerald-50 text-emerald-900 border-emerald-500' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500')
              : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
          >
            Все ({{ state.total_count }})
          </button>

          <button
            @click="filter = 'offline'"
            class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
            :class="filter === 'offline'
              ? (theme === 'light' ? 'bg-red-100 text-red-900 border-red-500' : 'bg-red-500/25 text-red-200 border-red-500')
              : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
          >
            Оффлайн ({{ state.offline_count }})
          </button>

          <button
            @click="filter = 'alarm'"
            class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
            :class="filter === 'alarm'
              ? (theme === 'light' ? 'bg-red-50 text-red-800 border-red-400' : 'bg-red-500/20 text-red-300 border-red-500')
              : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
          >
            Сбои ({{ state.alarm_count }})
          </button>

          <button
            @click="filter = 'hot'"
            class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
            :class="filter === 'hot'
              ? (theme === 'light' ? 'bg-amber-100 text-amber-950 border-amber-500' : 'bg-amber-500/25 text-amber-200 border-amber-500')
              : (theme === 'light' ? 'bg-amber-50 text-amber-950 border-amber-300' : 'bg-[#1a1b1e] text-amber-300 border-zinc-800')"
          >
            Горячие ≥{{ state.thresholds?.hot_temp_c || 60 }}° ({{ state.hot_count }})
          </button>

          <button
            @click="filter = 'paused'"
            class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition"
            :class="filter === 'paused'
              ? (theme === 'light' ? 'bg-slate-200 text-slate-900 border-slate-500' : 'bg-zinc-700 text-white border-zinc-500')
              : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')"
          >
            Пауза ({{ state.paused_count }})
          </button>
        </div>
      </section>

      <!-- Быстрые действия по выбранной площадке -->
      <div
        v-if="selectedSite"
        class="flex items-center justify-between gap-2 px-3 py-2 rounded-xl border text-[13px]"
        :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
      >
        <span class="font-extrabold truncate">{{ selectedSite.name }}</span>
        <div class="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            :disabled="refreshingSiteId === selectedSite.id"
            @click="handleRescanSite(selectedSite.id)"
            class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border font-bold disabled:opacity-50"
            :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
          >
            <span :class="{ 'animate-spin inline-block': refreshingSiteId === selectedSite.id }">↻</span>
            <span>{{ refreshingSiteId === selectedSite.id ? 'Опрос...' : 'Обновить' }}</span>
          </button>
          <button
            type="button"
            @click="handleSiteBatchAction(selectedSite.id, selectedSite.name, 'resume')"
            class="px-2.5 py-1.5 rounded-lg border font-bold"
            :class="theme === 'light'
              ? 'bg-emerald-50 text-emerald-800 border-emerald-400'
              : 'bg-emerald-600/20 text-emerald-400 border-emerald-500/30'"
          >
            ▶ Все
          </button>
          <button
            type="button"
            @click="handleSiteBatchAction(selectedSite.id, selectedSite.name, 'pause')"
            class="px-2.5 py-1.5 rounded-lg border font-bold"
            :class="theme === 'light'
              ? 'bg-red-50 text-red-700 border-red-300'
              : 'bg-red-600/20 text-red-400 border-red-500/30'"
          >
            ⏸ Все
          </button>
        </div>
      </div>

      <!-- Пустое состояние -->
      <div
        v-if="!state.sites || state.sites.length === 0"
        class="rounded-2xl border border-dashed p-8 text-center space-y-3"
        :class="theme === 'light' ? 'border-slate-300 bg-white' : 'border-zinc-800 bg-[#1a1b1e]'"
      >
        <div class="text-base font-bold">Площадки ещё не добавлены</div>
        <p class="text-[14px]" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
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

      <!-- Единый плоский список майнеров (без аккордеона) -->
      <MinerFlatList
        v-else
        :sites="state.sites || []"
        :selected-site-id="selectedSiteId"
        :filter="filter"
        :search-query="searchQuery"
        :theme="theme"
        :selected-i-ps="selectedIPs"
        @toggle-select="toggleSelectIP"
        @select-all="selectSiteAll"
        @inspect-miner="(m: MinerView, siteName: string) => openMinerDetail(m, siteName)"
      />
    </main>

    <!-- ВКЛАДКА 2: ПЛОЩАДКИ И VPN -->
    <SitesView
      v-else-if="activeTab === 'sites'"
      :theme="theme"
      :vpn-profiles="vpnProfiles"
      :site-configs="siteConfigs"
      @add-vpn="openAddVPN"
      @edit-vpn="openEditVPN"
      @delete-vpn="deleteVPN"
      @add-site="openAddSite"
      @edit-site="openEditSite"
      @delete-site="deleteSite"
      @rescan-site="(id) => { handleRescanSite(id); activeTab = 'farm' }"
    />

    <!-- ВКЛАДКА 3: ЛОГИ -->
    <LogsView
      v-else-if="activeTab === 'logs'"
      :theme="theme"
      :logs="state.logs"
    />

    <!-- ВКЛАДКА 4: НАСТРОЙКИ -->
    <SettingsView
      v-else
      :theme="theme"
      :thresholds="thresholdsForm"
      :vendor-creds="vendorCredsForm"
      :polling="pollingForm"
      :push="pushForm"
      :update-info="updateInfo"
      :checking-update="checkingUpdate"
      :installing-update="installingUpdate"
      :update-status-msg="updateStatusMsg"
      :update-error-msg="updateErrorMsg"
      :test-push-msg="testPushMsg"
      :plugins="plugins"
      @save-thresholds="saveThresholds"
      @save-vendor-creds="saveVendorCredentials"
      @save-polling="savePollingSettings"
      @save-push="savePushSettings"
      @test-push="handleTestPush"
      @check-updates="checkUpdates(false)"
      @install-update="installUpdateNow"
      @toggle-plugin="handleTogglePlugin"
      @configure-plugin="handleConfigurePlugin"
      @config-imported="loadInitial()"
    />

    <!-- Тост статуса доставки команды (queued -> sent -> ok / error) -->
    <div
      v-if="cmdToast"
      class="fixed inset-x-3 z-40 max-w-md mx-auto rounded-2xl border px-3.5 py-2.5 shadow-xl flex items-center justify-between gap-2 text-[13px] font-bold transition-all"
      :class="[
        selectedIPs.length > 0 && activeTab === 'farm' ? 'bottom-[7.5rem]' : 'bottom-16',
        cmdToast.status === 'ok'
          ? (theme === 'light' ? 'bg-emerald-50 border-emerald-400 text-emerald-900' : 'bg-emerald-950/95 border-emerald-500/50 text-emerald-200')
          : cmdToast.status === 'error'
            ? (theme === 'light' ? 'bg-red-50 border-red-400 text-red-900' : 'bg-red-950/95 border-red-500/50 text-red-200')
            : (theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1e2025] border-zinc-700 text-zinc-100')
      ]"
    >
      <div class="min-w-0 truncate">
        <span v-if="cmdToast.status === 'queued'">⏳ В очереди: </span>
        <span v-else-if="cmdToast.status === 'sent'">📤 Отправлено агенту: </span>
        <span v-else-if="cmdToast.status === 'ok'">✅ Выполнено: </span>
        <span v-else>❌ Ошибка: </span>
        <span>{{ formatActionLabel(cmdToast.action) }} → {{ cmdToast.ip }}</span>
        <span v-if="cmdToast.error" class="font-normal opacity-85"> ({{ cmdToast.error }})</span>
      </div>
      <button
        type="button"
        @click="cmdToast = null"
        class="shrink-0 opacity-60 hover:opacity-100 px-1 text-xs font-extrabold"
      >
        ✕
      </button>
    </div>

    <!-- Плавающая панель массовых действий при выделении чекбоксами -->
    <div
      v-if="selectedIPs.length > 0 && activeTab === 'farm'"
      class="fixed bottom-16 inset-x-3 z-30 max-w-3xl mx-auto rounded-2xl border px-3.5 py-2.5 shadow-xl flex items-center justify-between gap-2"
      :class="theme === 'light'
        ? 'bg-white/95 border-slate-300 backdrop-blur-xs'
        : 'bg-[#1e2025]/95 border-zinc-700 backdrop-blur-xs'"
    >
      <div class="flex items-center gap-2 text-[13px] font-extrabold">
        <span>Выбрано: {{ selectedIPs.length }}</span>
        <button type="button" @click="selectedIPs = []" class="opacity-70 hover:opacity-100 underline">Сброс</button>
      </div>
      <div class="flex items-center gap-1.5">
        <button @click="poolModalOpen = true" class="px-2.5 py-1.5 rounded-xl bg-cyan-600 text-white text-xs font-extrabold">Пулы</button>
        <button @click="runSelectedBatch('resume')" class="px-2.5 py-1.5 rounded-xl bg-emerald-600 text-white text-xs font-extrabold">Старт</button>
        <button @click="runSelectedBatch('pause')" class="px-2.5 py-1.5 rounded-xl bg-amber-600 text-white text-xs font-extrabold">Пауза</button>
        <button @click="runSelectedBatch('restart')" class="px-2.5 py-1.5 rounded-xl bg-sky-600 text-white text-xs font-extrabold">Ребут</button>
      </div>
    </div>

    <!-- Нижняя панель навигации -->
    <nav
      class="fixed bottom-0 inset-x-0 z-30 border-t grid grid-cols-4 py-2 px-1"
      :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#18191d] border-zinc-800'"
    >
      <button
        @click="activeTab = 'farm'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'farm' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>
        </svg>
        <span>Ферма</span>
      </button>

      <button
        @click="activeTab = 'sites'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'sites' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/>
        </svg>
        <span>Площадки</span>
      </button>

      <button
        @click="activeTab = 'logs'"
        class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'logs' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
      >
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>
        </svg>
        <span>Логи</span>
      </button>

      <button
        @click="activeTab = 'settings'"
        class="relative flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
        :class="activeTab === 'settings' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
      >
        <span class="relative inline-flex">
          <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>
          </svg>
          <span
            v-if="updateInfo?.has_update"
            class="absolute -top-0.5 -right-1 w-2 h-2 rounded-full bg-sky-500 ring-2"
            :class="theme === 'light' ? 'ring-white' : 'ring-[#18191d]'"
          />
        </span>
        <span>Настройки</span>
      </button>
    </nav>

    <!-- Шторка / модалка выбора площадки (для 9+ / 50–100 площадок) -->
    <Teleport to="body">
      <div
        v-if="sitePickerOpen"
        class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-xs"
        @click.self="sitePickerOpen = false"
      >
        <div
          class="w-full max-w-md rounded-t-3xl sm:rounded-3xl border-t sm:border p-4 space-y-3 shadow-2xl max-h-[82vh] flex flex-col"
          :class="theme === 'light'
            ? 'bg-white border-slate-300 text-slate-900'
            : 'bg-[#18191d] border-zinc-800 text-zinc-100'"
        >
          <div class="flex items-center justify-between gap-2">
            <h3 class="font-extrabold text-[17px]">Выбор площадки ({{ (state.sites || []).length }})</h3>
            <button
              type="button"
              @click="sitePickerOpen = false"
              class="w-8 h-8 rounded-full border flex items-center justify-center text-xs font-bold"
              :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
            >
              ✕
            </button>
          </div>

          <div class="flex items-center gap-2">
            <input
              v-model="sitePickerQuery"
              type="text"
              placeholder="Поиск по названию или пулу..."
              class="flex-1 px-3 py-2 rounded-xl border text-[14px]"
              :class="theme === 'light'
                ? 'bg-slate-50 border-slate-300 text-slate-900 placeholder:text-slate-500'
                : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder:text-zinc-500'"
            />
            <button
              type="button"
              @click="sitePickerOnlyProblems = !sitePickerOnlyProblems"
              class="px-3 py-2 rounded-xl border text-[12px] font-extrabold whitespace-nowrap transition"
              :class="sitePickerOnlyProblems
                ? (theme === 'light' ? 'bg-red-50 border-red-400 text-red-700' : 'bg-red-500/15 border-red-500/40 text-red-400')
                : (theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-300')"
            >
              Сбои ({{ problemSites.length }})
            </button>
          </div>

          <div class="overflow-y-auto space-y-1.5 pr-0.5 flex-1">
            <button
              type="button"
              @click="selectSiteFromPicker('all')"
              class="w-full px-3 py-2.5 rounded-xl border flex items-center justify-between text-left transition"
              :class="selectedSiteId === 'all'
                ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
                : (theme === 'light' ? 'bg-slate-50 border-slate-300 hover:bg-slate-100 text-slate-900' : 'bg-[#121316] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
            >
              <span class="font-extrabold text-[14px]">Все площадки</span>
              <span class="text-[13px] font-mono font-semibold" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">{{ state.active_count }}/{{ state.total_count }} • {{ totalPH }} PH/s</span>
            </button>

            <button
              v-for="s in filteredPickerSites"
              :key="s.id"
              type="button"
              @click="selectSiteFromPicker(s.id)"
              class="w-full px-3 py-2.5 rounded-xl border flex items-center justify-between gap-2 text-left transition"
              :class="selectedSiteId === s.id
                ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500' : 'bg-emerald-500/15 border-emerald-500')
                : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50' : 'bg-[#121316] border-zinc-800 hover:bg-zinc-800/70')"
            >
              <div class="min-w-0">
                <div class="flex items-center gap-1.5 min-w-0">
                  <span
                    class="w-2 h-2 rounded-full shrink-0"
                    :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.alarm_count > 0 || s.offline_count > 0 ? 'bg-red-500' : 'bg-emerald-500'))"
                  />
                  <span class="font-extrabold text-[14px] truncate" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">{{ s.name }}</span>
                  <span
                    v-if="isSiteWhitelistActive(s)"
                    class="px-1.5 py-0.5 rounded border text-[10px] font-bold whitespace-nowrap shrink-0"
                    :class="theme === 'light'
                      ? 'bg-violet-100 border-violet-300 text-violet-800'
                      : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
                    :title="s.whitelist_detail || 'Включён режим белых списков'"
                  >
                    🛡 БС
                  </span>
                </div>
                <div
                  class="text-[12px] font-mono truncate mt-0.5 flex items-center gap-1.5"
                  :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'"
                >
                  <span
                    v-if="getSitePoolBadge(s)"
                    :class="getSitePoolBadge(s)?.warn
                      ? (theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold')
                      : (theme === 'light' ? 'text-cyan-700 font-semibold' : 'text-cyan-400')"
                  >
                    {{ getSitePoolBadge(s)?.text }}
                  </span>
                  <span
                    v-if="s.updated_unix && s.updated_unix > 0"
                    :class="isSiteStale(s)
                      ? (theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold')
                      : ''"
                  >
                    • {{ isSiteStale(s) ? `⚠ ${getSiteAgeLabel(s)}` : formatLocalTime(s.updated_unix) }}
                  </span>
                </div>
              </div>

              <div class="text-right shrink-0 font-mono">
                <div class="text-[14px] font-extrabold" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">{{ s.active_count }}/{{ s.total_count }}</div>
                <div class="text-[12px] font-semibold" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ s.total_ph.toFixed(1) }} PH/s</div>
              </div>
            </button>

            <div v-if="filteredPickerSites.length === 0" class="py-6 text-center text-sm" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              Площадки не найдены
            </div>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- Шторка / Drawer детальной телеметрии майнера -->
    <MinerDetailSheet
      :miner="inspectedMiner"
      :site-name="inspectedMinerSite"
      :theme="theme"
      :hot-temp="state.thresholds?.hot_temp_c"
      :can-prev="flatVisibleMiners.length > 1"
      :can-next="flatVisibleMiners.length > 1"
      :command-status="inspectedMiner ? (commandStatuses[inspectedMiner.ip] || null) : null"
      @close="inspectedMinerIP = null"
      @nav="handleNavMiner"
      @toggle-miner="handleToggleMiner"
      @restart-miner="handleRestartMiner"
      @remove-worker="handleRemoveWorker"
    />

    <!-- Модалка массовой смены пулов -->
    <PoolBatchModal
      v-if="poolModalOpen"
      :theme="theme"
      :targets="selectedMiners"
      @close="poolModalOpen = false"
      @apply="handleApplyBatchPools"
    />

    <!-- Модалка настроек плагина (JSON-схема) -->
    <PluginConfigModal
      :theme="theme"
      :plugin="editingPlugin"
      :sites="siteConfigs"
      @close="editingPlugin = null"
      @save="handleSavePluginConfig"
    />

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

<style scoped>
.no-scrollbar { scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>