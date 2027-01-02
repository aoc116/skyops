import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { useRouter } from 'vue-router'
import {
  authAPI,
  type SecondaryPasswordRequest,
  type ChangePasswordRequest,
  type LoginRequest,
  type UserInfo
} from '../api/modules'
import {
  clearTokens,
  getRefreshToken,
  setRefreshHandler,
  setTokens,
  setUnauthorizedHandler
} from '../api/http'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<UserInfo | null>(null)
  const initialized = ref(false)
  const loading = ref(false)

  const authenticated = computed(() => Boolean(user.value))

  const isSuperuser = computed(
    () => user.value?.is_superuser === true
  )

  const permissions = computed(
    () => user.value?.permissions ?? []
  )

  function hasPermission(permission: string): boolean {
    if (isSuperuser.value) {
      return true
    }

    return permissions.value.includes(permission)
  }

  function hasAnyPermission(values: string[]): boolean {
    return isSuperuser.value ||
      values.some(value => hasPermission(value))
  }

  function setUser(value: UserInfo): void {
    user.value = value
  }

  function applyLoginResult(result: {
    access_token?: string
    refresh_token?: string
    tokens?: { access_token: string; refresh_token: string }
    user?: UserInfo
  }): void {
    const access = result.tokens?.access_token || result.access_token || ''
    const refresh = result.tokens?.refresh_token || result.refresh_token || ''
    if (!access) {
      throw new Error('登录接口未返回 Access Token')
    }
    setTokens({
      access_token: access,
      refresh_token: refresh
    })
    if (result.user) {
      setUser(result.user)
    }
  }

  async function login(request: LoginRequest): Promise<void> {
    loading.value = true

    try {
      const result = await authAPI.login(request)

      if (result.mfa_required && result.mfa_token) {
        const code = window.prompt('请输入身份验证器中的 6 位验证码')
        if (!code) {
          throw new Error('需要多因素验证码')
        }
        const verified = await authAPI.verifyMFA(result.mfa_token, code.trim())
        applyLoginResult(verified)
        initialized.value = true
        return
      }

      applyLoginResult(result)
      if (!result.user && !(result as { tokens?: { user?: unknown } }).tokens) {
        await fetchMe()
      } else if (!user.value) {
        await fetchMe()
      }
      initialized.value = true
    } finally {
      loading.value = false
    }
  }

  async function fetchMe(): Promise<UserInfo> {
    const result = await authAPI.me()
    setUser(result)
    return result
  }

  async function refresh(): Promise<{
    access_token: string
    refresh_token: string
  } | null> {
    const token = getRefreshToken()

    if (!token) {
      return null
    }

    const result = await authAPI.refresh(token)

    if (!result.access_token) {
      return null
    }

    const tokens = {
      access_token: result.access_token,
      refresh_token: result.refresh_token || token
    }

    setTokens(tokens)
    return tokens
  }

  async function initialize(): Promise<void> {
    if (initialized.value) {
      return
    }

    try {
      const token = getRefreshToken()

      if (!token) {
        initialized.value = true
        return
      }

      const refreshed = await refresh()

      if (!refreshed) {
        clearTokens()
        user.value = null
        return
      }

      await fetchMe()
    } catch {
      clearTokens()
      user.value = null
    } finally {
      initialized.value = true
    }
  }

  async function logout(): Promise<void> {
    try {
      if (authenticated.value) {
        await authAPI.logout()
      }
    } finally {
      clearTokens()
      user.value = null
      initialized.value = true
    }
  }

  async function changePassword(
    request: ChangePasswordRequest
  ): Promise<void> {
    await authAPI.changePassword(request)
  }

  async function updateSecondaryPassword(data: SecondaryPasswordRequest) {
    const owner = user.value?.id
    await authAPI.updateSecondaryPassword(data)
    if (user.value && user.value.id === owner) user.value.secondary_password_configured = true
  }

  function clearSession(): void {
    clearTokens()
    user.value = null
    initialized.value = true
  }

  setRefreshHandler(refresh)

  setUnauthorizedHandler(() => {
    clearSession()

    const router = useRouterInstance()

    if (router.currentRoute.value.path !== '/login') {
      void router.replace('/login')
    }
  })

  return {
    user,
    loading,
    initialized,
    authenticated,
    isSuperuser,
    permissions,
    login,
    logout,
    refresh,
    initialize,
    fetchMe,
    changePassword,
    updateSecondaryPassword,
    hasPermission,
    hasAnyPermission,
    clearSession
  }
})

let routerInstance: ReturnType<typeof useRouter> | null = null

export function setAuthRouter(router: ReturnType<typeof useRouter>): void {
  routerInstance = router
}

function useRouterInstance(): ReturnType<typeof useRouter> {
  if (!routerInstance) {
    throw new Error('Router has not been initialized')
  }

  return routerInstance
}
