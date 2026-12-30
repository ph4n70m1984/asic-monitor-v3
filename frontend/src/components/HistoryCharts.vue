<script setup lang="ts">
import { ref, computed, watch, onMounted } from 'vue'
import { apiRequest } from '../api/client'

export type MetricKey = 'ph' | 'kw' | 'temp' | 'avg_temp' | 'fan' | 'online' | 'alarm'
export type RangeKey = '5m' | '30m' | '1h' | '3h' | '6h' | '24h' | '3d' | '7d'

const props = withDefaults(
  defineProps<{
    theme: 'dark' | 'light'
    siteId?: string
    ip?: string
    initialMetric?: MetricKey | 'all'
    initialRange?: RangeKey
  }>(),
  {
    siteId: 'all',
    ip: '',
    initialMetric: 'ph',
    initialRange: '24h',
  },
)

interface HistoryPoint {
  ts: number
  // Поля площадки
  total_ph?: number
  total_kw?: number
  online?: number | boolean
  alarm?: number
  avg_temp?: number
  max_temp?: number
  avg_fan?: number
  // Поля конкретного ASIC
  hashrate_th?: number
  power_w?: number
  max_temp_c?: number
  avg_fan_rpm?: number
}

interface MetricDef {
  key: MetricKey
  label: string
  unit: string
  color: string
  decimals: number
  getValue: (p: HistoryPoint) => number
}

const isMinerMode = computed(() => Boolean(props.ip && props.ip.trim().length > 0))

const METRICS = computed<MetricDef[]>(() => {
  if (isMinerMode.value) {
    return [
      { key: 'ph', label: 'Хешрейт', unit: 'TH/s', color: '#10b981', decimals: 1, getValue: p => p.hashrate_th ?? 0 },
      { key: 'kw', label: 'Мощность', unit: 'W', color: '#0ea5e9', decimals: 0, getValue: p => p.power_w ?? 0 },
      { key: 'temp', label: 'Макс. темп.', unit: '°C', color: '#f59e0b', decimals: 1, getValue: p => p.max_temp_c ?? 0 },
      { key: 'fan', label: 'Вентиляторы', unit: 'RPM', color: '#a855f7', decimals: 0, getValue: p => p.avg_fan_rpm ?? 0 },
      { key: 'online', label: 'Онлайн', unit: '', color: '#22c55e', decimals: 0, getValue: p => (p.online ? 1 : 0) },
    ]
  }
  return [
    { key: 'ph', label: 'Хешрейт', unit: 'PH/s', color: '#10b981', decimals: 2, getValue: p => p.total_ph ?? 0 },
    { key: 'kw', label: 'Мощность', unit: 'kW', color: '#0ea5e9', decimals: 1, getValue: p => p.total_kw ?? 0 },
    { key: 'temp', label: 'Макс. темп.', unit: '°C', color: '#f59e0b', decimals: 1, getValue: p => p.max_temp ?? 0 },
    { key: 'avg_temp', label: 'Сред. темп.', unit: '°C', color: '#fb923c', decimals: 1, getValue: p => p.avg_temp ?? 0 },
    { key: 'fan', label: 'Вентиляторы', unit: 'RPM', color: '#a855f7', decimals: 0, getValue: p => p.avg_fan ?? 0 },
    { key: 'online', label: 'Онлайн', unit: 'шт', color: '#22c55e', decimals: 0, getValue: p => (typeof p.online === 'number' ? p.online : 0) },
    { key: 'alarm', label: 'Сбои', unit: 'шт', color: '#ef4444', decimals: 0, getValue: p => p.alarm ?? 0 },
  ]
})

const ranges: { key: RangeKey; label: string }[] = [
  { key: '5m', label: '5м' },
  { key: '30m', label: '30м' },
  { key: '1h', label: '1ч' },
  { key: '3h', label: '3ч' },
  { key: '6h', label: '6ч' },
  { key: '24h', label: '24ч' },
  { key: '3d', label: '3д' },
  { key: '7d', label: '7д' },
]

const selectedRange = ref<RangeKey>(props.initialRange)
const loading = ref(false)
const errMsg = ref('')
const points = ref<HistoryPoint[]>([])

const activeMetrics = ref<MetricKey[]>(
  props.initialMetric === 'all' ? ['ph', 'kw', 'temp'] : [props.initialMetric],
)

watch(() => props.initialMetric, (m) => {
  activeMetrics.value = m === 'all' ? ['ph', 'kw', 'temp'] : [m]
})

watch(isMinerMode, (miner) => {
  if (miner) {
    activeMetrics.value = activeMetrics.value.filter(k =>
      ['ph', 'kw', 'temp', 'fan', 'online'].includes(k),
    )
    if (!activeMetrics.value.length) activeMetrics.value = ['ph']
  }
})

const toggleMetric = (key: MetricKey) => {
  const idx = activeMetrics.value.indexOf(key)
  if (idx >= 0) {
    if (activeMetrics.value.length > 1) {
      activeMetrics.value.splice(idx, 1)
    }
  } else {
    activeMetrics.value.push(key)
  }
}

const fetchHistory = async () => {
  loading.value = true
  errMsg.value = ''
  try {
    const sid = encodeURIComponent(props.siteId || 'all')
    let url = `/api/v1/history?site_id=${sid}&range=${selectedRange.value}`
    if (isMinerMode.value) {
      url += `&ip=${encodeURIComponent(props.ip.trim())}`
    }
    const res = await apiRequest<{ points: HistoryPoint[] }>(url)
    points.value = Array.isArray(res?.points) ? res.points : []
  } catch (err: any) {
    errMsg.value = err?.message || 'Не удалось загрузить историю'
    points.value = []
  } finally {
    loading.value = false
  }
}

onMounted(fetchHistory)
watch([selectedRange, () => props.siteId, () => props.ip], fetchHistory)

const W = 680
const H = 220
const PAD_X = 8
const PAD_Y = 14

const seriesList = computed(() => {
  const pts = points.value
  if (pts.length < 2) return []

  const spanX = W - PAD_X * 2
  const spanY = H - PAD_Y * 2

  return activeMetrics.value
    .map(key => METRICS.value.find(m => m.key === key))
    .filter((m): m is MetricDef => Boolean(m))
    .map(def => {
      const vals = pts.map(def.getValue)
      let min = Math.min(...vals)
      let max = Math.max(...vals)
      if (max === min) {
        max = min + 1
      }
      const coords = vals.map((v, i) => {
        const x = PAD_X + (i / (pts.length - 1)) * spanX
        const y = PAD_Y + (1 - (v - min) / (max - min)) * spanY
        return [x, y] as const
      })
      const path = coords
        .map(([x, y], i) => `${i === 0 ? 'M' : 'L'}${x.toFixed(1)},${y.toFixed(1)}`)
        .join(' ')
      const area = `${path} L${coords[coords.length - 1][0].toFixed(1)},${H - PAD_Y} L${coords[0][0].toFixed(1)},${H - PAD_Y} Z`

      return {
        ...def,
        min,
        max,
        last: vals[vals.length - 1],
        path,
        area,
        coords,
      }
    })
})

const hoverIdx = ref<number | null>(null)
const svgRef = ref<SVGSVGElement | null>(null)

const onPointerMove = (ev: PointerEvent) => {
  if (!svgRef.value || points.value.length < 2) return
  const rect = svgRef.value.getBoundingClientRect()
  const relX = Math.max(0, Math.min(1, (ev.clientX - rect.left) / rect.width))
  hoverIdx.value = Math.round(relX * (points.value.length - 1))
}

const onPointerLeave = () => {
  hoverIdx.value = null
}

const hoverPoint = computed(() => {
  if (hoverIdx.value === null || !points.value[hoverIdx.value]) return null
  return points.value[hoverIdx.value]
})

const hoverX = computed(() => {
  if (hoverIdx.value === null || points.value.length < 2) return 0
  return PAD_X + (hoverIdx.value / (points.value.length - 1)) * (W - PAD_X * 2)
})

const fmtTime = (ts: number) =>
  new Date(ts * 1000).toLocaleString('ru-RU', {
    day: '2-digit',
    month: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  })
</script>

<template>
  <section
    class="rounded-2xl border p-4 space-y-4"
    :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
  >
    <!-- Заголовок и таймфреймы -->
    <div class="flex items-center justify-between gap-2 flex-wrap">
      <div>
        <h3 class="text-[15px] font-extrabold">
          {{ isMinerMode ? `График ASIC ${ip}` : 'График и сравнение метрик' }}
        </h3>
        <p class="text-[11px] mt-0.5" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
          Включайте несколько параметров одновременно — оси масштабируются автоматически
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-1">
        <button
          v-for="r in ranges"
          :key="r.key"
          type="button"
          @click="selectedRange = r.key"
          class="px-2 py-1 rounded-lg border text-[11px] font-bold transition"
          :class="selectedRange === r.key
            ? 'bg-emerald-600 text-white border-emerald-600'
            : (theme === 'light' ? 'bg-slate-50 border-slate-300 text-slate-700' : 'bg-[#121316] border-zinc-700 text-zinc-300')"
        >
          {{ r.label }}
        </button>
      </div>
    </div>

    <!-- Выбор параметров для сравнения -->
    <div class="flex flex-wrap gap-1.5">
      <button
        v-for="m in METRICS"
        :key="m.key"
        type="button"
        @click="toggleMetric(m.key)"
        class="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full border text-[11px] font-bold transition"
        :class="activeMetrics.includes(m.key)
          ? (theme === 'light' ? 'bg-slate-900 text-white border-slate-900' : 'bg-zinc-100 text-zinc-900 border-zinc-100')
          : (theme === 'light' ? 'bg-slate-50 text-slate-600 border-slate-300 hover:bg-slate-100' : 'bg-[#121316] text-zinc-400 border-zinc-700 hover:text-zinc-200')"
      >
        <span class="w-2 h-2 rounded-full" :style="{ backgroundColor: m.color }"></span>
        <span>{{ m.label }}</span>
      </button>
    </div>

    <div v-if="errMsg" class="text-xs font-bold text-red-500">{{ errMsg }}</div>
    <div v-else-if="loading && !points.length" class="text-xs opacity-60 py-10 text-center">Загрузка истории...</div>
    <div v-else-if="points.length < 2" class="text-xs opacity-60 py-10 text-center">
      Пока недостаточно точек для выбранного таймфрейма (данные пишутся раз в минуту)
    </div>

    <!-- Область графика -->
    <div v-else class="space-y-2.5">
      <!-- Текущие значения под курсором (или последние) -->
      <div class="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs font-mono">
        <span class="text-[11px] opacity-60">
          {{ fmtTime(hoverPoint ? hoverPoint.ts : points[points.length - 1].ts) }}
        </span>
        <div
          v-for="s in seriesList"
          :key="s.key"
          class="inline-flex items-center gap-1.5"
        >
          <span class="w-2 h-2 rounded-full" :style="{ backgroundColor: s.color }"></span>
          <span class="opacity-70 font-sans">{{ s.label }}:</span>
          <b class="font-extrabold">
            {{ (hoverPoint ? s.getValue(hoverPoint) : s.last).toFixed(s.decimals) }} {{ s.unit }}
          </b>
          <span class="text-[10px] opacity-50">
            ({{ s.min.toFixed(s.decimals) }}–{{ s.max.toFixed(s.decimals) }})
          </span>
        </div>
      </div>

      <div
        class="rounded-xl border p-2.5"
        :class="theme === 'light' ? 'bg-slate-50/70 border-slate-200' : 'bg-[#121316] border-zinc-800'"
      >
        <svg
          ref="svgRef"
          :viewBox="`0 0 ${W} ${H}`"
          class="w-full h-56 touch-none select-none cursor-crosshair overflow-visible"
          preserveAspectRatio="none"
          @pointermove="onPointerMove"
          @pointerleave="onPointerLeave"
        >
          <!-- Лёгкая горизонтальная сетка -->
          <line :x1="PAD_X" :x2="W - PAD_X" :y1="PAD_Y" :y2="PAD_Y" :stroke="theme === 'light' ? '#e2e8f0' : '#27272a'" stroke-dasharray="3 3" />
          <line :x1="PAD_X" :x2="W - PAD_X" :y1="H / 2" :y2="H / 2" :stroke="theme === 'light' ? '#e2e8f0' : '#27272a'" stroke-dasharray="3 3" />
          <line :x1="PAD_X" :x2="W - PAD_X" :y1="H - PAD_Y" :y2="H - PAD_Y" :stroke="theme === 'light' ? '#e2e8f0' : '#27272a'" />

          <!-- Заливка рисуется только если выбрана 1 метрика -->
          <path
            v-if="seriesList.length === 1"
            :d="seriesList[0].area"
            :fill="`${seriesList[0].color}24`"
          />

          <!-- Линии всех выбранных метрик -->
          <path
            v-for="s in seriesList"
            :key="s.key"
            :d="s.path"
            fill="none"
            :stroke="s.color"
            stroke-width="2.2"
            stroke-linejoin="round"
            stroke-linecap="round"
          />

          <!-- Вертикальный курсор при наведении -->
          <line
            v-if="hoverIdx !== null"
            :x1="hoverX"
            :x2="hoverX"
            :y1="PAD_Y"
            :y2="H - PAD_Y"
            :stroke="theme === 'light' ? '#64748b' : '#a1a1aa'"
            stroke-width="1"
            stroke-dasharray="3 3"
          />
          <circle
            v-for="s in seriesList"
            v-show="hoverIdx !== null && s.coords[hoverIdx!]"
            :key="`dot-${s.key}`"
            :cx="s.coords[hoverIdx!]?.[0]"
            :cy="s.coords[hoverIdx!]?.[1]"
            r="4"
            :fill="s.color"
            :stroke="theme === 'light' ? '#ffffff' : '#121316'"
            stroke-width="1.5"
          />
        </svg>

        <div class="flex justify-between text-[10px] font-mono opacity-50 pt-1">
          <span>{{ fmtTime(points[0].ts) }}</span>
          <span>{{ points.length }} точек</span>
          <span>{{ fmtTime(points[points.length - 1].ts) }}</span>
        </div>
      </div>
    </div>
  </section>
</template>
