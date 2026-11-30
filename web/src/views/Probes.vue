<template>
  <div class="page">
    <n-grid :cols="4" :x-gap="12" style="margin-bottom:14px" responsive="screen" item-responsive>
      <n-gi span="2 m:1"><n-card size="small"><n-statistic label="监控项" :value="list.length" /></n-card></n-gi>
      <n-gi span="2 m:1"><n-card size="small"><n-statistic label="正常"><span style="color:#18a058">{{ list.filter(p => p.enabled && p.last_ok).length }}</span></n-statistic></n-card></n-gi>
      <n-gi span="2 m:1"><n-card size="small"><n-statistic label="异常"><span :style="{ color: down ? '#d03050' : '' }">{{ down }}</span></n-statistic></n-card></n-gi>
      <n-gi span="2 m:1"><n-card size="small"><n-statistic label="证书 30 天内到期"><span :style="{ color: certSoon ? '#f0a020' : '' }">{{ certSoon }}</span></n-statistic></n-card></n-gi>
    </n-grid>
    <div class="toolbar">
      <n-input v-model:value="q" size="small" placeholder="搜索名称 / 地址" clearable style="width:240px" />
      <div class="grow" />
      <n-button size="small" @click="load">刷新</n-button>
      <n-button v-if="auth.isAdmin" type="primary" @click="edit(null)">添加监控</n-button>
    </div>
    <n-data-table :columns="cols" :data="rows" :row-key="(r: any) => r.id" size="small" :scroll-x="1140" :loading="loading" />

    <n-modal v-model:show="dlg" preset="card" :title="cur.id ? '编辑监控' : '添加监控'" style="width:600px">
      <n-form label-placement="left" label-width="96">
        <n-form-item label="类型"><n-radio-group v-model:value="cur.type"><n-radio-button value="http">HTTP / HTTPS</n-radio-button><n-radio-button value="tcp">TCP 端口</n-radio-button></n-radio-group></n-form-item>
        <n-form-item label="名称"><n-input v-model:value="cur.name" placeholder="如：商城官网" /></n-form-item>
        <n-form-item :label="targetLabel"><n-input v-model:value="cur.target" class="mono" :placeholder="targetHint" /></n-form-item>
        <n-form-item label="检测间隔"><n-select v-model:value="cur.interval" :options="intervalOpts" style="width:160px" />
          <span class="muted" style="margin:0 8px 0 16px">超时</span><n-input-number v-model:value="cur.timeout" :min="1" :max="60" style="width:100px" /><span class="muted" style="margin-left:6px">秒</span></n-form-item>
        <template v-if="cur.type === 'http'">
          <n-form-item label="期望状态码"><n-input-number v-model:value="cur.expect_code" :min="0" :max="599" style="width:120px" placeholder="0" /><span class="muted" style="margin-left:8px">0 = 2xx/3xx 均视为正常</span></n-form-item>
          <n-form-item label="页面关键字"><n-input v-model:value="cur.keyword" placeholder="可选：响应内容必须包含该文字" /></n-form-item>
          <n-form-item label="证书提醒"><span class="muted" style="margin-right:8px">到期前</span><n-input-number v-model:value="cur.cert_warn_days" :min="1" :max="90" style="width:100px" /><span class="muted" style="margin-left:8px">天告警（仅 HTTPS）</span></n-form-item>
        </template>
        <n-form-item label="关联服务器"><n-select v-model:value="cur.server_id" :options="serverOpts" clearable filterable placeholder="可选" /></n-form-item>
        <n-form-item label="启用"><n-switch v-model:value="cur.enabled" /></n-form-item>
      </n-form>
      <div class="muted" style="font-size:12px">由平台发起检测；连续 2 次失败触发告警，恢复后发送恢复通知（使用「告警中心 → 通知渠道」）。</div>
      <template #footer><div style="text-align:right"><n-button @click="dlg = false">取消</n-button> <n-button type="primary" @click="save">保存</n-button></div></template>
    </n-modal>

    <n-modal v-model:show="chart.show" preset="card" :title="'响应时间：' + chart.name" style="width:min(900px,94vw)">
      <template #header-extra><n-radio-group v-model:value="chart.hours" size="small" @update:value="loadChart"><n-radio-button :value="24">24 小时</n-radio-button><n-radio-button :value="168">7 天</n-radio-button></n-radio-group></template>
      <Chart :series="chart.series" unit=" ms" :height="260" />
      <div class="muted" style="font-size:12px;margin-top:6px">{{ chart.total }} 次检测，失败 {{ chart.failed }} 次<span v-if="chart.lastErr">；最近错误：{{ chart.lastErr }}</span></div>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { computed, h, reactive, ref } from 'vue'
import { NGrid, NGi, NCard, NStatistic, NInput, NButton, NDataTable, NModal, NForm, NFormItem, NSelect, NInputNumber, NRadioGroup, NRadioButton, NSwitch,
  NTag, NSpace, NPopconfirm, NTooltip, useMessage } from 'naive-ui'
import Chart from '../components/Chart.vue'
import { get, post, put, del, fmtTime } from '../api/http'
import { usePolling } from '../api/poll'
import { useAuth } from '../store'

const auth = useAuth(), msg = useMessage()
const list = ref<any[]>([]), servers = ref<any[]>([]), loading = ref(false), q = ref('')
async function load() {
  loading.value = !list.value.length
  try { [list.value, servers.value] = await Promise.all([get('/api/probes'), get('/api/servers').catch(() => [])]) } catch (e: any) { msg.error(e.message) } finally { loading.value = false }
}
usePolling(load, 15000)
const rows = computed(() => list.value.filter(p => !q.value || (p.name + p.target).toLowerCase().includes(q.value.toLowerCase())))
const down = computed(() => list.value.filter(p => p.enabled && p.last_check_at && !p.last_ok).length)
const daysLeft = (p: any) => p.cert_expire_at ? Math.floor((new Date(p.cert_expire_at).getTime() - Date.now()) / 86400000) : null
const certSoon = computed(() => list.value.filter(p => { const d = daysLeft(p); return d !== null && d <= 30 }).length)
const serverOpts = computed(() => servers.value.map(s => ({ label: s.name, value: s.id })))
const intervalOpts = [30, 60, 300, 600, 1800, 3600].map(v => ({ label: v < 60 ? `${v} 秒` : v < 3600 ? `${v / 60} 分钟` : '1 小时', value: v }))

const dlg = ref(false), cur = ref<any>({})
const targetLabel = computed(() => cur.value.type === 'http' ? 'URL' : '主机:端口')
const targetHint = computed(() => cur.value.type === 'http' ? 'https://shop.example.com/health' : 'db.example.com:3306')
function edit(p: any) { cur.value = p ? { ...p, server_id: p.server_id || null } : { type: 'http', name: '', target: 'https://', interval: 60, timeout: 10, expect_code: 0, keyword: '', cert_warn_days: 15, enabled: true, server_id: null }; dlg.value = true }
async function save() {
  const body = { ...cur.value, server_id: cur.value.server_id || 0 }
  try { body.id ? await put('/api/probes/' + body.id, body) : await post('/api/probes', body); dlg.value = false; msg.success('已保存'); load() } catch (e: any) { msg.error(e.message) }
}
async function check(p: any) {
  try { const r = await post(`/api/probes/${p.id}/check`); r.ok ? msg.success(`${p.name}：正常，${r.latency_ms} ms`) : msg.error(`${p.name}：${r.error}`); load() } catch (e: any) { msg.error(e.message) }
}
async function remove(p: any) { try { await del('/api/probes/' + p.id); load() } catch (e: any) { msg.error(e.message) } }

const chart = reactive({ show: false, id: 0, name: '', hours: 24, series: [] as { name: string; data: [number, number][] }[], total: 0, failed: 0, lastErr: '' })
function openChart(p: any) { Object.assign(chart, { show: true, id: p.id, name: p.name, hours: 24, series: [] }); loadChart() }
async function loadChart() {
  const res: any[] = await get(`/api/probes/${chart.id}/results?hours=${chart.hours}`)
  chart.series = [{ name: '响应时间', data: res.filter(r => r.ok).map(r => [new Date(r.ts).getTime(), r.latency_ms]) }]
  chart.total = res.length; chart.failed = res.filter(r => !r.ok).length
  chart.lastErr = [...res].reverse().find(r => !r.ok)?.error || ''
}

const cols = [
  { title: '名称', key: 'name', width: 150, fixed: 'left' as const, render: (r: any) => h('div', [h('b', r.name), h('div', { class: 'muted', style: 'font-size:11px' }, r.type === 'http' ? (r.target.startsWith('https') ? 'HTTPS' : 'HTTP') : 'TCP')]) },
  { title: '地址', key: 'target', minWidth: 200, ellipsis: { tooltip: true as const }, render: (r: any) => h('span', { class: 'mono', style: 'font-size:12px' }, r.target) },
  { title: '状态', key: 'st', width: 90, render: (r: any) => !r.enabled ? h(NTag, { size: 'small', bordered: false }, () => '已停用') : !r.last_check_at ? h(NTag, { size: 'small', bordered: false }, () => '待检测')
      : r.last_ok ? h(NTag, { size: 'small', bordered: false, type: 'success' }, () => '正常')
      : h(NTooltip, null, { trigger: () => h(NTag, { size: 'small', bordered: false, type: 'error' }, () => '异常 ⓘ'), default: () => r.last_error }) },
  { title: '响应', key: 'lat', width: 80, render: (r: any) => r.last_check_at ? h('span', { class: 'mono' }, r.last_latency_ms + ' ms') : '-' },
  { title: '24h 可用率', key: 'up', width: 100, render: (r: any) => r.uptime_24h == null ? '-' : h('span', { style: r.uptime_24h < 99 ? 'color:#d03050' : 'color:#18a058' }, r.uptime_24h.toFixed(r.uptime_24h === 100 ? 0 : 2) + '%') },
  { title: '证书到期', key: 'cert', width: 140, render: (r: any) => { const d = daysLeft(r); if (d === null) return '-'
      return h('div', [h('span', { style: d < 0 ? 'color:#d03050;font-weight:600' : d <= r.cert_warn_days ? 'color:#f0a020;font-weight:600' : '' }, d < 0 ? `已过期 ${-d} 天` : `剩余 ${d} 天`),
        h('div', { class: 'muted', style: 'font-size:11px' }, fmtTime(r.cert_expire_at).slice(0, 10))]) } },
  { title: '最后检测', key: 'last', width: 130, render: (r: any) => r.last_check_at ? h('span', { class: 'nowrap' }, fmtTime(r.last_check_at).slice(5, 19)) : '-' },
  { title: '操作', key: 'act', width: 250, render: (r: any) => h(NSpace, { size: 2 }, () => [
    h(NButton, { size: 'tiny', quaternary: true, type: 'primary', onClick: () => check(r) }, () => '立即检测'),
    h(NButton, { size: 'tiny', quaternary: true, onClick: () => openChart(r) }, () => '曲线'),
    auth.isAdmin ? h(NButton, { size: 'tiny', quaternary: true, onClick: () => edit(r) }, () => '编辑') : null,
    auth.isAdmin ? h(NPopconfirm, { onPositiveClick: () => remove(r) }, { trigger: () => h(NButton, { size: 'tiny', quaternary: true, type: 'error' }, () => '删除'), default: () => `删除监控「${r.name}」？` }) : null,
  ]) },
]
</script>
