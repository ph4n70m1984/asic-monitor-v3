<script setup lang="ts">
import { ref, computed } from 'vue'
import { formatLocalTime, formatLastSeen } from '../utils/time'

export interface MinerView {
  ip: string
  site_id: string
  worker: string
  model: string
  make: string
  firmware: string
  api_version: string
  mac: string
  hashrate_th: number
  min_chip_temp: number
  max_chip_temp: number
  power_w: number
  fan_rpms: number[]
  active_boards: number
  total_boards: number
  board_statuses: boolean[]
  uptime_sec: number
  last_seen_unix: number
  is_mining: boolean
  is_alarm: boolean
  is_hot: boolean
  online: boolean
  last_error?: string
  pool_url?: string
  stratum_url?: string
}

export interface SiteGroupView {
  id: string
  name: string
  vpn_label: string
  vpn_ip: string
  cidr: string
  vpn_connected: boolean
  use_vpn: boolean
  updated_unix?: number
  is_stale?: boolean
  stale_reason?: string
  total_count: number
  active_count: number
  alarm_count: number
  offline_count: number
  hot_count: number
  paused_count: number
  total_kw: number
  total_ph: number
  miners: MinerView[]
}

export interface ScanProgress {
  site_id: string
  site_name: string
  done: number
  total: number
  found: number
  percent: number
  active: boolean
}

const props = defineProps<{
  site: SiteGroupView
  filter: 'all' | 'alarm' | 'offline' | 'hot' | 'paused'
  searchQuery?: string
  density: 'normal' | 'compact'
  theme: 'dark' | 'light'
  selectedIPs: string[]
  defaultExpanded?: boolean
  scanProgress?: ScanProgress | null
  hotTemp?: number
}>()

const emit = defineEmits<{
  (e: 'toggle-miner', miner: MinerView): void
  (e: 'restart-miner', miner: MinerView): void
  (e: 'rescan-site', siteId: string): void
  (e: 'site-batch-action', siteId: string, siteName: string, action: 'resume' | 'pause'): void
  (e: 'remove-worker', siteId: string, worker: string): void
  (e: 'toggle-select', ip: string): void
  (e: 'select-site-all', ips: string[]): void
  (e: 'inspect-miner', miner: MinerView): void
}>()

const expanded = ref(props.defaultExpanded ?? true)
const showAllInCompact = ref(false)

const isAgentSite = computed(() => props.site.vpn_label === 'Агент' || (!props.site.use_vpn && !props.site.cidr))

const isStale = computed(() => {
  if (!isAgentSite.value) return false
  if (props.site.is_stale) return true
  if (!props.site.updated_unix || props.site.updated_unix <= 0) return false
  const diffSec = Math.floor(Date.now() / 1000) - props.site.updated_unix
  return diffSec > 180
})

const staleAgeText = computed(() => {
  if (!props.site.updated_unix || props.site.updated_unix <= 0) {
    return props.site.stale_reason || 'нет данных'
  }
  return formatLastSeen(props.site.updated_unix)
})

const filteredMiners = computed(() => {
  let list = props.site.miners || []
  switch (props.filter) {
    case 'alarm':
      list = list.filter(m => m.is_alarm)
      break
    case 'offline':
      list = list.filter(m => !m.online)
      break
    case 'hot':
      list = list.filter(m => m.online && m.is_hot)
      break
    case 'paused':
      list = list.filter(m => m.online && !m.is_mining)
      break
  }
  const q = (props.searchQuery || '').trim().toLowerCase()
  if (q) {
    list = list.filter(m =>
      m.ip.toLowerCase().includes(q) ||
      m.worker.toLowerCase().includes(q) ||
      (m.make || '').toLowerCase().includes(q) ||
      (m.model || '').toLowerCase().includes(q) ||
      (m.firmware || '').toLowerCase().includes(q) ||
      (m.pool_url || m.stratum_url || '').toLowerCase().includes(q)
    )
  }
  return list
})

const visibleMiners = computed(() => {
  if (props.density === 'compact' && !showAllInCompact.value && !props.searchQuery && props.filter === 'all') {
    return filteredMiners.value.slice(0, 8)
  }
  return filteredMiners.value
})

const hiddenCount = computed(() => Math.max(0, filteredMiners.value.length - visibleMiners.value.length))
const isScanning = computed(() => props.scanProgress?.active && props.scanProgress?.site_id === props.site.id)

const formatPoolHost = (rawUrl?: string): string => {
  if (!rawUrl) return ''
  let s = rawUrl.trim()
  if (!s) return ''
  s = s.replace(/^[a-zA-Z0-9+.-]+:\/\//, '').split('/')[0].split(':')[0]
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s
  const parts = s.split('.').filter(Boolean)
  return parts.length >= 2 ? parts.slice(-2).join('.') : s
}

const cleanModelName = (raw: string): string => {
  let s = raw.trim()
  s = s.replace(/PlusPlus/gi, '++').replace(/Plus/gi, '+')
  s = s.replace(/V[A-Z]\d+$/i, '')
  s = s.replace(/([a-z0-9])(Pro|XP|Hydro)$/i, '$1 $2')
  return s.trim()
}

const getHardwareBadges = (m: MinerView): {
  brand: string
  modelLabel: string
  brandType: 'whatsminer' | 'antminer' | 'other'
  isVnish: boolean
} => {
  const makeRaw = (m.make || '').trim()
  const modelRaw = (m.model || '').trim()
  const fwRaw = (m.firmware || '').trim()

  const makeLow = makeRaw.toLowerCase()
  const modelLow = modelRaw.toLowerCase()
  const fwLow = fwRaw.toLowerCase()

  const isVnish = fwLow.includes('vnish') || modelLow.includes('vnish')
  const isWhatsminer = makeLow.includes('whatsminer') || makeLow.includes('microbt') || modelLow.includes('whatsminer') || /^m[2356]\d/i.test(modelRaw)
  const isAntminer = makeLow.includes('antminer') || makeLow.includes('bitmain') || modelLow.includes('antminer') || /^[st]\d{2}/i.test(modelRaw)

  let brand = ''
  let brandType: 'whatsminer' | 'antminer' | 'other' = 'other'
  if (isWhatsminer) {
    brand = 'WhatsMiner'
    brandType = 'whatsminer'
  } else if (isAntminer) {
    brand = 'Antminer'
    brandType = 'antminer'
  } else if (makeRaw) {
    brand = makeRaw
  }

  let model = modelRaw
  if (brand && model.toLowerCase().startsWith(brand.toLowerCase())) {
    model = model.slice(brand.length).trim()
  }
  model = cleanModelName(model)

  const modelParts: string[] = []
  if (model) modelParts.push(model)
  if (isVnish) {
    modelParts.push('Vnish')
  } else if (fwRaw && !fwLow.includes('stock') && fwRaw.toLowerCase() !== brand.toLowerCase()) {
    modelParts.push(fwRaw)
  }

  return {
    brand,
    modelLabel: modelParts.join(' • '),
    brandType,
    isVnish
  }
}
</script>

<template>
  <section
    class="rounded-2xl border overflow-hidden transition-colors shadow-xs"
    :class="isStale
      ? (theme === 'light' ? 'bg-white border-amber-300' : 'bg-[#1a1b1e] border-amber-500/40')
      : (theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800')"
  >
    <!-- Шапка карточки контейнера / площадки -->
    <div
      @click="expanded = !expanded"
      class="px-4 py-3.5 cursor-pointer transition select-none"
      :class="theme === 'light' ? 'bg-white hover:bg-slate-50/80' : 'bg-[#202226] hover:bg-[#26282d]'"
    >
      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-2 min-w-0">
          <span
            class="text-xs transition-transform shrink-0"
            :class="[expanded ? 'rotate-0' : '-rotate-90', theme === 'light' ? 'text-slate-600' : 'text-zinc-400']"
          >
            ▼
          </span>
          <span
            class="w-2.5 h-2.5 rounded-full shrink-0"
            :class="isStale
              ? 'bg-amber-500 animate-pulse'
              : (site.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500')"
          />
          <h3 class="font-extrabold text-[16px] truncate" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
            {{ site.name }}
            <span v-if="isAgentSite" class="font-bold text-sky-600 dark:text-sky-400"> — Агент</span>
            <span v-else-if="site.use_vpn && site.vpn_label" class="font-bold text-indigo-600 dark:text-indigo-400"> — {{ site.vpn_label }}</span>
            <span v-else-if="site.vpn_label" class="font-bold opacity-80"> — {{ site.vpn_label }}</span>
          </h3>
        </div>

        <div class="flex items-center gap-2 shrink-0">
          <!-- Бейдж Агент (API) -->
          <span
            v-if="isAgentSite"
            class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-bold border"
            :class="isStale
              ? (theme === 'light' ? 'bg-amber-50 text-amber-800 border-amber-300' : 'bg-amber-500/15 text-amber-300 border-amber-500/40')
              : (theme === 'light' ? 'bg-sky-50 text-sky-700 border-sky-200' : 'bg-sky-500/15 text-sky-300 border-sky-500/30')"
          >
            <svg class="w-3 h-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M12 2L2 7l10 5 10-5-10-5z"/>
              <path d="M2 17l10 5 10-5"/>
              <path d="M2 12l10 5 10-5"/>
            </svg>
            <span>{{ isStale ? 'Агент (нет связи)' : 'Агент (API)' }}</span>
          </span>

          <!-- Бейдж VPN -->
          <span
            v-else-if="site.use_vpn"
            class="inline-flex items-center gap-1 px-2.5 py-1 rounded-full text-xs font-bold border"
            :class="site.vpn_connected
              ? (theme === 'light' ? 'bg-indigo-50 text-indigo-700 border-indigo-200' : 'bg-indigo-500/15 text-indigo-300 border-indigo-500/30')
              : (theme === 'light' ? 'bg-red-50 text-red-700 border-red-300' : 'bg-red-500/15 text-red-300 border-red-500/30')"
          >
            <svg class="w-3 h-3" viewBox="0 0 24 24" fill="currentColor">
              <path d="M12 2a5 5 0 0 0-5 5v3H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8a2 2 0 0 0-2-2h-1V7a5 5 0 0 0-5-5zm3 8H9V7a3 3 0 1 1 6 0v3z"/>
            </svg>
            <span>{{ site.vpn_ip || site.vpn_label || 'VPN' }}</span>
          </span>

          <!-- Кнопка пересканировать -->
          <button
            type="button"
            :disabled="isScanning"
            @click.stop="emit('rescan-site', site.id)"
            class="w-8 h-8 rounded-full border flex items-center justify-center transition"
            :class="theme === 'light'
              ? 'bg-slate-50 hover:bg-slate-100 border-slate-200 text-slate-600'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300'"
            :title="isAgentSite ? 'Обновить данные с агента' : 'Пересканировать подсеть'"
          >
            <svg class="w-3.5 h-3.5" :class="{ 'animate-spin': isScanning }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>
        </div>
      </div>

      <!-- Подзаголовок карточки: количество ASIC • PH/s • CIDR или Агент (API) • локальное время -->
      <div class="mt-1.5 flex items-center justify-between gap-2 pl-4">
        <div class="text-[13px] font-medium truncate" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
          {{ site.total_count }} ASIC • {{ site.total_ph.toFixed(2) }} PH/s •
          <template v-if="isAgentSite">
            Агент (API)<span v-if="site.updated_unix && site.updated_unix > 0" class="font-mono" :class="isStale ? 'text-amber-500 font-bold' : ''">
              • {{ formatLocalTime(site.updated_unix) }}<template v-if="isStale"> (устарело: {{ staleAgeText }})</template>
            </span><span v-else-if="isStale" class="text-amber-500 font-bold"> • {{ staleAgeText }}</span>
          </template>
          <template v-else>{{ site.cidr }}</template>
        </div>

        <div class="flex items-center gap-1.5 shrink-0">
          <span
            v-if="site.offline_count > 0"
            class="px-2.5 py-0.5 rounded-full text-xs font-bold"
            :class="theme === 'light' ? 'bg-red-100 text-red-800' : 'bg-red-500/20 text-red-300'"
          >
            🔴 {{ site.offline_count }} оффлайн
          </span>

          <span
            v-if="site.hot_count > 0"
            class="px-2.5 py-0.5 rounded-full text-xs font-bold"
            :class="theme === 'light' ? 'bg-amber-100 text-amber-800' : 'bg-amber-500/20 text-amber-300'"
          >
            🔥 {{ site.hot_count }} горячих
          </span>
        </div>
      </div>
    </div>

    <!-- Прогрессбар сканирования -->
    <div
      v-if="isScanning && scanProgress"
      class="px-4 py-2 border-t space-y-1"
      :class="theme === 'light' ? 'bg-emerald-50/70 border-slate-100' : 'bg-[#16181b] border-zinc-800'"
    >
      <div class="flex justify-between text-xs font-mono" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
        <span>Сканирование: <b class="text-emerald-600">{{ scanProgress.percent }}%</b></span>
        <span class="text-emerald-600 font-bold">Найдено: {{ scanProgress.found }}</span>
      </div>
      <div class="w-full h-1.5 rounded-full overflow-hidden" :class="theme === 'light' ? 'bg-slate-200' : 'bg-zinc-800'">
        <div class="h-full bg-emerald-500 transition-all duration-150" :style="{ width: `${scanProgress.percent}%` }" />
      </div>
    </div>

    <!-- Содержимое аккордеона: групповые кнопки площадки + список ASIC -->
    <div
      v-show="expanded"
      class="border-t divide-y"
      :class="[
        isStale ? 'opacity-60' : '',
        theme === 'light' ? 'border-slate-100 divide-slate-100' : 'border-zinc-800 divide-zinc-800/80'
      ]"
    >
      <!-- Панель запуска/остановки для текущей площадки -->
      <div
        v-if="site.total_count > 0"
        class="px-3.5 py-2.5 grid grid-cols-2 gap-2"
        :class="theme === 'light' ? 'bg-slate-50/80' : 'bg-[#17181c]'"
      >
        <button
          type="button"
          @click.stop="emit('site-batch-action', site.id, site.name, 'resume')"
          class="py-2 px-3 rounded-xl bg-[#16a36b] hover:bg-[#138c5b] text-white font-extrabold text-[13px] transition flex items-center justify-center gap-1.5 truncate"
        >
          <span>▶ Запустить все {{ site.name }}</span>
        </button>

        <button
          type="button"
          @click.stop="emit('site-batch-action', site.id, site.name, 'pause')"
          class="py-2 px-3 rounded-xl bg-[#dc3535] hover:bg-[#c52b2b] text-white font-extrabold text-[13px] transition flex items-center justify-center gap-1.5 truncate"
        >
          <span>⏸ Остановить все {{ site.name }}</span>
        </button>
      </div>

      <div v-if="visibleMiners.length === 0" class="px-4 py-6 text-center text-sm" :class="theme === 'light' ? 'text-slate-400' : 'text-zinc-500'">
        Нет устройств по выбранному фильтру
      </div>

      <div
        v-for="m in visibleMiners"
        :key="`${m.site_id}-${m.worker}-${m.ip}`"
        @click="emit('inspect-miner', m)"
        class="px-3.5 py-2.5 flex items-center justify-between gap-2 transition cursor-pointer"
        :class="[
          !m.online
            ? (theme === 'light' ? 'bg-red-50/90 hover:bg-red-100/70' : 'bg-red-950/35 hover:bg-red-950/50')
            : m.is_alarm
              ? (theme === 'light' ? 'bg-red-50/60 hover:bg-red-100/50' : 'bg-red-950/20 hover:bg-red-950/35')
              : (theme === 'light' ? 'hover:bg-slate-50' : 'hover:bg-[#222429]')
        ]"
      >
        <!-- Иконка + Воркер / Стратум / Бренд и Модель -->
        <div class="flex items-start gap-2 min-w-0 flex-1">
          <svg
            class="w-4 h-4 shrink-0 self-start mt-0.5"
            :class="!m.online || m.is_alarm ? 'text-red-500' : (theme === 'light' ? 'text-slate-400' : 'text-zinc-500')"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="2"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M14.7 6.3a1 1 0 0 0 0 1.4l1.6 1.6a1 1 0 0 0 1.4 0l3.77-3.77a6 6 0 0 1-7.94 7.94l-6.91 6.91a2.12 2.12 0 0 1-3-3l6.91-6.91a6 6 0 0 1 7.94-7.94l-3.76 3.76z"/>
          </svg>

          <div class="min-w-0 flex-1 flex flex-col gap-1">
            <!-- 1. Строка: Имя воркера -->
            <div class="min-w-0">
              <span
                class="font-extrabold text-[15px] leading-tight block truncate"
                :title="`IP: ${m.ip} (нажмите для подробностей)`"
                :class="!m.online
                  ? (theme === 'light' ? 'text-red-800' : 'text-red-300')
                  : (theme === 'light' ? 'text-slate-900' : 'text-zinc-100')"
              >
                {{ m.worker || m.ip }}
              </span>
            </div>

            <!-- 2. Строка: Стратум (URL пула) -->
            <div v-if="m.pool_url || m.stratum_url" class="flex items-center min-w-0">
              <span
                class="inline-flex items-center gap-1 px-2 py-0.5 rounded-md border text-[11px] font-mono font-bold truncate max-w-[200px]"
                :class="theme === 'light'
                  ? 'bg-cyan-50 text-cyan-800 border-cyan-200'
                  : 'bg-cyan-500/15 text-cyan-300 border-cyan-500/30'"
                :title="m.pool_url || m.stratum_url"
              >
                <svg class="w-3 h-3 shrink-0 opacity-80" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                  <circle cx="12" cy="12" r="10"/>
                  <path d="M2 12h20"/>
                  <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>
                </svg>
                <span class="truncate">{{ formatPoolHost(m.pool_url || m.stratum_url) }}</span>
              </span>
            </div>

            <!-- 3. Строка: Бренд + Модель + Индикатор плат -->
            <div
              v-if="getHardwareBadges(m).brand || getHardwareBadges(m).modelLabel || (m.online && m.total_boards > 0 && m.active_boards < m.total_boards)"
              class="flex items-center gap-1.5 min-w-0 flex-wrap"
            >
              <span
                v-if="getHardwareBadges(m).brand"
                class="px-2 py-0.5 rounded-lg border text-[11px] font-extrabold leading-tight whitespace-nowrap"
                :class="getHardwareBadges(m).brandType === 'whatsminer'
                  ? (theme === 'light' ? 'bg-sky-100 text-sky-900 border-sky-200' : 'bg-sky-500/20 text-sky-300 border-sky-500/30')
                  : getHardwareBadges(m).brandType === 'antminer'
                    ? (theme === 'light' ? 'bg-amber-100 text-amber-900 border-amber-200' : 'bg-amber-500/20 text-amber-300 border-amber-500/30')
                    : (theme === 'light' ? 'bg-slate-100 text-slate-700 border-slate-200' : 'bg-zinc-800 text-zinc-300 border-zinc-700')"
              >
                {{ getHardwareBadges(m).brand }}
              </span>

              <span
                v-if="getHardwareBadges(m).modelLabel"
                class="px-2 py-0.5 rounded-lg border text-[11px] font-extrabold leading-tight truncate max-w-[130px]"
                :title="getHardwareBadges(m).modelLabel"
                :class="getHardwareBadges(m).isVnish
                  ? (theme === 'light' ? 'bg-emerald-100 text-emerald-900 border-emerald-200' : 'bg-emerald-500/20 text-emerald-300 border-emerald-500/30')
                  : (theme === 'light' ? 'bg-indigo-100 text-indigo-900 border-indigo-200' : 'bg-indigo-500/20 text-indigo-300 border-indigo-500/30')"
              >
                {{ getHardwareBadges(m).modelLabel }}
              </span>

              <span
                v-if="m.online && m.total_boards > 0 && m.active_boards < m.total_boards"
                class="px-1.5 py-0.5 rounded-md border text-[10px] font-mono font-extrabold bg-red-500/15 text-red-500 border-red-500/30 whitespace-nowrap"
                title="Не все хешборды активны"
              >
                {{ m.active_boards }}/{{ m.total_boards }} плат
              </span>
            </div>

            <!-- Короткая причина оффлайна прямо в карточке -->
            <div
              v-if="!m.online && m.last_error"
              class="text-[11px] font-mono truncate opacity-80"
              :class="theme === 'light' ? 'text-red-700' : 'text-red-300'"
            >
              {{ m.last_error }}
            </div>
          </div>
        </div>

        <!-- Вариант 1: ОФФЛАЙН-воркер -->
        <div v-if="!m.online" class="flex items-center gap-1.5 shrink-0">
          <span
            class="px-2.5 py-1 rounded-lg text-[12px] font-extrabold whitespace-nowrap"
            :class="theme === 'light' ? 'bg-red-100 text-red-800' : 'bg-red-500/25 text-red-300'"
          >
            Оффлайн
          </span>

          <span
            v-if="m.last_seen_unix > 0"
            class="px-2 py-1 rounded-lg text-[11px] font-bold tabular-nums whitespace-nowrap"
            :class="theme === 'light' ? 'bg-slate-100 text-slate-600' : 'bg-zinc-800 text-zinc-400'"
          >
            {{ formatLastSeen(m.last_seen_unix) }}
          </span>

          <button
            type="button"
            @click.stop="emit('remove-worker', m.site_id, m.worker)"
            class="w-8 h-8 rounded-lg border flex items-center justify-center transition"
            :class="theme === 'light'
              ? 'bg-white hover:bg-red-100 border-slate-200 text-slate-600 hover:text-red-700'
              : 'bg-zinc-800 hover:bg-red-500/20 border-zinc-700 text-zinc-400 hover:text-red-300'"
            title="Удалить оффлайн-воркер из реестра"
          >
            ✕
          </button>
        </div>

        <!-- Вариант 2: ОНЛАЙН-воркер (Хешрейт + Температура + Кнопки) -->
        <div v-else class="flex items-center gap-1.5 shrink-0">
          <span
            class="px-2.5 py-1 rounded-lg text-[13px] font-extrabold tabular-nums whitespace-nowrap"
            :class="m.is_alarm
              ? (theme === 'light' ? 'bg-red-100 text-red-800' : 'bg-red-500/20 text-red-300')
              : !m.is_mining
                ? (theme === 'light' ? 'bg-slate-200 text-slate-700' : 'bg-zinc-700 text-zinc-300')
                : (theme === 'light' ? 'bg-emerald-100/90 text-emerald-900' : 'bg-emerald-500/20 text-emerald-300')"
          >
            {{ m.is_mining ? `${Math.round(m.hashrate_th)} TH/s` : 'Пауза' }}
          </span>

          <span
            class="px-2.5 py-1 rounded-lg text-[13px] font-extrabold tabular-nums whitespace-nowrap"
            :class="m.is_hot
              ? (theme === 'light' ? 'bg-amber-100 text-amber-900' : 'bg-amber-500/20 text-amber-300')
              : (theme === 'light' ? 'bg-sky-100 text-sky-900' : 'bg-sky-500/20 text-sky-300')"
          >
            {{ m.is_hot ? '🔥 ' : '' }}{{ m.max_chip_temp > 0 ? `${m.max_chip_temp.toFixed(1)} °C` : '0.0 °C' }}
          </span>

          <button
            type="button"
            @click.stop="emit('restart-miner', m)"
            class="w-8 h-8 rounded-lg border flex items-center justify-center transition"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-amber-100 border-slate-200 text-slate-700'
              : 'bg-zinc-800 hover:bg-amber-500/20 border-zinc-700 text-zinc-300'"
            title="Перезагрузить"
          >
            <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
              <path d="M21 3v5h-5" />
            </svg>
          </button>

          <button
            type="button"
            @click.stop="emit('toggle-miner', m)"
            class="w-9 h-8 rounded-lg flex items-center justify-center transition text-white shadow-2xs"
            :class="m.is_mining
              ? 'bg-emerald-500 hover:bg-emerald-600'
              : 'bg-slate-400 hover:bg-emerald-500'"
            :title="m.is_mining ? 'Выключить майнинг' : 'Включить майнинг'"
          >
            <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
              <path d="M12 2v10" />
              <path d="M18.4 6.6a9 9 0 1 1-12.77.04" />
            </svg>
          </button>
        </div>
      </div>

      <!-- Кнопка «Показать все N устройств» -->
      <button
        v-if="hiddenCount > 0"
        type="button"
        @click="showAllInCompact = true"
        class="w-full py-3 text-center text-[13px] font-bold transition"
        :class="theme === 'light' ? 'text-slate-600 hover:bg-slate-50' : 'text-zinc-400 hover:bg-zinc-800/60'"
      >
        Показать все {{ filteredMiners.length }} устройств в {{ site.name }} (ещё {{ hiddenCount }})
      </button>
      <button
        v-else-if="showAllInCompact && filteredMiners.length > 8 && density === 'compact'"
        type="button"
        @click="showAllInCompact = false"
        class="w-full py-2.5 text-center text-xs font-bold transition"
        :class="theme === 'light' ? 'text-slate-500 hover:bg-slate-50' : 'text-zinc-500 hover:bg-zinc-800/60'"
      >
        Свернуть список
      </button>
    </div>
  </section>
</template>