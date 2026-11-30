<template>
  <div class="page">
    <div class="toolbar">
      <n-input v-model:value="q" placeholder="搜索名称 / IP / 标签" clearable style="width:240px" />
      <n-select v-model:value="group" :options="groupOpts" placeholder="全部分组" clearable style="width:160px" />
      <n-select v-model:value="os" :options="[{label:'Linux',value:'linux'},{label:'Windows',value:'windows'}]" placeholder="全部系统" clearable style="width:130px" />
      <div class="grow" />
      <template v-if="auth.isAdmin">
        <n-button v-if="outdated.length" type="warning" secondary :loading="upgrading" @click="upgradeAll">升级 Agent（{{ outdated.length }} 台）</n-button>
        <n-button @click="groupDlg = true">分组管理</n-button>
        <n-button @click="enrollSid = 0; enroll = true">安装 Agent</n-button>
        <n-button type="primary" @click="edit(null)">添加服务器</n-button>
      </template>
    </div>
    <n-data-table :columns="cols" :data="rows" :row-key="(r:any)=>r.id" size="small" :pagination="{ pageSize: 50 }" :loading="loading" :scroll-x="1450" />
    <ServerForm v-model:show="formDlg" :server="cur" :groups="groups" @saved="load" />
    <EnrollDialog v-model:show="enroll" :server-id="enrollSid" />
    <n-modal v-model:show="groupDlg" preset="card" title="分组管理" style="width:420px">
      <div v-for="g in groups" :key="g.id" class="toolbar" style="margin-bottom:6px">
        <n-input v-model:value="g.name" size="small" /><n-button size="small" @click="saveGroup(g)">保存</n-button>
        <n-button size="small" type="error" secondary @click="delGroup(g)">删除</n-button>
      </div>
      <div class="toolbar"><n-input v-model:value="newGroup" size="small" placeholder="新分组名" /><n-button size="small" type="primary" @click="addGroup">添加</n-button></div>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, h, ref } from 'vue'
import { usePolling } from '../api/poll'
import { useRouter } from 'vue-router'
import { NDataTable, NInput, NSelect, NButton, NTag, NSpace, NModal, NPopconfirm, useMessage, useDialog } from 'naive-ui'
import ServerForm from '../components/ServerForm.vue'
import EnrollDialog from '../components/EnrollDialog.vue'
import UsageBar from '../components/UsageBar.vue'
import { get, post, put, del, fmtBytes, fmtTime, verGte } from '../api/http'
import { openSSH, openRDP, openDesktop } from '../api/connect'
import { useAuth } from '../store'

const auth = useAuth(), router = useRouter(), msg = useMessage(), dialog = useDialog()
const list = ref<any[]>([]), groups = ref<any[]>([]), loading = ref(false)
const q = ref(''), group = ref<number | null>(null), os = ref<string | null>(null)
const formDlg = ref(false), cur = ref<any>(null), enroll = ref(false), enrollSid = ref(0)
const groupDlg = ref(false), newGroup = ref('')

const latest = ref('')
get('/api/agents/latest').then(r => latest.value = r.version).catch(() => {})
const outdated = computed(() => latest.value ? list.value.filter(s => s.live?.online && s.agent_version && !verGte(s.agent_version, latest.value)) : [])
const upgrading = ref(false)
function upgradeAll() {
  const names = outdated.value.map(s => `${s.name}（${s.agent_version}）`).join('、')
  dialog.warning({ title: `升级 Agent 到 ${latest.value}`, content: `将升级 ${outdated.value.length} 台在线服务器的 Agent：${names}。升级时 Agent 会自动重启，约 10 秒内重新上线，不影响业务进程。`,
    positiveText: '开始升级', negativeText: '取消', onPositiveClick: async () => {
      upgrading.value = true
      try {
        const res: any[] = await post('/api/agents/upgrade', { server_ids: outdated.value.map(s => s.id) })
        const okN = res.filter(r => r.ok).length, failed = res.filter(r => !r.ok)
        if (failed.length) dialog.error({ title: `${okN} 台已升级，${failed.length} 台失败`, content: () => h('div', failed.map(f => h('div', `${list.value.find(s => s.id === f.server_id)?.name}：${f.message}`))) })
        else msg.success(`已向 ${okN} 台服务器下发升级，稍后自动重新上线`)
        setTimeout(load, 12000)
      } catch (e: any) { msg.error(e.message) } finally { upgrading.value = false }
    } })
}
async function load() {
  loading.value = !list.value.length
  try { [list.value, groups.value] = await Promise.all([get('/api/servers'), get('/api/groups')]) } catch (e: any) { msg.error(e.message) }
  loading.value = false
}
usePolling(load, 10000)

const groupOpts = computed(() => groups.value.map(g => ({ label: g.name, value: g.id })))
const groupName = (id: number) => groups.value.find(g => g.id === id)?.name || ''
const rows = computed(() => list.value.filter(s => {
  if (group.value && s.group_id !== group.value) return false
  if (os.value && s.os_type !== os.value) return false
  const k = q.value.toLowerCase()
  return !k || [s.name, s.public_ip, s.private_ip, s.tags, s.hostname].join(' ').toLowerCase().includes(k)
}))
function edit(s: any) { cur.value = s; formDlg.value = true }
async function remove(s: any) {
  try { await del('/api/servers/' + s.id); msg.success('已删除'); load() } catch (e: any) { msg.error(e.message) }
}
async function addGroup() { if (!newGroup.value) return; await post('/api/groups', { name: newGroup.value }); newGroup.value = ''; load() }
async function saveGroup(g: any) { await put('/api/groups/' + g.id, g); msg.success('已保存') }
async function delGroup(g: any) { await del('/api/groups/' + g.id); load() }

const memPct = (m: any) => m && m.mem_total ? (m.mem_used * 100 / m.mem_total) : null
const diskPct = (m: any) => m?.disks?.length ? Math.max(...m.disks.map((d: any) => d.pct)) : null

const cols = [
  { title: '状态', key: 'st', width: 70, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.live.online ? 'success' : r.agent_version ? 'error' : 'default' }, () => r.live.online ? '在线' : r.agent_version ? '离线' : '未接入') },
  { title: '名称', key: 'name', width: 160, ellipsis: { tooltip: true as const }, render: (r: any) => h('a', { style: 'cursor:pointer;font-weight:600;white-space:nowrap', onClick: () => router.push('/servers/' + r.id) }, r.name) },
  { title: '系统', key: 'os', width: 160, ellipsis: { tooltip: true as const }, render: (r: any) => r.os_version || (r.os_type === 'windows' ? 'Windows' : 'Linux') },
  { title: 'IP', key: 'ip', width: 150, render: (r: any) => h('div', { class: 'mono', style: 'font-size:12px' }, [r.public_ip || '-', h('div', { class: 'muted' }, r.private_ip)]) },
  { title: '分组', key: 'g', width: 90, render: (r: any) => groupName(r.group_id) },
  { title: 'CPU', key: 'cpu', width: 100, render: (r: any) => r.live.online ? h(UsageBar, { label: '', value: r.live.metrics?.cpu ?? null }) : '-' },
  { title: '内存', key: 'mem', width: 100, render: (r: any) => r.live.online ? h(UsageBar, { label: fmtBytes(r.mem_total), value: memPct(r.live.metrics) }) : '-' },
  { title: '磁盘', key: 'disk', width: 100, render: (r: any) => r.live.online ? h(UsageBar, { label: fmtBytes(r.disk_total), value: diskPct(r.live.metrics) }) : '-' },
  { title: 'Agent', key: 'agent', width: 90, render: (r: any) => !r.agent_version ? '-' : h('span', { class: 'mono', style: 'font-size:12px;white-space:nowrap' },
      [r.agent_version, latest.value && !verGte(r.agent_version, latest.value) ? h(NTag, { size: 'tiny', bordered: false, type: 'warning', style: 'margin-left:4px' }, () => '旧') : null]) },
  { title: '到期', key: 'exp', width: 110, render: (r: any) => h('span', { style: 'white-space:nowrap' }, r.expire_at ? fmtTime(r.expire_at).slice(0, 10) : '-') },
  { title: '操作', key: 'act', width: 300, render: (r: any) => h(NSpace, { size: 4 }, () => [
    auth.canOperate && r.os_type !== 'windows' ? h(NButton, { size: 'tiny', secondary: true, onClick: () => openSSH(r.id) }, () => 'SSH') : null,
    auth.canOperate && r.os_type === 'windows' ? h(NButton, { size: 'tiny', secondary: true, onClick: () => openRDP(r.id) }, () => 'RDP') : null,
    auth.canOperate && r.live.desktop ? h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => openDesktop(r.id) }, () => '桌面') : null,
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => router.push('/servers/' + r.id) }, () => '详情'),
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑') : null,
    auth.isAdmin && !r.live.online ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => { enrollSid.value = r.id; enroll.value = true } }, () => '装Agent') : null,
    auth.isAdmin ? h(NPopconfirm, { onPositiveClick: () => remove(r) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => `删除 ${r.name}？历史监控数据一并删除。` }) : null,
  ]) },
]
</script>
