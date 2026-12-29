import { apiPost } from './http'

export interface AssetLinuxDisk {
  mount: string
  total_gb: number
  used_gb: number
  usage_percent: number
}

export interface AssetLinuxMetrics {
  uptime_seconds: number
  uptime_human: string
  os_pretty: string
  kernel: string
  cpu_cores: number
  cpu_usage_percent: number
  load_1m: number
  load_5m: number
  load_15m: number
  mem_total_mb: number
  mem_used_mb: number
  mem_usage_percent: number
  disk_total_gb: number
  disk_used_gb: number
  disk_usage_percent: number
  disks: AssetLinuxDisk[]
  net_rx_mbps: number
  net_tx_mbps: number
  net_rx_bytes_total: number
  net_tx_bytes_total: number
  collected_at: string
}

export interface AssetHealthCheckResponse {
  asset_id?: number
  success: boolean
  online: boolean
  status?: string
  latency_ms: number
  message?: string
  linux_metrics?: AssetLinuxMetrics | null
  metrics_error?: string
  metrics_collected_at?: string | null
}

function validID(id: number): number {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('资产 ID 不正确')
  }

  return id
}

export const assetMetricsAPI = {
  healthCheck(assetID: number): Promise<AssetHealthCheckResponse> {
    return apiPost<AssetHealthCheckResponse>(
      `/assets/${validID(assetID)}/health-check`
    )
  },

  test(assetID: number): Promise<AssetHealthCheckResponse> {
    return apiPost<AssetHealthCheckResponse>(
      `/assets/${validID(assetID)}/test`,
      { mode: 'tcp' }
    )
  }
}

export function isLinuxAssetType(
  type: string,
  metadata?: Record<string, unknown>
): boolean {
  const os = String(metadata?.os || metadata?.os_type || '').trim().toLowerCase()
  if (os === 'windows') return false

  const value = type.trim().toLowerCase()
  return [
    'server',
    'cloud',
    'linux',
    'linux_ssh',
    'linux_server',
    'ssh'
  ].includes(value)
}

export function isWindowsAssetType(
  type: string,
  metadata?: Record<string, unknown>
): boolean {
  const os = String(metadata?.os || metadata?.os_type || '').trim().toLowerCase()
  if (os === 'windows') return true

  const value = type.trim().toLowerCase()
  return [
    'windows',
    'windows_rdp',
    'windows_server',
    'rdp_server',
    'rdp'
  ].includes(value)
}

export function formatMetricNumber(value: number, digits = 1): string {
  if (!Number.isFinite(value)) return '—'
  return value.toFixed(digits)
}

export function formatMemory(value: number): string {
  if (!Number.isFinite(value) || value < 0) return '—'
  if (value >= 1024) return `${(value / 1024).toFixed(1)} GB`
  return `${value.toFixed(0)} MB`
}

export function formatBandwidth(value: number): string {
  if (!Number.isFinite(value) || value < 0) return '—'
  if (value >= 1000) return `${(value / 1000).toFixed(2)} Gbps`
  return `${value.toFixed(2)} Mbps`
}

export interface AssetGroupFields {
  group_id: number | null
  group_name?: string
}

export interface AssetGroupFilter {
  group_id?: number | 'ungrouped'
}

export interface AssetGroupUpdate {
  group_id?: number | null
}

export function appendAssetGroupFilter(
  params: URLSearchParams,
  groupID?: number | 'ungrouped'
): URLSearchParams {
  if (groupID === undefined) {
    return params
  }

  if (groupID === 'ungrouped') {
    params.set('group_id', 'ungrouped')
    return params
  }

  if (!Number.isSafeInteger(groupID) || groupID <= 0) {
    throw new Error('资产分组 ID 不正确')
  }

  params.set('group_id', String(groupID))

  return params
}
