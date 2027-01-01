<template>
  <div class="login-page">
    <div class="login-background">
      <div class="background-circle circle-one" />
      <div class="background-circle circle-two" />
    </div>

    <div class="login-container">
      <section class="login-brand">
        <div class="brand-content">
          <div class="brand-logo">
            <el-icon :size="32"><Monitor /></el-icon>
          </div>

          <h1>SkyOps</h1>
          <p>SkyOps 运维中控 · 统一服务器与基础设施管理</p>

          <div class="brand-features">
            <div>
              <el-icon><Platform /></el-icon>
              <span>统一资产管理</span>
            </div>
            <div>
              <el-icon><Connection /></el-icon>
              <span>远程服务器运维</span>
            </div>
            <div>
              <el-icon><Promotion /></el-icon>
              <span>CDN 与第三方面板管理</span>
            </div>
          </div>
        </div>

        <div class="brand-footer">
          UNIFIED INFRASTRUCTURE MANAGEMENT
        </div>
      </section>

      <section class="login-form-area">
        <div class="login-form">
          <div class="mobile-logo">
            <div class="brand-logo">
              <el-icon :size="25"><Monitor /></el-icon>
            </div>
            <span>SkyOps</span>
          </div>

          <div class="form-heading">
            <h2>欢迎回来</h2>
            <p>请输入账号信息，登录管理控制台</p>
          </div>

          <el-form
            ref="formRef"
            :model="form"
            :rules="rules"
            size="large"
            @submit.prevent="submitLogin"
          >
            <el-form-item prop="username">
              <label class="field-label">账号</label>
              <el-input
                v-model="form.username"
                placeholder="请输入用户名"
                :prefix-icon="User"
                autocomplete="username"
                clearable
                @keyup.enter="submitLogin"
              />
            </el-form-item>

            <el-form-item prop="password">
              <label class="field-label">登录密码</label>
              <el-input
                v-model="form.password"
                type="password"
                placeholder="请输入登录密码"
                :prefix-icon="Lock"
                show-password
                autocomplete="current-password"
                @keyup.enter="submitLogin"
              />
            </el-form-item>

            <div class="login-options">
              <span class="security-tip">
                <el-icon><Lock /></el-icon>
                安全加密连接
              </span>
            </div>

            <el-button
              type="primary"
              class="login-button"
              :loading="auth.loading"
              @click="submitLogin"
            >
              {{ auth.loading ? '正在登录...' : '登 录' }}
              <el-icon v-if="!auth.loading"><Right /></el-icon>
            </el-button>
          </el-form>

          <div class="login-bottom">
            <span>安全 · 稳定 · 高效</span>
            <span>© {{ currentYear }} SkyOps</span>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>

<script setup lang="ts">
import { reactive, ref, computed } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, type FormInstance, type FormRules } from 'element-plus'
import { User, Lock } from '@element-plus/icons-vue'

import { useAuthStore } from '../stores/auth'

const auth = useAuthStore()
const router = useRouter()
const route = useRoute()

const formRef = ref<FormInstance>()

const form = reactive({
  username: '',
  password: ''
})

const currentYear = computed(() => new Date().getFullYear())

const rules: FormRules = {
  username: [
    {
      required: true,
      message: '请输入用户名',
      trigger: 'blur'
    },
    {
      min: 2,
      max: 64,
      message: '用户名长度为 2 至 64 个字符',
      trigger: 'blur'
    }
  ],
  password: [
    {
      required: true,
      message: '请输入密码',
      trigger: 'blur'
    }
  ]
}

async function submitLogin(): Promise<void> {
  if (!formRef.value || auth.loading) {
    return
  }

  const valid = await formRef.value.validate().catch(() => false)

  if (!valid) {
    return
  }

  try {
    await auth.login({
      username: form.username.trim(),
      password: form.password
    })

    ElMessage.success('登录成功')

    const redirect = route.query.redirect

    const target =
      typeof redirect === 'string' &&
      redirect.startsWith('/') &&
      !redirect.startsWith('//')
        ? redirect
        : '/dashboard'

    await router.replace(target)
  } catch {
    form.password = ''
  }
}
</script>

<style scoped>
.login-page {
  position: relative;
  display: grid;
  min-height: 100vh;
  overflow: hidden;
  place-items: center;
  padding: 32px;
  background: #f4f6fb;
}

.login-background {
  position: absolute;
  inset: 0;
  overflow: hidden;
  pointer-events: none;
}

.background-circle {
  position: absolute;
  border-radius: 50%;
  filter: blur(1px);
}

.circle-one {
  top: -260px;
  left: -150px;
  width: 600px;
  height: 600px;
  background: rgba(56, 103, 237, 0.08);
}

.circle-two {
  right: -180px;
  bottom: -280px;
  width: 650px;
  height: 650px;
  background: rgba(44, 181, 175, 0.07);
}

.login-container {
  position: relative;
  display: grid;
  grid-template-columns: 44% 56%;
  width: min(100%, 960px);
  min-height: 580px;
  overflow: hidden;
  border: 1px solid #e9edf4;
  border-radius: 18px;
  background: #fff;
  box-shadow: 0 24px 80px rgba(25, 45, 85, 0.12);
}

.login-brand {
  position: relative;
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  padding: 58px 42px 28px;
  color: #fff;
  background: linear-gradient(145deg, #172b4d, #244a83 65%, #3867ed);
}

.brand-logo {
  display: grid;
  width: 58px;
  height: 58px;
  place-items: center;
  border: 1px solid rgba(255, 255, 255, 0.22);
  border-radius: 15px;
  background: rgba(255, 255, 255, 0.14);
  color: #fff;
}

.brand-content h1 {
  margin: 28px 0 10px;
  font-size: 29px;
  font-weight: 700;
}

.brand-content > p {
  color: rgba(255, 255, 255, 0.75);
  font-size: 14px;
}

.brand-features {
  display: flex;
  flex-direction: column;
  gap: 23px;
  margin-top: 62px;
}

.brand-features > div {
  display: flex;
  align-items: center;
  gap: 13px;
  color: rgba(255, 255, 255, 0.9);
  font-size: 13px;
}

.brand-features .el-icon {
  font-size: 19px;
}

.brand-footer {
  color: rgba(255, 255, 255, 0.5);
  font-size: 9px;
  letter-spacing: 1.3px;
}

.login-form-area {
  display: grid;
  place-items: center;
  padding: 45px;
}

.login-form {
  width: min(100%, 340px);
}

.form-heading {
  margin-bottom: 38px;
}

.form-heading h2 {
  margin: 0 0 12px;
  color: #202c40;
  font-size: 26px;
  font-weight: 700;
}

.form-heading p {
  margin: 0;
  color: #929caf;
  font-size: 13px;
}

.field-label {
  display: block;
  margin-bottom: 9px;
  color: #39465c;
  font-size: 13px;
  font-weight: 600;
}

.login-form :deep(.el-form-item) {
  display: block;
  margin-bottom: 25px;
}

.login-form :deep(.el-form-item__content) {
  display: block;
}

.login-form :deep(.el-input__wrapper) {
  min-height: 46px;
  border-radius: 7px;
  box-shadow: 0 0 0 1px #e7ebf2 inset;
}

.login-form :deep(.el-input__wrapper.is-focus) {
  box-shadow: 0 0 0 1px #3867ed inset;
}

.login-options {
  display: flex;
  justify-content: flex-end;
  margin: -4px 0 24px;
}

.security-tip {
  display: flex;
  align-items: center;
  gap: 6px;
  color: #8995a8;
  font-size: 11px;
}

.login-button {
  width: 100%;
  height: 47px;
  border-radius: 7px;
  font-weight: 600;
}

.login-bottom {
  display: flex;
  flex-direction: column;
  gap: 9px;
  margin-top: 58px;
  color: #a3acba;
  font-size: 11px;
  text-align: center;
}

.mobile-logo {
  display: none;
}

@media (max-width: 720px) {
  .login-page {
    padding: 12px;
  }

  .login-container {
    grid-template-columns: 1fr;
    min-height: 540px;
  }

  .login-brand {
    display: none;
  }

  .login-form-area {
    padding: 35px 24px;
  }

  .mobile-logo {
    display: flex;
    align-items: center;
    gap: 12px;
    margin-bottom: 40px;
    color: #24344f;
    font-size: 18px;
    font-weight: 700;
  }

  .mobile-logo .brand-logo {
    width: 42px;
    height: 42px;
    border-radius: 11px;
    background: #3867ed;
  }
}
</style>
