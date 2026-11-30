<template>
  <n-modal :show="show" @update:show="emit('update:show', $event)" preset="card" :title="model.id ? '编辑服务器' : '添加服务器'" style="width:640px">
    <n-form label-placement="left" label-width="90" :model="model">
      <n-grid :cols="2" :x-gap="12">
        <n-form-item-gi label="名称" required><n-input v-model:value="model.name" /></n-form-item-gi>
        <n-form-item-gi label="系统"><n-select v-model:value="model.os_type" :options="[{label:'Linux',value:'linux'},{label:'Windows',value:'windows'}]" /></n-form-item-gi>
        <n-form-item-gi label="公网 IP"><n-input v-model:value="model.public_ip" /></n-form-item-gi>
        <n-form-item-gi label="内网 IP"><n-input v-model:value="model.private_ip" /></n-form-item-gi>
        <n-form-item-gi label="SSH 端口"><n-input-number v-model:value="model.ssh_port" :show-button="false" /></n-form-item-gi>
        <n-form-item-gi label="RDP 端口"><n-input-number v-model:value="model.rdp_port" :show-button="false" /></n-form-item-gi>
        <n-form-item-gi label="云厂商"><n-select v-model:value="model.cloud_vendor" :options="vendors" filterable tag /></n-form-item-gi>
        <n-form-item-gi label="区域"><n-input v-model:value="model.region" /></n-form-item-gi>
        <n-form-item-gi label="配置"><n-input v-model:value="model.spec" placeholder="4C8G 100G" /></n-form-item-gi>
        <n-form-item-gi label="到期日"><n-date-picker v-model:value="expire" type="date" clearable style="width:100%" /></n-form-item-gi>
        <n-form-item-gi label="分组"><n-select v-model:value="model.group_id" :options="groupOpts" clearable /></n-form-item-gi>
        <n-form-item-gi label="负责人"><n-input v-model:value="model.owner" /></n-form-item-gi>
        <n-form-item-gi label="连接方式" :span="2">
          <n-select v-model:value="model.connect_via" :options="viaOpts" />
        </n-form-item-gi>
        <n-form-item-gi v-if="model.id" label="SSH 指纹" :span="2">
          <span class="mono" style="font-size:12px;flex:1;word-break:break-all">{{ model.ssh_host_key || '尚未记录（首次 SSH 连接时自动记录）' }}</span>
          <n-button v-if="model.ssh_host_key" size="small" style="margin-left:8px" @click="model.ssh_host_key = ''">清除（服务器重装后）</n-button>
        </n-form-item-gi>
        <n-form-item-gi label="标签" :span="2"><n-input v-model:value="model.tags" placeholder="逗号分隔，如 prod,web" /></n-form-item-gi>
        <n-form-item-gi label="备注" :span="2"><n-input v-model:value="model.remark" type="textarea" :rows="2" /></n-form-item-gi>
      </n-grid>
    </n-form>
    <template #footer><div style="text-align:right"><n-button @click="emit('update:show', false)">取消</n-button> <n-button type="primary" @click="save">保存</n-button></div></template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { NModal, NForm, NFormItemGi, NGrid, NInput, NInputNumber, NSelect, NDatePicker, NButton, useMessage } from 'naive-ui'
import { post, put } from '../api/http'

const props = defineProps<{ show: boolean; server: any; groups: any[] }>()
const emit = defineEmits(['update:show', 'saved'])
const msg = useMessage()
const model = ref<any>({})
const expire = ref<number | null>(null)
watch(() => props.show, v => {
  if (!v) return
  model.value = { os_type: 'linux', ssh_port: 22, rdp_port: 3389, group_id: null, connect_via: '', ...(props.server || {}) }
  if (!model.value.group_id) model.value.group_id = null
  expire.value = model.value.expire_at ? new Date(model.value.expire_at).getTime() : null
})
const viaOpts = [
  { label: '自动：Agent 在线时经 Agent 隧道，否则直连 IP（推荐）', value: '' },
  { label: '仅经 Agent 隧道（被管机无需开放 22/3389）', value: 'agent' },
  { label: '直连 IP（平台直接连 SSH/RDP 端口）', value: 'direct' },
]
const vendors = ['阿里云', '腾讯云', '华为云', 'AWS', 'Azure', '百度云', '火山引擎', '自建'].map(v => ({ label: v, value: v }))
const groupOpts = computed(() => props.groups.map(g => ({ label: g.name, value: g.id })))
async function save() {
  if (!model.value.name) return msg.warning('请填写名称')
  const body = { ...model.value, group_id: model.value.group_id || 0, expire_at: expire.value ? new Date(expire.value).toISOString() : null }
  try {
    const r = body.id ? await put('/api/servers/' + body.id, body) : await post('/api/servers', body)
    msg.success('已保存'); emit('update:show', false); emit('saved', r)
  } catch (e: any) { msg.error(e.message) }
}
</script>
