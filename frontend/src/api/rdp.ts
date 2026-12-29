import { apiPost } from './http'

export type RDPRelayMode = 'auto' | 'default' | 'manual'

export interface RDPTicketRequest {
  mode: RDPRelayMode
  relay_node_id?: number
  width: number
  height: number
}

export interface RDPTicketResponse {
  ticket: string
  asset_id: number
  relay_node_id: number
  relay_name: string
  region: string
  line_tag: string
  latency_ms: number
  expires_at: string
}

export interface RDPResolution {
  label: string
  width: number
  height: number
}

export const RDP_RESOLUTIONS: RDPResolution[] = [
  { label: '1024 × 768', width: 1024, height: 768 },
  { label: '1280 × 720', width: 1280, height: 720 },
  { label: '1280 × 800', width: 1280, height: 800 },
  { label: '1366 × 768', width: 1366, height: 768 },
  { label: '1600 × 900', width: 1600, height: 900 },
  { label: '1920 × 1080', width: 1920, height: 1080 },
  { label: '2560 × 1440', width: 2560, height: 1440 }
]

function validAssetID(id: number): number {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('Windows 服务器资产 ID 无效')
  }

  return id
}

export const rdpAPI = {
  createTicket(
    assetID: number,
    request: RDPTicketRequest
  ): Promise<RDPTicketResponse> {
    const id = validAssetID(assetID)

    if (
      request.mode === 'manual' &&
      (!request.relay_node_id || request.relay_node_id <= 0)
    ) {
      throw new Error('手动模式必须指定中转节点')
    }

    return apiPost<RDPTicketResponse>(
      `/remote/${id}/rdp/ticket`,
      request
    )
  },

  buildWebSocketURL(ticket: string): string {
    if (!ticket || ticket.length > 128) {
      throw new Error('RDP 一次性票据无效')
    }

    const configured = import.meta.env.VITE_WS_BASE_URL

    const base = configured
      ? new URL(configured, window.location.origin)
      : new URL(window.location.origin)

    if (base.protocol === 'https:') {
      base.protocol = 'wss:'
    } else if (base.protocol === 'http:') {
      base.protocol = 'ws:'
    }

    if (
      base.protocol !== 'wss:' &&
      base.protocol !== 'ws:'
    ) {
      throw new Error('不支持的 WebSocket 协议')
    }

    base.pathname = '/ws/rdp'
    base.search = ''
    base.hash = ''
    base.searchParams.set('ticket', ticket)

    return base.toString()
  }
}
