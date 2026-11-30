<template>
  <n-result v-if="!online" status="warning" title="Agent 离线" description="服务器管理功能通过 Agent 执行，请检查 Agent 是否在运行。" style="padding:40px 0" />
  <n-result v-else-if="!fresh" status="info" :title="`Agent ${version || '未知版本'} 不支持该功能`" style="padding:40px 0"
    :description="`文件、进程、服务、Docker 与安全管理需要 Agent ${min} 以上版本。`">
    <template #footer>
      <n-button v-if="auth.isAdmin" type="primary" :loading="upgrading" @click="emit('upgrade')">一键升级 Agent</n-button>
      <span v-else class="muted">请联系管理员升级 Agent</span>
    </template>
  </n-result>
  <slot v-else />
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { NResult, NButton } from 'naive-ui'
import { verGte } from '../../api/http'
import { useAuth } from '../../store'

const props = defineProps<{ online: boolean; version: string; min: string; upgrading?: boolean }>()
const emit = defineEmits(['upgrade'])
const auth = useAuth()
const fresh = computed(() => verGte(props.version, props.min))
</script>
