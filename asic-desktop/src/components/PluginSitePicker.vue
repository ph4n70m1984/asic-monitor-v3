<script setup lang="ts">
import { computed } from 'vue';
import type { SiteConfig } from '../api/tauri';
import { Check } from 'lucide-vue-next';

const props = defineProps<{
  modelValue: string;
  sites: SiteConfig[];
}>();

const emit = defineEmits<{
  (e: 'update:modelValue', value: string): void;
}>();

const selectedIds = computed(() => {
  return new Set(
    (props.modelValue ?? '')
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
  );
});

const isAllSelected = computed(() => selectedIds.value.size === 0);

function selectAll() {
  emit('update:modelValue', '');
}

function toggleSite(id: string) {
  const next = new Set(selectedIds.value);
  if (next.has(id)) {
    next.delete(id);
  } else {
    next.add(id);
  }
  emit('update:modelValue', Array.from(next).join(', '));
}
</script>

<template>
  <div class="space-y-1.5">
    <div class="flex flex-wrap gap-1.5">
      <!-- Кнопка "Все площадки" (пустой site_ids) -->
      <button
        type="button"
        @click="selectAll"
        class="h-7 px-2.5 rounded-lg text-[11px] border inline-flex items-center gap-1 transition-colors"
        :class="
          isAllSelected
            ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300 font-medium'
            : 'bg-zinc-900 border-zinc-800 text-zinc-400 hover:text-zinc-200 hover:border-zinc-700'
        "
      >
        <Check v-if="isAllSelected" class="w-3 h-3" />
        Все площадки
      </button>

      <!-- Чипы площадок -->
      <button
        v-for="s in sites"
        :key="s.id"
        type="button"
        @click="toggleSite(s.id)"
        class="h-7 px-2.5 rounded-lg text-[11px] border inline-flex items-center gap-1.5 transition-colors"
        :class="
          selectedIds.has(s.id)
            ? 'bg-emerald-500/15 border-emerald-500/40 text-emerald-300 font-medium'
            : 'bg-zinc-900 border-zinc-800 text-zinc-300 hover:border-zinc-600'
        "
      >
        <Check v-if="selectedIds.has(s.id)" class="w-3 h-3 shrink-0" />
        <span>{{ s.name || s.id }}</span>
        <span class="text-[9px] text-zinc-500">{{ s.vpn_mode === 'local' ? 'LAN' : 'Relay' }}</span>
      </button>
    </div>

    <div class="text-[10px] text-zinc-600">
      <template v-if="isAllSelected">
        Выбраны все площадки (включая новые, которые добавите позже).
      </template>
      <template v-else>
        Активно для площадок: {{ selectedIds.size }} из {{ sites.length }}
      </template>
    </div>
  </div>
</template>