<template>
  <div class="app-page panels-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">第三方面板管理</h1>
        <p class="page-description">
          统一管理宝塔和 1Panel 服务器面板
        </p>
      </div>

      <el-button
        :icon="Refresh"
        :loading="loading"
        @click="loadAll"
      >
        刷新面板数据
      </el-button>
    </div>

    <el-card shadow="never" class="selector-card">
      <div class="selector-content">
        <div class="selector-left">
          <div class="selector-icon">
            <el-icon><Connection /></el-icon>
          </div>

          <div>
            <strong>选择管理面板</strong>
            <p>选择已经登记并绑定 API 凭证的面板资产</p>
          </div>
        </div>

        <el-select
          v-model="assetID"
          filterable
          clearable
          placeholder="选择宝塔或 1Panel"
          style="width: 330px"
          @change="loadAll"
        >
          <el-option
            v-for="item in panelAssets"
            :key="item.id"
            :label="`${item.name} · ${providerName(item.provider)}`"
            :value="item.id"
          />
        </el-select>
      </div>
    </el-card>

    <template v-if="assetID">
      <el-row :gutter="15" class="overview-grid">
        <el-col :xs="24" :md="8">
          <el-card shadow="never" class="overview-card">
            <div class="overview-label">面板类型</div>
            <div class="overview-value">
              {{ providerName(info?.provider || currentAsset?.provider || '') }}
            </div>
            <div class="overview-sub">
              {{ info?.info?.version || '版本信息暂不可用' }}
            </div>
          </el-card>
        </el-col>

        <el-col :xs="24" :md="8">
          <el-card shadow="never" class="overview-card">
            <div class="overview-label">服务器主机</div>
            <div class="overview-value">
              {{ info?.info?.hostname || currentAsset?.host || '—' }}
            </div>
            <div class="overview-sub">
              {{ info?.info?.os || '操作系统信息' }}
            </div>
          </el-card>
        </el-col>

        <el-col :xs="24" :md="8">
          <el-card shadow="never" class="overview-card">
            <div class="overview-label">面板状态</div>
            <div class="overview-value">
              <el-tag
                :type="health?.health.online ? 'success' : 'danger'"
                size="large"
              >
                {{ health?.health.online ? '连接正常' : '连接异常' }}
              </el-tag>
            </div>
            <div class="overview-sub">
              {{ health?.health.message || '尚未检测' }}
            </div>
          </el-card>
        </el-col>
      </el-row>

      <el-card shadow="never" class="capability-card">
        <template #header>
          <div class="section-heading">
            <strong>面板能力</strong>
            <span>由 Provider 实际返回的能力决定</span>
          </div>
        </template>

        <div class="capability-list">
          <div
            v-for="item in capabilityItems"
            :key="item.key"
            class="capability-item"
          >
            <el-icon :class="{ available: capabilityValue(item.key) }">
              <CircleCheckFilled v-if="capabilityValue(item.key)" />
              <CircleCloseFilled v-else />
            </el-icon>

            <span>{{ item.label }}</span>
          </div>
        </div>
      </el-card>

      <el-card shadow="never" class="management-card">
        <el-tabs v-model="activeTab">
          <el-tab-pane label="网站管理" name="sites">
            <div class="tab-toolbar">
              <div>
                <strong>网站列表</strong>
                <span>管理面板中的网站配置</span>
              </div>

              <el-button
                v-if="capabilities?.create_site"
                type="primary"
                :icon="Plus"
                @click="openCreateSite"
              >
                添加网站
              </el-button>
            </div>

            <el-table
              v-loading="sitesLoading"
              :data="sites"
              stripe
              empty-text="暂无网站"
            >
              <el-table-column label="网站" min-width="180">
                <template #default="{ row }">
                  <strong>{{ row.name }}</strong>
                </template>
              </el-table-column>

              <el-table-column label="绑定域名" min-width="230">
                <template #default="{ row }">
                  <div class="domain-tags">
                    <el-tag
                      v-for="domain in row.domains"
                      :key="domain"
                      size="small"
                      effect="plain"
                    >
                      {{ domain }}
                    </el-tag>
                  </div>
                </template>
              </el-table-column>

              <el-table-column label="网站目录" min-width="200">
                <template #default="{ row }">
                  <span class="mono">{{ row.root_path || '—' }}</span>
                </template>
              </el-table-column>

              <el-table-column label="PHP 版本" width="105">
                <template #default="{ row }">
                  {{ row.php_version || '—' }}
                </template>
              </el-table-column>

              <el-table-column label="状态" width="95">
                <template #default="{ row }">
                  <el-tag size="small" type="success">
                    {{ row.status || '未知' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column
                v-if="capabilities?.delete_site"
                label="操作"
                width="90"
              >
                <template #default="{ row }">
                  <el-button
                    link
                    type="danger"
                    @click="deleteSite(row as PanelSite)"
                  >
                    删除
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane label="SSL 证书" name="certs">
            <div class="tab-toolbar">
              <div>
                <strong>证书列表</strong>
                <span>查看证书签发和有效期</span>
              </div>

              <el-button
                :icon="Refresh"
                @click="loadCerts"
              >
                刷新
              </el-button>
            </div>

            <el-table
              v-loading="certsLoading"
              :data="certificates"
              stripe
              empty-text="暂无证书"
            >
              <el-table-column label="证书 ID" prop="id" min-width="130" />

              <el-table-column label="绑定域名" min-width="220">
                <template #default="{ row }">
                  {{ row.domains?.join('、') || '—' }}
                </template>
              </el-table-column>

              <el-table-column label="签发机构" prop="issuer" min-width="160" />

              <el-table-column label="状态" width="100">
                <template #default="{ row }">
                  <el-tag size="small" type="success">
                    {{ row.status || '未知' }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column label="有效期至" min-width="170">
                <template #default="{ row }">
                  {{ formatDate(row.expires_at) }}
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane
            v-if="capabilities?.list_services"
            label="服务管理"
            name="services"
          >
            <div class="tab-toolbar">
              <div>
                <strong>系统服务</strong>
                <span>查看服务状态及执行重启</span>
              </div>
              <el-button :icon="Refresh" @click="loadServices">
                刷新
              </el-button>
            </div>

            <el-table
              v-loading="servicesLoading"
              :data="services"
              stripe
              empty-text="暂无服务数据"
            >
              <el-table-column label="服务名称" prop="name" />
              <el-table-column label="版本" prop="version" />
              <el-table-column label="状态">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="row.status === 'running' ? 'success' : 'warning'"
                  >
                    {{ row.status }}
                  </el-tag>
                </template>
              </el-table-column>
              <el-table-column
                v-if="capabilities?.restart_service"
                label="操作"
              >
                <template #default="{ row }">
                  <el-button
                    link
                    type="primary"
                    @click="restartService(row.name)"
                  >
                    重启
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>

          <el-tab-pane
            v-if="capabilities?.list_containers"
            label="容器管理"
            name="containers"
          >
            <div class="tab-toolbar">
              <div>
                <strong>容器列表</strong>
                <span>查询目标 1Panel 中已有的容器</span>
              </div>
              <el-button :icon="Refresh" @click="loadContainers">
                刷新
              </el-button>
            </div>

            <el-table
              v-loading="containersLoading"
              :data="containers"
              stripe
              empty-text="暂无容器"
            >
              <el-table-column label="容器名称" prop="name" min-width="170" />
              <el-table-column label="容器 ID" prop="id" min-width="150" />
              <el-table-column label="镜像" prop="image" min-width="160" />

              <el-table-column label="状态" width="110">
                <template #default="{ row }">
                  <el-tag
                    size="small"
                    :type="row.running ? 'success' : 'info'"
                  >
                    {{ row.status }}
                  </el-tag>
                </template>
              </el-table-column>

              <el-table-column
                v-if="capabilities?.container_action"
                label="操作"
                width="180"
              >
                <template #default="{ row }">
                  <el-button
                    link
                    type="success"
                    :disabled="row.running"
                    @click="containerAction(row as PanelContainer, 'start')"
                  >
                    启动
                  </el-button>

                  <el-button
                    link
                    type="warning"
                    :disabled="!row.running"
                    @click="containerAction(row as PanelContainer, 'stop')"
                  >
                    停止
                  </el-button>

                  <el-button
                    link
                    type="primary"
                    @click="containerAction(row as PanelContainer, 'restart')"
                  >
                    重启
                  </el-button>
                </template>
              </el-table-column>
            </el-table>
          </el-tab-pane>
        </el-tabs>
      </el-card>
    </template>

    <el-empty
      v-else
      description="请选择需要管理的面板资产"
    />

    <el-dialog
      v-model="siteDialog"
      title="创建网站"
      width="600px"
      destroy-on-close
    >
      <el-form
        ref="siteFormRef"
        :model="siteForm"
        :rules="siteRules"
        label-width="95px"
      >
        <el-form-item label="网站名称" prop="name">
          <el-input v-model="siteForm.name" placeholder="example.com" />
        </el-form-item>

        <el-form-item label="绑定域名" prop="domains">
          <el-select
            v-model="siteForm.domains"
            multiple
            filterable
            allow-create
            default-first-option
            class="w-full"
            placeholder="输入域名后回车"
          />
        </el-form-item>

        <el-form-item label="网站目录" prop="root_path">
          <el-input
            v-model="siteForm.root_path"
            placeholder="/www/wwwroot/example.com"
          />
        </el-form-item>

        <el-form-item label="PHP 版本">
          <el-input
            v-model="siteForm.php_version"
            placeholder="例如 82，静态网站可留空"
          />
        </el-form-item>

        <el-form-item label="监听端口">
          <el-input-number
            v-model="siteForm.port"
            :min="1"
            :max="65535"
          />
        </el-form-item>

        <el-form-item label="网站类型">
          <el-select v-model="siteForm.type" class="w-full">
            <el-option label="PHP" value="PHP" />
            <el-option label="静态网站" value="static" />
          </el-select>
        </el-form-item>

        <el-form-item label="备注">
          <el-input v-model="siteForm.remark" />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="siteDialog = false">取消</el-button>
        <el-button
          type="primary"
          :loading="saving"
          @click="createSite"
        >
          创建网站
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
  Connection,
  Plus,
  CircleCheckFilled,
  CircleCloseFilled
} from '@element-plus/icons-vue'

import {
  assetsAPI,
  panelsAPI,
  type Asset,
  type PanelInfo,
  type PanelHealth,
  type PanelSite,
  type PanelSiteInput,
  type PanelCertificate,
  type PanelService,
  type PanelContainer,
  type PanelCapabilities,
  type PageResult
} from '../api/modules'

import { getErrorMessage } from '../api/http'

const panelAssets = ref<Asset[]>([])
const assetID = ref<number>()

const loading = ref(false)
const saving = ref(false)

const info = ref<PanelInfo>()
const health = ref<PanelHealth>()

const capabilities = ref<PanelCapabilities>()

const sites = ref<PanelSite[]>([])
const certificates = ref<PanelCertificate[]>([])
const services = ref<PanelService[]>([])
const containers = ref<PanelContainer[]>([])

const sitesLoading = ref(false)
const certsLoading = ref(false)
const servicesLoading = ref(false)
const containersLoading = ref(false)

const activeTab = ref('sites')
const siteDialog = ref(false)
const siteFormRef = ref<FormInstance>()

const siteForm = reactive<PanelSiteInput>({
  name: '',
  domains: [],
  root_path: '',
  php_version: '',
  port: 80,
  type: 'PHP',
  remark: ''
})

const siteRules: FormRules = {
  name: [
    { required: true, message: '请输入网站名称', trigger: 'blur' }
  ],
  domains: [
    { required: true, message: '至少绑定一个域名', trigger: 'change' }
  ],
  root_path: [
    { required: true, message: '请输入网站目录', trigger: 'blur' }
  ]
}

const currentAsset = computed(() =>
  panelAssets.value.find(item => item.id === assetID.value)
)

const capabilityItems: Array<{
  key: keyof PanelCapabilities
  label: string
}> = [
  { key: 'system_info', label: '系统信息' },
  { key: 'health_check', label: '健康检查' },
  { key: 'list_sites', label: '网站列表' },
  { key: 'create_site', label: '创建网站' },
  { key: 'delete_site', label: '删除网站' },
  { key: 'list_certificates', label: 'SSL 证书' },
  { key: 'list_services', label: '服务列表' },
  { key: 'restart_service', label: '服务重启' },
  { key: 'list_containers', label: '容器列表' },
  { key: 'container_action', label: '容器启停' }
]

function capabilityValue(key: keyof PanelCapabilities): boolean {
  return capabilities.value?.[key] === true
}

function providerName(value: string): string {
  if (value === 'bt') return '宝塔 BT Panel'
  if (value === '1panel') return '1Panel'
  return value || '未知面板'
}

function normalizeList<T>(
  value: PageResult<T> | T[] | undefined
): T[] {
  if (Array.isArray(value)) return value
  return value?.items || []
}

function formatDate(value?: string): string {
  if (!value) return '—'

  const date = new Date(value)

  return Number.isNaN(date.getTime())
    ? '—'
    : date.toLocaleString('zh-CN')
}

async function loadPanelAssets(): Promise<void> {
  const result = await assetsAPI.list({
    page: 1,
    page_size: 100,
    type: 'panel',
    status: 1
  })

  panelAssets.value = result.items || []

  if (!assetID.value && panelAssets.value.length > 0) {
    assetID.value = panelAssets.value[0].id
  }
}

async function loadAll(): Promise<void> {
  if (!assetID.value) return

  loading.value = true

  try {
    const id = assetID.value

    const [infoResult, healthResult, capabilityResult] =
      await Promise.all([
        panelsAPI.info(id),
        panelsAPI.health(id),
        panelsAPI.capabilities(id)
      ])

    info.value = infoResult
    health.value = healthResult
    capabilities.value = capabilityResult.capabilities

    await Promise.all([
      loadSites(),
      loadCerts()
    ])

    if (capabilities.value.list_services) {
      await loadServices()
    } else {
      services.value = []
    }

    if (capabilities.value.list_containers) {
      await loadContainers()
    } else {
      containers.value = []
    }
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

async function loadSites(): Promise<void> {
  if (!assetID.value) return

  sitesLoading.value = true

  try {
    sites.value = normalizeList(
      await panelsAPI.sites(assetID.value)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    sitesLoading.value = false
  }
}

async function loadCerts(): Promise<void> {
  if (!assetID.value) return

  certsLoading.value = true

  try {
    certificates.value = normalizeList(
      await panelsAPI.certs(assetID.value)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    certsLoading.value = false
  }
}

async function loadServices(): Promise<void> {
  if (!assetID.value) return

  servicesLoading.value = true

  try {
    services.value = normalizeList(
      await panelsAPI.services(assetID.value)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    servicesLoading.value = false
  }
}

async function loadContainers(): Promise<void> {
  if (!assetID.value) return

  containersLoading.value = true

  try {
    containers.value = normalizeList(
      await panelsAPI.containers(assetID.value)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    containersLoading.value = false
  }
}

function openCreateSite(): void {
  Object.assign(siteForm, {
    name: '',
    domains: [],
    root_path: '',
    php_version: '',
    port: 80,
    type: 'PHP',
    remark: ''
  })

  siteDialog.value = true
}

async function createSite(): Promise<void> {
  if (!assetID.value || !siteFormRef.value) return

  const valid = await siteFormRef.value.validate().catch(() => false)
  if (!valid) return

  saving.value = true

  try {
    await panelsAPI.createSite(
      assetID.value,
      { ...siteForm }
    )

    ElMessage.success('网站创建请求已提交')
    siteDialog.value = false

    await loadSites()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function deleteSite(row: PanelSite): Promise<void> {
  if (!assetID.value) return

  try {
    await ElMessageBox.confirm(
      `确定删除网站「${row.name}」吗？`,
      '删除网站',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await panelsAPI.deleteSite(assetID.value, row.id)

    ElMessage.success('删除请求已提交')
    await loadSites()
  } catch {
    return
  }
}

async function restartService(name: string): Promise<void> {
  if (!assetID.value) return

  try {
    await ElMessageBox.confirm(
      `确定重启服务 ${name} 吗？`,
      '服务重启',
      { type: 'warning' }
    )

    await panelsAPI.restartService(assetID.value, name)

    ElMessage.success('服务重启请求已提交')
    await loadServices()
  } catch {
    return
  }
}

async function containerAction(
  row: PanelContainer,
  action: 'start' | 'stop' | 'restart'
): Promise<void> {
  if (!assetID.value) return

  const actionName: Record<typeof action, string> = {
    start: '启动',
    stop: '停止',
    restart: '重启'
  }

  try {
    await ElMessageBox.confirm(
      `确定${actionName[action]}容器「${row.name}」吗？`,
      '容器操作',
      { type: 'warning' }
    )

    await panelsAPI.containerAction(
      assetID.value,
      row.id,
      action
    )

    ElMessage.success(`${actionName[action]}操作已提交`)
    await loadContainers()
  } catch {
    return
  }
}

onMounted(async () => {
  loading.value = true

  try {
    await loadPanelAssets()
    await loadAll()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
})
</script>

<style scoped>
.panels-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.selector-card,
.overview-card,
.capability-card,
.management-card {
  border-color: #e9edf4;
  border-radius: 9px;
}

.selector-content {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 18px;
}

.selector-left {
  display: flex;
  align-items: center;
  gap: 13px;
}

.selector-icon {
  display: grid;
  width: 43px;
  height: 43px;
  place-items: center;
  border-radius: 9px;
  background: #edf2ff;
  color: #3867ed;
  font-size: 21px;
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

.overview-grid {
  row-gap: 14px;
}

.overview-card {
  height: 126px;
}

.overview-label {
  color: #8f9aab;
  font-size: 11px;
}

.overview-value {
  margin-top: 12px;
  color: #344054;
  font-size: 19px;
  font-weight: 650;
}

.overview-sub {
  margin-top: 8px;
  color: #a0a9b7;
  font-size: 10px;
}

.section-heading,
.tab-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.section-heading strong,
.tab-toolbar strong {
  color: #344054;
  font-size: 13px;
}

.section-heading span,
.tab-toolbar span {
  color: #9aa4b3;
  font-size: 10px;
}

.capability-list {
  display: flex;
  flex-wrap: wrap;
  gap: 16px 25px;
}

.capability-item {
  display: flex;
  align-items: center;
  gap: 7px;
  color: #78869a;
  font-size: 11px;
}

.capability-item .el-icon {
  color: #c4cbd5;
}

.capability-item .el-icon.available {
  color: #26aa78;
}

.management-card {
  min-height: 300px;
}

.tab-toolbar {
  margin-bottom: 16px;
}

.tab-toolbar > div {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.domain-tags {
  display: flex;
  flex-wrap: wrap;
  gap: 5px;
}

@media (max-width: 768px) {
  .selector-content {
    align-items: stretch;
    flex-direction: column;
  }

  .selector-content > .el-select {
    width: 100% !important;
  }

  .section-heading,
  .tab-toolbar {
    align-items: flex-start;
    flex-direction: column;
  }
}
</style>
