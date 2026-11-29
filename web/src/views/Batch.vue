<template>
  <div class="page">
    <n-grid :cols="3" :x-gap="12" responsive="screen" item-responsive>
      <n-gi span="3 m:1">
        <n-card size="small" title="选择服务器（仅在线）">
          <n-checkbox-group v-model:value="ids">
            <div v-for="s in online" :key="s.id" style="padding:3px 0"><n-checkbox :value="s.id" :label="`${s.name}（${s.os_type}）`" /></div>
          </n-checkbox-group>
          <n-empty v-if="!online.length" description="没有在线服务器" />
          <div class="toolbar" style="margin-top:8px"><n-button size="tiny" @click="ids = online.filter(s=>s.os_type==='linux').map(s=>s.id)">全选 Linux</n-button><n-button size="tiny" @click="ids = online.filter(s=>s.os_type==='windows').map(s=>s.id)">全选 Windows</n-button><n-button size="tiny" @click="ids=[]">清空</n-button></div>
        </n-card>
      </n-gi>
      <n-gi span="3 m:2">
        <n-card size="small" title="命令 / 脚本">
          <n-input v-model:value="cmd" type="textarea" :rows="6" class="mono" placeholder="Linux 用 sh 执行，Windows 用 PowerShell 执行。例如：df -h / uptime" />
          <div class="toolbar" style="margin-top:8px"><span class="muted">超时</span><n-input-number v-model:value="timeout" :min="5" :max="600" size="small" style="width:110px" /><span class="muted">秒</span><div class="grow" />
            <n-button type="primary" :loading="running" :disabled="!ids.length || !cmd" @click="run">在 {{ ids.length }} 台上执行</n-button></div>
        </n-card>
        <n-card v-for="r in results" :key="r.server_id" size="small" style="margin-top:10px">
          <template #header><b>{{ sname(r.server_id) }}</b> <n-tag size="small" :type="r.exit_code===0 && !r.error ? 'success' : 'error'" :bordered="false">exit {{ r.exit_code }}</n-tag></template>
          <pre class="out mono">{{ r.output }}{{ r.error ? '\n[error] ' + r.error : '' }}</pre>
        </n-card>
      </n-gi>
    </n-grid>
  </div>
</template>
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { NGrid, NGi, NCard, NCheckboxGroup, NCheckbox, NInput, NInputNumber, NButton, NTag, NEmpty, useMessage, useDialog } from 'naive-ui'
import { get, post } from '../api/http'
const msg = useMessage(), dialog = useDialog()
const servers = ref<any[]>([]), ids = ref<number[]>([]), cmd = ref(''), timeout = ref(60), running = ref(false), results = ref<any[]>([])
const online = computed(() => servers.value.filter(s => s.live.online))
const sname = (id: number) => servers.value.find(s => s.id === id)?.name
onMounted(async () => { servers.value = await get('/api/servers') })
function run() {
  dialog.warning({ title: '确认批量执行', content: `将在 ${ids.value.length} 台服务器上执行该命令，操作会记录审计。`, positiveText: '执行', negativeText: '取消', onPositiveClick: async () => {
    running.value = true
    try { results.value = await post(`/api/servers/${ids.value[0]}/exec`, { command: cmd.value, timeout: timeout.value, server_ids: ids.value }) } catch (e: any) { msg.error(e.message) }
    running.value = false
  } })
}
</script>
