import * as existingHTTP from './http'

export interface PolicyDefaultResult {
  id: number
  is_default: boolean
  scope_key: string
}
export interface LatestHardeningJob {
  id: number
  status: string
  target_port: number | null
  created_at: string
  updated_at: string
  synced: boolean | null
  asset_synced: boolean | null
  credential_synced: boolean | null
}
export interface LatestHardeningItem {
  asset_id: number
  latest: LatestHardeningJob | null
}
export interface LatestHardeningResponse { items: LatestHardeningItem[] }
export interface AssetImportRequest {
  text: string
  dry_run: boolean
  skip_duplicates: boolean
  auto_create_groups: boolean
}
export type ImportStatus = 'valid' | 'duplicate' | 'invalid' | 'created' | 'skipped' | 'failed'
export interface AssetImportRow {
  line: number
  name: string
  host: string
  port: number
  type: string
  group_name: string
  credential_name: string
  tags: string[]
  status: ImportStatus
  reason: string
  group_action?: 'existing' | 'create' | 'created'
  asset_id?: number
}
export interface AssetImportResult {
  dry_run: boolean
  batch_id?: string
  total: number
  valid: number
  duplicate: number
  invalid: number
  success: number
  skipped: number
  failed: number
  rows: AssetImportRow[]
}

type Client = {
  defaults?: { baseURL?: string }
  post(url: string, data: unknown, config?: { signal?: AbortSignal }): Promise<unknown>
}
function client(): Client {
  const exports = existingHTTP as unknown as Record<string, unknown>
  for (const name of ['http', 'default', 'apiClient', 'request', 'api']) {
    const value = exports[name] as Partial<Client> | undefined
    if (value && typeof value.post === 'function') return value as Client
  }
  throw new Error('未找到现有 HTTP 客户端')
}
function endpoint(http: Client, path: string): string {
  const base = (http.defaults?.baseURL ?? '').replace(/\/+$/, '')
  if (base.endsWith('/api/v1')) return path
  if (base.endsWith('/api')) return '/v1' + path
  return '/api/v1' + path
}
function unwrap<T>(value: unknown): T {
  if (typeof value !== 'object' || value === null) throw new Error('接口响应无效')
  const obj = value as Record<string, unknown>
  if (typeof obj.status === 'number' && 'data' in obj) return unwrap<T>(obj.data)
  if (typeof obj.code === 'number') {
    if (obj.code !== 0) throw new Error(typeof obj.message === 'string' ? obj.message : '操作失败')
    if (!('data' in obj) || obj.data === null) throw new Error('接口返回数据为空')
    return obj.data as T
  }
  return value as T
}
async function post<T>(path: string, data: unknown, signal?: AbortSignal): Promise<T> {
  const http = client()
  return unwrap<T>(await http.post(endpoint(http, path), data, { signal }))
}
export function setDefaultHardeningPolicy(id: number): Promise<PolicyDefaultResult> {
  return post('/hardening/policies/' + encodeURIComponent(String(id)) + '/set-default', {})
}
export function latestHardeningJobs(ids: number[], signal?: AbortSignal): Promise<LatestHardeningResponse> {
  const unique = Array.from(new Set(ids))
  if (unique.length === 0) return Promise.resolve({ items: [] })
  if (unique.length > 500 || unique.some(id => !Number.isSafeInteger(id) || id <= 0)) {
    return Promise.reject(new Error('资产 ID 无效或超过 500 条限制'))
  }
  return post('/hardening/jobs/latest-batch', { asset_ids: unique }, signal)
}
export function batchImportAssets(request: AssetImportRequest, signal?: AbortSignal): Promise<AssetImportResult> {
  return post('/assets/batch-import', request, signal)
}
export function normalizeConfirmReceipt(value: string): string {
  const token = value.trim().replace(/^SKYHARDEN_CONFIRM_TOKEN=/, '')
  if (!/^[A-Za-z0-9_-]{42}[AEIMQUYcgkosw048]$/.test(token)) {
    throw new Error('请输入 PowerShell 确认操作输出的完整回执码')
  }
  return token
}
export function manualConfirmPayload<T extends object>(existing: T, receipt: string): Omit<T, 'device_confirmed'> & { confirm_token: string } {
  const payload = Object.assign({}, existing) as T & { device_confirmed?: unknown; confirm_token?: string }
  delete payload.device_confirmed
  return Object.assign(payload, { confirm_token: normalizeConfirmReceipt(receipt) })
}
