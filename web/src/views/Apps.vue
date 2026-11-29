<template>
  <div class="page">
    <div class="toolbar">
      <n-input v-model:value="q" placeholder="搜索应用 / 地址" clearable style="width:240px" />
      <n-select v-model:value="type" :options="typeOpts" placeholder="全部类型" clearable style="width:140px" />
      <div class="grow" /><n-button v-if="auth.isAdmin" type="primary" @click="edit({})">登记应用</n-button>
    </div>
    <n-alert type="info" :bordered="false" style="margin-bottom:12px">宝塔面板免登录：在「账号保险箱」为该应用添加「宝塔 API 密钥」，并在宝塔「面板设置 → API 接口」开启 API、把平台服务器 IP 加入白名单。之后点「免登录进入」即可。</n-alert>
    <n-data-table :columns="cols" :data="rows" size="small" />
    <n-modal v-model:show="dlg" preset="card" :title="cur.id ? '编辑应用' : '登记应用'" style="width:560px">
      <n-form label-placement="left" label-width="80">
        <n-form-item label="名称"><n-input v-model:value="cur.name" /></n-form-item>
        <n-form-item label="类型"><n-select v-model:value="cur.type" :options="typeOpts" /></n-form-item>
        <n-form-item label="访问地址"><n-input v-model:value="cur.url" :placeholder="cur.type==='bt_panel' ? 'https://1.2.3.4:8888（不含安全入口）' : 'https://...'" /></n-form-item>
        <n-form-item label="所在服务器"><n-select v-model:value="cur.server_id" :options="serverOpts" filterable clearable /></n-form-item>
        <n-form-item label="端口"><n-input-number v-model:value="cur.port" :show-button="false" /></n-form-item>
        <n-form-item label="版本"><n-input v-model:value="cur.version" /></n-form-item>
        <n-form-item label="负责人"><n-input v-model:value="cur.owner" /></n-form-item>
        <n-form-item label="备注"><n-input v-model:value="cur.remark" type="textarea" :rows="2" /></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="save">保存</n-button></div></template>
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NDataTable, NInput, NSelect, NButton, NModal, NForm, NFormItem, NInputNumber, NAlert, NTag, NSpace, NPopconfirm, useMessage } from 'naive-ui'
import { get, post, put, del } from '../api/http'
import { openApp } from '../api/connect'
import { useAuth, appTypes } from '../store'

const auth = useAuth(), msg = useMessage()
const list = ref<any[]>([]), servers = ref<any[]>([]), q = ref(''), type = ref<string | null>(null)
const dlg = ref(false), cur = ref<any>({})
const typeOpts = Object.entries(appTypes).map(([value, label]) => ({ label, value }))
const serverOpts = computed(() => servers.value.map(s => ({ label: s.name, value: s.id })))
const sname = (id: number) => servers.value.find(s => s.id === id)?.name || '-'
async function load() { [list.value, servers.value] = await Promise.all([get('/api/apps'), get('/api/servers')]) }
onMounted(load)
const rows = computed(() => list.value.filter(a => (!type.value || a.type === type.value) && (!q.value || (a.name + a.url).toLowerCase().includes(q.value.toLowerCase()))))
function edit(a: any) { cur.value = { type: 'web', login_mode: 'manual', ...a, server_id: a.server_id || null }; dlg.value = true }
async function save() {
  const b = { ...cur.value, server_id: cur.value.server_id || 0, login_mode: cur.value.type === 'bt_panel' ? 'api' : 'manual' }
  try { b.id ? await put('/api/apps/' + b.id, b) : await post('/api/apps', b); dlg.value = false; msg.success('已保存'); load() } catch (e: any) { msg.error(e.message) }
}
const cols = [
  { title: '类型', key: 'type', width: 100, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.type === 'bt_panel' ? 'success' : 'default' }, () => appTypes[r.type] || r.type) },
  { title: '名称', key: 'name' },
  { title: '地址', key: 'url', render: (r: any) => h('span', { class: 'mono' }, r.url) },
  { title: '服务器', key: 's', render: (r: any) => sname(r.server_id) },
  { title: '版本', key: 'version', width: 90 }, { title: '负责人', key: 'owner', width: 90 },
  { title: '操作', key: 'a', width: 230, render: (r: any) => h(NSpace, { size: 4 }, () => [
    auth.canOperate ? h(NButton, { size: 'tiny', type: 'primary', secondary: true, onClick: () => openApp(r.id, m => msg.error(m)) }, () => r.type === 'bt_panel' ? '免登录进入' : '打开') : null,
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑') : null,
    auth.isAdmin ? h(NPopconfirm, { onPositiveClick: async () => { await del('/api/apps/' + r.id); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '确认删除？' }) : null,
  ]) },
]
</script>
