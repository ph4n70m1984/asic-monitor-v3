<script setup lang="ts">
import { computed, ref } from 'vue';
import type { MinerView, ScanProgressEvent, SiteGroupView, ThresholdProfile } from '../api/tauri';
import MetricsChart from './MetricsChart.vue';
import { ChevronLeft, Fan, Pause, Play, RefreshCw, RotateCw, Search } from 'lucide-vue-next';

const props = defineProps<{
  site: SiteGroupView;
  selectedIp: string | null;
  profiles: ThresholdProfile[];
  scanProgress?: ScanProgressEvent | null;
}>();

const emit = defineEmits<{
  (e: 'back'): void;
  (e: 'rescan'): void;
  (e: 'select-miner', miner: MinerView): void;
  (e: 'bulk-action', payload: { ips: string[]; action: 'pause' | 'resume' | 'restart' }): void;
  (e: 'bulk-profile', payload: { targets: string[]; profileId: string }): void;
}>();

type MinerFilter = 'all' | 'alarms' | 'hot' | 'offline' | 'paused';

const filter = ref<MinerFilter>('all');
const search = ref('');
const checkedIps = ref<Set<string>>(new Set());
const bulkProfileId = ref('');

const isScanning = computed(
  () => props.scanProgress?.phase === 'scanning' || props.scanProgress?.phase === 'polling'
);

const scanPercent = computed(() => {
  const sp = props.scanProgress;
  if (!sp || !sp.total || sp.total <= 0) return null;
  return Math.min(100, Math.round((sp.done / sp.total) * 100));
});

const filteredMiners = computed(() => {
  const q = search.value.trim().toLowerCase();
  return props.site.miners.filter((m) => {
    if (filter.value === 'alarms' && !m.is_alarm) return false;
    if (filter.value === 'hot' && !m.is_hot) return false;
    if (filter.value === 'offline' && m.online) return false;
    if (filter.value === 'paused' && (m.is_mining || !m.online)) return false;
    if (
      q &&
      !m.ip.toLowerCase().includes(q) &&
      !m.worker.toLowerCase().includes(q) &&
      !m.model.toLowerCase().includes(q) &&
      !m.mac.toLowerCase().includes(q)
    ) {
      return false;
    }
    return true;
  });
});

const allChecked = computed(
  () => filteredMiners.value.length > 0 && filteredMiners.value.every((m) => checkedIps.value.has(m.ip))
);

function toggleAll() {
  if (allChecked.value) {
    checkedIps.value = new Set();
  } else {
    checkedIps.value = new Set(filteredMiners.value.map((m) => m.ip));
  }
}

function toggleOne(ip: string) {
  const next = new Set(checkedIps.value);
  if (next.has(ip)) next.delete(ip);
  else next.add(ip);
  checkedIps.value = next;
}

function runBulk(action: 'pause' | 'resume' | 'restart') {
  const ips = Array.from(checkedIps.value);
  if (!ips.length) return;
  emit('bulk-action', { ips, action });
  checkedIps.value = new Set();
}

function applyBulkProfile() {
  const ips = Array.from(checkedIps.value);
  if (!ips.length) return;
  const targets = props.site.miners
    .filter((m) => checkedIps.value.has(m.ip))
    .map((m) => (m.mac?.trim() ? m.mac.trim() : m.ip));
  emit('bulk-profile', { targets, profileId: bulkProfileId.value });
  checkedIps.value = new Set();
}

function siteEfficiency() {
  if (props.site.total_ph <= 0) return '—';
  return `${(props.site.total_kw / props.site.total_ph).toFixed(1)}`;
}

function fanStats(m: MinerView) {
  const rpms = m.fan_rpms ?? [];
  const total = rpms.length;
  const active = rpms.filter((r) => r > 0).length;
  const hasFault = m.online && total > 0 && active < total;
  const title = total > 0 ? rpms.map((r, i) => `Fan ${i + 1}: ${r} RPM`).join('\n') : 'Нет данных';
  return { active, total, hasFault, title };
}
</script>

<template>
  <div class="flex-1 flex flex-col min-w-0 bg-zinc-950 relative">
    <!-- Top bar + KPI -->
    <header class="px-6 py-4 bg-zinc-900/60 border-b border-zinc-800 shrink-0">
      <div class="flex items-center justify-between mb-3">
        <div class="flex items-center gap-2.5">
          <button
            @click="emit('back')"
            class="p-1 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800 transition-colors"
            title="К списку площадок"
          >
            <ChevronLeft class="w-4 h-4" />
          </button>
          <h1 class="text-base font-semibold text-zinc-100">{{ site.name }}</h1>
          <span
            v-if="site.whitelist_active"
            class="px-1.5 py-0.5 rounded text-[10px] bg-purple-500/15 text-purple-300 border border-purple-500/30"
          >
            БС
          </span>
          <span
            v-if="site.is_stale"
            class="px-1.5 py-0.5 rounded text-[10px] bg-amber-500/15 text-amber-300 border border-amber-500/30"
          >
            {{ site.stale_reason || 'stale' }}
          </span>
        </div>

        <button
          v-if="site.vpn_mode === 'local'"
          @click="emit('rescan')"
          class="px-2.5 py-1 rounded-md text-xs border border-zinc-700 hover:border-zinc-500 bg-zinc-900 text-zinc-300 inline-flex items-center gap-1.5 transition-colors"
          title="Сбросить кэш IP и пересканировать подсеть"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': isScanning }" />
          Пересканировать LAN
        </button>
      </div>

      <div class="grid grid-cols-5 gap-3">
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2">
          <div class="text-[11px] text-zinc-400">Хешрейт</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ site.total_ph.toFixed(2) }} <span class="text-xs text-zinc-400 font-normal">PH/s</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2">
          <div class="text-[11px] text-zinc-400">Мощность</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ site.total_kw.toFixed(1) }} <span class="text-xs text-zinc-400 font-normal">kW</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2">
          <div class="text-[11px] text-zinc-400">Эфф.</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ siteEfficiency() }} <span class="text-xs text-zinc-400 font-normal">J/TH</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2">
          <div class="text-[11px] text-zinc-400">Онлайн</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ site.active_count }} <span class="text-xs text-zinc-500 font-normal">/ {{ site.total_count }}</span>
          </div>
        </div>
        <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-3.5 py-2">
          <div class="text-[11px] text-zinc-400">Алармы</div>
          <div class="text-base font-semibold tabular-nums" :class="site.alarm_count > 0 ? 'text-red-400' : 'text-zinc-100'">
            {{ site.alarm_count }}
          </div>
        </div>
      </div>

      <div class="mt-3">
        <MetricsChart :points="site.history" unit-mode="th" />
      </div>

      <!-- Scan Progress Bar -->
      <div
        v-if="isScanning && scanProgress"
        class="mt-3 space-y-1"
      >
        <div class="flex items-center justify-between text-[11px] text-zinc-400">
          <span class="truncate">{{ scanProgress.message || 'Сканирование сети...' }}</span>
          <span v-if="scanPercent !== null" class="tabular-nums text-zinc-300">
            {{ scanProgress.done }} / {{ scanProgress.total }} ({{ scanPercent }}%)
          </span>
        </div>
        <div class="h-1.5 w-full rounded-full bg-zinc-800 overflow-hidden">
          <div
            v-if="scanPercent !== null"
            class="h-full bg-emerald-500 transition-all duration-200"
            :style="{ width: `${scanPercent}%` }"
          />
          <div
            v-else
            class="h-full w-1/3 bg-emerald-500/90 rounded-full animate-pulse"
          />
        </div>
      </div>
    </header>

    <!-- Pills + search -->
    <div class="px-6 py-3 flex items-center justify-between gap-3 border-b border-zinc-800/80 shrink-0">
      <div class="flex items-center gap-1.5 flex-wrap">
        <button
          v-for="pill in [
            { id: 'all', label: 'Все', count: site.total_count },
            { id: 'alarms', label: 'Алармы', count: site.alarm_count },
            { id: 'hot', label: 'Горячие', count: site.hot_count },
            { id: 'offline', label: 'Оффлайн', count: site.offline_count },
            { id: 'paused', label: 'Пауза', count: site.paused_count },
          ]"
          :key="pill.id"
          @click="filter = pill.id as MinerFilter"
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
          placeholder="IP, воркер, MAC..."
          class="w-full h-8 pl-8 pr-2.5 rounded-md bg-zinc-900 border border-zinc-800 text-xs text-zinc-200 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-600"
        />
      </div>
    </div>

    <!-- Miners Table -->
    <div class="flex-1 overflow-auto px-6 pb-20">
      <table class="w-full border-separate border-spacing-0 text-xs">
        <thead>
          <tr>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 w-8 text-left">
              <input type="checkbox" :checked="allChecked" @change="toggleAll" class="accent-zinc-400" />
            </th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-left font-medium text-zinc-400">IP</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-left font-medium text-zinc-400">Воркер</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-left font-medium text-zinc-400">Модель</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-right font-medium text-zinc-400">TH/s</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-right font-medium text-zinc-400">Темп.</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-center font-medium text-zinc-400">Платы</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-center font-medium text-zinc-400">Кулеры</th>
            <th class="sticky top-0 z-20 bg-zinc-950 border-b border-zinc-800 py-2.5 px-2 text-left font-medium text-zinc-400 pl-3">Статус</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-zinc-800/70">
          <tr
            v-for="m in filteredMiners"
            :key="m.ip"
            @click="emit('select-miner', m)"
            class="h-10 cursor-pointer transition-colors"
            :class="selectedIp === m.ip ? 'bg-zinc-800/80' : 'hover:bg-zinc-900/90'"
          >
            <td class="px-2" @click.stop>
              <input
                type="checkbox"
                :checked="checkedIps.has(m.ip)"
                @change="toggleOne(m.ip)"
                class="accent-zinc-400"
              />
            </td>
            <td class="px-2 tabular-nums text-zinc-200">{{ m.ip }}</td>
            <td class="px-2 text-zinc-300 font-medium">{{ m.worker }}</td>
            <td class="px-2 text-zinc-400">
              <span>{{ m.model || m.make || '—' }}</span>
              <span
                v-if="m.cooling === 'hydro'"
                class="ml-1.5 px-1 py-0.5 rounded text-[9px] font-medium bg-cyan-500/10 text-cyan-300 border border-cyan-500/30"
                title="Гидро-профиль"
              >
                H
              </span>
            </td>
            <td
              class="px-2 text-right tabular-nums"
              :class="!m.online || m.is_alarm ? 'text-red-400' : 'text-zinc-100'"
            >
              {{ m.hashrate_th.toFixed(1) }}
            </td>
            <td
              class="px-2 text-right tabular-nums"
              :class="m.is_hot ? 'text-amber-400' : 'text-zinc-300'"
            >
              {{ m.online ? `${m.max_chip_temp.toFixed(1)}°C` : '—' }}
            </td>
            <td class="px-2">
              <div class="flex items-center justify-center gap-1">
                <span
                  v-for="(ok, idx) in (m.board_statuses.length ? m.board_statuses : [false, false, false])"
                  :key="idx"
                  class="w-2.5 h-2.5 rounded-[2px]"
                  :class="ok && m.online ? 'bg-emerald-500' : 'bg-red-500/80'"
                />
              </div>
            </td>
            <td class="px-2 text-center">
              <span
                v-if="m.online && m.fan_rpms?.length"
                class="inline-flex items-center gap-1 px-1.5 py-0.5 rounded text-[11px] tabular-nums border"
                :class="
                  fanStats(m).hasFault
                    ? 'bg-red-500/15 text-red-300 border-red-500/30 font-medium'
                    : 'bg-zinc-900 text-zinc-300 border-zinc-800'
                "
                :title="fanStats(m).title"
              >
                <Fan class="w-3 h-3" :class="fanStats(m).hasFault ? 'text-red-400' : 'text-zinc-500'" />
                {{ fanStats(m).active }}/{{ fanStats(m).total }}
              </span>
              <span v-else class="text-zinc-600 text-[11px]">—</span>
            </td>
            <td class="px-2 pl-3">
              <span v-if="!m.online" class="text-red-400 text-[11px]">Оффлайн</span>
              <span v-else-if="m.is_alarm" class="text-red-400 text-[11px]">Аларм</span>
              <span v-else-if="!m.is_mining" class="text-zinc-400 text-[11px]">Пауза</span>
              <span v-else-if="m.is_hot" class="text-amber-400 text-[11px]">Нагрев</span>
              <span v-else class="text-emerald-400/90 text-[11px]">Mining</span>
            </td>
          </tr>
          <tr v-if="filteredMiners.length === 0">
            <td colspan="9" class="py-10 text-center text-zinc-500">Нет майнеров по выбранному фильтру</td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Floating Bulk Action Bar -->
    <div
      v-if="checkedIps.size > 0"
      class="absolute bottom-11 left-1/2 -translate-x-1/2 px-3.5 py-2 rounded-xl bg-zinc-900 border border-zinc-700 shadow-2xl flex items-center gap-2.5 text-xs z-20 whitespace-nowrap max-w-[96%] overflow-x-auto"
    >
      <span class="text-zinc-300 tabular-nums shrink-0 whitespace-nowrap">
        Выбрано: {{ checkedIps.size }}
      </span>
      <div class="h-4 w-px bg-zinc-700 shrink-0" />
      <button
        @click="runBulk('pause')"
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-zinc-800 hover:bg-zinc-700 text-zinc-100 shrink-0 whitespace-nowrap"
      >
        <Pause class="w-3 h-3" /> Пауза
      </button>
      <button
        @click="runBulk('resume')"
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-zinc-800 hover:bg-zinc-700 text-zinc-100 shrink-0 whitespace-nowrap"
      >
        <Play class="w-3 h-3" /> Старт
      </button>
      <button
        @click="runBulk('restart')"
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-md bg-zinc-800 hover:bg-zinc-700 text-zinc-100 shrink-0 whitespace-nowrap"
      >
        <RotateCw class="w-3 h-3" /> Рестарт
      </button>
      <div class="h-4 w-px bg-zinc-700 shrink-0" />
      <select
        v-model="bulkProfileId"
        class="h-7 px-2 rounded-md bg-zinc-950 border border-zinc-700 text-zinc-200 text-xs shrink-0 focus:outline-none focus:border-zinc-500"
      >
        <option value="">Авто (по модели)</option>
        <option v-for="p in profiles" :key="p.id" :value="p.id">
          {{ p.name }} ({{ p.cooling }})
        </option>
      </select>
      <button
        @click="applyBulkProfile"
        class="px-2.5 py-1 rounded-md bg-emerald-600 hover:bg-emerald-500 text-white shrink-0 whitespace-nowrap"
      >
        Применить
      </button>
    </div>
  </div>
</template>