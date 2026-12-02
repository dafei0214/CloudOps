<template>
  <div class="page" v-if="s">
    <div class="toolbar">
      <n-button quaternary @click="$router.push('/servers')">← 返回</n-button>
      <n-tag :type="live.online ? 'success' : 'error'" :bordered="false">{{ live.online ? '在线' : '离线' }}</n-tag>
      <b style="font-size:18px">{{ s.name }}</b><span class="muted mono">{{ s.public_ip }} {{ s.private_ip }}</span>
      <div class="grow" />
      <template v-if="auth.canOperate">
        <n-button v-if="s.os_type !== 'windows'" type="primary" @click="openSSH(s.id)">Web SSH</n-button>
        <n-button v-if="s.os_type === 'windows'" type="primary" @click="openRDP(s.id)">Web RDP</n-button>
        <NativeRdpButton v-if="s.os_type === 'windows'" :server-id="s.id" />
        <n-button v-if="live.desktop" type="primary" secondary @click="openDesktop(s.id)">桌面监看</n-button>
        <n-button v-for="a in apps.filter(x => x.type === 'bt_panel')" :key="a.id" secondary @click="enterApp(a)">进入宝塔</n-button>
      </template>
    </div>

    <n-tabs v-model:value="tab" type="line" animated class="detail-tabs">
      <n-tab-pane name="overview" tab="概览" display-directive="show">
    <n-grid :cols="4" :x-gap="12" :y-gap="12" responsive="screen" item-responsive>
      <n-gi span="4 l:1">
        <n-card size="small" title="基本信息">
          <n-descriptions :column="1" size="small" label-placement="left">
            <n-descriptions-item label="系统">{{ s.os_version || s.os_type }}</n-descriptions-item>
            <n-descriptions-item label="主机名">{{ s.hostname || '-' }}</n-descriptions-item>
            <n-descriptions-item label="架构 / CPU">{{ s.arch || '-' }} · {{ s.cpu_cores || '-' }} 核</n-descriptions-item>
            <n-descriptions-item label="内存 / 磁盘">{{ fmtBytes(s.mem_total) }} / {{ fmtBytes(s.disk_total) }}</n-descriptions-item>
            <n-descriptions-item label="云厂商">{{ s.cloud_vendor || '-' }} {{ s.region }}</n-descriptions-item>
            <n-descriptions-item label="配置">{{ s.spec || '-' }}</n-descriptions-item>
            <n-descriptions-item label="到期">{{ s.expire_at ? fmtTime(s.expire_at).slice(0,10) : '-' }}</n-descriptions-item>
            <n-descriptions-item label="负责人">{{ s.owner || '-' }}</n-descriptions-item>
            <n-descriptions-item label="运行时长">{{ fmtUptime(m?.uptime) }}</n-descriptions-item>
            <n-descriptions-item label="Agent">{{ s.agent_version || '未安装' }}
              <n-button v-if="auth.isAdmin && live.online && s.agent_version && latest.version && !verGte(s.agent_version, latest.version)" size="tiny" type="warning" secondary
                :loading="upgrading" style="margin-left:6px" @click="upgradeAgent">升级到 {{ latest.version }}</n-button></n-descriptions-item>
            <n-descriptions-item label="连接方式">{{ ({ agent: '仅经 Agent 隧道', direct: '直连 IP' } as any)[s.connect_via] || '自动（Agent 在线时走隧道）' }}</n-descriptions-item>
            <n-descriptions-item v-if="s.os_type !== 'windows'" label="SSH 指纹"><span class="mono" style="font-size:11px;word-break:break-all">{{ s.ssh_host_key || '首次连接时记录' }}</span></n-descriptions-item>
            <n-descriptions-item label="最后在线">{{ live.online ? '现在' : fmtTime(s.last_seen_at) }}</n-descriptions-item>
          </n-descriptions>
        </n-card>
      </n-gi>
      <n-gi span="4 l:3">
        <n-card size="small">
          <template #header>
            <n-radio-group v-model:value="range" size="small">
              <n-radio-button value="live">实时 1h</n-radio-button><n-radio-button value="24h">24 小时</n-radio-button>
              <n-radio-button value="7d">7 天</n-radio-button><n-radio-button value="30d">30 天</n-radio-button>
            </n-radio-group>
          </template>
          <template #header-extra>
            <span v-if="m" class="muted mono" style="font-size:12px">负载 {{ m.load1?.toFixed(2) }} / {{ m.load5?.toFixed(2) }} / {{ m.load15?.toFixed(2) }} · TCP {{ m.tcp_conn }} · 进程 {{ m.procs }}</span>
          </template>
          <n-grid :cols="2" :x-gap="12" responsive="screen" item-responsive>
            <n-gi span="2 m:1"><Chart :series="usageSeries" unit="%" :max="100" /></n-gi>
            <n-gi span="2 m:1"><Chart :series="netSeries" :fmt="(v:number)=>fmtBytes(v,true)" /></n-gi>
          </n-grid>
        </n-card>
      </n-gi>

      <n-gi span="4 m:2">
        <n-card size="small" title="磁盘">
          <div v-for="d in m?.disks || []" :key="d.mount" style="margin-bottom:8px">
            <UsageBar :label="`${d.mount}  ${fmtBytes(d.used)} / ${fmtBytes(d.total)}`" :value="d.pct" />
          </div>
          <div v-if="m" class="muted mono" style="font-size:12px">读 {{ fmtBytes(m.disk_read, true) }} · 写 {{ fmtBytes(m.disk_write, true) }} · Swap {{ fmtBytes(m.swap_used) }}/{{ fmtBytes(m.swap_total) }}</div>
          <n-empty v-if="!m" description="离线" />
        </n-card>
        <n-card size="small" title="服务状态" style="margin-top:12px">
          <n-space><n-tag v-for="sv in m?.services || []" :key="sv.name" :type="/running|active/.test(sv.status) ? 'success' : 'error'" :bordered="false">{{ sv.name }} · {{ sv.status }}</n-tag></n-space>
          <n-empty v-if="!m?.services?.length" description="未检测到受监控服务" />
        </n-card>
      </n-gi>
      <n-gi span="4 m:2">
        <n-card size="small" title="进程 Top 10">
          <n-table size="small" :single-line="false">
            <thead><tr><th>PID</th><th>名称</th><th>CPU%</th><th>内存%</th><th>用户</th></tr></thead>
            <tbody><tr v-for="p in m?.top_procs || []" :key="p.pid"><td class="mono">{{ p.pid }}</td><td>{{ p.name }}</td><td>{{ p.cpu.toFixed(1) }}</td><td>{{ p.mem.toFixed(1) }}</td><td class="muted">{{ p.user }}</td></tr></tbody>
          </n-table>
        </n-card>
      </n-gi>

      <n-gi span="4 m:2">
        <n-card size="small" title="应用系统">
          <div v-for="a in apps" :key="a.id" class="row">
            <n-tag size="small" :bordered="false">{{ appTypes[a.type] || a.type }}</n-tag><b>{{ a.name }}</b><span class="muted mono grow">{{ a.url }}</span>
            <n-button v-if="auth.canOperate" size="tiny" secondary @click="enterApp(a)">{{ a.type === 'bt_panel' ? '免登录进入' : '打开' }}</n-button>
          </div>
          <n-empty v-if="!apps.length" description="在「应用系统」页登记该服务器上运行的系统" />
        </n-card>
      </n-gi>
      <n-gi span="4 m:2" v-if="auth.canOperate">
        <n-card size="small" title="托管账号">
          <div v-for="c in creds" :key="c.id" class="row">
            <n-tag size="small" :bordered="false">{{ credKinds[c.kind] }}</n-tag><b class="mono">{{ c.username }}</b><span class="muted grow">{{ c.name }}</span>
            <n-button v-if="c.kind==='ssh_pwd'||c.kind==='ssh_key'" size="tiny" secondary @click="openSSH(s.id, c.id)">用此账号 SSH</n-button>
            <n-button v-if="c.kind==='rdp'" size="tiny" secondary @click="openRDP(s.id, c.id)">用此账号 RDP</n-button>
            <NativeRdpButton v-if="c.kind==='rdp'" :server-id="s.id" :credential-id="c.id" size="tiny" secondary />
          </div>
          <n-empty v-if="!creds.length" description="保险箱中没有该服务器的账号" />
        </n-card>
      </n-gi>

      <n-gi span="4" v-if="auth.isAdmin">
        <n-card size="small" title="远程执行命令（通过 Agent，记录审计）">
          <div class="toolbar"><n-input v-model:value="cmd" :placeholder="s.os_type==='windows' ? 'PowerShell 命令，如 Get-Service | select -first 5' : 'Shell 命令，如 df -h'" class="mono" @keyup.enter="exec" />
            <n-button type="primary" :loading="running" :disabled="!live.online" @click="exec">执行</n-button></div>
          <pre v-if="out" class="out mono">{{ out }}</pre>
        </n-card>
      </n-gi>
    </n-grid>
      </n-tab-pane>
      <template v-if="auth.canPriv">
        <n-tab-pane v-for="t in opsTabs" :key="t.name" :name="t.name" :tab="t.label" display-directive="show:lazy">
          <OpsGate :online="!!live.online" :version="s.agent_version" :min="latest.min_ops_version || '0.3.0'" :upgrading="upgrading" @upgrade="upgradeAgent">
            <FileManager v-if="t.name === 'files'" :server-id="id" :os-type="s.os_type" />
            <ProcessPanel v-else-if="t.name === 'procs'" :server-id="id" />
            <ServicePanel v-else-if="t.name === 'services'" :server-id="id" />
            <DockerPanel v-else-if="t.name === 'docker'" :server-id="id" />
            <SecurityPanel v-else-if="t.name === 'security'" :server-id="id" :os-type="s.os_type" />
          </OpsGate>
        </n-tab-pane>
      </template>
    </n-tabs>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { usePolling } from '../api/poll'
import { useRoute } from 'vue-router'
import { NGrid, NGi, NCard, NTag, NButton, NDescriptions, NDescriptionsItem, NRadioGroup, NRadioButton, NTable, NSpace, NEmpty, NInput, NTabs, NTabPane, useMessage } from 'naive-ui'
import Chart from '../components/Chart.vue'
import UsageBar from '../components/UsageBar.vue'
import OpsGate from '../components/server/OpsGate.vue'
import NativeRdpButton from '../components/NativeRdpButton.vue'
import FileManager from '../components/server/FileManager.vue'
import ProcessPanel from '../components/server/ProcessPanel.vue'
import ServicePanel from '../components/server/ServicePanel.vue'
import DockerPanel from '../components/server/DockerPanel.vue'
import SecurityPanel from '../components/server/SecurityPanel.vue'
import { get, post, fmtBytes, fmtTime, fmtUptime, verGte } from '../api/http'
import { openSSH, openRDP, openDesktop, openApp } from '../api/connect'
import { useAuth, appTypes, credKinds } from '../store'

const route = useRoute(), auth = useAuth(), msg = useMessage()
const id = Number(route.params.id)
const s = ref<any>(null), live = ref<any>({}), apps = ref<any[]>([]), creds = ref<any[]>([])
const points = ref<any[]>([]), range = ref('live')
const cmd = ref(''), out = ref(''), running = ref(false)

const m = computed(() => live.value?.metrics)
const tab = ref('overview'), latest = ref<any>({}), upgrading = ref(false)
const opsTabs = [{ name: 'files', label: '文件' }, { name: 'procs', label: '进程' }, { name: 'services', label: '服务' }, { name: 'docker', label: 'Docker' }, { name: 'security', label: '安全' }]
get('/api/agents/latest').then(r => latest.value = r).catch(() => {})
async function upgradeAgent() {
  upgrading.value = true
  try { const r = await post(`/api/servers/${id}/agent-upgrade`); msg.success(r.message + '，约 10 秒后重新上线', { duration: 6000 }) }
  catch (e: any) { msg.error(e.message) } finally { upgrading.value = false }
}
async function load() {
  try {
    const r = await get('/api/servers/' + id)
    s.value = r.server; live.value = r.server.live; apps.value = r.apps || []; creds.value = r.credentials || []
  } catch (e: any) { msg.error(e.message) }
}
async function loadMetrics() {
  try { points.value = (await get(`/api/servers/${id}/metrics?range=${range.value}`)).points || [] } catch {}
}
watch(range, loadMetrics)
let first = true
usePolling(() => { load(); if (first || range.value === 'live') loadMetrics(); first = false }, 5000)

const ts = (p: any) => range.value === 'live' ? p.ts * 1000 : new Date(p.ts).getTime()
const usageSeries = computed(() => {
  const L = range.value === 'live'
  return [
    { name: L ? 'CPU' : 'CPU 平均', data: points.value.map(p => [ts(p), p.cpu] as [number, number]) },
    ...(L ? [] : [{ name: 'CPU 峰值', data: points.value.map(p => [ts(p), p.cpu_max ?? p.cpu] as [number, number]) }]),
    { name: '内存', data: points.value.map(p => [ts(p), L ? (p.mem_total ? p.mem_used * 100 / p.mem_total : 0) : p.mem] as [number, number]) },
    { name: '磁盘', data: points.value.map(p => [ts(p), L ? Math.max(0, ...(p.disks || []).map((d: any) => d.pct)) : p.disk] as [number, number]) },
  ]
})
const netSeries = computed(() => [
  { name: '入站', data: points.value.map(p => [ts(p), p.net_in] as [number, number]) },
  { name: '出站', data: points.value.map(p => [ts(p), p.net_out] as [number, number]) },
])
async function exec() {
  if (!cmd.value) return
  running.value = true
  try {
    const r = await post(`/api/servers/${id}/exec`, { command: cmd.value, timeout: 60 })
    const x = r[0]
    out.value = `$ ${cmd.value}\n${x.output}${x.error ? '\n[error] ' + x.error : ''}\n[exit ${x.exit_code}]`
  } catch (e: any) { msg.error(e.message) } finally { running.value = false }
}
function enterApp(a: any) { openApp(a.id, m => msg.error(m)) }
</script>

<style scoped>
.detail-tabs :deep(.n-tabs-nav) { margin-bottom: 12px; }
.row { display: flex; align-items: center; gap: 8px; padding: 5px 0; font-size: 13px; }
.row .grow { flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
</style>
