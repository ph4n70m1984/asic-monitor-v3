import { describe, it, expect } from 'vitest'
import { mount } from '@vue/test-utils'
import SiteAccordion, { type SiteGroupView, type MinerView } from '../SiteAccordion.vue'

const makeMiner = (overrides: Partial<MinerView> = {}): MinerView => ({
  ip: '192.168.122.10',
  site_id: 'site-122',
  worker: 'Nosdrya.whats3',
  model: 'M30S++',
  make: 'WhatsMiner',
  firmware: 'Stock',
  api_version: '1.0',
  mac: 'AA:BB:CC:DD:EE:FF',
  hashrate_th: 112.4,
  min_chip_temp: 64.0,
  max_chip_temp: 71.2,
  power_w: 3400,
  fan_rpms: [5400, 5500],
  active_boards: 3,
  total_boards: 3,
  board_statuses: [true, true, true],
  uptime_sec: 86400,
  last_seen_unix: Math.floor(Date.now() / 1000),
  is_mining: true,
  is_alarm: false,
  is_hot: false,
  online: true,
  pool_url: 'stratum+tcp://sha256.trustpool.cc:3333',
  ...overrides
})

const makeSite = (miners: MinerView[], overrides: Partial<SiteGroupView> = {}): SiteGroupView => ({
  id: 'site-122',
  name: '122',
  vpn_label: 'Агент',
  vpn_ip: '',
  cidr: '',
  vpn_connected: false,
  use_vpn: false,
  updated_unix: Math.floor(Date.now() / 1000),
  total_count: miners.length,
  active_count: miners.filter(m => m.online && m.is_mining).length,
  alarm_count: miners.filter(m => m.is_alarm).length,
  offline_count: miners.filter(m => !m.online).length,
  hot_count: miners.filter(m => m.is_hot).length,
  paused_count: miners.filter(m => m.online && !m.is_mining).length,
  total_kw: 10.2,
  total_ph: 0.34,
  miners,
  ...overrides
})

describe('SiteAccordion.vue', () => {
  it('renders common pool host and site stats in single-line header', () => {
    const site = makeSite([
      makeMiner({ ip: '192.168.122.10', worker: 'w1' }),
      makeMiner({ ip: '192.168.122.11', worker: 'w2' })
    ])

    const wrapper = mount(SiteAccordion, {
      props: {
        site,
        filter: 'all',
        density: 'compact',
        theme: 'light',
        selectedIPs: [],
        defaultExpanded: true
      }
    })

    const text = wrapper.text()
    expect(text).toContain('122')
    expect(text).toContain('2 ASIC')
    expect(text).toContain('0.34 PH/s')
    expect(text).toContain('trustpool.cc')
  })

  it('highlights foreign pool when miners use different stratum hosts', () => {
    const site = makeSite([
      makeMiner({ ip: '192.168.122.10', worker: 'w1', pool_url: 'stratum+tcp://trustpool.cc:3333' }),
      makeMiner({ ip: '192.168.122.11', worker: 'w2', pool_url: 'stratum+tcp://trustpool.cc:3333' }),
      makeMiner({ ip: '192.168.122.12', worker: 'w3', pool_url: 'stratum+tcp://evilpool.io:3333' })
    ])

    const wrapper = mount(SiteAccordion, {
      props: {
        site,
        filter: 'all',
        density: 'compact',
        theme: 'light',
        selectedIPs: [],
        defaultExpanded: true
      }
    })

    expect(wrapper.text()).toContain('⚠ 2 пула')
    expect(wrapper.text()).toContain('evilpool.io')
    // Проверяем янтарную левую границу у строки с чужим пулом
    const rows = wrapper.findAll('.miner-row')
    expect(rows[2].classes()).toContain('border-l-amber-500')
  })

  it('formats brand and model cleanly with Vnish badge', () => {
    const site = makeSite([
      makeMiner({
        ip: '192.168.122.15',
        worker: 'ant.01',
        make: 'Bitmain',
        model: 'AntminerS21Pro',
        firmware: 'Vnish 1.2.6'
      })
    ])

    const wrapper = mount(SiteAccordion, {
      props: {
        site,
        filter: 'all',
        density: 'compact',
        theme: 'dark',
        selectedIPs: [],
        defaultExpanded: true
      }
    })

    expect(wrapper.text()).toContain('Antminer')
    expect(wrapper.text()).toContain('S21 Pro')
    expect(wrapper.text()).toContain('Vnish')
  })

  it('filters miners by searchQuery (worker, IP, pool)', () => {
    const site = makeSite([
      makeMiner({ ip: '192.168.122.10', worker: 'alpha.01' }),
      makeMiner({ ip: '192.168.122.20', worker: 'beta.02', pool_url: 'stratum+tcp://emcd.io:3333' })
    ])

    const wrapper = mount(SiteAccordion, {
      props: {
        site,
        filter: 'all',
        searchQuery: 'emcd',
        density: 'compact',
        theme: 'light',
        selectedIPs: [],
        defaultExpanded: true
      }
    })

    expect(wrapper.text()).toContain('beta.02')
    expect(wrapper.text()).not.toContain('alpha.01')
  })

  it('emits inspect-miner when clicking a miner row', async () => {
    const miner = makeMiner()
    const site = makeSite([miner])

    const wrapper = mount(SiteAccordion, {
      props: {
        site,
        filter: 'all',
        density: 'compact',
        theme: 'light',
        selectedIPs: [],
        defaultExpanded: true
      }
    })

    await wrapper.find('.miner-row').trigger('click')
    const emitted = wrapper.emitted('inspect-miner')
    expect(emitted).toBeTruthy()
    expect(emitted?.[0][0]).toMatchObject({ ip: miner.ip, worker: miner.worker })
  })
})