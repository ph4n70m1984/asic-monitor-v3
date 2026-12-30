<script setup lang="ts">
import { ref, watch } from 'vue';
import type { MinerView, PoolEntry, ThresholdProfile } from '../api/tauri';
import { X, Pause, Play, RotateCw, Copy, Globe } from 'lucide-vue-next';

const props = defineProps<{
  miner: MinerView | null;
  profiles: ThresholdProfile[];
  busy?: boolean;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'control', action: 'pause' | 'resume' | 'restart'): void;
  (e: 'set-pools', pools: PoolEntry[]): void;
  (e: 'set-profile', profileId: string): void;
}>();

const showPoolForm = ref(false);
const poolUrl = ref('');
const poolUser = ref('');
const poolPass = ref('x');
const selectedProfileId = ref('');

watch(
  () => props.miner,
  (m) => {
    selectedProfileId.value = m?.profile_id ?? '';
  },
  { immediate: true }
);

function onProfileChange() {
  emit('set-profile', selectedProfileId.value);
}

function formatUptime(sec: number) {
  if (!sec || sec <= 0) return '—';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}д ${h}ч`;
  return `${h}ч ${m}м`;
}

async function copyInfo() {
  if (!props.miner) return;
  const text = `${props.miner.worker} | ${props.miner.ip} | ${props.miner.mac} | ${props.miner.model} | ${props.miner.hashrate_th.toFixed(1)} TH/s`;
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // ignore
  }
}

function submitPool() {
  if (!poolUrl.value.trim() || !poolUser.value.trim()) return;
  emit('set-pools', [
    { url: poolUrl.value.trim(), user: poolUser.value.trim(), password: poolPass.value || 'x' },
  ]);
  showPoolForm.value = false;
}
</script>

<template>
  <aside
    v-if="miner"
    class="w-[440px] shrink-0 h-full bg-zinc-900 border-l border-zinc-800 flex flex-col overflow-hidden"
  >
    <!-- Header -->
    <div class="h-14 px-5 flex items-center justify-between border-b border-zinc-800 shrink-0">
      <div class="min-w-0">
        <div class="text-sm font-semibold text-zinc-100 truncate">
          {{ miner.ip }} · {{ miner.worker }}
        </div>
        <div class="text-[11px] text-zinc-400 truncate">{{ miner.model || miner.make }}</div>
      </div>
      <button
        @click="emit('close')"
        class="p-1.5 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800"
      >
        <X class="w-4 h-4" />
      </button>
    </div>

    <!-- Body -->
    <div class="flex-1 overflow-y-auto p-5 space-y-5">
      <!-- Live Metrics -->
      <div class="grid grid-cols-3 gap-2.5">
        <div class="bg-zinc-950 border border-zinc-800 rounded-lg p-3">
          <div class="text-[10px] text-zinc-500">Хешрейт</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ miner.hashrate_th.toFixed(1) }} <span class="text-[10px] text-zinc-400">TH/s</span>
          </div>
        </div>
        <div class="bg-zinc-950 border border-zinc-800 rounded-lg p-3">
          <div class="text-[10px] text-zinc-500">Макс. темп.</div>
          <div
            class="text-base font-semibold tabular-nums"
            :class="miner.is_hot ? 'text-amber-400' : 'text-zinc-100'"
          >
            {{ miner.online ? `${miner.max_chip_temp.toFixed(1)}°C` : '—' }}
          </div>
        </div>
        <div class="bg-zinc-950 border border-zinc-800 rounded-lg p-3">
          <div class="text-[10px] text-zinc-500">Мощность</div>
          <div class="text-base font-semibold text-zinc-100 tabular-nums">
            {{ miner.online ? Math.round(miner.power_w) : '—' }} <span class="text-[10px] text-zinc-400">W</span>
          </div>
        </div>
      </div>

      <!-- Details -->
      <div class="bg-zinc-950 border border-zinc-800 rounded-lg divide-y divide-zinc-800/70 text-xs">
        <div class="px-3.5 py-2 flex justify-between items-center gap-3">
          <span class="text-zinc-500 shrink-0">Профиль порогов</span>
          <div class="flex items-center gap-1.5 min-w-0">
            <select
              v-model="selectedProfileId"
              :disabled="busy"
              @change="onProfileChange"
              class="h-7 px-2 rounded bg-zinc-900 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
            >
              <option value="">Авто (по модели)</option>
              <option v-for="p in profiles" :key="p.id" :value="p.id">
                {{ p.name }} ({{ p.cooling }})
              </option>
            </select>
            <span
              v-if="miner.cooling === 'hydro'"
              class="px-1 py-0.5 rounded text-[9px] font-medium bg-cyan-500/10 text-cyan-300 border border-cyan-500/30 shrink-0"
            >
              Hydro
            </span>
          </div>
        </div>
        <div class="px-3.5 py-2 flex justify-between">
          <span class="text-zinc-500">MAC</span>
          <span class="text-zinc-200 tabular-nums">{{ miner.mac || '—' }}</span>
        </div>
        <div class="px-3.5 py-2 flex justify-between">
          <span class="text-zinc-500">Пул</span>
          <span class="text-zinc-200 truncate max-w-[240px]" :title="miner.pool_url">{{ miner.pool_url || '—' }}</span>
        </div>
        <div class="px-3.5 py-2 flex justify-between items-center">
          <span class="text-zinc-500">Платы</span>
          <div class="flex items-center gap-1.5">
            <span
              v-for="(ok, idx) in miner.board_statuses"
              :key="idx"
              class="w-3 h-3 rounded-[2px]"
              :class="ok && miner.online ? 'bg-emerald-500' : 'bg-red-500/80'"
            />
            <span class="text-zinc-400 tabular-nums ml-1">
              {{ miner.active_boards }}/{{ miner.total_boards }}
            </span>
          </div>
        </div>
        <div class="px-3.5 py-2 flex justify-between">
          <span class="text-zinc-500">Аптайм</span>
          <span class="text-zinc-200 tabular-nums">{{ formatUptime(miner.uptime_sec) }}</span>
        </div>
        <div v-if="miner.last_error" class="px-3.5 py-2 flex justify-between gap-3">
          <span class="text-zinc-500 shrink-0">Ошибка</span>
          <span class="text-red-400 text-right break-all">{{ miner.last_error }}</span>
        </div>
      </div>

      <!-- Change Pool inline form -->
      <div v-if="showPoolForm" class="bg-zinc-950 border border-zinc-800 rounded-lg p-3.5 space-y-2.5 text-xs">
        <div class="font-medium text-zinc-200">Смена пула</div>
        <input
          v-model="poolUrl"
          type="text"
          placeholder="stratum+tcp://..."
          class="w-full h-8 px-2.5 rounded bg-zinc-900 border border-zinc-800 text-zinc-200"
        />
        <input
          v-model="poolUser"
          type="text"
          placeholder="worker.name"
          class="w-full h-8 px-2.5 rounded bg-zinc-900 border border-zinc-800 text-zinc-200"
        />
        <input
          v-model="poolPass"
          type="text"
          placeholder="x"
          class="w-full h-8 px-2.5 rounded bg-zinc-900 border border-zinc-800 text-zinc-200"
        />
        <div class="flex justify-end gap-2 pt-1">
          <button @click="showPoolForm = false" class="px-2.5 py-1 rounded text-zinc-400 hover:text-zinc-200">
            Отмена
          </button>
          <button @click="submitPool" class="px-3 py-1 rounded bg-emerald-600 hover:bg-emerald-500 text-white">
            Применить
          </button>
        </div>
      </div>
    </div>

    <!-- Actions footer -->
    <div class="p-4 pb-12 border-t border-zinc-800 shrink-0 grid grid-cols-2 gap-2">
      <button
        :disabled="busy"
        @click="emit('control', miner.is_mining ? 'pause' : 'resume')"
        class="h-9 rounded-md bg-zinc-800 hover:bg-zinc-700 disabled:opacity-50 text-zinc-100 inline-flex items-center justify-center gap-1.5"
      >
        <component :is="miner.is_mining ? Pause : Play" class="w-3.5 h-3.5" />
        {{ miner.is_mining ? 'Пауза' : 'Старт' }}
      </button>
      <button
        :disabled="busy"
        @click="emit('control', 'restart')"
        class="h-9 rounded-md bg-zinc-800 hover:bg-zinc-700 disabled:opacity-50 text-zinc-100 inline-flex items-center justify-center gap-1.5"
      >
        <RotateCw class="w-3.5 h-3.5" />
        Рестарт
      </button>
      <button
        @click="showPoolForm = !showPoolForm"
        class="h-9 rounded-md bg-zinc-950 border border-zinc-800 hover:bg-zinc-800 text-zinc-200 inline-flex items-center justify-center gap-1.5"
      >
        <Globe class="w-3.5 h-3.5" />
        Сменить пулы
      </button>
      <button
        @click="copyInfo"
        class="h-9 rounded-md bg-zinc-950 border border-zinc-800 hover:bg-zinc-800 text-zinc-200 inline-flex items-center justify-center gap-1.5"
      >
        <Copy class="w-3.5 h-3.5" />
        Копировать
      </button>
    </div>
  </aside>
</template>