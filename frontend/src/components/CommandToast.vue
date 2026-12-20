<script setup lang="ts">
export interface CommandStatusEvent {
  site_id: string
  command_id: string
  ip: string
  action: string
  status: 'queued' | 'sent' | 'ok' | 'error'
  error?: string
}

defineProps<{
  toast: CommandStatusEvent | null
  theme: 'dark' | 'light'
  offsetClass: string
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const formatActionLabel = (action: string): string => {
  switch (action) {
    case 'pause': return 'Пауза'
    case 'resume': return 'Старт'
    case 'restart': return 'Ребут'
    case 'set_pools': return 'Смена пулов'
    default: return action
  }
}
</script>

<template>
  <div
    v-if="toast"
    class="fixed inset-x-3 z-40 max-w-md mx-auto rounded-2xl border px-3.5 py-2.5 shadow-xl flex items-center justify-between gap-2 text-[13px] font-bold transition-all"
    :class="[
      offsetClass,
      toast.status === 'ok'
        ? (theme === 'light' ? 'bg-emerald-50 border-emerald-400 text-emerald-900' : 'bg-emerald-950/95 border-emerald-500/50 text-emerald-200')
        : toast.status === 'error'
          ? (theme === 'light' ? 'bg-red-50 border-red-400 text-red-900' : 'bg-red-950/95 border-red-500/50 text-red-200')
          : (theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1e2025] border-zinc-700 text-zinc-100')
    ]"
  >
    <div class="min-w-0 truncate">
      <span v-if="toast.status === 'queued'">⏳ В очереди: </span>
      <span v-else-if="toast.status === 'sent'">📤 Отправлено агенту: </span>
      <span v-else-if="toast.status === 'ok'">✅ Выполнено: </span>
      <span v-else>❌ Ошибка: </span>
      <span>{{ formatActionLabel(toast.action) }} → {{ toast.ip }}</span>
      <span v-if="toast.error" class="font-normal opacity-85"> ({{ toast.error }})</span>
    </div>
    <button
      type="button"
      @click="emit('close')"
      class="shrink-0 opacity-60 hover:opacity-100 px-1 text-xs font-extrabold"
    >
      ✕
    </button>
  </div>
</template>