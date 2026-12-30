// Reuse Batch 8's configured request client, including Bearer token, refresh
// and central error handling. Do not store a second access token.
import * as existingHTTP from './http'

export type MonitorState = 'online' | 'offline' | 'unknown'
export type MonitorPlatform = 'linux' | 'windows' | 'other'
export type MonitorResource = 'asset' | 'relay'

export interface MonitorSettingsInput {
  enabled: boolean
  asset_probe_interval_sec: number
  relay_probe_interval_sec: number
  max_concurrency: number
  cpu_alert_threshold: number
  mem_alert_threshold: number
  disk_alert_threshold: number
  load_alert_multiplier: number
  relay_latency_alert_ms: number
}

export interface MonitorSettings extends MonitorSettingsInput {
  last_asset_sweep_at: string | null
  last_relay_sweep_at: string | null
  updated_at: string
}

export interface MonitorCounts {
  total: number
  online: number
  offline: number
  unknown: number
  stale: number
}

export interface MonitorGroup extends MonitorCounts {
  id: number | null
  name: string
  color: string
}

export interface MonitorRelay {
  id: number
  name: string
  region: string
  state: MonitorState
  latency_ms: number | null
  checked_at: string | null
  probe_error: boolean
}

export interface MonitorRelayHealth extends MonitorCounts {
  online_rate: number
  best: MonitorRelay | null
}

export interface MonitorAlert {
  id: string
  kind: string
  severity: 'critical' | 'warning'
  resource_type: MonitorResource
  resource_id: number
  resource_name: string
  platform: MonitorPlatform
  message: string
  value?: number
  threshold?: number
  observed_at: string | null
  stale: boolean
}

export interface ResourceRank {
  asset_id: number
  name: string
  group_id: number | null
  group_name: string
  value: number
  collected_at: string
  cpu_cores?: number
  load_1m?: number
  disk_total_gb?: number
  net_rx_mbps?: number
  net_tx_mbps?: number
}

export interface MonitorRankings {
  cpu: ResourceRank[]
  load: ResourceRank[]
  memory: ResourceRank[]
  disk: ResourceRank[]
  bandwidth: ResourceRank[]
  linux_fresh_count: number
  linux_total_count: number
}

export interface MonitorRuntime {
  running: boolean
  manual: boolean
  assets: boolean
  relays: boolean
  started_at: string | null
  done: number
  total: number
  failed: number
}

export interface MonitorOverview {
  generated_at: string
  settings: MonitorSettings
  runtime: MonitorRuntime
  can_manage: boolean
  assets: MonitorCounts
  groups: MonitorGroup[]
  relays: MonitorRelayHealth
  alerts: MonitorAlert[]
  alert_count: number
  top: MonitorRankings
}

type RequestOptions = { signal?: AbortSignal }
type ExistingClient = {
  defaults?: { baseURL?: string }
  get(url: string, config?: RequestOptions): Promise<unknown>
  put(url: string, data: unknown, config?: RequestOptions): Promise<unknown>
  post(url: string, data?: unknown, config?: RequestOptions): Promise<unknown>
}

function isClient(value: unknown): value is ExistingClient {
  if ((typeof value !== 'object' || value === null) && typeof value !== 'function') return false
  const item = value as Partial<ExistingClient>
  return typeof item.get === 'function' && typeof item.put === 'function' && typeof item.post === 'function'
}

function client(): ExistingClient {
  // Existing Batch 8 exports may be default or a named Axios instance.
  const exports = existingHTTP as unknown as Record<string, unknown>
  for (const name of ['http', 'default', 'apiClient', 'request', 'api']) {
    const candidate = exports[name]
    if (isClient(candidate)) return candidate
  }
  throw new Error('未找到现有 HTTP 客户端，请核对 src/api/http.ts 的导出名称')
}

function endpoint(http: ExistingClient, name: string): string {
  const base = (http.defaults?.baseURL ?? '').replace(/\/+$/, '')
  if (base.endsWith('/api/v1')) return '/monitor/' + name
  if (base.endsWith('/api')) return '/v1/monitor/' + name
  return '/api/v1/monitor/' + name
}

function object(value: unknown): Record<string, unknown> | null {
  return typeof value === 'object' && value !== null ? value as Record<string, unknown> : null
}

// Accommodate the three common Batch 8 interceptor shapes:
// AxiosResponse<Envelope<T>>, Envelope<T>, or already unwrapped T.
function unwrap<T>(value: unknown): T {
  const outer = object(value)
  if (outer && typeof outer.status === 'number' && 'data' in outer) {
    return unwrap<T>(outer.data)
  }
  if (outer && typeof outer.code === 'number' && 'data' in outer) {
    if (outer.code !== 0) {
      throw new Error(typeof outer.message === 'string' ? outer.message : '请求失败')
    }
    return outer.data as T
  }
  if (outer === null) throw new Error('监控接口返回无效数据')
  return value as T
}

export function settingsInput(s: MonitorSettings): MonitorSettingsInput {
  return {
    enabled: s.enabled,
    asset_probe_interval_sec: s.asset_probe_interval_sec,
    relay_probe_interval_sec: s.relay_probe_interval_sec,
    max_concurrency: s.max_concurrency,
    cpu_alert_threshold: s.cpu_alert_threshold,
    mem_alert_threshold: s.mem_alert_threshold,
    disk_alert_threshold: s.disk_alert_threshold,
    load_alert_multiplier: s.load_alert_multiplier,
    relay_latency_alert_ms: s.relay_latency_alert_ms,
  }
}

export const monitorApi = {
  async overview(signal?: AbortSignal): Promise<MonitorOverview> {
    const http = client()
    return unwrap<MonitorOverview>(await http.get(endpoint(http, 'overview'), { signal }))
  },
  async settings(signal?: AbortSignal): Promise<MonitorSettings> {
    const http = client()
    return unwrap<MonitorSettings>(await http.get(endpoint(http, 'settings'), { signal }))
  },
  async updateSettings(cfg: MonitorSettingsInput): Promise<MonitorSettings> {
    const http = client()
    return unwrap<MonitorSettings>(await http.put(endpoint(http, 'settings'), cfg))
  },
  async sweepNow(): Promise<MonitorRuntime> {
    const http = client()
    return unwrap<MonitorRuntime>(await http.post(endpoint(http, 'sweep-now'), {}))
  },
}
