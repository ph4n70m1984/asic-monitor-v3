<script setup lang="ts">
defineProps<{
  theme: 'dark' | 'light'
  version: string
  activeVpns: number
  hasVpnProfiles: boolean
  reconnectingVpn: boolean
  showLogout?: boolean
}>()

const emit = defineEmits<{
  (e: 'open-sites'): void
  (e: 'reconnect-vpn'): void
  (e: 'toggle-theme'): void
  (e: 'logout'): void
}>()
</script>

<template>
  <header
    class="sticky top-0 z-30 px-4 pt-[max(0.75rem,env(safe-area-inset-top))] pb-2.5 flex items-center justify-between gap-2 transition-colors"
    :class="theme === 'light' ? 'bg-[#f4f6f9]/95 backdrop-blur-xs' : 'bg-[#121316]/95 backdrop-blur-xs'"
  >
    <div class="flex items-center gap-2.5 min-w-0">
      <span class="w-7 h-7 rounded-full bg-amber-400 text-white font-black text-sm flex items-center justify-center shadow-2xs shrink-0">
        ₿
      </span>
      <span class="font-extrabold text-[18px] tracking-tight truncate">
        ASIC Monitor <span class="font-semibold" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">• v{{ version }}</span>
      </span>
    </div>

    <div class="flex items-center gap-2 shrink-0">
      <div
        class="inline-flex items-center rounded-full border overflow-hidden"
        :class="activeVpns > 0
          ? (theme === 'light' ? 'bg-emerald-50 border-emerald-300' : 'bg-emerald-500/15 border-emerald-500/30')
          : (theme === 'light' ? 'bg-slate-200/80 border-slate-300' : 'bg-zinc-800 border-zinc-700')"
      >
        <button
          type="button"
          @click="emit('open-sites')"
          class="inline-flex items-center gap-1.5 pl-3 pr-2 py-1.5 text-xs font-extrabold transition"
          :class="activeVpns > 0
            ? (theme === 'light' ? 'text-emerald-800' : 'text-emerald-300')
            : (theme === 'light' ? 'text-slate-700' : 'text-zinc-400')"
        >
          <svg class="w-3 h-3" viewBox="0 0 24 24" fill="currentColor">
            <path d="M12 2a5 5 0 0 0-5 5v3H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-8a2 2 0 0 0-2-2h-1V7a5 5 0 0 0-5-5zm3 8H9V7a3 3 0 1 1 6 0v3z"/>
          </svg>
          <span>{{ activeVpns > 0 ? `VPN: OK (${activeVpns})` : 'VPN: OFF' }}</span>
        </button>

        <button
          v-if="hasVpnProfiles"
          type="button"
          :disabled="reconnectingVpn"
          @click="emit('reconnect-vpn')"
          class="px-2.5 py-1.5 border-l flex items-center justify-center transition"
          :class="activeVpns > 0
            ? (theme === 'light' ? 'border-emerald-300 text-emerald-800 hover:bg-emerald-100' : 'border-emerald-500/30 text-emerald-300 hover:bg-emerald-500/25')
            : (theme === 'light' ? 'border-slate-300 text-slate-700 hover:bg-slate-200' : 'border-zinc-700 text-zinc-300 hover:bg-zinc-700')"
          title="Переподключить WG"
        >
          <svg class="w-3.5 h-3.5" :class="{ 'animate-spin': reconnectingVpn }" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round">
            <path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8" />
            <path d="M21 3v5h-5" />
          </svg>
        </button>
      </div>

      <button
        type="button"
        @click="emit('toggle-theme')"
        class="w-9 h-9 rounded-full border flex items-center justify-center transition"
        :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-800' : 'bg-[#1e2025] border-zinc-800 text-zinc-200'"
        title="Сменить тему"
      >
        <svg v-if="theme === 'dark'" class="w-4 h-4 text-amber-300" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
          <circle cx="12" cy="12" r="4" /><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
        </svg>
        <svg v-else class="w-4 h-4 text-slate-800" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2">
          <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />
        </svg>
      </button>

      <button
        v-if="showLogout"
        type="button"
        @click="emit('logout')"
        class="w-9 h-9 rounded-full border flex items-center justify-center transition"
        :class="theme === 'light'
          ? 'bg-white border-slate-300 text-slate-700 hover:border-red-400 hover:text-red-600'
          : 'bg-[#1e2025] border-zinc-800 text-zinc-300 hover:border-red-500/50 hover:text-red-300'"
        title="Выйти из аккаунта"
      >
        <svg class="w-4 h-4" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
          <path d="M17 16l4-4m0 0l-4-4m4 4H7m6 4v1a3 3 0 0 1-3 3H6a3 3 0 0 1-3-3V7a3 3 0 0 1 3-3h4a3 3 0 0 1 3 3v1" />
        </svg>
      </button>
    </div>
  </header>
</template>