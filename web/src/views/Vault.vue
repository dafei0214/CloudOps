<template>
  <div class="page">
    <div class="toolbar">
      <n-input v-model:value="q" placeholder="搜索账号 / 名称" clearable style="width:220px" />
      <n-select v-model:value="kind" :options="kindOpts" placeholder="全部类型" clearable style="width:150px" />
      <n-select v-model:value="sid" :options="serverOpts" placeholder="全部服务器" clearable filterable style="width:180px" />
      <div class="grow" /><n-button v-if="auth.isAdmin" type="primary" @click="edit({})">添加账号</n-button>
    </div>
    <n-alert type="success" :bordered="false" style="margin-bottom:12px">所有密码、密钥使用 AES-256-GCM 信封加密存储，免登录时只在服务端解密并直接交给目标协议，浏览器拿不到明文。查看明文、删除、自动改密需要二次验证，并写入审计日志。</n-alert>
    <n-data-table :columns="cols" :data="rows" size="small" :pagination="{ pageSize: 50 }" />
    <n-modal v-model:show="dlg" preset="card" :title="cur.id ? '编辑账号' : '添加账号'" style="width:600px">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="类型"><n-select v-model:value="cur.kind" :options="kindOpts" /></n-form-item>
        <n-form-item label="名称"><n-input v-model:value="cur.name" placeholder="如：生产 root" /></n-form-item>
        <n-form-item label="用户名"><n-input v-model:value="cur.username" :placeholder="cur.kind === 'rdp' ? 'Administrator 或 DOMAIN\\user' : 'root'" /></n-form-item>
        <n-form-item :label="secretLabel">
          <n-input v-model:value="cur.secret" :type="cur.kind === 'ssh_key' ? 'textarea' : 'password'" show-password-on="click" :rows="5"
            :placeholder="cur.id ? '留空表示不修改' : (cur.kind === 'ssh_key' ? '-----BEGIN OPENSSH PRIVATE KEY-----' : '')" class="mono" />
        </n-form-item>
        <n-form-item v-if="cur.kind === 'ssh_key'" label="私钥口令"><n-input v-model:value="cur.passphrase" type="password" placeholder="可选" /></n-form-item>
        <n-form-item label="关联服务器"><n-select v-model:value="cur.server_id" :options="serverOpts" filterable clearable /></n-form-item>
        <n-form-item label="关联应用"><n-select v-model:value="cur.app_id" :options="appOpts" filterable clearable /></n-form-item>
        <n-form-item label="改密周期"><n-input-number v-model:value="cur.rotate_days" :min="0" placeholder="天，0 = 不提醒" /></n-form-item>
        <n-form-item label="备注"><n-input v-model:value="cur.remark" type="textarea" :rows="2" /></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="save">保存</n-button></div></template>
    </n-modal>
    <n-modal v-model:show="revealDlg" preset="card" title="明文（已记录审计）" style="width:520px">
      <n-input :value="revealed" type="textarea" readonly :autosize="{ minRows: 1, maxRows: 12 }" class="mono" />
      <div class="toolbar" style="margin-top:8px"><n-button size="small" @click="copy">复制</n-button><span class="muted">30 秒后自动关闭</span></div>
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NDataTable, NInput, NSelect, NButton, NModal, NForm, NFormItem, NInputNumber, NAlert, NTag, NSpace, NPopconfirm, NDropdown, useMessage } from 'naive-ui'
import { get, post, put, del, fmtTime } from '../api/http'
import { openSSH, openRDP } from '../api/connect'
import { useAuth, credKinds } from '../store'

const auth = useAuth(), msg = useMessage()
const list = ref<any[]>([]), servers = ref<any[]>([]), apps = ref<any[]>([])
const q = ref(''), kind = ref<string | null>(null), sid = ref<number | null>(null)
const dlg = ref(false), cur = ref<any>({}), revealDlg = ref(false), revealed = ref('')
const kindOpts = Object.entries(credKinds).map(([value, label]) => ({ label, value }))
const serverOpts = computed(() => servers.value.map(s => ({ label: s.name, value: s.id })))
const appOpts = computed(() => apps.value.map(a => ({ label: a.name, value: a.id })))
const secretLabel = computed(() => ({ ssh_key: '私钥', bt_api_key: 'API 密钥' } as any)[cur.value.kind] || '密码')
async function load() { [list.value, servers.value, apps.value] = await Promise.all([get('/api/credentials'), get('/api/servers'), get('/api/apps')]) }
onMounted(load)
const rows = computed(() => list.value.filter(c => (!kind.value || c.kind === kind.value) && (!sid.value || c.server_id === sid.value) &&
  (!q.value || (c.username + c.name).toLowerCase().includes(q.value.toLowerCase()))))
const sname = (id: number) => servers.value.find(s => s.id === id)?.name || ''
const aname = (id: number) => apps.value.find(a => a.id === id)?.name || ''
function edit(c: any) { cur.value = { kind: 'ssh_pwd', rotate_days: 0, ...c, secret: '', passphrase: '', server_id: c.server_id || null, app_id: c.app_id || null }; dlg.value = true }
async function save() {
  const b = { ...cur.value, server_id: cur.value.server_id || 0, app_id: cur.value.app_id || 0, rotate_days: cur.value.rotate_days || 0 }
  try { b.id ? await put('/api/credentials/' + b.id, b) : await post('/api/credentials', b); dlg.value = false; msg.success('已加密保存'); load() } catch (e: any) { msg.error(e.message) }
}
async function act(c: any, a: string) {
  try {
    if (a === 'reveal') { revealed.value = (await post(`/api/credentials/${c.id}/reveal`)).secret; revealDlg.value = true; setTimeout(() => { revealDlg.value = false; revealed.value = '' }, 30000) }
    if (a === 'test') { msg.loading('测试中...'); await post(`/api/credentials/${c.id}/test`); msg.destroyAll(); msg.success('连接成功') }
    if (a === 'rotate') { await post(`/api/credentials/${c.id}/rotate`); msg.success('已自动改密并更新保险箱'); load() }
    if (a === 'delete') { await del('/api/credentials/' + c.id); msg.success('已删除'); load() }
  } catch (e: any) { msg.destroyAll(); msg.error(e.message) }
}
function copy() { navigator.clipboard?.writeText(revealed.value).then(() => msg.success('已复制')) }
const due = (c: any) => c.rotate_days > 0 && c.last_rotated_at && (Date.now() - new Date(c.last_rotated_at).getTime()) > c.rotate_days * 86400000
const cols = [
  { title: '类型', key: 'kind', width: 120, render: (r: any) => h(NTag, { size: 'small', bordered: false }, () => credKinds[r.kind]) },
  { title: '用户名', key: 'username', render: (r: any) => h('b', { class: 'mono' }, r.username) },
  { title: '名称', key: 'name' },
  { title: '服务器 / 应用', key: 'sa', render: (r: any) => [sname(r.server_id), aname(r.app_id)].filter(Boolean).join(' / ') || '-' },
  { title: '最近改密', key: 'rot', width: 190, render: (r: any) => h('span', { style: 'white-space:nowrap;' + (due(r) ? 'color:#f0a020' : '') }, fmtTime(r.last_rotated_at).slice(0, 16) + (due(r) ? ' 需改密' : '')) },
  { title: '操作', key: 'a', width: 250, render: (r: any) => h(NSpace, { size: 4 }, () => [
    (r.kind === 'ssh_pwd' || r.kind === 'ssh_key') && r.server_id ? h(NButton, { size: 'tiny', secondary: true, onClick: () => openSSH(r.server_id, r.id) }, () => 'SSH') : null,
    r.kind === 'rdp' && r.server_id ? h(NButton, { size: 'tiny', secondary: true, onClick: () => openRDP(r.server_id, r.id) }, () => 'RDP') : null,
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑') : null,
    auth.isAdmin ? h(NDropdown, { options: [{ label: '查看明文', key: 'reveal' }, { label: '连通性测试', key: 'test' }, ...(r.kind === 'ssh_pwd' || r.kind === 'rdp' ? [{ label: '自动改密', key: 'rotate' }] : []), { label: '删除', key: 'delete' }], onSelect: (k: string) => act(r, k) }, () => h(NButton, { size: 'tiny', quaternary: true }, () => '更多')) : null,
  ]) },
]
</script>
