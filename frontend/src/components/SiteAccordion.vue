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
      (m.firmware || '').toLowerCase().includes(q)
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
    :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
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
            :class="site.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500'"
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
            :class="theme === 'light' ? 'bg-sky-50 text-sky-700 border-sky-200' : 'bg-sky-500/15 text-sky-300 border-sky-500/30'"
          >
            <svg class="w-3 h-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M12 2L2 7l10 5 10-5-10-5z"/>
              <path d="M2 17l10 5 10-5"/>
              <path d="M2 12l10 5 10-5"/>
            </svg>
            <span>Агент (API)</span>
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
            Агент (API)<span v-if="site.updated_unix" class="font-mono"> • {{ formatLocalTime(site.updated_unix) }}</span>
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
      :class="theme === 'light' ? 'border-slate-100 divide-slate-100' : 'border-zinc-800 divide-zinc-800/80'"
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
        <!-- Иконка + Имя воркера + Бейджи Производителя / Модели / Платы / Ошибки -->
        <div class="flex items-center gap-2 min-w-0 flex-1">
          <svg
            class="w-4 h-4 shrink-0"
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

          <div class="min-w-0 flex-1">
            <div class="flex items-center gap-1.5 min-w-0 flex-wrap">
              <span
                class="font-extrabold text-[15px] leading-tight shrink-0"
                :title="`IP: ${m.ip} (нажмите для подробностей)`"
                :class="!m.online
                  ? (theme === 'light' ? 'text-red-800' : 'text-red-300')
                  : (theme === 'light' ? 'text-slate-900' : 'text-zinc-100')"
              >
                {{ m.worker || m.ip }}
              </span>

              <!-- Бадж производителя -->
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

              <!-- Бадж модели / прошивки -->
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

              <!-- Индикатор отвала хешборды (если не все платы в работе) -->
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
              class="mt-0.5 text-[11px] font-mono truncate opacity-80"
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
```[cite: 7]

---

### 2. `frontend/src/components/SettingsView.vue`

```vue
<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { Call } from '@wailsio/runtime'
import type {
  MonitorThresholds,
  PushSettings,
  PollingSettings,
  VendorCredentials,
  UpdateCheckResult
} from '../types/farm'

export type SettingsSection =
  | 'index'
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

const pushForm = ref<PushSettings>({ ...props.push })
const pushSavedMsg = ref(false)
const offlinePresets = [1, 3, 5, 10, 15]

// Состояние резервной копии / импорта настроек
const backupOpen = ref(false)
const backupJsonText = ref('')
const backupStatusMsg = ref('')
const backupErrorMsg = ref('')
const backupBusy = ref(false)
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
watch(() => props.push, (v) => { pushForm.value = { ...v } }, { deep: true })

// Описание категорий для главного экрана настроек и поиска
const sections = computed(() => {
  const activePlugins = localPlugins.value.filter(p => p.enabled).length
  const scanStr = pollingForm.value.scan_interval_mins > 0
    ? `скан ${pollingForm.value.scan_interval_mins}м`
    : 'скан вручную'

  return [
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
        ? `Вкл • задержка ${pushForm.value.offlineDelayMins} мин`
        : 'Выключены',
      keywords: 'push пуш уведомления алерт оффлайн задержка повтор кулдаун тест',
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
    cooldownMins: Math.max(1, Number(pushForm.value.cooldownMins) || 15)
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
  try {
    const raw = await Call.ByName('asic-monitor/internal/service.FarmService.ExportConfigJSON') as string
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
  backupOpen.value = true
  fileInputRef.value?.click()
}

const handleFileSelected = async (ev: Event) => {
  const input = ev.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  try {
    backupJsonText.value = await file.text()
    backupStatusMsg.value = `Загружен файл ${file.name} — проверьте и нажмите «Применить бэкап»`
  } catch {
    backupErrorMsg.value = 'Не удалось прочитать выбранный файл'
  } finally {
    input.value = ''
  }
}

const handleImportJSON = async () => {
  if (backupBusy.value) return
  const trimmed = backupJsonText.value.trim()
  if (!trimmed) {
    backupErrorMsg.value = 'Вставьте JSON или выберите файл бэкапа'
    return
  }
  if (!confirm('Перезаписать текущие площадки, VPN-профили, пароли и настройки из бэкапа?')) return

  backupBusy.value = true
  backupErrorMsg.value = ''
  backupStatusMsg.value = ''
  try {
    await Call.ByName('asic-monitor/internal/service.FarmService.ImportConfigJSON', trimmed)
    backupStatusMsg.value = 'Настройки успешно восстановлены из бэкапа'
    emit('config-imported')
  } catch (err: any) {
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
          placeholder="Поиск по настройкам (пароль, пуш, скан, плагины...)"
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
              <svg v-if="item.icon === 'activity'" class="w-4 h-4 text-emerald-500" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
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

      <!-- РАЗДЕЛ: Мониторинг и аварии (Уставки + Интервалы + Режим Дежурный) -->
      <div v-if="activeSection === 'monitoring'" class="space-y-4">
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
            Экспорт и импорт площадок, VPN, паролей вендоров и уставок в JSON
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
              class="flex-1 py-2.5 rounded-xl bg-sky-600 hover:bg-sky-500 disabled:opacity-40 text-white text-xs font-extrabold transition"
            >
              Применить бэкап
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