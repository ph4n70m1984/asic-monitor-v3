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

const props = defineProps<{
  theme: 'dark' | 'light'
  plugin: PluginManifest | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'save', pluginId: string, config: Record<string, any>): void
}>()

const form = ref<Record<string, any>>({})

watch(() => props.plugin, (p) => {
  if (!p) return
  const next: Record<string, any> = {}
  for (const f of p.fields || []) {
    next[f.key] = p.config?.[f.key] ?? f.default ?? (f.type === 'bool' ? false : f.type === 'number' ? 0 : '')
  }
  form.value = next
}, { immediate: true })

const onSave = () => {
  if (!props.plugin) return
  emit('save', props.plugin.id, { ...form.value })
  emit('close')
}
</script>

<template>
  <div v-if="plugin" class="fixed inset-0 z-50 bg-black/60 backdrop-blur-xs flex items-center justify-center p-4" @click.self="emit('close')">
    <div
      class="w-full max-w-md rounded-2xl border p-4 space-y-4 shadow-xl"
      :class="theme === 'light' ? 'bg-white border-slate-200 text-slate-900' : 'bg-[#1a1b1e] border-zinc-800 text-zinc-100'"
    >
      <div class="flex items-start justify-between gap-2">
        <div>
          <h3 class="font-extrabold text-base">{{ plugin.name }}</h3>
          <p class="text-xs opacity-60">v{{ plugin.version }} • {{ plugin.description }}</p>
        </div>
        <button type="button" @click="emit('close')" class="w-8 h-8 rounded-lg border text-xs opacity-70 hover:opacity-100"
          :class="theme === 'light' ? 'border-slate-200' : 'border-zinc-700'">✕</button>
      </div>

      <div class="space-y-3 max-h-[60vh] overflow-y-auto pr-1">
        <div v-for="f in plugin.fields" :key="f.key" class="space-y-1">
          <!-- Bool -->
          <label v-if="f.type === 'bool'" class="flex items-center justify-between gap-3 p-2.5 rounded-xl border cursor-pointer"
            :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'">
            <span class="text-xs font-bold">{{ f.label }}</span>
            <input v-model="form[f.key]" type="checkbox" class="w-5 h-5 accent-emerald-600" />
          </label>

          <!-- Остальные типы -->
          <template v-else>
            <label class="block text-xs font-bold" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-300'">
              {{ f.label }}
            </label>

            <select v-if="f.type === 'select'" v-model="form[f.key]"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'">
              <option v-for="opt in f.options" :key="opt.value" :value="opt.value">{{ opt.label }}</option>
            </select>

            <textarea v-else-if="f.type === 'textarea'" v-model="form[f.key]" rows="3" :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-xs font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'" />

            <input v-else-if="f.type === 'number'" v-model.number="form[f.key]" type="number" :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'" />

            <input v-else v-model="form[f.key]" :type="f.type === 'password' ? 'password' : 'text'" :placeholder="f.placeholder"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono"
              :class="theme === 'light' ? 'bg-white border-slate-300' : 'bg-[#121316] border-zinc-700'" />

            <p v-if="f.help" class="text-[11px] opacity-60">{{ f.help }}</p>
          </template>
        </div>
      </div>

      <div class="flex gap-2 pt-1">
        <button type="button" @click="emit('close')"
          class="flex-1 py-2.5 rounded-xl border text-xs font-bold"
          :class="theme === 'light' ? 'bg-slate-100 border-slate-300 text-slate-800' : 'bg-zinc-800 border-zinc-700 text-zinc-200'">
          Отмена
        </button>
        <button type="button" @click="onSave"
          class="flex-1 py-2.5 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-extrabold">
          Сохранить
        </button>
      </div>
    </div>
  </div>
</template>