<script setup lang="ts">
import { ref, computed } from 'vue'
import type { MinerView } from './SiteAccordion.vue'

export interface PoolEntry {
  url: string
  user: string
  password: string
}

export interface BatchPoolPayload {
  ips: string[]
  pools: PoolEntry[]
  worker_mode: 'keep' | 'template' | 'exact'
  concurrency: number
  restart: boolean
}

const props = defineProps<{
  theme: 'dark' | 'light'
  targets: MinerView[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'apply', payload: BatchPoolPayload): void
}>()

const workerMode = ref<'keep' | 'template' | 'exact'>('template')
const restartAfter = ref(false)
const concurrency = ref(3)
const confirmStep = ref(false)
const activePoolIdx = ref(0)

const pools = ref<PoolEntry[]>([
  { url: 'stratum+tcp://sha256.trustpool.cc:3333', user: 'account.{last_octet}', password: 'x' },
  { url: '', user: '', password: 'x' },
  { url: '', user: '', password: 'x' }
])

const presets = [
  { label: 'Trustpool', url: 'stratum+tcp://sha256.trustpool.cc:3333' },
  { label: 'EMCD', url: 'stratum+tcp://sha256.emcd.io:3333' },
  { label: 'ViaBTC', url: 'stratum+tcp://btc.viabtc.io:3333' }
]

const applyPreset = (url: string) => {
  pools.value[activePoolIdx.value].url = url
  if (!pools.value[activePoolIdx.value].password) {
    pools.value[activePoolIdx.value].password = 'x'
  }
}

const insertPlaceholder = (token: string) => {
  const p = pools.value[activePoolIdx.value]
  p.user = (p.user || '') + token
}

const expandPreview = (m: MinerView, tmpl: string): string => {
  if (workerMode.value === 'keep') return m.worker || m.ip
  if (workerMode.value === 'exact') return tmpl.trim()
  const parts = m.ip.split('.')
  const lastOctet = parts.length === 4 ? parts[3] : ''
  const macClean = (m.mac || '').replace(/[:\-]/g, '')
  const macLast4 = macClean.length > 4 ? macClean.slice(-4).toLowerCase() : macClean.toLowerCase()
  return (tmpl || '')
    .replaceAll('{worker}', m.worker || m.ip)
    .replaceAll('{ip}', m.ip)
    .replaceAll('{last_octet}', lastOctet)
    .replaceAll('{mac_last4}', macLast4)
}

const previewItems = computed(() => {
  const firstPool = pools.value[0]
  return props.targets.slice(0, 3).map(m => ({
    ip: m.ip,
    worker: m.worker || m.ip,
    resultUser: expandPreview(m, firstPool.user)
  }))
})

const hasValidPool = computed(() => pools.value.some(p => p.url.trim().length > 0))

const handleSubmit = () => {
  if (!hasValidPool.value) return
  if (!confirmStep.value) {
    confirmStep.value = true
    return
  }
  const activePools = pools.value
    .filter(p => p.url.trim().length > 0)
    .map(p => ({
      url: p.url.trim(),
      user: p.user.trim(),
      password: p.password.trim() || 'x'
    }))

  emit('apply', {
    ips: props.targets.map(t => t.ip),
    pools: activePools,
    worker_mode: workerMode.value,
    concurrency: concurrency.value,
    restart: restartAfter.value
  })
}
</script>

<template>
  <div
    class="fixed inset-0 z-50 flex items-center justify-center p-3 bg-black/60 backdrop-blur-xs"
    @click.self="emit('close')"
  >
    <div
      class="w-full max-w-lg rounded-2xl border shadow-2xl overflow-hidden flex flex-col max-h-[90vh]"
      :class="theme === 'light'
        ? 'bg-white border-slate-200 text-slate-900'
        : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
    >
      <!-- Заголовок -->
      <div
        class="px-4 py-3 border-b flex items-center justify-between"
        :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-800'"
      >
        <div>
          <h3 class="font-extrabold text-[16px]">Массовая смена пулов</h3>
          <p class="text-xs opacity-60">Выбрано устройств: {{ targets.length }}</p>
        </div>
        <button
          type="button"
          @click="emit('close')"
          class="w-8 h-8 rounded-full flex items-center justify-center opacity-60 hover:opacity-100"
        >
          ✕
        </button>
      </div>

      <!-- Контент -->
      <div class="p-4 space-y-4 overflow-y-auto text-xs">
        <!-- Режим имени воркера -->
        <div class="space-y-1.5">
          <div class="font-bold opacity-80">Имя воркера</div>
          <div class="grid grid-cols-3 gap-1.5">
            <button
              v-for="opt in [
                { id: 'keep', label: 'Оставить' },
                { id: 'template', label: 'По шаблону' },
                { id: 'exact', label: 'Одинаковый' }
              ]"
              :key="opt.id"
              type="button"
              @click="workerMode = opt.id as any; confirmStep = false"
              class="py-1.5 rounded-xl border font-bold transition"
              :class="workerMode === opt.id
                ? 'bg-emerald-600 text-white border-emerald-600'
                : (theme === 'light' ? 'bg-slate-50 border-slate-200 text-slate-700' : 'bg-zinc-900 border-zinc-700 text-zinc-300')"
            >
              {{ opt.label }}
            </button>
          </div>
        </div>

        <!-- Вкладки пулов 1 / 2 / 3 -->
        <div class="space-y-2.5">
          <div class="flex items-center justify-between">
            <div class="flex gap-1.5">
              <button
                v-for="idx in [0, 1, 2]"
                :key="idx"
                type="button"
                @click="activePoolIdx = idx"
                class="px-3 py-1 rounded-lg border font-bold transition"
                :class="activePoolIdx === idx
                  ? (theme === 'light' ? 'bg-cyan-50 border-cyan-400 text-cyan-900' : 'bg-cyan-500/20 border-cyan-500/50 text-cyan-200')
                  : (theme === 'light' ? 'bg-white border-slate-200 text-slate-600' : 'bg-zinc-900 border-zinc-800 text-zinc-400')"
              >
                Pool {{ idx + 1 }}
              </button>
            </div>

            <div class="flex gap-1">
              <button
                v-for="p in presets"
                :key="p.label"
                type="button"
                @click="applyPreset(p.url)"
                class="px-2 py-1 rounded-lg border text-[11px] font-semibold opacity-80 hover:opacity-100"
                :class="theme === 'light' ? 'border-slate-200 bg-slate-50' : 'border-zinc-700 bg-zinc-800'"
              >
                {{ p.label }}
              </button>
            </div>
          </div>

          <div class="space-y-2">
            <input
              v-model="pools[activePoolIdx].url"
              type="text"
              placeholder="stratum+tcp://host:port"
              @input="confirmStep = false"
              class="w-full px-3 py-2 rounded-xl border font-mono text-xs"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-zinc-900 border-zinc-700'"
            />

            <div v-if="workerMode !== 'keep'" class="space-y-1.5">
              <input
                v-model="pools[activePoolIdx].user"
                type="text"
                :placeholder="workerMode === 'template' ? 'account.{last_octet}' : 'account.worker'"
                @input="confirmStep = false"
                class="w-full px-3 py-2 rounded-xl border font-mono text-xs"
                :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-zinc-900 border-zinc-700'"
              />
              <div v-if="workerMode === 'template'" class="flex flex-wrap gap-1">
                <button
                  v-for="tok in ['{worker}', '{last_octet}', '{ip}', '{mac_last4}']"
                  :key="tok"
                  type="button"
                  @click="insertPlaceholder(tok)"
                  class="px-2 py-0.5 rounded-md border font-mono text-[10px] hover:border-emerald-500"
                  :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-zinc-800 border-zinc-700'"
                >
                  + {{ tok }}
                </button>
              </div>
            </div>

            <input
              v-model="pools[activePoolIdx].password"
              type="text"
              placeholder="Пароль (по умолчанию x)"
              class="w-full px-3 py-2 rounded-xl border font-mono text-xs"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-zinc-900 border-zinc-700'"
            />
          </div>
        </div>

        <!-- Предпросмотр -->
        <div
          v-if="previewItems.length > 0 && pools[0].url.trim()"
          class="rounded-xl border p-2.5 space-y-1 font-mono text-[11px]"
          :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-zinc-900/70 border-zinc-800'"
        >
          <div class="font-sans font-bold opacity-70 mb-1">Предпросмотр (Pool 1):</div>
          <div v-for="item in previewItems" :key="item.ip" class="truncate">
            <span class="opacity-60">{{ item.ip }}:</span>
            <span class="ml-1 text-emerald-500 font-bold">{{ item.resultUser || '—' }}</span>
          </div>
        </div>

        <!-- Опции -->
        <div class="flex items-center justify-between gap-3 pt-1">
          <label class="flex items-center gap-2 cursor-pointer font-semibold">
            <input v-model="restartAfter" type="checkbox" class="rounded accent-emerald-600" />
            <span>Перезагрузить после смены</span>
          </label>
          <label class="flex items-center gap-1.5 opacity-80">
            <span>Потоков:</span>
            <input
              v-model.number="concurrency"
              type="number"
              min="1"
              max="10"
              class="w-12 px-1.5 py-1 rounded-lg border text-center font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-zinc-900 border-zinc-700'"
            />
          </label>
        </div>
      </div>

      <!-- Кнопки -->
      <div
        class="px-4 py-3 border-t flex items-center justify-end gap-2"
        :class="theme === 'light' ? 'border-slate-200 bg-slate-50/70' : 'border-zinc-800 bg-zinc-900/40'"
      >
        <button
          type="button"
          @click="emit('close')"
          class="px-4 py-2 rounded-xl border font-bold text-xs"
          :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-700' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
        >
          Отмена
        </button>
        <button
          type="button"
          :disabled="!hasValidPool"
          @click="handleSubmit"
          class="px-4 py-2 rounded-xl font-extrabold text-xs text-white transition disabled:opacity-40"
          :class="confirmStep ? 'bg-amber-600 hover:bg-amber-500' : 'bg-emerald-600 hover:bg-emerald-500'"
        >
          {{ confirmStep ? `Подтвердить (${targets.length} ASIC)` : 'Применить пулы' }}
        </button>
      </div>
    </div>
  </div>
</template>