import {
  apiDelete,
  apiGet,
  apiPost,
  apiPut
} from './http'

export interface AssetGroup {
  id: number
  name: string
  description: string
  color: string
  sort_order: number
  asset_count: number
  created_at: string
  updated_at: string
}

export interface AssetGroupListResponse {
  groups: AssetGroup[]
  total_count: number
  ungrouped_count: number
}

export interface AssetGroupRequest {
  name: string
  description: string
  color: string
  sort_order: number
}

export interface BatchGroupRequest {
  asset_ids: number[]
  group_id: number | null
}

export interface BatchGroupResponse {
  updated_count: number
  group_id: number | null
}

function validateID(id: number): number {
  if (!Number.isSafeInteger(id) || id <= 0) {
    throw new Error('分组 ID 不正确')
  }

  return id
}

function normalizeRequest(
  request: AssetGroupRequest
): AssetGroupRequest {
  const name = request.name.trim()
  const color = request.color.trim().toLowerCase()

  if (!name || [...name].length > 100) {
    throw new Error('分组名称不能为空，且不能超过 100 个字符')
  }

  if (!/^#[0-9a-f]{6}$/.test(color)) {
    throw new Error('分组颜色格式不正确')
  }

  if (!Number.isSafeInteger(request.sort_order)) {
    throw new Error('排序值不正确')
  }

  return {
    name,
    description: request.description.trim(),
    color,
    sort_order: request.sort_order
  }
}

function normalizeAssetIDs(ids: number[]): number[] {
  if (!Array.isArray(ids) || ids.length === 0 || ids.length > 1000) {
    throw new Error('请选择 1-1000 个资产')
  }

  const normalized = [...new Set(ids)]

  for (const id of normalized) {
    if (!Number.isSafeInteger(id) || id <= 0) {
      throw new Error('资产 ID 不正确')
    }
  }

  return normalized
}

export const assetGroupsAPI = {
  list(): Promise<AssetGroupListResponse> {
    return apiGet<AssetGroupListResponse>('/asset-groups')
  },

  create(request: AssetGroupRequest): Promise<AssetGroup> {
    return apiPost<AssetGroup>(
      '/asset-groups',
      normalizeRequest(request)
    )
  },

  update(id: number, request: AssetGroupRequest): Promise<AssetGroup> {
    return apiPut<AssetGroup>(
      `/asset-groups/${validateID(id)}`,
      normalizeRequest(request)
    )
  },

  delete(id: number): Promise<{
    success: boolean
    assets_deleted?: boolean
    moved_to_ungrouped?: boolean
  }> {
    return apiDelete(`/asset-groups/${validateID(id)}`)
  },

  batchMove(request: BatchGroupRequest): Promise<BatchGroupResponse> {
    if (
      request.group_id !== null &&
      (!Number.isSafeInteger(request.group_id) || request.group_id <= 0)
    ) {
      throw new Error('目标分组不正确')
    }

    return apiPost<BatchGroupResponse>(
      '/assets/batch-group',
      {
        asset_ids: normalizeAssetIDs(request.asset_ids),
        group_id: request.group_id
      }
    )
  }
}
