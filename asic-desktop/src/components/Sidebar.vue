<script setup lang="ts">
import { computed, ref } from 'vue';
import type { SiteGroupView } from '../api/tauri';
import { useTheme } from '../composables/useTheme';
import {
  LayoutGrid,
  Search,
  Settings,
  AlertTriangle,
  ChevronRight,
  ChevronDown,
  RefreshCw,
  Sun,
  Moon,
} from 'lucide-vue-next';

const props = defineProps<{
  sites: SiteGroupView[];
  selectedSiteId: string | null;
  polling?: boolean;
}>();

const emit = defineEmits<{
  (e: 'select-site', siteId: string | null): void;
  (e: 'open-settings'): void;
  (e: 'poll-now'): void;
}>();

const { theme, toggleTheme } = useTheme();
const query = ref('');
const othersExpanded = ref(false);

const filteredSites = computed(() => {
  const q = query.value.trim().toLowerCase();
  if (!q) return props.sites;
  return props.sites.filter((s) => s.name.toLowerCase().includes(q) || s.id.toLowerCase().includes(q));
});

const attentionSites = computed(() =>
  filteredSites.value.filter((s) => s.alarm_count > 0 || s.is_stale || s.whitelist_active)
);

const healthySites = computed(() =>
  filteredSites.value.filter((s) => !(s.alarm_count > 0 || s.is_stale || s.whitelist_active))
);

function badgeFor(s: SiteGroupView) {
  if (s.alarm_count > 0) return { text: String(s.alarm_count), cls: 'bg-red-500/15 text-red-400 border-red-500/30' };
  if (s.whitelist_active) return { text: 'БС', cls: 'bg-purple-500/15 text-purple-300 border-purple-500/30' };
  if (s.is_stale) return { text: 'stale', cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30' };
  return null;
}

function dotFor(s: SiteGroupView) {
  if (s.alarm_count > 0) return 'bg-red-500';
  if (s.whitelist_active) return 'bg-purple-400';
  if (s.is_stale) return 'bg-amber-400';
  return 'bg-emerald-500';
}
</script>

<template>
  <aside class="w-60 shrink-0 h-full bg-zinc-900 border-r border-zinc-800 flex flex-col select-none">
    <!-- Logo -->
    <div class="h-14 px-4 flex items-center justify-between border-b border-zinc-800">
      <div class="flex items-center gap-2">
        <div class="w-2.5 h-2.5 rounded-full bg-emerald-500" />
        <span class="font-semibold text-sm tracking-tight text-zinc-100">ASIC Monitor</span>
        <span class="text-[10px] px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-400">v3</span>
      </div>
      <div class="flex items-center gap-1">
        <button
          @click="toggleTheme"
          class="p-1.5 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800 transition-colors"
          :title="theme === 'dark' ? 'Светлая тема' : 'Тёмная тема'"
        >
          <Sun v-if="theme === 'dark'" class="w-3.5 h-3.5" />
          <Moon v-else class="w-3.5 h-3.5" />
        </button>
        <button
          @click="emit('poll-now')"
          class="p-1.5 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800 transition-colors"
          title="Обновить сейчас"
        >
          <RefreshCw class="w-3.5 h-3.5" :class="{ 'animate-spin': polling }" />
        </button>
      </div>
    </div>

    <!-- Search -->
    <div class="p-3 border-b border-zinc-800/80">
      <div class="relative">
        <Search class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2" />
        <input
          v-model="query"
          type="text"
          placeholder="Фильтр площадок..."
          class="w-full h-8 pl-8 pr-2.5 rounded-md bg-zinc-950 border border-zinc-800 text-xs text-zinc-200 placeholder:text-zinc-500 focus:outline-none focus:border-zinc-600"
        />
      </div>
    </div>

    <!-- Navigation -->
    <nav class="flex-1 overflow-y-auto px-2 py-2 space-y-3">
      <button
        @click="emit('select-site', null)"
        class="w-full flex items-center justify-between px-2.5 py-2 rounded-md text-xs font-medium transition-colors"
        :class="
          selectedSiteId === null
            ? 'bg-zinc-800 text-zinc-100'
            : 'text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/50'
        "
      >
        <span class="flex items-center gap-2">
          <LayoutGrid class="w-3.5 h-3.5" />
          Все площадки
        </span>
        <span class="tabular-nums text-[11px] text-zinc-500">{{ sites.length }}</span>
      </button>

      <!-- ATTENTION -->
      <div v-if="attentionSites.length > 0" class="space-y-0.5">
        <div class="px-2.5 pb-1 flex items-center gap-1.5 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
          <AlertTriangle class="w-3 h-3 text-amber-400" />
          Attention ({{ attentionSites.length }})
        </div>
        <button
          v-for="s in attentionSites"
          :key="s.id"
          @click="emit('select-site', s.id)"
          class="w-full flex items-center justify-between px-2.5 py-1.5 rounded-md text-xs transition-colors"
          :class="
            selectedSiteId === s.id
              ? 'bg-zinc-800 text-zinc-100'
              : 'text-zinc-300 hover:bg-zinc-800/50'
          "
        >
          <span class="flex items-center gap-2 min-w-0">
            <span class="w-2 h-2 rounded-full shrink-0" :class="dotFor(s)" />
            <span class="truncate">{{ s.name }}</span>
          </span>
          <span
            v-if="badgeFor(s)"
            class="ml-2 shrink-0 px-1.5 py-0.5 rounded text-[10px] font-medium border tabular-nums"
            :class="badgeFor(s)!.cls"
          >
            {{ badgeFor(s)!.text }}
          </span>
        </button>
      </div>

      <!-- OTHER SITES -->
      <div class="space-y-0.5">
        <button
          @click="othersExpanded = !othersExpanded"
          class="w-full px-2.5 pb-1 flex items-center justify-between text-[10px] font-semibold uppercase tracking-wider text-zinc-500 hover:text-zinc-300"
        >
          <span>Остальные ({{ healthySites.length }})</span>
          <component :is="othersExpanded || query ? ChevronDown : ChevronRight" class="w-3 h-3" />
        </button>
        <div v-if="othersExpanded || query" class="space-y-0.5">
          <button
            v-for="s in healthySites"
            :key="s.id"
            @click="emit('select-site', s.id)"
            class="w-full flex items-center justify-between px-2.5 py-1.5 rounded-md text-xs transition-colors"
            :class="
              selectedSiteId === s.id
                ? 'bg-zinc-800 text-zinc-100'
                : 'text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/50'
            "
          >
            <span class="flex items-center gap-2 min-w-0">
              <span class="w-2 h-2 rounded-full shrink-0 bg-emerald-500" />
              <span class="truncate">{{ s.name }}</span>
            </span>
            <span class="tabular-nums text-[10px] text-zinc-500">
              {{ s.active_count }}/{{ s.total_count }}
            </span>
          </button>
        </div>
      </div>
    </nav>

    <!-- Bottom -->
    <div class="p-2 border-t border-zinc-800">
      <button
        @click="emit('open-settings')"
        class="w-full flex items-center gap-2 px-2.5 py-2 rounded-md text-xs text-zinc-400 hover:text-zinc-100 hover:bg-zinc-800/60 transition-colors"
      >
        <Settings class="w-3.5 h-3.5" />
        Настройки
      </button>
    </div>
  </aside>
</template>