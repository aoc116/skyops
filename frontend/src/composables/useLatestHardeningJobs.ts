import { onScopeDispose, ref, shallowRef } from 'vue'
import { latestHardeningJobs, type LatestHardeningJob } from '../api/batch15'

export function useLatestHardeningJobs() {
  const latestByAssetId = shallowRef<Record<number, LatestHardeningJob | null>>({})
  const loading = ref(false)
  const error = ref('')
  let serial = 0
  let controller: AbortController | undefined

  function invalidate() {
    serial += 1
    controller?.abort()
    controller = undefined
    latestByAssetId.value = {}
    loading.value = false
    error.value = ''
  }

  async function loadLatest(ids: number[]) {
    invalidate()
    if (ids.length === 0) return
    const current = serial
    controller = new AbortController()
    loading.value = true
    try {
      const result = await latestHardeningJobs(ids, controller.signal)
      if (current !== serial) return
      const next: Record<number, LatestHardeningJob | null> = {}
      for (const row of result.items) next[row.asset_id] = row.latest
      latestByAssetId.value = next
    } catch (err: unknown) {
      if (current !== serial) return
      error.value = err instanceof Error ? err.message : '加固状态加载失败'
    } finally {
      if (current === serial) {
        loading.value = false
        controller = undefined
      }
    }
  }
  onScopeDispose(invalidate)
  return { latestByAssetId, loading, error, loadLatest, invalidate }
}
