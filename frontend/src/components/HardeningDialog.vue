<template>
  <el-dialog
    v-model="visible"
    title="首次连接安全加固"
    width="820px"
    top="4vh"
    destroy-on-close
    :show-close="!executing"
    :close-on-click-modal="!executing"
    :close-on-press-escape="!executing"
    append-to-body
    @closed="cleanup"
  >
    <div class="hardening-dialog">
      <div class="device-header">
        <div class="device-icon" :class="osType">
          <el-icon :size="25">
            <Monitor v-if="osType === 'windows'" />
            <Platform v-else />
          </el-icon>
        </div>

        <div class="device-info">
          <strong>{{ asset.name }}</strong>
          <span>
            {{ asset.host }} ·
            {{ osType === 'windows' ? 'Windows / RDP' : 'Linux / SSH' }}
          </span>
        </div>

        <el-tag :type="jobStatusType">
          {{ job ? hardeningStatusLabel(job.status) : '等待配置' }}
        </el-tag>
      </div>

      <el-tabs v-model="activeTab">
        <el-tab-pane label="安全加固配置" name="config">
          <el-form
            ref="formRef"
            :model="form"
            :disabled="loadingPolicy || executing"
            :rules="rules"
            label-width="125px"
          >
            <el-form-item label="策略模板">
              <el-select
                v-model="form.policy_id"
                clearable
                filterable
                class="w-full"
                placeholder="选择全局或分组策略"
                @change="applyPolicy"
              >
                <el-option
                  v-for="policy in applicablePolicies"
                  :key="policy.id"
                  :label="`${policy.name} · ${policy.scope === 'global' ? '全局' : policy.group_name}`"
                  :value="policy.id"
                />
              </el-select>
            </el-form-item>

            <el-alert
              v-if="selectedPolicy"
              type="success"
              :closable="false"
              title="已加载策略模板"
              :description="`SSH ${selectedPolicy.default_ssh_port} / RDP ${selectedPolicy.default_rdp_port} · 看门狗 ${selectedPolicy.watchdog_timeout_seconds} 秒`"
              class="policy-alert"
            />

            <el-divider content-position="left">
              固定远程端口
            </el-divider>

            <el-form-item
              :label="osType === 'windows' ? '固定 RDP 端口' : '固定 SSH 端口'"
              prop="target_port"
            >
              <el-input-number
                v-model="form.target_port"
                :min="1024"
                :max="65535"
                class="port-input"
              />

              <span class="field-hint">
                当前端口：{{ asset.port || (osType === 'windows' ? 3389 : 22) }}
              </span>
            </el-form-item>

            <el-divider content-position="left">
              来源 IP 白名单
            </el-divider>

            <el-form-item label="允许的 CIDR">
              <div class="cidr-area">
                <div class="cidr-add">
                  <el-input
                    v-model="cidrInput"
                    placeholder="192.0.2.0/24 或 2001:db8::/32"
                    @keyup.enter="addCIDR"
                  />

                  <el-button @click="addCIDR">
                    添加
                  </el-button>
                </div>

                <div class="cidr-list">
                  <el-tag
                    v-for="cidr in form.allowed_cidrs"
                    :key="cidr"
                    closable
                    @close="removeCIDR(cidr)"
                  >
                    {{ cidr }}
                  </el-tag>
                </div>

                <small>
                  必须包含平台实际连接来源 IP。支持 IPv4 和 IPv6。
                </small>
              </div>
            </el-form-item>

            <el-divider content-position="left">
              登录与密码策略
            </el-divider>

            <el-form-item
              v-if="osType === 'linux'"
              label="修复 SSH 登录"
            >
              <el-switch
                v-model="form.repair_ssh_login"
                active-text="开启"
                inactive-text="关闭"
              />
              <span class="field-hint">
                关闭时保留现有 SSH 登录配置
              </span>
            </el-form-item>

            <el-form-item
              v-if="osType === 'linux' && form.repair_ssh_login"
              label="风险确认"
              required
            >
              <div class="repair-confirm">
                <el-alert
                  type="warning"
                  show-icon
                  :closable="false"
                  title="允许 root 使用密码登录会增加暴力破解风险"
                  description="请先核对来源白名单，并确保有可用的控制台恢复通道。仅修改端口时请关闭此开关。"
                />
                <el-checkbox v-model="form.confirm_repair_ssh_login">
                  我已确认将修改 sshd_config，开启
                  <code>PermitRootLogin yes</code> 与
                  <code>PasswordAuthentication yes</code>
                </el-checkbox>
              </div>
            </el-form-item>

            <el-form-item label="修改登录密码">
              <el-switch
                v-model="form.change_password"
                active-text="修改"
                inactive-text="保留"
                :disabled="osType === 'windows' && form.delivery_mode === 'manual'"
              />
            </el-form-item>

            <el-alert
              v-if="osType === 'windows' && form.delivery_mode === 'manual'"
              type="info"
              :closable="false"
              title="手动脚本不携带新密码"
              description="请先在 Windows 设备上修改登录密码，再把新密码同步到凭证保险库。密码修改不会随 RDP 端口回滚。"
              class="policy-alert"
            />

            <template v-if="form.change_password">
              <el-form-item label="生成强密码">
                <el-switch v-model="form.generate_password" />
              </el-form-item>

              <el-form-item
                v-if="!form.generate_password"
                label="新密码"
                prop="password"
              >
                <el-input
                  v-model="form.password"
                  type="password"
                  show-password
                  autocomplete="new-password"
                  placeholder="输入新密码"
                />
              </el-form-item>

              <el-form-item
                v-if="form.generate_password"
                label="自动生成长度"
              >
                <el-input-number
                  v-model="form.password_length"
                  :min="16"
                  :max="128"
                />
              </el-form-item>

              <el-form-item label="复杂度">
                <el-checkbox-group v-model="passwordRules">
                  <el-checkbox value="upper">大写字母</el-checkbox>
                  <el-checkbox value="lower">小写字母</el-checkbox>
                  <el-checkbox value="digit">数字</el-checkbox>
                  <el-checkbox value="symbol">特殊符号</el-checkbox>
                </el-checkbox-group>
              </el-form-item>

              <el-alert
                type="warning"
                :closable="false"
                title="密码修改注意事项"
                description="密码修改不会随 SSH / RDP 端口配置回滚。确认后平台会尝试同步凭证保险库。"
              />
            </template>

            <template v-if="osType === 'windows'">
              <el-divider content-position="left">
                Windows 执行方式
              </el-divider>

              <el-form-item label="交付方式">
                <el-radio-group
                  v-model="form.delivery_mode"
                  @change="handleDeliveryModeChange"
                >
                  <el-radio value="ssh">
                    OpenSSH 自动执行
                  </el-radio>

                  <el-radio value="manual">
                    手动 PowerShell 脚本
                  </el-radio>
                </el-radio-group>
              </el-form-item>

              <el-form-item label="Windows 用户">
                <el-input
                  v-model="form.username"
                  placeholder="Administrator"
                />
              </el-form-item>

              <el-form-item
                v-if="form.delivery_mode === 'manual'"
                label="平台来源 IP"
              >
                <el-input
                  v-model="form.platform_source_ip"
                  placeholder="平台实际出口 IP"
                />
              </el-form-item>
            </template>

            <el-divider content-position="left">
              回滚保护
            </el-divider>

            <el-form-item label="看门狗超时">
              <el-input-number
                v-model="form.watchdog_timeout_seconds"
                :min="60"
                :max="900"
                :step="30"
              />

              <span class="field-hint">
                默认 240 秒
              </span>
            </el-form-item>
          </el-form>

          <el-alert
            type="warning"
            :closable="false"
            show-icon
            title="执行期间请勿关闭现有远程连接"
            description="设备会先保留原端口，再开放新端口。只有平台独立验证成功后才能确认新配置。无人确认时设备端会自动回滚。"
            class="execute-warning"
          />
        </el-tab-pane>

        <el-tab-pane label="任务执行进度" name="progress">
          <div v-if="job" class="job-progress">
            <div class="progress-summary">
              <div>
                <strong>{{ hardeningStatusLabel(job.status) }}</strong>
                <small>任务编号：#{{ job.id }}</small>
              </div>

              <el-tag :type="jobStatusType">
                {{ job.status }}
              </el-tag>
            </div>

            <div class="job-port-summary">
              <div>
                <small>原端口</small>
                <strong>{{ job.original_port }}</strong>
              </div>

              <el-icon><ArrowRight /></el-icon>

              <div>
                <small>目标端口</small>
                <strong>{{ job.target_port }}</strong>
              </div>
            </div>

            <div
              v-if="countdown > 0 && job.rollback_available"
              class="countdown-panel"
            >
              <el-icon><Timer /></el-icon>

              <div>
                <small>设备端自动回滚倒计时</small>
                <strong>{{ formatCountdown(countdown) }}</strong>
              </div>
            </div>

            <div class="job-steps">
              <div
                v-for="(step, index) in job.step_logs"
                :key="`${step.step}-${index}`"
                class="job-step"
              >
                <span
                  class="step-icon"
                  :class="step.status"
                >
                  <el-icon>
                    <CircleCheck v-if="step.status === 'success'" />
                    <CircleClose v-else-if="step.status === 'failed'" />
                    <Loading v-else-if="step.status === 'running'" />
                    <Warning v-else />
                  </el-icon>
                </span>

                <div>
                  <strong>{{ step.step }}</strong>
                  <p>{{ step.message }}</p>
                  <small>{{ formatDate(step.timestamp) }}</small>
                </div>
              </div>
            </div>

            <el-alert
              v-if="job.error_message"
              type="error"
              :closable="false"
              :title="job.error_message"
              class="job-error"
            />

            <div class="sync-status">
              <div>
                <span>资产端口同步</span>
                <el-tag :type="job.asset_port_synced ? 'success' : 'info'">
                  {{ job.asset_port_synced ? '已同步' : '未同步' }}
                </el-tag>
              </div>

              <div>
                <span>凭证保险库同步</span>
                <el-tag :type="job.credential_synced ? 'success' : 'info'">
                  {{ job.credential_synced ? '已同步' : '未同步' }}
                </el-tag>
              </div>
            </div>

            <div class="job-actions">
              <el-button
                v-if="job.status === 'verifying'"
                type="primary"
                :loading="verifying"
                @click="job.mode === 'rdp_manual' ? verifyManualWindows() : verifyConfirm()"
              >
                重新验证并确认
              </el-button>

              <el-button
                v-if="job.rollback_available"
                type="danger"
                plain
                :loading="rollingBack"
                @click="rollbackJob"
              >
                一键回滚
              </el-button>

              <el-button @click="refreshHistory">
                刷新状态
              </el-button>
            </div>
          </div>

          <el-empty
            v-else
            description="尚未创建加固任务"
          />
        </el-tab-pane>

        <el-tab-pane label="加固历史" name="history">
          <div class="history-toolbar">
            <strong>设备加固记录</strong>

            <el-button
              size="small"
              :icon="Refresh"
              @click="refreshHistory"
            >
              刷新
            </el-button>
          </div>

          <el-table
            v-loading="historyLoading"
            :data="history"
            row-key="id"
            size="small"
            empty-text="暂无加固历史"
          >
            <el-table-column
              prop="id"
              label="任务"
              width="70"
            />

            <el-table-column
              prop="target_port"
              label="目标端口"
              width="90"
            />

            <el-table-column label="状态" width="105">
              <template #default="{ row }">
                <el-tag
                  size="small"
                  :type="hardeningStatusType((row as HardeningJob).status)"
                >
                  {{ hardeningStatusLabel((row as HardeningJob).status) }}
                </el-tag>
              </template>
            </el-table-column>

            <el-table-column
              label="时间"
              min-width="130"
            >
              <template #default="{ row }">
                {{ formatDate((row as HardeningJob).created_at) }}
              </template>
            </el-table-column>

            <el-table-column label="详情" width="80">
              <template #default="{ row }">
                <el-button
                  link
                  type="primary"
                  @click="selectHistoryJob(row as HardeningJob)"
                >
                  查看
                </el-button>
              </template>
            </el-table-column>
          </el-table>
        </el-tab-pane>
      </el-tabs>

      <template v-if="scriptResult">
        <el-divider content-position="left">
          Windows 一次性 PowerShell 加固脚本
        </el-divider>

        <el-alert
          type="warning"
          :closable="false"
          title="请在当前 Windows RDP 会话内执行"
          description="保持原远程桌面连接，不要提前关闭原端口。新端口确认成功后才能取消设备端回滚任务。"
        />

        <div class="script-toolbar">
          <span>SHA256：{{ scriptResult.script_hash }}</span>

          <el-button
            type="primary"
            :icon="CopyDocument"
            @click="copyScript"
          >
            复制完整脚本
          </el-button>
        </div>

        <el-input
          :model-value="scriptResult.script"
          type="textarea"
          readonly
          :rows="8"
        />

        <HardeningConfirmReceipt
          v-model="batch15ConfirmReceipt"
          :expires-at="batch15ReceiptExpiresAt"
        />

        <div class="script-actions">
          <el-button
            type="primary"
            :loading="verifying"
            @click="verifyManualWindows"
          >
            我已执行脚本，验证新端口
          </el-button>

          <el-button
            type="danger"
            plain
            @click="rollbackJob"
          >
            触发回滚
          </el-button>
        </div>
      </template>
    </div>

    <template #footer>
      <div class="dialog-footer">
        <el-button :disabled="executing" @click="visible = false">
          关闭
        </el-button>

        <el-button
          v-if="activeTab === 'config' && !job"
          type="primary"
          :loading="executing"
          :disabled="loadingPolicy"
          @click="executeHardening"
        >
          开始安全加固
        </el-button>

        <el-button
          v-if="activeTab === 'config' && job && isFinished(job.status)"
          type="primary"
          @click="resetForNewJob"
        >
          重新加固
        </el-button>
      </div>
    </template>
  </el-dialog>
</template>

<script setup lang="ts">
import {
  computed,
  onBeforeUnmount,
  reactive,
  ref,
  watch
} from 'vue'
import {
  ElMessage,
  ElMessageBox,
  type FormInstance,
  type FormRules
} from 'element-plus'
import {
  Monitor,
  Platform,
  ArrowRight,
  Timer,
  CircleCheck,
  CircleClose,
  Loading,
  Warning,
  Refresh,
  CopyDocument
} from '@element-plus/icons-vue'

import {
  hardeningAPI,
  hardeningStatusLabel,
  hardeningStatusType,
  isHardeningFinished,
  type HardeningJob,
  type HardeningPolicy,
  type ExecuteHardeningRequest,
  type WindowsScriptResponse
} from '../api/hardening'

import { getErrorMessage } from '../api/http'
import { manualConfirmPayload } from '../api/batch15'
import HardeningConfirmReceipt from './HardeningConfirmReceipt.vue'

interface HardeningAsset {
  id: number
  name: string
  type: string
  host: string
  port?: number | null
  group_name?: string
  metadata?: Record<string, unknown>
}

const props = defineProps<{
  modelValue: boolean
  asset: HardeningAsset
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  completed: [job: HardeningJob]
}>()

const visible = computed({
  get: () => props.modelValue,
  set: value => emit('update:modelValue', value)
})

const osType = computed<'linux' | 'windows'>(() => {
  const type = props.asset.type.toLowerCase()
  const os = String(props.asset.metadata?.os || props.asset.metadata?.os_type || '').toLowerCase()

  return type.includes('windows') ||
    type.includes('rdp') ||
    os === 'windows'
    ? 'windows'
    : 'linux'
})

const activeTab = ref('config')

const formRef = ref<FormInstance>()

const policies = ref<HardeningPolicy[]>([])
const loadingPolicy = ref(false)
let dialogSession = 0
let lastAssetID: number | undefined
const history = ref<HardeningJob[]>([])

const historyLoading = ref(false)
const executing = ref(false)
const verifying = ref(false)
const rollingBack = ref(false)

const selectedPolicy = ref<HardeningPolicy>()

const job = ref<HardeningJob>()

const scriptResult = ref<WindowsScriptResponse>()
const batch15ConfirmReceipt = ref('')
const batch15ReceiptExpiresAt = ref<string | null>(null)

function clearBatch15Receipt(): void {
  batch15ConfirmReceipt.value = ''
  batch15ReceiptExpiresAt.value = null
}

const cidrInput = ref('')
const passwordRules = ref<string[]>([
  'upper',
  'lower',
  'digit',
  'symbol'
])

const countdown = ref(0)

let countdownTimer: ReturnType<typeof setInterval> | undefined

function initialForm() {
  return {
    policy_id: undefined as number | undefined,
    target_port: osType.value === 'windows' ? 3390 : 2222,
    allowed_cidrs: [] as string[],
    repair_ssh_login: false,
    confirm_repair_ssh_login: false,
    change_password: false,
    generate_password: true,
    password: '',
    password_length: 24,
    username: 'Administrator',
    delivery_mode: 'manual' as 'ssh' | 'manual',
    watchdog_timeout_seconds: 240,
    platform_source_ip: ''
  }
}

const form = reactive(initialForm())

// A template may request repair, but it can never give consent.
watch(() => form.repair_ssh_login, () => {
  form.confirm_repair_ssh_login = false
}, { flush: 'sync' })

const rules: FormRules = {
  target_port: [
    {
      validator: (_rule, value, callback) => {
        if (
          !Number.isInteger(value) ||
          value < 1024 ||
          value > 65535
        ) {
          callback(new Error('端口必须在 1024-65535 之间'))
          return
        }

        callback()
      },
      trigger: 'change'
    }
  ],
  password: [
    {
      validator: (_rule, value, callback) => {
        if (
          form.change_password &&
          !form.generate_password &&
          (!value || value.length < 16)
        ) {
          callback(new Error('手动密码至少 16 位'))
          return
        }

        if (String(value).includes(':') ||
            /[\r\n]/.test(String(value))) {
          callback(new Error('密码不能包含冒号或换行'))
          return
        }

        callback()
      },
      trigger: 'blur'
    }
  ]
}

const applicablePolicies = computed(() => {
  const group = props.asset.group_name || ''

  return policies.value.filter(policy =>
    policy.enabled && (policy.scope === 'global' ||
      (policy.scope === 'group' && policy.group_name === group))
  )
})

const jobStatusType = computed(() =>
  job.value
    ? hardeningStatusType(job.value.status)
    : 'info'
)

function isFinished(status: HardeningJob['status']): boolean {
  return isHardeningFinished(status)
}

function handleDeliveryModeChange(): void {
  if (form.delivery_mode === 'manual') {
    form.change_password = false
    form.password = ''
  }
}

function isValidCIDR(value: string): boolean {
  const parts = value.split('/')

  if (parts.length > 2) return false

  const host = parts[0]

  if (host.includes(':')) {
    return /^[0-9a-fA-F:.]+$/.test(host) &&
      (parts.length === 1 ||
        (/^\d+$/.test(parts[1]) &&
          Number(parts[1]) <= 128))
  }

  const octets = host.split('.')

  if (octets.length !== 4) return false

  if (!octets.every(item =>
    /^\d{1,3}$/.test(item) &&
    Number(item) >= 0 &&
    Number(item) <= 255
  )) return false

  return parts.length === 1 ||
    (/^\d+$/.test(parts[1]) &&
      Number(parts[1]) <= 32)
}

function addCIDR(): void {
  const value = cidrInput.value.trim()

  if (!value) return

  if (!isValidCIDR(value)) {
    ElMessage.warning('CIDR 格式不正确')
    return
  }

  if (!form.allowed_cidrs.includes(value)) {
    form.allowed_cidrs.push(value)
  }

  cidrInput.value = ''
}

function removeCIDR(value: string): void {
  form.allowed_cidrs = form.allowed_cidrs.filter(
    item => item !== value
  )
}

async function initialize(session: number): Promise<void> {
  // Keep an unfinished job and its one-time script only for the same asset.
  const resume = lastAssetID === props.asset.id &&
    (job.value ? !isFinished(job.value.status) : !!scriptResult.value)
  lastAssetID = props.asset.id
  Object.assign(form, initialForm())
  if (resume) {
    activeTab.value = 'progress'
    if (job.value?.rollback_available) startCountdown(job.value)
  } else {
    resetForNewJob()
  }
  selectedPolicy.value = undefined
  policies.value = []
  history.value = []
  cidrInput.value = ''
  passwordRules.value = ['upper', 'lower', 'digit', 'symbol']
  loadingPolicy.value = true
  void refreshHistory()
  try {
    const result = await hardeningAPI.policies.list()
    if (session !== dialogSession) return
    policies.value = result
    const defaults = applicablePolicies.value.filter(policy => policy.is_default)
    const policy = defaults.find(item => item.scope === 'group') ||
      defaults.find(item => item.scope === 'global')
    if (policy) {
      form.policy_id = policy.id
      applyPolicy(policy.id)
    }
  } catch (error) {
    if (session === dialogSession) ElMessage.error(getErrorMessage(error))
  } finally {
    if (session === dialogSession) loadingPolicy.value = false
  }
}

function applyPolicy(id?: number): void {
  form.confirm_repair_ssh_login = false
  const policy = applicablePolicies.value.find(item => item.id === id)
  selectedPolicy.value = policy
  if (!policy) {
    form.policy_id = undefined
    form.repair_ssh_login = false
    form.change_password = false
    form.password = ''
    return
  }

  form.target_port = osType.value === 'windows'
    ? policy.default_rdp_port
    : policy.default_ssh_port

  form.allowed_cidrs = [...policy.allowed_cidrs]
  form.repair_ssh_login = osType.value === 'linux' && policy.repair_ssh_login === true
  form.change_password = policy.change_password
  form.password_length = policy.password_length
  form.watchdog_timeout_seconds = policy.watchdog_timeout_seconds

  if (osType.value === 'windows' && form.delivery_mode === 'manual') {
    form.change_password = false
  }

  passwordRules.value = []

  if (policy.password_require_upper) passwordRules.value.push('upper')
  if (policy.password_require_lower) passwordRules.value.push('lower')
  if (policy.password_require_digit) passwordRules.value.push('digit')
  if (policy.password_require_symbol) passwordRules.value.push('symbol')
}

function validateBeforeExecution(): boolean {
  if (osType.value === 'linux' && form.repair_ssh_login && !form.confirm_repair_ssh_login) {
    ElMessage.error('修复 SSH 登录配置前，请勾选风险确认框')
    return false
  }

  if (!Number.isInteger(form.watchdog_timeout_seconds) ||
      form.watchdog_timeout_seconds < 60 || form.watchdog_timeout_seconds > 900) {
    ElMessage.error('看门狗超时必须为 60–900 秒之间的整数')
    return false
  }

  if (form.change_password && form.generate_password &&
      (!Number.isInteger(form.password_length) || form.password_length < 16 || form.password_length > 128)) {
    ElMessage.error('自动生成的密码长度必须为 16–128 之间的整数')
    return false
  }

  if (form.allowed_cidrs.length === 0) {
    ElMessage.error('必须设置至少一个来源白名单')
    return false
  }

  if (!form.allowed_cidrs.every(isValidCIDR)) {
    ElMessage.error('白名单中存在无效 CIDR')
    return false
  }

  if (
    form.target_port < 1024 ||
    form.target_port > 65535
  ) {
    ElMessage.error('目标端口不正确')
    return false
  }

  if (form.change_password && !form.generate_password) {
    if (
      form.password.length < 16 ||
      form.password.includes(':') ||
      /[\r\n]/.test(form.password)
    ) {
      ElMessage.error('新密码不符合安全要求')
      return false
    }
  }

  if (
    form.change_password &&
    passwordRules.value.length === 0
  ) {
    ElMessage.error('请至少选择一种密码复杂度规则')
    return false
  }

  if (
    osType.value === 'windows' &&
    form.delivery_mode === 'manual' &&
    !form.platform_source_ip.trim()
  ) {
    ElMessage.error('请填写平台实际出口 IP')
    return false
  }

  return true
}

function buildRequest(): ExecuteHardeningRequest {
  const repair = osType.value === 'linux' && form.repair_ssh_login
  return {
    policy_id: form.policy_id,
    os_type: osType.value,
    mode: osType.value === 'windows' ? 'rdp_ssh' : 'full',
    target_port: form.target_port,
    allowed_cidrs: [...form.allowed_cidrs],
    repair_ssh_login: repair,
    confirm_repair_ssh_login: repair && form.confirm_repair_ssh_login,
    change_password: form.change_password,
    generate_password: form.change_password && form.generate_password,
    password: form.change_password && !form.generate_password
      ? form.password
      : undefined,
    password_length: form.password_length,
    username: osType.value === 'windows' ? form.username : undefined,
    watchdog_timeout_seconds: form.watchdog_timeout_seconds,
    platform_source_ip: form.platform_source_ip || undefined,
    delivery_mode: osType.value === 'windows'
      ? form.delivery_mode
      : undefined
  }
}

async function executeHardening(): Promise<void> {
  if (!formRef.value || loadingPolicy.value || executing.value) return
  const session = dialogSession
  const valid = await formRef.value.validate().catch(() => false)

  if (session !== dialogSession || !valid || !validateBeforeExecution()) return

  try {
    await ElMessageBox.confirm(
      `即将把 ${props.asset.name} 的远程端口调整为 ${form.target_port}，设备将启动 ${form.watchdog_timeout_seconds} 秒自动回滚保护。请确认已有可用恢复通道。`,
      '确认执行首次安全加固',
      { type: 'warning' }
    )
  } catch {
    return
  }

  if (session !== dialogSession || !visible.value || executing.value || !validateBeforeExecution()) return
  executing.value = true

  try {
    if (
      osType.value === 'windows' &&
      form.delivery_mode === 'manual'
    ) {
      await generateWindowsScript()
      return
    }

    const result = await hardeningAPI.execute(
      props.asset.id,
      buildRequest()
    )

    if (session !== dialogSession) return
    job.value = result
    activeTab.value = 'progress'
    startCountdown(result)
    await refreshHistory()

    if (result.status === 'confirmed') {
      emit('completed', result)
      ElMessage.success('安全加固完成')
    } else if (result.status === 'verifying') {
      ElMessage.warning('配置已部署，等待新端口验证')
    } else {
      ElMessage.info('加固任务已提交')
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    if (session === dialogSession) form.confirm_repair_ssh_login = false
    executing.value = false
  }
}

async function generateWindowsScript(): Promise<void> {
  const session = dialogSession
  const result = await hardeningAPI.generateWindowsScript(
    props.asset.id,
    {
      policy_id: form.policy_id,
      target_port: form.target_port,
      allowed_cidrs: [...form.allowed_cidrs],
      username: form.username,
      change_password: false,
      watchdog_timeout_seconds: form.watchdog_timeout_seconds,
      platform_source_ip: form.platform_source_ip
    }
  )

  if (session !== dialogSession) return
  scriptResult.value = result
  clearBatch15Receipt()
  batch15ReceiptExpiresAt.value = result.confirm_token_expires_at || null
  await refreshHistory()
  if (session !== dialogSession) return

  const created = history.value.find(
    item => item.id === result.job_id
  )

  if (created) {
    job.value = created
    startCountdown(created)
  }

  activeTab.value = 'progress'
  ElMessage.success('一次性 PowerShell 脚本已生成')
}

async function copyScript(): Promise<void> {
  if (!scriptResult.value) return

  try {
    await navigator.clipboard.writeText(scriptResult.value.script)
    ElMessage.success('完整 PowerShell 脚本已复制')
  } catch {
    ElMessage.error('复制失败，请手动选择脚本')
  }
}

async function verifyConfirm(): Promise<void> {
  if (!job.value) return

  verifying.value = true

  try {
    const result = await hardeningAPI.verifyConfirm(
      job.value.id,
      {
        new_password: form.change_password
          ? form.generate_password
            ? undefined
            : form.password
          : undefined,
        password_changed: form.change_password,
        device_confirmed: false
      }
    )

    job.value = result

    if (result.status === 'confirmed') {
      stopCountdown()
      ElMessage.success('新端口验证成功，资产信息已同步')
      emit('completed', result)
    } else {
      ElMessage.warning('任务尚未完成最终确认')
    }

    await refreshHistory()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    verifying.value = false
  }
}

async function verifyManualWindows(): Promise<void> {
  if (!job.value) {
    ElMessage.warning('尚未取得加固任务')
    return
  }

  try {
    await ElMessageBox.confirm(
      '请确认已经在 Windows 机器上执行脚本，并已从新端口建立 RDP 连接。只有设备端确认成功后才可以同步平台记录。',
      '验证 Windows 新端口',
      { type: 'warning' }
    )
  } catch {
    return
  }

  verifying.value = true

  try {
    const result = await hardeningAPI.verifyConfirm(
      job.value.id,
      manualConfirmPayload(
        {
          password_changed: false
        },
        batch15ConfirmReceipt.value
      )
    )

    job.value = result
    clearBatch15Receipt()

    if (result.status === 'confirmed') {
      stopCountdown()
      ElMessage.success('Windows RDP 加固确认完成')
      emit('completed', result)
    }

    await refreshHistory()
  } catch (error) {
    ElMessage.warning(error instanceof Error ? error.message : getErrorMessage(error))
  } finally {
    verifying.value = false
  }
}

async function rollbackJob(): Promise<void> {
  if (!job.value) return

  try {
    await ElMessageBox.confirm(
      '确定要求设备端恢复原来的 SSH / RDP 配置吗？如果密码已经修改，原密码不会自动恢复。',
      '确认回滚',
      { type: 'warning' }
    )
  } catch {
    return
  }

  rollingBack.value = true

  try {
    const result = await hardeningAPI.rollback(job.value.id)
    job.value = result
    stopCountdown()
    ElMessage.success('已提交设备端回滚')
    await refreshHistory()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    rollingBack.value = false
  }
}

async function refreshHistory(): Promise<void> {
  const session = dialogSession
  historyLoading.value = true

  try {
    const result = await hardeningAPI.jobs(
      props.asset.id,
      {
        page: 1,
        page_size: 50
      }
    )

    if (session !== dialogSession) return
    history.value = result.items || []

    if (job.value) {
      const latest = history.value.find(
        item => item.id === job.value?.id
      )

      if (latest) {
        job.value = latest
      }
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    if (session === dialogSession) historyLoading.value = false
  }
}

function selectHistoryJob(value: HardeningJob): void {
  job.value = value
  clearBatch15Receipt()
  activeTab.value = 'progress'

  if (value.rollback_available) {
    startCountdown(value)
  } else {
    stopCountdown()
  }
}

function startCountdown(value: HardeningJob): void {
  stopCountdown()

  if (!value.rollback_available) return

  const start = value.started_at
    ? new Date(value.started_at).getTime()
    : new Date(value.updated_at).getTime()

  const expires = start + value.watchdog_timeout_seconds * 1000

  const update = () => {
    countdown.value = Math.max(
      0,
      Math.ceil((expires - Date.now()) / 1000)
    )

    if (countdown.value === 0) {
      stopCountdown()
    }
  }

  update()
  countdownTimer = setInterval(update, 1000)
}

function stopCountdown(): void {
  if (countdownTimer) {
    clearInterval(countdownTimer)
    countdownTimer = undefined
  }

  countdown.value = 0
}

function formatCountdown(seconds: number): string {
  const minutes = Math.floor(seconds / 60)
  const remaining = seconds % 60

  return `${String(minutes).padStart(2, '0')}:${String(remaining).padStart(2, '0')}`
}

function formatDate(value?: string | null): string {
  if (!value) return '—'

  const date = new Date(value)

  if (Number.isNaN(date.getTime())) return '—'

  return date.toLocaleString('zh-CN')
}

function resetForNewJob(): void {
  form.confirm_repair_ssh_login = false
  job.value = undefined
  scriptResult.value = undefined
  clearBatch15Receipt()
  activeTab.value = 'config'
  stopCountdown()
}

watch([visible, () => props.asset.id, osType], ([open]) => {
  const session = ++dialogSession
  form.confirm_repair_ssh_login = false
  if (open) void initialize(session)
}, { immediate: true })

function cleanup(): void {
  if (visible.value) return
  stopCountdown()
  form.password = ''
  clearBatch15Receipt()
}

onBeforeUnmount(() => {
  dialogSession++
  stopCountdown()
})
</script>

<style scoped>
.repair-confirm {
  width: 100%;
  min-width: 0;
}

.repair-confirm .el-checkbox {
  align-items: flex-start;
  height: auto;
  max-width: 100%;
  margin: 10px 0 0;
}

.repair-confirm :deep(.el-checkbox__input) {
  margin-top: 4px;
}

.repair-confirm :deep(.el-checkbox__label) {
  white-space: normal;
  overflow-wrap: anywhere;
  line-height: 1.65;
}


.hardening-dialog {
  min-height: 420px;
}

.device-header {
  display: flex;
  align-items: center;
  gap: 13px;
  margin-bottom: 19px;
  padding: 13px;
  border: 1px solid #e8edf4;
  border-radius: 9px;
}

.device-icon {
  display: grid;
  width: 44px;
  height: 44px;
  place-items: center;
  border-radius: 9px;
  background: #eff4ff;
  color: #4777ee;
}

.device-icon.windows {
  background: #edf6ff;
  color: #2582d4;
}

.device-info {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
}

.device-info strong {
  font-size: 13px;
}

.device-info span {
  color: #99a3b1;
  font-size: 10px;
}

.policy-alert {
  margin-bottom: 17px;
}

.port-input {
  width: 175px;
}

.field-hint {
  margin-left: 12px;
  color: #98a3b3;
  font-size: 10px;
}

.cidr-area {
  width: 100%;
}

.cidr-add {
  display: flex;
  gap: 8px;
}

.cidr-list {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  margin: 12px 0;
}

.cidr-area small {
  color: #98a3b3;
  font-size: 10px;
}

.execute-warning {
  margin-top: 17px;
}

.progress-summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.progress-summary > div {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.progress-summary strong {
  font-size: 14px;
}

.progress-summary small {
  color: #99a4b3;
  font-size: 10px;
}

.job-port-summary {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 25px;
  margin: 20px 0;
  padding: 16px;
  border-radius: 9px;
  background: #f6f8fc;
}

.job-port-summary > div {
  display: flex;
  flex-direction: column;
  gap: 6px;
  text-align: center;
}

.job-port-summary small {
  color: #9ba6b4;
  font-size: 10px;
}

.job-port-summary strong {
  color: #344054;
  font-size: 22px;
}

.countdown-panel {
  display: flex;
  align-items: center;
  gap: 14px;
  padding: 15px;
  border: 1px solid #f4d8aa;
  border-radius: 8px;
  background: #fffaf1;
  color: #d28d2e;
}

.countdown-panel > div {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.countdown-panel small {
  font-size: 10px;
}

.countdown-panel strong {
  font-size: 25px;
  font-variant-numeric: tabular-nums;
}

.job-steps {
  display: flex;
  flex-direction: column;
  gap: 17px;
  margin: 23px 0;
}

.job-step {
  display: flex;
  align-items: flex-start;
  gap: 12px;
}

.step-icon {
  display: grid;
  width: 26px;
  height: 26px;
  flex-shrink: 0;
  place-items: center;
  border-radius: 50%;
  background: #f1f4f8;
  color: #9aa5b3;
}

.step-icon.success {
  background: #eaf7f0;
  color: #21a875;
}

.step-icon.failed {
  background: #fff0f0;
  color: #df6262;
}

.step-icon.running {
  background: #edf3ff;
  color: #4777ee;
}

.job-step strong {
  font-size: 11px;
}

.job-step p {
  margin: 5px 0;
  color: #68758a;
  font-size: 10px;
  line-height: 1.6;
}

.job-step small {
  color: #a2acba;
  font-size: 9px;
}

.job-error {
  margin: 15px 0;
}

.sync-status {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 13px;
  border: 1px solid #edf0f5;
  border-radius: 8px;
}

.sync-status > div {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.sync-status span {
  color: #68758a;
  font-size: 11px;
}

.job-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 9px;
  margin-top: 20px;
}

.history-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 13px;
}

.history-toolbar strong {
  font-size: 12px;
}

.script-toolbar,
.script-actions {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin: 14px 0;
}

.script-toolbar span {
  overflow-wrap: anywhere;
  color: #929eae;
  font-size: 9px;
}

.dialog-footer {
  display: flex;
  justify-content: flex-end;
  gap: 9px;
}

@media (max-width: 600px) {
  .job-port-summary {
    gap: 12px;
  }

  .job-actions {
    flex-direction: column;
  }

  .job-actions .el-button {
    width: 100%;
    margin: 0;
  }
}
</style>
