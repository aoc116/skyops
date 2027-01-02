<template>
  <el-dialog v-model="visible" title="查看凭证内容" width="min(560px, 94vw)"
    append-to-body destroy-on-close @close="close">
    <template v-if="selected">
      <strong>{{ selected.name }}</strong>
      <div v-if="!auth.user?.secondary_password_configured" class="notice">
        <p>请先设置二级操作密码。设置完成后可在这里继续查看。</p>
        <el-button type="primary" @click="settings?.open()">去设置二级操作密码</el-button>
      </div>
      <template v-else-if="!secret">
        <p>验证后仅显示 60 秒，离开页面将自动隐藏。</p>
        <el-input v-model="password" type="password" autocomplete="off"
          placeholder="请输入二级操作密码" :disabled="busy" @keyup.enter="reveal" />
      </template>
      <template v-else>
        <p>将在 {{ seconds }} 秒后隐藏。复制后请自行清理剪贴板。</p>
        <pre v-if="selected.credential_type === 'ssh_private_key' || secret.includes('\n')"
          class="plain" tabindex="0">{{ secret }}</pre>
        <input v-else class="plain" readonly autocomplete="off" :value="secret" aria-label="凭证内容" />
      </template>
    </template>
    <template #footer>
      <el-button @click="close">{{ secret ? '隐藏并关闭' : '关闭' }}</el-button>
      <el-button v-if="secret" type="primary" @click="copy">一键复制</el-button>
      <el-button v-else-if="auth.user?.secondary_password_configured"
        type="primary" :loading="busy" @click="reveal">验证并查看</el-button>
    </template>
  </el-dialog>
  <SecondaryPasswordDialog ref="settings" />
</template>

<script setup lang="ts">
import { isAxiosError } from 'axios'
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { credentialsAPI, type CredentialMetadata } from '../api/modules'
import { useAuthStore } from '../stores/auth'
import SecondaryPasswordDialog from './SecondaryPasswordDialog.vue'

const auth = useAuthStore()
const settings = ref<InstanceType<typeof SecondaryPasswordDialog>>()
const selected = ref<CredentialMetadata>()
const visible = ref(false)
const busy = ref(false)
const password = ref('')
const secret = ref('')
const seconds = ref(0)
let deadline = 0
let timer: number | undefined
let expiry: number | undefined
let request: AbortController | undefined

function close() {
  request?.abort()
  request = undefined
  window.clearInterval(timer)
  window.clearTimeout(expiry)
  password.value = secret.value = ''
  selected.value = undefined
  busy.value = visible.value = false
  deadline = seconds.value = 0
}
defineExpose({
  open(row: CredentialMetadata) {
    close()
    selected.value = row
    visible.value = true
  }
})

async function reveal() {
  const row = selected.value
  if (busy.value || !row || secret.value || !visible.value) return
  if (!password.value) return ElMessage.warning('请输入二级操作密码')
  const controller = new AbortController()
  request = controller
  busy.value = true
  try {
    const pending = credentialsAPI.reveal(row.id, password.value, controller.signal)
    password.value = ''
    const data = await pending
    if (controller.signal.aborted || request !== controller || !visible.value || data.id !== row.id) {
      data.secret = ''
      return
    }
    secret.value = data.secret
    data.secret = ''
    seconds.value = 60
    deadline = Date.now() + 60000
    expiry = window.setTimeout(close, 60000)
    timer = window.setInterval(() => {
      seconds.value = Math.ceil((deadline - Date.now()) / 1000)
      if (seconds.value <= 0) close()
    }, 1000)
  } catch (error) {
    if (!controller.signal.aborted && isAxiosError(error) && error.response?.status === 400) {
      await auth.fetchMe().catch(() => undefined)
    }
  } finally {
    if (request === controller) {
      request = undefined
      busy.value = false
    }
  }
}
async function copy() {
  if (!secret.value || Date.now() >= deadline) return close()
  try {
    await navigator.clipboard.writeText(secret.value)
    ElMessage.success('凭证内容已复制')
  } catch {
    ElMessage.warning('系统剪贴板不可用，请手动选择并复制')
  }
}
function hideOnLeave() {
  if (document.hidden && visible.value) close()
}
watch(() => auth.user?.id, close)
watch(visible, value => { if (!value) close() }, { flush: 'sync' })
onMounted(() => document.addEventListener('visibilitychange', hideOnLeave))
onBeforeUnmount(() => {
  document.removeEventListener('visibilitychange', hideOnLeave)
  close()
})
</script>

<style scoped>
.plain {
  box-sizing: border-box;
  width: 100%;
  max-height: 40vh;
  overflow: auto;
  border: 1px solid var(--el-border-color);
  border-radius: 6px;
  background: var(--el-fill-color-light);
  color: var(--el-text-color-primary);
  padding: 12px;
  font: 14px/1.6 monospace;
  user-select: text;
}
p { color: var(--el-text-color-secondary); }
</style>
