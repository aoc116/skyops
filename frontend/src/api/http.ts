import axios, {
  AxiosError,
  AxiosHeaders,
  type AxiosInstance,
  type AxiosRequestConfig,
  type InternalAxiosRequestConfig
} from 'axios'
import { ElMessage } from 'element-plus'

export interface ApiResponse<T> {
  code: number
  message: string
  data: T
  request_id?: string
}

export interface TokenPair {
  access_token: string
  refresh_token: string
}

export interface HttpRequestConfig extends AxiosRequestConfig {
  skipAuth?: boolean
  skipErrorMessage?: boolean
  skipRefresh?: boolean
}

type RefreshHandler = () => Promise<TokenPair | null>

let accessToken = ''
let refreshToken = ''
let refreshing: Promise<TokenPair | null> | null = null
let refreshHandler: RefreshHandler | null = null
let unauthorizedHandler: (() => void) | null = null

const baseURL = import.meta.env.VITE_API_BASE_URL || '/api/v1'

export const http: AxiosInstance = axios.create({
  baseURL,
  timeout: 30000,
  headers: {
    Accept: 'application/json'
  }
})

export function setTokens(tokens: Partial<TokenPair>): void {
  if (typeof tokens.access_token === 'string') {
    accessToken = tokens.access_token
  }

  if (typeof tokens.refresh_token === 'string') {
    refreshToken = tokens.refresh_token
  }
}

export function clearTokens(): void {
  accessToken = ''
  refreshToken = ''
  refreshing = null
}

export function getAccessToken(): string {
  return accessToken
}

export function getRefreshToken(): string {
  return refreshToken
}

export function setRefreshHandler(handler: RefreshHandler): void {
  refreshHandler = handler
}

export function setUnauthorizedHandler(handler: () => void): void {
  unauthorizedHandler = handler
}

export class ApiError extends Error {
  readonly code: number
  readonly status: number
  readonly requestID?: string

  constructor(
    message: string,
    code = -1,
    status = 0,
    requestID?: string
  ) {
    super(message)
    this.name = 'ApiError'
    this.code = code
    this.status = status
    this.requestID = requestID
  }
}

function extractResponse<T>(value: unknown): T {
  if (
    typeof value === 'object' &&
    value !== null &&
    'code' in value &&
    'data' in value
  ) {
    const envelope = value as ApiResponse<T>

    if (envelope.code !== 0) {
      throw new ApiError(
        envelope.message || '请求失败',
        envelope.code,
        200,
        envelope.request_id
      )
    }

    return envelope.data
  }

  return value as T
}

function safeErrorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    return error.message || '请求失败'
  }

  if (axios.isAxiosError(error)) {
    const data = error.response?.data

    if (
      typeof data === 'object' &&
      data !== null &&
      'message' in data &&
      typeof data.message === 'string'
    ) {
      return data.message
    }

    if (error.code === 'ECONNABORTED') {
      return '请求超时，请稍后重试'
    }

    if (!error.response) {
      return '网络连接失败，请检查服务状态'
    }

    switch (error.response.status) {
      case 403:
        return '没有执行此操作的权限'
      case 404:
        return '请求的资源不存在'
      case 413:
        return '上传文件超过大小限制'
      case 429:
        return '请求过于频繁，请稍后重试'
      case 502:
        return '后端服务或第三方服务暂时不可用'
      case 503:
        return '服务暂时不可用'
      default:
        return '服务器请求失败'
    }
  }

  return error instanceof Error ? error.message : '未知错误'
}

function isRefreshRequest(config?: AxiosRequestConfig): boolean {
  return Boolean(config?.url?.includes('/auth/refresh'))
}

function shouldSkipError(config?: HttpRequestConfig): boolean {
  return Boolean(config?.skipErrorMessage)
}

http.interceptors.request.use(
  (config: InternalAxiosRequestConfig) => {
    const customConfig = config as HttpRequestConfig

    if (!customConfig.skipAuth && accessToken) {
      const headers = AxiosHeaders.from(config.headers)
      headers.set('Authorization', `Bearer ${accessToken}`)
      config.headers = headers
    }

    return config
  }
)

http.interceptors.response.use(
  response => {
    if (response.config.responseType === 'blob') {
      return response
    }

    return extractResponse(response.data)
  },
  async (error: AxiosError) => {
    const original = error.config as HttpRequestConfig | undefined

    if (
      error.response?.status === 401 &&
      original &&
      !original.skipRefresh &&
      !isRefreshRequest(original) &&
      refreshToken &&
      refreshHandler
    ) {
      const retryConfig = original as InternalAxiosRequestConfig & {
        _retry?: boolean
      }

      if (!retryConfig._retry) {
        retryConfig._retry = true

        try {
          if (!refreshing) {
            refreshing = refreshHandler().finally(() => {
              refreshing = null
            })
          }

          const tokens = await refreshing

          if (tokens?.access_token) {
            setTokens(tokens)

            const headers = AxiosHeaders.from(retryConfig.headers)
            headers.set(
              'Authorization',
              `Bearer ${tokens.access_token}`
            )
            retryConfig.headers = headers

            return http.request(retryConfig)
          }
        } catch {
          clearTokens()
          unauthorizedHandler?.()
          throw new ApiError('登录状态已失效，请重新登录', 401, 401)
        }
      }
    }

    if (error.response?.status === 401) {
      clearTokens()
      unauthorizedHandler?.()
    }

    if (!axios.isCancel(error) && !shouldSkipError(original)) {
      ElMessage.error(safeErrorMessage(error))
    }

    throw error
  }
)

export async function apiGet<T>(
  url: string,
  config?: HttpRequestConfig
): Promise<T> {
  return http.get<unknown, T>(url, config) as Promise<T>
}

export async function apiPost<T>(
  url: string,
  data?: unknown,
  config?: HttpRequestConfig
): Promise<T> {
  return http.post<unknown, T>(url, data, config) as Promise<T>
}

export async function apiPut<T>(
  url: string,
  data?: unknown,
  config?: HttpRequestConfig
): Promise<T> {
  return http.put<unknown, T>(url, data, config) as Promise<T>
}

export async function apiDelete<T>(
  url: string,
  config?: HttpRequestConfig
): Promise<T> {
  return http.delete<unknown, T>(url, config) as Promise<T>
}

export async function apiDownload(
  url: string,
  params?: Record<string, string | number>
): Promise<Blob> {
  const response = await http.get<Blob>(url, {
    params,
    responseType: 'blob'
  })

  return response.data
}

export async function apiUpload<T>(
  url: string,
  formData: FormData,
  onProgress?: (percentage: number) => void
): Promise<T> {
  return http.post<unknown, T>(url, formData, {
    timeout: 0,
    headers: {
      'Content-Type': 'multipart/form-data'
    },
    onUploadProgress(event) {
      if (event.total && onProgress) {
        onProgress(
          Math.min(
            100,
            Math.round((event.loaded / event.total) * 100)
          )
        )
      }
    }
  }) as Promise<T>
}

export function getErrorMessage(error: unknown): string {
  return safeErrorMessage(error)
}
