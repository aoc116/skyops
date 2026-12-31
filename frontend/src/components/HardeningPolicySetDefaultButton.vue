<script setup lang="ts">
import { ref } from 'vue'
import { ElMessage } from 'element-plus'
import { setDefaultHardeningPolicy } from '../api/batch15'

const props = defineProps<{ id: number; isDefault: boolean; disabled?: boolean }>()
const emit = defineEmits<{ changed: [] }>()
const busy = ref(false)
async function setDefault() {
  if (busy.value || props.isDefault || props.disabled) return
  busy.value = true
  try {
    await setDefaultHardeningPolicy(props.id)
    ElMessage.success('默认策略已切换')
    emit('changed')
  } catch {
    ElMessage.error('切换失败，请刷新后重试')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <el-tag v-if="isDefault" type="success">默认策略</el-tag>
  <el-button v-else link type="primary" :loading="busy" :disabled="disabled" @click="setDefault">
    设为默认
  </el-button>
</template>
