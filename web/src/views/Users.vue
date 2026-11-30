<template>
  <div class="page">
    <div class="toolbar"><div class="grow" /><n-button type="primary" @click="edit({})">添加用户</n-button></div>
    <n-data-table :columns="cols" :data="users" size="small" />
    <n-modal v-model:show="dlg" preset="card" :title="cur.id ? '编辑用户' : '添加用户'" style="width:520px">
      <n-form label-placement="left" label-width="90">
        <n-form-item label="用户名"><n-input v-model:value="cur.username" :disabled="!!cur.id" /></n-form-item>
        <n-form-item label="显示名"><n-input v-model:value="cur.display_name" /></n-form-item>
        <n-form-item :label="cur.id ? '重置密码' : '初始密码'"><n-input v-model:value="cur.password" type="password" show-password-on="click" :placeholder="cur.id ? '留空不修改' : '至少 8 位'" /></n-form-item>
        <n-form-item label="角色"><n-select v-model:value="cur.role" :options="roleOpts" /></n-form-item>
        <n-form-item v-if="cur.role === 'operator'" label="资产范围"><n-switch v-model:value="cur.all_servers"><template #checked>全部服务器</template><template #unchecked>按授权</template></n-switch></n-form-item>
        <n-form-item v-if="cur.role === 'operator'" label="高权限运维">
          <n-space vertical :size="2"><n-switch v-model:value="cur.priv_ops" />
            <span class="muted" style="font-size:12px">允许在其可访问的服务器上管理文件、进程、服务、Docker 与防火墙（等同 root / 管理员权限，所有写操作需二次验证并记录审计）</span></n-space>
        </n-form-item>
        <n-form-item v-if="cur.id" label="禁用"><n-switch v-model:value="cur.disabled" /></n-form-item>
        <n-form-item v-if="cur.id && cur.mfa_enabled" label="MFA"><n-checkbox v-model:checked="cur.reset_mfa">重置 MFA（用户丢失手机时）</n-checkbox></n-form-item>
      </n-form>
      <template #footer><div style="text-align:right"><n-button type="primary" @click="save">保存</n-button></div></template>
    </n-modal>
    <n-modal v-model:show="grantDlg" preset="card" :title="`授权服务器：${cur.username}`" style="width:520px">
      <n-transfer v-model:value="granted" :options="serverOpts" source-filterable />
      <template #footer><div style="text-align:right"><n-button type="primary" @click="saveGrants">保存授权</n-button></div></template>
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NDataTable, NButton, NModal, NForm, NFormItem, NInput, NSelect, NSwitch, NCheckbox, NTag, NSpace, NTransfer, NPopconfirm, useMessage } from 'naive-ui'
import { get, post, put, del, fmtTime } from '../api/http'
import { roleNames } from '../store'
const msg = useMessage()
const users = ref<any[]>([]), servers = ref<any[]>([]), dlg = ref(false), cur = ref<any>({}), grantDlg = ref(false), granted = ref<number[]>([])
const roleOpts = Object.entries(roleNames).map(([value, label]) => ({ label, value }))
const serverOpts = computed(() => servers.value.map(s => ({ label: s.name, value: s.id })))
async function load() { [users.value, servers.value] = await Promise.all([get('/api/users'), get('/api/servers')]) }
onMounted(load)
function edit(u: any) { cur.value = { role: 'operator', all_servers: false, priv_ops: false, ...u, password: '', reset_mfa: false }; dlg.value = true }
async function save() { try { cur.value.id ? await put('/api/users/' + cur.value.id, cur.value) : await post('/api/users', cur.value); dlg.value = false; msg.success('已保存'); load() } catch (e: any) { msg.error(e.message) } }
async function grants(u: any) { cur.value = u; granted.value = (await get(`/api/users/${u.id}/grants`)).map((g: any) => g.server_id); grantDlg.value = true }
async function saveGrants() { await put(`/api/users/${cur.value.id}/grants`, { server_ids: granted.value }); grantDlg.value = false; msg.success('授权已更新') }
const cols = [
  { title: '用户名', key: 'username', render: (r: any) => h('b', r.username) }, { title: '显示名', key: 'display_name' },
  { title: '角色', key: 'role', render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.role === 'admin' ? 'error' : 'info' }, () => roleNames[r.role]) },
  { title: '资产范围', key: 'scope', render: (r: any) => r.role === 'admin' ? '全部' : r.role === 'operator' ? (r.all_servers ? '全部服务器' : '按授权') : '-' },
  { title: '高权限运维', key: 'priv', width: 100, render: (r: any) => r.role === 'admin' ? '是' : r.role === 'operator' ? (r.priv_ops ? h(NTag, { size: 'small', bordered: false, type: 'warning' }, () => '已授予') : h('span', { class: 'muted' }, '否')) : '-' },
  { title: 'MFA', key: 'mfa', width: 70, render: (r: any) => r.mfa_enabled ? '已开启' : h('span', { style: 'color:#f0a020' }, '未开启') },
  { title: '状态', key: 'st', width: 70, render: (r: any) => r.disabled ? '禁用' : '正常' },
  { title: '最后登录', key: 'll', width: 170, render: (r: any) => h('span', { class: 'nowrap' }, fmtTime(r.last_login_at)) },
  { title: '操作', key: 'a', width: 200, render: (r: any) => h(NSpace, { size: 4 }, () => [
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑'),
    r.role === 'operator' && !r.all_servers ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => grants(r) }, () => '授权') : null,
    h(NPopconfirm, { onPositiveClick: async () => { try { await del('/api/users/' + r.id); load() } catch (e: any) { msg.error(e.message) } } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => '确认删除？' }),
  ]) },
]
</script>
