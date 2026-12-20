import { formatLastSeen } from '../utils/time'
import type { MinerView } from '../components/SiteAccordion.vue'

export const formatPoolHost = (rawUrl?: string): string => {
  if (!rawUrl) return ''
  const s = rawUrl.trim().replace(/^[a-zA-Z0-9+.-]+:\/\//, '').split('/')[0].split(':')[0]
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(s)) return s
  const parts = s.split('.').filter(Boolean)
  return parts.length >= 2 ? parts.slice(-2).join('.') : s
}

export const getSitePoolBadge = (site: { miners?: MinerView[] }) => {
  const counts = new Map<string, number>()
  for (const m of site.miners || []) {
    const h = formatPoolHost(m.pool_url || m.stratum_url)
    if (h) counts.set(h, (counts.get(h) || 0) + 1)
  }
  const sorted = Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  if (sorted.length === 0) return null
  if (sorted.length === 1) return { text: sorted[0][0], warn: false }
  return { text: `⚠ ${sorted.length} пула`, warn: true }
}

export const isSiteStale = (s: {
  updated_unix?: number
  is_stale?: boolean
  vpn_label?: string
  use_vpn?: boolean
  cidr?: string
}): boolean => {
  if (s.is_stale) return true
  const isAgent = s.vpn_label === 'Агент' || (!s.use_vpn && !s.cidr)
  if (!isAgent || !s.updated_unix || s.updated_unix <= 0) return false
  return Math.floor(Date.now() / 1000) - s.updated_unix > 180
}

export const isSiteWhitelistActive = (s: any): boolean =>
  Boolean(s?.whitelist_check_enabled && s?.whitelist_active)

export const isSiteProblem = (s: any): boolean =>
  isSiteStale(s) ||
  s.offline_count > 0 ||
  s.alarm_count > 0 ||
  Boolean(getSitePoolBadge(s)?.warn) ||
  isSiteWhitelistActive(s)

export const getSiteAgeLabel = (s: { updated_unix?: number; is_stale?: boolean }): string => {
  if (!s.updated_unix || s.updated_unix <= 0) return 'нет данных'
  return formatLastSeen(s.updated_unix)
}