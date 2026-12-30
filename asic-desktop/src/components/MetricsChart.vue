<script setup lang="ts">
import { computed, ref } from 'vue';
import type { MetricPoint } from '../api/tauri';

const props = defineProps<{
  points: MetricPoint[];
  unitMode?: 'ph' | 'th';
  height?: number;
}>();

type SeriesKey = 'hash' | 'power' | 'temp';
const active = ref<SeriesKey>('hash');
const hoverIdx = ref<number | null>(null);

const w = 800;
const h = computed(() => props.height ?? 110);
const padX = 8;
const padY = 12;

const seriesMeta = computed(() => {
  if (active.value === 'power') {
    return {
      label: 'Мощность',
      unit: 'kW',
      color: '#f59e0b',
      fill: 'rgba(245, 158, 11, 0.14)',
      get: (p: MetricPoint) => p.power_kw,
    };
  }
  if (active.value === 'temp') {
    return {
      label: 'Макс. темп.',
      unit: '°C',
      color: '#f43f5e',
      fill: 'rgba(244, 63, 94, 0.14)',
      get: (p: MetricPoint) => p.max_temp_c,
    };
  }
  const usePh = props.unitMode === 'ph';
  return {
    label: 'Хешрейт',
    unit: usePh ? 'PH/s' : 'TH/s',
    color: '#10b981',
    fill: 'rgba(16, 185, 129, 0.14)',
    get: (p: MetricPoint) => (usePh ? p.hash_th / 1000 : p.hash_th),
  };
});

const values = computed(() => props.points.map((p) => seriesMeta.value.get(p)));

const bounds = computed(() => {
  if (!values.value.length) return { min: 0, max: 1 };
  let min = Math.min(...values.value);
  let max = Math.max(...values.value);
  if (min === max) {
    min = Math.max(0, min - 1);
    max = max + 1;
  } else {
    const gap = (max - min) * 0.12;
    min = Math.max(0, min - gap);
    max = max + gap;
  }
  return { min, max };
});

const coords = computed(() => {
  const n = values.value.length;
  if (n === 0) return [];
  const { min, max } = bounds.value;
  const span = max - min || 1;
  const innerW = w - padX * 2;
  const innerH = h.value - padY * 2;

  return values.value.map((v, i) => {
    const x = n === 1 ? w / 2 : padX + (i / (n - 1)) * innerW;
    const y = padY + (1 - (v - min) / span) * innerH;
    return { x, y, v, ts: props.points[i].ts };
  });
});

const linePath = computed(() => {
  if (coords.value.length < 2) return '';
  return coords.value
    .map((c, i) => `${i === 0 ? 'M' : 'L'} ${c.x.toFixed(1)} ${c.y.toFixed(1)}`)
    .join(' ');
});

const areaPath = computed(() => {
  if (coords.value.length < 2) return '';
  const base = h.value - padY;
  const first = coords.value[0];
  const last = coords.value[coords.value.length - 1];
  return `${linePath.value} L ${last.x.toFixed(1)} ${base} L ${first.x.toFixed(1)} ${base} Z`;
});

const hovered = computed(() =>
  hoverIdx.value !== null ? coords.value[hoverIdx.value] ?? null : null
);

const latestVal = computed(() => {
  if (!values.value.length) return null;
  return values.value[values.value.length - 1];
});

function formatTs(ts: number) {
  const d = new Date(ts * 1000);
  return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' });
}

function onMove(e: MouseEvent) {
  const rect = (e.currentTarget as SVGSVGElement).getBoundingClientRect();
  if (!rect.width || !coords.value.length) return;
  const ratio = Math.min(1, Math.max(0, (e.clientX - rect.left) / rect.width));
  hoverIdx.value = Math.round(ratio * (coords.value.length - 1));
}
</script>

<template>
  <div class="bg-zinc-900 border border-zinc-800 rounded-lg px-4 py-2.5">
    <div class="flex items-center justify-between mb-1.5 text-xs">
      <div class="flex items-center gap-1">
        <button
          v-for="tab in [
            { id: 'hash', label: 'Хешрейт' },
            { id: 'power', label: 'Мощность' },
            { id: 'temp', label: 'Темп.' },
          ]"
          :key="tab.id"
          @click="active = tab.id as SeriesKey"
          class="px-2 py-0.5 rounded text-[11px] transition-colors"
          :class="
            active === tab.id
              ? 'bg-zinc-800 text-zinc-100 font-medium'
              : 'text-zinc-500 hover:text-zinc-300'
          "
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="flex items-center gap-2 tabular-nums text-[11px]">
        <span v-if="hovered" class="text-zinc-500">{{ formatTs(hovered.ts) }}</span>
        <span class="font-medium text-zinc-200">
          <template v-if="hovered">
            {{ hovered.v.toFixed(active === 'hash' && unitMode === 'ph' ? 2 : 1) }} {{ seriesMeta.unit }}
          </template>
          <template v-else-if="latestVal !== null">
            {{ latestVal.toFixed(active === 'hash' && unitMode === 'ph' ? 2 : 1) }} {{ seriesMeta.unit }}
          </template>
          <template v-else>—</template>
        </span>
      </div>
    </div>

    <div v-if="points.length < 2" class="h-[88px] flex items-center justify-center text-[11px] text-zinc-600">
      Накапливаю точки для графика ({{ points.length }}/2)...
    </div>
    <svg
      v-else
      :viewBox="`0 0 ${w} ${h}`"
      class="w-full h-[88px] overflow-visible"
      preserveAspectRatio="none"
      @mousemove="onMove"
      @mouseleave="hoverIdx = null"
    >
      <path :d="areaPath" :fill="seriesMeta.fill" />
      <path
        :d="linePath"
        fill="none"
        :stroke="seriesMeta.color"
        stroke-width="2"
        vector-effect="non-scaling-stroke"
      />
      <line
        v-if="hovered"
        :x1="hovered.x"
        :x2="hovered.x"
        :y1="padY"
        :y2="h - padY"
        stroke="#52525b"
        stroke-dasharray="3 3"
        stroke-width="1"
        vector-effect="non-scaling-stroke"
      />
      <circle
        v-if="hovered"
        :cx="hovered.x"
        :cy="hovered.y"
        r="3.5"
        :fill="seriesMeta.color"
      />
    </svg>
  </div>
</template>