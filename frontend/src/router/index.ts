import {
  createRouter,
  createWebHistory,
  type RouteRecordRaw
} from 'vue-router'

import { useAuthStore, setAuthRouter } from '../stores/auth'

import LoginView from '../views/LoginView.vue'
import DashboardView from '../views/DashboardView.vue'
import AssetsView from '../views/AssetsView.vue'
import CredentialsView from '../views/CredentialsView.vue'
import TerminalView from '../views/TerminalView.vue'
import FilesView from '../views/FilesView.vue'
import RdpView from '../views/RdpView.vue'
import RelaysView from '../views/RelaysView.vue'
import PanelsView from '../views/PanelsView.vue'
import CdnView from '../views/CdnView.vue'
import AuditView from '../views/AuditView.vue'

import MainLayout from '../layouts/MainLayout.vue'

declare module 'vue-router' {
  interface RouteMeta {
    title?: string
    permission?: string
    requiresAuth?: boolean
  }
}

const routes: RouteRecordRaw[] = [
  {
    path: '/login',
    name: 'Login',
    component: LoginView,
    meta: {
      title: '登录',
      requiresAuth: false
    }
  },
  {
    path: '/',
    component: MainLayout,
    redirect: '/dashboard',
    meta: {
      requiresAuth: true
    },
    children: [
      {
        path: 'dashboard',
        name: 'Dashboard',
        component: DashboardView,
        meta: {
          title: '系统概览'
        }
      },
      {
        path: 'assets',
        name: 'Assets',
        component: AssetsView,
        meta: {
          title: '资产管理',
          permission: 'assets.read'
        }
      },
      {
        path: 'credentials',
        name: 'Credentials',
        component: CredentialsView,
        meta: {
          title: '凭证保险库',
          permission: 'credentials.use'
        }
      },
      {
        path: 'terminal',
        name: 'Terminal',
        component: TerminalView,
        meta: {
          title: 'SSH 远程终端',
          permission: 'remote.terminal'
        }
      },
      {
        path: 'files',
        name: 'Files',
        component: FilesView,
        meta: {
          title: 'SFTP 文件管理',
          permission: 'remote.files.read'
        }
      },
      {
        path: 'rdp',
        name: 'RDP',
        component: RdpView,
        meta: {
          title: 'Windows 远程桌面',
          permission: 'remote.rdp'
        }
      },
      {
        path: 'relays',
        name: 'Relays',
        component: RelaysView,
        meta: {
          title: '中转加速节点',
          permission: 'relay.read'
        }
      },
      {
        path: 'panels',
        name: 'Panels',
        component: PanelsView,
        meta: {
          title: '第三方面板',
          permission: 'panels.read'
        }
      },
      {
        path: 'cdn',
        name: 'CDN',
        component: CdnView,
        meta: {
          title: 'CDN 管理',
          permission: 'cdn.read'
        }
      },
      {
        path: 'audit',
        name: 'Audit',
        component: AuditView,
        meta: {
          title: '操作审计',
          permission: 'audit.read'
        }
      }
    ]
  },
  {
    path: '/:pathMatch(.*)*',
    redirect: '/'
  }
]

const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior() {
    return {
      top: 0,
      behavior: 'smooth'
    }
  }
})

setAuthRouter(router)

router.beforeEach(async to => {
  const auth = useAuthStore()

  if (to.path === '/login') {
    if (!auth.initialized) {
      await auth.initialize()
    }

    if (auth.authenticated) {
      return '/dashboard'
    }

    return true
  }

  await auth.initialize()

  if (!auth.authenticated) {
    return {
      path: '/login',
      query: {
        redirect: to.fullPath
      }
    }
  }

  const permission = to.meta.permission

  if (
    typeof permission === 'string' &&
    !auth.hasPermission(permission)
  ) {
    return '/dashboard'
  }

  return true
})

export default router
