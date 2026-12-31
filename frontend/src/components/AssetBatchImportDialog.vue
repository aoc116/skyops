<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { batchImportAssets, type AssetImportRequest, type AssetImportResult, type ImportStatus } from '../api/batch15'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; imported: [result: AssetImportResult] }>()
const text = ref('')
const skipDuplicates = ref(true)
const autoCreateGroups = ref(false)
const result = ref<AssetImportResult | null>(null)
const busy = ref(false)
const fileInput = ref<HTMLInputElement | null>(null)
const fileName = ref('')
const snapshot = ref<AssetImportRequest | null>(null)
let revision = 0
const MaxBytes = 1024 * 1024
const bytes = computed(() => new TextEncoder().encode(text.value).byteLength)
const canPreview = computed(() => !busy.value && bytes.value > 0 && bytes.value <= MaxBytes)
const canCommit = computed(() => !busy.value && result.value?.dry_run === true &&
  result.value.valid > 0 && snapshot.value !== null)

const statusText: Record<ImportStatus, string> = {
  valid: '可导入', duplicate: '重复', invalid: '无效', created: '已导入', skipped: '已跳过', failed: '失败',
}
function statusType(status: ImportStatus): 'success' | 'warning' | 'danger' | 'info' {
  if (status === 'valid' || status === 'created') return 'success'
  if (status === 'duplicate' || status === 'skipped') return 'warning'
  if (status === 'invalid' || status === 'failed') return 'danger'
  return 'info'
}
function resetPreview() {
  revision += 1
  result.value = null
  snapshot.value = null
}
watch([text, skipDuplicates, autoCreateGroups], resetPreview, { flush: 'sync' })
watch(() => props.modelValue, open => {
  if (!open && !busy.value) {
    text.value = ''
    fileName.value = ''
    skipDuplicates.value = true
    autoCreateGroups.value = false
    resetPreview()
    if (fileInput.value) fileInput.value.value = ''
  }
})

function request(dry_run: boolean): AssetImportRequest {
  return {
    text: text.value,
    dry_run,
    skip_duplicates: skipDuplicates.value,
    auto_create_groups: autoCreateGroups.value,
  }
}
async function readFile(event: Event) {
  const target = event.target as HTMLInputElement
  const file = target.files?.[0]
  target.value = ''
  if (!file || busy.value) return
  if (!file.name.toLowerCase().endsWith('.csv') || file.size > MaxBytes) {
    ElMessage.warning('请选择不超过 1 MiB 的 CSV 文件')
    return
  }
  const current = revision
  try {
    const value = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
    if (current !== revision || busy.value || !props.modelValue) return
    text.value = value
    fileName.value = file.name
  } catch {
    ElMessage.error('文件读取失败，请使用 UTF-8 编码的 CSV')
  }
}
async function preview() {
  if (!canPreview.value) return
  const payload = request(true)
  resetPreview()
  const current = revision
  busy.value = true
  try {
    const response = await batchImportAssets(payload)
    if (current !== revision || !props.modelValue) return
    result.value = response
    snapshot.value = payload
  } catch {
    ElMessage.error('预检失败，请检查权限、文件格式和行数限制')
  } finally {
    busy.value = false
  }
}
async function commit() {
  if (!canCommit.value || !snapshot.value) return
  const payload: AssetImportRequest = Object.assign({}, snapshot.value, { dry_run: false })
  const current = revision
  busy.value = true
  try {
    const response = await batchImportAssets(payload)
    if (current !== revision || !props.modelValue) return
    result.value = response
    snapshot.value = null
    emit('imported', response)
    ElMessage.success('已导入 ' + response.success + ' 条，跳过 ' + response.skipped + ' 条，失败 ' + response.failed + ' 条')
  } catch {
    resetPreview()
    ElMessage.error('导入请求未确认成功，请刷新资产并重新预检，避免重复操作')
  } finally {
    busy.value = false
  }
}
function close() {
  if (!busy.value) emit('update:modelValue', false)
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="批量导入服务器资产"
    width="min(1040px, 96vw)"
    :close-on-click-modal="false"
    :close-on-press-escape="!busy"
    :show-close="!busy"
    @update:model-value="(value: boolean) => { if (!value) close() }"
  >
    <div class="import-toolbar">
      <div>
        <el-button :disabled="busy" @click="fileInput?.click()">选择 CSV 文件</el-button>
        <input ref="fileInput" type="file" accept=".csv,text/csv" hidden @change="readFile" />
        <span v-if="fileName" class="file-name">{{ fileName }}</span>
      </div>
      <small>{{ (bytes / 1024).toFixed(1) }} KiB / 1024 KiB · 单次最多 500 行</small>
    </div>
    <el-alert
      title="按名称匹配现有分组和凭证。仅填写凭证名称，不要粘贴密码、私钥或 API Key。"
      type="info" :closable="false" show-icon
    />
    <el-input
      v-model="text" type="textarea" :rows="6" :disabled="busy"
      class="source" placeholder="name,host,port,type,group_name,credential_name,tags&#10;hk-web-01,192.0.2.1,22,server,香港核心,root-hk,prod&#10;win-01,192.0.2.2,3389,rdp_server,香港核心,,test"
    />
    <div class="options">
      <el-checkbox v-model="skipDuplicates" :disabled="busy">跳过重复主机端口</el-checkbox>
      <el-checkbox v-model="autoCreateGroups" :disabled="busy">自动创建不存在的分组</el-checkbox>
      <el-button type="primary" :disabled="!canPreview" :loading="busy" @click="preview">预检</el-button>
    </div>
    <template v-if="result">
      <div class="summary">
        <el-tag effect="plain">共 {{ result.total }} 行</el-tag>
        <template v-if="result.dry_run">
          <el-tag type="success">可导入 {{ result.valid }}</el-tag>
          <el-tag type="warning">重复 {{ result.duplicate }}</el-tag>
          <el-tag type="danger">无效 {{ result.invalid }}</el-tag>
        </template>
        <template v-else>
          <el-tag type="success">成功 {{ result.success }}</el-tag>
          <el-tag type="warning">跳过 {{ result.skipped }}</el-tag>
          <el-tag type="danger">失败 {{ result.failed }}</el-tag>
        </template>
      </div>
      <el-table :data="result.rows" height="340" border size="small" row-key="line">
        <el-table-column prop="line" label="行号" width="64" />
        <el-table-column prop="name" label="资产名" min-width="130" show-overflow-tooltip />
        <el-table-column prop="host" label="主机" min-width="125" show-overflow-tooltip />
        <el-table-column prop="port" label="端口" width="72" />
        <el-table-column prop="type" label="类型" width="108" />
        <el-table-column prop="group_name" label="分组" min-width="115" show-overflow-tooltip />
        <el-table-column prop="credential_name" label="凭证名称" min-width="115" show-overflow-tooltip />
        <el-table-column label="状态" width="95">
          <template #default="{ row }">
            <el-tag :type="statusType(row.status)" size="small">{{ statusText[row.status as ImportStatus] }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column prop="reason" label="说明" min-width="195" show-overflow-tooltip />
      </el-table>
    </template>
    <template #footer>
      <el-button :disabled="busy" @click="close">{{ result && !result.dry_run ? '完成' : '关闭' }}</el-button>
      <el-button type="success" :disabled="!canCommit" :loading="busy" @click="commit">
        确认导入{{ result?.dry_run ? '（' + result.valid + ' 条有效资产）' : '' }}
      </el-button>
    </template>
  </el-dialog>
</template>

<style scoped>
.import-toolbar,.options,.summary { display:flex; align-items:center; flex-wrap:wrap; gap:12px; margin-bottom:14px; }
.import-toolbar { justify-content:space-between; }
.source { margin:14px 0; }
.file-name { margin-left:10px; color:var(--el-text-color-regular); }
small { color:var(--el-text-color-secondary); }
.options :deep(.el-checkbox) { margin-right:0; }
</style>
