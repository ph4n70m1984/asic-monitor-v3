<script setup lang="ts">
import { computed } from 'vue'
import type { SiteGroupView } from './SiteAccordion.vue'

const props = defineProps<{
  sites: SiteGroupView[]
  modelValue: string // 'all' | site.id
  theme: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void
}>()

const totalActive = computed(() => props.sites.reduce((s, x) => s + x.active_count, 0))
const totalAll = computed(() => props.sites.reduce((s, x) => s + x.total_count, 0))
</script>

<template>
  <div class="flex items-center gap-2 overflow-x-auto pb-1 no-scrollbar">
    <button
      type="button"
      @click="emit('update:modelValue', 'all')"
      class="inline-flex items-center gap-2 px-3 py-1.5 rounded-full border text-xs font-bold whitespace-nowrap transition shrink-0"
      :class="modelValue === 'all'
        ? 'bg-emerald-600 text-white border-emerald-600'
        : (theme === 'light'
          ? 'bg-white border-slate-200 text-slate-700 hover:bg-slate-50'
          : 'bg-[#1a1b1e] border-zinc-800 text-zinc-300 hover:bg-zinc-800')"
    >
      <span>Все</span>
      <span class="font-mono text-[11px] opacity-80">{{ totalActive }}/{{ totalAll }}</span>
    </button>

    <button
      v-for="s in sites"
      :key="s.id"
      type="button"
      @click="emit('update:modelValue', s.id)"
      class="inline-flex items-center gap-2 px-3 py-1.5 rounded-full border text-xs font-bold whitespace-nowrap transition shrink-0"
      :class="modelValue === s.id
        ? 'bg-emerald-600 text-white border-emerald-600'
        : (theme === 'light'
          ? 'bg-white border-slate-200 text-slate-700 hover:bg-slate-50'
          : 'bg-[#1a1b1e] border-zinc-800 text-zinc-300 hover:bg-zinc-800')"
    >
      <span
        class="w-2 h-2 rounded-full shrink-0"
        :class="s.is_stale
          ? 'bg-amber-500 animate-pulse'
          : (s.alarm_count > 0 ? 'bg-red-500' : 'bg-emerald-500')"
      />
      <span>{{ s.name }}</span>
      <span class="font-mono text-[11px] opacity-80">{{ s.active_count }}/{{ s.total_count }}</span>
    </button>
  </div>
</template>

<style scoped>
.no-scrollbar { scrollbar-width: none; }
.no-scrollbar::-webkit-scrollbar { display: none; }
</style>