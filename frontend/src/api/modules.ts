import {
  apiDelete,
  apiDownload,
  apiGet,
  apiPost,
  apiPut,
  apiUpload,
  type TokenPair
} from './http'

export interface PageResult<T> {
  items: T[]
  total: number
  page?: number
  page_size?: number
}

export interface SecondaryPasswordRequest {
  current_login_password: string
  current_secondary_password?: string
  new_secondary_password: string
}

export interface RevealedCredential {
  id: number
  name: string
  credential_type: string
  username: string
  secret: string
  revealed_at: string
}

export interface UserInfo {
  secondary_password_configured?: boolean
  id: number
  username: string
  email: string
  nickname?: string
  status: number
  is_superuser: boolean
  roles: string[]
  permissions: string[]
  created_at?: string
}

export interface LoginRequest {
  username: string
  password: string
}

export interface LoginResponse extends Partial<TokenPair> {
  access_token?: string
  refresh_token?: string
  user?: UserInfo
  tokens?: TokenPair
  mfa_required?: boolean
  mfa_token?: string
}

export interface ChangePasswordRequest {
  old_password: string
  new_password: string
}

export interface Asset {
  id: number
  name: string
  code: string
  type: string
  provider: string
  host: string
  port?: number
  description?: string
  metadata: Record<string, unknown>
  tags: string[]
  credential_id: number | null
  credential_configured?: boolean
  status: number
  last_health_status?: string
  last_metrics?: import('./assets').AssetLinuxMetrics | null
  last_metrics_at?: string | null
  metrics_error?: string
  group_id?: number | null
  group_name?: string
  created_at?: string
  updated_at?: string
}

export interface AssetQuery {
  page?: number
  page_size?: number
  type?: string
  group?: string
  env?: string
  tag?: string
  keyword?: string
  provider?: string
  status?: number
  group_id?: number | 'ungrouped'
}

export interface AssetInput {
  name: string
  code: string
  type: string
  provider?: string
  host: string
  port?: number
  description?: string
  metadata?: Record<string, unknown>
  tags?: string[]
  status?: number
  group_id?: number | null
}

export interface AssetTestResult {
  asset_id: number
  success: boolean
  status: string
  mode: string
  address: string
  latency_ms: number
  message: string
}

export interface AssetHealth {
  status: string
  last_health_status?: string
  checked_at?: string
}

export interface CredentialMetadata {
  id: number
  name: string
  credential_type: string
  username: string
  asset_id?: number | null
  status: number
  secret_configured: boolean
  created_at: string
  updated_at: string
  last_used_at?: string
}

export interface CredentialInput {
  name: string
  credential_type: string
  username?: string
  secret: string
  asset_id?: number | null
}

export type CredentialUpdate = CredentialInput

export interface CredentialBinding {
  credential_id: number | null
}

export interface ExecResult {
  asset_id: number
  exit_code: number
  stdout: string
  stderr: string
  duration: number
}

export interface TerminalTicket {
  ticket: string
  expires_at: string
  asset_id: number
}

export interface SFTPEntry {
  name: string
  path: string
  size: number
  is_dir: boolean
  mode: string
  mod_time: string
}

export interface SFTPList {
  path: string
  items: SFTPEntry[]
  total: number
}

export interface SFTPText {
  path: string
  content: string
  size: number
  updated_at: string
}

export interface SFTPUploadResult {
  path: string
  name: string
  size: number
  uploaded: boolean
}

export interface PanelInfo {
  asset_id: number
  provider: string
  info: {
    name: string
    version: string
    hostname: string
    os: string
    architecture: string
  }
}

export interface PanelHealth {
  asset_id: number
  provider: string
  health: {
    online: boolean
    latency: number
    message: string
    checked_at: string
  }
}

export interface PanelSite {
  id: string
  name: string
  domains: string[]
  root_path: string
  status: string
  php_version: string
  created_at?: string
}

export interface PanelCertificate {
  id: string
  domains: string[]
  issuer: string
  status: string
  expires_at?: string
}

export interface PanelService {
  name: string
  status: string
  version: string
}

export interface PanelContainer {
  id: string
  name: string
  image: string
  status: string
  running: boolean
}

export interface PanelCapabilities {
  system_info: boolean
  health_check: boolean
  list_sites: boolean
  create_site: boolean
  delete_site: boolean
  list_certificates: boolean
  list_services: boolean
  restart_service: boolean
  list_containers: boolean
  container_action: boolean
}

export interface PanelSiteInput {
  name: string
  domains: string[]
  root_path: string
  php_version?: string
  port?: number
  type?: string
  remark?: string
}

export interface CDNHealth {
  asset_id: number
  provider: string
  health: {
    online: boolean
    status: string
    version?: string
    message: string
    latency_ms: number
    checked_at: string
  }
}

export interface CDNNode {
  id: string
  name: string
  address: string
  ip: string
  region: string
  group: string
  status: string
  online: boolean
  version: string
  cpu_usage: number
  memory_usage: number
  bandwidth: number
  last_seen_at?: string
}

export interface CDNOrigin {
  address: string
  protocol: string
  port: number
  weight: number
  enabled: boolean
}

export interface CDNDomain {
  id: string
  domain: string
  status: string
  https: boolean
  cache_status: string
  origin: CDNOrigin
  origins?: CDNOrigin[]
  node_group: string
  remark: string
  created_at: string
  updated_at: string
}

export interface CDNCertificate {
  id: string
  domains: string[]
  issuer: string
  status: string
  not_before?: string
  expires_at?: string
  auto_renew: boolean
}

export interface CDNProtection {
  enabled: boolean
  waf_enabled: boolean
  cc_enabled: boolean
  rate_limit: number
  challenge_mode: string
  settings: Record<string, unknown>
}

export interface CDNCapabilities {
  health: boolean
  list_nodes: boolean
  list_domains: boolean
  create_domain: boolean
  update_domain: boolean
  delete_domain: boolean
  purge_cache: boolean
  preheat_cache: boolean
  list_certificates: boolean
  get_protection: boolean
  update_protection: boolean
}

export interface CacheRequest {
  domains?: string[]
  urls?: string[]
  all?: boolean
}

export interface CacheResult {
  result: {
    accepted: number
    failed: number
    job_id?: string
    message: string
    items?: string[]
  }
}

export interface AuditLog {
  id: number
  user_id?: number
  username?: string
  action: string
  resource_type: string
  resource_id: string
  request_method: string
  request_path: string
  result: string
  ip_address?: string
  created_at: string
}

export interface AuditQuery {
  page?: number
  page_size?: number
  username?: string
  action?: string
  resource_type?: string
  result?: string
  start_time?: string
  end_time?: string
}

export interface ActionResult {
  success: boolean
  message: string
}

function queryParams<T extends object>(value: T): string {
  const params = new URLSearchParams()

  for (const [key, item] of Object.entries(value)) {
    if (item !== undefined && item !== null && item !== '') {
      params.set(key, String(item))
    }
  }

  return params.toString()
}

function assetPath(id: number): string {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('无效的资产 ID')
  }

  return `/assets/${id}`
}

function remotePath(id: number): string {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('无效的资产 ID')
  }

  return `/remote/${id}`
}

function panelPath(id: number): string {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('无效的资产 ID')
  }

  return `/panels/${id}`
}

function cdnPath(id: number): string {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('无效的资产 ID')
  }

  return `/cdn/${id}`
}

export const authAPI = {
  updateSecondaryPassword(data: SecondaryPasswordRequest) {
    return apiPut<{ secondary_password_configured: boolean }>('/auth/secondary-password', data)
  },

  login(data: LoginRequest) {
    return apiPost<LoginResponse>('/auth/login', data, {
      skipAuth: true,
      skipRefresh: true
    })
  },

  verifyMFA(mfaToken: string, code: string) {
    return apiPost<LoginResponse>('/auth/mfa/verify', {
      mfa_token: mfaToken,
      code
    }, {
      skipAuth: true,
      skipRefresh: true
    })
  },

  logout() {
    return apiPost<void>('/auth/logout', {
      refresh_token: ''
    })
  },

  refresh(refreshToken: string) {
    return apiPost<TokenPair>(
      '/auth/refresh',
      { refresh_token: refreshToken },
      {
        skipAuth: true,
        skipRefresh: true,
        skipErrorMessage: true
      }
    )
  },

  me() {
    return apiGet<UserInfo>('/auth/me')
  },

  changePassword(data: ChangePasswordRequest) {
    return apiPut<void>('/auth/password', data)
  }
}

type ListData<T> = T[] | PageResult<T> | {
  items: T[]
  pagination: { page: number; page_size: number; total: number }
}

function normalizePage<T>(data: ListData<T>): PageResult<T> {
  if (Array.isArray(data)) return { items: data, total: data.length }
  if (!data || !Array.isArray(data.items)) {
    throw new Error('列表响应格式异常，请检查接口版本')
  }
  const meta = 'pagination' in data ? data.pagination : data
  if (!meta || !Number.isSafeInteger(meta.total) || meta.total < 0) {
    throw new Error('列表分页信息异常，请刷新后重试')
  }
  return { items: data.items, total: meta.total, page: meta.page, page_size: meta.page_size }
}

async function getPage<T>(url: string): Promise<PageResult<T>> {
  return normalizePage(await apiGet<ListData<T>>(url))
}

export const assetsAPI = {
  list(query: AssetQuery = {}) {
    return getPage<Asset>(
      `/assets?${queryParams(query)}`
    )
  },

  get(id: number) {
    return apiGet<Asset>(assetPath(id))
  },

  create(data: AssetInput) {
    return apiPost<Asset>('/assets', data)
  },

  update(id: number, data: Partial<AssetInput>) {
    return apiPut<Asset>(assetPath(id), data)
  },

  delete(id: number) {
    return apiDelete<ActionResult>(assetPath(id))
  },

  test(id: number, mode = 'tcp') {
    return apiPost<AssetTestResult>(
      `${assetPath(id)}/test`,
      { mode }
    )
  },

  health(id: number) {
    return apiGet<AssetHealth>(`${assetPath(id)}/health`)
  },

  credentials(id: number) {
    return apiGet<Omit<CredentialMetadata, 'secret_configured'> & { configured: boolean }>(
      `${assetPath(id)}/credentials`
    )
  },

  bindCredential(id: number, credentialID: number | null) {
    return apiPut<CredentialBinding & { bound: boolean }>(
      `${assetPath(id)}/credentials`,
      { credential_id: credentialID }
    )
  }
}

export const credentialsAPI = {
  reveal(id: number, secondaryPassword: string, signal?: AbortSignal) {
    return apiPost<RevealedCredential>(`/credentials/${id}/reveal`,
      { secondary_password: secondaryPassword }, { signal })
  },

  async list(): Promise<CredentialMetadata[]> {
    const pageSize = 100
    const records = new Map<number, CredentialMetadata>()
    for (let page = 1; ; page++) {
      const data = await apiGet<ListData<CredentialMetadata>>(
        `/credentials?${queryParams({ page, page_size: pageSize })}`
      )
      if (Array.isArray(data)) return data
      const result = normalizePage(data)
      const size = result.page_size ?? pageSize
      if ((result.page != null && result.page !== page) ||
          !Number.isSafeInteger(size) || size < 1) {
        throw new Error('凭证分页信息异常，请刷新后重试')
      }
      const before = records.size
      for (const item of result.items) records.set(item.id, item)
      if (!result.items.length) break
      if (records.size === before) {
        throw new Error('凭证列表返回了重复页面，请刷新后重试')
      }
      // Older servers report the visible count of just this page.
      // A full page may therefore have a successor even when total === size.
      if (page * size >= result.total &&
          (result.items.length < size || result.total > size)) break
    }
    return Array.from(records.values())
  },

  get(id: number) {
    return apiGet<CredentialMetadata>(`/credentials/${id}`)
  },

  create(data: CredentialInput) {
    return apiPost<CredentialMetadata>('/credentials', data)
  },

  update(id: number, data: CredentialUpdate) {
    return apiPut<CredentialMetadata>(`/credentials/${id}`, data)
  },

  delete(id: number) {
    return apiDelete<{ deleted: boolean }>(`/credentials/${id}`)
  }
}

export const remoteAPI = {
  exec(assetID: number, command: string, timeout = 30) {
    return apiPost<ExecResult>(
      `${remotePath(assetID)}/exec`,
      { command, timeout }
    )
  },

  createTerminalTicket(assetID: number, rows = 24, cols = 80) {
    return apiPost<TerminalTicket>(
      `${remotePath(assetID)}/terminal/ticket`,
      { rows, cols }
    )
  }
}

export const sftpAPI = {
  list(assetID: number, path = '/') {
    return apiGet<SFTPList>(
      `${remotePath(assetID)}/files?${queryParams({ path })}`
    )
  },

  download(assetID: number, path: string) {
    return apiDownload(
      `${remotePath(assetID)}/files/download`,
      { path }
    )
  },

  upload(
    assetID: number,
    path: string,
    file: File,
    progress?: (value: number) => void
  ) {
    const form = new FormData()
    form.append('path', path)
    form.append('file', file)

    return apiUpload<SFTPUploadResult>(
      `${remotePath(assetID)}/files/upload`,
      form,
      progress
    )
  },

  readText(assetID: number, path: string) {
    return apiGet<SFTPText>(
      `${remotePath(assetID)}/files/content?${queryParams({ path })}`
    )
  },

  writeText(assetID: number, path: string, content: string) {
    return apiPut<ActionResult>(
      `${remotePath(assetID)}/files/content`,
      { path, content }
    )
  },

  mkdir(assetID: number, path: string) {
    return apiPost<ActionResult>(
      `${remotePath(assetID)}/files/mkdir`,
      { path }
    )
  },

  rename(assetID: number, oldPath: string, newPath: string) {
    return apiPost<ActionResult>(
      `${remotePath(assetID)}/files/rename`,
      { old_path: oldPath, new_path: newPath }
    )
  },

  delete(assetID: number, path: string) {
    return apiDelete<ActionResult>(
      `${remotePath(assetID)}/files?${queryParams({ path })}`
    )
  }
}

export const panelsAPI = {
  info(id: number) {
    return apiGet<PanelInfo>(`${panelPath(id)}/info`)
  },

  health(id: number) {
    return apiGet<PanelHealth>(`${panelPath(id)}/health`)
  },

  sites(id: number) {
    return apiGet<PageResult<PanelSite> | PanelSite[]>(
      `${panelPath(id)}/sites`
    )
  },

  createSite(id: number, data: PanelSiteInput) {
    return apiPost<ActionResult>(`${panelPath(id)}/sites`, data)
  },

  deleteSite(id: number, siteID: string) {
    return apiDelete<ActionResult>(
      `${panelPath(id)}/sites/${encodeURIComponent(siteID)}`
    )
  },

  certs(id: number) {
    return apiGet<PageResult<PanelCertificate> | PanelCertificate[]>(
      `${panelPath(id)}/certs`
    )
  },

  services(id: number) {
    return apiGet<PageResult<PanelService> | PanelService[]>(
      `${panelPath(id)}/services`
    )
  },

  restartService(id: number, name: string) {
    return apiPost<ActionResult>(
      `${panelPath(id)}/services/${encodeURIComponent(name)}/restart`
    )
  },

  containers(id: number) {
    return apiGet<PageResult<PanelContainer> | PanelContainer[]>(
      `${panelPath(id)}/containers`
    )
  },

  containerAction(
    id: number,
    containerID: string,
    action: 'start' | 'stop' | 'restart'
  ) {
    return apiPost<ActionResult>(
      `${panelPath(id)}/containers/${encodeURIComponent(containerID)}/${action}`
    )
  },

  capabilities(id: number) {
    return apiGet<{
      asset_id: number
      provider: string
      capabilities: PanelCapabilities
    }>(`${panelPath(id)}/capabilities`)
  }
}

export const cdnAPI = {
  health(id: number) {
    return apiGet<CDNHealth>(`${cdnPath(id)}/health`)
  },

  capabilities(id: number) {
    return apiGet<{
      asset_id: number
      provider: string
      capabilities: CDNCapabilities
    }>(`${cdnPath(id)}/capabilities`)
  },

  nodes(id: number) {
    return apiGet<PageResult<CDNNode> | CDNNode[]>(
      `${cdnPath(id)}/nodes`
    )
  },

  domains(id: number) {
    return apiGet<PageResult<CDNDomain> | CDNDomain[]>(
      `${cdnPath(id)}/domains`
    )
  },

  createDomain(id: number, data: {
    domain: string
    origins: CDNOrigin[]
    https: boolean
    node_group?: string
    cache_status?: string
    remark?: string
  }) {
    return apiPost<ActionResult>(`${cdnPath(id)}/domains`, data)
  },

  updateDomain(
    id: number,
    domainID: string,
    data: Partial<{
      origins: CDNOrigin[]
      https: boolean
      node_group: string
      cache_status: string
      remark: string
    }>
  ) {
    return apiPut<ActionResult>(
      `${cdnPath(id)}/domains/${encodeURIComponent(domainID)}`,
      data
    )
  },

  deleteDomain(id: number, domainID: string) {
    return apiDelete<ActionResult>(
      `${cdnPath(id)}/domains/${encodeURIComponent(domainID)}`
    )
  },

  purge(id: number, data: CacheRequest) {
    return apiPost<CacheResult>(`${cdnPath(id)}/cache/purge`, data)
  },

  preheat(id: number, data: CacheRequest) {
    return apiPost<CacheResult>(`${cdnPath(id)}/cache/preheat`, data)
  },

  certs(id: number) {
    return apiGet<PageResult<CDNCertificate> | CDNCertificate[]>(
      `${cdnPath(id)}/certs`
    )
  },

  protection(id: number) {
    return apiGet<{ protection: CDNProtection }>(
      `${cdnPath(id)}/protection`
    )
  },

  updateProtection(id: number, data: CDNProtection) {
    return apiPut<ActionResult>(
      `${cdnPath(id)}/protection`,
      data
    )
  }
}

export const auditAPI = {
  list(query: AuditQuery = {}) {
    return getPage<AuditLog>(
      `/audit/logs?${queryParams(query)}`
    )
  }
}
