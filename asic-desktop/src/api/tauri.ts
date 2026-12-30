import { invoke } from '@tauri-apps/api/core';
import { listen, type UnlistenFn } from '@tauri-apps/api/event';

export interface MetricPoint {
  ts: number;
  hash_th: number;
  power_kw: number;
  max_temp_c: number;
}

export interface ScanProgressEvent {
  site_id: string;
  site_name: string;
  phase: 'scanning' | 'polling' | 'done' | 'error' | string;
  done: number;
  total: number;
  message: string;
}

export interface FieldOption {
  label: string;
  value: string;
}

export interface FieldSchema {
  key: string;
  label: string;
  type: 'string' | 'password' | 'number' | 'bool' | 'select' | 'textarea' | string;
  default?: unknown;
  placeholder?: string;
  help?: string;
  options?: FieldOption[];
}

export interface PluginManifest {
  id: string;
  name: string;
  version: string;
  description: string;
  enabled: boolean;
  fields: FieldSchema[];
  config: Record<string, unknown>;
}

export interface MonitorThresholds {
  min_hashrate_th: number;
  hot_temp_c: number;
  alarm_temp_c: number;
}

export interface ThresholdProfile {
  id: string;
  name: string;
  cooling: 'air' | 'hydro' | 'immersion' | string;
  model_match: string;
  min_hashrate_th: number;
  hot_temp_c: number;
  alarm_temp_c: number;
  alarm_on_missing_board: boolean;
}

export interface MinerOverride {
  target: string;
  profile_id: string;
}

export interface CredPair {
  user: string;
  pass: string;
}

export interface VendorCredentials {
  bitmain: CredPair;
  whatsminer: CredPair;
  vnish: CredPair;
}

export interface SiteConfig {
  id: string;
  name: string;
  cidr: string;
  user: string;
  pass: string;
  enabled: boolean;
  vpn_mode: string;
  vpn_profile_id: string;
  server_url?: string;
  site_tag?: string;
  api_key?: string;
}

export interface ConfigBackup {
  version: number;
  thresholds: MonitorThresholds;
  threshold_profiles: ThresholdProfile[];
  miner_overrides: MinerOverride[];
  polling: {
    poll_interval_sec: number;
    scan_interval_mins: number;
    scan_concurrency: number;
    update_check_mins: number;
    duty_mode: boolean;
  };
  push_settings: {
    enabled: boolean;
    offline_delay_mins: number;
    cooldown_mins: number;
  };
  vendor_credentials: VendorCredentials;
  sites: SiteConfig[];
  plugin_states?: Record<string, boolean>;
  plugin_configs?: Record<string, Record<string, unknown>>;
}

export interface MinerView {
  ip: string;
  site_id: string;
  worker: string;
  model: string;
  make: string;
  firmware: string;
  api_version: string;
  mac: string;
  pool_url?: string;
  hashrate_th: number;
  min_chip_temp: number;
  max_chip_temp: number;
  power_w: number;
  fan_rpms: number[];
  active_boards: number;
  total_boards: number;
  board_statuses: boolean[];
  uptime_sec: number;
  last_seen_unix: number;
  is_mining: boolean;
  is_alarm: boolean;
  is_hot: boolean;
  online: boolean;
  profile_id?: string;
  profile_name?: string;
  cooling?: 'air' | 'hydro' | 'immersion' | string;
  last_error?: string;
}

export interface SiteGroupView {
  id: string;
  name: string;
  vpn_mode: 'server' | 'local' | string;
  updated_unix: number;
  is_stale: boolean;
  stale_reason?: string;
  whitelist_check_enabled: boolean;
  whitelist_active: boolean;
  whitelist_checked_unix: number;
  whitelist_detail?: string;
  total_count: number;
  active_count: number;
  alarm_count: number;
  offline_count: number;
  hot_count: number;
  paused_count: number;
  total_kw: number;
  total_ph: number;
  history: MetricPoint[];
  miners: MinerView[];
}

export interface DashboardState {
  total_count: number;
  active_count: number;
  alarm_count: number;
  offline_count: number;
  hot_count: number;
  paused_count: number;
  total_hash_th: number;
  total_power_kw: number;
  efficiency_j_th: number;
  updated_at: string;
  updated_unix: number;
  thresholds: MonitorThresholds;
  threshold_profiles: ThresholdProfile[];
  history: MetricPoint[];
  logs: string[];
  sites: SiteGroupView[];
}

export interface PoolEntry {
  url: string;
  user: string;
  password: string;
}

export interface CommandStatusEvent {
  site_id: string;
  command_id: string;
  ip: string;
  action: string;
  status: 'queued' | 'sent' | 'ok' | 'error' | string;
  error?: string;
}

export const tauriApi = {
  getConfig: () => invoke<ConfigBackup>('get_config'),
  exportConfigJson: () => invoke<string>('export_config_json'),
  importConfigJson: (rawJson: string) => invoke<void>('import_config_json', { rawJson }),
  getDashboardState: () => invoke<DashboardState>('get_dashboard_state'),
  triggerPollNow: () => invoke<void>('trigger_poll_now'),
  rescanSite: (siteId: string) => invoke<void>('rescan_site', { siteId }),
  clearLogs: () => invoke<void>('clear_logs'),
  saveSites: (sites: SiteConfig[]) => invoke<void>('save_sites', { sites }),
  saveThresholds: (thresholds: MonitorThresholds) =>
    invoke<void>('save_thresholds', { thresholds }),
  saveThresholdProfiles: (profiles: ThresholdProfile[]) =>
    invoke<void>('save_threshold_profiles', { profiles }),
  setMinerProfileOverride: (target: string, profileId: string) =>
    invoke<void>('set_miner_profile_override', { target, profileId }),
  setBulkMinerProfileOverride: (targets: string[], profileId: string) =>
    invoke<number>('set_bulk_miner_profile_override', { targets, profileId }),
  savePollingSettings: (polling: ConfigBackup['polling']) =>
    invoke<void>('save_polling_settings', { polling }),
  savePushSettings: (pushSettings: ConfigBackup['push_settings']) =>
    invoke<void>('save_push_settings', { pushSettings }),
  saveVendorCredentials: (vendorCredentials: VendorCredentials) =>
    invoke<void>('save_vendor_credentials', { vendorCredentials }),
  listPlugins: () => invoke<PluginManifest[]>('list_plugins'),
  savePlugins: (
    pluginStates: Record<string, boolean>,
    pluginConfigs: Record<string, Record<string, unknown>>
  ) => invoke<void>('save_plugins', { pluginStates, pluginConfigs }),
  controlMiner: (siteId: string, ip: string, action: 'pause' | 'resume' | 'restart') =>
    invoke<string>('control_miner', { siteId, ip, action }),
  setMinerPools: (siteId: string, ip: string, pools: PoolEntry[], restart = true) =>
    invoke<string>('set_miner_pools', { siteId, ip, pools, restart }),
  getCommandStatus: (siteId: string, commandId: string) =>
    invoke<CommandStatusEvent>('get_command_status', { siteId, commandId }),

  onFarmState: (handler: (state: DashboardState) => void): Promise<UnlistenFn> =>
    listen<DashboardState>('farm:state', (e) => handler(e.payload)),

  onCommandStatus: (handler: (evt: CommandStatusEvent) => void): Promise<UnlistenFn> =>
    listen<CommandStatusEvent>('farm:command_status', (e) => handler(e.payload)),

  onScanProgress: (handler: (evt: ScanProgressEvent) => void): Promise<UnlistenFn> =>
    listen<ScanProgressEvent>('farm:scan_progress', (e) => handler(e.payload)),
};