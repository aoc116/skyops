<template>
  <div class="app-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">资产管理</h1>
        <p class="page-description">
          统一维护服务器、管理面板和 CDN 主控资产
        </p>
      </div>

      <div class="header-actions">
        <el-button
          v-if="auth.hasPermission('hardening.policy.write') || auth.hasPermission('hardening.read')"
          :icon="Setting"
          @click="policiesVisible = true"
        >
          固定端口与白名单策略模板
        </el-button>

        <el-button
          v-if="auth.hasPermission('assets.write')"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          新建资产
        </el-button>
      </div>
    </div>

    <el-card shadow="never" class="filter-card">
      <div class="toolbar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索名称、编码、IP 或地址"
          clearable
          :prefix-icon="Search"
          style="width: 250px"
          @keyup.enter="loadAssets"
          @clear="loadAssets"
        />

        <el-select
          v-model="filters.type"
          clearable
          placeholder="全部资产类型"
          style="width: 160px"
          @change="loadAssets"
        >
          <el-option label="服务器" value="server" />
          <el-option label="云服务器" value="cloud" />
          <el-option label="管理面板" value="panel" />
          <el-option label="CDN 主控" value="cdn_master" />
          <el-option label="CDN 节点" value="cdn_node" />
        </el-select>

        <el-select
          v-model="filters.status"
          clearable
          placeholder="全部状态"
          style="width: 130px"
          @change="loadAssets"
        >
          <el-option label="启用" :value="1" />
          <el-option label="禁用" :value="0" />
        </el-select>

        <el-button type="primary" :icon="Search" @click="loadAssets">
          查询
        </el-button>

        <el-button :icon="Refresh" @click="resetFilters">
          重置
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="table-card">
      <div class="table-heading">
        <div>
          <strong>资产列表</strong>
          <span>共 {{ total }} 项资产</span>
        </div>
      </div>

      <el-table
        v-loading="loading"
        :data="items"
        row-key="id"
        stripe
        empty-text="暂无资产，请先添加服务器或管理面板"
      >
        <el-table-column label="资产信息" min-width="210">
          <template #default="{ row }">
            <div class="asset-info">
              <div class="asset-avatar" :class="typeClass(row.type)">
                <el-icon><component :is="typeIcon(row.type)" /></el-icon>
              </div>

              <div>
                <strong>{{ row.name }}</strong>
                <small>{{ row.code }}</small>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="类型" width="125">
          <template #default="{ row }">
            <el-tag effect="plain" size="small">
              {{ typeName(row.type) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="服务商" width="115">
          <template #default="{ row }">
            {{ providerName(row.provider) }}
          </template>
        </el-table-column>

        <el-table-column label="连接地址" min-width="190">
          <template #default="{ row }">
            <span class="mono">{{ row.host }}<span v-if="row.port">:{{ row.port }}</span></span>
          </template>
        </el-table-column>

        <el-table-column label="凭证" width="100">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.credential_configured || row.credential_id ? 'success' : 'warning'"
            >
              {{ row.credential_configured || row.credential_id ? '已绑定' : '未绑定' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="首次安全加固" min-width="150">
          <template #default="{ row }">
            <div class="hardening-status">
              <el-tag
                size="small"
                :type="hardeningBadgeType(row as Asset)"
              >
                {{ hardeningBadgeLabel(row as Asset) }}
              </el-tag>
              <small>
                {{ hardeningTimes[(row as Asset).id]
                  ? formatHardeningDate(hardeningTimes[(row as Asset).id])
                  : '尚无加固记录' }}
              </small>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="系统指标" min-width="240">
          <template #default="{ row }">
            <template v-if="isLinuxAssetType((row as Asset).type, (row as Asset).metadata)">
              <el-popover
                v-if="(row as Asset).last_metrics"
                placement="left"
                :width="320"
                trigger="hover"
              >
                <template #reference>
                  <div class="metrics-summary" @click="showMetrics(row as Asset)">
                    <div class="metric-summary-line">
                      <span>负载</span>
                      <strong>
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_1m) }}
                        /
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_5m) }}
                        /
                        {{ formatMetricNumber((row as Asset).last_metrics!.load_15m) }}
                      </strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>内存</span>
                      <strong>{{ (row as Asset).last_metrics!.mem_usage_percent.toFixed(1) }}%</strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>硬盘</span>
                      <strong>
                        {{ (row as Asset).last_metrics!.disk_used_gb.toFixed(1) }}
                        /
                        {{ (row as Asset).last_metrics!.disk_total_gb.toFixed(1) }} GB
                      </strong>
                    </div>
                    <div class="metric-summary-line">
                      <span>带宽 ↓ / ↑</span>
                      <strong>
                        {{ formatBandwidth((row as Asset).last_metrics!.net_rx_mbps) }}
                        /
                        {{ formatBandwidth((row as Asset).last_metrics!.net_tx_mbps) }}
                      </strong>
                    </div>
                    <el-button link type="primary" size="small" @click.stop="showMetrics(row as Asset)">
                      详细指标
                    </el-button>
                  </div>
                </template>
                <div class="metrics-popover">
                  <div>运行时间：{{ (row as Asset).last_metrics!.uptime_human }}</div>
                  <div
                    v-for="disk in (row as Asset).last_metrics!.disks"
                    :key="disk.mount"
                  >
                    {{ disk.mount }} · {{ disk.used_gb.toFixed(1) }} / {{ disk.total_gb.toFixed(1) }} GB
                  </div>
                </div>
              </el-popover>

              <el-tooltip
                v-else-if="(row as Asset).metrics_error"
                :content="(row as Asset).metrics_error"
              >
                <span class="metrics-unavailable">在线 · 指标暂不可用</span>
              </el-tooltip>

              <span v-else class="metrics-unavailable">等待首次采集</span>
            </template>

            <span
              v-else-if="isWindowsAssetType((row as Asset).type, (row as Asset).metadata)"
              class="metrics-unavailable"
            >
              —
            </span>

            <span v-else class="metrics-unavailable">不适用</span>
          </template>
        </el-table-column>

        <el-table-column label="健康状态" width="105">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="healthType(row.last_health_status)"
            >
              {{ healthName(row.last_health_status) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="85">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 1 ? 'success' : 'info'"
            >
              {{ row.status === 1 ? '启用' : '禁用' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column
          v-if="auth.hasPermission('assets.write') || auth.hasPermission('assets.read')"
          label="操作"
          width="420"
          fixed="right"
        >
          <template #default="{ row }">
            <div class="action-group">
              <el-button
                v-if="isLinuxAsset(row as Asset) && auth.hasPermission('remote.terminal')"
                link
                type="primary"
                @click="openTerminal(row as Asset)"
              >
                SSH 终端
              </el-button>

              <el-button
                v-if="isLinuxAsset(row as Asset) && auth.hasPermission('remote.files.read')"
                link
                type="primary"
                @click="openFiles(row as Asset)"
              >
                SFTP 文件
              </el-button>

              <el-dropdown
                v-if="isWindowsAsset(row as Asset) && auth.hasPermission('remote.rdp')"
                @command="command => openRDP(row as Asset, String(command))"
              >
                <el-button link type="primary">
                  RDP 桌面
                  <el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="auto">自动选优中转</el-dropdown-item>
                    <el-dropdown-item command="manual">手动指定中转</el-dropdown-item>
                    <el-dropdown-item command="default">资产默认中转</el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>

              <el-button
                v-if="auth.hasPermission('hardening.execute') && isRemoteAsset(row as Asset)"
                link
                :type="isHardened(row as Asset) ? 'success' : 'warning'"
                @click="openHardening(row as Asset)"
              >
                {{ isHardened(row as Asset) ? '加固详情' : '安全加固' }}
              </el-button>

              <el-button
                link
                type="primary"
                :loading="testingID === row.id"
                @click="testAsset(row as Asset)"
              >
                测试
              </el-button>

              <el-button
                link
                type="primary"
                :loading="healthID === row.id"
                @click="checkHealth(row as Asset)"
              >
                健康
              </el-button>

              <el-dropdown
                v-if="auth.hasPermission('assets.write')"
                trigger="click"
                @command="command => handleAction(command, row as Asset)"
              >
                <el-button link type="primary">
                  更多<el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item command="credential">
                      绑定凭证
                    </el-dropdown-item>
                    <el-dropdown-item command="edit">
                      编辑资产
                    </el-dropdown-item>
                    <el-dropdown-item command="delete" divided>
                      删除资产
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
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
          @change="loadAssets"
        />
      </div>
    </el-card>

    <el-dialog
      v-model="assetDialog"
      :title="editing ? '编辑资产' : '新建资产'"
      width="650px"
      destroy-on-close
    >
      <el-form
        ref="assetFormRef"
        :model="assetForm"
        :rules="assetRules"
        label-width="100px"
      >
        <el-form-item label="资产名称" prop="name">
          <el-input v-model="assetForm.name" maxlength="128" />
        </el-form-item>

        <el-form-item label="资产编码" prop="code">
          <el-input
            v-model="assetForm.code"
            maxlength="128"
            :disabled="editing"
          />
        </el-form-item>

        <el-row :gutter="15">
          <el-col :span="12">
            <el-form-item label="资产类型" prop="type">
              <el-select
                v-model="assetForm.type"
                class="w-full"
                :disabled="editing"
              >
                <el-option label="服务器" value="server" />
                <el-option label="云服务器" value="cloud" />
                <el-option label="管理面板" value="panel" />
                <el-option label="CDN 主控" value="cdn_master" />
                <el-option label="CDN 节点" value="cdn_node" />
              </el-select>
            </el-form-item>
          </el-col>

          <el-col :span="12">
            <el-form-item label="服务商">
              <el-select v-model="assetForm.provider" class="w-full">
                <el-option label="通用服务器" value="" />
                <el-option label="宝塔" value="bt" />
                <el-option label="1Panel" value="1panel" />
                <el-option label="SKYCDN" value="skycdn" />
              </el-select>
            </el-form-item>
          </el-col>
        </el-row>

        <el-row :gutter="15">
          <el-col :span="18">
            <el-form-item label="主机地址" prop="host">
              <el-input v-model="assetForm.host" placeholder="IP 或域名" />
            </el-form-item>
          </el-col>

          <el-col :span="6">
            <el-form-item label="端口">
              <el-input-number
                v-model="assetForm.port"
                :min="1"
                :max="65535"
                controls-position="right"
                class="w-full"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="标签">
          <el-select
            v-model="assetForm.tags"
            multiple
            filterable
            allow-create
            default-first-option
            class="w-full"
            placeholder="输入标签后回车"
          />
        </el-form-item>

        <el-form-item label="备注">
          <el-input
            v-model="assetForm.description"
            type="textarea"
            :rows="2"
            maxlength="500"
          />
        </el-form-item>

        <el-form-item label="Metadata">
          <el-input
            v-model="metadataText"
            type="textarea"
            :rows="7"
            placeholder="请输入 JSON 配置"
          />
        </el-form-item>

        <el-form-item label="启用状态">
          <el-switch
            v-model="assetEnabled"
            active-text="启用"
            inactive-text="禁用"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="assetDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="saveAsset"
        >
          保存
        </el-button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="credentialDialog"
      title="绑定资产凭证"
      width="480px"
    >
      <div class="credential-tip">
        <el-icon><Lock /></el-icon>
        <span>凭证由服务端加密保存，前端不会获取密文或明文。</span>
      </div>

      <el-form label-position="top">
        <el-form-item label="选择凭证">
          <el-select
            v-model="selectedCredentialID"
            clearable
            filterable
            class="w-full"
            placeholder="请选择凭证"
          >
            <el-option
              v-for="item in credentials"
              :key="item.id"
              :label="`${item.name}（${item.credential_type}）`"
              :value="item.id"
            />
          </el-select>
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="credentialDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="bindCredential"
        >
          确认绑定
        </el-button>
      </template>
    </el-dialog>

    <HardeningDialog
      v-if="selectedAsset"
      v-model="hardeningVisible"
      :asset="hardeningAsset"
      @completed="handleHardeningCompleted"
    />

    <HardeningPoliciesDrawer
      v-model="policiesVisible"
      @changed="loadHardeningStatuses"
    />

    <el-dialog
      v-model="metricsVisible"
      :title="`${metricsAsset?.name || 'Linux 服务器'} · 系统指标`"
      width="720px"
    >
      <template v-if="metricsDetail">
        <div class="metrics-detail-header">
          <div>
            <small>操作系统</small>
            <strong>{{ metricsDetail.os_pretty }}</strong>
          </div>
          <div>
            <small>内核</small>
            <strong>{{ metricsDetail.kernel }}</strong>
          </div>
          <div>
            <small>运行时间</small>
            <strong>{{ metricsDetail.uptime_human }}</strong>
          </div>
        </div>

        <el-divider content-position="left">CPU 与负载</el-divider>
        <el-row :gutter="12">
          <el-col :span="12">
            <div class="metrics-detail-card">
              <small>CPU 使用率</small>
              <strong>{{ metricsDetail.cpu_usage_percent.toFixed(1) }}%</strong>
              <el-progress :percentage="metricsDetail.cpu_usage_percent" :stroke-width="7" />
              <small>{{ metricsDetail.cpu_cores }} 核 CPU</small>
            </div>
          </el-col>
          <el-col :span="12">
            <div class="metrics-detail-card">
              <small>系统负载</small>
              <strong>{{ metricsDetail.load_1m.toFixed(2) }}</strong>
              <div class="load-breakdown">
                1 分钟 / {{ metricsDetail.load_5m.toFixed(2) }} · {{ metricsDetail.load_15m.toFixed(2) }}
              </div>
            </div>
          </el-col>
        </el-row>

        <el-divider content-position="left">内存</el-divider>
        <div class="metrics-detail-card">
          <div class="metrics-detail-row">
            <strong>
              {{ formatMemory(metricsDetail.mem_used_mb) }}
              /
              {{ formatMemory(metricsDetail.mem_total_mb) }}
            </strong>
            <span>{{ metricsDetail.mem_usage_percent.toFixed(1) }}%</span>
          </div>
          <el-progress :percentage="metricsDetail.mem_usage_percent" :stroke-width="8" />
        </div>

        <el-divider content-position="left">硬盘分区</el-divider>
        <el-table :data="metricsDetail.disks" size="small" max-height="220">
          <el-table-column prop="mount" label="挂载点" min-width="150" />
          <el-table-column label="容量" width="150">
            <template #default="{ row }">
              {{ (row as AssetLinuxDisk).used_gb.toFixed(1) }}
              /
              {{ (row as AssetLinuxDisk).total_gb.toFixed(1) }} GB
            </template>
          </el-table-column>
          <el-table-column label="使用率" min-width="160">
            <template #default="{ row }">
              <el-progress :percentage="(row as AssetLinuxDisk).usage_percent" :stroke-width="7" />
            </template>
          </el-table-column>
        </el-table>

        <el-divider content-position="left">实时网络带宽</el-divider>
        <el-row :gutter="12">
          <el-col :span="12">
            <div class="bandwidth-card">
              <span>↓ 下行接收</span>
              <strong>{{ formatBandwidth(metricsDetail.net_rx_mbps) }}</strong>
            </div>
          </el-col>
          <el-col :span="12">
            <div class="bandwidth-card">
              <span>↑ 上行发送</span>
              <strong>{{ formatBandwidth(metricsDetail.net_tx_mbps) }}</strong>
            </div>
          </el-col>
        </el-row>

        <div class="metrics-collected-at">
          最近采集：{{ formatHardeningDate(metricsDetail.collected_at) }}
        </div>
      </template>

      <el-empty v-else description="当前没有可展示的 Linux 系统指标" />
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'
import {
  Search,
  Refresh,
  Plus,
  Platform,
  Monitor,
  Connection,
  Promotion,
  ArrowDown,
  Lock,
  Setting
} from '@element-plus/icons-vue'

import HardeningDialog from '../components/HardeningDialog.vue'
import HardeningPoliciesDrawer from '../components/HardeningPoliciesDrawer.vue'
import {
  hardeningAPI,
  type HardeningJob
} from '../api/hardening'

import {
  assetsAPI,
  credentialsAPI,
  type Asset,
  type AssetInput,
  type CredentialMetadata
} from '../api/modules'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'
import {
  assetMetricsAPI,
  isLinuxAssetType,
  isWindowsAssetType,
  formatMemory,
  formatBandwidth,
  formatMetricNumber,
  type AssetLinuxMetrics,
  type AssetLinuxDisk
} from '../api/assets'

const auth = useAuthStore()
const router = useRouter()

const hardeningVisible = ref(false)
const policiesVisible = ref(false)
const selectedAsset = ref<Asset>()
const hardeningStatuses = ref<Record<number, string>>({})
const hardeningTimes = ref<Record<number, string>>({})
const metricsVisible = ref(false)
const metricsAsset = ref<Asset>()
const metricsDetail = ref<AssetLinuxMetrics>()

const hardeningAsset = computed(() => {
  const asset = selectedAsset.value
  if (!asset) {
    return {
      id: 0,
      name: '',
      type: 'server',
      host: ''
    }
  }

  const group = typeof asset.metadata?.group === 'string'
    ? asset.metadata.group
    : asset.tags?.[0] || ''

  return {
    id: asset.id,
    name: asset.name,
    type: asset.type,
    host: asset.host,
    port: asset.port,
    group_name: group,
    metadata: asset.metadata
  }
})

const loading = ref(false)
const saving = ref(false)
const testingID = ref(0)
const healthID = ref(0)

const items = ref<Asset[]>([])
const credentials = ref<CredentialMetadata[]>([])
const total = ref(0)

const page = ref(1)
const pageSize = ref(20)

const filters = reactive({
  keyword: '',
  type: '',
  status: undefined as number | undefined
})

const assetDialog = ref(false)
const credentialDialog = ref(false)
const editing = ref(false)
const assetFormRef = ref<FormInstance>()

const currentAssetID = ref(0)
const selectedCredentialID = ref<number | null>(null)

const assetForm = reactive<AssetInput>({
  name: '',
  code: '',
  type: 'server',
  provider: '',
  host: '',
  port: 22,
  description: '',
  metadata: {},
  tags: [],
  status: 1
})

const metadataText = ref('{}')
const assetEnabled = ref(true)

const assetRules: FormRules = {
  name: [
    { required: true, message: '请输入资产名称', trigger: 'blur' }
  ],
  code: [
    { required: true, message: '请输入资产编码', trigger: 'blur' },
    {
      pattern: /^[a-zA-Z0-9_-]+$/,
      message: '编码只能使用字母、数字、下划线和连字符',
      trigger: 'blur'
    }
  ],
  type: [
    { required: true, message: '请选择资产类型', trigger: 'change' }
  ],
  host: [
    { required: true, message: '请输入主机地址', trigger: 'blur' }
  ]
}

function typeName(type: string): string {
  const map: Record<string, string> = {
    server: '服务器',
    cloud: '云服务器',
    panel: '管理面板',
    cdn_master: 'CDN 主控',
    cdn_node: 'CDN 节点'
  }

  return map[type] || type
}

function providerName(provider: string): string {
  const map: Record<string, string> = {
    bt: '宝塔',
    '1panel': '1Panel',
    skycdn: 'SKYCDN'
  }

  return map[provider] || '通用'
}

function typeIcon(type: string) {
  if (type === 'panel') return Connection
  if (type.startsWith('cdn')) return Promotion
  if (type === 'server' || type === 'cloud') return Monitor
  return Platform
}

function typeClass(type: string): string {
  if (type === 'panel') return 'icon-orange'
  if (type.startsWith('cdn')) return 'icon-purple'
  return 'icon-blue'
}

function healthName(status?: string): string {
  if (status === 'healthy' || status === 'online') return '正常'
  if (status === 'unhealthy' || status === 'offline') return '异常'
  return '未知'
}

function healthType(status?: string): 'success' | 'danger' | 'info' {
  if (status === 'healthy' || status === 'online') return 'success'
  if (status === 'unhealthy' || status === 'offline') return 'danger'
  return 'info'
}

async function loadAssets(): Promise<void> {
  loading.value = true

  try {
    const result = await assetsAPI.list({
      page: page.value,
      page_size: pageSize.value,
      keyword: filters.keyword || undefined,
      type: filters.type || undefined,
      status: filters.status
    })

    items.value = Array.isArray(result.items) ? result.items : []
    total.value = result.total || 0
    await loadHardeningStatuses()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function isWindowsAsset(asset: Asset): boolean {
  const type = asset.type.toLowerCase()
  const os = String(asset.metadata?.os || asset.metadata?.os_type || '').toLowerCase()
  return type.includes('windows') || type.includes('rdp') || os === 'windows'
}

function isLinuxAsset(asset: Asset): boolean {
  return ['server', 'cloud'].includes(asset.type) && !isWindowsAsset(asset)
}

function isRemoteAsset(asset: Asset): boolean {
  return isLinuxAsset(asset) || isWindowsAsset(asset)
}

function isHardened(asset: Asset): boolean {
  return hardeningStatuses.value[asset.id] === 'confirmed'
}

function hardeningBadgeLabel(asset: Asset): string {
  const status = hardeningStatuses.value[asset.id] || ''
  if (status === 'confirmed') return '已加固'
  if (status === 'staging') return '加固中'
  if (status === 'verifying') return '等待验证'
  if (status === 'rolled_back') return '已回滚'
  if (status === 'failed') return '加固失败'
  if (!isRemoteAsset(asset)) return '不适用'
  return '待首次加固'
}

function hardeningBadgeType(
  asset: Asset
): 'success' | 'warning' | 'danger' | 'info' {
  const status = hardeningStatuses.value[asset.id] || ''
  if (status === 'confirmed') return 'success'
  if (status === 'staging' || status === 'verifying') return 'warning'
  if (status === 'failed' || status === 'rolled_back') return 'danger'
  return 'info'
}

function formatHardeningDate(value?: string): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleString('zh-CN')
}

async function loadHardeningStatuses(): Promise<void> {
  if (!auth.hasPermission('hardening.read')) return

  const remoteAssets = items.value.filter(isRemoteAsset)
  await Promise.allSettled(
    remoteAssets.map(async asset => {
      const result = await hardeningAPI.jobs(asset.id, { page: 1, page_size: 1 })
      const latest = result.items?.[0]
      if (!latest) return
      hardeningStatuses.value = {
        ...hardeningStatuses.value,
        [asset.id]: latest.status
      }
      hardeningTimes.value = {
        ...hardeningTimes.value,
        [asset.id]: latest.confirmed_at || latest.created_at
      }
    })
  )
}

function openTerminal(asset: Asset): void {
  void router.push(`/assets/${asset.id}/terminal`)
}

function openFiles(asset: Asset): void {
  void router.push(`/assets/${asset.id}/files`)
}

function openRDP(asset: Asset, mode: string): void {
  void router.push({
    path: `/assets/${asset.id}/rdp`,
    query: { relayMode: mode }
  })
}

function openHardening(asset: Asset): void {
  if (!auth.hasPermission('hardening.execute')) {
    ElMessage.error('没有安全加固执行权限')
    return
  }

  selectedAsset.value = asset
  hardeningVisible.value = true
}

async function handleHardeningCompleted(job: HardeningJob): Promise<void> {
  hardeningStatuses.value = {
    ...hardeningStatuses.value,
    [job.asset_id]: job.status
  }
  await loadAssets()
}

function resetFilters(): void {
  filters.keyword = ''
  filters.type = ''
  filters.status = undefined
  page.value = 1
  void loadAssets()
}

function resetForm(): void {
  Object.assign(assetForm, {
    name: '',
    code: '',
    type: 'server',
    provider: '',
    host: '',
    port: 22,
    description: '',
    metadata: {},
    tags: [],
    status: 1
  })

  metadataText.value = '{}'
  assetEnabled.value = true
}

function openCreate(): void {
  editing.value = false
  resetForm()
  assetDialog.value = true
}

function openEdit(row: Asset): void {
  editing.value = true

  Object.assign(assetForm, {
    name: row.name,
    code: row.code,
    type: row.type,
    provider: row.provider,
    host: row.host,
    port: row.port || 22,
    description: row.description || '',
    metadata: row.metadata || {},
    tags: [...(row.tags || [])],
    status: row.status
  })

  metadataText.value = JSON.stringify(row.metadata || {}, null, 2)
  assetEnabled.value = row.status === 1
  currentAssetID.value = row.id

  assetDialog.value = true
}

async function saveAsset(): Promise<void> {
  if (!assetFormRef.value) return

  const valid = await assetFormRef.value.validate().catch(() => false)
  if (!valid) return

  let metadata: Record<string, unknown>

  try {
    const parsed: unknown = JSON.parse(metadataText.value || '{}')

    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      throw new Error('Metadata 必须是 JSON 对象')
    }

    metadata = parsed as Record<string, unknown>
  } catch (error) {
    ElMessage.error(
      error instanceof Error ? error.message : 'Metadata JSON 格式错误'
    )
    return
  }

  const payload: AssetInput = {
    ...assetForm,
    name: assetForm.name.trim(),
    code: assetForm.code.trim(),
    host: assetForm.host.trim(),
    metadata,
    status: assetEnabled.value ? 1 : 0
  }

  saving.value = true

  try {
    if (editing.value) {
      await assetsAPI.update(currentAssetID.value, payload)
      ElMessage.success('资产更新成功')
    } else {
      await assetsAPI.create(payload)
      ElMessage.success('资产创建成功')
    }

    assetDialog.value = false
    await loadAssets()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

function showMetrics(asset: Asset): void {
  if (!isLinuxAssetType(asset.type, asset.metadata)) {
    return
  }

  metricsAsset.value = asset
  metricsDetail.value = asset.last_metrics || undefined
  metricsVisible.value = true
}

async function testAsset(row: Asset): Promise<void> {
  testingID.value = row.id

  try {
    const result = await assetMetricsAPI.healthCheck(row.id)

    row.last_health_status = result.success || result.online ? 'healthy' : 'unhealthy'

    if (isLinuxAssetType(row.type, row.metadata)) {
      if (result.linux_metrics) {
        row.last_metrics = result.linux_metrics
        row.last_metrics_at = result.metrics_collected_at || result.linux_metrics.collected_at
        row.metrics_error = ''
      } else {
        row.metrics_error = result.metrics_error || '本次未取得 Linux 系统指标'
      }
    } else {
      row.last_metrics = null
      row.metrics_error = ''
    }

    ElMessage({
      type: result.success || result.online ? 'success' : 'warning',
      message: result.message || (
        result.success || result.online
          ? `探测成功，RTT ${result.latency_ms} ms`
          : '资产连接失败'
      )
    })
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    testingID.value = 0
  }
}

async function checkHealth(row: Asset): Promise<void> {
  healthID.value = row.id

  try {
    const result = await assetsAPI.health(row.id)

    ElMessage.info(`资产健康状态：${result.status || '未知'}`)
    await loadAssets()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    healthID.value = 0
  }
}

async function openCredential(row: Asset): Promise<void> {
  currentAssetID.value = row.id
  selectedCredentialID.value = row.credential_id

  try {
    credentials.value = await credentialsAPI.list()
    credentialDialog.value = true
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

async function bindCredential(): Promise<void> {
  saving.value = true

  try {
    await assetsAPI.bindCredential(
      currentAssetID.value,
      selectedCredentialID.value
    )

    ElMessage.success('凭证绑定成功')
    credentialDialog.value = false

    await loadAssets()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function deleteAsset(row: Asset): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除资产「${row.name}」吗？该操作不可撤销。`,
      '删除资产',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await assetsAPI.delete(row.id)
    ElMessage.success('资产已删除')

    await loadAssets()
  } catch {
    return
  }
}

function handleAction(command: string, row: Asset): void {
  if (command === 'edit') {
    openEdit(row)
  } else if (command === 'delete') {
    void deleteAsset(row)
  } else if (command === 'credential') {
    void openCredential(row)
  }
}

onMounted(() => {
  void loadAssets()
})
</script>

<style scoped>
.filter-card,
.table-card {
  margin-bottom: 16px;
  border-color: #e9edf4;
  border-radius: 9px;
}

.toolbar {
  margin: 0;
}

.table-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 16px;
}

.table-heading > div {
  display: flex;
  align-items: center;
  gap: 13px;
}

.table-heading strong {
  color: #344054;
  font-size: 14px;
}

.table-heading span {
  color: #9aa4b3;
  font-size: 11px;
}

.asset-info {
  display: flex;
  align-items: center;
  gap: 11px;
}

.asset-info > div:last-child {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.asset-info strong {
  color: #344054;
  font-size: 12px;
}

.asset-info small {
  color: #9aa4b3;
  font-size: 10px;
}

.asset-avatar {
  display: grid;
  width: 35px;
  height: 35px;
  flex: 0 0 35px;
  place-items: center;
  border-radius: 8px;
}

.icon-blue {
  color: #3867ed;
  background: #edf2ff;
}

.icon-orange {
  color: #df9639;
  background: #fff5e8;
}

.icon-purple {
  color: #8960d9;
  background: #f3edff;
}

.header-actions {
  display: flex;
  gap: 9px;
}

.hardening-status {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 5px;
}

.hardening-status small {
  color: #9ba5b4;
  font-size: 11px;
}

.metrics-summary {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 4px 0;
  cursor: pointer;
}

.metric-summary-line {
  display: flex;
  justify-content: space-between;
  gap: 8px;
  font-size: 10px;
}

.metric-summary-line span {
  color: #929eae;
}

.metric-summary-line strong {
  color: #344054;
  font-size: 10px;
  font-weight: 600;
}

.metrics-unavailable {
  color: #a0a9b6;
  font-size: 10px;
}

.metrics-popover {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}

.metrics-detail-header {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
  padding: 15px;
  border-radius: 8px;
  background: #f6f8fc;
}

.metrics-detail-header > div {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.metrics-detail-header small,
.metrics-detail-card > small {
  color: #929eae;
  font-size: 10px;
}

.metrics-detail-header strong {
  color: #344054;
  font-size: 12px;
  overflow-wrap: anywhere;
}

.metrics-detail-card {
  padding: 14px;
  border: 1px solid #e9edf3;
  border-radius: 8px;
}

.metrics-detail-card > strong {
  display: block;
  margin: 10px 0;
  color: #344054;
  font-size: 23px;
}

.metrics-detail-row {
  display: flex;
  justify-content: space-between;
  margin-bottom: 12px;
  font-size: 12px;
}

.load-breakdown {
  margin-top: 8px;
  color: #929eae;
  font-size: 10px;
}

.bandwidth-card {
  display: flex;
  flex-direction: column;
  gap: 10px;
  padding: 15px;
  border-radius: 8px;
  background: #f6f8fc;
}

.bandwidth-card span {
  color: #929eae;
  font-size: 10px;
}

.bandwidth-card strong {
  color: #20a879;
  font-size: 20px;
}

.metrics-collected-at {
  margin-top: 16px;
  color: #9aa4b3;
  font-size: 10px;
  text-align: right;
}

.action-group {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 4px;
}

.table-pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 20px;
}

.credential-tip {
  display: flex;
  align-items: center;
  gap: 9px;
  margin-bottom: 23px;
  padding: 13px;
  border-radius: 7px;
  background: #f0f5ff;
  color: #5374b8;
  font-size: 12px;
}

@media (max-width: 768px) {
  .toolbar > .el-input,
  .toolbar > .el-select {
    width: 100% !important;
  }

  .action-group {
    flex-wrap: wrap;
  }
}
</style>
