<template>
  <div class="app-page rdp-page">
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
        <h1 class="page-title">Windows 远程桌面</h1>
        <p class="page-description">
          通过多地域加速中转节点建立安全 RDP 远程桌面连接
        </p>
      </div>

      <el-tag :type="statusType" effect="light">
        <span class="status-dot" />
        {{ statusText }}
      </el-tag>
    </div>

    <el-card shadow="never" class="rdp-config-card">
      <el-row :gutter="15">
        <el-col :xs="24" :lg="7">
          <div class="config-field">
            <label>Windows 服务器</label>
            <el-select
              v-model="assetID"
              class="w-full"
              filterable
              placeholder="选择 Windows 服务器"
              @change="handleAssetChange"
            >
              <el-option
                v-for="item in windowsAssets"
                :key="item.id"
                :label="`${item.name} · ${item.host}`"
                :value="item.id"
              />
            </el-select>
          </div>
        </el-col>

        <el-col :xs="24" :lg="5">
          <div class="config-field">
            <label>中转加速模式</label>
            <el-select
              v-model="relayMode"
              class="w-full"
              @change="handleRelayModeChange"
            >
              <el-option label="自动选优" value="auto" />
              <el-option label="资产默认节点" value="default" />
              <el-option label="手动指定" value="manual" />
            </el-select>
          </div>
        </el-col>

        <el-col :xs="24" :lg="7">
          <div class="config-field">
            <label>中转节点</label>
            <el-select
              v-model="relayID"
              class="w-full"
              filterable
              :disabled="relayMode !== 'manual'"
              placeholder="自动选择最佳节点"
            >
              <el-option
                v-for="item in healthyRelays"
                :key="item.id"
                :label="relayOptionLabel(item)"
                :value="item.id"
              />
            </el-select>
          </div>
        </el-col>

        <el-col :xs="24" :lg="5">
          <div class="config-field">
            <label>桌面分辨率</label>
            <el-select
              v-model="resolution"
              class="w-full"
              :disabled="connected || connecting"
            >
              <el-option
                v-for="item in RDP_RESOLUTIONS"
                :key="item.label"
                :label="item.label"
                :value="item.label"
              />
            </el-select>
          </div>
        </el-col>
      </el-row>

      <div class="config-actions">
        <el-button
          type="primary"
          :icon="VideoPlay"
          :loading="connecting"
          :disabled="!assetID || connected"
          @click="connectRDP"
        >
          建立远程桌面
        </el-button>

        <el-button
          :icon="VideoPause"
          :disabled="!connected && !connecting"
          @click="disconnectRDP"
        >
          断开连接
        </el-button>

        <el-button
          :icon="Refresh"
          :disabled="!assetID || connecting"
          @click="reconnectRDP"
        >
          重新连接
        </el-button>

        <el-button
          :icon="Refresh"
          :disabled="connecting"
          @click="loadRelays"
        >
          刷新中转节点
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="rdp-toolbar-card">
      <div class="rdp-toolbar">
        <div class="rdp-toolbar-left">
          <span class="windows-icon">⊞</span>
          <div>
            <strong>{{ currentAsset?.name || '未选择服务器' }}</strong>
            <small>{{ currentAsset?.host || '等待建立连接' }}</small>
          </div>
        </div>

        <div class="rdp-toolbar-right">
          <el-tooltip content="同步本机剪贴板到远程桌面">
            <el-button
              circle
              :disabled="!connected"
              @click="sendClipboard"
            >
              <el-icon><CopyDocument /></el-icon>
            </el-button>
          </el-tooltip>

          <el-tooltip content="发送 Ctrl + Alt + Delete">
            <el-button
              :disabled="!connected"
              @click="sendCtrlAltDelete"
            >
              Ctrl + Alt + Del
            </el-button>
          </el-tooltip>

          <el-tooltip content="全屏">
            <el-button
              circle
              :disabled="!connected"
              @click="toggleFullscreen"
            >
              <el-icon><FullScreen /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>
    </el-card>

    <div
      ref="desktopContainer"
      class="desktop-container"
      :class="{ fullscreen: fullscreen }"
    >
      <div class="desktop-titlebar">
        <div class="desktop-title-left">
          <span class="desktop-indicator" />
          <span>Windows Remote Desktop</span>
        </div>

        <div class="desktop-title-right">
          <span>{{ actualResolution }}</span>
          <span>{{ latencyText }}</span>
        </div>
      </div>

      <div class="desktop-canvas-wrap">
        <canvas
          ref="desktopCanvas"
          class="rdp-canvas"
          @contextmenu.prevent
        />

        <div
          v-if="!connected"
          class="desktop-overlay"
        >
          <div class="desktop-overlay-icon">
            <el-icon :size="31"><Monitor /></el-icon>
          </div>

          <strong>{{ overlayTitle }}</strong>

          <p>{{ overlayDescription }}</p>

          <el-button
            v-if="!connecting && assetID"
            type="primary"
            @click="connectRDP"
          >
            {{ connectionFailed ? '重新连接' : '开始连接' }}
          </el-button>
        </div>
      </div>

      <div class="desktop-statusbar">
        <div>
          <span class="status-indicator" :class="{ online: connected }" />
          {{ statusText }}
        </div>

        <span>{{ selectedRelayText }}</span>

        <span>{{ latencyText }}</span>
      </div>
    </div>

    <el-row :gutter="15">
      <el-col :xs="24" :lg="16">
        <el-card shadow="never" class="info-card">
          <template #header>
            <strong>当前连接信息</strong>
          </template>

          <el-descriptions :column="2" size="small">
            <el-descriptions-item label="目标资产">
              {{ currentAsset?.name || '—' }}
            </el-descriptions-item>

            <el-descriptions-item label="目标地址">
              {{ currentAsset?.host || '—' }}
            </el-descriptions-item>

            <el-descriptions-item label="中转节点">
              {{ selectedRelay?.name || '等待分配' }}
            </el-descriptions-item>

            <el-descriptions-item label="地域线路">
              {{ selectedRelay?.region || '—' }}
              {{ selectedRelay?.line_tag || '' }}
            </el-descriptions-item>

            <el-descriptions-item label="协议模式">
              {{ protocolName(selectedRelay?.protocol_mode) }}
            </el-descriptions-item>

            <el-descriptions-item label="中转探活延迟">
              {{ latencyText }}
            </el-descriptions-item>
          </el-descriptions>
        </el-card>
      </el-col>

      <el-col :xs="24" :lg="8">
        <el-card shadow="never" class="info-card">
          <template #header>
            <strong>中转节点健康状态</strong>
          </template>

          <div v-if="healthyRelays.length > 0" class="relay-health-list">
            <div
              v-for="item in healthyRelays.slice(0, 4)"
              :key="item.id"
              class="relay-health-item"
            >
              <div>
                <strong>{{ item.name }}</strong>
                <small>{{ item.region }} · {{ item.line_tag }}</small>
              </div>

              <span class="latency-value">
                {{ item.latency_ms >= 0 ? `探活 ${item.latency_ms} ms` : '未测速' }}
              </span>
            </div>
          </div>

          <el-empty
            v-else
            :image-size="55"
            description="暂无健康中转节点"
          />
        </el-card>
      </el-col>
    </el-row>

    <el-dialog
      v-model="clipboardDialog"
      title="远程剪贴板"
      width="560px"
    >
      <el-alert
        type="info"
        :closable="false"
        title="剪贴板内容只会在用户主动确认后发送到远程 Windows。"
        class="clipboard-alert"
      />

      <el-input
        v-model="clipboardText"
        type="textarea"
        :rows="8"
        placeholder="请输入需要发送到远程桌面的文本"
      />

      <template #footer>
        <el-button @click="clipboardDialog = false">
          取消
        </el-button>

        <el-button
          type="primary"
          @click="confirmClipboard"
        >
          发送到远程桌面
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import {
  computed,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  shallowRef,
  watch
} from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage } from 'element-plus'
import {
  VideoPlay,
  VideoPause,
  Refresh,
  Monitor,
  FullScreen,
  CopyDocument
} from '@element-plus/icons-vue'

import { assetsAPI, type Asset } from '../api/modules'
import {
  relaysAPI,
  type RelayNode
} from '../api/relays'
import {
  rdpAPI,
  RDP_RESOLUTIONS,
  type RDPRelayMode
} from '../api/rdp'
import { GuacClient, type GuacStatus } from '../utils/guacClient'
import { useAuthStore } from '../stores/auth'
import { getErrorMessage } from '../api/http'

const auth = useAuthStore()

const desktopContainer = ref<HTMLDivElement>()
const desktopCanvas = ref<HTMLCanvasElement>()

const windowsAssets = ref<Asset[]>([])
const relays = ref<RelayNode[]>([])

const assetID = ref<number>()
const relayID = ref<number>()

const relayMode = ref<RDPRelayMode>('auto')
const resolution = ref('1920 × 1080')

const client = shallowRef<GuacClient>()

const connecting = ref(false)
const connected = ref(false)
const connectionFailed = ref(false)
const fullscreen = ref(false)

const connectionStatus = ref<GuacStatus>('disconnected')

const selectedRelay = shallowRef<RelayNode>()

const actualWidth = ref(1920)
const actualHeight = ref(1080)

const clipboardDialog = ref(false)
const clipboardText = ref('')

const currentAsset = computed(() =>
  windowsAssets.value.find(item => item.id === assetID.value)
)

const healthyRelays = computed(() =>
  relays.value
    .filter(item =>
      item.status === 1 &&
      item.health_status === 'healthy' &&
      item.active_connections < item.max_connections
    )
    .sort((a, b) => {
      if (a.latency_ms !== b.latency_ms) {
        return a.latency_ms - b.latency_ms
      }

      if (a.priority !== b.priority) {
        return a.priority - b.priority
      }

      return b.weight - a.weight
    })
)

const statusText = computed(() => {
  if (connecting.value) return '正在连接'
  if (connected.value) return '已连接'
  if (connectionFailed.value) return '连接异常'
  return '未连接'
})

const statusType = computed(() => {
  if (connected.value) return 'success'
  if (connecting.value) return 'warning'
  if (connectionFailed.value) return 'danger'
  return 'info'
})

const overlayTitle = computed(() => {
  if (connecting.value) return '正在建立远程桌面'
  if (connectionFailed.value) return '远程桌面连接失败'
  return 'Windows 远程桌面'
})

const overlayDescription = computed(() => {
  if (connecting.value) {
    return '正在验证一次性票据并建立 Guacamole RDP 隧道'
  }

  if (connectionFailed.value) {
    return '请检查目标服务器、中转节点健康状态和 RDP 服务'
  }

  return '选择 Windows 资产和中转线路，然后开始连接'
})

const latencyText = computed(() => {
  const value = selectedRelay.value?.latency_ms ?? -1

  return value >= 0 ? `中转探活延迟 ${value} ms` : '暂无中转探活延迟'
})

const selectedRelayText = computed(() => {
  if (!selectedRelay.value) return '等待中转节点分配'

  return `${selectedRelay.value.region} · ${selectedRelay.value.name}`
})

const actualResolution = computed(
  () => `${actualWidth.value} × ${actualHeight.value}`
)

function resolutionValue(): {
  width: number
  height: number
} {
  const selected = RDP_RESOLUTIONS.find(
    item => item.label === resolution.value
  )

  return selected || {
    width: 1920,
    height: 1080
  }
}

function relayOptionLabel(item: RelayNode): string {
  const latency = item.latency_ms >= 0
    ? `探活 ${item.latency_ms} ms`
    : '未测速'

  return `${item.name} · ${item.region} · ${latency}`
}

function protocolName(
  protocol?: string
): string {
  if (protocol === 'guacd_tls') return 'TLS 加密中转'
  if (protocol === 'guacd_local') return '本地 Loopback'
  return '—'
}

async function loadAssets(): Promise<void> {
  const result = await assetsAPI.list({
    page: 1,
    page_size: 100,
    status: 1
  })

  windowsAssets.value = (result.items || []).filter(item => {
    const type = item.type.toLowerCase()

    return type.includes('windows') ||
      type === 'rdp_server' ||
      type === 'windows_server'
  })

  if (!assetID.value && windowsAssets.value.length > 0) {
    assetID.value = windowsAssets.value[0].id
  }
}

async function loadRelays(): Promise<void> {
  const result = await relaysAPI.list({
    page: 1,
    page_size: 100,
    status: 1
  })

  relays.value = result.items || []

  if (!relayID.value && healthyRelays.value.length > 0) {
    relayID.value = healthyRelays.value[0].id
  }
}

async function handleAssetChange(): Promise<void> {
  if (connected.value || connecting.value) {
    disconnectRDP()
  }

  selectedRelay.value = undefined
}

function handleRelayModeChange(): void {
  if (relayMode.value === 'manual' && !relayID.value) {
    relayID.value = healthyRelays.value[0]?.id
  }
}

function createClient(): GuacClient {
  if (!desktopCanvas.value) {
    throw new Error('远程桌面画布尚未初始化')
  }

  return new GuacClient({
    canvas: desktopCanvas.value,
    relayLatencyMs: selectedRelay.value?.latency_ms ?? -1,

    onStatus(status) {
      connectionStatus.value = status

      connected.value = status === 'connected'

      if (status === 'disconnected' || status === 'error') {
        connectionFailed.value = true
        connecting.value = false
      }

      if (status === 'connected') {
        connecting.value = false
        connectionFailed.value = false
      }
    },

    onResolution(width, height) {
      actualWidth.value = width
      actualHeight.value = height
    },

    onError(message) {
      ElMessage.error(message)
    },

    onClipboard(text) {
      clipboardText.value = text
    }
  })
}

async function connectRDP(): Promise<void> {
  if (!assetID.value || connecting.value || connected.value) {
    return
  }

  if (!auth.hasPermission('remote.rdp')) {
    ElMessage.error('当前账号没有 Windows 远程桌面权限')
    return
  }

  connecting.value = true
  connectionFailed.value = false

  try {
    await loadRelays()

    const requestResolution = resolutionValue()

    const ticketResponse = await rdpAPI.createTicket(
      assetID.value,
      {
        mode: relayMode.value,
        relay_node_id:
          relayMode.value === 'manual'
            ? relayID.value
            : undefined,
        width: requestResolution.width,
        height: requestResolution.height
      }
    )

    const actualRelay = relays.value.find(
      item => item.id === ticketResponse.relay_node_id
    )

    if (actualRelay) {
      selectedRelay.value = actualRelay
    } else {
      selectedRelay.value = undefined
    }

    if (selectedRelay.value && ticketResponse.latency_ms >= 0) {
      selectedRelay.value = {
        ...selectedRelay.value,
        latency_ms: ticketResponse.latency_ms
      }
    }

    const guac = createClient()

    client.value = guac

    const url = rdpAPI.buildWebSocketURL(
      ticketResponse.ticket
    )

    guac.connect(url, ticketResponse.ticket)

    ElMessage.success(
      `已分配中转节点：${ticketResponse.relay_name}`
    )
  } catch (error) {
    connecting.value = false
    connectionFailed.value = true

    ElMessage.error(getErrorMessage(error))
  }
}

function disconnectRDP(): void {
  const instance = client.value

  if (instance) {
    instance.dispose()
    client.value = undefined
  }

  connected.value = false
  connecting.value = false
  connectionFailed.value = false
  connectionStatus.value = 'disconnected'

  selectedRelay.value = undefined
}

async function reconnectRDP(): Promise<void> {
  disconnectRDP()

  await nextTick()

  await connectRDP()
}

function sendCtrlAltDelete(): void {
  if (!connected.value || !client.value) return

  client.value.sendCtrlAltDelete()
}

function sendClipboard(): void {
  if (!connected.value || !client.value) return

  clipboardText.value = ''
  clipboardDialog.value = true
}

async function confirmClipboard(): Promise<void> {
  if (!client.value || !connected.value) return

  try {
    await client.value.sendClipboard(clipboardText.value)

    clipboardDialog.value = false

    ElMessage.success('剪贴板内容已发送')
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
  }
}

async function toggleFullscreen(): Promise<void> {
  const container = desktopContainer.value

  if (!container) return

  try {
    if (!document.fullscreenElement) {
      await container.requestFullscreen()
    } else {
      await document.exitFullscreen()
    }
  } catch {
    ElMessage.error('浏览器不允许进入全屏模式')
  }
}

function handleFullscreenChange(): void {
  fullscreen.value = Boolean(document.fullscreenElement)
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

function prepareRDPFromRoute(): void {
  const id = routeAssetID.value
  if (!id) return

  assetID.value = id

  const mode = String(route.query.relayMode || 'auto')
  if (mode === 'auto' || mode === 'manual' || mode === 'default') {
    relayMode.value = mode
  }

  if (mode === 'manual' && route.query.relayNodeID) {
    const relayIDValue = Number(route.query.relayNodeID)
    if (Number.isSafeInteger(relayIDValue) && relayIDValue > 0) {
      relayID.value = relayIDValue
    }
  }
}

watch(
  () => route.params.id,
  () => {
    disconnectRDP()
    prepareRDPFromRoute()
  }
)

onMounted(async () => {
  await Promise.all([
    loadAssets(),
    loadRelays()
  ])

  prepareRDPFromRoute()

  document.addEventListener(
    'fullscreenchange',
    handleFullscreenChange
  )
})

onBeforeUnmount(() => {
  document.removeEventListener(
    'fullscreenchange',
    handleFullscreenChange
  )

  disconnectRDP()
})
</script>

<style scoped>
.rdp-page {
  display: flex;
  flex-direction: column;
  gap: 15px;
}

.rdp-config-card,
.rdp-toolbar-card,
.info-card {
  border-color: #e8edf4;
  border-radius: 9px;
}

.config-field {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin-bottom: 14px;
}

.config-field label {
  color: #718096;
  font-size: 11px;
}

.config-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 9px;
  padding-top: 9px;
  border-top: 1px solid #f0f2f5;
}

.status-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 6px;
  border-radius: 50%;
  background: currentColor;
}

.rdp-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}

.rdp-toolbar-left,
.rdp-toolbar-right {
  display: flex;
  align-items: center;
  gap: 11px;
}

.rdp-toolbar-left > div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}

.rdp-toolbar-left strong {
  color: #344054;
  font-size: 12px;
}

.rdp-toolbar-left small {
  color: #9aa4b3;
  font-size: 10px;
}

.windows-icon {
  display: grid;
  width: 34px;
  height: 34px;
  place-items: center;
  border-radius: 7px;
  background: #edf2ff;
  color: #4777ee;
  font-size: 22px;
}

.desktop-container {
  overflow: hidden;
  border: 1px solid #26354b;
  border-radius: 9px;
  background: #101a29;
  box-shadow: 0 8px 25px rgba(25, 40, 65, 0.1);
}

.desktop-container.fullscreen {
  position: fixed;
  inset: 0;
  z-index: 9999;
  display: flex;
  flex-direction: column;
  border-radius: 0;
}

.desktop-titlebar {
  display: flex;
  height: 39px;
  align-items: center;
  justify-content: space-between;
  padding: 0 15px;
  background: #19263a;
  color: #c5d1e2;
  font-size: 10px;
}

.desktop-title-left,
.desktop-title-right {
  display: flex;
  align-items: center;
  gap: 13px;
}

.desktop-title-right {
  color: #95a6bd;
}

.desktop-indicator {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #24b77c;
}

.desktop-canvas-wrap {
  position: relative;
  display: flex;
  min-height: 380px;
  height: min(65vh, 760px);
  align-items: center;
  justify-content: center;
  overflow: auto;
  background: #080f1b;
}

.desktop-container.fullscreen .desktop-canvas-wrap {
  flex: 1;
  height: auto;
}

.rdp-canvas {
  display: block;
  max-width: 100%;
  max-height: 100%;
  object-fit: contain;
  background: #000;
  outline: none;
}

.desktop-overlay {
  position: absolute;
  inset: 0;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background: rgba(8, 15, 27, 0.91);
  color: white;
  text-align: center;
}

.desktop-overlay-icon {
  display: grid;
  width: 63px;
  height: 63px;
  place-items: center;
  margin-bottom: 17px;
  border-radius: 14px;
  background: #1c3152;
  color: #8db1ff;
}

.desktop-overlay strong {
  font-size: 15px;
}

.desktop-overlay p {
  max-width: 330px;
  margin: 11px 0 21px;
  color: #9cabc0;
  font-size: 11px;
  line-height: 1.7;
}

.desktop-statusbar {
  display: flex;
  min-height: 37px;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 0 14px;
  background: #19263a;
  color: #9baabd;
  font-size: 10px;
}

.desktop-statusbar > div {
  display: flex;
  align-items: center;
  gap: 8px;
}

.status-indicator {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #9aa5b5;
}

.status-indicator.online {
  background: #22b87e;
}

.relay-health-list {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.relay-health-item {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}

.relay-health-item > div {
  display: flex;
  flex-direction: column;
  gap: 5px;
}

.relay-health-item strong {
  font-size: 11px;
  color: #344054;
}

.relay-health-item small {
  color: #9aa4b3;
  font-size: 10px;
}

.latency-value {
  color: #20a879;
  font-size: 11px;
  font-weight: 600;
}

.clipboard-alert {
  margin-bottom: 14px;
}

@media (max-width: 768px) {
  .rdp-toolbar {
    align-items: flex-start;
    flex-direction: column;
  }

  .rdp-toolbar-right {
    flex-wrap: wrap;
  }

  .desktop-canvas-wrap {
    height: 50vh;
    min-height: 300px;
  }

  .desktop-statusbar {
    flex-wrap: wrap;
    padding: 8px 12px;
  }
}
</style>
