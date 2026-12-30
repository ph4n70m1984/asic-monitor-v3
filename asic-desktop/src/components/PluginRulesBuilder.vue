<script setup lang="ts">
import { ref, watch } from 'vue';
import type { SiteConfig } from '../api/tauri';
import { Plus, X } from 'lucide-vue-next';

const props = defineProps<{
  modelValue: string;
  mode: 'pool-guard' | 'power-relay' | 'auto-reboot' | 'power-scheduler';
  sites: SiteConfig[];
}>();

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void;
}>();

interface PoolRuleRow {
  siteId: string;
  pools: string;
  worker: string;
}

interface RelayRuleRow {
  siteId: string;
  protocol: 'tuya_local' | 'ewelink_lan' | string;
  ip: string;
  deviceId: string;
  localKey: string;
  channel: string;
}

interface AutoRebootRuleRow {
  siteId: string;
  minHashPct: string;
  minBoards: string;
  lowHashAction: 'restart' | 'pause' | string;
  overheatTemp: string;
  overheatAction: 'pause' | 'restart' | string;
  maxAttempts: string;
  cooldownMin: string;
  resetAfterMin: string;
}

interface SchedulerRuleRow {
  siteId: string;
  pauseTime: string;
  resumeTime: string;
  tzOffset: string;
}

const poolRows = ref<PoolRuleRow[]>([]);
const relayRows = ref<RelayRuleRow[]>([]);
const rebootRows = ref<AutoRebootRuleRow[]>([]);
const schedulerRows = ref<SchedulerRuleRow[]>([]);
let syncingFromModel = false;

function buildSerialized(): string {
  if (props.mode === 'pool-guard') {
    return poolRows.value
      .filter((r) => r.siteId.trim() || r.pools.trim() || r.worker.trim())
      .map((r) => `${r.siteId.trim()} | ${r.pools.trim()} | ${r.worker.trim()}`)
      .join('\n');
  }
  if (props.mode === 'power-relay') {
    return relayRows.value
      .filter((r) => r.siteId.trim() || r.ip.trim() || r.deviceId.trim())
      .map(
        (r) =>
          `${r.siteId.trim()} | ${r.protocol || 'tuya_local'} | ${r.ip.trim()} | ${r.deviceId.trim()} | ${r.localKey.trim()} | ${String(r.channel ?? '0').trim() || '0'}`
      )
      .join('\n');
  }
  if (props.mode === 'auto-reboot') {
    return rebootRows.value
      .filter((r) => r.siteId.trim())
      .map(
        (r) =>
          `${r.siteId.trim()} | ${r.minHashPct || '80'} | ${r.minBoards || '2'} | ${r.lowHashAction || 'restart'} | ${r.overheatTemp || '85'} | ${r.overheatAction || 'pause'} | ${r.maxAttempts || '3'} | ${r.cooldownMin || '10'} | ${r.resetAfterMin || '30'}`
      )
      .join('\n');
  }
  return schedulerRows.value
    .filter((r) => r.siteId.trim() || r.pauseTime.trim() || r.resumeTime.trim())
    .map(
      (r) =>
        `${r.siteId.trim()} | ${r.pauseTime.trim() || '17:00'} | ${r.resumeTime.trim() || '23:00'} | ${r.tzOffset || '3'}`
    )
    .join('\n');
}

function parseFromModel(raw: string) {
  syncingFromModel = true;
  const lines = (raw ?? '')
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith('#'));

  if (props.mode === 'pool-guard') {
    poolRows.value = lines.map((line) => {
      const p = line.split('|').map((s) => s.trim());
      return { siteId: p[0] ?? '', pools: p[1] ?? '', worker: p[2] ?? '' };
    });
  } else if (props.mode === 'power-relay') {
    relayRows.value = lines.map((line) => {
      const p = line.split('|').map((s) => s.trim());
      return {
        siteId: p[0] ?? '',
        protocol: p[1] || 'tuya_local',
        ip: p[2] ?? '',
        deviceId: p[3] ?? '',
        localKey: p[4] ?? '',
        channel: p[5] ?? '0',
      };
    });
  } else if (props.mode === 'auto-reboot') {
    rebootRows.value = lines.map((line) => {
      const p = line.split('|').map((s) => s.trim());
      return {
        siteId: p[0] ?? '',
        minHashPct: p[1] ?? '80',
        minBoards: p[2] ?? '2',
        lowHashAction: p[3] || 'restart',
        overheatTemp: p[4] ?? '85',
        overheatAction: p[5] || 'pause',
        maxAttempts: p[6] ?? '3',
        cooldownMin: p[7] ?? '10',
        resetAfterMin: p[8] ?? '30',
      };
    });
  } else {
    schedulerRows.value = lines.map((line) => {
      const p = line.split('|').map((s) => s.trim());
      return {
        siteId: p[0] ?? '',
        pauseTime: p[1] ?? '17:00',
        resumeTime: p[2] ?? '23:00',
        tzOffset: p[3] ?? '3',
      };
    });
  }
  syncingFromModel = false;
}

function serializeToModel() {
  if (syncingFromModel) return;
  emit('update:modelValue', buildSerialized());
}

watch(
  () => props.modelValue,
  (val) => {
    if ((val ?? '').trim() !== buildSerialized().trim()) {
      parseFromModel(val ?? '');
    }
  },
  { immediate: true }
);

function addPoolRow() {
  poolRows.value.push({ siteId: props.sites[0]?.id ?? '', pools: '', worker: '' });
  serializeToModel();
}

function addRelayRow() {
  relayRows.value.push({
    siteId: props.sites[0]?.id ?? '',
    protocol: 'tuya_local',
    ip: '',
    deviceId: '',
    localKey: '',
    channel: '0',
  });
  serializeToModel();
}

function addRebootRow() {
  rebootRows.value.push({
    siteId: props.sites[0]?.id ?? '*',
    minHashPct: '80',
    minBoards: '2',
    lowHashAction: 'restart',
    overheatTemp: '85',
    overheatAction: 'pause',
    maxAttempts: '3',
    cooldownMin: '10',
    resetAfterMin: '30',
  });
  serializeToModel();
}

function addSchedulerRow() {
  schedulerRows.value.push({
    siteId: props.sites[0]?.id ?? '*',
    pauseTime: '17:00',
    resumeTime: '23:00',
    tzOffset: '3',
  });
  serializeToModel();
}
</script>

<template>
  <!-- 1. Конструктор для pool-guard -->
  <div v-if="mode === 'pool-guard'" class="space-y-2.5">
    <div
      v-for="(row, idx) in poolRows"
      :key="idx"
      class="p-2.5 rounded-xl bg-zinc-900 border border-zinc-800 space-y-2"
    >
      <div class="flex items-center gap-2">
        <select
          v-model="row.siteId"
          @change="serializeToModel"
          class="flex-1 h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        >
          <option value="">— Выберите площадку —</option>
          <option value="*">* (Все площадки)</option>
          <option v-for="s in sites" :key="s.id" :value="s.id">
            {{ s.name || s.id }} ({{ s.id }})
          </option>
        </select>
        <button
          type="button"
          @click="poolRows.splice(idx, 1); serializeToModel()"
          class="w-7 h-7 rounded-lg inline-flex items-center justify-center text-red-400 hover:bg-red-500/15 transition-colors shrink-0"
          title="Удалить правило"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <label class="block space-y-1">
        <span class="text-[10px] uppercase tracking-wide text-zinc-500">Разрешённые пулы (через запятую)</span>
        <input
          v-model="row.pools"
          @input="serializeToModel"
          placeholder="trustpool.cc, emcd.io"
          class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        />
      </label>

      <label class="block space-y-1">
        <span class="text-[10px] uppercase tracking-wide text-zinc-500">Префикс или имя воркера</span>
        <input
          v-model="row.worker"
          @input="serializeToModel"
          placeholder="WorkerName."
          class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        />
      </label>
    </div>

    <button
      type="button"
      @click="addPoolRow"
      class="w-full h-9 rounded-xl border border-dashed border-zinc-700 hover:border-emerald-500/60 text-xs text-emerald-400 hover:text-emerald-300 inline-flex items-center justify-center gap-1.5 transition-colors"
    >
      <Plus class="w-3.5 h-3.5" /> Добавить правило
    </button>
  </div>

  <!-- 2. Конструктор для power-relay -->
  <div v-else-if="mode === 'power-relay'" class="space-y-2.5">
    <div
      v-for="(row, idx) in relayRows"
      :key="idx"
      class="p-2.5 rounded-xl bg-zinc-900 border border-zinc-800 space-y-2"
    >
      <div class="flex items-center gap-2">
        <select
          v-model="row.siteId"
          @change="serializeToModel"
          class="flex-1 h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        >
          <option value="">— Площадка —</option>
          <option v-for="s in sites" :key="s.id" :value="s.id">
            {{ s.name || s.id }}
          </option>
        </select>
        <select
          v-model="row.protocol"
          @change="serializeToModel"
          class="w-36 h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        >
          <option value="tuya_local">Smart Life (Tuya)</option>
          <option value="ewelink_lan">eWeLink LAN</option>
        </select>
        <button
          type="button"
          @click="relayRows.splice(idx, 1); serializeToModel()"
          class="w-7 h-7 rounded-lg inline-flex items-center justify-center text-red-400 hover:bg-red-500/15 transition-colors shrink-0"
          title="Удалить автомат"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <div class="grid grid-cols-2 gap-2">
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">IP автомата</span>
          <input
            v-model="row.ip"
            @input="serializeToModel"
            placeholder="192.168.1.50"
            class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Device ID</span>
          <input
            v-model="row.deviceId"
            @input="serializeToModel"
            placeholder="bf123456"
            class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
          />
        </label>
      </div>

      <div class="grid grid-cols-3 gap-2">
        <label class="space-y-1 col-span-2">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Local Key</span>
          <input
            v-model="row.localKey"
            @input="serializeToModel"
            placeholder="localkey123"
            class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Канал</span>
          <input
            v-model="row.channel"
            @input="serializeToModel"
            type="number"
            min="0"
            class="w-full h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
      </div>
    </div>

    <button
      type="button"
      @click="addRelayRow"
      class="w-full h-9 rounded-xl border border-dashed border-zinc-700 hover:border-emerald-500/60 text-xs text-emerald-400 hover:text-emerald-300 inline-flex items-center justify-center gap-1.5 transition-colors"
    >
      <Plus class="w-3.5 h-3.5" /> Добавить умный автомат
    </button>
  </div>

  <!-- 3. Конструктор для auto-reboot -->
  <div v-else-if="mode === 'auto-reboot'" class="space-y-2.5">
    <div
      v-for="(row, idx) in rebootRows"
      :key="idx"
      class="p-2.5 rounded-xl bg-zinc-900 border border-zinc-800 space-y-2"
    >
      <div class="flex items-center gap-2">
        <select
          v-model="row.siteId"
          @change="serializeToModel"
          class="flex-1 h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        >
          <option value="">— Выберите площадку —</option>
          <option value="*">* (Все площадки)</option>
          <option v-for="s in sites" :key="s.id" :value="s.id">
            {{ s.name || s.id }} ({{ s.id }})
          </option>
        </select>
        <button
          type="button"
          @click="rebootRows.splice(idx, 1); serializeToModel()"
          class="w-7 h-7 rounded-lg inline-flex items-center justify-center text-red-400 hover:bg-red-500/15 transition-colors shrink-0"
          title="Удалить правило"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <div class="grid grid-cols-3 gap-2">
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Мин. TH (%)</span>
          <input
            v-model="row.minHashPct"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Мин. плат</span>
          <input
            v-model="row.minBoards"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">При просадке</span>
          <select
            v-model="row.lowHashAction"
            @change="serializeToModel"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
          >
            <option value="restart">Рестарт</option>
            <option value="pause">Пауза</option>
          </select>
        </label>
      </div>

      <div class="grid grid-cols-2 gap-2">
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Перегрев (°C)</span>
          <input
            v-model="row.overheatTemp"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">При перегреве</span>
          <select
            v-model="row.overheatAction"
            @change="serializeToModel"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
          >
            <option value="pause">Пауза</option>
            <option value="restart">Рестарт</option>
          </select>
        </label>
      </div>

      <div class="grid grid-cols-3 gap-2">
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Попыток</span>
          <input
            v-model="row.maxAttempts"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Кулдаун (м)</span>
          <input
            v-model="row.cooldownMin"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Сброс (м)</span>
          <input
            v-model="row.resetAfterMin"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
      </div>
    </div>

    <button
      type="button"
      @click="addRebootRow"
      class="w-full h-9 rounded-xl border border-dashed border-zinc-700 hover:border-emerald-500/60 text-xs text-emerald-400 hover:text-emerald-300 inline-flex items-center justify-center gap-1.5 transition-colors"
    >
      <Plus class="w-3.5 h-3.5" /> Добавить правило для площадки
    </button>
  </div>

  <!-- 4. Конструктор для power-scheduler -->
  <div v-else class="space-y-2.5">
    <div
      v-for="(row, idx) in schedulerRows"
      :key="idx"
      class="p-2.5 rounded-xl bg-zinc-900 border border-zinc-800 space-y-2"
    >
      <div class="flex items-center gap-2">
        <select
          v-model="row.siteId"
          @change="serializeToModel"
          class="flex-1 h-8 px-2.5 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs focus:outline-none focus:border-zinc-600"
        >
          <option value="">— Выберите площадку —</option>
          <option value="*">* (Все площадки)</option>
          <option v-for="s in sites" :key="s.id" :value="s.id">
            {{ s.name || s.id }} ({{ s.id }})
          </option>
        </select>
        <button
          type="button"
          @click="schedulerRows.splice(idx, 1); serializeToModel()"
          class="w-7 h-7 rounded-lg inline-flex items-center justify-center text-red-400 hover:bg-red-500/15 transition-colors shrink-0"
          title="Удалить расписание"
        >
          <X class="w-3.5 h-3.5" />
        </button>
      </div>

      <div class="grid grid-cols-3 gap-2">
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Стоп (ЧЧ:ММ)</span>
          <input
            v-model="row.pauseTime"
            @input="serializeToModel"
            placeholder="17:00"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">Старт (ЧЧ:ММ)</span>
          <input
            v-model="row.resumeTime"
            @input="serializeToModel"
            placeholder="23:00"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
        <label class="space-y-1">
          <span class="text-[10px] uppercase tracking-wide text-zinc-500">UTC смещение</span>
          <input
            v-model="row.tzOffset"
            @input="serializeToModel"
            type="number"
            class="w-full h-8 px-2 rounded-lg bg-zinc-950 border border-zinc-800 text-zinc-200 text-xs tabular-nums focus:outline-none focus:border-zinc-600"
          />
        </label>
      </div>
    </div>

    <button
      type="button"
      @click="addSchedulerRow"
      class="w-full h-9 rounded-xl border border-dashed border-zinc-700 hover:border-emerald-500/60 text-xs text-emerald-400 hover:text-emerald-300 inline-flex items-center justify-center gap-1.5 transition-colors"
    >
      <Plus class="w-3.5 h-3.5" /> Добавить расписание для площадки
    </button>
  </div>
</template>