import type { SiteGroupView as BaseSiteGroupView } from '../components/SiteAccordion.vue'

export interface MonitorThresholds {
  min_hashrate_th: number
  hot_temp_c: number
  alarm_temp_c: number
}

export interface PushSettings {
  enabled: boolean
  offlineDelayMins: number
  cooldownMins: number
}

export interface PollingSettings {
  poll_interval_sec: number
  scan_interval_mins: number
  duty_mode: boolean
}

export interface CredPair {
  user: string
  pass: string
}

export interface VendorCredentials {
  bitmain: CredPair
  whatsminer: CredPair
  vnish: CredPair
}

export interface DashboardState {
  total_count: number
  active_count: number
  alarm_count: number
  offline_count: number
  hot_count: number
  paused_count: number
  active_vpns: number
  total_hash_th: number
  total_power_kw: number
  efficiency_j_th: number
  updated_at: string
  thresholds: MonitorThresholds
  logs: string[]
  sites: SiteGroupView[]
}

export interface UpdateCheckResult {
  current_version: string
  latest_version: string
  has_update: boolean
  asset_name?: string
  asset_size_mb?: number
  download_url?: string
  release_url?: string
  notes?: string
}

export interface SiteGroupView extends BaseSiteGroupView {
  whitelist_check_enabled?: boolean
  whitelist_active?: boolean
  whitelist_checked_unix?: number
  whitelist_detail?: string
}
export interface PushSettings {
  enabled: boolean
  offlineDelayMins: number
  cooldownMins: number
  notifyWhitelist?: boolean
}