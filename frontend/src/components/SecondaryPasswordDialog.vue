<template>
  <el-dialog v-model="visible" title="二级操作密码" width="min(440px, 94vw)"
    append-to-body destroy-on-close :close-on-click-modal="false" @close="clear">
    <el-alert type="info" :closable="false" show-icon
      title="用于临时查看凭证。设置或修改后，当前登录会话保持有效。" />
    <el-form label-position="top" @submit.prevent="submit">
      <el-form-item label="当前登录密码">
        <el-input v-model="login" type="password" autocomplete="current-password" />
      </el-form-item>
      <el-form-item v-if="configured" label="原二级操作密码">
        <el-input v-model="current" type="password" autocomplete="off" />
      </el-form-item>
      <el-form-item label="新二级操作密码">
        <el-input v-model="next" type="password" autocomplete="new-password"
          placeholder="6 至 128 字节，不能与登录密码相同" />
      </el-form-item>
      <el-form-item label="确认新二级操作密码">
        <el-input v-model="again" type="password" autocomplete="new-password" @keyup.enter="submit" />
      </el-form-item>
    </el-form>
    <template #footer>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="busy" @click="submit">保存</el-button>
    </template>
  </el-dialog>
</template>
<script setup lang="ts">
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const configured = computed(() => Boolean(auth.user?.secondary_password_configured))
const visible = ref(false)
const busy = ref(false)
const login = ref('')
const current = ref('')
const next = ref('')
const again = ref('')
function clear() {
  login.value = current.value = next.value = again.value = ''
}
defineExpose({ open() { if (!busy.value) { clear(); visible.value = true } } })

async function submit() {
  if (busy.value || !visible.value) return
  if (!login.value) return ElMessage.warning('请输入当前登录密码')
  if (configured.value && !current.value) return ElMessage.warning('请输入原二级操作密码')
  const size = new TextEncoder().encode(next.value).length
  if (size < 6 || size > 128) return ElMessage.warning('二级操作密码长度须为 6 至 128 字节')
  if (login.value === next.value) return ElMessage.warning('二级操作密码不能与登录密码相同')
  if (next.value !== again.value) return ElMessage.warning('两次输入的新密码不一致')
  busy.value = true
  try {
    await auth.updateSecondaryPassword({
      current_login_password: login.value,
      current_secondary_password: current.value || undefined,
      new_secondary_password: next.value
    })
    visible.value = false
    ElMessage.success('二级操作密码已保存')
  } catch {
    // The HTTP interceptor displays the server message.
  } finally {
    clear()
    busy.value = false
  }
}
</script>
<style scoped>
.el-form { margin-top: 18px; }
</style>
