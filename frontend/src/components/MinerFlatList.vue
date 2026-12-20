<script setup lang="ts">
import { ref, computed } from 'vue'
import { formatLastSeen } from '../utils/time'
import type { MinerView, SiteGroupView } from './SiteAccordion.vue'

type SortField = 'priority' | 'temp' | 'hashrate'
type SortDir = 'desc' | 'asc'

const props = defineProps<{
  sites: SiteGroupView[]
  selectedSiteId: string
  filter: 'all' | 'alarm' | 'offline' | 'hot' | 'paused'
  searchQuery?: string
  theme: 'dark' | 'light'
  selectedIPs: string[]
}>()

const emit = defineEmits<{
  (e: 'toggle-select', ip: string): void
  (e: 'select-all', ips: string[]): void
  (e: 'inspect-miner', miner: MinerView, siteName: string): void
}>()

const sortField = ref<SortField>('priority')
const sortDir = ref<SortDir>('desc')

const toggleSort = (field: SortField) => {
  if (field === 'priority') {
    sortField.value = 'priority'
    return
  }
  if (sortField.value === field) {
    sortDir.value = sortDir.value === 'desc' ? 'asc' : 'desc'
  } else {
    sortField.value = field
    sortDir.value = 'desc'
  }
}

const siteNameMap = computed(() => {
  const m = new Map<string, string>()
  for (const s of props.sites) m.set(s.id, s.name)
  return m
})

const formatPoolHost = (rawUrl?: string): string => {
  if (!rawUrl) return ''
  let s = rawUrl.trim()
  if (!s) return ''
  s = s.replace(/^[a-zA-Z0-9+.-]+:\/\//, '').split('/')[0].split(':')[0]
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s
  const parts = s.split('.').filter(Boolean)
  return parts.length >= 2 ? parts.slice(-2).join('.') : s
}

// Доминирующий пул по каждой площадке для подсветки чужих
const dominantPoolsBySite = computed(() => {
  const result = new Map<string, { uniqueCount: number; dominantHost: string }>()
  for (const site of props.sites) {
    const counts = new Map<string, number>()
    for (const m of site.miners || []) {
      const h = formatPoolHost(m.pool_url || m.stratum_url)
      if (h) counts.set(h, (counts.get(h) || 0) + 1)
    }
    const sorted = Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
    let dominantHost = ''
    if (sorted.length === 1) dominantHost = sorted[0][0]
    else if (sorted.length > 1 && sorted[0][1] > sorted[1][1]) dominantHost = sorted[0][0]
    result.set(site.id, { uniqueCount: sorted.length, dominantHost })
  }
  return result
})

const isForeignPool = (m: MinerView): boolean => {
  const st = dominantPoolsBySite.value.get(m.site_id)
  if (!st || st.uniqueCount <= 1) return false
  const h = formatPoolHost(m.pool_url || m.stratum_url)
  if (!h) return false
  return !st.dominantHost || h !== st.dominantHost
}

const getFanStatus = (m: MinerView) => {
  const rpms = Array.isArray(m.fan_rpms) ? m.fan_rpms : []
  const modelLow = (m.model || '').toLowerCase()
  const makeLow = (m.make || '').toLowerCase()
  if (modelLow.includes('hydro') && rpms.length === 0) {
    return { status: 'hidden', active: 0, expected: 0, tooltip: '' }
  }
  let expected = 4
  if (makeLow.includes('whatsminer') || makeLow.includes('microbt') || /^m[2356]\d/i.test(m.model || '')) {
    expected = 2
  } else if (rpms.length > 0 && rpms.length < 4 && !makeLow.includes('bitmain') && !makeLow.includes('antminer')) {
    expected = rpms.length
  }
  if (rpms.length > expected) expected = rpms.length
  const active = rpms.filter(r => typeof r === 'number' && r > 500).length
  const tooltip = rpms.length > 0
    ? `Вентиляторы: ${rpms.map(r => `${r} RPM`).join(' • ')}`
    : 'Нет данных с датчиков вентиляторов'
  if (!m.online || !m.is_mining) return { status: 'idle', active, expected, tooltip }
  return { status: active < expected || rpms.length < expected ? 'error' : 'ok', active, expected, tooltip }
}

const priorityScore = (m: MinerView): number => {
  if (!m.online) return 0
  if (m.is_alarm || getFanStatus(m).status === 'error') return 1
  if (m.is_hot || isForeignPool(m)) return 2
  if (!m.is_mining) return 3
  return 4
}

const filteredMiners = computed<MinerView[]>(() => {
  let list: MinerView[] = []
  for (const s of props.sites) {
    if (props.selectedSiteId !== 'all' && s.id !== props.selectedSiteId) continue
    list.push(...(s.miners || []))
  }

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

  const mul = sortDir.value === 'desc' ? -1 : 1

  return list.sort((a, b) => {
    if (sortField.value === 'temp') {
      if (a.online !== b.online) return a.online ? -1 : 1
      const ta = a.online ? (a.max_chip_temp || 0) : -1
      const tb = b.online ? (b.max_chip_temp || 0) : -1
      if (ta !== tb) return (ta - tb) * mul
    } else if (sortField.value === 'hashrate') {
      if (a.online !== b.online) return a.online ? -1 : 1
      const ha = a.online && a.is_mining ? (a.hashrate_th || 0) : -1
      const hb = b.online && b.is_mining ? (b.hashrate_th || 0) : -1
      if (ha !== hb) return (ha - hb) * mul
    } else {
      const pa = priorityScore(a)
      const pb = priorityScore(b)
      if (pa !== pb) return pa - pb
    }
    return a.ip.localeCompare(b.ip, undefined, { numeric: true })
  })
})

const allVisibleSelected = computed(() =>
  filteredMiners.value.length > 0 &&
  filteredMiners.value.every(m => props.selectedIPs.includes(m.ip))
)

const rowBorderClass = (m: MinerView): string => {
  if (!m.online || m.is_alarm || getFanStatus(m).status === 'error') return 'border-l-2 border-l-red-500'
  if (m.is_hot || isForeignPool(m)) return 'border-l-2 border-l-amber-500'
  return 'border-l-2 border-l-transparent'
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
  const isWhatsminer =
    makeLow.includes('whatsminer') ||
    makeLow.includes('microbt') ||
    modelLow.includes('whatsminer') ||
    /^m[2356]\d/i.test(modelRaw)
  const isAntminer =
    makeLow.includes('antminer') ||
    makeLow.includes('bitmain') ||
    modelLow.includes('antminer') ||
    /^[st]\d{2}/i.test(modelRaw)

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
</script>

<template>
  <section
    class="rounded-2xl border overflow-hidden"
    :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-800'"
  >
    <!-- Шапка таблицы с кнопками сортировки -->
    <div
      class="px-3.5 py-2.5 border-b flex items-center justify-between gap-2 text-[13px] font-bold"
      :class="theme === 'light'
        ? 'bg-slate-100 border-slate-300 text-slate-800'
        : 'bg-[#15161a] border-zinc-800 text-zinc-300'"
    >
      <label class="flex items-center gap-2 cursor-pointer select-none uppercase tracking-wider shrink-0">
        <input
          v-if="filteredMiners.length > 0"
          type="checkbox"
          class="custom-check w-4 h-4 rounded shrink-0 cursor-pointer"
          :class="theme === 'light' ? 'custom-check-light' : 'custom-check-dark'"
          :checked="allVisibleSelected"
          @change="emit('select-all', filteredMiners.map(m => m.ip))"
        />
        <span>{{ filteredMiners.length }} шт.</span>
      </label>

      <div class="flex items-center gap-1.5 overflow-x-auto no-scrollbar">
        <button
          type="button"
          @click="toggleSort('priority')"
          class="px-2.5 py-1 rounded-lg border transition whitespace-nowrap"
          :class="sortField === 'priority'
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-emerald-900' : 'bg-emerald-500/20 border-emerald-500/50 text-emerald-300')
            : (theme === 'light' ? 'bg-white border-slate-300 text-slate-800 hover:bg-slate-50' : 'bg-zinc-900 border-zinc-800 hover:bg-zinc-800')"
        >
          Приоритет
        </button>

        <button
          type="button"
          @click="toggleSort('hashrate')"
          class="px-2.5 py-1 rounded-lg border transition whitespace-nowrap"
          :class="sortField === 'hashrate'
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-emerald-900' : 'bg-emerald-500/20 border-emerald-500/50 text-emerald-300')
            : (theme === 'light' ? 'bg-white border-slate-300 text-slate-800 hover:bg-slate-50' : 'bg-zinc-900 border-zinc-800 hover:bg-zinc-800')"
        >
          TH/s <span v-if="sortField === 'hashrate'">{{ sortDir === 'desc' ? '↓' : '↑' }}</span>
        </button>

        <button
          type="button"
          @click="toggleSort('temp')"
          class="px-2.5 py-1 rounded-lg border transition whitespace-nowrap"
          :class="sortField === 'temp'
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-emerald-900' : 'bg-emerald-500/20 border-emerald-500/50 text-emerald-300')
            : (theme === 'light' ? 'bg-white border-slate-300 text-slate-800 hover:bg-slate-50' : 'bg-zinc-900 border-zinc-800 hover:bg-zinc-800')"
        >
          Темп. <span v-if="sortField === 'temp'">{{ sortDir === 'desc' ? '↓' : '↑' }}</span>
        </button>
      </div>
    </div>

    <!-- Пустой результат фильтра -->
    <div
      v-if="filteredMiners.length === 0"
      class="p-8 text-center text-sm"
      :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-500'"
    >
      По выбранному фильтру устройств нет
    </div>

    <!-- Плоский список -->
    <div
      v-else
      class="divide-y"
      :class="theme === 'light' ? 'divide-slate-200' : 'divide-zinc-800/80'"
    >
      <div
        v-for="m in filteredMiners"
        :key="`${m.site_id}-${m.ip}`"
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
          isForeignPool(m),
          selectedIPs.includes(m.ip),
          theme
        ]"
        @click="emit('inspect-miner', m, siteNameMap.get(m.site_id) || '')"
        class="miner-row px-3.5 py-2.5 flex items-center justify-between gap-2.5 transition cursor-pointer"
        :class="[
          rowBorderClass(m),
          !m.online
            ? (theme === 'light' ? 'bg-red-50/70 hover:bg-red-50' : 'bg-red-950/20 hover:bg-red-950/35')
            : m.is_alarm || getFanStatus(m).status === 'error'
              ? (theme === 'light' ? 'bg-red-50/40 hover:bg-red-50/80' : 'bg-red-950/10 hover:bg-red-950/25')
              : (theme === 'light' ? 'hover:bg-slate-50' : 'hover:bg-[#222429]')
        ]"
      >
        <input
          type="checkbox"
          class="custom-check w-4 h-4 rounded shrink-0 cursor-pointer"
          :class="theme === 'light' ? 'custom-check-light' : 'custom-check-dark'"
          :checked="selectedIPs.includes(m.ip)"
          @click.stop
          @change="emit('toggle-select', m.ip)"
        />

        <!-- Левая часть: воркер + площадка (если выбраны «Все») -->
        <div class="min-w-0 flex-1 flex flex-col sm:flex-row sm:items-center gap-1 sm:gap-3">
          <div class="min-w-0 sm:w-48 shrink-0">
            <div class="flex items-center gap-1.5 min-w-0">
              <span
                class="font-bold text-[16px] leading-tight truncate"
                :class="!m.online
                  ? (theme === 'light' ? 'text-red-900' : 'text-red-300')
                  : (theme === 'light' ? 'text-slate-900' : 'text-zinc-100')"
              >
                {{ m.worker || m.ip }}
              </span>
              <span
                v-if="selectedSiteId === 'all' && sites.length > 1"
                class="px-1.5 py-0.5 rounded text-[11px] font-bold shrink-0"
                :class="theme === 'light' ? 'bg-slate-200/80 text-slate-800' : 'bg-zinc-800 text-zinc-400'"
              >
                {{ siteNameMap.get(m.site_id) }}
              </span>
            </div>
          </div>

          <!-- Модель, прошивка, чужой пул и платы -->
          <div class="min-w-0 flex-1 flex items-center gap-1.5 flex-wrap text-[13px]">
            <span
              v-if="getHardwareParts(m).brand || getHardwareParts(m).model"
              class="truncate whitespace-nowrap"
              :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'"
            >
              <strong
                v-if="getHardwareParts(m).brand"
                class="font-semibold"
                :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-200'"
              >{{ getHardwareParts(m).brand }}</strong>
              <span v-if="getHardwareParts(m).model" class="ml-1">{{ getHardwareParts(m).model }}</span>
            </span>

            <span
              v-if="getHardwareParts(m).fw"
              class="px-1.5 py-0.5 rounded border text-[11px] font-semibold leading-none whitespace-nowrap"
              :class="getHardwareParts(m).isVnish
                ? (theme === 'light' ? 'border-emerald-400 text-emerald-800 bg-emerald-50' : 'border-emerald-500/40 text-emerald-300')
                : (theme === 'light' ? 'border-slate-300 text-slate-700 bg-slate-100' : 'border-zinc-700 text-zinc-400')"
            >
              {{ getHardwareParts(m).fw }}
            </span>

            <span
              v-if="isForeignPool(m)"
              class="px-1.5 py-0.5 rounded border text-[11px] font-mono font-bold"
              :class="theme === 'light'
                ? 'bg-amber-100 border-amber-400 text-amber-900'
                : 'bg-amber-500/15 border-amber-500/40 text-amber-400'"
            >
              ⚠ {{ formatPoolHost(m.pool_url || m.stratum_url) }}
            </span>

            <span
              v-if="m.online && m.total_boards > 0 && m.active_boards < m.total_boards"
              class="px-1.5 py-0.5 rounded border text-[11px] font-mono font-bold"
              :class="theme === 'light'
                ? 'bg-red-100 text-red-800 border-red-300'
                : 'bg-red-500/15 text-red-400 border-red-500/30'"
            >
              {{ m.active_boards }}/{{ m.total_boards }} плат
            </span>
          </div>
        </div>

        <!-- Правая часть: оффлайн -->
        <div v-if="!m.online" class="flex items-center gap-1.5 shrink-0">
          <span
            class="px-2.5 py-1 rounded-lg text-[12px] font-bold border"
            :class="theme === 'light'
              ? 'bg-red-100 text-red-800 border-red-300'
              : 'bg-red-500/15 text-red-400 border-red-500/25'"
          >
            Оффлайн
          </span>
          <span
            v-if="m.last_seen_unix > 0"
            class="text-[12px] font-mono tabular-nums"
            :class="theme === 'light' ? 'text-slate-700' : 'opacity-70'"
          >
            {{ formatLastSeen(m.last_seen_unix) }}
          </span>
        </div>

        <!-- Правая часть: онлайн (хешрейт, температура, вентиляторы) -->
        <div v-else class="flex items-center gap-1.5 shrink-0">
          <span
            class="px-2 py-1 rounded-lg text-[14px] font-mono font-bold tabular-nums min-w-[66px] text-right"
            :class="m.is_alarm
              ? (theme === 'light' ? 'bg-red-100 text-red-800 border border-red-300' : 'bg-red-500/15 text-red-400 border border-red-500/25')
              : !m.is_mining
                ? (theme === 'light' ? 'bg-slate-200 text-slate-700' : 'bg-zinc-800 text-zinc-400')
                : (theme === 'light' ? 'bg-slate-100 text-slate-900' : 'bg-zinc-800/90 text-zinc-100')"
          >
            {{ m.is_mining ? `${Math.round(m.hashrate_th)} TH` : 'Пауза' }}
          </span>

          <span
            class="px-2 py-1 rounded-lg text-[14px] font-mono font-bold tabular-nums min-w-[46px] text-right"
            :class="m.is_hot
              ? (theme === 'light' ? 'bg-amber-100 text-amber-900 border border-amber-400' : 'bg-amber-500/20 text-amber-400 border border-amber-500/30')
              : (theme === 'light' ? 'bg-slate-100 text-slate-800' : 'bg-zinc-800/90 text-zinc-300')"
          >
            {{ m.max_chip_temp > 0 ? `${m.max_chip_temp.toFixed(0)}°` : '—' }}
          </span>

          <!-- Индикатор вентиляторов -->
          <span
            v-if="getFanStatus(m).status !== 'hidden'"
            class="inline-flex items-center gap-1 px-2 py-1 rounded-lg border text-[13px] font-mono font-bold tabular-nums whitespace-nowrap shrink-0"
            :class="getFanStatus(m).status === 'ok'
              ? (theme === 'light'
                ? 'bg-emerald-50 border-emerald-300 text-emerald-800'
                : 'bg-emerald-500/15 border-emerald-500/30 text-emerald-400')
              : getFanStatus(m).status === 'error'
                ? (theme === 'light'
                  ? 'bg-red-100 border-red-300 text-red-800'
                  : 'bg-red-500/20 border-red-500/40 text-red-400')
                : (theme === 'light'
                  ? 'bg-slate-100 border-slate-300 text-slate-700'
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
    </div>
  </section>
</template>

<style scoped>
.miner-row {
  content-visibility: auto;
  contain-intrinsic-size: 0 56px;
}
.no-scrollbar { scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }

.custom-check {
  appearance: none;
  -webkit-appearance: none;
  border-width: 1.5px;
  border-style: solid;
  display: inline-grid;
  place-content: center;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.custom-check-dark {
  background-color: #15161a;
  border-color: #3f3f46;
}

.custom-check-light {
  background-color: #ffffff;
  border-color: #94a3b8;
}

.custom-check:checked {
  background-color: #059669;
  border-color: #059669;
}

.custom-check:checked::after {
  content: '';
  width: 9px;
  height: 5px;
  border-left: 2px solid #ffffff;
  border-bottom: 2px solid #ffffff;
  transform: translateY(-1px) rotate(-45deg);
}
</style>