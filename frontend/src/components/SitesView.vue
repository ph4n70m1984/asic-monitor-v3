<script setup lang="ts">
import type { SiteConfig } from './SiteModal.vue'
import type { VPNProfileConfig } from './VPNModal.vue'

const props = defineProps<{
  theme: 'dark' | 'light'
  vpnProfiles: VPNProfileConfig[]
  siteConfigs: SiteConfig[]
}>()

const emit = defineEmits<{
  (e: 'add-vpn'): void
  (e: 'edit-vpn', vp: VPNProfileConfig): void
  (e: 'delete-vpn', id: string): void
  (e: 'add-site'): void
  (e: 'edit-site', sc: SiteConfig): void
  (e: 'delete-site', id: string): void
  (e: 'rescan-site', id: string): void
}>()

const vpnBadgeText = (sc: SiteConfig) => {
  if (sc.vpn_mode === 'server') return `Агент (API): ${sc.site_tag || '—'}`
  if (sc.vpn_mode === 'direct') return 'Локальная сеть'
  if (sc.vpn_mode === 'profile') {
    const found = props.vpnProfiles.find(v => v.id === sc.vpn_profile_id)
    return found ? `VPN: ${found.name}` : 'VPN не выбран'
  }
  return 'Авто VPN (по AllowedIPs)'
}
</script>

<template>
  <main class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-6">
    <section class="space-y-3">
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-extrabold text-base">WireGuard VPN-туннели ({{ vpnProfiles.length }})</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Маршрутизация по AllowedIPs
          </p>
        </div>
        <button
          @click="emit('add-vpn')"
          class="px-3.5 py-2 rounded-xl border text-[13px] font-bold transition"
          :class="theme === 'light'
            ? 'bg-white hover:bg-slate-100 border-slate-300 text-slate-800'
            : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-100'"
        >
          + Добавить VPN
        </button>
      </div>

      <div class="space-y-2">
        <div
          v-for="vp in vpnProfiles"
          :key="vp.id"
          class="p-3.5 rounded-2xl border flex items-center justify-between gap-3"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div>
            <div class="font-bold text-[15px]">{{ vp.name }}</div>
            <div class="text-xs text-emerald-600 font-semibold">Активен</div>
          </div>

          <div class="flex items-center gap-2">
            <button
              @click="emit('edit-vpn', vp)"
              class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
              :class="theme === 'light'
                ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
                : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
            >
              Изменить
            </button>
            <button
              @click="emit('delete-vpn', vp.id)"
              class="px-3 py-1.5 rounded-xl bg-red-500/15 hover:bg-red-500/25 text-xs font-bold text-red-500"
            >
              ✕
            </button>
          </div>
        </div>
      </div>
    </section>

    <section class="space-y-3">
      <div class="flex items-center justify-between">
        <h2 class="font-extrabold text-base">Площадки и подсети ({{ siteConfigs.length }})</h2>
        <button
          @click="emit('add-site')"
          class="px-3.5 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-[13px] font-bold"
        >
          + Добавить площадку
        </button>
      </div>

      <div class="space-y-2.5">
        <div
          v-for="sc in siteConfigs"
          :key="sc.id"
          class="p-4 rounded-2xl border flex items-center justify-between gap-3"
          :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
        >
          <div>
            <div class="font-bold text-[15px]">{{ sc.name }}</div>
            <div class="text-xs font-mono mt-0.5" :class="theme === 'light' ? 'text-slate-600' : 'text-zinc-400'">
              {{ sc.vpn_mode === 'server' ? (sc.server_url || 'Relay API') : sc.cidr }} • {{ vpnBadgeText(sc) }}
            </div>
          </div>

          <div class="flex items-center gap-2">
            <button
              @click="emit('rescan-site', sc.id)"
              class="px-3 py-1.5 rounded-xl bg-emerald-500/15 hover:bg-emerald-500/25 border border-emerald-500/30 text-xs font-bold text-emerald-600"
            >
              {{ sc.vpn_mode === 'server' ? 'Обновить' : 'Скан' }}
            </button>
            <button
              @click="emit('edit-site', sc)"
              class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
              :class="theme === 'light'
                ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
                : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
            >
              Настроить
            </button>
            <button
              @click="emit('delete-site', sc.id)"
              class="px-3 py-1.5 rounded-xl bg-red-500/15 hover:bg-red-500/25 text-xs font-bold text-red-500"
            >
              ✕
            </button>
          </div>
        </div>
      </div>
    </section>
  </main>
</template>