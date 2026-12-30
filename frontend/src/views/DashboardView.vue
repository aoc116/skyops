<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  monitorApi, settingsInput,
  type MonitorAlert, type MonitorOverview, type MonitorSettingsInput,
  type ResourceRank,
} from '../api/monitor'

type RankKey = 'cpu' | 'load' | 'memory' | 'disk' | 'bandwidth'
type AlertFilter = 'all' | 'critical' | 'warning' | 'asset' | 'relay'

const router = useRouter()
const overview = ref<MonitorOverview | null>(null)
const loading = ref(false)
const starting = ref(false)
const saving = ref(false)
const drawer = ref(false)
const form = ref<MonitorSettingsInput | null>(null)
const errorMessage = ref('')
const alertFilter = ref<AlertFilter>('all')
const currentPage = ref(1)
const pageSize = 8
const rankTab = ref<RankKey>('cpu')
const autoRefresh = ref(true)
const refreshSeconds = 10
let timer: ReturnType<typeof setInterval> | undefined
let controller: AbortController | undefined
let disposed = false
let pendingRefresh = false
let settingsReadID = 0

const runtime = computed(() => overview.value?.runtime)
const busy = computed(() => Boolean(runtime.value?.running) || starting.value)
const canManage = computed(() => Boolean(overview.value?.can_manage))
const rankData = computed<ResourceRank[]>(() => overview.value?.top[rankTab.value] ?? [])
const allAlerts = computed(() => overview.value?.alerts ?? [])
const filteredAlerts = computed(() => {
  const kind = alertFilter.value
  if (kind === 'all') return allAlerts.value
  if (kind === 'asset' || kind === 'relay') return allAlerts.value.filter(item => item.resource_type === kind)
  return allAlerts.value.filter(item => item.severity === kind)
})
const pageAlerts = computed(() => filteredAlerts.value.slice((currentPage.value - 1) * pageSize, currentPage.value * pageSize))
const progress = computed(() => {
  const value = runtime.value
  if (!value?.total) return 0
  return Math.min(100, Math.round(value.done / value.total * 100))
})
const criticalCount = computed(() => allAlerts.value.filter(a => a.severity === 'critical').length)
const best = computed(() => overview.value?.relays.best)
const rankTitle: Record<RankKey, string> = {
  cpu: 'CPU 使用率', load: '每核 1 分钟负载', memory: '内存使用率',
  disk: '硬盘使用率', bandwidth: '上下行合计速率',
}

watch(alertFilter, () => { currentPage.value = 1 })
watch(() => filteredAlerts.value.length, count => {
  const maxPage = Math.max(1, Math.ceil(count / pageSize))
  if (currentPage.value > maxPage) currentPage.value = maxPage
})

function formatTime(value?: string | null): string {
  if (!value) return '尚未巡检'
  const date = new Date(value)
  return Number.isNaN(date.getTime()) ? '未知' : date.toLocaleString('zh-CN', { hour12: false })
}

function fmt(value?: number | null, digits = 1): string {
  return typeof value === 'number' && Number.isFinite(value) ? value.toFixed(digits) : '—'
}

function sumLabel(a: number, total: number): string {
  return total > 0 ? `${a} / ${total}` : '0 / 0'
}

function readableError(error: unknown): string {
  const item = error as { response?: { status?: number }; message?: string }
  if (item?.response?.status === 403) return '当前账号未获资产及中转节点监控读取权限。'
  if (item?.response?.status === 401) return '登录状态已失效，请重新登录。'
  return '监控数据暂时无法读取，请检查后端服务或稍后重试。'
}

async function refresh(force = false): Promise<void> {
  if (disposed) return
  if (loading.value) {
    if (force) pendingRefresh = true
    return
  }
  loading.value = true
  controller = new AbortController()
  try {
    const data = await monitorApi.overview(controller.signal)
    if (!disposed) {
      overview.value = data
      errorMessage.value = ''
    }
  } catch (error) {
    if (!disposed) {
      errorMessage.value = readableError(error)
      const status = (error as { response?: { status?: number } })?.response?.status
      if (status === 401 || status === 403) autoRefresh.value = false
    }
  } finally {
    controller = undefined
    loading.value = false
    if (pendingRefresh && !disposed) {
      pendingRefresh = false
      void refresh()
    }
  }
}

function configureTimer(): void {
  if (timer !== undefined) clearInterval(timer)
  timer = undefined
  if (!autoRefresh.value || disposed) return
  timer = setInterval(() => {
    if (!document.hidden) void refresh()
  }, refreshSeconds * 1000)
}

function onVisibility(): void {
  if (!document.hidden && autoRefresh.value) void refresh()
}

async function sweep(): Promise<void> {
  if (!canManage.value || busy.value) return
  starting.value = true
  try {
    const result = await monitorApi.sweepNow()
    if (disposed) return
    if (overview.value) overview.value = { ...overview.value, runtime: result }
    ElMessage.success('已启动巡检，后台正在处理')
    await refresh(true)
  } catch (error) {
    if (!disposed) {
      const status = (error as { response?: { status?: number } })?.response?.status
      if (status === 409) ElMessage.info('已有巡检正在执行')
      else ElMessage.error('启动巡检失败')
      await refresh(true)
    }
  } finally {
    starting.value = false
  }
}

async function openSettings(): Promise<void> {
  if (!overview.value || !canManage.value) return
  const initial = settingsInput(overview.value.settings)
  const initialJSON = JSON.stringify(initial)
  const readID = ++settingsReadID
  form.value = initial
  drawer.value = true
  try {
    const config = await monitorApi.settings()
    if (!disposed && drawer.value && !saving.value && readID === settingsReadID) {
      // Avoid overwriting a form the user has already edited while loading.
      if (form.value && JSON.stringify(form.value) === initialJSON) {
        form.value = settingsInput(config)
      }
    }
  } catch {
    // Last successful overview already carries a complete settings snapshot.
    if (!disposed) ElMessage.warning('使用最近一次读取的巡检配置，请确认后保存')
  }
}

function validateSettings(s: MonitorSettingsInput): boolean {
  const validNumber = (value: number, min: number, max: number): boolean =>
    Number.isFinite(value) && value >= min && value <= max
  return Number.isInteger(s.asset_probe_interval_sec) && validNumber(s.asset_probe_interval_sec, 15, 86400)
    && Number.isInteger(s.relay_probe_interval_sec) && validNumber(s.relay_probe_interval_sec, 15, 86400)
    && Number.isInteger(s.max_concurrency) && validNumber(s.max_concurrency, 1, 32)
    && validNumber(s.cpu_alert_threshold, 0.01, 100)
    && validNumber(s.mem_alert_threshold, 0.01, 100)
    && validNumber(s.disk_alert_threshold, 0.01, 100)
    && validNumber(s.load_alert_multiplier, 0.1, 64)
    && Number.isInteger(s.relay_latency_alert_ms) && validNumber(s.relay_latency_alert_ms, 1, 60000)
}

async function saveSettings(): Promise<void> {
  if (!form.value || saving.value || !canManage.value) return
  if (!validateSettings(form.value)) {
    ElMessage.warning('请检查巡检周期、并发及阈值范围')
    return
  }
  saving.value = true
  try {
    const saved = await monitorApi.updateSettings({ ...form.value })
    if (disposed) return
    if (overview.value) overview.value = { ...overview.value, settings: saved }
    drawer.value = false
    ElMessage.success('巡检配置已保存，无需重启')
    await refresh(true)
  } catch {
    if (!disposed) ElMessage.error('巡检配置保存失败')
  } finally {
    saving.value = false
  }
}

function assetRoute(id: number): void {
  void router.push({ path: '/assets', query: { assetId: String(id) } })
}

function openResource(alert: MonitorAlert): void {
  if (alert.resource_type === 'relay') {
    void router.push({ path: '/relays' })
    return
  }
  assetRoute(alert.resource_id)
}

function openRemote(alert: MonitorAlert): void {
  if (alert.resource_type !== 'asset') return
  if (alert.platform === 'linux') {
    void router.push({ path: `/assets/${alert.resource_id}/terminal` })
  } else if (alert.platform === 'windows') {
    void router.push({ path: `/assets/${alert.resource_id}/rdp` })
  } else {
    assetRoute(alert.resource_id)
  }
}

function alertValue(item: MonitorAlert): string {
  if (item.value === undefined || item.threshold === undefined) return '—'
  const unit = item.kind === 'relay_latency_high' ? ' ms' : item.kind === 'load_high' ? ' / 核' : '%'
  return `${fmt(item.value)}${unit} / ${fmt(item.threshold)}${unit}`
}

function rankValue(row: ResourceRank): string {
  if (rankTab.value === 'load') return `${fmt(row.value, 2)} / 核`
  if (rankTab.value === 'bandwidth') return `${fmt(row.value, 2)} Mbps`
  return `${fmt(row.value)}%`
}

function rankBar(row: ResourceRank): number {
  if (rankTab.value === 'load' || rankTab.value === 'bandwidth') {
    const max = rankData.value[0]?.value ?? 0
    return max > 0 ? Math.max(0, Math.min(100, row.value / max * 100)) : 0
  }
  return Math.max(0, Math.min(100, row.value))
}

function rankDetail(row: ResourceRank): string {
  if (rankTab.value === 'bandwidth') return `↓ ${fmt(row.net_rx_mbps, 2)} / ↑ ${fmt(row.net_tx_mbps, 2)} Mbps`
  if (rankTab.value === 'load') return `负载 ${fmt(row.load_1m, 2)} · ${fmt(row.cpu_cores, 0)} 核`
  if (rankTab.value === 'disk' && row.disk_total_gb !== undefined) return `总容量 ${fmt(row.disk_total_gb)} GB`
  return row.group_name || '未分组'
}

watch(autoRefresh, configureTimer)
onMounted(() => {
  void refresh()
  configureTimer()
  document.addEventListener('visibilitychange', onVisibility)
})
onBeforeUnmount(() => {
  disposed = true
  if (timer !== undefined) clearInterval(timer)
  controller?.abort()
  document.removeEventListener('visibilitychange', onVisibility)
})
</script>

<template>
  <div class="monitor-page">
    <header class="page-header">
      <div>
        <h1>实时监控</h1>
        <p class="subheading">资产健康、资源负载与中转加速节点</p>
      </div>
      <div class="header-actions">
        <span class="refresh-label">自动刷新（{{ refreshSeconds }} 秒）</span>
        <el-switch v-model="autoRefresh" aria-label="自动刷新" />
        <el-button :loading="loading" @click="refresh(true)">刷新数据</el-button>
        <el-button v-if="canManage" @click="openSettings">巡检与告警设置</el-button>
        <el-button v-if="canManage" type="primary" :loading="busy" @click="sweep">
          {{ busy ? '巡检中' : '立即全量巡检' }}
        </el-button>
      </div>
    </header>

    <el-alert
      v-if="errorMessage" :title="errorMessage" type="error"
      :closable="false" show-icon class="notice"
    />
    <el-skeleton v-if="!overview && loading" :rows="7" animated />
    <el-empty v-else-if="!overview" description="暂时没有可用的监控数据">
      <el-button @click="refresh(true)">重新加载</el-button>
    </el-empty>

    <template v-if="overview">
      <div class="run-banner" :class="{ active: runtime?.running }">
        <div class="run-info">
          <span class="state-dot" :class="runtime?.running ? 'blue' : overview.settings.enabled ? 'green' : 'gray'" />
          <strong>{{ runtime?.running ? (runtime.manual ? '手动巡检进行中' : '后台巡检进行中') : overview.settings.enabled ? '定时巡检已启用' : '定时巡检已暂停' }}</strong>
          <span v-if="runtime?.running && runtime.total > 0" class="muted">已完成 {{ runtime.done }} / {{ runtime.total }}，异常 {{ runtime.failed }}</span>
          <span v-else-if="!runtime?.running" class="muted">资产 {{ overview.settings.asset_probe_interval_sec }}s · 中转 {{ overview.settings.relay_probe_interval_sec }}s · 并发 {{ overview.settings.max_concurrency }}</span>
        </div>
        <el-progress v-if="runtime?.running && runtime.total > 0" :percentage="progress" class="sweep-progress" />
        <span v-else class="timestamp">数据更新：{{ formatTime(overview.generated_at) }}</span>
      </div>

      <section class="stat-grid" aria-label="核心状态">
        <article class="stat-card">
          <span class="stat-label"><span class="state-dot green" />在线资产</span>
          <div class="stat-number online">{{ overview.assets.online }}<small> / {{ overview.assets.total }}</small></div>
          <div class="stat-foot">仅统计启用资产</div>
        </article>
        <article class="stat-card">
          <span class="stat-label"><span class="state-dot red" />离线资产</span>
          <div class="stat-number offline">{{ overview.assets.offline }}</div>
          <div class="stat-foot">未知 {{ overview.assets.unknown }} · 未采样/过期 {{ overview.assets.stale }}</div>
        </article>
        <article class="stat-card">
          <span class="stat-label"><span class="state-dot amber" />活跃告警</span>
          <div class="stat-number warning">{{ overview.alert_count }}</div>
          <div class="stat-foot">严重 {{ criticalCount }} · 提示 {{ overview.alert_count - criticalCount }}</div>
        </article>
        <article class="stat-card">
          <span class="stat-label"><span class="state-dot blue" />中转节点在线率</span>
          <div class="stat-number">{{ fmt(overview.relays.online_rate) }}<small> %</small></div>
          <div class="stat-foot">{{ sumLabel(overview.relays.online, overview.relays.total) }} 在线 · 离线 {{ overview.relays.offline }}</div>
        </article>
        <article class="stat-card">
          <span class="stat-label">当前最低 RTT</span>
          <div class="stat-number">{{ best ? fmt(best.latency_ms, 0) : '—' }}<small v-if="best"> ms</small></div>
          <div class="stat-foot">{{ best ? (best.region ? best.name + ' · ' + best.region : best.name) : '暂无有效测速' }}</div>
        </article>
      </section>

      <section class="time-grid">
        <article class="time-card">
          <span>最近资产全量巡检</span><strong>{{ formatTime(overview.settings.last_asset_sweep_at) }}</strong>
        </article>
        <article class="time-card">
          <span>最近中转全量巡检</span><strong>{{ formatTime(overview.settings.last_relay_sweep_at) }}</strong>
        </article>
      </section>

      <section class="panel">
        <div class="panel-title">
          <div><h2>实时异常告警</h2><p>基于最近探测结果与当前阈值计算，过期状态会单独标记。</p></div>
          <el-select v-model="alertFilter" class="alert-filter" aria-label="告警筛选">
            <el-option label="全部告警" value="all" />
            <el-option label="严重告警" value="critical" />
            <el-option label="提示告警" value="warning" />
            <el-option label="资产告警" value="asset" />
            <el-option label="中转告警" value="relay" />
          </el-select>
        </div>
        <el-table :data="pageAlerts" row-key="id" empty-text="暂无匹配的异常告警" style="width: 100%">
          <el-table-column label="级别" width="112">
            <template #default="{ row }">
              <el-tag :type="row.severity === 'critical' ? 'danger' : 'warning'" effect="light">{{ row.severity === 'critical' ? '严重' : '提示' }}</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="对象" min-width="150" show-overflow-tooltip>
            <template #default="{ row }">
              <div class="object-name">{{ row.resource_name }}</div>
              <span class="muted">{{ row.resource_type === 'relay' ? '中转节点' : row.platform === 'linux' ? 'Linux' : row.platform === 'windows' ? 'Windows' : '资产' }}</span>
            </template>
          </el-table-column>
          <el-table-column label="异常" min-width="215">
            <template #default="{ row }">
              <span>{{ row.message }}</span>
              <el-tag v-if="row.stale" type="info" size="small" class="stale-tag">历史状态</el-tag>
            </template>
          </el-table-column>
          <el-table-column label="当前值 / 阈值" min-width="145">
            <template #default="{ row }">{{ alertValue(row as MonitorAlert) }}</template>
          </el-table-column>
          <el-table-column label="观测时间" min-width="175">
            <template #default="{ row }">{{ formatTime(row.observed_at) }}</template>
          </el-table-column>
          <el-table-column label="操作" min-width="178">
            <template #default="{ row }">
              <el-button link type="primary" @click="openResource(row as MonitorAlert)">{{ row.resource_type === 'relay' ? '中转管理' : '资产管理' }}</el-button>
              <el-button v-if="row.resource_type === 'asset' && row.platform !== 'other'" link type="primary" @click="openRemote(row as MonitorAlert)">
                {{ row.platform === 'linux' ? 'SSH' : 'RDP' }}
              </el-button>
            </template>
          </el-table-column>
        </el-table>
        <div v-if="filteredAlerts.length > pageSize" class="pagination">
          <el-pagination v-model:current-page="currentPage" :page-size="pageSize" :total="filteredAlerts.length" layout="prev, pager, next, total" background />
        </div>
      </section>

      <section class="lower-grid">
        <article class="panel rank-panel">
          <div class="panel-title">
            <div><h2>Linux 资源 Top 5</h2><p>仅统计在线且指标有效的 Linux 资产（{{ overview.top.linux_fresh_count }} / {{ overview.top.linux_total_count }}）</p></div>
          </div>
          <el-tabs v-model="rankTab">
            <el-tab-pane label="CPU" name="cpu" />
            <el-tab-pane label="负载" name="load" />
            <el-tab-pane label="内存" name="memory" />
            <el-tab-pane label="硬盘" name="disk" />
            <el-tab-pane label="带宽" name="bandwidth" />
          </el-tabs>
          <el-empty v-if="rankData.length === 0" description="暂无有效 Linux 指标" :image-size="72" />
          <div v-else class="rank-list">
            <div class="rank-caption">{{ rankTitle[rankTab] }}</div>
            <div v-for="row in rankData" :key="row.asset_id" class="rank-row">
              <div class="rank-line">
                <button class="rank-name" type="button" @click="assetRoute(row.asset_id)">{{ row.name }}</button>
                <strong>{{ rankValue(row) }}</strong>
              </div>
              <div class="rank-track"><div class="rank-fill" :style="{ width: rankBar(row) + '%' }" /></div>
              <div class="rank-meta"><span>{{ rankDetail(row) }}</span><span>{{ formatTime(row.collected_at) }}</span></div>
            </div>
          </div>
        </article>

        <article class="panel groups-panel">
          <div class="panel-title">
            <div><h2>资产分组健康</h2><p>在线、离线与未知状态按启用资产聚合</p></div>
            <el-button link type="primary" @click="router.push('/assets')">资产管理</el-button>
          </div>
          <el-table :data="overview.groups" empty-text="暂无分组" style="width: 100%">
            <el-table-column label="分组" min-width="118" show-overflow-tooltip>
              <template #default="{ row }">
                <span class="group-name"><span class="group-dot" :style="{ backgroundColor: row.color || '#94a3b8' }" />{{ row.name }}</span>
              </template>
            </el-table-column>
            <el-table-column prop="total" label="总数" width="67" align="right" />
            <el-table-column label="在线" width="67" align="right">
              <template #default="{ row }"><span class="online">{{ row.online }}</span></template>
            </el-table-column>
            <el-table-column label="离线" width="67" align="right">
              <template #default="{ row }"><span class="offline">{{ row.offline }}</span></template>
            </el-table-column>
            <el-table-column prop="unknown" label="未知" width="67" align="right" />
          </el-table>
        </article>
      </section>
    </template>

    <el-drawer v-model="drawer" title="巡检与告警设置" size="min(540px, 100%)" :close-on-click-modal="!saving" :show-close="!saving">
      <el-form v-if="form" label-position="top" :disabled="saving">
        <div class="drawer-section">
          <h3>定时巡检</h3>
          <el-form-item label="启用后台定时巡检">
            <el-switch v-model="form.enabled" />
            <span class="form-hint">关闭后停止自动巡检，仍可手动触发全量巡检。</span>
          </el-form-item>
          <div class="form-grid">
            <el-form-item label="资产巡检周期（秒）">
              <el-input-number v-model="form.asset_probe_interval_sec" :min="15" :max="86400" :step="15" :precision="0" controls-position="right" />
            </el-form-item>
            <el-form-item label="中转巡检周期（秒）">
              <el-input-number v-model="form.relay_probe_interval_sec" :min="15" :max="86400" :step="15" :precision="0" controls-position="right" />
            </el-form-item>
            <el-form-item label="全局最大并发（1–32）">
              <el-input-number v-model="form.max_concurrency" :min="1" :max="32" :precision="0" controls-position="right" />
            </el-form-item>
          </div>
          <p class="form-hint">资产和中转节点共用并发额度；并发变更在下一次巡检开始时生效。</p>
        </div>
        <div class="drawer-section">
          <h3>告警阈值</h3>
          <div class="form-grid">
            <el-form-item label="Linux CPU 使用率（%）">
              <el-input-number v-model="form.cpu_alert_threshold" :min="0.01" :max="100" :precision="2" controls-position="right" />
            </el-form-item>
            <el-form-item label="Linux 内存使用率（%）">
              <el-input-number v-model="form.mem_alert_threshold" :min="0.01" :max="100" :precision="2" controls-position="right" />
            </el-form-item>
            <el-form-item label="Linux 硬盘使用率（%）">
              <el-input-number v-model="form.disk_alert_threshold" :min="0.01" :max="100" :precision="2" controls-position="right" />
            </el-form-item>
            <el-form-item label="每核负载倍数">
              <el-input-number v-model="form.load_alert_multiplier" :min="0.1" :max="64" :step="0.1" :precision="2" controls-position="right" />
            </el-form-item>
            <el-form-item label="中转节点 RTT（毫秒）">
              <el-input-number v-model="form.relay_latency_alert_ms" :min="1" :max="60000" :step="50" :precision="0" controls-position="right" />
            </el-form-item>
          </div>
          <p class="form-hint">阈值达到或超过时告警。Windows 只进行端口和 RTT 探测，不统计 Linux 系统指标。</p>
        </div>
      </el-form>
      <template #footer>
        <el-button :disabled="saving" @click="drawer = false">取消</el-button>
        <el-button type="primary" :loading="saving" :disabled="!form" @click="saveSettings">保存配置</el-button>
      </template>
    </el-drawer>
  </div>
</template>

<style scoped>
.monitor-page { min-width: 0; padding: 4px; color: var(--el-text-color-primary); }
.page-header { display: flex; justify-content: space-between; align-items: center; gap: 16px; margin-bottom: 20px; flex-wrap: wrap; }
.page-header h1 { font-size: 23px; font-weight: 650; margin: 0; letter-spacing: -.5px; }
.subheading { color: var(--el-text-color-secondary); font-size: 13px; margin: 6px 0 0; }
.header-actions { display: flex; align-items: center; gap: 9px; flex-wrap: wrap; }
.header-actions :deep(.el-button + .el-button) { margin-left: 0; }
.refresh-label, .muted { color: var(--el-text-color-secondary); font-size: 12px; }
.notice { margin: 0 0 12px; }
.run-banner { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 14px; padding: 12px 15px; background: var(--el-fill-color-light); border: 1px solid var(--el-border-color-lighter); border-radius: 9px; margin-bottom: 18px; font-size: 13px; }
.run-banner.active { background: var(--el-color-primary-light-9); border-color: var(--el-color-primary-light-7); }
.run-info { display: flex; align-items: center; gap: 9px; flex-wrap: wrap; }
.state-dot, .group-dot { width: 8px; height: 8px; display: inline-block; border-radius: 50%; flex-shrink: 0; }
.green { background: #16a36e; }.red { background: #e05256; }.blue { background: #4389ee; }.amber { background: #e6a23c; }.gray { background: #94a3b8; }
.sweep-progress { flex: 1; max-width: 220px; min-width: 120px; }
.timestamp { color: var(--el-text-color-secondary); font-size: 12px; }
.stat-grid { display: grid; grid-template-columns: repeat(5, minmax(0, 1fr)); gap: 14px; }
.stat-card, .panel, .time-card { background: var(--el-bg-color); border: 1px solid var(--el-border-color-lighter); border-radius: 10px; box-shadow: 0 2px 5px rgb(15 23 42 / 3%); }
.stat-card { padding: 16px; min-width: 0; }
.stat-label { display: flex; align-items: center; gap: 8px; font-size: 13px; color: var(--el-text-color-regular); }
.stat-number { font-size: 31px; line-height: 1.2; font-weight: 650; margin: 18px 0 12px; font-variant-numeric: tabular-nums; letter-spacing: -.6px; }
.stat-number small { font-size: 14px; color: var(--el-text-color-secondary); font-weight: 400; }
.online { color: #14966a; }.offline { color: #df5158; }.warning { color: #d28a21; }
.stat-foot { font-size: 12px; color: var(--el-text-color-secondary); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.time-grid { display: grid; grid-template-columns: repeat(2,minmax(0,1fr)); gap: 14px; margin: 14px 0 18px; }
.time-card { padding: 12px 15px; display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap; font-size: 13px; }
.time-card span { color: var(--el-text-color-secondary); }
.time-card strong { font-weight: 550; font-variant-numeric: tabular-nums; }
.panel { padding: 19px; margin-bottom: 18px; min-width: 0; }
.panel-title { display: flex; align-items: center; justify-content: space-between; gap: 14px; margin-bottom: 15px; flex-wrap: wrap; }
.panel-title h2 { margin: 0; font-size: 16px; font-weight: 650; }
.panel-title p { margin: 6px 0 0; color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.5; }
.alert-filter { width: 145px; }
.object-name { font-weight: 500; }
.stale-tag { margin: 4px 0 0 6px; }
.pagination { display: flex; justify-content: flex-end; margin-top: 13px; overflow: auto; }
.lower-grid { display: grid; grid-template-columns: minmax(0,1.25fr) minmax(0,1fr); gap: 16px; align-items: start; }
.rank-panel :deep(.el-tabs__header) { margin-bottom: 12px; }
.rank-list { display: grid; gap: 17px; }
.rank-caption { font-size: 12px; color: var(--el-text-color-secondary); }
.rank-row { min-width: 0; }
.rank-line { display: flex; justify-content: space-between; gap: 12px; font-size: 13px; }
.rank-line strong { flex-shrink: 0; font-variant-numeric: tabular-nums; }
.rank-name { font: inherit; background: none; border: 0; color: var(--el-color-primary); cursor: pointer; text-align: left; padding: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.rank-track { height: 6px; border-radius: 6px; background: var(--el-fill-color); overflow: hidden; margin: 8px 0 6px; }
.rank-fill { background: #4d88ec; height: 100%; border-radius: inherit; transition: width .25s ease; }
.rank-meta { display: flex; justify-content: space-between; gap: 8px; flex-wrap: wrap; color: var(--el-text-color-secondary); font-size: 11px; }
.group-name { display: flex; align-items: center; gap: 7px; min-width: 0; }
.drawer-section { margin-bottom: 22px; }
.drawer-section h3 { font-size: 15px; margin: 0 0 16px; }
.form-grid { display: grid; grid-template-columns: repeat(2, minmax(0,1fr)); gap: 0 16px; }
.form-grid :deep(.el-input-number) { width: 100%; }
.form-hint { color: var(--el-text-color-secondary); font-size: 12px; line-height: 1.6; display: block; margin: 4px 0; }
@media (max-width: 1380px) { .stat-grid { grid-template-columns: repeat(3, minmax(0,1fr)); } }
@media (max-width: 1050px) { .lower-grid { grid-template-columns: 1fr; } .stat-grid { grid-template-columns: repeat(2, minmax(0,1fr)); } }
@media (max-width: 640px) { .stat-grid, .time-grid, .form-grid { grid-template-columns: 1fr; } .panel { padding: 13px; } .stat-number { font-size: 26px; } }
</style>
