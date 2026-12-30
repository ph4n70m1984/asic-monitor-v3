<script setup lang="ts">
import { computed, ref } from 'vue';
import type { DashboardState, SiteGroupView } from '../api/tauri';
import MetricsChart from './MetricsChart.vue';
import { ArrowUpDown, Search } from 'lucide-vue-next';

const props = defineProps<{
  dashboard: DashboardState;
}>();

const emit = defineEmits<{
  (e: 'select-site', siteId: string): void;
}>();

type FilterMode = 'all' | 'alarms' | 'bs' | 'stale' | 'healthy';
type SortKey = 'status' | 'name' | 'hash' | 'power' | 'temp';

const filter = ref<FilterMode>('all');
const search = ref('');
const sortKey = ref<SortKey>('status');
const sortAsc = ref(true);

const counts = computed(() => {
  const sites = props.dashboard.sites;
  return {
    all: sites.length,
    alarms: sites.filter((s) => s.alarm_count > 0).length,
    bs: sites.filter((s) => s.whitelist_active).length,
    stale: sites.filter((s) => s.is_stale).length,
    healthy: sites.filter((s) => s.alarm_count === 0 && !s.is_stale && !s.whitelist_active).length,
  };
});

function siteMaxTemp(s: SiteGroupView): number {
  let max = 0;
  for (const m of s.miners) {
    if (m.online && m.max_chip_temp > max) max = m.max_chip_temp;
  }
  return max;
}

function siteEfficiency(s: SiteGroupView): string {
  if (s.total_ph <= 0) return '—';
  const jth = s.total_kw / s.total_ph;
  return `${jth.toFixed(1)} J/TH`;
}

function statusRank(s: SiteGroupView): number {
  if (s.alarm_count > 0) return 0;
  if (s.whitelist_active) return 1;
  if (s.is_stale) return 2;
  return 3;
}

const rows = computed(() => {
  const q = search.value.trim().toLowerCase();
  const list = props.dashboard.sites.filter((s) => {
    if (filter.value === 'alarms' && s.alarm_count === 0) return false;
    if (filter.value === 'bs' && !s.whitelist_active) return false;
    if (filter.value === 'stale' && !s.is_stale) return false;
    if (filter.value === 'healthy' && (s.alarm_count > 0 || s.is_stale || s.whitelist_active))
      return false;
    if (q && !s.name.toLowerCase().includes(q) && !s.id.toLowerCase().includes(q)) return false;
    return true;
  });

  const dir = sortAsc.value ? 1 : -1;
  return [...list].sort((a, b) => {
    switch (sortKey.value) {
      case 'name':
        return a.name.localeCompare(b.name) * dir;
      case 'hash':
        return (a.total_ph - b.total_ph) * dir;
      case 'power':
        return (a.total_kw - b.total_kw) * dir;
      case 'temp':
        return (siteMaxTemp(a) - siteMaxTemp(b)) * dir;
      default:
        return (statusRank(a) - statusRank(b)) * dir || a.name.localeCompare(b.name);
    }
  });
});

function toggleSort(key: SortKey) {
  if (sortKey.value === key) {
    sortAsc.value = !sortAsc.value;
  } else {
    sortKey.value = key;
    sortAsc.value = key === 'status' || key === 'name';
  }
}

function statusDot(s: SiteGroupView) {
  if (s.alarm_count > 0) return 'bg-red-500';
  if (s.whitelist_active) return 'bg-purple-400';
  if (s.is_stale) return 'bg-amber-400';
  return 'bg-emerald-500';
}
</script>

<template>
  <div class="flex-1 flex flex-col min-w-0 bg-zinc-950">
    <!-- Sticky KPI bar -->
    <header class="px-6 py-4 bg-zinc-900/60 border-b border-zinc-800 shrink-0">
      <div class="flex items-center justify-between mb-4">
        <h1 class="text-base font-semibold text-zinc-100">
          Обзор флота
          <span class="text-zinc-500 font-normal ml-1 tabular-nums">({{ dashboard.sites.length }})</span>
        </h1>
        <span class="text-[11px] text-zinc-500 tabular-nums">
          Обновлено: {{ dashboard.updated_at || '—' }}
        </span>
      </div>

      <div class="grid grid-cols-5 gap-3">
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2.5">
          <div class="text-[11px] text-zinc-400">Общий хешрейт</div>
          <div class="text-lg font-semibold text-zinc-100 tabular-nums">
            {{ (dashboard.total_hash_th / 1000).toFixed(2) }} <span class="text-xs text-zinc-400 font-normal">PH/s</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2.5">
          <div class="text-[11px] text-zinc-400">Мощность</div>
          <div class="text-lg font-semibold text-zinc-100 tabular-nums">
            {{ (dashboard.total_power_kw / 1000).toFixed(2) }} <span class="text-xs text-zinc-400 font-normal">MW</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2.5">
          <div class="text-[11px] text-zinc-400">Эффективность</div>
          <div class="text-lg font-semibold text-zinc-100 tabular-nums">
            {{ dashboard.efficiency_j_th.toFixed(1) }} <span class="text-xs text-zinc-400 font-normal">J/TH</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2.5">
          <div class="text-[11px] text-zinc-400">Онлайн</div>
          <div class="text-lg font-semibold text-zinc-100 tabular-nums">
            {{ dashboard.active_count }} <span class="text-xs text-zinc-500 font-normal">/ {{ dashboard.total_count }}</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2.5">
          <div class="text-[11px] text-zinc-400">Алармы / Оффлайн</div>
          <div class="text-lg font-semibold tabular-nums" :class="dashboard.alarm_count > 0 ? 'text-red-400' : 'text-zinc-100'">
            {{ dashboard.alarm_count }} <span class="text-xs text-zinc-500 font-normal">/ {{ dashboard.offline_count }}</span>
          </div>
        </div>
      </div>

      <div class="mt-3">
        <MetricsChart :points="dashboard.history" unit-mode="ph" />
      </div>
    </header>

    <!-- Filters -->
    <div class="px-6 py-3 flex items-center justify-between gap-3 border-b border-zinc-800/80 shrink-0">
      <div class="flex items-center gap-1.5 flex-wrap">
        <button
          v-for="pill in [
            { id: 'all', label: 'Все', count: counts.all },
            { id: 'alarms', label: 'Алармы', count: counts.alarms },
            { id: 'bs', label: 'БС', count: counts.bs },
            { id: 'stale', label: 'Stale', count: counts.stale },
            { id: 'healthy', label: 'Норма', count: counts.healthy },
          ]"
          :key="pill.id"
          @click="filter = pill.id as FilterMode"
          class="px-2.5 py-1 rounded-full text-xs border transition-colors tabular-nums"
          :class="
            filter === pill.id
              ? 'bg-zinc-800 border-zinc-600 text-zinc-100'
              : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200'
          "
        >
          {{ pill.label }} <span class="text-zinc-500 ml-0.5">{{ pill.count }}</span>
        </button>
      </div>

      <div class="relative w-56">
        <Search class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2" />
        <input
          v-model="search"
          type="text"
          placeholder="Поиск площадки..."
          class="w-full h-8 pl-8 pr-2.5 rounded-md bg-zinc-900 border border-zinc-800 text-xs text-zinc-200 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-600"
        />
      </div>
    </div>

    <!-- Table -->
    <div class="flex-1 overflow-auto px-6 py-3">
      <table class="w-full border-collapse text-xs">
        <thead class="sticky top-0 bg-zinc-950 z-10 text-zinc-400 border-b border-zinc-800">
          <tr>
            <th class="py-2.5 px-2 text-left font-medium w-8"></th>
            <th class="py-2.5 px-2 text-left font-medium cursor-pointer hover:text-zinc-200" @click="toggleSort('name')">
              <span class="inline-flex items-center gap-1">Площадка <ArrowUpDown class="w-3 h-3" /></span>
            </th>
            <th class="py-2.5 px-2 text-right font-medium">Онлайн</th>
            <th class="py-2.5 px-2 text-right font-medium cursor-pointer hover:text-zinc-200" @click="toggleSort('hash')">
              <span class="inline-flex items-center gap-1 justify-end">Хешрейт <ArrowUpDown class="w-3 h-3" /></span>
            </th>
            <th class="py-2.5 px-2 text-right font-medium cursor-pointer hover:text-zinc-200" @click="toggleSort('power')">
              <span class="inline-flex items-center gap-1 justify-end">Мощность <ArrowUpDown class="w-3 h-3" /></span>
            </th>
            <th class="py-2.5 px-2 text-right font-medium">Эфф.</th>
            <th class="py-2.5 px-2 text-right font-medium">Алармы</th>
            <th class="py-2.5 px-2 text-right font-medium cursor-pointer hover:text-zinc-200" @click="toggleSort('temp')">
              <span class="inline-flex items-center gap-1 justify-end">Макс. °C <ArrowUpDown class="w-3 h-3" /></span>
            </th>
            <th class="py-2.5 px-2 text-left font-medium pl-4">Состояние</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-zinc-800/70">
          <tr
            v-for="s in rows"
            :key="s.id"
            @click="emit('select-site', s.id)"
            class="h-10 hover:bg-zinc-900/90 cursor-pointer transition-colors"
          >
            <td class="px-2">
              <span class="block w-2 h-2 rounded-full" :class="statusDot(s)" />
            </td>
            <td class="px-2 font-medium text-zinc-100">
              <span>{{ s.name }}</span>
              <span
                class="ml-2 px-1.5 py-0.5 rounded text-[10px] font-medium border"
                :class="
                  s.vpn_mode === 'local'
                    ? 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
                    : 'bg-sky-500/10 text-sky-300 border-sky-500/30'
                "
              >
                {{ s.vpn_mode === 'local' ? 'LAN' : 'Relay' }}
              </span>
            </td>
            <td class="px-2 text-right tabular-nums text-zinc-300">
              {{ s.active_count }} / {{ s.total_count }}
            </td>
            <td class="px-2 text-right tabular-nums text-zinc-200">{{ s.total_ph.toFixed(2) }} PH/s</td>
            <td class="px-2 text-right tabular-nums text-zinc-300">{{ s.total_kw.toFixed(1) }} kW</td>
            <td class="px-2 text-right tabular-nums text-zinc-400">{{ siteEfficiency(s) }}</td>
            <td class="px-2 text-right tabular-nums" :class="s.alarm_count > 0 ? 'text-red-400 font-medium' : 'text-zinc-500'">
              {{ s.alarm_count }}
            </td>
            <td
              class="px-2 text-right tabular-nums"
              :class="siteMaxTemp(s) >= 75 ? 'text-amber-400' : 'text-zinc-300'"
            >
              {{ siteMaxTemp(s) > 0 ? `${siteMaxTemp(s).toFixed(1)}°C` : '—' }}
            </td>
            <td class="px-2 pl-4">
              <span v-if="s.whitelist_active" class="px-1.5 py-0.5 rounded text-[10px] bg-purple-500/15 text-purple-300 border border-purple-500/30">
                БС
              </span>
              <span v-else-if="s.is_stale" class="text-amber-400 text-[11px]">
                {{ s.stale_reason || 'stale' }}
              </span>
              <span v-else class="text-emerald-400/90 text-[11px]">OK</span>
            </td>
          </tr>
          <tr v-if="rows.length === 0">
            <td colspan="9" class="py-10 text-center text-zinc-500">Нет площадок по выбранному фильтру</td>
          </tr>
        </tbody>
      </table>
    </div>
  </div>
</template>