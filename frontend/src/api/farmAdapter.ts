import { Events, Call } from '@wailsio/runtime'
import { FarmService } from '../../bindings/asic-monitor/internal/service'
import { apiRequest, connectTelemetrySSE, ControlWS, isPWA } from './client'
import type {
  DashboardState,
  MonitorThresholds,
  PollingSettings,
  PushSettings,
  VendorCredentials,
} from '../types/farm'
import type { SiteConfig } from '../components/SiteModal.vue'
import type { VPNProfileConfig } from '../components/VPNModal.vue'
import type { PluginManifest } from '../components/PluginConfigModal.vue'
import type { BatchPoolPayload } from '../components/PoolBatchModal.vue'

export interface RealtimeHandle {
  disconnect: () => void
}

const ws = new ControlWS()

export const farmAdapter = {
  isPWA,

  async getDashboardState(): Promise<DashboardState> {
    if (!isPWA) return FarmService.GetDashboardState()
    return apiRequest<DashboardState>('/api/v1/dashboard')
  },

  async exportConfig(): Promise<string> {
    if (!isPWA) return FarmService.ExportConfigJSON()
    const res = await apiRequest<any>('/api/v1/backup/export')
    return typeof res === 'string' ? res : JSON.stringify(res, null, 2)
  },

  async importConfig(rawJSON: string): Promise<void> {
    if (!isPWA) {
      await FarmService.ImportConfigJSON(rawJSON)
      return
    }
    await apiRequest('/api/v1/backup/import', {
      method: 'POST',
      body: rawJSON,
    })
  },

  async getSites(): Promise<SiteConfig[]> {
    if (!isPWA) return (await FarmService.GetSites()) as any
    return apiRequest<SiteConfig[]>('/api/v1/sites')
  },

  async saveSites(sites: SiteConfig[]): Promise<void> {
    if (!isPWA) {
      await FarmService.SaveSites(sites as any)
      return
    }
    await apiRequest('/api/v1/sites', {
      method: 'PUT',
      body: JSON.stringify(sites),
    })
  },

  async getVPNProfiles(): Promise<VPNProfileConfig[]> {
    if (!isPWA) return FarmService.GetVPNProfiles()
    return [] // в Web/PWA VPN обычно не нужен (используется Relay/Агент)
  },

  async saveVPNProfiles(vpns: VPNProfileConfig[]): Promise<void> {
    if (!isPWA) await FarmService.SaveVPNProfiles(vpns)
  },

  async getThresholds(): Promise<MonitorThresholds> {
    if (!isPWA) return FarmService.GetThresholds()
    return apiRequest<MonitorThresholds>('/api/v1/configs/thresholds')
  },

  async saveThresholds(val: MonitorThresholds): Promise<void> {
    if (!isPWA) {
      await FarmService.SaveThresholds(val)
      return
    }
    await apiRequest('/api/v1/configs/thresholds', {
      method: 'PUT',
      body: JSON.stringify(val),
    })
  },

  async getPollingSettings(): Promise<PollingSettings> {
    if (!isPWA) {
      return (await Call.ByName(
        'asic-monitor/internal/service.FarmService.GetPollingSettings',
      )) as PollingSettings
    }
    return apiRequest<PollingSettings>('/api/v1/configs/polling')
  },

  async savePollingSettings(val: PollingSettings): Promise<void> {
    if (!isPWA) {
      await Call.ByName(
        'asic-monitor/internal/service.FarmService.SavePollingSettings',
        val,
      )
      return
    }
    await apiRequest('/api/v1/configs/polling', {
      method: 'PUT',
      body: JSON.stringify(val),
    })
  },

  async getPushSettings(): Promise<PushSettings> {
    if (!isPWA) {
      return (await Call.ByName(
        'asic-monitor/internal/service.FarmService.GetPushSettings',
      )) as PushSettings
    }
    return apiRequest<PushSettings>('/api/v1/configs/push')
  },

  async savePushSettings(val: PushSettings): Promise<void> {
    if (!isPWA) {
      await Call.ByName(
        'asic-monitor/internal/service.FarmService.SavePushSettings',
        val,
      )
      return
    }
    await apiRequest('/api/v1/configs/push', {
      method: 'PUT',
      body: JSON.stringify(val),
    })
  },

  async getVendorCredentials(): Promise<VendorCredentials> {
    if (!isPWA) {
      return (await Call.ByName(
        'asic-monitor/internal/service.FarmService.GetVendorCredentials',
      )) as VendorCredentials
    }
    return apiRequest<VendorCredentials>('/api/v1/configs/vendor_creds')
  },

  async saveVendorCredentials(val: VendorCredentials): Promise<void> {
    if (!isPWA) {
      await Call.ByName(
        'asic-monitor/internal/service.FarmService.SaveVendorCredentials',
        val,
      )
      return
    }
    await apiRequest('/api/v1/configs/vendor_creds', {
      method: 'PUT',
      body: JSON.stringify(val),
    })
  },

  async listPlugins(): Promise<PluginManifest[]> {
    if (!isPWA) return (await FarmService.ListPlugins()) as unknown as PluginManifest[]
    return apiRequest<PluginManifest[]>('/api/v1/plugins')
  },

  async setPluginEnabled(id: string, enabled: boolean): Promise<void> {
    if (!isPWA) {
      await FarmService.SetPluginEnabled(id, enabled)
      return
    }
    await apiRequest(`/api/v1/plugins/${id}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    })
  },

  async savePluginConfig(id: string, cfg: Record<string, any>): Promise<void> {
    if (!isPWA) {
      await FarmService.SavePluginConfig(id, cfg)
      return
    }
    await apiRequest(`/api/v1/plugins/${id}`, {
      method: 'PUT',
      body: JSON.stringify(cfg),
    })
  },

  async hasSitePowerRelay(siteId: string): Promise<boolean> {
    if (!isPWA) {
      return Boolean(
        await Call.ByName('asic-monitor/internal/service.FarmService.HasSitePowerRelay', siteId),
      )
    }
    const res = await apiRequest<{ has_relay: boolean }>(`/api/v1/sites/${siteId}/power-relay`)
    return Boolean(res?.has_relay)
  },

  async controlSitePowerRelay(siteId: string, action: 'on' | 'off' | 'cycle'): Promise<void> {
    if (!isPWA) {
      await Call.ByName('asic-monitor/internal/service.FarmService.ControlSitePowerRelay', siteId, action)
      return
    }
    await apiRequest(`/api/v1/sites/${siteId}/power-relay`, {
      method: 'POST',
      body: JSON.stringify({ action }),
    })
  },

  async controlMiner(siteTag: string, ip: string, action: 'pause' | 'resume' | 'restart'): Promise<void> {
    if (!isPWA) {
      await FarmService.ControlMiner(ip, action)
      return
    }
    ws.sendCommand({
      id: `cmd_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`,
      site_tag: siteTag,
      ip,
      action,
    })
  },

  async batchActionByIPs(ips: string[], action: 'pause' | 'resume' | 'restart', delaySec = 2): Promise<void> {
    if (!isPWA) {
      await FarmService.BatchActionByIPs(ips, action, delaySec)
      return
    }
    await apiRequest('/api/v1/commands/batch', {
      method: 'POST',
      body: JSON.stringify({ ips, action, delay_sec: delaySec }),
    })
  },

  async batchUpdatePools(payload: BatchPoolPayload): Promise<void> {
    if (!isPWA) {
      await Call.ByName('asic-monitor/internal/service.FarmService.BatchUpdatePools', payload)
      return
    }
    await apiRequest('/api/v1/pools/batch', {
      method: 'POST',
      body: JSON.stringify(payload),
    })
  },

  async rescanSite(siteId: string): Promise<void> {
    if (!isPWA) {
      await FarmService.RescanSite(siteId)
      return
    }
    await apiRequest(`/api/v1/sites/${siteId}/rescan`, { method: 'POST' })
  },

  async triggerPollNow(): Promise<void> {
    if (!isPWA) {
      await Call.ByName('asic-monitor/internal/service.FarmService.TriggerPollNow')
      return
    }
    await apiRequest('/api/v1/poll', { method: 'POST' })
  },

  async removeWorker(siteId: string, worker: string): Promise<void> {
    if (!isPWA) {
      await Call.ByName('asic-monitor/internal/service.FarmService.RemoveWorker', siteId, worker)
      return
    }
    await apiRequest(`/api/v1/sites/${siteId}/workers/${encodeURIComponent(worker)}`, {
      method: 'DELETE',
    })
  },

  subscribe(handlers: {
    onState: (state: any) => void
    onCommandStatus: (ev: any) => void
    onBatchProgress: (p: any) => void
    onScanProgress: (sp: any) => void
    onPush: (payload: any) => void
  }): RealtimeHandle {
    if (!isPWA) {
      const u1 = Events.On('farm:state', (ev: any) => handlers.onState(ev?.data !== undefined ? ev.data : ev))
      const u2 = Events.On('farm:command_status', (ev: any) => handlers.onCommandStatus(ev?.data !== undefined ? ev.data : ev))
      const u3 = Events.On('farm:batch_progress', (ev: any) => handlers.onBatchProgress(ev?.data !== undefined ? ev.data : ev))
      const u4 = Events.On('farm:scan_progress', (ev: any) => handlers.onScanProgress(ev?.data !== undefined ? ev.data : ev))
      const u5 = Events.On('app:push_notification', (ev: any) => handlers.onPush(ev?.data !== undefined ? ev.data : ev))
      return {
        disconnect: () => {
          u1?.(); u2?.(); u3?.(); u4?.(); u5?.()
        },
      }
    }

    const es = connectTelemetrySSE((type, data) => {
      if (type === 'telemetry') handlers.onState(data)
      if (type === 'alert') handlers.onPush(data)
    })

    ws.connect((ack) => {
      handlers.onCommandStatus(ack)
    })

    return {
      disconnect: () => {
        es.close()
        ws.close()
      },
    }
  },
}