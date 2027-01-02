<template>
  <div class="layout-root">
    <aside class="sidebar" :class="{ collapsed }">
      <div class="brand">
        <div class="brand-logo">
          <el-icon :size="23"><Monitor /></el-icon>
        </div>

        <div v-if="!collapsed" class="brand-text">
          <strong>SkyOps</strong>
          <span>Unified Management</span>
        </div>
      </div>

      <div v-if="!collapsed" class="sidebar-section">
        工作空间
      </div>

      <el-scrollbar class="menu-scroll">
        <el-menu
          :default-active="activeMenu"
          :collapse="collapsed"
          :collapse-transition="false"
          background-color="#172235"
          text-color="#aab5c6"
          active-text-color="#ffffff"
          @select="navigate"
        >
          <el-menu-item index="/dashboard">
            <el-icon><DataBoard /></el-icon>
            <template #title>系统概览</template>
          </el-menu-item>

          <el-menu-item
            v-if="auth.hasPermission('assets.read')"
            index="/assets"
          >
            <el-icon><Platform /></el-icon>
            <template #title>资产管理</template>
          </el-menu-item>

          <el-menu-item
            v-if="auth.hasPermission('credentials.use')"
            index="/credentials"
          >
            <el-icon><Key /></el-icon>
            <template #title>凭证保险库</template>
          </el-menu-item>

          <el-divider class="menu-divider" />

          <div v-if="!collapsed" class="sidebar-section">
            平台管理
          </div>

          <el-menu-item
            v-if="auth.hasPermission('relay.read')"
            index="/relays"
          >
            <el-icon><Connection /></el-icon>
            <template #title>中转加速节点</template>
          </el-menu-item>

          <el-menu-item
            v-if="auth.hasPermission('panels.read')"
            index="/panels"
          >
            <el-icon><Connection /></el-icon>
            <template #title>第三方面板</template>
          </el-menu-item>

          <el-menu-item
            v-if="auth.hasPermission('cdn.read')"
            index="/cdn"
          >
            <el-icon><Promotion /></el-icon>
            <template #title>CDN 管理</template>
          </el-menu-item>

          <el-divider class="menu-divider" />

          <el-menu-item
            v-if="auth.hasPermission('audit.read')"
            index="/audit"
          >
            <el-icon><Document /></el-icon>
            <template #title>操作审计</template>
          </el-menu-item>
        </el-menu>
      </el-scrollbar>

      <div class="sidebar-footer">
        <div class="system-status">
          <span class="status-dot" />
          <span v-if="!collapsed">管理服务运行中</span>
        </div>

        <div v-if="!collapsed" class="sidebar-version">
          SkyOps · v1.0
        </div>
      </div>
    </aside>

    <main class="main-area" :class="{ expanded: collapsed }">
      <header class="topbar">
        <div class="topbar-left">
          <el-button
            text
            class="collapse-button"
            @click="collapsed = !collapsed"
          >
            <el-icon :size="19">
              <Expand v-if="collapsed" />
              <Fold v-else />
            </el-icon>
          </el-button>

          <div
            v-if="isRemoteWorkspace"
            class="workspace-breadcrumb"
          >
            <el-button
              text
              type="primary"
              @click="backToAssets"
            >
              <el-icon><ArrowLeft /></el-icon>
              返回资产管理
            </el-button>

            <el-icon><ArrowRight /></el-icon>

            <span>{{ workspaceTitle }}</span>
          </div>

          <el-breadcrumb v-else separator="/">
            <el-breadcrumb-item>工作空间</el-breadcrumb-item>
            <el-breadcrumb-item>
              {{ currentTitle }}
            </el-breadcrumb-item>
          </el-breadcrumb>
        </div>

        <div class="topbar-right">
          <el-tooltip content="刷新当前页面">
            <el-button
              circle
              text
              @click="refreshPage"
            >
              <el-icon><Refresh /></el-icon>
            </el-button>
          </el-tooltip>

          <el-dropdown trigger="click" @command="handleCommand">
            <div class="user-profile">
              <el-avatar :size="32">
                {{ avatarText }}
              </el-avatar>

              <div class="user-info">
                <strong>{{ auth.user?.nickname || auth.user?.username }}</strong>
                <span>
                  {{ auth.isSuperuser ? '超级管理员' : '系统用户' }}
                </span>
              </div>

              <el-icon><ArrowDown /></el-icon>
            </div>

            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="password">
                  <el-icon><Lock /></el-icon>
                  修改密码
                </el-dropdown-item>

                <el-dropdown-item command="secondary">
                  <el-icon><Lock /></el-icon>
                  二级操作密码（{{ auth.user?.secondary_password_configured ? '已设置' : '未设置' }}）
                </el-dropdown-item>

                <el-dropdown-item command="logout" divided>
                  <el-icon><SwitchButton /></el-icon>
                  退出登录
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </div>
      </header>

      <section class="content-area">
        <router-view v-slot="{ Component }">
          <transition name="page-fade" mode="out-in">
            <component :is="Component" :key="$route.fullPath" />
          </transition>
        </router-view>
      </section>
    </main>

    <SecondaryPasswordDialog ref="secondary" />
    <el-dialog
      v-model="passwordDialog"
      title="修改登录密码"
      width="430px"
      destroy-on-close
    >
      <el-form
        ref="passwordFormRef"
        :model="passwordForm"
        :rules="passwordRules"
        label-position="top"
      >
        <el-form-item label="当前密码" prop="old_password">
          <el-input
            v-model="passwordForm.old_password"
            type="password"
            show-password
            autocomplete="current-password"
          />
        </el-form-item>

        <el-form-item label="新密码" prop="new_password">
          <el-input
            v-model="passwordForm.new_password"
            type="password"
            show-password
            autocomplete="new-password"
          />
        </el-form-item>

        <el-form-item label="确认新密码" prop="confirm_password">
          <el-input
            v-model="passwordForm.confirm_password"
            type="password"
            show-password
            autocomplete="new-password"
          />
        </el-form-item>
      </el-form>

      <template #footer>
        <el-button @click="passwordDialog = false">
          取消
        </el-button>

        <el-button
          type="primary"
          :loading="passwordLoading"
          @click="submitPassword"
        >
          保存修改
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox, type FormInstance, type FormRules } from 'element-plus'

import { useAuthStore } from '../stores/auth'

import SecondaryPasswordDialog from '../components/SecondaryPasswordDialog.vue'

const secondary = ref<InstanceType<typeof SecondaryPasswordDialog>>()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const collapsed = ref(false)
const passwordDialog = ref(false)
const passwordLoading = ref(false)
const passwordFormRef = ref<FormInstance>()

const passwordForm = reactive({
  old_password: '',
  new_password: '',
  confirm_password: ''
})

const passwordRules: FormRules = {
  old_password: [
    { required: true, message: '请输入当前密码', trigger: 'blur' }
  ],
  new_password: [
    { required: true, message: '请输入新密码', trigger: 'blur' },
    { min: 12, message: '新密码至少需要 12 位', trigger: 'blur' }
  ],
  confirm_password: [
    {
      validator: (_rule, value: string, callback) => {
        if (!value) {
          callback(new Error('请确认新密码'))
        } else if (value !== passwordForm.new_password) {
          callback(new Error('两次输入的密码不一致'))
        } else {
          callback()
        }
      },
      trigger: 'blur'
    }
  ]
}

const isRemoteWorkspace = computed(() =>
  route.path.includes('/terminal') ||
  route.path.includes('/rdp') ||
  route.path.includes('/files')
)

const activeMenu = computed(() => {
  if (typeof route.meta.activeMenu === 'string') {
    return route.meta.activeMenu
  }

  if (isRemoteWorkspace.value) {
    return '/assets'
  }

  return route.path
})

const workspaceTitle = computed(() => {
  if (route.path.includes('/terminal')) return 'SSH 终端'
  if (route.path.includes('/rdp')) return 'Windows 远程桌面'
  if (route.path.includes('/files')) return 'SFTP 文件管理'
  return '远程工作区'
})

function backToAssets(): void {
  void router.push('/assets')
}

const currentTitle = computed(() => {
  return typeof route.meta.title === 'string'
    ? route.meta.title
    : '工作空间'
})

const avatarText = computed(() => {
  const name = auth.user?.nickname || auth.user?.username || '用户'
  return name.slice(0, 1).toUpperCase()
})

function navigate(path: string): void {
  void router.push(path)
}

function refreshPage(): void {
  window.location.reload()
}

function handleCommand(command: string): void {
  if (command === 'secondary') {
    secondary.value?.open()
    return
  }
  if (command === 'password') {
    passwordDialog.value = true
    return
  }

  if (command === 'logout') {
    void logout()
  }
}

async function logout(): Promise<void> {
  try {
    await ElMessageBox.confirm(
      '确定要退出当前账号吗？',
      '退出登录',
      {
        type: 'warning',
        confirmButtonText: '退出登录',
        cancelButtonText: '取消'
      }
    )

    await auth.logout()

    ElMessage.success('已退出登录')
    await router.replace('/login')
  } catch {
    return
  }
}

async function submitPassword(): Promise<void> {
  if (!passwordFormRef.value) {
    return
  }

  const valid = await passwordFormRef.value.validate().catch(() => false)

  if (!valid) {
    return
  }

  passwordLoading.value = true

  try {
    await auth.changePassword({
      old_password: passwordForm.old_password,
      new_password: passwordForm.new_password
    })

    ElMessage.success('密码修改成功，请重新登录')

    passwordDialog.value = false

    await auth.logout()
    await router.replace('/login')
  } finally {
    passwordLoading.value = false
  }
}
</script>

<style scoped>
.layout-root {
  min-height: 100vh;
  background: #f5f7fb;
}

.sidebar {
  position: fixed;
  z-index: 100;
  inset: 0 auto 0 0;
  display: flex;
  flex-direction: column;
  width: 238px;
  background: #172235;
  transition: width 0.2s ease;
}

.sidebar.collapsed {
  width: 64px;
}

.brand {
  display: flex;
  align-items: center;
  gap: 12px;
  height: 68px;
  padding: 0 17px;
  border-bottom: 1px solid rgba(255,255,255,0.07);
}

.brand-logo {
  display: grid;
  flex: 0 0 36px;
  width: 36px;
  height: 36px;
  place-items: center;
  border-radius: 9px;
  background: #3867ed;
  color: #fff;
}

.brand-text {
  display: flex;
  flex-direction: column;
  gap: 4px;
  overflow: hidden;
  white-space: nowrap;
}

.brand-text strong {
  color: #fff;
  font-size: 15px;
}

.brand-text span {
  color: #8997aa;
  font-size: 10px;
}

.sidebar-section {
  padding: 20px 20px 9px;
  color: #718096;
  font-size: 11px;
  letter-spacing: 1px;
}

.menu-scroll {
  flex: 1;
  min-height: 0;
}

.sidebar :deep(.el-menu) {
  border-right: 0;
}

.sidebar :deep(.el-menu-item) {
  height: 45px;
  margin: 4px 10px;
  border-radius: 7px;
}

.sidebar :deep(.el-menu-item.is-active) {
  background: #3867ed;
}

.sidebar :deep(.el-menu-item:hover) {
  background: #263750;
}

.sidebar :deep(.el-menu-item.is-active:hover) {
  background: #3867ed;
}

.sidebar :deep(.el-menu-item .el-icon) {
  font-size: 17px;
}

.sidebar :deep(.menu-divider) {
  margin: 10px 18px;
  border-color: rgba(255,255,255,0.08);
}

.sidebar-footer {
  padding: 15px 17px;
  border-top: 1px solid rgba(255,255,255,0.07);
}

.system-status {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #a7b6c9;
  font-size: 12px;
}

.status-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #36c58a;
  box-shadow: 0 0 8px rgba(54,197,138,0.5);
}

.sidebar-version {
  margin-top: 12px;
  color: #718096;
  font-size: 10px;
}

.main-area {
  min-height: 100vh;
  margin-left: 238px;
  transition: margin-left 0.2s ease;
}

.main-area.expanded {
  margin-left: 64px;
}

.topbar {
  position: sticky;
  top: 0;
  z-index: 50;
  display: flex;
  align-items: center;
  justify-content: space-between;
  height: 68px;
  padding: 0 28px;
  border-bottom: 1px solid #edf0f4;
  background: rgba(255,255,255,0.96);
  backdrop-filter: blur(12px);
}

.topbar-left,
.topbar-right {
  display: flex;
  align-items: center;
  gap: 17px;
}

.collapse-button {
  font-size: 18px;
}

.workspace-breadcrumb {
  display: flex;
  align-items: center;
  gap: 9px;
  font-size: 11px;
  color: #7e8a9b;
}

.workspace-breadcrumb span {
  color: #344054;
  font-weight: 600;
}

.user-profile {
  display: flex;
  align-items: center;
  gap: 9px;
  cursor: pointer;
}

.user-info {
  display: flex;
  flex-direction: column;
  gap: 3px;
}

.user-info strong {
  color: #344054;
  font-size: 12px;
}

.user-info span {
  color: #98a2b3;
  font-size: 10px;
}

.content-area {
  min-height: calc(100vh - 68px);
  padding: 26px 28px;
}

.page-fade-enter-active,
.page-fade-leave-active {
  transition: opacity 0.12s ease;
}

.page-fade-enter-from,
.page-fade-leave-to {
  opacity: 0;
}

@media (max-width: 768px) {
  .sidebar {
    width: 64px;
  }

  .sidebar:not(.collapsed) {
    width: 238px;
  }

  .main-area {
    margin-left: 64px;
  }

  .content-area {
    padding: 18px 12px;
  }

  .topbar {
    padding: 0 12px;
  }

  .user-info {
    display: none;
  }
}
</style>
