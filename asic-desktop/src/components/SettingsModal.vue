<script setup lang="ts">
import { onMounted, ref } from 'vue';
import {
  tauriApi,
  type PluginManifest,
  type SiteConfig,
  type ThresholdProfile,
  type VendorCredentials,
} from '../api/tauri';
import { useTheme } from '../composables/useTheme';
import PluginRulesBuilder from './PluginRulesBuilder.vue';
import {
  Activity,
  Bell,
  ChevronDown,
  ChevronRight,
  Download,
  KeyRound,
  Moon,
  Plus,
  Puzzle,
  Server,
  Sun,
  Trash2,
  Upload,
  X,
} from 'lucide-vue-next';

export interface SettingsPayload {
  sites: SiteConfig[];
  thresholds: { min_hashrate_th: number; hot_temp_c: number; alarm_temp_c: number };
  profiles: ThresholdProfile[];
  polling: {
    poll_interval_sec: number;
    scan_interval_mins: number;
    scan_concurrency: number;
    update_check_mins: number;
    duty_mode: boolean;
  };
  push: { enabled: boolean; offline_delay_mins: number; cooldown_mins: number };
  creds: VendorCredentials;
  plugin_states: Record<string, boolean>;
  plugin_configs: Record<string, Record<string, unknown>>;
}

const props = defineProps<{
  initial: SettingsPayload;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'save', payload: SettingsPayload): void;
  (e: 'export'): void;
  (e: 'import', rawJson: string): void;
}>();

const { theme, setTheme } = useTheme();

type SectionId = 'sites' | 'profiles' | 'polling' | 'notifications' | 'creds' | 'plugins';
const activeSection = ref<SectionId>('sites');

// Локальные копии, чтобы «Отмена» ничего не ломала
const sites = ref<SiteConfig[]>(props.initial.sites.map((s) => ({ ...s })));
const thresholds = ref({ ...props.initial.thresholds });
const profiles = ref<ThresholdProfile[]>(props.initial.profiles.map((p) => ({ ...p })));
const polling = ref({ ...props.initial.polling });
const push = ref({ ...props.initial.push });
const creds = ref<VendorCredentials>({
  bitmain: { ...props.initial.creds.bitmain },
  whatsminer: { ...props.initial.creds.whatsminer },
  vnish: { ...props.initial.creds.vnish },
});
const pluginStates = ref<Record<string, boolean>>({ ...(props.initial.plugin_states ?? {}) });
const pluginConfigs = ref<Record<string, Record<string, unknown>>>(
  JSON.parse(JSON.stringify(props.initial.plugin_configs ?? {}))
);

const manifests = ref<PluginManifest[]>([]);
const expandedPluginId = ref<string | null>(null);
const expandedSiteId = ref<string | null>(sites.value[0]?.id ?? null);
const expandedProfileId = ref<string | null>(null);
const fileInput = ref<HTMLInputElement | null>(null);

const navItems: { id: SectionId; label: string; icon: any }[] = [
  { id: 'sites', label: 'Площадки', icon: Server },
  { id: 'profiles', label: 'Профили порогов', icon: Activity },
  { id: 'polling', label: 'Опрос и дефолт', icon: Activity },
  { id: 'notifications', label: 'Уведомления', icon: Bell },
  { id: 'creds', label: 'Учётные данные', icon: KeyRound },
  { id: 'plugins', label: 'Плагины', icon: Puzzle },
];

onMounted(async () => {
  try {
    manifests.value = await tauriApi.listPlugins();
    for (const mf of manifests.value) {
      if (pluginStates.value[mf.id] === undefined) {
        pluginStates.value[mf.id] = mf.enabled;
      }
      if (!pluginConfigs.value[mf.id]) {
        pluginConfigs.value[mf.id] = { ...(mf.config ?? {}) };
      }
    }
  } catch {
    manifests.value = [];
  }
});

function addSite() {
  const id = `site_${Date.now()}`;
  sites.value.push({
    id,
    name: '',
    cidr: '',
    user: '',
    pass: '',
    enabled: true,
    vpn_mode: 'server',
    vpn_profile_id: '',
    server_url: 'https://',
    site_tag: '',
    api_key: '',
  });
  expandedSiteId.value = id;
}

function removeSite(idx: number) {
  const removed = sites.value.splice(idx, 1)[0];
  if (expandedSiteId.value === removed?.id) expandedSiteId.value = null;
}

function addProfile() {
  const id = `prof_${Date.now()}`;
  profiles.value.push({
    id,
    name: 'Новый профиль',
    cooling: 'hydro',
    model_match: 'hydro,hyd',
    min_hashrate_th: 200,
    hot_temp_c: 62,
    alarm_temp_c: 70,
    alarm_on_missing_board: true,
  });
  expandedProfileId.value = id;
}

function removeProfile(idx: number) {
  const removed = profiles.value.splice(idx, 1)[0];
  if (expandedProfileId.value === removed?.id) expandedProfileId.value = null;
}

function onSave() {
  emit('save', {
    sites: sites.value,
    thresholds: thresholds.value,
    profiles: profiles.value,
    polling: polling.value,
    push: push.value,
    creds: creds.value,
    plugin_states: pluginStates.value,
    plugin_configs: pluginConfigs.value,
  });
}

async function onFileChange(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = '';
  if (!file) return;
  emit('import', await file.text());
}
</script>

<template>
  <div
    class="fixed inset-0 z-50 bg-black/75 backdrop-blur-[2px] flex items-center justify-center p-6"
    @click.self="emit('close')"
  >
    <div
      class="w-full max-w-3xl h-[560px] bg-zinc-950 border border-zinc-800/90 rounded-2xl shadow-2xl flex overflow-hidden"
    >
      <!-- Left Vertical Nav -->
      <aside class="w-48 shrink-0 bg-zinc-900/50 border-r border-zinc-800/80 flex flex-col p-3">
        <div class="px-2.5 pt-1 pb-3 text-[11px] font-semibold uppercase tracking-wider text-zinc-500">
          Настройки
        </div>

        <nav class="space-y-0.5 flex-1">
          <button
            v-for="item in navItems"
            :key="item.id"
            @click="activeSection = item.id"
            class="w-full flex items-center gap-2.5 px-2.5 py-2 rounded-lg text-xs transition-colors"
            :class="
              activeSection === item.id
                ? 'bg-zinc-800 text-zinc-100 font-medium'
                : 'text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/40'
            "
          >
            <component :is="item.icon" class="w-3.5 h-3.5 shrink-0 opacity-80" />
            <span class="truncate">{{ item.label }}</span>
            <span
              v-if="item.id === 'sites'"
              class="ml-auto text-[10px] text-zinc-500 tabular-nums"
            >
              {{ sites.length }}
            </span>
          </button>
        </nav>

        <!-- Theme switch -->
        <div class="pt-2 pb-2 border-t border-zinc-800/80">
          <div class="px-2.5 pb-1.5 text-[10px] font-medium uppercase tracking-wider text-zinc-500">
            Тема
          </div>
          <div class="grid grid-cols-2 gap-1 p-0.5 rounded-lg bg-zinc-900 border border-zinc-800">
            <button
              type="button"
              @click="setTheme('dark')"
              class="h-7 rounded-md text-[11px] inline-flex items-center justify-center gap-1 transition-colors"
              :class="
                theme === 'dark'
                  ? 'bg-zinc-800 text-zinc-100 font-medium'
                  : 'text-zinc-500 hover:text-zinc-300'
              "
            >
              <Moon class="w-3 h-3" /> Тёмная
            </button>
            <button
              type="button"
              @click="setTheme('light')"
              class="h-7 rounded-md text-[11px] inline-flex items-center justify-center gap-1 transition-colors"
              :class="
                theme === 'light'
                  ? 'bg-zinc-800 text-zinc-100 font-medium'
                  : 'text-zinc-500 hover:text-zinc-300'
              "
            >
              <Sun class="w-3 h-3" /> Светлая
            </button>
          </div>
        </div>

        <!-- Backup actions -->
        <div class="pt-2 border-t border-zinc-800/80 space-y-1">
          <input
            ref="fileInput"
            type="file"
            accept="application/json,.json"
            class="hidden"
            @change="onFileChange"
          />
          <button
            @click="emit('export')"
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-[11px] text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/40"
          >
            <Download class="w-3.5 h-3.5" /> Экспорт JSON
          </button>
          <button
            @click="fileInput?.click()"
            class="w-full flex items-center gap-2 px-2.5 py-1.5 rounded-lg text-[11px] text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/40"
          >
            <Upload class="w-3.5 h-3.5" /> Импорт JSON
          </button>
        </div>
      </aside>

      <!-- Right Content Area -->
      <div class="flex-1 flex flex-col min-w-0">
        <!-- Header -->
        <div class="h-14 px-6 border-b border-zinc-800/80 flex items-center justify-between shrink-0">
          <h2 class="text-sm font-semibold text-zinc-100">
            {{ navItems.find((i) => i.id === activeSection)?.label }}
          </h2>
          <button
            @click="emit('close')"
            class="p-1.5 rounded-lg text-zinc-500 hover:text-zinc-200 hover:bg-zinc-800/60"
          >
            <X class="w-4 h-4" />
          </button>
        </div>

        <!-- Scrollable Body -->
        <div class="flex-1 overflow-y-auto px-6 py-4">
          <!-- 1. Площадки (Accordion List) -->
          <div v-if="activeSection === 'sites'" class="space-y-3">
            <div class="divide-y divide-zinc-800/70 border-y border-zinc-800/70">
              <div v-for="(s, idx) in sites" :key="s.id" class="py-2.5">
                <div
                  class="flex items-center gap-2.5 cursor-pointer select-none"
                  @click="expandedSiteId = expandedSiteId === s.id ? null : s.id"
                >
                  <component
                    :is="expandedSiteId === s.id ? ChevronDown : ChevronRight"
                    class="w-3.5 h-3.5 text-zinc-500 shrink-0"
                  />
                  <span class="text-xs font-medium text-zinc-100 truncate">
                    {{ s.name || 'Новая площадка' }}
                  </span>
                  <span
                    class="px-1.5 py-0.5 rounded text-[9px] font-medium uppercase tracking-wide"
                    :class="
                      s.vpn_mode === 'local'
                        ? 'bg-emerald-500/10 text-emerald-300'
                        : 'bg-sky-500/10 text-sky-300'
                    "
                  >
                    {{ s.vpn_mode === 'local' ? 'LAN' : 'Relay' }}
                  </span>
                  <span class="text-[11px] text-zinc-500 truncate flex-1">
                    {{ s.vpn_mode === 'local' ? s.cidr : s.site_tag || s.server_url }}
                  </span>
                  <input
                    v-model="s.enabled"
                    type="checkbox"
                    class="accent-emerald-500"
                    @click.stop
                    title="Включена"
                  />
                  <button
                    @click.stop="removeSite(idx)"
                    class="p-1 text-zinc-600 hover:text-red-400"
                    title="Удалить"
                  >
                    <Trash2 class="w-3.5 h-3.5" />
                  </button>
                </div>

                <div v-if="expandedSiteId === s.id" class="mt-3 pl-6 space-y-2.5 text-xs">
                  <div class="grid grid-cols-2 gap-2.5">
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Название</span>
                      <input
                        v-model="s.name"
                        placeholder="R_34"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Режим</span>
                      <select
                        v-model="s.vpn_mode"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      >
                        <option value="server">Relay (Агент + Сервер)</option>
                        <option value="local">LAN (Локальный скан)</option>
                      </select>
                    </label>
                  </div>

                  <template v-if="s.vpn_mode !== 'local'">
                    <div class="grid grid-cols-2 gap-2.5">
                      <label class="space-y-1 col-span-2">
                        <span class="text-[10px] text-zinc-500">URL сервера (Relay)</span>
                        <input
                          v-model="s.server_url"
                          placeholder="https://relay.example.com"
                          class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                        />
                      </label>
                      <label class="space-y-1">
                        <span class="text-[10px] text-zinc-500">site_tag</span>
                        <input
                          v-model="s.site_tag"
                          placeholder="R_34"
                          class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                        />
                      </label>
                      <label class="space-y-1">
                        <span class="text-[10px] text-zinc-500">API Key</span>
                        <input
                          v-model="s.api_key"
                          type="password"
                          placeholder="X-API-Key"
                          class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                        />
                      </label>
                    </div>
                  </template>

                  <template v-else>
                    <label class="block space-y-1">
                      <span class="text-[10px] text-zinc-500">Подсети (CIDR через запятую)</span>
                      <input
                        v-model="s.cidr"
                        placeholder="192.168.1.0/24"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                    <div class="grid grid-cols-2 gap-2.5">
                      <label class="space-y-1">
                        <span class="text-[10px] text-zinc-500">Логин (опционально)</span>
                        <input
                          v-model="s.user"
                          placeholder="root"
                          class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                        />
                      </label>
                      <label class="space-y-1">
                        <span class="text-[10px] text-zinc-500">Пароль (опционально)</span>
                        <input
                          v-model="s.pass"
                          type="password"
                          placeholder="••••"
                          class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                        />
                      </label>
                    </div>
                  </template>
                </div>
              </div>
            </div>

            <button
              @click="addSite"
              class="w-full h-9 rounded-lg border border-dashed border-zinc-800 hover:border-zinc-600 text-xs text-zinc-400 hover:text-zinc-200 inline-flex items-center justify-center gap-1.5 transition-colors"
            >
              <Plus class="w-3.5 h-3.5" /> Добавить площадку
            </button>
          </div>

          <!-- 2. Профили порогов (Accordion List) -->
          <div v-else-if="activeSection === 'profiles'" class="space-y-3">
            <p class="text-[11px] text-zinc-500">
              Раздельные уставки для воздушных и гидро-майнеров. Сопоставление идёт по подстрокам модели.
            </p>
            <div class="divide-y divide-zinc-800/70 border-y border-zinc-800/70">
              <div v-for="(p, idx) in profiles" :key="p.id" class="py-2.5">
                <div
                  class="flex items-center gap-2.5 cursor-pointer select-none"
                  @click="expandedProfileId = expandedProfileId === p.id ? null : p.id"
                >
                  <component
                    :is="expandedProfileId === p.id ? ChevronDown : ChevronRight"
                    class="w-3.5 h-3.5 text-zinc-500 shrink-0"
                  />
                  <span class="text-xs font-medium text-zinc-100">{{ p.name }}</span>
                  <span
                    class="px-1.5 py-0.5 rounded text-[9px] font-medium uppercase"
                    :class="
                      p.cooling === 'hydro'
                        ? 'bg-cyan-500/10 text-cyan-300'
                        : p.cooling === 'immersion'
                          ? 'bg-violet-500/10 text-violet-300'
                          : 'bg-zinc-800 text-zinc-400'
                    "
                  >
                    {{ p.cooling }}
                  </span>
                  <span class="text-[11px] text-zinc-500 tabular-nums ml-auto">
                    ≥{{ p.min_hashrate_th }} TH · {{ p.hot_temp_c }}/{{ p.alarm_temp_c }} °C
                  </span>
                  <button
                    @click.stop="removeProfile(idx)"
                    class="p-1 text-zinc-600 hover:text-red-400"
                    title="Удалить"
                  >
                    <Trash2 class="w-3.5 h-3.5" />
                  </button>
                </div>

                <div v-if="expandedProfileId === p.id" class="mt-3 pl-6 space-y-2.5 text-xs">
                  <div class="grid grid-cols-3 gap-2.5">
                    <label class="space-y-1 col-span-2">
                      <span class="text-[10px] text-zinc-500">Название профиля</span>
                      <input
                        v-model="p.name"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Охлаждение</span>
                      <select
                        v-model="p.cooling"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      >
                        <option value="air">Air</option>
                        <option value="hydro">Hydro</option>
                        <option value="immersion">Immersion</option>
                      </select>
                    </label>
                  </div>

                  <label class="block space-y-1">
                    <span class="text-[10px] text-zinc-500">Подстроки модели (через запятую)</span>
                    <input
                      v-model="p.model_match"
                      placeholder="hydro,hyd,m53,m63"
                      class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                    />
                  </label>

                  <div class="grid grid-cols-3 gap-2.5">
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Мин. TH/s</span>
                      <input
                        v-model.number="p.min_hashrate_th"
                        type="number"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Нагрев °C</span>
                      <input
                        v-model.number="p.hot_temp_c"
                        type="number"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                    <label class="space-y-1">
                      <span class="text-[10px] text-zinc-500">Аларм °C</span>
                      <input
                        v-model.number="p.alarm_temp_c"
                        type="number"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                      />
                    </label>
                  </div>

                  <label class="inline-flex items-center gap-2 text-zinc-300 cursor-pointer pt-1">
                    <input
                      v-model="p.alarm_on_missing_board"
                      type="checkbox"
                      class="accent-emerald-500"
                    />
                    Аларм при неполном количестве плат
                  </label>
                </div>
              </div>
            </div>

            <button
              @click="addProfile"
              class="w-full h-9 rounded-lg border border-dashed border-zinc-800 hover:border-zinc-600 text-xs text-zinc-400 hover:text-zinc-200 inline-flex items-center justify-center gap-1.5 transition-colors"
            >
              <Plus class="w-3.5 h-3.5" /> Добавить профиль
            </button>
          </div>

          <!-- 3. Опрос и дефолтные пороги -->
          <div v-else-if="activeSection === 'polling'" class="space-y-6 text-xs">
            <div class="space-y-3">
              <div class="text-[11px] font-medium text-zinc-400">Интервалы</div>
              <div class="grid grid-cols-2 gap-3">
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Опрос майнеров (сек)</span>
                  <input
                    v-model.number="polling.poll_interval_sec"
                    type="number"
                    min="5"
                    step="5"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Перескан CIDR в LAN (мин)</span>
                  <input
                    v-model.number="polling.scan_interval_mins"
                    type="number"
                    min="1"
                    step="1"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Потоки скана (1–64)</span>
                  <input
                    v-model.number="polling.scan_concurrency"
                    type="number"
                    min="1"
                    max="64"
                    step="1"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Проверка обновлений (мин)</span>
                  <input
                    v-model.number="polling.update_check_mins"
                    type="number"
                    min="5"
                    step="5"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
              </div>
            </div>

            <div class="border-t border-zinc-800/70 pt-5 space-y-3">
              <div class="text-[11px] font-medium text-zinc-400">Пороги по умолчанию (fallback)</div>
              <div class="grid grid-cols-3 gap-3">
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Мин. хешрейт (TH/s)</span>
                  <input
                    v-model.number="thresholds.min_hashrate_th"
                    type="number"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Нагрев (°C)</span>
                  <input
                    v-model.number="thresholds.hot_temp_c"
                    type="number"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
                <label class="space-y-1">
                  <span class="text-[10px] text-zinc-500">Аларм (°C)</span>
                  <input
                    v-model.number="thresholds.alarm_temp_c"
                    type="number"
                    class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                  />
                </label>
              </div>
            </div>
          </div>

          <!-- 4. Уведомления -->
          <div v-else-if="activeSection === 'notifications'" class="space-y-5 text-xs">
            <label class="flex items-center justify-between py-2 border-b border-zinc-800/70 cursor-pointer">
              <div>
                <div class="text-zinc-200 font-medium">Системные уведомления Windows</div>
                <div class="text-[11px] text-zinc-500">Показывать push при уходе майнера в оффлайн</div>
              </div>
              <input v-model="push.enabled" type="checkbox" class="w-4 h-4 accent-emerald-500" />
            </label>

            <div class="grid grid-cols-2 gap-3" :class="{ 'opacity-40 pointer-events-none': !push.enabled }">
              <label class="space-y-1">
                <span class="text-[10px] text-zinc-500">Задержка до уведомления (мин)</span>
                <input
                  v-model.number="push.offline_delay_mins"
                  type="number"
                  min="0"
                  class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                />
              </label>
              <label class="space-y-1">
                <span class="text-[10px] text-zinc-500">Пауза между повторами (мин)</span>
                <input
                  v-model.number="push.cooldown_mins"
                  type="number"
                  min="1"
                  class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                />
              </label>
            </div>
          </div>

          <!-- 5. Учётные данные -->
          <div v-else-if="activeSection === 'creds'" class="divide-y divide-zinc-800/70 text-xs">
            <div class="py-3 grid grid-cols-12 gap-3 items-center">
              <span class="col-span-4 text-zinc-300 font-medium">Bitmain / Antminer</span>
              <input
                v-model="creds.bitmain.user"
                placeholder="Логин"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
              <input
                v-model="creds.bitmain.pass"
                type="password"
                placeholder="Пароль"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
            </div>
            <div class="py-3 grid grid-cols-12 gap-3 items-center">
              <span class="col-span-4 text-zinc-300 font-medium">Whatsminer</span>
              <input
                v-model="creds.whatsminer.user"
                placeholder="Логин"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
              <input
                v-model="creds.whatsminer.pass"
                type="password"
                placeholder="Пароль"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
            </div>
            <div class="py-3 grid grid-cols-12 gap-3 items-center">
              <span class="col-span-4 text-zinc-300 font-medium">Vnish</span>
              <input
                v-model="creds.vnish.user"
                placeholder="Логин"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
              <input
                v-model="creds.vnish.pass"
                type="password"
                placeholder="Пароль"
                class="col-span-4 h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
              />
            </div>
          </div>

          <!-- 6. Плагины -->
          <div v-else-if="activeSection === 'plugins'" class="space-y-3 text-xs">
            <p class="text-[11px] text-zinc-500">
              Авто-перезапуск, защита пула и воркера, расписание мощности и питание площадок.
            </p>
            <div class="divide-y divide-zinc-800/70 border-y border-zinc-800/70">
              <div v-for="mf in manifests" :key="mf.id" class="py-2.5">
                <div
                  class="flex items-center gap-2.5 cursor-pointer select-none"
                  @click="expandedPluginId = expandedPluginId === mf.id ? null : mf.id"
                >
                  <component
                    :is="expandedPluginId === mf.id ? ChevronDown : ChevronRight"
                    class="w-3.5 h-3.5 text-zinc-500 shrink-0"
                  />
                  <div class="min-w-0 flex-1">
                    <div class="text-xs font-medium text-zinc-100 flex items-center gap-2">
                      <span>{{ mf.name }}</span>
                      <span class="text-[10px] text-zinc-500 font-normal">v{{ mf.version }}</span>
                    </div>
                    <div class="text-[11px] text-zinc-500 truncate">{{ mf.description }}</div>
                  </div>
                  <input
                    v-model="pluginStates[mf.id]"
                    type="checkbox"
                    class="w-4 h-4 accent-emerald-500 shrink-0"
                    @click.stop
                  />
                </div>

                <!-- Dynamic fields from FieldSchema -->
                <div
                  v-if="expandedPluginId === mf.id && pluginConfigs[mf.id]"
                  class="mt-3 pl-6 space-y-2.5"
                >
                  <div v-for="f in mf.fields" :key="f.key">
                    <label v-if="f.type === 'bool'" class="flex items-center gap-2 text-zinc-300 cursor-pointer py-0.5">
                      <input
                        v-model="pluginConfigs[mf.id][f.key]"
                        type="checkbox"
                        class="accent-emerald-500"
                      />
                      <span>{{ f.label }}</span>
                    </label>

                    <div
                      v-else-if="
                        f.key === 'rules' &&
                        (mf.id === 'pool-guard' ||
                          mf.id === 'power-relay' ||
                          mf.id === 'auto-reboot' ||
                          mf.id === 'power-scheduler')
                      "
                      class="space-y-1.5"
                    >
                      <span class="text-[10px] text-zinc-500 block">{{ f.label }}</span>
                      <PluginRulesBuilder
                        :model-value="String(pluginConfigs[mf.id][f.key] ?? '')"
                        @update:model-value="pluginConfigs[mf.id][f.key] = $event"
                        :mode="mf.id"
                        :sites="sites"
                      />
                    </div>

                    <label v-else class="block space-y-1">
                      <span class="text-[10px] text-zinc-500">{{ f.label }}</span>
                      <select
                        v-if="f.type === 'select'"
                        v-model="pluginConfigs[mf.id][f.key]"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      >
                        <option v-for="opt in f.options" :key="opt.value" :value="opt.value">
                          {{ opt.label }}
                        </option>
                      </select>
                      <textarea
                        v-else-if="f.type === 'textarea'"
                        v-model="pluginConfigs[mf.id][f.key] as string"
                        rows="3"
                        :placeholder="f.placeholder"
                        class="w-full p-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 font-mono text-[11px] focus:outline-none focus:border-zinc-600"
                      />
                      <input
                        v-else-if="f.type === 'number'"
                        v-model.number="pluginConfigs[mf.id][f.key]"
                        type="number"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 tabular-nums focus:outline-none focus:border-zinc-600"
                      />
                      <input
                        v-else
                        v-model="pluginConfigs[mf.id][f.key]"
                        :type="f.type === 'password' ? 'password' : 'text'"
                        :placeholder="f.placeholder"
                        class="w-full h-8 px-2.5 rounded-lg bg-zinc-900 border border-zinc-800 text-zinc-200 focus:outline-none focus:border-zinc-600"
                      />
                      <span v-if="f.help" class="block text-[10px] text-zinc-600">{{ f.help }}</span>
                    </label>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>

        <!-- Footer -->
        <div class="h-14 px-6 border-t border-zinc-800/80 flex items-center justify-end gap-2 shrink-0">
          <button
            @click="emit('close')"
            class="px-3.5 py-1.5 rounded-lg text-xs text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800/50 transition-colors"
          >
            Отмена
          </button>
          <button
            @click="onSave"
            class="px-4 py-1.5 rounded-lg text-xs font-medium bg-emerald-600 hover:bg-emerald-500 text-white transition-colors"
          >
            Сохранить
          </button>
        </div>
      </div>
    </div>
  </div>
</template>