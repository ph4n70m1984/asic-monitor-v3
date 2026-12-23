<script setup lang="ts">
defineProps<{
  activeTab: 'farm' | 'sites' | 'logs' | 'settings'
  theme: 'dark' | 'light'
  hasUpdate?: boolean
}>()

const emit = defineEmits<{
  (e: 'update:activeTab', tab: 'farm' | 'sites' | 'logs' | 'settings'): void
}>()
</script>

<template>
  <nav
    class="fixed bottom-0 inset-x-0 z-30 border-t grid grid-cols-4 pt-2 pb-[max(0.5rem,env(safe-area-inset-bottom))] px-1"
    :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#18191d] border-zinc-800'"
  >
    <button
      @click="emit('update:activeTab', 'farm')"
      class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
      :class="activeTab === 'farm' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
    >
      <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="m3 9 9-7 9 7v11a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><polyline points="9 22 9 12 15 12 15 22"/>
      </svg>
      <span>Ферма</span>
    </button>

    <button
      @click="emit('update:activeTab', 'sites')"
      class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
      :class="activeTab === 'sites' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
    >
      <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/>
      </svg>
      <span>Площадки</span>
    </button>

    <button
      @click="emit('update:activeTab', 'logs')"
      class="flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
      :class="activeTab === 'logs' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
    >
      <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
        <path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><polyline points="14 2 14 8 20 8"/><line x1="16" y1="13" x2="8" y2="13"/><line x1="16" y1="17" x2="8" y2="17"/>
      </svg>
      <span>Логи</span>
    </button>

    <button
      @click="emit('update:activeTab', 'settings')"
      class="relative flex flex-col items-center justify-center gap-1 py-1 text-xs font-bold transition"
      :class="activeTab === 'settings' ? 'text-emerald-600' : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
    >
      <span class="relative inline-flex">
        <svg class="w-5 h-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>
        </svg>
        <span
          v-if="hasUpdate"
          class="absolute -top-0.5 -right-1 w-2 h-2 rounded-full bg-sky-500 ring-2"
          :class="theme === 'light' ? 'ring-white' : 'ring-[#18191d]'"
        />
      </span>
      <span>Настройки</span>
    </button>
  </nav>
</template>