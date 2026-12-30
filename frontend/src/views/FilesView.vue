<template>
  <div class="app-page files-page">
    <div class="page-header">
      <div>
        <el-button
          text
          type="primary"
          @click="router.push('/assets')"
        >
          <el-icon><ArrowLeft /></el-icon>
          返回资产管理
        </el-button>
        <h1 class="page-title">SFTP 文件管理</h1>
        <p class="page-description">
          远程浏览服务器文件，支持上传、下载和在线编辑
        </p>
      </div>

      <el-tag type="success" effect="plain">
        SFTP 加密传输
      </el-tag>
    </div>

    <el-card shadow="never" class="file-toolbar">
      <div class="toolbar">
        <div class="server-select">
          <label>目标服务器</label>
          <el-select
            v-model="assetID"
            filterable
            clearable
            placeholder="选择服务器"
            style="width: 260px"
            @change="changeAsset"
          >
            <el-option
              v-for="item in servers"
              :key="item.id"
              :label="`${item.name} · ${item.host}`"
              :value="item.id"
            />
          </el-select>
        </div>

        <div class="toolbar-actions">
          <el-button
            :disabled="!assetID || !canWrite"
            :icon="FolderAdd"
            @click="openMkdir"
          >
            新建目录
          </el-button>

          <el-button
            :disabled="!assetID || !canWrite"
            type="primary"
            :icon="Upload"
            @click="selectUpload"
          >
            上传文件
          </el-button>

          <el-button
            :disabled="!assetID"
            :icon="Refresh"
            @click="loadFiles"
          >
            刷新
          </el-button>
        </div>
      </div>
    </el-card>

    <el-card shadow="never" class="file-card">
      <div class="file-breadcrumb">
        <el-button
          text
          :icon="House"
          @click="navigate('/')"
        >
          根目录
        </el-button>

        <el-breadcrumb separator="/">
          <el-breadcrumb-item
            v-for="(item, index) in breadcrumbs"
            :key="item.path"
          >
            <button
              class="breadcrumb-link"
              type="button"
              @click="navigate(item.path)"
            >
              {{ item.name }}
            </button>
            <span v-if="index === breadcrumbs.length - 1" class="sr-only">
              当前目录
            </span>
          </el-breadcrumb-item>
        </el-breadcrumb>

        <el-button
          text
          :disabled="currentPath === '/'"
          @click="goParent"
        >
          <el-icon><Back /></el-icon>
          上级目录
        </el-button>
      </div>

      <el-table
        v-loading="loading"
        :data="entries"
        row-key="path"
        stripe
        empty-text="当前目录为空"
        @row-dblclick="handleDoubleClick"
      >
        <el-table-column label="名称" min-width="270">
          <template #default="{ row }">
            <div class="file-name">
              <div class="file-icon" :class="fileIconClass(row as SFTPEntry)">
                <el-icon :size="19">
                  <component :is="fileIcon(row as SFTPEntry)" />
                </el-icon>
              </div>
              <div>
                <strong>{{ row.name }}</strong>
                <small>{{ row.is_dir ? '文件夹' : fileType(row.name) }}</small>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="大小" width="120">
          <template #default="{ row }">
            {{ row.is_dir ? '—' : formatSize(row.size) }}
          </template>
        </el-table-column>

        <el-table-column label="权限" width="115">
          <template #default="{ row }">
            <span class="mono">{{ row.mode || '—' }}</span>
          </template>
        </el-table-column>

        <el-table-column label="修改时间" min-width="170">
          <template #default="{ row }">
            {{ formatDate(row.mod_time) }}
          </template>
        </el-table-column>

        <el-table-column label="操作" width="225" fixed="right">
          <template #default="{ row }">
            <div class="action-buttons">
              <el-button
                v-if="!row.is_dir"
                link
                type="primary"
                @click="downloadFile(row as SFTPEntry)"
              >
                下载
              </el-button>

              <el-button
                v-if="!row.is_dir && canReadText(row.name)"
                link
                type="primary"
                @click="openEditor(row as SFTPEntry)"
              >
                编辑
              </el-button>

              <el-dropdown
                v-if="canWrite"
                @command="command => handleFileAction(command, row as SFTPEntry)"
              >
                <el-button link type="primary">
                  更多
                  <el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="rename">
                      重命名
                    </el-dropdown-item>
                    <el-dropdown-item command="delete" divided>
                      删除
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="file-footer">
        <span>当前目录 {{ entries.length }} 项</span>
        <span class="mono">{{ currentPath }}</span>
      </div>
    </el-card>

    <input
      ref="uploadInput"
      type="file"
      hidden
      @change="handleUpload"
    />

    <el-dialog
      v-model="mkdirDialog"
      title="新建目录"
      width="430px"
    >
      <el-form label-position="top">
        <el-form-item label="目录名称">
          <el-input
            v-model="newDirectoryName"
            placeholder="请输入目录名称"
            maxlength="255"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="mkdirDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="createDirectory"
        >
          创建
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="renameDialog"
      title="重命名"
      width="430px"
    >
      <el-form label-position="top">
        <el-form-item label="新名称">
          <el-input
            v-model="newFileName"
            maxlength="255"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="renameDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="renameFile"
        >
          保存
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="editorDialog"
      :title="`编辑文件：${editingFileName}`"
      width="850px"
      top="5vh"
      destroy-on-close
    >
      <div class="editor-toolbar">
        <el-tag size="small" type="info">
          UTF-8 文本
        </el-tag>
        <span>{{ editorSize }}</span>
      </div>

      <el-input
        v-model="editorContent"
        type="textarea"
        class="code-editor"
        :autosize="{ minRows: 18, maxRows: 28 }"
        resize="vertical"
        spellcheck="false"
      />

      <template #footer>
        <el-button @click="editorDialog = false">
          关闭
        </el-button>
        <el-button
          type="primary"
          :loading="saving"
          :disabled="!canWrite"
          @click="saveTextFile"
        >
          保存文件
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="uploadDialog"
      title="上传文件"
      width="430px"
      :close-on-click-modal="false"
    >
      <div class="upload-content">
        <el-icon :size="38"><UploadFilled /></el-icon>
        <strong>{{ uploadFileName }}</strong>
        <span>{{ formatSize(uploadFileSize) }}</span>

        <el-progress
          v-if="uploadProgress > 0"
          :percentage="uploadProgress"
          :status="uploadProgress === 100 ? 'success' : undefined"
        />
      </div>

      <template #footer>
        <el-button
          :disabled="uploading"
          @click="uploadDialog = false"
        >
          关闭
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  Folder,
  FolderOpened,
  Document,
  House,
  Back,
  Refresh,
  Upload,
  UploadFilled,
  FolderAdd,
  ArrowDown
} from '@element-plus/icons-vue'

import {
  assetsAPI,
  sftpAPI,
  type Asset,
  type SFTPEntry
} from '../api/modules'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const auth = useAuthStore()

const canWrite = computed(() =>
  auth.hasPermission('remote.files.write')
)

const servers = ref<Asset[]>([])
const assetID = ref<number>()

const currentPath = ref('/')
const entries = ref<SFTPEntry[]>([])

const loading = ref(false)
const saving = ref(false)

const uploadInput = ref<HTMLInputElement>()

const mkdirDialog = ref(false)
const newDirectoryName = ref('')

const renameDialog = ref(false)
const newFileName = ref('')
const selectedFile = ref<SFTPEntry>()

const editorDialog = ref(false)
const editorContent = ref('')
const editingFileName = ref('')
const editingFilePath = ref('')
const savingText = ref(false)

const uploadDialog = ref(false)
const uploading = ref(false)
const uploadProgress = ref(0)
const uploadFileName = ref('')
const uploadFileSize = ref(0)

const editorSize = computed(
  () => `${new Blob([editorContent.value]).size} 字节`
)

const breadcrumbs = computed(() => {
  if (currentPath.value === '/') return []

  const parts = currentPath.value.split('/').filter(Boolean)

  return parts.map((name, index) => ({
    name,
    path: `/${parts.slice(0, index + 1).join('/')}`
  }))
})

function joinPath(directory: string, name: string): string {
  if (directory === '/') return `/${name}`
  return `${directory.replace(/\/+$/, '')}/${name}`
}

function formatSize(value: number): string {
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(2)} KB`
  if (value < 1024 * 1024 * 1024) {
    return `${(value / (1024 * 1024)).toFixed(2)} MB`
  }

  return `${(value / (1024 * 1024 * 1024)).toFixed(2)} GB`
}

function formatDate(value: string): string {
  if (!value) return '—'

  const date = new Date(value)

  return Number.isNaN(date.getTime())
    ? '—'
    : date.toLocaleString('zh-CN')
}

function fileType(name: string): string {
  const extension = name.split('.').pop()?.toUpperCase()

  return extension && extension !== name.toUpperCase()
    ? `${extension} 文件`
    : '普通文件'
}

function fileIcon(row: SFTPEntry) {
  return row.is_dir ? Folder : Document
}

function fileIconClass(row: SFTPEntry): string {
  return row.is_dir ? 'directory-icon' : 'document-icon'
}

function canReadText(name: string): boolean {
  const extensions = [
    'conf', 'ini', 'yaml', 'yml', 'json', 'toml',
    'xml', 'txt', 'log', 'sh', 'service', 'env',
    'properties', 'md', 'html', 'css', 'js', 'ts',
    'lua', 'go', 'php'
  ]

  const extension = name.split('.').pop()?.toLowerCase()

  return Boolean(extension && extensions.includes(extension))
}

async function loadServers(): Promise<void> {
  try {
    const result = await assetsAPI.list({
      page: 1,
      page_size: 100,
      status: 1
    })

    servers.value = (result.items || []).filter(item =>
      ['server', 'cloud'].includes(item.type)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

async function changeAsset(): Promise<void> {
  currentPath.value = '/'
  entries.value = []

  if (assetID.value) {
    await loadFiles()
  }
}

async function loadFiles(): Promise<void> {
  if (!assetID.value) return

  loading.value = true

  try {
    const result = await sftpAPI.list(
      assetID.value,
      currentPath.value
    )

    currentPath.value = result.path || currentPath.value
    entries.value = result.items || []
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function navigate(path: string): void {
  currentPath.value = path
  void loadFiles()
}

function goParent(): void {
  if (currentPath.value === '/') return

  const parent = currentPath.value.split('/').slice(0, -1).join('/')

  navigate(parent || '/')
}

function handleDoubleClick(row: SFTPEntry): void {
  if (row.is_dir) {
    navigate(row.path)
  } else if (canReadText(row.name)) {
    void openEditor(row)
  } else {
    void downloadFile(row)
  }
}

function openMkdir(): void {
  newDirectoryName.value = ''
  mkdirDialog.value = true
}

async function createDirectory(): Promise<void> {
  if (!assetID.value || !newDirectoryName.value.trim()) {
    ElMessage.warning('请输入目录名称')
    return
  }

  const target = joinPath(
    currentPath.value,
    newDirectoryName.value.trim()
  )

  saving.value = true

  try {
    await sftpAPI.mkdir(assetID.value, target)

    ElMessage.success('目录创建成功')
    mkdirDialog.value = false

    await loadFiles()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

function selectUpload(): void {
  uploadInput.value?.click()
}

async function handleUpload(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]

  input.value = ''

  if (!file || !assetID.value) return

  uploadFileName.value = file.name
  uploadFileSize.value = file.size
  uploadProgress.value = 0
  uploadDialog.value = true
  uploading.value = true

  try {
    await sftpAPI.upload(
      assetID.value,
      currentPath.value,
      file,
      value => {
        uploadProgress.value = value
      }
    )

    ElMessage.success('文件上传成功')
    uploadProgress.value = 100

    await loadFiles()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    uploading.value = false
  }
}

async function downloadFile(row: SFTPEntry): Promise<void> {
  if (!assetID.value) return

  try {
    const blob = await sftpAPI.download(
      assetID.value,
      row.path
    )

    const objectURL = URL.createObjectURL(blob)
    const anchor = document.createElement('a')

    anchor.href = objectURL
    anchor.download = row.name

    document.body.appendChild(anchor)
    anchor.click()
    anchor.remove()

    URL.revokeObjectURL(objectURL)

    ElMessage.success('下载已开始')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

async function openEditor(row: SFTPEntry): Promise<void> {
  if (!assetID.value) return

  savingText.value = true

  try {
    const result = await sftpAPI.readText(
      assetID.value,
      row.path
    )

    editingFileName.value = row.name
    editingFilePath.value = row.path
    editorContent.value = result.content

    editorDialog.value = true
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    savingText.value = false
  }
}

async function saveTextFile(): Promise<void> {
  if (!assetID.value) return

  saving.value = true

  try {
    await sftpAPI.writeText(
      assetID.value,
      editingFilePath.value,
      editorContent.value
    )

    ElMessage.success('文件保存成功')
    editorDialog.value = false

    await loadFiles()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

function handleFileAction(
  command: string,
  row: SFTPEntry
): void {
  if (command === 'rename') {
    selectedFile.value = row
    newFileName.value = row.name
    renameDialog.value = true
  } else if (command === 'delete') {
    void deleteFile(row)
  }
}

async function renameFile(): Promise<void> {
  if (!assetID.value || !selectedFile.value) return

  const name = newFileName.value.trim()

  if (!name || name.includes('/') || name.includes('\\')) {
    ElMessage.warning('请输入有效的文件名称')
    return
  }

  const newPath = joinPath(
    currentPath.value,
    name
  )

  saving.value = true

  try {
    await sftpAPI.rename(
      assetID.value,
      selectedFile.value.path,
      newPath
    )

    ElMessage.success('重命名成功')
    renameDialog.value = false

    await loadFiles()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function deleteFile(row: SFTPEntry): Promise<void> {
  if (!assetID.value) return

  try {
    await ElMessageBox.confirm(
      `确定删除「${row.name}」吗？此操作不可撤销。`,
      '删除远程文件',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await sftpAPI.delete(assetID.value, row.path)

    ElMessage.success('文件已删除')
    await loadFiles()
  } catch {
    return
  }
}

const route = useRoute()
const router = useRouter()

const routeAssetID = computed<number | undefined>(() => {
  const raw = String(route.params.id || route.query.assetId || '')

  if (!/^[1-9]\d*$/.test(raw)) {
    return undefined
  }

  const id = Number(raw)
  return Number.isSafeInteger(id) ? id : undefined
})

watch(
  () => route.params.id,
  async value => {
    const id = Number(value)
    if (!Number.isSafeInteger(id) || id <= 0) return

    assetID.value = id
    currentPath.value = '/'
    await loadFiles()
  }
)

onMounted(async () => {
  await loadServers()

  if (routeAssetID.value) {
    assetID.value = routeAssetID.value
    await loadFiles()
  }
})
</script>

<style scoped>
.files-page {
  display: flex;
  flex-direction: column;
  gap: 15px;
}

.file-toolbar,
.file-card {
  border-color: #e9edf4;
  border-radius: 9px;
}

.file-toolbar .toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  justify-content: space-between;
  gap: 14px;
  margin: 0;
}

.server-select {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.server-select label {
  color: #667085;
  font-size: 11px;
}

.toolbar-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.file-breadcrumb {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
  min-height: 45px;
  margin-bottom: 14px;
  padding-bottom: 12px;
  border-bottom: 1px solid #edf0f5;
}

.breadcrumb-link {
  padding: 0;
  border: 0;
  background: transparent;
  color: #3867ed;
  cursor: pointer;
}

.sr-only {
  position: absolute;
  width: 1px;
  height: 1px;
  overflow: hidden;
  clip: rect(0, 0, 0, 0);
}

.file-name {
  display: flex;
  align-items: center;
  gap: 11px;
}

.file-icon {
  display: grid;
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  place-items: center;
  border-radius: 8px;
}

.directory-icon {
  color: #df9d3d;
  background: #fff6e8;
}

.document-icon {
  color: #5b83d9;
  background: #edf3ff;
}

.file-name > div:last-child {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.file-name strong {
  color: #344054;
  font-size: 12px;
}

.file-name small {
  color: #9aa4b3;
  font-size: 10px;
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 5px;
}

.file-footer {
  display: flex;
  justify-content: space-between;
  margin-top: 17px;
  color: #9aa4b3;
  font-size: 10px;
}

.editor-toolbar {
  display: flex;
  justify-content: space-between;
  margin-bottom: 12px;
  color: #98a2b3;
  font-size: 11px;
}

.code-editor :deep(textarea) {
  font-family: Consolas, monospace;
  font-size: 12px;
  line-height: 1.65;
}

.upload-content {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 13px;
  padding: 18px 0;
  color: #3867ed;
}

.upload-content strong {
  color: #344054;
  font-size: 13px;
}

.upload-content span {
  color: #9aa4b3;
  font-size: 11px;
}

.upload-content .el-progress {
  width: 100%;
  margin-top: 10px;
}

@media (max-width: 768px) {
  .server-select,
  .server-select .el-select {
    width: 100% !important;
  }

  .file-footer {
    flex-direction: column;
    gap: 7px;
  }
}
</style>
