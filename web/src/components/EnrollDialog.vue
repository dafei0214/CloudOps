<template>
  <n-modal :show="show" @update:show="emit('update:show', $event)" preset="card" title="安装 Agent" style="width:760px">
    <n-spin :show="!data">
      <template v-if="data">
        <p class="muted" style="margin-top:0">在目标服务器上以 root / 管理员身份执行下面的命令。注册码 <b class="mono">15 分钟</b>内有效且只能使用一次。Agent 会主动连接平台，被管服务器不需要开放新的入站端口。</p>
        <h4>Linux（CentOS / RHEL / Ubuntu / Debian）</h4>
        <n-input :value="data.linux" type="textarea" readonly :autosize="{minRows:2}" class="mono" />
        <n-button size="small" style="margin-top:6px" @click="copy(data.linux)">复制</n-button>
        <h4>Windows 10 / 11 / Server（管理员 PowerShell）</h4>
        <n-input :value="data.windows" type="textarea" readonly :autosize="{minRows:2}" class="mono" />
        <n-button size="small" style="margin-top:6px" @click="copy(data.windows)">复制</n-button>
        <n-alert type="info" style="margin-top:14px" :bordered="false">安装完成后服务器会自动出现在列表中，系统信息由 Agent 自动采集。{{ serverId ? '本注册码会绑定到当前服务器记录。' : '' }}</n-alert>
      </template>
    </n-spin>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { NModal, NInput, NButton, NSpin, NAlert, useMessage } from 'naive-ui'
import { post } from '../api/http'

const props = defineProps<{ show: boolean; serverId?: number }>()
const emit = defineEmits(['update:show'])
const data = ref<any>(null)
const msg = useMessage()
watch(() => props.show, async v => {
  if (!v) return
  data.value = null
  try { data.value = await post('/api/enroll-tokens', { server_id: props.serverId || 0 }) } catch (e: any) { msg.error(e.message) }
})
function copy(t: string) { navigator.clipboard?.writeText(t).then(() => msg.success('已复制'), () => msg.warning('请手动复制')) }
</script>
