import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { useRouter } from 'vue-router'
import {
  authAPI,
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

  async function login(request: LoginRequest): Promise<void> {
    loading.value = true

    try {
      const result = await authAPI.login(request)

      if (!result.access_token) {
        throw new Error('登录接口未返回 Access Token')
      }

      setTokens({
        access_token: result.access_token,
        refresh_token: result.refresh_token ?? ''
      })

      if (result.user) {
        setUser(result.user)
      } else {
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
