<script setup lang="ts">
import { ref, computed } from 'vue'
import { formatLogLine } from '../utils/time'

const props = defineProps<{
  theme: 'dark' | 'light'
  logs: string[]
}>()

const query = ref('')

const filteredLogs = computed(() => {
  const list = (props.logs || []).map(formatLogLine)
  const q = query.value.trim().toLowerCase()
  if (!q) return list
  return list.filter(line => line.toLowerCase().includes(q))
})
</script>

<template>
  <main class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-3">
    <div class="flex items-center justify-between gap-2">
      <h2 class="font-extrabold text-base">Журнал событий и команд</h2>
      <input
        v-model="query"
        type="text"
        placeholder="Фильтр по IP или ошибке..."
        class="px-3 py-1.5 rounded-xl border text-xs font-mono w-48 sm:w-64"
        :class="theme === 'light'
          ? 'bg-white border-slate-300 text-slate-900'
          : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
      />
    </div>

    <div
      class="rounded-2xl border p-4 font-mono text-[13px] space-y-1.5 max-h-[74vh] overflow-y-auto"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div v-if="filteredLogs.length === 0" :class="theme === 'light' ? 'text-slate-400' : 'text-zinc-500'">
        Записей не найдено
      </div>
      <div
        v-for="(l, idx) in filteredLogs"
        :key="idx"
        class="border-b pb-1.5 break-words"
        :class="theme === 'light' ? 'text-slate-800 border-slate-100' : 'text-zinc-300 border-zinc-800/80'"
      >
        {{ l }}
      </div>
    </div>
  </main>
</template>