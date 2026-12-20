<script setup lang="ts">
const props = defineProps<{
  site: { id: string; name: string }
  theme: 'dark' | 'light'
  refreshing: boolean
  hasPowerRelay: boolean
  relayBusy?: boolean
}>()

const emit = defineEmits<{
  (e: 'rescan', siteId: string): void
  (e: 'batch', siteId: string, siteName: string, action: 'resume' | 'pause'): void
  (e: 'power-relay', siteId: string, siteName: string, action: 'on' | 'off' | 'cycle'): void
}>()
</script>

<template>
  <div
    class="rounded-xl border px-3 py-2 space-y-2 text-[13px]"
    :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
  >
    <div class="flex items-center justify-between gap-2">
      <span class="font-extrabold truncate">{{ site.name }}</span>
      <div class="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          :disabled="refreshing"
          @click="emit('rescan', site.id)"
          class="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg border font-bold disabled:opacity-50"
          :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
        >
          <span :class="{ 'animate-spin inline-block': refreshing }">↻</span>
          <span>{{ refreshing ? 'Опрос...' : 'Обновить' }}</span>
        </button>
        <button
          type="button"
          @click="emit('batch', site.id, site.name, 'resume')"
          class="px-2.5 py-1.5 rounded-lg border font-bold"
          :class="theme === 'light'
            ? 'bg-emerald-50 text-emerald-800 border-emerald-400'
            : 'bg-emerald-600/20 text-emerald-400 border-emerald-500/30'"
        >
          ▶ Все
        </button>
        <button
          type="button"
          @click="emit('batch', site.id, site.name, 'pause')"
          class="px-2.5 py-1.5 rounded-lg border font-bold"
          :class="theme === 'light'
            ? 'bg-red-50 text-red-700 border-red-300'
            : 'bg-red-600/20 text-red-400 border-red-500/30'"
        >
          ⏸ Все
        </button>
      </div>
    </div>

    <!-- Кнопки управления вводным автоматом площадки (плагин power-relay) -->
    <div
      v-if="hasPowerRelay"
      class="flex items-center justify-between gap-2 pt-2 border-t"
      :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'"
    >
      <span class="text-[12px] font-bold opacity-75">⚡ Питание площадки:</span>
      <div class="flex items-center gap-1.5 shrink-0">
        <button
          type="button"
          :disabled="relayBusy"
          @click="emit('power-relay', site.id, site.name, 'on')"
          class="px-2.5 py-1 rounded-lg border text-[12px] font-extrabold disabled:opacity-40"
          :class="theme === 'light'
            ? 'bg-emerald-50 hover:bg-emerald-100 border-emerald-400 text-emerald-900'
            : 'bg-emerald-500/15 hover:bg-emerald-500/25 border-emerald-500/40 text-emerald-300'"
        >
          ВКЛ
        </button>
        <button
          type="button"
          :disabled="relayBusy"
          @click="emit('power-relay', site.id, site.name, 'cycle')"
          class="px-2.5 py-1 rounded-lg border text-[12px] font-extrabold disabled:opacity-40"
          :class="theme === 'light'
            ? 'bg-amber-50 hover:bg-amber-100 border-amber-400 text-amber-900'
            : 'bg-amber-500/15 hover:bg-amber-500/25 border-amber-500/40 text-amber-300'"
        >
          Ребут
        </button>
        <button
          type="button"
          :disabled="relayBusy"
          @click="emit('power-relay', site.id, site.name, 'off')"
          class="px-2.5 py-1 rounded-lg border text-[12px] font-extrabold disabled:opacity-40"
          :class="theme === 'light'
            ? 'bg-red-50 hover:bg-red-100 border-red-300 text-red-800'
            : 'bg-red-500/15 hover:bg-red-500/25 border-red-500/40 text-red-300'"
        >
          ВЫКЛ
        </button>
      </div>
    </div>
  </div>
</template>