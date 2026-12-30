<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { pluginsAPI, type PluginDTO } from '../api/client'

interface FieldDef {
  key: string
  label: string
  placeholder: string
  secret?: boolean
}

interface PluginDef {
  id: string
  name: string
  description: string
  fields: FieldDef[]
}

const SECRET_MASK = '********'

const pluginDefs: PluginDef[] = [
  {
    id: 'telegram',
    name: 'Telegram Bot',
    description: 'Алерты об оффлайне, перегреве и смене статуса БС',
    fields: [
      { key: 'bot_token', label: 'Bot Token', placeholder: '123456:ABC-DEF...', secret: true },
      { key: 'chat_id', label: 'Chat ID', placeholder: '-1001234567890' },
    ],
  },
  {
    id: 'tuya',
    name: 'Tuya Relay',
    description: 'Управление умными реле и розетками перезагрузки',
    fields: [
      { key: 'api_key', label: 'Access ID / API Key', placeholder: 'tuya_access_id', secret: true },
      { key: 'api_secret', label: 'Access Secret', placeholder: 'tuya_secret', secret: true },
      { key: 'device_id', label: 'Device ID', placeholder: 'bf1234567890abcdef' },
    ],
  },
  {
    id: 'ewelink',
    name: 'eWeLink Relay',
    description: 'Дистанционное питание площадок и роутеров',
    fields: [
      { key: 'app_id', label: 'App ID', placeholder: 'ewelink_app_id' },
      { key: 'app_secret', label: 'App Secret', placeholder: 'ewelink_secret', secret: true },
      { key: 'device_id', label: 'Device ID', placeholder: '1000abcdef' },
    ],
  },
  {
    id: 'webhook',
    name: 'Webhook',
    description: 'HTTP POST при событиях фермы и белого списка',
    fields: [
      { key: 'url', label: 'URL', placeholder: 'https://example.com/hook' },
      { key: 'secret', label: 'Bearer / Secret', placeholder: 'optional-secret', secret: true },
    ],
  },
]

const state = reactive<Record<string, { enabled: boolean; config: Record<string, string> }>>({})
const saving = reactive<Record<string, boolean>>({})
const testing = reactive<Record<string, boolean>>({})
const notice = ref<{ type: 'ok' | 'err'; text: string } | null>(null)
const loading = ref(true)

for (const def of pluginDefs) {
  const cfg: Record<string, string> = {}
  for (const f of def.fields) cfg[f.key] = ''
  state[def.id] = { enabled: false, config: cfg }
}

function showNotice(type: 'ok' | 'err', text: string) {
  notice.value = { type, text }
  setTimeout(() => {
    if (notice.value?.text === text) notice.value = null
  }, 3500)
}

async function loadPlugins() {
  loading.value = true
  try {
    const list: PluginDTO[] = await pluginsAPI.list()
    for (const item of list) {
      if (!state[item.plugin_id]) continue
      state[item.plugin_id].enabled = item.enabled
      for (const [k, v] of Object.entries(item.config || {})) {
        state[item.plugin_id].config[k] = v
      }
    }
  } catch (e: any) {
    showNotice('err', e.message || 'Не удалось загрузить плагины')
  } finally {
    loading.value = false
  }
}

async function savePlugin(id: string) {
  saving[id] = true
  try {
    const cur = state[id]
    await pluginsAPI.save(id, cur.enabled, { ...cur.config })
    showNotice('ok', `Настройки «${id}» сохранены`)
    await loadPlugins()
  } catch (e: any) {
    showNotice('err', e.message || `Ошибка сохранения ${id}`)
  } finally {
    saving[id] = false
  }
}

async function testPlugin(id: string) {
  testing[id] = true
  try {
    const res = await pluginsAPI.test(id)
    showNotice('ok', res.message || `Тест «${id}» выполнен`)
  } catch (e: any) {
    showNotice('err', e.message || `Ошибка теста ${id}`)
  } finally {
    testing[id] = false
  }
}

onMounted(loadPlugins)
</script>

<template>
  <div class="min-h-screen bg-[#121316] text-white font-sans antialiased p-4 sm:p-6">
    <div class="mx-auto max-w-4xl space-y-5">
      <div class="flex items-center justify-between">
        <div>
          <h1 class="text-xl font-semibold tracking-tight">Плагины и интеграции</h1>
          <p class="text-xs text-gray-400">
            Токены и ключи шифруются на сервере (AES-256-GCM)
          </p>
        </div>
        <button
          @click="loadPlugins"
          class="rounded-lg border border-[#2d3039] bg-[#1a1b1f] px-3 py-1.5 text-xs text-gray-300 hover:border-emerald-500/50 hover:text-white transition"
        >
          Обновить
        </button>
      </div>

      <div
        v-if="notice"
        :class="
          notice.type === 'ok'
            ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
            : 'bg-red-500/10 border-red-500/30 text-red-300'
        "
        class="rounded-lg border px-3 py-2 text-xs"
      >
        {{ notice.text }}
      </div>

      <div v-if="loading" class="text-sm text-gray-400 py-8 text-center">Загрузка...</div>

      <div v-else class="grid grid-cols-1 md:grid-cols-2 gap-4">
        <div
          v-for="def in pluginDefs"
          :key="def.id"
          class="rounded-2xl bg-[#1a1b1f] border border-[#26282e] p-5 space-y-4"
        >
          <div class="flex items-start justify-between gap-3">
            <div>
              <h2 class="text-sm font-semibold">{{ def.name }}</h2>
              <p class="text-xs text-gray-400 mt-0.5">{{ def.description }}</p>
            </div>
            <label class="relative inline-flex cursor-pointer items-center shrink-0">
              <input v-model="state[def.id].enabled" type="checkbox" class="sr-only peer" />
              <div
                class="h-6 w-11 rounded-full bg-[#2a2d36] peer-checked:bg-emerald-500 transition after:content-[''] after:absolute after:top-[2px] after:left-[2px] after:h-5 after:w-5 after:rounded-full after:bg-white after:transition peer-checked:after:translate-x-5"
              ></div>
            </label>
          </div>

          <div class="space-y-3">
            <div v-for="field in def.fields" :key="field.key" class="space-y-1">
              <div class="flex items-center justify-between">
                <label class="text-xs text-gray-400">{{ field.label }}</label>
                <span
                  v-if="field.secret && state[def.id].config[field.key] === SECRET_MASK"
                  class="text-[10px] text-emerald-400"
                >
                  сохранён
                </span>
              </div>
              <input
                v-model="state[def.id].config[field.key]"
                :type="field.secret ? 'password' : 'text'"
                :placeholder="field.placeholder"
                autocomplete="off"
                class="w-full rounded-lg bg-[#22242b] border border-[#2d3039] px-3 py-2 text-xs text-white outline-none focus:border-emerald-500/60"
              />
            </div>
          </div>

          <div class="flex items-center gap-2 pt-1">
            <button
              @click="savePlugin(def.id)"
              :disabled="saving[def.id]"
              class="flex-1 rounded-lg bg-emerald-500 hover:bg-emerald-600 disabled:opacity-50 py-2 text-xs font-semibold text-[#121316] transition"
            >
              {{ saving[def.id] ? 'Сохранение...' : 'Сохранить' }}
            </button>
            <button
              @click="testPlugin(def.id)"
              :disabled="testing[def.id] || !state[def.id].enabled"
              class="rounded-lg border border-[#2d3039] bg-[#22242b] hover:border-emerald-500/50 disabled:opacity-40 px-4 py-2 text-xs text-gray-200 transition"
            >
              {{ testing[def.id] ? '...' : 'Тест' }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>