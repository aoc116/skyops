import {
  apiDelete,
  apiGet,
  apiPost,
  apiPut
} from './http'

export type RelayProtocolMode = 'guacd_tls' | 'guacd_local'

export type RelayHealthStatus =
  | 'unknown'
  | 'healthy'
  | 'unhealthy'

export interface RelayNode {
  id: number
  name: string
  region: string
  line_tag: string
  address: string
  port: number
  protocol_mode: RelayProtocolMode
  tls_server_name: string
  has_custom_ca: boolean
  status: number
  health_status: RelayHealthStatus
  latency_ms: number
  weight: number
  priority: number
  last_probe_at: string | null
  last_error: string
  max_connections: number
  active_connections: number
  description: string
  created_at: string
  updated_at: string
}

export interface RelayCreateRequest {
  name: string
  region: string
  line_tag: string
  address: string
  port: number
  protocol_mode: RelayProtocolMode
  tls_server_name?: string
  tls_ca_pem?: string
  weight: number
  priority: number
  max_connections: number
  description?: string
}

export interface RelayUpdateRequest extends RelayCreateRequest {
  status: number
}

export interface RelayQuery {
  page?: number
  page_size?: number
  keyword?: string
  region?: string
  line_tag?: string
  status?: number
}

export interface RelayListResponse {
  items: RelayNode[]
  total: number
  page: number
  page_size: number
}

export interface RelayProbeResponse {
  relay_id: number
  healthy: boolean
  latency_ms: number
  protocol_mode: RelayProtocolMode
  address: string
  checked_at: string
  message: string
}

export interface RelaySelectionResponse {
  relay: RelayNode
  mode: 'auto' | 'default' | 'manual'
}

function relayID(id: number): number {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('中转节点 ID 无效')
  }

  return id
}

function queryString(query: RelayQuery): string {
  const params = new URLSearchParams()

  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== null && value !== '') {
      params.set(key, String(value))
    }
  }

  return params.toString()
}

export const relaysAPI = {
  list(query: RelayQuery = {}): Promise<RelayListResponse> {
    return apiGet<RelayListResponse>(
      `/relays?${queryString(query)}`
    )
  },

  get(id: number): Promise<RelayNode> {
    return apiGet<RelayNode>(`/relays/${relayID(id)}`)
  },

  create(data: RelayCreateRequest): Promise<RelayNode> {
    return apiPost<RelayNode>('/relays', data)
  },

  update(
    id: number,
    data: RelayUpdateRequest
  ): Promise<RelayNode> {
    return apiPut<RelayNode>(
      `/relays/${relayID(id)}`,
      data
    )
  },

  delete(id: number): Promise<{ success: boolean }> {
    return apiDelete<{ success: boolean }>(
      `/relays/${relayID(id)}`
    )
  },

  probe(id: number): Promise<RelayProbeResponse> {
    return apiPost<RelayProbeResponse>(
      `/relays/${relayID(id)}/probe`
    )
  },

  async probeMany(
    nodes: RelayNode[],
    concurrency = 4,
    onResult?: (result: RelayProbeResponse) => void
  ): Promise<RelayProbeResponse[]> {
    const queue = [...nodes]
    const results: RelayProbeResponse[] = []
    const workerCount = Math.min(
      Math.max(1, concurrency),
      queue.length
    )

    const workers = Array.from(
      { length: workerCount },
      async () => {
        while (queue.length > 0) {
          const node = queue.shift()

          if (!node) {
            break
          }

          try {
            const result = await this.probe(node.id)
            results.push(result)
            onResult?.(result)
          } catch {
            const failed: RelayProbeResponse = {
              relay_id: node.id,
              healthy: false,
              latency_ms: -1,
              protocol_mode: node.protocol_mode,
              address: `${node.address}:${node.port}`,
              checked_at: new Date().toISOString(),
              message: '探测请求失败'
            }

            results.push(failed)
            onResult?.(failed)
          }
        }
      }
    )

    await Promise.all(workers)

    return results
  }
}
