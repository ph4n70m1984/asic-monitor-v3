<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { FarmService } from '../../bindings/asic-monitor/internal/service'

export interface VPNProfileConfig {
  id: string
  name: string
  enabled: boolean
  wg_config_raw: string
}

const props = defineProps<{
  profile?: VPNProfileConfig | null
  theme?: 'dark' | 'light'
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', profile: VPNProfileConfig): void
}>()

const form = ref<VPNProfileConfig>({
  id: props.profile?.id || `vpn-${Date.now()}`,
  name: props.profile?.name || '',
  enabled: props.profile?.enabled ?? true,
  wg_config_raw: props.profile?.wg_config_raw || ''
})

const vpnTab = ref<'qr' | 'raw' | 'manual'>('qr')
const vpnInfo = ref<{ address: string; endpoint: string; public_key: string } | null>(null)
const testStatus = ref<{ ok: boolean; text: string } | null>(null)
const testing = ref(false)
const errorMsg = ref('')

const manual = ref({
  private_key: '',
  address: '10.8.0.2/24',
  public_key: '',
  preshared_key: '',
  endpoint: '',
  allowed_ips: '192.168.0.0/16',
  keepalive: 25
})

onMounted(async () => {
  if (form.value.wg_config_raw) {
    try {
      vpnInfo.value = await FarmService.InspectVPNConfig(form.value.wg_config_raw)
    } catch {}
  }
})

const handleFile = (e: Event) => {
  const file = (e.target as HTMLInputElement).files?.[0]
  if (file) decodeImageFile(file)
}

const handlePaste = (e: ClipboardEvent) => {
  const item = Array.from(e.clipboardData?.items || []).find(i => i.type.startsWith('image/'))
  const file = item?.getAsFile()
  if (file) decodeImageFile(file)
}

const decodeImageFile = (file: File) => {
  errorMsg.value = ''
  const reader = new FileReader()
  reader.onload = async () => {
    try {
      const res = await FarmService.ParseVPNQRCode(reader.result as string)
      form.value.wg_config_raw = res.raw_config
      vpnInfo.value = res
    } catch (err: any) {
      errorMsg.value = err?.message || String(err)
    }
  }
  reader.readAsDataURL(file)
}

const buildManual = async () => {
  errorMsg.value = ''
  try {
    const res = await FarmService.BuildManualVPNConfig(manual.value)
    form.value.wg_config_raw = res.raw_config
    vpnInfo.value = res
  } catch (err: any) {
    errorMsg.value = err?.message || String(err)
  }
}

const testVPN = async () => {
  testing.value = true
  testStatus.value = null
  try {
    const msg = await FarmService.TestVPNProfile(form.value)
    testStatus.value = { ok: true, text: msg }
  } catch (err: any) {
    testStatus.value = { ok: false, text: err?.message || String(err) }
  } finally {
    testing.value = false
  }
}

const submit = () => {
  if (!form.value.name.trim()) {
    form.value.name = `WG-${String(Date.now()).slice(-3)}`
  }
  if (!form.value.wg_config_raw.trim()) {
    errorMsg.value = 'Добавьте конфигурацию WireGuard (QR, текст .conf или вручную)'
    return
  }
  emit('save', { ...form.value })
}
</script>

<template>
  <div @paste="handlePaste" class="fixed inset-0 z-50 bg-black/65 backdrop-blur-xs flex items-center justify-center p-3 overflow-y-auto">
    <div
      class="w-full max-w-xl rounded-2xl shadow-2xl border overflow-hidden my-auto"
      :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
    >
      <div
        class="px-5 py-4 border-b flex items-center justify-between"
        :class="theme === 'light' ? 'border-slate-200 bg-slate-50' : 'border-zinc-800 bg-[#222428]'"
      >
        <div>
          <h2 class="font-bold text-base">
            {{ profile ? 'Редактирование VPN-туннеля' : 'Новый WireGuard VPN' }}
          </h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Один туннель может обслуживать сразу несколько подсетей из AllowedIPs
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

      <div class="p-5 space-y-4 max-h-[80vh] overflow-y-auto">
        <div>
          <label class="block text-xs font-semibold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
            Название туннеля
          </label>
          <input
            v-model="form.name"
            placeholder="Например: Главный роутер Keenetic (WG1)"
            class="w-full px-3 py-2 rounded-xl border text-sm font-medium focus:outline-emerald-500"
            :class="theme === 'light'
              ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
              : 'bg-[#121316] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
          />
        </div>

        <div
          class="space-y-3 p-3.5 rounded-2xl border"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#141518] border-zinc-800'"
        >
          <div
            class="grid grid-cols-3 gap-1 p-1 rounded-xl"
            :class="theme === 'light' ? 'bg-slate-200/80' : 'bg-zinc-800'"
          >
            <button
              type="button"
              @click="vpnTab = 'qr'"
              class="py-1.5 rounded-lg text-xs font-bold transition"
              :class="vpnTab === 'qr' ? 'bg-emerald-600 text-white shadow-xs' : (theme === 'light' ? 'text-slate-700' : 'text-zinc-300')"
            >
              QR-код
            </button>
            <button
              type="button"
              @click="vpnTab = 'raw'"
              class="py-1.5 rounded-lg text-xs font-bold transition"
              :class="vpnTab === 'raw' ? 'bg-emerald-600 text-white shadow-xs' : (theme === 'light' ? 'text-slate-700' : 'text-zinc-300')"
            >
              Текст .conf
            </button>
            <button
              type="button"
              @click="vpnTab = 'manual'"
              class="py-1.5 rounded-lg text-xs font-bold transition"
              :class="vpnTab === 'manual' ? 'bg-emerald-600 text-white shadow-xs' : (theme === 'light' ? 'text-slate-700' : 'text-zinc-300')"
            >
              Вручную
            </button>
          </div>

          <label
            v-if="vpnTab === 'qr'"
            class="flex flex-col items-center justify-center p-5 border-2 border-dashed rounded-2xl cursor-pointer text-center gap-1.5 transition"
            :class="theme === 'light'
              ? 'border-slate-300 hover:border-emerald-500 bg-white text-slate-700'
              : 'border-zinc-700 hover:border-emerald-500 bg-[#1a1b1e] text-zinc-200'"
          >
            <span class="text-xs font-bold">Выберите файл QR-кода или сфотографируйте</span>
            <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
              На ПК можно вставить скриншот через Ctrl+V
            </span>
            <input type="file" accept="image/*" capture="environment" class="hidden" @change="handleFile" />
          </label>

          <textarea
            v-else-if="vpnTab === 'raw'"
            v-model="form.wg_config_raw"
            rows="6"
            placeholder="[Interface]&#10;PrivateKey = ...&#10;Address = 10.8.0.2/24&#10;&#10;[Peer]&#10;PublicKey = ...&#10;Endpoint = vpn.site.net:51820&#10;AllowedIPs = 192.168.124.0/24"
            class="w-full p-3 rounded-xl border text-xs font-mono focus:outline-emerald-500"
            :class="theme === 'light'
              ? 'bg-white border-slate-300 text-slate-900 placeholder-slate-400'
              : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100 placeholder-zinc-500'"
          />

          <div v-else class="grid grid-cols-1 sm:grid-cols-2 gap-2">
            <input
              v-model="manual.private_key"
              type="password"
              placeholder="PrivateKey клиента"
              class="px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="manual.address"
              placeholder="Address (10.8.0.2/24)"
              class="px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="manual.public_key"
              placeholder="PublicKey сервера"
              class="px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="manual.endpoint"
              placeholder="Endpoint (IP:Port)"
              class="px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="manual.allowed_ips"
              placeholder="AllowedIPs (192.168.1.0/24)"
              class="px-3 py-2 rounded-xl border text-xs font-mono sm:col-span-2"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <button type="button" @click="buildManual" class="sm:col-span-2 py-2 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-bold">
              Сформировать конфиг
            </button>
          </div>

          <div v-if="vpnInfo" class="grid grid-cols-2 gap-2 pt-1">
            <div
              class="p-2.5 rounded-xl border"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
            >
              <div class="text-[10px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">Адрес клиента</div>
              <div class="text-xs font-bold font-mono" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
                {{ vpnInfo.address }}
              </div>
            </div>
            <div
              class="p-2.5 rounded-xl border"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
            >
              <div class="text-[10px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">Endpoint</div>
              <div class="text-xs font-bold font-mono truncate" :class="theme === 'light' ? 'text-slate-900' : 'text-zinc-100'">
                {{ vpnInfo.endpoint }}
              </div>
            </div>
          </div>
        </div>

        <button
          type="button"
          :disabled="testing"
          @click="testVPN"
          class="w-full py-2.5 rounded-xl font-bold text-xs transition border"
          :class="theme === 'light'
            ? 'bg-amber-50 hover:bg-amber-100 border-amber-300 text-amber-900'
            : 'bg-amber-500/15 hover:bg-amber-500/25 border-amber-500/30 text-amber-300'"
        >
          {{ testing ? 'Проверка туннеля...' : 'Проверить WireGuard туннель' }}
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
          Сохранить VPN
        </button>
      </div>
    </div>
  </div>
</template>