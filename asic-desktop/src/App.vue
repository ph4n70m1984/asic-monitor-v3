<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, shallowRef } from 'vue';
import type { UnlistenFn } from '@tauri-apps/api/event';
import { check, type Update } from '@tauri-apps/plugin-updater';
import {
  tauriApi,
  type CommandStatusEvent,
  type DashboardState,
  type MinerView,
  type PoolEntry,
  type ScanProgressEvent,
} from './api/tauri';
import Sidebar from './components/Sidebar.vue';
import FleetTable from './components/FleetTable.vue';
import SiteView from './components/SiteView.vue';
import MinerDrawer from './components/MinerDrawer.vue';
import LogsBar from './components/LogsBar.vue';
import UpdateBanner from './components/UpdateBanner.vue';
import SettingsModal, { type SettingsPayload } from './components/SettingsModal.vue';

const emptyDashboard: DashboardState = {
  total_count: 0,
  active_count: 0,
  alarm_count: 0,
  offline_count: 0,
  hot_count: 0,
  paused_count: 0,
  total_hash_th: 0,
  total_power_kw: 0,
  efficiency_j_th: 0,
  updated_at: '',
  updated_unix: 0,
  thresholds: { min_hashrate_th: 75, hot_temp_c: 75, alarm_temp_c: 82 },
  threshold_profiles: [],
  history: [],
  logs: [],
  sites: [],
};

const dashboard = ref<DashboardState>(emptyDashboard);
const selectedSiteId = ref<string | null>(null);
const selectedMinerIp = ref<string | null>(null);
const polling = ref(false);
const busy = ref(false);
const toast = ref<{ text: string; type: 'ok' | 'err' | 'info' } | null>(null);
const scanProgressBySite = ref<Record<string, ScanProgressEvent>>({});

// Updater state
const availableUpdate = shallowRef<Update | null>(null);
let updateTimer: ReturnType<typeof setInterval> | null = null;

// Settings modal state
const showSettings = ref(false);
const settingsInitial = ref<SettingsPayload | null>(null);

const selectedSite = computed(() => {
  if (!selectedSiteId.value) return null;
  return dashboard.value.sites.find((s) => s.id === selectedSiteId.value) ?? null;
});

const selectedMiner = computed<MinerView | null>(() => {
  if (!selectedSite.value || !selectedMinerIp.value) return null;
  return selectedSite.value.miners.find((m) => m.ip === selectedMinerIp.value) ?? null;
});

async function checkForAppUpdates() {
  try {
    const update = await check();
    if (update) {
      availableUpdate.value = update;
    }
  } catch {
    // в dev-режиме или при отсутствии сети тихо пропускаем
  }
}

function scheduleUpdateCheck(mins: number) {
  const intervalMins = Math.max(5, Number(mins) || 60);
  if (updateTimer) clearInterval(updateTimer);
  updateTimer = setInterval(checkForAppUpdates, intervalMins * 60_000);
}

let toastTimer: ReturnType<typeof setTimeout> | null = null;
function showToast(text: string, type: 'ok' | 'err' | 'info' = 'info') {
  toast.value = { text, type };
  if (toastTimer) clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    toast.value = null;
  }, 3500);
}

function handleSelectSite(siteId: string | null) {
  selectedSiteId.value = siteId;
  selectedMinerIp.value = null;
}

function handleSelectMiner(miner: MinerView) {
  selectedMinerIp.value = miner.ip;
}

async function handlePollNow() {
  polling.value = true;
  try {
    await tauriApi.triggerPollNow();
  } catch (e) {
    showToast(`Ошибка опроса: ${e}`, 'err');
  } finally {
    setTimeout(() => {
      polling.value = false;
    }, 600);
  }
}

async function handleRescanSite() {
  if (!selectedSite.value) return;
  try {
    await tauriApi.rescanSite(selectedSite.value.id);
    showToast(`Запущен перескан ${selectedSite.value.name}`, 'info');
  } catch (e) {
    showToast(`Ошибка перескана: ${e}`, 'err');
  }
}

async function handleClearLogs() {
  try {
    await tauriApi.clearLogs();
  } catch (e) {
    showToast(`Не удалось очистить логи: ${e}`, 'err');
  }
}

async function handleControl(action: 'pause' | 'resume' | 'restart') {
  if (!selectedSite.value || !selectedMiner.value) return;
  busy.value = true;
  try {
    const cmdId = await tauriApi.controlMiner(
      selectedSite.value.id,
      selectedMiner.value.ip,
      action
    );
    showToast(`Команда ${action} отправлена (${cmdId.slice(0, 8)})`, 'ok');
  } catch (e) {
    showToast(`Ошибка команды: ${e}`, 'err');
  } finally {
    busy.value = false;
  }
}

async function handleSetPools(pools: PoolEntry[]) {
  if (!selectedSite.value || !selectedMiner.value) return;
  busy.value = true;
  try {
    const cmdId = await tauriApi.setMinerPools(
      selectedSite.value.id,
      selectedMiner.value.ip,
      pools,
      true
    );
    showToast(`Смена пула отправлена (${cmdId.slice(0, 8)})`, 'ok');
  } catch (e) {
    showToast(`Ошибка смены пула: ${e}`, 'err');
  } finally {
    busy.value = false;
  }
}

async function handleSetProfile(profileId: string) {
  if (!selectedMiner.value) return;
  const target = selectedMiner.value.mac?.trim() || selectedMiner.value.ip;
  busy.value = true;
  try {
    await tauriApi.setMinerProfileOverride(target, profileId);
    showToast(
      profileId ? 'Профиль порогов закреплён за майнером' : 'Включён автоподбор профиля',
      'ok'
    );
  } catch (e) {
    showToast(`Ошибка сохранения профиля: ${e}`, 'err');
  } finally {
    busy.value = false;
  }
}

async function handleBulkAction(payload: {
  ips: string[];
  action: 'pause' | 'resume' | 'restart';
}) {
  if (!selectedSite.value) return;
  const siteId = selectedSite.value.id;
  busy.value = true;
  let okCount = 0;
  let errCount = 0;
  for (const ip of payload.ips) {
    try {
      await tauriApi.controlMiner(siteId, ip, payload.action);
      okCount++;
    } catch {
      errCount++;
    }
  }
  busy.value = false;
  showToast(
    `Массовая команда ${payload.action}: успешно ${okCount}, ошибок ${errCount}`,
    errCount > 0 ? 'err' : 'ok'
  );
}

async function handleBulkProfile(payload: { targets: string[]; profileId: string }) {
  if (!payload.targets.length) return;
  busy.value = true;
  try {
    const count = await tauriApi.setBulkMinerProfileOverride(
      payload.targets,
      payload.profileId
    );
    showToast(
      payload.profileId
        ? `Профиль назначен для ${count} майнеров`
        : `Включён автоподбор для ${count} майнеров`,
      'ok'
    );
  } catch (e) {
    showToast(`Ошибка массовой смены профиля: ${e}`, 'err');
  } finally {
    busy.value = false;
  }
}

async function openSettings() {
  try {
    const cfg = await tauriApi.getConfig();
    settingsInitial.value = {
      sites: cfg.sites.map((s) => ({
        ...s,
        vpn_mode: s.vpn_mode === 'local' ? 'local' : 'server',
      })),
      thresholds: { ...cfg.thresholds },
      profiles: (cfg.threshold_profiles ?? []).map((p) => ({ ...p })),
      polling: {
        ...cfg.polling,
        update_check_mins: cfg.polling?.update_check_mins ?? 60,
      },
      push: { ...cfg.push_settings },
      creds: cfg.vendor_credentials
        ? {
            bitmain: { ...cfg.vendor_credentials.bitmain },
            whatsminer: { ...cfg.vendor_credentials.whatsminer },
            vnish: { ...cfg.vendor_credentials.vnish },
          }
        : {
            bitmain: { user: 'root', pass: 'root' },
            whatsminer: { user: 'super', pass: 'super' },
            vnish: { user: 'admin', pass: 'admin' },
          },
      plugin_states: { ...(cfg.plugin_states ?? {}) },
      plugin_configs: JSON.parse(JSON.stringify(cfg.plugin_configs ?? {})),
    };
    showSettings.value = true;
  } catch (e) {
    showToast(`Не удалось загрузить конфиг: ${e}`, 'err');
  }
}

async function handleSaveSettings(payload: SettingsPayload) {
  try {
    const cleaned = payload.sites
      .filter((s) => {
        if (!s.name.trim()) return false;
        if (s.vpn_mode === 'local') return !!s.cidr?.trim();
        return !!s.site_tag?.trim();
      })
      .map((s) => ({
        ...s,
        name: s.name.trim(),
        cidr: (s.cidr ?? '').trim(),
        user: (s.user ?? '').trim(),
        pass: (s.pass ?? '').trim(),
        vpn_mode: s.vpn_mode === 'local' ? 'local' : 'server',
        server_url: (s.server_url ?? '').trim(),
        site_tag: (s.site_tag ?? '').trim(),
        api_key: (s.api_key ?? '').trim(),
      }));

    const updateCheckMins = Math.max(5, Number(payload.polling.update_check_mins) || 60);
    await tauriApi.savePollingSettings({
      poll_interval_sec: Math.max(5, Number(payload.polling.poll_interval_sec) || 30),
      scan_interval_mins: Math.max(1, Number(payload.polling.scan_interval_mins) || 5),
      scan_concurrency: Math.min(64, Math.max(1, Number(payload.polling.scan_concurrency) || 4)),
      update_check_mins: updateCheckMins,
      duty_mode: !!payload.polling.duty_mode,
    });
    scheduleUpdateCheck(updateCheckMins);

    await tauriApi.savePushSettings({
      enabled: !!payload.push.enabled,
      offline_delay_mins: Math.max(0, Number(payload.push.offline_delay_mins) || 0),
      cooldown_mins: Math.max(1, Number(payload.push.cooldown_mins) || 15),
    });
    await tauriApi.saveThresholds({
      min_hashrate_th: Number(payload.thresholds.min_hashrate_th) || 0,
      hot_temp_c: Number(payload.thresholds.hot_temp_c) || 75,
      alarm_temp_c: Number(payload.thresholds.alarm_temp_c) || 82,
    });
    await tauriApi.saveThresholdProfiles(
      payload.profiles.map((p) => ({
        ...p,
        name: p.name.trim() || 'Профиль',
        model_match: p.model_match.trim(),
        min_hashrate_th: Number(p.min_hashrate_th) || 0,
        hot_temp_c: Number(p.hot_temp_c) || 75,
        alarm_temp_c: Number(p.alarm_temp_c) || 82,
      }))
    );
    await tauriApi.saveVendorCredentials({
      bitmain: {
        user: payload.creds.bitmain.user.trim(),
        pass: payload.creds.bitmain.pass,
      },
      whatsminer: {
        user: payload.creds.whatsminer.user.trim(),
        pass: payload.creds.whatsminer.pass,
      },
      vnish: {
        user: payload.creds.vnish.user.trim(),
        pass: payload.creds.vnish.pass,
      },
    });
    await tauriApi.savePlugins(payload.plugin_states, payload.plugin_configs);
    await tauriApi.saveSites(cleaned);
    showSettings.value = false;
    showToast(`Настройки сохранены (площадок: ${cleaned.length})`, 'ok');
  } catch (e) {
    showToast(`Ошибка сохранения: ${e}`, 'err');
  }
}

async function handleExportConfig() {
  try {
    const raw = await tauriApi.exportConfigJson();
    const blob = new Blob([raw], { type: 'application/json' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = `asic-monitor-config-${new Date().toISOString().slice(0, 10)}.json`;
    a.click();
    URL.revokeObjectURL(url);
    showToast('Конфиг экспортирован', 'ok');
  } catch (e) {
    showToast(`Ошибка экспорта: ${e}`, 'err');
  }
}

async function handleImportRaw(raw: string) {
  try {
    await tauriApi.importConfigJson(raw);
    await openSettings();
    await tauriApi.triggerPollNow();
    showToast('Конфиг импортирован', 'ok');
  } catch (err) {
    showToast(`Ошибка импорта: ${err}`, 'err');
  }
}

let unlistenState: UnlistenFn | null = null;
let unlistenCmd: UnlistenFn | null = null;
let unlistenScan: UnlistenFn | null = null;

onMounted(async () => {
  try {
    dashboard.value = await tauriApi.getDashboardState();
  } catch (e) {
    showToast(`Не удалось получить состояние: ${e}`, 'err');
  }

  try {
    const cfg = await tauriApi.getConfig();
    scheduleUpdateCheck(cfg.polling?.update_check_mins ?? 60);
  } catch {
    scheduleUpdateCheck(60);
  }
  setTimeout(checkForAppUpdates, 5000);

  unlistenState = await tauriApi.onFarmState((state) => {
    dashboard.value = state;
  });

  unlistenCmd = await tauriApi.onCommandStatus((evt: CommandStatusEvent) => {
    if (evt.status === 'error') {
      showToast(`${evt.ip} (${evt.action}): ${evt.error || 'ошибка'}`, 'err');
    } else if (evt.status === 'ok') {
      showToast(`${evt.ip} (${evt.action}): выполнено`, 'ok');
    }
  });

  unlistenScan = await tauriApi.onScanProgress((evt: ScanProgressEvent) => {
    if (evt.phase === 'done' || evt.phase === 'error') {
      const next = { ...scanProgressBySite.value };
      delete next[evt.site_id];
      scanProgressBySite.value = next;
    } else {
      scanProgressBySite.value = {
        ...scanProgressBySite.value,
        [evt.site_id]: evt,
      };
    }
  });
});

onUnmounted(() => {
  unlistenState?.();
  unlistenCmd?.();
  unlistenScan?.();
  if (toastTimer) clearTimeout(toastTimer);
  if (updateTimer) clearInterval(updateTimer);
});
</script>

<template>
  <div class="h-screen w-screen overflow-hidden flex flex-col bg-zinc-950 text-zinc-100 antialiased">
    <!-- Top Auto-Update Banner -->
    <UpdateBanner
      v-if="availableUpdate"
      :update="availableUpdate"
      @dismiss="availableUpdate = null"
    />

    <div class="flex-1 min-h-0 flex overflow-hidden">
      <!-- Left Sidebar -->
      <Sidebar
        :sites="dashboard.sites"
        :selected-site-id="selectedSiteId"
        :polling="polling"
        @select-site="handleSelectSite"
        @open-settings="openSettings"
        @poll-now="handlePollNow"
      />

      <!-- Main Workspace -->
      <FleetTable
        v-if="!selectedSite"
        :dashboard="dashboard"
        @select-site="handleSelectSite"
      />
      <SiteView
        v-else
        :site="selectedSite"
        :selected-ip="selectedMinerIp"
        :profiles="dashboard.threshold_profiles"
        :scan-progress="scanProgressBySite[selectedSite.id] ?? null"
        @back="handleSelectSite(null)"
        @rescan="handleRescanSite"
        @select-miner="handleSelectMiner"
        @bulk-action="handleBulkAction"
        @bulk-profile="handleBulkProfile"
      />

      <!-- Right Miner Drawer -->
      <MinerDrawer
        v-if="selectedSite && selectedMiner"
        :miner="selectedMiner"
        :profiles="dashboard.threshold_profiles"
        :busy="busy"
        @close="selectedMinerIp = null"
        @control="handleControl"
        @set-pools="handleSetPools"
        @set-profile="handleSetProfile"
      />
    </div>

    <!-- Settings Modal -->
    <SettingsModal
      v-if="showSettings && settingsInitial"
      :initial="settingsInitial"
      @close="showSettings = false"
      @save="handleSaveSettings"
      @export="handleExportConfig"
      @import="handleImportRaw"
    />

    <!-- Bottom Logs Bar -->
    <LogsBar :logs="dashboard.logs" @clear="handleClearLogs" />

    <!-- Toast -->
    <div
      v-if="toast"
      class="fixed bottom-10 right-4 z-50 px-3.5 py-2 rounded-lg border text-xs shadow-xl"
      :class="{
        'bg-zinc-900 border-emerald-500/40 text-emerald-300': toast.type === 'ok',
        'bg-zinc-900 border-red-500/40 text-red-300': toast.type === 'err',
        'bg-zinc-900 border-zinc-700 text-zinc-200': toast.type === 'info',
      }"
    >
      {{ toast.text }}
    </div>
  </div>
</template>