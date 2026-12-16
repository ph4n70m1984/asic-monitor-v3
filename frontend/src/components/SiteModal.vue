<script setup lang="ts">
import { ref } from 'vue'
import { FarmService } from '../../bindings/asic-monitor/internal/service'
import type { VPNProfileConfig } from './VPNModal.vue'

export interface SiteConfig {
  id: string
  name: string
  cidr: string
  user: string
  pass: string
  enabled: boolean
  vpn_mode: 'direct' | 'auto' | 'profile'
  vpn_profile_id: string
}

const props = defineProps<{
  site?: SiteConfig | null
  vpnProfiles: VPNProfileConfig[]
  theme?: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', site: SiteConfig): void
}>()

const form = ref<SiteConfig>({
  id: props.site?.id || `site-${Date.now()}`,
  name: props.site?.name || '',
  cidr: props.site?.cidr || '192.168.124.0/24',
  user: props.site?.user || '',
  pass: props.site?.pass || '',
  enabled: props.site?.enabled ?? true,
  vpn_mode: props.site?.vpn_mode || (props.vpnProfiles.length > 0 ? 'auto' : 'direct'),
  vpn_profile_id: props.site?.vpn_profile_id || (props.vpnProfiles[0]?.id || '')
})

const testStatus = ref<{ ok: boolean; text: string } | null>(null)
const testing = ref(false)
const errorMsg = ref('')

const applyPreset = (u: string, p: string) => {
  form.value.user = u
  form.value.pass = p
}

const testConnection = async () => {
  testing.value = true
  testStatus.value = null
  try {
    const msg = await FarmService.TestSiteConnection(form.value as any)
    testStatus.value = { ok: true, text: msg }
  } catch (err: any) {
    testStatus.value = { ok: false, text: err?.message || String(err) }
  } finally {
    testing.value = false
  }
}

const submit = () => {
  if (!form.value.name.trim() || !form.value.cidr.trim()) {
    errorMsg.value = 'Укажите название площадки и подсеть'
    return
  }
  emit('save', { ...form.value })
}
</script>

<template>
  <div class="fixed inset-0 z-50 bg-black/65 backdrop-blur-xs flex items-center justify-center p-3 overflow-y-auto">
    <div
      class="w-full max-w-lg rounded-2xl shadow-2xl border overflow-hidden my-auto"
      :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
    >
      <div
        class="px-5 py-4 border-b flex items-center justify-between"
        :class="theme === 'light' ? 'border-slate-200 bg-slate-50' : 'border-zinc-800 bg-[#222428]'"
      >
        <div>
          <h2 class="font-bold text-base">
            {{ site ? 'Редактирование площадки' : 'Новая площадка' }}
          </h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Автоподбор паролей: Vnish (admin/admin), Bitmain (root/root)
          </p>
        </div>
        <button
          @click="emit('close')"
          class="w-8 h-8 rounded-full flex items-center justify-center font-bold transition"
          :class="theme === 'light' ? 'hover:bg-slate-200 text-slate-600' : 'hover:bg-zinc-700 text-zinc-300'"
        >
          ✕
        </button>
      </div>

      <div class="p-5 space-y-4">
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
          <div>
            <label class="block text-xs font-semibold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              Название площадки
            </label>
            <input
              v-model="form.name"
              placeholder="Контейнер №1"
              class="w-full px-3 py-2 rounded-xl border text-sm font-medium focus:outline-emerald-500"
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
                : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
            />
          </div>
          <div>
            <label class="block text-xs font-semibold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              Подсеть (CIDR)
            </label>
            <input
              v-model="form.cidr"
              placeholder="192.168.124.0/24"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono focus:outline-emerald-500"
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
                : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
            />
          </div>
          <div>
            <label class="block text-xs font-semibold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              Логин ASIC (необяз.)
            </label>
            <input
              v-model="form.user"
              placeholder="Авто (admin / root)"
              class="w-full px-3 py-2 rounded-xl border text-sm"
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
                : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
            />
          </div>
          <div>
            <label class="block text-xs font-semibold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              Пароль ASIC (необяз.)
            </label>
            <input
              v-model="form.pass"
              type="password"
              placeholder="Авто"
              class="w-full px-3 py-2 rounded-xl border text-sm"
              :class="theme === 'light'
                ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
                : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
            />
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-1.5">
          <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">Быстрый выбор:</span>
          <button
            type="button"
            @click="applyPreset('admin', 'admin')"
            class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
            :class="theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            Vnish (admin/admin)
          </button>
          <button
            type="button"
            @click="applyPreset('root', 'root')"
            class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
            :class="theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            Bitmain (root/root)
          </button>
          <button
            type="button"
            @click="applyPreset('super', 'super')"
            class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
            :class="theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
          >
            WhatsMiner (super)
          </button>
        </div>

        <div class="space-y-2.5 pt-2 border-t" :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'">
          <label class="block text-xs font-bold" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
            Маршрут до подсети
          </label>
          <div
            class="grid grid-cols-3 gap-1.5 p-1 rounded-xl"
            :class="theme === 'light' ? 'bg-slate-100' : 'bg-zinc-800'"
          >
            <button
              type="button"
              @click="form.vpn_mode = 'direct'"
              class="py-2 px-2 rounded-lg text-xs font-bold transition"
              :class="form.vpn_mode === 'direct'
                ? (theme === 'light' ? 'bg-white text-slate-900 shadow-xs' : 'bg-zinc-200 text-zinc-900')
                : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
            >
              Локальная сеть
            </button>
            <button
              type="button"
              @click="form.vpn_mode = 'auto'"
              class="py-2 px-2 rounded-lg text-xs font-bold transition"
              :class="form.vpn_mode === 'auto'
                ? 'bg-emerald-600 text-white shadow-xs'
                : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
            >
              Авто VPN
            </button>
            <button
              type="button"
              @click="form.vpn_mode = 'profile'"
              class="py-2 px-2 rounded-lg text-xs font-bold transition"
              :class="form.vpn_mode === 'profile'
                ? 'bg-emerald-600 text-white shadow-xs'
                : (theme === 'light' ? 'text-slate-600' : 'text-zinc-400')"
            >
              Выбрать VPN
            </button>
          </div>

          <div v-if="form.vpn_mode === 'profile'">
            <select
              v-if="vpnProfiles.length > 0"
              v-model="form.vpn_profile_id"
              class="w-full px-3 py-2 rounded-xl border text-xs font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
            >
              <option v-for="vp in vpnProfiles" :key="vp.id" :value="vp.id">
                {{ vp.name }}
              </option>
            </select>
            <div v-else class="text-xs text-amber-500 bg-amber-500/10 p-2.5 rounded-xl border border-amber-500/30">
              Сначала добавьте хотя бы один VPN-профиль во вкладке настроек.
            </div>
          </div>
        </div>

        <button
          type="button"
          :disabled="testing"
          @click="testConnection"
          class="w-full py-2.5 rounded-xl font-bold text-xs transition border"
          :class="theme === 'light'
            ? 'bg-amber-50 hover:bg-amber-100 border-amber-300 text-amber-900'
            : 'bg-amber-500/15 hover:bg-amber-500/25 border-amber-500/30 text-amber-300'"
        >
          {{ testing ? 'Поиск ASIC в подсети...' : 'Проверить доступность ASIC' }}
        </button>

        <div
          v-if="testStatus"
          class="px-3 py-2 rounded-xl text-xs font-semibold border"
          :class="testStatus.ok
            ? 'bg-emerald-500/15 text-emerald-500 border-emerald-500/30'
            : 'bg-red-500/15 text-red-500 border-red-500/30'"
        >
          {{ testStatus.text }}
        </div>

        <div v-if="errorMsg" class="text-xs text-red-500 font-semibold">{{ errorMsg }}</div>
      </div>

      <div
        class="px-5 py-3.5 border-t grid grid-cols-2 gap-3"
        :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#222428] border-zinc-800'"
      >
        <button
          type="button"
          @click="emit('close')"
          class="py-2.5 rounded-xl border font-bold text-xs transition"
          :class="theme === 'light'
            ? 'border-slate-300 bg-white text-slate-700 hover:bg-slate-100'
            : 'border-zinc-700 bg-zinc-800 text-zinc-200 hover:bg-zinc-700'"
        >
          Отмена
        </button>
        <button type="button" @click="submit" class="py-2.5 rounded-xl bg-emerald-600 text-white font-bold text-xs hover:bg-emerald-500">
          Сохранить площадку
        </button>
      </div>
    </div>
  </div>
</template>