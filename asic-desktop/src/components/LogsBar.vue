<script setup lang="ts">
import { computed, ref } from 'vue';
import { ChevronDown, ChevronUp, Terminal, Trash2 } from 'lucide-vue-next';

const props = defineProps<{
  logs: string[];
}>();

const emit = defineEmits<{
  (e: 'clear'): void;
}>();

const open = ref(false);

const latest = computed(() => props.logs[0] ?? 'Логов пока нет');
const hasErrors = computed(() =>
  props.logs.slice(0, 5).some((l) => /ошиб|fail|error|api:|scan:/i.test(l) && !/найдено устройств/i.test(l))
);
</script>

<template>
  <div
    class="fixed bottom-0 left-56 right-0 z-30 border-t border-zinc-800 bg-zinc-950/95 backdrop-blur-sm transition-all"
    :class="open ? 'h-48' : 'h-7'"
  >
    <!-- Header bar -->
    <div class="w-full h-7 px-4 flex items-center justify-between gap-2 text-[11px] hover:bg-zinc-900/80 transition-colors">
      <button
        @click="open = !open"
        class="flex-1 h-full flex items-center gap-2 min-w-0 text-left"
      >
        <Terminal class="w-3.5 h-3.5 shrink-0" :class="hasErrors ? 'text-amber-400' : 'text-zinc-500'" />
        <span class="text-zinc-400 font-medium shrink-0">Логи ({{ logs.length }})</span>
        <span class="text-zinc-500 truncate font-mono">{{ latest }}</span>
      </button>

      <div class="flex items-center gap-1 shrink-0">
        <button
          v-if="logs.length > 0"
          @click.stop="emit('clear')"
          class="p-1 rounded text-zinc-500 hover:text-red-400 hover:bg-zinc-800 transition-colors"
          title="Очистить логи"
        >
          <Trash2 class="w-3 h-3" />
        </button>
        <button
          @click="open = !open"
          class="p-1 text-zinc-500 hover:text-zinc-300"
        >
          <ChevronDown v-if="open" class="w-3.5 h-3.5" />
          <ChevronUp v-else class="w-3.5 h-3.5" />
        </button>
      </div>
    </div>

    <!-- Scrollable log list -->
    <div v-if="open" class="h-[calc(100%-1.75rem)] overflow-y-auto px-4 py-1.5 font-mono text-[11px] space-y-0.5 bg-zinc-950">
      <div v-if="logs.length === 0" class="text-zinc-600 py-2">
        Записей нет.
      </div>
      <div
        v-for="(line, i) in logs"
        :key="i"
        class="leading-relaxed break-all"
        :class="
          /найдено устройств/i.test(line)
            ? 'text-emerald-400/90'
            : /ошиб|fail|error|api:|scan:/i.test(line)
              ? 'text-amber-300/90'
              : 'text-zinc-400'
        "
      >
        {{ line }}
      </div>
    </div>
  </div>
</template>