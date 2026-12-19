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
const menuOpen = ref(false)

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

const isFiltered = computed(() => props.filter !== 'all' || !!(props.searchQuery || '').trim())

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
  if (props.density === 'compact' && !showAllInCompact.value && !isFiltered.value) {
    return filteredMiners.value.slice(0, 8)
  }
  return filteredMiners.value
})

const hiddenCount = computed(() => Math.max(0, filteredMiners.value.length - visibleMiners.value.length))
const isScanning = computed(() => props.scanProgress?.active && props.scanProgress?.site_id === props.site.id)

const allSiteSelected = computed(() =>
  props.site.miners.length > 0 && props.site.miners.every(m => props.selectedIPs.includes(m.ip))
)

const formatPoolHost = (rawUrl?: string): string => {
  if (!rawUrl) return ''
  let s = rawUrl.trim()
  if (!s) return ''
  s = s.replace(/^[a-zA-Z0-9+.-]+:\/\//, '').split('/')[0].split(':')[0]
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s
  const parts = s.split('.').filter(Boolean)
  return parts.length >= 2 ? parts.slice(-2).join('.') : s
}

// Статистика пулов по площадке: единый пул или выявление доминирующего при расхождении
const poolStats = computed(() => {
  const counts = new Map<string, number>()
  for (const m of props.site.miners || []) {
    const h = formatPoolHost(m.pool_url || m.stratum_url)
    if (h) counts.set(h, (counts.get(h) || 0) + 1)
  }
  const sorted = Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  const uniqueCount = sorted.length
  let dominantHost = ''
  if (uniqueCount === 1) {
    dominantHost = sorted[0][0]
  } else if (uniqueCount > 1 && sorted[0][1] > sorted[1][1]) {
    dominantHost = sorted[0][0]
  }
  return { uniqueCount, dominantHost }
})

const commonPoolHost = computed(() =>
  poolStats.value.uniqueCount === 1 ? poolStats.value.dominantHost : ''
)

const isForeignPool = (m: MinerView): boolean => {
  if (poolStats.value.uniqueCount <= 1) return false
  const h = formatPoolHost(m.pool_url || m.stratum_url)
  if (!h) return false
  if (!poolStats.value.dominantHost) return true
  return h !== poolStats.value.dominantHost
}

const cleanModelName = (raw: string): string => {
  let s = raw.trim()
  s = s.replace(/PlusPlus/gi, '++').replace(/Plus/gi, '+')
  s = s.replace(/V[A-Z]\d+$/i, '')
  s = s.replace(/([a-z0-9])(Pro|XP|Hydro)$/i, '$1 $2')
  return s.trim()
}

const getHardwareParts = (m: MinerView): {
  brand: string
  model: string
  fw: string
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
  if (isWhatsminer) brand = 'WhatsMiner'
  else if (isAntminer) brand = 'Antminer'
  else if (makeRaw) brand = makeRaw

  let model = modelRaw
  if (brand && model.toLowerCase().startsWith(brand.toLowerCase())) {
    model = model.slice(brand.length).trim()
  }
  model = cleanModelName(model)

  let fw = ''
  if (isVnish) {
    fw = 'Vnish'
  } else if (fwRaw && !fwLow.includes('stock') && fwRaw.toLowerCase() !== brand.toLowerCase()) {
    fw = fwRaw
  }

  return { brand, model, fw, isVnish }
}

const getFanStatus = (m: MinerView): {
  status: 'ok' | 'error' | 'idle' | 'hidden'
  active: number
  expected: number
  tooltip: string
} => {
  const rpms = Array.isArray(m.fan_rpms) ? m.fan_rpms : []
  const modelLow = (m.model || '').toLowerCase()
  const makeLow = (m.make || '').toLowerCase()

  // Для гидро-моделей вентиляторов может не быть
  if (modelLow.includes('hydro') && rpms.length === 0) {
    return { status: 'hidden', active: 0, expected: 0, tooltip: '' }
  }

  let expected = 4
  if (
    makeLow.includes('whatsminer') ||
    makeLow.includes('microbt') ||
    modelLow.includes('whatsminer') ||
    /^m[2356]\d/i.test(m.model || '')
  ) {
    expected = 2
  } else if (rpms.length > 0 && rpms.length < 4 && !makeLow.includes('bitmain') && !makeLow.includes('antminer')) {
    expected = rpms.length
  }

  if (rpms.length > expected) {
    expected = rpms.length
  }

  const active = rpms.filter(r => typeof r === 'number' && r > 500).length
  const tooltip = rpms.length > 0
    ? `Вентиляторы: ${rpms.map(r => `${r} RPM`).join(' • ')}`
    : 'Нет данных с датчиков вентиляторов'

  if (!m.online || !m.is_mining) {
    return { status: 'idle', active, expected, tooltip }
  }

  const isError = active < expected || rpms.length < expected
  return {
    status: isError ? 'error' : 'ok',
    active,
    expected,
    tooltip
  }
}

const rowBorderClass = (m: MinerView): string => {
  if (!m.online || m.is_alarm) return 'border-l-2 border-l-red-500'
  if (m.is_hot || isForeignPool(m)) return 'border-l-2 border-l-amber-500'
  return 'border-l-2 border-l-transparent'
}

const triggerBatchAction = (action: 'resume' | 'pause') => {
  menuOpen.value = false
  emit('site-batch-action', props.site.id, props.site.name, action)
}
</script>

<template>
  <section
    v-if="!isFiltered || filteredMiners.length > 0"
    class="rounded-2xl border overflow-visible transition-colors shadow-xs"
    :class="isStale
      ? (theme === 'light' ? 'bg-white border-amber-300' : 'bg-[#1a1b1e] border-amber-500/40')
      : (theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800')"
  >
    <!-- Невидимый фон для закрытия меню ⋯ по клику мимо -->
    <div
      v-if="menuOpen"
      class="fixed inset-0 z-20"
      @click="menuOpen = false"
    />

    <!-- Шапка площадки (строго в одну строчку без переноса) -->
    <div
      @click="expanded = !expanded"
      class="px-3.5 py-2.5 cursor-pointer transition select-none rounded-t-2xl flex items-center justify-between gap-2 flex-nowrap"
      :class="[
        !expanded ? 'rounded-b-2xl' : '',
        theme === 'light' ? 'bg-white hover:bg-slate-50/80' : 'bg-[#202226] hover:bg-[#26282d]'
      ]"
    >
      <!-- Левая часть: чекбокс + стрелка + точка + название + сводка в одну строку -->
      <div class="flex items-center gap-1.5 min-w-0 flex-1 overflow-hidden whitespace-nowrap">
        <input
          v-if="site.miners.length > 0"
          type="checkbox"
          class="w-3.5 h-3.5 rounded accent-emerald-600 shrink-0 cursor-pointer"
          :checked="allSiteSelected"
          @click.stop
          @change="emit('select-site-all', site.miners.map(m => m.ip))"
          title="Выбрать все на площадке"
        />
        <span
          class="text-[10px] transition-transform shrink-0 opacity-60"
          :class="expanded ? 'rotate-0' : '-rotate-90'"
        >
          ▼
        </span>
        <span
          class="w-2 h-2 rounded-full shrink-0"
          :class="isStale
            ? 'bg-amber-500 animate-pulse'
            : (site.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500')"
        />
        <h3 class="font-extrabold text-[15px] shrink-0" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
          {{ site.name }}
        </h3>

        <span
          v-if="isAgentSite && isStale"
          class="px-1.5 py-0.5 rounded-full text-[10px] font-bold border shrink-0"
          :class="theme === 'light'
            ? 'bg-amber-50 text-amber-800 border-amber-300'
            : 'bg-amber-500/15 text-amber-300 border-amber-500/40'"
        >
          Нет связи
        </span>
        <span
          v-else-if="site.use_vpn && !site.vpn_connected"
          class="px-1.5 py-0.5 rounded-full text-[10px] font-bold border shrink-0"
          :class="theme === 'light'
            ? 'bg-red-50 text-red-700 border-red-300'
            : 'bg-red-500/15 text-red-300 border-red-500/30'"
        >
          VPN off
        </span>

        <!-- Сводка в ту же строку с троеточием при нехватке ширины -->
        <div
          class="text-[12px] font-medium truncate min-w-0 pl-1"
          :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'"
        >
          {{ site.total_count }} ASIC • {{ site.total_ph.toFixed(2) }} PH/s
          <template v-if="commonPoolHost">
            • <span class="font-mono" :class="theme === 'light' ? 'text-cyan-700' : 'text-cyan-300/90'">{{ commonPoolHost }}</span>
          </template>
          <template v-else-if="poolStats.uniqueCount > 1">
            • <span class="font-bold" :class="theme === 'light' ? 'text-amber-700' : 'text-amber-400'">⚠ {{ poolStats.uniqueCount }} пула</span>
          </template>
          <template v-if="isAgentSite && site.updated_unix && site.updated_unix > 0">
            • <span class="font-mono" :class="isStale ? 'text-amber-500 font-bold' : ''">{{ formatLocalTime(site.updated_unix) }}</span>
            <span v-if="isStale" class="text-amber-500 font-bold"> ({{ staleAgeText }})</span>
          </template>
          <template v-else-if="site.cidr"> • {{ site.cidr }}</template>
        </div>
      </div>

      <!-- Правая часть: бейджи + кнопки действий -->
      <div class="flex items-center gap-1.5 shrink-0 relative z-30">
        <span
          v-if="site.offline_count > 0"
          class="px-1.5 py-0.5 rounded-full text-[10px] font-bold bg-red-500/15 text-red-400 border border-red-500/25 whitespace-nowrap"
        >
          {{ site.offline_count }} off
        </span>
        <span
          v-if="site.hot_count > 0"
          class="px-1.5 py-0.5 rounded-full text-[10px] font-bold bg-amber-500/15 text-amber-400 border border-amber-500/25 whitespace-nowrap"
        >
          🔥{{ site.hot_count }}
        </span>

        <button
          type="button"
          :disabled="isScanning"
          @click.stop="emit('rescan-site', site.id)"
          class="w-7 h-7 rounded-full border flex items-center justify-center transition"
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

        <div v-if="site.total_count > 0" class="relative">
          <button
            type="button"
            @click.stop="menuOpen = !menuOpen"
            class="w-7 h-7 rounded-full border flex items-center justify-center transition font-bold text-xs"
            :class="theme === 'light'
              ? 'bg-slate-50 hover:bg-slate-100 border-slate-200 text-slate-600'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300'"
            title="Действия с площадкой"
          >
            ⋯
          </button>

          <div
            v-if="menuOpen"
            @click.stop
            class="absolute right-0 mt-1.5 w-52 rounded-xl border shadow-xl z-30 py-1 text-xs font-bold"
            :class="theme === 'light'
              ? 'bg-white border-slate-200 text-slate-800'
              : 'bg-[#1f2126] border-zinc-700 text-zinc-100'"
          >
            <button
              type="button"
              @click="triggerBatchAction('resume')"
              class="w-full px-3.5 py-2.5 text-left flex items-center gap-2 transition hover:bg-emerald-500/15 text-emerald-500"
            >
              <span>▶</span>
              <span>Запустить все ({{ site.name }})</span>
            </button>
            <button
              type="button"
              @click="triggerBatchAction('pause')"
              class="w-full px-3.5 py-2.5 text-left flex items-center gap-2 transition hover:bg-red-500/15 text-red-500"
            >
              <span>⏸</span>
              <span>Остановить все ({{ site.name }})</span>
            </button>
          </div>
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

    <!-- Список ASIC -->
    <div
      v-show="expanded || isFiltered"
      class="border-t divide-y rounded-b-2xl overflow-hidden"
      :class="[
        isStale ? 'opacity-60' : '',
        theme === 'light' ? 'border-slate-100 divide-slate-100' : 'border-zinc-800 divide-zinc-800/80'
      ]"
    >
      <div
        v-for="m in visibleMiners"
        :key="`${m.site_id}-${m.worker}-${m.ip}`"
        v-memo="[
          m.online,
          m.is_mining,
          m.is_alarm,
          m.is_hot,
          Math.round(m.hashrate_th),
          m.max_chip_temp,
          m.active_boards,
          m.total_boards,
          (m.fan_rpms || []).join(','),
          m.pool_url || m.stratum_url || '',
          m.last_seen_unix,
          isForeignPool(m),
          selectedIPs.includes(m.ip),
          theme
        ]"
        @click="menuOpen = false; emit('inspect-miner', m)"
        class="miner-row px-3.5 py-2 flex items-center justify-between gap-2.5 transition cursor-pointer"
        :class="[
          rowBorderClass(m),
          !m.online
            ? (theme === 'light' ? 'bg-red-50/50 hover:bg-red-50' : 'bg-red-950/20 hover:bg-red-950/35')
            : m.is_alarm
              ? (theme === 'light' ? 'bg-red-50/30 hover:bg-red-50/70' : 'bg-red-950/10 hover:bg-red-950/25')
              : (theme === 'light' ? 'hover:bg-slate-50' : 'hover:bg-[#222429]')
        ]"
      >
        <!-- Чекбокс выбора майнера -->
        <input
          type="checkbox"
          class="w-3.5 h-3.5 rounded accent-emerald-600 shrink-0 cursor-pointer"
          :checked="selectedIPs.includes(m.ip)"
          @click.stop
          @change="emit('toggle-select', m.ip)"
        />

        <!-- Левая + средняя часть: воркер и рядом колонка (пул + модель) -->
        <div class="min-w-0 flex-1 flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-4">
          <!-- 1. Воркер -->
          <div class="min-w-0 sm:w-44 shrink-0">
            <span
              class="block font-bold text-[15px] leading-tight truncate"
              :title="`IP: ${m.ip} (нажмите для подробностей)`"
              :class="!m.online
                ? (theme === 'light' ? 'text-red-800' : 'text-red-300')
                : (theme === 'light' ? 'text-slate-900' : 'text-zinc-100')"
            >
              {{ m.worker || m.ip }}
            </span>

            <div
              v-if="!m.online && m.last_error"
              class="text-[11px] font-mono truncate opacity-80 mt-0.5"
              :class="theme === 'light' ? 'text-red-700' : 'text-red-300'"
            >
              {{ m.last_error }}
            </div>
          </div>

          <!-- 2. Средняя колонка: пул + модель + прошивка в ряд -->
          <div class="min-w-0 flex-1 flex items-center gap-2 flex-wrap">
            <!-- URL пула -->
            <span
              v-if="m.pool_url || m.stratum_url"
              class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded border text-[11px] font-mono leading-none truncate max-w-[170px]"
              :class="isForeignPool(m)
                ? (theme === 'light'
                  ? 'bg-amber-50 border-amber-300 text-amber-900 font-bold'
                  : 'bg-amber-500/15 border-amber-500/40 text-amber-300 font-bold')
                : (theme === 'light'
                  ? 'bg-cyan-50/70 border-cyan-200/80 text-cyan-800'
                  : 'bg-zinc-800/80 border-zinc-700/70 text-cyan-300/90')"
              :title="isForeignPool(m)
                ? `Пул отличается от основного на площадке: ${m.pool_url || m.stratum_url}`
                : (m.pool_url || m.stratum_url)"
            >
              <span v-if="isForeignPool(m)" class="shrink-0 leading-none">⚠</span>
              <svg v-else class="w-3 h-3 shrink-0 opacity-70" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
                <circle cx="12" cy="12" r="10"/>
                <path d="M2 12h20"/>
                <path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>
              </svg>
              <span class="truncate">{{ formatPoolHost(m.pool_url || m.stratum_url) }}</span>
            </span>

            <!-- Производитель + модель -->
            <span
              v-if="getHardwareParts(m).brand || getHardwareParts(m).model"
              class="text-[12px] leading-tight truncate whitespace-nowrap"
              :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-300'"
            >
              <strong
                v-if="getHardwareParts(m).brand"
                class="font-semibold"
                :class="theme === 'light' ? 'text-slate-800' : 'text-zinc-200'"
              >{{ getHardwareParts(m).brand }}</strong>
              <span v-if="getHardwareParts(m).model" class="ml-1">{{ getHardwareParts(m).model }}</span>
            </span>

            <!-- Прошивка -->
            <span
              v-if="getHardwareParts(m).fw"
              class="px-1.5 py-0.5 rounded border text-[10px] font-semibold leading-none whitespace-nowrap"
              :class="getHardwareParts(m).isVnish
                ? (theme === 'light' ? 'border-emerald-300 text-emerald-700' : 'border-emerald-500/40 text-emerald-300')
                : (theme === 'light' ? 'border-slate-300 text-slate-600' : 'border-zinc-700 text-zinc-400')"
            >
              {{ getHardwareParts(m).fw }}
            </span>

            <!-- Бейдж отвала плат -->
            <span
              v-if="m.online && m.total_boards > 0 && m.active_boards < m.total_boards"
              class="px-1.5 py-0.5 rounded border text-[10px] font-mono font-bold leading-none bg-red-500/15 text-red-400 border-red-500/30 whitespace-nowrap"
              title="Не все хешборды активны"
            >
              {{ m.active_boards }}/{{ m.total_boards }} плат
            </span>
          </div>
        </div>

        <!-- Правая часть: статус / оффлайн -->
        <div v-if="!m.online" class="flex items-center gap-1.5 shrink-0">
          <span class="px-2.5 py-1 rounded-lg text-[12px] font-bold bg-red-500/15 text-red-400 border border-red-500/25 whitespace-nowrap">
            Оффлайн
          </span>
          <span
            v-if="m.last_seen_unix > 0"
            class="px-2 py-1 rounded-lg text-[11px] font-mono tabular-nums whitespace-nowrap min-w-[44px] text-right"
            :class="theme === 'light' ? 'bg-slate-100 text-slate-600' : 'bg-zinc-800 text-zinc-400'"
          >
            {{ formatLastSeen(m.last_seen_unix) }}
          </span>
          <span class="text-base leading-none pl-0.5 opacity-35">›</span>
        </div>

        <!-- Правая часть: онлайн (хешрейт, температура и индикатор вентиляторов) -->
        <div v-else class="flex items-center gap-1.5 shrink-0">
          <span
            class="px-2 py-1 rounded-lg text-[13px] font-mono font-bold tabular-nums whitespace-nowrap min-w-[78px] text-right"
            :class="m.is_alarm
              ? 'bg-red-500/15 text-red-400 border border-red-500/25'
              : !m.is_mining
                ? (theme === 'light' ? 'bg-slate-200 text-slate-600' : 'bg-zinc-800 text-zinc-400')
                : (theme === 'light' ? 'bg-slate-100 text-slate-800' : 'bg-zinc-800/90 text-zinc-100')"
          >
            {{ m.is_mining ? `${Math.round(m.hashrate_th)} TH/s` : 'Пауза' }}
          </span>

          <span
            class="px-2 py-1 rounded-lg text-[13px] font-mono font-bold tabular-nums whitespace-nowrap min-w-[54px] text-right"
            :class="m.is_hot
              ? 'bg-amber-500/20 text-amber-400 border border-amber-500/30'
              : (theme === 'light' ? 'bg-slate-100 text-slate-700' : 'bg-zinc-800/90 text-zinc-300')"
          >
            {{ m.is_hot ? '🔥' : '' }}{{ m.max_chip_temp > 0 ? `${m.max_chip_temp.toFixed(1)}°` : '—' }}
          </span>

          <!-- Индикатор вентиляторов (вместо кнопок паузы и ребута) -->
          <span
            v-if="getFanStatus(m).status !== 'hidden'"
            class="inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-[12px] font-mono font-bold tabular-nums whitespace-nowrap shrink-0"
            :class="getFanStatus(m).status === 'ok'
              ? (theme === 'light'
                ? 'bg-emerald-50 border-emerald-200 text-emerald-700'
                : 'bg-emerald-500/15 border-emerald-500/30 text-emerald-400')
              : getFanStatus(m).status === 'error'
                ? (theme === 'light'
                  ? 'bg-red-50 border-red-300 text-red-700'
                  : 'bg-red-500/20 border-red-500/40 text-red-400')
                : (theme === 'light'
                  ? 'bg-slate-100 border-slate-200 text-slate-500'
                  : 'bg-zinc-800/80 border-zinc-700 text-zinc-400')"
            :title="getFanStatus(m).tooltip"
          >
            <svg class="w-3.5 h-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M10.827 16.379a6.082 6.082 0 0 1-8.618-7.002l5.412 1.45a6.082 6.082 0 0 1 7.002-8.618l-1.45 5.412a6.082 6.082 0 0 1 8.618 7.002l-5.412-1.45a6.082 6.082 0 0 1-7.002 8.618l1.45-5.412Z" />
              <circle cx="12" cy="12" r="1" />
            </svg>
            <span>{{ getFanStatus(m).active }}/{{ getFanStatus(m).expected }}</span>
          </span>
        </div>
      </div>

      <!-- Кнопка «Показать все N устройств» -->
      <button
        v-if="hiddenCount > 0"
        type="button"
        @click="showAllInCompact = true"
        class="w-full py-2.5 text-center text-[13px] font-bold transition"
        :class="theme === 'light' ? 'text-slate-600 hover:bg-slate-50' : 'text-zinc-400 hover:bg-zinc-800/60'"
      >
        Показать все {{ filteredMiners.length }} в {{ site.name }} (ещё {{ hiddenCount }})
      </button>
      <button
        v-else-if="showAllInCompact && filteredMiners.length > 8 && density === 'compact'"
        type="button"
        @click="showAllInCompact = false"
        class="w-full py-2 text-center text-xs font-bold transition"
        :class="theme === 'light' ? 'text-slate-500 hover:bg-slate-50' : 'text-zinc-500 hover:bg-zinc-800/60'"
      >
        Свернуть список
      </button>
    </div>
  </section>
</template>

<style scoped>
.miner-row {
  content-visibility: auto;
  contain-intrinsic-size: 0 56px;
}
</style>