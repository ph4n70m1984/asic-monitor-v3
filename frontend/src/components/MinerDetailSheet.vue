<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { farmAdapter } from '../api/farmAdapter'
import HistoryCharts, { type MetricKey } from './HistoryCharts.vue'
import type { MinerView } from './SiteAccordion.vue'

interface CommandStatusEvent {
  site_id: string
  command_id: string
  ip: string
  action: string
  status: 'queued' | 'sent' | 'ok' | 'error'
  error?: string
}

const props = defineProps<{
  miner: MinerView | null
  siteName?: string
  theme: 'dark' | 'light'
  hotTemp?: number
  canPrev?: boolean
  canNext?: boolean
  commandStatus?: CommandStatusEvent | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'toggle-miner', m: MinerView): void
  (e: 'restart-miner', m: MinerView): void
  (e: 'remove-worker', siteId: string, worker: string): void
  (e: 'nav', delta: -1 | 1): void
}>()

const copiedField = ref<'ip' | 'mac' | 'pool' | null>(null)
const historyMetric = ref<MetricKey | null>(null)

const openHistory = (metric: MetricKey) => {
  if (!farmAdapter.isPWA || !props.miner) return
  historyMetric.value = metric
}

const closeHistory = () => {
  historyMetric.value = null
}

// Закрываем график при смене майнера или закрытии шторки
watch(() => props.miner?.ip, () => {
  historyMetric.value = null
})

const copyText = async (text: string, field: 'ip' | 'mac' | 'pool') => {
  if (!text) return
  try {
    if ((window as any).wails?.setClipboardText) {
      ;(window as any).wails.setClipboardText(text)
    } else if (navigator.clipboard) {
      await navigator.clipboard.writeText(text)
    }
    copiedField.value = field
    setTimeout(() => {
      if (copiedField.value === field) copiedField.value = null
    }, 1800)
  } catch (e) {
    console.warn('Не удалось скопировать:', e)
  }
}

const onKeyDown = (e: KeyboardEvent) => {
  if (!props.miner) return
  if (e.key === 'Escape') {
    if (historyMetric.value) {
      closeHistory()
      return
    }
    emit('close')
    return
  }
  if (historyMetric.value) return
  if (e.key === 'ArrowUp' && props.canPrev !== false) {
    e.preventDefault()
    emit('nav', -1)
  }
  if (e.key === 'ArrowDown' && props.canNext !== false) {
    e.preventDefault()
    emit('nav', 1)
  }
}

onMounted(() => window.addEventListener('keydown', onKeyDown))
onBeforeUnmount(() => window.removeEventListener('keydown', onKeyDown))

const cleanModelName = (raw: string): string => {
  let s = raw.trim()
  s = s.replace(/PlusPlus/gi, '++').replace(/Plus/gi, '+')
  s = s.replace(/V[A-Z]\d+$/i, '')
  s = s.replace(/([a-z0-9])(Pro|XP|Hydro)$/i, '$1 $2')
  return s.trim()
}

const hardwareLabel = computed(() => {
  const m = props.miner
  if (!m) return ''
  const makeRaw = (m.make || '').trim()
  const modelRaw = (m.model || '').trim()
  const makeLow = makeRaw.toLowerCase()
  const modelLow = modelRaw.toLowerCase()

  let brand = ''
  if (makeLow.includes('whatsminer') || makeLow.includes('microbt') || modelLow.includes('whatsminer') || /^m[2356]\d/i.test(modelRaw)) {
    brand = 'WhatsMiner'
  } else if (makeLow.includes('antminer') || makeLow.includes('bitmain') || modelLow.includes('antminer') || /^[st]\d{2}/i.test(modelRaw)) {
    brand = 'Antminer'
  } else {
    brand = makeRaw || 'ASIC'
  }

  let model = modelRaw
  if (brand && model.toLowerCase().startsWith(brand.toLowerCase())) {
    model = model.slice(brand.length).trim()
  }
  model = cleanModelName(model)

  return model ? `${brand} ${model}` : brand
})

const formattedUptime = computed(() => {
  const sec = props.miner?.uptime_sec || 0
  if (sec <= 0) return '—'
  const d = Math.floor(sec / 86400)
  const h = Math.floor((sec % 86400) / 3600)
  const m = Math.floor((sec % 3600) / 60)
  if (d > 0) return `${d}д ${h}ч ${m}м`
  if (h > 0) return `${h}ч ${m}м`
  return `${m}м ${sec % 60}с`
})

const efficiencyJTH = computed(() => {
  const m = props.miner
  if (!m || !m.online || m.hashrate_th <= 0.1 || m.power_w <= 0) return '—'
  return `${(m.power_w / m.hashrate_th).toFixed(1)} J/TH`
})

const formatActionLabel = (action: string): string => {
  switch (action) {
    case 'pause': return 'Пауза'
    case 'resume': return 'Старт'
    case 'restart': return 'Ребут'
    case 'set_pools': return 'Смена пулов'
    default: return action
  }
}

const statusMeta = computed(() => {
  const m = props.miner
  if (!m) return { label: '', cls: '' }
  if (!m.online) {
    return {
      label: 'ОФФЛАЙН',
      cls: 'bg-red-500/15 text-red-500 border-red-500/30'
    }
  }
  if (!m.is_mining || m.hashrate_th <= 0.5) {
    return {
      label: 'ПАУЗА / СОН',
      cls: 'bg-slate-500/15 text-slate-400 border-slate-500/30'
    }
  }
  if (m.is_alarm) {
    return {
      label: 'СБОЙ / НИЗКИЙ ХЕШРЕЙТ',
      cls: 'bg-red-500/15 text-red-500 border-red-500/30'
    }
  }
  if (m.is_hot) {
    return {
      label: 'ПЕРЕГРЕВ',
      cls: 'bg-amber-500/15 text-amber-500 border-amber-500/30'
    }
  }
  return {
    label: 'В РАБОТЕ',
    cls: 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30'
  }
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="miner"
      class="fixed inset-0 z-50 flex items-end lg:items-stretch lg:justify-end bg-black/55 backdrop-blur-xs transition-opacity"
      @click.self="emit('close')"
    >
      <aside
        class="w-full lg:w-[440px] lg:max-w-[92vw] rounded-t-3xl lg:rounded-none border-t lg:border-t-0 lg:border-l p-5 space-y-4 shadow-2xl max-h-[88vh] lg:max-h-full lg:h-full overflow-y-auto"
        :class="theme === 'light'
          ? 'bg-white border-slate-200 text-slate-900'
          : 'bg-[#18191d] border-zinc-800 text-zinc-100'"
      >
        <!-- Хэндл шторки для мобильного экрана -->
        <div class="w-10 h-1 rounded-full mx-auto opacity-30 lg:hidden" :class="theme === 'light' ? 'bg-slate-400' : 'bg-zinc-500'" />

        <!-- Заголовок: Воркер + Статус + ↑ ↓ ✕ -->
        <div class="flex items-start justify-between gap-2">
          <div class="min-w-0">
            <div class="flex items-center gap-2 flex-wrap">
              <h3 class="font-extrabold text-[19px] tracking-tight truncate">{{ miner.worker }}</h3>
              <span class="px-2.5 py-0.5 rounded-full border text-[12px] font-extrabold" :class="statusMeta.cls">
                {{ statusMeta.label }}
              </span>
            </div>
            <div class="text-[13px] mt-1 flex items-center gap-1.5 flex-wrap" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              <span v-if="siteName" class="font-bold">{{ siteName }}</span>
              <span v-if="siteName">•</span>
              <span>{{ hardwareLabel }}</span>
              <span v-if="miner.firmware" class="px-1.5 py-0.5 rounded bg-emerald-500/10 text-emerald-500 font-bold text-[12px]">
                {{ miner.firmware }}
              </span>
            </div>
          </div>

          <div class="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              :disabled="canPrev === false"
              @click="emit('nav', -1)"
              title="Предыдущий (↑)"
              class="w-9 h-9 rounded-full border flex items-center justify-center text-sm font-bold disabled:opacity-30"
              :class="theme === 'light'
                ? 'bg-slate-100 border-slate-200 text-slate-600 hover:bg-slate-200'
                : 'bg-zinc-800 border-zinc-700 text-zinc-300 hover:bg-zinc-700'"
            >
              ↑
            </button>
            <button
              type="button"
              :disabled="canNext === false"
              @click="emit('nav', 1)"
              title="Следующий (↓)"
              class="w-9 h-9 rounded-full border flex items-center justify-center text-sm font-bold disabled:opacity-30"
              :class="theme === 'light'
                ? 'bg-slate-100 border-slate-200 text-slate-600 hover:bg-slate-200'
                : 'bg-zinc-800 border-zinc-700 text-zinc-300 hover:bg-zinc-700'"
            >
              ↓
            </button>
            <button
              type="button"
              @click="emit('close')"
              title="Закрыть (Esc)"
              class="w-9 h-9 rounded-full border flex items-center justify-center text-sm font-bold"
              :class="theme === 'light'
                ? 'bg-slate-100 border-slate-200 text-slate-600 hover:bg-slate-200'
                : 'bg-zinc-800 border-zinc-700 text-zinc-300 hover:bg-zinc-700'"
            >
              ✕
            </button>
          </div>
        </div>

        <!-- Диагностика ошибки (если оффлайн) -->
        <div
          v-if="!miner.online && miner.last_error"
          class="p-3 rounded-2xl border text-[13px] font-mono break-all"
          :class="theme === 'light'
            ? 'bg-red-50 border-red-200 text-red-800'
            : 'bg-red-950/40 border-red-500/30 text-red-300'"
        >
          <span class="font-extrabold">Причина:</span> {{ miner.last_error }}
        </div>

        <!-- Ключевые метрики -->
        <div class="grid grid-cols-2 gap-2.5">
          <!-- Хешрейт (кликабельно в PWA) -->
          <div
            @click="openHistory('ph')"
            class="p-3.5 rounded-2xl border transition"
            :class="[
              theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800',
              farmAdapter.isPWA ? 'cursor-pointer hover:border-emerald-500/60 active:scale-[0.98]' : ''
            ]"
            :title="farmAdapter.isPWA ? 'Нажмите, чтобы открыть график хешрейта ASIC' : ''"
          >
            <div class="flex items-center justify-between gap-1">
              <div class="text-[12px] font-bold opacity-60">Хешрейт</div>
              <svg v-if="farmAdapter.isPWA" class="w-3.5 h-3.5 text-emerald-500 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
            </div>
            <div class="text-[18px] font-mono font-extrabold mt-0.5 text-emerald-500">
              {{ miner.online ? `${miner.hashrate_th.toFixed(1)} TH/s` : '0.0 TH/s' }}
            </div>
          </div>

          <!-- Мощность (кликабельно в PWA) -->
          <div
            @click="openHistory('kw')"
            class="p-3.5 rounded-2xl border transition"
            :class="[
              theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800',
              farmAdapter.isPWA ? 'cursor-pointer hover:border-sky-500/60 active:scale-[0.98]' : ''
            ]"
            :title="farmAdapter.isPWA ? 'Нажмите, чтобы открыть график мощности ASIC' : ''"
          >
            <div class="flex items-center justify-between gap-1">
              <div class="text-[12px] font-bold opacity-60">Мощность</div>
              <svg v-if="farmAdapter.isPWA" class="w-3.5 h-3.5 text-sky-500 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
            </div>
            <div class="text-[18px] font-mono font-extrabold mt-0.5">
              {{ miner.online && miner.power_w > 0 ? `${Math.round(miner.power_w)} Вт` : '—' }}
            </div>
          </div>

          <div class="p-3.5 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[12px] font-bold opacity-60">Эффективность</div>
            <div class="text-[17px] font-mono font-extrabold mt-0.5">{{ efficiencyJTH }}</div>
          </div>

          <div class="p-3.5 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[12px] font-bold opacity-60">Аптайм</div>
            <div class="text-[17px] font-mono font-extrabold mt-0.5">{{ miner.online ? formattedUptime : '—' }}</div>
          </div>
        </div>

        <!-- Температура чипов и статус хешборд -->
        <div class="p-3.5 rounded-2xl border space-y-3" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
          <div
            @click="openHistory('temp')"
            class="flex items-center justify-between -m-1.5 p-1.5 rounded-xl transition"
            :class="farmAdapter.isPWA ? 'cursor-pointer hover:bg-amber-500/10' : ''"
            :title="farmAdapter.isPWA ? 'Нажмите, чтобы открыть график температуры ASIC' : ''"
          >
            <span class="text-[13px] font-extrabold inline-flex items-center gap-1.5">
              <span>Температура чипов</span>
              <svg v-if="farmAdapter.isPWA" class="w-3.5 h-3.5 text-amber-500 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
            </span>
            <span
              class="text-[13px] font-mono font-extrabold"
              :class="miner.max_chip_temp >= (hotTemp || 60) ? 'text-amber-500' : 'text-sky-500'"
            >
              {{ miner.online && miner.max_chip_temp > 0
                ? `${miner.min_chip_temp.toFixed(1)}°C … ${miner.max_chip_temp.toFixed(1)}°C`
                : '—' }}
            </span>
          </div>

          <div class="flex items-center justify-between pt-2 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
            <span class="text-[13px] font-extrabold">
              Хешборды ({{ miner.active_boards || 0 }}/{{ miner.total_boards || 0 }})
            </span>

            <div v-if="miner.board_statuses && miner.board_statuses.length > 0" class="flex items-center gap-1.5">
              <span
                v-for="(alive, idx) in miner.board_statuses"
                :key="idx"
                class="px-2.5 py-1 rounded-lg text-[12px] font-mono font-extrabold border"
                :class="alive
                  ? 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30'
                  : 'bg-red-500/15 text-red-500 border-red-500/30'"
              >
                #{{ idx + 1 }} {{ alive ? 'OK' : 'ERR' }}
              </span>
            </div>
            <span v-else class="text-[13px] opacity-50">Нет данных</span>
          </div>
        </div>

        <!-- Вентиляторы (кликабельно в PWA) -->
        <div
          v-if="miner.fan_rpms && miner.fan_rpms.length > 0"
          @click="openHistory('fan')"
          class="p-3.5 rounded-2xl border space-y-2 transition"
          :class="[
            theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800',
            farmAdapter.isPWA ? 'cursor-pointer hover:border-purple-500/60 active:scale-[0.99]' : ''
          ]"
          :title="farmAdapter.isPWA ? 'Нажмите, чтобы открыть график оборотов вентиляторов ASIC' : ''"
        >
          <div class="flex items-center justify-between gap-2">
            <div class="text-[13px] font-extrabold inline-flex items-center gap-1.5">
              <span>Вентиляторы ({{ miner.fan_rpms.length }})</span>
              <svg v-if="farmAdapter.isPWA" class="w-3.5 h-3.5 text-purple-500 opacity-75" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                <path d="M3 3v18h18" />
                <path d="m19 9-5 5-4-4-3 3" />
              </svg>
            </div>
            <span v-if="farmAdapter.isPWA" class="text-[11px] opacity-50">график</span>
          </div>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
            <div
              v-for="(rpm, idx) in miner.fan_rpms"
              :key="idx"
              class="px-2.5 py-1.5 rounded-xl border flex items-center justify-between text-[13px] font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#18191d] border-zinc-800'"
            >
              <span class="opacity-60">FAN{{ idx + 1 }}</span>
              <span class="font-extrabold" :class="rpm === 0 ? 'text-red-500' : ''">{{ rpm }}</span>
            </div>
          </div>
        </div>

        <!-- Сеть и идентификаторы -->
        <div class="p-3.5 rounded-2xl border space-y-2 text-[13px]" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
          <div class="flex items-center justify-between gap-2">
            <span class="opacity-60 font-bold">IP-адрес</span>
            <button
              type="button"
              @click="copyText(miner.ip, 'ip')"
              class="px-2.5 py-1 rounded-lg border font-mono font-extrabold transition flex items-center gap-1.5"
              :class="theme === 'light'
                ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
                : 'bg-[#18191d] hover:bg-zinc-800 border-zinc-700 text-zinc-200'"
            >
              <span>{{ miner.ip }}</span>
              <span class="text-[11px] text-emerald-500">{{ copiedField === 'ip' ? '✓' : 'Копировать' }}</span>
            </button>
          </div>

          <div v-if="miner.mac" class="flex items-center justify-between gap-2">
            <span class="opacity-60 font-bold">MAC-адрес</span>
            <button
              type="button"
              @click="copyText(miner.mac, 'mac')"
              class="px-2.5 py-1 rounded-lg border font-mono font-extrabold transition flex items-center gap-1.5"
              :class="theme === 'light'
                ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
                : 'bg-[#18191d] hover:bg-zinc-800 border-zinc-700 text-zinc-200'"
            >
              <span>{{ miner.mac }}</span>
              <span class="text-[11px] text-emerald-500">{{ copiedField === 'mac' ? '✓' : 'Копировать' }}</span>
            </button>
          </div>

          <div v-if="miner.api_version" class="flex items-center justify-between gap-2">
            <span class="opacity-60 font-bold">Версия API / CGMiner</span>
            <span class="font-mono font-bold">{{ miner.api_version }}</span>
          </div>

          <div v-if="miner.pool_url || miner.stratum_url" class="flex items-center justify-between gap-2">
            <span class="opacity-60 font-bold shrink-0">Пул (Stratum)</span>
            <button
              type="button"
              @click="copyText(miner.pool_url || miner.stratum_url || '', 'pool')"
              class="px-2.5 py-1 rounded-lg border font-mono font-bold text-[12px] transition flex items-center gap-1.5 min-w-0"
              :class="theme === 'light'
                ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
                : 'bg-[#18191d] hover:bg-zinc-800 border-zinc-700 text-zinc-200'"
              :title="miner.pool_url || miner.stratum_url"
            >
              <span class="truncate">{{ miner.pool_url || miner.stratum_url }}</span>
              <span class="text-[11px] text-emerald-500 shrink-0">{{ copiedField === 'pool' ? '✓' : 'Копировать' }}</span>
            </button>
          </div>
        </div>

        <!-- Статус доставки последней команды для этого ASIC -->
        <div
          v-if="commandStatus"
          class="px-3.5 py-2.5 rounded-2xl border text-[13px] font-bold flex items-center gap-2"
          :class="commandStatus.status === 'ok'
            ? (theme === 'light' ? 'bg-emerald-50 border-emerald-300 text-emerald-900' : 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300')
            : commandStatus.status === 'error'
              ? (theme === 'light' ? 'bg-red-50 border-red-300 text-red-900' : 'bg-red-500/15 border-red-500/40 text-red-300')
              : (theme === 'light' ? 'bg-sky-50 border-sky-300 text-sky-900' : 'bg-sky-500/15 border-sky-500/40 text-sky-300')"
        >
          <span v-if="commandStatus.status === 'queued'">⏳</span>
          <span v-else-if="commandStatus.status === 'sent'">📤</span>
          <span v-else-if="commandStatus.status === 'ok'">✅</span>
          <span v-else>❌</span>
          <span class="min-w-0 break-words">
            {{ formatActionLabel(commandStatus.action) }}:
            <template v-if="commandStatus.status === 'queued'">в очереди на сервере</template>
            <template v-else-if="commandStatus.status === 'sent'">отправлено агенту</template>
            <template v-else-if="commandStatus.status === 'ok'">подтверждено (OK)</template>
            <template v-else>ошибка — {{ commandStatus.error || 'не удалось выполнить' }}</template>
          </span>
        </div>

        <!-- Кнопки управления -->
        <div class="grid grid-cols-2 gap-2.5 pt-1">
          <button
            v-if="miner.online"
            type="button"
            @click="emit('toggle-miner', miner)"
            class="py-3 rounded-xl text-[13px] font-extrabold text-white transition"
            :class="miner.is_mining ? 'bg-amber-600 hover:bg-amber-500' : 'bg-emerald-600 hover:bg-emerald-500'"
          >
            {{ miner.is_mining ? '⏸ Пауза майнинга' : '▶ Запустить майнинг' }}
          </button>

          <button
            v-if="miner.online"
            type="button"
            @click="emit('restart-miner', miner)"
            class="py-3 rounded-xl border text-[13px] font-extrabold transition"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            ↻ Перезагрузить
          </button>

          <button
            v-if="!miner.online"
            type="button"
            @click="emit('remove-worker', miner.site_id, miner.ip); emit('close')"
            class="col-span-2 py-3 rounded-xl bg-red-500/15 hover:bg-red-500/25 border border-red-500/30 text-[13px] font-extrabold text-red-500 transition"
          >
            ✕ Удалить из реестра мониторинга
          </button>
        </div>
      </aside>
    </div>

    <!-- Модалка с графиком (только PWA) -->
    <div
      v-if="miner && historyMetric && farmAdapter.isPWA"
      class="fixed inset-0 z-[60] flex items-center justify-center bg-black/75 p-4 backdrop-blur-xs"
      @click.self="closeHistory"
    >
      <div class="w-full max-w-3xl space-y-2">
        <div class="flex items-center justify-between px-1 text-white">
          <div class="text-sm font-extrabold">
            {{ miner.worker }} ({{ miner.ip }}) — история ASIC
          </div>
          <button
            type="button"
            @click="closeHistory"
            class="w-8 h-8 rounded-full bg-white/10 hover:bg-white/20 flex items-center justify-center text-sm font-bold transition"
            title="Закрыть (Esc)"
          >
            ✕
          </button>
        </div>
        <HistoryCharts
          :theme="theme"
          :site-id="miner.site_id"
          :ip="miner.ip"
          :initial-metric="historyMetric"
        />
      </div>
    </div>
  </Teleport>
</template>