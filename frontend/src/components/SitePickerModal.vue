<script setup lang="ts">
import { ref, computed } from 'vue'
import { formatLocalTime } from '../utils/time'
import {
  getSitePoolBadge,
  isSiteStale,
  isSiteWhitelistActive,
  isSiteProblem,
  getSiteAgeLabel
} from '../composables/useSiteHelpers'

const props = defineProps<{
  open: boolean
  sites: any[]
  selectedSiteId: string
  activeCount: number
  totalCount: number
  totalPH: string
  theme: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'select', id: string): void
}>()

const query = ref('')
const onlyProblems = ref(false)

const problemSites = computed(() => props.sites.filter(isSiteProblem))

const filteredSites = computed(() => {
  let list = props.sites
  if (onlyProblems.value) {
    list = list.filter(isSiteProblem)
  }
  const q = query.value.trim().toLowerCase()
  if (q) {
    list = list.filter(s =>
      s.name.toLowerCase().includes(q) ||
      (getSitePoolBadge(s)?.text || '').toLowerCase().includes(q)
    )
  }
  return [...list].sort((a, b) => {
    const pa = isSiteProblem(a) ? 0 : 1
    const pb = isSiteProblem(b) ? 0 : 1
    if (pa !== pb) return pa - pb
    return a.name.localeCompare(b.name, undefined, { numeric: true })
  })
})

const pick = (id: string) => {
  emit('select', id)
  emit('close')
}
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-50 flex items-end sm:items-center justify-center bg-black/60 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <div
        class="w-full max-w-md rounded-t-3xl sm:rounded-3xl border-t sm:border p-4 space-y-3 shadow-2xl max-h-[82vh] flex flex-col"
        :class="theme === 'light'
          ? 'bg-white border-slate-300 text-slate-900'
          : 'bg-[#18191d] border-zinc-800 text-zinc-100'"
      >
        <div class="flex items-center justify-between gap-2">
          <h3 class="font-extrabold text-[17px]">Выбор площадки ({{ sites.length }})</h3>
          <button
            type="button"
            @click="emit('close')"
            class="w-8 h-8 rounded-full border flex items-center justify-center text-xs font-bold"
            :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
          >
            ✕
          </button>
        </div>

        <div class="flex items-center gap-2">
          <input
            v-model="query"
            type="text"
            placeholder="Поиск по названию или пулу..."
            class="flex-1 px-3 py-2 rounded-xl border text-[14px]"
            :class="theme === 'light'
              ? 'bg-slate-50 border-slate-300 text-slate-900 placeholder:text-slate-500'
              : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder:text-zinc-500'"
          />
          <button
            type="button"
            @click="onlyProblems = !onlyProblems"
            class="px-3 py-2 rounded-xl border text-[12px] font-extrabold whitespace-nowrap transition"
            :class="onlyProblems
              ? (theme === 'light' ? 'bg-red-50 border-red-400 text-red-700' : 'bg-red-500/15 border-red-500/40 text-red-400')
              : (theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-300')"
          >
            Сбои ({{ problemSites.length }})
          </button>
        </div>

        <div class="overflow-y-auto space-y-1.5 pr-0.5 flex-1">
          <button
            type="button"
            @click="pick('all')"
            class="w-full px-3 py-2.5 rounded-xl border flex items-center justify-between text-left transition"
            :class="selectedSiteId === 'all'
              ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500 text-slate-900' : 'bg-emerald-500/15 border-emerald-500 text-zinc-100')
              : (theme === 'light' ? 'bg-slate-50 border-slate-300 hover:bg-slate-100 text-slate-900' : 'bg-[#121316] border-zinc-800 hover:bg-zinc-800/70 text-zinc-100')"
          >
            <span class="font-extrabold text-[14px]">Все площадки</span>
            <span class="text-[13px] font-mono font-semibold" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              {{ activeCount }}/{{ totalCount }} • {{ totalPH }} PH/s
            </span>
          </button>

          <button
            v-for="s in filteredSites"
            :key="s.id"
            type="button"
            @click="pick(s.id)"
            class="w-full px-3 py-2.5 rounded-xl border flex items-center justify-between gap-2 text-left transition"
            :class="selectedSiteId === s.id
              ? (theme === 'light' ? 'bg-emerald-50 border-emerald-500' : 'bg-emerald-500/15 border-emerald-500')
              : (theme === 'light' ? 'bg-white border-slate-300 hover:bg-slate-50' : 'bg-[#121316] border-zinc-800 hover:bg-zinc-800/70')"
          >
            <div class="min-w-0">
              <div class="flex items-center gap-1.5 min-w-0">
                <span
                  class="w-2 h-2 rounded-full shrink-0"
                  :class="isSiteWhitelistActive(s) ? 'bg-violet-500 animate-pulse' : (isSiteStale(s) ? 'bg-amber-500 animate-pulse' : (s.alarm_count > 0 || s.offline_count > 0 ? 'bg-red-500' : 'bg-emerald-500'))"
                />
                <span class="font-extrabold text-[14px] truncate" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">{{ s.name }}</span>
                <span
                  v-if="isSiteWhitelistActive(s)"
                  class="px-1.5 py-0.5 rounded border text-[10px] font-bold whitespace-nowrap shrink-0"
                  :class="theme === 'light'
                    ? 'bg-violet-100 border-violet-300 text-violet-800'
                    : 'bg-violet-500/20 border-violet-500/40 text-violet-300'"
                  :title="s.whitelist_detail || 'Включён режим белых списков'"
                >
                  🛡 БС
                </span>
              </div>
              <div
                class="text-[12px] font-mono truncate mt-0.5 flex items-center gap-1.5"
                :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'"
              >
                <span
                  v-if="getSitePoolBadge(s)"
                  :class="getSitePoolBadge(s)?.warn
                    ? (theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold')
                    : (theme === 'light' ? 'text-cyan-700 font-semibold' : 'text-cyan-400')"
                >
                  {{ getSitePoolBadge(s)?.text }}
                </span>
                <span
                  v-if="s.updated_unix && s.updated_unix > 0"
                  :class="isSiteStale(s)
                    ? (theme === 'light' ? 'text-amber-700 font-bold' : 'text-amber-400 font-bold')
                    : ''"
                >
                  • {{ isSiteStale(s) ? `⚠ ${getSiteAgeLabel(s)}` : formatLocalTime(s.updated_unix) }}
                </span>
              </div>
            </div>

            <div class="text-right shrink-0 font-mono">
              <div class="text-[14px] font-extrabold" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">{{ s.active_count }}/{{ s.total_count }}</div>
              <div class="text-[12px] font-semibold" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">{{ s.total_ph.toFixed(1) }} PH/s</div>
            </div>
          </button>

          <div v-if="filteredSites.length === 0" class="py-6 text-center text-sm" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Площадки не найдены
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>