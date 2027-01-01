<template>
  <div class="app-page terminal-page">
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
        <h1 class="page-title">SSH 远程终端</h1>
        <p class="page-description">
          通过加密 WebSocket 建立远程服务器交互式终端
        </p>
      </div>

      <el-tag :type="connectionTagType" effect="light">
        <span class="connection-dot" />
        {{ connectionText }}
      </el-tag>
    </div>

    <el-card shadow="never" class="terminal-toolbar">
      <div class="toolbar">
        <div class="asset-select">
          <label>目标服务器</label>
          <el-select
            v-model="selectedAssetID"
            placeholder="选择需要连接的服务器"
            filterable
            clearable
            style="width: 270px"
            @change="handleAssetChange"
          >
            <el-option
              v-for="asset in serverAssets"
              :key="asset.id"
              :label="`${asset.name} · ${asset.host}`"
              :value="asset.id"
            />
          </el-select>
        </div>

        <el-button
          type="primary"
          :disabled="!selectedAssetID || connected"
          :loading="connecting"
          :icon="VideoPlay"
          @click="connectTerminal"
        >
          连接终端
        </el-button>

        <el-button
          :disabled="!connected"
          :icon="VideoPause"
          @click="disconnectTerminal"
        >
          断开
        </el-button>

        <el-button
          :disabled="!terminal"
          :icon="Refresh"
          @click="clearTerminal"
        >
          清屏
        </el-button>

        <el-button
          :disabled="!selectedAssetID || connected || connecting"
          :icon="Connection"
          @click="connectTerminal"
        >
          重新连接
        </el-button>
      </div>
    </el-card>

    <el-card shadow="never" class="terminal-card">
      <div class="terminal-header">
        <div class="terminal-tabs">
          <span class="terminal-indicator" />
          <span>SSH Terminal</span>
          <span v-if="currentAsset" class="terminal-host">
            {{ currentAsset.host }}
          </span>
        </div>

        <div class="terminal-header-actions">
          <el-tooltip content="适应窗口">
            <el-button
              text
              circle
              :icon="FullScreen"
              @click="fitTerminal"
            />
          </el-tooltip>
        </div>
      </div>

      <div ref="terminalContainer" class="terminal-container" />

      <div v-if="!connected" class="terminal-overlay">
        <div class="terminal-overlay-icon">
          <el-icon><Monitor /></el-icon>
        </div>
        <strong>{{ overlayTitle }}</strong>
        <p>{{ overlayDescription }}</p>

        <el-button
          v-if="selectedAssetID && !connecting"
          type="primary"
          @click="connectTerminal"
        >
          {{ connectionFailed ? '重新连接' : '连接服务器' }}
        </el-button>
      </div>

      <div class="terminal-statusbar">
        <div>
          <span class="status-indicator" :class="{ online: connected }" />
          {{ connectionText }}
        </div>

        <span>{{ terminalSize }}</span>
        <span v-if="currentAsset">
          {{ currentAsset.name }}
        </span>
      </div>
    </el-card>

    <el-card shadow="never" class="quick-command-card">
      <template #header>
        <div class="quick-header">
          <strong>常用快捷命令</strong>
          <span>点击后发送到当前终端</span>
        </div>
      </template>

      <div class="quick-commands">
        <el-button
          v-for="item in quickCommands"
          :key="item.command"
          size="small"
          plain
          :disabled="!connected"
          @click="sendCommand(item.command)"
        >
          {{ item.label }}
        </el-button>
      </div>
    </el-card>

    <div class="terminal-warning">
      <el-icon><Warning /></el-icon>
      远程终端拥有目标 SSH 账户对应的操作权限。请确认命令后再执行。
    </div>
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
  Terminal as XTerminal
} from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import {
  VideoPlay,
  VideoPause,
  Refresh,
  Connection,
  FullScreen,
  Monitor,
  Warning
} from '@element-plus/icons-vue'

import { assetsAPI, remoteAPI, type Asset } from '../api/modules'
import { getErrorMessage } from '../api/http'

const serverAssets = ref<Asset[]>([])
const selectedAssetID = ref<number | undefined>()

const terminalContainer = ref<HTMLDivElement>()

const terminal = shallowRef<XTerminal>()
const fitAddon = shallowRef<FitAddon>()
const socket = shallowRef<WebSocket>()

const connected = ref(false)
const connecting = ref(false)
const connectionFailed = ref(false)

const rows = ref(24)
const cols = ref(80)

let pingTimer: ReturnType<typeof setInterval> | undefined
let resizeObserver: ResizeObserver | undefined
let reconnectRequested = false
let disposed = false

const currentAsset = computed(() =>
  serverAssets.value.find(item => item.id === selectedAssetID.value)
)

const connectionText = computed(() => {
  if (connecting.value) return '正在连接'
  if (connected.value) return '已连接'
  if (connectionFailed.value) return '连接失败'
  return '未连接'
})

const connectionTagType = computed(() => {
  if (connected.value) return 'success'
  if (connecting.value) return 'warning'
  if (connectionFailed.value) return 'danger'
  return 'info'
})

const terminalSize = computed(
  () => `${cols.value} 列 × ${rows.value} 行`
)

const overlayTitle = computed(() => {
  if (connecting.value) return '正在建立 SSH 连接'
  if (connectionFailed.value) return '终端连接已断开'
  return '终端尚未连接'
})

const overlayDescription = computed(() => {
  if (connecting.value) return '正在验证一次性连接票据并建立远程会话'
  if (connectionFailed.value) return '请检查服务器网络、SSH 服务和凭证配置'
  return '选择一台服务器，点击连接终端开始远程运维'
})

const quickCommands = [
  { label: '系统信息', command: 'uname -a' },
  { label: 'CPU / 内存', command: 'free -h && uptime' },
  { label: '磁盘空间', command: 'df -h' },
  { label: '网络接口', command: 'ip -brief address' },
  { label: '运行进程', command: 'ps aux --sort=-%cpu | head' },
  { label: '服务状态', command: 'systemctl --failed' },
  { label: 'IP 连接', command: 'ss -s' },
  { label: '清屏', command: 'clear' }
]

function initializeTerminal(): void {
  if (!terminalContainer.value || terminal.value) return

  const instance = new XTerminal({
    cursorBlink: true,
    cursorStyle: 'bar',
    fontSize: 13,
    fontFamily: 'Consolas, "SFMono-Regular", monospace',
    lineHeight: 1.3,
    scrollback: 5000,
    allowProposedApi: false,
    theme: {
      background: '#111a29',
      foreground: '#d6e0ef',
      cursor: '#ffffff',
      cursorAccent: '#111a29',
      selectionBackground: '#365b91',
      black: '#172235',
      red: '#ef6464',
      green: '#43c78c',
      yellow: '#e5bd65',
      blue: '#6499f2',
      magenta: '#b88aee',
      cyan: '#58c6d5',
      white: '#d6e0ef'
    }
  })

  const fit = new FitAddon()

  instance.loadAddon(fit)
  instance.open(terminalContainer.value)

  terminal.value = instance
  fitAddon.value = fit

  instance.onData(data => {
    if (socket.value?.readyState === WebSocket.OPEN) {
      socket.value.send(JSON.stringify({
        type: 'input',
        data
      }))
    }
  })

  instance.onResize(size => {
    rows.value = size.rows
    cols.value = size.cols

    if (socket.value?.readyState === WebSocket.OPEN) {
      socket.value.send(JSON.stringify({
        type: 'resize',
        rows: size.rows,
        cols: size.cols
      }))
    }
  })

  fit.fit()
  instance.write('欢迎使用 SkyOps SSH 终端\r\n')
  instance.write('请选择服务器并建立连接。\r\n')
}

function fitTerminal(): void {
  if (!fitAddon.value) return

  try {
    fitAddon.value.fit()
  } catch {
    return
  }
}

function sendCommand(command: string): void {
  if (!connected.value || socket.value?.readyState !== WebSocket.OPEN) {
    ElMessage.warning('请先连接服务器')
    return
  }

  socket.value.send(JSON.stringify({
    type: 'input',
    data: `${command}\n`
  }))
}

function sendHeartbeat(): void {
  if (socket.value?.readyState === WebSocket.OPEN) {
    socket.value.send(JSON.stringify({
      type: 'ping'
    }))
  }
}

function stopHeartbeat(): void {
  if (pingTimer) {
    clearInterval(pingTimer)
    pingTimer = undefined
  }
}

function startHeartbeat(): void {
  stopHeartbeat()
  pingTimer = setInterval(sendHeartbeat, 25000)
}

function buildWebSocketURL(ticket: string): string {
  const configured = import.meta.env.VITE_WS_BASE_URL

  let url: URL

  if (configured) {
    url = new URL(configured, window.location.origin)
  } else {
    url = new URL('/ws/terminal', window.location.origin)
  }

  if (url.protocol === 'http:') {
    url.protocol = 'ws:'
  } else if (url.protocol === 'https:') {
    url.protocol = 'wss:'
  }

  if (url.protocol !== 'ws:' && url.protocol !== 'wss:') {
    throw new Error('WebSocket 地址协议不正确')
  }

  url.pathname = '/ws/terminal'
  url.search = ''
  url.hash = ''

  return url.toString()
}

async function connectTerminal(): Promise<void> {
  const assetID = selectedAssetID.value

  if (!assetID || connecting.value || connected.value) {
    return
  }

  if (disposed) return

  connecting.value = true
  connectionFailed.value = false
  reconnectRequested = true

  await nextTick()
  initializeTerminal()
  fitTerminal()

  try {
    const ticket = await remoteAPI.createTerminalTicket(
      assetID,
      rows.value,
      cols.value
    )

    if (!reconnectRequested || disposed) {
      return
    }

    const url = buildWebSocketURL(ticket.ticket)

    const ws = new WebSocket(url)
    socket.value = ws

    ws.onopen = () => {
      if (socket.value !== ws) return

      ws.send(JSON.stringify({ type: 'auth', ticket: ticket.ticket }))

      connected.value = true
      connecting.value = false
      connectionFailed.value = false

      terminal.value?.write('\r\n\x1b[32m[连接成功]\x1b[0m\r\n')
      startHeartbeat()
      fitTerminal()
    }

    ws.onmessage = event => {
      if (socket.value !== ws) return

      if (typeof event.data !== 'string') return

      try {
        const message: {
          type: string
          data?: string
          message?: string
        } = JSON.parse(event.data)

        switch (message.type) {
          case 'connected':
            terminal.value?.write('\r\n\x1b[32m[远程终端已就绪]\x1b[0m\r\n')
            break

          case 'output':
            if (message.data) {
              terminal.value?.write(message.data)
            }
            break

          case 'pong':
            break

          case 'error':
            terminal.value?.write(
              `\r\n\x1b[31m[终端错误] ${message.message || '连接异常'}\x1b[0m\r\n`
            )
            break
        }
      } catch {
        terminal.value?.write(String(event.data))
      }
    }

    ws.onerror = () => {
      if (socket.value !== ws) return

      terminal.value?.write('\r\n\x1b[31m[WebSocket 连接异常]\x1b[0m\r\n')
    }

    ws.onclose = () => {
      if (socket.value !== ws) return

      connected.value = false
      connecting.value = false
      connectionFailed.value = true

      stopHeartbeat()

      terminal.value?.write('\r\n\x1b[33m[连接已断开]\x1b[0m\r\n')

      socket.value = undefined
    }
  } catch (error) {
    connecting.value = false
    connected.value = false
    connectionFailed.value = true

    ElMessage.error(getErrorMessage(error))
    terminal.value?.write('\r\n\x1b[31m[连接失败]\x1b[0m\r\n')
  }
}

function disconnectTerminal(): void {
  reconnectRequested = false
  stopHeartbeat()

  const ws = socket.value
  socket.value = undefined

  if (ws && ws.readyState !== WebSocket.CLOSED) {
    ws.close(1000, 'user disconnected')
  }

  connected.value = false
  connecting.value = false
  connectionFailed.value = false

  terminal.value?.write('\r\n\x1b[33m[已主动断开连接]\x1b[0m\r\n')
}

function clearTerminal(): void {
  terminal.value?.clear()
}

function handleAssetChange(): void {
  if (connected.value || connecting.value) {
    disconnectTerminal()
  }

  terminal.value?.write('\r\n目标服务器已切换。\r\n')
}

async function loadAssets(): Promise<void> {
  try {
    const result = await assetsAPI.list({
      page: 1,
      page_size: 100,
      status: 1
    })

    serverAssets.value = (result.items || []).filter(item =>
      ['server', 'cloud'].includes(item.type)
    )
  } catch (error) {
    ElMessage.error(getErrorMessage(error))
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

function prepareTerminalFromRoute(): void {
  if (!routeAssetID.value) return
  selectedAssetID.value = routeAssetID.value
}

watch(
  () => route.params.id,
  value => {
    if (!value) return

    const id = Number(value)
    if (!Number.isSafeInteger(id) || id <= 0) return

    disconnectTerminal()
    selectedAssetID.value = id
  }
)

onMounted(async () => {
  disposed = false

  await loadAssets()
  prepareTerminalFromRoute()
  await nextTick()

  initializeTerminal()

  resizeObserver = new ResizeObserver(() => {
    fitTerminal()
  })

  if (terminalContainer.value) {
    resizeObserver.observe(terminalContainer.value)
  }
})

onBeforeUnmount(() => {
  disposed = true
  reconnectRequested = false

  stopHeartbeat()
  resizeObserver?.disconnect()

  const ws = socket.value
  socket.value = undefined

  if (ws && ws.readyState !== WebSocket.CLOSED) {
    ws.close(1000, 'page destroyed')
  }

  terminal.value?.dispose()
  terminal.value = undefined
  fitAddon.value = undefined

  connected.value = false
  connecting.value = false
})
</script>

<style scoped>
.terminal-page {
  display: flex;
  flex-direction: column;
  gap: 15px;
}

.terminal-toolbar,
.terminal-card,
.quick-command-card {
  border-color: #e9edf4;
  border-radius: 9px;
}

.terminal-toolbar .toolbar {
  display: flex;
  align-items: flex-end;
  flex-wrap: wrap;
  gap: 12px;
  margin: 0;
}

.asset-select {
  display: flex;
  flex-direction: column;
  gap: 7px;
  margin-right: auto;
}

.asset-select label {
  color: #667085;
  font-size: 11px;
}

.connection-dot {
  display: inline-block;
  width: 7px;
  height: 7px;
  margin-right: 5px;
  border-radius: 50%;
  background: currentColor;
}

.terminal-card {
  position: relative;
  overflow: hidden;
  padding: 0 !important;
}

.terminal-card :deep(.el-card__body) {
  padding: 0;
}

.terminal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 43px;
  padding: 0 16px;
  border-bottom: 1px solid #26364b;
  background: #172235;
  color: #d4deec;
}

.terminal-tabs {
  display: flex;
  align-items: center;
  gap: 9px;
  font-family: monospace;
  font-size: 11px;
}

.terminal-indicator {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: #38c78b;
}

.terminal-host {
  margin-left: 8px;
  color: #8394aa;
}

.terminal-container {
  height: 440px;
  padding: 12px;
  background: #111a29;
}

.terminal-container :deep(.xterm) {
  height: 100%;
}

.terminal-container :deep(.xterm-viewport) {
  scrollbar-width: thin;
}

.terminal-overlay {
  position: absolute;
  inset: 43px 0 37px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  background: rgba(17, 26, 41, 0.87);
  color: #fff;
  text-align: center;
  pointer-events: none;
}

.terminal-overlay > * {
  pointer-events: auto;
}

.terminal-overlay-icon {
  display: grid;
  width: 54px;
  height: 54px;
  place-items: center;
  margin-bottom: 16px;
  border-radius: 13px;
  background: rgba(255,255,255,0.1);
  color: #9cbcff;
  font-size: 24px;
}

.terminal-overlay strong {
  font-size: 14px;
}

.terminal-overlay p {
  margin: 10px 0 20px;
  color: #a5b4c9;
  font-size: 11px;
}

.terminal-statusbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 37px;
  padding: 0 15px;
  background: #172235;
  color: #9cacc1;
  font-size: 10px;
}

.terminal-statusbar > div {
  display: flex;
  align-items: center;
  gap: 7px;
}

.status-indicator {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #8994a5;
}

.status-indicator.online {
  background: #37c58b;
}

.quick-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
}

.quick-header strong {
  color: #344054;
  font-size: 13px;
}

.quick-header span {
  color: #98a2b3;
  font-size: 10px;
}

.quick-commands {
  display: flex;
  flex-wrap: wrap;
  gap: 9px;
}

.terminal-warning {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #a28b57;
  font-size: 11px;
}

@media (max-width: 768px) {
  .terminal-container {
    height: 380px;
  }

  .asset-select {
    width: 100%;
  }

  .asset-select .el-select {
    width: 100% !important;
  }

  .terminal-statusbar > span:last-child {
    display: none;
  }
}
</style>
