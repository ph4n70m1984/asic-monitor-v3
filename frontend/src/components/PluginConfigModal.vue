<script setup lang="ts">
import { ref, watch } from 'vue'

export interface FieldOption {
  label: string
  value: string
}

export interface FieldSchema {
  key: string
  label: string
  type: 'string' | 'password' | 'number' | 'bool' | 'select' | 'textarea'
  default?: any
  placeholder?: string
  help?: string
  options?: FieldOption[]
}

export interface PluginManifest {
  id: string
  name: string
  version: string
  description: string
  enabled: boolean
  fields: FieldSchema[]
  config: Record<string, any>
}

export interface SiteOption {
  id: string
  name: string
  site_tag?: string
}

interface PoolRuleRow {
  site_id: string
  stratums: string
  worker: string
}

interface RelayRuleRow {
  site_id: string
  protocol: 'tuya_local' | 'ewelink_lan'
  ip: string
  device_id: string
  local_key: string
  channel: number
}

const props = defineProps<{
  theme: 'dark' | 'light'
  plugin: PluginManifest | null
  sites?: SiteOption[]
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', pluginId: string, config: Record<string, any>): void
}>()

const form = ref<Record<string, any>>({})
const poolRules = ref<PoolRuleRow[]>([])
const relayRules = ref<RelayRuleRow[]>([])

const onFieldFocus = (event: FocusEvent) => {
  const target = event.target as HTMLElement | null
  if (!target) return
  const tag = target.tagName
  if (tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT') return
  setTimeout(() => {
    target.scrollIntoView({ behavior: 'smooth', block: 'center' })
  }, 300)
}

const parsePoolRules = (raw: string): PoolRuleRow[] => {
  const rows: PoolRuleRow[] = []
  for (const line of String(raw || '').split('\n')) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const parts = trimmed.split('|')
    if (parts.length < 2) continue
    rows.push({
      site_id: parts[0].trim(),
      stratums: parts[1].trim(),
      worker: (parts[2] || '').trim()
    })
  }
  return rows
}

const serializePoolRules = (rows: PoolRuleRow[]): string => {
  return rows
    .filter(r => r.site_id.trim() !== '' && (r.stratums.trim() !== '' || r.worker.trim() !== ''))
    .map(r => `${r.site_id.trim()} | ${r.stratums.trim()} | ${r.worker.trim()}`)
    .join('\n')
}

const addPoolRule = () => {
  const defaultSiteId = props.sites && props.sites.length > 0 ? props.sites[0].id : '*'
  poolRules.value.push({
    site_id: defaultSiteId,
    stratums: '',
    worker: ''
  })
}

const removePoolRule = (idx: number) => {
  poolRules.value.splice(idx, 1)
}

const parseRelayRules = (raw: string): RelayRuleRow[] => {
  const rows: RelayRuleRow[] = []
  for (const line of String(raw || '').split('\n')) {
    const trimmed = line.trim()
    if (!trimmed || trimmed.startsWith('#')) continue
    const parts = trimmed.split('|').map(p => p.trim())
    if (parts.length < 5) continue
    const proto = parts[1].toLowerCase() === 'ewelink_lan' ? 'ewelink_lan' : 'tuya_local'
    const ch = Number(parts[5])
    rows.push({
      site_id: parts[0],
      protocol: proto,
      ip: parts[2] || '',
      device_id: parts[3] || '',
      local_key: parts[4] || '',
      channel: Number.isFinite(ch) ? ch : 0
    })
  }
  return rows
}

const serializeRelayRules = (rows: RelayRuleRow[]): string => {
  return rows
    .filter(r => r.site_id.trim() !== '' && r.ip.trim() !== '' && r.device_id.trim() !== '')
    .map(r =>
      `${r.site_id.trim()} | ${r.protocol} | ${r.ip.trim()} | ${r.device_id.trim()} | ${r.local_key.trim()} | ${Number.isFinite(Number(r.channel)) ? Number(r.channel) : 0}`
    )
    .join('\n')
}

const addRelayRule = () => {
  const defaultSiteId = props.sites && props.sites.length > 0 ? props.sites[0].id : ''
  relayRules.value.push({
    site_id: defaultSiteId,
    protocol: 'tuya_local',
    ip: '',
    device_id: '',
    local_key: '',
    channel: 0
  })
}

const removeRelayRule = (idx: number) => {
  relayRules.value.splice(idx, 1)
}

watch(() => props.plugin, (p) => {
  if (!p) return
  const next: Record<string, any> = {}
  for (const f of p.fields || []) {
    next[f.key] = p.config?.[f.key] ?? f.default ?? (f.type === 'bool' ? false : f.type === 'number' ? 0 : '')
  }
  form.value = next

  if (p.id === 'pool-guard') {
    poolRules.value = parsePoolRules(next.rules || '')
    relayRules.value = []
  } else if (p.id === 'power-relay') {
    relayRules.value = parseRelayRules(next.rules || '')
    poolRules.value = []
  } else {
    poolRules.value = []
    relayRules.value = []
  }
}, { immediate: true })

const selectedSiteIDs = (key: string): string[] => {
  const raw = String(form.value[key] || '')
  return raw
    .split(',')
    .map(s => s.trim())
    .filter(Boolean)
}

const isSiteSelected = (key: string, siteId: string): boolean => {
  return selectedSiteIDs(key).includes(siteId)
}

const toggleSiteChip = (key: string, siteId: string) => {
  if (!siteId) {
    form.value[key] = ''
    return
  }
  const current = selectedSiteIDs(key)
  const idx = current.indexOf(siteId)
  if (idx >= 0) {
    current.splice(idx, 1)
  } else {
    current.push(siteId)
  }
  form.value[key] = current.join(', ')
}

const onSave = () => {
  if (!props.plugin) return
  const payload = { ...form.value }
  if (props.plugin.id === 'pool-guard') {
    payload.rules = serializePoolRules(poolRules.value)
  } else if (props.plugin.id === 'power-relay') {
    payload.rules = serializeRelayRules(relayRules.value)
  }
  emit('save', props.plugin.id, payload)
  emit('close')
}
</script>

<template>
  <div
    v-if="plugin"
    class="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4"
    @click.self="emit('close')"
  >
    <div
      class="w-full max-w-md max-h-[90dvh] flex flex-col rounded-2xl border p-4 gap-4 shadow-xl"
      :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
    >
      <div class="flex items-start justify-between gap-2 shrink-0">
        <div>
          <h3 class="font-extrabold text-base">{{ plugin.name }}</h3>
          <p class="text-xs opacity-60">v{{ plugin.version }} • {{ plugin.description }}</p>
        </div>
        <button
          type="button"
          @click="emit('close')"
          class="w-8 h-8 rounded-lg border text-xs opacity-70 hover:opacity-100 shrink-0"
          :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-700'"
        >✕</button>
      </div>

      <div
        class="space-y-3 flex-1 min-h-0 overflow-y-auto pr-1 pb-6 scroll-pb-6"
        @focusin="onFieldFocus"
      >
        <div v-for="f in plugin.fields" :key="f.key" class="space-y-1">
          <!-- Bool -->
          <label
            v-if="f.type === 'bool'"
            class="flex items-center justify-between gap-3 p-2.5 rounded-xl border cursor-pointer"
            :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
          >
            <span class="text-xs font-bold">{{ f.label }}</span>
            <input v-model="form[f.key]" type="checkbox" class="w-5 h-5 accent-emerald-600" />
          </label>

          <!-- Остальные типы -->
          <template v-else>
            <label class="block text-xs font-bold" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              {{ f.label }}
            </label>

            <!-- Визуальный редактор правил для pool-guard -->
            <div v-if="plugin.id === 'pool-guard' && f.key === 'rules'" class="space-y-2.5 pt-1">
              <div
                v-if="poolRules.length === 0"
                class="p-3 rounded-xl border border-dashed text-center text-xs opacity-60"
                :class="theme === 'light' ? 'border-slate-300 bg-slate-50' : 'border-zinc-700 bg-[#121316]'"
              >
                Правила не добавлены — мониторинг не активен
              </div>

              <div
                v-for="(rule, idx) in poolRules"
                :key="idx"
                class="p-3 rounded-xl border space-y-2"
                :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
              >
                <div class="flex items-center justify-between gap-2">
                  <select
                    v-model="rule.site_id"
                    class="flex-1 px-2.5 py-1.5 rounded-lg border text-xs font-bold"
                    :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
                  >
                    <option value="*">Все площадки (*)</option>
                    <option v-for="st in (sites || [])" :key="st.id" :value="st.id">
                      {{ st.name }} ({{ st.id }})
                    </option>
                  </select>

                  <button
                    type="button"
                    @click="removePoolRule(idx)"
                    class="w-7 h-7 rounded-lg border text-xs font-bold text-red-500 hover:bg-red-500/15 transition shrink-0"
                    :class="theme === 'light' ? 'border-slate-300' : 'border-zinc-700'"
                    title="Удалить правило"
                  >
                    ✕
                  </button>
                </div>

                <div class="space-y-1">
                  <span class="block text-[10px] font-bold uppercase opacity-60">Разрешённые пулы (через запятую)</span>
                  <input
                    v-model="rule.stratums"
                    type="text"
                    :placeholder="form.use_regex ? '^stratum\\+tcp://.*trustpool\\.cc' : 'trustpool.cc, emcd.io'"
                    class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                    :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                  />
                </div>

                <div class="space-y-1">
                  <span class="block text-[10px] font-bold uppercase opacity-60">Префикс или имя воркера</span>
                  <input
                    v-model="rule.worker"
                    type="text"
                    :placeholder="form.use_regex ? '^WorkerName\\..*' : 'WorkerName.'"
                    class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                    :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                  />
                </div>
              </div>

              <button
                type="button"
                @click="addPoolRule"
                class="w-full py-2 rounded-xl border border-dashed text-xs font-extrabold transition"
                :class="theme === 'light'
                  ? 'border-emerald-400 text-emerald-700 bg-emerald-50 hover:bg-emerald-100'
                  : 'border-emerald-500/40 text-emerald-400 bg-emerald-500/10 hover:bg-emerald-500/20'"
              >
                + Добавить правило
              </button>
            </div>

            <!-- Визуальный конструктор автоматов для power-relay -->
            <div v-else-if="plugin.id === 'power-relay' && f.key === 'rules'" class="space-y-2.5 pt-1">
              <div
                v-if="relayRules.length === 0"
                class="p-3 rounded-xl border border-dashed text-center text-xs opacity-60"
                :class="theme === 'light' ? 'border-slate-300 bg-slate-50' : 'border-zinc-700 bg-[#121316]'"
              >
                Автоматы не добавлены — управление питанием не настроено
              </div>

              <div
                v-for="(rule, idx) in relayRules"
                :key="idx"
                class="p-3 rounded-xl border space-y-2"
                :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
              >
                <div class="flex items-center justify-between gap-2">
                  <select
                    v-model="rule.site_id"
                    class="flex-1 min-w-0 px-2.5 py-1.5 rounded-lg border text-xs font-bold"
                    :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
                  >
                    <option disabled value="">Выберите площадку...</option>
                    <option v-for="st in (sites || [])" :key="st.id" :value="st.id">
                      {{ st.name }}{{ st.site_tag ? ` (${st.site_tag})` : '' }}
                    </option>
                  </select>

                  <select
                    v-model="rule.protocol"
                    class="px-2 py-1.5 rounded-lg border text-xs font-bold shrink-0"
                    :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
                  >
                    <option value="tuya_local">Smart Life (Tuya)</option>
                    <option value="ewelink_lan">eWeLink (Sonoff)</option>
                  </select>

                  <button
                    type="button"
                    @click="removeRelayRule(idx)"
                    class="w-7 h-7 rounded-lg border text-xs font-bold text-red-500 hover:bg-red-500/15 transition shrink-0"
                    :class="theme === 'light' ? 'border-slate-300' : 'border-zinc-700'"
                    title="Удалить автомат"
                  >
                    ✕
                  </button>
                </div>

                <div class="grid grid-cols-2 gap-2">
                  <div class="space-y-1">
                    <span class="block text-[10px] font-bold uppercase opacity-60">IP автомата</span>
                    <input
                      v-model="rule.ip"
                      type="text"
                      placeholder="192.168.1.50"
                      class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                      :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                    />
                  </div>
                  <div class="space-y-1">
                    <span class="block text-[10px] font-bold uppercase opacity-60">Device ID</span>
                    <input
                      v-model="rule.device_id"
                      type="text"
                      placeholder="bf123456"
                      class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                      :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                    />
                  </div>
                </div>

                <div class="grid grid-cols-3 gap-2">
                  <div class="col-span-2 space-y-1">
                    <span class="block text-[10px] font-bold uppercase opacity-60">Local Key</span>
                    <input
                      v-model="rule.local_key"
                      type="text"
                      placeholder="localkey123"
                      class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                      :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                    />
                  </div>
                  <div class="space-y-1">
                    <span class="block text-[10px] font-bold uppercase opacity-60">Канал</span>
                    <input
                      v-model.number="rule.channel"
                      type="number"
                      min="0"
                      placeholder="0"
                      class="w-full px-2.5 py-1.5 rounded-lg border text-xs font-mono"
                      :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#1a1b1e] border-zinc-700'"
                    />
                  </div>
                </div>
              </div>

              <button
                type="button"
                @click="addRelayRule"
                class="w-full py-2 rounded-xl border border-dashed text-xs font-extrabold transition"
                :class="theme === 'light'
                  ? 'border-emerald-400 text-emerald-700 bg-emerald-50 hover:bg-emerald-100'
                  : 'border-emerald-500/40 text-emerald-400 bg-emerald-500/10 hover:bg-emerald-500/20'"
              >
                + Добавить умный автомат
              </button>
            </div>

            <!-- Чипы выбора площадок для поля site_ids -->
            <div v-else-if="f.key === 'site_ids' && sites && sites.length > 0" class="flex flex-wrap gap-2 pt-1">
              <button
                type="button"
                @click="toggleSiteChip(f.key, '')"
                class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
                :class="selectedSiteIDs(f.key).length === 0
                  ? 'bg-emerald-500/20 text-emerald-400 border-emerald-500/40'
                  : (theme === 'light'
                    ? 'bg-slate-100 text-slate-600 border-slate-300 hover:bg-slate-200'
                    : 'bg-zinc-800/80 text-zinc-400 border-zinc-700 hover:bg-zinc-800')"
              >
                Все площадки
              </button>

              <button
                v-for="st in sites"
                :key="st.id"
                type="button"
                @click="toggleSiteChip(f.key, st.id)"
                class="px-3 py-1.5 rounded-xl border text-xs font-bold transition"
                :class="isSiteSelected(f.key, st.id)
                  ? 'bg-emerald-500/20 text-emerald-400 border-emerald-500/40'
                  : (theme === 'light'
                    ? 'bg-slate-100 text-slate-600 border-slate-300 hover:bg-slate-200'
                    : 'bg-zinc-800/80 text-zinc-400 border-zinc-700 hover:bg-zinc-800')"
              >
                {{ st.name }}
              </button>
            </div>

            <select
              v-else-if="f.type === 'select'"
              v-model="form[f.key]"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'"
            >
              <option v-for="opt in f.options" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
            </select>

            <textarea
              v-else-if="f.type === 'textarea'"
              v-model="form[f.key]"
              rows="3"
              :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'"
            />

            <input
              v-else-if="f.type === 'number'"
              v-model.number="form[f.key]"
              type="number"
              :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'"
            />

            <input
              v-else
              v-model="form[f.key]"
              :type="f.type === 'password' ? 'password' : 'text'"
              :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'"
            />

            <p v-if="f.help && !((plugin.id === 'pool-guard' || plugin.id === 'power-relay') && f.key === 'rules')" class="text-[11px] opacity-60">{{ f.help }}</p>
          </template>
        </div>
      </div>

      <div class="flex gap-2 pt-1 shrink-0">
        <button
          type="button"
          @click="emit('close')"
          class="flex-1 py-2.5 rounded-xl border text-xs font-bold"
          :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'"
        >
          Отмена
        </button>
        <button
          type="button"
          @click="onSave"
          class="flex-1 py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold"
        >
          Сохранить
        </button>
      </div>
    </div>
  </div>
</template>