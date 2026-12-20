<script setup lang="ts">
import type { ScanProgress } from './SiteAccordion.vue'

defineProps<{
  theme: 'dark' | 'light'
  totalCount: number
  totalPH: string
  totalPowerKw: number
  alarmCount: number
  offlineCount: number
  hotCount: number
  pausedCount: number
  lastUpdatedLocal: string
  hasStaleSites: boolean
  refreshingAll: boolean
  disableRefresh: boolean
  batchProgress: { action: string; current: number; total: number; worker: string } | null
  scanProgress: ScanProgress | null
}>()

const emit = defineEmits<{
  (e: 'refresh-all'): void
}>()
</script>

<template>
  <section
    class="rounded-2xl border-2 px-4 py-3 shadow-xs transition-colors"
    :class="theme === 'light' ? 'bg-white border-emerald-300' : 'bg-[#1a1b1e] border-emerald-500/30'"
  >
    <div class="flex items-start justify-between gap-2">
      <div class="min-w-0">
        <div class="font-extrabold text-[17px]" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
          Все площадки: {{ totalCount }} ASIC • {{ totalPH }} PH/s
          <span v-if="totalPowerKw > 0" class="font-semibold text-[14px]" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
            • {{ totalPowerKw.toFixed(1) }} кВт
          </span>
        </div>
        <div class="mt-0.5 text-[14px] font-medium" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
          Сбои: {{ alarmCount }} | Оффлайн: {{ offlineCount }} | Горячие: {{ hotCount }} | Пауза: {{ pausedCount }}
        </div>
        <div
          class="mt-1 text-[12px] font-mono flex items-center gap-1.5 flex-wrap"
          :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'"
        >
          <span>Обновлено: {{ lastUpdatedLocal }}</span>
          <span v-if="hasStaleSites" :class="theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold'">
            • есть устаревшие данные
          </span>
        </div>
      </div>

      <button
        type="button"
        :disabled="refreshingAll || disableRefresh"
        @click="emit('refresh-all')"
        class="shrink-0 inline-flex items-center gap-1.5 px-3 py-2 rounded-xl border text-[13px] font-extrabold transition disabled:opacity-40"
        :class="theme === 'light'
          ? 'bg-emerald-50 hover:bg-emerald-100 border-emerald-400 text-emerald-900'
          : 'bg-emerald-500/15 hover:bg-emerald-500/25 border-emerald-500/40 text-emerald-300'"
        title="Принудительно запросить свежие данные со всех площадок"
      >
        <svg class="w-4 h-4 shrink-0" :class="{ 'animate-spin': refreshingAll }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
          <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
          <path d="M21 3v5h-5" />
        </svg>
        <span>{{ refreshingAll ? 'Опрос...' : 'Обновить' }}</span>
      </button>
    </div>

    <div v-if="batchProgress" class="mt-1.5 text-xs font-mono font-bold text-amber-600">
      Выполнение {{ batchProgress.action }}: {{ batchProgress.current }}/{{ batchProgress.total }} ({{ batchProgress.worker }})
    </div>
    <div v-if="scanProgress?.active" class="mt-1.5 text-xs font-mono font-bold text-sky-500">
      Скан {{ scanProgress.site_name }}: {{ scanProgress.percent }}% (найдено {{ scanProgress.found }})
    </div>
  </section>
</template>