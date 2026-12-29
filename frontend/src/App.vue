<script setup lang="ts">
import { onMounted, ref } from 'vue'

interface APIResponse<T> {
  code: number
  message: string
  data: T
  request_id?: string
}

interface HealthInfo {
  status: string
  database: string
  time: string
}

interface VersionInfo {
  name: string
  version: string
  commit: string
  environment: string
  go_version: string
}

const loading = ref(false)
const connected = ref(false)

const health = ref<HealthInfo | null>(null)
const version = ref<VersionInfo | null>(null)

const errorMessage = ref('')

async function request<T>(url: string): Promise<T> {
  const response = await fetch(url, {
    method: 'GET',
    headers: {
      Accept: 'application/json'
    }
  })

  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`)
  }

  const result = await response.json() as APIResponse<T>

  if (result.code !== 0) {
    throw new Error(result.message || 'API request failed')
  }

  return result.data
}

async function checkBackend(): Promise<void> {
  loading.value = true
  errorMessage.value = ''
  connected.value = false

  try {
    const [healthData, versionData] = await Promise.all([
      request<HealthInfo>('/api/v1/health'),
      request<VersionInfo>('/api/v1/version')
    ])

    health.value = healthData
    version.value = versionData

    connected.value = true
  } catch (error) {
    health.value = null
    version.value = null

    errorMessage.value =
      error instanceof Error
        ? error.message
        : '无法连接后端服务'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void checkBackend()
})
</script>

<template>
  <main class="page">
    <section class="container">
      <header class="header">
        <div class="brand">
          <div class="brand-icon">
            M
          </div>

          <div>
            <h1>综合管理平台</h1>
            <p>统一服务器、面板与 CDN 管理</p>
          </div>
        </div>

        <span
          class="status"
          :class="connected ? 'online' : 'offline'"
        >
          <span class="status-dot"></span>

          {{ connected ? '服务正常' : '等待连接' }}
        </span>
      </header>

      <section class="welcome">
        <div class="eyebrow">
          MANAGEMENT PLATFORM
        </div>

        <h2>欢迎使用综合管理平台</h2>

        <p>
          从一个管理入口，统一管理服务器、第三方面板和 CDN 基础设施。
        </p>
      </section>

      <section class="panel">
        <div class="panel-header">
          <div>
            <h3>系统运行状态</h3>
            <p>实时检查 Go 后端及 PostgreSQL 数据库</p>
          </div>

          <button
            type="button"
            :disabled="loading"
            @click="checkBackend"
          >
            {{ loading ? '检查中...' : '重新检查' }}
          </button>
        </div>

        <div class="status-grid">
          <div class="status-card">
            <span>后端服务</span>

            <strong :class="connected ? 'success' : 'danger'">
              {{ connected ? '运行正常' : '未连接' }}
            </strong>
          </div>

          <div class="status-card">
            <span>PostgreSQL</span>

            <strong
              :class="
                health?.database === 'connected'
                  ? 'success'
                  : 'danger'
              "
            >
              {{
                health?.database === 'connected'
                  ? '连接正常'
                  : '未连接'
              }}
            </strong>
          </div>

          <div class="status-card">
            <span>应用版本</span>

            <strong>
              {{ version?.version || '-' }}
            </strong>
          </div>

          <div class="status-card">
            <span>运行环境</span>

            <strong>
              {{ version?.environment || '-' }}
            </strong>
          </div>
        </div>

        <div
          v-if="errorMessage"
          class="error-message"
        >
          {{ errorMessage }}
        </div>

        <div
          v-if="health"
          class="last-check"
        >
          最近检查：{{ health.time }}
        </div>
      </section>

      <footer class="footer">
        综合管理平台 · {{ version?.name || 'xiagaoxiagmu' }}
      </footer>
    </section>
  </main>
</template>

<style>
:root {
  font-family:
    Inter,
    -apple-system,
    BlinkMacSystemFont,
    "Segoe UI",
    "Microsoft YaHei",
    sans-serif;

  color: #e5e7eb;
  background: #0b1120;

  font-synthesis: none;
  text-rendering: optimizeLegibility;
  -webkit-font-smoothing: antialiased;
}

* {
  box-sizing: border-box;
}

body {
  margin: 0;
  min-width: 320px;
  min-height: 100vh;
}

button {
  font: inherit;
}

.page {
  min-height: 100vh;
  padding: 48px 24px;
  background:
    radial-gradient(
      ellipse at top left,
      rgba(37, 99, 235, 0.14),
      transparent 45%
    ),
    #0b1120;
}

.container {
  width: 100%;
  max-width: 1080px;
  margin: 0 auto;
}

.header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  padding-bottom: 32px;
  border-bottom: 1px solid #263247;
}

.brand {
  display: flex;
  align-items: center;
  gap: 14px;
}

.brand-icon {
  display: grid;
  width: 44px;
  height: 44px;
  place-items: center;
  border-radius: 12px;
  background: #2563eb;
  color: white;
  font-size: 22px;
  font-weight: 800;
}

.brand h1 {
  margin: 0;
  font-size: 19px;
}

.brand p {
  margin: 5px 0 0;
  color: #94a3b8;
  font-size: 13px;
}

.status {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
}

.status-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: currentColor;
}

.online {
  color: #34d399;
}

.offline {
  color: #f87171;
}

.welcome {
  padding: 68px 0 48px;
}

.eyebrow {
  color: #60a5fa;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 2px;
}

.welcome h2 {
  margin: 18px 0 12px;
  font-size: clamp(26px, 5vw, 38px);
  font-weight: 700;
  letter-spacing: -1px;
}

.welcome p {
  max-width: 600px;
  color: #94a3b8;
  font-size: 15px;
  line-height: 1.8;
}

.panel {
  padding: 28px;
  border: 1px solid #263247;
  border-radius: 16px;
  background: rgba(17, 27, 46, 0.88);
}

.panel-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 20px;
  margin-bottom: 26px;
}

.panel-header h3 {
  margin: 0;
  font-size: 17px;
}

.panel-header p {
  margin: 8px 0 0;
  color: #94a3b8;
  font-size: 13px;
}

.panel-header button {
  padding: 9px 16px;
  border: 0;
  border-radius: 8px;
  background: #2563eb;
  color: white;
  cursor: pointer;
}

.panel-header button:disabled {
  opacity: 0.5;
  cursor: not-allowed;
}

.status-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 14px;
}

.status-card {
  display: flex;
  flex-direction: column;
  gap: 14px;
  padding: 20px;
  border: 1px solid #263247;
  border-radius: 10px;
  background: #111b2e;
}

.status-card span {
  color: #94a3b8;
  font-size: 13px;
}

.status-card strong {
  font-size: 16px;
}

.success {
  color: #34d399;
}

.danger {
  color: #f87171;
}

.error-message {
  margin-top: 20px;
  padding: 12px 14px;
  border: 1px solid rgba(248, 113, 113, 0.3);
  border-radius: 8px;
  background: rgba(127, 29, 29, 0.2);
  color: #fca5a5;
  font-size: 13px;
  overflow-wrap: anywhere;
}

.last-check {
  margin-top: 20px;
  color: #64748b;
  font-size: 12px;
}

.footer {
  padding: 32px 0;
  color: #64748b;
  text-align: center;
  font-size: 12px;
}

@media (max-width: 680px) {
  .page {
    padding: 24px 16px;
  }

  .header {
    align-items: flex-start;
  }

  .status-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .panel {
    padding: 18px;
  }

  .welcome {
    padding: 48px 0 32px;
  }

  .panel-header {
    align-items: flex-start;
  }
}
</style>
