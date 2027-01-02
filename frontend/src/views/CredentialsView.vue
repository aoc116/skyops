<template>
  <div class="app-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">凭证保险库</h1>
        <p class="page-description">
          集中管理服务器、管理面板与 CDN API 访问凭证
        </p>
      </div>

      <el-button
        v-if="auth.hasPermission('credentials.write')"
        type="primary"
        :icon="Plus"
        @click="openCreate"
      >
        添加凭证
      </el-button>
    </div>

    <div class="security-banner">
      <div class="security-icon">
        <el-icon :size="23"><Lock /></el-icon>
      </div>
      <div>
        <strong>凭证安全保护已启用</strong>
        <p>
          凭证通过 AES-256-GCM 加密保存，默认脱敏隐藏。输入二级操作密码后可临时查看 60 秒。
        </p>
      </div>
    </div>

    <el-card shadow="never" class="filter-card">
      <div class="toolbar">
        <el-input
          v-model="keyword"
          clearable
          placeholder="搜索凭证名称或用户名"
          :prefix-icon="Search"
          style="width: 260px"
        />

        <el-select
          v-model="typeFilter"
          clearable
          placeholder="全部凭证类型"
          style="width: 200px"
        >
          <el-option
            v-for="item in credentialTypes"
            :key="item.value"
            :label="item.label"
            :value="item.value"
          />
        </el-select>

        <el-button type="primary" :icon="Search" @click="loadCredentials">
          查询
        </el-button>

        <el-button :icon="Refresh" @click="resetFilters">
          重置
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div class="table-heading">
        <strong>凭证列表</strong>
        <span>共 {{ filteredItems.length }} 项</span>
      </div>

      <el-table
        v-loading="loading"
        :data="filteredItems"
        row-key="id"
        stripe
        :empty-text="loadFailed ? '凭证加载失败，请重新查询' : items.length ? '没有符合筛选条件的凭证' : '暂无可见凭证，请添加凭证或联系管理员确认权限'"
      >
        <el-table-column label="凭证名称" min-width="190">
          <template #default="{ row }">
            <div class="credential-name">
              <div class="credential-icon">
                <el-icon><Key /></el-icon>
              </div>
              <div>
                <strong>{{ row.name }}</strong>
                <small>ID: {{ row.id }}</small>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="凭证类型" min-width="160">
          <template #default="{ row }">
            <el-tag size="small" effect="plain">
              {{ credentialTypeName(row.credential_type) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="用户名" min-width="145">
          <template #default="{ row }">
            {{ row.username || '—' }}
          </template>
        </el-table-column>

        <el-table-column label="凭证内容" min-width="180">
          <template #default="{ row }">
            <span class="masked-value">
              {{ row.secret_configured ? '••••••••' : '未配置' }}
            </span>
            <el-button v-if="row.secret_configured && auth.hasPermission('credentials.use')"
              link type="primary" @click="revealDialog?.open(row as CredentialMetadata)">查看</el-button>
          </template>
        </el-table-column>

        <el-table-column label="限定资产" min-width="115">
          <template #default="{ row }">
            <span v-if="row.asset_id">资产 #{{ row.asset_id }}</span>
            <el-tag v-else type="info" size="small">未限定</el-tag>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="90">
          <template #default="{ row }">
            <el-tag
              :type="row.status === 1 ? 'success' : 'info'"
              size="small"
            >
              {{ row.status === 1 ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="创建时间" min-width="165">
          <template #default="{ row }">
            {{ formatDate(row.created_at) }}
          </template>
        </el-table-column>

        <el-table-column
          v-if="auth.hasPermission('credentials.write')"
          label="操作"
          width="150"
          fixed="right"
        >
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="openEdit(row as CredentialMetadata)"
            >
              编辑
            </el-button>

            <el-button
              link
              type="danger"
              @click="deleteCredential(row as CredentialMetadata)"
            >
              删除
            </el-button>
          </template>
        </el-table-column>
      </el-table>
    </el-card>

    <CredentialRevealDialog ref="revealDialog" />
    <el-dialog
      v-model="dialogVisible"
      :title="editing ? '编辑凭证' : '添加凭证'"
      width="540px"
      destroy-on-close
      @closed="resetForm"
    >
      <el-alert
        v-if="editing"
        title="安全提示"
        description="保存时必须重新输入原密码或密钥，或输入新值进行替换。编辑表单不会自动填入原内容。"
        type="info"
        :closable="false"
        show-icon
        class="dialog-alert"
      />

      <el-form
        ref="formRef"
        :model="form"
        :rules="rules"
        label-position="top"
      >
        <el-form-item label="凭证名称" prop="name">
          <el-input
            v-model="form.name"
            placeholder="例如：美国服务器 SSH 凭证"
            maxlength="128"
          />
        </el-form-item>

        <el-form-item
          label="凭证类型"
          prop="credential_type"
        >
          <el-select
            v-model="form.credential_type"
            class="w-full"
            :disabled="editing"
          >
            <el-option
              v-for="item in credentialTypes"
              :key="item.value"
              :label="item.label"
              :value="item.value"
            />
          </el-select>
        </el-form-item>

        <el-form-item label="用户名">
          <el-input
            v-model="form.username"
            placeholder="例如 root"
            maxlength="128"
          />
        </el-form-item>

        <el-form-item label="密钥或密码" prop="secret">
          <el-input
            v-model="form.secret"
            v-if="form.credential_type !== 'ssh_private_key'"
            type="password"
            show-password
            autocomplete="new-password"
            :placeholder="editing ? '请重新输入原密码或密钥，或填写新值' : '请输入需要加密保存的凭证'"
          />
          <el-input
            v-else
            v-model="form.secret"
            type="textarea"
            :rows="5"
            autocomplete="off"
            placeholder="请粘贴完整 SSH 私钥，保留原有换行"
          />
          <div class="field-hint">
            <el-icon><Lock /></el-icon>
            提交后由服务端加密，查看时需验证二级操作密码。
          </div>
        </el-form-item>

      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="saveCredential"
        >
          保存凭证
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import {
  Plus,
  Search,
  Refresh,
  Key,
  Lock
} from '@element-plus/icons-vue'

import {
  credentialsAPI,
  type CredentialInput,
  type CredentialMetadata
} from '../api/modules'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

import CredentialRevealDialog from '../components/CredentialRevealDialog.vue'

const revealDialog = ref<InstanceType<typeof CredentialRevealDialog>>()
const auth = useAuthStore()

const loading = ref(false)
const loadFailed = ref(false)
const saving = ref(false)
const items = ref<CredentialMetadata[]>([])

const keyword = ref('')
const typeFilter = ref('')

const dialogVisible = ref(false)
const editing = ref(false)
const editingID = ref(0)
const formRef = ref<FormInstance>()

const form = reactive({
  name: '',
  credential_type: 'ssh_password',
  username: '',
  secret: '',
  asset_id: null as number | null
})

const credentialTypes = [
  { value: 'ssh_password', label: 'SSH 密码' },
  { value: 'ssh_private_key', label: 'SSH 私钥' },
  { value: 'ssh_passphrase', label: 'SSH 私钥口令' },
  { value: 'panel_api_key', label: '管理面板 API Key' },
  { value: 'cdn_api_key', label: 'CDN API Key' },
  { value: 'panel_password', label: '管理面板密码' },
  { value: 'rdp_password', label: 'RDP 密码' }
]

const rules: FormRules = {
  name: [
    { required: true, whitespace: true, message: '请输入凭证名称', trigger: 'blur' }
  ],
  credential_type: [
    { required: true, message: '请选择凭证类型', trigger: 'change' }
  ],
  secret: [
    {
      validator: (_rule, value: string, callback) => {
        if (!value) {
          callback(new Error(editing.value ? '请重新输入原密码或密钥，或填写新值' : '请输入凭证内容'))
        } else if (new TextEncoder().encode(value).length > 65536) {
          callback(new Error('凭证内容不能超过 65536 字节'))
        } else {
          callback()
        }
      },
      trigger: 'blur'
    }
  ]
}

const filteredItems = computed(() => {
  const query = keyword.value.trim().toLowerCase()

  return items.value.filter(item => {
    const keywordMatched =
      !query ||
      item.name.toLowerCase().includes(query) ||
      (item.username || '').toLowerCase().includes(query)

    const typeMatched =
      !typeFilter.value ||
      item.credential_type === typeFilter.value

    return keywordMatched && typeMatched
  })
})

function credentialTypeName(type: string): string {
  return credentialTypes.find(item => item.value === type)?.label || type
}

function formatDate(value?: string): string {
  if (!value) return '—'

  const date = new Date(value)

  if (Number.isNaN(date.getTime())) return '—'

  return date.toLocaleString('zh-CN')
}

let listRequest = 0

async function loadCredentials(): Promise<void> {
  const request = ++listRequest
  loading.value = true
  loadFailed.value = false

  try {
    const data = await credentialsAPI.list()
    if (request === listRequest) items.value = data
  } catch (error) {
    if (request !== listRequest) return
    items.value = []
    loadFailed.value = true
    ElMessage.error(getErrorMessage(error))
  } finally {
    if (request === listRequest) loading.value = false
  }
}

function resetFilters(): void {
  keyword.value = ''
  typeFilter.value = ''
  void loadCredentials()
}

function resetForm(): void {
  Object.assign(form, {
    name: '',
    credential_type: 'ssh_password',
    username: '',
    secret: '',
    asset_id: null
  })
}

function openCreate(): void {
  editing.value = false
  editingID.value = 0
  resetForm()
  dialogVisible.value = true
}

function openEdit(row: CredentialMetadata): void {
  editing.value = true
  editingID.value = row.id

  Object.assign(form, {
    name: row.name,
    credential_type: row.credential_type,
    username: row.username || '',
    secret: '',
    asset_id: row.asset_id ?? null
  })

  dialogVisible.value = true
}

async function saveCredential(): Promise<void> {
  if (!formRef.value) return

  const valid = await formRef.value.validate().catch(() => false)
  if (!valid) return

  saving.value = true

  try {
    const payload: CredentialInput = {
      name: form.name.trim(),
      credential_type: form.credential_type,
      username: form.username.trim(),
      secret: form.secret,
      asset_id: form.asset_id
    }
    if (editing.value) {
      await credentialsAPI.update(editingID.value, payload)
      ElMessage.success('凭证更新成功')
    } else {
      await credentialsAPI.create(payload)
      ElMessage.success('凭证创建成功')
    }

    dialogVisible.value = false
    resetForm()
    await loadCredentials()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function deleteCredential(row: CredentialMetadata): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除凭证「${row.name}」吗？请先确认没有资产继续使用它。`,
      '删除凭证',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await credentialsAPI.delete(row.id)
    ElMessage.success('凭证已删除')

    await loadCredentials()
  } catch {
    return
  }
}

onMounted(() => {
  void loadCredentials()
})
</script>

<style scoped>
.security-banner {
  display: flex;
  align-items: center;
  gap: 15px;
  margin-bottom: 17px;
  padding: 18px;
  border: 1px solid #dce9ff;
  border-radius: 9px;
  background: #f2f7ff;
}

.security-icon {
  display: grid;
  width: 42px;
  height: 42px;
  flex: 0 0 42px;
  place-items: center;
  border-radius: 9px;
  background: #e0ebff;
  color: #3867ed;
}

.security-banner strong {
  color: #34578e;
  font-size: 13px;
}

.security-banner p {
  margin: 7px 0 0;
  color: #7187aa;
  font-size: 11px;
  line-height: 1.7;
}

.filter-card,
.table-card {
  margin-bottom: 16px;
  border-color: #e9edf4;
  border-radius: 9px;
}

.table-heading {
  display: flex;
  justify-content: space-between;
  margin-bottom: 17px;
}

.table-heading strong {
  color: #344054;
  font-size: 14px;
}

.table-heading span {
  color: #98a2b3;
  font-size: 11px;
}

.credential-name {
  display: flex;
  align-items: center;
  gap: 10px;
}

.credential-icon {
  display: grid;
  width: 35px;
  height: 35px;
  place-items: center;
  border-radius: 8px;
  background: #f1edff;
  color: #8662d5;
}

.credential-name > div:last-child {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.credential-name strong {
  font-size: 12px;
}

.credential-name small {
  color: #9aa4b3;
  font-size: 10px;
}

.masked-value {
  color: #76839a;
  font-family: monospace;
  letter-spacing: 2px;
}

.lock-icon {
  margin-left: 7px;
  color: #9ca8b9;
  vertical-align: middle;
}

.dialog-alert {
  margin-bottom: 20px;
}

.field-hint {
  display: flex;
  align-items: center;
  gap: 5px;
  margin-top: 7px;
  color: #9aa4b3;
  font-size: 10px;
}
</style>
