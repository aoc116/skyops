<template>
  <el-drawer
    v-model="visible"
    title="固定端口与白名单策略模板"
    size="760px"
    destroy-on-close
    @opened="loadPolicies"
  >
    <div class="policy-content">
      <div class="policy-intro">
        <div class="policy-intro-icon">
          <el-icon :size="23"><Lock /></el-icon>
        </div>
        <div>
          <strong>首次连接安全策略</strong>
          <p>
            统一管理 Linux SSH 和 Windows RDP 的固定端口、
            来源白名单和首次加固规则。
          </p>
        </div>
      </div>

      <div class="policy-toolbar">
        <div>
          <strong>策略模板</strong>
          <span>共 {{ policies.length }} 个</span>
        </div>

        <el-button
          v-if="canWrite"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          新建模板
        </el-button>
      </div>

      <div
        v-loading="loading"
        class="policy-list"
      >
        <div
          v-for="policy in policies"
          :key="policy.id"
          class="policy-item"
          :class="{ disabled: !policy.enabled }"
        >
          <div class="policy-item-header">
            <div class="policy-name">
              <span
                class="policy-icon"
                :class="{ global: policy.scope === 'global' }"
              >
                <el-icon>
                  <component
                    :is="policy.scope === 'global' ? Promotion : Collection"
                  />
                </el-icon>
              </span>

              <div>
                <strong>{{ policy.name }}</strong>

                <div class="policy-subtitle">
                  <el-tag
                    size="small"
                    :type="policy.scope === 'global' ? 'success' : 'info'"
                  >
                    {{ policy.scope === 'global' ? '全局默认' : '分组策略' }}
                  </el-tag>

                  <span v-if="policy.group_name">
                    {{ policy.group_name }}
                  </span>

                  <span v-if="!policy.enabled">
                    已停用
                  </span>
                </div>
              </div>
            </div>

            <el-dropdown
              v-if="canWrite"
              @command="command => handleCommand(String(command), policy)"
            >
              <el-button text>
                <el-icon><MoreFilled /></el-icon>
              </el-button>

              <template #dropdown>
                <el-dropdown-menu>
                  <el-dropdown-item command="edit">
                    编辑模板
                  </el-dropdown-item>

                  <el-dropdown-item
                    v-if="policy.scope !== 'global'"
                    command="default"
                  >
                    设为全局默认
                  </el-dropdown-item>

                  <el-dropdown-item command="delete" divided>
                    删除模板
                  </el-dropdown-item>
                </el-dropdown-menu>
              </template>
            </el-dropdown>
          </div>

          <div class="policy-metrics">
            <div>
              <small>固定 SSH 端口</small>
              <strong>{{ policy.default_ssh_port }}</strong>
            </div>

            <div>
              <small>固定 RDP 端口</small>
              <strong>{{ policy.default_rdp_port }}</strong>
            </div>

            <div>
              <small>回滚超时</small>
              <strong>{{ policy.watchdog_timeout_seconds }} 秒</strong>
            </div>

            <div>
              <small>密码长度</small>
              <strong>{{ policy.password_length }} 位</strong>
            </div>
          </div>

          <div class="policy-cidrs">
            <span>来源白名单</span>

            <div>
              <el-tag
                v-for="cidr in policy.allowed_cidrs"
                :key="cidr"
                size="small"
                effect="plain"
              >
                {{ cidr }}
              </el-tag>

              <span v-if="policy.allowed_cidrs.length === 0">
                尚未配置
              </span>
            </div>
          </div>
        </div>

        <el-empty
          v-if="!loading && policies.length === 0"
          description="暂无策略模板"
        />
      </div>

      <div class="policy-footer">
        <el-alert
          type="warning"
          :closable="false"
          title="安全提示"
          description="来源白名单必须包含实际平台出口 IP。修改固定端口前，系统会要求验证新端口，失败时由设备端看门狗自动回滚。"
        />
      </div>
    </div>

    <el-dialog
      v-model="formVisible"
      :title="editing ? '编辑安全策略' : '新建安全策略'"
      width="620px"
      append-to-body
      destroy-on-close
    >
      <el-form
        ref="formRef"
        :model="form"
        :rules="rules"
        label-width="115px"
      >
        <el-form-item label="模板名称" prop="name">
          <el-input
            v-model="form.name"
            maxlength="128"
            placeholder="例如：生产服务器标准加固"
          />
        </el-form-item>

        <el-form-item label="适用范围">
          <el-radio-group v-model="form.scope">
            <el-radio value="global">全局默认</el-radio>
            <el-radio value="group">指定分组</el-radio>
          </el-radio-group>
        </el-form-item>

        <el-form-item
          v-if="form.scope === 'group'"
          label="资产分组"
          prop="group_name"
        >
          <el-input
            v-model="form.group_name"
            placeholder="输入资产分组名称"
          />
        </el-form-item>

        <el-divider content-position="left">
          固定端口
        </el-divider>

        <el-row :gutter="15">
          <el-col :span="12">
            <el-form-item label="SSH 端口">
              <el-input-number
                v-model="form.default_ssh_port"
                :min="1024"
                :max="65535"
                class="w-full"
              />
            </el-form-item>
          </el-col>

          <el-col :span="12">
            <el-form-item label="RDP 端口">
              <el-input-number
                v-model="form.default_rdp_port"
                :min="1024"
                :max="65535"
                class="w-full"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-divider content-position="left">
          IP / CIDR 来源白名单
        </el-divider>

        <el-form-item label="白名单">
          <div class="cidr-editor">
            <div class="cidr-input-row">
              <el-input
                v-model="cidrInput"
                placeholder="192.0.2.0/24 或 2001:db8::/32"
                @keyup.enter="addCIDR"
              />

              <el-button
                type="primary"
                @click="addCIDR"
              >
                添加
              </el-button>
            </div>

            <div class="cidr-tags">
              <el-tag
                v-for="cidr in form.allowed_cidrs"
                :key="cidr"
                closable
                @close="removeCIDR(cidr)"
              >
                {{ cidr }}
              </el-tag>

              <span v-if="form.allowed_cidrs.length === 0">
                尚未添加来源地址
              </span>
            </div>

            <small>
              支持 IPv4、IPv6 和 CIDR；实际执行时必须包含平台连接来源 IP。
            </small>
          </div>
        </el-form-item>

        <el-divider content-position="left">
          SSH 登录和密码
        </el-divider>

        <el-form-item label="修复登录配置">
          <el-switch v-model="form.repair_ssh_login" />
          <span class="inline-hint">
            PermitRootLogin / PasswordAuthentication
          </span>
        </el-form-item>

        <el-form-item label="默认修改密码">
          <el-switch v-model="form.change_password" />
        </el-form-item>

        <el-form-item label="密码长度">
          <el-input-number
            v-model="form.password_length"
            :min="16"
            :max="128"
          />
        </el-form-item>

        <el-form-item label="复杂度">
          <el-checkbox-group
            v-model="passwordRules"
          >
            <el-checkbox value="upper">大写字母</el-checkbox>
            <el-checkbox value="lower">小写字母</el-checkbox>
            <el-checkbox value="digit">数字</el-checkbox>
            <el-checkbox value="symbol">特殊符号</el-checkbox>
          </el-checkbox-group>
        </el-form-item>

        <el-divider content-position="left">
          安全回滚
        </el-divider>

        <el-form-item label="看门狗超时">
          <el-input-number
            v-model="form.watchdog_timeout_seconds"
            :min="60"
            :max="900"
            :step="30"
          />

          <span class="inline-hint">
            默认 240 秒
          </span>
        </el-form-item>

        <el-form-item label="模板状态">
          <el-switch
            v-model="form.enabled"
            active-text="启用"
            inactive-text="停用"
          />
        </el-form-item>

        <el-form-item label="描述">
          <el-input
            v-model="form.description"
            type="textarea"
            :rows="2"
            maxlength="512"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="formVisible = false">
          取消
        </el-button>

        <el-button
          type="primary"
          :loading="saving"
          @click="savePolicy"
        >
          保存策略
        </el-button>
      </template>
    </el-dialog>
  </el-drawer>
</template>

<script setup lang="ts">
import {
  computed,
  reactive,
  ref
} from 'vue'
import {
  ElMessage,
  ElMessageBox,
  type FormInstance,
  type FormRules
} from 'element-plus'
import {
  Lock,
  Plus,
  Promotion,
  Collection,
  MoreFilled
} from '@element-plus/icons-vue'

import {
  hardeningAPI,
  type HardeningPolicy,
  type HardeningPolicyRequest
} from '../api/hardening'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: boolean]
  changed: []
}>()

const auth = useAuthStore()

const canWrite = auth.hasPermission('hardening.policy.write')

const visible = computed({
  get: () => props.modelValue,
  set: value => emit('update:modelValue', value)
})

const loading = ref(false)
const saving = ref(false)

const policies = ref<HardeningPolicy[]>([])

const formVisible = ref(false)
const editing = ref(false)
const editingID = ref(0)

const formRef = ref<FormInstance>()
const cidrInput = ref('')

const passwordRules = ref<string[]>([
  'upper',
  'lower',
  'digit',
  'symbol'
])

const form = reactive<HardeningPolicyRequest>({
  name: '',
  scope: 'global',
  group_name: '',
  description: '',
  enabled: true,
  default_ssh_port: 2222,
  default_rdp_port: 3390,
  allowed_cidrs: [],
  repair_ssh_login: true,
  change_password: false,
  password_length: 24,
  password_require_upper: true,
  password_require_lower: true,
  password_require_digit: true,
  password_require_symbol: true,
  watchdog_timeout_seconds: 240
})

const rules: FormRules = {
  name: [
    { required: true, message: '请输入模板名称', trigger: 'blur' }
  ],
  group_name: [
    {
      validator: (_rule, value, callback) => {
        if (form.scope === 'group' && !String(value || '').trim()) {
          callback(new Error('分组策略必须填写分组名称'))
          return
        }

        callback()
      },
      trigger: 'blur'
    }
  ]
}

function isValidCIDR(value: string): boolean {
  const parts = value.split('/')

  if (parts.length > 2) return false

  const host = parts[0]
  const prefix = parts.length === 2
    ? Number(parts[1])
    : undefined

  if (host.includes(':')) {
    if (!/^[0-9a-fA-F:.]+$/.test(host)) return false
    return prefix === undefined ||
      (Number.isInteger(prefix) && prefix >= 0 && prefix <= 128)
  }

  const octets = host.split('.')

  if (octets.length !== 4) return false

  const valid = octets.every(part =>
    /^\d{1,3}$/.test(part) &&
    Number(part) >= 0 &&
    Number(part) <= 255
  )

  if (!valid) return false

  return prefix === undefined ||
    (Number.isInteger(prefix) && prefix >= 0 && prefix <= 32)
}

function addCIDR(): void {
  const value = cidrInput.value.trim()

  if (!value) return

  if (!isValidCIDR(value)) {
    ElMessage.warning('IPv4 / IPv6 CIDR 格式不正确')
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

async function loadPolicies(): Promise<void> {
  loading.value = true

  try {
    policies.value = await hardeningAPI.policies.list()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function resetForm(): void {
  Object.assign(form, {
    name: '',
    scope: 'global',
    group_name: '',
    description: '',
    enabled: true,
    default_ssh_port: 2222,
    default_rdp_port: 3390,
    allowed_cidrs: [],
    repair_ssh_login: true,
    change_password: false,
    password_length: 24,
    password_require_upper: true,
    password_require_lower: true,
    password_require_digit: true,
    password_require_symbol: true,
    watchdog_timeout_seconds: 240
  })

  passwordRules.value = [
    'upper',
    'lower',
    'digit',
    'symbol'
  ]
}

function openCreate(): void {
  editing.value = false
  editingID.value = 0
  resetForm()
  formVisible.value = true
}

function openEdit(policy: HardeningPolicy): void {
  editing.value = true
  editingID.value = policy.id

  Object.assign(form, {
    name: policy.name,
    scope: policy.scope,
    group_name: policy.group_name,
    description: policy.description,
    enabled: policy.enabled,
    default_ssh_port: policy.default_ssh_port,
    default_rdp_port: policy.default_rdp_port,
    allowed_cidrs: [...policy.allowed_cidrs],
    repair_ssh_login: policy.repair_ssh_login,
    change_password: policy.change_password,
    password_length: policy.password_length,
    password_require_upper: policy.password_require_upper,
    password_require_lower: policy.password_require_lower,
    password_require_digit: policy.password_require_digit,
    password_require_symbol: policy.password_require_symbol,
    watchdog_timeout_seconds: policy.watchdog_timeout_seconds
  })

  passwordRules.value = []

  if (policy.password_require_upper) passwordRules.value.push('upper')
  if (policy.password_require_lower) passwordRules.value.push('lower')
  if (policy.password_require_digit) passwordRules.value.push('digit')
  if (policy.password_require_symbol) passwordRules.value.push('symbol')

  formVisible.value = true
}

function buildPayload(): HardeningPolicyRequest {
  return {
    ...form,
    group_name: form.scope === 'group'
      ? form.group_name.trim()
      : '',
    allowed_cidrs: [...form.allowed_cidrs],
    password_require_upper: passwordRules.value.includes('upper'),
    password_require_lower: passwordRules.value.includes('lower'),
    password_require_digit: passwordRules.value.includes('digit'),
    password_require_symbol: passwordRules.value.includes('symbol')
  }
}

async function savePolicy(): Promise<void> {
  if (!formRef.value) return

  const valid = await formRef.value.validate().catch(() => false)

  if (!valid) return

  if (form.allowed_cidrs.length === 0) {
    ElMessage.warning('请至少配置一个白名单 CIDR')
    return
  }

  saving.value = true

  try {
    const payload = buildPayload()

    if (editing.value) {
      await hardeningAPI.policies.update(
        editingID.value,
        payload
      )
    } else {
      await hardeningAPI.policies.create(payload)
    }

    ElMessage.success('安全策略保存成功')

    formVisible.value = false

    await loadPolicies()

    emit('changed')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function setDefault(policy: HardeningPolicy): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `将「${policy.name}」设为全局默认策略？原有全局默认策略将被替换。`,
      '设置默认策略',
      { type: 'warning' }
    )

    const payload: HardeningPolicyRequest = {
      name: policy.name,
      scope: 'global',
      group_name: '',
      description: policy.description,
      enabled: policy.enabled,
      default_ssh_port: policy.default_ssh_port,
      default_rdp_port: policy.default_rdp_port,
      allowed_cidrs: [...policy.allowed_cidrs],
      repair_ssh_login: policy.repair_ssh_login,
      change_password: policy.change_password,
      password_length: policy.password_length,
      password_require_upper: policy.password_require_upper,
      password_require_lower: policy.password_require_lower,
      password_require_digit: policy.password_require_digit,
      password_require_symbol: policy.password_require_symbol,
      watchdog_timeout_seconds: policy.watchdog_timeout_seconds
    }

    await hardeningAPI.policies.update(
      policy.id,
      payload
    )

    ElMessage.success('已设置全局默认策略')

    await loadPolicies()

    emit('changed')
  } catch {
    return
  }
}

async function deletePolicy(policy: HardeningPolicy): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除策略「${policy.name}」吗？`,
      '删除策略',
      { type: 'warning' }
    )

    await hardeningAPI.policies.delete(policy.id)

    ElMessage.success('策略已删除')

    await loadPolicies()

    emit('changed')
  } catch {
    return
  }
}

function handleCommand(
  command: string,
  policy: HardeningPolicy
): void {
  if (command === 'edit') {
    openEdit(policy)
  } else if (command === 'default') {
    void setDefault(policy)
  } else if (command === 'delete') {
    void deletePolicy(policy)
  }
}
</script>

<style scoped>
.policy-content {
  display: flex;
  flex-direction: column;
  gap: 21px;
}

.policy-intro {
  display: flex;
  gap: 13px;
  padding: 17px;
  border-radius: 9px;
  background: #f2f6ff;
}

.policy-intro-icon {
  display: grid;
  width: 43px;
  height: 43px;
  flex-shrink: 0;
  place-items: center;
  border-radius: 9px;
  background: white;
  color: #4777ee;
}

.policy-intro strong {
  font-size: 13px;
}

.policy-intro p {
  margin: 7px 0 0;
  color: #8996a9;
  font-size: 11px;
  line-height: 1.6;
}

.policy-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.policy-toolbar > div {
  display: flex;
  align-items: center;
  gap: 10px;
}

.policy-toolbar strong {
  font-size: 13px;
}

.policy-toolbar span {
  color: #9aa4b3;
  font-size: 10px;
}

.policy-list {
  display: flex;
  min-height: 250px;
  flex-direction: column;
  gap: 12px;
}

.policy-item {
  padding: 16px;
  border: 1px solid #e8edf4;
  border-radius: 9px;
}

.policy-item.disabled {
  opacity: 0.55;
}

.policy-item-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
}

.policy-name {
  display: flex;
  align-items: center;
  gap: 11px;
}

.policy-icon {
  display: grid;
  width: 37px;
  height: 37px;
  place-items: center;
  border-radius: 8px;
  background: #f1f4fa;
  color: #8794a8;
}

.policy-icon.global {
  background: #eaf6f0;
  color: #24a779;
}

.policy-name strong {
  font-size: 12px;
}

.policy-subtitle {
  display: flex;
  align-items: center;
  gap: 7px;
  margin-top: 6px;
  color: #98a3b3;
  font-size: 10px;
}

.policy-metrics {
  display: grid;
  grid-template-columns: repeat(4, 1fr);
  gap: 10px;
  margin: 18px 0;
}

.policy-metrics > div {
  padding: 10px;
  border-radius: 7px;
  background: #f7f9fc;
}

.policy-metrics small {
  display: block;
  color: #98a3b3;
  font-size: 9px;
}

.policy-metrics strong {
  display: block;
  margin-top: 7px;
  color: #344054;
  font-size: 14px;
}

.policy-cidrs > span {
  display: block;
  margin-bottom: 9px;
  color: #8994a5;
  font-size: 10px;
}

.policy-cidrs > div {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}

.policy-footer {
  margin-top: auto;
}

.cidr-editor {
  width: 100%;
}

.cidr-input-row {
  display: flex;
  gap: 8px;
}

.cidr-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 7px;
  margin: 12px 0;
}

.cidr-editor small {
  color: #9aa4b3;
  font-size: 10px;
}

.inline-hint {
  margin-left: 10px;
  color: #98a3b3;
  font-size: 10px;
}

@media (max-width: 600px) {
  .policy-metrics {
    grid-template-columns: repeat(2, 1fr);
  }
}
</style>
