<template>
  <div class="app-page relays-page">
    <div class="page-header">
      <div>
        <h1 class="page-title">中转加速节点</h1>
        <p class="page-description">
          管理全球多地域 guacd 中转节点，自动选择健康且低延迟的线路
        </p>
      </div>

      <div class="header-actions">
        <el-button
          :icon="Refresh"
          :loading="batchProbing"
          @click="probeAll"
        >
          全部测速
        </el-button>

        <el-button
          v-if="auth.hasPermission('relay.write')"
          type="primary"
          :icon="Plus"
          @click="openCreate"
        >
          添加中转节点
        </el-button>
      </div>
    </div>

    <el-row :gutter="14" class="statistics">
      <el-col :xs="12" :md="6">
        <div class="stat-card">
          <span>节点总数</span>
          <strong>{{ nodes.length }}</strong>
          <small>已登记节点</small>
        </div>
      </el-col>

      <el-col :xs="12" :md="6">
        <div class="stat-card">
          <span>健康节点</span>
          <strong class="success-text">{{ healthyCount }}</strong>
          <small>可以参与选优</small>
        </div>
      </el-col>

      <el-col :xs="12" :md="6">
        <div class="stat-card">
          <span>平均 RTT</span>
          <strong>{{ averageLatency }}</strong>
          <small>已探测健康节点</small>
        </div>
      </el-col>

      <el-col :xs="12" :md="6">
        <div class="stat-card">
          <span>当前连接</span>
          <strong>{{ totalConnections }}</strong>
          <small>已占用并发会话</small>
        </div>
      </el-col>
    </el-row>

    <el-card shadow="never" class="relay-table-card">
      <div class="toolbar">
        <el-input
          v-model="filters.keyword"
          placeholder="搜索节点名称、地址"
          clearable
          :prefix-icon="Search"
          style="width: 230px"
          @keyup.enter="loadNodes"
        />

        <el-select
          v-model="filters.region"
          clearable
          placeholder="全部地域"
          style="width: 155px"
          @change="loadNodes"
        >
          <el-option
            v-for="region in regions"
            :key="region"
            :label="region"
            :value="region"
          />
        </el-select>

        <el-select
          v-model="filters.line_tag"
          clearable
          placeholder="全部线路"
          style="width: 150px"
          @change="loadNodes"
        >
          <el-option
            v-for="line in lines"
            :key="line"
            :label="line"
            :value="line"
          />
        </el-select>

        <el-select
          v-model="filters.status"
          clearable
          placeholder="全部状态"
          style="width: 130px"
          @change="loadNodes"
        >
          <el-option label="启用" :value="1" />
          <el-option label="停用" :value="0" />
        </el-select>

        <el-button type="primary" :icon="Search" @click="loadNodes">
          查询
        </el-button>
      </div>

      <div class="table-title">
        <strong>中转节点列表</strong>
        <span>共 {{ total }} 个节点</span>
      </div>

      <el-table
        v-loading="loading"
        :data="nodes"
        row-key="id"
        stripe
        empty-text="暂无中转节点，请先添加 guacd 节点"
      >
        <el-table-column label="节点信息" min-width="180">
          <template #default="{ row }">
            <div class="relay-name">
              <span
                class="relay-dot"
                :class="{ healthy: row.health_status === 'healthy' }"
              />
              <div>
                <strong>{{ row.name }}</strong>
                <small>#{{ row.id }} · {{ row.region }}</small>
              </div>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="连接地址" min-width="175">
          <template #default="{ row }">
            <span class="mono">{{ row.address }}:{{ row.port }}</span>
          </template>
        </el-table-column>

        <el-table-column label="线路标签" min-width="110">
          <template #default="{ row }">
            <el-tag size="small" effect="plain">
              {{ row.line_tag || '默认' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="协议" width="130">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.protocol_mode === 'guacd_tls' ? 'success' : 'info'"
            >
              {{ row.protocol_mode === 'guacd_tls' ? '远程 TLS' : '本地 Loopback' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="健康状态" width="100">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="healthType(row.health_status)"
            >
              {{ healthName(row.health_status) }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column label="RTT 延迟" width="110">
          <template #default="{ row }">
            <span
              class="latency"
              :class="latencyClass(row.latency_ms)"
            >
              {{ row.latency_ms >= 0 ? `${row.latency_ms} ms` : '—' }}
            </span>
          </template>
        </el-table-column>

        <el-table-column label="并发占用" min-width="135">
          <template #default="{ row }">
            <div class="connection-cell">
              <div class="progress">
                <span
                  :style="{
                    width: `${connectionPercentage(row as RelayNode)}%`
                  }"
                />
              </div>
              <small>
                {{ row.active_connections }}/{{ row.max_connections }}
              </small>
            </div>
          </template>
        </el-table-column>

        <el-table-column label="优先级 / 权重" width="120">
          <template #default="{ row }">
            <span class="muted">
              {{ row.priority }} / {{ row.weight }}
            </span>
          </template>
        </el-table-column>

        <el-table-column label="状态" width="85">
          <template #default="{ row }">
            <el-tag
              size="small"
              :type="row.status === 1 ? 'success' : 'info'"
            >
              {{ row.status === 1 ? '启用' : '停用' }}
            </el-tag>
          </template>
        </el-table-column>

        <el-table-column
          v-if="auth.hasPermission('relay.write')"
          label="操作"
          min-width="190"
          fixed="right"
        >
          <template #default="{ row }">
            <div class="action-buttons">
              <el-button
                link
                type="primary"
                :loading="probingID === row.id"
                @click="probeNode(row as RelayNode)"
              >
                测速
              </el-button>

              <el-button
                link
                type="primary"
                @click="openEdit(row as RelayNode)"
              >
                编辑
              </el-button>

              <el-dropdown
                @command="command => handleAction(command, row as RelayNode)"
              >
                <el-button link type="primary">
                  更多
                  <el-icon><ArrowDown /></el-icon>
                </el-button>

                <template #dropdown>
                  <el-dropdown-menu>
                    <el-dropdown-item
                      :command="row.status === 1 ? 'disable' : 'enable'"
                    >
                      {{ row.status === 1 ? '停用节点' : '启用节点' }}
                    </el-dropdown-item>

                    <el-dropdown-item command="delete" divided>
                      删除节点
                    </el-dropdown-item>
                  </el-dropdown-menu>
                </template>
              </el-dropdown>
            </div>
          </template>
        </el-table-column>
      </el-table>

      <div class="pagination">
        <el-pagination
          v-model:current-page="page"
          v-model:page-size="pageSize"
          :total="total"
          :page-sizes="[10, 20, 50, 100]"
          layout="total, sizes, prev, pager, next"
          @change="loadNodes"
        />
      </div>
    </el-card>

    <el-card shadow="never" class="selection-card">
      <template #header>
        <strong>中转选优规则</strong>
      </template>

      <div class="selection-rules">
        <div>
          <span class="rule-number">01</span>
          <div>
            <strong>健康状态过滤</strong>
            <small>只允许启用、探测健康且容量未满的节点参加选优。</small>
          </div>
        </div>

        <div>
          <span class="rule-number">02</span>
          <div>
            <strong>RTT 延迟排序</strong>
            <small>优先选择探测 RTT 较低的中转节点。</small>
          </div>
        </div>

        <div>
          <span class="rule-number">03</span>
          <div>
            <strong>优先级与权重</strong>
            <small>延迟相同时，优先级较高的节点优先，再比较权重。</small>
          </div>
        </div>
      </div>
    </el-card>

    <el-dialog
      v-model="dialogVisible"
      :title="editing ? '编辑中转节点' : '添加中转节点'"
      width="650px"
      destroy-on-close
    >
      <el-alert
        type="warning"
        :closable="false"
        show-icon
        title="安全要求"
        description="本地模式只允许 127.0.0.1 或 ::1。跨公网中转必须使用 TLS，禁止远程明文 guacd。"
        class="dialog-alert"
      />

      <el-form
        ref="formRef"
        :model="form"
        :rules="rules"
        label-width="105px"
      >
        <el-form-item label="节点名称" prop="name">
          <el-input
            v-model="form.name"
            maxlength="128"
            placeholder="例如：美国洛杉矶中转 01"
          />
        </el-form-item>

        <el-row :gutter="12">
          <el-col :span="12">
            <el-form-item label="地域" prop="region">
              <el-input
                v-model="form.region"
                placeholder="美国洛杉矶"
              />
            </el-form-item>
          </el-col>

          <el-col :span="12">
            <el-form-item label="线路标签">
              <el-input
                v-model="form.line_tag"
                placeholder="美西优化线路"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="协议模式" prop="protocol_mode">
          <el-radio-group v-model="form.protocol_mode">
            <el-radio value="guacd_tls">
              远程 TLS 中转
            </el-radio>
            <el-radio value="guacd_local">
              本地 Loopback
            </el-radio>
          </el-radio-group>
        </el-form-item>

        <el-row :gutter="12">
          <el-col :span="18">
            <el-form-item label="节点地址" prop="address">
              <el-input
                v-model="form.address"
                :placeholder="form.protocol_mode === 'guacd_local' ? '127.0.0.1' : 'relay.example.com'"
              />
            </el-form-item>
          </el-col>

          <el-col :span="6">
            <el-form-item label="端口" prop="port">
              <el-input-number
                v-model="form.port"
                :min="1"
                :max="65535"
                class="w-full"
                controls-position="right"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <template v-if="form.protocol_mode === 'guacd_tls'">
          <el-form-item label="TLS ServerName">
            <el-input
              v-model="form.tls_server_name"
              placeholder="relay.example.com"
            />
          </el-form-item>

          <el-form-item label="专用 CA 证书">
            <el-input
              v-model="form.tls_ca_pem"
              type="textarea"
              :rows="5"
              placeholder="-----BEGIN CERTIFICATE-----"
            />
          </el-form-item>
        </template>

        <el-row :gutter="12">
          <el-col :span="8">
            <el-form-item label="优先级">
              <el-input-number
                v-model="form.priority"
                :min="1"
                :max="10000"
                class="w-full"
              />
            </el-form-item>
          </el-col>

          <el-col :span="8">
            <el-form-item label="权重">
              <el-input-number
                v-model="form.weight"
                :min="1"
                :max="10000"
                class="w-full"
              />
            </el-form-item>
          </el-col>

          <el-col :span="8">
            <el-form-item label="最大并发">
              <el-input-number
                v-model="form.max_connections"
                :min="1"
                :max="100000"
                class="w-full"
              />
            </el-form-item>
          </el-col>
        </el-row>

        <el-form-item label="节点状态">
          <el-switch
            v-model="form.status"
            :active-value="1"
            :inactive-value="0"
            active-text="启用"
            inactive-text="停用"
          />
        </el-form-item>

        <el-form-item label="备注">
          <el-input
            v-model="form.description"
            type="textarea"
            :rows="2"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="dialogVisible = false">
          取消
        </el-button>

        <el-button
          type="primary"
          :loading="saving"
          @click="saveNode"
        >
          保存节点
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import {
  computed,
  onMounted,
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
  Refresh,
  Plus,
  Search,
  ArrowDown
} from '@element-plus/icons-vue'

import {
  relaysAPI,
  type RelayNode,
  type RelayCreateRequest,
  type RelayUpdateRequest,
  type RelayQuery
} from '../api/relays'

import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const auth = useAuthStore()

const loading = ref(false)
const saving = ref(false)
const batchProbing = ref(false)
const probingID = ref(0)

const nodes = ref<RelayNode[]>([])
const total = ref(0)

const page = ref(1)
const pageSize = ref(20)

const filters = reactive({
  keyword: '',
  region: '',
  line_tag: '',
  status: undefined as number | undefined
})

const dialogVisible = ref(false)
const editing = ref(false)
const editingID = ref(0)

const formRef = ref<FormInstance>()

const form = reactive<RelayCreateRequest & { status: number }>({
  name: '',
  region: '',
  line_tag: '',
  address: '',
  port: 4823,
  protocol_mode: 'guacd_tls',
  tls_server_name: '',
  tls_ca_pem: '',
  weight: 100,
  priority: 100,
  max_connections: 100,
  description: '',
  status: 1
})

const rules: FormRules = {
  name: [
    { required: true, message: '请输入节点名称', trigger: 'blur' }
  ],
  address: [
    { required: true, message: '请输入节点地址', trigger: 'blur' }
  ],
  port: [
    { required: true, message: '请输入节点端口', trigger: 'blur' }
  ],
  protocol_mode: [
    { required: true, message: '请选择协议模式', trigger: 'change' }
  ]
}

const healthyCount = computed(() =>
  nodes.value.filter(node =>
    node.status === 1 &&
    node.health_status === 'healthy' &&
    node.active_connections < node.max_connections
  ).length
)

const averageLatency = computed(() => {
  const valid = nodes.value.filter(node =>
    node.health_status === 'healthy' &&
    node.latency_ms >= 0
  )

  if (valid.length === 0) return '—'

  const totalLatency = valid.reduce(
    (sum, node) => sum + node.latency_ms,
    0
  )

  return `${Math.round(totalLatency / valid.length)} ms`
})

const totalConnections = computed(() =>
  nodes.value.reduce(
    (sum, node) => sum + node.active_connections,
    0
  )
)

const regions = computed(() =>
  [...new Set(nodes.value.map(node => node.region).filter(Boolean))]
)

const lines = computed(() =>
  [...new Set(nodes.value.map(node => node.line_tag).filter(Boolean))]
)

function healthName(status: string): string {
  if (status === 'healthy') return '健康'
  if (status === 'unhealthy') return '异常'
  return '未知'
}

function healthType(
  status: string
): 'success' | 'danger' | 'info' {
  if (status === 'healthy') return 'success'
  if (status === 'unhealthy') return 'danger'
  return 'info'
}

function latencyClass(value: number): string {
  if (value < 0) return 'unknown'
  if (value < 80) return 'fast'
  if (value < 180) return 'medium'
  return 'slow'
}

function connectionPercentage(node: RelayNode): number {
  if (node.max_connections <= 0) return 0

  return Math.min(
    100,
    node.active_connections / node.max_connections * 100
  )
}

async function loadNodes(): Promise<void> {
  loading.value = true

  try {
    const query: RelayQuery = {
      page: page.value,
      page_size: pageSize.value,
      keyword: filters.keyword || undefined,
      region: filters.region || undefined,
      line_tag: filters.line_tag || undefined,
      status: filters.status
    }

    const result = await relaysAPI.list(query)

    nodes.value = result.items || []
    total.value = result.total || 0
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    loading.value = false
  }
}

function resetForm(): void {
  Object.assign(form, {
    name: '',
    region: '',
    line_tag: '',
    address: '',
    port: 4823,
    protocol_mode: 'guacd_tls',
    tls_server_name: '',
    tls_ca_pem: '',
    weight: 100,
    priority: 100,
    max_connections: 100,
    description: '',
    status: 1
  })
}

function openCreate(): void {
  editing.value = false
  editingID.value = 0
  resetForm()
  dialogVisible.value = true
}

function openEdit(node: RelayNode): void {
  editing.value = true
  editingID.value = node.id

  Object.assign(form, {
    name: node.name,
    region: node.region,
    line_tag: node.line_tag,
    address: node.address,
    port: node.port,
    protocol_mode: node.protocol_mode,
    tls_server_name: node.tls_server_name,
    tls_ca_pem: '',
    weight: node.weight,
    priority: node.priority,
    max_connections: node.max_connections,
    description: node.description,
    status: node.status
  })

  dialogVisible.value = true
}

function validateRelayAddress(): boolean {
  const host = form.address.trim()

  if (form.protocol_mode === 'guacd_local') {
    if (host !== '127.0.0.1' && host !== '::1') {
      ElMessage.error('本地明文模式只允许 127.0.0.1 或 ::1')
      return false
    }

    return true
  }

  if (!(form.tls_server_name || '').trim()) {
    ElMessage.error('远程 TLS 模式必须填写 TLS ServerName')
    return false
  }

  if (!host || /[\s/\\@]/.test(host)) {
    ElMessage.error('中转节点地址格式不正确')
    return false
  }

  return true
}

async function saveNode(): Promise<void> {
  if (!formRef.value) return

  const valid = await formRef.value.validate().catch(() => false)

  if (!valid || !validateRelayAddress()) return

  saving.value = true

  try {
    const payload: RelayCreateRequest = {
      name: form.name.trim(),
      region: form.region.trim(),
      line_tag: form.line_tag.trim(),
      address: form.address.trim(),
      port: form.port,
      protocol_mode: form.protocol_mode,
      tls_server_name: (form.tls_server_name || '').trim(),
      weight: form.weight,
      priority: form.priority,
      max_connections: form.max_connections,
      description: form.description
    }

    if (form.protocol_mode === 'guacd_tls') {
      payload.tls_ca_pem = form.tls_ca_pem || ''
    }

    if (editing.value) {
      const updatePayload: RelayUpdateRequest = {
        ...payload,
        status: form.status
      }

      if (!(form.tls_ca_pem || '').trim()) {
        const existing = nodes.value.find(
          node => node.id === editingID.value
        )

        if (existing?.has_custom_ca) {
          delete updatePayload.tls_ca_pem
        }
      }

      await relaysAPI.update(
        editingID.value,
        updatePayload
      )

      ElMessage.success('中转节点更新成功')
    } else {
      await relaysAPI.create(payload)

      ElMessage.success('中转节点创建成功')
    }

    dialogVisible.value = false

    await loadNodes()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    saving.value = false
  }
}

async function probeNode(node: RelayNode): Promise<void> {
  probingID.value = node.id

  try {
    const result = await relaysAPI.probe(node.id)

    ElMessage({
      type: result.healthy ? 'success' : 'warning',
      message: result.healthy
        ? `探测成功，RTT ${result.latency_ms} ms`
        : result.message
    })

    await loadNodes()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    probingID.value = 0
  }
}

async function probeAll(): Promise<void> {
  if (nodes.value.length === 0) {
    ElMessage.warning('暂无可探测节点')
    return
  }

  batchProbing.value = true

  let success = 0
  let failed = 0

  try {
    const results = await relaysAPI.probeMany(
      nodes.value,
      4
    )

    for (const result of results) {
      if (result.healthy) success += 1
      else failed += 1
    }

    ElMessage.success(
      `测速完成：健康 ${success} 个，异常 ${failed} 个`
    )

    await loadNodes()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  } finally {
    batchProbing.value = false
  }
}

async function changeStatus(
  node: RelayNode,
  status: number
): Promise<void> {
  try {
    const request: RelayUpdateRequest = {
      name: node.name,
      region: node.region,
      line_tag: node.line_tag,
      address: node.address,
      port: node.port,
      protocol_mode: node.protocol_mode,
      tls_server_name: node.tls_server_name,
      weight: node.weight,
      priority: node.priority,
      max_connections: node.max_connections,
      description: node.description,
      status
    }

    await relaysAPI.update(node.id, request)

    ElMessage.success(status === 1 ? '节点已启用' : '节点已停用')

    await loadNodes()
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

async function deleteNode(node: RelayNode): Promise<void> {
  try {
    await ElMessageBox.confirm(
      `确定删除中转节点「${node.name}」吗？`,
      '删除中转节点',
      {
        type: 'warning',
        confirmButtonText: '确认删除',
        cancelButtonText: '取消'
      }
    )

    await relaysAPI.delete(node.id)

    ElMessage.success('中转节点已删除')

    await loadNodes()
  } catch {
    return
  }
}

function handleAction(
  command: string,
  node: RelayNode
): void {
  if (command === 'enable') {
    void changeStatus(node, 1)
  } else if (command === 'disable') {
    void changeStatus(node, 0)
  } else if (command === 'delete') {
    void deleteNode(node)
  }
}

onMounted(() => {
  void loadNodes()
})
</script>

<style scoped>
.relays-page {
  display: flex;
  flex-direction: column;
  gap: 16px;
}

.header-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 9px;
}

.statistics {
  row-gap: 12px;
}

.stat-card {
  min-height: 108px;
  padding: 16px;
  border: 1px solid #e8edf4;
  border-radius: 9px;
  background: white;
}

.stat-card span,
.stat-card small {
  display: block;
  color: #929eae;
  font-size: 10px;
}

.stat-card strong {
  display: block;
  margin: 9px 0 6px;
  color: #344054;
  font-size: 24px;
}

.stat-card .success-text {
  color: #20a879;
}

.relay-table-card,
.selection-card {
  border-color: #e8edf4;
  border-radius: 9px;
}

.table-title {
  display: flex;
  align-items: center;
  gap: 13px;
  margin-bottom: 16px;
}

.table-title strong {
  font-size: 13px;
}

.table-title span {
  color: #98a2b3;
  font-size: 10px;
}

.relay-name {
  display: flex;
  align-items: center;
  gap: 10px;
}

.relay-name > div {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.relay-name strong {
  color: #344054;
  font-size: 11px;
}

.relay-name small {
  color: #9ba6b5;
  font-size: 10px;
}

.relay-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #e05d63;
}

.relay-dot.healthy {
  background: #20ae79;
}

.latency {
  font-weight: 650;
}

.latency.fast {
  color: #1ca778;
}

.latency.medium {
  color: #d79b3e;
}

.latency.slow {
  color: #dc6666;
}

.latency.unknown {
  color: #a1aab8;
}

.connection-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.connection-cell .progress {
  width: 55px;
  height: 5px;
  overflow: hidden;
  border-radius: 10px;
  background: #edf0f5;
}

.connection-cell .progress span {
  display: block;
  height: 100%;
  background: #4777ee;
}

.connection-cell small {
  color: #8995a7;
  font-size: 9px;
}

.action-buttons {
  display: flex;
  align-items: center;
  gap: 4px;
}

.pagination {
  display: flex;
  justify-content: flex-end;
  margin-top: 18px;
}

.selection-rules {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 20px;
}

.selection-rules > div {
  display: flex;
  gap: 11px;
  align-items: flex-start;
}

.rule-number {
  color: #4777ee;
  font-size: 17px;
  font-weight: 700;
}

.selection-rules > div > div {
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.selection-rules strong {
  font-size: 11px;
}

.selection-rules small {
  color: #98a3b2;
  font-size: 10px;
  line-height: 1.6;
}

.dialog-alert {
  margin-bottom: 20px;
}

@media (max-width: 768px) {
  .header-actions {
    width: 100%;
  }

  .selection-rules {
    grid-template-columns: 1fr;
  }
}
</style>
