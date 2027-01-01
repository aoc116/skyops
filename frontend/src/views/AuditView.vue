<template>
  <div class="app-page audit-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">操作审计</h1>
        <p class="page-description">
          查看用户在 SkyOps 执行的操作及结果
        </p>
      </div>

      <el-button
        :icon="Refresh"
        :loading="loading"
        @click="loadLogs"
      >
        刷新记录
      </el-button>
    </div>

    <div class="audit-notice">
      <el-icon><InfoFilled /></el-icon>
      <span>
        审计记录为只读数据，用于追踪操作行为、访问资产及执行结果。
      </span>
    </div>

    <el-card shadow="never" class="filter-card">
      <div class="filter-grid">
        <div class="filter-item">
          <label>操作用户</label>
          <el-input
            v-model="filters.username"
            placeholder="输入用户名"
            clearable
            @keyup.enter="search"
          />
        </div>

        <div class="filter-item">
          <label>操作类型</label>
          <el-input
            v-model="filters.action"
            placeholder="例如 remote.exec"
            clearable
            @keyup.enter="search"
          />
        </div>

        <div class="filter-item">
          <label>资源类型</label>
          <el-select
            v-model="filters.resource_type"
            clearable
            placeholder="全部资源"
          >
            <el-option label="资产" value="asset" />
            <el-option label="凭证" value="credential" />
            <el-option label="远程操作" value="remote" />
            <el-option label="面板" value="panel" />
            <el-option label="CDN" value="cdn" />
            <el-option label="用户" value="user" />
          </el-select>
        </div>

        <div class="filter-item">
          <label>执行结果</label>
          <el-select
            v-model="filters.result"
            clearable
            placeholder="全部结果"
          >
            <el-option label="成功" value="success" />
            <el-option label="失败" value="failed" />
          </el-select>
        </div>

        <div class="filter-item date-filter">
          <label>开始时间</label>
          <el-date-picker
            v-model="startDate"
            type="datetime"
            placeholder="选择开始时间"
            format="YYYY-MM-DD HH:mm:ss"
            value-format="YYYY-MM-DDTHH:mm:ssZ"
            class="w-full"
          />
        </div>

        <div class="filter-item date-filter">
          <label>结束时间</label>
          <el-date-picker
            v-model="endDate"
            type="datetime"
            placeholder="选择结束时间"
            format="YYYY-MM-DD HH:mm:ss"
            value-format="YYYY-MM-DDTHH:mm:ssZ"
            class="w-full"
          />
        </div>
      </div>

      <div class="filter-actions">
        <el-button type="primary" :icon="Search" @click="search">
          查询
        </el-button>

        <el-button :icon="Refresh" @click="resetFilters">
          重置
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="audit-table-card">
      <div class="table-heading">
        <div>
          <strong>审计记录</strong>
          <span>共 {{ total }} 条记录</span>
        </div>

        <el-tag type="info" effect="plain">
          只读
        </el-tag>
      </div>

      <el-table
        v-loading="loading"
        :data="logs"
        stripe
        row-key="id"
        empty-text="暂无审计记录"
      >
        <el-table-column label="时间" min-width="170">
          <template #default="{ row }">
            <span class="date-text">{{ formatDate(row.created_at) }}</span>
          </template>
        </el-table-column>

        <el-table-column label="操作用户" min-width="125">
          <template #default="{ row }">
            <div class="user-cell">
              <el-avatar :size="27">
                {{ (row.username || '系').slice(0, 1).toUpperCase() }}
              </el-avatar>
              <span>{{ row.username || `用户 #${row.user_id || '系统'}` }}</span>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="操作类型" min-width="190">
          <template #default="{ row }">
            <el-tag size="small" effect="plain">
              {{ actionName(row.action) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="资源类型" width="115">
          <template #default="{ row }">
            {{ resourceName(row.resource_type) }}
          </template>
        </el-table-column>

        <el-table-column label="资源 ID" width="110">
          <template #default="{ row }">
            <span class="mono">{{ row.resource_id || '—' }}</span>
          </template>
        </el-table-column>

        <el-table-column label="请求方式" width="105">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="methodTagType(row.request_method)"
            >
              {{ row.request_method || '—' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="执行结果" width="95">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.result === 'success' ? 'success' : 'danger'"
            >
              {{ row.result === 'success' ? '成功' : '失败' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="来源 IP" min-width="140">
          <template #default="{ row }">
            <span class="mono">{{ row.ip_address || '—' }}</span>
          </template>
        </el-table-column>

        <el-table-column label="操作" width="90" fixed="right">
          <template #default="{ row }">
            <el-button
              link
              type="primary"
              @click="showDetail(row as AuditLog)"
            >
              详情
            </el-button>
          </template>
        </el-table-column>
      </el-table>

      <div class="table-pagination">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next, jumper"
          @change="loadLogs"
        />
      </div>
    </el-card>

    <el-dialog
      v-model="detailDialog"
      title="审计记录详情"
      width="560px"
    >
      <template v-if="selectedLog">
        <el-descriptions
          :column="1"
          border
          label-width="110px"
        >
          <el-descriptions-item label="记录 ID">
            {{ selectedLog.id }}
          </el-descriptions-item>

          <el-descriptions-item label="操作用户">
            {{ selectedLog.username || `用户 #${selectedLog.user_id || '系统'}` }}
          </el-descriptions-item>

          <el-descriptions-item label="操作类型">
            {{ selectedLog.action }}
          </el-descriptions-item>

          <el-descriptions-item label="资源类型">
            {{ selectedLog.resource_type }}
          </el-descriptions-item>

          <el-descriptions-item label="资源 ID">
            {{ selectedLog.resource_id || '—' }}
          </el-descriptions-item>

          <el-descriptions-item label="请求方法">
            {{ selectedLog.request_method || '—' }}
          </el-descriptions-item>

          <el-descriptions-item label="请求路径">
            <span class="mono">{{ selectedLog.request_path || '—' }}</span>
          </el-descriptions-item>

          <el-descriptions-item label="来源 IP">
            {{ selectedLog.ip_address || '—' }}
          </el-descriptions-item>

          <el-descriptions-item label="执行结果">
            <el-tag
              :type="selectedLog.result === 'success' ? 'success' : 'danger'"
            >
              {{ selectedLog.result === 'success' ? '成功' : '失败' }}
            </el-tag>
          </el-descriptions-item>

          <el-descriptions-item label="操作时间">
            {{ formatDate(selectedLog.created_at) }}
          </el-descriptions-item>
        </el-descriptions>

        <div class="sensitive-note">
          <el-icon><Lock /></el-icon>
          <span>
            为保护凭证安全，审计详情不展示密码、Token、API Key 和文件内容。
          </span>
        </div>
      </template>

      <template #footer>
        <el-button @click="detailDialog = false">
          关闭
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage } from 'element-plus'
import {
  Refresh,
  Search,
  InfoFilled,
  Lock
} from '@element-plus/icons-vue'

import {
  auditAPI,
  type AuditLog,
  type AuditQuery
} from '../api/modules'

import { getErrorMessage } from '../api/http'

const loading = ref(false)

const logs = ref<AuditLog[]>([])
const total = ref(0)

const page = ref(1)
const pageSize = ref(20)

const filters = reactive({
  username: '',
  action: '',
  resource_type: '',
  result: ''
})

const startDate = ref('')
const endDate = ref('')

const detailDialog = ref(false)
const selectedLog = ref<AuditLog>()

function formatDate(value: string): string {
  if (!value) return '—'

  const date = new Date(value)

  return Number.isNaN(date.getTime())
    ? '—'
    : date.toLocaleString('zh-CN')
}

function actionName(action: string): string {
  const names: Record<string, string> = {
    'remote.exec': 'SSH 命令执行',
    'remote.terminal.connect': 'SSH 终端连接',
    'remote.terminal.close': 'SSH 终端关闭',
    'remote.files.list': 'SFTP 目录浏览',
    'remote.files.read': 'SFTP 文件读取',
    'remote.files.write': 'SFTP 文件保存',
    'remote.files.upload': 'SFTP 文件上传',
    'remote.files.download': 'SFTP 文件下载',
    'remote.files.mkdir': 'SFTP 创建目录',
    'remote.files.rename': 'SFTP 重命名',
    'remote.files.delete': 'SFTP 删除文件',
    'panels.info': '面板信息查询',
    'panels.health': '面板健康检查',
    'panels.sites.list': '面板网站查询',
    'panels.sites.create': '创建面板网站',
    'panels.sites.delete': '删除面板网站',
    'panels.certs.list': '面板证书查询',
    'panels.services.restart': '面板服务重启',
    'cdn.health': 'CDN 健康检查',
    'cdn.nodes.list': 'CDN 节点查询',
    'cdn.domains.list': 'CDN 域名查询',
    'cdn.domains.create': 'CDN 域名创建',
    'cdn.domains.update': 'CDN 域名更新',
    'cdn.domains.delete': 'CDN 域名删除',
    'cdn.cache.purge': 'CDN 缓存刷新',
    'cdn.cache.preheat': 'CDN 缓存预热',
    'cdn.protection.get': 'CDN 防护查询',
    'cdn.protection.update': 'CDN 防护修改'
  }

  return names[action] || action || '其他操作'
}

function resourceName(value: string): string {
  const names: Record<string, string> = {
    asset: '资产',
    credential: '凭证',
    remote: '远程服务器',
    panel: '第三方面板',
    cdn: 'CDN',
    user: '用户'
  }

  return names[value] || value || '—'
}

function methodTagType(
  method: string
): 'success' | 'warning' | 'danger' | 'info' {
  if (method === 'GET') return 'success'
  if (method === 'POST') return 'warning'
  if (method === 'DELETE') return 'danger'
  return 'info'
}

async function loadLogs(): Promise<void> {
  loading.value = true

  try {
    const query: AuditQuery = {
      page: page.value,
      page_size: pageSize.value,
      username: filters.username || undefined,
      action: filters.action || undefined,
      resource_type: filters.resource_type || undefined,
      result: filters.result || undefined,
      start_time: startDate.value || undefined,
      end_time: endDate.value || undefined
    }

    const result = await auditAPI.list(query)

    logs.value = result.items || []
    total.value = result.total || 0
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function search(): void {
  page.value = 1
  void loadLogs()
}

function resetFilters(): void {
  filters.username = ''
  filters.action = ''
  filters.resource_type = ''
  filters.result = ''

  startDate.value = ''
  endDate.value = ''

  page.value = 1
  void loadLogs()
}

function showDetail(row: AuditLog): void {
  selectedLog.value = row
  detailDialog.value = true
}

onMounted(() => {
  void loadLogs()
})
</script>

<style scoped>
.audit-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.audit-notice {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 13px 16px;
  border: 1px solid #e4eaf4;
  border-radius: 8px;
  background: #f7f9fc;
  color: #7f8ba0;
  font-size: 11px;
}

.audit-notice .el-icon {
  color: #6384c6;
  font-size: 17px;
}

.filter-card,
.audit-table-card {
  border-color: #e9edf4;
  border-radius: 9px;
}

.filter-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(140px, 1fr));
  gap: 15px;
}

.filter-item {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.filter-item label {
  color: #667085;
  font-size: 11px;
}

.filter-item .el-select {
  width: 100%;
}

.filter-actions {
  display: flex;
  gap: 9px;
  margin-top: 18px;
}

.table-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 17px;
}

.table-heading > div {
  display: flex;
  align-items: center;
  gap: 12px;
}

.table-heading strong {
  color: #344054;
  font-size: 14px;
}

.table-heading span {
  color: #98a2b3;
  font-size: 10px;
}

.user-cell {
  display: flex;
  align-items: center;
  gap: 9px;
}

.user-cell span {
  color: #475467;
  font-size: 11px;
}

.date-text {
  color: #667085;
  font-size: 11px;
}

.table-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
}

.sensitive-note {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-top: 18px;
  padding: 12px;
  border-radius: 7px;
  background: #f5f7fb;
  color: #929daf;
  font-size: 10px;
}

@media (max-width: 1000px) {
  .filter-grid {
    grid-template-columns: repeat(2, minmax(140px, 1fr));
  }
}

@media (max-width: 600px) {
  .filter-grid {
    grid-template-columns: 1fr;
  }
}
</style>
