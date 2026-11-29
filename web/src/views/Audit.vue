<template>
  <div class="page">
    <n-tabs type="line" animated>
      <n-tab-pane name="sessions" tab="会话记录">
        <div class="toolbar"><n-select v-model:value="proto" :options="protoOpts" clearable placeholder="全部协议" style="width:140px" @update:value="loadSessions" /></div>
        <n-data-table :columns="sCols" :data="sessions" size="small" :pagination="{ pageSize: 30 }" />
      </n-tab-pane>
      <n-tab-pane name="audit" tab="操作日志">
        <div class="toolbar"><n-input v-model:value="user" placeholder="用户名" clearable style="width:150px" /><n-input v-model:value="action" placeholder="动作前缀，如 credential" clearable style="width:220px" /><n-button @click="loadAudit">查询</n-button></div>
        <n-data-table :columns="aCols" :data="logs" size="small" :pagination="{ pageSize: 50 }" />
      </n-tab-pane>
    </n-tabs>
    <n-modal v-model:show="cmdDlg" preset="card" title="命令记录" style="width:760px">
      <n-data-table :columns="cCols" :data="cmds" size="small" :max-height="460" />
    </n-modal>
  </div>
</template>
<script setup lang="ts">
import { h, onMounted, ref } from 'vue'
import { NTabs, NTabPane, NDataTable, NSelect, NInput, NButton, NTag, NSpace, NModal } from 'naive-ui'
import { get, fmtTime } from '../api/http'
const sessions = ref<any[]>([]), logs = ref<any[]>([]), proto = ref<string | null>(null), user = ref(''), action = ref('')
const cmdDlg = ref(false), cmds = ref<any[]>([])
const protoOpts = ['ssh', 'rdp', 'desktop', 'bt'].map(v => ({ label: v.toUpperCase(), value: v }))
async function loadSessions() { sessions.value = await get('/api/sessions' + (proto.value ? '?protocol=' + proto.value : '')) }
async function loadAudit() { logs.value = await get(`/api/audit?user=${encodeURIComponent(user.value)}&action=${encodeURIComponent(action.value)}`) }
onMounted(() => { loadSessions(); loadAudit() })
async function showCmds(s: any) { cmds.value = await get(`/api/sessions/${s.id}/commands`); cmdDlg.value = true }
const dur = (s: any) => { if (!s.ended_at) return '进行中'; const d = (new Date(s.ended_at).getTime() - new Date(s.started_at).getTime()) / 1000; return d < 60 ? `${d.toFixed(0)}秒` : `${(d / 60).toFixed(1)}分` }
const sCols = [
  { title: '#', key: 'id', width: 60 }, { title: '协议', key: 'p', width: 80, render: (r: any) => h(NTag, { size: 'small', bordered: false }, () => r.protocol.toUpperCase()) },
  { title: '用户', key: 'username', width: 110 }, { title: '服务器', key: 'server_name' }, { title: '来源 IP', key: 'client_ip', width: 140 },
  { title: '开始', key: 's', width: 170, render: (r: any) => fmtTime(r.started_at) }, { title: '时长', key: 'd', width: 90, render: dur },
  { title: '操作', key: 'a', width: 160, render: (r: any) => h(NSpace, { size: 4 }, () => [
    r.protocol === 'ssh' ? h(NButton, { size: 'tiny', secondary: true, onClick: () => showCmds(r) }, () => '命令') : null,
    r.protocol === 'ssh' && r.recording_path ? h(NButton, { size: 'tiny', secondary: true, type: 'primary', onClick: () => window.open('#/replay/' + r.id, '_blank') }, () => '回放') : null,
  ]) },
]
const aCols = [
  { title: '时间', key: 'ts', width: 170, render: (r: any) => fmtTime(r.ts) }, { title: '用户', key: 'username', width: 110 },
  { title: '动作', key: 'action', width: 170, render: (r: any) => h('span', { class: 'mono', style: /reveal|delete|fail|exec|rotate/.test(r.action) ? 'color:#f0a020' : '' }, r.action) },
  { title: '对象', key: 'target', width: 200, ellipsis: { tooltip: true as const } }, { title: '详情', key: 'detail', ellipsis: { tooltip: true as const } }, { title: 'IP', key: 'ip', width: 130 },
]
const cCols = [
  { title: '时间', key: 'ts', width: 170, render: (r: any) => fmtTime(r.ts) },
  { title: '风险', key: 'risk', width: 80, render: (r: any) => h(NTag, { size: 'small', bordered: false, type: r.risk === 'blocked' ? 'error' : r.risk === 'high' ? 'warning' : 'default' }, () => ({ blocked: '已拦截', high: '高危', normal: '普通' } as any)[r.risk]) },
  { title: '命令', key: 'input', render: (r: any) => h('span', { class: 'mono' }, r.input) },
]
</script>
