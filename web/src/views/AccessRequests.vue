<template>
  <div class="page">
    <n-alert v-if="auth.user?.role === 'operator' && auth.user?.all_servers" type="info" :bordered="false" style="margin-bottom:12px">你已拥有全部服务器的访问权限，无需申请。</n-alert>
    <n-card v-if="auth.user?.role === 'operator'" size="small" title="申请临时访问" style="margin-bottom:14px">
      <n-form label-placement="left" label-width="80">
        <n-form-item label="服务器"><n-select v-model:value="f.server_ids" multiple filterable :options="srvOpts" placeholder="选择需要访问的服务器" /></n-form-item>
        <n-form-item label="时长"><n-radio-group v-model:value="f.hours"><n-radio-button v-for="x in [1, 2, 4, 8, 24, 72]" :key="x" :value="x">{{ x }} 小时</n-radio-button></n-radio-group></n-form-item>
        <n-form-item label="原因"><n-input v-model:value="f.reason" type="textarea" :rows="2" maxlength="500" show-count placeholder="写明工单号或要处理的问题，便于管理员审批" /></n-form-item>
      </n-form>
      <div style="text-align:right"><n-button type="primary" :disabled="!f.server_ids.length || !f.reason" @click="submit">提交申请</n-button></div>
    </n-card>
    <n-card size="small" :title="auth.isAdmin ? '全部申请' : '我的申请'">
      <template #header-extra>
        <n-radio-group v-model:value="st" size="small" @update:value="load"><n-radio-button value="">全部</n-radio-button><n-radio-button value="pending">待审批</n-radio-button><n-radio-button value="approved">生效中</n-radio-button></n-radio-group>
      </template>
      <n-data-table :columns="cols" :data="list" size="small" :pagination="{ pageSize: 20 }" />
      <div class="muted" style="font-size:12px;margin-top:8px">批准后获得所选服务器的连接权限（SSH / RDP / 桌面），到期自动失效，正在进行的会话会被结束。管理员不能审批自己的申请。</div>
    </n-card>
  </div>
</template>
<script setup lang="ts">
import { computed, h, onMounted, ref } from 'vue'
import { NCard, NForm, NFormItem, NSelect, NRadioGroup, NRadioButton, NInput, NInputNumber, NButton, NDataTable, NTag, NSpace, NAlert, NPopconfirm, useMessage, useDialog } from 'naive-ui'
import { get, post, fmtTime } from '../api/http'
import { useAuth } from '../store'
const auth = useAuth(), msg = useMessage(), dialog = useDialog()
const servers = ref<any[]>([]), list = ref<any[]>([]), st = ref(''), f = ref<any>({ server_ids: [], hours: 4, reason: '' })
const srvOpts = computed(() => servers.value.map(s => ({ label: `${s.name}（${s.os_type}）${s.access ? ' · 已有权限' : ''}`, value: s.id, disabled: s.access })))
const sname = (csv: string) => csv.split(',').map(i => servers.value.find(s => s.id === Number(i))?.name || '#' + i).join('、')
async function load() { list.value = await get('/api/access-requests' + (st.value ? '?status=' + st.value : '')); window.dispatchEvent(new Event('co-access-changed')) }
onMounted(async () => {
  if (auth.user?.role === 'operator' || auth.isAdmin) servers.value = await get('/api/access-requests/servers').catch(() => [])
  load()
})
async function submit() { try { await post('/api/access-requests', f.value); msg.success('已提交，等待管理员审批'); f.value = { server_ids: [], hours: 4, reason: '' }; load() } catch (e: any) { msg.error(e.message) } }
function review(r: any, approve: boolean) {
  const v = { note: '', hours: r.hours }
  dialog.create({
    title: approve ? `批准 ${r.username} 的申请` : `驳回 ${r.username} 的申请`, positiveText: approve ? '批准' : '驳回', negativeText: '取消',
    content: () => h(NSpace, { vertical: true }, () => [
      h('div', `服务器：${sname(r.server_ids)}`), h('div', `原因：${r.reason}`),
      approve ? h(NSpace, { align: 'center' }, () => ['授权时长', h(NInputNumber, { defaultValue: r.hours, min: 1, max: 72, style: 'width:110px', onUpdateValue: (x: number | null) => (v.hours = x || r.hours) }), '小时']) : null,
      h(NInput, { placeholder: approve ? '备注（可选）' : '驳回原因', onUpdateValue: (x: string) => (v.note = x) })]),
    onPositiveClick: async () => { try { await post(`/api/access-requests/${r.id}/${approve ? 'approve' : 'reject'}`, v); load() } catch (e: any) { msg.error(e.message) } },
  })
}
const stMap: any = { pending: ['待审批', 'warning'], approved: ['生效中', 'success'], rejected: ['已驳回', 'error'], cancelled: ['已撤回', 'default'], revoked: ['已收回', 'default'], expired: ['已到期', 'default'] }
const cols = [
  { title: '#', key: 'id', width: 50 }, { title: '状态', key: 's', width: 80, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: stMap[r.status]?.[1] }, () => stMap[r.status]?.[0] || r.status) },
  { title: '申请人', key: 'username', width: 90 }, { title: '服务器', key: 'sv', width: 200, render: (r: any) => sname(r.server_ids) },
  { title: '时长', key: 'hours', width: 70, render: (r: any) => r.hours + 'h' }, { title: '原因', key: 'reason', ellipsis: { tooltip: true as const } },
  { title: '申请时间', key: 't', width: 160, render: (r: any) => fmtTime(r.created_at) },
  { title: '审批', key: 'rv', width: 200, render: (r: any) => r.reviewer ? `${r.reviewer}${r.review_note ? '：' + r.review_note : ''}` : '' },
  { title: '有效至', key: 'vt', width: 160, render: (r: any) => r.status === 'approved' || r.status === 'expired' ? fmtTime(r.valid_to) : '' },
  { title: '操作', key: 'a', width: 130, render: (r: any) => {
    const b: any[] = []
    if (auth.isAdmin && r.status === 'pending' && r.user_id !== auth.user?.id) b.push(h(NButton, { size: 'tiny', type: 'primary', secondary: true, onClick: () => review(r, true) }, () => '批准'), h(NButton, { size: 'tiny', quaternary: true, type: 'error', onClick: () => review(r, false) }, () => '驳回'))
    if (auth.isAdmin && r.status === 'approved') b.push(h(NPopconfirm, { onPositiveClick: async () => { await post(`/api/access-requests/${r.id}/revoke`); load() } }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'warning' }, () => '收回'), default: () => '立即收回权限并结束其会话？' }))
    if (r.user_id === auth.user?.id && (r.status === 'pending' || r.status === 'approved')) b.push(h(NButton, { size: 'tiny', quaternary: true, onClick: async () => { await post(`/api/access-requests/${r.id}/cancel`); load() } }, () => r.status === 'pending' ? '撤回' : '提前归还'))
    return h(NSpace, { size: 4 }, () => b)
  } },
]
</script>
