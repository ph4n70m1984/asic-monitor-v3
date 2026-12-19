<script setup lang="ts">
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import type { MinerView } from './SiteAccordion.vue'

const props = defineProps<{
  miner: MinerView | null
  siteName?: string
  theme: 'dark' | 'light'
  hotTemp?: number
  canPrev?: boolean
  canNext?: boolean
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'toggle-miner', m: MinerView): void
  (e: 'restart-miner', m: MinerView): void
  (e: 'remove-worker', siteId: string, worker: string): void
  (e: 'nav', delta: -1 | 1): void
}>()

const copiedField = ref<'ip' | 'mac' | 'pool' | null>(null)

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
  if (e.key === 'Escape') emit('close')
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
              <h3 class="font-extrabold text-[18px] tracking-tight truncate">{{ miner.worker }}</h3>
              <span class="px-2.5 py-0.5 rounded-full border text-[11px] font-extrabold" :class="statusMeta.cls">
                {{ statusMeta.label }}
              </span>
            </div>
            <div class="text-xs mt-1 flex items-center gap-1.5 flex-wrap" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              <span v-if="siteName" class="font-bold">{{ siteName }}</span>
              <span v-if="siteName">•</span>
              <span>{{ miner.make || 'ASIC' }} {{ miner.model || '' }}</span>
              <span v-if="miner.firmware" class="px-1.5 py-0.5 rounded bg-emerald-500/10 text-emerald-500 font-bold">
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
              class="w-8 h-8 rounded-full border flex items-center justify-center text-xs font-bold disabled:opacity-30"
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
              class="w-8 h-8 rounded-full border flex items-center justify-center text-xs font-bold disabled:opacity-30"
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
              class="w-8 h-8 rounded-full border flex items-center justify-center text-xs font-bold"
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
          class="p-3 rounded-2xl border text-xs font-mono break-all"
          :class="theme === 'light'
            ? 'bg-red-50 border-red-200 text-red-800'
            : 'bg-red-950/40 border-red-500/30 text-red-300'"
        >
          <span class="font-extrabold">Причина:</span> {{ miner.last_error }}
        </div>

        <!-- Ключевые метрики -->
        <div class="grid grid-cols-2 gap-2.5">
          <div class="p-3 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[11px] font-bold opacity-60">Хешрейт</div>
            <div class="text-[16px] font-mono font-extrabold mt-0.5 text-emerald-500">
              {{ miner.online ? `${miner.hashrate_th.toFixed(1)} TH/s` : '0.0 TH/s' }}
            </div>
          </div>

          <div class="p-3 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[11px] font-bold opacity-60">Мощность</div>
            <div class="text-[16px] font-mono font-extrabold mt-0.5">
              {{ miner.online && miner.power_w > 0 ? `${Math.round(miner.power_w)} Вт` : '—' }}
            </div>
          </div>

          <div class="p-3 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[11px] font-bold opacity-60">Эффективность</div>
            <div class="text-[15px] font-mono font-extrabold mt-0.5">{{ efficiencyJTH }}</div>
          </div>

          <div class="p-3 rounded-2xl border" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <div class="text-[11px] font-bold opacity-60">Аптайм</div>
            <div class="text-[15px] font-mono font-extrabold mt-0.5">{{ miner.online ? formattedUptime : '—' }}</div>
          </div>
        </div>

        <!-- Температура чипов и статус хешборд -->
        <div class="p-3.5 rounded-2xl border space-y-3" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
          <div class="flex items-center justify-between">
            <span class="text-xs font-extrabold">Температура чипов</span>
            <span
              class="text-xs font-mono font-extrabold"
              :class="miner.max_chip_temp >= (hotTemp || 60) ? 'text-amber-500' : 'text-sky-500'"
            >
              {{ miner.online && miner.max_chip_temp > 0
                ? `${miner.min_chip_temp.toFixed(1)}°C … ${miner.max_chip_temp.toFixed(1)}°C`
                : '—' }}
            </span>
          </div>

          <div class="flex items-center justify-between pt-2 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
            <span class="text-xs font-extrabold">
              Хешборды ({{ miner.active_boards || 0 }}/{{ miner.total_boards || 0 }})
            </span>

            <div v-if="miner.board_statuses && miner.board_statuses.length > 0" class="flex items-center gap-1.5">
              <span
                v-for="(alive, idx) in miner.board_statuses"
                :key="idx"
                class="px-2.5 py-1 rounded-lg text-[11px] font-mono font-extrabold border"
                :class="alive
                  ? 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30'
                  : 'bg-red-500/15 text-red-500 border-red-500/30'"
              >
                #{{ idx + 1 }} {{ alive ? 'OK' : 'ERR' }}
              </span>
            </div>
            <span v-else class="text-xs opacity-50">Нет данных</span>
          </div>
        </div>

        <!-- Вентиляторы -->
        <div
          v-if="miner.fan_rpms && miner.fan_rpms.length > 0"
          class="p-3.5 rounded-2xl border space-y-2"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
        >
          <div class="text-xs font-extrabold">Вентиляторы ({{ miner.fan_rpms.length }})</div>
          <div class="grid grid-cols-2 sm:grid-cols-4 gap-2">
            <div
              v-for="(rpm, idx) in miner.fan_rpms"
              :key="idx"
              class="px-2.5 py-1.5 rounded-xl border flex items-center justify-between text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#18191d] border-zinc-800'"
            >
              <span class="opacity-60">FAN{{ idx + 1 }}</span>
              <span class="font-extrabold" :class="rpm === 0 ? 'text-red-500' : ''">{{ rpm }}</span>
            </div>
          </div>
        </div>

        <!-- Сеть и идентификаторы -->
        <div class="p-3.5 rounded-2xl border space-y-2 text-xs" :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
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
              <span class="text-[10px] text-emerald-500">{{ copiedField === 'ip' ? '✓' : 'Копировать' }}</span>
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
              <span class="text-[10px] text-emerald-500">{{ copiedField === 'mac' ? '✓' : 'Копировать' }}</span>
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
              class="px-2.5 py-1 rounded-lg border font-mono font-bold text-[11px] transition flex items-center gap-1.5 min-w-0"
              :class="theme === 'light'
                ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
                : 'bg-[#18191d] hover:bg-zinc-800 border-zinc-700 text-zinc-200'"
              :title="miner.pool_url || miner.stratum_url"
            >
              <span class="truncate">{{ miner.pool_url || miner.stratum_url }}</span>
              <span class="text-[10px] text-emerald-500 shrink-0">{{ copiedField === 'pool' ? '✓' : 'Копировать' }}</span>
            </button>
          </div>
        </div>

        <!-- Кнопки управления -->
        <div class="grid grid-cols-2 gap-2.5 pt-1">
          <button
            v-if="miner.online"
            type="button"
            @click="emit('toggle-miner', miner)"
            class="py-3 rounded-xl text-xs font-extrabold text-white transition"
            :class="miner.is_mining ? 'bg-amber-600 hover:bg-amber-500' : 'bg-emerald-600 hover:bg-emerald-500'"
          >
            {{ miner.is_mining ? '⏸ Пауза майнинга' : '▶ Запустить майнинг' }}
          </button>

          <button
            v-if="miner.online"
            type="button"
            @click="emit('restart-miner', miner)"
            class="py-3 rounded-xl border text-xs font-extrabold transition"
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
            class="col-span-2 py-3 rounded-xl bg-red-500/15 hover:bg-red-500/25 border border-red-500/30 text-xs font-extrabold text-red-500 transition"
          >
            ✕ Удалить из реестра мониторинга
          </button>
        </div>
      </aside>
    </div>
  </Teleport>
</template>