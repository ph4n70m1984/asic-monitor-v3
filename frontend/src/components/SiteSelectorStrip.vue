<script setup lang="ts">
import { computed } from 'vue'
import { formatLocalTime } from '../utils/time'
import {
  getSitePoolBadge,
  isSiteStale,
  isSiteWhitelistActive,
  isSiteProblem,
  getSiteAgeLabel
} from '../composables/useSiteHelpers'

const props = defineProps<{
  sites: any[]
  selectedSiteId: string
  activeCount: number
  totalCount: number
  totalPH: string
  theme: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'select', id: string): void
  (e: 'open-picker'): void
}>()

const compactSitesMode = computed(() => props.sites.length > 8)
const selectedSite = computed(() =>
  props.selectedSiteId === 'all' ? null : props.sites.find(s => s.id === props.selectedSiteId) || null
)
const problemSites = computed(() => props.sites.filter(isSiteProblem))
</script>

<template>
  <!-- РЕЖИМ 1 (до 8 площадок): компактная сетка плиток -->
  <section v-if="sites.length > 1 && !compactSitesMode" class="grid grid-cols-2 sm:grid-cols-4 gap-2">
    <button
      type="button"
      @click="emit('select', 'all')"
      class="px-3 py-2.5 rounded-xl border text-left transition min-w-0"
      :class="selectedSiteId === 'all'
        ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
        : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
    >
      <div class="text-[13px] font-bold truncate" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">Все площадки</div>
      <div class="mt-0.5 font-extrabold text-[15px] font-mono leading-tight">{{ activeCount }}/{{ totalCount }}</div>
      <div class="text-[12px] font-mono font-semibold truncate mt-0.5" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ totalPH }} PH/s</div>
    </button>

    <button
      v-for="s in sites"
      :key="s.id"
      type="button"
      @click="emit('select', s.id)"
      class="px-3 py-2.5 rounded-xl border text-left transition min-w-0"
      :class="selectedSiteId === s.id
        ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
        : isSiteWhitelistActive(s)
          ? (theme === 'light' ? 'bg-violet-50/80 border-violet-400 text-slate-900' : 'bg-violet-950/25 border-violet-500/50 text-zinc-100')
          : isSiteStale(s)
            ? (theme === 'light' ? 'bg-amber-50/80 border-amber-400 text-slate-900' : 'bg-amber-950/20 border-amber-500/50 text-zinc-100')
            : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
    >
      <div class="flex items-center justify-between gap-1.5 min-w-0">
        <div class="flex items-center gap-1.5 min-w-0">
          <span
            class="w-2 h-2 rounded-full shrink-0"
            :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500'))"
          />
          <span class="text-[13px] font-extrabold truncate">{{ s.name }}</span>
        </div>
        <span
          v-if="isSiteWhitelistActive(s)"
          class="px-1.5 py-0.5 rounded border text-[10px] font-bold whitespace-nowrap shrink-0"
          :class="theme === 'light' ? 'bg-violet-100 border-violet-300 text-violet-800' : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
          :title="s.whitelist_detail || 'Включён режим белых списков'"
        >
          🛡 БС
        </span>
        <span v-else-if="s.offline_count > 0" class="text-[11px] font-bold shrink-0" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.offline_count }} off</span>
      </div>

      <div class="mt-0.5 font-extrabold text-[15px] font-mono leading-tight truncate">
        {{ s.active_count }}/{{ s.total_count }}
        <span class="text-[12px] font-semibold" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ s.total_ph.toFixed(1) }}</span>
      </div>

      <div
        v-if="getSitePoolBadge(s)"
        class="text-[12px] font-mono truncate leading-tight mt-0.5"
        :class="getSitePoolBadge(s)?.warn
          ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold')
          : (theme === 'light' ? 'text-cyan-800 font-semibold' : 'text-cyan-300/90')"
      >
        {{ getSitePoolBadge(s)?.text }}
      </div>

      <div
        v-if="s.updated_unix && s.updated_unix > 0"
        class="text-[11px] font-mono font-medium truncate leading-tight mt-0.5"
        :class="isSiteStale(s) ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold') : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
      >
        {{ isSiteStale(s) ? `⚠ ${getSiteAgeLabel(s)}` : formatLocalTime(s.updated_unix) }}
      </div>
    </button>
  </section>

  <!-- РЕЖИМ 2 (9+ площадок): компактный селектор + лента проблемных -->
  <section v-else-if="compactSitesMode" class="space-y-2">
    <button
      type="button"
      @click="emit('open-picker')"
      class="w-full px-3.5 py-2.5 rounded-xl border flex items-center justify-between gap-2 transition"
      :class="theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100'"
    >
      <div class="flex items-center gap-2 min-w-0">
        <span class="text-[13px] font-bold shrink-0" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">Площадка:</span>
        <span class="text-[15px] font-extrabold truncate">{{ selectedSite ? selectedSite.name : `Все (${sites.length})` }}</span>
        <span
          v-if="selectedSite && isSiteWhitelistActive(selectedSite)"
          class="px-1.5 py-0.5 rounded border text-[11px] font-bold whitespace-nowrap shrink-0"
          :class="theme === 'light' ? 'bg-violet-100 border-violet-300 text-violet-800' : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
        >
          🛡 БС
        </span>
        <span
          v-if="selectedSite && getSitePoolBadge(selectedSite)"
          class="text-[12px] font-mono font-semibold truncate"
          :class="getSitePoolBadge(selectedSite)?.warn ? (theme === 'light' ? 'text-amber-800 font-bold' : 'text-amber-400 font-bold') : (theme === 'light' ? 'text-cyan-800' : 'text-cyan-400')"
        >
          • {{ getSitePoolBadge(selectedSite)?.text }}
        </span>
      </div>

      <div class="flex items-center gap-2 shrink-0">
        <span
          v-if="problemSites.length > 0"
          class="px-2 py-0.5 rounded-full text-[11px] font-bold border"
          :class="theme === 'light' ? 'bg-red-50 text-red-700 border-red-300' : 'bg-red-500/15 text-red-400 border-red-500/30'"
        >
          {{ problemSites.length }} с пробл.
        </span>
        <button
          v-if="selectedSite"
          type="button"
          @click.stop="emit('select', 'all')"
          class="w-6 h-6 rounded-full flex items-center justify-center text-xs font-bold"
          :class="theme === 'light' ? 'bg-slate-200 text-slate-800 hover:bg-slate-300' : 'bg-zinc-700 text-zinc-200 hover:bg-zinc-600'"
        >
          ✕
        </button>
        <span class="text-xs" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">▾</span>
      </div>
    </button>

    <div v-if="problemSites.length > 0" class="flex items-center gap-1.5 overflow-x-auto pb-0.5 no-scrollbar">
      <button
        v-if="selectedSiteId !== 'all'"
        type="button"
        @click="emit('select', 'all')"
        class="px-3 py-1.5 rounded-xl border text-[12px] font-bold whitespace-nowrap shrink-0 transition"
        :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
      >
        Все
      </button>

      <button
        v-for="s in problemSites"
        :key="s.id"
        type="button"
        @click="emit('select', s.id)"
        class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-xl border text-[12px] font-bold whitespace-nowrap shrink-0 transition"
        :class="selectedSiteId === s.id
          ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-emerald-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
          : isSiteWhitelistActive(s)
            ? (theme === 'light' ? 'bg-violet-50 border-violet-300 text-violet-900' : 'bg-violet-500/15 border-violet-500/40 text-violet-300')
            : (isSiteStale(s) || getSitePoolBadge(s)?.warn
              ? (theme === 'light' ? 'bg-amber-50 border-amber-400 text-amber-900' : 'bg-amber-500/10 border-amber-500/40 text-amber-300')
              : (theme === 'light' ? 'bg-red-50 border-red-300 text-red-900' : 'bg-red-500/10 border-red-500/40 text-red-300'))"
      >
        <span
          class="w-2 h-2 rounded-full shrink-0"
          :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.offline_count > 0 || s.alarm_count > 0 ? 'bg-red-500' : 'bg-amber-500'))"
        />
        <span>{{ s.name }}</span>
        <span v-if="isSiteWhitelistActive(s)" class="font-mono">🛡 БС</span>
        <span v-else-if="s.offline_count > 0" class="font-mono" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.offline_count }} off</span>
        <span v-else-if="s.alarm_count > 0" class="font-mono" :class="theme === 'light' ? 'text-red-700' : 'text-red-400'">{{ s.alarm_count }} сб.</span>
        <span v-else-if="isSiteStale(s)" class="font-mono">⚠ {{ getSiteAgeLabel(s) }}</span>
        <span v-else-if="getSitePoolBadge(s)?.warn" class="font-mono">{{ getSitePoolBadge(s)?.text }}</span>
      </button>
    </div>
  </section>
</template>

<style scoped>
.no-scrollbar { scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>