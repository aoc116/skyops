import {
  apiDelete,
  apiGet,
  apiPost,
  apiPut
} from './http'

export type HardeningOS = 'linux' | 'windows'

export type HardeningStatus =
  | 'pending'
  | 'staging'
  | 'verifying'
  | 'confirmed'
  | 'rolled_back'
  | 'failed'

export type HardeningPolicyScope = 'global' | 'group'

export type WindowsDeliveryMode = 'ssh' | 'manual'

export interface HardeningPolicy {
  id: number
  name: string
  scope: HardeningPolicyScope
  group_name: string
  description: string
  enabled: boolean
  is_default?: boolean
  default_ssh_port: number
  default_rdp_port: number
  allowed_cidrs: string[]
  repair_ssh_login: boolean
  change_password: boolean
  password_length: number
  password_require_upper: boolean
  password_require_lower: boolean
  password_require_digit: boolean
  password_require_symbol: boolean
  watchdog_timeout_seconds: number
  created_by?: number
  updated_by?: number
  created_at: string
  updated_at: string
}

export interface HardeningPolicyRequest {
  name: string
  scope: HardeningPolicyScope
  group_name: string
  description: string
  enabled: boolean
  default_ssh_port: number
  default_rdp_port: number
  allowed_cidrs: string[]
  repair_ssh_login: boolean
  change_password: boolean
  password_length: number
  password_require_upper: boolean
  password_require_lower: boolean
  password_require_digit: boolean
  password_require_symbol: boolean
  watchdog_timeout_seconds: number
}

export interface HardeningStepLog {
  step: string
  status: 'success' | 'failed' | 'warning' | 'running'
  message: string
  timestamp: string
  duration_ms?: number
}

export interface HardeningJob {
  id: number
  job_uuid: string
  asset_id: number
  os_type: HardeningOS
  mode: string
  status: HardeningStatus
  original_port: number
  target_port: number
  allowed_cidrs: string[]
  policy_id?: number | null
  repair_ssh_login: boolean
  change_password: boolean
  password_changed: boolean
  credential_synced: boolean
  asset_port_synced: boolean
  rollback_available: boolean
  watchdog_timeout_seconds: number
  error_message: string
  step_logs: HardeningStepLog[]
  operator_id: number
  started_at?: string | null
  confirmed_at?: string | null
  rolled_back_at?: string | null
  finished_at?: string | null
  created_at: string
  updated_at: string
}

export interface HardeningJobList {
  items: HardeningJob[]
  total: number
  page: number
  page_size: number
}

export interface ExecuteHardeningRequest {
  policy_id?: number
  os_type: HardeningOS
  mode?: string
  target_port: number
  allowed_cidrs: string[]
  repair_ssh_login?: boolean
  confirm_repair_ssh_login?: boolean
  change_password: boolean
  generate_password: boolean
  password?: string
  password_length: number
  username?: string
  watchdog_timeout_seconds: number
  platform_source_ip?: string
  delivery_mode?: WindowsDeliveryMode
}

export interface WindowsScriptRequest {
  policy_id?: number
  target_port: number
  allowed_cidrs: string[]
  username: string
  change_password: boolean
  watchdog_timeout_seconds: number
  platform_source_ip: string
}

export interface WindowsScriptResponse {
  job_id: number
  script: string
  script_hash: string
  target_port: number
  watchdog_seconds: number
  expires_at: string
  instructions: string
  confirm_token_expires_at?: string | null
}

export interface VerifyConfirmRequest {
  new_password?: string
  password_changed: boolean
  device_confirmed?: boolean
  confirm_token?: string
}

export interface HardeningPageQuery {
  page?: number
  page_size?: number
}

function positiveID(value: number, label: string): number {
  if (!Number.isSafeInteger(value) || value <= 0) {
    throw new Error(`${label}不正确`)
  }

  return value
}

function normalizeCIDRs(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map(item => String(item))
  }

  if (typeof value === 'string' && value.trim()) {
    try {
      const parsed = JSON.parse(value) as unknown
      if (Array.isArray(parsed)) {
        return parsed.map(item => String(item))
      }
    } catch {
      return []
    }
  }

  return []
}

function normalizePolicyRecord(policy: HardeningPolicy): HardeningPolicy {
  return {
    ...policy,
    allowed_cidrs: normalizeCIDRs(policy.allowed_cidrs)
  }
}

function normalizeJob(job: HardeningJob): HardeningJob {
  return {
    ...job,
    allowed_cidrs: normalizeCIDRs(job.allowed_cidrs),
    step_logs: Array.isArray(job.step_logs) ? job.step_logs : []
  }
}

function normalizePolicy(
  policy: HardeningPolicyRequest
): HardeningPolicyRequest {
  const allowed = [...new Set(
    policy.allowed_cidrs
      .map(item => item.trim())
      .filter(Boolean)
  )]

  if (policy.scope === 'global') {
    policy.group_name = ''
  }

  if (policy.scope === 'group' && !policy.group_name.trim()) {
    throw new Error('分组策略必须指定分组名称')
  }

  if (
    !Number.isInteger(policy.default_ssh_port) ||
    policy.default_ssh_port < 1024 ||
    policy.default_ssh_port > 65535
  ) {
    throw new Error('SSH 端口必须在 1024-65535 之间')
  }

  if (
    !Number.isInteger(policy.default_rdp_port) ||
    policy.default_rdp_port < 1024 ||
    policy.default_rdp_port > 65535
  ) {
    throw new Error('RDP 端口必须在 1024-65535 之间')
  }

  if (
    !Number.isInteger(policy.password_length) ||
    policy.password_length < 16 ||
    policy.password_length > 128
  ) {
    throw new Error('密码长度必须在 16-128 之间')
  }

  if (
    !Number.isInteger(policy.watchdog_timeout_seconds) ||
    policy.watchdog_timeout_seconds < 60 ||
    policy.watchdog_timeout_seconds > 900
  ) {
    throw new Error('回滚时间必须在 60-900 秒之间')
  }

  return {
    ...policy,
    name: policy.name.trim(),
    group_name: policy.group_name.trim(),
    allowed_cidrs: allowed
  }
}

export const hardeningAPI = {
  policies: {
    async list(): Promise<HardeningPolicy[]> {
      const result = await apiGet<HardeningPolicy[]>('/hardening/policies')
      return (result || []).map(normalizePolicyRecord)
    },

    async create(
      request: HardeningPolicyRequest
    ): Promise<HardeningPolicy> {
      const result = await apiPost<HardeningPolicy>(
        '/hardening/policies',
        normalizePolicy(request)
      )
      return normalizePolicyRecord(result)
    },

    async update(
      id: number,
      request: HardeningPolicyRequest
    ): Promise<HardeningPolicy> {
      const result = await apiPut<HardeningPolicy>(
        `/hardening/policies/${positiveID(id, '策略 ID')}`,
        normalizePolicy(request)
      )
      return normalizePolicyRecord(result)
    },

    delete(id: number): Promise<{ success: boolean }> {
      return apiDelete<{ success: boolean }>(
        `/hardening/policies/${positiveID(id, '策略 ID')}`
      )
    }
  },

  async execute(
    assetID: number,
    request: ExecuteHardeningRequest
  ): Promise<HardeningJob> {
    const result = await apiPost<HardeningJob>(
      `/assets/${positiveID(assetID, '资产 ID')}/hardening/execute`,
      request
    )
    return normalizeJob(result)
  },

  generateWindowsScript(
    assetID: number,
    request: WindowsScriptRequest
  ): Promise<WindowsScriptResponse> {
    return apiPost<WindowsScriptResponse>(
      `/assets/${positiveID(assetID, '资产 ID')}/hardening/windows-script`,
      request
    )
  },

  async verifyConfirm(
    jobID: number,
    request: VerifyConfirmRequest
  ): Promise<HardeningJob> {
    const result = await apiPost<HardeningJob>(
      `/hardening/jobs/${positiveID(jobID, '任务 ID')}/verify-confirm`,
      request
    )
    return normalizeJob(result)
  },

  async rollback(
    jobID: number
  ): Promise<HardeningJob> {
    const result = await apiPost<HardeningJob>(
      `/hardening/jobs/${positiveID(jobID, '任务 ID')}/rollback`
    )
    return normalizeJob(result)
  },

  async jobs(
    assetID: number,
    query: HardeningPageQuery = {}
  ): Promise<HardeningJobList> {
    const params = new URLSearchParams()

    params.set('page', String(query.page ?? 1))
    params.set('page_size', String(query.page_size ?? 20))

    const result = await apiGet<HardeningJobList>(
      `/assets/${positiveID(assetID, '资产 ID')}/hardening/jobs?${params.toString()}`
    )

    return {
      ...result,
      items: (result.items || []).map(normalizeJob)
    }
  }
}

export function hardeningStatusLabel(
  status: HardeningStatus
): string {
  const labels: Record<HardeningStatus, string> = {
    pending: '等待执行',
    staging: '正在部署',
    verifying: '等待验证',
    confirmed: '已确认',
    rolled_back: '已回滚',
    failed: '执行失败'
  }

  return labels[status]
}

export function hardeningStatusType(
  status: HardeningStatus
): 'info' | 'warning' | 'success' | 'danger' {
  if (status === 'confirmed') return 'success'

  if (status === 'staging' || status === 'verifying') {
    return 'warning'
  }

  if (status === 'failed') return 'danger'

  return 'info'
}

export function isHardeningFinished(
  status: HardeningStatus
): boolean {
  return [
    'confirmed',
    'rolled_back',
    'failed'
  ].includes(status)
}
