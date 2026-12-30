<template>
  <div class="app-page dashboard-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">系统概览</h1>
        <p class="page-description">
          统一查看服务器、管理面板与 CDN 主控资产
        </p>
      </div>

      <el-button
        :loading="loading"
        :icon="Refresh"
        @click="loadDashboard"
      >
        刷新数据
      </el-button>
    </div>

    <div class="welcome-card">
      <div>
        <div class="welcome-eyebrow">UNIFIED MANAGEMENT PLATFORM</div>
        <h2>你好，{{ displayName }}</h2>
        <p>欢迎使用综合管理平台，集中管理你的基础设施资源。</p>
      </div>

      <el-icon class="welcome-icon"><Monitor /></el-icon>
    </div>

    <el-row :gutter="16" class="statistics">
      <el-col
        v-for="item in statistics"
        :key="item.label"
        :xs="12"
        :sm="12"
        :md="6"
      >
        <el-card shadow="never" class="stat-card">
          <div class="stat-content">
            <div>
              <span class="stat-label">{{ item.label }}</span>
              <strong>{{ item.value }}</strong>
              <span class="stat-description">{{ item.description }}</span>
            </div>

            <div class="stat-icon" :class="item.color">
              <el-icon :size="22">
                <component :is="item.icon" />
              </el-icon>
            </div>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-row :gutter="16" class="main-grid">
      <el-col :xs="24" :lg="16">
        <el-card shadow="never" class="content-card">
          <template #header>
            <div class="card-header">
              <div>
                <strong>最近添加的资产</strong>
                <p>展示最近维护的基础设施资源</p>
              </div>

              <el-button
                link
                type="primary"
                @click="router.push('/assets')"
              >
                查看全部
                <el-icon><ArrowRight /></el-icon>
              </el-button>
            </div>
          </template>

          <el-table
            v-loading="loading"
            :data="recentAssets"
            empty-text="暂无资产"
            stripe
          >
            <el-table-column label="资产名称" min-width="180">
              <template #default="{ row }">
                <div class="asset-name">
                  <span class="asset-dot" :class="assetDotClass(row as Asset)" />
                  <div>
                    <strong>{{ row.name }}</strong>
                    <small>{{ row.code }}</small>
                  </div>
                </div>
              </template>
            </el-table-column>

            <el-table-column label="类型" width="125">
              <template #default="{ row }">
                <el-tag size="small" effect="plain">
                  {{ assetTypeName(row.type) }}
                </el-tag>
              </template>
            </el-table-column>

            <el-table-column label="地址" min-width="170">
              <template #default="{ row }">
                <span class="mono">{{ row.host }}</span>
              </template>
            </el-table-column>

            <el-table-column label="状态" width="105">
              <template #default="{ row }">
                <el-tag
                  size="small"
                  :type="healthTagType(row.last_health_status)"
                >
                  {{ healthName(row.last_health_status) }}
                </el-tag>
              </template>
            </el-table-column>
          </el-table>
        </el-card>
      </el-col>

      <el-col :xs="24" :lg="8">
        <el-card shadow="never" class="content-card shortcut-card">
          <template #header>
            <strong>快捷入口</strong>
          </template>

          <div class="shortcut-list">
            <button
              v-for="item in shortcuts"
              :key="item.path"
              class="shortcut-item"
              type="button"
              @click="router.push(item.path)"
            >
              <div class="shortcut-icon" :class="item.color">
                <el-icon :size="19">
                  <component :is="item.icon" />
                </el-icon>
              </div>

              <div class="shortcut-text">
                <strong>{{ item.title }}</strong>
                <span>{{ item.description }}</span>
              </div>

              <el-icon class="shortcut-arrow"><ArrowRight /></el-icon>
            </button>
          </div>
        </el-card>
      </el-col>
    </el-row>

    <el-card shadow="never" class="content-card module-card">
      <template #header>
        <div class="card-header">
          <div>
            <strong>管理模块</strong>
            <p>根据当前账号权限显示可用功能</p>
          </div>
        </div>
      </template>

      <el-row :gutter="14">
        <el-col
          v-for="item in modules"
          :key="item.path"
          :xs="12"
          :sm="8"
          :md="6"
        >
          <button
            class="module-item"
            type="button"
            @click="router.push(item.path)"
          >
            <el-icon :size="25">
              <component :is="item.icon" />
            </el-icon>
            <strong>{{ item.title }}</strong>
            <span>{{ item.description }}</span>
          </button>
        </el-col>
      </el-row>
    </el-card>

    <div class="dashboard-footer">
      <span>综合管理平台</span>
      <span>数据来自当前已授权资产</span>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  Refresh,
  Monitor,
  Platform,
  Key,
  FolderOpened,
  Connection,
  Promotion,
  Document,
  ArrowRight,
  DataBoard
} from '@element-plus/icons-vue'

import { assetsAPI, type Asset } from '../api/modules'
import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const router = useRouter()
const auth = useAuthStore()

const loading = ref(false)
const assets = ref<Asset[]>([])

const displayName = computed(
  () => auth.user?.nickname || auth.user?.username || '管理员'
)

const serverCount = computed(
  () => assets.value.filter(item =>
    ['server', 'cloud'].includes(item.type)
  ).length
)

const panelCount = computed(
  () => assets.value.filter(item => item.type === 'panel').length
)

const cdnCount = computed(
  () => assets.value.filter(item => item.type === 'cdn_master').length
)

const statistics = computed(() => [
  {
    label: '资产总数',
    value: assets.value.length,
    description: '已登记的全部资产',
    icon: Platform,
    color: 'blue'
  },
  {
    label: '服务器',
    value: serverCount.value,
    description: '远程服务器资产',
    icon: Monitor,
    color: 'green'
  },
  {
    label: '管理面板',
    value: panelCount.value,
    description: '宝塔与 1Panel',
    icon: Connection,
    color: 'orange'
  },
  {
    label: 'CDN 主控',
    value: cdnCount.value,
    description: 'SKYCDN 管理资产',
    icon: Promotion,
    color: 'purple'
  }
])

const recentAssets = computed(() =>
  [...assets.value]
    .sort((a, b) =>
      String(b.created_at || '').localeCompare(String(a.created_at || ''))
    )
    .slice(0, 8)
)

const shortcuts = computed(() => [
  {
    title: '资产管理',
    description: '查看与维护服务器',
    path: '/assets',
    icon: Platform,
    color: 'blue',
    permission: 'assets.read'
  },
  {
    title: 'SSH 终端',
    description: '远程执行服务器命令',
    path: '/terminal',
    icon: Monitor,
    color: 'green',
    permission: 'remote.terminal'
  },
  {
    title: '文件管理',
    description: '远程文件上传下载',
    path: '/files',
    icon: FolderOpened,
    color: 'orange',
    permission: 'remote.files.read'
  },
  {
    title: '凭证保险库',
    description: '管理加密访问凭证',
    path: '/credentials',
    icon: Key,
    color: 'purple',
    permission: 'credentials.use'
  }
].filter(item => auth.hasPermission(item.permission)))

const modules = computed(() => [
  {
    title: '资产管理',
    description: '服务器和资源',
    path: '/assets',
    icon: Platform,
    permission: 'assets.read'
  },
  {
    title: '凭证保险库',
    description: '访问凭证管理',
    path: '/credentials',
    icon: Key,
    permission: 'credentials.use'
  },
  {
    title: 'SSH 终端',
    description: '远程终端操作',
    path: '/terminal',
    icon: Monitor,
    permission: 'remote.terminal'
  },
  {
    title: 'SFTP 文件',
    description: '远程文件管理',
    path: '/files',
    icon: FolderOpened,
    permission: 'remote.files.read'
  },
  {
    title: '第三方面板',
    description: '宝塔与 1Panel',
    path: '/panels',
    icon: Connection,
    permission: 'panels.read'
  },
  {
    title: 'CDN 管理',
    description: 'SKYCDN 管理',
    path: '/cdn',
    icon: Promotion,
    permission: 'cdn.read'
  },
  {
    title: '操作审计',
    description: '系统操作记录',
    path: '/audit',
    icon: Document,
    permission: 'audit.read'
  }
].filter(item => auth.hasPermission(item.permission)))

function assetTypeName(type: string): string {
  const map: Record<string, string> = {
    server: '服务器',
    cloud: '云服务器',
    panel: '管理面板',
    cdn_master: 'CDN 主控',
    cdn_node: 'CDN 节点'
  }

  return map[type] || type
}

function healthName(status?: string): string {
  if (status === 'healthy' || status === 'online') {
    return '正常'
  }

  if (status === 'unhealthy' || status === 'offline') {
    return '异常'
  }

  return '未知'
}

function healthTagType(
  status?: string
): 'success' | 'danger' | 'info' {
  if (status === 'healthy' || status === 'online') {
    return 'success'
  }

  if (status === 'unhealthy' || status === 'offline') {
    return 'danger'
  }

  return 'info'
}

function assetDotClass(asset: Asset): string {
  if (asset.last_health_status === 'healthy') {
    return 'dot-online'
  }

  if (asset.last_health_status === 'unhealthy') {
    return 'dot-offline'
  }

  return 'dot-unknown'
}

async function loadDashboard(): Promise<void> {
  loading.value = true

  try {
    const result = await assetsAPI.list({
      page: 1,
      page_size: 100
    })

    assets.value = Array.isArray(result.items)
      ? result.items
      : []
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadDashboard()
})
</script>

<style scoped>
.dashboard-page {
  display: flex;
  flex-direction: column;
  gap: 18px;
}

.welcome-card {
  display: flex;
  align-items: center;
  justify-content: space-between;
  min-height: 156px;
  padding: 28px 32px;
  overflow: hidden;
  border-radius: 11px;
  color: #fff;
  background: linear-gradient(105deg, #24457d, #3867ed);
}

.welcome-eyebrow {
  margin-bottom: 13px;
  color: rgba(255, 255, 255, 0.68);
  font-size: 10px;
  letter-spacing: 1.4px;
}

.welcome-card h2 {
  margin: 0 0 10px;
  font-size: 24px;
}

.welcome-card p {
  margin: 0;
  color: rgba(255, 255, 255, 0.75);
  font-size: 13px;
}

.welcome-icon {
  margin-right: 32px;
  color: rgba(255, 255, 255, 0.2);
  font-size: 90px;
}

.statistics {
  row-gap: 14px;
}

.stat-card {
  height: 120px;
  border-color: #e9edf4;
  border-radius: 9px;
}

.stat-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.stat-content > div:first-child {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.stat-label {
  color: #8995a8;
  font-size: 12px;
}

.stat-content strong {
  color: #202c40;
  font-size: 27px;
}

.stat-description {
  color: #a6afbd;
  font-size: 10px;
}

.stat-icon {
  display: grid;
  width: 43px;
  height: 43px;
  place-items: center;
  border-radius: 10px;
}

.stat-icon.blue,
.shortcut-icon.blue {
  color: #3867ed;
  background: #edf2ff;
}

.stat-icon.green,
.shortcut-icon.green {
  color: #20a36a;
  background: #e9f8f0;
}

.stat-icon.orange,
.shortcut-icon.orange {
  color: #e99a39;
  background: #fff5e7;
}

.stat-icon.purple,
.shortcut-icon.purple {
  color: #8c63dc;
  background: #f3edff;
}

.main-grid {
  row-gap: 16px;
}

.content-card {
  height: 100%;
  border-color: #e9edf4;
  border-radius: 9px;
}

.card-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.card-header strong {
  color: #344054;
  font-size: 14px;
}

.card-header p {
  margin: 6px 0 0;
  color: #a0a9b7;
  font-size: 11px;
}

.asset-name {
  display: flex;
  align-items: center;
  gap: 10px;
}

.asset-name > div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.asset-name strong {
  font-size: 12px;
}

.asset-name small {
  color: #9aa4b3;
  font-size: 10px;
}

.asset-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
}

.dot-online {
  background: #24b47e;
}

.dot-offline {
  background: #e05252;
}

.dot-unknown {
  background: #a0a8b5;
}

.shortcut-list {
  display: flex;
  flex-direction: column;
}

.shortcut-item {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 14px 0;
  border: 0;
  border-bottom: 1px solid #f0f2f6;
  background: transparent;
  text-align: left;
  cursor: pointer;
}

.shortcut-item:last-child {
  border-bottom: 0;
}

.shortcut-icon {
  display: grid;
  width: 38px;
  height: 38px;
  flex: 0 0 38px;
  place-items: center;
  border-radius: 8px;
}

.shortcut-text {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 5px;
}

.shortcut-text strong {
  color: #344054;
  font-size: 12px;
}

.shortcut-text span {
  color: #a0a9b7;
  font-size: 10px;
}

.shortcut-arrow {
  color: #b2bbc8;
}

.module-card {
  margin-top: 0;
}

.module-item {
  display: flex;
  width: 100%;
  min-height: 120px;
  flex-direction: column;
  align-items: flex-start;
  justify-content: center;
  gap: 9px;
  margin-bottom: 12px;
  padding: 16px;
  border: 1px solid #edf0f5;
  border-radius: 8px;
  background: #fff;
  color: #3867ed;
  text-align: left;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s;
}

.module-item:hover {
  border-color: #9eb5ff;
  background: #f8faff;
}

.module-item strong {
  color: #344054;
  font-size: 12px;
}

.module-item span {
  color: #9aa4b3;
  font-size: 10px;
}

.dashboard-footer {
  display: flex;
  justify-content: space-between;
  color: #a2aab7;
  font-size: 10px;
}

@media (max-width: 768px) {
  .welcome-card {
    padding: 22px;
  }

  .welcome-icon {
    display: none;
  }

  .dashboard-footer {
    flex-direction: column;
    gap: 7px;
  }
}
</style>
