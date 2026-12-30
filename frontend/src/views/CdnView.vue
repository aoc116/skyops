<template>
  <div class="app-page cdn-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">CDN 管理中心</h1>
        <p class="page-description">
          统一管理 SKYCDN 主控、节点、加速域名、缓存和安全防护
        </p>
      </div>

      <el-button
        :icon="Refresh"
        :loading="loading"
        @click="loadAll"
      >
        刷新数据
      </el-button>
    </div>

    <el-card shadow="never" class="cdn-selector">
      <div class="selector-content">
        <div class="selector-left">
          <div class="cdn-logo">
            <el-icon><Promotion /></el-icon>
          </div>

          <div>
            <strong>SKYCDN 主控</strong>
            <p>
              {{ currentAsset?.name || '请选择 CDN 主控资产' }}
            </p>
          </div>
        </div>

        <div class="selector-actions">
          <el-select
            v-model="assetID"
            filterable
            clearable
            placeholder="选择 SKYCDN 主控"
            style="width: 300px"
            @change="loadAll"
          >
            <el-option
              v-for="item in cdnAssets"
              :key="item.id"
              :label="`${item.name} · ${item.host}`"
              :value="item.id"
            />
          </el-select>

          <el-tag
            v-if="health"
            :type="health.health.online ? 'success' : 'danger'"
          >
            {{ health.health.online ? '主控在线' : '主控异常' }}
          </el-tag>
        </div>
      </div>
    </el-card>

    <template v-if="assetID">
      <el-row :gutter="14" class="cdn-statistics">
        <el-col :xs="12" :sm="6">
          <div class="cdn-stat-card">
            <span>节点总数</span>
            <strong>{{ nodes.length }}</strong>
            <small>已登记节点</small>
          </div>
        </el-col>

        <el-col :xs="12" :sm="6">
          <div class="cdn-stat-card">
            <span>在线节点</span>
            <strong class="success-text">{{ onlineNodes }}</strong>
            <small>在线状态由主控返回</small>
          </div>
        </el-col>

        <el-col :xs="12" :sm="6">
          <div class="cdn-stat-card">
            <span>加速域名</span>
            <strong>{{ domains.length }}</strong>
            <small>主控已登记域名</small>
          </div>
        </el-col>

        <el-col :xs="12" :sm="6">
          <div class="cdn-stat-card">
            <span>SSL 证书</span>
            <strong>{{ certificates.length }}</strong>
            <small>已登记证书</small>
          </div>
        </el-col>
      </el-row>

      <el-card shadow="never" class="cdn-main-card">
        <el-tabs v-model="activeTab">
          <el-tab-pane label="节点监控" name="nodes">
            <div class="tab-heading">
              <div>
                <strong>CDN 节点</strong>
                <p>查看节点在线状态、资源使用情况和线路组</p>
              </div>

              <el-button :icon="Refresh" @click="loadNodes">
                刷新节点
              </el-button>
            </div>

            <el-table
              v-loading="nodesLoading"
              :data="nodes"
              stripe
              empty-text="暂无节点"
            >
              <el-table-column label="节点名称" min-width="170">
                <template #default="{ row }">
                  <div class="node-name">
                    <span
                      class="node-status-dot"
                      :class="{ online: row.online }"
                    />
                    <div>
                      <strong>{{ row.name || row.id }}</strong>
                      <small>{{ row.id }}</small>
                    </div>
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="节点 IP" min-width="150">
                <template #default="{ row }">
                  <span class="mono">{{ row.ip || row.address || '—' }}</span>
                </template>
              </el-table-column>

              <el-table-column label="地区" min-width="110">
                <template #default="{ row }">
                  {{ row.region || '—' }}
                </template>
              </el-table-column>

              <el-table-column label="线路组" min-width="105">
                <template #default="{ row }">
                  <el-tag size="small" effect="plain">
                    {{ row.group || '默认' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="状态" width="100">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="row.online ? 'success' : 'danger'"
                  >
                    {{ row.online ? '在线' : '离线' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="CPU" min-width="145">
                <template #default="{ row }">
                  <div class="metric-cell">
                    <el-progress
                      :percentage="percentage(row.cpu_usage)"
                      :show-text="false"
                      :stroke-width="6"
                      :status="metricStatus(row.cpu_usage)"
                    />
                    <small>{{ percentage(row.cpu_usage) }}%</small>
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="内存" min-width="145">
                <template #default="{ row }">
                  <div class="metric-cell">
                    <el-progress
                      :percentage="percentage(row.memory_usage)"
                      :show-text="false"
                      :stroke-width="6"
                      :status="metricStatus(row.memory_usage)"
                    />
                    <small>{{ percentage(row.memory_usage) }}%</small>
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="带宽" width="110">
                <template #default="{ row }">
                  {{ formatBandwidth(row.bandwidth) }}
                </template>
              </el-table-column>

              <el-table-column label="版本" prop="version" width="110" />
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="加速域名" name="domains">
            <div class="tab-heading">
              <div>
                <strong>加速域名</strong>
                <p>管理域名、回源地址、HTTPS 和线路组</p>
              </div>

              <el-button
                v-if="canWrite"
                type="primary"
                :icon="Plus"
                @click="openCreateDomain"
              >
                添加域名
              </el-button>
            </div>

            <el-table
              v-loading="domainsLoading"
              :data="domains"
              stripe
              empty-text="暂无加速域名"
            >
              <el-table-column label="加速域名" min-width="190">
                <template #default="{ row }">
                  <strong>{{ row.domain }}</strong>
                </template>
              </el-table-column>

              <el-table-column label="回源地址" min-width="190">
                <template #default="{ row }">
                  <span class="mono">
                    {{ row.origin?.address || row.origins?.[0]?.address || '—' }}
                  </span>
                </template>
              </el-table-column>

              <el-table-column label="HTTPS" width="95">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="row.https ? 'success' : 'info'"
                  >
                    {{ row.https ? '已开启' : '未开启' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="线路组" width="115">
                <template #default="{ row }">
                  {{ row.node_group || '默认' }}
                </template>
              </el-table-column>

              <el-table-column label="状态" width="100">
                <template #default="{ row }">
                  <el-tag size="small" type="success">
                    {{ row.status || '未知' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="缓存" width="100">
                <template #default="{ row }">
                  {{ row.cache_status || '默认' }}
                </template>
              </el-table-column>

              <el-table-column
                v-if="canWrite"
                label="操作"
                width="145"
                fixed="right"
              >
                <template #default="{ row }">
                  <el-button
                    link
                    type="primary"
                    @click="openEditDomain(row as CDNDomain)"
                  >
                    编辑
                  </el-button>
                  <el-button
                    link
                    type="danger"
                    @click="deleteDomain(row as CDNDomain)"
                  >
                    删除
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="缓存管理" name="cache">
            <div class="tab-heading">
              <div>
                <strong>缓存刷新与预热</strong>
                <p>支持按域名和完整 URL 执行缓存操作</p>
              </div>
            </div>

            <el-row :gutter="16">
              <el-col :xs="24" :lg="12">
                <div class="cache-panel">
                  <div class="cache-title">
                    <div class="cache-icon purge-icon">
                      <el-icon><Delete /></el-icon>
                    </div>
                    <div>
                      <strong>缓存刷新</strong>
                      <p>清除指定域名或 URL 的缓存</p>
                    </div>
                  </div>

                  <el-form label-position="top">
                    <el-form-item label="刷新范围">
                      <el-radio-group v-model="purgeAll">
                        <el-radio :value="false">指定内容</el-radio>
                        <el-radio :value="true">全部缓存</el-radio>
                      </el-radio-group>
                    </el-form-item>

                    <el-form-item
                      v-if="!purgeAll"
                      label="域名（每行一个）"
                    >
                      <el-input
                        v-model="purgeDomainsText"
                        type="textarea"
                        :rows="4"
                        placeholder="example.com"
                      />
                    </el-form-item>

                    <el-form-item
                      v-if="!purgeAll"
                      label="URL（每行一个，可选）"
                    >
                      <el-input
                        v-model="purgeURLsText"
                        type="textarea"
                        :rows="4"
                        placeholder="https://example.com/index.html"
                      />
                    </el-form-item>

                    <el-button
                      type="primary"
                      :loading="purging"
                      :disabled="!canWrite"
                      @click="purgeCache"
                    >
                      执行缓存刷新
                    </el-button>
                  </el-form>
                </div>
              </el-col>

              <el-col :xs="24" :lg="12">
                <div class="cache-panel">
                  <div class="cache-title">
                    <div class="cache-icon preheat-icon">
                      <el-icon><Download /></el-icon>
                    </div>
                    <div>
                      <strong>缓存预热</strong>
                      <p>提前请求源站内容并建立缓存</p>
                    </div>
                  </div>

                  <el-form label-position="top">
                    <el-form-item label="域名（每行一个）">
                      <el-input
                        v-model="preheatDomainsText"
                        type="textarea"
                        :rows="4"
                        placeholder="example.com"
                      />
                    </el-form-item>

                    <el-form-item label="URL（每行一个）">
                      <el-input
                        v-model="preheatURLsText"
                        type="textarea"
                        :rows="4"
                        placeholder="https://example.com/static/app.css"
                      />
                    </el-form-item>

                    <el-button
                      type="primary"
                      :loading="preheating"
                      :disabled="!canWrite"
                      @click="preheatCache"
                    >
                      执行缓存预热
                    </el-button>
                  </el-form>
                </div>
              </el-col>
            </el-row>

            <el-card
              v-if="cacheResult"
              shadow="never"
              class="cache-result"
            >
              <strong>最近一次任务结果</strong>
              <div class="cache-result-grid">
                <div>
                  <span>已接受</span>
                  <strong>{{ cacheResult.result.accepted }}</strong>
                </div>
                <div>
                  <span>失败</span>
                  <strong>{{ cacheResult.result.failed }}</strong>
                </div>
                <div>
                  <span>任务编号</span>
                  <strong class="mono">
                    {{ cacheResult.result.job_id || '—' }}
                  </strong>
                </div>
              </div>
              <p>{{ cacheResult.result.message }}</p>
            </el-card>
          </el-tab-pane>

          <el-tab-pane label="SSL 证书" name="certs">
            <div class="tab-heading">
              <div>
                <strong>证书列表</strong>
                <p>查看 SKYCDN 主控中的证书状态</p>
              </div>
              <el-button :icon="Refresh" @click="loadCerts">
                刷新
              </el-button>
            </div>

            <el-table
              v-loading="certsLoading"
              :data="certificates"
              stripe
              empty-text="暂无证书"
            >
              <el-table-column label="证书 ID" prop="id" min-width="140" />

              <el-table-column label="域名" min-width="220">
                <template #default="{ row }">
                  {{ row.domains?.join('、') || '—' }}
                </template>
              </el-table-column>

              <el-table-column label="签发机构" prop="issuer" min-width="150" />

              <el-table-column label="状态" width="100">
                <template #default="{ row }">
                  <el-tag size="small" type="success">
                    {{ row.status || '未知' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="到期时间" min-width="170">
                <template #default="{ row }">
                  {{ formatDate(row.expires_at) }}
                </template>
              </el-table-column>

              <el-table-column label="自动续期" width="105">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="row.auto_renew ? 'success' : 'info'"
                  >
                    {{ row.auto_renew ? '已开启' : '未开启' }}
                  </el-tag>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="安全防护" name="protection">
            <div class="tab-heading">
              <div>
                <strong>CDN 安全防护</strong>
                <p>查看和修改 WAF、CC 与限速策略</p>
              </div>

              <el-button
                :icon="Refresh"
                @click="loadProtection"
              >
                刷新配置
              </el-button>
            </div>

            <div v-loading="protectionLoading" class="protection-content">
              <template v-if="protection">
                <div class="protection-section">
                  <div>
                    <strong>全局防护</strong>
                    <p>控制 CDN 全局安全防护状态</p>
                  </div>
                  <el-switch v-model="protection.enabled" />
                </div>

                <el-divider />

                <div class="protection-section">
                  <div>
                    <strong>WAF 防护</strong>
                    <p>启用 Web 应用防火墙规则</p>
                  </div>
                  <el-switch v-model="protection.waf_enabled" />
                </div>

                <el-divider />

                <div class="protection-section">
                  <div>
                    <strong>CC 防御</strong>
                    <p>启用访问频率和异常请求防护</p>
                  </div>
                  <el-switch v-model="protection.cc_enabled" />
                </div>

                <el-divider />

                <el-form
                  label-position="top"
                  class="protection-form"
                >
                  <el-form-item label="访问频率阈值">
                    <el-input-number
                      v-model="protection.rate_limit"
                      :min="0"
                      :max="10000000"
                      :step="10"
                      controls-position="right"
                    />
                    <span class="form-hint">
                      实际计数单位和生效范围以 SKYCDN 主控规则为准
                    </span>
                  </el-form-item>

                  <el-form-item label="人机验证模式">
                    <el-select
                      v-model="protection.challenge_mode"
                      style="width: 240px"
                    >
                      <el-option label="关闭" value="off" />
                      <el-option label="自适应" value="adaptive" />
                      <el-option label="强制验证" value="always" />
                    </el-select>
                  </el-form-item>

                  <el-form-item label="扩展防护配置（JSON）">
                    <el-input
                      v-model="protectionSettingsText"
                      type="textarea"
                      :rows="8"
                      placeholder="{}"
                    />
                  </el-form-item>
                </el-form>

                <el-button
                  type="primary"
                  :loading="protectionSaving"
                  :disabled="!canWrite"
                  @click="saveProtection"
                >
                  保存防护配置
                </el-button>
              </template>

              <el-empty
                v-else
                description="尚未获取防护配置"
              />
            </div>
          </el-tab-pane>
        </el-tabs>
      </el-card>
    </template>

    <el-empty
      v-else
      description="请先选择 SKYCDN 主控资产"
    />

    <el-dialog
      v-model="domainDialog"
      :title="editingDomain ? '编辑加速域名' : '添加加速域名'"
      width="650px"
      destroy-on-close
    >
      <el-form
        ref="domainFormRef"
        :model="domainForm"
        :rules="domainRules"
        label-width="105px"
      >
        <el-form-item label="加速域名" prop="domain">
          <el-input
            v-model="domainForm.domain"
            :disabled="editingDomain"
            placeholder="www.example.com"
          />
        </el-form-item>

        <el-form-item label="回源地址" prop="originAddress">
          <el-input
            v-model="domainForm.originAddress"
            placeholder="origin.example.com 或源站 IP"
          />
        </el-form-item>

        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="回源协议">
              <el-select v-model="domainForm.originProtocol" class="w-full">
                <el-option label="HTTP" value="http" />
                <el-option label="HTTPS" value="https" />
              </el-select>
            </el-form-item>
          </el-col>

          <el-col :span="12">
            <el-form-item label="回源端口">
              <el-input-number
                v-model="domainForm.originPort"
                :min="1"
                :max="65535"
                class="w-full"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="回源权重">
          <el-input-number
            v-model="domainForm.originWeight"
            :min="0"
            :max="10000"
          />
        </el-form-item>

        <el-form-item label="线路组">
          <el-input
            v-model="domainForm.nodeGroup"
            placeholder="默认"
          />
        </el-form-item>

        <el-form-item label="HTTPS">
          <el-switch v-model="domainForm.https" />
        </el-form-item>

        <el-form-item label="备注">
          <el-input v-model="domainForm.remark" maxlength="255" />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="domainDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="domainSaving"
          @click="saveDomain"
        >
          保存
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import {
  ElMessage,
  ElMessageBox,
  type FormInstance,
  type FormRules
} from 'element-plus'
import {
  Refresh,
  Promotion,
  Plus,
  Delete,
  Download
} from '@element-plus/icons-vue'

import {
  assetsAPI,
  cdnAPI,
  type Asset,
  type CDNNode,
  type CDNDomain,
  type CDNCertificate,
  type CDNProtection,
  type CacheResult,
  type CDNOrigin
} from '../api/modules'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const auth = useAuthStore()

const canWrite = computed(() =>
  auth.hasPermission('cdn.write')
)

const cdnAssets = ref<Asset[]>([])
const assetID = ref<number>()

const loading = ref(false)
const health = ref<Awaited<ReturnType<typeof cdnAPI.health>>>()

const nodes = ref<CDNNode[]>([])
const domains = ref<CDNDomain[]>([])
const certificates = ref<CDNCertificate[]>([])

const nodesLoading = ref(false)
const domainsLoading = ref(false)
const certsLoading = ref(false)

const activeTab = ref('nodes')

const domainDialog = ref(false)
const editingDomain = ref(false)
const editingDomainID = ref('')
const domainSaving = ref(false)
const domainFormRef = ref<FormInstance>()

const domainForm = reactive({
  domain: '',
  originAddress: '',
  originProtocol: 'http',
  originPort: 80,
  originWeight: 100,
  nodeGroup: '',
  https: false,
  remark: ''
})

const domainRules: FormRules = {
  domain: [
    { required: true, message: '请输入加速域名', trigger: 'blur' }
  ],
  originAddress: [
    { required: true, message: '请输入回源地址', trigger: 'blur' }
  ]
}

const purgeAll = ref(false)
const purgeDomainsText = ref('')
const purgeURLsText = ref('')
const preheatDomainsText = ref('')
const preheatURLsText = ref('')

const purging = ref(false)
const preheating = ref(false)
const cacheResult = ref<CacheResult>()

const protection = ref<CDNProtection>()
const protectionLoading = ref(false)
const protectionSaving = ref(false)
const protectionSettingsText = ref('{}')

const currentAsset = computed(() =>
  cdnAssets.value.find(item => item.id === assetID.value)
)

const onlineNodes = computed(() =>
  nodes.value.filter(item => item.online).length
)

function percentage(value: number): number {
  if (!Number.isFinite(value)) return 0

  return Math.min(100, Math.max(0, value))
}

function metricStatus(value: number): 'success' | 'warning' | 'exception' | undefined {
  if (value >= 90) return 'exception'
  if (value >= 75) return 'warning'
  return 'success'
}

function formatBandwidth(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0 Mbps'

  if (value >= 1000) {
    return `${(value / 1000).toFixed(2)} Gbps`
  }

  return `${value.toFixed(2)} Mbps`
}

function formatDate(value?: string): string {
  if (!value) return '—'

  const date = new Date(value)

  return Number.isNaN(date.getTime())
    ? '—'
    : date.toLocaleString('zh-CN')
}

function normalizeLines(value: string): string[] {
  return value
    .split(/\r?\n/)
    .map(item => item.trim())
    .filter(Boolean)
}

function resetDomainForm(): void {
  Object.assign(domainForm, {
    domain: '',
    originAddress: '',
    originProtocol: 'http',
    originPort: 80,
    originWeight: 100,
    nodeGroup: '',
    https: false,
    remark: ''
  })
}

async function loadAssets(): Promise<void> {
  const result = await assetsAPI.list({
    page: 1,
    page_size: 100,
    type: 'cdn_master',
    status: 1
  })

  cdnAssets.value = result.items || []

  if (!assetID.value && cdnAssets.value.length > 0) {
    assetID.value = cdnAssets.value[0].id
  }
}

async function loadAll(): Promise<void> {
  if (!assetID.value) return

  loading.value = true

  try {
    await Promise.all([
      loadHealth(),
      loadNodes(),
      loadDomains(),
      loadCerts()
    ])

    if (activeTab.value === 'protection') {
      await loadProtection()
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

async function loadHealth(): Promise<void> {
  if (!assetID.value) return

  health.value = await cdnAPI.health(assetID.value)
}

async function loadNodes(): Promise<void> {
  if (!assetID.value) return

  nodesLoading.value = true

  try {
    const result = await cdnAPI.nodes(assetID.value)
    nodes.value = Array.isArray(result)
      ? result
      : result.items || []
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    nodesLoading.value = false
  }
}

async function loadDomains(): Promise<void> {
  if (!assetID.value) return

  domainsLoading.value = true

  try {
    const result = await cdnAPI.domains(assetID.value)
    domains.value = Array.isArray(result)
      ? result
      : result.items || []
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    domainsLoading.value = false
  }
}

async function loadCerts(): Promise<void> {
  if (!assetID.value) return

  certsLoading.value = true

  try {
    const result = await cdnAPI.certs(assetID.value)
    certificates.value = Array.isArray(result)
      ? result
      : result.items || []
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    certsLoading.value = false
  }
}

function openCreateDomain(): void {
  editingDomain.value = false
  editingDomainID.value = ''
  resetDomainForm()
  domainDialog.value = true
}

function openEditDomain(row: CDNDomain): void {
  editingDomain.value = true
  editingDomainID.value = row.id

  const origin: CDNOrigin =
    row.origins?.[0] || row.origin

  Object.assign(domainForm, {
    domain: row.domain,
    originAddress: origin?.address || '',
    originProtocol: origin?.protocol || 'http',
    originPort: origin?.port || 80,
    originWeight: origin?.weight || 100,
    nodeGroup: row.node_group || '',
    https: row.https,
    remark: row.remark || ''
  })

  domainDialog.value = true
}

async function saveDomain(): Promise<void> {
  if (!assetID.value || !domainFormRef.value) return

  const valid = await domainFormRef.value.validate().catch(() => false)
  if (!valid) return

  const origin: CDNOrigin = {
    address: domainForm.originAddress.trim(),
    protocol: domainForm.originProtocol,
    port: domainForm.originPort,
    weight: domainForm.originWeight,
    enabled: true
  }

  domainSaving.value = true

  try {
    if (editingDomain.value) {
      await cdnAPI.updateDomain(
        assetID.value,
        editingDomainID.value,
        {
          origins: [origin],
          https: domainForm.https,
          node_group: domainForm.nodeGroup,
          remark: domainForm.remark
        }
      )

      ElMessage.success('加速域名更新请求已提交')
    } else {
      await cdnAPI.createDomain(assetID.value, {
        domain: domainForm.domain.trim(),
        origins: [origin],
        https: domainForm.https,
        node_group: domainForm.nodeGroup,
        remark: domainForm.remark
      })

      ElMessage.success('加速域名创建请求已提交')
    }

    domainDialog.value = false
    await loadDomains()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    domainSaving.value = false
  }
}

async function deleteDomain(row: CDNDomain): Promise<void> {
  if (!assetID.value) return

  try {
    await ElMessageBox.confirm(
      `确定删除加速域名 ${row.domain} 吗？`,
      '删除加速域名',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await cdnAPI.deleteDomain(assetID.value, row.id)

    ElMessage.success('删除请求已提交')
    await loadDomains()
  } catch {
    return
  }
}

async function purgeCache(): Promise<void> {
  if (!assetID.value) return

  const domainsToPurge = normalizeLines(purgeDomainsText.value)
  const urlsToPurge = normalizeLines(purgeURLsText.value)

  if (
    !purgeAll.value &&
    domainsToPurge.length === 0 &&
    urlsToPurge.length === 0
  ) {
    ElMessage.warning('请输入需要刷新的域名或 URL')
    return
  }

  if (purgeAll.value) {
    try {
      await ElMessageBox.confirm(
        '这将提交全部缓存刷新请求，可能影响全部加速域名的缓存命中率。确定继续吗？',
        '全部缓存刷新',
        { type: 'warning' }
      )
    } catch {
      return
    }
  }

  purging.value = true

  try {
    cacheResult.value = await cdnAPI.purge(assetID.value, {
      domains: domainsToPurge,
      urls: urlsToPurge,
      all: purgeAll.value
    })

    ElMessage.success('缓存刷新请求已提交')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    purging.value = false
  }
}

async function preheatCache(): Promise<void> {
  if (!assetID.value) return

  const domainsToPreheat = normalizeLines(preheatDomainsText.value)
  const urlsToPreheat = normalizeLines(preheatURLsText.value)

  if (
    domainsToPreheat.length === 0 &&
    urlsToPreheat.length === 0
  ) {
    ElMessage.warning('请输入需要预热的域名或 URL')
    return
  }

  preheating.value = true

  try {
    cacheResult.value = await cdnAPI.preheat(assetID.value, {
      domains: domainsToPreheat,
      urls: urlsToPreheat,
      all: false
    })

    ElMessage.success('缓存预热请求已提交')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    preheating.value = false
  }
}

async function loadProtection(): Promise<void> {
  if (!assetID.value) return

  protectionLoading.value = true

  try {
    const result = await cdnAPI.protection(assetID.value)

    protection.value = {
      ...result.protection,
      settings: result.protection.settings || {}
    }

    protectionSettingsText.value = JSON.stringify(
      protection.value.settings,
      null,
      2
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    protectionLoading.value = false
  }
}

async function saveProtection(): Promise<void> {
  if (!assetID.value || !protection.value) return

  let settings: Record<string, unknown>

  try {
    const parsed: unknown = JSON.parse(
      protectionSettingsText.value || '{}'
    )

    if (
      typeof parsed !== 'object' ||
      parsed === null ||
      Array.isArray(parsed)
    ) {
      throw new Error('防护扩展配置必须为 JSON 对象')
    }

    settings = parsed as Record<string, unknown>
  } catch (error) {
    ElMessage.error(
      error instanceof Error ? error.message : 'JSON 格式错误'
    )
    return
  }

  try {
    await ElMessageBox.confirm(
      '确认将当前 WAF、CC 和限速配置提交至 SKYCDN 主控吗？',
      '保存防护配置',
      { type: 'warning' }
    )
  } catch {
    return
  }

  protectionSaving.value = true

  try {
    await cdnAPI.updateProtection(assetID.value, {
      ...protection.value,
      settings
    })

    ElMessage.success('防护配置更新请求已提交')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    protectionSaving.value = false
  }
}

onMounted(async () => {
  loading.value = true

  try {
    await loadAssets()
    await loadAll()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.cdn-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.cdn-selector,
.cdn-main-card {
  border-color: #e9edf4;
  border-radius: 9px;
}

.selector-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 15px;
}

.selector-left {
  display: flex;
  align-items: center;
  gap: 12px;
}

.cdn-logo {
  display: grid;
  width: 43px;
  height: 43px;
  place-items: center;
  border-radius: 10px;
  background: #edf2ff;
  color: #3867ed;
  font-size: 22px;
}

.selector-left strong {
  color: #344054;
  font-size: 13px;
}

.selector-left p {
  margin: 6px 0 0;
  color: #98a2b3;
  font-size: 10px;
}

.selector-actions {
  display: flex;
  align-items: center;
  gap: 10px;
}

.cdn-statistics {
  row-gap: 12px;
}

.cdn-stat-card {
  display: flex;
  min-height: 112px;
  flex-direction: column;
  gap: 7px;
  padding: 17px;
  border: 1px solid #e9edf4;
  border-radius: 9px;
  background: #fff;
}

.cdn-stat-card > span {
  color: #8f9aab;
  font-size: 11px;
}

.cdn-stat-card strong {
  color: #344054;
  font-size: 25px;
}

.cdn-stat-card small {
  color: #a4adba;
  font-size: 10px;
}

.success-text {
  color: #22a475 !important;
}

.tab-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 15px;
  margin-bottom: 17px;
}

.tab-heading strong {
  color: #344054;
  font-size: 13px;
}

.tab-heading p {
  margin: 6px 0 0;
  color: #9aa4b3;
  font-size: 10px;
}

.node-name {
  display: flex;
  align-items: center;
  gap: 10px;
}

.node-name > div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.node-name strong {
  color: #344054;
  font-size: 12px;
}

.node-name small {
  color: #9aa4b3;
  font-size: 10px;
}

.node-status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #e05a5a;
}

.node-status-dot.online {
  background: #25b27d;
}

.metric-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.metric-cell .el-progress {
  flex: 1;
}

.metric-cell small {
  min-width: 34px;
  color: #7f8a9c;
  font-size: 10px;
}

.cache-panel {
  padding: 19px;
  border: 1px solid #edf0f5;
  border-radius: 9px;
}

.cache-title {
  display: flex;
  align-items: center;
  gap: 11px;
  margin-bottom: 22px;
}

.cache-title strong {
  color: #344054;
  font-size: 13px;
}

.cache-title p {
  margin: 5px 0 0;
  color: #9aa4b3;
  font-size: 10px;
}

.cache-icon {
  display: grid;
  width: 40px;
  height: 40px;
  place-items: center;
  border-radius: 9px;
  font-size: 19px;
}

.purge-icon {
  background: #fff0ed;
  color: #e36b58;
}

.preheat-icon {
  background: #edf4ff;
  color: #477cda;
}

.cache-result {
  margin-top: 16px;
  border-color: #e9edf4;
}

.cache-result > strong {
  font-size: 12px;
}

.cache-result-grid {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 12px;
  margin-top: 16px;
}

.cache-result-grid > div {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.cache-result-grid span {
  color: #9aa4b3;
  font-size: 10px;
}

.cache-result-grid strong {
  color: #344054;
  font-size: 15px;
}

.cache-result p {
  margin-bottom: 0;
  color: #8d98a8;
  font-size: 11px;
}

.protection-content {
  min-height: 250px;
  max-width: 760px;
}

.protection-section {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 7px 0;
}

.protection-section strong {
  color: #344054;
  font-size: 13px;
}

.protection-section p {
  margin: 6px 0 0;
  color: #98a2b3;
  font-size: 10px;
}

.protection-form {
  max-width: 500px;
  margin-top: 23px;
}

.form-hint {
  display: block;
  margin-top: 7px;
  color: #98a2b3;
  font-size: 10px;
}

@media (max-width: 768px) {
  .selector-content,
  .selector-actions {
    align-items: stretch;
    flex-direction: column;
  }

  .selector-actions .el-select {
    width: 100% !important;
  }

  .tab-heading {
    align-items: flex-start;
    flex-direction: column;
  }

  .cache-result-grid {
    grid-template-columns: 1fr;
  }
}
</style>
