<script setup lang="ts">
import { ref, shallowRef, computed, watch, onMounted, onUnmounted } from 'vue'
import { Events, Call } from '@wailsio/runtime'
import { FarmService } from '../bindings/asic-monitor/internal/service'
import { formatLocalTime } from './utils/time'
import { isSiteStale } from './composables/useSiteHelpers'
import AppHeader from './components/AppHeader.vue'
import BottomNav from './components/BottomNav.vue'
import FarmSummaryCard from './components/FarmSummaryCard.vue'
import SiteSelectorStrip from './components/SiteSelectorStrip.vue'
import CommandToast, { type CommandStatusEvent } from './components/CommandToast.vue'
import MinerFlatList from './components/MinerFlatList.vue'
import type { MinerView, ScanProgress } from './components/SiteAccordion.vue'
import SiteActionsBar from './components/SiteActionsBar.vue'
import SitePickerModal from './components/SitePickerModal.vue'
import SiteModal, { SiteConfig } from './components/SiteModal.vue'
import VPNModal, { VPNProfileConfig } from './components/VPNModal.vue'
import MinerDetailSheet from './components/MinerDetailSheet.vue'
import PluginConfigModal, { type PluginManifest } from './components/PluginConfigModal.vue'
import PoolBatchModal, { type BatchPoolPayload } from './components/PoolBatchModal.vue'
import SitesView from './components/SitesView.vue'
import LogsView from './components/LogsView.vue'
import SettingsView from './components/SettingsView.vue'
import type {
  MonitorThresholds, PushSettings, PollingSettings,
  VendorCredentials, DashboardState, UpdateCheckResult
} from './types/farm'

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
const sitePickerOpen = ref(false)
const inspectedMinerIP = ref<string | null>(null)
const inspectedMinerSite = ref<string>('')
const poolModalOpen = ref(false)

const plugins = ref<PluginManifest[]>([])
const editingPlugin = ref<PluginManifest | null>(null)
const hasPowerRelay = ref(false)
const relayBusy = ref(false)

const updateInfo = ref<UpdateCheckResult | null>(null)
const updateBannerDismissed = ref(false)
const checkingUpdate = ref(false)
const installingUpdate = ref(false)
const updateStatusMsg = ref('')
const updateErrorMsg = ref('')
const testPushMsg = ref('')

const commandStatuses = ref<Record<string, CommandStatusEvent>>({})
const cmdToast = ref<CommandStatusEvent | null>(null)
let cmdToastTimer: ReturnType<typeof setTimeout> | null = null

const state = shallowRef<DashboardState>({
  total_count: 0, active_count: 0, alarm_count: 0, offline_count: 0,
  hot_count: 0, paused_count: 0, active_vpns: 0, total_hash_th: 0,
  total_power_kw: 0, efficiency_j_th: 0, updated_at: '--:--:--',
  thresholds: { min_hashrate_th: 150, hot_temp_c: 60, alarm_temp_c: 62 },
  logs: [], sites: []
})

const thresholdsForm = ref<MonitorThresholds>({ min_hashrate_th: 150, hot_temp_c: 60, alarm_temp_c: 62 })
const pushForm = ref<PushSettings>({ enabled: true, offlineDelayMins: 5, cooldownMins: 15, notifyWhitelist: loadNotifyWhitelistPref() })
const pollingForm = ref<PollingSettings>({ poll_interval_sec: 30, scan_interval_mins: 5, duty_mode: false })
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
let lastResumeSyncAt = 0

const toggleTheme = () => {
  theme.value = theme.value === 'dark' ? 'light' : 'dark'
  localStorage.setItem('asic_theme', theme.value)
}

const totalPH = computed(() => ((state.value.total_hash_th || 0) / 1000).toFixed(2))
const selectedSite = computed(() =>
  selectedSiteId.value === 'all' ? null : (state.value.sites || []).find(s => s.id === selectedSiteId.value) || null
)
const visibleSites = computed(() => {
  const list = state.value.sites || []
  return selectedSiteId.value === 'all' ? list : list.filter(s => s.id === selectedSiteId.value)
})
const flatVisibleMiners = computed<MinerView[]>(() => visibleSites.value.flatMap(s => s.miners || []))
const inspectedMinerIndex = computed(() =>
  inspectedMinerIP.value ? flatVisibleMiners.value.findIndex(m => m.ip === inspectedMinerIP.value) : -1
)
const inspectedMiner = computed<MinerView | null>(() => {
  if (!inspectedMinerIP.value) return null
  for (const sg of state.value.sites || []) {
    const found = sg.miners.find(m => m.ip === inspectedMinerIP.value)
    if (found) return found
  }
  return null
})
const selectedMiners = computed<MinerView[]>(() => {
  if (selectedIPs.value.length === 0) return []
  const set = new Set(selectedIPs.value)
  return (state.value.sites || []).flatMap(sg => sg.miners.filter(m => set.has(m.ip)))
})
const hasStaleSites = computed(() => (state.value.sites || []).some(isSiteStale))
const lastUpdatedLocal = computed(() => {
  let maxUnix = 0
  for (const s of state.value.sites || []) {
    if (s.updated_unix && s.updated_unix > maxUnix) maxUnix = s.updated_unix
  }
  return maxUnix > 0 ? formatLocalTime(maxUnix) : (state.value.updated_at || '--:--:--')
})

const refreshPowerRelayAvailability = async (siteId: string) => {
  if (siteId === 'all') {
    hasPowerRelay.value = false
    return
  }
  try {
    hasPowerRelay.value = Boolean(
      await Call.ByName('asic-monitor/internal/service.FarmService.HasSitePowerRelay', siteId)
    )
  } catch {
    hasPowerRelay.value = false
  }
}

watch(selectedSiteId, (id) => refreshPowerRelayAvailability(id))

const handleSitePowerRelay = async (siteId: string, siteName: string, action: 'on' | 'off' | 'cycle') => {
  if (action === 'off' || action === 'cycle') {
    const label = action === 'off' ? 'ВЫКЛЮЧИТЬ питание' : 'ПЕРЕЗАГРУЗИТЬ по питанию'
    if (!confirm(`${label} всей площадки «${siteName}»?`)) return
    const typed = prompt(`Для подтверждения введите название площадки (${siteName}):`)
    if ((typed || '').trim() !== siteName.trim()) return
  } else if (!confirm(`Включить питание площадки «${siteName}»?`)) return

  relayBusy.value = true
  try {
    await Call.ByName('asic-monitor/internal/service.FarmService.ControlSitePowerRelay', siteId, action)
  } catch (err: any) {
    alert(err?.message || String(err))
  } finally {
    relayBusy.value = false
  }
}

const handleCommandStatus = (raw: any) => {
  const ev = (Array.isArray(raw) ? raw[0] : raw) as CommandStatusEvent | undefined
  if (!ev?.ip || !ev?.status) return
  commandStatuses.value = { ...commandStatuses.value, [ev.ip]: ev }
  cmdToast.value = ev
  if (cmdToastTimer) clearTimeout(cmdToastTimer)
  if (ev.status === 'ok' || ev.status === 'error') {
    cmdToastTimer = setTimeout(() => {
      if (cmdToast.value?.command_id === ev.command_id) cmdToast.value = null
      if (commandStatuses.value[ev.ip]?.command_id === ev.command_id) {
        const next = { ...commandStatuses.value }
        delete next[ev.ip]
        commandStatuses.value = next
      }
    }, ev.status === 'error' ? 7000 : 4000)
  }
}

const syncAndroidDutyService = (enabled: boolean) => {
  const wb = (window as any).wails
  if (!wb) return
  if (!enabled) {
    lastDutySummary = ''
    wb.stopForegroundService?.()
    return
  }
  if (typeof wb.startForegroundService !== 'function') return
  const title = `Дежурный: ${state.value.total_count} ASIC • ${totalPH.value} PH/s`
  const text = `Сбои: ${state.value.alarm_count} | Оффлайн: ${state.value.offline_count} • ${lastUpdatedLocal.value}`
  const key = `${title}|${text}`
  if (key === lastDutySummary) return
  lastDutySummary = key
  wb.startForegroundService(JSON.stringify({ title, text }))
}

const applyState = (raw: any) => {
  if (!raw || typeof raw !== 'object') return
  state.value = { ...state.value, ...raw, logs: Array.isArray(raw.logs) ? raw.logs : [], sites: Array.isArray(raw.sites) ? raw.sites : [] }
  if (pollingForm.value.duty_mode) syncAndroidDutyService(true)
}

const syncStateOnResume = async () => {
  if (document.visibilityState !== 'visible') return
  const now = Date.now()
  if (now - lastResumeSyncAt < 5000) return
  lastResumeSyncAt = now

  try {
    const fresh = await FarmService.GetDashboardState()
    applyState(fresh)

    const nowSec = Math.floor(now / 1000)
    const sites = state.value.sites || []
    const needsPoll = sites.some(s => isSiteStale(s) || !s.updated_unix || (nowSec - s.updated_unix) > 60)
    if (needsPoll) {
      await Call.ByName('asic-monitor/internal/service.FarmService.TriggerPollNow')
    }
  } catch (err) {
    console.warn('resume sync error:', err)
  }
}

const sendNativePush = (payload: any) => {
  const data = Array.isArray(payload) ? payload[0] : payload
  if (!data) return
  const jsonStr = typeof data === 'string' ? data : JSON.stringify(data)
  if ((window as any).wails?.postNotification) { (window as any).wails.postNotification(jsonStr); return }
  if (typeof Notification !== 'undefined') {
    const parsed = typeof data === 'string' ? (() => { try { return JSON.parse(data) } catch { return {} } })() : data
    if (Notification.permission === 'granted') new Notification(parsed.title || 'ASIC Monitor', { body: parsed.body || '' })
    else if (Notification.permission !== 'denied') {
      Notification.requestPermission().then(p => { if (p === 'granted') new Notification(parsed.title || 'ASIC Monitor', { body: parsed.body || '' }) })
    }
  }
}

const checkUpdates = async (silent = true) => {
  if (checkingUpdate.value || installingUpdate.value) return
  checkingUpdate.value = true
  if (!silent) { updateErrorMsg.value = ''; updateStatusMsg.value = '' }
  try {
    const res = await Call.ByName('asic-monitor/internal/service.FarmService.CheckForUpdate') as UpdateCheckResult
    if (res) {
      updateInfo.value = res
      if (res.has_update) updateBannerDismissed.value = false
      else if (!silent) updateStatusMsg.value = `Установлена актуальная версия (v${res.current_version})`
    }
  } catch (err: any) {
    if (!silent) updateErrorMsg.value = err?.message || String(err) || 'Не удалось проверить обновления'
  } finally { checkingUpdate.value = false }
}

const installUpdateNow = async () => {
  if (installingUpdate.value) return
  installingUpdate.value = true; updateErrorMsg.value = ''; updateStatusMsg.value = 'Скачивание обновления...'
  try {
    updateStatusMsg.value = (await Call.ByName('asic-monitor/internal/service.FarmService.DownloadAndInstallUpdate') as string) || 'Запуск установки...'
  } catch (err: any) {
    updateErrorMsg.value = err?.message || String(err) || 'Ошибка установки обновления'; updateStatusMsg.value = ''
  } finally { installingUpdate.value = false }
}

const handleTestPush = async () => {
  try {
    sendNativePush({ title: '🔴 ПРОБЛЕМА: TEST-ASIC.01 (Тест)', body: 'ОФФЛАЙН (нет связи с 192.168.1.254) • IP: 192.168.1.254', color: '#DC2626' })
    setTimeout(() => sendNativePush({ title: '🟢 ВОССТАНОВЛЕН: TEST-ASIC.01 (Тест)', body: 'В сети • 110 TH/s • 54.5°C • IP: 192.168.1.254', color: '#16A34A' }), 3000)
    testPushMsg.value = (await Call.ByName('asic-monitor/internal/service.FarmService.TestPushNotifications') as string) || 'Тест отправлен'
    setTimeout(() => (testPushMsg.value = ''), 5000)
  } catch (err: any) { testPushMsg.value = err?.message || String(err) }
}

const loadPlugins = async () => {
  try {
    const res = await FarmService.ListPlugins()
    plugins.value = Array.isArray(res) ? (res as unknown as PluginManifest[]) : []
  } catch (err) { console.error('loadPlugins error:', err) }
}
const handleTogglePlugin = async (id: string, enabled: boolean) => {
  try { await FarmService.SetPluginEnabled(id, enabled); await loadPlugins(); await refreshPowerRelayAvailability(selectedSiteId.value) }
  catch (err) { console.error('SetPluginEnabled error:', err) }
}
const handleConfigurePlugin = (id: string) => { editingPlugin.value = plugins.value.find(p => p.id === id) || null }
const handleSavePluginConfig = async (id: string, cfg: Record<string, any>) => {
  try { await FarmService.SavePluginConfig(id, cfg); await loadPlugins(); await refreshPowerRelayAvailability(selectedSiteId.value) }
  catch (err) { console.error('SavePluginConfig error:', err) }
}

watch(activeTab, (tab) => { if (tab === 'settings') loadPlugins() })

const loadInitial = async () => {
  try {
    const initial = await FarmService.GetDashboardState()
    applyState(initial)
    if (initial?.thresholds) thresholdsForm.value = { ...initial.thresholds }
    try {
      const ps = await Call.ByName('asic-monitor/internal/service.FarmService.GetPushSettings') as PushSettings
      if (ps) pushForm.value = { enabled: ps.enabled ?? true, offlineDelayMins: ps.offlineDelayMins ?? 5, cooldownMins: ps.cooldownMins || 15, notifyWhitelist: loadNotifyWhitelistPref() }
    } catch {}
    try {
      const pollCfg = await Call.ByName('asic-monitor/internal/service.FarmService.GetPollingSettings') as PollingSettings
      if (pollCfg) { pollingForm.value = { poll_interval_sec: pollCfg.poll_interval_sec || 30, scan_interval_mins: pollCfg.scan_interval_mins ?? 5, duty_mode: Boolean(pollCfg.duty_mode) }; syncAndroidDutyService(pollingForm.value.duty_mode) }
    } catch {}
    try {
      const vc = await Call.ByName('asic-monitor/internal/service.FarmService.GetVendorCredentials') as VendorCredentials
      if (vc) vendorCredsForm.value = {
        bitmain: { user: vc.bitmain?.user ?? 'root', pass: vc.bitmain?.pass ?? 'root' },
        whatsminer: { user: vc.whatsminer?.user ?? 'super', pass: vc.whatsminer?.pass ?? 'super' },
        vnish: { user: vc.vnish?.user ?? 'admin', pass: vc.vnish?.pass ?? 'admin' }
      }
    } catch {}
    const sites = await FarmService.GetSites()
    siteConfigs.value = Array.isArray(sites) ? (sites as any) : []
    const vpns = await FarmService.GetVPNProfiles()
    vpnProfiles.value = Array.isArray(vpns) ? vpns : []
    await loadPlugins()
    await refreshPowerRelayAvailability(selectedSiteId.value)
  } catch (err) { console.error('Ошибка загрузки:', err) }
}

onMounted(async () => {
  await loadInitial()
  unsubState = Events.On('farm:state', (ev: any) => applyState(ev?.data !== undefined ? ev.data : ev))
  unsubBatch = Events.On('farm:batch_progress', (ev: any) => { const p = ev?.data !== undefined ? ev.data : ev; if (p) batchProgress.value = p.current >= p.total ? null : p })
  unsubScan = Events.On('farm:scan_progress', (ev: any) => { const sp = ev?.data !== undefined ? ev.data : ev; if (sp) scanProgress.value = sp.active ? sp : null })
  unsubUpdate = Events.On('app:update_progress', (ev: any) => {
    const up = ev?.data !== undefined ? ev.data : ev; if (!up) return
    if (up.status === 'downloading') updateStatusMsg.value = `Скачивание v${up.version}...`
    else if (up.status === 'installing') { updateStatusMsg.value = `Установка v${up.version}...`; if (up.path && (window as any).wails?.installApk) (window as any).wails.installApk(up.path) }
  })
  unsubPush = Events.On('app:push_notification', (ev: any) => sendNativePush(ev?.data !== undefined ? ev.data : ev))
  unsubCmdStatus = Events.On('farm:command_status', (ev: any) => handleCommandStatus(ev?.data !== undefined ? ev.data : ev))

  document.addEventListener('visibilitychange', syncStateOnResume)
  window.addEventListener('focus', syncStateOnResume)
  window.addEventListener('pageshow', syncStateOnResume)
  window.addEventListener('online', syncStateOnResume)

  startupUpdateTimer = setTimeout(() => checkUpdates(true), 3000)
  periodicUpdateTimer = setInterval(() => checkUpdates(true), 6 * 60 * 60 * 1000)
})

onUnmounted(() => {
  if (startupUpdateTimer) clearTimeout(startupUpdateTimer)
  if (periodicUpdateTimer) clearInterval(periodicUpdateTimer)
  if (cmdToastTimer) clearTimeout(cmdToastTimer)
  document.removeEventListener('visibilitychange', syncStateOnResume)
  window.removeEventListener('focus', syncStateOnResume)
  window.removeEventListener('pageshow', syncStateOnResume)
  window.removeEventListener('online', syncStateOnResume)
  unsubState?.(); unsubBatch?.(); unsubScan?.(); unsubUpdate?.(); unsubPush?.(); unsubCmdStatus?.()
})

const handleRefreshAll = async () => {
  if (refreshingAll.value) return
  refreshingAll.value = true
  try {
    for (const s of state.value.sites || []) await FarmService.RescanSite(s.id)
    applyState(await FarmService.GetDashboardState())
  } catch (err) { console.error(err) } finally { setTimeout(() => { refreshingAll.value = false }, 800) }
}
const openMinerDetail = (m: MinerView, siteName?: string) => { inspectedMinerIP.value = m.ip; inspectedMinerSite.value = siteName || '' }
const handleNavMiner = (delta: -1 | 1) => {
  const list = flatVisibleMiners.value, idx = inspectedMinerIndex.value
  if (idx === -1 || list.length === 0) return
  const next = list[(idx + delta + list.length) % list.length]
  if (!next) return
  inspectedMinerIP.value = next.ip
  inspectedMinerSite.value = (state.value.sites || []).find(s => s.id === next.site_id)?.name || ''
}
const handleReconnectVPN = async () => {
  if (reconnectingVPN.value) return
  reconnectingVPN.value = true
  try { await Call.ByName('asic-monitor/internal/service.FarmService.ReconnectVPN') } finally { setTimeout(() => { reconnectingVPN.value = false }, 1200) }
}
const handleRemoveWorker = async (siteId: string, worker: string) => {
  if (!confirm(`Удалить оффлайн-воркер «${worker}» из реестра мониторинга?`)) return
  await Call.ByName('asic-monitor/internal/service.FarmService.RemoveWorker', siteId, worker)
}
const toggleSelectIP = (ip: string) => {
  const idx = selectedIPs.value.indexOf(ip)
  if (idx !== -1) selectedIPs.value.splice(idx, 1); else selectedIPs.value.push(ip)
}
const selectSiteAll = (ips: string[]) => {
  const all = ips.length > 0 && ips.every(ip => selectedIPs.value.includes(ip))
  selectedIPs.value = all ? selectedIPs.value.filter(ip => !ips.includes(ip)) : Array.from(new Set([...selectedIPs.value, ...ips]))
}
const runSelectedBatch = async (action: 'resume' | 'pause' | 'restart') => {
  if (selectedIPs.value.length === 0) return
  const labels = { resume: 'Запустить', pause: 'Остановить', restart: 'Перезагрузить' }
  if (!confirm(`${labels[action]} выбранные устройства (${selectedIPs.value.length} шт.)?`)) return
  const ips = [...selectedIPs.value]; selectedIPs.value = []
  await FarmService.BatchActionByIPs(ips, action, 2)
}
const handleApplyBatchPools = async (payload: BatchPoolPayload) => {
  poolModalOpen.value = false; selectedIPs.value = []
  try { await Call.ByName('asic-monitor/internal/service.FarmService.BatchUpdatePools', payload); applyState(await FarmService.GetDashboardState()) }
  catch (err) { console.error(err) }
}
const handleToggleMiner = async (m: MinerView) => {
  if (!confirm(`${m.is_mining ? 'Остановить майнинг' : 'Запустить'} ${m.worker} (${m.ip})?`)) return
  await FarmService.ControlMiner(m.ip, m.is_mining ? 'pause' : 'resume')
}
const handleRestartMiner = async (m: MinerView) => {
  if (!confirm(`Перезагрузить майнер ${m.worker} (${m.ip})?`)) return
  await FarmService.ControlMiner(m.ip, 'restart')
}
const handleRescanSite = async (siteId: string) => {
  if (refreshingSiteId.value === siteId) return
  refreshingSiteId.value = siteId
  try { await FarmService.RescanSite(siteId); applyState(await FarmService.GetDashboardState()) }
  finally { setTimeout(() => { if (refreshingSiteId.value === siteId) refreshingSiteId.value = null }, 800) }
}
const handleSiteBatchAction = async (siteId: string, siteName: string, action: 'resume' | 'pause') => {
  if (!confirm(`${action === 'resume' ? 'Запустить' : 'Остановить'} все устройства на площадке «${siteName}»?`)) return
  await FarmService.SmoothBatchAction(siteId, action, 3)
}
const saveThresholds = async (val: MonitorThresholds) => { thresholdsForm.value = { ...val }; await FarmService.SaveThresholds(val) }
const saveVendorCredentials = async (val: VendorCredentials) => {
  vendorCredsForm.value = JSON.parse(JSON.stringify(val))
  await Call.ByName('asic-monitor/internal/service.FarmService.SaveVendorCredentials', val)
}
const savePollingSettings = async (val: PollingSettings) => {
  pollingForm.value = { ...val }
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePollingSettings', val)
  lastDutySummary = ''; syncAndroidDutyService(val.duty_mode)
}
const savePushSettings = async (val: PushSettings) => {
  const notifyWL = val.notifyWhitelist ?? true
  localStorage.setItem(WL_NOTIFY_STORAGE_KEY, String(notifyWL))
  pushForm.value = { enabled: val.enabled, offlineDelayMins: val.offlineDelayMins, cooldownMins: val.cooldownMins, notifyWhitelist: notifyWL }
  await Call.ByName('asic-monitor/internal/service.FarmService.SavePushSettings', { enabled: val.enabled, offlineDelayMins: val.offlineDelayMins, cooldownMins: val.cooldownMins })
}
const openAddVPN = () => { editingVPN.value = null; vpnModalOpen.value = true }
const openEditVPN = (vp: VPNProfileConfig) => { editingVPN.value = vp; vpnModalOpen.value = true }
const handleSaveVPN = async (saved: VPNProfileConfig) => {
  const list = [...vpnProfiles.value], idx = list.findIndex(v => v.id === saved.id)
  if (idx !== -1) list[idx] = saved; else list.push(saved)
  await FarmService.SaveVPNProfiles(list); vpnProfiles.value = list; vpnModalOpen.value = false
  applyState(await FarmService.GetDashboardState())
}
const deleteVPN = async (id: string) => {
  if (!confirm('Удалить этот VPN-туннель?')) return
  const list = vpnProfiles.value.filter(v => v.id !== id)
  await FarmService.SaveVPNProfiles(list); vpnProfiles.value = list
  applyState(await FarmService.GetDashboardState())
}
const openAddSite = () => { editingSite.value = null; siteModalOpen.value = true }
const openEditSite = (sc: SiteConfig) => { editingSite.value = sc; siteModalOpen.value = true }
const handleSaveSite = async (saved: SiteConfig) => {
  const list = [...siteConfigs.value], idx = list.findIndex(s => s.id === saved.id)
  if (idx !== -1) list[idx] = saved; else list.push(saved)
  await FarmService.SaveSites(list as any); siteConfigs.value = list; siteModalOpen.value = false
  applyState(await FarmService.GetDashboardState())
}
const deleteSite = async (id: string) => {
  if (!confirm('Удалить площадку из мониторинга?')) return
  const list = siteConfigs.value.filter(s => s.id !== id)
  await FarmService.SaveSites(list as any); siteConfigs.value = list
  if (selectedSiteId.value === id) selectedSiteId.value = 'all'
  applyState(await FarmService.GetDashboardState())
}
</script>

<template>
  <div class="min-h-screen flex flex-col pb-24 select-none transition-colors text-[15px]" :class="theme === 'light' ? 'bg-[#f4f6f9] text-slate-900' : 'bg-[#121316] text-zinc-100'">
    <AppHeader
      :theme="theme"
      :version="updateInfo?.current_version || '3.0.0'"
      :active-vpns="state.active_vpns"
      :has-vpn-profiles="vpnProfiles.length > 0"
      :reconnecting-vpn="reconnectingVPN"
      @open-sites="activeTab = 'sites'"
      @reconnect-vpn="handleReconnectVPN"
      @toggle-theme="toggleTheme"
    />

    <!-- Баннер OTA-обновления -->
    <div v-if="updateInfo?.has_update && !updateBannerDismissed" class="w-full max-w-3xl mx-auto px-3.5 pb-2.5">
      <div
        @click="installUpdateNow" role="button" tabindex="0"
        class="rounded-2xl border-2 px-4 py-3 flex items-center justify-between gap-3 cursor-pointer transition shadow-sm"
        :class="theme === 'light' ? 'bg-sky-50 hover:bg-sky-100/90 border-sky-400 text-sky-950' : 'bg-sky-950/60 hover:bg-sky-900/60 border-sky-500/60 text-sky-100'"
      >
        <div class="min-w-0">
          <div class="font-extrabold text-[15px] leading-tight truncate">
            {{ installingUpdate ? (updateStatusMsg || 'Загрузка обновления...') : `Доступна новая версия v${updateInfo.latest_version}` }}
          </div>
          <div class="text-xs mt-0.5 truncate" :class="theme === 'light' ? 'text-sky-900' : 'opacity-80'">
            <span v-if="updateErrorMsg" class="text-red-500 font-bold">{{ updateErrorMsg }}</span>
            <span v-else>Нажмите, чтобы скачать и установить{{ updateInfo.asset_size_mb ? ` (${updateInfo.asset_size_mb.toFixed(1)} МБ)` : '' }}</span>
          </div>
        </div>
        <div class="flex items-center gap-1.5 shrink-0">
          <span class="px-3 py-1.5 rounded-xl bg-sky-600 text-white text-xs font-extrabold">{{ installingUpdate ? '...' : 'Обновить' }}</span>
          <button type="button" @click.stop="updateBannerDismissed = true" class="w-7 h-7 rounded-lg flex items-center justify-center opacity-60 hover:opacity-100 text-xs font-bold">✕</button>
        </div>
      </div>
    </div>

    <main v-if="activeTab === 'farm'" class="flex-1 w-full max-w-3xl mx-auto px-3.5 space-y-3">
      <FarmSummaryCard
        :theme="theme"
        :total-count="state.total_count"
        :total-p-h="totalPH"
        :total-power-kw="state.total_power_kw"
        :alarm-count="state.alarm_count"
        :offline-count="state.offline_count"
        :hot-count="state.hot_count"
        :paused-count="state.paused_count"
        :last-updated-local="lastUpdatedLocal"
        :has-stale-sites="hasStaleSites"
        :refreshing-all="refreshingAll"
        :disable-refresh="(state.sites || []).length === 0"
        :batch-progress="batchProgress"
        :scan-progress="scanProgress"
        @refresh-all="handleRefreshAll"
      />

      <SiteSelectorStrip
        :sites="state.sites || []"
        :selected-site-id="selectedSiteId"
        :active-count="state.active_count"
        :total-count="state.total_count"
        :total-p-h="totalPH"
        :theme="theme"
        @select="(id) => (selectedSiteId = id)"
        @open-picker="sitePickerOpen = true"
      />

      <section class="space-y-2">
        <div v-if="state.total_count > 0" class="relative">
          <input
            v-model="searchQuery" type="text" placeholder="Поиск по воркеру, IP или модели..."
            class="w-full px-3.5 py-2.5 rounded-xl border text-[14px] font-medium"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900 placeholder:text-slate-500' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100 placeholder:text-zinc-500'"
          />
          <button v-if="searchQuery" type="button" @click="searchQuery = ''" class="absolute right-2.5 top-1/2 -translate-y-1/2 text-sm opacity-60 hover:opacity-100 px-1">✕</button>
        </div>
        <div class="flex items-center gap-2 overflow-x-auto pb-0.5 no-scrollbar">
          <button @click="filter = 'all'" class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition" :class="filter === 'all' ? (theme === 'light' ? 'bg-emerald-50 text-emerald-900 border-emerald-500' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500') : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')">Все ({{ state.total_count }})</button>
          <button @click="filter = 'offline'" class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition" :class="filter === 'offline' ? (theme === 'light' ? 'bg-red-100 text-red-900 border-red-500' : 'bg-red-500/25 text-red-200 border-red-500') : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')">Оффлайн ({{ state.offline_count }})</button>
          <button @click="filter = 'alarm'" class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition" :class="filter === 'alarm' ? (theme === 'light' ? 'bg-red-50 text-red-800 border-red-400' : 'bg-red-500/20 text-red-300 border-red-500') : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')">Сбои ({{ state.alarm_count }})</button>
          <button @click="filter = 'hot'" class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition" :class="filter === 'hot' ? (theme === 'light' ? 'bg-amber-100 text-amber-950 border-amber-500' : 'bg-amber-500/25 text-amber-200 border-amber-500') : (theme === 'light' ? 'bg-amber-50 text-amber-950 border-amber-300' : 'bg-[#1a1b1e] text-amber-300 border-zinc-800')">Горячие ≥{{ state.thresholds?.hot_temp_c || 60 }}° ({{ state.hot_count }})</button>
          <button @click="filter = 'paused'" class="px-3.5 py-2 rounded-full border text-[13px] font-extrabold whitespace-nowrap transition" :class="filter === 'paused' ? (theme === 'light' ? 'bg-slate-200 text-slate-900 border-slate-500' : 'bg-zinc-700 text-white border-zinc-500') : (theme === 'light' ? 'bg-white text-slate-800 border-slate-300' : 'bg-[#1a1b1e] text-zinc-300 border-zinc-800')">Пауза ({{ state.paused_count }})</button>
        </div>
      </section>

      <SiteActionsBar
        v-if="selectedSite" :site="selectedSite" :theme="theme"
        :refreshing="refreshingSiteId === selectedSite.id"
        :has-power-relay="hasPowerRelay" :relay-busy="relayBusy"
        @rescan="handleRescanSite" @batch="handleSiteBatchAction" @power-relay="handleSitePowerRelay"
      />

      <div v-if="!state.sites || state.sites.length === 0" class="rounded-2xl border border-dashed p-8 text-center space-y-3" :class="theme === 'light' ? 'border-slate-300 bg-white' : 'border-zinc-800 bg-[#1a1b1e]'">
        <div class="text-base font-bold">Площадки ещё не добавлены</div>
        <p class="text-[14px]" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">Добавьте подсеть ASIC или настройте WireGuard VPN во вкладке «Площадки»</p>
        <div class="flex justify-center gap-2.5">
          <button @click="openAddVPN" class="px-4 py-2.5 rounded-xl border text-[13px] font-bold" :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-100'">+ VPN</button>
          <button @click="openAddSite" class="px-4 py-2.5 rounded-xl bg-emerald-600 text-white text-[13px] font-bold">+ Площадка</button>
        </div>
      </div>

      <MinerFlatList
        v-else :sites="state.sites || []" :selected-site-id="selectedSiteId" :filter="filter"
        :search-query="searchQuery" :theme="theme" :selected-i-ps="selectedIPs"
        @toggle-select="toggleSelectIP" @select-all="selectSiteAll"
        @inspect-miner="(m: MinerView, siteName: string) => openMinerDetail(m, siteName)"
      />
    </main>

    <SitesView v-else-if="activeTab === 'sites'" :theme="theme" :vpn-profiles="vpnProfiles" :site-configs="siteConfigs" @add-vpn="openAddVPN" @edit-vpn="openEditVPN" @delete-vpn="deleteVPN" @add-site="openAddSite" @edit-site="openEditSite" @delete-site="deleteSite" @rescan-site="(id) => { handleRescanSite(id); activeTab = 'farm' }" />
    <LogsView v-else-if="activeTab === 'logs'" :theme="theme" :logs="state.logs" />
    <SettingsView
      v-else :theme="theme" :thresholds="thresholdsForm" :vendor-creds="vendorCredsForm"
      :polling="pollingForm" :push="pushForm" :update-info="updateInfo"
      :checking-update="checkingUpdate" :installing-update="installingUpdate"
      :update-status-msg="updateStatusMsg" :update-error-msg="updateErrorMsg"
      :test-push-msg="testPushMsg" :plugins="plugins"
      @save-thresholds="saveThresholds" @save-vendor-creds="saveVendorCredentials"
      @save-polling="savePollingSettings" @save-push="savePushSettings"
      @test-push="handleTestPush" @check-updates="checkUpdates(false)"
      @install-update="installUpdateNow" @toggle-plugin="handleTogglePlugin"
      @configure-plugin="handleConfigurePlugin" @config-imported="loadInitial()"
    />

    <CommandToast
      :toast="cmdToast" :theme="theme"
      :offset-class="selectedIPs.length > 0 && activeTab === 'farm' ? 'bottom-[7.5rem]' : 'bottom-16'"
      @close="cmdToast = null"
    />

    <div v-if="selectedIPs.length > 0 && activeTab === 'farm'" class="fixed bottom-16 inset-x-3 z-30 max-w-3xl mx-auto rounded-2xl border px-3.5 py-2.5 shadow-xl flex items-center justify-between gap-2" :class="theme === 'light' ? 'bg-white/95 border-slate-300 backdrop-blur-xs' : 'bg-[#1e2025]/95 border-zinc-700 backdrop-blur-xs'">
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

    <BottomNav v-model:active-tab="activeTab" :theme="theme" :has-update="updateInfo?.has_update" />

    <SitePickerModal :open="sitePickerOpen" :sites="state.sites || []" :selected-site-id="selectedSiteId" :active-count="state.active_count" :total-count="state.total_count" :total-p-h="totalPH" :theme="theme" @close="sitePickerOpen = false" @select="(id) => (selectedSiteId = id)" />
    <MinerDetailSheet :miner="inspectedMiner" :site-name="inspectedMinerSite" :theme="theme" :hot-temp="state.thresholds?.hot_temp_c" :can-prev="flatVisibleMiners.length > 1" :can-next="flatVisibleMiners.length > 1" :command-status="inspectedMiner ? (commandStatuses[inspectedMiner.ip] || null) : null" @close="inspectedMinerIP = null" @nav="handleNavMiner" @toggle-miner="handleToggleMiner" @restart-miner="handleRestartMiner" @remove-worker="handleRemoveWorker" />
    <PoolBatchModal v-if="poolModalOpen" :theme="theme" :targets="selectedMiners" @close="poolModalOpen = false" @apply="handleApplyBatchPools" />
    <PluginConfigModal :theme="theme" :plugin="editingPlugin" :sites="siteConfigs" @close="editingPlugin = null" @save="handleSavePluginConfig" />
    <SiteModal v-if="siteModalOpen" :site="editingSite" :vpn-profiles="vpnProfiles" :theme="theme" @close="siteModalOpen = false" @save="handleSaveSite" />
    <VPNModal v-if="vpnModalOpen" :profile="editingVPN" :theme="theme" @close="vpnModalOpen = false" @save="handleSaveVPN" />
  </div>
</template>

<style scoped>
.no-scrollbar { scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>