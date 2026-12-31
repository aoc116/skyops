<script setup lang="ts">
defineProps<{ modelValue: string; expiresAt?: string | null; disabled?: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [value: string] }>()
</script>

<template>
  <el-form-item label="一次性确认回执" required>
    <div class="receipt">
      <p>在目标 Windows 主机执行脚本的 -Confirm 操作，成功取消回滚计划任务后，复制终端输出的回执码。</p>
      <el-input
        :model-value="modelValue"
        type="password"
        show-password
        autocomplete="off"
        :maxlength="100"
        :disabled="disabled"
        placeholder="粘贴 SKYHARDEN_CONFIRM_TOKEN= 后的回执码"
        @update:model-value="emit('update:modelValue', $event)"
      />
      <small v-if="expiresAt">回执失效时间：{{ new Date(expiresAt).toLocaleString('zh-CN') }}</small>
      <small>服务端仍会检查新端口与任务状态。回执仅可使用一次，请勿转发或记录。</small>
    </div>
  </el-form-item>
</template>

<style scoped>
.receipt { display: grid; gap: 8px; width: 100%; line-height: 1.55; }
.receipt p { margin: 0; color: var(--el-text-color-regular); }
.receipt small { color: var(--el-text-color-secondary); }
</style>
